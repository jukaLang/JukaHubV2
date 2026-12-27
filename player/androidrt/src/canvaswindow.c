/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* canvaswindow.c — one SDL2 window with a streaming texture (see
 * canvaswindow.h). SDL2 is resolved at run time through apak_sdlLoad, the
 * same loader the GL present path uses, so this file adds no link dependency
 * and a device whose firmware has no SDL2 still runs everything else.
 */
#define _GNU_SOURCE
#include "canvaswindow.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "sdlhost.h"
#include "shotflash.h"

#if !defined(_WIN32)
#include <dlfcn.h>
#endif

/* SDL2 constants (SDL_pixels.h / SDL_render.h), unchanged since 2.0.0. */
#define CW_PIXELFORMAT_ARGB8888 0x16362004u
#define CW_TEXTUREACCESS_STREAMING 1
#define CW_RENDERER_SOFTWARE 0x1u
/* SDL_blendmode.h, unchanged since 2.0.0. */
#define CW_BLENDMODE_NONE 0
#define CW_BLENDMODE_BLEND 1

#if !defined(_WIN32)
typedef struct ApakSdlWindow CWWindow; /* SDL_Window */
typedef void CWRenderer;               /* SDL_Renderer */
typedef void CWTexture;                /* SDL_Texture  */

typedef int (*PFN_InitSubSystem)(uint32_t);
typedef const char *(*PFN_GetError)(void);
typedef CWWindow *(*PFN_CreateWindow)(const char *, int, int, int, int, uint32_t);
typedef void (*PFN_DestroyWindow)(CWWindow *);
typedef CWRenderer *(*PFN_CreateRenderer)(CWWindow *, int, uint32_t);
typedef void (*PFN_DestroyRenderer)(CWRenderer *);
typedef CWTexture *(*PFN_CreateTexture)(CWRenderer *, uint32_t, int, int, int);
typedef void (*PFN_DestroyTexture)(CWTexture *);
typedef int (*PFN_UpdateTexture)(CWTexture *, const void *, const void *, int);
typedef int (*PFN_RenderClear)(CWRenderer *);
typedef int (*PFN_RenderCopy)(CWRenderer *, CWTexture *, const void *, const void *);
typedef void (*PFN_RenderPresent)(CWRenderer *);
typedef int (*PFN_SetRenderDrawColor)(CWRenderer *, uint8_t, uint8_t, uint8_t, uint8_t);
typedef int (*PFN_SetRenderDrawBlendMode)(CWRenderer *, int);
typedef int (*PFN_RenderFillRect)(CWRenderer *, const void *);
typedef int (*PFN_RenderReadPixels)(CWRenderer *, const void *, uint32_t, void *, int);
typedef int (*PFN_LockTexture)(CWTexture *, const void *, void **, int *);
typedef void (*PFN_UnlockTexture)(CWTexture *);

static struct {
    void *lib;
    CWWindow *window;
    CWRenderer *renderer;
    CWTexture *texture;
    int w, h;
    PFN_CreateWindow CreateWindow;
    PFN_DestroyWindow DestroyWindow;
    PFN_CreateRenderer CreateRenderer;
    PFN_DestroyRenderer DestroyRenderer;
    PFN_CreateTexture CreateTexture;
    PFN_DestroyTexture DestroyTexture;
    PFN_UpdateTexture UpdateTexture;
    PFN_RenderClear RenderClear;
    PFN_RenderCopy RenderCopy;
    PFN_RenderPresent RenderPresent;
    PFN_SetRenderDrawColor SetRenderDrawColor;
    PFN_SetRenderDrawBlendMode SetRenderDrawBlendMode;
    PFN_RenderFillRect RenderFillRect;
    PFN_RenderReadPixels RenderReadPixels;
    PFN_LockTexture LockTexture;
    PFN_UnlockTexture UnlockTexture;
} CW;
#endif

int apak_canvasWindowUp(void) {
#if defined(_WIN32)
    return 0;
#else
    return CW.window != NULL;
#endif
}

const char *apak_canvasWindowDriver(void) {
#if defined(_WIN32)
    return "";
#else
    static char name[256];
    if (!CW.lib) return "";
    snprintf(name, sizeof name, "%s", "firmware SDL2");
    return name;
#endif
}

void apak_canvasWindowClose(void) {
#if !defined(_WIN32)
    if (CW.texture && CW.DestroyTexture) CW.DestroyTexture(CW.texture);
    if (CW.renderer && CW.DestroyRenderer) CW.DestroyRenderer(CW.renderer);
    if (CW.window && CW.DestroyWindow) CW.DestroyWindow(CW.window);
    CW.texture = NULL;
    CW.renderer = NULL;
    CW.window = NULL;
    CW.w = CW.h = 0;
#endif
}

#if !defined(_WIN32)

static void *cwSym(const char *name) { return dlsym(CW.lib, name); }

static int cwLoad(void) {
    static int tried;
    ApakSdl sdl;
    char why[256];
    if (CW.lib) return 1;
    if (tried) return 0;
    tried = 1;
    memset(&sdl, 0, sizeof sdl);
    why[0] = '\0';
    /* The same library choice the present layer makes: no copy another
     * package left on the library path can stand in for the firmware's. */
    if (!apak_sdlLoad(&sdl, 1, why, sizeof why)) {
        fprintf(stderr, "[androidrt] Java UI window: no SDL2 to open it with: %s\n", why[0] ? why : "not found");
        return 0;
    }
    CW.lib = sdl.lib;
    CW.CreateWindow = (PFN_CreateWindow)cwSym("SDL_CreateWindow");
    CW.DestroyWindow = (PFN_DestroyWindow)cwSym("SDL_DestroyWindow");
    CW.CreateRenderer = (PFN_CreateRenderer)cwSym("SDL_CreateRenderer");
    CW.DestroyRenderer = (PFN_DestroyRenderer)cwSym("SDL_DestroyRenderer");
    CW.CreateTexture = (PFN_CreateTexture)cwSym("SDL_CreateTexture");
    CW.DestroyTexture = (PFN_DestroyTexture)cwSym("SDL_DestroyTexture");
    CW.UpdateTexture = (PFN_UpdateTexture)cwSym("SDL_UpdateTexture");
    CW.RenderClear = (PFN_RenderClear)cwSym("SDL_RenderClear");
    CW.RenderCopy = (PFN_RenderCopy)cwSym("SDL_RenderCopy");
    CW.RenderPresent = (PFN_RenderPresent)cwSym("SDL_RenderPresent");
    CW.SetRenderDrawColor = (PFN_SetRenderDrawColor)cwSym("SDL_SetRenderDrawColor");
    CW.SetRenderDrawBlendMode = (PFN_SetRenderDrawBlendMode)cwSym("SDL_SetRenderDrawBlendMode");
    CW.RenderFillRect = (PFN_RenderFillRect)cwSym("SDL_RenderFillRect");
    CW.RenderReadPixels = (PFN_RenderReadPixels)cwSym("SDL_RenderReadPixels");
    CW.LockTexture = (PFN_LockTexture)cwSym("SDL_LockTexture");
    CW.UnlockTexture = (PFN_UnlockTexture)cwSym("SDL_UnlockTexture");
    if (!CW.CreateWindow || !CW.CreateRenderer || !CW.CreateTexture || !CW.UpdateTexture || !CW.RenderCopy ||
        !CW.RenderPresent) {
        fprintf(stderr, "[androidrt] Java UI window: this SDL2 has no software renderer path (no "
                        "SDL_CreateRenderer/SDL_CreateTexture)\n");
        CW.lib = NULL;
        return 0;
    }
    /* SDL's own init; the GL present path may already have done it, which is
     * why the return value is not treated as fatal. */
    {
        PFN_InitSubSystem init = (PFN_InitSubSystem)cwSym("SDL_InitSubSystem");
        if (init) init(APAK_SDL_INIT_VIDEO);
    }
    return 1;
}

int apak_canvasWindowOpen(int w, int h, char *why, unsigned cap) {
    if (why && cap) why[0] = '\0';
    if (w < 1 || h < 1) {
        if (why && cap) snprintf(why, cap, "no panel size to open a window at");
        return 0;
    }
    if (CW.window && CW.w == w && CW.h == h) return 1;
    if (!cwLoad()) {
        if (why && cap) snprintf(why, cap, "the firmware has no SDL2 to open a window with");
        return 0;
    }
    /* Fullscreen on a handheld: the panel is the framebuffer, so the texture
     * lands 1:1. ANDROIDPAK_JAVA_WINDOW=windowed asks for an ordinary window
     * instead, which is what a desktop run wants (fullscreen-desktop would
     * scale a small framebuffer up to the monitor) and what the smoke suite
     * needs to read the window back pixel for pixel. */
    {
        const char *mode = getenv("ANDROIDPAK_JAVA_WINDOW");
        uint32_t flags = APAK_SDL_WINDOW_FULLSCREEN_DESKTOP;
        if (mode && strcmp(mode, "windowed") == 0) flags = 0;
        apak_canvasWindowClose();
        CW.window = CW.CreateWindow("JukaHub Android app", APAK_SDL_WINDOWPOS_UNDEFINED,
                                    APAK_SDL_WINDOWPOS_UNDEFINED, w, h, flags);
    }
    if (!CW.window) {
        if (why && cap) snprintf(why, cap, "SDL_CreateWindow(%dx%d) failed", w, h);
        return 0;
    }
    CW.renderer = CW.CreateRenderer(CW.window, -1, CW_RENDERER_SOFTWARE);
    if (!CW.renderer) {
        if (why && cap) snprintf(why, cap, "SDL_CreateRenderer failed");
        apak_canvasWindowClose();
        return 0;
    }
    CW.texture = CW.CreateTexture(CW.renderer, CW_PIXELFORMAT_ARGB8888, CW_TEXTUREACCESS_STREAMING, w, h);
    if (!CW.texture) {
        if (why && cap) snprintf(why, cap, "SDL_CreateTexture(%dx%d) failed", w, h);
        apak_canvasWindowClose();
        return 0;
    }
    CW.w = w;
    CW.h = h;
    fprintf(stderr, "[androidrt] Java UI window: %dx%d through %s\n", w, h, apak_canvasWindowDriver());
    return 1;
}

/* The screenshot flash over the frame just drawn (shotflash.c). SDL blends,
 * so the whole ease-out curve is one fill — where the renderer is the
 * firmware's software one and carries neither call, the flash is simply not
 * drawn rather than the window failing to open. flash is what
 * apak_shotFlashTick answered for this frame. */
static void cwFlash(int w, int h, int flash) {
    struct SdlRect { int x, y, w, h; } fr;
    float a;
    if (!flash || !CW.RenderFillRect || !CW.SetRenderDrawBlendMode || !CW.SetRenderDrawColor) return;
    a = apak_shotFlashAlpha();
    if (a <= 0.0f) return;
    fr.x = 0;
    fr.y = 0;
    fr.w = w;
    fr.h = h;
    CW.SetRenderDrawBlendMode(CW.renderer, CW_BLENDMODE_BLEND);
    CW.SetRenderDrawColor(CW.renderer, 255, 255, 255, (uint8_t)(255.0f * a + 0.5f));
    CW.RenderFillRect(CW.renderer, &fr);
    CW.SetRenderDrawColor(CW.renderer, 0, 0, 0, 255);
    CW.SetRenderDrawBlendMode(CW.renderer, CW_BLENDMODE_NONE);
}

/* The present itself: clear the target, put the texture up, lay the flash
 * over it, show it. */
static void cwPresent(int w, int h, int flash) {
    if (CW.SetRenderDrawColor) CW.SetRenderDrawColor(CW.renderer, 0, 0, 0, 255);
    CW.RenderClear(CW.renderer);
    CW.RenderCopy(CW.renderer, CW.texture, NULL, NULL);
    cwFlash(w, h, flash);
    CW.RenderPresent(CW.renderer);
}

void apak_canvasWindowFrameRect(const uint32_t *px, int w, int h, int l, int t, int r, int b) {
    struct SdlRect { int x, y, w, h; } rc;
    if (!px || !CW.window || !CW.texture) return;
    if (w != CW.w || h != CW.h) {
        char why[128];
        if (!apak_canvasWindowOpen(w, h, why, sizeof why)) return;
    }
    if (l < 0) l = 0;
    if (t < 0) t = 0;
    if (r > w) r = w;
    if (b > h) b = h;
    if (r <= l || b <= t) return;
    rc.x = l;
    rc.y = t;
    rc.w = r - l;
    rc.h = b - t;
    /* Upload through SDL's streaming API: lock the rectangle, copy its rows,
     * unlock. SDL_UpdateTexture(texture, rect, …) looks like the same thing and
     * is not — measured against SDL 2.30's software renderer by reading the
     * target back, a sub-rectangle updated that way landed only its first row
     * (and a whole frame no rectangle at all unless the pointer was the frame
     * start), which is a corrupted screen that no framebuffer test can see. The
     * lock/unlock path is the one SDL documents for streaming textures and the
     * one the same read-back proves exact: every row, every edge. */
    if (CW.LockTexture && CW.UnlockTexture) {
        void *dst = NULL;
        int dpitch = 0, row;
        if (CW.LockTexture(CW.texture, &rc, &dst, &dpitch) != 0 || !dst) return;
        for (row = 0; row < rc.h; row++)
            memcpy((uint8_t *)dst + (size_t)row * (size_t)dpitch, px + (size_t)(t + row) * (size_t)w + (size_t)l,
                   (size_t)rc.w * sizeof(uint32_t));
        CW.UnlockTexture(CW.texture);
    } else if (CW.UpdateTexture(CW.texture, NULL, px, w * 4) != 0) {
        return;
    }
    cwPresent(w, h, apak_shotFlashTick());
}

/* Present the frame the runner is already holding without uploading it
 * again: an app that drew nothing still owes the screenshot flash a frame,
 * or the press that saved its screen shows nothing on it. 1 when a frame went
 * out for that reason, 0 with the window down or no flash on. */
int apak_canvasWindowPresent(void) {
    if (!CW.window || !CW.texture) return 0;
    if (!apak_shotFlashTick()) return 0;
    cwPresent(CW.w, CW.h, 1);
    return 1;
}

void apak_canvasWindowFrame(const uint32_t *px, int w, int h) {
    apak_canvasWindowFrameRect(px, w, h, 0, 0, w, h);
}

int apak_canvasWindowReadBack(uint32_t *out, int w, int h) {
    struct SdlRect { int x, y, w, h; } rc;
    if (!out || w < 1 || h < 1 || !CW.renderer || !CW.RenderReadPixels) return 0;
    if (CW.w != w || CW.h != h) return 0;
    rc.x = 0;
    rc.y = 0;
    rc.w = w;
    rc.h = h;
    return CW.RenderReadPixels(CW.renderer, &rc, CW_PIXELFORMAT_ARGB8888, out, w * 4) == 0;
}

#else /* _WIN32 */

int apak_canvasWindowOpen(int w, int h, char *why, unsigned cap) {
    (void)w;
    (void)h;
    if (why && cap) snprintf(why, cap, "the Java UI window needs the Linux runtime this build is not");
    return 0;
}

void apak_canvasWindowFrameRect(const uint32_t *px, int w, int h, int l, int t, int r, int b) {
    (void)px;
    (void)w;
    (void)h;
    (void)l;
    (void)t;
    (void)r;
    (void)b;
}

void apak_canvasWindowFrame(const uint32_t *px, int w, int h) {
    apak_canvasWindowFrameRect(px, w, h, 0, 0, w, h);
}

int apak_canvasWindowPresent(void) { return 0; }

int apak_canvasWindowReadBack(uint32_t *out, int w, int h) {
    (void)out;
    (void)w;
    (void)h;
    return 0;
}

#endif
