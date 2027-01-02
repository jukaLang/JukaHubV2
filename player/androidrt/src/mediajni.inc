/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* mediajni.inc — android.media.MediaFormat, MediaCodecInfo/List, MediaCodec
 * and AudioTrack, included by jnibase.c after java.nio.ByteBuffer.
 *
 * SmartTube is ExoPlayer over the platform's MediaCodec. ExoPlayer parses its
 * own containers, so compressed samples arrive at MediaCodec and decoded PCM
 * goes to AudioTrack; no MediaExtractor is needed. This file supplies that
 * boundary on the CPU:
 *
 *   MediaFormat    typed key/value store (int, long, float, string, buffer)
 *   MediaCodecList advertises only what really decodes here: H.264 up to
 *                  720p and AAC stereo (no VP9/AV1/HEVC, no Widevine). That
 *                  steers YouTube's DASH manifest to an AVC/AAC pair.
 *   MediaCodec     synchronous input/queue/dequeue/output/release machine.
 *                  Each started codec runs ffmpeg on a pipe: H.264/HEVC
 *                  length-prefixed NALs become Annex-B, AAC gets an ADTS
 *                  header from csd-0, and RGBA frames or s16le PCM return
 *                  through the output queue. releaseOutputBuffer(render)
 *                  publishes a picture to the SurfaceView's rectangle.
 *   AudioTrack     a streaming sink over wavmix's pushed-PCM feed; its head
 *                  position comes from the mixer's heard clock, so ExoPlayer
 *                  sees real playback progress for A/V sync.
 *
 * Unsupported codecs, secure input and encoders fail honestly: the decoder
 * list never offers them. No hardware decoder exists, and CPU 720p decode is
 * not free; continuous frame rate on the handheld is not claimed here.
 */
#include <signal.h>
#include <sys/wait.h>
#include <unistd.h>

/* ── small helpers ─────────────────────────────────────────────────────── */
static void mcSetLong(ApakJObject *o, const char *name, int64_t v) {
    ApakJValue x;
    if (!o) return;
    memset(&x, 0, sizeof x);
    x.j = v;
    apak_jniFieldSet(o, name, x);
}
static const char *mcJStr(ApakJObject *o) {
    return o ? apak_jniStringUtf(o) : NULL;
}
static long long mcNowNs(void) {
#if !defined(_WIN32)
    struct timespec ts;
    if (clock_gettime(CLOCK_MONOTONIC, &ts) == 0)
        return (long long)ts.tv_sec * 1000000000LL + (long long)ts.tv_nsec;
#endif
    return (long long)nowMs() * 1000000LL;
}
static void mcSleepMs(int ms) {
#if !defined(_WIN32)
    usleep((useconds_t)(ms > 0 ? ms : 1) * 1000);
#else
    Sleep(ms > 0 ? (DWORD)ms : 1);
#endif
}
static void mcSetFieldObj(ApakJObject *o, const char *name, ApakJObject *v) {
    ApakJValue x;
    if (!o) return;
    memset(&x, 0, sizeof x);
    x.l = v;
    apak_jniFieldSet(o, name, x);
}
static ApakJObject *mcBoxInt(int v) {
    ApakJValue x;
    memset(&x, 0, sizeof x);
    x.i = v;
    return box("java/lang/Integer", x);
}

/* ── android.media.MediaFormat ─────────────────────────────────────────── */
enum { MF_INT = 1, MF_LONG, MF_FLOAT, MF_STRING, MF_BUFFER };
typedef struct {
    char *key;
    int kind;
    int32_t i;
    int64_t j;
    float f;
    char *s;
    unsigned char *buf;
    int len;
} McFmtEntry;
typedef struct {
    McFmtEntry *e;
    int n, cap;
} McFmt;
static void mcFmtFree(void *p) {
    McFmt *f = (McFmt *)p;
    int i;
    if (!f) return;
    for (i = 0; i < f->n; i++) {
        free(f->e[i].key);
        free(f->e[i].s);
        free(f->e[i].buf);
    }
    free(f->e);
    free(f);
}
static McFmt *mcFmtOf(ApakJObject *o, int create) {
    McFmt *f;
    if (!o) return NULL;
    f = (McFmt *)apak_jniPayload(o);
    if (!f && create) {
        f = (McFmt *)calloc(1, sizeof *f);
        if (f) apak_jniSetPayload(o, f, mcFmtFree);
    }
    return f;
}
static McFmtEntry *mcFmtFind(McFmt *f, const char *key) {
    int i;
    if (!f || !key) return NULL;
    for (i = 0; i < f->n; i++)
        if (strcmp(f->e[i].key, key) == 0) return &f->e[i];
    return NULL;
}
static McFmtEntry *mcFmtPut(McFmt *f, const char *key, int kind) {
    McFmtEntry *e;
    if (!f || !key) return NULL;
    e = mcFmtFind(f, key);
    if (e) {
        free(e->s);
        free(e->buf);
        e->s = NULL;
        e->buf = NULL;
        e->len = 0;
        e->i = 0;
        e->j = 0;
        e->f = 0.0f;
        e->kind = kind;
        return e;
    }
    if (f->n >= f->cap) {
        int want = f->cap ? f->cap * 2 : 8;
        McFmtEntry *grown = (McFmtEntry *)realloc(f->e, sizeof(McFmtEntry) * (size_t)want);
        if (!grown) return NULL;
        f->e = grown;
        f->cap = want;
    }
    e = &f->e[f->n];
    memset(e, 0, sizeof *e);
    e->key = strdup(key);
    if (!e->key) return NULL;
    e->kind = kind;
    f->n++;
    return e;
}
static void mcFmtSetInt(ApakJObject *o, const char *key, int32_t v) {
    McFmtEntry *e = mcFmtPut(mcFmtOf(o, 1), key, MF_INT);
    if (e) e->i = v;
}
static void mcFmtSetLong(ApakJObject *o, const char *key, int64_t v) {
    McFmtEntry *e = mcFmtPut(mcFmtOf(o, 1), key, MF_LONG);
    if (e) e->j = v;
}
static void mcFmtSetFloat(ApakJObject *o, const char *key, float v) {
    McFmtEntry *e = mcFmtPut(mcFmtOf(o, 1), key, MF_FLOAT);
    if (e) e->f = v;
}
static void mcFmtSetString(ApakJObject *o, const char *key, const char *v) {
    McFmtEntry *e = mcFmtPut(mcFmtOf(o, 1), key, MF_STRING);
    if (e) e->s = strdup(v ? v : "");
}
static void mcFmtSetBuffer(ApakJObject *o, const char *key, const unsigned char *d, int n) {
    McFmtEntry *e = mcFmtPut(mcFmtOf(o, 1), key, MF_BUFFER);
    if (!e) return;
    if (n < 0) n = 0;
    e->buf = n ? (unsigned char *)malloc((size_t)n) : NULL;
    if (n && d) memcpy(e->buf, d, (size_t)n);
    else if (e->buf) memset(e->buf, 0, (size_t)n);
    e->len = n;
}
static int mcFmtGetInt(ApakJObject *o, const char *key, int def) {
    McFmtEntry *e = mcFmtFind(mcFmtOf(o, 0), key);
    if (!e) return def;
    if (e->kind == MF_INT) return e->i;
    if (e->kind == MF_LONG) return (int)e->j;
    if (e->kind == MF_FLOAT) return (int)e->f;
    return def;
}
static int64_t mcFmtGetLong(ApakJObject *o, const char *key, int64_t def) {
    McFmtEntry *e = mcFmtFind(mcFmtOf(o, 0), key);
    if (!e) return def;
    if (e->kind == MF_LONG) return e->j;
    if (e->kind == MF_INT) return e->i;
    if (e->kind == MF_FLOAT) return (int64_t)e->f;
    return def;
}
static float mcFmtGetFloat(ApakJObject *o, const char *key, float def) {
    McFmtEntry *e = mcFmtFind(mcFmtOf(o, 0), key);
    if (!e) return def;
    if (e->kind == MF_FLOAT) return e->f;
    if (e->kind == MF_INT) return (float)e->i;
    if (e->kind == MF_LONG) return (float)e->j;
    return def;
}
static const char *mcFmtGetString(ApakJObject *o, const char *key) {
    McFmtEntry *e = mcFmtFind(mcFmtOf(o, 0), key);
    return e && e->kind == MF_STRING ? e->s : NULL;
}
static const unsigned char *mcFmtGetBuffer(ApakJObject *o, const char *key, int *len) {
    McFmtEntry *e = mcFmtFind(mcFmtOf(o, 0), key);
    if (len) *len = 0;
    if (!e || e->kind != MF_BUFFER) return NULL;
    if (len) *len = e->len;
    return e->buf;
}
static int mcBufRead(ApakJObject *bb, const unsigned char **data, int *len, int *pos, int *cap) {
    BufData *b;
    void *direct;
    int32_t dcap = 0;
    if (data) *data = NULL;
    if (len) *len = 0;
    if (pos) *pos = 0;
    if (cap) *cap = 0;
    if (!bb) return 0;
    b = (BufData *)apak_jniPayload(bb);
    if (b && b->data) {
        if (data) *data = b->data;
        if (len) *len = b->lim - b->pos;
        if (pos) *pos = b->pos;
        if (cap) *cap = b->cap;
        return 1;
    }
    direct = apak_jniDirectBuffer(bb, &dcap);
    if (direct && dcap > 0) {
        if (data) *data = (const unsigned char *)direct;
        if (len) *len = (int)dcap;
        if (cap) *cap = (int)dcap;
        return 1;
    }
    return 0;
}

IMPL(mf_init) { mcFmtOf(c->self, 1); }
IMPL(mf_init_video) {
    mcFmtOf(c->self, 1);
    mcFmtSetString(c->self, "mime", ARGS(0));
    mcFmtSetInt(c->self, "width", c->args[1].i);
    mcFmtSetInt(c->self, "height", c->args[2].i);
}
IMPL(mf_init_audio) {
    mcFmtOf(c->self, 1);
    mcFmtSetString(c->self, "mime", ARGS(0));
    mcFmtSetInt(c->self, "sample-rate", c->args[1].i);
    mcFmtSetInt(c->self, "channel-count", c->args[2].i);
}
IMPL(mf_createVideo) {
    ApakJObject *o = apak_jniNewInstance("android/media/MediaFormat");
    if (!o) { RETO(NULL); return; }
    mcFmtOf(o, 1);
    mcFmtSetString(o, "mime", ARGS(0));
    mcFmtSetInt(o, "width", c->args[1].i);
    mcFmtSetInt(o, "height", c->args[2].i);
    RETO(o);
}
IMPL(mf_createAudio) {
    ApakJObject *o = apak_jniNewInstance("android/media/MediaFormat");
    if (!o) { RETO(NULL); return; }
    mcFmtOf(o, 1);
    mcFmtSetString(o, "mime", ARGS(0));
    mcFmtSetInt(o, "sample-rate", c->args[1].i);
    mcFmtSetInt(o, "channel-count", c->args[2].i);
    RETO(o);
}
IMPL(mf_createSubtitle) {
    ApakJObject *o = apak_jniNewInstance("android/media/MediaFormat");
    if (!o) { RETO(NULL); return; }
    mcFmtOf(o, 1);
    mcFmtSetString(o, "mime", ARGS(0));
    mcFmtSetString(o, "language", ARGS(1));
    RETO(o);
}
IMPL(mf_setInt) { mcFmtSetInt(c->self, ARGS(0), c->args[1].i); }
IMPL(mf_setLong) { mcFmtSetLong(c->self, ARGS(0), c->args[1].j); }
IMPL(mf_setFloat) { mcFmtSetFloat(c->self, ARGS(0), c->args[1].f); }
IMPL(mf_setString) { mcFmtSetString(c->self, ARGS(0), ARGS(1)); }
IMPL(mf_setFeature) { mcFmtSetInt(c->self, ARGS(0), c->args[1].i ? 1 : 0); }
IMPL(mf_setByteBuffer) {
    const unsigned char *d = NULL;
    int n = 0, pos = 0;
    if (mcBufRead(ARG(1), &d, &n, &pos, NULL)) mcFmtSetBuffer(c->self, ARGS(0), d + pos, n);
}
IMPL(mf_getInt) { RETI(mcFmtGetInt(c->self, ARGS(0), 0)); }
IMPL(mf_getIntDef) { RETI(mcFmtGetInt(c->self, ARGS(0), c->args[1].i)); }
IMPL(mf_getLong) { RETJ(mcFmtGetLong(c->self, ARGS(0), 0)); }
IMPL(mf_getLongDef) { RETJ(mcFmtGetLong(c->self, ARGS(0), c->args[1].j)); }
IMPL(mf_getFloat) { RETF(mcFmtGetFloat(c->self, ARGS(0), 0.0f)); }
IMPL(mf_getFloatDef) { RETF(mcFmtGetFloat(c->self, ARGS(0), c->args[1].f)); }
IMPL(mf_getFeature) { RETZ(mcFmtGetInt(c->self, ARGS(0), 0) != 0); }
IMPL(mf_getString) {
    const char *s = mcFmtGetString(c->self, ARGS(0));
    if (s) RETS(s);
    else RETO(NULL);
}
IMPL(mf_getStringDef) {
    const char *s = mcFmtGetString(c->self, ARGS(0));
    const char *d = ARGS(1);
    if (s) RETS(s);
    else if (d) RETS(d);
    else RETO(NULL);
}
IMPL(mf_getByteBuffer) {
    int n = 0;
    const unsigned char *d = mcFmtGetBuffer(c->self, ARGS(0), &n);
    ApakJObject *o;
    if (!d) { RETO(NULL); return; }
    o = bufNew(n, d, 1);
    if (o) {
        BufData *b = bufData(o);
        if (b) { b->pos = 0; b->lim = n; }
    }
    RETO(o);
}
IMPL(mf_containsKey) { RETZ(mcFmtFind(mcFmtOf(c->self, 0), ARGS(0)) != NULL); }
IMPL(mf_getKeys) {
    McFmt *f = mcFmtOf(c->self, 0);
    ApakJObject *set = apak_jniNewInstance("java/util/HashSet");
    ApakJValue a[1], r;
    int i;
    if (!set) { RETO(NULL); return; }
    for (i = 0; f && i < f->n; i++) {
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString(f->e[i].key);
        memset(&r, 0, sizeof r);
        apak_jniCallMethod(NULL, set, "add", "(Ljava/lang/Object;)Z", a, &r);
    }
    RETO(set);
}
IMPL(mf_toString) {
    McFmt *f = mcFmtOf(c->self, 0);
    char out[512];
    int i, n = 0;
    out[0] = '\0';
    if (f) {
        for (i = 0; i < f->n && n < (int)sizeof out - 48; i++) {
            McFmtEntry *e = &f->e[i];
            if (e->kind == MF_INT)
                n += snprintf(out + n, sizeof out - (size_t)n, "%s%s=%d", i ? " " : "", e->key, e->i);
            else if (e->kind == MF_LONG)
                n += snprintf(out + n, sizeof out - (size_t)n, "%s%s=%lld", i ? " " : "", e->key, (long long)e->j);
            else if (e->kind == MF_FLOAT)
                n += snprintf(out + n, sizeof out - (size_t)n, "%s%s=%.3f", i ? " " : "", e->key, (double)e->f);
            else if (e->kind == MF_STRING)
                n += snprintf(out + n, sizeof out - (size_t)n, "%s%s=%s", i ? " " : "", e->key, e->s ? e->s : "");
            else
                n += snprintf(out + n, sizeof out - (size_t)n, "%s%s=<%d bytes>", i ? " " : "", e->key, e->len);
        }
    }
    RETS(out);
}
static const ApakJMethodDef kMediaFormat[] = {
    M("<init>", "()V", mf_init),
    M("<init>", "(Ljava/lang/String;II)V", mf_init_video),
    M("<init>", "(Ljava/lang/String;III)V", mf_init_audio),
    S("createVideoFormat", "(Ljava/lang/String;II)Landroid/media/MediaFormat;", mf_createVideo),
    S("createAudioFormat", "(Ljava/lang/String;II)Landroid/media/MediaFormat;", mf_createAudio),
    S("createSubtitleFormat", "(Ljava/lang/String;Ljava/lang/String;)Landroid/media/MediaFormat;", mf_createSubtitle),
    M("setInteger", "(Ljava/lang/String;I)V", mf_setInt),
    M("setLong", "(Ljava/lang/String;J)V", mf_setLong),
    M("setFloat", "(Ljava/lang/String;F)V", mf_setFloat),
    M("setString", "(Ljava/lang/String;Ljava/lang/String;)V", mf_setString),
    M("setFeatureEnabled", "(Ljava/lang/String;Z)V", mf_setFeature),
    M("setByteBuffer", "(Ljava/lang/String;Ljava/nio/ByteBuffer;)V", mf_setByteBuffer),
    M("getInteger", "(Ljava/lang/String;)I", mf_getInt),
    M("getInteger", "(Ljava/lang/String;I)I", mf_getIntDef),
    M("getLong", "(Ljava/lang/String;)J", mf_getLong),
    M("getLong", "(Ljava/lang/String;J)J", mf_getLongDef),
    M("getFloat", "(Ljava/lang/String;)F", mf_getFloat),
    M("getFloat", "(Ljava/lang/String;F)F", mf_getFloatDef),
    M("getFeatureEnabled", "(Ljava/lang/String;)Z", mf_getFeature),
    M("getString", "(Ljava/lang/String;)Ljava/lang/String;", mf_getString),
    M("getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", mf_getStringDef),
    M("getByteBuffer", "(Ljava/lang/String;)Ljava/nio/ByteBuffer;", mf_getByteBuffer),
    M("containsKey", "(Ljava/lang/String;)Z", mf_containsKey),
    M("getKeys", "()Ljava/util/Set;", mf_getKeys),
    M("toString", "()Ljava/lang/String;", mf_toString),
    END,
};
#define MCFI(n) FS(n, "I")
#define MCFS(n) FS(n, "Ljava/lang/String;")
static const ApakJFieldDef kMediaFormatFields[] = {
    MCFS("KEY_MIME"), MCFS("KEY_WIDTH"), MCFS("KEY_HEIGHT"), MCFS("KEY_SAMPLE_RATE"),
    MCFS("KEY_CHANNEL_COUNT"), MCFS("KEY_BIT_RATE"), MCFS("KEY_FRAME_RATE"),
    MCFS("KEY_MAX_INPUT_SIZE"), MCFS("KEY_DURATION"), MCFS("KEY_PROFILE"), MCFS("KEY_LEVEL"),
    MCFS("KEY_COLOR_FORMAT"), MCFS("KEY_CSD0"), MCFS("KEY_CSD1"), MCFS("KEY_PCM_ENCODING"),
    MCFS("KEY_IS_ADTS"), MCFS("KEY_AAC_PROFILE"), MCFS("KEY_BITRATE_MODE"),
    MCFS("KEY_OPERATING_RATE"), MCFS("KEY_PRIORITY"), MCFS("KEY_LANGUAGE"),
    MCFS("KEY_CAPTION_SERVICE_NUMBER"), MCFS("KEY_SLICE_HEIGHT"), MCFS("KEY_STRIDE"),
    MCFS("KEY_ROTATION"), MCFS("KEY_IS_AUTOSELECT"), MCFS("KEY_IS_DEFAULT"),
    MCFS("KEY_IS_FORCED_SUBTITLE"), MCFS("KEY_CHANNEL_MASK"), MCFS("KEY_HDR_STATIC_INFO"),
    MCFS("KEY_MAX_OUTPUT_CHANNEL_COUNT"), MCFS("KEY_MAX_FRAME_RATE"),
    MCFS("KEY_MAX_INPUT_BUFFER_SIZE"), MCFS("KEY_ALIGN_VIDEO_RECT"),
    MCFS("KEY_SAMPLE_ASPECT_RATIO"), MCFS("KEY_HDR10_PLUS_INFO"),
    MCFS("KEY_COLOR_TRANSFER"), MCFS("KEY_COLOR_STANDARD"), MCFS("KEY_COLOR_RANGE"),
    MCFS("KEY_COLOR_TRANSFER_REQUEST"), MCFS("KEY_REPEAT_PREVIOUS_FRAME_AFTER"),
    MCFS("KEY_PREPEND_SPSPPS_TO_IDR"), MCFS("KEY_PUSH_BLANK_BUFFERS_ON_STOP"), FEND,
};

/* ── decoded video frame drawn in the SurfaceView rectangle ────────────── */
static pthread_mutex_t g_mcFrameMu = PTHREAD_MUTEX_INITIALIZER;
static uint32_t *g_mcFrame = NULL;
static int g_mcFrameW = 0, g_mcFrameH = 0;
static void codecSurfacePublish(const unsigned char *rgba, int w, int h) {
    uint32_t *copy;
    if (!rgba || w <= 0 || h <= 0 || w > 1280 || h > 1280) return;
    if ((long long)w * h > 1280LL * 720LL) return;
    copy = (uint32_t *)malloc((size_t)w * (size_t)h * sizeof(uint32_t));
    if (!copy) return;
    memcpy(copy, rgba, (size_t)w * (size_t)h * sizeof(uint32_t));
    pthread_mutex_lock(&g_mcFrameMu);
    free(g_mcFrame);
    g_mcFrame = copy;
    g_mcFrameW = w;
    g_mcFrameH = h;
    pthread_mutex_unlock(&g_mcFrameMu);
}
static void codecSurfaceClear(void) {
    pthread_mutex_lock(&g_mcFrameMu);
    free(g_mcFrame);
    g_mcFrame = NULL;
    g_mcFrameW = g_mcFrameH = 0;
    pthread_mutex_unlock(&g_mcFrameMu);
}
/* Draw the latest decoded picture into the view's bounds, keeping its shape
 * with black bars. Returns 1 when a picture existed. */
static int codecSurfaceDraw(int l, int t, int r, int b) {
    int fw, fh, dw, dh, tw, th, x, y;
    uint32_t *fr;
    if (r <= l || b <= t) return 0;
    pthread_mutex_lock(&g_mcFrameMu);
    fr = g_mcFrame;
    fw = g_mcFrameW;
    fh = g_mcFrameH;
    if (fr && fw > 0 && fh > 0) {
        dw = r - l;
        dh = b - t;
        tw = dw;
        th = (int)((long long)dw * fh / fw);
        if (th > dh) {
            th = dh;
            tw = (int)((long long)dh * fw / fh);
        }
        if (tw < 1) tw = 1;
        if (th < 1) th = 1;
        androidrt_canvas_drawRect(l, t, r, b, 0xFF000000u);
        x = l + (dw - tw) / 2;
        y = t + (dh - th) / 2;
        fbBlitPixels(fr, fw, fh, x, y, x + tw, y + th);
    }
    pthread_mutex_unlock(&g_mcFrameMu);
    return fr != NULL;
}

/* ── MediaCodecInfo / MediaCodecList capability objects ────────────────── */
static ApakJObject *mcNewRange(int lo, int hi) {
    ApakJObject *o = apak_jniNewInstance("android/util/Range");
    if (!o) return NULL;
    mcSetFieldObj(o, "lower", mcBoxInt(lo));
    mcSetFieldObj(o, "upper", mcBoxInt(hi));
    return o;
}
static ApakJObject *mcNewCodecInfo(int audio) {
    ApakJObject *o = apak_jniNewInstance("android/media/MediaCodecInfo");
    if (o) setInt(o, "mKind", audio ? 1 : 0);
    return o;
}
static ApakJObject *mcNewCapabilities(int audio) {
    ApakJObject *o = apak_jniNewInstance("android/media/MediaCodecInfo$CodecCapabilities");
    if (!o) return NULL;
    setInt(o, "mKind", audio ? 1 : 0);
    setInt(o, "maxSupportedInstances", 2);
    if (audio) {
        mcSetFieldObj(o, "colorFormats", apak_jniNewIntArray(NULL, 0));
    } else {
        static const int profiles[3] = {1, 2, 8}; /* Baseline, Main, High */
        ApakJObject *pl = apak_jniNewArray('L', 3, "android/media/MediaCodecInfo$CodecProfileLevel");
        int color[4] = {2130708361, 2135033992, 19, 21};
        int i;
        if (pl) {
            for (i = 0; i < 3; i++) {
                ApakJObject *p = apak_jniNewInstance("android/media/MediaCodecInfo$CodecProfileLevel");
                if (!p) continue;
                setInt(p, "profile", profiles[i]);
                setInt(p, "level", 0x800); /* AVCLevel4 */
                apak_jniArraySet(pl, i, p);
            }
            mcSetFieldObj(o, "profileLevels", pl);
        }
        mcSetFieldObj(o, "colorFormats", apak_jniNewIntArray(color, 4));
    }
    return o;
}
static int mcInfoKind(ApakJObject *o) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (o && apak_jniFieldGet(o, "mKind", &v) == 0) return v.i;
    return 0;
}
IMPL(mcci_name) { RETS(mcInfoKind(c->self) ? "OMX.androidrt.aac.decoder" : "OMX.androidrt.avc.decoder"); }
IMPL(mcci_types) {
    ApakJObject *a = apak_jniNewArray('L', 1, "java/lang/String");
    if (a) apak_jniArraySet(a, 0, apak_jniNewString(mcInfoKind(c->self) ? "audio/mp4a-latm" : "video/avc"));
    RETO(a);
}
IMPL(mcci_caps) { RETO(mcNewCapabilities(mcInfoKind(c->self))); }
IMPL(mcci_named) { RETZ(1); }
static const ApakJMethodDef kMediaCodecInfo[] = {
    M("isEncoder", "()Z", act_false),
    M("isSoftwareOnly", "()Z", act_true),
    M("isHardwareAccelerated", "()Z", act_false),
    M("isAlias", "()Z", act_false),
    M("getName", "()Ljava/lang/String;", mcci_name),
    M("getSupportedTypes", "()[Ljava/lang/String;", mcci_types),
    M("getCapabilitiesForType", "(Ljava/lang/String;)Landroid/media/MediaCodecInfo$CodecCapabilities;", mcci_caps),
    END,
};
static const ApakJFieldDef kMediaCodecInfoFields[] = {
    F("mKind", "I"), MCFI("COLOR_FormatSurface"), FEND,
};

/* Capabilities and the Range objects ExoPlayer reads them through. */
IMPL(mcap_isFormatSupported) {
    ApakJObject *fmt = ARG(0);
    if (!fmt) { RETZ(0); return; }
    if (mcInfoKind(c->self)) {
        const char *mime = mcFmtGetString(fmt, "mime");
        int rate = mcFmtGetInt(fmt, "sample-rate", 0);
        int ch = mcFmtGetInt(fmt, "channel-count", 0);
        if (!mime || strcmp(mime, "audio/mp4a-latm") != 0) { RETZ(0); return; }
        if (rate > 0 && (rate < 8000 || rate > 48000)) { RETZ(0); return; }
        if (ch > 0 && ch > 2) { RETZ(0); return; }
        RETZ(1);
    } else {
        const char *mime = mcFmtGetString(fmt, "mime");
        int w = mcFmtGetInt(fmt, "width", 0), h = mcFmtGetInt(fmt, "height", 0);
        if (!mime || strcmp(mime, "video/avc") != 0) { RETZ(0); return; }
        if (w > 0 && h > 0 && (w > 1280 || h > 1280 || (long long)w * h > 1280LL * 720LL)) { RETZ(0); return; }
        RETZ(1);
    }
}
IMPL(mcap_false) { RETZ(0); }
IMPL(mcap_maxInstances) { RETI(2); }
IMPL(mcap_video) {
    if (mcInfoKind(c->self)) { RETO(NULL); return; }
    RETO(apak_jniNewInstance("android/media/MediaCodecInfo$VideoCapabilities"));
}
IMPL(mcap_audio) {
    if (!mcInfoKind(c->self)) { RETO(NULL); return; }
    RETO(apak_jniNewInstance("android/media/MediaCodecInfo$AudioCapabilities"));
}
static const ApakJMethodDef kCodecCapabilities[] = {
    M("isFormatSupported", "(Landroid/media/MediaFormat;)Z", mcap_isFormatSupported),
    M("isFeatureSupported", "(Ljava/lang/String;)Z", mcap_false),
    M("isFeatureRequired", "(Ljava/lang/String;)Z", mcap_false),
    M("getMaxSupportedInstances", "()I", mcap_maxInstances),
    M("getVideoCapabilities", "()Landroid/media/MediaCodecInfo$VideoCapabilities;", mcap_video),
    M("getAudioCapabilities", "()Landroid/media/MediaCodecInfo$AudioCapabilities;", mcap_audio),
    END,
};
static const ApakJFieldDef kCodecCapabilitiesFields[] = {
    F("profileLevels", "[Landroid/media/MediaCodecInfo$CodecProfileLevel;"),
    F("colorFormats", "[I"), F("maxSupportedInstances", "I"), F("mKind", "I"),
    MCFI("COLOR_FormatSurface"), MCFI("COLOR_FormatYUV420Flexible"),
    MCFI("COLOR_FormatYUV420Planar"), MCFI("COLOR_FormatYUV420SemiPlanar"),
    MCFI("COLOR_FormatYUV420PackedPlanar"), MCFI("COLOR_FormatYUV420PackedSemiPlanar"),
    MCFI("COLOR_TI_FormatYUV420PackedSemiPlanar"),
    MCFS("FEATURE_AdaptivePlayback"), MCFS("FEATURE_SecurePlayback"),
    MCFS("FEATURE_TunneledPlayback"), MCFS("FEATURE_DynamicTimestamp"),
    MCFS("FEATURE_FrameParsing"), MCFS("FEATURE_MultipleFrames"),
    MCFS("FEATURE_PartialFrame"), MCFS("FEATURE_LowLatency"), FEND,
};
static const ApakJMethodDef kCodecProfileLevel[] = { M("<init>", "()V", obj_noop), END };
static const ApakJFieldDef kCodecProfileLevelFields[] = {
    F("profile", "I"), F("level", "I"),
    MCFI("AVCProfileBaseline"), MCFI("AVCProfileMain"), MCFI("AVCProfileExtended"),
    MCFI("AVCProfileHigh"), MCFI("AVCProfileHigh10"), MCFI("AVCProfileHigh422"),
    MCFI("AVCProfileHigh444"), MCFI("AVCLevel1"), MCFI("AVCLevel1b"), MCFI("AVCLevel11"),
    MCFI("AVCLevel12"), MCFI("AVCLevel13"), MCFI("AVCLevel2"), MCFI("AVCLevel21"),
    MCFI("AVCLevel22"), MCFI("AVCLevel3"), MCFI("AVCLevel31"), MCFI("AVCLevel32"),
    MCFI("AVCLevel4"), MCFI("AVCLevel41"), MCFI("AVCLevel42"), MCFI("AVCLevel5"),
    MCFI("AVCLevel51"), MCFI("AVCLevel52"),
    MCFI("HEVCProfileMain"), MCFI("HEVCProfileMain10"), MCFI("HEVCLevel1"),
    MCFI("HEVCLevel2"), MCFI("HEVCLevel3"), MCFI("HEVCLevel4"), MCFI("HEVCLevel5"),
    MCFI("VP9Profile0"), MCFI("VP9Level1"), FEND,
};
IMPL(mvc_isSizeSupported) {
    int w = c->args[0].i, h = c->args[1].i;
    RETZ(w > 0 && h > 0 && w <= 1280 && h <= 1280 && (long long)w * h <= 1280LL * 720LL);
}
IMPL(mvc_widths) { RETO(mcNewRange(16, 1280)); }
IMPL(mvc_heights) { RETO(mcNewRange(16, 1280)); }
IMPL(mvc_rates) { RETO(mcNewRange(1, 60)); }
IMPL(mvc_bitrate) { RETO(mcNewRange(1, 20000000)); }
IMPL(mvc_align16) { RETI(16); }
IMPL(mvc_align2) { RETI(2); }
IMPL(mvc_ratesFor) { RETO(mcNewRange(1, 60)); }
IMPL(mvc_areSizeRateSupported) {
    int w = (int)c->args[0].d, h = (int)c->args[1].d;
    double fps = c->args[2].d;
    RETZ(w > 0 && h > 0 && w <= 1280 && h <= 1280 && (long long)w * h <= 1280LL * 720LL && fps >= 1.0 && fps <= 60.0);
}
static const ApakJMethodDef kVideoCapabilities[] = {
    M("isSizeSupported", "(II)Z", mvc_isSizeSupported),
    M("getSupportedWidths", "()Landroid/util/Range;", mvc_widths),
    M("getSupportedHeights", "()Landroid/util/Range;", mvc_heights),
    M("getSupportedFrameRates", "()Landroid/util/Range;", mvc_rates),
    M("getSupportedFrameRatesFor", "(II)Landroid/util/Range;", mvc_ratesFor),
    M("getAchievableFrameRatesFor", "(II)Landroid/util/Range;", mvc_ratesFor),
    M("areSizeAndRateSupported", "(DDD)Z", mvc_areSizeRateSupported),
    M("getBitrateRange", "()Landroid/util/Range;", mvc_bitrate),
    M("getWidthAlignment", "()I", mvc_align16),
    M("getHeightAlignment", "()I", mvc_align2),
    END,
};
IMPL(mac_isFormatSupported) {
    ApakJObject *fmt = ARG(0);
    const char *mime;
    int rate, ch;
    if (!fmt) { RETZ(0); return; }
    mime = mcFmtGetString(fmt, "mime");
    if (mime && strcmp(mime, "audio/mp4a-latm") != 0) { RETZ(0); return; }
    rate = mcFmtGetInt(fmt, "sample-rate", 0);
    ch = mcFmtGetInt(fmt, "channel-count", 0);
    if (rate > 0 && (rate < 8000 || rate > 48000)) { RETZ(0); return; }
    RETZ(ch <= 2);
}
IMPL(mac_isRateSupported) { int r = c->args[0].i; RETZ(r >= 8000 && r <= 48000); }
IMPL(mac_rates) {
    static const int r[8] = {8000, 11025, 16000, 22050, 24000, 32000, 44100, 48000};
    RETO(apak_jniNewIntArray(r, 8));
}
IMPL(mac_channels) {
    static const int ch[2] = {1, 2};
    RETO(apak_jniNewIntArray(ch, 2));
}
IMPL(mac_bitrate) { RETO(mcNewRange(1, 510000)); }
IMPL(mac_maxChannels) { RETI(2); }
static const ApakJMethodDef kAudioCapabilities[] = {
    M("isFormatSupported", "(Landroid/media/MediaFormat;)Z", mac_isFormatSupported),
    M("isSampleRateSupported", "(I)Z", mac_isRateSupported),
    M("getSupportedSampleRates", "()[I", mac_rates),
    M("getSupportedChannelCounts", "()[I", mac_channels),
    M("getBitrateRange", "()Landroid/util/Range;", mac_bitrate),
    M("getMaxInputChannelCount", "()I", mac_maxChannels),
    END,
};
IMPL(mr_getLower) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (c->self && apak_jniFieldGet(c->self, "lower", &v) == 0) { RETO(v.l); return; }
    RETO(NULL);
}
IMPL(mr_getUpper) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (c->self && apak_jniFieldGet(c->self, "upper", &v) == 0) { RETO(v.l); return; }
    RETO(NULL);
}
IMPL(mr_containsObj) { (void)c; RETZ(0); }
static const ApakJMethodDef kRange[] = {
    M("getLower", "()Ljava/lang/Comparable;", mr_getLower),
    M("getUpper", "()Ljava/lang/Comparable;", mr_getUpper),
    M("contains", "(Ljava/lang/Comparable;)Z", mr_containsObj),
    END,
};
static const ApakJFieldDef kRangeFields[] = {
    F("lower", "Ljava/lang/Comparable;"), F("upper", "Ljava/lang/Comparable;"), FEND,
};

/* MediaCodecList: only the two decoders this runtime can actually feed. */
IMPL(mcl_init) { }
IMPL(mcl_count) { RETI(2); }
IMPL(mcl_at) {
    int i = c->args[0].i;
    if (i == 0) { RETO(mcNewCodecInfo(0)); return; }
    if (i == 1) { RETO(mcNewCodecInfo(1)); return; }
    RETO(NULL);
}
IMPL(mcl_infos) {
    ApakJObject *a = apak_jniNewArray('L', 2, "android/media/MediaCodecInfo");
    if (!a) { RETO(NULL); return; }
    apak_jniArraySet(a, 0, mcNewCodecInfo(0));
    apak_jniArraySet(a, 1, mcNewCodecInfo(1));
    RETO(a);
}
IMPL(mcl_find) {
    ApakJObject *fmt = ARG(0);
    const char *mime = fmt ? mcFmtGetString(fmt, "mime") : NULL;
    if (mime && strcmp(mime, "video/avc") == 0) { RETS("OMX.androidrt.avc.decoder"); return; }
    if (mime && strcmp(mime, "audio/mp4a-latm") == 0) { RETS("OMX.androidrt.aac.decoder"); return; }
    RETO(NULL);
}
static const ApakJMethodDef kMediaCodecList[] = {
    M("<init>", "(I)V", mcl_init),
    M("getCodecInfos", "()[Landroid/media/MediaCodecInfo;", mcl_infos),
    S("getCodecCount", "()I", mcl_count),
    M("getCodecCount", "()I", mcl_count),
    S("getCodecInfoAt", "(I)Landroid/media/MediaCodecInfo;", mcl_at),
    M("getCodecInfoAt", "(I)Landroid/media/MediaCodecInfo;", mcl_at),
    S("findDecoderForFormat", "(Landroid/media/MediaFormat;)Ljava/lang/String;", mcl_find),
    M("findDecoderForFormat", "(Landroid/media/MediaFormat;)Ljava/lang/String;", mcl_find),
    END,
};

/* ── MediaCodec: ffmpeg on pipes behind the synchronous codec API ─────── */
#define MC_IN_SLOTS 4
#define MC_OUT_SLOTS 3
#define MC_OUT_BUF_BYTES 16384
#define MC_MAX_INPUT 524288
#define MC_FLAG_CODEC_CONFIG 2
#define MC_FLAG_EOS 4

typedef struct {
    unsigned char *data;
    int len;
    int64_t ptsUs;
    int flags;
} McInSample;
typedef struct {
    unsigned char *data;
    int len;
    int64_t ptsUs;
    int flags;
} McOutData;
typedef struct MediaCodecState {
    pthread_mutex_t mu;
    pthread_cond_t cv;
    int configured, started, stopping, workersStarted;
    int isVideo, isHevc, isAac, isMp3;
    char mime[64];
    int width, height;
    double fps;
    int sampleRate, channels;
    int maxInput;
    unsigned char *csd0;
    int csd0Len;
    unsigned char *csd1;
    int csd1Len;
    ApakJObject *surface;
    ApakJObject *inputFormat;
    ApakJObject *outputFormat;
    ApakJObject *inBufs[MC_IN_SLOTS];
    ApakJObject *outBufs[MC_OUT_SLOTS];
    int inState[MC_IN_SLOTS]; /* 0 free, 1 app holds, 2 queued */
    McInSample inSamples[MC_IN_SLOTS];
    int inOrder[MC_IN_SLOTS];
    int inHead, inCount;
    int outState[MC_OUT_SLOTS]; /* 0 free, 1 ready, 2 dequeued, 3 worker reserved */
    McOutData outData[MC_OUT_SLOTS];
    int outFormatPending;
    pthread_t writerTid, readerTid;
    int writerStarted, readerStarted;
    pid_t pid;
    int inFd, outFd;
    int writerDone, readerDone, sawEod, error;
    int64_t basePtsUs, frameIndex, lastPtsUs, outputFrames;
} MediaCodecState;

static void mcBuffersFree(MediaCodecState *st) {
    int i;
    for (i = 0; i < MC_IN_SLOTS; i++) {
        if (st->inBufs[i]) apak_jniRelease(st->inBufs[i]);
        st->inBufs[i] = NULL;
        free(st->inSamples[i].data);
        memset(&st->inSamples[i], 0, sizeof st->inSamples[i]);
    }
    for (i = 0; i < MC_OUT_SLOTS; i++) {
        if (st->outBufs[i]) apak_jniRelease(st->outBufs[i]);
        st->outBufs[i] = NULL;
        free(st->outData[i].data);
        memset(&st->outData[i], 0, sizeof st->outData[i]);
    }
}
static void mcStopWorker(MediaCodecState *st, int keepStarted);
static void mcStateFreeData(void *p) {
    MediaCodecState *st = (MediaCodecState *)p;
    if (!st) return;
    mcStopWorker(st, 0);
    mcBuffersFree(st);
    if (st->surface) apak_jniRelease(st->surface);
    if (st->inputFormat) apak_jniRelease(st->inputFormat);
    if (st->outputFormat) apak_jniRelease(st->outputFormat);
    free(st->csd0);
    free(st->csd1);
    pthread_cond_destroy(&st->cv);
    pthread_mutex_destroy(&st->mu);
    free(st);
}
static MediaCodecState *mcStateOf(ApakJObject *o, int create) {
    MediaCodecState *st;
    if (!o) return NULL;
    st = (MediaCodecState *)apak_jniPayload(o);
    if (!st && create) {
        st = (MediaCodecState *)calloc(1, sizeof *st);
        if (!st) return NULL;
        pthread_mutex_init(&st->mu, NULL);
        pthread_cond_init(&st->cv, NULL);
        st->inFd = -1;
        st->outFd = -1;
        st->fps = 30.0;
        st->basePtsUs = -1;
        apak_jniSetPayload(o, st, mcStateFreeData);
    }
    return st;
}
static void mcFmtOut(ApakJObject *o, const char *mime, int w, int h) {
    if (!o) return;
    mcFmtOf(o, 1);
    mcFmtSetString(o, "mime", mime);
    mcFmtSetInt(o, "width", w);
    mcFmtSetInt(o, "height", h);
    mcFmtSetInt(o, "color-format", 2130708361);
    mcFmtSetInt(o, "crop-left", 0);
    mcFmtSetInt(o, "crop-top", 0);
    mcFmtSetInt(o, "crop-right", w > 0 ? w - 1 : 0);
    mcFmtSetInt(o, "crop-bottom", h > 0 ? h - 1 : 0);
}
static void mcFmtOutAudio(ApakJObject *o, const char *mime, int rate, int ch) {
    if (!o) return;
    mcFmtOf(o, 1);
    mcFmtSetString(o, "mime", mime);
    mcFmtSetInt(o, "sample-rate", rate);
    mcFmtSetInt(o, "channel-count", ch);
    mcFmtSetInt(o, "pcm-encoding", 2);
}

#if !defined(_WIN32)
static int mcWriteAll(int fd, const void *buf, size_t n) {
    const unsigned char *p = (const unsigned char *)buf;
    while (n > 0) {
        ssize_t w = write(fd, p, n);
        if (w < 0) {
            if (errno == EINTR) continue;
            return -1;
        }
        p += w;
        n -= (size_t)w;
    }
    return 0;
}
static int mcReadExact(int fd, unsigned char *buf, size_t n) {
    size_t got = 0;
    while (got < n) {
        ssize_t r = read(fd, buf + got, n - got);
        if (r < 0) {
            if (errno == EINTR) continue;
            return -1;
        }
        if (r == 0) return got == 0 ? 0 : (int)got;
        got += (size_t)r;
    }
    return (int)got;
}
static pid_t mcStartProcess(const char *const *argv, int *inFd, int *outFd) {
    int pin[2], pout[2];
    pid_t pid;
    if (pipe(pin) != 0) return -1;
    if (pipe(pout) != 0) {
        close(pin[0]);
        close(pin[1]);
        return -1;
    }
    pid = fork();
    if (pid < 0) {
        close(pin[0]); close(pin[1]);
        close(pout[0]); close(pout[1]);
        return -1;
    }
    if (pid == 0) {
        dup2(pin[0], STDIN_FILENO);
        dup2(pout[1], STDOUT_FILENO);
        close(pin[0]); close(pin[1]);
        close(pout[0]); close(pout[1]);
        {
            int devnull = open("/dev/null", O_WRONLY);
            if (devnull >= 0) {
                dup2(devnull, STDERR_FILENO);
                close(devnull);
            }
        }
        execvp(argv[0], (char *const *)argv);
        _exit(127);
    }
    close(pin[0]);
    close(pout[1]);
    *inFd = pin[1];
    *outFd = pout[0];
    return pid;
}
static void mcStopProcess(pid_t pid, int inFd, int outFd) {
    if (pid > 0) kill(pid, SIGKILL);
    if (inFd >= 0) close(inFd);
    if (outFd >= 0) close(outFd);
    if (pid > 0) waitpid(pid, NULL, 0);
}
#else
static pid_t mcStartProcess(const char *const *argv, int *inFd, int *outFd) {
    (void)argv; (void)inFd; (void)outFd;
    return -1;
}
static void mcStopProcess(pid_t pid, int inFd, int outFd) {
    (void)pid; (void)inFd; (void)outFd;
}
#endif

static int mcAnnexBStart(const unsigned char *d, int n) {
    return n >= 3 && d[0] == 0 && d[1] == 0 && (d[2] == 1 || (n >= 4 && d[2] == 0 && d[3] == 1));
}
static int mcAvccValid(const unsigned char *d, int n, int lenSize) {
    int at = 0;
    if (lenSize <= 0 || n <= 0) return 0;
    while (at + lenSize <= n) {
        int i, len = 0;
        for (i = 0; i < lenSize; i++) len = (len << 8) | d[at + i];
        at += lenSize;
        if (len <= 0 || at + len > n) return 0;
        at += len;
    }
    return at == n;
}
static int mcWriteAnnexB(int fd, const unsigned char *d, int n, int isHevc) {
    static const unsigned char sc[4] = {0, 0, 0, 1};
    int lenSize = 0;
    int at = 0;
    (void)isHevc;
    if (n <= 0) return 0;
    if (mcAnnexBStart(d, n)) return mcWriteAll(fd, d, (size_t)n);
    if (mcAvccValid(d, n, 4)) lenSize = 4;
    else if (mcAvccValid(d, n, 2)) lenSize = 2;
    else if (mcAvccValid(d, n, 1)) lenSize = 1;
    if (!lenSize) {
        if (mcWriteAll(fd, sc, 4) != 0) return -1;
        return mcWriteAll(fd, d, (size_t)n);
    }
    while (at + lenSize <= n) {
        int i, len = 0;
        for (i = 0; i < lenSize; i++) len = (len << 8) | d[at + i];
        at += lenSize;
        if (len <= 0 || at + len > n) break;
        if (mcWriteAll(fd, sc, 4) != 0) return -1;
        if (mcWriteAll(fd, d + at, (size_t)len) != 0) return -1;
        at += len;
    }
    return 0;
}
static int mcWriteCsdVideo(int fd, const unsigned char *d, int n) {
    static const unsigned char sc[4] = {0, 0, 0, 1};
    if (!d || n <= 0) return 0;
    if (mcAnnexBStart(d, n)) return mcWriteAll(fd, d, (size_t)n);
    if (d[0] == 1 && n >= 7) {
        int at = 5, i, j;
        int nsps = d[at++] & 0x1f;
        for (i = 0; i < nsps && at + 2 <= n; i++) {
            int len = (d[at] << 8) | d[at + 1];
            at += 2;
            if (len < 0 || at + len > n) return 0;
            if (mcWriteAll(fd, sc, 4) != 0 || mcWriteAll(fd, d + at, (size_t)len) != 0) return -1;
            at += len;
        }
        if (at < n) {
            int npps = d[at++];
            for (j = 0; j < npps && at + 2 <= n; j++) {
                int len = (d[at] << 8) | d[at + 1];
                at += 2;
                if (len < 0 || at + len > n) return 0;
                if (mcWriteAll(fd, sc, 4) != 0 || mcWriteAll(fd, d + at, (size_t)len) != 0) return -1;
                at += len;
            }
        }
        return 0;
    }
    if (mcWriteAll(fd, sc, 4) != 0) return -1;
    return mcWriteAll(fd, d, (size_t)n);
}
static void mcAdtsParams(const unsigned char *csd, int csdLen, int *aot, int *sfi, int *ch) {
    int sr = 48000;
    *aot = 2;
    *ch = 2;
    if (csd && csdLen >= 7 && csd[0] == 0xff && (csd[1] & 0xf0) == 0xf0) {
        *aot = ((csd[2] >> 6) & 3) + 1;
        *sfi = (csd[2] >> 2) & 0x0f;
        *ch = ((csd[2] & 1) << 2) | ((csd[3] >> 6) & 3);
        return;
    }
    if (csd && csdLen >= 2) {
        int asc = (csd[0] << 8) | csd[1];
        int profile = (asc >> 11) & 0x1f;
        int idx = (asc >> 7) & 0x0f;
        int chc = (asc >> 3) & 0x07;
        if (profile >= 1 && profile <= 4) *aot = profile;
        if (chc > 0 && chc <= 7) *ch = chc;
        if (idx < 13) {
            static const int rates[13] = {96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350};
            sr = rates[idx];
        }
    }
    *sfi = 3;
    {
        static const int rates[13] = {96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350};
        int i;
        for (i = 0; i < 13; i++) if (rates[i] == sr) { *sfi = i; break; }
    }
}
static int mcWriteAAC(int fd, const unsigned char *d, int n, const unsigned char *csd, int csdLen) {
    int aot = 2, sfi = 3, ch = 2;
    int len = n + 7;
    unsigned char h[7];
    if (n <= 0) return 0;
    mcAdtsParams(csd, csdLen, &aot, &sfi, &ch);
    h[0] = 0xff;
    h[1] = 0xf1;
    h[2] = (unsigned char)((((aot - 1) & 3) << 6) | (sfi << 2) | ((ch >> 2) & 1));
    h[3] = (unsigned char)(((ch & 3) << 6) | ((len >> 11) & 3));
    h[4] = (unsigned char)((len >> 3) & 0xff);
    h[5] = (unsigned char)(((len & 7) << 5) | 0x1f);
    h[6] = 0xfc;
    if (mcWriteAll(fd, h, 7) != 0) return -1;
    return mcWriteAll(fd, d, (size_t)n);
}

/* Wait for a free output slot. Called with st->mu held; returns -1 when the
 * codec is stopping. The returned slot is marked reserved (3). */
static int mcWaitOutSlot(MediaCodecState *st) {
    for (;;) {
        int i;
        if (st->stopping) return -1;
        for (i = 0; i < MC_OUT_SLOTS; i++) {
            if (st->outState[i] == 0) {
                st->outState[i] = 3;
                return i;
            }
        }
        pthread_cond_wait(&st->cv, &st->mu);
    }
}
static void *mcWriterThread(void *arg) {
    MediaCodecState *st = (MediaCodecState *)arg;
    int nalCsdDone = 0;
    for (;;) {
        int idx = -1;
        McInSample s;
        pthread_mutex_lock(&st->mu);
        while (!st->stopping && st->inCount <= 0) pthread_cond_wait(&st->cv, &st->mu);
        if (st->stopping) { pthread_mutex_unlock(&st->mu); break; }
        idx = st->inOrder[st->inHead];
        st->inHead = (st->inHead + 1) % MC_IN_SLOTS;
        st->inCount--;
        s = st->inSamples[idx];
        memset(&st->inSamples[idx], 0, sizeof st->inSamples[idx]);
        pthread_mutex_unlock(&st->mu);

        if (s.flags & MC_FLAG_EOS) {
            pthread_mutex_lock(&st->mu);
            st->sawEod = 1;
            if (st->inFd >= 0 && st->inFd != st->outFd) {
                close(st->inFd);
                st->inFd = -1;
            }
            pthread_mutex_unlock(&st->mu);
            free(s.data);
            pthread_mutex_lock(&st->mu);
            st->inState[idx] = 0;
            pthread_cond_broadcast(&st->cv);
            pthread_mutex_unlock(&st->mu);
            continue;
        }
        if (st->inFd < 0) {
            free(s.data);
            pthread_mutex_lock(&st->mu);
            st->inState[idx] = 0;
            pthread_cond_broadcast(&st->cv);
            pthread_mutex_unlock(&st->mu);
            continue;
        }
        if (st->isVideo) {
            int rc = 0;
            if (!nalCsdDone && st->csd0 && st->csd0Len > 0) {
                rc = mcWriteCsdVideo(st->inFd, st->csd0, st->csd0Len);
                if (st->csd1 && st->csd1Len > 0) rc = mcWriteCsdVideo(st->inFd, st->csd1, st->csd1Len);
                nalCsdDone = 1;
            }
            if (rc == 0 && !(s.flags & MC_FLAG_CODEC_CONFIG))
                rc = mcWriteAnnexB(st->inFd, s.data, s.len, st->isHevc);
            else if (rc == 0 && (s.flags & MC_FLAG_CODEC_CONFIG) && !nalCsdDone) {
                rc = mcWriteAnnexB(st->inFd, s.data, s.len, st->isHevc);
                nalCsdDone = 1;
            }
            if (rc == 0) {
                pthread_mutex_lock(&st->mu);
                if (st->basePtsUs < 0 && !(s.flags & MC_FLAG_CODEC_CONFIG)) st->basePtsUs = s.ptsUs;
                pthread_mutex_unlock(&st->mu);
            } else {
                pthread_mutex_lock(&st->mu);
                st->error = 1;
                pthread_mutex_unlock(&st->mu);
            }
        } else if (st->isAac) {
            int rc = 0;
            if (!(s.flags & MC_FLAG_CODEC_CONFIG))
                rc = mcWriteAAC(st->inFd, s.data, s.len, st->csd0, st->csd0Len);
            if (rc == 0) {
                pthread_mutex_lock(&st->mu);
                if (st->basePtsUs < 0 && !(s.flags & MC_FLAG_CODEC_CONFIG)) st->basePtsUs = s.ptsUs;
                pthread_mutex_unlock(&st->mu);
            } else {
                pthread_mutex_lock(&st->mu);
                st->error = 1;
                pthread_mutex_unlock(&st->mu);
            }
        } else if (st->isMp3) {
            if (mcWriteAll(st->inFd, s.data, (size_t)s.len) == 0) {
                pthread_mutex_lock(&st->mu);
                if (st->basePtsUs < 0) st->basePtsUs = s.ptsUs;
                pthread_mutex_unlock(&st->mu);
            }
        }
        free(s.data);
        pthread_mutex_lock(&st->mu);
        st->inState[idx] = 0;
        pthread_cond_broadcast(&st->cv);
        pthread_mutex_unlock(&st->mu);
    }
    pthread_mutex_lock(&st->mu);
    st->writerDone = 1;
    pthread_cond_broadcast(&st->cv);
    pthread_mutex_unlock(&st->mu);
    return NULL;
}
static void *mcReaderThread(void *arg) {
    MediaCodecState *st = (MediaCodecState *)arg;
    int fd;
    pthread_mutex_lock(&st->mu);
    fd = st->outFd;
    if (fd < 0) {
        st->readerDone = 1;
        pthread_cond_broadcast(&st->cv);
        pthread_mutex_unlock(&st->mu);
        return NULL;
    }
    pthread_mutex_unlock(&st->mu);

    if (st->isVideo) {
        int frameBytes = st->width * st->height * 4;
        unsigned char *frame = (unsigned char *)malloc((size_t)(frameBytes > 0 ? frameBytes : 1));
        while (frame) {
            int r;
            int slot;
            double fps = st->fps > 0.0 ? st->fps : 30.0;
            if (frameBytes <= 0) break;
            r = mcReadExact(fd, frame, (size_t)frameBytes);
            if (r != frameBytes) break;
            pthread_mutex_lock(&st->mu);
            slot = mcWaitOutSlot(st);
            if (slot < 0) { pthread_mutex_unlock(&st->mu); break; }
            if (st->basePtsUs < 0) st->basePtsUs = 0;
            st->outData[slot].data = frame;
            st->outData[slot].len = frameBytes;
            st->outData[slot].ptsUs = st->basePtsUs + (int64_t)((double)st->frameIndex * 1000000.0 / fps);
            st->outData[slot].flags = 0;
            st->lastPtsUs = st->outData[slot].ptsUs;
            st->frameIndex++;
            st->outState[slot] = 1;
            pthread_cond_broadcast(&st->cv);
            pthread_mutex_unlock(&st->mu);
            frame = (unsigned char *)malloc((size_t)frameBytes);
            if (!frame) break;
            (void)r;
        }
        free(frame);
        pthread_mutex_lock(&st->mu);
        if (!st->stopping) {
            int slot = mcWaitOutSlot(st);
            if (slot >= 0) {
                st->outData[slot].data = NULL;
                st->outData[slot].len = 0;
                st->outData[slot].ptsUs = st->lastPtsUs + (int64_t)(1000000.0 / (st->fps > 0.0 ? st->fps : 30.0));
                st->outData[slot].flags = MC_FLAG_EOS;
                st->outState[slot] = 1;
                pthread_cond_broadcast(&st->cv);
            }
        }
        pthread_mutex_unlock(&st->mu);
    } else {
        int align = (st->channels > 0 ? st->channels : 2) * 2;
        int chunk = MC_OUT_BUF_BYTES - (MC_OUT_BUF_BYTES % align);
        unsigned char *buf = (unsigned char *)malloc((size_t)chunk);
        if (chunk < align) chunk = align;
        {
            int have = 0;
            while (buf) {
                int n;
                int slot;
                unsigned char *copy;
                int frames;
                if (have < chunk) {
#if !defined(_WIN32)
                    do { n = (int)read(fd, buf + have, (size_t)(chunk - have)); } while (n < 0 && errno == EINTR);
#else
                    n = -1;
#endif
                    if (n <= 0) break;
                    have += n;
                }
                frames = have / align;
                if (frames <= 0) continue;
                n = frames * align;
                copy = (unsigned char *)malloc((size_t)n);
                if (!copy) break;
                memcpy(copy, buf, (size_t)n);
                if (have > n) memmove(buf, buf + n, (size_t)(have - n));
                have -= n;
                pthread_mutex_lock(&st->mu);
                slot = mcWaitOutSlot(st);
                if (slot < 0) {
                    pthread_mutex_unlock(&st->mu);
                    free(copy);
                    break;
                }
                if (st->basePtsUs < 0) st->basePtsUs = 0;
                st->outData[slot].data = copy;
                st->outData[slot].len = n;
                st->outData[slot].ptsUs = st->basePtsUs + (int64_t)(st->outputFrames * 1000000LL / (st->sampleRate > 0 ? st->sampleRate : 48000));
                st->outData[slot].flags = 0;
                st->lastPtsUs = st->outData[slot].ptsUs;
                st->outputFrames += frames;
                st->outState[slot] = 1;
                pthread_cond_broadcast(&st->cv);
                pthread_mutex_unlock(&st->mu);
            }
        }
        free(buf);
        pthread_mutex_lock(&st->mu);
        if (!st->stopping) {
            int slot = mcWaitOutSlot(st);
            if (slot >= 0) {
                st->outData[slot].data = NULL;
                st->outData[slot].len = 0;
                st->outData[slot].ptsUs = st->lastPtsUs;
                st->outData[slot].flags = MC_FLAG_EOS;
                st->outState[slot] = 1;
                pthread_cond_broadcast(&st->cv);
            }
        }
        pthread_mutex_unlock(&st->mu);
    }
    pthread_mutex_lock(&st->mu);
    st->readerDone = 1;
    pthread_cond_broadcast(&st->cv);
    pthread_mutex_unlock(&st->mu);
    return NULL;
}


static int mcWaitCondMs(pthread_cond_t *cv, pthread_mutex_t *mu, int64_t timeoutUs) {
    struct timespec ts;
    if (timeoutUs < 0) {
        pthread_cond_wait(cv, mu);
        return 1;
    }
    if (timeoutUs == 0) return 0;
#if defined(CLOCK_REALTIME)
    clock_gettime(CLOCK_REALTIME, &ts);
#else
    ts.tv_sec = time(NULL);
    ts.tv_nsec = 0;
#endif
    ts.tv_sec += (time_t)(timeoutUs / 1000000LL);
    ts.tv_nsec += (long)((timeoutUs % 1000000LL) * 1000LL);
    if (ts.tv_nsec >= 1000000000L) {
        ts.tv_sec++;
        ts.tv_nsec -= 1000000000L;
    }
    return pthread_cond_timedwait(cv, mu, &ts) == 0;
}
static int mcBuildWorker(MediaCodecState *st) {
    const char *ff = apak_videoTool();
    const char *argv[32];
    int n = 0;
    char fb[16], sb[16], rb[16], cb[16], vb[64];
    pthread_mutex_lock(&st->mu);
    if (!st->configured || !st->started || st->workersStarted || st->stopping) {
        pthread_mutex_unlock(&st->mu);
        return 0;
    }
    st->writerDone = st->readerDone = st->sawEod = st->error = 0;
    st->basePtsUs = -1;
    st->frameIndex = 0;
    st->outputFrames = 0;
    st->lastPtsUs = 0;
    st->inHead = 0;
    st->inCount = 0;
    st->outFormatPending = 1;
    st->inFd = -1;
    st->outFd = -1;
    st->pid = 0;
    pthread_mutex_unlock(&st->mu);
    if (!ff || !*ff) ff = "ffmpeg";
    argv[n++] = ff;
    argv[n++] = "-nostdin";
    argv[n++] = "-v";
    argv[n++] = "error";
    argv[n++] = "-f";
    if (st->isVideo) {
        argv[n++] = st->isHevc ? "hevc" : "h264";
        argv[n++] = "-i";
        argv[n++] = "pipe:0";
        argv[n++] = "-vsync";
        argv[n++] = "0";
        argv[n++] = "-an";
        argv[n++] = "-vf";
        snprintf(vb, sizeof vb, "scale=%d:%d:flags=fast_bilinear", st->width, st->height);
        argv[n++] = vb;
        argv[n++] = "-pix_fmt";
        argv[n++] = "rgba";
        argv[n++] = "-f";
        argv[n++] = "rawvideo";
        argv[n++] = "pipe:1";
    } else {
        argv[n++] = st->isAac ? "aac" : (st->isMp3 ? "mp3" : "aac");
        argv[n++] = "-i";
        argv[n++] = "pipe:0";
        argv[n++] = "-vn";
        argv[n++] = "-ac";
        snprintf(cb, sizeof cb, "%d", st->channels > 0 ? st->channels : 2);
        argv[n++] = cb;
        argv[n++] = "-ar";
        snprintf(rb, sizeof rb, "%d", st->sampleRate > 0 ? st->sampleRate : 48000);
        argv[n++] = rb;
        argv[n++] = "-f";
        argv[n++] = "s16le";
        argv[n++] = "-acodec";
        argv[n++] = "pcm_s16le";
        argv[n++] = "pipe:1";
    }
    argv[n] = NULL;
    (void)fb; (void)sb;
#if !defined(_WIN32)
    {
        pid_t pid;
        int inFd = -1, outFd = -1;
#ifdef SIGPIPE
        signal(SIGPIPE, SIG_IGN);
#endif
        pid = mcStartProcess(argv, &inFd, &outFd);
        if (pid <= 0) {
            pthread_mutex_lock(&st->mu);
            st->error = 1;
            st->started = 0;
            st->writerDone = st->readerDone = 1;
            pthread_cond_broadcast(&st->cv);
            pthread_mutex_unlock(&st->mu);
            return -1;
        }
        pthread_mutex_lock(&st->mu);
        st->pid = pid;
        st->inFd = inFd;
        st->outFd = outFd;
        st->workersStarted = 1;
        if (pthread_create(&st->writerTid, NULL, mcWriterThread, st) == 0) st->writerStarted = 1;
        if (pthread_create(&st->readerTid, NULL, mcReaderThread, st) == 0) st->readerStarted = 1;
        if (!st->writerStarted) st->writerDone = 1;
        if (!st->readerStarted) st->readerDone = 1;
        pthread_mutex_unlock(&st->mu);
        return 0;
    }
#else
    pthread_mutex_lock(&st->mu);
    st->error = 1;
    st->writerDone = st->readerDone = 1;
    pthread_cond_broadcast(&st->cv);
    pthread_mutex_unlock(&st->mu);
    return -1;
#endif
}
static void mcStopWorker(MediaCodecState *st, int keepStarted) {
    pthread_t wt, rt;
    int wok = 0, rok = 0;
    pid_t pid;
    int i;
    if (!st) return;
    pthread_mutex_lock(&st->mu);
    st->stopping = 1;
    pid = st->pid;
    if (st->writerStarted) { wt = st->writerTid; wok = 1; }
    if (st->readerStarted) { rt = st->readerTid; rok = 1; }
    pthread_cond_broadcast(&st->cv);
    pthread_mutex_unlock(&st->mu);
#if !defined(_WIN32)
    if (pid > 0) {
        kill(pid, SIGKILL);
        waitpid(pid, NULL, 0);
    }
#endif
    if (wok) pthread_join(wt, NULL);
    if (rok) pthread_join(rt, NULL);
    pthread_mutex_lock(&st->mu);
    st->writerStarted = st->readerStarted = 0;
    st->workersStarted = 0;
    st->pid = 0;
    if (st->inFd >= 0) { close(st->inFd); st->inFd = -1; }
    if (st->outFd >= 0) { close(st->outFd); st->outFd = -1; }
    for (i = 0; i < MC_IN_SLOTS; i++) {
        free(st->inSamples[i].data);
        memset(&st->inSamples[i], 0, sizeof st->inSamples[i]);
        st->inState[i] = 0;
    }
    for (i = 0; i < MC_OUT_SLOTS; i++) {
        free(st->outData[i].data);
        memset(&st->outData[i], 0, sizeof st->outData[i]);
        st->outState[i] = 0;
    }
    st->inHead = 0;
    st->inCount = 0;
    st->writerDone = st->readerDone = 0;
    st->sawEod = st->error = 0;
    st->stopping = 0;
    st->sawEod = 0;
    st->basePtsUs = -1;
    st->frameIndex = st->outputFrames = 0;
    st->lastPtsUs = 0;
    st->outFormatPending = 0;
    if (!keepStarted) st->started = 0;
    pthread_mutex_unlock(&st->mu);
}
static void mcAllocBuffers(MediaCodecState *st) {
    int i;
    int outCap = st->isVideo ? 16 : MC_OUT_BUF_BYTES;
    for (i = 0; i < MC_IN_SLOTS; i++) {
        if (!st->inBufs[i]) {
            ApakJObject *b = bufNew(st->maxInput > 0 ? st->maxInput : MC_MAX_INPUT, NULL, 1);
            st->inBufs[i] = b ? apak_jniRetain(b) : NULL;
            st->inState[i] = 0;
        }
    }
    for (i = 0; i < MC_OUT_SLOTS; i++) {
        if (!st->outBufs[i]) {
            ApakJObject *b = bufNew(outCap, NULL, 1);
            st->outBufs[i] = b ? apak_jniRetain(b) : NULL;
            st->outState[i] = 0;
        }
    }
}
static void mcReleaseStateObjects(MediaCodecState *st) {
    if (st->surface) { apak_jniRelease(st->surface); st->surface = NULL; }
    if (st->inputFormat) { apak_jniRelease(st->inputFormat); st->inputFormat = NULL; }
    if (st->outputFormat) { apak_jniRelease(st->outputFormat); st->outputFormat = NULL; }
    free(st->csd0); st->csd0 = NULL; st->csd0Len = 0;
    free(st->csd1); st->csd1 = NULL; st->csd1Len = 0;
    mcBuffersFree(st);
}

IMPL(mc_ctor) { mcStateOf(c->self, 1); }
IMPL(mc_createDecoder) {
    const char *mime = ARGS(0);
    ApakJObject *o;
    MediaCodecState *st;
    if (!mime) { RETO(NULL); return; }
    if (strcmp(mime, "video/avc") != 0 && strcmp(mime, "audio/mp4a-latm") != 0) { RETO(NULL); return; }
    o = apak_jniNewInstance("android/media/MediaCodec");
    st = o ? mcStateOf(o, 1) : NULL;
    if (st) {
        snprintf(st->mime, sizeof st->mime, "%s", mime);
        st->isVideo = strcmp(mime, "video/avc") == 0;
        st->isAac = strcmp(mime, "audio/mp4a-latm") == 0;
        st->fps = 30.0;
    }
    RETO(o);
}
IMPL(mc_createByName) {
    const char *name = ARGS(0);
    ApakJObject *o;
    MediaCodecState *st;
    int video;
    if (!name) { RETO(NULL); return; }
    if (!strstr(name, "avc") && !strstr(name, "aac")) { RETO(NULL); return; }
    video = strstr(name, "avc") != NULL;
    o = apak_jniNewInstance("android/media/MediaCodec");
    st = o ? mcStateOf(o, 1) : NULL;
    if (st) {
        snprintf(st->mime, sizeof st->mime, "%s", video ? "video/avc" : "audio/mp4a-latm");
        st->isVideo = video;
        st->isAac = !video;
        st->fps = 30.0;
    }
    RETO(o);
}
IMPL(mc_configure) {
    MediaCodecState *st = mcStateOf(c->self, 1);
    ApakJObject *fmt = ARG(0);
    const char *mime;
    const unsigned char *csd;
    int csdLen = 0;
    if (!st || !fmt) return;
    if (st->workersStarted) mcStopWorker(st, 0);
    mcReleaseStateObjects(st);
    mime = mcFmtGetString(fmt, "mime");
    if (!mime) mime = "video/avc";
    snprintf(st->mime, sizeof st->mime, "%s", mime);
    st->isHevc = strstr(mime, "hevc") || strstr(mime, "h265") || strstr(mime, "hevc") != NULL;
    st->isAac = strcmp(mime, "audio/mp4a-latm") == 0 || strstr(mime, "aac") != NULL;
    st->isMp3 = strstr(mime, "mpeg") != NULL;
    st->isVideo = !(st->isAac || st->isMp3 || strncmp(mime, "audio/", 6) == 0);
    st->maxInput = mcFmtGetInt(fmt, "max-input-size", 0);
    if (st->maxInput < 65536 || st->maxInput > MC_MAX_INPUT) st->maxInput = MC_MAX_INPUT;
    if (st->isVideo) {
        int w = mcFmtGetInt(fmt, "width", 0), h = mcFmtGetInt(fmt, "height", 0);
        double fps = mcFmtGetFloat(fmt, "frame-rate", (float)mcFmtGetInt(fmt, "frame-rate", 30));
        if (w <= 0 || h <= 0) { w = 640; h = 360; }
        if (w > 1280 || h > 1280 || (long long)w * h > 1280LL * 720LL) {
            double k = 1.0;
            if (w > 1280) k = 1280.0 / (double)w;
            if (h > 1280 && 1280.0 / (double)h < k) k = 1280.0 / (double)h;
            if ((long long)w * h > 1280LL * 720LL) {
                double k2 = sqrt(921600.0 / ((double)w * (double)h));
                if (k2 < k) k = k2;
            }
            w = (int)(w * k) & ~1;
            h = (int)(h * k) & ~1;
            if (w < 16) w = 16;
            if (h < 16) h = 16;
        }
        st->width = w;
        st->height = h;
        if (fps < 1.0 || fps > 120.0) fps = 30.0;
        st->fps = fps;
        st->sampleRate = 0;
        st->channels = 0;
    } else {
        int rate = mcFmtGetInt(fmt, "sample-rate", 0);
        int ch = mcFmtGetInt(fmt, "channel-count", 0);
        if (rate < 8000 || rate > 48000) rate = 44100;
        if (ch < 1 || ch > 2) ch = 2;
        st->sampleRate = rate;
        st->channels = ch;
        st->width = st->height = 0;
        st->fps = 30.0;
    }
    csd = mcFmtGetBuffer(fmt, "csd-0", &csdLen);
    if (csd && csdLen > 0) {
        st->csd0 = (unsigned char *)malloc((size_t)csdLen);
        if (st->csd0) { memcpy(st->csd0, csd, (size_t)csdLen); st->csd0Len = csdLen; }
    }
    csd = mcFmtGetBuffer(fmt, "csd-1", &csdLen);
    if (csd && csdLen > 0) {
        st->csd1 = (unsigned char *)malloc((size_t)csdLen);
        if (st->csd1) { memcpy(st->csd1, csd, (size_t)csdLen); st->csd1Len = csdLen; }
    }
    st->inputFormat = apak_jniRetain(fmt);
    st->surface = ARG(1) ? apak_jniRetain(ARG(1)) : NULL;
    {
        ApakJObject *of = apak_jniNewInstance("android/media/MediaFormat");
        if (of) {
            if (st->isVideo) mcFmtOut(of, mime, st->width, st->height);
            else mcFmtOutAudio(of, mime, st->sampleRate, st->channels);
            st->outputFormat = apak_jniRetain(of);
        }
    }
    st->configured = 1;
    st->started = 0;
    mcAllocBuffers(st);
}
IMPL(mc_start) {
    MediaCodecState *st = mcStateOf(c->self, 1);
    if (!st || !st->configured) return;
    pthread_mutex_lock(&st->mu);
    st->started = 1;
    st->stopping = 0;
    pthread_mutex_unlock(&st->mu);
    mcBuildWorker(st);
}
IMPL(mc_stop) { MediaCodecState *st = mcStateOf(c->self, 0); if (st) mcStopWorker(st, 0); }
IMPL(mc_flush) { MediaCodecState *st = mcStateOf(c->self, 0); if (st) mcStopWorker(st, 1); }
IMPL(mc_release) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    if (!st) return;
    mcStopWorker(st, 0);
    mcReleaseStateObjects(st);
    st->configured = 0;
}
IMPL(mc_reset) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    if (!st) return;
    mcStopWorker(st, 0);
    mcReleaseStateObjects(st);
    st->configured = 0;
}
IMPL(mc_getName) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    if (!st || st->isVideo) { RETS("OMX.androidrt.avc.decoder"); return; }
    RETS("OMX.androidrt.aac.decoder");
}
IMPL(mc_getCodecInfo) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    RETO(mcNewCodecInfo(st && !st->isVideo ? 1 : 0));
}
IMPL(mc_getInputFormat) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    if (!st || !st->inputFormat) { RETO(NULL); return; }
    RETO(apak_jniRetain(st->inputFormat));
}
IMPL(mc_getOutputFormat) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    if (!st || !st->outputFormat) { RETO(NULL); return; }
    RETO(apak_jniRetain(st->outputFormat));
}
IMPL(mc_getInputBuffers) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    ApakJObject *a = apak_jniNewArray('L', MC_IN_SLOTS, "java/nio/ByteBuffer");
    int i;
    if (!a) { RETO(NULL); return; }
    for (i = 0; st && i < MC_IN_SLOTS; i++) apak_jniArraySet(a, i, st->inBufs[i]);
    RETO(a);
}
IMPL(mc_getOutputBuffers) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    ApakJObject *a = apak_jniNewArray('L', MC_OUT_SLOTS, "java/nio/ByteBuffer");
    int i;
    if (!a) { RETO(NULL); return; }
    for (i = 0; st && i < MC_OUT_SLOTS; i++) apak_jniArraySet(a, i, st->outBufs[i]);
    RETO(a);
}
IMPL(mc_getInputBuffer) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    int i = c->args[0].i;
    BufData *b;
    if (!st || i < 0 || i >= MC_IN_SLOTS || !st->inBufs[i]) { RETO(NULL); return; }
    b = bufData(st->inBufs[i]);
    if (b) { b->pos = 0; b->lim = b->cap; }
    RETO(apak_jniRetain(st->inBufs[i]));
}
IMPL(mc_getOutputBuffer) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    int i = c->args[0].i;
    BufData *b;
    if (!st || i < 0 || i >= MC_OUT_SLOTS || !st->outBufs[i]) { RETO(NULL); return; }
    if (st->outState[i] != 2) { RETO(NULL); return; }
    b = bufData(st->outBufs[i]);
    if (b) {
        if (st->isVideo) {
            int n = st->outData[i].len;
            if (n > b->cap) n = b->cap;
            if (n > 0 && st->outData[i].data) memcpy(b->data, st->outData[i].data, (size_t)n);
            b->pos = 0;
            b->lim = n;
        } else {
            int n = st->outData[i].len;
            if (n > b->cap) n = b->cap;
            if (n > 0 && st->outData[i].data) memcpy(b->data, st->outData[i].data, (size_t)n);
            b->pos = 0;
            b->lim = n;
        }
    }
    RETO(apak_jniRetain(st->outBufs[i]));
}
IMPL(mc_dequeueInputBuffer) {
    MediaCodecState *st = mcStateOf(c->self, 1);
    int64_t timeoutUs = c->args[0].j;
    int i, pick = -1;
    if (!st || !st->configured) { RETI(-1); return; }
    mcBuildWorker(st);
    pthread_mutex_lock(&st->mu);
    if (!st->started) { pthread_mutex_unlock(&st->mu); RETI(-1); return; }
    for (;;) {
        for (i = 0; i < MC_IN_SLOTS; i++)
            if (st->inState[i] == 0) { pick = i; break; }
        if (pick >= 0) break;
        if (st->stopping || !st->started) { pthread_mutex_unlock(&st->mu); RETI(-1); return; }
        if (!mcWaitCondMs(&st->cv, &st->mu, timeoutUs)) break;
    }
    if (pick >= 0) st->inState[pick] = 1;
    pthread_mutex_unlock(&st->mu);
    RETI(pick);
}
IMPL(mc_queueInputBuffer) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    int idx = c->args[0].i;
    int off = c->args[1].i, size = c->args[2].i;
    int64_t pts = c->args[3].j;
    int flags = c->args[4].i;
    BufData *b;
    unsigned char *copy = NULL;
    if (!st || idx < 0 || idx >= MC_IN_SLOTS) return;
    mcBuildWorker(st);
    pthread_mutex_lock(&st->mu);
    if (st->inState[idx] != 1) { pthread_mutex_unlock(&st->mu); return; }
    pthread_mutex_unlock(&st->mu);
    b = bufData(st->inBufs[idx]);
    if (off < 0) off = 0;
    if (size < 0) size = 0;
    if (b) {
        if (off > b->cap) off = b->cap;
        if (size > b->cap - off) size = b->cap - off;
        if (size > 0) {
            copy = (unsigned char *)malloc((size_t)size);
            if (copy) memcpy(copy, b->data + off, (size_t)size);
        }
    }
    pthread_mutex_lock(&st->mu);
    if (st->inState[idx] != 1) { pthread_mutex_unlock(&st->mu); free(copy); return; }
    st->inSamples[idx].data = copy;
    st->inSamples[idx].len = copy ? size : 0;
    st->inSamples[idx].ptsUs = pts;
    st->inSamples[idx].flags = flags;
    st->inState[idx] = 2;
    st->inOrder[(st->inHead + st->inCount) % MC_IN_SLOTS] = idx;
    st->inCount++;
    pthread_cond_broadcast(&st->cv);
    pthread_mutex_unlock(&st->mu);
}
IMPL(mc_queueSecure) { }
IMPL(mc_dequeueOutputBuffer) {
    MediaCodecState *st = mcStateOf(c->self, 1);
    ApakJObject *info = ARG(0);
    int64_t timeoutUs = c->args[1].j;
    int pick = -1, k;
    int len = 0, flags = 0;
    int64_t pts = 0;
    if (!st || !st->configured) { RETI(-1); return; }
    mcBuildWorker(st);
    pthread_mutex_lock(&st->mu);
    if (st->outFormatPending) {
        st->outFormatPending = 0;
        pthread_mutex_unlock(&st->mu);
        RETI(-2);
        return;
    }
    for (;;) {
        for (k = 0; k < MC_OUT_SLOTS; k++) {
            if (st->outState[k] == 1) { pick = k; break; }
        }
        if (pick >= 0) break;
        if (st->stopping || !st->started) { pthread_mutex_unlock(&st->mu); RETI(-1); return; }
        if (!mcWaitCondMs(&st->cv, &st->mu, timeoutUs)) break;
    }
    if (pick >= 0) {
        st->outState[pick] = 2;
        len = st->outData[pick].len;
        flags = st->outData[pick].flags;
        pts = st->outData[pick].ptsUs;
    }
    pthread_mutex_unlock(&st->mu);
    if (pick >= 0 && info) {
        setInt(info, "offset", 0);
        setInt(info, "size", len);
        setInt(info, "flags", flags);
        mcSetLong(info, "presentationTimeUs", pts);
    }
    RETI(pick);
}
static void mcReleaseOut(MediaCodecState *st, int idx, int render) {
    unsigned char *data = NULL;
    int len = 0;
    if (idx < 0 || idx >= MC_OUT_SLOTS) return;
    pthread_mutex_lock(&st->mu);
    if (st->outState[idx] != 2) { pthread_mutex_unlock(&st->mu); return; }
    data = st->outData[idx].data;
    len = st->outData[idx].len;
    st->outData[idx].data = NULL;
    st->outData[idx].len = 0;
    st->outState[idx] = 0;
    pthread_cond_broadcast(&st->cv);
    pthread_mutex_unlock(&st->mu);
    if (render && st->isVideo && data && st->width > 0 && st->height > 0 && len >= st->width * st->height * 4)
        codecSurfacePublish(data, st->width, st->height);
    free(data);
}
IMPL(mc_releaseOutputBuffer) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    if (st) mcReleaseOut(st, c->args[0].i, c->args[1].i);
}
IMPL(mc_releaseOutputBufferAtTime) {
    MediaCodecState *st = mcStateOf(c->self, 0);
    if (st) mcReleaseOut(st, c->args[0].i, 1);
}
IMPL(mc_setOutputSurface) {
    MediaCodecState *st = mcStateOf(c->self, 1);
    if (!st) return;
    if (st->surface) apak_jniRelease(st->surface);
    st->surface = ARG(0) ? apak_jniRetain(ARG(0)) : NULL;
}
IMPL(mc_noop) { (void)c; }
static const ApakJMethodDef kMediaCodec[] = {
    M("<init>", "()V", mc_ctor),
    S("createDecoderByType", "(Ljava/lang/String;)Landroid/media/MediaCodec;", mc_createDecoder),
    S("createByCodecName", "(Ljava/lang/String;)Landroid/media/MediaCodec;", mc_createByName),
    M("configure", "(Landroid/media/MediaFormat;Landroid/view/Surface;Landroid/media/MediaCrypto;I)V", mc_configure),
    M("configure", "(Landroid/media/MediaFormat;Landroid/view/Surface;Landroid/media/MediaCrypto;II)V", mc_configure),
    M("start", "()V", mc_start),
    M("stop", "()V", mc_stop),
    M("flush", "()V", mc_flush),
    M("release", "()V", mc_release),
    M("reset", "()V", mc_reset),
    M("getName", "()Ljava/lang/String;", mc_getName),
    M("getCodecInfo", "()Landroid/media/MediaCodecInfo;", mc_getCodecInfo),
    M("getInputFormat", "()Landroid/media/MediaFormat;", mc_getInputFormat),
    M("getOutputFormat", "()Landroid/media/MediaFormat;", mc_getOutputFormat),
    M("getInputBuffers", "()[Ljava/nio/ByteBuffer;", mc_getInputBuffers),
    M("getOutputBuffers", "()[Ljava/nio/ByteBuffer;", mc_getOutputBuffers),
    M("getInputBuffer", "(I)Ljava/nio/ByteBuffer;", mc_getInputBuffer),
    M("getOutputBuffer", "(I)Ljava/nio/ByteBuffer;", mc_getOutputBuffer),
    M("dequeueInputBuffer", "(J)I", mc_dequeueInputBuffer),
    M("queueInputBuffer", "(IIIJI)V", mc_queueInputBuffer),
    M("queueSecureInputBuffer", "(IILandroid/media/MediaCodec$CryptoInfo;JI)V", mc_queueSecure),
    M("dequeueOutputBuffer", "(Landroid/media/MediaCodec$BufferInfo;J)I", mc_dequeueOutputBuffer),
    M("releaseOutputBuffer", "(IZ)V", mc_releaseOutputBuffer),
    M("releaseOutputBuffer", "(IJ)V", mc_releaseOutputBufferAtTime),
    M("setOutputSurface", "(Landroid/view/Surface;)V", mc_setOutputSurface),
    M("setVideoScalingMode", "(I)V", mc_noop),
    M("setParameters", "(Landroid/os/Bundle;)V", mc_noop),
    M("setOnFrameRenderedListener", "(Landroid/media/MediaCodec$OnFrameRenderedListener;Landroid/os/Handler;)V", mc_noop),
    M("setInputSurface", "(Landroid/view/Surface;)V", mc_noop),
    M("signalEndOfInputStream", "()V", mc_noop),
    END,
};
static const ApakJFieldDef kMediaCodecFields[] = {
    MCFI("BUFFER_FLAG_KEY_FRAME"), MCFI("BUFFER_FLAG_CODEC_CONFIG"),
    MCFI("BUFFER_FLAG_END_OF_STREAM"), MCFI("BUFFER_FLAG_PARTIAL_FRAME"),
    MCFI("BUFFER_FLAG_MUXER_DATA"), MCFI("INFO_OUTPUT_FORMAT_CHANGED"),
    MCFI("INFO_OUTPUT_BUFFERS_CHANGED"), MCFI("INFO_TRY_AGAIN_LATER"),
    MCFI("CONFIGURE_FLAG_ENCODE"), MCFI("VIDEO_SCALING_MODE_SCALE_TO_FIT"),
    MCFI("VIDEO_SCALING_MODE_SCALE_TO_FIT_WITH_CROPPING"),
    MCFS("PARAMETER_KEY_REQUEST_SYNC_FRAME"), MCFS("PARAMETER_KEY_SUSPEND"),
    MCFS("PARAMETER_KEY_VIDEO_BITRATE"), MCFS("PARAMETER_KEY_OFFSET_TIME"),
    MCFS("PARAMETER_KEY_HDR10_PLUS_INFO"), MCFS("PARAMETER_KEY_PREPEND_SPSPPS_TO_IDR"), FEND,
};

/* ── android.media.AudioFormat ─────────────────────────────────────────── */
typedef struct { int rate, channels, encoding, mask; } AfBuilder;
static void afbFree(void *p) { free(p); }
IMPL(af_init) { }
IMPL(af_init3) {
    setInt(c->self, "mRate", c->args[0].i);
    setInt(c->self, "mChannels", c->args[1].i);
    setInt(c->self, "mEncoding", c->args[2].i);
    setInt(c->self, "mChannelMask", c->args[2].i == 4 || c->args[1].i == 1 ? 4 : 12);
}
IMPL(af_getRate) { RETI(getInt(c->self, "mRate")); }
IMPL(af_getCh) { RETI(getInt(c->self, "mChannels")); }
IMPL(af_getEnc) { RETI(getInt(c->self, "mEncoding")); }
IMPL(af_getMask) { RETI(getInt(c->self, "mChannelMask")); }
static const ApakJFieldDef kAudioFormatFields[] = {
    F("mRate", "I"), F("mChannels", "I"), F("mEncoding", "I"), F("mChannelMask", "I"),
    MCFI("ENCODING_INVALID"), MCFI("ENCODING_DEFAULT"), MCFI("ENCODING_PCM_16BIT"),
    MCFI("ENCODING_PCM_8BIT"), MCFI("ENCODING_PCM_FLOAT"), MCFI("ENCODING_AC3"),
    MCFI("ENCODING_E_AC3"), MCFI("ENCODING_DTS"), MCFI("ENCODING_DTS_HD"),
    MCFI("ENCODING_DOLBY_TRUEHD"), MCFI("ENCODING_AAC_LC"), MCFI("ENCODING_AAC_HE_V1"),
    MCFI("ENCODING_AAC_HE_V2"), MCFI("CHANNEL_OUT_MONO"), MCFI("CHANNEL_OUT_STEREO"),
    MCFI("CHANNEL_IN_MONO"), MCFI("CHANNEL_IN_STEREO"), MCFI("CHANNEL_INVALID"),
    MCFI("CHANNEL_DEFAULT"), MCFI("CHANNEL_OUT_FRONT_LEFT"), MCFI("CHANNEL_OUT_FRONT_RIGHT"),
    MCFI("CHANNEL_OUT_FRONT_CENTER"), MCFI("CHANNEL_OUT_LOW_FREQUENCY"),
    MCFI("CHANNEL_OUT_BACK_LEFT"), MCFI("CHANNEL_OUT_BACK_RIGHT"), FEND,
};
static const ApakJMethodDef kAudioFormat[] = {
    M("<init>", "()V", af_init),
    M("<init>", "(III)V", af_init3),
    M("getSampleRate", "()I", af_getRate),
    M("getEncoding", "()I", af_getEnc),
    M("getChannelCount", "()I", af_getCh),
    M("getChannelMask", "()I", af_getMask),
    END,
};
IMPL(afb_init) {
    AfBuilder *b = (AfBuilder *)calloc(1, sizeof *b);
    b->rate = 44100; b->channels = 2; b->encoding = 2; b->mask = 12;
    apak_jniSetPayload(c->self, b, afbFree);
}
IMPL(afb_setEnc) { AfBuilder *b = (AfBuilder *)apak_jniPayload(c->self); if (b) b->encoding = c->args[0].i; RETO(c->self); }
IMPL(afb_setRate) { AfBuilder *b = (AfBuilder *)apak_jniPayload(c->self); if (b) b->rate = c->args[0].i; RETO(c->self); }
IMPL(afb_setMask) {
    AfBuilder *b = (AfBuilder *)apak_jniPayload(c->self);
    if (b) { b->mask = c->args[0].i; b->channels = (b->mask == 4 || b->mask == 16) ? 1 : 2; }
    RETO(c->self);
}
IMPL(afb_build) {
    AfBuilder *b = (AfBuilder *)apak_jniPayload(c->self);
    ApakJObject *o = apak_jniNewInstance("android/media/AudioFormat");
    if (!o) { RETO(NULL); return; }
    if (!b) { b = (AfBuilder *)calloc(1, sizeof *b); if (b) { b->rate = 44100; b->channels = 2; b->encoding = 2; b->mask = 12; } }
    if (b) {
        setInt(o, "mRate", b->rate);
        setInt(o, "mChannels", b->channels);
        setInt(o, "mEncoding", b->encoding);
        setInt(o, "mChannelMask", b->mask);
    }
    RETO(o);
}
static const ApakJMethodDef kAudioFormatBuilder[] = {
    M("<init>", "()V", afb_init),
    M("setEncoding", "(I)Landroid/media/AudioFormat$Builder;", afb_setEnc),
    M("setSampleRate", "(I)Landroid/media/AudioFormat$Builder;", afb_setRate),
    M("setChannelMask", "(I)Landroid/media/AudioFormat$Builder;", afb_setMask),
    M("setChannelIndexMask", "(I)Landroid/media/AudioFormat$Builder;", afb_setMask),
    M("build", "()Landroid/media/AudioFormat;", afb_build),
    END,
};

/* ── android.media.AudioTrack over the wavmix feed ────────────────────── */
typedef struct {
    int feed;
    int rate, channels, encoding, bufferSize, mode, session;
    int playState, state, released;
    float left, right;
    long long frames;
} AtState;
typedef struct {
    int rate, channels, encoding, bufferSize, mode, session;
    int offload;
} AtBuilder;
static void atStateFree(void *p) {
    AtState *s = (AtState *)p;
    if (!s) return;
    if (s->feed > 0) apak_wavmixFeedClose(s->feed);
    free(s);
}
static void atBuilderFree(void *p) { free(p); }
static AtState *atOf(ApakJObject *o, int create) {
    AtState *s;
    if (!o) return NULL;
    s = (AtState *)apak_jniPayload(o);
    if (!s && create) {
        s = (AtState *)calloc(1, sizeof *s);
        if (s) {
            s->rate = 44100;
            s->channels = 2;
            s->encoding = 2;
            s->playState = 1;
            s->state = 1;
            s->left = s->right = 1.0f;
            apak_jniSetPayload(o, s, atStateFree);
        }
    }
    return s;
}
static void atEnsureFeed(AtState *s) {
    if (!s || s->feed > 0) return;
    if (s->rate < 4000 || s->rate > 192000) s->rate = 44100;
    if (s->channels < 1 || s->channels > 2) s->channels = 2;
    s->feed = apak_wavmixFeedOpen(s->rate, s->channels);
    if (s->feed > 0) {
        apak_wavmixFeedSetVolume(s->feed, s->left, s->right);
        apak_wavmixFeedSetPlaying(s->feed, s->playState == 3 ? 1 : 0);
    }
}
static int atWriteS16(AtState *s, const int16_t *pcm, int frames, int mode) {
    int total = 0;
    int ch;
    int stalled = 0;
    if (!s || s->released || !pcm || frames <= 0) return 0;
    atEnsureFeed(s);
    if (s->feed <= 0) return 0;
    ch = s->channels > 0 ? s->channels : 2;
    while (total < frames) {
        int chunk = frames - total;
        int acc;
        if (chunk > 2048) chunk = 2048;
        acc = apak_wavmixFeedWrite(s->feed, pcm + (size_t)total * (size_t)ch, chunk);
        if (acc > 0) total += acc;
        if (acc < chunk) {
            if (acc > 0) stalled = 0;
            else stalled++;
            if (mode == 1 || s->released || s->playState == 2 || stalled > 50) break;
            mcSleepMs(2);
        } else {
            stalled = 0;
        }
    }
    s->frames += total;
    return total;
}
static void atInit(ApakJObject *o, int rate, int chcfg, int enc, int buf, int mode, int session) {
    AtState *s = atOf(o, 1);
    if (!s) return;
    s->rate = rate > 0 ? rate : 44100;
    s->channels = (chcfg == 1 || chcfg == 4 || chcfg == 16) ? 1 : 2;
    s->encoding = enc > 0 ? enc : 2;
    s->bufferSize = buf;
    s->mode = mode;
    s->session = session;
    s->playState = 1;
    s->state = 1;
}
IMPL(at_init_old) {
    AtState *s = atOf(c->self, 1);
    if (!s) return;
    atInit(c->self, c->args[1].i, c->args[2].i, c->args[3].i, c->args[4].i, c->args[5].i, 0);
}
IMPL(at_init_attrs_fmt) {
    ApakJObject *fmt = ARG(1);
    if (!atOf(c->self, 1)) return;
    atInit(c->self, fmt ? getInt(fmt, "mRate") : 44100,
           fmt && getInt(fmt, "mChannels") == 1 ? 4 : 12,
           fmt ? getInt(fmt, "mEncoding") : 2,
           c->args[2].i, c->args[3].i, c->nargs > 4 ? c->args[4].i : 0);
}
IMPL(at_play) {
    AtState *s = atOf(c->self, 1);
    if (!s || s->released) return;
    atEnsureFeed(s);
    if (s->feed > 0) apak_wavmixFeedSetPlaying(s->feed, 1);
    s->playState = 3;
}
IMPL(at_pause) {
    AtState *s = atOf(c->self, 1);
    if (!s) return;
    if (s->feed > 0) apak_wavmixFeedSetPlaying(s->feed, 0);
    s->playState = 2;
}
IMPL(at_stop) {
    AtState *s = atOf(c->self, 1);
    if (!s) return;
    if (s->feed > 0) { apak_wavmixFeedClose(s->feed); s->feed = 0; }
    s->frames = 0;
    s->playState = 1;
}
IMPL(at_flush) {
    AtState *s = atOf(c->self, 1);
    if (!s) return;
    if (s->feed > 0) { apak_wavmixFeedClose(s->feed); s->feed = 0; }
    s->frames = 0;
}
IMPL(at_release) {
    AtState *s = atOf(c->self, 0);
    if (!s) return;
    if (s->feed > 0) { apak_wavmixFeedClose(s->feed); s->feed = 0; }
    s->released = 1;
    s->state = 0;
    s->playState = 1;
}
IMPL(at_write_short) {
    AtState *s = atOf(c->self, 1);
    ApakJObject *a = ARG(0);
    int off = c->args[1].i, size = c->args[2].i;
    int32_t count = 0;
    int16_t *p;
    int ch, frames, done;
    if (!s || !a) { RETI(-1); return; }
    p = (int16_t *)apak_jniArrayData(a, &count, NULL);
    if (!p || off < 0 || size <= 0 || off + size > (int)count) { RETI(-1); return; }
    ch = s->channels > 0 ? s->channels : 2;
    frames = size / ch;
    done = atWriteS16(s, p + off, frames, c->nargs >= 4 && c->args[3].i == 1 ? 1 : 0);
    RETI(done * ch);
}
IMPL(at_write_byte) {
    AtState *s = atOf(c->self, 1);
    ApakJObject *a = ARG(0);
    int off = c->args[1].i, size = c->args[2].i;
    int32_t count = 0;
    unsigned char *p;
    int ch, bps, frames, done, i, bytes;
    int16_t *tmp;
    if (!s || !a) { RETI(-1); return; }
    p = (unsigned char *)apak_jniArrayData(a, &count, NULL);
    if (!p || off < 0 || size <= 0 || off + size > (int)count) { RETI(-1); return; }
    ch = s->channels > 0 ? s->channels : 2;
    bps = s->encoding == 4 ? 4 : (s->encoding == 3 ? 1 : 2);
    frames = size / (ch * bps);
    if (frames <= 0) { RETI(0); return; }
    bytes = frames * ch * bps;
    tmp = (int16_t *)malloc((size_t)frames * (size_t)ch * sizeof(int16_t));
    if (!tmp) { RETI(-1); return; }
    for (i = 0; i < frames * ch; i++) {
        if (s->encoding == 3) {
            tmp[i] = (int16_t)(((int)p[off + i] - 128) << 8);
        } else if (s->encoding == 4) {
            float x;
            memcpy(&x, p + off + (size_t)i * 4, 4);
            if (x > 1.0f) x = 1.0f;
            if (x < -1.0f) x = -1.0f;
            tmp[i] = (int16_t)(x * 32767.0f);
        } else {
            tmp[i] = (int16_t)((uint16_t)p[off + i * 2] | ((uint16_t)p[off + i * 2 + 1] << 8));
        }
    }
    done = atWriteS16(s, tmp, frames, c->nargs >= 4 && c->args[3].i == 1 ? 1 : 0);
    free(tmp);
    RETI(done * ch * bps);
}
IMPL(at_write_float) {
    AtState *s = atOf(c->self, 1);
    ApakJObject *a = ARG(0);
    int off = c->args[1].i, size = c->args[2].i;
    int32_t count = 0;
    float *p;
    int ch, frames, done, i;
    int16_t *tmp;
    if (!s || !a) { RETI(-1); return; }
    p = (float *)apak_jniArrayData(a, &count, NULL);
    if (!p || off < 0 || size <= 0 || off + size > (int)count) { RETI(-1); return; }
    ch = s->channels > 0 ? s->channels : 2;
    frames = size / ch;
    tmp = (int16_t *)malloc((size_t)frames * (size_t)ch * sizeof(int16_t));
    if (!tmp) { RETI(-1); return; }
    for (i = 0; i < frames * ch; i++) {
        float x = p[off + i];
        if (x > 1.0f) x = 1.0f;
        if (x < -1.0f) x = -1.0f;
        tmp[i] = (int16_t)(x * 32767.0f);
    }
    done = atWriteS16(s, tmp, frames, c->nargs >= 4 && c->args[3].i == 1 ? 1 : 0);
    free(tmp);
    RETI(done * ch);
}
IMPL(at_write_bb) {
    AtState *s = atOf(c->self, 1);
    ApakJObject *bb = ARG(0);
    int size = c->args[1].i;
    int mode = c->args[2].i;
    BufData *b = bb ? bufData(bb) : NULL;
    const unsigned char *d = NULL;
    int len = 0, pos = 0, cap = 0;
    int ch, bytesFrame, frames, done, i;
    int16_t *tmp;
    if (!s) { RETI(-1); return; }
    if (!mcBufRead(bb, &d, &len, &pos, &cap)) { RETI(-1); return; }
    if (size > len) size = len;
    ch = s->channels > 0 ? s->channels : 2;
    bytesFrame = ch * (s->encoding == 4 ? 4 : (s->encoding == 3 ? 1 : 2));
    if (bytesFrame <= 0) bytesFrame = ch * 2;
    frames = size / bytesFrame;
    if (frames <= 0) { RETI(0); return; }
    tmp = (int16_t *)malloc((size_t)frames * (size_t)ch * sizeof(int16_t));
    if (!tmp) { RETI(-1); return; }
    for (i = 0; i < frames * ch; i++) {
        if (s->encoding == 4) {
            float x;
            memcpy(&x, d + pos + (size_t)i * 4, 4);
            if (x > 1.0f) x = 1.0f;
            if (x < -1.0f) x = -1.0f;
            tmp[i] = (int16_t)(x * 32767.0f);
        } else if (s->encoding == 3) {
            tmp[i] = (int16_t)(((int)d[pos + i] - 128) << 8);
        } else {
            tmp[i] = (int16_t)((uint16_t)d[pos + i * 2] | ((uint16_t)d[pos + i * 2 + 1] << 8));
        }
    }
    done = atWriteS16(s, tmp, frames, mode == 1 ? 1 : 0);
    free(tmp);
    if (b && done > 0) b->pos += done * bytesFrame;
    RETI(done * bytesFrame);
}
IMPL(at_write_bb_ts) {
    ApakJCall copy = *c;
    ApakJValue args[3];
    int i;
    for (i = 0; i < 3 && i < c->nargs; i++) args[i] = c->args[i];
    args[2].i = 0;
    copy.args = args;
    copy.nargs = 3;
    at_write_bb(&copy);
}
IMPL(at_headPos) {
    AtState *s = atOf(c->self, 0);
    double pos;
    if (!s || s->feed <= 0) { RETI(0); return; }
    pos = apak_wavmixFeedPosition(s->feed);
    RETI((int)((long long)(pos * (double)s->rate / 48000.0) & 0xffffffffLL));
}
IMPL(at_timestamp) {
    AtState *s = atOf(c->self, 0);
    ApakJObject *ts = ARG(0);
    double pos;
    long long frames;
    if (!s || s->feed <= 0 || !ts) { RETZ(0); return; }
    pos = apak_wavmixFeedPosition(s->feed);
    frames = (long long)(pos * (double)s->rate / 48000.0);
    mcSetLong(ts, "framePosition", frames);
    mcSetLong(ts, "nanoTime", mcNowNs());
    RETZ(s->playState == 3);
}
IMPL(at_getRate) { AtState *s = atOf(c->self, 1); RETI(s ? s->rate : 44100); }
IMPL(at_getCh) { AtState *s = atOf(c->self, 1); RETI(s ? s->channels : 2); }
IMPL(at_getSession) { AtState *s = atOf(c->self, 1); RETI(s ? s->session : 0); }
IMPL(at_getPlayState) { AtState *s = atOf(c->self, 0); RETI(s ? s->playState : 1); }
IMPL(at_getState) { AtState *s = atOf(c->self, 0); RETI(s ? s->state : 0); }
IMPL(at_getStreamType) { (void)c; RETI(3); /* STREAM_MUSIC */ }
IMPL(at_getBufFrames) {
    AtState *s = atOf(c->self, 1);
    int bytes = s ? s->channels * (s->encoding == 4 ? 4 : (s->encoding == 3 ? 1 : 2)) : 4;
    if (bytes <= 0) bytes = 4;
    RETI(s && s->bufferSize > 0 ? s->bufferSize / bytes : 11025);
}
IMPL(at_setVolume) {
    AtState *s = atOf(c->self, 1);
    float v = c->args[0].f;
    if (s) {
        if (v < 0.0f) v = 0.0f;
        if (v > 1.0f) v = 1.0f;
        s->left = s->right = v;
        if (s->feed > 0) apak_wavmixFeedSetVolume(s->feed, s->left, s->right);
    }
    RETI(0);
}
IMPL(at_setStereoVolume) {
    AtState *s = atOf(c->self, 1);
    float l = c->args[0].f, r = c->args[1].f;
    if (s) {
        if (l < 0.0f) l = 0.0f;
        if (l > 1.0f) l = 1.0f;
        if (r < 0.0f) r = 0.0f;
        if (r > 1.0f) r = 1.0f;
        s->left = l; s->right = r;
        if (s->feed > 0) apak_wavmixFeedSetVolume(s->feed, l, r);
    }
    RETI(0);
}
IMPL(at_headSet) { RETI(0); }
IMPL(at_underrun) { RETI(0); }
IMPL(at_latency) { RETI(0); }
IMPL(at_maxVol) { RETF(1.0f); }
IMPL(at_playbackParams) { RETO(apak_jniNewInstance("android/media/PlaybackParams")); }
IMPL(at_getMode) { AtState *s = atOf(c->self, 1); RETI(s ? s->mode : 1); }
static const ApakJMethodDef kAudioTrack[] = {
    S("getMinBufferSize", "(III)I", audio_minOutputBuffer),
    M("<init>", "(IIIIII)V", at_init_old),
    M("<init>", "(Landroid/media/AudioAttributes;Landroid/media/AudioFormat;III)V", at_init_attrs_fmt),
    M("<init>", "(Landroid/media/AudioAttributes;Landroid/media/AudioFormat;II)V", at_init_attrs_fmt),
    M("play", "()V", at_play),
    M("pause", "()V", at_pause),
    M("stop", "()V", at_stop),
    M("flush", "()V", at_flush),
    M("release", "()V", at_release),
    M("write", "([SII)I", at_write_short),
    M("write", "([SIII)I", at_write_short),
    M("write", "([BII)I", at_write_byte),
    M("write", "([BIII)I", at_write_byte),
    M("write", "([FII)I", at_write_float),
    M("write", "([FIII)I", at_write_float),
    M("write", "(Ljava/nio/ByteBuffer;II)I", at_write_bb),
    M("write", "(Ljava/nio/ByteBuffer;IJ)I", at_write_bb_ts),
    M("getPlaybackHeadPosition", "()I", at_headPos),
    M("getTimestamp", "(Landroid/media/AudioTimestamp;)Z", at_timestamp),
    M("getSampleRate", "()I", at_getRate),
    M("getChannelCount", "()I", at_getCh),
    M("getAudioSessionId", "()I", at_getSession),
    M("getPlayState", "()I", at_getPlayState),
    M("getTransferMode", "()I", at_getMode),
    M("getStreamType", "()I", at_getStreamType),
    M("getBufferSizeInFrames", "()I", at_getBufFrames),
    M("getBufferCapacityInFrames", "()I", at_getBufFrames),
    M("getState", "()I", at_getState),
    M("setVolume", "(F)I", at_setVolume),
    M("setStereoVolume", "(FF)I", at_setStereoVolume),
    M("setPlaybackHeadPosition", "(I)I", at_headSet),
    M("getUnderrunCount", "()I", at_underrun),
    M("getLatency", "()I", at_latency),
    M("getMinVolume", "()F", disp_zeroF),
    M("getMaxVolume", "()F", at_maxVol),
    M("getRoutedDevice", "()Landroid/media/AudioDeviceInfo;", ret_null),
    M("addOnRoutingChangedListener", "(Landroid/media/AudioRouting$OnRoutingChangedListener;Landroid/os/Handler;)V", mc_noop),
    M("removeOnRoutingChangedListener", "(Landroid/media/AudioRouting$OnRoutingChangedListener;)V", mc_noop),
    M("setPlaybackParams", "(Landroid/media/PlaybackParams;)V", mc_noop),
    M("getPlaybackParams", "()Landroid/media/PlaybackParams;", at_playbackParams),
    END,
};
static const ApakJFieldDef kAudioTrackFields[] = {
    MCFI("MODE_STATIC"), MCFI("MODE_STREAM"), MCFI("PLAYSTATE_STOPPED"),
    MCFI("PLAYSTATE_PAUSED"), MCFI("PLAYSTATE_PLAYING"), MCFI("STATE_UNINITIALIZED"),
    MCFI("STATE_INITIALIZED"), MCFI("STATE_NO_STATIC_DATA"), MCFI("WRITE_BLOCKING"),
    MCFI("WRITE_NON_BLOCKING"), MCFI("ERROR"), MCFI("ERROR_BAD_VALUE"),
    MCFI("ERROR_INVALID_OPERATION"), MCFI("ERROR_DEAD_OBJECT"), MCFI("SUCCESS"),
    MCFI("AUDIO_SESSION_ID_GENERATE"), MCFI("PERFORMANCE_MODE_NONE"),
    MCFI("PERFORMANCE_MODE_LOW_LATENCY"), MCFI("PERFORMANCE_MODE_POWER_SAVING"), FEND,
};
IMPL(atb_init) {
    AtBuilder *b = (AtBuilder *)calloc(1, sizeof *b);
    if (b) { b->rate = 44100; b->channels = 2; b->encoding = 2; b->mode = 1; b->bufferSize = 16384; }
    apak_jniSetPayload(c->self, b, atBuilderFree);
}
IMPL(atb_self) { RETO(c->self); }
IMPL(atb_setFormat) {
    AtBuilder *b = (AtBuilder *)apak_jniPayload(c->self);
    ApakJObject *f = ARG(0);
    if (b && f) {
        int r = getInt(f, "mRate"), ch = getInt(f, "mChannels"), e = getInt(f, "mEncoding");
        if (r > 0) b->rate = r;
        if (ch > 0) b->channels = ch;
        if (e > 0) b->encoding = e;
    }
    RETO(c->self);
}
IMPL(atb_setBuf) { AtBuilder *b = (AtBuilder *)apak_jniPayload(c->self); if (b) b->bufferSize = c->args[0].i; RETO(c->self); }
IMPL(atb_setMode) { AtBuilder *b = (AtBuilder *)apak_jniPayload(c->self); if (b) b->mode = c->args[0].i; RETO(c->self); }
IMPL(atb_setSession) { AtBuilder *b = (AtBuilder *)apak_jniPayload(c->self); if (b) b->session = c->args[0].i; RETO(c->self); }
IMPL(atb_build) {
    AtBuilder *b = (AtBuilder *)apak_jniPayload(c->self);
    ApakJObject *o = apak_jniNewInstance("android/media/AudioTrack");
    if (!o) { RETO(NULL); return; }
    atInit(o, b ? b->rate : 44100, b && b->channels == 1 ? 4 : 12, b ? b->encoding : 2,
           b ? b->bufferSize : 16384, b ? b->mode : 1, b ? b->session : 0);
    RETO(o);
}
static const ApakJMethodDef kAudioTrackBuilder[] = {
    M("<init>", "()V", atb_init),
    M("setAudioAttributes", "(Landroid/media/AudioAttributes;)Landroid/media/AudioTrack$Builder;", atb_self),
    M("setAudioFormat", "(Landroid/media/AudioFormat;)Landroid/media/AudioTrack$Builder;", atb_setFormat),
    M("setBufferSizeInBytes", "(I)Landroid/media/AudioTrack$Builder;", atb_setBuf),
    M("setTransferMode", "(I)Landroid/media/AudioTrack$Builder;", atb_setMode),
    M("setSessionId", "(I)Landroid/media/AudioTrack$Builder;", atb_setSession),
    M("setOffloadedPlayback", "(Z)Landroid/media/AudioTrack$Builder;", atb_self),
    M("build", "()Landroid/media/AudioTrack;", atb_build),
    END,
};
static const ApakJFieldDef kAudioTimestampFields[] = { F("framePosition", "J"), F("nanoTime", "J"), FEND };
static const ApakJMethodDef kAudioTimestamp[] = { M("<init>", "()V", obj_noop), END };
IMPL(pp_speed) { RETO(c->self); }
IMPL(pp_getSpeed) { RETF(1.0f); }
static const ApakJMethodDef kPlaybackParams[] = {
    M("<init>", "()V", obj_noop),
    M("setSpeed", "(F)Landroid/media/PlaybackParams;", pp_speed),
    M("setPitch", "(F)Landroid/media/PlaybackParams;", pp_speed),
    M("getSpeed", "()F", pp_getSpeed),
    M("getPitch", "()F", pp_getSpeed),
    END,
};

/* ── DRM and secure-codec stubs: present, but never claim support ──────── */
IMPL(drm_false) { RETZ(0); }
IMPL(drm_null) { RETO(NULL); }
IMPL(drm_noop) { (void)c; }
IMPL(drm_init) { }
IMPL(drm_getProp) { }
IMPL(drm_openSession) { RETO(NULL); }
IMPL(drm_byteArray) { RETO(NULL); }
IMPL(drm_isSupported) { RETZ(0); }
static const ApakJMethodDef kMediaDrm[] = {
    M("<init>", "(Ljava/util/UUID;)V", drm_init),
    S("isCryptoSchemeSupported", "(Ljava/util/UUID;)Z", drm_isSupported),
    S("isCryptoSchemeSupported", "(Ljava/util/UUID;Ljava/lang/String;)Z", drm_isSupported),
    M("getPropertyString", "(Ljava/lang/String;)Ljava/lang/String;", drm_getProp),
    M("getPropertyByteArray", "(Ljava/lang/String;)[B", drm_byteArray),
    M("setPropertyString", "(Ljava/lang/String;Ljava/lang/String;)V", drm_noop),
    M("setPropertyByteArray", "(Ljava/lang/String;[B)V", drm_noop),
    M("openSession", "()[B", drm_openSession),
    M("closeSession", "([B)V", drm_noop),
    M("close", "()V", drm_noop),
    M("release", "()V", drm_noop),
    M("restoreKeys", "([B[B)V", drm_noop),
    M("getKeyRequest", "([B[BLjava/lang/String;ILjava/util/HashMap;)Landroid/media/MediaDrm$KeyRequest;", drm_null),
    M("provideKeyResponse", "([B[B)[B", drm_byteArray),
    M("getProvisionRequest", "()Landroid/media/MediaDrm$ProvisionRequest;", drm_null),
    M("provideProvisionResponse", "([B)V", drm_noop),
    M("setOnEventListener", "(Landroid/media/MediaDrm$OnEventListener;)V", drm_noop),
    END,
};
static const ApakJMethodDef kMediaCrypto[] = {
    M("<init>", "(Ljava/util/UUID;[B)V", drm_init),
    S("isCryptoSchemeSupported", "(Ljava/util/UUID;)Z", drm_isSupported),
    M("requiresSecureDecoderComponent", "(Ljava/lang/String;)Z", drm_false),
    M("setMediaDrmSession", "([B)V", drm_noop),
    M("release", "()V", drm_noop),
    END,
};
static const ApakJMethodDef kCodecException[] = { M("<init>", "(I)V", obj_noop), M("<init>", "(ILjava/lang/Throwable;)V", obj_noop), END };
static const ApakJMethodDef kMediaDrmException[] = { M("<init>", "(Ljava/lang/String;I)V", obj_noop), M("<init>", "(Ljava/lang/String;)V", obj_noop), END };
static const ApakJMethodDef kOnFrameRendered[] = { M("onFrameRendered", "(Landroid/media/MediaCodec;JJ)V", drm_noop), END };

/* ── static constants the media classes expose ─────────────────────────── */
static void mcStaticInt(const char *cls, const char *name, int v) {
    ApakJValue x;
    memset(&x, 0, sizeof x);
    x.i = v;
    apak_jniStaticSet(cls, name, x);
}
static void mcStaticString(const char *cls, const char *name, const char *v) {
    ApakJValue x;
    memset(&x, 0, sizeof x);
    x.l = apak_jniNewString(v);
    apak_jniStaticSet(cls, name, x);
}
static void defineMediaStatics(void) {
    static const struct { const char *n; const char *v; } mfKeys[] = {
        {"KEY_MIME", "mime"}, {"KEY_WIDTH", "width"}, {"KEY_HEIGHT", "height"},
        {"KEY_SAMPLE_RATE", "sample-rate"}, {"KEY_CHANNEL_COUNT", "channel-count"},
        {"KEY_BIT_RATE", "bitrate"}, {"KEY_FRAME_RATE", "frame-rate"},
        {"KEY_MAX_INPUT_SIZE", "max-input-size"}, {"KEY_DURATION", "durationUs"},
        {"KEY_PROFILE", "profile"}, {"KEY_LEVEL", "level"},
        {"KEY_COLOR_FORMAT", "color-format"}, {"KEY_CSD0", "csd-0"}, {"KEY_CSD1", "csd-1"},
        {"KEY_PCM_ENCODING", "pcm-encoding"}, {"KEY_IS_ADTS", "is-adts"},
        {"KEY_AAC_PROFILE", "aac-profile"}, {"KEY_BITRATE_MODE", "bitrate-mode"},
        {"KEY_OPERATING_RATE", "operating-rate"}, {"KEY_PRIORITY", "priority"},
        {"KEY_LANGUAGE", "language"}, {"KEY_CAPTION_SERVICE_NUMBER", "caption-service-number"},
        {"KEY_SLICE_HEIGHT", "slice-height"}, {"KEY_STRIDE", "stride"},
        {"KEY_ROTATION", "rotation-degrees"}, {"KEY_IS_AUTOSELECT", "is-autoselect"},
        {"KEY_IS_DEFAULT", "is-default"}, {"KEY_IS_FORCED_SUBTITLE", "is-forced-subtitle"},
        {"KEY_CHANNEL_MASK", "channel-mask"}, {"KEY_HDR_STATIC_INFO", "hdr-static-info"},
    };
    unsigned i;
    for (i = 0; i < sizeof mfKeys / sizeof mfKeys[0]; i++)
        mcStaticString("android/media/MediaFormat", mfKeys[i].n, mfKeys[i].v);
    mcStaticString("android/media/MediaFormat", "KEY_MAX_OUTPUT_CHANNEL_COUNT", "max-output-channel-count");
    mcStaticString("android/media/MediaFormat", "KEY_MAX_FRAME_RATE", "max-frame-rate");
    mcStaticString("android/media/MediaFormat", "KEY_MAX_INPUT_BUFFER_SIZE", "max-input-buffer-size");
    mcStaticInt("android/media/MediaCodec", "BUFFER_FLAG_KEY_FRAME", 1);
    mcStaticInt("android/media/MediaCodec", "BUFFER_FLAG_CODEC_CONFIG", 2);
    mcStaticInt("android/media/MediaCodec", "BUFFER_FLAG_END_OF_STREAM", 4);
    mcStaticInt("android/media/MediaCodec", "BUFFER_FLAG_PARTIAL_FRAME", 8);
    mcStaticInt("android/media/MediaCodec", "BUFFER_FLAG_MUXER_DATA", 16);
    mcStaticInt("android/media/MediaCodec", "INFO_OUTPUT_FORMAT_CHANGED", -2);
    mcStaticInt("android/media/MediaCodec", "INFO_OUTPUT_BUFFERS_CHANGED", -3);
    mcStaticInt("android/media/MediaCodec", "INFO_TRY_AGAIN_LATER", -1);
    mcStaticInt("android/media/MediaCodec", "CONFIGURE_FLAG_ENCODE", 1);
    mcStaticInt("android/media/MediaCodec", "VIDEO_SCALING_MODE_SCALE_TO_FIT", 1);
    mcStaticInt("android/media/MediaCodec", "VIDEO_SCALING_MODE_SCALE_TO_FIT_WITH_CROPPING", 2);
    mcStaticString("android/media/MediaCodec", "PARAMETER_KEY_REQUEST_SYNC_FRAME", "request-sync");
    mcStaticString("android/media/MediaCodec", "PARAMETER_KEY_SUSPEND", "suspend");
    mcStaticString("android/media/MediaCodec", "PARAMETER_KEY_VIDEO_BITRATE", "video-bitrate");
    mcStaticString("android/media/MediaCodec", "PARAMETER_KEY_OFFSET_TIME", "time-offset");
    mcStaticString("android/media/MediaCodec", "PARAMETER_KEY_HDR10_PLUS_INFO", "hdr10-plus-info");
    mcStaticString("android/media/MediaCodec", "PARAMETER_KEY_PREPEND_SPSPPS_TO_IDR", "prepend-sps-pps-to-idr-frames");
    mcStaticInt("android/media/MediaCodecInfo", "COLOR_FormatSurface", 2130708361);
    mcStaticInt("android/media/MediaCodecInfo$CodecCapabilities", "COLOR_FormatSurface", 2130708361);
    mcStaticInt("android/media/MediaCodecInfo$CodecCapabilities", "COLOR_FormatYUV420Flexible", 2135033992);
    mcStaticInt("android/media/MediaCodecInfo$CodecCapabilities", "COLOR_FormatYUV420Planar", 19);
    mcStaticInt("android/media/MediaCodecInfo$CodecCapabilities", "COLOR_FormatYUV420SemiPlanar", 21);
    mcStaticInt("android/media/MediaCodecInfo$CodecCapabilities", "COLOR_FormatYUV420PackedPlanar", 20);
    mcStaticInt("android/media/MediaCodecInfo$CodecCapabilities", "COLOR_FormatYUV420PackedSemiPlanar", 39);
    mcStaticInt("android/media/MediaCodecInfo$CodecCapabilities", "COLOR_TI_FormatYUV420PackedSemiPlanar", 2130706433);
    mcStaticString("android/media/MediaCodecInfo$CodecCapabilities", "FEATURE_AdaptivePlayback", "adaptive-playback");
    mcStaticString("android/media/MediaCodecInfo$CodecCapabilities", "FEATURE_SecurePlayback", "secure-playback");
    mcStaticString("android/media/MediaCodecInfo$CodecCapabilities", "FEATURE_TunneledPlayback", "tunneled-playback");
    mcStaticString("android/media/MediaCodecInfo$CodecCapabilities", "FEATURE_DynamicTimestamp", "dynamic-timestamp");
    mcStaticString("android/media/MediaCodecInfo$CodecCapabilities", "FEATURE_FrameParsing", "frame-parsing");
    mcStaticString("android/media/MediaCodecInfo$CodecCapabilities", "FEATURE_MultipleFrames", "multiple-frames");
    mcStaticString("android/media/MediaCodecInfo$CodecCapabilities", "FEATURE_PartialFrame", "partial-frame");
    mcStaticString("android/media/MediaCodecInfo$CodecCapabilities", "FEATURE_LowLatency", "low-latency");
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCProfileBaseline", 1);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCProfileMain", 2);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCProfileExtended", 4);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCProfileHigh", 8);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCProfileHigh10", 16);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel1", 1);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel1b", 2);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel11", 4);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel12", 8);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel13", 16);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel2", 32);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel21", 64);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel22", 128);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel3", 256);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel31", 512);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel32", 1024);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel4", 2048);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel41", 4096);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel42", 8192);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel5", 16384);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel51", 32768);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCLevel52", 65536);
    mcStaticInt("android/media/AudioFormat", "ENCODING_INVALID", 0);
    mcStaticInt("android/media/AudioFormat", "ENCODING_DEFAULT", 1);
    mcStaticInt("android/media/AudioFormat", "ENCODING_PCM_16BIT", 2);
    mcStaticInt("android/media/AudioFormat", "ENCODING_PCM_8BIT", 3);
    mcStaticInt("android/media/AudioFormat", "ENCODING_PCM_FLOAT", 4);
    mcStaticInt("android/media/AudioFormat", "ENCODING_AC3", 5);
    mcStaticInt("android/media/AudioFormat", "ENCODING_E_AC3", 6);
    mcStaticInt("android/media/AudioFormat", "ENCODING_DTS", 7);
    mcStaticInt("android/media/AudioFormat", "ENCODING_DTS_HD", 8);
    mcStaticInt("android/media/AudioFormat", "ENCODING_DOLBY_TRUEHD", 14);
    mcStaticInt("android/media/AudioFormat", "ENCODING_AAC_LC", 0x1000);
    mcStaticInt("android/media/AudioFormat", "ENCODING_AAC_HE_V1", 0x1001);
    mcStaticInt("android/media/AudioFormat", "ENCODING_AAC_HE_V2", 0x1002);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_OUT_MONO", 4);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_OUT_STEREO", 12);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_IN_MONO", 16);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_IN_STEREO", 12);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_INVALID", 0);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_DEFAULT", 1);
    mcStaticInt("android/media/AudioTrack", "MODE_STATIC", 0);
    mcStaticInt("android/media/AudioTrack", "MODE_STREAM", 1);
    mcStaticInt("android/media/AudioTrack", "PLAYSTATE_STOPPED", 1);
    mcStaticInt("android/media/AudioTrack", "PLAYSTATE_PAUSED", 2);
    mcStaticInt("android/media/AudioTrack", "PLAYSTATE_PLAYING", 3);
    mcStaticInt("android/media/AudioTrack", "STATE_UNINITIALIZED", 0);
    mcStaticInt("android/media/AudioTrack", "STATE_INITIALIZED", 1);
    mcStaticInt("android/media/AudioTrack", "STATE_NO_STATIC_DATA", 2);
    mcStaticInt("android/media/AudioTrack", "WRITE_BLOCKING", 0);
    mcStaticInt("android/media/AudioTrack", "WRITE_NON_BLOCKING", 1);
    mcStaticInt("android/media/AudioTrack", "ERROR", -1);
    mcStaticInt("android/media/AudioTrack", "ERROR_BAD_VALUE", -2);
    mcStaticInt("android/media/AudioTrack", "ERROR_INVALID_OPERATION", -3);
    mcStaticInt("android/media/AudioTrack", "ERROR_DEAD_OBJECT", -6);
    mcStaticInt("android/media/AudioTrack", "SUCCESS", 0);
    mcStaticInt("android/media/AudioTrack", "AUDIO_SESSION_ID_GENERATE", 0);
    mcStaticInt("android/media/AudioTrack", "PERFORMANCE_MODE_NONE", 0);
    mcStaticInt("android/media/AudioTrack", "PERFORMANCE_MODE_LOW_LATENCY", 1);
    mcStaticInt("android/media/AudioTrack", "PERFORMANCE_MODE_POWER_SAVING", 2);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCProfileHigh422", 32);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "AVCProfileHigh444", 64);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "HEVCProfileMain", 1);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "HEVCProfileMain10", 2);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "HEVCLevel1", 1);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "HEVCLevel2", 4);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "HEVCLevel3", 16);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "HEVCLevel4", 64);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "HEVCLevel5", 256);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "VP9Profile0", 1);
    mcStaticInt("android/media/MediaCodecInfo$CodecProfileLevel", "VP9Level1", 1);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_OUT_FRONT_LEFT", 4);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_OUT_FRONT_RIGHT", 8);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_OUT_FRONT_CENTER", 1024);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_OUT_LOW_FREQUENCY", 32);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_OUT_BACK_LEFT", 64);
    mcStaticInt("android/media/AudioFormat", "CHANNEL_OUT_BACK_RIGHT", 128);
    mcStaticString("android/media/MediaFormat", "KEY_ALIGN_VIDEO_RECT", "align-video-rect");
    mcStaticString("android/media/MediaFormat", "KEY_SAMPLE_ASPECT_RATIO", "sample-aspect-ratio");
    mcStaticString("android/media/MediaFormat", "KEY_HDR10_PLUS_INFO", "hdr10-plus-info");
    mcStaticString("android/media/MediaFormat", "KEY_COLOR_TRANSFER", "color-transfer");
    mcStaticString("android/media/MediaFormat", "KEY_COLOR_STANDARD", "color-standard");
    mcStaticString("android/media/MediaFormat", "KEY_COLOR_RANGE", "color-range");
    mcStaticString("android/media/MediaFormat", "KEY_COLOR_TRANSFER_REQUEST", "color-transfer-request");
    mcStaticString("android/media/MediaFormat", "KEY_REPEAT_PREVIOUS_FRAME_AFTER", "repeat-previous-frame-after");
    mcStaticString("android/media/MediaFormat", "KEY_PREPEND_SPSPPS_TO_IDR", "prepend-sps-pps-to-idr-frames");
    mcStaticString("android/media/MediaFormat", "KEY_PUSH_BLANK_BUFFERS_ON_STOP", "push-blank-buffers-on-shutdown");
}


