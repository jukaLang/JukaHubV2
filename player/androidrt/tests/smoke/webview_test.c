/* webview_test.c — the WebView bridge without JukaHub.
 *
 * The host is a directory: this test plays the host, writing exactly the frame
 * file the Go renderer writes (a header line, the title, w*h ARGB pixels) and
 * checking that the WebView asks for the right page, adopts the frame, keeps
 * the link history Android promises, and says why when there is no renderer or
 * the page failed instead of painting a blank rectangle as success.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

#include "webview.h"

static int failures;

/* The app's client: every call the bridge makes is recorded, so the test can
 * check the contract an app depends on. */
static int g_started, g_finished, g_errors, g_overrideAsked, g_override;
static int g_errorCode;
static char g_startedUrl[2400], g_errorDesc[2400], g_errorUrl[2400];
static void cbStarted(void *user, ApakWebView *wv, const char *url) {
    (void)user;
    (void)wv;
    g_started++;
    snprintf(g_startedUrl, sizeof g_startedUrl, "%s", url ? url : "");
}
static void cbFinished(void *user, ApakWebView *wv, const char *url) {
    (void)user;
    (void)wv;
    (void)url;
    g_finished++;
}
static void cbError(void *user, ApakWebView *wv, int code, const char *description, const char *url) {
    (void)user;
    (void)wv;
    g_errors++;
    g_errorCode = code;
    snprintf(g_errorDesc, sizeof g_errorDesc, "%s", description ? description : "");
    snprintf(g_errorUrl, sizeof g_errorUrl, "%s", url ? url : "");
}
static int cbOverride(void *user, ApakWebView *wv, const char *url) {
    (void)user;
    (void)wv;
    (void)url;
    g_overrideAsked++;
    return g_override;
}
static const ApakWebViewClient g_client = {NULL, cbStarted, cbFinished, cbError, cbOverride};

static void check(int ok, const char *what) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s\n", what);
        failures++;
    }
}

/* Write the frame file the way the renderer's host does. */
static void hostFrame(const char *dir, unsigned serial, int w, int h, int code, const char *title, uint32_t color) {
    char path[1024];
    FILE *f;
    int i;
    snprintf(path, sizeof path, "%s/frame.tmp", dir);
    f = fopen(path, "wb");
    if (!f) return;
    fprintf(f, "ANDROIDRTWV1 %d %d %d %u %d\n", w, h, code, serial, (int)strlen(title));
    fwrite(title, 1, strlen(title), f);
    for (i = 0; i < w * h; i++) fwrite(&color, sizeof color, 1, f);
    fclose(f);
    snprintf(path, sizeof path, "%s/frame", dir);
    {
        char tmp[1024];
        snprintf(tmp, sizeof tmp, "%s/frame.tmp", dir);
        rename(tmp, path); /* replace the old frame in one step */
    }
}

/* Read the serial and fields the WebView asked for. */
static int hostReadRequest(const char *dir, unsigned *serial, int *w, int *h, int *scroll, char *url, size_t urlCap,
                           int *html, int *fresh) {
    /* One field per line, left to right. An empty line is an empty field (a
     * loadData request has no URL), so this reads lines rather than letting a
     * whitespace-skipping scanf walk past it. */
    char path[1024], line[2400];
    FILE *f;
    snprintf(path, sizeof path, "%s/req", dir);
    f = fopen(path, "r");
    if (!f) return 0;
    /* readLine strips the terminator; 0 at EOF. */
    for (;;) {
        size_t n;
        if (!fgets(line, sizeof line, f)) {
            fclose(f);
            return 0;
        }
        n = strlen(line);
        while (n && (line[n - 1] == '\n' || line[n - 1] == '\r')) line[--n] = '\0';
        if (strncmp(line, "ANDROIDRTWV1", 12) == 0) break;
        fclose(f);
        return 0;
    }
    /* width height / serial / scroll / url / html, one field per line. */
    if (!fgets(line, sizeof line, f) || sscanf(line, "%d %d", w, h) != 2) {
        fclose(f);
        return 0;
    }
    if (!fgets(line, sizeof line, f) || sscanf(line, "%u", serial) != 1) {
        fclose(f);
        return 0;
    }
    if (!fgets(line, sizeof line, f) || sscanf(line, "%d", scroll) != 1) {
        fclose(f);
        return 0;
    }
    if (!fgets(line, sizeof line, f)) {
        fclose(f);
        return 0;
    }
    {
        size_t n = strlen(line);
        while (n && (line[n - 1] == '\n' || line[n - 1] == '\r')) line[--n] = '\0';
        snprintf(url, urlCap, "%s", line);
    }
    if (!fgets(line, sizeof line, f) || sscanf(line, "%d", html) != 1) {
        *html = 0;
        fclose(f);
        return 0;
    }
    /* The base URL's line may be empty, so it is read as a line. */
    if (!fgets(line, sizeof line, f)) {
        fclose(f);
        return 0;
    }
    if (!fgets(line, sizeof line, f) || sscanf(line, "%d", fresh) != 1) *fresh = -1;
    fclose(f);
    return 1;
}

int main(int argc, char **argv) {
    char dirTemplate[] = "/tmp/jukahub-webview-XXXXXX";
    char *dir;
    ApakWebView *wv;
    unsigned serial = 0;
    int w = 0, h = 0, scroll = -1, html = -1, fresh = -1;
    char url[2400] = {0};
    int fw = 0, fh = 0;
    const uint32_t *px = NULL;
    char path[1024];

    if (argc > 1 && strcmp(argv[1], "--no-host") == 0) {
        ApakWebView *solo;
        unsetenv("ANDROIDPAK_WEBVIEW_DIR");
        apak_wvGlobalInit();
        check(apak_wvAvailable() == 0, "with no renderer directory the WebView says so");
        solo = apak_wvNew();
        apak_wvLoadUrl(solo, "https://example.test/");
        check(apak_wvRender(solo, 320, 240) == 0, "no host: there is no frame to draw");
        check(apak_wvError(solo) != NULL && strstr(apak_wvError(solo), "no JukaHub renderer") != NULL,
              "no host: the reason names the missing renderer");
        check(apak_wvUrl(solo) != NULL, "no host: the address the app asked for is still answered");
        apak_wvFree(solo);
        printf("%s: every WebView check passed\n", failures ? "FAILURE" : "SUCCESS");
        return failures ? 1 : 0;
    }

    dir = mkdtemp(dirTemplate);
    if (!dir) {
        printf("FAIL: no temporary renderer directory\n");
        return 1;
    }
    setenv("ANDROIDPAK_WEBVIEW_DIR", dir, 1);
    apak_wvGlobalInit();
    check(apak_wvAvailable() == 1, "a renderer directory means the WebView is available");

    wv = apak_wvNew();
    apak_wvSetClient(wv, &g_client);
    apak_wvLoadUrl(wv, "https://example.test/hello");
    check(g_started == 1 && strcmp(g_startedUrl, "https://example.test/hello") == 0,
          "a load starts the page and tells the client");
    check(apak_wvUrl(wv) && strcmp(apak_wvUrl(wv), "https://example.test/hello") == 0,
          "getUrl answers the address the app loaded");
    check(apak_wvCanGoBack(wv) == 0, "a first page has nothing to go back to");
    check(apak_wvStatus(wv) == -1, "no page has been rendered yet");

    check(apak_wvRender(wv, 320, 240) == 0, "the first render asks the host and has no frame yet");
    check(hostReadRequest(dir, &serial, &w, &h, &scroll, url, sizeof url, &html, &fresh) == 1,
          "the request file is the format the renderer reads");
    check(w == 320 && h == 240, "the request carries the view's size");
    check(strcmp(url, "https://example.test/hello") == 0, "the request carries the page's address");
    check(html == 0, "a URL load sends no inline document");
    check(serial != 0, "the request carries a serial");
    check(fresh == 1, "a page load tells the host to ask the server");

    hostFrame(dir, serial, 320, 240, 0, "Example Page", 0xFF3366CCu);
    check(apak_wvRender(wv, 320, 240) == 1, "the host's frame is collected");
    check(apak_wvStatus(wv) == 0, "a rendered page reports success");
    check(apak_wvFrameCount(wv) == 1, "one frame was counted");
    check(apak_wvTitle(wv) && strcmp(apak_wvTitle(wv), "Example Page") == 0, "getTitle answers the page's title");
    check(g_finished == 1, "a page's frame finishes it and tells the client");
    check(apak_wvPixels(wv, &fw, &fh, &px) == 1 && fw == 320 && fh == 240, "the frame is the requested size");
    check(px && px[0] == 0xFF3366CCu && px[320 * 240 - 1] == 0xFF3366CCu, "the frame's pixels are the host's");

    /* Scrolling the page already on screen: the request says "not fresh", so
     * the renderer re-uses the page it holds instead of downloading it. */
    apak_wvSetScroll(wv, 6);
    apak_wvRender(wv, 320, 240);
    check(hostReadRequest(dir, &serial, &w, &h, &scroll, url, sizeof url, &html, &fresh) == 1,
          "a scroll asks for a frame");
    check(scroll == 6, "a scroll request carries the new offset");
    check(fresh == 0, "a scroll does not ask for the page again");
    check(strcmp(url, "https://example.test/hello") == 0, "a scroll keeps the page's address");
    hostFrame(dir, serial, 320, 240, 0, "Example Page", 0xFF3366CCu);
    check(apak_wvRender(wv, 320, 240) == 1, "the scrolled frame is collected");

    /* A second page, then Back: Android's history contract. */
    apak_wvLoadUrl(wv, "https://example.test/second");
    check(apak_wvCanGoBack(wv) == 1, "a second page can go back");
    apak_wvRender(wv, 320, 240);
    check(hostReadRequest(dir, &serial, &w, &h, &scroll, url, sizeof url, &html, &fresh) == 1, "the second page is requested");
    check(strcmp(url, "https://example.test/second") == 0, "the request moved to the second page");
    check(fresh == 1, "a new address is asked for from the server");
    hostFrame(dir, serial, 320, 240, 0, "Second", 0xFF112233u);
    check(apak_wvRender(wv, 320, 240) == 1, "the second page's frame is collected");

    /* An explicit reload asks again, unlike a scroll. */
    apak_wvReload(wv);
    apak_wvRender(wv, 320, 240);
    check(hostReadRequest(dir, &serial, &w, &h, &scroll, url, sizeof url, &html, &fresh) == 1, "a reload asks for a frame");
    check(fresh == 1, "a reload asks the server for the page again");
    hostFrame(dir, serial, 320, 240, 0, "Second", 0xFF112233u);
    check(apak_wvRender(wv, 320, 240) == 1, "the reloaded frame is collected");
    apak_wvGoBack(wv);
    check(apak_wvUrl(wv) && strcmp(apak_wvUrl(wv), "https://example.test/hello") == 0, "goBack restores the first URL");
    check(apak_wvCanGoForward(wv) == 1, "goBack leaves a page to go forward to");
    apak_wvGoForward(wv);
    check(apak_wvUrl(wv) && strcmp(apak_wvUrl(wv), "https://example.test/second") == 0, "goForward restores it");

    /* loadData: the inline document travels beside the request. */
    apak_wvLoadData(wv, "<html><body>inline</body></html>", "https://example.test/");
    apak_wvRender(wv, 320, 240);
    check(hostReadRequest(dir, &serial, &w, &h, &scroll, url, sizeof url, &html, &fresh) == 1, "an inline page is requested");
    check(html == 1, "the request says the markup is inline");
    snprintf(path, sizeof path, "%s/req.html", dir);
    {
        FILE *f = fopen(path, "r");
        char body[256] = {0};
        if (f) {
            size_t n = fread(body, 1, sizeof body - 1, f);
            body[n] = '\0';
            fclose(f);
        }
        check(strstr(body, "inline") != NULL, "the inline markup is in req.html");
    }
    hostFrame(dir, serial, 320, 240, 0, "Inline", 0xFFFFFFFFu);
    check(apak_wvRender(wv, 320, 240) == 1, "the inline page's frame is collected");

    /* A page the renderer could not fetch is reported, not painted as success. */
    apak_wvLoadUrl(wv, "https://example.test/broken");
    apak_wvRender(wv, 320, 240);
    check(hostReadRequest(dir, &serial, &w, &h, &scroll, url, sizeof url, &html, &fresh) == 1, "the broken page is requested");
    {
        int finishedBefore = g_finished;
        hostFrame(dir, serial, 320, 240, 1, "Could not reach example.test", 0u);
        apak_wvRender(wv, 320, 240);
    check(apak_wvStatus(wv) == 1, "a failed page reports its own code");
    check(apak_wvError(wv) && strstr(apak_wvError(wv), "Could not reach") != NULL,
          "the failure's reason is the host's message");
    check(g_errors == 1 && g_errorCode == 1, "a page the Browser cannot fetch reaches onReceivedError once");
    check(strstr(g_errorDesc, "Could not reach") != NULL,
          "onReceivedError's description is the Browser's reason");
    check(strcmp(g_errorUrl, "https://example.test/broken") == 0,
          "onReceivedError's url is the page's address");
    check(g_finished == finishedBefore + 1,
          "a failed page still finishes so the app is not left waiting");
    }

    /* The frame's own code reaches the client: 2 is a document too big. */
    apak_wvLoadUrl(wv, "https://example.test/huge");
    apak_wvRender(wv, 320, 240);
    check(hostReadRequest(dir, &serial, &w, &h, &scroll, url, sizeof url, &html, &fresh) == 1,
          "the too-big page is requested");
    hostFrame(dir, serial, 320, 240, 2, "The document is too big", 0u);
    apak_wvRender(wv, 320, 240);
    check(g_errors == 2 && g_errorCode == 2, "a document too big reaches onReceivedError with code 2");
    check(strstr(g_errorDesc, "too big") != NULL, "the second failure carries its own reason");

    /* A stale frame must not paint over a newer page. */
    apak_wvLoadUrl(wv, "https://example.test/fresh");
    apak_wvRender(wv, 320, 240);
    {
        unsigned freshSerial = 0;
        int before = apak_wvFrameCount(wv);
        hostReadRequest(dir, &freshSerial, &w, &h, &scroll, url, sizeof url, &html, &fresh);
        hostFrame(dir, freshSerial - 1, 320, 240, 0, "Stale", 0xFF00FF00u);
        apak_wvRender(wv, 320, 240);
        check(apak_wvFrameCount(wv) == before, "a frame from an older serial is ignored");
        hostFrame(dir, freshSerial, 320, 240, 0, "Fresh", 0xFF00FFFFu);
        check(apak_wvRender(wv, 320, 240) == 1, "the new page's frame is taken");
        check(apak_wvFrameCount(wv) == before + 1, "exactly one new frame was adopted");
        check(apak_wvPixels(wv, &fw, &fh, &px) == 1 && px[0] == 0xFF00FFFFu, "the new page's pixels are on screen");
    }

    /* The client decides a navigation: true refuses it (the page, the request
     * and onPageStarted stay as they are), false loads the new page. */
    {
        int framesBefore = apak_wvFrameCount(wv);
        int startedBefore = g_started;
        int askedBefore = g_overrideAsked;
        g_override = 1;
        apak_wvLoadUrl(wv, "https://example.test/refused");
        check(g_overrideAsked == askedBefore + 1, "a navigation consults shouldOverrideUrlLoading");
        check(g_started == startedBefore, "a refused navigation does not start the page");
        check(apak_wvUrl(wv) && strcmp(apak_wvUrl(wv), "https://example.test/fresh") == 0,
              "an override returning true leaves the page as it is");
        apak_wvRender(wv, 320, 240);
        check(apak_wvFrameCount(wv) == framesBefore, "a refused navigation asks the host for nothing");

        g_override = 0;
        apak_wvLoadUrl(wv, "https://example.test/after");
        check(g_overrideAsked == askedBefore + 2, "the client is asked about the next navigation too");
        check(g_started == startedBefore + 1 && strcmp(g_startedUrl, "https://example.test/after") == 0,
              "an override returning false starts the new page");
        apak_wvRender(wv, 320, 240);
        check(hostReadRequest(dir, &serial, &w, &h, &scroll, url, sizeof url, &html, &fresh) == 1 &&
                  strcmp(url, "https://example.test/after") == 0,
              "an override returning false loads the new page");
        hostFrame(dir, serial, 320, 240, 0, "After", 0xFF223344u);
        check(apak_wvRender(wv, 320, 240) == 1, "the allowed navigation's frame is collected");
    }

    apak_wvFree(wv);
    {
        char command[1600];
        snprintf(command, sizeof command, "rm -rf '%s'", dir);
        if (system(command) != 0) printf("NOTE: could not remove %s\n", dir);
    }
    printf("%s: every WebView check passed\n", failures ? "FAILURE" : "SUCCESS");
    return failures ? 1 : 0;
}
