/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
#ifndef ANDROIDRT_TOUCHOVERLAY_H
#define ANDROIDRT_TOUCHOVERLAY_H

/* touchoverlay.h — the visible touch controls, drawn into the app's frame.
 *
 * AndroidRT already owns the swap: every eglSwapBuffers goes through
 * eglpresent.c, which wraps both the gbm/native EGL path and the SDL
 * backend. The overlay is composited there, before the swap, with the
 * game's own current GLES context: small scissored glClear rectangles, no
 * new renderer, shaders, buffers or surfaces.
 *
 * Nothing is drawn while touch mode is off: the swap hook checks
 * apak_vmouseActive() before it calls the overlay at all. The overlay is
 * purely visual and never touches the input queue.
 */

/* getProc is eglGetProcAddress (or a test's table). Idempotent; call it
 * before the first draw. A null resolver or a missing GLES entry leaves
 * the overlay invisible, never the app broken. */
typedef void *(*ApakOverlayGetProc)(const char *name);
void apak_touchOverlayInit(ApakOverlayGetProc getProc);

/* Draw the stick (knob follows the physical right stick), the A indicator
 * (lit while A is held) and the pointer dot, in a 1280x720-scaled corner of
 * a width x height panel. Call with the game's context current, before
 * eglSwapBuffers. It restores the GL state it changes. */
void apak_touchOverlayDraw(int width, int height);

#endif /* ANDROIDRT_TOUCHOVERLAY_H */
