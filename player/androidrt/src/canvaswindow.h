/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* canvaswindow.h — the window a Java activity draws into.
 *
 * Android games present through EGL (eglpresent.c). A Java activity in this
 * runtime draws its View tree into a software framebuffer instead, so the
 * runner needs somewhere to put those pixels: one SDL2 window with a
 * streaming texture, opened on the firmware's own video driver. SDL2 is
 * dlopen'ed, exactly as the present layer does it, so a device without the
 * library still starts the runtime and the app reports why it has no window.
 */
#ifndef ANDROIDRT_CANVASWINDOW_H
#define ANDROIDRT_CANVASWINDOW_H

#include <stdint.h>

/* 1 when a window is up. Idempotent; a second size reopens the texture. */
int apak_canvasWindowOpen(int w, int h, char *why, unsigned cap);
void apak_canvasWindowFrame(const uint32_t *px, int w, int h);
/* Present only the pixels that changed: a static screen then costs nothing,
 * and a scrolling one uploads the band it moved. l/t/r/b are exclusive on the
 * right and bottom, in framebuffer pixels. */
void apak_canvasWindowFrameRect(const uint32_t *px, int w, int h, int l, int t, int r, int b);
/* Present the frame already in the window again, without uploading anything:
 * how the screenshot flash reaches an app that drew nothing this frame.
 * 1 when a frame went out for that reason, 0 otherwise. */
int apak_canvasWindowPresent(void);
/* What the window is showing right now, as ARGB8888 pixels (w*h, tight rows):
 * the smoke suite uses it to prove a partial present put the changed pixels
 * where the framebuffer has them, compared against a full-frame present.
 * 1 on success; 0 with the window down or an SDL2 without SDL_RenderReadPixels. */
int apak_canvasWindowReadBack(uint32_t *out, int w, int h);
void apak_canvasWindowClose(void);
int apak_canvasWindowUp(void);
/* The SDL2 library the window uses ("" when it never came up). */
const char *apak_canvasWindowDriver(void);

#endif /* ANDROIDRT_CANVASWINDOW_H */
