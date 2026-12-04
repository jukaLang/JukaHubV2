#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include "actbridge.h"

#include "actbridge.h"
void runner_requestExit(ActivityRunner *r, int c) { (void)r; (void)c; }
int android_surfaceProbe(int width, int height, int *works) { (void)width;(void)height;if(works)*works=0;return 0; }

extern uint32_t *androidrt_canvas_get_pixels(int *w, int *h);
extern void androidrt_canvas_drawColor(uint32_t color);
extern void androidrt_canvas_drawRect(int l, int t, int r, int b, uint32_t color);
extern void androidrt_bitmap_create(int w, int h);
extern void androidrt_canvas_drawBitmap(int x, int y);
extern void androidrt_canvas_drawText(const char *s, int x, int y);

int main(void) {
    int w, h;
    uint32_t *px = androidrt_canvas_get_pixels(&w, &h);
    if (!px || w <= 0 || h <= 0) { printf("FAIL: no framebuffer\n"); return 1; }
    androidrt_canvas_drawColor(0xFF112233u);
    if (px[0] != 0xFF112233u) { printf("FAIL: drawColor did not fill\n"); return 1; }
    androidrt_canvas_drawRect(10, 10, 20, 20, 0xFFAABBCCu);
    if (px[10*w+10] != 0xFFAABBCCu) { printf("FAIL: drawRect did not paint\n"); return 1; }
    if (px[0] != 0xFF112233u) { printf("FAIL: drawRect clobbered background\n"); return 1; }
    /* drawBitmap: create a bitmap then blit */
    androidrt_bitmap_create(8, 8);
    androidrt_canvas_drawBitmap(30, 30);
    if (px[30*w+30] == 0xFF112233u) { printf("FAIL: drawBitmap did not change pixel\n"); return 1; }
    /* drawText */
    androidrt_canvas_drawText("Hi", 50, 50);
    if (px[50*w+50] == 0xFF112233u) { printf("FAIL: drawText did not change pixel\n"); return 1; }
    printf("PASS: canvas framebuffer drawColor/drawRect/drawBitmap/drawText\n");
    return 0;
}
