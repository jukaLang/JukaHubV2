/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* wavmix.h — the tiny sample decoder and mixer behind android.media.SoundPool.
 *
 * Android's SoundPool is how NDK titles play short effects: load() a file
 * once, then play() it any number of times at any volume and rate. The
 * runtime carries no general audio decoder, but the effects a game ships are
 * almost always plain RIFF/WAVE PCM, which is small enough to decode in a few
 * dozen lines, and their music is Ogg Vorbis (src/oggvorbis.c over the
 * vendored public-domain stb_vorbis) or MP3 (src/mp3dec.c over the vendored
 * public-domain dr_mp3). So this decodes any of the three formats at load time
 * into the mixer's own format — 48 kHz, stereo, signed 16-bit — and then mixes
 * every playing voice into that format.
 *
 * The output is the same path the OpenSL ES engine uses: ALSA's "default"
 * device through dlopen("libasound.so.2"). Without ALSA (a desktop host, or a
 * firmware with no sound device) the mixer still advances exactly as if it
 * were playing, pacing silently, so callers and tests see the same behaviour.
 *
 * Everything here is thread-safe: a game calls load/play/stop from its own
 * threads while the writer thread mixes.
 */
#ifndef ANDROIDRT_WAVMIX_H
#define ANDROIDRT_WAVMIX_H

#include <stddef.h>
#include <stdint.h>

#define APAK_WAVMIX_RATE        48000
#define APAK_WAVMIX_CHANNELS    2
#define APAK_WAVMIX_MAX_SAMPLES 64
#define APAK_WAVMIX_MAX_VOICES  32
/* A 20-second cap per sample: effects are short, and the device has 1 GB. */
#define APAK_WAVMIX_MAX_FRAMES  (APAK_WAVMIX_RATE * 20)
/* Music is the exception: a track is decoded whole so getDuration() and
 * seekTo() are exact, and three minutes of 48 kHz stereo is 34 MB — more
 * than the longest piece any shipped title carries. */
#define APAK_WAVMIX_MAX_MUSIC_FRAMES (APAK_WAVMIX_RATE * 180)

/* Decode RIFF/WAVE bytes, an Ogg Vorbis stream or an MP3 stream into a
 * mixable sample. Returns a sample id > 0, or 0 when the bytes are none of
 * those three formats (a longer track than the music cap is decoded up to
 * the cap and still loads). */
int apak_wavmixLoadMemory(const void *data, size_t len);

/* Start a voice for a sample. left/right are clamped to 0..1, rate to
 * 0.5..4.0. loop: 0 plays once, -1 repeats forever, n > 0 repeats n times.
 * Returns a stream id > 0, or 0 when the sample is not loaded or no voice is
 * free. */
int apak_wavmixPlay(int sample, float left, float right, int loop, float rate);

void apak_wavmixStop(int stream);
void apak_wavmixPause(int stream, int paused);
void apak_wavmixSetVolume(int stream, float left, float right);
void apak_wavmixSetRate(int stream, float rate);
void apak_wavmixSetLoop(int stream, int loop);

/* Free a sample. Returns 1 when it was loaded, 0 when it was not. Voices
 * already playing it are stopped. */
int apak_wavmixUnload(int sample);

/* What a MediaPlayer asks about a voice: is it still running, and where is it
 * (in the sample's own 48 kHz frames)? */
int apak_wavmixStreamPlaying(int stream);
/* 1 while the voice is paused; 0 when it ended, was stopped or never played. */
int apak_wavmixStreamPaused(int stream);
void apak_wavmixSetPosition(int stream, double frame);

/* ── pushed PCM: an app that decoded its own audio ─────────────────────
 * An OpenSL ES player (SDL's audio backend, oboe, anything that decodes
 * itself) hands the runtime PCM, not files. A feed is a bounded ring the app
 * writes into at its own rate and channel count; the mixer pulls it in the
 * same 48 kHz stereo pass as every voice, so pushed PCM and decoded samples
 * share one sink instead of opening a second device. A write waits briefly
 * for room when the ring is full — the pacing a real device imposes anyway —
 * and reporting fewer frames lets a caller keep its own clock.
 *
 * apak_wavmixFeedOpen returns an id > 0 (up to APAK_WAVMIX_MAX_FEEDS live at
 * once), 0 for a rate or channel count this mixer does not take. */
#define APAK_WAVMIX_MAX_FEEDS 8
int apak_wavmixFeedOpen(int rate, int channels);
int apak_wavmixFeedWrite(int feed, const int16_t *pcm, int frames); /* frames accepted */
void apak_wavmixFeedSetVolume(int feed, float left, float right);
void apak_wavmixFeedSetPlaying(int feed, int playing);
void apak_wavmixFeedClose(int feed);
/* Frames the mixer has pulled from this feed since it opened. */
double apak_wavmixFeedPosition(int feed);
/* Frames the listener has heard by now: with the writer pacing the mix this
 * ramps continuously through each 1024-frame block (48 kHz), so a picture that
 * follows it is not snapped to 21 ms mixer period boundaries. Equal to
 * apak_wavmixFeedPosition under WAVMIX_NO_THREAD (the caller owns the clock). */
double apak_wavmixFeedPlayed(int feed);
/* Feeds currently open (the mixer keeps pacing while one is). */
int apak_wavmixFeedActive(void);

/* Stop every voice (SoundPool.release). Samples stay loaded until unload. */
void apak_wavmixReleaseAll(void);

/* Mix frames of the active voices into out (interleaved stereo, signed
 * 16-bit). The writer thread calls this with a real buffer; tests call it to
 * check the mix without depending on timing. Positions advance by exactly
 * the frames mixed. Returns the number of voices still playing afterwards. */
int apak_wavmixMix(int16_t *out, int frames);

/* ── introspection (tests, and what the log reports) ──────────────────── */
int apak_wavmixActiveVoices(void);
int apak_wavmixSampleFrames(int sample);
double apak_wavmixStreamPosition(int stream);
const char *apak_wavmixSink(void);   /* "alsa" or "silent" */

#endif /* ANDROIDRT_WAVMIX_H */
