/* javac_app_test.c — a real Android app, compiled by javac and dx and shipped
 * with the resources its screen comes from, launched through the runtime's own
 * JNI path.
 *
 * Nothing here is hand-assembled: tests/smoke/javac/app/ is ordinary app
 * source (javac against a real android.jar), dx turns it into classes.dex,
 * aapt2 compiles res/layout/main.xml and res/values/strings.xml into binary
 * XML plus resources.arsc, and the APK's manifest carries the launcher's
 * MAIN/LAUNCHER intent filter. This test:
 *
 *   1. parses that manifest through the runtime's own reader (apkmeta.c) and
 *      resolves the launcher component from the intent filter — not from a
 *      name written into this file;
 *   2. loads classes.dex on the interpreter, instantiates the Activity and
 *      runs onCreate, onStart and onResume as the runner does;
 *   3. has the app inflate its screen with setContentView(R.layout.main) and
 *      find its views with findViewById(R.id.label)/(R.id.tap) — both from the
 *      APK's resources, so every id and the text come from the XML;
 *   4. lays the inflated tree out and draws frames (the XML's custom View
 *      counts them);
 *   5. injects a real touch into the real input queue and pumps it, so the
 *      Button's OnClickListener runs through the runtime's dispatch;
 *   6. reads the app's own state back through the JNI layer.
 *
 * Every check prints PASS or FAIL; the exit status is 0 only when all pass. */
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

static void expectInt(const char *cls, const char *name, int32_t want) {
    int32_t got = readInt(cls, name);
    char buf[200];
    snprintf(buf, sizeof buf, "%s.%s = %d, want %d", cls, name, (int)got, (int)want);
    check(got == want, buf, NULL);
}

static const char *readString(const char *cls, const char *name) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0 || !v.l) return NULL;
    return apak_jniStringUtf((ApakJObject *)v.l);
}

int main(int argc, char **argv) {
    static const char *ACT = "com.example.app.MainActivity";
    ApakManifest manifest;
    ApakZip *zip;
    ApakJniConfig cfg;
    ApakJClass *cls;
    ApakJValue ret;
    char err[256];
    int cx, cy;
    const char *text;
    char label[220];

    setvbuf(stdout, NULL, _IOLBF, 0);
    if (argc < 2) {
        fprintf(stderr, "usage: %s path/to/app.apk\n", argv[0]);
        return 2;
    }

    /* 1. The manifest: the package and the launcher come out of the APK's own
     * binary AndroidManifest.xml (aapt2-compiled), the launcher resolved from
     * MAIN/LAUNCHER even though a filterless activity is listed first. */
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
    check(strcmp(manifest.package, "com.example.app") == 0, label, NULL);
    snprintf(label, sizeof label, "the launcher resolves to %s", manifest.activity);
    check(strcmp(manifest.activity, ACT) == 0, label, NULL);

    /* 2. The DEX and the Java environment, driven the way the runner drives
     * them: the launcher the manifest named is the activity that starts. */
    check(apak_dexvmLoad(argv[1]) == 1, "the app's classes.dex opens", NULL);
    check(apak_dexvmHasMethod(ACT, "onCreate", "(Landroid/os/Bundle;)V"),
          "MainActivity.onCreate is in the DEX", NULL);
    check(apak_dexvmHasMethod("com.example.app.CounterView", "onDraw",
                              "(Landroid/graphics/Canvas;)V"),
          "the XML's custom View.onDraw is in the DEX", NULL);
    check(apak_dexvmCanRun(ACT), "the launcher is an Activity the runtime can run", NULL);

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

    /* 3. The screen came from the APK: setContentView(R.layout.main)
     * inflated the XML, and findViewById found the XML's ids. */
    check(androidrt_activity_hasContentView(), "setContentView(R.layout.main) installed the XML tree", NULL);
    cls = apak_jniFindClass(ACT);
    check(cls != NULL, "the app's class is bound", NULL);
    memset(&ret, 0, sizeof ret);
    check(cls && apak_jniVmCallStatic(NULL, cls, "viewsFound", "()I", NULL, &ret) == 0,
          "the app looked its views up by the XML's ids", NULL);
    snprintf(label, sizeof label, "findViewById found %d of the XML's 3 ids",
             (int)ret.i);
    check(ret.i == 3, "findViewById(R.id.label) and (R.id.tap) both hit", label);
    expectInt(ACT, "sequence", 1);

    /* 3b. requestPermissions, called from onCreate the way a file app opens a
     * first-run gate: the runtime answers through onRequestPermissionsResult
     * with its own grant — storage allowed, the camera it cannot serve denied
     * — instead of the request disappearing. */
    expectInt(ACT, "permCalls", 1);
    expectInt(ACT, "permCode", 7);
    expectInt(ACT, "permCount", 2);
    expectInt(ACT, "permGrant", 0);
    expectInt(ACT, "permCamera", -1);

    /* 3c. The dialog listeners the app wired through AlertDialog.Builder: the
     * builder's own OnShow/OnCancel/OnDismiss setters exist, create() hands
     * them to the dialog, show() runs OnShow with the window up, and the
     * app's cancel inside it runs OnCancel before OnDismiss. The order is
     * 123, so a listener that never fires or fires out of order shows here. */
    expectInt(ACT, "dlgShow", 1);
    expectInt(ACT, "dlgCancel", 1);
    expectInt(ACT, "dlgDismiss", 1);
    expectInt(ACT, "dlgOrder", 123);

    apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_START);
    apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_RESUME);
    expectInt(ACT, "sequence", 3);
    expectInt(ACT, "lifecycle", 7);
    expectInt(ACT, "intentMain", 1);

    /* 4. The frame: measure, lay out, draw. The XML's custom View counted
     * the first frame; nothing about the tree was built in code. */
    androidrt_canvas_resize(cfg.panelW, cfg.panelH);
    androidrt_activity_layoutToScreen();
    androidrt_activity_drawFrame();
    expectInt("com.example.app.CounterView", "draws", 1);

    memset(&ret, 0, sizeof ret);
    check(apak_jniVmCallStatic(NULL, cls, "recordLayout", "()V", NULL, &ret) == 0,
          "the app read its own view geometry after layout", NULL);

    /* The label's size comes from a real measure+layout pass over the XML's
     * layout_width/layout_height (wrap_content), not from a constant. */
    snprintf(label, sizeof label, "the XML label was measured and laid out (%dx%d)",
             (int)readInt(ACT, "labelWidth"), (int)readInt(ACT, "labelHeight"));
    check(readInt(ACT, "labelWidth") > 0 && readInt(ACT, "labelWidth") < cfg.panelW,
          label, NULL);
    check(readInt(ACT, "labelHeight") > 0, "the XML label has a height", NULL);

    /* android:text="@string/greeting" resolved through resources.arsc. */
    text = readString(ACT, "labelText");
    snprintf(label, sizeof label, "the TextView reads \"%s\"", text ? text : "(null)");
    check(text && strcmp(text, "hello from the layout XML") == 0,
          "the TextView's text came from the XML's @string", label);

    /* 4b. style="@style/Headline": the style's items, and its parent
     * Base's, are the defaults for an element that sets nothing itself. */
    memset(&ret, 0, sizeof ret);
    check(apak_jniVmCallStatic(NULL, cls, "styledFound", "()I", NULL, &ret) == 0,
          "the app looked the style views up by the XML's ids", NULL);
    snprintf(label, sizeof label, "findViewById found %d of the style views' 3 ids",
             (int)ret.i);
    check(ret.i == 3, label, NULL);

    snprintf(label, sizeof label, "the styled view is %dx%d from the style chain",
             (int)readInt(ACT, "styledWidth"), (int)readInt(ACT, "styledHeight"));
    check(readInt(ACT, "styledWidth") == 120 && readInt(ACT, "styledHeight") == 24,
          "the style's layout_width and its parent Base's layout_height applied", label);

    snprintf(label, sizeof label, "the style's android:textColor is %08x",
             (unsigned)readInt(ACT, "styledColor"));
    check((uint32_t)readInt(ACT, "styledColor") == 0xFFFFA000u,
          "the style's android:textColor applied", label);

    memset(&ret, 0, sizeof ret);
    apak_jniStaticGet(ACT, "styledSize", &ret);
    snprintf(label, sizeof label, "the style's android:textSize is %.1fpx", (double)ret.f);
    check(ret.f > 19.5f && ret.f < 20.5f, "the style's android:textSize applied", label);

    snprintf(label, sizeof label, "the element's own size wins (%dx%d)",
             (int)readInt(ACT, "overriddenWidth"), (int)readInt(ACT, "overriddenHeight"));
    check(readInt(ACT, "overriddenWidth") == 40 && readInt(ACT, "overriddenHeight") == 12,
          "a value on the element wins over the style's", label);

    /* 4c. The activity's theme (the manifest's <activity android:theme>):
     * ?attr/panelWidth and the theme's android:textColor reach a view that
     * sets neither, a colour comes only from the theme, and an element's own
     * value wins over the theme's — element > style > theme. */
    memset(&ret, 0, sizeof ret);
    check(apak_jniVmCallStatic(NULL, cls, "themedFound", "()I", NULL, &ret) == 0,
          "the app looked the theme views up by the XML's ids", NULL);
    snprintf(label, sizeof label, "findViewById found %d of the theme views' 15 ids",
             (int)ret.i);
    check(ret.i == 15, label, NULL);

    snprintf(label, sizeof label, "?attr/panelWidth is %dx%d, from the theme only",
             (int)readInt(ACT, "themedWidth"), (int)readInt(ACT, "themedHeight"));
    check(readInt(ACT, "themedWidth") == 90,
          "a layout_width that only the theme's ?attr/panelWidth gives", label);

    snprintf(label, sizeof label, "the theme's android:textColor is %08x",
             (unsigned)readInt(ACT, "themedColor"));
    check((uint32_t)readInt(ACT, "themedColor") == 0xFFFF00FFu,
          "a text colour that only the theme supplies", label);
    snprintf(label, sizeof label, "a colour only from the theme is %08x",
             (unsigned)readInt(ACT, "colorsColor"));
    check((uint32_t)readInt(ACT, "colorsColor") == 0xFFFF00FFu,
          "a view with no textColor at all takes the theme's", label);

    snprintf(label, sizeof label, "the element's own colour is %08x over the theme's",
             (unsigned)readInt(ACT, "overriddenThemeColor"));
    check((uint32_t)readInt(ACT, "overriddenThemeColor") == 0xFF00FF00u,
          "an element's own colour wins over the theme's", label);

    snprintf(label, sizeof label, "?attr/accentColor in a style is %08x (%dx%d)",
             (unsigned)readInt(ACT, "accentedColor"), (int)readInt(ACT, "accentedWidth"),
             (int)readInt(ACT, "accentedHeight"));
    check((uint32_t)readInt(ACT, "accentedColor") == 0xFF3366CCu &&
              readInt(ACT, "accentedWidth") == 60 && readInt(ACT, "accentedHeight") == 10,
          "?attr/accentColor inside a style resolves through the theme", label);

    /* 4d. The theme's parent is a framework style (Theme.Holo.Light), which
     * is on the device and not in the APK: its own items supply a dimension
     * and a colour, and an element's own colour still wins. */
    memset(&ret, 0, sizeof ret);
    check(apak_jniVmCallStatic(NULL, cls, "frameworkFound", "()I", NULL, &ret) == 0,
          "the app looked the framework-theme views up by the XML's ids", NULL);
    snprintf(label, sizeof label, "findViewById found %d of the framework-theme views' 127 ids",
             (int)ret.i);
    check(ret.i == 127, label, NULL);

    snprintf(label, sizeof label,
             "?android:attr/listPreferredItemHeight is %dpx, from the framework theme",
             (int)readInt(ACT, "frameworkItemHeight"));
    check(readInt(ACT, "frameworkItemHeight") == 64,
          "a layout_height only the framework theme's 64dp item gives", label);

    snprintf(label, sizeof label, "?android:attr/textColorPrimary is %08x",
             (unsigned)readInt(ACT, "frameworkColorColor"));
    check((uint32_t)readInt(ACT, "frameworkColorColor") == 0xFF000000u,
          "a colour only the framework theme supplies", label);

    snprintf(label, sizeof label, "the element's own colour is %08x over the framework theme's",
             (unsigned)readInt(ACT, "frameworkOverrideColor"));
    check((uint32_t)readInt(ACT, "frameworkOverrideColor") == 0xFF112233u,
          "an element's own colour wins over the framework theme's", label);

    snprintf(label, sizeof label, "a style's framework parent gives %08x",
             (unsigned)readInt(ACT, "frameworkStyledColor"));
    check((uint32_t)readInt(ACT, "frameworkStyledColor") == 0xFF000000u,
          "a style's framework-parent item beats the theme's colour", label);

    snprintf(label, sizeof label, "a widget with no colour anywhere is %08x",
             (unsigned)readInt(ACT, "plainColor"));
    check((uint32_t)readInt(ACT, "plainColor") == 0xFF000000u,
          "the widget default style's black, not the draw pass's white", label);

    snprintf(label, sizeof label, "the theme still gives the Button %08x",
             (unsigned)readInt(ACT, "tapColor"));
    check((uint32_t)readInt(ACT, "tapColor") == 0xFFFF00FFu,
          "the theme's colour still beats the widget default style", label);

    snprintf(label, sizeof label, "the default style's textAppearance is %08x",
             (unsigned)readInt(ACT, "plainLabelColor"));
    check((uint32_t)readInt(ACT, "plainLabelColor") == 0x8A000000u,
          "the widget default style's textAppearance colour", label);

    apak_jniStaticGet(ACT, "plainLabelSize", &ret);
    snprintf(label, sizeof label, "the default style's textAppearance is %.1fpx",
             (double)ret.f);
    check(ret.f > 13.5f && ret.f < 14.5f,
          "the widget default style's textAppearance textSize", label);

    snprintf(label, sizeof label, "a styled-by-nothing EditText is %08x",
             (unsigned)readInt(ACT, "plainInputColor"));
    check((uint32_t)readInt(ACT, "plainInputColor") == 0xFF000000u,
          "the platform default text colour", label);

    /* The Button's centre, from the layout pass over the XML's declaration. */
    cx = (readInt(ACT, "buttonLeft") + readInt(ACT, "buttonRight")) / 2;
    cy = (readInt(ACT, "buttonTop") + readInt(ACT, "buttonBottom")) / 2;
    snprintf(label, sizeof label, "the touch lands inside the XML button (%d,%d)", cx, cy);
    check(readInt(ACT, "buttonRight") > readInt(ACT, "buttonLeft") &&
              readInt(ACT, "buttonBottom") > readInt(ACT, "buttonTop"),
          label, NULL);

    /* 5. A real touch through the real input queue, at the Button's centre. */
    android_inputQueueCreate();
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_DOWN, (float)cx, (float)cy, 1);
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_UP, (float)cx, (float)cy, 1);
    androidrt_activity_pumpInput();
    expectInt(ACT, "clicks", 1);

    memset(&ret, 0, sizeof ret);
    apak_jniVmCallStatic(NULL, cls, "recordLayout", "()V", NULL, &ret);
    text = readString(ACT, "labelText");
    snprintf(label, sizeof label, "after the click the TextView reads \"%s\"",
             text ? text : "(null)");
    check(text && strcmp(text, "clicked 1") == 0,
          "the click handler rewrote the XML TextView", label);

    /* 6. A string-labelled positive button keeps its listener: the app opens
     * its dialog, a real touch lands on the button the runtime laid out at
     * (w/8, h/6+h/2-48)-(w/8+120, h/6+h/2-8) — (40,272)-(160,312) on this
     * 320x480 screen — and the app's own onClick runs for that press. */
    memset(&ret, 0, sizeof ret);
    check(apak_jniCallMethod(apak_jniMainEnv(), apak_jniActivity(), "openButtonDialog", "()V", NULL, &ret) == 0,
          "the app opened the dialog with a string-labelled positive button", NULL);
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_DOWN, 100.0f, 292.0f, 1);
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_UP, 100.0f, 292.0f, 1);
    androidrt_activity_pumpInput();
    expectInt(ACT, "dlgButton", 1);

    /* 7. A second frame: the inflated ViewGroup drew again through the XML's
     * custom View, so the counter is the frames, not a one-off. */
    androidrt_activity_drawFrame();
    expectInt("com.example.app.CounterView", "draws", 2);

    apak_dexvmReport();
    if (failures) {
        printf("FAILED: %d compiled-app check(s)\n", failures);
        return 1;
    }
    printf("SUCCESS: the compiled app's XML screen launched, laid out, drew and took a click\n");
    return 0;
}
