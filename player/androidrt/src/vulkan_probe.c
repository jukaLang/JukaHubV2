/* vulkan_probe.c — Vulkan readiness probe for AndroidRT.
 *
 * Run on a TrimUI device to decide whether Vulkan games can realistically
 * run through AndroidRT. Two questions:
 *
 *   1. Is there a usable libvulkan.so.1 on the device? (the Vulkan loader the
 *      game's libvulkan.so resolves against, or a game's bundled one loads)
 *      A file that exists is not enough: the probe creates an instance and
 *      counts physical devices, so a loader with no ICD behind it reports the
 *      VkResult it actually returned instead of a false "present".
 *
 *   2. Does the firmware's EGL export what an EGLImage-based Vulkan<->EGL
 *      surface bridge would need? The client and display extension strings are
 *      different questions and are read separately: EGL_KHR_image is the
 *      client extension (whether eglCreateImageKHR exists); EGL_KHR_image_base
 *      is the display extension. The library is opened through the same search
 *      the present layer uses (eglpath.c), so the answer is about the EGL a
 *      game run actually loads.
 *
 * Usage:
 *   vulkan_probe                    print the readiness verdict
 *   vulkan_probe --vulkan-only      only question 1 (no EGL probe)
 *
 * The verdict has one state, and only READY gives the "try a Vulkan game" /
 * EGLImage advice: a loader that cannot create an instance, writes no instance
 * handle, does not export device enumeration, fails enumeration or reports zero
 * devices is a different measurement with a different next step. The EGL
 * extensions are queried exactly once, so a failed read is reported once.
 *
 * BUILD: a separate probe binary is built by build-tsp.sh and linked with
 * dlport.c + device.c + eglpath.c. The Windows host has no EGL/GBM/DRM/vulkan,
 * so it reports "not present" honestly — the correct answer for that host.
 */
#define _GNU_SOURCE
#include <stddef.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>

#include "dlport.h"    /* rt_dlopen / rt_dlsym / rt_dlclose / rt_dlerror */
#include "eglhost.h"   /* EGL types/constants/PFNs, apak_gpuFirmwareEgl, apak_gpuOpenEgl */
#include "bioniccompat.h" /* apak_strcpy */
#include "device.h"   /* apak_device() */

#define VK_TAG "[androidrt][vulkan] "

/* What the loader measurement established. PROBE_NO_LOADER until a loader is
 * opened; every other state is one answer from the query below, and the verdict
 * switches on it. */
enum {
    PROBE_NO_LOADER = 0,
    PROBE_NO_CREATE,     /* the loader does not export vkCreateInstance */
    PROBE_CREATE_FAILED, /* vkCreateInstance returned an error */
    PROBE_CREATE_NULL,   /* VK_SUCCESS but no VkInstance handle written */
    PROBE_NO_ENUM,       /* the loader does not export vkEnumeratePhysicalDevices */
    PROBE_ENUM_FAILED,   /* vkEnumeratePhysicalDevices returned an error */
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

/* Question 2, read once by eglProbe(). g_eglRc stays -1 when --vulkan-only
 * skipped the read or EGL could not be initialized. */
static int g_eglRc = -1;
static char g_eglName[512] = "none";
static char g_eglClient[4096];
static char g_eglDisplay[4096];
static int g_eglHasCreateImage;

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
        /* No VkResult exists for "the function is not there"; a sentinel number
         * here would be an invented loader answer. */
        printf(VK_TAG "  physical devices: the loader does not export vkEnumeratePhysicalDevices\n");
        g_vkState = PROBE_NO_ENUM;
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

/* ── question 2: EGL, client and display separately ────────────────────
 * Client extensions answer whether eglCreateImageKHR exists (and, when the EGL
 * is new enough to be asked at all, whether the EGL_KHR_image client extension
 * is advertised); display extensions answer which image targets the display
 * supports (EGL_KHR_image_base for the KHR pixmap path,
 * EGL_EXT_image_dma_buf_import for dma-buf). Whole tokens only: a prefix match
 * would call EGL_EXT_image_dma_buf_import "EGL_EXT_image" and
 * EGL_KHR_image_base "EGL_KHR_image". */
typedef void *(*ProbeEglCreateImage)(EGLDisplay, EGLContext, EGLenum, void *, const EGLint *);

static int hasExt(const char *list, const char *ext) {
    const char *p = list;
    size_t n = strlen(ext);
    if (!list || !n) return 0;
    while (*p) {
        const char *end;
        size_t len;
        while (*p == ' ') p++;
        if (!*p) break;
        end = strchr(p, ' ');
        len = end ? (size_t)(end - p) : strlen(p);
        if (len == n && strncmp(p, ext, n) == 0) return 1;
        if (!end) break;
        p = end + 1;
    }
    return 0;
}

static void printExtAnswer(const char *what, const char *list, const char *ext) {
    if (!list || !list[0]) printf("    %s: unknown\n", what);
    else printf("    %s: %s\n", what, hasExt(list, ext) ? "yes" : "no");
}

static void eglProbe(void) {
    char why[256];
    void *egl;
    PFN_eglGetDisplay getDisplay;
    PFN_eglInitialize initialize;
    PFN_eglQueryString queryString;
    PFN_eglGetError getError;
    ProbeEglCreateImage createImage;
    EGLDisplay dpy;
    const char *s;

    g_eglRc = -1;
    /* The present layer's order: the firmware's own libEGL first, then the
     * library-path candidates. An ANDROIDPAK_EGL_LIB override is final, so a
     * failed override is not answered by searching the library path. */
    egl = apak_gpuOpenEgl(apak_gpuFirmwareEgl, g_eglName, sizeof g_eglName, why, sizeof why);
    if (!egl && !(getenv("ANDROIDPAK_EGL_LIB") && *getenv("ANDROIDPAK_EGL_LIB")))
        egl = apak_gpuOpenEgl(apak_gpuLibraryEgl, g_eglName, sizeof g_eglName, why, sizeof why);
    if (!egl) {
        fprintf(stderr, VK_TAG "EGL: %s\n", why);
        return;
    }
    getDisplay = (PFN_eglGetDisplay)rt_dlsym(egl, "eglGetDisplay");
    initialize = (PFN_eglInitialize)rt_dlsym(egl, "eglInitialize");
    queryString = (PFN_eglQueryString)rt_dlsym(egl, "eglQueryString");
    getError = (PFN_eglGetError)rt_dlsym(egl, "eglGetError");
    createImage = (ProbeEglCreateImage)rt_dlsym(egl, "eglCreateImageKHR");
    if (!getDisplay || !initialize || !queryString) {
        fprintf(stderr, VK_TAG "EGL: %s lacks core entry points (bionic build? wrong glibc?)\n", g_eglName);
        rt_dlclose(egl);
        return;
    }
    /* Client extensions, before any display exists. EGL 1.4 implementations
     * that lack EGL_EXT_client_extensions return NULL here; the exported
     * eglCreateImageKHR below is then the client-side answer. */
    s = queryString(EGL_NO_DISPLAY, EGL_EXTENSIONS);
    if (s) apak_strcpy(g_eglClient, sizeof g_eglClient, s);
    dpy = getDisplay(EGL_NO_DISPLAY);
    if (dpy == EGL_NO_DISPLAY) {
        fprintf(stderr, VK_TAG "EGL: eglGetDisplay(EGL_NO_DISPLAY) returned EGL_NO_DISPLAY\n");
        rt_dlclose(egl);
        return;
    }
    if (initialize(dpy, NULL, NULL) != EGL_TRUE) {
        fprintf(stderr, VK_TAG "EGL: eglInitialize failed (0x%x)\n",
                getError ? (unsigned)getError() : 0);
        rt_dlclose(egl);
        return;
    }
    s = queryString(dpy, EGL_EXTENSIONS);
    if (s) apak_strcpy(g_eglDisplay, sizeof g_eglDisplay, s);
    g_eglHasCreateImage = createImage != NULL;
    g_eglRc = 0;
    rt_dlclose(egl);

    printf(VK_TAG "EGL: %s\n", g_eglName);
    printf(VK_TAG "EGL client extensions (EGL_NO_DISPLAY):\n");
    if (g_eglClient[0]) printf("    %s\n", g_eglClient);
    else printf("    (not queryable — EGL 1.4 without EGL_EXT_client_extensions)\n");
    printf(VK_TAG "EGL display extensions (initialized display):\n");
    printf("    %s\n", g_eglDisplay[0] ? g_eglDisplay : "(none reported)");
    printf(VK_TAG "eglCreateImageKHR: %s\n", g_eglHasCreateImage ? "exported" : "not exported");
    printf(VK_TAG "EGL image support:\n");
    printExtAnswer("EGL_KHR_image (client)", g_eglClient, "EGL_KHR_image");
    printExtAnswer("EGL_KHR_image_base (display)", g_eglDisplay, "EGL_KHR_image_base");
    printExtAnswer("EGL_KHR_image_pixmap (display)", g_eglDisplay, "EGL_KHR_image_pixmap");
    printExtAnswer("EGL_EXT_image_dma_buf_import (display)", g_eglDisplay,
                   "EGL_EXT_image_dma_buf_import");
}

/* -1 unknown, 0 not feasible, 1 KHR EGLImage, 2 dma-buf import only. */
static int eglBridge(void) {
    if (g_eglRc != 0) return -1;
    if (g_eglHasCreateImage && hasExt(g_eglDisplay, "EGL_KHR_image_base")) return 1;
    if (g_eglHasCreateImage && hasExt(g_eglDisplay, "EGL_EXT_image_dma_buf_import")) return 2;
    return 0;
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
    if (!vulkanOnly) eglProbe();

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
        case PROBE_NO_ENUM:
            printf("    The loader does not export vkEnumeratePhysicalDevices: no Vulkan device\n");
            printf("    can be enumerated, so no Vulkan game can start through it.\n");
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
        case PROBE_READY: {
            int bridge = eglBridge();
            printf("    Vulkan instance created; physical devices: %u.\n", g_vkDevices);
            if (!vulkanOnly) {
                if (bridge == 1)
                    printf("    EGLImage bridge feasible: KHR image path (eglCreateImageKHR and the\n"
                           "    display's EGL_KHR_image_base).\n");
                else if (bridge == 2)
                    printf("    EGLImage bridge possible only through dma-buf import (eglCreateImageKHR\n"
                           "    and display EGL_EXT_image_dma_buf_import); the Vulkan side then needs\n"
                           "    VK_EXT_external_memory_dma_buf.\n");
                else if (bridge == 0)
                    printf("    EGLImage bridge NOT feasible: no create function with the display's\n"
                           "    KHR image base, and no EGL_EXT_image_dma_buf_import.\n");
                else
                    printf("    EGLImage bridge unknown: could not read the firmware's EGL extensions.\n");
            }
            printf("    Next step: try a Vulkan game APK with ANDROIDPAK_MISSING=zero.\n");
            printf("    If it fails at vkCreateSwapchainKHR / vkCreateAndroidSurface, the swapchain\n");
            printf("    present path (EGLImage through the EGL present layer) is the next thing to build.\n");
            printf("    See PLAN_2026-12-30.md Part B.\n");
            break;
        }
        default:
            break;
    }
    return 0;
}
