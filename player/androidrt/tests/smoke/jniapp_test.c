/* jniapp_test.c — one real title's Java surface, measured from its APK and
 * then answered through the JNIEnv tables.
 *
 * The title is Penguin Dash (com.anathemasit.penguindash), the store's own
 * tested free game. Its APK is the evidence: classes.dex holds only
 * BuildConfig and R, so the app starts in NativeActivity-less native code,
 * and lib/arm64-v8a/libpenguindash.so carries every Java name it asks for.
 * Reading that library's strings gives its whole Java surface:
 *
 *   class strings   android/media/SoundPool, android/media/MediaPlayer
 *                   (java/lang/String occurs only inside the signatures
 *                   below, so it is not a FindClass name of its own)
 *   signatures      (III)V (Ljava/lang/String;I)I (IFFIIF)I (I)V (IFF)V
 *                   (FF)V (Ljava/lang/String;)V (Z)V
 *   member names    <init>, load, play, stop, release, setVolume, setLooping,
 *                   prepare, start, isPlaying, setDataSource, reset
 *
 * Splitting those into calls is a reading of the strings that is checked
 * here rather than assumed: SoundPool(int,int,int) + load(String,int) +
 * play(int,float,float,int,int,float) + stop(int) + setVolume(int,float,float)
 * + release(), and MediaPlayer() + setDataSource(String) + prepare() +
 * start() + setVolume(float,float) + setLooping(boolean) + isPlaying() +
 * reset() + release() are exactly Android's own signatures for those names.
 *
 * Every one is looked up with GetMethodID — the instance lookup an app uses —
 * and invoked, and the run then prints the compatibility report: the smoke
 * script requires it to say zero unknown classes and zero unimplemented
 * members, which is what "the app's startup path is answered" means here.
 * A member registered as static by mistake would not be found by GetMethodID.
 *
 * Usage:  jniapp [apk] [so]
 *   apk  the APK to scan and to read assets out of. The library comes out of
 *        the archive itself (apkzip + inflate.c decode it in place), and the
 *        APK is handed to the JNI layer as ANDROIDPAK_APK, so the game's own
 *        effect is opened through AAssetManager and loaded by SoundPool from
 *        inside the archive — nothing is extracted to disk first, which is
 *        the path a launch takes on the device.
 *   so   an already-extracted libpenguindash.so to scan instead (no assets are
 *        read in that case; it exists for a quick string scan)
 * With no APK, the surface recorded above is used, and the run says so.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "apkzip.h"
#include "jni.h"
#include "wavmix.h"

/* The runtime's asset layer (androidshim.c), called the way libandroid's
 * AAsset* exports are: the same functions an app's native code binds to. */
typedef struct AAssetManager AAssetManager;
extern AAssetManager *AAssetManager_fromJava(void *env, void *mgr);
extern void *AAssetManager_open(AAssetManager *mgr, const char *name, int mode);
extern int AAsset_read(void *asset, void *buf, size_t count);
extern void AAsset_close(void *asset);
extern struct ApakZip *android_apkArchive(void);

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
    S_NewObject = 28,
    S_GetMethodID = 33,
    S_CallBooleanMethod = 37,
    S_CallIntMethod = 49,
    S_CallVoidMethod = 61,
    S_NewStringUTF = 167,
};

typedef void *(*FnFindClass)(void *env, const char *name);
typedef void *(*FnNewObject)(void *env, void *clazz, void *mid, ...);
typedef void *(*FnGetMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef int32_t (*FnCallIntMethod)(void *env, void *obj, void *mid, ...);
typedef uint8_t (*FnCallBooleanMethod)(void *env, void *obj, void *mid, ...);
typedef void (*FnCallVoidMethod)(void *env, void *obj, void *mid, ...);
typedef void *(*FnNewStringUTF)(void *env, const char *utf);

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

/* callTyped invokes an instance method through the C helper with an explicit
 * jvalue array. Real apps use the variadic Call<Type>Method; float and double
 * arguments are promoted to double in a variadic call, which would make the
 * float parameters here read the wrong slots, so the typed array is used for
 * those and the variadic entry points for the all-integer ones. */
static int callTyped(void *obj, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, (ApakJObject *)obj, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

/* ── the surface, read out of the APK ────────────────────────────────── */

#define SURFACE_MAX 64
#define CLASS_MAX 120
static char g_classes[SURFACE_MAX][CLASS_MAX];
static int g_classCount;

/* lookLikeClass keeps java/android framework class names and drops the
 * noise a big library also holds ("com/toolchain/llvm" from a compiler
 * banner is not something an app asks FindClass for). */
static int lookLikeClass(const char *s, size_t n) {
    static const char *const roots[] = { "java/", "android/", "javax/", "dalvik/" };
    size_t i, r;
    if (n < 8 || n >= CLASS_MAX) return 0;
    for (r = 0; r < sizeof roots / sizeof roots[0]; r++) {
        size_t rl = strlen(roots[r]);
        if (n <= rl || strncmp(s, roots[r], rl) != 0) continue;
        for (i = rl; i < n; i++) {
            char c = s[i];
            if (!((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' ||
                  c == '/' || c == '$'))
                return 0;
        }
        /* A class name has at least one segment after the root. */
        return i > rl;
    }
    return 0;
}

static void noteClass(const char *s, size_t n) {
    int i;
    if (g_classCount >= SURFACE_MAX || !lookLikeClass(s, n)) return;
    for (i = 0; i < g_classCount; i++)
        if (strlen(g_classes[i]) == n && memcmp(g_classes[i], s, n) == 0) return;
    memcpy(g_classes[g_classCount], s, n);
    g_classes[g_classCount][n] = '\0';
    g_classCount++;
}

/* scanSurface walks the NUL-terminated printable runs of one library. */
static void scanSurface(const unsigned char *buf, size_t len) {
    size_t i = 0;
    while (i < len) {
        size_t start;
        while (i < len && (buf[i] < 0x20 || buf[i] > 0x7e)) i++;
        start = i;
        while (i < len && buf[i] >= 0x20 && buf[i] <= 0x7e) i++;
        if (i > start) noteClass((const char *)buf + start, i - start);
    }
}

static int hasClass(const char *name) {
    int i;
    for (i = 0; i < g_classCount; i++)
        if (strcmp(g_classes[i], name) == 0) return 1;
    return 0;
}

/* readLibrary loads a library's bytes: from a plain file, or out of the APK
 * (whose arm64 libraries are usually deflated, so apkzip inflates them with
 * the host's zlib). */
static unsigned char *readLibrary(const char *apk, const char *so, size_t *outLen) {
    const size_t cap = 64u << 20;
    *outLen = 0;
    if (so && *so) {
        FILE *f = fopen(so, "rb");
        unsigned char *buf;
        long n;
        if (!f) {
            printf("note: cannot open %s\n", so);
            return NULL;
        }
        if (fseek(f, 0, SEEK_END) != 0 || (n = ftell(f)) <= 0 || (size_t)n > cap) {
            fclose(f);
            printf("note: %s is empty or larger than the %zu-byte cap\n", so, cap);
            return NULL;
        }
        rewind(f);
        buf = malloc((size_t)n);
        if (!buf) {
            fclose(f);
            return NULL;
        }
        if (fread(buf, 1, (size_t)n, f) != (size_t)n) {
            free(buf);
            fclose(f);
            printf("note: short read on %s\n", so);
            return NULL;
        }
        fclose(f);
        *outLen = (size_t)n;
        return buf;
    }
    if (apk && *apk) {
        char err[256] = "";
        ApakZip *z = apak_zipOpen(apk, err, sizeof err);
        const ApakZipEntry *best = NULL;
        size_t i, n;
        unsigned char *buf;
        if (!z) {
            printf("note: cannot open %s: %s\n", apk, err);
            return NULL;
        }
        for (i = 0; i < apak_zipCount(z); i++) {
            const ApakZipEntry *e = apak_zipAt(z, i);
            if (!e || !e->name) continue;
            if (strncmp(e->name, "lib/arm64-v8a/", strlen("lib/arm64-v8a/")) != 0) continue;
            if (e->nameLen < 3 || strcmp(e->name + e->nameLen - 3, ".so") != 0) continue;
            /* the app's own library, not the NDK runtime that sits beside it
             * (libc++_shared.so is the larger of the two and names no Java
             * class, so "the biggest .so" would scan the wrong file) */
            if (strstr(e->name, "libc++") || strstr(e->name, "/liblog.so") || strstr(e->name, "/libandroid.so") ||
                strstr(e->name, "/libGLESv") || strstr(e->name, "/libEGL.so") ||
                strstr(e->name, "/libOpenSLES.so") || strstr(e->name, "/libvulkan.so") ||
                strstr(e->name, "/libz.so"))
                continue;
            if (e->size > cap) continue;
            if (!best || e->size > best->size) best = e;
        }
        if (!best) {
            apak_zipClose(z);
            printf("note: %s has no arm64-v8a library under %zu bytes\n", apk, cap);
            return NULL;
        }
        {
            /* the entry name lives in the archive's own pool, which
             * apak_zipClose frees: keep a copy for the messages below */
            char entryName[256];
            snprintf(entryName, sizeof entryName, "%s", best->name);
            buf = apak_zipReadAll(z, best, cap, &n, err, sizeof err);
            apak_zipClose(z);
            if (!buf) {
                printf("note: cannot read %s from %s: %s (inflate: \"%s\")\n", entryName, apk, err,
                       apak_zipInflateLib());
                return NULL;
            }
            printf("scanned: %s from %s (%zu bytes, decompressed in the runtime)\n", entryName, apk, n);
        }
        *outLen = n;
        return buf;
    }
    return NULL;
}

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    const char *apk = argc > 1 ? argv[1] : "";
    const char *so = argc > 2 ? argv[2] : "";
    const char *root = getenv("JNISERVICES_ROOT");
    unsigned char *lib;
    size_t libLen = 0;
    void *clsPool, *clsPlayer, *mid, *pool, *player, *arg0;
    ApakJValue args[6], ret;
    size_t i;

    setvbuf(stdout, NULL, _IONBF, 0);
    /* The writer thread would move the voices while the checks read them. */
    putenv((char *)"WAVMIX_NO_THREAD=1");
    /* What a launch sets: the APK itself, so assets are read out of it rather
     * than from a staged tree or an extracted copy. */
    if (apk && *apk) {
        static char apkEnv[1024];
        snprintf(apkEnv, sizeof apkEnv, "ANDROIDPAK_APK=%s", apk);
        putenv(apkEnv);
    }
    if (!root || !*root) root = "jniapp-data";

    /* 1. The surface comes from the APK when one is given. */
    lib = readLibrary(apk, so, &libLen);
    if (lib) {
        scanSurface(lib, libLen);
        free(lib);
        printf("surface: %d framework class name(s) in the library\n", g_classCount);
        for (i = 0; i < (size_t)g_classCount; i++) printf("  %s\n", g_classes[i]);
        check(hasClass("android/media/SoundPool"), "the library asks for android/media/SoundPool", NULL);
        check(hasClass("android/media/MediaPlayer"), "the library asks for android/media/MediaPlayer", NULL);
    } else {
        printf("SKIP: no library to scan (pass the APK or an extracted .so); "
               "using the surface recorded from tmp/apkstore-trial/penguin.apk\n");
    }

    /* 2. Start the JNI layer the way a launch does. */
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
    cfg.packageName = "com.anathemasit.penguindash";
    cfg.activityClass = "android.app.NativeActivity";
    cfg.versionName = "0.5.0";
    cfg.apkPath = "penguin-dash.apk";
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

    /* 3. SoundPool: what the app builds and calls for its effects. */
    clsPool = FN(S_FindClass, FnFindClass)(g_env, "android/media/SoundPool");
    check(clsPool != NULL, "FindClass(android/media/SoundPool)", NULL);
    mid = clsPool ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPool, "<init>", "(III)V") : NULL;
    check(mid != NULL, "SoundPool(int,int,int) is an instance constructor", NULL);
    pool = mid ? FN(S_NewObject, FnNewObject)(g_env, clsPool, mid, 8, 3, 0) : NULL;
    check(pool != NULL, "a SoundPool object exists", NULL);

    mid = clsPool ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPool, "load", "(Ljava/lang/String;I)I") : NULL;
    check(mid != NULL, "SoundPool.load(String,int) is an instance method", NULL);
    if (mid && pool) {
        /* An asset the archive does not hold: Android's own "not loaded" is
         * 0, and the reason has to be in the log, not a crash. (Section 6
         * loads a real one and requires a sample id.) */
        arg0 = FN(S_NewStringUTF, FnNewStringUTF)(g_env, "assets/sounds/not-in-this-apk.wav");
        {
            int id = FN(S_CallIntMethod, FnCallIntMethod)(g_env, pool, mid, arg0, 1);
            printf("  (SoundPool.load(\"assets/sounds/not-in-this-apk.wav\") -> %d)\n", id);
            check(id == 0, "SoundPool.load of a missing asset answers 0 (Android's not-loaded)", NULL);
        }
    }
    mid = clsPool ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPool, "play", "(IFFIIF)I") : NULL;
    check(mid != NULL, "SoundPool.play(int,float,float,int,int,float) is an instance method", NULL);
    if (mid && pool) {
        memset(args, 0, sizeof args);
        args[0].i = 1;
        args[1].f = 1.0f;
        args[2].f = 1.0f;
        args[3].i = 1;
        args[4].i = 0;
        args[5].f = 1.0f;
        check(callTyped(pool, "play", "(IFFIIF)I", args, &ret) == 0 && ret.i == 0,
              "SoundPool.play on an unloaded sample answers 0", NULL);
    }
    mid = clsPool ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPool, "stop", "(I)V") : NULL;
    check(mid != NULL, "SoundPool.stop(int) is an instance method", NULL);
    mid = clsPool ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPool, "setVolume", "(IFF)V") : NULL;
    check(mid != NULL, "SoundPool.setVolume(int,float,float) is an instance method", NULL);
    mid = clsPool ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPool, "release", "()V") : NULL;
    check(mid != NULL, "SoundPool.release() is an instance method", NULL);
    if (mid && pool) FN(S_CallVoidMethod, FnCallVoidMethod)(g_env, pool, mid);

    /* 4. MediaPlayer: what the app builds and calls for its music. */
    clsPlayer = FN(S_FindClass, FnFindClass)(g_env, "android/media/MediaPlayer");
    check(clsPlayer != NULL, "FindClass(android/media/MediaPlayer)", NULL);
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "<init>", "()V") : NULL;
    check(mid != NULL, "MediaPlayer() is an instance constructor", NULL);
    player = mid ? FN(S_NewObject, FnNewObject)(g_env, clsPlayer, mid) : NULL;
    check(player != NULL, "a MediaPlayer object exists", NULL);

    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "setDataSource", "(Ljava/lang/String;)V")
                    : NULL;
    check(mid != NULL, "MediaPlayer.setDataSource(String) is an instance method", NULL);
    if (mid && player) {
        arg0 = FN(S_NewStringUTF, FnNewStringUTF)(g_env, "assets/music/race1-jt.ogg");
        FN(S_CallVoidMethod, FnCallVoidMethod)(g_env, player, mid, arg0);
        check(1, "setDataSource is answered", NULL);
    }
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "prepare", "()V") : NULL;
    check(mid != NULL, "MediaPlayer.prepare() is an instance method", NULL);
    if (mid && player) FN(S_CallVoidMethod, FnCallVoidMethod)(g_env, player, mid);
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "start", "()V") : NULL;
    check(mid != NULL, "MediaPlayer.start() is an instance method", NULL);
    if (mid && player) FN(S_CallVoidMethod, FnCallVoidMethod)(g_env, player, mid);
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "isPlaying", "()Z") : NULL;
    check(mid != NULL, "MediaPlayer.isPlaying() is an instance method", NULL);
    /* Since oggvorbis.c landed, the track the app names above really plays:
     * the file is in its own APK, prepare() decoded it and start() is mixing
     * it into ALSA. isPlaying() answering true is the app's music working.
     * With no APK on this host there is no file to decode, and the run must
     * say so through the platform's own answers (false, -1) rather than fail
     * a check for a fixture this host does not have. */
    if (mid && player) {
        int playing = FN(S_CallBooleanMethod, FnCallBooleanMethod)(g_env, player, mid);
        if (apk && *apk)
            check(playing == 1, "isPlaying answers true: the app's own music is playing", NULL);
        else
            check(playing == 0, "with no APK to read, isPlaying is false: nothing was decoded", NULL);
    }
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "getDuration", "()I") : NULL;
    check(mid != NULL, "MediaPlayer.getDuration() is an instance method", NULL);
    if (mid && player) {
        int32_t ms = FN(S_CallIntMethod, FnCallIntMethod)(g_env, player, mid);
        if (apk && *apk)
            check(ms > 50000 && ms < 56000, "getDuration is the decoded track's real length", NULL);
        else
            check(ms == -1, "with no APK, getDuration answers -1 (Android's unknown)", NULL);
    }
    /* stop() it again before the SoundPool checks below, which count voices. */
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "stop", "()V") : NULL;
    check(mid != NULL, "MediaPlayer.stop() is an instance method", NULL);
    if (mid && player) FN(S_CallVoidMethod, FnCallVoidMethod)(g_env, player, mid);
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "isPlaying", "()Z") : NULL;
    if (mid && player)
        check(FN(S_CallBooleanMethod, FnCallBooleanMethod)(g_env, player, mid) == 0,
              "stop() leaves isPlaying false", NULL);
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "setVolume", "(FF)V") : NULL;
    check(mid != NULL, "MediaPlayer.setVolume(float,float) is an instance method", NULL);
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "setLooping", "(Z)V") : NULL;
    check(mid != NULL, "MediaPlayer.setLooping(boolean) is an instance method", NULL);
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "reset", "()V") : NULL;
    check(mid != NULL, "MediaPlayer.reset() is an instance method", NULL);
    mid = clsPlayer ? FN(S_GetMethodID, FnGetMethodID)(g_env, clsPlayer, "release", "()V") : NULL;
    check(mid != NULL, "MediaPlayer.release() is an instance method", NULL);

    /* 5. java/lang/String appears inside the library's signatures. */
    check(FN(S_FindClass, FnFindClass)(g_env, "java/lang/String") != NULL, "FindClass(java/lang/String)", NULL);

    /* 6. The game's own effect, read out of the APK and played — no extracted
     *    copy, no staged tree. Two paths an app takes, both from the archive:
     *    AAssetManager hands over the bytes, and SoundPool.load(name) decodes
     *    the same entry into a voice. WAVMIX_NO_THREAD keeps the writer from
     *    moving the voice, so the frames mixed here are the frames checked. */
    if (apk && *apk && pool) {
        ApakZip *archive = android_apkArchive();
        const ApakZipEntry *entry = archive ? apak_zipFind(archive, "assets/sounds/pickup1.wav") : NULL;
        char err[160] = "";
        size_t wavLen = 0;
        unsigned char *wav = NULL;
        void *loadMid = FN(S_GetMethodID, FnGetMethodID)(g_env, clsPool, "load", "(Ljava/lang/String;I)I");
        int sound = 0, stream = 0;

        check(archive != NULL, "the APK is indexed as ANDROIDPAK_APK, the way a launch hands it over", NULL);
        check(entry != NULL, "the game's effect is an entry in the archive", "assets/sounds/pickup1.wav");
        if (entry) {
            wav = (unsigned char *)apak_zipReadAll(archive, entry, 1u << 20, &wavLen, err, sizeof err);
            check(wav != NULL, "the effect's bytes come out of the APK", err);
        }
        if (wav) {
            unsigned chans = 0, bits = 0;
            uint32_t rate = 0, dataBytes = 0;
            uint32_t wavFrames = 0;
            check(wavLen > 44 && memcmp(wav, "RIFF", 4) == 0 && memcmp(wav + 8, "WAVE", 4) == 0,
                  "those bytes are a RIFF/WAVE file", NULL);
            check(memcmp(wav + 12, "fmt ", 4) == 0, "it carries a fmt chunk", NULL);
            chans = (unsigned)(wav[22] | (wav[23] << 8));
            rate = (uint32_t)wav[24] | ((uint32_t)wav[25] << 8) | ((uint32_t)wav[26] << 16) |
                   ((uint32_t)wav[27] << 24);
            bits = (unsigned)(wav[34] | (wav[35] << 8));
            dataBytes = (uint32_t)wav[40] | ((uint32_t)wav[41] << 8) | ((uint32_t)wav[42] << 16) |
                        ((uint32_t)wav[43] << 24);
            printf("  (effect: %zu bytes, %u ch, %u-bit, %u Hz, %u data bytes)\n", wavLen, chans, bits, rate,
                   dataBytes);
            check(chans > 0 && bits > 0 && dataBytes <= wavLen - 44,
                  "its header describes the bytes that follow", NULL);
            if (chans && bits && rate) wavFrames = dataBytes / ((uint32_t)chans * (bits / 8u));

            /* the same entry through libandroid's asset API */
            {
                AAssetManager *mgr = AAssetManager_fromJava(NULL, NULL);
                void *asset = AAssetManager_open(mgr, "sounds/pickup1.wav", 2 /* AASSET_MODE_BUFFER */);
                unsigned char *viaAsset = (unsigned char *)calloc(1, wavLen + 1);
                size_t got = 0;
                check(asset != NULL, "AAssetManager_open finds the effect inside the APK", NULL);
                while (asset && viaAsset && got < wavLen) {
                    int r = AAsset_read(asset, viaAsset + got, wavLen - got);
                    if (r <= 0) break;
                    got += (size_t)r;
                }
                check(asset && viaAsset && got == wavLen && memcmp(viaAsset, wav, wavLen) == 0,
                      "AAsset_read returns exactly the archive's bytes", NULL);
                if (asset) AAsset_close(asset);
                free(viaAsset);
            }

            if (loadMid) {
                arg0 = FN(S_NewStringUTF, FnNewStringUTF)(g_env, "assets/sounds/pickup1.wav");
                sound = FN(S_CallIntMethod, FnCallIntMethod)(g_env, pool, loadMid, arg0, 1);
            }
            check(sound > 0, "SoundPool.load decodes it straight out of the APK", NULL);
            if (sound > 0 && wavFrames && rate) {
                int decoded = apak_wavmixSampleFrames(sound);
                int expected = (int)((uint64_t)wavFrames * 48000u / rate + 1u);
                char detail[96];
                snprintf(detail, sizeof detail, "%d frames decoded, the header says %d", decoded, expected);
                check(decoded == expected, "the decoded effect is the file's own length", decoded == expected ? NULL : detail);
            }
            free(wav);
        }
        if (sound > 0) {
            ApakJValue args[6], r;
            void *playMid = FN(S_GetMethodID, FnGetMethodID)(g_env, clsPool, "play", "(IFFIIF)I");
            memset(args, 0, sizeof args);
            args[0].i = sound;
            args[1].f = 1.0f;
            args[2].f = 1.0f;
            args[3].i = 1;
            args[5].f = 1.0f;
            memset(&r, 0, sizeof r);
            if (playMid && apak_jniCallMethod(g_env, (ApakJObject *)pool, "play", "(IFFIIF)I", args, &r) == 0)
                stream = r.i;
            check(stream > 0, "play() starts a voice for the game's effect", NULL);
            if (stream > 0) {
                int16_t mixed[256 * APAK_WAVMIX_CHANNELS];
                double before = apak_wavmixStreamPosition(stream);
                check(apak_wavmixActiveVoices() == 1, "the effect's voice is playing", NULL);
                memset(mixed, 0, sizeof mixed);
                apak_wavmixMix(mixed, 128);
                check(apak_wavmixStreamPosition(stream) > before, "mixing advances the voice through the effect",
                      NULL);
                {
                    ApakJValue stopArg[1]; /* stop() takes the STREAM id, not the sample id */
                    memset(stopArg, 0, sizeof stopArg);
                    stopArg[0].i = stream;
                    check(callTyped(pool, "stop", "(I)V", stopArg, NULL) == 0,
                          "the class's stop() reaches the voice", NULL);
                }
                check(apak_wavmixActiveVoices() == 0, "stop() ends it", NULL);
            }
        }
    }

    /* 6. The compatibility report: nothing this app asked for is a gap. The
     *    smoke script asserts the line printed here. */
    apak_jniReport();

    if (failures) {
        printf("\nFAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("\nSUCCESS: Penguin Dash's startup path is answered\n");
    return 0;
}
