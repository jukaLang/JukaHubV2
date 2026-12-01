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
#include <sys/stat.h>
#if !defined(_WIN32)
#include <unistd.h>
#endif
#if defined(__linux__)
#include <signal.h>
#include <ucontext.h>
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
 * that before starting SDL). A runtime that executes no Java still has to
 * perform that install step, or the engine starts with no fonts, shaders or
 * builtin Lua. The rule is by shape — any assets.zip under assets/ — never by
 * package. The archive is unpacked once; a marker in the destination keeps the
 * next launch from rewriting megabytes of data. */
/* SDL's Android Java glue (libsdl-android's SDLActivity, and the Java of titles
 * that use it: SRB2's SRB2Game, Cataclysm's MainActivity) copies the APK's
 * whole assets/ tree into the app's external files directory on first launch,
 * because their native code opens those files by path. A runtime that runs no
 * Java still has to perform that copy, or the engine starts and reports its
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
        snprintf(dir, sizeof dir, "%s", path);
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
            snprintf(path, sizeof path, "%s/%s", dest, e->name);
            if (mkdirs(path) != 0) return -1;
            continue;
        }
        if (snprintf(path, sizeof path, "%s/%s", dest, e->name) >= (int)sizeof path) continue;
        snprintf(dir, sizeof dir, "%s", path);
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
 * rule and its test): 1 GameActivity, 2 Java-only — bytecode we cannot run, 0
 * NativeActivity or an unreadable chain. The lookup goes through the APK's own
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
    char pcDesc[320] = "(unknown)", lrDesc[320] = "(unknown)", line[900];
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
    n = snprintf(line, sizeof line,
                 "[androidrt] crash: signal %d at pc 0x%llx (%s), lr 0x%llx (%s), fault address %p\n", sig,
                 (unsigned long long)pc, pcDesc, (unsigned long long)lr, lrDesc, si ? si->si_addr : NULL);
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
    int gameActivity = 0, sdl2 = 0, sdl1 = 0;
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
    runner.mainLib = require_env("ANDROIDPAK_MAINLIB");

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

    dirName(libPath, libDir, sizeof libDir);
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
            if (launchKind == 2) {
                /* The DEX walk only sees the activity's superclass chain. A
                 * Java activity that is not an SDLActivity subclass can still
                 * be a shell around SDL2 the APK carries itself — Minetest's
                 * net.minetest.minetest.MainActivity with libluanti.so
                 * exporting SDL_main is that shape. Ask the library's own
                 * symbols before refusing, the same way the SDL2 driver asks
                 * it for SDL_main once the APK is classified. */
                void *probe = apak_ldOpen(libPath);
                /* Two shapes of the same thing: SDL compiled as its own
                 * library exports SDL_main; SDL linked into the game's library
                 * (Minetest) exports SDL's Java bridge instead, and the app's
                 * own Java calls nativeRunMain. Either way the Java side is a
                 * shell this runtime can play. */
                int hasSdlMain = probe && (apak_ldSymSelf(probe, "SDL_main") != NULL ||
                                           apak_ldSymSelf(probe, "Java_org_libsdl_app_SDLActivity_nativeRunMain") != NULL);
                launchKind = apak_launchKindResolve(launchKind, hasSdlMain);
                if (launchKind == 2) {
                fprintf(stderr,
                        "[androidrt] %s: activity %s is Java bytecode, not a NativeActivity or\n"
                        "[androidrt]   GameActivity — its native library exports no entry point and this\n"
                        "[androidrt]   runtime executes no bytecode, so there is nothing to start.\n"
                        "[androidrt]   refusing by name instead of idling: out of Tier 1 scope.\n",
                        manifest.package, manifest.activity);
                return 3;
                }
                if (hasSdlMain)
                    fprintf(stderr,
                            "[androidrt] %s: activity %s is Java bytecode, but %s exports SDL's own\n"
                            "[androidrt]   natives (nativeRunMain/SDL_main) — the APK carries SDL itself and\n"
                            "[androidrt]   its Java side only started it, so\n"
                            "[androidrt]   this runtime starts SDL_main through its own SDLActivity side\n"
                            "[androidrt]   instead of refusing the APK.\n",
                            manifest.package, manifest.activity, runner.mainLib);
            }
            gameActivity = launchKind == 1;
            sdl2 = launchKind == 3;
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
        jcfg.classInApk = classInApk;
        apak_jniAddPack(&apak_packMinecraft);
        apak_jniInit(&jcfg);
        if (gameActivity) apak_gameActivityDefine();
    }

    if (getenv("ANDROIDPAK_SCAN") && strcmp(getenv("ANDROIDPAK_SCAN"), "0") != 0) {
        int missing = apak_ldScan(libPath);
        if (missing < 0) fprintf(stderr, "[androidrt] could not load %s: %s\n", libPath, apak_ldLastError());
        return missing < 0 ? 2 : missing ? 2 : 0;
    }

    game = apak_ldOpen(libPath);
    if (!game) {
        fprintf(stderr, "[androidrt] could not load %s: %s\n", libPath, apak_ldLastError());
        return 2;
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
    apak_vkBridgeReport();
    apak_presentShutdown();
    fflush(stdout);
    fflush(stderr);
    _exit(runner.exitCode);
#else
    return runner.exitCode;
#endif
}
