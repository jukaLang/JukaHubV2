#include <stdio.h>
#include <stdlib.h>
#include <pthread.h>
#include "actbridge.h"

void runner_requestExit(ActivityRunner *r, int c) { (void)r; (void)c; }
int android_surfaceProbe(int width, int height, int *works) { (void)width;(void)height;if(works)*works=0;return 0; }

extern void *apak_jniVM(void);
extern void *apak_jniFindClass(const char *name);

static void *worker(void *arg) {
    (void)arg;
    void *vm = apak_jniVM();
    if (!vm) { printf("FAIL: vm null\n"); return NULL; }
    /* AttachCurrentThread via the VM's invoke table (slot 4) */
    void **invoke = *(void***)vm;
    typedef int (*attach_fn)(void*, void**, void*);
    attach_fn attach = (attach_fn)invoke[4];
    void *env = NULL;
    if (attach(vm, &env, NULL) != 0 || !env) { printf("FAIL: attach\n"); return NULL; }
    /* Use the global find class (thread-safe enough for this stub) */
    void *cls = apak_jniFindClass("java/lang/Object");
    if (!cls) { printf("FAIL: FindClass\n"); return NULL; }
    printf("PASS: JNI attach on worker thread (FindClass ok)\n");
    void **invoke2 = *(void***)vm;
    typedef int (*detach_fn)(void*);
    detach_fn detach = (detach_fn)invoke2[5];
    detach(vm);
    return NULL;
}

int main(void) {
    pthread_t t;
    pthread_create(&t, NULL, worker, NULL);
    pthread_join(t, NULL);
    return 0;
}
