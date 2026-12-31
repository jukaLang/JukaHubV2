/* fake_vulkangame.c — an NDK-shaped NativeActivity game whose library imports
 * libvulkan.so, for the host half of AndroidRT's Vulkan support.
 *
 * It does what a Vulkan game does at startup: vkCreateInstance, then
 * vkGetInstanceProcAddr for a device function and for a name no implementation
 * has, then vkEnumeratePhysicalDevices. Linked NDK-style against the smoke
 * stub libvulkan.so (mkstubs.sh) so the runner's own loader has to bind the
 * imports to the host libvulkan.so.1 named by ANDROIDPAK_VULKAN_LIB — the
 * fake in fake_vulkan.c, or a real loader with a software ICD. A stub binding
 * (the old failure) leaves the instance NULL, so the run fails instead of
 * passing silently.
 *
 * FAKE_VK_CALL_MISSING=1 also calls vkAbsentVulkanFunction, which the fake
 * host does not export: the runner's Vulkan policy (ANDROIDPAK_MISSING=zero,
 * set automatically when a host libvulkan is bound) must answer 0 instead of
 * trapping, which is the behavior a game's absent extension expects.
 *
 * FAKE_VK_WSI=1 drives PLAN B2's surface/swapchain path: it asks for
 * VK_KHR_surface + VK_KHR_android_surface, creates an Android surface, then a
 * device, a swapchain, one acquire and one present. With
 * ANDROIDPAK_VULKAN_HEADLESS=1 and a real loader (Ubuntu's lavapipe) every
 * step is the real Vulkan WSI. Without it, or with the fake loader,
 * vkCreateAndroidSurfaceKHR must return VK_ERROR_EXTENSION_NOT_PRESENT and the
 * game must not proceed — the refusal case. FAKE_VK_WSI=refuse asserts that
 * refusal only.
 *
 * FAKE_VK_EXT_SCAN=1 asks for the instance extension list and logs whether
 * VK_KHR_android_surface is advertised, so the suite can check that the
 * bridge offers it only when it can serve it.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "actbridge.h"

typedef void *VkInstance;
typedef void *VkPhysicalDevice;
typedef void *VkDevice;
typedef void *VkQueue;
typedef void *VkSurfaceKHR;
typedef void *VkSwapchainKHR;
typedef void *VkImage;
typedef int32_t SmokeVkResult_;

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

typedef struct {
    int32_t sType; /* VK_STRUCTURE_TYPE_ANDROID_SURFACE_CREATE_INFO_KHR */
    const void *pNext;
    uint32_t flags;
    void *window;
} SmokeVkAndroidSurfaceCreateInfoKHR;

typedef struct {
    int32_t sType; /* VK_STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO = 2 */
    const void *pNext;
    uint32_t flags;
    uint32_t queueFamilyIndex;
    uint32_t queueCount;
    const float *pQueuePriorities;
} SmokeVkDeviceQueueCreateInfo;

typedef struct {
    int32_t sType; /* VK_STRUCTURE_TYPE_DEVICE_CREATE_INFO = 3 */
    const void *pNext;
    uint32_t flags;
    uint32_t queueCreateInfoCount;
    const SmokeVkDeviceQueueCreateInfo *pQueueCreateInfos;
    uint32_t enabledLayerCount;
    const char *const *ppEnabledLayerNames;
    uint32_t enabledExtensionCount;
    const char *const *ppEnabledExtensionNames;
    const void *pEnabledFeatures;
} SmokeVkDeviceCreateInfo;

typedef struct {
    int32_t sType; /* VK_STRUCTURE_TYPE_SWAPCHAIN_CREATE_INFO_KHR */
    const void *pNext;
    uint32_t flags;
    VkSurfaceKHR surface;
    uint32_t minImageCount;
    int32_t imageFormat;
    int32_t imageColorSpace;
    uint32_t imageExtentWidth, imageExtentHeight;
    uint32_t imageArrayLayers;
    uint32_t imageUsage;
    int32_t imageSharingMode;
    uint32_t queueFamilyIndexCount;
    const uint32_t *pQueueFamilyIndices;
    int32_t preTransform;
    int32_t compositeAlpha;
    int32_t presentMode;
    uint32_t clipped;
    VkSwapchainKHR oldSwapchain;
} SmokeVkSwapchainCreateInfoKHR;

typedef struct {
    int32_t sType; /* VK_STRUCTURE_TYPE_PRESENT_INFO_KHR */
    const void *pNext;
    uint32_t waitSemaphoreCount;
    const void *pWaitSemaphores;
    uint32_t swapchainCount;
    const VkSwapchainKHR *pSwapchains;
    const uint32_t *pImageIndices;
    void *pResults;
} SmokeVkPresentInfoKHR;

typedef struct {
    uint32_t minImageCount, maxImageCount;
    uint32_t currentExtentWidth, currentExtentHeight;
    uint32_t minImageExtentWidth, minImageExtentHeight;
    uint32_t maxImageExtentWidth, maxImageExtentHeight;
    uint32_t maxImageArrayLayers;
    uint32_t supportedTransforms;
    int32_t currentTransform;
    uint32_t supportedCompositeAlpha;
    uint32_t supportedUsageFlags;
} SmokeVkSurfaceCapabilitiesKHR;

typedef struct {
    int32_t format;
    int32_t colorSpace;
} SmokeVkSurfaceFormatKHR;

typedef struct {
    char extensionName[256];
    uint32_t specVersion;
} SmokeVkExtensionProperties;

typedef SmokeVkResult_ (*SmokeCreateSurface)(VkInstance, const SmokeVkAndroidSurfaceCreateInfoKHR *, const void *,
                                             VkSurfaceKHR *);
typedef void (*SmokeDestroySurface)(VkInstance, VkSurfaceKHR, const void *);
typedef SmokeVkResult_ (*SmokeGetCaps)(VkPhysicalDevice, VkSurfaceKHR, SmokeVkSurfaceCapabilitiesKHR *);
typedef SmokeVkResult_ (*SmokeGetFormats)(VkPhysicalDevice, VkSurfaceKHR, uint32_t *, SmokeVkSurfaceFormatKHR *);
typedef SmokeVkResult_ (*SmokeGetSupport)(VkPhysicalDevice, uint32_t, VkSurfaceKHR, uint32_t *);
typedef SmokeVkResult_ (*SmokeCreateDevice)(VkPhysicalDevice, const SmokeVkDeviceCreateInfo *, const void *, VkDevice *);
typedef void (*SmokeGetQueue)(VkDevice, uint32_t, uint32_t, VkQueue *);
typedef SmokeVkResult_ (*SmokeCreateSwapchain)(VkDevice, const SmokeVkSwapchainCreateInfoKHR *, const void *,
                                               VkSwapchainKHR *);
typedef SmokeVkResult_ (*SmokeGetImages)(VkDevice, VkSwapchainKHR, uint32_t *, VkImage *);
typedef SmokeVkResult_ (*SmokeAcquire)(VkDevice, VkSwapchainKHR, uint64_t, void *, void *, uint32_t *);
typedef SmokeVkResult_ (*SmokePresent)(VkQueue, const SmokeVkPresentInfoKHR *);
typedef void (*SmokeDestroySwapchain)(VkDevice, VkSwapchainKHR, const void *);
typedef void (*SmokeDestroyDevice)(VkDevice, const void *);

extern SmokeVkResult_ vkCreateInstance(const SmokeVkInstanceCreateInfo *, const void *, VkInstance *);
extern void vkDestroyInstance(VkInstance, const void *);
extern SmokeVkResult_ vkEnumeratePhysicalDevices(VkInstance, uint32_t *, VkPhysicalDevice *);
extern SmokeVkResult_ vkEnumerateInstanceExtensionProperties(const char *, uint32_t *, SmokeVkExtensionProperties *);
extern void *vkGetInstanceProcAddr(VkInstance, const char *);
extern void vkAbsentVulkanFunction(void); /* compiled into the stub, absent from the host */
extern void ANativeActivity_finish(ANativeActivity *activity);

enum { FAKE_LOG_INFO = 4, FAKE_LOG_ERROR = 6 } ;
extern int __android_log_print(int prio, const char *tag, const char *fmt, ...);
extern void _exit(int code) __attribute__((noreturn));

static int g_failures;

static void check(int ok, const char *what) {
    __android_log_print(ok ? FAKE_LOG_INFO : FAKE_LOG_ERROR, "VulkanSmoke", "[vulkan-game] %s: %s",
                        ok ? "PASS" : "FAIL", what);
    if (!ok) g_failures++;
}

/* The extension list the bridge advertises. A Vulkan game looks for
 * VK_KHR_android_surface before it asks for a surface; the bridge must offer
 * it only when it can serve it. */
static void scanInstanceExtensions(void) {
    SmokeVkExtensionProperties props[64];
    uint32_t n = 0, i;
    int android = 0;
    SmokeVkResult_ rc = vkEnumerateInstanceExtensionProperties(NULL, &n, NULL);
    if (rc != 0) {
        check(0, "vkEnumerateInstanceExtensionProperties counted the instance extensions");
        return;
    }
    if (n > (uint32_t)(sizeof props / sizeof props[0])) n = (uint32_t)(sizeof props / sizeof props[0]);
    if (n && vkEnumerateInstanceExtensionProperties(NULL, &n, props) != 0) {
        check(0, "vkEnumerateInstanceExtensionProperties filled the list");
        return;
    }
    for (i = 0; i < n; i++)
        if (strcmp(props[i].extensionName, "VK_KHR_android_surface") == 0) android = 1;
    __android_log_print(FAKE_LOG_INFO, "VulkanSmoke", "[vulkan-game] instance extensions: %u, android=%d",
                        (unsigned)n, android);
    check(n > 0 || !android, "the extension list is self-consistent");
}

/* PLAN B2: the game's Android surface, a device, a swapchain and one frame.
 * Every call below is a real Vulkan call on the host loader; only the surface
 * kind depends on ANDROIDPAK_VULKAN_HEADLESS. */
static void runWsi(VkInstance instance, VkPhysicalDevice physical, ANativeWindow *window, int refuseOnly) {
    SmokeVkAndroidSurfaceCreateInfoKHR sci = { 1000008000, NULL, 0, window };
    SmokeVkSurfaceCapabilitiesKHR caps;
    SmokeVkSurfaceFormatKHR formats[8];
    SmokeVkDeviceQueueCreateInfo qci = { 2, NULL, 0, 0, 1, NULL };
    SmokeVkDeviceCreateInfo dci = { 3, NULL, 0, 1, &qci, 0, NULL, 1, NULL, NULL };
    SmokeVkSwapchainCreateInfoKHR swci;
    SmokeVkPresentInfoKHR present;
    const char *deviceExts[] = { "VK_KHR_swapchain" };
    float priority = 1.0f;
    VkSurfaceKHR surface = NULL;
    VkDevice device = NULL;
    VkQueue queue = NULL;
    VkSwapchainKHR swapchain = NULL;
    VkImage images[8];
    uint32_t formatCount = 8, imageCount = 8, imageIndex = 0, supported = 0;
    uint32_t w, h;
    SmokeVkResult_ rc;
    SmokeCreateSurface createSurface = (SmokeCreateSurface)vkGetInstanceProcAddr(instance, "vkCreateAndroidSurfaceKHR");
    SmokeDestroySurface destroySurface = (SmokeDestroySurface)vkGetInstanceProcAddr(instance, "vkDestroySurfaceKHR");
    SmokeGetCaps getCaps = (SmokeGetCaps)vkGetInstanceProcAddr(instance, "vkGetPhysicalDeviceSurfaceCapabilitiesKHR");
    SmokeGetFormats getFormats = (SmokeGetFormats)vkGetInstanceProcAddr(instance, "vkGetPhysicalDeviceSurfaceFormatsKHR");
    SmokeGetSupport getSupport = (SmokeGetSupport)vkGetInstanceProcAddr(instance, "vkGetPhysicalDeviceSurfaceSupportKHR");
    SmokeCreateDevice createDevice = (SmokeCreateDevice)vkGetInstanceProcAddr(instance, "vkCreateDevice");
    SmokeGetQueue getQueue = (SmokeGetQueue)vkGetInstanceProcAddr(instance, "vkGetDeviceQueue");
    SmokeCreateSwapchain createSwapchain =
        (SmokeCreateSwapchain)vkGetInstanceProcAddr(instance, "vkCreateSwapchainKHR");
    SmokeGetImages getImages = (SmokeGetImages)vkGetInstanceProcAddr(instance, "vkGetSwapchainImagesKHR");
    SmokeAcquire acquire = (SmokeAcquire)vkGetInstanceProcAddr(instance, "vkAcquireNextImageKHR");
    SmokePresent presentFrame = (SmokePresent)vkGetInstanceProcAddr(instance, "vkQueuePresentKHR");
    SmokeDestroySwapchain destroySwapchain =
        (SmokeDestroySwapchain)vkGetInstanceProcAddr(instance, "vkDestroySwapchainKHR");
    SmokeDestroyDevice destroyDevice = (SmokeDestroyDevice)vkGetInstanceProcAddr(instance, "vkDestroyDevice");

    check(createSurface != NULL, "vkCreateAndroidSurfaceKHR was handed to the game");
    if (!createSurface) return;
    rc = createSurface(instance, &sci, NULL, &surface);
    if (refuseOnly) {
        check(rc == -7 && surface == NULL, "an Android surface without a present path is refused");
        return;
    }
    check(rc == 0 && surface != NULL, "the Android surface was created");
    if (rc != 0 || !surface) return;
    check(getCaps && getFormats && getSupport && createDevice && getQueue && createSwapchain && getImages &&
              acquire && presentFrame && destroySwapchain && destroyDevice,
          "the surface/swapchain entry points resolved");
    if (!getCaps || !getFormats || !createDevice || !getQueue || !createSwapchain || !getImages || !acquire ||
        !presentFrame)
        return;

    rc = getSupport(physical, 0, surface, &supported);
    check(rc == 0 && supported, "the queue family supports the surface");
    rc = getCaps(physical, surface, &caps);
    check(rc == 0, "surface capabilities were read");
    rc = getFormats(physical, surface, &formatCount, formats);
    check(rc == 0 && formatCount > 0, "surface formats were read");
    if (rc != 0 || formatCount == 0) return;

    priority = 1.0f;
    qci.pQueuePriorities = &priority;
    dci.ppEnabledExtensionNames = deviceExts;
    rc = createDevice(physical, &dci, NULL, &device);
    check(rc == 0 && device != NULL, "the Vulkan device was created");
    if (rc != 0 || !device) return;
    getQueue(device, 0, 0, &queue);
    check(queue != NULL, "the device queue was returned");

    w = caps.currentExtentWidth;
    h = caps.currentExtentHeight;
    if (w == 0xffffffffu || h == 0xffffffffu || w == 0 || h == 0) {
        w = 640;
        h = 480;
    }
    memset(&swci, 0, sizeof swci);
    swci.sType = 1000001000;
    swci.surface = surface;
    swci.minImageCount = caps.minImageCount + 1;
    if (caps.maxImageCount && swci.minImageCount > caps.maxImageCount) swci.minImageCount = caps.maxImageCount;
    swci.imageFormat = formats[0].format;
    swci.imageColorSpace = formats[0].colorSpace;
    swci.imageExtentWidth = w;
    swci.imageExtentHeight = h;
    swci.imageArrayLayers = 1;
    swci.imageUsage = 0x10; /* VK_IMAGE_USAGE_COLOR_ATTACHMENT_BIT */
    swci.imageSharingMode = 0; /* exclusive */
    swci.preTransform = 1;     /* identity */
    swci.compositeAlpha = 1;   /* opaque */
    swci.presentMode = 2;      /* FIFO */
    swci.clipped = 1;
    rc = createSwapchain(device, &swci, NULL, &swapchain);
    check(rc == 0 && swapchain != NULL, "the swapchain was created on the host WSI");
    if (rc != 0 || !swapchain) return;
    if (imageCount > (uint32_t)(sizeof images / sizeof images[0]))
        imageCount = (uint32_t)(sizeof images / sizeof images[0]);
    rc = getImages(device, swapchain, &imageCount, images);
    check(rc == 0 && imageCount > 0, "the swapchain images were returned");
    if (rc != 0 || imageCount == 0) return;

    rc = acquire(device, swapchain, UINT64_MAX, NULL, NULL, &imageIndex);
    check(rc == 0 || rc == 1000001003, "an image was acquired");
    memset(&present, 0, sizeof present);
    present.sType = 1000001001;
    present.swapchainCount = 1;
    present.pSwapchains = &swapchain;
    present.pImageIndices = &imageIndex;
    rc = presentFrame(queue, &present);
    check(rc == 0 || rc == 1000001003, "a frame was presented through the host WSI");

    destroySwapchain(device, swapchain, NULL);
    destroyDevice(device, NULL);
    if (destroySurface) destroySurface(instance, surface, NULL);
}

static void onNativeWindowCreated(ANativeActivity *activity, ANativeWindow *window) {
    const char *wsi = getenv("FAKE_VK_WSI");
    SmokeVkApplicationInfo app = {0, NULL, "AndroidRT smoke", 1, "AndroidRT", 1, 1u << 22};
    const char *instanceExts[] = { "VK_KHR_surface", "VK_KHR_android_surface" };
    SmokeVkInstanceCreateInfo info = {1, NULL, 0, &app, 0, NULL, 2, instanceExts};
    VkInstance instance = NULL;
    VkPhysicalDevice device = NULL;
    uint32_t count = 0;
    void *createDevice;
    void *missingExtension;
    SmokeVkResult_ rc;

    (void)window;
    if (getenv("FAKE_VK_EXT_SCAN")) scanInstanceExtensions();

    rc = vkCreateInstance(&info, NULL, &instance);
    check(rc == 0 && instance != NULL,
          "vkCreateInstance reached the host libvulkan and returned an instance");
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
    __android_log_print(FAKE_LOG_INFO, "VulkanSmoke", "[vulkan-game] physical devices: %u", count);
    check(rc == 0 && count >= 1, "vkEnumeratePhysicalDevices counted at least one device");

    if (getenv("FAKE_VK_CALL_MISSING")) {
        vkAbsentVulkanFunction();
        check(1, "an absent Vulkan import was called and returned (zero policy)");
    }

    if (count >= 1) {
        count = 1;
        device = NULL;
        rc = vkEnumeratePhysicalDevices(instance, &count, &device);
        check(rc == 0 && device != NULL, "the physical-device handle is real");
    }

    if (wsi && *wsi && device) runWsi(instance, device, window, strcmp(wsi, "refuse") == 0);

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
