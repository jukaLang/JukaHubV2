/* videoplay.c — ffmpeg -> raw ARGB frames (see videoplay.h).
 *
 * The child writes RGBA (ffmpeg's rgba pixel format is R,G,B,A bytes, which is
 * ARGB in little-endian uint32 form) and the reader thread swaps a full frame
 * into the front buffer only when all of it arrived: the View pass never draws
 * a half-written picture, and a stalled decoder keeps the last good frame.
 */
#define _GNU_SOURCE
#include "videoplay.h"

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#if !defined(_WIN32)
#include <fcntl.h>
#include <pthread.h>
#include <signal.h>
#include <sys/wait.h>
#include <unistd.h>
#endif

#define VIDEO_MAX_PIXELS (1920 * 1080)
#define VIDEO_ERR_MAX   200

struct ApakVideo {
#if !defined(_WIN32)
    pid_t pid;
    int fd;
    pthread_t reader;
    int readerStarted;
#endif
    int w, h, fps;
    uint32_t *front;
    uint32_t *back;
    pthread_mutex_t mu;
    int have;
    int frames;
    int running;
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
static void *videoReader(void *arg) {
    ApakVideo *v = (ApakVideo *)arg;
    size_t need = (size_t)v->w * (size_t)v->h;
    uint32_t *tmp = (uint32_t *)malloc(need * sizeof(uint32_t));
    if (!tmp) {
        snprintf(v->error, sizeof v->error, "no memory for a %dx%d frame", v->w, v->h);
        pthread_mutex_lock(&v->mu);
        v->running = 0;
        pthread_mutex_unlock(&v->mu);
        return NULL;
    }
    while (1) {
        size_t got = 0;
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
    }
done:
    pthread_mutex_lock(&v->mu);
    v->running = 0;
    pthread_mutex_unlock(&v->mu);
    free(tmp);
    return NULL;
}
#endif

ApakVideo *apak_videoOpen(const char *source, int w, int h, int fps, char *why, unsigned cap) {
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
    v->exitStatus = -1;
    pthread_mutex_init(&v->mu, NULL);
    v->front = (uint32_t *)calloc((size_t)w * (size_t)h, sizeof(uint32_t));
    v->back = (uint32_t *)calloc((size_t)w * (size_t)h, sizeof(uint32_t));
    if (!v->front || !v->back) {
        if (why && cap) snprintf(why, cap, "no memory for a %dx%d frame", w, h);
        free(v->front);
        free(v->back);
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
            snprintf(size, sizeof size, "scale=%d:%d", w, h);
            snprintf(rate, sizeof rate, "%d", fps);
            /* -an: sound is the mixer's job, and two decoders would fight for
             * the same sink. -nostdin so a broken stream cannot eat the
             * terminal. */
            execl(apak_videoTool(), apak_videoTool(), "-nostdin", "-v", "error", "-i", source, "-an", "-vf", size,
                  "-pix_fmt", "rgba", "-f", "rawvideo", "-r", rate, "-", (char *)NULL);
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
            pthread_mutex_destroy(&v->mu);
            free(v);
            return NULL;
        }
        v->readerStarted = 1;
        v->error[0] = '\0';
        fprintf(stderr, "[androidrt][jni] MediaPlayer: decoding %s at %dx%d through %s\n", source, w, h,
                apak_videoTool());
    }
    return v;
#endif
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

int apak_videoRunning(ApakVideo *v) {
    int r;
    if (!v) return 0;
    pthread_mutex_lock(&v->mu);
    r = v->running;
    pthread_mutex_unlock(&v->mu);
    return r;
}

int apak_videoExit(ApakVideo *v) { return v ? v->exitStatus : -2; }
const char *apak_videoLastError(ApakVideo *v) { return v ? v->error : ""; }

void apak_videoClose(ApakVideo *v) {
    if (!v) return;
#if !defined(_WIN32)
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
#endif
    free(v->front);
    free(v->back);
    pthread_mutex_destroy(&v->mu);
    free(v);
}
