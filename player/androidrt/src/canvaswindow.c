/* canvaswindow.c — one SDL2 window with a streaming texture (see
 * canvaswindow.h). SDL2 is resolved at run time through apak_sdlLoad, the
 * same loader the GL present path uses, so this file adds no link dependency
 * and a device whose firmware has no SDL2 still runs everything else.
 */
#define _GNU_SOURCE
#include "canvaswindow.h"

#include <stdio.h>
#include <string.h>

#include "sdlhost.h"

#if !defined(_WIN32)
#include <dlfcn.h>
#endif

/* SDL2 constants (SDL_pixels.h / SDL_render.h), unchanged since 2.0.0. */
#define CW_PIXELFORMAT_ARGB8888 0x16362004u
#define CW_TEXTUREACCESS_STREAMING 1
#define CW_RENDERER_SOFTWARE 0x1u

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
    apak_canvasWindowClose();
    CW.window = CW.CreateWindow("JukaHub Android app", APAK_SDL_WINDOWPOS_UNDEFINED, APAK_SDL_WINDOWPOS_UNDEFINED, w, h,
                                APAK_SDL_WINDOW_FULLSCREEN_DESKTOP);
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

void apak_canvasWindowFrame(const uint32_t *px, int w, int h) {
    if (!px || !CW.window || !CW.texture) return;
    if (w != CW.w || h != CW.h) {
        char why[128];
        if (!apak_canvasWindowOpen(w, h, why, sizeof why)) return;
    }
    if (CW.UpdateTexture(CW.texture, NULL, px, w * 4) != 0) return;
    if (CW.SetRenderDrawColor) CW.SetRenderDrawColor(CW.renderer, 0, 0, 0, 255);
    CW.RenderClear(CW.renderer);
    CW.RenderCopy(CW.renderer, CW.texture, NULL, NULL);
    CW.RenderPresent(CW.renderer);
}

#else /* _WIN32 */

int apak_canvasWindowOpen(int w, int h, char *why, unsigned cap) {
    (void)w;
    (void)h;
    if (why && cap) snprintf(why, cap, "the Java UI window needs the Linux runtime this build is not");
    return 0;
}

void apak_canvasWindowFrame(const uint32_t *px, int w, int h) {
    (void)px;
    (void)w;
    (void)h;
}

#endif
