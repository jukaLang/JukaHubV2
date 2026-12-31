/* native_fixture.c — the tiny native Android game used by the store->profile->
 * real-child launch test. It is compiled as lib/arm64-v8a/libfixture.so (the
 * host compiler emits the host architecture; only the loader path matters on
 * the test host) and exports the NativeActivity entry the runner starts.
 *
 * It writes the main library and staged root the *child* received, so the Go
 * test proves ANDROIDPAK_MAINLIB from the child's own state rather than by
 * inspecting the parent's environment, then finishes cleanly.
 */
#include <stdio.h>
#include <stdlib.h>

#include "actbridge.h"

extern void ANativeActivity_finish(ANativeActivity *activity);

ANDROIDRT_EXPORT void ANativeActivity_onCreate(ANativeActivity *activity,
                                               void *savedState,
                                               size_t savedStateSize) {
    (void)savedState;
    (void)savedStateSize;
    const char *mainlib = getenv("ANDROIDPAK_MAINLIB");
    const char *staged = getenv("ANDROIDPAK_STAGED");
    fprintf(stderr, "NATIVE_FIXTURE mainlib=%s\n", mainlib ? mainlib : "(null)");
    fprintf(stderr, "NATIVE_FIXTURE staged=%s\n", staged ? staged : "(null)");
    ANativeActivity_finish(activity);
}