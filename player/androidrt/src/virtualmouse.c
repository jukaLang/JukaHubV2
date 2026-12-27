/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* virtualmouse.c — see virtualmouse.h.
 *
 * The pointer is a touchscreen finger, not a mouse: Android apps answer the
 * same MotionEvent whether the panel is real or this runtime supplies one.
 * Coordinates are panel pixels, because MotionEvent.getX()/getY() are pixels.
 *
 * The pointer is invisible until it is used: a touchscreen has no hover, so a
 * MOVE is queued only while A is held (a drag), and a DOWN carries the current
 * position. The app's own ripple/highlight shows the touch.
 */
#include "virtualmouse.h"

#include <math.h>
#include <stdio.h>

#include "actbridge.h"

#define VM_DEVICE_ID 1000 /* not an evdev node: no InputDevice is registered   */
#define VM_DEADZONE 0.15f /* a stick resting off centre never creeps the pointer */
#define VM_MAX_SPEED 0.75f /* screens per second at full tilt (1.33 s across)   */
#define VM_MOVE_MS 16      /* MOVE pacing: one per ~60 Hz, a frame's worth      */

#define VM_CODE_MENU 0x13c
#define VM_CODE_KEY_MENU 0x8b
#define VM_CODE_A 0x130
#define VM_CODE_EAST 0x131
#define VM_CODE_RX 0x03
#define VM_CODE_RY 0x04
#define VM_CODE_SELECT 0x13a
#define VM_CODE_TL2 0x138

static struct {
    int active;
    int down;   /* A is held: the finger is touching */
    int select, l2;
    int jukaFired; /* Select + L2 opened the menu; both keys stay taken */
    int panelW, panelH;
    float x, y;      /* normalized 0..1, the pointer's position */
    float stickX, stickY;
    long long lastTick, lastMove;
} V = { .panelW = 1280, .panelH = 720, .x = 0.5f, .y = 0.5f };

static int panelWidth(void) { return V.panelW > 1 ? V.panelW - 1 : 1; }
static int panelHeight(void) { return V.panelH > 1 ? V.panelH - 1 : 1; }

static void sendTouch(int action) {
    android_inputInjectTouch(VM_DEVICE_ID, action, V.x * (float)panelWidth(),
                             V.y * (float)panelHeight(), AMOTION_EVENT_TOOL_TYPE_FINGER);
}

static void centre(void) {
    V.x = 0.5f;
    V.y = 0.5f;
}

static void show(int on) {
    if (V.active == on) return;
    if (!on && V.down) { /* hiding the controls must not leave a stuck touch */
        V.down = 0;
        sendTouch(AMOTION_EVENT_ACTION_UP);
    }
    V.active = on;
    if (on) {
        centre();
        V.stickX = V.stickY = 0.0f;
        V.lastTick = 0;
    }
    fprintf(stderr, "[androidrt] input: touch controls %s%s\n", on ? "on" : "off",
            on ? " — right stick moves the pointer, A touches" : "");
}

void apak_vmouseInit(int panelW, int panelH) {
    if (panelW > 0 && panelH > 0) {
        V.panelW = panelW;
        V.panelH = panelH;
    }
}

int apak_vmouseActive(void) { return V.active; }

void apak_vmouseOverlayState(float *pointerX, float *pointerY, float *stickX, float *stickY, int *down) {
    if (pointerX) *pointerX = V.x;
    if (pointerY) *pointerY = V.y;
    if (stickX) *stickX = V.stickX;
    if (stickY) *stickY = V.stickY;
    if (down) *down = V.down;
}

int apak_vmouseMenuKey(unsigned short code, int value) {
    if (code != VM_CODE_MENU && code != VM_CODE_KEY_MENU) return 0;
    if (value == 1) show(!V.active); /* 2 is autorepeat: consumed, no toggle */
    return 1;                        /* the app never sees Menu as a gamepad key */
}

int apak_vmouseButton(unsigned short code, int value, int swapAB) {
    unsigned short logicalA;
    if (!V.active) return 0;
    logicalA = swapAB ? VM_CODE_EAST : VM_CODE_A;
    if (code != logicalA) return 0; /* the other face button stays a gamepad A/B */
    if (value == 1) {
        if (!V.down) {
            V.down = 1;
            sendTouch(AMOTION_EVENT_ACTION_DOWN);
            V.lastMove = 0;
        }
    } else if (value == 0) {
        if (V.down) {
            V.down = 0;
            sendTouch(AMOTION_EVENT_ACTION_UP);
        }
    }
    return 1;
}

int apak_vmouseAxis(unsigned short code, float value) {
    if (!V.active) return 0;
    if (code == VM_CODE_RX) V.stickX = value;
    else if (code == VM_CODE_RY) V.stickY = value;
    else return 0;
    return 1;
}

int apak_vmouseJukaKey(unsigned short code, int value) {
    if (code == VM_CODE_SELECT) V.select = value != 0;
    else if (code == VM_CODE_TL2) V.l2 = value != 0;
    else return 0;
    if (V.jukaFired) {
        if (!V.select && !V.l2) V.jukaFired = 0; /* both released: the game has its keys back */
        return 1;                                 /* including each release of the chord */
    }
    if (V.select && V.l2) {
        V.jukaFired = 1;
        android_inputJukaMenu();
        return 1; /* the app does not see half a chord of its own */
    }
    return 0;
}

/* One axis's speed, screens per second: a dead zone, then squared so a light
 * touch is fine and full tilt crosses in about 1.33 s. */
static float velocity(float axis) {
    float magnitude = fabsf(axis), v;
    if (magnitude <= VM_DEADZONE) return 0.0f;
    v = (magnitude - VM_DEADZONE) / (1.0f - VM_DEADZONE);
    v *= v * VM_MAX_SPEED;
    return axis < 0.0f ? -v : v;
}

void apak_vmouseTick(long long nowMs) {
    long long delta;
    float oldX, oldY;
    if (!V.active) {
        V.lastTick = nowMs;
        return;
    }
    if (V.lastTick == 0) {
        V.lastTick = nowMs;
        return;
    }
    delta = nowMs - V.lastTick;
    V.lastTick = nowMs;
    if (delta <= 0) return;
    if (delta > 100) delta = 100; /* a stalled reader must not jump the pointer */
    oldX = V.x;
    oldY = V.y;
    V.x += velocity(V.stickX) * (float)delta / 1000.0f;
    V.y += velocity(V.stickY) * (float)delta / 1000.0f;
    if (V.x < 0.0f) V.x = 0.0f;
    if (V.x > 1.0f) V.x = 1.0f;
    if (V.y < 0.0f) V.y = 0.0f;
    if (V.y > 1.0f) V.y = 1.0f;
    if (V.x == oldX && V.y == oldY) return;
    /* A touchscreen has no hover: move the finger only while A holds it. */
    if (!V.down) return;
    if (V.lastMove != 0 && nowMs - V.lastMove < VM_MOVE_MS) return;
    V.lastMove = nowMs;
    sendTouch(AMOTION_EVENT_ACTION_MOVE);
}
