/* The canvas fast paths and the frame delta the window presenter relies on.
 *
 * jnibase.c fills an untransformed drawRect a row at a time instead of per
 * pixel, and compares each frame against the last presented one so the runner
 * uploads only the changed rectangle (or nothing at all). Both are easy to get
 * subtly wrong — a clipped row that runs one pixel too far, or a delta that
 * forgets a corner — so this pins the exact rectangle and the exact pixels. */
#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include "actbridge.h"

void runner_requestExit(ActivityRunner *r, int c) { (void)r; (void)c; }
int android_surfaceProbe(int width, int height, int *works) { (void)width;(void)height;if(works)*works=0;return 0; }

extern uint32_t *androidrt_canvas_get_pixels(int *w, int *h);
extern void androidrt_canvas_resize(int w, int h);
extern void androidrt_canvas_drawColor(uint32_t color);
extern void androidrt_canvas_drawRect(int l, int t, int r, int b, uint32_t color);
extern void androidrt_canvas_clipRect(int l, int t, int r, int b);
extern void androidrt_canvas_translate(float tx, float ty);
extern void androidrt_canvas_setStroke(int on);
extern int androidrt_canvas_save(void);
extern void androidrt_canvas_restore(void);
extern int androidrt_canvas_frameDelta(int *l, int *t, int *r, int *b);
extern void androidrt_canvas_frameMark(int l, int t, int r, int b);

static int checks, fails;

static void check(int cond, const char *what) {
    checks++;
    if (!cond) {
        printf("FAIL: %s\n", what);
        fails++;
    }
}

/* One frame's worth: ask what changed and return whether the rectangle is the
 * one the test expects (l/t/r/b as -1 means "do not care"). */
static int deltaIs(int wantL, int wantT, int wantR, int wantB) {
    int l = -1, t = -1, r = -1, b = -1;
    int changed = androidrt_canvas_frameDelta(&l, &t, &r, &b);
    if (!changed) return 0;
    if (wantL >= 0 && l != wantL) return 0;
    if (wantT >= 0 && t != wantT) return 0;
    if (wantR >= 0 && r != wantR) return 0;
    if (wantB >= 0 && b != wantB) return 0;
    return 1;
}

int main(void) {
    int w = 0, h = 0;
    uint32_t *px;

    androidrt_canvas_resize(64, 48);
    px = androidrt_canvas_get_pixels(&w, &h);
    if (!px || w != 64 || h != 48) {
        printf("FAIL: no framebuffer at 64x48\n");
        return 1;
    }

    /* The first frame has nothing to compare against, so all of it changed. */
    androidrt_canvas_drawColor(0xFF102030u);
    check(deltaIs(0, 0, 64, 48), "the first frame presents the whole framebuffer");
    androidrt_canvas_frameMark(0, 0, 64, 48);
    check(!deltaIs(-1, -1, -1, -1), "an unchanged frame presents nothing");

    /* One rectangle: the delta is exactly that rectangle, not the whole frame. */
    androidrt_canvas_drawRect(10, 12, 20, 18, 0xFFFF0000u);
    check(deltaIs(10, 12, 20, 18), "a drawn rect is the whole delta");
    check(px[12 * w + 10] == 0xFFFF0000u, "the fast path fills the rect's first row");
    check(px[17 * w + 19] == 0xFFFF0000u, "the fast path fills the rect's last pixel (exclusive bottom right)");
    check(px[12 * w + 9] == 0xFF102030u, "the fast path does not paint left of the rect");
    check(px[18 * w + 10] == 0xFF102030u, "the fast path does not paint below the rect");
    androidrt_canvas_frameMark(10, 12, 20, 18);
    check(!deltaIs(-1, -1, -1, -1), "marking the delta makes the next frame clean");

    /* The canvas clip still cuts the rectangle the fast path fills. */
    androidrt_canvas_save();
    androidrt_canvas_clipRect(0, 0, 30, 30);
    androidrt_canvas_drawRect(20, 26, 40, 44, 0xFF00FF00u);
    check(deltaIs(20, 26, 30, 30), "the delta is the clipped part of the rect");
    check(px[29 * w + 29] == 0xFF00FF00u, "the clipped rect paints up to the clip edge");
    check(px[30 * w + 20] == 0xFF102030u, "the clipped rect stops at the clip edge");
    androidrt_canvas_restore();
    androidrt_canvas_frameMark(20, 26, 30, 30);

    /* A translated rect moves the delta with it. */
    androidrt_canvas_save();
    androidrt_canvas_translate(3.0f, 4.0f);
    androidrt_canvas_drawRect(0, 0, 2, 2, 0xFF0000FFu);
    androidrt_canvas_restore();
    check(px[4 * w + 3] == 0xFF0000FFu, "a translated rect still lands where it was drawn");
    check(deltaIs(3, 4, 5, 6), "the delta follows the translation");

    /* Stroke mode draws the border only: the delta is the border's box and the
     * interior keeps the background. */
    androidrt_canvas_drawColor(0xFF102030u);
    androidrt_canvas_frameMark(0, 0, 64, 48);
    androidrt_canvas_setStroke(1);
    androidrt_canvas_drawRect(40, 10, 50, 20, 0xFFFFFF00u);
    androidrt_canvas_setStroke(0);
    check(px[10 * w + 40] == 0xFFFFFF00u, "a stroked rect paints its top edge");
    check(px[15 * w + 45] == 0xFF102030u, "a stroked rect leaves its middle alone");
    check(deltaIs(40, 10, 50, 20), "a stroked rect's delta is its box");

    /* drawColor honours the clip, and its delta is the clip it filled. */
    androidrt_canvas_frameMark(40, 10, 50, 20);
    androidrt_canvas_clipRect(0, 0, 8, 8);
    androidrt_canvas_drawColor(0xFF778899u);
    check(deltaIs(0, 0, 8, 8), "clearing a clip only dirties the clip");
    check(px[0] == 0xFF778899u, "the clip was cleared");
    check(px[40 * w + 40] == 0xFF102030u, "pixels outside the clip keep their colour");

    /* A resize invalidates everything: the window's texture is new. */
    androidrt_canvas_resize(32, 24);
    px = androidrt_canvas_get_pixels(&w, &h);
    check(px && w == 32 && h == 24, "the framebuffer resized");
    check(deltaIs(0, 0, 32, 24), "a resized framebuffer presents in full");

    if (fails) {
        printf("FAIL: %d of %d canvas frame checks failed\n", fails, checks);
        return 1;
    }
    printf("SUCCESS: %d canvas frame checks, 0 failed\n", checks);
    return 0;
}
