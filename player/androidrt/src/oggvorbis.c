/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* oggvorbis.c — Ogg Vorbis → the mixer's own PCM format.
 *
 * The decoder is stb_vorbis: one public-domain file, no dependencies, and the
 * same code the game engines themselves embed. It decodes an Ogg page stream
 * to interleaved 16-bit frames at the stream's own rate; the work this file
 * adds is the conversion the mixer needs — a fractional read position that
 * turns 44.1 kHz (or mono) into the 48 kHz stereo sample buffer every voice
 * plays from.
 *
 * Memory: two source chunks of a few kilobytes each are live while decoding,
 * plus the output track. Nothing is decoded twice; a frame is read from the
 * chunk it landed in, and the chunk's last frame borrows the next chunk's
 * first one for interpolation, so a chunk boundary is not a click.
 */
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include "oggvorbis.h"
#include "wavmix.h"

/* stb_vorbis compiles its implementation here, so the vendored file needs no
 * entry in any build list: whoever links this file gets the decoder. */
#include "stb_vorbis.c"

/* Frames decoded per stb_vorbis call: ~85 ms at 48 kHz, small enough to keep
 * the peak memory of a decode near the size of its output. */
#define OGG_CHUNK_FRAMES 4096

static int g_truncated;
static int g_srcRate, g_srcChannels;

int apak_oggTruncated(void) { return g_truncated; }

void apak_oggSource(int *rate, int *channels) {
    if (rate) *rate = g_srcRate;
    if (channels) *channels = g_srcChannels;
}

int apak_oggDecode(const void *data, size_t len, int16_t **outPcm, int *outFrames) {
    stb_vorbis *v;
    stb_vorbis_info info;
    short *cur = NULL, *nxt = NULL;
    int curN = 0, nxtN = 0, nch, cap = 0, produced = 0, err = 0;
    long curStart = 0;
    int16_t *pcm = NULL;
    double srcPos = 0.0, step;

    if (outPcm) *outPcm = NULL;
    if (outFrames) *outFrames = 0;
    g_truncated = 0;
    if (!data || len < 4 || memcmp(data, "OggS", 4) != 0 || len > 0x7fffffffu) return 0;

    v = stb_vorbis_open_memory((const unsigned char *)data, (int)len, &err, NULL);
    if (!v) return 0; /* not a Vorbis stream this decoder reads */
    info = stb_vorbis_get_info(v);
    nch = info.channels;
    if (nch < 1 || nch > 2 || info.sample_rate < 4000 || info.sample_rate > 192000) {
        stb_vorbis_close(v);
        return 0;
    }
    g_srcRate = info.sample_rate;
    g_srcChannels = nch;
    step = (double)info.sample_rate / (double)APAK_WAVMIX_RATE;

    cur = (short *)malloc(sizeof(short) * (size_t)nch * OGG_CHUNK_FRAMES);
    nxt = (short *)malloc(sizeof(short) * (size_t)nch * OGG_CHUNK_FRAMES);
    if (!cur || !nxt) goto done;
    curN = stb_vorbis_get_frame_short_interleaved(v, nch, cur, OGG_CHUNK_FRAMES * nch);

    while (curN > 0) {
        long curEnd;
        if (nxtN == 0) nxtN = stb_vorbis_get_frame_short_interleaved(v, nch, nxt, OGG_CHUNK_FRAMES * nch);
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
                if (want <= produced) { /* longer than the mixer holds: stop here */
                    g_truncated = 1;
                    goto done;
                }
                grown = (int16_t *)realloc(pcm, sizeof(int16_t) * APAK_WAVMIX_CHANNELS * (size_t)want);
                if (!grown) goto done;
                pcm = grown;
                cap = want;
            }
            for (c = 0; c < APAK_WAVMIX_CHANNELS; c++) {
                int sc = nch == 1 ? 0 : c;
                double a = (double)cur[rel * nch + sc], b, val;
                if (rel + 1 < curN)
                    b = (double)cur[(rel + 1) * nch + sc];
                else if (nxtN > 0)
                    b = (double)nxt[sc]; /* interpolation across the chunk join */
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
            short *swap = cur;
            cur = nxt;
            nxt = swap;
            curStart = curEnd;
            curN = nxtN;
            nxtN = 0;
        }
    }

done:
    free(cur);
    free(nxt);
    stb_vorbis_close(v);
    if (produced <= 0) {
        free(pcm);
        return 0;
    }
    if (outPcm) *outPcm = pcm; else free(pcm);
    if (outFrames) *outFrames = produced;
    return 1;
}
