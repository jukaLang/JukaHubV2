/* vulkan.c — Vulkan host binding + dispatch-report scaffolding for AndroidRT.
 *
 * The runner calls apak_vulkanPrepare() before the game's libraries load:
 *
 *   1. opens the device's Vulkan loader — ANDROIDPAK_VULKAN_LIB when set, else
 *      the host soname libvulkan.so.1 (a game that ships its own libvulkan.so
 *      still wins over this binding: bionicld.c's coreVirtual() leaves
 *      libvulkan.so out of the always-virtual set);
 *   2. binds it under the virtual name "libvulkan.so" with apak_ldSetHostLib,
 *      so the bionic loader resolves the game's Vulkan imports through it;
 *   3. when no ANDROIDPAK_MISSING policy is set, defaults it to zero: Vulkan
 *      games routinely query extension functions that a device does not have,
 *      and a NULL answer is what a game's dispatch expects. An explicit trap,
 *      zero or strict is the player's and is never overridden;
 *   4. hands the same handle to the report shim below (apak_vulkanSetHost).
 *
 * An ANDROIDPAK_VULKAN_LIB that does not load is FINAL, like
 * ANDROIDPAK_EGL_LIB: the default libvulkan.so.1 does not stand in for it, so
 * the game's Vulkan imports stay unresolved and are named by the loader's
 * undefined-symbol report instead of silently binding a different loader than
 * the one asked for.
 *
 * The ProcAddr shim (apak_vkGetInstanceProcAddr / apak_vkGetDeviceProcAddr) is
 * scaffolding, NOT wired: the game's vkGetInstanceProcAddr and
 * vkGetDeviceProcAddr still come from the host libvulkan.so it loads. When
 * wired (add both names to the compat override table, apak_compatAddOverrides,
 * the way the EGL present layer intercepts eglGetDisplay/...), its functional
 * behavior is the same as the host's — real host addresses for functions the
 * loader exports, NULL otherwise — plus a report of every name the game asked
 * for and whether it resolved. That report is what tells a device run which
 * extension a failing Vulkan game wanted; the interception stays deferred
 * until a Vulkan-capable device or host can exercise it (PLAN Part B).
 */
#define _GNU_SOURCE
#include <stddef.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "bioniccompat.h"
#include "bionicld.h"
#include "dlport.h"
#include "vulkan.h"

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

static void *g_vulkanHost = NULL;    /* the loader apak_vulkanPrepare bound */
static char  g_vulkanName[256] = ""; /* what we opened (for the log) */

void *apak_vulkanHost(void)  { return g_vulkanHost; }
const char *apak_vulkanName(void) { return g_vulkanName[0] ? g_vulkanName : "(none)"; }

void apak_vulkanSetHost(void *h, const char *name) {
    g_vulkanHost = h;
    g_vulkanName[0] = '\0';
    if (h && name) apak_strcpy(g_vulkanName, sizeof g_vulkanName, name);
}

/* ── binding: the one place the runner's Vulkan plumbing lives ─────────
 *
 * Returns 1 when a loader was bound, 0 when none was found. A failed
 * ANDROIDPAK_VULKAN_LIB returns 0 too, but it also parks "libvulkan.so" as
 * explicitly unavailable: bionicld.c must not fall back to the default
 * soname, or a negative test ("does this game cope without Vulkan?") would
 * silently run against the host's loader. */
int apak_vulkanPrepare(void) {
    const char *override = getenv("ANDROIDPAK_VULKAN_LIB");
    char name[256];
    const char *why;
    void *host = NULL;

    if (override && *override) {
        host = rt_dlopen(override, 0);
        if (!host) {
            why = rt_dlerror();
            snprintf(name, sizeof name, "ANDROIDPAK_VULKAN_LIB=%s: %s", override,
                     why ? why : "not loadable");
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
    apak_vulkanSetHost(host, name);
    fprintf(stderr, VK_TAG "host libvulkan.so bound — %s\n", name);
    /* Only when the player asked for no policy: an explicit ANDROIDPAK_MISSING
     * (trap, zero or strict) is theirs and stays, so a developer debugging a
     * Vulkan game can still ask for traps. */
    if (!getenv("ANDROIDPAK_MISSING")) {
        setenv("ANDROIDPAK_MISSING", "zero", 1);
        fprintf(stderr, VK_TAG "ANDROIDPAK_MISSING=zero (Vulkan: unknown symbols return 0/NULL)\n");
    }
    return 1;
}

/* ── report: which Vulkan functions a game's dispatch asked for ────────
 *
 * When a Vulkan game is pointed at the runner's vkGetInstanceProcAddr /
 * vkGetDeviceProcAddr (wired later via apak_compatAddOverrides), this records
 * every name it asked for and whether each resolved — a Vulkan analogue of the
 * JNI report, printed by the runner before exit as
 * [androidrt][vulkan] vulkan: ...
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
