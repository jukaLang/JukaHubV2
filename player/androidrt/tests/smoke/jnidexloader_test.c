/* jnidexloader_test.c — the DEX class loader surface, on the host.
 *
 * A title can carry its own Java inside its native library as a DEX and load
 * it at run time: Slint (Cedinia's UI toolkit) hands a ByteBuffer to
 * dalvik.system.InMemoryDexClassLoader, resolves "SlintAndroidJavaHelper"
 * through it (Class.forName with the loader, then loadClass) and calls the
 * helper for the safe area, the view rectangle and the clipboard. None of
 * that Java runs here, so the class is a phantom that answers defaults — but
 * it must exist, be a ClassLoader, and answer the queries the app
 * dereferences instead of aborting on null.
 *
 * This drives that path through the JNIEnv tables the way the jni bindings do
 * (FindClass, NewObject, GetMethodID, GetStaticMethodID, Class.forName), with
 * no runner, no device and no GPU. Every check prints PASS or FAIL; the exit
 * status is 0 only when all of them passed.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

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
    S_GetVersion = 4,
    S_FindClass = 6,
    S_ExceptionClear = 17,
    S_NewObjectA = 30,
    S_GetObjectClass = 31,
    S_IsInstanceOf = 32,
    S_GetMethodID = 33,
    S_GetStaticMethodID = 113,
    S_CallStaticObjectMethodA = 116,
    S_NewStringUTF = 167,
    S_ExceptionCheck = 228,
    S_NewDirectByteBuffer = 229,
};

typedef void *(*FnFindClass)(void *env, const char *name);
typedef void *(*FnNewObjectA)(void *env, void *clazz, void *mid, const void *args);
typedef void *(*FnGetMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnGetStaticMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnCallStaticObjectMethodA)(void *env, void *clazz, void *mid, const void *args);
typedef void *(*FnNewStringUTF)(void *env, const char *utf);
typedef void *(*FnNewDirectByteBuffer)(void *env, void *address, int64_t capacity);
typedef unsigned char (*FnExceptionCheck)(void *env);
typedef void (*FnExceptionClear)(void *env);
typedef void *(*FnGetObjectClass)(void *env, void *obj);
typedef unsigned char (*FnIsInstanceOf)(void *env, void *obj, void *clazz);
typedef int32_t (*FnGetVersion)(void *env);

static void *g_env;
#define FN(slot, type) ((type)(*(void *const *const *)g_env)[slot])

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}

/* Call through the same helper jnibase.c's implementations use. */
static int call(ApakJObject *self, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

static int check_no_exception(const char *what) {
    if (FN(S_ExceptionCheck, FnExceptionCheck)(g_env)) {
        FN(S_ExceptionClear, FnExceptionClear)(g_env);
        check(0, what, "a Java exception was left pending");
        return 0;
    }
    check(1, what, NULL);
    return 1;
}

int main(void) {
    static ApakJniConfig cfg;
    ApakJValue ret, args[3];
    ApakJObject *loader, *helper, *rect, *thr, *arr;
    void *dexLoaderClass, *ctor, *loaderClass, *classClass, *forName, *helperClass;
    void *v;

    setvbuf(stdout, NULL, _IONBF, 0);

    cfg.packageName = "io.github.qarmin.cedinia";
    cfg.activityClass = "io.github.qarmin.cedinia.MainActivity";
    cfg.versionName = "12.0.2";
    cfg.apkPath = "cedinia.apk";
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.dataRoot = "jnisvc-data";
    cfg.filesDir = "jnisvc-data/files";
    cfg.externalDir = "jnisvc-data/external";
    cfg.obbDir = "jnisvc-data/obb";
    cfg.cacheDir = "jnisvc-data/cache";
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
    check(FN(S_GetVersion, FnGetVersion)(g_env) == APAK_JNI_VERSION_1_6, "the env reports JNI 1.6", NULL);

    /* 1. The two class loaders Slint falls back between. */
    dexLoaderClass = FN(S_FindClass, FnFindClass)(g_env, "dalvik/system/InMemoryDexClassLoader");
    check(dexLoaderClass != NULL, "FindClass(\"dalvik/system/InMemoryDexClassLoader\")", "null class");
    check(FN(S_FindClass, FnFindClass)(g_env, "dalvik/system/DexClassLoader") != NULL,
          "FindClass(\"dalvik/system/DexClassLoader\")", "null class");
    check(FN(S_FindClass, FnFindClass)(g_env, "dalvik/system/BaseDexClassLoader") != NULL,
          "FindClass(\"dalvik/system/BaseDexClassLoader\")", "null class");

    /* 2. Constructing one the way the bindings do: a ByteBuffer and a parent
     *    loader (both null here — the bytes are the app's and never run). */
    if (dexLoaderClass) {
        char bytes[8] = { 'd', 'e', 'x', '\n', '0', '3', '5', 0 };
        ctor = FN(S_GetMethodID, FnGetMethodID)(g_env, dexLoaderClass, "<init>",
                                               "(Ljava/nio/ByteBuffer;Ljava/lang/ClassLoader;)V");
        check(ctor != NULL, "InMemoryDexClassLoader.<init>(ByteBuffer, ClassLoader)", "no constructor");
        memset(args, 0, sizeof args);
        args[0].l = FN(S_NewDirectByteBuffer, FnNewDirectByteBuffer)(g_env, bytes, 8);
        args[1].l = NULL;
        loader = (ApakJObject *)FN(S_NewObjectA, FnNewObjectA)(g_env, dexLoaderClass, ctor, args);
        check(loader != NULL, "a DEX class loader object exists", "NewObject returned null");
        check_no_exception("constructing it leaves no exception");
    } else {
        loader = NULL;
    }

    loaderClass = FN(S_FindClass, FnFindClass)(g_env, "java/lang/ClassLoader");
    if (loader && loaderClass) {
        void *klass = FN(S_GetObjectClass, FnGetObjectClass)(g_env, loader);
        check(klass && FN(S_IsInstanceOf, FnIsInstanceOf)(g_env, loader, loaderClass),
              "the DEX loader is a java.lang.ClassLoader", "IsInstanceOf said no");
    }

    /* 3. Class.forName(name, false, loader) — the path the jni bindings use,
     *    with the default-package name they spell with a leading dot. */
    classClass = FN(S_FindClass, FnFindClass)(g_env, "java/lang/Class");
    helperClass = NULL;
    if (classClass && loader) {
        forName = FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, classClass, "forName",
                                                              "(Ljava/lang/String;ZLjava/lang/ClassLoader;)Ljava/lang/Class;");
        check(forName != NULL, "Class.forName(String, boolean, ClassLoader)", "no such method");
        if (forName) {
            memset(args, 0, sizeof args);
            args[0].l = FN(S_NewStringUTF, FnNewStringUTF)(g_env, ".SlintAndroidJavaHelper");
            args[1].z = 0;
            args[2].l = loader;
            v = FN(S_CallStaticObjectMethodA, FnCallStaticObjectMethodA)(g_env, classClass, forName, args);
            helperClass = v;
            check(v != NULL, "Class.forName(\".SlintAndroidJavaHelper\", false, dexLoader)", "null class");
            check_no_exception("Class.forName leaves no exception");
        }
    }

    /* 4. loadClass() on the loader itself, the other route to the same class. */
    if (loader) {
        memset(&ret, 0, sizeof ret);
        memset(args, 0, sizeof args);
        args[0].l = FN(S_NewStringUTF, FnNewStringUTF)(g_env, "CediniaFilePicker");
        if (call(loader, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;", args, &ret) == 0 && ret.l)
            check(1, "dexLoader.loadClass(\"CediniaFilePicker\")", NULL);
        else
            check(0, "dexLoader.loadClass(\"CediniaFilePicker\")", "null class");
        check_no_exception("loadClass leaves no exception");
    }

    /* 5. The helper's Java does not run here, but the values the app
     *    dereferences must be real objects: a Rect (never null) and a String. */
    if (helperClass) {
        helper = apak_jniNewInstance("SlintAndroidJavaHelper");
        check(helper != NULL, "the helper class has instances", "NewInstance returned null");
    } else {
        helper = NULL;
    }
    if (helper) {
        memset(&ret, 0, sizeof ret);
        check(call(helper, "get_safe_area", "()Landroid/graphics/Rect;", NULL, &ret) == 0 && ret.l != NULL,
              "get_safe_area() -> a Rect (the app dereferences it)", "null Rect");
        rect = (ApakJObject *)ret.l;
        if (rect) {
            ApakJValue w, h;
            check(call(rect, "width", "()I", NULL, &w) == 0 && w.i == 0, "the safe area's width is 0", "non-zero");
            check(call(rect, "height", "()I", NULL, &h) == 0 && h.i == 0, "the safe area's height is 0", "non-zero");
        }
        memset(&ret, 0, sizeof ret);
        check(call(helper, "get_view_rect", "()Landroid/graphics/Rect;", NULL, &ret) == 0 && ret.l != NULL,
              "get_view_rect() -> a Rect", "null Rect");
        rect = (ApakJObject *)ret.l;
        if (rect) {
            ApakJValue w, h;
            check(call(rect, "width", "()I", NULL, &w) == 0 && w.i == 1280, "the view rect is the panel's width",
                  "not 1280");
            check(call(rect, "height", "()I", NULL, &h) == 0 && h.i == 720, "the view rect is the panel's height",
                  "not 720");
        }
        memset(&ret, 0, sizeof ret);
        check(call(helper, "get_clipboard", "()Ljava/lang/String;", NULL, &ret) == 0 && ret.l != NULL,
              "get_clipboard() -> an empty String, not null", "null String");
        if (ret.l) {
            const char *s = apak_jniStringUtf((ApakJObject *)ret.l);
            check(s != NULL && s[0] == '\0', "the clipboard is empty", "not empty");
        }
        check_no_exception("the helper's queries leave no exception");
    }

    /* 5b. By-shape answers: a Java activity that is a shell over its own native
     * engine asks its own class for the paths and panel it would otherwise get
     * from the framework (Luanti: getUserDataPath/getCachePath/getDisplayWidth/
     * getDisplayHeight/getDensity). Null there aborts the engine, so the phantom
     * answers the runtime's own directories, panel size and density instead. */
    if (helper) {
        const char *s;
        memset(&ret, 0, sizeof ret);
        check(call(helper, "getUserDataPath", "()Ljava/lang/String;", NULL, &ret) == 0 && ret.l != NULL,
              "getUserDataPath() answers the runtime's data directory", "null String");
        s = ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL;
        check(s && strcmp(s, "jnisvc-data/files") == 0, "it is the files directory", s ? s : "null");
        memset(&ret, 0, sizeof ret);
        check(call(helper, "getCachePath", "()Ljava/lang/String;", NULL, &ret) == 0 && ret.l != NULL,
              "getCachePath() answers the cache directory", "null String");
        s = ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL;
        check(s && strcmp(s, "jnisvc-data/cache") == 0, "it is the cache directory", s ? s : "null");
        memset(&ret, 0, sizeof ret);
        check(call(helper, "getExternalFilesPath", "()Ljava/lang/String;", NULL, &ret) == 0 && ret.l != NULL,
              "a get*External*Path() answers the external directory", "null String");
        s = ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL;
        check(s && strcmp(s, "jnisvc-data/external") == 0, "it is the external directory", s ? s : "null");
        memset(&ret, 0, sizeof ret);
        check(call(helper, "getDisplayWidth", "()I", NULL, &ret) == 0 && ret.i == 1280,
              "getDisplayWidth() is the panel's width", "not 1280");
        check(call(helper, "getDisplayHeight", "()I", NULL, &ret) == 0 && ret.i == 720,
              "getDisplayHeight() is the panel's height", "not 720");
        memset(&ret, 0, sizeof ret);
        check(call(helper, "getDensity", "()F", NULL, &ret) == 0 && ret.f > 1.20f && ret.f < 1.30f,
              "getDensity() is the panel's dpi/160 (200 dpi -> 1.25)", "not 1.25");
        check_no_exception("the by-shape answers leave no exception");
    }

    /* 6. The two java.lang members the jni crate reaches during that startup. */
    thr = apak_jniNewInstance("java/lang/Throwable");
    if (thr) {
        memset(args, 0, sizeof args);
        args[0].l = NULL;
        check(call(thr, "addSuppressed", "(Ljava/lang/Throwable;)V", args, NULL) == 0,
              "Throwable.addSuppressed(null) is accepted", "no such method");
        memset(&ret, 0, sizeof ret);
        check(call(thr, "getSuppressed", "()[Ljava/lang/Throwable;", NULL, &ret) == 0 && ret.l != NULL,
              "Throwable.getSuppressed() -> an empty array", "null array");
        arr = (ApakJObject *)ret.l;
        if (arr) {
            int32_t len = -1;
            char elem = 0;
            apak_jniArrayData(arr, &len, &elem);
            check(len == 0, "the suppressed list is empty", "not empty");
        }
        check_no_exception("the Throwable calls leave no exception");
    }
    thr = apak_jniNewInstance("java/lang/Thread");
    if (thr) {
        memset(args, 0, sizeof args);
        args[0].l = loader;
        check(call(thr, "setContextClassLoader", "(Ljava/lang/ClassLoader;)V", args, NULL) == 0,
              "Thread.setContextClassLoader(loader)", "no such method");
        memset(&ret, 0, sizeof ret);
        check(call(thr, "getContextClassLoader", "()Ljava/lang/ClassLoader;", NULL, &ret) == 0 && ret.l != NULL,
              "Thread.getContextClassLoader() -> a loader, not null", "null loader");
        check_no_exception("the Thread calls leave no exception");
    }

    if (failures) {
        printf("FAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("SUCCESS: every DEX loader check passed\n");
    return 0;
}
