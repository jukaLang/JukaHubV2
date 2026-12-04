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
void apak_canvasWindowClose(void);
int apak_canvasWindowUp(void);
/* The SDL2 library the window uses ("" when it never came up). */
const char *apak_canvasWindowDriver(void);

#endif /* ANDROIDRT_CANVASWINDOW_H */
