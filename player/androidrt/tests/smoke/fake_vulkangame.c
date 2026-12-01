/* fake_vulkangame.c — an NDK-shaped NativeActivity game whose library imports
 * libvulkan.so, for the host half of AndroidRT's Vulkan support.
 *
 * It does what a Vulkan game does at startup: vkCreateInstance, then
 * vkGetInstanceProcAddr for a device function and for a name no implementation
 * has, then vkEnumeratePhysicalDevices. Linked NDK-style against the smoke
 * stub libvulkan.so (mkstubs.sh) so the runner's own loader has to bind the
 * imports to the host libvulkan.so.1 named by ANDROIDPAK_VULKAN_LIB — the
 * fake in fake_vulkan.c. The handle the fake writes is the number this game
 * checks, so an empty stub binding (the old failure) leaves the instance NULL
 * and fails the run instead of passing silently.
 *
 * FAKE_VK_CALL_MISSING=1 also calls vkAbsentVulkanFunction, which the fake
 * host does not export: the runner's Vulkan policy (ANDROIDPAK_MISSING=zero,
 * set automatically when a host libvulkan is bound) must answer 0 instead of
 * trapping, which is the behavior a game's absent extension expects.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "actbridge.h"

typedef void *VkInstance;
typedef void *VkPhysicalDevice;

/* The Vulkan structs the game fills in. Layout matches vulkan.h on LP64; the
 * fake loader never reads them, a real one would. */
typedef struct {
    int32_t sType; /* VK_STRUCTURE_TYPE_APPLICATION_INFO = 0 */
    const void *pNext;
    const char *pApplicationName;
    uint32_t applicationVersion;
    const char *pEngineName;
    uint32_t engineVersion;
    uint32_t apiVersion;
} SmokeVkApplicationInfo;

typedef struct {
    int32_t sType; /* VK_STRUCTURE_TYPE_INSTANCE_CREATE_INFO = 1 */
    const void *pNext;
    uint32_t flags;
    const SmokeVkApplicationInfo *pApplicationInfo;
    uint32_t enabledLayerCount;
    const char *const *ppEnabledLayerNames;
    uint32_t enabledExtensionCount;
    const char *const *ppEnabledExtensionNames;
} SmokeVkInstanceCreateInfo;

#define SMOKE_FAKE_INSTANCE ((uintptr_t)0x1a2b3c4d) /* fake_vulkan.c's handle */

extern int32_t vkCreateInstance(const SmokeVkInstanceCreateInfo *, const void *, VkInstance *);
extern void vkDestroyInstance(VkInstance, const void *);
extern int32_t vkEnumeratePhysicalDevices(VkInstance, uint32_t *, VkPhysicalDevice *);
extern void *vkGetInstanceProcAddr(VkInstance, const char *);
extern void vkAbsentVulkanFunction(void); /* compiled into the stub, absent from the host */
extern void ANativeActivity_finish(ANativeActivity *activity);

enum { FAKE_LOG_INFO = 4, FAKE_LOG_ERROR = 6 };
extern int __android_log_print(int prio, const char *tag, const char *fmt, ...);
extern void _exit(int code) __attribute__((noreturn));

static int g_failures;

static void check(int ok, const char *what) {
    __android_log_print(ok ? FAKE_LOG_INFO : FAKE_LOG_ERROR, "VulkanSmoke", "[vulkan-game] %s: %s",
                        ok ? "PASS" : "FAIL", what);
    if (!ok) g_failures++;
}

static void onNativeWindowCreated(ANativeActivity *activity, ANativeWindow *window) {
    SmokeVkApplicationInfo app = {0, NULL, "AndroidRT smoke", 1, "AndroidRT", 1, 1u << 22};
    SmokeVkInstanceCreateInfo info = {1, NULL, 0, &app, 0, NULL, 0, NULL};
    VkInstance instance = NULL;
    VkPhysicalDevice device = NULL;
    uint32_t count = 0;
    void *createDevice;
    void *missingExtension;
    int32_t rc;

    (void)activity;
    (void)window;

    rc = vkCreateInstance(&info, NULL, &instance);
    check(rc == 0 && (uintptr_t)instance == SMOKE_FAKE_INSTANCE,
          "vkCreateInstance reached the host libvulkan and returned its instance");
    if (rc != 0 || !instance) {
        __android_log_print(FAKE_LOG_ERROR, "VulkanSmoke",
                            "[vulkan-game] vkCreateInstance rc=%d instance=%p", (int)rc, instance);
        _exit(3);
    }

    createDevice = vkGetInstanceProcAddr(instance, "vkCreateDevice");
    check(createDevice != NULL, "vkGetInstanceProcAddr(vkCreateDevice) resolved through the host");

    missingExtension = vkGetInstanceProcAddr(instance, "vkFakeExtensionFunction");
    check(missingExtension == NULL, "an unknown extension function is NULL, not a trap");

    rc = vkEnumeratePhysicalDevices(instance, &count, NULL);
    check(rc == 0 && count == 1, "vkEnumeratePhysicalDevices counted the host's one device");

    if (getenv("FAKE_VK_CALL_MISSING")) {
        vkAbsentVulkanFunction();
        check(1, "an absent Vulkan import was called and returned (zero policy)");
    }

    if (count >= 1) {
        count = 1;
        device = NULL;
        rc = vkEnumeratePhysicalDevices(instance, &count, &device);
        check(rc == 0 && (uintptr_t)device == (uintptr_t)0x5e6f7a8b,
              "the physical-device handle is the host's");
    }

    vkDestroyInstance(instance, NULL);
    __android_log_print(g_failures ? FAKE_LOG_ERROR : FAKE_LOG_INFO, "VulkanSmoke",
                        "[vulkan-game] %s (%d failures)", g_failures ? "FAILED" : "all checks passed",
                        g_failures);
    if (g_failures) _exit(3);
    ANativeActivity_finish(activity);
}

ANDROIDRT_EXPORT void ANativeActivity_onCreate(ANativeActivity *activity, void *savedState,
                                               size_t savedStateSize) {
    (void)savedState;
    (void)savedStateSize;
    __android_log_print(FAKE_LOG_INFO, "VulkanSmoke", "[vulkan-game] onCreate");
    activity->callbacks->onNativeWindowCreated = onNativeWindowCreated;
}
