/* wavmix_test.c — the SoundPool decoder and mixer, on the host.
 *
 * Android's SoundPool is how NDK titles play short effects, and the runtime
 * now decodes the WAV effects those titles ship (src/wavmix.c). This test
 * builds the WAV variants a game actually ships — 16-bit mono, 8-bit stereo at
 * another rate — decodes them, plays them at given volumes and rates, and
 * mixes frames itself, so every number is checked rather than assumed.
 *
 * WAVMIX_NO_THREAD is set before the first load: the writer thread would mix
 * in the background and move the voices, and this test wants the clock.
 *
 * No device, no ALSA and no runner: the mixer paces silently when there is no
 * sound device, which is exactly the path a desktop host takes.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "wavmix.h"

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}

/* buildWav writes a RIFF/WAVE header and the given PCM bytes. */
static size_t buildWav(unsigned char *out, int bits, int channels, unsigned rate, const void *pcm,
                       size_t pcmBytes) {
    unsigned char *p = out;
    size_t blockAlign = (size_t)channels * (size_t)(bits / 8);
    unsigned char fmt[16];
    memcpy(p, "RIFF", 4);
    p += 4;
    {
        uint32_t riffSize = (uint32_t)(36 + pcmBytes);
        memcpy(p, &riffSize, 4);
    }
    p += 4;
    memcpy(p, "WAVE", 4);
    p += 4;
    memcpy(p, "fmt ", 4);
    p += 4;
    {
        uint32_t sz = 16;
        uint16_t v16;
        uint32_t v32;
        memcpy(p, &sz, 4);
        p += 4;
        v16 = 1;
        memcpy(fmt, &v16, 2); /* PCM */
        v16 = (uint16_t)channels;
        memcpy(fmt + 2, &v16, 2);
        v32 = rate;
        memcpy(fmt + 4, &v32, 4);
        v32 = rate * (uint32_t)blockAlign;
        memcpy(fmt + 8, &v32, 4);
        v16 = (uint16_t)blockAlign;
        memcpy(fmt + 12, &v16, 2);
        v16 = (uint16_t)bits;
        memcpy(fmt + 14, &v16, 2);
        memcpy(p, fmt, 16);
    }
    p += 16;
    memcpy(p, "data", 4);
    p += 4;
    {
        uint32_t sz = (uint32_t)pcmBytes;
        memcpy(p, &sz, 4);
    }
    p += 4;
    memcpy(p, pcm, pcmBytes);
    return (size_t)(p - out) + pcmBytes;
}

int main(void) {
    static unsigned char wav[64 * 1024];
    int16_t pcm16[480];
    unsigned char pcm8[147]; /* 22050-frame-capable, small is fine */
    int16_t *mixed;
    int id, stream, i, frames;
    const int mixFrames = 480;
    /* Large enough for the longest mix below (a looping voice runs 3x the
     * sample length), so no mix can write past the buffer. */
    const int mixCap = 480 * 4;

    setvbuf(stdout, NULL, _IONBF, 0);
    /* The mixer would otherwise mix in the background and move the voices. */
    putenv((char *)"WAVMIX_NO_THREAD=1");

    mixed = calloc((size_t)mixCap * APAK_WAVMIX_CHANNELS, sizeof(int16_t));
    if (!mixed) return 1;

    printf("sink: %s\n", apak_wavmixSink());

    /* 1. A 16-bit mono effect at the mixer's own rate. */
    for (i = 0; i < 480; i++) pcm16[i] = 10000;
    {
        size_t len = buildWav(wav, 16, 1, 48000, pcm16, sizeof pcm16);
        id = apak_wavmixLoadMemory(wav, len);
    }
    check(id > 0, "a 16-bit mono WAV loads", NULL);
    frames = apak_wavmixSampleFrames(id);
    check(frames >= 480 && frames <= 481, "its frames were decoded at 48 kHz", NULL);

    /* 2. play → a stream id, one voice, and real signal in the mix. */
    stream = apak_wavmixPlay(id, 1.0f, 1.0f, 0, 1.0f);
    check(stream > 0, "play() returns a stream id", NULL);
    check(apak_wavmixActiveVoices() == 1, "one voice is playing", NULL);
    memset(mixed, 0, (size_t)mixFrames * APAK_WAVMIX_CHANNELS * sizeof(int16_t));
    apak_wavmixMix(mixed, 256);
    check(mixed[0] > 9000 && mixed[0] < 11000, "the mix carries the sample's own level",
          mixed[0] ? NULL : "silence");
    check(mixed[1] == mixed[0], "a mono effect is centred", NULL);
    check(apak_wavmixStreamPosition(stream) > 200.0, "the voice advanced by the frames mixed", NULL);

    /* 3. Mixing past the end stops a one-shot voice. */
    apak_wavmixMix(mixed, mixFrames);
    check(apak_wavmixActiveVoices() == 0, "a one-shot voice ends at the end of the sample", NULL);

    /* 4. Volume and panning are the app's, per channel. */
    stream = apak_wavmixPlay(id, 1.0f, 0.0f, 0, 1.0f);
    memset(mixed, 0, (size_t)mixFrames * APAK_WAVMIX_CHANNELS * sizeof(int16_t));
    apak_wavmixMix(mixed, 64);
    check(mixed[0] > 9000, "the left channel plays at full volume", NULL);
    check(mixed[1] == 0, "the right channel is silent when its volume is 0", NULL);
    apak_wavmixStop(stream);
    check(apak_wavmixActiveVoices() == 0, "stop() ends the voice", NULL);

    /* 5. getRate: 2.0 doubles the playback speed. */
    stream = apak_wavmixPlay(id, 1.0f, 1.0f, 0, 2.0f);
    apak_wavmixMix(mixed, 100);
    check(apak_wavmixStreamPosition(stream) > 195.0, "a rate of 2.0 advances two frames per frame", NULL);
    apak_wavmixStop(stream);

    /* 6. setLoop(-1) keeps the voice alive past the end. */
    stream = apak_wavmixPlay(id, 1.0f, 1.0f, -1, 1.0f);
    apak_wavmixMix(mixed, mixFrames * 3);
    check(apak_wavmixActiveVoices() == 1, "a looping voice is still playing past the end", NULL);
    apak_wavmixSetLoop(stream, 0);
    apak_wavmixMix(mixed, mixFrames * 2);
    check(apak_wavmixActiveVoices() == 0, "setLoop(0) lets it end", NULL);
    check(mixFrames * 3 <= mixCap, "the mix buffer covers the longest mix in this test", NULL);

    /* 7. An 8-bit stereo effect at another rate is resampled. */
    memset(pcm8, 200, sizeof pcm8); /* 8-bit WAV is unsigned */
    {
        size_t len = buildWav(wav, 8, 2, 22050, pcm8, sizeof pcm8);
        id = apak_wavmixLoadMemory(wav, len);
    }
    check(id > 0, "an 8-bit stereo 22 kHz WAV loads", NULL);
    frames = apak_wavmixSampleFrames(id);
    check(frames > 150 && frames < 170, "it was resampled to 48 kHz (73 source frames -> ~160)", NULL);
    stream = apak_wavmixPlay(id, 1.0f, 1.0f, 0, 1.0f);
    memset(mixed, 0, (size_t)mixFrames * APAK_WAVMIX_CHANNELS * sizeof(int16_t));
    apak_wavmixMix(mixed, 32);
    check(mixed[0] > 10000, "8-bit unsigned samples are converted to signed", NULL);
    apak_wavmixStop(stream);

    /* 8. Anything that is not PCM WAV is refused, not guessed at. */
    check(apak_wavmixLoadMemory("not a wav file at all, not even close", 36) == 0, "a non-WAV is refused", NULL);
    {
        size_t len = buildWav(wav, 24, 2, 48000, pcm8, sizeof pcm8);
        check(apak_wavmixLoadMemory(wav, len) == 0, "a 24-bit WAV is refused (not decoded)", NULL);
    }

    /* 9. unload frees the sample and stops what was playing it. */
    {
        size_t len = buildWav(wav, 16, 1, 48000, pcm16, sizeof pcm16);
        id = apak_wavmixLoadMemory(wav, len);
    }
    stream = apak_wavmixPlay(id, 1.0f, 1.0f, -1, 1.0f);
    check(stream > 0 && apak_wavmixActiveVoices() == 1, "a sample plays before it is unloaded", NULL);
    check(apak_wavmixUnload(id) == 1, "unload() reports the sample it freed", NULL);
    check(apak_wavmixActiveVoices() == 0, "unload() stops the voices playing it", NULL);
    check(apak_wavmixPlay(id, 1.0f, 1.0f, 0, 1.0f) == 0, "an unloaded sample cannot be played", NULL);
    check(apak_wavmixUnload(id) == 0, "unloading twice reports nothing to free", NULL);

    /* 10. The writer thread is what a real launch has; without it the mixer
     *     still advances exactly as asked (proved above), and with it the
     *     voices move on their own. */
    apak_wavmixReleaseAll();
    free(mixed);
    if (failures) {
        printf("\nFAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("\nSUCCESS: every wavmix check passed\n");
    return 0;
}
