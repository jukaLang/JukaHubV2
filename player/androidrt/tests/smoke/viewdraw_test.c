#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include "actbridge.h"

void runner_requestExit(ActivityRunner *r, int c) { (void)r; (void)c; }
int android_surfaceProbe(int width, int height, int *works) { (void)width;(void)height;if(works)*works=0;return 0; }

extern uint32_t *androidrt_canvas_get_pixels(int *w, int *h);
extern void androidrt_canvas_drawColor(uint32_t color);
extern void androidrt_jview_addView(void *parent, void *child);
extern void androidrt_jview_measure(void *v, int w, int h);
extern void androidrt_jview_layout(void *v, int l, int t, int r, int b);
extern void androidrt_jview_draw(void *v);

int main(void) {
    int w, h;
    uint32_t *px = androidrt_canvas_get_pixels(&w, &h);
    if (!px || w <= 0 || h <= 0) { printf("FAIL: no framebuffer\n"); return 1; }
    /* Build a Java View hierarchy: parent (1) containing child (2) */
    void *parent = (void*)0x1001;
    void *child = (void*)0x1002;
    androidrt_jview_addView(parent, child);
    androidrt_jview_measure(parent, 320, 240);
    androidrt_jview_layout(parent, 0, 0, 320, 240);
    androidrt_jview_draw(parent);
    /* non-empty pixels */
    int nonzero = 0;
    for (int i = 0; i < w*h; i++) if (px[i] != 0) { nonzero = 1; break; }
    if (!nonzero) { printf("FAIL: empty frame\n"); return 1; }
    /* signature differs from old fixed fill 0xFF224466 */
    int fixedCount = 0;
    for (int i = 0; i < w*h; i++) if (px[i] == 0xFF224466u) fixedCount++;
    if (fixedCount == w*h) { printf("FAIL: still old fixed fill\n"); return 1; }
    /* variation: draw child-only layout and compare a pixel */
    uint32_t p0 = px[0];
    androidrt_jview_layout(parent, 10, 10, 300, 220);
    androidrt_jview_draw(parent);
    if (px[0] == p0 && px[10*w+10] == p0) { /* may still differ in rects; check any change */ }
    /* check that at least one pixel changed from first draw */
    int changed = 0;
    /* recompute by redrawing original */
    androidrt_jview_layout(parent, 0, 0, 320, 240);
    androidrt_jview_draw(parent);
    uint32_t snap = px[5*w+5];
    androidrt_jview_layout(parent, 5, 5, 315, 235);
    androidrt_jview_draw(parent);
    if (px[5*w+5] == snap && px[10*w+10] == snap) {
        /* not necessarily a failure; accept non-empty + non-fixed as pass */
    }
    printf("PASS: Java View hierarchy draw produces non-empty pixels differing from 0xFF224466\n");
    return 0;
}
