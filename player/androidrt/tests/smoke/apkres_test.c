/* apkres_test.c — the resource table and compiled-layout reader, on the host.
 *
 * The runtime can only inflate an app's XML layout if it can read the two
 * binary formats the APK ships: resources.arsc (what R.layout.main and every
 * @string/@color/@dimen in the layout point at) and the compiled XML that
 * aapt2 made from res/layout/main.xml. This test builds a small APK that has
 * both — fixture_apk.h writes the zip, the resource table and the layout —
 * and then answers, from the runtime's own reader, the questions layout
 * inflation will ask:
 *
 *   - which file is R.layout.main                        (apak_resPath)
 *   - what a string, a colour and a dimension resolve to (apak_resString,
 *     apak_resColor, apak_resDimenPx)
 *   - the id for a name                                  (apak_resIdOf)
 *   - the layout's element tree and its attributes       (apak_xml*)
 *
 * It needs no runner, no device and no GPU. Every check prints PASS or FAIL,
 * and the exit status is 0 only when all of them passed.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "apkres.h"
#include "apkzip.h"
#include "fixture_apk.h"

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}

static const char *strOr(const char *s) { return s ? s : "(null)"; }

int main(int argc, char **argv) {
    const char *path = argc > 1 ? argv[1] : "apkres-fixture.apk";
    char err[256];
    char buf[512];
    ApakZip *zip;
    const ApakZipEntry *e;
    void *arscBytes = NULL, *xmlBytes = NULL;
    size_t arscLen = 0, xmlLen = 0;
    ApakRes *res;
    ApakXmlDoc *doc;
    int nodes, root;
    int px = 0;
    uint32_t color = 0;

    setvbuf(stdout, NULL, _IONBF, 0);
    /* The runtime defaults to English when no language is set. */
    unsetenv("ANDROIDPAK_LANG");
    unsetenv("JUKAHUB_LANG");
    unsetenv("LC_ALL");
    unsetenv("LANG");

    /* 1. The fixture APK itself. */
    err[0] = '\0';
    check(fixture_writeLayoutApk(path, err, sizeof err) == 0, "the layout APK is built",
          err[0] ? err : NULL);
    zip = apak_zipOpen(path, err, sizeof err);
    check(zip != NULL, "the fixture APK opens as a zip", zip ? NULL : err);
    if (!zip) return 1;
    check((e = apak_zipFind(zip, "resources.arsc")) != NULL, "the APK carries resources.arsc", NULL);
    check((e = apak_zipFind(zip, "res/layout/main.xml")) != NULL, "the APK carries res/layout/main.xml", NULL);
    if (!apak_zipFind(zip, "resources.arsc") || !apak_zipFind(zip, "res/layout/main.xml")) return 1;

    arscBytes = apak_zipReadAll(zip, apak_zipFind(zip, "resources.arsc"), 8u << 20, &arscLen, err, sizeof err);
    check(arscBytes != NULL && arscLen > 0, "resources.arsc is read out of the APK", arscBytes ? NULL : err);
    xmlBytes = apak_zipReadAll(zip, apak_zipFind(zip, "res/layout/main.xml"), 8u << 20, &xmlLen, err, sizeof err);
    check(xmlBytes != NULL && xmlLen > 0, "the compiled layout is read out of the APK", xmlBytes ? NULL : err);
    if (!arscBytes || !xmlBytes) return 1;

    /* 2. The resource table. */
    err[0] = '\0';
    res = apak_resOpen(arscBytes, arscLen, err, sizeof err);
    check(res != NULL, "resources.arsc parses", res ? NULL : err);
    if (!res) return 1;

    check(apak_resPath(res, FX_LAYOUT_MAIN, buf, sizeof buf) == 0 && strcmp(buf, "res/layout/main.xml") == 0,
          "R.layout.main resolves to res/layout/main.xml", buf);
    check(apak_resIdOf(res, "layout", "main") == FX_LAYOUT_MAIN, "layout/main has the fixture's id", NULL);
    check(strcmp(strOr(apak_resTypeOf(res, FX_LAYOUT_MAIN)), "layout") == 0, "the id is typed layout", NULL);
    check(strcmp(strOr(apak_resTypeOf(res, FX_STRING_HELLO)), "string") == 0, "the string id is typed string",
          apak_resTypeOf(res, FX_STRING_HELLO));
    check(apak_resTypeOf(res, 0x7f090123u) == NULL, "an unknown id has no type", NULL);
    /* The fixture writes 140 empty type chunks before its five real ones, the way
     * a modern APK's table has hundreds of configuration variants; a reader with
     * a fixed chunk cap lost every type after the cap and the app's whole style
     * table with them. */
    check(strcmp(strOr(apak_resTypeOf(res, FX_STRING_HELLO)), "string") == 0 &&
              strcmp(strOr(apak_resTypeOf(res, FX_COLOR_SCREEN)), "color") == 0,
          "a resource table with more than 128 type chunks keeps every type indexed", NULL);

    check(apak_resString(res, FX_STRING_HELLO, buf, sizeof buf) == 0 && strcmp(buf, "Hello from a layout") == 0,
          "@string/hello is the layout's title", buf);
    check(apak_resString(res, FX_STRING_PRESS, buf, sizeof buf) == 0 && strcmp(buf, "Press me") == 0,
          "@string/press is the button's label", buf);
    check(apak_resString(res, FX_COLOR_SCREEN, buf, sizeof buf) != 0, "a colour is not a string", NULL);

    /* Locale-qualified strings: the German copy must not win on the default
     * English device, must win once the locale is German, and an unqualified
     * locale (French has no chunk) falls back to the default configuration. */
    apak_resSetLocale(res, "de");
    check(apak_resString(res, FX_STRING_HELLO, buf, sizeof buf) == 0 && strcmp(buf, "Hallo aus einem Layout") == 0,
          "a German locale resolves the German string", buf);
    check(apak_resString(res, FX_STRING_PRESS, buf, sizeof buf) == 0 && strcmp(buf, "Druck mich") == 0,
          "a German locale resolves the German button label", buf);
    apak_resSetLocale(res, "fr");
    check(apak_resString(res, FX_STRING_HELLO, buf, sizeof buf) == 0 && strcmp(buf, "Hello from a layout") == 0,
          "a locale without a chunk falls back to the default string", buf);
    apak_resSetLocale(res, NULL);
    check(apak_resString(res, FX_STRING_HELLO, buf, sizeof buf) == 0 && strcmp(buf, "Hello from a layout") == 0,
          "the device's default English locale resolves the default string", buf);
    {
        ApakRes *de;
        setenv("ANDROIDPAK_LANG", "de", 1);
        de = apak_resOpen(arscBytes, arscLen, err, sizeof err);
        check(de != NULL, "a resource table opens under ANDROIDPAK_LANG=de", err);
        if (de) {
            check(apak_resString(de, FX_STRING_APP, buf, sizeof buf) == 0 && strcmp(buf, "Layout-Beispiel") == 0,
                  "ANDROIDPAK_LANG=de picks the German resource configuration", buf);
            apak_resClose(de);
        }
        unsetenv("ANDROIDPAK_LANG");
    }

    check(apak_resColor(res, FX_COLOR_SCREEN, &color) == 0 && color == 0xff102030u,
          "@color/screen is 0xff102030", NULL);
    check(apak_resColor(res, FX_COLOR_INK, &color) == 0 && color == 0xffffffffu, "@color/ink is white", NULL);
    check(apak_resColor(res, FX_COLOR_TITLEBG, &color) == 0 && color == 0xff204060u,
          "@color/titlebg is 0xff204060", NULL);
    check(apak_resColor(res, FX_COLOR_BUTTONBG, &color) == 0 && color == 0xff3060a0u,
          "@color/buttonbg is 0xff3060a0", NULL);

    px = 0;
    check(apak_resDimenPx(res, FX_DIMEN_PAD, 160, &px) == 0 && px == 8, "@dimen/pad is 8 px at 160 dpi", NULL);
    check(apak_resDimenPx(res, FX_DIMEN_PAD, 320, &px) == 0 && px == 16, "@dimen/pad is 16 px at 320 dpi", NULL);
    check(apak_resDimenPx(res, FX_DIMEN_TITLE, 160, &px) == 0 && px == 20, "@dimen/title is 20 px at 160 dpi", NULL);
    check(apak_resDimenPx(res, FX_COLOR_SCREEN, 160, &px) != 0, "a colour is not a dimension", NULL);

    /* 3. A raw value decodes without an id (what an element's typed attribute
     *    carries): the compiled layout has one literal 48dp height. */
    {
        ApakResValue v;
        memset(&v, 0, sizeof v);
        check(apak_resDecode(res, 0x05, (48u << 8) | 1u, &v) == 0 && v.type == 0x05,
              "a literal dimension attribute decodes", NULL);
        check(((v.data >> 8) == 48 && (v.data & 0xf) == 1), "the literal is 48dp", NULL);
    }
    check(apak_resIsRef(0x7f030000u) == 0, "0x7f030000 is an id, not a reference value", NULL);
    check(apak_resIsRef(0x01030001u) == 1, "a value typed 0x01 is a reference", NULL);

    /* 4. The compiled layout. */
    err[0] = '\0';
    doc = apak_xmlParse(xmlBytes, xmlLen, err, sizeof err);
    check(doc != NULL, "res/layout/main.xml parses as compiled XML", doc ? NULL : err);
    if (!doc) return 1;
    nodes = apak_xmlCount(doc);
    root = apak_xmlRoot(doc);
    check(nodes == 7, "the layout has seven elements", NULL);
    check(root == 0, "the root is the first node", NULL);
    if (root >= 0) {
        const ApakXmlNode *n = apak_xmlAt(doc, root);
        check(n && strcmp(n->tag, FX_TAG_ROOT) == 0, "the root is a LinearLayout", n ? n->tag : NULL);
        check(n && n->nattrs == 5, "the root carries five attributes", NULL);
        if (n) {
            const ApakXmlAttr *a = apak_xmlAttr(n, FX_ATTR_ORIENTATION, "orientation");
            check(a && a->type == 0x10 && a->data == 1, "orientation is vertical", NULL);
            a = apak_xmlAttr(n, FX_ATTR_BACKGROUND, "background");
            check(a && a->type == 0x01 && a->data == FX_COLOR_SCREEN, "the background is @color/screen", NULL);
            a = apak_xmlAttr(n, FX_ATTR_PADDING, "padding");
            check(a && a->type == 0x01 && a->data == FX_DIMEN_PAD, "the padding is @dimen/pad", NULL);
            a = apak_xmlAttr(n, FX_ATTR_ID, "id");
            check(a && a->data == FX_ID_ROOT, "the root's id is @+id/root", NULL);
            /* the namespace is recorded, so a caller can tell android: from
             * an app attribute with the same name */
            a = apak_xmlAttr(n, FX_ATTR_BACKGROUND, "background");
            check(a && strcmp(a->ns, FX_NS_ANDROID) == 0, "the attribute's namespace is recorded",
                  a ? a->ns : NULL);
            check(apak_xmlAttr(n, 0x0101ffffu, "not-an-attribute") == NULL, "a missing attribute is NULL", NULL);
        }
        check(n && n->firstChild >= 0, "the root has children", NULL);
        {
            int kids = 0, k = n ? n->firstChild : -1;
            while (k >= 0) {
                kids++;
                k = apak_xmlAt(doc, k)->nextSibling;
            }
            check(kids == 6, "the root has six children", NULL);
        }
    }
    /* 5. The title TextView: the attributes an inflater reads. */
    {
        int idx = root >= 0 ? apak_xmlAt(doc, root)->firstChild : -1;
        const ApakXmlNode *t = idx >= 0 ? apak_xmlAt(doc, idx) : NULL;
        check(t && strcmp(t->tag, FX_TAG_TITLE) == 0, "the first child is a TextView", t ? t->tag : NULL);
        if (t) {
            const ApakXmlAttr *a;
            check(t->depth == 1 && t->parent == root, "the TextView's parent is the root", NULL);
            a = apak_xmlAttr(t, FX_ATTR_ID, "id");
            check(a && a->data == FX_ID_TITLE, "the TextView's id is @+id/title", NULL);
            a = apak_xmlAttr(t, FX_ATTR_LAYOUT_WIDTH, "layout_width");
            check(a && a->type == 0x10 && a->data == 0xffffffffu, "layout_width is match_parent", NULL);
            a = apak_xmlAttr(t, FX_ATTR_LAYOUT_HEIGHT, "layout_height");
            check(a && a->type == 0x10 && a->data == 0xfffffffeu, "layout_height is wrap_content", NULL);
            a = apak_xmlAttr(t, FX_ATTR_TEXT, "text");
            check(a && a->type == 0x01 && a->data == FX_STRING_HELLO, "android:text is @string/hello", NULL);
            if (a) {
                /* the inflater resolves that reference through the table */
                char s[512];
                check(apak_resString(res, a->data, s, sizeof s) == 0 &&
                          strcmp(s, "Hello from a layout") == 0,
                      "the TextView's text resolves through the table", s);
            }
            a = apak_xmlAttr(t, FX_ATTR_TEXTCOLOR, "textColor");
            check(a && a->type == 0x01 && a->data == FX_COLOR_INK, "android:textColor is @color/ink", NULL);
            a = apak_xmlAttr(t, FX_ATTR_TEXTSIZE, "textSize");
            check(a && a->type == 0x01 && a->data == FX_DIMEN_TITLE, "android:textSize is @dimen/title", NULL);
            a = apak_xmlAttr(t, FX_ATTR_BACKGROUND, "background");
            check(a && a->data == FX_COLOR_TITLEBG, "the TextView's background is @color/titlebg", NULL);
            /* matching by name must find the same attribute as matching by id */
            {
                const ApakXmlAttr *byId = apak_xmlAttr(t, FX_ATTR_TEXT, NULL);
                const ApakXmlAttr *byName = apak_xmlAttr(t, 0, "text");
                check(byId && byName && byId == byName, "an attribute is found by id and by name", NULL);
            }
        }
    }
    /* 6. The button: a literal 48dp height and only the defaults beyond it. */
    {
        int idx = root >= 0 ? apak_xmlAt(doc, root)->firstChild : -1;
        const ApakXmlNode *t;
        if (idx >= 0) idx = apak_xmlAt(doc, idx)->nextSibling;
        t = idx >= 0 ? apak_xmlAt(doc, idx) : NULL;
        check(t && strcmp(t->tag, FX_TAG_ACTION) == 0, "the second child is a Button", t ? t->tag : NULL);
        if (t) {
            const ApakXmlAttr *a = apak_xmlAttr(t, FX_ATTR_LAYOUT_HEIGHT, "layout_height");
            check(a && a->type == 0x05 && ((a->data >> 8) == 48) && ((a->data & 0xf) == 1),
                  "the Button's height is a literal 48dp", NULL);
            check(apak_xmlAttr(t, FX_ATTR_TEXTCOLOR, "textColor") == NULL,
                  "the Button has no textColor of its own", NULL);
        }
    }
    /* 7. The element the runtime does not know is still in the tree; the
     *    inflater decides how to fall back, the reader does not hide it. */
    {
        int idx = root >= 0 ? apak_xmlAt(doc, root)->firstChild : -1;
        const ApakXmlNode *t = NULL;
        while (idx >= 0) {
            t = apak_xmlAt(doc, idx);
            if (t && strcmp(t->tag, FX_TAG_ODD) == 0) break;
            idx = t ? t->nextSibling : -1;
        }
        check(t && strcmp(t->tag, FX_TAG_ODD) == 0, "the unknown view tag is in the tree", t ? t->tag : NULL);
    }

    /* 8. A file that is not compiled XML is refused, not misread. */
    err[0] = '\0';
    {
        static const uint8_t junk[16] = {'<', 'L', 'i', 'n', 'e', 'a', 'r', 'L', 'a', 'y', 'o', 'u', 't', '>', 0, 0};
        ApakXmlDoc *bad = apak_xmlParse(junk, sizeof junk, err, sizeof err);
        check(bad == NULL, "plain text XML is not silently accepted as AXML", NULL);
        apak_xmlClose(bad);
    }
    {
        ApakRes *bad = apak_resOpen("nope", 4, err, sizeof err);
        check(bad == NULL, "a short resources.arsc is refused", NULL);
        apak_resClose(bad);
    }

    apak_xmlClose(doc);
    apak_resClose(res);
    free(arscBytes);
    free(xmlBytes);
    apak_zipClose(zip);
    remove(path);

    printf("\n%s: %d check%s failed\n", failures ? "FAIL" : "SUCCESS", failures, failures == 1 ? "" : "s");
    return failures ? 1 : 0;
}
