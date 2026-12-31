/* Counts the colours a captured frame contains.
 *
 * The runner writes the frame it ended on as a binary PPM (ANDROIDPAK_DUMP_LAST),
 * and a check needs to say what that frame actually holds: an app whose view tree
 * never got real geometry paints one flat colour, and one that drew its own text
 * and toolbar paints several. Prints "colours: N" and then the most common
 * colours, so a failure message can quote them.
 *
 * usage: ppmcolours frame.ppm [--grid N] [--rect x,y,w,h]
 *
 * --rect counts only the pixels of one rectangle, which is how a check says
 * what one widget of a frame holds without the rest of the screen's chrome.
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define MAXCOLOURS 4096

typedef struct {
    unsigned int rgb;
    long count;
} Colour;

static Colour colours[MAXCOLOURS];
static int colourCount;

static int skipSpace(FILE *f, int *pushback) {
    int c = *pushback;
    *pushback = -1;
    for (;;) {
        if (c < 0) c = fgetc(f);
        if (c == EOF) return 0;
        if (c == '#') {
            while (c != EOF && c != '\n') c = fgetc(f);
            continue;
        }
        if (c == ' ' || c == '\t' || c == '\r' || c == '\n') {
            c = fgetc(f);
            continue;
        }
        *pushback = c;
        return 1;
    }
}

static int readInt(FILE *f, int *pushback, int *out) {
    int c, seen = 0;
    long v = 0;
    if (!skipSpace(f, pushback)) return 0;
    c = *pushback;
    *pushback = -1;
    while (c >= '0' && c <= '9') {
        v = v * 10 + (c - '0');
        seen = 1;
        c = fgetc(f);
    }
    if (!seen) return 0;
    if (c != EOF) *pushback = c;
    *out = (int)v;
    return 1;
}

static void addColour(unsigned int rgb) {
    int i;
    for (i = 0; i < colourCount; i++) {
        if (colours[i].rgb == rgb) {
            colours[i].count++;
            return;
        }
    }
    if (colourCount < MAXCOLOURS) {
        colours[colourCount].rgb = rgb;
        colours[colourCount].count = 1;
        colourCount++;
    }
}

int main(int argc, char **argv) {
    FILE *f;
    int pushback = -1, w = 0, h = 0, maxval = 0, magic;
    unsigned char *px;
    long i, want, got;

    int grid = 0, rx = -1, ry = -1, rw = 0, rh = 0, arg;
    for (arg = 2; arg + 1 < argc; arg += 2) {
        if (strcmp(argv[arg], "--grid") == 0) {
            grid = atoi(argv[arg + 1]);
            if (grid < 1 || grid > 32) grid = 0;
        } else if (strcmp(argv[arg], "--rect") == 0) {
            if (sscanf(argv[arg + 1], "%d,%d,%d,%d", &rx, &ry, &rw, &rh) != 4 || rw <= 0 || rh <= 0) {
                fprintf(stderr, "%s: --rect wants x,y,w,h\n", argv[0]);
                return 2;
            }
        } else {
            fprintf(stderr, "usage: %s frame.ppm [--grid N] [--rect x,y,w,h]\n", argv[0]);
            return 2;
        }
    }
    if (argc != 2 && !grid && rx < 0) {
        fprintf(stderr, "usage: %s frame.ppm [--grid N] [--rect x,y,w,h]\n", argv[0]);
        return 2;
    }
    f = fopen(argv[1], "rb");
    if (!f) {
        fprintf(stderr, "cannot open %s\n", argv[1]);
        return 2;
    }
    magic = fgetc(f);
    if (magic != 'P' || fgetc(f) != '6') {
        fprintf(stderr, "%s is not a binary PPM (P6)\n", argv[1]);
        fclose(f);
        return 2;
    }
    if (!readInt(f, &pushback, &w) || !readInt(f, &pushback, &h) || !readInt(f, &pushback, &maxval)) {
        fprintf(stderr, "%s has no complete PPM header\n", argv[1]);
        fclose(f);
        return 2;
    }
    if (maxval != 255 || w <= 0 || h <= 0) {
        fprintf(stderr, "%s has an unsupported PPM header (%dx%d, max %d)\n", argv[1], w, h, maxval);
        fclose(f);
        return 2;
    }
    /* one whitespace character separates the header from the samples */
    want = (long)w * (long)h * 3;
    px = (unsigned char *)malloc((size_t)want);
    if (!px) {
        fclose(f);
        return 2;
    }
    got = (long)fread(px, 1, (size_t)want, f);
    fclose(f);
    if (got != want) {
        fprintf(stderr, "%s holds %ld of %ld pixel bytes\n", argv[1], got, want);
        free(px);
        return 2;
    }
    if (rx < 0) {
        for (i = 0; i < want; i += 3)
            addColour(((unsigned int)px[i] << 16) | ((unsigned int)px[i + 1] << 8) | px[i + 2]);
    } else {
        int x, y;
        if (rx + rw > w) rw = w - rx;
        if (ry + rh > h) rh = h - ry;
        if (rx < 0 || ry < 0 || rw <= 0 || rh <= 0) {
            fprintf(stderr, "%s: --rect %d,%d,%d,%d is outside the %dx%d frame\n", argv[0], rx, ry, rw, rh, w, h);
            free(px);
            return 2;
        }
        printf("rect: %d,%d %dx%d\n", rx, ry, rw, rh);
        for (y = ry; y < ry + rh; y++) {
            for (x = rx; x < rx + rw; x++) {
                long o = ((long)y * w + x) * 3;
                addColour(((unsigned int)px[o] << 16) | ((unsigned int)px[o + 1] << 8) | px[o + 2]);
            }
        }
    }
    /* --grid N: what each region of the frame holds, not just the frame. A
     * board is many cells with their own content; a window that never drew one
     * is a handful of colours spread over a few large areas. */
    if (grid) {
        int cx, cy, busy = 0, cellColours = 0;
        printf("grid: %d x %d\n", grid, grid);
        for (cy = 0; cy < grid; cy++) {
            for (cx = 0; cx < grid; cx++) {
                int x0 = w * cx / grid, x1 = w * (cx + 1) / grid;
                int y0 = h * cy / grid, y1 = h * (cy + 1) / grid;
                unsigned int seen[64];
                int nseen = 0, x, y;
                for (y = y0; y < y1; y++) {
                    for (x = x0; x < x1; x++) {
                        long o = ((long)y * w + x) * 3;
                        unsigned int rgb = ((unsigned int)px[o] << 16) | ((unsigned int)px[o + 1] << 8) | px[o + 2];
                        int k, have = 0;
                        for (k = 0; k < nseen; k++) if (seen[k] == rgb) { have = 1; break; }
                        if (!have && nseen < 64) seen[nseen++] = rgb;
                    }
                }
                if (nseen >= 2) { busy++; cellColours += nseen; }
                printf("cell %d,%d: %d\n", cy, cx, nseen);
            }
        }
        printf("busy cells: %d of %d\n", busy, grid * grid);
        printf("colours across busy cells: %d\n", cellColours);
    }
    free(px);
    printf("frame: %s %dx%d\n", argv[1], w, h);
    printf("colours: %d\n", colourCount);
    for (i = 0; i < colourCount && i < 8; i++) {
        int a, b;
        /* the most common first: a straight selection sort of the first eight */
        for (a = i + 1; a < colourCount; a++) {
            if (colours[a].count > colours[i].count) {
                Colour t = colours[i];
                colours[i] = colours[a];
                colours[a] = t;
            }
        }
        b = i;
        printf("colour %06x %ld\n", colours[b].rgb, colours[b].count);
    }
    return 0;
}
