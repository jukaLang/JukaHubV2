/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* shotflash.c — see shotflash.h.
 *
 * The clock mirrors JukaHub's own flash (player/shotpreview.go shotFlashMs
 * and shotFlashRender): 320 ms, bright at once and easing out as 235·(1−t)²,
 * with the same Reduced-motion peak left out because there is no config out
 * here — the runtime reads what the app presents and nothing else.
 *
 * The GL path cannot follow the curve exactly. glClear replaces the pixel it
 * touches: it does not blend, so a translucent white is not available with
 * the scissor-and-clear vocabulary the game's context is guaranteed to have
 * (no shader, program, buffer or texture may be assumed — see touchoverlay.c).
 * It therefore covers the screen in eighths instead, the bands of each eighth
 * taken in bit-reversed order so the white stays spread over the whole panel
 * at every step: a dissolve rather than a wipe. The SDL window the Java
 * activity draws into does blend, so it draws the curve itself from
 * apak_shotFlashAlpha().
 */
#include "shotflash.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

/* shotFlashMs in player/shotpreview.go. */
#define SHOT_FLASH_US 320000LL
/* How often the announce file is read. A presented frame is about 16 ms and
 * the file is one short line on tmpfs, so twenty reads a second is nothing
 * beside the swap they ride along with. */
#define SHOT_POLL_US 50000LL
/* Coverage steps the replace-only path has, and the pixels one dither band
 * covers: at a 720p panel a period is 16 px, fine enough to read as a wash
 * and cheap enough that the widest step is under 300 scissor clears. */
#define SHOT_STEPS 8
#define SHOT_BAND 2
/* The announce file is one path; a longer line is compared by its head. */
#define SHOT_PATH_MAX 256

/* Which band of each eight goes white first: bit-reversed, so every step
 * spreads its white across the period instead of filling it from the top. */
static const unsigned char shotBandRank[SHOT_STEPS] = {0, 4, 2, 6, 1, 5, 3, 7};

static struct {
    const char *path; /* JUKAHUB_SCREENSHOT_FLASH, resolved once  */
    int pathLooked;
    int primed;             /* the first look has been taken        */
    int present;            /* the file was there at the last look  */
    char last[SHOT_PATH_MAX];
    int lastLen;
    long long startUs;      /* the flash began at, 0 = none         */
    long long pollUs;       /* the last read, 0 = never             */
    float alpha;            /* this frame's brightness, 0..1        */
    int steps;              /* this frame's coverage, 0..SHOT_STEPS */
} S;

/* ── the clock and the file ───────────────────────────────────────────── */

static long long shotNowUs(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (long long)ts.tv_sec * 1000000LL + ts.tv_nsec / 1000;
}

/* Look for a new screenshot. The first look only primes: the file may be
 * left over from whatever ran before this app, and a stale file must not
 * flash the moment the app starts. From then on a file appearing or its
 * line changing is one screenshot. */
static void shotPoll(long long now) {
    char buf[SHOT_PATH_MAX];
    size_t n = 0;
    FILE *f;
    int have = 0;

    f = fopen(S.path, "rb");
    if (f) {
        n = fread(buf, 1, sizeof buf, f);
        fclose(f);
        have = 1;
    }
    if (!S.primed) {
        S.primed = 1;
        S.present = have;
        if (have) {
            memcpy(S.last, buf, n);
            S.lastLen = (int)n;
        }
        return;
    }
    if (!have) {
        /* Deleted is not a screenshot; remember it is gone so the next file
         * to land counts as one. */
        S.present = 0;
        return;
    }
    if (S.present && (int)n == S.lastLen && memcmp(buf, S.last, n) == 0) return;
    memcpy(S.last, buf, n);
    S.lastLen = (int)n;
    S.present = 1;
    S.startUs = now;
}

int apak_shotFlashTick(void) {
    long long now, left;
    double t;

    if (!S.pathLooked) {
        S.pathLooked = 1;
        S.path = getenv("JUKAHUB_SCREENSHOT_FLASH");
        if (S.path && !*S.path) S.path = NULL;
    }
    if (!S.path) {
        S.startUs = 0;
        S.alpha = 0.0f;
        S.steps = 0;
        return 0;
    }
    now = shotNowUs();
    if (S.pollUs == 0 || now - S.pollUs >= SHOT_POLL_US) {
        S.pollUs = now;
        shotPoll(now);
    }
    if (S.startUs == 0) {
        S.alpha = 0.0f;
        S.steps = 0;
        return 0;
    }
    left = SHOT_FLASH_US - (now - S.startUs);
    if (left <= 0) {
        S.startUs = 0;
        S.alpha = 0.0f;
        S.steps = 0;
        return 0;
    }
    t = (double)left / (double)SHOT_FLASH_US;
    S.alpha = (float)(235.0 / 255.0 * t * t);
    S.steps = (int)(S.alpha * SHOT_STEPS + 0.999f); /* ceil: never blank early */
    if (S.steps > SHOT_STEPS) S.steps = SHOT_STEPS;
    if (S.steps < 1) S.steps = 1;
    return 1;
}

float apak_shotFlashAlpha(void) { return S.alpha; }

int apak_shotFlashSteps(void) { return S.steps; }

/* ── the GL draw ──────────────────────────────────────────────────────── */

typedef unsigned int GLenum;
typedef int GLint;
typedef int GLsizei;
typedef unsigned int GLbitfield;
typedef unsigned char GLboolean;
typedef float GLfloat;

typedef void (*PFN_GLENABLE)(GLenum);
typedef void (*PFN_GLDISABLE)(GLenum);
typedef void (*PFN_GLSCISSOR)(GLint, GLint, GLsizei, GLsizei);
typedef void (*PFN_GLCLEARCOLOR)(GLfloat, GLfloat, GLfloat, GLfloat);
typedef void (*PFN_GLCLEAR)(GLbitfield);
typedef void (*PFN_GLGETINTEGERV)(GLenum, GLint *);
typedef void (*PFN_GLGETFLOATV)(GLenum, GLfloat *);
typedef void (*PFN_GLGETBOOLEANV)(GLenum, GLboolean *);
typedef GLboolean (*PFN_GLISENABLED)(GLenum);
typedef void (*PFN_GLCOLORMASK)(GLboolean, GLboolean, GLboolean, GLboolean);

#define GL_SCISSOR_BOX 0x0C10
#define GL_SCISSOR_TEST 0x0C11
#define GL_COLOR_CLEAR_VALUE 0x0C22
#define GL_COLOR_WRITEMASK 0x0C23
#define GL_COLOR_BUFFER_BIT 0x00004000

static struct {
    int tried, ready;
    ApakShotGetProc getProc;
    PFN_GLENABLE glEnable;
    PFN_GLDISABLE glDisable;
    PFN_GLSCISSOR glScissor;
    PFN_GLCLEARCOLOR glClearColor;
    PFN_GLCLEAR glClear;
    PFN_GLGETINTEGERV glGetIntegerv;
    PFN_GLGETFLOATV glGetFloatv;
    PFN_GLGETBOOLEANV glGetBooleanv;
    PFN_GLISENABLED glIsEnabled;
    PFN_GLCOLORMASK glColorMask;
} G;

void apak_shotFlashInit(ApakShotGetProc getProc) {
    if (getProc) G.getProc = getProc;
}

static int glLoad(void) {
    if (G.tried) return G.ready;
    G.tried = 1;
    if (!G.getProc) return 0;
    G.glEnable = (PFN_GLENABLE)G.getProc("glEnable");
    G.glDisable = (PFN_GLDISABLE)G.getProc("glDisable");
    G.glScissor = (PFN_GLSCISSOR)G.getProc("glScissor");
    G.glClearColor = (PFN_GLCLEARCOLOR)G.getProc("glClearColor");
    G.glClear = (PFN_GLCLEAR)G.getProc("glClear");
    G.glGetIntegerv = (PFN_GLGETINTEGERV)G.getProc("glGetIntegerv");
    G.glGetFloatv = (PFN_GLGETFLOATV)G.getProc("glGetFloatv");
    G.glGetBooleanv = (PFN_GLGETBOOLEANV)G.getProc("glGetBooleanv");
    G.glIsEnabled = (PFN_GLISENABLED)G.getProc("glIsEnabled");
    G.glColorMask = (PFN_GLCOLORMASK)G.getProc("glColorMask");
    G.ready = G.glEnable && G.glDisable && G.glScissor && G.glClearColor && G.glClear && G.glGetIntegerv &&
              G.glGetFloatv && G.glGetBooleanv && G.glIsEnabled && G.glColorMask;
    if (!G.ready) fprintf(stderr, "[androidrt] shot flash: the game's GLES lacks the entries to draw it\n");
    return G.ready;
}

void apak_shotFlashDrawGL(int width, int height) {
    GLint box[4];
    GLfloat clear[4];
    GLboolean mask[4];
    GLboolean scissorOn;
    int steps = S.steps, y, run = -1, runEnd = 0;

    if (steps <= 0 || width <= 0 || height <= 0) return;
    if (!glLoad()) return;

    G.glGetIntegerv(GL_SCISSOR_BOX, box);
    G.glGetFloatv(GL_COLOR_CLEAR_VALUE, clear);
    G.glGetBooleanv(GL_COLOR_WRITEMASK, mask);
    scissorOn = G.glIsEnabled(GL_SCISSOR_TEST);

    G.glEnable(GL_SCISSOR_TEST);
    G.glColorMask(1, 1, 1, 1);
    G.glClearColor(1.0f, 1.0f, 1.0f, 1.0f);

    /* Bands of SHOT_BAND px down the panel; the bands whose rank is below
     * this frame's step go white, adjacent ones merged into one rectangle so
     * a full step is a single clear. */
    for (y = 0; y < height; y += SHOT_BAND) {
        int end = y + SHOT_BAND < height ? y + SHOT_BAND : height;
        int on = shotBandRank[(y / SHOT_BAND) & (SHOT_STEPS - 1)] < steps;
        if (on) {
            if (run < 0) run = y;
            runEnd = end;
        } else if (run >= 0) {
            G.glScissor(0, run, width, runEnd - run);
            G.glClear(GL_COLOR_BUFFER_BIT);
            run = -1;
        }
    }
    if (run >= 0) {
        G.glScissor(0, run, width, runEnd - run);
        G.glClear(GL_COLOR_BUFFER_BIT);
    }

    G.glClearColor(clear[0], clear[1], clear[2], clear[3]);
    G.glScissor(box[0], box[1], box[2], box[3]);
    G.glColorMask(mask[0], mask[1], mask[2], mask[3]);
    if (scissorOn) G.glEnable(GL_SCISSOR_TEST);
    else G.glDisable(GL_SCISSOR_TEST);
}
