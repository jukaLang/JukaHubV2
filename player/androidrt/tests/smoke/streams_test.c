/* streams_test.c — byte/char stream reads on the host.
 *
 * SmartTube reads its JavaScript solver scripts from the APK assets with
 * assets.open(name).bufferedReader().readText(). That path runs through
 * ByteArrayInputStream.read(byte[], int, int), InputStreamReader.read(char[],
 * int, int) and BufferedReader.read(char[]) — the checks below drive those
 * same calls through the runtime's JNI helpers and prove that text comes back
 * whole, non-ASCII characters included.
 *
 * Every check prints PASS or FAIL, and the exit status is 0 only when all of
 * them passed.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "jni.h"
#include "actbridge.h"
/* The runner supplies these; nothing here needs them. */
void runner_requestExit(ActivityRunner *runner, int code) { (void)runner; (void)code; }
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

static void *g_env;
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
    if (apak_jniCallMethod(g_env, self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

/* UTF-8 text used by the checks: "héllo\nwörld\n✓ok\n" and its code units. */
static const char kText[] = "h\xc3\xa9llo\nw\xc3\xb6rld\n\xe2\x9c\x93ok\n";
static const uint16_t kUnits[] = {
    'h', 0x00E9, 'l', 'l', 'o', '\n', 'w', 0x00F6, 'r', 'l', 'd', '\n', 0x2713, 'o', 'k', '\n'
};
#define KUNITS ((int)(sizeof kUnits / sizeof kUnits[0]))

static ApakJObject *newStream(const char *text, size_t len) {
    ApakJObject *s = apak_jniNewInstance("java/io/ByteArrayInputStream");
    ApakJValue a[1];
    if (!s) return NULL;
    memset(a, 0, sizeof a);
    a[0].l = apak_jniNewByteArray(text, len);
    if (call(s, "<init>", "([B)V", a, NULL) != 0) return NULL;
    return s;
}

static ApakJObject *newReader(ApakJObject *in) {
    ApakJObject *isr = apak_jniNewInstance("java/io/InputStreamReader");
    ApakJObject *br = apak_jniNewInstance("java/io/BufferedReader");
    ApakJValue a[1];
    if (!isr || !br) return NULL;
    memset(a, 0, sizeof a);
    a[0].l = in;
    if (call(isr, "<init>", "(Ljava/io/InputStream;)V", a, NULL) != 0) return NULL;
    memset(a, 0, sizeof a);
    a[0].l = isr;
    if (call(br, "<init>", "(Ljava/io/Reader;)V", a, NULL) != 0) return NULL;
    return br;
}

static int unitsEqual(const uint16_t *got, int n, const uint16_t *want, int wn) {
    return n == wn && memcmp(got, want, (size_t)n * sizeof *got) == 0;
}

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    ApakJValue a[3], r;
    int32_t len;
    char type;
    (void)argc;
    (void)argv;

    setvbuf(stdout, NULL, _IONBF, 0);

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
    cfg.dataRoot = "streams-data";
    cfg.filesDir = "streams-data/files";
    cfg.externalDir = "streams-data/external";
    cfg.obbDir = "streams-data/obb";
    cfg.cacheDir = "streams-data/cache";

    apak_jniInit(&cfg);
    g_env = apak_jniMainEnv();
    check(g_env != NULL, "the JNI environment starts", NULL);
    if (!g_env) return 1;

    /* 1. ByteArrayInputStream.read(byte[], int, int) has the int return type. */
    {
        ApakJObject *in = newStream(kText, sizeof kText - 1);
        ApakJObject *b = apak_jniNewArray('B', 64, NULL);
        const unsigned char *got;
        int ok = 0, n = -1;
        memset(a, 0, sizeof a);
        a[0].l = b; a[1].i = 0; a[2].i = 64;
        if (in && call(in, "read", "([BII)I", a, &r) == 0) {
            n = r.i;
            got = (const unsigned char *)apak_jniArrayData(b, &len, &type);
            ok = n == (int)(sizeof kText - 1) && got && got[1] == 0xC3 && got[0] == 'h';
        }
        check(ok, "ByteArrayInputStream.read(byte[], int, int) returns the bytes", NULL);
        check(n == (int)(sizeof kText - 1),
              "ByteArrayInputStream.read(byte[], int, int) returns the byte count", NULL);
    }

    /* 2. InputStreamReader.read(char[], int, int) decodes the whole buffer. */
    {
        ApakJObject *in = newStream(kText, sizeof kText - 1);
        ApakJObject *isr = apak_jniNewInstance("java/io/InputStreamReader");
        ApakJObject *c = apak_jniNewArray('C', 64, NULL);
        const uint16_t *units = (const uint16_t *)apak_jniArrayData(c, &len, &type);
        int ok = 0;
        memset(a, 0, sizeof a);
        a[0].l = in;
        if (isr && call(isr, "<init>", "(Ljava/io/InputStream;)V", a, NULL) == 0 &&
            in && c) {
            memset(a, 0, sizeof a);
            a[0].l = c; a[1].i = 0; a[2].i = 64;
            if (call(isr, "read", "([CII)I", a, &r) == 0) {
                ok = unitsEqual(units, r.i, kUnits, KUNITS);
            }
        }
        check(ok, "InputStreamReader.read(char[], int, int) decodes UTF-8 into UTF-16 units", NULL);
    }

    /* 3. BufferedReader.read(char[]) (the readText() loop) returns the text. */
    {
        ApakJObject *br = newReader(newStream(kText, sizeof kText - 1));
        ApakJObject *c = apak_jniNewArray('C', 64, NULL);
        const uint16_t *units = (const uint16_t *)apak_jniArrayData(c, &len, &type);
        int ok = 0;
        memset(a, 0, sizeof a);
        a[0].l = c;
        if (br && call(br, "read", "([C)I", a, &r) == 0) {
            int n = r.i;
            memset(a, 0, sizeof a);
            a[0].l = c;
            ok = n == KUNITS && unitsEqual(units, n, kUnits, KUNITS);
        }
        check(ok, "BufferedReader.read(char[]) returns the whole asset text", NULL);
    }

    /* 4. Small BufferedReader.read(char[], int, int) chunks keep code units
     *    above U+00FF (the 8-bit buffer used to cut them to their low byte). */
    {
        ApakJObject *br = newReader(newStream(kText, sizeof kText - 1));
        uint16_t got[64];
        int total = 0, ok = 1;
        for (int round = 0; br && round < 10 && total < KUNITS; round++) {
            ApakJObject *c = apak_jniNewArray('C', 5, NULL);
            const uint16_t *units = (const uint16_t *)apak_jniArrayData(c, &len, &type);
            memset(a, 0, sizeof a);
            a[0].l = c; a[1].i = 0; a[2].i = 5;
            if (call(br, "read", "([CII)I", a, &r) != 0 || r.i <= 0) break;
            if (r.i > 5 || total + r.i > 64) { ok = 0; break; }
            memcpy(got + total, units, (size_t)r.i * sizeof *units);
            total += r.i;
        }
        check(ok && unitsEqual(got, total, kUnits, KUNITS),
              "small BufferedReader.read(char[], int, int) chunks keep U+2713 and other high units", NULL);
    }

    /* 5. BufferedReader.read() single chars and readLine() keep the text. */
    {
        ApakJObject *br = newReader(newStream(kText, sizeof kText - 1));
        ApakJValue line1, line2;
        int c0 = -2, c1 = -2, ok;
        if (br) {
            memset(&r, 0, sizeof r);
            if (call(br, "read", "()I", NULL, &r) == 0) c0 = r.i;
            memset(&r, 0, sizeof r);
            if (call(br, "read", "()I", NULL, &r) == 0) c1 = r.i;
        }
        check(c0 == 'h' && c1 == 0x00E9, "BufferedReader.read() answers UTF-16 units", NULL);
        memset(&line1, 0, sizeof line1);
        memset(&line2, 0, sizeof line2);
        ok = br && call(br, "readLine", "()Ljava/lang/String;", NULL, &line1) == 0 &&
             line1.l && strcmp(apak_jniStringUtf((ApakJObject *)line1.l), "h\xc3\xa9llo") == 0;
        check(ok, "BufferedReader.readLine returns the accented first line", NULL);
        ok = br && call(br, "readLine", "()Ljava/lang/String;", NULL, &line2) == 0 &&
             line2.l && strcmp(apak_jniStringUtf((ApakJObject *)line2.l), "w\xc3\xb6rld") == 0;
        check(ok, "BufferedReader.readLine returns the accented second line", NULL);
    }

    /* 6. A four-byte UTF-8 character becomes a surrogate pair through the
     *    BufferedReader. */
    {
        static const char emoji[] = "a\xF0\x9F\x98\x80z";
        static const uint16_t want[] = { 'a', 0xD83D, 0xDE00, 'z' };
        ApakJObject *br = newReader(newStream(emoji, sizeof emoji - 1));
        ApakJObject *c = apak_jniNewArray('C', 8, NULL);
        const uint16_t *units = (const uint16_t *)apak_jniArrayData(c, &len, &type);
        int ok = 0;
        memset(a, 0, sizeof a);
        a[0].l = c;
        if (br && call(br, "read", "([C)I", a, &r) == 0) {
            ok = unitsEqual(units, r.i, want, 4);
        }
        check(ok, "BufferedReader.read(char[]) keeps a surrogate pair", NULL);
    }

    /* 7. StringReader.read(char[], ...) has the int return type as well. */
    {
        ApakJObject *sr = apak_jniNewInstance("java/io/StringReader");
        ApakJObject *c = apak_jniNewArray('C', 8, NULL);
        const uint16_t *units = (const uint16_t *)apak_jniArrayData(c, &len, &type);
        static const char abc[] = "abc";
        int ok = 0;
        memset(a, 0, sizeof a);
        a[0].l = (ApakJObject *)apak_jniNewString(abc);
        if (sr && call(sr, "<init>", "(Ljava/lang/String;)V", a, NULL) == 0) {
            memset(a, 0, sizeof a);
            a[0].l = c;
            if (call(sr, "read", "([C)I", a, &r) == 0) {
                ok = r.i == 3 && units[0] == 'a' && units[1] == 'b' && units[2] == 'c';
            }
        }
        check(ok, "StringReader.read(char[]) returns the characters", NULL);
    }

    /* 8. A long asset read through the same readText() loop arrives complete:
     *    20,000 characters with an accented letter every 97 characters. */
    {
        enum { N = 20000 };
        char *text = malloc(N * 2 + 1);
        uint16_t *want = malloc((size_t)N * sizeof *want);
        uint16_t *got = malloc((size_t)N * sizeof *got);
        int wn = 0, total = 0, ok = 1;
        if (text && want && got) {
            for (int i = 0; i < N; i++) {
                if (i % 97 == 5) { text[i + wn] = (char)0xC3; text[i + wn + 1] = (char)0xA9; want[wn++] = 0x00E9; }
                else { text[i + wn] = (char)('a' + (i % 26)); want[wn++] = (uint16_t)('a' + (i % 26)); }
            }
            {
                ApakJObject *br = newReader(newStream(text, (size_t)wn));
                while (br && total < wn) {
                    ApakJObject *c = apak_jniNewArray('C', 8192, NULL);
                    const uint16_t *units = (const uint16_t *)apak_jniArrayData(c, &len, &type);
                    memset(a, 0, sizeof a);
                    a[0].l = c;
                    if (call(br, "read", "([C)I", a, &r) != 0 || r.i <= 0) break;
                    if (r.i > 8192 || total + r.i > wn) { ok = 0; break; }
                    memcpy(got + total, units, (size_t)r.i * sizeof *units);
                    total += r.i;
                }
                ok = ok && total == wn && memcmp(got, want, (size_t)wn * sizeof *want) == 0;
            }
        } else {
            ok = 0;
        }
        check(ok, "a 20,000-character asset read in 8192-char blocks arrives complete", NULL);
        free(text); free(want); free(got);
    }

    if (failures == 0) {
        printf("SUCCESS: every stream check passed\n");
        return 0;
    }
    printf("FAILED: %d stream check(s) failed\n", failures);
    return 1;
}
