/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* touchoverlay.c — see touchoverlay.h.
 *
 * The overlay is drawn with glScissor + glClear only: GLES 2.0 and 3.0 both
 * have them, and they need no shader, program, buffer or texture that the
 * game's context could lack. Every changed piece of state is saved and put
 * back, so the game's next frame starts as it left off.
 */
#include "touchoverlay.h"

#include <stdio.h>
#include <string.h>

#include "virtualmouse.h"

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
    ApakOverlayGetProc getProc;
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

void apak_touchOverlayInit(ApakOverlayGetProc getProc) {
    if (getProc) G.getProc = getProc;
}

static int load(void) {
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
    G.ready = G.glEnable && G.glDisable && G.glScissor && G.glClearColor && G.glClear &&
              G.glGetIntegerv && G.glGetFloatv && G.glGetBooleanv && G.glIsEnabled && G.glColorMask;
    if (!G.ready) fprintf(stderr, "[androidrt] overlay: the game's GLES lacks the entries to draw the touch controls\n");
    return G.ready;
}

static void colour(float r, float g, float b) {
    G.glClearColor(r, g, b, 1.0f);
}

/* One opaque rectangle in window pixels, origin bottom-left (GL's). */
static void rect(int x, int y, int w, int h) {
    if (w <= 0 || h <= 0) return;
    G.glScissor(x, y, w, h);
    G.glClear(GL_COLOR_BUFFER_BIT);
}

static int clamp(int v, int lo, int hi) { return v < lo ? lo : v > hi ? hi : v; }

void apak_touchOverlayDraw(int width, int height) {
    float px, py, sx, sy;
    int down;
    float scale;
    int base, knob, inset, travel, margin;
    int bx, by, ax, ay, aSize;
    int knobX, knobY, dot;
    int dotX, dotY;
    GLint box[4];
    GLfloat clear[4];
    GLboolean mask[4];
    GLboolean scissorOn;

    if (!apak_vmouseActive() || width <= 0 || height <= 0) return;
    if (!load()) return;

    apak_vmouseOverlayState(&px, &py, &sx, &sy, &down);

    G.glGetIntegerv(GL_SCISSOR_BOX, box);
    G.glGetFloatv(GL_COLOR_CLEAR_VALUE, clear);
    G.glGetBooleanv(GL_COLOR_WRITEMASK, mask);
    scissorOn = G.glIsEnabled(GL_SCISSOR_TEST);

    G.glEnable(GL_SCISSOR_TEST);
    G.glColorMask(1, 1, 1, 1);

    scale = (float)width / 1280.0f;
    if ((float)height / 720.0f < scale) scale = (float)height / 720.0f;
    if (scale < 0.35f) scale = 0.35f; /* a much smaller panel still shows it */

    base = (int)(200.0f * scale);
    knob = (int)(60.0f * scale);
    inset = (int)(10.0f * scale);
    margin = (int)(48.0f * scale);
    travel = (base - knob) / 2 - inset;
    if (travel < 0) travel = 0;

    /* The right stick, bottom-right. The knob follows the physical stick:
     * Android's +Y is down, GL's +Y is up, hence -sy. */
    bx = width - margin - base;
    by = margin;
    if (bx < 0) bx = 0;
    if (by < 0) by = 0;
    colour(0.06f, 0.08f, 0.12f);
    rect(bx, by, base, base);
    colour(0.16f, 0.19f, 0.25f);
    rect(bx + inset, by + inset, base - 2 * inset, base - 2 * inset);
    knobX = bx + (base - knob) / 2 + (int)(sx * (float)travel);
    knobY = by + (base - knob) / 2 - (int)(sy * (float)travel);
    knobX = clamp(knobX, bx + inset, bx + base - inset - knob);
    knobY = clamp(knobY, by + inset, by + base - inset - knob);
    colour(0.88f, 0.93f, 1.00f);
    rect(knobX, knobY, knob, knob);

    /* The A indicator, left of the stick; it lights while A holds a touch. */
    aSize = (int)(72.0f * scale);
    ax = bx - (int)(24.0f * scale) - aSize;
    ay = by + (base - aSize) / 2;
    if (ax < 0) ax = 0;
    colour(down ? 0.12f : 0.22f, down ? 0.55f : 0.24f, down ? 0.28f : 0.28f);
    rect(ax, ay, aSize, aSize);
    colour(down ? 0.25f : 0.35f, down ? 0.95f : 0.38f, down ? 0.45f : 0.42f);
    rect(ax + inset, ay + inset, aSize - 2 * inset, aSize - 2 * inset);

    /* The pointer dot, at the touch position, so the finger has a target. */
    dot = (int)(16.0f * scale);
    if (dot < 4) dot = 4;
    dotX = (int)(px * (float)(width - 1)) - dot / 2;
    dotY = (int)((1.0f - py) * (float)(height - 1)) - dot / 2;
    dotX = clamp(dotX, 0, width - dot);
    dotY = clamp(dotY, 0, height - dot);
    colour(down ? 1.00f : 0.25f, down ? 0.95f : 0.85f, down ? 0.55f : 0.25f);
    rect(dotX, dotY, dot, dot);

    G.glClearColor(clear[0], clear[1], clear[2], clear[3]);
    G.glScissor(box[0], box[1], box[2], box[3]);
    G.glColorMask(mask[0], mask[1], mask[2], mask[3]);
    if (scissorOn) G.glEnable(GL_SCISSOR_TEST);
    else G.glDisable(GL_SCISSOR_TEST);
}
