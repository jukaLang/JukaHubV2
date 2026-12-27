/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* webview.h — Android's android.webkit.WebView, answered by JukaHub's browser.
 *
 * AndroidRT has no HTML engine and does not need its own: JukaHub already
 * ships one (the Browser's page parser, CSS cascade and painter). A WebView
 * here is therefore a *client* of that renderer. The two processes meet in a
 * directory the Go launcher passes as ANDROIDPAK_WEBVIEW_DIR:
 *
 *   <dir>/req        the page the app asked for (this file is written last,
 *                    so the host never reads half a request)
 *   <dir>/req.html   loadData()/loadDataWithBaseURL()'s markup, when used
 *   <dir>/frame      the rendered frame: a header line, then w*h ARGB pixels
 *
 * The request file is plain text, one field per line:
 *
 *   ANDROIDRTWV1
 *   <width> <height>
 *   <serial>
 *   <scroll>                          pixels scrolled down the page
 *   <url>                             the address, empty for inline HTML
 *   <html?>                           1 when req.html holds the document
 *   <base>                            the base URL for inline HTML, else empty
 *   <fresh?>                          1 when the host must ask the server again
 *
 * A host may keep one renderer alive for the app's whole session. Then a
 * request with fresh 0 for the page it already loaded is a scroll: the host
 * re-lays that page out at the new offset instead of fetching it again.
 * loadUrl, loadData, Back, Forward and reload set fresh; a scroll does not.
 *
 * The frame answers with its own serial, so a stale frame from the previous
 * page is never drawn over the new one:
 *
 *   ANDROIDRTWV1 <width> <height> <code> <serial> <titleLen>\n
 *   <title bytes><w*h ARGB pixels>
 *
 * code 0 means the page was rendered; 1 that the host could not fetch it (the
 * title then carries the reason, one line); 2 that the document was too big.
 *
 * Nothing here fakes success: with no host attached, apak_wvAvailable() is 0
 * and the WebView draws the reason instead of a blank rectangle, while
 * WebViewClient callbacks still fire so the app is not left waiting.
 */
#ifndef ANDROIDRT_WEBVIEW_H
#define ANDROIDRT_WEBVIEW_H

#include <stdint.h>

typedef struct ApakWebView ApakWebView;

/* Read ANDROIDPAK_WEBVIEW_DIR once. Safe to call repeatedly. */
void apak_wvGlobalInit(void);
/* 1 when a renderer directory is configured (the host may still not answer). */
int apak_wvAvailable(void);
/* The directory in use, "" when none. */
const char *apak_wvDir(void);

ApakWebView *apak_wvNew(void);
void apak_wvFree(ApakWebView *wv);

/* loadUrl / loadData / loadDataWithBaseURL. Both mark the view for a render. */
void apak_wvLoadUrl(ApakWebView *wv, const char *url);
void apak_wvLoadData(ApakWebView *wv, const char *html, const char *baseUrl);
/* goBack/goForward/reload: the URL history the app can walk. */
int apak_wvCanGoBack(ApakWebView *wv);
int apak_wvCanGoForward(ApakWebView *wv);
void apak_wvGoBack(ApakWebView *wv);
void apak_wvGoForward(ApakWebView *wv);
void apak_wvReload(ApakWebView *wv);
void apak_wvStop(ApakWebView *wv);
const char *apak_wvUrl(ApakWebView *wv);
const char *apak_wvTitle(ApakWebView *wv);
/* JS is not interpreted for app pages (JukaHub's reader runs a page's own
 * scripts, but an app's evaluateJavascript() result is a separate contract):
 * the call is refused once in the log rather than answered with a wrong value. */
void apak_wvNoteNoJavascript(void);
void apak_wvScroll(ApakWebView *wv, int dy);
void apak_wvSetScroll(ApakWebView *wv, int y);

/* Ask for (or collect) the rendered page at w x h. Returns 1 when
 * apak_wvPixels() holds a frame; the request is rate-limited, so calling this
 * once a frame is what a view does. */
int apak_wvRender(ApakWebView *wv, int w, int h);
int apak_wvPixels(ApakWebView *wv, int *w, int *h, const uint32_t **px);
int apak_wvFrameCount(ApakWebView *wv);
int apak_wvStatus(ApakWebView *wv); /* last page's code, -1 before any */
const char *apak_wvError(ApakWebView *wv);

/* -- the app's WebViewClient -----------------------------------------
 *
 * setWebViewClient() registers the app's client. That is Android's contract,
 * kept on the runtime's side so it can be tested without a Java object (the
 * JNI thunks that call the app's Java object live in jnibase.c):
 *
 *   onPageStarted             a load began: loadUrl, loadData, Back,
 *                             Forward or reload. A navigation the client
 *                             took with shouldOverrideUrlLoading (a
 *                             non-zero answer) does not fire it.
 *   onPageFinished            the page's frame arrived, failed or not.
 *   onReceivedError           the page could not be loaded. The code is the
 *                             frame header's own, never a guessed Android
 *                             ERROR_* value: 1 when the host could not
 *                             fetch the page, 2 when the document was too
 *                             big. The description is the host's reason
 *                             (the Browser's sentence) and the url is the
 *                             page's address ("about:blank" for markup
 *                             an app loaded with loadData).
 *   shouldOverrideUrlLoading  called before a loadUrl navigation. A non-zero
 *                             answer leaves the page as it is: no request
 *                             is written and the address, scroll, history
 *                             and onPageStarted do not change. loadData()
 *                             is not consulted, as on Android.
 *
 * A null member is not called; apak_wvSetClient(wv, NULL) clears all of
 * them. evaluateJavascript() and addJavascriptInterface() stay out of this
 * contract: the bridge refuses them once in the log instead of faking them.
 */
typedef struct ApakWebViewClient {
    void *user; /* passed back to every callback (jnibase.c: the app's
                 * WebView object that registered the client) */
    void (*onPageStarted)(void *user, ApakWebView *wv, const char *url);
    void (*onPageFinished)(void *user, ApakWebView *wv, const char *url);
    void (*onReceivedError)(void *user, ApakWebView *wv, int code, const char *description,
                            const char *url);
    int (*shouldOverrideUrlLoading)(void *user, ApakWebView *wv, const char *url);
} ApakWebViewClient;

void apak_wvSetClient(ApakWebView *wv, const ApakWebViewClient *client);

#endif /* ANDROIDRT_WEBVIEW_H */
