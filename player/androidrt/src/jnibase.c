/* jnibase.c — the framework classes every JNI-using game reaches for,
 * implemented in C on top of jnienv.c's object model:
 *
 *   java.lang   Object Class ClassLoader String Throwable (+ the common
 *               exceptions) Integer Long Boolean Float Double Thread System
 *               Runtime; java.util.Locale; java.io.File; java.nio buffers
 *   android     Context/ContextWrapper/Activity/NativeActivity/Application,
 *               ApplicationInfo, AssetManager, Resources, Configuration,
 *               DisplayMetrics, WindowManager/Display/Window/View, Intent,
 *               Uri, Process, SystemClock, util.Log, KeyEvent, MotionEvent,
 *               InputDevice, Surface, Point/Rect;
 *               the services an app asks for at startup: ConnectivityManager
 *               (+NetworkInfo), PowerManager (+WakeLock), BatteryManager,
 *               Vibrator, hardware/display/DisplayManager; and
 *               android.os.Environment (the folders an app saves into);
 *               the sound classes an app loads samples and music with:
 *               android.media.SoundPool and android.media.MediaPlayer;
 *               Context.getSharedPreferences and its SharedPreferences/Editor
 *               (settings that persist across runs, in Android's own XML file)
 *
 * Values describe the handheld truthfully (panel size, DPI, memory, locale,
 * the persistent data folder JukaHub passes as ANDROIDPAK_DATA). Services
 * the device does not have answer as absent (getSystemService → null for
 * unknown names, permissions for camera/microphone/location denied).
 * android.os.Build is deliberately NOT here: generic games see it as an
 * unknown class in the compatibility report.
 */
#define _GNU_SOURCE
#include <errno.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
#if !defined(_WIN32)
#include <dirent.h>
#include <ifaddrs.h>
#include <net/if.h>
#include <sched.h>
#include <sys/statvfs.h>
#include <sys/syscall.h>
#include <unistd.h>
#endif

#include "actbridge.h"
#include "apkzip.h"
#include "device.h"
#include "jni.h"
#include "wavmix.h"

#define IMPL(name) static void name(ApakJCall *c)
#define ARG(i) ((ApakJObject *)c->args[i].l)
#define ARGS(i) apak_jniStringUtf(ARG(i))
#define RETS(s) (c->ret.l = apak_jniNewString(s))
#define RETO(o) (c->ret.l = (o))
#define RETI(v) (c->ret.i = (int32_t)(v))
#define RETJ(v) (c->ret.j = (int64_t)(v))
#define RETZ(v) (c->ret.z = (v) ? 1 : 0)
#define RETF(v) (c->ret.f = (float)(v))
#define RETD(v) (c->ret.d = (double)(v))

extern void ANativeActivity_finish(ANativeActivity *activity);
extern int __android_log_write(int prio, const char *tag, const char *text);

static const ApakJniConfig *cfg(void) { return apak_jniConfig(); }

/* Objects that live for the whole run (the loader, the asset manager ...). */
static ApakJObject *keep(ApakJObject **slot, const char *className) {
    if (!*slot) *slot = apak_jniRetain(apak_jniNewInstance(className));
    return *slot;
}

static void setInt(ApakJObject *o, const char *name, int32_t v) {
    ApakJValue x;
    x.j = 0;
    x.i = v;
    apak_jniFieldSet(o, name, x);
}
static void setFloat(ApakJObject *o, const char *name, float v) {
    ApakJValue x;
    x.j = 0;
    x.f = v;
    apak_jniFieldSet(o, name, x);
}
static void setStr(ApakJObject *o, const char *name, const char *s) {
    ApakJValue x;
    x.j = 0;
    x.l = apak_jniNewString(s);
    apak_jniFieldSet(o, name, x);
}
static int32_t getInt(ApakJObject *o, const char *name) {
    ApakJValue v;
    return apak_jniFieldGet(o, name, &v) == 0 ? v.i : 0;
}

/* ── device facts ──────────────────────────────────────────────────── */

int64_t apak_jniMemInfo(const char *key) {
#if !defined(_WIN32)
    FILE *f = fopen("/proc/meminfo", "r");
    char line[160];
    size_t klen = strlen(key);
    int64_t v = -1;
    if (!f) return -1;
    while (fgets(line, sizeof line, f)) {
        if (strncmp(line, key, klen) == 0 && line[klen] == ':') {
            v = strtoll(line + klen + 1, NULL, 10) * 1024;
            break;
        }
    }
    fclose(f);
    return v;
#else
    (void)key;
    return -1;
#endif
}

int64_t apak_jniProcessRss(void) {
#if !defined(_WIN32)
    FILE *f = fopen("/proc/self/statm", "r");
    long pages = 0, rss = 0;
    if (!f) return -1;
    if (fscanf(f, "%ld %ld", &pages, &rss) != 2) rss = -1;
    fclose(f);
    return rss < 0 ? -1 : (int64_t)rss * (int64_t)sysconf(_SC_PAGESIZE);
#else
    return -1;
#endif
}

void apak_jniLocale(char *out, size_t cap) {
    const char *v = getenv("LC_ALL");
    size_t n = 0;
    if (!v || !*v) v = getenv("LANG");
    if (!v || !*v || strcmp(v, "C") == 0 || strncmp(v, "C.", 2) == 0 || strcmp(v, "POSIX") == 0) v = "en_US";
    while (v[n] && v[n] != '.' && v[n] != '@' && n + 1 < cap) {
        out[n] = v[n] == '-' ? '_' : v[n];
        n++;
    }
    out[n] = '\0';
}

int apak_jniNetworkUp(void) {
#if !defined(_WIN32)
    struct ifaddrs *list, *i;
    int up = 0;
    const char *force = getenv("ANDROIDPAK_OFFLINE");
    if (force && strcmp(force, "0") != 0) return 0;
    if (getifaddrs(&list) != 0) return 0;
    for (i = list; i; i = i->ifa_next)
        if (i->ifa_addr && (i->ifa_flags & IFF_UP) && (i->ifa_flags & IFF_RUNNING) && !(i->ifa_flags & IFF_LOOPBACK) &&
            (i->ifa_addr->sa_family == 2 || i->ifa_addr->sa_family == 10))
            up = 1;
    freeifaddrs(list);
    return up;
#else
    return 0;
#endif
}

static volatile int g_finishRequested;
void apak_jniFinish(void) {
    g_finishRequested = 1;
    ANativeActivity_finish(NULL);
}
/* A Java-only activity has no native loop that stops when finish() arrives;
 * its runner reads this instead. */
int apak_jniFinished(void) { return g_finishRequested != 0; }

static int64_t monoMs(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000 + ts.tv_nsec / 1000000;
}

static int cpuCount(void) {
#if !defined(_WIN32)
    long n = sysconf(_SC_NPROCESSORS_ONLN);
    return n > 0 ? (int)n : 1;
#else
    return 4;
#endif
}

static int mkdirs(const char *path) {
    char buf[1024];
    size_t i, len = strlen(path);
    if (!len || len >= sizeof buf) return -1;
    memcpy(buf, path, len + 1);
    for (i = 1; i <= len; i++) {
        if (buf[i] == '/' || buf[i] == '\0') {
            char saved = buf[i];
            buf[i] = '\0';
#if defined(_WIN32)
            mkdir(buf);
#else
            mkdir(buf, 0755);
#endif
            buf[i] = saved;
        }
    }
    return 0;
}

/* ── java.lang.Object / Class / ClassLoader ────────────────────────── */

static ApakJObject *g_loader;

static void dotted(const char *in, char *out, size_t cap) {
    size_t n = 0;
    while (in && *in && n + 1 < cap) {
        out[n++] = *in == '/' ? '.' : *in;
        in++;
    }
    out[n] = '\0';
}

IMPL(obj_init) { (void)c; }
IMPL(obj_getClass) { RETO((ApakJObject *)apak_jniClassOf(c->self)); }
IMPL(obj_hashCode) { RETI((int32_t)((uintptr_t)c->self >> 4)); }
IMPL(obj_equals) { RETZ(c->self == ARG(0)); }
IMPL(obj_toString) {
    char name[400], buf[512];
    dotted(apak_jniClassName(apak_jniClassOf(c->self)), name, sizeof name);
    snprintf(buf, sizeof buf, "%s@%x", name, (unsigned)((uintptr_t)c->self >> 4));
    RETS(buf);
}
IMPL(obj_noop) { (void)c; }
IMPL(obj_wait) {
    (void)c;
    apak_jniLogOnce("Object.wait", "Object.wait() — nothing can notify it here; returned at once");
}

IMPL(class_getName) {
    char buf[512];
    dotted(apak_jniClassName(apak_jniAsClass(c->self)), buf, sizeof buf);
    RETS(buf);
}
IMPL(class_getSimpleName) {
    const char *n = apak_jniClassName(apak_jniAsClass(c->self));
    const char *s = strrchr(n, '/'), *d;
    s = s ? s + 1 : n;
    d = strrchr(s, '$');
    RETS(d ? d + 1 : s);
}
IMPL(class_getClassLoader) { RETO(keep(&g_loader, "java/lang/ClassLoader")); }
static void loadClassImpl(ApakJCall *c, const char *name) {
    ApakJClass *k = name ? apak_jniLoadClass(name) : NULL;
    if (!k) {
        apak_jniThrow(c->env, "java/lang/ClassNotFoundException", name ? name : "(null)");
        return;
    }
    RETO((ApakJObject *)k);
}
IMPL(class_forName) {
    const char *name = ARGS(0);
    ApakJClass *k = name ? apak_jniLoadClass(name) : NULL;
    /* Class.forName(name, false, loader) — with one of the app's own DEX
     * loaders, the class is the app's Java: resolve it the way that loader
     * does (a phantom, whose members answer defaults). */
    if (!k && c->nargs > 2 && ARG(2) && apak_jniIsInstance(ARG(2), "dalvik/system/BaseDexClassLoader"))
        k = apak_jniLoadDexClass(name);
    if (!k) {
        apak_jniThrow(c->env, "java/lang/ClassNotFoundException", name ? name : "(null)");
        return;
    }
    RETO((ApakJObject *)k);
}
IMPL(class_isInstance) { RETZ(apak_jniIsInstance(ARG(0), apak_jniClassName(apak_jniAsClass(c->self)))); }
IMPL(class_isArray) { RETZ(apak_jniClassName(apak_jniAsClass(c->self))[0] == '['); }
IMPL(class_false) { RETZ(0); }
IMPL(class_getSuperclass) {
    ApakJClass *k = apak_jniAsClass(c->self);
    RETO(k ? (ApakJObject *)apak_jniSuperclass(k) : NULL);
}
IMPL(loader_loadClass) { loadClassImpl(c, ARGS(0)); }
IMPL(loader_system) { RETO(keep(&g_loader, "java/lang/ClassLoader")); }

/* dalvik.system.InMemoryDexClassLoader / DexClassLoader: the app keeps its
 * own Java helper inside its native library as a DEX and loads it at runtime
 * (Slint and winit both do). The bytes are the app's; the interpreter runs the
 * APK's own classes*.dex at launch, not a DEX compiled into a native library
 * or loaded at run time, so the constructor stores nothing and loadClass
 * answers a phantom class — present, named, inheriting, with default members —
 * instead of letting the app abort on a null class. The log says so once per
 * class. */
IMPL(dexloader_ctor) {
    if (getenv("ANDROIDPAK_DEBUG"))
        fprintf(stderr, "[androidrt][jni] dexloader: constructed %s\n",
                apak_jniClassName(apak_jniClassOf(c->self)));
}
IMPL(dexloader_loadClass) {
    const char *name = ARGS(0);
    ApakJClass *k = apak_jniLoadDexClass(name);
    if (getenv("ANDROIDPAK_DEBUG"))
        fprintf(stderr, "[androidrt][jni] dexloader: loadClass(\"%s\") -> %s\n", name ? name : "(null)",
                k ? "class" : "null");
    if (!k) {
        apak_jniThrow(c->env, "java/lang/ClassNotFoundException", name ? name : "(null)");
        return;
    }
    RETO((ApakJObject *)k);
}
IMPL(ret_null) { (void)c; }

/* ── java.lang.String ─────────────────────────────────────────────── */

/* UTF-16 → standard UTF-8 (String.getBytes: surrogate pairs become 4 bytes). */
static size_t toUtf8(const uint16_t *s, int32_t len, char *out) {
    size_t n = 0;
    int32_t i;
    for (i = 0; i < len; i++) {
        uint32_t ch = s[i];
        if (ch >= 0xd800 && ch < 0xdc00 && i + 1 < len && s[i + 1] >= 0xdc00 && s[i + 1] < 0xe000) {
            ch = 0x10000 + ((ch - 0xd800) << 10) + (s[i + 1] - 0xdc00);
            i++;
        }
        if (ch < 0x80) {
            if (out) out[n] = (char)ch;
            n++;
        } else if (ch < 0x800) {
            if (out) {
                out[n] = (char)(0xc0 | (ch >> 6));
                out[n + 1] = (char)(0x80 | (ch & 0x3f));
            }
            n += 2;
        } else if (ch < 0x10000) {
            if (out) {
                out[n] = (char)(0xe0 | (ch >> 12));
                out[n + 1] = (char)(0x80 | ((ch >> 6) & 0x3f));
                out[n + 2] = (char)(0x80 | (ch & 0x3f));
            }
            n += 3;
        } else {
            if (out) {
                out[n] = (char)(0xf0 | (ch >> 18));
                out[n + 1] = (char)(0x80 | ((ch >> 12) & 0x3f));
                out[n + 2] = (char)(0x80 | ((ch >> 6) & 0x3f));
                out[n + 3] = (char)(0x80 | (ch & 0x3f));
            }
            n += 4;
        }
    }
    return n;
}

static int isLatin1(const char *charset) {
    return charset && (strcasecmp(charset, "ISO-8859-1") == 0 || strcasecmp(charset, "US-ASCII") == 0 ||
                       strcasecmp(charset, "latin1") == 0 || strcasecmp(charset, "ASCII") == 0);
}

static void stringFromBytes(ApakJCall *c, ApakJObject *bytes, int32_t off, int32_t len, const char *charset) {
    int32_t total;
    char type;
    const char *data = (const char *)apak_jniArrayData(bytes, &total, &type);
    if (!data) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "new String(null)");
        return;
    }
    if (len < 0) len = total - off;
    if (off < 0 || len < 0 || off > total - len) {
        apak_jniThrow(c->env, "java/lang/StringIndexOutOfBoundsException", "new String(bytes, off, len)");
        return;
    }
    if (isLatin1(charset)) {
        uint16_t *u = (uint16_t *)malloc(((size_t)len + 1) * 2);
        int32_t i;
        if (!u) return;
        for (i = 0; i < len; i++) u[i] = (uint8_t)data[off + i];
        apak_jniStringSet(c->self, u, len);
        free(u);
    } else {
        apak_jniStringSetUtf8(c->self, data + off, (size_t)len);
    }
}

IMPL(str_initEmpty) { apak_jniStringSet(c->self, NULL, 0); }
IMPL(str_initStr) {
    ApakJObject *s = ARG(0);
    apak_jniStringSet(c->self, apak_jniStringChars(s), apak_jniStringLength(s));
}
IMPL(str_initBytes) { stringFromBytes(c, ARG(0), 0, -1, NULL); }
IMPL(str_initBytesCs) { stringFromBytes(c, ARG(0), 0, -1, ARGS(1)); }
IMPL(str_initBytesRange) { stringFromBytes(c, ARG(0), c->args[1].i, c->args[2].i, NULL); }
IMPL(str_initBytesRangeCs) { stringFromBytes(c, ARG(0), c->args[1].i, c->args[2].i, ARGS(3)); }
IMPL(str_initChars) {
    int32_t len;
    char t;
    const uint16_t *d = (const uint16_t *)apak_jniArrayData(ARG(0), &len, &t);
    apak_jniStringSet(c->self, d, d ? len : 0);
}
IMPL(str_initCharsRange) {
    int32_t len, off = c->args[1].i, n = c->args[2].i;
    char t;
    const uint16_t *d = (const uint16_t *)apak_jniArrayData(ARG(0), &len, &t);
    if (!d || off < 0 || n < 0 || off > len - n) {
        apak_jniThrow(c->env, "java/lang/StringIndexOutOfBoundsException", "new String(chars, off, len)");
        return;
    }
    apak_jniStringSet(c->self, d + off, n);
}
IMPL(str_length) { RETI(apak_jniStringLength(c->self)); }
IMPL(str_isEmpty) { RETZ(apak_jniStringLength(c->self) == 0); }
IMPL(str_charAt) {
    int32_t i = c->args[0].i;
    if (i < 0 || i >= apak_jniStringLength(c->self)) {
        apak_jniThrow(c->env, "java/lang/StringIndexOutOfBoundsException", "charAt");
        return;
    }
    c->ret.c = apak_jniStringChars(c->self)[i];
}
static void getBytesImpl(ApakJCall *c, const char *charset) {
    const uint16_t *s = apak_jniStringChars(c->self);
    int32_t len = apak_jniStringLength(c->self), i;
    char *buf;
    size_t n;
    if (isLatin1(charset)) {
        buf = (char *)malloc((size_t)len + 1);
        if (!buf) return;
        for (i = 0; i < len; i++) buf[i] = s[i] < 0x100 ? (char)s[i] : '?';
        n = (size_t)len;
    } else {
        n = toUtf8(s, len, NULL);
        buf = (char *)malloc(n + 1);
        if (!buf) return;
        toUtf8(s, len, buf);
    }
    RETO(apak_jniNewByteArray(buf, n));
    free(buf);
}
IMPL(str_getBytes) { getBytesImpl(c, NULL); }
IMPL(str_getBytesCs) { getBytesImpl(c, ARGS(0)); }
IMPL(str_equals) {
    ApakJObject *o = ARG(0);
    int32_t n = apak_jniStringLength(c->self);
    RETZ(o && apak_jniStringChars(o) && apak_jniStringLength(o) == n &&
         memcmp(apak_jniStringChars(o), apak_jniStringChars(c->self), (size_t)n * 2) == 0);
}
IMPL(str_hashCode) {
    const uint16_t *s = apak_jniStringChars(c->self);
    int32_t n = apak_jniStringLength(c->self), i;
    uint32_t h = 0;
    for (i = 0; i < n; i++) h = 31 * h + s[i];
    RETI((int32_t)h);
}
IMPL(str_self) { RETO(c->self); }
static void caseImpl(ApakJCall *c, int upper) {
    int32_t n = apak_jniStringLength(c->self), i;
    uint16_t *u = (uint16_t *)malloc(((size_t)n + 1) * 2);
    if (!u) return;
    memcpy(u, apak_jniStringChars(c->self), (size_t)n * 2);
    for (i = 0; i < n; i++) {
        if (upper && u[i] >= 'a' && u[i] <= 'z') u[i] = (uint16_t)(u[i] - 32);
        if (!upper && u[i] >= 'A' && u[i] <= 'Z') u[i] = (uint16_t)(u[i] + 32);
    }
    RETO(apak_jniNewStringUtf16(u, n));
    free(u);
}
IMPL(str_lower) { caseImpl(c, 0); }
IMPL(str_upper) { caseImpl(c, 1); }
IMPL(str_trim) {
    const uint16_t *s = apak_jniStringChars(c->self);
    int32_t a = 0, b = apak_jniStringLength(c->self);
    while (a < b && s[a] <= ' ') a++;
    while (b > a && s[b - 1] <= ' ') b--;
    RETO(apak_jniNewStringUtf16(s + a, b - a));
}
static int32_t indexOfImpl(ApakJObject *hay, ApakJObject *needle) {
    const uint16_t *h = apak_jniStringChars(hay), *n = apak_jniStringChars(needle);
    int32_t hl = apak_jniStringLength(hay), nl = apak_jniStringLength(needle), i;
    if (!h || !n) return -1;
    for (i = 0; i + nl <= hl; i++)
        if (memcmp(h + i, n, (size_t)nl * 2) == 0) return i;
    return -1;
}
IMPL(str_indexOf) { RETI(indexOfImpl(c->self, ARG(0))); }
IMPL(str_contains) { RETZ(indexOfImpl(c->self, ARG(0)) >= 0); }
IMPL(str_startsWith) {
    ApakJObject *p = ARG(0);
    int32_t pl = apak_jniStringLength(p);
    RETZ(p && pl <= apak_jniStringLength(c->self) &&
         memcmp(apak_jniStringChars(c->self), apak_jniStringChars(p), (size_t)pl * 2) == 0);
}
IMPL(str_endsWith) {
    ApakJObject *p = ARG(0);
    int32_t pl = apak_jniStringLength(p), sl = apak_jniStringLength(c->self);
    RETZ(p && pl <= sl && memcmp(apak_jniStringChars(c->self) + (sl - pl), apak_jniStringChars(p), (size_t)pl * 2) == 0);
}
static void substringImpl(ApakJCall *c, int32_t a, int32_t b) {
    int32_t n = apak_jniStringLength(c->self);
    if (a < 0 || b > n || a > b) {
        apak_jniThrow(c->env, "java/lang/StringIndexOutOfBoundsException", "substring");
        return;
    }
    RETO(apak_jniNewStringUtf16(apak_jniStringChars(c->self) + a, b - a));
}
IMPL(str_substring1) { substringImpl(c, c->args[0].i, apak_jniStringLength(c->self)); }
IMPL(str_substring2) { substringImpl(c, c->args[0].i, c->args[1].i); }
IMPL(str_valueOfI) {
    char b[32];
    snprintf(b, sizeof b, "%d", c->args[0].i);
    RETS(b);
}
IMPL(str_valueOfJ) {
    char b[32];
    snprintf(b, sizeof b, "%lld", (long long)c->args[0].j);
    RETS(b);
}
IMPL(str_valueOfF) {
    char b[48];
    snprintf(b, sizeof b, "%g", (double)c->args[0].f);
    RETS(b);
}
IMPL(str_valueOfD) {
    char b[48];
    snprintf(b, sizeof b, "%g", c->args[0].d);
    RETS(b);
}
IMPL(str_valueOfZ) { RETS(c->args[0].z ? "true" : "false"); }
IMPL(str_valueOfObj) {
    ApakJObject *o = ARG(0);
    ApakJValue r;
    if (!o) {
        RETS("null");
        return;
    }
    if (apak_jniStringUtf(o)) {
        RETO(o);
        return;
    }
    apak_jniCallMethod(c->env, o, "toString", "()Ljava/lang/String;", NULL, &r);
    RETO((ApakJObject *)r.l);
}

/* ── java.lang.Throwable ──────────────────────────────────────────── */

IMPL(thr_init) { (void)c; }
IMPL(thr_initMsg) {
    const char *m = ARGS(0);
    apak_jniSetPayload(c->self, m ? strdup(m) : NULL, free);
}
IMPL(thr_initMsgCause) {
    const char *m = ARGS(0);
    apak_jniSetPayload(c->self, m ? strdup(m) : NULL, free);
}
IMPL(thr_getMessage) {
    const char *m = (const char *)apak_jniPayload(c->self);
    if (m) RETS(m);
}
IMPL(thr_toString) {
    char name[300], buf[1024];
    const char *m = (const char *)apak_jniPayload(c->self);
    dotted(apak_jniClassName(apak_jniClassOf(c->self)), name, sizeof name);
    snprintf(buf, sizeof buf, "%s%s%s", name, m ? ": " : "", m ? m : "");
    RETS(buf);
}
IMPL(thr_print) {
    const char *m = (const char *)apak_jniPayload(c->self);
    fprintf(stderr, "[androidrt][jni] Throwable.printStackTrace: %s%s%s\n",
            apak_jniClassName(apak_jniClassOf(c->self)), m ? ": " : "", m ? m : "");
}
IMPL(thr_stack) { RETO(apak_jniNewArray('L', 0, "java/lang/StackTraceElement")); }
/* Suppressed exceptions: the runtime never records them, so the list stays
 * empty and addSuppressed is accepted (the JNI error path calls it). */
IMPL(thr_getSuppressed) { RETO(apak_jniNewArray('L', 0, "java/lang/Throwable")); }
IMPL(obj_noop_v) { (void)c; }

/* ── boxed values ─────────────────────────────────────────────────── */

static ApakJObject *box(const char *cls, ApakJValue v) {
    ApakJObject *o = apak_jniNewInstance(cls);
    if (o) apak_jniFieldSet(o, "value", v);
    return o;
}
static ApakJValue unbox(ApakJObject *o) {
    ApakJValue v;
    v.j = 0;
    if (o) apak_jniFieldGet(o, "value", &v);
    return v;
}

IMPL(int_valueOf) { RETO(box("java/lang/Integer", c->args[0])); }
IMPL(int_init) { apak_jniFieldSet(c->self, "value", c->args[0]); }
IMPL(int_intValue) { RETI(unbox(c->self).i); }
IMPL(int_longValue) { RETJ(unbox(c->self).i); }
IMPL(int_floatValue) { RETF(unbox(c->self).i); }
IMPL(int_doubleValue) { RETD(unbox(c->self).i); }
static int parseLongStrict(const char *s, int radix, long long *out) {
    char *end;
    if (!s || !*s) return -1;
    errno = 0;
    *out = strtoll(s, &end, radix);
    return (*end || errno) ? -1 : 0;
}
static void parseIntImpl(ApakJCall *c, int radix, int wide) {
    long long v;
    const char *s = ARGS(0);
    if (parseLongStrict(s, radix, &v) != 0 || (!wide && (v < INT32_MIN || v > INT32_MAX))) {
        char msg[160];
        snprintf(msg, sizeof msg, "For input string: \"%.120s\"", s ? s : "null");
        apak_jniThrow(c->env, "java/lang/NumberFormatException", msg);
        return;
    }
    if (wide) RETJ(v);
    else RETI(v);
}
IMPL(int_parse) { parseIntImpl(c, 10, 0); }
IMPL(int_parseRadix) { parseIntImpl(c, c->args[1].i, 0); }
IMPL(int_toString) {
    char b[32];
    snprintf(b, sizeof b, "%d", unbox(c->self).i);
    RETS(b);
}
IMPL(long_valueOf) { RETO(box("java/lang/Long", c->args[0])); }
IMPL(long_longValue) { RETJ(unbox(c->self).j); }
IMPL(long_intValue) { RETI((int32_t)unbox(c->self).j); }
IMPL(long_parse) { parseIntImpl(c, 10, 1); }
IMPL(bool_valueOf) { RETO(box("java/lang/Boolean", c->args[0])); }
IMPL(bool_value) { RETZ(unbox(c->self).z); }
IMPL(bool_parse) {
    const char *s = ARGS(0);
    RETZ(s && strcasecmp(s, "true") == 0);
}
IMPL(float_valueOf) { RETO(box("java/lang/Float", c->args[0])); }
IMPL(float_value) { RETF(unbox(c->self).f); }
IMPL(float_parse) {
    const char *s = ARGS(0);
    char *end;
    double v = s ? strtod(s, &end) : 0;
    if (!s || !*s || *end) {
        apak_jniThrow(c->env, "java/lang/NumberFormatException", s ? s : "null");
        return;
    }
    RETF(v);
}
IMPL(double_valueOf) { RETO(box("java/lang/Double", c->args[0])); }
IMPL(double_value) { RETD(unbox(c->self).d); }
IMPL(double_parse) {
    const char *s = ARGS(0);
    char *end;
    double v = s ? strtod(s, &end) : 0;
    if (!s || !*s || *end) {
        apak_jniThrow(c->env, "java/lang/NumberFormatException", s ? s : "null");
        return;
    }
    RETD(v);
}

/* ── Thread / System / Runtime ─────────────────────────────────────── */

IMPL(thread_current) { RETO(apak_jniNewInstance("java/lang/Thread")); }
IMPL(thread_getName) { RETS(c->env == apak_jniMainEnv() ? "main" : "Thread-native"); }
IMPL(thread_getId) { RETJ(c->env == apak_jniMainEnv() ? 1 : 2); }
IMPL(thread_setName) {
#if defined(__linux__)
    const char *n = ARGS(0);
    char buf[16];
    if (n) {
        snprintf(buf, sizeof buf, "%s", n);
        pthread_setname_np(pthread_self(), buf);
    }
#else
    (void)c;
#endif
}
IMPL(thread_sleep) {
    struct timespec ts;
    int64_t ms = c->args[0].j;
    if (ms <= 0) return;
    ts.tv_sec = (time_t)(ms / 1000);
    ts.tv_nsec = (long)(ms % 1000) * 1000000L;
    nanosleep(&ts, NULL);
}
IMPL(thread_yield) {
    (void)c;
#if !defined(_WIN32)
    sched_yield();
#endif
}

IMPL(sys_millis) {
    struct timespec ts;
    clock_gettime(CLOCK_REALTIME, &ts);
    RETJ((int64_t)ts.tv_sec * 1000 + ts.tv_nsec / 1000000);
}
IMPL(sys_nanos) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    RETJ((int64_t)ts.tv_sec * 1000000000LL + ts.tv_nsec);
}
static const char *sysProp(const char *k, char *buf, size_t cap) {
    char loc[32];
    if (!k) return NULL;
    if (strcmp(k, "os.arch") == 0) {
#if defined(__aarch64__)
        return "aarch64";
#elif defined(__x86_64__)
        return "x86_64";
#else
        return "unknown";
#endif
    }
    if (strcmp(k, "os.name") == 0) return "Linux";
    if (strcmp(k, "java.vm.name") == 0) return "Dalvik";
    if (strcmp(k, "java.vm.version") == 0) return "2.1.0";
    if (strcmp(k, "java.vendor") == 0) return "The Android Project";
    if (strcmp(k, "java.version") == 0) return "0";
    if (strcmp(k, "line.separator") == 0) return "\n";
    if (strcmp(k, "file.separator") == 0) return "/";
    if (strcmp(k, "path.separator") == 0) return ":";
    if (strcmp(k, "user.home") == 0) return cfg()->filesDir;
    if (strcmp(k, "java.io.tmpdir") == 0) return cfg()->cacheDir;
    if (strcmp(k, "user.dir") == 0) return "/";
    if (strcmp(k, "file.encoding") == 0) return "UTF-8";
    if (strcmp(k, "http.agent") == 0) {
        snprintf(buf, cap, "Dalvik/2.1.0 (Linux; U; Android 9; %s Build/JUKAHUB)", cfg()->model);
        return buf;
    }
    if (strcmp(k, "user.language") == 0 || strcmp(k, "user.region") == 0) {
        char *u;
        apak_jniLocale(loc, sizeof loc);
        u = strchr(loc, '_');
        if (k[5] == 'l') {
            if (u) *u = '\0';
            snprintf(buf, cap, "%s", loc);
        } else {
            snprintf(buf, cap, "%s", u ? u + 1 : "");
        }
        return buf;
    }
    return NULL;
}
IMPL(sys_getProperty) {
    char buf[256];
    const char *v = sysProp(ARGS(0), buf, sizeof buf);
    if (v) RETS(v);
}
IMPL(sys_getPropertyDefault) {
    char buf[256];
    const char *v = sysProp(ARGS(0), buf, sizeof buf);
    if (v) RETS(v);
    else RETO(ARG(1));
}
IMPL(sys_loadLibrary) {
    const char *n = ARGS(0);
    const ApakJniConfig *k = cfg();
    char key[160];
    snprintf(key, sizeof key, "loadLibrary %s", n ? n : "");
    if (n && *n && k->loadLibrary && k->loadLibrary(n) == 0) {
        apak_jniLogOnce(key, "System.loadLibrary(\"%s\") — loaded by the runtime loader", n);
        return;
    }
    apak_jniThrow(c->env, "java/lang/UnsatisfiedLinkError", n ? n : "(null)");
}
IMPL(sys_exit) {
    fprintf(stderr, "[androidrt][jni] System.exit(%d) requested by the game\n", c->args[0].i);
    apak_jniFinish();
}
IMPL(sys_identityHash) { RETI((int32_t)((uintptr_t)ARG(0) >> 4)); }
IMPL(sys_arraycopy) {
    ApakJObject *src = ARG(0), *dst = ARG(2);
    int32_t sp = c->args[1].i, dp = c->args[3].i, n = c->args[4].i, sl, dl, i;
    char st, dt;
    char *s = (char *)apak_jniArrayData(src, &sl, &st), *d = (char *)apak_jniArrayData(dst, &dl, &dt);
    if (!s || !d) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "arraycopy");
        return;
    }
    if (st != dt || n < 0 || sp < 0 || dp < 0 || sp > sl - n || dp > dl - n) {
        apak_jniThrow(c->env, "java/lang/ArrayIndexOutOfBoundsException", "arraycopy");
        return;
    }
    if (st == 'L') {
        ApakJObject **so = (ApakJObject **)s;
        if (src == dst && sp < dp)
            for (i = n - 1; i >= 0; i--) apak_jniArraySet(dst, dp + i, so[sp + i]);
        else
            for (i = 0; i < n; i++) apak_jniArraySet(dst, dp + i, so[sp + i]);
    } else {
        size_t es = st == 'Z' || st == 'B' ? 1 : st == 'C' || st == 'S' ? 2 : st == 'I' || st == 'F' ? 4 : 8;
        memmove(d + (size_t)dp * es, s + (size_t)sp * es, (size_t)n * es);
    }
}

static ApakJObject *g_runtime;
IMPL(rt_get) { RETO(keep(&g_runtime, "java/lang/Runtime")); }
IMPL(rt_cpus) { RETI(cpuCount()); }
#define HEAP_LIMIT (256LL << 20) /* dalvik.vm.heapsize in sysprops.c */
IMPL(rt_max) { RETJ(HEAP_LIMIT); }
IMPL(rt_total) {
    int64_t rss = apak_jniProcessRss();
    RETJ(rss > 0 && rss < HEAP_LIMIT ? rss : HEAP_LIMIT);
}
IMPL(rt_free) {
    int64_t rss = apak_jniProcessRss();
    RETJ(rss > 0 && rss < HEAP_LIMIT ? HEAP_LIMIT - rss : 0);
}

/* ── java.util.Locale ─────────────────────────────────────────────── */

static ApakJObject *newLocale(const char *tag) {
    ApakJObject *o = apak_jniNewInstance("java/util/Locale");
    if (o) apak_jniSetPayload(o, strdup(tag ? tag : "en_US"), free);
    return o;
}
IMPL(loc_default) {
    char loc[32];
    apak_jniLocale(loc, sizeof loc);
    RETO(newLocale(loc));
}
IMPL(loc_init1) { apak_jniSetPayload(c->self, strdup(ARGS(0) ? ARGS(0) : ""), free); }
IMPL(loc_init2) {
    char buf[64];
    snprintf(buf, sizeof buf, "%s_%s", ARGS(0) ? ARGS(0) : "", ARGS(1) ? ARGS(1) : "");
    apak_jniSetPayload(c->self, strdup(buf), free);
}
static void localePart(ApakJCall *c, int country, char sep) {
    const char *tag = (const char *)apak_jniPayload(c->self);
    char buf[64];
    const char *u;
    if (!tag) tag = "en_US";
    u = strchr(tag, '_');
    if (country == 2) {
        snprintf(buf, sizeof buf, "%s", tag);
        if (sep != '_' && strchr(buf, '_')) *strchr(buf, '_') = sep;
    } else if (country) {
        snprintf(buf, sizeof buf, "%s", u ? u + 1 : "");
    } else {
        snprintf(buf, sizeof buf, "%.*s", u ? (int)(u - tag) : (int)strlen(tag), tag);
    }
    RETS(buf);
}
IMPL(loc_language) { localePart(c, 0, '_'); }
IMPL(loc_country) { localePart(c, 1, '_'); }
IMPL(loc_toString) { localePart(c, 2, '_'); }
IMPL(loc_tag) { localePart(c, 2, '-'); }

/* ── java.io.File ─────────────────────────────────────────────────── */

static ApakJObject *newFile(const char *path) {
    ApakJObject *o = apak_jniNewInstance("java/io/File");
    if (o) apak_jniSetPayload(o, strdup(path ? path : ""), free);
    return o;
}
static const char *filePath(ApakJObject *o) {
    const char *p = (const char *)apak_jniPayload(o);
    return p ? p : "";
}
IMPL(file_init) { apak_jniSetPayload(c->self, strdup(ARGS(0) ? ARGS(0) : ""), free); }
IMPL(file_initParent) {
    char buf[2048];
    snprintf(buf, sizeof buf, "%s/%s", ARG(0) ? filePath(ARG(0)) : "", ARGS(1) ? ARGS(1) : "");
    apak_jniSetPayload(c->self, strdup(buf), free);
}
IMPL(file_initParentStr) {
    char buf[2048];
    snprintf(buf, sizeof buf, "%s/%s", ARGS(0) ? ARGS(0) : "", ARGS(1) ? ARGS(1) : "");
    apak_jniSetPayload(c->self, strdup(buf), free);
}
IMPL(file_path) { RETS(filePath(c->self)); }
IMPL(file_name) {
    const char *p = filePath(c->self), *s = strrchr(p, '/');
    RETS(s ? s + 1 : p);
}
IMPL(file_parent) {
    const char *p = filePath(c->self), *s = strrchr(p, '/');
    char buf[2048];
    if (!s) return;
    snprintf(buf, sizeof buf, "%.*s", (int)(s - p), p);
    RETS(buf[0] ? buf : "/");
}
IMPL(file_parentFile) {
    const char *p = filePath(c->self), *s = strrchr(p, '/');
    char buf[2048];
    if (!s) return;
    snprintf(buf, sizeof buf, "%.*s", (int)(s - p), p);
    RETO(newFile(buf[0] ? buf : "/"));
}
IMPL(file_exists) {
    struct stat st;
    RETZ(stat(filePath(c->self), &st) == 0);
}
IMPL(file_isDir) {
    struct stat st;
    RETZ(stat(filePath(c->self), &st) == 0 && S_ISDIR(st.st_mode));
}
IMPL(file_isFile) {
    struct stat st;
    RETZ(stat(filePath(c->self), &st) == 0 && S_ISREG(st.st_mode));
}
IMPL(file_length) {
    struct stat st;
    RETJ(stat(filePath(c->self), &st) == 0 ? (int64_t)st.st_size : 0);
}
IMPL(file_mkdirs) {
    struct stat st;
    mkdirs(filePath(c->self));
    RETZ(stat(filePath(c->self), &st) == 0 && S_ISDIR(st.st_mode));
}
IMPL(file_delete) { RETZ(remove(filePath(c->self)) == 0); }
IMPL(file_list) {
#if !defined(_WIN32)
    DIR *d = opendir(filePath(c->self));
    struct dirent *e;
    const char *names[512];
    size_t n = 0;
    if (!d) return;
    while ((e = readdir(d)) != NULL && n < 512) {
        if (strcmp(e->d_name, ".") == 0 || strcmp(e->d_name, "..") == 0) continue;
        names[n++] = strdup(e->d_name);
    }
    closedir(d);
    RETO(apak_jniNewStringArray(names, n));
    while (n) free((void *)names[--n]);
#else
    (void)c;
#endif
}
static void spaceImpl(ApakJCall *c, int which) {
#if !defined(_WIN32)
    struct statvfs v;
    if (statvfs(filePath(c->self), &v) != 0) return;
    if (which == 0) RETJ((int64_t)v.f_blocks * (int64_t)v.f_frsize);
    else if (which == 1) RETJ((int64_t)v.f_bfree * (int64_t)v.f_frsize);
    else RETJ((int64_t)v.f_bavail * (int64_t)v.f_frsize);
#else
    (void)c;
    (void)which;
#endif
}
IMPL(file_total) { spaceImpl(c, 0); }
IMPL(file_free) { spaceImpl(c, 1); }
IMPL(file_usable) { spaceImpl(c, 2); }
IMPL(buf_capacity) {
    (void)c; /* GetDirectBufferCapacity is the JNI path; Java-side capacity is rare */
}

/* ── android.content ──────────────────────────────────────────────── */

static ApakJObject *g_assets, *g_resources, *g_application, *g_window, *g_view, *g_wm, *g_display, *g_intent,
    *g_activityManager, *g_audioManager, *g_connectivity, *g_networkInfo, *g_power, *g_wakeLock, *g_vibrator,
    *g_battery, *g_displayManager, *g_packageManager;

static ApakJObject *assetsObject(void) {
    ApakJObject *o = keep(&g_assets, "android/content/res/AssetManager");
    if (o && !apak_jniPayload(o)) apak_jniSetPayload(o, cfg()->assetManager, NULL);
    return o;
}

static ApakJObject *dirFile(const char *path, const char *sub) {
    char buf[2048];
    if (sub && *sub) snprintf(buf, sizeof buf, "%s/%s", path, sub);
    else snprintf(buf, sizeof buf, "%s", path);
    mkdirs(buf);
    return newFile(buf);
}

IMPL(ctx_filesDir) { RETO(dirFile(cfg()->filesDir, NULL)); }
IMPL(ctx_cacheDir) { RETO(dirFile(cfg()->cacheDir, NULL)); }
IMPL(ctx_dataDir) { RETO(dirFile(cfg()->dataRoot, NULL)); }
IMPL(ctx_obbDir) { RETO(dirFile(cfg()->obbDir, NULL)); }
IMPL(ctx_externalFilesDir) { RETO(dirFile(cfg()->externalDir, ARGS(0))); }
IMPL(ctx_externalFilesDirs) {
    ApakJObject *a = apak_jniNewArray('L', 1, "java/io/File");
    apak_jniArraySet(a, 0, dirFile(cfg()->externalDir, ARGS(0)));
    RETO(a);
}
IMPL(ctx_obbDirs) {
    ApakJObject *a = apak_jniNewArray('L', 1, "java/io/File");
    apak_jniArraySet(a, 0, dirFile(cfg()->obbDir, NULL));
    RETO(a);
}
IMPL(ctx_externalCacheDir) { RETO(dirFile(cfg()->externalDir, "cache")); }
IMPL(ctx_getDir) {
    char sub[256];
    snprintf(sub, sizeof sub, "app_%s", ARGS(0) ? ARGS(0) : "dir");
    RETO(dirFile(cfg()->dataRoot, sub));
}
IMPL(ctx_databasePath) {
    char buf[2048];
    snprintf(buf, sizeof buf, "%s/databases", cfg()->dataRoot);
    mkdirs(buf);
    snprintf(buf, sizeof buf, "%s/databases/%s", cfg()->dataRoot, ARGS(0) ? ARGS(0) : "db");
    RETO(newFile(buf));
}
IMPL(ctx_packageName) { RETS(cfg()->packageName); }
IMPL(ctx_packageCodePath) { RETS(cfg()->apkPath); }
IMPL(ctx_appContext) { RETO(apak_jniActivity()); }
IMPL(ctx_application) { RETO(keep(&g_application, "android/app/Application")); }
IMPL(ctx_assets) { RETO(assetsObject()); }
IMPL(ctx_resources) { RETO(keep(&g_resources, "android/content/res/Resources")); }
IMPL(ctx_classLoader) { RETO(keep(&g_loader, "java/lang/ClassLoader")); }
IMPL(ctx_packageManager) { RETO(keep(&g_packageManager, "android/content/pm/PackageManager")); }
IMPL(pm_getPackageInfo) {
    ApakJObject *o = apak_jniNewInstance("android/content/pm/PackageInfo");
    const char *pkg = ARGS(0);
    if (!o) return;
    setStr(o, "packageName", pkg && *pkg ? pkg : cfg()->packageName);
    setStr(o, "versionName", cfg()->versionName ? cfg()->versionName : "");
    setInt(o, "versionCode", 1);
    RETO(o);
}
static ApakJObject *appInfoObject(void) {
    ApakJObject *o = apak_jniNewInstance("android/content/pm/ApplicationInfo");
    if (!o) return NULL;
    setStr(o, "sourceDir", cfg()->apkPath);
    setStr(o, "publicSourceDir", cfg()->apkPath);
    setStr(o, "nativeLibraryDir", cfg()->libDir);
    setStr(o, "dataDir", cfg()->dataRoot);
    setStr(o, "packageName", cfg()->packageName);
    setInt(o, "targetSdkVersion", cfg()->sdkVersion);
    setInt(o, "minSdkVersion", 17);
    return o;
}
IMPL(pm_getApplicationInfo) { RETO(appInfoObject()); }
IMPL(pm_false) { RETZ(0); }
IMPL(pm_nullString) { RETO(NULL); }
IMPL(ctx_appInfo) { RETO(appInfoObject()); }
IMPL(ctx_systemService) {
    const char *n = ARGS(0);
    char key[128];
    if (!n) return;
    if (strcmp(n, "window") == 0) {
        RETO(keep(&g_wm, "android/view/WindowManager"));
    } else if (strcmp(n, "activity") == 0) {
        RETO(keep(&g_activityManager, "android/app/ActivityManager"));
    } else if (strcmp(n, "audio") == 0) {
        RETO(keep(&g_audioManager, "android/media/AudioManager"));
    } else if (strcmp(n, "connectivity") == 0) {
        RETO(keep(&g_connectivity, "android/net/ConnectivityManager"));
    } else if (strcmp(n, "power") == 0) {
        RETO(keep(&g_power, "android/os/PowerManager"));
    } else if (strcmp(n, "vibrator") == 0) {
        RETO(keep(&g_vibrator, "android/os/Vibrator"));
    } else if (strcmp(n, "batteryservice") == 0) {
        RETO(keep(&g_battery, "android/os/BatteryManager"));
    } else if (strcmp(n, "display") == 0) {
        RETO(keep(&g_displayManager, "android/hardware/display/DisplayManager"));
    } else {
        snprintf(key, sizeof key, "service %s", n);
        apak_jniLogOnce(key, "getSystemService(\"%s\") -> null: the handheld has no such Android service", n);
    }
}
IMPL(ctx_checkPermission) {
    const char *p = ARGS(0);
    /* storage and network are what the runtime really gives every game */
    int granted = p && (strstr(p, "STORAGE") || strstr(p, "INTERNET") || strstr(p, "NETWORK_STATE") ||
                        strstr(p, "WIFI_STATE") || strstr(p, "WAKE_LOCK") || strstr(p, "VIBRATE"));
    RETI(granted ? 0 : -1);
}
IMPL(ctx_startActivity) {
    (void)c;
    apak_jniLogOnce("startActivity", "startActivity — there are no other Android apps on the handheld; ignored");
}

/* ── the services an app asks for at startup ──────────────────────────
 *
 * getSystemService answered "window", "activity" and "audio" only, so an app
 * that asked for connectivity, power or the battery was handed null and
 * stopped on the first call it made on it (a null NetworkInfo, a null
 * WakeLock). Each service here answers with the truth the handheld can tell:
 * one network interface (up or not), a screen that stays on for the whole
 * run, no vibration motor, the firmware's own battery files when they exist.
 * Everything the device really has no answer for still answers null.
 */

IMPL(net_zeroI) { RETI(0); }
IMPL(net_empty) { RETS(""); }

/* ConnectivityManager / NetworkInfo */
IMPL(net_activeInfo) { RETO(keep(&g_networkInfo, "android/net/NetworkInfo")); }
IMPL(net_connected) { RETZ(apak_jniNetworkUp()); }
IMPL(net_type) { RETI(apak_jniNetworkUp() ? 1 : -1); } /* TYPE_WIFI : TYPE_NONE */
IMPL(net_typeName) { RETS(apak_jniNetworkUp() ? "WIFI" : "none"); }

/* PowerManager / WakeLock: the run keeps the screen on, so a wake lock has
 * nothing to hold — but it must be an object the app can acquire. */
IMPL(power_wakeLock) { RETO(keep(&g_wakeLock, "android/os/PowerManager$WakeLock")); }
IMPL(power_goToSleep) {
    (void)c;
    apak_jniLogOnce("PowerManager.goToSleep",
                    "PowerManager.goToSleep() — the runtime keeps the screen on while a game runs; ignored");
}
IMPL(power_reboot) {
    (void)c;
    apak_jniLogOnce("PowerManager.reboot", "PowerManager.reboot() — a runtime cannot restart the handheld; ignored");
}
IMPL(wakelock_acquire) {
    (void)c;
    apak_jniLogOnce("PowerManager.WakeLock",
                    "PowerManager.WakeLock — the screen stays on for the whole run, so there is nothing to hold");
}

/* Vibrator: the handheld has no vibration motor. */
IMPL(vib_has) {
    (void)c;
    apak_jniLogOnce("Vibrator", "Vibrator.hasVibrator() -> false: the handheld has no vibration motor");
    RETZ(0);
}
IMPL(vib_vibrate) {
    (void)c;
    apak_jniLogOnce("Vibrator.vibrate", "Vibrator.vibrate() — the handheld has no vibration motor; ignored");
}

/* BatteryManager: the firmware's own files under /sys/class/power_supply,
 * which is what the handheld's kernel exports. A property the firmware does
 * not have answers Integer.MIN_VALUE, exactly as Android does. */
static const char *batteryPath(const char *leaf, char *buf, size_t cap) {
#if !defined(_WIN32)
    /* The A133P's fuel gauge registers as axp20x-battery; generic kernels
     * use battery/BAT0/BAT1. */
    static const char *const names[] = { "battery", "axp20x-battery", "axp22x-battery", "BAT0", "BAT1" };
    size_t i;
    for (i = 0; i < sizeof names / sizeof names[0]; i++) {
        FILE *probe;
        snprintf(buf, cap, "/sys/class/power_supply/%s/%s", names[i], leaf);
        probe = fopen(buf, "r");
        if (!probe) continue;
        fclose(probe);
        return buf;
    }
#else
    (void)leaf;
    (void)buf;
    (void)cap;
#endif
    return NULL;
}
static int32_t batteryInt(const char *leaf) {
    char path[256];
    FILE *f;
    int v = 0;
    const char *p = batteryPath(leaf, path, sizeof path);
    if (!p || !(f = fopen(p, "r"))) return INT32_MIN;
    if (fscanf(f, "%d", &v) != 1) v = INT32_MIN;
    fclose(f);
    return v;
}
static void batteryText(const char *leaf, char *out, size_t cap) {
    char path[256];
    FILE *f;
    const char *p;
    size_t n;
    out[0] = '\0';
    p = batteryPath(leaf, path, sizeof path);
    if (!p || !(f = fopen(p, "r"))) return;
    if (fgets(out, (int)cap, f)) {
        n = strlen(out);
        while (n && (out[n - 1] == '\n' || out[n - 1] == '\r')) out[--n] = '\0';
    }
    fclose(f);
}
IMPL(battery_intProperty) {
    const char *leaf = NULL;
    switch (c->args[0].i) {
    case 1: leaf = "charge_counter"; break; /* BATTERY_PROPERTY_CHARGE_COUNTER */
    case 2: leaf = "current_now"; break;    /* BATTERY_PROPERTY_CURRENT_NOW */
    case 3: leaf = "current_avg"; break;    /* BATTERY_PROPERTY_CURRENT_AVERAGE */
    case 4: leaf = "capacity"; break;       /* BATTERY_PROPERTY_CAPACITY */
    case 5: leaf = "energy_now"; break;     /* BATTERY_PROPERTY_ENERGY_COUNTER */
    }
    RETI(leaf ? batteryInt(leaf) : INT32_MIN);
}
IMPL(battery_isCharging) {
    char status[32];
    batteryText("status", status, sizeof status);
    /* "Full" means plugged in and finished: power is coming in either way. */
    RETZ(strcmp(status, "Charging") == 0 || strcmp(status, "Full") == 0);
}

/* DisplayManager: the one panel the runtime presents on. */
IMPL(displaymgr_display) { RETO(keep(&g_display, "android/view/Display")); }
IMPL(displaymgr_displays) {
    ApakJObject *a = apak_jniNewArray('L', 1, "android/view/Display");
    apak_jniArraySet(a, 0, keep(&g_display, "android/view/Display"));
    RETO(a);
}

/* android.os.Environment: external storage is the folder the runtime was given
 * (ANDROIDPAK_DATA/external), the one place an app may write to besides its
 * own files. The public folders are made on first ask, like Context's are. */
IMPL(env_externalDir) { RETO(dirFile(cfg()->externalDir, NULL)); }
IMPL(env_mounted) { RETS("mounted"); }
IMPL(env_publicDir) { RETO(dirFile(cfg()->externalDir, ARGS(0) ? ARGS(0) : "")); }
IMPL(env_dataDir) { RETO(dirFile(cfg()->dataRoot, NULL)); }
IMPL(env_cacheDir) { RETO(dirFile(cfg()->cacheDir, NULL)); }
IMPL(env_rootDir) { RETO(dirFile("/", NULL)); }

/* ── the sound classes an app loads samples and music with ────────────
 *
 * NDK games usually reach sound through OpenSL ES, but the Java route is
 * common too: SoundPool for short effects, MediaPlayer for music.
 *
 * SoundPool is real: wavmix.c decodes the WAV (8- or 16-bit, mono or stereo)
 * effects a game ships — from the card, the game's data folder, or the APK's
 * own assets — into 48 kHz stereo and mixes every playing voice into ALSA,
 * the same device the OpenSL ES engine writes to. A pool owns what it loaded,
 * so release() takes it away again.
 *
 * MediaPlayer is real too, and it is where a shipped title's music is: SFML's
 * sf::Music on Android hands its .ogg to MediaPlayer, and so do most NDK
 * games that did not embed a decoder. setDataSource() takes the path the app
 * passes (card, data folder, or the APK's assets), prepare() decodes it —
 * Ogg Vorbis through oggvorbis.c, WAV through the same decoder SoundPool
 * uses — into one mixer sample, and start() plays that sample as a looping
 * voice into the same ALSA device as the effects. That is why getDuration(),
 * getCurrentPosition() and seekTo() can answer exactly: the whole track is
 * decoded, so position is a frame offset, not an estimate. MP3 is still not
 * decoded, and says so once.
 */
IMPL(ret_zeroI) { RETI(0); }

/* A pool owns the sample ids it loaded, so release() can unload exactly
 * those and nothing another pool is using. */
typedef struct {
    int samples[APAK_WAVMIX_MAX_SAMPLES];
    int count;
} soundPool;

static soundPool *poolState(ApakJObject *self) {
    soundPool *st = apak_jniPayload(self);
    if (!st) {
        st = calloc(1, sizeof *st);
        if (st) apak_jniSetPayload(self, st, free);
    }
    return st;
}

static unsigned char *readWhole(const char *path, size_t *len) {
    FILE *f = fopen(path, "rb");
    long n;
    unsigned char *buf;
    if (!f) return NULL;
    if (fseek(f, 0, SEEK_END) != 0 || (n = ftell(f)) <= 0 || n > (long)(32u << 20)) {
        fclose(f);
        return NULL;
    }
    rewind(f);
    buf = malloc((size_t)n);
    if (!buf) {
        fclose(f);
        return NULL;
    }
    if (fread(buf, 1, (size_t)n, f) != (size_t)n) {
        free(buf);
        fclose(f);
        return NULL;
    }
    fclose(f);
    *len = (size_t)n;
    return buf;
}

/* An app that builds its own paths passes the absolute form — SFML's
 * sf::Music opens "<dataDir>/assets/music/x.ogg", and a title that staged its
 * own copy passes the data folder's path. Neither is an APK entry name, so
 * this recovers the asset the path points into: everything from "assets/"
 * onwards, or the part under the game's data folder. */
static int apkEntryFromPath(const char *path, char *out, size_t cap) {
    const char *assets = strstr(path, "assets/");
    const char *root = cfg()->dataRoot;
    size_t rootLen;
    if (assets) {
        if (snprintf(out, cap, "%s", assets) >= (int)cap) return 0;
        return 1;
    }
    if (!root || !*root) return 0;
    rootLen = strlen(root);
    if (strncmp(path, root, rootLen) != 0) return 0;
    if (path[rootLen] == '/') rootLen++;
    if (!path[rootLen]) return 0;
    if (snprintf(out, cap, "assets/%s", path + rootLen) >= (int)cap) return 0;
    return 1;
}

/* soundBytes finds the effect or track an app names: as given, under the
 * game's data folder, or inside the APK (assets/ is where NDK titles keep
 * their WAVs and their Ogg Vorbis music; AssetManager-style names without the
 * prefix work too, and so does the absolute path form an app builds). */
static unsigned char *soundBytes(const char *path, size_t *len, char *why, size_t cap) {
    unsigned char *bytes;
    char alt[2048], entry[2048];
    ApakZip *apk;
    const ApakZipEntry *e = NULL;
    size_t n = 0;
    why[0] = '\0';
    if ((bytes = readWhole(path, len)) != NULL) return bytes;
    if (path[0] != '/') {
        snprintf(alt, sizeof alt, "%s/%s", cfg()->dataRoot, path);
        if ((bytes = readWhole(alt, len)) != NULL) return bytes;
    }
    apk = android_apkArchive();
    if (apk) {
        snprintf(alt, sizeof alt, "assets/%s", path);
        e = apak_zipFind(apk, path);
        if (!e && path[0] != '/') e = apak_zipFind(apk, alt);
        if (!e && apkEntryFromPath(path, entry, sizeof entry)) e = apak_zipFind(apk, entry);
        if (e) {
            char err[256] = "";
            bytes = apak_zipReadAll(apk, e, 32u << 20, &n, err, sizeof err);
            if (bytes) {
                *len = n;
                return bytes;
            }
            snprintf(why, cap, "in the APK but unreadable: %s", err);
            return NULL;
        }
    }
    snprintf(why, cap, "not found on the card, in the game's data folder or in the APK");
    return NULL;
}

IMPL(snd_init) { poolState(c->self); }

IMPL(snd_load) {
    soundPool *st = poolState(c->self);
    const char *path = ARGS(0);
    unsigned char *bytes;
    size_t len = 0;
    char why[256], key[160];
    int id;
    if (!path || !*path) {
        apak_jniLogOnce("SoundPool.load.path",
                        "SoundPool.load() without a path: resource ids need Android's resource system, which the "
                        "runtime has not; returning 0");
        RETI(0);
        return;
    }
    bytes = soundBytes(path, &len, why, sizeof why);
    if (!bytes) {
        snprintf(key, sizeof key, "SoundPool.load %s", path);
        apak_jniLogOnce(key, "SoundPool.load(\"%.120s\") -> 0: %s", path, why[0] ? why : "unreadable");
        RETI(0);
        return;
    }
    id = apak_wavmixLoadMemory(bytes, len);
    free(bytes);
    if (id <= 0) {
        snprintf(key, sizeof key, "SoundPool.wav %s", path);
        apak_jniLogOnce(key,
                        "SoundPool.load(\"%.120s\") -> 0: not a PCM WAV (8- or 16-bit, mono or stereo) or an Ogg "
                        "Vorbis stream this decoder reads",
                        path);
        RETI(0);
        return;
    }
    if (st && st->count < APAK_WAVMIX_MAX_SAMPLES) st->samples[st->count++] = id;
    RETI(id);
}

IMPL(snd_loadResource) {
    (void)c;
    apak_jniLogOnce("SoundPool.load.resource",
                    "SoundPool.load(Context, resourceId, priority): the runtime has no Android resource table, so a "
                    "resource id cannot be resolved; load(String, int) with the effect's path does work");
    RETI(0);
}

IMPL(snd_play) {
    RETI(apak_wavmixPlay(c->args[0].i, c->args[1].f, c->args[2].f, c->args[4].i, c->args[5].f));
}
IMPL(snd_stop) { apak_wavmixStop(c->args[0].i); }
IMPL(snd_pause) { apak_wavmixPause(c->args[0].i, 1); }
IMPL(snd_resume) { apak_wavmixPause(c->args[0].i, 0); }
IMPL(snd_setVolume) { apak_wavmixSetVolume(c->args[0].i, c->args[1].f, c->args[2].f); }
IMPL(snd_setRate) { apak_wavmixSetRate(c->args[0].i, c->args[1].f); }
IMPL(snd_setLoop) { apak_wavmixSetLoop(c->args[0].i, c->args[1].i); }
IMPL(snd_unload) {
    soundPool *st = poolState(c->self);
    int id = c->args[0].i, i;
    RETZ(apak_wavmixUnload(id));
    if (st) {
        for (i = 0; i < st->count; i++) {
            if (st->samples[i] != id) continue;
            st->samples[i] = st->samples[--st->count];
            break;
        }
    }
}
IMPL(snd_release) {
    soundPool *st = poolState(c->self);
    int i;
    apak_wavmixReleaseAll();
    if (!st) return;
    for (i = 0; i < st->count; i++) apak_wavmixUnload(st->samples[i]);
    st->count = 0;
}
IMPL(snd_listener) {
    (void)c;
    apak_jniLogOnce("SoundPool.listener",
                    "SoundPool.setOnLoadCompleteListener: load() is synchronous here and returns the sample id, so "
                    "the callback is never fired");
}

/* ── MediaPlayer: a music track is one decoded sample, one voice ────────
 *
 * Every MediaPlayer owns the sample it prepared and the voice it started, so
 * two players can hold two different tracks. The path is resolved the same
 * way SoundPool resolves an effect path, which is what makes an .ogg inside
 * the APK reachable at all: the app names the file, the runtime finds it.
 */
typedef struct {
    char path[1024];
    int sample;   /* mixer sample, 0 when nothing is prepared */
    int stream;   /* playing voice, 0 when nothing is playing */
    int prepared;
    int playing;  /* start() was called and nothing has stopped it */
    int looping;
    int durationMs;
    float left, right;
} mediaPlayer;

static void mpFree(void *ptr) {
    mediaPlayer *st = (mediaPlayer *)ptr;
    if (st->sample) apak_wavmixUnload(st->sample);
    free(st);
}

static mediaPlayer *mpState(ApakJObject *self) {
    mediaPlayer *st = apak_jniPayload(self);
    if (!st) {
        st = calloc(1, sizeof *st);
        if (st) {
            st->left = st->right = 1.0f;
            apak_jniSetPayload(self, st, mpFree);
        }
    }
    return st;
}

static void mpDrop(mediaPlayer *st) {
    if (!st) return;
    apak_wavmixStop(st->stream);
    st->stream = 0;
    if (st->sample) apak_wavmixUnload(st->sample);
    st->sample = 0;
    st->prepared = 0;
    st->playing = 0;
    st->durationMs = 0;
}

IMPL(mp_ctor) { mpState(c->self); }

IMPL(mp_setDataSource) {
    mediaPlayer *st = mpState(c->self);
    const char *path = ARGS(0);
    if (!st) return;
    mpDrop(st);
    if (!path || !*path) {
        apak_jniLogOnce("MediaPlayer.setDataSource.empty",
                        "MediaPlayer.setDataSource() without a path: nothing to decode, nothing plays");
        st->path[0] = '\0';
        return;
    }
    snprintf(st->path, sizeof st->path, "%s", path);
}

IMPL(mp_setDataSourceUri) {
    mediaPlayer *st = mpState(c->self);
    ApakJObject *uri = ARG(1);
    ApakJValue text;
    if (!st) return;
    mpDrop(st);
    st->path[0] = '\0';
    memset(&text, 0, sizeof text);
    if (uri && apak_jniCallMethod(apak_jniMainEnv(), uri, "toString", "()Ljava/lang/String;", NULL, &text) == 0 &&
        text.l) {
        const char *s = apak_jniStringUtf((ApakJObject *)text.l);
        if (s) snprintf(st->path, sizeof st->path, "%s", s);
    }
    if (!st->path[0])
        apak_jniLogOnce("MediaPlayer.setDataSource.uri",
                        "MediaPlayer.setDataSource(Context, Uri): the URI did not answer a path, so nothing "
                        "plays; setDataSource(String) with the file's path does work");
}

IMPL(mp_setDataSourceFd) {
    mediaPlayer *st = mpState(c->self);
    if (st) mpDrop(st);
    apak_jniLogOnce("MediaPlayer.setDataSource.fd",
                    "MediaPlayer.setDataSource(FileDescriptor): a raw descriptor carries no name to resolve, so "
                    "nothing plays; setDataSource(String) with the file's path does work");
}

/* prepare() is where the file is actually read and decoded: the same
 * soundBytes() lookup SoundPool uses (card, data folder, APK assets) and the
 * same mixer sample table, so music and effects share one sink. */
IMPL(mp_prepare) {
    mediaPlayer *st = mpState(c->self);
    unsigned char *bytes;
    size_t len = 0;
    char why[256], key[220];
    if (!st) return;
    mpDrop(st);
    why[0] = '\0';
    if (!st->path[0]) return; /* no data source: prepare keeps Android's "nothing to prepare" */
    bytes = soundBytes(st->path, &len, why, sizeof why);
    if (!bytes) {
        snprintf(key, sizeof key, "MediaPlayer.prepare %s", st->path);
        apak_jniLogOnce(key, "MediaPlayer.prepare(\"%.150s\") -> nothing to play: %s", st->path,
                        why[0] ? why : "unreadable");
        return;
    }
    st->sample = apak_wavmixLoadMemory(bytes, len);
    free(bytes);
    if (!st->sample) {
        snprintf(key, sizeof key, "MediaPlayer.decode %s", st->path);
        apak_jniLogOnce(key,
                        "MediaPlayer.prepare(\"%.150s\") -> nothing to play: not a WAV or an Ogg Vorbis stream "
                        "this decoder reads (MP3 is not decoded)",
                        st->path);
        return;
    }
    st->durationMs = (int)((long long)apak_wavmixSampleFrames(st->sample) * 1000 / APAK_WAVMIX_RATE);
    st->prepared = 1;
    fprintf(stderr, "[androidrt][jni] MediaPlayer: decoded %.150s — %.1f s of 48 kHz stereo, sink: %s\n", st->path,
            (double)st->durationMs / 1000.0, apak_wavmixSink());
}

IMPL(mp_start) {
    mediaPlayer *st = mpState(c->self);
    if (!st || !st->sample) return; /* nothing prepared: start plays nothing */
    if (apak_wavmixStreamPlaying(st->stream)) {
        st->playing = 1;
        return;
    }
    st->stream = apak_wavmixPlay(st->sample, st->left, st->right, st->looping ? -1 : 0, 1.0f);
    st->playing = st->stream != 0;
}

IMPL(mp_pause) {
    mediaPlayer *st = mpState(c->self);
    if (st && st->stream) apak_wavmixPause(st->stream, 1);
    if (st) st->playing = 0;
}

IMPL(mp_stop) {
    mediaPlayer *st = mpState(c->self);
    if (!st) return;
    apak_wavmixStop(st->stream);
    st->stream = 0;
    st->playing = 0;
}

IMPL(mp_reset) {
    mediaPlayer *st = mpState(c->self);
    if (!st) return;
    mpDrop(st);
    st->path[0] = '\0';
}

IMPL(mp_release) {
    mediaPlayer *st = mpState(c->self);
    if (!st) return;
    mpDrop(st); /* the payload itself is freed with the object */
}

IMPL(mp_seekTo) { /* (I)V, milliseconds */
    mediaPlayer *st = mpState(c->self);
    long long frames;
    if (!st || !st->stream) return;
    frames = (long long)c->args[0].i * APAK_WAVMIX_RATE / 1000;
    apak_wavmixSetPosition(st->stream, (double)frames);
}

IMPL(mp_isPlaying) {
    mediaPlayer *st = apak_jniPayload(c->self);
    RETZ(st && st->playing && apak_wavmixStreamPlaying(st->stream));
}

IMPL(mp_duration) {
    mediaPlayer *st = apak_jniPayload(c->self);
    RETI(st && st->prepared ? st->durationMs : -1); /* -1 is Android's "unknown" */
}

IMPL(mp_position) {
    mediaPlayer *st = apak_jniPayload(c->self);
    double pos;
    if (!st) RETI(0);
    pos = apak_wavmixStreamPosition(st->stream);
    RETI((int)(pos * 1000.0 / (double)APAK_WAVMIX_RATE));
}

IMPL(mp_setLooping) {
    mediaPlayer *st = mpState(c->self);
    if (!st) return;
    st->looping = c->args[0].i != 0;
    if (st->stream) apak_wavmixSetLoop(st->stream, st->looping ? -1 : 0);
}

IMPL(mp_setVolume) {
    mediaPlayer *st = mpState(c->self);
    if (!st) return;
    st->left = c->args[0].f;
    st->right = c->args[1].f;
    if (st->stream) apak_wavmixSetVolume(st->stream, st->left, st->right);
}

/* Activity */
IMPL(act_window) { RETO(keep(&g_window, "android/view/Window")); }
IMPL(act_windowManager) { RETO(keep(&g_wm, "android/view/WindowManager")); }
IMPL(act_finish) {
    (void)c;
    fprintf(stderr, "[androidrt][jni] Activity.finish() called by the game\n");
    apak_jniFinish();
}
IMPL(act_intent) { RETO(keep(&g_intent, "android/content/Intent")); }
IMPL(act_orientation) { RETI(0); /* SCREEN_ORIENTATION_LANDSCAPE */ }
IMPL(act_true) { RETZ(1); }
IMPL(act_false) { RETZ(0); }
static void runRunnable(void *arg) {
    ApakJObject *r = (ApakJObject *)arg;
    apak_jniCallMethod(apak_jniMainEnv(), r, "run", "()V", NULL, NULL);
    apak_jniRelease(r);
}
IMPL(act_runOnUiThread) {
    ApakJObject *r = ARG(0);
    if (r) apak_jniPost(runRunnable, apak_jniRetain(r));
}

/* ActivityManager / AudioManager */
IMPL(am_memoryInfo) {
    ApakJObject *mi = ARG(0);
    ApakJValue v;
    int64_t avail = apak_jniMemInfo("MemAvailable"), total = apak_jniMemInfo("MemTotal");
    if (!mi) return;
    v.j = avail > 0 ? avail : 0;
    apak_jniFieldSet(mi, "availMem", v);
    v.j = total > 0 ? total : 0;
    apak_jniFieldSet(mi, "totalMem", v);
    v.j = total > 0 ? total / 16 : 0;
    apak_jniFieldSet(mi, "threshold", v);
    v.j = 0;
    v.z = avail > 0 && total > 0 && avail < total / 16;
    apak_jniFieldSet(mi, "lowMemory", v);
}
IMPL(am_memoryClass) { RETI(128); /* dalvik.vm.heapgrowthlimit */ }
IMPL(am_largeMemoryClass) { RETI(256); /* dalvik.vm.heapsize */ }
IMPL(am_isLowRam) { RETZ(apak_jniMemInfo("MemTotal") > 0 && apak_jniMemInfo("MemTotal") <= (1LL << 30)); }
IMPL(audio_property) {
    const char *k = ARGS(0);
    if (!k) return;
    if (strstr(k, "OUTPUT_SAMPLE_RATE")) RETS("48000");
    else if (strstr(k, "OUTPUT_FRAMES_PER_BUFFER")) RETS("256");
}
IMPL(audio_volume) { RETI(10); }
IMPL(audio_maxVolume) { RETI(15); }

/* ── resources, configuration, display ────────────────────────────── */

static void fillMetrics(ApakJObject *m) {
    const ApakJniConfig *k = cfg();
    int bucket = apak_deviceDensity(); /* logical, like AConfiguration */
    if (!m) return;
    setInt(m, "widthPixels", k->panelW);
    setInt(m, "heightPixels", k->panelH);
    setInt(m, "densityDpi", bucket);
    setFloat(m, "density", (float)bucket / 160.0f);
    setFloat(m, "scaledDensity", (float)bucket / 160.0f);
    setFloat(m, "xdpi", k->dpi);
    setFloat(m, "ydpi", k->dpi);
}

static void fillConfiguration(ApakJObject *o) {
    const ApakJniConfig *k = cfg();
    int bucket = apak_deviceDensity(); /* logical, like AConfiguration */
    ApakJValue v;
    char loc[32];
    if (!o) return;
    setInt(o, "orientation", k->panelW >= k->panelH ? 2 : 1);
    setInt(o, "touchscreen", 1);         /* TOUCHSCREEN_NOTOUCH */
    setInt(o, "keyboard", 1);            /* KEYBOARD_NOKEYS */
    setInt(o, "keyboardHidden", 2);      /* KEYBOARDHIDDEN_YES */
    setInt(o, "hardKeyboardHidden", 2);
    setInt(o, "navigation", 2);          /* NAVIGATION_DPAD */
    setInt(o, "navigationHidden", 1);    /* NAVIGATIONHIDDEN_NO */
    setInt(o, "screenLayout", 0x12);     /* SIZE_NORMAL | LONG_YES */
    setInt(o, "uiMode", 0x11);           /* TYPE_NORMAL | NIGHT_NO */
    setInt(o, "densityDpi", bucket);
    setInt(o, "screenWidthDp", k->panelW * 160 / bucket);
    setInt(o, "screenHeightDp", k->panelH * 160 / bucket);
    setInt(o, "smallestScreenWidthDp", (k->panelW < k->panelH ? k->panelW : k->panelH) * 160 / bucket);
    setFloat(o, "fontScale", 1.0f);
    apak_jniLocale(loc, sizeof loc);
    v.j = 0;
    v.l = newLocale(loc);
    apak_jniFieldSet(o, "locale", v);
}

IMPL(res_configuration) {
    ApakJObject *o = apak_jniNewInstance("android/content/res/Configuration");
    fillConfiguration(o);
    RETO(o);
}
IMPL(res_metrics) {
    ApakJObject *o = apak_jniNewInstance("android/util/DisplayMetrics");
    fillMetrics(o);
    RETO(o);
}
IMPL(res_identifier) { RETI(0); }
IMPL(cfg_init) { fillConfiguration(c->self); }
IMPL(dm_init) { (void)c; }
IMPL(dm_setToDefaults) { fillMetrics(c->self); }
IMPL(wm_display) { RETO(keep(&g_display, "android/view/Display")); }
IMPL(disp_width) { RETI(cfg()->panelW); }
IMPL(disp_height) { RETI(cfg()->panelH); }
IMPL(disp_zero) { RETI(0); }
IMPL(disp_refresh) { RETF(60.0f); }
IMPL(disp_metrics) { fillMetrics(ARG(0)); }
IMPL(disp_size) {
    ApakJObject *p = ARG(0);
    if (!p) return;
    setInt(p, "x", cfg()->panelW);
    setInt(p, "y", cfg()->panelH);
}
IMPL(disp_name) { RETS("Built-in Screen"); }
IMPL(disp_rates) {
    ApakJObject *a = apak_jniNewArray('F', 1, NULL);
    float *d = (float *)apak_jniArrayData(a, NULL, NULL);
    if (d) d[0] = 60.0f;
    RETO(a);
}
IMPL(point_init2) {
    setInt(c->self, "x", c->args[0].i);
    setInt(c->self, "y", c->args[1].i);
}
IMPL(rect_init4) {
    setInt(c->self, "left", c->args[0].i);
    setInt(c->self, "top", c->args[1].i);
    setInt(c->self, "right", c->args[2].i);
    setInt(c->self, "bottom", c->args[3].i);
}
IMPL(rect_width) { RETI(getInt(c->self, "right") - getInt(c->self, "left")); }
IMPL(rect_height) { RETI(getInt(c->self, "bottom") - getInt(c->self, "top")); }
IMPL(window_view) { RETO(keep(&g_view, "android/view/View")); }
IMPL(view_width) { RETI(cfg()->panelW); }
IMPL(view_height) { RETI(cfg()->panelH); }
IMPL(view_self) { RETO(c->self); }
IMPL(view_context) { RETO(apak_jniActivity()); }
IMPL(view_post) {
    ApakJObject *r = ARG(0);
    if (r) apak_jniPost(runRunnable, apak_jniRetain(r));
    RETZ(r != NULL);
}
IMPL(intent_action) { RETS("android.intent.action.MAIN"); }
IMPL(intent_intDefault) { RETI(c->args[1].i); }
IMPL(intent_boolDefault) { RETZ(c->args[1].z); }
IMPL(intent_longDefault) { RETJ(c->args[1].j); }
IMPL(uri_parse) {
    ApakJObject *o = apak_jniNewInstance("android/net/Uri");
    if (o) apak_jniSetPayload(o, strdup(ARGS(0) ? ARGS(0) : ""), free);
    RETO(o);
}
IMPL(uri_toString) {
    const char *s = (const char *)apak_jniPayload(c->self);
    RETS(s ? s : "");
}
IMPL(assets_list) {
    const char *dir = ARGS(0);
    char **names = NULL;
    size_t n = android_assetList(dir ? dir : "", &names);
    RETO(apak_jniNewStringArray((const char *const *)names, n));
    android_assetListFree(names, n);
}

/* ── android.os / android.util ────────────────────────────────────── */

IMPL(proc_pid) {
#if !defined(_WIN32)
    RETI(getpid());
#else
    RETI(1);
#endif
}
IMPL(proc_tid) {
#if defined(__linux__)
    RETI(syscall(SYS_gettid));
#else
    RETI(1);
#endif
}
IMPL(clock_uptime) { RETJ(monoMs()); }
IMPL(clock_elapsed) {
    struct timespec ts;
#if defined(CLOCK_BOOTTIME)
    clock_gettime(CLOCK_BOOTTIME, &ts);
#else
    clock_gettime(CLOCK_MONOTONIC, &ts);
#endif
    RETJ((int64_t)ts.tv_sec * 1000 + ts.tv_nsec / 1000000);
}
IMPL(clock_elapsedNanos) {
    struct timespec ts;
#if defined(CLOCK_BOOTTIME)
    clock_gettime(CLOCK_BOOTTIME, &ts);
#else
    clock_gettime(CLOCK_MONOTONIC, &ts);
#endif
    RETJ((int64_t)ts.tv_sec * 1000000000LL + ts.tv_nsec);
}
static void logImpl(ApakJCall *c, int prio) {
    __android_log_write(prio, ARGS(0) ? ARGS(0) : "java", ARGS(1) ? ARGS(1) : "");
    RETI(0);
}
IMPL(log_v) { logImpl(c, 2); }
IMPL(log_d) { logImpl(c, 3); }
IMPL(log_i) { logImpl(c, 4); }
IMPL(log_w) { logImpl(c, 5); }
IMPL(log_e) { logImpl(c, 6); }

/* ── input events ─────────────────────────────────────────────────── */

ApakJObject *apak_jniNewKeyEvent(const ApakKeyEventData *d) {
    ApakJObject *o = apak_jniNewInstance("android/view/KeyEvent");
    ApakKeyEventData *copy;
    if (!o) return NULL;
    copy = (ApakKeyEventData *)malloc(sizeof *copy);
    if (copy) *copy = *d;
    apak_jniSetPayload(o, copy, free);
    return o;
}

ApakJObject *apak_jniNewMotionEvent(const ApakMotionEventData *d) {
    ApakJObject *o = apak_jniNewInstance("android/view/MotionEvent");
    ApakMotionEventData *copy;
    if (!o) return NULL;
    copy = (ApakMotionEventData *)malloc(sizeof *copy);
    if (copy) *copy = *d;
    apak_jniSetPayload(o, copy, free);
    return o;
}

static const ApakKeyEventData *keyData(ApakJCall *c) {
    static const ApakKeyEventData none;
    const ApakKeyEventData *d = (const ApakKeyEventData *)apak_jniPayload(c->self);
    return d ? d : &none;
}
IMPL(key_init) {
    ApakKeyEventData *d = (ApakKeyEventData *)calloc(1, sizeof *d);
    if (!d) return;
    d->action = c->args[0].i;
    d->keyCode = c->args[1].i;
    d->eventTimeNs = d->downTimeNs = monoMs() * 1000000LL;
    apak_jniSetPayload(c->self, d, free);
}
IMPL(key_action) { RETI(keyData(c)->action); }
IMPL(key_code) { RETI(keyData(c)->keyCode); }
IMPL(key_repeat) { RETI(keyData(c)->repeatCount); }
IMPL(key_meta) { RETI(keyData(c)->metaState); }
IMPL(key_flags) { RETI(keyData(c)->flags); }
IMPL(key_device) { RETI(keyData(c)->deviceId); }
IMPL(key_source) { RETI(keyData(c)->source); }
IMPL(key_scan) { RETI(keyData(c)->scanCode); }
IMPL(key_eventTime) { RETJ(keyData(c)->eventTimeNs / 1000000); }
IMPL(key_downTime) { RETJ(keyData(c)->downTimeNs / 1000000); }
IMPL(key_unicode) { RETI(0); }
IMPL(key_false) { RETZ(0); }

static const ApakMotionEventData *motionData(ApakJCall *c) {
    static const ApakMotionEventData none;
    const ApakMotionEventData *d = (const ApakMotionEventData *)apak_jniPayload(c->self);
    return d ? d : &none;
}
static float axisOf(ApakJCall *c, int32_t axis) {
    return axis >= 0 && axis < APAK_MOTION_AXES ? motionData(c)->axes[axis] : 0.0f;
}
IMPL(mot_action) { RETI(motionData(c)->action); }
IMPL(mot_actionMasked) { RETI(motionData(c)->action & 0xff); }
IMPL(mot_actionIndex) { RETI((motionData(c)->action >> 8) & 0xff); }
IMPL(mot_one) { RETI(1); }
IMPL(mot_zeroI) { RETI(0); }
IMPL(mot_zeroF) { RETF(0.0f); }
IMPL(mot_oneF) { RETF(1.0f); }
IMPL(mot_pointerId) { RETI(0); }
IMPL(mot_toolType) { RETI(0); /* TOOL_TYPE_UNKNOWN: a stick, not a finger */ }
IMPL(mot_x) { RETF(axisOf(c, 0)); }
IMPL(mot_y) { RETF(axisOf(c, 1)); }
IMPL(mot_axis1) { RETF(axisOf(c, c->args[0].i)); }
IMPL(mot_axis2) { RETF(c->args[1].i == 0 ? axisOf(c, c->args[0].i) : 0.0f); }
IMPL(mot_device) { RETI(motionData(c)->deviceId); }
IMPL(mot_source) { RETI(motionData(c)->source); }
IMPL(mot_eventTime) { RETJ(motionData(c)->eventTimeNs / 1000000); }
IMPL(mot_downTime) { RETJ(motionData(c)->downTimeNs / 1000000); }
IMPL(mot_flags) { RETI(motionData(c)->flags); }
IMPL(mot_meta) { RETI(motionData(c)->metaState); }
IMPL(mot_buttons) { RETI(motionData(c)->buttonState); }

/* InputDevice: every evdev node the runtime reads is a gamepad */
#define SRC_GAMEPAD_ALL 0x01000611 /* SOURCE_GAMEPAD | SOURCE_JOYSTICK | SOURCE_DPAD */
static ApakJObject *newDevice(int32_t id) {
    ApakJObject *o = apak_jniNewInstance("android/view/InputDevice");
    if (o) setInt(o, "mId", id);
    return o;
}
IMPL(dev_get) {
    /* Android answers null for an id that is not a device; the runtime's
     * devices are exactly the evdev nodes it reads, so anything else is not
     * one. Fabricating a device for id 0 would tell a game it has hardware
     * that this handheld does not. */
    int32_t ids[32];
    int n = android_inputDeviceIds(ids, 32), i;
    for (i = 0; i < n; i++) {
        if (ids[i] != c->args[0].i) continue;
        RETO(newDevice(ids[i]));
        return;
    }
    RETO(NULL);
}
IMPL(dev_keyMap) { RETO(apak_jniNewInstance("android/view/KeyCharacterMap")); }
/* Oboe asks Java for the minimum output buffer even when it streams through
 * OpenSL ES, and an engine built on cpal turns those answers into a stream
 * config: it prefers the highest answering rate, stereo, float32. The board's
 * codec plays 8–48 kHz, so answering 96 or 192 kHz would have the app decode
 * and mix at a rate nothing here can hear. Rates the hardware cannot play get
 * AudioTrack.ERROR_BAD_VALUE, exactly as on a device, which leaves such an
 * app at 48 kHz stereo — the mixer's own rate. */
IMPL(audio_minOutputBuffer) {
    int rate = c->args[0].i;
    int channels = c->args[1].i == 4 ? 1 : 2; /* CHANNEL_OUT_MONO vs stereo */
    int bytes;
    if (rate < 8000 || rate > 48000) {
        RETI(-2); /* AudioTrack.ERROR_BAD_VALUE: not a rate this board plays */
        return;
    }
    bytes = rate * channels * 2 / 10; /* ~100 ms of buffer */
    RETI(bytes >= 4096 ? bytes : 4096);
}
IMPL(audio_noInputBuffer) { RETI(-1); /* no Android microphone service */ }

/* AudioManager.getDevices(): the handheld's own two devices. An audio backend
 * built on cpal or Oboe asks for these before it opens a stream and picks the
 * device type from what comes back, so they have to be real objects with
 * distinct ids rather than a null array. The speaker behind the panel is the
 * one the OpenSL ES shim writes to; the board's microphone is reported as a
 * source the runtime does not open, which is what the hardware is. */
#define ADEV_TYPE_SPEAKER 2  /* AudioDeviceInfo.TYPE_BUILTIN_SPEAKER */
#define ADEV_TYPE_MIC 15     /* AudioDeviceInfo.TYPE_BUILTIN_MIC     */

static ApakJObject *newAudioDevice(int32_t id, int32_t type) {
    ApakJObject *o = apak_jniNewInstance("android/media/AudioDeviceInfo");
    if (!o) return NULL;
    setInt(o, "mId", id);
    setInt(o, "mType", type);
    return o;
}
static ApakJObject *intArray1(int32_t v) {
    ApakJObject *a = apak_jniNewArray('I', 1, NULL);
    int32_t *d = a ? (int32_t *)apak_jniArrayData(a, NULL, NULL) : NULL;
    if (d) d[0] = v;
    return a;
}
IMPL(adev_id) { RETI(getInt(c->self, "mId")); }
IMPL(adev_type) { RETI(getInt(c->self, "mType")); }
IMPL(adev_sink) { RETZ(getInt(c->self, "mType") != ADEV_TYPE_MIC); }
IMPL(adev_source) { RETZ(getInt(c->self, "mType") == ADEV_TYPE_MIC); }
IMPL(adev_product) {
    RETS(getInt(c->self, "mType") == ADEV_TYPE_MIC ? "Smart Pro microphone" : "Smart Pro speaker");
}
IMPL(adev_address) { RETS(""); /* the handheld's devices are built in */ }
IMPL(adev_rates) { RETO(intArray1(48000)); /* what the OpenSL ES shim opens */ }
IMPL(adev_channels) { RETO(intArray1(getInt(c->self, "mType") == ADEV_TYPE_MIC ? 1 : 2)); }
IMPL(adev_masks) { RETO(intArray1(getInt(c->self, "mType") == ADEV_TYPE_MIC ? 1 : 3)); /* CHANNEL_IN_MONO / OUT_STEREO */ }
IMPL(adev_indexMasks) { RETO(intArray1(0)); }
IMPL(adev_encodings) { RETO(intArray1(2)); /* ENCODING_PCM_16BIT */ }
IMPL(audio_devices) {
    ApakJObject *a = apak_jniNewArray('L', 2, "android/media/AudioDeviceInfo");
    if (!a) {
        RETO(NULL);
        return;
    }
    apak_jniArraySet(a, 0, newAudioDevice(1, ADEV_TYPE_SPEAKER));
    apak_jniArraySet(a, 1, newAudioDevice(2, ADEV_TYPE_MIC));
    RETO(a);
}
IMPL(dev_ids) {
    int32_t ids[32];
    int n = android_inputDeviceIds(ids, 32), i;
    ApakJObject *a = apak_jniNewArray('I', n, NULL);
    int32_t *d = (int32_t *)apak_jniArrayData(a, NULL, NULL);
    for (i = 0; d && i < n; i++) d[i] = ids[i];
    RETO(a);
}
IMPL(dev_id) { RETI(getInt(c->self, "mId")); }
IMPL(dev_name) { RETS(android_inputDeviceName(getInt(c->self, "mId"))); }
IMPL(dev_descriptor) {
    char b[48];
    snprintf(b, sizeof b, "androidrt-evdev-%d", getInt(c->self, "mId"));
    RETS(b);
}
IMPL(dev_sources) { RETI(SRC_GAMEPAD_ALL); }
IMPL(dev_supports) { RETZ((c->args[0].i & SRC_GAMEPAD_ALL) == c->args[0].i); }
IMPL(dev_zero) { RETI(0); }
IMPL(dev_false) { RETZ(0); }
IMPL(dev_kbdType) { RETI(1); /* KEYBOARD_TYPE_NON_ALPHABETIC */ }
IMPL(dev_controller) { RETI(1); }
IMPL(dev_range) {
    ApakJObject *o = apak_jniNewInstance("android/view/InputDevice$MotionRange");
    if (o) setInt(o, "mAxis", c->args[0].i);
    RETO(o);
}
IMPL(range_axis) { RETI(getInt(c->self, "mAxis")); }
IMPL(range_min) {
    int32_t a = getInt(c->self, "mAxis");
    RETF(a == 17 || a == 18 || a == 22 || a == 23 ? 0.0f : -1.0f); /* triggers 0..1 */
}
IMPL(range_max) { RETF(1.0f); }
IMPL(range_flat) { RETF(0.1f); }
IMPL(range_fuzz) { RETF(0.0f); }
IMPL(range_range) {
    int32_t a = getInt(c->self, "mAxis");
    RETF(a == 17 || a == 18 || a == 22 || a == 23 ? 1.0f : 2.0f);
}
IMPL(range_source) { RETI(0x01000010); }
IMPL(surface_valid) { RETZ(1); }

/* ── SharedPreferences: an app's own settings, kept on the card ───────
 *
 * Context.getSharedPreferences(name, mode) is where an Android app keeps the
 * few values that outlive a run: sound on or off, the chosen profile, a high
 * score. The runtime had no such class, so a title that reads one setting
 * before its first frame got a null class. This is a real store, not a
 * phantom: Android's own file (`<data>/shared_prefs/<name>.xml`, the same
 * element shapes the platform writes), one instance per name for the whole
 * run as Android hands back, and values written atomically (temp file, fsync,
 * rename) so a power cut leaves the old file intact. commit() writes before
 * it returns; apply() merges into memory at once and hands the file to one
 * background writer, so a game thread never waits for the card, and the
 * queued writes are flushed at exit. Only if that thread cannot be started
 * (or the run is shutting down) does apply() write on its own thread.
 *
 * What is not claimed: change listeners are Java bytecode and never run
 * (registering one is named once in the log), getStringSet stores nothing
 * and answers the caller's default, and getAll has no java.util.Map class to
 * return. A key stored as one type and read as another answers the caller's
 * default rather than throwing: the platform would throw ClassCastException,
 * and a title is better served by its own fallback than by a dead run.
 */
#define PREF_MAX_FILE    (1024 * 1024)
#define PREF_MAX_KEY     512
#define PREF_MAX_STRING  (64 * 1024)
#define PREF_MAX_KEYS    512
#define PREF_MAX_NAMES   256

enum { PREF_STRING = 1, PREF_INT, PREF_LONG, PREF_FLOAT, PREF_BOOL };

typedef struct {
    char *key;
    int type; /* 0 in an editor means remove */
    char *s;
    int64_t i;
    float f;
    int32_t b;
} prefEntry;

typedef struct prefsStore {
    char name[80];
    char path[2048];
    prefEntry *items;
    int count, cap;
    int loaded;
    int unreadable; /* a file we refused to read is never overwritten */
    int dirty;      /* apply() merged a value the writer has not written yet */
    unsigned long gen; /* bumped by every merge; keeps an older snapshot off the file */
    pthread_mutex_t save; /* one file writer at a time: commit() or the writer */
    ApakJObject *obj;
    struct prefsStore *next;
} prefsStore;

typedef struct {
    prefsStore *owner;
    prefEntry *ops;
    int count, cap;
    int clear;
    pthread_mutex_t lock; /* one editor may be used from two threads */
} prefsEditor;

/* Lock order, everywhere: an editor's lock, then a store's save lock, then
 * g_prefLock. The map lock is never held while waiting for the other two, so
 * a getter on the game thread only waits for the few instructions a merge or
 * a check takes, never for a card write. */
static pthread_mutex_t g_prefLock = PTHREAD_MUTEX_INITIALIZER;
static prefsStore *g_prefs;
static pthread_cond_t g_prefWake = PTHREAD_COND_INITIALIZER;
static pthread_t g_prefWriter;
static int g_prefWriterUp;
static int g_prefWriterQuit;
static int g_prefAtexitHooked;
void apak_prefsFlush(void); /* atexit() and the runner's exit path */

static void prefEntryFree(prefEntry *e) {
    free(e->key);
    free(e->s);
    memset(e, 0, sizeof *e);
}

static int prefNameOk(const char *name) {
    size_t i, n;
    if (!name || !*name) return 0;
    n = strlen(name);
    if (n > 64) return 0;
    if (strcmp(name, ".") == 0 || strcmp(name, "..") == 0) return 0;
    for (i = 0; i < n; i++) {
        unsigned char ch = (unsigned char)name[i];
        /* Android allows spaces and other text in a preference name; what a
         * path join must never see is a separator or a control character. */
        if (ch < 0x20 || ch == 0x7f || ch == '/' || ch == '\\') return 0;
    }
    return 1;
}

static prefEntry *prefFind(prefsStore *st, const char *key) {
    int i;
    for (i = 0; i < st->count; i++)
        if (strcmp(st->items[i].key, key) == 0) return &st->items[i];
    return NULL;
}

/* prefPut copies the value it is given; key and value are the caller's. */
static int prefPut(prefsStore *st, const char *key, int type, const char *s, int64_t i, float f, int32_t b) {
    prefEntry *e;
    int n;
    if (!key || !*key || strlen(key) > PREF_MAX_KEY) return 0;
    if (type == PREF_STRING && s && strlen(s) > PREF_MAX_STRING) return 0;
    e = prefFind(st, key);
    if (!e) {
        if (st->count >= PREF_MAX_KEYS) return 0;
        if (st->count >= st->cap) {
            n = st->cap ? st->cap * 2 : 8;
            if (n > PREF_MAX_KEYS) n = PREF_MAX_KEYS;
            e = (prefEntry *)realloc(st->items, (size_t)n * sizeof *e);
            if (!e) return 0;
            st->items = e;
            st->cap = n;
        }
        e = &st->items[st->count++];
        memset(e, 0, sizeof *e);
        e->key = strdup(key);
        if (!e->key) {
            st->count--;
            return 0;
        }
    }
    free(e->s);
    e->s = NULL;
    e->type = type;
    e->i = 0;
    e->f = 0;
    e->b = 0;
    if (type == PREF_STRING) {
        e->s = strdup(s ? s : "");
        if (!e->s) {
            e->type = 0;
            return 0;
        }
    } else if (type == PREF_INT) {
        e->i = i;
    } else if (type == PREF_LONG) {
        e->i = i;
    } else if (type == PREF_FLOAT) {
        e->f = f;
    } else if (type == PREF_BOOL) {
        e->b = b ? 1 : 0;
    }
    return 1;
}

static void prefRemove(prefsStore *st, const char *key) {
    int i;
    for (i = 0; i < st->count; i++) {
        if (strcmp(st->items[i].key, key) == 0) {
            prefEntryFree(&st->items[i]);
            if (i + 1 < st->count)
                memmove(&st->items[i], &st->items[i + 1], (size_t)(st->count - i - 1) * sizeof *st->items);
            st->count--;
            return;
        }
    }
}

static void prefClear(prefsStore *st) {
    int i;
    for (i = 0; i < st->count; i++) prefEntryFree(&st->items[i]);
    st->count = 0;
}

static int utf8Encode(unsigned long cp, char *out) {
    if (cp < 0x80) {
        out[0] = (char)cp;
        return 1;
    }
    if (cp < 0x800) {
        out[0] = (char)(0xC0 | (cp >> 6));
        out[1] = (char)(0x80 | (cp & 0x3F));
        return 2;
    }
    if (cp < 0x10000) {
        out[0] = (char)(0xE0 | (cp >> 12));
        out[1] = (char)(0x80 | ((cp >> 6) & 0x3F));
        out[2] = (char)(0x80 | (cp & 0x3F));
        return 3;
    }
    out[0] = (char)(0xF0 | (cp >> 18));
    out[1] = (char)(0x80 | ((cp >> 12) & 0x3F));
    out[2] = (char)(0x80 | ((cp >> 6) & 0x3F));
    out[3] = (char)(0x80 | (cp & 0x3F));
    return 4;
}

/* xmlUnescapeInPlace compacts the buffer; output is never longer than input. */
static void xmlUnescapeInPlace(char *s) {
    char *o = s;
    while (*s) {
        if (*s == '&') {
            if (strncmp(s, "&amp;", 5) == 0) {
                *o++ = '&';
                s += 5;
                continue;
            }
            if (strncmp(s, "&lt;", 4) == 0) {
                *o++ = '<';
                s += 4;
                continue;
            }
            if (strncmp(s, "&gt;", 4) == 0) {
                *o++ = '>';
                s += 4;
                continue;
            }
            if (strncmp(s, "&quot;", 6) == 0) {
                *o++ = '"';
                s += 6;
                continue;
            }
            if (strncmp(s, "&apos;", 6) == 0) {
                *o++ = '\'';
                s += 6;
                continue;
            }
            if (strncmp(s, "&#", 2) == 0) {
                char *semi = strchr(s, ';');
                if (semi && semi - s < 12) {
                    unsigned long cp = (s[2] == 'x' || s[2] == 'X') ? strtoul(s + 3, NULL, 16) : strtoul(s + 2, NULL, 10);
                    if (cp && cp <= 0x10FFFF) {
                        o += utf8Encode(cp, o);
                        s = semi + 1;
                        continue;
                    }
                }
            }
        }
        *o++ = *s++;
    }
    *o = '\0';
}

/* xmlEscapeDup escapes for element text and attribute values. */
static char *xmlEscapeDup(const char *in) {
    size_t cap = strlen(in) * 6 + 1, o = 0;
    char *out = (char *)malloc(cap);
    if (!out) return NULL;
    for (; *in; in++) {
        unsigned char ch = (unsigned char)*in;
        switch (ch) {
        case '&': memcpy(out + o, "&amp;", 5); o += 5; break;
        case '<': memcpy(out + o, "&lt;", 4); o += 4; break;
        case '>': memcpy(out + o, "&gt;", 4); o += 4; break;
        case '"': memcpy(out + o, "&quot;", 6); o += 6; break;
        case '\'': memcpy(out + o, "&apos;", 6); o += 6; break;
        default:
            if (ch < 0x20 && ch != '\n' && ch != '\t') o += (size_t)snprintf(out + o, cap - o, "&#%u;", ch);
            else out[o++] = (char)ch;
            break;
        }
    }
    out[o] = '\0';
    return out;
}

/* prefAttr copies an attribute's raw (still escaped) text out of a tag. */
static int prefAttr(const char *tag, const char *name, char *out, size_t cap) {
    char pat[64];
    const char *p, *end;
    size_t n;
    snprintf(pat, sizeof pat, "%s=\"", name);
    p = strstr(tag, pat);
    if (!p) return 0;
    p += strlen(pat);
    end = strchr(p, '"');
    if (!end) return 0;
    n = (size_t)(end - p);
    if (n >= cap) return 0;
    memcpy(out, p, n);
    out[n] = '\0';
    xmlUnescapeInPlace(out);
    return 1;
}

static void prefParse(prefsStore *st, char *text) {
    char *p = text;
    char key[PREF_MAX_KEY + 1];
    char val[64];
    while ((p = strchr(p, '<')) != NULL) {
        if (strncmp(p, "<!--", 4) == 0) {
            char *end = strstr(p, "-->");
            if (!end) break;
            p = end + 3;
            continue;
        }
        if (strncmp(p, "<string", 7) == 0) {
            char *gt = strchr(p, '>');
            char *close = gt ? strstr(gt, "</string>") : NULL;
            if (!gt || !close) break;
            if (prefAttr(p, "name", key, sizeof key)) {
                size_t n = (size_t)(close - gt - 1);
                char *v = (char *)malloc(n + 1);
                if (v) {
                    memcpy(v, gt + 1, n);
                    v[n] = '\0';
                    xmlUnescapeInPlace(v);
                    prefPut(st, key, PREF_STRING, v, 0, 0, 0);
                    free(v);
                }
            }
            p = close + 9;
            continue;
        }
        if (strncmp(p, "<int", 4) == 0 || strncmp(p, "<long", 5) == 0 || strncmp(p, "<float", 6) == 0 ||
            strncmp(p, "<boolean", 8) == 0 || strncmp(p, "<null", 5) == 0) {
            char *end = strstr(p, "/>");
            int type = p[1] == 'i' ? PREF_INT : p[1] == 'l' ? PREF_LONG : p[1] == 'f' ? PREF_FLOAT : p[1] == 'b' ? PREF_BOOL : 0;
            if (!end) break;
            if (prefAttr(p, "name", key, sizeof key)) {
                if (type && prefAttr(p, "value", val, sizeof val)) {
                    if (type == PREF_INT) prefPut(st, key, type, NULL, strtoll(val, NULL, 10), 0, 0);
                    else if (type == PREF_LONG) prefPut(st, key, type, NULL, strtoll(val, NULL, 10), 0, 0);
                    else if (type == PREF_FLOAT) prefPut(st, key, type, NULL, 0, strtof(val, NULL), 0);
                    else prefPut(st, key, type, NULL, 0, 0, strcmp(val, "true") == 0);
                } else if (!type) {
                    prefRemove(st, key); /* <null>: Android's "no value" */
                }
            }
            p = end + 2;
            continue;
        }
        if (strncmp(p, "<set", 4) == 0) {
            char *end = strstr(p, "</set>");
            if (!end) break;
            p = end + 6;
            continue;
        }
        p++;
    }
}

/* prefLoadLocked reads the file once; a file we will not read (too big,
 * unreadable) is marked so a later commit cannot overwrite it with less. */
static void prefLoadLocked(prefsStore *st) {
    FILE *f;
    long size;
    char *buf;
    st->loaded = 1;
    f = fopen(st->path, "rb");
    if (!f) return;
    if (fseek(f, 0, SEEK_END) != 0 || (size = ftell(f)) < 0) {
        fclose(f);
        st->unreadable = 1;
        return;
    }
    if (size > PREF_MAX_FILE) {
        fclose(f);
        st->unreadable = 1;
        apak_jniLogOnce("prefs.toobig", "SharedPreferences: a preferences file is larger than %d KiB; it is left alone "
                                        "and commit() answers false",
                        PREF_MAX_FILE / 1024);
        return;
    }
    rewind(f);
    buf = (char *)malloc((size_t)size + 1);
    if (!buf) {
        fclose(f);
        return;
    }
    if (fread(buf, 1, (size_t)size, f) != (size_t)size) {
        free(buf);
        fclose(f);
        st->unreadable = 1;
        return;
    }
    fclose(f);
    buf[size] = '\0';
    prefParse(st, buf);
    free(buf);
}

/* prefWriteMap writes one whole map the way Android lays it out: a temp
 * file in the same folder, flushed and synced, then renamed over the old one.
 * A cut halfway leaves the previous settings, never half a file. */
static int prefWriteMap(const char *path, int unreadable, const prefEntry *items, int count) {
    char tmp[2100];
    FILE *f;
    int i, ok = 1;
    if (!path[0] || unreadable) return 0;
    snprintf(tmp, sizeof tmp, "%s.tmp", path);
    f = fopen(tmp, "wb");
    if (!f) return 0;
    fputs("<?xml version='1.0' encoding='utf-8' standalone='yes' ?>\n<map>\n", f);
    for (i = 0; i < count && ok; i++) {
        const prefEntry *e = &items[i];
        char *k = xmlEscapeDup(e->key);
        char *v = e->s ? xmlEscapeDup(e->s) : NULL;
        if (!k || (e->s && !v)) {
            free(k);
            free(v);
            ok = 0;
            break;
        }
        switch (e->type) {
        case PREF_STRING:
            if (fprintf(f, "    <string name=\"%s\">%s</string>\n", k, v) < 0) ok = 0;
            break;
        case PREF_INT:
            if (fprintf(f, "    <int name=\"%s\" value=\"%lld\" />\n", k, (long long)e->i) < 0) ok = 0;
            break;
        case PREF_LONG:
            if (fprintf(f, "    <long name=\"%s\" value=\"%lld\" />\n", k, (long long)e->i) < 0) ok = 0;
            break;
        case PREF_FLOAT:
            if (fprintf(f, "    <float name=\"%s\" value=\"%.9g\" />\n", k, (double)e->f) < 0) ok = 0;
            break;
        case PREF_BOOL:
            if (fprintf(f, "    <boolean name=\"%s\" value=\"%s\" />\n", k, e->b ? "true" : "false") < 0) ok = 0;
            break;
        default:
            break;
        }
        free(k);
        free(v);
    }
    fputs("</map>\n", f);
    if (fflush(f) != 0) ok = 0;
#if !defined(_WIN32)
    if (ok && fsync(fileno(f)) != 0) ok = 0;
#endif
    if (fclose(f) != 0) ok = 0;
    if (!ok) {
        remove(tmp);
        return 0;
    }
#if defined(_WIN32)
    remove(path); /* rename() does not replace on Windows */
#endif
    if (rename(tmp, path) != 0) {
        remove(tmp);
        return 0;
    }
    return 1;
}

/* A snapshot is a map copied under g_prefLock so the file can be written
 * outside it: a getter on the game thread never waits for an fsync. Its gen
 * is the store's at copy time; the writer refuses to put an older map over a
 * newer one that a commit() or a later apply() has already written. */
typedef struct {
    char path[2048];
    int unreadable;
    unsigned long gen;
    prefEntry *items;
    int count;
} prefSnap;

static void prefSnapFree(prefSnap *s) {
    int i;
    for (i = 0; i < s->count; i++) prefEntryFree(&s->items[i]);
    free(s->items);
    memset(s, 0, sizeof *s);
}

/* prefSnapTake copies st; called with g_prefLock held. */
static int prefSnapTake(prefsStore *st, prefSnap *s) {
    int i;
    memset(s, 0, sizeof *s);
    memcpy(s->path, st->path, sizeof s->path);
    s->unreadable = st->unreadable;
    s->gen = st->gen;
    if (st->count <= 0) return 1;
    s->items = (prefEntry *)calloc((size_t)st->count, sizeof *s->items);
    if (!s->items) return 0;
    s->count = st->count;
    for (i = 0; i < st->count; i++) {
        prefEntry *d = &s->items[i];
        const prefEntry *src = &st->items[i];
        d->type = src->type;
        d->i = src->i;
        d->f = src->f;
        d->b = src->b;
        if (!(d->key = strdup(src->key))) {
            prefSnapFree(s);
            return 0;
        }
        if (src->s && !(d->s = strdup(src->s))) {
            prefSnapFree(s);
            return 0;
        }
    }
    return 1;
}

static int prefSnapWrite(prefSnap *s) {
    return prefWriteMap(s->path, s->unreadable, s->items, s->count);
}

/* prefWriteSnapshot puts a snapshot taken earlier on the card under the
 * store's file lock, unless a newer map has already been written. Answers 1
 * when this snapshot (or a newer map that includes it) owns the file, 0 when
 * it was stale or the write failed. */
static int prefWriteSnapshot(prefsStore *st, prefSnap *snap) {
    int ok;
    pthread_mutex_lock(&st->save);
    pthread_mutex_lock(&g_prefLock);
    ok = st->gen == snap->gen;
    pthread_mutex_unlock(&g_prefLock);
    if (ok) ok = prefSnapWrite(snap);
    pthread_mutex_unlock(&st->save);
    return ok;
}

/* prefWaitLocked sleeps on the writer's condition, g_prefLock held. */
static void prefWaitLocked(int ms) {
    struct timespec until;
    clock_gettime(CLOCK_REALTIME, &until);
    until.tv_nsec += (long)ms * 1000000L;
    while (until.tv_nsec >= 1000000000L) {
        until.tv_sec++;
        until.tv_nsec -= 1000000000L;
    }
    pthread_cond_timedwait(&g_prefWake, &g_prefLock, &until);
}

/* prefWriterMain is apply()'s other half: it takes one dirty store at a time,
 * copies it under g_prefLock and writes the copy without it, so the game
 * thread's apply() and getString() never wait for the card. Order is kept by
 * the store's gen: a snapshot older than the map another thread has already
 * written is dropped instead of landing on top of it. */
static void *prefWriterMain(void *arg) {
    (void)arg;
    for (;;) {
        prefsStore *st = NULL;
        prefSnap snap;
        int have, wrote = 0, retry = 0;
        pthread_mutex_lock(&g_prefLock);
        for (;;) {
            if (g_prefWriterQuit) {
                pthread_mutex_unlock(&g_prefLock);
                return NULL;
            }
            for (st = g_prefs; st; st = st->next)
                if (st->dirty) {
                    st->dirty = 0;
                    break;
                }
            if (st) break;
            pthread_cond_wait(&g_prefWake, &g_prefLock);
        }
        have = prefSnapTake(st, &snap);
        if (!have) {
            st->dirty = 1; /* out of memory: keep the value queued and retry */
            prefWaitLocked(250);
        }
        pthread_mutex_unlock(&g_prefLock);
        if (!have) continue;
        pthread_mutex_lock(&st->save);
        pthread_mutex_lock(&g_prefLock);
        if (st->gen != snap.gen) have = 0; /* a newer write owns the file now */
        pthread_mutex_unlock(&g_prefLock);
        if (have) wrote = prefSnapWrite(&snap);
        if (have && !wrote && !snap.unreadable) retry = 1;
        pthread_mutex_unlock(&st->save);
        prefSnapFree(&snap);
        if (retry) {
            /* A transient error (a full card, a card pulled) keeps the value
             * queued so the exit flush tries again, without spinning on it. */
            pthread_mutex_lock(&g_prefLock);
            st->dirty = 1;
            prefWaitLocked(250);
            pthread_mutex_unlock(&g_prefLock);
        }
    }
}

/* prefWriterStartLocked starts the writer once; called with g_prefLock held.
 * Answers 0 when there is none (creation failed, or the run is exiting), and
 * the caller then writes on its own thread rather than losing the value. */
static int prefWriterStartLocked(void) {
    if (g_prefWriterUp) return 1;
    if (g_prefWriterQuit) return 0;
    if (pthread_create(&g_prefWriter, NULL, prefWriterMain, NULL) != 0) {
        apak_jniLogOnce("prefs.nothread", "SharedPreferences: no background writer could be started; "
                                             "apply() writes on the calling thread instead");
        return 0;
    }
    g_prefWriterUp = 1;
    if (!g_prefAtexitHooked) {
        g_prefAtexitHooked = 1;
        if (atexit(apak_prefsFlush) != 0)
            apak_jniLogOnce("prefs.noatexit", "SharedPreferences: atexit() failed; queued apply() writes are "
                                               "flushed only by the runtime's own exit path");
    }
    return 1;
}

/* apak_prefsFlush writes every apply() still queued and stops the writer. The
 * runner calls it before _exit() (which skips atexit); hosts that return from
 * main are covered by the atexit registration above. Calling it twice is
 * harmless: after the first call nothing is left dirty. */
void apak_prefsFlush(void) {
    prefsStore *st;
    int up;
    pthread_mutex_lock(&g_prefLock);
    g_prefWriterQuit = 1;
    up = g_prefWriterUp;
    pthread_cond_broadcast(&g_prefWake);
    pthread_mutex_unlock(&g_prefLock);
    if (up) {
        pthread_join(g_prefWriter, NULL);
        pthread_mutex_lock(&g_prefLock);
        g_prefWriterUp = 0;
        pthread_mutex_unlock(&g_prefLock);
    }
    for (;;) {
        prefSnap snap;
        int ok;
        pthread_mutex_lock(&g_prefLock);
        for (st = g_prefs; st; st = st->next)
            if (st->dirty) {
                st->dirty = 0;
                break;
            }
        if (!st) {
            pthread_mutex_unlock(&g_prefLock);
            return;
        }
        ok = prefSnapTake(st, &snap);
        if (!ok) st->dirty = 1; /* nothing written: a second flush may retry */
        pthread_mutex_unlock(&g_prefLock);
        if (!ok) return; /* out of memory: nothing more can be done at exit */
        prefWriteSnapshot(st, &snap);
        prefSnapFree(&snap);
    }
}

static void prefStoreFree(void *ptr) {
    prefsStore *st = (prefsStore *)ptr;
    prefClear(st);
    free(st->items);
    free(st);
}

/* prefStoreNamed is Android's per-name singleton: the second call for the
 * same name hands back the very object the first one did, so two parts of a
 * game cannot hold two views of one file. */
static prefsStore *prefStoreNamed(const char *name) {
    prefsStore *st;
    if (!prefNameOk(name)) {
        apak_jniLogOnce("prefs.name", "SharedPreferences: a preference name that is empty, longer than 64 "
                                       "bytes, a path separator, a control character or \".\"/\"..\" was refused");
        return NULL;
    }
    pthread_mutex_lock(&g_prefLock);
    for (st = g_prefs; st; st = st->next)
        if (strcmp(st->name, name) == 0) {
            pthread_mutex_unlock(&g_prefLock);
            return st;
        }
    {
        /* A cap on distinct names, not an eviction: a store that a game may
         * still hold is never freed out from under it. */
        int n = 0;
        prefsStore *s;
        for (s = g_prefs; s; s = s->next) n++;
        if (n >= PREF_MAX_NAMES) {
            apak_jniLogOnce("prefs.toomany", "SharedPreferences: more than %d preference files in one run; the "
                                              "new name is not opened",
                            PREF_MAX_NAMES);
            pthread_mutex_unlock(&g_prefLock);
            return NULL;
        }
    }
    st = (prefsStore *)calloc(1, sizeof *st);
    if (!st) {
        pthread_mutex_unlock(&g_prefLock);
        return NULL;
    }
    pthread_mutex_init(&st->save, NULL);
    if (!cfg()->dataRoot || !*cfg()->dataRoot) {
        apak_jniLogOnce("prefs.nodata", "SharedPreferences: the runtime was given no data folder, so there is "
                                         "nowhere to keep settings");
        free(st);
        pthread_mutex_unlock(&g_prefLock);
        return NULL;
    }
    snprintf(st->name, sizeof st->name, "%s", name);
    {
        /* Build the path by hand so an oversized one is refused, not cut. */
        const char *root = cfg()->dataRoot;
        const size_t rl = strlen(root), nl = strlen(name), suffix = 14 /* /shared_prefs/ */ + 4 /* .xml */ + 1;
        char dir[2048];
        if (rl + nl + suffix > sizeof st->path || rl + 14 + 1 > sizeof dir) {
            apak_jniLogOnce("prefs.pathlen", "SharedPreferences: the data folder path is too long to hold a "
                                               "preference file");
            free(st);
            pthread_mutex_unlock(&g_prefLock);
            return NULL;
        }
        memcpy(st->path, root, rl);
        memcpy(st->path + rl, "/shared_prefs/", 14);
        memcpy(st->path + rl + 14, name, nl);
        memcpy(st->path + rl + 14 + nl, ".xml", 5);
        memcpy(dir, st->path, rl + 14);
        dir[rl + 14] = '\0';
        mkdirs(dir);
    }
    st->obj = apak_jniNewInstance("android/content/SharedPreferences");
    if (!st->obj) {
        free(st);
        pthread_mutex_unlock(&g_prefLock);
        return NULL;
    }
    apak_jniSetPayload(st->obj, st, prefStoreFree);
    apak_jniRetain(st->obj); /* the registry owns it for the run */
    prefLoadLocked(st);
    st->next = g_prefs;
    g_prefs = st;
    pthread_mutex_unlock(&g_prefLock);
    return st;
}

/* The defaults a getter answers when the key is absent or holds another type.
 * Returned objects are retained by the JNI layer (localRef), so the borrowed
 * argument goes back as it is — the convention str_self uses. */
static void prefReturnDefault(ApakJCall *c, int i) { c->ret.l = ARG(i); }

IMPL(prefs_getString) {
    prefsStore *st = apak_jniPayload(c->self);
    const char *key = ARGS(0);
    char *copy = NULL;
    if (st && key) {
        pthread_mutex_lock(&g_prefLock);
        if (!st->loaded) prefLoadLocked(st);
        {
            prefEntry *e = prefFind(st, key);
            if (e && e->type == PREF_STRING && e->s) copy = strdup(e->s);
        }
        pthread_mutex_unlock(&g_prefLock);
    }
    if (copy) {
        RETS(copy);
        free(copy);
    } else {
        prefReturnDefault(c, 1);
    }
}

IMPL(prefs_getStringSet) {
    (void)c->self;
    /* No set is ever stored (Android's Set<String> has no counterpart here),
     * so the caller's default is the truthful answer. */
    prefReturnDefault(c, 1);
}

IMPL(prefs_getInt) {
    prefsStore *st = apak_jniPayload(c->self);
    const char *key = ARGS(0);
    int32_t v = c->args[1].i;
    if (st && key) {
        pthread_mutex_lock(&g_prefLock);
        if (!st->loaded) prefLoadLocked(st);
        {
            prefEntry *e = prefFind(st, key);
            if (e && e->type == PREF_INT) v = (int32_t)e->i;
        }
        pthread_mutex_unlock(&g_prefLock);
    }
    RETI(v);
}

IMPL(prefs_getLong) {
    prefsStore *st = apak_jniPayload(c->self);
    const char *key = ARGS(0);
    int64_t v = c->args[1].j;
    if (st && key) {
        pthread_mutex_lock(&g_prefLock);
        if (!st->loaded) prefLoadLocked(st);
        {
            prefEntry *e = prefFind(st, key);
            if (e && e->type == PREF_LONG) v = e->i;
        }
        pthread_mutex_unlock(&g_prefLock);
    }
    RETJ(v);
}

IMPL(prefs_getFloat) {
    prefsStore *st = apak_jniPayload(c->self);
    const char *key = ARGS(0);
    float v = c->args[1].f;
    if (st && key) {
        pthread_mutex_lock(&g_prefLock);
        if (!st->loaded) prefLoadLocked(st);
        {
            prefEntry *e = prefFind(st, key);
            if (e && e->type == PREF_FLOAT) v = e->f;
        }
        pthread_mutex_unlock(&g_prefLock);
    }
    RETF(v);
}

IMPL(prefs_getBoolean) {
    prefsStore *st = apak_jniPayload(c->self);
    const char *key = ARGS(0);
    int32_t v = c->args[1].z;
    if (st && key) {
        pthread_mutex_lock(&g_prefLock);
        if (!st->loaded) prefLoadLocked(st);
        {
            prefEntry *e = prefFind(st, key);
            if (e && e->type == PREF_BOOL) v = e->b;
        }
        pthread_mutex_unlock(&g_prefLock);
    }
    RETZ(v);
}

IMPL(prefs_contains) {
    prefsStore *st = apak_jniPayload(c->self);
    const char *key = ARGS(0);
    int found = 0;
    if (st && key) {
        pthread_mutex_lock(&g_prefLock);
        if (!st->loaded) prefLoadLocked(st);
        found = prefFind(st, key) != NULL;
        pthread_mutex_unlock(&g_prefLock);
    }
    RETZ(found);
}

/* Editor */
static void edFree(void *ptr) {
    prefsEditor *ed = (prefsEditor *)ptr;
    int i;
    for (i = 0; i < ed->count; i++) prefEntryFree(&ed->ops[i]);
    free(ed->ops);
    pthread_mutex_destroy(&ed->lock);
    free(ed);
}

static prefsEditor *edState(ApakJObject *self) {
    prefsEditor *ed = (prefsEditor *)apak_jniPayload(self);
    if (!ed) {
        ed = (prefsEditor *)calloc(1, sizeof *ed);
        if (ed) {
            pthread_mutex_init(&ed->lock, NULL);
            apak_jniSetPayload(self, ed, edFree);
        }
    }
    return ed;
}

static prefsEditor *edChild(ApakJObject *self) {
    prefsEditor *ed = edState(self);
    return ed ? ed : NULL;
}

static void edPut(prefsEditor *ed, const char *key, int type, const char *s, int64_t i, float f, int32_t b) {
    prefEntry *e;
    int n;
    if (!ed || !key || !*key || strlen(key) > PREF_MAX_KEY) return;
    if (type == PREF_STRING && s && strlen(s) > PREF_MAX_STRING) {
        apak_jniLogOnce("prefs.toolong", "SharedPreferences: a string longer than %d bytes was not stored",
                        PREF_MAX_STRING);
        return;
    }
    pthread_mutex_lock(&ed->lock);
    if (ed->count >= PREF_MAX_KEYS) {
        pthread_mutex_unlock(&ed->lock);
        return;
    }
    if (ed->count >= ed->cap) {
        n = ed->cap ? ed->cap * 2 : 8;
        if (n > PREF_MAX_KEYS) n = PREF_MAX_KEYS;
        e = (prefEntry *)realloc(ed->ops, (size_t)n * sizeof *e);
        if (!e) {
            pthread_mutex_unlock(&ed->lock);
            return;
        }
        ed->ops = e;
        ed->cap = n;
    }
    e = &ed->ops[ed->count];
    memset(e, 0, sizeof *e);
    e->key = strdup(key);
    if (!e->key) {
        pthread_mutex_unlock(&ed->lock);
        return;
    }
    e->type = type;
    e->i = i;
    e->f = f;
    e->b = b ? 1 : 0;
    if (type == PREF_STRING) {
        e->s = strdup(s ? s : "");
        if (!e->s) {
            free(e->key);
            memset(e, 0, sizeof *e);
            pthread_mutex_unlock(&ed->lock);
            return;
        }
    }
    ed->count++;
    pthread_mutex_unlock(&ed->lock);
}

/* edMergeLocked folds the editor's staged calls into the store. Called with
 * the editor's lock and g_prefLock held; answers how many changes it made
 * (0 for an editor with nothing staged). */
static int edMergeLocked(prefsEditor *ed, prefsStore *st) {
    int i, n = 0;
    if (!st->loaded) prefLoadLocked(st);
    if (ed->clear) {
        prefClear(st);
        n++;
    }
    for (i = 0; i < ed->count; i++) {
        prefEntry *e = &ed->ops[i];
        if (e->type == 0) prefRemove(st, e->key);
        else prefPut(st, e->key, e->type, e->s, e->i, e->f, e->b);
        n++;
    }
    for (i = 0; i < ed->count; i++) prefEntryFree(&ed->ops[i]);
    ed->count = 0;
    ed->clear = 0;
    if (n) st->gen++;
    return n;
}

/* Editor.commit(): the values are merged at once and the file is written
 * before this returns, so true means a second process already reads them.
 * The store's save lock keeps the writer thread from putting an older
 * snapshot over this file while the commit is being written. */
static int edCommit(prefsEditor *ed) {
    prefsStore *st;
    prefSnap snap;
    int ok;
    if (!ed || !(st = ed->owner)) return 0;
    pthread_mutex_lock(&ed->lock);
    pthread_mutex_lock(&st->save);
    pthread_mutex_lock(&g_prefLock);
    /* Nothing staged: Android's commit also succeeds without touching the
     * card, and a game that saves defensively must not pay a write each time. */
    if (edMergeLocked(ed, st) == 0) {
        pthread_mutex_unlock(&g_prefLock);
        pthread_mutex_unlock(&st->save);
        pthread_mutex_unlock(&ed->lock);
        return 1;
    }
    ok = prefSnapTake(st, &snap);
    if (ok) st->dirty = 0; /* this write includes every value apply() merged so far */
    else st->dirty = 1;    /* nothing was written: keep it queued for the exit flush */
    pthread_mutex_unlock(&g_prefLock);
    /* This holds st->save across merge, snapshot and write, so no writer can
     * have put a newer map on the card: the snapshot cannot be stale here. */
    if (ok) ok = prefSnapWrite(&snap);
    prefSnapFree(&snap);
    pthread_mutex_unlock(&st->save);
    pthread_mutex_unlock(&ed->lock);
    return ok;
}

/* Editor.apply(): the values are merged at once, so the very next getter
 * reads them, and the file is handed to the writer thread. No disk write and
 * no fsync happens on this thread unless no writer can be started (or the run
 * is already exiting), when it writes here rather than losing the value. A
 * process killed outright loses a write still in the queue, as Android's
 * apply() does; commit() is the form that waits for the card. */
static void edApplyAsync(prefsEditor *ed) {
    prefsStore *st;
    prefSnap snap;
    int queued = 0, ok = 0;
    if (!ed || !(st = ed->owner)) return;
    pthread_mutex_lock(&ed->lock);
    pthread_mutex_lock(&g_prefLock);
    if (edMergeLocked(ed, st)) {
        st->dirty = 1;
        if (prefWriterStartLocked()) {
            pthread_cond_signal(&g_prefWake);
        } else {
            /* No writer to hand the file to (creation failed, or the run is
             * exiting): write it here. Take the copy under the map lock, then
             * release it before the store's file lock, which commit() and the
             * writer hold while they write: the order is always file lock then
             * map lock, never the reverse. */
            ok = prefSnapTake(st, &snap);
            queued = 1;
        }
    }
    pthread_mutex_unlock(&g_prefLock);
    if (queued && ok) {
        ok = prefWriteSnapshot(st, &snap);
        prefSnapFree(&snap);
    }
    if (queued) {
        pthread_mutex_lock(&g_prefLock);
        if (ok) st->dirty = 0; /* otherwise it stays queued for the exit flush */
        pthread_mutex_unlock(&g_prefLock);
    }
    pthread_mutex_unlock(&ed->lock);
}

IMPL(prefs_edit) {
    prefsStore *st = apak_jniPayload(c->self);
    ApakJObject *o;
    prefsEditor *ed;
    if (!st) return;
    o = apak_jniNewInstance("android/content/SharedPreferences$Editor");
    if (!o) return;
    ed = edState(o);
    if (ed) ed->owner = st; /* the registry keeps the store for the run */
    RETO(o); /* the JNI layer retains a returned object for the caller */
}

IMPL(prefs_listen) {
    (void)c;
            apak_jniLogOnce("prefs.listeners", "SharedPreferences change listeners are registered but never run: their "
                                         "onSharedPreferenceChanged callback objects are not scheduled by this runtime");
}

IMPL(ed_putString) {
    prefsEditor *ed = edChild(c->self);
    const char *key = ARGS(0);
    const char *v = ARGS(1);
    /* Android's commitToMemory removes a key whose value is null, so a null
     * put is a remove here too. */
    if (v) edPut(ed, key, PREF_STRING, v, 0, 0, 0);
    else if (key) edPut(ed, key, 0, NULL, 0, 0, 0);
    RETO(c->self);
}

IMPL(ed_putStringSet) {
    (void)c;
    apak_jniLogOnce("prefs.stringset", "SharedPreferences.Editor.putStringSet() is not stored: this runtime has no "
                                        "java.util.Set; getStringSet() answers the caller's default");
    RETO(c->self);
}

IMPL(ed_putInt) {
    edPut(edChild(c->self), ARGS(0), PREF_INT, NULL, c->args[1].i, 0, 0);
    RETO(c->self);
}

IMPL(ed_putLong) {
    edPut(edChild(c->self), ARGS(0), PREF_LONG, NULL, c->args[1].j, 0, 0);
    RETO(c->self);
}

IMPL(ed_putFloat) {
    edPut(edChild(c->self), ARGS(0), PREF_FLOAT, NULL, 0, c->args[1].f, 0);
    RETO(c->self);
}

IMPL(ed_putBoolean) {
    edPut(edChild(c->self), ARGS(0), PREF_BOOL, NULL, 0, 0, c->args[1].z);
    RETO(c->self);
}

IMPL(ed_remove) {
    prefsEditor *ed = edChild(c->self);
    const char *key = ARGS(0);
    if (ed && key) edPut(ed, key, 0, NULL, 0, 0, 0);
    RETO(c->self);
}

IMPL(ed_clear) {
    prefsEditor *ed = edChild(c->self);
    if (ed) {
        int i;
        /* Android's EditorImpl.clear() drops the puts staged before it, so a
         * later commit stores nothing from them. */
        pthread_mutex_lock(&ed->lock);
        for (i = 0; i < ed->count; i++) prefEntryFree(&ed->ops[i]);
        ed->count = 0;
        ed->clear = 1;
        pthread_mutex_unlock(&ed->lock);
    }
    RETO(c->self);
}

IMPL(ed_commit) {
    RETZ(edCommit((prefsEditor *)apak_jniPayload(c->self)));
}

IMPL(ed_apply) {
    edApplyAsync((prefsEditor *)apak_jniPayload(c->self));
}

IMPL(ctx_sharedPrefs) {
    const char *name = ARGS(0);
    prefsStore *st = prefStoreNamed(name);
    if (st) RETO(st->obj); /* the registry holds it; the caller gets its own ref */
}

/* ── java.util.HashSet, the first collection a Java startup reaches ── */
/* The interpreter gives Java code the framework classes it asks for. A
 * HashSet is small enough to be real instead of a phantom: ordered insertion
 * (iteration order is not part of HashSet's contract), duplicate detection by
 * string content or object identity, and the methods the usual Java loops use. */
typedef struct {
    ApakJObject **items;
    size_t count, cap;
} jset;

typedef struct {
    ApakJObject *set;
    size_t at;
} jsetIter;

static void jsetFree(void *p) {
    jset *s = p;
    size_t i;
    if (!s) return;
    for (i = 0; i < s->count; i++) apak_jniRelease(s->items[i]);
    free(s->items);
    free(s);
}

static jset *jsetOf(ApakJObject *o) {
    jset *s = apak_jniPayload(o);
    if (!s) {
        s = calloc(1, sizeof *s);
        if (s) apak_jniSetPayload(o, s, jsetFree);
    }
    return s;
}

static int jsetSame(ApakJObject *a, ApakJObject *b) {
    const char *ca, *cb;
    if (a == b) return 1;
    if (!a || !b) return 0;
    ca = apak_jniClassName(apak_jniClassOf(a));
    cb = apak_jniClassName(apak_jniClassOf(b));
    if (strcmp(ca, "java/lang/String") == 0 && strcmp(cb, "java/lang/String") == 0) {
        const char *sa = apak_jniStringUtf(a), *sb = apak_jniStringUtf(b);
        return sa && sb && strcmp(sa, sb) == 0;
    }
    /* Boxed values are objects with a `value` field; Java's HashSet compares
     * them by value, not identity. This is the common Integer case and the
     * other four boxed primitives the runtime already provides. */
    if (strcmp(ca, cb) == 0) {
        ApakJValue va = unbox(a), vb = unbox(b);
        if (strcmp(ca, "java/lang/Integer") == 0) return va.i == vb.i;
        if (strcmp(ca, "java/lang/Long") == 0) return va.j == vb.j;
        if (strcmp(ca, "java/lang/Boolean") == 0) return va.z == vb.z;
        if (strcmp(ca, "java/lang/Float") == 0) return va.f == vb.f;
        if (strcmp(ca, "java/lang/Double") == 0) return va.d == vb.d;
    }
    return 0;
}

static int jsetIndex(jset *s, ApakJObject *v) {
    size_t i;
    for (i = 0; i < s->count; i++)
        if (jsetSame(s->items[i], v)) return (int)i;
    return -1;
}

static int jsetReserve(jset *s, size_t want) {
    ApakJObject **grown;
    size_t cap;
    if (want <= s->cap) return 1;
    cap = s->cap ? s->cap * 2 : 8;
    while (cap < want) cap *= 2;
    grown = realloc(s->items, cap * sizeof *grown);
    if (!grown) return 0;
    s->items = grown;
    s->cap = cap;
    return 1;
}

IMPL(hashset_init) {
    (void)c;
    jsetOf(c->self);
}

IMPL(hashset_add) {
    jset *s = jsetOf(c->self);
    ApakJObject *v = ARG(0);
    int at = s ? jsetIndex(s, v) : -1;
    if (!s || at >= 0) {
        RETZ(0);
        return;
    }
    if (!jsetReserve(s, s->count + 1)) {
        RETZ(0);
        return;
    }
    s->items[s->count++] = apak_jniRetain(v);
    RETZ(1);
}

IMPL(hashset_contains) {
    jset *s = jsetOf(c->self);
    RETZ(s && jsetIndex(s, ARG(0)) >= 0);
}

IMPL(hashset_remove) {
    jset *s = jsetOf(c->self);
    int at = s ? jsetIndex(s, ARG(0)) : -1;
    if (at < 0) {
        RETZ(0);
        return;
    }
    apak_jniRelease(s->items[at]);
    memmove(&s->items[at], &s->items[at + 1], (s->count - (size_t)at - 1) * sizeof *s->items);
    s->count--;
    RETZ(1);
}

IMPL(hashset_clear) {
    jset *s = jsetOf(c->self);
    size_t i;
    if (!s) return;
    for (i = 0; i < s->count; i++) apak_jniRelease(s->items[i]);
    s->count = 0;
}

IMPL(hashset_size) {
    jset *s = jsetOf(c->self);
    RETI(s ? (int)s->count : 0);
}

IMPL(hashset_empty) {
    jset *s = jsetOf(c->self);
    RETZ(!s || s->count == 0);
}

static void jsetIterFree(void *p) {
    jsetIter *it = p;
    if (!it) return;
    if (it->set) apak_jniRelease(it->set);
    free(it);
}

IMPL(hashset_iterator) {
    ApakJObject *o = apak_jniNewInstance("java/util/HashSet$Iterator");
    jsetIter *it;
    if (!o) {
        RETO(NULL);
        return;
    }
    it = calloc(1, sizeof *it);
    if (!it) {
        apak_jniRelease(o);
        RETO(NULL);
        return;
    }
    it->set = apak_jniRetain(c->self);
    apak_jniSetPayload(o, it, jsetIterFree);
    RETO(o);
}

IMPL(hashset_next) {
    jsetIter *it = apak_jniPayload(c->self);
    jset *s = it && it->set ? jsetOf(it->set) : NULL;
    if (!s || it->at >= s->count) {
        apak_jniThrow(c->env, "java/util/NoSuchElementException", "HashSet iterator exhausted");
        RETO(NULL);
        return;
    }
    RETO(s->items[it->at++]);
}

IMPL(hashset_has_next) {
    jsetIter *it = apak_jniPayload(c->self);
    jset *s = it && it->set ? jsetOf(it->set) : NULL;
    RETZ(s && it->at < s->count);
}

#define M(n, s, f) { n, s, 0, f }
#define END { NULL, NULL, 0, NULL }

static const ApakJMethodDef kHashSet[] = {
    M("<init>", "()V", hashset_init), M("<init>", "(I)V", hashset_init),
    M("<init>", "(IF)V", hashset_init),
    M("add", "(Ljava/lang/Object;)Z", hashset_add),
    M("contains", "(Ljava/lang/Object;)Z", hashset_contains),
    M("remove", "(Ljava/lang/Object;)Z", hashset_remove),
    M("clear", "()V", hashset_clear), M("size", "()I", hashset_size),
    M("isEmpty", "()Z", hashset_empty), M("iterator", "()Ljava/util/Iterator;", hashset_iterator), END,
};
static const ApakJMethodDef kHashSetIterator[] = {
    M("hasNext", "()Z", hashset_has_next), M("next", "()Ljava/lang/Object;", hashset_next), END,
};

/* ── the class table ──────────────────────────────────────────────── */

#define S(n, s, f) { n, s, 1, f }
#define F(n, s) { n, s, 0 }
#define FEND { NULL, NULL, 0 }

static const ApakJMethodDef kObject[] = {
    M("<init>", "()V", obj_init), M("getClass", "()Ljava/lang/Class;", obj_getClass),
    M("hashCode", "()I", obj_hashCode), M("equals", "(Ljava/lang/Object;)Z", obj_equals),
    M("toString", "()Ljava/lang/String;", obj_toString), M("notify", "()V", obj_noop),
    M("notifyAll", "()V", obj_noop), M("wait", "()V", obj_wait), M("wait", "(J)V", obj_wait), END,
};
static const ApakJMethodDef kClass[] = {
    M("getName", "()Ljava/lang/String;", class_getName),
    M("getSimpleName", "()Ljava/lang/String;", class_getSimpleName),
    M("getCanonicalName", "()Ljava/lang/String;", class_getName),
    M("getClassLoader", "()Ljava/lang/ClassLoader;", class_getClassLoader),
    S("forName", "(Ljava/lang/String;)Ljava/lang/Class;", class_forName),
    S("forName", "(Ljava/lang/String;ZLjava/lang/ClassLoader;)Ljava/lang/Class;", class_forName),
    M("isInstance", "(Ljava/lang/Object;)Z", class_isInstance), M("isArray", "()Z", class_isArray),
    M("isInterface", "()Z", class_false), M("desiredAssertionStatus", "()Z", class_false),
    M("getSuperclass", "()Ljava/lang/Class;", class_getSuperclass), END,
};
static const ApakJMethodDef kLoader[] = {
    M("loadClass", "(Ljava/lang/String;)Ljava/lang/Class;", loader_loadClass),
    M("loadClass", "(Ljava/lang/String;Z)Ljava/lang/Class;", loader_loadClass),
    M("findClass", "(Ljava/lang/String;)Ljava/lang/Class;", loader_loadClass),
    S("getSystemClassLoader", "()Ljava/lang/ClassLoader;", loader_system),
    M("getParent", "()Ljava/lang/ClassLoader;", ret_null), END,
};
static const ApakJMethodDef kInMemoryDexLoader[] = {
    M("<init>", "(Ljava/nio/ByteBuffer;Ljava/lang/ClassLoader;)V", dexloader_ctor),
    M("<init>", "(Ljava/nio/ByteBuffer;)V", dexloader_ctor),
    M("loadClass", "(Ljava/lang/String;)Ljava/lang/Class;", dexloader_loadClass),
    M("loadClass", "(Ljava/lang/String;Z)Ljava/lang/Class;", dexloader_loadClass),
    M("findClass", "(Ljava/lang/String;)Ljava/lang/Class;", dexloader_loadClass), END,
};
static const ApakJMethodDef kDexFileClassLoader[] = {
    M("<init>", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/ClassLoader;)V", dexloader_ctor),
    M("<init>", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/ClassLoader;Z)V", dexloader_ctor),
    M("loadClass", "(Ljava/lang/String;)Ljava/lang/Class;", dexloader_loadClass),
    M("loadClass", "(Ljava/lang/String;Z)Ljava/lang/Class;", dexloader_loadClass),
    M("findClass", "(Ljava/lang/String;)Ljava/lang/Class;", dexloader_loadClass), END,
};
static const ApakJMethodDef kString[] = {
    M("<init>", "()V", str_initEmpty), M("<init>", "(Ljava/lang/String;)V", str_initStr),
    M("<init>", "([B)V", str_initBytes), M("<init>", "([BLjava/lang/String;)V", str_initBytesCs),
    M("<init>", "([BII)V", str_initBytesRange), M("<init>", "([BIILjava/lang/String;)V", str_initBytesRangeCs),
    M("<init>", "([C)V", str_initChars), M("<init>", "([CII)V", str_initCharsRange),
    M("length", "()I", str_length), M("isEmpty", "()Z", str_isEmpty), M("charAt", "(I)C", str_charAt),
    M("getBytes", "()[B", str_getBytes), M("getBytes", "(Ljava/lang/String;)[B", str_getBytesCs),
    M("equals", "(Ljava/lang/Object;)Z", str_equals), M("hashCode", "()I", str_hashCode),
    M("toString", "()Ljava/lang/String;", str_self), M("intern", "()Ljava/lang/String;", str_self),
    M("toLowerCase", "()Ljava/lang/String;", str_lower), M("toUpperCase", "()Ljava/lang/String;", str_upper),
    M("trim", "()Ljava/lang/String;", str_trim), M("indexOf", "(Ljava/lang/String;)I", str_indexOf),
    M("contains", "(Ljava/lang/CharSequence;)Z", str_contains),
    M("startsWith", "(Ljava/lang/String;)Z", str_startsWith), M("endsWith", "(Ljava/lang/String;)Z", str_endsWith),
    M("substring", "(I)Ljava/lang/String;", str_substring1),
    M("substring", "(II)Ljava/lang/String;", str_substring2),
    S("valueOf", "(I)Ljava/lang/String;", str_valueOfI), S("valueOf", "(J)Ljava/lang/String;", str_valueOfJ),
    S("valueOf", "(F)Ljava/lang/String;", str_valueOfF), S("valueOf", "(D)Ljava/lang/String;", str_valueOfD),
    S("valueOf", "(Z)Ljava/lang/String;", str_valueOfZ),
    S("valueOf", "(Ljava/lang/Object;)Ljava/lang/String;", str_valueOfObj), END,
};
static const ApakJMethodDef kThrowable[] = {
    M("<init>", "()V", thr_init), M("<init>", "(Ljava/lang/String;)V", thr_initMsg),
    M("<init>", "(Ljava/lang/String;Ljava/lang/Throwable;)V", thr_initMsgCause),
    M("<init>", "(Ljava/lang/Throwable;)V", thr_init), M("getMessage", "()Ljava/lang/String;", thr_getMessage),
    M("getLocalizedMessage", "()Ljava/lang/String;", thr_getMessage),
    M("toString", "()Ljava/lang/String;", thr_toString), M("printStackTrace", "()V", thr_print),
    M("getCause", "()Ljava/lang/Throwable;", ret_null),
    M("addSuppressed", "(Ljava/lang/Throwable;)V", obj_noop_v),
    M("getSuppressed", "()[Ljava/lang/Throwable;", thr_getSuppressed),
    M("getStackTrace", "()[Ljava/lang/StackTraceElement;", thr_stack), END,
};
static const ApakJFieldDef kValueI[] = { F("value", "I"), FEND };
static const ApakJFieldDef kValueJ[] = { F("value", "J"), FEND };
static const ApakJFieldDef kValueZ[] = { F("value", "Z"), FEND };
static const ApakJFieldDef kValueF[] = { F("value", "F"), FEND };
static const ApakJFieldDef kValueD[] = { F("value", "D"), FEND };
static const ApakJMethodDef kInteger[] = {
    S("valueOf", "(I)Ljava/lang/Integer;", int_valueOf), M("<init>", "(I)V", int_init),
    M("intValue", "()I", int_intValue), M("longValue", "()J", int_longValue),
    M("floatValue", "()F", int_floatValue), M("doubleValue", "()D", int_doubleValue),
    S("parseInt", "(Ljava/lang/String;)I", int_parse), S("parseInt", "(Ljava/lang/String;I)I", int_parseRadix),
    M("toString", "()Ljava/lang/String;", int_toString), S("toString", "(I)Ljava/lang/String;", str_valueOfI), END,
};
static const ApakJMethodDef kLong[] = {
    S("valueOf", "(J)Ljava/lang/Long;", long_valueOf), M("<init>", "(J)V", int_init),
    M("longValue", "()J", long_longValue), M("intValue", "()I", long_intValue),
    S("parseLong", "(Ljava/lang/String;)J", long_parse), S("toString", "(J)Ljava/lang/String;", str_valueOfJ), END,
};
static const ApakJMethodDef kBoolean[] = {
    S("valueOf", "(Z)Ljava/lang/Boolean;", bool_valueOf), M("<init>", "(Z)V", int_init),
    M("booleanValue", "()Z", bool_value), S("parseBoolean", "(Ljava/lang/String;)Z", bool_parse), END,
};
static const ApakJMethodDef kFloat[] = {
    S("valueOf", "(F)Ljava/lang/Float;", float_valueOf), M("<init>", "(F)V", int_init),
    M("floatValue", "()F", float_value), S("parseFloat", "(Ljava/lang/String;)F", float_parse), END,
};
static const ApakJMethodDef kDouble[] = {
    S("valueOf", "(D)Ljava/lang/Double;", double_valueOf), M("<init>", "(D)V", int_init),
    M("doubleValue", "()D", double_value), S("parseDouble", "(Ljava/lang/String;)D", double_parse), END,
};
static const ApakJMethodDef kThread[] = {
    S("currentThread", "()Ljava/lang/Thread;", thread_current), M("getName", "()Ljava/lang/String;", thread_getName),
    M("getId", "()J", thread_getId), M("setName", "(Ljava/lang/String;)V", thread_setName),
    M("getContextClassLoader", "()Ljava/lang/ClassLoader;", ctx_classLoader),
    M("setContextClassLoader", "(Ljava/lang/ClassLoader;)V", obj_noop_v),
    M("setPriority", "(I)V", obj_noop), M("setDaemon", "(Z)V", obj_noop), M("interrupt", "()V", obj_noop),
    M("isInterrupted", "()Z", class_false), S("sleep", "(J)V", thread_sleep), S("yield", "()V", thread_yield), END,
};
static const ApakJMethodDef kSystem[] = {
    S("currentTimeMillis", "()J", sys_millis), S("nanoTime", "()J", sys_nanos),
    S("getProperty", "(Ljava/lang/String;)Ljava/lang/String;", sys_getProperty),
    S("getProperty", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", sys_getPropertyDefault),
    S("loadLibrary", "(Ljava/lang/String;)V", sys_loadLibrary), S("load", "(Ljava/lang/String;)V", sys_loadLibrary),
    S("gc", "()V", obj_noop), S("exit", "(I)V", sys_exit),
    S("identityHashCode", "(Ljava/lang/Object;)I", sys_identityHash),
    S("arraycopy", "(Ljava/lang/Object;ILjava/lang/Object;II)V", sys_arraycopy), END,
};
static const ApakJMethodDef kRuntime[] = {
    S("getRuntime", "()Ljava/lang/Runtime;", rt_get), M("availableProcessors", "()I", rt_cpus),
    M("maxMemory", "()J", rt_max), M("totalMemory", "()J", rt_total), M("freeMemory", "()J", rt_free),
    M("gc", "()V", obj_noop), END,
};
static const ApakJMethodDef kLocale[] = {
    S("getDefault", "()Ljava/util/Locale;", loc_default), M("<init>", "(Ljava/lang/String;)V", loc_init1),
    M("<init>", "(Ljava/lang/String;Ljava/lang/String;)V", loc_init2),
    M("getLanguage", "()Ljava/lang/String;", loc_language), M("getCountry", "()Ljava/lang/String;", loc_country),
    M("toString", "()Ljava/lang/String;", loc_toString), M("toLanguageTag", "()Ljava/lang/String;", loc_tag),
    M("getDisplayLanguage", "()Ljava/lang/String;", loc_language), END,
};
static const ApakJMethodDef kFile[] = {
    M("<init>", "(Ljava/lang/String;)V", file_init), M("<init>", "(Ljava/io/File;Ljava/lang/String;)V", file_initParent),
    M("<init>", "(Ljava/lang/String;Ljava/lang/String;)V", file_initParentStr),
    M("getAbsolutePath", "()Ljava/lang/String;", file_path), M("getPath", "()Ljava/lang/String;", file_path),
    M("getCanonicalPath", "()Ljava/lang/String;", file_path), M("toString", "()Ljava/lang/String;", file_path),
    M("getAbsoluteFile", "()Ljava/io/File;", view_self), M("getName", "()Ljava/lang/String;", file_name),
    M("getParent", "()Ljava/lang/String;", file_parent), M("getParentFile", "()Ljava/io/File;", file_parentFile),
    M("exists", "()Z", file_exists), M("isDirectory", "()Z", file_isDir), M("isFile", "()Z", file_isFile),
    M("canRead", "()Z", file_exists), M("canWrite", "()Z", file_exists), M("length", "()J", file_length),
    M("mkdirs", "()Z", file_mkdirs), M("mkdir", "()Z", file_mkdirs), M("delete", "()Z", file_delete),
    M("list", "()[Ljava/lang/String;", file_list), M("getTotalSpace", "()J", file_total),
    M("getFreeSpace", "()J", file_free), M("getUsableSpace", "()J", file_usable), END,
};
static const ApakJMethodDef kBuffer[] = { M("capacity", "()I", buf_capacity), M("isDirect", "()Z", act_true), END };

static const ApakJMethodDef kSharedPreferences[] = {
    M("getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", prefs_getString),
    M("getStringSet", "(Ljava/lang/String;Ljava/util/Set;)Ljava/util/Set;", prefs_getStringSet),
    M("getInt", "(Ljava/lang/String;I)I", prefs_getInt), M("getLong", "(Ljava/lang/String;J)J", prefs_getLong),
    M("getFloat", "(Ljava/lang/String;F)F", prefs_getFloat),
    M("getBoolean", "(Ljava/lang/String;Z)Z", prefs_getBoolean),
    M("contains", "(Ljava/lang/String;)Z", prefs_contains),
    M("edit", "()Landroid/content/SharedPreferences$Editor;", prefs_edit),
    M("registerOnSharedPreferenceChangeListener",
      "(Landroid/content/SharedPreferences$OnSharedPreferenceChangeListener;)V", prefs_listen),
    M("unregisterOnSharedPreferenceChangeListener",
      "(Landroid/content/SharedPreferences$OnSharedPreferenceChangeListener;)V", prefs_listen), END,
};
static const ApakJMethodDef kPrefsEditor[] = {
    M("putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;", ed_putString),
    M("putStringSet", "(Ljava/lang/String;Ljava/util/Set;)Landroid/content/SharedPreferences$Editor;",
      ed_putStringSet),
    M("putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", ed_putInt),
    M("putLong", "(Ljava/lang/String;J)Landroid/content/SharedPreferences$Editor;", ed_putLong),
    M("putFloat", "(Ljava/lang/String;F)Landroid/content/SharedPreferences$Editor;", ed_putFloat),
    M("putBoolean", "(Ljava/lang/String;Z)Landroid/content/SharedPreferences$Editor;", ed_putBoolean),
    M("remove", "(Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;", ed_remove),
    M("clear", "()Landroid/content/SharedPreferences$Editor;", ed_clear),
    M("commit", "()Z", ed_commit), M("apply", "()V", ed_apply), END,
};
static const ApakJMethodDef kContext[] = {
    M("getFilesDir", "()Ljava/io/File;", ctx_filesDir), M("getCacheDir", "()Ljava/io/File;", ctx_cacheDir),
    M("getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", ctx_sharedPrefs),
    M("getCodeCacheDir", "()Ljava/io/File;", ctx_cacheDir), M("getNoBackupFilesDir", "()Ljava/io/File;", ctx_filesDir),
    M("getDataDir", "()Ljava/io/File;", ctx_dataDir), M("getObbDir", "()Ljava/io/File;", ctx_obbDir),
    M("getObbDirs", "()[Ljava/io/File;", ctx_obbDirs),
    M("getExternalFilesDir", "(Ljava/lang/String;)Ljava/io/File;", ctx_externalFilesDir),
    M("getExternalFilesDirs", "(Ljava/lang/String;)[Ljava/io/File;", ctx_externalFilesDirs),
    M("getExternalCacheDir", "()Ljava/io/File;", ctx_externalCacheDir),
    M("getDir", "(Ljava/lang/String;I)Ljava/io/File;", ctx_getDir),
    M("getDatabasePath", "(Ljava/lang/String;)Ljava/io/File;", ctx_databasePath),
    M("getPackageName", "()Ljava/lang/String;", ctx_packageName),
    M("getPackageManager", "()Landroid/content/pm/PackageManager;", ctx_packageManager),
    M("getPackageCodePath", "()Ljava/lang/String;", ctx_packageCodePath),
    M("getPackageResourcePath", "()Ljava/lang/String;", ctx_packageCodePath),
    M("getApplicationContext", "()Landroid/content/Context;", ctx_appContext),
    M("getApplicationInfo", "()Landroid/content/pm/ApplicationInfo;", ctx_appInfo),
    M("getAssets", "()Landroid/content/res/AssetManager;", ctx_assets),
    M("getResources", "()Landroid/content/res/Resources;", ctx_resources),
    M("getClassLoader", "()Ljava/lang/ClassLoader;", ctx_classLoader),
    M("getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", ctx_systemService),
    M("checkSelfPermission", "(Ljava/lang/String;)I", ctx_checkPermission),
    M("checkCallingOrSelfPermission", "(Ljava/lang/String;)I", ctx_checkPermission),
    M("startActivity", "(Landroid/content/Intent;)V", ctx_startActivity), END,
};
/* The service names a Context carries. An app that asks for
 * Context.CONNECTIVITY_SERVICE reads THIS field and passes it on, so the
 * field must hold the name getSystemService knows (defined by defineServices). */
static const ApakJFieldDef kContextFields[] = {
    { "INPUT_METHOD_SERVICE", "Ljava/lang/String;", 1 }, { "WINDOW_SERVICE", "Ljava/lang/String;", 1 },
    { "LAYOUT_INFLATER_SERVICE", "Ljava/lang/String;", 1 }, { "ACTIVITY_SERVICE", "Ljava/lang/String;", 1 },
    { "POWER_SERVICE", "Ljava/lang/String;", 1 }, { "ALARM_SERVICE", "Ljava/lang/String;", 1 },
    { "NOTIFICATION_SERVICE", "Ljava/lang/String;", 1 }, { "KEYGUARD_SERVICE", "Ljava/lang/String;", 1 },
    { "LOCATION_SERVICE", "Ljava/lang/String;", 1 }, { "SEARCH_SERVICE", "Ljava/lang/String;", 1 },
    { "VIBRATOR_SERVICE", "Ljava/lang/String;", 1 }, { "CONNECTIVITY_SERVICE", "Ljava/lang/String;", 1 },
    { "WIFI_SERVICE", "Ljava/lang/String;", 1 }, { "TELEPHONY_SERVICE", "Ljava/lang/String;", 1 },
    { "AUDIO_SERVICE", "Ljava/lang/String;", 1 }, { "CLIPBOARD_SERVICE", "Ljava/lang/String;", 1 },
    { "BATTERY_SERVICE", "Ljava/lang/String;", 1 }, { "SENSOR_SERVICE", "Ljava/lang/String;", 1 },
    { "BLUETOOTH_SERVICE", "Ljava/lang/String;", 1 }, { "CAMERA_SERVICE", "Ljava/lang/String;", 1 },
    { "DOWNLOAD_SERVICE", "Ljava/lang/String;", 1 }, { "JOB_SCHEDULER_SERVICE", "Ljava/lang/String;", 1 },
    { "USB_SERVICE", "Ljava/lang/String;", 1 }, { "WALLPAPER_SERVICE", "Ljava/lang/String;", 1 },
    { "ACCOUNT_SERVICE", "Ljava/lang/String;", 1 }, { "APPWIDGET_SERVICE", "Ljava/lang/String;", 1 },
    { "DISPLAY_SERVICE", "Ljava/lang/String;", 1 }, { "NETWORK_STATS_SERVICE", "Ljava/lang/String;", 1 },
    { "MEDIA_ROUTER_SERVICE", "Ljava/lang/String;", 1 }, { "NFC_SERVICE", "Ljava/lang/String;", 1 },
    /* The mode Context.getSharedPreferences takes: MODE_PRIVATE is what
     * every app passes; the deprecated/advanced ones are declared so a
     * lookup reads the platform's numbers instead of a phantom. */
    { "MODE_PRIVATE", "I", 1 }, { "MODE_WORLD_READABLE", "I", 1 }, { "MODE_WORLD_WRITEABLE", "I", 1 },
    { "MODE_MULTI_PROCESS", "I", 1 }, { "MODE_APPEND", "I", 1 },
    { "MODE_ENABLE_WRITE_AHEAD_LOGGING", "I", 1 }, { "MODE_NO_LOCALIZED_COLLATORS", "I", 1 }, FEND,
};
static const ApakJMethodDef kInputMethodManager[] = {
    M("showSoftInput", "(Landroid/view/View;I)Z", act_false),
    M("hideSoftInputFromWindow", "(Landroid/os/IBinder;I)Z", act_false), END,
};
static const ApakJMethodDef kAudioTrack[] = {
    S("getMinBufferSize", "(III)I", audio_minOutputBuffer), END,
};
static const ApakJMethodDef kAudioRecord[] = {
    S("getMinBufferSize", "(III)I", audio_noInputBuffer), END,
};
static const ApakJMethodDef kActivity[] = {
    M("onCreate", "(Landroid/os/Bundle;)V", obj_noop),
    M("getWindow", "()Landroid/view/Window;", act_window),
    M("getWindowManager", "()Landroid/view/WindowManager;", act_windowManager), M("finish", "()V", act_finish),
    M("finishAffinity", "()V", act_finish), M("finishAndRemoveTask", "()V", act_finish),
    M("isFinishing", "()Z", act_false), M("isDestroyed", "()Z", act_false), M("hasWindowFocus", "()Z", act_true),
    M("getIntent", "()Landroid/content/Intent;", act_intent), M("setIntent", "(Landroid/content/Intent;)V", obj_noop),
    M("setRequestedOrientation", "(I)V", obj_noop), M("getRequestedOrientation", "()I", act_orientation),
    M("runOnUiThread", "(Ljava/lang/Runnable;)V", act_runOnUiThread),
    M("getApplication", "()Landroid/app/Application;", ctx_application),
    M("getPackageManager", "()Landroid/content/pm/PackageManager;", ctx_packageManager),
    M("moveTaskToBack", "(Z)Z", act_true), END,
};
static const ApakJMethodDef kPackageManager[] = {
    M("getPackageInfo", "(Ljava/lang/String;I)Landroid/content/pm/PackageInfo;", pm_getPackageInfo),
    M("getApplicationInfo", "(Ljava/lang/String;I)Landroid/content/pm/ApplicationInfo;", pm_getApplicationInfo),
    M("getInstallerPackageName", "(Ljava/lang/String;)Ljava/lang/String;", pm_nullString),
    M("hasSystemFeature", "(Ljava/lang/String;)Z", pm_false), END,
};
static const ApakJFieldDef kPackageInfoFields[] = {
    F("packageName", "Ljava/lang/String;"), F("versionName", "Ljava/lang/String;"), F("versionCode", "I"),
    F("applicationInfo", "Landroid/content/pm/ApplicationInfo;"), FEND,
};
static const ApakJFieldDef kAppInfoFields[] = {
    F("sourceDir", "Ljava/lang/String;"), F("publicSourceDir", "Ljava/lang/String;"),
    F("nativeLibraryDir", "Ljava/lang/String;"), F("dataDir", "Ljava/lang/String;"),
    F("packageName", "Ljava/lang/String;"), F("targetSdkVersion", "I"), F("minSdkVersion", "I"), F("flags", "I"),
    FEND,
};
static const ApakJMethodDef kActivityManager[] = {
    M("getMemoryInfo", "(Landroid/app/ActivityManager$MemoryInfo;)V", am_memoryInfo),
    M("getMemoryClass", "()I", am_memoryClass), M("getLargeMemoryClass", "()I", am_largeMemoryClass),
    M("isLowRamDevice", "()Z", am_isLowRam), END,
};
static const ApakJFieldDef kMemoryInfoFields[] = {
    F("availMem", "J"), F("totalMem", "J"), F("threshold", "J"), F("lowMemory", "Z"), FEND,
};
static const ApakJMethodDef kAudioManager[] = {
    M("getProperty", "(Ljava/lang/String;)Ljava/lang/String;", audio_property),
    M("getStreamVolume", "(I)I", audio_volume), M("getStreamMaxVolume", "(I)I", audio_maxVolume),
    M("getDevices", "(I)[Landroid/media/AudioDeviceInfo;", audio_devices), END,
};
static const ApakJMethodDef kAudioDeviceInfo[] = {
    M("getId", "()I", adev_id), M("getType", "()I", adev_type), M("isSink", "()Z", adev_sink),
    M("isSource", "()Z", adev_source), M("isRemovable", "()Z", act_false),
    M("getProductName", "()Ljava/lang/CharSequence;", adev_product),
    M("getAddress", "()Ljava/lang/String;", adev_address),
    M("getSampleRates", "()[I", adev_rates), M("getChannelCounts", "()[I", adev_channels),
    M("getChannelMasks", "()[I", adev_masks), M("getChannelIndexMasks", "()[I", adev_indexMasks),
    M("getEncodings", "()[I", adev_encodings), END,
};

static const ApakJMethodDef kAssets[] = {
    M("list", "(Ljava/lang/String;)[Ljava/lang/String;", assets_list), M("close", "()V", obj_noop), END,
};
static const ApakJMethodDef kResources[] = {
    M("getConfiguration", "()Landroid/content/res/Configuration;", res_configuration),
    M("getDisplayMetrics", "()Landroid/util/DisplayMetrics;", res_metrics),
    M("getIdentifier", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)I", res_identifier), END,
};
static const ApakJMethodDef kConfiguration[] = { M("<init>", "()V", cfg_init), END };
static const ApakJFieldDef kConfigurationFields[] = {
    F("orientation", "I"), F("touchscreen", "I"), F("keyboard", "I"), F("keyboardHidden", "I"),
    F("hardKeyboardHidden", "I"), F("navigation", "I"), F("navigationHidden", "I"), F("screenLayout", "I"),
    F("uiMode", "I"), F("densityDpi", "I"), F("screenWidthDp", "I"), F("screenHeightDp", "I"),
    F("smallestScreenWidthDp", "I"), F("fontScale", "F"), F("mcc", "I"), F("mnc", "I"), F("colorMode", "I"),
    F("fontWeightAdjustment", "I"), F("locale", "Ljava/util/Locale;"), FEND,
};
static const ApakJMethodDef kMetrics[] = { M("<init>", "()V", dm_init), M("setToDefaults", "()V", dm_setToDefaults), END };
static const ApakJFieldDef kMetricsFields[] = {
    F("widthPixels", "I"), F("heightPixels", "I"), F("densityDpi", "I"), F("density", "F"),
    F("scaledDensity", "F"), F("xdpi", "F"), F("ydpi", "F"), FEND,
};
static const ApakJMethodDef kWindowManager[] = { M("getDefaultDisplay", "()Landroid/view/Display;", wm_display), END };
static const ApakJMethodDef kDisplay[] = {
    M("getWidth", "()I", disp_width), M("getHeight", "()I", disp_height), M("getRotation", "()I", disp_zero),
    M("getOrientation", "()I", disp_zero), M("getDisplayId", "()I", disp_zero),
    M("getRefreshRate", "()F", disp_refresh), M("getName", "()Ljava/lang/String;", disp_name),
    M("getMetrics", "(Landroid/util/DisplayMetrics;)V", disp_metrics),
    M("getRealMetrics", "(Landroid/util/DisplayMetrics;)V", disp_metrics),
    M("getSize", "(Landroid/graphics/Point;)V", disp_size), M("getRealSize", "(Landroid/graphics/Point;)V", disp_size),
    M("getSupportedRefreshRates", "()[F", disp_rates), END,
};
static const ApakJMethodDef kPoint[] = { M("<init>", "()V", obj_noop), M("<init>", "(II)V", point_init2), END };
static const ApakJFieldDef kPointFields[] = { F("x", "I"), F("y", "I"), FEND };
static const ApakJMethodDef kRect[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(IIII)V", rect_init4), M("width", "()I", rect_width),
    M("height", "()I", rect_height), END,
};
static const ApakJFieldDef kRectFields[] = { F("left", "I"), F("top", "I"), F("right", "I"), F("bottom", "I"), FEND };
static const ApakJMethodDef kWindow[] = {
    M("getDecorView", "()Landroid/view/View;", window_view), M("addFlags", "(I)V", obj_noop),
    M("clearFlags", "(I)V", obj_noop), M("setFlags", "(II)V", obj_noop), M("setSoftInputMode", "(I)V", obj_noop),
    END,
};
static const ApakJMethodDef kView[] = {
    M("setSystemUiVisibility", "(I)V", obj_noop), M("getSystemUiVisibility", "()I", disp_zero),
    M("getWidth", "()I", view_width), M("getHeight", "()I", view_height),
    M("getRootView", "()Landroid/view/View;", view_self), M("requestFocus", "()Z", act_true),
    M("getContext", "()Landroid/content/Context;", view_context), M("post", "(Ljava/lang/Runnable;)Z", view_post),
    M("setKeepScreenOn", "(Z)V", obj_noop), M("getWindowToken", "()Landroid/os/IBinder;", ret_null), END,
};
static const ApakJMethodDef kIntent[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(Ljava/lang/String;)V", obj_noop),
    M("<init>", "(Ljava/lang/String;Landroid/net/Uri;)V", obj_noop),
    M("getAction", "()Ljava/lang/String;", intent_action),
    M("getStringExtra", "(Ljava/lang/String;)Ljava/lang/String;", ret_null),
    M("getIntExtra", "(Ljava/lang/String;I)I", intent_intDefault),
    M("getBooleanExtra", "(Ljava/lang/String;Z)Z", intent_boolDefault),
    M("getLongExtra", "(Ljava/lang/String;J)J", intent_longDefault),
    M("hasExtra", "(Ljava/lang/String;)Z", act_false), M("getData", "()Landroid/net/Uri;", ret_null),
    M("getDataString", "()Ljava/lang/String;", ret_null), M("getExtras", "()Landroid/os/Bundle;", ret_null), END,
};
static const ApakJMethodDef kUri[] = {
    S("parse", "(Ljava/lang/String;)Landroid/net/Uri;", uri_parse), M("toString", "()Ljava/lang/String;", uri_toString),
    END,
};
static const ApakJMethodDef kProcess[] = {
    S("myPid", "()I", proc_pid), S("myTid", "()I", proc_tid), S("setThreadPriority", "(I)V", obj_noop),
    S("setThreadPriority", "(II)V", obj_noop), END,
};
static const ApakJMethodDef kClock[] = {
    S("uptimeMillis", "()J", clock_uptime), S("elapsedRealtime", "()J", clock_elapsed),
    S("elapsedRealtimeNanos", "()J", clock_elapsedNanos), S("sleep", "(J)V", thread_sleep), END,
};
static const ApakJMethodDef kLog[] = {
    S("v", "(Ljava/lang/String;Ljava/lang/String;)I", log_v), S("d", "(Ljava/lang/String;Ljava/lang/String;)I", log_d),
    S("i", "(Ljava/lang/String;Ljava/lang/String;)I", log_i), S("w", "(Ljava/lang/String;Ljava/lang/String;)I", log_w),
    S("e", "(Ljava/lang/String;Ljava/lang/String;)I", log_e), END,
};
static const ApakJMethodDef kInputEvent[] = {
    M("getDeviceId", "()I", key_device), M("getSource", "()I", key_source), M("getEventTime", "()J", key_eventTime),
    END,
};
static const ApakJMethodDef kKeyEvent[] = {
    M("<init>", "(II)V", key_init), M("getAction", "()I", key_action), M("getKeyCode", "()I", key_code),
    M("getRepeatCount", "()I", key_repeat), M("getMetaState", "()I", key_meta), M("getModifiers", "()I", key_meta),
    M("getFlags", "()I", key_flags), M("getDeviceId", "()I", key_device), M("getSource", "()I", key_source),
    M("getScanCode", "()I", key_scan), M("getEventTime", "()J", key_eventTime), M("getDownTime", "()J", key_downTime),
    M("getUnicodeChar", "()I", key_unicode), M("getUnicodeChar", "(I)I", key_unicode),
    M("isShiftPressed", "()Z", key_false), M("isAltPressed", "()Z", key_false), M("isCtrlPressed", "()Z", key_false),
    M("isSystem", "()Z", key_false), M("getCharacters", "()Ljava/lang/String;", ret_null), END,
};
static const ApakJMethodDef kMotionEvent[] = {
    M("getAction", "()I", mot_action), M("getActionMasked", "()I", mot_actionMasked),
    M("getActionIndex", "()I", mot_actionIndex), M("getPointerCount", "()I", mot_one),
    M("getPointerId", "(I)I", mot_pointerId), M("getToolType", "(I)I", mot_toolType), M("getX", "()F", mot_x),
    M("getY", "()F", mot_y), M("getX", "(I)F", mot_x), M("getY", "(I)F", mot_y), M("getRawX", "()F", mot_x),
    M("getRawY", "()F", mot_y), M("getRawX", "(I)F", mot_x), M("getRawY", "(I)F", mot_y),
    M("getAxisValue", "(I)F", mot_axis1), M("getAxisValue", "(II)F", mot_axis2), M("getHistorySize", "()I", mot_zeroI),
    M("getHistoricalAxisValue", "(III)F", mot_zeroF), M("getHistoricalEventTime", "(I)J", mot_eventTime),
    M("getDeviceId", "()I", mot_device), M("getSource", "()I", mot_source), M("getEventTime", "()J", mot_eventTime),
    M("getDownTime", "()J", mot_downTime), M("getFlags", "()I", mot_flags), M("getMetaState", "()I", mot_meta),
    M("getButtonState", "()I", mot_buttons), M("getActionButton", "()I", mot_zeroI),
    M("getClassification", "()I", mot_zeroI), M("getEdgeFlags", "()I", mot_zeroI),
    M("getXPrecision", "()F", mot_oneF), M("getYPrecision", "()F", mot_oneF), M("getPressure", "(I)F", mot_oneF),
    M("getSize", "(I)F", mot_zeroF), M("getTouchMajor", "(I)F", mot_zeroF), M("getTouchMinor", "(I)F", mot_zeroF),
    M("getToolMajor", "(I)F", mot_zeroF), M("getToolMinor", "(I)F", mot_zeroF),
    M("getOrientation", "(I)F", mot_zeroF), END,
};
static const ApakJMethodDef kInputDevice[] = {
    S("getDevice", "(I)Landroid/view/InputDevice;", dev_get), S("getDeviceIds", "()[I", dev_ids),
    M("getId", "()I", dev_id), M("getName", "()Ljava/lang/String;", dev_name),
    M("getDescriptor", "()Ljava/lang/String;", dev_descriptor), M("getSources", "()I", dev_sources),
    M("supportsSource", "(I)Z", dev_supports), M("getVendorId", "()I", dev_zero), M("getProductId", "()I", dev_zero),
    M("isVirtual", "()Z", dev_false), M("isExternal", "()Z", dev_false), M("getKeyboardType", "()I", dev_kbdType),
    M("getControllerNumber", "()I", dev_controller),
    M("getKeyCharacterMap", "()Landroid/view/KeyCharacterMap;", dev_keyMap),
    M("getMotionRange", "(I)Landroid/view/InputDevice$MotionRange;", dev_range),
    M("getMotionRange", "(II)Landroid/view/InputDevice$MotionRange;", dev_range), END,
};
static const ApakJFieldDef kInputDeviceFields[] = { F("mId", "I"), FEND };
static const ApakJMethodDef kKeyCharacterMap[] = {
    M("get", "(II)I", dev_zero), S("getDeadChar", "(II)I", dev_zero),
    M("getKeyboardType", "()I", dev_kbdType), END,
};
static const ApakJMethodDef kMotionRange[] = {
    M("getAxis", "()I", range_axis), M("getMin", "()F", range_min), M("getMax", "()F", range_max),
    M("getFlat", "()F", range_flat), M("getFuzz", "()F", range_fuzz), M("getRange", "()F", range_range),
    M("getResolution", "()F", range_fuzz), M("getSource", "()I", range_source), END,
};
static const ApakJFieldDef kMotionRangeFields[] = { F("mAxis", "I"), FEND };
static const ApakJMethodDef kSurface[] = { M("isValid", "()Z", surface_valid), M("release", "()V", obj_noop), END };

/* android.os.Build: static fields only, filled in by defineBuild(). */
#define SF(n, s) { n, s, 1 }
static const ApakJFieldDef kBuildFields[] = {
    SF("MANUFACTURER", "Ljava/lang/String;"), SF("BRAND", "Ljava/lang/String;"), SF("MODEL", "Ljava/lang/String;"),
    SF("DEVICE", "Ljava/lang/String;"), SF("PRODUCT", "Ljava/lang/String;"), SF("BOARD", "Ljava/lang/String;"),
    SF("HARDWARE", "Ljava/lang/String;"), SF("FINGERPRINT", "Ljava/lang/String;"), SF("ID", "Ljava/lang/String;"),
    SF("DISPLAY", "Ljava/lang/String;"), SF("TAGS", "Ljava/lang/String;"), SF("TYPE", "Ljava/lang/String;"),
    SF("SERIAL", "Ljava/lang/String;"), SF("CPU_ABI", "Ljava/lang/String;"), SF("CPU_ABI2", "Ljava/lang/String;"),
    SF("SUPPORTED_ABIS", "[Ljava/lang/String;"), SF("SUPPORTED_64_BIT_ABIS", "[Ljava/lang/String;"),
    SF("SUPPORTED_32_BIT_ABIS", "[Ljava/lang/String;"), FEND,
};
static const ApakJFieldDef kBuildVersionFields[] = {
    SF("SDK_INT", "I"), SF("RELEASE", "Ljava/lang/String;"), SF("SDK", "Ljava/lang/String;"),
    SF("CODENAME", "Ljava/lang/String;"), SF("INCREMENTAL", "Ljava/lang/String;"), FEND,
};
/* AudioDeviceInfo's type constants: an app that compares getType() against
 * one of these has to read the same numbers the objects report. */
static const ApakJFieldDef kAudioDeviceInfoFields[] = {
    SF("TYPE_UNKNOWN", "I"), SF("TYPE_BUILTIN_EARPIECE", "I"), SF("TYPE_BUILTIN_SPEAKER", "I"),
    SF("TYPE_BUILTIN_MIC", "I"),
    F("mId", "I"), F("mType", "I"), /* what each device object carries */
    FEND,
};

/* The services (jnibase.c's service section): what an app gets back from
 * getSystemService, and Environment's folders and media state. */
static const ApakJMethodDef kConnectivityManager[] = {
    M("getActiveNetworkInfo", "()Landroid/net/NetworkInfo;", net_activeInfo),
    M("getNetworkInfo", "(I)Landroid/net/NetworkInfo;", net_activeInfo),
    M("getBackgroundDataSetting", "()Z", act_true), M("isActiveNetworkMetered", "()Z", act_false), END,
};
static const ApakJMethodDef kNetworkInfo[] = {
    M("isConnected", "()Z", net_connected), M("isAvailable", "()Z", net_connected),
    M("isConnectedOrConnecting", "()Z", net_connected),
    M("isFailover", "()Z", act_false), M("isRoaming", "()Z", act_false),
    M("getType", "()I", net_type), M("getTypeName", "()Ljava/lang/String;", net_typeName),
    M("getSubtype", "()I", net_zeroI), M("getSubtypeName", "()Ljava/lang/String;", net_empty), END,
};
static const ApakJMethodDef kPowerManager[] = {
    M("isScreenOn", "()Z", act_true), M("isInteractive", "()Z", act_true),
    M("isDeviceIdleMode", "()Z", act_false), M("isPowerSaveMode", "()Z", act_false),
    M("isIgnoringBatteryOptimizations", "(Ljava/lang/String;)Z", act_true),
    M("newWakeLock", "(ILjava/lang/String;)Landroid/os/PowerManager$WakeLock;", power_wakeLock),
    M("goToSleep", "(J)V", power_goToSleep), M("reboot", "(Ljava/lang/String;)V", power_reboot), END,
};
static const ApakJMethodDef kWakeLock[] = {
    M("acquire", "()V", wakelock_acquire), M("acquire", "(J)V", wakelock_acquire),
    M("release", "()V", obj_noop), M("setReferenceCounted", "(Z)V", obj_noop),
    M("isHeld", "()Z", act_false), M("setWorkSource", "(Landroid/os/WorkSource;)V", obj_noop), END,
};
static const ApakJMethodDef kVibrator[] = {
    M("hasVibrator", "()Z", vib_has), M("hasAmplitudeControl", "()Z", act_false),
    M("vibrate", "()V", vib_vibrate), M("vibrate", "(J)V", vib_vibrate), M("vibrate", "([JI)V", vib_vibrate),
    M("vibrate", "(Landroid/os/VibrationEffect;)V", vib_vibrate), M("cancel", "()V", obj_noop), END,
};
static const ApakJMethodDef kBatteryManager[] = {
    M("getIntProperty", "(I)I", battery_intProperty), M("isCharging", "()Z", battery_isCharging), END,
};
static const ApakJFieldDef kBatteryFields[] = {
    SF("BATTERY_PROPERTY_CHARGE_COUNTER", "I"), SF("BATTERY_PROPERTY_CURRENT_NOW", "I"),
    SF("BATTERY_PROPERTY_CURRENT_AVERAGE", "I"), SF("BATTERY_PROPERTY_CAPACITY", "I"),
    SF("BATTERY_PROPERTY_ENERGY_COUNTER", "I"), SF("BATTERY_STATUS_UNKNOWN", "I"),
    SF("BATTERY_STATUS_CHARGING", "I"), SF("BATTERY_STATUS_DISCHARGING", "I"),
    SF("BATTERY_STATUS_NOT_CHARGING", "I"), SF("BATTERY_STATUS_FULL", "I"), FEND,
};
static const ApakJMethodDef kDisplayManager[] = {
    M("getDisplay", "(I)Landroid/view/Display;", displaymgr_display),
    M("getDisplays", "()[Landroid/view/Display;", displaymgr_displays), END,
};
static const ApakJMethodDef kSoundPool[] = {
    M("<init>", "()V", snd_init), M("<init>", "(III)V", snd_init),
    M("load", "(Ljava/lang/String;I)I", snd_load),
    M("load", "(Landroid/content/Context;II)I", snd_loadResource),
    M("load", "(Landroid/content/Context;Landroid/net/Uri;I)I", snd_loadResource),
    M("play", "(IFFIIF)I", snd_play),
    M("stop", "(I)V", snd_stop), M("pause", "(I)V", snd_pause), M("resume", "(I)V", snd_resume),
    M("autoPause", "()V", obj_noop), M("autoResume", "()V", obj_noop),
    M("setVolume", "(IFF)V", snd_setVolume), M("setLoop", "(II)V", snd_setLoop),
    M("setPriority", "(II)V", obj_noop), M("setRate", "(IF)V", snd_setRate),
    M("unload", "(I)Z", snd_unload), M("release", "()V", snd_release),
    M("setOnLoadCompleteListener", "(Landroid/media/SoundPool$OnLoadCompleteListener;)V", snd_listener), END,
};
static const ApakJMethodDef kMediaPlayer[] = {
    M("<init>", "()V", mp_ctor), M("<init>", "(Landroid/content/Context;)V", mp_ctor),
    M("setDataSource", "(Ljava/lang/String;)V", mp_setDataSource),
    M("setDataSource", "(Landroid/content/Context;Landroid/net/Uri;)V", mp_setDataSourceUri),
    M("setDataSource", "(Ljava/io/FileDescriptor;)V", mp_setDataSourceFd),
    M("prepare", "()V", mp_prepare), M("prepareAsync", "()V", mp_prepare),
    M("start", "()V", mp_start), M("pause", "()V", mp_pause), M("stop", "()V", mp_stop),
    M("reset", "()V", mp_reset), M("release", "()V", mp_release), M("seekTo", "(I)V", mp_seekTo),
    M("isPlaying", "()Z", mp_isPlaying), M("getDuration", "()I", mp_duration),
    M("getCurrentPosition", "()I", mp_position),
    M("setLooping", "(Z)V", mp_setLooping), M("setVolume", "(FF)V", mp_setVolume),
    M("setAudioStreamType", "(I)V", obj_noop),
    M("setAudioAttributes", "(Landroid/media/AudioAttributes;)V", obj_noop),
    M("getAudioSessionId", "()I", ret_zeroI),
    M("setOnPreparedListener", "(Landroid/media/MediaPlayer$OnPreparedListener;)V", obj_noop),
    M("setOnCompletionListener", "(Landroid/media/MediaPlayer$OnCompletionListener;)V", obj_noop),
    M("setOnErrorListener", "(Landroid/media/MediaPlayer$OnErrorListener;)V", obj_noop),
    M("setOnInfoListener", "(Landroid/media/MediaPlayer$OnInfoListener;)V", obj_noop),
    M("setOnBufferingUpdateListener", "(Landroid/media/MediaPlayer$OnBufferingUpdateListener;)V", obj_noop), END,
};
static const ApakJMethodDef kEnvironment[] = {
    S("getExternalStorageDirectory", "()Ljava/io/File;", env_externalDir),
    S("getExternalStorageState", "()Ljava/lang/String;", env_mounted),
    S("getExternalStorageState", "(Ljava/io/File;)Ljava/lang/String;", env_mounted),
    S("getExternalStoragePublicDirectory", "(Ljava/lang/String;)Ljava/io/File;", env_publicDir),
    S("getDataDirectory", "()Ljava/io/File;", env_dataDir),
    S("getDownloadCacheDirectory", "()Ljava/io/File;", env_cacheDir),
    S("getRootDirectory", "()Ljava/io/File;", env_rootDir),
    S("isExternalStorageEmulated", "()Z", act_true), S("isExternalStorageRemovable", "()Z", act_false), END,
};
static const ApakJFieldDef kEnvironmentFields[] = {
    SF("MEDIA_MOUNTED", "Ljava/lang/String;"), SF("MEDIA_MOUNTED_READ_ONLY", "Ljava/lang/String;"),
    SF("MEDIA_UNMOUNTED", "Ljava/lang/String;"), SF("MEDIA_REMOVED", "Ljava/lang/String;"),
    SF("DIRECTORY_MUSIC", "Ljava/lang/String;"), SF("DIRECTORY_PODCASTS", "Ljava/lang/String;"),
    SF("DIRECTORY_RINGTONES", "Ljava/lang/String;"), SF("DIRECTORY_ALARMS", "Ljava/lang/String;"),
    SF("DIRECTORY_NOTIFICATIONS", "Ljava/lang/String;"), SF("DIRECTORY_PICTURES", "Ljava/lang/String;"),
    SF("DIRECTORY_MOVIES", "Ljava/lang/String;"), SF("DIRECTORY_DOWNLOADS", "Ljava/lang/String;"),
    SF("DIRECTORY_DCIM", "Ljava/lang/String;"), SF("DIRECTORY_DOCUMENTS", "Ljava/lang/String;"),
    SF("DIRECTORY_SCREENSHOTS", "Ljava/lang/String;"), SF("DIRECTORY_AUDIOBOOKS", "Ljava/lang/String;"), FEND,
};

static const ApakJClassDef kBase[] = {
    { "java/lang/Object", NULL, kObject, NULL },
    { "java/lang/Class", "java/lang/Object", kClass, NULL },
    { "java/lang/ClassLoader", "java/lang/Object", kLoader, NULL },
    { "dalvik/system/BaseDexClassLoader", "java/lang/ClassLoader", NULL, NULL },
    { "dalvik/system/InMemoryDexClassLoader", "dalvik/system/BaseDexClassLoader", kInMemoryDexLoader, NULL },
    { "dalvik/system/DexClassLoader", "dalvik/system/BaseDexClassLoader", kDexFileClassLoader, NULL },
    { "java/lang/String", "java/lang/Object", kString, NULL },
    { "java/lang/Throwable", "java/lang/Object", kThrowable, NULL },
    { "java/lang/Exception", "java/lang/Throwable", NULL, NULL },
    { "java/lang/Error", "java/lang/Throwable", NULL, NULL },
    { "java/lang/RuntimeException", "java/lang/Exception", NULL, NULL },
    { "java/lang/IllegalArgumentException", "java/lang/RuntimeException", NULL, NULL },
    { "java/lang/NumberFormatException", "java/lang/IllegalArgumentException", NULL, NULL },
    { "java/lang/IllegalStateException", "java/lang/RuntimeException", NULL, NULL },
    { "java/util/NoSuchElementException", "java/lang/RuntimeException", NULL, NULL },
    { "java/lang/NullPointerException", "java/lang/RuntimeException", NULL, NULL },
    { "java/lang/UnsupportedOperationException", "java/lang/RuntimeException", NULL, NULL },
    { "java/lang/IndexOutOfBoundsException", "java/lang/RuntimeException", NULL, NULL },
    { "java/lang/ArrayIndexOutOfBoundsException", "java/lang/IndexOutOfBoundsException", NULL, NULL },
    { "java/lang/StringIndexOutOfBoundsException", "java/lang/IndexOutOfBoundsException", NULL, NULL },
    { "java/lang/NegativeArraySizeException", "java/lang/RuntimeException", NULL, NULL },
    { "java/lang/ClassCastException", "java/lang/RuntimeException", NULL, NULL },
    { "java/lang/ArithmeticException", "java/lang/RuntimeException", NULL, NULL },
    { "java/lang/SecurityException", "java/lang/RuntimeException", NULL, NULL },
    { "java/lang/ReflectiveOperationException", "java/lang/Exception", NULL, NULL },
    { "java/lang/ClassNotFoundException", "java/lang/ReflectiveOperationException", NULL, NULL },
    { "java/lang/InterruptedException", "java/lang/Exception", NULL, NULL },
    { "java/lang/LinkageError", "java/lang/Error", NULL, NULL },
    { "java/lang/VerifyError", "java/lang/LinkageError", NULL, NULL },
    { "java/lang/NoClassDefFoundError", "java/lang/LinkageError", NULL, NULL },
    { "java/lang/UnsatisfiedLinkError", "java/lang/LinkageError", NULL, NULL },
    { "java/lang/IncompatibleClassChangeError", "java/lang/LinkageError", NULL, NULL },
    { "java/lang/NoSuchMethodError", "java/lang/IncompatibleClassChangeError", NULL, NULL },
    { "java/lang/NoSuchFieldError", "java/lang/IncompatibleClassChangeError", NULL, NULL },
    { "java/lang/AbstractMethodError", "java/lang/IncompatibleClassChangeError", NULL, NULL },
    { "java/lang/VirtualMachineError", "java/lang/Error", NULL, NULL },
    { "java/lang/OutOfMemoryError", "java/lang/VirtualMachineError", NULL, NULL },
    { "java/lang/StackOverflowError", "java/lang/VirtualMachineError", NULL, NULL },
    { "java/io/IOException", "java/lang/Exception", NULL, NULL },
    { "java/io/FileNotFoundException", "java/io/IOException", NULL, NULL },
    { "java/lang/StackTraceElement", "java/lang/Object", NULL, NULL },
    { "java/lang/Number", "java/lang/Object", NULL, NULL },
    { "java/lang/Integer", "java/lang/Number", kInteger, kValueI },
    { "java/lang/Long", "java/lang/Number", kLong, kValueJ },
    { "java/lang/Boolean", "java/lang/Object", kBoolean, kValueZ },
    { "java/lang/Float", "java/lang/Number", kFloat, kValueF },
    { "java/lang/Double", "java/lang/Number", kDouble, kValueD },
    { "java/lang/Thread", "java/lang/Object", kThread, NULL },
    { "java/lang/System", "java/lang/Object", kSystem, NULL },
    { "java/lang/Runtime", "java/lang/Object", kRuntime, NULL },
    { "java/lang/reflect/Method", "java/lang/Object", NULL, NULL },
    { "java/lang/reflect/Field", "java/lang/Object", NULL, NULL },
    { "java/util/Locale", "java/lang/Object", kLocale, NULL },
    /* The collection classes a Java startup commonly constructs. HashSet's
     * chain is kept as classes (not an interface table) so virtual dispatch
     * and instanceof work for the common Set/Collection checks. */
    { "java/util/Collection", "java/lang/Object", NULL, NULL },
    { "java/util/AbstractCollection", "java/util/Collection", NULL, NULL },
    { "java/util/AbstractSet", "java/util/AbstractCollection", NULL, NULL },
    { "java/util/Set", "java/util/AbstractSet", NULL, NULL },
    { "java/util/HashSet", "java/util/Set", kHashSet, NULL },
    { "java/util/LinkedHashSet", "java/util/HashSet", NULL, NULL },
    { "java/util/Iterator", "java/lang/Object", NULL, NULL },
    { "java/util/HashSet$Iterator", "java/util/Iterator", kHashSetIterator, NULL },
    { "java/io/File", "java/lang/Object", kFile, NULL },
    { "java/nio/Buffer", "java/lang/Object", NULL, NULL },
    { "java/nio/ByteBuffer", "java/nio/Buffer", kBuffer, NULL },
    { "java/nio/DirectByteBuffer", "java/nio/ByteBuffer", NULL, NULL },
    { "android/content/Context", "java/lang/Object", kContext, kContextFields },
    { "android/content/ContextWrapper", "android/content/Context", NULL, NULL },
    { "android/view/ContextThemeWrapper", "android/content/ContextWrapper", NULL, NULL },
    { "android/app/Activity", "android/view/ContextThemeWrapper", kActivity, NULL },
    { "android/app/NativeActivity", "android/app/Activity", NULL, NULL },
    { "android/app/Application", "android/content/ContextWrapper", NULL, NULL },
    { "android/content/pm/ApplicationInfo", "java/lang/Object", NULL, kAppInfoFields },
    { "android/content/pm/PackageManager", "java/lang/Object", kPackageManager, NULL },
    { "android/content/pm/PackageInfo", "java/lang/Object", NULL, kPackageInfoFields },
    { "android/app/ActivityManager", "java/lang/Object", kActivityManager, NULL },
    { "android/app/ActivityManager$MemoryInfo", "java/lang/Object", NULL, kMemoryInfoFields },
    { "android/media/AudioManager", "java/lang/Object", kAudioManager, NULL },
    { "android/media/AudioDeviceInfo", "java/lang/Object", kAudioDeviceInfo, kAudioDeviceInfoFields },
    { "android/media/AudioTrack", "java/lang/Object", kAudioTrack, NULL },
    { "android/media/AudioRecord", "java/lang/Object", kAudioRecord, NULL },
    { "android/content/res/AssetManager", "java/lang/Object", kAssets, NULL },
    { "android/content/res/Resources", "java/lang/Object", kResources, NULL },
    { "android/content/res/Configuration", "java/lang/Object", kConfiguration, kConfigurationFields },
    { "android/util/DisplayMetrics", "java/lang/Object", kMetrics, kMetricsFields },
    { "android/view/WindowManager", "java/lang/Object", kWindowManager, NULL },
    { "android/view/Display", "java/lang/Object", kDisplay, NULL },
    { "android/graphics/Point", "java/lang/Object", kPoint, kPointFields },
    { "android/graphics/Rect", "java/lang/Object", kRect, kRectFields },
    { "android/view/Window", "java/lang/Object", kWindow, NULL },
    { "android/view/View", "java/lang/Object", kView, NULL },
    { "android/os/IBinder", "java/lang/Object", NULL, NULL },
    { "android/view/inputmethod/InputMethodManager", "java/lang/Object", kInputMethodManager, NULL },
    { "android/content/Intent", "java/lang/Object", kIntent, NULL },
    { "android/net/Uri", "java/lang/Object", kUri, NULL },
    { "android/os/Process", "java/lang/Object", kProcess, NULL },
    { "android/os/SystemClock", "java/lang/Object", kClock, NULL },
    { "android/util/Log", "java/lang/Object", kLog, NULL },
    { "android/view/InputEvent", "java/lang/Object", kInputEvent, NULL },
    { "android/view/KeyEvent", "android/view/InputEvent", kKeyEvent, NULL },
    { "android/view/MotionEvent", "android/view/InputEvent", kMotionEvent, NULL },
    { "android/view/InputDevice", "java/lang/Object", kInputDevice, kInputDeviceFields },
    { "android/view/KeyCharacterMap", "java/lang/Object", kKeyCharacterMap, NULL },
    { "android/view/InputDevice$MotionRange", "java/lang/Object", kMotionRange, kMotionRangeFields },
    { "android/view/Surface", "java/lang/Object", kSurface, NULL },
    { "android/media/SoundPool", "java/lang/Object", kSoundPool, NULL },
    { "android/media/MediaPlayer", "java/lang/Object", kMediaPlayer, NULL },
    { "android/content/SharedPreferences", "java/lang/Object", kSharedPreferences, NULL },
    { "android/content/SharedPreferences$Editor", "java/lang/Object", kPrefsEditor, NULL },
    { "android/content/SharedPreferences$OnSharedPreferenceChangeListener", "java/lang/Object", NULL, NULL },
    { "android/net/ConnectivityManager", "java/lang/Object", kConnectivityManager, NULL },
    { "android/net/NetworkInfo", "java/lang/Object", kNetworkInfo, NULL },
    { "android/os/PowerManager", "java/lang/Object", kPowerManager, NULL },
    { "android/os/PowerManager$WakeLock", "java/lang/Object", kWakeLock, NULL },
    { "android/os/BatteryManager", "java/lang/Object", kBatteryManager, kBatteryFields },
    { "android/os/Vibrator", "java/lang/Object", kVibrator, NULL },
    { "android/os/Environment", "java/lang/Object", kEnvironment, kEnvironmentFields },
    { "android/hardware/display/DisplayManager", "java/lang/Object", kDisplayManager, NULL },
    { "android/os/Build", "java/lang/Object", NULL, kBuildFields },
    { "android/os/Build$VERSION", "java/lang/Object", NULL, kBuildVersionFields },
    { NULL, NULL, NULL, NULL },
};

static void buildString(const char *cls, const char *name, const char *value) {
    ApakJValue v;
    v.j = 0;
    v.l = apak_jniNewString(value);
    apak_jniStaticSet(cls, name, v);
}

/* The Build constants a game reads to describe the device: the TrimUI
 * handheld as JukaHub detected it, playing Android ANDROIDRT_SDK_VERSION. */
static void defineBuild(void) {
    const ApakDevice *d = apak_device();
    const char *board = cfg()->board && *cfg()->board ? cfg()->board : d->board;
    char fingerprint[256], release[16], sdk[16];
    ApakJValue v;
#if defined(__aarch64__)
    static const char *const abis[] = { "arm64-v8a" };
#elif defined(__x86_64__)
    static const char *const abis[] = { "x86_64" };
#else
    static const char *const abis[] = { "unknown" };
#endif
    int api = cfg()->sdkVersion > 0 ? cfg()->sdkVersion : ANDROIDRT_SDK_VERSION;
    snprintf(release, sizeof release, "%d", api >= 33 ? api - 20 : api >= 29 ? api - 19 : 9);
    snprintf(sdk, sizeof sdk, "%d", api);
    snprintf(fingerprint, sizeof fingerprint, "%s/%s/%s:%s/JUKAHUB/1:user/release-keys", d->manufacturer, board, board,
             release);
    buildString("android/os/Build", "MANUFACTURER", d->manufacturer);
    buildString("android/os/Build", "BRAND", d->manufacturer);
    buildString("android/os/Build", "MODEL", cfg()->model && *cfg()->model ? cfg()->model : d->model);
    buildString("android/os/Build", "DEVICE", board);
    buildString("android/os/Build", "PRODUCT", board);
    buildString("android/os/Build", "BOARD", board);
    buildString("android/os/Build", "HARDWARE", board);
    buildString("android/os/Build", "FINGERPRINT", fingerprint);
    buildString("android/os/Build", "ID", "JUKAHUB");
    buildString("android/os/Build", "DISPLAY", "JUKAHUB");
    buildString("android/os/Build", "TAGS", "release-keys");
    buildString("android/os/Build", "TYPE", "user");
    buildString("android/os/Build", "SERIAL", "unknown");
    buildString("android/os/Build", "CPU_ABI", abis[0]);
    buildString("android/os/Build", "CPU_ABI2", "");
    v.j = 0;
    v.l = apak_jniNewStringArray(abis, 1);
    apak_jniStaticSet("android/os/Build", "SUPPORTED_ABIS", v);
    v.l = apak_jniNewStringArray(abis, 1);
    apak_jniStaticSet("android/os/Build", "SUPPORTED_64_BIT_ABIS", v);
    v.l = apak_jniNewStringArray(abis, 0);
    apak_jniStaticSet("android/os/Build", "SUPPORTED_32_BIT_ABIS", v);
    v.j = 0;
    v.i = api;
    apak_jniStaticSet("android/os/Build$VERSION", "SDK_INT", v);
    buildString("android/os/Build$VERSION", "RELEASE", release);
    buildString("android/os/Build$VERSION", "SDK", sdk);
    buildString("android/os/Build$VERSION", "CODENAME", "REL");
    buildString("android/os/Build$VERSION", "INCREMENTAL", "1");
}

/* Static int/string constants: the class packs' fields an app reads before it
 * calls anything (BatteryManager's properties, Context's service names). */
static void staticInt(const char *cls, const char *name, int32_t v) {
    ApakJValue x;
    x.j = 0;
    x.i = v;
    apak_jniStaticSet(cls, name, x);
}

/* Context's service names and Environment's folders and media states: the
 * constants an app reads instead of writing the string itself. */
static void defineServices(void) {
    staticInt("android/media/AudioDeviceInfo", "TYPE_UNKNOWN", 0);
    staticInt("android/media/AudioDeviceInfo", "TYPE_BUILTIN_EARPIECE", 1);
    staticInt("android/media/AudioDeviceInfo", "TYPE_BUILTIN_SPEAKER", ADEV_TYPE_SPEAKER);
    staticInt("android/media/AudioDeviceInfo", "TYPE_BUILTIN_MIC", ADEV_TYPE_MIC);
    static const char *const services[][2] = {
        { "INPUT_METHOD_SERVICE", "input_method" }, { "WINDOW_SERVICE", "window" },
        { "LAYOUT_INFLATER_SERVICE", "layout_inflater" }, { "ACTIVITY_SERVICE", "activity" },
        { "POWER_SERVICE", "power" }, { "ALARM_SERVICE", "alarm" },
        { "NOTIFICATION_SERVICE", "notification" }, { "KEYGUARD_SERVICE", "keyguard" },
        { "LOCATION_SERVICE", "location" }, { "SEARCH_SERVICE", "search" },
        { "VIBRATOR_SERVICE", "vibrator" }, { "CONNECTIVITY_SERVICE", "connectivity" },
        { "WIFI_SERVICE", "wifi" }, { "TELEPHONY_SERVICE", "phone" },
        { "AUDIO_SERVICE", "audio" }, { "CLIPBOARD_SERVICE", "clipboard" },
        { "BATTERY_SERVICE", "batteryservice" }, { "SENSOR_SERVICE", "sensor" },
        { "BLUETOOTH_SERVICE", "bluetooth" }, { "CAMERA_SERVICE", "camera" },
        { "DOWNLOAD_SERVICE", "download" }, { "JOB_SCHEDULER_SERVICE", "jobscheduler" },
        { "USB_SERVICE", "usb" }, { "WALLPAPER_SERVICE", "wallpaper" },
        { "ACCOUNT_SERVICE", "account" }, { "APPWIDGET_SERVICE", "appwidget" },
        { "DISPLAY_SERVICE", "display" }, { "NETWORK_STATS_SERVICE", "netstats" },
        { "MEDIA_ROUTER_SERVICE", "media_router" }, { "NFC_SERVICE", "nfc" },
    };
    static const char *const environment[][2] = {
        { "MEDIA_MOUNTED", "mounted" }, { "MEDIA_MOUNTED_READ_ONLY", "mounted_ro" },
        { "MEDIA_UNMOUNTED", "unmounted" }, { "MEDIA_REMOVED", "removed" },
        { "DIRECTORY_MUSIC", "Music" }, { "DIRECTORY_PODCASTS", "Podcasts" },
        { "DIRECTORY_RINGTONES", "Ringtones" }, { "DIRECTORY_ALARMS", "Alarms" },
        { "DIRECTORY_NOTIFICATIONS", "Notifications" }, { "DIRECTORY_PICTURES", "Pictures" },
        { "DIRECTORY_MOVIES", "Movies" }, { "DIRECTORY_DOWNLOADS", "Download" },
        { "DIRECTORY_DCIM", "DCIM" }, { "DIRECTORY_DOCUMENTS", "Documents" },
        { "DIRECTORY_SCREENSHOTS", "Screenshots" }, { "DIRECTORY_AUDIOBOOKS", "Audiobooks" },
    };
    size_t i;
    for (i = 0; i < sizeof services / sizeof services[0]; i++)
        buildString("android/content/Context", services[i][0], services[i][1]);
    for (i = 0; i < sizeof environment / sizeof environment[0]; i++)
        buildString("android/os/Environment", environment[i][0], environment[i][1]);
    staticInt("android/os/BatteryManager", "BATTERY_PROPERTY_CHARGE_COUNTER", 1);
    staticInt("android/os/BatteryManager", "BATTERY_PROPERTY_CURRENT_NOW", 2);
    staticInt("android/os/BatteryManager", "BATTERY_PROPERTY_CURRENT_AVERAGE", 3);
    staticInt("android/os/BatteryManager", "BATTERY_PROPERTY_CAPACITY", 4);
    staticInt("android/os/BatteryManager", "BATTERY_PROPERTY_ENERGY_COUNTER", 5);
    staticInt("android/os/BatteryManager", "BATTERY_STATUS_UNKNOWN", 1);
    staticInt("android/os/BatteryManager", "BATTERY_STATUS_CHARGING", 2);
    staticInt("android/os/BatteryManager", "BATTERY_STATUS_DISCHARGING", 3);
    staticInt("android/os/BatteryManager", "BATTERY_STATUS_NOT_CHARGING", 4);
    staticInt("android/os/BatteryManager", "BATTERY_STATUS_FULL", 5);
    /* Context's getSharedPreferences modes, as the framework declares them. */
    staticInt("android/content/Context", "MODE_PRIVATE", 0);
    staticInt("android/content/Context", "MODE_WORLD_READABLE", 1);
    staticInt("android/content/Context", "MODE_WORLD_WRITEABLE", 2);
    staticInt("android/content/Context", "MODE_MULTI_PROCESS", 4);
    staticInt("android/content/Context", "MODE_ENABLE_WRITE_AHEAD_LOGGING", 8);
    staticInt("android/content/Context", "MODE_NO_LOCALIZED_COLLATORS", 16);
    staticInt("android/content/Context", "MODE_APPEND", 32768);
}

void apak_jniDefineBase(void) {
    apak_jniDefineAll(kBase);
    defineBuild();
    defineServices();
}
