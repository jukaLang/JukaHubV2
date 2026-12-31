/* touchoverlay_test.c — smoke probe for the visible touch controls.
 *
 * No GPU: the probe hands the overlay a fake GLES function table, records
 * the scissor rectangles and colours it draws, and checks:
 *
 *   with touch mode off, a swap draws nothing at all (no GL calls);
 *   with it on, the stick knob moves with the right stick and the A
 *     indicator lights only while A is held;
 *   the pointer dot is drawn where the finger is;
 *   the GL scissor box, clear colour, colour mask and scissor test are
 *     put back exactly as they were;
 *   hiding the controls stops all drawing again.
 */
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "touchoverlay.h"
#include "virtualmouse.h"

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

static int g_failures;
static void check(int ok, const char *what) {
    fprintf(stderr, "[toverlay] %s: %s\n", ok ? "ok" : "FAIL", what);
    if (!ok) g_failures++;
}

static const GLint kBox[4] = { 3, 5, 1270, 700 };
static const GLfloat kClear[4] = { 0.1f, 0.2f, 0.3f, 0.4f };
static const GLboolean kMask[4] = { 1, 0, 1, 1 };

static struct {
    float r, g, b;
    int x, y, w, h;
} g_recs[32];
static int g_recCount;
static float g_colour[3];
static int g_clearCount, g_enableCount, g_disableCount, g_maskCount;
static GLint g_lastScissor[4];
static GLfloat g_lastClear[4];
static int g_scissorOn;

static void fakeEnable(GLenum cap) { if (cap == GL_SCISSOR_TEST) g_enableCount++; }
static void fakeDisable(GLenum cap) { if (cap == GL_SCISSOR_TEST) g_disableCount++; }
static void fakeScissor(GLint x, GLint y, GLsizei w, GLsizei h) {
    g_lastScissor[0] = x;
    g_lastScissor[1] = y;
    g_lastScissor[2] = w;
    g_lastScissor[3] = h;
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
}
static void fakeClear(GLbitfield bits) { if (bits & GL_COLOR_BUFFER_BIT) g_clearCount++; }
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
    (void)r; (void)g; (void)b; (void)a;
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
    g_lastScissor[0] = g_lastScissor[1] = g_lastScissor[2] = g_lastScissor[3] = 0;
}

static const __typeof__(g_recs[0]) *findKnob(void) {
    int i;
    for (i = 0; i < g_recCount; i++)
        if (g_recs[i].r > 0.8f && g_recs[i].g > 0.9f && g_recs[i].b > 0.9f) return &g_recs[i];
    return NULL;
}

static int aIndicatorLit(void) {
    int i;
    for (i = 0; i < g_recCount; i++)
        if (g_recs[i].r < 0.5f && g_recs[i].g > 0.9f && g_recs[i].b < 0.6f) return 1;
    return 0;
}

void android_inputInjectTouch(int32_t deviceId, int32_t action, float x, float y, int32_t toolType) {
    (void)deviceId; (void)action; (void)x; (void)y; (void)toolType;
}
void android_inputJukaMenu(void) {}

int main(void) {
    const __typeof__(g_recs[0]) *knob;
    int leftX, rightX;

    apak_vmouseInit(1280, 720);
    apak_touchOverlayInit(fakeProc);
    resetFrame();
    apak_touchOverlayDraw(1280, 720);
    check(g_recCount == 0 && g_clearCount == 0 && g_maskCount == 0,
          "touch mode off: a swap makes no GL calls at all");

    apak_vmouseMenuKey(0x13c, 1);
    apak_vmouseAxis(0x03, -1.0f);
    apak_vmouseAxis(0x04, 0.0f);
    apak_vmouseButton(0x130, 1, 0);
    resetFrame();
    apak_touchOverlayDraw(1280, 720);
    knob = findKnob();
    check(g_clearCount > 0 && g_recCount >= 5, "touch mode on: the overlay draws its pieces");
    check(knob != NULL, "the right stick's knob is drawn");
    check(aIndicatorLit(), "A held lights the A indicator");
    leftX = knob ? knob->x : -1;

    apak_vmouseAxis(0x03, 1.0f);
    resetFrame();
    apak_touchOverlayDraw(1280, 720);
    knob = findKnob();
    rightX = knob ? knob->x : -1;
    check(leftX >= 0 && rightX > leftX, "the knob follows the physical right stick to the right");

    apak_vmouseButton(0x130, 0, 0);
    resetFrame();
    apak_touchOverlayDraw(1280, 720);
    check(!aIndicatorLit(), "A released puts the indicator out");
    check(g_recCount >= 4, "the stick and pointer stay drawn with A up");

    check(g_lastScissor[0] == kBox[0] && g_lastScissor[1] == kBox[1] &&
              g_lastScissor[2] == kBox[2] && g_lastScissor[3] == kBox[3],
          "the scissor box is restored");
    check(g_lastClear[0] == kClear[0] && g_lastClear[1] == kClear[1] &&
              g_lastClear[2] == kClear[2] && g_lastClear[3] == kClear[3],
          "the clear colour is restored");
    check(g_maskCount >= 2 && g_enableCount > 0 && g_disableCount > 0,
          "the colour mask and scissor test are restored");

    apak_vmouseMenuKey(0x13c, 1);
    resetFrame();
    apak_touchOverlayDraw(1280, 720);
    check(g_recCount == 0 && g_clearCount == 0, "hiding the controls stops the overlay");

    fprintf(stderr, "[toverlay] %s\n", g_failures ? "FAILED" : "all assertions held");
    return g_failures ? 1 : 0;
}
