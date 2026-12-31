/* javac_list_test.c — a real Java list app, compiled by javac and dx, launched
 * through the runtime's own JNI path. This is the end-to-end list proof: the
 * adapter is the app's own BaseAdapter subclass interpreted from classes.dex,
 * every row is its res/layout/row.xml inflated through the APK's
 * resources.arsc, the rows are drawn on the runtime's surface with the light
 * theme's colour, and a row tap, a tap on the Button inside a row, a drag and
 * a D-pad key all go through the runtime's real input queue.
 *
 * Nothing here is a C stand-in: tests/smoke/javac/listapp/ is ordinary app
 * source (javac against a real android.jar), dx makes classes.dex, aapt2
 * compiles the layouts and the theme, and the APK carries a MAIN/LAUNCHER
 * filter. Every check prints PASS or FAIL; the exit status is 0 only when all
 * pass. */
#define _GNU_SOURCE
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "actbridge.h"
#include "apkmeta.h"
#include "apkzip.h"
#include "dexvm.h"
#include "jni.h"

/* The runner supplies these; nothing here needs them. */
void runner_requestExit(ActivityRunner *runner, int code) {
    (void)runner;
    (void)code;
}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

extern void androidrt_activity_layoutToScreen(void);
extern void androidrt_activity_drawFrame(void);
extern int androidrt_activity_hasContentView(void);
extern void androidrt_activity_pumpInput(void);
extern uint32_t *androidrt_canvas_pixels(int *w, int *h);
extern int androidrt_canvas_resize(int w, int h);

static int failures;

static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}

static int32_t readInt(const char *cls, const char *name) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0) return -2000000000;
    return v.i;
}

static const char *readString(const char *cls, const char *name) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0 || !v.l) return NULL;
    return apak_jniStringUtf((ApakJObject *)v.l);
}

static void tap(float x, float y) {
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_DOWN, x, y, 1);
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_UP, x, y, 1);
    androidrt_activity_pumpInput();
}

static void record(void) {
    ApakJValue ret;
    memset(&ret, 0, sizeof ret);
    apak_jniVmCallStatic(NULL, apak_jniFindClass("com.example.listapp.MainActivity"),
                         "record", "()V", NULL, &ret);
}

int main(int argc, char **argv) {
    static const char *ACT = "com.example.listapp.MainActivity";
    ApakManifest manifest;
    ApakZip *zip;
    ApakJniConfig cfg;
    char err[256];
    const char *text;
    char label[640];
    uint32_t *px, pageColor = 0;
    int w = 0, h = 0, x, y;
    long page = 0, rowbg = 0, blackInList = 0;
    int listTop, listHeight, rowX, row1Y, firstBefore, firstAfter;

    setvbuf(stdout, NULL, _IOLBF, 0);
    if (argc < 2) {
        fprintf(stderr, "usage: %s path/to/listapp.apk\n", argv[0]);
        return 2;
    }

    /* 1. The APK's own manifest names the package and the launcher. */
    memset(&manifest, 0, sizeof manifest);
    err[0] = 0;
    zip = apak_zipOpen(argv[1], err, sizeof err);
    check(zip != NULL, "the APK opens for its manifest", zip ? NULL : err);
    if (zip) {
        check(apak_manifestLoad(".", zip, &manifest, err, sizeof err) == 0,
              "the binary AndroidManifest.xml parses", err[0] ? err : NULL);
        apak_zipClose(zip);
    }
    snprintf(label, sizeof label, "the package is %s", manifest.package);
    check(strcmp(manifest.package, "com.example.listapp") == 0, label, NULL);
    snprintf(label, sizeof label, "the launcher resolves to %s", manifest.activity);
    check(strcmp(manifest.activity, ACT) == 0, label, NULL);

    /* 2. The app's own adapter methods are the DEX's, not the runtime's. */
    check(apak_dexvmLoad(argv[1]) == 1, "the app's classes.dex opens", NULL);
    check(apak_dexvmHasMethod("com.example.listapp.RowAdapter", "getCount", "()I"),
          "RowAdapter.getCount is the app's method in the DEX", NULL);
    check(apak_dexvmHasMethod("com.example.listapp.RowAdapter", "getView",
                              "(ILandroid/view/View;Landroid/view/ViewGroup;)Landroid/view/View;"),
          "RowAdapter.getView is the app's method in the DEX", NULL);
    check(apak_dexvmHasMethod(ACT, "onCreate", "(Landroid/os/Bundle;)V"),
          "MainActivity.onCreate is in the DEX", NULL);

    memset(&cfg, 0, sizeof cfg);
    cfg.packageName = manifest.package;
    cfg.activityClass = manifest.activity;
    cfg.versionName = "1.0";
    cfg.apkPath = argv[1];
    cfg.stagedRoot = ".";
    cfg.libDir = ".";
    cfg.dataRoot = ".";
    cfg.filesDir = ".";
    cfg.externalDir = ".";
    cfg.obbDir = ".";
    cfg.cacheDir = ".";
    cfg.model = "Smoke";
    cfg.board = "smoke";
    cfg.panelW = 320;
    cfg.panelH = 480;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
    cfg.bindApkClasses = apak_dexvmBind;
    apak_jniInit(&cfg);

    check(apak_jniEnabled(), "the Java environment started", NULL);
    check(apak_dexvmStartActivity() == 0, "the Activity's constructor and onCreate ran", NULL);
    check(androidrt_activity_hasContentView(), "setContentView(R.layout.main) installed the XML tree", NULL);

    /* 3. The layout pass asks the interpreted adapter for every row and inflates
     * res/layout/row.xml for each of them through the APK's resources. */
    androidrt_canvas_resize(cfg.panelW, cfg.panelH);
    androidrt_activity_layoutToScreen();
    record();
    {
        char m[200];
        snprintf(m, sizeof m, "getCount ran %d time(s), getView %d time(s), %d rows",
                 (int)readInt(ACT, "countCalls"), (int)readInt(ACT, "viewCalls"),
                 (int)readInt(ACT, "rows"));
        check(readInt(ACT, "countCalls") >= 1, "the interpreter ran the app's getCount", m);
        snprintf(m, sizeof m, "getView ran %d time(s) for 12 items", (int)readInt(ACT, "viewCalls"));
        check(readInt(ACT, "viewCalls") == 12, "the interpreter ran the app's getView once per item", m);
        check(readInt(ACT, "rows") == 12, "the ListView holds the 12 rows it built", NULL);
        check(readInt(ACT, "rowHeight") > 0, "a row inflated from row.xml has a height", NULL);
        /* The row's own XML put its 200dp TextView first and the Button after
         * it; a row that stacked them at 0 would still answer a tap at the
         * button's recorded centre, so the placement is asserted directly. */
        snprintf(m, sizeof m, "the row is %dx%d, the Button starts at x=%d",
                 (int)readInt(ACT, "rowWidth"), (int)readInt(ACT, "rowHeight"),
                 (int)readInt(ACT, "buttonOffset"));
        check(readInt(ACT, "rowWidth") == 320, "the row's match_parent width applied", m);
        check(readInt(ACT, "buttonOffset") == 200, "the 200dp TextView put the Button at x=200", m);
    }

    /* 4. The rows' text and colour: the text is the adapter's, the colour is
     * the light theme's, not the draw pass's white. */
    text = readString(ACT, "row0Text");
    snprintf(label, sizeof label, "row 0 reads \"%s\"", text ? text : "(null)");
    check(text && strcmp(text, "alpha") == 0, "the first row's text is the adapter's item 0", label);
    text = readString(ACT, "row1Text");
    snprintf(label, sizeof label, "row 1 reads \"%s\"", text ? text : "(null)");
    check(text && strcmp(text, "bravo") == 0, "the second row's text is the adapter's item 1", label);
    snprintf(label, sizeof label, "the row TextView's colour is %08x",
             (unsigned)readInt(ACT, "rowTextColor"));
    check((uint32_t)readInt(ACT, "rowTextColor") == 0xFF000000u,
          "a row's text takes the light theme's textColorPrimary", label);

    /* 5. The surface: the app's rows and the theme's white page are pixels, and
     * the rows' black glyphs are on the page. */
    androidrt_activity_drawFrame();
    px = androidrt_canvas_pixels(&w, &h);
    check(px != NULL && w == 320 && h == 480, "the runtime has a 320x480 surface to read", NULL);
    listTop = (int)readInt(ACT, "listTop");
    listHeight = (int)readInt(ACT, "listHeight");
    if (px) {
        /* The page is the window's own colour, read where no view is: the
         * last row of the surface. */
        pageColor = px[(size_t)(h - 1) * (size_t)w];
        for (y = 0; y < h; y++)
            for (x = 0; x < w; x++) {
                uint32_t c = px[(size_t)y * (size_t)w + (size_t)x];
                if (c == pageColor) page++;
                else if (c == 0xFFF0F0F0u) rowbg++;
                if (c == 0xFF000000u && y >= listTop && y < listTop + listHeight) blackInList++;
            }
    }
    snprintf(label, sizeof label, "page %08x (%ld px), %ld row px, %ld row glyph px",
             (unsigned)pageColor, page, rowbg, blackInList);
    check(page > (long)w * h / 4, "the theme's page colour covers the window", label);
    check(((pageColor >> 16) & 0xff) >= 0xC0 && ((pageColor >> 8) & 0xff) >= 0xC0 &&
              (pageColor & 0xff) >= 0xC0,
          "the page is the light theme's colour, not black", label);
    check(rowbg > 0, "the inflated rows' own background is on the surface", label);
    check(blackInList > 0, "the rows' black text is drawn inside the list", label);
    snprintf(label, sizeof label, "the ListView is %dpx down and %dpx tall", listTop, listHeight);
    check(listTop > 0 && listHeight == 160,
          "the ListView's 160dp from main.xml applied under the title", label);

    /* 6. A tap on row 1 runs the app's OnItemClickListener with position 1. */
    android_inputQueueCreate();
    row1Y = (int)readInt(ACT, "row1Y");
    rowX = (int)readInt(ACT, "rowX");
    tap((float)rowX, (float)row1Y);
    record();
    snprintf(label, sizeof label, "%d row click(s), last position %d",
             (int)readInt(ACT, "rowClicks"), (int)readInt(ACT, "lastPosition"));
    check(readInt(ACT, "rowClicks") == 1, "a tap on a row ran the app's item listener", label);
    check(readInt(ACT, "lastPosition") == 1, "the listener got the row's position", label);

    /* 7. A tap on the Button inside row 0 runs the adapter's own listener and
     * does not also press the row. */
    {
        int bx = ((int)readInt(ACT, "buttonLeft") + (int)readInt(ACT, "buttonRight")) / 2;
        int by = ((int)readInt(ACT, "buttonTop") + (int)readInt(ACT, "buttonBottom")) / 2;
        tap((float)bx, (float)by);
        record();
        snprintf(label, sizeof label, "the row Button ran %d time(s), row clicks %d",
                 (int)readInt(ACT, "childClicks"), (int)readInt(ACT, "rowClicks"));
        check(readInt(ACT, "childClicks") == 1, "a tap on the Button inside a row ran its listener", label);
        check(readInt(ACT, "rowClicks") == 1, "the Button's tap did not also press the row", label);
    }

    /* 8. A drag scrolls: DOWN, a MOVE past the slop, UP. It is not a click. */
    firstBefore = (int)readInt(ACT, "firstVisible");
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_DOWN, (float)rowX,
                             (float)(listTop + listHeight - 20), 1);
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_MOVE, (float)rowX,
                             (float)(listTop + 10), 1);
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_UP, (float)rowX,
                             (float)(listTop + 10), 1);
    androidrt_activity_pumpInput();
    /* A drag marks the list for layout; the runner lays out before it reads
     * the positions, so the harness does the same. */
    androidrt_activity_layoutToScreen();
    record();
    firstAfter = (int)readInt(ACT, "firstVisible");
    snprintf(label, sizeof label, "first visible %d -> %d after the drag", firstBefore, firstAfter);
    check(firstAfter > firstBefore, "a drag scrolls the list", label);
    check(readInt(ACT, "rowClicks") == 1, "the drag did not also press a row", label);

    /* 9. A D-pad key scrolls the list when the activity does not take it. */
    {
        int beforeKey;
        record();
        beforeKey = (int)readInt(ACT, "firstVisible");
        /* Up, because the drag above already reached the end of the list. */
        android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_DOWN,
                               AKEYCODE_DPAD_UP, 0);
        android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_UP,
                               AKEYCODE_DPAD_UP, 0);
        androidrt_activity_pumpInput();
        androidrt_activity_layoutToScreen();
        record();
        snprintf(label, sizeof label, "first visible %d -> %d after D-pad up",
                 beforeKey, (int)readInt(ACT, "firstVisible"));
        check(readInt(ACT, "firstVisible") < beforeKey, "the D-pad scrolls the list", label);
    }

    /* 10. A second frame: the scrolled rows draw again through the same tree. */
    androidrt_activity_drawFrame();
    check(apak_jniEnabled(), "the runtime still runs after the interactions", NULL);

    apak_dexvmReport();
    if (failures) {
        printf("FAILED: %d Java list app check(s)\n", failures);
        return 1;
    }
    printf("SUCCESS: the Java list app's DEX adapter, XML rows, theme colours, tap, child tap, drag and D-pad all ran\n");
    return 0;
}
