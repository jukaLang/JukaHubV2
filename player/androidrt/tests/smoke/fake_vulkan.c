/* fake_vulkan.c — a stand-in host libvulkan.so.1 for the smoke suite.
 *
 * The runner binds the device's Vulkan loader as the virtual "libvulkan.so"
 * every APK imports (src/runner.c: apak_vulkanPrepare), and switches the
 * missing-symbol policy to zero so a Vulkan game's absent extension functions
 * answer NULL instead of trapping. Both halves used to need a real Vulkan
 * device to exercise: no host in CI has libvulkan, so there was no way to see
 * whether a game's Vulkan imports really resolve through the bound handle.
 *
 * This library answers the small core surface the test game imports, with
 * recognizable handle values the game checks, and logs every call so the
 * smoke test can see which library the import reached. It is NOT a Vulkan
 * implementation: no instance state, no ICD, no surface or swapchain. Its only
 * job is to make the binding and the missing-symbol policy observable.
 *
 * Handle sentinels are the same numbers fake_vulkangame.c checks:
 *   instance 0x1a2b3c4d, physical device 0x5e6f7a8b.
 */
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#define EXPORT __attribute__((visibility("default")))

typedef void *VkInstance;
typedef void *VkPhysicalDevice;

/* Declared before the ProcAddr table that hands their addresses out. */
EXPORT int32_t vkCreateInstance(const void *, const void *, VkInstance *);
EXPORT void vkDestroyInstance(VkInstance, const void *);
EXPORT int32_t vkEnumeratePhysicalDevices(VkInstance, uint32_t *, VkPhysicalDevice *);
EXPORT int32_t vkCreateDevice(VkPhysicalDevice, const void *, const void *, void **);
EXPORT void vkDestroyDevice(void *, const void *);
EXPORT void *vkGetInstanceProcAddr(VkInstance, const char *);
EXPORT void *vkGetDeviceProcAddr(void *, const char *);

#define FAKE_INSTANCE ((void *)(uintptr_t)0x1a2b3c4d)
#define FAKE_PHYSICAL_DEVICE ((void *)(uintptr_t)0x5e6f7a8b)

/* Opaque create-info pointers: this fake never reads them. */
EXPORT int32_t vkEnumerateInstanceVersion(uint32_t *apiVersion) {
    fprintf(stderr, "[fakevulkan] vkEnumerateInstanceVersion -> 1.3.280\n");
    if (apiVersion) *apiVersion = (1u << 22) | (3u << 12) | 280u;
    return 0; /* VK_SUCCESS */
}

EXPORT int32_t vkCreateInstance(const void *createInfo, const void *allocator, VkInstance *instance) {
    (void)createInfo;
    (void)allocator;
    fprintf(stderr, "[fakevulkan] vkCreateInstance -> VK_SUCCESS instance=0x1a2b3c4d\n");
    if (instance) *instance = FAKE_INSTANCE;
    return 0;
}

EXPORT void vkDestroyInstance(VkInstance instance, const void *allocator) {
    (void)allocator;
    fprintf(stderr, "[fakevulkan] vkDestroyInstance instance=%p\n", instance);
}

EXPORT int32_t vkEnumeratePhysicalDevices(VkInstance instance, uint32_t *count, VkPhysicalDevice *devices) {
    fprintf(stderr, "[fakevulkan] vkEnumeratePhysicalDevices instance=%p devices=%s\n", instance,
            devices ? "array" : "count-only");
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
    fprintf(stderr, "[fakevulkan] vkEnumerateInstanceExtensionProperties layer=%s props=%s\n",
            layerName ? layerName : "(none)", props ? "array" : "count-only");
    if (count) *count = 0;
    return 0;
}

/* Function addresses a loader's ProcAddr may hand out. The smoke game asks for
 * vkCreateDevice (resolved) and a name no implementation has (unavailable). */
static void *procAddr(const char *name) {
    if (!name) return NULL;
    if (strcmp(name, "vkCreateInstance") == 0) return (void *)(uintptr_t)&vkCreateInstance;
    if (strcmp(name, "vkDestroyInstance") == 0) return (void *)(uintptr_t)&vkDestroyInstance;
    if (strcmp(name, "vkEnumeratePhysicalDevices") == 0) return (void *)(uintptr_t)&vkEnumeratePhysicalDevices;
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

