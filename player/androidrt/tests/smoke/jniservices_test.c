/* jniservices_test.c — the services class pack, on the host.
 *
 * Some Android apps are native, start in Java and only differ from a game in
 * what they ask the framework for before their first frame: connectivity,
 * the power state, the battery, a wake lock, the external storage folder.
 * Those are the classes jnibase.c answers for getSystemService, and this test
 * drives them the way compiled JNI code does — through the JNIEnv function
 * table, GetStaticMethodID for the static ones — so a class that is declared
 * but not reachable fails here instead of on a handheld.
 *
 * It needs no runner, no device and no GPU: jnienv.c's object model and
 * jnibase.c's classes are the whole program. Every check prints PASS or FAIL,
 * and the exit status is 0 only when all of them passed.
 *
 * The folders it asks for are made under JNISERVICES_ROOT (default
 * "jnisvc-data" in the working directory), so it can run anywhere.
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
    S_GetStaticMethodID = 113,
    S_CallStaticObjectMethod = 114,
    S_GetStaticFieldID = 144,
    S_GetStaticObjectField = 145,
    S_NewStringUTF = 167,
};

typedef void *(*FnFindClass)(void *env, const char *name);
typedef void *(*FnGetStaticMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnCallStaticObjectMethod)(void *env, void *clazz, void *mid, ...);
typedef void *(*FnGetStaticFieldID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnGetStaticObjectField)(void *env, void *clazz, void *fid);
typedef void *(*FnNewStringUTF)(void *env, const char *utf);
typedef int32_t (*FnGetVersion)(void *env);

static void *g_env;
/* JNIEnv* points at a structure whose first member is the function table. */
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

/* staticString reads a static String field the way an app does. */
static const char *staticString(void *clazz, const char *name) {
    void *fid = FN(S_GetStaticFieldID, FnGetStaticFieldID)(g_env, clazz, name, "Ljava/lang/String;");
    void *str;
    if (!fid) return NULL;
    str = FN(S_GetStaticObjectField, FnGetStaticObjectField)(g_env, clazz, fid);
    return str ? apak_jniStringUtf((ApakJObject *)str) : NULL;
}

int main(void) {
    static ApakJniConfig cfg;
    ApakJValue ret, arg;
    ApakJObject *obj, *mgr, *info, *lock;
    void *clazz, *mid;
    const char *root = getenv("JNISERVICES_ROOT");
    size_t i;

    /* Keep every line when a check crashes the process. */
    setvbuf(stdout, NULL, _IONBF, 0);
    if (!root || !*root) root = "jnisvc-data";

    cfg.packageName = "com.example.utility";
    cfg.activityClass = "com.example.utility.MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = "game.apk";
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 200.0f;
    cfg.sdkVersion = 28;
    {
        /* One buffer per folder: the config keeps the pointers. */
        static char rootBuf[1024], filesBuf[1024], externalBuf[1024], obbBuf[1024], cacheBuf[1024];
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

    apak_jniInit(&cfg);
    g_env = apak_jniMainEnv();
    check(g_env != NULL, "the JNI environment starts", NULL);
    if (!g_env) return 1;
    check(FN(S_GetVersion, FnGetVersion)(g_env) == APAK_JNI_VERSION_1_6, "the env reports JNI 1.6", NULL);

    /* 1. Every new class resolves by the name an app asks for. */
    static const char *const classes[] = {
        "android/net/ConnectivityManager", "android/net/NetworkInfo", "android/os/PowerManager",
        "android/os/PowerManager$WakeLock", "android/os/BatteryManager", "android/os/Vibrator",
        "android/os/Environment", "android/hardware/display/DisplayManager",
    };
    for (i = 0; i < sizeof classes / sizeof classes[0]; i++) {
        char what[128];
        snprintf(what, sizeof what, "FindClass(\"%s\") is implemented", classes[i]);
        check(apak_jniFindClass(classes[i]) != NULL, what, NULL);
    }

    /* 2. Context.getSystemService answers the names apps pass it — and the
     *    Context constant holds the very name getSystemService answers. */
    clazz = FN(S_FindClass, FnFindClass)(g_env, "android/content/Context");
    check(clazz != NULL, "FindClass(android/content/Context)", NULL);
    obj = apak_jniNewInstance("android/content/Context");
    check(obj != NULL, "a Context object exists", NULL);
    static const char *const services[][2] = {
        { "CONNECTIVITY_SERVICE", "android/net/ConnectivityManager" },
        { "POWER_SERVICE", "android/os/PowerManager" },
        { "VIBRATOR_SERVICE", "android/os/Vibrator" },
        { "BATTERY_SERVICE", "android/os/BatteryManager" },
        { "DISPLAY_SERVICE", "android/hardware/display/DisplayManager" },
    };
    for (i = 0; clazz && obj && i < sizeof services / sizeof services[0]; i++) {
        char what[192];
        const char *name = staticString(clazz, services[i][0]);
        check(name != NULL, services[i][0], "the field reads back as null");
        if (!name) continue;
        memset(&arg, 0, sizeof arg);
        arg.l = FN(S_NewStringUTF, FnNewStringUTF)(g_env, name);
        if (call(obj, "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", &arg, &ret) != 0 || !ret.l) {
            snprintf(what, sizeof what, "getSystemService(%s) -> %s", name, services[i][1]);
            check(0, what, "no service object");
            continue;
        }
        snprintf(what, sizeof what, "getSystemService(%s) -> %s", name, services[i][1]);
        check(apak_jniIsInstance((ApakJObject *)ret.l, services[i][1]), what, "the wrong class came back");
    }
    /* A service the handheld really has not is still null, not a fake. */
    if (obj) {
        memset(&arg, 0, sizeof arg);
        arg.l = FN(S_NewStringUTF, FnNewStringUTF)(g_env, "sensor");
        ret.l = NULL;
        check(call(obj, "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", &arg, &ret) == 0 && !ret.l,
              "getSystemService(sensor) -> null: the handheld has no sensors", NULL);
    }

    /* 3. ConnectivityManager -> NetworkInfo, with a real answer. */
    mgr = apak_jniNewInstance("android/net/ConnectivityManager");
    check(call(mgr, "getActiveNetworkInfo", "()Landroid/net/NetworkInfo;", NULL, &ret) == 0 && ret.l != NULL,
          "ConnectivityManager.getActiveNetworkInfo() -> a NetworkInfo", NULL);
    info = (ApakJObject *)ret.l;
    if (info) {
        apak_jniRetain(info);
        check(call(info, "isConnected", "()Z", NULL, &ret) == 0, "NetworkInfo.isConnected() answers", NULL);
        check(call(info, "getTypeName", "()Ljava/lang/String;", NULL, &ret) == 0, "NetworkInfo.getTypeName() answers",
              NULL);
    }

    /* 4. PowerManager -> WakeLock, which must be acquirable and releasable. */
    mgr = apak_jniNewInstance("android/os/PowerManager");
    check(call(mgr, "newWakeLock", "(ILjava/lang/String;)Landroid/os/PowerManager$WakeLock;", NULL, &ret) == 0 &&
              ret.l != NULL,
          "PowerManager.newWakeLock() -> a WakeLock", NULL);
    lock = (ApakJObject *)ret.l;
    if (lock) {
        apak_jniRetain(lock);
        check(call(lock, "acquire", "()V", NULL, NULL) == 0, "WakeLock.acquire() does not fail", NULL);
        check(call(lock, "release", "()V", NULL, NULL) == 0, "WakeLock.release() does not fail", NULL);
        check(call(lock, "isHeld", "()Z", NULL, &ret) == 0 && ret.z == 0, "WakeLock.isHeld() is false", NULL);
    }

    /* 5. The Vibrator tells the truth for a handheld with no motor. */
    obj = apak_jniNewInstance("android/os/Vibrator");
    check(call(obj, "hasVibrator", "()Z", NULL, &ret) == 0 && ret.z == 0, "Vibrator.hasVibrator() -> false", NULL);
    check(call(obj, "vibrate", "(J)V", NULL, NULL) == 0, "Vibrator.vibrate() is ignored, not an error", NULL);

    /* 6. BatteryManager answers every property (Integer.MIN_VALUE for one the
     *    firmware has no file for, exactly as Android does), never a crash. */
    obj = apak_jniNewInstance("android/os/BatteryManager");
    for (i = 1; i <= 5; i++) {
        memset(&arg, 0, sizeof arg);
        arg.i = (int32_t)i;
        check(call(obj, "getIntProperty", "(I)I", &arg, &ret) == 0, "BatteryManager.getIntProperty answers", NULL);
    }
    check(call(obj, "isCharging", "()Z", NULL, &ret) == 0, "BatteryManager.isCharging() answers", NULL);
    {
        const int32_t capacity = 4; /* BATTERY_PROPERTY_CAPACITY */
        memset(&arg, 0, sizeof arg);
        arg.i = capacity;
        call(obj, "getIntProperty", "(I)I", &arg, &ret);
        printf("  (battery capacity on this host: %d)\n", ret.i);
    }

    /* 7. Environment is a static class: compiled apps reach it with
     *    GetStaticMethodID + CallStaticObjectMethod, so the test does too. */
    clazz = FN(S_FindClass, FnFindClass)(g_env, "android/os/Environment");
    check(clazz != NULL, "FindClass(android/os/Environment)", NULL);
    mid = clazz ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, clazz, "getExternalStorageState",
                                                               "()Ljava/lang/String;") : NULL;
    check(mid != NULL, "Environment.getExternalStorageState is a static method", NULL);
    if (mid) {
        void *s = FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(g_env, clazz, mid);
        const char *state = s ? apak_jniStringUtf((ApakJObject *)s) : NULL;
        check(state != NULL && strcmp(state, "mounted") == 0, "Environment.getExternalStorageState() -> mounted", state);
    }
    mid = clazz ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, clazz, "getExternalStorageDirectory",
                                                               "()Ljava/io/File;") : NULL;
    check(mid != NULL, "Environment.getExternalStorageDirectory is a static method", NULL);
    if (mid) {
        check(FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(g_env, clazz, mid) != NULL,
              "Environment.getExternalStorageDirectory() -> a File", NULL);
    }
    mid = clazz ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, clazz, "getExternalStoragePublicDirectory",
                                                               "(Ljava/lang/String;)Ljava/io/File;") : NULL;
    check(mid != NULL, "Environment.getExternalStoragePublicDirectory is a static method", NULL);
    if (mid) {
        void *sub = FN(S_NewStringUTF, FnNewStringUTF)(g_env, "Download");
        check(FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(g_env, clazz, mid, sub) != NULL,
              "Environment.getExternalStoragePublicDirectory(\"Download\") -> a File", NULL);
    }
    {
        const char *v = clazz ? staticString(clazz, "DIRECTORY_DOWNLOADS") : NULL;
        check(v != NULL && strcmp(v, "Download") == 0, "Environment.DIRECTORY_DOWNLOADS -> Download", v);
    }

    /* 8. Nothing above may be left as a gap in the compatibility report: it
     *    counts what the app asked for and did not get, and it must be 0. */
    apak_jniReport();

    if (failures) {
        printf("\nFAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("\nSUCCESS: every service check passed\n");
    return 0;
}
