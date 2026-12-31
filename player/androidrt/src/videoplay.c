/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* videoplay.c — ffmpeg -> raw ARGB frames + mixer PCM (see videoplay.h).
 *
 * The child writes RGBA (ffmpeg's rgba pixel format is R,G,B,A bytes, which is
 * ARGB in little-endian uint32 form) and the reader thread swaps a full frame
 * into the front buffer only when all of it arrived: the View pass never draws
 * a half-written picture, and a stalled decoder keeps the last good frame.
 *
 * A second ffmpeg child decodes the movie's sound track as 48 kHz stereo
 * s16le PCM and its reader pushes it into the mixer's pushed-PCM feed, the
 * same sink OpenSL ES, AAudio and decoded samples use. The feed's small ring
 * paces the decoder in real time, so the video reader paces its frames on the
 * sound's own clock: frame k is due when the listener has heard
 * k * 48000 / fps frames of the feed (apak_wavmixFeedPlayed, which ramps
 * continuously through the mixer's 1024-frame period, not the block-stepped
 * pulled position), an exact fractional position with no rounded milliseconds
 * to drift. A movie without sound (or after its sound ends) uses the same
 * exact k / fps deadline on the monotonic nanosecond clock.
 */
#define _GNU_SOURCE
#include "videoplay.h"
#include "wavmix.h"

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#if !defined(_WIN32)
#include <fcntl.h>
#include <pthread.h>
#include <signal.h>
#include <sys/wait.h>
#include <unistd.h>
#endif

#define VIDEO_MAX_PIXELS   (1920 * 1080)
#define VIDEO_ERR_MAX      200
#define AUDIO_CHUNK_FRAMES 1024

struct ApakVideo {
#if !defined(_WIN32)
    pid_t pid;
    int fd;
    pthread_t reader;
    int readerStarted;
    pid_t apid;               /* the sound track's decoder, 0 when none */
    int afd;
    pthread_t areader;
    int areaderStarted;
#endif
    int feed;                 /* mixer feed the sound goes into, 0 when none */
    int startMs;              /* where this decoder began (seek offset) */
    int w, h, fps;
    uint32_t *front;
    uint32_t *back;
    pthread_mutex_t mu;
    pthread_cond_t resume;
    int paused;
    int have;
    int frames;
    int audioFrames;          /* stereo frames pushed into the mixer feed */
    int running;              /* the video reader is still reading */
    int audioRunning;         /* the sound reader is still reading */
    int soundDone;            /* the sound clock ended; the picture runs on time */
    long long eofNs;          /* CLOCK_MONOTONIC when the picture reader hit EOF */
    int exitStatus;
    char error[VIDEO_ERR_MAX];
};

const char *apak_videoTool(void) {
    /* Read every time: the launcher sets the variable before the first play,
     * and a test (or a profile that changed it) must not be answered with the
     * copy an earlier call cached. */
    static char tool[512];
    const char *env = getenv("ANDROIDPAK_FFMPEG");
    if (env && *env) {
        snprintf(tool, sizeof tool, "%s", env);
    } else {
        snprintf(tool, sizeof tool, "ffmpeg");
    }
    return tool;
}

int apak_videoSupported(void) {
#if defined(_WIN32)
    return 0;
#else
    return 1;
#endif
}

#if !defined(_WIN32)
static long long monoNs(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (long long)t.tv_sec * 1000000000LL + t.tv_nsec;
}

static void sleepNs(long long ns) {
    struct timespec ts;
    if (ns <= 0) return;
    ts.tv_sec = (time_t)(ns / 1000000000LL);
    ts.tv_nsec = (long)(ns % 1000000000LL);
    nanosleep(&ts, NULL);
}

/* Wait at the top of a reader while the movie is paused; returns 0 when the
 * reader was asked to stop (closing or ending) instead. */
static int waitResume(ApakVideo *v, int *runningFlag) {
    pthread_mutex_lock(&v->mu);
    while (v->paused && *runningFlag) pthread_cond_wait(&v->resume, &v->mu);
    {
        int alive = *runningFlag;
        pthread_mutex_unlock(&v->mu);
        return alive;
    }
}

/* Wait until picture frame `index` (0 for the first frame) is due, or until
 * the reader stops (returns 0). Frame index k is due at k / fps seconds: with
 * a sound track that is the exact fractional sound position
 * k * APAK_WAVMIX_RATE / fps 48 kHz frames the listener has heard
 * (apak_wavmixFeedPlayed, continuous through each mixer block: 30 fps is
 * exactly 1600 sound frames per picture frame, not a rounded 33 ms); a movie
 * with no sound, or after its sound has ended and played out, uses the same
 * exact deadline on CLOCK_MONOTONIC in nanoseconds. Both deadlines are
 * computed from the frame index, never accumulated, so the picture has no
 * rounding drift against the sound. */
static int waitFrameDue(ApakVideo *v, long long index, long long *baseNs) {
    int fps = v->fps > 0 ? v->fps : 30;
    for (;;) {
        int running, paused, feed, audioRunning, audioFrames, soundDone;
        double played = 0.0, due = 0.0;
        pthread_mutex_lock(&v->mu);
        running = v->running;
        paused = v->paused;
        feed = v->feed;
        audioRunning = v->audioRunning;
        audioFrames = v->audioFrames;
        soundDone = v->soundDone;
        if (running && !paused && !soundDone && feed && (audioRunning || audioFrames > 0)) {
            played = apak_wavmixFeedPlayed(feed);
            due = (double)index * (double)APAK_WAVMIX_RATE / (double)fps;
            if (played >= due) {
                pthread_mutex_unlock(&v->mu);
                return 1;
            }
            if (!audioRunning && played + 0.5 >= (double)audioFrames) {
                /* The track ended and every pushed frame has been heard: keep
                 * the same movie time on the wall clock for the frames after. */
                *baseNs = monoNs() -
                          (long long)((double)audioFrames * 1000000000.0 / (double)APAK_WAVMIX_RATE);
                v->soundDone = 1;
                soundDone = 1;
            }
        }
        pthread_mutex_unlock(&v->mu);
        if (!running) return 0;
        if (paused) {
            if (!waitResume(v, &v->running)) return 0;
            continue;
        }
        if (!soundDone && feed && (audioRunning || audioFrames > 0)) {
            double waitNs = (due - played) * 1000000000.0 / (double)APAK_WAVMIX_RATE;
            if (waitNs > 4000000.0) waitNs = 4000000.0;
            if (waitNs < 250000.0) waitNs = 250000.0;
            sleepNs((long long)waitNs);
            continue;
        }
        {
            long long dueNs = *baseNs + index * 1000000000LL / fps;
            long long now = monoNs();
            long long left;
            if (now >= dueNs) return 1;
            left = dueNs - now;
            sleepNs(left > 4000000LL ? 4000000LL : left);
        }
    }
}

static void *videoReader(void *arg) {
    ApakVideo *v = (ApakVideo *)arg;
    size_t need = (size_t)v->w * (size_t)v->h;
    uint32_t *tmp = (uint32_t *)malloc(need * sizeof(uint32_t));
    long long index = 0, baseNs;
    if (!tmp) {
        snprintf(v->error, sizeof v->error, "no memory for a %dx%d frame", v->w, v->h);
        pthread_mutex_lock(&v->mu);
        v->running = 0;
        pthread_cond_broadcast(&v->resume);
        pthread_mutex_unlock(&v->mu);
        return NULL;
    }
    baseNs = monoNs();
    for (;;) {
        int running, paused, have;
        size_t got = 0;
        pthread_mutex_lock(&v->mu);
        running = v->running;
        paused = v->paused;
        have = v->have;
        pthread_mutex_unlock(&v->mu);
        if (!running) goto done;
        if (paused && have) {
            /* Paused with a frame already on screen: wait before reading more. */
            if (!waitResume(v, &v->running)) goto done;
            continue;
        }
        while (got < need) {
            ssize_t n = read(v->fd, (unsigned char *)tmp + got * sizeof(uint32_t), (need - got) * sizeof(uint32_t));
            if (n <= 0) {
                /* EOF (n == 0) or an error: either way the picture stops on the
                 * last complete frame that was swapped in. */
                goto done;
            }
            got += (size_t)n / sizeof(uint32_t);
            if ((size_t)n % sizeof(uint32_t) != 0) goto done; /* not frame-aligned */
        }
        /* ffmpeg decodes as fast as the pipe lets it. Hold each frame until
         * its turn on the shared clock, so the picture runs at the stream's
         * fps and stays in step with the sound the mixer paces in real time.
         * The first frame of a paused movie (a paused seek) is published at
         * once, without waiting for the clock, so the view shows the new
         * position before playback resumes. */
        if (!(paused && !have) && !waitFrameDue(v, index, &baseNs)) goto done;
        pthread_mutex_lock(&v->mu);
        {
            uint32_t *swap = v->front;
            v->front = v->back;
            v->back = swap;
        }
        memcpy(v->front, tmp, need * sizeof(uint32_t));
        v->have = 1;
        v->frames++;
        pthread_mutex_unlock(&v->mu);
        index++;
    }
done:
    pthread_mutex_lock(&v->mu);
    v->eofNs = monoNs();
    v->running = 0;
    pthread_cond_broadcast(&v->resume);
    pthread_mutex_unlock(&v->mu);
    free(tmp);
    return NULL;
}

/* The sound track: s16le stereo at 48 kHz from the second ffmpeg child, pushed
 * into the mixer's feed. The feed's ring is the back-pressure that keeps this
 * loop in real time with the speakers. */
static void *audioReader(void *arg) {
    ApakVideo *v = (ApakVideo *)arg;
    int feed = v->feed;
    unsigned char raw[(AUDIO_CHUNK_FRAMES * 4) + 8];
    size_t have = 0;
    while (waitResume(v, &v->audioRunning)) {
        ssize_t n;
        size_t frames, off;
        do {
            n = read(v->afd, raw + have, sizeof raw - have);
        } while (n < 0 && errno == EINTR);
        if (n <= 0) break;
        have += (size_t)n;
        frames = have / 4;
        off = 0;
        while (off < frames) {
            int accepted = apak_wavmixFeedWrite(feed, (const int16_t *)(raw + off * 4), (int)(frames - off));
            if (accepted <= 0) {
                pthread_mutex_lock(&v->mu);
                if (!v->audioRunning || v->paused) {
                    int alive = v->audioRunning;
                    pthread_mutex_unlock(&v->mu);
                    if (!alive) goto done;
                    /* Paused: the ring is full and the mixer stopped pulling.
                     * Wait for resume or close before trying again. */
                    if (!waitResume(v, &v->audioRunning)) goto done;
                } else {
                    pthread_mutex_unlock(&v->mu);
                }
                continue;
            }
            off += (size_t)accepted;
            pthread_mutex_lock(&v->mu);
            v->audioFrames += accepted;
            pthread_mutex_unlock(&v->mu);
        }
        if (off * 4 < have) {
            memmove(raw, raw + off * 4, have - off * 4);
            have -= off * 4;
        } else {
            have = 0;
        }
    }
done:
    pthread_mutex_lock(&v->mu);
    v->audioRunning = 0;
    pthread_cond_broadcast(&v->resume);
    pthread_mutex_unlock(&v->mu);
    return NULL;
}

/* 1 when the movie has played out: both readers ended, every sound frame
 * pushed into the feed has been heard (the feed's played clock, not just the
 * pulled one), and the last picture frame's 1 / fps turn has passed. */
int apak_videoFinished(ApakVideo *v) {
    int running, feed, audioFrames, soundDone, fps;
    long long eofNs;
    double played = 0.0;
    if (!v) return 1;
    pthread_mutex_lock(&v->mu);
    running = v->running || v->audioRunning;
    feed = v->feed;
    audioFrames = v->audioFrames;
    soundDone = v->soundDone;
    eofNs = v->eofNs;
    fps = v->fps > 0 ? v->fps : 30;
    if (!running && feed && audioFrames > 0 && !soundDone) played = apak_wavmixFeedPlayed(feed);
    pthread_mutex_unlock(&v->mu);
    if (running || !eofNs) return 0;
    if (feed && audioFrames > 0 && !soundDone && played + 0.5 < (double)audioFrames) return 0;
    if (monoNs() < eofNs + (long long)(1000000000.0 / (double)fps)) return 0;
    return 1;
}
#endif

#if defined(_WIN32)
int apak_videoFinished(ApakVideo *v) {
    (void)v;
    return 1;
}
#endif

/* Read the "Duration: HH:MM:SS.cc" line ffmpeg prints on stderr for -i with
 * no output. Returns milliseconds, or -1 when the line is absent. */
int apak_videoProbeDurationMs(const char *source) {
#if defined(_WIN32)
    (void)source;
    return -1;
#else
    int fds[2];
    pid_t pid;
    char buf[8192];
    size_t have = 0;
    int status = 0, ms = -1, full = 0;
    char *d;
    if (!source || !*source) return -1;
    if (pipe(fds) != 0) return -1;
    pid = fork();
    if (pid < 0) {
        close(fds[0]);
        close(fds[1]);
        return -1;
    }
    if (pid == 0) {
        int devnull;
        close(fds[0]);
        dup2(fds[1], 2);
        if (fds[1] != 2) close(fds[1]);
        devnull = open("/dev/null", O_WRONLY);
        if (devnull >= 0) {
            dup2(devnull, 1);
            close(devnull);
        }
        execl(apak_videoTool(), apak_videoTool(), "-nostdin", "-hide_banner", "-i", source, (char *)NULL);
        _exit(127);
    }
    close(fds[1]);
    while (have < sizeof buf - 1) {
        ssize_t n = read(fds[0], buf + have, sizeof buf - 1 - have);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) break;
        have += (size_t)n;
    }
    if (have >= sizeof buf - 1) {
        full = 1;
        kill(pid, SIGKILL);
    }
    (void)full;
    buf[have] = '\0';
    close(fds[0]);
    waitpid(pid, &status, 0);
    d = strstr(buf, "Duration: ");
    if (d) {
        int hh = 0, mm = 0;
        double ss = 0.0;
        if (sscanf(d + 10, "%d:%d:%lf", &hh, &mm, &ss) == 3 && hh >= 0 && mm >= 0 && ss >= 0.0)
            ms = ((hh * 60 + mm) * 60) * 1000 + (int)(ss * 1000.0 + 0.5);
    }
    return ms > 0 ? ms : -1;
#endif
}

static ApakVideo *videoOpen(const char *source, int w, int h, int fps, int startMs, int paused,
                            char *why, unsigned cap) {
    ApakVideo *v;
    if (why && cap) why[0] = '\0';
    if (!source || !*source) {
        if (why && cap) snprintf(why, cap, "no video source was given");
        return NULL;
    }
    if (w < 2) w = 2;
    if (h < 2) h = 2;
    if ((long long)w * h > VIDEO_MAX_PIXELS) {
        if (why && cap) snprintf(why, cap, "a %dx%d video is larger than the panel-sized decoder allows", w, h);
        return NULL;
    }
    if (fps <= 0) fps = 30;
    if (fps > 120) fps = 120;
    if (startMs < 0) startMs = 0;
#if defined(_WIN32)
    if (why && cap) snprintf(why, cap, "video decoding needs the Linux runtime this build is not");
    return NULL;
#else
    v = (ApakVideo *)calloc(1, sizeof *v);
    if (!v) {
        if (why && cap) snprintf(why, cap, "no memory for the decoder");
        return NULL;
    }
    v->w = w;
    v->h = h;
    v->fps = fps;
    v->startMs = startMs;
    v->paused = paused ? 1 : 0;
    v->exitStatus = -1;
    v->feed = 0;
    pthread_mutex_init(&v->mu, NULL);
    pthread_cond_init(&v->resume, NULL);
    v->front = (uint32_t *)calloc((size_t)w * (size_t)h, sizeof(uint32_t));
    v->back = (uint32_t *)calloc((size_t)w * (size_t)h, sizeof(uint32_t));
    if (!v->front || !v->back) {
        if (why && cap) snprintf(why, cap, "no memory for a %dx%d frame", w, h);
        free(v->front);
        free(v->back);
        pthread_cond_destroy(&v->resume);
        pthread_mutex_destroy(&v->mu);
        free(v);
        return NULL;
    }
    {
        int fds[2];
        pid_t pid;
        if (pipe(fds) != 0) {
            if (why && cap) snprintf(why, cap, "pipe(): %s", strerror(errno));
            free(v->front);
            free(v->back);
            pthread_cond_destroy(&v->resume);
            pthread_mutex_destroy(&v->mu);
            free(v);
            return NULL;
        }
        pid = fork();
        if (pid < 0) {
            if (why && cap) snprintf(why, cap, "fork(): %s", strerror(errno));
            close(fds[0]);
            close(fds[1]);
            free(v->front);
            free(v->back);
            pthread_cond_destroy(&v->resume);
            pthread_mutex_destroy(&v->mu);
            free(v);
            return NULL;
        }
        if (pid == 0) {
            char size[64];
            char rate[32];
            int devnull;
            /* The child has its own copy of the parent's descriptor set. */
            close(fds[0]);
            dup2(fds[1], 1);
            devnull = open("/dev/null", O_WRONLY);
            if (devnull >= 0) {
                dup2(devnull, 2);
                close(devnull);
            }
            if (fds[1] != 1) close(fds[1]);
            char seek[32];
            snprintf(size, sizeof size, "scale=%d:%d", w, h);
            snprintf(rate, sizeof rate, "%d", fps);
            snprintf(seek, sizeof seek, "%.3f", (double)startMs / 1000.0);
            /* -an: the sound is a second child's job (below), so this pipe
             * carries pictures only. -nostdin so a broken stream cannot eat
             * the terminal. -ss before -i seeks the input itself. */
            if (startMs > 0)
                execl(apak_videoTool(), apak_videoTool(), "-nostdin", "-v", "error", "-ss", seek, "-i", source, "-an",
                      "-vf", size, "-pix_fmt", "rgba", "-f", "rawvideo", "-r", rate, "-", (char *)NULL);
            else
                execl(apak_videoTool(), apak_videoTool(), "-nostdin", "-v", "error", "-i", source, "-an", "-vf",
                      size, "-pix_fmt", "rgba", "-f", "rawvideo", "-r", rate, "-", (char *)NULL);
            _exit(127);
        }
        close(fds[1]);
        v->pid = pid;
        v->fd = fds[0];
        v->running = 1;
        if (pthread_create(&v->reader, NULL, videoReader, v) != 0) {
            if (why && cap) snprintf(why, cap, "no thread for the decoder's frames");
            kill(pid, SIGKILL);
            close(fds[0]);
            v->running = 0;
            free(v->front);
            free(v->back);
            pthread_cond_destroy(&v->resume);
            pthread_mutex_destroy(&v->mu);
            free(v);
            return NULL;
        }
        v->readerStarted = 1;
    }
    /* The sound track is a second child writing s16le PCM into the mixer's
     * feed. A movie with no audio track (or a host with no feed left) simply
     * has no sound; the picture still plays. */
    {
        int feed = apak_wavmixFeedOpen(APAK_WAVMIX_RATE, 2);
        pthread_mutex_lock(&v->mu);
        v->feed = feed;
        pthread_mutex_unlock(&v->mu);
        if (feed && paused) apak_wavmixFeedSetPlaying(feed, 0);
    }
    if (v->feed) {
        int afds[2];
        if (pipe(afds) == 0) {
            pid_t apid = fork();
            if (apid == 0) {
                int devnull;
                close(afds[0]);
                dup2(afds[1], 1);
                devnull = open("/dev/null", O_WRONLY);
                if (devnull >= 0) {
                    dup2(devnull, 2);
                    close(devnull);
                }
                if (afds[1] != 1) close(afds[1]);
                {
                    char seek[32];
                    snprintf(seek, sizeof seek, "%.3f", (double)startMs / 1000.0);
                    if (startMs > 0)
                        execl(apak_videoTool(), apak_videoTool(), "-nostdin", "-v", "error", "-ss", seek, "-i",
                              source, "-vn", "-ac", "2", "-ar", "48000", "-f", "s16le", "-", (char *)NULL);
                    else
                        execl(apak_videoTool(), apak_videoTool(), "-nostdin", "-v", "error", "-i", source, "-vn",
                              "-ac", "2", "-ar", "48000", "-f", "s16le", "-", (char *)NULL);
                }
                _exit(127);
            }
            if (apid > 0) {
                close(afds[1]);
                v->apid = apid;
                v->afd = afds[0];
                v->audioRunning = 1;
                if (pthread_create(&v->areader, NULL, audioReader, v) != 0) {
                    kill(apid, SIGKILL);
                    close(afds[0]);
                    v->afd = -1;
                    v->apid = 0;
                    v->audioRunning = 0;
                    waitpid(apid, NULL, 0);
                } else {
                    v->areaderStarted = 1;
                }
            } else {
                close(afds[0]);
                close(afds[1]);
            }
        }
    }
    v->error[0] = '\0';
    fprintf(stderr, "[androidrt][jni] MediaPlayer: decoding %s at %dx%d through %s%s\n", source, w, h,
            apak_videoTool(), v->apid > 0 ? " (sound into the mixer)" : "");
    return v;
#endif
}

ApakVideo *apak_videoOpen(const char *source, int w, int h, int fps, char *why, unsigned cap) {
    return videoOpen(source, w, h, fps, 0, 0, why, cap);
}

ApakVideo *apak_videoOpenAt(const char *source, int w, int h, int fps, int startMs, char *why, unsigned cap) {
    return videoOpen(source, w, h, fps, startMs, 0, why, cap);
}

ApakVideo *apak_videoOpenAtPaused(const char *source, int w, int h, int fps, int startMs, char *why, unsigned cap) {
    return videoOpen(source, w, h, fps, startMs, 1, why, cap);
}

int apak_videoFrame(ApakVideo *v, int *w, int *h, const uint32_t **px) {
    int ok;
    if (!v) return 0;
    pthread_mutex_lock(&v->mu);
    ok = v->have;
    if (ok) {
        if (w) *w = v->w;
        if (h) *h = v->h;
        if (px) *px = v->front;
    }
    pthread_mutex_unlock(&v->mu);
    return ok;
}

int apak_videoFrames(ApakVideo *v) {
    int n;
    if (!v) return 0;
    pthread_mutex_lock(&v->mu);
    n = v->frames;
    pthread_mutex_unlock(&v->mu);
    return n;
}

int apak_videoAudioFrames(ApakVideo *v) {
    int n;
    if (!v) return 0;
    pthread_mutex_lock(&v->mu);
    n = v->audioFrames;
    pthread_mutex_unlock(&v->mu);
    return n;
}

int apak_videoPositionMs(ApakVideo *v) {
    long long pos;
    if (!v) return 0;
    pthread_mutex_lock(&v->mu);
    if (v->feed && v->audioFrames > 0 && !v->soundDone) {
        double played = apak_wavmixFeedPlayed(v->feed);
        pos = (long long)v->startMs + (long long)(played * 1000.0 / (double)APAK_WAVMIX_RATE);
    } else {
        int fps = v->fps > 0 ? v->fps : 30;
        pos = (long long)v->startMs + (long long)v->frames * 1000 / fps;
    }
    pthread_mutex_unlock(&v->mu);
    if (pos < 0) pos = 0;
    if (pos > 2147483647LL) pos = 2147483647LL;
    return (int)pos;
}

int apak_videoRunning(ApakVideo *v) {
    int r;
    if (!v) return 0;
    pthread_mutex_lock(&v->mu);
    r = v->running || v->audioRunning;
    pthread_mutex_unlock(&v->mu);
    return r;
}

void apak_videoPause(ApakVideo *v, int paused) {
    int feed;
    if (!v) return;
    pthread_mutex_lock(&v->mu);
    v->paused = paused ? 1 : 0;
    if (!v->paused) pthread_cond_broadcast(&v->resume);
    feed = v->feed;
    pthread_mutex_unlock(&v->mu);
    if (feed) apak_wavmixFeedSetPlaying(feed, !paused);
}

void apak_videoSetVolume(ApakVideo *v, float left, float right) {
    int feed;
    if (!v) return;
    pthread_mutex_lock(&v->mu);
    feed = v->feed;
    pthread_mutex_unlock(&v->mu);
    if (feed) apak_wavmixFeedSetVolume(feed, left, right);
}

int apak_videoExit(ApakVideo *v) { return v ? v->exitStatus : -2; }
const char *apak_videoLastError(ApakVideo *v) { return v ? v->error : ""; }

void apak_videoClose(ApakVideo *v) {
    if (!v) return;
#if !defined(_WIN32)
    {
        int feed;
        pthread_mutex_lock(&v->mu);
        v->running = 0;
        v->audioRunning = 0;
        feed = v->feed;
        v->feed = 0;
        pthread_cond_broadcast(&v->resume);
        pthread_mutex_unlock(&v->mu);
        /* Closing the feed wakes a reader waiting for room in the ring. */
        if (feed) apak_wavmixFeedClose(feed);
    }
    if (v->pid > 0) {
        /* ffmpeg stops on SIGTERM; a decoder that ignores it is killed. It is
         * the runtime's own child, so reaping it here is what keeps a stopped
         * video from leaving a zombie between plays. */
        kill(v->pid, SIGTERM);
        if (v->readerStarted) pthread_join(v->reader, NULL);
        v->readerStarted = 0;
        if (v->fd >= 0) close(v->fd);
        v->fd = -1;
        {
            int status = 0;
            if (waitpid(v->pid, &status, 0) == v->pid) {
                v->exitStatus = WIFEXITED(status) ? WEXITSTATUS(status) : -1;
            }
        }
        v->pid = 0;
    }
    if (v->apid > 0) {
        kill(v->apid, SIGTERM);
        if (v->areaderStarted) pthread_join(v->areader, NULL);
        v->areaderStarted = 0;
        if (v->afd >= 0) close(v->afd);
        v->afd = -1;
        waitpid(v->apid, NULL, 0);
        v->apid = 0;
    }
#endif
    free(v->front);
    free(v->back);
    pthread_cond_destroy(&v->resume);
    pthread_mutex_destroy(&v->mu);
    free(v);
}
