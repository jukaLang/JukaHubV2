/* vulkan.c — Vulkan loader shim for AndroidRT.
 *
 * Vulkan games call vkGetInstanceProcAddr / vkGetDeviceProcAddr to obtain
 * the real Vulkan functions at run time. AndroidRT's runner ships its own
 * libvulkan.so host binding (apak_vulkanPrepare, in runner.c): when the
 * device has a working libvulkan.so.1 it is opened and bound to the virtual
 * name "libvulkan.so" through apak_ldSetHostLib, so a game that imports
 * libvulkan.so (or bundles its own) resolves against the host copy. The
 * runner's bionic loader (bionicld.c) then binds the game's Vulkan symbol
 * imports through that host handle — vkEnumerateInstance, vkCreateInstance,
 * vkCreateDevice and so on resolve to the real host functions.
 *
 * What this shim adds on top of that: a vkGetInstanceProcAddr / vkGetDeviceProcAddr
 * implementation the game calls to obtain *extension* and *device-level*
 * functions at run time. For functions that exist in the host library we return
 * the real address; for ones we cannot support (because the device lacks the
 * Vulkan extension, or the swapchain present path is not wired yet) we return
 * NULL so the game's Vulkan loader treats them as unavailable — not a trap.
 *
 * Right now this shim covers the stable core Vulkan 1.0/1.1 entrypoints plus
 * the most commonly-queried instance/device extensions on mobile Vulkan games.
 * The swapchain present path (EGLImage KHR through the EGL present layer) is
 * NOT wired yet — vkCreateSwapchainKHR / vkCreateAndroidSurface still go to
 * the host and the game will fail at swapchain creation if the device's Vulkan
 * loader cannot present. That is a later milestone (see PLAN_2026-12-30.md).
 *
 * The "report" line is analogous to the JNI report: it lists, once per run,
 * which Vulkan functions the game asked for via vkGetInstanceProcAddr and
 * whether each resolved — useful when a Vulkan game fails and we need to know
 * which extension it wanted.
 */
#define _GNU_SOURCE
#include <errno.h>
#include <stddef.h>
#include <stdio.h>
#include <string.h>

#include "bioniccompat.h"

/* The Vulkan handle types below are opaque pointer-sized handles
 * (VK_DEFINE_HANDLE) that this shim never dereferences: it only forwards names
 * to the host library. The NDK ships vulkan/vulkan.h for a device build, but a
 * host build (the smoke suite's Linux runner) has no Vulkan headers installed,
 * and pulling in libvulkan-dev just to pass a pointer through would be a
 * device-shaped dependency on the test host. So the two handles this file
 * names are declared here when the header is absent. */
#if !defined(VULKAN_H_) && !defined(VK_VERSION_1_0)
typedef struct VkInstance_T *VkInstance;
typedef struct VkDevice_T *VkDevice;
#endif

#define VK_TAG "[androidrt][vulkan] "

/* ── host library handle ──────────────────────────────────────────────── */

static void *g_vulkanHost = NULL;    /* libvulkan.so.1 opened by apak_vulkanPrepare */
static char  g_vulkanName[256] = ""; /* what we opened (for the log) */

void *apak_vulkanHost(void)  { return g_vulkanHost; }
const char *apak_vulkanName(void) { return g_vulkanName[0] ? g_vulkanName : "(none)"; }

int apak_vulkanSetHost(void *h, const char *name) {
    if (!h) {
        g_vulkanHost = NULL;
        g_vulkanName[0] = '\0';
        return 0;
    }
    g_vulkanHost = h;
    if (name) apak_strcpy(g_vulkanName, sizeof g_vulkanName, name);
    return 1;
}

/* ── report: which Vulkan functions a game's dispatch asked for ────────
 *
 * When a Vulkan game is pointed at the runner's vkGetInstanceProcAddr /
 * vkGetDeviceProcAddr (wired later via apak_compatAddOverrides or
 * apak_ldSetHostLib), this records every name it asked for and whether each
 * resolved — a Vulkan analogue of the JNI report, printed by the runner before
 * exit as [androidrt][vulkan] vulkan: ...
 *
 * Right now the game's Vulkan dispatch still comes from the host libvulkan.so
 * it loads (apak_vulkanPrepare binds the host copy as the virtual libvulkan.so
 * the game imports; the bionic loader resolves the game's Vulkan symbol imports
 * through it via resolveGlobal -> SRC_HOST -> dlsym(o->host, name)). The two
 * ProcAddr functions below are the interception shim — kept as scaffolding,
 * NOT wired yet (the game calls the host's vkGetInstanceProcAddr, not these).
 *
 * The report mechanism is useful on device even without interception: it is the
 * hook that, once a Vulkan game is running and failing, tells us which extension
 * functions it wanted. Keep it; defer the ProcAddr wiring until a Vulkan-capable
 * device or host can exercise it (see PLAN_2026-12-30.md Part B).
 */

#define VK_MAX_REPORTED 256

typedef struct {
    char name[128];
    int  resolved;   /* 1 = returned a real address; 0 = NULL (unavailable) */
} ApakVulkanReported;

static ApakVulkanReported g_vkReported[VK_MAX_REPORTED];
static size_t               g_vkReportedN;

void apak_vulkanReportClear(void) {
    size_t i;
    for (i = 0; i < VK_MAX_REPORTED; i++) {
        g_vkReported[i].name[0] = '\0';
        g_vkReported[i].resolved = 0;
    }
    g_vkReportedN = 0;
}

static void apak_vulkanReportOne(const char *name, int resolved) {
    size_t i;
    if (!name) return;
    for (i = 0; i < g_vkReportedN; i++)
        if (strcmp(g_vkReported[i].name, name) == 0) {
            g_vkReported[i].resolved = resolved ? 1 : 0;
            return;
        }
    if (g_vkReportedN < VK_MAX_REPORTED) {
        apak_strcpy(g_vkReported[g_vkReportedN].name, sizeof g_vkReported[g_vkReportedN].name, name);
        g_vkReported[g_vkReportedN].resolved = resolved ? 1 : 0;
        g_vkReportedN++;
    }
}

void apak_vulkanReport(void) {
    size_t i;
    int resolved = 0, unavailable = 0;
    if (g_vkReportedN == 0) return;
    for (i = 0; i < g_vkReportedN; i++) {
        if (g_vkReported[i].resolved) resolved++;
        else unavailable++;
    }
    fprintf(stderr, VK_TAG "vulkan: %zu function(s) queried via vkGetInstanceProcAddr / vkGetDeviceProcAddr — "
            "%d resolved, %d unavailable (NULL returned)\n",
            g_vkReportedN, resolved, unavailable);
    for (i = 0; i < g_vkReportedN; i++) {
        fprintf(stderr, VK_TAG "  vkGet*ProcAddr %s: %s\n",
                g_vkReported[i].name,
                g_vkReported[i].resolved ? "resolved" : "unavailable");
    }
}

/* ── the two ProcAddr functions (interception shim — scaffolding, not wired)
 *
 * These are the runner's answer when the game's dispatch is pointed at the
 * runner (wired later). For functions that exist in the host library they return
 * rt_dlsym(g_vulkanHost, name) — the same real address the host's own
 * vkGetInstanceProcAddr would return; for ones that don't, NULL (unavailable).
 * So when wired, the shim's functional behavior is the same as the host's plus a
 * report line; the value today is the report, which is only exercisable on a
 * Vulkan-capable device or host.
 *
 * NOT wired yet: the game's vkGetInstanceProcAddr / vkGetDeviceProcAddr still
 * come from the host libvulkan.so it loads. To wire, add these two to the
 * compat override table (apak_compatAddOverrides in vulkan_prepare, called from
 * runner.c alongside apak_vulkanPrepare) — that intercepts every resolution for
 * these two names at the compat layer, before any host lib is consulted, so the
 * game's dispatch goes through the runner regardless of whether it loaded its own
 * libvulkan.so or the host's. That is the same mechanism the EGL present layer
 * uses to intercept eglGetDisplay / eglInitialize / ... (kEglOverrides via
 * apak_compatAddOverrides). Then intercept vkCreateSwapchainKHR /
 * vkCreateAndroidSurface here to bridge to EGLImage.
 */
void *apak_vkGetInstanceProcAddr(VkInstance instance, const char *name) {
    void *p;
    (void)instance;
    if (!name) { apak_vulkanReportOne("(null)", 0); return NULL; }
    apak_vulkanReportOne(name, 0);
    if (!g_vulkanHost) return NULL;
    p = rt_dlsym(g_vulkanHost, name);
    if (p) apak_vulkanReportOne(name, 1);
    return p;
}

void *apak_vkGetDeviceProcAddr(VkDevice device, const char *name) {
    void *p;
    (void)device;
    if (!name) { apak_vulkanReportOne("(null)", 0); return NULL; }
    apak_vulkanReportOne(name, 0);
    if (!g_vulkanHost) return NULL;
    p = rt_dlsym(g_vulkanHost, name);
    if (p) apak_vulkanReportOne(name, 1);
    return p;
}
