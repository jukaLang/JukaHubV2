/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* device.h — which TrimUI handheld the runtime is on, and its panel.
 *
 * One answer for every layer that describes the device to a game: the
 * AConfiguration and system properties, the JNI layer's DisplayMetrics and
 * class packs, and the window the lifecycle issues. JukaHub passes its own
 * detection as ANDROIDPAK_DEVICE (trimui-smart-pro, trimui-brick, ...);
 * without it the device tree is read; the Smart Pro is the default.
 */
#ifndef ANDROIDRT_DEVICE_H
#define ANDROIDRT_DEVICE_H

#include <stddef.h>

typedef struct ApakDevice {
    const char *id;           /* JukaHub's DeviceModel string             */
    const char *manufacturer; /* "TrimUI"                                 */
    const char *model;        /* "Smart Pro"                              */
    const char *board;        /* "tg5040"                                 */
    int panelW, panelH;       /* native landscape panel                   */
    float dpi;                /* physical dots per inch                   */
} ApakDevice;

const ApakDevice *apak_device(void);

/* The window games draw into: ANDROIDRT_WINDOW, else ANDROIDPAK_PANEL, else
 * what the present layer measured (framebuffer / KMS mode), else the
 * device's panel. */
void apak_devicePanel(int *w, int *h);
/* The present layer reports the real scanout size it found. */
void apak_deviceSetMeasuredPanel(int w, int h);

/* Physical dots per inch (ANDROIDPAK_DPI overrides). */
float apak_deviceDpi(void);
/* The logical density Android would configure (DisplayMetrics.densityDpi). */
int apak_deviceDensity(void);

/* The language apps see. JukaHub passes its own interface language as
 * ANDROIDPAK_LANG ("en", "pt-BR", "zh-CN"); a runtime launched directly
 * falls back to JUKAHUB_LANG, then LC_ALL/LANG, and finally en_US. The
 * normalised form is Android's "language_REGION" ("en_US", "pt_BR");
 * apak_deviceLocaleTag is the BCP-47 hyphen form ("en-US") LocaleList and
 * system properties report. */
void apak_deviceLocale(char *out, size_t cap);
void apak_deviceLocaleTag(char *out, size_t cap);
/* Normalise one locale tag; 1 when it named a locale, 0 for empty/C/POSIX. */
int apak_deviceNormalizeLocale(const char *in, char *out, size_t cap);

#endif /* ANDROIDRT_DEVICE_H */
