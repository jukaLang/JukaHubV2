/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
#include "apkdraw.h"
#include "apkpng.h"

#include <ctype.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define APAKDRAW_MAX_SIDE 2048
#define APAKDRAW_MAX_DEPTH 8
#define APAKDRAW_MAX_READ (64u << 20)

/* ── attributes ─────────────────────────────────────────────────────── */

/* Drawable XML is compiled by aapt, which keeps the attribute names (the
 * resource entry names may be obfuscated, the framework attribute ids are
 * stable in a given platform), so a drawable is read by name and decoded
 * here the way apkres.c decodes the same values for layouts. */
static const ApakXmlAttr *attrNamed(const ApakXmlNode *n, const char *name) {
    return n && name ? apak_xmlAttr(n, 0, name) : NULL;
}

static uint32_t colorRaw(uint32_t type, uint32_t data) {
    switch (type) {
    case 0x1c: return data;
    case 0x1d: return data | 0xff000000u;
    case 0x1e:
        return (((data >> 12) & 0xfu) * 17u) << 24 | (((data >> 8) & 0xfu) * 17u) << 16 |
               (((data >> 4) & 0xfu) * 17u) << 8 | ((data & 0xfu) * 17u);
    case 0x1f:
        return 0xff000000u | (((data >> 8) & 0xfu) * 17u) << 16 | (((data >> 4) & 0xfu) * 17u) << 8 |
               ((data & 0xfu) * 17u);
    default: return data;
    }
}

static int colorOf(ApakRes *res, const ApakXmlAttr *a, uint32_t *out) {
    if (!a || !out) return 0;
    if (a->type >= 0x1c && a->type <= 0x1f) {
        *out = colorRaw(a->type, a->data);
        return 1;
    }
    if (a->type == 0x10 || a->type == 0x11) {
        *out = a->data;
        return 1;
    }
    if (a->type == 0x01) return res && apak_resColor(res, a->data, out) == 0;
    return 0;
}

static int dimenRaw(uint32_t data, int dpi, int *out) {
    uint32_t unit = data & 0xfu;
    double px = (double)(data >> 8);
    if (dpi <= 0) dpi = 160;
    switch (unit) {
    case 0: break;
    case 1: px = px * dpi / 160.0; break;
    case 2: px = px * dpi / 160.0; break;
    case 3: px = px * dpi / 72.0; break;
    case 4: px = px * dpi; break;
    case 5: px = px * dpi / 25.4; break;
    default: return 0;
    }
    *out = (int)(px + 0.5);
    return 1;
}

static int dimenOf(ApakRes *res, const ApakXmlAttr *a, int dpi, int *out) {
    if (!a || !out) return 0;
    if (a->type == 0x05) return dimenRaw(a->data, dpi, out);
    if (a->type == 0x01) return res && apak_resDimenPx(res, a->data, dpi, out) == 0;
    if (a->type == 0x10 || a->type == 0x11) {
        *out = (int)a->data;
        return 1;
    }
    return 0;
}

static int floatOf(ApakRes *res, const ApakXmlAttr *a, float *out) {
    if (!a || !out) return 0;
    if (a->type == 0x04) {
        memcpy(out, &a->data, sizeof *out);
        return 1;
    }
    if (a->type == 0x01 && res) {
        ApakResValue v;
        if (apak_resValue(res, a->data, &v) != 0) return 0;
        if (v.type == 0x04) {
            memcpy(out, &v.data, sizeof *out);
            return 1;
        }
    }
    if (a->type == 0x10 || a->type == 0x11) {
        *out = (float)(int32_t)a->data;
        return 1;
    }
    return 0;
}

static int intOf(ApakRes *res, const ApakXmlAttr *a, int *out) {
    if (!a || !out) return 0;
    if (a->type == 0x10 || a->type == 0x11) {
        *out = (int)(int32_t)a->data;
        return 1;
    }
    if (a->type == 0x01 && res) {
        ApakResValue v;
        if (apak_resValue(res, a->data, &v) != 0) return 0;
        if (v.type == 0x10 || v.type == 0x11 || v.type == 0x12) {
            *out = (int)(int32_t)v.data;
            return 1;
        }
    }
    return 0;
}

/* ── a pixel buffer ─────────────────────────────────────────────────── */

typedef struct {
    int w, h;
    uint32_t *px;
} RBitmap;

static RBitmap *rbNew(int w, int h) {
    RBitmap *b;
    if (w < 1 || h < 1 || w > APAKDRAW_MAX_SIDE || h > APAKDRAW_MAX_SIDE) return NULL;
    if ((long long)w * h > 4ll * 1024 * 1024) return NULL;
    b = (RBitmap *)calloc(1, sizeof *b);
    if (!b) return NULL;
    b->w = w;
    b->h = h;
    b->px = (uint32_t *)calloc((size_t)w * (size_t)h, sizeof(uint32_t));
    if (!b->px) {
        free(b);
        return NULL;
    }
    return b;
}

static void rbFree(RBitmap *b) {
    if (!b) return;
    free(b->px);
    free(b);
}

/* Source-over, the way Android composites a drawable over what is behind it. */
static uint32_t blendPixel(uint32_t s, uint32_t d) {
    unsigned sa = (s >> 24) & 0xffu, da = (d >> 24) & 0xffu, oa;
    unsigned sr, sg, sb, dr, dg, db, r, g, bl;
    if (sa == 0) return d;
    if (sa == 255) return s | 0xff000000u;
    oa = sa * 255u + da * (255u - sa);
    if (oa == 0) return 0;
    sr = (s >> 16) & 0xffu;
    sg = (s >> 8) & 0xffu;
    sb = s & 0xffu;
    dr = (d >> 16) & 0xffu;
    dg = (d >> 8) & 0xffu;
    db = d & 0xffu;
    r = (sr * sa * 255u + dr * da * (255u - sa)) / oa;
    g = (sg * sa * 255u + dg * da * (255u - sa)) / oa;
    bl = (sb * sa * 255u + db * da * (255u - sa)) / oa;
    return (((oa / 255u) & 0xffu) << 24) | ((r & 0xffu) << 16) | ((g & 0xffu) << 8) | (bl & 0xffu);
}

static void rbPlot(RBitmap *b, int x, int y, uint32_t color) {
    if (!b || x < 0 || y < 0 || x >= b->w || y >= b->h) return;
    b->px[(size_t)y * (size_t)b->w + x] = blendPixel(color, b->px[(size_t)y * (size_t)b->w + x]);
}

/* A source image stretched over a rectangle of the target, the way a
 * background fills its view and a layer-list item fills the layer. */
static void rbBlit(RBitmap *dst, const RBitmap *src, int dx, int dy, int dw, int dh) {
    int x, y;
    if (!dst || !src || src->w < 1 || src->h < 1 || dw < 1 || dh < 1) return;
    /* Bilinear sampling so scaled drawables (icons, backgrounds) do not look
     * blocky. Coordinates are clamped to the source edges. */
    for (y = 0; y < dh; y++) {
        float fy = ((float)y + 0.5f) * (float)src->h / (float)dh - 0.5f;
        int y0 = (int)floorf(fy);
        int y1 = y0 + 1;
        float wy = fy - (float)y0;
        if (y0 < 0) { y0 = 0; wy = 0.0f; }
        if (y1 >= src->h) { y1 = src->h - 1; wy = 1.0f; }
        int py = dy + y;
        if (py < 0 || py >= dst->h) continue;
        for (x = 0; x < dw; x++) {
            float fx = ((float)x + 0.5f) * (float)src->w / (float)dw - 0.5f;
            int x0 = (int)floorf(fx);
            int x1 = x0 + 1;
            float wx = fx - (float)x0;
            if (x0 < 0) { x0 = 0; wx = 0.0f; }
            if (x1 >= src->w) { x1 = src->w - 1; wx = 1.0f; }
            int pxx = dx + x;
            if (pxx < 0 || pxx >= dst->w) continue;
            /* Sample the four source pixels and blend in linear space. */
            uint32_t c00 = src->px[(size_t)y0 * (size_t)src->w + x0];
            uint32_t c10 = src->px[(size_t)y0 * (size_t)src->w + x1];
            uint32_t c01 = src->px[(size_t)y1 * (size_t)src->w + x0];
            uint32_t c11 = src->px[(size_t)y1 * (size_t)src->w + x1];
            float r = ((1.0f - wx) * ((c00 >> 16) & 0xffu) + wx * ((c10 >> 16) & 0xffu)) * (1.0f - wy)
                    + ((1.0f - wx) * ((c01 >> 16) & 0xffu) + wx * ((c11 >> 16) & 0xffu)) * wy;
            float g = ((1.0f - wx) * ((c00 >> 8) & 0xffu) + wx * ((c10 >> 8) & 0xffu)) * (1.0f - wy)
                    + ((1.0f - wx) * ((c01 >> 8) & 0xffu) + wx * ((c11 >> 8) & 0xffu)) * wy;
            float b = ((1.0f - wx) * (c00 & 0xffu) + wx * (c10 & 0xffu)) * (1.0f - wy)
                    + ((1.0f - wx) * (c01 & 0xffu) + wx * (c11 & 0xffu)) * wy;
            float a = ((1.0f - wx) * ((c00 >> 24) & 0xffu) + wx * ((c10 >> 24) & 0xffu)) * (1.0f - wy)
                    + ((1.0f - wx) * ((c01 >> 24) & 0xffu) + wx * ((c11 >> 24) & 0xffu)) * wy;
            uint32_t sc = ((int)(a + 0.5f) << 24) | ((int)(r + 0.5f) << 16) | ((int)(g + 0.5f) << 8) | (int)(b + 0.5f);
            dst->px[(size_t)py * (size_t)dst->w + pxx] =
                blendPixel(sc, dst->px[(size_t)py * (size_t)dst->w + pxx]);
        }
    }
}

/* ── vector paths ───────────────────────────────────────────────────── */

typedef struct {
    float x0, y0, x1, y1;
} Edge;

typedef struct {
    Edge *e;
    int n, cap;
    int oom;
} Edges;

typedef struct {
    float a, b, c, d, tx, ty;
} Xform;

static void xfIdentity(Xform *m) {
    m->a = 1; m->b = 0; m->c = 0; m->d = 1; m->tx = 0; m->ty = 0;
}

/* out = outer ∘ inner: the inner transform is applied first. */
static Xform xfMul(const Xform *outer, const Xform *inner) {
    Xform r;
    r.a = outer->a * inner->a + outer->c * inner->b;
    r.b = outer->b * inner->a + outer->d * inner->b;
    r.c = outer->a * inner->c + outer->c * inner->d;
    r.d = outer->b * inner->c + outer->d * inner->d;
    r.tx = outer->a * inner->tx + outer->c * inner->ty + outer->tx;
    r.ty = outer->b * inner->tx + outer->d * inner->ty + outer->ty;
    return r;
}

static void xfPoint(const Xform *m, float x, float y, float *ox, float *oy) {
    *ox = m->a * x + m->c * y + m->tx;
    *oy = m->b * x + m->d * y + m->ty;
}

static void edgeAdd(Edges *es, float x0, float y0, float x1, float y1) {
    if (es->oom) return;
    if (y0 == y1) return;   /* a horizontal edge crosses no scanline */
    if (es->n == es->cap) {
        int cap = es->cap ? es->cap * 2 : 64;
        Edge *e = (Edge *)realloc(es->e, (size_t)cap * sizeof(Edge));
        if (!e) {
            es->oom = 1;
            return;
        }
        es->e = e;
        es->cap = cap;
    }
    es->e[es->n].x0 = x0;
    es->e[es->n].y0 = y0;
    es->e[es->n].x1 = x1;
    es->e[es->n].y1 = y1;
    es->n++;
}

static void edgesFree(Edges *es) {
    free(es->e);
    es->e = NULL;
    es->n = es->cap = 0;
}

/* Fill the paths' edges: for every scanline, where the edges cross it says
 * which spans are inside (nonzero winding, or even-odd). Adjacent pixels
 * blend, so an icon's transparent corners stay transparent. */
static void edgesFill(RBitmap *b, const Edges *es, uint32_t color, int evenOdd) {
    int y;
    float *xs = NULL;
    int *dir = NULL;
    int cap = es->n > 0 ? es->n : 1;
    if (!b || !es->n) return;
    xs = (float *)malloc((size_t)cap * sizeof(float));
    dir = (int *)malloc((size_t)cap * sizeof(int));
    if (!xs || !dir) {
        free(xs);
        free(dir);
        return;
    }
    for (y = 0; y < b->h; y++) {
        float yc = (float)y + 0.5f;
        int n = 0, i, j, winding = 0;
        for (i = 0; i < es->n; i++) {
            const Edge *e = &es->e[i];
            int above0 = e->y0 <= yc, above1 = e->y1 <= yc;
            if (above0 == above1) continue;
            xs[n] = e->x0 + (yc - e->y0) * (e->x1 - e->x0) / (e->y1 - e->y0);
            dir[n] = e->y1 > e->y0 ? 1 : -1;
            n++;
        }
        for (i = 1; i < n; i++) {   /* insertion sort: a path has few crossings */
            float x = xs[i];
            int d = dir[i];
            for (j = i - 1; j >= 0 && xs[j] > x; j--) {
                xs[j + 1] = xs[j];
                dir[j + 1] = dir[j];
            }
            xs[j + 1] = x;
            dir[j + 1] = d;
        }
        winding = 0;
        for (i = 0; i + 1 < n; i++) {
            int from, to, x;
            if (evenOdd) winding = winding ? 0 : 1;
            else winding += dir[i];
            if (!winding) continue;
            from = (int)ceilf(xs[i] - 0.5f);
            to = (int)ceilf(xs[i + 1] - 0.5f) - 1;
            if (from < 0) from = 0;
            if (to >= b->w) to = b->w - 1;
            for (x = from; x <= to; x++) rbPlot(b, x, y, color);
        }
    }
    free(xs);
    free(dir);
}

/* ── the SVG path syntax a <path pathData> uses ────────────────────── */

typedef struct {
    const char *p;
    int ok;
} Parser;

static void pSkip(Parser *ps) {
    while (*ps->p && (isspace((unsigned char)*ps->p) || *ps->p == ',')) ps->p++;
}

/* A number: a sign only where the number starts, one dot, and an exponent
 * only when a digit follows it — so unspaced pairs like "10-5" stay two. */
static int pNumber(Parser *ps, float *out) {
    char buf[64];
    size_t n = 0;
    int seenDigit = 0, seenDot = 0, seenExp = 0;
    pSkip(ps);
    while (n + 1 < sizeof buf) {
        char c = *ps->p;
        if (isdigit((unsigned char)c)) {
            buf[n++] = c;
            ps->p++;
            seenDigit = 1;
            continue;
        }
        if (c == '.' && !seenDot && !seenExp) {
            buf[n++] = c;
            ps->p++;
            seenDot = 1;
            continue;
        }
        if ((c == '-' || c == '+') && n == 0) {
            buf[n++] = c;
            ps->p++;
            continue;
        }
        if ((c == 'e' || c == 'E') && seenDigit && !seenExp) {
            const char *q = ps->p + 1;
            if (*q == '+' || *q == '-') q++;
            if (isdigit((unsigned char)*q)) {
                buf[n++] = c;
                ps->p++;
                if (*ps->p == '+' || *ps->p == '-') buf[n++] = *ps->p++;
                seenExp = 1;
                continue;
            }
        }
        break;
    }
    if (!seenDigit) {
        ps->ok = 0;
        return 0;
    }
    buf[n] = '\0';
    *out = strtof(buf, NULL);
    return 1;
}

static int pFlag(Parser *ps, int *out) {
    pSkip(ps);
    if (*ps->p == '0' || *ps->p == '1') {
        *out = *ps->p++ - '0';
        return 1;
    }
    ps->ok = 0;
    return 0;
}

static void flattenCubic(Edges *es, const Xform *m, float x0, float y0, float x1, float y1, float x2, float y2,
                         float x3, float y3) {
    int i, n = 16;
    float px = x0, py = y0;
    for (i = 1; i <= n; i++) {
        float t = (float)i / (float)n, u = 1.0f - t;
        float bx = u * u * u * x0 + 3 * u * u * t * x1 + 3 * u * t * t * x2 + t * t * t * x3;
        float by = u * u * u * y0 + 3 * u * u * t * y1 + 3 * u * t * t * y2 + t * t * t * y3;
        float ax, ay, bx2, by2;
        xfPoint(m, px, py, &ax, &ay);
        xfPoint(m, bx, by, &bx2, &by2);
        edgeAdd(es, ax, ay, bx2, by2);
        px = bx;
        py = by;
    }
}

static void flattenQuad(Edges *es, const Xform *m, float x0, float y0, float x1, float y1, float x2, float y2) {
    int i, n = 12;
    float px = x0, py = y0;
    for (i = 1; i <= n; i++) {
        float t = (float)i / (float)n, u = 1.0f - t;
        float bx = u * u * x0 + 2 * u * t * x1 + t * t * x2;
        float by = u * u * y0 + 2 * u * t * y1 + t * t * y2;
        float ax, ay, cx, cy;
        xfPoint(m, px, py, &ax, &ay);
        xfPoint(m, bx, by, &cx, &cy);
        edgeAdd(es, ax, ay, cx, cy);
        px = bx;
        py = by;
    }
}

/* An elliptical arc, converted to its centre form the way the SVG spec
 * describes, then flattened like the other curves. */
static void flattenArc(Edges *es, const Xform *m, float x0, float y0, float rx, float ry, float rot,
                       int largeArc, int sweep, float x, float y) {
    const float pi = 3.14159265f;
    float phi = rot * pi / 180.0f, cs = cosf(phi), sn = sinf(phi);
    float dx2, dy2, x1p, y1p, lambda, sign, num, den, coef, cxp, cyp, cx, cy, theta1, dtheta;
    int i, n = 16;
    if (rx == 0 || ry == 0) {
        float ax, ay, bx, by;
        xfPoint(m, x0, y0, &ax, &ay);
        xfPoint(m, x, y, &bx, &by);
        edgeAdd(es, ax, ay, bx, by);
        return;
    }
    rx = fabsf(rx);
    ry = fabsf(ry);
    dx2 = (x0 - x) / 2.0f;
    dy2 = (y0 - y) / 2.0f;
    x1p = cs * dx2 + sn * dy2;
    y1p = -sn * dx2 + cs * dy2;
    lambda = x1p * x1p / (rx * rx) + y1p * y1p / (ry * ry);
    if (lambda > 1.0f) {
        rx *= sqrtf(lambda);
        ry *= sqrtf(lambda);
    }
    sign = largeArc != sweep ? 1.0f : -1.0f;
    num = rx * rx * ry * ry - rx * rx * y1p * y1p - ry * ry * x1p * x1p;
    den = rx * rx * y1p * y1p + ry * ry * x1p * x1p;
    if (den <= 0) num = 0;
    coef = den > 0 ? sign * sqrtf(num / den > 0 ? num / den : 0) : 0;
    cxp = coef * rx * y1p / ry;
    cyp = -coef * ry * x1p / rx;
    cx = cs * cxp - sn * cyp + (x0 + x) / 2.0f;
    cy = sn * cxp + cs * cyp + (y0 + y) / 2.0f;
    {
        float ux = (x1p - cxp) / rx, uy = (y1p - cyp) / ry;
        float vx = (-x1p - cxp) / rx, vy = (-y1p - cyp) / ry;
        theta1 = atan2f(uy, ux);
        dtheta = atan2f(ux * vy - uy * vx, ux * vx + uy * vy);
        if (!sweep && dtheta > 0) dtheta -= 2 * pi;
        if (sweep && dtheta < 0) dtheta += 2 * pi;
    }
    for (i = 1; i <= n; i++) {
        float t = theta1 + dtheta * (float)i / (float)n;
        float ex = cx + rx * cosf(t) * cs - ry * sinf(t) * sn;
        float eye = cy + rx * cosf(t) * sn + ry * sinf(t) * cs;
        float pt = theta1 + dtheta * (float)(i - 1) / (float)n;
        float sx2 = cx + rx * cosf(pt) * cs - ry * sinf(pt) * sn;
        float sy2 = cy + rx * cosf(pt) * sn + ry * sinf(pt) * cs;
        float ax, ay, bx, by;
        xfPoint(m, sx2, sy2, &ax, &ay);
        xfPoint(m, ex, eye, &bx, &by);
        edgeAdd(es, ax, ay, bx, by);
    }
}

/* Parse a pathData string into edges, already in the target's pixels. */
static int pathParse(const char *d, const Xform *m, Edges *es, char *err, size_t cap) {
    Parser ps;
    float cx = 0, cy = 0, startX = 0, startY = 0;
    float ctrlX = 0, ctrlY = 0;   /* the previous curve's last control point */
    char cmd = 0;
    ps.p = d;
    ps.ok = 1;
    while (ps.ok) {
        float args[7];
        int i, nargs = 0;
        pSkip(&ps);
        if (!*ps.p) break;
        if (isalpha((unsigned char)*ps.p)) {
            cmd = *ps.p++;
        } else if (!cmd) {
            break;
        }
        switch (cmd) {
        case 'M':
        case 'm':
        case 'L':
        case 'l':
        case 'T':
        case 't':
            nargs = 2;
            break;
        case 'H':
        case 'h':
        case 'V':
        case 'v':
            nargs = 1;
            break;
        case 'C':
        case 'c':
            nargs = 6;
            break;
        case 'S':
        case 's':
        case 'Q':
        case 'q':
            nargs = 4;
            break;
        case 'A':
        case 'a':
            nargs = 7;
            break;
        case 'Z':
        case 'z':
            nargs = 0;
            break;
        default:
            if (err && cap) snprintf(err, cap, "a vector path uses the '%c' command, which is not a path command", cmd);
            return 0;
        }
        if (nargs == 7) {
            /* an arc: radii, rotation, then its two single-digit flags */
            float rx, ry, rot, x, y;
            int large, sweep;
            if (!pNumber(&ps, &rx) || !pNumber(&ps, &ry) || !pNumber(&ps, &rot)) break;
            if (!pFlag(&ps, &large) || !pFlag(&ps, &sweep)) break;
            if (!pNumber(&ps, &x) || !pNumber(&ps, &y)) break;
            if (cmd == 'a') {
                x += cx;
                y += cy;
            }
            flattenArc(es, m, cx, cy, rx, ry, rot, large, sweep, x, y);
            ctrlX = cx;
            ctrlY = cy;
            cx = x;
            cy = y;
            continue;
        }
        for (i = 0; i < nargs; i++)
            if (!pNumber(&ps, &args[i])) break;
        if (i < nargs) break;
        switch (cmd) {
        case 'M':
        case 'm': {
            float x = args[0], y = args[1];
            if (cmd == 'm') {
                x += cx;
                y += cy;
            }
            cx = x;
            cy = y;
            startX = cx;
            startY = cy;
            cmd = cmd == 'M' ? 'L' : 'l';   /* later pairs are lines */
            break;
        }
        case 'L':
        case 'l': {
            float x = args[0], y = args[1], ax, ay, bx, by;
            if (cmd == 'l') {
                x += cx;
                y += cy;
            }
            xfPoint(m, cx, cy, &ax, &ay);
            xfPoint(m, x, y, &bx, &by);
            edgeAdd(es, ax, ay, bx, by);
            cx = x;
            cy = y;
            break;
        }
        case 'H':
        case 'h': {
            float x = cmd == 'h' ? cx + args[0] : args[0], ax, ay, bx, by;
            xfPoint(m, cx, cy, &ax, &ay);
            xfPoint(m, x, cy, &bx, &by);
            edgeAdd(es, ax, ay, bx, by);
            cx = x;
            break;
        }
        case 'V':
        case 'v': {
            float y = cmd == 'v' ? cy + args[0] : args[0], ax, ay, bx, by;
            xfPoint(m, cx, cy, &ax, &ay);
            xfPoint(m, cx, y, &bx, &by);
            edgeAdd(es, ax, ay, bx, by);
            cy = y;
            break;
        }
        case 'C':
        case 'c': {
            float x1 = args[0], y1 = args[1], x2 = args[2], y2 = args[3], x = args[4], y = args[5];
            if (cmd == 'c') {
                x1 += cx;
                y1 += cy;
                x2 += cx;
                y2 += cy;
                x += cx;
                y += cy;
            }
            flattenCubic(es, m, cx, cy, x1, y1, x2, y2, x, y);
            ctrlX = x2;
            ctrlY = y2;
            cx = x;
            cy = y;
            break;
        }
        case 'S':
        case 's': {
            float x2 = args[0], y2 = args[1], x = args[2], y = args[3];
            float x1, y1;
            if (cmd == 's') {
                x2 += cx;
                y2 += cy;
                x += cx;
                y += cy;
            }
            x1 = 2 * cx - ctrlX;
            y1 = 2 * cy - ctrlY;
            flattenCubic(es, m, cx, cy, x1, y1, x2, y2, x, y);
            ctrlX = x2;
            ctrlY = y2;
            cx = x;
            cy = y;
            break;
        }
        case 'Q':
        case 'q': {
            float x1 = args[0], y1 = args[1], x = args[2], y = args[3];
            if (cmd == 'q') {
                x1 += cx;
                y1 += cy;
                x += cx;
                y += cy;
            }
            flattenQuad(es, m, cx, cy, x1, y1, x, y);
            ctrlX = x1;
            ctrlY = y1;
            cx = x;
            cy = y;
            break;
        }
        case 'T':
        case 't': {
            float x = args[0], y = args[1];
            float x1, y1;
            if (cmd == 't') {
                x += cx;
                y += cy;
            }
            x1 = 2 * cx - ctrlX;
            y1 = 2 * cy - ctrlY;
            flattenQuad(es, m, cx, cy, x1, y1, x, y);
            ctrlX = x1;
            ctrlY = y1;
            cx = x;
            cy = y;
            break;
        }
        case 'Z':
        case 'z': {
            float ax, ay, bx, by;
            if (cx != startX || cy != startY) {
                xfPoint(m, cx, cy, &ax, &ay);
                xfPoint(m, startX, startY, &bx, &by);
                edgeAdd(es, ax, ay, bx, by);
            }
            cx = startX;
            cy = startY;
            break;
        }
        default:
            break;
        }
    }
    if (es->oom) {
        if (err && cap) snprintf(err, cap, "no memory for a vector path");
        return 0;
    }
    return es->n > 0 ? 1 : 0;
}

/* ── shapes ────────────────────────────────────────────────────────── */

static int insideRounded(int x, int y, int w, int h, int r) {
    float px = (float)x + 0.5f, py = (float)y + 0.5f, cx, cy, dx, dy;
    if (r <= 0) return 1;
    if (r > w / 2) r = w / 2;
    if (r > h / 2) r = h / 2;
    cx = px < (float)r ? (float)r : (px > (float)(w - r) ? (float)(w - r) : px);
    cy = py < (float)r ? (float)r : (py > (float)(h - r) ? (float)(h - r) : py);
    dx = px - cx;
    dy = py - cy;
    return dx * dx + dy * dy <= (float)r * (float)r;
}

static int insideOval(int x, int y, int w, int h) {
    float px = ((float)x + 0.5f) / (float)w * 2.0f - 1.0f;
    float py = ((float)y + 0.5f) / (float)h * 2.0f - 1.0f;
    return px * px + py * py <= 1.0f;
}

static uint32_t lerpColor(uint32_t a, uint32_t b, float t) {
    unsigned aa = (a >> 24) & 0xffu, ar = (a >> 16) & 0xffu, ag = (a >> 8) & 0xffu, ab = a & 0xffu;
    unsigned ba = (b >> 24) & 0xffu, br = (b >> 16) & 0xffu, bg = (b >> 8) & 0xffu, bb = b & 0xffu;
    unsigned ca = (unsigned)(aa + (ba - (float)aa) * t);
    unsigned cr = (unsigned)(ar + (br - (float)ar) * t);
    unsigned cg = (unsigned)(ag + (bg - (float)ag) * t);
    unsigned cb = (unsigned)(ab + (bb - (float)ab) * t);
    return (ca << 24) | (cr << 16) | (cg << 8) | cb;
}

/* ── loading a drawable ────────────────────────────────────────────── */

static int endsWith(const char *s, const char *suffix) {
    size_t a, b;
    if (!s || !suffix) return 0;
    a = strlen(s);
    b = strlen(suffix);
    if (b > a) return 0;
    return strcmp(s + (a - b), suffix) == 0;
}

int apak_drawPathSupported(const char *path) {
    if (!path) return 0;
    return endsWith(path, ".png") || endsWith(path, ".xml");
}

/* Take a rasterised bitmap's pixels as the drawable's, dropping the scratch
 * struct (the pixels are what the drawable owns from now on). */
static ApakDraw *makeDraw(int w, int h, uint32_t *px) {
    ApakDraw *d;
    if (!px) return NULL;
    d = (ApakDraw *)calloc(1, sizeof *d);
    if (!d) {
        free(px);
        return NULL;
    }
    d->w = w;
    d->h = h;
    d->px = px;
    return d;
}

static ApakDraw *drawFromBitmap(RBitmap *b) {
    ApakDraw *d;
    if (!b) return NULL;
    d = makeDraw(b->w, b->h, b->px);
    free(b);
    return d;
}

/* Is this resource a <layer-list>? BackgroundManager and other framework
 * code type-check drawables as LayerDrawable and call its layer methods. */
int apak_drawIsLayerList(ApakRes *res, ApakZip *zip, uint32_t id) {
    char path[512], readErr[128], xmlErr[128];
    const ApakZipEntry *entry;
    void *bytes;
    size_t len = 0;
    ApakXmlDoc *doc;
    int root, isLayer = 0;
    if (!res || !zip) return 0;
    if (apak_resPath(res, id, path, sizeof path) != 0) return 0;
    entry = apak_zipFind(zip, path);
    if (!entry) return 0;
    readErr[0] = 0;
    bytes = apak_zipReadAll(zip, entry, APAKDRAW_MAX_READ, &len, readErr, sizeof readErr);
    if (!bytes) return 0;
    xmlErr[0] = 0;
    doc = apak_xmlParse(bytes, len, xmlErr, sizeof xmlErr);
    free(bytes);
    if (!doc) return 0;
    root = apak_xmlRoot(doc);
    if (root >= 0) {
        const ApakXmlNode *n = apak_xmlAt(doc, root);
        if (n && (strcmp(n->tag, "layer-list") == 0 || strcmp(n->tag, "ripple") == 0)) isLayer = 1;
    }
    apak_xmlClose(doc);
    return isLayer;
}

static ApakDraw *loadDrawable(ApakRes *res, ApakZip *zip, uint32_t id, int reqW, int reqH, int dpi, int depth,
                              char *err, size_t cap);

/* Drawable XML: the root tag says what kind of drawable it is. */
static ApakDraw *loadXmlDrawable(ApakRes *res, ApakZip *zip, uint32_t id, ApakXmlDoc *doc, int root, int reqW,
                                 int reqH, int dpi, int depth, char *err, size_t cap) {
    const ApakXmlNode *n = apak_xmlAt(doc, root);
    (void)id;
    if (!n) {
        if (err && cap) snprintf(err, cap, "a drawable XML file has no elements");
        return NULL;
    }
    if (strcmp(n->tag, "shape") == 0) {
        int w = reqW, h = reqH, radius = 0, oval = 0, shapeKind = 0, i;
        uint32_t solid = 0, start = 0, end = 0;
        int hasSolid = 0, hasGradient = 0, angle = 270;
        RBitmap *b;
        for (i = n->firstChild; i >= 0; i = apak_xmlAt(doc, i)->nextSibling) {
            const ApakXmlNode *c = apak_xmlAt(doc, i);
            if (!c) continue;
            if (strcmp(c->tag, "solid") == 0) {
                if (colorOf(res, attrNamed(c, "color"), &solid)) hasSolid = 1;
            } else if (strcmp(c->tag, "gradient") == 0) {
                if (colorOf(res, attrNamed(c, "startColor"), &start) &&
                    colorOf(res, attrNamed(c, "endColor"), &end))
                    hasGradient = 1;
                intOf(res, attrNamed(c, "angle"), &angle);
            } else if (strcmp(c->tag, "corners") == 0) {
                dimenOf(res, attrNamed(c, "radius"), dpi, &radius);
            } else if (strcmp(c->tag, "size") == 0) {
                int sw = 0, sh = 0;
                if (dimenOf(res, attrNamed(c, "width"), dpi, &sw) && sw > 0 && reqW <= 0) w = sw;
                if (dimenOf(res, attrNamed(c, "height"), dpi, &sh) && sh > 0 && reqH <= 0) h = sh;
            } else if (strcmp(c->tag, "stroke") == 0) {
                /* a stroke is an outline: drawn by Android over the solid
                 * fill, this rasteriser draws the fill only */
            }
        }
        if (intOf(res, attrNamed(n, "shape"), &shapeKind)) oval = shapeKind == 1 ? 1 : 0;
        if (w <= 0) w = reqW > 0 ? reqW : 1;
        if (h <= 0) h = reqH > 0 ? reqH : 1;
        if (!hasSolid && !hasGradient) {
            /* A stroke-only shape (Leanback's lb_search_orb is an oval with a
             * transparent 1dp outline; its fill is set by SearchOrbView's own
             * GradientDrawable.setColor): the fill is transparent, not an
             * error that the draw pass turns into its red placeholder. */
            b = rbNew(w, h);
            if (!b) {
                if (err && cap) snprintf(err, cap, "no memory for a shape drawable");
                return NULL;
            }
            return drawFromBitmap(b);
        }
        b = rbNew(w, h);
        if (!b) {
            if (err && cap) snprintf(err, cap, "no memory for a shape drawable");
            return NULL;
        }
        {
            int x, y;
            for (y = 0; y < h; y++) {
                for (x = 0; x < w; x++) {
                    uint32_t color;
                    if (oval) {
                        if (!insideOval(x, y, w, h)) continue;
                    } else if (!insideRounded(x, y, w, h, radius)) {
                        continue;
                    }
                    if (hasGradient) {
                        float t;
                        if (angle == 0) t = w > 1 ? (float)x / (float)(w - 1) : 0;
                        else if (angle == 90) t = h > 1 ? 1.0f - (float)y / (float)(h - 1) : 0;
                        else if (angle == 180) t = w > 1 ? 1.0f - (float)x / (float)(w - 1) : 0;
                        else t = h > 1 ? (float)y / (float)(h - 1) : 0;
                        color = lerpColor(start, end, t);
                    } else {
                        color = solid;
                    }
                    b->px[(size_t)y * (size_t)w + x] = color;
                }
            }
        }
        return drawFromBitmap(b);
    }
    if (strcmp(n->tag, "selector") == 0) {
        /* Two different drawables share this tag. A drawable selector's items
         * name android:drawable; a colour state list (the res/color files — what
         * AppCompat's windowBackground usually is, and what an app names with
         * @color/…) names android:color. Android treats both as drawables, so
         * both are drawn here: the colour one as a solid fill. Until this, a
         * light theme's page colour was read as "a <selector> has no default
         * item to draw" and the window painted black behind the app's tree. */
        const ApakXmlNode *drawablePick = NULL;
        uint32_t colour = 0;
        int haveDrawable = 0, drawableDefault = 0, haveColour = 0, colourDefault = 0;
        int i;
        for (i = n->firstChild; i >= 0; i = apak_xmlAt(doc, i)->nextSibling) {
            const ApakXmlNode *c = apak_xmlAt(doc, i);
            const ApakXmlAttr *ref;
            int j, stateful = 0;
            uint32_t v = 0;
            if (!c || strcmp(c->tag, "item") != 0) continue;
            for (j = 0; j < c->nattrs; j++)
                if (strncmp(c->attrs[j].name, "state_", 6) == 0) stateful = 1;
            /* The item with no state_* attribute is the default, and it wins
             * over one that only applies in a state this runtime never sets. */
            ref = attrNamed(c, "drawable");
            if (ref && ref->type == 0x01 && (!haveDrawable || (!stateful && !drawableDefault))) {
                drawablePick = c;
                drawableDefault = !stateful;
                haveDrawable = 1;
            }
            if (colorOf(res, attrNamed(c, "color"), &v) && (!haveColour || (!stateful && !colourDefault))) {
                colour = v;
                colourDefault = !stateful;
                haveColour = 1;
            }
        }
        if (haveDrawable && (!haveColour || drawableDefault == colourDefault))
            return loadDrawable(res, zip, attrNamed(drawablePick, "drawable")->data, reqW, reqH, dpi, depth + 1, err,
                                cap);
        if (haveColour) {
            /* A colour state list has no size of its own (Android's
             * ColorDrawable is as big as the view it fills), so a caller that
             * asked for none gets one pixel it can stretch. */
            int w = reqW > 0 ? reqW : 1, h = reqH > 0 ? reqH : 1;
            RBitmap *b = rbNew(w, h);
            int k;
            if (!b) {
                if (err && cap) snprintf(err, cap, "no memory for a colour drawable");
                return NULL;
            }
            for (k = 0; k < w * h; k++) b->px[k] = colour;
            return drawFromBitmap(b);
        }
        if (err && cap) snprintf(err, cap, "a <selector> has no default item to draw");
        return NULL;
    }
    if (strcmp(n->tag, "layer-list") == 0 || strcmp(n->tag, "ripple") == 0) {
        int w = reqW > 0 ? reqW : 1, h = reqH > 0 ? reqH : 1, i, drawn = 0;
        RBitmap *b = rbNew(w, h);
        if (!b) {
            if (err && cap) snprintf(err, cap, "no memory for a layer-list drawable");
            return NULL;
        }
        for (i = n->firstChild; i >= 0; i = apak_xmlAt(doc, i)->nextSibling) {
            const ApakXmlNode *c = apak_xmlAt(doc, i);
            const ApakXmlAttr *ref;
            ApakDraw *layer;
            if (!c || strcmp(c->tag, "item") != 0) continue;
            ref = attrNamed(c, "drawable");
            if (!ref || ref->type != 0x01) continue;
            layer = loadDrawable(res, zip, ref->data, w, h, dpi, depth + 1, err, cap);
            if (!layer) continue;
            {
                RBitmap src;
                src.w = layer->w;
                src.h = layer->h;
                src.px = layer->px;
                rbBlit(b, &src, 0, 0, w, h);
            }
            apak_drawClose(layer);
            drawn++;
        }
        if (!drawn) {
            rbFree(b);
            if (err && cap) snprintf(err, cap, "a <%s> has no drawable item", n->tag);
            return NULL;
        }
        return drawFromBitmap(b);
    }
    if (strcmp(n->tag, "bitmap") == 0) {
        const ApakXmlAttr *ref = attrNamed(n, "src");
        if (!ref || ref->type != 0x01) {
            if (err && cap) snprintf(err, cap, "a <bitmap> has no src");
            return NULL;
        }
        return loadDrawable(res, zip, ref->data, reqW, reqH, dpi, depth + 1, err, cap);
    }
    if (strcmp(n->tag, "inset") == 0) {
        const ApakXmlAttr *ref = attrNamed(n, "drawable");
        if (ref && ref->type == 0x01) return loadDrawable(res, zip, ref->data, reqW, reqH, dpi, depth + 1, err, cap);
        if (err && cap) snprintf(err, cap, "an <inset> has no drawable");
        return NULL;
    }
    if (strcmp(n->tag, "vector") == 0) {
        int vw = reqW, vh = reqH, i;
        float viewW = 0, viewH = 0;
        RBitmap *b;
        Xform base;
        int dw, dh;
        if (vw <= 0) dimenOf(res, attrNamed(n, "width"), dpi, &vw);
        if (vh <= 0) dimenOf(res, attrNamed(n, "height"), dpi, &vh);
        if (vw <= 0) vw = 24;
        if (vh <= 0) vh = 24;
        if (!floatOf(res, attrNamed(n, "viewportWidth"), &viewW) || viewW <= 0) viewW = (float)vw;
        if (!floatOf(res, attrNamed(n, "viewportHeight"), &viewH) || viewH <= 0) viewH = (float)vh;
        dw = vw;
        dh = vh;
        b = rbNew(dw, dh);
        if (!b) {
            if (err && cap) snprintf(err, cap, "no memory for a vector drawable");
            return NULL;
        }
        xfIdentity(&base);
        base.a = (float)dw / viewW;
        base.d = (float)dh / viewH;
        /* every <path> and <group> under the vector, in document order */
        for (i = n->firstChild; i >= 0; i = apak_xmlAt(doc, i)->nextSibling) {
            const ApakXmlNode *c = apak_xmlAt(doc, i);
            if (!c) continue;
            if (strcmp(c->tag, "path") == 0) {
                const ApakXmlAttr *pd = attrNamed(c, "pathData");
                const ApakXmlAttr *fc = attrNamed(c, "fillColor");
                uint32_t color = 0;
                Edges es;
                int evenOdd = 0;
                int fillType = 0;
                memset(&es, 0, sizeof es);
                if (!pd || !pd->str[0]) continue;
                if (!colorOf(res, fc, &color)) continue;   /* no fill: a stroked path */
                if (intOf(res, attrNamed(c, "fillType"), &fillType)) evenOdd = fillType != 0;
                if (pathParse(pd->str, &base, &es, err, cap) && es.n) edgesFill(b, &es, color, evenOdd);
                edgesFree(&es);
            } else if (strcmp(c->tag, "group") == 0) {
                float tx = 0, ty = 0, sx = 1, sy = 1, rot = 0, px = 0, py = 0;
                Xform g, next;
                float rad, cs, sn;
                int j;
                floatOf(res, attrNamed(c, "translateX"), &tx);
                floatOf(res, attrNamed(c, "translateY"), &ty);
                floatOf(res, attrNamed(c, "scaleX"), &sx);
                floatOf(res, attrNamed(c, "scaleY"), &sy);
                floatOf(res, attrNamed(c, "rotation"), &rot);
                floatOf(res, attrNamed(c, "pivotX"), &px);
                floatOf(res, attrNamed(c, "pivotY"), &py);
                rad = rot * 3.14159265f / 180.0f;
                cs = cosf(rad);
                sn = sinf(rad);
                g.a = cs * sx;
                g.b = sn * sx;
                g.c = -sn * sy;
                g.d = cs * sy;
                g.tx = px + tx - (g.a * px + g.c * py);
                g.ty = py + ty - (g.b * px + g.d * py);
                next = xfMul(&base, &g);
                for (j = c->firstChild; j >= 0; j = apak_xmlAt(doc, j)->nextSibling) {
                    const ApakXmlNode *p = apak_xmlAt(doc, j);
                    const ApakXmlAttr *pd = attrNamed(p, "pathData");
                    const ApakXmlAttr *fc = attrNamed(p, "fillColor");
                    uint32_t color = 0;
                    Edges es;
                    int evenOdd = 0, fillType = 0;
                    memset(&es, 0, sizeof es);
                    if (!p || strcmp(p->tag, "path") != 0) continue;
                    if (!pd || !pd->str[0]) continue;
                    if (!colorOf(res, fc, &color)) continue;
                    if (intOf(res, attrNamed(p, "fillType"), &fillType)) evenOdd = fillType != 0;
                    if (pathParse(pd->str, &next, &es, err, cap) && es.n) edgesFill(b, &es, color, evenOdd);
                    edgesFree(&es);
                }
            }
        }
        return drawFromBitmap(b);
    }
    if (err && cap) snprintf(err, cap, "a <%s> drawable is not one this runtime rasterises", n->tag);
    return NULL;
}

static ApakDraw *loadFromPath(ApakRes *res, ApakZip *zip, const char *path, int reqW, int reqH, int dpi,
                              int depth, char *err, size_t cap) {
    const ApakZipEntry *entry = NULL;
    void *bytes;
    size_t len = 0;
    char readErr[256];
    if (depth > APAKDRAW_MAX_DEPTH) {
        if (err && cap) snprintf(err, cap, "drawables refer to each other too deeply");
        return NULL;
    }
    if (!res || !zip || !path || !*path) {
        if (err && cap) snprintf(err, cap, "no resource table to find the drawable in");
        return NULL;
    }
    if (!apak_drawPathSupported(path)) {
        if (err && cap) snprintf(err, cap, "%s is not a drawable this runtime reads", path);
        return NULL;
    }
    entry = apak_zipFind(zip, path);
    if (!entry) {
        if (err && cap) snprintf(err, cap, "the APK has no %s", path);
        return NULL;
    }
    readErr[0] = 0;
    bytes = apak_zipReadAll(zip, entry, APAKDRAW_MAX_READ, &len, readErr, sizeof readErr);
    if (!bytes) {
        if (err && cap) snprintf(err, cap, "%s cannot be read: %s", path, readErr[0] ? readErr : "zip error");
        return NULL;
    }
    if (endsWith(path, ".png")) {
        ApakPng *png;
        ApakDraw *d;
        char pngErr[256];
        pngErr[0] = 0;
        png = apak_pngDecode(bytes, len, pngErr, sizeof pngErr);
        free(bytes);
        if (!png) {
            if (err && cap) snprintf(err, cap, "%s: %s", path, pngErr[0] ? pngErr : "not a PNG image");
            return NULL;
        }
        d = makeDraw(apak_pngWidth(png), apak_pngHeight(png), apak_pngCopyPixels(png, NULL, NULL));
        apak_pngClose(png);
        if (!d && err && cap) snprintf(err, cap, "no memory for %s", path);
        return d;
    }
    {
        ApakXmlDoc *doc;
        ApakDraw *d;
        char xmlErr[256];
        xmlErr[0] = 0;
        doc = apak_xmlParse(bytes, len, xmlErr, sizeof xmlErr);
        free(bytes);
        if (!doc) {
            if (err && cap) snprintf(err, cap, "%s: %s", path, xmlErr[0] ? xmlErr : "not a compiled XML file");
            return NULL;
        }
        d = loadXmlDrawable(res, zip, 0, doc, apak_xmlRoot(doc), reqW, reqH, dpi, depth, err, cap);
        apak_xmlClose(doc);
        return d;
    }
}

/* Is this resource a <vector>? The runtime hands a vector out as itself (a
 * VectorDrawable the framework path accepts) rather than only as its pixels, so
 * the reader has to be able to ask before it decides what to hand out. */
int apak_drawIsVector(ApakRes *res, ApakZip *zip, uint32_t id) {
    char path[512], readErr[128], xmlErr[128];
    const ApakZipEntry *entry;
    void *bytes;
    size_t len = 0;
    ApakXmlDoc *doc;
    int root, isVector = 0;
    if (!res || !zip) return 0;
    if (apak_resPath(res, id, path, sizeof path) != 0) return 0;
    entry = apak_zipFind(zip, path);
    if (!entry) return 0;
    readErr[0] = 0;
    bytes = apak_zipReadAll(zip, entry, APAKDRAW_MAX_READ, &len, readErr, sizeof readErr);
    if (!bytes) return 0;
    xmlErr[0] = 0;
    doc = apak_xmlParse(bytes, len, xmlErr, sizeof xmlErr);
    free(bytes);
    if (!doc) return 0;
    root = apak_xmlRoot(doc);
    if (root >= 0) {
        const ApakXmlNode *n = apak_xmlAt(doc, root);
        /* n->tag is the node's own array, so it is never NULL: the test is
         * "the root element is a <vector>", nothing about a null tag. */
        if (n && strcmp(n->tag, "vector") == 0) isVector = 1;
    }
    apak_xmlClose(doc);
    return isVector;
}

static ApakDraw *loadDrawable(ApakRes *res, ApakZip *zip, uint32_t id, int reqW, int reqH, int dpi, int depth,
                              char *err, size_t cap) {
    char path[512];
    if (depth > APAKDRAW_MAX_DEPTH) {
        if (err && cap) snprintf(err, cap, "drawables refer to each other too deeply");
        return NULL;
    }
    if (!res || !zip || !id) {
        if (err && cap) snprintf(err, cap, "no resource table to find the drawable in");
        return NULL;
    }
    if (apak_resPath(res, id, path, sizeof path) != 0) {
        if (err && cap) snprintf(err, cap, "resource 0x%08x is not a drawable file", id);
        return NULL;
    }
    return loadFromPath(res, zip, path, reqW, reqH, dpi, depth, err, cap);
}

ApakDraw *apak_drawLoad(ApakRes *res, ApakZip *zip, uint32_t id, int reqW, int reqH, int dpi, char *err, size_t cap) {
    if (err && cap) err[0] = '\0';
    if (reqW > APAKDRAW_MAX_SIDE) reqW = APAKDRAW_MAX_SIDE;
    if (reqH > APAKDRAW_MAX_SIDE) reqH = APAKDRAW_MAX_SIDE;
    return loadDrawable(res, zip, id, reqW, reqH, dpi, 0, err, cap);
}

ApakDraw *apak_drawLoadPath(ApakRes *res, ApakZip *zip, const char *path, int reqW, int reqH, int dpi, char *err,
                            size_t cap) {
    if (err && cap) err[0] = '\0';
    if (reqW > APAKDRAW_MAX_SIDE) reqW = APAKDRAW_MAX_SIDE;
    if (reqH > APAKDRAW_MAX_SIDE) reqH = APAKDRAW_MAX_SIDE;
    return loadFromPath(res, zip, path, reqW, reqH, dpi, 0, err, cap);
}

void apak_drawClose(ApakDraw *d) {
    if (!d) return;
    free(d->px);
    free(d);
}
