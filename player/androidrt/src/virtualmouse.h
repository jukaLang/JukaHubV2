/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
#ifndef ANDROIDRT_VIRTUALMOUSE_H
#define ANDROIDRT_VIRTUALMOUSE_H

/* virtualmouse.h — Menu, the right stick and A as the handheld's touchscreen.
 *
 * The Smart Pro has no touch panel: Android apps and games that only answer
 * MotionEvents cannot be used beyond their controller face buttons. Menu turns
 * the pad's right stick into a pointer and A into a finger:
 *
 *   Menu       show / hide the touch controls
 *   right stick move the pointer (its speed follows the tilt)
 *   A          touch down at the pointer; hold and move to drag, release to lift
 *
 * While the controls are shown the right stick and A are the touchscreen's, so
 * the app sees no right-stick axes or A key meanwhile; every other button and
 * the left stick stay the gamepad's. Hiding them lifts a held touch first.
 * Select + L2 is a chord of its own (evdev.c): it leaves the app and opens
 * JukaHub's in-game menu. It works whether the touch controls are shown or not.
 */

/* Set the panel the pointer moves over; the pixel coordinates the app gets. */
void apak_vmouseInit(int panelW, int panelH);

/* Whether the touch controls are shown (Menu last said "show"). */
int apak_vmouseActive(void);

/* A Menu (BTN_MODE / KEY_MENU) event. Returns 1 when it was the toggle. */
int apak_vmouseMenuKey(unsigned short code, int value);

/* The A button (0x130, or 0x131 when swapAB). Returns 1 when the touch
 * controls took the event. */
int apak_vmouseButton(unsigned short code, int value, int swapAB);

/* The right stick (ABS_RX 0x03 / ABS_RY 0x04, -1..1). Returns 1 when the
 * touch controls took the axis, so it never reaches the gamepad. */
int apak_vmouseAxis(unsigned short code, float value);

/* Select + L2 (BTN_SELECT 0x13a, BTN_TL2 0x138): opens JukaHub's menu and
 * takes both keys until they are released. Returns 1 when it took the event. */
int apak_vmouseJukaKey(unsigned short code, int value);

/* Advance the pointer by the right stick; call from the evdev reader. */
void apak_vmouseTick(long long nowMs);

/* The overlay's state: normalized pointer (0..1, top-left origin), the
 * right stick (-1..1, Android's positive Y is down), and whether A holds
 * the touch down. The overlay is visual only; it never reads input. */
void apak_vmouseOverlayState(float *pointerX, float *pointerY, float *stickX, float *stickY, int *down);

#endif /* ANDROIDRT_VIRTUALMOUSE_H */
