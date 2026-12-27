/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* mp3dec.c — MP3 → the mixer's own PCM format.
 *
 * The decoder is dr_mp3: one public-domain header (based on minimp3), no
 * dependencies, no stdio (the stream is already in memory). It decodes to
 * float frames at the stream's own rate and channel count; the work this file
 * adds is the same conversion oggvorbis.c does — a fractional read position
 * that turns 44.1 kHz (or mono) into the 48 kHz stereo sample buffer every
 * voice plays from, without a click at a chunk boundary.
 *
 * Memory: two source chunks of a few kilobytes each are live while decoding,
 * plus the output track. A file with no MP3 frame (random bytes, a WAV, an Ogg
 * stream) fails dr_mp3's open and costs nothing else.
 */
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include "mp3dec.h"
#include "wavmix.h"

#define DR_MP3_IMPLEMENTATION
#define DR_MP3_NO_STDIO
#include "dr_mp3.h"

/* Frames decoded per dr_mp3 call: ~85 ms at 48 kHz, the same chunk the Vorbis
 * decoder uses, small enough to keep the peak memory near the output size. */
#define MP3_CHUNK_FRAMES 4096

static int g_srcRate, g_srcChannels;

void apak_mp3Source(int *rate, int *channels) {
    if (rate) *rate = g_srcRate;
    if (channels) *channels = g_srcChannels;
}

int apak_mp3Decode(const void *data, size_t len, int16_t **outPcm, int *outFrames) {
    drmp3 mp3;
    float *cur = NULL, *nxt = NULL;
    int curN = 0, nxtN = 0, nch, cap = 0, produced = 0, ok = 0;
    long curStart = 0;
    int16_t *pcm = NULL;
    double srcPos = 0.0, step;

    if (outPcm) *outPcm = NULL;
    if (outFrames) *outFrames = 0;
    if (!data || len < 4 || len > 0x7fffffffu) return 0;
    memset(&mp3, 0, sizeof mp3);
    if (!drmp3_init_memory(&mp3, data, len, NULL)) return 0;
    nch = (int)mp3.channels;
    if (nch < 1 || nch > 2 || mp3.sampleRate < 4000 || mp3.sampleRate > 192000) {
        drmp3_uninit(&mp3);
        return 0;
    }
    g_srcRate = (int)mp3.sampleRate;
    g_srcChannels = nch;
    step = (double)mp3.sampleRate / (double)APAK_WAVMIX_RATE;

    cur = (float *)malloc(sizeof(float) * (size_t)nch * MP3_CHUNK_FRAMES);
    nxt = (float *)malloc(sizeof(float) * (size_t)nch * MP3_CHUNK_FRAMES);
    if (!cur || !nxt) goto done;
    curN = (int)drmp3_read_pcm_frames_f32(&mp3, MP3_CHUNK_FRAMES, cur);

    while (curN > 0) {
        long curEnd;
        if (nxtN == 0) nxtN = (int)drmp3_read_pcm_frames_f32(&mp3, MP3_CHUNK_FRAMES, nxt);
        curEnd = curStart + curN;
        for (;;) {
            long rel;
            double frac;
            int c;
            if (srcPos >= (double)curEnd) break;
            rel = (long)(srcPos - (double)curStart);
            frac = srcPos - (double)curStart - (double)rel;
            if (rel < 0) {
                rel = 0;
                frac = 0.0;
            }
            if (rel >= curN) break;
            if (produced >= cap) {
                int want = cap ? cap * 2 : 65536;
                int16_t *grown;
                if (want > APAK_WAVMIX_MAX_MUSIC_FRAMES) want = APAK_WAVMIX_MAX_MUSIC_FRAMES;
                if (want <= produced) goto done; /* longer than the mixer holds: stop here */
                grown = (int16_t *)realloc(pcm, sizeof(int16_t) * APAK_WAVMIX_CHANNELS * (size_t)want);
                if (!grown) goto done;
                pcm = grown;
                cap = want;
            }
            for (c = 0; c < APAK_WAVMIX_CHANNELS; c++) {
                int sc = nch == 1 ? 0 : c;
                double a = (double)cur[rel * nch + sc] * 32767.0, b, val;
                if (rel + 1 < curN)
                    b = (double)cur[(rel + 1) * nch + sc] * 32767.0;
                else if (nxtN > 0)
                    b = (double)nxt[sc] * 32767.0; /* interpolation across the chunk join */
                else
                    b = a;
                val = a + (b - a) * frac;
                if (val > 32767.0) val = 32767.0;
                if (val < -32768.0) val = -32768.0;
                pcm[(size_t)produced * APAK_WAVMIX_CHANNELS + (size_t)c] = (int16_t)val;
            }
            produced++;
            srcPos += step;
        }
        {
            float *swap = cur;
            cur = nxt;
            nxt = swap;
            curStart = curEnd;
            curN = nxtN;
            nxtN = 0;
        }
    }
    ok = 1;

done:
    free(cur);
    free(nxt);
    drmp3_uninit(&mp3);
    if (!ok || produced <= 0) {
        free(pcm);
        return 0;
    }
    if (outPcm) *outPcm = pcm; else free(pcm);
    if (outFrames) *outFrames = produced;
    return 1;
}
