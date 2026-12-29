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
extern unsigned long androidrt_activity_framesDrawn(void);
extern void *androidrt_activity_contentView(void);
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

/* What a view's box shows: how many pixels are not the parent's background,
 * where the drawn ones start and end, and how many are the picture's blue
 * marker row. Rectangles are half-open: [l,r) x [t,b). */
typedef struct {
    int cover, minx, maxx, miny, maxy, blue;
} BoxStats;
static BoxStats boxStats(const uint32_t *px, int w, int l, int t, int r, int b, uint32_t bg) {
    BoxStats s;
    int x, y;
    memset(&s, 0, sizeof s);
    s.minx = s.miny = 1 << 30;
    s.maxx = s.maxy = -1;
    for (y = t; y < b; y++)
        for (x = l; x < r; x++) {
            uint32_t c = px[y * w + x];
            if (c == bg) continue;
            s.cover++;
            if (x < s.minx) s.minx = x;
            if (x > s.maxx) s.maxx = x;
            if (y < s.miny) s.miny = y;
            if (y > s.maxy) s.maxy = y;
            if (c == 0xFF0000FFu) s.blue++;
        }
    return s;
}
static int nearf(float a, float b) { return a > b - 0.001f && a < b + 0.001f; }
static int nearColor(uint32_t got, uint32_t want, int tol) {
    int i;
    for (i = 0; i < 32; i += 8) {
        int d = (int)((got >> i) & 0xffu) - (int)((want >> i) & 0xffu);
        if (d < 0) d = -d;
        if (d > tol) return 0;
    }
    return 1;
}
static int getInt(ApakJObject *o, const char *name, int *out) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (!o || call(o, name, "()I", NULL, &r) != 0) return 0;
    *out = r.i;
    return 1;
}
static int getFloat(ApakJObject *o, const char *name, float *out) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (!o || call(o, name, "()F", NULL, &r) != 0) return 0;
    *out = r.f;
    return 1;
}
/* An n×n bitmap built in code: `fill` everywhere, the last row blue and the
 * last column yellow, so where a scale type puts each edge is readable in
 * the framebuffer. */
static ApakJObject *newBitmap(int n, uint32_t fill) {
    ApakJClass *cls = apak_jniFindClass("android/graphics/Bitmap");
    ApakJValue a[3], r;
    ApakJObject *bm;
    int x, y;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].i = n;
    a[1].i = n;
    a[2].l = NULL; /* the config is not what a software bitmap holds */
    if (!cls || apak_jniVmCallStatic(NULL, cls, "createBitmap",
                                     "(IILandroid/graphics/Bitmap$Config;)Landroid/graphics/Bitmap;", a, &r) != 0)
        return NULL;
    bm = (ApakJObject *)r.l;
    if (!bm) return NULL;
    for (y = 0; y < n; y++)
        for (x = 0; x < n; x++) {
            ApakJValue pa[3];
            uint32_t c = fill;
            if (y == n - 1) c = 0xFF0000FFu;
            if (x == n - 1) c = 0xFFFFFF00u;
            memset(pa, 0, sizeof pa);
            pa[0].i = x;
            pa[1].i = y;
            pa[2].i = (int32_t)c;
            call(bm, "setPixel", "(III)V", pa, NULL);
        }
    return bm;
}
static ApakJObject *scaleTypeConst(const char *name) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet("android/widget/ImageView$ScaleType", name, &v) != 0) return NULL;
    return (ApakJObject *)v.l;
}
static ApakJObject *scaleTypeValueOf(const char *name) {
    ApakJClass *cls = apak_jniFindClass("android/widget/ImageView$ScaleType");
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = apak_jniNewString(name);
    if (!cls || apak_jniVmCallStatic(NULL, cls, "valueOf",
                                     "(Ljava/lang/String;)Landroid/widget/ImageView$ScaleType;", a, &r) != 0)
        return NULL;
    return (ApakJObject *)r.l;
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

    /* 1b. A class the app declares, with the hierarchy it declares. A real APK's
     *     DEX is read into the class table with its superclass and interfaces
     *     (apak_dexvmBind); this fixture ships no DEX, so the test states what a
     *     dex would: androidx's AppCompatTextView is a TextView that also
     *     implements TintableCompoundDrawablesView, and the layout names it. */
    {
        static const char *const ifaces[] = {"androidx/core/widget/TintableCompoundDrawablesView"};
        void *k = apak_jniVmDeclareClass("androidx/appcompat/widget/AppCompatTextView",
                                         "android/widget/TextView");
        check(k != NULL && apak_jniDeclareIfaces(k, ifaces, 1) == 1,
              "the app declares androidx's AppCompatTextView and the interface it implements", NULL);
    }

    activity = apak_jniNewInstance("android/app/Activity");
    check(activity != NULL, "the app's Activity exists", NULL);
    if (!activity) return 1;

    /* 2. setContentView(R.layout.main) — the id, not a tree. */
    arg.i = (int32_t)FX_LAYOUT_MAIN;
    check(call(activity, "setContentView", "(I)V", &arg, NULL) == 0,
          "Activity.setContentView(R.layout.main) is answered", NULL);
    check(androidrt_activity_hasContentView() != 0,
          "the inflated layout became the content view", NULL);

    /* 2b. The window owns a real decor tree. android.R.id.content names a content
     *     frame inside the decor — the view androidx adopts, pads, fits system
     *     windows and hangs its attach listener on — and the activity's content
     *     view was added under that frame, not hung off the window directly. */
    {
        ApakJValue a, r;
        void *window = NULL, *decor = NULL, *content = NULL;
        int kids = -1;
        memset(&a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        if (call(activity, "getWindow", "()Landroid/view/Window;", NULL, &r) == 0) window = r.l;
        check(window != NULL, "Activity.getWindow() answers a Window", NULL);
        memset(&r, 0, sizeof r);
        if (window && call(window, "getDecorView", "()Landroid/view/View;", NULL, &r) == 0) decor = r.l;
        check(decor != NULL, "Window.getDecorView() answers the window's decor", NULL);
        a.i = 0x01020002; /* android.R.id.content */
        memset(&r, 0, sizeof r);
        if (window && call(window, "findViewById", "(I)Landroid/view/View;", &a, &r) == 0) content = r.l;
        check(content != NULL, "Window.findViewById(android.R.id.content) answers the content frame", NULL);
        check(content != NULL && content != decor,
              "and the content frame is a view inside the decor, not the decor itself", NULL);
        memset(&r, 0, sizeof r);
        if (content && call(content, "getChildCount", "()I", NULL, &r) == 0) kids = (int)r.i;
        check(content && kids == 1, "the activity's content view sits under that content frame", NULL);
    }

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

    /* 3b. A tag a modern layout carries for a library widget. Android's own
     * AppCompat inflater inflates <androidx.appcompat.widget.AppCompatTextView>
     * as the framework TextView it wraps, so this runtime does the same rather
     * than leaving a placeholder where the app's text should be. */
    check(androidrt_content_kind((int)FX_ID_APPCOMPAT) == 1,
          "an <androidx.appcompat.widget.AppCompatTextView> is a real TextView", NULL);
    /* The view is the class the layout declares, not only the framework widget
     * that stands in for its behaviour, so a caller's cast answers from the
     * class_def androidx ships: its superclass chain and its interfaces. */
    arg.i = (int32_t)FX_ID_APPCOMPAT;
    if (call(activity, "findViewById", "(I)Landroid/view/View;", &arg, &ret) == 0 && ret.l) {
        ApakJObject *declared = (ApakJObject *)ret.l;
        const char *clsName = apak_jniClassName(apak_jniClassOf(declared));
        check(clsName && strcmp(clsName, "androidx/appcompat/widget/AppCompatTextView") == 0,
              "the inflated view is the class the layout declares", clsName);
        check(apak_jniIsInstance(declared, "android/widget/TextView"),
              "and it answers the superclass that class declares", NULL);
        check(apak_jniIsInstance(declared, "androidx/core/widget/TintableCompoundDrawablesView"),
              "and the interface its declared class implements", NULL);
    } else {
        check(0, "the inflated view is the class the layout declares", "findViewById answered null");
    }
    {
        const char *text = androidrt_content_text((int)FX_ID_APPCOMPAT);
        check(text && strcmp(text, "Hello from a layout") == 0,
              "and its android:text resolved through resources.arsc", text ? text : "(null)");
    }
    arg.i = (int32_t)FX_ID_APPCOMPAT;
    ret.l = NULL;
    check(call(activity, "findViewById", "(I)Landroid/view/View;", &arg, &ret) == 0 && ret.l != NULL,
          "findViewById finds the aliased widget by its android:id", NULL);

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

    /* 4b. android:alpha — the layout fades one view, and the framebuffer
     * shows that view composited with what is behind it, not in its own
     * colour and not replaced by the background either. Then View.setAlpha
     * and getAlpha round-trip, out-of-range values clamp the Android way, and
     * the drawing follows the value rather than only storing it. */
    {
        ApakJObject *faded = NULL;
        int ftop = 0, fh = 0, fleft = 0;
        arg.i = (int32_t)FX_ID_FADED;
        ret.l = NULL;
        check(call(activity, "findViewById", "(I)Landroid/view/View;", &arg, &ret) == 0 && ret.l != NULL,
              "findViewById finds the view the layout fades", NULL);
        faded = (ApakJObject *)ret.l;

        {
            float a0 = -1.0f;
            check(faded && getFloat(faded, "getAlpha", &a0) && nearf(a0, 0.5f),
                  "android:alpha=\".5\" in the layout reads back from getAlpha()", NULL);
        }
        check(faded && getInt(faded, "getTop", &ftop) && getInt(faded, "getHeight", &fh) &&
                  getInt(faded, "getLeft", &fleft) && fh == 20,
              "the faded view is the 20dp band the layout gave it", NULL);
        {
            uint32_t blended = px[(ftop + 2) * w + fleft + 1];
            char detail[160];
            snprintf(detail, sizeof detail, "got 0x%08X at (%d,%d)", blended, fleft + 1, ftop + 2);
            /* 0.5 alpha of 0xFF4080C0 over the root's 0xFF102030 */
            check(nearColor(blended, 0xFF285078u, 3) && blended != 0xFF4080C0u && blended != 0xFF102030u,
                  "a half-transparent view is composited with what is behind it", detail);
            check(countColor(px, w, ftop, ftop + fh, 0xFF285078u) > 200,
                  "the whole faded band is the blend, not just one pixel", NULL);
            check(countColor(px, w, ftop, ftop + fh, 0xFF4080C0u) == 0,
                  "none of the band is drawn at full opacity", NULL);
        }
        if (faded) {
            float a = 0.0f;
            ApakJValue sa[1];
            /* Android clamps: a fade that overshoots is opaque, a negative one
             * is invisible, and getAlpha answers the clamped value. */
            memset(sa, 0, sizeof sa);
            sa[0].f = 2.0f;
            call(faded, "setAlpha", "(F)V", sa, NULL);
            check(getFloat(faded, "getAlpha", &a) && nearf(a, 1.0f),
                  "setAlpha(2) clamps to 1 and getAlpha() answers 1", NULL);
            androidrt_activity_drawFrame();
            check(px[ftop * w + fleft + 1] == 0xFF4080C0u, "an opaque view draws its own colour again", NULL);

            memset(sa, 0, sizeof sa);
            sa[0].f = -0.5f;
            call(faded, "setAlpha", "(F)V", sa, NULL);
            check(getFloat(faded, "getAlpha", &a) && nearf(a, 0.0f),
                  "setAlpha(-0.5) clamps to 0 and getAlpha() answers 0", NULL);
            androidrt_activity_drawFrame();
            check(px[ftop * w + fleft + 1] == 0xFF102030u, "a fully transparent view lets the background through", NULL);

            memset(sa, 0, sizeof sa);
            sa[0].f = 0.25f;
            call(faded, "setAlpha", "(F)V", sa, NULL);
            check(getFloat(faded, "getAlpha", &a) && nearf(a, 0.25f),
                  "setAlpha(0.25) round-trips through getAlpha()", NULL);
            memset(sa, 0, sizeof sa);
            sa[0].f = 1.0f;
            call(faded, "setAlpha", "(F)V", sa, NULL);
            androidrt_activity_drawFrame();
            check(px[ftop * w + fleft + 1] == 0xFF4080C0u,
                  "setAlpha(1) draws the view the way the layout's opaque one was", NULL);
        }
    }

    /* 4c. ImageView scale types. The layout names one from XML; setScaleType
     * and getScaleType take the whole standard enum; and the drawn picture is
     * where each scale type says it should be, read back from the pixels. The
     * picture is an 8x8 built in code (last row blue, last column yellow), so
     * its edges are visible: cropped means an edge is gone, letterboxed means
     * background on one side. */
    {
        static const struct {
            const char *name;
            int ord, cover, dx, dy, dw, dh; /* ord: ScaleType's own ordinal */
        } cases[] = {
            {"FIT_XY", 1, 200, 0, 0, 20, 10},    {"FIT_START", 2, 100, 0, 0, 10, 10},
            {"FIT_CENTER", 3, 100, 5, 0, 10, 10}, {"FIT_END", 4, 100, 10, 0, 10, 10},
            {"CENTER", 5, 64, 6, 1, 8, 8},        {"CENTER_CROP", 6, 200, 0, 0, 20, 10},
            {"MATRIX", 0, 64, 0, 0, 8, 8},
        };
        ApakJObject *photo = NULL, *bmp8;
        int bl = 0, bt = 0, bw = 0, bh = 0;

        arg.i = (int32_t)FX_ID_PHOTO;
        ret.l = NULL;
        check(call(activity, "findViewById", "(I)Landroid/view/View;", &arg, &ret) == 0 && ret.l != NULL,
              "findViewById finds the ImageView the layout declares", NULL);
        photo = (ApakJObject *)ret.l;
        check(photo && getInt(photo, "getLeft", &bl) && getInt(photo, "getTop", &bt) &&
                  getInt(photo, "getWidth", &bw) && getInt(photo, "getHeight", &bh) && bw == 20 && bh == 10,
              "the ImageView got the 20x10 box the layout asked for", NULL);

        /* the layout's own android:scaleType, before anything sets one */
        {
            ApakJValue got;
            memset(&got, 0, sizeof got);
            check(photo && call(photo, "getScaleType", "()Landroid/widget/ImageView$ScaleType;", NULL, &got) == 0 &&
                      got.l != NULL && got.l == scaleTypeConst("CENTER_CROP"),
                  "android:scaleType=\"centerCrop\" from the layout reads back from getScaleType()", NULL);
        }

        bmp8 = newBitmap(8, 0xFF00FF00u);
        check(bmp8 != NULL, "a Bitmap built in code exists to scale", NULL);
        if (photo && bmp8) {
            for (i = 0; i < (int)(sizeof cases / sizeof cases[0]); i++) {
                ApakJValue sa[1], got;
                BoxStats s;
                char label[240], detail[200];
                memset(sa, 0, sizeof sa);
                sa[0].l = scaleTypeConst(cases[i].name);
                call(photo, "setScaleType", "(Landroid/widget/ImageView$ScaleType;)V", sa, NULL);
                memset(sa, 0, sizeof sa);
                sa[0].l = bmp8;
                call(photo, "setImageBitmap", "(Landroid/graphics/Bitmap;)V", sa, NULL);
                androidrt_activity_drawFrame();
                s = boxStats(px, w, bl, bt, bl + bw, bt + bh, 0xFF102030u);
                /* the picture inside the box is opaque, so the parent's
                 * background cannot show through it */
                snprintf(label, sizeof label, "setScaleType(%s) draws the picture at +%d+%d, %dx%d",
                         cases[i].name, cases[i].dx, cases[i].dy, cases[i].dw, cases[i].dh);
                snprintf(detail, sizeof detail,
                         "cover %d (want %d), x %d..%d (want %d..%d), y %d..%d (want %d..%d)", s.cover,
                         cases[i].cover, s.minx - bl, s.maxx - bl, cases[i].dx, cases[i].dx + cases[i].dw - 1,
                         s.miny - bt, s.maxy - bt, cases[i].dy, cases[i].dy + cases[i].dh - 1);
                check(s.cover == cases[i].cover && s.minx == bl + cases[i].dx && s.maxx == bl + cases[i].dx + cases[i].dw - 1 &&
                          s.miny == bt + cases[i].dy && s.maxy == bt + cases[i].dy + cases[i].dh - 1,
                      label, detail);

                memset(&got, 0, sizeof got);
                snprintf(label, sizeof label, "getScaleType() answers %s after setScaleType()", cases[i].name);
                check(call(photo, "getScaleType", "()Landroid/widget/ImageView$ScaleType;", NULL, &got) == 0 &&
                          got.l == scaleTypeConst(cases[i].name),
                      label, NULL);
                snprintf(label, sizeof label, "and that constant's name() and ordinal() are its own");
                {
                    ApakJValue nm;
                    int ord = -1, rcn;
                    char det[160];
                    memset(&nm, 0, sizeof nm);
                    rcn = call((ApakJObject *)got.l, "name", "()Ljava/lang/String;", NULL, &nm);
                    getInt((ApakJObject *)got.l, "ordinal", &ord);
                    snprintf(det, sizeof det, "name rc %d -> %s, ordinal %d", rcn,
                             nm.l ? apak_jniStringUtf((ApakJObject *)nm.l) : "(null)", ord);
                    check(rcn == 0 && nm.l && strcmp(apak_jniStringUtf((ApakJObject *)nm.l), cases[i].name) == 0 &&
                              ord == cases[i].ord,
                          label, det);
                }
                if (strcmp(cases[i].name, "CENTER_CROP") == 0)
                    check(s.blue == 0, "CENTER_CROP fills the box by cropping the picture's edges away", NULL);
                if (strcmp(cases[i].name, "FIT_XY") == 0)
                    check(s.blue > 0, "FIT_XY stretches the whole picture into the box", NULL);
            }

            /* The eighth constant needs a picture smaller than its view to be
             * told apart from FIT_CENTER: it must not enlarge it. */
            {
                ApakJObject *small = newBitmap(4, 0xFFFF00FFu);
                ApakJValue sa[1];
                BoxStats s;
                memset(sa, 0, sizeof sa);
                sa[0].l = scaleTypeConst("CENTER_INSIDE");
                call(photo, "setScaleType", "(Landroid/widget/ImageView$ScaleType;)V", sa, NULL);
                memset(sa, 0, sizeof sa);
                sa[0].l = small;
                call(photo, "setImageBitmap", "(Landroid/graphics/Bitmap;)V", sa, NULL);
                androidrt_activity_drawFrame();
                s = boxStats(px, w, bl, bt, bl + bw, bt + bh, 0xFF102030u);
                check(small != NULL && s.cover == 16 && s.minx == bl + 8 && s.maxx == bl + 11 &&
                          s.miny == bt + 3 && s.maxy == bt + 6,
                      "CENTER_INSIDE centres a small picture and does not enlarge it", NULL);
            }

            /* An unknown value is refused without crashing and without
             * changing what the view had; valueOf throws as Android's does. */
            {
                ApakJValue na[1], got;
                ApakJObject *kept = scaleTypeConst("CENTER_INSIDE");
                memset(na, 0, sizeof na);
                call(photo, "setScaleType", "(Landroid/widget/ImageView$ScaleType;)V", na, NULL);
                memset(&got, 0, sizeof got);
                check(call(photo, "getScaleType", "()Landroid/widget/ImageView$ScaleType;", NULL, &got) == 0 &&
                          got.l != NULL && got.l == kept,
                      "setScaleType(null) does not crash and keeps the previous scale type", NULL);
            }
            {
                ApakJClass *cls = apak_jniFindClass("android/widget/ImageView$ScaleType");
                ApakJValue a2[1], r2;
                char detail[128];
                memset(a2, 0, sizeof a2);
                memset(&r2, 0, sizeof r2);
                a2[0].l = apak_jniNewString("SIDEWAYS");
                apak_jniVmCallStatic(NULL, cls, "valueOf",
                                     "(Ljava/lang/String;)Landroid/widget/ImageView$ScaleType;", a2, &r2);
                snprintf(detail, sizeof detail, "valueOf answered %s", r2.l ? "an object" : "null");
                check(r2.l == NULL && apak_jniExceptionPending(apak_jniMainEnv()) != 0,
                      "ScaleType.valueOf(\"SIDEWAYS\") throws IllegalArgumentException, as Android's does", detail);
                apak_jniExceptionReport(apak_jniMainEnv(), "layoutinflate_test");
                memset(&r2, 0, sizeof r2);
                memset(a2, 0, sizeof a2);
                a2[0].l = apak_jniNewString("FIT_END");
                apak_jniVmCallStatic(NULL, cls, "valueOf",
                                     "(Ljava/lang/String;)Landroid/widget/ImageView$ScaleType;", a2, &r2);
                check(r2.l != NULL && (ApakJObject *)r2.l == scaleTypeConst("FIT_END"),
                      "and valueOf(\"FIT_END\") answers the same constant == would", NULL);
            }
            /* values(): the eight constants in ordinal order — the array an
             * app iterates or switches over — each one the very object its
             * static field and valueOf answer with. */
            {
                static const char *const order[] = {"MATRIX", "FIT_XY", "FIT_START", "FIT_CENTER",
                                                    "FIT_END", "CENTER", "CENTER_CROP", "CENTER_INSIDE"};
                ApakJClass *cls = apak_jniFindClass("android/widget/ImageView$ScaleType");
                ApakJValue r3;
                int k, ok = 1, n = -1;
                char detail[240];
                memset(&r3, 0, sizeof r3);
                apak_jniVmCallStatic(NULL, cls, "values", "()[Landroid/widget/ImageView$ScaleType;", NULL, &r3);
                if (r3.l) n = apak_jniArrayCount((ApakJObject *)r3.l);
                snprintf(detail, sizeof detail, "values() answered %d entries", n);
                check(n == 8, "ScaleType.values() answers the eight standard constants", detail);
                detail[0] = '\0';
                if (n == 8) {
                    for (k = 0; k < 8; k++) {
                        ApakJObject *e = apak_jniArrayGet((ApakJObject *)r3.l, k);
                        ApakJValue nm;
                        int ord = -1;
                        size_t before = strlen(detail);
                        memset(&nm, 0, sizeof nm);
                        if (!e || e != scaleTypeConst(order[k]) || e != scaleTypeValueOf(order[k])) ok = 0;
                        if (e && (call(e, "name", "()Ljava/lang/String;", NULL, &nm) != 0 || !nm.l ||
                                  strcmp(apak_jniStringUtf((ApakJObject *)nm.l), order[k]) != 0))
                            ok = 0;
                        if (e && !getInt(e, "ordinal", &ord)) ok = 0;
                        if (ord != k) ok = 0;
                        if (!ok && before == strlen(detail))
                            snprintf(detail, sizeof detail, "entry %d is not %s", k, order[k]);
                    }
                }
                check(n == 8 && ok,
                      "each entry is that constant, in order: name, ordinal, static field and valueOf agree",
                      n == 8 ? (detail[0] ? detail : NULL) : "values() did not answer eight entries");
            }
        }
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

    /* 8. This pass's behaviours. androidx's WindowInsetsCompat reflects on
     * android.view.WindowInsets through Object.getClass() and then through the
     * Class's superclass and declared members; a null Class there threw inside
     * AppCompatDelegateImpl.createSubDecor, which is what this runtime now
     * answers with real metadata. */
    {
        ApakJObject *insets = apak_jniNewInstance("android/view/WindowInsets");
        ApakJValue r;
        memset(&r, 0, sizeof r);
        check(insets != NULL && call(insets, "getClass", "()Ljava/lang/Class;", NULL, &r) == 0 && r.l != NULL,
              "Object.getClass on a framework object answers its Class, not null", NULL);
        if (insets && r.l) {
            ApakJObject *cls = (ApakJObject *)r.l;
            ApakJValue s, f, g;
            memset(&s, 0, sizeof s);
            memset(&f, 0, sizeof f);
            memset(&g, 0, sizeof g);
            {
                const char *supName = NULL;
                ApakJValue sn;
                memset(&sn, 0, sizeof sn);
                if (call(cls, "getSuperclass", "()Ljava/lang/Class;", NULL, &s) == 0 && s.l &&
                    call((ApakJObject *)s.l, "getName", "()Ljava/lang/String;", NULL, &sn) == 0 && sn.l)
                    supName = apak_jniStringUtf((ApakJObject *)sn.l);
                check(supName && (strcmp(supName, "java/lang/Object") == 0 || strcmp(supName, "java.lang.Object") == 0),
                      "Class.getSuperclass of a framework class is its real superclass",
                      supName ? supName : "(null)");
            }
            {
                ApakJValue a;
                memset(&a, 0, sizeof a);
                a.l = apak_jniNewString("mInsetLeft");
                check(call(cls, "getDeclaredField", "(Ljava/lang/String;)Ljava/lang/reflect/Field;", &a, &f) == 0 &&
                          f.l != NULL,
                      "Class.getDeclaredField finds a framework class's real field", NULL);
                if (f.l) {
                    ApakJValue fa;
                    memset(&fa, 0, sizeof fa);
                    fa.l = insets;
                    check(call((ApakJObject *)f.l, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", &fa, &g) == 0,
                          "and Field.get reads it off the instance", NULL);
                }
            }
        }
    }

    /* 9. A completed setContentView: the app's own activity, the window's
     * content frame, and the app's root with its children inside it. */
    {
        ApakJObject *frameView = NULL, *rootView = NULL;
        ApakJValue r;
        char detail[160];
        int kids = -1, depth = -1;
        androidrt_activity_clearContentView();
        arg.i = (int32_t)FX_LAYOUT_MAIN;
        check(call(activity, "setContentView", "(I)V", &arg, NULL) == 0 && androidrt_activity_hasContentView() != 0,
              "the activity's setContentView completed and installed its root", NULL);
        memset(&r, 0, sizeof r);
        if (call(activity, "getWindow", "()Landroid/view/Window;", NULL, &r) == 0 && r.l) {
            ApakJObject *win = (ApakJObject *)r.l;
            arg.i = 0x01020002; /* android.R.id.content */
            memset(&r, 0, sizeof r);
            if (call(win, "findViewById", "(I)Landroid/view/View;", &arg, &r) == 0) frameView = (ApakJObject *)r.l;
        }
        if (frameView) getInt(frameView, "getChildCount", &kids);
        rootView = frameView ? (ApakJObject *)androidrt_activity_contentView() : NULL;
        if (rootView) getInt(rootView, "getChildCount", &depth);
        snprintf(detail, sizeof detail, "frame %s, %d child(ren); root %s, %d child(ren)",
                 frameView ? "found" : "missing", kids, rootView ? "found" : "missing", depth);
        check(frameView && kids == 1 && rootView && depth > 0,
              "the activity's view tree is under android.R.id.content, with its children", detail);
    }

    /* 10. Frames were drawn with that tree: the counter moves once per draw and
     * the frame is the layout's colours, not one cleared colour. */
    {
        unsigned long before = androidrt_activity_framesDrawn();
        uint32_t *fpx;
        int fw = 0, fh = 0, distinct = 0, i, j;
        androidrt_activity_drawFrame();
        androidrt_activity_drawFrame();
        check(androidrt_activity_framesDrawn() == before + 2,
              "the frame counter counts one frame per draw of the window", NULL);
        fpx = androidrt_canvas_pixels(&fw, &fh);
        for (i = 0; fpx && i < fw * fh; i += 7) {
            int seen = 0;
            for (j = 0; j < i; j += 7)
                if (fpx[j] == fpx[i]) { seen = 1; break; }
            if (!seen) distinct++;
        }
        check(fpx != NULL && distinct > 1,
              "the drawn frame holds the view tree's own colours, not one cleared colour", NULL);
    }

    /* 11. The members a modern Compose/edge-to-edge start-up asked for: the
     * ViewGroup clip flags ComposeView sets, View.isAttachedToWindow,
     * WindowInsetsController.setSystemBarsAppearance and WindowManager
     * LayoutParams.layoutInDisplayCutoutMode. Each was a phantom member in
     * Phony v2.7's launch log; each is now a real member with its state. */
    {
        ApakJObject *group = apak_jniNewInstance("android/widget/FrameLayout");
        ApakJObject *fresh = apak_jniNewInstance("android/widget/TextView");
        ApakJObject *win = NULL, *ctl = NULL, *attrs = NULL, *rootView = NULL;
        ApakJValue a[2], r, lv;
        memset(&r, 0, sizeof r);
        check(group && call(group, "getClipChildren", "()Z", NULL, &r) == 0 && r.z == 1,
              "ViewGroup clipping children is on by default, as Android's is", NULL);
        memset(&a, 0, sizeof a);
        a[0].z = 0;
        call(group, "setClipChildren", "(Z)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(group && call(group, "getClipChildren", "()Z", NULL, &r) == 0 && r.z == 0,
              "setClipChildren(false), what ComposeView sets, reads back from getClipChildren()", NULL);
        memset(&r, 0, sizeof r);
        check(group && call(group, "getClipToPadding", "()Z", NULL, &r) == 0 && r.z == 1,
              "ViewGroup clipping to padding is on by default", NULL);
        memset(&a, 0, sizeof a);
        a[0].z = 0;
        call(group, "setClipToPadding", "(Z)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(group && call(group, "getClipToPadding", "()Z", NULL, &r) == 0 && r.z == 0,
              "and setClipToPadding(false) reads back from getClipToPadding()", NULL);
        memset(&r, 0, sizeof r);
        check(fresh && call(fresh, "isAttachedToWindow", "()Z", NULL, &r) == 0 && r.z == 0,
              "a view built in code is not attached to a window yet", NULL);
        rootView = (ApakJObject *)androidrt_activity_contentView();
        memset(&r, 0, sizeof r);
        check(rootView && call(rootView, "isAttachedToWindow", "()Z", NULL, &r) == 0 && r.z == 1,
              "and the activity's content view is attached to the window after setContentView", NULL);
        memset(&r, 0, sizeof r);
        if (call(activity, "getWindow", "()Landroid/view/Window;", NULL, &r) == 0) win = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        if (win && call(win, "getInsetsController", "()Landroid/view/WindowInsetsController;", NULL, &r) == 0)
            ctl = (ApakJObject *)r.l;
        check(ctl && apak_jniIsInstance(ctl, "android/view/WindowInsetsController"),
              "Window.getInsetsController answers a real WindowInsetsController", NULL);
        memset(&a, 0, sizeof a);
        a[0].i = 8; /* APPEARANCE_LIGHT_STATUS_BARS */
        a[1].i = 8;
        memset(&r, 0, sizeof r);
        check(ctl && call(ctl, "setSystemBarsAppearance", "(II)V", a, NULL) == 0,
              "WindowInsetsController.setSystemBarsAppearance is a real member", NULL);
        memset(&r, 0, sizeof r);
        check(ctl && call(ctl, "getSystemBarsAppearance", "()I", NULL, &r) == 0 && r.i == 8,
              "and the appearance bits it was given are stored", NULL);
        memset(&a, 0, sizeof a);
        a[0].i = 0;
        a[1].i = 8;
        call(ctl, "setSystemBarsAppearance", "(II)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(ctl && call(ctl, "getSystemBarsAppearance", "()I", NULL, &r) == 0 && r.i == 0,
              "and a clear masked to those bits removes them", NULL);
        memset(&r, 0, sizeof r);
        if (win && call(win, "getAttributes", "()Landroid/view/WindowManager$LayoutParams;", NULL, &r) == 0)
            attrs = (ApakJObject *)r.l;
        memset(&lv, 0, sizeof lv);
        check(attrs && apak_jniFieldGet(attrs, "layoutInDisplayCutoutMode", &lv) == 0 && lv.i == 0,
              "Window attributes answer layoutInDisplayCutoutMode with Android's default 0", NULL);
        memset(&lv, 0, sizeof lv);
        lv.i = 3; /* LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS */
        check(attrs && apak_jniFieldSet(attrs, "layoutInDisplayCutoutMode", lv) == 0,
              "and WindowManager.LayoutParams accepts the cutout mode edge-to-edge writes", NULL);
        memset(&lv, 0, sizeof lv);
        check(attrs && apak_jniFieldGet(attrs, "layoutInDisplayCutoutMode", &lv) == 0 && lv.i == 3,
              "and the mode edge-to-edge writes back is the value a later read gets", NULL);
    }

    /* 12. Round thirty-seven: the reflection, boxing, thread-local, charset,
     * animation and Android service members that Flashlight and ffupdater
     * asked for during launch. Each check drives the runtime member itself. */
    {
        ApakJObject *inst = NULL, *cls = NULL, *arr = NULL, *item = NULL, *sb = NULL;
        ApakJObject *sbCls = NULL, *tvCls = NULL, *btnCls = NULL, *tv = NULL, *btn = NULL;
        ApakJObject *va = NULL, *fa = NULL, *sl = NULL, *it = NULL, *tl = NULL, *val = NULL;
        ApakJObject *o = NULL, *ce = NULL, *cause = NULL, *empty = NULL, *pt = NULL, *dc = NULL;
        ApakJObject *charset = NULL, *app = NULL;
        ApakJObject **items = NULL;
        ApakJValue a[3], r, v;
        const char *s = NULL;
        int cnt = 0, len = 0, ok;

        memset(&a, 0, sizeof a);
        a[0].i = 7;
        memset(&r, 0, sizeof r);
        apak_jniCallStaticMethod(apak_jniMainEnv(), "java/lang/Integer", "valueOf",
                                 "(I)Ljava/lang/Integer;", a, &r);
        inst = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        if (call(inst, "getClass", "()Ljava/lang/Class;", NULL, &r) == 0) cls = (ApakJObject *)r.l;
        memset(&a, 0, sizeof a);
        a[0].l = apak_jniNewString("MAX_VALUE");
        memset(&r, 0, sizeof r);
        call(cls, "getDeclaredField", "(Ljava/lang/String;)Ljava/lang/reflect/Field;", a, &r);
        item = (ApakJObject *)r.l;
        memset(&a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        call(item, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", a, &r);
        memset(&v, 0, sizeof v);
        check(r.l && apak_jniIsInstance((ApakJObject *)r.l, "java/lang/Integer") &&
                  call((ApakJObject *)r.l, "intValue", "()I", NULL, &v) == 0 && v.i == 2147483647,
              "Field.get of a static int field answers a boxed Integer with its value", NULL);

        tv = apak_jniNewInstance("android/widget/TextView");
        btn = apak_jniNewInstance("android/widget/Button");
        memset(&r, 0, sizeof r);
        if (call(tv, "getClass", "()Ljava/lang/Class;", NULL, &r) == 0) tvCls = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        if (call(btn, "getClass", "()Ljava/lang/Class;", NULL, &r) == 0) btnCls = (ApakJObject *)r.l;
        memset(&a, 0, sizeof a);
        a[0].l = btnCls;
        memset(&r, 0, sizeof r);
        call(tvCls, "isAssignableFrom", "(Ljava/lang/Class;)Z", a, &r);
        check(r.z == 1, "Class.isAssignableFrom says a Button is a TextView", NULL);
        memset(&a, 0, sizeof a);
        a[0].l = tvCls;
        memset(&r, 0, sizeof r);
        call(btnCls, "isAssignableFrom", "(Ljava/lang/Class;)Z", a, &r);
        check(r.z == 0, "and says a TextView is not a Button", NULL);

        sb = apak_jniNewInstance("java/lang/StringBuilder");
        memset(&r, 0, sizeof r);
        if (call(sb, "getClass", "()Ljava/lang/Class;", NULL, &r) == 0) sbCls = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        call(sbCls, "getConstructors", "()[Ljava/lang/reflect/Constructor;", NULL, &r);
        arr = (ApakJObject *)r.l;
        items = arr ? (ApakJObject **)apak_jniArrayData(arr, &cnt, NULL) : NULL;
        ok = arr && cnt > 0 && items && items[0];
        if (ok) {
            item = items[0];
            memset(&r, 0, sizeof r);
            call(item, "getParameterTypes", "()[Ljava/lang/Class;", NULL, &r);
            pt = (ApakJObject *)r.l;
            ok = pt != NULL;
        }
        check(ok, "Class.getConstructors lists StringBuilder's constructors with parameter types", NULL);
        memset(&v, 0, sizeof v);
        call(item, "getModifiers", "()I", NULL, &v);
        memset(&r, 0, sizeof r);
        call(item, "getDeclaringClass", "()Ljava/lang/Class;", NULL, &r);
        dc = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        call(dc, "getName", "()Ljava/lang/String;", NULL, &r);
        if (r.l) s = apak_jniStringUtf((ApakJObject *)r.l);
        check(item && v.i == 1 && s && (strcmp(s, "java/lang/StringBuilder") == 0 ||
                                       strcmp(s, "java.lang.StringBuilder") == 0),
              "a constructor knows its declaring class and public modifier", NULL);
        empty = apak_jniNewArray('L', 0, "java/lang/Class");
        memset(&a, 0, sizeof a);
        a[0].l = empty;
        memset(&r, 0, sizeof r);
        call(sbCls, "getDeclaredConstructor", "([Ljava/lang/Class;)Ljava/lang/reflect/Constructor;", a, &r);
        check(r.l != NULL, "Class.getDeclaredConstructor with no parameter types finds the no-arg constructor", NULL);

        memset(&a, 0, sizeof a);
        a[0].i = 1;
        memset(&r, 0, sizeof r);
        apak_jniCallStaticMethod(apak_jniMainEnv(), "java/lang/Integer", "numberOfLeadingZeros", "(I)I", a, &r);
        check(r.i == 31, "Integer.numberOfLeadingZeros answers 31 for 1", NULL);

        memset(&a, 0, sizeof a);
        a[0].l = apak_jniNewString("juka.no.such.property");
        a[1].j = 12345;
        memset(&r, 0, sizeof r);
        apak_jniCallStaticMethod(apak_jniMainEnv(), "java/lang/Long", "getLong",
                                 "(Ljava/lang/String;J)Ljava/lang/Long;", a, &r);
        memset(&v, 0, sizeof v);
        check(r.l && apak_jniIsInstance((ApakJObject *)r.l, "java/lang/Long") &&
                  call((ApakJObject *)r.l, "longValue", "()J", NULL, &v) == 0 && v.j == 12345,
              "Long.getLong with a missing name answers the default Long", NULL);

        tl = apak_jniNewInstance("java/lang/ThreadLocal");
        val = apak_jniNewString("stored");
        memset(&a, 0, sizeof a);
        a[0].l = val;
        call(tl, "set", "(Ljava/lang/Object;)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(tl, "get", "()Ljava/lang/Object;", NULL, &r);
        check(tl && r.l == val, "ThreadLocal.get reads back the object set on the same thread", NULL);

        fa = apak_jniNewArray('F', 2, NULL);
        {
            float *fp = fa ? (float *)apak_jniArrayData(fa, &len, NULL) : NULL;
            if (fp && len >= 2) {
                fp[0] = 0.0f;
                fp[1] = 1.0f;
            }
        }
        memset(&a, 0, sizeof a);
        a[0].l = fa;
        memset(&r, 0, sizeof r);
        apak_jniCallStaticMethod(apak_jniMainEnv(), "android/animation/ValueAnimator", "ofFloat",
                                 "([F)Landroid/animation/ValueAnimator;", a, &r);
        va = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        call(va, "getAnimatedValue", "()Ljava/lang/Object;", NULL, &r);
        memset(&v, 0, sizeof v);
        check(va && r.l && apak_jniIsInstance((ApakJObject *)r.l, "java/lang/Float") &&
                  call((ApakJObject *)r.l, "floatValue", "()F", NULL, &v) == 0 && nearf(v.f, 1.0f),
              "ValueAnimator.ofFloat holds the last value it was built from", NULL);
        call(va, "start", "()V", NULL, NULL);
        memset(&r, 0, sizeof r);
        call(va, "isRunning", "()Z", NULL, &r);
        memset(&v, 0, sizeof v);
        call(va, "getAnimatedFraction", "()F", NULL, &v);
        check(r.z == 1 && nearf(v.f, 1.0f), "ValueAnimator.start marks it running with fraction 1", NULL);

        memset(&a, 0, sizeof a);
        a[0].l = apak_jniNewString("UTF-8");
        memset(&r, 0, sizeof r);
        apak_jniCallStaticMethod(apak_jniMainEnv(), "java/nio/charset/Charset", "forName",
                                 "(Ljava/lang/String;)Ljava/nio/charset/Charset;", a, &r);
        charset = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        call(charset, "name", "()Ljava/lang/String;", NULL, &r);
        s = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
        check(charset && s && strcmp(s, "UTF-8") == 0,
              "Charset.forName(\"UTF-8\") names its charset UTF-8", NULL);
        memset(&a, 0, sizeof a);
        a[0].l = apak_jniNewString("UTF-8");
        memset(&r, 0, sizeof r);
        apak_jniCallStaticMethod(apak_jniMainEnv(), "java/nio/charset/Charset", "isSupported",
                                 "(Ljava/lang/String;)Z", a, &r);
        check(r.z == 1, "Charset.isSupported knows UTF-8", NULL);

        memset(&a, 0, sizeof a);
        a[0].l = sbCls;
        memset(&r, 0, sizeof r);
        apak_jniCallStaticMethod(apak_jniMainEnv(), "java/util/ServiceLoader", "load",
                                 "(Ljava/lang/Class;)Ljava/util/ServiceLoader;", a, &r);
        sl = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        call(sl, "iterator", "()Ljava/util/Iterator;", NULL, &r);
        it = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        call(it, "hasNext", "()Z", NULL, &r);
        check(sl && it && r.z == 0,
              "ServiceLoader.load answers a loader whose iterator has no providers", NULL);

        memset(&a, 0, sizeof a);
        a[0].j = 0;
        memset(&r, 0, sizeof r);
        apak_jniCallStaticMethod(apak_jniMainEnv(), "android/content/pm/PackageManager$PackageInfoFlags", "of",
                                 "(J)Landroid/content/pm/PackageManager$PackageInfoFlags;", a, &r);
        check(r.l && apak_jniIsInstance((ApakJObject *)r.l, "android/content/pm/PackageManager$PackageInfoFlags"),
              "PackageManager.PackageInfoFlags.of answers a real flags object", NULL);

        o = apak_jniNewInstance("android/graphics/drawable/ShapeDrawable");
        memset(&r, 0, sizeof r);
        call(o, "getPaint", "()Landroid/graphics/Paint;", NULL, &r);
        check(o && r.l != NULL, "ShapeDrawable.getPaint answers a Paint, not null", NULL);

        memset(&a, 0, sizeof a);
        a[0].l = apak_jniNewString("alarm");
        memset(&r, 0, sizeof r);
        call(activity, "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", a, &r);
        check(r.l && apak_jniIsInstance((ApakJObject *)r.l, "android/app/AlarmManager"),
              "Context.getSystemService(\"alarm\") answers a real AlarmManager", NULL);

        o = apak_jniNewInstance("android/graphics/drawable/LayerDrawable");
        memset(&r, 0, sizeof r);
        if (o) call(o, "getNumberOfLayers", "()I", NULL, &r);
        check(o && apak_jniIsInstance(o, "android/graphics/drawable/Drawable") && r.i == 0,
              "LayerDrawable is a Drawable with zero layers", NULL);

        memset(&r, 0, sizeof r);
        apak_jniCallStaticMethod(apak_jniMainEnv(), "java/lang/Thread", "currentThread",
                                 "()Ljava/lang/Thread;", NULL, &r);
        o = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        call(o, "getUncaughtExceptionHandler", "()Ljava/lang/Thread$UncaughtExceptionHandler;", NULL, &r);
        check(r.l && apak_jniIsInstance((ApakJObject *)r.l, "java/lang/Thread$UncaughtExceptionHandler"),
              "Thread.getUncaughtExceptionHandler answers the default handler", NULL);

        ce = apak_jniNewInstance("java/util/concurrent/CancellationException");
        cause = apak_jniNewInstance("java/lang/Throwable");
        memset(&a, 0, sizeof a);
        a[0].l = cause;
        memset(&r, 0, sizeof r);
        call(ce, "initCause", "(Ljava/lang/Throwable;)Ljava/lang/Throwable;", a, &r);
        check(ce && apak_jniIsInstance(ce, "java/lang/Exception") && r.l == ce,
              "CancellationException.initCause answers the exception it was given", NULL);

        memset(&a, 0, sizeof a);
        a[0].j = 1000000;
        ok = apak_jniCallStaticMethod(apak_jniMainEnv(), "java/util/concurrent/locks/LockSupport", "parkNanos",
                                      "(J)V", a, NULL);
        check(ok == 0, "LockSupport.parkNanos completes", NULL);

        memset(&r, 0, sizeof r);
        call(activity, "getApplication", "()Landroid/app/Application;", NULL, &r);
        app = (ApakJObject *)r.l;
        check(app != NULL && apak_jniIsInstance(app, "android/app/Application"),
              "Activity.getApplication answers the runtime's real Application", NULL);

        /* The corpus fixes: each one was a launch-path gap a real APK hit. */
        {
            ApakJObject *cls = NULL, *tm, *key, *val, *cs, *str;
            ApakJValue aa[2], sv, mv;
            memset(&r, 0, sizeof r);
            call(activity, "getClass", "()Ljava/lang/Class;", NULL, &r);
            cls = (ApakJObject *)r.l;
            memset(&aa, 0, sizeof aa);
            aa[0].l = activity;
            memset(&r, 0, sizeof r);
            call(cls, "cast", "(Ljava/lang/Object;)Ljava/lang/Object;", aa, &r);
            check(cls && r.l == activity, "Class.cast answers the object it was given", NULL);

            memset(&sv, 0, sizeof sv);
            memset(&mv, 0, sizeof mv);
            check(apak_jniStaticGet("java/io/File", "separator", &sv) == 0 && sv.l &&
                      apak_jniStaticGet("java/io/File", "pathSeparator", &mv) == 0 && mv.l,
                  "File.separator and File.pathSeparator are real strings", NULL);
            memset(&sv, 0, sizeof sv);
            check(apak_jniStaticGet("java/io/File", "separatorChar", &sv) == 0 && sv.c == '/',
                  "File.separatorChar is '/'", NULL);

            memset(&sv, 0, sizeof sv);
            check(apak_jniStaticGet("java/util/Locale", "ROOT", &sv) == 0 && sv.l,
                  "Locale.ROOT is a real Locale", NULL);
            str = apak_jniNewString("MiXeD");
            memset(&aa, 0, sizeof aa);
            aa[0].l = (ApakJObject *)sv.l;
            memset(&r, 0, sizeof r);
            call(str, "toLowerCase", "(Ljava/util/Locale;)Ljava/lang/String;", aa, &r);
            check(r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "mixed") == 0,
                  "String.toLowerCase(Locale) lowercases the text", NULL);

            tm = apak_jniNewInstance("java/util/TreeMap");
            key = apak_jniNewString("k");
            val = apak_jniNewString("v");
            memset(&aa, 0, sizeof aa);
            aa[0].l = key;
            aa[1].l = val;
            memset(&r, 0, sizeof r);
            call(tm, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", aa, &r);
            memset(&r, 0, sizeof r);
            call(tm, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", aa, &r);
            check(tm && r.l == val, "TreeMap.put/get keeps the value", NULL);

            memset(&aa, 0, sizeof aa);
            aa[0].i = 16;
            check(call(apak_jniNewInstance("java/util/ArrayList"), "ensureCapacity", "(I)V", aa, NULL) == 0,
                  "ArrayList.ensureCapacity completes", NULL);
            memset(&aa, 0, sizeof aa);
            aa[0].l = apak_jniNewString("tag");
            aa[1].i = 3;
            memset(&r, 0, sizeof r);
            check(apak_jniCallStaticMethod(apak_jniMainEnv(), "android/util/Log", "isLoggable",
                                           "(Ljava/lang/String;I)Z", aa, &r) == 0 && r.z == 1,
                  "Log.isLoggable answers true", NULL);

            memset(&sv, 0, sizeof sv);
            check(apak_jniStaticGet("java/nio/charset/StandardCharsets", "UTF_8", &sv) == 0 && sv.l,
                  "StandardCharsets.UTF_8 is a real Charset", NULL);
            memset(&aa, 0, sizeof aa);
            aa[0].l = NULL;
            aa[1].j = 1000000;
            check(apak_jniCallStaticMethod(apak_jniMainEnv(), "java/util/concurrent/locks/LockSupport",
                                           "parkNanos", "(Ljava/lang/Object;J)V", aa, NULL) == 0,
                  "LockSupport.parkNanos(Object,long) completes", NULL);

            str = apak_jniNewString("abcd");
            cs = apak_jniNewArray('C', 4, NULL);
            memset(&aa, 0, sizeof aa);
            aa[0].i = 1;
            aa[1].i = 3;
            aa[2].l = cs;
            aa[3].i = 0;
            check(call(str, "getChars", "(II[CI)V", aa, NULL) == 0 &&
                      apak_jniArrayData(cs, NULL, NULL) && ((uint16_t *)apak_jniArrayData(cs, NULL, NULL))[0] == 'b',
                  "String.getChars copies the requested range", NULL);

            memset(&sv, 0, sizeof sv);
            memset(&mv, 0, sizeof mv);
            if (apak_jniStaticGet("java/util/concurrent/TimeUnit", "SECONDS", &sv) == 0 &&
                apak_jniStaticGet("java/util/concurrent/TimeUnit", "MILLISECONDS", &mv) == 0) {
                memset(&aa, 0, sizeof aa);
                aa[0].j = 2;
                aa[1].l = (ApakJObject *)mv.l;
                memset(&r, 0, sizeof r);
                call((ApakJObject *)sv.l, "convert", "(JLjava/util/concurrent/TimeUnit;)J", aa, &r);
                check(r.j == 2000, "TimeUnit.convert reads the target unit from argument 1", NULL);
            }
        }
    }

    /* 13. Round thirty-eight: the runtime members Material Files needed to
     * draw its first frame (optional native libraries, resource names and
     * full-form getIdentifier, theme/style color state lists, Unsafe array
     * operations, java.net.URI, UUID, Class.getEnumConstants/getModifiers and
     * ViewGroup.addView(child, index)). */
    {
        ApakJObject *res = NULL, *cls = NULL, *unsafe = NULL, *oa = NULL, *ia = NULL, *la = NULL;
        ApakJObject *ta = NULL, *parent = NULL, *child = NULL, *attrs = NULL, *th = NULL;
        ApakJValue a[5], r, v;
        const char *txt = NULL;
        int mods = 0, ok = 0;

        memset(&a, 0, sizeof a);
        a[0].l = apak_jniNewString("hiddenapi");
        memset(&r, 0, sizeof r);
        check(apak_jniCallStaticMethod(apak_jniMainEnv(), "java/lang/System", "loadLibrary",
                                       "(Ljava/lang/String;)V", a, &r) == 0 &&
                  !apak_jniExceptionPending(apak_jniMainEnv()),
              "System.loadLibrary(\"hiddenapi\") is optional on the host and does not throw", NULL);
        check(apak_jniFindClass("java/lang/InternalError") != NULL,
              "java.lang.InternalError is a throwable class in the runtime table", NULL);

        memset(&r, 0, sizeof r);
        if (call(activity, "getResources", "()Landroid/content/res/Resources;", NULL, &r) == 0)
            res = (ApakJObject *)r.l;
        check(res != NULL, "Activity.getResources answers a Resources object", NULL);
        if (res) {
            memset(&a, 0, sizeof a);
            a[0].i = (int)FX_STRING_HELLO;
            memset(&r, 0, sizeof r);
            call(res, "getString", "(I)Ljava/lang/String;", a, &r);
            txt = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
            check(txt && strcmp(txt, "Hello from a layout") == 0,
                  "Resources.getString reads the APK string instead of resource_<id>", txt ? txt : "(null)");
            memset(&a, 0, sizeof a);
            a[0].i = (int)FX_STRING_HELLO;
            memset(&r, 0, sizeof r);
            call(res, "getResourceName", "(I)Ljava/lang/String;", a, &r);
            txt = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
            check(txt && strcmp(txt, "com.example.layoutfixture:string/hello") == 0,
                  "Resources.getResourceName answers package:type/entry", txt ? txt : "(null)");
            memset(&a, 0, sizeof a);
            a[0].i = (int)FX_STRING_HELLO;
            memset(&r, 0, sizeof r);
            call(res, "getResourceEntryName", "(I)Ljava/lang/String;", a, &r);
            txt = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
            check(txt && strcmp(txt, "hello") == 0,
                  "Resources.getResourceEntryName answers the entry name", txt ? txt : "(null)");
            memset(&a, 0, sizeof a);
            a[0].i = (int)FX_STRING_HELLO;
            memset(&r, 0, sizeof r);
            call(res, "getResourceTypeName", "(I)Ljava/lang/String;", a, &r);
            txt = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
            check(txt && strcmp(txt, "string") == 0,
                  "Resources.getResourceTypeName answers the type name", txt ? txt : "(null)");
            memset(&a, 0, sizeof a);
            a[0].l = apak_jniNewString("com.example.layoutfixture:string/hello");
            a[1].l = NULL;
            a[2].l = NULL;
            memset(&r, 0, sizeof r);
            call(res, "getIdentifier", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)I", a, &r);
            check(r.i == (int32_t)FX_STRING_HELLO,
                  "Resources.getIdentifier reads the full package:type/entry form with null type and package",
                  NULL);
        }

        memset(&r, 0, sizeof r);
        if (call(activity, "getClass", "()Ljava/lang/Class;", NULL, &r) == 0) cls = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        ok = cls && call(cls, "getModifiers", "()I", NULL, &r) == 0;
        mods = ok ? r.i : 0;
        check((mods & 0x1) && (mods & 0x8),
              "Class.getModifiers answers PUBLIC|STATIC for an app class", NULL);

        memset(&v, 0, sizeof v);
        ok = apak_jniStaticGet("java/util/concurrent/TimeUnit", "SECONDS", &v) == 0 && v.l;
        cls = NULL;
        if (ok) {
            memset(&r, 0, sizeof r);
            if (call((ApakJObject *)v.l, "getClass", "()Ljava/lang/Class;", NULL, &r) == 0) cls = (ApakJObject *)r.l;
        }
        memset(&r, 0, sizeof r);
        ok = cls && call(cls, "getEnumConstants", "()[Ljava/lang/Object;", NULL, &r) == 0 && r.l != NULL;
        {
            int32_t cnt = 0;
            ApakJObject **items = ok ? (ApakJObject **)apak_jniArrayData((ApakJObject *)r.l, &cnt, NULL) : NULL;
            ok = ok && cnt >= 2 && items && items[0] &&
                 apak_jniIsInstance(items[0], "java/util/concurrent/TimeUnit");
            check(ok, "Class.getEnumConstants answers the enum's constants array", NULL);
        }
        cls = (ApakJObject *)apak_jniFindClass("android/text/TextUtils$TruncateAt");
        memset(&r, 0, sizeof r);
        if (cls) call(cls, "getEnumConstants", "()[Ljava/lang/Object;", NULL, &r);
        {
            int32_t cnt = 0;
            ApakJObject **items = r.l ? (ApakJObject **)apak_jniArrayData((ApakJObject *)r.l, &cnt, NULL) : NULL;
            check(cls && r.l && cnt >= 3 && items && items[0] &&
                      apak_jniIsInstance(items[0], "android/text/TextUtils$TruncateAt"),
                  "Class.getEnumConstants gathers a framework enum's static constants (TruncateAt)", NULL);
        }

        memset(&v, 0, sizeof v);
        ok = apak_jniStaticGet("sun/misc/Unsafe", "theUnsafe", &v) == 0 && v.l;
        unsafe = ok ? (ApakJObject *)v.l : NULL;
        check(unsafe != NULL, "sun.misc.Unsafe.theUnsafe is a real Unsafe", NULL);
        if (unsafe) {
            ApakJObject *s1 = apak_jniNewString("one"), *s2 = apak_jniNewString("two");
            oa = apak_jniNewArray('L', 2, "java/lang/Object");
            ia = apak_jniNewArray('I', 2, NULL);
            la = apak_jniNewArray('J', 2, NULL);
            memset(&a, 0, sizeof a); a[0].l = oa; a[1].j = 16; a[2].l = s1;
            call(unsafe, "putObjectVolatile", "(Ljava/lang/Object;JLjava/lang/Object;)V", a, NULL);
            memset(&a, 0, sizeof a); a[0].l = oa; a[1].j = 16;
            memset(&r, 0, sizeof r);
            call(unsafe, "getObjectVolatile", "(Ljava/lang/Object;J)Ljava/lang/Object;", a, &r);
            check(r.l == s1, "Unsafe array putObjectVolatile/getObjectVolatile stores an object element", NULL);
            memset(&a, 0, sizeof a); a[0].l = oa; a[1].j = 16; a[2].l = s1; a[3].l = s2;
            memset(&r, 0, sizeof r);
            call(unsafe, "compareAndSwapObject",
                 "(Ljava/lang/Object;JLjava/lang/Object;Ljava/lang/Object;)Z", a, &r);
            ok = r.z == 1;
            memset(&a, 0, sizeof a); a[0].l = oa; a[1].j = 16;
            memset(&r, 0, sizeof r);
            call(unsafe, "getObjectVolatile", "(Ljava/lang/Object;J)Ljava/lang/Object;", a, &r);
            check(ok && r.l == s2, "Unsafe.compareAndSwapObject swaps an array element", NULL);
            memset(&a, 0, sizeof a); a[0].l = ia; a[1].j = 16; a[2].i = 7;
            call(unsafe, "putIntVolatile", "(Ljava/lang/Object;JI)V", a, NULL);
            memset(&a, 0, sizeof a); a[0].l = ia; a[1].j = 16; a[2].i = 7; a[3].i = 9;
            memset(&r, 0, sizeof r);
            call(unsafe, "compareAndSwapInt", "(Ljava/lang/Object;JII)Z", a, &r);
            ok = r.z == 1;
            memset(&a, 0, sizeof a); a[0].l = ia; a[1].j = 16;
            memset(&r, 0, sizeof r);
            call(unsafe, "getIntVolatile", "(Ljava/lang/Object;J)I", a, &r);
            check(ok && r.i == 9, "Unsafe compares and swaps an int array element", NULL);
            memset(&a, 0, sizeof a); a[0].l = la; a[1].j = 16; a[2].j = (int64_t)0x123456789LL;
            call(unsafe, "putLongVolatile", "(Ljava/lang/Object;JJ)V", a, NULL);
            memset(&a, 0, sizeof a); a[0].l = la; a[1].j = 16;
            a[2].j = (int64_t)0x123456789LL; a[3].j = (int64_t)0x12345678aLL;
            memset(&r, 0, sizeof r);
            call(unsafe, "compareAndSwapLong", "(Ljava/lang/Object;JJJ)Z", a, &r);
            ok = r.z == 1;
            memset(&a, 0, sizeof a); a[0].l = la; a[1].j = 16;
            memset(&r, 0, sizeof r);
            call(unsafe, "getLongVolatile", "(Ljava/lang/Object;J)J", a, &r);
            check(ok && r.j == (int64_t)0x12345678aLL,
                  "Unsafe compares and swaps a long array element", NULL);
        }

        {
            ApakJObject *uri = NULL;
            memset(&a, 0, sizeof a);
            a[0].l = apak_jniNewString("file:///storage/emulated/0");
            memset(&r, 0, sizeof r);
            apak_jniCallStaticMethod(apak_jniMainEnv(), "java/net/URI", "create",
                                     "(Ljava/lang/String;)Ljava/net/URI;", a, &r);
            uri = (ApakJObject *)r.l;
            check(uri != NULL, "java.net.URI.create builds a URI", NULL);
            if (uri) {
                memset(&r, 0, sizeof r);
                call(uri, "getScheme", "()Ljava/lang/String;", NULL, &r);
                txt = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
                check(txt && strcmp(txt, "file") == 0, "URI.getScheme answers file", txt ? txt : "(null)");
                memset(&r, 0, sizeof r);
                call(uri, "getPath", "()Ljava/lang/String;", NULL, &r);
                txt = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
                check(txt && strcmp(txt, "/storage/emulated/0") == 0,
                      "URI.getPath answers the path", txt ? txt : "(null)");
                memset(&r, 0, sizeof r);
                call(uri, "getHost", "()Ljava/lang/String;", NULL, &r);
                txt = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
                check(txt && strcmp(txt, "") == 0,
                      "URI.getHost answers an empty host for file:///", txt ? txt : "(null)");
            }
        }

        {
            ApakJObject *u = NULL, *u2 = NULL;
            memset(&r, 0, sizeof r);
            apak_jniCallStaticMethod(apak_jniMainEnv(), "java/util/UUID", "randomUUID",
                                     "()Ljava/util/UUID;", NULL, &r);
            u = (ApakJObject *)r.l;
            check(u != NULL, "java.util.UUID.randomUUID answers a UUID", NULL);
            if (u) {
                memset(&r, 0, sizeof r);
                call(u, "toString", "()Ljava/lang/String;", NULL, &r);
                txt = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
                check(txt && strlen(txt) == 36 && txt[8] == '-' && txt[13] == '-',
                      "UUID.toString answers the canonical 36-character string", txt ? txt : "(null)");
                if (txt && strlen(txt) == 36) {
                    memset(&a, 0, sizeof a);
                    a[0].l = apak_jniNewString(txt);
                    memset(&r, 0, sizeof r);
                    apak_jniCallStaticMethod(apak_jniMainEnv(), "java/util/UUID", "fromString",
                                             "(Ljava/lang/String;)Ljava/util/UUID;", a, &r);
                    u2 = (ApakJObject *)r.l;
                    memset(&a, 0, sizeof a);
                    a[0].l = u2;
                    memset(&r, 0, sizeof r);
                    ok = u2 && call(u, "equals", "(Ljava/lang/Object;)Z", a, &r) == 0 && r.z == 1;
                    check(ok, "UUID.fromString round-trips the same UUID", NULL);
                }
            }
        }

        {
            int32_t *vals;
            attrs = apak_jniNewArray('I', 2, NULL);
            vals = attrs ? (int32_t *)apak_jniArrayData(attrs, NULL, NULL) : NULL;
            if (vals) {
                vals[0] = (int32_t)FX_ATTR_TEXTCOLOR;
                vals[1] = (int32_t)FX_ATTR_BACKGROUND;
            }
            memset(&a, 0, sizeof a);
            a[0].i = (int32_t)FX_STYLE_THEME;
            a[1].l = attrs;
            memset(&r, 0, sizeof r);
            ok = call(activity, "obtainStyledAttributes", "(I[I)Landroid/content/res/TypedArray;", a, &r) == 0 &&
                 r.l != NULL;
            ta = ok ? (ApakJObject *)r.l : NULL;
            check(ta != NULL, "obtainStyledAttributes(style, attrs) answers a TypedArray for the fixture style",
                  NULL);
            if (ta) {
                memset(&a, 0, sizeof a); a[0].i = 0; a[1].i = 0;
                memset(&r, 0, sizeof r);
                call(ta, "getColor", "(II)I", a, &r);
                check(r.i == (int32_t)0xffffffffu, "TypedArray.getColor resolves a style's color reference", NULL);
                memset(&a, 0, sizeof a); a[0].i = 0;
                memset(&r, 0, sizeof r);
                call(ta, "getColorStateList", "(I)Landroid/content/res/ColorStateList;", a, &r);
                check(r.l != NULL, "TypedArray.getColorStateList answers a non-null ColorStateList", NULL);
                memset(&a, 0, sizeof a); a[0].i = 1; a[1].i = 0;
                memset(&r, 0, sizeof r);
                call(ta, "getColor", "(II)I", a, &r);
                check(r.i == (int32_t)0xffffffffu,
                      "a framework color reference resolves to android.R.color.white", NULL);
                memset(&a, 0, sizeof a); a[0].i = 1;
                memset(&r, 0, sizeof r);
                call(ta, "getColorStateList", "(I)Landroid/content/res/ColorStateList;", a, &r);
                check(r.l != NULL,
                      "and getColorStateList answers a non-null ColorStateList for it", NULL);
            }
            memset(&a, 0, sizeof a); a[0].i = (int32_t)FX_STYLE_THEME;
            call(activity, "setTheme", "(I)V", a, NULL);
            memset(&r, 0, sizeof r);
            th = call(activity, "getTheme", "()Landroid/content/res/Resources$Theme;", NULL, &r) == 0 ?
                 (ApakJObject *)r.l : NULL;
            memset(&a, 0, sizeof a); a[0].l = attrs;
            memset(&r, 0, sizeof r);
            ok = th && call(th, "obtainStyledAttributes", "([I)Landroid/content/res/TypedArray;", a, &r) == 0 &&
                 r.l != NULL;
            ta = ok ? (ApakJObject *)r.l : NULL;
            memset(&a, 0, sizeof a); a[0].i = 0;
            memset(&r, 0, sizeof r);
            ok = ta && call(ta, "getColorStateList", "(I)Landroid/content/res/ColorStateList;", a, &r) == 0 &&
                 r.l != NULL;
            check(ok, "Theme.obtainStyledAttributes resolves the theme's color to a ColorStateList", NULL);
        }

        parent = apak_jniNewInstance("android/widget/LinearLayout");
        child = apak_jniNewInstance("android/widget/TextView");
        memset(&a, 0, sizeof a);
        a[0].l = child;
        a[1].i = 0;
        ok = parent && child && call(parent, "addView", "(Landroid/view/View;I)V", a, NULL) == 0 &&
             getInt(parent, "getChildCount", &mods) && mods == 1;
        check(ok, "ViewGroup.addView(child, index) adds without treating the index as LayoutParams", NULL);
    }

    printf("%s: %d check%s failed\n", failures ? "FAILURE" : "SUCCESS", failures, failures == 1 ? "" : "s");
    return failures ? 1 : 0;
}
