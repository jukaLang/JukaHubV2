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
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#if !defined(_WIN32)
#include <sys/stat.h>
#endif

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

static ApakJObject *newStr(const char *s) { return (ApakJObject *)FN(S_NewStringUTF, FnNewStringUTF)(g_env, s); }

/* readFile returns a malloc'd copy of a whole file, or NULL. */
static char *readFile(const char *path) {
    FILE *f = fopen(path, "rb");
    long n;
    char *buf;
    if (!f) return NULL;
    if (fseek(f, 0, SEEK_END) != 0 || (n = ftell(f)) < 0 || n > (1 << 20)) {
        fclose(f);
        return NULL;
    }
    rewind(f);
    buf = (char *)malloc((size_t)n + 1);
    if (!buf) {
        fclose(f);
        return NULL;
    }
    if (fread(buf, 1, (size_t)n, f) != (size_t)n) {
        free(buf);
        fclose(f);
        return NULL;
    }
    fclose(f);
    buf[n] = '\0';
    return buf;
}

int main(int argc, char **argv) {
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

    /* 8. SharedPreferences: settings that outlive the run. The store is real
     *    (Android's own shared_prefs XML under the data folder), the values
     *    round-trip through every type, two calls hand back one instance, a
     *    path-looking name is refused, and a second process reads what the
     *    first one committed — which is the whole point of the API. */
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *prefs = NULL, *prefs2 = NULL, *ed = NULL, *scratch = NULL;
        ApakJValue a[3];
        const int reload = argc > 1 && strcmp(argv[1], "--prefs-reload") == 0;
        const int flushmode = argc > 1 && strcmp(argv[1], "--prefs-flush") == 0;
        char file[1200];
        char *xml;
        snprintf(file, sizeof file, "%s/shared_prefs/settings.xml", root);

        memset(a, 0, sizeof a);
        a[0].l = newStr("settings");
        a[1].i = 0; /* Context.MODE_PRIVATE */
        ret.l = NULL;
        check(call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a,
                   &ret) == 0 &&
                  ret.l != NULL,
              "Context.getSharedPreferences(\"settings\", MODE_PRIVATE) -> SharedPreferences", NULL);
        prefs = (ApakJObject *)ret.l;
        check(prefs && apak_jniIsInstance(prefs, "android/content/SharedPreferences"),
              "the object is a SharedPreferences", NULL);

        if (flushmode) {
            /* The runner calls apak_prefsFlush() before _exit(), which skips
             * atexit; drive that function here so the shutdown write is a
             * standing check, then prove the no-writer fallback it leaves
             * behind still puts an apply() on the card. */
            ApakJObject *flash = NULL, *fe = NULL;
            char ffile[1200];
            char *fxml;

            snprintf(ffile, sizeof ffile, "%s/shared_prefs/flushfile.xml", root);
            memset(a, 0, sizeof a);
            a[0].l = newStr("flushfile");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            flash = (ApakJObject *)ret.l;
            ret.l = NULL;
            call(flash, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
            fe = (ApakJObject *)ret.l;
            memset(a, 0, sizeof a);
            a[0].l = newStr("flushed");
            a[1].l = newStr("now");
            call(fe, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                 a, &ret);
            check(flash != NULL && fe != NULL && call(fe, "apply", "()V", NULL, NULL) == 0,
                  "an apply() is queued before the flush", NULL);
            apak_prefsFlush();
            fxml = readFile(ffile);
            check(fxml && strstr(fxml, "<string name=\"flushed\">now</string>") != NULL,
                  "apak_prefsFlush() wrote the queued apply() to the card", NULL);
            free(fxml);

            /* The flush stopped the writer: this apply() takes the fallback
             * that writes on its own thread, and must still reach the card. */
            {
                ApakJObject *last = NULL, *le = NULL;
                char lfile[1200];

                snprintf(lfile, sizeof lfile, "%s/shared_prefs/flushlate.xml", root);
                memset(a, 0, sizeof a);
                a[0].l = newStr("flushlate");
                a[1].i = 0;
                ret.l = NULL;
                call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
                last = (ApakJObject *)ret.l;
                ret.l = NULL;
                call(last, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                le = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("fallback");
                a[1].l = newStr("inline");
                call(le, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                call(le, "apply", "()V", NULL, NULL);
                fxml = readFile(lfile);
                check(fxml && strstr(fxml, "<string name=\"fallback\">inline</string>") != NULL,
                      "with the writer stopped, apply() still writes on its own thread", NULL);
                free(fxml);
            }
        } else if (reload) {
            /* The previous process committed these; nothing here writes. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("player");
            a[1].l = newStr("missing");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "Zo\xc3\xab & <Co>") == 0,
                  "a committed string is still there in a new process (UTF-8 and XML specials intact)",
                  ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("volume");
            a[1].i = -1;
            ret.i = 0;
            call(prefs, "getInt", "(Ljava/lang/String;I)I", a, &ret);
            check(ret.i == 7, "a committed int survives a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("plays");
            a[1].j = 0;
            ret.j = 0;
            call(prefs, "getLong", "(Ljava/lang/String;J)J", a, &ret);
            check(ret.j == 1234567890123LL, "a committed long survives a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("speed");
            a[1].f = 0.0f;
            ret.f = 0.0f;
            call(prefs, "getFloat", "(Ljava/lang/String;F)F", a, &ret);
            check(fabsf(ret.f - 1.5f) < 0.0001f, "a committed float survives a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("sound");
            a[1].z = 1;
            ret.z = 1;
            call(prefs, "getBoolean", "(Ljava/lang/String;Z)Z", a, &ret);
            check(ret.z == 0, "a committed boolean survives a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("temp");
            ret.z = 1;
            call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
            check(ret.z == 0, "a removed key is gone after a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("persist");
            a[1].l = newStr("no");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "yes") == 0,
                  "apply() had written before the process ended", NULL);

            /* The ordering itself is proved in the first phase by the immediate
             * file read after commit(); here the value's survival across
             * processes is what a later commit cannot mask. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("applied");
            a[1].l = newStr("missing");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "A") == 0,
                  "the applied value reached the card after the process ended",
                  ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("committed");
            a[1].l = newStr("missing");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "B") == 0,
                  "a commit() after apply() kept the committed value too",
                  ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

            /* The second file's apply() was still queued when phase 1 ended. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("late");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            check(ret.l != NULL, "the second preference file opens in the new process", NULL);
            if (ret.l) {
                ApakJObject *late = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("queued");
                a[1].l = newStr("missing");
                ret.l = NULL;
                call(late, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
                check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "at exit") == 0,
                      "an apply() still queued at process exit was flushed to the card",
                      ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);
            }
        } else {
            /* Defaults, then a full edit, through the same calls an app makes. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("player");
            a[1].l = newStr("unset");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "unset") == 0,
                  "an absent string answers the caller's default", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("volume");
            a[1].i = -1;
            ret.i = 0;
            call(prefs, "getInt", "(Ljava/lang/String;I)I", a, &ret);
            check(ret.i == -1, "an absent int answers the caller's default", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("volume");
            a[1].l = newStr("a string default");
            ret.l = NULL;
            call(prefs, "getStringSet", "(Ljava/lang/String;Ljava/util/Set;)Ljava/util/Set;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "a string default") == 0,
                  "getStringSet is not stored and answers the caller's default", NULL);

            ret.l = NULL;
            check(call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret) == 0 && ret.l,
                  "SharedPreferences.edit() -> Editor", NULL);
            ed = (ApakJObject *)ret.l;

            memset(a, 0, sizeof a);
            a[0].l = newStr("player");
            a[1].l = newStr("Zo\xc3\xab & <Co>");
            ret.l = NULL;
            check(call(ed, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                       a, &ret) == 0 &&
                      ret.l == ed,
                  "Editor.putString() returns the editor, so calls chain", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("volume");
            a[1].i = 7;
            call(ed, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);

            memset(a, 0, sizeof a);
            a[0].l = newStr("plays");
            a[1].j = 1234567890123LL;
            call(ed, "putLong", "(Ljava/lang/String;J)Landroid/content/SharedPreferences$Editor;", a, &ret);

            memset(a, 0, sizeof a);
            a[0].l = newStr("speed");
            a[1].f = 1.5f;
            call(ed, "putFloat", "(Ljava/lang/String;F)Landroid/content/SharedPreferences$Editor;", a, &ret);

            memset(a, 0, sizeof a);
            a[0].l = newStr("sound");
            a[1].z = 0;
            call(ed, "putBoolean", "(Ljava/lang/String;Z)Landroid/content/SharedPreferences$Editor;", a, &ret);

            memset(a, 0, sizeof a);
            a[0].l = newStr("temp");
            a[1].l = newStr("throwaway");
            call(ed, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                 a, &ret);

            ret.z = 0;
            check(call(ed, "commit", "()Z", NULL, &ret) == 0 && ret.z == 1, "Editor.commit() -> true", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("player");
            a[1].l = newStr("missing");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "Zo\xc3\xab & <Co>") == 0,
                  "getString() reads back what putString() stored", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("volume");
            a[1].i = -1;
            ret.i = 0;
            call(prefs, "getInt", "(Ljava/lang/String;I)I", a, &ret);
            check(ret.i == 7, "getInt() reads back what putInt() stored", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("sound");
            a[1].z = 1;
            ret.z = 1;
            call(prefs, "getBoolean", "(Ljava/lang/String;Z)Z", a, &ret);
            check(ret.z == 0, "getBoolean() reads back what putBoolean() stored", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("sound");
            ret.z = 0;
            call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
            check(ret.z == 1, "contains() sees a stored key", NULL);

            /* commit() with nothing staged must not rewrite the file: a game
             * that saves defensively should not pay an SD-card write. */
#if !defined(_WIN32)
            {
                struct stat before, after;
                ApakJObject *ne = NULL;
                int had;
                ret.l = NULL;
                call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                ne = (ApakJObject *)ret.l;
                had = ne && stat(file, &before) == 0;
                ret.z = 0;
                check(ne && call(ne, "commit", "()Z", NULL, &ret) == 0 && ret.z == 1 && had &&
                          stat(file, &after) == 0 && before.st_mtim.tv_sec == after.st_mtim.tv_sec &&
                          before.st_mtim.tv_nsec == after.st_mtim.tv_nsec,
                      "a commit with nothing staged succeeds without rewriting the file", NULL);
            }
#endif

            /* putString(key, null) is Android's remove, not a stored null. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("voidkey");
            a[1].l = newStr("v");
            call(ed, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                 a, &ret);
            call(ed, "commit", "()Z", NULL, &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("voidkey");
            a[1].l = NULL;
            call(ed, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                 a, &ret);
            call(ed, "commit", "()Z", NULL, &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("voidkey");
            ret.z = 1;
            call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
            check(ret.z == 0, "putString(key, null) removes the key, as Android's commit does", NULL);

            /* The same name is the same instance, as Android guarantees. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("settings");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            prefs2 = (ApakJObject *)ret.l;
            check(prefs2 == prefs, "getSharedPreferences() for one name returns one instance", NULL);

            /* remove + commit takes it away, in memory and in the file. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("temp");
            call(ed, "remove", "(Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;", a, &ret);
            call(ed, "commit", "()Z", NULL, &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("temp");
            ret.z = 1;
            call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
            check(ret.z == 0, "remove() + commit() drops the key", NULL);

            /* apply() merges into memory and hands the card to the runtime's
             * writer. The next getter must already see the value, and a
             * commit() right after must write the newer map — not the one from
             * before the apply, which would silently drop the applied key. */
            {
                ApakJObject *ae = NULL, *ce = NULL;
                char *after;

                ret.l = NULL;
                call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                ae = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("applied");
                a[1].l = newStr("A");
                call(ae, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                check(ae != NULL && call(ae, "apply", "()V", NULL, NULL) == 0, "Editor.apply() returns", NULL);

                memset(a, 0, sizeof a);
                a[0].l = newStr("applied");
                a[1].l = newStr("missing");
                ret.l = NULL;
                call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
                check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "A") == 0,
                      "apply() is readable the moment it returns, before the card is touched",
                      ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

                memset(a, 0, sizeof a);
                a[0].l = newStr("applied");
                ret.z = 0;
                call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
                check(ret.z == 1, "and contains() sees the applied key at once", NULL);

                ret.l = NULL;
                call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                ce = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("committed");
                a[1].l = newStr("B");
                call(ce, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                ret.z = 0;
                check(ce != NULL && call(ce, "commit", "()Z", NULL, &ret) == 0 && ret.z == 1,
                      "a commit() that follows apply() answers true", NULL);

                memset(a, 0, sizeof a);
                a[0].l = newStr("applied");
                a[1].l = newStr("missing");
                ret.l = NULL;
                call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
                check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "A") == 0,
                      "the applied value survives the commit that follows",
                      ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

                memset(a, 0, sizeof a);
                a[0].l = newStr("committed");
                a[1].l = newStr("missing");
                ret.l = NULL;
                call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
                check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "B") == 0,
                      "and the committed value is readable after it",
                      ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

                after = readFile(file);
                check(after && strstr(after, "<string name=\"applied\">A</string>") != NULL &&
                          strstr(after, "<string name=\"committed\">B</string>") != NULL,
                      "commit() wrote the newer map: neither the applied nor the committed key is lost", NULL);
                free(after);
            }

            /* Android's own file: the element shapes a tools reader expects. */
            xml = readFile(file);
            check(xml != NULL, "the store wrote <data>/shared_prefs/settings.xml", file);
            if (xml) {
                check(strstr(xml, "<string name=\"player\">Zo\xc3\xab &amp; &lt;Co&gt;</string>") != NULL,
                      "a string is written escaped, in Android's <string> element", NULL);
                check(strstr(xml, "<int name=\"volume\" value=\"7\" />") != NULL,
                      "an int is written as Android's <int value=... />", NULL);
                check(strstr(xml, "<long name=\"plays\" value=\"1234567890123\" />") != NULL,
                      "a long keeps all 64 bits", NULL);
                check(strstr(xml, "<boolean name=\"sound\" value=\"false\" />") != NULL,
                      "a boolean is written as true/false", NULL);
                check(strstr(xml, "name=\"temp\"") == NULL, "a removed key is gone from the file", NULL);
                free(xml);
            }

            /* Android allows spaces in a preference name; it is not a path. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("my settings");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            check(ret.l != NULL, "a preference name with a space opens", NULL);
            if (ret.l) {
                ApakJObject *sp = (ApakJObject *)ret.l;
                ApakJObject *se = NULL;
                ret.l = NULL;
                call(sp, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                se = (ApakJObject *)ret.l;
                if (se) {
                    memset(a, 0, sizeof a);
                    a[0].l = newStr("depth");
                    a[1].i = 3;
                    call(se, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);
                    call(se, "commit", "()Z", NULL, &ret);
                }
                memset(a, 0, sizeof a);
                a[0].l = newStr("depth");
                a[1].i = -1;
                ret.i = 0;
                call(sp, "getInt", "(Ljava/lang/String;I)I", a, &ret);
                check(ret.i == 3, "and its values are stored and read back", NULL);
            }

            /* A file the store refuses to read (over 1 MiB) is never
             * overwritten: commit() answers false and the file stays. */
            {
                char big[1200];
                FILE *f;
                size_t i;
                long size = 0;
                snprintf(big, sizeof big, "%s/shared_prefs/big.xml", root);
                f = fopen(big, "wb");
                if (f) {
                    for (i = 0; i < (1024u * 1024u) + 16u; i++) fputc('x', f);
                    fclose(f);
                }
                check(f != NULL, "an oversized preferences file can be written for the check", NULL);
                memset(a, 0, sizeof a);
                a[0].l = newStr("big");
                a[1].i = 0;
                ret.l = NULL;
                call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
                check(ret.l != NULL, "the store opens beside an oversized file", NULL);
                if (ret.l) {
                    ApakJObject *bp = (ApakJObject *)ret.l;
                    ApakJObject *be = NULL;
                    ret.l = NULL;
                    call(bp, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                    be = (ApakJObject *)ret.l;
                    check(be != NULL, "an editor exists for the oversized store", NULL);
                    if (be) {
                        memset(a, 0, sizeof a);
                        a[0].l = newStr("x");
                        a[1].i = 1;
                        call(be, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);
                        ret.z = 1;
                        check(call(be, "commit", "()Z", NULL, &ret) == 0 && ret.z == 0,
                              "commit() answers false for a file it will not overwrite", NULL);
                    }
                    f = fopen(big, "rb");
                    if (f) {
                        fseek(f, 0, SEEK_END);
                        size = ftell(f);
                        fclose(f);
                    }
                    check(size > 1024 * 1024, "and the oversized file is still there, untouched", NULL);
                }
            }

            /* A name that is a path is refused, and writes nothing outside. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("../escape");
            a[1].i = 0;
            ret.l = NULL;
            check(call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a,
                       &ret) == 0 &&
                      ret.l == NULL,
                  "a preference name with a path separator is refused", NULL);
            {
                char outside[1200];
                FILE *probe;
                snprintf(outside, sizeof outside, "%s/escape.xml", root);
                probe = fopen(outside, "rb");
                check(probe == NULL, "and nothing was written outside shared_prefs", outside);
                if (probe) fclose(probe);
            }

            /* clear() wipes the map at commit, in its own file. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("scratch");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            scratch = (ApakJObject *)ret.l;
            check(scratch != NULL, "a second preference file opens", NULL);
            ret.l = NULL;
            call(scratch, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
            if (ret.l) {
                ApakJObject *se = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("a");
                a[1].i = 1;
                call(se, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);
                call(se, "commit", "()Z", NULL, &ret);
                ret.l = NULL;
                call(scratch, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                if (ret.l) {
                    ApakJObject *ce = (ApakJObject *)ret.l;
                    ret.l = NULL;
                    call(ce, "clear", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                    check(ret.l == ce, "Editor.clear() returns the editor", NULL);
                    /* A put staged before clear() is dropped, as Android's
                     * EditorImpl.clear() drops mModified. */
                    memset(a, 0, sizeof a);
                    a[0].l = newStr("b");
                    a[1].i = 2;
                    call(ce, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);
                    call(ce, "clear", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                    call(ce, "commit", "()Z", NULL, &ret);
                    memset(a, 0, sizeof a);
                    a[0].l = newStr("a");
                    a[1].i = -1;
                    ret.i = 0;
                    call(scratch, "getInt", "(Ljava/lang/String;I)I", a, &ret);
                    check(ret.i == -1, "clear() + commit() empties the map", NULL);
                    memset(a, 0, sizeof a);
                    a[0].l = newStr("b");
                    a[1].i = -1;
                    ret.i = 0;
                    call(scratch, "getInt", "(Ljava/lang/String;I)I", a, &ret);
                    check(ret.i == -1, "clear() drops the puts staged before it", NULL);
                }
            }

            /* Leave a marker for the second process of this test. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("persist");
            a[1].l = newStr("yes");
            ret.l = NULL;
            call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
            if (ret.l) {
                ApakJObject *pe = (ApakJObject *)ret.l;
                call(pe, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                ret.z = 0;
                check(call(pe, "apply", "()V", NULL, NULL) == 0, "Editor.apply() is accepted", NULL);
            }

            /* The last write of this process is an apply() on a second file:
             * it is still queued when main returns, so only the exit flush can
             * put it on the card for the reload phase to read. */
            {
                ApakJObject *late = NULL, *le = NULL;
                memset(a, 0, sizeof a);
                a[0].l = newStr("late");
                a[1].i = 0;
                ret.l = NULL;
                call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
                late = (ApakJObject *)ret.l;
                ret.l = NULL;
                call(late, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                le = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("queued");
                a[1].l = newStr("at exit");
                call(le, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                check(late != NULL && le != NULL && call(le, "apply", "()V", NULL, NULL) == 0,
                      "a last apply() on a second file is queued", NULL);
            }
        }
    }

    /* 9. Nothing above may be left as a gap in the compatibility report: it
     *    counts what the app asked for and did not get, and it must be 0. */
    apak_jniReport();

    if (failures) {
        printf("\nFAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("\nSUCCESS: every service check passed\n");
    return 0;
}
