/* mock_gpu.c — a fake glibc GPU userspace (libEGL + libgbm + libdrm in one
 * library) for the present-layer smoke test. The runner is pointed at it
 * with ANDROIDPAK_EGL_LIB / ANDROIDPAK_GBM_LIB / ANDROIDPAK_DRM_LIB and
 * ANDROIDPAK_DRM_NODE=/dev/null; every call the present layer makes is
 * logged as "[mockgpu] ..." so run-smoke.sh can assert the exact sequence:
 * platform-GBM display, config visual order, gbm surface in the chosen
 * visual, the ANativeWindow replaced by the gbm surface, one modeset then
 * page flips, framebuffers removed with their buffers, the CRTC restored.
 *
 * The panel: one connector (31) → encoder (51) → CRTC (41) showing the
 * "hub's" framebuffer 7, mode 1280x720@60.
 *
 * Contexts follow EGL's rules closely enough to catch a wrong pairing:
 * eglSwapBuffers fails (EGL_BAD_SURFACE) unless the surface is current with
 * a context. Knobs model a native EGL path that fails, for the sdl-backend
 * fallback tests (fake_sdl.c drives this same library):
 *   MOCKGPU_FBDEV_SIZE=WxH  the "framebuffer" only accepts an fbdev
 *                           {uint16 width, height} window of exactly WxH
 *                           (EGL_BAD_NATIVE_WINDOW otherwise);
 *   MOCKGPU_NEEDS_SDL=1     eglInitialize fails (EGL_NOT_INITIALIZED) until
 *                           the fake SDL's video init has run (it calls
 *                           mockgpu_sdlVideoUp) — a display only SDL's
 *                           driver brings up;
 *   MOCKGPU_DEFAULT_DOWN=1  the EGL_DEFAULT_DISPLAY display never
 *                           initialises; another native display (the fake
 *                           SDL's FAKESDL_DISPLAY=device) is a second
 *                           display that does.
 *   MOCKGPU_EGL_CLIENT_EXTS / MOCKGPU_EGL_DISPLAY_EXTS
 *                           replace the two eglQueryString(EGL_EXTENSIONS)
 *                           answers, so the Vulkan probe's client-vs-display
 *                           split can be tested with different strings.
 * A config asked for without EGL_WINDOW_BIT in EGL_SURFACE_TYPE is config 3,
 * pbuffer-only, with no alpha/depth/stencil (an engine's probe config).
 */
#ifndef _GNU_SOURCE
#define _GNU_SOURCE 1 /* dladdr(3) */
#endif
#include <dlfcn.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "eglhost.h"

/* The config attributes glutin reads that eglhost.h does not name. */
#ifndef EGL_BUFFER_SIZE
#define EGL_BUFFER_SIZE 0x3020
#endif
#ifndef EGL_CONFIG_CAVEAT
#define EGL_CONFIG_CAVEAT 0x3027
#endif
#ifndef EGL_LEVEL
#define EGL_LEVEL 0x3029
#endif
#ifndef EGL_MAX_PBUFFER_HEIGHT
#define EGL_MAX_PBUFFER_HEIGHT 0x302A
#endif
#ifndef EGL_MAX_PBUFFER_PIXELS
#define EGL_MAX_PBUFFER_PIXELS 0x302B
#endif
#ifndef EGL_MAX_PBUFFER_WIDTH
#define EGL_MAX_PBUFFER_WIDTH 0x302C
#endif
#ifndef EGL_NATIVE_RENDERABLE
#define EGL_NATIVE_RENDERABLE 0x302D
#endif
#ifndef EGL_NATIVE_VISUAL_TYPE
#define EGL_NATIVE_VISUAL_TYPE 0x302F
#endif
#ifndef EGL_SAMPLES
#define EGL_SAMPLES 0x3031
#endif
#ifndef EGL_SAMPLE_BUFFERS
#define EGL_SAMPLE_BUFFERS 0x3032
#endif
#ifndef EGL_TRANSPARENT_TYPE
#define EGL_TRANSPARENT_TYPE 0x3034
#endif
#ifndef EGL_COLOR_BUFFER_TYPE
#define EGL_COLOR_BUFFER_TYPE 0x303F
#endif
#ifndef EGL_CONFORMANT
#define EGL_CONFORMANT 0x3042
#endif

#define LOG(...)                                   \
    do {                                           \
        fprintf(stderr, "[mockgpu] " __VA_ARGS__); \
        fputc('\n', stderr);                       \
    } while (0)

#define EXPORT __attribute__((visibility("default")))
#define MOCK_EGL_PBUFFER_BIT 0x0001

static const char *fcc(uint32_t f, char out[5]) {
    memcpy(out, &f, 4);
    out[4] = '\0';
    return out;
}

/* ── EGL ─────────────────────────────────────────────────────────────── */
static EGLint g_err = EGL_SUCCESS;
static void *g_gbmSurface;
static int g_swaps;
static char g_mockSurfaceObj;
static char g_mockDisplayObj, g_mockOtherDisplayObj;
static char g_cfg[4]; /* 0-2 window configs, 3 the pbuffer-only probe config */
static char g_ctxObjs[4];
static int g_nextCtx;
static int g_sdlVideoUp;

static int cfgIndex(EGLConfig config) {
    int i;
    for (i = 0; i < 4; i++)
        if (config == &g_cfg[i]) return i;
    return 2;
}

/* the fake SDL's video init ran (MOCKGPU_NEEDS_SDL) */
EXPORT void mockgpu_sdlVideoUp(void) { g_sdlVideoUp = 1; }
static EGLint g_surfW, g_surfH;
static uint32_t g_gbmW, g_gbmH; /* the last gbm_surface_create */
/* the calling thread's current objects (the smoke games draw from one thread) */
static EGLDisplay g_curDpy;
static EGLSurface g_curSurf;
static EGLContext g_curCtx;

static const char *ctxName(EGLContext c) {
    static char buf[4][16];
    static int n;
    char *b = buf[n++ & 3];
    if (!c) return "none";
    if ((char *)c >= g_ctxObjs && (char *)c < g_ctxObjs + sizeof g_ctxObjs)
        snprintf(b, 16, "ctx%d", (int)((char *)c - g_ctxObjs));
    else
        snprintf(b, 16, "FOREIGN");
    return b;
}

EXPORT EGLint eglGetError(void) {
    EGLint e = g_err;
    g_err = EGL_SUCCESS;
    return e;
}
EXPORT EGLDisplay eglGetDisplay(void *native) {
    LOG("eglGetDisplay native=%s", native ? "non-default" : "EGL_DEFAULT_DISPLAY");
    if (native && getenv("MOCKGPU_DEFAULT_DOWN")) return &g_mockOtherDisplayObj;
    return &g_mockDisplayObj;
}
EXPORT EGLDisplay eglGetPlatformDisplayEXT(EGLenum platform, void *native, const EGLint *attribs) {
    (void)native;
    (void)attribs;
    LOG("eglGetPlatformDisplayEXT platform=0x%x", platform);
    return platform == EGL_PLATFORM_GBM_KHR ? &g_mockDisplayObj : EGL_NO_DISPLAY;
}
EXPORT EGLBoolean eglInitialize(EGLDisplay dpy, EGLint *major, EGLint *minor) {
    if (getenv("MOCKGPU_NEEDS_SDL") && !g_sdlVideoUp) {
        LOG("eglInitialize: the display is not up (MOCKGPU_NEEDS_SDL, no SDL video yet)");
        g_err = EGL_NOT_INITIALIZED;
        return EGL_FALSE;
    }
    if (getenv("MOCKGPU_DEFAULT_DOWN") && dpy == &g_mockDisplayObj) {
        LOG("eglInitialize: the default display never comes up (MOCKGPU_DEFAULT_DOWN)");
        g_err = EGL_NOT_INITIALIZED;
        return EGL_FALSE;
    }
    LOG("eglInitialize %s display", dpy == &g_mockOtherDisplayObj ? "the other" : "the default");
    if (major) *major = 1;
    if (minor) *minor = 4;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglTerminate(EGLDisplay dpy) {
    (void)dpy;
    LOG("eglTerminate");
    return EGL_TRUE;
}
EXPORT const char *eglQueryString(EGLDisplay dpy, EGLint name) {
    /* The client and display strings are different questions, and the Vulkan
     * probe must keep them apart (EGL_KHR_image is client-side; EGL_KHR_image_base
     * and EGL_EXT_image_dma_buf_import are display-side). The overrides let the
     * smoke test give each string its own contents. */
    if (!dpy && name == EGL_EXTENSIONS) {
        const char *client = getenv("MOCKGPU_EGL_CLIENT_EXTS");
        if (client) return client;
        return "EGL_EXT_platform_base EGL_KHR_platform_gbm EGL_MESA_platform_gbm";
    }
    if (name == EGL_EXTENSIONS) {
        const char *display = getenv("MOCKGPU_EGL_DISPLAY_EXTS");
        if (display) return display;
        /* A display's extensions. EGL_KHR_gl_colorspace is what makes a window
         * surface's framebuffer sRGB-capable: a renderer builds its surface
         * capability list from it, and wgpu's GLES backend turns it into
         * `supports_srgb()` (see wgpu-hal/gles/egl.rs, `SrgbFrameBufferKind`).
         * Android's own libEGL advertises it — a device's window surfaces are
         * sRGB — so a title that asks for an sRGB surface gets one there and
         * must get one here too; without it the same title is handed only
         * linear formats and asks for an sRGB *view* of the surface instead,
         * which GLES cannot provide (wgpu: "GLES/WebGL ... doesn't support"
         * SURFACE_VIEW_FORMATS) and the app is told its configuration is
         * invalid. The colorspace attribute the renderer then passes
         * (EGL_GL_COLORSPACE_KHR, 0x3089) is accepted and ignored: a null GLES
         * has one framebuffer and no conversion to do. */
        return "EGL_KHR_gl_colorspace";
    }
    if (name == EGL_VENDOR) return "MockGPU";
    return "";
}
/* Three configs in "EGL sort order": the first has no native visual, then
 * ARGB8888, then XRGB8888 — the present layer must not hand out the first. */
EXPORT EGLBoolean eglChooseConfig(EGLDisplay dpy, const EGLint *attribs, EGLConfig *configs, EGLint size, EGLint *num) {
    int i, pairs = 0, sane = 0, pbufferOnly = 0;
    (void)dpy;
    for (i = 0; attribs && i < 64; i += 2) {
        if (attribs[i] == EGL_NONE) {
            sane = 1;
            break;
        }
        if (attribs[i] < 0x3020 || attribs[i] > 0x3100) break; /* not an EGL attribute name */
        if (attribs[i] == EGL_SURFACE_TYPE && !(attribs[i + 1] & EGL_WINDOW_BIT)) pbufferOnly = 1;
        pairs++;
    }
    if (configs) LOG("eglChooseConfig attribs %s (%d int32 pairs)", sane ? "ok" : "MALFORMED", pairs);
    if (!configs) {
        if (num) *num = pbufferOnly ? 1 : 3;
        return EGL_TRUE;
    }
    if (pbufferOnly) {
        if (size > 0) configs[0] = &g_cfg[3];
        if (num) *num = size > 0;
        return EGL_TRUE;
    }
    for (i = 0; i < 3 && i < size; i++) configs[i] = &g_cfg[i];
    if (num) *num = i;
    return EGL_TRUE;
}
/* Window configs 0-2: RGB888, 24-bit depth, 8-bit stencil, ES2+ES3; only
 * config 1 (ARGB8888) has alpha. Config 3: pbuffer-only RGB888, no depth or
 * stencil. */
EXPORT EGLBoolean eglGetConfigAttrib(EGLDisplay dpy, EGLConfig config, EGLint attribute, EGLint *value) {
    (void)dpy;
    if (config == &g_cfg[3] && (attribute == EGL_SURFACE_TYPE || attribute == EGL_DEPTH_SIZE ||
                                attribute == EGL_STENCIL_SIZE || attribute == EGL_NATIVE_VISUAL_ID)) {
        *value = attribute == EGL_SURFACE_TYPE ? MOCK_EGL_PBUFFER_BIT : 0;
        return EGL_TRUE;
    }
    switch (attribute) {
        case EGL_NATIVE_VISUAL_ID:
            *value = config == &g_cfg[0]   ? 0
                     : config == &g_cfg[1] ? (EGLint)GBM_FORMAT_ARGB8888
                                           : (EGLint)GBM_FORMAT_XRGB8888;
            break;
        case EGL_RED_SIZE:
        case EGL_GREEN_SIZE:
        case EGL_BLUE_SIZE: *value = 8; break;
        case EGL_ALPHA_SIZE: *value = config == &g_cfg[1] ? 8 : 0; break;
        case EGL_DEPTH_SIZE: *value = 24; break;
        case EGL_STENCIL_SIZE: *value = 8; break;
        case EGL_RENDERABLE_TYPE: *value = EGL_OPENGL_ES2_BIT | EGL_OPENGL_ES3_BIT_KHR; break;
        case EGL_SURFACE_TYPE: *value = EGL_WINDOW_BIT; break;
        /* glutin's config picker reads all of these; a zero where it expects
         * EGL_RGB_BUFFER / EGL_NONE / ES2 rejects every config */
        case EGL_BUFFER_SIZE: *value = config == &g_cfg[1] ? 32 : 24; break;
        case EGL_CONFIG_CAVEAT: *value = EGL_NONE; break;
        case EGL_CONFIG_ID: *value = (EGLint)(config == &g_cfg[0] ? 1 : config == &g_cfg[1] ? 2 : 3); break;
        case EGL_LEVEL: *value = 0; break;
        case EGL_MAX_PBUFFER_WIDTH:
        case EGL_MAX_PBUFFER_HEIGHT:
        case EGL_MAX_PBUFFER_PIXELS: *value = 4096; break;
        case EGL_NATIVE_RENDERABLE: *value = EGL_TRUE; break;
        case EGL_NATIVE_VISUAL_TYPE: *value = EGL_NONE; break;
        /* a renderer wraps its surface with the config's sample count: 1 (one
         * sample, i.e. not multisampled) is the value that means "single" */
        case EGL_SAMPLES: *value = 1; break;
        case EGL_SAMPLE_BUFFERS: *value = 0; break;
        case EGL_TRANSPARENT_TYPE: *value = EGL_NONE; break;
        case EGL_COLOR_BUFFER_TYPE: *value = 0x308E; /* EGL_RGB_BUFFER */ break;
        case EGL_CONFORMANT: *value = EGL_OPENGL_ES2_BIT | EGL_OPENGL_ES3_BIT_KHR; break;
        default: *value = 0; break;
    }
    if (getenv("MOCKGPU_VERBOSE")) LOG("eglGetConfigAttrib 0x%x -> 0x%x", attribute, (unsigned)*value);
    return EGL_TRUE;
}
/* A real ANativeWindow answers its own size through the platform API the runtime
 * exports, so the null GLES asks instead of guessing from bytes: that is the
 * difference between "the title handed EGL the window the runtime gave it" and
 * "the title (or the runtime) dropped it". */
typedef int32_t (*NwDimFn)(void *);
static int nativeWindowSize(void *win, unsigned *w, unsigned *h) {
    static NwDimFn getW, getH;
    static int tried;
    int32_t ww, hh;
    if (!tried) {
        tried = 1;
        getW = (NwDimFn)(void *)dlsym(RTLD_DEFAULT, "ANativeWindow_getWidth");
        getH = (NwDimFn)(void *)dlsym(RTLD_DEFAULT, "ANativeWindow_getHeight");
    }
    if (!getW || !getH) return 0;
    ww = getW(win);
    hh = getH(win);
    if (ww <= 0 || hh <= 0) return 0;
    *w = (unsigned)ww;
    *h = (unsigned)hh;
    return 1;
}

EXPORT EGLSurface eglCreateWindowSurface(EGLDisplay dpy, EGLConfig config, void *win, const EGLint *attribs) {
    int cfg = cfgIndex(config);
    const char *fb = getenv("MOCKGPU_FBDEV_SIZE");
    (void)dpy;
    (void)attribs;
    if (win && win != g_gbmSurface) {
        unsigned fw = 0, fh = 0, nw = 0, nh = 0;
        if (fb && sscanf(fb, "%ux%u", &fw, &fh) == 2) {
            /* the fbdev contract is a {uint16 width, height} struct */
            const unsigned short *wh = (const unsigned short *)win;
            if (wh[0] != fw || wh[1] != fh) {
                LOG("eglCreateWindowSurface config=%d native=OTHER(%ux%u) refused: the framebuffer is %ux%u "
                    "(EGL_BAD_NATIVE_WINDOW)", cfg, wh[0], wh[1], fw, fh);
                g_err = EGL_BAD_NATIVE_WINDOW;
                return EGL_NO_SURFACE;
            }
            LOG("eglCreateWindowSurface config=%d native=OTHER(%ux%u)", cfg, wh[0], wh[1]);
            g_surfW = wh[0];
            g_surfH = wh[1];
        } else if (nativeWindowSize(win, &nw, &nh)) {
            LOG("eglCreateWindowSurface config=%d native=ANativeWindow(%ux%u) (%p)", cfg, nw, nh, win);
            g_surfW = (EGLint)nw;
            g_surfH = (EGLint)nh;
        } else {
            LOG("eglCreateWindowSurface config=%d native=UNKNOWN(%p)", cfg, win);
            g_surfW = 1280;
            g_surfH = 720;
        }
    } else {
        /* The handle is printed: a title that passes EGL_NO_NATIVE_WINDOW shows
         * 0x0 next to "null", which is what a device refuses with
         * EGL_BAD_NATIVE_WINDOW, and it is distinguishable from the runtime never
         * having handed the title a window at all (the lifecycle log then has no
         * onNativeWindowCreated with a pointer). */
        LOG("eglCreateWindowSurface config=%d native=%s (%p)", cfg, win ? "gbm-surface" : "null", win);
        g_surfW = win ? (EGLint)g_gbmW : 1280; /* the null window system is the whole panel */
        g_surfH = win ? (EGLint)g_gbmH : 720;
    }
    return &g_mockSurfaceObj;
}
EXPORT EGLBoolean eglDestroySurface(EGLDisplay dpy, EGLSurface surface) {
    (void)dpy;
    (void)surface;
    LOG("eglDestroySurface after %d swaps", g_swaps);
    return EGL_TRUE;
}
EXPORT EGLBoolean eglQuerySurface(EGLDisplay dpy, EGLSurface surface, EGLint attribute, EGLint *value) {
    (void)dpy;
    if (surface != &g_mockSurfaceObj || !value) {
        g_err = EGL_BAD_SURFACE;
        return EGL_FALSE;
    }
    *value = attribute == EGL_WIDTH ? g_surfW : attribute == EGL_HEIGHT ? g_surfH : 0;
    return EGL_TRUE;
}
EXPORT EGLContext eglCreateContext(EGLDisplay dpy, EGLConfig config, EGLContext share, const EGLint *attribs) {
    int i, version = 1, minor = 0;
    EGLContext ctx;
    (void)dpy;
    for (i = 0; attribs && i < 32 && attribs[i] != EGL_NONE; i += 2) {
        if (attribs[i] == EGL_CONTEXT_CLIENT_VERSION) version = attribs[i + 1];
        else if (attribs[i] == EGL_CONTEXT_MINOR_VERSION_KHR) minor = attribs[i + 1];
    }
    if (g_nextCtx >= (int)sizeof g_ctxObjs) {
        g_err = EGL_BAD_ALLOC;
        return EGL_NO_CONTEXT;
    }
    ctx = &g_ctxObjs[g_nextCtx++];
    LOG("eglCreateContext config=%d GLES %d.%d share=%s -> %s", cfgIndex(config), version, minor, ctxName(share),
        ctxName(ctx));
    return ctx;
}
EXPORT EGLBoolean eglDestroyContext(EGLDisplay dpy, EGLContext ctx) {
    (void)dpy;
    LOG("eglDestroyContext %s", ctxName(ctx));
    if (ctx == g_curCtx) g_curCtx = NULL; /* EGL defers it; the test only needs the name */
    return EGL_TRUE;
}
EXPORT EGLBoolean eglMakeCurrent(EGLDisplay dpy, EGLSurface draw, EGLSurface read, EGLContext ctx) {
    (void)read;
    if (ctx && strcmp(ctxName(ctx), "FOREIGN") == 0) {
        LOG("eglMakeCurrent with a context this EGL never made (EGL_BAD_CONTEXT)");
        g_err = EGL_BAD_CONTEXT;
        return EGL_FALSE;
    }
    g_curDpy = ctx ? dpy : NULL;
    g_curSurf = ctx ? draw : NULL;
    g_curCtx = ctx;
    LOG("eglMakeCurrent %s surface=%s", ctxName(ctx), draw ? "window" : "none");
    return EGL_TRUE;
}
EXPORT EGLBoolean eglReleaseThread(void) {
    LOG("eglReleaseThread (%s was current)", ctxName(g_curCtx));
    g_curDpy = NULL;
    g_curSurf = NULL;
    g_curCtx = NULL;
    return EGL_TRUE;
}
EXPORT EGLContext eglGetCurrentContext(void) { return g_curCtx; }
EXPORT EGLDisplay eglGetCurrentDisplay(void) { return g_curDpy; }
EXPORT EGLSurface eglGetCurrentSurface(EGLint readdraw) {
    (void)readdraw;
    return g_curSurf;
}
EXPORT EGLBoolean eglSwapBuffers(EGLDisplay dpy, EGLSurface surface) {
    (void)dpy;
    if (!g_curCtx || g_curSurf != surface) {
        LOG("eglSwapBuffers on a surface that is not current (EGL_BAD_SURFACE)");
        g_err = EGL_BAD_SURFACE;
        return EGL_FALSE;
    }
    g_swaps++;
    /* the first frames and then a heartbeat, so a run on a machine with no
     * GPU shows that the renderer got as far as presenting */
    if (g_swaps <= 3 || g_swaps % 60 == 0) LOG("eglSwapBuffers #%d", g_swaps);
    return EGL_TRUE;
}
/* A renderer resolves its GL entry points here (glutin and Skia both do), and
 * a real EGL answers with the driver's own functions whether or not they are
 * in the loader's global scope. So: our own exports, then the mock libGLESv2
 * that sits beside this library. */
EXPORT void *eglGetProcAddress(const char *name);
static void *selfObject(void) {
    Dl_info info;
    if (!dladdr((void *)eglGetProcAddress, &info) || !info.dli_fname) return NULL;
    return dlopen(info.dli_fname, RTLD_NOW | RTLD_GLOBAL);
}
static void *glesObject(void) {
    static void *h;
    if (!h) h = dlopen("libGLESv2.so", RTLD_NOW | RTLD_GLOBAL);
    return h;
}
/* -DMOCKGPU_HIDE_CREATE_IMAGE keeps eglCreateImageKHR out of the library's
 * exports (like Mesa's libEGL) while eglGetProcAddress still answers it, so
 * the Vulkan probe's proc-address fallback is testable. */
#ifdef MOCKGPU_HIDE_CREATE_IMAGE
static void *mockCreateImageKHR(EGLDisplay, EGLContext, EGLenum, void *, const EGLint *);
#endif
EXPORT void *eglGetProcAddress(const char *name) {
    void *p, *h;
    if (!name) return NULL;
#ifdef MOCKGPU_HIDE_CREATE_IMAGE
    if (strcmp(name, "eglCreateImageKHR") == 0) return (void *)mockCreateImageKHR;
#endif
    p = dlsym(RTLD_DEFAULT, name);
    if (p) return p;
    h = selfObject();
    if (h && (p = dlsym(h, name))) return p;
    h = glesObject();
    if (h && (p = dlsym(h, name))) return p;
    /* a GL name this null GLES does not spell out: hand out the no-op, since a
     * renderer that probes the whole GL surface (Skia does) treats a null as
     * "no GL" and refuses to start */
    if (strncmp(name, "gl", 2) == 0 && h && (p = dlsym(h, "mockgles_anyProc"))) return p;
    if (getenv("MOCKGPU_VERBOSE")) LOG("eglGetProcAddress(\"%s\") -> NULL", name);
    return NULL;
}

/* ── the rest of the EGL surface a renderer resolves ─────────────────── */
/* glutin (Slint's windowing layer) resolves every EGL entry point it may
 * call, by eglGetProcAddress and then by dlsym on the library. Answer them
 * all, so a real renderer's startup measures the runtime and not a hole in
 * this mock. */
#define EGL_OPENGL_ES_API 0x30A0
EXPORT EGLBoolean eglBindAPI(EGLenum api) {
    LOG("eglBindAPI 0x%x", api);
    return api == EGL_OPENGL_ES_API || api == 0x30A2 /* EGL_OPENGL_API */ ? EGL_TRUE : EGL_TRUE;
}
EXPORT EGLenum eglQueryAPI(void) { return EGL_OPENGL_ES_API; }
EXPORT EGLBoolean eglSwapInterval(EGLDisplay dpy, EGLint interval) {
    (void)dpy;
    LOG("eglSwapInterval %d", interval);
    return EGL_TRUE;
}
EXPORT EGLBoolean eglSurfaceAttrib(EGLDisplay dpy, EGLSurface s, EGLint attr, EGLint value) {
    (void)dpy;
    (void)s;
    (void)attr;
    (void)value;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglBindTexImage(EGLDisplay dpy, EGLSurface s, EGLint buffer) {
    (void)dpy;
    (void)s;
    (void)buffer;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglReleaseTexImage(EGLDisplay dpy, EGLSurface s, EGLint buffer) {
    (void)dpy;
    (void)s;
    (void)buffer;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglCopyBuffers(EGLDisplay dpy, EGLSurface s, void *target) {
    (void)dpy;
    (void)s;
    (void)target;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglWaitClient(void) { return EGL_TRUE; }
EXPORT EGLBoolean eglWaitGL(void) { return EGL_TRUE; }
EXPORT EGLBoolean eglWaitNative(EGLint engine) {
    (void)engine;
    return EGL_TRUE;
}
EXPORT EGLDisplay eglGetPlatformDisplay(EGLenum platform, void *native, const EGLint *attribs) {
    (void)platform;
    (void)native;
    (void)attribs;
    LOG("eglGetPlatformDisplay");
    return &g_mockDisplayObj;
}
EXPORT EGLSurface eglCreatePlatformWindowSurface(EGLDisplay dpy, EGLConfig config, void *win,
                                                 const EGLint *attribs) {
    return eglCreateWindowSurface(dpy, config, win, attribs);
}
EXPORT EGLSurface eglCreatePlatformWindowSurfaceEXT(EGLDisplay dpy, EGLConfig config, void *win,
                                                   const EGLint *attribs) {
    return eglCreateWindowSurface(dpy, config, win, attribs);
}
EXPORT EGLSurface eglCreatePbufferSurface(EGLDisplay dpy, EGLConfig config, const EGLint *attribs) {
    (void)dpy;
    (void)attribs;
    LOG("eglCreatePbufferSurface config=%d", cfgIndex(config));
    return &g_mockSurfaceObj;
}
EXPORT EGLSurface eglCreatePixmapSurface(EGLDisplay dpy, EGLConfig config, void *pixmap, const EGLint *attribs) {
    (void)dpy;
    (void)config;
    (void)pixmap;
    (void)attribs;
    return EGL_NO_SURFACE;
}
EXPORT EGLSurface eglCreatePlatformPixmapSurface(EGLDisplay dpy, EGLConfig config, void *pixmap,
                                                 const EGLint *attribs) {
    (void)dpy;
    (void)config;
    (void)pixmap;
    (void)attribs;
    return EGL_NO_SURFACE;
}
EXPORT EGLSurface eglCreatePlatformPixmapSurfaceEXT(EGLDisplay dpy, EGLConfig config, void *pixmap,
                                                    const EGLint *attribs) {
    (void)dpy;
    (void)config;
    (void)pixmap;
    (void)attribs;
    return EGL_NO_SURFACE;
}
EXPORT EGLSurface eglCreatePbufferFromClientBuffer(EGLDisplay dpy, EGLenum buftype, void *buffer, EGLConfig config,
                                                   const EGLint *attribs) {
    (void)dpy;
    (void)buftype;
    (void)buffer;
    (void)config;
    (void)attribs;
    return EGL_NO_SURFACE;
}
EXPORT void *eglCreateImage(EGLDisplay dpy, EGLContext ctx, EGLenum target, void *buffer, const EGLint *attribs) {
    (void)dpy;
    (void)ctx;
    (void)target;
    (void)buffer;
    (void)attribs;
    return NULL;
}
static void *mockCreateImageKHR(EGLDisplay dpy, EGLContext ctx, EGLenum target, void *buffer,
                                const EGLint *attribs) {
    return eglCreateImage(dpy, ctx, target, buffer, attribs);
}
#ifndef MOCKGPU_HIDE_CREATE_IMAGE
EXPORT void *eglCreateImageKHR(EGLDisplay dpy, EGLContext ctx, EGLenum target, void *buffer,
                               const EGLint *attribs) {
    return mockCreateImageKHR(dpy, ctx, target, buffer, attribs);
}
#endif
EXPORT EGLBoolean eglDestroyImage(EGLDisplay dpy, void *image) {
    (void)dpy;
    (void)image;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglDestroyImageKHR(EGLDisplay dpy, void *image) { return eglDestroyImage(dpy, image); }
EXPORT void *eglCreateSync(EGLDisplay dpy, EGLenum type, const EGLint *attribs) {
    (void)dpy;
    (void)type;
    (void)attribs;
    return (void *)&g_mockDisplayObj; /* any non-null id; nothing waits on it */
}
EXPORT void *eglCreateSyncKHR(EGLDisplay dpy, EGLenum type, const EGLint *attribs) {
    return eglCreateSync(dpy, type, attribs);
}
EXPORT void *eglCreateSync64KHR(EGLDisplay dpy, EGLenum type, const EGLAttrib *attribs) {
    (void)attribs;
    return eglCreateSync(dpy, type, NULL);
}
EXPORT EGLBoolean eglDestroySync(EGLDisplay dpy, void *sync) {
    (void)dpy;
    (void)sync;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglDestroySyncKHR(EGLDisplay dpy, void *sync) { return eglDestroySync(dpy, sync); }
EXPORT EGLint eglClientWaitSync(EGLDisplay dpy, void *sync, EGLint flags, uint64_t timeout) {
    (void)dpy;
    (void)sync;
    (void)flags;
    (void)timeout;
    return 0x30F7; /* EGL_CONDITION_SATISFIED */
}
EXPORT EGLint eglClientWaitSyncKHR(EGLDisplay dpy, void *sync, EGLint flags, uint64_t timeout) {
    return eglClientWaitSync(dpy, sync, flags, timeout);
}
EXPORT EGLBoolean eglWaitSync(EGLDisplay dpy, void *sync, EGLint flags) {
    (void)dpy;
    (void)sync;
    (void)flags;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglWaitSyncKHR(EGLDisplay dpy, void *sync, EGLint flags) { return eglWaitSync(dpy, sync, flags); }
EXPORT EGLBoolean eglGetSyncAttrib(EGLDisplay dpy, void *sync, EGLint attrib, EGLint *value) {
    (void)dpy;
    (void)sync;
    (void)attrib;
    if (value) *value = 0;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglGetSyncAttribKHR(EGLDisplay dpy, void *sync, EGLint attrib, EGLint *value) {
    return eglGetSyncAttrib(dpy, sync, attrib, value);
}
EXPORT EGLBoolean eglQueryContext(EGLDisplay dpy, EGLContext ctx, EGLint attribute, EGLint *value) {
    (void)dpy;
    (void)ctx;
    (void)attribute;
    if (value) *value = 0;
    return EGL_TRUE;
}
EXPORT EGLBoolean eglGetConfigs(EGLDisplay dpy, EGLConfig *configs, EGLint size, EGLint *num) {
    int i;
    (void)dpy;
    if (!configs) { /* a count query: glutin asks this before it picks */
        if (num) *num = 3;
        LOG("eglGetConfigs count query -> 3 configs");
        return EGL_TRUE;
    }
    for (i = 0; i < 3 && i < size; i++) configs[i] = &g_cfg[i];
    if (num) *num = i;
    LOG("eglGetConfigs size=%d -> %d configs", (int)size, i);
    return EGL_TRUE;
}

/* ── GBM ─────────────────────────────────────────────────────────────── */
typedef struct {
    uint32_t w, h, stride, format, handle;
    void *user;
    void (*destroy)(void *bo, void *data);
} MockBo;
static MockBo g_bos[3];
static int g_nextBo, g_locked, g_released;
static char g_dev, g_surf;

EXPORT void *gbm_create_device(int fd) {
    (void)fd;
    LOG("gbm_create_device");
    return &g_dev;
}
EXPORT void gbm_device_destroy(void *dev) { (void)dev; }
EXPORT void *gbm_surface_create(void *dev, uint32_t w, uint32_t h, uint32_t format, uint32_t flags) {
    char f[5];
    int i;
    (void)dev;
    LOG("gbm_surface_create %ux%u format=%s flags=0x%x", w, h, fcc(format, f), flags);
    g_gbmW = w;
    g_gbmH = h;
    for (i = 0; i < 3; i++) {
        memset(&g_bos[i], 0, sizeof g_bos[i]);
        g_bos[i].w = w;
        g_bos[i].h = h;
        g_bos[i].stride = w * 4;
        g_bos[i].format = format;
        g_bos[i].handle = 10u + (uint32_t)i;
    }
    g_gbmSurface = &g_surf;
    return &g_surf;
}
EXPORT void gbm_surface_destroy(void *surface) {
    int i;
    (void)surface;
    LOG("gbm_surface_destroy (locked %d, released %d)", g_locked, g_released);
    for (i = 0; i < 3; i++)
        if (g_bos[i].destroy) g_bos[i].destroy(&g_bos[i], g_bos[i].user);
}
EXPORT void *gbm_surface_lock_front_buffer(void *surface) {
    MockBo *bo = &g_bos[g_nextBo];
    (void)surface;
    g_nextBo = (g_nextBo + 1) % 3;
    g_locked++;
    return bo;
}
EXPORT void gbm_surface_release_buffer(void *surface, void *bo) {
    (void)surface;
    (void)bo;
    g_released++;
}
EXPORT uint32_t gbm_bo_get_width(void *bo) { return ((MockBo *)bo)->w; }
EXPORT uint32_t gbm_bo_get_height(void *bo) { return ((MockBo *)bo)->h; }
EXPORT uint32_t gbm_bo_get_stride(void *bo) { return ((MockBo *)bo)->stride; }
EXPORT uint32_t gbm_bo_get_format(void *bo) { return ((MockBo *)bo)->format; }
EXPORT uint64_t gbm_bo_get_handle(void *bo) { return ((MockBo *)bo)->handle; }
EXPORT void gbm_bo_set_user_data(void *bo, void *data, void (*destroy)(void *bo, void *data)) {
    ((MockBo *)bo)->user = data;
    ((MockBo *)bo)->destroy = destroy;
}
EXPORT void *gbm_bo_get_user_data(void *bo) { return ((MockBo *)bo)->user; }

/* ── libdrm ─────────────────────────────────────────────────────────── */
static ApakDrmModeInfo g_mode = { 74250, 1280, 1390, 1430, 1650, 0, 720, 725, 730, 750, 0, 60, 0,
                                  DRM_MODE_TYPE_PREFERRED, "1280x720" };
static uint32_t g_crtcIds[1] = { 41 }, g_connIds[1] = { 31 }, g_encIds[1] = { 51 };
static uint32_t g_nextFb = 100;
static void *g_pendingFlip;

EXPORT ApakDrmRes *drmModeGetResources(int fd) {
    static ApakDrmRes res;
    (void)fd;
    memset(&res, 0, sizeof res);
    res.count_crtcs = 1;
    res.crtcs = g_crtcIds;
    res.count_connectors = 1;
    res.connectors = g_connIds;
    res.count_encoders = 1;
    res.encoders = g_encIds;
    return &res;
}
EXPORT void drmModeFreeResources(ApakDrmRes *res) { (void)res; }
EXPORT ApakDrmConnector *drmModeGetConnector(int fd, uint32_t id) {
    static ApakDrmConnector c;
    (void)fd;
    if (id != 31) return NULL;
    memset(&c, 0, sizeof c);
    c.connector_id = 31;
    c.encoder_id = 51;
    c.connection = DRM_MODE_CONNECTED;
    c.count_modes = 1;
    c.modes = &g_mode;
    c.count_encoders = 1;
    c.encoders = g_encIds;
    return &c;
}
EXPORT void drmModeFreeConnector(ApakDrmConnector *c) { (void)c; }
EXPORT ApakDrmEncoder *drmModeGetEncoder(int fd, uint32_t id) {
    static ApakDrmEncoder e;
    (void)fd;
    if (id != 51) return NULL;
    memset(&e, 0, sizeof e);
    e.encoder_id = 51;
    e.crtc_id = 41;
    e.possible_crtcs = 1;
    return &e;
}
EXPORT void drmModeFreeEncoder(ApakDrmEncoder *e) { (void)e; }
EXPORT ApakDrmCrtc *drmModeGetCrtc(int fd, uint32_t id) {
    static ApakDrmCrtc crtc;
    (void)fd;
    LOG("drmModeGetCrtc crtc=%u (saving what the hub shows)", id);
    memset(&crtc, 0, sizeof crtc);
    crtc.crtc_id = id;
    crtc.buffer_id = 7;
    crtc.width = 1280;
    crtc.height = 720;
    crtc.mode_valid = 1;
    crtc.mode = g_mode;
    return &crtc;
}
EXPORT void drmModeFreeCrtc(ApakDrmCrtc *c) { (void)c; }
EXPORT int drmModeAddFB2(int fd, uint32_t w, uint32_t h, uint32_t format, const uint32_t handles[4],
                         const uint32_t pitches[4], const uint32_t offsets[4], uint32_t *fb, uint32_t flags) {
    char f[5];
    (void)fd;
    (void)offsets;
    (void)flags;
    *fb = g_nextFb++;
    LOG("drmModeAddFB2 %ux%u format=%s handle=%u pitch=%u -> fb %u", w, h, fcc(format, f), handles[0], pitches[0], *fb);
    return 0;
}
EXPORT int drmModeAddFB(int fd, uint32_t w, uint32_t h, uint8_t depth, uint8_t bpp, uint32_t pitch, uint32_t handle,
                        uint32_t *fb) {
    (void)fd;
    *fb = g_nextFb++;
    LOG("drmModeAddFB %ux%u depth=%u bpp=%u pitch=%u handle=%u -> fb %u", w, h, depth, bpp, pitch, handle, *fb);
    return 0;
}
EXPORT int drmModeRmFB(int fd, uint32_t fb) {
    (void)fd;
    LOG("drmModeRmFB fb=%u", fb);
    return 0;
}
EXPORT int drmModeSetCrtc(int fd, uint32_t crtc, uint32_t fb, uint32_t x, uint32_t y, uint32_t *connectors, int count,
                          ApakDrmModeInfo *mode) {
    (void)fd;
    (void)x;
    (void)y;
    LOG("drmModeSetCrtc crtc=%u fb=%u connector=%u count=%d mode=%s", crtc, fb, connectors ? connectors[0] : 0, count,
        mode ? mode->name : "(none)");
    return 0;
}
EXPORT int drmModePageFlip(int fd, uint32_t crtc, uint32_t fb, uint32_t flags, void *userData) {
    (void)fd;
    LOG("drmModePageFlip crtc=%u fb=%u flags=%u", crtc, fb, flags);
    g_pendingFlip = userData;
    return 0;
}
EXPORT int drmHandleEvent(int fd, ApakDrmEventContext *ctx) {
    void *data = g_pendingFlip;
    g_pendingFlip = NULL;
    if (data && ctx && ctx->version >= 2 && ctx->page_flip_handler) ctx->page_flip_handler(fd, 0, 0, 0, data);
    return 0;
}
