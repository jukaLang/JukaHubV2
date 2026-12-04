#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include "actbridge.h"

void runner_requestExit(ActivityRunner *r, int c) { (void)r; (void)c; }
int android_surfaceProbe(int width, int height, int *works) { (void)width;(void)height;if(works)*works=0;return 0; }

extern void *androidrt_view_new(void);
extern void *androidrt_viewgroup_new(void);
extern void androidrt_view_measure(void *v, int w, int h);
extern void androidrt_view_layout(void *v, int l, int t, int r, int b);
extern void androidrt_view_requestLayout(void *v);
extern void androidrt_view_invalidate(void *v);
extern void androidrt_viewgroup_add(void *g, void *c);
extern void androidrt_viewgroup_measure(void *g, int w, int h);
extern void androidrt_viewgroup_layout(void *g, int l, int t, int r, int b);
extern int androidrt_view_measuredW(void *v);
extern int androidrt_view_measuredH(void *v);
extern int androidrt_view_left(void *v);
extern int androidrt_view_right(void *v);
extern int androidrt_view_needsLayout(void *v);

int main(void) {
    void *g = androidrt_viewgroup_new();
    void *c1 = androidrt_view_new();
    void *c2 = androidrt_view_new();
    androidrt_viewgroup_add(g, c1);
    androidrt_viewgroup_add(g, c2);
    androidrt_viewgroup_measure(g, 100, 50);
    if (androidrt_view_measuredW(g) != 100 || androidrt_view_measuredH(g) != 50) { printf("FAIL: root measure\\n"); return 1; }
    if (androidrt_view_measuredW(c1) != 50) { printf("FAIL: child measure w\\n"); return 1; }
    androidrt_viewgroup_layout(g, 0, 0, 100, 50);
    if (androidrt_view_left(c1) != 0 || androidrt_view_right(c1) != 50) { printf("FAIL: child layout\\n"); return 1; }
    if (androidrt_view_needsLayout(c1) != 0) { printf("FAIL: needsLayout not cleared\\n"); return 1; }
    androidrt_view_requestLayout(c1);
    if (androidrt_view_needsLayout(c1) != 1) { printf("FAIL: requestLayout\\n"); return 1; }
    androidrt_view_invalidate(c2);
    if (androidrt_view_needsLayout(c2) != 1) { printf("FAIL: invalidate\\n"); return 1; }
    printf("PASS: view tree measure/layout/requestLayout/invalidate\\n");
    return 0;
}
