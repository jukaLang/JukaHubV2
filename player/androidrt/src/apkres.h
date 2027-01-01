/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* apkres.h — an APK's own resources: resources.arsc and compiled (binary) XML.
 *
 * A Java app that builds its screen from an XML layout names that layout by
 * resource id (`R.layout.main`, an int) and the layout's attributes by further
 * ids (`@string/hello`, `@color/ink`, `@dimen/title`). Android resolves all of
 * that through resources.arsc, which aapt/aapt2 compile into the APK; the same
 * compile step turns res/layout/main.xml into "binary XML" (the AXML chunk
 * format apkmeta.c already reads for AndroidManifest.xml).
 *
 * This module is pure data: it reads those two formats and answers questions
 * about them. Nothing here knows about views, the canvas or the APK archive —
 * the caller hands in the bytes it read from the zip (apkzip.c) and gets
 * strings, paths, colours, sizes and a parsed element tree back.
 *
 * Both readers are defensive: a truncated, obfuscated or unusual file yields a
 * clear error or an empty answer, never a crash or an out-of-range read.
 */
#ifndef ANDROIDRT_APKRES_H
#define ANDROIDRT_APKRES_H

#include <stddef.h>
#include <stdint.h>

/* ── resources.arsc ───────────────────────────────────────────────── */

typedef struct ApakRes ApakRes;

/* Parse an APK's resources.arsc. NULL with a reason in err when the bytes are
 * not a resource table. */
ApakRes *apak_resOpen(const void *arsc, size_t len, char *err, size_t cap);
void apak_resClose(ApakRes *r);

/* The sdk version and density this runtime resolves configurations for, so a
 * qualified variant that does not apply is not chosen over the default one. */
void apak_resSetConfig(ApakRes *r, int sdkVersion, int dpi);
/* The screen orientation this runtime resolves configurations for (1 portrait,
 * 2 landscape): a resource qualified for the other orientation does not apply. */
void apak_resSetOrientation(ApakRes *r, int orientation);
/* The locale this runtime resolves configurations for ("de_DE", "pt-BR", or
 * NULL/"" to follow the runtime's own device locale). A locale-qualified
 * chunk applies only when its language (and country, when it sets one)
 * matches; otherwise the default configuration supplies the value. */
void apak_resSetLocale(ApakRes *r, const char *locale);

/* A resolved value, already chased through @reference chains. */
typedef struct ApakResValue {
    uint8_t type;      /* Res_value::dataType (0x03 string, 0x1c..0x1f colour,
                        * 0x04 float, 0x05 dimension, 0x10/0x11 int, 0x12 bool) */
    uint32_t data;     /* the value's data word */
    int fromString;    /* data is an index into the global string pool */
    char str[512];     /* the string, when the value is one ("" otherwise) */
} ApakResValue;

/* Resolve `id` in the table's default configuration. Returns 0 on success.
 * A reference is followed (up to 8 hops); a cycle is an error. */
int apak_resValue(ApakRes *r, uint32_t id, ApakResValue *out);

/* String for `id` ("" and a non-zero return when there is none). */
int apak_resString(ApakRes *r, uint32_t id, char *out, size_t cap);

/* An array resource (a <string-array>, what Resources.getStringArray returns):
 * how many items `id` holds (non-zero return when it is not an array), and item
 * `index` as a string. An item that is not a string (a reference chain that
 * ends elsewhere) answers non-zero and leaves out empty. */
int apak_resArrayCount(ApakRes *r, uint32_t id);
int apak_resArrayString(ApakRes *r, uint32_t id, int index, char *out, size_t cap);
/* One item of an array resource, whatever its type (an int, a colour, a
 * reference): what Resources.getIntArray reads. 0 on success. */
int apak_resArrayItem(ApakRes *r, uint32_t id, int index, ApakResValue *out);

/* File path inside the APK for a resource whose value is a path string —
 * "res/layout/main.xml" for a layout, "res/drawable/x.png" for a drawable. */
int apak_resPath(ApakRes *r, uint32_t id, char *out, size_t cap);

/* A dimension in pixels at `dpi` (dp/sp scale with it; px does not). */
int apak_resDimenPx(ApakRes *r, uint32_t id, int dpi, int *out);

/* A colour as 0xAARRGGBB; returns 0 on success. */
int apak_resColor(ApakRes *r, uint32_t id, uint32_t *out);

/* The id for a named resource ("layout", "main"), or 0 when the table has no
 * such entry. Used when a caller only has names (a test, or an app that
 * looks a resource up through Resources.getIdentifier). */
uint32_t apak_resIdOf(ApakRes *r, const char *type, const char *name);

/* The type name a resource id belongs to ("layout", "string", ...), or NULL
 * when the table does not define that id. */
const char *apak_resTypeOf(ApakRes *r, uint32_t id);

/* Split a resource id into package, type and entry names ("me.app",
 * "style", "Theme.Main"); returns 0 when the table defines the id. */
int apak_resNameParts(ApakRes *r, uint32_t id, char *pkg, size_t pcap, char *type, size_t tcap,
                      char *entry, size_t ecap);

/* Is this raw value an @reference (dataType 0x01)? */
int apak_resIsRef(uint32_t raw);

/* Resolve a raw Res_value (type+data) rather than an id: follows references
 * and decodes strings. Returns 0 on success. */
int apak_resDecode(ApakRes *r, uint32_t type, uint32_t data, ApakResValue *out);

/* A style (a <style> resource, what a theme is): the value it gives the
 * framework attribute `attr`. The style's parent chain is followed, which
 * is how a theme inherits its window background and text colours from
 * Theme.Material / Theme.AppCompat. Returns 0 on success, non-zero when the
 * resource is not a style, the attribute is not set in the chain, or a
 * value cannot be decoded. */
int apak_styleValue(ApakRes *r, uint32_t styleId, uint32_t attrId, ApakResValue *out);

/* The style's own item for `attr` before a reference is followed: a
 * @layout or @color reference answers type 0x01 and its id, which is what
 * TypedValue.resourceId reports. */
int apak_styleRawValue(ApakRes *r, uint32_t styleId, uint32_t attrId, ApakResValue *out);

/* The style a chain ends in that this table does not have: a framework style
 * (Theme.Material, Theme.Holo...), which lives on the device rather than in
 * the APK (0 when the chain ends inside the APK, non-zero on error). */
int apak_styleEnd(ApakRes *r, uint32_t styleId, uint32_t *out);

/* ── binary XML (compiled layouts) ────────────────────────────────── */

typedef struct ApakXmlDoc ApakXmlDoc;

typedef struct ApakXmlAttr {
    char ns[96];        /* namespace URI ("" when none) */
    char name[160];     /* attribute name as compiled ("text", "layout_width") */
    uint32_t nameId;    /* framework attribute id when the file carries one, else 0 */
    uint32_t raw;       /* raw string index, or 0 when the value is typed only */
    uint8_t type;       /* Res_value::dataType */
    uint32_t data;      /* Res_value::data */
    char str[512];      /* decoded string for the raw value ("" when none) */
} ApakXmlAttr;

typedef struct ApakXmlNode {
    char tag[160];      /* element name ("LinearLayout", "android.widget.TextView") */
    ApakXmlAttr attrs[24];
    int nattrs;
    int parent;         /* node index, -1 for the root */
    int firstChild;     /* node index, -1 when none */
    int nextSibling;    /* node index, -1 when none */
    int depth;
} ApakXmlNode;

/* Parse a compiled XML file. NULL with a reason when the bytes are not AXML. */
ApakXmlDoc *apak_xmlParse(const void *data, size_t len, char *err, size_t cap);
void apak_xmlClose(ApakXmlDoc *d);

int apak_xmlCount(const ApakXmlDoc *d);
const ApakXmlNode *apak_xmlAt(const ApakXmlDoc *d, int index);
int apak_xmlRoot(const ApakXmlDoc *d); /* node index of the root element, -1 when empty */

/* The attribute with framework id `id` (when non-zero), else with local name
 * `name`; NULL when the element has neither. Matching by id first is what
 * makes an obfuscated layout (attribute names stripped) still inflate. */
const ApakXmlAttr *apak_xmlAttr(const ApakXmlNode *n, uint32_t id, const char *name);

#endif /* ANDROIDRT_APKRES_H */
