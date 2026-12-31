/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* vulkanbridge.c — PLAN Part B2: game-facing Vulkan dispatch and surfaces.
 *
 * The game's Vulkan calls come from the host libvulkan.so. The bridge
 * interposes the names where the runtime has something to say:
 *
 *   vkEnumerateInstanceExtensionProperties  adds VK_KHR_android_surface when
 *       the bridge can serve an Android surface, so a Vulkan game actually
 *       looks for the path it needs;
 *   vkCreateInstance  filters VK_KHR_android_surface out of the host's
 *       extension list (the host loader is not an Android loader) and, in the
 *       host harness, adds VK_EXT_headless_surface + VK_KHR_surface;
 *   vkCreateAndroidSurfaceKHR  creates a real VkHeadlessSurfaceEXT through the
 *       host when ANDROIDPAK_VULKAN_HEADLESS=1 and the host exports it.
 *       Otherwise it refuses with VK_ERROR_EXTENSION_NOT_PRESENT: the EGLImage
 *       screen path is Part B3 and is not reported as available;
 *   vkCreateSwapchainKHR / vkDestroySwapchainKHR / vkAcquireNextImageKHR /
 *       vkQueuePresentKHR  delegate to the host WSI for a headless surface and
 *       count the calls, so the report says whether a frame was presented.
 *   vkGetInstanceProcAddr / vkGetDeviceProcAddr  hand the game the bridge's
 *       entry points for those names and the host's for everything else, and
 *       record what was asked for and whether it resolved.
 *
 * Why a headless surface: on this build host Mesa's lavapipe has
 * VK_EXT_headless_surface and a real swapchain, so the whole interception and
 * WSI lifecycle can be run against a real Vulkan loader. The Smart Pro's EGL
 * cannot be exercised here (llvmpipe has no dma-buf import), and the device's
 * firmware is still B1; B3's EGLImage present therefore stays device-blocked
 * and the bridge refuses rather than pretending. ANDROIDPAK_VULKAN_HEADLESS is
 * a host harness switch: on a device it would render to nothing, so it is not
 * part of the normal game path.
 *
 * The bridge does not implement Vulkan itself. Every surface/swapchain call it
 * delegates goes to the real loader/ICD; the refusal path returns a Vulkan
 * error before any object exists.
 */
#define _GNU_SOURCE
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

#include "bioniccompat.h"
#include "dlport.h"
#include "vulkanbridge.h"

#define VB_TAG "[androidrt][vulkan] "

typedef int32_t VkResult;
typedef void *VkInstance;
typedef void *VkPhysicalDevice;
typedef void *VkDevice;
typedef void *VkQueue;
typedef void *VkSurfaceKHR;
typedef void *VkSwapchainKHR;

#define VK_SUCCESS 0
#define VK_INCOMPLETE 5
#define VK_ERROR_INITIALIZATION_FAILED (-3)
#define VK_ERROR_EXTENSION_NOT_PRESENT (-7)
#define VK_ERROR_SURFACE_LOST_KHR (-1000000000)

#define VK_STRUCTURE_TYPE_ANDROID_SURFACE_CREATE_INFO_KHR 1000008000
#define VK_STRUCTURE_TYPE_HEADLESS_SURFACE_CREATE_INFO_EXT 1000256000

typedef struct {
    char extensionName[256];
    uint32_t specVersion;
} VkExtensionProperties;

typedef struct {
    int32_t sType;
    const void *pNext;
    uint32_t flags;
    const char *pApplicationName;
    uint32_t applicationVersion;
    const char *pEngineName;
    uint32_t engineVersion;
    uint32_t apiVersion;
} VkApplicationInfo;

typedef struct {
    int32_t sType;
    const void *pNext;
    uint32_t flags;
    const VkApplicationInfo *pApplicationInfo;
    uint32_t enabledLayerCount;
    const char *const *ppEnabledLayerNames;
    uint32_t enabledExtensionCount;
    const char *const *ppEnabledExtensionNames;
} VkInstanceCreateInfo;

typedef struct {
    int32_t sType;
    const void *pNext;
    uint32_t flags;
    void *window;
} VkAndroidSurfaceCreateInfoKHR;

typedef struct {
    int32_t sType;
    const void *pNext;
    uint32_t flags;
} VkHeadlessSurfaceCreateInfoEXT;

typedef void *(*PFN_vkGetInstanceProcAddr)(VkInstance, const char *);
typedef void *(*PFN_vkGetDeviceProcAddr)(VkDevice, const char *);
typedef VkResult (*PFN_vkEnumerateInstanceExtensionProperties)(const char *, uint32_t *,
                                                              VkExtensionProperties *);
typedef VkResult (*PFN_vkCreateInstance)(const VkInstanceCreateInfo *, const void *, VkInstance *);
typedef VkResult (*PFN_vkCreateHeadlessSurfaceEXT)(VkInstance, const VkHeadlessSurfaceCreateInfoEXT *,
                                                   const void *, VkSurfaceKHR *);
typedef VkResult (*PFN_vkCreateAndroidSurfaceKHR)(VkInstance, const VkAndroidSurfaceCreateInfoKHR *,
                                                  const void *, VkSurfaceKHR *);
typedef void (*PFN_vkDestroySurfaceKHR)(VkInstance, VkSurfaceKHR, const void *);
typedef VkResult (*PFN_vkCreateSwapchainKHR)(VkDevice, const void *, const void *, VkSwapchainKHR *);
typedef void (*PFN_vkDestroySwapchainKHR)(VkDevice, VkSwapchainKHR, const void *);
typedef VkResult (*PFN_vkAcquireNextImageKHR)(VkDevice, VkSwapchainKHR, uint64_t, void *, void *,
                                              uint32_t *);
typedef VkResult (*PFN_vkQueuePresentKHR)(VkQueue, const void *);

static void *g_loader;
static PFN_vkGetInstanceProcAddr g_gipa;
static PFN_vkGetDeviceProcAddr g_gdpa;
static PFN_vkEnumerateInstanceExtensionProperties g_enumInst;
static PFN_vkCreateInstance g_createInstance;
static VkInstance g_instance;
static int g_headless;      /* ANDROIDPAK_VULKAN_HEADLESS is on            */
static int g_hostHeadless;  /* the host lists VK_EXT_headless_surface      */

/* Report state. The game may resolve names from more than one thread at
 * startup, so every counter and the name table are under lock. */
static pthread_mutex_t g_lock = PTHREAD_MUTEX_INITIALIZER;
static unsigned g_asked, g_resolved, g_unavailable;
static unsigned g_surfaces, g_swapchains, g_presents, g_refusals;
static struct {
    char name[64];
    int resolved;
} g_names[16];
static int g_nameCount;

static int envOn(const char *name) {
    const char *v = getenv(name);
    return v && (v[0] == '1' || strcasecmp(v, "true") == 0 || strcasecmp(v, "yes") == 0);
}

static int hostListsHeadless(void) {
    VkExtensionProperties *props;
    uint32_t n = 0, i;
    int found = 0;
    if (!g_enumInst) return 0;
    if (g_enumInst(NULL, &n, NULL) != VK_SUCCESS || n == 0) return 0;
    if (n > 4096) return 0; /* a real loader is far below this; no huge alloc */
    props = malloc((size_t)n * sizeof *props);
    if (!props) return 0;
    {
        VkResult rc = g_enumInst(NULL, &n, props);
        if (rc == VK_SUCCESS || rc == VK_INCOMPLETE)
            for (i = 0; i < n; i++)
                if (strcmp(props[i].extensionName, "VK_EXT_headless_surface") == 0) {
                    found = 1;
                    break;
                }
    }
    free(props);
    return found;
}

static void record(const char *name, int resolved) {
    int i;
    if (!name) return;
    pthread_mutex_lock(&g_lock);
    g_asked++;
    if (resolved)
        g_resolved++;
    else
        g_unavailable++;
    for (i = 0; i < g_nameCount; i++)
        if (strcmp(g_names[i].name, name) == 0) break;
    if (i == g_nameCount && g_nameCount < (int)(sizeof g_names / sizeof g_names[0])) {
        snprintf(g_names[g_nameCount].name, sizeof g_names[g_nameCount].name, "%s", name);
        g_names[g_nameCount].resolved = resolved;
        g_nameCount++;
    }
    pthread_mutex_unlock(&g_lock);
}

/* Forward declarations: bridgeAddr() is used by both ProcAddr entry points
 * before their definitions below. */
static VkResult pr_vkEnumerateInstanceExtensionProperties(const char *, uint32_t *, VkExtensionProperties *);
static VkResult pr_vkCreateInstance(const VkInstanceCreateInfo *, const void *, VkInstance *);
static void *pr_vkGetInstanceProcAddr(VkInstance, const char *);
static void *pr_vkGetDeviceProcAddr(VkDevice, const char *);
static VkResult pr_vkCreateAndroidSurfaceKHR(VkInstance, const VkAndroidSurfaceCreateInfoKHR *, const void *,
                                             VkSurfaceKHR *);
static void pr_vkDestroySurfaceKHR(VkInstance, VkSurfaceKHR, const void *);
static VkResult pr_vkCreateSwapchainKHR(VkDevice, const void *, const void *, VkSwapchainKHR *);
static void pr_vkDestroySwapchainKHR(VkDevice, VkSwapchainKHR, const void *);
static VkResult pr_vkAcquireNextImageKHR(VkDevice, VkSwapchainKHR, uint64_t, void *, void *, uint32_t *);
static VkResult pr_vkQueuePresentKHR(VkQueue, const void *);

/* ── the bridge's own entry points ───────────────────────────────────── */

static VkResult pr_vkEnumerateInstanceExtensionProperties(const char *layerName, uint32_t *count,
                                                          VkExtensionProperties *props) {
    VkExtensionProperties host[256];
    uint32_t n = 0, i, kept = 0, need, filled = 0;
    int add, stripAndroid;
    if (!g_enumInst) return VK_ERROR_INITIALIZATION_FAILED;
    if (!count) return VK_ERROR_INITIALIZATION_FAILED;
    if (layerName) return g_enumInst(layerName, count, props); /* layers pass through */
    if (g_enumInst(NULL, &n, NULL) != VK_SUCCESS) return VK_ERROR_INITIALIZATION_FAILED;
    if (n > (uint32_t)(sizeof host / sizeof host[0])) return g_enumInst(NULL, count, props);
    if (n) {
        uint32_t got = n;
        if (g_enumInst(NULL, &got, host) != VK_SUCCESS) return VK_ERROR_INITIALIZATION_FAILED;
        n = got;
    }
    /* Decide once, for both the count query and the fill. A host loader may
     * itself list VK_KHR_android_surface (a real Android loader does). When the
     * bridge cannot serve a surface, strip it: the bridge's own
     * vkCreateAndroidSurfaceKHR would refuse it anyway, so advertising it would
     * be a capability the runtime does not have. When it can serve, keep the
     * host's copy instead of adding a second one. */
    stripAndroid = !(g_headless && g_hostHeadless);
    add = g_headless && g_hostHeadless;
    for (i = 0; i < n; i++) {
        if (strcmp(host[i].extensionName, "VK_KHR_android_surface") != 0) {
            kept++;
        } else if (stripAndroid) {
            /* dropped */
        } else {
            add = 0; /* the host's copy is kept */
        }
    }
    need = kept + (add ? 1u : 0u);
    if (!props) {
        *count = need;
        return VK_SUCCESS;
    }
    for (i = 0; i < n && filled < *count; i++)
        if (!stripAndroid || strcmp(host[i].extensionName, "VK_KHR_android_surface") != 0)
            props[filled++] = host[i];
    if (add && filled < *count) {
        snprintf(props[filled].extensionName, sizeof props[filled].extensionName, "%s", "VK_KHR_android_surface");
        props[filled].specVersion = 6;
        filled++;
    }
    *count = filled;
    return filled < need ? VK_INCOMPLETE : VK_SUCCESS;
}

static VkResult pr_vkCreateInstance(const VkInstanceCreateInfo *createInfo, const void *allocator,
                                    VkInstance *instance) {
    const char *exts[64];
    uint32_t i, n = 0;
    int android = 0, addedHeadless = 0, haveSurface = 0, haveHeadless = 0;
    VkInstanceCreateInfo copy;
    const VkInstanceCreateInfo *use = createInfo;
    VkResult rc;
    if (!g_createInstance || !createInfo) return VK_ERROR_INITIALIZATION_FAILED;
    copy = *createInfo;
    if (createInfo->enabledExtensionCount > 64 ||
        (createInfo->enabledExtensionCount && !createInfo->ppEnabledExtensionNames)) {
        /* Never silently drop an extension. An oversized list goes to the host
         * unchanged; the host can then name the extension it cannot enable. */
        fprintf(stderr, VB_TAG "vkCreateInstance: %u extensions — passing the list through unfiltered\n",
                createInfo->enabledExtensionCount);
        rc = g_createInstance(createInfo, allocator, instance);
        if (rc == VK_SUCCESS) g_instance = instance ? *instance : NULL;
        else fprintf(stderr, VB_TAG "vkCreateInstance failed: %d\n", (int)rc);
        return rc;
    }
    for (i = 0; i < createInfo->enabledExtensionCount && n < 64; i++) {
        const char *e = createInfo->ppEnabledExtensionNames[i];
        if (!e) continue;
        if (strcmp(e, "VK_KHR_android_surface") == 0) {
            android = 1;
            continue; /* the bridge owns this name; the host's Android WSI is not used */
        }
        if (strcmp(e, "VK_KHR_surface") == 0) haveSurface = 1;
        if (strcmp(e, "VK_EXT_headless_surface") == 0) haveHeadless = 1;
        exts[n++] = e;
    }
    if (g_headless && g_hostHeadless) {
        if (!haveSurface && n < 64) exts[n++] = "VK_KHR_surface";
        if (!haveHeadless && n < 64) {
            exts[n++] = "VK_EXT_headless_surface";
            addedHeadless = 1;
        }
    }
    copy.enabledExtensionCount = n;
    copy.ppEnabledExtensionNames = n ? exts : NULL;
    use = &copy; /* even an empty filtered list must replace the original */
    rc = g_createInstance(use, allocator, instance);
    if (rc == VK_SUCCESS) g_instance = instance ? *instance : NULL;
    if (android || addedHeadless)
        fprintf(stderr, VB_TAG "vkCreateInstance: %s%s%s\n",
                android ? "VK_KHR_android_surface filtered (not a host extension)" : "",
                (android && addedHeadless) ? "; " : "",
                addedHeadless ? "VK_EXT_headless_surface enabled" : "");
    if (rc != VK_SUCCESS)
        fprintf(stderr, VB_TAG "vkCreateInstance failed: %d\n", (int)rc);
    return rc;
}

static void *bridgeAddr(const char *name) {
    if (!name) return NULL;
    if (strcmp(name, "vkEnumerateInstanceExtensionProperties") == 0)
        return (void *)(uintptr_t)&pr_vkEnumerateInstanceExtensionProperties;
    if (strcmp(name, "vkCreateInstance") == 0) return (void *)(uintptr_t)&pr_vkCreateInstance;
    if (strcmp(name, "vkGetInstanceProcAddr") == 0) return (void *)(uintptr_t)&pr_vkGetInstanceProcAddr;
    if (strcmp(name, "vkGetDeviceProcAddr") == 0) return (void *)(uintptr_t)&pr_vkGetDeviceProcAddr;
    if (strcmp(name, "vkCreateAndroidSurfaceKHR") == 0)
        return (void *)(uintptr_t)&pr_vkCreateAndroidSurfaceKHR;
    if (strcmp(name, "vkDestroySurfaceKHR") == 0) return (void *)(uintptr_t)&pr_vkDestroySurfaceKHR;
    if (strcmp(name, "vkCreateSwapchainKHR") == 0) return (void *)(uintptr_t)&pr_vkCreateSwapchainKHR;
    if (strcmp(name, "vkDestroySwapchainKHR") == 0) return (void *)(uintptr_t)&pr_vkDestroySwapchainKHR;
    if (strcmp(name, "vkAcquireNextImageKHR") == 0) return (void *)(uintptr_t)&pr_vkAcquireNextImageKHR;
    if (strcmp(name, "vkQueuePresentKHR") == 0) return (void *)(uintptr_t)&pr_vkQueuePresentKHR;
    return NULL;
}

static void *pr_vkGetInstanceProcAddr(VkInstance instance, const char *name) {
    void *p = bridgeAddr(name);
    if (!p) p = g_gipa ? g_gipa(instance, name) : NULL;
    record(name, p != NULL);
    return p;
}

static void *pr_vkGetDeviceProcAddr(VkDevice device, const char *name) {
    void *p = bridgeAddr(name);
    if (!p) p = g_gdpa ? g_gdpa(device, name) : NULL;
    record(name, p != NULL);
    return p;
}

static VkResult pr_vkCreateAndroidSurfaceKHR(VkInstance instance,
                                             const VkAndroidSurfaceCreateInfoKHR *createInfo,
                                             const void *allocator, VkSurfaceKHR *surface) {
    PFN_vkCreateHeadlessSurfaceEXT createHeadless;
    VkHeadlessSurfaceCreateInfoEXT hci = { VK_STRUCTURE_TYPE_HEADLESS_SURFACE_CREATE_INFO_EXT, NULL, 0 };
    VkResult rc;
    void *window = NULL;
    if (!surface) return VK_ERROR_INITIALIZATION_FAILED;
    *surface = NULL;
    if (createInfo) {
        const VkAndroidSurfaceCreateInfoKHR *ci = createInfo;
        window = ci->window;
    }
    if (!g_headless || !g_hostHeadless) {
        pthread_mutex_lock(&g_lock);
        g_refusals++;
        pthread_mutex_unlock(&g_lock);
        fprintf(stderr, VB_TAG "vkCreateAndroidSurfaceKHR refused (VK_ERROR_EXTENSION_NOT_PRESENT): "
                        "no present path — the EGLImage screen bridge is PLAN Part B3, not available "
                        "without the device's EGL/Vulkan measurement%s\n",
                g_headless ? " (ANDROIDPAK_VULKAN_HEADLESS is set but the loader has no "
                             "VK_EXT_headless_surface)" : "");
        return VK_ERROR_EXTENSION_NOT_PRESENT;
    }
    createHeadless = (PFN_vkCreateHeadlessSurfaceEXT)(g_gipa ? g_gipa(instance, "vkCreateHeadlessSurfaceEXT") : NULL);
    if (!createHeadless) {
        pthread_mutex_lock(&g_lock);
        g_refusals++;
        pthread_mutex_unlock(&g_lock);
        fprintf(stderr, VB_TAG "vkCreateAndroidSurfaceKHR refused: the loader accepted "
                        "VK_EXT_headless_surface but exports no vkCreateHeadlessSurfaceEXT\n");
        return VK_ERROR_EXTENSION_NOT_PRESENT;
    }
    rc = createHeadless(instance, &hci, allocator, surface);
    if (rc == VK_SUCCESS) {
        pthread_mutex_lock(&g_lock);
        g_surfaces++;
        pthread_mutex_unlock(&g_lock);
        fprintf(stderr, VB_TAG "headless surface created for the game's Android surface (window %p): "
                        "host harness, no display\n", window);
    } else {
        fprintf(stderr, VB_TAG "vkCreateAndroidSurfaceKHR: headless surface creation failed (%d)\n", (int)rc);
    }
    return rc;
}

static void pr_vkDestroySurfaceKHR(VkInstance instance, VkSurfaceKHR surface, const void *allocator) {
    PFN_vkDestroySurfaceKHR destroy = (PFN_vkDestroySurfaceKHR)(g_gipa ? g_gipa(instance, "vkDestroySurfaceKHR") : NULL);
    if (destroy) destroy(instance, surface, allocator);
}

static VkResult pr_vkCreateSwapchainKHR(VkDevice device, const void *createInfo, const void *allocator,
                                        VkSwapchainKHR *swapchain) {
    PFN_vkCreateSwapchainKHR create = (PFN_vkCreateSwapchainKHR)(g_gdpa ? g_gdpa(device, "vkCreateSwapchainKHR") : NULL);
    VkResult rc;
    if (!create && g_gipa) create = (PFN_vkCreateSwapchainKHR)g_gipa(g_instance, "vkCreateSwapchainKHR");
    if (!create) return VK_ERROR_EXTENSION_NOT_PRESENT;
    rc = create(device, createInfo, allocator, swapchain);
    if (rc == VK_SUCCESS) {
        pthread_mutex_lock(&g_lock);
        g_swapchains++;
        pthread_mutex_unlock(&g_lock);
        fprintf(stderr, VB_TAG "swapchain created through the host WSI (headless)\n");
    } else {
        fprintf(stderr, VB_TAG "vkCreateSwapchainKHR failed: %d\n", (int)rc);
    }
    return rc;
}

static void pr_vkDestroySwapchainKHR(VkDevice device, VkSwapchainKHR swapchain, const void *allocator) {
    PFN_vkDestroySwapchainKHR destroy =
        (PFN_vkDestroySwapchainKHR)(g_gdpa ? g_gdpa(device, "vkDestroySwapchainKHR") : NULL);
    if (!destroy && g_gipa) destroy = (PFN_vkDestroySwapchainKHR)g_gipa(g_instance, "vkDestroySwapchainKHR");
    if (destroy) destroy(device, swapchain, allocator);
}

static VkResult pr_vkAcquireNextImageKHR(VkDevice device, VkSwapchainKHR swapchain, uint64_t timeout,
                                         void *semaphore, void *fence, uint32_t *index) {
    PFN_vkAcquireNextImageKHR acquire =
        (PFN_vkAcquireNextImageKHR)(g_gdpa ? g_gdpa(device, "vkAcquireNextImageKHR") : NULL);
    VkResult rc;
    if (!acquire && g_gipa) acquire = (PFN_vkAcquireNextImageKHR)g_gipa(g_instance, "vkAcquireNextImageKHR");
    if (!acquire) return VK_ERROR_EXTENSION_NOT_PRESENT;
    rc = acquire(device, swapchain, timeout, semaphore, fence, index);
    if (rc != VK_SUCCESS && rc != 1000001003 /* VK_SUBOPTIMAL_KHR */)
        fprintf(stderr, VB_TAG "vkAcquireNextImageKHR failed: %d\n", (int)rc);
    return rc;
}

static VkResult pr_vkQueuePresentKHR(VkQueue queue, const void *presentInfo) {
    PFN_vkQueuePresentKHR present = (PFN_vkQueuePresentKHR)(g_gipa ? g_gipa(g_instance, "vkQueuePresentKHR") : NULL);
    VkResult rc;
    if (!present) return VK_ERROR_SURFACE_LOST_KHR;
    rc = present(queue, presentInfo);
    if (rc == VK_SUCCESS || rc == 1000001003) {
        pthread_mutex_lock(&g_lock);
        g_presents++;
        pthread_mutex_unlock(&g_lock);
    } else {
        fprintf(stderr, VB_TAG "vkQueuePresentKHR failed: %d\n", (int)rc);
    }
    return rc;
}

/* ── installation and report ─────────────────────────────────────────── */

#define SYM(name, fn) { name, (void *)(fn) }
static const ApakSym kVkOverrides[] = {
    SYM("vkEnumerateInstanceExtensionProperties", pr_vkEnumerateInstanceExtensionProperties),
    SYM("vkCreateInstance", pr_vkCreateInstance),
    SYM("vkGetInstanceProcAddr", pr_vkGetInstanceProcAddr),
    SYM("vkGetDeviceProcAddr", pr_vkGetDeviceProcAddr),
    SYM("vkCreateAndroidSurfaceKHR", pr_vkCreateAndroidSurfaceKHR),
    SYM("vkDestroySurfaceKHR", pr_vkDestroySurfaceKHR),
    SYM("vkCreateSwapchainKHR", pr_vkCreateSwapchainKHR),
    SYM("vkDestroySwapchainKHR", pr_vkDestroySwapchainKHR),
    SYM("vkAcquireNextImageKHR", pr_vkAcquireNextImageKHR),
    SYM("vkQueuePresentKHR", pr_vkQueuePresentKHR),
    { NULL, NULL },
};

void apak_vkBridgeInstall(void *loader) {
    if (!loader || g_loader) return;
    g_loader = loader;
    g_gipa = (PFN_vkGetInstanceProcAddr)rt_dlsym(loader, "vkGetInstanceProcAddr");
    g_gdpa = (PFN_vkGetDeviceProcAddr)rt_dlsym(loader, "vkGetDeviceProcAddr");
    g_enumInst = (PFN_vkEnumerateInstanceExtensionProperties)rt_dlsym(
        loader, "vkEnumerateInstanceExtensionProperties");
    g_createInstance = (PFN_vkCreateInstance)rt_dlsym(loader, "vkCreateInstance");
    /* A loader that exports only the ProcAddr entry points is legal; ask it for
     * the two instance functions instead of calling a NULL pointer later. */
    if (!g_enumInst && g_gipa)
        g_enumInst = (PFN_vkEnumerateInstanceExtensionProperties)g_gipa(NULL, "vkEnumerateInstanceExtensionProperties");
    if (!g_createInstance && g_gipa)
        g_createInstance = (PFN_vkCreateInstance)g_gipa(NULL, "vkCreateInstance");
    g_headless = envOn("ANDROIDPAK_VULKAN_HEADLESS");
    g_hostHeadless = hostListsHeadless();
    apak_compatAddOverrides(kVkOverrides);
    fprintf(stderr, VB_TAG "dispatch bridge installed: ProcAddr/CreateInstance/surface overrides; "
                    "headless %s%s\n",
            g_headless ? "on" : "off", g_headless ? (g_hostHeadless ? " (host supports it)" : " (host has no VK_EXT_headless_surface)") : "");
}

void apak_vkBridgeReport(void) {
    unsigned asked, resolved, unavailable, surfaces, swapchains, presents, refusals;
    char names[512];
    int i, used = 0;
    if (!g_loader) return;
    pthread_mutex_lock(&g_lock);
    asked = g_asked;
    resolved = g_resolved;
    unavailable = g_unavailable;
    surfaces = g_surfaces;
    swapchains = g_swapchains;
    presents = g_presents;
    refusals = g_refusals;
    names[0] = '\0';
    for (i = 0; i < g_nameCount; i++) {
        int n = snprintf(names + used, sizeof names - (size_t)used, "%s%s%s", used ? ", " : "",
                         g_names[i].name, g_names[i].resolved ? "" : " (unavailable)");
        if (n < 0 || (size_t)n >= sizeof names - (size_t)used) break;
        used += n;
    }
    pthread_mutex_unlock(&g_lock);
    fprintf(stderr, VB_TAG "dispatch: %u asked, %u resolved, %u unavailable; bridge: %u surface(s), "
                    "%u swapchain(s), %u present(s), %u refusal(s)\n",
            asked, resolved, unavailable, surfaces, swapchains, presents, refusals);
    if (names[0]) fprintf(stderr, VB_TAG "dispatch names: %s\n", names);
}
