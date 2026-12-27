/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* vulkanbridge.h — the runner's Vulkan dispatch/surface bridge (see
 * vulkanbridge.c).
 *
 * apak_vkBridgeInstall() is called by apak_vulkanPrepare() after the host
 * loader is bound. It registers the ProcAddr/CreateInstance/surface overrides
 * through the bionic loader's override table, so a game's imports bind here
 * before the host libvulkan.so. apak_vkBridgeReport() prints the per-run report
 * (functions asked for, whether each resolved, and what the bridge did); the
 * runner calls it on every exit path.
 *
 * The bridge offers VK_KHR_android_surface only when it can serve it: with
 * ANDROIDPAK_VULKAN_HEADLESS=1 and a host that exports VK_EXT_headless_surface,
 * an Android surface becomes a real headless Vulkan surface and the game's
 * swapchain runs on the host's WSI (a host harness, not a device present path).
 * Without that, creating an Android surface is refused with
 * VK_ERROR_EXTENSION_NOT_PRESENT and the reason; the EGLImage screen path is
 * PLAN Part B3 and is not claimed as available.
 */
#ifndef ANDROIDRT_VULKANBRIDGE_H
#define ANDROIDRT_VULKANBRIDGE_H

/* Install the overrides for a host loader already opened by vulkan.c. Safe to
 * call once, before the game's libraries load. */
void apak_vkBridgeInstall(void *loader);

/* Print the report line(s): functions asked for and resolved, and the bridge
 * actions (surfaces, swapchains, presents, refusals). */
void apak_vkBridgeReport(void);

#endif /* ANDROIDRT_VULKANBRIDGE_H */
