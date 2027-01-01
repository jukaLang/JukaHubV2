/* fixture_apk.h — an APK whose screen comes from an XML layout, built here.
 *
 * The runtime tests need an APK that really depends on a compiled layout: a
 * resources.arsc that maps R.layout.main to res/layout/main.xml (and the
 * strings, colours, dimensions and view ids that layout refers to), plus the
 * compiled layout itself. Nothing checked in has one, so this header builds it
 * byte by byte — a zip with stored entries, a resource table and a binary XML
 * file, each written the way aapt/aapt2 write them.
 *
 * The fixture is fixed and documented below; both the parser test and the
 * inflation test read the same ids, so a disagreement fails loudly.
 */
#ifndef ANDROIDRT_FIXTURE_APK_H
#define ANDROIDRT_FIXTURE_APK_H

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

/* ── the fixture's resources ──────────────────────────────────────── */
#define FX_LAYOUT_MAIN    0x7f010000u
#define FX_LAYOUT_MERGE   0x7f010001u /* a <merge>-rooted layout */
#define FX_STRING_HELLO   0x7f020000u /* "Hello from a layout" */
#define FX_STRING_PRESS   0x7f020001u /* "Press me" */
#define FX_STRING_APP     0x7f020002u /* "Layout Fixture" */
#define FX_COLOR_SCREEN   0x7f030000u /* 0xFF102030 — the screen's background */
#define FX_COLOR_INK      0x7f030001u /* 0xFFFFFFFF — the title's text */
#define FX_COLOR_TITLEBG  0x7f030002u /* 0xFF204060 — the title's background */
#define FX_COLOR_BUTTONBG 0x7f030003u /* 0xFF3060A0 — the button's background */
#define FX_COLOR_ALPHABG  0x7f030004u /* 0xFF4080C0 — drawn at android:alpha=".5" */
#define FX_DIMEN_PAD      0x7f040000u /* 8dp  — the root's padding */
#define FX_DIMEN_TITLE    0x7f040001u /* 20dp — the title's text size */
#define FX_ID_ROOT        0x7f050000u
#define FX_ID_TITLE       0x7f050001u
#define FX_ID_ACTION      0x7f050002u
#define FX_ID_MERGE_ROW   0x7f050003u /* a child of the merge */
#define FX_ID_MERGE_ODD   0x7f050004u /* a child whose class is missing */
#define FX_ID_APPCOMPAT   0x7f050005u /* a library widget tag, aliased to a framework one */
#define FX_ID_FADED       0x7f050006u /* android:alpha=".5" over alphabg */
#define FX_ID_PHOTO       0x7f050007u /* an ImageView with android:scaleType */
#define FX_STYLE_THEME    0x7f060000u /* a style with a color ref and a framework color ref */
#define FX_XML_SHORTCUT   0x7f070000u /* a static-shortcut XML with an <intent> and <extra> */

/* Framework attribute ids the compiled layout carries (android:* attrs). */
#define FX_ATTR_ID            0x010100d0u
#define FX_ATTR_BACKGROUND    0x010100d4u
#define FX_ATTR_PADDING       0x010100d5u
#define FX_ATTR_TEXT          0x0101014fu
#define FX_ATTR_TEXTCOLOR     0x01010098u
#define FX_ATTR_TEXTSIZE      0x01010095u
#define FX_ATTR_ORIENTATION   0x010100c4u
#define FX_ATTR_LAYOUT_WIDTH  0x010100f4u
#define FX_ATTR_LAYOUT_HEIGHT 0x010100f5u
#define FX_ATTR_SCALE_TYPE    0x0101011du /* android:scaleType, an enum int */
#define FX_ATTR_ALPHA         0x0101031fu /* android:alpha, a float */
#define FX_ATTR_INTENT_ACTION 0x0101002du
#define FX_ATTR_TARGET_PACKAGE 0x01010021u
#define FX_ATTR_TARGET_CLASS  0x0101002fu
#define FX_ATTR_EXTRA_NAME    0x01010003u
#define FX_ATTR_EXTRA_VALUE   0x01010024u

#define FX_NS_ANDROID "http://schemas.android.com/apk/res/android"

/* Empty type chunks written before the real ones, so the table has more chunks
 * than the fixed cap the reader used to have (128). */
#define FX_PAD_CHUNKS 140

/* The view tags the fixture's layout contains, in document order. */
#define FX_TAG_ROOT   "LinearLayout"
#define FX_TAG_TITLE  "TextView"
#define FX_TAG_ACTION "Button"
#define FX_TAG_ODD    "com.example.vendor.FancyChart" /* unknown to the runtime */
#define FX_TAG_MERGE  "merge"
/* A tag a modern layout carries for the framework widget it wraps. */
#define FX_TAG_APPCOMPAT "androidx.appcompat.widget.AppCompatTextView"
#define FX_TAG_IMAGE "ImageView" /* the picture's own scale type */

/* ── byte buffer ──────────────────────────────────────────────────── */
typedef struct {
    uint8_t *p;
    size_t n, cap;
    int oom;
} FxBuf;

static void fx_reserve(FxBuf *b, size_t extra) {
    if (b->oom || b->n + extra <= b->cap) return;
    {
        size_t cap = b->cap ? b->cap : 256;
        uint8_t *np;
        while (cap < b->n + extra) cap *= 2;
        np = (uint8_t *)realloc(b->p, cap);
        if (!np) {
            b->oom = 1;
            return;
        }
        b->p = np;
        b->cap = cap;
    }
}
static void fx_put(FxBuf *b, const void *p, size_t n) {
    fx_reserve(b, n);
    if (b->oom) return;
    memcpy(b->p + b->n, p, n);
    b->n += n;
}
static void fx_u8(FxBuf *b, unsigned v) {
    uint8_t x = (uint8_t)v;
    fx_put(b, &x, 1);
}
static void fx_u16(FxBuf *b, unsigned v) {
    uint8_t x[2] = {(uint8_t)(v & 0xff), (uint8_t)((v >> 8) & 0xff)};
    fx_put(b, x, 2);
}
static void fx_u32(FxBuf *b, uint32_t v) {
    uint8_t x[4] = {(uint8_t)(v & 0xff), (uint8_t)((v >> 8) & 0xff), (uint8_t)((v >> 16) & 0xff),
                    (uint8_t)((v >> 24) & 0xff)};
    fx_put(b, x, 4);
}
static void fx_zeros(FxBuf *b, size_t n) {
    size_t i;
    for (i = 0; i < n; i++) fx_u8(b, 0);
}
static void fx_pad4(FxBuf *b) {
    while (b->n % 4) fx_u8(b, 0);
}
static void fx_free(FxBuf *b) {
    free(b->p);
    b->p = NULL;
    b->n = b->cap = 0;
}
static void fx_set32(FxBuf *b, size_t at, uint32_t v) {
    if (at + 4 > b->n) return;
    b->p[at] = (uint8_t)v;
    b->p[at + 1] = (uint8_t)(v >> 8);
    b->p[at + 2] = (uint8_t)(v >> 16);
    b->p[at + 3] = (uint8_t)(v >> 24);
}

/* ── string pool ──────────────────────────────────────────────────── */
/* A ResStringPool chunk. UTF-8 pools are what aapt2 writes for the global
 * pool; the type and key pools are UTF-16 in a real table, so the builder
 * writes both shapes and the parser sees each. */
static void fx_stringPool(FxBuf *out, const char *const *s, int count, int utf8) {
    size_t start = out->n, offs, strs;
    fx_u16(out, 0x0001);   /* RES_STRING_POOL_TYPE */
    fx_u16(out, 28);       /* header size */
    fx_u32(out, 0);        /* size (patched) */
    fx_u32(out, (uint32_t)count);
    fx_u32(out, 0);        /* styleCount */
    fx_u32(out, utf8 ? 0x100 : 0);
    fx_u32(out, 0);        /* stringsStart (patched) */
    fx_u32(out, 0);        /* stylesStart */
    offs = out->n;
    fx_zeros(out, 4u * (size_t)count);
    strs = out->n;
    for (int i = 0; i < count; i++) {
        const char *t = s[i] ? s[i] : "";
        size_t len = strlen(t);
        fx_set32(out, offs + 4u * (size_t)i, (uint32_t)(out->n - strs));
        if (utf8) {
            if (len > 0x7f) {
                fx_u8(out, (unsigned)(0x80 | (len >> 8)));
                fx_u8(out, (unsigned)(len & 0xff));
            } else {
                fx_u8(out, (unsigned)len);
            }
            fx_u8(out, (unsigned)len); /* UTF-8 byte count (ASCII here) */
            fx_put(out, t, len);
            fx_u8(out, 0);
        } else {
            fx_u16(out, (unsigned)len);
            for (size_t k = 0; k < len; k++) fx_u16(out, (unsigned char)t[k]);
            fx_u16(out, 0);
        }
    }
    fx_pad4(out);
    fx_set32(out, start + 4, (uint32_t)(out->n - start)); /* size */
    fx_set32(out, start + 20, (uint32_t)(strs - start));  /* stringsStart */
}

/* ── binary XML ───────────────────────────────────────────────────── */
typedef struct {
    const char *attrName; /* pool name, also the resource-map entry */
    uint32_t attrId;      /* framework id, 0 when none */
    uint32_t raw;         /* string pool index for the raw value, 0 when typed */
    uint8_t type;
    uint32_t data;
} FxAttr;

typedef struct {
    int tag; /* string-pool index of the element name */
    int nattrs;
    FxAttr attrs[8];
} FxElem;

/* Build res/layout/main.xml as compiled XML, or res/layout/merged.xml: the
 * first is a LinearLayout, the second is a <merge> whose children go into the
 * root the caller supplies (real Android's merge). */
static void fx_documentXml(FxBuf *out, int asMerge) {
    /* attribute-name strings first; their indexes feed the resource map */
    static const char *const names[] = {
        "android", "id", "orientation", "background", "padding", "layout_width", "layout_height",
        "text", "textColor", "textSize", "xmlns", "scaleType", "alpha",
    };
    enum { N_NS, N_ID, N_ORIENT, N_BG, N_PAD, N_W, N_H, N_TEXT, N_TCOLOR, N_TSIZE, N_XMLNS, N_STYPE, N_ALPHA,
           N_NAMES };
    static const uint32_t ids[] = {
        0, FX_ATTR_ID, FX_ATTR_ORIENTATION, FX_ATTR_BACKGROUND, FX_ATTR_PADDING, FX_ATTR_LAYOUT_WIDTH,
        FX_ATTR_LAYOUT_HEIGHT, FX_ATTR_TEXT, FX_ATTR_TEXTCOLOR, FX_ATTR_TEXTSIZE, 0, FX_ATTR_SCALE_TYPE,
        FX_ATTR_ALPHA,
    };
    /* value strings, then the element tags */
    static const char *const vals[] = {
        FX_NS_ANDROID, FX_TAG_ROOT, FX_TAG_TITLE, FX_TAG_ACTION, FX_TAG_ODD, FX_TAG_MERGE, FX_TAG_APPCOMPAT,
        FX_TAG_IMAGE,
    };
    enum { V_NS, V_ROOT, V_TITLE, V_ACTION, V_ODD, V_MERGE, V_APPCOMPAT, V_IMAGE, V_COUNT };
    size_t start = out->n, poolAt, mapAt, mapSize;

    /* The document's string pool: attribute names, then values and tags. */
    {
        char **all = (char **)calloc(N_NAMES + V_COUNT, sizeof(char *));
        int n = 0;
        for (int i = 0; i < N_NAMES; i++) all[n++] = (char *)names[i];
        for (int i = 0; i < V_COUNT; i++) all[n++] = (char *)vals[i];
        fx_stringPool(out, (const char *const *)all, n, 1);
        free(all);
    }
    /* resource map: one id per pool string, in order */
    mapAt = out->n;
    fx_u16(out, 0x0180);
    fx_u16(out, 8);
    fx_u32(out, 0);
    for (int i = 0; i < N_NAMES; i++) fx_u32(out, ids[i]);
    for (int i = 0; i < V_COUNT; i++) fx_u32(out, 0);
    fx_set32(out, mapAt + 4, (uint32_t)(out->n - mapAt));
    mapSize = out->n - mapAt;

    /* start namespace */
    fx_u16(out, 0x0100);
    fx_u16(out, 16);
    fx_u32(out, 24);
    fx_u32(out, 1);              /* line */
    fx_u32(out, 0xffffffffu);    /* comment */
    fx_u32(out, N_NS);           /* prefix "android" */
    fx_u32(out, N_NAMES + V_NS); /* uri */
    /* end namespace comes last; remember its position by writing it now and
     * patching order is not needed — AXML allows it before the root. */

    /* element list */
    {
        FxElem e[7];
        memset(e, 0, sizeof e);
        if (asMerge) {
            /* <merge>: no view of its own, so no attributes either */
            e[0].tag = V_MERGE;
        } else {
            e[0].tag = V_ROOT;
            e[0].nattrs = 5;
            e[0].attrs[0] = (FxAttr){"xmlns", 0, N_NAMES + V_NS, 0x03, N_NAMES + V_NS};
            e[0].attrs[1] = (FxAttr){"id", FX_ATTR_ID, 0, 0x01, FX_ID_ROOT};
            e[0].attrs[2] = (FxAttr){"orientation", FX_ATTR_ORIENTATION, 0, 0x10, 1}; /* vertical */
            e[0].attrs[3] = (FxAttr){"background", FX_ATTR_BACKGROUND, 0, 0x01, FX_COLOR_SCREEN};
            e[0].attrs[4] = (FxAttr){"padding", FX_ATTR_PADDING, 0, 0x01, FX_DIMEN_PAD};
        }

        e[1].tag = V_TITLE;
        e[1].nattrs = 7;
        e[1].attrs[0] = (FxAttr){"id", FX_ATTR_ID, 0, 0x01,
                                  asMerge ? FX_ID_MERGE_ROW : FX_ID_TITLE};
        e[1].attrs[1] = (FxAttr){"layout_width", FX_ATTR_LAYOUT_WIDTH, 0, 0x10, 0xffffffffu};  /* match_parent */
        e[1].attrs[2] = (FxAttr){"layout_height", FX_ATTR_LAYOUT_HEIGHT, 0, 0x10, 0xfffffffeu}; /* wrap_content */
        e[1].attrs[3] = (FxAttr){"text", FX_ATTR_TEXT, 0, 0x01, FX_STRING_HELLO};
        e[1].attrs[4] = (FxAttr){"textColor", FX_ATTR_TEXTCOLOR, 0, 0x01, FX_COLOR_INK};
        e[1].attrs[5] = (FxAttr){"textSize", FX_ATTR_TEXTSIZE, 0, 0x01, FX_DIMEN_TITLE};
        e[1].attrs[6] = (FxAttr){"background", FX_ATTR_BACKGROUND, 0, 0x01, FX_COLOR_TITLEBG};

        e[2].tag = V_ACTION;
        e[2].nattrs = 5;
        e[2].attrs[0] = (FxAttr){"id", FX_ATTR_ID, 0, 0x01, FX_ID_ACTION};
        e[2].attrs[1] = (FxAttr){"layout_width", FX_ATTR_LAYOUT_WIDTH, 0, 0x10, 0xffffffffu}; /* match_parent */
        /* 48dp written as a literal dimension: unit 1 (dp), value in bits 8.. */
        e[2].attrs[2] = (FxAttr){"layout_height", FX_ATTR_LAYOUT_HEIGHT, 0, 0x05, (48u << 8) | 1u};
        e[2].attrs[3] = (FxAttr){"text", FX_ATTR_TEXT, 0, 0x01, FX_STRING_PRESS};
        e[2].attrs[4] = (FxAttr){"background", FX_ATTR_BACKGROUND, 0, 0x01, FX_COLOR_BUTTONBG};
        /* the button has none of textColor / textSize: the runtime's own
         * defaults must hold for it */

        e[3].tag = V_ODD;
        e[3].nattrs = asMerge ? 3 : 2;
        if (asMerge)
            /* the class is missing, but android:id is a real View's own: a
             * placeholder that drops it leaves findViewById null */
            e[3].attrs[0] = (FxAttr){"id", FX_ATTR_ID, 0, 0x01, FX_ID_MERGE_ODD};
        e[3].attrs[asMerge ? 1 : 0] = (FxAttr){"layout_width", FX_ATTR_LAYOUT_WIDTH, 0, 0x10, 0xffffffffu};
        e[3].attrs[asMerge ? 2 : 1] = (FxAttr){"layout_height", FX_ATTR_LAYOUT_HEIGHT, 0, 0x05, (24u << 8) | 1u};

        /* A widget named by the library that wraps it: Android's AppCompat
         * inflater inflates this as a TextView, so a screen built from such a
         * layout is the app's text and not a placeholder. */
        e[4].tag = V_APPCOMPAT;
        e[4].nattrs = 4;
        e[4].attrs[0] = (FxAttr){"id", FX_ATTR_ID, 0, 0x01, FX_ID_APPCOMPAT};
        e[4].attrs[1] = (FxAttr){"layout_width", FX_ATTR_LAYOUT_WIDTH, 0, 0x10, 0xffffffffu};
        e[4].attrs[2] = (FxAttr){"layout_height", FX_ATTR_LAYOUT_HEIGHT, 0, 0x10, 0xfffffffeu};
        e[4].attrs[3] = (FxAttr){"text", FX_ATTR_TEXT, 0, 0x01, FX_STRING_HELLO};

        /* A plain View faded by the layout alone: android:alpha is a float
         * (0.5f), and the background is what shows the fade — over the root's
         * screen colour it composites to a third colour, not to either one. */
        e[5].tag = V_TITLE;
        e[5].nattrs = 5;
        e[5].attrs[0] = (FxAttr){"id", FX_ATTR_ID, 0, 0x01, FX_ID_FADED};
        e[5].attrs[1] = (FxAttr){"layout_width", FX_ATTR_LAYOUT_WIDTH, 0, 0x10, 0xffffffffu};  /* match_parent */
        e[5].attrs[2] = (FxAttr){"layout_height", FX_ATTR_LAYOUT_HEIGHT, 0, 0x05, (20u << 8) | 1u}; /* 20dp */
        e[5].attrs[3] = (FxAttr){"background", FX_ATTR_BACKGROUND, 0, 0x01, FX_COLOR_ALPHABG};
        e[5].attrs[4] = (FxAttr){"alpha", FX_ATTR_ALPHA, 0, 0x04, 0x3f000000u}; /* 0.5f */

        /* An ImageView that names its scale type from XML, as a layout does
         * for a picture it wants cropped rather than letterboxed. */
        e[6].tag = V_IMAGE;
        e[6].nattrs = 4;
        e[6].attrs[0] = (FxAttr){"id", FX_ATTR_ID, 0, 0x01, FX_ID_PHOTO};
        e[6].attrs[1] = (FxAttr){"layout_width", FX_ATTR_LAYOUT_WIDTH, 0, 0x05, (20u << 8) | 1u}; /* 20dp */
        e[6].attrs[2] = (FxAttr){"layout_height", FX_ATTR_LAYOUT_HEIGHT, 0, 0x05, (10u << 8) | 1u}; /* 10dp */
        e[6].attrs[3] = (FxAttr){"scaleType", FX_ATTR_SCALE_TYPE, 0, 0x10, 6u}; /* CENTER_CROP */

        /* Document order: the root opens, each child opens and closes, and
         * the root closes last — a reader builds the tree from exactly this
         * order, the way it reads a real layout. */
        {
            static const int opens[14] = {1, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 0};
            static const int which[14] = {0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 0};
            for (int k = 0; k < 14; k++) {
                int i = which[k];
                if (opens[k]) {
                    fx_u16(out, 0x0102);
                    fx_u16(out, 16);
                    fx_u32(out, (uint32_t)(16 + 20 + 20 * e[i].nattrs));
                    fx_u32(out, (uint32_t)k + 2); /* line */
                    fx_u32(out, 0xffffffffu);
                    fx_u32(out, 0xffffffffu); /* ns */
                    fx_u32(out, (uint32_t)(N_NAMES + e[i].tag));
                    fx_u16(out, 20); /* attributeStart */
                    fx_u16(out, 20); /* attributeSize */
                    fx_u16(out, (unsigned)e[i].nattrs);
                    fx_u16(out, (unsigned)N_ID);  /* idIndex */
                    fx_u16(out, 0);               /* classIndex */
                    fx_u16(out, 0);               /* styleIndex */
                    for (int a = 0; a < e[i].nattrs; a++) {
                        const FxAttr *at = &e[i].attrs[a];
                        size_t nameSlot = 0;
                        for (int n2 = 0; n2 < N_NAMES; n2++)
                            if (strcmp(names[n2], at->attrName) == 0) nameSlot = (size_t)n2;
                        fx_u32(out, (uint32_t)(N_NAMES + V_NS)); /* ns uri */
                        fx_u32(out, (uint32_t)nameSlot);
                        fx_u32(out, at->raw);
                        fx_u16(out, 8);          /* Res_value size */
                        fx_u8(out, 0);           /* res0 */
                        fx_u8(out, at->type);
                        fx_u32(out, at->data);
                    }
                } else {
                    fx_u16(out, 0x0103);
                    fx_u16(out, 16);
                    fx_u32(out, 24);
                    fx_u32(out, (uint32_t)k + 2);
                    fx_u32(out, 0xffffffffu);
                    fx_u32(out, 0xffffffffu);
                    fx_u32(out, (uint32_t)(N_NAMES + e[i].tag));
                }
            }
        }
    }
    /* end namespace */
    fx_u16(out, 0x0101);
    fx_u16(out, 16);
    fx_u32(out, 24);
    fx_u32(out, 1);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, N_NS);
    fx_u32(out, N_NAMES + V_NS);

    /* outer header */
    (void)poolAt;
    (void)mapSize;
    {
        FxBuf hdr;
        memset(&hdr, 0, sizeof hdr);
        fx_u16(&hdr, 0x0003);
        fx_u16(&hdr, 8);
        fx_u32(&hdr, (uint32_t)(out->n - start + 8));
        if (!hdr.oom) {
            /* prepend: move the body right by 8 bytes */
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

/* res/xml/shortcut.xml: a static shortcut shaped like Tasks' own. Its
 * <intent> carries action, targetPackage and targetClass plus a nested
 * <extra android:value="0">; Intent.parseIntent must parse the subtree and
 * stop on the </intent> end tag, as Android's parser does. */
static void fx_xmlStart(FxBuf *out, uint32_t tag, uint32_t line, int n,
                        const uint32_t *attrName, const uint32_t *attrRaw,
                        const uint8_t *attrType, const uint32_t *attrData) {
    fx_u16(out, 0x0102);
    fx_u16(out, 16);
    fx_u32(out, (uint32_t)(16 + 20 + 20 * n));
    fx_u32(out, line);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, tag);
    fx_u16(out, 20);
    fx_u16(out, 20);
    fx_u16(out, (unsigned)n);
    fx_u16(out, 0);
    fx_u16(out, 0);
    fx_u16(out, 0);
    for (int i = 0; i < n; i++) {
        fx_u32(out, 0xffffffffu);
        fx_u32(out, attrName[i]);
        fx_u32(out, attrRaw[i]);
        fx_u16(out, 8);
        fx_u8(out, 0);
        fx_u8(out, attrType[i]);
        fx_u32(out, attrData[i]);
    }
}
static void fx_xmlEnd(FxBuf *out, uint32_t tag, uint32_t line) {
    fx_u16(out, 0x0103);
    fx_u16(out, 16);
    fx_u32(out, 24);
    fx_u32(out, line);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, 0xffffffffu);
    fx_u32(out, tag);
}
static void fx_shortcutXml(FxBuf *out) {
    static const char *const names[] = {
        "android", "action", "targetPackage", "targetClass", "name", "value",
    };
    enum { N_NS, N_ACTION, N_TP, N_TC, N_NAME, N_VALUE, N_NAMES };
    static const uint32_t ids[] = {
        0, FX_ATTR_INTENT_ACTION, FX_ATTR_TARGET_PACKAGE, FX_ATTR_TARGET_CLASS,
        FX_ATTR_EXTRA_NAME, FX_ATTR_EXTRA_VALUE,
    };
    static const char *const vals[] = {
        FX_NS_ANDROID, "shortcuts", "shortcut", "intent", "extra",
        "android.intent.action.VIEW", "org.tasks", "com.todoroo.astrid.activity.MainActivity", "open_task",
    };
    enum { V_NS, V_SHORTCUTS, V_SHORTCUT, V_INTENT, V_EXTRA, V_ACTION, V_PKG, V_CLASS, V_NAME, V_COUNT };
    size_t start = out->n, mapAt;
    {
        char *all[32];
        int n = 0;
        for (int i = 0; i < N_NAMES; i++) all[n++] = (char *)names[i];
        for (int i = 0; i < V_COUNT; i++) all[n++] = (char *)vals[i];
        fx_stringPool(out, (const char *const *)all, n, 1);
    }
    mapAt = out->n;
    fx_u16(out, 0x0180);
    fx_u16(out, 8);
    fx_u32(out, 0);
    for (int i = 0; i < N_NAMES; i++) fx_u32(out, ids[i]);
    for (int i = 0; i < V_COUNT; i++) fx_u32(out, 0);
    fx_set32(out, mapAt + 4, (uint32_t)(out->n - mapAt));
    fx_xmlStart(out, (uint32_t)(N_NAMES + V_SHORTCUTS), 1, 0, NULL, NULL, NULL, NULL);
    fx_xmlStart(out, (uint32_t)(N_NAMES + V_SHORTCUT), 2, 0, NULL, NULL, NULL, NULL);
    {
        uint32_t an[3] = {N_ACTION, N_TP, N_TC};
        uint32_t ar[3] = {N_NAMES + V_ACTION, N_NAMES + V_PKG, N_NAMES + V_CLASS};
        uint8_t at[3] = {0x03, 0x03, 0x03};
        uint32_t ad[3] = {N_NAMES + V_ACTION, N_NAMES + V_PKG, N_NAMES + V_CLASS};
        fx_xmlStart(out, (uint32_t)(N_NAMES + V_INTENT), 3, 3, an, ar, at, ad);
    }
    {
        uint32_t an[2] = {N_NAME, N_VALUE};
        uint32_t ar[2] = {N_NAMES + V_NAME, 0xffffffffu};
        uint8_t at[2] = {0x03, 0x10};
        uint32_t ad[2] = {N_NAMES + V_NAME, 0};
        fx_xmlStart(out, (uint32_t)(N_NAMES + V_EXTRA), 4, 2, an, ar, at, ad);
    }
    fx_xmlEnd(out, (uint32_t)(N_NAMES + V_EXTRA), 4);
    fx_xmlEnd(out, (uint32_t)(N_NAMES + V_INTENT), 5);
    fx_xmlEnd(out, (uint32_t)(N_NAMES + V_SHORTCUT), 6);
    fx_xmlEnd(out, (uint32_t)(N_NAMES + V_SHORTCUTS), 7);
    {
        FxBuf hdr;
        memset(&hdr, 0, sizeof hdr);
        fx_u16(&hdr, 0x0003);
        fx_u16(&hdr, 8);
        fx_u32(&hdr, (uint32_t)(out->n - start + 8));
        fx_reserve(out, 8);
        if (!out->oom && !hdr.oom) {
            memmove(out->p + start + 8, out->p + start, out->n - start);
            memcpy(out->p + start, hdr.p, 8);
            out->n += 8;
        }
        fx_free(&hdr);
    }
}

/* ── resources.arsc ───────────────────────────────────────────────── */
/* One type's entries: name (key) and value, all in the default config. */
typedef struct {
    const char *type;
    const char *names[8];
    uint32_t ids[8];
    uint8_t types[8];
    uint32_t data[8];
    int count;
} FxType;

static void fx_arsc(FxBuf *out) {
    /* global value strings, indexed by TYPE_STRING data */
    static const char *const global[] = {
        "res/layout/main.xml",
        "Hello from a layout",
        "Press me",
        "Layout Fixture",
        "res/layout/merged.xml",
        "res/xml/shortcut.xml",
        "Hallo aus einem Layout",
        "Druck mich",
        "Layout-Beispiel",
    };
    FxType types[7];
    static const char *const typeNames[] = {"layout", "string", "color", "dimen", "id", "style", "xml"};
    size_t start = out->n, pkgAt, pkgHdr, typeStrAt, keyStrAt;
    FxBuf typePool, keyPool;
    char keyNames[40][32];
    int keyCount = 0;

    memset(types, 0, sizeof types);
    memset(&typePool, 0, sizeof typePool);
    memset(&keyPool, 0, sizeof keyPool);

    types[0].type = "layout";
    types[0].names[0] = "main";
    types[0].ids[0] = FX_LAYOUT_MAIN;
    types[0].types[0] = 0x03;
    types[0].data[0] = 0;
    types[0].names[1] = "merged";
    types[0].ids[1] = FX_LAYOUT_MERGE;
    types[0].types[1] = 0x03;
    types[0].data[1] = 4;
    types[0].count = 2;

    types[1].type = "string";
    types[1].names[0] = "hello";
    types[1].ids[0] = FX_STRING_HELLO;
    types[1].types[0] = 0x03;
    types[1].data[0] = 1;
    types[1].names[1] = "press";
    types[1].ids[1] = FX_STRING_PRESS;
    types[1].types[1] = 0x03;
    types[1].data[1] = 2;
    types[1].names[2] = "app_name";
    types[1].ids[2] = FX_STRING_APP;
    types[1].types[2] = 0x03;
    types[1].data[2] = 3;
    types[1].count = 3;

    types[2].type = "color";
    types[2].names[0] = "screen";
    types[2].ids[0] = FX_COLOR_SCREEN;
    types[2].types[0] = 0x1c; /* INT_COLOR_ARGB8 */
    types[2].data[0] = 0xff102030u;
    types[2].names[1] = "ink";
    types[2].ids[1] = FX_COLOR_INK;
    types[2].types[1] = 0x1c;
    types[2].data[1] = 0xffffffffu;
    types[2].names[2] = "titlebg";
    types[2].ids[2] = FX_COLOR_TITLEBG;
    types[2].types[2] = 0x1c;
    types[2].data[2] = 0xff204060u;
    types[2].names[3] = "buttonbg";
    types[2].ids[3] = FX_COLOR_BUTTONBG;
    types[2].types[3] = 0x1c;
    types[2].data[3] = 0xff3060a0u;
    types[2].names[4] = "alphabg";
    types[2].ids[4] = FX_COLOR_ALPHABG;
    types[2].types[4] = 0x1c;
    types[2].data[4] = 0xff4080c0u;
    types[2].count = 5;

    types[3].type = "dimen";
    types[3].names[0] = "pad";
    types[3].ids[0] = FX_DIMEN_PAD;
    types[3].types[0] = 0x05;
    types[3].data[0] = (8u << 8) | 1u; /* 8dp */
    types[3].names[1] = "title";
    types[3].ids[1] = FX_DIMEN_TITLE;
    types[3].types[1] = 0x05;
    types[3].data[1] = (20u << 8) | 1u; /* 20sp? dp: unit 1 = dp */
    types[3].count = 2;

    types[4].type = "id";
    types[4].names[0] = "root";
    types[4].ids[0] = FX_ID_ROOT;
    types[4].types[0] = 0x01;
    types[4].data[0] = FX_ID_ROOT;
    types[4].names[1] = "title";
    types[4].ids[1] = FX_ID_TITLE;
    types[4].types[1] = 0x01;
    types[4].data[1] = FX_ID_TITLE;
    types[4].names[2] = "action";
    types[4].ids[2] = FX_ID_ACTION;
    types[4].types[2] = 0x01;
    types[4].data[2] = FX_ID_ACTION;
    types[4].names[3] = "faded";
    types[4].ids[3] = FX_ID_FADED;
    types[4].types[3] = 0x01;
    types[4].data[3] = FX_ID_FADED;
    types[4].names[4] = "photo";
    types[4].ids[4] = FX_ID_PHOTO;
    types[4].types[4] = 0x01;
    types[4].data[4] = FX_ID_PHOTO;
    types[4].count = 5;

    types[5].type = "style";
    types[5].names[0] = "Theme";
    types[5].ids[0] = FX_STYLE_THEME;
    types[5].count = 1;

    types[6].type = "xml";
    types[6].names[0] = "shortcut";
    types[6].ids[0] = FX_XML_SHORTCUT;
    types[6].types[0] = 0x03;
    types[6].data[0] = 5;
    types[6].count = 1;

    fx_stringPool(&typePool, typeNames, 7, 0); /* UTF-16 */
    for (int t = 0; t < 7; t++)
        for (int i = 0; i < types[t].count; i++) {
            snprintf(keyNames[keyCount], sizeof keyNames[keyCount], "%s", types[t].names[i]);
            keyCount++;
        }
    {
        char *ptrs[40];
        for (int i = 0; i < keyCount; i++) ptrs[i] = keyNames[i];
        fx_stringPool(&keyPool, (const char *const *)ptrs, keyCount, 0);
    }

    /* table header */
    fx_u16(out, 0x0002); /* RES_TABLE_TYPE */
    fx_u16(out, 12);
    fx_u32(out, 0);      /* size, patched */
    fx_u32(out, 1);      /* package count */
    fx_stringPool(out, global, (int)(sizeof global / sizeof global[0]), 1);

    /* package */
    pkgAt = out->n;
    fx_u16(out, 0x0200);
    fx_u16(out, 288);
    fx_u32(out, 0); /* size, patched */
    fx_u32(out, 0x7f); /* id */
    {
        /* name: 128 UTF-16 code units */
        const char *nm = "com.example.layoutfixture";
        int i;
        for (i = 0; nm[i] && i < 127; i++) fx_u16(out, (unsigned char)nm[i]);
        for (; i < 128; i++) fx_u16(out, 0);
    }
    pkgHdr = out->n;
    fx_u32(out, 288);            /* typeStrings offset (288) */
    fx_u32(out, 5);              /* lastPublicType */
    fx_u32(out, 288 + (uint32_t)typePool.n); /* keyStrings offset */
    fx_u32(out, (uint32_t)keyCount);         /* lastPublicKey */
    fx_u32(out, 0);                          /* typeIdOffset */
    (void)pkgHdr;

    typeStrAt = out->n;
    fx_put(out, typePool.p, typePool.n);
    keyStrAt = out->n;
    fx_put(out, keyPool.p, keyPool.n);
    (void)typeStrAt;
    (void)keyStrAt;

    /* Padding type chunks: a modern APK's resource table carries one type chunk
     * per resource type *and configuration* (a real one has 187), so this fixture
     * writes 140 empty ones first. A reader that caps its chunk table (the old
     * fixed 128 did) then cannot see any of the five real types below, which is
     * exactly the bug this fixture now guards against. */
    for (int pad = 0; pad < FX_PAD_CHUNKS; pad++) {
        size_t pAt = out->n;
        fx_u16(out, 0x0201);
        fx_u16(out, 20 + 44);
        fx_u32(out, 0);                       /* size, patched */
        fx_u8(out, 0x20);                     /* a type id this fixture has no resources for */
        fx_u8(out, 0);
        fx_u16(out, 0);
        fx_u32(out, 0);                       /* entryCount */
        fx_u32(out, 20 + 44);                 /* entriesStart (no entries) */
        fx_u32(out, 44);                      /* ResTable_config size */
        fx_zeros(out, 40);
        fx_set32(out, pAt + 4, (uint32_t)(out->n - pAt));
    }

    /* type specs and types */
    {
        int keyBase = 0;
        for (int t = 0; t < 7; t++) {
            /* typeSpec */
            fx_u16(out, 0x0202);
            fx_u16(out, 16);
            fx_u32(out, 16 + 4u * (uint32_t)types[t].count);
            fx_u8(out, (unsigned)(t + 1));
            fx_u8(out, 0);
            fx_u16(out, 0);
            fx_u32(out, (uint32_t)types[t].count);
            for (int i = 0; i < types[t].count; i++) fx_u32(out, 0);
        }
        keyBase = 0;
        for (int t = 0; t < 7; t++) {
            size_t tAt = out->n;
            size_t entriesAt, entriesStart;
            /* type: header 20 + config 44 (size 44, rest zero), then offsets */
            fx_u16(out, 0x0201);
            fx_u16(out, 20 + 44);
            fx_u32(out, 0); /* size patched */
            fx_u8(out, (unsigned)(t + 1));
            fx_u8(out, 0);
            fx_u16(out, 0);
            fx_u32(out, (uint32_t)types[t].count); /* entryCount */
            fx_u32(out, 0);                       /* entriesStart patched */
            /* ResTable_config: size=44, then zeros (default configuration) */
            fx_u32(out, 44);
            fx_zeros(out, 40);
            entriesAt = out->n;
            for (int i = 0; i < types[t].count; i++) fx_u32(out, 0xffffffffu); /* patched below */
            /* entriesStart counts from the chunk start and covers the offset
             * table, exactly like aapt's Type chunk. */
            entriesStart = entriesAt - tAt + 4u * (uint32_t)types[t].count;
            fx_set32(out, tAt + 16, (uint32_t)entriesStart);
            /* entries: 8-byte header + 8-byte Res_value; the style type's
             * single entry is a bag map (two attributes) so Theme/
             * TypedArray resolution can be checked. */
            for (int i = 0; i < types[t].count; i++) {
                size_t eAt = out->n;
                if (t == 5) {
                    fx_u16(out, 16 + 2 * 12); /* map entry size: header + 2 maps */
                    fx_u16(out, 1);           /* flags: complex */
                    fx_u32(out, (uint32_t)(keyBase + i));
                    fx_u32(out, 0);           /* parent style */
                    fx_u32(out, 2);           /* map count */
                    fx_u32(out, FX_ATTR_TEXTCOLOR);
                    fx_u16(out, 8); fx_u8(out, 0); fx_u8(out, 0x01);
                    fx_u32(out, FX_COLOR_INK);
                    fx_u32(out, FX_ATTR_BACKGROUND);
                    fx_u16(out, 8); fx_u8(out, 0); fx_u8(out, 0x01);
                    fx_u32(out, 0x0106000bu); /* android.R.color.white */
                } else {
                    fx_u16(out, 8 + 8);       /* entry size */
                    fx_u16(out, 0);           /* flags: not complex */
                    fx_u32(out, (uint32_t)(keyBase + i));
                    fx_u16(out, 8);           /* Res_value size */
                    fx_u8(out, 0);            /* res0 */
                    fx_u8(out, types[t].types[i]);
                    fx_u32(out, types[t].data[i]);
                }
                /* entry offsets are relative to entriesStart, not to the
                 * offset table's own position */
                fx_set32(out, entriesAt + 4u * (size_t)i, (uint32_t)(eAt - (tAt + entriesStart)));
            }
            fx_set32(out, tAt + 4, (uint32_t)(out->n - tAt));
            keyBase += types[t].count;
        }
        /* A localized copy of the string type: language "de", three entries
         * whose key names are the default string type's (keys 2..4) and whose
         * values are the German strings at global indexes 6..8. A reader that
         * ignores locale qualifiers either never finds it or lets it outrank
         * the default configuration on an English device. */
        {
            size_t tAt = out->n;
            size_t entriesAt, entriesStart;
            uint32_t vals[3] = {6, 7, 8};
            fx_u16(out, 0x0201);
            fx_u16(out, 20 + 44);
            fx_u32(out, 0);
            fx_u8(out, 2); /* string */
            fx_u8(out, 0);
            fx_u16(out, 0);
            fx_u32(out, 3); /* entryCount */
            fx_u32(out, 0); /* entriesStart patched */
            fx_u32(out, 44);
            fx_zeros(out, 4); /* size consumed: mcc/mnc */
            fx_u8(out, 'd');
            fx_u8(out, 'e');
            fx_u8(out, 0);
            fx_u8(out, 0);
            fx_zeros(out, 44 - 12);
            entriesAt = out->n;
            for (int i = 0; i < 3; i++) fx_u32(out, 0xffffffffu);
            entriesStart = entriesAt - tAt + 4u * 3u;
            fx_set32(out, tAt + 16, (uint32_t)entriesStart);
            for (int i = 0; i < 3; i++) {
                size_t eAt = out->n;
                fx_u16(out, 16);
                fx_u16(out, 0);
                fx_u32(out, (uint32_t)(2 + i)); /* key names: hello, press, app_name */
                fx_u16(out, 8);
                fx_u8(out, 0);
                fx_u8(out, 0x03); /* TYPE_STRING */
                fx_u32(out, vals[i]);
                fx_set32(out, entriesAt + 4u * (size_t)i, (uint32_t)(eAt - (tAt + entriesStart)));
            }
            fx_set32(out, tAt + 4, (uint32_t)(out->n - tAt));
        }
    }
    fx_set32(out, pkgAt + 4, (uint32_t)(out->n - pkgAt));
    fx_set32(out, start + 4, (uint32_t)(out->n - start));
    fx_free(&typePool);
    fx_free(&keyPool);
}

/* ── zip ──────────────────────────────────────────────────────────── */
static uint32_t fx_crc32(const uint8_t *p, size_t n) {
    static uint32_t table[256];
    static int ready;
    uint32_t c = 0xffffffffu;
    size_t i;
    if (!ready) {
        for (uint32_t k = 0; k < 256; k++) {
            uint32_t x = k;
            for (int b = 0; b < 8; b++) x = (x & 1) ? 0xedb88320u ^ (x >> 1) : x >> 1;
            table[k] = x;
        }
        ready = 1;
    }
    for (i = 0; i < n; i++) c = table[(c ^ p[i]) & 0xff] ^ (c >> 8);
    return c ^ 0xffffffffu;
}

typedef struct {
    const char *name;
    const uint8_t *data;
    size_t len;
    uint32_t crc, off;
} FxEntry;

static int fx_writeZip(const char *path, FxEntry *e, int n, char *err, size_t cap) {
    FILE *f = fopen(path, "wb");
    FxBuf cd;
    memset(&cd, 0, sizeof cd);
    if (!f) {
        snprintf(err, cap, "cannot create %s", path);
        return -1;
    }
    for (int i = 0; i < n; i++) {
        uint8_t *h;
        e[i].crc = fx_crc32(e[i].data, e[i].len);
        e[i].off = (uint32_t)ftell(f);
        h = (uint8_t *)calloc(1, 30);
        h[0] = 'P'; h[1] = 'K'; h[2] = 3; h[3] = 4;
        h[4] = 20; h[5] = 0; /* version */
        h[6] = 0; h[7] = 0;  /* flags */
        h[8] = 0; h[9] = 0;  /* stored */
        /* time/date zero */
        memcpy(h + 14, &e[i].crc, 4);
        memcpy(h + 18, &e[i].len, 4);
        memcpy(h + 22, &e[i].len, 4);
        {
            uint16_t nl = (uint16_t)strlen(e[i].name);
            memcpy(h + 26, &nl, 2);
            fwrite(h, 1, 30, f);
            fwrite(e[i].name, 1, nl, f);
        }
        free(h);
        fwrite(e[i].data, 1, e[i].len, f);
    }
    for (int i = 0; i < n; i++) {
        uint8_t h[46];
        uint16_t nl = (uint16_t)strlen(e[i].name);
        memset(h, 0, sizeof h);
        h[0] = 'P'; h[1] = 'K'; h[2] = 1; h[3] = 2;
        h[4] = 20; h[6] = 20;
        memcpy(h + 16, &e[i].crc, 4);
        memcpy(h + 20, &e[i].len, 4);
        memcpy(h + 24, &e[i].len, 4);
        memcpy(h + 28, &nl, 2);
        memcpy(h + 42, &e[i].off, 4);
        fwrite(h, 1, 46, f);
        fwrite(e[i].name, 1, nl, f);
    }
    {
        uint32_t cdStart = (uint32_t)ftell(f) - (uint32_t)0;
        uint8_t *h;
        size_t cdLen;
        cdStart -= 0;
        /* the central directory's byte count is the position now minus the
         * start of the first central header, which is cdStart only when no
         * data followed the local entries — recompute from the entries */
        cdLen = 0;
        for (int i = 0; i < n; i++) cdLen += 46 + strlen(e[i].name);
        cdStart = (uint32_t)(ftell(f) - (long)cdLen);
        h = (uint8_t *)calloc(1, 22);
        h[0] = 'P'; h[1] = 'K'; h[2] = 5; h[3] = 6;
        memcpy(h + 8, &n, 2);
        memcpy(h + 10, &n, 2);
        memcpy(h + 12, &cdLen, 4);
        memcpy(h + 16, &cdStart, 4);
        fwrite(h, 1, 22, f);
        free(h);
    }
    fclose(f);
    fx_free(&cd);
    return 0;
}

/* Build the layout APK at `path`. 0 on success, with a reason in err. */
static int fixture_writeLayoutApk(const char *path, char *err, size_t cap) {
    FxBuf arsc, xml, merged, shortcut, dex;
    FxEntry e[5];
    int rc;
    memset(&arsc, 0, sizeof arsc);
    memset(&xml, 0, sizeof xml);
    memset(&merged, 0, sizeof merged);
    memset(&shortcut, 0, sizeof shortcut);
    memset(&dex, 0, sizeof dex);
    fx_arsc(&arsc);
    fx_documentXml(&xml, 0);
    fx_documentXml(&merged, 1);
    fx_shortcutXml(&shortcut);
    if (arsc.oom || xml.oom || merged.oom || shortcut.oom) {
        snprintf(err, cap, "out of memory building the fixture");
        fx_free(&arsc);
        fx_free(&xml);
        fx_free(&merged);
        fx_free(&shortcut);
        return -1;
    }
    /* a dex is not needed to inflate; the manifest is, for the runner */
    fx_u8(&dex, 'd'); fx_u8(&dex, 'e'); fx_u8(&dex, 'x'); fx_u8(&dex, '\n');
    memset(e, 0, sizeof e);
    e[0].name = "resources.arsc";
    e[0].data = arsc.p;
    e[0].len = arsc.n;
    e[1].name = "res/layout/main.xml";
    e[1].data = xml.p;
    e[1].len = xml.n;
    e[2].name = "res/layout/merged.xml";
    e[2].data = merged.p;
    e[2].len = merged.n;
    e[3].name = "res/xml/shortcut.xml";
    e[3].data = shortcut.p;
    e[3].len = shortcut.n;
    e[4].name = "classes.dex";
    e[4].data = dex.p;
    e[4].len = dex.n;
    rc = fx_writeZip(path, e, 5, err, cap);
    fx_free(&arsc);
    fx_free(&xml);
    fx_free(&merged);
    fx_free(&shortcut);
    fx_free(&dex);
    return rc;
}

#endif /* ANDROIDRT_FIXTURE_APK_H */
