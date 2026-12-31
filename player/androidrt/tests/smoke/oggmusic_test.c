/* oggmusic_test.c — a shipped title's music, decoded from its own APK.
 *
 * Penguin Dash ships ten Ogg Vorbis tracks in assets/music (the effects
 * beside them are WAV). It plays them through android.media.MediaPlayer —
 * SFML's sf::Music on Android hands its file to MediaPlayer — so the whole
 * chain under test is:
 *
 *   the track's bytes, read out of the APK          (apkzip + inflate.c)
 *   → the mixer's decode entry point                (apak_wavmixLoadMemory)
 *   → a sample in the mixer's 48 kHz stereo format  (apak_wavmixMix)
 *   → the same ALSA sink SoundPool's effects use    (apak_wavmixSink)
 *
 * and, above it, the Java calls the app makes: setDataSource(path) →
 * prepare() → start() → isPlaying()/getCurrentPosition()/getDuration() →
 * seekTo() → pause() → release().
 *
 * Nothing here is synthetic. The expected duration comes from the Ogg file's
 * own granule position (the sample count Vorbis records on its last page) and
 * the stream's rate/channels come from its identification header, both parsed
 * here without the decoder under test, so a decoder that dropped or stretched
 * audio could not also produce the number it is checked against.
 *
 * Usage: oggmusic [apk]
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "apkzip.h"
#include "jni.h"
#include "oggvorbis.h"
#include "wavmix.h"

/* The runner supplies these; nothing here needs them. */
void runner_requestExit(void) {}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

enum {
    S_FindClass = 6,
    S_NewObject = 28,
    S_GetMethodID = 33,
};
typedef void *(*FnFindClass)(void *env, const char *name);
typedef void *(*FnGetMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnNewObject)(void *env, void *clazz, void *mid, ...);

static void *g_env;
#define FN(slot, type) ((type)(*(void *const *const *)g_env)[slot])

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}

static uint32_t rd32(const unsigned char *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint64_t rd64(const unsigned char *p) {
    return (uint64_t)rd32(p) | (uint64_t)rd32(p + 4) << 32;
}

/* The Ogg stream's own facts: identification header (channels, rate) and the
 * last page's granule position (the total sample count). */
typedef struct {
    int channels, rate;
    uint64_t samples;
} OggFacts;

static int oggFacts(const unsigned char *d, size_t len, OggFacts *out) {
    const unsigned char *id = NULL;
    size_t i;
    long last = -1;
    for (i = 0; i + 4 <= len; i++)
        if (d[i] == 'O' && d[i + 1] == 'g' && d[i + 2] == 'g' && d[i + 3] == 'S') last = (long)i;
    if (last < 0 || (size_t)last + 14 > len) return 0;
    out->samples = rd64(d + last + 6); /* granule position of the final page */
    for (i = 0; i + 7 <= len; i++)
        if (d[i] == 1 && memcmp(d + i + 1, "vorbis", 6) == 0) {
            id = d + i;
            break;
        }
    if (!id || (size_t)(id - d) + 16 > len) return 0;
    out->channels = id[11];
    out->rate = (int)rd32(id + 12);
    return out->channels >= 1 && out->rate > 0 && out->samples > 0;
}

/* Non-silent PCM, measured on what the mixer actually produces: play the
 * sample, mix `seconds` seconds of it in one-second windows, and report both
 * the RMS of the whole span and the loudest window. A track is allowed to
 * open with silence (calmrace-ks.ogg fades in for a second), so the span — not
 * the first window — is what has to be audible. */
static double mixAudible(int sample, int seconds, double *maxSecond) {
    int16_t *buf;
    double sum = 0.0, best = 0.0;
    long i, total = 0;
    int stream, s;
    if (maxSecond) *maxSecond = 0.0;
    if (sample <= 0 || seconds <= 0) return 0.0;
    buf = (int16_t *)malloc(sizeof(int16_t) * APAK_WAVMIX_CHANNELS * (size_t)APAK_WAVMIX_RATE);
    if (!buf) return 0.0;
    stream = apak_wavmixPlay(sample, 1.0f, 1.0f, 0, 1.0f);
    if (!stream) {
        free(buf);
        return 0.0;
    }
    for (s = 0; s < seconds; s++) {
        double window = 0.0;
        apak_wavmixMix(buf, APAK_WAVMIX_RATE); /* the return is a voice count: every frame is mixed */
        for (i = 0; i < (long)APAK_WAVMIX_CHANNELS * APAK_WAVMIX_RATE; i++) window += (double)buf[i] * (double)buf[i];
        window = sqrt(window / (double)(APAK_WAVMIX_CHANNELS * APAK_WAVMIX_RATE));
        if (window > best) best = window;
        sum += window * window * (double)(APAK_WAVMIX_CHANNELS * APAK_WAVMIX_RATE);
        total += APAK_WAVMIX_CHANNELS * APAK_WAVMIX_RATE;
    }
    apak_wavmixStop(stream);
    free(buf);
    if (maxSecond) *maxSecond = best;
    return total > 0 ? sqrt(sum / (double)total) : 0.0;
}

static int call(void *obj, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, (ApakJObject *)obj, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}
static int callInt(void *obj, const char *name, const char *sig) {
    ApakJValue r;
    if (call(obj, name, sig, NULL, &r) != 0) return -1;
    return r.i;
}
static int callBool(void *obj, const char *name, const char *sig) {
    ApakJValue r;
    if (call(obj, name, sig, NULL, &r) != 0) return -1;
    return r.z;
}

/* One track: bytes out of the APK → decoder → mixer sample → sink. */
static void testTrack(ApakZip *z, const char *entry, int expectRate, long *outFrames) {
    const ApakZipEntry *e = apak_zipFind(z, entry);
    OggFacts facts;
    unsigned char *bytes;
    size_t len = 0;
    char err[256] = "";
    char what[256];
    long expected, frames;
    int sample, rate = 0, channels = 0;
    double rms, loudest = 0.0;

    snprintf(what, sizeof what, "the track is in the APK (%s)", entry);
    check(e != NULL, what, NULL);
    if (!e) return;
    bytes = (unsigned char *)apak_zipReadAll(z, e, 32u << 20, &len, err, sizeof err);
    snprintf(what, sizeof what, "%s comes out of the APK whole", entry);
    check(bytes != NULL, what, err);
    if (!bytes) return;

    memset(&facts, 0, sizeof facts);
    snprintf(what, sizeof what, "%s is Ogg Vorbis the file itself describes", entry);
    check(oggFacts(bytes, len, &facts), what, NULL);
    if (!facts.samples) {
        free(bytes);
        return;
    }
    printf("  %s: %zu bytes, %d ch, %d Hz, %llu samples\n", entry, len, facts.channels, facts.rate,
           (unsigned long long)facts.samples);

    sample = apak_wavmixLoadMemory(bytes, len);
    snprintf(what, sizeof what, "%s decodes through the mixer's PCM entry point", entry);
    check(sample > 0, what, NULL);
    free(bytes);
    if (sample <= 0) return;

    apak_oggSource(&rate, &channels);
    snprintf(what, sizeof what, "%s keeps the stream's own channels and rate", entry);
    check(rate == expectRate && channels == facts.channels, what, NULL);

    frames = (long)apak_wavmixSampleFrames(sample);
    expected = (long)((double)facts.samples * (double)APAK_WAVMIX_RATE / (double)facts.rate);
    printf("  decoded %ld frames at %d Hz stereo, expected ~%ld\n", frames, APAK_WAVMIX_RATE, expected);
    snprintf(what, sizeof what, "%s's decoded length matches its duration", entry);
    check(frames > 0 && labs(frames - expected) <= (expected / 100) + 64, what, NULL);

    rms = mixAudible(sample, 8, &loudest); /* eight seconds of the mix */
    printf("  mix RMS over 8 s: %.0f (loudest second %.0f)\n", rms, loudest);
    snprintf(what, sizeof what, "%s's decoded PCM is audible (nonzero RMS)", entry);
    check(rms > 500.0, what, NULL);

    snprintf(what, sizeof what, "%s reaches the audio sink layer", entry);
    check(apak_wavmixSink() != NULL && *apak_wavmixSink(), what, apak_wavmixSink());

    if (outFrames) *outFrames = frames;
    apak_wavmixUnload(sample);
}

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    const char *apk = argc > 1 ? argv[1] : "";
    const char *root = getenv("OGGMUSIC_ROOT");
    ApakZip *z;
    char err[256] = "";
    long raceFrames = 0, calmFrames = 0;

    setvbuf(stdout, NULL, _IONBF, 0);
    /* The writer thread would consume the voices this test measures. */
    putenv((char *)"WAVMIX_NO_THREAD=1");
    if (!root || !*root) root = "oggmusic-data";
    if (!apk || !*apk) {
        printf("SKIP: no APK to read music out of\n");
        return 0;
    }
    {
        static char apkEnv[1024];
        snprintf(apkEnv, sizeof apkEnv, "ANDROIDPAK_APK=%s", apk);
        putenv(apkEnv);
    }
    z = apak_zipOpen(apk, err, sizeof err);
    check(z != NULL, "the APK opens as an archive", err);
    if (!z) return 1;

    /* The two shapes Penguin ships: 44.1 kHz (needs the resampler) and
     * 48 kHz (already the mixer's rate). */
    testTrack(z, "assets/music/race1-jt.ogg", 44100, &raceFrames);
    testTrack(z, "assets/music/calmrace-ks.ogg", 48000, &calmFrames);
    apak_zipClose(z);

    /* The app's own path: MediaPlayer over the same decoder and sink. */
    {
        static char rootBuf[512], filesBuf[512], externalBuf[512], obbBuf[512], cacheBuf[512];
        void *cls, *mid, *player;
        ApakJValue args[2], ret;
        int duration, position, playing;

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
        cfg.packageName = "com.anathemasit.penguindash";
        cfg.activityClass = "android.app.NativeActivity";
        cfg.versionName = "0.5.0";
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
        if (!g_env) {
            printf("\nFAILED: %d check(s)\n", failures);
            return 1;
        }

        cls = FN(S_FindClass, FnFindClass)(g_env, "android/media/MediaPlayer");
        check(cls != NULL, "FindClass(android/media/MediaPlayer)", NULL);
        mid = cls ? FN(S_GetMethodID, FnGetMethodID)(g_env, cls, "<init>", "()V") : NULL;
        player = mid ? FN(S_NewObject, FnNewObject)(g_env, cls, mid) : NULL;
        check(player != NULL, "a MediaPlayer the app can hold", NULL);

        memset(args, 0, sizeof args);
        args[0].l = apak_jniNewString("assets/music/race1-jt.ogg");
        check(player &&
                  call(player, "setDataSource", "(Ljava/lang/String;)V", args, NULL) == 0,
              "setDataSource() takes the track's path inside the APK", NULL);
        check(player && call(player, "prepare", "()V", NULL, NULL) == 0,
              "prepare() decodes it (the file is read from the archive)", NULL);

        duration = player ? callInt(player, "getDuration", "()I") : -1;
        printf("  MediaPlayer reports %d ms for a track decoded as %.2f s\n", duration,
               (double)raceFrames / (double)APAK_WAVMIX_RATE);
        check(duration > 0 && labs((long)duration - (long)((double)raceFrames * 1000.0 / APAK_WAVMIX_RATE)) <= 300,
              "getDuration() is the decoded track's real length", NULL);

        check(player && call(player, "start", "()V", NULL, NULL) == 0, "start() plays it", NULL);
        playing = player ? callBool(player, "isPlaying", "()Z") : 0;
        check(playing == 1, "isPlaying() is true while it sounds", NULL);

        /* One second of the player's audio through the sink, then check the
         * position moved with it. */
        {
            int16_t *buf = (int16_t *)malloc(sizeof(int16_t) * APAK_WAVMIX_CHANNELS * (size_t)APAK_WAVMIX_RATE);
            double sum = 0.0;
            long i;
            if (buf) {
                apak_wavmixMix(buf, APAK_WAVMIX_RATE);
                for (i = 0; i < (long)APAK_WAVMIX_CHANNELS * APAK_WAVMIX_RATE; i++)
                    sum += (double)buf[i] * (double)buf[i];
                free(buf);
            }
            printf("  mixed RMS from MediaPlayer: %.0f\n", sqrt(sum / (double)(APAK_WAVMIX_CHANNELS * APAK_WAVMIX_RATE)));
            check(sum > 0.0 && sqrt(sum / (double)(APAK_WAVMIX_CHANNELS * APAK_WAVMIX_RATE)) > 500.0,
                  "the player's music reaches the sink as audible PCM", NULL);
        }
        position = player ? callInt(player, "getCurrentPosition", "()I") : -1;
        printf("  position after one second of mixing: %d ms\n", position);
        check(position >= 900 && position <= 1300, "getCurrentPosition() follows the audio clock", NULL);

        memset(args, 0, sizeof args);
        args[0].i = 20000;
        call(player, "seekTo", "(I)V", args, NULL);
        position = player ? callInt(player, "getCurrentPosition", "()I") : -1;
        check(position >= 19900 && position <= 20200, "seekTo(20000) lands where it was asked", NULL);

        memset(args, 0, sizeof args);
        args[0].f = 0.5f;
        args[1].f = 0.5f;
        check(player && call(player, "setVolume", "(FF)V", args, NULL) == 0, "setVolume(0.5, 0.5) is taken", NULL);

        memset(args, 0, sizeof args);
        args[0].i = 1;
        call(player, "setLooping", "(Z)V", args, NULL);
        check(player && call(player, "pause", "()V", NULL, NULL) == 0 &&
                  callBool(player, "isPlaying", "()Z") == 0,
              "pause() stops the sound", NULL);
        check(player && call(player, "release", "()V", NULL, NULL) == 0, "release() gives the track back", NULL);

        /* The form an engine actually builds for itself: an absolute path
         * under the app's own data folder, pointing into the APK's assets
         * (sf::Music opens "<dataDir>/assets/music/x.ogg"). It is not an APK
         * entry name, so finding it means the runtime recovered the asset the
         * path points at. */
        {
            char absPath[1024];
            snprintf(absPath, sizeof absPath, "%s/assets/music/lostrace-ks.ogg", cfg.dataRoot);
            memset(args, 0, sizeof args);
            args[0].l = apak_jniNewString(absPath);
            call(player, "setDataSource", "(Ljava/lang/String;)V", args, NULL);
            call(player, "prepare", "()V", NULL, NULL);
            duration = callInt(player, "getDuration", "()I");
            printf("  absolute data-folder path resolved to %d ms (lostrace-ks.ogg is 6.32 s)\n", duration);
            check(duration > 6000 && duration < 6700,
                  "an absolute path under the app's data folder finds the APK's track", NULL);
        }
        (void)ret;
    }

    apak_jniReport();

    if (failures) {
        printf("\nFAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("\nSUCCESS: a shipped title's Ogg Vorbis music decodes to audible PCM and reaches the sink\n");
    return 0;
}
