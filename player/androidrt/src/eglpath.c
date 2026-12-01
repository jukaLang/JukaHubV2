/* eglpath.c — the firmware's libEGL search, shared by the present layer's
 * loader (surface.c) and vulkan-probe.
 *
 * Both must measure the same library: the probe's answer decides whether an
 * EGLImage present bridge can work for the EGL stack a game run actually uses,
 * and a private path list in the probe would answer for a different file. The
 * paths are the stock TrimUI firmware's; APAK_FIRMWARE_ROOT prefixes them so
 * the smoke suite can stage a firmware tree (empty on the device).
 *
 * ANDROIDPAK_EGL_LIB overrides and is final: a failed override never falls back
 * to another path, because a measurement that silently loaded a different
 * library would answer the wrong question.
 */
#define _GNU_SOURCE
#include <stdio.h>
#include <stdlib.h>

#include "dlport.h"
#include "eglhost.h"

#ifndef APAK_FIRMWARE_ROOT
#define APAK_FIRMWARE_ROOT "" /* tests/smoke stages a firmware tree under $WORK */
#endif

const char *const apak_gpuFirmwareEgl[] = {
    APAK_FIRMWARE_ROOT "/usr/lib/libEGL.so",
    APAK_FIRMWARE_ROOT "/usr/lib/libEGL.so.1",
    APAK_FIRMWARE_ROOT "/usr/trimui/lib/libEGL.so",
    NULL,
};

const char *const apak_gpuLibraryEgl[] = {
    "libEGL.so.1", "libEGL.so", "/usr/lib/libEGL.so.1", "/usr/lib/aarch64-linux-gnu/libEGL.so.1",
    "/mnt/SDCARD/Apps/ge8300-drivers/glibc/lib/libEGL.so.1", NULL,
};

void *apak_gpuOpenEgl(const char *const *paths, char *name, size_t nameCap, char *why, size_t whyCap) {
    const char *override = getenv("ANDROIDPAK_EGL_LIB");
    size_t i;

    if (name && nameCap) name[0] = '\0';
    if (why && whyCap) why[0] = '\0';
    if (override && *override) {
        void *h;
        snprintf(name, nameCap, "%s", override);
        h = rt_dlopen(override, 0);
        if (!h && why) snprintf(why, whyCap, "%s not loadable: %s", override, rt_dlerror());
        return h;
    }
    for (i = 0; paths && paths[i]; i++) {
        void *h = rt_dlopen(paths[i], 0);
        if (h) {
            snprintf(name, nameCap, "%s", paths[i]);
            return h;
        }
    }
    if (why) snprintf(why, whyCap, "no libEGL at the firmware's paths");
    return NULL;
}
