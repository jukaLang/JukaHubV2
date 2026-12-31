/* virtualmouse_test.c — the smoke probe for Menu's touch controls.
 *
 * No panel and no Android app: the probe records the events the module
 * injects (android_inputInjectTouch) and checks the pointer's contract:
 *
 *   Menu shows the controls, Menu again hides them, and hiding lifts a held
 *     touch instead of leaving the app stuck with a finger down;
 *   A is a touch DOWN/UP at the pointer; while the controls are up A and the
 *     right stick never reach the gamepad, and the left stick does;
 *   the right stick's dead zone keeps a resting stick still, its speed
 *     follows the tilt, and MOVE only goes out while A is held;
 *   TrimUI's swapAB (printed A is BTN_EAST) is followed, the other face
 *     button is left to the gamepad, and the pointer is clamped on the panel;
 *   Select + L2 opens the JukaHub menu once and takes both keys until they
 *     are released, whether the touch controls are shown or not.
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "virtualmouse.h"

#define AINPUT_TOOL_FINGER 1

static int g_failures;
static int g_menuCalls;

static void check(int ok, const char *what) {
    fprintf(stderr, "[vpointer] %s: %s\n", ok ? "ok" : "FAIL", what);
    if (!ok) g_failures++;
}

static struct {
    int count;
    int action;
    float x, y;
    int tool;
} g_last;

void android_inputInjectTouch(int32_t deviceId, int32_t action, float x, float y, int32_t toolType) {
    (void)deviceId;
    g_last.count++;
    g_last.action = action;
    g_last.x = x;
    g_last.y = y;
    g_last.tool = toolType;
}

void android_inputJukaMenu(void) { g_menuCalls++; }

static void reset(void) {
    memset(&g_last, 0, sizeof g_last);
    g_menuCalls = 0;
}

static void testMenu(void) {
    reset();
    apak_vmouseInit(1280, 720);
    check(!apak_vmouseActive(), "the controls start hidden");
    check(apak_vmouseMenuKey(0x13c, 1) == 1, "Menu is the runtime's, not a pad key");
    check(apak_vmouseActive(), "Menu shows the touch controls");
    check(apak_vmouseMenuKey(0x13c, 0) == 1, "the Menu release is taken too");
    check(apak_vmouseMenuKey(0x13c, 1) == 1, "Menu again hides the controls");
    check(!apak_vmouseActive(), "the touch controls are hidden");
    check(g_last.count == 0, "showing and hiding alone inject no touch");
}

static void testTouch(void) {
    reset();
    apak_vmouseMenuKey(0x13c, 1);
    apak_vmouseTick(1000);
    check(!apak_vmouseButton(0x131, 1, 0), "B is not A and stays a gamepad key");
    check(apak_vmouseButton(0x130, 1, 0) == 1, "A goes to the touchscreen");
    check(g_last.action == 0 && g_last.tool == AINPUT_TOOL_FINGER,
          "A is a finger DOWN at the pointer");
    check(fabsf(g_last.x - 639.5f) < 0.01f && fabsf(g_last.y - 359.5f) < 0.01f,
          "the pointer starts in the middle of the panel");
    check(apak_vmouseAxis(0x01, 0.9f) == 0, "the left stick stays the gamepad's");
    check(apak_vmouseAxis(0x03, 1.0f) == 1, "the right stick moves the pointer");
    apak_vmouseTick(1016);
    check(g_last.action == 2 && g_last.x > 640.0f, "a held A drags to the right");
    apak_vmouseTick(1032);
    check(g_last.action == 2, "the drag keeps moving with the stick");
    check(apak_vmouseButton(0x130, 0, 0) == 1, "the A release is the touchscreen's");
    check(g_last.action == 1 && g_last.x > 640.0f, "A lifts at the pointer");
    apak_vmouseAxis(0x03, 0.0f);
    check(apak_vmouseMenuKey(0x13c, 1) == 1, "Menu hides the controls");
    check(!apak_vmouseActive(), "they are hidden again");
    check(!apak_vmouseButton(0x130, 1, 0), "with the controls hidden A is a pad key");
}

static void testHeldTouch(void) {
    reset();
    apak_vmouseMenuKey(0x13c, 1);
    apak_vmouseButton(0x130, 1, 0);
    g_last.action = -1;
    apak_vmouseMenuKey(0x13c, 1); /* hide while A is still down */
    check(g_last.action == 1, "hiding the controls lifts a held touch");
    check(!apak_vmouseActive(), "the controls are hidden after lifting it");
}

static void testSwapAB(void) {
    reset();
    apak_vmouseMenuKey(0x13c, 1);
    check(!apak_vmouseButton(0x130, 1, 1), "TrimUI's A is BTN_EAST, not BTN_SOUTH");
    check(apak_vmouseButton(0x131, 1, 1) == 1, "swapAB makes BTN_EAST the touchscreen A");
    check(g_last.action == 0 && g_last.tool == AINPUT_TOOL_FINGER, "the printed A is a finger");
    apak_vmouseButton(0x131, 0, 1);
    apak_vmouseMenuKey(0x13c, 1);
}

static void testDeadZoneAndClamp(void) {
    reset();
    apak_vmouseMenuKey(0x13c, 1);
    apak_vmouseTick(2000);
    apak_vmouseAxis(0x03, 0.1f); /* inside the dead zone */
    apak_vmouseTick(2016);
    apak_vmouseAxis(0x03, 0.0f);
    apak_vmouseButton(0x130, 1, 0); /* a tap still lands in the middle */
    check(fabsf(g_last.x - 639.5f) < 0.01f, "a stick inside the dead zone never creeps");
    apak_vmouseAxis(0x03, -1.0f);
    apak_vmouseAxis(0x04, -1.0f);
    for (int i = 0; i < 200; i++) apak_vmouseTick(2100 + i * 16);
    check(g_last.x >= 0.0f && g_last.y >= 0.0f, "the pointer clamps at 0");
    apak_vmouseTick(6000);
    apak_vmouseAxis(0x03, 0.0f);
    apak_vmouseAxis(0x04, 0.0f);
    apak_vmouseButton(0x130, 0, 0);
    apak_vmouseMenuKey(0x13c, 1);
}

static void testJukaChord(void) {
    reset();
    check(!apak_vmouseJukaKey(0x13a, 1), "Select alone is the game's");
    check(apak_vmouseJukaKey(0x138, 1) == 1, "Select + L2 opens JukaHub's menu");
    check(g_menuCalls == 1, "the menu is opened once, not every frame");
    check(apak_vmouseJukaKey(0x138, 0) == 1, "both keys stay taken until released");
    check(apak_vmouseJukaKey(0x13a, 0) == 1, "the Select release is taken too");
    check(!apak_vmouseJukaKey(0x13a, 1), "afterwards Select is the game's again");
    check(apak_vmouseJukaKey(0x13a, 0) == 0, "and its release passes through");
    check(g_menuCalls == 1, "no second menu without a new chord");
    /* The chord works with the touch controls up as well. */
    apak_vmouseMenuKey(0x13c, 1);
    apak_vmouseJukaKey(0x13a, 1);
    check(apak_vmouseJukaKey(0x138, 1) == 1 && g_menuCalls == 2, "and with touch controls shown");
    apak_vmouseJukaKey(0x13a, 0);
    apak_vmouseJukaKey(0x138, 0);
    apak_vmouseMenuKey(0x13c, 1);
}

int main(void) {
    testMenu();
    testTouch();
    testHeldTouch();
    testSwapAB();
    testDeadZoneAndClamp();
    testJukaChord();
    fprintf(stderr, "[vpointer] %s\n", g_failures ? "FAILED" : "all assertions held");
    return g_failures ? 1 : 0;
}
