/* framecmp.c — compare two captured frames, the AndroidRT rendering check.
 *
 * A host or device run writes frames as binary PPM (P6) through
 * ANDROIDPAK_DUMP, ANDROIDPAK_DUMP_AT, ANDROIDPAK_DUMP_LAST or the frame
 * sequence ANDROIDPAK_DUMP_FRAMES. This tool reads a reference frame and a
 * captured one, walks both pixel buffers once and answers whether the capture
 * shows the same picture the reference records — with numbers, not a yes/no:
 *
 *     framecmp ref.ppm got.ppm
 *     framecmp ref.ppm got.ppm --tol 4 --max-pct 0.5 --diff diff.ppm
 *     framecmp ref.ppm got.ppm --rect 0,0,640,360 --rect 640,360,640,360
 *
 * A pixel fails when any of its three channels differs by more than --tol
 * (0-255, default 2 — one rounding step of allowance for a renderer that
 * composites in a different order). The run fails when more than --max-pct
 * percent of the compared pixels fail (default 1.0) or, with --max-delta,
 * when any single channel differs by more than that. --rect limits the
 * comparison to a region (repeatable; with no rect the whole frame is
 * compared) and reports each region's own over-tol share, which is how a
 * board's cells are told apart from its background. --diff writes the
 * difference as an amplified greyscale PPM so the failing pixels can be
 * looked at directly.
 *
 * Exit status: 0 every check passed, 1 the frames differ beyond the bounds,
 * 2 bad usage or an unreadable input.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
    int w, h;
    unsigned char *px; /* RGB, 3 bytes per pixel */
} Frame;

static void die(const char *msg, const char *arg) {
    fprintf(stderr, "framecmp: %s%s%s\n", msg, arg ? ": " : "", arg ? arg : "");
    exit(2);
}

/* P6 (binary) or P3 (ASCII), maxval up to 255, # comments in the header. */
static Frame readPpm(const char *path) {
    Frame f;
    FILE *in = fopen(path, "rb");
    int c, w, h, maxv, i, ascii = 0;
    long dataStart;
    if (!in) die("cannot open", path);
    c = fgetc(in);
    if (c != 'P') die("not a PPM", path);
    c = fgetc(in);
    if (c == '6') ascii = 0;
    else if (c == '3') ascii = 1;
    else die("unsupported PPM kind (want P6 or P3)", path);
#define RDNUM()                                \
    do {                                       \
        int v = 0, got = 0;                    \
        do {                                   \
            c = fgetc(in);                     \
            if (c == '#') {                    \
                do c = fgetc(in);              \
                while (c != '\n' && c != EOF); \
            }                                  \
        } while (c == ' ' || c == '\t' || c == '\r' || c == '\n'); \
        while (c >= '0' && c <= '9') {         \
            v = v * 10 + (c - '0');            \
            got = 1;                           \
            c = fgetc(in);                     \
        }                                      \
        if (!got) die("bad PPM header", path); \
        v_ = v;                                \
    } while (0)
    { /* the three header numbers */
        int v_;
        RDNUM();
        w = v_;
        RDNUM();
        h = v_;
        RDNUM();
        maxv = v_;
#undef v_
    }
    if (w <= 0 || h <= 0 || w > 16384 || h > 16384) die("bad PPM size", path);
    if (maxv <= 0 || maxv > 255) die("unsupported PPM maxval", path);
    if (!ascii) {
        if (ungetc(c, in) == EOF) die("bad PPM header", path);
        dataStart = ftell(in);
        f.px = (unsigned char *)malloc((size_t)w * h * 3);
        if (!f.px) die("out of memory", path);
        if (fread(f.px, 1, (size_t)w * h * 3, in) != (size_t)w * h * 3)
            die("PPM pixel data ends early", path);
        (void)dataStart;
    } else {
        long n = (long)w * h * 3;
        f.px = (unsigned char *)malloc((size_t)(n > 0 ? n : 1));
        if (!f.px) die("out of memory", path);
        for (i = 0; i < n; i++) {
            int v = 0, got = 0;
            do {
                c = fgetc(in);
                if (c == '#') {
                    do c = fgetc(in);
                    while (c != '\n' && c != EOF);
                }
            } while (c == ' ' || c == '\t' || c == '\r' || c == '\n');
            while (c >= '0' && c <= '9') {
                v = v * 10 + (c - '0');
                got = 1;
                c = fgetc(in);
            }
            if (!got) die("PPM pixel data ends early", path);
            f.px[i] = (unsigned char)v;
        }
    }
    if (maxv != 255) { /* scale everything to the 0-255 the tool compares in */
        for (i = 0; i < w * h * 3; i++)
            f.px[i] = (unsigned char)((f.px[i] * 255 + maxv / 2) / maxv);
    }
    fclose(in);
    f.w = w;
    f.h = h;
    return f;
}

typedef struct {
    int x, y, w, h;
} Rect;

static int parseRect(const char *s, Rect *r) {
    int v[4], n = 0;
    const char *p = s;
    while (n < 4) {
        char *end;
        long x = strtol(p, &end, 10);
        if (end == p) return 0;
        v[n++] = (int)x;
        p = end;
        if (*p == ',') p++;
        else break;
    }
    if (n != 4 || *p) return 0;
    r->x = v[0];
    r->y = v[1];
    r->w = v[2];
    r->h = v[3];
    return r->w > 0 && r->h > 0;
}

int main(int argc, char **argv) {
    Frame a, b;
    const char *refPath = NULL, *gotPath = NULL, *diffPath = NULL;
    int tol = 2, maxDelta = -1, i, argn;
    double maxPct = 1.0;
    Rect rects[8];
    int nrects = 0;
    long over, total;
    int maxSeen = 0;
    FILE *df = NULL;
    unsigned char *diffRow = NULL;

    for (argn = 1; argn < argc; argn++) {
        const char *a = argv[argn];
        if (!strcmp(a, "--tol") && argn + 1 < argc) tol = atoi(argv[++argn]);
        else if (!strcmp(a, "--max-pct") && argn + 1 < argc) maxPct = atof(argv[++argn]);
        else if (!strcmp(a, "--max-delta") && argn + 1 < argc) maxDelta = atoi(argv[++argn]);
        else if (!strcmp(a, "--diff") && argn + 1 < argc) diffPath = argv[++argn];
        else if (!strcmp(a, "--rect") && argn + 1 < argc) {
            if (nrects >= (int)(sizeof rects / sizeof rects[0]) ||
                !parseRect(argv[++argn], &rects[nrects]))
                die("bad --rect (want x,y,w,h)", argv[argn]);
            nrects++;
        } else if (!strcmp(a, "--help") || !strcmp(a, "-h")) {
            printf("usage: framecmp ref.ppm got.ppm [--tol N] [--max-pct F] [--max-delta N]\n"
                   "                      [--diff out.ppm] [--rect x,y,w,h]...\n");
            return 0;
        } else if (a[0] == '-' && a[1]) die("unknown option", a);
        else if (!refPath) refPath = a;
        else if (!gotPath) gotPath = a;
        else die("unexpected argument", a);
    }
    if (!refPath || !gotPath) die("usage: framecmp ref.ppm got.ppm [--tol N] [--max-pct F] [--diff out.ppm] [--rect x,y,w,h]...", NULL);
    if (tol < 0 || tol > 255) die("--tol must be 0-255", NULL);
    if (maxDelta != -1 && (maxDelta < 0 || maxDelta > 255)) die("--max-delta must be 0-255", NULL);
    if (maxPct < 0 || maxPct > 100) die("--max-pct must be 0-100", NULL);

    a = readPpm(refPath);
    b = readPpm(gotPath);
    if (a.w != b.w || a.h != b.h) {
        printf("framecmp: FAIL size %dx%d vs %dx%d (ref %s, got %s)\n",
               a.w, a.h, b.w, b.h, refPath, gotPath);
        return 1;
    }
    if (diffPath) {
        df = fopen(diffPath, "wb");
        if (!df) die("cannot write", diffPath);
        fprintf(df, "P6\n%d %d\n255\n", a.w, a.h);
        diffRow = (unsigned char *)malloc((size_t)a.w * 3);
        if (!diffRow) die("out of memory", NULL);
    }
    over = 0;
    total = 0;
    for (i = 0; i < a.h; i++) {
        int x;
        const unsigned char *ra = a.px + (size_t)i * a.w * 3;
        const unsigned char *rb = b.px + (size_t)i * b.w * 3;
        if (diffRow) memset(diffRow, 0, (size_t)a.w * 3);
        for (x = 0; x < a.w; x++) {
            int inside = !nrects, k, d, dm = 0;
            for (k = 0; k < nrects && !inside; k++) {
                const Rect *r = &rects[k];
                if (x >= r->x && x < r->x + r->w && i >= r->y && i < r->y + r->h) inside = 1;
            }
            if (!inside) {
                if (diffRow) { /* leave unmatched rows out of the diff map */
                    diffRow[x * 3] = diffRow[x * 3 + 1] = diffRow[x * 3 + 2] = 0;
                }
                continue;
            }
            for (k = 0; k < 3; k++) {
                d = ra[x * 3 + k] - rb[x * 3 + k];
                if (d < 0) d = -d;
                if (d > dm) dm = d;
            }
            total++;
            if (dm > maxSeen) maxSeen = dm;
            if (dm > tol) over++;
            if (diffRow) {
                int v = dm >= 32 ? 255 : dm * 8;
                diffRow[x * 3] = diffRow[x * 3 + 1] = diffRow[x * 3 + 2] = (unsigned char)v;
            }
        }
        if (df && diffRow) fwrite(diffRow, 1, (size_t)a.w * 3, df);
    }
    if (df) fclose(df);
    free(diffRow);

    printf("framecmp: max-delta %d, over-tol %ld of %ld px (%.3f%%) at tol %d, ref %s, got %s\n",
           maxSeen, over, total, total ? (100.0 * over / total) : 0.0, tol, refPath, gotPath);
    for (i = 0; i < nrects; i++) {
        /* Re-walk one region: cheap, and it reports per-rect shares. */
        const Rect *r = &rects[i];
        long rover = 0, rtotal = 0;
        int y, x, k;
        for (y = r->y; y < r->y + r->h && y < a.h; y++) {
            const unsigned char *ra = a.px + (size_t)y * a.w * 3;
            const unsigned char *rb = b.px + (size_t)y * b.w * 3;
            for (x = r->x; x < r->x + r->w && x < a.w; x++) {
                int dm = 0;
                for (k = 0; k < 3; k++) {
                    int d = ra[x * 3 + k] - rb[x * 3 + k];
                    if (d < 0) d = -d;
                    if (d > dm) dm = d;
                }
                rtotal++;
                if (dm > tol) rover++;
            }
        }
        printf("framecmp: rect %d,%d,%dx%d over-tol %ld of %ld px (%.3f%%)\n",
               r->x, r->y, r->w, r->h, rover, rtotal, rtotal ? (100.0 * rover / rtotal) : 0.0);
    }
    {
        int bad = total > 0 && (100.0 * over / total) > maxPct;
        if (!bad && maxDelta >= 0 && maxSeen > maxDelta) bad = 1;
        printf("framecmp: %s%s\n", bad ? "FAIL" : "PASS",
               bad ? (maxDelta >= 0 && maxSeen > maxDelta ? " — max delta over the bound"
                                                          : " — over-tol pixels above the share")
                   : "");
        return bad ? 1 : 0;
    }
}
