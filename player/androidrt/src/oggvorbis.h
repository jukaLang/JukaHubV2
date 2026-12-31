/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* oggvorbis.h — Ogg Vorbis bytes into the mixer's own PCM format.
 *
 * Android titles ship their music as Ogg Vorbis: it is what the platform's
 * own MediaPlayer decodes, so every engine that is not carrying a decoder of
 * its own (SFML's sf::Music through MediaPlayer, countless NDK games) hands
 * the runtime an .ogg file and expects sound. The mixer's contract is fixed —
 * 48 kHz, stereo, signed 16-bit interleaved, the same buffer layout a decoded
 * WAV becomes — so this decodes any Vorbis stream (44.1 kHz, 48 kHz, mono or
 * stereo) and resamples into exactly that.
 *
 * The decoder itself is stb_vorbis (public domain), vendored in
 * stb_vorbis.c and compiled into oggvorbis.c. Nothing here allocates per
 * frame: the whole track is decoded at load into one buffer, which is what
 * the mixer's sample model wants.
 */
#ifndef ANDROIDRT_OGGVORBIS_H
#define ANDROIDRT_OGGVORBIS_H

#include <stddef.h>
#include <stdint.h>

/* Decode an Ogg Vorbis stream into 48 kHz stereo interleaved signed 16-bit.
 * On success returns 1 and stores a malloc'd buffer and its frame count in
 * *outPcm / *outFrames; the caller owns the buffer. Returns 0 for bytes that
 * are not a Vorbis stream this decoder reads (the caller then tries its other
 * formats). A track longer than the music cap is decoded up to the cap and
 * still succeeds — apak_oggTruncated() says so once, so a caller never has to
 * guess whether it got the whole piece. */
int apak_oggDecode(const void *data, size_t len, int16_t **outPcm, int *outFrames);

/* 1 when the last successful decode hit the music length cap (the track was
 * longer than the mixer can hold). */
int apak_oggTruncated(void);

/* The source stream's own sample rate and channel count, from the last
 * successful decode — what the file says, before the mixer's conversion. */
void apak_oggSource(int *rate, int *channels);

#endif /* ANDROIDRT_OGGVORBIS_H */
