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
extern void androidrt_canvas_drawLine(int x1, int y1, int x2, int y2, uint32_t color);
extern void androidrt_canvas_drawCircle(int cx, int cy, int r, uint32_t color);
extern void androidrt_canvas_drawOval(int l, int t, int r, int b, uint32_t color);
extern void androidrt_canvas_clipRect(int l, int t, int r, int b);
extern void androidrt_canvas_translate(float tx, float ty);
extern void androidrt_canvas_rotate(float deg);
extern void androidrt_canvas_rotate_pivot(float deg, float px, float py);
extern void androidrt_path_reset(void);
extern void androidrt_path_moveTo(float x, float y);
extern void androidrt_path_lineTo(float x, float y);
extern void androidrt_path_close(void);
extern void androidrt_path_cubicTo(float cx1, float cy1, float cx2, float cy2, float x, float y);
extern void androidrt_path_setFillType(int ft);
extern void androidrt_canvas_drawPath(uint32_t color, int stroke);
extern void androidrt_canvas_drawRoundRect(int l, int t, int r, int b, float rx, float ry, uint32_t color, int stroke);
extern void androidrt_canvas_setStroke(int on);
extern int androidrt_canvas_save(void);
extern void androidrt_canvas_restore(void);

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
    /* drawLine */
    androidrt_canvas_drawLine(5, 5, 15, 5, 0xFF00FF00u);
    if (px[5*w+10] != 0xFF00FF00u) { printf("FAIL: drawLine did not paint\n"); return 1; }
    /* drawCircle */
    androidrt_canvas_drawCircle(40, 40, 5, 0xFFFF00FFu);
    if (px[40*w+40] != 0xFFFF00FFu) { printf("FAIL: drawCircle did not paint center\n"); return 1; }
    /* drawOval */
    androidrt_canvas_drawOval(60, 60, 75, 70, 0xFFFFFF00u);
    if (px[65*w+67] != 0xFFFFFF00u) { printf("FAIL: drawOval did not paint\n"); return 1; }
    /* clipRect restricts drawColor */
    androidrt_canvas_save();
    androidrt_canvas_clipRect(0, 0, 8, 8);
    androidrt_canvas_drawColor(0xFF0000FFu);
    if (px[0] != 0xFF0000FFu) { printf("FAIL: clipRect drawColor did not paint inside\n"); return 1; }
    if (px[20*w+20] != 0xFF112233u) { printf("FAIL: clipRect drawColor leaked outside\n"); return 1; }
    androidrt_canvas_restore();
    /* translate affects drawRect */
    androidrt_canvas_save();
    androidrt_canvas_translate(5, 5);
    androidrt_canvas_drawRect(0, 0, 4, 4, 0xFFFF0000u);
    if (px[7*w+7] != 0xFFFF0000u) { printf("FAIL: translate drawRect did not paint\n"); return 1; }
    androidrt_canvas_restore();
    /* rotation moves geometry: drawRect at origin with 90deg rotation lands elsewhere */
    androidrt_canvas_save();
    /* reset transform by restoring a fresh state via manual reset: use translate+rotate */
    androidrt_canvas_restore();
    androidrt_canvas_drawColor(0xFF112233u);
    /* use translate to center, then rotate 90, draw rect at (0,0)-(4,4) */
    /* rotation moves geometry: draw rect at (0,0)-(6,2) rotated 90deg around (20,20) */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_canvas_save();
    androidrt_canvas_translate(20, 20);
    androidrt_canvas_rotate(90);
    androidrt_canvas_drawRect(0, 0, 6, 2, 0xFF0000FFu);
    androidrt_canvas_restore();
    /* after 90deg rotation, original (3,1) -> (-1,3) relative -> (19,23); check a pixel along rotated rect */
    if (px[23*w+19] != 0xFF0000FFu) { printf("FAIL: rotation did not move geometry\n"); return 1; }
    /* pivot rotation: rect rotated 90 around (10,10) lands away from origin */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_canvas_rotate_pivot(90, 10, 10);
    androidrt_canvas_drawRect(0, 0, 2, 2, 0xFF0000FFu);
    androidrt_canvas_rotate_pivot(-90, 10, 10); /* restore */
    if (px[1*w+18] != 0xFF0000FFu) { printf("FAIL: pivot rotation did not move geometry\n"); return 1; }
    /* origin-only rotate still works */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_canvas_rotate(90);
    androidrt_canvas_drawRect(0, 0, 6, 2, 0xFF00FF00u);
    androidrt_canvas_rotate(-90);
    if (px[3*w+0] != 0xFF00FF00u) { printf("FAIL: origin rotate regression\n"); return 1; }
    if (px[1*w+3] == 0xFF00FF00u) { printf("FAIL: origin rotate did not move geometry\n"); return 1; }
    /* path fill triangle */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_path_reset();
    androidrt_path_moveTo(10, 5);
    androidrt_path_lineTo(5, 15);
    androidrt_path_lineTo(15, 15);
    androidrt_path_close();
    androidrt_canvas_drawPath(0xFFFF00FFu, 0);
    if (px[10*w+10] != 0xFFFF00FFu) { printf("FAIL: path fill missing interior\n"); return 1; }
    /* path stroke triangle */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_path_reset();
    androidrt_path_moveTo(20, 5);
    androidrt_path_lineTo(25, 15);
    androidrt_path_lineTo(15, 15);
    androidrt_path_close();
    androidrt_canvas_drawPath(0xFF00FFFFu, 1);
    if (px[5*w+20] != 0xFF00FFFFu && px[15*w+20] != 0xFF00FFFFu && px[10*w+15] != 0xFF00FFFFu) { printf("FAIL: path stroke outline missing\n"); return 1; }
    /* cubic stroked curve */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_path_reset();
    androidrt_path_moveTo(5, 15);
    androidrt_path_cubicTo(10, 5, 20, 25, 25, 15);
    androidrt_canvas_drawPath(0xFF00FFFFu, 1);
    if (px[15*w+5] != 0xFF00FFFFu || px[15*w+25] != 0xFF00FFFFu) { printf("FAIL: cubic endpoints not painted\n"); return 1; }
    /* EVEN_ODD filled bowtie: lobes painted, center hole unpainted */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_path_reset();
    androidrt_path_moveTo(10, 5);
    androidrt_path_lineTo(20, 15);
    androidrt_path_lineTo(10, 15);
    androidrt_path_lineTo(20, 5);
    androidrt_path_close();
    androidrt_path_setFillType(1);
    androidrt_canvas_drawPath(0xFFFF00FFu, 0);
    if (px[7*w+12] != 0xFFFF00FFu) { printf("FAIL: even-odd lobe not painted\n"); return 1; }
    if (px[10*w+15] == 0xFFFF00FFu) { printf("FAIL: even-odd center hole painted\n"); return 1; }
    androidrt_path_setFillType(0);
    /* round rect filled */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_canvas_drawRoundRect(5, 5, 25, 25, 5.0f, 5.0f, 0xFF00FFFFu, 0);
    if (px[15*w+15] != 0xFF00FFFFu) { printf("FAIL: round rect fill center not painted\n"); return 1; }
    if (px[5*w+5] == 0xFF00FFFFu) { printf("FAIL: round rect corner should be cut\n"); return 1; }
    /* round rect stroked */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_canvas_drawRoundRect(5, 5, 25, 25, 5.0f, 5.0f, 0xFF00FFFFu, 1);
    if (px[5*w+15] != 0xFF00FFFFu && px[15*w+5] != 0xFF00FFFFu) { printf("FAIL: round rect stroke missing\n"); return 1; }
    if (px[15*w+15] == 0xFF00FFFFu) { printf("FAIL: round rect stroke filled center\n"); return 1; }
    /* origin-only rotation interaction */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_canvas_save();
    androidrt_canvas_rotate(90.0f);
    androidrt_canvas_drawRoundRect(5, 5, 15, 15, 3.0f, 3.0f, 0xFFFF00FFu, 0);
    androidrt_canvas_restore();
    /* pivot rotation interaction */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_canvas_save();
    androidrt_canvas_rotate_pivot(45.0f, 15.0f, 15.0f);
    androidrt_canvas_drawRoundRect(10, 10, 20, 20, 2.0f, 2.0f, 0xFFFF00FFu, 0);
    androidrt_canvas_restore();
    /* stroke outline: with stroke on, drawRect draws border; center stays background */
    androidrt_canvas_drawColor(0xFF112233u);
    androidrt_canvas_setStroke(1);
    androidrt_canvas_drawRect(10, 10, 20, 20, 0xFF00FF00u);
    androidrt_canvas_setStroke(0);
    if (px[10*w+10] != 0xFF00FF00u) { printf("FAIL: stroke rect border not painted\n"); return 1; }
    if (px[15*w+15] != 0xFF112233u) { printf("FAIL: stroke rect filled interior\n"); return 1; }
    printf("PASS: canvas framebuffer drawColor/drawRect/drawBitmap/drawText/drawLine/drawCircle/drawOval/clip/translate/stroke\n");
    return 0;
}
