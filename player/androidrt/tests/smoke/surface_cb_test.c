#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include "actbridge.h"

void runner_requestExit(ActivityRunner *r, int c) { (void)r; (void)c; }
int android_surfaceProbe(int width, int height, int *works) { (void)width;(void)height;if(works)*works=0;return 0; }

extern void androidrt_register_c_surface_callback(void (*c)(void), void (*ch)(int,int), void (*d)(void));
extern void androidrt_unregister_c_surface_callback(void (*c)(void));
extern void androidrt_surface_created(void);
extern void androidrt_surface_changed(int w, int h);
extern void androidrt_surface_destroyed(void);
extern uint32_t *androidrt_canvas_get_pixels(int *w, int *h);
extern void androidrt_canvas_drawColor(uint32_t color);

static int seq[8];
static int seqn = 0;
static void onCreated(void) { seq[seqn++] = 1; }
static void onChanged(int w, int h) { seq[seqn++] = 2; (void)w;(void)h; }
static void onDestroyed(void) { seq[seqn++] = 3; }

int main(void) {
    androidrt_register_c_surface_callback(onCreated, onChanged, onDestroyed);
    androidrt_surface_created();
    androidrt_surface_changed(64, 48);
    androidrt_canvas_drawColor(0xFFAABBCCu);
    int w,h; uint32_t *px = androidrt_canvas_get_pixels(&w,&h);
    if (!px || px[0] != 0xFFAABBCCu) { printf("FAIL: drawColor\n"); return 1; }
    androidrt_surface_destroyed();
    androidrt_unregister_c_surface_callback(onCreated);
    /* second trigger should not invoke */
    seqn = 0;
    androidrt_surface_created();
    if (seqn != 0) { printf("FAIL: callback not removed\n"); return 1; }
    if (seq[0]!=1 || seq[1]!=2 || seq[2]!=3) { printf("FAIL: order %d %d %d\n", seq[0],seq[1],seq[2]); return 1; }
    printf("PASS: surface callback ordering and frame draw\n");
    return 0;
}
