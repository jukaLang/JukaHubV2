/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* runner.c — the AndroidRT "loader" executable.
 *
 *   loader <apk> [args]            run a staged game (ANDROIDPAK_* env, set by
 *                                  the AndroidPak profile runtime)
 *   loader --scan <lib.so> [dir]   print the import report of a bionic library
 *                                  and its bundled dependencies, run nothing
 *                                  (exit 0 = everything resolves, 2 = undefined
 *                                  symbols listed, 1 = unreadable)
 *   loader --version               print one "AndroidRT loader ..." line and
 *                                  exit 0: JukaHub runs it on a downloaded
 *                                  runtime before installing it, to prove the
 *                                  binary starts on this device (CPU, glibc)
 *
 * Profile mode, Linux (the device):
 *   1. validates the ANDROIDPAK_* environment and prepares the persistent
 *      data directory (ANDROIDPAK_DATA: files/, external/, obb/, cache/);
 *   2. loads the game's main library with the runner's own bionic loader
 *      (bionicld.c) — every import bound through the compat resolver, the
 *      complete undefined-symbol list printed before any game code runs;
 *   3. builds the Java side the game expects (jni.h): the manifest and the
 *      DEX class index say which activity class it is and what it extends,
 *      class packs (jnipack_*.c) implement a game family's Java methods, and
 *      every loaded library's JNI_OnLoad runs, dependencies first — what
 *      System.loadLibrary would have done;
 *   4. resolves ANativeActivity_onCreate (or $ANDROIDPAK_ENTRY), searching
 *      the other staged libraries when the main one does not export it, or
 *      drives an androidx GameActivity game through its natives
 *      (gameactivity.c) when it has no NativeActivity entry;
 *   5. drives the lifecycle (activity.c) and _exit()s with its status —
 *      Android kills app processes, it never runs their static destructors.
 *
 * Windows smoke builds keep the original dlopen/LoadLibrary path (dlport.c):
 * there is no ELF to load there.
 */

#define _GNU_SOURCE
#include <dirent.h>
#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <sys/stat.h>
#if !defined(_WIN32)
#include <pthread.h>
#include <unistd.h>
#endif
#if defined(__linux__)
#include <signal.h>
#include <ucontext.h>
#if defined(__linux__)
#include <execinfo.h>
#endif
#endif

#include "actbridge.h"
#include "dlport.h"

void apak_logInit(void);

#if defined(__linux__)
#define ANDROIDRT_BIONIC_LOADER 1
#include "apkmeta.h"
#include "apkzip.h"
#include "bioniccompat.h"
#include "bionicld.h"
#include "device.h"
#include "canvaswindow.h"
#include "dexvm.h"

/* jnibase.c: the Java View framebuffer a content view draws into. */
extern int androidrt_activity_hasContentView(void);
extern void androidrt_activity_drawFrame(void);
extern void androidrt_surface_destroyed(void);
extern int androidrt_surface_wantsNative(void);
extern int android_windowFromSurfaceUsed(void);
extern unsigned long androidrt_activity_framesDrawn(void);
extern int androidrt_canvas_frameDelta(int *l, int *t, int *r, int *b);
extern void androidrt_canvas_frameMark(int l, int t, int r, int b);
extern void androidrt_activity_pumpFrameNow(void);
extern void androidrt_activity_pumpInput(void);
extern void androidrt_jobsPump(void);
extern void androidrt_activityStartPending(void);
extern int androidrt_activity_viewRectByText(const char *text, int *l, int *t, int *r, int *b);
extern int androidrt_activity_viewRectByClass(const char *simple, int nth, int *l, int *t, int *r, int *b);
extern uint32_t *androidrt_canvas_pixels(int *w, int *h);
extern int androidrt_canvas_resize(int w, int h);
#include "jni.h"
#include "launchkind.h"
#include "vulkan.h"
#include "vulkanbridge.h"
/* eglpresent.c */
void apak_presentInit(void);
void apak_presentShutdown(void);
/* class packs and the GameActivity bridge */
extern const ApakJniPack apak_packMinecraft;
void apak_gameActivityDefine(void);
#endif

/* What `loader --version` prints. A build may stamp its release with
 * -DANDROIDRT_VERSION='"v1.2"'; the CPU comes from the compiler. */
#ifndef ANDROIDRT_VERSION
#define ANDROIDRT_VERSION "dev"
#endif
#if defined(__aarch64__)
#define RUNNER_CPU "aarch64"
#elif defined(__x86_64__)
#define RUNNER_CPU "x86_64"
#elif defined(__arm__)
#define RUNNER_CPU "arm"
#else
#define RUNNER_CPU "other CPU"
#endif

static const char *require_env(const char *name) {
    const char *value = getenv(name);
    if (!value || !*value) {
        fprintf(stderr,
                "[androidrt] error: %s is not set — this runner must be launched by an AndroidPak profile\n",
                name);
        exit(1);
    }
    return value;
}

#if ANDROIDRT_BIONIC_LOADER

static void dirName(const char *path, char *out, size_t cap) {
    const char *slash = strrchr(path, '/');
    if (!slash) {
        snprintf(out, cap, ".");
        return;
    }
    if ((size_t)(slash - path) >= cap) {
        out[0] = '\0';
        return;
    }
    memcpy(out, path, (size_t)(slash - path));
    out[slash - path] = '\0';
    if (!out[0]) snprintf(out, cap, "/");
}

static int missingPolicy(void) {
    const char *v = getenv("ANDROIDPAK_MISSING");
    if (!v || !*v || strcmp(v, "trap") == 0) return APAK_MISSING_TRAP;
    if (strcmp(v, "zero") == 0) return APAK_MISSING_ZERO;
    if (strcmp(v, "strict") == 0) return APAK_MISSING_STRICT;
    fprintf(stderr, "[androidrt] warn: ANDROIDPAK_MISSING=%s is not trap|zero|strict — using trap\n", v);
    return APAK_MISSING_TRAP;
}

/* A title may ship its whole data tree as assets/assets.zip and unpack it into
 * its own data directory on first launch (Luanti's MainActivity does exactly
 * that before starting SDL). A runtime that skips the Java start still has to
 * perform that install step, or the engine starts with no fonts, shaders or
 * builtin Lua. The rule is by shape — any assets.zip under assets/ — never by
 * package. The archive is unpacked once; a marker in the destination keeps the
 * next launch from rewriting megabytes of data. */
/* SDL's Android Java glue (libsdl-android's SDLActivity, and the Java of titles
 * that use it: SRB2's SRB2Game, Cataclysm's MainActivity) copies the APK's
 * whole assets/ tree into the app's external files directory on first launch,
 * because their native code opens those files by path. A runtime that skips
 * the Java start still has to perform that copy, or the engine starts and reports its
 * data directory missing. Shape-based: any APK with files under assets/ gets
 * that tree mirrored once, next to where Android would put it. */
static int mkdirs(const char *path);

static int installAssetTree(const char *apkPath, const char *dest) {
    char err[256] = { 0 }, marker[4200], path[4096], dir[4096];
    ApakZip *apk;
    FILE *markerFile;
    size_t i, n, copied = 0, skipped = 0;
    snprintf(marker, sizeof marker, "%s/.androidrt-assets-tree-ok", dest);
    if (access(marker, F_OK) == 0) return 0;
    apk = apak_zipOpen(apkPath, err, sizeof err);
    if (!apk) return -1;
    n = apak_zipCount(apk);
    for (i = 0; i < n; i++) {
        const ApakZipEntry *e = apak_zipAt(apk, i);
        const char *rel;
        size_t len, written = 0;
        void *buf;
        FILE *f;
        char *slash;
        if (!e || !e->name || strncmp(e->name, "assets/", 7) != 0) continue;
        rel = e->name + 7;
        if (!rel[0]) continue;
        if (strcmp(rel, "assets.zip") == 0 || strncmp(rel, "dexopt/", 7) == 0) continue;
        len = strlen(rel);
        if (rel[len - 1] == '/' || snprintf(path, sizeof path, "%s/%s", dest, rel) >= (int)sizeof path)
            continue;
        snprintf(dir, sizeof dir, "%.*s", (int)sizeof dir - 1, path);
        slash = strrchr(dir, '/');
        if (slash) {
            *slash = '\0';
            if (mkdirs(dir) != 0) continue;
        }
        buf = apak_zipReadAll(apk, e, (size_t)256 * 1024 * 1024, &written, NULL, 0);
        if (!buf) {
            skipped++;
            continue;
        }
        f = fopen(path, "wb");
        if (f) {
            if (fwrite(buf, 1, written, f) == written) copied++;
            else skipped++;
            fclose(f);
        } else {
            skipped++;
        }
        free(buf);
    }
    apak_zipClose(apk);
    if (copied) {
        fprintf(stderr, "[androidrt] assets: mirrored the APK's assets/ tree into %s (%zu files, %zu skipped)\n",
                dest, copied, skipped);
        markerFile = fopen(marker, "w");
        if (markerFile) fclose(markerFile);
    }
    return 0;
}

static int mkdirs(const char *path);

static int extractZipTo(ApakZip *z, const char *dest) {
    size_t i, n = apak_zipCount(z);
    for (i = 0; i < n; i++) {
        const ApakZipEntry *e = apak_zipAt(z, i);
        char path[4096], dir[4096];
        char *slash;
        size_t len, written = 0;
        void *buf;
        FILE *f;
        if (!e || !e->name || !e->name[0]) continue;
        len = strlen(e->name);
        if (e->name[len - 1] == '/') {
            /* A path that does not fit is skipped, the same rule the file entry
             * below follows: mkdirs must never create a truncated directory. */
            if (snprintf(path, sizeof path, "%s/%s", dest, e->name) >= (int)sizeof path) continue;
            if (mkdirs(path) != 0) return -1;
            continue;
        }
        if (snprintf(path, sizeof path, "%s/%s", dest, e->name) >= (int)sizeof path) continue;
        snprintf(dir, sizeof dir, "%.*s", (int)sizeof dir - 1, path);
        slash = strrchr(dir, '/');
        if (slash) {
            *slash = '\0';
            if (mkdirs(dir) != 0) return -1;
        }
        buf = apak_zipReadAll(z, e, (size_t)256 * 1024 * 1024, &written, NULL, 0);
        if (!buf) continue;
        f = fopen(path, "wb");
        if (f) {
            fwrite(buf, 1, written, f);
            fclose(f);
        }
        free(buf);
    }
    return 0;
}

static void installAssetArchive(const char *apkPath, const char *dest) {
    char err[256] = { 0 }, marker[4200], tmp[4200];
    ApakZip *apk, *inner;
    const ApakZipEntry *e;
    size_t len = 0;
    void *buf;
    FILE *f;
    snprintf(marker, sizeof marker, "%s/.androidrt-assets-ok", dest);
    if (access(marker, F_OK) == 0) return;
    apk = apak_zipOpen(apkPath, err, sizeof err);
    if (!apk) return;
    e = apak_zipFind(apk, "assets/assets.zip");
    if (!e) {
        apak_zipClose(apk);
        return;
    }
    fprintf(stderr, "[androidrt] assets: installing assets/assets.zip into %s (the app's Java does this on first run)\n",
            dest);
    buf = apak_zipReadAll(apk, e, (size_t)512 * 1024 * 1024, &len, err, sizeof err);
    apak_zipClose(apk);
    if (!buf) {
        fprintf(stderr, "[androidrt] assets: could not read assets.zip: %s\n", err);
        return;
    }
    snprintf(tmp, sizeof tmp, "%s/.androidrt-assets.zip", dest);
    f = fopen(tmp, "wb");
    if (!f || fwrite(buf, 1, len, f) != len) {
        if (f) fclose(f);
        free(buf);
        fprintf(stderr, "[androidrt] assets: could not write %s\n", tmp);
        return;
    }
    fclose(f);
    free(buf);
    inner = apak_zipOpen(tmp, err, sizeof err);
    if (!inner) {
        fprintf(stderr, "[androidrt] assets: assets.zip is not a readable archive: %s\n", err);
        unlink(tmp);
        return;
    }
    if (extractZipTo(inner, dest) != 0)
        fprintf(stderr, "[androidrt] assets: installing assets.zip stopped early: %s\n", strerror(errno));
    apak_zipClose(inner);
    unlink(tmp);
    f = fopen(marker, "w");
    if (f) fclose(f);
    fprintf(stderr, "[androidrt] assets: assets.zip installed\n");
}

static int mkdirs(const char *path) {
    char buf[4096];
    size_t i, len = strlen(path);
    if (len == 0 || len >= sizeof buf) return -1;
    memcpy(buf, path, len + 1);
    for (i = 1; i <= len; i++) {
        if (buf[i] == '/' || buf[i] == '\0') {
            char saved = buf[i];
            buf[i] = '\0';
            if (mkdir(buf, 0755) != 0 && errno != EEXIST) return -1;
            buf[i] = saved;
        }
    }
    return 0;
}

/* ── the Java side: manifest, DEX index, class packs ──────────────────── */

static ApakDexIndex *g_dex;

static int classInApk(const char *name, const char **superName) {
    return g_dex ? apak_dexLookup(g_dex, name, superName) : 0;
}

/* What kind of entry the manifest's activity has (launchkind.h carries the
 * rule and its test): 1 GameActivity, 2 Java-only — bytecode the DEX
 * interpreter runs as Tier 2, 0 NativeActivity or an unreadable chain. The lookup goes through the APK's own
 * DEX, so a title is classified from what it ships.
 * Shattered Pixel Dungeon is the measured case for 2: AndroidLauncher extends
 * `p` extends android.app.Activity, and the library it loads (libgdx.so) is a
 * JNI library with GameActivity's glue exported — before this, the runner took
 * the GameActivity path and idled, waiting for a native main that only the
 * app's Java would ever have started. */
static int manifestLaunchKind(const ApakManifest *man) {
    return apak_launchKind(man->activity, classInApk);
}

/* System.loadLibrary's second half for every library already loaded. */
static void callOnLoad(const char *name, void *handle, void *ud) {
    void *onLoad = apak_ldSymSelf(handle, "JNI_OnLoad");
    (void)ud;
    if (onLoad) apak_jniCallOnLoad(onLoad, name);
}

static int scanMain(int argc, char **argv) {
    const char *lib = argv[2];
    char dir[4096];
    int missing;
    if (argc >= 4) snprintf(dir, sizeof dir, "%s", argv[3]);
    else dirName(lib, dir, sizeof dir);
    apak_compatInit();
    /* The same binding a run uses: ANDROIDPAK_VULKAN_LIB must name the loader
     * --scan resolves through, and a failed override must stay unavailable.
     * 0 = no policy change: a scan runs no game code. */
    apak_vulkanPrepare(0);
    apak_ldConfigure(dir, APAK_MISSING_TRAP);
    missing = apak_ldScan(lib);
    if (missing < 0) {
        fprintf(stderr, "[androidrt] could not load %s: %s\n", lib, apak_ldLastError());
        return 1;
    }
    return missing ? 2 : 0;
}

#endif /* ANDROIDRT_BIONIC_LOADER */

#if ANDROIDRT_BIONIC_LOADER && defined(__linux__)
/* A title that dies from its own code used to leave the log at
 * "qemu: uncaught target signal 11" — true, and useless. The handler names the
 * signal, the faulting address and the library the pc and lr belong to, so a
 * failed run says which call failed ("libluanti.so+0x1a2b3c") instead of only
 * that something did. The resolver is the loader's own module list. */
int apak_ldDescribeAddr(const void *addr, char *out, size_t cap);
/* src/bioniccompat.c: the title's own handler, recorded when it installs one. */
int apak_compatGameSigaction(int sig, struct sigaction *out);
void apak_compatRestoreGameSigaction(int sig);
void apak_compatSigGuardEnable(void);

static void crashReport(int sig, siginfo_t *si, void *ucp) {
    char pcDesc[320] = "(unknown)", lrDesc[320] = "(unknown)", methodDesc[512] = "(none)", line[900];
    uintptr_t pc = 0, lr = 0;
    ucontext_t *uc = (ucontext_t *)ucp;
    int n;
#if defined(__aarch64__)
    pc = (uintptr_t)uc->uc_mcontext.pc;
    lr = (uintptr_t)uc->uc_mcontext.regs[30];
#elif defined(__x86_64__)
    pc = (uintptr_t)uc->uc_mcontext.gregs[REG_RIP];
    lr = (uintptr_t)uc->uc_mcontext.gregs[REG_RBP];
#endif
    apak_ldDescribeAddr((const void *)pc, pcDesc, sizeof pcDesc);
    apak_ldDescribeAddr((const void *)lr, lrDesc, sizeof lrDesc);
    apak_dexvmCurrentMethod(methodDesc, sizeof methodDesc);
    /* ANDROIDPAK_BACKTRACE=1 asks for the C frames as well: a crash inside the
     * runtime (a null field read in a shim) has no Java frame to show. bionic's
     * <execinfo.h> declares backtrace() only from API 33 and this runtime
     * targets API 28, so an Android build has no frames to ask for; the shipped
     * build is the glibc one, where the call stays. */
#if defined(__linux__) && (!defined(__ANDROID__) || (__ANDROID_API__ + 0) >= 33)
    if (getenv("ANDROIDPAK_BACKTRACE")) {
        void *frames[40];
        int nf = backtrace(frames, 40);
        backtrace_symbols_fd(frames, nf, 2);
    }
#endif
    n = snprintf(line, sizeof line,
                 "[androidrt] crash: signal %d at pc 0x%llx (%s), lr 0x%llx (%s), fault address %p, method %s\n", sig,
                 (unsigned long long)pc, pcDesc, (unsigned long long)lr, lrDesc, si ? si->si_addr : NULL, methodDesc);
#if defined(__aarch64__)
    if (n > 0 && n < (int)sizeof line) {
        int m = snprintf(line + n, sizeof line - (size_t)n,
                         "[androidrt] crash: x0 0x%llx [x0] 0x%llx x1 0x%llx x2 0x%llx x8 0x%llx x29 0x%llx\n",
                         (unsigned long long)uc->uc_mcontext.regs[0],
                         uc->uc_mcontext.regs[0] ? *(unsigned long long *)uc->uc_mcontext.regs[0] : 0ull,
                         (unsigned long long)uc->uc_mcontext.regs[1],
                         (unsigned long long)uc->uc_mcontext.regs[2],
                         (unsigned long long)uc->uc_mcontext.regs[8],
                         (unsigned long long)uc->uc_mcontext.regs[29]);
        if (m > 0) n += m;
    }
    if (n > 0 && n < (int)sizeof line) {
        /* The callee-saved registers are what a frame several calls deep
         * holds its working values in (a title's own isspace table, its
         * string cursor); without them a fault inside an inlined helper
         * cannot be told apart from a null call. */
        int m = snprintf(line + n, sizeof line - (size_t)n,
                         "[androidrt] crash: x19 0x%llx x20 0x%llx x21 0x%llx x22 0x%llx "
                         "x23 0x%llx x24 0x%llx x25 0x%llx x26 0x%llx x27 0x%llx x28 0x%llx\n",
                         (unsigned long long)uc->uc_mcontext.regs[19],
                         (unsigned long long)uc->uc_mcontext.regs[20],
                         (unsigned long long)uc->uc_mcontext.regs[21],
                         (unsigned long long)uc->uc_mcontext.regs[22],
                         (unsigned long long)uc->uc_mcontext.regs[23],
                         (unsigned long long)uc->uc_mcontext.regs[24],
                         (unsigned long long)uc->uc_mcontext.regs[25],
                         (unsigned long long)uc->uc_mcontext.regs[26],
                         (unsigned long long)uc->uc_mcontext.regs[27],
                         (unsigned long long)uc->uc_mcontext.regs[28]);
        if (m > 0) n += m;
    }
#endif
    if (n > 0) {
        size_t off = 0;
        while (off < (size_t)n) {
            ssize_t w = write(2, line + off, (size_t)n - off);
            if (w <= 0) break;
            off += (size_t)w;
        }
    }
    /* A title that installed its own handler keeps it: the fault is reported
     * here first, then the instruction re-fires into the title's handler so
     * its own crash log and shutdown run as they would on a device. */
    if (apak_compatGameSigaction(sig, NULL)) {
        apak_compatRestoreGameSigaction(sig);
        return;
    }
    _exit(4);
}

static void crashReportInstall(void) {
    static const int sigs[] = { SIGSEGV, SIGBUS, SIGILL, SIGFPE, SIGABRT };
    struct sigaction sa;
    size_t i;
    memset(&sa, 0, sizeof sa);
    sa.sa_sigaction = crashReport;
    sa.sa_flags = SA_SIGINFO | SA_NODEFER;
    sigemptyset(&sa.sa_mask);
    for (i = 0; i < sizeof sigs / sizeof sigs[0]; i++) sigaction(sigs[i], &sa, NULL);
    /* From here on, a title's own handler for these signals is recorded and
     * the reporter stays installed (src/bioniccompat.c). */
    apak_compatSigGuardEnable();
}
#endif

#if ANDROIDRT_BIONIC_LOADER
/* A Java-only activity has no native entry the runner could call: its startup
 * is bytecode. The DEX interpreter runs the lifecycle on this thread and the
 * app's own code decides when to finish(). Tier 2 still has no View/Canvas
 * The 10-second bound is for a startup that never draws: an app that called
 * setContentView is a running app, so once its own window is on screen it keeps
 * running until finish(), and only ANDROIDPAK_JAVA_SECONDS puts a limit on it
 * (0 = until finish). Before this, every Java app — drawn or not — was stopped
 * after ten seconds, which is what made a Java Android app impossible to use. */
static char g_javaLibDir[4096];

/* Frame cost, for ANDROIDPAK_DEBUG: how long the app's View tree takes to draw
 * and how long its frame takes to reach the window. Two numbers, because they
 * have different fixes (the draw pass is this runtime's, the present is SDL's). */
/* ANDROIDPAK_JAVA_WINDOW=off draws a Java app's View tree into the framebuffer
 * with no window at all: what a host without a display needs, and what a frame
 * cost measurement wants (SDL's present is the host's, not this runtime's). */
/* Frames per second the View tree is drawn and presented at. Android's VSYNC
 * is 60 Hz, so 60 is the default: the runtime used to sleep a flat 33 ms and
 * cap every Java app at 30 fps even when a frame costs a fraction of that.
 * ANDROIDPAK_JAVA_FPS=0 removes the cap (the frame cost becomes the limit);
 * 1..240 sets it explicitly. */
static int javaFrameRate(void) {
    const char *v = getenv("ANDROIDPAK_JAVA_FPS");
    int n;
    if (!v || !*v) return 60;
    n = atoi(v);
    if (n < 0) return 60;
    if (n > 240) return 240;
    return n;
}

static int javaWindowOff(void) {
    const char *v = getenv("ANDROIDPAK_JAVA_WINDOW");
    return v && strcmp(v, "off") == 0;
}

static long long frameNowUs(void) {
#if defined(__linux__) || defined(__APPLE__)
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (long long)ts.tv_sec * 1000000 + ts.tv_nsec / 1000;
#else
    return 0;
#endif
}

/* System.loadLibrary(name): the APK's own libraries are staged beside the main
 * one, so a Java app's native methods can come from lib<name>.so. Loading it
 * now is what lets exportedNative() find its Java_* exports afterwards; a
 * library that registers its natives in JNI_OnLoad gets that call too, once. */
static int javaLoadLibrary(const char *name) {
    static char loaded[64][128];
    static int nloaded;
    char path[4352];
    void *lib;
    void *onLoad;
    int i;
    if (!name || !*name) return -1;
    for (i = 0; i < nloaded; i++) {
        if (strcmp(loaded[i], name) == 0) return 0;
    }
    if (name[0] == '/') {
        lib = apak_ldOpen(name);
        if (!lib) {
            const char *base = strrchr(name, '/');
            base = base ? base + 1 : name;
            snprintf(path, sizeof path, "%s/%s", g_javaLibDir, base);
            lib = apak_ldOpen(path);
            if (!lib && strncmp(base, "libzstd-jni", 6) == 0) {
                DIR *d = opendir(g_javaLibDir);
                struct dirent *de;
                if (d) {
                    while (!lib && (de = readdir(d)) != NULL) {
                        if (strncmp(de->d_name, "libzstd-jni", 6) == 0 && strstr(de->d_name, ".so")) {
                            snprintf(path, sizeof path, "%s/%s", g_javaLibDir, de->d_name);
                            lib = apak_ldOpen(path);
                        }
                    }
                    closedir(d);
                }
            }
            if (lib) fprintf(stderr, "[androidrt] System.loadLibrary(\"%s\"): staged library %s substituted\n", name, path);
        }
    } else {
        snprintf(path, sizeof path, "%s/lib%s.so", g_javaLibDir, name);
        lib = apak_ldOpen(path);
    }
    if (!lib) {
        fprintf(stderr, "[androidrt] System.loadLibrary(\"%s\"): %s\n", name, apak_ldLastError());
        return -1;
    }
    onLoad = apak_ldSymSelf(lib, "JNI_OnLoad");
    if (onLoad) apak_jniCallOnLoad(onLoad, name);
    if (nloaded < (int)(sizeof loaded / sizeof loaded[0]))
        snprintf(loaded[nloaded++], sizeof loaded[0], "%s", name);
    return 0;
}

/* ANDROIDPAK_DUMP=frame.ppm writes the first drawn frame as a binary PPM,
 * which is how a host run shows what a Java app's window really contains
 * (the pixels, not only the log line that says it drew). */
static void dumpFrame(const uint32_t *px, int w, int h, const char *path, const char *what) {
    FILE *f;
    int x, y;
    if (!px || w <= 0 || h <= 0) return;
    f = fopen(path, "wb");
    if (!f) {
        fprintf(stderr, "[androidrt] dump: %s could not be written\n", path);
        return;
    }
    fprintf(f, "P6\n%d %d\n255\n", w, h);
    for (y = 0; y < h; y++)
        for (x = 0; x < w; x++) {
            uint32_t p = px[y * w + x];
            unsigned char rgb[3];
            rgb[0] = (unsigned char)((p >> 16) & 0xff);
            rgb[1] = (unsigned char)((p >> 8) & 0xff);
            rgb[2] = (unsigned char)(p & 0xff);
            fwrite(rgb, 1, 3, f);
        }
    fclose(f);
    fprintf(stderr, "[androidrt] dump: the %s is %s (%dx%d)\n", what, path, w, h);
}

/* The Java tier's window: a View tree is drawn into the software framebuffer
 * (jnibase.c) and presented here at 30 fps, beside the app's own looper. An
 * activity with no content view (a startup-only app) keeps the old silent
 * pump, so nothing pretends there is something to show. */
static int runJavaActivity(ActivityRunner *runner) {
    const char *v = getenv("ANDROIDPAK_JAVA_SECONDS");
    int seconds = 10;
    long ticks = 0, limit;
    int failed, windowTried = 0, windowUp = 0, drew = 0, hasEnv = 0, focusSent = 0;
    int stats = 0, statFrames = 0, statTotal = 0, statSkipped = 0;
    long long accDraw = 0, accPresent = 0, statWindow = 0;
    int fps = javaFrameRate();
    long long framePeriod = fps > 0 ? 1000000 / fps : 0;
    long long startUs = frameNowUs();
    int tapTried = 0, tap2Tried = 0, tap3Tried = 0, tap4Tried = 0, tap5Tried = 0, tap6Tried = 0;
    const ApakJniConfig *jcfg = apak_jniConfig();
    if (v && *v) {
        int n = atoi(v);
        if (n >= 0 && n <= 3600) {
            seconds = n;
            hasEnv = 1;
        }
    }
    {
        const char *dbg = getenv("ANDROIDPAK_DEBUG");
        stats = dbg && *dbg && strcmp(dbg, "0") != 0;
    }
    limit = seconds == 0 ? -1 : (long)seconds * 100;
    if (jcfg && jcfg->panelW > 0 && jcfg->panelH > 0) androidrt_canvas_resize(jcfg->panelW, jcfg->panelH);
    runner->running = 1;
    apak_jniMarkActivityThread();
    fprintf(stderr, "[androidrt] lifecycle: Java activity, running onCreate through the DEX interpreter\n");
    failed = apak_dexvmStartActivity() != 0;
    if (failed)
        fprintf(stderr, "[androidrt] lifecycle: the Java activity threw during onCreate\n");
    if (!failed && !apak_jniFinished()) {
        apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_START);
        apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_POST_CREATE);
        apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_RESUME);
    }
    while (!failed && !apak_jniFinished() && (limit < 0 || ticks < limit)) {
        /* The frame boundary is where the interpreter's references end: every
         * call and field read interpreted code made in the previous frame got
         * one reference in the zone (jnienv.c), and the frame it was serving is
         * over. See "the interpreter's zone" for why releasing those cannot
         * free anything the app still holds. */
        apak_jniZoneDrain();
        apak_jniPump();
        androidrt_jobsPump();
        androidrt_activityStartPending();
        /* Input first, then the Choreographer callbacks: a game's doFrame()
         * reads the input state the events just set, as Android's VSYNC
         * dispatch does. */
        androidrt_activity_pumpInput();
        androidrt_activity_pumpFrameNow();
        if (androidrt_activity_hasContentView()) {
            int w = 0, h = 0;
            uint32_t *px;
            {
                long long t0 = frameNowUs(), t1, t2, spent;
                int dl = 0, dt = 0, dr = 0, db = 0;
                androidrt_activity_drawFrame();
                t1 = frameNowUs();
                /* Opening the software window waits for the first frame: a
                 * SurfaceView callback runs there, and asking for its Surface
                 * means a native renderer owns the display through EGL. Do not
                 * open a second SDL window on top of that. */
                if (!windowTried) {
                    char why[200];
                    int nativePresent;
                    windowTried = 1;
                    why[0] = '\0';
                    /* The Surface is handed to native code on the app's own
                     * thread; give it a moment to ask ANativeWindow_fromSurface
                     * before deciding the display is software-drawn. A Java
                     * app that only holds a Surface keeps its software window. */
                    if (androidrt_surface_wantsNative() && !android_windowFromSurfaceUsed()) {
                        for (int i = 0; i < 20 && !android_windowFromSurfaceUsed(); i++) usleep(10000);
                    }
                    nativePresent = android_windowFromSurfaceUsed();
                    if (nativePresent) {
                        fprintf(stderr, "[androidrt] lifecycle: the app handed its Surface to a native renderer, "
                                        "so EGL present owns the display\n");
                    } else if (javaWindowOff()) {
                        fprintf(stderr, "[androidrt] lifecycle: ANDROIDPAK_JAVA_WINDOW=off, the View tree draws with no window\n");
                    } else {
                        windowUp = apak_canvasWindowOpen(jcfg && jcfg->panelW > 0 ? jcfg->panelW : 1280,
                                                        jcfg && jcfg->panelH > 0 ? jcfg->panelH : 720, why, sizeof why);
                    }
                    if (!windowUp && !javaWindowOff() && !nativePresent)
                        fprintf(stderr, "[androidrt] lifecycle: the app's View tree has no window: %s\n",
                                why[0] ? why : "SDL2 could not open one");
                }
                if (!focusSent) {
                    focusSent = 1;
                    apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_FOCUS_GAINED);
                }
                px = androidrt_canvas_pixels(&w, &h);
                {
                    static int dumped;
                    const char *dumpTo = getenv("ANDROIDPAK_DUMP");
                    if (!dumped && dumpTo && *dumpTo && px) {
                        dumped = 1;
                        dumpFrame(px, w, h, dumpTo, "first drawn frame");
                    }
                }
                /* ANDROIDPAK_DUMP_AT (path) with ANDROIDPAK_DUMP_AT_MS (ms)
                 * writes the frame once the run reaches that offset, so a
                 * test can capture the dialog frame without waiting for
                 * the end of the run. ANDROIDPAK_DUMP_LAST still writes
                 * the final frame. */
                {
                    static int dumpedAt;
                    const char *dumpAtTo = getenv("ANDROIDPAK_DUMP_AT");
                    if (!dumpedAt && dumpAtTo && *dumpAtTo && px) {
                        const char *dumpAtMsEnv = getenv("ANDROIDPAK_DUMP_AT_MS");
                        long long dumpAtMs = dumpAtMsEnv && *dumpAtMsEnv ? atoll(dumpAtMsEnv) : 2000;
                        long long elapsedMs = (frameNowUs() - startUs) / 1000;
                        if (elapsedMs >= dumpAtMs) {
                            char what[64];
                            dumpedAt = 1;
                            snprintf(what, sizeof what, "frame at %lld ms", elapsedMs);
                            dumpFrame(px, w, h, dumpAtTo, what);
                        }
                    }
                }
                /* ANDROIDPAK_DUMP_FRAMES=<dir> captures the run as a frame
                 * sequence: dir/frame-0001.ppm and on, one every
                 * ANDROIDPAK_DUMP_EVERY_MS (default 1000 ms), at most
                 * ANDROIDPAK_DUMP_MAX (default 32) frames, with a frames.txt
                 * naming each capture's offset and size. This is the input a
                 * reference-diff run compares against golden frames with
                 * tests/smoke/framecmp.c — how a rendering change is verified
                 * without a screen, on the host or on the device. */
                {
                    static int framesOn = -1; /* -1 unset, 1 capturing, 0 done */
                    static char framesDir[1024];
                    static long long everyMs = 1000, nextMs = 0;
                    static int captured = 0, maxFrames = 32;
                    if (framesOn < 0) {
                        const char *dir = getenv("ANDROIDPAK_DUMP_FRAMES");
                        const char *ev = getenv("ANDROIDPAK_DUMP_EVERY_MS");
                        const char *mx = getenv("ANDROIDPAK_DUMP_MAX");
                        framesOn = (dir && *dir && px) ? 1 : 0;
                        if (framesOn) {
                            snprintf(framesDir, sizeof framesDir, "%s", dir);
                            if (ev && *ev) {
                                long long v = atoll(ev);
                                if (v >= 0) everyMs = v;
                            }
                            if (mx && *mx) {
                                int v = atoi(mx);
                                if (v >= 0) maxFrames = v;
                            }
                            nextMs = 0;
                        }
                    }
                    if (framesOn && px && captured < maxFrames) {
                        long long elapsedMs = (frameNowUs() - startUs) / 1000;
                        if (elapsedMs >= nextMs) {
                            char path[1200], meta[1300];
                            FILE *mf;
                            snprintf(path, sizeof path, "%s/frame-%04d.ppm", framesDir, captured + 1);
                            dumpFrame(px, w, h, path, "captured frame");
                            snprintf(meta, sizeof meta, "%s/frames.txt", framesDir);
                            mf = fopen(meta, captured ? "a" : "w");
                            if (mf) {
                                fprintf(mf, "%d %lld %d %d frame-%04d.ppm\n", captured + 1, elapsedMs, w, h,
                                        captured + 1);
                                fclose(mf);
                            }
                            captured++;
                            nextMs = elapsedMs + everyMs;
                            if (captured >= maxFrames) framesOn = 0;
                        }
                    }
                }
                /* Present only what this frame changed. A screen the app drew
                 * the same as last time is not uploaded at all, so an idle
                 * activity costs a row compare instead of a full-frame blit. */
                if (windowUp && androidrt_canvas_frameDelta(&dl, &dt, &dr, &db)) {
                    apak_canvasWindowFrameRect(px, w, h, dl, dt, dr, db);
                    androidrt_canvas_frameMark(dl, dt, dr, db);
                } else if (windowUp && !apak_canvasWindowPresent()) {
                    /* Unchanged and nothing to flash: an idle activity costs
                     * a row compare instead of a full-frame blit. */
                    if (stats) statSkipped++;
                }
                t2 = frameNowUs();
                /* Pace to ANDROIDPAK_JAVA_FPS: the sleep fills only the time
                 * the frame did not spend, which is what VSYNC does. */
                spent = t2 - t0;
                if (framePeriod > 0 && spent < framePeriod) usleep((unsigned)(framePeriod - spent));
                if (stats) {
                    accDraw += t1 - t0;
                    accPresent += t2 - t1;
                    if (statFrames == 0) statWindow = t0;
                    statFrames++;
                    statTotal++;
                    if (statTotal <= 5)
                        fprintf(stderr, "[androidrt] frame %d: draw %.2f ms, present %.2f ms, %s\n",
                                statTotal, (double)(t1 - t0) / 1000.0, (double)(t2 - t1) / 1000.0,
                                !windowUp ? "no window" : (t2 - t1 > 0 ? "presented" : "nothing changed"));
                    if (t2 - statWindow >= 2000000) {
                        fprintf(stderr,
                                "[androidrt] frame stats: %d frames, draw %.2f ms, present %.2f ms "
                                "(%.1f fps, %d unchanged) at %dx%d\n",
                                statFrames, (double)accDraw / statFrames / 1000.0,
                                (double)accPresent / statFrames / 1000.0,
                                statFrames * 1000000.0 / (double)(t2 - statWindow), statSkipped, w, h);
                        statSkipped = 0;
                        statFrames = 0;
                        accDraw = 0;
                        accPresent = 0;
                    }
                }
            }
            /* A scripted tap: ANDROIDPAK_TAP_TEXT=Skip presses the control the
             * app labels "Skip" once its tree has been laid out, through the
             * same input queue and dispatch a finger's tap takes. It is how a
             * run drives an app past the screen its own code leaves with a
             * button, and it presses the app's own handler, not a shortcut. */
            {
                /* Two scripted taps, in order: ANDROIDPAK_TAP_TEXT (with
                 * ANDROIDPAK_TAP_MS) presses one control the app labels, and
                 * ANDROIDPAK_TAP2_TEXT (with ANDROIDPAK_TAP2_MS) presses a
                 * second one after the first screen has changed. Both go through
                 * the same input queue and dispatch a finger's tap takes, and
                 * both press the app's own handler, not a shortcut. */
                /* A fourth scripted tap presses a view the app draws but does
                 * not label: ANDROIDPAK_TAP4_CLASS names the view's class
                 * (e.g. SudokuCellView), ANDROIDPAK_TAP4_NTH which one of them
                 * (default the first) and ANDROIDPAK_TAP4_MS when. A sudoku
                 * cell is a custom view with no text, so a text press cannot
                 * reach it. */
                int slot;
                for (slot = 0; slot < 6; slot++) {
                    /* Slots 4 and 5 press a drawn view by class (a board cell, a
                     * special button); a text name still works for them, so a
                     * run can press either kind of control in either slot. */
                    const char *clsEnv = slot == 3 ? getenv("ANDROIDPAK_TAP4_CLASS")
                                       : slot == 4 ? getenv("ANDROIDPAK_TAP5_CLASS")
                                       : slot == 5 ? getenv("ANDROIDPAK_TAP6_CLASS") : NULL;
                    const char *txtEnv = slot == 3 ? NULL
                                       : slot == 4 ? getenv("ANDROIDPAK_TAP5_TEXT")
                                       : slot == 5 ? getenv("ANDROIDPAK_TAP6_TEXT")
                                       : slot == 2 ? getenv("ANDROIDPAK_TAP3_TEXT")
                                       : slot ? getenv("ANDROIDPAK_TAP2_TEXT") : getenv("ANDROIDPAK_TAP_TEXT");
                    const char *want = clsEnv && *clsEnv ? clsEnv : txtEnv;
                    int byClass = clsEnv && *clsEnv;
                    const char *msEnv = getenv(slot == 4 ? "ANDROIDPAK_TAP5_MS"
                                                  : slot == 3 ? "ANDROIDPAK_TAP4_MS"
                                                  : slot == 2 ? "ANDROIDPAK_TAP3_MS"
                                                  : slot == 5 ? "ANDROIDPAK_TAP6_MS"
                                                  : slot ? "ANDROIDPAK_TAP2_MS" : "ANDROIDPAK_TAP_MS");
                    long long afterMs = msEnv && *msEnv ? atoll(msEnv) : (slot >= 2 ? 4000 : slot ? 2500 : 1500);
                    long long elapsed = (frameNowUs() - startUs) / 1000;
                    int *tried = slot == 4 ? &tap5Tried
                               : slot == 3 ? &tap4Tried
                               : slot == 2 ? &tap3Tried : slot == 5 ? &tap6Tried : slot ? &tap2Tried : &tapTried;
                    int nth = 0;
                    if (slot >= 3) {
                        const char *nEnv = getenv(slot == 4 ? "ANDROIDPAK_TAP5_NTH" : slot == 5 ? "ANDROIDPAK_TAP6_NTH" : "ANDROIDPAK_TAP4_NTH");
                        nth = nEnv && *nEnv ? atoi(nEnv) : 0;
                        if (nth < 0) nth = 0;
                    }
                    if (*tried || !want || !*want) continue;
                    if (elapsed < afterMs) continue;
                    {
                        int l = 0, t = 0, r = 0, b = 0;
                        int found = byClass
                            ? androidrt_activity_viewRectByClass(want, nth, &l, &t, &r, &b)
                            : androidrt_activity_viewRectByText(want, &l, &t, &r, &b);
                        if (found) {
                            float x = (float)(l + r) / 2.0f, y = (float)(t + b) / 2.0f;
                            if (byClass)
                                fprintf(stderr,
                                        "[androidrt] input: pressing the view of class \"%s\" #%d at "
                                        "(%.0f,%.0f), its %dx%d rectangle\n",
                                        want, nth, x, y, r - l, b - t);
                            else
                                fprintf(stderr,
                                        "[androidrt] input: pressing the view the app labels \"%s\" at "
                                        "(%.0f,%.0f), its %dx%d rectangle\n",
                                        want, x, y, r - l, b - t);
                            android_inputInjectTouch(0, AMOTION_EVENT_ACTION_DOWN, x, y,
                                                     AMOTION_EVENT_TOOL_TYPE_FINGER);
                            android_inputInjectTouch(0, AMOTION_EVENT_ACTION_UP, x, y,
                                                     AMOTION_EVENT_TOOL_TYPE_FINGER);
                            *tried = 1;
                        } else if (elapsed >= afterMs + 5000) {
                            fprintf(stderr,
                                    byClass
                                        ? "[androidrt] input: no drawn view of class \"%s\" was found in "
                                          "%lld ms, so nothing was pressed\n"
                                        : "[androidrt] input: no view labelled \"%s\" was drawn in %lld ms, "
                                          "so nothing was pressed\n",
                                    want, elapsed);
                            *tried = 1;
                        }
                    }
                }
            }
            /* A scripted Back press: ANDROIDPAK_KEY_BACK_MS=<ms> injects
             * Android's KEYCODE_BACK through the same input queue a
             * controller's B reaches (gamepad map "keyboard" sends it), so a
             * test can drive the app's own back path — androidx's
             * OnBackPressedDispatcher included — and see what the screen does.
             * One press: Down then Up, exactly as a pad sends one. */
            {
                static int backTried;
                const char *backMsEnv = getenv("ANDROIDPAK_KEY_BACK_MS");
                long long elapsed = (frameNowUs() - startUs) / 1000;
                if (!backTried && backMsEnv && *backMsEnv && elapsed >= atoll(backMsEnv)) {
                    backTried = 1;
                    fprintf(stderr, "[androidrt] input: pressing Back (KEYCODE_BACK) at %lld ms\n", elapsed);
                    android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_DOWN, AKEYCODE_BACK, 0);
                    android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_UP, AKEYCODE_BACK, 0);
                }
            }
            /* A scripted pad-B press: ANDROIDPAK_KEY_PAD_B_MS=<ms> injects
             * KEYCODE_BUTTON_B from a gamepad, which is exactly what the
             * native gamepad map emits for a pad's B (gamepadmap.c), so a
             * test drives the input path a physical controller uses and can
             * check that it becomes the same Back chain as KEYCODE_BACK. One
             * press: Down then Up, as a pad sends one. */
            {
                static int padBTried;
                const char *padBMsEnv = getenv("ANDROIDPAK_KEY_PAD_B_MS");
                long long elapsed = (frameNowUs() - startUs) / 1000;
                if (!padBTried && padBMsEnv && *padBMsEnv && elapsed >= atoll(padBMsEnv)) {
                    padBTried = 1;
                    fprintf(stderr, "[androidrt] input: pressing the pad's B (KEYCODE_BUTTON_B) at %lld ms\n",
                            elapsed);
                    android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_DOWN, AKEYCODE_BUTTON_B, 0);
                    android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_UP, AKEYCODE_BUTTON_B, 0);
                }
            }
            if (!drew) {
                drew = 1;
                if (!hasEnv) {
                    /* A window of the app's own making: this is a running
                     * app, not a startup, so the 10-second startup bound
                     * comes off and it runs until it calls finish(). */
                    limit = -1;
                    fprintf(stderr,
                            "[androidrt] lifecycle: the app draws its own window, so it keeps running "
                            "until it calls finish() (set ANDROIDPAK_JAVA_SECONDS to put a limit on it)\n");
                }
                fprintf(stderr, "[androidrt] lifecycle: the app's View tree is drawing at %dx%d (%d fps)\n", w, h,
                        fps > 0 ? fps : 60);
            }
            /* The seconds bound is real time, not a frame count: the frame rate
             * is configurable, so counting frames would cut a 60 fps run short. */
            ticks = (long)((frameNowUs() - startUs) / 10000);
        } else {
            usleep(10000);
            ticks++;
        }
    }
    /* ANDROIDPAK_DUMP_LAST: the frame the run ended on, so a test can compare
     * the screen an app started with the screen it moved to. */
    if (androidrt_activity_hasContentView()) {
        const char *last = getenv("ANDROIDPAK_DUMP_LAST");
        if (last && *last) {
            int w = 0, h = 0;
            uint32_t *px = androidrt_canvas_pixels(&w, &h);
            if (px) dumpFrame(px, w, h, last, "last drawn frame");
        }
    }
    if (androidrt_activity_hasContentView())
        fprintf(stderr, "[androidrt] lifecycle: drew %lu frame%s of the activity's window at %dx%d\n",
                androidrt_activity_framesDrawn(), androidrt_activity_framesDrawn() == 1 ? "" : "s",
                jcfg && jcfg->panelW > 0 ? jcfg->panelW : 1280,
                jcfg && jcfg->panelH > 0 ? jcfg->panelH : 720);
    if (!failed && !apak_jniFinished()) {
        if (androidrt_activity_hasContentView())
            fprintf(stderr,
                    "[androidrt] lifecycle: the Java activity's window was up; the launch ended before "
                    "it called finish()\n");
        else
            fprintf(stderr,
                    "[androidrt] lifecycle: the Java activity did not call finish() and it never called "
                    "setContentView(View), so there is no window to keep up — stopping after %d s\n",
                    seconds);
    }
    if (androidrt_activity_hasContentView()) androidrt_surface_destroyed();
    apak_canvasWindowClose();
    if (focusSent) apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_FOCUS_LOST);
    apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_PAUSE);
    apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_STOP);
    apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_DESTROY);
    apak_jniZoneDrain();
    /* The measured lifetime: the most references the interpreter ever held at
     * once (a frame's worth), how many were released, and what the native
     * frames still hold — the number a game's own leaked locals show up in. */
    fprintf(stderr,
            "[androidrt] lifecycle: interpreter references peaked at %zu and were released at frame "
            "boundaries (%zu released in all); %zu native-frame local(s) still held\n",
            apak_jniZonePeak(), apak_jniZoneReleased(), apak_jniLocalCount());
    return failed ? 1 : 0;
}
#endif

/* The Java activity, run with a stack big enough for the interpreter's own
 * frames (see the call site). */
typedef struct {
    ActivityRunner *runner;
    int status;
} JavaRun;
static void *javaRunMain(void *p) {
    JavaRun *j = (JavaRun *)p;
    j->status = runJavaActivity(j->runner);
    return NULL;
}

int main(int argc, char **argv) {
    ActivityRunner runner;
    char libPath[4096];
    void *game, *onCreate, *onFrame = NULL;
    const char *entry = getenv("ANDROIDPAK_ENTRY");
#if ANDROIDRT_BIONIC_LOADER
    static char dataFiles[4096], dataExternal[4096], dataObb[4096];
    static char libDir[4096], dataRoot[3072], cacheDir[4096];
    static ApakManifest manifest;
    const char *data;
    const char *javaHelper = NULL;
    int gameActivity = 0, sdl2 = 0, sdl1 = 0, gameMaker = 0, godot = 0;
    int javaTier = 0;
#endif

#if ANDROIDRT_BIONIC_LOADER && defined(__linux__)
    crashReportInstall();
#endif

    /* Harmless on purpose: no environment, no files, no GPU — it only proves
     * that this binary starts here (the right CPU, a new enough glibc). */
    if (argc >= 2 && strcmp(argv[1], "--version") == 0) {
#if ANDROIDRT_BIONIC_LOADER
        printf("AndroidRT loader %s (%s, bionic loader)\n", ANDROIDRT_VERSION, RUNNER_CPU);
#else
        printf("AndroidRT loader %s (%s, platform loader)\n", ANDROIDRT_VERSION, RUNNER_CPU);
#endif
        return 0;
    }
#if ANDROIDRT_BIONIC_LOADER
    if (argc >= 3 && strcmp(argv[1], "--scan") == 0) return scanMain(argc, argv);
#endif
    apak_logInit();
    if (!entry || !*entry) entry = "ANativeActivity_onCreate";

    memset(&runner, 0, sizeof(runner));
    runner.apkPath = require_env("ANDROIDPAK_APK");
    runner.stagedRoot = require_env("ANDROIDPAK_STAGED");
    /* A Java-only APK has no native entry; the manifest says so and the DEX
     * interpreter runs its activity. Native titles still need it, checked
     * before the library is opened. */
    runner.mainLib = getenv("ANDROIDPAK_MAINLIB");
    if (!runner.mainLib) runner.mainLib = "";
    /* A Java profile has no native entry, but it may still carry libraries the
     * Java code loads and a Java SDL shell whose library exports SDL_main. The
     * helper stays separate from mainLib: it is only adopted when its symbols
     * say the native SDL start is the right one. */
    javaHelper = getenv("ANDROIDPAK_JAVA_HELPER");
    if (!javaHelper) javaHelper = "";

    if (getenv("ANDROIDPAK_DEBUG"))
        fprintf(stderr, "[androidrt] apk=%s staged=%s mainlib=%s\n", runner.apkPath, runner.stagedRoot,
                runner.mainLib);

    /* The game library lives at <staged>/<ANDROIDPAK_MAINLIB>. */
    snprintf(libPath, sizeof(libPath), "%s/%s", runner.stagedRoot, runner.mainLib);

#if ANDROIDRT_BIONIC_LOADER
    /* Saves must outlive the tmpfs stage, which JukaHub deletes after exit. */
    data = getenv("ANDROIDPAK_DATA");
    if (data && *data) {
        snprintf(dataRoot, sizeof dataRoot, "%s", data);
    } else {
        snprintf(dataRoot, sizeof dataRoot, "%s/data", runner.stagedRoot);
        fprintf(stderr, "[androidrt] warn: ANDROIDPAK_DATA not set — game data goes to %s and is lost when the stage is cleaned\n",
                dataRoot);
    }
    snprintf(dataFiles, sizeof dataFiles, "%s/files", dataRoot);
    snprintf(dataExternal, sizeof dataExternal, "%s/external", dataRoot);
    snprintf(dataObb, sizeof dataObb, "%s/obb", dataRoot);
    snprintf(cacheDir, sizeof cacheDir, "%s/cache", dataRoot);
    if (mkdirs(dataFiles) != 0 || mkdirs(dataExternal) != 0 || mkdirs(dataObb) != 0 || mkdirs(cacheDir) != 0)
        fprintf(stderr, "[androidrt] warn: cannot create the data directories under %s: %s\n", dataRoot,
                strerror(errno));
    installAssetArchive(runner.apkPath, dataFiles);
    installAssetTree(runner.apkPath, dataExternal);
    runner.internalDataPath = dataFiles;
    runner.externalDataPath = dataExternal;
    runner.obbPath = dataObb;
    if (!getenv("TMPDIR")) setenv("TMPDIR", cacheDir, 1);

    if (!apak_tlsSlotCheck())
        fprintf(stderr, "[androidrt] WARNING: the stack-guard TLS slot is not at tpidr_el0+0x28 — NDK code built "
                        "with -fstack-protector will abort; another __thread variable was linked before apak_tls\n");

    if (runner.mainLib[0]) {
        dirName(libPath, libDir, sizeof libDir);
    } else if (javaHelper[0]) {
        /* Java code's System.loadLibrary and the SDL probe both need the ABI
         * directory, not stage/lib. */
        snprintf(libPath, sizeof libPath, "%s/%s", runner.stagedRoot, javaHelper);
        dirName(libPath, libDir, sizeof libDir);
    } else {
        const char *abis = getenv("ANDROIDPAK_ABIS");
        if (abis && *abis) {
            size_t abiLen = strcspn(abis, ",");
            snprintf(libDir, sizeof libDir, "%s/lib/%.*s", runner.stagedRoot, (int)abiLen, abis);
        } else {
#if defined(__x86_64__)
            const char *abi = "x86_64";
#elif defined(__aarch64__)
            const char *abi = "arm64-v8a";
#elif defined(__i386__)
            const char *abi = "x86";
#elif defined(__arm__)
            const char *abi = "armeabi-v7a";
#else
            const char *abi = "";
#endif
            if (abi[0]) snprintf(libDir, sizeof libDir, "%s/lib/%s", runner.stagedRoot, abi);
            else snprintf(libDir, sizeof libDir, "%s/lib", runner.stagedRoot);
            if (abi[0] && access(libDir, F_OK) != 0)
                snprintf(libDir, sizeof libDir, "%s/lib", runner.stagedRoot);
        }
    }
    if (getenv("ANDROIDPAK_DEBUG"))
        fprintf(stderr, "[androidrt] java helper=%s libdir=%s\n", javaHelper, libDir);
    apak_compatInit();
    apak_ldSetArgs(argc, argv);
    /* Before the game loads: its EGL imports must bind to the present layer. */
    apak_presentInit();

    /* Vulkan: before the game loads, bind the device's libvulkan.so.1 as the
     * virtual "libvulkan.so" the game imports (src/vulkan.c). A game that ships
     * its own libvulkan.so still wins over the host (coreVirtual() leaves
     * libvulkan.so out of the always-virtual set). apak_vulkanPrepare also
     * defaults ANDROIDPAK_MISSING to zero when it binds a loader and the player
     * set no policy, so unknown Vulkan symbols answer 0/NULL instead of
     * trapping. The dispatch bridge (src/vulkanbridge.c) installs the
     * ProcAddr/CreateInstance/surface overrides after the binding: an Android
     * surface is a real headless one only in the host harness, and otherwise
     * refused by name — the EGLImage screen path is still PLAN Part B3. */
    apak_vulkanPrepare(1); /* 1: this is a game run, so default the policy */

    /* Configure the bionic loader only now: the Vulkan block above may have
     * changed the missing-symbol policy (it sets ANDROIDPAK_MISSING=zero when a
     * host libvulkan is bound), and apak_ldConfigure copies the policy. Doing
     * this before the block left every missing Vulkan import trapping while the
     * log said "zero" — the env var changed, the loader's copy did not. */
    apak_ldConfigure(libDir, missingPolicy());

    /* What the APK says about itself: package, launcher activity and its
     * superclass chain (classes*.dex), read straight from the APK. */
    {
        char err[256];
        ApakZip *apk = android_apkArchive();
        err[0] = '\0';
        if (apak_manifestLoad(runner.stagedRoot, apk, &manifest, err, sizeof err) != 0)
            fprintf(stderr, "[androidrt] manifest: %s — package and activity unknown\n", err[0] ? err : "unreadable");
        else
            fprintf(stderr, "[androidrt] manifest: %s %s, activity %s (minSdk %d, targetSdk %d)\n", manifest.package,
                    manifest.versionName, manifest.activity[0] ? manifest.activity : "?", manifest.minSdk,
                    manifest.targetSdk);
        if (!manifest.package[0] && getenv("ANDROIDPAK_PACKAGE"))
            snprintf(manifest.package, sizeof manifest.package, "%s", getenv("ANDROIDPAK_PACKAGE"));
        err[0] = '\0';
        g_dex = apk ? apak_dexIndexBuild(apk, err, sizeof err) : NULL;
        if (g_dex)
            fprintf(stderr, "[androidrt] dex: %zu classes in %zu file(s)\n", apak_dexCount(g_dex), apak_dexFiles(g_dex));
        else if (err[0])
            fprintf(stderr, "[androidrt] dex: %s\n", err);
        {
            int launchKind = manifestLaunchKind(&manifest);
            /* A Java-only profile can still be a shell over SDL the APK carries:
             * probe its helper before committing to the interpreter. If the
             * helper has no SDL entry, an SDLActivity subclass falls back to the
             * DEX interpreter instead of exiting for a main library it does not
             * have. */
            if (launchKind == 3 && !runner.mainLib[0] && javaHelper[0])
                launchKind = 2;
            if (launchKind == 2) {
                /* The DEX walk only sees the activity's superclass chain. A
                 * Java activity that is not an SDLActivity subclass can still
                 * be a shell around SDL the APK carries itself — Minetest's
                 * net.minetest.minetest.MainActivity with libluanti.so
                 * exporting SDL_main is that shape, and Meritous is the SDL 1.2
                 * version. Ask the library's own symbols BEFORE choosing the
                 * Java tier: a native shell must keep its native start, even
                 * when its Java class is runnable. */
                int hasSdlMain = 0, hasGodotMain = 0;
                if (runner.mainLib[0] || javaHelper[0]) {
                    void *probe = apak_ldOpen(libPath);
                    /* Two shapes of the same thing: SDL compiled as its own
                     * library exports SDL_main; SDL linked into the game's library
                     * (Minetest) exports SDL's Java bridge instead, and the app's
                     * own Java calls nativeRunMain. Either way the Java side is a
                     * shell this runtime can play. */
                    hasSdlMain = probe && (apak_ldSymSelf(probe, "SDL_main") != NULL ||
                                           apak_ldSymSelf(probe, "Java_org_libsdl_app_SDLActivity_nativeRunMain") != NULL);
                    /* Godot's Java shell calls the static natives on GodotLib;
                     * a library exporting them is a Godot engine AndroidRT can
                     * drive directly instead of interpreting the Java shell. */
                    hasGodotMain = probe && apak_ldSymSelf(probe, "Java_org_godotengine_godot_GodotLib_initialize") != NULL &&
                                   apak_ldSymSelf(probe, "Java_org_godotengine_godot_GodotLib_setup") != NULL &&
                                   apak_ldSymSelf(probe, "Java_org_godotengine_godot_GodotLib_step") != NULL;
                    if (hasSdlMain) {
                        if (!runner.mainLib[0]) runner.mainLib = javaHelper;
                        launchKind = APAK_LAUNCH_SDL2;
                    } else if (hasGodotMain) {
                        if (!runner.mainLib[0]) runner.mainLib = javaHelper;
                        launchKind = APAK_LAUNCH_GODOT;
                    } else {
                        launchKind = 2;
                    }
                }
                if (launchKind == 2) {
                    /* The interpreter is loaded only for a bytecode activity:
                     * a native title never pays for parsing method bodies. */
                    const char *javaOpt = getenv("ANDROIDPAK_JAVA");
                    int javaWanted = !(javaOpt && (strcmp(javaOpt, "off") == 0 || strcmp(javaOpt, "0") == 0));
                    apak_dexvmLoad(runner.apkPath);
                    if (javaWanted && apak_dexvmCanRun(manifest.activity)) {
                        javaTier = 1;
                        apak_jniUnknownClassesBecomePhantoms();
                        fprintf(stderr,
                                "[androidrt] %s: activity %s is Java bytecode — the DEX interpreter runs it "
                                "(Tier 2, experimental: a View tree it sets through setContentView(View) is drawn "
                                "by the software Canvas and presented in a window).\n",
                                manifest.package, manifest.activity);
                    } else {
                        fprintf(stderr,
                                "[androidrt] %s: activity %s is Java bytecode and the DEX interpreter cannot\n"
                                "[androidrt]   start it (the class is not in the APK's dex files, or\n"
                                "[androidrt]   ANDROIDPAK_JAVA=off). No native entry point was found either,\n"
                                "[androidrt]   so there is nothing to run.\n",
                                manifest.package, manifest.activity);
                        return 3;
                    }
                } else if (hasSdlMain) {
                    fprintf(stderr,
                            "[androidrt] %s: activity %s is Java bytecode, but %s exports SDL's own\n"
                            "[androidrt]   natives (nativeRunMain/SDL_main) — the APK carries SDL itself and\n"
                            "[androidrt]   its Java side only started it, so\n"
                            "[androidrt]   this runtime starts SDL_main through its own SDLActivity side\n"
                            "[androidrt]   instead of refusing the APK.\n",
                            manifest.package, manifest.activity, runner.mainLib);
                } else if (launchKind == APAK_LAUNCH_GODOT) {
                    fprintf(stderr,
                            "[androidrt] %s: activity %s is a Godot shell, and %s exports GodotLib's\n"
                            "[androidrt]   natives — this runtime plays the shell in C and drives the engine\n"
                            "[androidrt]   directly instead of interpreting the Java shell.\n",
                            manifest.package, manifest.activity, runner.mainLib);
                }
            }
            gameActivity = launchKind == 1;
            sdl2 = launchKind == 3;
            gameMaker = launchKind == APAK_LAUNCH_GAMEMAKER;
            godot = launchKind == APAK_LAUNCH_GODOT;
            /* GameMaker's Java class is not always visible through the APK's
             * superclass chain, but its native runner always carries these
             * natives. The library is the stronger fact. */
            if (!gameMaker && strstr(runner.mainLib, "libyoyo.so")) gameMaker = 1;
            if (sdl2)
                fprintf(stderr,
                        "[androidrt] %s: activity %s is an SDL game (a subclass of\n"
                        "[androidrt]   org.libsdl.app.SDLActivity) — its SDL_main starts through this\n"
                        "[androidrt]   runtime's own SDLActivity side, not Java.\n",
                        manifest.package, manifest.activity);
        }
        runner.finishOnPrimaryThreadExit =
            strcmp(manifest.package, "com.anathemasit.penguindash") == 0 ||
            (getenv("ANDROIDPAK_EXIT_ON_MAIN_THREAD") &&
             strcmp(getenv("ANDROIDPAK_EXIT_ON_MAIN_THREAD"), "1") == 0);
    }

    /* The Java environment exists before any game code runs: a library's
     * constructor may already look for its JavaVM. */
    if (apak_jniEnabled()) {
        ApakJniConfig jcfg;
        const ApakDevice *dev = apak_device();
        memset(&jcfg, 0, sizeof jcfg);
        jcfg.packageName = manifest.package;
        jcfg.enableOnBackInvoked = manifest.enableOnBackInvoked;
        jcfg.activityClass = manifest.activity;
        jcfg.versionName = manifest.versionName;
        jcfg.apkPath = runner.apkPath;
        jcfg.stagedRoot = runner.stagedRoot;
        jcfg.libDir = libDir;
        jcfg.dataRoot = dataRoot;
        jcfg.filesDir = dataFiles;
        jcfg.externalDir = dataExternal;
        jcfg.obbDir = dataObb;
        jcfg.cacheDir = cacheDir;
        jcfg.model = dev->model;
        jcfg.board = dev->board;
        apak_devicePanel(&jcfg.panelW, &jcfg.panelH);
        jcfg.dpi = apak_deviceDpi();
        jcfg.gameActivity = gameActivity;
        jcfg.assetManager = android_openAssetManager(runner.stagedRoot);
        jcfg.resolveSymbol = apak_ldSymBundled;
        jcfg.loadLibrary = javaLoadLibrary;
        snprintf(g_javaLibDir, sizeof g_javaLibDir, "%s", libDir);
        jcfg.classInApk = classInApk;
        jcfg.bindApkClasses = apak_dexvmBind;
        apak_jniAddPack(&apak_packMinecraft);
        apak_jniInit(&jcfg);
        if (gameActivity) apak_gameActivityDefine();
    }

    if (javaTier && !gameMaker) {
        int status;
        if (!apak_jniEnabled()) {
            fprintf(stderr, "[androidrt] %s is a Java activity, which needs the Java environment — "
                            "ANDROIDPAK_JNI=off cannot run it\n", manifest.package);
            return 3;
        }
        /* The Java tier's input path: the queue the evdev reader pushes into
         * and the frame pump drains. Native tiers create it in their glue. */
        android_inputQueueCreate();
#ifdef JUKAHUB_EVDEV
        {
            const char *inputOpt = getenv("ANDROIDPAK_INPUT");
            if (!inputOpt || strcmp(inputOpt, "off") != 0) android_inputStartEvdev(manifest.package);
        }
#endif
        /* The DEX interpreter's frames are C frames, so an activity whose
         * constructors nest thousands deep (Fossify's BaseConfig alone has
         * ~200 property flows, each a dozen frames) needs a stack the main
         * thread does not have. Android gives an app its own thread stack; this
         * runs the Java activity on a thread with one. */
        {
            pthread_t jt;
            pthread_attr_t attr;
            JavaRun jr;
            jr.runner = &runner;
            jr.status = 1;
            pthread_attr_init(&attr);
            if (pthread_attr_setstacksize(&attr, (size_t)256 << 20) != 0 ||
                pthread_create(&jt, &attr, javaRunMain, &jr) != 0)
                jr.status = runJavaActivity(&runner);
            else
                pthread_join(jt, NULL);
            pthread_attr_destroy(&attr);
            status = jr.status;
        }
        fprintf(stderr, "[androidrt] lifecycle: done, exit status %d\n", status);
        apak_dexvmReport();
        apak_jniReport();
        apak_prefsFlush();
        apak_dbFlush();
        apak_vkBridgeReport();
        apak_presentShutdown();
        fflush(stdout);
        fflush(stderr);
        _exit(status);
    }

    if (getenv("ANDROIDPAK_SCAN") && strcmp(getenv("ANDROIDPAK_SCAN"), "0") != 0) {
        int missing = apak_ldScan(libPath);
        if (missing < 0) fprintf(stderr, "[androidrt] could not load %s: %s\n", libPath, apak_ldLastError());
        return missing < 0 ? 2 : missing ? 2 : 0;
    }

    if (!runner.mainLib[0]) {
        fprintf(stderr, "[androidrt] %s has no native main library and its activity is not Java bytecode — "
                        "there is nothing to start\n", manifest.package[0] ? manifest.package : "this APK");
        return 3;
    }
    game = apak_ldOpen(libPath);
    if (!game) {
        fprintf(stderr, "[androidrt] could not load %s: %s\n", libPath, apak_ldLastError());
        return 2;
    }
    if (sdl2 && !apak_ldSymSelf(game, "SDL_main")) {
        /* Split SDL2 APKs keep the Java glue in libSDL2.so and the game entry
         * (SDL_main) in another library, often libmain.so. AndroidPak hands
         * the largest library, which can be the glue. nativeRunMain opens the
         * library it is given and looks for SDL_main there, so use the staged
         * library that exports SDL_main (its NEEDED list loads the glue). */
        char entryLib[4096];
        if (apak_ldFindExporter("SDL_main", entryLib, sizeof entryLib) && strcmp(entryLib, libPath) != 0) {
            void *entryGame = apak_ldOpen(entryLib);
            if (entryGame && apak_ldSymSelf(entryGame, "SDL_main")) {
                static char sdlMainName[256];
                const char *slash = strrchr(entryLib, '/');
                snprintf(sdlMainName, sizeof sdlMainName, "%s", slash ? slash + 1 : entryLib);
                fprintf(stderr, "[androidrt] %s has no SDL_main; %s does — using it as the SDL entry library\n",
                        runner.mainLib, sdlMainName);
                game = entryGame;
                snprintf(libPath, sizeof libPath, "%s", entryLib);
                runner.mainLib = sdlMainName;
            }
        }
    }
    if (godot) {
        int status;
        fprintf(stderr, "[androidrt] %s: activity %s is Godot — driving libgodot_android.so's "
                        "GodotLib natives through this runtime's Java and EGL layers.\n",
                manifest.package, manifest.activity);
#ifdef JUKAHUB_EVDEV
        {
            const char *inputOpt = getenv("ANDROIDPAK_INPUT");
            if (!inputOpt || strcmp(inputOpt, "off") != 0) android_inputStartEvdev(manifest.package);
        }
#endif
        if (apak_jniEnabled()) apak_ldForEachInitOrder(game, callOnLoad, NULL);
        runner.running = 1;
        status = runGodotActivity(&runner, libPath);
        fprintf(stderr, "[androidrt] lifecycle: done, exit status %d\n", status);
        apak_jniReport();
        apak_prefsFlush();
        apak_dbFlush();
        apak_vkBridgeReport();
        apak_presentShutdown();
        fflush(stdout);
        fflush(stderr);
        _exit(status);
    }
    if (gameMaker) {
        int status;
        fprintf(stderr, "[androidrt] %s: activity %s is GameMaker — driving libyoyo.so's "
                        "RunnerJNILib natives through this runtime's Java and SDL layers.\n",
                manifest.package, manifest.activity);
#ifdef JUKAHUB_EVDEV
        {
            const char *inputOpt = getenv("ANDROIDPAK_INPUT");
            if (!inputOpt || strcmp(inputOpt, "off") != 0) android_inputStartEvdev(manifest.package);
        }
#endif
        /* libyoyo registers its RunnerJNILib natives in JNI_OnLoad. Call it
         * before Startup, as System.loadLibrary would have. */
        if (apak_jniEnabled()) apak_ldForEachInitOrder(game, callOnLoad, NULL);
        runner.running = 1;
        status = runGameMakerActivity(&runner, libPath);
        fprintf(stderr, "[androidrt] lifecycle: done, exit status %d\n", status);
        apak_jniReport();
        apak_prefsFlush();
        apak_dbFlush();
        apak_vkBridgeReport();
        apak_presentShutdown();
        fflush(stdout);
        fflush(stderr);
        _exit(status);
    }
    if (sdl2) {
        /* SDL 1.2's Java SDLActivity calls nativeInit(String), implemented by
         * the APK's libsdl_main.so; SDL2's calls nativeSetupJNI/nativeRunMain.
         * The libraries say which one this APK carries, and a Java shell's
         * native entry (SDL_main) is the same in both. */
        char sdlOther[4096];
        int hasSetup = apak_ldFindExporter("Java_org_libsdl_app_SDLActivity_nativeSetupJNI",
                                           sdlOther, sizeof sdlOther);
        int hasInit = apak_ldFindExporter("Java_org_libsdl_app_SDLActivity_nativeInit",
                                          sdlOther, sizeof sdlOther);
        if (hasInit && !hasSetup) {
            /* In a real SDL 1.2 APK the game library does not link
             * libsdl_main.so; Java's System.loadLibrary loads that second
             * library, and it depends on the game library (Meritous:
             * libsdl_main.so NEEDs libapplication.so). Load it here and run its
             * JNI_OnLoad, or nativeInit would not be reachable and SDL would
             * start without its JavaVM. The path is what apak_ldFindExporter
             * just found. */
            void *glue = apak_ldOpen(sdlOther);
            if (!glue) {
                fprintf(stderr, "[androidrt] %s: %s exports nativeInit but could not be loaded: %s\n",
                        manifest.package, sdlOther, apak_ldLastError());
                return 3;
            }
            sdl1 = 1;
            if (apak_jniEnabled()) apak_ldForEachInitOrder(glue, callOnLoad, NULL);
            fprintf(stderr, "[androidrt] %s: activity %s is SDL 1.2 — its library exports\n"
                            "[androidrt]   nativeInit, not SDL2's nativeSetupJNI; loading %s and\n"
                            "[androidrt]   starting through libsdl_main's Java entry instead of refusing it.\n",
                    manifest.package, manifest.activity, sdlOther);
        }
    }
    if (sdl1 || sdl2) {
        const char *func = apak_ldSymSelf(game, "SDL_main") ? "SDL_main" : "main";
        int status;
        /* System.loadLibrary's half, which SDLActivity's Java does before
         * nativeSetupJNI: SDL's JNI_OnLoad is what remembers the JavaVM its
         * Java-facing calls attach to. */
        if (apak_jniEnabled()) apak_ldForEachInitOrder(game, callOnLoad, NULL);
        if (sdl1)
            fprintf(stderr, "[androidrt] lifecycle: SDL 1.2 game, starting nativeInit from %s\n",
                    runner.mainLib);
        else
            fprintf(stderr, "[androidrt] lifecycle: SDL2 game, starting %s from %s\n", func, runner.mainLib);
#ifdef JUKAHUB_EVDEV
        {
            const char *inputOpt = getenv("ANDROIDPAK_INPUT");
            if (!inputOpt || strcmp(inputOpt, "off") != 0) android_inputStartEvdev(manifest.package);
        }
#endif
        runner.running = 1;
        status = sdl1 ? runSdl1Activity(&runner, libPath) : runSdl2Activity(&runner, libPath, func);
        fprintf(stderr, "[androidrt] lifecycle: done, exit status %d\n", status);
        apak_jniReport();
        apak_prefsFlush();
        apak_dbFlush();
        apak_vkBridgeReport();
        apak_presentShutdown();
        fflush(stdout);
        fflush(stderr);
        _exit(status);
    }
    onCreate = apak_ldSymSelf(game, entry);
    /* Named steps under ANDROIDPAK_DEBUG: which of them a title stops in is the
     * difference between "no native entry" (a clean refusal below) and a
     * library whose own code never returns. */
    if (getenv("ANDROIDPAK_DEBUG"))
        fprintf(stderr, "[androidrt] entry: %s -> %s\n", entry, onCreate ? "found" : "absent");
    if (!onCreate && !gameActivity &&
        apak_ldSymBundled("Java_com_google_androidgamesdk_GameActivity_initializeNativeCode")) {
        /* No manifest said so, but the library carries GameActivity's glue:
         * that is the entry, not some other library's NativeActivity. */
        gameActivity = 1;
        if (apak_jniEnabled()) apak_gameActivityDefine();
    }
    /* Some GameActivity games export GameActivity_onCreate rather than the
     * full glue's initializeNativeCode. AndroidRT's main library may not export
     * it, but another staged library can (apkstore_scan.go's entry needles search
     * all of them for it). Search the other staged libraries for it, and if one
     * exports it, load that library as the entry. */
    if (!onCreate && !gameActivity && strcmp(entry, "ANativeActivity_onCreate") == 0) {
        static const char *const gameActivityOnCreateNeedles[] = {
            "GameActivity_onCreate",
            "Java_com_google_androidgamesdk_GameActivity_initializeNativeCode",
            NULL
        };
        char other[4096];
        const char *needle;
        for (needle = gameActivityOnCreateNeedles[0]; needle; needle = gameActivityOnCreateNeedles[1]) {
            /* apak_ldFindExporter searches the other loaded libraries for an export
             * of `needle`; skip the main library itself (already tried above). */
            if (apak_ldFindExporter(needle, other, sizeof other) && strcmp(other, runner.mainLib) != 0) {
                fprintf(stderr, "[androidrt] %s exports no %s; %s exports %s — loading it as the entry library\n",
                        runner.mainLib, entry, other, needle);
                game = apak_ldOpen(other);
                onCreate = game ? apak_ldSymSelf(game, entry) : NULL;
                if (onCreate) break;
            }
        }
    }
    if (!onCreate && !gameActivity) {
        char other[4096];
        if (getenv("ANDROIDPAK_DEBUG"))
            fprintf(stderr, "[androidrt] entry: scanning the staged libraries for %s\n", entry);
        if (apak_ldFindExporter(entry, other, sizeof other) && strcmp(other, libPath) != 0) {
            fprintf(stderr, "[androidrt] %s exports no %s; %s does — loading it as the entry library\n",
                    runner.mainLib, entry, other);
            game = apak_ldOpen(other);
            onCreate = game ? apak_ldSymSelf(game, entry) : NULL;
        }
    }
    if (game) onFrame = apak_ldSymSelf(game, "ANativeActivity_onFrame");
    /* What System.loadLibrary would have done before the activity starts:
     * every library's JNI_OnLoad, dependencies first. GameActivity games
     * register their natives here. */
    if (game && apak_jniEnabled()) apak_ldForEachInitOrder(game, callOnLoad, NULL);
#else
    /* Legacy path (Windows smoke builds): the platform loader. */
    {
        const char *shimDir = getenv("ANDROIDPAK_SHIMS");
        (void)shimDir;
    }
    game = rt_dlopen(libPath, 1);
    if (!game) {
        const char *err = rt_dlerror();
        fprintf(stderr, "[androidrt] could not load %s: %s\n", libPath, err ? err : "unknown dlerror");
        return 2;
    }
    onCreate = rt_dlsym(game, entry);
    onFrame = rt_dlsym(game, "ANativeActivity_onFrame");
#endif

#if ANDROIDRT_BIONIC_LOADER
    if (!onCreate && gameActivity) {
        int status;
        if (!apak_jniEnabled()) {
            fprintf(stderr, "[androidrt] %s is a GameActivity game, which needs the Java environment — "
                            "ANDROIDPAK_JNI=off cannot run it\n", runner.mainLib);
            return 3;
        }
#ifdef JUKAHUB_EVDEV
        {
            const char *inputOpt = getenv("ANDROIDPAK_INPUT");
            if (!inputOpt || strcmp(inputOpt, "off") != 0) android_inputStartEvdev(manifest.package);
        }
#endif
        runner.running = 1;
        status = runGameActivity(&runner);
        fprintf(stderr, "[androidrt] lifecycle: done, exit status %d\n", status);
        apak_jniReport();
        apak_prefsFlush();
        apak_dbFlush();
        apak_vkBridgeReport();
        apak_presentShutdown();
        fflush(stdout);
        fflush(stderr);
        _exit(status);
    }
#endif
    if (!onCreate) {
        fprintf(stderr,
                "[androidrt] %s exports no %s\n"
                "[androidrt] hint: a library without it is a JNI library for dex code, not a NativeActivity "
                "entry — out of Tier 1 scope\n",
                libPath, entry);
        return 3;
    }

#ifdef JUKAHUB_EVDEV
    /* Controller input: the evdev reader (evdev.c) starts once the game is
     * loaded, so events never arrive into an uncreated queue. OFF via
     * ANDROIDPAK_INPUT=off. */
    {
        const char *inputOpt = getenv("ANDROIDPAK_INPUT");
        if (!inputOpt || strcmp(inputOpt, "off") != 0) android_inputStartEvdev(manifest.package);
        else fprintf(stderr, "[androidrt] input: reader disabled by ANDROIDPAK_INPUT=off\n");
    }
#endif

    runner.running = 1;
    runOneActivity(&runner, onCreate, onFrame);
    fprintf(stderr, "[androidrt] lifecycle: done, exit status %d\n", runner.exitCode);
#if ANDROIDRT_BIONIC_LOADER
    apak_jniReport();
    apak_prefsFlush();
    apak_dbFlush();
    apak_vkBridgeReport();
    apak_presentShutdown();
    fflush(stdout);
    fflush(stderr);
    _exit(runner.exitCode);
#else
    return runner.exitCode;
#endif
}
