#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <time.h>
#include "actbridge.h"

void runner_requestExit(ActivityRunner *r, int c) { (void)r; (void)c; }
int android_surfaceProbe(int width, int height, int *works) { (void)width;(void)height;if(works)*works=0;return 0; }

extern void androidrt_handler_post(void *r, int id);
extern void androidrt_handler_postDelayed(void *r, int id, int delayMs);
extern int androidrt_handler_dispatchCount(void);
extern const char *androidrt_handler_lastThread(void);
extern long long androidrt_handler_lastTs(void);
extern int androidrt_handler_lastId(void);

int main(void) {
    int before = androidrt_handler_dispatchCount();
    struct timespec t0; clock_gettime(CLOCK_REALTIME, &t0);
    androidrt_handler_postDelayed(NULL, 42, 50);
    while (androidrt_handler_dispatchCount() == before) { struct timespec ts={0,1000000}; nanosleep(&ts,NULL); }
    struct timespec t1; clock_gettime(CLOCK_REALTIME, &t1);
    long long elapsed = (t1.tv_sec-t0.tv_sec)*1000 + (t1.tv_nsec-t0.tv_nsec)/1000000;
    if (elapsed < 40) { printf("FAIL: postDelayed fired too early (elapsed=%lld)\n", elapsed); return 1; }
    if (androidrt_handler_lastId() != 42) { printf("FAIL: id mismatch\n"); return 1; }
    if (strcmp(androidrt_handler_lastThread(), "worker") != 0) { printf("FAIL: thread name %s\n", androidrt_handler_lastThread()); return 1; }
    printf("PASS: handler async delayed execution (elapsed=%lldms, thread=%s, id=%d)\n", elapsed, androidrt_handler_lastThread(), androidrt_handler_lastId());
    return 0;
}
