/* javac_dex_test.c — a DEX the Java compiler produced, not the hand-built
 * fixture next door: javac compiles javac/Probe.java, dx turns the class file
 * into classes.dex, and the APK wrapper only carries the manifest.
 *
 * The interpreter runs Probe.run()'s counted loop, 64-bit long, sign
 * extension, long shift and two caught exceptions, and the values they compute
 * are read back through the JNI layer (apak_jniVmCallStatic then
 * apak_jniStaticGet), so this is real app-class bytecode, not a host-only
 * harness. Exit 0 when every check passed. */
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "dexvm.h"
#include "jni.h"

/* The runner supplies these; nothing here needs them. */
void runner_requestExit(void) {}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

static int failures;

static void check(int ok, const char *what) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        failures++;
        printf("FAIL: %s\n", what);
    }
}

/* One static int field, read out by name through the JNI layer. */
static void staticInt(const char *name, int32_t want) {
    ApakJValue v;
    char label[160];
    memset(&v, 0, sizeof v);
    snprintf(label, sizeof label, "%s = %d", name, (int)want);
    if (apak_jniStaticGet("test/Probe", name, &v) != 0) {
        check(0, label);
        printf("  apak_jniStaticGet could not read %s\n", name);
        return;
    }
    if (v.i != want) {
        check(0, label);
        printf("  read %s = %ld, want %d\n", name, (long)v.i, (int)want);
        return;
    }
    check(1, label);
}

/* One static long field, read out by name through the JNI layer. */
static void staticLong(const char *name, int64_t want) {
    ApakJValue v;
    char label[160];
    memset(&v, 0, sizeof v);
    snprintf(label, sizeof label, "%s = %lld", name, (long long)want);
    if (apak_jniStaticGet("test/Probe", name, &v) != 0) {
        check(0, label);
        printf("  apak_jniStaticGet could not read %s\n", name);
        return;
    }
    if (v.j != want) {
        check(0, label);
        printf("  read %s = %lld, want %lld\n", name, (long long)v.j, (long long)want);
        return;
    }
    check(1, label);
}

int main(int argc, char **argv) {
    ApakJniConfig cfg;
    ApakJValue r;
    ApakJClass *probe;

    /* Line buffering keeps every check one write, so a reader greps whole
     * lines and the runtime's own stderr cannot split one. */
    setvbuf(stdout, NULL, _IOLBF, 0);

    if (argc < 2) {
        fprintf(stderr, "usage: %s path/to/test.Probe.apk\n", argv[0]);
        return 2;
    }

    check(apak_dexvmLoad(argv[1]) == 1, "the compiled classes.dex opens");
    check(apak_dexvmClassCount() >= 1, "test.Probe is bound");

    memset(&cfg, 0, sizeof cfg);
    cfg.packageName = "test";
    cfg.activityClass = "test.Probe";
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
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
    cfg.bindApkClasses = apak_dexvmBind;
    apak_jniInit(&cfg);

    check(apak_jniEnabled(), "the Java environment started");

    /* Probe.run() executes on the interpreter: the loop, the 64-bit long, the
     * sign extension, the shift and both caught exceptions run as bytecode. */
    probe = apak_jniFindClass("test/Probe");
    check(probe != NULL, "the compiled class test.Probe is found");
    memset(&r, 0, sizeof r);
    check(apak_jniVmCallStatic(NULL, probe, "run", "()V", NULL, &r) == 0,
          "Probe.run() ran on the interpreter");

    /* The values its bytecode computed come back through the JNI layer. */
    staticInt("loopSum", 55);
    staticLong("wideBits", 1099511627783LL);
    staticInt("wideShift", 256);
    staticInt("signByte", -56);
    staticInt("caught", 1);
    staticInt("caughtNpe", 1);

    apak_dexvmReport();

    if (failures) {
        printf("FAILED: %d compiled-Java DEX check(s) failed\n", failures);
        return 1;
    }
    printf("SUCCESS: every compiled-Java DEX check passed\n");
    return 0;
}
