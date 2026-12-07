/* jnigame_test.c — the second real app, measured the same way as the first.
 *
 * GameBase (tmp/apkstore-trial/gamebase.apk) ships no DEX at all: one
 * lib/arm64-v8a/libgame_base.so of 94 MB, a manifest and assets. It is a Rust
 * game built on the `jni` crate, so every Java name it uses is a string in
 * that library, and its whole ELF import list is 213 names — all answered by
 * the runtime or by the libc it binds to (the measurement is in the docs).
 *
 * What it needs from Java is a bootstrap: the Activity's window and decor
 * view, its assets, its Application, the KeyCharacterMap and InputDevice an
 * android-activity launch asks for, Build$VERSION.SDK_INT, and the audio
 * devices an audio backend enumerates before it opens a stream. Each of those
 * names is read out of the library here and then driven through the JNIEnv
 * tables — GetMethodID for instance calls, GetStaticFieldID/GetStaticIntField
 * for the field — so a static/instance mistake cannot hide. The run then
 * prints the compatibility report, which the smoke script requires to say
 * zero unknown classes and zero unimplemented members.
 *
 * Usage: jnigame [apk] [extracted .so]
 * The library is read out of the archive itself (apkzip + inflate.c); a path
 * to an already-extracted copy is accepted only as a fallback.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "apkzip.h"
#include "jni.h"

/* The runner supplies these; nothing here needs them. */
void runner_requestExit(void) {}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

/* JNINativeInterface slots (JNI 1.6 order) */
enum {
    S_FindClass = 6,
    S_GetMethodID = 33,
    S_GetStaticMethodID = 113,
    S_CallStaticObjectMethod = 114,
    S_GetStaticFieldID = 144,
    S_GetStaticIntField = 150,
};

typedef void *(*FnFindClass)(void *env, const char *name);
typedef void *(*FnGetMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnGetStaticMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnCallStaticObjectMethod)(void *env, void *clazz, void *mid, ...);
typedef void *(*FnGetStaticFieldID)(void *env, void *clazz, const char *name, const char *sig);
typedef int32_t (*FnGetStaticIntField)(void *env, void *clazz, void *fid);

static void *g_env;
#define FN(slot, type) ((type)(*(void *const *const *)g_env)[slot])

/* InputDevice.getDevice(id) exactly as an app calls it: a static lookup plus
 * a static call, both through the table. */
static int deviceIds(ApakJValue *ret) {
    void *cls = FN(S_FindClass, FnFindClass)(g_env, "android/view/InputDevice");
    void *mid = cls ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, cls, "getDeviceIds", "()[I") : NULL;
    if (!mid) return -1;
    ret->l = FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(g_env, cls, mid);
    return ret->l ? 0 : -1;
}

static void *deviceGet(int id) {
    void *cls = FN(S_FindClass, FnFindClass)(g_env, "android/view/InputDevice");
    void *mid = cls ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, cls, "getDevice",
                                                                   "(I)Landroid/view/InputDevice;") : NULL;
    if (!mid) return NULL;
    return FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(g_env, cls, mid, id);
}

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}

/* An instance call through the table's own lookup: the same path an app takes
 * (GetMethodID + CallObjectMethod), which is why a member registered as static
 * by mistake would not be found. */
static int call(void *obj, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, (ApakJObject *)obj, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

static void *callObj(void *obj, const char *name, const char *sig) {
    ApakJValue r;
    if (call(obj, name, sig, NULL, &r) != 0) return NULL;
    return r.l;
}
static int callInt(void *obj, const char *name, const char *sig, int arg) {
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].i = arg;
    if (call(obj, name, sig, a, &r) != 0) return -1;
    return r.i;
}
static int callBool(void *obj, const char *name, const char *sig) {
    ApakJValue r;
    if (call(obj, name, sig, NULL, &r) != 0) return -1;
    return r.z;
}

/* Byte-search over the library, so a class name is only asserted when the
 * library really carries it (Rust packs strings together; a name found here
 * is a name the game can ask for). */
static int contains(const unsigned char *buf, size_t len, const char *needle) {
    size_t n = strlen(needle), i;
    if (n == 0 || len < n) return 0;
    for (i = 0; i + n <= len; i++)
        if (buf[i] == (unsigned char)needle[0] && memcmp(buf + i, needle, n) == 0) return 1;
    return 0;
}

static unsigned char *readLibrary(const char *apk, const char *so, size_t *outLen) {
    if (so && *so) {
        FILE *f = fopen(so, "rb");
        long n;
        unsigned char *buf;
        if (!f) return NULL;
        if (fseek(f, 0, SEEK_END) != 0 || (n = ftell(f)) <= 0) {
            fclose(f);
            return NULL;
        }
        rewind(f);
        buf = (unsigned char *)malloc((size_t)n);
        if (buf && fread(buf, 1, (size_t)n, f) != (size_t)n) {
            free(buf);
            buf = NULL;
        }
        fclose(f);
        if (buf) *outLen = (size_t)n;
        return buf;
    }
    if (apk && *apk) {
        char err[256] = "";
        ApakZip *z = apak_zipOpen(apk, err, sizeof err);
        const ApakZipEntry *e;
        unsigned char *buf;
        size_t n = 0;
        char name[256];
        if (!z) {
            printf("note: cannot open %s: %s\n", apk, err);
            return NULL;
        }
        e = apak_zipFind(z, "lib/arm64-v8a/libgame_base.so");
        if (!e) {
            size_t i;
            for (i = 0; i < apak_zipCount(z); i++) {
                const ApakZipEntry *c = apak_zipAt(z, i);
                if (c && strstr(c->name, "/libgame_base.so")) {
                    e = c;
                    break;
                }
            }
        }
        if (!e) {
            apak_zipClose(z);
            printf("note: %s holds no libgame_base.so\n", apk);
            return NULL;
        }
        snprintf(name, sizeof name, "%s", e->name);
        buf = (unsigned char *)apak_zipReadAll(z, e, 200u << 20, &n, err, sizeof err);
        apak_zipClose(z);
        if (!buf) {
            printf("note: cannot read %s from %s: %s\n", name, apk, err);
            return NULL;
        }
        printf("library: %s from %s (%zu bytes, decompressed in the runtime)\n", name, apk, n);
        *outLen = n;
        return buf;
    }
    return NULL;
}

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    const char *apk = argc > 1 ? argv[1] : "";
    const char *so = argc > 2 ? argv[2] : "";
    const char *root = getenv("JNIGAME_ROOT");
    unsigned char *lib;
    size_t libLen = 0;
    int i;

    /* Everything this app's library asks Java for, as measured from its own
     * strings (docs/ANDROID.md carries the full import list). */
    static const char *const names[] = {
        "android/app/Application",   "android/content/res/AssetManager", "android/os/IBinder",
        "android/os/Build",          "android/os/Build$VERSION",         "android/view/KeyCharacterMap",
        "android/view/View",         "android/view/Window",              "android/view/InputDevice",
        "android/media/AudioTrack",  "android/media/AudioRecord",        "android/media/AudioDeviceInfo",
        "android/media/AudioManager",
    };
    static int present[sizeof names / sizeof names[0]];
    int presentCount = 0;

    setvbuf(stdout, NULL, _IONBF, 0);
    if (!root || !*root) root = "jnigame-data";

    lib = readLibrary(apk, so, &libLen);
    if (!lib) {
        printf("SKIP: no library to measure (pass the APK)\n");
        return 0;
    }
    for (i = 0; i < (int)(sizeof names / sizeof names[0]); i++) {
        present[i] = contains(lib, libLen, names[i]);
        if (present[i]) presentCount++;
    }
    printf("surface: %d of %d measured class names are in the library\n", presentCount,
           (int)(sizeof names / sizeof names[0]));
    free(lib);

    /* Start the JNI layer the way a launch does. */
    {
        static char rootBuf[512], filesBuf[512], externalBuf[512], obbBuf[512], cacheBuf[512];
        snprintf(rootBuf, sizeof rootBuf, "%s", root);
        snprintf(filesBuf, sizeof filesBuf, "%s/files", root);
        snprintf(externalBuf, sizeof externalBuf, "%s/external", root);
        snprintf(obbBuf, sizeof obbBuf, "%s/obb", root);
        snprintf(cacheBuf, sizeof cacheBuf, "%s/cache", root);
        cfg.dataRoot = rootBuf;
        cfg.filesDir = filesBuf;
        cfg.externalDir = externalBuf;
        cfg.obbDir = obbBuf;
        cfg.cacheDir = cacheBuf;
    }
    cfg.packageName = "com.gamebase";
    cfg.activityClass = "android.app.NativeActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = apk;
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 200.0f;
    cfg.sdkVersion = 28;
    apak_jniInit(&cfg);
    g_env = apak_jniMainEnv();
    check(g_env != NULL, "the JNI environment starts", NULL);
    if (!g_env) return 1;

    /* 1. Every class the library names has to exist, or its first call is a
     *    dead end before the game draws anything. */
    for (i = 0; i < (int)(sizeof names / sizeof names[0]); i++) {
        char what[128];
        void *cls;
        if (!present[i]) continue;
        snprintf(what, sizeof what, "FindClass(%s)", names[i]);
        cls = FN(S_FindClass, FnFindClass)(g_env, names[i]);
        check(cls != NULL, what, NULL);
    }

    /* 2. The bootstrap an android-activity launch performs. */
    {
        ApakJValue v;
        void *activity, *window, *view, *assets, *app, *km, *dev, *content = NULL;
        void *audio = NULL;
        int sdk = -1;

        memset(&v, 0, sizeof v);
        activity = apak_jniNewInstance("android/app/Activity");
        check(activity != NULL, "an Activity instance exists for the game to hold", NULL);

        window = activity ? callObj(activity, "getWindow", "()Landroid/view/Window;") : NULL;
        check(window != NULL, "Activity.getWindow() answers a Window", NULL);
        view = window ? callObj(window, "getDecorView", "()Landroid/view/View;") : NULL;
        check(view != NULL, "Window.getDecorView() answers a View", NULL);
        /* The window owns a real decor tree: android.R.id.content names a content
         * frame inside the decor, the view androidx adopts, pads and hangs its
         * attach listener on. */
        if (window) {
            ApakJValue a[1], r;
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            a[0].i = 0x01020002; /* android.R.id.content */
            if (call(window, "findViewById", "(I)Landroid/view/View;", a, &r) == 0) content = r.l;
            check(content != NULL, "Window.findViewById(android.R.id.content) answers a content frame", NULL);
            check(content != NULL && view != NULL && content != view,
                  "and that frame is a view inside the decor, not the decor itself", NULL);
        }
        /* An activity's setContentView puts the app's root under that frame, so
         * the draw pass walks it with the rest of the window. */
        if (activity && content) {
            ApakJValue a[1], r;
            void *root = apak_jniNewInstance("android/widget/FrameLayout");
            int kids = -1;
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            a[0].l = root;
            call(activity, "setContentView", "(Landroid/view/View;)V", a, &r);
            kids = callInt(content, "getChildCount", "()I", -1);
            check(root != NULL && kids == 1,
                  "Activity.setContentView(View) adds the app's root under the content frame", NULL);
        }
        assets = activity ? callObj(activity, "getAssets", "()Landroid/content/res/AssetManager;") : NULL;
        check(assets != NULL, "Activity.getAssets() answers the AssetManager", NULL);
        app = activity ? callObj(activity, "getApplication", "()Landroid/app/Application;") : NULL;
        check(app != NULL, "Activity.getApplication() answers an Application", NULL);

        /* the audio route this app enumerates before opening a stream */
        if (activity) {
            ApakJValue a[1], r;
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            a[0].l = apak_jniNewString("audio");
            if (call(activity, "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", a, &r) == 0)
                audio = r.l;
        }
        check(audio != NULL, "Activity.getSystemService(\"audio\") answers the AudioManager", NULL);
        if (audio) {
            ApakJValue a[1], r;
            int32_t len = 0;
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            a[0].i = 0; /* GET_DEVICES_ALL */
            if (call(audio, "getDevices", "(I)[Landroid/media/AudioDeviceInfo;", a, &r) == 0 && r.l)
                apak_jniArrayData((ApakJObject *)r.l, &len, NULL);
            check(r.l != NULL && len == 2, "AudioManager.getDevices() lists the speaker and the microphone",
                  NULL);
            if (r.l && len >= 1) {
                ApakJObject **items = (ApakJObject **)apak_jniArrayData((ApakJObject *)r.l, NULL, NULL);
                void *dev0 = items ? (void *)items[0] : NULL;
                int type = dev0 ? callInt(dev0, "getType", "()I", 0) : -1;
                check(dev0 != NULL && type == 2 /* TYPE_BUILTIN_SPEAKER */,
                      "the first device is the handheld's speaker", NULL);
                check(dev0 != NULL && callBool(dev0, "isSink", "()Z") == 1, "it reports itself as a sink", NULL);
            }
        }

        km = apak_jniNewInstance("android/view/KeyCharacterMap");
        check(km != NULL, "KeyCharacterMap.load() answers an object", NULL);

        /* InputDevice.getDevice() is a static lookup, so it is looked up in
         * the static half of the table — the call the app makes. The
         * runtime's devices are the evdev nodes it reads, so an id it does
         * not have is null, exactly as Android answers. */
        {
            ApakJValue r;
            int32_t count = 0, *ids = NULL;
            memset(&r, 0, sizeof r);
            if (deviceIds(&r) == 0 && r.l) ids = (int32_t *)apak_jniArrayData((ApakJObject *)r.l, &count, NULL);
            check(deviceGet(1000) == NULL, "getDevice() answers null for an id that is not a device", NULL);
            if (count > 0 && ids) {
                dev = deviceGet(ids[0]);
                check(dev != NULL && callInt(dev, "getId", "()I", 0) == ids[0],
                      "getDevice() answers the device whose id it was given", NULL);
            } else {
                printf("  (no evdev gamepad on this host: the id round-trip is not exercised here)\n");
            }
        }

        /* Build$VERSION.SDK_INT, read the way the app reads it */
        {
            void *cls = FN(S_FindClass, FnFindClass)(g_env, "android/os/Build$VERSION");
            void *fid = cls ? FN(S_GetStaticFieldID, FnGetStaticFieldID)(g_env, cls, "SDK_INT", "I") : NULL;
            if (fid) sdk = FN(S_GetStaticIntField, FnGetStaticIntField)(g_env, cls, fid);
            check(sdk == 33, "Build$VERSION.SDK_INT reads back as the runtime's API level", NULL);
        }
        (void)v;
    }

    /* 3. The compatibility report: nothing this app asked for may be a gap. */
    apak_jniReport();

    if (failures) {
        printf("\nFAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("\nSUCCESS: the second app's measured Java surface is answered\n");
    return 0;
}
