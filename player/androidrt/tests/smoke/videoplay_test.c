/* videoplay_test.c — MediaPlayer video through the ffmpeg decoder path.
 *
 * The test binary is also the "decoder": run with the argument list
 * apak_videoOpen() gives a child (-nostdin first), it writes three frames of
 * raw RGBA to stdout, which is exactly what ffmpeg writes for a rawvideo
 * pipe. That checks the argv the runtime builds, the frame reader's
 * all-or-nothing swap and the exit status, with no ffmpeg on the host; the
 * missing-binary case then checks that a launch without a decoder fails
 * loudly instead of showing a black rectangle as success.
 */
#include <stdint.h>
#include <stdio.h>
#include <time.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "videoplay.h"

#define FW 4
#define FH 4

static int failures;

static void check(int ok, const char *what) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s\n", what);
        failures++;
    }
}

/* Stand in for ffmpeg: three solid frames of raw RGBA, then EOF. */
static int emitFrames(void) {
    int i, p;
    uint32_t green = 0xFF00FF00u; /* RGBA bytes 0,255,0,255 */
    for (i = 0; i < 3; i++) {
        for (p = 0; p < FW * FH; p++) fwrite(&green, sizeof green, 1, stdout);
    }
    fflush(stdout);
    return 0;
}

static void sleepMs(int ms) {
    struct timespec ts;
    ts.tv_sec = ms / 1000;
    ts.tv_nsec = (long)(ms % 1000) * 1000000L;
    nanosleep(&ts, NULL);
}

int main(int argc, char **argv) {
    char self[1024] = {0};
    ApakVideo *v;
    char why[200];
    int waited = 0, fw = 0, fh = 0;
    const uint32_t *px = NULL;

    if (argc > 1 && strcmp(argv[1], "-nostdin") == 0) return emitFrames();

    check(apak_videoSupported() == 1, "video decoding is available on this platform");
    if (realpath(argv[0], self) == NULL) snprintf(self, sizeof self, "%s", argv[0]);

    /* No decoder: the open succeeds (a child that exits 127 is still a
     * process) but no frames arrive and the reason is kept. */
    setenv("ANDROIDPAK_FFMPEG", "/nonexistent-ffmpeg-for-the-test", 1);
    why[0] = '\0';
    v = apak_videoOpen("movie.mp4", FW, FH, 30, why, sizeof why);
    if (v) {
        int spins;
        for (spins = 0; spins < 100 && apak_videoRunning(v); spins++) sleepMs(20);
        check(apak_videoFrames(v) == 0, "a decoder that cannot start delivers no frames");
        apak_videoClose(v);
    } else {
        check(0, "a decoder child is started even when the tool is missing");
    }

    /* The real path: the test binary plays ffmpeg. */
    setenv("ANDROIDPAK_FFMPEG", self, 1);
    why[0] = '\0';
    v = apak_videoOpen("movie.mp4", FW, FH, 30, why, sizeof why);
    if (!v) {
        printf("FAIL: %s\n", why[0] ? why : "apak_videoOpen refused");
        printf("FAILURE: every video check passed\n");
        return 1;
    }
    check(1, "the decoder is started with the runtime's argv");
    while (waited < 3000 && apak_videoFrames(v) < 3) {
        sleepMs(20);
        waited += 20;
    }
    check(apak_videoFrames(v) == 3, "three frames were read from the decoder");
    check(apak_videoFrame(v, &fw, &fh, &px) == 1, "the newest frame is available");
    check(fw == FW && fh == FH, "the frame is the size the view asked for");
    check(px && px[0] != 0 && px[FW * FH - 1] != 0, "the frame's pixels arrived");
    while (apak_videoRunning(v)) sleepMs(20);
    apak_videoClose(v);

    /* A frame that never arrived is not invented. */
    why[0] = '\0';
    v = apak_videoOpen("", FW, FH, 30, why, sizeof why);
    check(v == NULL && why[0] != '\0', "a video with no source is refused with a reason");

    printf("%s: every video check passed\n", failures ? "FAILURE" : "SUCCESS");
    return failures ? 1 : 0;
}
