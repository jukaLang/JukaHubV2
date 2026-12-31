/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* webview.c — the client side of the WebView bridge (see webview.h).
 *
 * Plain stdio on files in a directory both processes can see: no sockets, no
 * TLS, no threads, and nothing to configure beyond ANDROIDPAK_WEBVIEW_DIR. A
 * request is written to req.tmp and renamed over req, so the host's reader
 * never sees a partial page; a frame carries the serial it answers, so a slow
 * render of the old page can never paint over the new one.
 */
#define _GNU_SOURCE
#include "webview.h"

#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#if !defined(_WIN32)
#include <sys/stat.h>
#include <unistd.h>
#endif

#define WV_URL_MAX   2048
#define WV_HTML_MAX  8192
#define WV_TITLE_MAX 200
#define WV_HISTORY   16
#define WV_FRAME_MAX (1920 * 1080)

struct ApakWebView {
    char url[WV_URL_MAX];     /* the address loadUrl() was given            */
    char title[WV_TITLE_MAX]; /* the page title the host reported           */
    char html[WV_HTML_MAX];   /* inline markup, "" when a URL is loaded     */
    char base[WV_URL_MAX];    /* base URL for inline markup                 */
    char error[WV_TITLE_MAX];
    int hasHtml;
    int dirty;                /* a render is wanted                         */
    int fresh;                /* the next request must not reuse a page     */
    int stopped;
    int scroll;

    unsigned serial;          /* the request in flight (0: none)            */
    unsigned answered;        /* the last frame's serial                    */
    unsigned consumed;        /* the frame already adopted: never read twice */
    unsigned long long askedAtMs;
    unsigned long long lastStartMs; /* for the callback timing              */
    int pending;

    uint32_t *px;
    int pxW, pxH;
    int frames;
    int status;               /* last frame's code, -1 before any           */

    /* The app's own link history, so canGoBack()/goBack() mean something. */
    char histUrl[WV_HISTORY][WV_URL_MAX];
    int histLen;
    int histAt; /* index of the current entry; -1 when empty */

    /* The app's client (setWebViewClient), which hears what happens. */
    ApakWebViewClient client;
};

static char g_dir[512];
static int g_inited;

static unsigned long long wvNowMs(void) {
#if defined(_WIN32)
    return (unsigned long long)clock() * 1000ull / (unsigned long long)CLOCKS_PER_SEC;
#else
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (unsigned long long)ts.tv_sec * 1000ull + (unsigned long long)(ts.tv_nsec / 1000000);
#endif
}

void apak_wvGlobalInit(void) {
    const char *dir;
    if (g_inited) return;
    g_inited = 1;
    dir = getenv("ANDROIDPAK_WEBVIEW_DIR");
    if (dir && *dir) snprintf(g_dir, sizeof g_dir, "%s", dir);
}

int apak_wvAvailable(void) {
    apak_wvGlobalInit();
    return g_dir[0] != '\0';
}

const char *apak_wvDir(void) {
    apak_wvGlobalInit();
    return g_dir;
}

static ApakWebView *wvAlloc(void) {
    ApakWebView *wv = (ApakWebView *)calloc(1, sizeof *wv);
    if (wv) wv->status = -1;
    return wv;
}

ApakWebView *apak_wvNew(void) {
    apak_wvGlobalInit();
    return wvAlloc();
}

void apak_wvFree(ApakWebView *wv) {
    if (!wv) return;
    free(wv->px);
    free(wv);
}

void apak_wvSetClient(ApakWebView *wv, const ApakWebViewClient *client) {
    if (!wv) return;
    if (client) wv->client = *client;
    else memset(&wv->client, 0, sizeof wv->client);
}

/* The address a page is known by: its URL, or the base URL of markup an app
 * loaded (about:blank when it named none). */
static const char *wvPageUrl(ApakWebView *wv) {
    if (wv->hasHtml) return wv->base[0] ? wv->base : "about:blank";
    return wv->url;
}

static void wvFireStarted(ApakWebView *wv, const char *url) {
    if (wv->client.onPageStarted) wv->client.onPageStarted(wv->client.user, wv, url);
}

static void wvFireFinished(ApakWebView *wv) {
    if (wv->client.onPageFinished) wv->client.onPageFinished(wv->client.user, wv, wvPageUrl(wv));
}

static void wvFireError(ApakWebView *wv, int code) {
    if (wv->client.onReceivedError)
        wv->client.onReceivedError(wv->client.user, wv, code, wv->error, wvPageUrl(wv));
}

static void wvHistoryPush(ApakWebView *wv, const char *url) {
    int i;
    if (!wv || !url || !*url) return;
    /* Walking back and then loading the same page again is not a new entry. */
    if (wv->histAt >= 0 && strcmp(wv->histUrl[wv->histAt], url) == 0) return;
    /* A new navigation after Back drops the forward entries, as a browser. */
    if (wv->histAt >= 0 && wv->histAt + 1 < wv->histLen) wv->histLen = wv->histAt + 1;
    if (wv->histLen == WV_HISTORY) {
        for (i = 1; i < WV_HISTORY; i++) memcpy(wv->histUrl[i - 1], wv->histUrl[i], WV_URL_MAX);
        wv->histLen--;
        if (wv->histAt > 0) wv->histAt--;
    }
    snprintf(wv->histUrl[wv->histLen], WV_URL_MAX, "%s", url);
    wv->histAt = wv->histLen;
    wv->histLen++;
}

void apak_wvLoadUrl(ApakWebView *wv, const char *url) {
    if (!wv) return;
    /* Android asks the client before a navigation. A true answer leaves the
     * page as it is: nothing is written, so the request, address, scroll,
     * history and onPageStarted all stay where they were. An empty address
     * is not a navigation, so it is not what the client is asked about. */
    if (url && *url && wv->client.shouldOverrideUrlLoading &&
        wv->client.shouldOverrideUrlLoading(wv->client.user, wv, url))
        return;
    wv->hasHtml = 0;
    wv->html[0] = '\0';
    wv->scroll = 0;
    wv->stopped = 0;
    wv->title[0] = '\0';
    wv->error[0] = '\0';
    if (!url || !*url) {
        snprintf(wv->error, sizeof wv->error, "loadUrl(\"\") — there is no address to open");
        wv->fresh = 1;
        wv->dirty = 1;
        return;
    }
    snprintf(wv->url, sizeof wv->url, "%s", url);
    wvHistoryPush(wv, url);
    wv->fresh = 1;
    wv->dirty = 1;
    wvFireStarted(wv, url);
}

void apak_wvLoadData(ApakWebView *wv, const char *html, const char *baseUrl) {
    if (!wv) return;
    wv->url[0] = '\0';
    wv->scroll = 0;
    wv->stopped = 0;
    wv->title[0] = '\0';
    wv->error[0] = '\0';
    wv->hasHtml = 1;
    if (html) {
        size_t n = strlen(html);
        if (n >= sizeof wv->html) n = sizeof wv->html - 1;
        memcpy(wv->html, html, n);
        wv->html[n] = '\0';
    } else {
        wv->html[0] = '\0';
    }
    if (baseUrl && *baseUrl) {
        snprintf(wv->base, sizeof wv->base, "%s", baseUrl);
    } else {
        wv->base[0] = '\0';
    }
    wv->fresh = 1;
    wv->dirty = 1;
    wvFireStarted(wv, wvPageUrl(wv));
}

const char *apak_wvUrl(ApakWebView *wv) { return wv && wv->url[0] ? wv->url : NULL; }
const char *apak_wvTitle(ApakWebView *wv) { return wv && wv->title[0] ? wv->title : NULL; }
const char *apak_wvError(ApakWebView *wv) { return wv && wv->error[0] ? wv->error : NULL; }
int apak_wvFrameCount(ApakWebView *wv) { return wv ? wv->frames : 0; }
int apak_wvStatus(ApakWebView *wv) { return wv ? wv->status : -1; }

int apak_wvCanGoBack(ApakWebView *wv) { return wv && wv->histAt > 0; }
int apak_wvCanGoForward(ApakWebView *wv) { return wv && wv->histAt >= 0 && wv->histAt + 1 < wv->histLen; }

void apak_wvGoBack(ApakWebView *wv) {
    if (!apak_wvCanGoBack(wv)) return;
    wv->histAt--;
    wv->hasHtml = 0;
    wv->html[0] = '\0';
    wv->scroll = 0;
    /* Two different arrays of the same WebView, so they cannot overlap;
     * copying through a local says that where -Wrestrict asks. */
    {
        char next[sizeof wv->url];
        snprintf(next, sizeof next, "%s", wv->histUrl[wv->histAt]);
        memcpy(wv->url, next, sizeof wv->url);
    }
    wv->fresh = 1;
    wv->dirty = 1;
    wvFireStarted(wv, wv->url);
}

void apak_wvGoForward(ApakWebView *wv) {
    if (!apak_wvCanGoForward(wv)) return;
    wv->histAt++;
    wv->hasHtml = 0;
    wv->html[0] = '\0';
    wv->scroll = 0;
    /* Two different arrays of the same WebView, so they cannot overlap;
     * copying through a local says that where -Wrestrict asks. */
    {
        char next[sizeof wv->url];
        snprintf(next, sizeof next, "%s", wv->histUrl[wv->histAt]);
        memcpy(wv->url, next, sizeof wv->url);
    }
    wv->fresh = 1;
    wv->dirty = 1;
    wvFireStarted(wv, wv->url);
}

void apak_wvReload(ApakWebView *wv) {
    if (!wv) return;
    wv->stopped = 0;
    wv->fresh = 1; /* a reload asks the server again */
    wv->dirty = 1; /* a reload keeps the address, scroll and history */
    wvFireStarted(wv, wvPageUrl(wv));
}

void apak_wvStop(ApakWebView *wv) {
    if (!wv) return;
    wv->stopped = 1;
    wv->pending = 0;
    wv->serial = 0;
}

void apak_wvScroll(ApakWebView *wv, int dy) {
    if (!wv || dy == 0) return;
    apak_wvSetScroll(wv, wv->scroll + dy);
}

void apak_wvSetScroll(ApakWebView *wv, int y) {
    if (!wv) return;
    if (y < 0) y = 0;
    if (y == wv->scroll) return;
    wv->scroll = y;
    wv->dirty = 1;
}

void apak_wvNoteNoJavascript(void) {
    static int noted;
    if (noted) return;
    noted = 1;
    fprintf(stderr,
            "[androidrt][jni] WebView.evaluateJavascript(): the runtime draws the page with JukaHub's\n"
            "[androidrt][jni]   reader, which does not hand a script's return value back — the callback is\n"
            "[androidrt][jni]   not called and nothing is guessed\n");
}

/* ── the request/frame files ─────────────────────────────────────────── */

static int wvPath(char *out, size_t cap, const char *name) {
    if (!g_dir[0]) return 0;
    snprintf(out, cap, "%s/%s", g_dir, name);
    return 1;
}

/* One line of a request: the field cannot carry a newline or a CR. */
static void wvField(FILE *f, const char *label, const char *value) {
    const char *p;
    fprintf(f, "%s", label);
    for (p = value ? value : ""; *p; p++) {
        if (*p == '\n' || *p == '\r') fputc(' ', f);
        else fputc(*p, f);
    }
    fputc('\n', f);
}

static int wvWriteRequest(ApakWebView *wv, int w, int h) {
    char tmp[600], req[600], html[600];
    FILE *f;
    if (!wvPath(req, sizeof req, "req")) return 0;
    if (!wvPath(tmp, sizeof tmp, "req.tmp")) return 0;
    f = fopen(tmp, "w");
    if (!f) return 0;
    fprintf(f, "ANDROIDRTWV1\n");
    fprintf(f, "%d %d\n", w, h);
    fprintf(f, "%u\n", wv->serial);
    fprintf(f, "%d\n", wv->scroll);
    wvField(f, "", wv->url);
    fprintf(f, "%d\n", wv->hasHtml ? 1 : 0);
    wvField(f, "", wv->base);
    /* 1: the host must ask the server, not reuse the page it already has. */
    fprintf(f, "%d\n", wv->fresh ? 1 : 0);
    fclose(f);
    if (wv->hasHtml) {
        if (!wvPath(html, sizeof html, "req.html")) return 0;
        f = fopen(html, "w");
        if (!f) return 0;
        fwrite(wv->html, 1, strlen(wv->html), f);
        fclose(f);
    }
#if defined(_WIN32)
    remove(req);
#endif
    if (rename(tmp, req) != 0) {
        remove(tmp);
        return 0;
    }
    wv->fresh = 0; /* the request out carries it; a later scroll does not */
    return 1;
}

/* Read the frame the host answered with. 1 when it was this request's. */
static int wvReadFrame(ApakWebView *wv) {
    char path[600];
    char header[300];
    unsigned serial = 0;
    int w = 0, h = 0, code = -1, got;
    size_t need, gotBytes;
    FILE *f;
    if (!wvPath(path, sizeof path, "frame")) return 0;
    f = fopen(path, "rb");
    if (!f) return 0;
    if (!fgets(header, sizeof header, f)) {
        fclose(f);
        return 0;
    }
    if (sscanf(header, "ANDROIDRTWV1 %d %d %d %u %d", &w, &h, &code, &serial, &got) != 5) {
        fclose(f);
        return 0;
    }
    if (serial != wv->serial) { /* the page on screen asked for something else */
        fclose(f);
        return 0;
    }
    /* The frame file outlives the request that asked for it. A new page keeps
     * the old serial until its request is written, so without this a page
     * load would re-adopt the previous page's picture and clear the flag that
     * asks the host for the new one. */
    if (serial == wv->consumed) {
        fclose(f);
        return 0;
    }
    if (w < 1 || h < 1 || w > 4096 || h > 4096 || (long long)w * h > WV_FRAME_MAX) {
        wv->status = 2;
        fclose(f);
        return 0;
    }
    /* The title follows the header line, then the pixels. */
    {
        char title[WV_TITLE_MAX];
        int n = got;
        if (n < 0) n = 0;
        if (n > (int)sizeof title - 1) n = (int)sizeof title - 1;
        if (n && fread(title, 1, (size_t)n, f) != (size_t)n) n = 0;
        title[n] = '\0';
        snprintf(wv->title, sizeof wv->title, "%s", n > 0 ? title : "");
    }
    if (code != 0) {
        /* A failed page: keep the reason and a frame of paper. The app's
         * client hears the frame's own code (1 the host could not fetch the
         * page, 2 the document was too big), the Browser's reason and the
         * page's address, and the page still finishes so nothing waits. */
        wv->status = code;
        snprintf(wv->error, sizeof wv->error, "%s", wv->title[0] ? wv->title : "the page could not be rendered");
        free(wv->px);
        wv->px = (uint32_t *)calloc((size_t)w * (size_t)h, sizeof(uint32_t));
        wv->pxW = w;
        wv->pxH = h;
        fclose(f);
        wv->answered = wv->serial;
        wv->consumed = wv->serial;
        wv->pending = 0;
        wv->dirty = 0;
        wvFireError(wv, code);
        wvFireFinished(wv);
        return 1;
    }
    need = (size_t)w * (size_t)h;
    if (wv->pxW != w || wv->pxH != h || !wv->px) {
        uint32_t *fresh = (uint32_t *)realloc(wv->px, need * sizeof(uint32_t));
        if (!fresh) {
            fclose(f);
            return 0;
        }
        wv->px = fresh;
        wv->pxW = w;
        wv->pxH = h;
    }
    gotBytes = fread(wv->px, sizeof(uint32_t), need, f);
    fclose(f);
    if (gotBytes != need) return 0;
    wv->status = 0;
    wv->error[0] = '\0';
    wv->frames++;
    wv->answered = wv->serial;
    wv->consumed = wv->serial;
    wv->pending = 0;
    wv->dirty = 0;
    wvFireFinished(wv);
    return 1;
}

int apak_wvRender(ApakWebView *wv, int w, int h) {
    unsigned long long now;
    if (!wv) return 0;
    if (w < 1) w = 1;
    if (h < 1) h = 1;
    if (w > 2048) w = 2048;
    if (h > 2048) h = 2048;
    if (wv->pxW != w || wv->pxH != h) wv->dirty = 1;
    if (!apak_wvAvailable()) {
        if (!wv->error[0])
            snprintf(wv->error, sizeof wv->error, "no JukaHub renderer is attached (ANDROIDPAK_WEBVIEW_DIR is unset)");
        wv->status = 3;
        return 0;
    }
    if (wv->stopped) return wv->px != NULL;
    now = wvNowMs();
    /* A request in flight answers within a few seconds; after that the host is
     * gone and the next tick asks again rather than waiting forever. */
    if (wv->pending && now - wv->askedAtMs < 5000) {
        if (wvReadFrame(wv)) return wv->px != NULL;
        return wv->px != NULL;
    }
    if (wv->pending) {
        wv->pending = 0;
        if (!wv->error[0])
            snprintf(wv->error, sizeof wv->error, "JukaHub's renderer did not answer (is the hub running?)");
        wv->status = 3;
    }
    /* First render, a new page, or a refresh of a live one: a page that is
     * just standing there does not need a new raster every frame. */
    if (!wv->dirty && wv->px && now - wv->lastStartMs < 2000) return 1;
    if (wvReadFrame(wv)) return wv->px != NULL;
    wv->serial++;
    if (!wv->serial) wv->serial = 1;
    if (!wvWriteRequest(wv, w, h)) {
        snprintf(wv->error, sizeof wv->error, "could not write a WebView request to %.120s", g_dir);
        wv->status = 3;
        return wv->px != NULL;
    }
    wv->pending = 1;
    wv->askedAtMs = now;
    wv->lastStartMs = now;
    return wv->px != NULL;
}

int apak_wvPixels(ApakWebView *wv, int *w, int *h, const uint32_t **px) {
    if (!wv || !wv->px) return 0;
    if (w) *w = wv->pxW;
    if (h) *h = wv->pxH;
    if (px) *px = wv->px;
    return 1;
}
