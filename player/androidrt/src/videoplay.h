/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* videoplay.h — video for android.media.MediaPlayer, decoded by ffmpeg.
 *
 * AndroidRT has no MediaCodec and no hardware decoder, and the runtime does
 * not link libav*: JukaHub already ships and updates ffmpeg for its own movie
 * and music players, so a video play here is a child ffmpeg process whose
 * rawvideo frames are copied into a double buffer the View pass draws, paced
 * at the stream's fps on the sound's own clock. A second child decodes the
 * sound track into the mixer's pushed-PCM feed (48 kHz stereo), so a movie's
 * picture and sound play together on the mixer's one sink. The decoder is a
 * build dependency, not a link dependency: without the binary
 * apak_videoOpen() says why and the app keeps running.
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

/* Start decoding source at w x h, at most fps frames a second (0: 30), with
 * the sound track going into the mixer. Returns NULL and fills why when the
 * process could not be started. */
ApakVideo *apak_videoOpen(const char *source, int w, int h, int fps, char *why, unsigned cap);
/* The same, beginning at startMs into the movie (ffmpeg -ss), so a seek opens
 * both decoders at the requested position. */
ApakVideo *apak_videoOpenAt(const char *source, int w, int h, int fps, int startMs, char *why, unsigned cap);
/* The same, opened paused: it publishes the first frame at startMs at once
 * and reads no more until apak_videoPause(v, 0). */
ApakVideo *apak_videoOpenAtPaused(const char *source, int w, int h, int fps, int startMs, char *why, unsigned cap);
/* The movie's length in milliseconds from ffmpeg's "Duration:" line, or -1
 * when ffmpeg could not read it. Blocks while ffmpeg probes the source. */
int apak_videoProbeDurationMs(const char *source);
/* Playback position in milliseconds: startMs plus the sound the mixer has
 * consumed (or the paced frames when the movie has no audio track). */
int apak_videoPositionMs(ApakVideo *v);
/* The newest decoded frame, ARGB, or 0 while the first one is still coming. */
int apak_videoFrame(ApakVideo *v, int *w, int *h, const uint32_t **px);
int apak_videoFrames(ApakVideo *v);
/* Stereo 48 kHz frames pushed into the mixer feed so far. */
int apak_videoAudioFrames(ApakVideo *v);
/* 1 while either decoder (picture or sound) is still reading. */
int apak_videoRunning(ApakVideo *v);
/* 1 when the movie has played out: both decoders reached the end, the sound
 * pushed into the feed has been heard, and the last frame's 1/fps has passed.
 * A paused movie is never finished. */
int apak_videoFinished(ApakVideo *v);
/* Pause/resume both decoders and the mixer feed (the ring keeps its buffered
 * sound). */
void apak_videoPause(ApakVideo *v, int paused);
/* MediaPlayer.setVolume: the movie's sound track gain. */
void apak_videoSetVolume(ApakVideo *v, float left, float right);
/* The child's exit status once it has ended, -1 while it runs, -2 unknown. */
int apak_videoExit(ApakVideo *v);
const char *apak_videoLastError(ApakVideo *v);
void apak_videoClose(ApakVideo *v);

#endif /* ANDROIDRT_VIDEOPLAY_H */
