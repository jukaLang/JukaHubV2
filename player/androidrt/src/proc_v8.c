/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* proc_v8.c — java.lang.Runtime.exec / java.lang.Process and the J2V8 bridge.
 *
 * Process support is real POSIX fork/exec: pipes for the child's stdin,
 * stdout and stderr, environment and working-directory arguments, waitFor and
 * exitValue. The V8/J2V8 classes SmartTube's poToken solver uses are backed by
 * a node helper process: scripts, promises, globals and registered Java
 * callbacks all run in a real JavaScript engine while the Java side keeps the
 * J2V8 method shapes.
 */
#define _GNU_SOURCE
#define _XOPEN_SOURCE 700
#include <ctype.h>
#include <errno.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
#if !defined(_WIN32)
#define PV_POSIX 1
#include <fcntl.h>
#include <signal.h>
#include <sys/ioctl.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>
#else
#define PV_POSIX 0
#endif
#include "jni.h"
#define IMPL(name) static void name(ApakJCall *c)
#define ARG(i) ((ApakJObject *)c->args[i].l)
#define ARGS(i) apak_jniStringUtf(ARG(i))
#define RETS(s) (c->ret.l = apak_jniNewString(s))
#define RETO(o) (c->ret.l = (o))
#define RETI(v) (c->ret.i = (int32_t)(v))
#define RETJ(v) (c->ret.j = (int64_t)(v))
#define RETD(v) (c->ret.d = (double)(v))
#define RETZ(v) (c->ret.z = (v) ? 1 : 0)
#define M(n, s, f) { n, s, 0, f }
#define S(n, s, f) { n, s, 1, f }
#define END { NULL, NULL, 0, NULL }
#define FS(n, s) { n, s, 1 }
#define FEND { NULL, NULL, 0 }

/* ── java.lang.Process ─────────────────────────────────────────────── */

typedef struct {
    int refs;
#if PV_POSIX
    pid_t pid;
    int in_fd, out_fd, err_fd;
    int reaped, status, exitcode;
#else
    int dummy;
#endif
} Proc;
typedef struct { Proc *p; int fd; int which; } ProcStream;
typedef struct { Proc *p; int fd; } ProcOutStream;
typedef struct { Proc *p; } ProcHolder;

static void procRef(Proc *p) { if (p) __atomic_add_fetch(&p->refs, 1, __ATOMIC_RELAXED); }
static void procUnref(Proc *p);
static void procPayloadFree(void *vp) { procUnref((Proc *)vp); }
static void procUnref(Proc *p) {
    if (!p) return;
    if (__atomic_sub_fetch(&p->refs, 1, __ATOMIC_ACQ_REL) != 0) return;
#if PV_POSIX
    if (p->in_fd >= 0) close(p->in_fd);
    if (p->out_fd >= 0) close(p->out_fd);
    if (p->err_fd >= 0) close(p->err_fd);
    if (!p->reaped && p->pid > 0) {
        int st;
        if (waitpid(p->pid, &st, WNOHANG) == p->pid) { p->reaped = 1; p->status = st; }
    }
#endif
    free(p);
}
static Proc *procOf(ApakJObject *o) { return o ? (Proc *)apak_jniPayload(o) : NULL; }
static ProcStream *pstreamOf(ApakJObject *o) { return o ? (ProcStream *)apak_jniPayload(o) : NULL; }
static ProcOutStream *postreamOf(ApakJObject *o) { return o ? (ProcOutStream *)apak_jniPayload(o) : NULL; }
static void pstreamFree(void *p) {
    ProcStream *s = (ProcStream *)p;
    if (!s) return;
#if PV_POSIX
    if (s->fd >= 0) {
        close(s->fd);
        if (s->p) {
            if (s->which == 0 && s->p->out_fd == s->fd) s->p->out_fd = -1;
            else if (s->which == 1 && s->p->err_fd == s->fd) s->p->err_fd = -1;
        }
    }
#endif
    procUnref(s->p);
    free(s);
}
static void postreamFree(void *p) {
    ProcOutStream *s = (ProcOutStream *)p;
    if (!s) return;
#if PV_POSIX
    if (s->fd >= 0) {
        close(s->fd);
        if (s->p && s->p->in_fd == s->fd) s->p->in_fd = -1;
    }
#endif
    procUnref(s->p);
    free(s);
}

#if PV_POSIX
static char **splitCommand(const char *s, int *outN) {
    char **v = NULL;
    int n = 0, cap = 0;
    const char *p = s ? s : "";
    while (*p) {
        while (*p && isspace((unsigned char)*p)) p++;
        if (!*p) break;
        size_t len = 0, c = 64;
        char *arg = malloc(c);
        while (*p && !isspace((unsigned char)*p)) {
            char ch = *p++;
            if (ch == '\'' || ch == '"') {
                char q = ch;
                while (*p && *p != q) {
                    if (q == '"' && *p == '\\' && p[1]) p++;
                    if (len + 1 >= c) { c *= 2; arg = realloc(arg, c); }
                    arg[len++] = *p++;
                }
                if (*p == q) p++;
            } else {
                if (ch == '\\' && p[0]) ch = *p++;
                if (len + 1 >= c) { c *= 2; arg = realloc(arg, c); }
                arg[len++] = ch;
            }
        }
        arg[len] = 0;
        if (n + 2 > cap) { cap = cap ? cap * 2 : 8; v = realloc(v, (size_t)cap * sizeof *v); }
        v[n++] = arg;
    }
    if (n + 1 > cap) { cap = n + 1; v = realloc(v, (size_t)cap * sizeof *v); }
    v[n] = NULL;
    *outN = n;
    return v;
}
static void freeVec(char **v) {
    if (!v) return;
    for (size_t i = 0; v[i]; i++) free(v[i]);
    free(v);
}
static char **jstringArray(const ApakJObject *a, int *outN) {
    int n = a ? apak_jniArrayCount((ApakJObject *)a) : 0;
    char **v = calloc((size_t)n + 1, sizeof *v);
    for (int i = 0; i < n; i++) {
        ApakJObject *s = apak_jniArrayGet((ApakJObject *)a, i);
        const char *u = apak_jniStringUtf(s);
        v[i] = strdup(u ? u : "");
    }
    *outN = n;
    return v;
}
static char *javaFilePath(ApakJCall *c, ApakJObject *f) {
    ApakJValue r;
    const char *s;
    if (!f) return NULL;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(c->env, f, "getPath", "()Ljava/lang/String;", NULL, &r) != 0) return NULL;
    s = apak_jniStringUtf((ApakJObject *)r.l);
    return s ? strdup(s) : NULL;
}
static int procStatus(const Proc *p) {
    if (WIFEXITED(p->status)) return WEXITSTATUS(p->status);
    if (WIFSIGNALED(p->status)) return 128 + WTERMSIG(p->status);
    return -1;
}
static int procReap(Proc *p, int block) {
    int st;
    if (!p || !PV_POSIX || p->pid <= 0) return 1;
    if (p->reaped) return 1;
    for (;;) {
        pid_t r = waitpid(p->pid, &st, block ? 0 : WNOHANG);
        if (r == p->pid) {
            p->status = st;
            p->exitcode = procStatus(p);
            p->reaped = 1;
            return 1;
        }
        if (r < 0) {
            if (errno == EINTR) continue;
            p->reaped = 1;
            p->exitcode = -1;
            return 1;
        }
        return 0;
    }
}
static Proc *spawnProc(ApakJCall *c, char **argv, char **envp, const char *cwd) {
    int inp[2], outp[2], errp[2], ep[2];
    pid_t pid;
    int errcode = 0;
    ssize_t nr;
    Proc *p;
    if (!argv || !argv[0] || !argv[0][0]) {
        apak_jniThrow(c->env, "java/io/IOException", "exec: empty command");
        return NULL;
    }
    if (pipe(inp) || pipe(outp) || pipe(errp) || pipe(ep)) {
        apak_jniThrow(c->env, "java/io/IOException", strerror(errno));
        return NULL;
    }
    fcntl(ep[1], F_SETFD, FD_CLOEXEC);
    signal(SIGPIPE, SIG_IGN);
    pid = fork();
    if (pid < 0) {
        errcode = errno;
        close(inp[0]); close(inp[1]); close(outp[0]); close(outp[1]);
        close(errp[0]); close(errp[1]); close(ep[0]); close(ep[1]);
        apak_jniThrow(c->env, "java/io/IOException", strerror(errcode));
        return NULL;
    }
    if (pid == 0) {
        dup2(inp[0], 0); dup2(outp[1], 1); dup2(errp[1], 2);
        close(inp[0]); close(inp[1]); close(outp[0]); close(outp[1]);
        close(errp[0]); close(errp[1]); close(ep[0]);
        if (cwd && *cwd && chdir(cwd) != 0) {
            int e = errno;
            (void)!write(ep[1], &e, sizeof e);
            _exit(127);
        }
        if (envp) {
            clearenv();
            for (int i = 0; envp[i]; i++) {
                char *kv = strdup(envp[i]);
                if (kv) { putenv(kv); }
            }
        }
        execvp(argv[0], argv);
        {
            int e = errno;
            (void)!write(ep[1], &e, sizeof e);
        }
        _exit(127);
    }
    close(inp[0]); close(outp[1]); close(errp[1]); close(ep[1]);
    nr = read(ep[0], &errcode, sizeof errcode);
    close(ep[0]);
    if (nr == (ssize_t)sizeof errcode && errcode != 0) {
        int st;
        while (waitpid(pid, &st, 0) < 0 && errno == EINTR) {}
        close(inp[1]); close(outp[0]); close(errp[0]);
        {
            char msg[512];
            snprintf(msg, sizeof msg, "Cannot run program \"%s\": %s", argv[0], strerror(errcode));
            apak_jniThrow(c->env, "java/io/IOException", msg);
        }
        return NULL;
    }
    p = calloc(1, sizeof *p);
    if (!p) {
        close(inp[1]); close(outp[0]); close(errp[0]);
        kill(pid, SIGKILL);
        while (waitpid(pid, NULL, 0) < 0 && errno == EINTR) {}
        apak_jniThrow(c->env, "java/io/IOException", "out of memory");
        return NULL;
    }
    p->refs = 1;
    p->pid = pid;
    p->in_fd = inp[1];
    p->out_fd = outp[0];
    p->err_fd = errp[0];
    return p;
}
#endif

static void runtimeExec(ApakJCall *c, int cmdIsArray, int hasEnv, int hasDir) {
#if PV_POSIX
    char **argv = NULL, **envp = NULL, **v = NULL;
    int argc = 0, envc = 0;
    char *cwd = NULL;
    Proc *p;
    if (cmdIsArray) {
        argv = jstringArray(ARG(0), &argc);
    } else {
        const char *s = ARGS(0);
        argv = splitCommand(s ? s : "", &argc);
    }
    if (argc <= 0) {
        freeVec(argv);
        apak_jniThrow(c->env, "java/io/IOException", "exec: empty command");
        return;
    }
    /* Android apps launch /system/bin/sh for shell commands; on this host the
     * same shell is /bin/sh, so map the Android path to it. */
    if (strcmp(argv[0], "/system/bin/sh") == 0) {
        char *mapped = strdup("/bin/sh");
        if (mapped) { free(argv[0]); argv[0] = mapped; }
    }
    if (hasEnv && ARG(1) != NULL) {
        v = jstringArray(ARG(1), &envc);
        envp = v;
    }
    if (hasDir) {
        int di = cmdIsArray ? (hasEnv ? 2 : 1) : (hasEnv ? 2 : 1);
        cwd = javaFilePath(c, ARG(di));
    }
    p = spawnProc(c, argv, envp, cwd);
    if (!p) {
        freeVec(argv);
        freeVec(v);
        free(cwd);
        return;
    }
    {
        ApakJObject *po = apak_jniNewInstance("java/lang/Process");
        if (!po) {
            procUnref(p);
            freeVec(argv); freeVec(v); free(cwd);
            return;
        }
        apak_jniSetPayload(po, p, procPayloadFree);
        RETO(po);
    }
    freeVec(argv);
    freeVec(v);
    free(cwd);
#else
    (void)cmdIsArray; (void)hasEnv; (void)hasDir;
    apak_jniThrow(c->env, "java/io/IOException", "Runtime.exec is not implemented on this host");
#endif
}
IMPL(rt_exec_str) { runtimeExec(c, 0, 0, 0); }
IMPL(rt_exec_arr) { runtimeExec(c, 1, 0, 0); }
IMPL(rt_exec_str_env) { runtimeExec(c, 0, 1, 0); }
IMPL(rt_exec_arr_env) { runtimeExec(c, 1, 1, 0); }
IMPL(rt_exec_str_env_dir) { runtimeExec(c, 0, 1, 1); }
IMPL(rt_exec_arr_env_dir) { runtimeExec(c, 1, 1, 1); }

IMPL(jproc_waitFor) {
    Proc *p = procOf(c->self);
    if (!p) { RETI(-1); return; }
#if PV_POSIX
    procReap(p, 1);
    RETI(p->exitcode);
#else
    RETI(-1);
#endif
}
IMPL(jproc_waitForTimeout) {
    Proc *p = procOf(c->self);
    long long ms = c->args[0].j;
    if (!p) { RETZ(0); return; }
    if (ARG(1)) {
        ApakJValue a, r;
        memset(&a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a.j = ms;
        if (apak_jniCallMethod(c->env, ARG(1), "toMillis", "(J)J", &a, &r) == 0) ms = r.j;
    }
#if PV_POSIX
    if (ms < 0) ms = 0;
    {
        struct timespec start, now;
        clock_gettime(CLOCK_MONOTONIC, &start);
        for (;;) {
            if (procReap(p, 0)) { RETZ(1); return; }
            clock_gettime(CLOCK_MONOTONIC, &now);
            long long el = (now.tv_sec - start.tv_sec) * 1000LL + (now.tv_nsec - start.tv_nsec) / 1000000LL;
            if (el >= ms) { RETZ(0); return; }
            struct timespec sl = { 0, 5000000 };
            nanosleep(&sl, NULL);
        }
    }
#else
    RETZ(0);
#endif
}
IMPL(jproc_exitValue) {
    Proc *p = procOf(c->self);
    if (!p) { RETI(-1); return; }
#if PV_POSIX
    if (!p->reaped) procReap(p, 0);
    if (!p->reaped) {
        apak_jniThrow(c->env, "java/lang/IllegalThreadStateException", "process hasn't exited");
        RETI(-1);
        return;
    }
    RETI(p->exitcode);
#else
    RETI(-1);
#endif
}
IMPL(jproc_isAlive) {
    Proc *p = procOf(c->self);
    if (!p) { RETZ(0); return; }
#if PV_POSIX
    if (p->reaped) { RETZ(0); return; }
    if (procReap(p, 0)) { RETZ(0); return; }
    RETZ(1);
#else
    RETZ(0);
#endif
}
IMPL(jproc_destroy) {
    Proc *p = procOf(c->self);
#if PV_POSIX
    if (p && !p->reaped && p->pid > 0) kill(p->pid, SIGTERM);
#else
    (void)p;
#endif
}
IMPL(jproc_destroyForcibly) {
    Proc *p = procOf(c->self);
#if PV_POSIX
    if (p && !p->reaped && p->pid > 0) kill(p->pid, SIGKILL);
#else
    (void)p;
#endif
    RETO(c->self);
}
IMPL(jproc_getInputStream) {
    Proc *p = procOf(c->self);
    ApakJObject *s = apak_jniNewInstance("androidrt/ProcessInputStream");
    ProcStream *ps;
    if (!p || !s) return;
    ps = calloc(1, sizeof *ps);
    if (!ps) return;
#if PV_POSIX
    ps->fd = p->out_fd;
    ps->which = 0;
#else
    ps->fd = -1;
#endif
    ps->p = p;
    procRef(p);
    apak_jniSetPayload(s, ps, pstreamFree);
    RETO(s);
}
IMPL(jproc_getErrorStream) {
    Proc *p = procOf(c->self);
    ApakJObject *s = apak_jniNewInstance("androidrt/ProcessInputStream");
    ProcStream *ps;
    if (!p || !s) return;
    ps = calloc(1, sizeof *ps);
    if (!ps) return;
#if PV_POSIX
    ps->fd = p->err_fd;
    ps->which = 1;
#else
    ps->fd = -1;
#endif
    ps->p = p;
    procRef(p);
    apak_jniSetPayload(s, ps, pstreamFree);
    RETO(s);
}
IMPL(jproc_getOutputStream) {
    Proc *p = procOf(c->self);
    ApakJObject *s = apak_jniNewInstance("androidrt/ProcessOutputStream");
    ProcOutStream *ps;
    if (!p || !s) return;
    ps = calloc(1, sizeof *ps);
    if (!ps) return;
#if PV_POSIX
    ps->fd = p->in_fd;
#else
    ps->fd = -1;
#endif
    ps->p = p;
    procRef(p);
    apak_jniSetPayload(s, ps, postreamFree);
    RETO(s);
}
IMPL(jproc_pid) {
    Proc *p = procOf(c->self);
#if PV_POSIX
    RETJ(p ? (int64_t)p->pid : -1);
#else
    (void)p; RETJ(-1);
#endif
}
IMPL(jproc_toString) {
    Proc *p = procOf(c->self);
    char buf[64];
#if PV_POSIX
    snprintf(buf, sizeof buf, "Process[pid=%ld]", p ? (long)p->pid : -1L);
#else
    (void)p; snprintf(buf, sizeof buf, "Process");
#endif
    RETS(buf);
}
IMPL(pin_read) {
    ProcStream *s = pstreamOf(c->self);
    unsigned char ch;
#if PV_POSIX
    if (!s || s->fd < 0) { RETI(-1); return; }
    for (;;) {
        ssize_t n = read(s->fd, &ch, 1);
        if (n == 1) { RETI((int)ch); return; }
        if (n < 0 && errno == EINTR) continue;
        RETI(-1); return;
    }
#else
    (void)s; (void)ch; RETI(-1);
#endif
}
IMPL(pin_read_bytes) {
    ProcStream *s = pstreamOf(c->self);
    int32_t off = c->nargs >= 3 ? c->args[1].i : 0;
    int32_t len = c->nargs >= 3 ? c->args[2].i : 0;
    int32_t total = 0;
    char type = 0;
    unsigned char *dst = (unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    if (c->nargs < 3) len = total;
    if (!dst || off < 0 || len < 0 || off + len > total) {
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "read");
        RETI(-1);
        return;
    }
#if PV_POSIX
    if (!s || s->fd < 0) { RETI(-1); return; }
    for (;;) {
        ssize_t n = read(s->fd, dst + off, (size_t)len);
        if (n < 0 && errno == EINTR) continue;
        RETI(n < 0 ? -1 : (int32_t)n);
        return;
    }
#else
    (void)s; RETI(-1);
#endif
}
IMPL(pin_available) {
    ProcStream *s = pstreamOf(c->self);
#if PV_POSIX
    int n = 0;
    if (!s || s->fd < 0) { RETI(0); return; }
    if (ioctl(s->fd, FIONREAD, &n) != 0) n = 0;
    RETI(n);
#else
    (void)s; RETI(0);
#endif
}
IMPL(pin_close) {
    ProcStream *s = pstreamOf(c->self);
#if PV_POSIX
    if (s && s->fd >= 0) {
        close(s->fd);
        if (s->p) {
            if (s->which == 0 && s->p->out_fd == s->fd) s->p->out_fd = -1;
            else if (s->which == 1 && s->p->err_fd == s->fd) s->p->err_fd = -1;
        }
        s->fd = -1;
    }
#else
    (void)s;
#endif
}
IMPL(pout_write_int) {
    ProcOutStream *s = postreamOf(c->self);
#if PV_POSIX
    unsigned char ch = (unsigned char)c->args[0].i;
    if (!s || s->fd < 0) return;
    for (;;) {
        ssize_t n = write(s->fd, &ch, 1);
        if (n < 0 && errno == EINTR) continue;
        break;
    }
#else
    (void)s;
#endif
}
IMPL(pout_write_bytes) {
    ProcOutStream *s = postreamOf(c->self);
    int32_t off = c->nargs >= 3 ? c->args[1].i : 0;
    int32_t len = c->nargs >= 3 ? c->args[2].i : 0;
    int32_t total = 0;
    char type = 0;
    const unsigned char *data = (const unsigned char *)apak_jniArrayData(ARG(0), &total, &type);
    if (c->nargs < 3) len = total;
    if (!data || off < 0 || len < 0 || off + len > total) {
        apak_jniThrow(c->env, "java/lang/IndexOutOfBoundsException", "write");
        return;
    }
#if PV_POSIX
    if (!s || s->fd < 0) return;
    {
        int32_t done = 0;
        while (done < len) {
            ssize_t n = write(s->fd, data + off + done, (size_t)(len - done));
            if (n < 0) { if (errno == EINTR) continue; break; }
            done += (int32_t)n;
        }
    }
#else
    (void)s;
#endif
}
IMPL(pout_close) {
    ProcOutStream *s = postreamOf(c->self);
#if PV_POSIX
    if (s && s->fd >= 0) {
        close(s->fd);
        if (s->p && s->p->in_fd == s->fd) s->p->in_fd = -1;
        s->fd = -1;
    }
#else
    (void)s;
#endif
}
static void noopCall(ApakJCall *c) { (void)c; }

/* ── V8/J2V8 bridge (node helper) ──────────────────────────────────── */

typedef struct { char *s; size_t n, cap; } Sb;
static void sbInit(Sb *b) { b->cap = 128; b->n = 0; b->s = malloc(b->cap); if (b->s) b->s[0] = 0; }
static void sbAddN(Sb *b, const char *s, size_t n) {
    if (!b->s) return;
    if (b->n + n + 1 > b->cap) {
        size_t c = b->cap ? b->cap : 128;
        while (c < b->n + n + 1) c *= 2;
        char *g = realloc(b->s, c);
        if (!g) return;
        b->s = g; b->cap = c;
    }
    memcpy(b->s + b->n, s, n);
    b->n += n;
    b->s[b->n] = 0;
}
static void sbAdd(Sb *b, const char *s) { if (s) sbAddN(b, s, strlen(s)); }
static void sbAddQ(Sb *b, const char *s) {
    sbAddN(b, "\"", 1);
    if (s) for (const unsigned char *p = (const unsigned char *)s; *p; p++) {
        char t[8];
        switch (*p) {
        case '"': sbAddN(b, "\\\"", 2); break;
        case '\\': sbAddN(b, "\\\\", 2); break;
        case '\n': sbAddN(b, "\\n", 2); break;
        case '\r': sbAddN(b, "\\r", 2); break;
        case '\t': sbAddN(b, "\\t", 2); break;
        default:
            if (*p < 0x20) { snprintf(t, sizeof t, "\\u%04x", *p); sbAdd(b, t); }
            else sbAddN(b, (const char *)p, 1);
        }
    }
    sbAddN(b, "\"", 1);
}
static char *jsonStrField(const char *line, const char *key) {
    char pat[96];
    const char *p, *e;
    Sb b;
    if (!line || !key) return NULL;
    snprintf(pat, sizeof pat, "\"%s\":", key);
    p = strstr(line, pat);
    if (!p) return NULL;
    p += strlen(pat);
    while (*p == ' ' || *p == '\t') p++;
    if (*p != '"') return NULL;
    p++;
    sbInit(&b);
    while (*p && *p != '"') {
        if (*p == '\\') {
            p++;
            switch (*p) {
            case 'n': sbAddN(&b, "\n", 1); break;
            case 'r': sbAddN(&b, "\r", 1); break;
            case 't': sbAddN(&b, "\t", 1); break;
            case 'b': sbAddN(&b, "\b", 1); break;
            case 'f': sbAddN(&b, "\f", 1); break;
            case 'u': {
                unsigned cp = 0;
                for (int i = 0; i < 4 && p[1 + i]; i++) {
                    char ch = p[1 + i];
                    cp = (cp << 4) | (unsigned)(ch >= '0' && ch <= '9' ? ch - '0' :
                         (ch >= 'a' && ch <= 'f') ? ch - 'a' + 10 :
                         (ch >= 'A' && ch <= 'F') ? ch - 'A' + 10 : 0);
                }
                p += 4;
                if (cp < 0x80) { char q = (char)cp; sbAddN(&b, &q, 1); }
                else if (cp < 0x800) {
                    char q[2] = { (char)(0xc0 | (cp >> 6)), (char)(0x80 | (cp & 0x3f)) };
                    sbAddN(&b, q, 2);
                } else {
                    char q[3] = { (char)(0xe0 | (cp >> 12)), (char)(0x80 | ((cp >> 6) & 0x3f)),
                                  (char)(0x80 | (cp & 0x3f)) };
                    sbAddN(&b, q, 3);
                }
                break;
            }
            default: if (*p) sbAddN(&b, p, 1); break;
            }
            if (*p) p++;
        } else {
            sbAddN(&b, p, 1);
            p++;
        }
    }
    e = b.s ? b.s : NULL;
    (void)e;
    return b.s ? b.s : strdup("");
}
static char *jsonRawField(const char *line, const char *key) {
    char pat[96];
    const char *p, *s;
    size_t cap;
    char *out;
    if (!line || !key) return NULL;
    snprintf(pat, sizeof pat, "\"%s\":", key);
    p = strstr(line, pat);
    if (!p) return NULL;
    p += strlen(pat);
    while (*p == ' ' || *p == '\t') p++;
    s = p;
    cap = 64;
    out = malloc(cap);
    if (!out) return NULL;
    if (*p == '"' || *p == '[' || *p == '{') {
        char close = *p == '"' ? '"' : *p == '[' ? ']' : '}';
        int depth = 0, inStr = 0;
        while (*p) {
            char ch = *p++;
            if (inStr) {
                if (ch == '\\' && *p) { p++; }
                else if (ch == '"') inStr = 0;
            } else if (ch == '"' && close != '"') {
                inStr = 1;
            } else if (close == '"' && ch == '"') {
                break;
            } else if (ch == '[' || ch == '{') {
                depth++;
            } else if (ch == ']' || ch == '}') {
                depth--;
                if (depth == 0) break;
            }
        }
    } else {
        while (*p && *p != ',' && *p != '}') p++;
    }
    {
        size_t n = (size_t)(p - s);
        if (n + 1 > cap) { cap = n + 1; out = realloc(out, cap); }
        if (out) { memcpy(out, s, n); out[n] = 0; }
    }
    return out;
}
static int jsonIntField(const char *line, const char *key, int def) {
    char pat[96];
    const char *p;
    if (!line || !key) return def;
    snprintf(pat, sizeof pat, "\"%s\":", key);
    p = strstr(line, pat);
    if (!p) return def;
    p += strlen(pat);
    while (*p == ' ' || *p == '\t') p++;
    return (int)strtol(p, NULL, 10);
}
static double jsonNumField(const char *line, const char *key, double def) {
    char pat[96];
    const char *p;
    if (!line || !key) return def;
    snprintf(pat, sizeof pat, "\"%s\":", key);
    p = strstr(line, pat);
    if (!p) return def;
    p += strlen(pat);
    while (*p == ' ' || *p == '\t') p++;
    return (p[0] == 't' || p[0] == 'f') ? def : strtod(p, NULL);
}
static int jsonBoolField(const char *line, const char *key, int def) {
    char pat[96];
    const char *p;
    if (!line || !key) return def;
    snprintf(pat, sizeof pat, "\"%s\":", key);
    p = strstr(line, pat);
    if (!p) return def;
    p += strlen(pat);
    while (*p == ' ' || *p == '\t') p++;
    if (strncmp(p, "true", 4) == 0) return 1;
    if (strncmp(p, "false", 5) == 0) return 0;
    return def;
}

static const char *kNodeDriver =
"const fs=require('fs'),vm=require('vm');\n"
"let timers=[],tid=0;\n"
"function st(fn,ms,...a){const id=++tid;timers.push({id,fn,a,ms:Number(ms)||0,live:true});return id;}\n"
"function ct(id){for(const t of timers)if(t.id===id)t.live=false;}\n"
"let ctx;\n"
"function drain(){let g=0;while(timers.length&&g++<1000){timers.sort((a,b)=>a.ms-b.ms);const t=timers.shift();if(!t||!t.live)continue;try{t.fn(...t.a);}catch(e){}try{vm.runInContext('void 0',ctx);}catch(e){}}}\n"
"ctx=vm.createContext({console:console,setTimeout:st,clearTimeout:ct,setInterval:st,clearInterval:ct}, {microtaskMode:'afterEvaluate'});\n"
"vm.runInContext('globalThis.window = globalThis;', ctx);\n"
"let buf=Buffer.alloc(0), hand=new Map(), nh=0, cbSeq=0;\n"
"hand.set(0, vm.runInContext('globalThis', ctx));\n"
"function readLine(){\n"
"  for(;;){\n"
"    const i=buf.indexOf(10);\n"
"    if(i>=0){const l=buf.slice(0,i).toString('utf8'); buf=buf.slice(i+1); return l;}\n"
"    const b=Buffer.alloc(65536); let n=0;\n"
"    try{n=fs.readSync(0,b,0,b.length,null);}catch(e){if(e.code==='EAGAIN')continue; return null;}\n"
"    if(n===0) return null; buf=Buffer.concat([buf,b.slice(0,n)]);\n"
"  }\n"
"}\n"
"function writeLine(s){ fs.writeSync(1, s+'\\n'); }\n"
"function pack(r){\n"
"  if(r===undefined) return {ok:true,type:'undef',text:'undefined'};\n"
"  if(r===null) return {ok:true,type:'null',text:'null'};\n"
"  const t=typeof r;\n"
"  if(t==='string') return {ok:true,type:'str',val:r,text:r};\n"
"  if(t==='number'||t==='bigint') return {ok:true,type:'num',val:Number.isFinite(Number(r))?Number(r):null,text:String(r)};\n"
"  if(t==='boolean') return {ok:true,type:'bool',val:r,text:String(r)};\n"
"  const id=++nh; hand.set(id,r);\n"
"  return {ok:true,type:Array.isArray(r)?'arr':(typeof r==='function'?'fn':'obj'),hid:id,text:String(r)};\n"
"}\n"
"function ev(code){\n"
"  try{ const r=vm.runInContext(code, ctx, {filename:'v8'}); drain(); return pack(r); }\n"
"  catch(e){ return {ok:false,error:String((e&&e.stack)||e)}; }\n"
"}\n"
"function makeCb(name){\n"
"  return function(...args){\n"
"    const id=++cbSeq;\n"
"    writeLine(JSON.stringify({cb:id,name:name,args:args}));\n"
"    const l=readLine(); if(!l) return undefined;\n"
"    try{ const o=JSON.parse(l); if(o&&o.void) return undefined; return o&&o.ret!==undefined?o.ret:undefined; }catch(e){ return undefined; }\n"
"  };\n"
"}\n"
"for(;;){\n"
"  const line=readLine(); if(line===null) break; if(!line.trim()) continue;\n"
"  let req; try{ req=JSON.parse(line); }catch(e){ continue; }\n"
"  if(req.op==='eval'){ writeLine(JSON.stringify(ev(req.code))); }\n"
"  else if(req.op==='evalfn'){\n"
"    try{ const r=vm.runInContext('(function(){ return globalThis['+JSON.stringify(req.name)+'].apply(undefined, '+JSON.stringify(req.args||[])+'); })()', ctx, {filename:'fn'}); drain();\n"
"      writeLine(JSON.stringify(pack(r)));\n"
"    }catch(e){ writeLine(JSON.stringify({ok:false,error:String((e&&e.stack)||e)})); }\n"
"  }\n"
"  else if(req.op==='register'){\n"
"    try{ ctx[req.name]=makeCb(req.name); writeLine('{\"ok\":true}'); }\n"
"    catch(e){ writeLine(JSON.stringify({ok:false,error:String(e)})); }\n"
"  }\n"
"  else if(req.op==='getprop'){\n"
"    try{ const o=hand.get(req.hid); const v=o[req.name]; writeLine(JSON.stringify(pack(v))); }\n"
"    catch(e){ writeLine(JSON.stringify({ok:false,error:String(e)})); }\n"
"  }\n"
"  else if(req.op==='setprop'){\n"
"    try{ const o=hand.get(req.hid); o[req.name]=req.undef?undefined:req.val; writeLine('{\"ok\":true}'); }\n"
"    catch(e){ writeLine(JSON.stringify({ok:false,error:String(e)})); }\n"
"  }\n"
"  else if(req.op==='getindex'){\n"
"    try{ const o=hand.get(req.hid); const v=o[req.idx]; writeLine(JSON.stringify(pack(v))); }\n"
"    catch(e){ writeLine(JSON.stringify({ok:false,error:String(e)})); }\n"
"  }\n"
"  else if(req.op==='keys'){\n"
"    try{ const o=hand.get(req.hid); writeLine(JSON.stringify(pack(Object.keys(o)))); }\n"
"    catch(e){ writeLine(JSON.stringify({ok:false,error:String(e)})); }\n"
"  }\n"
"  else { writeLine('{\"ok\":false,\"error\":\"unknown op\"}'); }\n"
"}\n";

typedef struct { int id; char *name; ApakJObject *obj; } V8Cb;
typedef struct {
    pid_t pid;
    FILE *to, *from;
    pthread_mutex_t mu;
    V8Cb *cbs;
    int ncbs, capcbs;
    int dead;
    ApakJObject *rootObj;
} V8Rt;
typedef struct { V8Rt *rt; int hid; char *raw; int ownsRt; } V8Obj;
typedef struct { V8Rt *rt; } V8Lock;
typedef struct { int ok; char *type, *val, *text, *err; double num; int b, hid; } V8Res;

static V8Obj *v8Pay(ApakJObject *o) { return o ? (V8Obj *)apak_jniPayload(o) : NULL; }
static V8Rt *v8RtOf(ApakJObject *o) { V8Obj *p = v8Pay(o); return p ? p->rt : NULL; }
static pthread_mutex_t g_v8ListMu = PTHREAD_MUTEX_INITIALIZER;
static V8Rt **g_v8List;
static int g_v8ListN, g_v8ListCap;
static void v8ListAdd(V8Rt *rt) {
    pthread_mutex_lock(&g_v8ListMu);
    if (g_v8ListN == g_v8ListCap) {
        int nc = g_v8ListCap ? g_v8ListCap * 2 : 8;
        V8Rt **nv = realloc(g_v8List, (size_t)nc * sizeof *nv);
        if (!nv) { pthread_mutex_unlock(&g_v8ListMu); return; }
        g_v8List = nv; g_v8ListCap = nc;
    }
    g_v8List[g_v8ListN++] = rt;
    pthread_mutex_unlock(&g_v8ListMu);
}
static void v8ListRemove(V8Rt *rt) {
    pthread_mutex_lock(&g_v8ListMu);
    for (int i = 0; i < g_v8ListN; i++)
        if (g_v8List[i] == rt) { g_v8List[i] = g_v8List[--g_v8ListN]; break; }
    pthread_mutex_unlock(&g_v8ListMu);
}
static void v8AtExit(void) {
    pthread_mutex_lock(&g_v8ListMu);
    for (int i = 0; i < g_v8ListN; i++) {
        V8Rt *rt = g_v8List[i];
        if (!rt || rt->dead) continue;
        rt->dead = 1;
#if PV_POSIX
        if (rt->pid > 0) kill(rt->pid, SIGKILL);
#endif
    }
    pthread_mutex_unlock(&g_v8ListMu);
}
static pthread_once_t g_v8AtexitOnce = PTHREAD_ONCE_INIT;
static void v8AtExitInit(void) { atexit(v8AtExit); }
static void v8Shutdown(V8Rt *rt) {
    if (!rt) return;
    v8ListRemove(rt);
    if (rt->dead) return;
    rt->dead = 1;
#if PV_POSIX
    if (rt->to) { fclose(rt->to); rt->to = NULL; }
    if (rt->from) { fclose(rt->from); rt->from = NULL; }
    if (rt->pid > 0) {
        int st;
        for (int i = 0; i < 20; i++) {
            if (waitpid(rt->pid, &st, WNOHANG) == rt->pid) { rt->pid = -1; return; }
            struct timespec ts = { 0, 5000000 };
            nanosleep(&ts, NULL);
        }
        kill(rt->pid, SIGKILL);
        while (waitpid(rt->pid, &st, 0) < 0 && errno == EINTR) {}
        rt->pid = -1;
    }
#endif
}
static void v8OwnedFree(void *p) {
    V8Obj *ob = (V8Obj *)p;
    if (!ob) return;
    if (ob->ownsRt && ob->rt) {
        v8Shutdown(ob->rt);
        for (int i = 0; i < ob->rt->ncbs; i++) { free(ob->rt->cbs[i].name); if (ob->rt->cbs[i].obj) apak_jniRelease(ob->rt->cbs[i].obj); }
        free(ob->rt->cbs);
        pthread_mutex_destroy(&ob->rt->mu);
        free(ob->rt);
    }
    free(ob->raw);
    free(ob);
}
static void v8ObjFree(void *p) {
    V8Obj *ob = (V8Obj *)p;
    if (!ob) return;
    if (ob->ownsRt) { v8OwnedFree(p); return; }
    free(ob->raw);
    free(ob);
}
static ApakJObject *v8NewObj(const char *cls, V8Rt *rt, int hid, const char *raw) {
    ApakJObject *o = apak_jniNewInstance(cls);
    V8Obj *ob;
    if (!o) return NULL;
    ob = calloc(1, sizeof *ob);
    if (!ob) return NULL;
    ob->rt = rt;
    ob->hid = hid;
    ob->raw = raw ? strdup(raw) : NULL;
    apak_jniSetPayload(o, ob, v8ObjFree);
    return o;
}
#if PV_POSIX
static pid_t v8TrySpawn(V8Rt *rt, const char *exe, int *errOut) {
    int inp[2], outp[2], ep[2];
    pid_t pid;
    int errcode = 0;
    if (pipe(inp) || pipe(outp) || pipe(ep)) return -1;
    fcntl(ep[1], F_SETFD, FD_CLOEXEC);
    pid = fork();
    if (pid < 0) { close(inp[0]); close(inp[1]); close(outp[0]); close(outp[1]); close(ep[0]); close(ep[1]); return -1; }
    if (pid == 0) {
        dup2(inp[0], 0); dup2(outp[1], 1);
        close(inp[0]); close(inp[1]); close(outp[0]); close(outp[1]); close(ep[0]);
        /* A Windows node.exe started from a WSL /mnt/<drive> path sees the
         * working directory as a UNC share and fails its own package lookup
         * before running -e. Move to the drive's mount root, which Windows
         * node opens by a normal drive path. */
        if (strncmp(exe, "/mnt/", 5) == 0) {
            char root[16];
            const char *slash = strchr(exe + 5, '/');
            size_t n = slash ? (size_t)(slash - exe) : strlen(exe);
            if (n >= sizeof root) n = sizeof root - 1;
            memcpy(root, exe, n);
            root[n] = 0;
            if (chdir(root) != 0) { /* keep the inherited directory */ }
        }
        if (strchr(exe, '/')) execl(exe, exe, "-e", kNodeDriver, (char *)NULL);
        else execlp(exe, exe, "-e", kNodeDriver, (char *)NULL);
        { int e = errno; (void)!write(ep[1], &e, sizeof e); }
        _exit(127);
    }
    close(inp[0]); close(outp[1]); close(ep[1]);
    fcntl(inp[1], F_SETFD, FD_CLOEXEC);
    fcntl(outp[0], F_SETFD, FD_CLOEXEC);
    {
        ssize_t nr = read(ep[0], &errcode, sizeof errcode);
        close(ep[0]);
        if (nr == (ssize_t)sizeof errcode && errcode != 0) {
            int st;
            close(inp[1]); close(outp[0]);
            while (waitpid(pid, &st, 0) < 0 && errno == EINTR) {}
            if (errOut) *errOut = errcode;
            return -1;
        }
    }
    rt->to = fdopen(inp[1], "w");
    rt->from = fdopen(outp[0], "r");
    if (!rt->to || !rt->from) {
        if (rt->to) fclose(rt->to); else close(inp[1]);
        if (rt->from) fclose(rt->from); else close(outp[0]);
        kill(pid, SIGKILL);
        while (waitpid(pid, NULL, 0) < 0 && errno == EINTR) {}
        rt->to = rt->from = NULL;
        return -1;
    }
    return pid;
}
static int v8Start(V8Rt *rt) {
    const char *cands[8];
    int n = 0, err = 0;
    const char *env = getenv("ANDROIDRT_NODE");
    if (env && *env) cands[n++] = env;
    cands[n++] = "/mnt/c/Program Files/nodejs/node.exe";
    cands[n++] = "/c/Program Files/nodejs/node.exe";
    cands[n++] = "node";
    cands[n++] = "nodejs";
    for (int i = 0; i < n; i++) {
        rt->pid = v8TrySpawn(rt, cands[i], &err);
        if (rt->pid > 0) return 0;
    }
    rt->dead = 1;
    return -1;
}
#else
static int v8Start(V8Rt *rt) { (void)rt; return -1; }
#endif

static int v8CallRaw(V8Rt *rt, const char *req, char **out);
static void v8ArgJson(Sb *b, ApakJObject *o);
static void v8HandleCb(V8Rt *rt, const char *line) {
    int id = jsonIntField(line, "cb", 0);
    char *name = jsonStrField(line, "name");
    char *args = jsonRawField(line, "args");
    ApakJObject *cb = NULL;
    for (int i = 0; i < rt->ncbs; i++)
        if (name && rt->cbs[i].name && strcmp(rt->cbs[i].name, name) == 0) { cb = rt->cbs[i].obj; break; }
    {
        int retVoid = 1;
        Sb rb;
        sbInit(&rb);
        sbAdd(&rb, "null");
        if (cb) {
            ApakJObject *recv = v8NewObj("com/eclipsesource/v8/V8Object", rt, 0, NULL);
            ApakJObject *arr = v8NewObj("com/eclipsesource/v8/V8Array", rt, -1, args ? args : "[]");
            ApakJValue a[2], r;
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            a[0].l = recv;
            a[1].l = arr;
            if (apak_jniCallMethod(apak_jniMainEnv(), cb, "invoke",
                                   "(Lcom/eclipsesource/v8/V8Object;Lcom/eclipsesource/v8/V8Array;)V", a, &r) == 0) {
                retVoid = 1;
            } else if (apak_jniCallMethod(apak_jniMainEnv(), cb, "invoke",
                                          "(Lcom/eclipsesource/v8/V8Object;Lcom/eclipsesource/v8/V8Array;)Ljava/lang/Object;", a, &r) == 0) {
                retVoid = 0;
                rb.n = 0;
                if (rb.s) rb.s[0] = 0;
                v8ArgJson(&rb, (ApakJObject *)r.l);
            }
        }
        if (rt->to) {
            fprintf(rt->to, "{\"cb\":%d", id);
            if (retVoid) fprintf(rt->to, ",\"void\":true");
            else fprintf(rt->to, ",\"ret\":%s", rb.s ? rb.s : "null");
            fprintf(rt->to, "}\n");
            fflush(rt->to);
        }
        free(rb.s);
    }
    free(name);
    free(args);
}
static int v8CallRaw(V8Rt *rt, const char *req, char **out) {
    char *line = NULL;
    size_t cap = 0;
    ssize_t n;
    if (!rt || rt->dead || !rt->to || !rt->from) return -1;
    pthread_mutex_lock(&rt->mu);
    fputs(req, rt->to);
    fputc('\n', rt->to);
    fflush(rt->to);
    for (;;) {
        line = NULL;
        cap = 0;
#if defined(_WIN32)
        { /* the V8 bridge's pipe reader: a getline for hosts without one */
            size_t used = 0;
            int ch;
            while ((ch = fgetc(rt->from)) != EOF) {
                char *grown;
                if (used + 2 > cap) {
                    grown = (char *)realloc(line, cap = cap ? cap * 2 : 128);
                    if (!grown) break;
                    line = grown;
                }
                if (ch == '\n') break;
                line[used++] = (char)ch;
            }
            if (line) line[used] = 0;
            n = line ? (ssize_t)used : -1;
        }
#else
        n = getline(&line, &cap, rt->from);
#endif
        if (n <= 0) {
            free(line);
            pthread_mutex_unlock(&rt->mu);
            return -1;
        }
        while (n > 0 && (line[n - 1] == '\n' || line[n - 1] == '\r')) line[--n] = 0;
        if (strncmp(line, "{\"cb\":", 6) == 0) {
            v8HandleCb(rt, line);
            free(line);
            continue;
        }
        *out = line;
        pthread_mutex_unlock(&rt->mu);
        return 0;
    }
}
static int v8Call(V8Rt *rt, const char *req, V8Res *res) {
    char *line = NULL;
    memset(res, 0, sizeof *res);
    if (v8CallRaw(rt, req, &line) != 0) {
        res->err = strdup("V8 engine unavailable (node not found)");
        return -1;
    }
    res->ok = jsonBoolField(line, "ok", 0);
    res->type = jsonStrField(line, "type");
    res->text = jsonStrField(line, "text");
    res->val = jsonStrField(line, "val");
    res->err = jsonStrField(line, "error");
    if (getenv("ANDROIDRT_V8_DEBUG")) {
        char rq[240];
        size_t i;
        snprintf(rq, sizeof rq, "%s", req ? req : "");
        for (i = 0; rq[i]; i++) if (rq[i] == '\n' || rq[i] == '\r') rq[i] = ' ';
        fprintf(stderr, "[v8dbg] ok=%d req=%.200s -> err=%.300s text=%.120s\n", res->ok, rq,
                res->err ? res->err : "", res->text ? res->text : "");
    }
    res->hid = jsonIntField(line, "hid", 0);
    res->num = jsonNumField(line, "val", 0);
    res->b = jsonBoolField(line, "val", 0);
    free(line);
    return res->ok ? 0 : -1;
}
static void v8ResFree(V8Res *r) {
    free(r->type); free(r->val); free(r->text); free(r->err);
    memset(r, 0, sizeof *r);
}
static char *v8FullReq(const char *op, const char *key, const char *val) {
    Sb b;
    sbInit(&b);
    sbAdd(&b, "{\"op\":"); sbAddQ(&b, op);
    if (key) { sbAdd(&b, ","); sbAddQ(&b, key); sbAdd(&b, ":"); sbAddQ(&b, val ? val : ""); }
    sbAdd(&b, "}");
    return b.s;
}
static int v8Eval(V8Rt *rt, const char *code, V8Res *r) {
    Sb b;
    sbInit(&b);
    sbAdd(&b, "{\"op\":\"eval\",\"code\":"); sbAddQ(&b, code ? code : ""); sbAdd(&b, "}");
    int rc = v8Call(rt, b.s ? b.s : "{}", r);
    free(b.s);
    return rc;
}
static int v8EvalFn(V8Rt *rt, const char *name, const char *argsJson, V8Res *r) {
    Sb b;
    sbInit(&b);
    sbAdd(&b, "{\"op\":\"evalfn\",\"name\":"); sbAddQ(&b, name ? name : "");
    sbAdd(&b, ",\"args\":"); sbAdd(&b, argsJson ? argsJson : "[]"); sbAdd(&b, "}");
    int rc = v8Call(rt, b.s ? b.s : "{}", r);
    free(b.s);
    return rc;
}
static int v8PropReq(V8Rt *rt, const char *op, int hid, const char *key, double idx, int undef, const char *valJson, V8Res *r) {
    Sb b;
    char num[64];
    sbInit(&b);
    sbAdd(&b, "{\"op\":"); sbAddQ(&b, op);
    sbAdd(&b, ",\"hid\":"); snprintf(num, sizeof num, "%d", hid); sbAdd(&b, num);
    if (key) { sbAdd(&b, ",\"name\":"); sbAddQ(&b, key); }
    if (idx >= 0) { sbAdd(&b, ",\"idx\":"); snprintf(num, sizeof num, "%.0f", idx); sbAdd(&b, num); }
    if (undef) sbAdd(&b, ",\"undef\":true");
    else if (valJson) { sbAdd(&b, ",\"val\":"); sbAdd(&b, valJson); }
    sbAdd(&b, "}");
    int rc = v8Call(rt, b.s ? b.s : "{}", r);
    free(b.s);
    return rc;
}
static ApakJObject *v8Box(V8Rt *rt, V8Res *r) {
    ApakJValue a, ret;
    memset(&a, 0, sizeof a);
    memset(&ret, 0, sizeof ret);
    if (!r || !r->type) return NULL;
    if (strcmp(r->type, "str") == 0) return apak_jniNewString(r->val ? r->val : "");
    if (strcmp(r->type, "num") == 0) {
        if (r->num == (double)(long long)r->num) {
            a.i = (int32_t)r->num;
            if (apak_jniCallStaticMethod(apak_jniMainEnv(), "java/lang/Integer", "valueOf",
                                         "(I)Ljava/lang/Integer;", &a, &ret) == 0) return (ApakJObject *)ret.l;
        }
        a.d = r->num;
        if (apak_jniCallStaticMethod(apak_jniMainEnv(), "java/lang/Double", "valueOf",
                                     "(D)Ljava/lang/Double;", &a, &ret) == 0) return (ApakJObject *)ret.l;
        return NULL;
    }
    if (strcmp(r->type, "bool") == 0) {
        a.z = r->b;
        if (apak_jniCallStaticMethod(apak_jniMainEnv(), "java/lang/Boolean", "valueOf",
                                     "(Z)Ljava/lang/Boolean;", &a, &ret) == 0) return (ApakJObject *)ret.l;
        return NULL;
    }
    if (strcmp(r->type, "obj") == 0 || strcmp(r->type, "arr") == 0)
        return v8NewObj(strcmp(r->type, "arr") == 0 ? "com/eclipsesource/v8/V8Array" : "com/eclipsesource/v8/V8Object",
                        rt, r->hid, NULL);
    return NULL;
}
static int v8TypeCode(V8Rt *rt, const char *type) {
    (void)rt;
    if (!type) return 0;
    if (strcmp(type, "null") == 0) return 1;
    if (strcmp(type, "bool") == 0) return 2;
    if (strcmp(type, "num") == 0) return 3;
    if (strcmp(type, "str") == 0) return 5;
    if (strcmp(type, "arr") == 0) return 6;
    if (strcmp(type, "obj") == 0) return 8;
    if (strcmp(type, "fn") == 0) return 9;
    if (strcmp(type, "undef") == 0) return 99;
    return 0;
}
static void v8ThrowErr(ApakJCall *c, V8Res *r, const char *fallback) {
    apak_jniThrow(c->env, "com/eclipsesource/v8/V8ScriptExecutionException",
                  (r && r->err && r->err[0]) ? r->err : fallback);
}
static void v8ArgJson(Sb *b, ApakJObject *o) {
    const char *cn;
    if (!o) { sbAdd(b, "null"); return; }
    if (apak_jniStringUtf(o)) { sbAddQ(b, apak_jniStringUtf(o)); return; }
    cn = apak_jniObjectClassName(o);
    if (!cn) { sbAdd(b, "null"); return; }
    if (strcmp(cn, "java/lang/Boolean") == 0) {
        ApakJValue v; memset(&v, 0, sizeof v); apak_jniFieldGet(o, "value", &v);
        sbAdd(b, v.i ? "true" : "false");
    } else if (strcmp(cn, "java/lang/Double") == 0 || strcmp(cn, "java/lang/Float") == 0) {
        ApakJValue v; char t[64]; memset(&v, 0, sizeof v); apak_jniFieldGet(o, "value", &v);
        snprintf(t, sizeof t, "%.17g", strcmp(cn, "java/lang/Float") == 0 ? (double)v.f : v.d);
        sbAdd(b, t);
    } else if (strcmp(cn, "java/lang/Integer") == 0 || strcmp(cn, "java/lang/Long") == 0 ||
               strcmp(cn, "java/lang/Short") == 0 || strcmp(cn, "java/lang/Byte") == 0) {
        ApakJValue v; char t[64]; memset(&v, 0, sizeof v); apak_jniFieldGet(o, "value", &v);
        if (strcmp(cn, "java/lang/Long") == 0) snprintf(t, sizeof t, "%lld", (long long)v.j);
        else snprintf(t, sizeof t, "%d", v.i);
        sbAdd(b, t);
    } else if (strcmp(cn, "com/eclipsesource/v8/V8Object") == 0 ||
               strcmp(cn, "com/eclipsesource/v8/V8Array") == 0) {
        V8Obj *vo = v8Pay(o);
        if (vo && vo->raw) sbAdd(b, vo->raw); else sbAdd(b, "null");
    } else sbAdd(b, "null");
}
static ApakJObject *v8NewRuntimeObj(void) {
    V8Rt *rt = calloc(1, sizeof *rt);
    V8Obj *ob;
    ApakJObject *o;
    pthread_mutexattr_t ma;
    if (!rt) return NULL;
    pthread_mutexattr_init(&ma);
    pthread_mutexattr_settype(&ma, PTHREAD_MUTEX_RECURSIVE);
    pthread_mutex_init(&rt->mu, &ma);
    pthread_mutexattr_destroy(&ma);
    rt->pid = -1;
    pthread_once(&g_v8AtexitOnce, v8AtExitInit);
    v8Start(rt);
    v8ListAdd(rt);
    ob = calloc(1, sizeof *ob);
    if (!ob) { free(rt); return NULL; }
    ob->rt = rt;
    ob->hid = 0;
    ob->ownsRt = 1;
    o = apak_jniNewInstance("com/eclipsesource/v8/V8");
    if (!o) { free(ob); free(rt); return NULL; }
    rt->rootObj = o;
    apak_jniSetPayload(o, ob, v8ObjFree);
    return o;
}
IMPL(v8_init) { (void)c; }
IMPL(pv_self) { RETO(c->self); }
IMPL(pv_false) { RETZ(0); }
IMPL(pv_null) { (void)c; RETO(NULL); }
IMPL(v8arr_init_v8) {
    V8Rt *rt = v8RtOf(ARG(0));
    V8Obj *ob;
    if (!c->self || !rt) return;
    ob = calloc(1, sizeof *ob);
    if (!ob) return;
    ob->rt = rt; ob->hid = -2; ob->raw = strdup("[]");
    apak_jniSetPayload(c->self, ob, v8ObjFree);
}
IMPL(v8obj_init_v8) {
    V8Rt *rt = v8RtOf(ARG(0));
    V8Obj *ob;
    if (!c->self || !rt) return;
    ob = calloc(1, sizeof *ob);
    if (!ob) return;
    ob->rt = rt; ob->hid = -2; ob->raw = strdup("{}");
    apak_jniSetPayload(c->self, ob, v8ObjFree);
}
IMPL(v8_release0) { V8Rt *rt = v8RtOf(c->self); if (rt) v8Shutdown(rt); }
IMPL(v8_isLoaded) { RETZ(1); }
IMPL(v8_activeRuntimes) { RETI(1); }
IMPL(v8_buildId) { RETJ(0); }
IMPL(v8_scm) { RETS(""); }
IMPL(v8_nodeCompat) { RETZ(0); }
IMPL(v8_getUndefined) {
    ApakJObject *o = apak_jniNewInstance("com/eclipsesource/v8/V8Value");
    if (o) { V8Obj *ob = calloc(1, sizeof *ob); if (ob) { ob->hid = -1; apak_jniSetPayload(o, ob, v8ObjFree); } }
    RETO(o);
}
static void v8RawPush(V8Obj *p, const char *valJson) {
    if (!p) return;
    if (!p->raw) p->raw = strdup("[]");
    {
        size_t n = strlen(p->raw), at = n;
        size_t vlen = strlen(valJson ? valJson : "null");
        char *nb;
        while (at > 0 && p->raw[at - 1] != ']') at--;
        if (at == 0) { free(p->raw); p->raw = strdup("[]"); n = 2; at = 2; }
        nb = malloc(n + vlen + vlen + 8);
        if (!nb) return;
        memcpy(nb, p->raw, at - 1);
        if (at - 1 > 1) { nb[at - 1] = ','; at++; }
        memcpy(nb + at - 1, valJson ? valJson : "null", vlen);
        nb[at - 1 + vlen] = ']';
        nb[at + vlen] = 0;
        free(p->raw);
        p->raw = nb;
    }
}
IMPL(v8arr_push_str) { V8Obj *p = v8Pay(c->self); Sb b; sbInit(&b); sbAddQ(&b, ARGS(0) ? ARGS(0) : ""); v8RawPush(p, b.s); free(b.s); RETO(c->self); }
IMPL(v8arr_push_int) { char t[64]; snprintf(t, sizeof t, "%d", c->args[0].i); v8RawPush(v8Pay(c->self), t); RETO(c->self); }
IMPL(v8arr_push_double) { char t[64]; snprintf(t, sizeof t, "%.17g", c->args[0].d); v8RawPush(v8Pay(c->self), t); RETO(c->self); }
IMPL(v8arr_push_bool) { v8RawPush(v8Pay(c->self), c->args[0].z ? "true" : "false"); RETO(c->self); }
IMPL(v8arr_push_null) { v8RawPush(v8Pay(c->self), "null"); RETO(c->self); }
IMPL(v8arr_push_undef) { (void)c; RETO(c->self); }
IMPL(v8arr_push_obj) { ApakJObject *o = ARG(0); V8Obj *vo = v8Pay(o); Sb b; const char *s = o ? apak_jniStringUtf(o) : NULL; if (s) { sbInit(&b); sbAddQ(&b, s); v8RawPush(v8Pay(c->self), b.s); free(b.s); } else v8RawPush(v8Pay(c->self), vo && vo->raw ? vo->raw : "null"); RETO(c->self); }
IMPL(v8_createRuntime) { RETO(v8NewRuntimeObj()); }
IMPL(v8_createRuntime_flags) { (void)ARG(0); RETO(v8NewRuntimeObj()); }
IMPL(v8_createRuntime2) { (void)ARG(0); (void)ARG(1); RETO(v8NewRuntimeObj()); }
IMPL(v8_checkScript) { (void)c; }
IMPL(v8_getLocker) {
    V8Rt *rt = v8RtOf(c->self);
    ApakJObject *l = apak_jniNewInstance("com/eclipsesource/v8/V8Locker");
    V8Lock *lk;
    if (!l) return;
    lk = calloc(1, sizeof *lk);
    if (!lk) return;
    lk->rt = rt;
    apak_jniSetPayload(l, lk, free);
    RETO(l);
}
IMPL(v8lock_acquire) { (void)c; }
IMPL(v8lock_release) { (void)c; }
IMPL(v8lock_tryAcquire) { RETZ(1); }
IMPL(v8lock_hasLock) { RETZ(1); }
IMPL(v8lock_checkThread) { (void)c; }
IMPL(v8lock_getThread) { (void)c; RETO(NULL); }
IMPL(v8_release) {
    V8Rt *rt = v8RtOf(c->self);
    if (rt) v8Shutdown(rt);
}
IMPL(v8_checkLoaded) { (void)c; }
IMPL(v8_load) { (void)c; }
IMPL(v8_executeStringScript) {
    V8Rt *rt = v8RtOf(c->self);
    V8Res r;
    const char *code = ARGS(0);
    if (v8Eval(rt, code ? code : "", &r) != 0) { v8ThrowErr(c, &r, "V8 script error"); v8ResFree(&r); return; }
    if (r.type && strcmp(r.type, "str") == 0) RETS(r.val ? r.val : "");
    else RETS(r.text ? r.text : (r.type && strcmp(r.type, "undef") == 0 ? "undefined" : r.val ? r.val : ""));
    v8ResFree(&r);
}
IMPL(v8_executeVoidScript) {
    V8Rt *rt = v8RtOf(c->self);
    V8Res r;
    const char *code = ARGS(0);
    if (v8Eval(rt, code ? code : "", &r) != 0) { v8ThrowErr(c, &r, "V8 script error"); v8ResFree(&r); return; }
    v8ResFree(&r);
}
IMPL(v8_executeJSFunction_str) {
    V8Rt *rt = v8RtOf(c->self);
    V8Res r;
    const char *name = ARGS(0);
    if (v8EvalFn(rt, name ? name : "", "[]", &r) != 0) { v8ThrowErr(c, &r, "V8 function error"); v8ResFree(&r); return; }
    RETO(v8Box(rt, &r));
    v8ResFree(&r);
}
IMPL(v8_executeJSFunction_args) {
    V8Rt *rt = v8RtOf(c->self);
    V8Res r;
    Sb b;
    const char *name = ARGS(0);
    ApakJObject *arr = ARG(1);
    int n = arr ? apak_jniArrayCount(arr) : 0;
    sbInit(&b);
    sbAdd(&b, "[");
    for (int i = 0; i < n; i++) {
        if (i) sbAdd(&b, ",");
        v8ArgJson(&b, apak_jniArrayGet(arr, i));
    }
    sbAdd(&b, "]");
    if (v8EvalFn(rt, name ? name : "", b.s ? b.s : "[]", &r) != 0) {
        v8ThrowErr(c, &r, "V8 function error");
        free(b.s); v8ResFree(&r); return;
    }
    RETO(v8Box(rt, &r));
    free(b.s); v8ResFree(&r);
}
static void v8Register(ApakJCall *c, ApakJObject *cb, const char *name) {
    V8Rt *rt = v8RtOf(c->self);
    if (!rt || !name) return;
    for (int i = 0; i < rt->ncbs; i++) {
        if (rt->cbs[i].name && strcmp(rt->cbs[i].name, name) == 0) {
            apak_jniRelease(rt->cbs[i].obj);
            rt->cbs[i].obj = apak_jniRetain(cb);
            return;
        }
    }
    if (rt->ncbs == rt->capcbs) {
        int nc = rt->capcbs ? rt->capcbs * 2 : 8;
        V8Cb *g = realloc(rt->cbs, (size_t)nc * sizeof *g);
        if (!g) return;
        rt->cbs = g; rt->capcbs = nc;
    }
    rt->cbs[rt->ncbs].name = strdup(name);
    rt->cbs[rt->ncbs].obj = apak_jniRetain(cb);
    rt->ncbs++;
    {
        char *req = v8FullReq("register", "name", name);
        V8Res r;
        if (req && v8Call(rt, req, &r) == 0) v8ResFree(&r);
        free(req);
    }
    RETO(c->self);
}
IMPL(v8_registerVoid) { v8Register(c, ARG(0), ARGS(1)); }
IMPL(v8_registerCb) { v8Register(c, ARG(0), ARGS(1)); }
IMPL(v8obj_registerVoid) { v8Register(c, ARG(0), ARGS(1)); }
IMPL(v8obj_registerCb) { v8Register(c, ARG(0), ARGS(1)); }
static int v8GetProp(ApakJObject *self, const char *key, V8Res *r) {
    V8Obj *p = v8Pay(self);
    memset(r, 0, sizeof *r);
    if (!p || !p->rt) { r->err = strdup("object released"); return -1; }
    return v8PropReq(p->rt, "getprop", p->hid, key ? key : "", -1, 0, NULL, r);
}
static int v8GetIndex(ApakJObject *self, int idx, V8Res *r) {
    V8Obj *p = v8Pay(self);
    memset(r, 0, sizeof *r);
    if (!p || !p->rt) { r->err = strdup("object released"); return -1; }
    return v8PropReq(p->rt, "getindex", p->hid, NULL, (double)idx, 0, NULL, r);
}
static int v8SetProp(ApakJObject *self, const char *key, const char *valJson, int undef, V8Res *r) {
    V8Obj *p = v8Pay(self);
    memset(r, 0, sizeof *r);
    if (!p || !p->rt) { r->err = strdup("object released"); return -1; }
    return v8PropReq(p->rt, "setprop", p->hid, key ? key : "", -1, undef, valJson, r);
}
static char *v8RawElem(const char *raw, int idx) {
    const char *p = raw ? raw : "[]";
    int cur = 0, inStr = 0, depth = 0;
    while (*p == ' ' || *p == '\t') p++;
    if (*p == '[') p++;
    for (;;) {
        const char *s, *e;
        while (*p == ' ' || *p == '\t') p++;
        if (*p == 0 || *p == ']') return NULL;
        s = p;
        inStr = 0; depth = 0;
        while (*p) {
            char ch = *p;
            if (inStr) {
                if (ch == '\\' && p[1]) p++;
                else if (ch == '"') inStr = 0;
            } else if (ch == '"') inStr = 1;
            else if (ch == '[' || ch == '{') depth++;
            else if (ch == ']' || ch == '}') {
                if (depth == 0) break;
                depth--;
            } else if (ch == ',' && depth == 0) break;
            p++;
        }
        e = p;
        if (cur == idx) {
            while (e > s && (e[-1] == ' ' || e[-1] == '\t')) e--;
            {
                size_t n = (size_t)(e - s);
                char *out = malloc(n + 1);
                if (!out) return NULL;
                memcpy(out, s, n); out[n] = 0;
                return out;
            }
        }
        if (*p == ',') { p++; cur++; continue; }
        return NULL;
    }
}
static char *v8RawString(const char *elem) {
    Sb b;
    if (!elem || elem[0] != '"') return NULL;
    sbInit(&b);
    sbAdd(&b, "{\"v\":"); sbAdd(&b, elem); sbAdd(&b, "}");
    {
        char *s = jsonStrField(b.s ? b.s : "", "v");
        free(b.s);
        return s;
    }
}
IMPL(v8obj_getString) {
    V8Res r;
    const char *key = ARGS(0);
    if (v8GetProp(c->self, key, &r) != 0) { v8ResFree(&r); RETO(NULL); return; }
    if (r.type && strcmp(r.type, "str") == 0) RETS(r.val ? r.val : "");
    else if (r.type && strcmp(r.type, "undef") != 0 && strcmp(r.type, "null") != 0) RETS(r.text ? r.text : "");
    v8ResFree(&r);
}
IMPL(v8obj_getInteger) {
    V8Res r;
    const char *key = ARGS(0);
    if (v8GetProp(c->self, key, &r) != 0) { v8ResFree(&r); RETI(0); return; }
    RETI((int32_t)r.num);
    v8ResFree(&r);
}
IMPL(v8obj_getDouble) {
    V8Res r;
    const char *key = ARGS(0);
    if (v8GetProp(c->self, key, &r) != 0) { v8ResFree(&r); RETD(0); return; }
    { double d = r.num; v8ResFree(&r); RETD(d); }
}
IMPL(v8obj_getBoolean) {
    V8Res r;
    const char *key = ARGS(0);
    if (v8GetProp(c->self, key, &r) != 0) { v8ResFree(&r); RETZ(0); return; }
    { int b = r.b; v8ResFree(&r); RETZ(b); }
}
IMPL(v8obj_getType) {
    V8Res r;
    const char *key = ARGS(0);
    int t = 0;
    if (v8GetProp(c->self, key, &r) == 0) t = v8TypeCode(v8RtOf(c->self), r.type);
    v8ResFree(&r);
    RETI(t);
}
IMPL(v8obj_contains) {
    V8Res r;
    const char *key = ARGS(0);
    int yes = 0;
    if (v8GetProp(c->self, key, &r) == 0 && r.type && strcmp(r.type, "undef") != 0) yes = 1;
    v8ResFree(&r);
    RETZ(yes);
}
IMPL(v8obj_getObject) {
    V8Res r;
    const char *key = ARGS(0);
    V8Rt *rt = v8RtOf(c->self);
    if (v8GetProp(c->self, key, &r) != 0) { v8ResFree(&r); RETO(NULL); return; }
    if (r.type && (strcmp(r.type, "obj") == 0 || strcmp(r.type, "arr") == 0 || strcmp(r.type, "fn") == 0)) {
        ApakJObject *o = v8NewObj(strcmp(r.type, "arr") == 0 ? "com/eclipsesource/v8/V8Array" : "com/eclipsesource/v8/V8Object", rt, r.hid, NULL);
        v8ResFree(&r); RETO(o); return;
    }
    v8ResFree(&r);
    RETO(NULL);
}
IMPL(v8obj_getArray) {
    V8Res r;
    const char *key = ARGS(0);
    V8Rt *rt = v8RtOf(c->self);
    if (v8GetProp(c->self, key, &r) == 0 && r.type && strcmp(r.type, "arr") == 0) {
        ApakJObject *o = v8NewObj("com/eclipsesource/v8/V8Array", rt, r.hid, NULL);
        v8ResFree(&r); RETO(o); return;
    }
    v8ResFree(&r);
    RETO(NULL);
}
IMPL(v8obj_get) {
    V8Res r;
    const char *key = ARGS(0);
    V8Rt *rt = v8RtOf(c->self);
    if (v8GetProp(c->self, key, &r) != 0) { v8ResFree(&r); RETO(NULL); return; }
    { ApakJObject *o = v8Box(rt, &r); v8ResFree(&r); RETO(o); }
}
IMPL(v8obj_keys) {
    V8Obj *p = v8Pay(c->self);
    V8Res r, lr;
    int n = 0;
    ApakJObject *arr;
    if (!p || !p->rt || v8PropReq(p->rt, "keys", p->hid, NULL, -1, 0, NULL, &r) != 0) {
        v8ResFree(&r); RETO(apak_jniNewArray('L', 0, "java/lang/String")); return;
    }
    if (v8PropReq(p->rt, "getprop", r.hid, "length", -1, 0, NULL, &lr) == 0) n = (int)lr.num;
    v8ResFree(&lr);
    arr = apak_jniNewArray('L', n, "java/lang/String");
    for (int i = 0; i < n; i++) {
        V8Res er;
        if (v8PropReq(p->rt, "getindex", r.hid, NULL, (double)i, 0, NULL, &er) == 0)
            apak_jniArraySet(arr, i, apak_jniNewString(er.val ? er.val : (er.text ? er.text : "")));
        v8ResFree(&er);
    }
    v8ResFree(&r);
    RETO(arr);
}
static void v8AddValue(ApakJCall *c, const char *valJson, int undef) {
    V8Res r;
    const char *key = ARGS(0);
    if (v8SetProp(c->self, key, valJson, undef, &r) != 0) v8ResFree(&r);
    RETO(c->self);
}
IMPL(v8obj_add_str) { Sb b; const char *v = ARGS(1); sbInit(&b); sbAddQ(&b, v ? v : ""); v8AddValue(c, b.s, 0); free(b.s); }
IMPL(v8obj_add_int) { char t[64]; snprintf(t, sizeof t, "%d", c->args[1].i); v8AddValue(c, t, 0); }
IMPL(v8obj_add_double) { char t[64]; snprintf(t, sizeof t, "%.17g", c->args[1].d); v8AddValue(c, t, 0); }
IMPL(v8obj_add_bool) { v8AddValue(c, c->args[1].z ? "true" : "false", 0); }
IMPL(v8obj_add_obj) {
    ApakJObject *o = ARG(1);
    const char *s = o ? apak_jniStringUtf(o) : NULL;
    V8Obj *vo = v8Pay(o);
    if (s) { Sb b; sbInit(&b); sbAddQ(&b, s); v8AddValue(c, b.s, 0); free(b.s); }
    else if (vo && vo->raw) v8AddValue(c, vo->raw, 0);
    else v8AddValue(c, "null", 0);
}
IMPL(v8obj_add_str_null) { v8AddValue(c, "null", 0); }
IMPL(v8obj_addObjUndef) { v8AddValue(c, NULL, 1); }
static int v8CallFunc(ApakJCall *c, const char *fn, ApakJObject *arr, V8Res *r) {
    V8Rt *rt = v8RtOf(c->self);
    V8Obj *ao = v8Pay(arr);
    const char *aj = (ao && ao->raw) ? ao->raw : "[]";
    return v8EvalFn(rt, fn ? fn : "", aj, r);
}
IMPL(v8obj_execVoidFunction) {
    V8Res r;
    if (v8CallFunc(c, ARGS(0), ARG(1), &r) != 0) { v8ThrowErr(c, &r, "V8 function error"); }
    v8ResFree(&r);
}
IMPL(v8obj_execStringFunction) {
    V8Res r;
    if (v8CallFunc(c, ARGS(0), ARG(1), &r) != 0) { v8ThrowErr(c, &r, "V8 function error"); v8ResFree(&r); return; }
    if (r.type && strcmp(r.type, "str") == 0) RETS(r.val ? r.val : "");
    else RETS(r.text ? r.text : "");
    v8ResFree(&r);
}
IMPL(v8obj_execIntFunction) {
    V8Res r;
    int v = 0;
    if (v8CallFunc(c, ARGS(0), ARG(1), &r) != 0) { v8ThrowErr(c, &r, "V8 function error"); v8ResFree(&r); return; }
    v = (int)r.num; v8ResFree(&r); RETI(v);
}
IMPL(v8obj_execDoubleFunction) {
    V8Res r;
    double v = 0;
    if (v8CallFunc(c, ARGS(0), ARG(1), &r) != 0) { v8ThrowErr(c, &r, "V8 function error"); v8ResFree(&r); return; }
    v = r.num; v8ResFree(&r); RETD(v);
}
IMPL(v8obj_execBooleanFunction) {
    V8Res r;
    int v = 0;
    if (v8CallFunc(c, ARGS(0), ARG(1), &r) != 0) { v8ThrowErr(c, &r, "V8 function error"); v8ResFree(&r); return; }
    v = r.b; v8ResFree(&r); RETZ(v);
}
IMPL(v8obj_execObjectFunction) {
    V8Res r;
    V8Rt *rt = v8RtOf(c->self);
    if (v8CallFunc(c, ARGS(0), ARG(1), &r) != 0) { v8ThrowErr(c, &r, "V8 function error"); v8ResFree(&r); return; }
    {
        ApakJObject *o = NULL;
        if (r.type && (strcmp(r.type, "obj") == 0 || strcmp(r.type, "arr") == 0 || strcmp(r.type, "fn") == 0))
            o = v8NewObj("com/eclipsesource/v8/V8Object", rt, r.hid, NULL);
        v8ResFree(&r); RETO(o);
    }
}
IMPL(v8obj_execArrayFunction) {
    V8Res r;
    V8Rt *rt = v8RtOf(c->self);
    if (v8CallFunc(c, ARGS(0), ARG(1), &r) != 0) { v8ThrowErr(c, &r, "V8 function error"); v8ResFree(&r); return; }
    {
        ApakJObject *o = NULL;
        if (r.type && strcmp(r.type, "arr") == 0) o = v8NewObj("com/eclipsesource/v8/V8Array", rt, r.hid, NULL);
        v8ResFree(&r); RETO(o);
    }
}
IMPL(v8obj_execFunction) {
    V8Res r;
    V8Rt *rt = v8RtOf(c->self);
    if (v8CallFunc(c, ARGS(0), ARG(1), &r) != 0) { v8ThrowErr(c, &r, "V8 function error"); v8ResFree(&r); return; }
    { ApakJObject *o = v8Box(rt, &r); v8ResFree(&r); RETO(o); }
}
IMPL(v8arr_get) {
    int idx = c->args[0].i;
    V8Obj *p = v8Pay(c->self);
    if (p && p->raw) {
        char *el = v8RawElem(p->raw, idx);
        if (!el) { RETO(NULL); return; }
        if (el[0] == '"') { char *s = v8RawString(el); free(el); if (s) { ApakJObject *o = apak_jniNewString(s); free(s); RETO(o); } RETO(NULL); return; }
        if (strcmp(el, "true") == 0 || strcmp(el, "false") == 0) {
            ApakJValue a, ret; memset(&a,0,sizeof a); memset(&ret,0,sizeof ret); a.z = el[0]=='t';
            free(el); apak_jniCallStaticMethod(apak_jniMainEnv(),"java/lang/Boolean","valueOf","(Z)Ljava/lang/Boolean;",&a,&ret); RETO((ApakJObject*)ret.l); return;
        }
        if (strcmp(el, "null") == 0) { free(el); RETO(NULL); return; }
        {
            ApakJValue a, ret; memset(&a,0,sizeof a); memset(&ret,0,sizeof ret);
            double d = strtod(el, NULL); free(el);
            if (d == (double)(long long)d) { a.i=(int32_t)d; apak_jniCallStaticMethod(apak_jniMainEnv(),"java/lang/Integer","valueOf","(I)Ljava/lang/Integer;",&a,&ret); }
            else { a.d=d; apak_jniCallStaticMethod(apak_jniMainEnv(),"java/lang/Double","valueOf","(D)Ljava/lang/Double;",&a,&ret); }
            RETO((ApakJObject*)ret.l); return;
        }
    }
    {
        V8Res r;
        if (v8GetIndex(c->self, idx, &r) != 0) { v8ResFree(&r); RETO(NULL); return; }
        { ApakJObject *o = v8Box(v8RtOf(c->self), &r); v8ResFree(&r); RETO(o); }
    }
}
IMPL(v8arr_getArray) {
    int idx = c->args[0].i;
    V8Res r;
    V8Rt *rt = v8RtOf(c->self);
    if (v8GetIndex(c->self, idx, &r) == 0 && r.type && strcmp(r.type, "arr") == 0) {
        ApakJObject *o = v8NewObj("com/eclipsesource/v8/V8Array", rt, r.hid, NULL);
        v8ResFree(&r); RETO(o); return;
    }
    v8ResFree(&r);
    RETO(NULL);
}
IMPL(v8arr_getType) { RETI(6); }
IMPL(v8obj_toString) {
    V8Obj *p = v8Pay(c->self);
    if (p && p->raw) { RETS(p->raw); return; }
    RETS("[object Object]");
}
IMPL(v8obj_release) { V8Obj *p = v8Pay(c->self); if (p) { p->hid = -1; free(p->raw); p->raw = NULL; } }
IMPL(v8obj_isUndefined) { V8Obj *p = v8Pay(c->self); RETZ(!p || p->hid < 0); }
IMPL(v8obj_getV8Type) { RETI(8); }
IMPL(v8obj_getRuntime) { V8Obj *p = v8Pay(c->self); RETO(p && p->rt ? p->rt->rootObj : NULL); }
IMPL(v8obj_eq) { RETZ(c->self == ARG(0)); }
IMPL(v8arr_getString) {
    int idx = c->args[0].i;
    V8Obj *p = v8Pay(c->self);
    if (p && p->raw) {
        char *el = v8RawElem(p->raw, idx);
        if (el) {
            if (el[0] == '"') { char *s = v8RawString(el); free(el); if (s) { RETS(s); free(s); return; } }
            else { RETS(el); free(el); return; }
        }
        free(el);
        RETO(NULL);
        return;
    }
    {
        V8Res r;
        if (v8GetIndex(c->self, idx, &r) != 0) { v8ResFree(&r); RETO(NULL); return; }
        if (r.type && strcmp(r.type, "str") == 0) RETS(r.val ? r.val : "");
        else if (r.type && strcmp(r.type, "undef") != 0 && strcmp(r.type, "null") != 0) RETS(r.text ? r.text : "");
        v8ResFree(&r);
    }
}
IMPL(v8arr_getInteger) {
    int idx = c->args[0].i;
    V8Obj *p = v8Pay(c->self);
    if (p && p->raw) {
        char *el = v8RawElem(p->raw, idx);
        int v = el ? (int)strtol(el, NULL, 10) : 0;
        free(el);
        RETI(v);
        return;
    }
    {
        V8Res r;
        if (v8GetIndex(c->self, idx, &r) != 0) { v8ResFree(&r); RETI(0); return; }
        { int v = (int)r.num; v8ResFree(&r); RETI(v); }
    }
}
IMPL(v8arr_getDouble) {
    int idx = c->args[0].i;
    V8Obj *p = v8Pay(c->self);
    if (p && p->raw) {
        char *el = v8RawElem(p->raw, idx);
        double v = el ? strtod(el, NULL) : 0;
        free(el);
        RETD(v);
        return;
    }
    {
        V8Res r;
        if (v8GetIndex(c->self, idx, &r) != 0) { v8ResFree(&r); RETD(0); return; }
        { double v = r.num; v8ResFree(&r); RETD(v); }
    }
}
IMPL(v8arr_getBoolean) {
    int idx = c->args[0].i;
    V8Obj *p = v8Pay(c->self);
    if (p && p->raw) {
        char *el = v8RawElem(p->raw, idx);
        int v = el && strcmp(el, "true") == 0;
        free(el);
        RETZ(v);
        return;
    }
    {
        V8Res r;
        if (v8GetIndex(c->self, idx, &r) != 0) { v8ResFree(&r); RETZ(0); return; }
        { int v = r.b; v8ResFree(&r); RETZ(v); }
    }
}
IMPL(v8arr_getObject) {
    int idx = c->args[0].i;
    V8Rt *rt = v8RtOf(c->self);
    V8Res r;
    if (v8GetIndex(c->self, idx, &r) == 0 && r.type && strcmp(r.type, "arr") == 0) {
        ApakJObject *o = v8NewObj("com/eclipsesource/v8/V8Array", rt, r.hid, NULL);
        v8ResFree(&r); RETO(o); return;
    }
    v8ResFree(&r);
    RETO(NULL);
}
IMPL(v8arr_length) {
    V8Obj *p = v8Pay(c->self);
    V8Res r;
    if (p && p->raw) {
        int n = 0, inStr = 0, depth = 0, seen = 0;
        for (const char *q = p->raw; *q; q++) {
            char ch = *q;
            if (inStr) {
                if (ch == '\\' && q[1]) q++;
                else if (ch == '"') inStr = 0;
            } else if (ch == '"') { inStr = 1; if (depth == 1 && !seen) { seen = 1; n++; } }
            else if (ch == '[' || ch == '{') { depth++; if (ch == '[' && depth == 1) continue; if (depth == 2 && !seen) { seen = 1; n++; } }
            else if (ch == ']' || ch == '}') { depth--; }
            else if (ch == ',' && depth == 1) { seen = 0; }
            else if (depth == 1 && !seen && !isspace((unsigned char)ch)) { seen = 1; n++; }
        }
        RETI(n);
        return;
    }
    if (v8GetProp(c->self, "length", &r) != 0) { v8ResFree(&r); RETI(0); return; }
    { int v = (int)r.num; v8ResFree(&r); RETI(v); }
}
IMPL(lib_load) { (void)c; }
IMPL(lib_chmod) { (void)c; }
IMPL(lib_shortname) { RETS("libj2v8.so"); }
IMPL(lib_fullname) { RETS("libj2v8.so"); }
IMPL(lib_tryload) { RETZ(1); }
static const ApakJMethodDef kV8Value[] = {
    M("<init>", "()V", v8_init), M("<init>", "(Lcom/eclipsesource/v8/V8;)V", v8_init),
    M("isUndefined", "()Z", v8obj_isUndefined), M("release", "()V", v8obj_release),
    M("close", "()V", v8obj_release), M("getV8Type", "()I", v8obj_getV8Type),
    M("getRuntime", "()Lcom/eclipsesource/v8/V8;", v8obj_getRuntime),
    M("isReleased", "()Z", pv_false), M("isWeak", "()Z", pv_false),
    M("setWeak", "()Lcom/eclipsesource/v8/V8Value;", pv_self),
    M("clearWeak", "()Lcom/eclipsesource/v8/V8Value;", pv_self),
    S("getStringRepresentation", "(I)Ljava/lang/String;", pv_null),
    M("toString", "()Ljava/lang/String;", v8obj_toString),
    M("equals", "(Ljava/lang/Object;)Z", v8obj_eq), END
};
static const ApakJMethodDef kV8Object[] = {
    M("<init>", "()V", v8_init), M("<init>", "(Lcom/eclipsesource/v8/V8;)V", v8obj_init_v8),
    M("<init>", "(Lcom/eclipsesource/v8/V8;Ljava/lang/Object;)V", v8obj_init_v8),
    M("add", "(Ljava/lang/String;Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8obj_add_str),
    M("add", "(Ljava/lang/String;I)Lcom/eclipsesource/v8/V8Object;", v8obj_add_int),
    M("add", "(Ljava/lang/String;D)Lcom/eclipsesource/v8/V8Object;", v8obj_add_double),
    M("add", "(Ljava/lang/String;Z)Lcom/eclipsesource/v8/V8Object;", v8obj_add_bool),
    M("add", "(Ljava/lang/String;Lcom/eclipsesource/v8/V8Value;)Lcom/eclipsesource/v8/V8Object;", v8obj_add_obj),
    M("addNull", "(Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8obj_add_str_null),
    M("addUndefined", "(Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8obj_addObjUndef),
    M("get", "(Ljava/lang/String;)Ljava/lang/Object;", v8obj_get),
    M("getString", "(Ljava/lang/String;)Ljava/lang/String;", v8obj_getString),
    M("getInteger", "(Ljava/lang/String;)I", v8obj_getInteger),
    M("getDouble", "(Ljava/lang/String;)D", v8obj_getDouble),
    M("getBoolean", "(Ljava/lang/String;)Z", v8obj_getBoolean),
    M("getType", "(Ljava/lang/String;)I", v8obj_getType),
    M("contains", "(Ljava/lang/String;)Z", v8obj_contains),
    M("getKeys", "()[Ljava/lang/String;", v8obj_keys),
    M("getObject", "(Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8obj_getObject),
    M("getArray", "(Ljava/lang/String;)Lcom/eclipsesource/v8/V8Array;", v8obj_getArray),
    M("registerJavaMethod", "(Lcom/eclipsesource/v8/JavaVoidCallback;Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8obj_registerVoid),
    M("registerJavaMethod", "(Lcom/eclipsesource/v8/JavaCallback;Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8obj_registerCb),
    M("executeJSFunction", "(Ljava/lang/String;)Ljava/lang/Object;", v8_executeJSFunction_str),
    M("executeJSFunction", "(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/Object;", v8_executeJSFunction_args),
    M("executeVoidFunction", "(Ljava/lang/String;Lcom/eclipsesource/v8/V8Array;)V", v8obj_execVoidFunction),
    M("executeStringFunction", "(Ljava/lang/String;Lcom/eclipsesource/v8/V8Array;)Ljava/lang/String;", v8obj_execStringFunction),
    M("executeIntegerFunction", "(Ljava/lang/String;Lcom/eclipsesource/v8/V8Array;)I", v8obj_execIntFunction),
    M("executeDoubleFunction", "(Ljava/lang/String;Lcom/eclipsesource/v8/V8Array;)D", v8obj_execDoubleFunction),
    M("executeBooleanFunction", "(Ljava/lang/String;Lcom/eclipsesource/v8/V8Array;)Z", v8obj_execBooleanFunction),
    M("executeObjectFunction", "(Ljava/lang/String;Lcom/eclipsesource/v8/V8Array;)Lcom/eclipsesource/v8/V8Object;", v8obj_execObjectFunction),
    M("executeArrayFunction", "(Ljava/lang/String;Lcom/eclipsesource/v8/V8Array;)Lcom/eclipsesource/v8/V8Array;", v8obj_execArrayFunction),
    M("executeFunction", "(Ljava/lang/String;Lcom/eclipsesource/v8/V8Array;)Ljava/lang/Object;", v8obj_execFunction),
    M("toString", "()Ljava/lang/String;", v8obj_toString),
    M("release", "()V", v8obj_release), M("close", "()V", v8obj_release), END
};
static const ApakJMethodDef kV8Array[] = {
    M("<init>", "()V", v8_init), M("<init>", "(Lcom/eclipsesource/v8/V8;)V", v8arr_init_v8),
    M("<init>", "(Lcom/eclipsesource/v8/V8;I)V", v8arr_init_v8),
    M("<init>", "(Lcom/eclipsesource/v8/V8;Ljava/lang/Object;)V", v8arr_init_v8),
    M("getString", "(I)Ljava/lang/String;", v8arr_getString),
    M("get", "(I)Ljava/lang/Object;", v8arr_get),
    M("getArray", "(I)Lcom/eclipsesource/v8/V8Array;", v8arr_getArray),
    M("getInteger", "(I)I", v8arr_getInteger),
    M("getDouble", "(I)D", v8arr_getDouble),
    M("getBoolean", "(I)Z", v8arr_getBoolean),
    M("getObject", "(I)Lcom/eclipsesource/v8/V8Object;", v8arr_getObject),
    M("getType", "()I", v8arr_getType),
    M("length", "()I", v8arr_length),
    M("push", "(Ljava/lang/String;)Lcom/eclipsesource/v8/V8Array;", v8arr_push_str),
    M("push", "(I)Lcom/eclipsesource/v8/V8Array;", v8arr_push_int),
    M("push", "(D)Lcom/eclipsesource/v8/V8Array;", v8arr_push_double),
    M("push", "(Z)Lcom/eclipsesource/v8/V8Array;", v8arr_push_bool),
    M("push", "(Ljava/lang/Object;)Lcom/eclipsesource/v8/V8Array;", v8arr_push_obj),
    M("push", "(Lcom/eclipsesource/v8/V8Value;)Lcom/eclipsesource/v8/V8Array;", v8arr_push_obj),
    M("pushNull", "()Lcom/eclipsesource/v8/V8Array;", v8arr_push_null),
    M("pushUndefined", "()Lcom/eclipsesource/v8/V8Array;", v8arr_push_undef),
    M("release", "()V", v8obj_release), M("close", "()V", v8obj_release), END
};
static const ApakJMethodDef kV8[] = {
    M("<init>", "()V", v8_init), M("<init>", "(Ljava/lang/String;)V", v8_init),
    S("createV8Runtime", "()Lcom/eclipsesource/v8/V8;", v8_createRuntime),
    S("createV8Runtime", "(Ljava/lang/String;)Lcom/eclipsesource/v8/V8;", v8_createRuntime_flags),
    S("createV8Runtime", "(Ljava/lang/String;Ljava/lang/String;)Lcom/eclipsesource/v8/V8;", v8_createRuntime2),
    S("getUndefined", "()Lcom/eclipsesource/v8/V8Value;", v8_getUndefined),
    S("isLoaded", "()Z", v8_isLoaded), S("getActiveRuntimes", "()I", v8_activeRuntimes),
    S("getBuildID", "()J", v8_buildId), S("getSCMRevision", "()Ljava/lang/String;", v8_scm),
    S("isNodeCompatible", "()Z", v8_nodeCompat), S("checkScript", "(Ljava/lang/String;)V", v8_checkScript),
    M("getLocker", "()Lcom/eclipsesource/v8/V8Locker;", v8_getLocker),
    M("release", "()V", v8_release0), M("release", "(Z)V", v8_release),
    M("executeStringScript", "(Ljava/lang/String;)Ljava/lang/String;", v8_executeStringScript),
    M("executeVoidScript", "(Ljava/lang/String;)V", v8_executeVoidScript),
    M("executeJSFunction", "(Ljava/lang/String;)Ljava/lang/Object;", v8_executeJSFunction_str),
    M("executeJSFunction", "(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/Object;", v8_executeJSFunction_args),
    M("registerJavaMethod", "(Lcom/eclipsesource/v8/JavaVoidCallback;Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8_registerVoid),
    M("registerJavaMethod", "(Lcom/eclipsesource/v8/JavaCallback;Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8_registerCb),
    S("checkNativeLibraryLoaded", "()V", v8_checkLoaded),
    S("load", "(Ljava/lang/String;)V", v8_load),
    M("addUndefined", "(Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8obj_addObjUndef),
    M("add", "(Ljava/lang/String;Ljava/lang/String;)Lcom/eclipsesource/v8/V8Object;", v8obj_add_str),
    M("add", "(Ljava/lang/String;I)Lcom/eclipsesource/v8/V8Object;", v8obj_add_int),
    M("add", "(Ljava/lang/String;D)Lcom/eclipsesource/v8/V8Object;", v8obj_add_double),
    M("add", "(Ljava/lang/String;Z)Lcom/eclipsesource/v8/V8Object;", v8obj_add_bool),
    M("getString", "(Ljava/lang/String;)Ljava/lang/String;", v8obj_getString),
    M("getType", "(Ljava/lang/String;)I", v8obj_getType),
    M("toString", "()Ljava/lang/String;", v8obj_toString), END
};
static const ApakJMethodDef kV8Locker[] = {
    M("<init>", "(Lcom/eclipsesource/v8/V8;)V", v8_init),
    M("acquire", "()V", v8lock_acquire), M("release", "()V", v8lock_release),
    M("tryAcquire", "()Z", v8lock_tryAcquire), M("hasLock", "()Z", v8lock_hasLock),
    M("checkThread", "()V", v8lock_checkThread), M("getThread", "()Ljava/lang/Thread;", v8lock_getThread), END
};
static const ApakJMethodDef kV8Exception[] = {
    M("<init>", "()V", v8_init), M("<init>", "(Ljava/lang/String;)V", v8_init), END
};
static const ApakJMethodDef kLibraryLoader[] = {
    S("loadLibrary", "(Ljava/lang/String;)V", lib_load),
    S("computeLibraryShortName", "(Z)Ljava/lang/String;", lib_shortname),
    S("computeLibraryFullName", "(Z)Ljava/lang/String;", lib_fullname),
    S("chmod", "(Ljava/lang/String;Ljava/lang/String;)V", lib_chmod),
    S("tryLoad", "(ZLjava/lang/StringBuffer;)Z", lib_tryload),
    S("load", "(Ljava/lang/String;Ljava/lang/StringBuffer;)Z", lib_tryload),
    S("extract", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/StringBuffer;)Z", lib_tryload),
    S("extract", "(Ljava/lang/String;ZLjava/lang/StringBuffer;)Z", lib_tryload), END
};
static const ApakJFieldDef kV8ValueFields[] = {
    FS("BOOLEAN", "I"), FS("BYTE", "I"), FS("DOUBLE", "I"), FS("FLOAT_32_ARRAY", "I"),
    FS("FLOAT_64_ARRAY", "I"), FS("INTEGER", "I"), FS("INT_16_ARRAY", "I"), FS("INT_32_ARRAY", "I"),
    FS("INT_8_ARRAY", "I"), FS("NULL", "I"), FS("STRING", "I"), FS("UNDEFINED", "I"),
    FS("UNKNOWN", "I"), FS("UNSIGNED_INT_16_ARRAY", "I"), FS("UNSIGNED_INT_32_ARRAY", "I"),
    FS("UNSIGNED_INT_8_ARRAY", "I"), FS("UNSIGNED_INT_8_CLAMPED_ARRAY", "I"),
    FS("V8_ARRAY", "I"), FS("V8_ARRAY_BUFFER", "I"), FS("V8_FUNCTION", "I"),
    FS("V8_OBJECT", "I"), FS("V8_TYPED_ARRAY", "I"), FEND
};
static void setV8Const(const char *name, int val) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.i = val;
    apak_jniStaticSet("com/eclipsesource/v8/V8Value", name, v);
}
static void defineV8Constants(void) {
    setV8Const("UNKNOWN", 0); setV8Const("NULL", 1); setV8Const("BOOLEAN", 2);
    setV8Const("INTEGER", 3); setV8Const("DOUBLE", 4); setV8Const("STRING", 5);
    setV8Const("V8_ARRAY", 6); setV8Const("V8_TYPED_ARRAY", 7); setV8Const("V8_OBJECT", 8);
    setV8Const("V8_FUNCTION", 9); setV8Const("V8_ARRAY_BUFFER", 10); setV8Const("UNDEFINED", 99);
    setV8Const("BYTE", 11); setV8Const("INT_8_ARRAY", 12); setV8Const("INT_16_ARRAY", 13);
    setV8Const("INT_32_ARRAY", 14); setV8Const("INT_64_ARRAY", 15);
    setV8Const("FLOAT_32_ARRAY", 16); setV8Const("FLOAT_64_ARRAY", 17);
    setV8Const("UNSIGNED_INT_8_ARRAY", 18); setV8Const("UNSIGNED_INT_8_CLAMPED_ARRAY", 19);
    setV8Const("UNSIGNED_INT_16_ARRAY", 20); setV8Const("UNSIGNED_INT_32_ARRAY", 21);
}
static const ApakJMethodDef kRuntimeExtra[] = {
    M("exec", "(Ljava/lang/String;)Ljava/lang/Process;", rt_exec_str),
    M("exec", "([Ljava/lang/String;)Ljava/lang/Process;", rt_exec_arr),
    M("exec", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/lang/Process;", rt_exec_str_env),
    M("exec", "([Ljava/lang/String;[Ljava/lang/String;)Ljava/lang/Process;", rt_exec_arr_env),
    M("exec", "(Ljava/lang/String;[Ljava/lang/String;Ljava/io/File;)Ljava/lang/Process;", rt_exec_str_env_dir),
    M("exec", "([Ljava/lang/String;[Ljava/lang/String;Ljava/io/File;)Ljava/lang/Process;", rt_exec_arr_env_dir),
    END
};
static const ApakJMethodDef kProcess[] = {
    M("waitFor", "()I", jproc_waitFor),
    M("waitFor", "(JLjava/util/concurrent/TimeUnit;)Z", jproc_waitForTimeout),
    M("exitValue", "()I", jproc_exitValue),
    M("isAlive", "()Z", jproc_isAlive),
    M("destroy", "()V", jproc_destroy),
    M("destroyForcibly", "()Ljava/lang/Process;", jproc_destroyForcibly),
    M("getInputStream", "()Ljava/io/InputStream;", jproc_getInputStream),
    M("getErrorStream", "()Ljava/io/InputStream;", jproc_getErrorStream),
    M("getOutputStream", "()Ljava/io/OutputStream;", jproc_getOutputStream),
    M("pid", "()J", jproc_pid),
    M("toString", "()Ljava/lang/String;", jproc_toString),
    END
};
static const ApakJMethodDef kProcessInputStream[] = {
    M("read", "()I", pin_read),
    M("read", "([B)I", pin_read_bytes),
    M("read", "([BII)I", pin_read_bytes),
    M("available", "()I", pin_available),
    M("close", "()V", pin_close),
    END
};
static const ApakJMethodDef kProcessOutputStream[] = {
    M("write", "(I)V", pout_write_int),
    M("write", "([B)V", pout_write_bytes),
    M("write", "([BII)V", pout_write_bytes),
    M("flush", "()V", noopCall),
    M("close", "()V", pout_close),
    END
};
static const ApakJClassDef kProcV8[] = {
    { "java/lang/Runtime", "java/lang/Object", kRuntimeExtra, NULL },
    { "java/lang/Process", "java/lang/Object", kProcess, NULL },
    { "androidrt/ProcessInputStream", "java/io/InputStream", kProcessInputStream, NULL },
    { "androidrt/ProcessOutputStream", "java/io/OutputStream", kProcessOutputStream, NULL },
    { "com/eclipsesource/v8/V8Value", "java/lang/Object", kV8Value, kV8ValueFields },
    { "com/eclipsesource/v8/V8Object", "com/eclipsesource/v8/V8Value", kV8Object, NULL },
    { "com/eclipsesource/v8/V8Array", "com/eclipsesource/v8/V8Object", kV8Array, NULL },
    { "com/eclipsesource/v8/V8", "com/eclipsesource/v8/V8Object", kV8, NULL },
    { "com/eclipsesource/v8/V8Locker", "java/lang/Object", kV8Locker, NULL },
    { "com/eclipsesource/v8/V8ScriptExecutionException", "java/lang/RuntimeException", kV8Exception, NULL },
    { "com/eclipsesource/v8/LibraryLoader", "java/lang/Object", kLibraryLoader, NULL },
    { NULL, NULL, NULL, NULL }
};
void apak_procv8_define(void) {
    apak_jniDefineAll(kProcV8);
    defineV8Constants();
}
