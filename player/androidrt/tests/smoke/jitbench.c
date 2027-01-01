/* jitbench.c — time one AndroidRT DEX workload (jitbench.py's APK).
 *
 * Loads the APK, starts its activity exactly as the runner does, and prints
 * the wall time it took with the JIT on or off (ANDROIDRT_JIT=0). The
 * interpreter's own call/op counts and the JIT's compile/call/fallback counts
 * go to stderr through apak_dexvmReport().
 *
 * Usage: jitbench path/to/bench.apk
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "dexvm.h"
#include "jni.h"

void runner_requestExit(void) {}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

static double now_ms(void) {
#if defined(_WIN32)
    extern int __stdcall QueryPerformanceCounter(long long *lpPerformanceCount);
    extern int __stdcall QueryPerformanceFrequency(long long *lpFrequency);
    static long long freq;
    long long c;
    if (!freq) QueryPerformanceFrequency(&freq);
    QueryPerformanceCounter(&c);
    return freq ? (double)c * 1000.0 / (double)freq : 0.0;
#else
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1e6;
#endif
}

int main(int argc, char **argv) {
    ApakJniConfig cfg;
    double t0, t1;
    int rc;
    if (argc < 2) {
        fprintf(stderr, "usage: %s path/to/bench.apk\n", argv[0]);
        return 2;
    }
    if (apak_dexvmLoad(argv[1]) != 1) {
        fprintf(stderr, "bench: cannot load %s\n", argv[1]);
        return 1;
    }
    memset(&cfg, 0, sizeof cfg);
    cfg.packageName = "test";
    cfg.activityClass = "test.BenchActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = argv[1];
    cfg.stagedRoot = ".";
    cfg.libDir = ".";
    cfg.dataRoot = ".";
    cfg.filesDir = ".";
    cfg.externalDir = ".";
    cfg.obbDir = ".";
    cfg.cacheDir = ".";
    cfg.model = "Bench";
    cfg.board = "bench";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
    cfg.bindApkClasses = apak_dexvmBind;
    apak_jniInit(&cfg);
    t0 = now_ms();
    rc = apak_dexvmStartActivityClass("test/BenchActivity");
    t1 = now_ms();
    printf("bench: rc=%d wall_ms=%.1f\n", rc, t1 - t0);
    apak_dexvmReport();
    apak_jniReport();
    apak_dexvmFree();
    return rc == 0 ? 0 : 1;
}
