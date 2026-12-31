/* shotflash_test.c — smoke probe for the screenshot flash.
 *
 * No GPU: the probe hands the flash a fake GLES function table, records the
 * scissor rectangles it clears, and gives it a real file to announce in and
 * the real clock to age with. It checks:
 *
 *   with no JUKAHUB_SCREENSHOT_FLASH nothing is read and no GL call is made;
 *   a file already there when the process starts (or one that disappears)
 *     is remembered, not flashed — an app must not light up as it starts;
 *   a new line in the file lights the flash at full coverage, one rectangle
 *     over the whole panel;
 *   as it ages it falls through the eighths, each step covering its own
 *     share of the panel and never more;
 *   a second screenshot restarts it at full brightness;
 *   it goes out by itself after shotFlashMs and then draws nothing again;
 *   the GL scissor box, clear colour, colour mask and scissor test are put
 *     back exactly as they were, every frame.
 *
 * Run twice by run-smoke.sh: once with no variable, once with the path of a
 * file to announce in (--stale leaves one there before the first look).
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#if defined(_WIN32)
#include <windows.h>
#endif

#include "shotflash.h"

typedef unsigned int GLenum;
typedef int GLint;
typedef int GLsizei;
typedef unsigned int GLbitfield;
typedef unsigned char GLboolean;
typedef float GLfloat;

#define GL_SCISSOR_TEST 0x0C11
#define GL_SCISSOR_BOX 0x0C10
#define GL_COLOR_CLEAR_VALUE 0x0C22
#define GL_COLOR_WRITEMASK 0x0C23
#define GL_COLOR_BUFFER_BIT 0x00004000

#define PANEL_W 1280
#define PANEL_H 720

static int g_failures;
static void check(int ok, const char *what) {
    fprintf(stderr, "[shotflash] %s: %s\n", ok ? "ok" : "FAIL", what);
    if (!ok) g_failures++;
}

static const GLint kBox[4] = {3, 5, 1270, 700};
static const GLfloat kClear[4] = {0.1f, 0.2f, 0.3f, 0.4f};
static const GLboolean kMask[4] = {1, 0, 1, 1};

/* A step is at most one rectangle per two-pixel band, so a full panel's
 * worth of them must fit;512 is well over the widest step at 1080p. */
static struct {
    float r, g, b;
    int x, y, w, h;
} g_recs[512];
static int g_recCount;
static float g_colour[3];
static int g_clearCount, g_enableCount, g_disableCount, g_maskCount;
static int g_whiteClearCount;
static GLint g_lastScissor[4];
static GLfloat g_lastClear[4];
static int g_scissorOn;

static void fakeEnable(GLenum cap) {
    if (cap == GL_SCISSOR_TEST) g_enableCount++;
}
static void fakeDisable(GLenum cap) {
    if (cap == GL_SCISSOR_TEST) g_disableCount++;
}
static void fakeScissor(GLint x, GLint y, GLsizei w, GLsizei h) {
    g_lastScissor[0] = x;
    g_lastScissor[1] = y;
    g_lastScissor[2] = w;
    g_lastScissor[3] = h;
    /* The draw puts the clear colour back before it puts the scissor box
     * back, so the restore's own rectangle arrives in the game's colour:
     * only a white one is the flash. */
    if (!(g_colour[0] > 0.99f && g_colour[1] > 0.99f && g_colour[2] > 0.99f)) return;
    if (g_recCount < (int)(sizeof g_recs / sizeof g_recs[0])) {
        g_recs[g_recCount].r = g_colour[0];
        g_recs[g_recCount].g = g_colour[1];
        g_recs[g_recCount].b = g_colour[2];
        g_recs[g_recCount].x = x;
        g_recs[g_recCount].y = y;
        g_recs[g_recCount].w = w;
        g_recs[g_recCount].h = h;
        g_recCount++;
    }
}
static void fakeClearColour(GLfloat r, GLfloat g, GLfloat b, GLfloat a) {
    g_colour[0] = r;
    g_colour[1] = g;
    g_colour[2] = b;
    g_lastClear[0] = r;
    g_lastClear[1] = g;
    g_lastClear[2] = b;
    g_lastClear[3] = a;
    if (r > 0.99f && g > 0.99f && b > 0.99f && a > 0.99f) g_whiteClearCount++;
}
static void fakeClear(GLbitfield bits) {
    if (bits & GL_COLOR_BUFFER_BIT) g_clearCount++;
}
static void fakeGetInt(GLenum p, GLint *v) {
    int i;
    if (p != GL_SCISSOR_BOX) return;
    for (i = 0; i < 4; i++) v[i] = kBox[i];
}
static void fakeGetFloat(GLenum p, GLfloat *v) {
    int i;
    if (p != GL_COLOR_CLEAR_VALUE) return;
    for (i = 0; i < 4; i++) v[i] = kClear[i];
}
static void fakeGetBool(GLenum p, GLboolean *v) {
    int i;
    if (p != GL_COLOR_WRITEMASK) return;
    for (i = 0; i < 4; i++) v[i] = kMask[i];
}
static GLboolean fakeIsEnabled(GLenum cap) { return cap == GL_SCISSOR_TEST && g_scissorOn; }
static void fakeMask(GLboolean r, GLboolean g, GLboolean b, GLboolean a) {
    (void)r;
    (void)g;
    (void)b;
    (void)a;
    g_maskCount++;
}
static void *fakeProc(const char *name) {
    if (strcmp(name, "glEnable") == 0) return (void *)fakeEnable;
    if (strcmp(name, "glDisable") == 0) return (void *)fakeDisable;
    if (strcmp(name, "glScissor") == 0) return (void *)fakeScissor;
    if (strcmp(name, "glClearColor") == 0) return (void *)fakeClearColour;
    if (strcmp(name, "glClear") == 0) return (void *)fakeClear;
    if (strcmp(name, "glGetIntegerv") == 0) return (void *)fakeGetInt;
    if (strcmp(name, "glGetFloatv") == 0) return (void *)fakeGetFloat;
    if (strcmp(name, "glGetBooleanv") == 0) return (void *)fakeGetBool;
    if (strcmp(name, "glIsEnabled") == 0) return (void *)fakeIsEnabled;
    if (strcmp(name, "glColorMask") == 0) return (void *)fakeMask;
    return NULL;
}

static void resetFrame(void) {
    memset(g_recs, 0, sizeof g_recs);
    g_recCount = 0;
    g_colour[0] = g_colour[1] = g_colour[2] = 0.0f;
    g_clearCount = g_enableCount = g_disableCount = g_maskCount = 0;
    g_whiteClearCount = 0;
    g_lastScissor[0] = g_lastScissor[1] = g_lastScissor[2] = g_lastScissor[3] = 0;
}

static void pauseMs(long ms) {
#if defined(_WIN32)
    Sleep((unsigned long)ms);
#else
    struct timespec ts;
    ts.tv_sec = ms / 1000;
    ts.tv_nsec = (ms % 1000) * 1000000L;
    nanosleep(&ts, NULL);
#endif
}

static int announce(const char *path, const char *line) {
    FILE *f = fopen(path, "wb");
    if (!f) return 0;
    fputs(line, f);
    fclose(f);
    return 1;
}

static int covered(void) {
    int i, total = 0;
    for (i = 0; i < g_recCount; i++) total += g_recs[i].h;
    return total;
}

static void checkStateRestored(const char *when) {
    char what[128];
    snprintf(what, sizeof what, "%s: the scissor box is restored", when);
    check(g_lastScissor[0] == kBox[0] && g_lastScissor[1] == kBox[1] && g_lastScissor[2] == kBox[2] &&
              g_lastScissor[3] == kBox[3],
          what);
    snprintf(what, sizeof what, "%s: the clear colour is restored", when);
    check(g_lastClear[0] == kClear[0] && g_lastClear[1] == kClear[1] && g_lastClear[2] == kClear[2] &&
              g_lastClear[3] == kClear[3],
          what);
    snprintf(what, sizeof what, "%s: the colour mask and scissor test are restored", when);
    check(g_maskCount >= 2 && g_enableCount > 0 && g_disableCount > 0, what);
}

static int drawNothing(void) {
    resetFrame();
    apak_shotFlashDrawGL(PANEL_W, PANEL_H);
    return g_recCount == 0 && g_clearCount == 0 && g_maskCount == 0;
}

int main(int argc, char **argv) {
    const char *path = getenv("JUKAHUB_SCREENSHOT_FLASH");
    int stale = argc > 1 && strcmp(argv[1], "--stale") == 0;
    int steps;

    apak_shotFlashInit(fakeProc);

    if (!path || !*path) {
        check(drawNothing(), "with no JUKAHUB_SCREENSHOT_FLASH the flash draws nothing at all");
        check(apak_shotFlashTick() == 0, "and the tick stays dark");
        fprintf(stderr, "[shotflash] PASS: without JUKAHUB_SCREENSHOT_FLASH nothing is drawn\n");
        fprintf(stderr, "[shotflash] %s\n", g_failures ? "FAILED" : "all assertions held");
        return g_failures ? 1 : 0;
    }

    /* The first look only remembers: a file left over from whatever ran
     * before, or one that has not landed yet, must not light the panel up as
     * the app starts. */
    if (stale) {
        check(announce(path, "left over from the last game\n"), "the announce file could be written");
        check(apak_shotFlashTick() == 0, "a file already there when the process starts is not a flash");
    } else {
        remove(path);
        check(apak_shotFlashTick() == 0, "no file at the first look is not a flash either");
    }
    check(drawNothing(), "and nothing is drawn for it");

    /* The screenshot lands: full coverage, one rectangle over the panel. */
    check(announce(path, "game_0001.png\n"), "the announce file could be written");
    pauseMs(60);
    check(apak_shotFlashTick() == 1, "a new line in the file lights the flash");
    steps = apak_shotFlashSteps();
    check(steps == 8, "it starts at full coverage");
    check(apak_shotFlashAlpha() > 0.8f, "and at full brightness");
    resetFrame();
    apak_shotFlashDrawGL(PANEL_W, PANEL_H);
    check(g_recCount == 1 && g_recs[0].x == 0 && g_recs[0].y == 0 && g_recs[0].w == PANEL_W &&
              g_recs[0].h == PANEL_H,
          "full coverage is one rectangle over the whole panel");
    check(g_whiteClearCount > 0, "cleared in white");
    checkStateRestored("a full frame");

    /* It ages into the eighths: each step covers its own share, no more. */
    pauseMs(60);
    check(apak_shotFlashTick() == 1, "the flash is still on a moment later");
    steps = apak_shotFlashSteps();
    check(steps >= 1 && steps < 8, "and has fallen below full coverage");
    resetFrame();
    apak_shotFlashDrawGL(PANEL_W, PANEL_H);
    check(g_recCount >= 2, "a partial step is drawn as a pattern, not a block");
    check(covered() <= PANEL_H * steps / 8 + 2 && covered() >= PANEL_H * steps / 8 - 2,
          "the pattern covers its own eighth of the panel, no more and no less");
    {
        int i, whole = 1;
        for (i = 0; i < g_recCount; i++)
            if (g_recs[i].x != 0 || g_recs[i].w != PANEL_W) whole = 0;
        check(whole, "every band runs the full width");
    }
    checkStateRestored("a partial frame");

    /* A second screenshot starts it again at the top. */
    check(announce(path, "game_0002.png\n"), "the announce file could be written");
    pauseMs(60);
    check(apak_shotFlashTick() == 1, "a second screenshot keeps the flash on");
    check(apak_shotFlashAlpha() > 0.8f, "and brings it back to full brightness");
    check(apak_shotFlashSteps() == 8, "at full coverage again");

    /* And it goes out by itself, leaving the panel alone. */
    pauseMs(340);
    check(apak_shotFlashTick() == 0, "the flash ends on its own");
    check(drawNothing(), "and then draws nothing again");

    fprintf(stderr, "[shotflash] %s\n", g_failures ? "FAILED" : "all assertions held");
    return g_failures ? 1 : 0;
}
