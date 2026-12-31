/* What a partial present actually puts on the window.
 *
 * The runner no longer uploads the whole 1280x720 frame: jnibase.c names the
 * rectangle that changed and canvaswindow.c hands SDL only that rectangle,
 * with the rectangle's own top-left as the pixel pointer and its own width as
 * the pitch. Get any of the three wrong (pointer, pitch, an exclusive edge off
 * by one) and the window shows the right pixels in the wrong place while every
 * test that looks at the framebuffer alone still passes.
 *
 * So this drives the real window: the real jnibase canvas, the real frame
 * delta, the real apak_canvasWindowFrameRect over the firmware's SDL2, opened
 * on SDL's dummy video driver so it runs headless. For every frame it reads
 * the window back, then presents the very same frame in full and reads that
 * back too, and requires the two to be pixel-identical — the partial present
 * must leave the window showing exactly what a full one would.
 *
 * Covered: one changed rect, three disjoint rects in one frame, a change in
 * each corner and every extreme edge, a change narrower than a row (one row
 * and one column), a change under an active clip, a change under an active
 * translation, a scroll-like shift of the framebuffer, and a frame that
 * changes nothing at all. */
#include <dlfcn.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "actbridge.h"
#include "canvaswindow.h"

void runner_requestExit(ActivityRunner *r, int c) { (void)r; (void)c; }
/* android_surfaceProbe comes from surface.c, which the window's own loader is
 * part of (apak_sdlLoad) — this test links the present path whole. */

extern uint32_t *androidrt_canvas_get_pixels(int *w, int *h);
extern int androidrt_canvas_resize(int w, int h);
extern void androidrt_canvas_drawColor(uint32_t color);
extern void androidrt_canvas_drawRect(int l, int t, int r, int b, uint32_t color);
extern void androidrt_canvas_clipRect(int l, int t, int r, int b);
extern void androidrt_canvas_translate(float tx, float ty);
extern int androidrt_canvas_save(void);
extern void androidrt_canvas_restore(void);
extern int androidrt_canvas_frameDelta(int *l, int *t, int *r, int *b);
extern void androidrt_canvas_frameMark(int l, int t, int r, int b);

#define W 96
#define H 64
#define BG 0xFF101820u
#define RED 0xFFE01010u
#define GREEN 0xFF10C040u
#define BLUE 0xFF2040E0u
#define YELLOW 0xFFFFD000u

static uint32_t shown[W * H];   /* the window after a partial present */
static uint32_t whole[W * H];   /* the window after a full present   */
static int checks, fails, presented, skipped;

static uint32_t *fb(void) {
    int w = 0, h = 0;
    uint32_t *px = androidrt_canvas_get_pixels(&w, &h);
    if (!px || w != W || h != H) {
        printf("FAIL: framebuffer is %dx%d, not %dx%d\n", w, h, W, H);
        exit(1);
    }
    return px;
}

static void reportDiff(const char *what, const uint32_t *a, const uint32_t *b, const char *names) {
    int x, y, n = 0, firstX = -1, firstY = -1;
    uint32_t firstA = 0, firstB = 0;
    for (y = 0; y < H; y++)
        for (x = 0; x < W; x++) {
            if (a[y * W + x] == b[y * W + x]) continue;
            if (!n) {
                firstX = x;
                firstY = y;
                firstA = a[y * W + x];
                firstB = b[y * W + x];
            }
            n++;
        }
    printf("FAIL: %s: %s differ in %d of %d pixels; first at (%d,%d): %s=%08x %s=%08x\n",
           what, names, n, W * H, firstX, firstY, names, firstA, names, firstB);
}

/* One frame, presented exactly the way runner.c does it: ask what changed,
 * upload only that, mark it. Then read the window, present the whole frame,
 * read it again, and require the two windows identical (and equal to the
 * framebuffer, so a stale region cannot cancel out on both sides). */
static void frame(const char *what) {
    int l = 0, t = 0, r = 0, b = 0;
    uint32_t *px = fb();
    checks++;
    if (androidrt_canvas_frameDelta(&l, &t, &r, &b)) {
        if (l < 0 || t < 0 || r > W || b > H || r <= l || b <= t) {
            printf("FAIL: %s: delta (%d,%d,%d,%d) is not inside %dx%d\n", what, l, t, r, b, W, H);
            fails++;
            return;
        }
        apak_canvasWindowFrameRect(px, W, H, l, t, r, b);
        androidrt_canvas_frameMark(l, t, r, b);
        presented++;
    } else {
        skipped++;
    }
    if (!apak_canvasWindowReadBack(shown, W, H)) {
        printf("FAIL: %s: could not read the window back\n", what);
        fails++;
        return;
    }
    apak_canvasWindowFrame(px, W, H);
    if (!apak_canvasWindowReadBack(whole, W, H)) {
        printf("FAIL: %s: could not read the window back after a full present\n", what);
        fails++;
        return;
    }
    if (getenv("PRESENT_DEBUG"))
        printf("[debug] %s: delta (%d,%d,%d,%d) fb(40,20)=%08x shown=%08x whole=%08x shown[0]=%08x whole[0]=%08x\n",
               what, l, t, r, b, px[20 * W + 40], shown[20 * W + 40], whole[20 * W + 40], shown[0], whole[0]);
    if (memcmp(shown, whole, sizeof shown) != 0) {
        reportDiff(what, whole, shown, "partial/full");
        fails++;
        return;
    }
    if (memcmp(whole, px, sizeof whole) != 0) {
        reportDiff(what, px, whole, "framebuffer/full");
        fails++;
    }
}

int main(void) {
    void *sdl;
    int (*sdlInit)(uint32_t);
    char why[200];
    uint32_t *px;

    /* SDL's dummy driver: a real window, a real software renderer, no display.
     * The runtime's own loader picks the library up from ANDROIDPAK_SDL_LIB.
     * ANDROIDPAK_JAVA_WINDOW=windowed asks for an ordinary window, because a
     * fullscreen-desktop one is the size of the monitor here and SDL would
     * scale this small framebuffer up — the read-back must be 1:1 to compare. */
    setenv("SDL_VIDEODRIVER", "dummy", 0);
    setenv("ANDROIDPAK_SDL_LIB", "libSDL2-2.0.so.0", 1);
    setenv("ANDROIDPAK_JAVA_WINDOW", "windowed", 1);
    sdl = dlopen("libSDL2-2.0.so.0", RTLD_NOW | RTLD_GLOBAL);
    if (!sdl) {
        printf("SKIP: no SDL2 to open a window with: %s\n", dlerror());
        return 0;
    }
    sdlInit = (int (*)(uint32_t))dlsym(sdl, "SDL_Init");
    if (!sdlInit || sdlInit(0x20 /* SDL_INIT_VIDEO */) != 0) {
        printf("SKIP: SDL2 could not start its video subsystem\n");
        return 0;
    }

    androidrt_canvas_resize(W, H);
    why[0] = '\0';
    if (!apak_canvasWindowOpen(W, H, why, sizeof why)) {
        printf("SKIP: no window to present into: %s\n", why[0] ? why : "SDL2 refused one");
        return 0;
    }
    px = fb();
    androidrt_canvas_drawColor(BG);
    frame("the first frame");

    /* One rectangle in the middle. */
    androidrt_canvas_drawRect(40, 20, 50, 26, RED);
    frame("one changed rect");
    checks++;
    if (px[20 * W + 40] != RED || px[20 * W + 39] != BG) {
        printf("FAIL: one changed rect: the framebuffer itself is wrong\n");
        fails++;
    }

    /* Three disjoint rectangles in a single frame: the delta is their bounding
     * box, so the unchanged gap between them is uploaded too — and must land
     * exactly, still leaving the gap a gap. */
    androidrt_canvas_drawRect(4, 4, 8, 8, GREEN);
    androidrt_canvas_drawRect(60, 30, 66, 34, BLUE);
    androidrt_canvas_drawRect(80, 50, 84, 54, YELLOW);
    frame("three disjoint rects");
    checks++;
    if (px[6 * W + 50] != BG) {
        printf("FAIL: three disjoint rects: the gap between them was painted\n");
        fails++;
    }

    /* Every corner, one pixel each: an exclusive edge off by one shows up here
     * and nowhere else. */
    androidrt_canvas_drawRect(0, 0, 1, 1, RED);
    frame("top-left pixel");
    checks++;
    {
        int l = -1, t = -1, r = -1, b = -1;
        androidrt_canvas_drawRect(W - 1, 0, W, 1, GREEN);
        if (androidrt_canvas_frameDelta(&l, &t, &r, &b) && l == W - 1 && t == 0 && r == W && b == 1) {
            apak_canvasWindowFrameRect(px = fb(), W, H, l, t, r, b);
            androidrt_canvas_frameMark(l, t, r, b);
            presented++;
            if (!apak_canvasWindowReadBack(shown, W, H)) {
                printf("FAIL: top-right pixel: no read-back\n");
                fails++;
            } else {
                apak_canvasWindowFrame(fb(), W, H);
                if (!apak_canvasWindowReadBack(whole, W, H) || memcmp(shown, whole, sizeof shown) != 0) {
                    reportDiff("top-right pixel", whole, shown, "partial/full");
                    fails++;
                } else if (whole[0 * W + (W - 1)] != GREEN || whole[0 * W + (W - 2)] != BG || whole[1 * W + (W - 1)] != BG) {
                    printf("FAIL: top-right pixel: the window does not show it\n");
                    fails++;
                }
            }
        } else {
            printf("FAIL: top-right pixel: delta is (%d,%d,%d,%d), not (%d,0,%d,1)\n", l, t, r, b, W - 1, W);
            fails++;
        }
    }
    androidrt_canvas_drawRect(0, H - 1, 1, H, BLUE);
    frame("bottom-left pixel");
    androidrt_canvas_drawRect(W - 1, H - 1, W, H, YELLOW);
    frame("bottom-right pixel");
    checks++;
    if (px[(H - 1) * W + (W - 1)] != YELLOW) {
        printf("FAIL: bottom-right pixel: the framebuffer itself is wrong\n");
        fails++;
    }

    /* A change narrower than a row: one row of five pixels, and one column
     * five tall at the far right edge. */
    androidrt_canvas_drawRect(20, 40, 25, 41, RED);
    frame("one row");
    androidrt_canvas_drawRect(W - 1, 30, W, 35, GREEN);
    frame("one column at the right edge");

    /* A change under an active clip: the clip cuts the drawn rect, so it must
     * also cut what is presented. */
    androidrt_canvas_save();
    androidrt_canvas_clipRect(10, 10, 20, 20);
    androidrt_canvas_drawRect(0, 0, 60, 60, BLUE);
    frame("a change under a clip");
    checks++;
    if (px[12 * W + 12] != BLUE || px[12 * W + 30] != BG) {
        printf("FAIL: a change under a clip: the clip did not cut the fill\n");
        fails++;
    }
    androidrt_canvas_restore();

    /* A change under an active translation. */
    androidrt_canvas_save();
    androidrt_canvas_translate(3.0f, 2.0f);
    androidrt_canvas_drawRect(60, 40, 62, 42, YELLOW);
    frame("a change under a translation");
    checks++;
    if (px[42 * W + 63] != YELLOW || px[40 * W + 60] != BG) {
        printf("FAIL: a change under a translation: the rect is not where it was drawn\n");
        fails++;
    }
    androidrt_canvas_restore();

    /* Nothing drew: the delta is empty and the window keeps showing the frame
     * it already had (which is why it must still match the framebuffer). */
    {
        int l = -1, t = -1, r = -1, b = -1;
        checks++;
        if (androidrt_canvas_frameDelta(&l, &t, &r, &b)) {
            printf("FAIL: an unchanged frame still reported a delta (%d,%d,%d,%d)\n", l, t, r, b);
            fails++;
        }
    }
    frame("an unchanged frame");

    /* A scroll: three rows moved up the whole width, the bottom band refilled.
     * This is the shape a list does, and it is the widest delta of the run. */
    {
        uint32_t *p = fb();
        memmove(p, p + 3 * W, (size_t)(H - 3) * W * sizeof(uint32_t));
        for (int i = 0; i < 3 * W; i++) p[(H - 3) * W + i] = 0xFF404040u;
    }
    frame("a scrolled framebuffer");

    /* A rectangle flush against the far edge. */
    androidrt_canvas_drawRect(W - 4, H - 4, W, H, RED);
    frame("a rect at the far corner");

    apak_canvasWindowClose();
    printf("%d frames presented partially, %d with nothing changed, %d checks\n", presented, skipped, checks);
    if (fails) {
        printf("FAIL: %d of %d window present checks failed\n", fails, checks);
        return 1;
    }
    printf("SUCCESS: %d window present checks, 0 failed\n", checks);
    return 0;
}
