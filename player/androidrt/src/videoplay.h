/* videoplay.h — video for android.media.MediaPlayer, decoded by ffmpeg.
 *
 * AndroidRT has no MediaCodec and no hardware decoder, and the runtime does
 * not link libav*: JukaHub already ships and updates ffmpeg for its own movie
 * and music players, so a video play here is a child ffmpeg process whose
 * rawvideo frames are copied into a double buffer the View pass draws. The
 * decoder is a build dependency, not a link dependency: without the binary
 * apak_videoOpen() says why and the app keeps running (audio still plays
 * through the mixer, video shows the reason).
 */
#ifndef ANDROIDRT_VIDEOPLAY_H
#define ANDROIDRT_VIDEOPLAY_H

#include <stdint.h>

typedef struct ApakVideo ApakVideo;

/* The ffmpeg binary: ANDROIDPAK_FFMPEG when the launcher set it (the copy
 * JukaHub manages), else "ffmpeg" from the child's PATH. */
const char *apak_videoTool(void);
/* 1 when a decoder can be started on this platform at all. */
int apak_videoSupported(void);

/* Start decoding source at w x h, at most fps frames a second (0: 30).
 * Returns NULL and fills why when the process could not be started. */
ApakVideo *apak_videoOpen(const char *source, int w, int h, int fps, char *why, unsigned cap);
/* The newest decoded frame, ARGB, or 0 while the first one is still coming. */
int apak_videoFrame(ApakVideo *v, int *w, int *h, const uint32_t **px);
int apak_videoFrames(ApakVideo *v);
int apak_videoRunning(ApakVideo *v);
/* The child's exit status once it has ended, -1 while it runs, -2 unknown. */
int apak_videoExit(ApakVideo *v);
const char *apak_videoLastError(ApakVideo *v);
void apak_videoClose(ApakVideo *v);

#endif /* ANDROIDRT_VIDEOPLAY_H */
