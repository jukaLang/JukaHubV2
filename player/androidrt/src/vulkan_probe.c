/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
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
 *   vulkan_probe --staged           also measure JukaHub's staged loader package
 *                                   (data/ps2-vulkan-probe, the PS2 path's modern
 *                                   loader + img_icd.json), a full second pass
 *   vulkan_probe --staged-dir DIR   measure the package in DIR instead of the
 *                                   searched folders (or name it with
 *                                   ANDROIDPAK_STAGED_VULKAN_DIR)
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

/* What the physical device says it can export. The EGL half alone cannot
 * answer the bridge question: an EGL that imports a dma-buf is useless if the
 * Vulkan device cannot export one. */
enum {
    VK_EXT_MEM_KHR = 1,       /* VK_KHR_external_memory */
    VK_EXT_MEM_FD = 2,        /* VK_KHR_external_memory_fd */
    VK_EXT_MEM_DMABUF = 4,    /* VK_EXT_external_memory_dma_buf */
    VK_EXT_MEM_AHB = 8        /* VK_ANDROID_external_memory_android_hardware_buffer */
};
static int g_vkExtKnown;      /* the device extension query ran */
static int g_vkExtCount;
static int g_vkExtFlags;
static char g_vkExtList[512];
static char g_eglClient[4096];
static char g_eglDisplay[4096];
/* 0 absent, 1 a direct export, 2 resolved through eglGetProcAddress. A loader
 * is not required to export an extension entry point: Mesa's libEGL answers
 * eglCreateImageKHR only through eglGetProcAddress, so dlsym alone would call a
 * supported path unsupported. */
static int g_eglImageVia;

/* Every measurement this file keeps, back to its before-open state, so one
 * run can measure two loaders (the firmware's, then a staged package). The EGL
 * half is re-asked for each pass because a staged loader can come with its own
 * ICD but the EGL is the same firmware library either way; asking again costs a
 * dlopen and keeps the two passes independent. */
static void probeReset(void) {
    if (g_vk) rt_dlclose(g_vk);
    g_vk = NULL;
    snprintf(g_vkName, sizeof g_vkName, "%s", "none");
    g_vkState = PROBE_NO_LOADER;
    g_vkCreateRc = 0;
    g_vkEnumRc = 0;
    g_vkDevices = 0;
    g_vkExtKnown = 0;
    g_vkExtCount = 0;
    g_vkExtFlags = 0;
    g_vkExtList[0] = 0;
    g_eglRc = -1;
    snprintf(g_eglName, sizeof g_eglName, "%s", "none");
    g_eglClient[0] = 0;
    g_eglDisplay[0] = 0;
    g_eglImageVia = 0;
}

/* Open exactly this file, naming it in g_vkName as `label`. A path that does
 * not load is final for that pass, exactly like ANDROIDPAK_VULKAN_LIB. */
static int vulkanOpenPath(const char *path, const char *label) {
    if (g_vk) return 1;
    g_vk = rt_dlopen(path, 0);
    if (!g_vk) {
        fprintf(stderr, VK_TAG "%s=%s: %s\n", label, path, rt_dlerror());
        return 0;
    }
    snprintf(g_vkName, sizeof g_vkName, "%s (%s)", path, label);
    return 1;
}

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

typedef struct {
    char extensionName[256];
    uint32_t specVersion;
} ProbeVkExtensionProperties;

typedef int32_t (*PFN_vkEnumerateInstanceVersion)(uint32_t *);
typedef int32_t (*PFN_vkCreateInstance)(const ProbeVkInstanceCreateInfo *, const void *, void **);
typedef void (*PFN_vkDestroyInstance)(void *, const void *);
typedef int32_t (*PFN_vkEnumeratePhysicalDevices)(void *, uint32_t *, void **);
typedef int32_t (*PFN_vkEnumerateDeviceExtensionProperties)(void *, const char *, uint32_t *,
                                                           ProbeVkExtensionProperties *);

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

/* The first physical device's extension list, reduced to the ones a Vulkan ->
 * EGL dma-buf bridge needs. Called only once an instance and a device exist;
 * failure leaves g_vkExtKnown 0 so the verdict cannot claim a path it did not
 * verify. */
#define PROBE_MAX_DEVICE_EXTS 1024
static void vulkanDeviceExtensions(void *instance, PFN_vkEnumeratePhysicalDevices enumerateDevices) {
    PFN_vkEnumerateDeviceExtensionProperties query =
        (PFN_vkEnumerateDeviceExtensionProperties)rt_dlsym(g_vk, "vkEnumerateDeviceExtensionProperties");
    static ProbeVkExtensionProperties props[PROBE_MAX_DEVICE_EXTS];
    void *phys = NULL;
    uint32_t n = 1, got, filled;
    int32_t qrc;
    int i, first = 1;

    if (!query) {
        printf(VK_TAG "  device external memory: could not query (no vkEnumerateDeviceExtensionProperties)\n");
        return;
    }
    if (!enumerateDevices || enumerateDevices(instance, &n, &phys) != 0 || !phys) {
        printf(VK_TAG "  device external memory: could not query (no physical device handle)\n");
        return;
    }
    got = 0;
    if (query(phys, NULL, &got, NULL) != 0) {
        printf(VK_TAG "  device external memory: could not query (vkEnumerateDeviceExtensionProperties failed)\n");
        return;
    }
    if (got == 0) {
        g_vkExtKnown = 1;
        g_vkExtCount = 0;
        printf(VK_TAG "  device external memory: none of the export extensions (0 device extensions)\n");
        return;
    }
    if (got > (uint32_t)(sizeof props / sizeof props[0])) {
        printf(VK_TAG "  device external memory: could not read the list (%u device extensions, more than %u)\n",
               got, (unsigned)(sizeof props / sizeof props[0]));
        return;
    }
    filled = got;
    qrc = query(phys, NULL, &filled, props);
    /* A driver may add an extension between the two calls; the partial answer
     * still contains the names asked about below. Anything else is a failure
     * and must leave the verdict unable to confirm an export path. */
    if (qrc != 0 && qrc != 5) {
        printf(VK_TAG "  device external memory: could not read the list (%s)\n", vkResultName(qrc));
        return;
    }
    got = filled;
    g_vkExtKnown = 1;
    g_vkExtCount = (int)got;
    for (i = 0; i < (int)got; i++) {
        const char *name = props[i].extensionName;
        const char *flag = NULL;
        if (strcmp(name, "VK_KHR_external_memory") == 0) {
            g_vkExtFlags |= VK_EXT_MEM_KHR; flag = "VK_KHR_external_memory";
        } else if (strcmp(name, "VK_KHR_external_memory_fd") == 0) {
            g_vkExtFlags |= VK_EXT_MEM_FD; flag = "VK_KHR_external_memory_fd";
        } else if (strcmp(name, "VK_EXT_external_memory_dma_buf") == 0) {
            g_vkExtFlags |= VK_EXT_MEM_DMABUF; flag = "VK_EXT_external_memory_dma_buf";
        } else if (strcmp(name, "VK_ANDROID_external_memory_android_hardware_buffer") == 0) {
            g_vkExtFlags |= VK_EXT_MEM_AHB; flag = "VK_ANDROID_external_memory_android_hardware_buffer";
        }
        if (flag) {
            size_t used = strlen(g_vkExtList);
            snprintf(g_vkExtList + used, sizeof g_vkExtList - used, "%s%s", first ? "" : ", ", flag);
            first = 0;
        }
    }
    printf(VK_TAG "  device external memory: %s%s\n", g_vkExtFlags ? g_vkExtList : "none of the export extensions",
           g_vkExtFlags ? "" : " (bridge cannot export an image)");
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
            if (devices) vulkanDeviceExtensions(instance, enumerateDevices);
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
    PFN_eglGetProcAddress getProcAddress;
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
    getProcAddress = (PFN_eglGetProcAddress)rt_dlsym(egl, "eglGetProcAddress");
    createImage = (ProbeEglCreateImage)rt_dlsym(egl, "eglCreateImageKHR");
    if (createImage) {
        g_eglImageVia = 1;
    } else if (getProcAddress &&
               (createImage = (ProbeEglCreateImage)getProcAddress("eglCreateImageKHR")) != NULL) {
        g_eglImageVia = 2;
    }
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
    g_eglRc = 0;
    rt_dlclose(egl);

    printf(VK_TAG "EGL: %s\n", g_eglName);
    printf(VK_TAG "EGL client extensions (EGL_NO_DISPLAY):\n");
    if (g_eglClient[0]) printf("    %s\n", g_eglClient);
    else printf("    (not queryable — EGL 1.4 without EGL_EXT_client_extensions)\n");
    printf(VK_TAG "EGL display extensions (initialized display):\n");
    printf("    %s\n", g_eglDisplay[0] ? g_eglDisplay : "(none reported)");
    printf(VK_TAG "eglCreateImageKHR: %s\n",
           g_eglImageVia == 1 ? "exported" : g_eglImageVia == 2 ? "via eglGetProcAddress" : "not found");
    printf(VK_TAG "EGL image support:\n");
    printExtAnswer("EGL_KHR_image (client)", g_eglClient, "EGL_KHR_image");
    printExtAnswer("EGL_KHR_image_base (display)", g_eglDisplay, "EGL_KHR_image_base");
    printExtAnswer("EGL_KHR_image_pixmap (display)", g_eglDisplay, "EGL_KHR_image_pixmap");
    printExtAnswer("EGL_EXT_image_dma_buf_import (display)", g_eglDisplay,
                   "EGL_EXT_image_dma_buf_import");
}

/* The bridge question has two sides. For Vulkan to present through EGL it must
 * export an image (dma-buf), and EGL must import one; an EGL that can import a
 * dma-buf is not enough when the Vulkan device has no dma-buf export. The KHR
 * pixmap target alone gives Vulkan no export path either (it is a GL/EGL image
 * source), so it is reported, not sold as feasible. */
enum {
    BRIDGE_UNKNOWN = -1,   /* EGL or the device extensions could not be read */
    BRIDGE_NONE = 0,       /* neither EGL side has the pieces */
    BRIDGE_DMABUF = 1,     /* both sides support the dma-buf import path */
    BRIDGE_EGL_ONLY = 2,   /* EGL could import, the Vulkan device cannot export */
    BRIDGE_PIXMAP_ONLY = 3 /* only the pixmap image target, no dma-buf import */
};
static int eglBridge(void) {
    int eglDma, eglPixmap, vkExport;
    if (g_eglRc != 0 || !g_vkExtKnown) return BRIDGE_UNKNOWN;
    eglDma = g_eglImageVia && hasExt(g_eglDisplay, "EGL_KHR_image_base") &&
             hasExt(g_eglDisplay, "EGL_EXT_image_dma_buf_import");
    eglPixmap = g_eglImageVia && hasExt(g_eglDisplay, "EGL_KHR_image_base") &&
                hasExt(g_eglDisplay, "EGL_KHR_image_pixmap");
    /* VK_EXT_external_memory_dma_buf is the addendum to VK_KHR_external_memory_fd
     * that names the dma-buf handle; both are needed to export one. */
    vkExport = (g_vkExtFlags & VK_EXT_MEM_DMABUF) && (g_vkExtFlags & VK_EXT_MEM_FD);
    if (eglDma && vkExport) return BRIDGE_DMABUF;
    if (eglDma) return BRIDGE_EGL_ONLY;
    if (eglPixmap) return BRIDGE_PIXMAP_ONLY;
    return BRIDGE_NONE;
}


/* ── the verdict ──────────────────────────────────────────────────────
 * One state, one next step. Only READY gives the "try a Vulkan game" /
 * EGLImage advice: a loader that cannot create an instance, writes no instance
 * handle, does not export device enumeration, fails enumeration or reports zero
 * devices is a different measurement with a different next step. */
static void printVerdict(int vulkanOnly) {
    printf(VK_TAG "verdict:\n");
    if (!g_vk) {
        printf("    No libvulkan.so found on this device — Vulkan games cannot run through\n");
        printf("    AndroidRT unless a Vulkan userspace driver is installed. Some TrimUI\n");
        printf("    firmware ships an old Vulkan 1.0 loader (no vkEnumerateInstanceVersion);\n");
        printf("    if this device has one, name it with ANDROIDPAK_VULKAN_LIB, or name a\n");
        printf("    staged loader (the PS2 path stages a modern loader + IMG ICD under\n");
        printf("    data/ps2-vulkan-probe). Without a working loader, Vulkan is not feasible.\n");
        printf("    The runner still binds libvulkan.so as a VK_HOST virtual lib (bionicld.c\n");
        printf("    kVirtual[]), so a game that ships its own libvulkan.so and does not need\n");
        printf("    to render (compute-only, or falls back to GLES) would still load — but a\n");
        printf("    game that needs Vulkan rendering will fail at swapchain creation.\n");
        return;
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
                if (bridge == BRIDGE_DMABUF)
                    printf("    EGLImage bridge feasible: dma-buf import path (eglCreateImageKHR,\n"
                           "    EGL_EXT_image_dma_buf_import, and Vulkan's VK_EXT_external_memory_dma_buf +\n"
                           "    VK_KHR_external_memory_fd).\n");
                else if (bridge == BRIDGE_EGL_ONLY)
                    printf("    EGLImage bridge NOT feasible: EGL can import a dma-buf, but the Vulkan\n"
                           "    device does not expose VK_EXT_external_memory_dma_buf +\n"
                           "    VK_KHR_external_memory_fd, so it cannot export its images.\n");
                else if (bridge == BRIDGE_PIXMAP_ONLY)
                    printf("    EGLImage bridge NOT feasible: only the EGL_KHR_image_pixmap target is\n"
                           "    present, which gives Vulkan no export path; dma-buf import is missing.\n");
                else if (bridge == BRIDGE_NONE)
                    printf("    EGLImage bridge NOT feasible: no create function with the display's\n"
                           "    KHR image base, and no EGL_EXT_image_dma_buf_import.\n");
                else if (g_eglRc != 0)
                    printf("    EGLImage bridge unknown: could not read the firmware's EGL extensions.\n");
                else
                    printf("    EGLImage bridge unknown: the device's extensions could not be queried,\n"
                           "    so a Vulkan export path cannot be confirmed.\n");
                if (g_vkExtFlags & VK_EXT_MEM_AHB)
                    printf("    The device exposes VK_ANDROID_external_memory_android_hardware_buffer;\n"
                           "    AndroidRT implements no AHardwareBuffer JNI, so that path is not usable.\n");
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
}

/* ── one measurement pass ───────────────────────────────────────────────
 * Both questions against one loader, then the verdict. `stagedPath` NULL asks
 * vulkanOpen() — the env override, else the library path — which is the
 * firmware's own loader; a path measures exactly that file. */
static void probeRun(const char *stagedPath, const char *stagedLabel, int vulkanOnly) {
    probeReset();
    if (stagedPath)
        (void)vulkanOpenPath(stagedPath, stagedLabel);
    else
        (void)vulkanOpen();
    /* Open before naming: vulkanOpen reports what was opened (the override or
     * the soname found on the library path), so it must not run after the name
     * is printed and read "none" beside a probe that then succeeds. */
    printf(VK_TAG "  libvulkan: %s\n", g_vkName);
    if (g_vk) vulkanQuery();
    if (!vulkanOnly) eglProbe();
    printVerdict(vulkanOnly);
}

/* ── the staged JukaHub package ─────────────────────────────────────────
 * JukaHub's PS2 path stages a modern loader and the PowerVR ICD manifest in
 * data/ps2-vulkan-probe (ps2_vulkan_env.go: ps2VulkanProbeFolder). One device
 * run can then measure both loaders: the firmware's, then that package's, which
 * is what --staged does. ANDROIDPAK_STAGED_VULKAN_DIR names another folder, and
 * --staged-dir takes a path on the command line. A folder without a loader is
 * not a package, and a package without img_icd.json is measured without an ICD
 * override (the loader then has to find its own). */
static int fileReadable(const char *path) {
    FILE *f = fopen(path, "rb");
    if (!f) return 0;
    fclose(f);
    return 1;
}

/* Path buffers here hold three pieces at most and a device path can be long;
 * these truncate instead of letting snprintf's sizes turn into warnings in
 * every build of the probe. */
static void copyTrunc(char *dst, size_t cap, const char *src) {
    size_t n;
    if (!cap) return;
    n = strlen(src);
    if (n >= cap) n = cap - 1;
    memcpy(dst, src, n);
    dst[n] = 0;
}

static void catTrunc(char *dst, size_t cap, const char *src) {
    size_t used = strlen(dst);
    if (used + 1 >= cap) return;
    copyTrunc(dst + used, cap - used, src);
}

static int findStaged(const char *explicitDir, char *dirOut, size_t dirCap, char *libOut, size_t libCap,
                      char *icdOut, size_t icdCap) {
    static const char *suffix[] = {"/libvulkan.so.1", "/libvulkan.so"};
    const char *data = getenv("ANDROIDPAK_DATA");
    const char *home = getenv("JUKAHUB_HOME");
    char candidates[5][600];
    int n = 0, i, k;

    dirOut[0] = libOut[0] = icdOut[0] = 0;
    if (explicitDir && *explicitDir)
        copyTrunc(candidates[n++], sizeof candidates[0], explicitDir);
    if (data && *data) {
        copyTrunc(candidates[n], sizeof candidates[0], data);
        catTrunc(candidates[n++], sizeof candidates[0], "/ps2-vulkan-probe");
    }
    if (home && *home) {
        copyTrunc(candidates[n], sizeof candidates[0], home);
        catTrunc(candidates[n++], sizeof candidates[0], "/data/ps2-vulkan-probe");
    }
    copyTrunc(candidates[n++], sizeof candidates[0], "data/" "ps2-vulkan-probe");
    copyTrunc(candidates[n++], sizeof candidates[0], "/mnt/SDCARD/Apps/JukaHub/data/ps2-vulkan-probe");

    for (i = 0; i < n; i++) {
        for (k = 0; k < (int)(sizeof suffix / sizeof suffix[0]); k++) {
            char probe[700];
            copyTrunc(probe, sizeof probe, candidates[i]);
            catTrunc(probe, sizeof probe, suffix[k]);
            if (!fileReadable(probe)) continue;
            copyTrunc(dirOut, dirCap, candidates[i]);
            copyTrunc(libOut, libCap, probe);
            {
                char icd[700];
                copyTrunc(icd, sizeof icd, candidates[i]);
                catTrunc(icd, sizeof icd, "/img_icd.json");
                if (fileReadable(icd)) copyTrunc(icdOut, icdCap, icd);
            }
            return 1;
        }
    }
    return 0;
}

int main(int argc, char **argv) {
    int vulkanOnly = 0, measureStaged = 0;
    const char *stagedDirArg = NULL;
    char stagedDir[600], stagedLib[700], stagedIcd[700];
    int i;

    for (i = 1; i < argc; i++) {
        if (strcmp(argv[i], "--vulkan-only") == 0)
            vulkanOnly = 1;
        else if (strcmp(argv[i], "--staged") == 0)
            measureStaged = 1;
        else if (strcmp(argv[i], "--staged-dir") == 0 && i + 1 < argc)
            stagedDirArg = argv[++i];
    }

    /* --staged-dir names a folder; ANDROIDPAK_STAGED_VULKAN_DIR is the same
     * choice for a script that then runs the probe without arguments. */
    if (!stagedDirArg) stagedDirArg = getenv("ANDROIDPAK_STAGED_VULKAN_DIR");

    printf(VK_TAG "Vulkan readiness probe\n");
    printf(VK_TAG "  device: %s\n", apak_device() ? apak_device()->model : "(unknown)");
    probeRun(NULL, NULL, vulkanOnly);

    if (!findStaged(stagedDirArg, stagedDir, sizeof stagedDir, stagedLib, sizeof stagedLib, stagedIcd,
                    sizeof stagedIcd)) {
        if (measureStaged)
            printf(VK_TAG "  staged loader: none found (data/ps2-vulkan-probe has no libvulkan.so[.1])\n");
        return 0;
    }
    if (!measureStaged) {
        printf(VK_TAG "  staged loader: %s (pass --staged to measure it too)\n", stagedDir);
        return 0;
    }
    /* The staged package is a loader and the ICD manifest that goes with it:
     * the manifest is what makes the PowerVR driver visible to it. An explicit
     * VK_ICD_FILENAMES stays the caller's. */
    if (stagedIcd[0] && (!getenv("VK_ICD_FILENAMES") || !*getenv("VK_ICD_FILENAMES")))
        setenv("VK_ICD_FILENAMES", stagedIcd, 0);
    printf("\n");
    printf(VK_TAG "second pass: staged loader\n");
    printf(VK_TAG "  folder: %s\n", stagedDir);
    if (stagedIcd[0]) printf(VK_TAG "  ICD manifest: %s\n", stagedIcd);
    probeRun(stagedLib, "staged", vulkanOnly);
    return 0;
}
