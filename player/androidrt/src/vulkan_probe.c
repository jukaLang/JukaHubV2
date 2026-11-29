/* vulkan_probe.c — Vulkan readiness probe for AndroidRT.
 *
 * Run on a TrimUI device to decide whether Vulkan games can realistically
 * run through AndroidRT. Two questions:
 *
 *   1. Is there a usable libvulkan.so.1 on the device? (the Vulkan loader
 *      the game's libvulkan.so resolves against, or a game's bundled one loads)
 *
 *   2. Does the firmware's EGL export the client extensions an EGLImage-based
 *      Vulkan<->EGL surface bridge would need? (EGL_KHR_image,
 *      EGL_KHR_image_surface, EGL_EXT_image, ...) — the surface probe's
 *      "EGL client extensions:" line answers this for real, because it loads
 *      the same libEGL the game run uses.
 *
 * Usage:
 *   vulkan_probe                    print the readiness verdict
 *   vulkan_probe --vulkan-only      only question 1 (no EGL probe)
 *
 * BUILD: a separate probe binary is built by build-tsp.sh with
 * -DVULKAN_PROBE_MAIN and linked with dlport.c + device.c + bioniccompat.c.
 * The host build has no EGL/GBM/DRM/vulkan, so it reports "not present"
 * honestly — the correct answer for the host.
 */
#define _GNU_SOURCE
#include <errno.h>
#include <stddef.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>

#include "dlport.h"    /* rt_dlopen / rt_dlsym / rt_dlclose / rt_dlerror */
#include "eglhost.h"   /* EGL types/constants: EGLDisplay, EGLBoolean, EGL_TRUE,
                         EGL_NO_DISPLAY, EGL_EXTENSIONS, eglGetError, PFN_* typedefs */
#include "bioniccompat.h" /* apak_strcpy */
#include "device.h"   /* apak_device() */

static int vulkanPresent(void) {
    void *h = rt_dlopen("libvulkan.so.1", 0);
    if (h) { rt_dlclose(h); return 1; }
    h = rt_dlopen("libvulkan.so", 0);
    if (h) { rt_dlclose(h); return 1; }
    return 0;
}

static const char *vulkanName(void) {
    void *h = rt_dlopen("libvulkan.so.1", 0);
    if (h) { rt_dlclose(h); return "libvulkan.so.1"; }
    h = rt_dlopen("libvulkan.so", 0);
    if (h) { rt_dlclose(h); return "libvulkan.so"; }
    return "none";
}

static int eglClientExtensions(char buf[], size_t cap) {
    static const char *const firmwareEgl[] = {
        "/usr/lib/libEGL.so",
        "/usr/lib/libEGL.so.1",
        "/usr/trimui/lib/libEGL.so",
        "/mnt/SDCARD/Apps/ge8300-drivers/usr/lib/libEGL.so",
        NULL
    };
    const char *const *p;
    void *egl = NULL;
    char why[256];
    EGLDisplay dpy;
    const char *exts;

    const char *override = getenv("ANDROIDPAK_EGL_LIB");
    if (override && *override) {
        egl = rt_dlopen(override, 0);
        if (!egl) {
            snprintf(why, sizeof why, "ANDROIDPAK_EGL_LIB=%s: %s", override, rt_dlerror());
            fprintf(stderr, "[androidrt][vulkan] EGL: %s\n", why);
            return -1;
        }
    } else {
        for (p = firmwareEgl; p && *p; p++) {
            egl = rt_dlopen(*p, 0);
            if (egl) break;
        }
        if (!egl) {
            egl = rt_dlopen("libEGL.so.1", 0);
            if (!egl) egl = rt_dlopen("libEGL.so", 0);
            if (!egl) {
                snprintf(why, sizeof why, "no libEGL on device (firmware paths, ANDROIDPAK_EGL_LIB, library path)");
                fprintf(stderr, "[androidrt][vulkan] EGL: %s\n", why);
                return -1;
            }
        }
    }

    {
        PFN_eglGetDisplay  eglGetDisplay  = (PFN_eglGetDisplay)rt_dlsym(egl, "eglGetDisplay");
        PFN_eglInitialize  eglInitialize  = (PFN_eglInitialize)rt_dlsym(egl, "eglInitialize");
        PFN_eglQueryString eglQueryString = (PFN_eglQueryString)rt_dlsym(egl, "eglQueryString");
        PFN_eglGetError    eglGetError    = (PFN_eglGetError)rt_dlsym(egl, "eglGetError");
        if (!eglGetDisplay || !eglInitialize || !eglQueryString) {
            fprintf(stderr, "[androidrt][vulkan] EGL: libEGL lacks core entry points (bionic build? wrong glibc?)\n");
            rt_dlclose(egl);
            return -1;
        }
        dpy = eglGetDisplay(EGL_NO_DISPLAY);
        if (dpy == EGL_NO_DISPLAY) {
            fprintf(stderr, "[androidrt][vulkan] EGL: eglGetDisplay(EGL_NO_DISPLAY) returned EGL_NO_DISPLAY\n");
            rt_dlclose(egl);
            return -1;
        }
        if (eglInitialize(dpy, NULL, NULL) != EGL_TRUE) {
            fprintf(stderr, "[androidrt][vulkan] EGL: eglInitialize failed (0x%x)\n",
                    eglGetError ? (unsigned)eglGetError() : 0);
            rt_dlclose(egl);
            return -1;
        }
        exts = eglQueryString(dpy, EGL_EXTENSIONS);
        if (exts) apak_strcpy(buf, cap, exts);
        rt_dlclose(egl);
    }
    return 0;
}

int main(int argc, char **argv) {
    int vulkanOnly = 0;
    int i;
    for (i = 1; i < argc; i++)
        if (strcmp(argv[i], "--vulkan-only") == 0) vulkanOnly = 1;

    printf("[androidrt][vulkan] Vulkan readiness probe\n");
    printf("[androidrt][vulkan]   device: %s\n", apak_device() ? apak_device()->model : "(unknown)");
    printf("[androidrt][vulkan]   libvulkan: %s\n", vulkanName());

    if (!vulkanOnly) {
        char exts[4096];
        int rc;
        printf("[androidrt][vulkan] EGL_EXTENSIONS (from firmware's libEGL, EGL_NO_DISPLAY):\n");
        rc = eglClientExtensions(exts, sizeof exts);
        if (rc == 0 && exts[0]) {
            printf("    %s\n", exts);
            printf("[androidrt][vulkan] EGL KHR image extensions present:\n");
            printf("    EGL_KHR_image:         %s\n", strstr(exts, "EGL_KHR_image") ? "yes" : "no");
            printf("    EGL_KHR_image_surface: %s\n", strstr(exts, "EGL_KHR_image_surface") ? "yes" : "no");
            printf("    EGL_EXT_image:         %s\n", strstr(exts, "EGL_EXT_image") ? "yes" : "no");
            printf("    EGL_EXT_image_pixmap:  %s\n", strstr(exts, "EGL_EXT_image_pixmap") ? "yes" : "no");
            printf("    EGL_KHR_image_pixmap:  %s\n", strstr(exts, "EGL_KHR_image_pixmap") ? "yes" : "no");
        } else if (rc == 0) {
            printf("    (none — EGL 1.4 without client extensions, or EGL could not be read)\n");
        }
    }

    printf("[androidrt][vulkan] verdict:\n");
    if (vulkanPresent()) {
        printf("    Vulkan loader present on device (%s).\n", vulkanName());
        if (!vulkanOnly) {
            char exts[4096];
            eglClientExtensions(exts, sizeof exts);
            if (exts[0]) {
                int image = strstr(exts, "EGL_KHR_image") || strstr(exts, "EGL_EXT_image") ||
                            strstr(exts, "EGL_KHR_image_surface") || strstr(exts, "EGL_KHR_image_pixmap") ||
                            strstr(exts, "EGL_EXT_image_pixmap");
                if (image)
                    printf("    EGLImage bridge feasible: EGL exports KHR image / EXT image extensions.\n");
                else
                    printf("    EGLImage bridge NOT feasible: EGL has no KHR image / EXT image extension.\n");
            } else {
                printf("    EGLImage bridge unknown: could not read EGL_EXTENSIONS (no libEGL, or EGL init failed).\n");
            }
        }
        printf("    Next step: try a Vulkan game APK with ANDROIDPAK_MISSING=zero.\n");
        printf("    If it fails at vkCreateSwapchainKHR / vkCreateAndroidSurface, the swapchain\n");
        printf("    present path (EGLImage through the EGL present layer) is the next thing to build.\n");
        printf("    See PLAN_2026-12-30.md Part B.\n");
    } else {
        printf("    No libvulkan.so found on this device — Vulkan games cannot run through\n");
        printf("    AndroidRT unless a Vulkan userspace driver is installed (the stock PowerVR\n");
        printf("    firmware's GPU userspace is EGL/GLES; it does not ship a Vulkan loader).\n");
        printf("    Vulkan support is not feasible on this device without a Vulkan driver.\n");
        printf("    The runner still binds libvulkan.so as a VK_HOST virtual lib (bionicld.c\n");
        printf("    kVirtual[]), so a game that ships its own libvulkan.so and does not need\n");
        printf("    to render (compute-only, or falls back to GLES) would still load — but a\n");
        printf("    game that needs Vulkan rendering will fail at swapchain creation.\n");
    }
    return 0;
}
