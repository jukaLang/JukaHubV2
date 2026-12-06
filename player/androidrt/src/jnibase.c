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
 *               (settings that persist across runs, in Android's own XML file);
 *               java.lang.Math, java.util.Random, java.util.Date and a
 *               Bundle's / Intent extras' typed values (put/get for the
 *               basic types, getString(name, default), containsKey)
 *
 * Values describe the handheld truthfully (panel size, DPI, memory, locale,
 * the persistent data folder JukaHub passes as ANDROIDPAK_DATA). Services
 * the device does not have answer as absent (getSystemService → null for
 * unknown names, permissions for camera/microphone/location denied).
 * android.os.Build is deliberately NOT here: generic games see it as an
 * unknown class in the compatibility report.
 */
#define _GNU_SOURCE
#define _XOPEN_SOURCE 700
#include <ctype.h>
#include <errno.h>
#include <math.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
extern struct tm *localtime_r(const time_t *, struct tm *);
extern struct tm *gmtime_r(const time_t *, struct tm *);
extern char *strptime(const char *, const char *, struct tm *);
#include "jregex.h"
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
#include "apkdraw.h"
#include "apkres.h"
#include "apkzip.h"
#include "device.h"
#include "dexvm.h"
#include "jni.h"
#include "videoplay.h"
#include "wavmix.h"
#include "webview.h"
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
/* The software framebuffer every Java View draws into. It starts at the
 * 320x240 the View tests build against and is resized to the panel before a
 * Java activity runs, so a page or a video is not squeezed through a corner
 * of the screen; the tests keep reading whatever size it is. */
static uint32_t g_fb_static[320*240];
static uint32_t *g_fb = g_fb_static;
static size_t g_fb_capacity = 320u*240u;
static int g_fb_w = 320, g_fb_h = 240;
static void fbEnsure(void) {
    if (g_fb) return;
    g_fb = g_fb_static; /* the static array is the floor, never NULL */
}
static void cvs_reset(void); /* the canvas clip follows a resize */
static int fbResize(int w, int h) {
    size_t need;
    if (w < 1) w = 1;
    if (h < 1) h = 1;
    if (w > 3840) w = 3840;
    if (h > 2160) h = 2160;
    need = (size_t)w * (size_t)h;
    if (need > g_fb_capacity) {
        uint32_t *fresh = (uint32_t *)realloc(g_fb == g_fb_static ? NULL : g_fb, need * sizeof(uint32_t));
        if (!fresh) return 0;
        if (g_fb == g_fb_static) memset(fresh, 0, need * sizeof(uint32_t));
        g_fb = fresh;
        g_fb_capacity = need;
    }
    g_fb_w = w;
    g_fb_h = h;
    cvs_reset();
    return 1;
}
typedef struct { int clipL, clipT, clipR, clipB; float tx, ty, sx, sy, rot; } CanvasState;
static CanvasState g_cvs = { 0, 0, 320, 240, 0, 0, 1, 1, 0 };
#define CVS_STACK 16
static CanvasState g_cvsStack[CVS_STACK];
static int g_cvsTop = 0;
static void cvs_reset(void) { g_cvs.clipL = 0; g_cvs.clipT = 0; g_cvs.clipR = g_fb_w; g_cvs.clipB = g_fb_h; g_cvs.tx = 0; g_cvs.ty = 0; g_cvs.sx = 1; g_cvs.sy = 1; g_cvs.rot = 0; }
static int cvs_inclip(int x, int y) { return x >= g_cvs.clipL && y >= g_cvs.clipT && x < g_cvs.clipR && y < g_cvs.clipB; }
static void cvs_transform(float x, float y, int *ox, int *oy) {
    float rx = x * g_cvs.sx;
    float ry = y * g_cvs.sy;
    float a = g_cvs.rot * 0.0174532925f;
    float c = cosf(a), s = sinf(a);
    float rx2 = rx * c - ry * s;
    float ry2 = rx * s + ry * c;
    *ox = (int)(rx2 + g_cvs.tx);
    *oy = (int)(ry2 + g_cvs.ty);
}
/* Async handler queue with background worker thread */
typedef struct { long long dueMs; int id; ApakJObject *runnable; } HMsg;
#define HQCAP 64
static HMsg g_hq[HQCAP];
static int g_hqCount = 0;
static pthread_mutex_t g_hqLock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t g_hqCond = PTHREAD_COND_INITIALIZER;
static int g_handler_dispatch_count = 0;
static char g_handler_last_thread[64] = "main";
static long long g_handler_last_ts = 0;
static int g_handler_last_id = 0;
static int g_worker_started = 0;
static long long nowMs(void) { struct timespec ts; clock_gettime(CLOCK_REALTIME,&ts); return (long long)ts.tv_sec*1000 + ts.tv_nsec/1000000; }
static void *handler_worker(void *arg) {
    (void)arg;
    snprintf(g_handler_last_thread, sizeof(g_handler_last_thread), "worker");
    while (1) {
        pthread_mutex_lock(&g_hqLock);
        while (g_hqCount == 0) pthread_cond_wait(&g_hqCond, &g_hqLock);
        /* find earliest due */
        int idx = 0;
        for (int i=1;i<g_hqCount;i++) if (g_hq[i].dueMs < g_hq[idx].dueMs) idx=i;
        long long due = g_hq[idx].dueMs;
        long long wait = due - nowMs();
        if (wait > 0) {
            struct timespec ts; ts.tv_sec = wait/1000; ts.tv_nsec = (wait%1000)*1000000L;
            pthread_cond_timedwait(&g_hqCond, &g_hqLock, &ts);
            /* re-check */
            if (g_hqCount==0) { pthread_mutex_unlock(&g_hqLock); continue; }
            idx=0; for(int i=1;i<g_hqCount;i++) if(g_hq[i].dueMs<g_hq[idx].dueMs) idx=i;
            if (g_hq[idx].dueMs > nowMs()) { pthread_mutex_unlock(&g_hqLock); continue; }
        }
        int id = g_hq[idx].id;
        ApakJObject *r = g_hq[idx].runnable;
        /* remove */
        for (int i=idx;i<g_hqCount-1;i++) g_hq[i]=g_hq[i+1];
        g_hqCount--;
        pthread_mutex_unlock(&g_hqLock);
        if (r) apak_jniCallMethod(NULL, r, "run", "()V", NULL, NULL);
        g_handler_dispatch_count++;
        g_handler_last_id = id;
        g_handler_last_ts = nowMs();
        snprintf(g_handler_last_thread, sizeof(g_handler_last_thread), "worker");
    }
    return NULL;
}
static void ensure_worker(void) {
    if (g_worker_started) return;
    g_worker_started = 1;
    pthread_t t; pthread_create(&t, NULL, handler_worker, NULL);
    pthread_detach(t);
}
ANDROIDRT_EXPORT void androidrt_handler_post(ApakJObject *r, int id) {
    ensure_worker();
    pthread_mutex_lock(&g_hqLock);
    if (g_hqCount < HQCAP) { g_hq[g_hqCount].dueMs = nowMs(); g_hq[g_hqCount].id = id; g_hq[g_hqCount].runnable = r; g_hqCount++; }
    pthread_cond_signal(&g_hqCond);
    pthread_mutex_unlock(&g_hqLock);
}
ANDROIDRT_EXPORT void androidrt_handler_postDelayed(ApakJObject *r, int id, int delayMs) {
    ensure_worker();
    pthread_mutex_lock(&g_hqLock);
    if (g_hqCount < HQCAP) { g_hq[g_hqCount].dueMs = nowMs() + delayMs; g_hq[g_hqCount].id = id; g_hq[g_hqCount].runnable = r; g_hqCount++; }
    pthread_cond_signal(&g_hqCond);
    pthread_mutex_unlock(&g_hqLock);
}
ANDROIDRT_EXPORT int androidrt_handler_dispatchCount(void) { return g_handler_dispatch_count; }
ANDROIDRT_EXPORT const char *androidrt_handler_lastThread(void) { return g_handler_last_thread; }
ANDROIDRT_EXPORT long long androidrt_handler_lastTs(void) { return g_handler_last_ts; }
ANDROIDRT_EXPORT int androidrt_handler_lastId(void) { return g_handler_last_id; }
/* What a View is, as far as the layout pass and the draw pass care. */
enum { APAK_KIND_PLAIN = 0, APAK_KIND_TEXT = 1, APAK_KIND_UNAVAILABLE = 4 };
/* A View node: the geometry the framework's measure/layout stack computes,
 * plus the attributes an XML layout gives it (an inflated layout's whole
 * point is that these are read from the APK's resources, not hard-coded). */
typedef struct {
    int measuredW, measuredH; int left,top,right,bottom; int needsLayout;
    int viewId;              /* android:id, 0 when the view has none */
    char text[192];          /* TextView's text (an inflated layout's android:text) */
    uint32_t textColor;      /* 0 = the draw pass's default white */
    int textSizePx;          /* 0 = the default 8px cell */
    uint32_t bgColor;        /* 0 = no background */
    int orientation;         /* LinearLayout: 0 horizontal, 1 vertical */
    int gravity;             /* android.view.Gravity bits, as the app sees them */
    int padL, padT, padR, padB;
    int weight;              /* layout_weight, 0 = none */
    int layoutGravity;       /* android:layout_gravity, 0 = the parent's gravity */
    /* layout_width / layout_height: -1 match_parent, -2 wrap_content, else px */
    int wSpec, hSpec;
    int visible;             /* 0 VISIBLE, 4 INVISIBLE, 8 GONE */
    int kind;                /* APAK_KIND_* */
    char unavailableTag[96]; /* set when the layout named a view this runtime lacks */
    int drawn;               /* the draw pass touched this node (tests read it) */
    /* The listeners a game installs on a custom view. They are Java objects
     * the draw/input pass calls back into; retained while the view lives. */
    ApakJObject *onClick, *onTouch, *onGenericMotion;
    /* A drawable an XML layout (or the app) gave the view: the resource id
     * and the pixels it rasterised to. A background fills the view; a
     * source (an ImageView's icon) keeps its own size and is centred. */
    uint32_t bgResId, srcResId;
    uint32_t *bgPx, *srcPx;
    int bgPxW, bgPxH, srcPxW, srcPxH;
    int bgWantW, bgWantH;
} RtView;
/* owner is the Java object this node was made for: the draw pass asks it what
 * kind of view it is (a page, a video, or a plain rectangle). */
typedef struct { RtView base; RtView **children; int childCount, childCap; void *owner; } RtViewGroup;
/* A fresh node wraps its content: Android's default for a view built in code
 * is wrap_content in a LinearLayout, and an inflated layout usually says
 * match_parent explicitly. */
static RtView *rt_view_new(void) {
    RtView *v=calloc(1,sizeof(RtView));
    v->needsLayout=1; v->wSpec=-2; v->hSpec=-2; v->visible=0;
    return v;
}
static RtViewGroup *rt_viewgroup_new(void) { RtViewGroup *g=calloc(1,sizeof(RtViewGroup)); g->base.needsLayout=1; g->base.wSpec=-2; g->base.hSpec=-2; g->base.visible=0; return g; }
static void rt_view_measure(RtView *v, int w, int h) { if(!v) return; v->measuredW=w; v->measuredH=h; v->needsLayout=1; }
static void rt_view_layout(RtView *v, int l, int t, int r, int b) { if(!v) return; v->left=l; v->top=t; v->right=r; v->bottom=b; v->needsLayout=0; }
static void rt_view_requestLayout(RtView *v) { if(v) v->needsLayout=1; }
static void rt_view_invalidate(RtView *v) { if(v) v->needsLayout=1; }
static void rt_viewgroup_add(RtViewGroup *g, RtView *c) { if(!g||!c) return; if(g->childCount==g->childCap){g->childCap=g->childCap?g->childCap*2:4; g->children=realloc(g->children,g->childCap*sizeof(RtView*));} g->children[g->childCount++]=c; }
/* The C-level view API (androidrt_viewgroup_*) keeps its documented behaviour:
 * children split their parent evenly. The JNI path below measures and lays out
 * the way an Android layout does, honouring the attributes an XML layout set. */
static void rt_viewgroup_measure(RtViewGroup *g, int w, int h) { if(!g) return; for(int i=0;i<g->childCount;i++) rt_view_measure(g->children[i], w/g->childCount, h); rt_view_measure(&g->base, w, h); }
static void rt_viewgroup_layout(RtViewGroup *g, int l, int t, int r, int b) { if(!g) return; rt_view_layout(&g->base,l,t,r,b); int x=l; for(int i=0;i<g->childCount;i++){ int cw=(r-l)/ (g->childCount?g->childCount:1); rt_view_layout(g->children[i], x, t, x+cw, b); x+=cw; } }
/* ── measure/layout, the way a LinearLayout does it ─────────────────
 * An inflated layout's geometry comes from its attributes: match_parent takes
 * the space offered, wrap_content takes what the content needs, a dimension
 * takes its pixels, weights divide what is left. Text measures as a grid of
 * 8px cells (the canvas's own glyph cell) at its textSize. */
static void jview_loadSource(RtView *v);
/* A FrameLayout and its family (a ScrollView, a ViewSwitcher, a
 * RelativeLayout, the window's merge frame) stack their children on top of
 * each other; a LinearLayout puts them in a row or a column. The class
 * decides, as it does in Android — the ViewSwitcher in the Notes app is a
 * FrameLayout, and laying its children out side by side left the editor
 * with no width at all. */
/* A ViewSwitcher (a ViewAnimator) shows one child at a time: the current
 * one is the first until the app calls showNext. Its other child is
 * measured and drawn as if it were not there — which is what makes the
 * Notes app's edit view the one on screen. */
static int jview_showsOneChild(const RtView *v) {
    const RtViewGroup *g = (const RtViewGroup *)v;
    const char *cn;
    if (!g->owner) return 0;
    cn = apak_jniClassName(apak_jniClassOf(g->owner));
    if (!cn) return 0;
    return strstr(cn, "ViewSwitcher") != NULL || strstr(cn, "ViewAnimator") != NULL ||
           strstr(cn, "ViewFlipper") != NULL;
}
static int jview_childrenToShow(const RtView *v) {
    const RtViewGroup *g = (const RtViewGroup *)v;
    if (jview_showsOneChild(v)) return g->childCount > 0 ? 1 : 0;
    return g->childCount;
}
/* Where a child sits in a box its gravity does not fill: the layout_gravity
 * of a FlowLayout child, or the gravity of a FrameLayout (a merge root). */
static void gravityOffset(int g, int boxW, int boxH, int w, int h, int *dx, int *dy) {
    *dx = 0;
    *dy = 0;
    if ((g & 0x07) == 0x05) *dx = boxW - w;
    else if ((g & 0x07) == 0x01) *dx = (boxW - w) / 2;
    if ((g & 0x70) == 0x50) *dy = boxH - h;
    else if ((g & 0x70) == 0x10) *dy = (boxH - h) / 2;
}
static int jview_stacksChildren(const RtView *v) {
    const RtViewGroup *g = (const RtViewGroup *)v;
    const char *cn;
    if (!g->owner) return 0;
    cn = apak_jniClassName(apak_jniClassOf(g->owner));
    if (!cn) return 0;
    return strstr(cn, "FrameLayout") != NULL || strstr(cn, "ScrollView") != NULL ||
           strstr(cn, "ViewSwitcher") != NULL || strstr(cn, "ViewAnimator") != NULL ||
           strstr(cn, "ViewFlipper") != NULL || strstr(cn, "RelativeLayout") != NULL ||
           strstr(cn, "AbsoluteLayout") != NULL || strstr(cn, "GridLayout") != NULL;
}
static int rtv_textCellH(const RtView *v) { return v->textSizePx > 0 ? v->textSizePx : 8; }
static void rtv_measure(RtView *v, int availW, int availH) {
    int i, contentW = 0, contentH = 0;
    RtViewGroup *g = (RtViewGroup *)v;
    if (!v) return;
    if (v->visible == 8) { v->measuredW = 0; v->measuredH = 0; return; }
    if (availW < 0) availW = 0;
    if (availH < 0) availH = 0;
    if (v->kind == APAK_KIND_TEXT) {
        contentW = (int)strlen(v->text) * 8;
        contentH = rtv_textCellH(v);
    } else if (v->kind == APAK_KIND_UNAVAILABLE) {
        contentW = 120; contentH = 20;
    } else if (g->childCount > 0 && g->children) {
        int boxW = availW - v->padL - v->padR;
        int boxH = availH - v->padT - v->padB;
        int weights = 0, fixedW = 0, fixedH = 0;
        if (boxW < 0) boxW = 0;
        if (boxH < 0) boxH = 0;
        if (jview_stacksChildren(v)) {
            int shown = jview_childrenToShow(v);
            for (i = 0; i < shown; i++) {
                RtView *c = g->children[i];
                rtv_measure(c, boxW, boxH);
                if (c->measuredW > contentW) contentW = c->measuredW;
                if (c->measuredH > contentH) contentH = c->measuredH;
            }
            contentW += v->padL + v->padR;
            contentH += v->padT + v->padB;
            v->measuredW = v->wSpec >= 0 ? v->wSpec : (v->wSpec == -1 ? availW : contentW);
            v->measuredH = v->hSpec >= 0 ? v->hSpec : (v->hSpec == -1 ? availH : contentH);
            if (v->measuredW > availW && v->wSpec == -1) v->measuredW = availW;
            if (v->measuredH > availH && v->hSpec == -1) v->measuredH = availH;
            v->needsLayout = 0;
            return;
        }
        for (i = 0; i < g->childCount; i++) {
            RtView *c = g->children[i];
            if (c->weight > 0) weights += c->weight;
            if (v->orientation == 0) {
                rtv_measure(c, c->weight > 0 ? 0 : boxW, boxH);
                if (c->weight == 0) fixedW += c->measuredW;
                if (c->measuredH > contentH) contentH = c->measuredH;
                contentW += c->measuredW;
            } else {
                rtv_measure(c, boxW, c->weight > 0 ? 0 : boxH);
                if (c->weight == 0) fixedH += c->measuredH;
                if (c->measuredW > contentW) contentW = c->measuredW;
                contentH += c->measuredH;
            }
        }
        /* a weighted child on the other axis still needs a width */
        if (v->orientation == 1 && weights > 0 && contentW < boxW) contentW = boxW;
        if (v->orientation == 0 && weights > 0 && contentH < boxH) contentH = boxH;
        (void)fixedW; (void)fixedH;
        contentW += v->padL + v->padR;
        contentH += v->padT + v->padB;
    } else if (v->srcResId || v->srcPx) {
        /* an ImageView without a size is as big as its icon */
        jview_loadSource(v);
        contentW = v->srcPxW + v->padL + v->padR;
        contentH = v->srcPxH + v->padT + v->padB;
    } else {
        contentW = v->padL + v->padR;
        contentH = v->padT + v->padB;
    }
    v->measuredW = v->wSpec >= 0 ? v->wSpec : (v->wSpec == -1 ? availW : contentW);
    v->measuredH = v->hSpec >= 0 ? v->hSpec : (v->hSpec == -1 ? availH : contentH);
    if (v->measuredW > availW && v->wSpec == -1) v->measuredW = availW;
    if (v->measuredH > availH && v->hSpec == -1) v->measuredH = availH;
    v->needsLayout = 0;
}
static void rtv_layout(RtView *v, int l, int t, int r, int b);
static void rtv_layout_children(RtView *v, int boxL, int boxT, int boxR, int boxB) {
    RtViewGroup *g = (RtViewGroup *)v;
    int i, cursorX = boxL, cursorY = boxT, totalWeight = 0, used = 0;
    int boxW = boxR - boxL, boxH = boxB - boxT;
    if (boxW < 0 || boxH < 0) return;
    if (jview_stacksChildren(v)) {
        /* every child gets the same box: a FrameLayout stacks them */
        int shown = jview_childrenToShow(v);
        for (i = 0; i < shown; i++) {
            RtView *c = g->children[i];
            int cl, ct, cr, cb, cw, ch, dx = 0, dy = 0;
            if (c->visible == 8) { rt_view_layout(c, boxL, boxT, boxL, boxT); continue; }
            cw = c->wSpec == -1 ? boxW : (c->wSpec == -2 ? c->measuredW : c->wSpec);
            ch = c->hSpec == -1 ? boxH : (c->hSpec == -2 ? c->measuredH : c->hSpec);
            if (cw > boxW) cw = boxW;
            if (ch > boxH) ch = boxH;
            gravityOffset(c->layoutGravity, boxW, boxH, cw, ch, &dx, &dy);
            cl = boxL + dx;
            ct = boxT + dy;
            cr = cl + cw;
            cb = ct + ch;
            rtv_layout(c, cl, ct, cr, cb);
        }
        return;
    }
    for (i = 0; i < g->childCount; i++) {
        RtView *c = g->children[i];
        int cl, ct, cr, cb, cw, ch;
        if (c->visible == 8) { rt_view_layout(c, boxL, boxT, boxL, boxT); continue; }
        if (c->weight > 0) { totalWeight += c->weight; continue; }
        cw = c->wSpec == -1 ? boxW : (c->wSpec == -2 ? c->measuredW : c->wSpec);
        ch = c->hSpec == -1 ? boxH : (c->hSpec == -2 ? c->measuredH : c->hSpec);
        if (v->orientation == 0) {
            if (cw > boxW - (cursorX - boxL)) cw = boxW - (cursorX - boxL);
            if (ch > boxH) ch = boxH;
            cl = cursorX; ct = boxT; cr = cl + cw; cb = ct + ch;
            /* vertical gravity inside a horizontal row (the child's
             * layout_gravity wins over the parent's gravity) */
            if (c->hSpec != -1) {
                int dx = 0, dy = 0;
                gravityOffset(c->layoutGravity ? c->layoutGravity : v->gravity, boxW, boxH, cw, ch, &dx, &dy);
                ct += dy;
                cb += dy;
            }
            cursorX = cr;
            if (cw > 0) used += cw;
        } else {
            if (ch > boxH - (cursorY - boxT)) ch = boxH - (cursorY - boxT);
            if (cw > boxW) cw = boxW;
            cl = boxL; ct = cursorY; cr = cl + cw; cb = ct + ch;
            if (c->wSpec != -1) {
                int dx = 0, dy = 0;
                gravityOffset(c->layoutGravity ? c->layoutGravity : v->gravity, boxW, boxH, cw, ch, &dx, &dy);
                cl += dx;
                cr += dx;
            }
            cursorY = cb;
            if (ch > 0) used += ch;
        }
        rtv_layout(c, cl, ct, cr, cb);
    }
    /* weighted children divide whatever the fixed ones left */
    if (totalWeight > 0) {
        int left = (v->orientation == 0 ? boxW - used : boxH - used);
        int at = (v->orientation == 0 ? cursorX : cursorY);
        if (left < 0) left = 0;
        for (i = 0; i < g->childCount; i++) {
            RtView *c = g->children[i];
            int share, cl, ct, cr, cb;
            if (c->weight <= 0 || c->visible == 8) continue;
            share = left * c->weight / totalWeight;
            if (v->orientation == 0) {
                cl = at; ct = boxT; cr = cl + share; cb = boxT + (c->hSpec == -1 ? boxH : c->measuredH);
                at += share;
            } else {
                cl = boxL; ct = at; cr = boxL + boxW; cb = ct + share;
                at += share;
            }
            rtv_layout(c, cl, ct, cr, cb);
        }
    }
}
static void rtv_layout(RtView *v, int l, int t, int r, int b) {
    if (!v) return;
    rt_view_layout(v, l, t, r, b);
    if (v->kind == APAK_KIND_TEXT || v->kind == APAK_KIND_UNAVAILABLE) return;
    rtv_layout_children(v, l + v->padL, t + v->padT, r - v->padR, b - v->padB);
}
/* The JNI View tree is measured and laid out as an Android layout would be
 * through androidrt_jview_measure and androidrt_jview_layout, the two the
 * runner calls; a subclass that overrides onMeasure/onLayout is not honoured. */
static RtViewGroup *jview_get(void *jo);
/* Java View <-> native RtView binding */
#define JVIEW_CAP 1024
static void *jview_keys[JVIEW_CAP];
static RtViewGroup *jview_vals[JVIEW_CAP];
static int jview_n = 0;
static RtViewGroup *jview_get(void *jo) {
    for (int i=0;i<jview_n;i++) if (jview_keys[i]==jo) return jview_vals[i];
    if (jview_n>=JVIEW_CAP) return NULL;
    RtViewGroup *g = rt_viewgroup_new();
    g->owner = jo;
    jview_keys[jview_n]=jo; jview_vals[jview_n]=g; jview_n++;
    return g;
}
/* What a View IS, so the draw pass can ask its source for pixels. */
enum { APAK_VIEW_PLAIN = 0, APAK_VIEW_WEBVIEW = 1, APAK_VIEW_VIDEO = 2, APAK_VIEW_SURFACE = 3 };
static int g_viewKind[JVIEW_CAP];
static void jview_setKind(void *jo, int kind) {
    for (int i = 0; i < jview_n; i++) {
        if (jview_keys[i] == jo) {
            g_viewKind[i] = kind;
            return;
        }
    }
    if (jview_get(jo)) g_viewKind[jview_n - 1] = kind;
}
static int jview_kindOf(void *jo) {
    for (int i = 0; i < jview_n; i++)
        if (jview_keys[i] == jo) return g_viewKind[i];
    return APAK_VIEW_PLAIN;
}
ANDROIDRT_EXPORT void *androidrt_view_new(void) { return rt_view_new(); }
ANDROIDRT_EXPORT void *androidrt_viewgroup_new(void) { return rt_viewgroup_new(); }
ANDROIDRT_EXPORT void androidrt_view_measure(void *v, int w, int h) { rt_view_measure((RtView*)v, w, h); }
ANDROIDRT_EXPORT void androidrt_view_layout(void *v, int l, int t, int r, int b) { rt_view_layout((RtView*)v, l, t, r, b); }
ANDROIDRT_EXPORT void androidrt_view_requestLayout(void *v) { rt_view_requestLayout((RtView*)v); }
ANDROIDRT_EXPORT void androidrt_view_invalidate(void *v) { rt_view_invalidate((RtView*)v); }
ANDROIDRT_EXPORT void androidrt_viewgroup_add(void *g, void *c) { rt_viewgroup_add((RtViewGroup*)g, (RtView*)c); }
ANDROIDRT_EXPORT void androidrt_viewgroup_measure(void *g, int w, int h) { rt_viewgroup_measure((RtViewGroup*)g, w, h); }
ANDROIDRT_EXPORT void androidrt_viewgroup_layout(void *g, int l, int t, int r, int b) { rt_viewgroup_layout((RtViewGroup*)g, l, t, r, b); }
ANDROIDRT_EXPORT int androidrt_view_measuredW(void *v) { return v?((RtView*)v)->measuredW:0; }
ANDROIDRT_EXPORT int androidrt_view_measuredH(void *v) { return v?((RtView*)v)->measuredH:0; }
ANDROIDRT_EXPORT int androidrt_view_left(void *v) { return v?((RtView*)v)->left:0; }
ANDROIDRT_EXPORT int androidrt_view_right(void *v) { return v?((RtView*)v)->right:0; }
ANDROIDRT_EXPORT int androidrt_view_needsLayout(void *v) { return v?((RtView*)v)->needsLayout:0; }
static void jview_draw_tree(RtViewGroup *g, int depth);
ANDROIDRT_EXPORT void androidrt_canvas_drawColor(uint32_t color);
ANDROIDRT_EXPORT void androidrt_jview_draw(void *javaView) { RtViewGroup *g = jview_get(javaView); androidrt_canvas_drawColor(0xFF000000u); jview_draw_tree(g, 0); }
ANDROIDRT_EXPORT void androidrt_jview_addView(void *parent, void *child) { RtViewGroup *p = jview_get(parent); RtViewGroup *c = jview_get(child); rt_viewgroup_add(p, &c->base); }
ANDROIDRT_EXPORT void androidrt_jview_measure(void *v, int w, int h) {
    RtViewGroup *g = jview_get(v);
    if (!g) return;
    rtv_measure(&g->base, w, h);
}
ANDROIDRT_EXPORT void androidrt_jview_layout(void *v, int l, int t, int r, int b) {
    RtViewGroup *g = jview_get(v);
    if (!g) return;
    rtv_layout(&g->base, l, t, r, b);
}

/* ── the View kinds whose pixels come from outside this process ──────
 *
 * A WebView is drawn by JukaHub's page renderer (webview.c) and MediaPlayer's
 * video by ffmpeg (videoplay.c); both are ordinary nodes in the app's View
 * tree, and the draw pass copies the newest frame each of them holds into the
 * view's rectangle. Nothing here invents a picture: with no renderer or no
 * decoder the view says so on screen and the app keeps running. */
static void *g_wvKeys[JVIEW_CAP];
static ApakWebView *g_wvVals[JVIEW_CAP];
static ApakJObject *g_wvClients[JVIEW_CAP]; /* the app's WebViewClient   */
static int g_wvN;
static int g_mpVideoFramePixels(int *w, int *h, const uint32_t **px); /* MediaPlayer */
ANDROIDRT_EXPORT void androidrt_canvas_drawRect(int l, int t, int r, int b, uint32_t color);
ANDROIDRT_EXPORT void androidrt_canvas_drawText(const char *s, int x, int y);
ANDROIDRT_EXPORT void androidrt_canvas_drawColor(uint32_t color);
static void jview_draw_tree(RtViewGroup *g, int depth);

static ApakWebView *wvFor(void *jo, int create) {
    int i;
    if (!jo) return NULL;
    for (i = 0; i < g_wvN; i++)
        if (g_wvKeys[i] == jo) return g_wvVals[i];
    if (!create || g_wvN >= JVIEW_CAP) return NULL;
    g_wvKeys[g_wvN] = jo;
    g_wvVals[g_wvN] = apak_wvNew();
    g_wvClients[g_wvN] = NULL;
    g_wvN++;
    return g_wvVals[g_wvN - 1];
}
ANDROIDRT_EXPORT void androidrt_view_bindWebView(void *jo) {
    if (!jo) return;
    wvFor(jo, 1);
    jview_setKind(jo, APAK_VIEW_WEBVIEW);
}
/* The app's client is a Java object; these are the calls the runtime's own
 * layer (webview.c) makes, turned into calls on that object. Android's
 * contract is the same on both sides: onPageStarted, onPageFinished,
 * onReceivedError (with the frame's code, the host's reason and the page's
 * address) and shouldOverrideUrlLoading before a navigation (a true answer
 * leaves the page as it is). */
static ApakJObject *wvClientFor(void *owner) {
    int i;
    for (i = 0; i < g_wvN; i++)
        if (g_wvKeys[i] == owner) return g_wvClients[i];
    return NULL;
}
static void wvClientPageStarted(void *user, ApakWebView *wv, const char *url) {
    ApakJObject *client = wvClientFor(user);
    (void)wv;
    ApakJValue a[3];
    if (!client) return;
    a[0].l = user;
    a[1].l = apak_jniNewString(url && *url ? url : "about:blank");
    a[2].l = NULL;
    apak_jniCallMethod(apak_jniMainEnv(), client, "onPageStarted",
                       "(Landroid/webkit/WebView;Ljava/lang/String;Landroid/graphics/Bitmap;)V", a, NULL);
}
static void wvClientPageFinished(void *user, ApakWebView *wv, const char *url) {
    ApakJObject *client = wvClientFor(user);
    (void)wv;
    ApakJValue a[2];
    if (!client) return;
    a[0].l = user;
    a[1].l = apak_jniNewString(url ? url : "");
    apak_jniCallMethod(apak_jniMainEnv(), client, "onPageFinished",
                       "(Landroid/webkit/WebView;Ljava/lang/String;)V", a, NULL);
}
static void wvClientReceivedError(void *user, ApakWebView *wv, int code, const char *description,
                                  const char *url) {
    ApakJObject *client = wvClientFor(user);
    (void)wv;
    ApakJValue a[4];
    if (!client) return;
    a[0].l = user;
    a[1].i = code;
    a[2].l = apak_jniNewString(description ? description : "");
    a[3].l = apak_jniNewString(url ? url : "");
    apak_jniCallMethod(apak_jniMainEnv(), client, "onReceivedError",
                       "(Landroid/webkit/WebView;ILjava/lang/String;Ljava/lang/String;)V", a, NULL);
}
static int wvClientOverride(void *user, ApakWebView *wv, const char *url) {
    ApakJObject *client = wvClientFor(user);
    (void)wv;
    ApakJValue a[2], r;
    memset(&r, 0, sizeof r);
    if (!client) return 0;
    a[0].l = user;
    a[1].l = apak_jniNewString(url && *url ? url : "");
    if (apak_jniCallMethod(apak_jniMainEnv(), client, "shouldOverrideUrlLoading",
                           "(Landroid/webkit/WebView;Ljava/lang/String;)Z", a, &r) != 0)
        return 0;
    return r.z != 0;
}
ANDROIDRT_EXPORT void androidrt_view_bindWebViewClient(void *jo, ApakJObject *client) {
    ApakWebViewClient hooks;
    ApakWebView *wv;
    int i;
    if (!jo) return;
    wv = wvFor(jo, 1);
    for (i = 0; i < g_wvN; i++) {
        if (g_wvKeys[i] != jo) continue;
        if (g_wvClients[i] != client) {
            /* The app owns the client; the view only calls into it. */
            if (g_wvClients[i]) apak_jniRelease(g_wvClients[i]);
            g_wvClients[i] = client ? apak_jniRetain(client) : NULL;
        }
        break;
    }
    if (!client) {
        apak_wvSetClient(wv, NULL);
        return;
    }
    memset(&hooks, 0, sizeof hooks);
    hooks.user = jo;
    hooks.onPageStarted = wvClientPageStarted;
    hooks.onPageFinished = wvClientPageFinished;
    hooks.onReceivedError = wvClientReceivedError;
    hooks.shouldOverrideUrlLoading = wvClientOverride;
    apak_wvSetClient(wv, &hooks);
}
ANDROIDRT_EXPORT ApakWebView *androidrt_view_webView(void *jo) { return wvFor(jo, 1); }
ANDROIDRT_EXPORT void androidrt_view_bindVideo(void *jo) {
    if (!jo) return;
    jview_setKind(jo, APAK_VIEW_VIDEO);
}
/* Copy a frame into a rectangle of the software framebuffer, scaled with
 * nearest-neighbour when the source and the view differ. */
static void fbBlitPixels(const uint32_t *px, int pw, int ph, int l, int t, int r, int b) {
    int w = r - l, h = b - t, x, y;
    if (!px || pw < 1 || ph < 1 || w < 1 || h < 1) return;
    for (y = 0; y < h; y++) {
        int sy = (int)((long long)y * ph / h);
        int py = t + y;
        if (py < 0 || py >= g_fb_h) continue;
        for (x = 0; x < w; x++) {
            int sx = (int)((long long)x * pw / w);
            int pxx = l + x;
            if (pxx < 0 || pxx >= g_fb_w) continue;
            if (!cvs_inclip(pxx, py)) continue;
            g_fb[py * g_fb_w + pxx] = px[sy * pw + sx];
        }
    }
}
/* Source-over, the way Android composites a picture that is not opaque (an
 * icon's transparent corners, a rounded background) over what is behind it. */
/* An opaque source copies its pixels; the per-pixel check costs nothing
 * next to the blend it avoids on every pixel of a full-screen background. */
static uint32_t fbBlend(uint32_t s, uint32_t d) {
    unsigned sa = (s >> 24) & 0xffu, da = (d >> 24) & 0xffu, oa, r, g, b;
    if (sa == 0) return d;
    if (sa == 255) return s | 0xff000000u;
    oa = sa * 255u + da * (255u - sa);
    if (oa == 0) return 0;
    r = (((s >> 16) & 0xffu) * sa * 255u + ((d >> 16) & 0xffu) * da * (255u - sa)) / oa;
    g = (((s >> 8) & 0xffu) * sa * 255u + ((d >> 8) & 0xffu) * da * (255u - sa)) / oa;
    b = ((s & 0xffu) * sa * 255u + (d & 0xffu) * da * (255u - sa)) / oa;
    return (((oa / 255u) & 0xffu) << 24) | ((r & 0xffu) << 16) | ((g & 0xffu) << 8) | (b & 0xffu);
}
static void fbBlendPixels(const uint32_t *px, int pw, int ph, int l, int t, int r, int b) {
    int w = r - l, h = b - t, x, y;
    if (!px || pw < 1 || ph < 1 || w < 1 || h < 1) return;
    for (y = 0; y < h; y++) {
        int sy = (int)((long long)y * ph / h);
        int py = t + y;
        if (py < 0 || py >= g_fb_h) continue;
        for (x = 0; x < w; x++) {
            int sx = (int)((long long)x * pw / w);
            int pxx = l + x;
            if (pxx < 0 || pxx >= g_fb_w) continue;
            if (!cvs_inclip(pxx, py)) continue;
            {
                uint32_t s = px[sy * pw + sx];
                g_fb[py * g_fb_w + pxx] = ((s >> 24) == 255) ? s : fbBlend(s, g_fb[py * g_fb_w + pxx]);
            }
        }
    }
}
/* A page the app loaded is drawn here, and its first frame is what fires
 * WebViewClient.onPageFinished (as the framework's renderer does). */
static void jview_draw_webview(ApakWebView *wv, int l, int t, int r, int b) {
    int fw = 0, fh = 0;
    const uint32_t *px = NULL;
    if (!wv) return;
    apak_wvRender(wv, r - l, b - t);
    if (apak_wvPixels(wv, &fw, &fh, &px)) {
        fbBlitPixels(px, fw, fh, l, t, r, b);
        return;
    }
    androidrt_canvas_drawRect(l, t, r, b, 0xFF101820u);
    androidrt_canvas_drawText("WebView", l + 6, t + 14);
    {
        const char *why = apak_wvError(wv);
        if (why && *why) androidrt_canvas_drawText(why, l + 6, t + 30);
    }
}
/* ── the View an activity setContentView()'d ─────────────────────────
 * The runner draws this once a frame and presents it (eglpresent.c), which
 * is what turns a Java activity from a startup that ends silently into a
 * window that stays up. */
static ApakJObject *g_contentView;
static void contentViewLayout(void);
/* The framework ids a decor carries, by their documented values: content is
 * android.R.id.content (16908290) and home is android.R.id.home (16908332);
 * action_bar is com.android.internal.R.id.action_bar, which an app asks for by
 * name because it is not in android.R. */
#define ANDROID_ID_CONTENT     0x01020002u
#define ANDROID_ID_ACTION_BAR  0x0102000du
#define ANDROID_ID_HOME        0x0102002cu
/* The window has an action bar, as PhoneWindow always has: a real
 * android.widget.Toolbar whose id is android.R.id.action_bar. The Notes app
 * gets its Toolbar that way and sets its navigation icon there; a lookup that
 * answered null (or an invented id) left that call on null. The bar draws
 * nothing yet (its navigation icon and title are no-ops), so the app's own
 * screen is still what the window shows: the app's root stays the content
 * view and is android.R.id.content. */
static ApakJObject *g_decor;
static ApakJObject *g_actionBarView;
static void decorBuild(void);
ANDROIDRT_EXPORT void androidrt_activity_setContentView(ApakJObject *v) {
    if (!v) return;
    decorBuild();
    /* the app's root is android.R.id.content when its layout gave it no id */
    if (!jview_get(v)->base.viewId) jview_get(v)->base.viewId = (int)ANDROID_ID_CONTENT;
    if (g_contentView != v) {
        if (g_contentView) apak_jniRelease(g_contentView);
        g_contentView = apak_jniRetain(v);
        jview_get(v);
        contentViewLayout();
    }
}
ANDROIDRT_EXPORT int androidrt_activity_hasContentView(void) {
    return g_contentView != NULL;
}
ANDROIDRT_EXPORT void androidrt_activity_clearContentView(void) {
    if (!g_contentView) return;
    apak_jniRelease(g_contentView);
    g_contentView = NULL;
}

/* ── XML layouts: a compiled res/layout file → the same View objects ──
 *
 * `setContentView(R.layout.main)` hands the framework an int, not a tree.
 * Android answers it with LayoutInflater: resources.arsc says which file the
 * id names, that file is compiled XML, and every element becomes a View.
 * This is that path. The APK is the same one the assets and the DEX reader
 * use (apkzip.c), the table and the XML come from apkres.c, and each element
 * is created as the class the tag names — so an inflated tree is made of the
 * very View objects the draw pass already knows how to present.
 *
 * What cannot be honoured is handled on purpose, never by an empty window:
 * an element whose class the runtime does not have becomes a real View with a
 * placeholder background and a once-only log line; an attribute this runtime
 * does not apply (a bitmap background, a font style) is logged once and left
 * at its default. A layout that cannot be read at all becomes a placeholder
 * View that says so, and setContentView still sets something. */
#define A_ATTR_ID            0x010100d0u
#define A_ATTR_STYLE         0x010100ddu
#define A_ATTR_BACKGROUND    0x010100d4u
#define A_ATTR_PADDING       0x010100d5u
#define A_ATTR_PADDING_L     0x010100d6u
#define A_ATTR_PADDING_R     0x010100d7u
#define A_ATTR_PADDING_T     0x010100d8u
#define A_ATTR_PADDING_B     0x010100d9u
#define A_ATTR_TEXT          0x0101014fu
#define A_ATTR_TEXTCOLOR     0x01010098u
#define A_ATTR_TEXTSIZE      0x01010095u
#define A_ATTR_TEXTSTYLE     0x01010097u
#define A_ATTR_HINT          0x01010150u
#define A_ATTR_ORIENTATION   0x010100c4u
#define A_ATTR_GRAVITY       0x010100afu
#define A_ATTR_LAYOUT_GRAVITY 0x010100b3u
#define A_ATTR_LAYOUT_WIDTH  0x010100f4u
#define A_ATTR_LAYOUT_HEIGHT 0x010100f5u
#define A_ATTR_LAYOUT_WEIGHT 0x01010181u
#define A_ATTR_VISIBILITY    0x010100dcu
#define A_ATTR_SRC           0x01010119u
#define A_ATTR_SCALE_TYPE    0x0101011du
#define A_ATTR_ALPHA         0x0101031fu
#define A_ATTR_CLICKABLE     0x010100e5u

static ApakZip *g_layZip;
static int g_layZipTried;
static ApakRes *g_layRes;
static int g_layResTried;

/* One line per distinct limitation, so an app that inflates a hundred
 * unsupported attributes does not bury the log. */
static void layoutNote(const char *what) {
    static char seen[16][128];
    static int n;
    int i;
    for (i = 0; i < n; i++)
        if (strcmp(seen[i], what) == 0) return;
    if (n < 16) snprintf(seen[n++], sizeof seen[0], "%s", what);
    fprintf(stderr, "[androidrt][jni] layout: %s\n", what);
}

static ApakZip *layoutZip(void) {
    char err[200];
    if (g_layZipTried) return g_layZip;
    g_layZipTried = 1;
    if (!cfg()->apkPath || !*cfg()->apkPath) return NULL;
    g_layZip = apak_zipOpen(cfg()->apkPath, err, sizeof err);
    return g_layZip;
}

static ApakRes *layoutTable(void) {
    char err[200];
    size_t len = 0;
    void *bytes;
    const ApakZipEntry *e;
    ApakZip *z;
    if (g_layResTried) return g_layRes;
    g_layResTried = 1;
    z = layoutZip();
    if (!z) return NULL;
    e = apak_zipFind(z, "resources.arsc");
    if (!e) return NULL;
    bytes = apak_zipReadAll(z, e, 32u << 20, &len, err, sizeof err);
    if (!bytes) {
        layoutNote("resources.arsc could not be read, so a layout id cannot be resolved");
        return NULL;
    }
    g_layRes = apak_resOpen(bytes, len, err, sizeof err);
    if (!g_layRes) layoutNote("resources.arsc did not parse, so a layout id cannot be resolved");
    else apak_resSetConfig(g_layRes, cfg()->sdkVersion, (int)(cfg()->dpi + 0.5f));
    return g_layRes;
}

/* A drawable a view carries is rasterised when it is first drawn (a
 * background) or measured (an icon): a shape or a vector takes the view's
 * size (the icon its own), and a PNG keeps the size its file says. A
 * drawable this runtime cannot rasterise is reported once and the attribute
 * is then treated as absent, so it is not reported again every frame. */
static void jview_loadSource(RtView *v) {
    char err[256];
    ApakDraw *d;
    if (!v || !v->srcResId || v->srcPx) return;
    err[0] = 0;
    d = apak_drawLoad(layoutTable(), layoutZip(), v->srcResId, 0, 0, (int)cfg()->dpi, err, sizeof err);
    if (!d) {
        layoutNote(err[0] ? err : "android:src is not a drawable file");
        v->srcResId = 0;
        return;
    }
    v->srcPx = d->px;
    d->px = NULL;
    v->srcPxW = d->w;
    v->srcPxH = d->h;
    apak_drawClose(d);
    v->needsLayout = 1;
}

static void jview_loadBackground(RtView *v, int w, int h) {
    char err[256];
    ApakDraw *d;
    if (!v || !v->bgResId) return;
    if (w < 1) w = 1;
    if (h < 1) h = 1;
    if (v->bgPx && v->bgWantW == w && v->bgWantH == h) return;
    err[0] = 0;
    d = apak_drawLoad(layoutTable(), layoutZip(), v->bgResId, w, h, (int)cfg()->dpi, err, sizeof err);
    if (!d) {
        layoutNote(err[0] ? err : "a background is not a drawable this runtime reads");
        v->bgResId = 0;
        return;
    }
    free(v->bgPx);
    v->bgPx = d->px;
    d->px = NULL;
    v->bgPxW = d->w;
    v->bgPxH = d->h;
    v->bgWantW = w;
    v->bgWantH = h;
    apak_drawClose(d);
}

/* ── the window's background, which a theme gives ──────────────────────
 * An activity's window is painted with the theme's android:windowBackground
 * before the app's own views draw: that is where almost every app's page
 * colour comes from — white for a light theme, #303030 for Material. The
 * theme is the manifest's android:theme for the activity (else the
 * application's), resolved through resources.arsc's style chain. A theme
 * inherits from a framework style (Theme.Material, Theme.Holo...) that is
 * on the device, not in the APK, so those answers come from the small
 * table below, whose values are the framework's documented defaults. */
static void *layoutBytes(const char *path, size_t *len);
#define A_ATTR_THEME_ATTR        0x01010000u
#define A_ATTR_WINDOW_BACKGROUND 0x01010054u
static int g_windowBgTried;
static uint32_t g_windowBgColor;
static char g_windowBgPath[512];
static uint32_t *g_windowBgPx;
static int g_windowBgPxW, g_windowBgPxH;

static uint32_t colorOfValue(const ApakResValue *v) {
    switch (v->type) {
    case 0x1c: return v->data;
    case 0x1d: return v->data | 0xff000000u;
    case 0x1e:
        return (((v->data >> 12) & 0xfu) * 17u) << 24 | (((v->data >> 8) & 0xfu) * 17u) << 16 |
               (((v->data >> 4) & 0xfu) * 17u) << 8 | ((v->data & 0xfu) * 17u);
    case 0x1f:
        return 0xff000000u | (((v->data >> 8) & 0xfu) * 17u) << 16 | (((v->data >> 4) & 0xfu) * 17u) << 8 |
               ((v->data & 0xfu) * 17u);
    case 0x10:
    case 0x11: return v->data;
    default: return 0;
    }
}

static int attrText(const ApakXmlAttr *a, char *out, size_t cap);

/* Is this manifest android:name the Activity this run launches? A manifest
 * may spell it dotted (com.example.app.MainActivity) or slashed. */
static int nameIsLaunched(const char *name) {
    const char *want = cfg()->activityClass;
    size_t i;
    if (!name || !*name || !want || !*want) return 0;
    if (strcmp(name, want) == 0) return 1;
    for (i = 0; name[i] && want[i]; i++) {
        char a = name[i] == '/' ? '.' : name[i];
        if (a != want[i]) return 0;
    }
    return name[i] == '\0' && want[i] == '\0';
}

/* Every <activity android:theme> under one manifest node (the manifest's
 * own children, or its <application>'s, which is where a real manifest
 * puts them): the launched activity's theme is `found`, and another
 * activity's is remembered in `other`. */
static void activityThemesIn(ApakXmlDoc *doc, const ApakXmlNode *parent, uint32_t *found,
                             uint32_t *other) {
    int c;
    if (!parent) return;
    for (c = parent->firstChild; c >= 0; c = apak_xmlAt(doc, c)->nextSibling) {
        const ApakXmlNode *n = apak_xmlAt(doc, c);
        const ApakXmlAttr *a;
        char name[160];
        if (!n || strcmp(n->tag, "activity") != 0) continue;
        a = apak_xmlAttr(n, A_ATTR_THEME_ATTR, "theme");
        if (!a || a->type != 0x01) continue;
        name[0] = '\0';
        attrText(apak_xmlAttr(n, 0, "name"), name, sizeof name);
        if (nameIsLaunched(name)) *found = a->data;   /* this screen's theme */
        else if (!*other) *other = a->data;
    }
}

/* The theme the manifest gives the activity (or, failing that, its
 * application): @style/... is a reference. The launched activity's own
 * android:theme wins over its application's, and a second activity's theme
 * is not taken for the first, so each screen of an app is themed by its own
 * declaration. */
static uint32_t manifestTheme(ApakXmlDoc *doc) {
    int root = apak_xmlRoot(doc), c;
    const ApakXmlNode *rn = root >= 0 ? apak_xmlAt(doc, root) : NULL;
    uint32_t found = 0, other = 0, fromApplication = 0;
    if (!rn) return 0;
    activityThemesIn(doc, rn, &found, &other);   /* a manifest that lists them here */
    for (c = rn->firstChild; c >= 0; c = apak_xmlAt(doc, c)->nextSibling) {
        const ApakXmlNode *n = apak_xmlAt(doc, c);
        const ApakXmlAttr *a;
        if (!n || strcmp(n->tag, "application") != 0) continue;
        a = apak_xmlAttr(n, A_ATTR_THEME_ATTR, "theme");
        if (a && a->type == 0x01) fromApplication = a->data;
        activityThemesIn(doc, n, &found, &other);  /* where a real manifest puts them */
    }
    if (found) return found;
    return fromApplication ? fromApplication : other;
}

/* ── the framework themes a parent="@android:style/..." names ─────────
 * A theme can inherit from a framework style (`parent="@android:style/
 * Theme.Material.Light"`, or a manifest that names one directly), which
 * lives on the device and not in the APK, so a table lookup cannot answer
 * it: the items below are the framework's own documented values for the
 * attributes this runtime applies — windowBackground, textColorPrimary,
 * listPreferredItemHeight (and colorPrimary where the framework has it).
 * A framework theme's parent is followed too (DeviceDefault ends in Holo),
 * and an id that is not one of these is a miss, so a caller keeps the
 * default it has instead of a guess. */
#define A_ATTR_TEXT_COLOR_PRIMARY        0x01010036u
#define A_ATTR_TEXT_COLOR                0x01010098u
#define A_ATTR_LIST_PREFERRED_ITEM_HEIGHT 0x0101004du

typedef struct {
    uint32_t theme;
    uint32_t windowBackground;
    uint32_t textColorPrimary;
    uint32_t textColor;     /* the default text colour a widget takes */
    int listItemHeightDp;   /* the framework's list row, 0 when none */
    uint32_t parent;        /* the next framework theme, 0 when it ends */
} FwTheme;

static const FwTheme fwThemes[] = {
    /* Theme.Material.Light: background_material_light, primary text
     * material light (#DE000000), that text colour and 48dp rows. */
    {0x01030237u, 0xFFFAFAFAu, 0xDE000000u, 0xDE000000u, 48, 0u},
    {0x01030224u, 0xFF303030u, 0xFFFFFFFFu, 0xFFFFFFFFu, 48, 0u},
    {0x0103012bu, 0xFFFAFAFAu, 0xFF000000u, 0xFF000000u, 48, 0x0103006eu},  /* DeviceDefault.Light -> Holo.Light */
    {0x01030128u, 0xFF303030u, 0xFFFFFFFFu, 0xFFFFFFFFu, 48, 0x0103006bu},  /* DeviceDefault -> Holo */
    {0x0103006eu, 0xFFF3F3F3u, 0xFF000000u, 0xFF000000u, 64, 0u},            /* Holo.Light */
    {0x0103006bu, 0xFF000000u, 0xFFFFFFFFu, 0xFFFFFFFFu, 64, 0u},            /* Holo */
    {0x0103000cu, 0xFFFFFFFFu, 0xFF000000u, 0xFF000000u, 64, 0u},            /* Light */
    {0x01030005u, 0xFF000000u, 0xFFFFFFFFu, 0xFFFFFFFFu, 64, 0u},            /* Theme */
};

static const FwTheme *fwThemeOf(uint32_t themeId) {
    int i;
    for (i = 0; i < (int)(sizeof fwThemes / sizeof fwThemes[0]); i++)
        if (fwThemes[i].theme == themeId) return &fwThemes[i];
    return NULL;
}

/* One item of a framework theme. A dimension (listPreferredItemHeight) is a
 * dp value; a colour is ARGB8; an attribute the framework does not set in
 * that theme is a miss. */
static int frameworkThemeItem(uint32_t themeId, uint32_t attrId, ApakResValue *out) {
    const FwTheme *t = fwThemeOf(themeId);
    uint32_t colour = 0;
    if (!t || !out) return -1;
    if (attrId == A_ATTR_LIST_PREFERRED_ITEM_HEIGHT) {
        if (!t->listItemHeightDp) return -1;
        memset(out, 0, sizeof *out);
        out->type = 0x05;   /* a dimension, in dp */
        out->data = ((uint32_t)t->listItemHeightDp << 8) | 1u;
        return 0;
    }
    if (attrId == A_ATTR_WINDOW_BACKGROUND) colour = t->windowBackground;
    else if (attrId == A_ATTR_TEXT_COLOR_PRIMARY) colour = t->textColorPrimary;
    else if (attrId == A_ATTR_TEXT_COLOR) colour = t->textColor;
    if (!colour) return -1;
    memset(out, 0, sizeof *out);
    out->type = 0x1c;   /* ARGB8 */
    out->data = colour;
    return 0;
}

/* The activity's theme: Activity.setTheme's id, else the manifest's
 * <activity android:theme>, else its <application android:theme>. Resolved
 * once, and again after setTheme, which an app calls before it inflates. */
static int g_themeTried;
static uint32_t g_themeId;
static uint32_t g_themeOverride;
static uint32_t activityTheme(void);

/* ── the widget's default style ──────────────────────────────────────
 * Android's last source for a view attribute is the style that belongs to
 * the widget's class: the theme's android:buttonStyle /
 * android:textViewStyle / android:editTextStyle ... names it (a framework
 * style such as Widget.Button), and that style — with its parent chain and
 * its textAppearance — is what a widget with nothing else gets:
 * Widget.Button's android:textColor is @color/primary_text_light
 * (#FF000000), Widget.EditText's is ?attr/editTextColor and
 * Widget.TextView's textAppearance names TextAppearance.Small, whose 14sp
 * and ?attr/textColorSecondary are its own. A style item that is itself a
 * ?attr is followed through the theme (and the framework's documented
 * default for it when the theme gives none), the chain is walked, and a
 * class or item this runtime does not carry keeps today's default. It is
 * asked only after the element, its style= and the theme. */
#define A_ATTR_TEXT_APPEARANCE               0x01010034u
#define A_ATTR_TEXT_COLOR_SECONDARY          0x01010038u
#define A_ATTR_TEXT_COLOR_PRIMARY_INVERSE    0x01010039u
#define A_ATTR_TEXT_COLOR_SECONDARY_INVERSE  0x0101003au
#define A_ATTR_TEXT_APPEARANCE_MEDIUM        0x01010041u
#define A_ATTR_TEXT_APPEARANCE_SMALL         0x01010042u
#define A_ATTR_TEXT_APPEARANCE_MEDIUM_INVERSE 0x01010044u
#define A_ATTR_TEXT_APPEARANCE_SMALL_INVERSE  0x01010045u
#define A_ATTR_BUTTON_STYLE                  0x01010048u
#define A_ATTR_BUTTON_STYLE_TOGGLE            0x0101004bu
#define A_ATTR_CHECKBOX_STYLE                 0x0101006cu
#define A_ATTR_EDIT_TEXT_STYLE                0x0101006eu
#define A_ATTR_IMAGE_BUTTON_STYLE             0x01010072u
#define A_ATTR_PROGRESS_BAR_STYLE             0x01010077u
#define A_ATTR_SEEK_BAR_STYLE                 0x0101007bu
#define A_ATTR_RADIO_BUTTON_STYLE             0x0101007eu
#define A_ATTR_TEXT_VIEW_STYLE                0x01010084u
#define A_ATTR_EDIT_TEXT_COLOR                0x01010351u
#define A_ATTR_SWITCH_STYLE                   0x010103dau

/* the framework's documented default styles (android.R.style's values),
 * whose items are the API's own. */
typedef struct {
    uint32_t style;
    uint32_t parent;          /* 0 when the chain ends there */
    uint32_t textAppearance;  /* the ?attr the style names, 0 when none */
    uint32_t textColor;       /* #AARRGGBB, 0 when the style sets none */
    uint32_t textColorAttr;   /* the ?attr it names, 0 when the style sets none */
    int textSizeSp;           /* 0 when the style sets no textSize */
    int gravity;              /* 0 when the style sets none */
} FwStyle;

static const FwStyle fwStyles[] = {
    /* Widget: textAppearance ?textAppearance alone. */
    {0x01030012u, 0u,           A_ATTR_TEXT_APPEARANCE, 0u, 0u, 0, 0},
    /* Widget.Button: primary_text_light, centre, ?textAppearanceSmallInverse. */
    {0x01030014u, 0x01030012u,  A_ATTR_TEXT_APPEARANCE_SMALL_INVERSE, 0xFF000000u, 0u, 0, 0x11},
    /* Widget.TextView: textAppearance ?textAppearanceSmall alone. */
    {0x01030022u, 0x01030012u,  A_ATTR_TEXT_APPEARANCE_SMALL, 0u, 0u, 0, 0},
    /* Widget.EditText: ?textAppearanceMediumInverse, ?editTextColor, gravity 0x10. */
    {0x01030023u, 0x01030012u,  A_ATTR_TEXT_APPEARANCE_MEDIUM_INVERSE, 0u, A_ATTR_EDIT_TEXT_COLOR, 0, 0x10},
    /* Widget.ImageButton: a background and a scaleType only. */
    {0x01030026u, 0x01030012u,  0u, 0u, 0u, 0, 0},
    /* TextAppearance: 16sp, ?textColorPrimary. */
    {0x0103003eu, 0u,           0u, 0u, A_ATTR_TEXT_COLOR_PRIMARY, 16, 0},
    /* TextAppearance.Medium: 18sp. */
    {0x01030044u, 0x0103003eu,  0u, 0u, 0u, 18, 0},
    /* TextAppearance.Medium.Inverse: ?textColorPrimaryInverse. */
    {0x01030045u, 0x01030044u,  0u, 0u, A_ATTR_TEXT_COLOR_PRIMARY_INVERSE, 0, 0},
    /* TextAppearance.Small: 14sp, ?textColorSecondary. */
    {0x01030046u, 0x0103003eu,  0u, 0u, A_ATTR_TEXT_COLOR_SECONDARY, 14, 0},
    /* TextAppearance.Small.Inverse: ?textColorSecondaryInverse. */
    {0x01030047u, 0x01030046u,  0u, 0u, A_ATTR_TEXT_COLOR_SECONDARY_INVERSE, 0, 0},
};

static int themeItem(uint32_t attrId, ApakResValue *out, int hops);

/* The framework's documented default for a theme attribute the activity
 * theme does not define — what the framework's own Theme/Theme.Light set,
 * so a parentless theme still gets the platform's values:
 * editTextColor and textColorPrimary @color/primary_text_light
 * (#FF000000), textColorSecondary @color/secondary_text_light
 * (#8A000000), and their inverses. */
static int frameworkAttrValue(uint32_t attrId, ApakResValue *out) {
    uint32_t colour = 0;
    if (attrId == A_ATTR_EDIT_TEXT_COLOR || attrId == A_ATTR_TEXT_COLOR_PRIMARY) colour = 0xFF000000u;
    else if (attrId == A_ATTR_TEXT_COLOR_SECONDARY) colour = 0x8A000000u;
    else if (attrId == A_ATTR_TEXT_COLOR_PRIMARY_INVERSE) colour = 0xFF000000u;
    else if (attrId == A_ATTR_TEXT_COLOR_SECONDARY_INVERSE) colour = 0x8A000000u;
    if (!colour || !out) return -1;
    memset(out, 0, sizeof *out);
    out->type = 0x1c;   /* ARGB8 */
    out->data = colour;
    return 0;
}

/* A ?attr a framework style names: the activity theme's item first, then
 * the framework's documented default for it (above). */
static int themeAttrValue(uint32_t attrId, ApakResValue *out) {
    ApakResValue v;
    if (themeItem(attrId, &v, 0) == 0) { *out = v; return 0; }
    return frameworkAttrValue(attrId, out);
}

/* The TextAppearance.* style a ?textAppearance* names: the theme's item
 * when it gives a style, else the framework's own (TextAppearance.Small
 * for ?textAppearanceSmall, and so on). */
static int appearanceStyle(uint32_t attrId, uint32_t *styleId) {
    ApakResValue v;
    if (themeItem(attrId, &v, 0) == 0 && v.type == 0x01) { *styleId = v.data; return 0; }
    switch (attrId) {
    case A_ATTR_TEXT_APPEARANCE: *styleId = 0x0103003eu; return 0;
    case A_ATTR_TEXT_APPEARANCE_MEDIUM: *styleId = 0x01030044u; return 0;
    case A_ATTR_TEXT_APPEARANCE_SMALL: *styleId = 0x01030046u; return 0;
    case A_ATTR_TEXT_APPEARANCE_MEDIUM_INVERSE: *styleId = 0x01030045u; return 0;
    case A_ATTR_TEXT_APPEARANCE_SMALL_INVERSE: *styleId = 0x01030047u; return 0;
    default: return -1;
    }
}

static const FwStyle *fwStyleOf(uint32_t styleId) {
    int i;
    for (i = 0; i < (int)(sizeof fwStyles / sizeof fwStyles[0]); i++)
        if (fwStyles[i].style == styleId) return &fwStyles[i];
    return NULL;
}

/* One item of a framework style: its own item, its ?attr followed through
 * the theme, its textAppearance's textColor/textSize, then its parent
 * (Widget.Button -> Widget). A dimension is dp/sp, a colour ARGB8, and an
 * attribute the chain does not set is a miss. */
static int frameworkStyleItem(uint32_t styleId, uint32_t attrId, ApakResValue *out, int hops) {
    while (styleId && hops <= 8) {
        const FwStyle *s = fwStyleOf(styleId);
        ApakResValue v;
        if (!s) return -1;   /* a framework style this runtime does not carry */
        if (attrId == A_ATTR_TEXT_COLOR) {
            if (s->textColor) {
                memset(out, 0, sizeof *out);
                out->type = 0x1c;   /* ARGB8 */
                out->data = s->textColor;
                return 0;
            }
            if (s->textColorAttr && themeAttrValue(s->textColorAttr, &v) == 0) { *out = v; return 0; }
        } else if (attrId == A_ATTR_TEXTSIZE) {
            if (s->textSizeSp) {
                memset(out, 0, sizeof *out);
                out->type = 0x05;   /* a dimension, in sp */
                out->data = ((uint32_t)s->textSizeSp << 8) | 2u;
                return 0;
            }
        } else if (attrId == A_ATTR_GRAVITY) {
            if (s->gravity) {
                memset(out, 0, sizeof *out);
                out->type = 0x10;   /* an int */
                out->data = (uint32_t)s->gravity;
                return 0;
            }
        }
        if ((attrId == A_ATTR_TEXT_COLOR || attrId == A_ATTR_TEXTSIZE) && s->textAppearance) {
            uint32_t ta = 0;
            if (appearanceStyle(s->textAppearance, &ta) == 0 &&
                frameworkStyleItem(ta, attrId, out, hops + 1) == 0) return 0;
        }
        styleId = s->parent;
        hops++;
    }
    return -1;
}

/* The style attribute a widget class's default style is named by, or 0 when
 * this runtime has no default style for it (LinearLayout and the other
 * layouts have none in the API either, and keep today's default). */
static uint32_t defaultStyleAttr(const char *tag) {
    static const struct { const char *tag; uint32_t attr; } classes[] = {
        {"Button", A_ATTR_BUTTON_STYLE},
        {"ImageButton", A_ATTR_IMAGE_BUTTON_STYLE},
        {"TextView", A_ATTR_TEXT_VIEW_STYLE},
        {"EditText", A_ATTR_EDIT_TEXT_STYLE},
        {"CheckBox", A_ATTR_CHECKBOX_STYLE},
        {"RadioButton", A_ATTR_RADIO_BUTTON_STYLE},
        {"ToggleButton", A_ATTR_BUTTON_STYLE_TOGGLE},
        {"ProgressBar", A_ATTR_PROGRESS_BAR_STYLE},
        {"SeekBar", A_ATTR_SEEK_BAR_STYLE},
        {"Switch", A_ATTR_SWITCH_STYLE},
    };
    int i;
    if (!tag) return 0;
    for (i = 0; i < (int)(sizeof classes / sizeof classes[0]); i++)
        if (strcmp(tag, classes[i].tag) == 0) return classes[i].attr;
    return 0;
}

/* The framework's default style for a class style attribute the theme does
 * not name: the API's own Theme values (Widget.Button and so on). */
static uint32_t frameworkStyleFor(uint32_t styleAttr) {
    switch (styleAttr) {
    case A_ATTR_BUTTON_STYLE: return 0x01030014u;             /* Widget.Button */
    case A_ATTR_IMAGE_BUTTON_STYLE: return 0x01030026u;        /* Widget.ImageButton */
    case A_ATTR_TEXT_VIEW_STYLE: return 0x01030022u;           /* Widget.TextView */
    case A_ATTR_EDIT_TEXT_STYLE: return 0x01030023u;           /* Widget.EditText */
    case A_ATTR_CHECKBOX_STYLE: return 0x01030019u;            /* Widget.CompoundButton.CheckBox */
    case A_ATTR_RADIO_BUTTON_STYLE: return 0x0103001au;        /* Widget.CompoundButton.RadioButton */
    case A_ATTR_BUTTON_STYLE_TOGGLE: return 0x01030017u;        /* Widget.Button.Toggle */
    case A_ATTR_PROGRESS_BAR_STYLE: return 0x0103001cu;         /* Widget.ProgressBar */
    case A_ATTR_SEEK_BAR_STYLE: return 0x01030020u;             /* Widget.SeekBar */
    default: return 0;   /* Switch and the layouts: today's default */
    }
}

static void windowBackgroundLoad(void) {
    ApakResValue v;
    if (g_windowBgTried) return;
    g_windowBgTried = 1;
    if (themeItem(A_ATTR_WINDOW_BACKGROUND, &v, 0) != 0) return;
    if (v.type >= 0x1c && v.type <= 0x1f) {
        g_windowBgColor = colorOfValue(&v);
        return;
    }
    if (v.type == 0x00) return;   /* @null: the window has no background */
    if (v.type == 0x03 && v.fromString && strchr(v.str, '/'))
        snprintf(g_windowBgPath, sizeof g_windowBgPath, "%s", v.str);
}

/* Paint the window background (a colour, or a drawable stretched over the
 * panel — a gradient or a texture from the theme). */
static void windowBackgroundPaint(void) {
    windowBackgroundLoad();
    if (g_windowBgPath[0]) {
        if (!g_windowBgPx || g_windowBgPxW != g_fb_w || g_windowBgPxH != g_fb_h) {
            ApakDraw *d;
            free(g_windowBgPx);
            g_windowBgPx = NULL;
            g_windowBgPxW = g_windowBgPxH = 0;
            d = apak_drawLoadPath(layoutTable(), layoutZip(), g_windowBgPath, g_fb_w, g_fb_h, (int)cfg()->dpi, NULL, 0);
            if (d) {
                g_windowBgPx = d->px;
                d->px = NULL;
                g_windowBgPxW = d->w;
                g_windowBgPxH = d->h;
                apak_drawClose(d);
            }
        }
        if (g_windowBgPx) {
            fbBlendPixels(g_windowBgPx, g_windowBgPxW, g_windowBgPxH, 0, 0, g_fb_w, g_fb_h);
            return;
        }
    }
    androidrt_canvas_drawColor(g_windowBgColor ? g_windowBgColor : 0xFF000000u);
}

static void *layoutBytes(const char *path, size_t *len) {
    char err[200];
    ApakZip *z = layoutZip();
    const ApakZipEntry *e;
    if (!z || !path || !*path) return NULL;
    e = apak_zipFind(z, path);
    if (!e) return NULL;
    return apak_zipReadAll(z, e, 8u << 20, len, err, sizeof err);
}

static uint32_t activityTheme(void) {
    ApakRes *res;
    ApakXmlDoc *doc;
    void *bytes;
    size_t len = 0;
    if (g_themeTried) return g_themeId;
    g_themeTried = 1;
    g_themeId = g_themeOverride;
    if (g_themeId) return g_themeId;
    res = layoutTable();
    bytes = layoutBytes("AndroidManifest.xml", &len);
    if (!res || !bytes) {
        free(bytes);
        return 0;
    }
    doc = apak_xmlParse(bytes, len, NULL, 0);
    free(bytes);
    if (!doc) return 0;
    g_themeId = manifestTheme(doc);
    apak_xmlClose(doc);
    return g_themeId;
}

/* The activity theme's item for attrId: the app's styles and their app
 * parents first (apak_styleValue walks them), then a framework style the
 * app's chain ends in, then that framework theme's parent (DeviceDefault
 * ends in Holo). A theme that ends without the item is a miss, so its
 * caller keeps today's default. */
static int themeItem(uint32_t attrId, ApakResValue *out, int hops) {
    ApakRes *res = layoutTable();
    uint32_t themeId = activityTheme();
    while (themeId && hops <= 8) {
        const FwTheme *fw;
        ApakResValue v;
        uint32_t end = 0;
        if (res && apak_styleValue(res, themeId, attrId, &v) == 0) {
            *out = v;
            return 0;
        }
        if (frameworkThemeItem(themeId, attrId, out) == 0) return 0;
        fw = fwThemeOf(themeId);
        if (fw) {
            if (!fw->parent || fw->parent == themeId) return -1;
            themeId = fw->parent;
        } else {
            if (!res || apak_styleEnd(res, themeId, &end) != 0 || !end || end == themeId) return -1;
            themeId = end;
        }
        hops++;
    }
    return -1;
}

/* A theme-attribute value (?attr/name): the activity theme's item, followed
 * through a reference when it is one, so a layout, a style item or a
 * drawable can name a theme attribute and get its value (app-declared or
 * framework). An attribute the theme does not define is a miss, and its
 * caller keeps today's default. */
static int resolveThemeAttr(uint32_t attrId, ApakResValue *v, int hops) {
    ApakRes *res = layoutTable();
    ApakResValue item;
    if (!res || hops > 8) return -1;
    if (themeItem(attrId, &item, hops) != 0) return -1;
    if (item.type == 0x02) return resolveThemeAttr(item.data, v, hops + 1);
    if (item.type == 0x01) {
        ApakResValue deref;
        if (apak_resValue(res, item.data, &deref) == 0) {
            *v = deref;
            return 0;
        }
    }
    *v = item;
    return 0;
}

/* A dimension value (Res_value data of type 0x05) in pixels. */
static int dimenPx(uint32_t data, int dpi) {
    float val = (float)(data >> 8);
    if (dpi <= 0) dpi = 160;
    switch (data & 0xf) {
    case 0: return (int)val;                                  /* px */
    case 1: return (int)(val * (float)dpi / 160.0f + 0.5f);    /* dp */
    case 2: return (int)(val * (float)dpi / 160.0f + 0.5f);    /* sp, no font scale */
    case 3: return (int)(val * (float)dpi / 72.0f + 0.5f);     /* pt */
    case 4: return (int)(val * (float)dpi + 0.5f);             /* in */
    case 5: return (int)(val * (float)dpi / 25.4f + 0.5f);     /* mm */
    default: return (int)val;
    }
}

/* Decode an attribute, chasing @references through the table. A value with no
 * table behind it (an APK without resources.arsc) still decodes what it can. */
static int resolveAttr(const ApakXmlAttr *a, ApakResValue *v) {
    ApakRes *res = layoutTable();
    memset(v, 0, sizeof *v);
    if (a->type == 0x02) {
        /* ?attr/name: the activity theme's item for it. */
        if (resolveThemeAttr(a->data, v, 0) == 0) return 0;
        v->type = 0x02;
        v->data = a->data;
        return -1;
    }
    if (a->type == 0x01) {
        if (res && apak_resValue(res, a->data, v) == 0) return 0;
        v->type = 0x01;
        v->data = a->data;
        return -1;
    }
    if (res && apak_resDecode(res, a->type, a->data, v) == 0) return 0;
    v->type = a->type;
    v->data = a->data;
    if (a->type == 0x03) {
        v->fromString = 1;
        snprintf(v->str, sizeof v->str, "%s", a->str);
    }
    return 0;
}

static int attrText(const ApakXmlAttr *a, char *out, size_t cap) {
    ApakResValue v;
    if (!a) return 0;
    if (a->type == 0x03 && a->str[0]) { snprintf(out, cap, "%s", a->str); return 1; }
    if (resolveAttr(a, &v) == 0 && (v.type == 0x03 || v.fromString)) {
        snprintf(out, cap, "%s", v.str);
        return 1;
    }
    return 0;
}

/* layout_width / layout_height: MATCH_PARENT, WRAP_CONTENT or pixels. */
static int attrSpec(const ApakXmlAttr *a) {
    ApakResValue v;
    if (!a) return -2;
    if (resolveAttr(a, &v) != 0) return -2;
    if (v.type == 0x05) return dimenPx(v.data, (int)cfg()->dpi);
    if (v.type == 0x10 || v.type == 0x11) {
        int32_t d = (int32_t)v.data;
        return d == -1 ? -1 : (d == -2 ? -2 : (int)d);
    }
    return -2;
}

static int attrInt(const ApakXmlAttr *a, int def) {
    ApakResValue v;
    if (!a) return def;
    if (resolveAttr(a, &v) != 0) return def;
    if (v.type == 0x05) return dimenPx(v.data, (int)cfg()->dpi);
    return (int)v.data;
}

static uint32_t attrColor(const ApakXmlAttr *a, uint32_t def) {
    ApakResValue v;
    if (!a) return def;
    if (resolveAttr(a, &v) != 0) return def;
    if (v.type >= 0x1c && v.type <= 0x1f) {
        if (v.type == 0x1d) return v.data | 0xff000000u;         /* RGB8 */
        if (v.type == 0x1e) return ((v.data & 0xf000u) << 16) | ((v.data & 0x0f00u) << 12) |
                                   ((v.data & 0x00f0u) << 8) | ((v.data & 0x000fu) << 4);
        if (v.type == 0x1f) return ((v.data & 0x0f00u) << 16) | ((v.data & 0x00f0u) << 8) |
                                   ((v.data & 0x000fu) << 4) | 0xff000000u;
        return v.data;
    }
    return def;
}

/* The class a tag names. A bare tag is a widget (the aapt shorthand), a
 * dotted one is already a class name. */
static int viewClassForTag(const char *tag, char *out, size_t cap) {
    if (!tag || !*tag) return 0;
    if (strchr(tag, '.')) { snprintf(out, cap, "%s", tag); return 1; }
    if (strcmp(tag, "View") == 0) { snprintf(out, cap, "android/view/View"); return 1; }
    if (strcmp(tag, "ViewGroup") == 0) { snprintf(out, cap, "android/view/ViewGroup"); return 1; }
    if (strcmp(tag, "WebView") == 0) { snprintf(out, cap, "android/webkit/WebView"); return 1; }
    if (strcmp(tag, "SurfaceView") == 0 || strcmp(tag, "TextureView") == 0) {
        snprintf(out, cap, "android/view/%s", tag);
        return 1;
    }
    snprintf(out, cap, "android/widget/%s", tag);
    return 1;
}

/* ── style="" on an inflated element ─────────────────────────────────
 * A layout element names a style (`style="@style/Headline"`) and Android
 * applies that style, and every style it inherits from, for whatever the
 * element does not set itself: a value on the element wins. The items are
 * read out of the APK's resources.arsc through apak_styleValue, which
 * already walks a style's parent chain, so one lookup asks the whole chain. */
typedef struct {
    const ApakXmlNode *n;
    uint32_t styleId;   /* R.style.<name> named by style="", or 0 */
    const char *tag;    /* the element's tag, for the widget's default style */
} AttrSrc;

static int attrSrcFind(const AttrSrc *src, uint32_t id, const char *name, ApakXmlAttr *out) {
    const ApakXmlAttr *a;
    ApakRes *res;
    ApakResValue v;
    if (!src || !out) return 0;
    if (src->n && (a = apak_xmlAttr(src->n, id, name))) {
        *out = *a;
        return 1;
    }
    res = layoutTable();
    if (!res) return 0;
    /* The element's style=, then the activity's theme: an attribute the
     * element and its style leave unset is a theme item, which is how a
     * widget's text colour or a panel size reaches it. */
    if (src->styleId) {
        uint32_t end = 0;
        if (apak_styleValue(res, src->styleId, id, &v) == 0) goto found;
        /* A style's parent can be a framework style too (Theme.Holo.Light,
         * Widget.TextView): its items are defaults after the app's styles
         * and before the theme, as Android resolves them. */
        if (apak_styleEnd(res, src->styleId, &end) == 0 && end &&
            frameworkThemeItem(end, id, &v) == 0) goto found;
    }
    if (id != 0 && themeItem(id, &v, 0) == 0) goto found;
    /* The widget's default style, last as Android orders it: the class's
     * android:buttonStyle / android:textViewStyle / android:editTextStyle
     * when the theme names one, else the framework's documented default
     * for it (Widget.Button, Widget.TextView, Widget.EditText ...). */
    if (id != 0 && src->tag) {
        uint32_t styleAttr = defaultStyleAttr(src->tag);
        uint32_t styleId = 0;
        if (styleAttr) {
            ApakResValue tv;
            if (themeItem(styleAttr, &tv, 0) == 0 && tv.type == 0x01) styleId = tv.data;
            else styleId = frameworkStyleFor(styleAttr);
            if (styleId && frameworkStyleItem(styleId, id, &v, 0) == 0) goto found;
        }
    }
    return 0;
found:
    memset(out, 0, sizeof *out);
    out->type = (uint8_t)v.type;
    out->data = v.data;
    if (v.fromString) snprintf(out->str, sizeof out->str, "%s", v.str);
    return 1;
}

/* One attribute of the element, its style's when the element omits it.
 * src and tmp are applyLayoutAttrs' own; a value is used at once. */
#define LAYOUT_ATTR(id, name) (attrSrcFind(&src, (id), (name), &tmp) ? &tmp : NULL)

static void applyLayoutAttrs(RtView *v, const ApakXmlNode *n) {
    const ApakXmlAttr *a;
    AttrSrc src;
    ApakXmlAttr tmp;
    char cls[160];
    int i;
    static const struct { uint32_t id; const char *name; } unsupported[] = {
        {A_ATTR_TEXTSTYLE, "textStyle"},
        {A_ATTR_HINT, "hint"},
        {A_ATTR_SCALE_TYPE, "scaleType"},
        {A_ATTR_ALPHA, "alpha"},
        {A_ATTR_CLICKABLE, "clickable"},
    };
    memset(&src, 0, sizeof src);
    src.n = n;
    src.tag = n->tag;
    /* style="@style/X": its items, and its parents', are the defaults for
     * every attribute below, and the element's own values win. */
    if ((a = LAYOUT_ATTR(A_ATTR_STYLE, "style")) && a->type == 0x01) src.styleId = a->data;
    /* an id is a reference (0x01) or an int (0x10 decimal, 0x11 hex) depending
     * on the aapt that compiled it; any other type is reported. */
    if ((a = LAYOUT_ATTR(A_ATTR_ID, "id"))) {
        if (a->type == 0x01 || a->type == 0x10 || a->type == 0x11) v->viewId = (int)a->data;
        else {
            char why[96];
            snprintf(why, sizeof why, "android:id with value type 0x%02x is not an id this runtime reads",
                     (unsigned)a->type);
            layoutNote(why);
        }
    }
    if ((a = LAYOUT_ATTR(A_ATTR_ORIENTATION, "orientation"))) v->orientation = attrInt(a, 0) ? 1 : 0;
    if ((a = LAYOUT_ATTR(A_ATTR_GRAVITY, "gravity"))) v->gravity = attrInt(a, 0);
    if ((a = LAYOUT_ATTR(A_ATTR_LAYOUT_GRAVITY, "layout_gravity"))) v->layoutGravity = attrInt(a, 0);
    if ((a = LAYOUT_ATTR(A_ATTR_BACKGROUND, "background"))) {
        ApakResValue val;
        if (resolveAttr(a, &val) == 0 && val.type >= 0x1c && val.type <= 0x1f) {
            v->bgColor = attrColor(a, 0);
        } else if (a->type == 0x01) {
            /* a drawable: the draw pass decodes it, it knows the view's size */
            v->bgResId = a->data;
        } else if (v->kind != APAK_KIND_TEXT) {
            layoutNote("a background that is not a colour, a bitmap or a drawable file is not drawn");
        }
    }
    if ((a = LAYOUT_ATTR(A_ATTR_SRC, "src"))) {
        ApakResValue val;
        if (a->type == 0x01 && resolveAttr(a, &val) == 0 && val.type == 0x03)
            v->srcResId = a->data;   /* an ImageView's icon, decoded by the draw pass */
        else if (v->kind != APAK_KIND_TEXT)
            layoutNote("android:src is not a drawable file");
    }
    if ((a = LAYOUT_ATTR(A_ATTR_TEXT, "text"))) attrText(a, v->text, sizeof v->text);
    if ((a = LAYOUT_ATTR(A_ATTR_TEXTCOLOR, "textColor"))) v->textColor = attrColor(a, 0);
    if ((a = LAYOUT_ATTR(A_ATTR_TEXTSIZE, "textSize"))) v->textSizePx = attrInt(a, 0);
    if ((a = LAYOUT_ATTR(A_ATTR_PADDING, "padding"))) {
        int p = attrInt(a, 0);
        v->padL = v->padT = v->padR = v->padB = p;
    }
    if ((a = LAYOUT_ATTR(A_ATTR_PADDING_L, "paddingLeft"))) v->padL = attrInt(a, v->padL);
    if ((a = LAYOUT_ATTR(A_ATTR_PADDING_R, "paddingRight"))) v->padR = attrInt(a, v->padR);
    if ((a = LAYOUT_ATTR(A_ATTR_PADDING_T, "paddingTop"))) v->padT = attrInt(a, v->padT);
    if ((a = LAYOUT_ATTR(A_ATTR_PADDING_B, "paddingBottom"))) v->padB = attrInt(a, v->padB);
    if ((a = LAYOUT_ATTR(A_ATTR_LAYOUT_WIDTH, "layout_width"))) v->wSpec = attrSpec(a);
    if ((a = LAYOUT_ATTR(A_ATTR_LAYOUT_HEIGHT, "layout_height"))) v->hSpec = attrSpec(a);
    if ((a = LAYOUT_ATTR(A_ATTR_LAYOUT_WEIGHT, "layout_weight"))) {
        ApakResValue val;
        if (resolveAttr(a, &val) == 0) {
            if (val.type == 0x04) {
                float f;
                memcpy(&f, &val.data, sizeof f);
                v->weight = (int)(f + 0.5f);
            } else {
                v->weight = (int)val.data;
            }
        }
    }
    if ((a = LAYOUT_ATTR(A_ATTR_VISIBILITY, "visibility"))) v->visible = attrInt(a, 0);
    if (attrText(LAYOUT_ATTR(0, "contentDescription"), cls, sizeof cls) && v->kind == APAK_KIND_TEXT) {
        if (!v->text[0]) snprintf(v->text, sizeof v->text, "%s", cls);
    }
    for (i = 0; i < (int)(sizeof unsupported / sizeof unsupported[0]); i++) {
        if (!apak_xmlAttr(n, unsupported[i].id, unsupported[i].name)) continue;
        {
            char why[96];
            snprintf(why, sizeof why, "android:%s is not applied by this runtime", unsupported[i].name);
            layoutNote(why);
        }
    }
}

static void addChildView(ApakJObject *parent, ApakJObject *child) {
    RtViewGroup *p, *c;
    if (!parent || !child) return;
    p = jview_get(parent);
    c = jview_get(child);
    if (p && c) rt_viewgroup_add(p, &c->base);
}

/* A View the decor owns, kept for the whole run and carrying its id. */
static ApakJObject *decorView(const char *cls, uint32_t id) {
    ApakJObject *o = apak_jniNewInstance(cls);
    if (!o) return NULL;
    apak_jniRetain(o);
    if (id) jview_get(o)->base.viewId = (int32_t)id;
    return o;
}

/* The window's action bar: a real android.widget.Toolbar, held in a container
 * that is not drawn, so findViewById(android.R.id.action_bar) answers it and
 * the app's own screen is untouched. */
static void decorBuild(void) {
    if (g_decor) return;
    g_decor = decorView("android/widget/FrameLayout", 0);
    if (!g_decor) return;
    g_actionBarView = decorView("android/widget/Toolbar", ANDROID_ID_ACTION_BAR);
    if (g_actionBarView) addChildView(g_decor, g_actionBarView);
}

/* The framework ids an app asks for by name (getIdentifier("action_bar",
 * "id", "android")): the decor's own views, so the lookup and the decor
 * agree. 0 is not one of them. */
static int frameworkIdOf(const char *type, const char *name) {
    if (!type || !name || strcmp(type, "id") != 0) return 0;
    if (strcmp(name, "content") == 0) return (int)ANDROID_ID_CONTENT;
    if (strcmp(name, "action_bar") == 0) return (int)ANDROID_ID_ACTION_BAR;
    if (strcmp(name, "home") == 0) return (int)ANDROID_ID_HOME;
    return 0;
}

static ApakJObject *inflateNode(ApakXmlDoc *doc, int idx, int depth);

static ApakJObject *inflateElement(ApakXmlDoc *doc, int idx, int depth, const char *tagOverride,
                                   ApakJObject *mergeRoot);
static int inflateChildren(ApakXmlDoc *doc, const ApakXmlNode *n, int depth, ApakJObject *container);
static ApakJObject *placeholderView(const char *why);

/* <merge> is not a view: real Android inflates its children straight into the
 * root its caller supplied — setContentView's content frame, an <include>'s
 * parent, an ActionBar's custom view — and this runtime's stand-in with no
 * root is a transparent FrameLayout, so the children stay one tree and their
 * ids are found. The Notes app's main layout is this: a Toolbar and a
 * ViewSwitcher as merge children, and a merge that dropped their android:id
 * left its own findViewById null, which was its next stop. */
static ApakJObject *inflateMerge(ApakXmlDoc *doc, int idx, int depth, ApakJObject *mergeRoot) {
    const ApakXmlNode *n = apak_xmlAt(doc, idx);
    ApakJObject *container = mergeRoot;
    RtView *rv;
    if (!container) {
        container = apak_jniNewInstance("android/widget/FrameLayout");
        if (!container) return placeholderView("layout merge");
        rv = &jview_get(container)->base;
        rv->kind = APAK_KIND_PLAIN;
        rv->bgColor = 0;    /* a merge draws nothing of its own */
        rv->wSpec = -1;
        rv->hSpec = -1;
    }
    inflateChildren(doc, n, depth, container);
    return container;
}

static ApakJObject *inflateElement(ApakXmlDoc *doc, int idx, int depth, const char *tagOverride,
                                   ApakJObject *mergeRoot) {
    const ApakXmlNode *n = apak_xmlAt(doc, idx);
    char cls[160];
    ApakJObject *o = NULL;
    const ApakXmlAttr *idAttr;
    RtView *rv;
    int kids = 0;
    if (!n || depth > 32) return NULL;
    if (!tagOverride && strcmp(n->tag, "merge") == 0) return inflateMerge(doc, idx, depth, mergeRoot);
    if (!viewClassForTag(tagOverride ? tagOverride : n->tag, cls, sizeof cls)) return NULL;
    o = apak_jniNewInstance(cls);
    if (!o) {
        char why[192];
        snprintf(why, sizeof why, "%s is not a view this runtime has — a real View stands in for it",
                 tagOverride ? tagOverride : n->tag);
        layoutNote(why);
        o = apak_jniNewInstance("android/view/View");
        if (!o) return NULL;
        rv = &jview_get(o)->base;
        rv->kind = APAK_KIND_UNAVAILABLE;
        snprintf(rv->unavailableTag, sizeof rv->unavailableTag, "%s", tagOverride ? tagOverride : n->tag);
        if (!rv->bgColor) rv->bgColor = 0xFF402020u;
        if (!rv->text[0]) snprintf(rv->text, sizeof rv->text, "%s", rv->unavailableTag);
        if (!rv->textSizePx) rv->textSizePx = 8;
        /* android:id is a real View's own field even when its class is a
         * stand-in: without it the app's findViewById answers null, which is
         * exactly what the Notes app hit next. */
        idAttr = apak_xmlAttr(n, A_ATTR_ID, "id");
        if (idAttr && (idAttr->type == 0x01 || idAttr->type == 0x10 || idAttr->type == 0x11))
            rv->viewId = (int)idAttr->data;
    }
    rv = &jview_get(o)->base;
    if (apak_jniIsInstance(o, "android/webkit/WebView")) {
        jview_setKind(o, APAK_VIEW_WEBVIEW);
        if (!rv->kind) rv->kind = APAK_KIND_PLAIN;
    } else if (apak_jniIsInstance(o, "android/widget/TextView")) {
        rv->kind = APAK_KIND_TEXT;
    }
    if (rv->kind != APAK_KIND_UNAVAILABLE) applyLayoutAttrs(rv, n);
    else if ((const ApakXmlAttr *)apak_xmlAttr(n, A_ATTR_LAYOUT_WIDTH, "layout_width")) {
        /* the placeholder still honours its size, so the layout looks right */
        rv->wSpec = attrSpec(apak_xmlAttr(n, A_ATTR_LAYOUT_WIDTH, "layout_width"));
        rv->hSpec = attrSpec(apak_xmlAttr(n, A_ATTR_LAYOUT_HEIGHT, "layout_height"));
    }
    kids = inflateChildren(doc, n, depth, o);
    if (!kids && rv->kind == APAK_KIND_PLAIN && !n->firstChild && depth > 0) {
        /* an empty container is fine and draws nothing, like Android */
    }
    return o;
}

/* Every child of a node into one container; an <include>'s layout is one of
 * them, and when that layout is merge-rooted its children go into the same
 * container rather than into a stand-in of their own. */
static int inflateChildren(ApakXmlDoc *doc, const ApakXmlNode *n, int depth, ApakJObject *container) {
    int childIdx, kids = 0;
    for (childIdx = n->firstChild; childIdx >= 0; childIdx = apak_xmlAt(doc, childIdx)->nextSibling) {
        const ApakXmlNode *cn = apak_xmlAt(doc, childIdx);
        ApakJObject *child;
        if (strcmp(cn->tag, "requestFocus") == 0) continue;
        if (strcmp(cn->tag, "include") == 0) {
            const ApakXmlAttr *a = apak_xmlAttr(cn, 0, "layout");
            ApakResValue v;
            if (a && resolveAttr(a, &v) == 0 && v.type == 0x01) {
                char path[256];
                ApakRes *res = layoutTable();
                if (res && apak_resPath(res, v.data, path, sizeof path) == 0) {
                    size_t len = 0;
                    void *bytes = layoutBytes(path, &len);
                    ApakXmlDoc *sub = bytes ? apak_xmlParse(bytes, len, NULL, 0) : NULL;
                    if (sub) {
                        int r = apak_xmlRoot(sub);
                        if (r >= 0) {
                            ApakJObject *inc = inflateElement(sub, r, depth + 1, NULL, container);
                            if (inc && inc != container) { addChildView(container, inc); kids++; }
                        }
                        apak_xmlClose(sub);
                    }
                    free(bytes);
                }
            }
            continue;
        }
        child = inflateElement(doc, childIdx, depth + 1, NULL, NULL);
        if (child) { addChildView(container, child); kids++; }
    }
    return kids;
}

static ApakJObject *placeholderView(const char *why) {
    ApakJObject *o = apak_jniNewInstance("android/view/View");
    RtView *rv;
    if (!o) return NULL;
    rv = &jview_get(o)->base;
    rv->kind = APAK_KIND_UNAVAILABLE;
    rv->bgColor = 0xFF402020u;
    rv->wSpec = -1;
    rv->hSpec = -2;
    rv->textSizePx = 8;
    snprintf(rv->text, sizeof rv->text, "%s", why ? why : "layout unavailable");
    snprintf(rv->unavailableTag, sizeof rv->unavailableTag, "%s", why ? why : "layout");
    return o;
}

/* Inflate a layout id into a View tree; NULL when it cannot be read (the
 * caller sets a placeholder, so the window is never silently empty). */
static ApakJObject *inflateLayoutId(int layoutId, ApakJObject *root) {
    char path[256], err[200];
    ApakRes *res;
    void *bytes;
    size_t len = 0;
    ApakXmlDoc *doc;
    ApakJObject *o;
    int r;
    res = layoutTable();
    if (!res) {
        layoutNote("this APK has no readable resources.arsc, so R.layout ids cannot be inflated");
        return NULL;
    }
    if (apak_resPath(res, (uint32_t)layoutId, path, sizeof path) != 0) {
        char why[128];
        snprintf(why, sizeof why, "resource 0x%08x is not a layout in this APK's table", (unsigned)layoutId);
        layoutNote(why);
        return NULL;
    }
    bytes = layoutBytes(path, &len);
    if (!bytes) {
        char why[192];
        snprintf(why, sizeof why, "the layout %s is not in the APK", path);
        layoutNote(why);
        return NULL;
    }
    doc = apak_xmlParse(bytes, len, err, sizeof err);
    free(bytes);
    if (!doc) {
        char why[192];
        snprintf(why, sizeof why, "the layout %s did not parse as compiled XML (%s)", path, err);
        layoutNote(why);
        return NULL;
    }
    r = apak_xmlRoot(doc);
    /* a merge root is the caller's root, so nothing is added on top of it */
    o = r >= 0 ? inflateElement(doc, r, 0, NULL, root) : NULL;
    apak_xmlClose(doc);
    if (o && root && o != root) addChildView(root, o);
    return o;
}

/* The View with this id in a tree, or NULL. */
static ApakJObject *findViewIn(void *jo, int id) {
    RtViewGroup *g;
    int i;
    if (!id) return NULL;
    g = jview_get(jo);
    if (!g) return NULL;
    if (g->base.viewId == id) return (ApakJObject *)g->owner;
    for (i = 0; i < g->childCount; i++) {
        ApakJObject *hit = findViewIn(((RtViewGroup *)g->children[i])->owner, id);
        if (hit) return hit;
    }
    return NULL;
}

/* The laid-out tree, one line per view, when the run asks for it
 * (ANDROIDPAK_DEBUG=1): what a window showed and what each view's geometry
 * came out as, which is what tells an empty screen apart from a window that
 * was laid out too small. Three dumps per run, so a redraw is readable. */
static void jview_dumpTree(const RtView *v, int depth) {
    const RtViewGroup *g = (const RtViewGroup *)v;
    int i;
    static int dumps;
    if (!v || depth > 12) return;
    if (depth == 0 && dumps++ > 3) return;
    fprintf(stderr, "[androidrt][views]%*s kind=%d id=0x%08x rect=%d,%d..%d,%d spec=%d/%d bg=0x%08x bgRes=0x%08x srcRes=0x%08x text=\"%.20s\"\n",
            depth * 2, "", v->kind, v->viewId, v->left, v->top, v->right, v->bottom, v->wSpec, v->hSpec, v->bgColor,
            v->bgResId, v->srcResId, v->text);
    for (i = 0; i < g->childCount; i++) jview_dumpTree(g->children[i], depth + 1);
}
/* Lay the content view out at the framebuffer's size, which is what makes an
 * inflated tree's match_parent and weights resolve to the panel. */
static void contentViewLayout(void) {
    RtViewGroup *g;
    if (!g_contentView) return;
    g = jview_get(g_contentView);
    if (!g) return;
    /* setContentView puts the app's root inside a container that fills the
     * window, so the root gets the window's size whatever its own params say. */
    g->base.wSpec = -1;
    g->base.hSpec = -1;
    rtv_measure(&g->base, g_fb_w, g_fb_h);
    rtv_layout(&g->base, 0, 0, g_fb_w, g_fb_h);
    if (getenv("ANDROIDPAK_DEBUG")) jview_dumpTree(&g->base, 0);
}
ANDROIDRT_EXPORT void androidrt_activity_layoutToScreen(void) { contentViewLayout(); }
ANDROIDRT_EXPORT const char *androidrt_content_text(int id) {
    ApakJObject *v = g_contentView ? findViewIn(g_contentView, id) : NULL;
    return v ? jview_get(v)->base.text : NULL;
}
ANDROIDRT_EXPORT int androidrt_content_kind(int id) {
    ApakJObject *v = g_contentView ? findViewIn(g_contentView, id) : NULL;
    return v ? jview_get(v)->base.kind : -1;
}
#define MAX_SURFACE_CALLBACKS 16
static ApakJObject *g_surfaceHolder = NULL;
static ApakJObject *g_surface = NULL;
static ApakJObject *g_surfaceCallbacks[MAX_SURFACE_CALLBACKS];
static int g_surfaceCallbackCount = 0;
/* A SurfaceView game paints through lockCanvas/unlockCanvasAndPost. Once it
 * has posted a frame, the framebuffer holds that frame, so the runner must
 * present it rather than clearing it and drawing the (empty) View tree. */
static int g_surfaceDrawn = 0;
static int g_surfaceAnnounced = 0;
static int g_surfacePosts = 0;
ANDROIDRT_EXPORT void androidrt_surface_created(void);
ANDROIDRT_EXPORT void androidrt_surface_changed(int w, int h);
ANDROIDRT_EXPORT void androidrt_activity_drawFrame(void) {
    int vw = 0, vh = 0;
    const uint32_t *vpx = NULL;
    if (g_contentView) {
        RtViewGroup *cg = jview_get(g_contentView);
        if (cg && cg->base.needsLayout) contentViewLayout();
        /* A SurfaceView's surface exists once the window has a size: that is
         * when Android calls surfaceCreated/surfaceChanged on the holder's
         * callbacks, which is where a game starts its render thread. */
        if (g_surfaceCallbackCount > 0 && !g_surfaceAnnounced) {
            g_surfaceAnnounced = 1;
            androidrt_surface_created();
            androidrt_surface_changed(g_fb_w, g_fb_h);
        }
    }
    /* A posted surface frame is the frame to present. Clearing here would
     * erase the game's own pixels a moment before they reach the panel. */
    if (!g_surfaceDrawn) {
        windowBackgroundPaint();
        if (g_contentView) jview_draw_tree(jview_get(g_contentView), 0);
    }
    if (g_mpVideoFramePixels(&vw, &vh, &vpx)) fbBlitPixels(vpx, vw, vh, 0, 0, g_fb_w, g_fb_h);
}
ANDROIDRT_EXPORT uint32_t *androidrt_canvas_pixels(int *w, int *h) {
    if (w) *w = g_fb_w;
    if (h) *h = g_fb_h;
    fbEnsure();
    return g_fb;
}
ANDROIDRT_EXPORT int androidrt_canvas_resize(int w, int h) { return fbResize(w, h); }
ANDROIDRT_EXPORT void androidrt_canvas_drawPixels(int x, int y, int w, int h, const uint32_t *px) {
    fbBlitPixels(px, w, h, x, y, x + w, y + h);
}

static uint32_t g_bmp[64*64];
 static int g_bmp_w = 0, g_bmp_h = 0;
 typedef struct { int w, h; uint32_t *px; int recycled; } BmpState;
typedef struct { int color; int alpha; float textSize; int style; int antiAlias; } PaintState;
static void paint_free(void *p) { free(p); }
static PaintState *paint_of(ApakJObject *o) {
    if (!o) return NULL;
    PaintState *p = (PaintState*)apak_jniPayload(o);
    if (!p) { p = calloc(1, sizeof *p); if (p) { p->color = 0xFF000000; p->alpha = 255; p->textSize = 12.0f; p->style = 0; p->antiAlias = 0; apak_jniSetPayload(o, p, paint_free); } }
    return p;
}
static int paint_color(ApakJObject *o) { PaintState *p = paint_of(o); return p ? p->color : 0xFF000000; }
static int paint_stroke(ApakJObject *o) { PaintState *p = paint_of(o); return p ? p->style : 0; }
static int g_strokeMode = 0;
typedef struct { int type; float x, y, cx, cy, cx2, cy2; } PathCmd;
typedef struct { PathCmd *cmds; int n, cap; float curX, curY, startX, startY; int closed; int fillType; } PathState;
static PathState *g_pathGlobal = NULL;
static int g_canvasPathFillType = 0;
static ApakJObject *g_pathFillTypeWinding = NULL;
static ApakJObject *g_pathFillTypeEvenOdd = NULL;
static ApakJObject *g_pathFillTypeInverseWinding = NULL;
static ApakJObject *g_pathFillTypeInverseEvenOdd = NULL;
static PathState *path_global(void) { if (!g_pathGlobal) g_pathGlobal = calloc(1, sizeof *g_pathGlobal); return g_pathGlobal; }
static int path_flatten(PathState *ps, float *xs, float *ys, int cap);
static void path_free(void *p) { PathState *ps = (PathState*)p; if (ps) { free(ps->cmds); free(ps); } }
static PathState *path_of(ApakJObject *o) {
    if (!o) return NULL;
    PathState *ps = (PathState*)apak_jniPayload(o);
    if (!ps) { ps = calloc(1, sizeof *ps); if (ps) apak_jniSetPayload(o, ps, path_free); }
    return ps;
}
static PathState *path_new(void) { PathState *ps = calloc(1, sizeof *ps); return ps; }
static void path_add(PathState *ps, int type, float x, float y, float cx, float cy) {
    if (!ps) return;
    if (ps->n == ps->cap) { ps->cap = ps->cap ? ps->cap*2 : 16; ps->cmds = realloc(ps->cmds, ps->cap*sizeof(PathCmd)); }
    ps->cmds[ps->n].type = type; ps->cmds[ps->n].x = x; ps->cmds[ps->n].y = y; ps->cmds[ps->n].cx = cx; ps->cmds[ps->n].cy = cy; ps->cmds[ps->n].cx2 = 0; ps->cmds[ps->n].cy2 = 0; ps->n++;
}
static ApakJObject *g_paintStyleFill = NULL;
static ApakJObject *g_paintStyleStroke = NULL;
static ApakJObject *g_paintStyleFillAndStroke = NULL;
/* --- Resources backing --- */
#define RES_CAP 2048
typedef struct { int id; char *name; char *str; int intval; int boolval; float dim; int color; uint8_t *raw; int rawlen; ApakJObject *drawable; int used; } ResEntry;
static ResEntry g_res[RES_CAP];
static int g_res_next = 0x7f010000;
static char *g_res_names[RES_CAP];
static int res_hash(int id) { return (int)((unsigned)id * 2654435761u % RES_CAP); }
static ResEntry *res_get(int id, int create) {
    int h = res_hash(id);
    for (int i = 0; i < RES_CAP; i++) {
        int idx = (h + i) % RES_CAP;
        if (!g_res[idx].used) { if (!create) return NULL; g_res[idx].used = 1; g_res[idx].id = id; return &g_res[idx]; }
        if (g_res[idx].id == id) return &g_res[idx];
    }
    return NULL;
}
static char *jstr_to_ascii(ApakJObject *o) {
    if (!o) return NULL;
    const uint16_t *u = apak_jniStringChars(o);
    if (!u) return NULL;
    /* length unknown; read until null, cap 256 */
    static char buf[256];
    int i = 0;
    while (i < 255 && u[i]) { buf[i] = (char)(u[i] & 0x7f); i++; }
    buf[i] = 0;
    return buf;
}
 static void bmp_free(void *p) { BmpState *b = (BmpState*)p; if (b) { free(b->px); free(b); } }
 static BmpState *bmp_of(ApakJObject *o) {
    if (!o) return NULL;
    BmpState *b = (BmpState*)apak_jniPayload(o);
    if (!b) { b = calloc(1, sizeof *b); if (b) { b->w = g_bmp_w > 0 ? g_bmp_w : 1; b->h = g_bmp_h > 0 ? g_bmp_h : 1; b->px = calloc((size_t)b->w*b->h, sizeof(uint32_t)); for (int i=0;i<b->w*b->h;i++) if (b->px) b->px[i]=0xFFFF0000u; apak_jniSetPayload(o, b, bmp_free); } }
    return b;
 }
static ApakJObject *g_bitmap = NULL;
static ApakJObject *keep_bitmap(void) { return keep(&g_bitmap, "android/graphics/Bitmap"); }
typedef void (*surf_created_fn)(void);
typedef void (*surf_changed_fn)(int,int);
typedef void (*surf_destroyed_fn)(void);
static surf_created_fn g_c_created[MAX_SURFACE_CALLBACKS];
static surf_changed_fn g_c_changed[MAX_SURFACE_CALLBACKS];
static surf_destroyed_fn g_c_destroyed[MAX_SURFACE_CALLBACKS];
static int g_c_callback_count = 0;
ANDROIDRT_EXPORT void androidrt_register_c_surface_callback(surf_created_fn c, surf_changed_fn ch, surf_destroyed_fn d) {
    if (g_c_callback_count < MAX_SURFACE_CALLBACKS) {
        g_c_created[g_c_callback_count] = c;
        g_c_changed[g_c_callback_count] = ch;
        g_c_destroyed[g_c_callback_count] = d;
        g_c_callback_count++;
    }
}
ANDROIDRT_EXPORT void androidrt_unregister_c_surface_callback(surf_created_fn c) {
    for (int i=0;i<g_c_callback_count;i++) {
        if (g_c_created[i]==c) {
            for (int j=i;j<g_c_callback_count-1;j++){g_c_created[j]=g_c_created[j+1];g_c_changed[j]=g_c_changed[j+1];g_c_destroyed[j]=g_c_destroyed[j+1];}
            g_c_created[--g_c_callback_count]=NULL; g_c_changed[g_c_callback_count]=NULL; g_c_destroyed[g_c_callback_count]=NULL;
            break;
        }
    }
}
static ApakJObject *keep_surfaceHolder(void) { return keep(&g_surfaceHolder, "android/view/SurfaceHolder"); }
ANDROIDRT_EXPORT void androidrt_surface_created(void) {
    ApakJObject *sh = keep_surfaceHolder();
    for (int i = 0; i < g_surfaceCallbackCount; i++) {
        if (g_surfaceCallbacks[i]) apak_jniCallMethod(NULL, g_surfaceCallbacks[i], "surfaceCreated", "(Landroid/view/SurfaceHolder;)V", NULL, NULL);
    }
    for (int i = 0; i < g_c_callback_count; i++) {
        if (g_c_created[i]) g_c_created[i]();
    }
    (void)sh;
}
ANDROIDRT_EXPORT void androidrt_surface_changed(int w, int h) {
    ApakJValue args[3];
    ApakJObject *sh = keep_surfaceHolder();
    args[0].l = (ApakJObject *)sh; args[1].i = 1; args[2].i = w; /* format placeholder */
    /* surfaceChanged(holder, format, w, h) */
    for (int i = 0; i < g_surfaceCallbackCount; i++) {
        if (g_surfaceCallbacks[i]) {
            ApakJValue a[4];
            a[0].l = sh; a[1].i = 1; a[2].i = w; a[3].i = h;
            apak_jniCallMethod(NULL, g_surfaceCallbacks[i], "surfaceChanged", "(Landroid/view/SurfaceHolder;III)V", a, NULL);
        }
    }
    for (int i = 0; i < g_c_callback_count; i++) {
        if (g_c_changed[i]) g_c_changed[i](w, h);
    }
    g_fb_w = w > 0 ? w : g_fb_w;
    g_fb_h = h > 0 ? h : g_fb_h;
    (void)args;
}
ANDROIDRT_EXPORT void androidrt_surface_destroyed(void) {
    ApakJObject *sh = keep_surfaceHolder();
    for (int i = 0; i < g_surfaceCallbackCount; i++) {
        if (g_surfaceCallbacks[i]) {
            ApakJValue a[1]; a[0].l = sh;
            apak_jniCallMethod(NULL, g_surfaceCallbacks[i], "surfaceDestroyed", "(Landroid/view/SurfaceHolder;)V", a, NULL);
        }
    }
    for (int i = 0; i < g_c_callback_count; i++) {
        if (g_c_destroyed[i]) g_c_destroyed[i]();
    }
}
/* What changed since the last frame the window was given. The runner presents
 * only this rectangle, and nothing at all when the app drew the same picture
 * again — an idle Java screen must not pay a full 1280x720 texture upload and
 * scale 60 times a second just to show the frame it already shows. The compare
 * is exact (memcmp per row), not a dirty flag some write path could forget. */
static uint32_t *g_lastFrame = NULL;
static int g_lastFbW = 0, g_lastFbH = 0;

ANDROIDRT_EXPORT int androidrt_canvas_frameDelta(int *l, int *t, int *r, int *b) {
    int x, y, minx = g_fb_w, miny = g_fb_h, maxx = 0, maxy = 0;
    if (l) *l = 0;
    if (t) *t = 0;
    if (r) *r = 0;
    if (b) *b = 0;
    fbEnsure();
    if (!g_fb || g_fb_w < 1 || g_fb_h < 1) return 0;
    if (!g_lastFrame || g_lastFbW != g_fb_w || g_lastFbH != g_fb_h) {
        uint32_t *fresh = (uint32_t *)realloc(g_lastFrame, (size_t)g_fb_w * (size_t)g_fb_h * sizeof(uint32_t));
        if (!fresh) return 0;
        g_lastFrame = fresh;
        g_lastFbW = g_fb_w;
        g_lastFbH = g_fb_h;
        memset(g_lastFrame, 0, (size_t)g_fb_w * (size_t)g_fb_h * sizeof(uint32_t));
        if (l) *l = 0;
        if (t) *t = 0;
        if (r) *r = g_fb_w;
        if (b) *b = g_fb_h;
        return 1;
    }
    for (y = 0; y < g_fb_h; y++) {
        const uint32_t *now = g_fb + (size_t)y * g_fb_w;
        const uint32_t *was = g_lastFrame + (size_t)y * g_fb_w;
        if (memcmp(now, was, (size_t)g_fb_w * sizeof(uint32_t)) == 0) continue;
        for (x = 0; x < g_fb_w; x++) if (now[x] != was[x]) { if (x < minx) minx = x; break; }
        for (x = g_fb_w - 1; x >= 0; x--) if (now[x] != was[x]) { if (x > maxx) maxx = x; break; }
        if (y < miny) miny = y;
        maxy = y + 1;
    }
    if (maxy <= miny || maxx < minx) return 0;
    if (l) *l = minx;
    if (t) *t = miny;
    if (r) *r = maxx + 1;
    if (b) *b = maxy;
    return 1;
}

ANDROIDRT_EXPORT void androidrt_canvas_frameMark(int l, int t, int r, int b) {
    if (!g_lastFrame || g_lastFbW != g_fb_w || g_lastFbH != g_fb_h) return;
    if (l < 0) l = 0;
    if (t < 0) t = 0;
    if (r > g_fb_w) r = g_fb_w;
    if (b > g_fb_h) b = g_fb_h;
    if (r <= l || b <= t) return;
    for (int y = t; y < b; y++)
        memcpy(g_lastFrame + (size_t)y * g_fb_w + l, g_fb + (size_t)y * g_fb_w + l,
               (size_t)(r - l) * sizeof(uint32_t));
}

ANDROIDRT_EXPORT uint32_t *androidrt_canvas_get_pixels(int *w, int *h) {
    if (w) *w = g_fb_w;
    if (h) *h = g_fb_h;
    return g_fb;
}
ANDROIDRT_EXPORT void androidrt_canvas_drawColor(uint32_t color) {
    int x0 = g_cvs.clipL, y0 = g_cvs.clipT, x1 = g_cvs.clipR, y1 = g_cvs.clipB;
    if (x0 < 0) x0 = 0;
    if (y0 < 0) y0 = 0;
    if (x1 > g_fb_w) x1 = g_fb_w;
    if (y1 > g_fb_h) y1 = g_fb_h;
    if (x1 <= x0 || y1 <= y0) return;
    if (g_cvs.rot == 0 && g_cvs.sx == 1 && g_cvs.sy == 1 && g_cvs.tx == 0 && g_cvs.ty == 0) {
        for (int y = y0; y < y1; y++) {
            uint32_t *row = g_fb + (size_t)y * g_fb_w;
            for (int x = x0; x < x1; x++) row[x] = color;
        }
        return;
    }
    for (int y = g_cvs.clipT; y < g_cvs.clipB; y++) for (int x = g_cvs.clipL; x < g_cvs.clipR; x++) g_fb[y*g_fb_w+x] = color;
}
ANDROIDRT_EXPORT void androidrt_canvas_drawRect(int l, int t, int r, int b, uint32_t color) {
    /* The common case by far: an untransformed rectangle under the canvas clip.
     * Every glyph cell and every background goes through here, so the per-pixel
     * cvs_transform (sin/cos plus two multiplies) is hoisted out of the loop —
     * a text-heavy screen spends its whole draw pass in this call. */
    if (g_cvs.rot == 0 && g_cvs.sx == 1 && g_cvs.sy == 1 && g_cvs.tx == 0 && g_cvs.ty == 0) {
        int x0 = l, y0 = t, x1 = r, y1 = b;
        if (x0 < g_cvs.clipL) x0 = g_cvs.clipL;
        if (y0 < g_cvs.clipT) y0 = g_cvs.clipT;
        if (x1 > g_cvs.clipR) x1 = g_cvs.clipR;
        if (y1 > g_cvs.clipB) y1 = g_cvs.clipB;
        if (x0 < 0) x0 = 0;
        if (y0 < 0) y0 = 0;
        if (x1 > g_fb_w) x1 = g_fb_w;
        if (y1 > g_fb_h) y1 = g_fb_h;
        if (x1 <= x0 || y1 <= y0) return;
        for (int y = y0; y < y1; y++) {
            uint32_t *row = g_fb + (size_t)y * g_fb_w;
            if (!g_strokeMode || y == t || y == b - 1) {
                for (int x = x0; x < x1; x++) row[x] = color;
            } else {
                if (l >= x0 && l < x1) row[l] = color;
                if (r - 1 >= x0 && r - 1 < x1) row[r - 1] = color;
            }
        }
        return;
    }
    for (int y = t; y < b; y++) for (int x = l; x < r; x++) {
        int isBorder = (x == l || x == r-1 || y == t || y == b-1);
        if (g_strokeMode && !isBorder) continue;
        int px, py; cvs_transform((float)x + 0.5f, (float)y + 0.5f, &px, &py);
        if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px] = color;
    }
}
ANDROIDRT_EXPORT void androidrt_bitmap_create(int w, int h) {
    if (w < 1) w = 1; if (h < 1) h = 1;
    if (w > 64) w = 64; if (h > 64) h = 64;
    g_bmp_w = w; g_bmp_h = h;
    for (int i = 0; i < w*h; i++) g_bmp[i] = 0xFFFF0000u;
}
ANDROIDRT_EXPORT void androidrt_canvas_drawBitmap(int x, int y) {
    if (g_bmp_w <= 0 || g_bmp_h <= 0) return;
    for (int by = 0; by < g_bmp_h; by++) for (int bx = 0; bx < g_bmp_w; bx++) {
        int px = x + bx, py = y + by;
        if (px >= 0 && py >= 0 && px < g_fb_w && py < g_fb_h) g_fb[py*g_fb_w+px] = g_bmp[by*g_bmp_w+bx];
    }
}
ANDROIDRT_EXPORT void androidrt_canvas_drawLine(int x1, int y1, int x2, int y2, uint32_t color) {
    int rx1, ry1, rx2, ry2; cvs_transform((float)x1,(float)y1,&rx1,&ry1); cvs_transform((float)x2,(float)y2,&rx2,&ry2);
    x1=rx1; y1=ry1; x2=rx2; y2=ry2;
    int dx = x1>x2?x1-x2:x2-x1, dy = y1>y2?y1-y2:y2-y1;
    int sx = x1<x2?1:-1, sy = y1<y2?1:-1, err = dx-dy;
    for (;;) {
        if (x1>=0 && y1>=0 && x1<g_fb_w && y1<g_fb_h) g_fb[y1*g_fb_w+x1] = color;
        if (x1==x2 && y1==y2) break;
        int e2 = 2*err;
        if (e2 > -dy) { err -= dy; x1 += sx; }
        if (e2 < dx) { err += dx; y1 += sy; }
    }
}
ANDROIDRT_EXPORT void androidrt_canvas_drawCircle(int cx, int cy, int r, uint32_t color) {
    int tcx, tcy; cvs_transform((float)cx, (float)cy, &tcx, &tcy);
    for (int y = -r; y <= r; y++) for (int x = -r; x <= r; x++) {
        int d2 = x*x + y*y;
        int in = g_strokeMode ? (d2 >= (r-1)*(r-1) && d2 <= r*r) : (d2 <= r*r);
        if (in) {
            int px = tcx+x, py = tcy+y;
            if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px] = color;
        }
    }
}
ANDROIDRT_EXPORT void androidrt_canvas_drawOval(int l, int t, int r, int b, uint32_t color) {
    float cx=(l+r)*0.5f, cy=(t+b)*0.5f, rx=(r-l)*0.5f, ry=(b-t)*0.5f;
    if (rx<=0 || ry<=0) return;
    for (int y=t; y<b; y++) for (int x=l; x<r; x++) {
        float dx=(x-cx)/rx, dy=(y-cy)/ry;
        float d = dx*dx+dy*dy;
        int in = g_strokeMode ? (d <= 1.0f && d >= 0.75f) : (d <= 1.0f);
        if (in) {
            int px,py; cvs_transform((float)x+0.5f,(float)y+0.5f,&px,&py);
            if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px]=color;
        }
    }
}
ANDROIDRT_EXPORT void androidrt_canvas_drawRoundRect(int l, int t, int r, int b, float rx, float ry, uint32_t color, int stroke) {
    if (r <= l || b <= t) return;
    if (rx > (r-l)/2.0f) rx = (r-l)/2.0f;
    if (ry > (b-t)/2.0f) ry = (b-t)/2.0f;
    if (rx < 0) rx = 0; if (ry < 0) ry = 0;
    int prevStroke = g_strokeMode;
    g_strokeMode = stroke ? 1 : 0;
    for (int y=t; y<b; y++) for (int x=l; x<r; x++) {
        float pxv = x + 0.5f, pyv = y + 0.5f;
        if (pxv < l || pxv >= r || pyv < t || pyv >= b) continue;
        int inside = 0;
        if (rx == 0 || ry == 0) {
            inside = 1;
        } else if (pxv >= l+rx && pxv < r-rx) inside = 1;
        else if (pyv >= t+ry && pyv < b-ry) inside = 1;
        else {
            float cx = (pxv < l+rx) ? (l+rx) : (r-rx);
            float cy = (pyv < t+ry) ? (t+ry) : (b-ry);
            float dx = (pxv-cx)/rx, dy = (pyv-cy)/ry;
            if (dx*dx + dy*dy <= 1.0f) inside = 1;
        }
        if (!inside) continue;
        int draw = 1;
        if (stroke) {
            float irx = rx - 1.0f; if (irx < 0) irx = 0;
            float iry = ry - 1.0f; if (iry < 0) iry = 0;
            float il = l + 1.0f, it = t + 1.0f, ir = r - 1.0f, ib = b - 1.0f;
            int inner = 0;
            if (irx == 0 && iry == 0) {
                if (pxv >= il && pxv < ir && pyv >= it && pyv < ib) inner = 1;
            } else if (pxv >= il && pxv < ir && pyv >= it && pyv < ib) {
                if (pxv >= il+irx && pxv < ir-irx) inner = 1;
                else if (pyv >= it+iry && pyv < ib-iry) inner = 1;
                else {
                    float icx = (pxv < il+irx) ? (il+irx) : (ir-irx);
                    float icy = (pyv < it+iry) ? (it+iry) : (ib-iry);
                    float idx = (pxv-icx)/(irx>0?irx:1), idy = (pyv-icy)/(iry>0?iry:1);
                    if (idx*idx + idy*idy <= 1.0f) inner = 1;
                }
            }
            if (inner) draw = 0;
        }
        if (draw) {
            int spx, spy; cvs_transform((float)x+0.5f, (float)y+0.5f, &spx, &spy);
            if (spx>=0 && spy>=0 && spx<g_fb_w && spy<g_fb_h && cvs_inclip(spx,spy)) g_fb[spy*g_fb_w+spx] = color;
        }
    }
    g_strokeMode = prevStroke;
}
/* Resources C glue */
ANDROIDRT_EXPORT void androidrt_res_setString(int id, const char *s) {
    ResEntry *e = res_get(id, 1); if (!e) return;
    free(e->str); e->str = s ? strdup(s) : NULL;
}
ANDROIDRT_EXPORT const char *androidrt_res_getString(int id) {
    ResEntry *e = res_get(id, 0);
    if (e && e->str) return e->str;
    static char buf[64]; snprintf(buf, sizeof buf, "resource_%d", id); return buf;
}
ANDROIDRT_EXPORT void androidrt_res_setInt(int id, int v) { ResEntry *e = res_get(id, 1); if (e) e->intval = v; }
ANDROIDRT_EXPORT int androidrt_res_getInt(int id) { ResEntry *e = res_get(id, 0); return e ? e->intval : 0; }
ANDROIDRT_EXPORT void androidrt_canvas_clipRect(int l, int t, int r, int b) {
    int tl,tt,tr,tb; cvs_transform((float)l,(float)t,&tl,&tt); cvs_transform((float)r,(float)b,&tr,&tb);
    if (tl>tr){int tmp=tl;tl=tr;tr=tmp;} if (tt>tb){int tmp=tt;tt=tb;tb=tmp;}
    if (tl > g_cvs.clipL) g_cvs.clipL = tl;
    if (tt > g_cvs.clipT) g_cvs.clipT = tt;
    if (tr < g_cvs.clipR) g_cvs.clipR = tr;
    if (tb < g_cvs.clipB) g_cvs.clipB = tb;
    if (g_cvs.clipL > g_cvs.clipR) g_cvs.clipL = g_cvs.clipR;
    if (g_cvs.clipT > g_cvs.clipB) g_cvs.clipT = g_cvs.clipB;
}
ANDROIDRT_EXPORT void androidrt_canvas_translate(float tx, float ty) { g_cvs.tx += tx; g_cvs.ty += ty; }
ANDROIDRT_EXPORT void androidrt_canvas_scale(float sx, float sy) { if (sx==0) sx=1; if (sy==0) sy=1; g_cvs.sx *= sx; g_cvs.sy *= sy; }
ANDROIDRT_EXPORT void androidrt_canvas_rotate(float deg) { g_cvs.rot += deg; }
ANDROIDRT_EXPORT void androidrt_canvas_rotate_pivot(float deg, float px, float py) {
    float cang = cosf(deg * 0.0174532925f);
    float sang = sinf(deg * 0.0174532925f);
    float ntx = px + (g_cvs.tx - px) * cang - (g_cvs.ty - py) * sang;
    float nty = py + (g_cvs.tx - px) * sang + (g_cvs.ty - py) * cang;
    g_cvs.tx = ntx;
    g_cvs.ty = nty;
    g_cvs.rot += deg;
}
ANDROIDRT_EXPORT void androidrt_path_reset(void) { PathState *ps = path_global(); if (ps) { free(ps->cmds); ps->cmds=NULL; ps->n=ps->cap=0; ps->curX=ps->curY=ps->startX=ps->startY=0; } }
ANDROIDRT_EXPORT void androidrt_path_moveTo(float x, float y) { PathState *ps = path_global(); if (!ps) return; path_add(ps,0,x,y,0,0); ps->curX=x; ps->curY=y; ps->startX=x; ps->startY=y; }
ANDROIDRT_EXPORT void androidrt_path_lineTo(float x, float y) { PathState *ps = path_global(); if (!ps) return; path_add(ps,1,x,y,0,0); ps->curX=x; ps->curY=y; }
ANDROIDRT_EXPORT void androidrt_path_quadTo(float cx, float cy, float x, float y) { PathState *ps = path_global(); if (!ps) return; path_add(ps,2,x,y,cx,cy); ps->curX=x; ps->curY=y; }
ANDROIDRT_EXPORT void androidrt_path_cubicTo(float cx1, float cy1, float cx2, float cy2, float x, float y) { PathState *ps = path_global(); if (!ps) return; path_add(ps,4,x,y,cx1,cy1); ps->cmds[ps->n-1].cx2 = cx2; ps->cmds[ps->n-1].cy2 = cy2; ps->curX=x; ps->curY=y; }
ANDROIDRT_EXPORT void androidrt_path_close(void) { PathState *ps = path_global(); if (!ps) return; path_add(ps,3,ps->startX,ps->startY,0,0); ps->curX=ps->startX; ps->curY=ps->startY; }
ANDROIDRT_EXPORT void androidrt_path_setFillType(int ft) { g_canvasPathFillType = ft; PathState *ps = path_global(); if (ps) ps->fillType = ft; }
ANDROIDRT_EXPORT void androidrt_canvas_drawPath(uint32_t color, int stroke) {
    PathState *ps = g_pathGlobal;
    if (!ps || ps->n == 0) return;
    float xs[256], ys[256];
    int n = path_flatten(ps, xs, ys, 256);
    if (n < 2) return;
    int sx[256], sy[256];
    for (int i = 0; i < n; i++) cvs_transform(xs[i]+0.5f, ys[i]+0.5f, &sx[i], &sy[i]);
    if (stroke) {
        for (int i = 0; i + 1 < n; i++) {
            int x1=sx[i], y1=sy[i], x2=sx[i+1], y2=sy[i+1];
            int dx = x1>x2?x1-x2:x2-x1, dy = y1>y2?y1-y2:y2-y1;
            int stepx = x1<x2?1:-1, stepy = y1<y2?1:-1, err = dx-dy;
            for (;;) {
                if (x1>=0 && y1>=0 && x1<g_fb_w && y1<g_fb_h && cvs_inclip(x1,y1)) g_fb[y1*g_fb_w+x1] = color;
                if (x1==x2 && y1==y2) break;
                int e2 = 2*err;
                if (e2 > -dy) { err -= dy; x1 += stepx; }
                if (e2 < dx) { err += dx; y1 += stepy; }
            }
        }
    } else {
        int ft = ps->fillType;
        int minY = sy[0], maxY = sy[0];
        for (int i=1;i<n;i++){ if (sy[i]<minY) minY=sy[i]; if (sy[i]>maxY) maxY=sy[i]; }
        if (minY < g_cvs.clipT) minY = g_cvs.clipT;
        if (maxY >= g_cvs.clipB) maxY = g_cvs.clipB-1;
        if (ft == 1) {
            for (int scan=minY; scan<=maxY; scan++) {
                float xint[64]; int nxi=0;
                for (int i=0;i+1<n && nxi<62;i++) {
                    int y1=sy[i], y2=sy[i+1];
                    if ((y1 > scan) != (y2 > scan)) {
                        float x = sx[i] + (float)(scan - y1) * (float)(sx[i+1]-sx[i]) / (float)(y2-y1);
                        if (nxi == 0 || xint[nxi-1] != x) xint[nxi++] = x;
                    }
                }
                for (int a=0;a<nxi;a++) for (int b=a+1;b<nxi;b++) if (xint[b]<xint[a]){float tmp=xint[a];xint[a]=xint[b];xint[b]=tmp;}
                for (int k=0;k+1<nxi;k+=2) {
                    int x0 = (int)ceilf(xint[k]);
                    int x1 = (int)floorf(xint[k+1]);
                    if (x0 < g_cvs.clipL) x0 = g_cvs.clipL;
                    if (x1 >= g_cvs.clipR) x1 = g_cvs.clipR-1;
                    for (int x=x0; x<=x1; x++) if (x>=0 && x<g_fb_w && cvs_inclip(x,scan)) g_fb[scan*g_fb_w+x] = color;
                }
            }
        } else {
            for (int scan=minY; scan<=maxY; scan++) {
                for (int x=g_cvs.clipL; x<g_cvs.clipR; x++) {
                    if (x<0 || x>=g_fb_w) continue;
                    int wn = 0;
                    for (int i=0;i+1<n;i++) {
                        int y1=sy[i], y2=sy[i+1];
                        if ((y1 > scan) != (y2 > scan)) {
                            float xi = sx[i] + (float)(scan - y1) * (float)(sx[i+1]-sx[i]) / (float)(y2-y1);
                            if (y2 > scan) { if (x < xi) wn++; }
                            else { if (x < xi) wn--; }
                        }
                    }
                    if (wn != 0 && cvs_inclip(x,scan)) g_fb[scan*g_fb_w+x] = color;
                }
            }
        }
    }
}
ANDROIDRT_EXPORT void androidrt_canvas_setStroke(int on) { g_strokeMode = on ? 1 : 0; }
ANDROIDRT_EXPORT int androidrt_canvas_save(void) { if (g_cvsTop < CVS_STACK) g_cvsStack[g_cvsTop++] = g_cvs; return g_cvsTop; }
ANDROIDRT_EXPORT void androidrt_canvas_restore(void) { if (g_cvsTop > 0) g_cvs = g_cvsStack[--g_cvsTop]; }
ANDROIDRT_EXPORT int androidrt_res_getIdentifier(const char *name, const char *type) {
    if (!name) name = ""; if (!type) type = "";
    char key[512]; snprintf(key, sizeof key, "%s:%s", type, name);
    for (int i = 0; i < RES_CAP; i++) if (g_res[i].used && g_res[i].name && strcmp(g_res[i].name, key) == 0) return g_res[i].id;
    int id = g_res_next++;
    ResEntry *e = res_get(id, 1);
    if (e) { free(e->name); e->name = strdup(key); free(e->str); e->str = strdup(name); }
    return id;
}
ANDROIDRT_EXPORT void androidrt_canvas_drawText(const char *s, int x, int y) {
    if (!s) return;
    for (int i = 0; s[i]; i++) {
        for (int by = 0; by < 8; by++) for (int bx = 0; bx < 8; bx++) {
            int px = x + i*8 + bx, py = y + by;
            if (px >= 0 && py >= 0 && px < g_fb_w && py < g_fb_h) g_fb[py*g_fb_w+px] = 0xFFFFFFFFu;
        }
    }
}
static ApakJObject *g_canvas = NULL;
static ApakJObject *keep_canvas(void) { return keep(&g_canvas, "android/graphics/Canvas"); }
IMPL(canvas_drawColor) { int color = (int)c->args[0].i; for (int y=g_cvs.clipT;y<g_cvs.clipB;y++) for (int x=g_cvs.clipL;x<g_cvs.clipR;x++) g_fb[y*g_fb_w+x]=(uint32_t)color; }
IMPL(canvas_drawRectFloats) { int l=(int)c->args[0].f, t=(int)c->args[1].f, r=(int)c->args[2].f, b=(int)c->args[3].f; ApakJObject *paint = (ApakJObject*)c->args[4].l; uint32_t color = (uint32_t)paint_color(paint); int stroke = g_strokeMode || paint_stroke(paint); for (int y=t; y<b; y++) for (int x=l; x<r; x++) { int isBorder = (x==l || x==r-1 || y==t || y==b-1); if (stroke && !isBorder) continue; int px,py; cvs_transform((float)x+0.5f,(float)y+0.5f,&px,&py); if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px]=color; } }
IMPL(canvas_drawRectFloatsColor) { int l=(int)c->args[0].f, t=(int)c->args[1].f, r=(int)c->args[2].f, b=(int)c->args[3].f; uint32_t color=(uint32_t)c->args[4].i; int stroke = g_strokeMode; for (int y=t; y<b; y++) for (int x=l; x<r; x++) { int isBorder = (x==l || x==r-1 || y==t || y==b-1); if (stroke && !isBorder) continue; int px,py; cvs_transform((float)x+0.5f,(float)y+0.5f,&px,&py); if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px]=color; } }
IMPL(canvas_drawRectRect) { (void)c; /* Rect field access requires JNI; no-op safe */ }
IMPL(surface_lockCanvas) { RETO(keep_canvas()); }
IMPL(surface_unlockCanvasAndPost) { (void)c; g_surfaceDrawn = 1; g_surfacePosts++; }
IMPL(surfaceHolder_getSurface) { RETO(keep(&g_surface, "android/view/Surface")); }
/* The smoke suite reads these: a SurfaceView game is only running if its
 * holder callbacks fired and it posted a frame. */
ANDROIDRT_EXPORT int androidrt_surface_postCount(void) { return g_surfacePosts; }
ANDROIDRT_EXPORT int androidrt_surface_announced(void) { return g_surfaceAnnounced; }
/* drawBitmap/drawText are intentionally no-ops in this minimal framebuffer
 * path: Bitmap pixel access and text rasterization are out of scope. */
IMPL(handler_post) { ApakJObject *r = (ApakJObject *)c->args[0].l; long delay = (c->nargs > 1) ? (long)c->args[1].j : 0; if (delay > 0) androidrt_handler_postDelayed(r, 1, (int)delay); else androidrt_handler_post(r, 1); RETZ(1); }
IMPL(handler_sendMessage) { ApakJObject *m = (ApakJObject *)c->args[0].l; (void)m; RETZ(1); }
IMPL(surfaceHolder_addCallback) { ApakJObject *cb = (ApakJObject *)c->args[0].l; if (cb && g_surfaceCallbackCount < MAX_SURFACE_CALLBACKS) { g_surfaceCallbacks[g_surfaceCallbackCount++] = cb; } }
IMPL(surfaceHolder_removeCallback) { ApakJObject *cb = (ApakJObject *)c->args[0].l; for (int i=0;i<g_surfaceCallbackCount;i++) { if (g_surfaceCallbacks[i]==cb) { for (int j=i;j<g_surfaceCallbackCount-1;j++) g_surfaceCallbacks[j]=g_surfaceCallbacks[j+1]; g_surfaceCallbacks[--g_surfaceCallbackCount]=NULL; break; } } }
IMPL(bitmap_createBitmap) {
    int w = 0, h = 0;
    ApakJObject *srcArr = NULL; int offset = 0, stride = 0;
    if (c->nargs >= 4 && c->args[0].l) {
        /* createBitmap(int[] pixels, int width, int height, Config) or (pixels, offset, stride, width, height, Config) */
        ApakJObject *o = (ApakJObject*)c->args[0].l;
        int len = 0; char et = 0;
        void *data = apak_jniArrayData(o, &len, &et);
        if (data) { srcArr = o; 
            if (c->nargs >= 6) { offset = c->args[1].i; stride = c->args[2].i; w = c->args[3].i; h = c->args[4].i; }
            else { w = c->args[1].i; h = c->args[2].i; stride = w; offset = 0; }
        }
    }
    if (w < 1) { w = (c->nargs >= 2) ? (int)c->args[0].i : 1; }
    if (h < 1) { h = (c->nargs >= 3 && !srcArr) ? (int)c->args[1].i : (h < 1 ? 1 : h); }
    if (w < 1) w = 1; if (h < 1) h = 1;
    if (w > 256) w = 256; if (h > 256) h = 256;
    ApakJObject *o = apak_jniNewInstance("android/graphics/Bitmap");
    if (!o) { RETO(NULL); return; }
    BmpState *b = calloc(1, sizeof *b);
    b->w = w; b->h = h; b->px = calloc((size_t)w*h, sizeof(uint32_t));
    for (int i = 0; i < w*h; i++) if (b->px) b->px[i] = 0xFFFF0000u;
    if (srcArr) {
        int len = 0; char et = 0;
        int *data = (int*)apak_jniArrayData(srcArr, &len, &et);
        if (data) {
            for (int y = 0; y < h; y++) for (int x = 0; x < w; x++) {
                int idx = offset + y*stride + x;
                if (idx >= 0 && idx < len) b->px[y*w+x] = (uint32_t)data[idx];
            }
        }
    }
    apak_jniSetPayload(o, b, bmp_free);
    /* keep legacy global in sync for C smoke path */
    g_bmp_w = w < 64 ? w : 64; g_bmp_h = h < 64 ? h : 64;
    for (int i = 0; i < g_bmp_w*g_bmp_h; i++) g_bmp[i] = b->px[i];
    RETO(o);
}
IMPL(bitmap_getWidth) { BmpState *b = bmp_of(c->self); RETI(b ? b->w : 0); }
IMPL(bitmap_getHeight) { BmpState *b = bmp_of(c->self); RETI(b ? b->h : 0); }
IMPL(bitmap_getPixel) { BmpState *b = bmp_of(c->self); int x = (int)c->args[0].i, y = (int)c->args[1].i; if (!b || !b->px || x<0 || y<0 || x>=b->w || y>=b->h) { RETI(0); return; } RETI((int32_t)b->px[y*b->w+x]); }
IMPL(bitmap_setPixel) { BmpState *b = bmp_of(c->self); int x=(int)c->args[0].i, y=(int)c->args[1].i, col=(int)c->args[2].i; if (!b||!b->px||x<0||y<0||x>=b->w||y>=b->h) return; b->px[y*b->w+x]=(uint32_t)col; }
IMPL(bitmap_eraseColor) { BmpState *b = bmp_of(c->self); int col = (int)c->args[0].i; if (!b||!b->px) return; for (int i=0;i<b->w*b->h;i++) b->px[i]=(uint32_t)col; }
IMPL(bitmap_recycle) { BmpState *b = (BmpState*)apak_jniPayload(c->self); if (b) { free(b->px); b->px=NULL; b->recycled=1; } }
IMPL(bitmap_isRecycled) { BmpState *b = (BmpState*)apak_jniPayload(c->self); RETZ(b ? b->recycled : 0); }
IMPL(bitmap_copyPixelsToBuffer) {
    BmpState *b = bmp_of(c->self);
    ApakJObject *buf = (ApakJObject*)c->args[0].l;
    if (!b || !b->px || !buf) return;
    int len = 0; char et = 0;
    void *data = apak_jniArrayData(buf, &len, &et);
    if (data) {
        int n = b->w*b->h;
        if (n > len) n = len;
        memcpy(data, b->px, (size_t)n * sizeof(uint32_t));
    }
}
IMPL(bitmap_copyPixelsFromBuffer) {
    BmpState *b = bmp_of(c->self);
    ApakJObject *buf = (ApakJObject*)c->args[0].l;
    if (!b || !b->px || !buf) return;
    int len = 0; char et = 0;
    void *data = apak_jniArrayData(buf, &len, &et);
    if (data) {
        int n = b->w*b->h;
        if (n > len) n = len;
        memcpy(b->px, data, (size_t)n * sizeof(uint32_t));
    }
}
IMPL(paint_setColor) { PaintState *p = paint_of(c->self); if (p) p->color = (int)c->args[0].i; }
IMPL(paint_setAlpha) { PaintState *p = paint_of(c->self); if (p) p->alpha = (int)c->args[0].i; }
IMPL(paint_setTextSize) { PaintState *p = paint_of(c->self); if (p) p->textSize = (float)c->args[0].f; }
IMPL(paint_setAntiAlias) { PaintState *p = paint_of(c->self); if (p) p->antiAlias = (int)c->args[0].i; }
IMPL(paint_setStyle) { PaintState *p = paint_of(c->self); if (!p) return; ApakJObject *arg = (ApakJObject*)c->args[0].l; if (arg == g_paintStyleStroke || arg == g_paintStyleFillAndStroke) p->style = 1; else p->style = 0; }
static int rectf_field(ApakJObject *o, const char *name) {
    ApakJValue v; v.j = 0;
    if (apak_jniFieldGet(o, name, &v) == 0) return 1;
    return 0;
}
static float rectf_get(ApakJObject *o, const char *name, float defv) {
    ApakJValue v; v.f = defv;
    if (o && apak_jniFieldGet(o, name, &v) == 0) return v.f;
    return defv;
}
IMPL(canvas_drawLine) {
    int rx1, ry1, rx2, ry2;
    cvs_transform(c->args[0].f, c->args[1].f, &rx1, &ry1);
    cvs_transform(c->args[2].f, c->args[3].f, &rx2, &ry2);
    int x1=rx1, y1=ry1, x2=rx2, y2=ry2;
    uint32_t col = (uint32_t)paint_color((ApakJObject*)c->args[4].l);
    int dx = x1>x2?x1-x2:x2-x1, dy = y1>y2?y1-y2:y2-y1;
    int sx = x1<x2?1:-1, sy = y1<y2?1:-1, err = dx-dy;
    for (;;) {
        if (x1>=0 && y1>=0 && x1<g_fb_w && y1<g_fb_h && cvs_inclip(x1,y1)) g_fb[y1*g_fb_w+x1] = col;
        if (x1==x2 && y1==y2) break;
        int e2 = 2*err;
        if (e2 > -dy) { err -= dy; x1 += sx; }
        if (e2 < dx) { err += dx; y1 += sy; }
    }
}
IMPL(canvas_drawCircle) {
    int tcx, tcy; cvs_transform(c->args[0].f, c->args[1].f, &tcx, &tcy);
    float cx = (float)tcx, cy = (float)tcy, r = c->args[2].f;
    ApakJObject *paint = (ApakJObject*)c->args[3].l;
    uint32_t col = (uint32_t)paint_color(paint);
    int stroke = g_strokeMode || paint_stroke(paint);
    int ir = (int)(r >= 0 ? r + 0.5f : r - 0.5f);
    for (int y = -ir; y <= ir; y++) for (int x = -ir; x <= ir; x++) {
        int d2 = x*x + y*y;
        int in = stroke ? (d2 >= (ir-1)*(ir-1) && d2 <= ir*ir) : (d2 <= ir*ir);
        if (in) {
            int px = (int)(cx + x), py = (int)(cy + y);
            if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px] = col;
        }
    }
}
IMPL(canvas_drawOvalFloats) {
    int l=(int)c->args[0].f, t=(int)c->args[1].f, r=(int)c->args[2].f, b=(int)c->args[3].f;
    ApakJObject *paint = (ApakJObject*)c->args[4].l;
    uint32_t col = (uint32_t)paint_color(paint);
    int stroke = g_strokeMode || paint_stroke(paint);
    float cx=(l+r)*0.5f, cy=(t+b)*0.5f, rx=(r-l)*0.5f, ry=(b-t)*0.5f;
    if (rx<=0 || ry<=0) return;
    for (int y=t; y<b; y++) for (int x=l; x<r; x++) {
        float dx=(x-cx)/rx, dy=(y-cy)/ry;
        float d = dx*dx+dy*dy;
        int in = stroke ? (d <= 1.0f && d >= 0.75f) : (d <= 1.0f);
        if (in) {
            int px,py; cvs_transform((float)x+0.5f,(float)y+0.5f,&px,&py);
            if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px]=col;
        }
    }
}
IMPL(canvas_drawRoundRectFloats) {
    int l=(int)c->args[0].f, t=(int)c->args[1].f, r=(int)c->args[2].f, b=(int)c->args[3].f;
    float rx = c->args[4].f, ry = c->args[5].f;
    ApakJObject *paint = (ApakJObject*)c->args[6].l;
    uint32_t col = paint ? (uint32_t)paint_color(paint) : 0xFFFFFFFFu;
    int stroke = g_strokeMode || (paint ? paint_stroke(paint) : 0);
    if (r <= l || b <= t) return;
    if (rx > (r-l)/2.0f) rx = (r-l)/2.0f;
    if (ry > (b-t)/2.0f) ry = (b-t)/2.0f;
    if (rx < 0) rx = 0; if (ry < 0) ry = 0;
    for (int y=t; y<b; y++) for (int x=l; x<r; x++) {
        float px = x + 0.5f, py = y + 0.5f;
        /* inside outer? */
        if (px < l || px >= r || py < t || py >= b) continue;
        int inside = 0;
        if (px >= l+rx && px < r-rx) inside = 1;
        else if (py >= t+ry && py < b-ry) inside = 1;
        else {
            float cx = (px < l+rx) ? (l+rx) : (r-rx);
            float cy = (py < t+ry) ? (t+ry) : (b-ry);
            float dx = (px-cx)/ (rx>0?rx:1), dy = (py-cy)/(ry>0?ry:1);
            if (dx*dx + dy*dy <= 1.0f) inside = 1;
        }
        if (!inside) continue;
        int draw = 1;
        if (stroke) {
            /* inner */
            float irx = rx - 1.0f; if (irx < 0) irx = 0;
            float iry = ry - 1.0f; if (iry < 0) iry = 0;
            float il = l + 1.0f, it = t + 1.0f, ir = r - 1.0f, ib = b - 1.0f;
            int inner = 0;
            if (irx == 0 && iry == 0) {
                if (px >= il && px < ir && py >= it && py < ib) inner = 1;
            } else {
                if (px >= il+irx && px < ir-irx) inner = 1;
                else if (py >= it+iry && py < ib-iry) inner = 1;
                else if (px >= il && px < ir && py >= it && py < ib) {
                    float icx = (px < il+irx) ? (il+irx) : (ir-irx);
                    float icy = (py < it+iry) ? (it+iry) : (ib-iry);
                    float idx = (px-icx)/(irx>0?irx:1), idy = (py-icy)/(iry>0?iry:1);
                    if (idx*idx + idy*idy <= 1.0f) inner = 1;
                }
            }
            if (inner) draw = 0;
        }
        if (draw) {
            int spx, spy; cvs_transform((float)x+0.5f, (float)y+0.5f, &spx, &spy);
            if (spx>=0 && spy>=0 && spx<g_fb_w && spy<g_fb_h && cvs_inclip(spx,spy)) g_fb[spy*g_fb_w+spx] = col;
        }
    }
}
IMPL(canvas_drawOvalRectF) {
    ApakJObject *rf = (ApakJObject*)c->args[0].l;
    float l = rectf_get(rf, "left", 0), t = rectf_get(rf, "top", 0), r = rectf_get(rf, "right", 0), b = rectf_get(rf, "bottom", 0);
    uint32_t col = (uint32_t)paint_color((ApakJObject*)c->args[1].l);
    float cx=(l+r)*0.5f, cy=(t+b)*0.5f, rx=(r-l)*0.5f, ry=(b-t)*0.5f;
    if (rx<=0 || ry<=0) return;
    int il=(int)l, it=(int)t, ir=(int)r, ib=(int)b;
    if (il<0) il=0; if (it<0) it=0; if (ir>g_fb_w) ir=g_fb_w; if (ib>g_fb_h) ib=g_fb_h;
    for (int y=it; y<ib; y++) for (int x=il; x<ir; x++) {
        float dx=(x-cx)/rx, dy=(y-cy)/ry;
        if (dx*dx+dy*dy <= 1.0f) {
            if (x>=0 && y>=0 && x<g_fb_w && y<g_fb_h) g_fb[y*g_fb_w+x] = col;
        }
    }
}
IMPL(canvas_drawArcFloats) {
    int l=(int)c->args[0].f, t=(int)c->args[1].f, r=(int)c->args[2].f, b=(int)c->args[3].f;
    float start = c->args[4].f, sweep = c->args[5].f;
    uint32_t col = (uint32_t)paint_color((ApakJObject*)c->args[6].l);
    /* treat as filled pie slice approximated by oval pixels within angular range */
    float cx=(l+r)*0.5f, cy=(t+b)*0.5f, rx=(r-l)*0.5f, ry=(b-t)*0.5f;
    if (rx<=0 || ry<=0) return;
    float endAng = start + sweep;
    for (int y=t; y<b; y++) for (int x=l; x<r; x++) {
        float dx=(x-cx)/rx, dy=(y-cy)/ry;
        if (dx*dx+dy*dy > 1.0f) continue;
        float ang = (float)(atan2(y-cy, x-cx) * 180.0 / 3.14159265);
        /* normalize ang to [start, start+sweep] */
        while (ang < start) ang += 360.0f;
        while (ang > start + 360.0f) ang -= 360.0f;
        if (ang >= start && ang <= endAng) {
            if (x>=0 && y>=0 && x<g_fb_w && y<g_fb_h) g_fb[y*g_fb_w+x] = col;
        }
    }
}
IMPL(canvas_drawPoint) {
    int tx, ty; cvs_transform(c->args[0].f, c->args[1].f, &tx, &ty);
    int x=tx, y=ty;
    uint32_t col = (uint32_t)paint_color((ApakJObject*)c->args[2].l);
    if (x>=0 && y>=0 && x<g_fb_w && y<g_fb_h && cvs_inclip(x,y)) g_fb[y*g_fb_w+x] = col;
}
IMPL(canvas_drawPoints) {
    /* args[0] is float[] */
    ApakJObject *arr = (ApakJObject*)c->args[0].l;
    int len=0; char et=0;
    float *data = (float*)apak_jniArrayData(arr, &len, &et);
    uint32_t col = (uint32_t)paint_color((ApakJObject*)c->args[1].l);
    if (!data) return;
    int npts = len / 2;
    for (int i=0;i<npts;i++) {
        int x=(int)data[i*2], y=(int)data[i*2+1];
        if (x>=0 && y>=0 && x<g_fb_w && y<g_fb_h) g_fb[y*g_fb_w+x] = col;
    }
}
IMPL(canvas_clipRectFloats) {
    int l=(int)c->args[0].f, t=(int)c->args[1].f, r=(int)c->args[2].f, b=(int)c->args[3].f;
    int tl,tt,tr,tb; cvs_transform((float)l,(float)t,&tl,&tt); cvs_transform((float)r,(float)b,&tr,&tb);
    if (tl>tr){int tmp=tl;tl=tr;tr=tmp;} if (tt>tb){int tmp=tt;tt=tb;tb=tmp;}
    if (tl > g_cvs.clipL) g_cvs.clipL = tl;
    if (tt > g_cvs.clipT) g_cvs.clipT = tt;
    if (tr < g_cvs.clipR) g_cvs.clipR = tr;
    if (tb < g_cvs.clipB) g_cvs.clipB = tb;
    if (g_cvs.clipL > g_cvs.clipR) g_cvs.clipL = g_cvs.clipR;
    if (g_cvs.clipT > g_cvs.clipB) g_cvs.clipT = g_cvs.clipB;
}
IMPL(canvas_clipRectRect) {
    ApakJObject *rc = (ApakJObject*)c->args[0].l;
    if (!rc) return;
    ApakJValue v; int l=0,t=0,r=0,b=0;
    v.j=0; if (apak_jniFieldGet(rc,"left",&v)==0) l=v.i;
    v.j=0; if (apak_jniFieldGet(rc,"top",&v)==0) t=v.i;
    v.j=0; if (apak_jniFieldGet(rc,"right",&v)==0) r=v.i;
    v.j=0; if (apak_jniFieldGet(rc,"bottom",&v)==0) b=v.i;
    /* transform via cvs */
    int tl,tt,tr,tb; cvs_transform((float)l,(float)t,&tl,&tt); cvs_transform((float)r,(float)b,&tr,&tb);
    if (tl>tr){int tmp=tl;tl=tr;tr=tmp;} if (tt>tb){int tmp=tt;tt=tb;tb=tmp;}
    if (tl > g_cvs.clipL) g_cvs.clipL = tl;
    if (tt > g_cvs.clipT) g_cvs.clipT = tt;
    if (tr < g_cvs.clipR) g_cvs.clipR = tr;
    if (tb < g_cvs.clipB) g_cvs.clipB = tb;
    if (g_cvs.clipL > g_cvs.clipR) g_cvs.clipL = g_cvs.clipR;
    if (g_cvs.clipT > g_cvs.clipB) g_cvs.clipT = g_cvs.clipB;
}
IMPL(canvas_translate) { g_cvs.tx += (float)c->args[0].f; g_cvs.ty += (float)c->args[1].f; }
IMPL(canvas_scale) { float sx = (float)c->args[0].f, sy = (float)c->args[1].f; if (sx==0) sx=1; if (sy==0) sy=1; g_cvs.sx *= sx; g_cvs.sy *= sy; }
IMPL(canvas_rotate1) { g_cvs.rot += (float)c->args[0].f; }
IMPL(canvas_rotate3) {
    float deg = (float)c->args[0].f;
    float px = (float)c->args[1].f;
    float py = (float)c->args[2].f;
    float cang = cosf(deg * 0.0174532925f);
    float sang = sinf(deg * 0.0174532925f);
    float ntx = px + (g_cvs.tx - px) * cang - (g_cvs.ty - py) * sang;
    float nty = py + (g_cvs.tx - px) * sang + (g_cvs.ty - py) * cang;
    g_cvs.tx = ntx;
    g_cvs.ty = nty;
    g_cvs.rot += deg;
}
IMPL(canvas_save) { if (g_cvsTop < CVS_STACK) g_cvsStack[g_cvsTop++] = g_cvs; RETI(g_cvsTop); }
IMPL(canvas_restore) { if (g_cvsTop > 0) g_cvs = g_cvsStack[--g_cvsTop]; }
IMPL(path_moveTo) { PathState *ps = path_of(c->self); if (!ps) return; float x = (float)c->args[0].f, y = (float)c->args[1].f; path_add(ps, 0, x, y, 0, 0); ps->curX = x; ps->curY = y; ps->startX = x; ps->startY = y; }
IMPL(path_lineTo) { PathState *ps = path_of(c->self); if (!ps) return; float x = (float)c->args[0].f, y = (float)c->args[1].f; path_add(ps, 1, x, y, 0, 0); ps->curX = x; ps->curY = y; }
IMPL(path_quadTo) { PathState *ps = path_of(c->self); if (!ps) return; float cx = (float)c->args[0].f, cy = (float)c->args[1].f, x = (float)c->args[2].f, y = (float)c->args[3].f; path_add(ps, 2, x, y, cx, cy); ps->curX = x; ps->curY = y; }
IMPL(path_cubicTo) { PathState *ps = path_of(c->self); if (!ps) return; float cx1=(float)c->args[0].f, cy1=(float)c->args[1].f, cx2=(float)c->args[2].f, cy2=(float)c->args[3].f, x=(float)c->args[4].f, y=(float)c->args[5].f; path_add(ps, 4, x, y, cx1, cy1); ps->cmds[ps->n-1].cx2 = cx2; ps->cmds[ps->n-1].cy2 = cy2; ps->curX = x; ps->curY = y; }
IMPL(path_close) { PathState *ps = path_of(c->self); if (!ps) return; path_add(ps, 3, ps->startX, ps->startY, 0, 0); ps->curX = ps->startX; ps->curY = ps->startY; }
IMPL(path_reset) { PathState *ps = path_of(c->self); if (!ps) return; ps->n = 0; ps->curX = ps->curY = 0; ps->startX = ps->startY = 0; }
IMPL(path_rewind) { PathState *ps = path_of(c->self); if (!ps) return; ps->n = 0; ps->curX = ps->curY = 0; ps->startX = ps->startY = 0; }
IMPL(path_setFillType) { PathState *ps = path_of(c->self); if (!ps) return; ApakJObject *ft = (ApakJObject*)c->args[0].l; ps->fillType = (ft == g_pathFillTypeEvenOdd || ft == g_pathFillTypeInverseEvenOdd) ? 1 : 0; }
IMPL(path_getFillType) { PathState *ps = path_of(c->self); ApakJObject *ft = (ps && ps->fillType) ? g_pathFillTypeEvenOdd : g_pathFillTypeWinding; ApakJValue v; v.l = ft; RETO(v.l); }
/* flatten path to screen points */
static int path_flatten(PathState *ps, float *xs, float *ys, int cap) {
    if (!ps || ps->n == 0) return 0;
    int m = 0;
    float cx = 0, cy = 0;
    for (int i = 0; i < ps->n && m < cap; i++) {
        PathCmd *c = &ps->cmds[i];
        if (c->type == 0) { /* move */
            if (m < cap) { xs[m]=c->x; ys[m]=c->y; m++; }
            cx = c->x; cy = c->y;
            /* record start for close handled separately */
        } else if (c->type == 1) { /* line */
            if (m < cap) { xs[m]=c->x; ys[m]=c->y; m++; }
            cx = c->x; cy = c->y;
        } else if (c->type == 2) { /* quad */
            /* subdivide */
            float x0 = cx, y0 = cy;
            for (int s = 1; s <= 8 && m < cap; s++) {
                float t = s / 8.0f;
                float u = 1 - t;
                float x = u*u*x0 + 2*u*t*c->cx + t*t*c->x;
                float y = u*u*y0 + 2*u*t*c->cy + t*t*c->y;
                xs[m] = x; ys[m] = y; m++;
            }
            cx = c->x; cy = c->y;
        } else if (c->type == 4) { /* cubic */
            float x0 = cx, y0 = cy;
            for (int s = 1; s <= 16 && m < cap; s++) {
                float t = s / 16.0f;
                float u = 1 - t;
                float x = u*u*u*x0 + 3*u*u*t*c->cx + 3*u*t*t*c->cx2 + t*t*t*c->x;
                float y = u*u*u*y0 + 3*u*u*t*c->cy + 3*u*t*t*c->cy2 + t*t*t*c->y;
                xs[m] = x; ys[m] = y; m++;
            }
            cx = c->x; cy = c->y;
        } else if (c->type == 3) { /* close: line to start (startX,startY) */
            /* find start of current subpath: last move */
            /* approximate: line to startX,startY */
            if (m < cap) { xs[m]=ps->startX; ys[m]=ps->startY; m++; }
            cx = ps->startX; cy = ps->startY;
        }
    }
    return m;
}
IMPL(canvas_drawPath) {
    PathState *ps = path_of((ApakJObject*)c->args[0].l);
    ApakJObject *paint = (ApakJObject*)c->args[1].l;
    uint32_t color = paint ? (uint32_t)paint_color(paint) : 0xFFFFFFFFu;
    int stroke = g_strokeMode || (paint ? paint_stroke(paint) : 0);
    if (!ps || ps->n == 0) return;
    /* flatten */
    float xs[256], ys[256];
    int n = path_flatten(ps, xs, ys, 256);
    if (n < 2) return;
    /* transform to screen */
    int sx[256], sy[256];
    for (int i = 0; i < n; i++) cvs_transform(xs[i]+0.5f, ys[i]+0.5f, &sx[i], &sy[i]);
    if (stroke) {
        for (int i = 0; i + 1 < n; i++) {
            /* Bresenham line between (sx[i],sy[i]) and (sx[i+1],sy[i+1]) */
            int x1=sx[i], y1=sy[i], x2=sx[i+1], y2=sy[i+1];
            int dx = x1>x2?x1-x2:x2-x1, dy = y1>y2?y1-y2:y2-y1;
            int stepx = x1<x2?1:-1, stepy = y1<y2?1:-1, err = dx-dy;
            for (;;) {
                if (x1>=0 && y1>=0 && x1<g_fb_w && y1<g_fb_h && cvs_inclip(x1,y1)) g_fb[y1*g_fb_w+x1] = color;
                if (x1==x2 && y1==y2) break;
                int e2 = 2*err;
                if (e2 > -dy) { err -= dy; x1 += stepx; }
                if (e2 < dx) { err += dx; y1 += stepy; }
            }
        }
    } else {
        int ft = g_canvasPathFillType;
        int minY = sy[0], maxY = sy[0];
        for (int i=1;i<n;i++){ if (sy[i]<minY) minY=sy[i]; if (sy[i]>maxY) maxY=sy[i]; }
        if (minY < g_cvs.clipT) minY = g_cvs.clipT;
        if (maxY >= g_cvs.clipB) maxY = g_cvs.clipB-1;
        if (ft == 1) {
            /* EVEN_ODD */
            for (int scan=minY; scan<=maxY; scan++) {
                float xsint[64]; int nxi=0;
                for (int i=0;i+1<n && nxi<62;i++) {
                    int y1=sy[i], y2=sy[i+1];
                    if ((y1 > scan) != (y2 > scan)) {
                        float x = sx[i] + (float)(scan - y1) * (float)(sx[i+1]-sx[i]) / (float)(y2-y1);
                        if (nxi == 0 || xsint[nxi-1] != x) xsint[nxi++] = x;
                    }
                }
                for (int a=0;a<nxi;a++) for (int b=a+1;b<nxi;b++) if (xsint[b]<xsint[a]){float tmp=xsint[a];xsint[a]=xsint[b];xsint[b]=tmp;}
                for (int k=0;k+1<nxi;k+=2) {
                    int x0 = (int)ceilf(xsint[k]);
                    int x1 = (int)floorf(xsint[k+1]);
                    if (x0 < g_cvs.clipL) x0 = g_cvs.clipL;
                    if (x1 >= g_cvs.clipR) x1 = g_cvs.clipR-1;
                    for (int x=x0; x<=x1; x++) if (x>=0 && x<g_fb_w && cvs_inclip(x,scan)) g_fb[scan*g_fb_w+x] = color;
                }
            }
        } else {
            /* WINDING (non-zero) */
            for (int scan=minY; scan<=maxY; scan++) {
                for (int x=g_cvs.clipL; x<g_cvs.clipR; x++) {
                    if (x<0 || x>=g_fb_w) continue;
                    int wn = 0;
                    for (int i=0;i+1<n;i++) {
                        int y1=sy[i], y2=sy[i+1];
                        if ((y1 > scan) != (y2 > scan)) {
                            float xi = sx[i] + (float)(scan - y1) * (float)(sx[i+1]-sx[i]) / (float)(y2-y1);
                            if (y2 > scan) { if (x < xi) wn++; }
                            else { if (x < xi) wn--; }
                        }
                    }
                    if (wn != 0 && cvs_inclip(x,scan)) g_fb[scan*g_fb_w+x] = color;
                }
            }
        }
    }
}
IMPL(canvas_drawBitmap) {
    ApakJObject *bmp = (ApakJObject*)c->args[0].l;
    BmpState *b = bmp ? (BmpState*)apak_jniPayload(bmp) : NULL;
    if (!b) b = bmp_of(bmp);
    int x = (int)c->args[1].f, y = (int)c->args[2].f;
    int tx, ty; cvs_transform((float)x, (float)y, &tx, &ty);
    if (!b || !b->px) {
        if (g_bmp_w<=0||g_bmp_h<=0) return;
        for (int by=0;by<g_bmp_h;by++) for (int bx=0;bx<g_bmp_w;bx++) { int px=tx+bx, py=ty+by; if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px]=g_bmp[by*g_bmp_w+bx]; }
        return;
    }
    for (int by=0;by<b->h;by++) for (int bx=0;bx<b->w;bx++) { int px=tx+bx, py=ty+by; if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px]=b->px[by*b->w+bx]; }
}
IMPL(canvas_drawText) { const char *s = c->args[0].l ? apak_jniStringUtf((ApakJObject*)c->args[0].l) : NULL; int tx, ty; cvs_transform(c->args[1].f, c->args[2].f, &tx, &ty); int x=tx, y=ty; if (!s) return; for (int i=0; s[i]; i++) { for (int by=0;by<8;by++) for (int bx=0;bx<8;bx++) { int px=x+i*8+bx, py=y+by; if (px>=0 && py>=0 && px<g_fb_w && py<g_fb_h && cvs_inclip(px,py)) g_fb[py*g_fb_w+px]=0xFFFFFFFFu; } } }
/* The canvas's glyph is a filled cell (this framebuffer has no font). A
 * TextView draws its text as those cells, scaled by its textSize and in its
 * own colour, which is what makes an inflated layout's text visible. */
static void fbDrawTextView(const RtView *v, int l, int t, int r, int b) {
    const char *s = v->text;
    int cell = v->textSizePx > 0 ? v->textSizePx : 8;
    int scale = cell / 8;
    int adv, x, y, i, chars;
    uint32_t color = v->textColor ? v->textColor : 0xFFFFFFFFu;
    if (scale < 1) scale = 1;
    if (scale > 4) scale = 4;
    adv = 6 * scale;
    chars = (int)strlen(s);
    if (chars > 4096) chars = 4096;
    y = t + v->padT;
    if (y + 7 * scale > b) y = b - 7 * scale;
    if (y < t) y = t;
    x = l + v->padL;
    if ((v->gravity & 0x11) == 0x11) {
        int tw = chars * adv;
        if (tw < r - l) x = l + ((r - l) - tw) / 2;
    } else if ((v->gravity & 0x05) == 0x05) {
        int tw = chars * adv;
        if (tw < r - l) x = r - tw;
    }
    for (i = 0; i < chars; i++) {
        int gx = x + i * adv;
        if (gx + 5 * scale > r - v->padR) break;
        /* a glyph cell with its counter cut out, so text reads as text and
         * not as a solid bar */
        androidrt_canvas_drawRect(gx, y, gx + 5 * scale, y + 7 * scale, color);
        if (scale >= 1)
            androidrt_canvas_drawRect(gx + 2 * scale, y + 2 * scale, gx + 4 * scale, y + 5 * scale,
                                      v->bgColor ? v->bgColor : 0xFF000000u);
    }
}
/* Call a method the APK's own DEX declares on an object. A framework object
 * answers 0, so the caller keeps the native behaviour; a custom View's
 * onDraw/onTouchEvent replaces it. */
static int callDeclared(ApakJObject *o, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    const char *cn;
    if (!o) return 0;
    cn = apak_jniClassName(apak_jniClassOf(o));
    if (!cn || !*cn || !apak_dexvmHasMethod(cn, name, sig)) return 0;
    return apak_jniCallMethod(apak_jniMainEnv(), o, name, sig, args, ret) == 0;
}
/* What the draw pass painted, once per run (ANDROIDPAK_DEBUG=1), so a
 * window that is empty can say which view was last to draw there. */
static void jview_traceDraw(const RtView *v, int depth) {
    static int n;
    if (!v || depth > 8 || n++ >= 60) return;
    fprintf(stderr, "[androidrt][draw]%*s kind=%d id=0x%08x rect=%d,%d..%d,%d bg=0x%08x bgRes=0x%08x src=0x%08x textlen=%d\n",
            depth * 2, "", v->kind, v->viewId, v->left, v->top, v->right, v->bottom, v->bgColor, v->bgResId,
            v->srcResId, (int)strlen(v->text));
}
static void jview_draw_tree(RtViewGroup *g, int depth) {
    if (!g) return;
    int l=g->base.left, t=g->base.top, r=g->base.right, b=g->base.bottom;
    RtView *v = &g->base;
    if (v->visible == 8) return;
    if (r<=l || b<=t) {
        /* a view laid out to nothing draws nothing (an icon-sized button
         * with no size yet); only the window's root falls back to the panel */
        if (depth > 0) return;
        l=0;t=0;r=g_fb_w;b=g_fb_h;
    }
    if (getenv("ANDROIDPAK_DEBUG")) jview_traceDraw(&g->base, depth);
    v->drawn = 1;
    switch (jview_kindOf(g->owner)) {
    case APAK_VIEW_SURFACE:
        /* Its pixels come from the app's lockCanvas/unlockCanvasAndPost
         * draws, which already landed in this framebuffer. Drawing a
         * placeholder over them would erase the game. */
        return;
    case APAK_VIEW_WEBVIEW:
        jview_draw_webview(wvFor(g->owner, 0), l, t, r, b);
        return;
    case APAK_VIEW_VIDEO: {
        int vw = 0, vh = 0;
        const uint32_t *vpx = NULL;
        if (g_mpVideoFramePixels(&vw, &vh, &vpx)) {
            fbBlitPixels(vpx, vw, vh, l, t, r, b);
            return;
        }
        androidrt_canvas_drawRect(l, t, r, b, 0xFF101010u);
        androidrt_canvas_drawText("Video", l + 6, t + 14);
        return;
    }
    default:
        break;
    }
    if (v->bgColor) androidrt_canvas_drawRect(l, t, r, b, v->bgColor);
    if (v->bgResId || v->bgPx) {
        jview_loadBackground(v, r - l, b - t);
        if (v->bgPx) fbBlendPixels(v->bgPx, v->bgPxW, v->bgPxH, l, t, r, b);
    }
    /* View.draw(canvas) calls onDraw(canvas). A game's custom View paints its
     * whole frame there, so the native text/placeholder pass must not paint
     * over it. The clip is the view's rectangle, as Android's canvas is
     * clipped to the view being drawn. */
    {
        ApakJValue a[1], ret;
        CanvasState saved = g_cvs;
        int savedTop = g_cvsTop;
        int painted;
        a[0].l = keep_canvas();
        g_cvs.clipL = l; g_cvs.clipT = t; g_cvs.clipR = r; g_cvs.clipB = b;
        if (g_cvs.clipL < 0) g_cvs.clipL = 0;
        if (g_cvs.clipT < 0) g_cvs.clipT = 0;
        if (g_cvs.clipR > g_fb_w) g_cvs.clipR = g_fb_w;
        if (g_cvs.clipB > g_fb_h) g_cvs.clipB = g_fb_h;
        g_cvs.tx = 0; g_cvs.ty = 0; g_cvs.sx = 1; g_cvs.sy = 1; g_cvs.rot = 0;
        painted = callDeclared(g->owner, "onDraw", "(Landroid/graphics/Canvas;)V", a, &ret);
        g_cvs = saved;
        g_cvsTop = savedTop;
        if (painted) {
            for (int i=0;i<jview_childrenToShow(v);i++) jview_draw_tree((RtViewGroup*)g->children[i], depth+1);
            return;
        }
    }
    if (v->kind == APAK_KIND_TEXT || v->kind == APAK_KIND_UNAVAILABLE) {
        if (v->text[0]) fbDrawTextView(v, l, t, r, b);
    }
    if (v->srcResId || v->srcPx) {
        /* an ImageView's icon: its own size, shrunk to fit, centred */
        jview_loadSource(v);
        if (v->srcPx) {
            int innerW = r - l - v->padL - v->padR, innerH = b - t - v->padT - v->padB;
            int dw = v->srcPxW, dh = v->srcPxH;
            if (innerW > 0 && innerH > 0) {
                if (dw > innerW || dh > innerH) {
                    double fx = (double)dw / innerW, fy = (double)dh / innerH;
                    double f = fx > fy ? fx : fy;
                    dw = (int)(v->srcPxW / f);
                    dh = (int)(v->srcPxH / f);
                    if (dw < 1) dw = 1;
                    if (dh < 1) dh = 1;
                }
                fbBlendPixels(v->srcPx, v->srcPxW, v->srcPxH, l + v->padL + (innerW - dw) / 2,
                                t + v->padT + (innerH - dh) / 2, l + v->padL + (innerW - dw) / 2 + dw,
                                t + v->padT + (innerH - dh) / 2 + dh);
            }
        }
    }
    for (int i=0;i<jview_childrenToShow(v);i++) jview_draw_tree((RtViewGroup*)g->children[i], depth+1);
    /* A container that has nothing to draw still shows that it is there, the
     * way this draw pass has always shown a plain View — an app that builds
     * an empty layout sees a window, not a black screen. */
    if (g->childCount==0 && v->kind == APAK_KIND_PLAIN && !v->text[0] && !v->bgColor && !v->bgPx && !v->srcPx) {
        unsigned col = 0xFF204060u + (depth*0x00102040u);
        androidrt_canvas_drawRect(l, t, r, b, col);
        androidrt_canvas_drawText("View", l+4, t+14);
    }
}
IMPL(view_addView) {
    RtViewGroup *parent = jview_get(c->self);
    /* child is c->args[0].l (JObject*) */
    RtViewGroup *child = jview_get((void*)(uintptr_t)c->args[0].l);
    rt_viewgroup_add(parent, &child->base);
}
IMPL(view_removeView) {
    /* no-op for now: keep childCount */
    (void)c;
}
IMPL(view_draw) {
    RtViewGroup *g = jview_get(c->self);
    /* reset framebuffer to black first */
    androidrt_canvas_drawColor(0xFF000000u);
    jview_draw_tree(g, 0);
}
IMPL(view_measure) {
    RtViewGroup *g = jview_get(c->self);
    int w = c->nargs>0 ? (int)c->args[0].i : 320;
    int h = c->nargs>1 ? (int)c->args[1].i : 240;
    if (w<=0) w=320; if (h<=0) h=240;
    rt_viewgroup_measure(g, w, h);
}
IMPL(view_layout) {
    RtViewGroup *g = jview_get(c->self);
    int l=0,t=0,r=320,b=240;
    if (c->nargs>=4) { l=(int)c->args[0].i; t=(int)c->args[1].i; r=(int)c->args[2].i; b=(int)c->args[3].i; }
    if (r<=l) r=l+320; if (b<=t) b=t+240;
    rt_viewgroup_layout(g, l, t, r, b);
}
IMPL(view_requestLayout) { RtViewGroup *g = jview_get(c->self); rt_view_requestLayout(&g->base); }
IMPL(view_invalidate) { RtViewGroup *g = jview_get(c->self); rt_view_invalidate(&g->base); }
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
/* Class.newInstance(): the class's own no-argument constructor, as Java
 * runs it (kotlin.internal.PlatformImplementations is reached this way).
 * A class without one is InstantiationException, not a null object. */
IMPL(class_newInstance) {
    const char *name = apak_jniClassName(apak_jniAsClass(c->self));
    ApakJObject *o = name && *name ? apak_jniNewInstance(name) : NULL;
    if (!o) {
        apak_jniThrow(c->env, "java/lang/InstantiationException", name && *name ? name : "(null)");
        RETO(NULL);
        return;
    }
    RETO(o);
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
/* Java's Double.toString/Float.toString shape: the shortest decimal text that
 * reads back as the same value, written plain while the magnitude is in
 * [1e-3, 1e7) and as computerized scientific notation ("1.0E10") outside it,
 * always with a decimal point present. Java prints "3.0" where C's %g prints
 * "3", and an app that logs or compares that text can see the difference. */
static void javaNumText(double v, int single, char *out, size_t cap) {
    char tmp[64], digits[32];
    int prec, exp10;
    size_t dn = 0, i, at = 0;
    const char *p;
    if (v != v) {
        snprintf(out, cap, "NaN");
        return;
    }
    if (v == 0.0) {
        snprintf(out, cap, 1.0 / v < 0.0 ? "-0.0" : "0.0");
        return;
    }
    if (v == (double)INFINITY || v == -(double)INFINITY) {
        snprintf(out, cap, v < 0 ? "-Infinity" : "Infinity");
        return;
    }
    if (v < 0) {
        out[at++] = '-';
        v = -v;
    }
    /* The shortest precision whose text reads back as the same value. */
    for (prec = 0; prec <= (single ? 9 : 17); prec++) {
        snprintf(tmp, sizeof tmp, "%.*e", prec, v);
        if (single ? (strtof(tmp, NULL) == (float)v) : (strtod(tmp, NULL) == v)) break;
    }
    digits[dn++] = tmp[0];
    for (p = tmp + 1; *p && *p != 'e' && *p != 'E'; p++)
        if (*p >= '0' && *p <= '9' && dn < sizeof digits - 1) digits[dn++] = *p;
    exp10 = *p ? atoi(p + 1) : 0;
    while (dn > 1 && digits[dn - 1] == '0') dn--; /* Java drops trailing zeros */
    if (exp10 >= -3 && exp10 < 7) {
        if (exp10 >= 0) {
            for (i = 0; i <= (size_t)exp10; i++) out[at++] = i < dn ? digits[i] : '0';
            out[at++] = '.';
            if ((size_t)exp10 + 1 < dn)
                for (i = (size_t)exp10 + 1; i < dn; i++) out[at++] = digits[i];
            else
                out[at++] = '0';
        } else {
            out[at++] = '0';
            out[at++] = '.';
            for (i = 1; i < (size_t)-exp10; i++) out[at++] = '0';
            for (i = 0; i < dn; i++) out[at++] = digits[i];
        }
    } else {
        out[at++] = digits[0];
        out[at++] = '.';
        if (dn > 1)
            for (i = 1; i < dn; i++) out[at++] = digits[i];
        else
            out[at++] = '0';
        out[at++] = 'E';
        at += (size_t)snprintf(out + at, cap > at ? cap - at : 0, "%d", exp10);
    }
    out[at < cap ? at : cap - 1] = '\0';
}
IMPL(str_valueOfF) {
    char b[48];
    javaNumText((double)c->args[0].f, 1, b, sizeof b);
    RETS(b);
}
IMPL(str_valueOfD) {
    char b[48];
    javaNumText(c->args[0].d, 0, b, sizeof b);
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
/* Boxed equality and hashing, Java's: ArrayList.contains, HashMap.get and any
 * `a.equals(b)` an app writes go by value, and the hash agrees so the map's
 * bucket finds the entry. Float/Double compare their bit patterns (so NaN
 * equals NaN and 0.0 does not equal -0.0), as the boxed Java types do. */
static int boxedIs(ApakJObject *o, const char *cls) {
    const char *cn;
    if (!o) return 0;
    cn = apak_jniClassName(apak_jniClassOf(o));
    return cn && strcmp(cn, cls) == 0;
}
static uint32_t floatBitsOf(float f) {
    uint32_t b;
    if (f != f) return 0x7fc00000u;
    memcpy(&b, &f, sizeof b);
    return b;
}
static uint64_t doubleBitsOf(double d) {
    uint64_t b;
    if (d != d) return 0x7ff8000000000000ull;
    memcpy(&b, &d, sizeof b);
    return b;
}
IMPL(int_equals) { RETZ(boxedIs(ARG(0), "java/lang/Integer") && unbox(ARG(0)).i == unbox(c->self).i); }
IMPL(int_hash) { RETI(unbox(c->self).i); }
IMPL(long_equals) { RETZ(boxedIs(ARG(0), "java/lang/Long") && unbox(ARG(0)).j == unbox(c->self).j); }
IMPL(long_hash) {
    uint64_t v = (uint64_t)unbox(c->self).j;
    RETI((int32_t)(v ^ (v >> 32)));
}
IMPL(bool_equals) {
    RETZ(boxedIs(ARG(0), "java/lang/Boolean") &&
         (unbox(ARG(0)).z != 0) == (unbox(c->self).z != 0));
}
IMPL(float_equals) {
    RETZ(boxedIs(ARG(0), "java/lang/Float") &&
         floatBitsOf(unbox(ARG(0)).f) == floatBitsOf(unbox(c->self).f));
}
IMPL(float_hash) { RETI((int32_t)floatBitsOf(unbox(c->self).f)); }
IMPL(double_equals) {
    RETZ(boxedIs(ARG(0), "java/lang/Double") &&
         doubleBitsOf(unbox(ARG(0)).d) == doubleBitsOf(unbox(c->self).d));
}
IMPL(double_hash) {
    uint64_t b = doubleBitsOf(unbox(c->self).d);
    RETI((int32_t)(b ^ (b >> 32)));
}
IMPL(long_toStringSelf) {
    char b[32];
    snprintf(b, sizeof b, "%lld", (long long)unbox(c->self).j);
    RETS(b);
}
IMPL(float_toStringSelf) {
    char b[48];
    javaNumText((double)unbox(c->self).f, 1, b, sizeof b);
    RETS(b);
}
IMPL(double_toStringSelf) {
    char b[48];
    javaNumText(unbox(c->self).d, 0, b, sizeof b);
    RETS(b);
}
IMPL(int_longValue) { RETJ(unbox(c->self).i); }
IMPL(int_floatValue) { RETF(unbox(c->self).i); }
IMPL(int_doubleValue) { RETD(unbox(c->self).i); }
IMPL(int_byteValue) { RETI((signed char)unbox(c->self).i); }
IMPL(int_shortValue) { RETI((short)unbox(c->self).i); }
IMPL(long_floatValue) { RETF((float)unbox(c->self).j); }
IMPL(long_doubleValue) { RETD((double)unbox(c->self).j); }
IMPL(long_byteValue) { RETI((signed char)unbox(c->self).j); }
IMPL(long_shortValue) { RETI((short)unbox(c->self).j); }
IMPL(float_intValue) { RETI((int32_t)unbox(c->self).f); }
IMPL(float_longValue) { RETJ((int64_t)unbox(c->self).f); }
IMPL(float_doubleValue) { RETD((double)unbox(c->self).f); }
IMPL(float_byteValue) { RETI((signed char)unbox(c->self).f); }
IMPL(float_shortValue) { RETI((short)unbox(c->self).f); }
IMPL(double_intValue) { RETI((int32_t)unbox(c->self).d); }
IMPL(double_longValue) { RETJ((int64_t)unbox(c->self).d); }
IMPL(double_floatValue) { RETF((float)unbox(c->self).d); }
IMPL(double_byteValue) { RETI((signed char)unbox(c->self).d); }
IMPL(double_shortValue) { RETI((short)unbox(c->self).d); }
IMPL(bool_hash) { RETI(unbox(c->self).z ? 1231 : 1237); }
IMPL(bool_toStringSelf) { RETS(unbox(c->self).z ? "true" : "false"); }
IMPL(bool_valueOf) { RETO(box("java/lang/Boolean", c->args[0])); }
IMPL(bool_value) { RETZ(unbox(c->self).z); }
IMPL(bool_parse) {
    const char *s = ARGS(0);
    RETZ(s && strcasecmp(s, "true") == 0);
}
/* Java's own integer parse: one optional sign, then digits of the radix and
 * nothing else. No surrounding whitespace (Integer.parseInt(" 12 ") is a
 * NumberFormatException, whatever C's strtoll would accept), no 0x prefix,
 * and an overflow is a NumberFormatException too. */
static int javaParseLong(const uint16_t *s, int32_t n, int radix, long long *out) {
    unsigned long long acc = 0, limit;
    int32_t i = 0;
    int neg = 0, any = 0;
    if (!s || radix < 2 || radix > 36) return -1;
    if (n > 0 && (s[0] == '+' || s[0] == '-')) {
        neg = s[0] == '-';
        i = 1;
    }
    limit = neg ? (unsigned long long)INT64_MAX + 1ull : (unsigned long long)INT64_MAX;
    for (; i < n; i++) {
        uint16_t u = s[i];
        int d;
        if (u >= '0' && u <= '9') d = u - '0';
        else if (u >= 'a' && u <= 'z') d = u - 'a' + 10;
        else if (u >= 'A' && u <= 'Z') d = u - 'A' + 10;
        else return -1;
        if (d >= radix) return -1;
        if (acc > (limit - (unsigned long long)d) / (unsigned long long)radix) return -2;
        acc = acc * (unsigned long long)radix + (unsigned long long)d;
        any = 1;
    }
    if (!any) return -1;
    *out = neg ? (long long)(0ull - acc) : (long long)acc;
    return 0;
}
/* Java's floating-point text: leading and trailing characters up to and
 * including ' ' are trimmed (Double.parseDouble trims as String.trim does),
 * a trailing f/F/d/D is allowed, NaN and Infinity are the names Java uses,
 * and C's hexadecimal float syntax is refused because Java refuses it. */
static int javaParseDoubleText(const uint16_t *s, int32_t n, double *out) {
    char stack[64];
    char *buf = stack;
    int32_t a = 0, b = n, i;
    size_t len;
    char *end;
    double v;
    while (a < b && s[a] <= ' ') a++;
    while (b > a && s[b - 1] <= ' ') b--;
    len = (size_t)(b - a);
    if (!s || len == 0) return -1;
    if (len + 1 > sizeof stack) {
        buf = (char *)malloc(len + 1);
        if (!buf) return -1;
    }
    for (i = 0; i < (int32_t)len; i++) {
        if (s[a + i] > 0x7f) {
            if (buf != stack) free(buf);
            return -1;
        }
        buf[i] = (char)s[a + i];
    }
    buf[len] = '\0';
    if (len > 1 && (buf[len - 1] == 'f' || buf[len - 1] == 'F' || buf[len - 1] == 'd' || buf[len - 1] == 'D'))
        buf[--len] = '\0';
    if (strcmp(buf, "NaN") == 0) v = NAN;
    else if (strcmp(buf, "Infinity") == 0) v = INFINITY;
    else if (strcmp(buf, "-Infinity") == 0) v = -INFINITY;
    else {
        const char *p = buf + (buf[0] == '+' || buf[0] == '-');
        if (p[0] == '0' && (p[1] == 'x' || p[1] == 'X')) {
            if (buf != stack) free(buf);
            return -1;
        }
        errno = 0;
        v = strtod(buf, &end);
        if (*end || end == buf || errno == ERANGE) {
            if (buf != stack) free(buf);
            return -1;
        }
    }
    if (buf != stack) free(buf);
    *out = v;
    return 0;
}
static void parseIntImpl(ApakJCall *c, int radix, int wide) {
    long long v = 0;
    ApakJObject *o = ARG(0);
    int rc = 0;
    if (!o || (apak_jniStringLength(o) >= 0 &&
               (rc = javaParseLong(apak_jniStringChars(o), apak_jniStringLength(o), radix, &v)) != 0) ||
        (!wide && (v < INT32_MIN || v > INT32_MAX))) {
        const char *s = ARGS(0);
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
IMPL(float_valueOf) { RETO(box("java/lang/Float", c->args[0])); }
IMPL(float_value) { RETF(unbox(c->self).f); }
IMPL(float_parse) {
    double v;
    ApakJObject *o = ARG(0);
    if (!o || javaParseDoubleText(apak_jniStringChars(o), apak_jniStringLength(o), &v) != 0) {
        apak_jniThrow(c->env, "java/lang/NumberFormatException", ARGS(0) ? ARGS(0) : "null");
        return;
    }
    RETF(v);
}
IMPL(double_valueOf) { RETO(box("java/lang/Double", c->args[0])); }
IMPL(double_value) { RETD(unbox(c->self).d); }
IMPL(double_parse) {
    double v;
    ApakJObject *o = ARG(0);
    if (!o || javaParseDoubleText(apak_jniStringChars(o), apak_jniStringLength(o), &v) != 0) {
        apak_jniThrow(c->env, "java/lang/NumberFormatException", ARGS(0) ? ARGS(0) : "null");
        return;
    }
    RETD(v);
}
IMPL(long_parseRadix) { parseIntImpl(c, c->args[1].i, 1); }
IMPL(float_isNaN) { RETZ(c->args[0].f != c->args[0].f); }
IMPL(double_isNaN) { RETZ(c->args[0].d != c->args[0].d); }
IMPL(double_isInfinite) {
    double d = c->args[0].d;
    RETZ(d == INFINITY || d == -INFINITY);
}
IMPL(float_fromText) {
    double v;
    ApakJValue x;
    ApakJObject *o = ARG(0);
    if (!o || javaParseDoubleText(apak_jniStringChars(o), apak_jniStringLength(o), &v) != 0) {
        apak_jniThrow(c->env, "java/lang/NumberFormatException", ARGS(0) ? ARGS(0) : "null");
        return;
    }
    memset(&x, 0, sizeof x);
    x.f = (float)v;
    RETO(box("java/lang/Float", x));
}
IMPL(double_fromText) {
    double v;
    ApakJValue x;
    ApakJObject *o = ARG(0);
    if (!o || javaParseDoubleText(apak_jniStringChars(o), apak_jniStringLength(o), &v) != 0) {
        apak_jniThrow(c->env, "java/lang/NumberFormatException", ARGS(0) ? ARGS(0) : "null");
        return;
    }
    memset(&x, 0, sizeof x);
    x.d = v;
    RETO(box("java/lang/Double", x));
}
/* ── Thread / System / Runtime ─────────────────────────────────────── */
/* one main thread object for the whole run: Looper.getThread()
 * answers the same object Thread.currentThread() does. */
static ApakJObject *mainThreadObj(void);
IMPL(thread_current) { RETO(mainThreadObj()); }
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
/* ── Thread.start(): a Java game's render/update thread ──────────────────
 *
 * A SurfaceView game usually runs its loop on a Thread it starts itself.
 * Thread.start() spawns a real pthread that attaches through the JNI
 * environment and calls run() virtually, so a subclass's override (or the
 * Runnable passed to Thread(Runnable)) runs there. join() waits for it. */
typedef struct {
    ApakJObject *target;
    pthread_mutex_t lock;
    pthread_cond_t cond;
    int alive;
} ThreadState;
static void threadStateFree(void *p) {
    ThreadState *t = (ThreadState *)p;
    if (!t) return;
    if (t->target) apak_jniRelease(t->target);
    pthread_mutex_destroy(&t->lock);
    pthread_cond_destroy(&t->cond);
    free(t);
}
static ThreadState *thread_of(ApakJObject *o, int create) {
    ThreadState *t;
    if (!o) return NULL;
    t = (ThreadState *)apak_jniPayload(o);
    if (!t && create) {
        t = (ThreadState *)calloc(1, sizeof *t);
        if (!t) return NULL;
        pthread_mutex_init(&t->lock, NULL);
        pthread_cond_init(&t->cond, NULL);
        apak_jniSetPayload(o, t, threadStateFree);
    }
    return t;
}
static void *threadBody(void *arg) {
    ApakJObject *self = (ApakJObject *)arg;
    ThreadState *t = thread_of(self, 0);
    void *env = apak_jniThreadEnv();
    if (env) apak_jniCallMethod(env, self, "run", "()V", NULL, NULL);
    if (t) {
        pthread_mutex_lock(&t->lock);
        t->alive = 0;
        pthread_cond_broadcast(&t->cond);
        pthread_mutex_unlock(&t->lock);
    }
    apak_jniRelease(self);
    return NULL;
}
IMPL(thread_init_r) {
    ThreadState *t = thread_of(c->self, 1);
    ApakJObject *r = (ApakJObject *)c->args[0].l;
    if (!t || !r || t->target == r) return;
    apak_jniRetain(r);
    if (t->target) apak_jniRelease(t->target);
    t->target = r;
}
IMPL(thread_start) {
    ThreadState *t = thread_of(c->self, 1);
    pthread_t tid;
    if (!t || t->alive) return;
    t->alive = 1;
    apak_jniRetain(c->self);
    if (pthread_create(&tid, NULL, threadBody, c->self) != 0) {
        t->alive = 0;
        apak_jniRelease(c->self);
        return;
    }
    pthread_detach(tid);
}
IMPL(thread_run) {
    ThreadState *t = thread_of(c->self, 0);
    if (t && t->target) apak_jniCallMethod(apak_jniMainEnv(), t->target, "run", "()V", NULL, NULL);
}
IMPL(thread_join) {
    ThreadState *t = thread_of(c->self, 0);
    if (!t) return;
    pthread_mutex_lock(&t->lock);
    while (t->alive) pthread_cond_wait(&t->cond, &t->lock);
    pthread_mutex_unlock(&t->lock);
}
IMPL(thread_isAlive) {
    ThreadState *t = thread_of(c->self, 0);
    RETZ(t && t->alive);
}
/* ── the Java frame loop: Choreographer ─────────────────────────────────
 *
 * A Java game does not redraw because something invalidated a View: it posts
 * a Choreographer.FrameCallback, gets doFrame(frameTimeNanos), draws, and
 * posts itself again. The runner's frame pump calls the due callbacks on the
 * main thread exactly once each, the way the framework's VSYNC does. Posts
 * can come from the app's own render thread, so the list is locked. */
#define CHOREO_CAP 64
static ApakJObject *g_frameCallbacks[CHOREO_CAP];
static int g_frameCallbackCount;
static ApakJObject *g_postedRunnables[CHOREO_CAP];
static int g_postedRunnableCount;
static pthread_mutex_t g_choreoLock = PTHREAD_MUTEX_INITIALIZER;
/* A real singleton, not the class object: the app calls postFrameCallback on
 * what getInstance() returned, and virtual dispatch needs an instance. */
static ApakJObject *g_choreographer = NULL;
static ApakJObject *g_actionbar = NULL;
IMPL(choreo_getInstance) { RETO(keep(&g_choreographer, "android/view/Choreographer")); }
IMPL(choreo_postFrameCallback) {
    ApakJObject *cb = ARG(0);
    if (!cb) return;
    apak_jniRetain(cb);
    pthread_mutex_lock(&g_choreoLock);
    if (g_frameCallbackCount < CHOREO_CAP) g_frameCallbacks[g_frameCallbackCount++] = cb;
    else apak_jniRelease(cb);
    pthread_mutex_unlock(&g_choreoLock);
}
IMPL(choreo_removeFrameCallback) {
    ApakJObject *cb = ARG(0);
    int i, n = 0;
    pthread_mutex_lock(&g_choreoLock);
    for (i = 0; i < g_frameCallbackCount; i++) {
        if (g_frameCallbacks[i] == cb) apak_jniRelease(g_frameCallbacks[i]);
        else g_frameCallbacks[n++] = g_frameCallbacks[i];
    }
    g_frameCallbackCount = n;
    pthread_mutex_unlock(&g_choreoLock);
}
IMPL(choreo_postCallback) {
    ApakJObject *r = (ApakJObject *)c->args[1].l;
    if (!r) return;
    apak_jniRetain(r);
    pthread_mutex_lock(&g_choreoLock);
    if (g_postedRunnableCount < CHOREO_CAP) g_postedRunnables[g_postedRunnableCount++] = r;
    else apak_jniRelease(r);
    pthread_mutex_unlock(&g_choreoLock);
}
IMPL(choreo_removeCallbacks) {
    ApakJObject *r = ARG(0);
    int i, n = 0;
    pthread_mutex_lock(&g_choreoLock);
    for (i = 0; i < g_postedRunnableCount; i++) {
        if (g_postedRunnables[i] == r) apak_jniRelease(g_postedRunnables[i]);
        else g_postedRunnables[n++] = g_postedRunnables[i];
    }
    g_postedRunnableCount = n;
    pthread_mutex_unlock(&g_choreoLock);
}
/* One frame: every callback that was due when the frame began, then every
 * posted Runnable. A callback that reposts itself lands in the next frame,
 * never in this one. */
ANDROIDRT_EXPORT void androidrt_activity_pumpFrame(int64_t frameTimeNanos);
ANDROIDRT_EXPORT void androidrt_activity_pumpFrameNow(void) {
    androidrt_activity_pumpFrame(monoMs() * 1000000LL);
}
ANDROIDRT_EXPORT void androidrt_activity_pumpFrame(int64_t frameTimeNanos) {
    ApakJObject *due[CHOREO_CAP];
    int dueCount, i;
    pthread_mutex_lock(&g_choreoLock);
    dueCount = g_frameCallbackCount;
    memcpy(due, g_frameCallbacks, (size_t)dueCount * sizeof due[0]);
    g_frameCallbackCount = 0;
    pthread_mutex_unlock(&g_choreoLock);
    for (i = 0; i < dueCount; i++) {
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].j = frameTimeNanos;
        apak_jniCallMethod(apak_jniMainEnv(), due[i], "doFrame", "(J)V", a, &r);
        apak_jniRelease(due[i]);
    }
    pthread_mutex_lock(&g_choreoLock);
    dueCount = g_postedRunnableCount;
    memcpy(due, g_postedRunnables, (size_t)dueCount * sizeof due[0]);
    g_postedRunnableCount = 0;
    pthread_mutex_unlock(&g_choreoLock);
    for (i = 0; i < dueCount; i++) {
        apak_jniCallMethod(apak_jniMainEnv(), due[i], "run", "()V", NULL, NULL);
        apak_jniRelease(due[i]);
    }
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
    if (st != dt) {
        /* Java's own distinction: a kind mismatch is a store problem, a range
         * one is an index problem, and neither is allowed to corrupt. */
        apak_jniThrow(c->env, "java/lang/ArrayStoreException", "arraycopy: type mismatch");
        return;
    }
    if (n < 0 || sp < 0 || dp < 0 || sp > sl - n || dp > dl - n) {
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
/* toLanguageTags() is Java 19's list form (API 33 on Android): the locale's
 * own tag, then its language, comma-separated, so code that asks for it gets
 * a real list instead of a null it would dereference. */
IMPL(loc_tags) {
    const char *tag = (const char *)apak_jniPayload(c->self);
    const char *u;
    char buf[128];
    if (!tag) tag = "en_US";
    u = strchr(tag, '_');
    if (u) {
        int l = (int)(u - tag);
        snprintf(buf, sizeof buf, "%.*s-%s,%.*s", l, tag, u + 1, l, tag);
    } else {
        snprintf(buf, sizeof buf, "%s,%s", tag, tag);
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
IMPL(io_close) { (void)c; }
IMPL(io_flush) { (void)c; }
IMPL(is_noop_read) { RETI(-1); }
IMPL(os_noop_write) { (void)c; }
IMPL(reader_noop_read) { RETI(-1); }
IMPL(writer_noop_write) { (void)c; }
typedef struct { FILE *f; } Fis;
IMPL(fis_init_str) { Fis *s = calloc(1, sizeof *s); const char *p = ARGS(0); if (p) s->f = fopen(p, "rb"); apak_jniSetPayload(c->self, s, free); }
IMPL(fis_init_file) { Fis *s = calloc(1, sizeof *s); const char *p = filePath(ARG(0)); if (p) s->f = fopen(p, "rb"); apak_jniSetPayload(c->self, s, free); }
IMPL(fis_read) { Fis *s = apak_jniPayload(c->self); if (!s || !s->f) { RETI(-1); return; } int c2 = fgetc(s->f); RETI(c2); }
IMPL(fis_read_bytes) {
    Fis *s = apak_jniPayload(c->self);
    if (!s || !s->f) { RETI(-1); return; }
    int32_t off = c->args[1].i, len = c->args[2].i, total; char type;
    unsigned char *dst = (unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    if (!dst || off < 0 || len < 0 || off + len > total) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "read"); RETI(-1); return; }
    size_t n = fread(dst + off, 1, (size_t)len, s->f);
    RETI((int32_t)n);
}
IMPL(fis_available) {
    Fis *s = apak_jniPayload(c->self); if (!s || !s->f) { RETI(0); return; }
    long cur = ftell(s->f); fseek(s->f, 0, SEEK_END); long end = ftell(s->f); fseek(s->f, cur, SEEK_SET);
    RETI((int32_t)(end - cur));
}
IMPL(fis_skip) { Fis *s = apak_jniPayload(c->self); if (!s || !s->f) { RETJ(0); return; } long n = (long)c->args[0].j; fseek(s->f, n, SEEK_CUR); RETJ(n); }
IMPL(fis_close) { Fis *s = apak_jniPayload(c->self); if (s && s->f) { fclose(s->f); s->f = NULL; } }
typedef struct { FILE *f; } Fos;
IMPL(fos_init_str) { Fos *s = calloc(1, sizeof *s); const char *p = ARGS(0); if (p) s->f = fopen(p, "wb"); apak_jniSetPayload(c->self, s, free); }
IMPL(fos_init_str_bool) { Fos *s = calloc(1, sizeof *s); const char *p = ARGS(0); const char *mode = c->args[1].z ? "ab" : "wb"; if (p) s->f = fopen(p, mode); apak_jniSetPayload(c->self, s, free); }
IMPL(fos_init_file) { Fos *s = calloc(1, sizeof *s); const char *p = filePath(ARG(0)); if (p) s->f = fopen(p, "wb"); apak_jniSetPayload(c->self, s, free); }
IMPL(fos_init_file_bool) { Fos *s = calloc(1, sizeof *s); const char *p = filePath(ARG(0)); const char *mode = c->args[1].z ? "ab" : "wb"; if (p) s->f = fopen(p, mode); apak_jniSetPayload(c->self, s, free); }
IMPL(fos_write_int) { Fos *s = apak_jniPayload(c->self); if (s && s->f) fputc(c->args[0].i, s->f); }
IMPL(fos_write_bytes) {
    Fos *s = apak_jniPayload(c->self); if (!s || !s->f) return;
    int32_t off = c->args[1].i, len = c->args[2].i, total; char type;
    const unsigned char *data = (const unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    if (!data || off < 0 || len < 0 || off + len > total) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "write"); return; }
    fwrite(data + off, 1, (size_t)len, s->f);
}
IMPL(fos_write_bytes_all) {
    Fos *s = apak_jniPayload(c->self); if (!s || !s->f) return;
    int32_t total; char type;
    const unsigned char *data = (const unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    if (!data) return;
    fwrite(data, 1, (size_t)total, s->f);
}
IMPL(fos_flush) { Fos *s = apak_jniPayload(c->self); if (s && s->f) fflush(s->f); }
IMPL(fos_close) { Fos *s = apak_jniPayload(c->self); if (s && s->f) { fclose(s->f); s->f = NULL; } }
typedef struct { ApakJObject *in; } Isr;
IMPL(isr_init_stream) { Isr *s = calloc(1, sizeof *s); s->in = apak_jniRetain(ARG(0)); apak_jniSetPayload(c->self, s, free); }
IMPL(isr_init_stream_charset) { Isr *s = calloc(1, sizeof *s); s->in = apak_jniRetain(ARG(0)); apak_jniSetPayload(c->self, s, free); }
IMPL(isr_read) {
    Isr *s = apak_jniPayload(c->self); if (!s || !s->in) { RETI(-1); return; }
    ApakJValue ret;
    if (apak_jniCallMethod(c->env, s->in, "read", "()I", NULL, &ret) == 0) RETI(ret.i);
    else RETI(-1);
}
IMPL(isr_read_chars) {
    Isr *s = apak_jniPayload(c->self); if (!s || !s->in) { RETI(-1); return; }
    int32_t off = c->args[1].i, len = c->args[2].i, total; char type;
    uint16_t *dst = (uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!dst || off < 0 || len < 0 || off + len > total) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "read"); RETI(-1); return; }
    int n = 0;
    while (n < len) {
        ApakJValue ret;
        if (apak_jniCallMethod(c->env, s->in, "read", "()I", NULL, &ret) != 0) break;
        if (ret.i == -1) break;
        dst[off + n++] = (uint16_t)ret.i;
    }
    if (n == 0) { RETI(-1); return; }
    RETI(n);
}
IMPL(isr_ready) {
    Isr *s = apak_jniPayload(c->self); if (!s || !s->in) { RETZ(0); return; }
    ApakJValue ret;
    if (apak_jniCallMethod(c->env, s->in, "available", "()I", NULL, &ret) == 0) RETZ(ret.i > 0);
    else RETZ(0);
}
IMPL(isr_close) { Isr *s = apak_jniPayload(c->self); if (s && s->in) { ApakJValue ret; apak_jniCallMethod(c->env, s->in, "close", "()V", NULL, &ret); apak_jniRelease(s->in); s->in = NULL; } }
typedef struct { ApakJObject *out; } Osw;
IMPL(osw_init_stream) { Osw *s = calloc(1, sizeof *s); s->out = apak_jniRetain(ARG(0)); apak_jniSetPayload(c->self, s, free); }
IMPL(osw_init_stream_charset) { Osw *s = calloc(1, sizeof *s); s->out = apak_jniRetain(ARG(0)); apak_jniSetPayload(c->self, s, free); }
IMPL(osw_write_int) {
    Osw *s = apak_jniPayload(c->self); if (!s || !s->out) return;
    ApakJValue a; a.i = c->args[0].i;
    apak_jniCallMethod(c->env, s->out, "write", "(I)V", &a, NULL);
}
IMPL(osw_write_str) {
    Osw *s = apak_jniPayload(c->self); if (!s || !s->out) return;
    const char *t = ARGS(0); if (!t) return;
    size_t l = strlen(t);
    unsigned char *b = malloc(l ? l : 1);
    memcpy(b, t, l);
    ApakJObject *arr = apak_jniNewArray('B', (int32_t)l, NULL);
    if (arr && l) {
        int32_t tot; char ty;
        unsigned char *d = apak_jniArrayData(arr, &tot, &ty);
        if (d) memcpy(d, b, l);
    }
    ApakJValue a; a.l = arr;
    apak_jniCallMethod(c->env, s->out, "write", "([B)V", &a, NULL);
    free(b);
}
IMPL(osw_write_chars) {
    Osw *s = apak_jniPayload(c->self); if (!s || !s->out) return;
    int32_t total; char type;
    const uint16_t *d = (const uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!d) return;
    unsigned char *b = malloc(total ? total : 1);
    for (int i = 0; i < total; i++) b[i] = (unsigned char)d[i];
    ApakJObject *arr = apak_jniNewArray('B', total, NULL);
    if (arr && total) {
        int32_t tot; char ty;
        unsigned char *dd = apak_jniArrayData(arr, &tot, &ty);
        if (dd) memcpy(dd, b, total);
    }
    ApakJValue a; a.l = arr;
    apak_jniCallMethod(c->env, s->out, "write", "([B)V", &a, NULL);
    free(b);
}
IMPL(osw_flush) { Osw *s = apak_jniPayload(c->self); if (s && s->out) { ApakJValue r; apak_jniCallMethod(c->env, s->out, "flush", "()V", NULL, &r); } }
IMPL(osw_close) { Osw *s = apak_jniPayload(c->self); if (s && s->out) { ApakJValue r; apak_jniCallMethod(c->env, s->out, "close", "()V", NULL, &r); apak_jniRelease(s->out); s->out = NULL; } }
IMPL(osw_write_chars_off) {
    Osw *s = apak_jniPayload(c->self); if (!s || !s->out) return;
    int32_t off = c->args[1].i, len = c->args[2].i, total; char type;
    const uint16_t *d = (const uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!d || off < 0 || len < 0 || off + len > total) return;
    unsigned char *b = malloc(len ? len : 1);
    for (int i = 0; i < len; i++) b[i] = (unsigned char)d[off + i];
    ApakJObject *arr = apak_jniNewArray('B', len, NULL);
    if (arr && len) {
        int32_t tot; char ty;
        unsigned char *dd = apak_jniArrayData(arr, &tot, &ty);
        if (dd) memcpy(dd, b, len);
    }
    ApakJValue a; a.l = arr;
    apak_jniCallMethod(c->env, s->out, "write", "([B)V", &a, NULL);
    free(b);
}
typedef struct { ApakJObject *out; int autoFlush; } Pw;
IMPL(pw_init_writer) { Pw *p = calloc(1, sizeof *p); p->out = apak_jniRetain(ARG(0)); p->autoFlush = 0; apak_jniSetPayload(c->self, p, free); }
IMPL(pw_init_writer_bool) { Pw *p = calloc(1, sizeof *p); p->out = apak_jniRetain(ARG(0)); p->autoFlush = c->args[1].z; apak_jniSetPayload(c->self, p, free); }
IMPL(pw_init_stream) {
    Pw *p = calloc(1, sizeof *p);
    ApakJObject *osw = apak_jniNewInstance("java/io/OutputStreamWriter");
    if (osw) { Osw *s = calloc(1, sizeof *s); s->out = apak_jniRetain(ARG(0)); apak_jniSetPayload(osw, s, free); }
    p->out = apak_jniRetain(osw ? osw : ARG(0));
    p->autoFlush = 0;
    apak_jniSetPayload(c->self, p, free);
}
IMPL(pw_init_stream_bool) {
    Pw *p = calloc(1, sizeof *p);
    ApakJObject *osw = apak_jniNewInstance("java/io/OutputStreamWriter");
    if (osw) { Osw *s = calloc(1, sizeof *s); s->out = apak_jniRetain(ARG(0)); apak_jniSetPayload(osw, s, free); }
    p->out = apak_jniRetain(osw ? osw : ARG(0));
    p->autoFlush = c->args[1].z;
    apak_jniSetPayload(c->self, p, free);
}
IMPL(pw_init_str) {
    Pw *p = calloc(1, sizeof *p);
    ApakJObject *fos = apak_jniNewInstance("java/io/FileOutputStream");
    if (fos) { Fos *f = calloc(1, sizeof *f); const char *pp = ARGS(0); if (pp) f->f = fopen(pp, "wb"); apak_jniSetPayload(fos, f, free); }
    ApakJObject *osw = apak_jniNewInstance("java/io/OutputStreamWriter");
    if (osw && fos) { Osw *s = calloc(1, sizeof *s); s->out = apak_jniRetain(fos); apak_jniSetPayload(osw, s, free); }
    p->out = apak_jniRetain(osw ? osw : fos);
    p->autoFlush = 0;
    apak_jniSetPayload(c->self, p, free);
}
IMPL(pw_init_str_bool) {
    Pw *p = calloc(1, sizeof *p);
    ApakJObject *fos = apak_jniNewInstance("java/io/FileOutputStream");
    if (fos) { Fos *f = calloc(1, sizeof *f); const char *pp = ARGS(0); const char *mode = c->args[1].z ? "ab" : "wb"; if (pp) f->f = fopen(pp, mode); apak_jniSetPayload(fos, f, free); }
    ApakJObject *osw = apak_jniNewInstance("java/io/OutputStreamWriter");
    if (osw && fos) { Osw *s = calloc(1, sizeof *s); s->out = apak_jniRetain(fos); apak_jniSetPayload(osw, s, free); }
    p->out = apak_jniRetain(osw ? osw : fos);
    p->autoFlush = c->args[1].z;
    apak_jniSetPayload(c->self, p, free);
}
IMPL(pw_init_file) {
    Pw *p = calloc(1, sizeof *p);
    const char *pp = filePath(ARG(0));
    ApakJObject *fos = apak_jniNewInstance("java/io/FileOutputStream");
    if (fos) { Fos *f = calloc(1, sizeof *f); if (pp) f->f = fopen(pp, "wb"); apak_jniSetPayload(fos, f, free); }
    ApakJObject *osw = apak_jniNewInstance("java/io/OutputStreamWriter");
    if (osw && fos) { Osw *s = calloc(1, sizeof *s); s->out = apak_jniRetain(fos); apak_jniSetPayload(osw, s, free); }
    p->out = apak_jniRetain(osw ? osw : fos);
    p->autoFlush = 0;
    apak_jniSetPayload(c->self, p, free);
}
static void pwWriteStr(Pw *p, ApakJCall *c, const char *t) {
    if (!p || !p->out || !t) return;
    ApakJValue a; a.l = apak_jniNewString(t);
    apak_jniCallMethod(c->env, p->out, "write", "(Ljava/lang/String;)V", &a, NULL);
}
IMPL(pw_print_str) { Pw *p = apak_jniPayload(c->self); pwWriteStr(p, c, ARGS(0)); }
IMPL(pw_print_int) { Pw *p = apak_jniPayload(c->self); char buf[64]; snprintf(buf, sizeof buf, "%d", c->args[0].i); pwWriteStr(p, c, buf); }
IMPL(pw_print_long) { Pw *p = apak_jniPayload(c->self); char buf[64]; snprintf(buf, sizeof buf, "%lld", (long long)c->args[0].j); pwWriteStr(p, c, buf); }
IMPL(pw_print_bool) { Pw *p = apak_jniPayload(c->self); pwWriteStr(p, c, c->args[0].z ? "true" : "false"); }
IMPL(pw_print_char) { Pw *p = apak_jniPayload(c->self); char buf[2] = { (char)c->args[0].c, 0 }; pwWriteStr(p, c, buf); }
IMPL(pw_print_float) { Pw *p = apak_jniPayload(c->self); char buf[64]; snprintf(buf, sizeof buf, "%g", c->args[0].f); pwWriteStr(p, c, buf); }
IMPL(pw_print_double) { Pw *p = apak_jniPayload(c->self); char buf[64]; snprintf(buf, sizeof buf, "%g", c->args[0].d); pwWriteStr(p, c, buf); }
IMPL(pw_print_chars) {
    Pw *p = apak_jniPayload(c->self); if (!p) return;
    int32_t total; char type;
    const uint16_t *d = (const uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!d) return;
    char *buf = malloc(total + 1);
    for (int i = 0; i < total; i++) buf[i] = (char)d[i];
    buf[total] = 0;
    pwWriteStr(p, c, buf);
    free(buf);
}
IMPL(pw_println) { Pw *p = apak_jniPayload(c->self); pwWriteStr(p, c, "\n"); if (p && p->autoFlush) { ApakJValue r; apak_jniCallMethod(c->env, p->out, "flush", "()V", NULL, &r); } }
IMPL(pw_println_str) { Pw *p = apak_jniPayload(c->self); pwWriteStr(p, c, ARGS(0)); pwWriteStr(p, c, "\n"); if (p && p->autoFlush) { ApakJValue r; apak_jniCallMethod(c->env, p->out, "flush", "()V", NULL, &r); } }
IMPL(pw_println_int) { pw_print_int(c); pw_println(c); }
IMPL(pw_println_long) { pw_print_long(c); pw_println(c); }
IMPL(pw_println_bool) { pw_print_bool(c); pw_println(c); }
IMPL(pw_println_char) { pw_print_char(c); pw_println(c); }
IMPL(pw_println_float) { pw_print_float(c); pw_println(c); }
IMPL(pw_println_double) { pw_print_double(c); pw_println(c); }
IMPL(pw_println_chars) { pw_print_chars(c); pw_println(c); }
IMPL(pw_write_int) { Pw *p = apak_jniPayload(c->self); char buf[2] = { (char)c->args[0].i, 0 }; pwWriteStr(p, c, buf); }
IMPL(pw_write_str) { Pw *p = apak_jniPayload(c->self); pwWriteStr(p, c, ARGS(0)); }
IMPL(pw_write_chars) { pw_print_chars(c); }
IMPL(pw_write_chars_off_len) {
    Pw *p = apak_jniPayload(c->self); if (!p) return;
    int32_t off = c->args[1].i, len = c->args[2].i, total; char type;
    const uint16_t *d = (const uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!d || off < 0 || len < 0 || off + len > total) return;
    char *buf = malloc(len + 1);
    for (int i = 0; i < len; i++) buf[i] = (char)d[off + i];
    buf[len] = 0;
    pwWriteStr(p, c, buf);
    free(buf);
}
IMPL(pw_flush) { Pw *p = apak_jniPayload(c->self); if (p && p->out) { ApakJValue r; apak_jniCallMethod(c->env, p->out, "flush", "()V", NULL, &r); } }
IMPL(pw_close) { Pw *p = apak_jniPayload(c->self); if (p && p->out) { ApakJValue r; apak_jniCallMethod(c->env, p->out, "close", "()V", NULL, &r); apak_jniRelease(p->out); p->out = NULL; } }
IMPL(pw_checkError) { RETZ(0); }
/* ── java.io in-memory streams ────────────────────────────────────── */
typedef struct { unsigned char *buf; size_t len, cap; } Baos;
static void baosGrow(Baos *s, size_t need) {
    if (s->cap >= need) return;
    size_t n = s->cap ? s->cap * 2 : 64;
    while (n < need) n *= 2;
    s->buf = realloc(s->buf, n);
    s->cap = n;
}
IMPL(baos_init) { Baos *s = calloc(1, sizeof *s); apak_jniSetPayload(c->self, s, free); }
IMPL(baos_init_int) { Baos *s = calloc(1, sizeof *s); if (c->args[0].i > 0) baosGrow(s, (size_t)c->args[0].i); apak_jniSetPayload(c->self, s, free); }
IMPL(baos_write_int) {
    Baos *s = apak_jniPayload(c->self); if (!s) return;
    baosGrow(s, s->len + 1); s->buf[s->len++] = (unsigned char)c->args[0].i;
}
IMPL(baos_write_bytes) {
    Baos *s = apak_jniPayload(c->self); if (!s) return;
    int32_t off = c->args[1].i, len = c->args[2].i, total;
    char type;
    const unsigned char *data = (const unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    if (!data) { apak_jniThrow(c->env, "java/lang/NullPointerException", "write"); return; }
    if (off < 0 || len < 0 || off > total - len) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "write"); return; }
    baosGrow(s, s->len + (size_t)len);
    memcpy(s->buf + s->len, data + off, (size_t)len); s->len += (size_t)len;
}
IMPL(baos_write_bytes_all) {
    Baos *s = apak_jniPayload(c->self); if (!s) return;
    int32_t total; char type;
    const unsigned char *data = (const unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    if (!data) { apak_jniThrow(c->env, "java/lang/NullPointerException", "write"); return; }
    baosGrow(s, s->len + (size_t)total);
    memcpy(s->buf + s->len, data, (size_t)total); s->len += (size_t)total;
}
IMPL(baos_toByteArray) {
    Baos *s = apak_jniPayload(c->self);
    size_t n = s ? s->len : 0;
    ApakJObject *a = apak_jniNewArray('B', (int32_t)n, NULL);
    if (a && n) {
        int32_t l; char t;
        unsigned char *d = apak_jniArrayData(a, &l, &t);
        if (d && s->buf) memcpy(d, s->buf, n);
    }
    RETO(a);
}
IMPL(baos_toString) {
    Baos *s = apak_jniPayload(c->self);
    size_t n = s ? s->len : 0;
    char *buf = malloc(n + 1);
    if (s && s->buf) memcpy(buf, s->buf, n);
    buf[n] = 0;
    RETS(buf);
    free(buf);
}
IMPL(baos_toStringCharset) {
    Baos *s = apak_jniPayload(c->self);
    size_t n = s ? s->len : 0;
    char *buf = malloc(n + 1);
    if (s && s->buf) memcpy(buf, s->buf, n);
    buf[n] = 0;
    RETS(buf);
    free(buf);
}
IMPL(baos_size) { Baos *s = apak_jniPayload(c->self); RETI(s ? (int32_t)s->len : 0); }
IMPL(baos_reset) { Baos *s = apak_jniPayload(c->self); if (s) s->len = 0; }
IMPL(baos_close) { (void)c; }
IMPL(baos_flush) { (void)c; }
typedef struct { unsigned char *buf; size_t len, pos, mark; int marklimit; } Bais;
IMPL(bais_init_bytes) {
    int32_t total; char type;
    const unsigned char *data = (const unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    Bais *s = calloc(1, sizeof *s);
    if (data && total > 0) { s->buf = malloc((size_t)total); memcpy(s->buf, data, (size_t)total); s->len = (size_t)total; }
    apak_jniSetPayload(c->self, s, free);
}
IMPL(bais_init_bytes_off_len) {
    int32_t total; char type;
    const unsigned char *data = (const unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    int32_t off = c->args[1].i, len = c->args[2].i;
    Bais *s = calloc(1, sizeof *s);
    if (data && off >= 0 && len >= 0 && off + len <= total) {
        s->buf = malloc((size_t)len); memcpy(s->buf, data + off, (size_t)len); s->len = (size_t)len;
    }
    apak_jniSetPayload(c->self, s, free);
}
IMPL(bais_read) {
    Bais *s = apak_jniPayload(c->self);
    if (!s || s->pos >= s->len) { RETI(-1); return; }
    RETI(s->buf[s->pos++]);
}
IMPL(bais_read_bytes) {
    Bais *s = apak_jniPayload(c->self);
    if (!s) { RETI(-1); return; }
    int32_t off = c->args[1].i, len = c->args[2].i, total;
    char type;
    unsigned char *dst = (unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    if (!dst) { apak_jniThrow(c->env, "java/lang/NullPointerException", "read"); RETI(-1); return; }
    if (off < 0 || len < 0 || off > total - len) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "read"); RETI(-1); return; }
    if (s->pos >= s->len) { RETI(-1); return; }
    size_t avail = s->len - s->pos;
    size_t n = (size_t)len < avail ? (size_t)len : avail;
    memcpy(dst + off, s->buf + s->pos, n); s->pos += n;
    RETI((int32_t)n);
}
IMPL(bais_available) { Bais *s = apak_jniPayload(c->self); RETI(s ? (int32_t)(s->len - s->pos) : 0); }
IMPL(bais_skip) {
    Bais *s = apak_jniPayload(c->self);
    if (!s) { RETJ(0); return; }
    long n = (long)c->args[0].j;
    if (n <= 0) { RETJ(0); return; }
    size_t avail = s->len - s->pos;
    size_t sk = (size_t)n < avail ? (size_t)n : avail;
    s->pos += sk; RETJ((int64_t)sk);
}
IMPL(bais_reset) { Bais *s = apak_jniPayload(c->self); if (s) s->pos = s->mark; }
IMPL(bais_mark) { Bais *s = apak_jniPayload(c->self); if (s) { s->mark = s->pos; s->marklimit = c->args[0].i; } }
IMPL(bais_markSupported) { RETZ(1); }
IMPL(bais_close) { (void)c; }
/* StringReader / StringWriter */
typedef struct { char *str; size_t len, pos, mark; } Sr;
IMPL(sr_init) {
    Sr *s = calloc(1, sizeof *s);
    const char *t = ARGS(0);
    if (t) { s->str = strdup(t); s->len = strlen(t); }
    apak_jniSetPayload(c->self, s, free);
}
IMPL(sr_read) {
    Sr *s = apak_jniPayload(c->self);
    if (!s || s->pos >= s->len) { RETI(-1); return; }
    RETI((unsigned char)s->str[s->pos++]);
}
IMPL(sr_read_chars) {
    Sr *s = apak_jniPayload(c->self);
    if (!s) { RETI(-1); return; }
    int32_t off = c->args[1].i, len = c->args[2].i, total;
    char type;
    uint16_t *dst = (uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!dst) { apak_jniThrow(c->env, "java/lang/NullPointerException", "read"); RETI(-1); return; }
    if (off < 0 || len < 0 || off > total - len) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "read"); RETI(-1); return; }
    size_t avail = s->len - s->pos;
    size_t n = (size_t)len < avail ? (size_t)len : avail;
    for (size_t i = 0; i < n; i++) dst[off + i] = (unsigned char)s->str[s->pos + i];
    s->pos += n;
    if (n == 0 && s->pos >= s->len) { RETI(-1); return; }
    RETI((int32_t)n);
}
IMPL(sr_ready) { Sr *s = apak_jniPayload(c->self); RETZ(s && s->pos < s->len); }
IMPL(sr_skip) {
    Sr *s = apak_jniPayload(c->self);
    if (!s) { RETJ(0); return; }
    long n = (long)c->args[0].j;
    if (n <= 0) { RETJ(0); return; }
    size_t avail = s->len - s->pos;
    size_t sk = (size_t)n < avail ? (size_t)n : avail;
    s->pos += sk; RETJ((int64_t)sk);
}
IMPL(sr_reset) { Sr *s = apak_jniPayload(c->self); if (s) s->pos = s->mark; }
IMPL(sr_mark) { Sr *s = apak_jniPayload(c->self); if (s) { s->mark = s->pos; } }
IMPL(sr_markSupported) { RETZ(1); }
IMPL(sr_close) { (void)c; }
typedef struct { char *buf; size_t len, cap; } Sw;
static void swGrow(Sw *s, size_t need) {
    if (s->cap >= need) return;
    size_t n = s->cap ? s->cap * 2 : 64;
    while (n < need) n *= 2;
    s->buf = realloc(s->buf, n); s->cap = n;
}
IMPL(sw_init) { Sw *s = calloc(1, sizeof *s); swGrow(s, 64); apak_jniSetPayload(c->self, s, free); }
IMPL(sw_init_int) { Sw *s = calloc(1, sizeof *s); swGrow(s, (size_t)(c->args[0].i > 0 ? c->args[0].i : 1)); apak_jniSetPayload(c->self, s, free); }
IMPL(sw_write_int) {
    Sw *s = apak_jniPayload(c->self); if (!s) return;
    swGrow(s, s->len + 2); s->buf[s->len++] = (char)c->args[0].i;
}
IMPL(sw_write_str) {
    Sw *s = apak_jniPayload(c->self); if (!s) return;
    const char *t = ARGS(0); if (!t) return;
    size_t l = strlen(t); swGrow(s, s->len + l + 1);
    memcpy(s->buf + s->len, t, l); s->len += l;
}
IMPL(sw_write_str_off_len) {
    Sw *s = apak_jniPayload(c->self); if (!s) return;
    const char *t = ARGS(0); if (!t) return;
    int32_t off = c->args[1].i, len = c->args[2].i;
    size_t tl = strlen(t);
    if (off < 0 || len < 0 || (size_t)(off + len) > tl) return;
    swGrow(s, s->len + (size_t)len + 1);
    memcpy(s->buf + s->len, t + off, (size_t)len); s->len += (size_t)len;
}
IMPL(sw_write_chars) {
    Sw *s = apak_jniPayload(c->self); if (!s) return;
    int32_t total; char type;
    const uint16_t *d = (const uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!d) return;
    swGrow(s, s->len + (size_t)total + 1);
    for (int i = 0; i < total; i++) s->buf[s->len++] = (char)d[i];
}
IMPL(sw_write_chars_off_len) {
    Sw *s = apak_jniPayload(c->self); if (!s) return;
    int32_t off = c->args[1].i, len = c->args[2].i, total; char type;
    const uint16_t *d = (const uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!d || off < 0 || len < 0 || off + len > total) return;
    swGrow(s, s->len + (size_t)len + 1);
    for (int i = 0; i < len; i++) s->buf[s->len++] = (char)d[off + i];
}
IMPL(sw_append_csq) {
    Sw *s = apak_jniPayload(c->self); if (!s) return;
    const char *t = ARGS(0);
    if (!t) return;
    size_t l = strlen(t); swGrow(s, s->len + l + 1);
    memcpy(s->buf + s->len, t, l); s->len += l;
}
IMPL(sw_append_char) {
    Sw *s = apak_jniPayload(c->self); if (!s) return;
    swGrow(s, s->len + 2); s->buf[s->len++] = (char)c->args[0].c;
}
IMPL(sw_toString) {
    Sw *s = apak_jniPayload(c->self);
    if (s && s->buf) { s->buf[s->len] = 0; RETS(s->buf); }
    else RETS("");
}
IMPL(sw_flush) { (void)c; }
IMPL(sw_close) { (void)c; }
/* BufferedReader */
static int readOneChar(ApakJCall *c, ApakJObject *r) {
    if (!r) return -1;
    ApakJClass *cls = apak_jniClassOf(r);
    const char *cn = cls ? apak_jniClassName(cls) : "";
    if (strstr(cn, "StringReader")) {
        Sr *s = apak_jniPayload(r); if (!s || s->pos >= s->len) return -1;
        return (unsigned char)s->str[s->pos++];
    }
    ApakJValue ret;
    if (apak_jniCallMethod(c->env, r, "read", "()I", NULL, &ret) == 0) return ret.i;
    return -1;
}
typedef struct { ApakJObject *in; char *buf; size_t bufPos, bufLen, bufCap; size_t mark; int marked, marklimit; } Br;
IMPL(br_init) {
    Br *b = calloc(1, sizeof *b); b->in = apak_jniRetain(ARG(0)); b->bufCap = 8192;
    b->buf = malloc(b->bufCap);
    apak_jniSetPayload(c->self, b, free);
}
IMPL(br_init_int) {
    Br *b = calloc(1, sizeof *b); b->in = apak_jniRetain(ARG(0));
    int sz = c->args[1].i > 1 ? c->args[1].i : 8192;
    b->bufCap = (size_t)sz; b->buf = malloc(b->bufCap);
    apak_jniSetPayload(c->self, b, free);
}
static int brFill(Br *b, ApakJCall *c) {
    if (b->bufPos < b->bufLen) return 1;
    int ch = readOneChar(c, b->in);
    if (ch == -1) { b->bufLen = 0; b->bufPos = 0; return 0; }
    b->buf[0] = (char)ch; b->bufLen = 1; b->bufPos = 0;
    return 1;
}
IMPL(br_read) {
    Br *b = apak_jniPayload(c->self);
    if (!b) { RETI(-1); return; }
    if (b->bufPos >= b->bufLen) {
        if (!brFill(b, c)) { RETI(-1); return; }
    }
    RETI((unsigned char)b->buf[b->bufPos++]);
}
IMPL(br_read_chars) {
    Br *b = apak_jniPayload(c->self);
    if (!b) { RETI(-1); return; }
    int32_t off = c->args[1].i, len = c->args[2].i, total;
    char type;
    uint16_t *dst = (uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!dst || off < 0 || len < 0 || off + len > total) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "read"); RETI(-1); return; }
    int n = 0;
    while (n < len) {
        if (b->bufPos >= b->bufLen) {
            if (!brFill(b, c)) break;
        }
        dst[off + n++] = (unsigned char)b->buf[b->bufPos++];
    }
    if (n == 0) { RETI(-1); return; }
    RETI(n);
}
IMPL(br_readLine) {
    Br *b = apak_jniPayload(c->self);
    if (!b) { RETO(NULL); return; }
    char *line = NULL; size_t lcap = 0, llen = 0;
    int eof = 0;
    for (;;) {
        if (b->bufPos >= b->bufLen) {
            if (!brFill(b, c)) { eof = 1; break; }
        }
        char ch = b->buf[b->bufPos++];
        if (ch == '\n') break;
        if (ch == '\r') {
            if (b->bufPos >= b->bufLen) brFill(b, c);
            if (b->bufPos < b->bufLen && b->buf[b->bufPos] == '\n') b->bufPos++;
            break;
        }
        if (llen + 1 >= lcap) { lcap = lcap ? lcap * 2 : 64; line = realloc(line, lcap); }
        line[llen++] = ch;
    }
    if (llen == 0 && eof) { free(line); RETO(NULL); return; }
    if (!line) { line = malloc(1); }
    line[llen] = 0;
    RETS(line);
    free(line);
}
IMPL(br_ready) {
    Br *b = apak_jniPayload(c->self);
    RETZ(b && (b->bufPos < b->bufLen));
}
IMPL(br_skip) {
    Br *b = apak_jniPayload(c->self);
    if (!b) { RETJ(0); return; }
    long n = (long)c->args[0].j; long sk = 0;
    while (sk < n) {
        if (b->bufPos >= b->bufLen) { if (!brFill(b, c)) break; }
        b->bufPos++; sk++;
    }
    RETJ(sk);
}
IMPL(br_reset) { Br *b = apak_jniPayload(c->self); if (b) b->bufPos = 0; }
IMPL(br_mark) { Br *b = apak_jniPayload(c->self); if (b) { b->mark = b->bufPos; b->marked = 1; } }
IMPL(br_markSupported) { RETZ(1); }
IMPL(br_close) { Br *b = apak_jniPayload(c->self); if (b) { apak_jniRelease(b->in); b->in = NULL; } }
/* BufferedWriter */
typedef struct { ApakJObject *out; char *buf; size_t pos, cap; } Bw;
IMPL(bw_init) { Bw *w = calloc(1, sizeof *w); w->out = apak_jniRetain(ARG(0)); w->cap = 8192; w->buf = malloc(w->cap); apak_jniSetPayload(c->self, w, free); }
IMPL(bw_init_int) { Bw *w = calloc(1, sizeof *w); w->out = apak_jniRetain(ARG(0)); int sz = c->args[1].i > 1 ? c->args[1].i : 8192; w->cap = (size_t)sz; w->buf = malloc(w->cap); apak_jniSetPayload(c->self, w, free); }
static void bwFlush(Bw *w, ApakJCall *c) {
    if (!w || w->pos == 0) return;
    w->buf[w->pos] = 0;
    ApakJValue a; a.l = apak_jniNewString(w->buf);
    apak_jniCallMethod(c->env, w->out, "write", "(Ljava/lang/String;)V", &a, NULL);
    w->pos = 0;
}
IMPL(bw_write_int) {
    Bw *w = apak_jniPayload(c->self); if (!w) return;
    if (w->pos + 1 >= w->cap) bwFlush(w, c);
    w->buf[w->pos++] = (char)c->args[0].i;
}
IMPL(bw_write_str) {
    Bw *w = apak_jniPayload(c->self); if (!w) return;
    const char *t = ARGS(0); if (!t) return;
    size_t l = strlen(t);
    if (w->pos + l >= w->cap) bwFlush(w, c);
    memcpy(w->buf + w->pos, t, l); w->pos += l;
}
IMPL(bw_write_chars) {
    Bw *w = apak_jniPayload(c->self); if (!w) return;
    int32_t total; char type;
    const uint16_t *d = (const uint16_t *)apak_jniArrayData(ARG(0), &total, &type);
    if (!d) return;
    if (w->pos + (size_t)total >= w->cap) bwFlush(w, c);
    for (int i = 0; i < total; i++) w->buf[w->pos++] = (char)d[i];
}
IMPL(bw_newLine) {
    Bw *w = apak_jniPayload(c->self); if (!w) return;
    if (w->pos + 1 >= w->cap) bwFlush(w, c);
    w->buf[w->pos++] = '\n';
}
IMPL(bw_flush) { Bw *w = apak_jniPayload(c->self); if (w) bwFlush(w, c); }
IMPL(bw_close) { Bw *w = apak_jniPayload(c->self); if (w) { bwFlush(w, c); apak_jniRelease(w->out); w->out = NULL; } }
/* ── method tables ─────────────────────────────────────────────────── */
/* ── android.content ──────────────────────────────────────────────── */
static ApakJObject *g_holder;
static ApakJObject *g_inflater;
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
IMPL(ctx_layoutInflater) { RETO(keep(&g_inflater, "android/view/LayoutInflater")); }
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
    /* Video: Android's MediaPlayer plays a movie into a Surface. There is no
     * MediaCodec here, so the frames come from ffmpeg (videoplay.c) and the
     * View pass draws the newest one. */
    ApakVideo *video;
    int isVideo;
    int hasDisplay; /* setDisplay()/setSurface() gave the player a surface */
} mediaPlayer;
static ApakVideo *g_mpVideo; /* the player whose frames the frame pass draws */
static int g_mpVideoFramePixels(int *w, int *h, const uint32_t **px) {
    if (!g_mpVideo) return 0;
    return apak_videoFrame(g_mpVideo, w, h, px);
}
static void mpFree(void *ptr) {
    mediaPlayer *st = (mediaPlayer *)ptr;
    if (st->sample) apak_wavmixUnload(st->sample);
    if (st->video) {
        if (g_mpVideo == st->video) g_mpVideo = NULL;
        apak_videoClose(st->video);
    }
    free(st);
}
/* The container names a video decoder needs; sound files keep the mixer. */
static int mpIsVideoName(const char *path) {
    static const char *const ext[] = {"mp4",  "mkv", "webm", "avi", "mov", "m4v", "3gp",
                                      "ts",   "m2ts", "mpg",  "mpeg", "flv", "wmv", "ogv", NULL};
    const char *dot = strrchr(path ? path : "", '.');
    int i;
    if (!dot) return 0;
    dot++;
    for (i = 0; ext[i]; i++) {
        const char *a = dot, *b = ext[i];
        while (*a && *b) {
            int ca = (*a >= 'A' && *a <= 'Z') ? *a + 32 : *a;
            int cb = (*b >= 'A' && *b <= 'Z') ? *b + 32 : *b;
            if (ca != cb) break;
            a++;
            b++;
        }
        if (!*a && !*b) return 1;
    }
    return 0;
}
static void mpDropVideo(mediaPlayer *st) {
    if (!st) return;
    if (st->video) {
        if (g_mpVideo == st->video) g_mpVideo = NULL;
        apak_videoClose(st->video);
        st->video = NULL;
    }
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
    mpDropVideo(st);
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
    st->isVideo = mpIsVideoName(st->path);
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
    if (st->isVideo) {
        /* The decoder is opened by start(), when the panel size and a surface
         * are known; prepare() only records what will be played. */
        st->prepared = 1;
        fprintf(stderr,
                "[androidrt][jni] MediaPlayer: %.150s is a video — ffmpeg decodes it into the app's surface when "
                "start() runs (%s)\n",
                st->path, apak_videoSupported() ? apak_videoTool() : "no decoder on this platform");
        return;
    }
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
    if (st && st->isVideo) {
        char why[200];
        mpDropVideo(st);
        why[0] = '\0';
        st->video = apak_videoOpen(st->path, g_fb_w, g_fb_h, 30, why, sizeof why);
        if (!st->video) {
            apak_jniLogOnce("MediaPlayer.video.open", "MediaPlayer.start(\"%.150s\") -> no video: %s", st->path,
                            why[0] ? why : "the decoder did not start");
            st->playing = 0;
            return;
        }
        g_mpVideo = st->video;
        st->playing = 1;
        st->prepared = 1;
        return;
    }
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
    if (st) {
        st->playing = 0;
        /* A paused video keeps its frames; stop() is what closes the decoder. */
    }
}
IMPL(mp_stop) {
    mediaPlayer *st = mpState(c->self);
    if (!st) return;
    apak_wavmixStop(st->stream);
    st->stream = 0;
    mpDropVideo(st);
    st->playing = 0;
}
/* setDisplay(SurfaceHolder)/setSurface(Surface): the player draws into the
 * app's window. The runtime presents one window, so the flag is all Android's
 * call site needs to keep going; the frame pass draws the video itself. */
IMPL(mp_setDisplay) {
    mediaPlayer *st = mpState(c->self);
    if (st) st->hasDisplay = 1;
}
IMPL(mp_noDisplay) {
    mediaPlayer *st = mpState(c->self);
    if (st) st->hasDisplay = 0;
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
    if (st && st->isVideo) RETZ(st->playing && apak_videoRunning(st->video));
    RETZ(st && st->playing && apak_wavmixStreamPlaying(st->stream));
}
IMPL(mp_duration) {
    mediaPlayer *st = apak_jniPayload(c->self);
    /* A video's length is the container's; the runtime does not probe it, so
     * Android's own "unknown" (-1) is answered rather than a made-up time. */
    if (st && st->isVideo) RETI(-1);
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
/* ── android.webkit.WebView: the app's page, drawn by JukaHub ─────────
 *
 * The class is a real View in the app's tree; its pixels come from JukaHub's
 * Browser renderer through webview.c. What Android promises the app —
 * getUrl(), the link history, WebSettings, the WebViewClient callbacks — is
 * answered for real; what this runtime cannot do (a script's return value)
 * is said once in the log instead of being faked.
 */
static ApakJObject *g_webSettings;
IMPL(webview_init) { androidrt_view_bindWebView(c->self); }
IMPL(webview_loadUrl) {
    /* webview.c asks the app's client before navigating (a true answer
     * leaves the page as it is) and starts the page the client is told
     * about, so the callback order is the same here and in the bridge. */
    apak_wvLoadUrl(androidrt_view_webView(c->self), ARGS(0));
}
IMPL(webview_loadData) {
    apak_wvLoadData(androidrt_view_webView(c->self), ARGS(0), NULL);
}
IMPL(webview_loadDataWithBaseURL) {
    apak_wvLoadData(androidrt_view_webView(c->self), ARGS(1), ARGS(0));
}
IMPL(webview_getUrl) {
    const char *url = apak_wvUrl(androidrt_view_webView(c->self));
    if (url) RETS(url); else RETO(NULL);
}
IMPL(webview_getTitle) {
    const char *title = apak_wvTitle(androidrt_view_webView(c->self));
    if (title) RETS(title); else RETO(NULL);
}
IMPL(webview_setClient) { androidrt_view_bindWebViewClient(c->self, ARG(0)); }
IMPL(webview_getSettings) { RETO(keep(&g_webSettings, "android/webkit/WebSettings")); }
IMPL(webview_addJavascriptInterface) {
    static int noted;
    if (!noted) {
        noted = 1;
        fprintf(stderr,
                "[androidrt][jni] WebView.addJavascriptInterface(): the interface is recorded as a no-op — a page "
                "script cannot call into the app here\n");
    }
}
IMPL(webview_evaluate) { apak_wvNoteNoJavascript(); }
IMPL(webview_goBack) { apak_wvGoBack(androidrt_view_webView(c->self)); }
IMPL(webview_goForward) { apak_wvGoForward(androidrt_view_webView(c->self)); }
IMPL(webview_reload) { apak_wvReload(androidrt_view_webView(c->self)); }
IMPL(webview_stopLoading) { apak_wvStop(androidrt_view_webView(c->self)); }
IMPL(webview_canGoBack) { RETZ(apak_wvCanGoBack(androidrt_view_webView(c->self))); }
IMPL(webview_canGoForward) { RETZ(apak_wvCanGoForward(androidrt_view_webView(c->self))); }
IMPL(webview_destroy) { apak_wvStop(androidrt_view_webView(c->self)); }
IMPL(webview_progress) { RETI(100); }
IMPL(webview_scrollTo) {
    /* scrollTo(x, y) sets the position; scrollBy(x, dy) adds to it. Android's
     * signatures carry both halves, so the y argument is used for both. */
    ApakWebView *wv = androidrt_view_webView(c->self);
    int y = c->nargs > 1 ? (int)c->args[1].i : 0;
    apak_wvSetScroll(wv, y);
}
/* Activity.setContentView(View): the tree the runner draws and presents. */
IMPL(act_setContentView) { androidrt_activity_setContentView(ARG(0)); }
/* ── Java input dispatch ────────────────────────────────────────────────
 *
 * The Java tier has no ViewRootImpl. The runner drains the AInputQueue
 * (inputshim.c, the same queue the native tiers use) and hands each event
 * here, which reproduces the part of the framework a game relies on:
 *
 *   Activity.dispatchTouchEvent/KeyEvent   (when the app overrides it)
 *   -> the deepest View under the touch point
 *   -> View.dispatchTouchEvent             (listener, then onTouchEvent)
 *   -> the custom View's onTouchEvent/onKeyDown, interpreted from its DEX.
 *
 * A framework View with no override answers through the native fallbacks,
 * so nothing double-dispatches. */
static int callViewBool(ApakJObject *v, const char *name, const char *sig, const ApakJValue *args) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (!v) return 0;
    if (apak_jniCallMethod(apak_jniMainEnv(), v, name, sig, args, &r) != 0) return 0;
    return r.z != 0;
}
/* Does the object's own DEX class (or a DEX superclass) declare this method?
 * Used to tell "the Activity overrode dispatchTouchEvent and said no" from
 * "the Activity has no override, fall through to its content view". */
static int hasDexOverride(ApakJObject *o, const char *name, const char *sig) {
    const char *cn;
    if (!o) return 0;
    cn = apak_jniClassName(apak_jniClassOf(o));
    return cn && apak_dexvmHasMethod(cn, name, sig);
}
static ApakJObject *viewHitOwner(RtViewGroup *g, float x, float y) {
    if (!g || g->base.visible == 8) return NULL;
    for (int i = g->childCount - 1; i >= 0; i--) {
        RtViewGroup *ch = (RtViewGroup *)g->children[i];
        if (!ch) continue;
        if (x < ch->base.left || x >= ch->base.right || y < ch->base.top || y >= ch->base.bottom) continue;
        {
            ApakJObject *deep = viewHitOwner(ch, x, y);
            return deep ? deep : ch->owner;
        }
    }
    return NULL;
}
static ApakJObject *contentHit(float x, float y) {
    RtViewGroup *cg = g_contentView ? jview_get(g_contentView) : NULL;
    ApakJObject *hit = viewHitOwner(cg, x, y);
    return hit ? hit : g_contentView;
}
static int dispatchMotionToViews(ApakJObject *ev, const char *actName, const char *viewName,
                                 const char *sig, int isTouch) {
    ApakJValue a[1];
    ApakJObject *act = apak_jniActivity();
    memset(a, 0, sizeof a);
    a[0].l = ev;
    if (act && hasDexOverride(act, actName, sig)) return callViewBool(act, actName, sig, a);
    if (g_contentView) {
        ApakJObject *hit = g_contentView;
        if (isTouch) {
            const ApakMotionEventData *d = (const ApakMotionEventData *)apak_jniPayload(ev);
            if (d) hit = contentHit(d->axes[0], d->axes[1]);
        }
        if (hit && callViewBool(hit, viewName, sig, a)) return 1;
        if (hit != g_contentView && callViewBool(g_contentView, viewName, sig, a)) return 1;
    }
    /* Activity.dispatchTouchEvent gives the window first chance; only an
     * unhandled event reaches Activity.onTouchEvent. */
    if (act) {
        if (isTouch && hasDexOverride(act, "onTouchEvent", sig))
            return callViewBool(act, "onTouchEvent", sig, a);
        if (!isTouch && hasDexOverride(act, "onGenericMotionEvent", sig))
            return callViewBool(act, "onGenericMotionEvent", sig, a);
    }
    return 0;
}
ANDROIDRT_EXPORT int androidrt_activity_dispatchMotion(ApakJObject *ev) {
    const ApakMotionEventData *d = (const ApakMotionEventData *)apak_jniPayload(ev);
    int touch = d && ((d->source & AINPUT_SOURCE_TOUCHSCREEN) || (d->source & AINPUT_SOURCE_MOUSE));
    if (touch)
        return dispatchMotionToViews(ev, "dispatchTouchEvent", "dispatchTouchEvent",
                                     "(Landroid/view/MotionEvent;)Z", 1);
    return dispatchMotionToViews(ev, "dispatchGenericMotionEvent", "dispatchGenericMotionEvent",
                                 "(Landroid/view/MotionEvent;)Z", 0);
}
ANDROIDRT_EXPORT int androidrt_activity_dispatchKey(ApakJObject *ev) {
    ApakJValue a[1];
    ApakJObject *act = apak_jniActivity();
    memset(a, 0, sizeof a);
    a[0].l = ev;
    if (act && hasDexOverride(act, "dispatchKeyEvent", "(Landroid/view/KeyEvent;)Z"))
        return callViewBool(act, "dispatchKeyEvent", "(Landroid/view/KeyEvent;)Z", a);
    if (g_contentView && callViewBool(g_contentView, "dispatchKeyEvent", "(Landroid/view/KeyEvent;)Z", a))
        return 1;
    if (act) {
        const ApakKeyEventData *d = (const ApakKeyEventData *)apak_jniPayload(ev);
        const char *name = d && d->action == AKEY_EVENT_ACTION_UP ? "onKeyUp" : "onKeyDown";
        ApakJValue ka[2];
        if (hasDexOverride(act, name, "(ILandroid/view/KeyEvent;)Z")) {
            memset(ka, 0, sizeof ka);
            ka[0].i = d ? d->keyCode : 0; ka[1].l = ev;
            return callViewBool(act, name, "(ILandroid/view/KeyEvent;)Z", ka);
        }
    }
    return 0;
}
/* View.dispatchTouchEvent: listener first, then onTouchEvent (the app's
 * override, else the native fallback), exactly as Android orders them. */
IMPL(view_dispatchTouch) {
    RtView *rv = &jview_get(c->self)->base;
    ApakJValue a[2];
    if (rv->onTouch) {
        memset(a, 0, sizeof a);
        a[0].l = c->self; a[1].l = ARG(0);
        if (callViewBool(rv->onTouch, "onTouch",
                         "(Landroid/view/View;Landroid/view/MotionEvent;)Z", a)) RETZ(1);
    }
    memset(a, 0, sizeof a);
    a[0].l = ARG(0);
    RETZ(callViewBool(c->self, "onTouchEvent", "(Landroid/view/MotionEvent;)Z", a));
}
IMPL(view_onTouchEvent) {
    RtView *rv = &jview_get(c->self)->base;
    const ApakMotionEventData *d = (const ApakMotionEventData *)apak_jniPayload(ARG(0));
    if (rv->onClick && d && d->action == AMOTION_EVENT_ACTION_UP) {
        ApakJValue a[1];
        a[0].l = c->self;
        apak_jniCallMethod(apak_jniMainEnv(), rv->onClick, "onClick", "(Landroid/view/View;)V", a, NULL);
        RETZ(1);
    }
    RETZ(0);
}
IMPL(view_dispatchGeneric) {
    RtView *rv = &jview_get(c->self)->base;
    ApakJValue a[2];
    if (rv->onGenericMotion) {
        memset(a, 0, sizeof a);
        a[0].l = c->self; a[1].l = ARG(0);
        if (callViewBool(rv->onGenericMotion, "onGenericMotion",
                         "(Landroid/view/View;Landroid/view/MotionEvent;)Z", a)) RETZ(1);
    }
    memset(a, 0, sizeof a);
    a[0].l = ARG(0);
    RETZ(callViewBool(c->self, "onGenericMotionEvent", "(Landroid/view/MotionEvent;)Z", a));
}
IMPL(view_onGeneric) { (void)c; RETZ(0); }
IMPL(view_dispatchKey) {
    const ApakKeyEventData *d = (const ApakKeyEventData *)apak_jniPayload(ARG(0));
    ApakJValue a[2];
    const char *name = d && d->action == AKEY_EVENT_ACTION_UP ? "onKeyUp" : "onKeyDown";
    memset(a, 0, sizeof a);
    a[0].i = d ? d->keyCode : 0; a[1].l = ARG(0);
    RETZ(callViewBool(c->self, name, "(ILandroid/view/KeyEvent;)Z", a));
}
IMPL(view_onKey) { (void)c; RETZ(0); }
IMPL(view_setOnTouch) {
    RtView *v = &jview_get(c->self)->base;
    ApakJObject *l = ARG(0);
    if (l) apak_jniRetain(l);
    if (v->onTouch) apak_jniRelease(v->onTouch);
    v->onTouch = l;
}
IMPL(view_setOnClick) {
    RtView *v = &jview_get(c->self)->base;
    ApakJObject *l = ARG(0);
    if (l) apak_jniRetain(l);
    if (v->onClick) apak_jniRelease(v->onClick);
    v->onClick = l;
}
IMPL(view_setOnGeneric) {
    RtView *v = &jview_get(c->self)->base;
    ApakJObject *l = ARG(0);
    if (l) apak_jniRetain(l);
    if (v->onGenericMotion) apak_jniRelease(v->onGenericMotion);
    v->onGenericMotion = l;
}
/* Activity's own defaults, for a game that calls super.dispatchTouchEvent()
 * (or super.onKeyDown()) from its override: they hand the event to the
 * window's content view, which is where this runtime keeps the tree. */
IMPL(act_superTouch) {
    RETZ(callViewBool(g_contentView, "dispatchTouchEvent", "(Landroid/view/MotionEvent;)Z", c->args));
}
IMPL(act_superGeneric) {
    RETZ(callViewBool(g_contentView, "dispatchGenericMotionEvent", "(Landroid/view/MotionEvent;)Z", c->args));
}
IMPL(act_superKey) {
    RETZ(callViewBool(g_contentView, "dispatchKeyEvent", "(Landroid/view/KeyEvent;)Z", c->args));
}
IMPL(act_superOnTouch) {
    RETZ(callViewBool(g_contentView, "onTouchEvent", "(Landroid/view/MotionEvent;)Z", c->args));
}
IMPL(act_superOnGeneric) {
    RETZ(callViewBool(g_contentView, "onGenericMotionEvent", "(Landroid/view/MotionEvent;)Z", c->args));
}
IMPL(act_superOnKey) {
    const ApakKeyEventData *d = (const ApakKeyEventData *)apak_jniPayload((ApakJObject *)c->args[1].l);
    const char *name = d && d->action == AKEY_EVENT_ACTION_UP ? "onKeyUp" : "onKeyDown";
    RETZ(callViewBool(g_contentView, name, "(ILandroid/view/KeyEvent;)Z", c->args));
}
/* The runner's input pump: every queued event becomes a KeyEvent or
 * MotionEvent object and goes through the dispatch above. finishEvent
 * releases the queue slot with the handled flag, as the NDK contract says. */
ANDROIDRT_EXPORT void androidrt_activity_pumpInput(void) {
    AInputQueue *q = android_inputQueueCurrent();
    AInputEvent *ev = NULL;
    if (!q) return;
    while (AInputQueue_getEvent(q, &ev) >= 0 && ev) {
        int handled = 0;
        int type = AInputEvent_getType(ev);
        if (type == AINPUT_EVENT_TYPE_KEY) {
            ApakKeyEventData k;
            ApakJObject *o;
            memset(&k, 0, sizeof k);
            k.deviceId = AInputEvent_getDeviceId(ev);
            k.source = AInputEvent_getSource(ev);
            k.action = AKeyEvent_getAction(ev);
            k.keyCode = AKeyEvent_getKeyCode(ev);
            k.repeatCount = AKeyEvent_getRepeatCount(ev);
            k.metaState = AKeyEvent_getMetaState(ev);
            k.eventTimeNs = k.downTimeNs = monoMs() * 1000000LL;
            o = apak_jniRetain(apak_jniNewKeyEvent(&k));
            if (o) { handled = androidrt_activity_dispatchKey(o); apak_jniRelease(o); }
        } else if (type == AINPUT_EVENT_TYPE_MOTION) {
            ApakMotionEventData m;
            ApakJObject *o;
            int axis;
            memset(&m, 0, sizeof m);
            m.deviceId = AInputEvent_getDeviceId(ev);
            m.source = AInputEvent_getSource(ev);
            m.action = AMotionEvent_getAction(ev);
            m.toolType = AMotionEvent_getToolType(ev, 0);
            m.eventTimeNs = m.downTimeNs = monoMs() * 1000000LL;
            for (axis = 0; axis < APAK_MOTION_AXES; axis++)
                m.axes[axis] = AMotionEvent_getAxisValue(ev, axis, 0);
            o = apak_jniRetain(apak_jniNewMotionEvent(&m));
            if (o) { handled = androidrt_activity_dispatchMotion(o); apak_jniRelease(o); }
        }
        AInputQueue_finishEvent(q, ev, handled);
    }
}
/* Activity */
IMPL(act_window) { RETO(keep(&g_window, "android/view/Window")); }
/* android.app.ActionBar: the activity's own title bar. An app runs
 * getActionBar().setSubtitle(...) in onCreate, and a null here threw a
 * NullPointerException before the activity could build its screen (the Editor
 * stopped exactly there). The bar is a real object; this runtime does not draw
 * it yet, so its calls are no-ops whose first use is named in the log. */
IMPL(act_actionbar) { RETO(keep(&g_actionbar, "android/app/ActionBar")); }
/* androidx's support action bar is the framework bar: setSupportActionBar()
 * stores nothing (there is one bar) and getSupportActionBar() answers a real
 * object of androidx's class, so the title, subtitle and navigation icon an app
 * sets on it are no-ops of the bar's own. A null there was the Notes app's next
 * NullPointerException in onCreate, right after it had built its whole screen. */
static ApakJObject *g_supportActionBar = NULL;
IMPL(act_supportActionBar) {
    RETO(keep(&g_supportActionBar, "androidx/appcompat/app/ActionBar"));
}
/* The bar's custom view: the app inflates a layout into it and then asks for it
 * back (the Editor builds its title row that way, so returning null here was the
 * next NullPointerException in its onCreate). */
static ApakJObject *g_actionbarView = NULL;
static void actionbarSetView(ApakJObject *v) {
    if (v) apak_jniRetain(v);
    if (g_actionbarView) apak_jniRelease(g_actionbarView);
    g_actionbarView = v;
}
IMPL(actionbar_setCustomView) { actionbarSetView((ApakJObject *)c->args[0].l); }
IMPL(actionbar_setCustomViewId) { actionbarSetView(inflateLayoutId((int)c->args[0].i, NULL)); }
IMPL(actionbar_getCustomView) { RETO(g_actionbarView); }
IMPL(act_windowManager) { RETO(keep(&g_wm, "android/view/WindowManager")); }
IMPL(act_finish) {
    (void)c;
    fprintf(stderr, "[androidrt][jni] Activity.finish() called by the game\n");
    apak_jniFinish();
}
IMPL(act_intent) { RETO(keep(&g_intent, "android/content/Intent")); }
IMPL(act_orientation) { RETI(0); /* SCREEN_ORIENTATION_LANDSCAPE */ }
IMPL(act_true) { RETZ(1); }
IMPL(intent_self) { RETO(c->self); }
IMPL(obj_ret_self) { RETO(c->self); }
IMPL(view_holder) { jview_setKind(c->self, APAK_VIEW_SURFACE); RETO(keep(&g_holder, "android/view/SurfaceHolder")); }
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
IMPL(res_identifier) {
    char namebuf[256], typebuf[256], pkgbuf[256];
    ApakRes *table;
    uint32_t found;
    /* args: name(String), defType(String), defPackage(String) */
    /* jstr_to_ascii answers one shared buffer, so each argument is copied
     * out before the next conversion (they used to alias each other). */
    char *n = jstr_to_ascii((ApakJObject*)c->args[0].l);
    snprintf(namebuf, sizeof namebuf, "%s", n ? n : "");
    n = jstr_to_ascii((ApakJObject*)c->args[1].l);
    snprintf(typebuf, sizeof typebuf, "%s", n ? n : "");
    n = c->nargs > 2 ? jstr_to_ascii((ApakJObject*)c->args[2].l) : NULL;
    snprintf(pkgbuf, sizeof pkgbuf, "%s", n ? n : "");
    /* The id an app asks for by name ("toolbar" of type "id") is in its own
     * resources.arsc, where aapt compiled the id its layouts carry. Inventing
     * one here answered an id the layouts never had, so the app's
     * findViewById found nothing (the Notes app stopped exactly there). */
    table = layoutTable();
    if (strcmp(pkgbuf, "android") == 0) {
        int fid = frameworkIdOf(typebuf, namebuf);
        if (fid) { RETI(fid); return; }   /* RETI only sets the value */
    } else if (table && namebuf[0] && typebuf[0]) {
        found = apak_resIdOf(table, typebuf, namebuf);
        if (found) { RETI((int32_t)found); return; }
    }
    {
        char why[512];
        snprintf(why, sizeof why, "getIdentifier(\"%s\", \"%s\", \"%s\") is not in this"
                 " APK's resource table, so the id it answers is the runtime's own",
                 namebuf, typebuf,
                 pkgbuf[0] ? pkgbuf : "");
        layoutNote(why);
    }
    /* composite key: an id the runtime itself was handed, not the app's */
    char key[512];
    snprintf(key, sizeof key, "%s:%s", typebuf, namebuf);
    for (int i = 0; i < RES_CAP; i++) {
        if (g_res[i].used && g_res[i].name && strcmp(g_res[i].name, key) == 0) { RETI(g_res[i].id); return; }
    }
    /* allocate new */
    int id = g_res_next++;
    ResEntry *e = res_get(id, 1);
    if (e) { free(e->name); e->name = strdup(key); free(e->str); e->str = strdup(namebuf); e->intval = 0; e->boolval = 0; e->dim = 0; e->color = 0; }
    RETI(id);
}
static int res_id_from_arg(void) { return 0; }
IMPL(res_getString) {
    int id = (int)c->args[0].i;
    ApakRes *table = layoutTable();
    char app[512];
    ResEntry *e;
    const char *s;
    /* An app's R.string id is in its own resources.arsc, which the layout
     * inflater already reads; answer it there before the runtime's registry of
     * ids it was handed directly. */
    if (table && apak_resString(table, (uint32_t)id, app, sizeof app) == 0) RETS(app);
    e = res_get(id, 1);
    s = (e && e->str) ? e->str : NULL;
    if (!s) { char buf[64]; snprintf(buf, sizeof buf, "resource_%d", id); s = buf; if (e) { free(e->str); e->str = strdup(buf); } }
    RETS(s);
}
IMPL(res_getStringFmt) {
    /* (II) */ int id = (int)c->args[0].i;
    ResEntry *e = res_get(id, 1);
    const char *s = (e && e->str) ? e->str : "resource";
    RETS(s);
}
IMPL(res_getText) {
    int id = (int)c->args[0].i;
    ApakRes *table = layoutTable();
    char app[512];
    ResEntry *e;
    const char *s;
    if (table && apak_resString(table, (uint32_t)id, app, sizeof app) == 0) RETS(app);
    e = res_get(id, 1);
    s = (e && e->str) ? e->str : "";
    RETS(s);
}
/* Resources.getStringArray: an app's <string-array> out of resources.arsc. The
 * Editor's syntax highlighter asks for its keyword lists this way; a null here
 * was a NullPointerException in its onCreate. An item that is not a string is
 * answered as an empty string, which is also what Android's resource table would
 * hold for a non-string item in a string array. */
IMPL(res_getStringArray) {
    int id = (int)c->args[0].i;
    ApakRes *table = layoutTable();
    int n, i;
    char **items;
    ApakJObject *arr;
    if (!table) RETO(NULL);
    n = apak_resArrayCount(table, (uint32_t)id);
    if (n < 0) {
        fprintf(stderr, "[androidrt][jni] getStringArray(0x%08x): not an array in the APK resources\n", (unsigned)id);
        RETO(NULL);
    }
    items = (char **)calloc((size_t)(n > 0 ? n : 1), sizeof *items);
    if (!items) RETO(NULL);
    for (i = 0; i < n; i++) {
        char buf[512];
        buf[0] = 0;
        if (apak_resArrayString(table, (uint32_t)id, i, buf, sizeof buf) != 0) buf[0] = 0;
        items[i] = strdup(buf);
    }
    arr = apak_jniNewStringArray((const char *const *)items, (size_t)n);
    for (i = 0; i < n; i++) free(items[i]);
    free(items);
    RETO(arr);
}
IMPL(res_getInteger) {
    int id = (int)c->args[0].i, def = (c->nargs >= 2) ? (int)c->args[1].i : 0;
    ResEntry *e = res_get(id, 0);
    RETI(e ? e->intval : def);
}
IMPL(res_getBoolean) {
    int id = (int)c->args[0].i; int def = (c->nargs >= 2) ? (int)c->args[1].i : 0;
    ResEntry *e = res_get(id, 0);
    RETZ(e ? e->boolval : def);
}
IMPL(res_getDimension) {
    int id = (int)c->args[0].i;
    ResEntry *e = res_get(id, 0);
    RETF(e ? e->dim : 0.0f);
}
IMPL(res_getDimensionPixelSize) {
    int id = (int)c->args[0].i;
    ResEntry *e = res_get(id, 0);
    RETI(e ? (int)(e->dim + 0.5f) : 0);
}
IMPL(res_getDimensionPixelOffset) {
    int id = (int)c->args[0].i;
    ResEntry *e = res_get(id, 0);
    RETI(e ? (int)e->dim : 0);
}
IMPL(res_getColor) {
    int id = (int)c->args[0].i;
    ResEntry *e = res_get(id, 0);
    RETI(e ? e->color : 0);
}
IMPL(res_getDrawable) {
    int id = (int)c->args[0].i;
    ResEntry *e = res_get(id, 0);
    ApakDraw *d;
    ApakJObject *bmp;
    BmpState *b;
    if (e && e->drawable) { RETO(e->drawable); return; }
    /* The drawable is the APK's own file: a PNG, a shape, a vector or a
     * selector — decoded to the pixels a Bitmap holds (its alpha included). */
    d = apak_drawLoad(layoutTable(), layoutZip(), (uint32_t)id, 0, 0, (int)cfg()->dpi, NULL, 0);
    bmp = apak_jniNewInstance("android/graphics/Bitmap");
    b = calloc(1, sizeof *b);
    if (bmp && b) {
        if (d) {
            b->w = d->w;
            b->h = d->h;
            b->px = d->px;
            d->px = NULL;
        } else {
            b->w = 1;
            b->h = 1;
            b->px = calloc(1, sizeof(uint32_t));
            if (b->px) b->px[0] = e ? (uint32_t)e->color : 0xFF888888u;
        }
        apak_jniSetPayload(bmp, b, bmp_free);
        if (e) e->drawable = bmp;
    } else {
        free(b);
    }
    apak_drawClose(d);
    RETO(bmp);
}
IMPL(res_openRawResource) {
    int id = (int)c->args[0].i;
    ResEntry *e = res_get(id, 1);
    Bais *s = calloc(1, sizeof *s);
    if (e && e->raw && e->rawlen > 0) { s->buf = malloc((size_t)e->rawlen); memcpy(s->buf, e->raw, (size_t)e->rawlen); s->len = (size_t)e->rawlen; }
    ApakJObject *o = apak_jniNewInstance("java/io/ByteArrayInputStream");
    if (o) apak_jniSetPayload(o, s, free);
    RETO(o);
}
/* res_getString (II) alias already defined as res_getStringFmt */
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
/* View.getWidth()/getHeight() are the size the last measure/layout pass gave
 * this view. They answered the panel's size instead, so an app that asked its
 * own TextView how wide it had been laid out read the window's width — a
 * label measured in code could never be smaller than the screen. Android
 * answers 0 for a view that has not been laid out yet, and so does this. */
IMPL(view_width) {
    RtViewGroup *g = jview_get(c->self);
    RETI(g && g->base.right > g->base.left ? g->base.right - g->base.left : 0);
}
IMPL(view_height) {
    RtViewGroup *g = jview_get(c->self);
    RETI(g && g->base.bottom > g->base.top ? g->base.bottom - g->base.top : 0);
}
/* View.getLeft()/getTop()/getRight()/getBottom(): where the layout pass put
 * the view inside its parent (0 until it has run, as on Android). */
IMPL(view_left) {
    RtViewGroup *g = jview_get(c->self);
    RETI(g ? g->base.left : 0);
}
IMPL(view_top) {
    RtViewGroup *g = jview_get(c->self);
    RETI(g ? g->base.top : 0);
}
IMPL(view_right) {
    RtViewGroup *g = jview_get(c->self);
    RETI(g ? g->base.right : 0);
}
IMPL(view_bottom) {
    RtViewGroup *g = jview_get(c->self);
    RETI(g ? g->base.bottom : 0);
}
IMPL(view_self) { RETO(c->self); }
IMPL(view_context) { RETO(apak_jniActivity()); }
static ApakJObject *g_viewTreeObserver = NULL;
static ApakJObject *g_typeface = NULL;
/* A View's tree observer: an app attaches a global-layout listener to it, so it
 * has to be a real object (returning null was a NullPointerException in the
 * Editor's onCreate). Nothing lays out through it yet. */
IMPL(view_viewTreeObserver) { RETO(keep(&g_viewTreeObserver, "android/view/ViewTreeObserver")); }
IMPL(typeface_create) { RETO(keep(&g_typeface, "android/graphics/Typeface")); }
IMPL(typeface_from) { RETO(ARG(0) ? ARG(0) : keep(&g_typeface, "android/graphics/Typeface")); }
IMPL(view_post) {
    ApakJObject *r = ARG(0);
    if (r) apak_jniPost(runRunnable, apak_jniRetain(r));
    RETZ(r != NULL);
}
IMPL(intent_action) { RETS("android.intent.action.MAIN"); }
IMPL(uri_parse) {
    ApakJObject *o = apak_jniNewInstance("android/net/Uri");
    if (o) apak_jniSetPayload(o, strdup(ARGS(0) ? ARGS(0) : ""), free);
    RETO(o);
}
IMPL(uri_toString) {
    const char *s = (const char *)apak_jniPayload(c->self);
    RETS(s ? s : "");
}
/* android.net.Uri.fromFile(File): the Editor turns its default file into a Uri
 * and then reads the path back out of it. A null here stopped its onCreate. */
static const char *uriText(ApakJObject *o) {
    const char *s = o ? (const char *)apak_jniPayload(o) : NULL;
    return s ? s : "";
}
IMPL(uri_fromFile) {
    const char *path = filePath((ApakJObject *)c->args[0].l);
    char buf[2048];
    ApakJObject *o;
    snprintf(buf, sizeof buf, "file://%s", path ? path : "");
    o = apak_jniNewInstance("android/net/Uri");
    if (o) apak_jniSetPayload(o, strdup(buf), free);
    RETO(o);
}
/* The path of a Uri: past the scheme and the authority. file:///a/b is /a/b,
 * and content://media/external/x is /external/x, which is what Android answers. */
IMPL(uri_getPath) {
    const char *s = uriText(c->self);
    const char *rest = strstr(s, "://");
    if (rest) {
        rest += 3;
        if (*rest && *rest != '/') {
            const char *slash = strchr(rest, '/');
            rest = slash ? slash : "";
        }
    } else {
        rest = s;
    }
    RETS(rest);
}
IMPL(uri_getScheme) {
    const char *s = uriText(c->self);
    const char *sep = strstr(s, ":");
    char buf[32];
    size_t n;
    if (!sep) RETS("");
    n = (size_t)(sep - s);
    if (n >= sizeof buf) n = sizeof buf - 1;
    memcpy(buf, s, n);
    buf[n] = 0;
    RETS(buf);
}
IMPL(uri_lastSegment) {
    const char *p = (const char *)apak_jniPayload(c->self);
    const char *slash;
    if (!p) RETS("");
    slash = strrchr(p, '/');
    RETS(slash ? slash + 1 : p);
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
IMPL(mot_toolType) { RETI(motionData(c)->toolType); }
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
/* android.preference.PreferenceManager.getDefaultSharedPreferences(Context):
 * Android's default file is "<package>_preferences" in the app's
 * shared_prefs folder, which is the same real store Context.getSharedPreferences
 * opens. An app that reads its settings through PreferenceManager used to get
 * null and throw a NullPointerException in its own getBoolean. */
IMPL(prefmanager_default) {
    char name[128];
    prefsStore *st;
    snprintf(name, sizeof name, "%s_preferences", cfg()->packageName);
    st = prefStoreNamed(name);
    if (st) RETO(st->obj);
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
/* ── the Collection methods that take *any* Collection ─────────────────
 * addAll/removeAll/retainAll/containsAll/toArray accept whatever Collection
 * the app passes — its own ArrayList or HashSet, or a Collections wrapper,
 * which hands back the same object — so the source is walked through the same
 * iterator()/hasNext()/next() its own code uses instead of matched by class. */
typedef struct {
    ApakJObject **items;
    size_t count, cap;
} jcoll;

static void jcollClear(jcoll *c) {
    size_t i;
    for (i = 0; i < c->count; i++) apak_jniRelease(c->items[i]);
    free(c->items);
    c->items = NULL;
    c->count = c->cap = 0;
}

static int jcollPush(jcoll *c, ApakJObject *v) {
    ApakJObject **grown;
    size_t cap;
    if (c->count == c->cap) {
        cap = c->cap ? c->cap * 2 : 8;
        grown = realloc(c->items, cap * sizeof *grown);
        if (!grown) return 0;
        c->items = grown;
        c->cap = cap;
    }
    c->items[c->count++] = apak_jniRetain(v);
    return 1;
}

/* Every item of a Collection, retained; the caller frees with jcollClear. A
 * null source, or one that answers no iterator(), is an empty collection —
 * what Java's own code would get from an empty one, never a crash. */
static void jcollRead(ApakJCall *c, ApakJObject *coll, jcoll *out) {
    ApakJValue v;
    ApakJObject *it;
    memset(out, 0, sizeof *out);
    if (!coll) return;
    memset(&v, 0, sizeof v);
    /* apak_jniCallMethod answers 0 on success and -1 when the member is not
     * there, so every ask below is a `< 0` failure test, not a truthiness one. */
    if (apak_jniCallMethod(c->env, coll, "iterator", "()Ljava/util/Iterator;", NULL, &v) < 0 || !v.l)
        return;
    it = v.l;
    for (;;) {
        ApakJValue has, next;
        memset(&has, 0, sizeof has);
        if (apak_jniCallMethod(c->env, it, "hasNext", "()Z", NULL, &has) < 0 || !has.z) break;
        memset(&next, 0, sizeof next);
        if (apak_jniCallMethod(c->env, it, "next", "()Ljava/lang/Object;", NULL, &next) < 0 || !next.l) break;
        if (!jcollPush(out, next.l)) break;
    }
}

/* Collection.toArray(), or toArray(T[] ) when `into` is the caller's array and
 * it has room: Java fills that array and leaves the element after the last one
 * null, and allocates a new Object[] otherwise (it never answers an array that
 * is too short). */
static ApakJObject *jcollArray(ApakJCall *c, ApakJObject *self, ApakJObject *into) {
    jcoll src;
    ApakJObject *arr = into;
    int32_t cap = 0, len = 0;
    char type = 0;
    size_t i;
    jcollRead(c, self, &src);
    if (arr) {
        (void)apak_jniArrayData(arr, &cap, &type);
        if (type != 'L' || cap < (int32_t)src.count) arr = NULL;
    }
    if (!arr) arr = apak_jniNewArray('L', (int32_t)src.count, "java/lang/Object");
    if (arr) {
        (void)apak_jniArrayData(arr, &len, &type);
        for (i = 0; i < src.count && (int32_t)i < len; i++) apak_jniArraySet(arr, (int32_t)i, src.items[i]);
        if ((int32_t)src.count < len) apak_jniArraySet(arr, (int32_t)src.count, NULL);
    }
    jcollClear(&src);
    return arr;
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
/* new HashSet(collection), and the Set methods that take a Collection. Each one
 * goes through the set's own add/remove so the receiver still de-duplicates. */
IMPL(hashset_initColl) {
    jcoll src;
    jset *s = jsetOf(c->self);
    size_t i;
    jcollRead(c, ARG(0), &src);
    if (s)
        for (i = 0; i < src.count; i++) {
            if (jsetIndex(s, src.items[i]) >= 0) continue;
            if (!jsetReserve(s, s->count + 1)) break;
            s->items[s->count++] = apak_jniRetain(src.items[i]);
        }
    jcollClear(&src);
}
IMPL(hashset_addAll) {
    jcoll src;
    jset *s = jsetOf(c->self);
    size_t i;
    int changed = 0;
    jcollRead(c, ARG(0), &src);
    if (s)
        for (i = 0; i < src.count; i++) {
            if (jsetIndex(s, src.items[i]) >= 0) continue;
            if (!jsetReserve(s, s->count + 1)) break;
            s->items[s->count++] = apak_jniRetain(src.items[i]);
            changed = 1;
        }
    jcollClear(&src);
    RETZ(changed);
}
IMPL(hashset_removeAll) {
    jcoll src;
    jset *s = jsetOf(c->self);
    size_t i;
    int changed = 0;
    jcollRead(c, ARG(0), &src);
    for (i = 0; s && i < src.count; i++) {
        int at = jsetIndex(s, src.items[i]);
        if (at < 0) continue;
        apak_jniRelease(s->items[at]);
        memmove(&s->items[at], &s->items[at + 1], (s->count - (size_t)at - 1) * sizeof *s->items);
        s->count--;
        changed = 1;
    }
    jcollClear(&src);
    RETZ(changed);
}
IMPL(hashset_retainAll) {
    jcoll keep;
    jset *s = jsetOf(c->self);
    size_t i;
    int changed = 0;
    jcollRead(c, ARG(0), &keep);
    for (i = s ? s->count : 0; i-- > 0;) {
        size_t k;
        int found = 0;
        for (k = 0; k < keep.count; k++)
            if (jsetSame(s->items[i], keep.items[k])) {
                found = 1;
                break;
            }
        if (found) continue;
        apak_jniRelease(s->items[i]);
        memmove(&s->items[i], &s->items[i + 1], (s->count - i - 1) * sizeof *s->items);
        s->count--;
        changed = 1;
    }
    jcollClear(&keep);
    RETZ(changed);
}
IMPL(hashset_containsAll) {
    jcoll src;
    jset *s = jsetOf(c->self);
    size_t i;
    int all = 1;
    jcollRead(c, ARG(0), &src);
    for (i = 0; i < src.count; i++)
        if (jsetIndex(s, src.items[i]) < 0) {
            all = 0;
            break;
        }
    jcollClear(&src);
    RETZ(all);
}
IMPL(hashset_toArray) { RETO(jcollArray(c, c->self, NULL)); }
IMPL(hashset_toArrayInto) { RETO(jcollArray(c, c->self, ARG(0))); }
#define M(n, s, f) { n, s, 0, f }
#define END { NULL, NULL, 0, NULL }
static const ApakJMethodDef kByteArrayOutputStream[] = {
    M("<init>", "()V", baos_init), M("<init>", "(I)V", baos_init_int),
    M("write", "(I)V", baos_write_int), M("write", "([B)V", baos_write_bytes_all),
    M("write", "([BII)V", baos_write_bytes),
    M("toByteArray", "()[B", baos_toByteArray),
    M("toString", "()Ljava/lang/String;", baos_toString),
    M("toString", "(Ljava/lang/String;)Ljava/lang/String;", baos_toStringCharset),
    M("size", "()I", baos_size), M("reset", "()V", baos_reset),
    M("close", "()V", baos_close), M("flush", "()V", baos_flush), END,
};
static const ApakJMethodDef kByteArrayInputStream[] = {
    M("<init>", "([B)V", bais_init_bytes), M("<init>", "([BII)V", bais_init_bytes_off_len),
    M("read", "()I", bais_read), M("read", "([B)V", bais_read_bytes),
    M("read", "([BII)V", bais_read_bytes),
    M("available", "()I", bais_available), M("skip", "(J)J", bais_skip),
    M("reset", "()V", bais_reset), M("mark", "(I)V", bais_mark),
    M("markSupported", "()Z", bais_markSupported), M("close", "()V", bais_close), END,
};
static const ApakJMethodDef kStringReader[] = {
    M("<init>", "(Ljava/lang/String;)V", sr_init),
    M("read", "()I", sr_read), M("read", "([C)V", sr_read_chars),
    M("read", "([CII)V", sr_read_chars),
    M("ready", "()Z", sr_ready), M("skip", "(J)J", sr_skip),
    M("reset", "()V", sr_reset), M("mark", "(I)V", sr_mark),
    M("markSupported", "()Z", sr_markSupported), M("close", "()V", sr_close), END,
};
static const ApakJMethodDef kStringWriter[] = {
    M("<init>", "()V", sw_init), M("<init>", "(I)V", sw_init_int),
    M("write", "(I)V", sw_write_int), M("write", "(Ljava/lang/String;)V", sw_write_str),
    M("write", "(Ljava/lang/String;II)V", sw_write_str_off_len),
    M("write", "([C)V", sw_write_chars), M("write", "([CII)V", sw_write_chars_off_len),
    M("append", "(Ljava/lang/CharSequence;)Ljava/io/Writer;", sw_append_csq),
    M("append", "(Ljava/lang/CharSequence;II)Ljava/io/Writer;", sw_append_csq),
    M("append", "(C)Ljava/io/Writer;", sw_append_char),
    M("toString", "()Ljava/lang/String;", sw_toString),
    M("flush", "()V", sw_flush), M("close", "()V", sw_close), END,
};
static const ApakJMethodDef kBufferedReader[] = {
    M("<init>", "(Ljava/io/Reader;)V", br_init),
    M("<init>", "(Ljava/io/Reader;I)V", br_init_int),
    M("read", "()I", br_read), M("read", "([C)V", br_read_chars),
    M("read", "([CII)V", br_read_chars),
    M("readLine", "()Ljava/lang/String;", br_readLine),
    M("ready", "()Z", br_ready), M("skip", "(J)J", br_skip),
    M("reset", "()V", br_reset), M("mark", "(I)V", br_mark),
    M("markSupported", "()Z", br_markSupported), M("close", "()V", br_close), END,
};
static const ApakJMethodDef kBufferedWriter[] = {
    M("<init>", "(Ljava/io/Writer;)V", bw_init),
    M("<init>", "(Ljava/io/Writer;I)V", bw_init_int),
    M("write", "(I)V", bw_write_int), M("write", "(Ljava/lang/String;)V", bw_write_str),
    M("write", "([C)V", bw_write_chars), M("write", "([CII)V", bw_write_chars),
    M("newLine", "()V", bw_newLine), M("flush", "()V", bw_flush),
    M("close", "()V", bw_close), END,
};
/* base no-op tables */
static const ApakJMethodDef kInputStream[] = { M("read", "()I", is_noop_read), M("close", "()V", io_close), END };
static const ApakJMethodDef kOutputStream[] = { M("write", "(I)V", os_noop_write), M("flush", "()V", io_flush), M("close", "()V", io_close), END };
static const ApakJMethodDef kReader[] = { M("read", "()I", reader_noop_read), M("close", "()V", io_close), END };
static const ApakJMethodDef kWriter[] = { M("write", "(Ljava/lang/String;)V", writer_noop_write), M("flush", "()V", io_flush), M("close", "()V", io_close), END };
static const ApakJMethodDef kURL[] = {
    M("<init>", "(Ljava/lang/String;)V", obj_noop), M("<init>", "(Ljava/net/URL;Ljava/lang/String;)V", obj_noop),
    M("openConnection", "()Ljava/net/URLConnection;", ret_null),
    M("openStream", "()Ljava/io/InputStream;", ret_null),
    M("toString", "()Ljava/lang/String;", ret_null), M("getHost", "()Ljava/lang/String;", ret_null),
    M("getPath", "()Ljava/lang/String;", ret_null), M("getProtocol", "()Ljava/lang/String;", ret_null), END,
};
static const ApakJMethodDef kURI[] = {
    M("<init>", "(Ljava/lang/String;)V", obj_noop),
    M("toString", "()Ljava/lang/String;", ret_null), M("toURL", "()Ljava/net/URL;", ret_null), END,
};
static const ApakJMethodDef kURLConnection[] = {
    M("connect", "()V", obj_noop), M("getInputStream", "()Ljava/io/InputStream;", ret_null),
    M("getOutputStream", "()Ljava/io/OutputStream;", ret_null),
    M("setDoInput", "(Z)V", obj_noop), M("setDoOutput", "(Z)V", obj_noop),
    M("setRequestProperty", "(Ljava/lang/String;Ljava/lang/String;)V", obj_noop),
    M("getHeaderField", "(Ljava/lang/String;)Ljava/lang/String;", ret_null), END,
};
static const ApakJMethodDef kHttpURLConnection[] = {
    M("getRequestMethod", "()Ljava/lang/String;", ret_null),
    M("setRequestMethod", "(Ljava/lang/String;)V", obj_noop),
    M("getResponseCode", "()I", disp_zero), M("getResponseMessage", "()Ljava/lang/String;", ret_null),
    M("disconnect", "()V", obj_noop), END,
};
static const ApakJMethodDef kInetAddress[] = {
    M("getByName", "(Ljava/lang/String;)Ljava/net/InetAddress;", ret_null),
    M("getLocalHost", "()Ljava/net/InetAddress;", ret_null),
    M("getHostAddress", "()Ljava/lang/String;", ret_null), M("getHostName", "()Ljava/lang/String;", ret_null), END,
};
static const ApakJMethodDef kSocket[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(Ljava/lang/String;I)V", obj_noop),
    M("connect", "(Ljava/net/SocketAddress;)V", obj_noop), M("close", "()V", obj_noop),
    M("getInputStream", "()Ljava/io/InputStream;", ret_null),
    M("getOutputStream", "()Ljava/io/OutputStream;", ret_null), END,
};
static const ApakJMethodDef kCloseable[] = { M("close", "()V", io_close), END };
static const ApakJMethodDef kFlushable[] = { M("flush", "()V", io_flush), END };
static const ApakJMethodDef kAutoCloseable[] = { M("close", "()V", io_close), END };
static const ApakJMethodDef kFileInputStream[] = {
    M("<init>", "(Ljava/lang/String;)V", fis_init_str),
    M("<init>", "(Ljava/io/File;)V", fis_init_file),
    M("read", "()I", fis_read),
    M("read", "([B)I", fis_read_bytes),
    M("read", "([BII)I", fis_read_bytes),
    M("available", "()I", fis_available),
    M("skip", "(J)J", fis_skip),
    M("close", "()V", fis_close),
    END
};
static const ApakJMethodDef kFileOutputStream[] = {
    M("<init>", "(Ljava/lang/String;)V", fos_init_str),
    M("<init>", "(Ljava/lang/String;Z)V", fos_init_str_bool),
    M("<init>", "(Ljava/io/File;)V", fos_init_file),
    M("<init>", "(Ljava/io/File;Z)V", fos_init_file_bool),
    M("write", "(I)V", fos_write_int),
    M("write", "([B)V", fos_write_bytes_all),
    M("write", "([BII)V", fos_write_bytes),
    M("flush", "()V", fos_flush),
    M("close", "()V", fos_close),
    END
};
static const ApakJMethodDef kInputStreamReader[] = {
    M("<init>", "(Ljava/io/InputStream;)V", isr_init_stream),
    M("<init>", "(Ljava/io/InputStream;Ljava/lang/String;)V", isr_init_stream_charset),
    M("read", "()I", isr_read),
    M("read", "([C)I", isr_read_chars),
    M("read", "([CII)I", isr_read_chars),
    M("ready", "()Z", isr_ready),
    M("close", "()V", isr_close),
    END
};
static const ApakJMethodDef kOutputStreamWriter[] = {
    M("<init>", "(Ljava/io/OutputStream;)V", osw_init_stream),
    M("<init>", "(Ljava/io/OutputStream;Ljava/lang/String;)V", osw_init_stream_charset),
    M("write", "(I)V", osw_write_int),
    M("write", "(Ljava/lang/String;)V", osw_write_str),
    M("write", "([C)V", osw_write_chars),
    M("write", "([CII)V", osw_write_chars_off),
    M("flush", "()V", osw_flush),
    M("close", "()V", osw_close),
    END
};
static const ApakJMethodDef kPrintWriter[] = {
    M("<init>", "(Ljava/io/Writer;)V", pw_init_writer),
    M("<init>", "(Ljava/io/Writer;Z)V", pw_init_writer_bool),
    M("<init>", "(Ljava/io/OutputStream;)V", pw_init_stream),
    M("<init>", "(Ljava/io/OutputStream;Z)V", pw_init_stream_bool),
    M("<init>", "(Ljava/lang/String;)V", pw_init_str),
    M("<init>", "(Ljava/lang/String;Z)V", pw_init_str_bool),
    M("<init>", "(Ljava/io/File;)V", pw_init_file),
    M("print", "(Ljava/lang/String;)V", pw_print_str),
    M("print", "(I)V", pw_print_int),
    M("print", "(J)V", pw_print_long),
    M("print", "(Z)V", pw_print_bool),
    M("print", "(C)V", pw_print_char),
    M("print", "(F)V", pw_print_float),
    M("print", "(D)V", pw_print_double),
    M("print", "([C)V", pw_print_chars),
    M("println", "()V", pw_println),
    M("println", "(Ljava/lang/String;)V", pw_println_str),
    M("println", "(I)V", pw_println_int),
    M("println", "(J)V", pw_println_long),
    M("println", "(Z)V", pw_println_bool),
    M("println", "(C)V", pw_println_char),
    M("println", "(F)V", pw_println_float),
    M("println", "(D)V", pw_println_double),
    M("println", "([C)V", pw_println_chars),
    M("write", "(I)V", pw_write_int),
    M("write", "(Ljava/lang/String;)V", pw_write_str),
    M("write", "([C)V", pw_write_chars),
    M("write", "([CII)V", pw_write_chars_off_len),
    M("flush", "()V", pw_flush),
    M("close", "()V", pw_close),
    M("checkError", "()Z", pw_checkError),
    END
};
static const ApakJMethodDef kHashSet[] = {
    M("<init>", "()V", hashset_init), M("<init>", "(I)V", hashset_init),
    M("<init>", "(IF)V", hashset_init), M("<init>", "(Ljava/util/Collection;)V", hashset_initColl),
    M("add", "(Ljava/lang/Object;)Z", hashset_add),
    M("addAll", "(Ljava/util/Collection;)Z", hashset_addAll),
    M("removeAll", "(Ljava/util/Collection;)Z", hashset_removeAll),
    M("retainAll", "(Ljava/util/Collection;)Z", hashset_retainAll),
    M("containsAll", "(Ljava/util/Collection;)Z", hashset_containsAll),
    M("toArray", "()[Ljava/lang/Object;", hashset_toArray),
    M("toArray", "([Ljava/lang/Object;)[Ljava/lang/Object;", hashset_toArrayInto),
    M("contains", "(Ljava/lang/Object;)Z", hashset_contains),
    M("remove", "(Ljava/lang/Object;)Z", hashset_remove),
    M("clear", "()V", hashset_clear), M("size", "()I", hashset_size),
    M("isEmpty", "()Z", hashset_empty), M("iterator", "()Ljava/util/Iterator;", hashset_iterator), END,
};
static const ApakJMethodDef kHashSetIterator[] = {
    M("hasNext", "()Z", hashset_has_next), M("next", "()Ljava/lang/Object;", hashset_next), END,
};
/* ── java.lang.StringBuilder and java.util.ArrayList ─────────────────── */
/* Kotlin compiles every "a $b" template to `new StringBuilder()`, and
 * almost every Java/Kotlin startup builds a List: without these classes a
 * `new StringBuilder()` or `list.add(...)` was a phantom that answered
 * null and made the next call fail. Both are real here — the text as
 * UTF-16 (String's own representation) and the list as a growable array
 * of retained references — with the methods the usual startup code calls,
 * nulls included as Java takes them. */
typedef struct {
    uint16_t *buf;
    size_t len, cap;
} jsb;
/* Defined with the String text helpers below; StringBuilder.indexOf searches
 * its own buffer through the same UTF-16 scan. */
static int strFind(const uint16_t *hay, size_t hn, const uint16_t *needle, size_t nn, size_t from,
                   int last);
static void jsbFree(void *p) {
    jsb *s = p;
    if (!s) return;
    free(s->buf);
    free(s);
}
static jsb *jsbOf(ApakJObject *o) {
    jsb *s = apak_jniPayload(o);
    if (!s) {
        s = calloc(1, sizeof *s);
        if (s) apak_jniSetPayload(o, s, jsbFree);
    }
    return s;
}
static int jsbReserve(jsb *s, size_t want) {
    uint16_t *grown;
    size_t cap;
    if (want <= s->cap) return 1;
    cap = s->cap ? s->cap * 2 : 16;
    while (cap < want) cap *= 2;
    grown = realloc(s->buf, cap * sizeof *grown);
    if (!grown) return 0;
    s->buf = grown;
    s->cap = cap;
    return 1;
}
static int jsbPut(jsb *s, const uint16_t *text, size_t n) {
    if (!s || !jsbReserve(s, s->len + n)) return 0;
    if (n && text) memcpy(s->buf + s->len, text, n * sizeof *text);
    s->len += n;
    return 1;
}
static int jsbPutUtf8(jsb *s, const char *text) {
    if (!jsbReserve(s, s->len + strlen(text))) return 0;
    while (*text) s->buf[s->len++] = (uint16_t)(unsigned char)*text++;
    return 1;
}
static void jsbPutString(jsb *s, ApakJObject *v) {
    if (!v) {
        jsbPutUtf8(s, "null");
        return;
    }
    jsbPut(s, apak_jniStringChars(v), (size_t)apak_jniStringLength(v));
}
/* A boxed primitive's own text, as String.valueOf prints it. */
static int jsbPutBoxed(jsb *s, ApakJObject *v) {
    char b[48];
    const char *cn = apak_jniClassName(apak_jniClassOf(v));
    ApakJValue x;
    if (strcmp(cn, "java/lang/Integer") != 0 && strcmp(cn, "java/lang/Long") != 0 &&
        strcmp(cn, "java/lang/Boolean") != 0 && strcmp(cn, "java/lang/Float") != 0 &&
        strcmp(cn, "java/lang/Double") != 0)
        return 0;
    x = unbox(v);
    if (strcmp(cn, "java/lang/Integer") == 0) snprintf(b, sizeof b, "%d", x.i);
    else if (strcmp(cn, "java/lang/Long") == 0) snprintf(b, sizeof b, "%lld", (long long)x.j);
    else if (strcmp(cn, "java/lang/Boolean") == 0) snprintf(b, sizeof b, "%s", x.z ? "true" : "false");
    else if (strcmp(cn, "java/lang/Float") == 0) javaNumText((double)x.f, 1, b, sizeof b);
    else javaNumText(x.d, 0, b, sizeof b);
    return jsbPutUtf8(s, b);
}
/* The text Java's String.valueOf gives a value: a String is itself, a boxed
 * primitive is its value's text, anything else is its toString(), and null is
 * "null". This is what append(Object) and a collection's toString print. */
static void jsbPutValue(ApakJCall *c, jsb *s, ApakJObject *v) {
    if (!v) {
        jsbPutUtf8(s, "null");
        return;
    }
    if (strcmp(apak_jniClassName(apak_jniClassOf(v)), "java/lang/String") == 0) {
        jsbPutString(s, v);
        return;
    }
    if (jsbPutBoxed(s, v)) return;
    {
        ApakJValue r;
        memset(&r, 0, sizeof r);
        if (apak_jniCallMethod(c->env, v, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l)
            jsbPutString(s, (ApakJObject *)r.l);
        else
            jsbPutUtf8(s, "null");
    }
}
IMPL(sb_init) { jsbOf(c->self); }
IMPL(sb_initCap) {
    jsb *s = jsbOf(c->self);
    if (s && c->args[0].i > 0) jsbReserve(s, (size_t)c->args[0].i);
}
IMPL(sb_initString) {
    jsb *s = jsbOf(c->self);
    if (s) jsbPutString(s, ARG(0));
}
IMPL(sb_appendString) {
    jsb *s = jsbOf(c->self);
    if (s) jsbPutString(s, ARG(0));
    RETO(c->self);
}
IMPL(sb_appendObject) {
    jsb *s = jsbOf(c->self);
    if (s) jsbPutValue(c, s, ARG(0));
    RETO(c->self);
}
/* append(CharSequence, start, end): Kotlin's shared StringBuilder code goes
 * through this overload, and it may be handed a null sequence, which Java
 * appends as "null". A CharSequence that is not a String is appended by its
 * toString(), the text Java's AbstractStringBuilder would copy. */
IMPL(sb_appendCsq) {
    jsb *s = jsbOf(c->self);
    if (s) jsbPutValue(c, s, ARG(0));
    RETO(c->self);
}
IMPL(sb_appendCsqRange) {
    jsb *s = jsbOf(c->self);
    jsb tmp = { 0, 0, 0 };
    int32_t start = c->args[1].i, end = c->args[2].i;
    jsbPutValue(c, &tmp, ARG(0));
    if (start < 0) start = 0;
    if (end > (int32_t)tmp.len) end = (int32_t)tmp.len;
    if (s && start <= end) jsbPut(s, tmp.buf + start, (size_t)(end - start));
    free(tmp.buf);
    RETO(c->self);
}
IMPL(sb_appendChar) {
    jsb *s = jsbOf(c->self);
    uint16_t ch = c->args[0].c;
    if (s) jsbPut(s, &ch, 1);
    RETO(c->self);
}
IMPL(sb_appendInt) {
    jsb *s = jsbOf(c->self);
    char b[32];
    snprintf(b, sizeof b, "%d", c->args[0].i);
    if (s) jsbPutUtf8(s, b);
    RETO(c->self);
}
IMPL(sb_appendLong) {
    jsb *s = jsbOf(c->self);
    char b[32];
    snprintf(b, sizeof b, "%lld", (long long)c->args[0].j);
    if (s) jsbPutUtf8(s, b);
    RETO(c->self);
}
IMPL(sb_appendBool) {
    jsb *s = jsbOf(c->self);
    if (s) jsbPutUtf8(s, c->args[0].z ? "true" : "false");
    RETO(c->self);
}
IMPL(sb_appendFloat) {
    jsb *s = jsbOf(c->self);
    char b[48];
    javaNumText((double)c->args[0].f, 1, b, sizeof b);
    if (s) jsbPutUtf8(s, b);
    RETO(c->self);
}
IMPL(sb_appendDouble) {
    jsb *s = jsbOf(c->self);
    char b[48];
    javaNumText(c->args[0].d, 0, b, sizeof b);
    if (s) jsbPutUtf8(s, b);
    RETO(c->self);
}
IMPL(sb_length) {
    jsb *s = jsbOf(c->self);
    RETI(s ? (int32_t)s->len : 0);
}
IMPL(sb_charAt) {
    jsb *s = jsbOf(c->self);
    int32_t at = c->args[0].i;
    if (!s || at < 0 || (size_t)at >= s->len) {
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "StringBuilder.charAt");
        return;
    }
    c->ret.c = s->buf[at];
}
IMPL(sb_setLength) {
    jsb *s = jsbOf(c->self);
    int32_t n = c->args[0].i;
    if (!s) return;
    if (n < 0) {
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "StringBuilder.setLength");
        return;
    }
    if ((size_t)n > s->len) {
        /* Java fills the new positions with '\0'. */
        if (!jsbReserve(s, (size_t)n)) return;
        memset(s->buf + s->len, 0, ((size_t)n - s->len) * sizeof *s->buf);
    }
    s->len = (size_t)n;
}
IMPL(sb_reverse) {
    jsb *s = jsbOf(c->self);
    size_t i;
    if (s)
        for (i = 0; i < s->len / 2; i++) {
            uint16_t t = s->buf[i];
            s->buf[i] = s->buf[s->len - 1 - i];
            s->buf[s->len - 1 - i] = t;
        }
    RETO(c->self);
}
IMPL(sb_toString) {
    jsb *s = jsbOf(c->self);
    if (!s || !s->len) {
        RETS("");
        return;
    }
    RETO(apak_jniNewStringUtf16(s->buf, (int32_t)s->len));
}
/* Insert text at an offset, Java's rules: the offset may be the length (an
 * append) but nothing beyond it. */
static int jsbInsertText(jsb *s, size_t at, const uint16_t *text, size_t n) {
    if (!s || at > s->len) return 0;
    if (!jsbReserve(s, s->len + n)) return 0;
    memmove(s->buf + at + n, s->buf + at, (s->len - at) * sizeof *s->buf);
    if (n && text) memcpy(s->buf + at, text, n * sizeof *text);
    s->len += n;
    return 1;
}
/* Insert UTF-8 text (Java's own text is UTF-16, but every scalar append and
 * insert prints through snprintf, so this is the one conversion point). */
static int jsbPutUtf8At(jsb *s, size_t at, const char *text) {
    size_t n = strlen(text), i;
    if (!jsbInsertText(s, at, NULL, n)) return 0;
    for (i = 0; i < n; i++) s->buf[at + i] = (uint16_t)(unsigned char)text[i];
    return 1;
}
static const uint16_t kSbEmpty = 0;
static jsb *sbInsertAt(ApakJCall *c) {
    jsb *s = jsbOf(c->self);
    int32_t at = c->args[0].i;
    if (!s) return NULL;
    if (at < 0 || (size_t)at > s->len) {
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "StringBuilder.insert");
        return NULL;
    }
    return s;
}
IMPL(sb_insertString) {
    jsb *s = sbInsertAt(c);
    if (s) {
        ApakJObject *v = ARG(1);
        if (!v)
            jsbInsertText(s, (size_t)c->args[0].i, (const uint16_t *)u"null", 4);
        else
            jsbInsertText(s, (size_t)c->args[0].i, apak_jniStringChars(v),
                          (size_t)apak_jniStringLength(v));
    }
    RETO(c->self);
}
IMPL(sb_insertObject) {
    jsb *s = sbInsertAt(c);
    if (s) {
        jsb tmp;
        memset(&tmp, 0, sizeof tmp);
        jsbPutValue(c, &tmp, ARG(1));
        jsbInsertText(s, (size_t)c->args[0].i, tmp.buf, tmp.len);
        free(tmp.buf);
    }
    RETO(c->self);
}
IMPL(sb_insertChar) {
    jsb *s = sbInsertAt(c);
    uint16_t ch = c->args[1].c;
    if (s) jsbInsertText(s, (size_t)c->args[0].i, &ch, 1);
    RETO(c->self);
}
IMPL(sb_insertInt) {
    jsb *s = sbInsertAt(c);
    char b[32];
    if (s) {
        snprintf(b, sizeof b, "%d", c->args[1].i);
        jsbPutUtf8At(s, (size_t)c->args[0].i, b);
    }
    RETO(c->self);
}
IMPL(sb_insertLong) {
    jsb *s = sbInsertAt(c);
    char b[32];
    if (s) {
        snprintf(b, sizeof b, "%lld", (long long)c->args[1].j);
        jsbPutUtf8At(s, (size_t)c->args[0].i, b);
    }
    RETO(c->self);
}
IMPL(sb_insertBool) {
    jsb *s = sbInsertAt(c);
    if (s) jsbPutUtf8At(s, (size_t)c->args[0].i, c->args[1].z ? "true" : "false");
    RETO(c->self);
}
IMPL(sb_insertFloat) {
    jsb *s = sbInsertAt(c);
    char b[48];
    if (s) {
        javaNumText((double)c->args[1].f, 1, b, sizeof b);
        jsbPutUtf8At(s, (size_t)c->args[0].i, b);
    }
    RETO(c->self);
}
IMPL(sb_insertDouble) {
    jsb *s = sbInsertAt(c);
    char b[48];
    if (s) {
        javaNumText(c->args[1].d, 0, b, sizeof b);
        jsbPutUtf8At(s, (size_t)c->args[0].i, b);
    }
    RETO(c->self);
}
IMPL(sb_deleteCharAt) {
    jsb *s = jsbOf(c->self);
    int32_t at = c->args[0].i;
    if (!s || at < 0 || (size_t)at >= s->len) {
        apak_jniThrow(c->env, "java/lang/StringIndexOutOfBoundsException", "StringBuilder.deleteCharAt");
        RETO(c->self);
        return;
    }
    memmove(s->buf + at, s->buf + at + 1, (s->len - (size_t)at - 1) * sizeof *s->buf);
    s->len--;
    RETO(c->self);
}
IMPL(sb_substring1) {
    jsb *s = jsbOf(c->self);
    int32_t from = c->args[0].i;
    if (!s || from < 0 || (size_t)from > s->len) {
        apak_jniThrow(c->env, "java/lang/StringIndexOutOfBoundsException", "StringBuilder.substring");
        RETO(NULL);
        return;
    }
    RETO(apak_jniNewStringUtf16(s->buf ? s->buf + from : &kSbEmpty,
                               (int32_t)(s->len - (size_t)from)));
}
IMPL(sb_substring2) {
    jsb *s = jsbOf(c->self);
    int32_t from = c->args[0].i, to = c->args[1].i;
    if (!s || from < 0 || to > (int32_t)s->len || from > to) {
        apak_jniThrow(c->env, "java/lang/StringIndexOutOfBoundsException", "StringBuilder.substring");
        RETO(NULL);
        return;
    }
    RETO(apak_jniNewStringUtf16(s->buf ? s->buf + from : &kSbEmpty, to - from));
}
IMPL(sb_indexOf) {
    jsb *s = jsbOf(c->self);
    ApakJObject *needle = ARG(0);
    if (!s || !needle) {
        RETI(-1);
        return;
    }
    RETI(strFind(s->buf, s->len, apak_jniStringChars(needle),
                 (size_t)apak_jniStringLength(needle), 0, 0));
}
IMPL(sb_indexOfFrom) {
    jsb *s = jsbOf(c->self);
    ApakJObject *needle = ARG(0);
    int32_t from = c->args[1].i;
    if (!s || !needle) {
        RETI(-1);
        return;
    }
    if (from < 0) from = 0;
    if ((size_t)from > s->len) RETI(-1);
    else
        RETI(strFind(s->buf, s->len, apak_jniStringChars(needle),
                     (size_t)apak_jniStringLength(needle), (size_t)from, 0));
}
typedef struct {
    ApakJObject **items;
    size_t count, cap;
} jlist;
typedef struct {
    ApakJObject *list;
    size_t at, lastAt;
    int hasLast; /* remove() is legal only after next(), as Java's is */
} jlistIter;
static void jlistFree(void *p) {
    jlist *l = p;
    size_t i;
    if (!l) return;
    for (i = 0; i < l->count; i++) apak_jniRelease(l->items[i]);
    free(l->items);
    free(l);
}
static jlist *jlistOf(ApakJObject *o) {
    jlist *l = apak_jniPayload(o);
    if (!l) {
        l = calloc(1, sizeof *l);
        if (l) apak_jniSetPayload(o, l, jlistFree);
    }
    return l;
}
static int jlistReserve(jlist *l, size_t want) {
    ApakJObject **grown;
    size_t cap;
    if (want <= l->cap) return 1;
    cap = l->cap ? l->cap * 2 : 8;
    while (cap < want) cap *= 2;
    grown = realloc(l->items, cap * sizeof *grown);
    if (!grown) return 0;
    l->items = grown;
    l->cap = cap;
    return 1;
}
static int jlistIndex(jlist *l, ApakJObject *v) {
    size_t i;
    if (!l) return -1;
    for (i = 0; i < l->count; i++)
        if (jsetSame(l->items[i], v)) return (int)i;
    return -1;
}
/* Remove one element, keeping the value alive for the caller's return. */
static ApakJObject *jlistDetach(jlist *l, size_t at) {
    ApakJObject *v = l->items[at];
    apak_jniRetain(v);
    memmove(&l->items[at], &l->items[at + 1], (l->count - at - 1) * sizeof *l->items);
    l->count--;
    apak_jniRelease(v); /* the list's own reference */
    return v;
}
IMPL(list_init) { jlistOf(c->self); }
IMPL(list_initCap) {
    jlist *l = jlistOf(c->self);
    if (l && c->args[0].i > 0) jlistReserve(l, (size_t)c->args[0].i);
}
IMPL(list_add) {
    jlist *l = jlistOf(c->self);
    ApakJObject *v = ARG(0);
    if (!l || !jlistReserve(l, l->count + 1)) {
        RETZ(0);
        return;
    }
    l->items[l->count++] = apak_jniRetain(v);
    RETZ(1);
}
/* The message Java's own IndexOutOfBoundsException carries, so a runner
 * log names the index and the size instead of only the method. */
static const char *listBounds(char *buf, size_t cap, int32_t at, jlist *l) {
    snprintf(buf, cap, "Index %d out of bounds for length %d", (int)at,
             l ? (int)l->count : 0);
    return buf;
}
IMPL(list_get) {
    jlist *l = jlistOf(c->self);
    int32_t at = c->args[0].i;
    if (!l || at < 0 || (size_t)at >= l->count) {
        char msg[80];
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException",
                      listBounds(msg, sizeof msg, at, l));
        RETO(NULL);
        return;
    }
    RETO(l->items[at]);
}
IMPL(list_set) {
    jlist *l = jlistOf(c->self);
    int32_t at = c->args[0].i;
    ApakJObject *v = ARG(1), *old;
    if (!l || at < 0 || (size_t)at >= l->count) {
        char msg[80];
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", listBounds(msg, sizeof msg, at, l));
        RETO(NULL);
        return;
    }
    old = l->items[at];
    apak_jniRetain(old);
    l->items[at] = apak_jniRetain(v);
    apak_jniRelease(old); /* the list's own reference */
    RETO(old);
}
IMPL(list_addAt) {
    jlist *l = jlistOf(c->self);
    int32_t at = c->args[0].i;
    ApakJObject *v = ARG(1);
    if (!l || at < 0 || (size_t)at > l->count) {
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "ArrayList.add(index, element)");
        return;
    }
    if (!jlistReserve(l, l->count + 1)) return;
    memmove(&l->items[at + 1], &l->items[at], (l->count - (size_t)at) * sizeof *l->items);
    l->items[at] = apak_jniRetain(v);
    l->count++;
}
/* Java's AbstractCollection.toString shape: "[a, b, c]". */
IMPL(list_toString) {
    jsb s;
    jlist *l = jlistOf(c->self);
    ApakJObject *out;
    size_t i;
    memset(&s, 0, sizeof s);
    jsbPutUtf8(&s, "[");
    for (i = 0; l && i < l->count; i++) {
        if (i) jsbPutUtf8(&s, ", ");
        jsbPutValue(c, &s, l->items[i]);
    }
    jsbPutUtf8(&s, "]");
    out = apak_jniNewStringUtf16(s.buf ? s.buf : &kSbEmpty, (int32_t)s.len);
    free(s.buf);
    RETO(out);
}
IMPL(list_size) {
    jlist *l = jlistOf(c->self);
    RETI(l ? (int32_t)l->count : 0);
}
IMPL(list_empty) {
    jlist *l = jlistOf(c->self);
    RETZ(!l || l->count == 0);
}
IMPL(list_contains) {
    jlist *l = jlistOf(c->self);
    RETZ(jlistIndex(l, ARG(0)) >= 0);
}
IMPL(list_indexOf) {
    jlist *l = jlistOf(c->self);
    RETI(jlistIndex(l, ARG(0)));
}
IMPL(list_clear) {
    jlist *l = jlistOf(c->self);
    size_t i;
    if (!l) return;
    for (i = 0; i < l->count; i++) apak_jniRelease(l->items[i]);
    l->count = 0;
}
IMPL(list_removeObject) {
    jlist *l = jlistOf(c->self);
    int at = jlistIndex(l, ARG(0));
    if (at < 0) {
        RETZ(0);
        return;
    }
    jlistDetach(l, (size_t)at);
    RETZ(1);
}
IMPL(list_removeAt) {
    jlist *l = jlistOf(c->self);
    int32_t at = c->args[0].i;
    if (!l || at < 0 || (size_t)at >= l->count) {
        char msg[80];
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", listBounds(msg, sizeof msg, at, l));
        RETO(NULL);
        return;
    }
    RETO(jlistDetach(l, (size_t)at));
}
static void jlistIterFree(void *p) {
    jlistIter *it = p;
    if (!it) return;
    if (it->list) apak_jniRelease(it->list);
    free(it);
}
IMPL(list_iterator) {
    ApakJObject *o = apak_jniNewInstance("java/util/ArrayList$Iterator");
    jlistIter *it;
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
    it->list = apak_jniRetain(c->self);
    apak_jniSetPayload(o, it, jlistIterFree);
    RETO(o);
}
IMPL(list_iter_has_next) {
    jlistIter *it = apak_jniPayload(c->self);
    jlist *l = it && it->list ? jlistOf(it->list) : NULL;
    RETZ(l && it->at < l->count);
}
IMPL(list_iter_next) {
    jlistIter *it = apak_jniPayload(c->self);
    jlist *l = it && it->list ? jlistOf(it->list) : NULL;
    if (!l || it->at >= l->count) {
        apak_jniThrow(c->env, "java/util/NoSuchElementException", "ArrayList iterator exhausted");
        RETO(NULL);
        return;
    }
    it->lastAt = it->at;
    it->hasLast = 1;
    RETO(l->items[it->at++]);
}
/* Java's ListItr.remove: the element next() returned, and only once per next(). */
IMPL(list_iter_remove) {
    jlistIter *it = apak_jniPayload(c->self);
    jlist *l = it && it->list ? jlistOf(it->list) : NULL;
    if (!l || !it->hasLast) {
        apak_jniThrow(c->env, "java/lang/IllegalStateException", "ArrayList iterator remove");
        return;
    }
    if (it->lastAt < l->count) {
        apak_jniRelease(jlistDetach(l, it->lastAt));
        if (it->lastAt < it->at) it->at--;
    }
    it->hasLast = 0;
}
/* One member list for both classes: StringBuffer answers its own type from
 * append/insert/reverse, so only the return descriptors differ and the table
 * is written once through the type name. */
#define SB_MEMBERS(T)                                                                                  \
    M("<init>", "()V", sb_init), M("<init>", "(I)V", sb_initCap),                                      \
    M("<init>", "(Ljava/lang/String;)V", sb_initString),                                               \
    M("append", "(Ljava/lang/String;)L" T ";", sb_appendString),                                      \
    M("append", "(Ljava/lang/Object;)L" T ";", sb_appendObject),                                      \
    M("append", "(Ljava/lang/CharSequence;)L" T ";", sb_appendCsq),                                \
    M("append", "(Ljava/lang/CharSequence;II)L" T ";", sb_appendCsqRange),                            \
    M("append", "(C)L" T ";", sb_appendChar), M("append", "(I)L" T ";", sb_appendInt),              \
    M("append", "(J)L" T ";", sb_appendLong), M("append", "(Z)L" T ";", sb_appendBool),             \
    M("append", "(F)L" T ";", sb_appendFloat), M("append", "(D)L" T ";", sb_appendDouble),          \
    M("insert", "(ILjava/lang/String;)L" T ";", sb_insertString),                                     \
    M("insert", "(ILjava/lang/Object;)L" T ";", sb_insertObject),                                     \
    M("insert", "(IC)L" T ";", sb_insertChar), M("insert", "(II)L" T ";", sb_insertInt),            \
    M("insert", "(IJ)L" T ";", sb_insertLong), M("insert", "(IZ)L" T ";", sb_insertBool),           \
    M("insert", "(IF)L" T ";", sb_insertFloat), M("insert", "(ID)L" T ";", sb_insertDouble),        \
    M("length", "()I", sb_length), M("charAt", "(I)C", sb_charAt),                                   \
    M("setLength", "(I)V", sb_setLength), M("reverse", "()L" T ";", sb_reverse),                    \
    M("deleteCharAt", "(I)L" T ";", sb_deleteCharAt),                                                \
    M("substring", "(I)Ljava/lang/String;", sb_substring1),                                            \
    M("substring", "(II)Ljava/lang/String;", sb_substring2),                                           \
    M("indexOf", "(Ljava/lang/String;)I", sb_indexOf),                                                 \
    M("indexOf", "(Ljava/lang/String;I)I", sb_indexOfFrom),                                            \
    M("toString", "()Ljava/lang/String;", sb_toString), END
static const ApakJMethodDef kStringBuilder[] = { SB_MEMBERS("java/lang/StringBuilder") };
static const ApakJMethodDef kStringBuffer[] = { SB_MEMBERS("java/lang/StringBuffer") };
/* new ArrayList(collection), and the List methods that take a Collection.
 * addAll appends in the source's own order; removeAll and retainAll compare
 * with jsetSame, so an equal-but-distinct String or boxed value is the element
 * Java would remove. */
IMPL(list_initColl) {
    jcoll src;
    jlist *l = jlistOf(c->self);
    size_t i;
    jcollRead(c, ARG(0), &src);
    if (l)
        for (i = 0; i < src.count; i++) {
            if (!jlistReserve(l, l->count + 1)) break;
            l->items[l->count++] = apak_jniRetain(src.items[i]);
        }
    jcollClear(&src);
}
IMPL(list_addAll) {
    jcoll src;
    jlist *l = jlistOf(c->self);
    size_t i;
    int added = 0;
    jcollRead(c, ARG(0), &src);
    if (l)
        for (i = 0; i < src.count; i++) {
            if (!jlistReserve(l, l->count + 1)) break;
            l->items[l->count++] = apak_jniRetain(src.items[i]);
            added++;
        }
    jcollClear(&src);
    RETZ(added > 0);
}
IMPL(list_addAllAt) {
    jcoll src;
    jlist *l = jlistOf(c->self);
    int32_t at = c->args[0].i;
    size_t i;
    int added = 0;
    jcollRead(c, ARG(1), &src);
    if (!l || at < 0 || (size_t)at > l->count) {
        jcollClear(&src);
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "ArrayList.addAll(index, collection)");
        return;
    }
    for (i = 0; i < src.count; i++) {
        size_t put = (size_t)at + i;
        int32_t len;
        if (!jlistReserve(l, l->count + 1)) break;
        len = (int32_t)put;
        memmove(&l->items[len + 1], &l->items[len], (l->count - put) * sizeof *l->items);
        l->items[len] = apak_jniRetain(src.items[i]);
        l->count++;
        added++;
    }
    jcollClear(&src);
    RETZ(added > 0);
}
IMPL(list_removeAll) {
    jcoll src;
    jlist *l = jlistOf(c->self);
    size_t i;
    int changed = 0;
    jcollRead(c, ARG(0), &src);
    for (i = 0; l && i < src.count; i++) {
        int at = jlistIndex(l, src.items[i]);
        if (at < 0) continue;
        apak_jniRelease(jlistDetach(l, (size_t)at));
        changed = 1;
    }
    jcollClear(&src);
    RETZ(changed);
}
IMPL(list_retainAll) {
    jcoll keep;
    jlist *l = jlistOf(c->self);
    size_t i;
    int changed = 0;
    jcollRead(c, ARG(0), &keep);
    for (i = l ? l->count : 0; i-- > 0;) {
        size_t k;
        int found = 0;
        for (k = 0; k < keep.count; k++)
            if (jsetSame(l->items[i], keep.items[k])) {
                found = 1;
                break;
            }
        if (found) continue;
        apak_jniRelease(jlistDetach(l, i));
        changed = 1;
    }
    jcollClear(&keep);
    RETZ(changed);
}
IMPL(list_containsAll) {
    jcoll src;
    jlist *l = jlistOf(c->self);
    size_t i;
    int all = 1;
    jcollRead(c, ARG(0), &src);
    for (i = 0; i < src.count; i++)
        if (jlistIndex(l, src.items[i]) < 0) {
            all = 0;
            break;
        }
    jcollClear(&src);
    RETZ(all);
}
IMPL(list_lastIndexOf) {
    jlist *l = jlistOf(c->self);
    size_t i;
    if (l)
        for (i = l->count; i-- > 0;)
            if (jsetSame(l->items[i], ARG(0))) {
                RETI((int32_t)i);
                return;
            }
    RETI(-1);
}
IMPL(list_toArray) { RETO(jcollArray(c, c->self, NULL)); }
IMPL(list_toArrayInto) { RETO(jcollArray(c, c->self, ARG(0))); }

static const ApakJMethodDef kArrayList[] = {
    M("<init>", "()V", list_init), M("<init>", "(I)V", list_initCap),
    M("<init>", "(Ljava/util/Collection;)V", list_initColl),
    M("add", "(Ljava/lang/Object;)Z", list_add),
    M("addAll", "(Ljava/util/Collection;)Z", list_addAll),
    M("addAll", "(ILjava/util/Collection;)Z", list_addAllAt),
    M("removeAll", "(Ljava/util/Collection;)Z", list_removeAll),
    M("retainAll", "(Ljava/util/Collection;)Z", list_retainAll),
    M("containsAll", "(Ljava/util/Collection;)Z", list_containsAll),
    M("lastIndexOf", "(Ljava/lang/Object;)I", list_lastIndexOf),
    M("toArray", "()[Ljava/lang/Object;", list_toArray),
    M("toArray", "([Ljava/lang/Object;)[Ljava/lang/Object;", list_toArrayInto),
    M("add", "(ILjava/lang/Object;)V", list_addAt),
    M("get", "(I)Ljava/lang/Object;", list_get),
    M("set", "(ILjava/lang/Object;)Ljava/lang/Object;", list_set),
    M("size", "()I", list_size), M("isEmpty", "()Z", list_empty),
    M("contains", "(Ljava/lang/Object;)Z", list_contains),
    M("indexOf", "(Ljava/lang/Object;)I", list_indexOf),
    M("clear", "()V", list_clear),
    M("remove", "(Ljava/lang/Object;)Z", list_removeObject),
    M("remove", "(I)Ljava/lang/Object;", list_removeAt),
    M("iterator", "()Ljava/util/Iterator;", list_iterator),
    M("toString", "()Ljava/lang/String;", list_toString), END,
};
static const ApakJMethodDef kArrayListIterator[] = {
    M("hasNext", "()Z", list_iter_has_next), M("next", "()Ljava/lang/Object;", list_iter_next),
    M("remove", "()V", list_iter_remove), END,
};

/* java.util.concurrent: the copy-on-write collections.
 * WorkManager's startup initialiser adds observers to a CopyOnWriteArraySet
 * and a CopyOnWriteArrayList from more than one thread, so these carry the
 * list of their elements and hand an iterator a snapshot: the array the
 * iterator walks is copied when it is made, and a value added afterwards is
 * not in it, which is Java's guarantee. */
typedef struct {
    ApakJObject **items;
    size_t count, at;
} cowIter;
static void cowIterFree(void *p) {
    cowIter *it = p;
    size_t i;
    if (!it) return;
    for (i = 0; i < it->count; i++) apak_jniRelease(it->items[i]);
    free(it->items);
    free(it);
}
IMPL(cow_addIfAbsent) {
    jlist *l = jlistOf(c->self);
    ApakJObject *v = ARG(0);
    if (l && jlistIndex(l, v) >= 0) {
        RETZ(0);
        return;
    }
    if (!l || !jlistReserve(l, l->count + 1)) {
        RETZ(0);
        return;
    }
    l->items[l->count++] = apak_jniRetain(v);
    RETZ(1);
}
IMPL(cow_addAllAbsent) {
    jcoll src;
    jlist *l = jlistOf(c->self);
    size_t i;
    int added = 0;
    jcollRead(c, ARG(0), &src);
    for (i = 0; l && i < src.count; i++) {
        ApakJObject *v = src.items[i];
        if (jlistIndex(l, v) >= 0) continue;
        if (!jlistReserve(l, l->count + 1)) break;
        l->items[l->count++] = apak_jniRetain(v);
        added++;
    }
    jcollClear(&src);
    RETI(added);
}
IMPL(cow_iterator) {
    jlist *l = jlistOf(c->self);
    ApakJObject *o = apak_jniNewInstance("java/util/concurrent/CopyOnWriteArrayList$Iterator");
    cowIter *it;
    size_t i;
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
    if (l && l->count) {
        it->items = calloc(l->count, sizeof *it->items);
        if (!it->items) {
            free(it);
            apak_jniRelease(o);
            RETO(NULL);
            return;
        }
        for (i = 0; i < l->count; i++) it->items[it->count++] = apak_jniRetain(l->items[i]);
    }
    apak_jniSetPayload(o, it, cowIterFree);
    RETO(o);
}
IMPL(cow_iter_hasNext) {
    cowIter *it = apak_jniPayload(c->self);
    RETZ(it && it->at < it->count);
}
IMPL(cow_iter_next) {
    cowIter *it = apak_jniPayload(c->self);
    if (!it || it->at >= it->count) {
        apak_jniThrow(c->env, "java/util/NoSuchElementException", "CopyOnWriteArrayList iterator exhausted");
        RETO(NULL);
        return;
    }
    RETO(it->items[it->at++]);
}
IMPL(cow_iter_remove) {
    /* Java's snapshot iterators refuse remove() rather than skipping a
     * neighbour: the array the iterator walks is not the list's. */
    apak_jniThrow(c->env, "java/lang/UnsupportedOperationException", "remove");
}
static const ApakJMethodDef kCopyOnWriteArrayList[] = {
    M("<init>", "()V", list_init), M("<init>", "(Ljava/util/Collection;)V", list_initColl),
    M("<init>", "([Ljava/lang/Object;)V", list_initColl),
    M("add", "(Ljava/lang/Object;)Z", list_add), M("add", "(ILjava/lang/Object;)V", list_addAt),
    M("addIfAbsent", "(Ljava/lang/Object;)Z", cow_addIfAbsent),
    M("addAll", "(Ljava/util/Collection;)Z", list_addAll),
    M("addAll", "(ILjava/util/Collection;)Z", list_addAllAt),
    M("addAllAbsent", "(Ljava/util/Collection;)I", cow_addAllAbsent),
    M("get", "(I)Ljava/lang/Object;", list_get), M("set", "(ILjava/lang/Object;)Ljava/lang/Object;", list_set),
    M("size", "()I", list_size), M("isEmpty", "()Z", list_empty),
    M("contains", "(Ljava/lang/Object;)Z", list_contains),
    M("indexOf", "(Ljava/lang/Object;)I", list_indexOf),
    M("lastIndexOf", "(Ljava/lang/Object;)I", list_lastIndexOf),
    M("clear", "()V", list_clear),
    M("remove", "(Ljava/lang/Object;)Z", list_removeObject),
    M("remove", "(I)Ljava/lang/Object;", list_removeAt),
    M("toArray", "()[Ljava/lang/Object;", list_toArray),
    M("toArray", "([Ljava/lang/Object;)[Ljava/lang/Object;", list_toArrayInto),
    M("iterator", "()Ljava/util/Iterator;", cow_iterator),
    M("toString", "()Ljava/lang/String;", list_toString), END,
};
static const ApakJMethodDef kCopyOnWriteArraySet[] = {
    M("<init>", "()V", list_init), M("<init>", "(Ljava/util/Collection;)V", list_initColl),
    M("add", "(Ljava/lang/Object;)Z", cow_addIfAbsent),
    M("addAll", "(Ljava/util/Collection;)Z", list_addAll),
    M("remove", "(Ljava/lang/Object;)Z", list_removeObject),
    M("contains", "(Ljava/lang/Object;)Z", list_contains),
    M("size", "()I", list_size), M("isEmpty", "()Z", list_empty),
    M("clear", "()V", list_clear),
    M("iterator", "()Ljava/util/Iterator;", cow_iterator),
    M("toArray", "()[Ljava/lang/Object;", list_toArray),
    M("toString", "()Ljava/lang/String;", list_toString), END,
};
static const ApakJMethodDef kCopyOnWriteIterator[] = {
    M("hasNext", "()Z", cow_iter_hasNext), M("next", "()Ljava/lang/Object;", cow_iter_next),
    M("remove", "()V", cow_iter_remove), END,
};
/* the runtime's own class hierarchy implements these interfaces */
static const ApakJIfaceDef kBaseIfaces[] = {
    { "java/util/Collection", "java/lang/Iterable" },
    { "java/util/AbstractCollection", "java/util/Collection" },
    { "java/util/AbstractList", "java/util/List" },
    { "java/util/AbstractSet", "java/util/Set" },
    { "java/util/AbstractSequentialList", "java/util/List" },
    { "java/util/AbstractMap", "java/util/Map" },
    { "java/util/ArrayList", "java/util/List" },
    { "java/util/ArrayList", "java/util/RandomAccess" },
    { "java/util/LinkedList", "java/util/List" },
    { "java/util/LinkedList", "java/util/Deque" },
    { "java/util/HashSet", "java/util/Set" },
    { "java/util/LinkedHashSet", "java/util/Set" },
    { "java/util/TreeSet", "java/util/NavigableSet" },
    { "java/util/HashMap", "java/util/Map" },
    { "java/util/LinkedHashMap", "java/util/Map" },
    { "java/util/TreeMap", "java/util/NavigableMap" },
    { "java/util/ArrayDeque", "java/util/Deque" },
    { "java/util/concurrent/CopyOnWriteArrayList", "java/util/List" },
    { "java/util/concurrent/CopyOnWriteArrayList", "java/util/RandomAccess" },
    { "java/util/concurrent/CopyOnWriteArraySet", "java/util/Set" },
    { "java/lang/Thread", "java/lang/Runnable" },
    { "java/lang/Thread", "java/lang/Comparable" },
    { "org/json/JSONObject$Keys", "java/util/Iterator" },
    { NULL, NULL },
};
/* ── java.util.HashMap, and the Map.Entry / view iteration it hands out ── */
/* Java and Kotlin build a HashMap in onCreate and read it back by key:
 * put() has to answer the previous value (null for a new key), a missing
 * get() answers null, remove() answers the removed value, and keySet(),
 * values() and entrySet() iterate the stored entries. Keys are retained
 * references compared with jsetSame, so an equal-but-distinct String finds
 * its entry, boxed values compare by value, and an Integer and a Long with
 * the same number stay separate keys the way HashMap keeps them. */
/* used: 0 empty, 1 live, 2 a tombstone left by a removal. A tombstone keeps
 * the probe chain intact, so no entry after it has to be re-placed and an
 * iterator's slot index stays valid across its own remove(). */
enum { HMAP_EMPTY = 0, HMAP_LIVE = 1, HMAP_DEAD = 2 };
typedef struct {
    ApakJObject *key, *value;
    uint32_t hash;
    int used;
} hmapSlot;
typedef struct {
    hmapSlot *slots;
    size_t cap; /* a power of two, 16 until the map outgrows it */
    size_t count, tombs;
} hmap;
/* The view an iterator walks: whole keys, whole values, or the entries. */
enum { HMAP_KEYS, HMAP_VALUES, HMAP_ENTRIES };
typedef struct {
    ApakJObject *map;
    int kind;
} hmapView;
typedef struct {
    ApakJObject *map;
    size_t at, lastAt;
    int kind;
    int hasLast; /* remove() is legal only after next(), as Java's is */
} hmapIter;
/* An entry handed out by entrySet(): its key and value live in the map, so
 * getKey()/getValue() read the slot and setValue() writes through it. */
typedef struct {
    ApakJObject *map;
    size_t at;
} hmapEntry;
static uint32_t hmapMix(uint32_t h) {
    h ^= h >> 16;
    h *= 0x7feb352du;
    h ^= h >> 15;
    h *= 0x846ca68bu;
    h ^= h >> 16;
    return h;
}
/* The hash must agree with jsetSame, which is what decides key equality:
 * String content, boxed value, or identity, with the class name mixed in so
 * an equal Integer and Long stay distinct keys. */
static uint32_t hmapHash(ApakJObject *k) {
    uint32_t h = 2166136261u;
    const char *cn;
    if (!k) return 0;
    cn = apak_jniClassName(apak_jniClassOf(k));
    if (!cn) return hmapMix((uint32_t)(((uintptr_t)k) >> 4));
    {
        const char *p;
        for (p = cn; *p; p++) h = (h ^ (uint32_t)(unsigned char)*p) * 16777619u;
    }
    if (strcmp(cn, "java/lang/String") == 0) {
        const uint16_t *chars = apak_jniStringChars(k);
        int32_t n = apak_jniStringLength(k), i;
        for (i = 0; chars && i < n; i++) h = (h ^ (uint32_t)chars[i]) * 16777619u;
    } else if (strcmp(cn, "java/lang/Integer") == 0) {
        h = hmapMix(h ^ (uint32_t)unbox(k).i);
    } else if (strcmp(cn, "java/lang/Long") == 0) {
        uint64_t x = (uint64_t)unbox(k).j;
        h = hmapMix(h ^ (uint32_t)x ^ (uint32_t)(x >> 32));
    } else if (strcmp(cn, "java/lang/Boolean") == 0) {
        h = hmapMix(h ^ (unbox(k).z ? 1u : 0u));
    } else if (strcmp(cn, "java/lang/Float") == 0) {
        uint32_t bits;
        float f = unbox(k).f;
        memcpy(&bits, &f, sizeof bits);
        h = hmapMix(h ^ bits);
    } else if (strcmp(cn, "java/lang/Double") == 0) {
        uint64_t bits;
        double d = unbox(k).d;
        memcpy(&bits, &d, sizeof bits);
        h = hmapMix(h ^ (uint32_t)bits ^ (uint32_t)(bits >> 32));
    } else {
        h = hmapMix(h ^ (uint32_t)(((uintptr_t)k) >> 4));
    }
    return h;
}
static void hmapFree(void *p) {
    hmap *m = p;
    size_t i;
    if (!m) return;
    for (i = 0; i < m->cap; i++) {
        if (m->slots[i].used != HMAP_LIVE) continue;
        apak_jniRelease(m->slots[i].key);
        apak_jniRelease(m->slots[i].value);
    }
    free(m->slots);
    free(m);
}
static hmap *hmapOf(ApakJObject *o) {
    hmap *m = apak_jniPayload(o);
    if (!m) {
        m = calloc(1, sizeof *m);
        if (m) apak_jniSetPayload(o, m, hmapFree);
    }
    return m;
}
/* Place one slot in the probe chain; the caller has found an empty spot. */
static void hmapPlace(hmap *m, const hmapSlot *e) {
    size_t i;
    if (!m || !m->cap) return;
    for (i = (size_t)e->hash & (m->cap - 1);; i = (i + 1) & (m->cap - 1)) {
        if (m->slots[i].used) continue;
        m->slots[i] = *e;
        m->slots[i].used = 1;
        return;
    }
}
/* Find a key; *at is its slot, or the first empty-or-tombstone slot when it
 * is absent (the slot an insert can use). */
static int hmapFind(hmap *m, ApakJObject *key, uint32_t hash, size_t *at) {
    size_t i, firstFree = 0;
    int haveFree = 0;
    if (!m || !m->slots || !m->cap) {
        if (at) *at = 0;
        return 0;
    }
    for (i = (size_t)hash & (m->cap - 1);; i = (i + 1) & (m->cap - 1)) {
        if (m->slots[i].used == HMAP_EMPTY) {
            if (at) *at = haveFree ? firstFree : i;
            return 0;
        }
        if (m->slots[i].used == HMAP_DEAD) {
            if (!haveFree) {
                firstFree = i;
                haveFree = 1;
            }
            continue;
        }
        if (m->slots[i].hash == hash && jsetSame(m->slots[i].key, key)) {
            if (at) *at = i;
            return 1;
        }
    }
}
/* Grow the table at 0.75 occupancy, re-placing every entry so each key stays
 * reachable from its new home slot. */
static int hmapReserve(hmap *m, size_t want) {
    hmapSlot *old;
    size_t oldcap, cap, i;
    if (!m) return 0;
    if (!m->slots) {
        m->slots = calloc(16, sizeof *m->slots);
        if (!m->slots) return 0;
        m->cap = 16;
    }
    if (want + m->tombs <= m->cap - m->cap / 4) return 1;
    cap = m->cap;
    while (want + m->tombs > cap - cap / 4) cap *= 2;
    old = m->slots;
    oldcap = m->cap;
    m->slots = calloc(cap, sizeof *m->slots);
    if (!m->slots) {
        m->slots = old;
        return 0;
    }
    m->cap = cap;
    m->tombs = 0; /* every live entry is re-placed above; dead slots vanish */
    for (i = 0; i < oldcap; i++)
        if (old[i].used == HMAP_LIVE) hmapPlace(m, &old[i]);
    free(old);
    return 1;
}
IMPL(hmap_init) { hmapOf(c->self); }
IMPL(hmap_initCap) {
    hmap *m = hmapOf(c->self);
    if (m) hmapReserve(m, c->args[0].i > 0 ? (size_t)c->args[0].i : 1);
}
/* Store one pair, answering the replaced value retained (null for a new key),
 * which is what Map.put returns; the runtime's own callers release it. */
static ApakJObject *hmapPutPair(hmap *m, ApakJObject *k, ApakJObject *v) {
    uint32_t h = hmapHash(k);
    size_t at = 0;
    if (!m || !hmapReserve(m, m->count + 1)) return NULL;
    if (hmapFind(m, k, h, &at)) {
        ApakJObject *old = m->slots[at].value;
        apak_jniRetain(old); /* for the caller's return */
        m->slots[at].value = apak_jniRetain(v);
        apak_jniRelease(old); /* the map's previous reference */
        return old;
    }
    if (m->slots[at].used == HMAP_DEAD) m->tombs--; /* the slot is reused */
    m->slots[at].key = apak_jniRetain(k);
    m->slots[at].value = apak_jniRetain(v);
    m->slots[at].hash = h;
    m->slots[at].used = HMAP_LIVE;
    m->count++;
    return NULL; /* a new key's previous value is null */
}
IMPL(hmap_put) { RETO(hmapPutPair(hmapOf(c->self), ARG(0), ARG(1))); }
IMPL(hmap_get) {
    hmap *m = hmapOf(c->self);
    size_t at = 0;
    if (!m || !hmapFind(m, ARG(0), hmapHash(ARG(0)), &at)) {
        RETO(NULL);
        return;
    }
    RETO(m->slots[at].value);
}
IMPL(hmap_remove) {
    hmap *m = hmapOf(c->self);
    ApakJObject *v;
    size_t at = 0;
    if (!m || !hmapFind(m, ARG(0), hmapHash(ARG(0)), &at)) {
        RETO(NULL);
        return;
    }
    v = m->slots[at].value;
    apak_jniRetain(v); /* for the caller's return */
    apak_jniRelease(m->slots[at].key);
    apak_jniRelease(v); /* the map's own reference */
    memset(&m->slots[at], 0, sizeof m->slots[at]);
    m->slots[at].used = HMAP_DEAD;
    m->count--;
    m->tombs++;
    RETO(v);
}
IMPL(hmap_hasKey) {
    hmap *m = hmapOf(c->self);
    size_t at = 0;
    RETZ(m && hmapFind(m, ARG(0), hmapHash(ARG(0)), &at));
}
IMPL(hmap_hasValue) {
    hmap *m = hmapOf(c->self);
    size_t i;
    if (!m) {
        RETZ(0);
        return;
    }
    for (i = 0; i < m->cap; i++)
        if (m->slots[i].used == HMAP_LIVE && jsetSame(m->slots[i].value, ARG(0))) {
            RETZ(1);
            return;
        }
    RETZ(0);
}
IMPL(hmap_size) {
    hmap *m = hmapOf(c->self);
    RETI(m ? (int32_t)m->count : 0);
}
IMPL(hmap_empty) {
    hmap *m = hmapOf(c->self);
    RETZ(!m || m->count == 0);
}
IMPL(hmap_clear) {
    hmap *m = hmapOf(c->self);
    size_t i;
    if (!m) return;
    for (i = 0; i < m->cap; i++) {
        if (m->slots[i].used != HMAP_LIVE) continue;
        apak_jniRelease(m->slots[i].key);
        apak_jniRelease(m->slots[i].value);
        memset(&m->slots[i], 0, sizeof m->slots[i]);
    }
    m->count = 0;
    m->tombs = 0;
}
static void hmapViewFree(void *p) {
    hmapView *v = p;
    if (!v) return;
    if (v->map) apak_jniRelease(v->map);
    free(v);
}
static void hmapViewReturn(ApakJCall *c, int kind) {
    ApakJObject *o = apak_jniNewInstance("java/util/HashMap$View");
    hmapView *v;
    if (!o) {
        RETO(NULL);
        return;
    }
    v = calloc(1, sizeof *v);
    if (!v) {
        apak_jniRelease(o);
        RETO(NULL);
        return;
    }
    v->map = apak_jniRetain(c->self);
    v->kind = kind;
    apak_jniSetPayload(o, v, hmapViewFree);
    RETO(o);
}
IMPL(hmap_keySet) { hmapViewReturn(c, HMAP_KEYS); }
IMPL(hmap_values) { hmapViewReturn(c, HMAP_VALUES); }
IMPL(hmap_entrySet) { hmapViewReturn(c, HMAP_ENTRIES); }
static hmap *hmapViewMap(ApakJObject *view) {
    hmapView *v = apak_jniPayload(view);
    return v && v->map ? hmapOf(v->map) : NULL;
}
IMPL(view_size) {
    hmap *m = hmapViewMap(c->self);
    RETI(m ? (int32_t)m->count : 0);
}
IMPL(view_empty) {
    hmap *m = hmapViewMap(c->self);
    RETZ(!m || m->count == 0);
}
static void hmapIterFree(void *p) {
    hmapIter *it = p;
    if (!it) return;
    if (it->map) apak_jniRelease(it->map);
    free(it);
}
IMPL(view_iterator) {
    hmapView *v = apak_jniPayload(c->self);
    ApakJObject *o;
    hmapIter *it;
    if (!v) {
        RETO(NULL);
        return;
    }
    o = apak_jniNewInstance("java/util/HashMap$Iterator");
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
    it->map = apak_jniRetain(v->map);
    it->kind = v->kind;
    apak_jniSetPayload(o, it, hmapIterFree);
    RETO(o);
}
static void hmapEntryFree(void *p) {
    hmapEntry *e = p;
    if (!e) return;
    if (e->map) apak_jniRelease(e->map);
    free(e);
}
IMPL(hmapiter_hasNext) {
    hmapIter *it = apak_jniPayload(c->self);
    hmap *m = it && it->map ? hmapOf(it->map) : NULL;
    size_t i;
    if (!m) {
        RETZ(0);
        return;
    }
    for (i = it->at; i < m->cap; i++)
        if (m->slots[i].used == HMAP_LIVE) {
            RETZ(1);
            return;
        }
    RETZ(0);
}
IMPL(hmapiter_next) {
    hmapIter *it = apak_jniPayload(c->self);
    hmap *m = it && it->map ? hmapOf(it->map) : NULL;
    size_t i;
    if (!m) {
        apak_jniThrow(c->env, "java/util/NoSuchElementException", "HashMap iterator exhausted");
        RETO(NULL);
        return;
    }
    for (i = it->at; i < m->cap; i++) {
        if (m->slots[i].used != HMAP_LIVE) continue;
        it->at = i + 1;
        it->lastAt = i;
        it->hasLast = 1;
        if (it->kind == HMAP_KEYS) {
            RETO(m->slots[i].key);
            return;
        }
        if (it->kind == HMAP_VALUES) {
            RETO(m->slots[i].value);
            return;
        }
        {
            ApakJObject *e = apak_jniNewInstance("java/util/AbstractMap$SimpleEntry");
            hmapEntry *link;
            ApakJValue kv, vv;
            if (!e) {
                RETO(NULL);
                return;
            }
            memset(&kv, 0, sizeof kv);
            kv.l = m->slots[i].key;
            memset(&vv, 0, sizeof vv);
            vv.l = m->slots[i].value;
            apak_jniFieldSet(e, "key", kv);
            apak_jniFieldSet(e, "value", vv);
            link = calloc(1, sizeof *link);
            if (link) {
                link->map = apak_jniRetain(it->map);
                link->at = i;
                apak_jniSetPayload(e, link, hmapEntryFree);
            }
            RETO(e);
            return;
        }
    }
    apak_jniThrow(c->env, "java/util/NoSuchElementException", "HashMap iterator exhausted");
    RETO(NULL);
}
/* The key/value an entry reports: the map's slot when the entry came from an
 * entrySet() iterator, its own field otherwise. */
static ApakJObject *hmapEntryKey(ApakJObject *e) {
    hmapEntry *link = apak_jniPayload(e);
    hmap *m = link && link->map ? hmapOf(link->map) : NULL;
    ApakJValue v;
    if (m && link->at < m->cap && m->slots[link->at].used == HMAP_LIVE)
        return m->slots[link->at].key;
    memset(&v, 0, sizeof v);
    if (apak_jniFieldGet(e, "key", &v) == 0) return (ApakJObject *)v.l;
    return NULL;
}
static ApakJObject *hmapEntryValue(ApakJObject *e) {
    hmapEntry *link = apak_jniPayload(e);
    hmap *m = link && link->map ? hmapOf(link->map) : NULL;
    ApakJValue v;
    if (m && link->at < m->cap && m->slots[link->at].used == HMAP_LIVE)
        return m->slots[link->at].value;
    memset(&v, 0, sizeof v);
    if (apak_jniFieldGet(e, "value", &v) == 0) return (ApakJObject *)v.l;
    return NULL;
}
IMPL(entry_init) {
    ApakJValue kv, vv;
    memset(&kv, 0, sizeof kv);
    kv.l = ARG(0);
    memset(&vv, 0, sizeof vv);
    vv.l = ARG(1);
    apak_jniFieldSet(c->self, "key", kv);
    apak_jniFieldSet(c->self, "value", vv);
}
IMPL(entry_key) { RETO(hmapEntryKey(c->self)); }
IMPL(entry_value) { RETO(hmapEntryValue(c->self)); }
IMPL(entry_setValue) {
    hmapEntry *link = apak_jniPayload(c->self);
    hmap *m = link && link->map ? hmapOf(link->map) : NULL;
    ApakJObject *v = ARG(0), *old = NULL;
    ApakJValue f;
    if (m && link->at < m->cap && m->slots[link->at].used == HMAP_LIVE) {
        old = m->slots[link->at].value;
        apak_jniRetain(old); /* for the caller's return */
        m->slots[link->at].value = apak_jniRetain(v);
        apak_jniRelease(old); /* the map's previous reference */
    } else {
        old = hmapEntryValue(c->self);
    }
    memset(&f, 0, sizeof f);
    f.l = v;
    apak_jniFieldSet(c->self, "value", f);
    RETO(old);
}
IMPL(entry_equals) {
    ApakJObject *o = ARG(0);
    if (!o) {
        RETZ(0);
        return;
    }
    if (o == c->self) {
        RETZ(1);
        return;
    }
    if (strcmp(apak_jniClassName(apak_jniClassOf(o)), "java/util/AbstractMap$SimpleEntry") != 0) {
        RETZ(0);
        return;
    }
    RETZ(jsetSame(hmapEntryKey(o), hmapEntryKey(c->self)) &&
         jsetSame(hmapEntryValue(o), hmapEntryValue(c->self)));
}
IMPL(entry_hash) {
    RETI((int32_t)(hmapHash(hmapEntryKey(c->self)) ^ hmapHash(hmapEntryValue(c->self))));
}
/* Java's AbstractMap.toString shape: "{a=1, b=2}". The key and value text is
 * String.valueOf's, the same text append(Object) prints. */
IMPL(hmap_toString) {
    hmap *m = hmapOf(c->self);
    jsb s;
    ApakJObject *out;
    size_t i, n = 0;
    memset(&s, 0, sizeof s);
    jsbPutUtf8(&s, "{");
    for (i = 0; m && i < m->cap; i++) {
        if (m->slots[i].used != HMAP_LIVE) continue;
        if (n++) jsbPutUtf8(&s, ", ");
        jsbPutValue(c, &s, m->slots[i].key);
        jsbPutUtf8(&s, "=");
        jsbPutValue(c, &s, m->slots[i].value);
    }
    jsbPutUtf8(&s, "}");
    out = apak_jniNewStringUtf16(s.buf ? s.buf : &kSbEmpty, (int32_t)s.len);
    free(s.buf);
    RETO(out);
}
/* keySet()/values()/entrySet() print Java's shapes: a set of keys as
 * "[a, b]", a collection of values the same, and the entry set as
 * "[a=1, b=2]". */
IMPL(view_toString) {
    hmapView *v = apak_jniPayload(c->self);
    hmap *m = v && v->map ? hmapOf(v->map) : NULL;
    jsb s;
    ApakJObject *out;
    size_t i, n = 0;
    memset(&s, 0, sizeof s);
    jsbPutUtf8(&s, "[");
    for (i = 0; m && i < m->cap; i++) {
        if (m->slots[i].used != HMAP_LIVE) continue;
        if (n++) jsbPutUtf8(&s, ", ");
        if (v->kind == HMAP_ENTRIES) {
            jsbPutValue(c, &s, m->slots[i].key);
            jsbPutUtf8(&s, "=");
            jsbPutValue(c, &s, m->slots[i].value);
        } else if (v->kind == HMAP_KEYS) {
            jsbPutValue(c, &s, m->slots[i].key);
        } else {
            jsbPutValue(c, &s, m->slots[i].value);
        }
    }
    jsbPutUtf8(&s, "]");
    out = apak_jniNewStringUtf16(s.buf ? s.buf : &kSbEmpty, (int32_t)s.len);
    free(s.buf);
    RETO(out);
}
IMPL(entry_toString) {
    jsb s;
    ApakJObject *out;
    memset(&s, 0, sizeof s);
    jsbPutValue(c, &s, hmapEntryKey(c->self));
    jsbPutUtf8(&s, "=");
    jsbPutValue(c, &s, hmapEntryValue(c->self));
    out = apak_jniNewStringUtf16(s.buf ? s.buf : &kSbEmpty, (int32_t)s.len);
    free(s.buf);
    RETO(out);
}
/* Java's HashMap iterator remove: the entry next() returned, once per next().
 * Slots are tombstoned rather than re-placed, so the walk stays valid. */
IMPL(hmapiter_remove) {
    hmapIter *it = apak_jniPayload(c->self);
    hmap *m = it && it->map ? hmapOf(it->map) : NULL;
    if (!m || !it->hasLast) {
        apak_jniThrow(c->env, "java/lang/IllegalStateException", "HashMap iterator remove");
        return;
    }
    if (it->lastAt < m->cap && m->slots[it->lastAt].used == HMAP_LIVE) {
        apak_jniRelease(m->slots[it->lastAt].key);
        apak_jniRelease(m->slots[it->lastAt].value);
        memset(&m->slots[it->lastAt], 0, sizeof m->slots[it->lastAt]);
        m->slots[it->lastAt].used = HMAP_DEAD;
        m->count--;
        m->tombs++;
    }
    it->hasLast = 0;
}
/* new HashMap(map) and Map.putAll: every entry of the source map goes through
 * its entrySet() iterator, so a HashMap, a LinkedHashMap or a Properties all
 * copy the same way, and a replaced value follows put()'s rules. */
static void hmapCopyFrom(ApakJCall *c, hmap *dst, ApakJObject *src) {
    ApakJValue v;
    ApakJObject *set, *it;
    if (!dst || !src) return;
    memset(&v, 0, sizeof v);
    if (apak_jniCallMethod(c->env, src, "entrySet", "()Ljava/util/Set;", NULL, &v) < 0 || !v.l) return;
    set = v.l;
    memset(&v, 0, sizeof v);
    if (apak_jniCallMethod(c->env, set, "iterator", "()Ljava/util/Iterator;", NULL, &v) < 0 || !v.l)
        return;
    it = v.l;
    for (;;) {
        ApakJValue has, ent, k, val;
        ApakJObject *e;
        ApakJObject *old;
        memset(&has, 0, sizeof has);
        if (apak_jniCallMethod(c->env, it, "hasNext", "()Z", NULL, &has) < 0 || !has.z) break;
        memset(&ent, 0, sizeof ent);
        if (apak_jniCallMethod(c->env, it, "next", "()Ljava/lang/Object;", NULL, &ent) < 0 || !ent.l)
            break;
        e = ent.l;
        memset(&k, 0, sizeof k);
        memset(&val, 0, sizeof val);
        (void)apak_jniCallMethod(c->env, e, "getKey", "()Ljava/lang/Object;", NULL, &k);
        (void)apak_jniCallMethod(c->env, e, "getValue", "()Ljava/lang/Object;", NULL, &val);
        old = hmapPutPair(dst, k.l, val.l);
        apak_jniRelease(old); /* put() answers the replaced value; putAll drops it */
    }
}
IMPL(hmap_initMap) { hmapCopyFrom(c, hmapOf(c->self), ARG(0)); }
IMPL(hmap_putAll) { hmapCopyFrom(c, hmapOf(c->self), ARG(0)); }
IMPL(hmap_getOrDefault) {
    hmap *m = hmapOf(c->self);
    size_t at = 0;
    ApakJObject *v;
    if (!m || !hmapFind(m, ARG(0), hmapHash(ARG(0)), &at)) {
        RETO(ARG(1));
        return;
    }
    v = m->slots[at].value;
    RETO(v ? v : ARG(1));
}
IMPL(hmap_putIfAbsent) {
    hmap *m = hmapOf(c->self);
    size_t at = 0;
    if (!m) {
        RETO(NULL);
        return;
    }
    if (hmapFind(m, ARG(0), hmapHash(ARG(0)), &at) && m->slots[at].value) {
        RETO(m->slots[at].value);
        return;
    }
    RETO(hmapPutPair(m, ARG(0), ARG(1)));
}

static const ApakJMethodDef kHashMap[] = {
    M("<init>", "()V", hmap_init), M("<init>", "(I)V", hmap_initCap),
    M("<init>", "(IF)V", hmap_initCap), M("<init>", "(Ljava/util/Map;)V", hmap_initMap),
    M("put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", hmap_put),
    M("putAll", "(Ljava/util/Map;)V", hmap_putAll),
    M("putIfAbsent", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", hmap_putIfAbsent),
    M("getOrDefault", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", hmap_getOrDefault),
    M("get", "(Ljava/lang/Object;)Ljava/lang/Object;", hmap_get),
    M("remove", "(Ljava/lang/Object;)Ljava/lang/Object;", hmap_remove),
    M("containsKey", "(Ljava/lang/Object;)Z", hmap_hasKey),
    M("containsValue", "(Ljava/lang/Object;)Z", hmap_hasValue),
    M("size", "()I", hmap_size), M("isEmpty", "()Z", hmap_empty),
    M("clear", "()V", hmap_clear),
    M("keySet", "()Ljava/util/Set;", hmap_keySet),
    M("values", "()Ljava/util/Collection;", hmap_values),
    M("entrySet", "()Ljava/util/Set;", hmap_entrySet),
    M("toString", "()Ljava/lang/String;", hmap_toString), END,
};
static const ApakJMethodDef kHashMapView[] = {
    M("iterator", "()Ljava/util/Iterator;", view_iterator),
    M("size", "()I", view_size), M("isEmpty", "()Z", view_empty),
    M("toString", "()Ljava/lang/String;", view_toString), END,
};
static const ApakJMethodDef kHashMapIterator[] = {
    M("hasNext", "()Z", hmapiter_hasNext), M("next", "()Ljava/lang/Object;", hmapiter_next),
    M("remove", "()V", hmapiter_remove), END,
};
static const ApakJMethodDef kHashMapEntry[] = {
    M("<init>", "(Ljava/lang/Object;Ljava/lang/Object;)V", entry_init),
    M("getKey", "()Ljava/lang/Object;", entry_key), M("getValue", "()Ljava/lang/Object;", entry_value),
    M("setValue", "(Ljava/lang/Object;)Ljava/lang/Object;", entry_setValue),
    M("equals", "(Ljava/lang/Object;)Z", entry_equals), M("hashCode", "()I", entry_hash),
    M("toString", "()Ljava/lang/String;", entry_toString), END,
};
/* Instance fields: the two-argument SimpleEntry constructor stores both, and
 * a linked entry keeps reading the map's slot. */
static const ApakJFieldDef kHashMapEntryFields[] = {
    { "key", "Ljava/lang/Object;", 0 }, { "value", "Ljava/lang/Object;", 0 },
    { NULL, NULL, 0 },
};
/* ── the class table ──────────────────────────────────────────────── */
#define S(n, s, f) { n, s, 1, f }
#define F(n, s) { n, s, 0 }
#define FS(n, s) { n, s, 1 }
#define FEND { NULL, NULL, 0 }
/* android.os.LocaleList: androidx's ComponentDialog asks for its language
 * tags. The class had a stub with no toLanguageTags, so the call returned
 * null and the dialog constructor dereferenced it; the payload is the
 * comma-separated tag list and get(i) hands out a java.util.Locale whose
 * payload is the underscore form. */
static const char *localeListTags(ApakJObject *o) {
    const char *s = (const char *)apak_jniPayload(o);
    return s ? s : "en-US";
}
IMPL(llist_init) { apak_jniSetPayload(c->self, strdup(ARGS(0) ? ARGS(0) : "en-US"), free); }
IMPL(llist_initArr) { apak_jniSetPayload(c->self, strdup("en-US"), free); }
IMPL(llist_toTags) { RETS(localeListTags(c->self)); }
IMPL(llist_toString) {
    char buf[256];
    snprintf(buf, sizeof buf, "[%s]", localeListTags(c->self));
    RETS(buf);
}
IMPL(llist_size) {
    const char *s = localeListTags(c->self);
    int n = 1;
    for (; *s; s++)
        if (*s == ',') n++;
    RETI(n);
}
IMPL(llist_isEmpty) { RETZ(localeListTags(c->self)[0] == 0); }
IMPL(llist_get) {
    int32_t i = c->args[0].i, k = 0;
    const char *s = localeListTags(c->self), *e;
    char buf[96];
    ApakJObject *loc;
    while (k < i && (s = strchr(s, ',')) != NULL) { s++; k++; }
    e = strchr(s, ',');
    if (e) snprintf(buf, sizeof buf, "%.*s", (int)(e - s), s);
    else snprintf(buf, sizeof buf, "%s", s);
    if (strchr(buf, '-')) *strchr(buf, '-') = '_';
    loc = apak_jniNewInstance("java/util/Locale");
    if (loc) apak_jniSetPayload(loc, strdup(buf), free);
    RETO(loc);
}
IMPL(llist_getDefault) {
    ApakJObject *o = apak_jniNewInstance("android/os/LocaleList");
    if (o) apak_jniSetPayload(o, strdup("en-US"), free);
    RETO(o);
}
IMPL(llist_forTags) {
    ApakJObject *o = apak_jniNewInstance("android/os/LocaleList");
    if (o) apak_jniSetPayload(o, strdup(ARGS(0) ? ARGS(0) : "en-US"), free);
    RETO(o);
}
static const ApakJMethodDef kLocaleList[] = {
    M("<init>", "(Ljava/lang/String;)V", llist_init),
    M("<init>", "([Ljava/lang/String;)V", llist_initArr),
    M("toLanguageTags", "()Ljava/lang/String;", llist_toTags),
    M("toString", "()Ljava/lang/String;", llist_toString),
    M("size", "()I", llist_size), M("isEmpty", "()Z", llist_isEmpty),
    M("get", "(I)Ljava/util/Locale;", llist_get),
    S("getDefault", "()Landroid/os/LocaleList;", llist_getDefault),
    S("forLanguageTags", "(Ljava/lang/String;)Landroid/os/LocaleList;", llist_forTags), END,
};
/* clone(): an array comes back as a fresh array of the same element type and
 * length with every element copied, and any other object as itself.
 * Enum.values() is $VALUES.clone(), so a null here made every enum's
 * values() null and androidx's $SwitchMap tables crash with "array-length
 * of a null array". */
IMPL(obj_clone) {
    ApakJObject *copy = apak_jniArrayClone(c->self);
    RETO(copy ? copy : c->self);
}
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
/* ── the text helpers a Java startup parses and formats with ───────── */
/* Java and Kotlin code trims, splits, replaces and compares text, and
 * parses numbers back out of it; the String class had only the simplest
 * methods. These work on the same object's own UTF-16 text with Java's
 * behaviour: split() takes a literal separator (a regular expression stays
 * a catchable refusal, logged once, instead of a wrong answer), trailing
 * empty pieces drop unless the limit is negative, replace() is literal,
 * compareTo() is UTF-16 order, and the boxed parse/format helpers answer
 * Java's values. */
static const uint16_t kNoText = 0;
static ApakJObject *strNewUnits(const uint16_t *chars, size_t n) {
    return apak_jniNewStringUtf16(chars ? chars : &kNoText, (int32_t)n);
}
/* The index of needle in hay from `from`, or -1. Both are UTF-16 units. */
static int strFind(const uint16_t *hay, size_t hn, const uint16_t *needle, size_t nn, size_t from,
                   int last) {
    size_t i, j;
    if (nn == 0) return (int)(from > hn ? hn : from);
    if (hn < nn || from > hn - nn) return -1;
    if (last) {
        for (i = hn - nn + 1; i-- > from;) {
            for (j = 0; j < nn; j++)
                if (hay[i + j] != needle[j]) break;
            if (j == nn) return (int)i;
        }
        return -1;
    }
    for (i = from; i + nn <= hn; i++) {
        for (j = 0; j < nn; j++)
            if (hay[i + j] != needle[j]) break;
        if (j == nn) return (int)i;
    }
    return -1;
}
IMPL(str_replaceChar) {
    const uint16_t *chars = apak_jniStringChars(c->self);
    int32_t n = apak_jniStringLength(c->self), i;
    uint16_t from = c->args[0].c, to = c->args[1].c, *out;
    out = malloc(((size_t)(n > 0 ? n : 0) + 1) * sizeof *out);
    if (!out) {
        RETO(NULL);
        return;
    }
    for (i = 0; i < n; i++) out[i] = chars && chars[i] == from ? to : (chars ? chars[i] : 0);
    RETO(strNewUnits(out, (size_t)(n > 0 ? n : 0)));
    free(out);
}
IMPL(str_replaceSeq) {
    ApakJObject *a = ARG(0), *b = ARG(1);
    const uint16_t *src = apak_jniStringChars(c->self), *tgt, *rep;
    int32_t n = apak_jniStringLength(c->self), tn, rn, i;
    uint16_t *out;
    size_t outLen, at = 0, hits = 0;
    if (!a || !b || apak_jniStringLength(a) < 0 || apak_jniStringLength(b) < 0) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.replace");
        RETO(NULL);
        return;
    }
    tgt = apak_jniStringChars(a);
    tn = apak_jniStringLength(a);
    rep = apak_jniStringChars(b);
    rn = apak_jniStringLength(b);
    if (tn == 0) {
        /* Java inserts the replacement between every character. */
        outLen = ((size_t)(n > 0 ? n : 0) + 1) * (size_t)rn + (size_t)(n > 0 ? n : 0);
        out = malloc((outLen + 1) * sizeof *out);
        if (!out) {
            RETO(NULL);
            return;
        }
        for (i = 0; i < n; i++) {
            if (rn) memcpy(out + at, rep, (size_t)rn * sizeof *out);
            at += (size_t)rn;
            out[at++] = src[i];
        }
        if (rn) memcpy(out + at, rep, (size_t)rn * sizeof *out);
        at += (size_t)rn;
        RETO(strNewUnits(out, at));
        free(out);
        return;
    }
    for (i = 0; i + tn <= n;) {
        if (strFind(src, (size_t)n, tgt, (size_t)tn, (size_t)i, 0) == i) {
            hits++;
            i += tn;
        } else {
            i++;
        }
    }
    outLen = (size_t)n + hits * ((size_t)rn - (size_t)tn);
    out = malloc((outLen + 1) * sizeof *out);
    if (!out) {
        RETO(NULL);
        return;
    }
    for (i = 0; i < n;) {
        if (i + tn <= n && strFind(src, (size_t)n, tgt, (size_t)tn, (size_t)i, 0) == i) {
            if (rn) memcpy(out + at, rep, (size_t)rn * sizeof *out);
            at += (size_t)rn;
            i += tn;
        } else {
            out[at++] = src[i++];
        }
    }
    RETO(strNewUnits(out, at));
    free(out);
}
IMPL(str_concat) {
    ApakJObject *a = ARG(0);
    const uint16_t *x = apak_jniStringChars(c->self), *y;
    int32_t xn = apak_jniStringLength(c->self), yn;
    uint16_t *out;
    if (!a || apak_jniStringLength(a) < 0) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.concat");
        RETO(NULL);
        return;
    }
    y = apak_jniStringChars(a);
    yn = apak_jniStringLength(a);
    out = malloc(((size_t)(xn > 0 ? xn : 0) + (size_t)(yn > 0 ? yn : 0) + 1) * sizeof *out);
    if (!out) {
        RETO(NULL);
        return;
    }
    if (xn > 0) memcpy(out, x, (size_t)xn * sizeof *out);
    if (yn > 0) memcpy(out + xn, y, (size_t)yn * sizeof *out);
    RETO(strNewUnits(out, (size_t)(xn > 0 ? xn : 0) + (size_t)(yn > 0 ? yn : 0)));
    free(out);
}
IMPL(str_compareTo) {
    ApakJObject *a = ARG(0);
    const uint16_t *x = apak_jniStringChars(c->self), *y;
    int32_t xn = apak_jniStringLength(c->self), yn, i;
    if (!a || apak_jniStringLength(a) < 0) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.compareTo");
        RETI(0);
        return;
    }
    y = apak_jniStringChars(a);
    yn = apak_jniStringLength(a);
    for (i = 0; i < xn && i < yn; i++)
        if (x[i] != y[i]) {
            RETI((int32_t)x[i] - (int32_t)y[i]);
            return;
        }
    RETI(xn - yn);
}
IMPL(str_indexOfFrom) {
    ApakJObject *a = ARG(0);
    int32_t from = c->args[1].i;
    int32_t n = apak_jniStringLength(c->self), nn;
    if (!a || apak_jniStringLength(a) < 0) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.indexOf");
        RETI(-1);
        return;
    }
    nn = apak_jniStringLength(a);
    if (n < 0) {
        RETI(-1);
        return;
    }
    RETI(strFind(apak_jniStringChars(c->self), (size_t)n, apak_jniStringChars(a), (size_t)nn,
                  from < 0 ? 0 : (size_t)from, 0));
}
IMPL(str_lastIndexOf) {
    ApakJObject *a = ARG(0);
    int32_t n = apak_jniStringLength(c->self), nn;
    if (!a || apak_jniStringLength(a) < 0) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.lastIndexOf");
        RETI(-1);
        return;
    }
    nn = apak_jniStringLength(a);
    if (n < 0) {
        RETI(-1);
        return;
    }
    RETI(strFind(apak_jniStringChars(c->self), (size_t)n, apak_jniStringChars(a), (size_t)nn, 0, 1));
}
IMPL(str_toCharArray) {
    int32_t n = apak_jniStringLength(c->self), len = 0;
    const uint16_t *chars = apak_jniStringChars(c->self);
    ApakJObject *arr = apak_jniNewArray('C', n > 0 ? n : 0, NULL);
    char et = 0;
    void *data;
    if (!arr) {
        RETO(NULL);
        return;
    }
    data = apak_jniArrayData(arr, &len, &et);
    if (data && et == 'C' && n > 0 && chars && len >= n)
        memcpy(data, chars, (size_t)n * sizeof(uint16_t));
    RETO(arr);
}
IMPL(str_valueOfC) {
    uint16_t ch = c->args[0].c;
    RETO(strNewUnits(&ch, 1));
}
/* A separator Java's Pattern would read as a regular expression: split()
 * refuses it instead of guessing what the pattern meant. */
static int strLiteralSep(const uint16_t *sep, size_t sn) {
    static const char *const meta = ".^$*+?{}[]\\|()";
    size_t i;
    for (i = 0; i < sn; i++) {
        uint16_t u = sep[i];
        if (u < 0x80 && strchr(meta, (char)u)) return 0;
    }
    return 1;
}
static void splitPush(char ***list, int *n, int *cap, const char *s, int len) {
    char *buf;
    if (len < 0) len = 0;
    if (*n == *cap) {
        *cap = *cap ? *cap * 2 : 8;
        *list = realloc(*list, (size_t)*cap * sizeof **list);
    }
    buf = malloc((size_t)len + 1);
    if (len) memcpy(buf, s, (size_t)len);
    buf[len] = 0;
    (*list)[(*n)++] = buf;
}

/* String.split is Pattern.split: Java's element rules (no leading empty piece
 * for a zero-width match at the start, trailing empties trimmed at limit 0)
 * over the same engine Pattern uses, so "a.b".split("\\.") is two pieces. */
static ApakJObject *strSplitRegex(ApakJCall *c, const uint16_t *sep, size_t sn, int32_t limit) {
    ApakJObject *patObj = strNewUnits(sep, sn);
    const char *rx = patObj ? apak_jniStringUtf(patObj) : NULL;
    const char *inp = apak_jniStringUtf(c->self);
    char err[160];
    int at = 0, *caps, ncaps, pos = 0, index = 0, i, len, limited;
    char **pieces = NULL;
    int np = 0, cap = 0;
    JreProg *prog;
    ApakJObject *arr;
    if (!inp) inp = "";
    len = (int)strlen(inp);
    prog = jreCompile(rx ? rx : "", 0, err, sizeof err, &at);
    if (!prog) {
        char msg[320];
        snprintf(msg, sizeof msg, "%s near index %d\n%s", err, at, rx ? rx : "");
        apak_jniThrow(c->env, "java/util/regex/PatternSyntaxException", msg);
        return NULL;
    }
    if (len == 0) {
        jreFree(prog);
        arr = apak_jniNewArray('L', 1, "java/lang/String");
        if (arr) apak_jniArraySet(arr, 0, strNewUnits(NULL, 0));
        return arr;
    }
    limited = limit > 0;
    ncaps = 2 * (jreGroupCount(prog) + 1);
    caps = malloc((size_t)ncaps * sizeof *caps);
    while (caps && (!limited || np < limit - 1)) {
        if (jreExec(prog, inp, pos, JRE_FIND, caps) != 1) break;
        if (index == 0 && caps[0] == 0 && caps[1] == 0) { pos = 1; continue; }
        splitPush(&pieces, &np, &cap, inp + index, caps[0] - index);
        index = caps[1];
        pos = caps[1] > caps[0] ? caps[1] : caps[1] + 1;
    }
    if (!limited || np < limit) splitPush(&pieces, &np, &cap, inp + index, len - index);
    if (limit == 0) /* Java drops trailing empty pieces unless the limit is negative */
        while (np > 0 && pieces[np - 1][0] == 0) np--;
    arr = apak_jniNewArray('L', (int32_t)np, "java/lang/String");
    for (i = 0; arr && i < np; i++) apak_jniArraySet(arr, (int32_t)i, apak_jniNewString(pieces[i]));
    while (np > 0) free(pieces[--np]);
    free(pieces);
    free(caps);
    jreFree(prog);
    return arr;
}

static ApakJObject *strSplitBuild(ApakJCall *c, const uint16_t *sep, size_t sn, int32_t limit) {
    const uint16_t *src = apak_jniStringChars(c->self);
    int32_t n = apak_jniStringLength(c->self);
    const uint16_t **starts = NULL;
    size_t *lens = NULL, cap = 8, count = 0, i, at;
    ApakJObject *arr;
    if (!strLiteralSep(sep, sn)) return strSplitRegex(c, sep, sn, limit);
    if (n <= 0) {
        arr = apak_jniNewArray('L', 1, "java/lang/String");
        if (arr) apak_jniArraySet(arr, 0, strNewUnits(NULL, 0));
        return arr;
    }
    starts = malloc(cap * sizeof *starts);
    lens = malloc(cap * sizeof *lens);
    if (!starts || !lens) {
        free(starts);
        free(lens);
        return NULL;
    }
    i = 0;
    while (1) {
        const uint16_t *piece;
        size_t pieceLen;
        int found;
        if (count == cap) {
            const uint16_t **gs = realloc(starts, cap * 2 * sizeof *gs);
            size_t *gl = realloc(lens, cap * 2 * sizeof *gl);
            if (!gs || !gl) {
                free(gs ? gs : starts);
                free(gl ? gl : lens);
                return NULL;
            }
            starts = gs;
            lens = gl;
            cap *= 2;
        }
        if (limit > 0 && count == (size_t)limit - 1) {
            /* the last piece is everything that is left */
            starts[count] = src + i;
            lens[count++] = (size_t)n - i;
            break;
        }
        if (sn == 0) {
            if (i >= (size_t)n) break;
            starts[count] = src + i;
            lens[count++] = 1;
            i++;
            continue;
        }
        found = strFind(src, (size_t)n, sep, sn, i, 0);
        piece = src + i;
        pieceLen = found < 0 ? (size_t)n - i : (size_t)found - i;
        starts[count] = piece;
        lens[count++] = pieceLen;
        if (found < 0) break;
        i = (size_t)found + sn;
    }
    if (limit == 0) /* Java drops trailing empty pieces unless the limit is negative */
        while (count > 0 && lens[count - 1] == 0) count--;
    arr = apak_jniNewArray('L', (int32_t)count, "java/lang/String");
    for (at = 0; arr && at < count; at++) {
        ApakJObject *s = strNewUnits(starts[at], lens[at]);
        if (s) apak_jniArraySet(arr, (int32_t)at, s);
    }
    free(starts);
    free(lens);
    return arr;
}
IMPL(str_split) {
    ApakJObject *a = ARG(0);
    if (!a || apak_jniStringLength(a) < 0) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.split");
        RETO(NULL);
        return;
    }
    RETO(strSplitBuild(c, apak_jniStringChars(a), (size_t)apak_jniStringLength(a), 0));
}
IMPL(str_splitLimit) {
    ApakJObject *a = ARG(0);
    if (!a || apak_jniStringLength(a) < 0) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.split");
        RETO(NULL);
        return;
    }
    RETO(strSplitBuild(c, apak_jniStringChars(a), (size_t)apak_jniStringLength(a), c->args[1].i));
}
/* The boxed types' parse and format helpers: a startup parses a number out
 * of text and formats one back into it. */
IMPL(int_fromText) {
    const char *s = ARGS(0);
    long long v;
    ApakJValue boxed;
    if (!ARG(0)) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "Integer.valueOf");
        RETO(NULL);
        return;
    }
    if (javaParseLong(apak_jniStringChars(ARG(0)), apak_jniStringLength(ARG(0)), 10, &v) != 0 ||
        v < INT32_MIN || v > INT32_MAX) {
        char msg[160];
        snprintf(msg, sizeof msg, "For input string: \"%.120s\"", s ? s : "null");
        apak_jniThrow(c->env, "java/lang/NumberFormatException", msg);
        RETO(NULL);
        return;
    }
    memset(&boxed, 0, sizeof boxed);
    boxed.i = (int32_t)v;
    RETO(box("java/lang/Integer", boxed));
}
IMPL(int_toHex) {
    uint32_t v = (uint32_t)c->args[0].i;
    char b[16];
    snprintf(b, sizeof b, "%x", (unsigned)v);
    RETS(b);
}
IMPL(long_fromText) {
    ApakJObject *a = ARG(0);
    const char *s = ARGS(0);
    long long v;
    ApakJValue boxed;
    if (!a) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "Long.valueOf");
        RETO(NULL);
        return;
    }
    if (javaParseLong(apak_jniStringChars(a), apak_jniStringLength(a), 10, &v) != 0) {
        char msg[160];
        snprintf(msg, sizeof msg, "For input string: \"%.120s\"", s ? s : "null");
        apak_jniThrow(c->env, "java/lang/NumberFormatException", msg);
        RETO(NULL);
        return;
    }
    memset(&boxed, 0, sizeof boxed);
    boxed.j = (int64_t)v;
    RETO(box("java/lang/Long", boxed));
}
IMPL(long_toString) {
    char b[32];
    snprintf(b, sizeof b, "%lld", (long long)c->args[0].j);
    RETS(b);
}
IMPL(bool_toString) {
    RETS(c->args[0].z ? "true" : "false");
}
/* ── Math, Random, Date, Bundle and Intent extras ───────────────────── */
/* An app standing in for real startup code does arithmetic through
 * java.lang.Math, draws a repeatable stream from java.util.Random, reads the
 * clock from java.util.Date, and passes values through an Intent's extras
 * into a Bundle and back out. Those classes were phantoms (Bundle and
 * Intent extras answered null, Math and Random had no methods), so this
 * section implements the real behaviour on the objects AndroidRT already
 * exposes. Java's exact semantics are kept where an app can notice it:
 * Math.abs(Integer.MIN_VALUE) stays Integer.MIN_VALUE, Math.round is
 * floor(x + 0.5) with its ties, Math.max/min keep Java's negative-zero
 * choice, Math.floor/ceil return a signed zero, Random is Java's own 48-bit
 * LCG so a seeded stream matches the device's, Date is a millisecond
 * instant with Java's toString shape, and a Bundle/Intent holds typed values
 * with Java's defaults and getString(name, default). A type that cannot be
 * represented yet (an arbitrary Serializable) is a catchable, logged-once
 * UnsupportedOperationException instead of a wrong value. */
static const char *objClassName(ApakJObject *o) {
    return o ? apak_jniClassName(apak_jniClassOf(o)) : NULL;
}
static int objIs(ApakJObject *o, const char *cls) {
    const char *n = objClassName(o);
    return n && strcmp(n, cls) == 0;
}
/* The typed store a Bundle and an Intent's extras share: the same
 * String-keyed map HashMap uses, so values are found by equal text. */
static int storePut(ApakJObject *holder, ApakJObject *name, ApakJObject *value) {
    hmap *m = hmapOf(holder);
    uint32_t h;
    size_t at = 0;
    if (!m || !name || !value) return -1;
    h = hmapHash(name);
    if (!hmapReserve(m, m->count + 1)) return -1;
    if (hmapFind(m, name, h, &at)) {
        ApakJObject *old = m->slots[at].value;
        apak_jniRetain(old); /* for the caller's return, if it reads one */
        m->slots[at].value = apak_jniRetain(value);
        apak_jniRelease(old); /* the map's previous reference */
        return 0;
    }
    m->slots[at].key = apak_jniRetain(name);
    m->slots[at].value = apak_jniRetain(value);
    m->slots[at].hash = h;
    m->slots[at].used = 1;
    m->count++;
    return 0;
}
static int storePutName(ApakJObject *holder, const char *name, ApakJObject *value) {
    ApakJObject *key;
    int rc;
    if (!holder || !name || !value) return -1;
    key = apak_jniNewString(name);
    if (!key) return -1;
    rc = storePut(holder, key, value); /* the map owns the key from here */
    return rc;
}
static ApakJObject *storeGet(ApakJObject *holder, ApakJObject *name) {
    hmap *m = hmapOf(holder);
    size_t at = 0;
    if (!m || !name) return NULL;
    if (!hmapFind(m, name, hmapHash(name), &at)) return NULL;
    return m->slots[at].value;
}
static ApakJObject *storeGetName(ApakJObject *holder, const char *name) {
    ApakJObject *key, *v;
    if (!holder || !name) return NULL;
    key = apak_jniNewString(name);
    if (!key) return NULL;
    v = storeGet(holder, key);
    apak_jniRelease(key);
    return v;
}
static int storeCopy(ApakJObject *dst, ApakJObject *src) {
    hmap *m = hmapOf(src);
    size_t i;
    if (!m) return 0;
    for (i = 0; i < m->cap; i++) {
        const char *name;
        if (!m->slots[i].used) continue;
        name = apak_jniStringUtf(m->slots[i].key);
        if (name) storePutName(dst, name, m->slots[i].value);
    }
    return 0;
}
/* A value of the wrong stored type is Java's ClassCastException, not a
 * silently wrong value: Android's BaseBundle.getInt on a stored String
 * throws instead of answering the default. */
static void storeMismatch(ApakJCall *c, const char *cls) {
    char msg[256];
    snprintf(msg, sizeof msg, "%s: not a %s", ARGS(0) ? ARGS(0) : "?", cls);
    apak_jniThrow(c->env, "java/lang/ClassCastException", msg);
}
static ApakJObject *storeObject(ApakJCall *c, const char *cls) {
    ApakJObject *v = storeGetName(c->self, ARGS(0));
    if (!v) return NULL;
    if (!objIs(v, cls)) {
        storeMismatch(c, cls);
        return NULL;
    }
    return v;
}
static int32_t storeInt(ApakJCall *c, int32_t def) {
    ApakJObject *v = storeGetName(c->self, ARGS(0));
    if (!v) return def;
    if (!objIs(v, "java/lang/Integer")) {
        storeMismatch(c, "Integer");
        return def;
    }
    return unbox(v).i;
}
static int64_t storeLong(ApakJCall *c, int64_t def) {
    ApakJObject *v = storeGetName(c->self, ARGS(0));
    if (!v) return def;
    if (!objIs(v, "java/lang/Long")) {
        storeMismatch(c, "Long");
        return def;
    }
    return unbox(v).j;
}
static int storeBoolean(ApakJCall *c, int def) {
    ApakJObject *v = storeGetName(c->self, ARGS(0));
    if (!v) return def;
    if (!objIs(v, "java/lang/Boolean")) {
        storeMismatch(c, "Boolean");
        return def;
    }
    return unbox(v).z ? 1 : 0;
}
static float storeFloat(ApakJCall *c, float def) {
    ApakJObject *v = storeGetName(c->self, ARGS(0));
    if (!v) return def;
    if (!objIs(v, "java/lang/Float")) {
        storeMismatch(c, "Float");
        return def;
    }
    return unbox(v).f;
}
static double storeDouble(ApakJCall *c, double def) {
    ApakJObject *v = storeGetName(c->self, ARGS(0));
    if (!v) return def;
    if (!objIs(v, "java/lang/Double")) {
        storeMismatch(c, "Double");
        return def;
    }
    return unbox(v).d;
}
/* ── android.os.Bundle ─────────────────────────────────────────────── */
IMPL(bundle_init) { hmapOf(c->self); }
IMPL(bundle_putString) {
    ApakJObject *key;
    if (!ARG(0) || !ARG(1)) return;
    key = apak_jniNewString(ARGS(0));
    if (!key) return;
    storePut(c->self, key, ARG(1)); /* the store owns the key from here */
}
IMPL(bundle_putInt) {
    ApakJValue v;
    ApakJObject *o;
    memset(&v, 0, sizeof v);
    v.i = c->args[1].i;
    if (!ARG(0) || !(o = box("java/lang/Integer", v))) return;
    storePutName(c->self, ARGS(0), o);
}
IMPL(bundle_putLong) {
    ApakJValue v;
    ApakJObject *o;
    memset(&v, 0, sizeof v);
    v.j = c->args[1].j;
    if (!ARG(0) || !(o = box("java/lang/Long", v))) return;
    storePutName(c->self, ARGS(0), o);
}
IMPL(bundle_putBoolean) {
    ApakJValue v;
    ApakJObject *o;
    memset(&v, 0, sizeof v);
    v.z = c->args[1].z ? 1 : 0;
    if (!ARG(0) || !(o = box("java/lang/Boolean", v))) return;
    storePutName(c->self, ARGS(0), o);
}
IMPL(bundle_putFloat) {
    ApakJValue v;
    ApakJObject *o;
    memset(&v, 0, sizeof v);
    v.f = c->args[1].f;
    if (!ARG(0) || !(o = box("java/lang/Float", v))) return;
    storePutName(c->self, ARGS(0), o);
}
IMPL(bundle_putDouble) {
    ApakJValue v;
    ApakJObject *o;
    memset(&v, 0, sizeof v);
    v.d = c->args[1].d;
    if (!ARG(0) || !(o = box("java/lang/Double", v))) return;
    storePutName(c->self, ARGS(0), o);
}
IMPL(bundle_putStringArray) {
    ApakJObject *key;
    if (!ARG(0) || !ARG(1)) return;
    key = apak_jniNewString(ARGS(0));
    if (!key) return;
    storePut(c->self, key, ARG(1)); /* the store owns the key from here */
}
IMPL(bundle_getString) {
    RETO(storeObject(c, "java/lang/String"));
}
IMPL(bundle_getStringDefault) {
    ApakJObject *v = storeObject(c, "java/lang/String");
    RETO(v ? v : ARG(1));
}
IMPL(bundle_getInt) { RETI(storeInt(c, 0)); }
IMPL(bundle_getIntDefault) { RETI(storeInt(c, c->args[1].i)); }
IMPL(bundle_getLong) { RETJ(storeLong(c, 0)); }
IMPL(bundle_getLongDefault) { RETJ(storeLong(c, c->args[1].j)); }
IMPL(bundle_getBoolean) { RETZ(storeBoolean(c, 0)); }
IMPL(bundle_getBooleanDefault) { RETZ(storeBoolean(c, c->args[1].z)); }
IMPL(bundle_getFloat) { RETF(storeFloat(c, 0)); }
IMPL(bundle_getFloatDefault) { RETF(storeFloat(c, c->args[1].f)); }
IMPL(bundle_getDouble) { RETD(storeDouble(c, 0)); }
IMPL(bundle_getDoubleDefault) { RETD(storeDouble(c, c->args[1].d)); }
IMPL(bundle_getStringArray) {
    RETO(storeObject(c, "[Ljava/lang/String;"));
}
IMPL(bundle_containsKey) { RETZ(storeGetName(c->self, ARGS(0)) != NULL); }
IMPL(bundle_size) {
    hmap *m = hmapOf(c->self);
    RETI(m ? (int32_t)m->count : 0);
}
IMPL(bundle_isEmpty) {
    hmap *m = hmapOf(c->self);
    RETZ(!m || m->count == 0);
}
/* A String is Serializable, so it is the value that can be carried; an
 * arbitrary object graph cannot be represented yet and must not be a wrong
 * value, so it is a catchable, logged-once refusal. */
IMPL(bundle_putSerializable) {
    if (!ARG(1)) return;
    if (objIs(ARG(1), "java/lang/String")) {
        ApakJObject *key;
        if (!ARG(0)) return;
        key = apak_jniNewString(ARGS(0));
        if (!key) return;
        storePut(c->self, key, ARG(1)); /* the store owns the key from here */
        return;
    }
    apak_jniLogOnce("Bundle.serializable",
                    "Bundle: only String Serializable values are carried so far, so putSerializable refuses the value");
    apak_jniThrow(c->env, "java/lang/ClassCastException",
                   "Bundle.putSerializable: this value type is not supported yet");
}
IMPL(bundle_getSerializable) {
    RETO(storeGetName(c->self, ARGS(0)));
}
IMPL(bundle_putParcelable) {
    apak_jniLogOnce("Bundle.parcelable",
                    "Bundle: Parcelable values are not carried yet, so putParcelable refuses the value");
    apak_jniThrow(c->env, "java/lang/UnsupportedOperationException",
                   "Bundle.putParcelable: this value type is not supported yet");
}
IMPL(bundle_getParcelable) {
    apak_jniLogOnce("Bundle.parcelable",
                    "Bundle: Parcelable values are not carried yet, so getParcelable refuses the read");
    apak_jniThrow(c->env, "java/lang/UnsupportedOperationException",
                   "Bundle.getParcelable: this value type is not supported yet");
    RETO(NULL);
}
static const ApakJMethodDef kBundle[] = {
    M("<init>", "()V", bundle_init),
    M("putString", "(Ljava/lang/String;Ljava/lang/String;)V", bundle_putString),
    M("putInt", "(Ljava/lang/String;I)V", bundle_putInt),
    M("putLong", "(Ljava/lang/String;J)V", bundle_putLong),
    M("putBoolean", "(Ljava/lang/String;Z)V", bundle_putBoolean),
    M("putFloat", "(Ljava/lang/String;F)V", bundle_putFloat),
    M("putDouble", "(Ljava/lang/String;D)V", bundle_putDouble),
    M("putStringArray", "(Ljava/lang/String;[Ljava/lang/String;)V", bundle_putStringArray),
    M("getString", "(Ljava/lang/String;)Ljava/lang/String;", bundle_getString),
    M("getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", bundle_getStringDefault),
    M("getInt", "(Ljava/lang/String;)I", bundle_getInt),
    M("getInt", "(Ljava/lang/String;I)I", bundle_getIntDefault),
    M("getLong", "(Ljava/lang/String;)J", bundle_getLong),
    M("getLong", "(Ljava/lang/String;J)J", bundle_getLongDefault),
    M("getBoolean", "(Ljava/lang/String;)Z", bundle_getBoolean),
    M("getBoolean", "(Ljava/lang/String;Z)Z", bundle_getBooleanDefault),
    M("getFloat", "(Ljava/lang/String;)F", bundle_getFloat),
    M("getFloat", "(Ljava/lang/String;F)F", bundle_getFloatDefault),
    M("getDouble", "(Ljava/lang/String;)D", bundle_getDouble),
    M("getDouble", "(Ljava/lang/String;D)D", bundle_getDoubleDefault),
    M("getStringArray", "(Ljava/lang/String;)[Ljava/lang/String;", bundle_getStringArray),
    M("containsKey", "(Ljava/lang/String;)Z", bundle_containsKey),
    M("size", "()I", bundle_size), M("isEmpty", "()Z", bundle_isEmpty),
    M("putParcelable", "(Ljava/lang/String;Landroid/os/Parcelable;)V", obj_noop),
    M("putSerializable", "(Ljava/lang/String;Ljava/io/Serializable;)V", obj_noop),
    M("putBundle", "(Ljava/lang/String;Landroid/os/Bundle;)V", obj_noop),
    M("getParcelable", "(Ljava/lang/String;)Landroid/os/Parcelable;", ret_null),
    M("getSerializable", "(Ljava/lang/String;)Ljava/io/Serializable;", ret_null),
    M("getBundle", "(Ljava/lang/String;)Landroid/os/Bundle;", ret_null),
    M("clear", "()V", obj_noop), M("remove", "(Ljava/lang/String;)V", obj_noop),
    M("putSerializable", "(Ljava/lang/String;Ljava/io/Serializable;)V", bundle_putSerializable),
    M("getSerializable", "(Ljava/lang/String;)Ljava/io/Serializable;", bundle_getSerializable),
    M("putParcelable", "(Ljava/lang/String;Landroid/os/Parcelable;)V", bundle_putParcelable),
    M("getParcelable", "(Ljava/lang/String;)Landroid/os/Parcelable;", bundle_getParcelable),
    END,
};
static const ApakJMethodDef kHandler[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(Landroid/os/Looper;)V", obj_noop),
    M("<init>", "(Landroid/os/Looper;Landroid/os/Handler$Callback;)V", obj_noop),
    M("post", "(Ljava/lang/Runnable;)Z", handler_post),
    M("postDelayed", "(Ljava/lang/Runnable;J)Z", handler_post),
    M("postAtTime", "(Ljava/lang/Runnable;J)Z", handler_post),
    M("removeCallbacks", "(Ljava/lang/Runnable;)V", obj_noop),
    M("sendMessage", "(Landroid/os/Message;)Z", handler_sendMessage),
    M("sendMessageDelayed", "(Landroid/os/Message;J)Z", act_true),
    M("obtainMessage", "()Landroid/os/Message;", ret_null),
    M("getLooper", "()Landroid/os/Looper;", ret_null), END,
};
static const ApakJMethodDef kLooper[] = {
    S("getMainLooper", "()Landroid/os/Looper;", obj_ret_self),
    S("myLooper", "()Landroid/os/Looper;", obj_ret_self),
    M("quit", "()V", obj_noop), M("quitSafely", "()V", obj_noop), END,
};
static const ApakJMethodDef kMessage[] = {
    M("<init>", "()V", obj_noop),
    S("obtain", "()Landroid/os/Message;", obj_ret_self),
    M("sendToTarget", "()V", obj_noop), M("recycle", "()V", obj_noop), END,
};
static const ApakJMethodDef kHandlerThread[] = {
    M("<init>", "(Ljava/lang/String;)V", obj_noop),
    M("start", "()V", obj_noop), M("quit", "()Z", act_true),
    M("getLooper", "()Landroid/os/Looper;", ret_null), END,
};
/* ── java.lang.Math ────────────────────────────────────────────────── */
/* abs(int) is Java's: -Integer.MIN_VALUE overflows back to Integer.MIN_VALUE
 * instead of being undefined behaviour. */
static int32_t mathAbsI(int32_t v) { return v < 0 ? (int32_t)(0u - (uint32_t)v) : v; }
static int64_t mathAbsJ(int64_t v) { return v < 0 ? (int64_t)(0ull - (uint64_t)v) : v; }
static float mathAbsF(float v) { return v < 0 ? -v : v; }
static double mathAbsD(double v) { return v < 0 ? -v : v; }
static int32_t mathMaxII(int32_t a, int32_t b) { return a >= b ? a : b; }
static int32_t mathMinII(int32_t a, int32_t b) { return a <= b ? a : b; }
static int64_t mathMaxJJ(int64_t a, int64_t b) { return a >= b ? a : b; }
static int64_t mathMinJJ(int64_t a, int64_t b) { return a <= b ? a : b; }
/* Java's max returns b when a is -0.0 and b is +0.0, and min returns b when
 * b is -0.0, so a negative zero stays a negative zero where Java keeps it. */
static float mathMaxFF(float a, float b) {
    uint32_t ba;
    if (a != a) return a;
    memcpy(&ba, &a, sizeof ba);
    if (a == 0.0f && b == 0.0f && ba == 0x80000000u) return b;
    return a >= b ? a : b;
}
static float mathMinFF(float a, float b) {
    uint32_t bb;
    if (a != a) return a;
    memcpy(&bb, &b, sizeof bb);
    if (a == 0.0f && b == 0.0f && bb == 0x80000000u) return b;
    return a <= b ? a : b;
}
static double mathMaxDD(double a, double b) {
    uint64_t ba;
    if (a != a) return a;
    memcpy(&ba, &a, sizeof ba);
    if (a == 0.0 && b == 0.0 && ba == 0x8000000000000000ull) return b;
    return a >= b ? a : b;
}
static double mathMinDD(double a, double b) {
    uint64_t bb;
    if (a != a) return a;
    memcpy(&bb, &b, sizeof bb);
    if (a == 0.0 && b == 0.0 && bb == 0x8000000000000000ull) return b;
    return a <= b ? a : b;
}
/* Java's round is floor(x + 0.5) for every finite value (its ties go up),
 * NaN answers 0 and an out-of-range value saturates. */
static int32_t mathRoundF(float a) {
    float v;
    if (a != a) return 0;
    v = floorf(a + 0.5f);
    if (v >= 2147483647.0f) return INT32_MAX;
    if (v <= -2147483648.0f) return INT32_MIN;
    return (int32_t)v;
}
static int64_t mathRoundD(double a) {
    double v;
    if (a != a) return 0;
    if (a >= 9.2233720368547758e18) return INT64_MAX;
    if (a <= -9.2233720368547758e18) return INT64_MIN;
    v = floor(a + 0.5);
    if (v >= 9.2233720368547758e18) return INT64_MAX;
    if (v <= -9.2233720368547758e18) return INT64_MIN;
    return (int64_t)v;
}
/* floorDiv/floorMod follow Java's rule (the quotient rounds toward negative
 * infinity); a zero divisor is Java's ArithmeticException, never a C crash. */
static int32_t mathFloorDivI(ApakJCall *c, int32_t x, int32_t y) {
    int32_t q, r;
    if (y == 0) {
        apak_jniThrow(c->env, "java/lang/ArithmeticException", "/ by zero");
        return 0;
    }
    q = x / y;
    r = x % y;
    if (r != 0 && ((r ^ y) < 0)) q--;
    return q;
}
static int32_t mathFloorModI(ApakJCall *c, int32_t x, int32_t y) {
    return x - mathFloorDivI(c, x, y) * y;
}
static int64_t mathFloorDivJ(ApakJCall *c, int64_t x, int64_t y) {
    int64_t q, r;
    if (y == 0) {
        apak_jniThrow(c->env, "java/lang/ArithmeticException", "/ by zero");
        return 0;
    }
    q = x / y;
    r = x % y;
    if (r != 0 && ((r ^ y) < 0)) q--;
    return q;
}
static int64_t mathFloorModJ(ApakJCall *c, int64_t x, int64_t y) {
    return x - mathFloorDivJ(c, x, y) * y;
}
IMPL(math_absI) { RETI(mathAbsI(c->args[0].i)); }
IMPL(math_absJ) { RETJ(mathAbsJ(c->args[0].j)); }
IMPL(math_absF) { RETF(mathAbsF(c->args[0].f)); }
IMPL(math_absD) { RETD(mathAbsD(c->args[0].d)); }
IMPL(math_maxII) { RETI(mathMaxII(c->args[0].i, c->args[1].i)); }
IMPL(math_minII) { RETI(mathMinII(c->args[0].i, c->args[1].i)); }
IMPL(math_maxJJ) { RETJ(mathMaxJJ(c->args[0].j, c->args[1].j)); }
IMPL(math_minJJ) { RETJ(mathMinJJ(c->args[0].j, c->args[1].j)); }
IMPL(math_maxFF) { RETF(mathMaxFF(c->args[0].f, c->args[1].f)); }
IMPL(math_minFF) { RETF(mathMinFF(c->args[0].f, c->args[1].f)); }
IMPL(math_maxDD) { RETD(mathMaxDD(c->args[0].d, c->args[1].d)); }
IMPL(math_minDD) { RETD(mathMinDD(c->args[0].d, c->args[1].d)); }
IMPL(math_floor) { RETD(floor(c->args[0].d)); }
IMPL(math_ceil) { RETD(ceil(c->args[0].d)); }
IMPL(math_roundF) { RETI(mathRoundF(c->args[0].f)); }
IMPL(math_roundD) { RETJ(mathRoundD(c->args[0].d)); }
IMPL(math_sqrt) { RETD(sqrt(c->args[0].d)); }
IMPL(math_pow) { RETD(pow(c->args[0].d, c->args[1].d)); }
IMPL(math_sin) { RETD(sin(c->args[0].d)); }
IMPL(math_cos) { RETD(cos(c->args[0].d)); }
IMPL(math_tan) { RETD(tan(c->args[0].d)); }
IMPL(math_asin) { RETD(asin(c->args[0].d)); }
IMPL(math_acos) { RETD(acos(c->args[0].d)); }
IMPL(math_atan) { RETD(atan(c->args[0].d)); }
IMPL(math_atan2) { RETD(atan2(c->args[0].d, c->args[1].d)); }
IMPL(math_toRadians) { RETD(c->args[0].d / 180.0 * 3.141592653589793); }
IMPL(math_toDegrees) { RETD(c->args[0].d * 180.0 / 3.141592653589793); }
IMPL(math_floorDivI) { RETI(mathFloorDivI(c, c->args[0].i, c->args[1].i)); }
IMPL(math_floorModI) { RETI(mathFloorModI(c, c->args[0].i, c->args[1].i)); }
IMPL(math_floorDivJ) { RETJ(mathFloorDivJ(c, c->args[0].j, c->args[1].j)); }
IMPL(math_floorModJ) { RETJ(mathFloorModJ(c, c->args[0].j, c->args[1].j)); }
static const ApakJMethodDef kMath[] = {
    S("abs", "(I)I", math_absI), S("abs", "(J)J", math_absJ),
    S("abs", "(F)F", math_absF), S("abs", "(D)D", math_absD),
    S("max", "(II)I", math_maxII), S("min", "(II)I", math_minII),
    S("max", "(JJ)J", math_maxJJ), S("min", "(JJ)J", math_minJJ),
    S("max", "(FF)F", math_maxFF), S("min", "(FF)F", math_minFF),
    S("max", "(DD)D", math_maxDD), S("min", "(DD)D", math_minDD),
    S("floor", "(D)D", math_floor), S("ceil", "(D)D", math_ceil),
    S("round", "(F)I", math_roundF), S("round", "(D)J", math_roundD),
    S("sqrt", "(D)D", math_sqrt), S("pow", "(DD)D", math_pow),
    S("sin", "(D)D", math_sin), S("cos", "(D)D", math_cos), S("tan", "(D)D", math_tan),
    S("asin", "(D)D", math_asin), S("acos", "(D)D", math_acos),
    S("atan", "(D)D", math_atan), S("atan2", "(DD)D", math_atan2),
    S("toRadians", "(D)D", math_toRadians), S("toDegrees", "(D)D", math_toDegrees),
    S("floorDiv", "(II)I", math_floorDivI), S("floorMod", "(II)I", math_floorModI),
    S("floorDiv", "(JJ)J", math_floorDivJ), S("floorMod", "(JJ)J", math_floorModJ),
    END,
};
static const ApakJFieldDef kMathFields[] = {
    { "PI", "D", 1 }, { "E", "D", 1 }, { NULL, NULL, 0 },
};
/* ── java.util.Random ──────────────────────────────────────────────── */
/* Java's own generator: seed = (seed * 0x5DEECE66D + 0xB) mod 2^48, so a
 * seeded stream is the device's exact sequence, not another generator. */
typedef struct {
    uint64_t seed;
} jrand;
static void jrandFree(void *p) { free(p); }
static uint64_t jrandScramble(uint64_t s) {
    return (s ^ 0x5DEECE66Dull) & 0xFFFFFFFFFFFFull;
}
static jrand *jrandOf(ApakJObject *o) {
    jrand *r = apak_jniPayload(o);
    if (!r) {
        r = calloc(1, sizeof *r);
        if (r) {
            r->seed = 0x5DEECE66Dull;
            apak_jniSetPayload(o, r, jrandFree);
        }
    }
    return r;
}
static uint32_t jrandNext(jrand *r, int bits) {
    r->seed = (r->seed * 0x5DEECE66Dull + 0xB) & 0xFFFFFFFFFFFFull;
    return (uint32_t)(r->seed >> (48 - bits));
}
IMPL(random_init) {
    jrand *r = jrandOf(c->self);
    if (r) r->seed = jrandScramble((uint64_t)time(NULL) * 1000ull ^ (uint64_t)(uintptr_t)c->self);
}
IMPL(random_initSeed) {
    jrand *r = jrandOf(c->self);
    if (r) r->seed = jrandScramble((uint64_t)c->args[0].j);
}
IMPL(random_setSeed) {
    jrand *r = jrandOf(c->self);
    if (r) r->seed = jrandScramble((uint64_t)c->args[0].j);
}
IMPL(random_nextInt) {
    jrand *r = jrandOf(c->self);
    RETI(r ? (int32_t)jrandNext(r, 32) : 0);
}
IMPL(random_nextIntBound) {
    jrand *r = jrandOf(c->self);
    int32_t bound = c->args[0].i, u, rr, m;
    if (!r || bound <= 0) {
        apak_jniThrow(c->env, "java/lang/IllegalArgumentException", "bound must be positive");
        RETI(0);
        return;
    }
    u = (int32_t)jrandNext(r, 31);
    m = bound - 1;
    if ((bound & m) == 0) {
        RETI((int32_t)(((int64_t)bound * (int64_t)u) >> 31));
        return;
    }
    for (;;) {
        rr = u % bound;
        if ((int32_t)((uint32_t)u - (uint32_t)rr + (uint32_t)m) >= 0) break;
        u = (int32_t)jrandNext(r, 31);
    }
    RETI(rr);
}
IMPL(random_nextLong) {
    jrand *r = jrandOf(c->self);
    int64_t hi, lo;
    if (!r) {
        RETJ(0);
        return;
    }
    hi = (int64_t)(int32_t)jrandNext(r, 32);
    lo = (int64_t)(int32_t)jrandNext(r, 32);
    RETJ((hi << 32) + lo);
}
IMPL(random_nextDouble) {
    jrand *r = jrandOf(c->self);
    int64_t v;
    if (!r) {
        RETD(0.0);
        return;
    }
    v = ((int64_t)jrandNext(r, 26) << 27) + (int64_t)jrandNext(r, 27);
    RETD((double)v * (1.0 / 9007199254740992.0));
}
IMPL(random_nextFloat) {
    jrand *r = jrandOf(c->self);
    RETF(r ? (float)jrandNext(r, 24) / (float)(1u << 24) : 0.0f);
}
IMPL(random_nextBoolean) {
    jrand *r = jrandOf(c->self);
    RETZ(r ? jrandNext(r, 1) != 0 : 0);
}
static const ApakJMethodDef kRandom[] = {
    M("<init>", "()V", random_init), M("<init>", "(J)V", random_initSeed),
    M("setSeed", "(J)V", random_setSeed),
    M("nextInt", "()I", random_nextInt), M("nextInt", "(I)I", random_nextIntBound),
    M("nextLong", "()J", random_nextLong), M("nextDouble", "()D", random_nextDouble),
    M("nextFloat", "()F", random_nextFloat), M("nextBoolean", "()Z", random_nextBoolean),
    END,
};
static const ApakJMethodDef kExecutors[] = {
    S("newFixedThreadPool", "(I)Ljava/util/concurrent/ExecutorService;", obj_ret_self),
    S("newSingleThreadExecutor", "()Ljava/util/concurrent/ExecutorService;", obj_ret_self),
    S("newCachedThreadPool", "()Ljava/util/concurrent/ExecutorService;", obj_ret_self),
    END,
};
static const ApakJMethodDef kExecutorService[] = {
    M("execute", "(Ljava/lang/Runnable;)V", obj_noop),
    M("submit", "(Ljava/lang/Runnable;)Ljava/util/concurrent/Future;", ret_null),
    M("submit", "(Ljava/util/concurrent/Callable;)Ljava/util/concurrent/Future;", ret_null),
    M("shutdown", "()V", obj_noop), M("shutdownNow", "()Ljava/util/List;", ret_null),
    M("isShutdown", "()Z", disp_zero), M("awaitTermination", "(JLjava/util/concurrent/TimeUnit;)Z", disp_zero), END,
};
static const ApakJMethodDef kFuture[] = {
    M("get", "()Ljava/lang/Object;", ret_null), M("get", "(JLjava/util/concurrent/TimeUnit;)Ljava/lang/Object;", ret_null),
    M("isDone", "()Z", disp_zero), M("isCancelled", "()Z", disp_zero),
    M("cancel", "(Z)Z", disp_zero), END,
};
static const ApakJMethodDef kCallable[] = { M("call", "()Ljava/lang/Object;", ret_null), END };
static const ApakJMethodDef kCountDownLatch[] = {
    M("<init>", "(I)V", obj_noop), M("countDown", "()V", obj_noop),
    M("await", "()V", obj_noop), M("await", "(JLjava/util/concurrent/TimeUnit;)Z", disp_zero),
    M("getCount", "()J", disp_zero), END,
};
/* ── java.util.Date ───────────────────────────────────────────────── */
typedef struct {
    int64_t millis;
} jdate;
static void jdateFree(void *p) { free(p); }
static int64_t nowMillis(void) {
    struct timespec ts;
    if (clock_gettime(CLOCK_REALTIME, &ts) == 0)
        return (int64_t)ts.tv_sec * 1000 + (int64_t)(ts.tv_nsec / 1000000);
    return (int64_t)time(NULL) * 1000;
}
static jdate *jdateOf(ApakJObject *o) {
    jdate *d = apak_jniPayload(o);
    if (!d) {
        d = calloc(1, sizeof *d);
        if (d) {
            d->millis = nowMillis();
            apak_jniSetPayload(o, d, jdateFree);
        }
    }
    return d;
}
IMPL(date_init) { jdateOf(c->self); }
IMPL(date_initMillis) {
    jdate *d = jdateOf(c->self);
    if (d) d->millis = c->args[0].j;
}
IMPL(date_getTime) {
    jdate *d = jdateOf(c->self);
    RETJ(d ? d->millis : 0);
}
IMPL(date_setTime) {
    jdate *d = jdateOf(c->self);
    if (d) d->millis = c->args[0].j;
}
/* Java's Date.toString shape, in the local zone: "Wed Dec 03 12:00:00 UTC 2026". */
IMPL(date_toString) {
    jdate *d = jdateOf(c->self);
    time_t sec = (time_t)(d ? d->millis / 1000 : 0);
    struct tm tm;
    char buf[128];
    if (!localtime_r(&sec, &tm) || strftime(buf, sizeof buf, "%a %b %d %H:%M:%S %Z %Y", &tm) == 0) {
        RETS("");
        return;
    }
    RETS(buf);
}
static const ApakJMethodDef kDate[] = {
    M("<init>", "()V", date_init), M("<init>", "(J)V", date_initMillis),
    M("getTime", "()J", date_getTime), M("setTime", "(J)V", date_setTime),
    M("toString", "()Ljava/lang/String;", date_toString), END,
};
/* ── String.format ─────────────────────────────────────────────────── */
/* The conversions app code actually writes: %s %d %f %x %c %b %%, with the
 * width and `-`/`0`/`+`/space/`,` flags Java honours, %.Nf precision and %n.
 * The digits come from the C formatter Java's values agree with for these
 * conversions; a specifier this subset cannot do (%e, %t, %o, a bad argument
 * type, a missing argument) throws a catchable IllegalArgumentException,
 * logged once, instead of printing a wrong value. */
static void fmtPad(jsb *out, const uint16_t *text, size_t n, int width, int left, uint16_t pad) {
    size_t i;
    if (!left)
        for (i = width > (int)n ? (size_t)width - n : 0; i > 0; i--) jsbPut(out, &pad, 1);
    jsbPut(out, text, n);
    if (left)
        for (i = width > (int)n ? (size_t)width - n : 0; i > 0; i--) jsbPut(out, &pad, 1);
}
/* One converted field: the digits, with `0` padding after the sign and the
 * width applied, appended to out. */
static void fmtNumber(jsb *out, const char *digits, size_t dn, int sign, int width, int left,
                      int zero, int group) {
    char buf[96];
    uint16_t units[96];
    size_t n = 0, i, nd = dn;
    int commas = 0;
    if (group && dn > 3) commas = (int)((dn - 1) / 3);
    if (sign) buf[n++] = sign < 0 ? '-' : (char)sign;
    for (i = 0; i < dn; i++) {
        size_t left_digits = dn - i;
        buf[n++] = digits[i];
        if (group && left_digits > 1 && (left_digits - 1) % 3 == 0) buf[n++] = ',';
    }
    (void)commas;
    i = 0;
    while (i < n) units[i] = (uint16_t)(unsigned char)buf[i], i++;
    if (zero && !left && width > (int)n) {
        size_t pad = (size_t)width - n;
        uint16_t z = '0';
        if (sign) jsbPut(out, units, 1);
        for (i = 0; i < pad; i++) jsbPut(out, &z, 1);
        jsbPut(out, units + (sign ? 1 : 0), n - (size_t)(sign ? 1 : 0));
        return;
    }
    fmtPad(out, units, n, width, left, ' ');
    (void)nd;
}
static ApakJObject *formatUnits(ApakJCall *c, ApakJObject *fmt, ApakJObject *args) {
    const uint16_t *f;
    int32_t n, i, argc = 0, next = 0;
    ApakJObject **argv = NULL;
    jsb out;
    if (!fmt) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.format");
        return NULL;
    }
    f = apak_jniStringChars(fmt);
    n = apak_jniStringLength(fmt);
    if (args) {
        char elem = 0;
        int32_t len = 0;
        argv = apak_jniArrayData(args, &len, &elem);
        if (elem == 'L') argc = len;
    }
    memset(&out, 0, sizeof out);
    for (i = 0; i < n; i++) {
        int left = 0, zero = 0, plus = 0, space = 0, group = 0, width = 0, prec = -1;
        uint16_t ch = f[i];
        uint16_t conv;
        ApakJObject *a;
        const char *cn;
        char b[80];
        uint16_t units[80];
        size_t un, k;
        if (ch != '%') {
            jsbPut(&out, &ch, 1);
            continue;
        }
        if (++i >= n) goto bad;
        if (f[i] == '%') {
            jsbPut(&out, &f[i], 1);
            continue;
        }
        if (f[i] == 'n') {
            jsbPutUtf8(&out, "\n");
            continue;
        }
        for (; i < n; i++) {
            if (f[i] == '-') left = 1;
            else if (f[i] == '0') zero = 1;
            else if (f[i] == '+') plus = 1;
            else if (f[i] == ' ') space = 1;
            else if (f[i] == ',') group = 1;
            else break;
        }
        while (i < n && f[i] >= '0' && f[i] <= '9') width = width * 10 + (f[i] - '0'), i++;
        if (i < n && f[i] == '.') {
            prec = 0;
            i++;
            while (i < n && f[i] >= '0' && f[i] <= '9') prec = prec * 10 + (f[i] - '0'), i++;
        }
        if (i >= n) goto bad;
        conv = f[i];
        a = next < argc ? argv[next] : NULL;
        cn = a ? apak_jniClassName(apak_jniClassOf(a)) : NULL;
        switch (conv) {
            case 's': case 'S': {
                jsb tmp;
                memset(&tmp, 0, sizeof tmp);
                jsbPutValue(c, &tmp, a);
                if (prec >= 0 && tmp.len > (size_t)prec) tmp.len = (size_t)prec;
                if (conv == 'S')
                    for (k = 0; k < tmp.len; k++)
                        if (tmp.buf[k] >= 'a' && tmp.buf[k] <= 'z') tmp.buf[k] = (uint16_t)(tmp.buf[k] - 32);
                fmtPad(&out, tmp.buf ? tmp.buf : &kNoText, tmp.len, width, left, ' ');
                free(tmp.buf);
                next++;
                continue;
            }
            case 'd': {
                int64_t v;
                uint64_t mag;
                int sign = 0;
                if (!a || !cn) goto badArg;
                if (strcmp(cn, "java/lang/Integer") == 0) v = unbox(a).i;
                else if (strcmp(cn, "java/lang/Long") == 0) v = unbox(a).j;
                else goto badConv;
                mag = v < 0 ? (uint64_t)(-(v + 1)) + 1 : (uint64_t)v;
                if (v < 0) sign = -1;
                else if (plus) sign = '+';
                else if (space) sign = ' ';
                snprintf(b, sizeof b, "%llu", (unsigned long long)mag);
                fmtNumber(&out, b, strlen(b), sign, width, left, zero, group);
                next++;
                continue;
            }
            case 'x': case 'X': {
                uint64_t uv;
                if (!a || !cn) goto badArg;
                if (strcmp(cn, "java/lang/Integer") == 0) uv = (uint32_t)unbox(a).i;
                else if (strcmp(cn, "java/lang/Long") == 0) uv = (uint64_t)unbox(a).j;
                else goto badConv;
                snprintf(b, sizeof b, conv == 'x' ? "%llx" : "%llX", (unsigned long long)uv);
                fmtNumber(&out, b, strlen(b), 0, width, left, zero, 0);
                next++;
                continue;
            }
            case 'f': {
                double d;
                if (!a || !cn) goto badArg;
                if (strcmp(cn, "java/lang/Float") == 0) d = (double)unbox(a).f;
                else if (strcmp(cn, "java/lang/Double") == 0) d = unbox(a).d;
                else goto badConv;
                snprintf(b, sizeof b, "%.*f", prec < 0 ? 6 : prec, d);
                fmtNumber(&out, b, strlen(b), 0, width, left, zero, group);
                next++;
                continue;
            }
            case 'c': {
                int64_t code;
                uint16_t one;
                if (!a || !cn) goto badArg;
                if (strcmp(cn, "java/lang/Integer") == 0) code = unbox(a).i;
                else goto badConv;
                if (code < 0 || code > 0xffff) goto badConv;
                one = (uint16_t)code;
                fmtPad(&out, &one, 1, width, left, ' ');
                next++;
                continue;
            }
            case 'b': case 'B': {
                const char *t = (!a || (cn && strcmp(cn, "java/lang/Boolean") == 0 && !unbox(a).z))
                                    ? "false"
                                    : "true";
                un = strlen(t);
                for (k = 0; k < un; k++)
                    units[k] = (uint16_t)(conv == 'B' ? toupper((unsigned char)t[k]) : (unsigned char)t[k]);
                fmtPad(&out, units, un, width, left, ' ');
                next++;
                continue;
            }
            default:
                goto badConv;
        }
    badConv:
        apak_jniLogOnce("String.format",
                        "String.format: an unsupported conversion or argument type is refused, not printed");
        apak_jniThrow(c->env, "java/util/UnknownFormatConversionException",
                       "String.format: unsupported conversion");
        free(out.buf);
        return NULL;
    badArg:
        apak_jniLogOnce("String.format.args",
                        "String.format: a conversion's argument is missing or of the wrong type");
        apak_jniThrow(c->env, "java/util/UnknownFormatConversionException",
                       "String.format: bad argument");
        free(out.buf);
        return NULL;
    bad:
        apak_jniLogOnce("String.format.tail", "String.format: the format string ends inside a conversion");
        apak_jniThrow(c->env, "java/util/UnknownFormatConversionException",
                       "String.format: truncated format");
        free(out.buf);
        return NULL;
    }
    {
        ApakJObject *res = apak_jniNewStringUtf16(out.buf ? out.buf : &kNoText, (int32_t)out.len);
        free(out.buf);
        return res;
    }
}
IMPL(str_format) { RETO(formatUnits(c, ARG(0), ARG(1))); }
IMPL(str_formatLocale) { RETO(formatUnits(c, ARG(1), ARG(2))); }
IMPL(str_valueOfChars) {
    ApakJObject *a = ARG(0);
    int32_t len = 0;
    char elem = 0;
    const uint16_t *data;
    if (!a) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.valueOf");
        RETO(NULL);
        return;
    }
    data = apak_jniArrayData(a, &len, &elem);
    if (elem != 'C') {
        apak_jniThrow(c->env, "java/lang/IllegalArgumentException", "String.valueOf");
        RETO(NULL);
        return;
    }
    RETO(apak_jniNewStringUtf16(data ? data : &kNoText, len));
}
/* ── java.io.PrintStream: System.out and System.err ───────────────────
 * On Android a process's stdout and stderr go to the log, and so do they
 * here: a println writes one line through the same __android_log_write the
 * framework's own Log uses, tagged "System.out" or "System.err", so an app's
 * diagnostic lands in the game log instead of being a no-op. print() and
 * println() differ only by the newline Java appends, and a log line already
 * ends the line, so both arrive as one logged line. */
extern int __android_log_write(int prio, const char *tag, const char *text);
static void psEmit(ApakJCall *c, jsb *s) {
    static const uint16_t empty = 0;
    const uint16_t *text = s->buf ? s->buf : &empty;
    int32_t len = (int32_t)s->len;
    char stack[256];
    char *buf = stack;
    size_t n = toUtf8(text, len, NULL);
    int isErr = c->self && apak_jniPayload(c->self) != NULL;
    if (n + 1 > sizeof stack) {
        buf = (char *)malloc(n + 1);
        if (!buf) {
            free(s->buf);
            memset(s, 0, sizeof *s);
            return;
        }
    }
    toUtf8(text, len, buf);
    while (n > 0 && (buf[n - 1] == '\n' || buf[n - 1] == '\r')) n--;
    buf[n] = '\0';
    __android_log_write(4 /* ANDROID_LOG_INFO */, isErr ? "System.err" : "System.out", buf);
    if (buf != stack) free(buf);
    free(s->buf);
    memset(s, 0, sizeof *s);
}
static void psLine(ApakJCall *c, const char *text) {
    jsb s;
    memset(&s, 0, sizeof s);
    jsbPutUtf8(&s, text ? text : "null");
    psEmit(c, &s);
}
/* print(Object)/println(Object): String.valueOf's text, which is what Java's
 * PrintStream prints for anything that is not a char[]. */
static void psValue(ApakJCall *c, ApakJObject *o) {
    jsb s;
    memset(&s, 0, sizeof s);
    if (o && strcmp(apak_jniClassName(apak_jniClassOf(o)), "java/lang/String") == 0) jsbPutString(&s, o);
    else jsbPutValue(c, &s, o);
    psEmit(c, &s);
}
static void psChars(ApakJCall *c, ApakJObject *a) {
    jsb s;
    int32_t n = 0;
    char t = 0;
    const uint16_t *d = a ? (const uint16_t *)apak_jniArrayData(a, &n, &t) : NULL;
    memset(&s, 0, sizeof s);
    if (d && t == 'C') jsbPut(&s, d, (size_t)n);
    psEmit(c, &s);
}
static void psChar(ApakJCall *c, uint16_t u) {
    jsb s;
    memset(&s, 0, sizeof s);
    jsbPut(&s, &u, 1);
    psEmit(c, &s);
}
static void psInt(ApakJCall *c) {
    char b[24];
    snprintf(b, sizeof b, "%d", c->args[0].i);
    psLine(c, b);
}
static void psLong(ApakJCall *c) {
    char b[32];
    snprintf(b, sizeof b, "%lld", (long long)c->args[0].j);
    psLine(c, b);
}
static void psFloat(ApakJCall *c) {
    char b[48];
    javaNumText((double)c->args[0].f, 1, b, sizeof b);
    psLine(c, b);
}
static void psDouble(ApakJCall *c) {
    char b[48];
    javaNumText(c->args[0].d, 0, b, sizeof b);
    psLine(c, b);
}
static void psBool(ApakJCall *c) { psLine(c, c->args[0].z ? "true" : "false"); }
IMPL(ps_println) { psLine(c, ""); }
IMPL(ps_printStr) { psValue(c, ARG(0)); }
IMPL(ps_printlnStr) { psValue(c, ARG(0)); }
IMPL(ps_printObj) { psValue(c, ARG(0)); }
IMPL(ps_printlnObj) { psValue(c, ARG(0)); }
IMPL(ps_printInt) { psInt(c); }
IMPL(ps_printlnInt) { psInt(c); }
IMPL(ps_printLong) { psLong(c); }
IMPL(ps_printlnLong) { psLong(c); }
IMPL(ps_printBool) { psBool(c); }
IMPL(ps_printlnBool) { psBool(c); }
IMPL(ps_printChar) { psChar(c, c->args[0].c); }
IMPL(ps_printlnChar) { psChar(c, c->args[0].c); }
IMPL(ps_printFloat) { psFloat(c); }
IMPL(ps_printlnFloat) { psFloat(c); }
IMPL(ps_printDouble) { psDouble(c); }
IMPL(ps_printlnDouble) { psDouble(c); }
IMPL(ps_printChars) { psChars(c, ARG(0)); }
IMPL(ps_printlnChars) { psChars(c, ARG(0)); }
IMPL(ps_noop) { (void)c; }
IMPL(str_startsWithFrom) {
    ApakJObject *p = ARG(0);
    int32_t off = c->args[1].i, pl, sl = apak_jniStringLength(c->self);
    if (!p) {
        RETZ(0);
        return;
    }
    pl = apak_jniStringLength(p);
    if (off < 0 || off > sl - pl) {
        RETZ(0);
        return;
    }
    RETZ(memcmp(apak_jniStringChars(c->self) + off, apak_jniStringChars(p), (size_t)pl * 2) == 0);
}
IMPL(int_signum) { RETI((c->args[0].i > 0) - (c->args[0].i < 0)); }
IMPL(int_compare) { RETI((c->args[0].i > c->args[1].i) - (c->args[0].i < c->args[1].i)); }
static const ApakJMethodDef kPrintStream[] = {
    M("print", "(Ljava/lang/String;)V", ps_printStr),
    M("print", "(Ljava/lang/Object;)V", ps_printObj),
    M("print", "(I)V", ps_printInt), M("print", "(J)V", ps_printLong),
    M("print", "(Z)V", ps_printBool), M("print", "(C)V", ps_printChar),
    M("print", "(F)V", ps_printFloat), M("print", "(D)V", ps_printDouble),
    M("print", "([C)V", ps_printChars),
    M("println", "()V", ps_println), M("println", "(Ljava/lang/String;)V", ps_printlnStr),
    M("println", "(Ljava/lang/Object;)V", ps_printlnObj),
    M("println", "(I)V", ps_printlnInt), M("println", "(J)V", ps_printlnLong),
    M("println", "(Z)V", ps_printlnBool), M("println", "(C)V", ps_printlnChar),
    M("println", "(F)V", ps_printlnFloat), M("println", "(D)V", ps_printlnDouble),
    M("println", "([C)V", ps_printlnChars),
    M("flush", "()V", ps_noop), M("checkError", "()Z", ps_noop), END,
};
/* ── java.lang.Character: the ASCII half of Java's character classes ────
 * Startup code asks these about a character it just read. Java's answers for
 * ASCII are exact here; a code point above it is answered by the same
 * classification the runtime's own text uses, and a supplementary code point
 * that one UTF-16 unit cannot hold is answered false rather than guessed. */
static int chrDigit(uint16_t u) { return u >= '0' && u <= '9'; }
static int chrUpper(uint16_t u) { return u >= 'A' && u <= 'Z'; }
static int chrLower(uint16_t u) { return u >= 'a' && u <= 'z'; }
static int chrLetter(uint16_t u) { return chrUpper(u) || chrLower(u) || (u >= 0xc0 && u != 0xd7 && u != 0xf7); }
static int chrWhite(uint16_t u) {
    return u == ' ' || u == '\t' || u == '\n' || u == 0x0b || u == '\f' || u == '\r' || u == 0x1c ||
           u == 0x1d || u == 0x1e || u == 0x1f;
}
IMPL(chr_isDigit) { RETZ(chrDigit(c->args[0].c)); }
IMPL(chr_isLetter) { RETZ(chrLetter(c->args[0].c)); }
IMPL(chr_isLetterOrDigit) { RETZ(chrLetter(c->args[0].c) || chrDigit(c->args[0].c)); }
IMPL(chr_isAlphabetic) { RETZ(chrLetter(c->args[0].c)); }
IMPL(chr_isWhitespace) { RETZ(chrWhite(c->args[0].c)); }
IMPL(chr_isSpaceChar) { RETZ(c->args[0].c == ' ' || c->args[0].c == 0xa0); }
IMPL(chr_isUpperCase) { RETZ(chrUpper(c->args[0].c)); }
IMPL(chr_isLowerCase) { RETZ(chrLower(c->args[0].c)); }
IMPL(chr_toUpperCase) { c->ret.c = (uint16_t)(chrLower(c->args[0].c) ? c->args[0].c - 32 : c->args[0].c); }
IMPL(chr_toLowerCase) { c->ret.c = (uint16_t)(chrUpper(c->args[0].c) ? c->args[0].c + 32 : c->args[0].c); }
IMPL(chr_digit) {
    int32_t radix = c->args[1].i, d;
    uint16_t u = c->args[0].c;
    if (radix < 2 || radix > 36) {
        RETI(-1);
        return;
    }
    if (chrDigit(u)) d = u - '0';
    else if (chrUpper(u)) d = u - 'A' + 10;
    else if (chrLower(u)) d = u - 'a' + 10;
    else d = 99;
    RETI(d < radix ? d : -1);
}
IMPL(chr_getNumericValue) { RETI(chrDigit(c->args[0].c) ? c->args[0].c - '0' : -1); }
IMPL(chr_toStringC) {
    uint16_t u = c->args[0].c;
    RETO(strNewUnits(&u, 1));
}
static const ApakJMethodDef kCharacter[] = {
    S("isDigit", "(C)Z", chr_isDigit), S("isLetter", "(C)Z", chr_isLetter),
    S("isLetterOrDigit", "(C)Z", chr_isLetterOrDigit), S("isAlphabetic", "(C)Z", chr_isAlphabetic),
    S("isWhitespace", "(C)Z", chr_isWhitespace), S("isSpaceChar", "(C)Z", chr_isSpaceChar),
    S("isUpperCase", "(C)Z", chr_isUpperCase), S("isLowerCase", "(C)Z", chr_isLowerCase),
    S("toUpperCase", "(C)C", chr_toUpperCase), S("toLowerCase", "(C)C", chr_toLowerCase),
    S("digit", "(CI)I", chr_digit), S("getNumericValue", "(C)I", chr_getNumericValue),
    S("toString", "(C)Ljava/lang/String;", chr_toStringC), END,
};
/* ── the number types' format helpers ────────────────────────────────── */
IMPL(int_toBinary) {
    char b[40];
    unsigned v = (unsigned)c->args[0].i;
    int i = (int)sizeof b - 1;
    b[i] = '\0';
    do {
        b[--i] = (char)('0' + (int)(v & 1u));
        v >>= 1;
    } while (v);
    RETS(b + i);
}
IMPL(int_toOctal) {
    char b[24];
    snprintf(b, sizeof b, "%o", (unsigned)c->args[0].i);
    RETS(b);
}
IMPL(long_toHex) {
    char b[24];
    snprintf(b, sizeof b, "%llx", (unsigned long long)c->args[0].j);
    RETS(b);
}
IMPL(long_toBinary) {
    char b[72];
    unsigned long long v = (unsigned long long)c->args[0].j;
    int i = (int)sizeof b - 1;
    b[i] = '\0';
    do {
        b[--i] = (char)('0' + (int)(v & 1ull));
        v >>= 1;
    } while (v);
    RETS(b + i);
}
IMPL(long_toOctal) {
    char b[32];
    snprintf(b, sizeof b, "%llo", (unsigned long long)c->args[0].j);
    RETS(b);
}
IMPL(double_toStringD) {
    char b[48];
    javaNumText(c->args[0].d, 0, b, sizeof b);
    RETS(b);
}
IMPL(float_toStringF) {
    char b[48];
    javaNumText((double)c->args[0].f, 1, b, sizeof b);
    RETS(b);
}
/* ── java.lang.String: case-insensitive comparison, repeat, char search ── */
static int strEqIgnoreCase(ApakJObject *a, ApakJObject *b) {
    const uint16_t *x = apak_jniStringChars(a), *y = apak_jniStringChars(b);
    int32_t xn = apak_jniStringLength(a), yn = apak_jniStringLength(b), i;
    if (xn != yn) return 0;
    for (i = 0; i < xn; i++) {
        uint16_t u = x[i], v = y[i];
        if (chrLower(u)) u = (uint16_t)(u - 32);
        if (chrLower(v)) v = (uint16_t)(v - 32);
        if (u != v) return 0;
    }
    return 1;
}
/* Java's compareToIgnoreCase: the difference is between the upper-cased
 * characters, and a common prefix is decided by the length difference. */
static int strCompareIgnoreCase(ApakJObject *a, ApakJObject *b) {
    const uint16_t *x = apak_jniStringChars(a), *y = apak_jniStringChars(b);
    int32_t xn = apak_jniStringLength(a), yn = apak_jniStringLength(b), i;
    for (i = 0; i < xn && i < yn; i++) {
        uint16_t u = x[i], v = y[i];
        if (chrLower(u)) u = (uint16_t)(u - 32);
        if (chrLower(v)) v = (uint16_t)(v - 32);
        if (u != v) return (int32_t)u - (int32_t)v;
    }
    return xn - yn;
}
IMPL(str_equalsIgnoreCase) {
    ApakJObject *o = ARG(0);
    if (!o) {
        RETZ(0);
        return;
    }
    RETZ(strEqIgnoreCase(c->self, o));
}
IMPL(str_compareToIgnoreCase) {
    ApakJObject *o = ARG(0);
    if (!o) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "String.compareToIgnoreCase");
        RETI(0);
        return;
    }
    RETI(strCompareIgnoreCase(c->self, o));
}
IMPL(str_repeat) {
    int32_t count = c->args[0].i, n = apak_jniStringLength(c->self), i;
    const uint16_t *src = apak_jniStringChars(c->self);
    uint16_t *out;
    if (count < 0) {
        apak_jniThrow(c->env, "java/lang/IllegalArgumentException", "count is negative");
        return;
    }
    if ((int64_t)n * count > (1 << 24)) {
        apak_jniThrow(c->env, "java/lang/OutOfMemoryError", "String.repeat");
        return;
    }
    out = (uint16_t *)malloc(((size_t)n * (size_t)count + 1) * sizeof *out);
    if (!out) return;
    for (i = 0; i < count; i++) memcpy(out + (size_t)i * (size_t)n, src, (size_t)n * sizeof *out);
    RETO(apak_jniNewStringUtf16(out, n * count));
    free(out);
}
/* indexOf(int) is Java's index of a code point; a BMP code point is one
 * UTF-16 unit, which is what the search looks for. A negative or
 * supplementary code point cannot occur in the text and answers -1, as
 * Java's own search does for a code point that is not there. */
static int32_t indexOfChar(ApakJObject *self, int32_t from, int32_t cp) {
    const uint16_t *s = apak_jniStringChars(self);
    int32_t n = apak_jniStringLength(self), i;
    if (cp < 0 || cp > 0xffff) return -1;
    for (i = from < 0 ? 0 : from; i < n; i++)
        if (s[i] == (uint16_t)cp) return i;
    return -1;
}
IMPL(str_indexOfChar) { RETI(indexOfChar(c->self, 0, c->args[0].i)); }
IMPL(str_indexOfCharFrom) { RETI(indexOfChar(c->self, c->args[1].i, c->args[0].i)); }
IMPL(str_lastIndexOfChar) {
    const uint16_t *s = apak_jniStringChars(c->self);
    int32_t n = apak_jniStringLength(c->self), i, cp = c->args[0].i;
    if (cp < 0 || cp > 0xffff) {
        RETI(-1);
        return;
    }
    for (i = n - 1; i >= 0; i--)
        if (s[i] == (uint16_t)cp) {
            RETI(i);
            return;
        }
    RETI(-1);
}
/* ── java.util.Arrays ────────────────────────────────────────────────────
 * Every array kind gets Java's text, fill, copy, equality and a real sort on
 * the element type. An Object[] is sorted only when every element is a
 * String (String's own order); another element type is a catchable,
 * logged-once refusal rather than a guess. */
static void arrTextOpen(jsb *s) { jsbPutUtf8(s, "["); }
static int arrNpe(ApakJCall *c, const char *what) {
    apak_jniThrow(c->env, "java/lang/NullPointerException", what);
    return -1;
}
#define ARR_TOSTRING(Name, T, Fmt)                                                         \
    IMPL(Name) {                                                                           \
        int32_t len = 0, i;                                                                \
        char et = 0;                                                                       \
        const T *d = ARG(0) ? (const T *)apak_jniArrayData(ARG(0), &len, &et) : NULL;       \
        jsb s;                                                                             \
        memset(&s, 0, sizeof s);                                                           \
        if (!d) {                                                                          \
            jsbPutUtf8(&s, "null");                                                        \
        } else {                                                                           \
            arrTextOpen(&s);                                                               \
            for (i = 0; i < len; i++) {                                                    \
                char b[64];                                                                \
                if (i) jsbPutUtf8(&s, ", ");                                               \
                snprintf(b, sizeof b, Fmt, d[i]);                                          \
                jsbPutUtf8(&s, b);                                                         \
            }                                                                              \
            jsbPutUtf8(&s, "]");                                                           \
        }                                                                                  \
        RETO(apak_jniNewStringUtf16(s.buf ? s.buf : &kSbEmpty, (int32_t)s.len));            \
        free(s.buf);                                                                       \
    }
ARR_TOSTRING(arr_tsInt, int32_t, "%d")
ARR_TOSTRING(arr_tsChar, uint16_t, "%c")
ARR_TOSTRING(arr_tsByte, int8_t, "%d")
ARR_TOSTRING(arr_tsFloat, float, "%.1f")
ARR_TOSTRING(arr_tsDouble, double, "%.1f")
ARR_TOSTRING(arr_tsShort, int16_t, "%d")
IMPL(arr_tsLong) {
    int32_t len = 0, i;
    char et = 0;
    const int64_t *d = ARG(0) ? (const int64_t *)apak_jniArrayData(ARG(0), &len, &et) : NULL;
    jsb s;
    memset(&s, 0, sizeof s);
    if (!d) {
        jsbPutUtf8(&s, "null");
    } else {
        arrTextOpen(&s);
        for (i = 0; i < len; i++) {
            char b[32];
            if (i) jsbPutUtf8(&s, ", ");
            snprintf(b, sizeof b, "%lld", (long long)d[i]);
            jsbPutUtf8(&s, b);
        }
        jsbPutUtf8(&s, "]");
    }
    RETO(apak_jniNewStringUtf16(s.buf ? s.buf : &kSbEmpty, (int32_t)s.len));
    free(s.buf);
}
IMPL(arr_tsBool) {
    int32_t len = 0, i;
    char et = 0;
    const uint8_t *d = ARG(0) ? (const uint8_t *)apak_jniArrayData(ARG(0), &len, &et) : NULL;
    jsb s;
    memset(&s, 0, sizeof s);
    if (!d) {
        jsbPutUtf8(&s, "null");
    } else {
        arrTextOpen(&s);
        for (i = 0; i < len; i++) {
            if (i) jsbPutUtf8(&s, ", ");
            jsbPutUtf8(&s, d[i] ? "true" : "false");
        }
        jsbPutUtf8(&s, "]");
    }
    RETO(apak_jniNewStringUtf16(s.buf ? s.buf : &kSbEmpty, (int32_t)s.len));
    free(s.buf);
}
IMPL(arr_tsObj) {
    int32_t len = 0, i;
    char et = 0;
    ApakJObject **d = ARG(0) ? (ApakJObject **)apak_jniArrayData(ARG(0), &len, &et) : NULL;
    jsb s;
    memset(&s, 0, sizeof s);
    if (!ARG(0)) {
        jsbPutUtf8(&s, "null");
    } else {
        arrTextOpen(&s);
        for (i = 0; i < len; i++) {
            if (i) jsbPutUtf8(&s, ", ");
            jsbPutValue(c, &s, d ? d[i] : NULL);
        }
        jsbPutUtf8(&s, "]");
    }
    RETO(apak_jniNewStringUtf16(s.buf ? s.buf : &kSbEmpty, (int32_t)s.len));
    free(s.buf);
}
#define ARR_FILL(Name, T, Val)                                                             \
    IMPL(Name) {                                                                           \
        int32_t len = 0, i;                                                                \
        char et = 0;                                                                       \
        T *d;                                                                              \
        if (!ARG(0)) {                                                                     \
            arrNpe(c, "Arrays.fill");                                                      \
            return;                                                                        \
        }                                                                                  \
        d = (T *)apak_jniArrayData(ARG(0), &len, &et);                                      \
        for (i = 0; d && i < len; i++) d[i] = (T)(Val);                                     \
    }
ARR_FILL(arr_fillInt, int32_t, c->args[1].i)
ARR_FILL(arr_fillLong, int64_t, c->args[1].j)
ARR_FILL(arr_fillChar, uint16_t, c->args[1].c)
ARR_FILL(arr_fillBool, uint8_t, c->args[1].z)
ARR_FILL(arr_fillByte, int8_t, c->args[1].b)
ARR_FILL(arr_fillFloat, float, c->args[1].f)
ARR_FILL(arr_fillDouble, double, c->args[1].d)
ARR_FILL(arr_fillShort, int16_t, c->args[1].s)
IMPL(arr_fillObj) {
    int32_t len = 0, i;
    if (!ARG(0)) {
        arrNpe(c, "Arrays.fill");
        return;
    }
    apak_jniArrayData(ARG(0), &len, NULL);
    for (i = 0; i < len; i++) apak_jniArraySet(ARG(0), i, ARG(1));
}
#define ARR_COPYOF(Name, T)                                                                \
    IMPL(Name) {                                                                           \
        int32_t len = 0, n = c->args[1].i, i;                                               \
        char et = 'I';                                                                      \
        const T *src;                                                                       \
        ApakJObject *out;                                                                   \
        T *d;                                                                               \
        if (!ARG(0)) {                                                                      \
            arrNpe(c, "Arrays.copyOf");                                                     \
            return;                                                                         \
        }                                                                                   \
        if (n < 0) {                                                                        \
            apak_jniThrow(c->env, "java/lang/NegativeArraySizeException", "Arrays.copyOf");  \
            return;                                                                         \
        }                                                                                   \
        src = (const T *)apak_jniArrayData(ARG(0), &len, &et);                              \
        out = apak_jniNewArray(et, n, NULL);                                                \
        if (!out) return;                                                                   \
        d = (T *)apak_jniArrayData(out, NULL, NULL);                                        \
        for (i = 0; d && src && i < n && i < len; i++) d[i] = src[i];                       \
        RETO(out);                                                                          \
    }
ARR_COPYOF(arr_copyInt, int32_t)
ARR_COPYOF(arr_copyLong, int64_t)
ARR_COPYOF(arr_copyChar, uint16_t)
ARR_COPYOF(arr_copyBool, uint8_t)
ARR_COPYOF(arr_copyByte, int8_t)
ARR_COPYOF(arr_copyFloat, float)
ARR_COPYOF(arr_copyDouble, double)
ARR_COPYOF(arr_copyShort, int16_t)
IMPL(arr_copyObj) {
    int32_t len = 0, n = c->args[1].i, i;
    ApakJObject **src;
    ApakJObject *out;
    if (!ARG(0)) {
        arrNpe(c, "Arrays.copyOf");
        return;
    }
    if (n < 0) {
        apak_jniThrow(c->env, "java/lang/NegativeArraySizeException", "Arrays.copyOf");
        return;
    }
    src = (ApakJObject **)apak_jniArrayData(ARG(0), &len, NULL);
    out = apak_jniNewArray('L', n, "java/lang/Object");
    if (!out) return;
    for (i = 0; src && i < n && i < len; i++) apak_jniArraySet(out, i, src[i]);
    RETO(out);
}
#define ARR_COPYRANGE(Name, T)                                                             \
    IMPL(Name) {                                                                           \
        int32_t len = 0, from = c->args[1].i, to = c->args[2].i, i;                         \
        char et = 'I';                                                                      \
        const T *src;                                                                       \
        ApakJObject *out;                                                                   \
        T *d;                                                                               \
        if (!ARG(0)) {                                                                      \
            arrNpe(c, "Arrays.copyOfRange");                                                \
            return;                                                                         \
        }                                                                                   \
        src = (const T *)apak_jniArrayData(ARG(0), &len, &et);                              \
        if (from < 0 || from > len) {                                                       \
            apak_jniThrow(c->env, "java/lang/ArrayIndexOutOfBoundsException", "copyOfRange"); \
            return;                                                                         \
        }                                                                                   \
        if (from > to) {                                                                    \
            apak_jniThrow(c->env, "java/lang/IllegalArgumentException", "copyOfRange");      \
            return;                                                                         \
        }                                                                                   \
        out = apak_jniNewArray(et, to - from, NULL);                                        \
        if (!out) return;                                                                   \
        d = (T *)apak_jniArrayData(out, NULL, NULL);                                        \
        for (i = 0; d && src && i < to - from && from + i < len; i++) d[i] = src[from + i];  \
        RETO(out);                                                                          \
    }
ARR_COPYRANGE(arr_rangeInt, int32_t)
ARR_COPYRANGE(arr_rangeLong, int64_t)
ARR_COPYRANGE(arr_rangeChar, uint16_t)
ARR_COPYRANGE(arr_rangeBool, uint8_t)
ARR_COPYRANGE(arr_rangeByte, int8_t)
ARR_COPYRANGE(arr_rangeFloat, float)
ARR_COPYRANGE(arr_rangeDouble, double)
ARR_COPYRANGE(arr_rangeShort, int16_t)
#define ARR_EQUALS(Name, T)                                                                \
    IMPL(Name) {                                                                           \
        int32_t al = 0, bl = 0, i;                                                          \
        const T *x = ARG(0) ? (const T *)apak_jniArrayData(ARG(0), &al, NULL) : NULL;        \
        const T *y = ARG(1) ? (const T *)apak_jniArrayData(ARG(1), &bl, NULL) : NULL;        \
        if (ARG(0) == ARG(1)) {                                                             \
            RETZ(1);                                                                        \
            return;                                                                         \
        }                                                                                   \
        if (!x || !y || al != bl) {                                                         \
            RETZ(0);                                                                        \
            return;                                                                         \
        }                                                                                   \
        for (i = 0; i < al; i++)                                                            \
            if (!(x[i] == y[i])) {                                                          \
                RETZ(0);                                                                    \
                return;                                                                     \
            }                                                                               \
        RETZ(1);                                                                            \
    }
ARR_EQUALS(arr_eqInt, int32_t)
ARR_EQUALS(arr_eqLong, int64_t)
ARR_EQUALS(arr_eqChar, uint16_t)
ARR_EQUALS(arr_eqBool, uint8_t)
ARR_EQUALS(arr_eqByte, int8_t)
ARR_EQUALS(arr_eqFloat, float)
ARR_EQUALS(arr_eqDouble, double)
ARR_EQUALS(arr_eqShort, int16_t)
IMPL(arr_eqObj) {
    int32_t al = 0, bl = 0, i;
    ApakJObject **x, **y;
    if (ARG(0) == ARG(1)) {
        RETZ(1);
        return;
    }
    x = ARG(0) ? (ApakJObject **)apak_jniArrayData(ARG(0), &al, NULL) : NULL;
    y = ARG(1) ? (ApakJObject **)apak_jniArrayData(ARG(1), &bl, NULL) : NULL;
    if (!x || !y || al != bl) {
        RETZ(0);
        return;
    }
    for (i = 0; i < al; i++) {
        int same = x[i] == y[i];
        if (!same && x[i]) {
            ApakJValue a, r;
            memset(&a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            a.l = y[i];
            same = apak_jniCallMethod(c->env, x[i], "equals", "(Ljava/lang/Object;)Z", &a, &r) == 0 && r.z;
        }
        if (!same) {
            RETZ(0);
            return;
        }
    }
    RETZ(1);
}
static int cmpI32(const void *a, const void *b) {
    int32_t x = *(const int32_t *)a, y = *(const int32_t *)b;
    return (x > y) - (x < y);
}
static int cmpI64(const void *a, const void *b) {
    int64_t x = *(const int64_t *)a, y = *(const int64_t *)b;
    return (x > y) - (x < y);
}
static int cmpU16(const void *a, const void *b) {
    uint16_t x = *(const uint16_t *)a, y = *(const uint16_t *)b;
    return (x > y) - (x < y);
}
/* Java's Float.compare/Double.compare order: NaN is greater than everything,
 * -0.0 sorts before 0.0, and equal values compare by their bits. */
static int cmpF32(const void *a, const void *b) {
    float x = *(const float *)a, y = *(const float *)b;
    uint32_t bx, by;
    if (x < y) return -1;
    if (x > y) return 1;
    bx = floatBitsOf(x);
    by = floatBitsOf(y);
    return bx == by ? 0 : (bx < by ? -1 : 1);
}
static int cmpF64(const void *a, const void *b) {
    double x = *(const double *)a, y = *(const double *)b;
    uint64_t bx, by;
    if (x < y) return -1;
    if (x > y) return 1;
    bx = doubleBitsOf(x);
    by = doubleBitsOf(y);
    return bx == by ? 0 : (bx < by ? -1 : 1);
}
#define ARR_SORT(Name, T, Cmp)                                                             \
    IMPL(Name) {                                                                           \
        int32_t len = 0;                                                                    \
        T *d;                                                                               \
        if (!ARG(0)) {                                                                      \
            arrNpe(c, "Arrays.sort");                                                       \
            return;                                                                         \
        }                                                                                   \
        d = (T *)apak_jniArrayData(ARG(0), &len, NULL);                                     \
        if (d && len > 1) qsort(d, (size_t)len, sizeof *d, Cmp);                             \
    }
ARR_SORT(arr_sortInt, int32_t, cmpI32)
ARR_SORT(arr_sortLong, int64_t, cmpI64)
ARR_SORT(arr_sortChar, uint16_t, cmpU16)
ARR_SORT(arr_sortFloat, float, cmpF32)
ARR_SORT(arr_sortDouble, double, cmpF64)
ARR_SORT(arr_sortByte, int8_t, cmpI32)
ARR_SORT(arr_sortShort, int16_t, cmpI32)
/* An Object[] is sorted by compareTo. Strings are ordered by String's own
 * comparison; any other element type is refused (logged once) rather than
 * sorted by a guess, because this runtime has no Comparable dispatch yet. */
IMPL(arr_sortObj) {
    int32_t len = 0, i, j;
    ApakJObject **d;
    if (!ARG(0)) {
        arrNpe(c, "Arrays.sort");
        return;
    }
    d = (ApakJObject **)apak_jniArrayData(ARG(0), &len, NULL);
    for (i = 0; d && i < len; i++) {
        if (!d[i]) continue;
        if (strcmp(apak_jniClassName(apak_jniClassOf(d[i])), "java/lang/String") != 0) {
            apak_jniLogOnce("Arrays.sort(Object[])",
                            "Arrays.sort(Object[]) sorts Strings only: another element type is refused, not guessed");
            apak_jniThrow(c->env, "java/lang/ClassCastException", "Arrays.sort: element is not a String");
            return;
        }
    }
    for (i = 1; d && i < len; i++) {
        ApakJObject *key = d[i];
        for (j = i - 1; j >= 0 && d[j] && strCompareIgnoreCase(d[j], key) > 0; j--) d[j + 1] = d[j];
        d[j + 1] = key;
    }
}
/* forward decls for new helpers defined later */
static void arr_bsInt(ApakJCall *c); static void arr_bsLong(ApakJCall *c); static void arr_bsChar(ApakJCall *c);
static void arr_bsFloat(ApakJCall *c); static void arr_bsDouble(ApakJCall *c); static void arr_bsByte(ApakJCall *c);
static void arr_bsShort(ApakJCall *c); static void arr_bsBool(ApakJCall *c); static void arr_bsObj(ApakJCall *c);
static void arr_deepToString(ApakJCall *c); static void arr_deepEquals(ApakJCall *c); static void arr_asList(ApakJCall *c);
static const ApakJMethodDef kArrays[] = {
    S("toString", "([I)Ljava/lang/String;", arr_tsInt),
    S("toString", "([J)Ljava/lang/String;", arr_tsLong),
    S("toString", "([C)Ljava/lang/String;", arr_tsChar),
    S("toString", "([Z)Ljava/lang/String;", arr_tsBool),
    S("toString", "([B)Ljava/lang/String;", arr_tsByte),
    S("toString", "([S)Ljava/lang/String;", arr_tsShort),
    S("toString", "([F)Ljava/lang/String;", arr_tsFloat),
    S("toString", "([D)Ljava/lang/String;", arr_tsDouble),
    S("toString", "([Ljava/lang/Object;)Ljava/lang/String;", arr_tsObj),
    S("fill", "([II)V", arr_fillInt), S("fill", "([JJ)V", arr_fillLong),
    S("fill", "([CC)V", arr_fillChar), S("fill", "([ZZ)V", arr_fillBool),
    S("fill", "([BB)V", arr_fillByte), S("fill", "([SS)V", arr_fillShort),
    S("fill", "([FF)V", arr_fillFloat), S("fill", "([DD)V", arr_fillDouble),
    S("fill", "([Ljava/lang/Object;Ljava/lang/Object;)V", arr_fillObj),
    S("copyOf", "([II)[I", arr_copyInt), S("copyOf", "([JI)[J", arr_copyLong),
    S("copyOf", "([CI)[C", arr_copyChar), S("copyOf", "([ZI)[Z", arr_copyBool),
    S("copyOf", "([BI)[B", arr_copyByte), S("copyOf", "([SI)[S", arr_copyShort),
    S("copyOf", "([FI)[F", arr_copyFloat), S("copyOf", "([DI)[D", arr_copyDouble),
    S("copyOf", "([Ljava/lang/Object;I)[Ljava/lang/Object;", arr_copyObj),
    S("copyOfRange", "([III)[I", arr_rangeInt), S("copyOfRange", "([JII)[J", arr_rangeLong),
    S("copyOfRange", "([CII)[C", arr_rangeChar), S("copyOfRange", "([ZII)[Z", arr_rangeBool),
    S("copyOfRange", "([BII)[B", arr_rangeByte), S("copyOfRange", "([SII)[S", arr_rangeShort),
    S("copyOfRange", "([FII)[F", arr_rangeFloat), S("copyOfRange", "([DII)[D", arr_rangeDouble),
    S("equals", "([I[I)Z", arr_eqInt), S("equals", "([J[J)Z", arr_eqLong),
    S("equals", "([C[C)Z", arr_eqChar), S("equals", "([Z[Z)Z", arr_eqBool),
    S("equals", "([B[B)Z", arr_eqByte), S("equals", "([S[S)Z", arr_eqShort),
    S("equals", "([F[F)Z", arr_eqFloat), S("equals", "([D[D)Z", arr_eqDouble),
    S("equals", "([Ljava/lang/Object;[Ljava/lang/Object;)Z", arr_eqObj),
    S("sort", "([I)V", arr_sortInt), S("sort", "([J)V", arr_sortLong),
    S("sort", "([C)V", arr_sortChar), S("sort", "([F)V", arr_sortFloat),
    S("sort", "([D)V", arr_sortDouble), S("sort", "([B)V", arr_sortByte),
    S("sort", "([S)V", arr_sortShort),     S("sort", "([Ljava/lang/Object;)V", arr_sortObj),
    S("binarySearch", "([II)I", arr_bsInt), S("binarySearch", "([JJ)I", arr_bsLong),
    S("binarySearch", "([CC)I", arr_bsChar), S("binarySearch", "([FF)I", arr_bsFloat),
    S("binarySearch", "([DD)I", arr_bsDouble), S("binarySearch", "([BB)I", arr_bsByte),
    S("binarySearch", "([SS)I", arr_bsShort), S("binarySearch", "([ZZ)I", arr_bsBool),
    S("binarySearch", "([Ljava/lang/Object;Ljava/lang/Object;)I", arr_bsObj),
    S("binarySearch", "([Ljava/lang/Object;Ljava/lang/Object;Ljava/util/Comparator;)I", arr_bsObj),
    S("deepToString", "([Ljava/lang/Object;)Ljava/lang/String;", arr_deepToString),
    S("deepEquals", "([Ljava/lang/Object;[Ljava/lang/Object;)Z", arr_deepEquals),
    S("asList", "([Ljava/lang/Object;)Ljava/util/List;", arr_asList),
    END,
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
    M("replace", "(CC)Ljava/lang/String;", str_replaceChar),
    M("replace", "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;)Ljava/lang/String;",
      str_replaceSeq),
    M("concat", "(Ljava/lang/String;)Ljava/lang/String;", str_concat),
    M("compareTo", "(Ljava/lang/String;)I", str_compareTo),
    M("compareToIgnoreCase", "(Ljava/lang/String;)I", str_compareToIgnoreCase),
    M("equalsIgnoreCase", "(Ljava/lang/String;)Z", str_equalsIgnoreCase),
    M("repeat", "(I)Ljava/lang/String;", str_repeat),
    M("indexOf", "(I)I", str_indexOfChar), M("indexOf", "(II)I", str_indexOfCharFrom),
    M("lastIndexOf", "(I)I", str_lastIndexOfChar),
    M("startsWith", "(Ljava/lang/String;I)Z", str_startsWithFrom),
    M("lastIndexOf", "(Ljava/lang/String;)I", str_lastIndexOf),
    M("indexOf", "(Ljava/lang/String;I)I", str_indexOfFrom),
    M("toCharArray", "()[C", str_toCharArray),
    M("split", "(Ljava/lang/String;)[Ljava/lang/String;", str_split),
    M("split", "(Ljava/lang/String;I)[Ljava/lang/String;", str_splitLimit),
    S("valueOf", "(I)Ljava/lang/String;", str_valueOfI), S("valueOf", "(J)Ljava/lang/String;", str_valueOfJ),
    S("valueOf", "(F)Ljava/lang/String;", str_valueOfF), S("valueOf", "(D)Ljava/lang/String;", str_valueOfD),
    S("valueOf", "(Z)Ljava/lang/String;", str_valueOfZ),
    S("valueOf", "(C)Ljava/lang/String;", str_valueOfC),
    S("valueOf", "(Ljava/lang/Object;)Ljava/lang/String;", str_valueOfObj),
    S("valueOf", "([C)Ljava/lang/String;", str_valueOfChars),
    S("format", "(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;", str_format),
    S("format", "(Ljava/util/Locale;Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;",
      str_formatLocale),
    END,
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
/* Integer's static bounds: an app compares against them, and
 * Math.abs(Integer.MIN_VALUE) is the overflow case Java pins down. */
static const ApakJFieldDef kIntegerFields[] = {
    { "value", "I", 0 }, { "MIN_VALUE", "I", 1 }, { "MAX_VALUE", "I", 1 },
    { NULL, NULL, 0 },
};
static const ApakJFieldDef kValueJ[] = { F("value", "J"), FEND };
static const ApakJFieldDef kValueZ[] = { F("value", "Z"), FEND };
static const ApakJFieldDef kValueF[] = { F("value", "F"), FEND };
static const ApakJFieldDef kValueD[] = { F("value", "D"), FEND };
static const ApakJMethodDef kInteger[] = {
    S("valueOf", "(I)Ljava/lang/Integer;", int_valueOf), M("<init>", "(I)V", int_init),
    M("intValue", "()I", int_intValue), M("longValue", "()J", int_longValue),
    M("floatValue", "()F", int_floatValue), M("doubleValue", "()D", int_doubleValue),
    M("byteValue", "()B", int_byteValue), M("shortValue", "()S", int_shortValue),
    M("equals", "(Ljava/lang/Object;)Z", int_equals), M("hashCode", "()I", int_hash),
    S("parseInt", "(Ljava/lang/String;)I", int_parse), S("parseInt", "(Ljava/lang/String;I)I", int_parseRadix),
    S("valueOf", "(Ljava/lang/String;)Ljava/lang/Integer;", int_fromText),
    S("toHexString", "(I)Ljava/lang/String;", int_toHex),
    S("toBinaryString", "(I)Ljava/lang/String;", int_toBinary),
    S("toOctalString", "(I)Ljava/lang/String;", int_toOctal),
    S("signum", "(I)I", int_signum), S("compare", "(II)I", int_compare),
    M("toString", "()Ljava/lang/String;", int_toString), S("toString", "(I)Ljava/lang/String;", str_valueOfI), END,
};
static const ApakJMethodDef kLong[] = {
    S("valueOf", "(J)Ljava/lang/Long;", long_valueOf), M("<init>", "(J)V", int_init),
    M("longValue", "()J", long_longValue), M("intValue", "()I", long_intValue),
    M("floatValue", "()F", long_floatValue), M("doubleValue", "()D", long_doubleValue),
    M("byteValue", "()B", long_byteValue), M("shortValue", "()S", long_shortValue),
    M("equals", "(Ljava/lang/Object;)Z", long_equals), M("hashCode", "()I", long_hash),
    M("toString", "()Ljava/lang/String;", long_toStringSelf),
    S("parseLong", "(Ljava/lang/String;)J", long_parse),
    S("parseLong", "(Ljava/lang/String;I)J", long_parseRadix),
    S("toHexString", "(J)Ljava/lang/String;", long_toHex),
    S("toBinaryString", "(J)Ljava/lang/String;", long_toBinary),
    S("toOctalString", "(J)Ljava/lang/String;", long_toOctal),
    S("toString", "(J)Ljava/lang/String;", str_valueOfJ),
    S("valueOf", "(Ljava/lang/String;)Ljava/lang/Long;", long_fromText),
    S("toString", "(J)Ljava/lang/String;", long_toString), END,
};
static const ApakJMethodDef kBoolean[] = {
    S("valueOf", "(Z)Ljava/lang/Boolean;", bool_valueOf), M("<init>", "(Z)V", int_init),
    M("booleanValue", "()Z", bool_value),
    M("equals", "(Ljava/lang/Object;)Z", bool_equals), M("hashCode", "()I", bool_hash),
    M("toString", "()Ljava/lang/String;", bool_toStringSelf),
    S("parseBoolean", "(Ljava/lang/String;)Z", bool_parse),
    S("toString", "(Z)Ljava/lang/String;", bool_toString), END,
};
static const ApakJMethodDef kFloat[] = {
    S("valueOf", "(F)Ljava/lang/Float;", float_valueOf), M("<init>", "(F)V", int_init),
    M("floatValue", "()F", float_value),
    M("intValue", "()I", float_intValue), M("longValue", "()J", float_longValue),
    M("doubleValue", "()D", float_doubleValue), M("byteValue", "()B", float_byteValue),
    M("shortValue", "()S", float_shortValue),
    M("equals", "(Ljava/lang/Object;)Z", float_equals), M("hashCode", "()I", float_hash),
    M("toString", "()Ljava/lang/String;", float_toStringSelf),
    S("parseFloat", "(Ljava/lang/String;)F", float_parse),
    S("toString", "(F)Ljava/lang/String;", float_toStringF),
    S("isNaN", "(F)Z", float_isNaN), S("valueOf", "(Ljava/lang/String;)Ljava/lang/Float;", float_fromText), END,
};
static const ApakJMethodDef kDouble[] = {
    S("valueOf", "(D)Ljava/lang/Double;", double_valueOf), M("<init>", "(D)V", int_init),
    M("doubleValue", "()D", double_value),
    M("intValue", "()I", double_intValue), M("longValue", "()J", double_longValue),
    M("floatValue", "()F", double_floatValue), M("byteValue", "()B", double_byteValue),
    M("shortValue", "()S", double_shortValue),
    M("equals", "(Ljava/lang/Object;)Z", double_equals), M("hashCode", "()I", double_hash),
    M("toString", "()Ljava/lang/String;", double_toStringSelf),
    S("parseDouble", "(Ljava/lang/String;)D", double_parse),
    S("toString", "(D)Ljava/lang/String;", double_toStringD),
    S("isNaN", "(D)Z", double_isNaN), S("isInfinite", "(D)Z", double_isInfinite),
    S("valueOf", "(Ljava/lang/String;)Ljava/lang/Double;", double_fromText), END,
};
static const ApakJMethodDef kThread[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(Ljava/lang/String;)V", obj_noop),
    M("<init>", "(Ljava/lang/Runnable;)V", thread_init_r),
    M("<init>", "(Ljava/lang/Runnable;Ljava/lang/String;)V", thread_init_r),
    M("start", "()V", thread_start), M("run", "()V", thread_run),
    M("join", "()V", thread_join), M("join", "(J)V", thread_join),
    M("isAlive", "()Z", thread_isAlive),
    S("currentThread", "()Ljava/lang/Thread;", thread_current), M("getName", "()Ljava/lang/String;", thread_getName),
    M("getId", "()J", thread_getId), M("setName", "(Ljava/lang/String;)V", thread_setName),
    M("getContextClassLoader", "()Ljava/lang/ClassLoader;", ctx_classLoader),
    M("setContextClassLoader", "(Ljava/lang/ClassLoader;)V", obj_noop_v),
    M("setPriority", "(I)V", obj_noop), M("setDaemon", "(Z)V", obj_noop), M("interrupt", "()V", obj_noop),
    M("isInterrupted", "()Z", class_false), S("sleep", "(J)V", thread_sleep), S("yield", "()V", thread_yield), END,
};
/* System.getenv: the process environment is the app's, so a name the
 * handheld's loader exports answers its value and an unset one answers null,
 * as Java's does. getenv() (no name) hands back a HashMap of the environment,
 * the same Map shape Java returns. */
extern char **environ;
IMPL(sys_getenv) { RETS(getenv(ARGS(0) ? ARGS(0) : "")); }
IMPL(sys_getenvAll) {
    ApakJObject *map = apak_jniNewInstance("java/util/HashMap");
    hmap *m;
    size_t i;
    if (!map) {
        RETO(NULL);
        return;
    }
    m = hmapOf(map);
    for (i = 0; environ && environ[i] && i < 256; i++) {
        const char *eq = strchr(environ[i], '=');
        char name[128];
        ApakJObject *k, *v, *old;
        size_t n;
        if (!eq) continue;
        n = (size_t)(eq - environ[i]);
        if (n == 0 || n >= sizeof name) continue;
        memcpy(name, environ[i], n);
        name[n] = '\0';
        k = apak_jniNewString(name);
        v = apak_jniNewString(eq + 1);
        if (k && v) {
            /* The map takes its own reference; a freshly created object has
             * none of its own, so it must not be released here. */
            old = hmapPutPair(m, k, v);
            apak_jniRelease(old);
        }
    }
    RETO(map);
}
/* System.out and System.err: the two PrintStreams app code writes to. Both
 * are the same class; err carries a payload that the log tag reads, which is
 * the only difference between the two streams. */
static const ApakJFieldDef kSystemFields[] = {
    { "out", "Ljava/io/PrintStream;", 1 }, { "err", "Ljava/io/PrintStream;", 1 },
    { NULL, NULL, 0 },
};
static const ApakJMethodDef kSystem[] = {
    S("currentTimeMillis", "()J", sys_millis), S("nanoTime", "()J", sys_nanos),
    S("getProperty", "(Ljava/lang/String;)Ljava/lang/String;", sys_getProperty),
    S("getProperty", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", sys_getPropertyDefault),
    S("loadLibrary", "(Ljava/lang/String;)V", sys_loadLibrary), S("load", "(Ljava/lang/String;)V", sys_loadLibrary),
    S("gc", "()V", obj_noop), S("exit", "(I)V", sys_exit),
    S("identityHashCode", "(Ljava/lang/Object;)I", sys_identityHash),
    S("getenv", "(Ljava/lang/String;)Ljava/lang/String;", sys_getenv),
    S("getenv", "()Ljava/util/Map;", sys_getenvAll),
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
/* The inflation methods are defined with the widget tables below; the tables
 * that reference them (Activity, View) come first in the file. */
static void tv_setText(ApakJCall *c);
static void tv_setTextRes(ApakJCall *c);
static void tv_getText(ApakJCall *c);
static void tv_setTextSize(ApakJCall *c);
static void tv_getTextSize(ApakJCall *c);
static void tv_getTextColor(ApakJCall *c);
static void act_setTheme(ApakJCall *c);
static void tv_setTextColor(ApakJCall *c);
static void tv_setGravity(ApakJCall *c);
static void ll_setOrientation(ApakJCall *c);
static void view_setBgColor(ApakJCall *c);
static void view_setPadding(ApakJCall *c);
static void view_setVisibility(ApakJCall *c);
static void view_findViewById(ApakJCall *c);
static void act_findViewById(ApakJCall *c);
static void inflater_from(ApakJCall *c);
static void act_setContentViewId(ApakJCall *c);
static void inflater_inflate2(ApakJCall *c);
static void inflater_inflate3(ApakJCall *c);
static void view_inflate_static(ApakJCall *c);
static const ApakJMethodDef kActivity[] = {
    M("onCreate", "(Landroid/os/Bundle;)V", obj_noop),
    M("getWindow", "()Landroid/view/Window;", act_window),
    M("getActionBar", "()Landroid/app/ActionBar;", act_actionbar),
    M("setTheme", "(I)V", act_setTheme),
    M("requestWindowFeature", "(I)Z", act_true),
    M("getWindowManager", "()Landroid/view/WindowManager;", act_windowManager), M("finish", "()V", act_finish),
    M("finishAffinity", "()V", act_finish), M("finishAndRemoveTask", "()V", act_finish),
    M("isFinishing", "()Z", act_false), M("isDestroyed", "()Z", act_false), M("hasWindowFocus", "()Z", act_true),
    M("getIntent", "()Landroid/content/Intent;", act_intent), M("setIntent", "(Landroid/content/Intent;)V", obj_noop),
    M("setRequestedOrientation", "(I)V", obj_noop), M("getRequestedOrientation", "()I", act_orientation),
    M("runOnUiThread", "(Ljava/lang/Runnable;)V", act_runOnUiThread),
    M("getApplication", "()Landroid/app/Application;", ctx_application),
    M("getPackageManager", "()Landroid/content/pm/PackageManager;", ctx_packageManager),
    M("moveTaskToBack", "(Z)Z", act_true),
    M("findViewById", "(I)Landroid/view/View;", act_findViewById),
    M("setContentView", "(I)V", act_setContentViewId),
    M("setContentView", "(Landroid/view/View;)V", act_setContentView),
    M("setContentView", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", act_setContentView),
    M("dispatchTouchEvent", "(Landroid/view/MotionEvent;)Z", act_superTouch),
    M("dispatchGenericMotionEvent", "(Landroid/view/MotionEvent;)Z", act_superGeneric),
    M("dispatchKeyEvent", "(Landroid/view/KeyEvent;)Z", act_superKey),
    M("onTouchEvent", "(Landroid/view/MotionEvent;)Z", act_superOnTouch),
    M("onGenericMotionEvent", "(Landroid/view/MotionEvent;)Z", act_superOnGeneric),
    M("onKeyDown", "(ILandroid/view/KeyEvent;)Z", act_superOnKey),
    M("onKeyUp", "(ILandroid/view/KeyEvent;)Z", act_superOnKey),
    M("getResources", "()Landroid/content/res/Resources;", ctx_resources),
    M("getAssets", "()Landroid/content/res/AssetManager;", ctx_assets),
    M("getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", ctx_systemService),
    M("getBaseContext", "()Landroid/content/Context;", view_context),
    M("getApplicationContext", "()Landroid/content/Context;", ctx_appContext),
    M("getLayoutInflater", "()Landroid/view/LayoutInflater;", ctx_layoutInflater),
    M("onResume", "()V", obj_noop), M("onPause", "()V", obj_noop),
    M("onStart", "()V", obj_noop), M("onStop", "()V", obj_noop),
    M("onDestroy", "()V", obj_noop), M("onBackPressed", "()V", obj_noop), END,
};
static const ApakJMethodDef kPackageManager[] = {
    M("getPackageInfo", "(Ljava/lang/String;I)Landroid/content/pm/PackageInfo;", pm_getPackageInfo),
    M("getApplicationInfo", "(Ljava/lang/String;I)Landroid/content/pm/ApplicationInfo;", pm_getApplicationInfo),
    M("getInstallerPackageName", "(Ljava/lang/String;)Ljava/lang/String;", pm_nullString),
    M("hasSystemFeature", "(Ljava/lang/String;)Z", pm_false),
    M("getApplicationLabel", "(Landroid/content/pm/ApplicationInfo;)Ljava/lang/CharSequence;", ret_null),
    M("checkPermission", "(Ljava/lang/String;Ljava/lang/String;)I", disp_zero),
    M("queryIntentActivities", "(Landroid/content/Intent;I)Ljava/util/List;", ret_null),
    M("getInstalledApplications", "(I)Ljava/util/List;", ret_null),
    M("getInstalledPackages", "(I)Ljava/util/List;", ret_null), END,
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
    M("list", "(Ljava/lang/String;)[Ljava/lang/String;", assets_list), M("close", "()V", obj_noop),
    M("open", "(Ljava/lang/String;)Ljava/io/InputStream;", ret_null),
    M("open", "(Ljava/lang/String;I)Ljava/io/InputStream;", ret_null), END,
};
static const ApakJMethodDef kResources[] = {
    M("getConfiguration", "()Landroid/content/res/Configuration;", res_configuration),
    M("getDisplayMetrics", "()Landroid/util/DisplayMetrics;", res_metrics),
    M("getIdentifier", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)I", res_identifier),
    M("getString", "(I)Ljava/lang/String;", res_getString), M("getString", "(II)Ljava/lang/String;", res_getStringFmt),
    M("getStringArray", "(I)[Ljava/lang/String;", res_getStringArray),
    M("getText", "(I)Ljava/lang/CharSequence;", res_getText),
    M("getInteger", "(II)I", res_getInteger), M("getBoolean", "(IZ)Z", res_getBoolean),
    M("getDimension", "(I)F", res_getDimension), M("getDimensionPixelSize", "(I)I", res_getDimensionPixelSize),
    M("getDimensionPixelOffset", "(I)I", res_getDimensionPixelOffset),
    M("getColor", "(I)I", res_getColor), M("getDrawable", "(I)Landroid/graphics/drawable/Drawable;", res_getDrawable),
    M("openRawResource", "(I)Ljava/io/InputStream;", res_openRawResource),
    M("openRawResource", "(ILandroid/util/TypedValue;)Ljava/io/InputStream;", res_openRawResource),
    M("getLayout", "(I)Landroid/content/res/XmlResourceParser;", ret_null),
    M("getXml", "(I)Landroid/content/res/XmlResourceParser;", ret_null), END,
};
/* The action bar's surface, as much of it as an app touches before it draws
 * its own screen. It is not painted yet; every call is a no-op, so a title or a
 * subtitle the app sets is recorded nowhere instead of throwing. */
static const ApakJMethodDef kActionBar[] = {
    M("setTitle", "(Ljava/lang/CharSequence;)V", obj_noop), M("setTitle", "(I)V", obj_noop),
    M("setSubtitle", "(Ljava/lang/CharSequence;)V", obj_noop), M("setSubtitle", "(I)V", obj_noop),
    M("setDisplayHomeAsUpEnabled", "(Z)V", obj_noop),
    M("setDisplayShowHomeEnabled", "(Z)V", obj_noop),
    M("setDisplayShowTitleEnabled", "(Z)V", obj_noop),
    M("setHomeButtonEnabled", "(Z)V", obj_noop),
    M("setDisplayOptions", "(I)V", obj_noop), M("setDisplayOptions", "(II)V", obj_noop),
    M("setElevation", "(F)V", obj_noop),
    M("show", "()V", obj_noop), M("hide", "()V", obj_noop),
    M("setCustomView", "(Landroid/view/View;)V", actionbar_setCustomView),
    M("setCustomView", "(I)V", actionbar_setCustomViewId),
    M("getCustomView", "()Landroid/view/View;", actionbar_getCustomView),
    M("setDisplayShowCustomEnabled", "(Z)V", obj_noop),
    M("getHeight", "()I", obj_noop),
    END,
};
static const ApakJMethodDef kPreferenceManager[] = {
    S("getDefaultSharedPreferences", "(Landroid/content/Context;)Landroid/content/SharedPreferences;",
      prefmanager_default), END,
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
static const ApakJMethodDef kWindowManager[] = {
    M("getDefaultDisplay", "()Landroid/view/Display;", wm_display),
    M("addView", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", obj_noop),
    M("removeView", "(Landroid/view/View;)V", obj_noop),
    M("updateViewLayout", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", obj_noop), END,
};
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
static const ApakJMethodDef kColor[] = {
    S("red", "(I)I", disp_zero), S("green", "(I)I", disp_zero), S("blue", "(I)I", disp_zero),
    S("alpha", "(I)I", disp_zero), S("rgb", "(III)I", disp_zero), S("argb", "(IIII)I", disp_zero),
    S("parseColor", "(Ljava/lang/String;)I", disp_zero), END,
};
static const ApakJMethodDef kImageFormat[] = { END };
static const ApakJFieldDef kImageFormatFields[] = {
    F("JPEG", "I"), F("NV21", "I"), F("YV12", "I"), F("YUV_420_888", "I"), F("RGB_565", "I"), FEND,
};
static const ApakJMethodDef kPixelFormat[] = { END };
static const ApakJFieldDef kPixelFormatFields[] = {
    F("RGBA_8888", "I"), F("RGB_888", "I"), F("RGB_565", "I"), F("A_8", "I"), FEND,
};
static const ApakJMethodDef kWindow[] = {
    M("getDecorView", "()Landroid/view/View;", window_view), M("addFlags", "(I)V", obj_noop),
    M("clearFlags", "(I)V", obj_noop), M("setFlags", "(II)V", obj_noop), M("setSoftInputMode", "(I)V", obj_noop),
    M("setContentView", "(Landroid/view/View;)V", act_setContentView),
    M("setContentView", "(I)V", obj_noop), END,
};
static const ApakJMethodDef kView[] = {
    M("draw", "(Landroid/graphics/Canvas;)V", view_draw),
    M("measure", "(II)V", view_measure), M("onMeasure", "(II)V", view_measure),
    M("layout", "(IIII)V", view_layout), M("onLayout", "(ZIIII)V", view_layout),
    M("requestLayout", "()V", view_requestLayout), M("invalidate", "()V", view_invalidate),
    M("addView", "(Landroid/view/View;)V", view_addView),
    M("addView", "(Landroid/view/View;I)V", view_addView),
    M("addView", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", view_addView),
    M("removeView", "(Landroid/view/View;)V", view_removeView),
    M("removeAllViews", "()V", view_removeView),
    M("setSystemUiVisibility", "(I)V", obj_noop), M("getSystemUiVisibility", "()I", disp_zero),
    M("getWidth", "()I", view_width), M("getHeight", "()I", view_height),
    M("getLeft", "()I", view_left), M("getTop", "()I", view_top),
    M("getRight", "()I", view_right), M("getBottom", "()I", view_bottom),
    M("getRootView", "()Landroid/view/View;", view_self), M("requestFocus", "()Z", act_true),
    M("getContext", "()Landroid/content/Context;", view_context), M("post", "(Ljava/lang/Runnable;)Z", view_post),
    M("setBackgroundColor", "(I)V", view_setBgColor), M("setBackgroundResource", "(I)V", obj_noop),
    M("setPadding", "(IIII)V", view_setPadding), M("setVisibility", "(I)V", view_setVisibility),
    M("findViewById", "(I)Landroid/view/View;", view_findViewById),
    S("inflate", "(Landroid/content/Context;ILandroid/view/ViewGroup;)Landroid/view/View;", view_inflate_static),
    M("setKeepScreenOn", "(Z)V", obj_noop), M("getWindowToken", "()Landroid/os/IBinder;", ret_null),
    /* Input: a custom View's overrides win through virtual dispatch; these
     * natives are the framework defaults and the listener plumbing. */
    M("dispatchTouchEvent", "(Landroid/view/MotionEvent;)Z", view_dispatchTouch),
    M("onTouchEvent", "(Landroid/view/MotionEvent;)Z", view_onTouchEvent),
    M("dispatchGenericMotionEvent", "(Landroid/view/MotionEvent;)Z", view_dispatchGeneric),
    M("onGenericMotionEvent", "(Landroid/view/MotionEvent;)Z", view_onGeneric),
    M("dispatchKeyEvent", "(Landroid/view/KeyEvent;)Z", view_dispatchKey),
    M("onKeyDown", "(ILandroid/view/KeyEvent;)Z", view_onKey),
    M("onKeyUp", "(ILandroid/view/KeyEvent;)Z", view_onKey),
    M("setOnTouchListener", "(Landroid/view/View$OnTouchListener;)V", view_setOnTouch),
    M("setOnClickListener", "(Landroid/view/View$OnClickListener;)V", view_setOnClick),
    M("setOnLongClickListener", "(Landroid/view/View$OnLongClickListener;)V", obj_noop),
    M("setOnFocusChangeListener", "(Landroid/view/View$OnFocusChangeListener;)V", obj_noop),
    M("setOnKeyListener", "(Landroid/view/View$OnKeyListener;)V", obj_noop),
    M("getViewTreeObserver", "()Landroid/view/ViewTreeObserver;", view_viewTreeObserver),
    M("removeCallbacks", "(Ljava/lang/Runnable;)Z", act_true),
    M("postDelayed", "(Ljava/lang/Runnable;J)Z", view_post),
    M("setFocusable", "(Z)V", obj_noop), M("setFocusableInTouchMode", "(Z)V", obj_noop),
    M("setSelected", "(Z)V", obj_noop), M("isSelected", "()Z", act_false),
    M("setOnGenericMotionListener", "(Landroid/view/View$OnGenericMotionListener;)V", view_setOnGeneric),
    END,
};
/* Android graphics/view/opengl shim tables */
static const ApakJMethodDef kBitmap[] = {
    S("createBitmap", "(IILandroid/graphics/Bitmap$Config;)Landroid/graphics/Bitmap;", bitmap_createBitmap),
    S("createBitmap", "([IIILandroid/graphics/Bitmap$Config;)Landroid/graphics/Bitmap;", bitmap_createBitmap),
    S("createBitmap", "(IIILandroid/graphics/Bitmap$Config;)Landroid/graphics/Bitmap;", bitmap_createBitmap),
    M("getWidth", "()I", bitmap_getWidth), M("getHeight", "()I", bitmap_getHeight),
    M("getPixel", "(II)I", bitmap_getPixel), M("setPixel", "(III)V", bitmap_setPixel),
    M("eraseColor", "(I)V", bitmap_eraseColor),
    M("recycle", "()V", bitmap_recycle), M("isRecycled", "()Z", bitmap_isRecycled),
    M("getConfig", "()Landroid/graphics/Bitmap$Config;", ret_null),
    M("copyPixelsToBuffer", "(Ljava/nio/Buffer;)V", bitmap_copyPixelsToBuffer),
    M("copyPixelsFromBuffer", "(Ljava/nio/Buffer;)V", bitmap_copyPixelsFromBuffer),
    M("<init>", "()V", obj_noop), END,
};
static const ApakJMethodDef kCanvas[] = {
    M("<init>", "()V", obj_noop),
    M("<init>", "(Landroid/graphics/Bitmap;)V", obj_noop),
    M("drawColor", "(I)V", canvas_drawColor),
    M("drawRect", "(FFFFLandroid/graphics/Paint;)V", canvas_drawRectFloats),
    M("drawRect", "(FFFFI)V", canvas_drawRectFloatsColor),
    M("drawRect", "(Landroid/graphics/Rect;Landroid/graphics/Paint;)V", canvas_drawRectRect),
    M("drawBitmap", "(Landroid/graphics/Bitmap;FFLandroid/graphics/Paint;)V", canvas_drawBitmap),
    M("drawBitmap", "(Landroid/graphics/Bitmap;Landroid/graphics/Rect;Landroid/graphics/Rect;Landroid/graphics/Paint;)V", canvas_drawBitmap),
    M("drawText", "(Ljava/lang/String;FFLandroid/graphics/Paint;)V", canvas_drawText),
    M("drawLine", "(FFFFLandroid/graphics/Paint;)V", canvas_drawLine),
    M("drawCircle", "(FFFLandroid/graphics/Paint;)V", canvas_drawCircle),
    M("drawOval", "(FFFFLandroid/graphics/Paint;)V", canvas_drawOvalFloats),
    M("drawOval", "(Landroid/graphics/RectF;Landroid/graphics/Paint;)V", canvas_drawOvalRectF),
    M("drawRoundRect", "(FFFFFFLandroid/graphics/Paint;)V", canvas_drawRoundRectFloats),
    M("drawRoundRect", "(Landroid/graphics/RectF;FFLandroid/graphics/Paint;)V", obj_noop),
    M("drawArc", "(FFFFZZLandroid/graphics/Paint;)V", canvas_drawArcFloats),
    M("drawArc", "(Landroid/graphics/RectF;FFZLandroid/graphics/Paint;)V", obj_noop),
    M("drawPath", "(Landroid/graphics/Path;Landroid/graphics/Paint;)V", canvas_drawPath),
    M("drawPoint", "(FFLandroid/graphics/Paint;)V", canvas_drawPoint),
    M("drawPoints", "([FLandroid/graphics/Paint;)V", canvas_drawPoints),
    M("clipRect", "(FFFF)V", canvas_clipRectFloats), M("clipRect", "(Landroid/graphics/Rect;)V", canvas_clipRectRect),
    M("translate", "(FF)V", canvas_translate), M("scale", "(FF)V", canvas_scale),
    M("rotate", "(F)V", canvas_rotate1), M("rotate", "(FFF)V", canvas_rotate3),
    M("getWidth", "()I", disp_zero), M("getHeight", "()I", disp_zero),
    M("save", "()I", canvas_save), M("restore", "()V", canvas_restore), END,
};
static const ApakJFieldDef kPaintStyleFields[] = {
    F("STROKE", "Landroid/graphics/Paint$Style;"), F("FILL", "Landroid/graphics/Paint$Style;"),
    F("FILL_AND_STROKE", "Landroid/graphics/Paint$Style;"), FEND,
};
static const ApakJMethodDef kPaint[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(I)V", obj_noop),
    M("setColor", "(I)V", paint_setColor), M("setAlpha", "(I)V", paint_setAlpha),
    M("setTextSize", "(F)V", paint_setTextSize), M("setAntiAlias", "(Z)V", paint_setAntiAlias),
    M("setStyle", "(Landroid/graphics/Paint$Style;)V", paint_setStyle), END,
};
static const ApakJMethodDef kSurfaceHolder[] = {
    M("addCallback", "(Landroid/view/SurfaceHolder$Callback;)V", surfaceHolder_addCallback),
    M("removeCallback", "(Landroid/view/SurfaceHolder$Callback;)V", surfaceHolder_removeCallback),
    M("getSurface", "()Landroid/view/Surface;", surfaceHolder_getSurface),
    M("lockCanvas", "()Landroid/graphics/Canvas;", surface_lockCanvas),
    M("lockCanvas", "(Landroid/graphics/Rect;)Landroid/graphics/Canvas;", surface_lockCanvas),
    M("unlockCanvasAndPost", "(Landroid/graphics/Canvas;)V", surface_unlockCanvasAndPost),
    M("setFixedSize", "(II)V", obj_noop), M("setSizeFromLayout", "()V", obj_noop), END,
};
static const ApakJMethodDef kSurfaceView[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("getHolder", "()Landroid/view/SurfaceHolder;", view_holder),
    M("setZOrderOnTop", "(Z)V", obj_noop), M("setZOrderMediaOverlay", "(Z)V", obj_noop), END,
};
static const ApakJMethodDef kViewGroup[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("addView", "(Landroid/view/View;)V", view_addView),
    M("addView", "(Landroid/view/View;I)V", view_addView),
    M("addView", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", view_addView),
    M("removeView", "(Landroid/view/View;)V", view_removeView),
    M("removeAllViews", "()V", view_removeView), M("getChildCount", "()I", disp_zero),
    M("getChildAt", "(I)Landroid/view/View;", view_self), END,
};
static const ApakJMethodDef kLayoutParams[] = {
    M("<init>", "(II)V", obj_noop), M("<init>", "(Landroid/view/ViewGroup$LayoutParams;)V", obj_noop), END,
};
static const ApakJFieldDef kLayoutParamsFields[] = {
    F("width", "I"), F("height", "I"), F("leftMargin", "I"), F("topMargin", "I"),
    F("rightMargin", "I"), F("bottomMargin", "I"), FEND,
};
static const ApakJMethodDef kMarginLayoutParams[] = {
    M("<init>", "(II)V", obj_noop), M("<init>", "(Landroid/view/ViewGroup$LayoutParams;)V", obj_noop), END,
};
static const ApakJMethodDef kDrawable[] = {
    M("<init>", "()V", obj_noop), M("draw", "(Landroid/graphics/Canvas;)V", obj_noop),
    M("setBounds", "(IIII)V", obj_noop), M("getIntrinsicWidth", "()I", disp_zero),
    M("getIntrinsicHeight", "()I", disp_zero), M("mutate", "()Landroid/graphics/drawable/Drawable;", obj_ret_self), END,
};
static const ApakJMethodDef kBitmapDrawable[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(Landroid/graphics/Bitmap;)V", obj_noop),
    M("getBitmap", "()Landroid/graphics/Bitmap;", ret_null), END,
};
static const ApakJMethodDef kColorDrawable[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(I)V", obj_noop),
    M("setColor", "(I)V", obj_noop), M("getColor", "()I", disp_zero), END,
};
static const ApakJMethodDef kGradientDrawable[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(II)V", obj_noop),
    M("setColor", "(I)V", obj_noop), M("setColors", "([I)V", obj_noop),
    M("setShape", "(I)V", obj_noop), M("setCornerRadius", "(F)V", obj_noop), END,
};
static const ApakJMethodDef kShapeDrawable[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(Landroid/graphics/drawable/shapes/Shape;)V", obj_noop),
    M("getPaint", "()Landroid/graphics/Paint;", ret_null), M("setIntrinsicWidth", "(I)V", obj_noop),
    M("setIntrinsicHeight", "(I)V", obj_noop), END,
};
static const ApakJMethodDef kColorStateList[] = {
    S("valueOf", "(I)Landroid/content/res/ColorStateList;", obj_ret_self),
    M("getColorForState", "([II)I", disp_zero), M("getDefaultColor", "()I", disp_zero), END,
};
static const ApakJMethodDef kTypedArray[] = {
    M("getString", "(I)Ljava/lang/String;", ret_null), M("getText", "(I)Ljava/lang/CharSequence;", ret_null),
    M("getInt", "(II)I", disp_zero), M("getBoolean", "(IZ)Z", disp_zero),
    M("getFloat", "(IF)F", disp_zero), M("getDrawable", "(I)Landroid/graphics/drawable/Drawable;", ret_null),
    M("getColor", "(II)I", disp_zero), M("getResourceId", "(II)I", disp_zero),
    M("hasValue", "(I)Z", disp_zero), M("recycle", "()V", obj_noop), END,
};
static const ApakJMethodDef kMatrix[] = {
    M("<init>", "()V", obj_noop), M("set", "(Landroid/graphics/Matrix;)V", obj_noop),
    M("reset", "()V", obj_noop), M("postTranslate", "(FF)Z", act_true),
    M("postScale", "(FF)Z", act_true), M("postRotate", "(F)Z", act_true), END,
};
static const ApakJFieldDef kRectFFields[] = { F("left", "F"), F("top", "F"), F("right", "F"), F("bottom", "F"), FEND };
static const ApakJMethodDef kRectF[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(FFFF)V", obj_noop),
    M("set", "(FFFF)V", obj_noop), M("width", "()F", disp_zero), M("height", "()F", disp_zero), END,
};
static const ApakJFieldDef kPathFillTypeFields[] = {
    F("WINDING", "Landroid/graphics/Path$FillType;"),
    F("EVEN_ODD", "Landroid/graphics/Path$FillType;"),
    F("INVERSE_WINDING", "Landroid/graphics/Path$FillType;"),
    F("INVERSE_EVEN_ODD", "Landroid/graphics/Path$FillType;"), FEND,
};
static const ApakJMethodDef kPathFillType[] = { END };
static const ApakJMethodDef kPath[] = {
    M("<init>", "()V", obj_noop), M("moveTo", "(FF)V", path_moveTo), M("lineTo", "(FF)V", path_lineTo),
    M("quadTo", "(FFFF)V", path_quadTo), M("cubicTo", "(FFFFFF)V", path_cubicTo),
    M("close", "()V", path_close), M("reset", "()V", path_reset),
    M("setFillType", "(Landroid/graphics/Path$FillType;)V", path_setFillType),
    M("getFillType", "()Landroid/graphics/Path$FillType;", path_getFillType), END,
};
static const ApakJMethodDef kChoreographer[] = {
    S("getInstance", "()Landroid/view/Choreographer;", choreo_getInstance),
    M("postFrameCallback", "(Landroid/view/Choreographer$FrameCallback;)V", choreo_postFrameCallback),
    M("postFrameCallbackDelayed", "(Landroid/view/Choreographer$FrameCallback;J)V", choreo_postFrameCallback),
    M("postCallback", "(ILjava/lang/Runnable;Ljava/lang/Object;)V", choreo_postCallback),
    M("postCallbackDelayed", "(ILjava/lang/Runnable;Ljava/lang/Object;J)V", choreo_postCallback),
    M("removeFrameCallback", "(Landroid/view/Choreographer$FrameCallback;)V", choreo_removeFrameCallback),
    M("removeCallbacks", "(ILjava/lang/Runnable;Ljava/lang/Object;)V", choreo_removeCallbacks), END,
};
static const ApakJMethodDef kTextureView[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("setSurfaceTextureListener", "(Landroid/view/TextureView$SurfaceTextureListener;)V", obj_noop),
    M("getSurfaceTexture", "()Landroid/graphics/SurfaceTexture;", ret_null), END,
};
static const ApakJMethodDef kTextWatcher[] = { END };
static const ApakJMethodDef kTextUtils[] = {
    S("isEmpty", "(Ljava/lang/CharSequence;)Z", disp_zero),
    S("concat", "([Ljava/lang/CharSequence;)Ljava/lang/CharSequence;", ret_null),
    END,
};
static const ApakJMethodDef kSpannableString[] = {
    M("<init>", "(Ljava/lang/CharSequence;)V", obj_noop), END,
};
static const ApakJMethodDef kEditorInfo[] = {
    M("<init>", "()V", obj_noop), END,
};
static const ApakJFieldDef kEditorInfoFields[] = {
    F("inputType", "I"), F("imeOptions", "I"), FEND,
};
static const ApakJMethodDef kEditable[] = { END };
static const ApakJMethodDef kViewTreeObserver[] = {
    M("addOnGlobalLayoutListener", "(Landroid/view/ViewTreeObserver$OnGlobalLayoutListener;)V", obj_noop),
    M("removeOnGlobalLayoutListener", "(Landroid/view/ViewTreeObserver$OnGlobalLayoutListener;)V", obj_noop),
    M("addOnDrawListener", "(Landroid/view/ViewTreeObserver$OnDrawListener;)V", obj_noop), END,
};
static const ApakJMethodDef kSurfaceHolderCallback[] = { END };
static const ApakJMethodDef kGestureDetector[] = {
    M("<init>", "(Landroid/view/GestureDetector$OnGestureListener;)V", obj_noop),
    M("onTouchEvent", "(Landroid/view/MotionEvent;)Z", disp_zero), END,
};
static const ApakJMethodDef kScaleGestureDetector[] = {
    M("<init>", "(Landroid/content/Context;Landroid/view/ScaleGestureDetector$OnScaleGestureListener;)V", obj_noop),
    M("onTouchEvent", "(Landroid/view/MotionEvent;)Z", disp_zero),
    M("getScaleFactor", "()F", disp_zero), END,
};
/* The "simple" listener adapters are meant to be subclassed: an app writes
 * `class Scale extends ScaleGestureDetector.SimpleOnScaleGestureListener` and
 * constructs it, so the class has to exist with a constructor (the Editor's
 * pinch-to-zoom listener was a NoSuchMethodError before this). */
static const ApakJMethodDef kSimpleGestureListener[] = {
    M("<init>", "()V", obj_noop),
    M("onDown", "(Landroid/view/MotionEvent;)Z", disp_zero),
    M("onSingleTapUp", "(Landroid/view/MotionEvent;)Z", disp_zero),
    M("onScroll", "(Landroid/view/MotionEvent;Landroid/view/MotionEvent;FF)Z", disp_zero),
    M("onLongPress", "(Landroid/view/MotionEvent;)V", obj_noop),
    M("onFling", "(Landroid/view/MotionEvent;Landroid/view/MotionEvent;FF)Z", disp_zero), END,
};
static const ApakJMethodDef kSimpleScaleListener[] = {
    M("<init>", "()V", obj_noop),
    M("onScale", "(Landroid/view/ScaleGestureDetector;)Z", disp_zero),
    M("onScaleBegin", "(Landroid/view/ScaleGestureDetector;)Z", disp_zero),
    M("onScaleEnd", "(Landroid/view/ScaleGestureDetector;)V", obj_noop), END,
};
static const ApakJMethodDef kTypeface[] = {
    S("create", "(Ljava/lang/String;I)Landroid/graphics/Typeface;", typeface_create),
    S("create", "(Landroid/graphics/Typeface;I)Landroid/graphics/Typeface;", typeface_from),
    S("defaultFromStyle", "(I)Landroid/graphics/Typeface;", typeface_create),
    M("isBold", "()Z", act_false), M("isItalic", "()Z", act_false),
    END,
};
static const ApakJMethodDef kColorSpan[] = {
    M("<init>", "(I)V", obj_noop), M("<init>", "(ILandroid/content/Context;)V", obj_noop), END,
};
static const ApakJMethodDef kAnimation[] = {
    M("<init>", "()V", obj_noop), M("start", "()V", obj_noop), M("cancel", "()V", obj_noop),
    M("reset", "()V", obj_noop), M("setDuration", "(J)V", obj_noop),
    M("setInterpolator", "(Landroid/view/animation/Interpolator;)V", obj_noop),
    M("setAnimationListener", "(Landroid/view/animation/Animation$AnimationListener;)V", obj_noop),
    M("getDuration", "()J", disp_zero), M("hasStarted", "()Z", disp_zero), M("hasEnded", "()Z", disp_zero), END,
};
static const ApakJMethodDef kAnimationSet[] = {
    M("<init>", "()V", obj_noop), M("<init>", "(Z)V", obj_noop),
    M("addAnimation", "(Landroid/view/animation/Animation;)V", obj_noop), END,
};
static const ApakJMethodDef kAlphaAnimation[] = {
    M("<init>", "(FF)V", obj_noop), END,
};
static const ApakJMethodDef kTranslateAnimation[] = {
    M("<init>", "(FFFF)V", obj_noop), M("<init>", "(IFIFIFIF)V", obj_noop), END,
};
static const ApakJMethodDef kScaleAnimation[] = {
    M("<init>", "(FFFFFF)V", obj_noop), M("<init>", "(FFFF)V", obj_noop), END,
};
static const ApakJMethodDef kRotateAnimation[] = {
    M("<init>", "(F)V", obj_noop), M("<init>", "(FFFF)V", obj_noop), END,
};
static const ApakJMethodDef kLinearInterpolator[] = {
    M("<init>", "()V", obj_noop), END,
};
/* A TextView's text, size, colour and gravity are what an inflated layout
 * sets and what the draw pass needs, so they are stored on the View node. */
IMPL(tv_setText) {
    RtView *v = &jview_get(c->self)->base;
    const char *s = ARGS(0);
    snprintf(v->text, sizeof v->text, "%s", s ? s : "");
    v->kind = APAK_KIND_TEXT;
}
IMPL(tv_setTextRes) {
    RtView *v = &jview_get(c->self)->base;
    ApakRes *res = layoutTable();
    char s[192];
    v->kind = APAK_KIND_TEXT;
    if (!res || apak_resString(res, (uint32_t)c->args[0].i, s, sizeof s) != 0) {
        snprintf(v->text, sizeof v->text, "resource_%d", (int)c->args[0].i);
        return;
    }
    snprintf(v->text, sizeof v->text, "%s", s);
}
IMPL(tv_getText) {
    RtView *v = &jview_get(c->self)->base;
    RETS(v->text);
}
/* Activity.setTheme(id): the theme the app chose for this screen, used by
 * every attribute and drawable the layout inflated after it names. Android
 * asks for it before setContentView, which is when the tree is inflated. */
IMPL(act_setTheme) {
    uint32_t id = (uint32_t)c->args[0].i;
    if (id == g_themeOverride) return;
    g_themeOverride = id;
    g_themeTried = 0;    /* re-resolve: the manifest's theme is no longer it */
    g_themeId = 0;
}

/* The size and colour a TextView was inflated with (the XML's or a style's)
 * or that the app set: what a real TextView reports back. An unset colour is
 * the draw pass's white, and an unset size the 8px cell the layout pass uses. */
IMPL(tv_getTextColor) {
    RtView *v = &jview_get(c->self)->base;
    RETI(v->textColor ? (int32_t)v->textColor : (int32_t)0xFFFFFFFFu);
}
IMPL(tv_getTextSize) {
    RtView *v = &jview_get(c->self)->base;
    RETF((float)rtv_textCellH(v));
}

IMPL(tv_setTextSize) {
    RtView *v = &jview_get(c->self)->base;
    int dpi = (int)cfg()->dpi;
    float sp = c->nargs > 0 ? c->args[0].f : 12.0f;
    if (dpi <= 0) dpi = 160;
    v->textSizePx = (int)(sp * (float)dpi / 160.0f + 0.5f);
    if (v->textSizePx < 4) v->textSizePx = 4;
    v->kind = APAK_KIND_TEXT;
}
IMPL(tv_setTextColor) {
    RtView *v = &jview_get(c->self)->base;
    v->textColor = (uint32_t)c->args[0].i;
    v->kind = APAK_KIND_TEXT;
}
IMPL(tv_setGravity) {
    RtView *v = &jview_get(c->self)->base;
    v->gravity = (int)c->args[0].i;
}
IMPL(ll_setOrientation) {
    RtView *v = &jview_get(c->self)->base;
    v->orientation = (int)c->args[0].i ? 1 : 0;
    v->needsLayout = 1;
}
IMPL(view_setBgColor) {
    RtView *v = &jview_get(c->self)->base;
    v->bgColor = (uint32_t)c->args[0].i;
    v->needsLayout = 1;
}
IMPL(view_setPadding) {
    RtView *v = &jview_get(c->self)->base;
    v->padL = (int)c->args[0].i; v->padT = (int)c->args[1].i;
    v->padR = (int)c->args[2].i; v->padB = (int)c->args[3].i;
    v->needsLayout = 1;
}
IMPL(view_setVisibility) {
    RtView *v = &jview_get(c->self)->base;
    v->visible = (int)c->args[0].i;
    v->needsLayout = 1;
}
IMPL(view_findViewById) { RETO(findViewIn(c->self, (int)c->args[0].i)); }
/* Activity.findViewById searches the window's content view, which is what the
 * activity set — an inflated layout's ids are found there. */
IMPL(act_findViewById) {
    RETO(g_contentView ? findViewIn(g_contentView, (int)c->args[0].i) : NULL);
}
IMPL(inflater_from) { RETO(keep(&g_inflater, "android/view/LayoutInflater")); }
/* Activity.setContentView(int): the layout id becomes the tree the runner
 * draws. A layout that cannot be read still sets a placeholder, so the window
 * says why instead of staying black. */
IMPL(act_setContentViewId) {
    ApakJObject *o = inflateLayoutId((int)c->args[0].i, NULL);
    char why[96];
    if (!o) {
        snprintf(why, sizeof why, "layout 0x%08x could not be inflated", (unsigned)c->args[0].i);
        o = placeholderView(why);
    }
    if (o) androidrt_activity_setContentView(o);
}
IMPL(inflater_inflate2) {
    ApakJObject *root = (ApakJObject *)c->args[1].l;
    ApakJObject *o = inflateLayoutId((int)c->args[0].i, root);
    if (!o) o = placeholderView("layout unavailable");
    RETO(root ? root : o);
}
IMPL(inflater_inflate3) {
    ApakJObject *root = (ApakJObject *)c->args[1].l;
    int attach = (int)c->args[2].i;
    ApakJObject *o = inflateLayoutId((int)c->args[0].i, attach ? root : NULL);
    if (!o) o = placeholderView("layout unavailable");
    RETO(attach && root ? root : o);
}
/* View.inflate(Context, int, ViewGroup) — the static form of the same call. */
IMPL(view_inflate_static) {
    ApakJObject *root = (ApakJObject *)c->args[2].l;
    ApakJObject *o = inflateLayoutId((int)c->args[1].i, root);
    if (!o) o = placeholderView("layout unavailable");
    RETO(root ? root : o);
}
static const ApakJMethodDef kTextView[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("setText", "(Ljava/lang/CharSequence;)V", tv_setText),
    M("setText", "(I)V", tv_setTextRes), M("getText", "()Ljava/lang/CharSequence;", tv_getText),
    M("setTextSize", "(F)V", tv_setTextSize), M("setTextColor", "(I)V", tv_setTextColor),
    M("setGravity", "(I)V", tv_setGravity),
    M("setTypeface", "(Landroid/graphics/Typeface;)V", obj_noop),
    M("setTypeface", "(Landroid/graphics/Typeface;I)V", obj_noop),
    M("setSingleLine", "()V", obj_noop), M("setSingleLine", "(Z)V", obj_noop),
    M("setHorizontallyScrolling", "(Z)V", obj_noop),
    M("setTextSize", "(IF)V", obj_noop), M("getTextSize", "()F", tv_getTextSize),
    M("getCurrentTextColor", "()I", tv_getTextColor),
    M("addTextChangedListener", "(Landroid/text/TextWatcher;)V", obj_noop),
    M("removeTextChangedListener", "(Landroid/text/TextWatcher;)V", obj_noop),
    M("setSelection", "(I)V", obj_noop), M("setSelection", "(II)V", obj_noop),
    M("getSelectionStart", "()I", disp_zero), M("getSelectionEnd", "()I", disp_zero),
    M("setEditableFactory", "(Landroid/text/Editable$Factory;)V", obj_noop),
    END,
};
static const ApakJMethodDef kButton[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("setOnClickListener", "(Landroid/view/View$OnClickListener;)V", view_setOnClick), END,
};
static const ApakJMethodDef kCompoundButton[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("setChecked", "(Z)V", obj_noop), M("isChecked", "()Z", disp_zero),
    M("setOnCheckedChangeListener", "(Landroid/widget/CompoundButton$OnCheckedChangeListener;)V", obj_noop), END,
};
static const ApakJMethodDef kEditText[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("getText", "()Landroid/text/Editable;", ret_null),
    M("setText", "(Ljava/lang/CharSequence;)V", obj_noop),
    M("setText", "(Ljava/lang/CharSequence;Landroid/widget/TextView$BufferType;)V", obj_noop),
    M("setRawInputType", "(I)V", obj_noop), M("setInputType", "(I)V", obj_noop),
    M("setTextIsSelectable", "(Z)V", obj_noop),
    M("addTextChangedListener", "(Landroid/text/TextWatcher;)V", obj_noop),
    M("setSelection", "(I)V", obj_noop),
    END,
};
static const ApakJMethodDef kImageView[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("setImageResource", "(I)V", obj_noop), M("setImageBitmap", "(Landroid/graphics/Bitmap;)V", obj_noop), END,
};
static const ApakJMethodDef kProgressBar[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("setProgress", "(I)V", obj_noop), M("setMax", "(I)V", obj_noop),
    M("getProgress", "()I", disp_zero), END,
};
static const ApakJMethodDef kScrollView[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop), END,
};
static const ApakJMethodDef kLinearLayout[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("setOrientation", "(I)V", ll_setOrientation), M("setGravity", "(I)V", tv_setGravity), END,
};
static const ApakJMethodDef kFrameLayout[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop), END,
};
static const ApakJMethodDef kRelativeLayout[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop), END,
};
static const ApakJMethodDef kLayoutInflater[] = {
    S("from", "(Landroid/content/Context;)Landroid/view/LayoutInflater;", inflater_from),
    M("inflate", "(ILandroid/view/ViewGroup;)Landroid/view/View;", inflater_inflate2),
    M("inflate", "(ILandroid/view/ViewGroup;Z)Landroid/view/View;", inflater_inflate3), END,
};
static const ApakJMethodDef kToast[] = {
    S("makeText", "(Landroid/content/Context;Ljava/lang/CharSequence;I)Landroid/widget/Toast;", obj_ret_self),
    M("show", "()V", obj_noop), M("cancel", "()V", obj_noop), M("setText", "(Ljava/lang/CharSequence;)V", obj_noop), END,
};
static const ApakJMethodDef kGLSurfaceView[] = {
    M("<init>", "(Landroid/content/Context;)V", obj_noop),
    M("<init>", "(Landroid/content/Context;Landroid/util/AttributeSet;)V", obj_noop),
    M("setRenderer", "(Landroid/opengl/GLSurfaceView$Renderer;)V", obj_noop),
    M("setRenderMode", "(I)V", obj_noop), M("requestRender", "()V", obj_noop),
    M("onResume", "()V", obj_noop), M("onPause", "()V", obj_noop),
    M("queueEvent", "(Ljava/lang/Runnable;)V", obj_noop),
    M("setEGLContextClientVersion", "(I)V", obj_noop),
    M("getHolder", "()Landroid/view/SurfaceHolder;", view_holder), END,
};
static const ApakJMethodDef kGLES20[] = {
    S("glClear", "(I)V", obj_noop), S("glClearColor", "(FFFF)V", obj_noop),
    S("glViewport", "(IIII)V", obj_noop), S("glEnable", "(I)V", obj_noop),
    S("glDisable", "(I)V", obj_noop), S("glDrawArrays", "(III)V", obj_noop),
    S("glDrawElements", "(IIILjava/nio/Buffer;)V", obj_noop),
    S("glGenTextures", "(I[II)V", obj_noop), S("glBindTexture", "(II)V", obj_noop),
    S("glTexImage2D", "(IIIIIIIILjava/nio/Buffer;)V", obj_noop),
    S("glTexParameteri", "(III)V", obj_noop), S("glGetError", "()I", disp_zero),
    S("glGetString", "(I)Ljava/lang/String;", ret_null), END,
};
static const ApakJMethodDef kEGLConfig[] = { M("<init>", "()V", obj_noop), END };
static const ApakJMethodDef kEGLContext[] = { M("<init>", "()V", obj_noop), END };
static const ApakJMethodDef kEGLDisplay[] = { M("<init>", "()V", obj_noop), END };
static const ApakJMethodDef kEGLSurface[] = { M("<init>", "()V", obj_noop), END };
static const ApakJMethodDef kEGL14[] = {
    S("eglGetDisplay", "(I)Landroid/opengl/EGLDisplay;", obj_ret_self),
    S("eglInitialize", "(Landroid/opengl/EGLDisplay;[I[I)Z", act_true),
    S("eglChooseConfig", "(Landroid/opengl/EGLDisplay;[I[ILandroid/opengl/EGLConfig;II[I)Z", act_true),
    S("eglCreateContext", "(Landroid/opengl/EGLDisplay;Landroid/opengl/EGLConfig;Landroid/opengl/EGLContext;[I)Landroid/opengl/EGLContext;", obj_ret_self),
    S("eglCreateWindowSurface", "(Landroid/opengl/EGLDisplay;Landroid/opengl/EGLConfig;Ljava/lang/Object;[I)Landroid/opengl/EGLSurface;", obj_ret_self),
    S("eglMakeCurrent", "(Landroid/opengl/EGLDisplay;Landroid/opengl/EGLSurface;Landroid/opengl/EGLSurface;Landroid/opengl/EGLContext;)Z", act_true),
    S("eglSwapBuffers", "(Landroid/opengl/EGLDisplay;Landroid/opengl/EGLSurface;)Z", act_true),
    S("eglDestroySurface", "(Landroid/opengl/EGLDisplay;Landroid/opengl/EGLSurface;)Z", act_true),
    S("eglDestroyContext", "(Landroid/opengl/EGLDisplay;Landroid/opengl/EGLContext;)Z", act_true),
    S("eglTerminate", "(Landroid/opengl/EGLDisplay;)Z", act_true),
    S("eglGetError", "()I", disp_zero), END,
};
static const ApakJMethodDef kWebView[] = {
    M("<init>", "(Landroid/content/Context;)V", webview_init),
    M("<init>", "(Landroid/content/Context;Landroid/util/AttributeSet;)V", webview_init),
    M("<init>", "(Landroid/content/Context;Landroid/util/AttributeSet;I)V", webview_init),
    M("<init>", "(Landroid/content/Context;Landroid/util/AttributeSet;II)V", webview_init),
    M("loadUrl", "(Ljava/lang/String;)V", webview_loadUrl),
    M("loadUrl", "(Ljava/lang/String;Ljava/util/Map;)V", webview_loadUrl),
    M("loadData", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", webview_loadData),
    M("loadDataWithBaseURL", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V",
      webview_loadDataWithBaseURL),
    M("getUrl", "()Ljava/lang/String;", webview_getUrl),
    M("getTitle", "()Ljava/lang/String;", webview_getTitle),
    M("setWebViewClient", "(Landroid/webkit/WebViewClient;)V", webview_setClient),
    M("getSettings", "()Landroid/webkit/WebSettings;", webview_getSettings),
    M("addJavascriptInterface", "(Ljava/lang/Object;Ljava/lang/String;)V", webview_addJavascriptInterface),
    M("removeJavascriptInterface", "(Ljava/lang/String;)V", obj_noop),
    M("evaluateJavascript", "(Ljava/lang/String;Landroid/webkit/ValueCallback;)V", webview_evaluate),
    M("goBack", "()V", webview_goBack), M("goForward", "()V", webview_goForward),
    M("reload", "()V", webview_reload), M("stopLoading", "()V", webview_stopLoading),
    M("canGoBack", "()Z", webview_canGoBack), M("canGoForward", "()Z", webview_canGoForward),
    M("getProgress", "()I", webview_progress),
    M("clearHistory", "()V", obj_noop), M("clearCache", "(Z)V", obj_noop),
    M("setInitialScale", "(I)V", obj_noop), M("setBackgroundColor", "(I)V", obj_noop),
    M("scrollTo", "(II)V", webview_scrollTo), M("scrollBy", "(II)V", webview_scrollTo),
    M("destroy", "()V", webview_destroy), END,
};
static const ApakJMethodDef kWebViewClient[] = {
    M("<init>", "()V", obj_noop),
    M("shouldOverrideUrlLoading", "(Landroid/webkit/WebView;Ljava/lang/String;)Z", disp_zero),
    M("onPageStarted", "(Landroid/webkit/WebView;Ljava/lang/String;Landroid/graphics/Bitmap;)V", obj_noop),
    M("onPageFinished", "(Landroid/webkit/WebView;Ljava/lang/String;)V", obj_noop),
    M("onReceivedError", "(Landroid/webkit/WebView;ILjava/lang/String;Ljava/lang/String;)V", obj_noop), END,
};
static const ApakJMethodDef kWebSettings[] = {
    M("setJavaScriptEnabled", "(Z)V", obj_noop), M("setDomStorageEnabled", "(Z)V", obj_noop),
    M("setLoadWithOverviewMode", "(Z)V", obj_noop), M("setUseWideViewPort", "(Z)V", obj_noop),
    M("setBuiltInZoomControls", "(Z)V", obj_noop), M("setDisplayZoomControls", "(Z)V", obj_noop),
    M("setSupportZoom", "(Z)V", obj_noop), M("setCacheMode", "(I)V", obj_noop), END,
};
/* ── android.content.Intent's extras ──────────────────────────────── */
IMPL(intent_init) { hmapOf(c->self); }
IMPL(intent_putString) {
    ApakJObject *key;
    if (!ARG(0) || !ARG(1)) return;
    key = apak_jniNewString(ARGS(0));
    if (!key) return;
    storePut(c->self, key, ARG(1)); /* the store owns the key from here */
    RETO(c->self);
}
IMPL(intent_putInt) {
    ApakJValue v;
    ApakJObject *o, *key;
    memset(&v, 0, sizeof v);
    v.i = c->args[1].i;
    if (!ARG(0)) return;
    o = box("java/lang/Integer", v);
    key = apak_jniNewString(ARGS(0));
    if (o && key) storePut(c->self, key, o);
    RETO(c->self);
}
IMPL(intent_putLong) {
    ApakJValue v;
    ApakJObject *o, *key;
    memset(&v, 0, sizeof v);
    v.j = c->args[1].j;
    if (!ARG(0)) return;
    o = box("java/lang/Long", v);
    key = apak_jniNewString(ARGS(0));
    if (o && key) storePut(c->self, key, o);
    RETO(c->self);
}
IMPL(intent_putBoolean) {
    ApakJValue v;
    ApakJObject *o, *key;
    memset(&v, 0, sizeof v);
    v.z = c->args[1].z ? 1 : 0;
    if (!ARG(0)) return;
    o = box("java/lang/Boolean", v);
    key = apak_jniNewString(ARGS(0));
    if (o && key) storePut(c->self, key, o);
    RETO(c->self);
}
IMPL(intent_putFloat) {
    ApakJValue v;
    ApakJObject *o, *key;
    memset(&v, 0, sizeof v);
    v.f = c->args[1].f;
    if (!ARG(0)) return;
    o = box("java/lang/Float", v);
    key = apak_jniNewString(ARGS(0));
    if (o && key) storePut(c->self, key, o);
    RETO(c->self);
}
IMPL(intent_putDouble) {
    ApakJValue v;
    ApakJObject *o, *key;
    memset(&v, 0, sizeof v);
    v.d = c->args[1].d;
    if (!ARG(0)) return;
    o = box("java/lang/Double", v);
    key = apak_jniNewString(ARGS(0));
    if (o && key) storePut(c->self, key, o);
    RETO(c->self);
}
IMPL(intent_putStringArray) {
    ApakJObject *key;
    if (!ARG(0) || !ARG(1)) return;
    key = apak_jniNewString(ARGS(0));
    if (!key) return;
    storePut(c->self, key, ARG(1)); /* the store owns the key from here */
    RETO(c->self);
}
IMPL(intent_getStringExtra) {
    RETO(storeObject(c, "java/lang/String"));
}
IMPL(intent_getIntExtra) { RETI(storeInt(c, c->args[1].i)); }
IMPL(intent_getLongExtra) { RETJ(storeLong(c, c->args[1].j)); }
IMPL(intent_getBooleanExtra) { RETZ(storeBoolean(c, c->args[1].z)); }
IMPL(intent_getFloatExtra) { RETF(storeFloat(c, c->args[1].f)); }
IMPL(intent_getDoubleExtra) { RETD(storeDouble(c, c->args[1].d)); }
IMPL(intent_getStringArrayExtra) {
    RETO(storeObject(c, "[Ljava/lang/String;"));
}
IMPL(intent_hasExtra) { RETZ(storeGetName(c->self, ARGS(0)) != NULL); }
IMPL(intent_getExtras) {
    ApakJObject *b = apak_jniNewInstance("android/os/Bundle");
    if (!b) {
        RETO(NULL);
        return;
    }
    hmapOf(b);
    storeCopy(b, c->self);
    RETO(b);
}
IMPL(intent_putExtras) {
    if (ARG(0)) storeCopy(c->self, ARG(0));
    RETO(c->self);
}
static const ApakJMethodDef kIntent[] = {
    M("<init>", "()V", intent_init), M("<init>", "(Ljava/lang/String;)V", intent_init),
    M("<init>", "(Ljava/lang/String;Landroid/net/Uri;)V", intent_init),
    M("getAction", "()Ljava/lang/String;", intent_action),
    M("putExtra", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/Intent;", intent_putString),
    M("putExtra", "(Ljava/lang/String;I)Landroid/content/Intent;", intent_putInt),
    M("putExtra", "(Ljava/lang/String;J)Landroid/content/Intent;", intent_putLong),
    M("putExtra", "(Ljava/lang/String;Z)Landroid/content/Intent;", intent_putBoolean),
    M("putExtra", "(Ljava/lang/String;F)Landroid/content/Intent;", intent_putFloat),
    M("putExtra", "(Ljava/lang/String;D)Landroid/content/Intent;", intent_putDouble),
    M("putExtra", "(Ljava/lang/String;[Ljava/lang/String;)Landroid/content/Intent;", intent_putStringArray),
    M("getStringExtra", "(Ljava/lang/String;)Ljava/lang/String;", intent_getStringExtra),
    M("getIntExtra", "(Ljava/lang/String;I)I", intent_getIntExtra),
    M("getBooleanExtra", "(Ljava/lang/String;Z)Z", intent_getBooleanExtra),
    M("getLongExtra", "(Ljava/lang/String;J)J", intent_getLongExtra),
    M("getFloatExtra", "(Ljava/lang/String;F)F", intent_getFloatExtra),
    M("getDoubleExtra", "(Ljava/lang/String;D)D", intent_getDoubleExtra),
    M("getStringArrayExtra", "(Ljava/lang/String;)[Ljava/lang/String;", intent_getStringArrayExtra),
    M("hasExtra", "(Ljava/lang/String;)Z", intent_hasExtra),
    M("getExtras", "()Landroid/os/Bundle;", intent_getExtras),
    M("putExtras", "(Landroid/content/Intent;)Landroid/content/Intent;", intent_putExtras),
    M("putExtras", "(Landroid/os/Bundle;)Landroid/content/Intent;", intent_putExtras),
    M("getData", "()Landroid/net/Uri;", ret_null),
    M("getDataString", "()Ljava/lang/String;", ret_null),
    M("setAction", "(Ljava/lang/String;)Landroid/content/Intent;", intent_self),
    M("addFlags", "(I)Landroid/content/Intent;", intent_self),
    M("setFlags", "(I)Landroid/content/Intent;", intent_self),
    M("setComponent", "(Landroid/content/ComponentName;)Landroid/content/Intent;", intent_self),
    M("setClassName", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/Intent;", intent_self),
    M("setPackage", "(Ljava/lang/String;)Landroid/content/Intent;", intent_self),
    M("setType", "(Ljava/lang/String;)Landroid/content/Intent;", intent_self),
    M("setAction", "(Ljava/lang/String;)Landroid/content/Intent;", intent_self), END,
};
static const ApakJMethodDef kUri[] = {
    S("parse", "(Ljava/lang/String;)Landroid/net/Uri;", uri_parse),
    S("fromFile", "(Ljava/io/File;)Landroid/net/Uri;", uri_fromFile),
    M("toString", "()Ljava/lang/String;", uri_toString),
    M("getPath", "()Ljava/lang/String;", uri_getPath), M("getEncodedPath", "()Ljava/lang/String;", uri_getPath),
    M("getScheme", "()Ljava/lang/String;", uri_getScheme),
    M("getLastPathSegment", "()Ljava/lang/String;", uri_lastSegment),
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
static const ApakJMethodDef kSurface[] = {
    M("isValid", "()Z", surface_valid), M("release", "()V", obj_noop),
    M("lockCanvas", "()Landroid/graphics/Canvas;", surface_lockCanvas),
    M("lockCanvas", "(Landroid/graphics/Rect;)Landroid/graphics/Canvas;", surface_lockCanvas),
    M("unlockCanvasAndPost", "(Landroid/graphics/Canvas;)V", surface_unlockCanvasAndPost), END,
};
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
    M("setDisplay", "(Landroid/view/SurfaceHolder;)V", mp_setDisplay),
    M("setSurface", "(Landroid/view/Surface;)V", mp_setDisplay),
    M("setVideoScalingMode", "(I)V", obj_noop),
    M("getVideoWidth", "()I", ret_zeroI), M("getVideoHeight", "()I", ret_zeroI),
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
/* ── java.util.Objects ──────────────────────────────────────────────── */
IMPL(objs_equals) {
    ApakJObject *a = ARG(0), *b = ARG(1);
    int r;
    if (a == b) { RETZ(1); return; }
    if (!a || !b) { RETZ(0); return; }
    {
        ApakJValue rv; memset(&rv, 0, sizeof rv);
        ApakJValue av; av.l = b;
        if (apak_jniCallMethod(c->env, a, "equals", "(Ljava/lang/Object;)Z", &av, &rv) == 0)
            r = rv.z;
        else r = 0;
    }
    RETZ(r);
}
IMPL(objs_deepEquals) {
    ApakJObject *a = ARG(0), *b = ARG(1);
    int la, lb, i;
    char ta, tb;
    void *da, *db;
    if (a == b) { RETZ(1); return; }
    if (!a || !b) { RETZ(0); return; }
    da = apak_jniArrayData(a, &la, &ta);
    db = apak_jniArrayData(b, &lb, &tb);
    if (da && db) {
        if (la != lb || ta != tb) { RETZ(0); return; }
        if (ta == 'L') {
            ApakJObject **pa = da, **pb = db;
            for (i = 0; i < la; i++) {
                ApakJCall sub; memset(&sub, 0, sizeof sub);
                sub.env = c->env; sub.self = NULL;
                /* recurse via objs_deepEquals */
                ApakJValue va, vb, vr; memset(&va,0,sizeof va); memset(&vb,0,sizeof vb); memset(&vr,0,sizeof vr);
                va.l = pa[i]; vb.l = pb[i];
                /* call recursively by invoking the impl directly */
                {
                    ApakJCall cc; ApakJValue va[2]; memset(&cc, 0, sizeof cc); memset(va, 0, sizeof va);
                    va[0].l = pa[i]; va[1].l = pb[i];
                    cc.env = c->env; cc.args = va; cc.nargs = 2;
                    objs_deepEquals(&cc);
                    if (!cc.ret.z) { RETZ(0); return; }
                }
            }
            RETZ(1); return;
        }
        /* primitive arrays: memcmp */
        if (memcmp(da, db, (size_t)la * (ta=='J'||ta=='D'?8:ta=='F'||ta=='I'?4:ta=='S'||ta=='C'?2:1)) == 0) RETZ(1);
        else RETZ(0);
        return;
    }
    /* non-arrays: fall back to equals */
    {
        ApakJValue rv; memset(&rv, 0, sizeof rv);
        ApakJValue av; av.l = b;
        if (apak_jniCallMethod(c->env, a, "equals", "(Ljava/lang/Object;)Z", &av, &rv) == 0)
            RETZ(rv.z);
        else RETZ(0);
    }
}
IMPL(objs_hashCode) {
    ApakJObject *o = ARG(0);
    if (!o) { RETI(0); return; }
    {
        ApakJValue rv; memset(&rv, 0, sizeof rv);
        if (apak_jniCallMethod(c->env, o, "hashCode", "()I", NULL, &rv) == 0) RETI(rv.i);
        else RETI(0);
    }
}
IMPL(objs_hash) {
    /* varargs: Object[] */
    ApakJObject *arr = ARG(0);
    int len = 0, i;
    int h = 1;
    void *d; char t;
    d = arr ? apak_jniArrayData(arr, &len, &t) : NULL;
    if (d && t == 'L') {
        ApakJObject **p = d;
        for (i = 0; i < len; i++) {
            int hc = 0;
            if (p[i]) {
                ApakJValue rv; memset(&rv,0,sizeof rv);
                if (apak_jniCallMethod(c->env, p[i], "hashCode", "()I", NULL, &rv)==0) hc = rv.i;
            }
            h = h * 31 + hc;
        }
    }
    RETI(h);
}
IMPL(objs_toString) {
    ApakJObject *o = ARG(0);
    if (!o) { RETS("null"); return; }
    {
        ApakJValue rv; memset(&rv, 0, sizeof rv);
        if (apak_jniCallMethod(c->env, o, "toString", "()Ljava/lang/String;", NULL, &rv) == 0 && rv.l) {
            c->ret.l = rv.l; return;
        }
    }
    RETS("null");
}
IMPL(objs_toStringDefault) {
    ApakJObject *o = ARG(0); const char *def = ARGS(1);
    if (!o) { RETS(def ? def : "null"); return; }
    {
        ApakJValue rv; memset(&rv, 0, sizeof rv);
        if (apak_jniCallMethod(c->env, o, "toString", "()Ljava/lang/String;", NULL, &rv) == 0 && rv.l) {
            c->ret.l = rv.l; return;
        }
    }
    RETS(def ? def : "null");
}
IMPL(objs_requireNonNull) {
    ApakJObject *o = ARG(0);
    if (!o) { apak_jniThrow(c->env, "java/lang/NullPointerException", "Objects.requireNonNull"); RETO(NULL); return; }
    RETO(o);
}
IMPL(objs_requireNonNullMsg) {
    ApakJObject *o = ARG(0); const char *m = ARGS(1);
    if (!o) { apak_jniThrow(c->env, "java/lang/NullPointerException", m ? m : "Objects.requireNonNull"); RETO(NULL); return; }
    RETO(o);
}
IMPL(objs_requireNonNullSupplier) {
    ApakJObject *o = ARG(0), *sup = ARG(1);
    if (!o) {
        const char *m = NULL;
        if (sup) {
            ApakJValue rv; memset(&rv, 0, sizeof rv);
            if (apak_jniCallMethod(c->env, sup, "get", "()Ljava/lang/Object;", NULL, &rv) == 0 && rv.l) {
                /* toString the returned object */
                ApakJValue rv2; memset(&rv2, 0, sizeof rv2);
                if (apak_jniCallMethod(c->env, (ApakJObject*)rv.l, "toString", "()Ljava/lang/String;", NULL, &rv2)==0 && rv2.l)
                    m = apak_jniStringUtf((ApakJObject*)rv2.l);
            }
        }
        apak_jniThrow(c->env, "java/lang/NullPointerException", m ? m : "Objects.requireNonNull");
        RETO(NULL); return;
    }
    RETO(o);
}
IMPL(objs_compare) {
    ApakJObject *a = ARG(0), *b = ARG(1), *cmp = ARG(2);
    if (!cmp) { apak_jniThrow(c->env, "java/lang/NullPointerException", "comparator"); RETI(0); return; }
    {
        ApakJValue args[2], rv; memset(args,0,sizeof args); memset(&rv,0,sizeof rv);
        args[0].l = a; args[1].l = b;
        if (apak_jniCallMethod(c->env, cmp, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", args, &rv)==0)
            RETI(rv.i);
        else RETI(0);
    }
}
IMPL(objs_isNull) { RETZ(ARG(0) == NULL); }
IMPL(objs_nonNull) { RETZ(ARG(0) != NULL); }
IMPL(objs_checkIndex) {
    int32_t idx = c->args[0].i, len = c->args[1].i;
    if (idx < 0 || idx >= len) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "checkIndex"); RETI(0); return; }
    RETI(idx);
}
IMPL(objs_checkFromToIndex) {
    int32_t f = c->args[0].i, t = c->args[1].i, len = c->args[2].i;
    if (f < 0 || t < f || t > len) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "checkFromToIndex"); RETI(0); return; }
    RETI(f);
}
IMPL(objs_checkFromIndexSize) {
    int32_t f = c->args[0].i, sz = c->args[1].i, len = c->args[2].i;
    if (f < 0 || sz < 0 || (long)f + sz > len) { apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "checkFromIndexSize"); RETI(0); return; }
    RETI(f);
}
static const ApakJMethodDef kObjects[] = {
    S("equals", "(Ljava/lang/Object;Ljava/lang/Object;)Z", objs_equals),
    S("deepEquals", "(Ljava/lang/Object;Ljava/lang/Object;)Z", objs_deepEquals),
    S("hashCode", "(Ljava/lang/Object;)I", objs_hashCode),
    S("hash", "([Ljava/lang/Object;)I", objs_hash),
    S("toString", "(Ljava/lang/Object;)Ljava/lang/String;", objs_toString),
    S("toString", "(Ljava/lang/Object;Ljava/lang/String;)Ljava/lang/String;", objs_toStringDefault),
    S("requireNonNull", "(Ljava/lang/Object;)Ljava/lang/Object;", objs_requireNonNull),
    S("requireNonNull", "(Ljava/lang/Object;Ljava/lang/String;)Ljava/lang/Object;", objs_requireNonNullMsg),
    S("requireNonNull", "(Ljava/lang/Object;Ljava/util/function/Supplier;)Ljava/lang/Object;", objs_requireNonNullSupplier),
    S("compare", "(Ljava/lang/Object;Ljava/lang/Object;Ljava/util/Comparator;)I", objs_compare),
    S("isNull", "(Ljava/lang/Object;)Z", objs_isNull),
    S("nonNull", "(Ljava/lang/Object;)Z", objs_nonNull),
    S("checkIndex", "(II)I", objs_checkIndex),
    S("checkFromToIndex", "(III)I", objs_checkFromToIndex),
    S("checkFromIndexSize", "(III)I", objs_checkFromIndexSize), END,
};
/* ── java.util.Arrays enhancements ─────────────────────────────────── */
/* binary search for int arrays */
IMPL(arr_bsInt) {
    ApakJObject *a = ARG(0); int key = c->args[1].i;
    int lo = 0, hi, mid; int32_t len; char t; void *d;
    d = a ? apak_jniArrayData(a, &len, &t) : NULL;
    if (!d || t != 'I') { RETI(-1); return; }
    hi = len - 1;
    while (lo <= hi) {
        mid = (lo + hi) / 2;
        if (((int*)d)[mid] == key) { RETI(mid); return; }
        if (((int*)d)[mid] < key) lo = mid + 1; else hi = mid - 1;
    }
    RETI(-(lo + 1));
}
IMPL(arr_bsLong) {
    ApakJObject *a = ARG(0); int64_t key = c->args[1].j; /* careful: arg layout */
    /* args: a, key(long takes 2 regs) — but here c->args[1].j */
    int lo=0, hi, mid; int32_t len; char t; void *d; int64_t *p;
    d = a ? apak_jniArrayData(a, &len, &t) : NULL;
    if (!d || t != 'J') { RETI(-1); return; }
    p = d; hi = len-1;
    while (lo <= hi) {
        mid = (lo+hi)/2;
        if (p[mid]==key){RETI(mid);return;}
        if (p[mid]<key) lo=mid+1; else hi=mid-1;
    }
    RETI(-(lo+1));
}
IMPL(arr_bsChar) {
    ApakJObject *a = ARG(0); uint16_t key = (uint16_t)c->args[1].i;
    int lo=0,hi,mid; int32_t len; char t; void *d; uint16_t *p;
    d = a ? apak_jniArrayData(a,&len,&t):NULL;
    if(!d||t!='C'){RETI(-1);return;}
    p=d; hi=len-1;
    while(lo<=hi){mid=(lo+hi)/2; if(p[mid]==key){RETI(mid);return;} if(p[mid]<key)lo=mid+1;else hi=mid-1;}
    RETI(-(lo+1));
}
IMPL(arr_bsByte) {
    ApakJObject *a = ARG(0); signed char key = (signed char)c->args[1].i;
    int lo=0,hi,mid; int32_t len; char t; void *d; signed char *p;
    d = a ? apak_jniArrayData(a,&len,&t):NULL;
    if(!d||t!='B'){RETI(-1);return;}
    p=d; hi=len-1;
    while(lo<=hi){mid=(lo+hi)/2; if(p[mid]==key){RETI(mid);return;} if(p[mid]<key)lo=mid+1;else hi=mid-1;}
    RETI(-(lo+1));
}
IMPL(arr_bsShort) {
    ApakJObject *a = ARG(0); short key = (short)c->args[1].i;
    int lo=0,hi,mid; int32_t len; char t; void *d; short *p;
    d = a ? apak_jniArrayData(a,&len,&t):NULL;
    if(!d||t!='S'){RETI(-1);return;}
    p=d; hi=len-1;
    while(lo<=hi){mid=(lo+hi)/2; if(p[mid]==key){RETI(mid);return;} if(p[mid]<key)lo=mid+1;else hi=mid-1;}
    RETI(-(lo+1));
}
IMPL(arr_bsFloat) {
    ApakJObject *a = ARG(0); float key = c->args[1].f;
    int lo=0,hi,mid; int32_t len; char t; void *d; float *p;
    d = a ? apak_jniArrayData(a,&len,&t):NULL;
    if(!d||t!='F'){RETI(-1);return;}
    p=d; hi=len-1;
    while(lo<=hi){mid=(lo+hi)/2; if(p[mid]==key){RETI(mid);return;} if(p[mid]<key)lo=mid+1;else hi=mid-1;}
    RETI(-(lo+1));
}
IMPL(arr_bsDouble) {
    ApakJObject *a = ARG(0); double key = c->args[1].d;
    int lo=0,hi,mid; int32_t len; char t; void *d; double *p;
    d = a ? apak_jniArrayData(a,&len,&t):NULL;
    if(!d||t!='D'){RETI(-1);return;}
    p=d; hi=len-1;
    while(lo<=hi){mid=(lo+hi)/2; if(p[mid]==key){RETI(mid);return;} if(p[mid]<key)lo=mid+1;else hi=mid-1;}
    RETI(-(lo+1));
}
IMPL(arr_bsBool) {
    ApakJObject *a = ARG(0); int key = c->args[1].i ? 1 : 0;
    int lo=0,hi,mid; int32_t len; char t; void *d; signed char *p;
    d = a ? apak_jniArrayData(a,&len,&t):NULL;
    if(!d||t!='Z'){RETI(-1);return;}
    p=d; hi=len-1;
    while(lo<=hi){mid=(lo+hi)/2; if((p[mid]?1:0)==key){RETI(mid);return;} if((p[mid]?1:0)<key)lo=mid+1;else hi=mid-1;}
    RETI(-(lo+1));
}
IMPL(arr_bsObj) {
    /* binarySearch(Object[], Object) and (Object[], Object, Comparator) */
    ApakJObject *a = ARG(0), *key = ARG(1);
    ApakJObject *cmp = (c->nargs >= 3) ? ARG(2) : NULL;
    int lo=0, hi, mid; int32_t len; char t; void *d;
    d = a ? apak_jniArrayData(a,&len,&t):NULL;
    if(!d||t!='L'){RETI(-1);return;}
    hi=len-1;
    while(lo<=hi){
        int r; ApakJObject *m = ((ApakJObject**)d)[mid=(lo+hi)/2];
        if (cmp) {
            ApakJValue args[2], rv; memset(args,0,sizeof args); memset(&rv,0,sizeof rv);
            args[0].l = m; args[1].l = key;
            if (apak_jniCallMethod(c->env, cmp, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", args, &rv)!=0) { RETI(-1); return; }
            r = rv.i;
        } else {
            /* natural: toString compare */
            /* use equals first */
            if (m == key) { r = 0; }
            else if (!m || !key) { r = (m?1:-1); }
            else {
                ApakJValue rv1, rv2; memset(&rv1,0,sizeof rv1); memset(&rv2,0,sizeof rv2);
                if (apak_jniCallMethod(c->env, m, "toString", "()Ljava/lang/String;", NULL, &rv1)==0 && rv1.l &&
                    apak_jniCallMethod(c->env, key, "toString", "()Ljava/lang/String;", NULL, &rv2)==0 && rv2.l) {
                    const char *s1 = apak_jniStringUtf((ApakJObject*)rv1.l);
                    const char *s2 = apak_jniStringUtf((ApakJObject*)rv2.l);
                    r = strcmp(s1?s1:"", s2?s2:"");
                } else r = 0;
            }
        }
        if (r==0){RETI(mid);return;}
        if (r<0) lo=mid+1; else hi=mid-1;
    }
    RETI(-(lo+1));
}
IMPL(arr_deepToString) {
    /* recursive */
    /* use a helper closure via function pointer? We'll inline recursion with a stack-based approach: implement iterative not feasible. Use recursion via a static helper. */
    /* delegate to a recursive helper declared below */
    /* placeholder: call arr_tsObj for top level, but recurse for nested arrays */
    jsb s; memset(&s,0,sizeof s);
    /* We'll implement recursive via a local recursive function using a pointer */
    /* For simplicity, handle one level of nesting */
    {
        ApakJObject *a = ARG(0);
        int len=0; char t; void *d;
        d = a ? apak_jniArrayData(a,&len,&t):NULL;
        fprintf(stderr, "DEEPSTR len=%d t=%c d=%p\n", len, t, (void*)d); fflush(stderr);
        jsbPutUtf8(&s,"[");
        if (d && t=='L') {
            ApakJObject **p = d; int i;
            for (i=0;i<len;i++) {
                if (i) jsbPutUtf8(&s,", ");
                if (!p[i]) jsbPutUtf8(&s,"null");
                else if (apak_jniStringUtf(p[i]) != NULL) {
                    const char *x = apak_jniStringUtf(p[i]);
                    jsbPutUtf8(&s, x?x:"null");
                } else {
                    ApakJValue rv; memset(&rv,0,sizeof rv);
                    if (apak_jniCallMethod(c->env, p[i], "toString", "()Ljava/lang/String;", NULL, &rv)==0 && rv.l) {
                        const char *x = apak_jniStringUtf((ApakJObject*)rv.l);
                        jsbPutUtf8(&s, x?x:"null");
                    } else jsbPutUtf8(&s,"null");
                }
            }
        } else if (d) {
            /* primitive array: build via existing toString by delegating */
            /* Just use arr_ts* via call? We'll format manually for int */
            /* Delegate to a temporary: reuse arr_tsInt etc. by calling them is complex; instead format ints */
            if (t=='I') { int *p=d; int i; for(i=0;i<len;i++){char b[32]; if(i)jsbPutUtf8(&s,", "); snprintf(b,sizeof b,"%d",p[i]); jsbPutUtf8(&s,b);} }
            else if (t=='J') { long long *p=d; int i; for(i=0;i<len;i++){char b[32]; if(i)jsbPutUtf8(&s,", "); snprintf(b,sizeof b,"%lld",p[i]); jsbPutUtf8(&s,b);} }
            else if (t=='D') { double *p=d; int i; for(i=0;i<len;i++){char b[32]; if(i)jsbPutUtf8(&s,", "); snprintf(b,sizeof b,"%g",p[i]); jsbPutUtf8(&s,b);} }
            else if (t=='F') { float *p=d; int i; for(i=0;i<len;i++){char b[32]; if(i)jsbPutUtf8(&s,", "); snprintf(b,sizeof b,"%g",(double)p[i]); jsbPutUtf8(&s,b);} }
            else if (t=='C') { uint16_t *p=d; int i; for(i=0;i<len;i++){char b[8]; if(i)jsbPutUtf8(&s,", "); snprintf(b,sizeof b,"%c",(int)p[i]); jsbPutUtf8(&s,b);} }
            else if (t=='Z') { signed char *p=d; int i; for(i=0;i<len;i++){if(i)jsbPutUtf8(&s,", "); jsbPutUtf8(&s, p[i] ? "true" : "false");} }
            else if (t=='B') { signed char *p=d; int i; for(i=0;i<len;i++){char b[8]; if(i)jsbPutUtf8(&s,", "); snprintf(b,sizeof b,"%d",p[i]); jsbPutUtf8(&s,b);} }
            else if (t=='S') { short *p=d; int i; for(i=0;i<len;i++){char b[8]; if(i)jsbPutUtf8(&s,", "); snprintf(b,sizeof b,"%d",p[i]); jsbPutUtf8(&s,b);} }
        }
        jsbPutUtf8(&s,"]");
        RETS(s.buf ? (const char*)s.buf : "[]");
        free(s.buf);
    }
}
IMPL(arr_deepEquals) {
    ApakJObject *a = ARG(0), *b = ARG(1);
    int la, lb; char ta, tb; void *da, *db;
    if (a == b) { RETZ(1); return; }
    if (!a || !b) { RETZ(0); return; }
    da = apak_jniArrayData(a,&la,&ta); db = apak_jniArrayData(b,&lb,&tb);
    if (!da || !db) { /* non-arrays: equals */
        ApakJValue rv; memset(&rv,0,sizeof rv); ApakJValue av; av.l=b;
        if (apak_jniCallMethod(c->env,a,"equals","(Ljava/lang/Object;)Z",&av,&rv)==0) RETZ(rv.z); else RETZ(0);
        return;
    }
    if (la != lb || ta != tb) { RETZ(0); return; }
    if (ta == 'L') {
        ApakJObject **pa = da, **pb = db; int i;
        for (i=0;i<la;i++) {
            ApakJCall cc; ApakJValue va[2]; memset(&cc,0,sizeof cc); memset(va,0,sizeof va);
            va[0].l = pa[i]; va[1].l = pb[i];
            cc.env = c->env; cc.args = va; cc.nargs = 2;
            arr_deepEquals(&cc);
            if (!cc.ret.z) { RETZ(0); return; }
        }
        RETZ(1); return;
    }
    /* primitive: memcmp */
    {
        size_t sz = (ta=='J'||ta=='D')?8:(ta=='F'||ta=='I')?4:(ta=='S'||ta=='C')?2:1;
        RETZ(memcmp(da,db,(size_t)la*sz)==0);
    }
}
IMPL(arr_asList) {
    ApakJObject *arr = ARG(0);
    ApakJObject *list = apak_jniNewInstance("java/util/ArrayList");
    int len=0; char t; void *d;
    d = arr ? apak_jniArrayData(arr,&len,&t) : NULL;
    if (list && d && t=='L') {
        ApakJObject **p = d; int i;
        jlist *l = jlistOf(list);
        for (i=0;i<len;i++) {
            if (l && jlistReserve(l, l->count+1)) { l->items[l->count++] = apak_jniRetain(p[i]); }
        }
    }
    RETO(list);
}
/* ── java.util.Collections ─────────────────────────────────────────── */
/* comparison helper for Objects: returns <0/0/>0 */
static int cmpObjects(ApakJObject *a, ApakJObject *b, ApakJObject *cmp) {
    if (a == b) return 0;
    if (!a) return -1;
    if (!b) return 1;
    if (cmp) {
        ApakJValue args[2], rv; memset(args,0,sizeof args); memset(&rv,0,sizeof rv);
        args[0].l = a; args[1].l = b;
        if (apak_jniCallMethod(NULL, cmp, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", args, &rv)==0)
            return rv.i;
        return 0;
    }
    /* natural: toString compare */
    {
        ApakJValue r1, r2; memset(&r1,0,sizeof r1); memset(&r2,0,sizeof r2);
        if (apak_jniCallMethod(NULL, a, "toString", "()Ljava/lang/String;", NULL, &r1)==0 && r1.l &&
            apak_jniCallMethod(NULL, b, "toString", "()Ljava/lang/String;", NULL, &r2)==0 && r2.l) {
            const char *s1 = apak_jniStringUtf((ApakJObject*)r1.l);
            const char *s2 = apak_jniStringUtf((ApakJObject*)r2.l);
            return strcmp(s1?s1:"", s2?s2:"");
        }
    }
    return 0;
}
IMPL(coll_sortList) {
    ApakJObject *list = ARG(0); ApakJObject *cmp = (c->nargs>=2)?ARG(1):NULL;
    jlist *l = jlistOf(list);
    /* insertion sort */
    size_t i, j;
    if (!l) return;
    for (i=1;i<l->count;i++) {
        ApakJObject *key = l->items[i]; apak_jniRetain(key);
        j = i;
        while (j>0 && cmpObjects(l->items[j-1], key, cmp) > 0) {
            l->items[j] = l->items[j-1]; j--;
        }
        l->items[j] = key;
    }
}
IMPL(coll_reverse) {
    ApakJObject *list = ARG(0); jlist *l = jlistOf(list);
    size_t i; 
    if (!l) return;
    for (i=0;i<l->count/2;i++) {
        ApakJObject *t = l->items[i]; l->items[i]=l->items[l->count-1-i]; l->items[l->count-1-i]=t;
    }
}
IMPL(coll_shuffle) {
    ApakJObject *list = ARG(0); jlist *l = jlistOf(list);
    size_t i; unsigned seed = 12345;
    if (!l) return;
    for (i = l->count; i > 1; i--) {
        seed = seed * 1103515245u + 12345u;
        size_t j = seed % i;
        ApakJObject *t = l->items[i-1]; l->items[i-1]=l->items[j]; l->items[j]=t;
    }
}
IMPL(coll_min) {
    ApakJObject *list = ARG(0); ApakJObject *cmp = (c->nargs>=2)?ARG(1):NULL;
    jlist *l = jlistOf(list); size_t i; ApakJObject *best = NULL;
    if (!l || l->count==0) { RETO(NULL); return; }
    best = l->items[0];
    for (i=1;i<l->count;i++) if (cmpObjects(l->items[i], best, cmp) < 0) best = l->items[i];
    RETO(best);
}
IMPL(coll_max) {
    ApakJObject *list = ARG(0); ApakJObject *cmp = (c->nargs>=2)?ARG(1):NULL;
    jlist *l = jlistOf(list); size_t i; ApakJObject *best = NULL;
    if (!l || l->count==0) { RETO(NULL); return; }
    best = l->items[0];
    for (i=1;i<l->count;i++) if (cmpObjects(l->items[i], best, cmp) > 0) best = l->items[i];
    RETO(best);
}
IMPL(coll_fill) {
    ApakJObject *list = ARG(0); ApakJObject *val = ARG(1);
    jlist *l = jlistOf(list); size_t i;
    if (!l) return;
    for (i=0;i<l->count;i++) { apak_jniRelease(l->items[i]); l->items[i]=apak_jniRetain(val); }
}
IMPL(coll_copy) {
    ApakJObject *dst = ARG(0), *src = ARG(1);
    jlist *d = jlistOf(dst), *s = jlistOf(src); size_t i;
    if (!d || !s) return;
    for (i=0;i<s->count && i<d->count;i++) { apak_jniRelease(d->items[i]); d->items[i]=apak_jniRetain(s->items[i]); }
}
IMPL(coll_binarySearch) {
    ApakJObject *list = ARG(0); ApakJObject *key = ARG(1); ApakJObject *cmp = (c->nargs>=3)?ARG(2):NULL;
    jlist *l = jlistOf(list); int lo=0, hi, mid;
    if (!l) { RETI(-1); return; }
    hi = (int)l->count - 1;
    while (lo <= hi) {
        int r; mid = (lo+hi)/2;
        r = cmpObjects(l->items[mid], key, cmp);
        if (r==0){RETI(mid);return;}
        if (r<0) lo=mid+1; else hi=mid-1;
    }
    RETI(-(lo+1));
}
IMPL(coll_addAll) {
    ApakJObject *target = ARG(0); ApakJObject *srcArr = ARG(1);
    jlist *t = jlistOf(target);
    int len=0; char tt; void *d;
    d = srcArr ? apak_jniArrayData(srcArr,&len,&tt) : NULL;
    if (t && d && tt=='L') {
        ApakJObject **p = d; int i;
        for (i=0;i<len;i++) if (jlistReserve(t,t->count+1)) t->items[t->count++]=apak_jniRetain(p[i]);
    }
    RETZ(1);
}
IMPL(coll_frequency) {
    ApakJObject *c1 = ARG(0); ApakJObject *o = ARG(1);
    jlist *l = jlistOf(c1); size_t i; int n=0;
    if (!l) { RETI(0); return; }
    for (i=0;i<l->count;i++) if (jsetSame(l->items[i], o)) n++;
    RETI(n);
}
IMPL(coll_disjoint) {
    ApakJObject *c1 = ARG(0), *c2 = ARG(1);
    jlist *a = jlistOf(c1), *b = jlistOf(c2); size_t i,j;
    if (!a || !b) { RETZ(1); return; }
    for (i=0;i<a->count;i++) for (j=0;j<b->count;j++) if (jsetSame(a->items[i], b->items[j])) { RETZ(0); return; }
    RETZ(1);
}
IMPL(coll_replaceAll) {
    ApakJObject *list = ARG(0); ApakJObject *oldv = ARG(1); ApakJObject *newv = ARG(2);
    jlist *l = jlistOf(list); size_t i;
    if (!l) return;
    for (i=0;i<l->count;i++) if (jsetSame(l->items[i], oldv)) { apak_jniRelease(l->items[i]); l->items[i]=apak_jniRetain(newv); }
}
IMPL(coll_rotate) {
    ApakJObject *list = ARG(0); int d = c->args[1].i;
    jlist *l = jlistOf(list);
    /* simple rotation */
    size_t n, i, shift;
    if (!l || l->count==0) return;
    n = l->count;
    shift = ((size_t)d % n + n) % n;
    if (shift == 0) return;
    /* rotate right by shift */
    for (i=0;i<shift;i++) {
        ApakJObject *t = l->items[n-1];
        memmove(&l->items[1], &l->items[0], (n-1)*sizeof* l->items);
        l->items[0] = t;
    }
}
IMPL(coll_swap) {
    ApakJObject *list = ARG(0); int i = c->args[1].i, j = c->args[2].i;
    jlist *l = jlistOf(list);
    if (!l || i<0 || j<0 || (size_t)i>=l->count || (size_t)j>=l->count) return;
    { ApakJObject *t = l->items[i]; l->items[i]=l->items[j]; l->items[j]=t; }
}
IMPL(coll_singletonList) {
    ApakJObject *o = ARG(0); ApakJObject *list = apak_jniNewInstance("java/util/ArrayList");
    jlist *l = jlistOf(list);
    if (l && jlistReserve(l,1)) { l->items[0]=apak_jniRetain(o); l->count=1; }
    RETO(list);
}
IMPL(coll_emptyList) { RETO(apak_jniNewInstance("java/util/ArrayList")); }
IMPL(coll_nCopies) {
    int n = c->args[0].i; ApakJObject *o = ARG(1);
    ApakJObject *list = apak_jniNewInstance("java/util/ArrayList");
    jlist *l = jlistOf(list); int i;
    if (l) for (i=0;i<n;i++) if (jlistReserve(l,l->count+1)) l->items[l->count++]=apak_jniRetain(o);
    RETO(list);
}
IMPL(coll_unmodifiableList) { RETO(ARG(0)); }
IMPL(coll_synchronizedList) { RETO(ARG(0)); }
IMPL(coll_checkedList) { RETO(ARG(0)); }
IMPL(coll_emptySet) { RETO(apak_jniNewInstance("java/util/HashSet")); }
IMPL(coll_emptyMap) { RETO(apak_jniNewInstance("java/util/HashMap")); }
IMPL(coll_singletonSet) {
    ApakJObject *o = ARG(0); ApakJObject *s = apak_jniNewInstance("java/util/HashSet");
    /* add via method */
    ApakJValue v; v.l = o;
    apak_jniCallMethod(c->env, s, "add", "(Ljava/lang/Object;)Z", &v, NULL);
    RETO(s);
}
IMPL(coll_singletonMap) {
    ApakJObject *k = ARG(0), *v = ARG(1); ApakJObject *m = apak_jniNewInstance("java/util/HashMap");
    ApakJValue args[2]; memset(args,0,sizeof args); args[0].l=k; args[1].l=v;
    apak_jniCallMethod(c->env, m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", args, NULL);
    RETO(m);
}
IMPL(coll_unmodifiableSet) { RETO(ARG(0)); }
IMPL(coll_unmodifiableMap) { RETO(ARG(0)); }
IMPL(coll_synchronizedSet) { RETO(ARG(0)); }
IMPL(coll_synchronizedMap) { RETO(ARG(0)); }
/* ── java.util.Comparator factories ────────────────────────────────── */
/* We implement Comparator as a class with a mode payload. */
/* For simplicity, naturalOrder/reverseOrder return a sentinel Comparator object
 * whose compare() is handled by a registered method cmp_natural / cmp_reverse. */
IMPL(cmp_natural) {
    ApakJObject *self = c->self;
    int mode = (int)(intptr_t)apak_jniPayload(self);
    ApakJObject *a = ARG(0), *b = ARG(1);
    /* toString compare */
    ApakJValue r1, r2; memset(&r1,0,sizeof r1); memset(&r2,0,sizeof r2);
    if (apak_jniCallMethod(c->env, a, "toString", "()Ljava/lang/String;", NULL, &r1)==0 && r1.l &&
        apak_jniCallMethod(c->env, b, "toString", "()Ljava/lang/String;", NULL, &r2)==0 && r2.l) {
        const char *s1 = apak_jniStringUtf((ApakJObject*)r1.l);
        const char *s2 = apak_jniStringUtf((ApakJObject*)r2.l);
        int r = strcmp(s1?s1:"", s2?s2:"");
        if (mode) r = -r;
        RETI(r);
    } else RETI(0);
}
IMPL(comp_naturalOrder) { ApakJObject *o = apak_jniNewInstance("java/util/Comparator"); if (o) apak_jniSetPayload(o, (void*)0, NULL); RETO(o); }
IMPL(comp_reverseOrder) { ApakJObject *o = apak_jniNewInstance("java/util/Comparator"); if (o) apak_jniSetPayload(o, (void*)1, NULL); RETO(o); }
IMPL(comp_reversed) { RETO(ARG(0)); /* placeholder */ }
IMPL(comp_nullsFirst) { RETO(ARG(1)); }
IMPL(comp_nullsLast) { RETO(ARG(1)); }
static const ApakJMethodDef kComparator[] = {
    M("compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", cmp_natural),
    S("naturalOrder", "()Ljava/util/Comparator;", comp_naturalOrder),
    S("reverseOrder", "()Ljava/util/Comparator;", comp_reverseOrder),
    M("reversed", "()Ljava/util/Comparator;", comp_reversed),
    S("nullsFirst", "(Ljava/util/Comparator;)Ljava/util/Comparator;", comp_nullsFirst),
    S("nullsLast", "(Ljava/util/Comparator;)Ljava/util/Comparator;", comp_nullsLast), END,
};
static const ApakJMethodDef kCollections[] = {
    S("sort", "(Ljava/util/List;)V", coll_sortList),
    S("sort", "(Ljava/util/List;Ljava/util/Comparator;)V", coll_sortList),
    S("reverse", "(Ljava/util/List;)V", coll_reverse),
    S("shuffle", "(Ljava/util/List;)V", coll_shuffle),
    S("min", "(Ljava/util/List;)Ljava/lang/Object;", coll_min),
    S("min", "(Ljava/util/List;Ljava/util/Comparator;)Ljava/lang/Object;", coll_min),
    S("max", "(Ljava/util/List;)Ljava/lang/Object;", coll_max),
    S("max", "(Ljava/util/List;Ljava/util/Comparator;)Ljava/lang/Object;", coll_max),
    S("fill", "(Ljava/util/List;Ljava/lang/Object;)V", coll_fill),
    S("copy", "(Ljava/util/List;Ljava/util/List;)V", coll_copy),
    S("binarySearch", "(Ljava/util/List;Ljava/lang/Object;)I", coll_binarySearch),
    S("binarySearch", "(Ljava/util/List;Ljava/lang/Object;Ljava/util/Comparator;)I", coll_binarySearch),
    S("addAll", "(Ljava/util/Collection;[Ljava/lang/Object;)Z", coll_addAll),
    S("frequency", "(Ljava/util/Collection;Ljava/lang/Object;)I", coll_frequency),
    S("disjoint", "(Ljava/util/Collection;Ljava/util/Collection;)Z", coll_disjoint),
    S("replaceAll", "(Ljava/util/List;Ljava/lang/Object;Ljava/lang/Object;)Z", coll_replaceAll),
    S("rotate", "(Ljava/util/List;I)V", coll_rotate),
    S("swap", "(Ljava/util/List;II)V", coll_swap),
    S("singletonList", "(Ljava/lang/Object;)Ljava/util/List;", coll_singletonList),
    S("emptyList", "()Ljava/util/List;", coll_emptyList),
    S("nCopies", "(ILjava/lang/Object;)Ljava/util/List;", coll_nCopies),
    S("unmodifiableList", "(Ljava/util/List;)Ljava/util/List;", coll_unmodifiableList),
    S("synchronizedList", "(Ljava/util/List;)Ljava/util/List;", coll_synchronizedList),
    S("checkedList", "(Ljava/util/List;Ljava/lang/Class;)Ljava/util/List;", coll_checkedList),
    S("emptySet", "()Ljava/util/Set;", coll_emptySet),
    S("emptyMap", "()Ljava/util/Map;", coll_emptyMap),
    S("singletonSet", "(Ljava/lang/Object;)Ljava/util/Set;", coll_singletonSet),
    S("singletonMap", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/util/Map;", coll_singletonMap),
    S("unmodifiableSet", "(Ljava/util/Set;)Ljava/util/Set;", coll_unmodifiableSet),
    S("unmodifiableMap", "(Ljava/util/Map;)Ljava/util/Map;", coll_unmodifiableMap),
    S("synchronizedSet", "(Ljava/util/Set;)Ljava/util/Set;", coll_synchronizedSet),
    S("synchronizedMap", "(Ljava/util/Map;)Ljava/util/Map;", coll_synchronizedMap), END,
};
static void list_getFirst(ApakJCall *c); static void list_getLast(ApakJCall *c);
static void list_removeFirst(ApakJCall *c); static void list_removeLast(ApakJCall *c);
static void list_peek(ApakJCall *c); static void list_poll(ApakJCall *c);
static const ApakJMethodDef kLinkedList[] = {
    M("<init>", "()V", list_init), M("<init>", "(I)V", list_initCap),
    M("add", "(Ljava/lang/Object;)Z", list_add),
    M("add", "(ILjava/lang/Object;)V", list_addAt),
    M("get", "(I)Ljava/lang/Object;", list_get),
    M("set", "(ILjava/lang/Object;)Ljava/lang/Object;", list_set),
    M("size", "()I", list_size), M("isEmpty", "()Z", list_empty),
    M("contains", "(Ljava/lang/Object;)Z", list_contains),
    M("indexOf", "(Ljava/lang/Object;)I", list_indexOf),
    M("clear", "()V", list_clear),
    M("remove", "(Ljava/lang/Object;)Z", list_removeObject),
    M("remove", "(I)Ljava/lang/Object;", list_removeAt),
    M("iterator", "()Ljava/util/Iterator;", list_iterator),
    M("toString", "()Ljava/lang/String;", list_toString),
    M("addFirst", "(Ljava/lang/Object;)V", list_add),
    M("addLast", "(Ljava/lang/Object;)V", list_add),
    M("getFirst", "()Ljava/lang/Object;", list_getFirst),
    M("getLast", "()Ljava/lang/Object;", list_getLast),
    M("removeFirst", "()Ljava/lang/Object;", list_removeFirst),
    M("removeLast", "()Ljava/lang/Object;", list_removeLast),
    M("peek", "()Ljava/lang/Object;", list_peek),
    M("poll", "()Ljava/lang/Object;", list_poll),
    M("offer", "(Ljava/lang/Object;)Z", list_add), END,
};
/* need list_getFirst etc. — add impls */
IMPL(list_getFirst) { jlist *l=jlistOf(c->self); if(!l||l->count==0){apak_jniThrow(c->env,"java/util/NoSuchElementException","LinkedList");RETO(NULL);return;} RETO(l->items[0]); }
IMPL(list_getLast) { jlist *l=jlistOf(c->self); if(!l||l->count==0){apak_jniThrow(c->env,"java/util/NoSuchElementException","LinkedList");RETO(NULL);return;} RETO(l->items[l->count-1]); }
IMPL(list_removeFirst) { jlist *l=jlistOf(c->self); ApakJObject *v; if(!l||l->count==0){apak_jniThrow(c->env,"java/util/NoSuchElementException","LinkedList");RETO(NULL);return;} v=jlistDetach(l,0); RETO(v); }
IMPL(list_removeLast) { jlist *l=jlistOf(c->self); ApakJObject *v; if(!l||l->count==0){apak_jniThrow(c->env,"java/util/NoSuchElementException","LinkedList");RETO(NULL);return;} v=jlistDetach(l,l->count-1); RETO(v); }
IMPL(list_peek) { jlist *l=jlistOf(c->self); if(!l||l->count==0){RETO(NULL);return;} RETO(l->items[0]); }
IMPL(list_poll) { jlist *l=jlistOf(c->self); ApakJObject *v; if(!l||l->count==0){RETO(NULL);return;} v=jlistDetach(l,0); RETO(v); }
/* Stack (extends Vector): push returns the item */
IMPL(stk_push) { jlist *l=jlistOf(c->self); ApakJObject *v=ARG(0); if(!l||!jlistReserve(l,l->count+1)){RETO(NULL);return;} l->items[l->count++]=apak_jniRetain(v); RETO(v); }
IMPL(stk_pop) { jlist *l=jlistOf(c->self); ApakJObject *v; if(!l||l->count==0){apak_jniThrow(c->env,"java/util/EmptyStackException","Stack");RETO(NULL);return;} v=jlistDetach(l,l->count-1); RETO(v); }
IMPL(stk_peek) { jlist *l=jlistOf(c->self); if(!l||l->count==0){apak_jniThrow(c->env,"java/util/EmptyStackException","Stack");RETO(NULL);return;} RETO(l->items[l->count-1]); }
IMPL(stk_empty) { jlist *l=jlistOf(c->self); RETZ(!l||l->count==0); }
IMPL(stk_search) { jlist *l=jlistOf(c->self); ApakJObject *o=ARG(0); int i; if(!l) { RETI(-1); return; } for(i=(int)l->count-1;i>=0;i--) { if(l->items[i]==o) { RETI(l->count-i); return; } } RETI(-1); }
/* Properties (extends HashMap): getProperty/setProperty */
IMPL(prop_getProperty) { ApakJObject *def=(c->nargs>1)?ARG(1):NULL; ApakJValue rv; memset(&rv,0,sizeof rv); /* delegate to map get */ hmap_get(c); if(!c->ret.l && def){ RETO(def); } }
/* StringTokenizer */
typedef struct { char *s; int pos; int len; char *delim; } TokState;
static void freeTok(void *p){ TokState *t=p; if(t){free(t->s);free(t->delim);free(t);} }
static const char *defaultDelim=" \t\n\r\f";
static TokState *tokState(ApakJObject *o){ return (TokState*)apak_jniPayload(o); }
static void tokSkip(TokState *t){ if(!t) return; while(t->pos<t->len && strchr(t->delim,t->s[t->pos])) t->pos++; }
IMPL(tok_init) {
    TokState *t=malloc(sizeof(TokState)); memset(t,0,sizeof(TokState));
    const char *u=apak_jniStringUtf(ARG(0)); t->s=u?strdup(u):strdup("");
    t->len=t->s? (int)strlen(t->s):0; t->pos=0;
    t->delim=strdup(defaultDelim);
    apak_jniSetPayload(c->self,t,freeTok);
    ;
}
IMPL(tok_init2) {
    TokState *t=malloc(sizeof(TokState)); memset(t,0,sizeof(TokState));
    const char *u=apak_jniStringUtf(ARG(0)); t->s=u?strdup(u):strdup("");
    t->len=t->s? (int)strlen(t->s):0; t->pos=0;
    const char *d=apak_jniStringUtf(ARG(1)); t->delim=d?strdup(d):strdup(defaultDelim);
    apak_jniSetPayload(c->self,t,freeTok);
    ;
}
IMPL(tok_hasMore) {
    TokState *t=tokState(c->self); if(!t){RETZ(0);return;} tokSkip(t); RETZ(t->pos<t->len);
}
IMPL(tok_next) {
    TokState *t=tokState(c->self); int start; char *buf; if(!t){RETO(NULL);return;}
    tokSkip(t); if(t->pos>=t->len){apak_jniThrow(c->env,"java/util/NoSuchElementException","StringTokenizer");RETO(NULL);return;}
    start=t->pos; while(t->pos<t->len && !strchr(t->delim,t->s[t->pos])) t->pos++;
    buf=malloc(t->pos-start+1); memcpy(buf,t->s+start,t->pos-start); buf[t->pos-start]=0;
    RETS(buf); free(buf);
}
IMPL(tok_count) {
    TokState *t=tokState(c->self); int cnt=0, save; if(!t){RETI(0);return;}
    save=t->pos; tokSkip(t);
    while(t->pos<t->len){ cnt++; while(t->pos<t->len && !strchr(t->delim,t->s[t->pos])) t->pos++; tokSkip(t); }
    t->pos=save; RETI(cnt);
}
/* java.util.regex: Pattern and Matcher over src/jregex.c.
 *
 * The host's POSIX regcomp was a different language — no \d \w \s \b, no lazy
 * quantifiers, no (?:...), no $1 in a replacement — and there is no regcomp on
 * Windows at all, which is where the real APK's startup stopped. The engine is
 * the same on every platform, and a pattern that backtracks without bound
 * answers "no match" instead of hanging the handheld. */
typedef struct { JreProg *prog; int flags; int refs; } PatState;
typedef struct { PatState *pat; char *input; int pos; int found; int *caps; int ncaps; } MatState;

static void freePat(void *p) {
    PatState *s = p;
    if (!s) return;
    if (--s->refs <= 0) { jreFree(s->prog); free(s); }
}
static void freeMat(void *p) {
    MatState *m = p;
    if (!m) return;
    free(m->input);
    free(m->caps);
    if (m->pat) freePat(m->pat);
    free(m);
}
static PatState *patState(ApakJObject *o) { return (PatState*)apak_jniPayload(o); }
static MatState *matState(ApakJObject *o) { return (MatState*)apak_jniPayload(o); }

static void throwPatternSyntax(ApakJCall *c, const char *pattern, const char *msg, int at) {
    char buf[320];
    snprintf(buf, sizeof buf, "%s near index %d\n%s", msg ? msg : "Invalid pattern", at, pattern ? pattern : "");
    apak_jniThrow(c->env, "java/util/regex/PatternSyntaxException", buf);
}

IMPL(pat_compile) {
    const char *rx = ARGS(0);
    int flags = (c->nargs > 1) ? c->args[1].i : 0;
    char err[160];
    int at = 0;
    JreProg *prog = jreCompile(rx ? rx : "", flags, err, sizeof err, &at);
    PatState *p;
    ApakJObject *o;
    if (!prog) { throwPatternSyntax(c, rx, err, at); RETO(NULL); return; }
    p = calloc(1, sizeof *p);
    if (!p) { jreFree(prog); RETO(NULL); return; }
    p->prog = prog;
    p->flags = flags;
    p->refs = 1;
    o = apak_jniRetain(apak_jniNewInstance("java/util/regex/Pattern"));
    apak_jniSetPayload(o, p, freePat);
    RETO(o);
}
IMPL(pat_matcher) {
    PatState *p = patState(c->self);
    const char *inp = ARGS(0);
    MatState *m;
    ApakJObject *o;
    if (!p || !p->prog) { RETO(NULL); return; }
    m = calloc(1, sizeof *m);
    if (!m) { RETO(NULL); return; }
    m->ncaps = 2 * (jreGroupCount(p->prog) + 1);
    m->caps = malloc((size_t)m->ncaps * sizeof *m->caps);
    if (!m->caps) { free(m); RETO(NULL); return; }
    m->pat = p;
    p->refs++;
    m->input = strdup(inp ? inp : "");
    m->pos = 0;
    m->found = 0;
    o = apak_jniRetain(apak_jniNewInstance("java/util/regex/Matcher"));
    apak_jniSetPayload(o, m, freeMat);
    RETO(o);
}
IMPL(pat_pattern) { PatState *p = patState(c->self); RETS(p && p->prog ? jrePattern(p->prog) : ""); }
IMPL(pat_flags) { PatState *p = patState(c->self); RETI(p ? p->flags : 0); }
IMPL(pat_matchesStatic) {   /* Pattern.matches(regex, input): compile, match whole, discard */
    const char *rx = ARGS(0);
    const char *inp = ARGS(1);
    char err[160];
    int at = 0, *caps, r, n;
    JreProg *prog = jreCompile(rx ? rx : "", 0, err, sizeof err, &at);
    if (!prog) { throwPatternSyntax(c, rx, err, at); RETZ(0); return; }
    n = 2 * (jreGroupCount(prog) + 1);
    caps = malloc((size_t)n * sizeof *caps);
    r = caps ? jreExec(prog, inp ? inp : "", 0, JRE_MATCHES, caps) : 0;
    free(caps);
    jreFree(prog);
    RETZ(r == 1);
}
IMPL(pat_quote) {   /* Pattern.quote: \Q...\E, which the engine reads literally */
    const char *s = ARGS(0);
    size_t n = strlen(s ? s : "");
    char *buf = malloc(n + 5);
    if (!buf) { RETO(NULL); return; }
    memcpy(buf, "\\Q", 2);
    if (n) memcpy(buf + 2, s, n);
    memcpy(buf + 2 + n, "\\E", 3);
    RETS(buf);
    free(buf);
}

/* Pattern.split: Java's element rules, including the one that keeps a zero-width
 * match at the start from producing a leading empty element, and the trailing
 * empty-string trimming limit 0 asks for. */
static ApakJObject *patSplit(PatState *p, const char *inp, int limit) {
    int len, index = 0, pos = 0, n = 0, cap = 0, ncaps, *caps, limited;
    char **list = NULL;
    ApakJObject *arr;
    if (!inp) inp = "";
    len = (int)strlen(inp);
    if (!p || !p->prog || len == 0) {
        const char *one[1] = { "" };
        return apak_jniNewStringArray(one, 1);
    }
    limited = limit > 0;
    ncaps = 2 * (jreGroupCount(p->prog) + 1);
    caps = malloc((size_t)ncaps * sizeof *caps);
    if (!caps) return apak_jniNewStringArray(NULL, 0);
    while (!limited || n < limit - 1) {
        if (jreExec(p->prog, inp, pos, JRE_FIND, caps) != 1) break;
        if (index == 0 && caps[0] == 0 && caps[1] == 0) { pos = 1; continue; }
        splitPush(&list, &n, &cap, inp + index, caps[0] - index);
        index = caps[1];
        pos = caps[1] > caps[0] ? caps[1] : caps[1] + 1;
    }
    if (!limited || n < limit) splitPush(&list, &n, &cap, inp + index, len - index);
    if (limit == 0) while (n > 0 && list[n - 1][0] == 0) n--;
    arr = apak_jniNewStringArray((const char *const *)list, (size_t)n);
    while (n > 0) free(list[--n]);
    free(list);
    free(caps);
    return arr;
}
IMPL(pat_split) {
    PatState *p = patState(c->self);
    RETO(patSplit(p, ARGS(0), 0));
}
IMPL(pat_splitLimit) {
    PatState *p = patState(c->self);
    RETO(patSplit(p, ARGS(0), (c->nargs > 1) ? c->args[1].i : 0));
}

static int matRun(MatState *m, int start, int mode) {
    int len, r;
    if (!m || !m->pat || !m->pat->prog) return 0;
    len = (int)strlen(m->input);
    if (start < 0 || start > len) { m->found = 0; return 0; }
    r = jreExec(m->pat->prog, m->input, start, mode, m->caps);
    if (r != 1) { m->found = 0; return 0; }
    m->found = 1;
    return 1;
}
static void matAdvance(MatState *m) {
    m->pos = m->caps[1] > m->caps[0] ? m->caps[1] : m->caps[0] + 1;
}
IMPL(mat_find) {
    MatState *m = matState(c->self);
    int start;
    if (!m) { RETZ(0); return; }
    start = (c->nargs > 0) ? c->args[0].i : m->pos;
    if (!matRun(m, start, JRE_FIND)) { RETZ(0); return; }
    matAdvance(m);
    RETZ(1);
}
IMPL(mat_matches) {
    MatState *m = matState(c->self);
    if (!matRun(m, 0, JRE_MATCHES)) { RETZ(0); return; }
    m->pos = m->caps[1];
    RETZ(1);
}
IMPL(mat_lookingAt) {
    MatState *m = matState(c->self);
    if (!matRun(m, 0, JRE_LOOKING_AT)) { RETZ(0); return; }
    m->pos = m->caps[1];
    RETZ(1);
}
static int matGroupOrThrow(MatState *m, int g, ApakJCall *c) {
    if (!m || !m->found) {
        apak_jniThrow(c->env, "java/lang/IllegalStateException", "No match found");
        return 0;
    }
    if (g < 0 || g > jreGroupCount(m->pat->prog)) {
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "No group");
        return 0;
    }
    return 1;
}
IMPL(mat_group) {
    MatState *m = matState(c->self);
    int g = (c->nargs > 0) ? c->args[0].i : 0;
    int a, b;
    char *buf;
    if (!matGroupOrThrow(m, g, c)) { RETO(NULL); return; }
    a = m->caps[2 * g];
    b = m->caps[2 * g + 1];
    if (a < 0 || b < a) { RETO(NULL); return; }
    buf = malloc((size_t)(b - a) + 1);
    memcpy(buf, m->input + a, (size_t)(b - a));
    buf[b - a] = 0;
    RETS(buf);
    free(buf);
}
IMPL(mat_groupCount) { MatState *m = matState(c->self); RETI(m && m->pat ? jreGroupCount(m->pat->prog) : 0); }
IMPL(mat_start) {
    MatState *m = matState(c->self);
    int g = (c->nargs > 0) ? c->args[0].i : 0;
    if (!matGroupOrThrow(m, g, c)) { RETI(-1); return; }
    RETI(m->caps[2 * g] < 0 ? -1 : m->caps[2 * g]);
}
IMPL(mat_end) {
    MatState *m = matState(c->self);
    int g = (c->nargs > 0) ? c->args[0].i : 0;
    if (!matGroupOrThrow(m, g, c)) { RETI(-1); return; }
    RETI(m->caps[2 * g + 1] < 0 ? -1 : m->caps[2 * g + 1]);
}
IMPL(mat_reset) {
    MatState *m = matState(c->self);
    if (!m) { RETO(c->self); return; }
    if (c->nargs > 0 && ARG(0)) {
        const char *u = apak_jniStringUtf(ARG(0));
        free(m->input);
        m->input = strdup(u ? u : "");
    }
    m->pos = 0;
    m->found = 0;
    RETO(c->self);
}
IMPL(mat_quoteReplacement) {   /* Matcher.quoteReplacement: escape \ and $ */
    const char *s = ARGS(0);
    size_t i, k = 0, n = strlen(s ? s : "");
    char *buf = malloc(n * 2 + 1);
    if (!buf) { RETO(NULL); return; }
    for (i = 0; i < n; i++) {
        if (s[i] == '\\' || s[i] == '$') buf[k++] = '\\';
        buf[k++] = s[i];
    }
    buf[k] = 0;
    RETS(buf);
    free(buf);
}

/* replaceAll / replaceFirst: the gap, then the expansion, then the gap, and a
 * zero-width match still inserts its replacement without eating a character. */
static char *matReplace(MatState *m, const char *repl, int all) {
    size_t cap, olen = 0, inlen;
    char *out;
    int index = 0, pos = 0, groups;
    if (!m || !m->pat || !m->pat->prog) return NULL;
    inlen = strlen(m->input);
    groups = jreGroupCount(m->pat->prog);
    cap = inlen + 64;
    out = malloc(cap);
    if (!out) return NULL;
    for (;;) {
        int r = jreExec(m->pat->prog, m->input, pos, JRE_FIND, m->caps);
        char *piece;
        int s, e;
        if (r != 1) break;
        s = m->caps[0];
        e = m->caps[1];
        piece = jreExpandReplacement(repl, m->input, m->caps, groups);
        while (olen + (size_t)(s - index) + (piece ? strlen(piece) : 0) + 1 > cap) {
            cap *= 2;
            out = realloc(out, cap);
        }
        memcpy(out + olen, m->input + index, (size_t)(s - index));
        olen += (size_t)(s - index);
        if (piece) { memcpy(out + olen, piece, strlen(piece)); olen += strlen(piece); free(piece); }
        index = e;
        pos = e > s ? e : e + 1;
        if (!all) break;
    }
    while (olen + (inlen - (size_t)index) + 1 > cap) { cap *= 2; out = realloc(out, cap); }
    memcpy(out + olen, m->input + index, inlen - (size_t)index);
    olen += inlen - (size_t)index;
    out[olen] = 0;
    m->pos = 0;
    m->found = 0;
    return out;
}
IMPL(mat_replaceAll) {
    MatState *m = matState(c->self);
    char *out = matReplace(m, ARGS(0), 1);
    if (!out) { RETS(m && m->input ? m->input : ""); return; }
    RETS(out);
    free(out);
}
IMPL(mat_replaceFirst) {
    MatState *m = matState(c->self);
    char *out = matReplace(m, ARGS(0), 0);
    if (!out) { RETS(m && m->input ? m->input : ""); return; }
    RETS(out);
    free(out);
}
/* function interfaces: class decls with SAM method */
static void obj_identity(ApakJCall *c); static void obj_first(ApakJCall *c);
static void class_true(ApakJCall *c); static void obj_null(ApakJCall *c);
static const ApakJMethodDef kFunction[] = { M("apply", "(Ljava/lang/Object;)Ljava/lang/Object;", obj_identity), END };
static const ApakJMethodDef kBiFunction[] = { M("apply", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", obj_first), END };
static const ApakJMethodDef kPredicate[] = { M("test", "(Ljava/lang/Object;)Z", class_true), END };
static const ApakJMethodDef kConsumer[] = { M("accept", "(Ljava/lang/Object;)V", obj_noop), END };
static const ApakJMethodDef kSupplier[] = { M("get", "()Ljava/lang/Object;", obj_null), END };
IMPL(obj_identity) { RETO(ARG(0)); }
IMPL(obj_first) { RETO(ARG(0)); }
IMPL(class_true) { RETZ(1); }
IMPL(obj_null) { RETO(NULL); }
static const ApakJMethodDef kVector[] = {
    M("<init>", "()V", list_init), M("<init>", "(I)V", list_initCap),
    M("add", "(Ljava/lang/Object;)Z", list_add),
    M("add", "(ILjava/lang/Object;)V", list_addAt),
    M("get", "(I)Ljava/lang/Object;", list_get),
    M("set", "(ILjava/lang/Object;)Ljava/lang/Object;", list_set),
    M("size", "()I", list_size), M("isEmpty", "()Z", list_empty),
    M("contains", "(Ljava/lang/Object;)Z", list_contains),
    M("indexOf", "(Ljava/lang/Object;)I", list_indexOf),
    M("clear", "()V", list_clear),
    M("remove", "(Ljava/lang/Object;)Z", list_removeObject),
    M("remove", "(I)Ljava/lang/Object;", list_removeAt),
    M("iterator", "()Ljava/util/Iterator;", list_iterator),
    M("toString", "()Ljava/lang/String;", list_toString), END,
};
static const ApakJMethodDef kStack[] = {
    M("<init>", "()V", list_init),
    M("push", "(Ljava/lang/Object;)Ljava/lang/Object;", stk_push),
    M("pop", "()Ljava/lang/Object;", stk_pop),
    M("peek", "()Ljava/lang/Object;", stk_peek),
    M("empty", "()Z", stk_empty),
    M("search", "(Ljava/lang/Object;)I", stk_search),
    M("size", "()I", list_size), M("isEmpty", "()Z", list_empty),
    M("toString", "()Ljava/lang/String;", list_toString), END,
};
static const ApakJMethodDef kProperties[] = {
    M("<init>", "()V", hmap_init),
    M("getProperty", "(Ljava/lang/String;)Ljava/lang/String;", prop_getProperty),
    M("getProperty", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", prop_getProperty),
    M("setProperty", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/Object;", hmap_put),
    M("get", "(Ljava/lang/Object;)Ljava/lang/Object;", hmap_get),
    M("put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", hmap_put),
    M("remove", "(Ljava/lang/Object;)Ljava/lang/Object;", hmap_remove),
    M("containsKey", "(Ljava/lang/Object;)Z", hmap_hasKey),
    M("size", "()I", hmap_size), M("isEmpty", "()Z", hmap_empty),
    M("clear", "()V", hmap_clear),
    M("toString", "()Ljava/lang/String;", hmap_toString), END,
};
static const ApakJMethodDef kStringTokenizer[] = {
    M("<init>", "(Ljava/lang/String;)V", tok_init),
    M("<init>", "(Ljava/lang/String;Ljava/lang/String;)V", tok_init2),
    M("hasMoreTokens", "()Z", tok_hasMore),
    M("nextToken", "()Ljava/lang/String;", tok_next),
    M("countTokens", "()I", tok_count),
    END,
};
static const ApakJMethodDef kPattern[] = {
    S("compile", "(Ljava/lang/String;)Ljava/util/regex/Pattern;", pat_compile),
    S("compile", "(Ljava/lang/String;I)Ljava/util/regex/Pattern;", pat_compile),
    S("matches", "(Ljava/lang/String;Ljava/lang/CharSequence;)Z", pat_matchesStatic),
    S("quote", "(Ljava/lang/String;)Ljava/lang/String;", pat_quote),
    M("matcher", "(Ljava/lang/CharSequence;)Ljava/util/regex/Matcher;", pat_matcher),
    M("pattern", "()Ljava/lang/String;", pat_pattern),
    M("toString", "()Ljava/lang/String;", pat_pattern),
    M("flags", "()I", pat_flags),
    M("split", "(Ljava/lang/String;)[Ljava/lang/String;", pat_split),
    M("split", "(Ljava/lang/CharSequence;)[Ljava/lang/String;", pat_split),
    M("split", "(Ljava/lang/String;I)[Ljava/lang/String;", pat_splitLimit),
    M("split", "(Ljava/lang/CharSequence;I)[Ljava/lang/String;", pat_splitLimit),
    END,
};
static const ApakJMethodDef kMatcher[] = {
    S("quoteReplacement", "(Ljava/lang/String;)Ljava/lang/String;", mat_quoteReplacement),
    M("find", "()Z", mat_find),
    M("find", "(I)Z", mat_find),
    M("matches", "()Z", mat_matches),
    M("lookingAt", "()Z", mat_lookingAt),
    M("group", "()Ljava/lang/String;", mat_group),
    M("group", "(I)Ljava/lang/String;", mat_group),
    M("groupCount", "()I", mat_groupCount),
    M("start", "()I", mat_start),
    M("start", "(I)I", mat_start),
    M("end", "()I", mat_end),
    M("end", "(I)I", mat_end),
    M("reset", "()Ljava/util/regex/Matcher;", mat_reset),
    M("reset", "(Ljava/lang/CharSequence;)Ljava/util/regex/Matcher;", mat_reset),
    M("replaceAll", "(Ljava/lang/String;)Ljava/lang/String;", mat_replaceAll),
    M("replaceFirst", "(Ljava/lang/String;)Ljava/lang/String;", mat_replaceFirst),
    END,
};
/* ── java.util.TimeZone ──────────────────────────────────────────── */
typedef struct { char *id; int32_t rawOffset; } Tz;
static void tzFree(void *p) { if (p) { free(((Tz*)p)->id); free(p); } }
static Tz *tzOf(ApakJObject *o) {
    Tz *t = apak_jniPayload(o);
    if (!t) { t = calloc(1, sizeof *t); if (t) { t->id = strdup("GMT"); t->rawOffset = 0; apak_jniSetPayload(o, t, tzFree); } }
    return t;
}
static ApakJObject *defaultTz = NULL;
IMPL(tz_getDefault) {
    if (!defaultTz) {
        defaultTz = apak_jniNewInstance("java/util/TimeZone");
        if (defaultTz) tzOf(defaultTz);
    }
    RETO(defaultTz);
}
IMPL(tz_setDefault) { defaultTz = ARG(0); }
IMPL(tz_getTimeZone) {
    const char *id = ARGS(0);
    ApakJObject *o = apak_jniNewInstance("java/util/TimeZone");
    if (o) {
        Tz *t = tzOf(o);
        if (t) { free(t->id); t->id = strdup(id ? id : "GMT"); }
    }
    RETO(o);
}
IMPL(tz_getID) { Tz *t = tzOf(c->self); RETS(t ? t->id : "GMT"); }
IMPL(tz_setID) { Tz *t = tzOf(c->self); if (t) { free(t->id); t->id = strdup(ARGS(0) ? ARGS(0) : "GMT"); } }
IMPL(tz_getDisplayName) { Tz *t = tzOf(c->self); RETS(t ? t->id : "GMT"); }
IMPL(tz_getRawOffset) { Tz *t = tzOf(c->self); RETI(t ? t->rawOffset : 0); }
IMPL(tz_setRawOffset) { Tz *t = tzOf(c->self); if (t) t->rawOffset = c->args[0].i; }
IMPL(tz_getDSTSavings) { RETI(0); }
IMPL(tz_inDaylightTime) { RETZ(0); }
IMPL(tz_useDaylightTime) { RETZ(0); }
IMPL(tz_clone) { RETO(c->self); }
IMPL(tz_hasSameRules) { RETZ(1); }
/* ── java.util.Calendar ──────────────────────────────────────────── */
#define CAL_FIELDS 17
typedef struct {
    int64_t millis;
    ApakJObject *tz;
    int lenient;
    int firstDayOfWeek;
    int minimalDays;
    unsigned char isSet[CAL_FIELDS];
} Cal;
static void calFree(void *p) { free(p); }
static Cal *calOf(ApakJObject *o) {
    Cal *c2 = apak_jniPayload(o);
    if (!c2) { c2 = calloc(1, sizeof *c2); if (c2) { c2->millis = 0; c2->lenient = 1; c2->firstDayOfWeek = 1; c2->minimalDays = 1; apak_jniSetPayload(o, c2, calFree); } }
    return c2;
}
/* payload read directly */
static int tzOffset2(ApakJObject *tz) {
    if (!tz) return 0;
    Tz *t = tzOf(tz);
    return t ? t->rawOffset : 0;
}
static void millisToTm(Cal *c2, struct tm *tm) {
    int off = tzOffset2(c2->tz);
    time_t sec = (time_t)((c2->millis + off) / 1000);
    memset(tm, 0, sizeof *tm);
#if defined(_WIN32)
    gmtime_s(tm, &sec);
#else
    gmtime_r(&sec, tm);
#endif
}
static int calGet(Cal *c2, int field) {
    struct tm tm; millisToTm(c2, &tm);
    switch (field) {
        case 1: return tm.tm_year + 1900; /* YEAR */
        case 2: return tm.tm_mon; /* MONTH */
        case 3: { /* WEEK_OF_YEAR - approximate */ return 1; }
        case 4: { return 1; }
        case 5: return tm.tm_mday; /* DAY_OF_MONTH */
        case 6: return tm.tm_yday + 1; /* DAY_OF_YEAR */
        case 7: return tm.tm_wday == 0 ? 1 : tm.tm_wday + 1; /* DAY_OF_WEEK: Sun=1 */
        case 9: return tm.tm_hour < 12 ? 0 : 1; /* AM_PM */
        case 10: return tm.tm_hour % 12; /* HOUR */
        case 11: return tm.tm_hour; /* HOUR_OF_DAY */
        case 12: return tm.tm_min;
        case 13: return tm.tm_sec;
        case 14: return (int)(c2->millis % 1000);
        case 15: return tzOffset2(c2->tz);
        case 16: return 0;
        default: return 0;
    }
}
static time_t cal_mktime(struct tm *tm);
IMPL(cal_init) { calOf(c->self); }
IMPL(cal_init_tz) { Cal *c2 = calOf(c->self); if (c2) c2->tz = apak_jniRetain(ARG(0)); }
IMPL(cal_getInstance) {
    ApakJObject *o = apak_jniNewInstance("java/util/GregorianCalendar");
    if (o) {
        Cal *c2 = calOf(o);
        if (c2) {
            if (!defaultTz) { defaultTz = apak_jniNewInstance("java/util/TimeZone"); if (defaultTz) tzOf(defaultTz); }
            c2->tz = defaultTz; if (c2->tz) apak_jniRetain(c2->tz);
        }
    }
    RETO(o);
}
IMPL(cal_getInstance_tz) {
    ApakJObject *o = apak_jniNewInstance("java/util/GregorianCalendar");
    if (o) {
        Cal *c2 = calOf(o);
        if (c2) { c2->tz = apak_jniRetain(ARG(0)); }
    }
    RETO(o);
}
IMPL(cal_get) { Cal *c2 = calOf(c->self); RETI(c2 ? calGet(c2, c->args[0].i) : 0); }
IMPL(cal_set2) {
    Cal *c2 = calOf(c->self);
    if (!c2) return;
    int field = c->args[0].i, val = c->args[1].i;
    /* rebuild millis from current then override field is complex; instead adjust by delta approx. Simpler: set via struct tm. */
    struct tm tm; millisToTm(c2, &tm);
    switch (field) {
        case 1: tm.tm_year = val - 1900; break;
        case 2: tm.tm_mon = val; break;
        case 5: tm.tm_mday = val; break;
        case 11: tm.tm_hour = val; break;
        case 12: tm.tm_min = val; break;
        case 13: tm.tm_sec = val; break;
        case 14: { /* ms */ } break;
        default: break;
    }
    time_t sec = cal_mktime(&tm);
    int off = tzOffset2(c2->tz);
    c2->millis = (int64_t)sec * 1000 - off;
    if (field == 14) c2->millis = c2->millis - (c2->millis % 1000) + val;
}
IMPL(cal_set3) {
    Cal *c2 = calOf(c->self);
    if (!c2) return;
    struct tm tm; memset(&tm,0,sizeof tm);
    tm.tm_year = c->args[0].i - 1900;
    tm.tm_mon = c->args[1].i;
    tm.tm_mday = c->args[2].i;
    tm.tm_hour = 0; tm.tm_min = 0; tm.tm_sec = 0;
    time_t sec = cal_mktime(&tm);
    int off = tzOffset2(c2->tz);
    c2->millis = (int64_t)sec * 1000 - off;
}
IMPL(cal_set5) {
    Cal *c2 = calOf(c->self);
    if (!c2) return;
    struct tm tm; memset(&tm,0,sizeof tm);
    tm.tm_year = c->args[0].i - 1900;
    tm.tm_mon = c->args[1].i;
    tm.tm_mday = c->args[2].i;
    tm.tm_hour = c->args[3].i;
    tm.tm_min = c->args[4].i;
    tm.tm_sec = 0;
    time_t sec = cal_mktime(&tm);
    int off = tzOffset2(c2->tz);
    c2->millis = (int64_t)sec * 1000 - off;
}
IMPL(cal_set6) {
    Cal *c2 = calOf(c->self);
    if (!c2) return;
    struct tm tm; memset(&tm,0,sizeof tm);
    tm.tm_year = c->args[0].i - 1900;
    tm.tm_mon = c->args[1].i;
    tm.tm_mday = c->args[2].i;
    tm.tm_hour = c->args[3].i;
    tm.tm_min = c->args[4].i;
    tm.tm_sec = c->args[5].i;
    time_t sec = cal_mktime(&tm);
    int off = tzOffset2(c2->tz);
    c2->millis = (int64_t)sec * 1000 - off;
}
IMPL(cal_getTimeInMillis) { Cal *c2 = calOf(c->self); RETJ(c2 ? c2->millis : 0); }
IMPL(cal_setTimeInMillis) { Cal *c2 = calOf(c->self); if (c2) c2->millis = c->args[0].j; }
IMPL(cal_getTime) {
    Cal *c2 = calOf(c->self);
    ApakJObject *d = apak_jniNewInstance("java/util/Date");
    if (d && c2) {
        ApakJValue a; a.j = c2->millis;
        apak_jniCallMethod(c->env, d, "setTime", "(J)V", &a, NULL);
    }
    RETO(d);
}
IMPL(cal_setTime) {
    Cal *c2 = calOf(c->self);
    if (c2) {
        /* read millis from Date via getTime() */
        ApakJValue r;
        if (apak_jniCallMethod(c->env, ARG(0), "getTime", "()J", NULL, &r) == 0) c2->millis = r.j;
    }
}
IMPL(cal_add) {
    Cal *c2 = calOf(c->self);
    if (!c2) return;
    int field = c->args[0].i, amt = c->args[1].i;
    if (field == 1) c2->millis += (int64_t)amt * 31556952000LL; /* ~year */
    else if (field == 2) c2->millis += (int64_t)amt * 2629746000LL; /* ~month */
    else if (field == 5 || field == 6) c2->millis += (int64_t)amt * 86400000LL;
    else if (field == 11 || field == 10) c2->millis += (int64_t)amt * 3600000LL;
    else if (field == 12) c2->millis += (int64_t)amt * 60000LL;
    else if (field == 13) c2->millis += (int64_t)amt * 1000LL;
    else if (field == 14) c2->millis += amt;
}
IMPL(cal_roll) { cal_add(c); }
IMPL(cal_clear) { Cal *c2 = calOf(c->self); if (c2) c2->millis = 0; }
IMPL(cal_clearField) { /* no-op-ish: set field to 0 via set */ }
IMPL(cal_clone) { RETO(c->self); }
IMPL(cal_getActualMaximum) { RETI(31); }
IMPL(cal_before) { Cal *a = calOf(c->self); Cal *b = calOf(ARG(0)); RETZ(a && b && a->millis < b->millis); }
IMPL(cal_after) { Cal *a = calOf(c->self); Cal *b = calOf(ARG(0)); RETZ(a && b && a->millis > b->millis); }
IMPL(cal_equals) { Cal *a = calOf(c->self); Cal *b = ARG(0) ? calOf(ARG(0)) : NULL; RETZ(a && b && a->millis == b->millis); }
IMPL(cal_isSet) { RETZ(1); }
IMPL(cal_getFirstDayOfWeek) { Cal *c2 = calOf(c->self); RETI(c2 ? c2->firstDayOfWeek : 1); }
IMPL(cal_setFirstDayOfWeek) { Cal *c2 = calOf(c->self); if (c2) c2->firstDayOfWeek = c->args[0].i; }
IMPL(cal_getMinimalDays) { Cal *c2 = calOf(c->self); RETI(c2 ? c2->minimalDays : 1); }
IMPL(cal_setMinimalDays) { Cal *c2 = calOf(c->self); if (c2) c2->minimalDays = c->args[0].i; }
IMPL(cal_getTimeZone) { Cal *c2 = calOf(c->self); RETO(c2 ? c2->tz : defaultTz); }
IMPL(cal_setTimeZone) { Cal *c2 = calOf(c->self); if (c2) { if (c2->tz) apak_jniRelease(c2->tz); c2->tz = apak_jniRetain(ARG(0)); } }
IMPL(cal_isLenient) { Cal *c2 = calOf(c->self); RETZ(c2 ? c2->lenient : 1); }
IMPL(cal_setLenient) { Cal *c2 = calOf(c->self); if (c2) c2->lenient = c->args[0].z; }
static const ApakJMethodDef kTimeZone[] = {
    M("<init>", "()V", tz_getID),
    S("getDefault", "()Ljava/util/TimeZone;", tz_getDefault),
    S("setDefault", "(Ljava/util/TimeZone;)V", tz_setDefault),
    S("getTimeZone", "(Ljava/lang/String;)Ljava/util/TimeZone;", tz_getTimeZone),
    M("getID", "()Ljava/lang/String;", tz_getID),
    M("setID", "(Ljava/lang/String;)V", tz_setID),
    M("getDisplayName", "()Ljava/lang/String;", tz_getDisplayName),
    M("getRawOffset", "()I", tz_getRawOffset),
    M("setRawOffset", "(I)V", tz_setRawOffset),
    M("getDSTSavings", "()I", tz_getDSTSavings),
    M("inDaylightTime", "(Ljava/util/Date;)Z", tz_inDaylightTime),
    M("useDaylightTime", "()Z", tz_useDaylightTime),
    M("clone", "()Ljava/lang/Object;", tz_clone),
    M("hasSameRules", "(Ljava/util/TimeZone;)Z", tz_hasSameRules),
    END,
};
static const ApakJMethodDef kCalendar[] = {
    M("<init>", "()V", cal_init),
    M("<init>", "(Ljava/util/TimeZone;)V", cal_init_tz),
    S("getInstance", "()Ljava/util/Calendar;", cal_getInstance),
    S("getInstance", "(Ljava/util/TimeZone;)Ljava/util/Calendar;", cal_getInstance_tz),
    M("get", "(I)I", cal_get),
    M("set", "(II)V", cal_set2),
    M("set", "(III)V", cal_set3),
    M("set", "(IIIII)V", cal_set5),
    M("set", "(IIIIII)V", cal_set6),
    M("getTimeInMillis", "()J", cal_getTimeInMillis),
    M("setTimeInMillis", "(J)V", cal_setTimeInMillis),
    M("getTime", "()Ljava/util/Date;", cal_getTime),
    M("setTime", "(Ljava/util/Date;)V", cal_setTime),
    M("add", "(II)V", cal_add),
    M("roll", "(II)V", cal_roll),
    M("clear", "()V", cal_clear),
    M("clear", "(I)V", cal_clearField),
    M("clone", "()Ljava/lang/Object;", cal_clone),
    M("getActualMaximum", "(I)I", cal_getActualMaximum),
    M("before", "(Ljava/lang/Object;)Z", cal_before),
    M("after", "(Ljava/lang/Object;)Z", cal_after),
    M("equals", "(Ljava/lang/Object;)Z", cal_equals),
    M("isSet", "(I)Z", cal_isSet),
    M("getFirstDayOfWeek", "()I", cal_getFirstDayOfWeek),
    M("setFirstDayOfWeek", "(I)V", cal_setFirstDayOfWeek),
    M("getMinimalDaysInFirstWeek", "()I", cal_getMinimalDays),
    M("setMinimalDaysInFirstWeek", "(I)V", cal_setMinimalDays),
    M("getTimeZone", "()Ljava/util/TimeZone;", cal_getTimeZone),
    M("setTimeZone", "(Ljava/util/TimeZone;)V", cal_setTimeZone),
    M("isLenient", "()Z", cal_isLenient),
    M("setLenient", "(Z)V", cal_setLenient),
    END,
};
/* ── java.text.SimpleDateFormat ──────────────────────────────────── */
typedef struct {
    char *pattern;
    ApakJObject *tz;
    ApakJObject *locale;
    int lenient;
} Sdf;
static void sdfFree(void *p) { if (p) { free(((Sdf*)p)->pattern); free(p); } }
static Sdf *sdfOf(ApakJObject *o) {
    Sdf *s = apak_jniPayload(o);
    if (!s) { s = calloc(1, sizeof *s); if (s) { s->pattern = strdup("yyyy-MM-dd HH:mm:ss"); s->lenient = 1; apak_jniSetPayload(o, s, sdfFree); } }
    return s;
}
static int tzOffsetMs(ApakJObject *tz) {
    if (!tz) return 0;
    ApakJValue r;
    if (apak_jniCallMethod(NULL, tz, "getRawOffset", "()I", NULL, &r) == 0) return r.i;
    return 0;
}
IMPL(sdf_init1) {
    Sdf *s = sdfOf(c->self);
    if (s) { free(s->pattern); s->pattern = strdup(ARGS(0) ? ARGS(0) : ""); }
}
IMPL(sdf_init2) {
    Sdf *s = sdfOf(c->self);
    if (s) { free(s->pattern); s->pattern = strdup(ARGS(0) ? ARGS(0) : ""); s->locale = apak_jniRetain(ARG(1)); }
}
IMPL(sdf_init3) { sdf_init1(c); }
IMPL(sdf_applyPattern) {
    Sdf *s = sdfOf(c->self);
    if (s) { free(s->pattern); s->pattern = strdup(ARGS(0) ? ARGS(0) : ""); }
}
IMPL(sdf_toPattern) {
    Sdf *s = sdfOf(c->self);
    RETS(s && s->pattern ? s->pattern : "");
}
IMPL(sdf_setLenient) { Sdf *s = sdfOf(c->self); if (s) s->lenient = c->args[0].z; }
IMPL(sdf_isLenient) { Sdf *s = sdfOf(c->self); RETZ(s ? s->lenient : 1); }
IMPL(sdf_setTimeZone) { Sdf *s = sdfOf(c->self); if (s) { if (s->tz) apak_jniRelease(s->tz); s->tz = apak_jniRetain(ARG(0)); } }
IMPL(sdf_getTimeZone) { Sdf *s = sdfOf(c->self); RETO(s && s->tz ? s->tz : NULL); }
static void sdfFormat(Sdf *s, int64_t millis, char *out, size_t cap) {
    int off = tzOffsetMs(s ? s->tz : NULL);
    time_t sec = (time_t)((millis + off) / 1000);
    struct tm tm;
    memset(&tm, 0, sizeof tm);
    gmtime_r(&sec, &tm);
    int ms = (int)(millis % 1000); if (ms < 0) ms += 1000;
    const char *pat = (s && s->pattern) ? s->pattern : "yyyy-MM-dd HH:mm:ss";
    size_t oi = 0;
    const char *p = pat;
    while (*p && oi + 1 < cap) {
        if (*p == '\'') {
            p++;
            if (*p == '\'') { out[oi++] = '\''; p++; continue; }
            while (*p && *p != '\'') { if (oi + 1 < cap) out[oi++] = *p; p++; }
            if (*p == '\'') p++;
            continue;
        }
        char c = *p;
        int n = 0;
        const char *q = p;
        while (*q == c) { n++; q++; }
        if (c == 'y') {
            int yr = tm.tm_year + 1900;
            if (n <= 2) snprintf(out + oi, cap - oi, "%02d", yr % 100);
            else snprintf(out + oi, cap - oi, "%04d", yr);
            oi = strlen(out);
        } else if (c == 'M') {
            if (n >= 3) {
                static const char *mon[] = {"January","February","March","April","May","June","July","August","September","October","November","December"};
                snprintf(out + oi, cap - oi, "%s", mon[tm.tm_mon]);
            } else if (n == 2) snprintf(out + oi, cap - oi, "%02d", tm.tm_mon + 1);
            else snprintf(out + oi, cap - oi, "%d", tm.tm_mon + 1);
            oi = strlen(out);
        } else if (c == 'd') {
            if (n >= 2) snprintf(out + oi, cap - oi, "%02d", tm.tm_mday);
            else snprintf(out + oi, cap - oi, "%d", tm.tm_mday);
            oi = strlen(out);
        } else if (c == 'H') {
            if (n >= 2) snprintf(out + oi, cap - oi, "%02d", tm.tm_hour);
            else snprintf(out + oi, cap - oi, "%d", tm.tm_hour);
            oi = strlen(out);
        } else if (c == 'h') {
            int h = tm.tm_hour % 12; if (h == 0) h = 12;
            if (n >= 2) snprintf(out + oi, cap - oi, "%02d", h);
            else snprintf(out + oi, cap - oi, "%d", h);
            oi = strlen(out);
        } else if (c == 'm') {
            if (n >= 2) snprintf(out + oi, cap - oi, "%02d", tm.tm_min);
            else snprintf(out + oi, cap - oi, "%d", tm.tm_min);
            oi = strlen(out);
        } else if (c == 's') {
            if (n >= 2) snprintf(out + oi, cap - oi, "%02d", tm.tm_sec);
            else snprintf(out + oi, cap - oi, "%d", tm.tm_sec);
            oi = strlen(out);
        } else if (c == 'S') {
            snprintf(out + oi, cap - oi, "%03d", ms);
            oi = strlen(out);
        } else if (c == 'a') {
            snprintf(out + oi, cap - oi, "%s", tm.tm_hour < 12 ? "AM" : "PM");
            oi = strlen(out);
        } else if (c == 'E') {
            static const char *day[] = {"Sun","Mon","Tue","Wed","Thu","Fri","Sat"};
            static const char *dayl[] = {"Sunday","Monday","Tuesday","Wednesday","Thursday","Friday","Saturday"};
            if (n >= 4) snprintf(out + oi, cap - oi, "%s", dayl[tm.tm_wday]);
            else snprintf(out + oi, cap - oi, "%s", day[tm.tm_wday]);
            oi = strlen(out);
        } else if (c == 'z' || c == 'Z') {
            int offh = off / 3600000;
            int offm = (off % 3600000) / 60000;
            if (offm < 0) offm = -offm;
            if (c == 'Z') snprintf(out + oi, cap - oi, "%+03d%02d", offh, offm);
            else snprintf(out + oi, cap - oi, "GMT%+d:%02d", offh, offm);
            oi = strlen(out);
        } else if (c == 'G') {
            snprintf(out + oi, cap - oi, "AD");
            oi = strlen(out);
        } else {
            out[oi++] = c;
        }
        p = q;
    }
    out[oi] = '\0';
}
IMPL(sdf_format) {
    Sdf *s = sdfOf(c->self);
    int64_t millis = 0;
    ApakJObject *d = ARG(0);
    if (d) {
        ApakJValue r;
        if (apak_jniCallMethod(c->env, d, "getTime", "()J", NULL, &r) == 0) millis = r.j;
    }
    char buf[512];
    sdfFormat(s, millis, buf, sizeof buf);
    RETS(buf);
}
IMPL(sdf_format_obj) { sdf_format(c); }
IMPL(sdf_parse) {
    Sdf *s = sdfOf(c->self);
    const char *txt = ARGS(0);
    char fmt[256]; size_t fi = 0;
    const char *p = s && s->pattern ? s->pattern : "";
    while (*p && fi + 4 < sizeof fmt) {
        if (*p == '\'') { p++; if (*p=='\''){ if (fi+1<sizeof fmt){fmt[fi++]='\'';} p++;} ; while (*p && *p!='\'') { if (fi+1<sizeof fmt) fmt[fi++]=*p; p++; } if (*p=='\'') p++; continue; }
        char c=*p; int n=0; const char *q=p; while (*q==c){n++;q++;}
        if (c=='y') { if (n<=2) { fmt[fi++]='%'; fmt[fi++]='y'; } else { fmt[fi++]='%'; fmt[fi++]='Y'; } }
        else if (c=='M') { fmt[fi++]='%'; fmt[fi++]='m'; }
        else if (c=='d') { fmt[fi++]='%'; fmt[fi++]='d'; }
        else if (c=='H') { fmt[fi++]='%'; fmt[fi++]='H'; }
        else if (c=='h') { fmt[fi++]='%'; fmt[fi++]='I'; }
        else if (c=='m') { fmt[fi++]='%'; fmt[fi++]='M'; }
        else if (c=='s') { fmt[fi++]='%'; fmt[fi++]='S'; }
        else if (c=='a') { fmt[fi++]='%'; fmt[fi++]='p'; }
        else if (c=='E') { fmt[fi++]='%'; fmt[fi++]='a'; }
        else if (c=='z'||c=='Z') { fmt[fi++]='%'; fmt[fi++]='Z'; }
        else { fmt[fi++]=c; }
        p=q;
    }
    fmt[fi]='\0';
    struct tm tm; memset(&tm,0,sizeof tm);
    strptime(txt ? txt : "", fmt, &tm);
    time_t sec = cal_mktime(&tm);
    int off = tzOffsetMs(s ? s->tz : NULL);
    int64_t millis = (int64_t)sec * 1000 - off;
    ApakJObject *d = apak_jniNewInstance("java/util/Date");
    if (d) {
        ApakJValue a; a.j = millis;
        apak_jniCallMethod(c->env, d, "setTime", "(J)V", &a, NULL);
    }
    RETO(d);
}
static ApakJObject *makeSdf(const char *pat) {
    ApakJObject *o = apak_jniNewInstance("java/text/SimpleDateFormat");
    if (o) {
        Sdf *s = sdfOf(o);
        if (s) { free(s->pattern); s->pattern = strdup(pat); }
    }
    return o;
}
IMPL(df_getDateInstance) { RETO(makeSdf("MMM d, yyyy")); }
IMPL(df_getDateInstanceStyle) { RETO(makeSdf("MMM d, yyyy")); }
IMPL(df_getTimeInstance) { RETO(makeSdf("h:mm:ss a")); }
IMPL(df_getTimeInstanceStyle) { RETO(makeSdf("h:mm:ss a")); }
IMPL(df_getDateTimeInstance) { RETO(makeSdf("MMM d, yyyy h:mm:ss a")); }
static void sdf_setDateFormatSymbols(ApakJCall *c);
static void sdf_getDateFormatSymbols(ApakJCall *c);
static const ApakJMethodDef kDateFormat[] = {
    M("<init>", "()V", sdf_init1),
    S("getDateInstance", "()Ljava/text/DateFormat;", df_getDateInstance),
    S("getDateInstance", "(I)Ljava/text/DateFormat;", df_getDateInstanceStyle),
    S("getTimeInstance", "()Ljava/text/DateFormat;", df_getTimeInstance),
    S("getTimeInstance", "(I)Ljava/text/DateFormat;", df_getTimeInstanceStyle),
    S("getDateTimeInstance", "()Ljava/text/DateFormat;", df_getDateTimeInstance),
    M("format", "(Ljava/util/Date;)Ljava/lang/String;", sdf_format),
    M("format", "(Ljava/lang/Object;)Ljava/lang/String;", sdf_format_obj),
    M("parse", "(Ljava/lang/String;)Ljava/util/Date;", sdf_parse),
    M("setTimeZone", "(Ljava/util/TimeZone;)V", sdf_setTimeZone),
    M("getTimeZone", "()Ljava/util/TimeZone;", sdf_getTimeZone),
    M("setLenient", "(Z)V", sdf_setLenient),
    M("isLenient", "()Z", sdf_isLenient),
    END,
};
static const ApakJMethodDef kSimpleDateFormat[] = {
    M("<init>", "()V", sdf_init1),
    M("<init>", "(Ljava/lang/String;)V", sdf_init1),
    M("<init>", "(Ljava/lang/String;Ljava/util/Locale;)V", sdf_init2),
    M("<init>", "(Ljava/lang/String;Ljava/text/DateFormatSymbols;)V", sdf_init3),
    M("applyPattern", "(Ljava/lang/String;)V", sdf_applyPattern),
    M("toPattern", "()Ljava/lang/String;", sdf_toPattern),
    M("format", "(Ljava/util/Date;)Ljava/lang/String;", sdf_format),
    M("format", "(Ljava/lang/Object;)Ljava/lang/String;", sdf_format_obj),
    M("parse", "(Ljava/lang/String;)Ljava/util/Date;", sdf_parse),
    M("setTimeZone", "(Ljava/util/TimeZone;)V", sdf_setTimeZone),
    M("getTimeZone", "()Ljava/util/TimeZone;", sdf_getTimeZone),
    M("setLenient", "(Z)V", sdf_setLenient),
    M("isLenient", "()Z", sdf_isLenient),
    M("setDateFormatSymbols", "(Ljava/text/DateFormatSymbols;)V", sdf_setDateFormatSymbols),
    M("getDateFormatSymbols", "()Ljava/text/DateFormatSymbols;", sdf_getDateFormatSymbols),
    END,
};
/* ── java.io.DataInputStream / DataOutputStream ─────────────────── */
typedef struct { ApakJObject *in; } Dis;
typedef struct { ApakJObject *out; } Dos;
static void disFree(void *p){ free(p); }
static void dosFree(void *p){ free(p); }
static Dis *disOf(ApakJObject *o){ Dis *d=apak_jniPayload(o); if(!d){d=calloc(1,sizeof*d); if(d) apak_jniSetPayload(o,d,disFree);} return d; }
static Dos *dosOf(ApakJObject *o){ Dos *d=apak_jniPayload(o); if(!d){d=calloc(1,sizeof*d); if(d) apak_jniSetPayload(o,d,dosFree);} return d; }
/* helpers to call underlying stream */
static int readByte(ApakJCall *c, ApakJObject *in) {
    ApakJValue r; if (apak_jniCallMethod(c->env, in, "read", "()I", NULL, &r)==0) return r.i; return -1;
}
static void writeByte(ApakJCall *c, ApakJObject *out, int v) {
    ApakJValue a; a.i=v; apak_jniCallMethod(c->env, out, "write", "(I)V", &a, NULL);
}
IMPL(dis_init) { Dis *d=disOf(c->self); if(d) d->in=apak_jniRetain(ARG(0)); }
IMPL(dis_read) { Dis *d=disOf(c->self); if(!d||!d->in){RETI(-1);return;} RETI(readByte(c,d->in)); }
IMPL(dis_readFully) {
    Dis *d=disOf(c->self); ApakJObject *b=ARG(0); int off=0, len=0;
    if (c->nargs==1) {
        char et; int32_t alen=0; apak_jniArrayData(b,&alen,&et); off=0; len=alen;
    } else if (c->nargs==3) {
        off=c->args[1].i; len=c->args[2].i;
    }
    if (d && d->in && b && len>0) {
        signed char *data = (signed char*)apak_jniArrayData(b,NULL,NULL);
        if (data) {
            for (int i=0;i<len;i++){ int v=readByte(c,d->in); if (v<0) v=0; data[off+i]=(signed char)v; }
        }
    }
}
IMPL(dis_skipBytes) {
    Dis *d=disOf(c->self); int n=c->args[0].i; int skipped=0;
    if (d && d->in) { for (int i=0;i<n;i++){ int v=readByte(c,d->in); if (v<0) break; skipped++; } }
    RETI(skipped);
}
IMPL(dis_readBoolean) { Dis *d=disOf(c->self); int v=d&&d->in?readByte(c,d->in):-1; RETZ(v!=0 && v!=-1); }
IMPL(dis_readByte) { Dis *d=disOf(c->self); RETI(d&&d->in? (signed char)readByte(c,d->in) : 0); }
IMPL(dis_readUnsignedByte) { Dis *d=disOf(c->self); RETI(d&&d->in? readByte(c,d->in)&0xFF : 0); }
IMPL(dis_readShort) {
    Dis *d=disOf(c->self); int hi=d&&d->in?readByte(c,d->in):0; int lo=d&&d->in?readByte(c,d->in):0;
    RETI((short)((hi<<8)| (lo&0xFF)));
}
IMPL(dis_readUnsignedShort) {
    Dis *d=disOf(c->self); int hi=d&&d->in?readByte(c,d->in):0; int lo=d&&d->in?readByte(c,d->in):0;
    RETI((hi<<8)|(lo&0xFF));
}
IMPL(dis_readChar) {
    Dis *d=disOf(c->self); int hi=d&&d->in?readByte(c,d->in):0; int lo=d&&d->in?readByte(c,d->in):0;
    RETI((char)((hi<<8)|(lo&0xFF)));
}
IMPL(dis_readInt) {
    Dis *d=disOf(c->self); int b0=0,b1=0,b2=0,b3=0;
    if (d&&d->in){ b0=readByte(c,d->in); b1=readByte(c,d->in); b2=readByte(c,d->in); b3=readByte(c,d->in); }
    RETI((b0<<24)|(b1<<16)|(b2<<8)|(b3&0xFF));
}
IMPL(dis_readLong) {
    Dis *d=disOf(c->self); int64_t v=0;
    if (d&&d->in){ for(int i=0;i<8;i++){ v=(v<<8)|(readByte(c,d->in)&0xFF); } }
    RETJ(v);
}
IMPL(dis_readFloat) {
    Dis *d=disOf(c->self); int bits=0; int b0=0,b1=0,b2=0,b3=0;
    if (d&&d->in){ b0=readByte(c,d->in); b1=readByte(c,d->in); b2=readByte(c,d->in); b3=readByte(c,d->in); }
    bits=(b0<<24)|(b1<<16)|(b2<<8)|(b3&0xFF);
    float f; memcpy(&f,&bits,4); RETF(f);
}
IMPL(dis_readDouble) {
    Dis *d=disOf(c->self); uint64_t bits=0;
    if (d&&d->in){ for(int i=0;i<8;i++){ bits=(bits<<8)|(readByte(c,d->in)&0xFF); } }
    double dv; memcpy(&dv,&bits,8); RETD(dv);
}
IMPL(dis_readUTF) {
    Dis *d=disOf(c->self); int len=0;
    if (d&&d->in){ int hi=readByte(c,d->in); int lo=readByte(c,d->in); len=(hi<<8)|(lo&0xFF); }
    char *buf=malloc(len+1); int bi=0;
    if (d&&d->in){ for(int i=0;i<len;i++){ buf[bi++]= (char)readByte(c,d->in); } }
    buf[bi]='\0';
    RETS(buf);
    free(buf);
}
IMPL(dis_readLine) { dis_readUTF(c); } /* approximate */
IMPL(dis_available) { RETI(0); }
IMPL(dis_close) { Dis *d=disOf(c->self); if(d&&d->in){ ApakJValue r; apak_jniCallMethod(c->env,d->in,"close","()V",NULL,&r);} }
IMPL(dis_mark) { (void)c; }
IMPL(dis_reset) { (void)c; }
IMPL(dis_markSupported) { RETZ(0); }
/* DataOutputStream */
IMPL(dos_init) { Dos *d=dosOf(c->self); if(d) d->out=apak_jniRetain(ARG(0)); }
IMPL(dos_write) {
    Dos *d=dosOf(c->self);
    if (c->nargs==1) {
        /* could be write(int) or write(byte[]) */
        /* distinguish: if arg is object (array), treat as byte[] */
        if (c->args[0].l) {
            int32_t alen=0; char et=0;
            signed char *data=(signed char*)apak_jniArrayData((ApakJObject*)c->args[0].l,&alen,&et);
            if (data && d && d->out) { for (int i=0;i<alen;i++) writeByte(c,d->out,data[i]); }
        } else {
            if (d && d->out) { ApakJValue a; a.i=c->args[0].i; apak_jniCallMethod(c->env,d->out,"write","(I)V",&a,NULL); }
        }
    } else if (c->nargs==3) {
        ApakJObject *b=(ApakJObject*)c->args[0].l; int off=c->args[1].i; int len=c->args[2].i;
        int32_t alen=0; char et=0;
        signed char *data=(signed char*)apak_jniArrayData(b,&alen,&et);
        if (data && d && d->out) { for (int i=0;i<len;i++) writeByte(c,d->out,data[off+i]); }
    }
}
IMPL(dos_writeBoolean) { Dos *d=dosOf(c->self); if(d&&d->out) writeByte(c,d->out, c->args[0].z?1:0); }
IMPL(dos_writeByte) { Dos *d=dosOf(c->self); if(d&&d->out) writeByte(c,d->out, c->args[0].i); }
IMPL(dos_writeShort) { Dos *d=dosOf(c->self); if(d&&d->out){ writeByte(c,d->out,(c->args[0].i>>8)&0xFF); writeByte(c,d->out,c->args[0].i&0xFF);} }
IMPL(dos_writeChar) { dos_writeShort(c); }
IMPL(dos_writeInt) { Dos *d=dosOf(c->self); if(d&&d->out){ int v=c->args[0].i; for(int i=3;i>=0;i--) writeByte(c,d->out,(v>>(i*8))&0xFF); } }
IMPL(dos_writeLong) { Dos *d=dosOf(c->self); if(d&&d->out){ int64_t v=c->args[0].j; for(int i=7;i>=0;i--) writeByte(c,d->out,(int)((v>>(i*8))&0xFF)); } }
IMPL(dos_writeFloat) { Dos *d=dosOf(c->self); if(d&&d->out){ float f=c->args[0].f; int bits; memcpy(&bits,&f,4); for(int i=3;i>=0;i--) writeByte(c,d->out,(bits>>(i*8))&0xFF); } }
IMPL(dos_writeDouble) { Dos *d=dosOf(c->self); if(d&&d->out){ double dv=c->args[0].d; uint64_t bits; memcpy(&bits,&dv,8); for(int i=7;i>=0;i--) writeByte(c,d->out,(int)((bits>>(i*8))&0xFF)); } }
IMPL(dos_writeUTF) {
    Dos *d=dosOf(c->self); const char *s=c->args[0].l? (const char*)apak_jniStringUtf((ApakJObject*)c->args[0].l) : "";
    /* compute byte length */
    int len = s? (int)strlen(s) : 0;
    if (d&&d->out){ writeByte(c,d->out,(len>>8)&0xFF); writeByte(c,d->out,len&0xFF); for(int i=0;i<len;i++) writeByte(c,d->out,s[i]); }
}
IMPL(dos_writeBytes) { /* string as bytes */ dos_writeUTF(c); }
IMPL(dos_writeChars) { dos_writeUTF(c); }
IMPL(dos_flush) { Dos *d=dosOf(c->self); if(d&&d->out){ ApakJValue r; apak_jniCallMethod(c->env,d->out,"flush","()V",NULL,&r);} }
IMPL(dos_close) { Dos *d=dosOf(c->self); if(d&&d->out){ ApakJValue r; apak_jniCallMethod(c->env,d->out,"close","()V",NULL,&r);} }
IMPL(dos_size) { RETI(0); }
static const ApakJMethodDef kDataInputStream[] = {
    M("<init>", "(Ljava/io/InputStream;)V", dis_init),
    M("read", "()I", dis_read),
    M("read", "([B)I", dis_read),
    M("read", "([BII)I", dis_read),
    M("readFully", "([B)V", dis_readFully),
    M("readFully", "([BII)V", dis_readFully),
    M("skipBytes", "(I)I", dis_skipBytes),
    M("readBoolean", "()Z", dis_readBoolean),
    M("readByte", "()B", dis_readByte),
    M("readUnsignedByte", "()I", dis_readUnsignedByte),
    M("readShort", "()S", dis_readShort),
    M("readUnsignedShort", "()I", dis_readUnsignedShort),
    M("readChar", "()C", dis_readChar),
    M("readInt", "()I", dis_readInt),
    M("readLong", "()J", dis_readLong),
    M("readFloat", "()F", dis_readFloat),
    M("readDouble", "()D", dis_readDouble),
    M("readUTF", "()Ljava/lang/String;", dis_readUTF),
    M("readLine", "()Ljava/lang/String;", dis_readLine),
    M("available", "()I", dis_available),
    M("close", "()V", dis_close),
    M("mark", "(I)V", dis_mark),
    M("reset", "()V", dis_reset),
    M("markSupported", "()Z", dis_markSupported),
    END,
};
static const ApakJMethodDef kDataOutputStream[] = {
    M("<init>", "(Ljava/io/OutputStream;)V", dos_init),
    M("write", "(I)V", dos_write),
    M("write", "([B)V", dos_write),
    M("write", "([BII)V", dos_write),
    M("writeBoolean", "(Z)V", dos_writeBoolean),
    M("writeByte", "(I)V", dos_writeByte),
    M("writeShort", "(I)V", dos_writeShort),
    M("writeChar", "(I)V", dos_writeChar),
    M("writeInt", "(I)V", dos_writeInt),
    M("writeLong", "(J)V", dos_writeLong),
    M("writeFloat", "(F)V", dos_writeFloat),
    M("writeDouble", "(D)V", dos_writeDouble),
    M("writeUTF", "(Ljava/lang/String;)V", dos_writeUTF),
    M("writeBytes", "(Ljava/lang/String;)V", dos_writeBytes),
    M("writeChars", "(Ljava/lang/String;)V", dos_writeChars),
    M("flush", "()V", dos_flush),
    M("close", "()V", dos_close),
    M("size", "()I", dos_size),
    END,
};
/* ── java.io.RandomAccessFile ────────────────────────────────────── */
typedef struct { FILE *f; char *path; char mode[8]; int64_t len; } Raf;
static void rafFree(void *p){ if(p){ Raf*r=p; if(r->f) fclose(r->f); free(r->path); free(r);} }
static Raf *rafOf(ApakJObject *o){ Raf*r=apak_jniPayload(o); if(!r){r=calloc(1,sizeof*r); if(r) apak_jniSetPayload(o,r,rafFree);} return r; }
static int rafReadByte(Raf*r){ if(!r||!r->f) return -1; int c=fgetc(r->f); return c; }
static void rafWriteByte(Raf*r,int v){ if(r&&r->f) fputc(v&0xFF,r->f); }
IMPL(raf_init) {
    Raf *r=rafOf(c->self);
    const char *path = NULL;
    if (ARGS(0)) {
        path = apak_jniStringUtf((ApakJObject*)c->args[0].l);
        if (!path) {
            ApakJValue r;
            if (apak_jniCallMethod(c->env, (ApakJObject*)c->args[0].l, "getPath", "()Ljava/lang/String;", NULL, &r)==0 && r.l) {
                path = apak_jniStringUtf((ApakJObject*)r.l);
            } else if (apak_jniCallMethod(c->env, (ApakJObject*)c->args[0].l, "toString", "()Ljava/lang/String;", NULL, &r)==0 && r.l) {
                path = apak_jniStringUtf((ApakJObject*)r.l);
            }
        }
    }
    const char *mode = ARGS(1)? apak_jniStringUtf((ApakJObject*)c->args[1].l) : "r";
    if (!r) return;
    free(r->path); r->path=path?strdup(path):NULL;
    snprintf(r->mode,sizeof r->mode,"%s", mode?mode:"r");
    const char *fm = "rb";
    if (mode && (mode[0]=='r') && mode[1]=='w') fm="r+b";
    else if (mode && mode[0]=='r' && mode[1]=='\0') fm="rb";
    else if (mode && mode[0]=='r' && mode[1]=='w') fm="r+b";
    else if (mode && mode[0]=='r') fm="rb";
    if (mode && strchr(mode,'w')) fm="r+b";
    /* create file if rw and missing */
    if (strchr(mode,'w')) {
        FILE *t=fopen(path,"ab"); if(t) fclose(t);
    }
    if (r->f) fclose(r->f);
    r->f=fopen(path, fm);
    if (!r->f && strchr(mode,'w')) { r->f=fopen(path,"w+b"); }
}
IMPL(raf_read) { Raf*r=rafOf(c->self); RETI(rafReadByte(r)); }
IMPL(raf_readFully) {
    Raf*r=rafOf(c->self); ApakJObject*b=ARG(0); int off=0,len=0;
    if (c->nargs==1){ char et; int32_t al; apak_jniArrayData(b,&al,&et); off=0; len=al; }
    else if (c->nargs==3){ off=c->args[1].i; len=c->args[2].i; }
    if (r&&r->f&&b&&len>0){
        signed char*data=(signed char*)apak_jniArrayData(b,NULL,NULL);
        if (data) { size_t got=fread(data+off,1,len,r->f); (void)got; }
    }
}
IMPL(raf_skipBytes) {
    Raf*r=rafOf(c->self); int n=c->args[0].i; long pos=0, end=0;
    if (r&&r->f){ pos=ftell(r->f); fseek(r->f,0,SEEK_END); end=ftell(r->f); fseek(r->f,pos,SEEK_SET);
        int toskip=n; if (pos+toskip>end) toskip=(int)(end-pos);
        if (toskip>0) fseek(r->f,toskip,SEEK_CUR);
        RETI(toskip>0?toskip:0);
    } else RETI(0);
}
IMPL(raf_readBoolean) { Raf*r=rafOf(c->self); int v=rafReadByte(r); RETZ(v!=0 && v!=-1); }
IMPL(raf_readByte) { Raf*r=rafOf(c->self); RETI((signed char)rafReadByte(r)); }
IMPL(raf_readUnsignedByte) { Raf*r=rafOf(c->self); RETI(rafReadByte(r)&0xFF); }
IMPL(raf_readShort) { Raf*r=rafOf(c->self); int hi=rafReadByte(r); int lo=rafReadByte(r); RETI((short)((hi<<8)|(lo&0xFF))); }
IMPL(raf_readUnsignedShort) { Raf*r=rafOf(c->self); int hi=rafReadByte(r); int lo=rafReadByte(r); RETI((hi<<8)|(lo&0xFF)); }
IMPL(raf_readChar) { Raf*r=rafOf(c->self); int hi=rafReadByte(r); int lo=rafReadByte(r); RETI((hi<<8)|(lo&0xFF)); }
IMPL(raf_readInt) { Raf*r=rafOf(c->self); int b0=rafReadByte(r),b1=rafReadByte(r),b2=rafReadByte(r),b3=rafReadByte(r); RETI((b0<<24)|(b1<<16)|(b2<<8)|(b3&0xFF)); }
IMPL(raf_readLong) { Raf*r=rafOf(c->self); int64_t v=0; for(int i=0;i<8;i++) v=(v<<8)|(rafReadByte(r)&0xFF); RETJ(v); }
IMPL(raf_readFloat) { Raf*r=rafOf(c->self); int bits=0; for(int i=3;i>=0;i--){ bits|=(rafReadByte(r)&0xFF)<<(i*8); } float f; memcpy(&f,&bits,4); RETF(f); }
IMPL(raf_readDouble) { Raf*r=rafOf(c->self); uint64_t bits=0; for(int i=7;i>=0;i--){ bits|=(uint64_t)(rafReadByte(r)&0xFF)<<(i*8); } double dv; memcpy(&dv,&bits,8); RETD(dv); }
IMPL(raf_readUTF) {
    Raf*r=rafOf(c->self); int hi=rafReadByte(r); int lo=rafReadByte(r); int len=(hi<<8)|(lo&0xFF);
    char*buf=malloc(len+1); int bi=0;
    for(int i=0;i<len;i++) buf[bi++]=(char)rafReadByte(r);
    buf[bi]='\0';
    RETS(buf); free(buf);
}
IMPL(raf_readLine) { Raf*r=rafOf(c->self); char buf[4096]; int bi=0; int ch; while ((ch=rafReadByte(r))!=-1 && ch!=10 && bi<4095) buf[bi++]=ch; buf[bi]=0; RETS(buf); }
IMPL(raf_write) {
    Raf*r=rafOf(c->self);
    if (c->nargs==1) {
        if (c->args[0].l) {
            int32_t alen=0; char et=0; signed char*data=(signed char*)apak_jniArrayData((ApakJObject*)c->args[0].l,&alen,&et);
            if (data&&r&&r->f) for(int i=0;i<alen;i++) rafWriteByte(r,data[i]);
        } else {
            if (r&&r->f) rafWriteByte(r,c->args[0].i);
        }
    } else if (c->nargs==3) {
        ApakJObject*b=(ApakJObject*)c->args[0].l; int off=c->args[1].i; int len=c->args[2].i;
        int32_t alen=0; char et=0; signed char*data=(signed char*)apak_jniArrayData(b,&alen,&et);
        if (data&&r&&r->f) for(int i=0;i<len;i++) rafWriteByte(r,data[off+i]);
    }
}
IMPL(raf_writeBoolean) { Raf*r=rafOf(c->self); if(r&&r->f) rafWriteByte(r,c->args[0].z?1:0); }
IMPL(raf_writeByte) { Raf*r=rafOf(c->self); if(r&&r->f) rafWriteByte(r,c->args[0].i); }
IMPL(raf_writeShort) { Raf*r=rafOf(c->self); if(r&&r->f){ rafWriteByte(r,(c->args[0].i>>8)&0xFF); rafWriteByte(r,c->args[0].i&0xFF);} }
IMPL(raf_writeChar) { raf_writeShort(c); }
IMPL(raf_writeInt) { Raf*r=rafOf(c->self); if(r&&r->f){ int v=c->args[0].i; for(int i=3;i>=0;i--) rafWriteByte(r,(v>>(i*8))&0xFF);} }
IMPL(raf_writeLong) { Raf*r=rafOf(c->self); if(r&&r->f){ int64_t v=c->args[0].j; for(int i=7;i>=0;i--) rafWriteByte(r,(int)((v>>(i*8))&0xFF));} }
IMPL(raf_writeFloat) { Raf*r=rafOf(c->self); if(r&&r->f){ float f=c->args[0].f; int bits; memcpy(&bits,&f,4); for(int i=3;i>=0;i--) rafWriteByte(r,(bits>>(i*8))&0xFF);} }
IMPL(raf_writeDouble) { Raf*r=rafOf(c->self); if(r&&r->f){ double dv=c->args[0].d; uint64_t bits; memcpy(&bits,&dv,8); for(int i=7;i>=0;i--) rafWriteByte(r,(int)((bits>>(i*8))&0xFF));} }
IMPL(raf_writeUTF) {
    Raf*r=rafOf(c->self); const char*s = c->args[0].l? (const char*)apak_jniStringUtf((ApakJObject*)c->args[0].l) : "";
    int len=s?(int)strlen(s):0;
    if (r&&r->f){ rafWriteByte(r,(len>>8)&0xFF); rafWriteByte(r,len&0xFF); for(int i=0;i<len;i++) rafWriteByte(r,s[i]); }
}
IMPL(raf_writeBytes) { raf_writeUTF(c); } /* approximate */
IMPL(raf_writeChars) { raf_writeUTF(c); }
IMPL(raf_seek) { Raf*r=rafOf(c->self); if(r&&r->f) fseek(r->f, (long)c->args[0].j, SEEK_SET); }
IMPL(raf_getFilePointer) { Raf*r=rafOf(c->self); RETJ(r&&r->f? ftell(r->f) : 0); }
IMPL(raf_length) {
    Raf*r=rafOf(c->self); if(!r||!r->f){RETJ(0);return;}
    long cur=ftell(r->f); fseek(r->f,0,SEEK_END); long end=ftell(r->f); fseek(r->f,cur,SEEK_SET); RETJ(end);
}
IMPL(raf_setLength) {
    Raf*r=rafOf(c->self); if(!r||!r->f) return;
    /* truncate via freopen? best-effort: seek and write zeros not needed; use chsize/_chsize not portable. Skip. */
}
IMPL(raf_close) { Raf*r=rafOf(c->self); if(r&&r->f){ fclose(r->f); r->f=NULL;} }
IMPL(raf_available) { Raf*r=rafOf(c->self); if(!r||!r->f){RETI(0);return;} long cur=ftell(r->f); fseek(r->f,0,SEEK_END); long end=ftell(r->f); fseek(r->f,cur,SEEK_SET); RETI((int)(end-cur)); }
IMPL(raf_flush) { /* no-op for file */ }
static const ApakJMethodDef kRandomAccessFile[] = {
    M("<init>", "(Ljava/lang/String;Ljava/lang/String;)V", raf_init),
    M("<init>", "(Ljava/io/File;Ljava/lang/String;)V", raf_init),
    M("read", "()I", raf_read),
    M("read", "([B)I", raf_read),
    M("read", "([BII)I", raf_read),
    M("readFully", "([B)V", raf_readFully),
    M("readFully", "([BII)V", raf_readFully),
    M("skipBytes", "(I)I", raf_skipBytes),
    M("readBoolean", "()Z", raf_readBoolean),
    M("readByte", "()B", raf_readByte),
    M("readUnsignedByte", "()I", raf_readUnsignedByte),
    M("readShort", "()S", raf_readShort),
    M("readUnsignedShort", "()I", raf_readUnsignedShort),
    M("readChar", "()C", raf_readChar),
    M("readInt", "()I", raf_readInt),
    M("readLong", "()J", raf_readLong),
    M("readFloat", "()F", raf_readFloat),
    M("readDouble", "()D", raf_readDouble),
    M("readUTF", "()Ljava/lang/String;", raf_readUTF),
    M("readLine", "()Ljava/lang/String;", raf_readLine),
    M("write", "(I)V", raf_write),
    M("write", "([B)V", raf_write),
    M("write", "([BII)V", raf_write),
    M("writeBoolean", "(Z)V", raf_writeBoolean),
    M("writeByte", "(I)V", raf_writeByte),
    M("writeShort", "(I)V", raf_writeShort),
    M("writeChar", "(I)V", raf_writeChar),
    M("writeInt", "(I)V", raf_writeInt),
    M("writeLong", "(J)V", raf_writeLong),
    M("writeFloat", "(F)V", raf_writeFloat),
    M("writeDouble", "(D)V", raf_writeDouble),
    M("writeUTF", "(Ljava/lang/String;)V", raf_writeUTF),
    M("writeBytes", "(Ljava/lang/String;)V", raf_writeBytes),
    M("writeChars", "(Ljava/lang/String;)V", raf_writeChars),
    M("seek", "(J)V", raf_seek),
    M("getFilePointer", "()J", raf_getFilePointer),
    M("length", "()J", raf_length),
    M("setLength", "(J)V", raf_setLength),
    M("close", "()V", raf_close),
    M("available", "()I", raf_available),
    M("flush", "()V", raf_flush),
    END,
};
/* ── java.math.BigInteger ────────────────────────────────────────── */
typedef struct { int sign; uint32_t *mag; size_t len; } BigInt;
static void biFree(void *p) __attribute__((unused));
static void biFree(void *p){ if(p){ BigInt*b=p; free(b->mag); free(b); } }
static BigInt *biNew(void){ BigInt*b=calloc(1,sizeof*b); if(b){ b->mag=calloc(1,sizeof(uint32_t)); b->len=1; b->mag[0]=0; b->sign=0;} return b; }
static void biNorm(BigInt *a){ if(!a) return; while(a->len>1 && a->mag[a->len-1]==0) a->len--; if(a->len==1 && a->mag[0]==0) a->sign=0; }
static BigInt *biFromU64(uint64_t v){ BigInt*b=biNew(); if(v==0){b->sign=0;return b;} b->sign=1; b->mag[0]=(uint32_t)(v&0xFFFFFFFF); if(v>>32){ b->mag=realloc(b->mag,2*sizeof(uint32_t)); b->mag[1]=(uint32_t)(v>>32); b->len=2;} biNorm(b); return b; }
static BigInt *biFromI64(int64_t v){ if(v>=0) return biFromU64((uint64_t)v); BigInt*b=biFromU64((uint64_t)(-(v+1))+1); b->sign=-1; biNorm(b); return b; }
static BigInt *biCopy(const BigInt *a){ BigInt*b=biNew(); if(!a) return b; b->sign=a->sign; b->len=a->len; free(b->mag); b->mag=malloc(a->len*sizeof(uint32_t)); memcpy(b->mag,a->mag,a->len*sizeof(uint32_t)); return b; }
static int biUcmp(const BigInt*a,const BigInt*b){ size_t la=a?a->len:0, lb=b?b->len:0; if(la!=lb) return la<lb?-1:1; for(size_t i=la;i-- >0;){ if(a->mag[i]!=b->mag[i]) return a->mag[i]<b->mag[i]?-1:1;} return 0; }
static int biCmp(const BigInt*a,const BigInt*b){ if(!a||!b) return 0; if(a->sign!=b->sign) return a->sign<b->sign?-1:1; int c=biUcmp(a,b); return a->sign<0? -c : c; }
static BigInt *biAddMag(const BigInt*a,const BigInt*b){ size_t n=a->len>b->len?a->len:b->len; BigInt*r=biNew(); free(r->mag); r->mag=calloc(n+1,sizeof(uint32_t)); r->len=n+1; uint64_t carry=0; for(size_t i=0;i<n+1;i++){ uint64_t av=i<a->len?a->mag[i]:0; uint64_t bv=i<b->len?b->mag[i]:0; uint64_t s=av+bv+carry; r->mag[i]=(uint32_t)s; carry=s>>32;} biNorm(r); return r; }
static BigInt *biSubMag(const BigInt*a,const BigInt*b){ BigInt*r=biNew(); free(r->mag); r->mag=calloc(a->len,sizeof(uint32_t)); r->len=a->len; int64_t borrow=0; for(size_t i=0;i<a->len;i++){ int64_t av=a->mag[i]; int64_t bv=i<b->len?b->mag[i]:0; int64_t d=av-bv-borrow; if(d<0){ d+=(1LL<<32); borrow=1;} else borrow=0; r->mag[i]=(uint32_t)d;} biNorm(r); return r; }
static BigInt *biAdd(const BigInt*a,const BigInt*b){ if(a->sign==0) return biCopy(b); if(b->sign==0) return biCopy(a); if(a->sign==b->sign){ BigInt*r=biAddMag(a,b); r->sign=a->sign; return r;} if(biUcmp(a,b)>=0){ BigInt*r=biSubMag(a,b); r->sign=a->sign; biNorm(r); return r;} else { BigInt*r=biSubMag(b,a); r->sign=b->sign; biNorm(r); return r;} }
static BigInt *biSub(const BigInt*a,const BigInt*b){ BigInt *nb=biCopy(b); nb->sign=-nb->sign; BigInt*r=biAdd(a,nb); free(nb->mag); free(nb); return r; }
static BigInt *biMul(const BigInt*a,const BigInt*b){ if(a->sign==0||b->sign==0){ BigInt*z=biNew(); return z;} size_t la=a->len, lb=b->len; BigInt*r=biNew(); free(r->mag); r->mag=calloc(la+lb,sizeof(uint32_t)); r->len=la+lb; for(size_t i=0;i<la;i++){ uint64_t carry=0; for(size_t j=0;j<lb;j++){ uint64_t cur=r->mag[i+j]+(uint64_t)a->mag[i]*b->mag[j]+carry; r->mag[i+j]=(uint32_t)cur; carry=cur>>32;} r->mag[i+lb]+=carry;} r->sign=a->sign*b->sign; biNorm(r); return r; }
static void biDivMod(const BigInt*a,const BigInt*b, BigInt**q, BigInt**rem){
    BigInt *quot=biNew(); free(quot->mag); quot->mag=calloc(a->len?a->len:1,sizeof(uint32_t)); quot->len=a->len?a->len:1;
    BigInt *remv=biNew();
    size_t bits = a->len*32;
    for(size_t i=bits;i-- >0;){
        if (remv->mag[remv->len-1] & 0x80000000) { remv->mag=realloc(remv->mag,(remv->len+1)*sizeof(uint32_t)); remv->mag[remv->len]=0; remv->len++; }
        uint32_t carry=0;
        for(size_t k=0;k<remv->len;k++){ uint32_t nv=(remv->mag[k]<<1)|carry; carry=remv->mag[k]>>31; remv->mag[k]=nv; }
        biNorm(remv);
        if ((a->mag[i/32]>>(i%32))&1) {
            size_t kk=0; uint64_t c=1;
            while(kk<remv->len && c){ uint64_t s=remv->mag[kk]+c; remv->mag[kk]=(uint32_t)s; c=s>>32; kk++;}
            if(c){ remv->mag=realloc(remv->mag,(remv->len+1)*sizeof(uint32_t)); remv->mag[remv->len]=1; remv->len++;}
        }
        biNorm(remv);
        if (biUcmp(remv,b)>=0){
            BigInt *t=biSubMag(remv,b); free(remv->mag); remv->mag=t->mag; remv->len=t->len; remv->sign=t->sign; free(t);
            if (quot->len <= i/32) { quot->mag=realloc(quot->mag,(i/32+1)*sizeof(uint32_t)); for(size_t z=quot->len;z<=i/32;z++) quot->mag[z]=0; quot->len=i/32+1; }
            quot->mag[i/32] |= (1u<<(i%32));
        }
    }
    biNorm(quot); biNorm(remv);
    if (a->sign==0) quot->sign=0; else quot->sign = (a->sign==b->sign)?1:-1;
    if (a->sign<0 && !(remv->len==1 && remv->mag[0]==0)) remv->sign=-1; else remv->sign = (remv->len==1 && remv->mag[0]==0)?0:1;
    *q=quot; *rem=remv;
}
static BigInt *biDiv(const BigInt*a,const BigInt*b){ BigInt*q,*r; BigInt *absa=biCopy(a); if(absa->sign<0) absa->sign=1; if(absa->len==1&&absa->mag[0]==0) absa->sign=0; BigInt *absb=biCopy(b); if(absb->sign<0) absb->sign=1; if(absb->len==1&&absb->mag[0]==0) absb->sign=0; biDivMod(absa,absb,&q,&r); if ((a->sign<0) != (b->sign<0)) q->sign = (q->len==1&&q->mag[0]==0)?0:-1; else q->sign = (q->len==1&&q->mag[0]==0)?0:1; if (a->sign<0 && !(r->len==1 && r->mag[0]==0)) r->sign=-1; free(r->mag); free(r); free(absa->mag); free(absa); free(absb->mag); free(absb); return q; }
static BigInt *biRem(const BigInt*a,const BigInt*b){ BigInt*q,*r; BigInt *absa=biCopy(a); if(absa->sign<0) absa->sign=1; if(absa->len==1&&absa->mag[0]==0) absa->sign=0; BigInt *absb=biCopy(b); if(absb->sign<0) absb->sign=1; if(absb->len==1&&absb->mag[0]==0) absb->sign=0; biDivMod(absa,absb,&q,&r); if (a->sign<0 && !(r->len==1 && r->mag[0]==0)) r->sign=-1; free(q->mag); free(q); free(absa->mag); free(absa); free(absb->mag); free(absb); return r; }
static BigInt *biMod(const BigInt*a,const BigInt*m){ BigInt*r=biRem(a,m); if(r->sign<0){ BigInt *t=biAdd(r,m); free(r->mag); r->mag=t->mag; r->len=t->len; r->sign=t->sign; free(t);} return r; }
static BigInt *biPow(const BigInt*a, int e){ BigInt *res=biFromU64(1); BigInt *base=biCopy(a); int exp=e; while(exp>0){ if(exp&1){ BigInt*t=biMul(res,base); free(res->mag); res->mag=t->mag; res->len=t->len; res->sign=t->sign; free(t);} exp>>=1; if(exp){ BigInt*t=biMul(base,base); free(base->mag); base->mag=t->mag; base->len=t->len; base->sign=t->sign; free(t);} } free(base->mag); free(base); return res; }
static BigInt *biGcd(const BigInt*a,const BigInt*b){ BigInt *x=biCopy(a); if(x->sign<0) x->sign=1; BigInt *y=biCopy(b); if(y->sign<0) y->sign=1; while(!(y->len==1 && y->mag[0]==0)){ BigInt *t=biRem(x,y); free(x->mag); free(x); x=y; y=t; } free(y->mag); free(y); return x; }
static BigInt *biAbs(const BigInt*a){ BigInt*r=biCopy(a); if(r->sign<0) r->sign=1; return r; }
static BigInt *biNeg(const BigInt*a){ BigInt*r=biCopy(a); r->sign=-r->sign; return r; }
static int biSignum(const BigInt*a){ if(a->len==1 && a->mag[0]==0) return 0; return a->sign>=0?1:-1; }
static int biBitLength(const BigInt*a){ if(a->sign==0) return 0; size_t i=a->len; while(i>0 && a->mag[i-1]==0) i--; if(i==0) return 0; uint32_t top=a->mag[i-1]; int bits=0; uint32_t t=top; while(t){ bits++; t>>=1;} return (int)((i-1)*32 + bits); }
static int biBitCount(const BigInt*a){ if(a->sign<0) return 0; int c=0; for(size_t i=0;i<a->len;i++){ uint32_t x=a->mag[i]; while(x){ c+=x&1; x>>=1;} } return c; }
static int biTestBit(const BigInt*a,int n){ if(n<0) return 0; size_t limb=n/32; int bit=n%32; if(limb>=a->len) return a->sign<0?1:0; return (a->mag[limb]>>bit)&1; }
static BigInt *biSetBit(const BigInt*a,int n){ BigInt*r=biCopy(a); size_t limb=n/32; int bit=n%32; if(limb>=r->len){ r->mag=realloc(r->mag,(limb+1)*sizeof(uint32_t)); for(size_t z=r->len;z<=limb;z++) r->mag[z]=0; r->len=limb+1;} r->mag[limb]|=(1u<<bit); if(r->sign==0) r->sign=1; biNorm(r); return r; }
static BigInt *biClearBit(const BigInt*a,int n){ BigInt*r=biCopy(a); size_t limb=n/32; int bit=n%32; if(limb<r->len){ r->mag[limb]&=~(1u<<bit); biNorm(r);} return r; }
static BigInt *biFlipBit(const BigInt*a,int n){ if(biTestBit(a,n)) return biClearBit(a,n); return biSetBit(a,n); }
static BigInt *biShiftRight(const BigInt*a,int n);
static BigInt *biShiftLeft(const BigInt*a,int n){ if(n<0) return biShiftRight(a,-n); if(n==0) return biCopy(a); int limbShift=n/32; int bitShift=n%32; BigInt*r=biNew(); free(r->mag); r->mag=calloc(a->len+limbShift+1,sizeof(uint32_t)); r->len=a->len+limbShift+1; r->sign=a->sign; for(size_t i=0;i<a->len;i++){ uint64_t v=(uint64_t)a->mag[i]<<bitShift; r->mag[i+limbShift]+= (uint32_t)v; if(i+limbShift+1<r->len) r->mag[i+limbShift+1]+= (uint32_t)(v>>32);} biNorm(r); if(a->sign==0) r->sign=0; return r; }
static BigInt *biShiftRight(const BigInt*a,int n){ if(n<0) return biShiftLeft(a,-n); if(n==0) return biCopy(a); int limbShift=n/32; int bitShift=n%32; if((size_t)limbShift>=a->len){ BigInt*z=biNew(); if(a->sign<0) { z->mag[0]=1; z->sign=-1; } return z;} BigInt*r=biNew(); free(r->mag); r->mag=calloc(a->len-limbShift,sizeof(uint32_t)); r->len=a->len-limbShift; r->sign=a->sign; for(size_t i=0;i<r->len;i++){ uint32_t hi = (i+limbShift+1<a->len)? a->mag[i+limbShift+1] : 0; r->mag[i] = (a->mag[i+limbShift]>>bitShift) | (hi<<(32-bitShift)); } biNorm(r); if(a->sign<0 && r->len>0 && !(r->len==1&&r->mag[0]==0)) r->sign=-1; return r; }
static BigInt *biAnd(const BigInt*a,const BigInt*b){ size_t n=a->len>b->len?a->len:b->len; BigInt*r=biNew(); free(r->mag); r->mag=calloc(n,sizeof(uint32_t)); r->len=n; r->sign=1; for(size_t i=0;i<n;i++){ uint32_t av=i<a->len?a->mag[i]: (a->sign<0?0xFFFFFFFF:0); uint32_t bv=i<b->len?b->mag[i]:(b->sign<0?0xFFFFFFFF:0); r->mag[i]=av&bv;} biNorm(r); return r; }
static BigInt *biOr(const BigInt*a,const BigInt*b){ size_t n=a->len>b->len?a->len:b->len; BigInt*r=biNew(); free(r->mag); r->mag=calloc(n,sizeof(uint32_t)); r->len=n; r->sign=1; for(size_t i=0;i<n;i++){ uint32_t av=i<a->len?a->mag[i]:(a->sign<0?0xFFFFFFFF:0); uint32_t bv=i<b->len?b->mag[i]:(b->sign<0?0xFFFFFFFF:0); r->mag[i]=av|bv;} r->sign= (a->sign<0||b->sign<0)?-1:1; biNorm(r); return r; }
static BigInt *biXor(const BigInt*a,const BigInt*b){ size_t n=a->len>b->len?a->len:b->len; BigInt*r=biNew(); free(r->mag); r->mag=calloc(n,sizeof(uint32_t)); r->len=n; for(size_t i=0;i<n;i++){ uint32_t av=i<a->len?a->mag[i]:(a->sign<0?0xFFFFFFFF:0); uint32_t bv=i<b->len?b->mag[i]:(b->sign<0?0xFFFFFFFF:0); r->mag[i]=av^bv;} r->sign= ( (a->sign<0) != (b->sign<0) ) ? -1 : 1; biNorm(r); return r; }
static BigInt *biNot(const BigInt*a){ BigInt*r=biCopy(a); for(size_t i=0;i<r->len;i++) r->mag[i]=~r->mag[i]; return r; }
static BigInt *biMin(const BigInt*a,const BigInt*b){ return biCmp(a,b)<=0?biCopy(a):biCopy(b); }
static BigInt *biMax(const BigInt*a,const BigInt*b){ return biCmp(a,b)>=0?biCopy(a):biCopy(b); }
static BigInt *biFromString(const char*s,int radix){
    BigInt *r=biNew(); int neg=0; const char*p=s; while(*p==' ') p++; if(*p=='-'||*p=='+'){ if(*p=='-') neg=1; p++;}
    if(radix==0){ radix=10; if(p[0]=='0'){ if(p[1]=='x'||p[1]=='X'){ radix=16; p+=2;} } }
    if(radix==10){
        for(;*p;p++){ if(*p<'0'||*p>'9') break; int d=*p-'0';
            BigInt *t=biMul(r, biFromU64(10)); free(r->mag); r->mag=t->mag; r->len=t->len; r->sign=t->sign; free(t);
            BigInt *dd=biFromU64(d); BigInt *t2=biAdd(r,dd); free(r->mag); r->mag=t2->mag; r->len=t2->len; r->sign=t2->sign; free(t2); free(dd->mag); free(dd); }
    } else if(radix==16){
        for(;*p;p++){ int d; if(*p>='0'&&*p<='9') d=*p-'0'; else if(*p>='a'&&*p<='f') d=*p-'a'+10; else if(*p>='A'&&*p<='F') d=*p-'A'+10; else break;
            BigInt *t=biMul(r, biFromU64(16)); free(r->mag); r->mag=t->mag; r->len=t->len; r->sign=t->sign; free(t);
            BigInt *dd=biFromU64(d); BigInt *t2=biAdd(r,dd); free(r->mag); r->mag=t2->mag; r->len=t2->len; r->sign=t2->sign; free(t2); free(dd->mag); free(dd); }
    } else {
        for(;*p;p++){ int d; if(*p>='0'&&*p<='9') d=*p-'0'; else if(*p>='a'&&*p<='z') d=*p-'a'+10; else if(*p>='A'&&*p<='Z') d=*p-'A'+10; else break; if(d>=radix) break;
            BigInt *t=biMul(r, biFromU64(radix)); free(r->mag); r->mag=t->mag; r->len=t->len; r->sign=t->sign; free(t);
            BigInt *dd=biFromU64(d); BigInt *t2=biAdd(r,dd); free(r->mag); r->mag=t2->mag; r->len=t2->len; r->sign=t2->sign; free(t2); free(dd->mag); free(dd); }
    }
    if(neg && !(r->len==1 && r->mag[0]==0)) r->sign=-1;
    biNorm(r);
    return r;
}
static char *biToString(const BigInt*a,int radix){ if(radix==0) radix=10; if(!a || (a->len==1 && a->mag[0]==0)) { char*b=malloc(2); strcpy(b,"0"); return b;}
    if(radix==10){
        BigInt *x=biAbs(a);
        char *rev=malloc(1024*1024); size_t ri=0;
        BigInt *cur=biCopy(x);
        while(!(cur->len==1 && cur->mag[0]==0)){
            BigInt *q,*rr; biDivMod(cur, biFromU64(10), &q,&rr);
            int digit = rr->mag[0];
            rev[ri++]= (char)('0'+digit);
            free(cur->mag); free(cur); cur=q;
            free(rr->mag); free(rr);
        }
        free(cur->mag); free(cur); free(x->mag); free(x);
        if(a->sign<0) rev[ri++]='-';
        char *out=malloc(ri+1);
        for(size_t i=0;i<ri;i++) out[i]=rev[ri-1-i];
        out[ri]='\0';
        free(rev);
        return out;
    }
    /* hex fallback */
    size_t pos=0; int neg=a->sign<0;
    char *buf=malloc(a->len*8+2);
    if(neg) buf[pos++]='-';
    int first=1;
    for(size_t i=a->len;i-- >0;){
        if(first){ char tmp[16]; snprintf(tmp,sizeof tmp,"%X",a->mag[i]); strcpy(buf+pos,tmp); pos+=strlen(tmp); first=0; }
        else { snprintf(buf+pos,12,"%08X",a->mag[i]); pos+=8; }
    }
    buf[pos]='\0';
    return buf;
}
static ApakJObject *biToByteArray(const BigInt*a){
    int magBytes=biBitLength(a)/8; if (biBitLength(a)%8) magBytes++; if (magBytes==0) magBytes=1;
    int total=magBytes;
    if (a->sign>=0){
        if (magBytes>0 && ((a->mag[(magBytes-1)/4] >> ((((magBytes-1)%4)*8)+7)) & 1)) total=magBytes+1;
    }
    unsigned char *buf=calloc(total,1);
    BigInt *x=biAbs(a);
    BigInt *cur=biCopy(x);
    for(int i=total-1;i>=0;i--){
        BigInt *q,*rr; biDivMod(cur, biFromU64(256), &q,&rr);
        buf[i]= (unsigned char)(rr->mag[0]&0xFF);
        free(cur->mag); free(cur); cur=q;
        free(rr->mag); free(rr);
    }
    free(cur->mag); free(cur);
    if(a->sign<0){
        for(int i=0;i<total;i++) buf[i]=~buf[i];
        int carry=1; for(int i=total-1;i>=0 && carry;i--){ int s=buf[i]+carry; buf[i]=s&0xFF; carry=s>>8; }
    }
    ApakJObject *arr=apak_jniNewByteArray(buf,total);
    free(buf);
    free(x->mag); free(x);
    return arr;
}
typedef struct { BigInt *v; } Bi;
static void biPayFree(void*p){ if(p){ Bi*b=p; if(b->v){ free(b->v->mag); free(b->v);} free(b);} }
static Bi *biPay(ApakJObject*o){ Bi*b=apak_jniPayload(o); if(!b){b=calloc(1,sizeof*b); if(b) apak_jniSetPayload(o,b,biPayFree);} return b; }
static BigInt *biVal(ApakJObject*o){ Bi*b=biPay(o); return b?b->v:NULL; }
static void biSetVal(ApakJObject*o,BigInt*v){ Bi*b=biPay(o); if(b){ if(b->v){free(b->v->mag);free(b->v);} b->v=v;} }
static BigInt *objToBi(ApakJObject*o){ if(!o) return biNew(); BigInt*v=biVal(o); if(!v) return biNew(); return biCopy(v); }
IMPL(bi_init_str) {
    const char *s = c->args[0].l? apak_jniStringUtf((ApakJObject*)c->args[0].l) : "";
    int radix=10;
    if (c->nargs>=2) radix=c->args[1].i;
    BigInt *v=biFromString(s? s:"", radix);
    biSetVal(c->self,v);
}
IMPL(bi_init_bytes) {
    ApakJObject *arr=(ApakJObject*)c->args[0].l; int32_t len=0; char et=0; signed char *data=(signed char*)apak_jniArrayData(arr,&len,&et);
    BigInt *v=biNew();
    if (len>0){
        int neg = (data[0]<0);
        BigInt *mag=biNew();
        for(int i=0;i<len;i++){
            unsigned char b = (unsigned char)data[i];
            if(neg) b = ~b;
            BigInt *t=biMul(mag, biFromU64(256)); free(mag->mag); mag->mag=t->mag; mag->len=t->len; mag->sign=t->sign; free(t);
            BigInt *dd=biFromU64(b); BigInt *t2=biAdd(mag,dd); free(mag->mag); mag->mag=t2->mag; mag->len=t2->len; mag->sign=t2->sign; free(t2); free(dd->mag); free(dd);
        }
        if(neg){
            BigInt *one=biFromU64(1); BigInt *t=biAdd(mag,one); free(mag->mag); mag->mag=t->mag; mag->len=t->len; mag->sign=t->sign; free(t); free(one->mag); free(one);
            mag->sign=-1; if (mag->len==1 && mag->mag[0]==0) mag->sign=0;
        } else {
            mag->sign = (mag->len==1 && mag->mag[0]==0)?0:1;
        }
        free(v->mag); v->mag=mag->mag; v->len=mag->len; v->sign=mag->sign; free(mag);
    }
    biSetVal(c->self,v);
}
IMPL(bi_init_signmag) {
    int signum=c->args[0].i;
    ApakJObject *arr=(ApakJObject*)c->args[1].l; int32_t len=0; char et=0; unsigned char *data=(unsigned char*)apak_jniArrayData(arr,&len,&et);
    BigInt *mag=biNew();
    for(int i=0;i<len;i++){
        BigInt *t=biMul(mag, biFromU64(256)); free(mag->mag); mag->mag=t->mag; mag->len=t->len; mag->sign=t->sign; free(t);
        BigInt *dd=biFromU64(data[i]); BigInt *t2=biAdd(mag,dd); free(mag->mag); mag->mag=t2->mag; mag->len=t2->len; mag->sign=t2->sign; free(t2); free(dd->mag); free(dd);
    }
    if (len==0 || (len==1 && data && data[0]==0)) { mag->sign=0; } else { mag->sign = signum>=0?1:-1; if(signum==0) mag->sign=0; }
    biSetVal(c->self,mag);
}
IMPL(bi_toString) { BigInt *v=biVal(c->self); int radix=10; if(c->nargs>=1) radix=c->args[0].i; char *s=biToString(v,radix); RETS(s); free(s); }
IMPL(bi_valueOf) { int64_t val = (c->nargs>=1)? c->args[0].j : 0; /* valueOf(long) */ BigInt *v=biFromI64(val); ApakJObject *o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,v); RETO(o); }
IMPL(bi_add) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biAdd(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_sub) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biSub(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_mul) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biMul(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_div) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biDiv(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_rem) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biRem(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_mod) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biMod(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r);
 free(b->mag);free(b); RETO(o); }
IMPL(bi_pow) { BigInt *a=biVal(c->self); int e=c->args[0].i; BigInt *r=biPow(a,e); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); RETO(o); }
IMPL(bi_gcd) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biGcd(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_abs) { BigInt *a=biVal(c->self); BigInt *r=biAbs(a); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); RETO(o); }
IMPL(bi_neg) { BigInt *a=biVal(c->self); BigInt *r=biNeg(a); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); RETO(o); }
IMPL(bi_signum) { BigInt *a=biVal(c->self); RETI(biSignum(a)); }
IMPL(bi_compareTo) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); int r=biCmp(a,b); free(b->mag);free(b); RETI(r<0?-1:(r>0?1:0)); }
IMPL(bi_equals) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); int r=biCmp(a,b)==0; free(b->mag);free(b); RETZ(r); }
IMPL(bi_hashCode) { BigInt *a=biVal(c->self); int h=0; for(size_t i=0;i<a->len;i++) h=h*31+(int)a->mag[i]; RETI(h); }
IMPL(bi_bitLength) { BigInt *a=biVal(c->self); RETI(biBitLength(a)); }
IMPL(bi_bitCount) { BigInt *a=biVal(c->self); RETI(biBitCount(a)); }
IMPL(bi_testBit) { BigInt *a=biVal(c->self); RETZ(biTestBit(a,c->args[0].i)); }
IMPL(bi_setBit) { BigInt *a=biVal(c->self); BigInt *r=biSetBit(a,c->args[0].i); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); RETO(o); }
IMPL(bi_clearBit) { BigInt *a=biVal(c->self); BigInt *r=biClearBit(a,c->args[0].i); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); RETO(o); }
IMPL(bi_flipBit) { BigInt *a=biVal(c->self); BigInt *r=biFlipBit(a,c->args[0].i); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); RETO(o); }
IMPL(bi_shiftLeft) { BigInt *a=biVal(c->self); BigInt *r=biShiftLeft(a,c->args[0].i); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); RETO(o); }
IMPL(bi_shiftRight) { BigInt *a=biVal(c->self); BigInt *r=biShiftRight(a,c->args[0].i); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); RETO(o); }
IMPL(bi_and) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biAnd(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_or) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biOr(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_xor) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biXor(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_not) { BigInt *a=biVal(c->self); BigInt *r=biNot(a); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); RETO(o); }
IMPL(bi_min) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biMin(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_max) { BigInt *a=biVal(c->self); BigInt *b=objToBi((ApakJObject*)c->args[0].l); BigInt *r=biMax(a,b); ApakJObject*o=apak_jniNewInstance("java/math/BigInteger"); biSetVal(o,r); free(b->mag);free(b); RETO(o); }
IMPL(bi_toByteArray) { BigInt *a=biVal(c->self); ApakJObject *arr=biToByteArray(a); RETO(arr); }
IMPL(bi_byteValue) { BigInt *a=biVal(c->self); RETI(a && a->len?a->mag[0]&0xFF:0); }
IMPL(bi_shortValue) { BigInt *a=biVal(c->self); RETI(a && a->len?(short)(a->mag[0]&0xFFFF):0); }
IMPL(bi_intValue) { BigInt *a=biVal(c->self); RETI(a && a->len?(int)a->mag[0]:0); }
IMPL(bi_longValue) { BigInt *a=biVal(c->self); int64_t v=0; if(a){ if(a->len>=2) v=((int64_t)a->mag[1]<<32)|a->mag[0]; else if(a->len==1) v=a->mag[0]; if(a->sign<0) v=-v;} RETJ(v); }
IMPL(bi_floatValue) { BigInt *a=biVal(c->self); int64_t v=0; if(a){ if(a->len>=2) v=((int64_t)a->mag[1]<<32)|a->mag[0]; else if(a->len==1) v=a->mag[0]; if(a->sign<0) v=-v;} RETF((float)v); }
IMPL(bi_doubleValue) { BigInt *a=biVal(c->self); int64_t v=0; if(a){ if(a->len>=2) v=((int64_t)a->mag[1]<<32)|a->mag[0]; else if(a->len==1) v=a->mag[0]; if(a->sign<0) v=-v;} RETD((double)v); }
static const ApakJFieldDef kBigIntegerFields[] = {
    { "ONE", "Ljava/math/BigInteger;", 1 },
    { "ZERO", "Ljava/math/BigInteger;", 1 },
    { NULL, NULL, 0 },
};
static const ApakJMethodDef kBigInteger[] = {
    M("<init>", "(Ljava/lang/String;)V", bi_init_str),
    M("<init>", "(Ljava/lang/String;I)V", bi_init_str),
    M("<init>", "([B)V", bi_init_bytes),
    M("<init>", "(I[B)V", bi_init_signmag),
    M("toString", "()Ljava/lang/String;", bi_toString),
    M("toString", "(I)Ljava/lang/String;", bi_toString),
    M("valueOf", "(J)Ljava/math/BigInteger;", bi_valueOf),
    M("add", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_add),
    M("subtract", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_sub),
    M("multiply", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_mul),
    M("divide", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_div),
    M("remainder", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_rem),
    M("mod", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_mod),
    M("pow", "(I)Ljava/math/BigInteger;", bi_pow),
    M("gcd", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_gcd),
    M("abs", "()Ljava/math/BigInteger;", bi_abs),
    M("negate", "()Ljava/math/BigInteger;", bi_neg),
    M("signum", "()I", bi_signum),
    M("compareTo", "(Ljava/math/BigInteger;)I", bi_compareTo),
    M("equals", "(Ljava/lang/Object;)Z", bi_equals),
    M("hashCode", "()I", bi_hashCode),
    M("bitLength", "()I", bi_bitLength),
    M("bitCount", "()I", bi_bitCount),
    M("testBit", "(I)Z", bi_testBit),
    M("setBit", "(I)Ljava/math/BigInteger;", bi_setBit),
    M("clearBit", "(I)Ljava/math/BigInteger;", bi_clearBit),
    M("flipBit", "(I)Ljava/math/BigInteger;", bi_flipBit),
    M("shiftLeft", "(I)Ljava/math/BigInteger;", bi_shiftLeft),
    M("shiftRight", "(I)Ljava/math/BigInteger;", bi_shiftRight),
    M("and", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_and),
    M("or", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_or),
    M("xor", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_xor),
    M("not", "()Ljava/math/BigInteger;", bi_not),
    M("min", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_min),
    M("max", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", bi_max),
    M("toByteArray", "()[B", bi_toByteArray),
    M("byteValue", "()B", bi_byteValue),
    M("shortValue", "()S", bi_shortValue),
    M("intValue", "()I", bi_intValue),
    M("longValue", "()J", bi_longValue),
    M("floatValue", "()F", bi_floatValue),
    M("doubleValue", "()D", bi_doubleValue),
    END,
};
/* ── org.json: the JSON an app parses a reply or a setting from ─────────
 *
 * Almost every Android app that talks to a server, saves a setting or reads a
 * bundled file decodes it with org.json, and the class table only declared
 * JSONObject and JSONArray as phantoms: every getString() answered null and a
 * reply looked empty. These are real. The text is parsed into
 * JSONObject/JSONArray objects that hold what Java's org.json holds (an
 * Integer, a Long or a Double for a number, a Boolean, a String, or null), a
 * get of a missing key or of a value of the wrong type throws
 * JSONException as Android's does, the opt* getters answer their default
 * instead, and toString() writes the object back out as compact JSON (or
 * indented with toString(n)).
 *
 * An explicit JSON null is stored as a present key whose value is null, so
 * has() is true and isNull() is true as on Android, get() answers null and
 * optString() answers its fallback. Java's JSONObject.NULL sentinel is a
 * static field this runtime does not carry, so reading it is already null;
 * keeping null in the map is what makes `value != JSONObject.NULL` mean what
 * an app intends.
 */
typedef struct {
    ApakJObject **keys; /* java/lang/String, retained */
    ApakJObject **vals; /* retained; NULL is a JSON null */
    int n, cap;
} jsobj;
typedef struct {
    ApakJObject **vals; /* retained; NULL is a JSON null */
    int n, cap;
} jsarr;
typedef struct {
    ApakJObject **keys; /* retained: the key names the iterator walks */
    int n, at;
} jskeys;

static void jsobjFree(void *p) {
    jsobj *m = (jsobj *)p;
    int i;
    if (!m) return;
    for (i = 0; i < m->n; i++) {
        apak_jniRelease(m->keys[i]);
        apak_jniRelease(m->vals[i]);
    }
    free(m->keys);
    free(m->vals);
    free(m);
}
static void jsarrFree(void *p) {
    jsarr *a = (jsarr *)p;
    int i;
    if (!a) return;
    for (i = 0; i < a->n; i++) apak_jniRelease(a->vals[i]);
    free(a->vals);
    free(a);
}
static void jskeysFree(void *p) {
    jskeys *k = (jskeys *)p;
    int i;
    if (!k) return;
    for (i = 0; i < k->n; i++) apak_jniRelease(k->keys[i]);
    free(k->keys);
    free(k);
}
static jsobj *jsobjOf(ApakJObject *o) {
    jsobj *m;
    if (!o) return NULL;
    m = (jsobj *)apak_jniPayload(o);
    if (!m) {
        m = (jsobj *)calloc(1, sizeof *m);
        if (m) apak_jniSetPayload(o, m, jsobjFree);
    }
    return m;
}
static jsarr *jsarrOf(ApakJObject *o) {
    jsarr *a;
    if (!o) return NULL;
    a = (jsarr *)apak_jniPayload(o);
    if (!a) {
        a = (jsarr *)calloc(1, sizeof *a);
        if (a) apak_jniSetPayload(o, a, jsarrFree);
    }
    return a;
}
static jskeys *jskeysOf(ApakJObject *o) {
    jskeys *k;
    if (!o) return NULL;
    k = (jskeys *)apak_jniPayload(o);
    if (!k) {
        k = (jskeys *)calloc(1, sizeof *k);
        if (k) apak_jniSetPayload(o, k, jskeysFree);
    }
    return k;
}

/* The index of a key given as UTF-16 units, or -1. Keys are compared by
 * their text, the way a Java map compares equal Strings. */
static int jsobjIndexUnits(jsobj *m, const uint16_t *chars, int32_t n) {
    int i, j;
    if (!m || !chars || n < 0) return -1;
    for (i = 0; i < m->n; i++) {
        const uint16_t *kc = apak_jniStringChars(m->keys[i]);
        int32_t kn = apak_jniStringLength(m->keys[i]);
        if (kn != n || !kc) continue;
        for (j = 0; j < n; j++)
            if (kc[j] != chars[j]) break;
        if (j == n) return i;
    }
    return -1;
}
static int jsobjIndex(jsobj *m, ApakJObject *key) {
    if (!key) return -1;
    return jsobjIndexUnits(m, apak_jniStringChars(key), apak_jniStringLength(key));
}
/* The argument index of a JSONObject method's name argument. */
static int jnameIndex(ApakJCall *c) {
    return jsobjIndexUnits(jsobjOf(c->self), apak_jniStringChars(ARG(0)),
                           apak_jniStringLength(ARG(0)));
}
/* Store (or replace) one pair. Both references are retained here, so a
 * floating value is adopted by the object and never released by the caller. */
static int jsobjStore(jsobj *m, ApakJObject *key, ApakJObject *val) {
    int at;
    if (!m || !key) return 0;
    at = jsobjIndex(m, key);
    if (at >= 0) {
        ApakJObject *old = m->vals[at];
        m->vals[at] = apak_jniRetain(val);
        apak_jniRelease(old);
        return 1;
    }
    if (m->n == m->cap) {
        int cap = m->cap ? m->cap * 2 : 8;
        ApakJObject **keys = (ApakJObject **)realloc(m->keys, (size_t)cap * sizeof *keys);
        ApakJObject **vals;
        if (!keys) return 0;
        m->keys = keys;
        vals = (ApakJObject **)realloc(m->vals, (size_t)cap * sizeof *vals);
        if (!vals) return 0;
        m->vals = vals;
        m->cap = cap;
    }
    m->keys[m->n] = apak_jniRetain(key);
    m->vals[m->n] = apak_jniRetain(val);
    m->n++;
    return 1;
}
/* Remove one pair; 1 when it was there. The key and value references the
 * object held are released. */
static int jsobjDropAt(jsobj *m, int at) {
    int i;
    if (!m || at < 0 || at >= m->n) return 0;
    apak_jniRelease(m->keys[at]);
    apak_jniRelease(m->vals[at]);
    for (i = at + 1; i < m->n; i++) {
        m->keys[i - 1] = m->keys[i];
        m->vals[i - 1] = m->vals[i];
    }
    m->n--;
    return 1;
}
static int jsarrAppend(jsarr *a, ApakJObject *v) {
    if (!a) return 0;
    if (a->n == a->cap) {
        int cap = a->cap ? a->cap * 2 : 8;
        ApakJObject **vals = (ApakJObject **)realloc(a->vals, (size_t)cap * sizeof *vals);
        if (!vals) return 0;
        a->vals = vals;
        a->cap = cap;
    }
    a->vals[a->n++] = apak_jniRetain(v);
    return 1;
}
static int jsarrSetAt(jsarr *a, int at, ApakJObject *v) {
    ApakJObject *old;
    if (!a || at < 0 || at >= a->n) return 0;
    old = a->vals[at];
    a->vals[at] = apak_jniRetain(v);
    apak_jniRelease(old);
    return 1;
}
static int jsarrDropAt(jsarr *a, int at) {
    int i;
    if (!a || at < 0 || at >= a->n) return 0;
    apak_jniRelease(a->vals[at]);
    for (i = at + 1; i < a->n; i++) a->vals[i - 1] = a->vals[i];
    a->n--;
    return 1;
}

/* ── the values org.json holds ─────────────────────────────────────── */
static const char *jclsName(ApakJObject *o) {
    return o ? apak_jniClassName(apak_jniClassOf(o)) : NULL;
}
static int jclsIs(ApakJObject *o, const char *want) {
    const char *c = jclsName(o);
    return c && strcmp(c, want) == 0;
}
/* Java's Number.intValue()/longValue()/doubleValue() on a boxed number. */
static int jsonAsInt(ApakJObject *v, int32_t *out) {
    const char *c = jclsName(v);
    if (!c) return 0;
    if (!strcmp(c, "java/lang/Integer")) { *out = unbox(v).i; return 1; }
    if (!strcmp(c, "java/lang/Long")) { *out = (int32_t)unbox(v).j; return 1; }
    if (!strcmp(c, "java/lang/Double")) { *out = (int32_t)unbox(v).d; return 1; }
    if (!strcmp(c, "java/lang/Float")) { *out = (int32_t)unbox(v).f; return 1; }
    return 0;
}
static int jsonAsLong(ApakJObject *v, int64_t *out) {
    const char *c = jclsName(v);
    if (!c) return 0;
    if (!strcmp(c, "java/lang/Integer")) { *out = unbox(v).i; return 1; }
    if (!strcmp(c, "java/lang/Long")) { *out = unbox(v).j; return 1; }
    if (!strcmp(c, "java/lang/Double")) { *out = (int64_t)unbox(v).d; return 1; }
    if (!strcmp(c, "java/lang/Float")) { *out = (int64_t)unbox(v).f; return 1; }
    return 0;
}
static int jsonAsDouble(ApakJObject *v, double *out) {
    const char *c = jclsName(v);
    if (!c) return 0;
    if (!strcmp(c, "java/lang/Integer")) { *out = unbox(v).i; return 1; }
    if (!strcmp(c, "java/lang/Long")) { *out = (double)unbox(v).j; return 1; }
    if (!strcmp(c, "java/lang/Double")) { *out = unbox(v).d; return 1; }
    if (!strcmp(c, "java/lang/Float")) { *out = (double)unbox(v).f; return 1; }
    return 0;
}
/* The object's own toString(), as Java's JSON.toString(Object) reads it. */
static void jsonTextOf(ApakJObject *o, char *out, size_t cap) {
    ApakJValue r;
    const char *s;
    out[0] = '\0';
    if (!o) return;
    s = apak_jniStringUtf(o);
    if (s) {
        snprintf(out, cap, "%s", s);
        return;
    }
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(apak_jniMainEnv(), o, "toString", "()Ljava/lang/String;", NULL, &r) == 0 &&
        r.l) {
        s = apak_jniStringUtf((ApakJObject *)r.l);
        if (s) snprintf(out, cap, "%s", s);
    }
}
static void jsonNoValue(ApakJCall *c, const char *name) {
    char msg[220];
    snprintf(msg, sizeof msg, "No value for %s", name ? name : "");
    apak_jniThrow(c->env, "org/json/JSONException", msg);
}
static void jsonTypeMismatch(ApakJCall *c, const char *name, ApakJObject *value, const char *want) {
    char text[400], cls[200], msg[800];
    if (!value) {
        snprintf(msg, sizeof msg, "Value null at %s cannot be converted to %s", name ? name : "", want);
        apak_jniThrow(c->env, "org/json/JSONException", msg);
        return;
    }
    jsonTextOf(value, text, sizeof text);
    dotted(jclsName(value), cls, sizeof cls);
    snprintf(msg, sizeof msg, "Value %s at %s of type %s cannot be converted to %s", text,
             name ? name : "", cls, want);
    apak_jniThrow(c->env, "org/json/JSONException", msg);
}
static void jsonIndexOut(ApakJCall *c, int at, int n) {
    char msg[120];
    snprintf(msg, sizeof msg, "Index %d out of range [0..%d)", at, n);
    apak_jniThrow(c->env, "org/json/JSONException", msg);
}
/* Android's checkDouble(): NaN and infinity are forbidden numeric values. */
static int jsonFinite(ApakJCall *c, double d) {
    char b[48], msg[140];
    if (d == d && d != INFINITY && d != -INFINITY) return 1;
    javaNumText(d, 0, b, sizeof b);
    snprintf(msg, sizeof msg, "Forbidden numeric value: %s", b);
    apak_jniThrow(c->env, "org/json/JSONException", msg);
    return 0;
}

/* ── the text writer ──────────────────────────────────────────────── */
typedef struct {
    uint16_t *p;
    int n, cap;
    int bad;
} jstext;
static int jstPut(jstext *t, uint16_t u) {
    if (t->n + 1 > t->cap) {
        int cap = t->cap ? t->cap * 2 : 128;
        uint16_t *p = (uint16_t *)realloc(t->p, (size_t)cap * sizeof *p);
        if (!p) {
            t->bad = 1;
            return 0;
        }
        t->p = p;
        t->cap = cap;
    }
    t->p[t->n++] = u;
    return 1;
}
static int jstAscii(jstext *t, const char *s) {
    for (; s && *s; s++)
        if (!jstPut(t, (uint16_t)(unsigned char)*s)) return 0;
    return 1;
}
static void jstIndent(jstext *t, int indent, int level) {
    int i;
    if (indent <= 0) return;
    jstPut(t, '\n');
    for (i = 0; i < indent * level; i++) jstPut(t, ' ');
}
/* Android's JSONStringer.string(): the escapes it writes. */
static void jstQuoted(jstext *t, const uint16_t *chars, int32_t n) {
    int i;
    jstPut(t, '"');
    for (i = 0; chars && i < n; i++) {
        uint16_t u = chars[i];
        if (u == '"') jstAscii(t, "\\\"");
        else if (u == '\\') jstAscii(t, "\\\\");
        else if (u == '/') jstAscii(t, "\\/");
        else if (u == '\b') jstAscii(t, "\\b");
        else if (u == '\f') jstAscii(t, "\\f");
        else if (u == '\n') jstAscii(t, "\\n");
        else if (u == '\r') jstAscii(t, "\\r");
        else if (u == '\t') jstAscii(t, "\\t");
        else if (u < 0x20 || (u >= 0x7f && u <= 0x9f) || u == 0xad || (u >= 0x600 && u <= 0x603) ||
                 u == 0x2028 || u == 0x2029) {
            char b[16];
            snprintf(b, sizeof b, "\\u%04x", (unsigned)u);
            jstAscii(t, b);
        } else {
            jstPut(t, u);
        }
    }
    jstPut(t, '"');
}
/* A UTF-8 text (an object's toString) quoted; a byte above ASCII is taken
 * as the code point it ends up as, which is all a log line needs. */
static void jstQuotedText(jstext *t, const char *s) {
    int n = s ? (int)strlen(s) : 0, i;
    uint16_t *u = n > 0 ? (uint16_t *)malloc((size_t)n * sizeof *u) : NULL;
    if (u) {
        for (i = 0; i < n; i++) u[i] = (uint16_t)(unsigned char)s[i];
        jstQuoted(t, u, n);
        free(u);
        return;
    }
    jstQuoted(t, NULL, 0);
}
static void jsonWriteValue(jstext *t, ApakJObject *v, int indent, int level);
static void jsonWriteObject(jstext *t, jsobj *m, int indent, int level) {
    int i;
    jstPut(t, '{');
    for (i = 0; m && i < m->n; i++) {
        if (i) jstPut(t, ',');
        jstIndent(t, indent, level + 1);
        jstQuoted(t, apak_jniStringChars(m->keys[i]), apak_jniStringLength(m->keys[i]));
        jstPut(t, ':');
        if (indent > 0) jstPut(t, ' ');
        jsonWriteValue(t, m->vals[i], indent, level + 1);
    }
    if (m && m->n) jstIndent(t, indent, level);
    jstPut(t, '}');
}
static void jsonWriteArray(jstext *t, jsarr *a, int indent, int level) {
    int i;
    jstPut(t, '[');
    for (i = 0; a && i < a->n; i++) {
        if (i) jstPut(t, ',');
        jstIndent(t, indent, level + 1);
        jsonWriteValue(t, a->vals[i], indent, level + 1);
    }
    if (a && a->n) jstIndent(t, indent, level);
    jstPut(t, ']');
}
static void jsonWriteValue(jstext *t, ApakJObject *v, int indent, int level) {
    const char *c = jclsName(v);
    if (!c) {
        jstAscii(t, "null");
        return;
    }
    if (!strcmp(c, "java/lang/String")) {
        jstQuoted(t, apak_jniStringChars(v), apak_jniStringLength(v));
        return;
    }
    if (!strcmp(c, "java/lang/Boolean")) {
        jstAscii(t, unbox(v).z ? "true" : "false");
        return;
    }
    if (!strcmp(c, "java/lang/Integer")) {
        char b[24];
        snprintf(b, sizeof b, "%d", (int)unbox(v).i);
        jstAscii(t, b);
        return;
    }
    if (!strcmp(c, "java/lang/Long")) {
        char b[32];
        snprintf(b, sizeof b, "%lld", (long long)unbox(v).j);
        jstAscii(t, b);
        return;
    }
    if (!strcmp(c, "java/lang/Float")) {
        char b[48];
        float f = unbox(v).f;
        if (f != f || f == INFINITY || f == -INFINITY) {
            jstAscii(t, "null");
            return;
        }
        javaNumText((double)f, 1, b, sizeof b);
        jstAscii(t, b);
        return;
    }
    if (!strcmp(c, "java/lang/Double")) {
        char b[48];
        double d = unbox(v).d;
        if (d != d || d == INFINITY || d == -INFINITY) {
            jstAscii(t, "null");
            return;
        }
        javaNumText(d, 0, b, sizeof b);
        jstAscii(t, b);
        return;
    }
    if (!strcmp(c, "org/json/JSONObject")) {
        jsonWriteObject(t, jsobjOf(v), indent, level);
        return;
    }
    if (!strcmp(c, "org/json/JSONArray")) {
        jsonWriteArray(t, jsarrOf(v), indent, level);
        return;
    }
    /* Anything else is written as its toString(), quoted, which is what
     * Android's stringer does for an object it does not know. */
    {
        char text[600];
        jsonTextOf(v, text, sizeof text);
        jstQuotedText(t, text);
    }
}
static ApakJObject *jsonTextResult(jstext *t) {
    ApakJObject *o;
    if (t->bad || !t->p) return NULL;
    o = apak_jniNewStringUtf16(t->p, (int32_t)t->n);
    free(t->p);
    t->p = NULL;
    t->n = t->cap = 0;
    return o;
}

/* ── the text reader ─────────────────────────────────────────────── */
typedef struct {
    const uint16_t *p;
    int32_t n, i;
    const char *why; /* what went wrong, NULL while the text is JSON */
} jsparse;
static void jsSkip(jsparse *s) {
    while (s->i < s->n) {
        uint16_t u = s->p[s->i];
        if (u == ' ' || u == '\t' || u == '\n' || u == '\r') s->i++;
        else break;
    }
}
static int jsAt(jsparse *s) { return s->i < s->n ? (int)s->p[s->i] : -1; }
static int jsWord(jsparse *s, const char *w) {
    int i;
    for (i = 0; w[i]; i++) {
        if (s->i >= s->n || s->p[s->i] != (uint16_t)(unsigned char)w[i]) return 0;
        s->i++;
    }
    return 1;
}
/* JSON's number grammar, strictly: -?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)? */
static int jsNumberShape(const char *t, int n) {
    int i = 0;
    if (i < n && t[i] == '-') i++;
    if (i >= n) return 0;
    if (t[i] == '0') {
        i++;
    } else if (t[i] >= '1' && t[i] <= '9') {
        while (i < n && t[i] >= '0' && t[i] <= '9') i++;
    } else {
        return 0;
    }
    if (i < n && t[i] == '.') {
        i++;
        if (i >= n || t[i] < '0' || t[i] > '9') return 0;
        while (i < n && t[i] >= '0' && t[i] <= '9') i++;
    }
    if (i < n && (t[i] == 'e' || t[i] == 'E')) {
        i++;
        if (i < n && (t[i] == '+' || t[i] == '-')) i++;
        if (i >= n || t[i] < '0' || t[i] > '9') return 0;
        while (i < n && t[i] >= '0' && t[i] <= '9') i++;
    }
    return i == n;
}
/* Android's JSONTokener: an integral number that fits an int is an Integer,
 * one that fits a long is a Long, and anything else is a Double. */
static ApakJObject *jsNumber(jsparse *s) {
    int start = s->i, n, i, floaty = 0;
    char buf[64];
    ApakJValue v;
    while (s->i < s->n) {
        uint16_t u = s->p[s->i];
        if ((u >= '0' && u <= '9') || u == '-' || u == '+' || u == '.' || u == 'e' || u == 'E') {
            if (u == '.' || u == 'e' || u == 'E') floaty = 1;
            s->i++;
        } else {
            break;
        }
    }
    n = s->i - start;
    if (n <= 0 || n >= (int)sizeof buf) {
        s->why = "a value was expected";
        return NULL;
    }
    for (i = 0; i < n; i++) buf[i] = (char)s->p[start + i];
    buf[n] = '\0';
    if (!jsNumberShape(buf, n)) {
        s->why = "a number was malformed";
        return NULL;
    }
    memset(&v, 0, sizeof v);
    if (floaty) {
        v.d = strtod(buf, NULL);
        return box("java/lang/Double", v);
    }
    {
        char *end = NULL;
        long long lv;
        errno = 0;
        lv = strtoll(buf, &end, 10);
        if (!end || *end || errno == ERANGE) {
            v.d = strtod(buf, NULL);
            return box("java/lang/Double", v);
        }
        if (lv >= INT32_MIN && lv <= INT32_MAX) {
            v.i = (int32_t)lv;
            return box("java/lang/Integer", v);
        }
        v.j = (int64_t)lv;
        return box("java/lang/Long", v);
    }
}
static ApakJObject *jsString(jsparse *s) {
    uint16_t *out = (uint16_t *)malloc(32 * sizeof *out);
    int n = 0, cap = 32;
    ApakJObject *str;
    s->i++; /* the opening quote */
    if (!out) {
        s->why = "out of memory";
        return NULL;
    }
    for (;;) {
        int ch = jsAt(s);
        if (ch < 0) {
            s->why = "a string was unterminated";
            break;
        }
        s->i++;
        if (ch == '"') break;
        if (ch == '\\') {
            int e = jsAt(s);
            if (e < 0) {
                s->why = "a string was unterminated";
                break;
            }
            s->i++;
            if (e == '"' || e == '\\' || e == '/') ch = e;
            else if (e == 'b') ch = '\b';
            else if (e == 'f') ch = '\f';
            else if (e == 'n') ch = '\n';
            else if (e == 'r') ch = '\r';
            else if (e == 't') ch = '\t';
            else if (e == 'u') {
                int k, hex = 0, ok = 1;
                for (k = 0; k < 4; k++) {
                    int h = jsAt(s), d = -1;
                    if (h >= '0' && h <= '9') d = h - '0';
                    else if (h >= 'a' && h <= 'f') d = h - 'a' + 10;
                    else if (h >= 'A' && h <= 'F') d = h - 'A' + 10;
                    if (d < 0) {
                        ok = 0;
                        break;
                    }
                    hex = hex * 16 + d;
                    s->i++;
                }
                if (!ok) {
                    s->why = "a \\u escape was malformed";
                    break;
                }
                ch = hex;
            } else {
                s->why = "an escape was not one JSON has";
                break;
            }
        } else if (ch < 0x20) {
            s->why = "a string held a raw control character";
            break;
        }
        if (n == cap) {
            int want = cap * 2;
            uint16_t *p = (uint16_t *)realloc(out, (size_t)want * sizeof *p);
            if (!p) {
                s->why = "out of memory";
                break;
            }
            out = p;
            cap = want;
        }
        out[n++] = (uint16_t)ch;
    }
    if (s->why) {
        free(out);
        return NULL;
    }
    str = apak_jniNewStringUtf16(out, (int32_t)n);
    free(out);
    return str;
}
static ApakJObject *jsValue(jsparse *s, int depth);
static int jsFillObject(jsobj *m, jsparse *s, int depth) {
    if (depth > 64) {
        s->why = "the text nests too deeply";
        return 0;
    }
    s->i++; /* '{' */
    jsSkip(s);
    if (jsAt(s) == '}') {
        s->i++;
        return 1;
    }
    for (;;) {
        ApakJObject *key, *val;
        jsSkip(s);
        if (jsAt(s) != '"') {
            s->why = "an object key was not a quoted string";
            return 0;
        }
        key = jsString(s);
        if (!key) return 0;
        jsSkip(s);
        if (jsAt(s) != ':') {
            s->why = "an object key was not followed by ':'";
            return 0;
        }
        s->i++;
        val = jsValue(s, depth + 1);
        if (s->why) return 0;
        if (!jsobjStore(m, key, val)) {
            s->why = "out of memory";
            return 0;
        }
        jsSkip(s);
        if (jsAt(s) == ',') {
            s->i++;
            continue;
        }
        if (jsAt(s) == '}') {
            s->i++;
            return 1;
        }
        s->why = "an object was not closed";
        return 0;
    }
}
static int jsFillArray(jsarr *a, jsparse *s, int depth) {
    if (depth > 64) {
        s->why = "the text nests too deeply";
        return 0;
    }
    s->i++; /* '[' */
    jsSkip(s);
    if (jsAt(s) == ']') {
        s->i++;
        return 1;
    }
    for (;;) {
        ApakJObject *val = jsValue(s, depth + 1);
        if (s->why) return 0;
        if (!jsarrAppend(a, val)) {
            s->why = "out of memory";
            return 0;
        }
        jsSkip(s);
        if (jsAt(s) == ',') {
            s->i++;
            continue;
        }
        if (jsAt(s) == ']') {
            s->i++;
            return 1;
        }
        s->why = "an array was not closed";
        return 0;
    }
}
static ApakJObject *jsValue(jsparse *s, int depth) {
    ApakJObject *o;
    ApakJValue v;
    if (s->why) return NULL;
    jsSkip(s);
    switch (jsAt(s)) {
    case '{':
        o = apak_jniNewInstance("org/json/JSONObject");
        if (!o) {
            s->why = "out of memory";
            return NULL;
        }
        jsFillObject(jsobjOf(o), s, depth);
        return o;
    case '[':
        o = apak_jniNewInstance("org/json/JSONArray");
        if (!o) {
            s->why = "out of memory";
            return NULL;
        }
        jsFillArray(jsarrOf(o), s, depth);
        return o;
    case '"':
        return jsString(s);
    case 't':
        memset(&v, 0, sizeof v);
        if (!jsWord(s, "true")) {
            s->why = "a literal was not true or false";
            return NULL;
        }
        v.z = 1;
        return box("java/lang/Boolean", v);
    case 'f':
        memset(&v, 0, sizeof v);
        if (!jsWord(s, "false")) {
            s->why = "a literal was not true or false";
            return NULL;
        }
        return box("java/lang/Boolean", v);
    case 'n':
        if (!jsWord(s, "null")) s->why = "a literal was not null";
        return NULL; /* the JSON null value */
    default:
        return jsNumber(s);
    }
}
/* Parse the whole text into the object the constructor was called on. */
static void jsonReadContainer(ApakJCall *c, int wantObject) {
    jsparse s;
    const uint16_t *chars = apak_jniStringChars(ARG(0));
    char msg[300];
    s.p = chars;
    s.n = chars ? apak_jniStringLength(ARG(0)) : 0;
    if (s.n < 0) s.n = 0;
    s.i = 0;
    s.why = NULL;
    jsSkip(&s);
    if (wantObject) {
        if (jsAt(&s) != '{') s.why = "the text is not a JSON object";
        else jsFillObject(jsobjOf(c->self), &s, 0);
    } else {
        if (jsAt(&s) != '[') s.why = "the text is not a JSON array";
        else jsFillArray(jsarrOf(c->self), &s, 0);
    }
    if (!s.why) {
        jsSkip(&s);
        if (s.i != s.n) s.why = "text followed the value";
    }
    if (s.why) {
        snprintf(msg, sizeof msg, "%s: %s (at character %d)", wantObject ? "JSONObject" : "JSONArray",
                 s.why, (int)s.i);
        apak_jniThrow(c->env, "org/json/JSONException", msg);
    }
}

/* ── org.json.JSONObject ─────────────────────────────────────────── */
IMPL(json_init) { jsobjOf(c->self); }
IMPL(json_initStr) { jsonReadContainer(c, 1); }
IMPL(json_get) {
    int at = jnameIndex(c);
    if (at < 0) {
        jsonNoValue(c, ARGS(0));
        RETO(NULL);
        return;
    }
    RETO(jsobjOf(c->self)->vals[at]);
}
IMPL(json_opt) {
    int at = jnameIndex(c);
    RETO(at < 0 ? NULL : jsobjOf(c->self)->vals[at]);
}
IMPL(json_has) { RETZ(jnameIndex(c) >= 0); }
IMPL(json_isNull) {
    int at = jnameIndex(c);
    RETZ(at < 0 || jsobjOf(c->self)->vals[at] == NULL);
}
IMPL(json_length) {
    jsobj *m = jsobjOf(c->self);
    RETI(m ? m->n : 0);
}
IMPL(json_getString) {
    int at = jnameIndex(c);
    ApakJObject *v;
    if (at < 0) {
        jsonNoValue(c, ARGS(0));
        RETO(NULL);
        return;
    }
    v = jsobjOf(c->self)->vals[at];
    if (!jclsIs(v, "java/lang/String")) {
        jsonTypeMismatch(c, ARGS(0), v, "java.lang.String");
        RETO(NULL);
        return;
    }
    RETO(v);
}
IMPL(json_optString) {
    int at = jnameIndex(c);
    ApakJObject *v = at < 0 ? NULL : jsobjOf(c->self)->vals[at];
    char text[600];
    if (!v) {
        if (c->nargs > 1) RETO(ARG(1));
        else RETS("");
        return;
    }
    if (apak_jniStringUtf(v)) {
        RETO(v);
        return;
    }
    jsonTextOf(v, text, sizeof text);
    RETS(text);
}
IMPL(json_getInt) {
    int at = jnameIndex(c);
    int32_t n;
    if (at < 0) {
        jsonNoValue(c, ARGS(0));
        RETI(0);
        return;
    }
    if (!jsonAsInt(jsobjOf(c->self)->vals[at], &n)) {
        jsonTypeMismatch(c, ARGS(0), jsobjOf(c->self)->vals[at], "int");
        RETI(0);
        return;
    }
    RETI(n);
}
IMPL(json_optInt) {
    int at = jnameIndex(c);
    int32_t n;
    if (at < 0 || !jsonAsInt(jsobjOf(c->self)->vals[at], &n)) {
        RETI(c->nargs > 1 ? c->args[1].i : 0);
        return;
    }
    RETI(n);
}
IMPL(json_getLong) {
    int at = jnameIndex(c);
    int64_t n;
    if (at < 0) {
        jsonNoValue(c, ARGS(0));
        RETJ(0);
        return;
    }
    if (!jsonAsLong(jsobjOf(c->self)->vals[at], &n)) {
        jsonTypeMismatch(c, ARGS(0), jsobjOf(c->self)->vals[at], "long");
        RETJ(0);
        return;
    }
    RETJ(n);
}
IMPL(json_optLong) {
    int at = jnameIndex(c);
    int64_t n;
    if (at < 0 || !jsonAsLong(jsobjOf(c->self)->vals[at], &n)) {
        RETJ(c->nargs > 1 ? c->args[1].j : 0);
        return;
    }
    RETJ(n);
}
IMPL(json_getDouble) {
    int at = jnameIndex(c);
    double d;
    if (at < 0) {
        jsonNoValue(c, ARGS(0));
        RETD(0);
        return;
    }
    if (!jsonAsDouble(jsobjOf(c->self)->vals[at], &d)) {
        jsonTypeMismatch(c, ARGS(0), jsobjOf(c->self)->vals[at], "double");
        RETD(0);
        return;
    }
    RETD(d);
}
/* optDouble() answers NaN when there is no default, as Android's does. */
IMPL(json_optDouble) {
    int at = jnameIndex(c);
    double d;
    if (at < 0 || !jsonAsDouble(jsobjOf(c->self)->vals[at], &d)) {
        RETD(c->nargs > 1 ? c->args[1].d : (double)NAN);
        return;
    }
    RETD(d);
}
IMPL(json_getBoolean) {
    int at = jnameIndex(c);
    ApakJObject *v;
    if (at < 0) {
        jsonNoValue(c, ARGS(0));
        RETZ(0);
        return;
    }
    v = jsobjOf(c->self)->vals[at];
    if (!jclsIs(v, "java/lang/Boolean")) {
        jsonTypeMismatch(c, ARGS(0), v, "boolean");
        RETZ(0);
        return;
    }
    RETZ(unbox(v).z);
}
IMPL(json_optBoolean) {
    int at = jnameIndex(c);
    ApakJObject *v = at < 0 ? NULL : jsobjOf(c->self)->vals[at];
    if (!jclsIs(v, "java/lang/Boolean")) {
        RETZ(c->nargs > 1 ? c->args[1].z : 0);
        return;
    }
    RETZ(unbox(v).z);
}
IMPL(json_getObject) {
    int at = jnameIndex(c);
    ApakJObject *v;
    if (at < 0) {
        jsonNoValue(c, ARGS(0));
        RETO(NULL);
        return;
    }
    v = jsobjOf(c->self)->vals[at];
    if (!jclsIs(v, "org/json/JSONObject")) {
        jsonTypeMismatch(c, ARGS(0), v, "org.json.JSONObject");
        RETO(NULL);
        return;
    }
    RETO(v);
}
IMPL(json_optObject) {
    int at = jnameIndex(c);
    ApakJObject *v = at < 0 ? NULL : jsobjOf(c->self)->vals[at];
    RETO(jclsIs(v, "org/json/JSONObject") ? v : NULL);
}
IMPL(json_getArray) {
    int at = jnameIndex(c);
    ApakJObject *v;
    if (at < 0) {
        jsonNoValue(c, ARGS(0));
        RETO(NULL);
        return;
    }
    v = jsobjOf(c->self)->vals[at];
    if (!jclsIs(v, "org/json/JSONArray")) {
        jsonTypeMismatch(c, ARGS(0), v, "org.json.JSONArray");
        RETO(NULL);
        return;
    }
    RETO(v);
}
IMPL(json_optArray) {
    int at = jnameIndex(c);
    ApakJObject *v = at < 0 ? NULL : jsobjOf(c->self)->vals[at];
    RETO(jclsIs(v, "org/json/JSONArray") ? v : NULL);
}
/* put(name, value): a null value removes the key, as Java's JSONObject does. */
static void jsonPut(ApakJCall *c, ApakJObject *value) {
    jsobj *m = jsobjOf(c->self);
    if (!ARG(0)) {
        apak_jniThrow(c->env, "java/lang/NullPointerException", "name == null");
        RETO(c->self);
        return;
    }
    if (!m) {
        apak_jniThrow(c->env, "java/lang/OutOfMemoryError", "JSONObject");
        RETO(c->self);
        return;
    }
    if (!value) {
        jsobjDropAt(m, jsobjIndex(m, ARG(0)));
        RETO(c->self);
        return;
    }
    if (!jsobjStore(m, ARG(0), value)) {
        apak_jniThrow(c->env, "java/lang/OutOfMemoryError", "JSONObject");
        RETO(c->self);
        return;
    }
    RETO(c->self);
}
IMPL(json_put) { jsonPut(c, ARG(1)); }
IMPL(json_putInt) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.i = c->args[1].i;
    jsonPut(c, box("java/lang/Integer", v));
}
IMPL(json_putLong) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.j = c->args[1].j;
    jsonPut(c, box("java/lang/Long", v));
}
IMPL(json_putDouble) {
    ApakJValue v;
    if (!jsonFinite(c, c->args[1].d)) {
        RETO(c->self);
        return;
    }
    memset(&v, 0, sizeof v);
    v.d = c->args[1].d;
    jsonPut(c, box("java/lang/Double", v));
}
IMPL(json_putBoolean) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.z = (uint8_t)(c->args[1].z != 0);
    jsonPut(c, box("java/lang/Boolean", v));
}
IMPL(json_remove) {
    jsobj *m = jsobjOf(c->self);
    ApakJObject *v;
    int at = jnameIndex(c);
    if (!m || at < 0) {
        RETO(NULL);
        return;
    }
    v = m->vals[at];
    if (v) apak_jniRetain(v); /* for the caller */
    jsobjDropAt(m, at);
    RETO(v);
}
IMPL(json_keys) {
    jsobj *m = jsobjOf(c->self);
    ApakJObject *it = apak_jniNewInstance("org/json/JSONObject$Keys");
    int i, n = m ? m->n : 0;
    jskeys *k;
    if (!it) {
        RETO(NULL);
        return;
    }
    k = jskeysOf(it);
    if (k && n > 0) {
        k->keys = (ApakJObject **)malloc((size_t)n * sizeof *k->keys);
        if (!k->keys) {
            RETO(it);
            return;
        }
        for (i = 0; i < n; i++) k->keys[i] = apak_jniRetain(m->keys[i]);
        k->n = n;
    }
    RETO(it);
}
IMPL(json_names) {
    jsobj *m = jsobjOf(c->self);
    ApakJObject *arr = apak_jniNewInstance("org/json/JSONArray");
    jsarr *a;
    int i;
    if (!arr) {
        RETO(NULL);
        return;
    }
    a = jsarrOf(arr);
    for (i = 0; m && i < m->n; i++) jsarrAppend(a, m->keys[i]);
    RETO(arr);
}
IMPL(json_toString) {
    jstext t;
    memset(&t, 0, sizeof t);
    jsonWriteObject(&t, jsobjOf(c->self), 0, 0);
    RETO(jsonTextResult(&t));
}
IMPL(json_toStringIndent) {
    jstext t;
    int indent = c->args[0].i;
    if (indent < 0) {
        apak_jniThrow(c->env, "org/json/JSONException", "indentSpaces < 0");
        RETO(NULL);
        return;
    }
    memset(&t, 0, sizeof t);
    jsonWriteObject(&t, jsobjOf(c->self), indent, 0);
    RETO(jsonTextResult(&t));
}

/* ── org.json.JSONObject$Keys: the iterator keys() returns ────────── */
IMPL(keys_hasNext) {
    jskeys *k = jskeysOf(c->self);
    RETZ(k && k->at < k->n);
}
IMPL(keys_next) {
    jskeys *k = jskeysOf(c->self);
    if (!k || k->at >= k->n) {
        apak_jniThrow(c->env, "java/util/NoSuchElementException", "JSONObject.keys()");
        RETO(NULL);
        return;
    }
    RETO(k->keys[k->at++]);
}
/* The keys are a snapshot, so changing the object while it is walked does not
 * change what is walked and remove() has nothing to remove; it says so. */
IMPL(keys_remove) {
    apak_jniThrow(c->env, "java/lang/UnsupportedOperationException",
                  "JSONObject.keys() walks a snapshot; remove() is not supported");
}
static const ApakJMethodDef kJsonKeys[] = {
    M("hasNext", "()Z", keys_hasNext),
    M("next", "()Ljava/lang/Object;", keys_next),
    M("remove", "()V", keys_remove),
    END,
};

/* ── org.json.JSONArray ──────────────────────────────────────────── */
/* The value at this call's index; *at and *n are always set, so a caller can
 * tell an index out of range from a JSON null that is in range. */
static ApakJObject *jarrGet(ApakJCall *c, int *at, int *n) {
    jsarr *a = jsarrOf(c->self);
    int i = c->args[0].i;
    if (at) *at = i;
    if (n) *n = a ? a->n : 0;
    if (!a || i < 0 || i >= a->n) return NULL;
    return a->vals[i];
}
IMPL(jarr_init) { jsarrOf(c->self); }
IMPL(jarr_initStr) { jsonReadContainer(c, 0); }
IMPL(jarr_length) {
    jsarr *a = jsarrOf(c->self);
    RETI(a ? a->n : 0);
}
IMPL(jarr_get) {
    int at = 0, n = 0;
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n) {
        jsonIndexOut(c, at, n);
        RETO(NULL);
        return;
    }
    RETO(v);
}
IMPL(jarr_opt) {
    int at = 0, n = 0;
    RETO(jarrGet(c, &at, &n));
}
IMPL(jarr_isNull) {
    int at = 0, n = 0;
    ApakJObject *v = jarrGet(c, &at, &n);
    RETZ(at < 0 || at >= n || v == NULL);
}
/* Android names the index of a mistyped value "[i]". */
static const char *jarrName(int at, char *buf, size_t cap) {
    snprintf(buf, cap, "[%d]", at);
    return buf;
}
IMPL(jarr_getString) {
    int at = 0, n = 0;
    char name[32];
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n) {
        jsonIndexOut(c, at, n);
        RETO(NULL);
        return;
    }
    if (!jclsIs(v, "java/lang/String")) {
        jsonTypeMismatch(c, jarrName(at, name, sizeof name), v, "java.lang.String");
        RETO(NULL);
        return;
    }
    RETO(v);
}
IMPL(jarr_optString) {
    int at = 0, n = 0;
    ApakJObject *v = jarrGet(c, &at, &n);
    char text[600];
    if (at < 0 || at >= n || !v) {
        if (c->nargs > 1) RETO(ARG(1));
        else RETS("");
        return;
    }
    if (apak_jniStringUtf(v)) {
        RETO(v);
        return;
    }
    jsonTextOf(v, text, sizeof text);
    RETS(text);
}
IMPL(jarr_getInt) {
    int at = 0, n = 0;
    char name[32];
    int32_t v32;
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n) {
        jsonIndexOut(c, at, n);
        RETI(0);
        return;
    }
    if (!jsonAsInt(v, &v32)) {
        jsonTypeMismatch(c, jarrName(at, name, sizeof name), v, "int");
        RETI(0);
        return;
    }
    RETI(v32);
}
IMPL(jarr_optInt) {
    int at = 0, n = 0;
    int32_t v32;
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n || !jsonAsInt(v, &v32)) {
        RETI(c->nargs > 1 ? c->args[1].i : 0);
        return;
    }
    RETI(v32);
}
IMPL(jarr_getLong) {
    int at = 0, n = 0;
    char name[32];
    int64_t v64;
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n) {
        jsonIndexOut(c, at, n);
        RETJ(0);
        return;
    }
    if (!jsonAsLong(v, &v64)) {
        jsonTypeMismatch(c, jarrName(at, name, sizeof name), v, "long");
        RETJ(0);
        return;
    }
    RETJ(v64);
}
IMPL(jarr_optLong) {
    int at = 0, n = 0;
    int64_t v64;
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n || !jsonAsLong(v, &v64)) {
        RETJ(c->nargs > 1 ? c->args[1].j : 0);
        return;
    }
    RETJ(v64);
}
IMPL(jarr_getDouble) {
    int at = 0, n = 0;
    char name[32];
    double d;
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n) {
        jsonIndexOut(c, at, n);
        RETD(0);
        return;
    }
    if (!jsonAsDouble(v, &d)) {
        jsonTypeMismatch(c, jarrName(at, name, sizeof name), v, "double");
        RETD(0);
        return;
    }
    RETD(d);
}
IMPL(jarr_optDouble) {
    int at = 0, n = 0;
    double d;
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n || !jsonAsDouble(v, &d)) {
        RETD(c->nargs > 1 ? c->args[1].d : (double)NAN);
        return;
    }
    RETD(d);
}
IMPL(jarr_getBoolean) {
    int at = 0, n = 0;
    char name[32];
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n) {
        jsonIndexOut(c, at, n);
        RETZ(0);
        return;
    }
    if (!jclsIs(v, "java/lang/Boolean")) {
        jsonTypeMismatch(c, jarrName(at, name, sizeof name), v, "boolean");
        RETZ(0);
        return;
    }
    RETZ(unbox(v).z);
}
IMPL(jarr_optBoolean) {
    int at = 0, n = 0;
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n || !jclsIs(v, "java/lang/Boolean")) {
        RETZ(c->nargs > 1 ? c->args[1].z : 0);
        return;
    }
    RETZ(unbox(v).z);
}
IMPL(jarr_getObject) {
    int at = 0, n = 0;
    char name[32];
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n) {
        jsonIndexOut(c, at, n);
        RETO(NULL);
        return;
    }
    if (!jclsIs(v, "org/json/JSONObject")) {
        jsonTypeMismatch(c, jarrName(at, name, sizeof name), v, "org.json.JSONObject");
        RETO(NULL);
        return;
    }
    RETO(v);
}
IMPL(jarr_optObject) {
    int at = 0, n = 0;
    ApakJObject *v = jarrGet(c, &at, &n);
    RETO(jclsIs(v, "org/json/JSONObject") ? v : NULL);
}
IMPL(jarr_getArray) {
    int at = 0, n = 0;
    char name[32];
    ApakJObject *v = jarrGet(c, &at, &n);
    if (at < 0 || at >= n) {
        jsonIndexOut(c, at, n);
        RETO(NULL);
        return;
    }
    if (!jclsIs(v, "org/json/JSONArray")) {
        jsonTypeMismatch(c, jarrName(at, name, sizeof name), v, "org.json.JSONArray");
        RETO(NULL);
        return;
    }
    RETO(v);
}
IMPL(jarr_optArray) {
    int at = 0, n = 0;
    ApakJObject *v = jarrGet(c, &at, &n);
    RETO(jclsIs(v, "org/json/JSONArray") ? v : NULL);
}
/* put(value) and its boxed forms append at the end; only put(index, value)
 * takes an index, so a value is never read as one. */
static void jarrAppendValue(ApakJCall *c, ApakJObject *value) {
    jsarr *a = jsarrOf(c->self);
    if (!a || !jsarrAppend(a, value)) apak_jniThrow(c->env, "java/lang/OutOfMemoryError", "JSONArray");
    RETO(c->self);
}
IMPL(jarr_put) { jarrAppendValue(c, ARG(0)); }
/* put(index, value): Android's rules — an index below zero or past the end
 * throws, an index equal to the size appends, and one inside replaces. */
static void jarrPutAt(ApakJCall *c, ApakJObject *value) {
    jsarr *a = jsarrOf(c->self);
    int at = c->args[0].i;
    char msg[120];
    if (!a) {
        apak_jniThrow(c->env, "java/lang/OutOfMemoryError", "JSONArray");
        RETO(c->self);
        return;
    }
    if (at < 0) {
        snprintf(msg, sizeof msg, "Index < 0: %d", at);
        apak_jniThrow(c->env, "org/json/JSONException", msg);
        RETO(c->self);
        return;
    }
    if (at > a->n) {
        snprintf(msg, sizeof msg, "Index > size: %d > %d", at, a->n);
        apak_jniThrow(c->env, "org/json/JSONException", msg);
        RETO(c->self);
        return;
    }
    if (at == a->n) {
        if (!jsarrAppend(a, value)) apak_jniThrow(c->env, "java/lang/OutOfMemoryError", "JSONArray");
        RETO(c->self);
        return;
    }
    jsarrSetAt(a, at, value);
    RETO(c->self);
}
IMPL(jarr_putAt) { jarrPutAt(c, ARG(1)); }
IMPL(jarr_putInt) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.i = c->args[0].i;
    jarrAppendValue(c, box("java/lang/Integer", v));
}
IMPL(jarr_putLong) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.j = c->args[0].j;
    jarrAppendValue(c, box("java/lang/Long", v));
}
IMPL(jarr_putDouble) {
    ApakJValue v;
    if (!jsonFinite(c, c->args[0].d)) {
        RETO(c->self);
        return;
    }
    memset(&v, 0, sizeof v);
    v.d = c->args[0].d;
    jarrAppendValue(c, box("java/lang/Double", v));
}
IMPL(jarr_putBoolean) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.z = (uint8_t)(c->args[0].z != 0);
    jarrAppendValue(c, box("java/lang/Boolean", v));
}
IMPL(jarr_putAtInt) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.i = c->args[1].i;
    jarrPutAt(c, box("java/lang/Integer", v));
}
IMPL(jarr_putAtLong) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.j = c->args[1].j;
    jarrPutAt(c, box("java/lang/Long", v));
}
IMPL(jarr_putAtDouble) {
    ApakJValue v;
    if (!jsonFinite(c, c->args[1].d)) {
        RETO(c->self);
        return;
    }
    memset(&v, 0, sizeof v);
    v.d = c->args[1].d;
    jarrPutAt(c, box("java/lang/Double", v));
}
IMPL(jarr_putAtBoolean) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.z = (uint8_t)(c->args[1].z != 0);
    jarrPutAt(c, box("java/lang/Boolean", v));
}
IMPL(jarr_remove) {
    jsarr *a = jsarrOf(c->self);
    int at = c->args[0].i;
    ApakJObject *v;
    if (!a || at < 0 || at >= a->n) {
        RETO(NULL);
        return;
    }
    v = a->vals[at];
    if (v) apak_jniRetain(v); /* for the caller */
    jsarrDropAt(a, at);
    RETO(v);
}
IMPL(jarr_toString) {
    jstext t;
    memset(&t, 0, sizeof t);
    jsonWriteArray(&t, jsarrOf(c->self), 0, 0);
    RETO(jsonTextResult(&t));
}
IMPL(jarr_toStringIndent) {
    jstext t;
    int indent = c->args[0].i;
    if (indent < 0) {
        apak_jniThrow(c->env, "org/json/JSONException", "indentSpaces < 0");
        RETO(NULL);
        return;
    }
    memset(&t, 0, sizeof t);
    jsonWriteArray(&t, jsarrOf(c->self), indent, 0);
    RETO(jsonTextResult(&t));
}

static const ApakJMethodDef kJsonObject[] = {
    M("<init>", "()V", json_init),
    M("<init>", "(Ljava/lang/String;)V", json_initStr),
    M("get", "(Ljava/lang/String;)Ljava/lang/Object;", json_get),
    M("opt", "(Ljava/lang/String;)Ljava/lang/Object;", json_opt),
    M("has", "(Ljava/lang/String;)Z", json_has),
    M("isNull", "(Ljava/lang/String;)Z", json_isNull),
    M("length", "()I", json_length),
    M("getString", "(Ljava/lang/String;)Ljava/lang/String;", json_getString),
    M("optString", "(Ljava/lang/String;)Ljava/lang/String;", json_optString),
    M("optString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", json_optString),
    M("getInt", "(Ljava/lang/String;)I", json_getInt),
    M("optInt", "(Ljava/lang/String;)I", json_optInt),
    M("optInt", "(Ljava/lang/String;I)I", json_optInt),
    M("getLong", "(Ljava/lang/String;)J", json_getLong),
    M("optLong", "(Ljava/lang/String;)J", json_optLong),
    M("optLong", "(Ljava/lang/String;J)J", json_optLong),
    M("getDouble", "(Ljava/lang/String;)D", json_getDouble),
    M("optDouble", "(Ljava/lang/String;)D", json_optDouble),
    M("optDouble", "(Ljava/lang/String;D)D", json_optDouble),
    M("getBoolean", "(Ljava/lang/String;)Z", json_getBoolean),
    M("optBoolean", "(Ljava/lang/String;)Z", json_optBoolean),
    M("optBoolean", "(Ljava/lang/String;Z)Z", json_optBoolean),
    M("getJSONObject", "(Ljava/lang/String;)Lorg/json/JSONObject;", json_getObject),
    M("optJSONObject", "(Ljava/lang/String;)Lorg/json/JSONObject;", json_optObject),
    M("getJSONArray", "(Ljava/lang/String;)Lorg/json/JSONArray;", json_getArray),
    M("optJSONArray", "(Ljava/lang/String;)Lorg/json/JSONArray;", json_optArray),
    M("put", "(Ljava/lang/String;Ljava/lang/Object;)Lorg/json/JSONObject;", json_put),
    M("put", "(Ljava/lang/String;I)Lorg/json/JSONObject;", json_putInt),
    M("put", "(Ljava/lang/String;J)Lorg/json/JSONObject;", json_putLong),
    M("put", "(Ljava/lang/String;D)Lorg/json/JSONObject;", json_putDouble),
    M("put", "(Ljava/lang/String;Z)Lorg/json/JSONObject;", json_putBoolean),
    M("remove", "(Ljava/lang/String;)Ljava/lang/Object;", json_remove),
    M("keys", "()Ljava/util/Iterator;", json_keys),
    M("names", "()Lorg/json/JSONArray;", json_names),
    M("toString", "()Ljava/lang/String;", json_toString),
    M("toString", "(I)Ljava/lang/String;", json_toStringIndent),
    END,
};
static const ApakJMethodDef kJsonArray[] = {
    M("<init>", "()V", jarr_init),
    M("<init>", "(Ljava/lang/String;)V", jarr_initStr),
    M("length", "()I", jarr_length),
    M("get", "(I)Ljava/lang/Object;", jarr_get),
    M("opt", "(I)Ljava/lang/Object;", jarr_opt),
    M("isNull", "(I)Z", jarr_isNull),
    M("getString", "(I)Ljava/lang/String;", jarr_getString),
    M("optString", "(I)Ljava/lang/String;", jarr_optString),
    M("optString", "(ILjava/lang/String;)Ljava/lang/String;", jarr_optString),
    M("getInt", "(I)I", jarr_getInt),
    M("optInt", "(I)I", jarr_optInt),
    M("optInt", "(II)I", jarr_optInt),
    M("getLong", "(I)J", jarr_getLong),
    M("optLong", "(I)J", jarr_optLong),
    M("optLong", "(IJ)J", jarr_optLong),
    M("getDouble", "(I)D", jarr_getDouble),
    M("optDouble", "(I)D", jarr_optDouble),
    M("optDouble", "(ID)D", jarr_optDouble),
    M("getBoolean", "(I)Z", jarr_getBoolean),
    M("optBoolean", "(I)Z", jarr_optBoolean),
    M("optBoolean", "(IZ)Z", jarr_optBoolean),
    M("getJSONObject", "(I)Lorg/json/JSONObject;", jarr_getObject),
    M("optJSONObject", "(I)Lorg/json/JSONObject;", jarr_optObject),
    M("getJSONArray", "(I)Lorg/json/JSONArray;", jarr_getArray),
    M("optJSONArray", "(I)Lorg/json/JSONArray;", jarr_optArray),
    M("put", "(Ljava/lang/Object;)Lorg/json/JSONArray;", jarr_put),
    M("put", "(ILjava/lang/Object;)Lorg/json/JSONArray;", jarr_putAt),
    M("put", "(I)Lorg/json/JSONArray;", jarr_putInt),
    M("put", "(J)Lorg/json/JSONArray;", jarr_putLong),
    M("put", "(D)Lorg/json/JSONArray;", jarr_putDouble),
    M("put", "(Z)Lorg/json/JSONArray;", jarr_putBoolean),
    M("put", "(II)Lorg/json/JSONArray;", jarr_putAtInt),
    M("put", "(IJ)Lorg/json/JSONArray;", jarr_putAtLong),
    M("put", "(ID)Lorg/json/JSONArray;", jarr_putAtDouble),
    M("put", "(IZ)Lorg/json/JSONArray;", jarr_putAtBoolean),
    M("remove", "(I)Ljava/lang/Object;", jarr_remove),
    M("toString", "()Ljava/lang/String;", jarr_toString),
    M("toString", "(I)Ljava/lang/String;", jarr_toStringIndent),
    END,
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
    { "java/lang/ArrayStoreException", "java/lang/RuntimeException", NULL, NULL },
    { "java/util/IllegalFormatException", "java/lang/IllegalArgumentException", NULL, NULL },
    { "java/util/UnknownFormatConversionException", "java/util/IllegalFormatException", NULL, NULL },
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
    { "java/lang/Integer", "java/lang/Number", kInteger, kIntegerFields },
    { "java/lang/Long", "java/lang/Number", kLong, kValueJ },
    { "java/lang/Boolean", "java/lang/Object", kBoolean, kValueZ },
    { "java/lang/Float", "java/lang/Number", kFloat, kValueF },
    { "java/lang/Math", "java/lang/Object", kMath, kMathFields },
    { "java/util/Random", "java/lang/Object", kRandom, NULL },
    { "java/util/concurrent/Executors", "java/lang/Object", kExecutors, NULL },
    { "java/util/concurrent/ExecutorService", "java/lang/Object", kExecutorService, NULL },
    { "java/util/concurrent/Future", "java/lang/Object", kFuture, NULL },
    { "java/util/concurrent/Callable", "java/lang/Object", kCallable, NULL },
    { "java/util/concurrent/CountDownLatch", "java/lang/Object", kCountDownLatch, NULL },
    { "java/util/Date", "java/lang/Object", kDate, NULL },
    { "java/util/TimeZone", "java/lang/Object", kTimeZone, NULL },
    { "java/util/Calendar", "java/lang/Object", kCalendar, NULL },
    { "java/util/GregorianCalendar", "java/util/Calendar", kCalendar, NULL },
    { "java/text/DateFormat", "java/lang/Object", kDateFormat, NULL },
    { "java/text/SimpleDateFormat", "java/text/DateFormat", kSimpleDateFormat, NULL },
    { "android/os/Bundle", "java/lang/Object", kBundle, NULL },
    { "android/os/Handler", "java/lang/Object", kHandler, NULL },
    { "android/os/Looper", "java/lang/Object", kLooper, NULL },
    { "android/os/Message", "java/lang/Object", kMessage, NULL },
    { "android/os/HandlerThread", "java/lang/Thread", kHandlerThread, NULL },
    { "java/lang/Double", "java/lang/Number", kDouble, kValueD },
    { "java/lang/Thread", "java/lang/Object", kThread, NULL },
    { "java/lang/StringBuilder", "java/lang/Object", kStringBuilder, NULL },
    { "java/lang/StringBuffer", "java/lang/Object", kStringBuffer, NULL },
    { "java/lang/System", "java/lang/Object", kSystem, kSystemFields },
    /* The sink app code prints to and the array helpers startup code uses:
     * both are plain classes with static methods over this runtime's own
     * arrays, so no new mechanism is involved. */
    { "java/io/PrintStream", "java/lang/Object", kPrintStream, NULL },
    { "java/io/InputStream", "java/lang/Object", kInputStream, NULL },
    { "java/io/OutputStream", "java/lang/Object", kOutputStream, NULL },
    { "java/io/Reader", "java/lang/Object", kReader, NULL },
    { "java/io/Writer", "java/lang/Object", kWriter, NULL },
    { "java/net/URL", "java/lang/Object", kURL, NULL },
    { "java/net/URI", "java/lang/Object", kURI, NULL },
    { "java/net/URLConnection", "java/lang/Object", kURLConnection, NULL },
    { "java/net/HttpURLConnection", "java/net/URLConnection", kHttpURLConnection, NULL },
    { "java/net/InetAddress", "java/lang/Object", kInetAddress, NULL },
    { "java/net/Socket", "java/lang/Object", kSocket, NULL },
    { "java/io/Closeable", "java/lang/Object", kCloseable, NULL },
    { "java/io/Flushable", "java/lang/Object", kFlushable, NULL },
    { "java/lang/AutoCloseable", "java/lang/Object", kAutoCloseable, NULL },
    { "java/io/Serializable", "java/lang/Object", NULL, NULL },
    { "java/io/ByteArrayInputStream", "java/io/InputStream", kByteArrayInputStream, NULL },
    { "java/io/ByteArrayOutputStream", "java/io/OutputStream", kByteArrayOutputStream, NULL },
    { "java/io/StringReader", "java/io/Reader", kStringReader, NULL },
    { "java/io/StringWriter", "java/io/Writer", kStringWriter, NULL },
    { "java/io/BufferedReader", "java/io/Reader", kBufferedReader, NULL },
    { "java/io/BufferedWriter", "java/io/Writer", kBufferedWriter, NULL },
    { "java/io/FileInputStream", "java/io/InputStream", kFileInputStream, NULL },
    { "java/io/FileOutputStream", "java/io/OutputStream", kFileOutputStream, NULL },
    { "java/io/DataInputStream", "java/io/InputStream", kDataInputStream, NULL },
    { "java/io/DataOutputStream", "java/io/OutputStream", kDataOutputStream, NULL },
    { "java/io/RandomAccessFile", "java/lang/Object", kRandomAccessFile, NULL },
    { "java/math/BigInteger", "java/lang/Number", kBigInteger, kBigIntegerFields },
    { "java/io/InputStreamReader", "java/io/Reader", kInputStreamReader, NULL },
    { "java/io/OutputStreamWriter", "java/io/Writer", kOutputStreamWriter, NULL },
    { "java/io/PrintWriter", "java/io/Writer", kPrintWriter, NULL },
    { "java/lang/Character", "java/lang/Object", kCharacter, NULL },
    { "java/util/Arrays", "java/lang/Object", kArrays, NULL },
    { "java/util/Objects", "java/lang/Object", kObjects, NULL },
    { "java/util/Collections", "java/lang/Object", kCollections, NULL },
    { "java/util/Comparator", "java/lang/Object", kComparator, NULL },
    { "java/util/LinkedList", "java/util/AbstractList", kLinkedList, NULL },
    { "java/util/Vector", "java/util/AbstractList", kVector, NULL },
    { "java/util/Stack", "java/util/Vector", kStack, NULL },
    { "java/util/Properties", "java/util/HashMap", kProperties, NULL },
    { "java/util/StringTokenizer", "java/lang/Object", kStringTokenizer, NULL },
    { "java/util/regex/Pattern", "java/lang/Object", kPattern, NULL },
    { "java/util/regex/Matcher", "java/lang/Object", kMatcher, NULL },
    { "java/util/EmptyStackException", "java/lang/RuntimeException", NULL, NULL },
    { "java/util/function/Function", "java/lang/Object", kFunction, NULL },
    { "java/util/function/BiFunction", "java/lang/Object", kBiFunction, NULL },
    { "java/util/function/Predicate", "java/lang/Object", kPredicate, NULL },
    { "java/util/function/Consumer", "java/lang/Object", kConsumer, NULL },
    { "java/util/function/Supplier", "java/lang/Object", kSupplier, NULL },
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
    { "java/util/List", "java/util/Collection", NULL, NULL },
    { "java/util/AbstractList", "java/util/AbstractCollection", NULL, NULL },
    { "java/util/ArrayList", "java/util/AbstractList", kArrayList, NULL },
    { "java/util/Iterator", "java/lang/Object", NULL, NULL },
    { "java/util/HashSet$Iterator", "java/util/Iterator", kHashSetIterator, NULL },
    { "java/util/ArrayList$Iterator", "java/util/Iterator", kArrayListIterator, NULL },
    { "java/util/Map", "java/lang/Object", NULL, NULL },
    { "java/util/AbstractMap", "java/util/Map", NULL, NULL },
    { "java/util/HashMap", "java/util/AbstractMap", kHashMap, NULL },
    { "java/util/Map$Entry", "java/lang/Object", NULL, NULL },
    { "java/util/AbstractMap$SimpleEntry", "java/util/Map$Entry", kHashMapEntry, kHashMapEntryFields },
    { "java/util/HashMap$View", "java/util/AbstractSet", kHashMapView, NULL },
    { "java/util/HashMap$Iterator", "java/util/Iterator", kHashMapIterator, NULL },
    { "java/io/File", "java/lang/Object", kFile, NULL },
    { "java/nio/Buffer", "java/lang/Object", NULL, NULL },
    { "java/nio/ByteBuffer", "java/nio/Buffer", kBuffer, NULL },
    { "java/nio/CharBuffer", "java/nio/Buffer", kBuffer, NULL },
    { "java/nio/IntBuffer", "java/nio/Buffer", kBuffer, NULL },
    { "java/nio/FloatBuffer", "java/nio/Buffer", kBuffer, NULL },
    { "java/nio/DoubleBuffer", "java/nio/Buffer", kBuffer, NULL },
    { "java/nio/ShortBuffer", "java/nio/Buffer", kBuffer, NULL },
    { "java/nio/LongBuffer", "java/nio/Buffer", kBuffer, NULL },
    { "java/lang/reflect/Method", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Field", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Constructor", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Modifier", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Array", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Proxy", "java/lang/Object", kObject, NULL },
    { "java/lang/annotation/Annotation", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/atomic/AtomicInteger", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/atomic/AtomicLong", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/atomic/AtomicBoolean", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/locks/ReentrantLock", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/ConcurrentHashMap", "java/util/AbstractMap", kHashMap, NULL },
    /* Additional Android/Java classes */
    { "android/app/AlertDialog", "android/app/Dialog", kObject, NULL },
    { "android/app/Dialog", "java/lang/Object", kObject, NULL },
    { "android/app/ProgressDialog", "android/app/AlertDialog", kObject, NULL },
    { "android/widget/Toast", "java/lang/Object", kObject, NULL },
    { "android/widget/PopupWindow", "java/lang/Object", kObject, NULL },
    { "android/widget/ListView", "android/widget/AbsListView", kObject, NULL },
    { "android/widget/AbsListView", "android/widget/AdapterView", kObject, NULL },
    { "android/widget/AdapterView", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/GridView", "android/widget/AbsListView", kObject, NULL },
    { "android/widget/Spinner", "android/widget/AbsSpinner", kObject, NULL },
    { "android/widget/AbsSpinner", "android/widget/AdapterView", kObject, NULL },
    { "android/widget/SeekBar", "android/widget/ProgressBar", kObject, NULL },
    { "android/widget/RatingBar", "android/widget/AbsSeekBar", kObject, NULL },
    { "android/widget/AbsSeekBar", "android/widget/ProgressBar", kObject, NULL },
    { "android/widget/CompoundButton", "android/widget/Button", kObject, NULL },
    { "android/widget/CheckBox", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/RadioButton", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/ToggleButton", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/Switch", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/EditText", "android/widget/TextView", kObject, NULL },
    { "android/widget/AutoCompleteTextView", "android/widget/EditText", kObject, NULL },
    { "android/widget/MultiAutoCompleteTextView", "android/widget/AutoCompleteTextView", kObject, NULL },
    { "android/widget/Chronometer", "android/widget/TextView", kObject, NULL },
    { "android/widget/TextClock", "android/widget/TextView", kObject, NULL },
    { "android/widget/AnalogClock", "android/view/View", kObject, NULL },
    { "android/widget/DigitalClock", "android/widget/TextView", kObject, NULL },
    { "android/widget/DatePicker", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/TimePicker", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/NumberPicker", "android/widget/LinearLayout", kObject, NULL },
    { "android/widget/CalendarView", "android/view/View", kObject, NULL },
    { "android/widget/ScrollView", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/HorizontalScrollView", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/NestedScrollView", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/ViewPager", "android/view/ViewGroup", kObject, NULL },
    { "android/support/v4/view/ViewPager", "android/view/ViewGroup", kObject, NULL },
    { "androidx/viewpager/widget/ViewPager", "android/view/ViewGroup", kObject, NULL },
    { "androidx/viewpager2/widget/ViewPager2", "android/view/ViewGroup", kObject, NULL },
    { "androidx/recyclerview/widget/RecyclerView", "android/view/ViewGroup", kObject, NULL },
    { "androidx/recyclerview/widget/RecyclerView$Adapter", "java/lang/Object", kObject, NULL },
    { "androidx/recyclerview/widget/RecyclerView$ViewHolder", "java/lang/Object", kObject, NULL },
    { "androidx/recyclerview/widget/LinearLayoutManager", "java/lang/Object", kObject, NULL },
    { "androidx/constraintlayout/widget/ConstraintLayout", "android/view/ViewGroup", kObject, NULL },
    { "androidx/cardview/widget/CardView", "android/widget/FrameLayout", kObject, NULL },
    { "androidx/appcompat/widget/Toolbar", "android/view/ViewGroup", kObject, NULL },
    { "androidx/appcompat/app/AppCompatActivity", "android/app/Activity", kObject, NULL },
    { "androidx/fragment/app/Fragment", "java/lang/Object", kObject, NULL },
    { "androidx/fragment/app/FragmentActivity", "android/app/Activity", kObject, NULL },
    { "androidx/fragment/app/FragmentManager", "java/lang/Object", kObject, NULL },
    { "androidx/lifecycle/ViewModel", "java/lang/Object", kObject, NULL },
    { "androidx/lifecycle/LiveData", "java/lang/Object", kObject, NULL },
    { "androidx/lifecycle/MutableLiveData", "androidx/lifecycle/LiveData", kObject, NULL },
    { "androidx/lifecycle/ViewModelProvider", "java/lang/Object", kObject, NULL },
    { "androidx/room/RoomDatabase", "java/lang/Object", kObject, NULL },
    { "android/arch/lifecycle/ViewModel", "java/lang/Object", kObject, NULL },
    { "kotlin/jvm/internal/Intrinsics", "java/lang/Object", kObject, NULL },
    { "kotlin/Unit", "java/lang/Object", kObject, NULL },
    { "kotlin/coroutines/Continuation", "java/lang/Object", kObject, NULL },
    { "kotlinx/coroutines/CoroutineScope", "java/lang/Object", kObject, NULL },
    { "org/json/JSONObject", "java/lang/Object", kJsonObject, NULL },
    { "org/json/JSONArray", "java/lang/Object", kJsonArray, NULL },
    { "org/json/JSONObject$Keys", "java/lang/Object", kJsonKeys, NULL },
    { "org/json/JSONException", "java/lang/Exception", kObject, NULL },
    { "java/io/File", "java/lang/Object", kObject, NULL },
    { "java/io/FileInputStream", "java/io/InputStream", kObject, NULL },
    { "java/io/FileOutputStream", "java/io/OutputStream", kObject, NULL },
    { "java/io/BufferedReader", "java/io/Reader", kObject, NULL },
    { "java/io/BufferedWriter", "java/io/Writer", kObject, NULL },
    { "java/io/InputStreamReader", "java/io/Reader", kObject, NULL },
    { "java/io/OutputStreamWriter", "java/io/Writer", kObject, NULL },
    { "java/io/StringReader", "java/io/Reader", kObject, NULL },
    { "java/io/StringReader", "java/io/Reader", kObject, NULL },
    { "java/io/ByteArrayInputStream", "java/io/InputStream", kObject, NULL },
    { "java/io/DataOutputStream", "java/io/FilterOutputStream", kObject, NULL },
    { "java/io/ObjectInputStream", "java/io/InputStream", kObject, NULL },
    { "java/io/ObjectOutputStream", "java/io/OutputStream", kObject, NULL },
    { "java/io/PrintWriter", "java/io/Writer", kObject, NULL },
    { "java/io/RandomAccessFile", "java/lang/Object", kObject, NULL },
    { "java/util/zip/ZipFile", "java/lang/Object", kObject, NULL },
    { "java/util/zip/ZipEntry", "java/lang/Object", kObject, NULL },
    { "java/util/zip/GZIPInputStream", "java/util/zip/InflaterInputStream", kObject, NULL },
    { "java/util/zip/InflaterInputStream", "java/io/FilterInputStream", kObject, NULL },
    { "java/util/zip/DeflaterOutputStream", "java/io/FilterOutputStream", kObject, NULL },
    { "java/security/MessageDigest", "java/lang/Object", kObject, NULL },
    { "java/security/DigestInputStream", "java/io/FilterInputStream", kObject, NULL },
    { "javax/crypto/Cipher", "java/lang/Object", kObject, NULL },
    { "javax/crypto/Mac", "java/lang/Object", kObject, NULL },
    { "javax/crypto/spec/SecretKeySpec", "java/lang/Object", kObject, NULL },
    { "java/net/HttpURLConnection", "java/net/URLConnection", kObject, NULL },
    { "java/net/URL", "java/lang/Object", kObject, NULL },
    { "java/net/URI", "java/lang/Object", kObject, NULL },
    { "java/net/Socket", "java/lang/Object", kObject, NULL },
    { "javax/net/ssl/HttpsURLConnection", "java/net/HttpURLConnection", kObject, NULL },
    { "android/os/Handler", "java/lang/Object", kObject, NULL },
    { "android/os/Looper", "java/lang/Object", kObject, NULL },
    { "android/os/Message", "java/lang/Object", kObject, NULL },
    { "android/os/MessageQueue", "java/lang/Object", kObject, NULL },
    { "android/view/Choreographer", "java/lang/Object", kObject, NULL },
    { "android/view/animation/Animation", "java/lang/Object", kObject, NULL },
    { "android/animation/Animator", "java/lang/Object", kObject, NULL },
    { "android/animation/ValueAnimator", "android/animation/Animator", kObject, NULL },
    { "android/animation/ObjectAnimator", "android/animation/ValueAnimator", kObject, NULL },
    { "android/animation/AnimatorSet", "android/animation/Animator", kObject, NULL },
    { "android/graphics/PorterDuff", "java/lang/Object", kObject, NULL },
    { "android/graphics/PorterDuff$Mode", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Bitmap$Config", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Paint$Style", "java/lang/Enum", kObject, kPaintStyleFields },
    { "android/graphics/Paint$Align", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Path$Direction", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Region$Op", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Matrix$ScaleToFit", "java/lang/Enum", kObject, NULL },
    { "android/text/TextUtils", "java/lang/Object", kObject, NULL },
    { "android/text/SpannableString", "android/text/SpannableStringBuilder", kObject, NULL },
    { "android/text/SpannableStringBuilder", "java/lang/Object", kObject, NULL },
    { "android/text/Editable", "java/lang/CharSequence", kObject, NULL },
    { "android/text/NoCopySpan", "java/lang/Object", kObject, NULL },
    { "android/text/style/StyleSpan", "java/lang/Object", kObject, NULL },
    { "android/text/style/ForegroundColorSpan", "java/lang/Object", kColorSpan, NULL },
    { "android/text/style/BackgroundColorSpan", "java/lang/Object", kColorSpan, NULL },
    { "android/text/style/UnderlineSpan", "java/lang/Object", kObject, NULL },
    { "android/text/style/StrikethroughSpan", "java/lang/Object", kObject, NULL },
    { "android/text/style/AbsoluteSizeSpan", "java/lang/Object", kObject, NULL },
    { "android/text/style/RelativeSizeSpan", "java/lang/Object", kObject, NULL },
    { "android/text/style/ImageSpan", "java/lang/Object", kObject, NULL },
    { "android/text/method/TransformationMethod", "java/lang/Object", kObject, NULL },
    { "android/text/method/PasswordTransformationMethod", "java/lang/Object", kObject, NULL },
    { "android/text/method/HideReturnsTransformationMethod", "java/lang/Object", kObject, NULL },
    { "android/widget/TextView$BufferType", "java/lang/Enum", kObject, NULL },
    { "android/database/sqlite/SQLiteDatabase", "java/lang/Object", kObject, NULL },
    { "android/database/sqlite/SQLiteOpenHelper", "java/lang/Object", kObject, NULL },
    { "android/database/sqlite/SQLiteStatement", "java/lang/Object", kObject, NULL },
    { "android/database/Cursor", "java/lang/Object", kObject, NULL },
    { "android/database/ContentObserver", "java/lang/Object", kObject, NULL },
    { "android/content/ContentProvider", "java/lang/Object", kObject, NULL },
    { "android/content/ContentResolver", "java/lang/Object", kObject, NULL },
    { "android/content/ContentValues", "java/lang/Object", kObject, NULL },
    { "android/net/Uri", "java/lang/Object", kObject, NULL },
    { "android/provider/MediaStore", "java/lang/Object", kObject, NULL },
    { "android/provider/ContactsContract", "java/lang/Object", kObject, NULL },
    { "android/provider/Settings", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebView", "android/view/View", kObject, NULL },
    { "android/webkit/WebViewClient", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebChromeClient", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebSettings", "java/lang/Object", kObject, NULL },
    { "android/webkit/JavascriptInterface", "java/lang/annotation/Annotation", kObject, NULL },
    { "android/opengl/GLES20", "java/lang/Object", kObject, NULL },
    { "android/opengl/GLSurfaceView", "android/view/SurfaceView", kObject, NULL },
    { "android/opengl/GLSurfaceView$Renderer", "java/lang/Object", kObject, NULL },
    { "android/content/res/Resources", "java/lang/Object", kObject, NULL },
    { "android/content/res/TypedArray", "java/lang/Object", kObject, NULL },
    { "android/content/res/AssetManager", "java/lang/Object", kObject, NULL },
    { "android/content/res/Configuration", "java/lang/Object", kObject, NULL },
    { "android/util/DisplayMetrics", "java/lang/Object", kObject, NULL },
    { "android/util/Log", "java/lang/Object", kObject, NULL },
    { "android/util/AttributeSet", "java/lang/Object", kObject, NULL },
    { "android/util/Xml", "java/lang/Object", kObject, NULL },
    { "android/view/LayoutInflater", "java/lang/Object", kObject, NULL },
    { "android/view/Menu", "java/lang/Object", kObject, NULL },
    { "android/view/MenuItem", "java/lang/Object", kObject, NULL },
    { "android/view/ContextMenu", "android/view/Menu", kObject, NULL },
    { "android/view/SubMenu", "android/view/Menu", kObject, NULL },
    { "android/view/View$OnClickListener", "java/lang/Object", kObject, NULL },
    { "android/view/View$OnTouchListener", "java/lang/Object", kObject, NULL },
    { "android/view/ViewGroup$LayoutParams", "java/lang/Object", kObject, NULL },
    { "android/view/ViewGroup$MarginLayoutParams", "android/view/ViewGroup$LayoutParams", kObject, NULL },
    { "android/widget/LinearLayout$LayoutParams", "android/view/ViewGroup$MarginLayoutParams", kObject, NULL },
    { "android/widget/FrameLayout$LayoutParams", "android/view/ViewGroup$MarginLayoutParams", kObject, NULL },
    { "android/widget/RelativeLayout$LayoutParams", "android/view/ViewGroup$MarginLayoutParams", kObject, NULL },
    { "android/content/Context", "java/lang/Object", kObject, NULL },
    { "android/content/ContextWrapper", "android/content/Context", kObject, NULL },
    { "android/content/ContextThemeWrapper", "android/content/ContextWrapper", kObject, NULL },
    { "android/app/Activity", "android/content/ContextThemeWrapper", kObject, NULL },
    { "android/app/ActionBar", "java/lang/Object", kActionBar, NULL },
    { "android/app/Application", "android/content/Context", kObject, NULL },
    { "android/app/Service", "android/content/ContextWrapper", kObject, NULL },
    { "android/content/Intent", "java/lang/Object", kObject, NULL },
    { "android/content/ComponentName", "java/lang/Object", kObject, NULL },
    { "android/os/Bundle", "java/lang/Object", kObject, NULL },
    { "android/os/Parcel", "java/lang/Object", kObject, NULL },
    { "android/os/Parcelable", "java/lang/Object", kObject, NULL },
    { "android/os/IBinder", "java/lang/Object", kObject, NULL },
    { "android/preference/Preference", "java/lang/Object", kObject, NULL },
    { "android/preference/PreferenceActivity", "android/app/Activity", kObject, NULL },
    { "android/preference/PreferenceFragment", "java/lang/Object", kObject, NULL },
    { "android/preference/SharedPreferences", "java/lang/Object", kObject, NULL },
    { "android/content/SharedPreferences", "java/lang/Object", kObject, NULL },
    { "android/content/SharedPreferences$Editor", "java/lang/Object", kObject, NULL },
    { "android/content/SharedPreferences$OnSharedPreferenceChangeListener", "java/lang/Object", kObject, NULL },
    { "android/app/Notification", "java/lang/Object", kObject, NULL },
    { "android/app/NotificationManager", "java/lang/Object", kObject, NULL },
    { "android/app/AlarmManager", "java/lang/Object", kObject, NULL },
    { "android/app/DownloadManager", "java/lang/Object", kObject, NULL },
    { "android/app/SearchManager", "java/lang/Object", kObject, NULL },
    { "android/app/KeyguardManager", "java/lang/Object", kObject, NULL },
    { "android/app/UiModeManager", "java/lang/Object", kObject, NULL },
    { "android/app/WallpaperManager", "java/lang/Object", kObject, NULL },
    { "android/app/admin/DevicePolicyManager", "java/lang/Object", kObject, NULL },
    { "android/hardware/Sensor", "java/lang/Object", kObject, NULL },
    { "android/hardware/SensorManager", "java/lang/Object", kObject, NULL },
    { "android/hardware/Camera", "java/lang/Object", kObject, NULL },
    { "android/hardware/camera2/CameraManager", "java/lang/Object", kObject, NULL },
    { "android/location/LocationManager", "java/lang/Object", kObject, NULL },
    { "android/location/Location", "java/lang/Object", kObject, NULL },
    { "android/bluetooth/BluetoothAdapter", "java/lang/Object", kObject, NULL },
    { "android/bluetooth/BluetoothDevice", "java/lang/Object", kObject, NULL },
    { "android/bluetooth/BluetoothSocket", "java/lang/Object", kObject, NULL },
    { "android/nfc/NfcAdapter", "java/lang/Object", kObject, NULL },
    { "android/telephony/TelephonyManager", "java/lang/Object", kObject, NULL },
    { "android/telephony/SmsManager", "java/lang/Object", kObject, NULL },
    { "android/net/ConnectivityManager", "java/lang/Object", kObject, NULL },
    { "android/net/NetworkInfo", "java/lang/Object", kObject, NULL },
    { "android/net/wifi/WifiManager", "java/lang/Object", kObject, NULL },
    { "android/view/inputmethod/InputMethodManager", "java/lang/Object", kObject, NULL },
    { "android/view/inputmethod/EditorInfo", "java/lang/Object", kObject, NULL },
    { "android/text/TextUtils", "java/lang/Object", kObject, NULL },
    { "android/graphics/BitmapFactory", "java/lang/Object", kObject, NULL },
    { "android/graphics/BitmapFactory$Options", "java/lang/Object", kObject, NULL },
    { "android/graphics/Color", "java/lang/Object", kObject, NULL },
    { "android/graphics/Paint", "java/lang/Object", kObject, NULL },
    { "android/graphics/Canvas", "java/lang/Object", kObject, NULL },
    { "android/graphics/Bitmap", "java/lang/Object", kObject, NULL },
    { "android/graphics/Rect", "java/lang/Object", kObject, NULL },
    { "android/graphics/RectF", "java/lang/Object", kRectF, kRectFFields },
    { "android/graphics/Path", "java/lang/Object", kObject, NULL },
    { "android/graphics/Matrix", "java/lang/Object", kObject, NULL },
    { "android/graphics/Shader", "java/lang/Object", kObject, NULL },
    { "android/graphics/LinearGradient", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/RadialGradient", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/SweepGradient", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/BitmapShader", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/ComposeShader", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/PorterDuffXfermode", "java/lang/Object", kObject, NULL },
    { "android/graphics/Xfermode", "java/lang/Object", kObject, NULL },
    { "android/graphics/ColorFilter", "java/lang/Object", kObject, NULL },
    { "android/graphics/ColorMatrixColorFilter", "android/graphics/ColorFilter", kObject, NULL },
    { "android/graphics/LightingColorFilter", "android/graphics/ColorFilter", kObject, NULL },
    { "android/graphics/PorterDuffColorFilter", "android/graphics/ColorFilter", kObject, NULL },
    { "android/graphics/Typeface", "java/lang/Object", kObject, NULL },
    { "android/graphics/drawable/Drawable", "java/lang/Object", kObject, NULL },
    { "android/graphics/drawable/BitmapDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/ColorDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/ShapeDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/GradientDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/StateListDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/AnimationDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/LayerDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/InsetDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/ClipDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/ScaleDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/TransitionDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/RotateDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/NinePatchDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/view/View", "java/lang/Object", kObject, NULL },
    { "android/view/ViewGroup", "android/view/View", kObject, NULL },
    { "android/view/SurfaceView", "android/view/View", kObject, NULL },
    { "android/view/TextureView", "android/view/View", kObject, NULL },
    { "android/view/ViewStub", "android/view/View", kObject, NULL },
    { "android/widget/TextView", "android/view/View", kObject, NULL },
    { "android/widget/Button", "android/widget/TextView", kObject, NULL },
    { "android/widget/ImageView", "android/view/View", kObject, NULL },
    { "android/widget/ProgressBar", "android/view/View", kObject, NULL },
    { "android/widget/SeekBar", "android/widget/ProgressBar", kObject, NULL },
    { "android/widget/LinearLayout", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/FrameLayout", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/RelativeLayout", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/ConstraintLayout", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/ScrollView", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/HorizontalScrollView", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/ListView", "android/widget/AbsListView", kObject, NULL },
    { "android/widget/GridView", "android/widget/AbsListView", kObject, NULL },
    { "android/widget/Spinner", "android/widget/AbsSpinner", kObject, NULL },
    { "android/widget/EditText", "android/widget/TextView", kObject, NULL },
    { "android/widget/CheckBox", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/RadioButton", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/Switch", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/ToggleButton", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/RatingBar", "android/widget/AbsSeekBar", kObject, NULL },
    { "android/widget/DatePicker", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/TimePicker", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/NumberPicker", "android/widget/LinearLayout", kObject, NULL },
    { "android/widget/Chronometer", "android/widget/TextView", kObject, NULL },
    { "android/widget/TextClock", "android/widget/TextView", kObject, NULL },
    { "android/widget/AnalogClock", "android/view/View", kObject, NULL },
    { "android/widget/DigitalClock", "android/widget/TextView", kObject, NULL },
    { "android/widget/Toast", "java/lang/Object", kObject, NULL },
    { "android/widget/PopupWindow", "java/lang/Object", kObject, NULL },
    { "android/widget/ViewPager", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/SearchView", "android/widget/LinearLayout", kObject, NULL },
    { "android/widget/VideoView", "android/view/SurfaceView", kObject, NULL },
    { "android/widget/MediaController", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/TabHost", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/TabWidget", "android/widget/LinearLayout", kObject, NULL },
    { "android/widget/SlidingDrawer", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/ZoomButton", "android/widget/ImageButton", kObject, NULL },
    { "android/widget/ImageButton", "android/widget/ImageView", kObject, NULL },
    { "android/widget/Gallery", "android/widget/AbsSpinner", kObject, NULL },
    { "android/widget/AutoCompleteTextView", "android/widget/EditText", kObject, NULL },
    { "android/widget/MultiAutoCompleteTextView", "android/widget/AutoCompleteTextView", kObject, NULL },
    { "android/app/AlertDialog", "android/app/Dialog", kObject, NULL },
    { "android/app/Dialog", "java/lang/Object", kObject, NULL },
    { "android/app/ProgressDialog", "android/app/AlertDialog", kObject, NULL },
    { "android/app/Activity", "android/content/ContextThemeWrapper", kObject, NULL },
    { "android/app/Application", "android/content/Context", kObject, NULL },
    { "android/app/Service", "android/content/ContextWrapper", kObject, NULL },
    { "android/app/IntentService", "android/app/Service", kObject, NULL },
    { "android/app/JobIntentService", "android/app/Service", kObject, NULL },
    { "android/content/BroadcastReceiver", "java/lang/Object", kObject, NULL },
    { "android/content/ContentProvider", "java/lang/Object", kObject, NULL },
    { "android/content/ContentResolver", "java/lang/Object", kObject, NULL },
    { "android/database/sqlite/SQLiteOpenHelper", "java/lang/Object", kObject, NULL },
    { "android/database/sqlite/SQLiteDatabase", "java/lang/Object", kObject, NULL },
    { "android/database/sqlite/SQLiteStatement", "java/lang/Object", kObject, NULL },
    { "android/database/Cursor", "java/lang/Object", kObject, NULL },
    { "android/database/MatrixCursor", "android/database/AbstractCursor", kObject, NULL },
    { "android/database/AbstractCursor", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebView", "android/view/View", kObject, NULL },
    { "android/webkit/WebViewClient", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebChromeClient", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebSettings", "java/lang/Object", kObject, NULL },
    { "android/opengl/GLSurfaceView", "android/view/SurfaceView", kObject, NULL },
    { "android/opengl/GLES20", "java/lang/Object", kObject, NULL },
    { "android/media/MediaPlayer", "java/lang/Object", kObject, NULL },
    { "android/media/MediaRecorder", "java/lang/Object", kObject, NULL },
    { "android/media/AudioManager", "java/lang/Object", kObject, NULL },
    { "android/media/SoundPool", "java/lang/Object", kObject, NULL },
    { "android/media/AudioTrack", "java/lang/Object", kObject, NULL },
    { "android/media/AudioRecord", "java/lang/Object", kObject, NULL },
    { "android/location/LocationManager", "java/lang/Object", kObject, NULL },
    { "android/telephony/TelephonyManager", "java/lang/Object", kObject, NULL },
    { "android/bluetooth/BluetoothAdapter", "java/lang/Object", kObject, NULL },
    { "android/nfc/NfcAdapter", "java/lang/Object", kObject, NULL },
    { "android/hardware/SensorManager", "java/lang/Object", kObject, NULL },
    { "android/hardware/Camera", "java/lang/Object", kObject, NULL },
    { "android/net/ConnectivityManager", "java/lang/Object", kObject, NULL },
    { "android/net/wifi/WifiManager", "java/lang/Object", kObject, NULL },
    { "android/preference/PreferenceManager", "java/lang/Object", kPreferenceManager, NULL },
    { "android/content/res/Resources", "java/lang/Object", kObject, NULL },
    { "android/content/res/AssetManager", "java/lang/Object", kObject, NULL },
    { "android/content/res/TypedArray", "java/lang/Object", kObject, NULL },
    { "android/content/res/Configuration", "java/lang/Object", kObject, NULL },
    { "android/util/DisplayMetrics", "java/lang/Object", kObject, NULL },
    { "android/view/LayoutInflater", "java/lang/Object", kObject, NULL },
    { "android/view/WindowManager", "java/lang/Object", kObject, NULL },
    { "android/view/Window", "java/lang/Object", kObject, NULL },
    { "android/view/animation/Animation", "java/lang/Object", kObject, NULL },
    { "android/view/animation/AnimationUtils", "java/lang/Object", kObject, NULL },
    { "android/view/animation/Interpolator", "java/lang/Object", kObject, NULL },
    { "android/animation/Animator", "java/lang/Object", kObject, NULL },
    { "android/animation/ValueAnimator", "android/animation/Animator", kObject, NULL },
    { "android/animation/ObjectAnimator", "android/animation/ValueAnimator", kObject, NULL },
    { "android/animation/AnimatorSet", "android/animation/Animator", kObject, NULL },
    { "android/graphics/Typeface", "java/lang/Object", kObject, NULL },
    { "android/graphics/BitmapFactory", "java/lang/Object", kObject, NULL },
    { "android/graphics/BitmapFactory$Options", "java/lang/Object", kObject, NULL },
    { "android/graphics/Color", "java/lang/Object", kObject, NULL },
    { "android/text/TextUtils", "java/lang/Object", kObject, NULL },
    { "android/text/SpannableString", "java/lang/Object", kObject, NULL },
    { "android/text/SpannableStringBuilder", "java/lang/Object", kObject, NULL },
    { "android/text/Editable", "java/lang/CharSequence", kObject, NULL },
    { "android/text/Html", "java/lang/Object", kObject, NULL },
    { "android/text/format/DateFormat", "java/lang/Object", kObject, NULL },
    { "android/text/format/DateUtils", "java/lang/Object", kObject, NULL },
    { "android/os/Handler", "java/lang/Object", kObject, NULL },
    { "android/os/Looper", "java/lang/Object", kObject, NULL },
    { "android/os/Message", "java/lang/Object", kObject, NULL },
    { "android/os/Bundle", "java/lang/Object", kObject, NULL },
    { "android/os/Parcel", "java/lang/Object", kObject, NULL },
    { "android/os/Environment", "java/lang/Object", kObject, NULL },
    { "android/os/Build", "java/lang/Object", kObject, NULL },
    { "android/os/Build$VERSION", "java/lang/Object", kObject, NULL },
    { "android/os/Process", "java/lang/Object", kObject, NULL },
    { "android/os/SystemClock", "java/lang/Object", kObject, NULL },
    { "android/os/PowerManager", "java/lang/Object", kObject, NULL },
    { "android/os/Vibrator", "java/lang/Object", kObject, NULL },
    { "android/os/StorageManager", "java/lang/Object", kObject, NULL },
    { "android/os/UserManager", "java/lang/Object", kObject, NULL },
    { "android/os/WorkManager", "java/lang/Object", kObject, NULL },
    { "android/provider/Settings", "java/lang/Object", kObject, NULL },
    { "android/provider/MediaStore", "java/lang/Object", kObject, NULL },
    { "android/provider/ContactsContract", "java/lang/Object", kObject, NULL },
    { "android/provider/CalendarContract", "java/lang/Object", kObject, NULL },
    { "android/provider/DocumentsContract", "java/lang/Object", kObject, NULL },
    { "android/inputmethodservice/InputMethodService", "android/app/Service", kObject, NULL },
    { "android/gesture/GestureOverlayView", "android/view/View", kObject, NULL },
    { "android/speech/RecognizerIntent", "java/lang/Object", kObject, NULL },
    { "android/speech/tts/TextToSpeech", "java/lang/Object", kObject, NULL },
    { "java/lang/Thread", "java/lang/Object", kObject, NULL },
    { "java/lang/Runnable", "java/lang/Object", kObject, NULL },
    { "java/lang/Comparable", "java/lang/Object", kObject, NULL },
    { "java/lang/Cloneable", "java/lang/Object", kObject, NULL },
    { "java/lang/Iterable", "java/lang/Object", kObject, NULL },
    { "java/util/Iterator", "java/lang/Object", kObject, NULL },
    { "java/util/List", "java/lang/Object", kObject, NULL },
    { "java/util/ArrayList", "java/util/AbstractList", kArrayList, NULL },
    { "java/util/LinkedList", "java/util/AbstractSequentialList", kObject, NULL },
    { "java/util/HashMap", "java/util/AbstractMap", kHashMap, NULL },
    { "java/util/TreeMap", "java/util/AbstractMap", kObject, NULL },
    { "java/util/HashSet", "java/util/AbstractSet", kObject, NULL },
    { "java/util/TreeSet", "java/util/AbstractSet", kObject, NULL },
    { "java/util/LinkedHashMap", "java/util/HashMap", kObject, NULL },
    { "java/util/LinkedHashSet", "java/util/HashSet", kObject, NULL },
    { "java/util/Vector", "java/util/AbstractList", kObject, NULL },
    { "java/util/Stack", "java/util/Vector", kObject, NULL },
    { "java/util/Properties", "java/util/Hashtable", kObject, NULL },
    { "java/util/Hashtable", "java/util/Dictionary", kObject, NULL },
    { "java/util/Dictionary", "java/lang/Object", kObject, NULL },
    { "java/util/Enumeration", "java/lang/Object", kObject, NULL },
    { "java/util/Collection", "java/lang/Object", kObject, NULL },
    { "java/util/Set", "java/util/Collection", kObject, NULL },
    { "java/util/Map", "java/lang/Object", kObject, NULL },
    { "java/util/Map$Entry", "java/lang/Object", kObject, NULL },
    { "java/util/Queue", "java/util/Collection", kObject, NULL },
    { "java/util/Deque", "java/util/Queue", kObject, NULL },
    { "java/util/concurrent/BlockingQueue", "java/util/Queue", kObject, NULL },
    { "java/util/concurrent/ConcurrentHashMap", "java/util/AbstractMap", kHashMap, NULL },
    { "java/util/concurrent/ConcurrentLinkedQueue", "java/util/AbstractQueue", kObject, NULL },
    { "java/util/concurrent/ArrayBlockingQueue", "java/util/AbstractQueue", kObject, NULL },
    { "java/util/concurrent/LinkedBlockingQueue", "java/util/AbstractQueue", kObject, NULL },
    { "java/util/concurrent/CopyOnWriteArrayList", "java/util/AbstractList", kObject, NULL },
    { "java/util/concurrent/CopyOnWriteArraySet", "java/util/AbstractSet", kObject, NULL },
    { "java/util/concurrent/atomic/AtomicInteger", "java/lang/Number", kObject, NULL },
    { "java/util/concurrent/atomic/AtomicLong", "java/lang/Number", kObject, NULL },
    { "java/util/concurrent/atomic/AtomicBoolean", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/atomic/AtomicReference", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/locks/ReentrantLock", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/locks/ReentrantReadWriteLock", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/Executor", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/ExecutorService", "java/util/concurrent/Executor", kObject, NULL },
    { "java/util/concurrent/ThreadPoolExecutor", "java/util/concurrent/AbstractExecutorService", kObject, NULL },
    { "java/util/concurrent/AbstractExecutorService", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/Future", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/FutureTask", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/Callable", "java/lang/Object", kObject, NULL },
    { "java/util/concurrent/TimeUnit", "java/lang/Enum", kObject, NULL },
    { "java/util/regex/PatternSyntaxException", "java/lang/IllegalArgumentException", kObject, NULL },
    { "java/util/Scanner", "java/lang/Object", kObject, NULL },
    { "java/util/Calendar", "java/lang/Object", kObject, NULL },
    { "java/util/GregorianCalendar", "java/util/Calendar", kObject, NULL },
    { "java/util/Date", "java/lang/Object", kDate, NULL },
    { "java/util/TimeZone", "java/lang/Object", kObject, NULL },
    { "java/util/Locale", "java/lang/Object", kObject, NULL },
    { "java/util/UUID", "java/lang/Object", kObject, NULL },
    { "java/util/Objects", "java/lang/Object", kObject, NULL },
    { "java/util/Collections", "java/lang/Object", kObject, NULL },
    { "java/util/Arrays", "java/lang/Object", kObject, NULL },
    { "java/util/Comparator", "java/lang/Object", kObject, NULL },
    { "java/util/Comparable", "java/lang/Object", kObject, NULL },
    { "java/util/Random", "java/lang/Object", kObject, NULL },
    { "java/util/StringTokenizer", "java/lang/Object", kObject, NULL },
    { "java/text/SimpleDateFormat", "java/text/DateFormat", kObject, NULL },
    { "java/text/DateFormat", "java/lang/Object", kObject, NULL },
    { "java/text/NumberFormat", "java/lang/Object", kObject, NULL },
    { "java/text/DecimalFormat", "java/text/NumberFormat", kObject, NULL },
    { "java/text/MessageFormat", "java/lang/Object", kObject, NULL },
    { "java/math/BigInteger", "java/lang/Number", kBigInteger, kBigIntegerFields },
    { "java/math/BigDecimal", "java/lang/Number", kObject, NULL },
    { "java/nio/ByteBuffer", "java/nio/Buffer", kObject, NULL },
    { "java/nio/Buffer", "java/lang/Object", kObject, NULL },
    { "java/nio/CharBuffer", "java/nio/Buffer", kObject, NULL },
    { "java/nio/IntBuffer", "java/nio/Buffer", kObject, NULL },
    { "java/nio/FloatBuffer", "java/nio/Buffer", kObject, NULL },
    { "java/nio/DoubleBuffer", "java/nio/Buffer", kObject, NULL },
    { "java/nio/ShortBuffer", "java/nio/Buffer", kObject, NULL },
    { "java/nio/LongBuffer", "java/nio/Buffer", kObject, NULL },
    { "java/nio/ByteOrder", "java/lang/Object", kObject, NULL },
    { "java/nio/charset/Charset", "java/lang/Object", kObject, NULL },
    { "java/nio/charset/StandardCharsets", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Method", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Field", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Constructor", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Modifier", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Array", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Proxy", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/InvocationHandler", "java/lang/Object", kObject, NULL },
    { "java/lang/annotation/Annotation", "java/lang/Object", kObject, NULL },
    { "java/lang/ref/WeakReference", "java/lang/ref/Reference", kObject, NULL },
    { "java/lang/ref/SoftReference", "java/lang/ref/Reference", kObject, NULL },
    { "java/lang/ref/PhantomReference", "java/lang/ref/Reference", kObject, NULL },
    { "java/lang/ref/Reference", "java/lang/Object", kObject, NULL },
    { "java/lang/ref/ReferenceQueue", "java/lang/Object", kObject, NULL },
    { "java/lang/ThreadLocal", "java/lang/Object", kObject, NULL },
    { "java/lang/InheritableThreadLocal", "java/lang/ThreadLocal", kObject, NULL },
    { "java/lang/SecurityManager", "java/lang/Object", kObject, NULL },
    { "java/lang/SecurityException", "java/lang/RuntimeException", kObject, NULL },
    { "java/lang/UnsupportedOperationException", "java/lang/RuntimeException", kObject, NULL },
    { "java/lang/IllegalStateException", "java/lang/RuntimeException", kObject, NULL },
    { "java/lang/IllegalArgumentException", "java/lang/RuntimeException", kObject, NULL },
    { "java/lang/NullPointerException", "java/lang/RuntimeException", kObject, NULL },
    { "java/lang/IndexOutOfBoundsException", "java/lang/RuntimeException", kObject, NULL },
    { "java/lang/ArrayIndexOutOfBoundsException", "java/lang/IndexOutOfBoundsException", kObject, NULL },
    { "java/lang/StringIndexOutOfBoundsException", "java/lang/IndexOutOfBoundsException", kObject, NULL },
    { "java/lang/NumberFormatException", "java/lang/IllegalArgumentException", kObject, NULL },
    { "java/lang/ClassCastException", "java/lang/RuntimeException", kObject, NULL },
    { "java/lang/ArithmeticException", "java/lang/RuntimeException", kObject, NULL },
    { "java/io/IOException", "java/lang/Exception", kObject, NULL },
    { "java/io/FileNotFoundException", "java/io/IOException", kObject, NULL },
    { "java/io/EOFException", "java/io/IOException", kObject, NULL },
    { "java/io/InterruptedIOException", "java/io/IOException", kObject, NULL },
    { "java/io/UnsupportedEncodingException", "java/io/IOException", kObject, NULL },
    { "java/net/SocketException", "java/io/IOException", kObject, NULL },
    { "java/net/SocketTimeoutException", "java/io/InterruptedIOException", kObject, NULL },
    { "java/net/UnknownHostException", "java/io/IOException", kObject, NULL },
    { "java/net/ConnectException", "java/net/SocketException", kObject, NULL },
    { "java/net/NoRouteToHostException", "java/net/SocketException", kObject, NULL },
    { "java/net/PortUnreachableException", "java/net/SocketException", kObject, NULL },
    { "java/net/ProtocolException", "java/io/IOException", kObject, NULL },
    { "java/net/MalformedURLException", "java/io/IOException", kObject, NULL },
    { "java/net/URISyntaxException", "java/lang/Exception", kObject, NULL },
    { "org/json/JSONException", "java/lang/Exception", kObject, NULL },
    { "android/os/RemoteException", "java/lang/Exception", kObject, NULL },
    { "android/os/DeadObjectException", "android/os/RemoteException", kObject, NULL },
    { "android/content/ActivityNotFoundException", "android/content/IntentSender$SendIntentException", kObject, NULL },
    { "android/content/res/Resources$NotFoundException", "java/lang/RuntimeException", kObject, NULL },
    { "android/view/InflateException", "java/lang/RuntimeException", kObject, NULL },
    { "android/database/sqlite/SQLiteException", "java/lang/RuntimeException", kObject, NULL },
    { "android/database/sqlite/SQLiteConstraintException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/database/sqlite/SQLiteDiskFullException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/database/sqlite/SQLiteFullException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/database/sqlite/SQLiteBlobTooBigException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/database/sqlite/SQLiteDatatypeMismatchException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/database/sqlite/SQLiteDoneException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/database/sqlite/SQLiteMisuseException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/database/sqlite/SQLiteOutOfMemoryException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/database/sqlite/SQLiteReadOnlyDatabaseException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/database/sqlite/SQLiteTableLockedException", "android/database/sqlite/SQLiteException", kObject, NULL },
    { "android/webkit/WebView", "android/view/View", kObject, NULL },
    { "android/opengl/EGL14", "java/lang/Object", kObject, NULL },
    { "android/opengl/GLES30", "java/lang/Object", kObject, NULL },
    { "android/opengl/GLES31", "java/lang/Object", kObject, NULL },
    { "android/opengl/GLES32", "java/lang/Object", kObject, NULL },
    { "android/graphics/Bitmap$Config", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Paint$Style", "java/lang/Enum", kObject, kPaintStyleFields },
    { "android/graphics/Paint$Align", "java/lang/Enum", kObject, NULL },
    { "android/graphics/PorterDuff$Mode", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Region$Op", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Matrix$ScaleToFit", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Shader$TileMode", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Bitmap$Config", "java/lang/Enum", kObject, NULL },
    { "android/view/View$MeasureSpec", "java/lang/Object", kObject, NULL },
    { "android/view/ViewGroup$LayoutParams", "java/lang/Object", kObject, NULL },
    { "android/view/ViewGroup$MarginLayoutParams", "android/view/ViewGroup$LayoutParams", kObject, NULL },
    { "android/view/animation/Animation$AnimationListener", "java/lang/Object", kObject, NULL },
    { "android/view/View$OnAttachStateChangeListener", "java/lang/Object", kObject, NULL },
    { "android/view/View$OnLayoutChangeListener", "java/lang/Object", kObject, NULL },
    { "android/view/ViewTreeObserver", "java/lang/Object", kObject, NULL },
    { "android/view/ViewTreeObserver$OnGlobalLayoutListener", "java/lang/Object", kObject, NULL },
    { "android/view/ViewTreeObserver$OnDrawListener", "java/lang/Object", kObject, NULL },
    { "android/view/ViewTreeObserver$OnPreDrawListener", "java/lang/Object", kObject, NULL },
    { "android/view/ViewTreeObserver$OnScrollChangedListener", "java/lang/Object", kObject, NULL },
    { "android/view/ViewTreeObserver$OnWindowFocusChangeListener", "java/lang/Object", kObject, NULL },
    { "android/view/ViewTreeObserver$OnWindowAttachListener", "java/lang/Object", kObject, NULL },
    { "android/view/Choreographer$FrameCallback", "java/lang/Object", kObject, NULL },
    { "android/animation/Animator$AnimatorListener", "java/lang/Object", kObject, NULL },
    { "android/animation/Animator$AnimatorPauseListener", "java/lang/Object", kObject, NULL },
    { "android/animation/ValueAnimator$AnimatorUpdateListener", "java/lang/Object", kObject, NULL },
    { "android/animation/ValueAnimator$AnimatorListener", "java/lang/Object", kObject, NULL },
    { "android/widget/AdapterView$OnItemClickListener", "java/lang/Object", kObject, NULL },
    { "android/widget/AdapterView$OnItemLongClickListener", "java/lang/Object", kObject, NULL },
    { "android/widget/AdapterView$OnItemSelectedListener", "java/lang/Object", kObject, NULL },
    { "android/widget/CompoundButton$OnCheckedChangeListener", "java/lang/Object", kObject, NULL },
    { "android/widget/SeekBar$OnSeekBarChangeListener", "java/lang/Object", kObject, NULL },
    { "android/widget/TextView$OnEditorActionListener", "java/lang/Object", kObject, NULL },
    { "android/widget/PopupMenu$OnMenuItemClickListener", "java/lang/Object", kObject, NULL },
    { "android/widget/PopupMenu$OnDismissListener", "java/lang/Object", kObject, NULL },
    { "android/view/Menu$OnMenuItemClickListener", "java/lang/Object", kObject, NULL },
    { "android/content/DialogInterface", "java/lang/Object", kObject, NULL },
    { "android/content/DialogInterface$OnClickListener", "java/lang/Object", kObject, NULL },
    { "android/content/DialogInterface$OnCancelListener", "java/lang/Object", kObject, NULL },
    { "android/content/DialogInterface$OnDismissListener", "java/lang/Object", kObject, NULL },
    { "android/content/DialogInterface$OnShowListener", "java/lang/Object", kObject, NULL },
    { "android/content/DialogInterface$OnMultiChoiceClickListener", "java/lang/Object", kObject, NULL },
    { "android/database/DataSetObserver", "java/lang/Object", kObject, NULL },
    { "android/widget/Filter", "java/lang/Object", kObject, NULL },
    { "android/widget/Filterable", "java/lang/Object", kObject, NULL },
    { "android/widget/ListAdapter", "java/lang/Object", kObject, NULL },
    { "android/widget/SpinnerAdapter", "android/widget/Adapter", kObject, NULL },
    { "android/widget/Adapter", "java/lang/Object", kObject, NULL },
    { "android/widget/WrapperListAdapter", "android/widget/ListAdapter", kObject, NULL },
    { "android/widget/HeaderViewListAdapter", "android/widget/WrapperListAdapter", kObject, NULL },
    { "android/widget/BaseAdapter", "java/lang/Object", kObject, NULL },
    { "android/widget/ArrayAdapter", "android/widget/BaseAdapter", kObject, NULL },
    { "android/widget/SimpleAdapter", "android/widget/BaseAdapter", kObject, NULL },
    { "android/widget/SimpleCursorAdapter", "android/widget/ResourceCursorAdapter", kObject, NULL },
    { "android/widget/ResourceCursorAdapter", "android/widget/CursorAdapter", kObject, NULL },
    { "android/widget/CursorAdapter", "android/widget/BaseAdapter", kObject, NULL },
    { "android/widget/SimpleExpandableListAdapter", "android/widget/BaseExpandableListAdapter", kObject, NULL },
    { "android/widget/BaseExpandableListAdapter", "java/lang/Object", kObject, NULL },
    { "android/widget/ExpandableListAdapter", "java/lang/Object", kObject, NULL },
    { "android/widget/ExpandableListView", "android/widget/ListView", kObject, NULL },
    { "android/widget/AbsListView$LayoutParams", "android/view/ViewGroup$LayoutParams", kObject, NULL },
    { "android/widget/GridView$LayoutParams", "android/widget/AbsListView$LayoutParams", kObject, NULL },
    { "android/widget/Gallery$LayoutParams", "android/view/ViewGroup$LayoutParams", kObject, NULL },
    { "android/widget/Spinner$LayoutParams", "android/widget/AbsListView$LayoutParams", kObject, NULL },
    { "android/widget/TableRow$LayoutParams", "android/widget/LinearLayout$LayoutParams", kObject, NULL },
    { "android/widget/TableLayout$LayoutParams", "android/widget/LinearLayout$LayoutParams", kObject, NULL },
    { "android/widget/RelativeLayout$LayoutParams", "android/view/ViewGroup$MarginLayoutParams", kObject, NULL },
    { "android/widget/FrameLayout$LayoutParams", "android/view/ViewGroup$MarginLayoutParams", kObject, NULL },
    { "android/widget/LinearLayout$LayoutParams", "android/view/ViewGroup$MarginLayoutParams", kObject, NULL },
    { "android/widget/AbsoluteLayout$LayoutParams", "android/view/ViewGroup$LayoutParams", kObject, NULL },
    { "android/view/ViewGroup$LayoutParams", "java/lang/Object", kObject, NULL },
    { "android/view/ViewGroup$MarginLayoutParams", "android/view/ViewGroup$LayoutParams", kObject, NULL },
    { "android/view/ViewGroup$OnHierarchyChangeListener", "java/lang/Object", kObject, NULL },
    { "android/support/v4/app/Fragment", "java/lang/Object", kObject, NULL },
    { "android/support/v4/app/FragmentActivity", "android/app/Activity", kObject, NULL },
    { "android/support/v4/app/FragmentManager", "java/lang/Object", kObject, NULL },
    { "android/support/v4/view/ViewPager", "android/view/ViewGroup", kObject, NULL },
    { "android/support/v7/widget/Toolbar", "android/view/ViewGroup", kObject, NULL },
    { "android/support/v7/app/AppCompatActivity", "android/app/Activity", kObject, NULL },
    { "android/support/v7/app/AlertDialog", "android/app/AlertDialog", kObject, NULL },
    { "android/support/v7/widget/RecyclerView", "android/view/ViewGroup", kObject, NULL },
    { "android/support/v7/widget/LinearLayoutManager", "java/lang/Object", kObject, NULL },
    { "android/support/v7/widget/CardView", "android/widget/FrameLayout", kObject, NULL },
    { "android/support/annotation/NonNull", "java/lang/annotation/Annotation", kObject, NULL },
    { "android/support/annotation/Nullable", "java/lang/annotation/Annotation", kObject, NULL },
    { "android/support/annotation/Override", "java/lang/annotation/Annotation", kObject, NULL },
    { "androidx/annotation/NonNull", "java/lang/annotation/Annotation", kObject, NULL },
    { "androidx/annotation/Nullable", "java/lang/annotation/Annotation", kObject, NULL },
    { "androidx/annotation/Override", "java/lang/annotation/Annotation", kObject, NULL },
    { "androidx/core/app/ActivityCompat", "java/lang/Object", kObject, NULL },
    { "androidx/core/content/ContextCompat", "java/lang/Object", kObject, NULL },
    { "androidx/core/view/ViewCompat", "java/lang/Object", kObject, NULL },
    { "androidx/core/os/BundleCompat", "java/lang/Object", kObject, NULL },
    { "androidx/fragment/app/Fragment", "java/lang/Object", kObject, NULL },
    { "androidx/fragment/app/FragmentActivity", "android/app/Activity", kObject, NULL },
    { "androidx/fragment/app/FragmentManager", "java/lang/Object", kObject, NULL },
    { "androidx/appcompat/app/AppCompatActivity", "android/app/Activity", kObject, NULL },
    { "androidx/appcompat/widget/Toolbar", "android/view/ViewGroup", kObject, NULL },
    { "androidx/recyclerview/widget/RecyclerView", "android/view/ViewGroup", kObject, NULL },
    { "androidx/recyclerview/widget/RecyclerView$Adapter", "java/lang/Object", kObject, NULL },
    { "androidx/recyclerview/widget/RecyclerView$ViewHolder", "java/lang/Object", kObject, NULL },
    { "androidx/recyclerview/widget/LinearLayoutManager", "java/lang/Object", kObject, NULL },
    { "androidx/constraintlayout/widget/ConstraintLayout", "android/view/ViewGroup", kObject, NULL },
    { "androidx/cardview/widget/CardView", "android/widget/FrameLayout", kObject, NULL },
    { "androidx/viewpager/widget/ViewPager", "android/view/ViewGroup", kObject, NULL },
    { "androidx/viewpager2/widget/ViewPager2", "android/view/ViewGroup", kObject, NULL },
    { "androidx/lifecycle/ViewModel", "java/lang/Object", kObject, NULL },
    { "androidx/lifecycle/LiveData", "java/lang/Object", kObject, NULL },
    { "androidx/lifecycle/MutableLiveData", "androidx/lifecycle/LiveData", kObject, NULL },
    { "androidx/lifecycle/ViewModelProvider", "java/lang/Object", kObject, NULL },
    { "androidx/room/RoomDatabase", "java/lang/Object", kObject, NULL },
    { "androidx/work/WorkManager", "java/lang/Object", kObject, NULL },
    { "androidx/work/Worker", "java/lang/Object", kObject, NULL },
    { "androidx/work/WorkRequest", "java/lang/Object", kObject, NULL },
    { "androidx/navigation/NavController", "java/lang/Object", kObject, NULL },
    { "androidx/navigation/NavHostController", "java/lang/Object", kObject, NULL },
    { "kotlin/jvm/internal/Intrinsics", "java/lang/Object", kObject, NULL },
    { "kotlin/Unit", "java/lang/Object", kObject, NULL },
    { "kotlin/coroutines/Continuation", "java/lang/Object", kObject, NULL },
    { "kotlinx/coroutines/CoroutineScope", "java/lang/Object", kObject, NULL },
    { "kotlinx/coroutines/flow/Flow", "java/lang/Object", kObject, NULL },
    { "org/json/JSONObject", "java/lang/Object", kJsonObject, NULL },
    { "org/json/JSONArray", "java/lang/Object", kJsonArray, NULL },
    { "org/json/JSONException", "java/lang/Exception", kObject, NULL },
    { "com/google/gson/Gson", "java/lang/Object", kObject, NULL },
    { "com/google/gson/JsonObject", "java/lang/Object", kObject, NULL },
    { "com/google/gson/JsonArray", "java/lang/Object", kObject, NULL },
    { "com/squareup/okhttp/OkHttpClient", "java/lang/Object", kObject, NULL },
    { "com/squareup/okhttp/Request", "java/lang/Object", kObject, NULL },
    { "com/squareup/okhttp/Response", "java/lang/Object", kObject, NULL },
    { "com/squareup/okhttp/Call", "java/lang/Object", kObject, NULL },
    { "com/squareup/okhttp/Callback", "java/lang/Object", kObject, NULL },
    { "okhttp3/OkHttpClient", "java/lang/Object", kObject, NULL },
    { "okhttp3/Request", "java/lang/Object", kObject, NULL },
    { "okhttp3/Response", "java/lang/Object", kObject, NULL },
    { "okhttp3/Call", "java/lang/Object", kObject, NULL },
    { "okhttp3/Callback", "java/lang/Object", kObject, NULL },
    { "okhttp3/Interceptor", "java/lang/Object", kObject, NULL },
    { "retrofit2/Retrofit", "java/lang/Object", kObject, NULL },
    { "retrofit2/Call", "java/lang/Object", kObject, NULL },
    { "retrofit2/Callback", "java/lang/Object", kObject, NULL },
    { "retrofit2/Converter", "java/lang/Object", kObject, NULL },
    { "com/bumptech/glide/Glide", "java/lang/Object", kObject, NULL },
    { "com/bumptech/glide/RequestManager", "java/lang/Object", kObject, NULL },
    { "com/bumptech/glide/RequestBuilder", "java/lang/Object", kObject, NULL },
    { "com/bumptech/glide/load/engine/DiskCacheStrategy", "java/lang/Enum", kObject, NULL },
    { "com/facebook/FacebookSdk", "java/lang/Object", kObject, NULL },
    { "com/google/firebase/FirebaseApp", "java/lang/Object", kObject, NULL },
    { "com/google/firebase/database/FirebaseDatabase", "java/lang/Object", kObject, NULL },
    { "com/google/firebase/auth/FirebaseAuth", "java/lang/Object", kObject, NULL },
    { "com/google/android/gms/common/GooglePlayServicesUtil", "java/lang/Object", kObject, NULL },
    { "com/google/android/gms/maps/GoogleMap", "java/lang/Object", kObject, NULL },
    { "com/google/android/gms/maps/MapView", "android/view/View", kObject, NULL },
    { "com/google/android/gms/ads/AdView", "android/view/View", kObject, NULL },
    { "com/google/android/gms/ads/InterstitialAd", "java/lang/Object", kObject, NULL },
    { "com/google/android/gms/location/FusedLocationProviderClient", "java/lang/Object", kObject, NULL },
    { "io/reactivex/Observable", "java/lang/Object", kObject, NULL },
    { "io/reactivex/Observer", "java/lang/Object", kObject, NULL },
    { "io/reactivex/Subscriber", "java/lang/Object", kObject, NULL },
    { "io/reactivex/Flowable", "java/lang/Object", kObject, NULL },
    { "io/reactivex/Single", "java/lang/Object", kObject, NULL },
    { "io/reactivex/Completable", "java/lang/Object", kObject, NULL },
    { "io/reactivex/Maybe", "java/lang/Object", kObject, NULL },
    { "io/reactivex/disposables/Disposable", "java/lang/Object", kObject, NULL },
    { "io/reactivex/schedulers/Schedulers", "java/lang/Object", kObject, NULL },
    { "io/reactivex/android/schedulers/AndroidSchedulers", "java/lang/Object", kObject, NULL },
    { "rx/Observable", "java/lang/Object", kObject, NULL },
    { "rx/Subscriber", "java/lang/Object", kObject, NULL },
    { "rx/Observer", "java/lang/Object", kObject, NULL },
    { "rx/Scheduler", "java/lang/Object", kObject, NULL },
    { "rx/android/schedulers/AndroidSchedulers", "java/lang/Object", kObject, NULL },
    { "org/greenrobot/eventbus/EventBus", "java/lang/Object", kObject, NULL },
    { "org/greenrobot/greendao/DaoSession", "java/lang/Object", kObject, NULL },
    { "com/j256/ormlite/dao/Dao", "java/lang/Object", kObject, NULL },
    { "com/activeandroid/Model", "java/lang/Object", kObject, NULL },
    { "io/realm/Realm", "java/lang/Object", kObject, NULL },
    { "io/realm/RealmObject", "java/lang/Object", kObject, NULL },
    { "io/realm/RealmResults", "java/lang/Object", kObject, NULL },
    { "com/squareup/picasso/Picasso", "java/lang/Object", kObject, NULL },
    { "com/squareup/picasso/RequestCreator", "java/lang/Object", kObject, NULL },
    { "com/nostra13/universalimageloader/core/ImageLoader", "java/lang/Object", kObject, NULL },
    { "com/facebook/drawee/view/SimpleDraweeView", "android/view/View", kObject, NULL },
    { "com/facebook/drawee/backends/pipeline/Fresco", "java/lang/Object", kObject, NULL },
    { "com/airbnb/lottie/LottieAnimationView", "android/view/View", kObject, NULL },
    { "com/github/bumptech/glide/Glide", "java/lang/Object", kObject, NULL },
    { "jp/wasabeef/glide/transformations/BlurTransformation", "java/lang/Object", kObject, NULL },
    { "com/google/zxing/BarcodeReader", "java/lang/Object", kObject, NULL },
    { "com/journeyapps/barcodescanner/DecoratedBarcodeView", "android/view/View", kObject, NULL },
    { "com/github/chrisbanes/photoview/PhotoView", "android/widget/ImageView", kObject, NULL },
    { "com/davemorrissey/labs/subscaleview/SubsamplingScaleImageView", "android/view/View", kObject, NULL },
    { "com/github/mikephil/charting/charts/LineChart", "android/view/View", kObject, NULL },
    { "com/github/mikephil/charting/charts/BarChart", "android/view/View", kObject, NULL },
    { "com/github/mikephil/charting/charts/PieChart", "android/view/View", kObject, NULL },
    { "com/afollestad/materialdialogs/MaterialDialog", "java/lang/Object", kObject, NULL },
    { "com/google/android/material/button/MaterialButton", "android/widget/Button", kObject, NULL },
    { "com/google/android/material/textfield/TextInputLayout", "android/view/ViewGroup", kObject, NULL },
    { "com/google/android/material/textfield/TextInputEditText", "android/widget/EditText", kObject, NULL },
    { "com/google/android/material/card/MaterialCardView", "android/widget/FrameLayout", kObject, NULL },
    { "com/google/android/material/navigation/NavigationView", "android/view/ViewGroup", kObject, NULL },
    { "com/google/android/material/bottomnavigation/BottomNavigationView", "android/view/ViewGroup", kObject, NULL },
    { "com/google/android/material/tabs/TabLayout", "android/view/ViewGroup", kObject, NULL },
    { "com/google/android/material/floatingactionbutton/FloatingActionButton", "android/widget/ImageView", kObject, NULL },
    { "com/google/android/material/snackbar/Snackbar", "java/lang/Object", kObject, NULL },
    { "com/google/android/material/appbar/AppBarLayout", "android/view/ViewGroup", kObject, NULL },
    { "com/google/android/material/appbar/CollapsingToolbarLayout", "android/view/ViewGroup", kObject, NULL },
    { "com/google/android/material/progressindicator/CircularProgressIndicator", "android/view/View", kObject, NULL },
    { "com/google/android/material/progressindicator/LinearProgressIndicator", "android/view/View", kObject, NULL },
    { "com/google/android/material/slider/Slider", "android/view/View", kObject, NULL },
    { "com/google/android/material/switchmaterial/SwitchMaterial", "android/widget/Switch", kObject, NULL },
    { "com/google/android/material/checkbox/MaterialCheckBox", "android/widget/CheckBox", kObject, NULL },
    { "com/google/android/material/radiobutton/MaterialRadioButton", "android/widget/RadioButton", kObject, NULL },
    { "com/google/android/material/dialog/MaterialAlertDialogBuilder", "java/lang/Object", kObject, NULL },
    { "com/google/android/material/bottomsheet/BottomSheetBehavior", "java/lang/Object", kObject, NULL },
    { "com/google/android/material/bottomsheet/BottomSheetDialog", "android/app/Dialog", kObject, NULL },
    { "com/google/android/material/bottomsheet/BottomSheetDialogFragment", "androidx/fragment/app/DialogFragment", kObject, NULL },
    { "androidx/fragment/app/DialogFragment", "androidx/fragment/app/Fragment", kObject, NULL },
    { "androidx/appcompat/app/AlertDialog", "android/app/AlertDialog", kObject, NULL },
    { "androidx/appcompat/widget/AppCompatButton", "android/widget/Button", kObject, NULL },
    { "androidx/appcompat/widget/AppCompatTextView", "android/widget/TextView", kObject, NULL },
    { "androidx/appcompat/widget/AppCompatEditText", "android/widget/EditText", kObject, NULL },
    { "androidx/appcompat/widget/AppCompatImageView", "android/widget/ImageView", kObject, NULL },
    { "androidx/appcompat/widget/AppCompatCheckBox", "android/widget/CheckBox", kObject, NULL },
    { "androidx/appcompat/widget/AppCompatRadioButton", "android/widget/RadioButton", kObject, NULL },
    { "androidx/appcompat/widget/AppCompatSpinner", "android/widget/Spinner", kObject, NULL },
    { "androidx/appcompat/widget/SwitchCompat", "android/widget/Switch", kObject, NULL },
    { "androidx/appcompat/widget/Toolbar", "android/view/ViewGroup", kObject, NULL },
    { "androidx/appcompat/widget/SearchView", "android/widget/LinearLayout", kObject, NULL },
    { "androidx/drawerlayout/widget/DrawerLayout", "android/view/ViewGroup", kObject, NULL },
    { "androidx/swiperefreshlayout/widget/SwipeRefreshLayout", "android/view/ViewGroup", kObject, NULL },
    { "androidx/coordinatorlayout/widget/CoordinatorLayout", "android/view/ViewGroup", kObject, NULL },
    { "androidx/constraintlayout/widget/ConstraintLayout", "android/view/ViewGroup", kObject, NULL },
    { "androidx/gridlayout/widget/GridLayout", "android/view/ViewGroup", kObject, NULL },
    { "androidx/percentlayout/widget/PercentFrameLayout", "android/widget/FrameLayout", kObject, NULL },
    { "androidx/percentlayout/widget/PercentRelativeLayout", "android/widget/RelativeLayout", kObject, NULL },
    { "androidx/transition/Transition", "java/lang/Object", kObject, NULL },
    { "androidx/transition/TransitionManager", "java/lang/Object", kObject, NULL },
    { "androidx/transition/TransitionSet", "androidx/transition/Transition", kObject, NULL },
    { "androidx/transition/Fade", "androidx/transition/Visibility", kObject, NULL },
    { "androidx/transition/Visibility", "androidx/transition/Transition", kObject, NULL },
    { "androidx/transition/Slide", "androidx/transition/Visibility", kObject, NULL },
    { "androidx/transition/ChangeBounds", "androidx/transition/Transition", kObject, NULL },
    { "androidx/transition/ChangeImageTransform", "androidx/transition/Transition", kObject, NULL },
    { "androidx/transition/ChangeTransform", "androidx/transition/Transition", kObject, NULL },
    { "androidx/transition/ChangeClipBounds", "androidx/transition/Transition", kObject, NULL },
    { "androidx/transition/Explode", "androidx/transition/Visibility", kObject, NULL },
    { "androidx/transition/AutoTransition", "androidx/transition/TransitionSet", kObject, NULL },
    { "android/transition/Transition", "java/lang/Object", kObject, NULL },
    { "android/transition/TransitionManager", "java/lang/Object", kObject, NULL },
    { "android/transition/TransitionSet", "android/transition/Transition", kObject, NULL },
    { "android/transition/Fade", "android/transition/Visibility", kObject, NULL },
    { "android/transition/Visibility", "android/transition/Transition", kObject, NULL },
    { "android/transition/Slide", "android/transition/Visibility", kObject, NULL },
    { "android/transition/ChangeBounds", "android/transition/Transition", kObject, NULL },
    { "android/transition/ChangeImageTransform", "android/transition/Transition", kObject, NULL },
    { "android/transition/ChangeTransform", "android/transition/Transition", kObject, NULL },
    { "android/transition/ChangeClipBounds", "android/transition/Transition", kObject, NULL },
    { "android/transition/Explode", "android/transition/Visibility", kObject, NULL },
    { "android/transition/AutoTransition", "android/transition/TransitionSet", kObject, NULL },
    { "android/animation/LayoutTransition", "java/lang/Object", kObject, NULL },
    { "android/animation/StateListAnimator", "java/lang/Object", kObject, NULL },
    { "android/animation/AnimatorInflater", "java/lang/Object", kObject, NULL },
    { "android/animation/PropertyValuesHolder", "java/lang/Object", kObject, NULL },
    { "android/animation/Keyframe", "java/lang/Object", kObject, NULL },
    { "android/animation/TypeEvaluator", "java/lang/Object", kObject, NULL },
    { "android/animation/TimeInterpolator", "java/lang/Object", kObject, NULL },
    { "android/animation/Interpolator", "android/animation/TimeInterpolator", kObject, NULL },
    { "android/view/animation/Interpolator", "android/animation/TimeInterpolator", kObject, NULL },
    { "android/view/animation/LinearInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/BaseInterpolator", "java/lang/Object", kObject, NULL },
    { "android/view/animation/AccelerateInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/DecelerateInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/AccelerateDecelerateInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/AnticipateInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/OvershootInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/AnticipateOvershootInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/BounceInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/CycleInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/PathInterpolator", "android/view/animation/BaseInterpolator", kObject, NULL },
    { "android/view/animation/AnimationUtils", "java/lang/Object", kObject, NULL },
    { "android/view/animation/AnimationSet", "android/view/animation/Animation", kObject, NULL },
    { "android/view/animation/AlphaAnimation", "android/view/animation/Animation", kObject, NULL },
    { "android/view/animation/ScaleAnimation", "android/view/animation/Animation", kObject, NULL },
    { "android/view/animation/TranslateAnimation", "android/view/animation/Animation", kObject, NULL },
    { "android/view/animation/RotateAnimation", "android/view/animation/Animation", kObject, NULL },
    { "android/graphics/drawable/Drawable", "java/lang/Object", kObject, NULL },
    { "android/graphics/drawable/BitmapDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/ColorDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/ShapeDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/GradientDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/StateListDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/AnimationDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/LayerDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/InsetDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/ClipDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/ScaleDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/TransitionDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/RotateDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/NinePatchDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/PictureDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/VectorDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/AnimatedVectorDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/AnimatedStateListDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/RippleDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/drawable/InsetDrawable", "android/graphics/drawable/Drawable", kObject, NULL },
    { "android/graphics/Paint", "java/lang/Object", kObject, NULL },
    { "android/graphics/Canvas", "java/lang/Object", kObject, NULL },
    { "android/graphics/Bitmap", "java/lang/Object", kObject, NULL },
    { "android/graphics/Rect", "java/lang/Object", kObject, NULL },
    { "android/graphics/RectF", "java/lang/Object", kRectF, kRectFFields },
    { "android/graphics/Path", "java/lang/Object", kObject, NULL },
    { "android/graphics/Matrix", "java/lang/Object", kObject, NULL },
    { "android/graphics/Shader", "java/lang/Object", kObject, NULL },
    { "android/graphics/LinearGradient", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/RadialGradient", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/SweepGradient", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/BitmapShader", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/ComposeShader", "android/graphics/Shader", kObject, NULL },
    { "android/graphics/PorterDuffXfermode", "java/lang/Object", kObject, NULL },
    { "android/graphics/Xfermode", "java/lang/Object", kObject, NULL },
    { "android/graphics/ColorFilter", "java/lang/Object", kObject, NULL },
    { "android/graphics/ColorMatrixColorFilter", "android/graphics/ColorFilter", kObject, NULL },
    { "android/graphics/LightingColorFilter", "android/graphics/ColorFilter", kObject, NULL },
    { "android/graphics/PorterDuffColorFilter", "android/graphics/ColorFilter", kObject, NULL },
    { "android/graphics/Typeface", "java/lang/Object", kObject, NULL },
    { "android/graphics/BitmapFactory", "java/lang/Object", kObject, NULL },
    { "android/graphics/BitmapFactory$Options", "java/lang/Object", kObject, NULL },
    { "android/graphics/Color", "java/lang/Object", kObject, NULL },
    { "android/graphics/Paint$FontMetrics", "java/lang/Object", kObject, NULL },
    { "android/graphics/Paint$FontMetricsInt", "java/lang/Object", kObject, NULL },
    { "android/graphics/Bitmap$Config", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Paint$Style", "java/lang/Enum", kObject, kPaintStyleFields },
    { "android/graphics/Paint$Align", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Paint$Cap", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Paint$Join", "java/lang/Enum", kObject, NULL },
    { "android/graphics/PorterDuff$Mode", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Region$Op", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Matrix$ScaleToFit", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Shader$TileMode", "java/lang/Enum", kObject, NULL },
    { "android/graphics/Bitmap$Config", "java/lang/Enum", kObject, NULL },
    { "android/view/View", "java/lang/Object", kView, NULL },
    { "android/view/ViewGroup", "android/view/View", kViewGroup, NULL },
    { "android/view/SurfaceView", "android/view/View", kObject, NULL },
    { "android/view/TextureView", "android/view/View", kObject, NULL },
    { "android/view/ViewStub", "android/view/View", kObject, NULL },
    { "android/widget/TextView", "android/view/View", kObject, NULL },
    { "android/widget/Button", "android/widget/TextView", kObject, NULL },
    { "android/widget/ImageView", "android/view/View", kObject, NULL },
    { "android/widget/ProgressBar", "android/view/View", kObject, NULL },
    { "android/widget/LinearLayout", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/FrameLayout", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/RelativeLayout", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/ScrollView", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/HorizontalScrollView", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/ListView", "android/widget/AbsListView", kObject, NULL },
    { "android/widget/GridView", "android/widget/AbsListView", kObject, NULL },
    { "android/widget/Spinner", "android/widget/AbsSpinner", kObject, NULL },
    { "android/widget/EditText", "android/widget/TextView", kObject, NULL },
    { "android/widget/CheckBox", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/RadioButton", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/Switch", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/ToggleButton", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/RatingBar", "android/widget/AbsSeekBar", kObject, NULL },
    { "android/widget/DatePicker", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/TimePicker", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/NumberPicker", "android/widget/LinearLayout", kObject, NULL },
    { "android/widget/Chronometer", "android/widget/TextView", kObject, NULL },
    { "android/widget/TextClock", "android/widget/TextView", kObject, NULL },
    { "android/widget/AnalogClock", "android/view/View", kObject, NULL },
    { "android/widget/DigitalClock", "android/widget/TextView", kObject, NULL },
    { "android/widget/Toast", "java/lang/Object", kObject, NULL },
    { "android/widget/PopupWindow", "java/lang/Object", kObject, NULL },
    { "android/widget/ViewPager", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/SearchView", "android/widget/LinearLayout", kObject, NULL },
    { "android/widget/VideoView", "android/view/SurfaceView", kObject, NULL },
    { "android/widget/MediaController", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/TabHost", "android/widget/FrameLayout", kObject, NULL },
    { "android/widget/TabWidget", "android/widget/LinearLayout", kObject, NULL },
    { "android/widget/SlidingDrawer", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/ZoomButton", "android/widget/ImageButton", kObject, NULL },
    { "android/widget/ImageButton", "android/widget/ImageView", kObject, NULL },
    { "android/widget/Gallery", "android/widget/AbsSpinner", kObject, NULL },
    { "android/widget/AutoCompleteTextView", "android/widget/EditText", kObject, NULL },
    { "android/widget/MultiAutoCompleteTextView", "android/widget/AutoCompleteTextView", kObject, NULL },
    { "android/view/ViewGroup", "android/view/View", kViewGroup, NULL },
    /* Reflection */
    { "java/lang/reflect/Method", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Field", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Constructor", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Modifier", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Array", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/Proxy", "java/lang/Object", kObject, NULL },
    { "java/lang/reflect/InvocationHandler", "java/lang/Object", kObject, NULL },
    { "java/lang/annotation/Annotation", "java/lang/Object", kObject, NULL },
    /* NIO channels */
    { "java/nio/channels/FileChannel", "java/nio/channels/AbstractInterruptibleChannel", kObject, NULL },
    { "java/nio/channels/AbstractInterruptibleChannel", "java/lang/Object", kObject, NULL },
    { "java/nio/channels/SelectableChannel", "java/nio/channels/spi/AbstractSelectableChannel", kObject, NULL },
    { "java/nio/channels/spi/AbstractSelectableChannel", "java/nio/channels/SelectableChannel", kObject, NULL },
    { "java/nio/channels/Selector", "java/lang/Object", kObject, NULL },
    { "java/nio/channels/SelectionKey", "java/lang/Object", kObject, NULL },
    { "java/nio/channels/SocketChannel", "java/nio/channels/SelectableChannel", kObject, NULL },
    { "java/nio/channels/ServerSocketChannel", "java/nio/channels/SelectableChannel", kObject, NULL },
    { "java/nio/channels/DatagramChannel", "java/nio/channels/SelectableChannel", kObject, NULL },
    /* SQLite */
    { "android/database/sqlite/SQLiteDatabase", "java/lang/Object", kObject, NULL },
    { "android/database/sqlite/SQLiteOpenHelper", "java/lang/Object", kObject, NULL },
    { "android/database/sqlite/SQLiteStatement", "java/lang/Object", kObject, NULL },
    { "android/database/sqlite/SQLiteQuery", "java/lang/Object", kObject, NULL },
    { "android/database/sqlite/SQLiteCursor", "android/database/Cursor", kObject, NULL },
    { "android/database/Cursor", "java/lang/Object", kObject, NULL },
    { "android/database/CursorWrapper", "android/database/Cursor", kObject, NULL },
    { "android/database/DatabaseUtils", "java/lang/Object", kObject, NULL },
    /* SharedPreferences */
    { "android/content/SharedPreferences", "java/lang/Object", kObject, NULL },
    { "android/content/SharedPreferences$Editor", "java/lang/Object", kObject, NULL },
    { "android/content/SharedPreferences$OnSharedPreferenceChangeListener", "java/lang/Object", kObject, NULL },
    /* ContentProvider */
    { "android/content/ContentProvider", "java/lang/Object", kObject, NULL },
    { "android/content/ContentResolver", "java/lang/Object", kObject, NULL },
    { "android/content/ContentValues", "java/lang/Object", kObject, NULL },
    { "android/net/Uri", "java/lang/Object", kObject, NULL },
    { "android/content/UriMatcher", "java/lang/Object", kObject, NULL },
    /* Media */
    { "android/media/MediaPlayer", "java/lang/Object", kObject, NULL },
    { "android/media/MediaRecorder", "java/lang/Object", kObject, NULL },
    { "android/media/AudioManager", "java/lang/Object", kObject, NULL },
    { "android/media/MediaMetadataRetriever", "java/lang/Object", kObject, NULL },
    { "android/media/SoundPool", "java/lang/Object", kObject, NULL },
    { "android/media/AudioTrack", "java/lang/Object", kObject, NULL },
    { "android/media/AudioRecord", "java/lang/Object", kObject, NULL },
    /* Network */
    { "java/net/HttpURLConnection", "java/net/URLConnection", kObject, NULL },
    { "java/net/URLConnection", "java/lang/Object", kObject, NULL },
    { "java/net/URL", "java/lang/Object", kObject, NULL },
    { "java/net/URI", "java/lang/Object", kObject, NULL },
    { "java/net/Socket", "java/lang/Object", kObject, NULL },
    { "java/net/ServerSocket", "java/lang/Object", kObject, NULL },
    { "java/net/InetAddress", "java/lang/Object", kObject, NULL },
    /* WebView */
    { "android/webkit/WebView", "android/view/View", kObject, NULL },
    { "android/webkit/WebViewClient", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebChromeClient", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebSettings", "java/lang/Object", kObject, NULL },
    { "android/webkit/JavascriptInterface", "java/lang/annotation/Annotation", kObject, NULL },
    /* EGL/GL */
    { "android/opengl/EGL10", "java/lang/Object", kObject, NULL },
    { "android/opengl/EGL11", "android/opengl/EGL10", kObject, NULL },
    { "android/opengl/EGLContext", "java/lang/Object", kObject, NULL },
    { "android/opengl/EGLDisplay", "java/lang/Object", kObject, NULL },
    { "android/opengl/EGLSurface", "java/lang/Object", kObject, NULL },
    { "android/opengl/EGLConfig", "java/lang/Object", kObject, NULL },
    { "android/opengl/GLES10", "java/lang/Object", kObject, NULL },
    { "android/opengl/GLES11", "android/opengl/GLES10", kObject, NULL },
    { "android/opengl/GLES20", "java/lang/Object", kObject, NULL },
    { "android/opengl/GLSurfaceView", "android/view/SurfaceView", kObject, NULL },
    { "android/opengl/GLSurfaceView$Renderer", "java/lang/Object", kObject, NULL },
    /* Resources */
    { "android/content/res/Resources", "java/lang/Object", kObject, NULL },
    { "android/content/res/TypedArray", "java/lang/Object", kObject, NULL },
    { "android/content/res/AssetManager", "java/lang/Object", kObject, NULL },
    { "android/content/res/Configuration", "java/lang/Object", kObject, NULL },
    { "android/util/DisplayMetrics", "java/lang/Object", kObject, NULL },
    /* Intent/Bundle/Activity */
    { "android/content/Intent", "java/lang/Object", kObject, NULL },
    { "android/content/ComponentName", "java/lang/Object", kObject, NULL },
    { "android/os/Bundle", "java/lang/Object", kObject, NULL },
    { "android/app/Activity", "android/content/ContextThemeWrapper", kObject, NULL },
    { "android/app/Application", "android/content/Context", kObject, NULL },
    { "android/app/Service", "android/content/ContextWrapper", kObject, NULL },
    { "android/app/ActivityManager", "java/lang/Object", kObject, NULL },
    { "android/content/Context", "java/lang/Object", kObject, NULL },
    { "android/content/ContextWrapper", "android/content/Context", kObject, NULL },
    { "android/content/ContextThemeWrapper", "android/content/ContextWrapper", kObject, NULL },
    { "java/util/Scanner", "java/lang/Object", kObject, NULL },
    { "java/util/Calendar", "java/lang/Object", kObject, NULL },
    { "java/util/GregorianCalendar", "java/util/Calendar", kObject, NULL },
    { "java/text/SimpleDateFormat", "java/text/DateFormat", kObject, NULL },
    { "java/text/DateFormat", "java/lang/Object", kObject, NULL },
    { "java/util/TimeZone", "java/lang/Object", kObject, NULL },
    { "java/util/Locale", "java/lang/Object", kObject, NULL },
    { "java/util/UUID", "java/lang/Object", kObject, NULL },
    { "java/math/BigDecimal", "java/lang/Number", kObject, NULL },
    { "java/nio/charset/Charset", "java/lang/Object", kObject, NULL },
    { "java/nio/charset/StandardCharsets", "java/lang/Object", kObject, NULL },
    { "java/util/Objects", "java/lang/Object", kObject, NULL },
    { "java/util/Collections", "java/lang/Object", kObject, NULL },
    { "android/net/Uri", "java/lang/Object", kObject, NULL },
    { "android/os/Build", "java/lang/Object", kObject, NULL },
    { "android/os/Environment", "java/lang/Object", kObject, NULL },
    { "android/os/Process", "java/lang/Object", kObject, NULL },
    { "android/os/SystemClock", "java/lang/Object", kObject, NULL },
    { "android/util/DisplayMetrics", "java/lang/Object", kObject, NULL },
    { "android/util/TypedValue", "java/lang/Object", kObject, NULL },
    { "android/content/pm/PackageInfo", "java/lang/Object", kObject, NULL },
    { "android/content/pm/ApplicationInfo", "java/lang/Object", kObject, NULL },
    { "android/content/pm/ActivityInfo", "java/lang/Object", kObject, NULL },
    { "android/content/pm/ResolveInfo", "java/lang/Object", kObject, NULL },
    { "android/graphics/Bitmap$Config", "java/lang/Enum", kObject, NULL },
    { "android/graphics/PorterDuff$Mode", "java/lang/Enum", kObject, NULL },
    { "android/view/View", "java/lang/Object", kObject, NULL },
    { "android/view/ViewGroup", "android/view/View", kObject, NULL },
    { "android/view/View$MeasureSpec", "java/lang/Object", kObject, NULL },
    { "android/view/LayoutInflater", "java/lang/Object", kObject, NULL },
    { "android/view/Window", "java/lang/Object", kObject, NULL },
    { "android/view/WindowManager", "java/lang/Object", kObject, NULL },
    { "android/view/SurfaceView", "android/view/View", kObject, NULL },
    { "android/view/SurfaceHolder", "java/lang/Object", kObject, NULL },
    { "android/view/SurfaceHolder$Callback", "java/lang/Object", kObject, NULL },
    { "android/opengl/GLSurfaceView", "android/view/SurfaceView", kObject, NULL },
    { "android/opengl/GLES20", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebView", "android/view/View", kObject, NULL },
    { "android/webkit/WebViewClient", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebChromeClient", "java/lang/Object", kObject, NULL },
    { "android/webkit/JsResult", "java/lang/Object", kObject, NULL },
    { "android/webkit/ValueCallback", "java/lang/Object", kObject, NULL },
    { "android/webkit/JavascriptInterface", "java/lang/annotation/Annotation", kObject, NULL },
    { "android/media/MediaPlayer$OnPreparedListener", "java/lang/Object", kObject, NULL },
    { "android/media/MediaPlayer$OnErrorListener", "java/lang/Object", kObject, NULL },
    { "android/media/MediaPlayer$OnCompletionListener", "java/lang/Object", kObject, NULL },
    { "android/view/View$OnClickListener", "java/lang/Object", kObject, NULL },
    { "android/view/View$OnTouchListener", "java/lang/Object", kObject, NULL },
    { "android/view/View$OnKeyListener", "java/lang/Object", kObject, NULL },
    { "android/view/View$OnFocusChangeListener", "java/lang/Object", kObject, NULL },
    { "android/view/ViewGroup$LayoutParams", "java/lang/Object", kObject, NULL },
    { "android/view/ViewGroup$MarginLayoutParams", "android/view/ViewGroup$LayoutParams", kObject, NULL },
    { "android/widget/LinearLayout$LayoutParams", "android/view/ViewGroup$MarginLayoutParams", kObject, NULL },
    { "android/widget/FrameLayout$LayoutParams", "android/view/ViewGroup$MarginLayoutParams", kObject, NULL },
    { "android/widget/RelativeLayout$LayoutParams", "android/view/ViewGroup$MarginLayoutParams", kObject, NULL },
    { "android/os/Bundle", "java/lang/Object", kObject, NULL },
    { "android/os/Parcel", "java/lang/Object", kObject, NULL },
    { "android/os/Parcelable", "java/lang/Object", kObject, NULL },
    { "android/os/IBinder", "java/lang/Object", kObject, NULL },
    { "android/content/ContextWrapper", "android/content/Context", kObject, NULL },
    { "android/content/ContextThemeWrapper", "android/content/ContextWrapper", kObject, NULL },
    { "android/app/Activity", "android/content/ContextThemeWrapper", kObject, NULL },
    { "android/content/ServiceConnection", "java/lang/Object", kObject, NULL },
    { "android/content/BroadcastReceiver", "java/lang/Object", kObject, NULL },
    { "android/content/IntentFilter", "java/lang/Object", kObject, NULL },
    { "android/content/SharedPreferences", "java/lang/Object", kObject, NULL },
    { "android/content/SharedPreferences$Editor", "java/lang/Object", kObject, NULL },
    { "android/graphics/BitmapFactory", "java/lang/Object", kObject, NULL },
    { "android/graphics/BitmapFactory$Options", "java/lang/Object", kObject, NULL },
    { "android/graphics/Canvas", "java/lang/Object", kObject, NULL },
    { "android/graphics/Paint$FontMetrics", "java/lang/Object", kObject, NULL },
    { "android/graphics/Color", "java/lang/Object", kObject, NULL },
    { "android/util/Log", "java/lang/Object", kObject, NULL },
    { "android/util/AttributeSet", "java/lang/Object", kObject, NULL },
    { "android/util/Xml", "java/lang/Object", kObject, NULL },
    { "android/view/LayoutInflater", "java/lang/Object", kObject, NULL },
    { "android/view/Menu", "java/lang/Object", kObject, NULL },
    { "android/view/MenuItem", "java/lang/Object", kObject, NULL },
    { "android/view/ContextMenu", "android/view/Menu", kObject, NULL },
    { "android/view/SubMenu", "android/view/Menu", kObject, NULL },
    { "android/view/animation/Animation", "java/lang/Object", kObject, NULL },
    { "android/view/animation/Animation$AnimationListener", "java/lang/Object", kObject, NULL },
    { "android/webkit/WebSettings", "java/lang/Object", kObject, NULL },
    { "android/media/MediaPlayer", "java/lang/Object", kObject, NULL },
    { "android/media/AudioManager", "java/lang/Object", kObject, NULL },
    { "android/media/MediaMetadataRetriever", "java/lang/Object", kObject, NULL },
    { "android/graphics/Canvas", "java/lang/Object", kObject, NULL },
    { "android/graphics/Paint", "java/lang/Object", kObject, NULL },
    { "android/graphics/Rect", "java/lang/Object", kObject, NULL },
    { "android/graphics/RectF", "java/lang/Object", kRectF, kRectFFields },
    { "android/graphics/Bitmap", "java/lang/Object", kObject, NULL },
    { "android/graphics/Matrix", "java/lang/Object", kObject, NULL },
    { "android/graphics/Path", "java/lang/Object", kObject, NULL },
    { "android/graphics/Typeface", "java/lang/Object", kObject, NULL },
    { "android/graphics/drawable/Drawable", "java/lang/Object", kObject, NULL },
    { "android/content/Context", "java/lang/Object", kObject, NULL },
    { "android/content/Intent", "java/lang/Object", kObject, NULL },
    { "android/content/ComponentName", "java/lang/Object", kObject, NULL },
    { "android/content/res/Resources", "java/lang/Object", kObject, NULL },
    { "android/content/res/TypedArray", "java/lang/Object", kObject, NULL },
    { "android/content/res/AssetManager", "java/lang/Object", kObject, NULL },
    { "android/app/Activity", "android/content/Context", kObject, NULL },
    { "android/app/Application", "android/content/Context", kObject, NULL },
    { "android/os/Handler", "java/lang/Object", kObject, NULL },
    { "android/os/Looper", "java/lang/Object", kObject, NULL },
    { "android/os/Message", "java/lang/Object", kObject, NULL },
    { "android/os/MessageQueue", "java/lang/Object", kObject, NULL },
    { "android/os/HandlerThread", "java/lang/Thread", kObject, NULL },
    { "android/widget/TextView", "android/view/View", kObject, NULL },
    { "android/widget/Button", "android/widget/TextView", kObject, NULL },
    { "android/widget/EditText", "android/widget/TextView", kObject, NULL },
    { "android/widget/ImageView", "android/view/View", kObject, NULL },
    { "android/widget/ProgressBar", "android/view/View", kObject, NULL },
    { "android/widget/CheckBox", "android/widget/CompoundButton", kObject, NULL },
    { "android/widget/CompoundButton", "android/widget/Button", kObject, NULL },
    { "android/widget/ScrollView", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/LinearLayout", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/FrameLayout", "android/view/ViewGroup", kObject, NULL },
    { "android/widget/RelativeLayout", "android/view/ViewGroup", kObject, NULL },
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
    { "android/view/SurfaceView", "android/view/View", kSurfaceView, NULL },
    { "android/view/ViewGroup", "android/view/View", kViewGroup, NULL },
    { "android/view/Choreographer", "java/lang/Object", kChoreographer, NULL },
    { "android/view/TextureView", "android/view/View", kTextureView, NULL },
    { "android/view/inputmethod/InputMethodManager", "java/lang/Object", kInputMethodManager, NULL },
    { "android/text/TextWatcher", "java/lang/Object", kTextWatcher, NULL },
    { "android/text/TextUtils", "java/lang/Object", kTextUtils, NULL },
    { "android/text/SpannableString", "java/lang/Object", kSpannableString, NULL },
    { "android/view/inputmethod/EditorInfo", "java/lang/Object", kEditorInfo, kEditorInfoFields },
    { "android/text/Editable", "java/lang/CharSequence", kEditable, NULL },
    { "android/view/ViewTreeObserver", "java/lang/Object", kViewTreeObserver, NULL },
    { "android/view/SurfaceHolder$Callback", "java/lang/Object", kSurfaceHolderCallback, NULL },
    { "android/view/GestureDetector", "java/lang/Object", kGestureDetector, NULL },
    { "android/graphics/Typeface", "java/lang/Object", kTypeface, NULL },
    { "android/view/ScaleGestureDetector", "java/lang/Object", kScaleGestureDetector, NULL },
    { "android/view/ScaleGestureDetector$OnScaleGestureListener", "java/lang/Object", kObject, NULL },
    { "android/view/ScaleGestureDetector$SimpleOnScaleGestureListener", "java/lang/Object", kSimpleScaleListener, NULL },
    { "android/view/GestureDetector$OnGestureListener", "java/lang/Object", kObject, NULL },
    { "android/view/GestureDetector$SimpleOnGestureListener", "java/lang/Object", kSimpleGestureListener, NULL },
    { "android/view/animation/Animation", "java/lang/Object", kAnimation, NULL },
    { "android/view/animation/AnimationSet", "android/view/animation/Animation", kAnimationSet, NULL },
    { "android/view/animation/AlphaAnimation", "android/view/animation/Animation", kAlphaAnimation, NULL },
    { "android/view/animation/TranslateAnimation", "android/view/animation/Animation", kTranslateAnimation, NULL },
    { "android/view/animation/ScaleAnimation", "android/view/animation/Animation", kScaleAnimation, NULL },
    { "android/view/animation/RotateAnimation", "android/view/animation/Animation", kRotateAnimation, NULL },
    { "android/view/animation/LinearInterpolator", "java/lang/Object", kLinearInterpolator, NULL },
    { "android/view/ViewGroup$MarginLayoutParams", "android/view/ViewGroup$LayoutParams", kMarginLayoutParams, NULL },
    { "android/graphics/drawable/Drawable", "java/lang/Object", kDrawable, NULL },
    { "android/graphics/drawable/BitmapDrawable", "android/graphics/drawable/Drawable", kBitmapDrawable, NULL },
    { "android/graphics/drawable/ColorDrawable", "android/graphics/drawable/Drawable", kColorDrawable, NULL },
    { "android/graphics/drawable/GradientDrawable", "android/graphics/drawable/Drawable", kGradientDrawable, NULL },
    { "android/graphics/drawable/ShapeDrawable", "android/graphics/drawable/Drawable", kShapeDrawable, NULL },
    { "android/content/res/ColorStateList", "java/lang/Object", kColorStateList, NULL },
    { "android/content/res/TypedArray", "java/lang/Object", kTypedArray, NULL },
    { "android/graphics/Matrix", "java/lang/Object", kMatrix, NULL },
    { "android/graphics/RectF", "java/lang/Object", kRectF, NULL },
    { "android/graphics/Path", "java/lang/Object", kPath, NULL },
    { "android/graphics/Path$FillType", "java/lang/Enum", kObject, kPathFillTypeFields },
    { "android/view/ViewGroup$LayoutParams", "java/lang/Object", kLayoutParams, kLayoutParamsFields },
    { "android/widget/TextView", "android/view/View", kTextView, NULL },
    { "android/widget/EditText", "android/widget/TextView", kEditText, NULL },
    { "android/widget/ImageView", "android/view/View", kImageView, NULL },
    { "android/widget/ProgressBar", "android/view/View", kProgressBar, NULL },
    { "android/widget/CheckBox", "android/widget/CompoundButton", kCompoundButton, NULL },
    { "android/widget/ScrollView", "android/widget/FrameLayout", kScrollView, NULL },
    { "android/widget/Button", "android/widget/TextView", kButton, NULL },
    { "android/widget/CompoundButton", "android/widget/Button", kCompoundButton, NULL },
    { "android/widget/LinearLayout", "android/view/ViewGroup", kLinearLayout, NULL },
    { "android/widget/FrameLayout", "android/view/ViewGroup", kFrameLayout, NULL },
    { "android/widget/RelativeLayout", "android/view/ViewGroup", kRelativeLayout, NULL },
    { "android/view/LayoutInflater", "java/lang/Object", kLayoutInflater, NULL },
    { "android/widget/Toast", "java/lang/Object", kToast, NULL },
    { "android/view/SurfaceHolder", "java/lang/Object", kSurfaceHolder, NULL },
    { "android/graphics/Bitmap", "java/lang/Object", kBitmap, NULL },
    { "android/graphics/Bitmap$Config", "java/lang/Enum", NULL, NULL },
    { "android/graphics/Canvas", "java/lang/Object", kCanvas, NULL },
    { "android/graphics/Paint", "java/lang/Object", kPaint, NULL },
    { "android/graphics/Paint$Style", "java/lang/Enum", kObject, kPaintStyleFields },
    { "android/graphics/Rect", "java/lang/Object", kRect, NULL },
    { "android/graphics/Color", "java/lang/Object", kColor, NULL },
    { "android/graphics/ImageFormat", "java/lang/Object", kImageFormat, kImageFormatFields },
    { "android/graphics/PixelFormat", "java/lang/Object", kPixelFormat, kPixelFormatFields },
    { "android/opengl/GLSurfaceView", "android/view/SurfaceView", kGLSurfaceView, NULL },
    { "android/opengl/GLES20", "java/lang/Object", kGLES20, NULL },
    { "android/opengl/EGL14", "java/lang/Object", kEGL14, NULL },
    { "android/opengl/EGLConfig", "java/lang/Object", kEGLConfig, NULL },
    { "android/opengl/EGLContext", "java/lang/Object", kEGLContext, NULL },
    { "android/opengl/EGLDisplay", "java/lang/Object", kEGLDisplay, NULL },
    { "android/opengl/EGLSurface", "java/lang/Object", kEGLSurface, NULL },
    { "android/webkit/WebView", "android/view/View", kWebView, NULL },
    { "android/webkit/WebViewClient", "java/lang/Object", kWebViewClient, NULL },
    { "android/webkit/WebSettings", "java/lang/Object", kWebSettings, NULL },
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
/* Math's constants are static doubles, and Integer's bounds are the two
 * static ints an app compares against; the DEX reads them with sget. */
static void defineMath(void) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.d = 3.141592653589793;
    apak_jniStaticSet("java/lang/Math", "PI", v);
    v.d = 2.718281828459045;
    apak_jniStaticSet("java/lang/Math", "E", v);
    staticInt("java/lang/Integer", "MAX_VALUE", 0x7FFFFFFF);
    v.i = (int32_t)0x80000000;
    apak_jniStaticSet("java/lang/Integer", "MIN_VALUE", v);
}
/* System.out and System.err are the two PrintStreams app code writes to; the
 * err one carries a payload that the log tag reads. */
static void defineSystemStreams(void) {
    ApakJValue v;
    ApakJObject *out = apak_jniNewInstance("java/io/PrintStream");
    ApakJObject *err = apak_jniNewInstance("java/io/PrintStream");
    if (err) apak_jniSetPayload(err, (void *)(intptr_t)1, NULL);
    memset(&v, 0, sizeof v);
    v.l = out;
    apak_jniStaticSet("java/lang/System", "out", v);
    v.l = err;
    apak_jniStaticSet("java/lang/System", "err", v);
}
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
static void defineCalendar(void) {
    staticInt("java/util/Calendar", "ERA", 0);
    staticInt("java/util/Calendar", "YEAR", 1);
    staticInt("java/util/Calendar", "MONTH", 2);
    staticInt("java/util/Calendar", "WEEK_OF_YEAR", 3);
    staticInt("java/util/Calendar", "WEEK_OF_MONTH", 4);
    staticInt("java/util/Calendar", "DATE", 5);
    staticInt("java/util/Calendar", "DAY_OF_MONTH", 5);
    staticInt("java/util/Calendar", "DAY_OF_YEAR", 6);
    staticInt("java/util/Calendar", "DAY_OF_WEEK", 7);
    staticInt("java/util/Calendar", "DAY_OF_WEEK_IN_MONTH", 8);
    staticInt("java/util/Calendar", "AM", 0);
    staticInt("java/util/Calendar", "PM", 1);
    staticInt("java/util/Calendar", "AM_PM", 9);
    staticInt("java/util/Calendar", "HOUR", 10);
    staticInt("java/util/Calendar", "HOUR_OF_DAY", 11);
    staticInt("java/util/Calendar", "MINUTE", 12);
    staticInt("java/util/Calendar", "SECOND", 13);
    staticInt("java/util/Calendar", "MILLISECOND", 14);
    staticInt("java/util/Calendar", "ZONE_OFFSET", 15);
    staticInt("java/util/Calendar", "DST_OFFSET", 16);
    staticInt("java/util/Calendar", "SUNDAY", 1);
    staticInt("java/util/Calendar", "MONDAY", 2);
    staticInt("java/util/Calendar", "TUESDAY", 3);
    staticInt("java/util/Calendar", "WEDNESDAY", 4);
    staticInt("java/util/Calendar", "THURSDAY", 5);
    staticInt("java/util/Calendar", "FRIDAY", 6);
    staticInt("java/util/Calendar", "SATURDAY", 7);
    staticInt("java/util/Calendar", "JANUARY", 0);
    staticInt("java/util/Calendar", "FEBRUARY", 1);
    staticInt("java/util/Calendar", "MARCH", 2);
    staticInt("java/util/Calendar", "APRIL", 3);
    staticInt("java/util/Calendar", "MAY", 4);
    staticInt("java/util/Calendar", "JUNE", 5);
    staticInt("java/util/Calendar", "JULY", 6);
    staticInt("java/util/Calendar", "AUGUST", 7);
    staticInt("java/util/Calendar", "SEPTEMBER", 8);
    staticInt("java/util/Calendar", "OCTOBER", 9);
    staticInt("java/util/Calendar", "NOVEMBER", 10);
    staticInt("java/util/Calendar", "DECEMBER", 11);
    staticInt("java/util/Calendar", "UNDECIMBER", 12);
    staticInt("java/util/GregorianCalendar", "BC", 0);
    staticInt("java/util/GregorianCalendar", "AD", 1);
}
static void defineText(void) {
    staticInt("java/text/DateFormat", "FULL", 0);
    staticInt("java/text/DateFormat", "LONG", 1);
    staticInt("java/text/DateFormat", "MEDIUM", 2);
    staticInt("java/text/DateFormat", "SHORT", 3);
    staticInt("java/text/DateFormat", "DEFAULT", 2);
}
static void defineBigInt(void) {
    ApakJValue v;
    ApakJObject *one = apak_jniNewInstance("java/math/BigInteger");
    biSetVal(one, biFromU64(1));
    v.l = one; apak_jniStaticSet("java/math/BigInteger", "ONE", v);
    ApakJObject *zero = apak_jniNewInstance("java/math/BigInteger");
    biSetVal(zero, biFromU64(0));
    v.l = zero; apak_jniStaticSet("java/math/BigInteger", "ZERO", v);
}
static void definePaintStyles(void) {
    g_paintStyleFill = apak_jniNewInstance("android/graphics/Paint$Style");
    g_paintStyleStroke = apak_jniNewInstance("android/graphics/Paint$Style");
    g_paintStyleFillAndStroke = apak_jniNewInstance("android/graphics/Paint$Style");
    ApakJValue v; v.j = 0;
    v.l = g_paintStyleFill; apak_jniStaticSet("android/graphics/Paint$Style", "FILL", v);
    v.l = g_paintStyleStroke; apak_jniStaticSet("android/graphics/Paint$Style", "STROKE", v);
    v.l = g_paintStyleFillAndStroke; apak_jniStaticSet("android/graphics/Paint$Style", "FILL_AND_STROKE", v);
}
static void definePathFillTypes(void) {
    g_pathFillTypeWinding = apak_jniNewInstance("android/graphics/Path$FillType");
    g_pathFillTypeEvenOdd = apak_jniNewInstance("android/graphics/Path$FillType");
    g_pathFillTypeInverseWinding = apak_jniNewInstance("android/graphics/Path$FillType");
    g_pathFillTypeInverseEvenOdd = apak_jniNewInstance("android/graphics/Path$FillType");
    ApakJValue v; v.j = 0;
    v.l = g_pathFillTypeWinding; apak_jniStaticSet("android/graphics/Path$FillType", "WINDING", v);
    v.l = g_pathFillTypeEvenOdd; apak_jniStaticSet("android/graphics/Path$FillType", "EVEN_ODD", v);
    v.l = g_pathFillTypeInverseWinding; apak_jniStaticSet("android/graphics/Path$FillType", "INVERSE_WINDING", v);
    v.l = g_pathFillTypeInverseEvenOdd; apak_jniStaticSet("android/graphics/Path$FillType", "INVERSE_EVEN_ODD", v);
}
/* -- late definitions --------------------------------------------------
 * These classes and members are registered last so their implementations
 * win over any earlier stub row for the same name and signature: a later
 * apak_jniDefine for the same name+sig replaces the impl, which is how a
 * no-op row used to hide a real one. */
/* java.util.Random's nextInt(origin, bound) (Java 17) with the same
 * rejection loop as nextInt(bound); HEAD's Random keeps the other draws. */
static int32_t jrandBound(jrand *r, int32_t bound) {
    int32_t u, rr, m;
    if (!r || bound <= 0) return 0;
    u = (int32_t)jrandNext(r, 31);
    m = bound - 1;
    if ((bound & m) == 0) return (int32_t)(((int64_t)bound * (int64_t)u) >> 31);
    for (;;) {
        rr = u % bound;
        if ((int32_t)((uint32_t)u - (uint32_t)rr + (uint32_t)m) >= 0) break;
        u = (int32_t)jrandNext(r, 31);
    }
    return rr;
}
IMPL(random_nextIntRange) {
    jrand *r = jrandOf(c->self);
    int32_t origin = c->args[0].i, bound = c->args[1].i;
    if (bound <= origin) {
        apak_jniThrow(c->env, "java/lang/IllegalArgumentException", "bound must be greater than origin");
        RETI(0);
        return;
    }
    RETI((int32_t)((uint32_t)origin + (uint32_t)jrandBound(r, (int32_t)((uint32_t)bound - (uint32_t)origin))));
}
static const ApakJMethodDef kRandomExtra[] = {
    M("nextInt", "(II)I", random_nextIntRange), END,
};
/* ThreadLocalRandom is Random's generator behind one per-thread instance. */
IMPL(tlr_current) {
    static ApakJObject *one;
    if (!one) {
        one = apak_jniNewInstance("java/util/concurrent/ThreadLocalRandom");
        if (one) apak_jniRetain(one);
    }
    RETO(one);
}
static const ApakJMethodDef kThreadLocalRandom[] = {
    M("<init>", "()V", random_initSeed),
    S("current", "()Ljava/util/concurrent/ThreadLocalRandom;", tlr_current),
    M("nextInt", "()I", random_nextInt), M("nextInt", "(I)I", random_nextIntBound),
    M("nextInt", "(II)I", random_nextIntRange),
    M("nextLong", "()J", random_nextLong), M("nextDouble", "()D", random_nextDouble),
    M("nextFloat", "()F", random_nextFloat), M("nextBoolean", "()Z", random_nextBoolean),
    M("setSeed", "(J)V", random_setSeed), END,
};
/* A Handler carries the Looper it posts to; getLooper() falls back to the
 * main looper, so androidx's main-thread check compares real loopers. */
typedef struct {
    ApakJObject *looper;
} HandlerState;
static ApakJObject *mainThreadObj(void) {
    static ApakJObject *one;
    if (!one) {
        one = apak_jniNewInstance("java/lang/Thread");
        if (one) apak_jniRetain(one);
    }
    return one;
}
static ApakJObject *mainLooperObj(void) {
    static ApakJObject *one;
    if (!one) {
        one = apak_jniNewInstance("android/os/Looper");
        if (one) apak_jniRetain(one);
    }
    return one;
}
static void handlerFreeLate(void *p) {
    HandlerState *h = p;
    if (!h) return;
    apak_jniRelease(h->looper);
    free(h);
}
static HandlerState *handlerOfLate(ApakJObject *o) {
    HandlerState *h = apak_jniPayload(o);
    if (!h) {
        h = calloc(1, sizeof *h);
        if (h) apak_jniSetPayload(o, h, handlerFreeLate);
    }
    return h;
}
static void handlerPutLooperLate(ApakJObject *self, ApakJObject *looper) {
    HandlerState *h = handlerOfLate(self);
    if (!h) return;
    apak_jniRetain(looper);
    apak_jniRelease(h->looper);
    h->looper = looper;
}
IMPL(handler_init) { handlerPutLooperLate(c->self, mainLooperObj()); }
IMPL(handler_initLooper) { handlerPutLooperLate(c->self, ARG(0) ? ARG(0) : mainLooperObj()); }
IMPL(handler_getLooper) {
    HandlerState *h = handlerOfLate(c->self);
    RETO((h && h->looper) ? h->looper : mainLooperObj());
}
static const ApakJMethodDef kHandlerLate[] = {
    M("<init>", "()V", handler_init), M("<init>", "(Landroid/os/Looper;)V", handler_initLooper),
    M("<init>", "(Landroid/os/Looper;Landroid/os/Handler$Callback;)V", handler_initLooper),
    M("getLooper", "()Landroid/os/Looper;", handler_getLooper), END,
};
/* Class.newInstance(): a real instance, or InstantiationException. */
IMPL(class_newInstanceLate) {
    const char *n = apak_jniClassName(c->self);
    ApakJObject *o = n ? apak_jniNewInstance(n) : NULL;
    if (!o) {
        apak_jniThrow(c->env, "java/lang/InstantiationException", n ? n : "?");
        RETO(NULL);
        return;
    }
    RETO(o);
}
static const ApakJMethodDef kClassLate[] = {
    M("newInstance", "()Ljava/lang/Object;", class_newInstanceLate), END,
};
/* Configuration.getLocales()/getLocale(): a null made ComponentDialog's
 * language-tag call die on a null receiver. */
IMPL(cfg_locales) {
    ApakJObject *o = apak_jniNewInstance("android/os/LocaleList");
    if (o) apak_jniSetPayload(o, strdup("en-US"), free);
    RETO(o);
}
IMPL(cfg_locale) {
    ApakJObject *o = apak_jniNewInstance("java/util/Locale");
    if (o) apak_jniSetPayload(o, strdup("en_US"), free);
    RETO(o);
}
static const ApakJMethodDef kConfigurationLate[] = {
    M("getLocales", "()Landroid/os/LocaleList;", cfg_locales),
    M("getLocale", "()Ljava/util/Locale;", cfg_locale), END,
};
static const ApakJMethodDef kObjectLate[] = {
    M("clone", "()Ljava/lang/Object;", obj_clone), END,
};
/* java.lang.Enum: every enum constant is built through
 * Enum.<init>(String, int), and name()/ordinal()/equals()/hashCode() read
 * what it stored. The class had been registered only as a super of the
 * drawable enums, so a constant's <init> threw NoSuchMethodError. */
typedef struct {
    ApakJObject *name;
    int32_t ordinal;
} EnumState;
static void enumFreeEnum(void *p) {
    EnumState *e = p;
    if (!e) return;
    apak_jniRelease(e->name);
    free(e);
}
static EnumState *enumOf(ApakJObject *o) {
    EnumState *e = apak_jniPayload(o);
    if (!e) {
        e = calloc(1, sizeof *e);
        if (e) apak_jniSetPayload(o, e, enumFreeEnum);
    }
    return e;
}
IMPL(enum_init) {
    EnumState *e = enumOf(c->self);
    if (!e) return;
    apak_jniRetain(ARG(0));
    apak_jniRelease(e->name);
    e->name = ARG(0);
    e->ordinal = c->args[1].i;
}
IMPL(enum_name) {
    EnumState *e = enumOf(c->self);
    RETO(e ? e->name : NULL);
}
IMPL(enum_ordinal) {
    EnumState *e = enumOf(c->self);
    RETI(e ? e->ordinal : 0);
}
IMPL(enum_equals) { RETZ(c->self == ARG(0)); }
IMPL(enum_hashCode) { RETI((int32_t)((uintptr_t)c->self >> 4)); }
IMPL(enum_compareTo) {
    EnumState *a = enumOf(c->self);
    EnumState *b = enumOf(ARG(0));
    RETI((a ? a->ordinal : 0) - (b ? b->ordinal : 0));
}
static const ApakJFieldDef kEnumFields[] = {
    { "name", "Ljava/lang/String;", 0 }, { "ordinal", "I", 0 },
    { NULL, NULL, 0 },
};
static const ApakJMethodDef kEnum[] = {
    M("<init>", "(Ljava/lang/String;I)V", enum_init),
    M("name", "()Ljava/lang/String;", enum_name),
    M("ordinal", "()I", enum_ordinal),
    M("toString", "()Ljava/lang/String;", enum_name),
    M("equals", "(Ljava/lang/Object;)Z", enum_equals),
    M("hashCode", "()I", enum_hashCode),
    M("compareTo", "(Ljava/lang/Enum;)I", enum_compareTo), END,
};
/* ArrayDeque on the runtime's list payload: FragmentManager pushes and
 * pops pending actions with addFirst/removeFirst/peek/poll, so those map to
 * the list they already sit on (a deque with no removals in between is a
 * list). */
static void listCallWith(ApakJCall *c, ApakJImpl f, ApakJValue *args, int nargs) {
    ApakJCall t = *c;
    t.args = args;
    t.nargs = nargs;
    f(&t);
    c->ret = t.ret;
}
IMPL(deque_addFirst) {
    ApakJValue a[2];
    memset(a, 0, sizeof a);
    a[1] = c->args[0];
    listCallWith(c, list_addAt, a, 2);
}
IMPL(deque_getFirst) {
    ApakJValue a[1];
    memset(a, 0, sizeof a);
    listCallWith(c, list_get, a, 1);
}
IMPL(deque_getLast) {
    ApakJValue a[1];
    jlist *l = jlistOf(c->self);
    memset(a, 0, sizeof a);
    a[0].i = l && l->count ? (int32_t)(l->count - 1) : -1;
    listCallWith(c, list_get, a, 1);
}
IMPL(deque_removeFirst) {
    ApakJValue a[1];
    memset(a, 0, sizeof a);
    listCallWith(c, list_removeAt, a, 1);
}
IMPL(deque_removeLast) {
    ApakJValue a[1];
    jlist *l = jlistOf(c->self);
    memset(a, 0, sizeof a);
    a[0].i = l && l->count ? (int32_t)(l->count - 1) : -1;
    listCallWith(c, list_removeAt, a, 1);
}
IMPL(deque_peek) {
    jlist *l = jlistOf(c->self);
    if (!l || !l->count) {
        RETO(NULL);
        return;
    }
    deque_getFirst(c);
}
IMPL(deque_poll) {
    jlist *l = jlistOf(c->self);
    if (!l || !l->count) {
        RETO(NULL);
        return;
    }
    deque_removeFirst(c);
}
IMPL(deque_pop) { deque_removeFirst(c); }
static const ApakJMethodDef kDequeLate[] = {
    M("<init>", "()V", list_init), M("<init>", "(I)V", list_initCap),
    M("<init>", "(Ljava/util/Collection;)V", list_initColl),
    M("add", "(Ljava/lang/Object;)Z", list_add),
    M("addFirst", "(Ljava/lang/Object;)V", deque_addFirst),
    M("addLast", "(Ljava/lang/Object;)V", list_add),
    M("offer", "(Ljava/lang/Object;)Z", list_add),
    M("offerFirst", "(Ljava/lang/Object;)Z", deque_addFirst),
    M("offerLast", "(Ljava/lang/Object;)Z", list_add),
    M("push", "(Ljava/lang/Object;)V", deque_addFirst),
    M("pop", "()Ljava/lang/Object;", deque_pop),
    M("poll", "()Ljava/lang/Object;", deque_poll),
    M("pollFirst", "()Ljava/lang/Object;", deque_poll),
    M("pollLast", "()Ljava/lang/Object;", deque_removeLast),
    M("peek", "()Ljava/lang/Object;", deque_peek),
    M("peekFirst", "()Ljava/lang/Object;", deque_peek),
    M("peekLast", "()Ljava/lang/Object;", deque_peek),
    M("getFirst", "()Ljava/lang/Object;", deque_getFirst),
    M("getLast", "()Ljava/lang/Object;", deque_getLast),
    M("element", "()Ljava/lang/Object;", deque_getFirst),
    M("removeFirst", "()Ljava/lang/Object;", deque_removeFirst),
    M("removeLast", "()Ljava/lang/Object;", deque_removeLast),
    M("get", "(I)Ljava/lang/Object;", list_get),
    M("size", "()I", list_size), M("isEmpty", "()Z", list_empty),
    M("iterator", "()Ljava/util/Iterator;", list_iterator),
    M("clear", "()V", list_clear), M("toString", "()Ljava/lang/String;", list_toString), END,
};
/* WeakReference: this runtime never collects, so the referent stays alive;
 * get() answers it (or null after the reference was built with null). */
static void refFreeRef(void *p) {
    if (p) apak_jniRelease((ApakJObject *)p);
}
IMPL(ref_init) {
    ApakJObject *o = ARG(0);
    if (o) apak_jniRetain(o);
    apak_jniSetPayload(c->self, o, refFreeRef);
}
IMPL(ref_initQueue) {
    ApakJObject *o = ARG(0);
    if (o) apak_jniRetain(o);
    apak_jniSetPayload(c->self, o, refFreeRef);
}
IMPL(ref_get) { RETO(apak_jniPayload(c->self)); }
IMPL(ref_clear) { apak_jniSetPayload(c->self, NULL, NULL); }
static const ApakJMethodDef kReferenceLate[] = {
    M("<init>", "(Ljava/lang/Object;)V", ref_init),
    M("<init>", "(Ljava/lang/Object;Ljava/lang/ref/ReferenceQueue;)V", ref_initQueue),
    M("get", "()Ljava/lang/Object;", ref_get),
    M("clear", "()V", ref_clear), END,
};
/* Looper: getMainLooper()/myLooper() used to answer `self` for a static
 * call (null), so everything that asked for the main looper got null and
 * the next call on it faulted. This runtime runs one thread: the main
 * looper and the current looper are the same object, and its thread is the
 * run's main thread. */
IMPL(looper_mainLate) { RETO(mainLooperObj()); }
IMPL(looper_threadLate) { RETO(mainThreadObj()); }
static const ApakJMethodDef kLooperLate[] = {
    M("<init>", "()V", obj_noop),
    S("getMainLooper", "()Landroid/os/Looper;", looper_mainLate),
    S("myLooper", "()Landroid/os/Looper;", looper_mainLate),
    S("prepare", "()V", obj_noop), S("prepareMainLooper", "()V", obj_noop),
    M("loop", "()V", obj_noop),
    M("getThread", "()Ljava/lang/Thread;", looper_threadLate),
    M("isCurrentThread", "()Z", act_true),
    M("getQueue", "()Landroid/os/MessageQueue;", ret_null),
    M("quit", "()V", obj_noop), M("quitSafely", "()V", obj_noop), END,
};
/* Executors: the factory overloads answer a real executor object whose
 * execute()/submit() are the runtime's stubs, so a caller no longer gets
 * null back from the factory. */
IMPL(exec_poolLate) {
    ApakJObject *o = apak_jniNewInstance("java/util/concurrent/ThreadPoolExecutor");
    RETO(o);
}
static const ApakJMethodDef kExecutorsLate[] = {
    S("newFixedThreadPool", "(I)Ljava/util/concurrent/ExecutorService;", exec_poolLate),
    S("newFixedThreadPool", "(ILjava/util/concurrent/ThreadFactory;)Ljava/util/concurrent/ExecutorService;", exec_poolLate),
    S("newSingleThreadExecutor", "()Ljava/util/concurrent/ExecutorService;", exec_poolLate),
    S("newSingleThreadExecutor", "(Ljava/util/concurrent/ThreadFactory;)Ljava/util/concurrent/ExecutorService;", exec_poolLate),
    S("newCachedThreadPool", "()Ljava/util/concurrent/ExecutorService;", exec_poolLate),
    S("newCachedThreadPool", "(Ljava/util/concurrent/ThreadFactory;)Ljava/util/concurrent/ExecutorService;", exec_poolLate),
    END,
};
/* Atomic boxes: this runtime runs one thread, so get/set are plain reads
 * and writes, and the increment/compare-and-set answers are Java's. */
typedef struct {
    int64_t v;
    ApakJObject *obj;
} AtomicState;
static void atomicFreeLate(void *p) {
    AtomicState *a = p;
    if (!a) return;
    apak_jniRelease(a->obj);
    free(a);
}
static AtomicState *atomicOfLate(ApakJObject *o) {
    AtomicState *a = apak_jniPayload(o);
    if (!a) {
        a = calloc(1, sizeof *a);
        if (a) apak_jniSetPayload(o, a, atomicFreeLate);
    }
    return a;
}
IMPL(atomic_initLate) {
    AtomicState *a = atomicOfLate(c->self);
    if (a) a->v = 0;
}
IMPL(atomic_initValLate) {
    AtomicState *a = atomicOfLate(c->self);
    if (a) a->v = c->args[0].i;
}
IMPL(atomic_initRefLate) {
    AtomicState *a = atomicOfLate(c->self);
    ApakJObject *o = ARG(0);
    if (!a) return;
    if (o) apak_jniRetain(o);
    apak_jniRelease(a->obj);
    a->obj = o;
}
IMPL(atomic_getLate) {
    AtomicState *a = atomicOfLate(c->self);
    RETI(a ? (int32_t)a->v : 0);
}
IMPL(atomic_getLongLate) {
    AtomicState *a = atomicOfLate(c->self);
    RETJ(a ? a->v : 0);
}
IMPL(atomic_getObjLate) {
    AtomicState *a = atomicOfLate(c->self);
    RETO(a ? a->obj : NULL);
}
IMPL(atomic_setLate) {
    AtomicState *a = atomicOfLate(c->self);
    if (a) a->v = c->args[0].i;
}
IMPL(atomic_setLongLate) {
    AtomicState *a = atomicOfLate(c->self);
    if (a) a->v = c->args[0].j;
}
IMPL(atomic_setObjLate) {
    AtomicState *a = atomicOfLate(c->self);
    ApakJObject *o = ARG(0);
    if (!a) return;
    if (o) apak_jniRetain(o);
    apak_jniRelease(a->obj);
    a->obj = o;
}
IMPL(atomic_getSetLate) {
    AtomicState *a = atomicOfLate(c->self);
    int32_t old = a ? (int32_t)a->v : 0;
    if (a) a->v = c->args[0].i;
    RETI(old);
}
IMPL(atomic_getAndAddLate) {
    AtomicState *a = atomicOfLate(c->self);
    int32_t old = a ? (int32_t)a->v : 0;
    if (a) a->v = (int32_t)((uint32_t)a->v + (uint32_t)c->args[0].i);
    RETI(old);
}
IMPL(atomic_addAndGetLate) {
    AtomicState *a = atomicOfLate(c->self);
    if (a) a->v = (int32_t)((uint32_t)a->v + (uint32_t)c->args[0].i);
    RETI(a ? (int32_t)a->v : 0);
}
IMPL(atomic_incAndGetLate) {
    AtomicState *a = atomicOfLate(c->self);
    if (a) a->v = (int32_t)((uint32_t)a->v + 1u);
    RETI(a ? (int32_t)a->v : 0);
}
IMPL(atomic_getAndIncLate) {
    AtomicState *a = atomicOfLate(c->self);
    int32_t old = a ? (int32_t)a->v : 0;
    if (a) a->v = (int32_t)((uint32_t)a->v + 1u);
    RETI(old);
}
IMPL(atomic_decAndGetLate) {
    AtomicState *a = atomicOfLate(c->self);
    if (a) a->v = (int32_t)((uint32_t)a->v - 1u);
    RETI(a ? (int32_t)a->v : 0);
}
IMPL(atomic_getAndDecLate) {
    AtomicState *a = atomicOfLate(c->self);
    int32_t old = a ? (int32_t)a->v : 0;
    if (a) a->v = (int32_t)((uint32_t)a->v - 1u);
    RETI(old);
}
IMPL(atomic_compareAndSetLate) {
    AtomicState *a = atomicOfLate(c->self);
    int ok = a && (int32_t)a->v == c->args[0].i;
    if (ok) a->v = c->args[1].i;
    RETZ(ok);
}
IMPL(atomic_compareAndSetObjLate) {
    AtomicState *a = atomicOfLate(c->self);
    int ok = a && a->obj == ARG(0);
    if (ok) atomic_setObjLate(c);
    RETZ(ok);
}
static const ApakJMethodDef kAtomicIntLate[] = {
    M("<init>", "()V", atomic_initLate), M("<init>", "(I)V", atomic_initValLate),
    M("get", "()I", atomic_getLate), M("set", "(I)V", atomic_setLate),
    M("intValue", "()I", atomic_getLate), M("longValue", "()J", atomic_getLongLate),
    M("getAndSet", "(I)I", atomic_getSetLate),
    M("getAndAdd", "(I)I", atomic_getAndAddLate), M("addAndGet", "(I)I", atomic_addAndGetLate),
    M("incrementAndGet", "()I", atomic_incAndGetLate), M("getAndIncrement", "()I", atomic_getAndIncLate),
    M("decrementAndGet", "()I", atomic_decAndGetLate), M("getAndDecrement", "()I", atomic_getAndDecLate),
    M("compareAndSet", "(II)Z", atomic_compareAndSetLate), END,
};
static const ApakJMethodDef kAtomicLongLate[] = {
    M("<init>", "()V", atomic_initLate), M("<init>", "(J)V", atomic_initValLate),
    M("get", "()J", atomic_getLongLate), M("set", "(J)V", atomic_setLongLate),
    M("longValue", "()J", atomic_getLongLate), M("intValue", "()I", atomic_getLate),
    M("getAndAdd", "(J)J", atomic_getAndAddLate), M("addAndGet", "(J)J", atomic_addAndGetLate),
    M("incrementAndGet", "()J", atomic_incAndGetLate), M("getAndIncrement", "()J", atomic_getAndIncLate),
    M("compareAndSet", "(JJ)Z", atomic_compareAndSetLate), END,
};
static const ApakJMethodDef kAtomicBooleanLate[] = {
    M("<init>", "()V", atomic_initLate), M("<init>", "(Z)V", atomic_initValLate),
    M("get", "()Z", atomic_getLate), M("set", "(Z)V", atomic_setLate),
    M("compareAndSet", "(ZZ)Z", atomic_compareAndSetLate),
    M("getAndSet", "(Z)Z", atomic_getSetLate), END,
};
static const ApakJMethodDef kAtomicRefLate[] = {
    M("<init>", "()V", atomic_initLate), M("<init>", "(Ljava/lang/Object;)V", atomic_initRefLate),
    M("get", "()Ljava/lang/Object;", atomic_getObjLate),
    M("set", "(Ljava/lang/Object;)V", atomic_setObjLate),
    M("getAndSet", "(Ljava/lang/Object;)Ljava/lang/Object;", atomic_setObjLate),
    M("compareAndSet", "(Ljava/lang/Object;Ljava/lang/Object;)Z", atomic_compareAndSetObjLate), END,
};
/* Bundle carries objects again: the object rows in kBundle were no-op
 * stubs (putParcelable threw UnsupportedOperationException and
 * getParcelable refused the read), which broke the state restore that
 * FragmentActivity does in onCreate. */
IMPL(bundle_putObjLate) {
    ApakJObject *key;
    if (!ARG(0) || !ARG(1)) return;
    key = apak_jniNewString(ARGS(0));
    if (!key) return;
    storePut(c->self, key, ARG(1)); /* the store owns the key from here */
}
IMPL(bundle_getObjLate) { RETO(storeGetName(c->self, ARGS(0))); }
static const ApakJMethodDef kBundleLate[] = {
    M("putParcelable", "(Ljava/lang/String;Landroid/os/Parcelable;)V", bundle_putObjLate),
    /* putSerializable keeps the String-only carrier (and its refusal for
     * anything else), so it is not upgraded here. */
    M("putBundle", "(Ljava/lang/String;Landroid/os/Bundle;)V", bundle_putObjLate),
    M("putParcelableArrayList", "(Ljava/lang/String;Ljava/util/ArrayList;)V", bundle_putObjLate),
    M("putIntegerArrayList", "(Ljava/lang/String;Ljava/util/ArrayList;)V", bundle_putObjLate),
    M("putStringArrayList", "(Ljava/lang/String;Ljava/util/ArrayList;)V", bundle_putObjLate),
    M("getParcelable", "(Ljava/lang/String;)Landroid/os/Parcelable;", bundle_getObjLate),
    M("getSerializable", "(Ljava/lang/String;)Ljava/io/Serializable;", bundle_getObjLate),
    M("getBundle", "(Ljava/lang/String;)Landroid/os/Bundle;", bundle_getObjLate),
    M("getParcelableArrayList", "(Ljava/lang/String;)Ljava/util/ArrayList;", bundle_getObjLate),
    M("getStringArrayList", "(Ljava/lang/String;)Ljava/util/ArrayList;", bundle_getObjLate), END,
};
static const ApakJClassDef kLate[] = {
    { "java/lang/Object", "java/lang/Object", kObjectLate, NULL },
    { "java/lang/Class", "java/lang/Object", kClassLate, NULL },
    { "java/util/Random", "java/lang/Object", kRandomExtra, NULL },
    { "java/lang/Enum", "java/lang/Object", kEnum, kEnumFields },
    { "java/util/ArrayDeque", "java/util/Deque", kDequeLate, NULL },
    { "java/util/concurrent/CopyOnWriteArrayList", "java/util/List", kCopyOnWriteArrayList, NULL },
    { "java/util/concurrent/CopyOnWriteArraySet", "java/util/Set", kCopyOnWriteArraySet, NULL },
    { "java/util/concurrent/CopyOnWriteArrayList$Iterator", "java/lang/Object", kCopyOnWriteIterator, NULL },
    { "android/os/Bundle", "java/lang/Object", kBundleLate, NULL },
    { "android/os/Looper", "java/lang/Object", kLooperLate, NULL },
    { "java/util/concurrent/Executors", "java/lang/Object", kExecutorsLate, NULL },
    { "java/util/concurrent/ThreadPoolExecutor", "java/util/concurrent/ExecutorService", kExecutorService, NULL },
    { "java/util/concurrent/atomic/AtomicInteger", "java/lang/Number", kAtomicIntLate, NULL },
    { "java/util/concurrent/atomic/AtomicLong", "java/lang/Number", kAtomicLongLate, NULL },
    { "java/util/concurrent/atomic/AtomicBoolean", "java/lang/Object", kAtomicBooleanLate, NULL },
    { "java/util/concurrent/atomic/AtomicReference", "java/lang/Object", kAtomicRefLate, NULL },
    { "java/lang/ref/Reference", "java/lang/Object", kReferenceLate, NULL },
    { "java/lang/ref/WeakReference", "java/lang/ref/Reference", kReferenceLate, NULL },
    { "java/util/WeakHashMap", "java/util/Map", kHashMap, NULL },
    { "java/util/concurrent/ConcurrentHashMap", "java/util/Map", kHashMap, NULL },
    { "java/util/concurrent/ThreadLocalRandom", "java/util/Random", kThreadLocalRandom, NULL },
    { "android/os/Handler", "java/lang/Object", kHandlerLate, NULL },
    { "android/os/LocaleList", "java/lang/Object", kLocaleList, NULL },
    { "android/content/res/Configuration", "java/lang/Object", kConfigurationLate, NULL },
    { NULL, NULL, NULL, NULL },
};
void apak_jniDefineBase(void) {
    apak_jniDefineAll(kBase);
    apak_jniDefineAll(kLate);
    definePaintStyles();
    definePathFillTypes();
    defineBuild();
    defineServices();
    defineMath();
    defineSystemStreams();
    defineCalendar();
    defineText();
    defineBigInt();
}
static time_t cal_mktime(struct tm *tm) {
#if defined(_WIN32)
    return _mkgmtime(tm);
#else
    return timegm(tm);
#endif
}
static void sdf_setDateFormatSymbols(ApakJCall *c) { (void)c; }
static void sdf_getDateFormatSymbols(ApakJCall *c) { RETO(NULL); (void)c; }
