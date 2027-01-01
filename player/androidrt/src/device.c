/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* device.c — see device.h. */
#define _GNU_SOURCE
#include <ctype.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "device.h"

/* Panels per TrimUI's specifications: the Smart Pro family is 4.96"
 * 1280x720 (1468.6 px diagonal: 296 dpi), the Brick family (Brick, Hammer)
 * 3.2" 1024x768 (1280 px diagonal: 400 dpi). */
static const ApakDevice kDevices[] = {
    { "trimui-smart-pro", "TrimUI", "Smart Pro", "tg5040", 1280, 720, 296.1f },
    { "trimui-smart-pro-s", "TrimUI", "Smart Pro S", "tg5050", 1280, 720, 296.1f },
    { "trimui-brick", "TrimUI", "Brick", "tg3040", 1024, 768, 400.0f },
    { "trimui-hammer", "TrimUI", "Hammer", "tg3040", 1024, 768, 400.0f },
    { "trimui-brick-pro", "TrimUI", "Brick Pro", "tg4040", 1024, 768, 400.0f },
};

static int g_measuredW, g_measuredH;

static int containsWord(const char *hay, const char *needle) {
    char low[512];
    size_t i;
    for (i = 0; hay[i] && i + 1 < sizeof low; i++) low[i] = (char)tolower((unsigned char)hay[i]);
    low[i] = '\0';
    return strstr(low, needle) != NULL;
}

static void readText(const char *path, char *out, size_t cap) {
    FILE *f = fopen(path, "rb");
    size_t n = 0, i;
    out[0] = '\0';
    if (!f) return;
    n = fread(out, 1, cap - 1, f);
    fclose(f);
    for (i = 0; i < n; i++)
        if (out[i] == '\0') out[i] = ' '; /* device-tree strings are NUL separated */
    out[n] = '\0';
}

static const ApakDevice *detect(void) {
    const char *env = getenv("ANDROIDPAK_DEVICE");
    char model[256], compat[256], both[520];
    size_t i;
    if (env && *env) {
        for (i = 0; i < sizeof kDevices / sizeof kDevices[0]; i++)
            if (strcmp(kDevices[i].id, env) == 0) return &kDevices[i];
        if (containsWord(env, "tg3040") || containsWord(env, "brick")) return &kDevices[2];
        if (containsWord(env, "tg5050")) return &kDevices[1];
    }
    readText("/proc/device-tree/model", model, sizeof model);
    readText("/proc/device-tree/compatible", compat, sizeof compat);
    snprintf(both, sizeof both, "%s %s", model, compat);
    if (containsWord(both, "hammer")) return &kDevices[3];
    if (containsWord(both, "tg3040") || containsWord(both, "brick")) return &kDevices[2];
    if (containsWord(both, "tg4040")) return &kDevices[4];
    if (containsWord(both, "tg5050")) return &kDevices[1];
    return &kDevices[0];
}

const ApakDevice *apak_device(void) {
    static const ApakDevice *cached;
    if (!cached) cached = detect();
    return cached;
}

static int parseSize(const char *s, int *w, int *h) {
    int pw = 0, ph = 0;
    if (!s || sscanf(s, "%dx%d", &pw, &ph) != 2 || pw <= 0 || ph <= 0 || pw > 8192 || ph > 8192) return 0;
    *w = pw;
    *h = ph;
    return 1;
}

void apak_devicePanel(int *w, int *h) {
    const ApakDevice *d = apak_device();
    if (parseSize(getenv("ANDROIDRT_WINDOW"), w, h)) return;
    if (parseSize(getenv("ANDROIDPAK_PANEL"), w, h)) return;
    if (g_measuredW > 0 && g_measuredH > 0) {
        *w = g_measuredW;
        *h = g_measuredH;
        return;
    }
    *w = d->panelW;
    *h = d->panelH;
}

void apak_deviceSetMeasuredPanel(int w, int h) {
    if (w > 0 && h > 0 && w <= 8192 && h <= 8192) {
        g_measuredW = w;
        g_measuredH = h;
    }
}

float apak_deviceDpi(void) {
    const ApakDevice *d = apak_device();
    const char *env = getenv("ANDROIDPAK_DPI");
    float v = env ? (float)atof(env) : 0.0f;
    if (v > 50.0f && v < 2000.0f) return v;
    return d->dpi;
}

int apak_deviceDensity(void) { return 320; /* xhdpi: what both panels' sizes call for at handheld distance */ }

/* ── locale ───────────────────────────────────────────────────────────
 * Android apps read the device's language through Locale.getDefault(),
 * Configuration and AConfiguration, and resources.arsc resolves a string
 * per locale. JukaHub's interface has its own language picker (uiLanguageCode
 * in player/i18n.go: en, es, pt-BR, fr, de, it, ru, uk, ja, ko, zh-CN, ar);
 * the launcher passes that code as ANDROIDPAK_LANG, so an app opens in the
 * language the person is already reading JukaHub in. Without the variable
 * (a direct runtime test, or an older launcher) the POSIX locale is the
 * source, and English is the default either way. */
static const struct {
    const char *lang;
    const char *region;
} kLocaleRegions[] = {
    { "en", "US" }, { "es", "ES" }, { "pt", "BR" }, { "fr", "FR" }, { "de", "DE" },
    { "it", "IT" }, { "ru", "RU" }, { "uk", "UA" }, { "ja", "JP" }, { "ko", "KR" },
    { "zh", "CN" }, { "ar", "SA" }, { "nl", "NL" }, { "pl", "PL" }, { "tr", "TR" },
    { "sv", "SE" }, { "da", "DK" }, { "fi", "FI" }, { "nb", "NO" }, { "no", "NO" },
    { "cs", "CZ" }, { "el", "GR" }, { "he", "IL" }, { "hi", "IN" }, { "id", "ID" },
    { "th", "TH" }, { "vi", "VN" }, { "hu", "HU" }, { "ro", "RO" }, { "sk", "SK" },
    { "bg", "BG" }, { "hr", "HR" }, { "ca", "ES" }, { "fa", "IR" }, { "ms", "MY" },
    { "tl", "PH" }, { "et", "EE" }, { "lv", "LV" }, { "lt", "LT" }, { "sl", "SI" },
    { "sr", "RS" }, { "is", "IS" }, { "ga", "IE" }, { "cy", "GB" }, { "eu", "ES" },
    { "gl", "ES" }, { "af", "ZA" }, { "sw", "KE" }, { "bn", "BD" }, { "ur", "PK" },
    { "ta", "IN" }, { "te", "IN" }, { "ml", "IN" }, { "mr", "IN" }, { "gu", "IN" },
    { "kn", "IN" }, { "pa", "IN" }, { "my", "MM" }, { "km", "KH" }, { "lo", "LA" },
};

int apak_deviceNormalizeLocale(const char *in, char *out, size_t cap) {
    char lang[8], region[8];
    size_t ln = 0, rn = 0, i = 0;
    const char *p = in;
    if (!out || !cap) return 0;
    out[0] = '\0';
    if (!p) return 0;
    while (*p == ' ' || *p == '\t') p++;
    if (!*p) return 0;
    if (strcmp(p, "C") == 0 || strncmp(p, "C.", 2) == 0 || strcmp(p, "POSIX") == 0) return 0;
    while (p[i] && p[i] != '_' && p[i] != '-' && p[i] != '.' && p[i] != '@' && ln + 1 < sizeof lang) {
        lang[ln++] = (char)tolower((unsigned char)p[i]);
        i++;
    }
    lang[ln] = '\0';
    if (!ln) return 0;
    if (p[i] == '_' || p[i] == '-') {
        i++;
        while (p[i] && p[i] != '.' && p[i] != '@' && p[i] != '_' && p[i] != '-' && rn + 1 < sizeof region) {
            region[rn++] = (char)toupper((unsigned char)p[i]);
            i++;
        }
    }
    region[rn] = '\0';
    if (!rn) {
        for (i = 0; i < sizeof kLocaleRegions / sizeof kLocaleRegions[0]; i++) {
            if (strcmp(kLocaleRegions[i].lang, lang) == 0) {
                snprintf(region, sizeof region, "%s", kLocaleRegions[i].region);
                break;
            }
        }
    }
    if (region[0]) snprintf(out, cap, "%s_%s", lang, region);
    else snprintf(out, cap, "%s", lang);
    return 1;
}

void apak_deviceLocale(char *out, size_t cap) {
    static const char *const names[] = { "ANDROIDPAK_LANG", "JUKAHUB_LANG", "LC_ALL", "LANG" };
    size_t i;
    if (!out || !cap) return;
    out[0] = '\0';
    for (i = 0; i < sizeof names / sizeof names[0]; i++) {
        const char *v = getenv(names[i]);
        if (!v || !*v) continue;
        if (apak_deviceNormalizeLocale(v, out, cap)) return;
        /* C/POSIX on LC_ALL/LANG is the default locale (English); it must not
         * fall through to a lower-priority variable with another language. */
        if (strcmp(v, "C") == 0 || strncmp(v, "C.", 2) == 0 || strcmp(v, "POSIX") == 0) {
            snprintf(out, cap, "en_US");
            return;
        }
    }
    snprintf(out, cap, "en_US");
}

void apak_deviceLocaleTag(char *out, size_t cap) {
    size_t i;
    if (!out || !cap) return;
    apak_deviceLocale(out, cap);
    for (i = 0; out[i] && i + 1 < cap; i++)
        if (out[i] == '_') out[i] = '-';
}
