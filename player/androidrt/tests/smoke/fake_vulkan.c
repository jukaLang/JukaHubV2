/* fake_vulkan.c — a stand-in host libvulkan.so.1 for the smoke suite.
 *
 * The runner binds the device's Vulkan loader as the virtual "libvulkan.so"
 * every APK imports (src/vulkan.c: apak_vulkanPrepare), and switches the
 * missing-symbol policy to zero — when the player set none — so a Vulkan game's
 * absent extension functions answer NULL instead of trapping. Both halves used
 * to need a real Vulkan device to exercise: no host in CI has libvulkan, so
 * there was no way to see whether a game's Vulkan imports really resolve
 * through the bound handle.
 *
 * This library answers the small core surface the test game imports and logs
 * every call, so the smoke test can see which library the import reached. It
 * is NOT a Vulkan implementation: no instance state, no ICD, no surface or
 * swapchain. Its only job is to make the binding and the missing-symbol
 * policy observable.
 *
 * The instance/device handles are recognizable numbers (0x1a2b3c4d,
 * 0x5e6f7a8b) so a log reader can tell it was this fake, not a real loader.
 * Build with -DFAKE_VK_NO_CREATE for a stub loader without vkCreateInstance, or
 * -DFAKE_VK_NO_ENUM for one that creates an instance but exports no device
 * enumeration (the probe must name the missing export, not invent a VkResult),
 * or -DFAKE_VK_NO_VERSION for a Vulkan 1.0 loader without
 * vkEnumerateInstanceVersion. FAKE_VK_EXTERNAL_MEMORY=1 makes the physical
 * device advertise the dma-buf export extensions.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define EXPORT __attribute__((visibility("default")))

typedef void *VkInstance;
typedef void *VkPhysicalDevice;

/* Declared before the ProcAddr table that hands their addresses out. */
#ifndef FAKE_VK_NO_CREATE
EXPORT int32_t vkCreateInstance(const void *, const void *, VkInstance *);
#endif
EXPORT void vkDestroyInstance(VkInstance, const void *);
#ifndef FAKE_VK_NO_ENUM
EXPORT int32_t vkEnumeratePhysicalDevices(VkInstance, uint32_t *, VkPhysicalDevice *);
#endif
EXPORT int32_t vkCreateDevice(VkPhysicalDevice, const void *, const void *, void **);
EXPORT void vkDestroyDevice(void *, const void *);
EXPORT void *vkGetInstanceProcAddr(VkInstance, const char *);
EXPORT void *vkGetDeviceProcAddr(void *, const char *);

#define FAKE_INSTANCE ((void *)(uintptr_t)0x1a2b3c4d)
#define FAKE_PHYSICAL_DEVICE ((void *)(uintptr_t)0x5e6f7a8b)

/* Opaque create-info pointers: this fake never reads them. Build with
 * -DFAKE_VK_NO_VERSION for a Vulkan 1.0 loader (the Smart Pro's firmware shape:
 * no vkEnumerateInstanceVersion); the probe must report 1.0 and continue. */
#ifndef FAKE_VK_NO_VERSION
EXPORT int32_t vkEnumerateInstanceVersion(uint32_t *apiVersion) {
    fprintf(stderr, "[fakevulkan] vkEnumerateInstanceVersion -> 1.3.280\n");
    if (apiVersion) *apiVersion = (1u << 22) | (3u << 12) | 280u;
    return 0; /* VK_SUCCESS */
}
#endif

/* Failure switches, so the probe's verdict can be exercised for every answer a
 * real device can give: a loader with no ICD (FAKE_VK_FAIL_CREATE), a broken
 * loader that answers success without an instance (FAKE_VK_NULL_INSTANCE), and
 * enumeration failures (FAKE_VK_FAIL_ENUM, FAKE_VK_ZERO_DEVICES). A build with
 * -DFAKE_VK_NO_CREATE is the stub loader that exports no vkCreateInstance. */
#ifndef FAKE_VK_NO_CREATE
EXPORT int32_t vkCreateInstance(const void *createInfo, const void *allocator, VkInstance *instance) {
    (void)createInfo;
    (void)allocator;
    if (getenv("FAKE_VK_FAIL_CREATE")) {
        fprintf(stderr, "[fakevulkan] vkCreateInstance -> VK_ERROR_INCOMPATIBLE_DRIVER (no ICD)\n");
        return -9;
    }
    if (getenv("FAKE_VK_NULL_INSTANCE")) {
        fprintf(stderr, "[fakevulkan] vkCreateInstance -> VK_SUCCESS with a NULL instance handle\n");
        if (instance) *instance = NULL;
        return 0;
    }
    fprintf(stderr, "[fakevulkan] vkCreateInstance -> VK_SUCCESS instance=0x1a2b3c4d\n");
    if (instance) *instance = FAKE_INSTANCE;
    return 0;
}
#endif

EXPORT void vkDestroyInstance(VkInstance instance, const void *allocator) {
    (void)allocator;
    fprintf(stderr, "[fakevulkan] vkDestroyInstance instance=%p\n", instance);
}

#ifndef FAKE_VK_NO_ENUM
EXPORT int32_t vkEnumeratePhysicalDevices(VkInstance instance, uint32_t *count, VkPhysicalDevice *devices) {
    fprintf(stderr, "[fakevulkan] vkEnumeratePhysicalDevices instance=%p devices=%s\n", instance,
            devices ? "array" : "count-only");
    if (getenv("FAKE_VK_FAIL_ENUM")) return -3; /* VK_ERROR_INITIALIZATION_FAILED */
    if (getenv("FAKE_VK_ZERO_DEVICES")) {
        if (count) *count = 0;
        return 0;
    }
    if (!count) return -1; /* VK_ERROR_OUT_OF_HOST_MEMORY, as a real loader would */
    if (!devices) {
        *count = 1;
        return 0;
    }
    if (*count >= 1) {
        devices[0] = FAKE_PHYSICAL_DEVICE;
        *count = 1;
        return 0;
    }
    *count = 0;
    return 5; /* VK_INCOMPLETE */
}
#endif /* FAKE_VK_NO_ENUM */

/* The physical device's extensions. Only the export extensions a Vulkan -> EGL
 * dma-buf bridge needs are advertised, and only under
 * FAKE_VK_EXTERNAL_MEMORY; the default is a device with no export path, so the
 * probe's two-sided verdict can be tested both ways. */
typedef struct {
    char extensionName[256];
    uint32_t specVersion;
} FakeVkExtensionProperties;

EXPORT int32_t vkEnumerateDeviceExtensionProperties(void *physical, const char *layer, uint32_t *count,
                                                    void *props) {
    static const char *const exts[] = {
        "VK_KHR_external_memory", "VK_KHR_external_memory_fd", "VK_EXT_external_memory_dma_buf"
    };
    FakeVkExtensionProperties *out = (FakeVkExtensionProperties *)props;
    uint32_t i, n = (uint32_t)(sizeof exts / sizeof exts[0]);
    (void)physical;
    fprintf(stderr, "[fakevulkan] vkEnumerateDeviceExtensionProperties layer=%s props=%s\n",
            layer ? layer : "(none)", props ? "array" : "count-only");
    if (!count) return -1;
    if (layer || !getenv("FAKE_VK_EXTERNAL_MEMORY")) {
        *count = 0;
        return 0;
    }
    if (!props) {
        *count = n;
        return 0;
    }
    if (*count < n) {
        *count = 0;
        return 5; /* VK_INCOMPLETE */
    }
    memset(out, 0, n * sizeof *out);
    for (i = 0; i < n; i++) strcpy(out[i].extensionName, exts[i]);
    *count = n;
    return 0;
}

EXPORT int32_t vkCreateDevice(VkPhysicalDevice physical, const void *createInfo, const void *allocator,
                              void **device) {
    (void)createInfo;
    (void)allocator;
    fprintf(stderr, "[fakevulkan] vkCreateDevice physical=%p\n", physical);
    if (device) *device = (void *)(uintptr_t)0x7c8d9eaf;
    return 0;
}

EXPORT void vkDestroyDevice(void *device, const void *allocator) {
    (void)allocator;
    fprintf(stderr, "[fakevulkan] vkDestroyDevice device=%p\n", device);
}

EXPORT int32_t vkEnumerateInstanceExtensionProperties(const char *layerName, uint32_t *count, void *props) {
    int listAndroid = getenv("FAKE_VK_LIST_ANDROID") != NULL;
    fprintf(stderr, "[fakevulkan] vkEnumerateInstanceExtensionProperties layer=%s props=%s android=%d\n",
            layerName ? layerName : "(none)", props ? "array" : "count-only", listAndroid);
    if (!count) return 0;
    if (layerName) {
        *count = 0;
        return 0;
    }
    if (!props) {
        *count = listAndroid ? 1u : 0u;
        return 0;
    }
    if (listAndroid && *count >= 1) {
        FakeVkExtensionProperties *p = (FakeVkExtensionProperties *)props;
        memset(p, 0, sizeof *p);
        snprintf(p->extensionName, sizeof p->extensionName, "%s", "VK_KHR_android_surface");
        p->specVersion = 6;
        *count = 1;
        return 0;
    }
    *count = 0;
    return listAndroid ? 5 /* VK_INCOMPLETE */ : 0;
}

/* Function addresses a loader's ProcAddr may hand out. The smoke game asks for
 * vkCreateDevice (resolved) and a name no implementation has (unavailable). */
static void *procAddr(const char *name) {
    if (!name) return NULL;
#ifndef FAKE_VK_NO_CREATE
    if (strcmp(name, "vkCreateInstance") == 0) return (void *)(uintptr_t)&vkCreateInstance;
#endif
    if (strcmp(name, "vkDestroyInstance") == 0) return (void *)(uintptr_t)&vkDestroyInstance;
#ifndef FAKE_VK_NO_ENUM
    if (strcmp(name, "vkEnumeratePhysicalDevices") == 0) return (void *)(uintptr_t)&vkEnumeratePhysicalDevices;
#endif
    if (strcmp(name, "vkEnumerateDeviceExtensionProperties") == 0)
        return (void *)(uintptr_t)&vkEnumerateDeviceExtensionProperties;
    if (strcmp(name, "vkCreateDevice") == 0) return (void *)(uintptr_t)&vkCreateDevice;
    if (strcmp(name, "vkDestroyDevice") == 0) return (void *)(uintptr_t)&vkDestroyDevice;
    if (strcmp(name, "vkGetInstanceProcAddr") == 0) return (void *)(uintptr_t)&vkGetInstanceProcAddr;
    if (strcmp(name, "vkGetDeviceProcAddr") == 0) return (void *)(uintptr_t)&vkGetDeviceProcAddr;
    return NULL;
}

EXPORT void *vkGetInstanceProcAddr(VkInstance instance, const char *name) {
    void *p = procAddr(name);
    (void)instance;
    fprintf(stderr, "[fakevulkan] vkGetInstanceProcAddr %s -> %s\n", name ? name : "(null)",
            p ? "resolved" : "unavailable");
    return p;
}

EXPORT void *vkGetDeviceProcAddr(void *device, const char *name) {
    void *p = procAddr(name);
    (void)device;
    fprintf(stderr, "[fakevulkan] vkGetDeviceProcAddr %s -> %s\n", name ? name : "(null)",
            p ? "resolved" : "unavailable");
    return p;
}

