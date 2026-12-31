/* windowbg_theme_test.c — the window's page colour, end to end.
 *
 * An Android activity's window is painted with its theme's
 * android:windowBackground before the app's own views draw, and for nearly
 * every AppCompat app that value is a *colour state list*: Base.Theme.AppCompat
 * names `@color/abc_background_cache_hint_selector_material_light`, which is a
 * res/color file whose items carry android:color instead of android:drawable.
 * The runtime resolved the theme, resolved the reference to that file, and then
 * refused it as a drawable, so the window fell back to black behind the app's
 * tree — the stop docs/ANDROID.md recorded as "the window's windowBackground
 * comes from an AppCompat resource this runtime does not resolve".
 *
 * This drives the whole path with a fixture built from resources shaped the way
 * AppCompat ships them, and reads the pixels back:
 *
 *   AndroidManifest <application android:theme="@style/PageTheme">
 *     → PageTheme has no item of its own, its parent Base.PageTheme does
 *       (AppCompat's own arrangement: Theme.AppCompat.Light → Base.Theme.*)
 *     → android:windowBackground = @color/page (a reference)
 *     → res/color/page.xml: <selector> with a pressed item and a default item
 *     → the drawable loader rasterises the default item's colour
 *     → the window paints it, and the app's small view tree draws on top
 *
 * What the checks read: the corners of the frame are the state list's default
 * colour (not black, and not the pressed item's red), the page colour covers
 * most of the window, and the app's content is there on top of it.
 *
 * Usage: windowbg_theme_test [apk-path]
 * Exit 0 only when every check passed.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "jni.h"
#include "fixture_apk.h"   /* the byte-buffer, string-pool and zip writers */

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
extern void androidrt_activity_drawFrame(void);

/* ── the fixture's resources ──────────────────────────────────────── */
#define WF_COLOR_PAGE    0x7f010000u /* res/color/page.xml, a colour state list */
#define WF_STYLE_PAGE    0x7f020000u /* the manifest's theme: parent only */
#define WF_STYLE_BASE    0x7f020001u /* its parent: the windowBackground item */
#define WF_LAYOUT_MAIN   0x7f030000u
#define WF_STRING_HELLO  0x7f040000u

#define WF_ATTR_THEME     0x01010000u /* android:theme */
#define WF_ATTR_WINDOW_BG 0x01010054u /* android:windowBackground */
#define WF_ATTR_NAME      0x01010003u /* android:name */
#define WF_NS_ANDROID "http://schemas.android.com/apk/res/android"

/* The two colours the state list holds: the pressed item the runtime never
 * selects, and the default one that is the page. */
#define WF_PRESSED 0xFFFF0000u
#define WF_PAGE    0xFF003366u

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? ": " : "", detail ? detail : "");
        failures++;
    }
}

/* ── compiled XML ─────────────────────────────────────────────────── */
/* One attribute: a pool index for its name, and either a raw string (raw) or a
 * typed value (type/data). raw is 0xffffffff when the value is typed. */
typedef struct {
    int name;
    int raw;
    uint8_t type;
    uint32_t data;
} WfAttr;

typedef struct {
    int tag;
    int nattrs;
    WfAttr attrs[4];
} WfElem;

/* The pool every document below shares: the namespace prefix and uri first,
 * then element tags, then attribute names, then the raw values. */
enum {
    W_ANDROID, W_URI, W_SELECTOR, W_ITEM, W_SIZE, W_COLOR, W_STATE,
    W_MANIFEST, W_APPLICATION, W_ACTIVITY, W_LAYOUT, W_TEXTVIEW, W_VIEW,
    W_THEME, W_NAME, W_PACKAGE, W_TEXT, W_WIDTH, W_HEIGHT,
    W_PKG, W_ACT, W_HELLO, W_COUNT
};
static const char *const kWStrings[W_COUNT] = {
    "android",
    "http://schemas.android.com/apk/res/android",
    "selector",
    "item",
    "size",
    "color",
    "state_pressed",
    "manifest",
    "application",
    "activity",
    "LinearLayout",
    "TextView",
    "View",
    "theme",
    "name",
    "package",
    "text",
    "layout_width",
    "layout_height",
    "com.example.themefixture",
    ".MainActivity",
    "Hello from the theme",
};

/* Start a document: its string pool, a resource map of zeros (this fixture
 * carries no attribute ids in the map, only names) and the namespace. */
static void docBegin(FxBuf *out) {
    size_t mapAt;
    fx_stringPool(out, kWStrings, W_COUNT, 1);
    mapAt = out->n;
    fx_u16(out, 0x0180);
    fx_u16(out, 8);
    fx_u32(out, 0);
    for (int i = 0; i < W_COUNT; i++) fx_u32(out, 0);
    fx_set32(out, mapAt + 4, (uint32_t)(out->n - mapAt));
    fx_u16(out, 0x0100); /* start namespace */
    fx_u16(out, 16);
    fx_u32(out, 24);
    fx_u32(out, 1);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, W_ANDROID);
    fx_u32(out, W_URI);
}

static void tagOpen(FxBuf *out, const WfElem *e, unsigned line) {
    fx_u16(out, 0x0102);
    fx_u16(out, 16);
    fx_u32(out, (uint32_t)(16 + 20 + 20 * e->nattrs));
    fx_u32(out, line);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, (uint32_t)e->tag);
    fx_u16(out, 20);
    fx_u16(out, 20);
    fx_u16(out, (unsigned)e->nattrs);
    fx_u16(out, 0);
    fx_u16(out, 0);
    fx_u16(out, 0);
    for (int a = 0; a < e->nattrs; a++) {
        fx_u32(out, e->attrs[a].name == W_PACKAGE ? 0xffffffffu : W_URI);
        fx_u32(out, (uint32_t)e->attrs[a].name);
        fx_u32(out, e->attrs[a].raw >= 0 ? (uint32_t)e->attrs[a].raw : 0xffffffffu);
        fx_u16(out, 8);
        fx_u8(out, 0);
        fx_u8(out, e->attrs[a].type);
        fx_u32(out, e->attrs[a].data);
    }
}

static void tagClose(FxBuf *out, int tag, unsigned line) {
    fx_u16(out, 0x0103);
    fx_u16(out, 16);
    fx_u32(out, 24);
    fx_u32(out, line);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, (uint32_t)tag);
}

/* Finish a document: end the namespace and prepend the XML chunk header. */
static void docEnd(FxBuf *out, size_t start) {
    FxBuf hdr;
    fx_u16(out, 0x0101); /* end namespace */
    fx_u16(out, 16);
    fx_u32(out, 24);
    fx_u32(out, 1);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, W_ANDROID);
    fx_u32(out, W_URI);
    memset(&hdr, 0, sizeof hdr);
    fx_u16(&hdr, 0x0003);
    fx_u16(&hdr, 8);
    fx_u32(&hdr, (uint32_t)(out->n - start + 8));
    if (!hdr.oom && !out->oom) {
        fx_reserve(out, 8);
        if (!out->oom) {
            memmove(out->p + start + 8, out->p + start, out->n - start);
            memcpy(out->p + start, hdr.p, 8);
            out->n += 8;
        }
    }
    fx_free(&hdr);
}

/* res/color/page.xml: a colour state list, the shape AppCompat ships. */
static void pageColorXml(FxBuf *out) {
    size_t start = out->n;
    WfElem selector, pressed, plain;
    memset(&selector, 0, sizeof selector);
    memset(&pressed, 0, sizeof pressed);
    memset(&plain, 0, sizeof plain);
    docBegin(out);
    selector.tag = W_SELECTOR;
    tagOpen(out, &selector, 1);
    pressed.tag = W_ITEM;
    pressed.nattrs = 2;
    pressed.attrs[0] = (WfAttr){W_STATE, -1, 0x12, 1};      /* state_pressed="true" */
    pressed.attrs[1] = (WfAttr){W_COLOR, -1, 0x1c, WF_PRESSED};
    tagOpen(out, &pressed, 2);
    tagClose(out, W_ITEM, 2);
    plain.tag = W_ITEM;
    plain.nattrs = 1;
    plain.attrs[0] = (WfAttr){W_COLOR, -1, 0x1c, WF_PAGE};
    tagOpen(out, &plain, 3);
    tagClose(out, W_ITEM, 3);
    tagClose(out, W_SELECTOR, 4);
    docEnd(out, start);
}

/* res/layout/main.xml: a small wrap_content tree, so the window's own page
 * colour is visible around it — which is what a real app's page shows. */
static void mainLayoutXml(FxBuf *out) {
    size_t start = out->n;
    WfElem root, text;
    memset(&root, 0, sizeof root);
    memset(&text, 0, sizeof text);
    docBegin(out);
    root.tag = W_LAYOUT;
    root.nattrs = 2;
    root.attrs[0] = (WfAttr){W_WIDTH, -1, 0x10, 0xfffffffeu}; /* wrap_content */
    root.attrs[1] = (WfAttr){W_HEIGHT, -1, 0x10, 0xfffffffeu};
    tagOpen(out, &root, 1);
    text.tag = W_TEXTVIEW;
    text.nattrs = 3;
    text.attrs[0] = (WfAttr){W_WIDTH, -1, 0x10, 0xfffffffeu};
    text.attrs[1] = (WfAttr){W_HEIGHT, -1, 0x10, 0xfffffffeu};
    text.attrs[2] = (WfAttr){W_TEXT, -1, 0x01, WF_STRING_HELLO}; /* a reference */
    tagOpen(out, &text, 2);
    tagClose(out, W_TEXTVIEW, 2);
    tagClose(out, W_LAYOUT, 3);
    docEnd(out, start);
}

/* AndroidManifest.xml: the theme is the application's, as an AppCompat app's
 * is, and it is a reference to the app's own style. */
static void manifestXml(FxBuf *out) {
    size_t start = out->n;
    WfElem manifest, application, activity;
    memset(&manifest, 0, sizeof manifest);
    memset(&application, 0, sizeof application);
    memset(&activity, 0, sizeof activity);
    docBegin(out);
    manifest.tag = W_MANIFEST;
    manifest.nattrs = 1;
    manifest.attrs[0] = (WfAttr){W_PACKAGE, W_PKG, 0x03, W_PKG};
    tagOpen(out, &manifest, 1);
    application.tag = W_APPLICATION;
    application.nattrs = 1;
    application.attrs[0] = (WfAttr){W_THEME, -1, 0x01, WF_STYLE_PAGE};
    tagOpen(out, &application, 2);
    activity.tag = W_ACTIVITY;
    activity.nattrs = 1;
    activity.attrs[0] = (WfAttr){W_NAME, W_ACT, 0x03, W_ACT};
    tagOpen(out, &activity, 3);
    tagClose(out, W_ACTIVITY, 3);
    tagClose(out, W_APPLICATION, 4);
    tagClose(out, W_MANIFEST, 5);
    docEnd(out, start);
}

/* ── resources.arsc ───────────────────────────────────────────────── */
/* A table with four types: the colour state list (a file path), the two styles
 * (bags, the parent chain AppCompat uses) the layout and one string. */
enum { T_COLOR = 1, T_STYLE = 2, T_LAYOUT = 3, T_STRING = 4, T_TYPES = 4 };

typedef struct {
    const char *key;
    int isBag;
    uint32_t parent;
    int nmaps;
    uint32_t mapName;
    uint8_t mapType;
    uint32_t mapData;
    uint8_t type;
    uint32_t data;
} WfEntry;

static void arsc(FxBuf *out) {
    static const char *const global[] = {
        "res/color/page.xml",
        "res/layout/main.xml",
        "Hello from the theme",
    };
    static const char *const typeNames[T_TYPES] = {"color", "style", "layout", "string"};
    WfEntry types[T_TYPES][2];
    int counts[T_TYPES] = {1, 2, 1, 1};
    char keyNames[16][24];
    int keyCount = 0, keyBase[T_TYPES];
    FxBuf typePool, keyPool;
    size_t start = out->n, pkgAt;

    memset(types, 0, sizeof types);
    memset(&typePool, 0, sizeof typePool);
    memset(&keyPool, 0, sizeof keyPool);

    types[T_COLOR - 1][0] = (WfEntry){"page", 0, 0, 0, 0, 0, 0, 0x03, 0};
    types[T_STYLE - 1][0] = (WfEntry){"PageTheme", 1, WF_STYLE_BASE, 0, 0, 0, 0, 0, 0};
    types[T_STYLE - 1][1] = (WfEntry){"Base.PageTheme", 1, 0, 1, WF_ATTR_WINDOW_BG, 0x01, WF_COLOR_PAGE, 0, 0};
    types[T_LAYOUT - 1][0] = (WfEntry){"main", 0, 0, 0, 0, 0, 0, 0x03, 1};
    types[T_STRING - 1][0] = (WfEntry){"hello", 0, 0, 0, 0, 0, 0, 0x03, 2};

    for (int t = 0; t < T_TYPES; t++) {
        keyBase[t] = keyCount;
        for (int i = 0; i < counts[t]; i++) {
            snprintf(keyNames[keyCount], sizeof keyNames[keyCount], "%s", types[t][i].key);
            keyCount++;
        }
    }
    {
        char *ptrs[16];
        for (int i = 0; i < keyCount; i++) ptrs[i] = keyNames[i];
        fx_stringPool(&typePool, typeNames, T_TYPES, 0); /* UTF-16, as aapt writes */
        fx_stringPool(&keyPool, (const char *const *)ptrs, keyCount, 0);
    }

    /* table header and the global value pool */
    fx_u16(out, 0x0002);
    fx_u16(out, 12);
    fx_u32(out, 0);
    fx_u32(out, 1);
    fx_stringPool(out, global, 3, 1); /* UTF-8, what aapt2 writes */

    /* package */
    pkgAt = out->n;
    fx_u16(out, 0x0200);
    fx_u16(out, 288);
    fx_u32(out, 0);
    fx_u32(out, 0x7f);
    {
        const char *nm = "com.example.themefixture";
        int i;
        for (i = 0; nm[i] && i < 127; i++) fx_u16(out, (unsigned char)nm[i]);
        for (; i < 128; i++) fx_u16(out, 0);
    }
    fx_u32(out, 288);                          /* typeStrings */
    fx_u32(out, T_TYPES);                      /* lastPublicType */
    fx_u32(out, 288 + (uint32_t)typePool.n);   /* keyStrings */
    fx_u32(out, (uint32_t)keyCount);           /* lastPublicKey */
    fx_u32(out, 0);                            /* typeIdOffset */
    fx_put(out, typePool.p, typePool.n);
    fx_put(out, keyPool.p, keyPool.n);

    /* one typeSpec per type, then the type chunk with its entries */
    for (int t = 0; t < T_TYPES; t++) {
        fx_u16(out, 0x0202);
        fx_u16(out, 16);
        fx_u32(out, 16 + 4u * (uint32_t)counts[t]);
        fx_u8(out, (unsigned)(t + 1));
        fx_u8(out, 0);
        fx_u16(out, 0);
        fx_u32(out, (uint32_t)counts[t]);
        for (int i = 0; i < counts[t]; i++) fx_u32(out, 0);
    }
    for (int t = 0; t < T_TYPES; t++) {
        size_t tAt = out->n, entriesAt, entriesStart;
        fx_u16(out, 0x0201);
        fx_u16(out, 20 + 44);
        fx_u32(out, 0);
        fx_u8(out, (unsigned)(t + 1));
        fx_u8(out, 0);
        fx_u16(out, 0);
        fx_u32(out, (uint32_t)counts[t]);
        fx_u32(out, 0);      /* entriesStart, patched */
        fx_u32(out, 44);     /* ResTable_config size, default config */
        fx_zeros(out, 40);
        entriesAt = out->n;
        for (int i = 0; i < counts[t]; i++) fx_u32(out, 0xffffffffu);
        entriesStart = entriesAt - tAt + 4u * (uint32_t)counts[t];
        fx_set32(out, tAt + 16, (uint32_t)entriesStart);
        for (int i = 0; i < counts[t]; i++) {
            size_t eAt = out->n;
            const WfEntry *en = &types[t][i];
            if (en->isBag) {
                fx_u16(out, 16);                 /* ResTable_map_entry */
                fx_u16(out, 0x0001);             /* FLAG_COMPLEX */
                fx_u32(out, (uint32_t)(keyBase[t] + i));
                fx_u32(out, en->parent);
                fx_u32(out, (uint32_t)en->nmaps);
                for (int m = 0; m < en->nmaps; m++) {
                    fx_u32(out, en->mapName);    /* the attr id */
                    fx_u16(out, 8);              /* Res_value */
                    fx_u8(out, 0);
                    fx_u8(out, en->mapType);     /* 0x01: a reference */
                    fx_u32(out, en->mapData);
                }
            } else {
                fx_u16(out, 8 + 8);              /* a simple entry */
                fx_u16(out, 0);
                fx_u32(out, (uint32_t)(keyBase[t] + i));
                fx_u16(out, 8);
                fx_u8(out, 0);
                fx_u8(out, en->type);
                fx_u32(out, en->data);
            }
            fx_set32(out, entriesAt + 4u * (size_t)i, (uint32_t)(eAt - (tAt + entriesStart)));
        }
        fx_set32(out, tAt + 4, (uint32_t)(out->n - tAt));
    }
    fx_set32(out, pkgAt + 4, (uint32_t)(out->n - pkgAt));
    fx_set32(out, start + 4, (uint32_t)(out->n - start));
    fx_free(&typePool);
    fx_free(&keyPool);
}

/* ── the APK ──────────────────────────────────────────────────────── */
static int writeApk(const char *path, char *err, size_t cap) {
    FxBuf arscBuf, page, layout, manifest;
    FxEntry e[4];
    int rc;
    memset(&arscBuf, 0, sizeof arscBuf);
    memset(&page, 0, sizeof page);
    memset(&layout, 0, sizeof layout);
    memset(&manifest, 0, sizeof manifest);
    arsc(&arscBuf);
    pageColorXml(&page);
    mainLayoutXml(&layout);
    manifestXml(&manifest);
    if (arscBuf.oom || page.oom || layout.oom || manifest.oom) {
        snprintf(err, cap, "out of memory building the theme fixture");
        fx_free(&arscBuf);
        fx_free(&page);
        fx_free(&layout);
        fx_free(&manifest);
        return -1;
    }
    memset(e, 0, sizeof e);
    e[0].name = "resources.arsc";
    e[0].data = arscBuf.p;
    e[0].len = arscBuf.n;
    e[1].name = "AndroidManifest.xml";
    e[1].data = manifest.p;
    e[1].len = manifest.n;
    e[2].name = "res/color/page.xml";
    e[2].data = page.p;
    e[2].len = page.n;
    e[3].name = "res/layout/main.xml";
    e[3].data = layout.p;
    e[3].len = layout.n;
    rc = fx_writeZip(path, e, 4, err, cap);
    fx_free(&arscBuf);
    fx_free(&page);
    fx_free(&layout);
    fx_free(&manifest);
    return rc;
}

static int call(ApakJObject *self, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(apak_jniMainEnv(), self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    const char *apkPath = argc > 1 ? argv[1] : "windowbg-theme.apk";
    ApakJObject *activity;
    ApakJValue arg;
    char err[600];
    uint32_t *px;
    int w = 0, h = 0, page = 0, pressed = 0, x, y;

    setvbuf(stdout, NULL, _IONBF, 0);
    memset(err, 0, sizeof err);
    if (writeApk(apkPath, err, sizeof err) != 0) {
        printf("FAIL: the theme fixture APK could not be written: %s\n", err);
        return 1;
    }
    printf("note: fixture APK at %s\n", apkPath);

    cfg.packageName = "com.example.themefixture";
    cfg.activityClass = "com.example.themefixture.MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = apkPath;
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 320;
    cfg.panelH = 240;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 34;
    cfg.dataRoot = "theme-data";
    cfg.filesDir = "theme-data/files";
    cfg.externalDir = "theme-data/external";
    cfg.obbDir = "theme-data/obb";
    cfg.cacheDir = "theme-data/cache";
    apak_jniInit(&cfg);

    /* The activity the framework runs. Its theme comes from the manifest (the
     * application's android:theme), exactly as an AppCompat app's does. */
    activity = apak_jniNewInstance("android/app/Activity");
    check(activity != NULL, "the fixture's Activity exists", NULL);
    if (!activity) return 1;

    /* A small tree on the page, the way an app draws its own content. */
    arg.i = (int32_t)WF_LAYOUT_MAIN;
    check(call(activity, "setContentView", "(I)V", &arg, NULL) == 0,
          "Activity.setContentView(R.layout.main) is answered", NULL);
    check(androidrt_activity_hasContentView() != 0, "the layout became the content view", NULL);

    /* Paint the window: the theme's background first, then the app's views. */
    androidrt_activity_drawFrame();
    px = androidrt_canvas_pixels(&w, &h);
    if (!px) {
        printf("FAIL: the runtime has no framebuffer\n");
        return 1;
    }

    for (y = 0; y < h; y++)
        for (x = 0; x < w; x++) {
            uint32_t c = px[y * w + x];
            if (c == WF_PAGE) page++;
            else if (c == WF_PRESSED) pressed++;
        }

    /* The app's tree is a wrap_content label at the top-left, so the last row
     * and the last column are window and nothing else: if the theme's page
     * colour paints at all, it paints there. */
    {
        int rowOk = 1, colOk = 1;
        for (x = 0; x < w; x++)
            if (px[(size_t)(h - 1) * (size_t)w + (size_t)x] != WF_PAGE) rowOk = 0;
        for (y = 0; y < h; y++)
            if (px[(size_t)y * (size_t)w + (size_t)(w - 1)] != WF_PAGE) colOk = 0;
        check(rowOk, "the whole bottom row of the window is the theme's page colour", NULL);
        check(colOk, "and so is the whole right-hand column", NULL);
    }

    /* The page colour is the default item of the colour state list, resolved
     * through @color/page from a style the manifest theme only reaches through
     * its parent — and it is the window's, not a corner of it. */
    check(page > (w * h) * 8 / 10, "the page colour covers more than 80% of the window", NULL);
    check(pressed == 0, "the state list's pressed item is not what gets painted", NULL);

    /* The app's own content is on top of that page, not instead of it. */
    {
        int content = w * h - page - pressed;
        check(content > 0, "the activity's own views drew over the page", NULL);
    }

    remove(apkPath);
    if (failures) {
        printf("FAIL: %d window background checks failed\n", failures);
        return 1;
    }
    printf("SUCCESS: the theme's window background is the page the app's resources name\n");
    return 0;
}
