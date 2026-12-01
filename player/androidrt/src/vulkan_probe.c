/* vulkan_probe.c — Vulkan readiness probe for AndroidRT.
 *
 * Run on a TrimUI device to decide whether Vulkan games can realistically
 * run through AndroidRT. Two questions:
 *
 *   1. Is there a usable libvulkan.so.1 on the device? (the Vulkan loader
 *      the game's libvulkan.so resolves against, or a game's bundled one loads)
 *      A file that exists is not enough: the probe creates an instance and
 *      counts physical devices, so a loader with no ICD behind it reports the
 *      VkResult it actually returned instead of a false "present".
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
 * The verdict has one state, and only READY gives the "try a Vulkan game" /
 * "EGLImage bridge feasible" advice: a loader that cannot create an instance,
 * writes no instance handle, fails device enumeration or reports zero devices
 * is a different measurement with a different next step. The EGL extensions
 * are queried exactly once, so a failed read is reported once, not once in
 * the listing and again in the verdict.
 *
 * BUILD: a separate probe binary is built by build-tsp.sh with
 * -DVULKAN_PROBE_MAIN and linked with dlport.c + device.c.
 * The Windows host has no EGL/GBM/DRM/vulkan, so it reports "not present"
 * honestly — the correct answer for that host.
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

#define VK_TAG "[androidrt][vulkan] "

/* What the loader measurement established. PROBE_NO_LOADER until a loader is
 * opened; every other state is one VkResult-shaped answer from the one query
 * below, and the verdict switches on it. */
enum {
    PROBE_NO_LOADER = 0,
    PROBE_NO_CREATE,     /* the loader does not export vkCreateInstance */
    PROBE_CREATE_FAILED, /* vkCreateInstance returned an error */
    PROBE_CREATE_NULL,   /* VK_SUCCESS but no VkInstance handle written */
    PROBE_ENUM_FAILED,   /* vkEnumeratePhysicalDevices missing or failed */
    PROBE_NO_DEVICES,    /* VK_SUCCESS, zero physical devices */
    PROBE_READY          /* instance + at least one physical device */
};

/* The loader is opened once: the verdict and the query below ask the same
 * copy, and ANDROIDPAK_VULKAN_LIB names it exactly as the runner does (the
 * smoke test points both at a fake loader; a device can point it at a
 * userspace driver installed outside the library path). */
static void *g_vk;
static char g_vkName[512] = "none";
static int g_vkState = PROBE_NO_LOADER;
static int32_t g_vkCreateRc;
static int32_t g_vkEnumRc;
static unsigned g_vkDevices;

/* The firmware's EGL extensions, read once (question 2). g_eglRc stays -1
 * when --vulkan-only skipped the read. */
static int g_eglRc = -1;
static char g_eglExts[4096];

static int vulkanOpen(void) {
    const char *override = getenv("ANDROIDPAK_VULKAN_LIB");
    if (g_vk) return 1;
    if (override && *override) {
        g_vk = rt_dlopen(override, 0);
        if (g_vk) {
            snprintf(g_vkName, sizeof g_vkName, "%s (ANDROIDPAK_VULKAN_LIB)", override);
            return 1;
        }
        fprintf(stderr, VK_TAG "ANDROIDPAK_VULKAN_LIB=%s: %s\n", override, rt_dlerror());
        return 0;
    }
    g_vk = rt_dlopen("libvulkan.so.1", 0);
    if (g_vk) { snprintf(g_vkName, sizeof g_vkName, "libvulkan.so.1"); return 1; }
    g_vk = rt_dlopen("libvulkan.so", 0);
    if (g_vk) { snprintf(g_vkName, sizeof g_vkName, "libvulkan.so"); return 1; }
    return 0;
}

/* ── the one real Vulkan question: does an instance come up? ─────────────
 * Presence of libvulkan.so.1 says nothing about an ICD behind it: a loader
 * with no driver answers VK_ERROR_INCOMPATIBLE_DRIVER. Creating an instance
 * and counting physical devices is what tells a device measurement whether a
 * Vulkan game has anything to run on. The structs are the Vulkan 1.0 layouts
 * (vulkan.h is not a build dependency of the host probe); the loader reads
 * them, so they must match LP64 exactly. */
typedef struct {
    int32_t sType; /* VK_STRUCTURE_TYPE_APPLICATION_INFO = 0 */
    const void *pNext;
    const char *pApplicationName;
    uint32_t applicationVersion;
    const char *pEngineName;
    uint32_t engineVersion;
    uint32_t apiVersion;
} ProbeVkApplicationInfo;

typedef struct {
    int32_t sType; /* VK_STRUCTURE_TYPE_INSTANCE_CREATE_INFO = 1 */
    const void *pNext;
    uint32_t flags;
    const ProbeVkApplicationInfo *pApplicationInfo;
    uint32_t enabledLayerCount;
    const char *const *ppEnabledLayerNames;
    uint32_t enabledExtensionCount;
    const char *const *ppEnabledExtensionNames;
} ProbeVkInstanceCreateInfo;

typedef int32_t (*PFN_vkEnumerateInstanceVersion)(uint32_t *);
typedef int32_t (*PFN_vkCreateInstance)(const ProbeVkInstanceCreateInfo *, const void *, void **);
typedef void (*PFN_vkDestroyInstance)(void *, const void *);
typedef int32_t (*PFN_vkEnumeratePhysicalDevices)(void *, uint32_t *, void **);

static const char *vkResultName(int32_t r) {
    switch (r) {
        case 0: return "VK_SUCCESS";
        case 1: return "VK_NOT_READY";
        case 2: return "VK_TIMEOUT";
        case 3: return "VK_EVENT_SET";
        case 4: return "VK_EVENT_RESET";
        case 5: return "VK_INCOMPLETE";
        case -1: return "VK_ERROR_OUT_OF_HOST_MEMORY";
        case -2: return "VK_ERROR_OUT_OF_DEVICE_MEMORY";
        case -3: return "VK_ERROR_INITIALIZATION_FAILED";
        case -4: return "VK_ERROR_DEVICE_LOST";
        case -5: return "VK_ERROR_MEMORY_MAP_FAILED";
        case -6: return "VK_ERROR_LAYER_NOT_PRESENT";
        case -7: return "VK_ERROR_EXTENSION_NOT_PRESENT";
        case -8: return "VK_ERROR_FEATURE_NOT_PRESENT";
        case -9: return "VK_ERROR_INCOMPATIBLE_DRIVER";
        case -10: return "VK_ERROR_TOO_MANY_OBJECTS";
        case -11: return "VK_ERROR_FORMAT_NOT_SUPPORTED";
        case -12: return "VK_ERROR_FRAGMENTED_POOL";
        default: return "VkResult";
    }
}

static void vulkanQuery(void) {
    PFN_vkEnumerateInstanceVersion enumerateVersion =
        (PFN_vkEnumerateInstanceVersion)rt_dlsym(g_vk, "vkEnumerateInstanceVersion");
    PFN_vkCreateInstance createInstance = (PFN_vkCreateInstance)rt_dlsym(g_vk, "vkCreateInstance");
    PFN_vkDestroyInstance destroyInstance = (PFN_vkDestroyInstance)rt_dlsym(g_vk, "vkDestroyInstance");
    PFN_vkEnumeratePhysicalDevices enumerateDevices =
        (PFN_vkEnumeratePhysicalDevices)rt_dlsym(g_vk, "vkEnumeratePhysicalDevices");
    ProbeVkApplicationInfo app = {0, NULL, "AndroidRT probe", 1, "AndroidRT", 1, 1u << 22};
    ProbeVkInstanceCreateInfo info = {1, NULL, 0, &app, 0, NULL, 0, NULL};
    uint32_t api = 0, devices = 0;
    void *instance = NULL;
    int32_t rc;

    if (enumerateVersion && enumerateVersion(&api) == 0)
        printf(VK_TAG "  loader API version: %u.%u.%u\n", (api >> 22) & 0x3ff,
               (api >> 12) & 0x3ff, api & 0xfff);
    else
        printf(VK_TAG "  loader API version: 1.0 (vkEnumerateInstanceVersion not exported)\n");

    if (!createInstance) {
        g_vkState = PROBE_NO_CREATE;
        printf(VK_TAG "  vkCreateInstance: the loader does not export it\n");
        return;
    }
    /* The loader is required to write an instance handle on VK_SUCCESS; a
     * loader that answers 0 and leaves the pointer NULL has created nothing,
     * and reporting it as a success would send a device measurement down the
     * wrong path. */
    rc = createInstance(&info, NULL, &instance);
    g_vkCreateRc = rc;
    printf(VK_TAG "  vkCreateInstance: %s (%d)\n", vkResultName(rc), (int)rc);
    if (rc != 0) {
        g_vkState = PROBE_CREATE_FAILED;
        return;
    }
    if (!instance) {
        g_vkState = PROBE_CREATE_NULL;
        return;
    }
    if (!enumerateDevices) {
        printf(VK_TAG "  physical devices: the loader does not export vkEnumeratePhysicalDevices\n");
        g_vkState = PROBE_ENUM_FAILED;
        g_vkEnumRc = 1;
    } else {
        int32_t erc = enumerateDevices(instance, &devices, NULL);
        g_vkEnumRc = erc;
        if (erc != 0) {
            printf(VK_TAG "  physical devices: 0 (%s)\n", vkResultName(erc));
            g_vkState = PROBE_ENUM_FAILED;
        } else {
            printf(VK_TAG "  physical devices: %u (%s)\n", devices, vkResultName(erc));
            g_vkDevices = devices;
            g_vkState = devices ? PROBE_READY : PROBE_NO_DEVICES;
        }
    }
    if (destroyInstance) destroyInstance(instance, NULL);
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
            fprintf(stderr, VK_TAG "EGL: %s\n", why);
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
                fprintf(stderr, VK_TAG "EGL: %s\n", why);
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
            fprintf(stderr, VK_TAG "EGL: libEGL lacks core entry points (bionic build? wrong glibc?)\n");
            rt_dlclose(egl);
            return -1;
        }
        dpy = eglGetDisplay(EGL_NO_DISPLAY);
        if (dpy == EGL_NO_DISPLAY) {
            fprintf(stderr, VK_TAG "EGL: eglGetDisplay(EGL_NO_DISPLAY) returned EGL_NO_DISPLAY\n");
            rt_dlclose(egl);
            return -1;
        }
        if (eglInitialize(dpy, NULL, NULL) != EGL_TRUE) {
            fprintf(stderr, VK_TAG "EGL: eglInitialize failed (0x%x)\n",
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

static void printEglExtensions(void) {
    printf(VK_TAG "EGL_EXTENSIONS (from firmware's libEGL, EGL_NO_DISPLAY):\n");
    if (g_eglRc == 0 && g_eglExts[0]) {
        printf("    %s\n", g_eglExts);
        printf(VK_TAG "EGL KHR image extensions present:\n");
        printf("    EGL_KHR_image:         %s\n", strstr(g_eglExts, "EGL_KHR_image") ? "yes" : "no");
        printf("    EGL_KHR_image_surface: %s\n", strstr(g_eglExts, "EGL_KHR_image_surface") ? "yes" : "no");
        printf("    EGL_EXT_image:         %s\n", strstr(g_eglExts, "EGL_EXT_image") ? "yes" : "no");
        printf("    EGL_EXT_image_pixmap:  %s\n", strstr(g_eglExts, "EGL_EXT_image_pixmap") ? "yes" : "no");
        printf("    EGL_KHR_image_pixmap:  %s\n", strstr(g_eglExts, "EGL_KHR_image_pixmap") ? "yes" : "no");
    } else if (g_eglRc == 0) {
        printf("    (none — EGL 1.4 without client extensions, or EGL could not be read)\n");
    }
}

static int eglBridgeFeasible(void) {
    return strstr(g_eglExts, "EGL_KHR_image") != NULL || strstr(g_eglExts, "EGL_EXT_image") != NULL ||
           strstr(g_eglExts, "EGL_KHR_image_surface") != NULL ||
           strstr(g_eglExts, "EGL_KHR_image_pixmap") != NULL ||
           strstr(g_eglExts, "EGL_EXT_image_pixmap") != NULL;
}

int main(int argc, char **argv) {
    int vulkanOnly = 0;
    int i;
    for (i = 1; i < argc; i++)
        if (strcmp(argv[i], "--vulkan-only") == 0) vulkanOnly = 1;

    printf(VK_TAG "Vulkan readiness probe\n");
    printf(VK_TAG "  device: %s\n", apak_device() ? apak_device()->model : "(unknown)");
    /* Open before naming: vulkanName() reports what was opened (the override
     * or the soname found on the library path), so it must not run first and
     * print "none" beside a probe that then succeeds. */
    (void)vulkanOpen();
    printf(VK_TAG "  libvulkan: %s\n", g_vkName);
    if (g_vk) vulkanQuery();

    if (!vulkanOnly) {
        g_eglRc = eglClientExtensions(g_eglExts, sizeof g_eglExts);
        printEglExtensions();
    }

    printf(VK_TAG "verdict:\n");
    if (!g_vk) {
        printf("    No libvulkan.so found on this device — Vulkan games cannot run through\n");
        printf("    AndroidRT unless a Vulkan userspace driver is installed (the stock PowerVR\n");
        printf("    firmware's GPU userspace is EGL/GLES; it does not ship a Vulkan loader).\n");
        printf("    Vulkan support is not feasible on this device without a Vulkan driver.\n");
        printf("    The runner still binds libvulkan.so as a VK_HOST virtual lib (bionicld.c\n");
        printf("    kVirtual[]), so a game that ships its own libvulkan.so and does not need\n");
        printf("    to render (compute-only, or falls back to GLES) would still load — but a\n");
        printf("    game that needs Vulkan rendering will fail at swapchain creation.\n");
        return 0;
    }

    printf("    Vulkan loader present on device (%s).\n", g_vkName);
    switch (g_vkState) {
        case PROBE_NO_CREATE:
            printf("    The loader does not export vkCreateInstance: it is a stub, not a Vulkan\n");
            printf("    loader, so no Vulkan game can start through it.\n");
            break;
        case PROBE_CREATE_FAILED:
            printf("    vkCreateInstance failed: %s (%d) — the loader has no ICD/driver\n",
                   vkResultName(g_vkCreateRc), (int)g_vkCreateRc);
            printf("    behind it, so Vulkan rendering is not available.\n");
            break;
        case PROBE_CREATE_NULL:
            printf("    The loader returned VK_SUCCESS but wrote no VkInstance handle: it is not\n");
            printf("    a usable Vulkan loader, so no Vulkan game can start through it.\n");
            break;
        case PROBE_ENUM_FAILED:
            printf("    vkEnumeratePhysicalDevices failed: %s (%d) — the loader created an\n",
                   vkResultName(g_vkEnumRc), (int)g_vkEnumRc);
            printf("    instance but exposes no usable physical devices.\n");
            break;
        case PROBE_NO_DEVICES:
            printf("    The loader works but reports 0 physical devices: there is no Vulkan\n");
            printf("    device on this firmware for a game to render with.\n");
            break;
        case PROBE_READY:
            printf("    Vulkan instance created; physical devices: %u.\n", g_vkDevices);
            if (!vulkanOnly) {
                if (g_eglRc == 0 && g_eglExts[0]) {
                    if (eglBridgeFeasible())
                        printf("    EGLImage bridge feasible: EGL exports KHR image / EXT image extensions.\n");
                    else
                        printf("    EGLImage bridge NOT feasible: EGL has no KHR image / EXT image extension.\n");
                } else {
                    printf("    EGLImage bridge unknown: could not read EGL_EXTENSIONS (no libEGL, or "
                           "EGL init failed).\n");
                }
            }
            printf("    Next step: try a Vulkan game APK with ANDROIDPAK_MISSING=zero.\n");
            printf("    If it fails at vkCreateSwapchainKHR / vkCreateAndroidSurface, the swapchain\n");
            printf("    present path (EGLImage through the EGL present layer) is the next thing to build.\n");
            printf("    See PLAN_2026-12-30.md Part B.\n");
            break;
        default:
            break;
    }
    return 0;
}
