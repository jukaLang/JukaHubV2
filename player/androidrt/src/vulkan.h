/* vulkan.h — the runner's Vulkan host binding (see vulkan.c).
 *
 * Call apak_vulkanPrepare() once before the game's libraries load: it binds
 * the device's libvulkan.so.1 as the virtual "libvulkan.so" and, when
 * applyPolicy is set and the player set no policy, defaults
 * ANDROIDPAK_MISSING to zero for Vulkan. `loader --scan` calls it with 0 so a
 * scan resolves through the same loader without touching the policy. Returns 1
 * when a host loader was bound, 0 when none was found. An explicit
 * ANDROIDPAK_VULKAN_LIB that does not load also returns 0, and parks the
 * virtual name as unavailable instead of falling back to the default soname.
 */
#ifndef ANDROIDRT_VULKAN_H
#define ANDROIDRT_VULKAN_H

int apak_vulkanPrepare(int applyPolicy);

/* Plumbing for the deferred ProcAddr interception (vulkan.c): the host handle
 * and its label, and the report of names a game's dispatch asked for. */
void apak_vulkanSetHost(void *handle, const char *name);
void apak_vulkanReport(void);

#endif /* ANDROIDRT_VULKAN_H */
