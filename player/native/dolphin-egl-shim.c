/*
 * JukaHub: EGL for Dolphin Rt:Core on the stock TrimUI (PowerVR GE8300)
 * firmware.
 *
 * The Knulli Scarab build of Dolphin uses its NoGUI fbdev platform, which calls
 * EGL directly with a null native window. On the stock PowerVR firmware raw
 * EGL contexts draw to a black panel; only the firmware SDL2's "mali" fbdev
 * video driver gets a picture on screen, and its eglGetProcAddress also omits
 * core GLES entry points. So JukaHub installs this file as runtime/lib/libEGL.so.1:
 *
 *   - Dolphin's DT_NEEDED libEGL.so.1 loads it instead of the firmware's EGL;
 *   - eglGetDisplay / eglInitialize bring up the firmware SDL2 video driver;
 *   - eglCreateContext / eglCreateWindowSurface hand Dolphin SDL's own context
 *     and window surface, and eglMakeCurrent / eglSwapBuffers drive SDL;
 *   - a second (shared) context, used only by Dolphin's shader compiler
 *     worker, is a real context on a small raw fbdev window surface;
 *   - eglGetProcAddress keeps the vendor's answer and fills missing gl*
 *     symbols from the firmware's libGLESv2;
 *   - every other EGL call is forwarded to the firmware's real libEGL.
 *
 * When SDL2 is missing or its video driver does not start (Knulli / a DRM
 * firmware), the calls pass straight through to the real EGL exactly as
 * before, so the same install still works there.
 *
 * Build (player/native/dolphin-rtcore-pack.sh):
 *   cc -shared -fPIC -O2 -Wall -Wextra -Wl,-z,defs -Wl,-soname,libEGL.so.1 \
 *      -o runtime/lib/libEGL.so.1 dolphin-egl-shim.c -ldl -pthread
 */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

/* ── EGL ABI (no EGL headers are needed in the ARM64 build image) ──────── */
typedef int32_t EGLint;
typedef unsigned int EGLBoolean;
typedef unsigned int EGLenum;
typedef void *EGLDisplay;
typedef void *EGLConfig;
typedef void *EGLSurface;
typedef void *EGLContext;
typedef intptr_t EGLAttrib;

#define EGL_FALSE 0
#define EGL_TRUE 1
#define EGL_DEFAULT_DISPLAY ((void *)0)
#define EGL_NO_DISPLAY ((EGLDisplay)0)
#define EGL_NO_SURFACE ((EGLSurface)0)
#define EGL_NO_CONTEXT ((EGLContext)0)
#define EGL_SUCCESS 0x3000
#define EGL_NOT_INITIALIZED 0x3001
#define EGL_BAD_NATIVE_WINDOW 0x300B
#define EGL_ALPHA_SIZE 0x3021
#define EGL_BLUE_SIZE 0x3022
#define EGL_GREEN_SIZE 0x3023
#define EGL_RED_SIZE 0x3024
#define EGL_DEPTH_SIZE 0x3025
#define EGL_STENCIL_SIZE 0x3026
#define EGL_SAMPLES 0x3031
#define EGL_SAMPLE_BUFFERS 0x3032
#define EGL_RENDERABLE_TYPE 0x3040
#define EGL_OPENGL_ES3_BIT_KHR 0x0040
#define EGL_DRAW 0x3059
#define EGL_READ 0x305A
#define EGL_CONTEXT_CLIENT_VERSION 0x3098
#define EGL_NONE 0x3038

/* SDL2 ABI slice (the stock firmware's libSDL2-2.0.so.0 is dlopen'ed) */
typedef struct SdlWindow SdlWindow;
typedef void *SdlGLContext;
typedef int (*PFN_SDL_InitSubSystem)(uint32_t);
typedef void (*PFN_SDL_QuitSubSystem)(uint32_t);
typedef const char *(*PFN_SDL_GetError)(void);
typedef const char *(*PFN_SDL_GetCurrentVideoDriver)(void);
typedef int (*PFN_SDL_GL_LoadLibrary)(const char *);
typedef int (*PFN_SDL_GL_SetAttribute)(int, int);
typedef SdlWindow *(*PFN_SDL_CreateWindow)(const char *, int, int, int, int, uint32_t);
typedef void (*PFN_SDL_DestroyWindow)(SdlWindow *);
typedef SdlGLContext (*PFN_SDL_GL_CreateContext)(SdlWindow *);
typedef int (*PFN_SDL_GL_MakeCurrent)(SdlWindow *, SdlGLContext);
typedef void (*PFN_SDL_GL_SwapWindow)(SdlWindow *);
typedef void (*PFN_SDL_GL_DeleteContext)(SdlGLContext);
typedef int (*PFN_SDL_GL_SetSwapInterval)(int);
typedef SdlWindow *(*PFN_SDL_GL_GetCurrentWindow)(void);

#define SDL_INIT_VIDEO 0x00000020u
#define SDL_WINDOW_FULLSCREEN_DESKTOP 0x00001001u
#define SDL_WINDOW_OPENGL 0x00000002u
#define SDL_WINDOW_SHOWN 0x00000004u
#define SDL_WINDOWPOS_UNDEFINED 0x1FFF0000
#define SDL_GL_RED_SIZE 0
#define SDL_GL_GREEN_SIZE 1
#define SDL_GL_BLUE_SIZE 2
#define SDL_GL_ALPHA_SIZE 3
#define SDL_GL_DOUBLEBUFFER 5
#define SDL_GL_DEPTH_SIZE 6
#define SDL_GL_STENCIL_SIZE 7
#define SDL_GL_MULTISAMPLEBUFFERS 13
#define SDL_GL_MULTISAMPLESAMPLES 14
#define SDL_GL_CONTEXT_MAJOR_VERSION 17
#define SDL_GL_CONTEXT_MINOR_VERSION 18
#define SDL_GL_CONTEXT_PROFILE_MASK 21
#define SDL_GL_CONTEXT_PROFILE_ES 0x0004

/* ── The real firmware EGL, resolved lazily with dlopen/dlsym ──────────── */
typedef void *(*PFN_eglGetDisplay)(void *);
typedef EGLBoolean (*PFN_eglInitialize)(EGLDisplay, EGLint *, EGLint *);
typedef EGLBoolean (*PFN_eglTerminate)(EGLDisplay);
typedef const char *(*PFN_eglQueryString)(EGLDisplay, EGLint);
typedef EGLBoolean (*PFN_eglChooseConfig)(EGLDisplay, const EGLint *, EGLConfig *, EGLint, EGLint *);
typedef EGLBoolean (*PFN_eglGetConfigAttrib)(EGLDisplay, EGLConfig, EGLint, EGLint *);
typedef EGLSurface (*PFN_eglCreateWindowSurface)(EGLDisplay, EGLConfig, void *, const EGLint *);
typedef EGLSurface (*PFN_eglCreatePbufferSurface)(EGLDisplay, EGLConfig, const EGLint *);
typedef EGLBoolean (*PFN_eglDestroySurface)(EGLDisplay, EGLSurface);
typedef EGLContext (*PFN_eglCreateContext)(EGLDisplay, EGLConfig, EGLContext, const EGLint *);
typedef EGLBoolean (*PFN_eglDestroyContext)(EGLDisplay, EGLContext);
typedef EGLBoolean (*PFN_eglMakeCurrent)(EGLDisplay, EGLSurface, EGLSurface, EGLContext);
typedef EGLContext (*PFN_eglGetCurrentContext)(void);
typedef EGLDisplay (*PFN_eglGetCurrentDisplay)(void);
typedef EGLSurface (*PFN_eglGetCurrentSurface)(EGLint);
typedef EGLBoolean (*PFN_eglSwapBuffers)(EGLDisplay, EGLSurface);
typedef EGLBoolean (*PFN_eglSwapInterval)(EGLDisplay, EGLint);
typedef EGLBoolean (*PFN_eglBindAPI)(EGLenum);
typedef EGLint (*PFN_eglGetError)(void);
typedef void *(*PFN_eglGetProcAddress)(const char *);
typedef EGLBoolean (*PFN_eglQuerySurface)(EGLDisplay, EGLSurface, EGLint, EGLint *);
typedef EGLBoolean (*PFN_eglReleaseThread)(void);

static struct {
    void *handle;
    char path[320];
    PFN_eglGetDisplay GetDisplay;
    PFN_eglInitialize Initialize;
    PFN_eglTerminate Terminate;
    PFN_eglQueryString QueryString;
    PFN_eglChooseConfig ChooseConfig;
    PFN_eglGetConfigAttrib GetConfigAttrib;
    PFN_eglCreateWindowSurface CreateWindowSurface;
    PFN_eglCreatePbufferSurface CreatePbufferSurface;
    PFN_eglDestroySurface DestroySurface;
    PFN_eglCreateContext CreateContext;
    PFN_eglDestroyContext DestroyContext;
    PFN_eglMakeCurrent MakeCurrent;
    PFN_eglGetCurrentContext GetCurrentContext;
    PFN_eglGetCurrentDisplay GetCurrentDisplay;
    PFN_eglGetCurrentSurface GetCurrentSurface;
    PFN_eglSwapBuffers SwapBuffers;
    PFN_eglSwapInterval SwapInterval;
    PFN_eglBindAPI BindAPI;
    PFN_eglGetError GetError;
    PFN_eglGetProcAddress GetProcAddress;
    PFN_eglQuerySurface QuerySurface;
    PFN_eglReleaseThread ReleaseThread;
} R;

/* ── SDL state ────────────────────────────────────────────────────────── */
static struct {
    void *lib;
    char why[256];
    PFN_SDL_InitSubSystem InitSubSystem;
    PFN_SDL_QuitSubSystem QuitSubSystem;
    PFN_SDL_GetError GetError;
    PFN_SDL_GetCurrentVideoDriver GetCurrentVideoDriver;
    PFN_SDL_GL_LoadLibrary GL_LoadLibrary;
    PFN_SDL_GL_SetAttribute GL_SetAttribute;
    PFN_SDL_CreateWindow CreateWindow;
    PFN_SDL_DestroyWindow DestroyWindow;
    PFN_SDL_GL_CreateContext GL_CreateContext;
    PFN_SDL_GL_MakeCurrent GL_MakeCurrent;
    PFN_SDL_GL_SwapWindow GL_SwapWindow;
    PFN_SDL_GL_DeleteContext GL_DeleteContext;
    PFN_SDL_GL_SetSwapInterval GL_SetSwapInterval;
    PFN_SDL_GL_GetCurrentWindow GL_GetCurrentWindow;
} S;

static pthread_mutex_t g_lock = PTHREAD_RECURSIVE_MUTEX_INITIALIZER_NP;
static int g_real_tried, g_real_ok;
static int g_sdl_tried, g_sdl_ok;      /* SDL video subsystem started */
static int g_sdl_window_failed;
static __thread int g_in_sdl;           /* TLS: a call made by SDL itself */
static SdlWindow *g_sdl_window;
static SdlGLContext g_sdl_glctx;
static EGLDisplay g_dpy;
static EGLDisplay g_sdl_dpy;
static EGLSurface g_sdl_surf;
static EGLContext g_sdl_ctx;
static int g_sdl_ctx_given;
static EGLContext g_shared_ctx;
static EGLSurface g_shared_surf;
/* Set on the thread that made a shared (non-SDL) context: that thread's next
   eglCreateWindowSurface is its raw fbdev surface. Per thread, as AndroidRT's
   SDL backend learned: a flag shared by all threads could hand the raw
   surface (plain EGL, black on stock firmware) to another thread's window. */
static __thread int tls_next_surface_shared;
static void *g_gles_lib;
static int g_gles_tried;
static __thread int tls_sdl_current;

struct fbdev_window {
    uint16_t width;
    uint16_t height;
} __attribute__((packed));

static void log_why(const char *what) {
    fprintf(stderr, "[jukahub-dolphin-egl] %s\n", what);
    fflush(stderr);
}

static const char *sdl_error(void) {
    const char *e = S.GetError ? S.GetError() : NULL;
    return e && *e ? e : "no SDL error text";
}

static int readable(const char *p) {
    return p && *p && access(p, R_OK) == 0;
}

/* Pick a GLES library beside the chosen EGL, like AndroidRT's stock path:
   the firmware ships unversioned libGLESv2.so, a driver package versioned. */
static int gles_beside(const char *egl, char *out, size_t cap) {
    const char *slash = strrchr(egl, '/');
    char dir[256];
    int versioned = 1, pass;
    size_t dlen;
    if (!slash) return 0;
    dlen = (size_t)(slash - egl);
    if (dlen >= sizeof dir) return 0;
    memcpy(dir, egl, dlen);
    dir[dlen] = '\0';
    versioned = strstr(slash + 1, ".so.") != NULL;
    for (pass = 0; pass < 2; pass++) {
        int want_versioned = pass == 0 ? versioned : !versioned;
        int n = snprintf(out, cap, "%s/libGLESv2.so%s", dir, want_versioned ? ".2" : "");
        if (n > 0 && (size_t)n < cap && readable(out)) return 1;
    }
    return 0;
}

/* SDL reads these from the environment, and older SDL2 releases only there.
   They are set when the shim loads, before Dolphin has created any thread: a
   setenv racing another thread's getenv is not safe (androidrt eglpresent.c).
   Existing values win (the JukaHub launcher sets the same on the stock
   firmware). */
__attribute__((constructor)) static void dolphin_egl_env_defaults(void) {
    static const char *const egls[] = {
        "/usr/lib/libEGL.so.1", "/usr/lib/libEGL.so", "/usr/trimui/lib/libEGL.so",
        "/usr/lib/aarch64-linux-gnu/libEGL.so.1", "/lib/aarch64-linux-gnu/libEGL.so.1",
        "/usr/lib64/libEGL.so.1", "/lib64/libEGL.so.1", NULL,
    };
    char gles[320];
    const char *egl = NULL;
    size_t i;
    for (i = 0; egls[i]; i++) {
        if (readable(egls[i])) {
            egl = egls[i];
            break;
        }
    }
    if (!egl) return;
    setenv("SDL_VIDEO_EGL_DRIVER", egl, 0);
    if (gles_beside(egl, gles, sizeof gles)) setenv("SDL_VIDEO_GL_DRIVER", gles, 0);
    setenv("SDL_NO_SIGNAL_HANDLERS", "1", 0);
    setenv("SDL_INPUT_LINUX_KEEP_KBD", "1", 0);
}

static void resolve_real_locked(void) {
    static const char *const paths[] = {
        "/usr/lib/libEGL.so.1", "/usr/lib/libEGL.so", "/usr/trimui/lib/libEGL.so",
        "/usr/lib/aarch64-linux-gnu/libEGL.so.1", "/lib/aarch64-linux-gnu/libEGL.so.1",
        "/usr/lib64/libEGL.so.1", "/lib64/libEGL.so.1", NULL,
    };
    size_t i;
    if (g_real_tried) return;
    g_real_tried = 1;
    for (i = 0; paths[i]; i++) {
        R.handle = dlopen(paths[i], RTLD_NOW | RTLD_LOCAL);
        if (R.handle) {
            snprintf(R.path, sizeof R.path, "%s", paths[i]);
            break;
        }
    }
    if (!R.handle) {
        fprintf(stderr, "[jukahub-dolphin-egl] no firmware EGL found: %s\n", dlerror());
        return;
    }
#define RESOLVE(field, name, required)                                                    \
    do {                                                                                  \
        *(void **)&R.field = dlsym(R.handle, #name);                                      \
        if ((required) && !R.field) {                                                     \
            fprintf(stderr, "[jukahub-dolphin-egl] %s lacks %s\n", R.path, #name);        \
            g_real_ok = 0;                                                                \
            return;                                                                       \
        }                                                                                 \
    } while (0)
    g_real_ok = 1;
    RESOLVE(GetDisplay, eglGetDisplay, 1);
    RESOLVE(Initialize, eglInitialize, 1);
    RESOLVE(Terminate, eglTerminate, 1);
    RESOLVE(QueryString, eglQueryString, 1);
    RESOLVE(ChooseConfig, eglChooseConfig, 1);
    RESOLVE(GetConfigAttrib, eglGetConfigAttrib, 1);
    RESOLVE(CreateWindowSurface, eglCreateWindowSurface, 1);
    RESOLVE(CreatePbufferSurface, eglCreatePbufferSurface, 0);
    RESOLVE(DestroySurface, eglDestroySurface, 1);
    RESOLVE(CreateContext, eglCreateContext, 1);
    RESOLVE(DestroyContext, eglDestroyContext, 1);
    RESOLVE(MakeCurrent, eglMakeCurrent, 1);
    RESOLVE(GetCurrentContext, eglGetCurrentContext, 1);
    RESOLVE(GetCurrentDisplay, eglGetCurrentDisplay, 0);
    RESOLVE(GetCurrentSurface, eglGetCurrentSurface, 1);
    RESOLVE(SwapBuffers, eglSwapBuffers, 1);
    RESOLVE(SwapInterval, eglSwapInterval, 1);
    RESOLVE(BindAPI, eglBindAPI, 1);
    RESOLVE(GetError, eglGetError, 1);
    RESOLVE(GetProcAddress, eglGetProcAddress, 1);
    RESOLVE(QuerySurface, eglQuerySurface, 1);
    RESOLVE(ReleaseThread, eglReleaseThread, 0);
#undef RESOLVE
}

static void resolve_sdl_locked(void) {
    static const char *const paths[] = {
        "/usr/lib/libSDL2-2.0.so.0", "/usr/trimui/lib/libSDL2-2.0.so.0",
        "/usr/lib/aarch64-linux-gnu/libSDL2-2.0.so.0", NULL,
    };
    size_t i;
    if (S.lib) return;
    for (i = 0; paths[i]; i++) {
        S.lib = dlopen(paths[i], RTLD_NOW | RTLD_LOCAL);
        if (S.lib) break;
    }
    if (!S.lib) {
        snprintf(S.why, sizeof S.why, "no firmware libSDL2-2.0.so.0");
        return;
    }
#define S_RESOLVE(field, name, required)                                                   \
    do {                                                                                   \
        *(void **)&S.field = dlsym(S.lib, #name);                                          \
        if ((required) && !S.field) {                                                      \
            snprintf(S.why, sizeof S.why, "libSDL2 lacks %s", #name);                      \
            dlclose(S.lib);                                                                \
            S.lib = NULL;                                                                  \
            return;                                                                        \
        }                                                                                  \
    } while (0)
    S_RESOLVE(InitSubSystem, SDL_InitSubSystem, 1);
    S_RESOLVE(GetError, SDL_GetError, 1);
    S_RESOLVE(GL_SetAttribute, SDL_GL_SetAttribute, 1);
    S_RESOLVE(CreateWindow, SDL_CreateWindow, 1);
    S_RESOLVE(GL_CreateContext, SDL_GL_CreateContext, 1);
    S_RESOLVE(GL_MakeCurrent, SDL_GL_MakeCurrent, 1);
    S_RESOLVE(GL_SwapWindow, SDL_GL_SwapWindow, 1);
    S_RESOLVE(QuitSubSystem, SDL_QuitSubSystem, 0);
    S_RESOLVE(GetCurrentVideoDriver, SDL_GetCurrentVideoDriver, 0);
    S_RESOLVE(GL_LoadLibrary, SDL_GL_LoadLibrary, 0);
    S_RESOLVE(DestroyWindow, SDL_DestroyWindow, 0);
    S_RESOLVE(GL_DeleteContext, SDL_GL_DeleteContext, 0);
    S_RESOLVE(GL_SetSwapInterval, SDL_GL_SetSwapInterval, 0);
    S_RESOLVE(GL_GetCurrentWindow, SDL_GL_GetCurrentWindow, 0);
#undef S_RESOLVE
}

/* Start the firmware SDL2 video subsystem (its "mali" fbdev driver on the
   stock PowerVR firmware) and point it at the same EGL/GLES Dolphin uses. */
static int sdl_video_locked(void) {
    char gles[320];
    if (g_sdl_tried) return g_sdl_ok;
    g_sdl_tried = 1;
    g_in_sdl++;
    resolve_sdl_locked();
    if (!S.lib || !g_real_ok) {
        if (!S.why[0]) snprintf(S.why, sizeof S.why, "no real EGL");
        g_in_sdl--;
        log_why(S.why);
        return 0;
    }
    if (R.path[0]) setenv("SDL_VIDEO_EGL_DRIVER", R.path, 0);
    if (gles_beside(R.path, gles, sizeof gles)) setenv("SDL_VIDEO_GL_DRIVER", gles, 0);
    setenv("SDL_NO_SIGNAL_HANDLERS", "1", 0);
    setenv("SDL_INPUT_LINUX_KEEP_KBD", "1", 0);
    if (S.InitSubSystem(SDL_INIT_VIDEO) != 0) {
        snprintf(S.why, sizeof S.why, "SDL video did not start: %s", sdl_error());
        g_in_sdl--;
        log_why(S.why);
        return 0;
    }
    S.GL_SetAttribute(SDL_GL_CONTEXT_PROFILE_MASK, SDL_GL_CONTEXT_PROFILE_ES);
    S.GL_SetAttribute(SDL_GL_CONTEXT_MAJOR_VERSION, 2);
    S.GL_SetAttribute(SDL_GL_CONTEXT_MINOR_VERSION, 0);
    if (S.GL_LoadLibrary && S.GL_LoadLibrary(NULL) != 0) {
        snprintf(S.why, sizeof S.why, "SDL_GL_LoadLibrary failed: %s", sdl_error());
        if (S.QuitSubSystem) S.QuitSubSystem(SDL_INIT_VIDEO);
        g_in_sdl--;
        log_why(S.why);
        return 0;
    }
    g_in_sdl--;
    g_sdl_ok = 1;
    {
        const char *drv = S.GetCurrentVideoDriver ? S.GetCurrentVideoDriver() : NULL;
        fprintf(stderr, "[jukahub-dolphin-egl] SDL video up (driver %s, EGL %s)\n",
                drv ? drv : "?", R.path);
        fflush(stderr);
    }
    return 1;
}

static void panel_size(int *w, int *h) {
    FILE *f;
    *w = 1280;
    *h = 720;
    f = fopen("/sys/class/graphics/fb0/virtual_size", "r");
    if (f) {
        int pw = 0, ph = 0;
        if (fscanf(f, "%d,%d", &pw, &ph) == 2 && pw > 0 && ph > 0) {
            *w = pw;
            *h = ph;
        }
        fclose(f);
    }
}

static EGLint conf_attr_locked(EGLDisplay dpy, EGLConfig cfg, EGLint attr, EGLint fallback) {
    EGLint v = 0;
    if (!dpy || !cfg || !R.GetConfigAttrib || R.GetConfigAttrib(dpy, cfg, attr, &v) != EGL_TRUE)
        return fallback;
    return v;
}

/* Create SDL's window, surface and ES context for Dolphin's chosen config. */
static int sdl_window_locked(EGLDisplay dpy, EGLConfig cfg, int want_major) {
    EGLint r, g, b, a, depth, stencil, samples, renderable;
    int w, h, major;
    if (g_sdl_window && g_sdl_surf && g_sdl_ctx) return 1;
    if (g_sdl_window_failed) return 0;
    if (!sdl_video_locked()) {
        g_sdl_window_failed = 1;
        return 0;
    }
    r = conf_attr_locked(dpy, cfg, EGL_RED_SIZE, 8);
    g = conf_attr_locked(dpy, cfg, EGL_GREEN_SIZE, 8);
    b = conf_attr_locked(dpy, cfg, EGL_BLUE_SIZE, 8);
    a = conf_attr_locked(dpy, cfg, EGL_ALPHA_SIZE, 8);
    depth = conf_attr_locked(dpy, cfg, EGL_DEPTH_SIZE, 24);
    stencil = conf_attr_locked(dpy, cfg, EGL_STENCIL_SIZE, 8);
    samples = conf_attr_locked(dpy, cfg, EGL_SAMPLE_BUFFERS, 0) > 0
                  ? conf_attr_locked(dpy, cfg, EGL_SAMPLES, 0) : 0;
    renderable = conf_attr_locked(dpy, cfg, EGL_RENDERABLE_TYPE, 0);
    major = (renderable & EGL_OPENGL_ES3_BIT_KHR) ? 3 : 2;
    if (want_major > major) major = want_major;
    g_in_sdl++;
    S.GL_SetAttribute(SDL_GL_RED_SIZE, r);
    S.GL_SetAttribute(SDL_GL_GREEN_SIZE, g);
    S.GL_SetAttribute(SDL_GL_BLUE_SIZE, b);
    S.GL_SetAttribute(SDL_GL_ALPHA_SIZE, a);
    S.GL_SetAttribute(SDL_GL_DEPTH_SIZE, depth);
    S.GL_SetAttribute(SDL_GL_STENCIL_SIZE, stencil);
    S.GL_SetAttribute(SDL_GL_DOUBLEBUFFER, 1);
    S.GL_SetAttribute(SDL_GL_MULTISAMPLEBUFFERS, samples > 0);
    S.GL_SetAttribute(SDL_GL_MULTISAMPLESAMPLES, samples > 0 ? samples : 0);
    S.GL_SetAttribute(SDL_GL_CONTEXT_PROFILE_MASK, SDL_GL_CONTEXT_PROFILE_ES);
    S.GL_SetAttribute(SDL_GL_CONTEXT_MAJOR_VERSION, major);
    S.GL_SetAttribute(SDL_GL_CONTEXT_MINOR_VERSION, 0);
    panel_size(&w, &h);
    g_sdl_window = S.CreateWindow("Dolphin", SDL_WINDOWPOS_UNDEFINED, SDL_WINDOWPOS_UNDEFINED,
                                  w, h, SDL_WINDOW_OPENGL | SDL_WINDOW_FULLSCREEN_DESKTOP |
                                  SDL_WINDOW_SHOWN);
    if (!g_sdl_window) {
        fprintf(stderr, "[jukahub-dolphin-egl] SDL_CreateWindow failed: %s\n", sdl_error());
        fflush(stderr);
        g_in_sdl--;
        g_sdl_window_failed = 1;
        return 0;
    }
    g_sdl_glctx = S.GL_CreateContext(g_sdl_window);
    if (!g_sdl_glctx && major > 2) {
        /* The firmware's SDL2 may refuse a GLES 3 context here: a GLES 2
           context still presents through SDL, where raw EGL on the stock
           firmware is a black panel, so it is tried before giving up. */
        fprintf(stderr, "[jukahub-dolphin-egl] SDL_GL_CreateContext (GLES %d.0) failed: %s; trying GLES 2.0\n",
                major, sdl_error());
        fflush(stderr);
        major = 2;
        S.GL_SetAttribute(SDL_GL_CONTEXT_MAJOR_VERSION, 2);
        S.GL_SetAttribute(SDL_GL_CONTEXT_MINOR_VERSION, 0);
        g_sdl_glctx = S.GL_CreateContext(g_sdl_window);
    }
    if (!g_sdl_glctx) {
        fprintf(stderr, "[jukahub-dolphin-egl] SDL_GL_CreateContext (GLES %d.0) failed: %s\n",
                major, sdl_error());
        fflush(stderr);
        if (S.DestroyWindow) S.DestroyWindow(g_sdl_window);
        g_sdl_window = NULL;
        g_in_sdl--;
        g_sdl_window_failed = 1;
        return 0;
    }
    g_in_sdl--;
    g_sdl_dpy = R.GetCurrentDisplay ? R.GetCurrentDisplay() : dpy;
    g_sdl_surf = R.GetCurrentSurface(EGL_DRAW);
    g_sdl_ctx = R.GetCurrentContext();
    if ((!g_sdl_surf || !g_sdl_ctx) && S.GL_MakeCurrent) {
        /* Not seen as current yet: make SDL's own context current once more
           and read its EGL objects back. */
        g_in_sdl++;
        S.GL_MakeCurrent(g_sdl_window, g_sdl_glctx);
        g_in_sdl--;
        g_sdl_dpy = R.GetCurrentDisplay ? R.GetCurrentDisplay() : dpy;
        g_sdl_surf = R.GetCurrentSurface(EGL_DRAW);
        g_sdl_ctx = R.GetCurrentContext();
    }
    if (!g_sdl_surf || !g_sdl_ctx) {
        fprintf(stderr, "[jukahub-dolphin-egl] SDL context is not current in %s (SDL drives another EGL?)\n", R.path);
        fflush(stderr);
        g_in_sdl++;
        if (S.GL_DeleteContext) S.GL_DeleteContext(g_sdl_glctx);
        if (S.DestroyWindow) S.DestroyWindow(g_sdl_window);
        g_in_sdl--;
        g_sdl_glctx = NULL;
        g_sdl_window = NULL;
        g_sdl_window_failed = 1;
        return 0;
    }
    if (!g_sdl_dpy) g_sdl_dpy = dpy;
    tls_sdl_current = 1;
    fprintf(stderr, "[jukahub-dolphin-egl] SDL window %dx%d, GLES %d.0 context (EGL %s)\n",
            w, h, major, R.path);
    fflush(stderr);
    return 1;
}

static void *gles_for_proc_locked(void) {
    static const char *const paths[] = {
        "/usr/lib/libGLESv2.so.2", "/usr/lib/libGLESv2.so", "/usr/trimui/lib/libGLESv2.so",
        "/usr/lib/aarch64-linux-gnu/libGLESv2.so.2", "/lib/aarch64-linux-gnu/libGLESv2.so.2",
        NULL,
    };
    char beside[320];
    size_t i;
    if (g_gles_lib || g_gles_tried) return g_gles_lib;
    g_gles_tried = 1;
    if (R.path[0] && gles_beside(R.path, beside, sizeof beside))
        g_gles_lib = dlopen(beside, RTLD_NOW | RTLD_LOCAL);
    for (i = 0; !g_gles_lib && paths[i]; i++)
        g_gles_lib = dlopen(paths[i], RTLD_NOW | RTLD_LOCAL);
    return g_gles_lib;
}

/* ── Exported EGL API ─────────────────────────────────────────────────── */

EGLDisplay eglGetDisplay(void *nativeDisplay) {
    EGLDisplay dpy;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_NO_DISPLAY;
    }
    if (!g_in_sdl && nativeDisplay == EGL_DEFAULT_DISPLAY && !g_sdl_tried) {
        g_in_sdl++;
        sdl_video_locked();
        g_in_sdl--;
    }
    dpy = R.GetDisplay(nativeDisplay);
    pthread_mutex_unlock(&g_lock);
    return dpy;
}

EGLBoolean eglInitialize(EGLDisplay dpy, EGLint *major, EGLint *minor) {
    EGLBoolean ok;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    ok = R.Initialize(dpy, major, minor);
    if (ok != EGL_TRUE && !g_in_sdl) {
        g_in_sdl++;
        if (!g_sdl_ok) sdl_video_locked();
        g_in_sdl--;
        if (g_sdl_ok) ok = R.Initialize(dpy, major, minor);
    }
    if (ok == EGL_TRUE) g_dpy = dpy;
    pthread_mutex_unlock(&g_lock);
    return ok;
}

EGLBoolean eglTerminate(EGLDisplay dpy) {
    pthread_mutex_lock(&g_lock);
    if (g_sdl_surf && (dpy == g_sdl_dpy || dpy == g_dpy)) {
        pthread_mutex_unlock(&g_lock);
        return EGL_TRUE; /* keep SDL's objects until the process exits */
    }
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    {
        EGLBoolean ok = R.Terminate(dpy);
        pthread_mutex_unlock(&g_lock);
        return ok;
    }
}

const char *eglQueryString(EGLDisplay dpy, EGLint name) {
    const char *s;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return NULL;
    }
    s = R.QueryString(dpy, name);
    pthread_mutex_unlock(&g_lock);
    return s;
}

EGLBoolean eglChooseConfig(EGLDisplay dpy, const EGLint *attrib, EGLConfig *configs, EGLint size, EGLint *num) {
    EGLBoolean ok;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    ok = R.ChooseConfig(dpy, attrib, configs, size, num);
    pthread_mutex_unlock(&g_lock);
    return ok;
}

EGLBoolean eglGetConfigAttrib(EGLDisplay dpy, EGLConfig cfg, EGLint attr, EGLint *value) {
    EGLBoolean ok;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    ok = R.GetConfigAttrib(dpy, cfg, attr, value);
    pthread_mutex_unlock(&g_lock);
    return ok;
}

EGLSurface eglCreateWindowSurface(EGLDisplay dpy, EGLConfig cfg, void *win, const EGLint *attrib) {
    EGLSurface surf;
    EGLDisplay use_dpy = dpy ? dpy : g_dpy;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_NO_SURFACE;
    }
    if (g_in_sdl) {
        surf = R.CreateWindowSurface(dpy, cfg, win, attrib);
        pthread_mutex_unlock(&g_lock);
        return surf;
    }
    if (tls_next_surface_shared && g_shared_ctx) {
        struct fbdev_window fbw;
        int w, h;
        tls_next_surface_shared = 0;
        panel_size(&w, &h);
        fbw.width = (uint16_t)w;
        fbw.height = (uint16_t)h;
        surf = R.CreateWindowSurface(use_dpy, cfg, &fbw, attrib);
        if (surf == EGL_NO_SURFACE)
            surf = R.CreateWindowSurface(use_dpy, cfg, win, attrib);
        if (surf != EGL_NO_SURFACE) g_shared_surf = surf;
        pthread_mutex_unlock(&g_lock);
        return surf;
    }
    if (sdl_window_locked(use_dpy, cfg, 0)) {
        pthread_mutex_unlock(&g_lock);
        return g_sdl_surf;
    }
    surf = R.CreateWindowSurface(dpy, cfg, win, attrib);
    pthread_mutex_unlock(&g_lock);
    return surf;
}

EGLSurface eglCreatePbufferSurface(EGLDisplay dpy, EGLConfig cfg, const EGLint *attrib) {
    EGLSurface surf;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok || !R.CreatePbufferSurface) {
        pthread_mutex_unlock(&g_lock);
        return EGL_NO_SURFACE;
    }
    surf = R.CreatePbufferSurface(dpy, cfg, attrib);
    pthread_mutex_unlock(&g_lock);
    return surf;
}

EGLBoolean eglDestroySurface(EGLDisplay dpy, EGLSurface surf) {
    EGLBoolean ok;
    pthread_mutex_lock(&g_lock);
    if (surf == g_sdl_surf && g_sdl_surf) {
        pthread_mutex_unlock(&g_lock);
        return EGL_TRUE; /* SDL owns it until exit */
    }
    if (surf == g_shared_surf) g_shared_surf = EGL_NO_SURFACE;
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    ok = R.DestroySurface(dpy, surf);
    pthread_mutex_unlock(&g_lock);
    return ok;
}

EGLContext eglCreateContext(EGLDisplay dpy, EGLConfig cfg, EGLContext share, const EGLint *attrib) {
    EGLContext ctx;
    EGLDisplay use_dpy = dpy ? dpy : g_dpy;
    int want_major = 0;
    if (attrib) {
        int i;
        for (i = 0; attrib[i] != EGL_NONE && attrib[i + 1] != EGL_NONE; i += 2) {
            if (attrib[i] == EGL_CONTEXT_CLIENT_VERSION) want_major = (int)attrib[i + 1];
        }
    }
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_NO_CONTEXT;
    }
    if (g_in_sdl) {
        ctx = R.CreateContext(dpy, cfg, share, attrib);
        pthread_mutex_unlock(&g_lock);
        return ctx;
    }
    if (share == EGL_NO_CONTEXT && !g_shared_ctx && !g_sdl_ctx_given) {
        if (sdl_window_locked(use_dpy, cfg, want_major)) {
            g_sdl_ctx_given = 1;
            pthread_mutex_unlock(&g_lock);
            return g_sdl_ctx;
        }
    }
    if (share != EGL_NO_CONTEXT) {
        /* The shader compiler worker needs real sharing with the main
           context; if that fails, no worker is better than an unshared one. */
        ctx = R.CreateContext(dpy, cfg, share, attrib);
        if (ctx != EGL_NO_CONTEXT) {
            g_shared_ctx = ctx;
            tls_next_surface_shared = 1;
        }
        pthread_mutex_unlock(&g_lock);
        return ctx;
    }
    ctx = R.CreateContext(dpy, cfg, share, attrib);
    pthread_mutex_unlock(&g_lock);
    return ctx;
}

EGLBoolean eglDestroyContext(EGLDisplay dpy, EGLContext ctx) {
    EGLBoolean ok;
    pthread_mutex_lock(&g_lock);
    if (ctx == g_sdl_ctx && g_sdl_ctx) {
        pthread_mutex_unlock(&g_lock);
        return EGL_TRUE;
    }
    if (ctx == g_shared_ctx) {
        g_shared_ctx = EGL_NO_CONTEXT;
    }
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    ok = R.DestroyContext(dpy, ctx);
    pthread_mutex_unlock(&g_lock);
    return ok;
}

EGLBoolean eglMakeCurrent(EGLDisplay dpy, EGLSurface draw, EGLSurface read, EGLContext ctx) {
    int rc;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    if (g_in_sdl) {
        EGLBoolean ok = R.MakeCurrent(dpy, draw, read, ctx);
        pthread_mutex_unlock(&g_lock);
        return ok;
    }
    if (g_sdl_window && ctx == g_sdl_ctx && draw == g_sdl_surf && read == g_sdl_surf) {
        g_in_sdl++;
        rc = S.GL_MakeCurrent(g_sdl_window, g_sdl_glctx);
        g_in_sdl--;
        if (rc == 0) tls_sdl_current = 1;
        pthread_mutex_unlock(&g_lock);
        return rc == 0 ? EGL_TRUE : EGL_FALSE;
    }
    if (ctx == EGL_NO_CONTEXT && draw == EGL_NO_SURFACE && read == EGL_NO_SURFACE) {
        if (tls_sdl_current && g_sdl_window && S.GL_MakeCurrent) {
            g_in_sdl++;
            S.GL_MakeCurrent(NULL, NULL);
            g_in_sdl--;
            tls_sdl_current = 0;
            pthread_mutex_unlock(&g_lock);
            return EGL_TRUE;
        }
        {
            EGLBoolean ok = R.MakeCurrent(dpy, draw, read, ctx);
            pthread_mutex_unlock(&g_lock);
            return ok;
        }
    }
    {
        EGLBoolean ok;
        /* A raw context on a thread that had SDL's context: SDL's per-thread
           record must be cleared first, or a later SDL_GL_MakeCurrent of
           SDL's context is an "already current" no-op and SDL swaps nothing
           (black; androidrt eglpresent.c). */
        if (tls_sdl_current && S.GL_MakeCurrent) {
            g_in_sdl++;
            S.GL_MakeCurrent(NULL, NULL);
            g_in_sdl--;
            tls_sdl_current = 0;
        }
        ok = R.MakeCurrent(dpy, draw, read, ctx);
        pthread_mutex_unlock(&g_lock);
        return ok;
    }
}

EGLContext eglGetCurrentContext(void) {
    EGLContext ctx;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_NO_CONTEXT;
    }
    ctx = R.GetCurrentContext();
    pthread_mutex_unlock(&g_lock);
    return ctx;
}

EGLSurface eglGetCurrentSurface(EGLint type) {
    EGLSurface surf;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_NO_SURFACE;
    }
    surf = R.GetCurrentSurface(type);
    pthread_mutex_unlock(&g_lock);
    return surf;
}

EGLBoolean eglSwapBuffers(EGLDisplay dpy, EGLSurface surf) {
    pthread_mutex_lock(&g_lock);
    if (surf == g_sdl_surf && g_sdl_surf && g_sdl_window && S.GL_SwapWindow) {
        int present = 1;
        /* SDL_GL_SwapWindow silently drops the frame when SDL's context is
           not current on the calling thread: make it current first, and only
           fall back to the real swap when SDL still does not own the thread. */
        if (S.GL_GetCurrentWindow && S.GL_GetCurrentWindow() != g_sdl_window) {
            if (S.GL_MakeCurrent) {
                g_in_sdl++;
                S.GL_MakeCurrent(g_sdl_window, g_sdl_glctx);
                g_in_sdl--;
            }
            if (S.GL_GetCurrentWindow() == g_sdl_window) {
                tls_sdl_current = 1;
            } else {
                present = 0;
            }
        }
        if (present) {
            static int first_frame_logged;
            g_in_sdl++;
            S.GL_SwapWindow(g_sdl_window);
            g_in_sdl--;
            if (!first_frame_logged) {
                first_frame_logged = 1;
                log_why("first frame presented through SDL_GL_SwapWindow");
            }
            pthread_mutex_unlock(&g_lock);
            return EGL_TRUE;
        }
        log_why("SDL_GL_SwapWindow cannot present on this thread; using eglSwapBuffers");
    }
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    {
        EGLBoolean ok = R.SwapBuffers(dpy, surf);
        pthread_mutex_unlock(&g_lock);
        return ok;
    }
}

EGLBoolean eglSwapInterval(EGLDisplay dpy, EGLint interval) {
    EGLBoolean ok;
    pthread_mutex_lock(&g_lock);
    if (g_sdl_window && S.GL_SetSwapInterval) {
        g_in_sdl++;
        ok = S.GL_SetSwapInterval(interval) == 0 ? EGL_TRUE : EGL_FALSE;
        g_in_sdl--;
        pthread_mutex_unlock(&g_lock);
        return ok;
    }
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    ok = R.SwapInterval(dpy, interval);
    pthread_mutex_unlock(&g_lock);
    return ok;
}

EGLBoolean eglBindAPI(EGLenum api) {
    EGLBoolean ok;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    ok = R.BindAPI(api);
    pthread_mutex_unlock(&g_lock);
    return ok;
}

EGLint eglGetError(void) {
    EGLint e;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_NOT_INITIALIZED;
    }
    e = R.GetError();
    pthread_mutex_unlock(&g_lock);
    return e;
}

void *eglGetProcAddress(const char *name) {
    void *p;
    if (!name) return NULL;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    p = g_real_ok && R.GetProcAddress ? R.GetProcAddress(name) : NULL;
    if (!p && name[0] == 'g' && name[1] == 'l' && name[2] != '\0') {
        void *gles = gles_for_proc_locked();
        if (gles) p = dlsym(gles, name);
    }
    pthread_mutex_unlock(&g_lock);
    return p;
}

EGLBoolean eglQuerySurface(EGLDisplay dpy, EGLSurface surf, EGLint attr, EGLint *value) {
    EGLBoolean ok;
    pthread_mutex_lock(&g_lock);
    resolve_real_locked();
    if (!g_real_ok) {
        pthread_mutex_unlock(&g_lock);
        return EGL_FALSE;
    }
    ok = R.QuerySurface(dpy, surf, attr, value);
    pthread_mutex_unlock(&g_lock);
    return ok;
}

EGLBoolean eglReleaseThread(void) {
    pthread_mutex_lock(&g_lock);
    if (tls_sdl_current && g_sdl_window && S.GL_MakeCurrent) {
        g_in_sdl++;
        S.GL_MakeCurrent(NULL, NULL);
        g_in_sdl--;
        tls_sdl_current = 0;
        pthread_mutex_unlock(&g_lock);
        return EGL_TRUE;
    }
    resolve_real_locked();
    if (!g_real_ok || !R.ReleaseThread) {
        pthread_mutex_unlock(&g_lock);
        return EGL_TRUE;
    }
    {
        EGLBoolean ok = R.ReleaseThread();
        pthread_mutex_unlock(&g_lock);
        return ok;
    }
}
