/* apkdraw_colour_test.c — a colour state list is a drawable.
 *
 * A file under res/color is a <selector> whose items name android:color instead of
 * android:drawable, and Android resolves it into a ColorDrawable. AppCompat's
 * windowBackground is usually one of these (a light theme's page colour), and
 * a window that cannot rasterise it paints the theme's fallback — black —
 * behind the app's own views. The runtime used to answer "a <selector> has no
 * default item to draw" for the whole shape.
 *
 * This builds the compiled XML the way aapt2 does (chunked AXML inside a
 * stored zip entry), then asks the drawable loader for it and reads the pixels
 * back: the default item's colour at the size the caller asked for, one pixel
 * when it asked for none, the state-only item ignored, and a selector with no
 * default item still refused with a reason.
 *
 * Usage: apkdraw_colour_test
 * Exit 0 when every drawable check passed.
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "apkdraw.h"
#include "apkzip.h"
#include "fixture_apk.h"

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? ": " : "", detail ? detail : "");
        failures++;
    }
}

/* One attribute of a compiled element: name pool index, typed value. */
typedef struct {
    int name;
    uint8_t type;
    uint32_t data;
} ColAttr;

typedef struct {
    int tag;
    int nattrs;
    ColAttr attrs[3];
} ColElem;

/* The string pool every document below shares, in order. */
enum {
    S_ANDROID, S_URI, S_SELECTOR, S_ITEM, S_COLOR, S_STATE, S_COUNT
};
static const char *const kStrings[S_COUNT] = {
    "android",
    "http://schemas.android.com/apk/res/android",
    "selector",
    "item",
    "color",
    "state_pressed",
};

/* Write `root` and its children as a compiled XML document. Every element
 * here opens and closes with no children of its own, which is the shape both
 * a colour state list and a drawable selector have. */
static void documentXml(FxBuf *out, const ColElem *root, const ColElem *kids, int nkids) {
    size_t start = out->n, mapAt, mapSize;

    fx_stringPool(out, kStrings, S_COUNT, 1);
    /* resource map: one (zero) id per pool string, as aapt2 writes for names
     * it has no id for */
    mapAt = out->n;
    fx_u16(out, 0x0180);
    fx_u16(out, 8);
    fx_u32(out, 0);
    for (int i = 0; i < S_COUNT; i++) fx_u32(out, 0);
    fx_set32(out, mapAt + 4, (uint32_t)(out->n - mapAt));
    mapSize = out->n - mapAt;

    /* start namespace: prefix "android", the schema uri */
    fx_u16(out, 0x0100);
    fx_u16(out, 16);
    fx_u32(out, 24);
    fx_u32(out, 1);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, S_ANDROID);
    fx_u32(out, S_URI);

    /* the root, then each child (open and close), then the root's close */
    for (int k = 0; k <= nkids; k++) {
        const ColElem *e = k == 0 ? root : &kids[k - 1];
        {
            fx_u16(out, 0x0102);
            fx_u16(out, 16);
            fx_u32(out, (uint32_t)(16 + 20 + 20 * e->nattrs));
            fx_u32(out, (uint32_t)k + 2);
            fx_u32(out, 0xffffffffu);
            fx_u32(out, 0xffffffffu);
            fx_u32(out, (uint32_t)e->tag);
            fx_u16(out, 20);
            fx_u16(out, 20);
            fx_u16(out, (unsigned)e->nattrs);
            fx_u16(out, 0);
            fx_u16(out, 0);
            fx_u16(out, 0);
            for (int a = 0; a < e->nattrs; a++) {
                fx_u32(out, S_URI);          /* the namespace the name is in */
                fx_u32(out, (uint32_t)e->attrs[a].name);
                fx_u32(out, 0xffffffffu);    /* typed value, not a raw string */
                fx_u16(out, 8);
                fx_u8(out, 0);
                fx_u8(out, e->attrs[a].type);
                fx_u32(out, e->attrs[a].data);
            }
        }
        if (k > 0) {
            fx_u16(out, 0x0103);
            fx_u16(out, 16);
            fx_u32(out, 24);
            fx_u32(out, (uint32_t)k + 2);
            fx_u32(out, 0xffffffffu);
            fx_u32(out, 0xffffffffu);
            fx_u32(out, (uint32_t)e->tag);
        }
    }
    /* close the root last: the order above opened it first */
    fx_u16(out, 0x0103);
    fx_u16(out, 16);
    fx_u32(out, 24);
    fx_u32(out, (uint32_t)nkids + 2);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, (uint32_t)root->tag);

    /* end namespace */
    fx_u16(out, 0x0101);
    fx_u16(out, 16);
    fx_u32(out, 24);
    fx_u32(out, 1);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, S_ANDROID);
    fx_u32(out, S_URI);

    /* the document header the chunks hang off */
    (void)mapSize;
    {
        FxBuf hdr;
        memset(&hdr, 0, sizeof hdr);
        fx_u16(&hdr, 0x0003);
        fx_u16(&hdr, 8);
        fx_u32(&hdr, (uint32_t)(out->n - start + 8));
        if (!hdr.oom && !out->oom) {
            fx_reserve(out, 8);
            if (!out->oom) {
                memmove(out->p + start + 8, out->p + start, out->n - start);
                memcpy(out->p + start, hdr.p, 8);
                out->n += 8;
            }
        }
        fx_free(&hdr);
    }
}

static int buildApk(const char *path, char *err, size_t cap) {
    FxBuf accent, stateful, empty, arsc;
    FxEntry e[4];
    int rc;
    ColElem root, kids[2], only[1], none[1];

    memset(&accent, 0, sizeof accent);
    memset(&stateful, 0, sizeof stateful);
    memset(&empty, 0, sizeof empty);
    memset(&arsc, 0, sizeof arsc);
    /* The loader takes a resource table for the `@` references a drawable's
     * attributes can hold, so a real APK's table goes in beside the files. */
    fx_arsc(&arsc);
    memset(&root, 0, sizeof root);
    memset(&kids, 0, sizeof kids);
    memset(&only, 0, sizeof only);

    /* <selector> with a pressed-only item first, then the default one: the
     * selector's own state item must not be what the runtime draws. */
    root.tag = S_SELECTOR;
    kids[0].tag = S_ITEM;
    kids[0].nattrs = 2;
    kids[0].attrs[0] = (ColAttr){S_STATE, 0x12, 1};        /* state_pressed */
    kids[0].attrs[1] = (ColAttr){S_COLOR, 0x1c, 0xFFFF0000u}; /* red */
    kids[1].tag = S_ITEM;
    kids[1].nattrs = 1;
    kids[1].attrs[0] = (ColAttr){S_COLOR, 0x1c, 0xFF003366u}; /* the page colour */
    documentXml(&accent, &root, kids, 2);

    /* a selector whose only item is stateful: no default, so no drawable */
    root.tag = S_SELECTOR;
    only[0].tag = S_ITEM;
    only[0].nattrs = 2;
    only[0].attrs[0] = (ColAttr){S_STATE, 0x12, 1};
    only[0].attrs[1] = (ColAttr){S_COLOR, 0x1c, 0xFFFF0000u};
    documentXml(&stateful, &root, only, 1);

    /* a selector whose item names neither a drawable nor a colour: nothing to
     * draw, which is the shape the loader must still refuse by name */
    root.tag = S_SELECTOR;
    none[0].tag = S_ITEM;
    none[0].nattrs = 1;
    none[0].attrs[0] = (ColAttr){S_STATE, 0x12, 1};
    documentXml(&empty, &root, none, 1);

    if (accent.oom || stateful.oom || empty.oom || arsc.oom) {
        snprintf(err, cap, "out of memory building the drawable fixture");
        fx_free(&accent);
        fx_free(&stateful);
        fx_free(&arsc);
        return -1;
    }
    memset(e, 0, sizeof e);
    e[0].name = "res/color/accent.xml";
    e[0].data = accent.p;
    e[0].len = accent.n;
    e[1].name = "res/color/stateful.xml";
    e[1].data = stateful.p;
    e[1].len = stateful.n;
    e[2].name = "res/color/empty.xml";
    e[2].data = empty.p;
    e[2].len = empty.n;
    e[3].name = "resources.arsc";
    e[3].data = arsc.p;
    e[3].len = arsc.n;
    rc = fx_writeZip(path, e, 4, err, cap);
    fx_free(&accent);
    fx_free(&stateful);
    fx_free(&empty);
    fx_free(&arsc);
    return rc;
}

int main(void) {
    char err[600] = "";
    char path[512];
    ApakZip *zip;
    ApakRes *res;
    ApakDraw *d;
    int i, same = 1;

    snprintf(path, sizeof path, "apkdraw-colour-%u.apk", 0u);
    if (buildApk(path, err, sizeof err) != 0) {
        printf("FAIL: cannot build the drawable fixture: %s\n", err);
        return 1;
    }
    zip = apak_zipOpen(path, err, sizeof err);
    if (!zip) {
        printf("FAIL: cannot open the drawable fixture: %s\n", err);
        remove(path);
        return 1;
    }
    {
        const ApakZipEntry *ae = apak_zipFind(zip, "resources.arsc");
        size_t alen = 0;
        void *abytes = ae ? apak_zipReadAll(zip, ae, 8u << 20, &alen, err, sizeof err) : NULL;
        res = abytes ? apak_resOpen(abytes, alen, err, sizeof err) : NULL;
        if (abytes) free(abytes);
        if (!res) {
            printf("FAIL: cannot open the fixture's resource table: %s\n", err);
            apak_zipClose(zip);
            remove(path);
            return 1;
        }
        apak_resSetConfig(res, 34, 160);
    }

    /* The runtime asks for the size the view it fills has. */
    err[0] = '\0';
    d = apak_drawLoadPath(res, zip, "res/color/accent.xml", 6, 4, 160, err, sizeof err);
    check(d != NULL, "a colour state list is a drawable", d ? NULL : (err[0] ? err : "(no reason given)"));
    if (d) {
        check(d->w == 6 && d->h == 4, "it takes the size its caller asked for", NULL);
        for (i = 0; i < d->w * d->h; i++)
            if (d->px[i] != 0xFF003366u) same = 0;
        check(same, "every pixel is the default item's colour, not the state-only item's", NULL);
        apak_drawClose(d);
    }

    /* A caller with no size of its own (a background before the first layout
     * pass) gets one pixel it can stretch. */
    err[0] = '\0';
    d = apak_drawLoadPath(res, zip, "res/color/accent.xml", 0, 0, 160, err, sizeof err);
    check(d != NULL && d->w == 1 && d->h == 1 && d->px && d->px[0] == 0xFF003366u,
          "an intrinsic-size request gives one pixel of that colour", d ? NULL : (err[0] ? err : "(no reason)"));
    if (d) apak_drawClose(d);

    /* Android's colour list falls back to its last item when no state
     * matches, so a list with no default one still draws that item. */
    err[0] = '\0';
    d = apak_drawLoadPath(res, zip, "res/color/stateful.xml", 4, 4, 160, err, sizeof err);
    check(d != NULL && d->px && d->px[0] == 0xFFFF0000u,
          "a list with no default item draws its last item, as Android does",
          d ? NULL : (err[0] ? err : "(no reason)"));
    if (d) apak_drawClose(d);

    /* Nothing to draw at all is still an error with a reason, not a blank. */
    err[0] = '\0';
    d = apak_drawLoadPath(res, zip, "res/color/empty.xml", 4, 4, 160, err, sizeof err);
    check(d == NULL && strstr(err, "no default item") != NULL,
          "a selector with neither a colour nor a drawable is refused by name",
          d ? "it drew something" : err);
    if (d) apak_drawClose(d);

    apak_resClose(res);
    apak_zipClose(zip);
    remove(path);
    if (failures) {
        printf("FAIL: %d drawable checks failed\n", failures);
        return 1;
    }
    printf("SUCCESS: every colour-state-list check passed\n");
    return 0;
}
