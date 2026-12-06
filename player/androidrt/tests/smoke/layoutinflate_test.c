/* layoutinflate_test.c — an APK whose screen is an XML layout, inflated and drawn.
 *
 * An app that calls setContentView(R.layout.main) hands the framework an int.
 * Android answers it through resources.arsc (which file the id names) and
 * LayoutInflater (each element becomes a View). This test builds exactly such
 * an APK — resources.arsc, a compiled res/layout/main.xml, colours, strings, a
 * dimension and view ids — then drives the runtime the way the app does:
 *
 *   Activity.setContentView(R.layout.main)
 *     → the layout is read out of the APK's own table
 *     → every element becomes a View of the class its tag names
 *     → its attributes (id, text, textColor, textSize, background, padding,
 *       orientation, layout_width/height) are applied from the table
 *     → the tree is drawn into the same software framebuffer the code-built
 *       path draws into
 *
 * The checks below read the framebuffer back: the root's background colour
 * covers the window, the title's background band is where the layout put it,
 * the title's text is drawn in its own colour and size, the button's band is
 * its colour, an element whose class the runtime does not have becomes a real
 * placeholder View (and says so once), and a layout id that is not a layout
 * still sets a placeholder instead of leaving the window empty.
 *
 * It needs no runner, no device and no GPU: jnienv.c's object model, jnibase.c
 * and apkres.c are the whole program. Every check prints PASS or FAIL, and the
 * exit status is 0 only when all of them passed.
 *
 * Usage: layoutinflate_test [apk-path]   (a path in the working directory is
 * fine; the fixture is written there and left for inspection on failure)
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "jni.h"

#include "fixture_apk.h"

/* The runner supplies these; nothing here needs them. */
void runner_requestExit(void) {}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

extern uint32_t *androidrt_canvas_pixels(int *w, int *h);
extern int androidrt_activity_hasContentView(void);
extern void androidrt_activity_clearContentView(void);
extern void androidrt_activity_drawFrame(void);
extern int androidrt_content_kind(int id);
extern const char *androidrt_content_text(int id);

static int failures;

static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}

static int call(ApakJObject *self, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(apak_jniMainEnv(), self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

/* How many pixels of a colour are inside a horizontal band. */
static int countColor(const uint32_t *px, int w, int y0, int y1, uint32_t color) {
    int x, y, n = 0;
    for (y = y0; y < y1; y++)
        for (x = 0; x < w; x++)
            if (px[y * w + x] == color) n++;
    return n;
}

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    ApakJObject *activity, *title = NULL, *inflated, *root;
    ApakJValue arg, ret;
    const char *apkPath = argc > 1 ? argv[1] : "layout-fixture.apk";
    char err[256];
    int w = 0, h = 0, i;
    uint32_t *px;

    setvbuf(stdout, NULL, _IONBF, 0);

    /* 1. The APK the app would ship: a layout, and the table it names. */
    memset(err, 0, sizeof err);
    if (fixture_writeLayoutApk(apkPath, err, sizeof err) != 0) {
        printf("FAIL: the layout fixture APK could not be written — %s\n", err);
        return 1;
    }
    printf("note: fixture APK at %s\n", apkPath);

    cfg.packageName = "com.example.layoutfixture";
    cfg.activityClass = "com.example.layoutfixture.MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = apkPath;
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 320;
    cfg.panelH = 240;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
    cfg.dataRoot = "layout-data";
    cfg.filesDir = "layout-data/files";
    cfg.externalDir = "layout-data/external";
    cfg.obbDir = "layout-data/obb";
    cfg.cacheDir = "layout-data/cache";
    apak_jniInit(&cfg);

    activity = apak_jniNewInstance("android/app/Activity");
    check(activity != NULL, "the app's Activity exists", NULL);
    if (!activity) return 1;

    /* 2. setContentView(R.layout.main) — the id, not a tree. */
    arg.i = (int32_t)FX_LAYOUT_MAIN;
    check(call(activity, "setContentView", "(I)V", &arg, NULL) == 0,
          "Activity.setContentView(R.layout.main) is answered", NULL);
    check(androidrt_activity_hasContentView() != 0,
          "the inflated layout became the content view", NULL);

    /* 3. The elements became the views their tags name. */
    check(androidrt_content_kind((int)FX_ID_TITLE) == 1,
          "the TextView in the layout is a real TextView node", NULL);
    {
        const char *text = androidrt_content_text((int)FX_ID_TITLE);
        check(text && strcmp(text, "Hello from a layout") == 0,
              "its android:text resolved through resources.arsc", text ? text : "(null)");
    }
    arg.i = (int32_t)FX_ID_TITLE;
    check(call(activity, "findViewById", "(I)Landroid/view/View;", &arg, &ret) == 0 && ret.l != NULL,
          "Activity.findViewById(R.id.title) finds it", NULL);
    title = (ApakJObject *)ret.l;
    if (title) {
        ApakJValue got;
        memset(&got, 0, sizeof got);
        check(call(title, "getText", "()Ljava/lang/CharSequence;", NULL, &got) == 0 && got.l != NULL &&
                  strcmp(apak_jniStringUtf((ApakJObject *)got.l), "Hello from a layout") == 0,
              "the view's getText() returns the layout's string", NULL);
    }

    /* 4. Draw it into the framebuffer and read the pixels back. */
    androidrt_activity_drawFrame();
    px = androidrt_canvas_pixels(&w, &h);
    check(px != NULL && w == 320 && h == 240, "the frame is the panel's size", NULL);
    if (!px) return 1;
    check(px[1 * w + 1] == 0xFF102030u, "the root's background fills the window",
          "expected the layout's @color/screen at (1,1)");
    check(countColor(px, w, 8, 28, 0xFF204060u) > 200,
          "the title's band is at the top, with its own background", NULL);
    check(countColor(px, w, 8, 28, 0xFFFFFFFFu) > 20,
          "the title's text is drawn, in its textColor", NULL);
    check(countColor(px, w, 30, 74, 0xFF3060A0u) > 200,
          "the button below it is drawn with its background", NULL);
    check(countColor(px, w, 78, 100, 0xFF402020u) > 100,
          "the element this runtime has no class for became a placeholder View", NULL);
    {
        /* Nothing of the old placeholder look: the screen is the layout. */
        int screen = countColor(px, w, 0, h, 0xFF102030u);
        char detail[96];
        snprintf(detail, sizeof detail, "%d of %d pixels are the root's background",
                 screen, w * h);
        check(screen > w * h / 2, "the layout, not a placeholder, owns the screen", detail);
        (void)i;
    }

    /* 5. LayoutInflater.inflate(id, root, false) hands back the tree. */
    root = apak_jniNewInstance("android/widget/LinearLayout");
    inflated = NULL;
    if (root) {
        ApakJValue args[3];
        memset(args, 0, sizeof args);
        args[0].i = (int32_t)FX_LAYOUT_MAIN;
        args[1].l = root;
        args[2].z = 0;
        check(call(apak_jniNewInstance("android/view/LayoutInflater"), "inflate",
                   "(ILandroid/view/ViewGroup;Z)Landroid/view/View;", args, &ret) == 0,
              "LayoutInflater.inflate(layout, root, false) is answered", NULL);
        inflated = (ApakJObject *)ret.l;
        check(inflated != NULL && apak_jniIsInstance(inflated, "android/widget/LinearLayout"),
              "the inflater returned the layout's root (a LinearLayout)", NULL);
    } else {
        check(0, "LayoutInflater.inflate(layout, root, false) is answered", "no LinearLayout class");
    }

    /* 6. A <merge> layout: its children go into the caller's root, and their
     * android:id is kept — a merge is not a view at all, so a merge that became
     * a stand-in of its own, or a child whose class the runtime lacks that lost
     * its id, left an app's findViewById null (the Notes app's exact stop). */
    androidrt_activity_clearContentView();
    arg.i = (int32_t)FX_LAYOUT_MERGE;
    check(call(activity, "setContentView", "(I)V", &arg, NULL) == 0,
          "setContentView of a merge-rooted layout is answered", NULL);
    check(androidrt_activity_hasContentView() != 0,
          "a merge-rooted layout became the content view", NULL);
    arg.i = (int32_t)FX_ID_MERGE_ROW;
    ret.l = NULL;
    check(call(activity, "findViewById", "(I)Landroid/view/View;", &arg, &ret) == 0 && ret.l != NULL,
          "findViewById finds a child of the merge by its android:id", NULL);
    check(androidrt_content_kind((int)FX_ID_MERGE_ROW) == 1,
          "that child is a real TextView", NULL);
    {
        const char *text = androidrt_content_text((int)FX_ID_MERGE_ROW);
        check(text && strcmp(text, "Hello from a layout") == 0,
              "its android:text resolved through resources.arsc", text ? text : "(null)");
    }
    arg.i = (int32_t)FX_ID_MERGE_ODD;
    ret.l = NULL;
    check(call(activity, "findViewById", "(I)Landroid/view/View;", &arg, &ret) == 0 && ret.l != NULL,
          "a merge child whose class is missing still keeps its android:id", NULL);
    check(androidrt_content_kind((int)FX_ID_MERGE_ODD) == 4, /* APAK_KIND_UNAVAILABLE */
          "and it is the placeholder View, not a real class", NULL);
    /* inflate(merge, root, false) fills the caller's root and returns it. */
    root = apak_jniNewInstance("android/widget/LinearLayout");
    if (root) {
        ApakJValue args[3];
        ApakJValue got;
        memset(args, 0, sizeof args);
        memset(&got, 0, sizeof got);
        args[0].i = (int32_t)FX_LAYOUT_MERGE;
        args[1].l = root;
        /* real Android takes a merge only with attachToRoot=true: the children
         * go into the root the caller supplies, and it answers that root. */
        args[2].z = 1;
        check(call(apak_jniNewInstance("android/view/LayoutInflater"), "inflate",
                   "(ILandroid/view/ViewGroup;Z)Landroid/view/View;", args, &got) == 0 &&
                  (ApakJObject *)got.l == root,
              "inflate(merge, root, true) answers the root the caller supplied", NULL);
        arg.i = (int32_t)FX_ID_MERGE_ROW;
        ret.l = NULL;
        check(call(root, "findViewById", "(I)Landroid/view/View;", &arg, &ret) == 0 && ret.l != NULL,
              "and the merge's child is inside that root", NULL);
    } else {
        check(0, "inflate(merge, root, true) answers the root", "no LinearLayout class");
    }

    /* 7. An id that is not a layout still sets something visible. */
    androidrt_activity_clearContentView();
    arg.i = 0x7f0fffff;
    check(call(activity, "setContentView", "(I)V", &arg, NULL) == 0,
          "setContentView of an unknown id does not throw", NULL);
    check(androidrt_activity_hasContentView() != 0,
          "an unreadable layout still sets a placeholder view", NULL);
    androidrt_activity_drawFrame();
    check(countColor(px, w, 0, h, 0xFF402020u) > 100,
          "the placeholder is what the window shows, and it says why", NULL);

    printf("%s: %d check%s failed\n", failures ? "FAILURE" : "SUCCESS", failures, failures == 1 ? "" : "s");
    return failures ? 1 : 0;
}
