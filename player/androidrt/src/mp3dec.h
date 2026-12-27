/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* mp3dec.h — MP3 → the mixer's own PCM format.
 *
 * MP3 is the one common audio format the runtime's mixer did not read: its
 * sample decoder took RIFF/WAVE and Ogg Vorbis, so a title whose effects or
 * music are .mp3 got Silence and a "not decoded" log line. This decodes an
 * MP3 stream with the vendored public-domain dr_mp3 (minimp3) into the same
 * 48 kHz stereo signed-16-bit buffer every mixer voice plays from.
 */
#ifndef ANDROIDRT_MP3DEC_H
#define ANDROIDRT_MP3DEC_H

#include <stddef.h>
#include <stdint.h>

/* Decode an MP3 byte stream (optional ID3v2 tag, one or more frames) into
 * interleaved 48 kHz stereo signed 16-bit PCM. Resamples a different rate or
 * mono the same way the Vorbis decoder does. A track longer than the mixer's
 * music cap is decoded up to the cap. Returns 1 and fills outPcm/outFrames on
 * success; 0 for anything that holds no MP3 frame this decoder reads. */
int apak_mp3Decode(const void *data, size_t len, int16_t **outPcm, int *outFrames);

/* The source rate and channel count of the last stream decoded. */
void apak_mp3Source(int *rate, int *channels);

#endif /* ANDROIDRT_MP3DEC_H */
