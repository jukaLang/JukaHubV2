/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
#ifndef ANDROIDRT_SHOTFLASH_H
#define ANDROIDRT_SHOTFLASH_H

/* shotflash.h — the white flash a screenshot makes on the app's own screen.
 *
 * While an Android app holds the panel JukaHub draws nothing, so the
 * confirmation it gives everywhere else (shotpreview.go: a white flash, then
 * the picture as a card) cannot be drawn there. The picture is still taken by
 * JukaHub from the framebuffer, and JukaHub now announces the saved PNG in a
 * file of its own beside the request channel; the runtime flashes it over the
 * next frames the app presents, which is the only place a confirmation can be
 * seen (launchscripts_linux.go shotFlashNotify).
 *
 * Nothing is read and nothing is drawn unless that variable names a file: on
 * a desktop run and in the smoke suite the whole module costs one getenv and
 * a null test per frame, and a game that presents through Vulkan never calls
 * it at all. Like the touch overlay it is purely visual — it never touches
 * input, the framebuffer device or the app's own state.
 */

/* getProc is eglGetProcAddress (or a test's table). Idempotent; call it
 * before the first draw. A null resolver or a missing GLES entry leaves the
 * flash undrawn, never the app broken. */
typedef void *(*ApakShotGetProc)(const char *name);
void apak_shotFlashInit(ApakShotGetProc getProc);

/* Advance the clock and look for a new screenshot (the file is read at most
 * every 50 ms). 1 while a flash is still on. Call it once per presented
 * frame, before the draw; every other call of this module answers for the
 * frame this one took. */
int apak_shotFlashTick(void);

/* This frame's brightness: 0..1 for a path that can blend, and the same
 * quantized to eighths for one that can only replace pixels (glClear does
 * not blend, so the GL path covers the screen in eighths instead). */
float apak_shotFlashAlpha(void);
int apak_shotFlashSteps(void);

/* Draw it over width x height with the game's current GLES context, before
 * the swap: scissor clears only, no shader, program, buffer or texture, and
 * every piece of state it changes is put back. */
void apak_shotFlashDrawGL(int width, int height);

#endif /* ANDROIDRT_SHOTFLASH_H */
