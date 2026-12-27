/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* vulkan.c — Vulkan host binding for AndroidRT.
 *
 * The runner calls apak_vulkanPrepare() before the game's libraries load:
 *
 *   1. opens the device's Vulkan loader — ANDROIDPAK_VULKAN_LIB when set, else
 *      the host soname libvulkan.so.1 (a game that ships its own libvulkan.so
 *      still wins over this binding: bionicld.c's coreVirtual() leaves
 *      libvulkan.so out of the always-virtual set);
 *   2. binds it under the virtual name "libvulkan.so" with apak_ldSetHostLib,
 *      so the bionic loader resolves the game's Vulkan imports through it;
 *   3. when applyPolicy is set and no ANDROIDPAK_MISSING policy is set,
 *      defaults it to zero: Vulkan games routinely query extension functions
 *      that a device does not have, and a NULL answer is what a game's
 *      dispatch expects. An explicit trap, zero or strict is the player's and
 *      is never overridden. `loader --scan` passes 0: it binds the same loader
 *      but changes no policy, because it runs no game.
 *
 * An ANDROIDPAK_VULKAN_LIB that does not load is FINAL, like
 * ANDROIDPAK_EGL_LIB: the default libvulkan.so.1 does not stand in for it, so
 * the game's Vulkan imports stay unresolved and are named by the loader's
 * undefined-symbol report instead of silently binding a different loader than
 * the one asked for.
 *
 * Part B2 lives in src/vulkanbridge.c: after the binding, the bridge installs
 * vkGetInstanceProcAddr/vkGetDeviceProcAddr, vkCreateInstance, the extension
 * list and the Android-surface/swapchain entry points through
 * apak_compatAddOverrides. An Android surface becomes a real headless surface
 * only when ANDROIDPAK_VULKAN_HEADLESS=1 and the host exports
 * VK_EXT_headless_surface (a host harness); otherwise the bridge refuses it
 * and names the missing EGLImage screen path (Part B3), so no present support
 * is claimed without a present implementation.
 */
#define _GNU_SOURCE
#include <stdio.h>
#include <stdlib.h>

#include "bionicld.h"
#include "dlport.h"
#include "vulkan.h"
#include "vulkanbridge.h"

#define VK_TAG "[androidrt][vulkan] "

/* Returns 1 when a loader was bound, 0 when none was found. A failed
 * ANDROIDPAK_VULKAN_LIB returns 0 too, but it also parks "libvulkan.so" as
 * explicitly unavailable: bionicld.c must not fall back to the default
 * soname, or a negative test ("does this game cope without Vulkan?") would
 * silently run against the host's loader. */
int apak_vulkanPrepare(int applyPolicy) {
    const char *override = getenv("ANDROIDPAK_VULKAN_LIB");
    char name[256];
    const char *why;
    void *host = NULL;

    if (override && *override) {
        host = rt_dlopen(override, 0);
        if (!host) {
            why = rt_dlerror();
            snprintf(name, sizeof name, "ANDROIDPAK_VULKAN_LIB=%s", override);
            apak_ldSetHostLib("libvulkan.so", NULL, name);
            fprintf(stderr, VK_TAG "ANDROIDPAK_VULKAN_LIB %s not loadable (%s) — "
                            "libvulkan.so stays unavailable for the game\n",
                    override, why ? why : "?");
            return 0;
        }
        snprintf(name, sizeof name, "%s (ANDROIDPAK_VULKAN_LIB)", override);
    } else {
        host = rt_dlopen("libvulkan.so.1", 0);
        if (host) snprintf(name, sizeof name, "libvulkan.so.1 (host)");
    }
    if (!host) {
        fprintf(stderr, VK_TAG "no host libvulkan.so found (libvulkan.so.1 is not present on this "
                        "device) — Vulkan games will report missing Vulkan imports\n");
        return 0;
    }
    apak_ldSetHostLib("libvulkan.so", host, name);
    fprintf(stderr, VK_TAG "host libvulkan.so bound — %s\n", name);
    /* A scan measures what the game's imports bind to; installing the bridge
     * there would make its own entry points count as compat overrides. Only a
     * run (applyPolicy=1) gets the dispatch bridge. */
    if (applyPolicy) apak_vkBridgeInstall(host);
    /* Only when the player asked for no policy: an explicit ANDROIDPAK_MISSING
     * (trap, zero or strict) is theirs and stays, so a developer debugging a
     * Vulkan game can still ask for traps. */
    if (applyPolicy && !getenv("ANDROIDPAK_MISSING")) {
        setenv("ANDROIDPAK_MISSING", "zero", 1);
        fprintf(stderr, VK_TAG "ANDROIDPAK_MISSING=zero (Vulkan: unknown symbols return 0/NULL)\n");
    }
    return 1;
}
