/* dexvm.c — see dexvm.h.
 *
 * There are two halves here.
 *
 * The front half reads classes*.dex: the string/type/proto/field/method
 * tables, each class's class_data (which methods and fields it declares, and
 * where their code and access flags are), each code_item's registers and
 * instruction stream, its try table and encoded catch handlers, and the
 * static_values array that gives `static final` fields their initial value.
 * Names are pointed into the DEX buffer where they are already NUL-terminated
 * (string_data is exactly that); class names are interned once because a
 * descriptor's L…; has to be stripped.
 *
 * The back half executes that bytecode. A frame is a register file of 64-bit
 * cells: Dalvik's 32-bit values live in the low half, a long/double occupies
 * the cell and the next (little-endian, as the format defines), and an object
 * reference uses the whole cell — a Dalvik register is 32 bits on Android
 * because ART compresses references, but this runtime's references are
 * 64-bit pointers, so truncating them would be the one bug that breaks every
 * object at once.
 *
 * Every call goes through the JNIEnv table, not a private shortcut: an
 * interpreted method is an ApakJMethod whose impl is dexTrampoline, so
 * jnienv's own virtual dispatch, native lookup (RegisterNatives then exported
 * Java_* symbols), phantom defaults and compatibility report all apply
 * unchanged. That is what makes "intersect the Android calls" true here: the
 * app's Java calls android.util.Log.i and lands in jnibase.c, and it calls a
 * native and lands in the APK's library, exactly as on the device.
 *
 * Not executed, and logged by name the first time an app reaches for it:
 * invoke-custom (Java 8 lambdas desugared to LambdaMetafactory),
 * invoke-polymorphic (MethodHandle), and a DEX the app loads at run time
 * (InMemoryDexClassLoader) — those classes remain phantoms.
 */
#define _GNU_SOURCE
#include <math.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "apkzip.h"
#include "dexvm.h"
#include "jni.h"

#define DEX_TAG "[androidrt][dexvm] "
#define DEX_MAX_FILE  (48u << 20)
#define DEX_MAX_TOTAL (96u << 20)
#define DEX_MAX_FILES 32
#define DEX_MAX_DEPTH 256

#define ACC_STATIC       0x0008u
#define ACC_NATIVE       0x0100u
#define ACC_ABSTRACT     0x0400u
#define ACC_CONSTRUCTOR  0x10000u
#define ACC_SYNCHRONIZED 0x20000u

typedef struct DexFile DexFile;
typedef struct DexClass DexClass;
typedef struct DexMethod DexMethod;
typedef struct DexField DexField;

typedef struct DexProto {
    const char *retDesc;
    const char *sig;        /* "(ILjava/lang/String;)V", malloc'd           */
    char ret;               /* 'V','Z','B','C','S','I','J','F','D','L'      */
    char args[APAK_JNI_MAXARGS];
    int nargs;
} DexProto;

struct DexField {
    const char *cls;        /* "com/foo/Bar"                                  */
    const char *name;
    const char *type;       /* descriptor: "I", "Ljava/lang/String;"          */
    int isStatic;
    int declared;
    uint16_t access;
    DexClass *owner;
};

struct DexMethod {
    DexFile *file;
    const char *cls;
    const char *name;
    const char *sig;
    char ret;
    char args[APAK_JNI_MAXARGS];
    int nargs;
    int isStatic;
    int isNative;
    int isAbstract;
    int isSynchronized;
    int isConstructor;
    uint16_t access;
    int declared;
    DexClass *owner;
    const uint8_t *code;    /* the code_item, NULL for native/abstract        */
    uint16_t registers;
    uint16_t ins;
    uint16_t outs;
    uint16_t triesSize;
    uint32_t insnsSize;
    const uint8_t *tries;   /* try_item array                                 */
    const uint8_t *handlers;/* encoded_catch_handler_list                     */
};

struct DexFile {
    uint8_t *data;
    size_t len;
    uint32_t protosOff;     /* the proto_ids table, not its header field     */
    const char **strings;
    uint32_t nstrings;
    const char **types;
    uint32_t ntypes;
    DexProto *protos;
    uint32_t nprotos;
    DexField *fields;
    uint32_t nfields;
    DexMethod *methods;
    uint32_t nmethods;
};

struct DexClass {
    char *name;
    char *superName;        /* NULL for java/lang/Object                      */
    DexFile *file;
    uint32_t staticValuesOff;
    DexMethod **methods;
    int nmethods;
    DexField **fields;
    int nfields;
    DexField **staticFields;/* declaration order (static_values is reversed)  */
    int nstatic;
    DexMethod *clinit;
    void *jclass;
    int initState;          /* 0 none, 1 running, 2 done, 3 failed            */
    int inApk;
    DexClass *hashNext;
};

/* ── model ───────────────────────────────────────────────────────────── */

static DexFile **g_files;
static int g_nfiles;

static DexClass **g_classBuckets;
#define CLASS_BUCKETS 2048
static DexClass **g_classList;
static int g_nclasses;

static size_t g_codeMethods;
static size_t g_execCalls;
static size_t g_execOps;
static int g_depth;

typedef struct NameEnt {
    char *s;
    struct NameEnt *next;
} NameEnt;
static NameEnt *g_nameBuckets[1024];

static uint16_t rd16(const uint8_t *p) { return (uint16_t)(p[0] | (p[1] << 8)); }
static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}

static uint32_t uleb(const uint8_t **pp, const uint8_t *end) {
    const uint8_t *p = *pp;
    uint32_t v = 0;
    int shift = 0;
    while (p < end && shift < 35) {
        uint8_t b = *p++;
        v |= (uint32_t)(b & 0x7f) << shift;
        if (!(b & 0x80)) break;
        shift += 7;
    }
    *pp = p;
    return v;
}

static int32_t sleb(const uint8_t **pp, const uint8_t *end) {
    const uint8_t *p = *pp;
    int32_t v = 0;
    int shift = 0;
    uint8_t b = 0;
    while (p < end && shift < 35) {
        b = *p++;
        v |= (int32_t)(b & 0x7f) << shift;
        shift += 7;
        if (!(b & 0x80)) break;
    }
    if (shift < 32 && (b & 0x40)) v |= -(1 << shift);
    *pp = p;
    return v;
}

static uint32_t strHash(const char *s) {
    uint32_t h = 2166136261u;
    while (s && *s) h = (h ^ (uint8_t)*s++) * 16777619u;
    return h;
}

/* One copy of every class name; descriptors are stripped once. */
static const char *internName(const char *s, size_t n) {
    uint32_t h;
    NameEnt *e;
    char *copy;
    if (!s) return NULL;
    h = 2166136261u;
    for (size_t i = 0; i < n; i++) h = (h ^ (uint8_t)s[i]) * 16777619u;
    for (e = g_nameBuckets[h % 1024]; e; e = e->next)
        if (strlen(e->s) == n && memcmp(e->s, s, n) == 0) return e->s;
    copy = (char *)malloc(n + 1);
    if (!copy) return NULL;
    memcpy(copy, s, n);
    copy[n] = '\0';
    e = (NameEnt *)calloc(1, sizeof *e);
    if (!e) {
        free(copy);
        return NULL;
    }
    e->s = copy;
    e->next = g_nameBuckets[h % 1024];
    g_nameBuckets[h % 1024] = e;
    return copy;
}

/* "Lcom/foo/Bar;" -> "com/foo/Bar"; an array descriptor stays as it is. */
static const char *classNameOf(const char *desc) {
    size_t n;
    if (!desc) return NULL;
    if (desc[0] == 'L') {
        n = strlen(desc);
        if (n >= 2 && desc[n - 1] == ';') return internName(desc + 1, n - 2);
    }
    return internName(desc, strlen(desc));
}

static char sigChar(const char *desc) {
    if (!desc || !desc[0]) return 'L';
    if (desc[0] == 'L' || desc[0] == '[') return 'L';
    return desc[0];
}

static DexClass *findClassModel(const char *name) {
    DexClass *c;
    if (!name || !g_classBuckets) return NULL;
    for (c = g_classBuckets[strHash(name) % CLASS_BUCKETS]; c; c = c->hashNext)
        if (strcmp(c->name, name) == 0) return c;
    return NULL;
}

static DexClass *findOrCreateClass(const char *name, const char *superName) {
    DexClass *c;
    uint32_t b;
    if (!name) return NULL;
    c = findClassModel(name);
    if (c) {
        if (superName && (!c->superName || strcmp(c->superName, superName) != 0)) {
            free(c->superName);
            c->superName = strdup(superName);
        }
        return c;
    }
    c = (DexClass *)calloc(1, sizeof *c);
    if (!c) return NULL;
    c->name = strdup(name);
    c->superName = superName ? strdup(superName) : NULL;
    b = strHash(name) % CLASS_BUCKETS;
    c->hashNext = g_classBuckets[b];
    g_classBuckets[b] = c;
    {
        DexClass **grown = (DexClass **)realloc(g_classList, ((size_t)g_nclasses + 1) * sizeof *grown);
        if (!grown) {
            free(c);
            return NULL;
        }
        g_classList = grown;
        g_classList[g_nclasses++] = c;
    }
    return c;
}

/* ── DEX front half ──────────────────────────────────────────────────── */

static const char *dexString(const DexFile *f, uint32_t idx) {
    return idx < f->nstrings ? f->strings[idx] : NULL;
}

static const char *dexType(const DexFile *f, uint32_t idx) { return idx < f->ntypes ? f->types[idx] : NULL; }

static int protoParse(DexFile *f, uint32_t idx) {
    const uint8_t *h = f->data;
    uint32_t retIdx, paramsOff;
    DexProto *p;
    char *sig;
    size_t cap, used = 0;
    uint32_t nparams = 0, i;
    const uint8_t *q;
    if (idx >= f->nprotos) return -1;
    p = &f->protos[idx];
    retIdx = rd32(h + f->protosOff + 12u * idx + 4);
    paramsOff = rd32(h + f->protosOff + 12u * idx + 8);
    p->retDesc = dexType(f, retIdx);
    if (!p->retDesc) return -1;
    p->ret = sigChar(p->retDesc);
    /* "(" + every parameter's descriptor + ")" + the return descriptor +
     * NUL. The return type was the missing term: a method returning a long
     * class name overflowed the signature buffer on a real APK. */
    cap = 3 + strlen(p->retDesc);
    if (paramsOff && (uint64_t)paramsOff + 4 <= f->len) {
        nparams = rd32(h + paramsOff);
        if ((uint64_t)paramsOff + 4 + 2ull * nparams > f->len) nparams = 0;
    }
    for (i = 0; i < nparams; i++) {
        const char *d = dexType(f, rd16(h + paramsOff + 4 + 2u * i));
        char c = sigChar(d);
        if (p->nargs < APAK_JNI_MAXARGS) p->args[p->nargs++] = c;
        cap += d ? strlen(d) : 1;
    }
    sig = (char *)malloc(cap);
    if (!sig) return -1;
    sig[used++] = '(';
    for (i = 0; i < nparams; i++) {
        const char *d = dexType(f, rd16(h + paramsOff + 4 + 2u * i));
        size_t n = d ? strlen(d) : 1;
        memcpy(sig + used, d ? d : "I", n);
        used += n;
    }
    sig[used++] = ')';
    {
        size_t n = strlen(p->retDesc);
        memcpy(sig + used, p->retDesc, n);
        used += n;
    }
    sig[used] = '\0';
    p->sig = sig;
    (void)q;
    return 0;
}

static int parseCode(DexFile *f, DexMethod *m, uint32_t off) {
    const uint8_t *p;
    uint32_t insns;
    if ((uint64_t)off + 16 > f->len) return -1;
    p = f->data + off;
    insns = rd32(p + 12);
    if ((uint64_t)16 + 2ull * insns + 8 > f->len - off) return -1;
    m->code = p;
    m->registers = rd16(p);
    m->ins = rd16(p + 2);
    m->outs = rd16(p + 4);
    m->triesSize = rd16(p + 6);
    m->insnsSize = insns;
    if (m->triesSize) {
        uint64_t triesOff = 16 + 2ull * insns + ((insns & 1) ? 2 : 0);
        if (triesOff + 8ull * m->triesSize > f->len - off) return -1;
        m->tries = p + triesOff;
        m->handlers = p + triesOff + 8ull * m->triesSize;
        if (m->handlers > f->data + f->len) return -1;
    }
    return 0;
}

static void classDataParse(DexFile *f, DexClass *c, uint32_t off) {
    const uint8_t *p, *end = f->data + f->len;
    uint32_t sf, inf, dm, vm, idx, i, j;
    if ((uint64_t)off >= f->len) return;
    p = f->data + off;
    sf = uleb(&p, end);
    inf = uleb(&p, end);
    dm = uleb(&p, end);
    vm = uleb(&p, end);
    idx = 0;
    for (i = 0; i < sf && p < end; i++) {
        DexField *fd;
        idx += uleb(&p, end);
        if (idx >= f->nfields) break;
        fd = &f->fields[idx];
        fd->access = (uint16_t)uleb(&p, end);
        fd->isStatic = 1;
        fd->declared = 1;
        fd->owner = c;
        {
            DexField **grown = (DexField **)realloc(c->fields, ((size_t)c->nfields + 1) * sizeof *grown);
            if (grown) {
                c->fields = grown;
                c->fields[c->nfields++] = fd;
            }
            grown = (DexField **)realloc(c->staticFields, ((size_t)c->nstatic + 1) * sizeof *grown);
            if (grown) {
                c->staticFields = grown;
                c->staticFields[c->nstatic++] = fd;
            }
        }
    }
    idx = 0;
    for (i = 0; i < inf && p < end; i++) {
        DexField *fd;
        idx += uleb(&p, end);
        if (idx >= f->nfields) break;
        fd = &f->fields[idx];
        fd->access = (uint16_t)uleb(&p, end);
        fd->isStatic = 0;
        fd->declared = 1;
        fd->owner = c;
        {
            DexField **grown = (DexField **)realloc(c->fields, ((size_t)c->nfields + 1) * sizeof *grown);
            if (grown) {
                c->fields = grown;
                c->fields[c->nfields++] = fd;
            }
        }
    }
    for (j = 0; j < 2; j++) {
      uint32_t count = j == 0 ? dm : vm;
      idx = 0;
      for (i = 0; i < count && p < end; i++) {
        DexMethod *m;
        uint32_t codeOff;
        idx += uleb(&p, end);
        if (idx >= f->nmethods) break;
        m = &f->methods[idx];
        if (!m->sig || !m->name) continue;
        m->access = (uint16_t)uleb(&p, end);
        codeOff = uleb(&p, end);
        m->owner = c;
        m->declared = 1;
        m->file = f;
        m->isStatic = (m->access & ACC_STATIC) != 0;
        m->isNative = (m->access & ACC_NATIVE) != 0;
        m->isAbstract = (m->access & ACC_ABSTRACT) != 0;
        m->isConstructor = (m->access & ACC_CONSTRUCTOR) != 0;
        m->isSynchronized = (m->access & ACC_SYNCHRONIZED) != 0;
        if (codeOff && parseCode(f, m, codeOff) == 0) g_codeMethods++;
        {
            DexMethod **grown = (DexMethod **)realloc(c->methods, ((size_t)c->nmethods + 1) * sizeof *grown);
            if (grown) {
                c->methods = grown;
                c->methods[c->nmethods++] = m;
            }
        }
        if (strcmp(m->name, "<clinit>") == 0) c->clinit = m;
      }
    }
}

static int parseDex(DexFile *f, uint8_t *data, size_t len) {
    const uint8_t *h = data;
    uint32_t strSize, strOff, typeSize, typeOff, protoSize, protoOff, fieldSize, fieldOff;
    uint32_t methSize, methOff, classSize, classOff;
    uint32_t i;
    if (len < 0x70 || memcmp(h, "dex\n", 4) != 0) return -1;
    if (rd32(h + 0x28) != 0x12345678u) return -1;
    if (rd32(h + 0x20) > len) return -1;
    f->data = data;
    f->len = len;
    strSize = rd32(h + 0x38);
    strOff = rd32(h + 0x3c);
    typeSize = rd32(h + 0x40);
    typeOff = rd32(h + 0x44);
    protoSize = rd32(h + 0x48);
    protoOff = rd32(h + 0x4c);
    fieldSize = rd32(h + 0x50);
    fieldOff = rd32(h + 0x54);
    methSize = rd32(h + 0x58);
    methOff = rd32(h + 0x5c);
    classSize = rd32(h + 0x60);
    classOff = rd32(h + 0x64);
    if ((uint64_t)strOff + 4ull * strSize > len || (uint64_t)typeOff + 4ull * typeSize > len ||
        (uint64_t)protoOff + 12ull * protoSize > len || (uint64_t)fieldOff + 8ull * fieldSize > len ||
        (uint64_t)methOff + 8ull * methSize > len || (uint64_t)classOff + 32ull * classSize > len)
        return -1;
    f->strings = (const char **)calloc(strSize ? strSize : 1, sizeof *f->strings);
    f->types = (const char **)calloc(typeSize ? typeSize : 1, sizeof *f->types);
    f->protos = (DexProto *)calloc(protoSize ? protoSize : 1, sizeof *f->protos);
    f->fields = (DexField *)calloc(fieldSize ? fieldSize : 1, sizeof *f->fields);
    f->methods = (DexMethod *)calloc(methSize ? methSize : 1, sizeof *f->methods);
    if (!f->strings || !f->types || !f->protos || !f->fields || !f->methods) return -1;
    f->nstrings = strSize;
    for (i = 0; i < strSize; i++) {
        uint32_t so = rd32(h + strOff + 4u * i);
        const uint8_t *p, *end = data + len;
        if (so >= len) continue;
        p = data + so;
        while (p < end && (*p & 0x80)) p++;
        if (p < end) p++;
        if (p < end) f->strings[i] = (const char *)p;
    }
    f->ntypes = typeSize;
    for (i = 0; i < typeSize; i++) f->types[i] = dexString(f, rd32(h + typeOff + 4u * i));
    f->protosOff = protoOff;
    f->nprotos = protoSize;
    for (i = 0; i < protoSize; i++) protoParse(f, i);
    f->nfields = fieldSize;
    for (i = 0; i < fieldSize; i++) {
        const uint8_t *p = h + fieldOff + 8u * i;
        f->fields[i].cls = classNameOf(dexType(f, rd16(p)));
        f->fields[i].type = dexType(f, rd16(p + 2));
        f->fields[i].name = dexString(f, rd32(p + 4));
    }
    f->nmethods = methSize;
    for (i = 0; i < methSize; i++) {
        const uint8_t *p = h + methOff + 8u * i;
        DexMethod *m = &f->methods[i];
        DexProto *pr = &f->protos[rd16(p + 2)];
        m->file = f;
        m->cls = classNameOf(dexType(f, rd16(p)));
        m->name = dexString(f, rd32(p + 4));
        m->sig = pr->sig;
        m->ret = pr->ret;
        m->nargs = pr->nargs;
        memcpy(m->args, pr->args, sizeof m->args);
    }
    for (i = 0; i < classSize; i++) {
        const uint8_t *p = h + classOff + 32u * i;
        const char *name = classNameOf(dexType(f, rd32(p)));
        uint32_t superIdx = rd32(p + 8);
        const char *superName = superIdx == 0xffffffffu ? NULL : classNameOf(dexType(f, superIdx));
        DexClass *c;
        if (!name) continue;
        c = findOrCreateClass(name, superName);
        if (!c) continue;
        c->inApk = 1;
        c->file = f;
        c->staticValuesOff = rd32(p + 28);
        if (rd32(p + 24)) classDataParse(f, c, rd32(p + 24));
    }
    return 0;
}

/* ── encoded static values ───────────────────────────────────────────── */

static const uint8_t *skipEncoded(const uint8_t *p, const uint8_t *end) {
    uint8_t head, type, arg;
    if (p >= end) return end;
    head = *p++;
    type = head & 0x1f;
    arg = head >> 5;
    switch (type) {
        case 0x00: case 0x02: case 0x03: case 0x04: case 0x06:
        case 0x10: case 0x11: case 0x15: case 0x16: case 0x17:
        case 0x18: case 0x19: case 0x1a: case 0x1b:
            return p + (arg + 1 <= 8 ? arg + 1 : 8);
        case 0x1c: case 0x1d:
            return skipEncoded(p, end);
        case 0x1e: case 0x1f:
            return p; /* null / boolean: the value is in the header */
        default:
            return p;
    }
}

/* Reads one scalar encoded value into a JNI value. Returns the next pointer. */
static const uint8_t *readEncoded(const uint8_t *p, const uint8_t *end, ApakJValue *out, char *kind) {
    uint8_t head, type, arg;
    uint64_t raw = 0;
    int i;
    memset(out, 0, sizeof *out);
    *kind = 'V';
    if (p >= end) return end;
    head = *p++;
    type = head & 0x1f;
    arg = head >> 5;
    switch (type) {
        case 0x00: /* byte */
            for (i = 0; i <= arg && i < 8 && p < end; i++) raw |= (uint64_t)(*p++) << (8 * i);
            out->i = (int32_t)(int8_t)raw;
            *kind = 'I';
            break;
        case 0x02: /* short */
            for (i = 0; i <= arg && i < 8 && p < end; i++) raw |= (uint64_t)(*p++) << (8 * i);
            out->i = (int32_t)(int16_t)raw;
            *kind = 'I';
            break;
        case 0x03: /* char */
            for (i = 0; i <= arg && i < 8 && p < end; i++) raw |= (uint64_t)(*p++) << (8 * i);
            out->i = (int32_t)(uint16_t)raw;
            *kind = 'I';
            break;
        case 0x04: /* int */
            for (i = 0; i <= arg && i < 8 && p < end; i++) raw |= (uint64_t)(*p++) << (8 * i);
            out->i = (int32_t)raw;
            *kind = 'I';
            break;
        case 0x06: /* long */
            for (i = 0; i <= arg && i < 8 && p < end; i++) raw |= (uint64_t)(*p++) << (8 * i);
            out->j = (int64_t)raw;
            *kind = 'J';
            break;
        case 0x10: /* float */
            for (i = 0; i <= arg && i < 4 && p < end; i++) raw |= (uint64_t)(*p++) << (8 * i);
            {
                uint32_t bits = (uint32_t)raw;
                memcpy(&out->f, &bits, 4);
            }
            *kind = 'F';
            break;
        case 0x11: /* double */
            for (i = 0; i <= arg && i < 8 && p < end; i++) raw |= (uint64_t)(*p++) << (8 * i);
            memcpy(&out->d, &raw, 8);
            *kind = 'D';
            break;
        case 0x17: /* string */
            for (i = 0; i <= arg && i < 4 && p < end; i++) raw |= (uint64_t)(*p++) << (8 * i);
            out->l = (void *)(uintptr_t)raw; /* a string index, not an object */
            *kind = 's';
            break;
        case 0x18: /* type */
        case 0x19: /* field */
        case 0x1a: /* method */
        case 0x1b: /* enum */
            /* Indices into the id tables, not values a static field can hold
             * (annotations use them); advance past the payload and skip. */
            for (i = 0; i <= arg && i < 4 && p < end; i++) p++;
            *kind = 'V';
            break;
        case 0x1e: /* null */
            *kind = 'L';
            break;
        case 0x1f: /* boolean */
            out->z = arg ? 1 : 0;
            *kind = 'Z';
            break;
        default:
            p = skipEncoded(p - 1, end);
            *kind = 'V';
            break;
    }
    return p;
}

static void staticValuesApply(DexClass *c);

/* ── JNIEnv table access ─────────────────────────────────────────────── */

static const void *const *jt(void *env) { return *(const void *const *const *)env; }

/* JNINativeInterface slots (JNI 1.6) */
enum {
    J_FindClass = 6,
    J_Throw = 13,
    J_ThrowNew = 14,
    J_ExceptionOccurred = 15,
    J_ExceptionClear = 17,
    J_PushLocalFrame = 19,
    J_PopLocalFrame = 20,
    J_AllocObject = 27,
    J_GetObjectClass = 31,
    J_IsInstanceOf = 32,
    J_GetMethodID = 33,
    J_GetFieldID = 94,
    J_GetStaticMethodID = 113,
    J_GetStaticFieldID = 144,
    J_NewStringUTF = 167,
    J_GetArrayLength = 171,
    J_NewObjectArray = 172,
    J_GetObjectArrayElement = 173,
    J_SetObjectArrayElement = 174,
    J_NewBooleanArray = 175,
    J_NewByteArray = 176,
    J_NewCharArray = 177,
    J_NewShortArray = 178,
    J_NewIntArray = 179,
    J_NewLongArray = 180,
    J_NewFloatArray = 181,
    J_NewDoubleArray = 182,
    J_ExceptionCheck = 228
};

typedef void *(*FnFF)(void *, const char *);
typedef int32_t (*FnTN)(void *, void *, const char *);
typedef int32_t (*FnThrow)(void *, void *);
typedef void *(*FnExcOcc)(void *);
typedef void (*FnClear)(void *);
typedef uint8_t (*FnCheck)(void *);
typedef int32_t (*FnPush)(void *, int32_t);
typedef void *(*FnPop)(void *, void *);
typedef void *(*FnAlloc)(void *, void *);
typedef void *(*FnObjClass)(void *, void *);
typedef uint8_t (*FnInstanceOf)(void *, void *, void *);
typedef void *(*FnMeth)(void *, void *, const char *, const char *);
typedef void *(*FnField)(void *, void *, const char *, const char *);
typedef void *(*FnStr)(void *, const char *);
typedef int32_t (*FnArrLen)(void *, void *);
typedef void *(*FnNewObjArr)(void *, int32_t, void *, void *);
typedef void *(*FnGetObjArr)(void *, void *, int32_t);
typedef void (*FnSetObjArr)(void *, void *, int32_t, void *);
typedef void *(*FnNewArr)(void *, int32_t);

typedef void *(*CallObjA)(void *, void *, void *, const void *);
typedef uint8_t (*CallBoolA)(void *, void *, void *, const void *);
typedef int8_t (*CallByteA)(void *, void *, void *, const void *);
typedef uint16_t (*CallCharA)(void *, void *, void *, const void *);
typedef int16_t (*CallShortA)(void *, void *, void *, const void *);
typedef int32_t (*CallIntA)(void *, void *, void *, const void *);
typedef int64_t (*CallLongA)(void *, void *, void *, const void *);
typedef float (*CallFloatA)(void *, void *, void *, const void *);
typedef double (*CallDoubleA)(void *, void *, void *, const void *);
typedef void (*CallVoidA)(void *, void *, void *, const void *);
/* CallNonvirtual*MethodA takes the class as well as the object. */
typedef void *(*CallObjNV)(void *, void *, void *, void *, const void *);
typedef uint8_t (*CallBoolNV)(void *, void *, void *, void *, const void *);
typedef int8_t (*CallByteNV)(void *, void *, void *, void *, const void *);
typedef uint16_t (*CallCharNV)(void *, void *, void *, void *, const void *);
typedef int16_t (*CallShortNV)(void *, void *, void *, void *, const void *);
typedef int32_t (*CallIntNV)(void *, void *, void *, void *, const void *);
typedef int64_t (*CallLongNV)(void *, void *, void *, void *, const void *);
typedef float (*CallFloatNV)(void *, void *, void *, void *, const void *);
typedef double (*CallDoubleNV)(void *, void *, void *, void *, const void *);
typedef void (*CallVoidNV)(void *, void *, void *, void *, const void *);

typedef void *(*GetObjF)(void *, void *, void *);
typedef uint8_t (*GetBoolF)(void *, void *, void *);
typedef int8_t (*GetByteF)(void *, void *, void *);
typedef uint16_t (*GetCharF)(void *, void *, void *);
typedef int16_t (*GetShortF)(void *, void *, void *);
typedef int32_t (*GetIntF)(void *, void *, void *);
typedef int64_t (*GetLongF)(void *, void *, void *);
typedef float (*GetFloatF)(void *, void *, void *);
typedef double (*GetDoubleF)(void *, void *, void *);
typedef void (*SetObjF)(void *, void *, void *, void *);
typedef void (*SetBoolF)(void *, void *, void *, uint8_t);
typedef void (*SetByteF)(void *, void *, void *, int8_t);
typedef void (*SetCharF)(void *, void *, void *, uint16_t);
typedef void (*SetShortF)(void *, void *, void *, int16_t);
typedef void (*SetIntF)(void *, void *, void *, int32_t);
typedef void (*SetLongF)(void *, void *, void *, int64_t);
typedef void (*SetFloatF)(void *, void *, void *, float);
typedef void (*SetDoubleF)(void *, void *, void *, double);

#define JFN(env, slot, type) ((type)(jt(env)[slot]))
#define JFF(env, slot, type, ...) (JFN(env, slot, type))(__VA_ARGS__)

static void *jcFind(void *env, const char *name) {
    if (!name || !*name) return NULL;
    return JFF(env, J_FindClass, FnFF, env, name);
}
static void throwNew(void *env, const char *cls, const char *msg) {
    void *c = jcFind(env, cls);
    if (c) JFF(env, J_ThrowNew, FnTN, env, c, msg ? msg : "");
}
static int excCheck(void *env) { return JFF(env, J_ExceptionCheck, FnCheck, env) != 0; }
static void *excOccurred(void *env) { return JFF(env, J_ExceptionOccurred, FnExcOcc, env); }
static void excClear(void *env) { JFF(env, J_ExceptionClear, FnClear, env); }
static void *localFramePush(void *env) {
    return (void *)(uintptr_t)JFF(env, J_PushLocalFrame, FnPush, env, 24);
}
static void *localFramePop(void *env, void *result) { return JFF(env, J_PopLocalFrame, FnPop, env, result); }
static void *jniString(void *env, const char *s) {
    return s ? JFF(env, J_NewStringUTF, FnStr, env, s) : NULL;
}
static void *jniClassOf(void *env, void *obj) { return JFF(env, J_GetObjectClass, FnObjClass, env, obj); }
static int jniIsA(void *env, void *obj, void *cls) {
    return obj && cls ? JFF(env, J_IsInstanceOf, FnInstanceOf, env, obj, cls) != 0 : 0;
}
static void *jniMethod(void *env, void *cls, const char *name, const char *sig, int isStatic) {
    return isStatic ? JFF(env, J_GetStaticMethodID, FnMeth, env, cls, name, sig)
                    : JFF(env, J_GetMethodID, FnMeth, env, cls, name, sig);
}
static void *jniField(void *env, void *cls, const char *name, const char *sig, int isStatic) {
    return isStatic ? JFF(env, J_GetStaticFieldID, FnField, env, cls, name, sig)
                    : JFF(env, J_GetFieldID, FnField, env, cls, name, sig);
}

static int callJava(void *env, int kind, void *obj, void *cls, void *mid, char ret, const ApakJValue *args,
                    ApakJValue *out) {
    const void *const *t = jt(env);
    memset(out, 0, sizeof *out);
    if (!mid) return -1;
    if (kind == 0) {
        switch (ret) {
            case 'L': out->l = ((CallObjA)t[36])(env, obj, mid, args); break;
            case 'Z': out->z = ((CallBoolA)t[39])(env, obj, mid, args); break;
            case 'B': out->b = ((CallByteA)t[42])(env, obj, mid, args); break;
            case 'C': out->c = ((CallCharA)t[45])(env, obj, mid, args); break;
            case 'S': out->s = ((CallShortA)t[48])(env, obj, mid, args); break;
            case 'I': out->i = ((CallIntA)t[51])(env, obj, mid, args); break;
            case 'J': out->j = ((CallLongA)t[54])(env, obj, mid, args); break;
            case 'F': out->f = ((CallFloatA)t[57])(env, obj, mid, args); break;
            case 'D': out->d = ((CallDoubleA)t[60])(env, obj, mid, args); break;
            default: ((CallVoidA)t[63])(env, obj, mid, args); break;
        }
    } else if (kind == 1) {
        switch (ret) {
            case 'L': out->l = ((CallObjNV)t[66])(env, obj, cls, mid, args); break;
            case 'Z': out->z = ((CallBoolNV)t[69])(env, obj, cls, mid, args); break;
            case 'B': out->b = ((CallByteNV)t[72])(env, obj, cls, mid, args); break;
            case 'C': out->c = ((CallCharNV)t[75])(env, obj, cls, mid, args); break;
            case 'S': out->s = ((CallShortNV)t[78])(env, obj, cls, mid, args); break;
            case 'I': out->i = ((CallIntNV)t[81])(env, obj, cls, mid, args); break;
            case 'J': out->j = ((CallLongNV)t[84])(env, obj, cls, mid, args); break;
            case 'F': out->f = ((CallFloatNV)t[87])(env, obj, cls, mid, args); break;
            case 'D': out->d = ((CallDoubleNV)t[90])(env, obj, cls, mid, args); break;
            default: ((CallVoidNV)t[93])(env, obj, cls, mid, args); break;
        }
    } else {
        switch (ret) {
            case 'L': out->l = ((CallObjA)t[116])(env, cls, mid, args); break;
            case 'Z': out->z = ((CallBoolA)t[119])(env, cls, mid, args); break;
            case 'B': out->b = ((CallByteA)t[122])(env, cls, mid, args); break;
            case 'C': out->c = ((CallCharA)t[125])(env, cls, mid, args); break;
            case 'S': out->s = ((CallShortA)t[128])(env, cls, mid, args); break;
            case 'I': out->i = ((CallIntA)t[131])(env, cls, mid, args); break;
            case 'J': out->j = ((CallLongA)t[134])(env, cls, mid, args); break;
            case 'F': out->f = ((CallFloatA)t[137])(env, cls, mid, args); break;
            case 'D': out->d = ((CallDoubleA)t[140])(env, cls, mid, args); break;
            default: ((CallVoidA)t[143])(env, cls, mid, args); break;
        }
    }
    return 0;
}

static void fieldRead(void *env, void *obj, DexField *fd, int isStatic, ApakJValue *out) {
    const void *const *t = jt(env);
    void *cls = isStatic ? jcFind(env, fd->cls) : jniClassOf(env, obj);
    void *fid;
    char ty;
    memset(out, 0, sizeof *out);
    if (!cls) return;
    fid = jniField(env, cls, fd->name, fd->type, isStatic);
    if (!fid) return;
    ty = (fd->type && (fd->type[0] == 'L' || fd->type[0] == '[')) ? 'L' : (fd->type ? fd->type[0] : 'I');
    if (isStatic) {
        switch (ty) {
            case 'L': out->l = ((GetObjF)t[145])(env, cls, fid); break;
            case 'Z': out->z = ((GetBoolF)t[146])(env, cls, fid); break;
            case 'B': out->b = ((GetByteF)t[147])(env, cls, fid); break;
            case 'C': out->c = ((GetCharF)t[148])(env, cls, fid); break;
            case 'S': out->s = ((GetShortF)t[149])(env, cls, fid); break;
            case 'J': out->j = ((GetLongF)t[151])(env, cls, fid); break;
            case 'F': out->f = ((GetFloatF)t[152])(env, cls, fid); break;
            case 'D': out->d = ((GetDoubleF)t[153])(env, cls, fid); break;
            default: out->i = ((GetIntF)t[150])(env, cls, fid); break;
        }
    } else {
        switch (ty) {
            case 'L': out->l = ((GetObjF)t[95])(env, obj, fid); break;
            case 'Z': out->z = ((GetBoolF)t[96])(env, obj, fid); break;
            case 'B': out->b = ((GetByteF)t[97])(env, obj, fid); break;
            case 'C': out->c = ((GetCharF)t[98])(env, obj, fid); break;
            case 'S': out->s = ((GetShortF)t[99])(env, obj, fid); break;
            case 'J': out->j = ((GetLongF)t[101])(env, obj, fid); break;
            case 'F': out->f = ((GetFloatF)t[102])(env, obj, fid); break;
            case 'D': out->d = ((GetDoubleF)t[103])(env, obj, fid); break;
            default: out->i = ((GetIntF)t[100])(env, obj, fid); break;
        }
    }
}

static void fieldWrite(void *env, void *obj, DexField *fd, int isStatic, const ApakJValue *v) {
    const void *const *t = jt(env);
    void *cls = isStatic ? jcFind(env, fd->cls) : jniClassOf(env, obj);
    void *fid;
    char ty;
    if (!cls) return;
    fid = jniField(env, cls, fd->name, fd->type, isStatic);
    if (!fid) return;
    ty = (fd->type && (fd->type[0] == 'L' || fd->type[0] == '[')) ? 'L' : (fd->type ? fd->type[0] : 'I');
    if (isStatic) {
        switch (ty) {
            case 'L': ((SetObjF)t[154])(env, cls, fid, v->l); break;
            case 'Z': ((SetBoolF)t[155])(env, cls, fid, v->z); break;
            case 'B': ((SetByteF)t[156])(env, cls, fid, v->b); break;
            case 'C': ((SetCharF)t[157])(env, cls, fid, v->c); break;
            case 'S': ((SetShortF)t[158])(env, cls, fid, v->s); break;
            case 'J': ((SetLongF)t[160])(env, cls, fid, v->j); break;
            case 'F': ((SetFloatF)t[161])(env, cls, fid, v->f); break;
            case 'D': ((SetDoubleF)t[162])(env, cls, fid, v->d); break;
            default: ((SetIntF)t[159])(env, cls, fid, v->i); break;
        }
    } else {
        switch (ty) {
            case 'L': ((SetObjF)t[104])(env, obj, fid, v->l); break;
            case 'Z': ((SetBoolF)t[105])(env, obj, fid, v->z); break;
            case 'B': ((SetByteF)t[106])(env, obj, fid, v->b); break;
            case 'C': ((SetCharF)t[107])(env, obj, fid, v->c); break;
            case 'S': ((SetShortF)t[108])(env, obj, fid, v->s); break;
            case 'J': ((SetLongF)t[110])(env, obj, fid, v->j); break;
            case 'F': ((SetFloatF)t[111])(env, obj, fid, v->f); break;
            case 'D': ((SetDoubleF)t[112])(env, obj, fid, v->d); break;
            default: ((SetIntF)t[109])(env, obj, fid, v->i); break;
        }
    }
}

/* static_values: one encoded scalar per `static final`, in the same order as
 * the class_data's static-field list (DEX format, static_values_off). A
 * missing initialiser here is the kind of bug that silently turns a version
 * string into null, so it is applied before any of the class's code can run. */
static void staticValuesApply(DexClass *c) {
    const uint8_t *p, *end;
    uint32_t n, i;
    void *env = apak_jniMainEnv();
    if (!c->staticValuesOff || !c->file || !c->jclass || c->nstatic == 0 || !env) return;
    if ((uint64_t)c->staticValuesOff >= c->file->len) return;
    p = c->file->data + c->staticValuesOff;
    end = c->file->data + c->file->len;
    n = uleb(&p, end);
    if (n > (uint32_t)c->nstatic) n = (uint32_t)c->nstatic;
    for (i = 0; i < n && p < end; i++) {
        DexField *fd = c->staticFields[i];
        ApakJValue v;
        char kind;
        p = readEncoded(p, end, &v, &kind);
        if (!fd || kind == 'V') continue;
        if (kind == 's') {
            const char *s = dexString(c->file, (uint32_t)(uintptr_t)v.l);
            v.l = s ? jniString(env, s) : NULL;
        }
        fieldWrite(env, NULL, fd, 1, &v);
    }
}

/* ── execution ───────────────────────────────────────────────────────── */

typedef struct Frame {
    DexMethod *m;
    uint64_t *r;
    uint32_t pc;
    ApakJValue result;
    int hasResult;
    void *exception;
} Frame;

static int execMethod(void *env, DexMethod *m, ApakJObject *self, const ApakJValue *args, ApakJValue *out);
static void ensureInit(void *env, DexClass *c);

static uint64_t wideGet(const uint64_t *r, int v) {
    return (uint64_t)(uint32_t)r[v] | ((uint64_t)(uint32_t)r[v + 1] << 32);
}
static void wideSet(uint64_t *r, int v, uint64_t x) {
    r[v] = (uint32_t)x;
    r[v + 1] = (uint32_t)(x >> 32);
}
static float f32(uint32_t bits) {
    float f;
    memcpy(&f, &bits, 4);
    return f;
}
static double f64(uint64_t bits) {
    double d;
    memcpy(&d, &bits, 8);
    return d;
}
static uint32_t f32bits(float f) {
    uint32_t b;
    memcpy(&b, &f, 4);
    return b;
}
static uint64_t f64bits(double d) {
    uint64_t b;
    memcpy(&b, &d, 8);
    return b;
}

/* Java's float/double -> int/long conversions clamp instead of invoking C's
 * undefined behaviour for out-of-range values; NaN becomes 0. */
static int32_t floatToInt(double x) {
    if (isnan(x)) return 0;
    if (x >= 2147483648.0) return (int32_t)0x7fffffff;
    if (x <= -2147483648.0) return (int32_t)0x80000000;
    return (int32_t)x;
}

static int64_t floatToLong(double x) {
    if (isnan(x)) return 0;
    if (x >= 9223372036854775808.0) return (int64_t)0x7fffffffffffffffULL;
    if (x <= -9223372036854775808.0) return (int64_t)0x8000000000000000ULL;
    return (int64_t)x;
}

/* The class that declares a field, for a field id from another DEX file (its
 * DexField is not the declaring class's own, so it has no owner yet). */
static DexClass *findFieldOwner(DexClass *c, const char *name, const char *type) {
    int depth = 0;
    while (c && depth++ < 64) {
        int i;
        for (i = 0; i < c->nfields; i++) {
            DexField *fd = c->fields[i];
            if (fd->declared && strcmp(fd->name, name) == 0 && strcmp(fd->type, type) == 0) return c;
        }
        c = findClassModel(c->superName);
    }
    return NULL;
}

static int typeInstantiated(void *env, void *obj, const DexFile *f, int32_t typeIdx) {
    const char *desc;
    char name[512];
    void *cls;
    if (typeIdx < 0) return 1; /* catch-all */
    desc = dexType(f, (uint32_t)typeIdx);
    if (!desc) return 0;
    if (desc[0] == 'L') {
        const char *n = classNameOf(desc);
        snprintf(name, sizeof name, "%s", n ? n : "");
    } else {
        snprintf(name, sizeof name, "%s", desc);
    }
    cls = jcFind(env, name);
    return jniIsA(env, obj, cls);
}

static int findHandler(Frame *f, void *env, void *ex) {
    const DexMethod *m = f->m;
    const DexFile *file = m->file;
    uint16_t i;
    if (!m->tries || !m->triesSize) return -1;
    for (i = 0; i < m->triesSize; i++) {
        const uint8_t *t = m->tries + 8u * i;
        uint32_t start = rd32(t);
        uint16_t count = rd16(t + 4);
        uint16_t off = rd16(t + 6);
        const uint8_t *p, *end = file->data + file->len;
        int32_t size, n, k;
        if (f->pc < start || f->pc >= start + count) continue;
        p = m->handlers + off;
        size = sleb(&p, end);
        /* A negative size means |size| typed handlers followed by a catch-all;
         * the typed ones must be tried first. */
        n = size < 0 ? (size == INT32_MIN ? 0 : -size) : size;
        for (k = 0; k < n && p < end; k++) {
            int32_t typeIdx = sleb(&p, end);
            uint32_t addr = uleb(&p, end);
            if (typeInstantiated(env, ex, file, typeIdx)) return (int)addr;
        }
        if (size <= 0 && p < end) return (int)uleb(&p, end);
        return -1;
    }
    return -1;
}

/* 1 handled (pc moved), 0 no exception, -1 unhandled (still pending). */
static int handlePending(Frame *f, void *env) {
    void *ex;
    int addr;
    if (!excCheck(env)) return 0;
    ex = excOccurred(env);
    addr = findHandler(f, env, ex);
    if (addr < 0) return -1;
    excClear(env);
    f->exception = ex;
    f->pc = (uint32_t)addr;
    return 1;
}

static DexMethod *findMethodIn(DexClass *c, const char *name, const char *sig) {
    int i;
    for (i = 0; c && i < c->nmethods; i++)
        if (strcmp(c->methods[i]->name, name) == 0 && strcmp(c->methods[i]->sig, sig) == 0) return c->methods[i];
    return NULL;
}

static DexClass *findMethodOwner(DexClass *c, const char *name, const char *sig) {
    int depth = 0;
    while (c && depth++ < 64) {
        if (findMethodIn(c, name, sig)) return c;
        c = findClassModel(c->superName);
    }
    return NULL;
}

static void ensureInit(void *env, DexClass *c) {
    DexMethod *clinit;
    ApakJValue r;
    if (!c) return;
    if (c->initState == 3) {
        /* A failed <clinit> is sticky: later uses throw, as Java does. */
        throwNew(env, "java/lang/NoClassDefFoundError", c->name);
        return;
    }
    if (c->initState == 1 || c->initState == 2) return;
    c->initState = 1;
    clinit = c->clinit;
    if (clinit && clinit->code) {
        memset(&r, 0, sizeof r);
        if (execMethod(env, clinit, NULL, NULL, &r) != 0) {
            c->initState = 3;
            return;
        }
    }
    c->initState = 2;
}

static void *newArrayFor(void *env, const char *desc, int32_t len) {
    char elem;
    void *arr = NULL;
    if (!desc || desc[0] != '[' || len < 0) {
        if (len < 0) throwNew(env, "java/lang/NegativeArraySizeException", "");
        return NULL;
    }
    elem = desc[1];
    if (elem == 'L') {
        const char *ec = classNameOf(desc + 1);
        void *cls = jcFind(env, ec);
        arr = JFF(env, J_NewObjectArray, FnNewObjArr, env, len, cls, NULL);
    } else if (elem == '[') {
        void *cls = jcFind(env, desc + 1);
        arr = JFF(env, J_NewObjectArray, FnNewObjArr, env, len, cls, NULL);
    } else {
        switch (elem) {
            case 'Z': arr = JFF(env, J_NewBooleanArray, FnNewArr, env, len); break;
            case 'B': arr = JFF(env, J_NewByteArray, FnNewArr, env, len); break;
            case 'C': arr = JFF(env, J_NewCharArray, FnNewArr, env, len); break;
            case 'S': arr = JFF(env, J_NewShortArray, FnNewArr, env, len); break;
            case 'I': arr = JFF(env, J_NewIntArray, FnNewArr, env, len); break;
            case 'J': arr = JFF(env, J_NewLongArray, FnNewArr, env, len); break;
            case 'F': arr = JFF(env, J_NewFloatArray, FnNewArr, env, len); break;
            case 'D': arr = JFF(env, J_NewDoubleArray, FnNewArr, env, len); break;
            default: break;
        }
    }
    return arr;
}

static int arrayGet(void *env, void *arr, int32_t idx, char *elem, uint64_t *out) {
    int32_t len = 0;
    char et = 0;
    void *data;
    if (!arr) {
        throwNew(env, "java/lang/NullPointerException", "");
        return -1;
    }
    data = apak_jniArrayData((ApakJObject *)arr, &len, &et);
    if (!data || idx < 0 || idx >= len) {
        throwNew(env, "java/lang/ArrayIndexOutOfBoundsException", "");
        return -1;
    }
    *elem = et;
    switch (et) {
        case 'Z': *out = ((uint8_t *)data)[idx]; break;
        case 'B': *out = (uint64_t)(uint32_t)(int32_t)((int8_t *)data)[idx]; break;
        case 'C': *out = ((uint16_t *)data)[idx]; break;
        case 'S': *out = (uint64_t)(uint32_t)(int32_t)((int16_t *)data)[idx]; break;
        case 'I': *out = ((uint32_t *)data)[idx]; break;
        case 'J': *out = ((uint64_t *)data)[idx]; break;
        case 'F': *out = f32bits(((float *)data)[idx]); break;
        case 'D': *out = f64bits(((double *)data)[idx]); break;
        case 'L':
            *out = (uint64_t)(uintptr_t)((ApakJObject **)data)[idx];
            break;
        default: return -1;
    }
    return 0;
}

static int arrayPut(void *env, void *arr, int32_t idx, uint64_t v) {
    int32_t len = 0;
    char et = 0;
    void *data;
    if (!arr) {
        throwNew(env, "java/lang/NullPointerException", "");
        return -1;
    }
    data = apak_jniArrayData((ApakJObject *)arr, &len, &et);
    if (!data || idx < 0 || idx >= len) {
        throwNew(env, "java/lang/ArrayIndexOutOfBoundsException", "");
        return -1;
    }
    switch (et) {
        case 'Z': ((uint8_t *)data)[idx] = v ? 1 : 0; break;
        case 'B': ((int8_t *)data)[idx] = (int8_t)v; break;
        case 'C': ((uint16_t *)data)[idx] = (uint16_t)v; break;
        case 'S': ((int16_t *)data)[idx] = (int16_t)v; break;
        case 'I': ((uint32_t *)data)[idx] = (uint32_t)v; break;
        case 'J': ((uint64_t *)data)[idx] = v; break;
        case 'F': ((float *)data)[idx] = f32((uint32_t)v); break;
        case 'D': ((double *)data)[idx] = f64(v); break;
        case 'L': apak_jniArraySet((ApakJObject *)arr, idx, (ApakJObject *)(uintptr_t)v); break;
        default: return -1;
    }
    return 0;
}

static int invokeDex(Frame *f, void *env, int kind, uint32_t midx, const uint16_t *regs, int count) {
    DexMethod *dm;
    ApakJValue a[APAK_JNI_MAXARGS];
    int ri = 0, ai = 0, i, expect, isStatic;
    void *obj = NULL, *cls = NULL, *mid = NULL;
    char ret;
    if (!f->m->file || midx >= f->m->file->nmethods) return -1;
    dm = &f->m->file->methods[midx];
    memset(a, 0, sizeof a);
    /* The opcode settles staticness for a framework method: its method_id has
     * no access flags, so dm->isStatic is only known for the APK's own
     * methods. invoke-static on System.getProperty is the common case. */
    isStatic = dm->isStatic || kind == 2;
    /* count is in register words: a long or double parameter takes two. */
    expect = isStatic ? 0 : 1;
    for (i = 0; i < dm->nargs; i++) expect += (dm->args[i] == 'J' || dm->args[i] == 'D') ? 2 : 1;
    if (count != expect || dm->nargs >= APAK_JNI_MAXARGS) {
        fprintf(stderr, DEX_TAG "invoke %s.%s%s with %d registers, wanted %d\n", dm->cls ? dm->cls : "?",
                dm->name ? dm->name : "?", dm->sig ? dm->sig : "?", count, expect);
        throwNew(env, "java/lang/VerifyError", "invoke register count");
        return -1;
    }
    if (!isStatic) {
        /* The receiver travels as `self`; jnienv's Call*MethodA takes only the
         * declared parameters, so it must not also sit in a[0]. */
        obj = (void *)(uintptr_t)f->r[regs[ri++]];
        if (!obj) {
            throwNew(env, "java/lang/NullPointerException", dm->name);
            return -1;
        }
    }
    for (i = 0; i < dm->nargs && ri < count; i++) {
        char t = dm->args[i];
        if (t == 'J' || t == 'D') {
            uint64_t w = wideGet(f->r, regs[ri]);
            ri += 2;
            if (t == 'J') a[ai].j = (int64_t)w;
            else a[ai].d = f64(w);
        } else {
            uint64_t v = f->r[regs[ri++]];
            switch (t) {
                case 'Z': a[ai].z = (uint8_t)v; break;
                case 'B': a[ai].b = (int8_t)v; break;
                case 'C': a[ai].c = (uint16_t)v; break;
                case 'S': a[ai].s = (int16_t)v; break;
                case 'I': a[ai].i = (int32_t)v; break;
                case 'F': a[ai].f = f32((uint32_t)v); break;
                default: a[ai].l = (void *)(uintptr_t)v; break;
            }
        }
        ai++;
    }
    ret = dm->ret;
    if (kind == 2) {
        cls = jcFind(env, dm->cls);
        if (cls) mid = jniMethod(env, cls, dm->name, dm->sig, 1);
    } else if (kind == 1) {
        cls = jcFind(env, dm->cls);
        if (cls) mid = jniMethod(env, cls, dm->name, dm->sig, 0);
    } else {
        cls = obj ? jniClassOf(env, obj) : NULL;
        if (cls) mid = jniMethod(env, cls, dm->name, dm->sig, 0);
    }
    if (!mid) {
        char msg[512];
        snprintf(msg, sizeof msg, "%s.%s%s", dm->cls ? dm->cls : "?", dm->name ? dm->name : "?",
                 dm->sig ? dm->sig : "?");
        fprintf(stderr, DEX_TAG "no method %s\n", msg);
        throwNew(env, "java/lang/NoSuchMethodError", msg);
        return -1;
    }
    callJava(env, kind, obj, cls, mid, ret, a, &f->result);
    f->hasResult = ret != 'V';
    return 0;
}

/* kind: 0 virtual, 1 nonvirtual (direct/super), 2 static */
static int execMethod(void *env, DexMethod *m, ApakJObject *self, const ApakJValue *args, ApakJValue *out) {
    Frame f;
    const uint16_t *cu;
    uint64_t *r;
    void *lf = NULL;
    int rc = -1;
    int paramStart, p, i;
    memset(out, 0, sizeof *out);
    memset(&f, 0, sizeof f);
    if (!m) return -1;
    if (!m->code) {
        fprintf(stderr, DEX_TAG "no bytecode for %s.%s%s\n", m->owner ? m->owner->name : "?", m->name, m->sig);
        throwNew(env, "java/lang/AbstractMethodError", m->name);
        return -1;
    }
    if (g_depth >= DEX_MAX_DEPTH) {
        throwNew(env, "java/lang/StackOverflowError", "bytecode recursion");
        return -1;
    }
    g_depth++;
    g_execCalls++;
    if (m->ins > m->registers || m->registers > 4096) {
        throwNew(env, "java/lang/VerifyError", "register count");
        g_depth--;
        return -1;
    }
    ensureInit(env, m->owner);
    if (excCheck(env)) {
        g_depth--;
        return -1;
    }
    /* Spare cells keep every 8-bit/nibble register operand, and the second
     * word of a wide one, inside the allocation even in a malformed DEX; the
     * 16-bit forms are checked below. */
    r = (uint64_t *)calloc((size_t)m->registers + 512, sizeof *r);
    if (!r) {
        throwNew(env, "java/lang/OutOfMemoryError", "registers");
        g_depth--;
        return -1;
    }
    /* Objects this method creates are released when it returns; the return
     * value is promoted into the caller's frame. */
    lf = localFramePush(env);
    f.m = m;
    f.r = r;
    f.pc = 0;
    paramStart = (int)m->registers - (int)m->ins;
    p = paramStart;
    if (!m->isStatic && p >= 0 && p < m->registers) r[p++] = (uint64_t)(uintptr_t)self;
    for (i = 0; args && i < m->nargs && p < m->registers; i++) {
        char t = m->args[i];
        if (t == 'J' || t == 'D') {
            uint64_t w = (t == 'J') ? (uint64_t)args[i].j : f64bits(args[i].d);
            if (p + 1 < m->registers) wideSet(r, p, w);
            p += 2;
        } else {
            switch (t) {
                case 'Z': r[p++] = args[i].z; break;
                case 'B': r[p++] = (uint8_t)args[i].b; break;
                case 'C': r[p++] = args[i].c; break;
                case 'S': r[p++] = (uint16_t)args[i].s; break;
                case 'I': r[p++] = (uint32_t)args[i].i; break;
                case 'F': r[p++] = f32bits(args[i].f); break;
                default: r[p++] = (uint64_t)(uintptr_t)args[i].l; break;
            }
        }
    }
    cu = (const uint16_t *)(m->code + 16);
    while (f.pc < m->insnsSize) {
        uint32_t u0 = cu[f.pc];
        uint8_t op = (uint8_t)(u0 & 0xff);
        uint32_t A = (u0 >> 8) & 0xf, B = u0 >> 12;
        uint32_t idx = 0;
        uint32_t pc0 = f.pc;
        g_execOps++;
#define NEXT(n) (f.pc = pc0 + (n))
#define R(i) (f.r[(i)])
#define I32(i) ((uint32_t)f.r[(i)])
#define OBJ(i) ((void *)(uintptr_t)f.r[(i)])
#define WIDE(i) wideGet(f.r, (i))
#define SETW(i, x) wideSet(f.r, (i), (uint64_t)(x))
        switch (op) {
            case 0x00: /* nop */
                NEXT(1);
                break;
            case 0x01: /* move vA, vB */
                R(A) = (uint32_t)R(B);
                NEXT(1);
                break;
            case 0x02: /* move/from16 */
                if (cu[pc0 + 1] >= m->registers) goto bad_register;
                R(A) = (uint32_t)R(cu[pc0 + 1]);
                NEXT(2);
                break;
            case 0x03: /* move/16 */
                if (cu[pc0 + 1] >= m->registers || cu[pc0 + 2] >= m->registers) goto bad_register;
                R(cu[pc0 + 1]) = (uint32_t)R(cu[pc0 + 2]);
                NEXT(3);
                break;
            case 0x04: /* move-wide */
                R(A) = R(B);
                R(A + 1) = R(B + 1);
                NEXT(1);
                break;
            case 0x05: {
                uint32_t a = u0 >> 8, b = cu[pc0 + 1];
                if (b + 1 >= m->registers) goto bad_register;
                R(a) = R(b);
                R(a + 1) = R(b + 1);
                NEXT(2);
                break;
            }
            case 0x06: {
                uint32_t a = cu[pc0 + 1], b = cu[pc0 + 2];
                if (a + 1 >= m->registers || b + 1 >= m->registers) goto bad_register;
                R(a) = R(b);
                R(a + 1) = R(b + 1);
                NEXT(3);
                break;
            }
            case 0x07: /* move-object */
                R(A) = R(B);
                NEXT(1);
                break;
            case 0x08: /* move-object/from16 */
                if (cu[pc0 + 1] >= m->registers) goto bad_register;
                R(A) = R(cu[pc0 + 1]);
                NEXT(2);
                break;
            case 0x09: /* move-object/16 */
                if (cu[pc0 + 1] >= m->registers || cu[pc0 + 2] >= m->registers) goto bad_register;
                R(cu[pc0 + 1]) = R(cu[pc0 + 2]);
                NEXT(3);
                break;
            case 0x0a: /* move-result */
                R(u0 >> 8) = (uint32_t)f.result.i;
                f.hasResult = 0;
                NEXT(1);
                break;
            case 0x0b: /* move-result-wide */
                SETW(u0 >> 8, f.result.j);
                f.hasResult = 0;
                NEXT(1);
                break;
            case 0x0c: /* move-result-object */
                R(u0 >> 8) = (uint64_t)(uintptr_t)f.result.l;
                f.hasResult = 0;
                NEXT(1);
                break;
            case 0x0d: /* move-exception */
                R(u0 >> 8) = (uint64_t)(uintptr_t)f.exception;
                f.exception = NULL;
                NEXT(1);
                break;
            case 0x0e: /* return-void */
                rc = 0;
                goto done;
            case 0x0f: /* return */
                out->i = (int32_t)I32(u0 >> 8);
                rc = 0;
                goto done;
            case 0x10: /* return-wide */
                out->j = (int64_t)WIDE(u0 >> 8);
                rc = 0;
                goto done;
            case 0x11: /* return-object */
                out->l = OBJ(u0 >> 8);
                rc = 0;
                goto done;
            case 0x12: { /* const/4 */
                int32_t lit4 = (int32_t)((u0 >> 12) & 0xf);
                if (lit4 & 8) lit4 -= 16;
                R(A) = (uint32_t)lit4;
                NEXT(1);
                break;
            }
            case 0x13: /* const/16 */
                R(u0 >> 8) = (uint32_t)(int32_t)(int16_t)cu[pc0 + 1];
                NEXT(2);
                break;
            case 0x14: /* const */
                R(u0 >> 8) = (uint32_t)((uint32_t)cu[pc0 + 1] | ((uint32_t)cu[pc0 + 2] << 16));
                NEXT(3);
                break;
            case 0x15: /* const/high16 */
                R(u0 >> 8) = (uint32_t)((uint32_t)cu[pc0 + 1] << 16);
                NEXT(2);
                break;
            case 0x16: /* const-wide/16 */
                SETW(u0 >> 8, (int64_t)(int16_t)cu[pc0 + 1]);
                NEXT(2);
                break;
            case 0x17: /* const-wide/32 */
                SETW(u0 >> 8, (int64_t)(int32_t)((uint32_t)cu[pc0 + 1] | ((uint32_t)cu[pc0 + 2] << 16)));
                NEXT(3);
                break;
            case 0x18: { /* const-wide */
                uint64_t w = (uint64_t)cu[pc0 + 1] | ((uint64_t)cu[pc0 + 2] << 16) | ((uint64_t)cu[pc0 + 3] << 32) |
                             ((uint64_t)cu[pc0 + 4] << 48);
                SETW(u0 >> 8, w);
                NEXT(5);
                break;
            }
            case 0x19: /* const-wide/high16 */
                SETW(u0 >> 8, (uint64_t)(int16_t)cu[pc0 + 1] << 48);
                NEXT(2);
                break;
            case 0x1a: /* const-string */
            case 0x1c: { /* const-class */
                uint32_t a = u0 >> 8;
                idx = cu[pc0 + 1];
                if (op == 0x1a) {
                    const char *s = dexString(m->file, idx);
                    if (s) {
                        R(a) = (uint64_t)(uintptr_t)jniString(env, s);
                    } else {
                        R(a) = 0;
                    }
                } else {
                    const char *d = dexType(m->file, idx);
                    const char *n = d ? classNameOf(d) : NULL;
                    R(a) = n ? (uint64_t)(uintptr_t)jcFind(env, n) : 0;
                }
                NEXT(2);
                break;
            }
            case 0x1b: /* const-string/jumbo */
            case 0x1f: { /* check-cast */
                if (op == 0x1b) {
                    idx = (uint32_t)cu[pc0 + 1] | ((uint32_t)cu[pc0 + 2] << 16);
                    {
                        const char *s = dexString(m->file, idx);
                        R(u0 >> 8) = s ? (uint64_t)(uintptr_t)jniString(env, s) : 0;
                    }
                    NEXT(3);
                } else {
                    const char *d = dexType(m->file, cu[pc0 + 1]);
                    const char *n = d ? classNameOf(d) : NULL;
                    void *o = OBJ(u0 >> 8);
                    if (o && n) {
                        void *c = jcFind(env, n);
                        if (c && !jniIsA(env, o, c)) {
                            throwNew(env, "java/lang/ClassCastException", n);
                            if (handlePending(&f, env) < 0) goto done;
                            break;
                        }
                    }
                    NEXT(2);
                }
                break;
            }
            case 0x1d: /* monitor-enter */
            case 0x1e: /* monitor-exit */
                NEXT(1);
                break;
            case 0x20: { /* instance-of vA, vB, type */
                const char *d = dexType(m->file, cu[pc0 + 1]);
                const char *n = d ? classNameOf(d) : NULL;
                void *o = OBJ(B);
                void *c = n ? jcFind(env, n) : NULL;
                R(A) = (o && c && jniIsA(env, o, c)) ? 1 : 0;
                NEXT(2);
                break;
            }
            case 0x21: { /* array-length */
                void *o = OBJ(B);
                int32_t len = 0;
                char et;
                if (!o) {
                    throwNew(env, "java/lang/NullPointerException", "");
                    if (handlePending(&f, env) < 0) goto done;
                    break;
                }
                apak_jniArrayData((ApakJObject *)o, &len, &et);
                R(A) = (uint32_t)len;
                NEXT(1);
                break;
            }
            case 0x22: { /* new-instance */
                const char *d = dexType(m->file, cu[pc0 + 1]);
                const char *n = d ? classNameOf(d) : NULL;
                void *c;
                if (!n) {
                    R(u0 >> 8) = 0;
                    NEXT(2);
                    break;
                }
                ensureInit(env, findClassModel(n));
                if (excCheck(env)) {
                    int h = handlePending(&f, env);
                    if (h < 0) goto done;
                    continue;
                }
                c = jcFind(env, n);
                R(u0 >> 8) = c ? (uint64_t)(uintptr_t)JFF(env, J_AllocObject, FnAlloc, env, c) : 0;
                NEXT(2);
                break;
            }
            case 0x23: { /* new-array */
                const char *d = dexType(m->file, cu[pc0 + 1]);
                int32_t len = (int32_t)I32(B);
                void *a = newArrayFor(env, d, len);
                if (!a && !excCheck(env)) throwNew(env, "java/lang/IllegalArgumentException", "array type");
                if (excCheck(env)) {
                    int h = handlePending(&f, env);
                    if (h < 0) goto done;
                    continue;
                }
                R(A) = (uint64_t)(uintptr_t)a;
                NEXT(2);
                break;
            }
            case 0x24: /* filled-new-array */
            case 0x25: { /* filled-new-array/range */
                const char *d = dexType(m->file, cu[pc0 + (op == 0x24 ? 1 : 2)]);
                void *arr;
                int count, first, k, elems, wide;
                int regs[5];
                if (op == 0x24) {
                    count = (int)((u0 >> 12) & 0xf);
                    regs[0] = cu[pc0 + 2] & 0xf;
                    regs[1] = (cu[pc0 + 2] >> 4) & 0xf;
                    regs[2] = (cu[pc0 + 2] >> 8) & 0xf;
                    regs[3] = (cu[pc0 + 2] >> 12) & 0xf;
                    regs[4] = (int)((u0 >> 8) & 0xf);
                    first = 0;
                } else {
                    count = (int)(u0 >> 8);
                    first = cu[pc0 + 1];
                    if ((uint32_t)(first + count) > m->registers) goto bad_register;
                }
                /* The 35c form has four register nibbles plus G, so at most
                 * five words. The /range form carries an 8-bit count and may
                 * fill an array of up to 255 words; rejecting it at five broke
                 * ordinary Java array literals. */
                if (op == 0x24 && count > 5) {
                    throwNew(env, "java/lang/VerifyError", "filled-new-array count");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                if (!d || d[0] != '[' || count < 0) {
                    throwNew(env, "java/lang/VerifyError", "filled-new-array");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                /* A long/double element takes two registers, so the count is
                 * in words and the array is half as long. */
                wide = d[1] == 'J' || d[1] == 'D';
                if (wide && (count & 1)) {
                    throwNew(env, "java/lang/VerifyError", "filled-new-array wide");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                elems = wide ? count / 2 : count;
                arr = newArrayFor(env, d, elems);
                if (!arr) {
                    if (!excCheck(env)) throwNew(env, "java/lang/VerifyError", "array type");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                for (k = 0; k < elems; k++) {
                    int rr = (op == 0x24) ? regs[wide ? 2 * k : k] : first + (wide ? 2 * k : k);
                    char et = d[1];
                    if (et == 'L' || et == '[') arrayPut(env, arr, k, R(rr));
                    else if (wide) arrayPut(env, arr, k, wideGet(f.r, rr));
                    else arrayPut(env, arr, k, (uint32_t)R(rr));
                }
                f.result.l = arr;
                f.hasResult = 1;
                NEXT(3);
                break;
            }
            case 0x26: { /* fill-array-data */
                uint32_t a = u0 >> 8;
                int32_t off = (int32_t)((uint32_t)cu[pc0 + 1] | ((uint32_t)cu[pc0 + 2] << 16));
                const uint8_t *pay;
                void *arr = OBJ(a);
                uint16_t width;
                uint32_t size, k;
                int32_t len = 0;
                char et = 0;
                void *data;
                if (off < 0 || (uint32_t)off > m->insnsSize - pc0 ||
                    (uint32_t)off + 8u > m->insnsSize - pc0) {
                    throwNew(env, "java/lang/VerifyError", "fill-array-data offset");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                pay = (const uint8_t *)(cu + pc0 + off);
                if (rd16(pay) != 0x0300) {
                    throwNew(env, "java/lang/VerifyError", "fill-array-data payload");
                    if (handlePending(&f, env) < 0) goto done;
                    break;
                }
                width = rd16(pay + 2);
                size = rd32(pay + 4);
                if (width == 0 || width > 8 ||
                    (uint64_t)size * width + 8u > (uint64_t)(m->insnsSize - pc0 - (uint32_t)off)) {
                    throwNew(env, "java/lang/VerifyError", "fill-array-data payload size");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                data = apak_jniArrayData((ApakJObject *)arr, &len, &et);
                if (!data || (int32_t)size > len) {
                    throwNew(env, "java/lang/ArrayIndexOutOfBoundsException", "");
                    if (handlePending(&f, env) < 0) goto done;
                    break;
                }
                for (k = 0; k < size; k++) {
                    const uint8_t *q = pay + 8 + (size_t)k * width;
                    uint64_t v = 0;
                    int b;
                    for (b = 0; b < width && b < 8; b++) v |= (uint64_t)q[b] << (8 * b);
                    switch (et) {
                        case 'Z': ((uint8_t *)data)[k] = (uint8_t)v; break;
                        case 'B': ((int8_t *)data)[k] = (int8_t)v; break;
                        case 'C': ((uint16_t *)data)[k] = (uint16_t)v; break;
                        case 'S': ((int16_t *)data)[k] = (int16_t)v; break;
                        case 'I': ((uint32_t *)data)[k] = (uint32_t)v; break;
                        case 'J': ((uint64_t *)data)[k] = v; break;
                        case 'F': ((float *)data)[k] = f32((uint32_t)v); break;
                        case 'D': ((double *)data)[k] = f64(v); break;
                        default: break;
                    }
                }
                {
                    uint32_t adv = 3;
                    if ((pc0 + adv) & 1) adv++;
                    adv += 4 + (uint32_t)(((size_t)size * width + 1) / 2);
                    NEXT(adv);
                }
                break;
            }
            case 0x27: { /* throw */
                void *o = OBJ(u0 >> 8);
                if (!o) {
                    throwNew(env, "java/lang/NullPointerException", "");
                } else {
                    JFF(env, J_Throw, FnThrow, env, o);
                }
                if (handlePending(&f, env) < 0) goto done;
                break;
            }
            case 0x28: { /* goto */
                int32_t off = (int8_t)(u0 >> 8);
                f.pc = pc0 + off;
                break;
            }
            case 0x29: { /* goto/16 */
                int32_t off = (int16_t)cu[pc0 + 1];
                f.pc = pc0 + off;
                break;
            }
            case 0x2a: { /* goto/32 */
                int32_t off = (int32_t)((uint32_t)cu[pc0 + 1] | ((uint32_t)cu[pc0 + 2] << 16));
                f.pc = pc0 + off;
                break;
            }
            case 0x2b: /* packed-switch */
            case 0x2c: { /* sparse-switch */
                uint32_t a = u0 >> 8;
                int32_t off = (int32_t)((uint32_t)cu[pc0 + 1] | ((uint32_t)cu[pc0 + 2] << 16));
                const uint8_t *pay;
                int32_t key = (int32_t)I32(a);
                uint32_t target = (uint32_t)-1;
                uint16_t size;
                uint32_t k, need;
                if (off < 0 || (uint32_t)off + 4u > m->insnsSize - pc0) {
                    throwNew(env, "java/lang/VerifyError", "switch payload offset");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                pay = (const uint8_t *)(cu + pc0 + off);
                if (rd16(pay) != (op == 0x2b ? 0x0100 : 0x0200)) {
                    throwNew(env, "java/lang/VerifyError", "switch payload ident");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                size = rd16(pay + 2);
                /* The payload is in 16-bit code units: packed is ident + size +
                 * first_key + size targets (4 + 2*size); sparse is ident + size +
                 * size keys + size targets (2 + 4*size). Counting each 32-bit
                 * entry as four units rejected real javac switch tables. */
                need = op == 0x2b ? 4u + 2u * size : 2u + 4u * size;
                if ((uint32_t)off + need > m->insnsSize - pc0) {
                    throwNew(env, "java/lang/VerifyError", "switch payload size");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                if (op == 0x2b) {
                    int32_t first = (int32_t)rd32(pay + 4);
                    for (k = 0; k < size; k++) {
                        if (key == first + (int32_t)k) {
                            target = rd32(pay + 8 + 4u * k);
                            break;
                        }
                    }
                } else {
                    const uint8_t *keys = pay + 4;
                    const uint8_t *targets = keys + 4u * size;
                    for (k = 0; k < size; k++) {
                        if (key == (int32_t)rd32(keys + 4u * k)) {
                            target = rd32(targets + 4u * k);
                            break;
                        }
                    }
                }
                f.pc = target == (uint32_t)-1 ? pc0 + 3 : (uint32_t)((int32_t)pc0 + (int32_t)target);
                break;
            }
            case 0x2d: { /* cmpl-float */
                float x = f32((uint32_t)R(cu[pc0 + 1] & 0xff)), y = f32((uint32_t)R(cu[pc0 + 1] >> 8));
                R(u0 >> 8) = (uint32_t)(isnan(x) || isnan(y) ? -1 : (x < y ? -1 : (x > y ? 1 : 0)));
                NEXT(2);
                break;
            }
            case 0x2e: { /* cmpg-float */
                float x = f32((uint32_t)R(cu[pc0 + 1] & 0xff)), y = f32((uint32_t)R(cu[pc0 + 1] >> 8));
                R(u0 >> 8) = (uint32_t)(isnan(x) || isnan(y) ? 1 : (x < y ? -1 : (x > y ? 1 : 0)));
                NEXT(2);
                break;
            }
            case 0x2f: { /* cmpl-double */
                double x = f64(wideGet(f.r, cu[pc0 + 1] & 0xff)), y = f64(wideGet(f.r, cu[pc0 + 1] >> 8));
                R(u0 >> 8) = (uint32_t)(isnan(x) || isnan(y) ? -1 : (x < y ? -1 : (x > y ? 1 : 0)));
                NEXT(2);
                break;
            }
            case 0x30: { /* cmpg-double */
                double x = f64(wideGet(f.r, cu[pc0 + 1] & 0xff)), y = f64(wideGet(f.r, cu[pc0 + 1] >> 8));
                R(u0 >> 8) = (uint32_t)(isnan(x) || isnan(y) ? 1 : (x < y ? -1 : (x > y ? 1 : 0)));
                NEXT(2);
                break;
            }
            case 0x31: { /* cmp-long */
                int64_t x = (int64_t)wideGet(f.r, cu[pc0 + 1] & 0xff), y = (int64_t)wideGet(f.r, cu[pc0 + 1] >> 8);
                R(u0 >> 8) = (uint32_t)(x < y ? -1 : (x > y ? 1 : 0));
                NEXT(2);
                break;
            }
            case 0x32: case 0x33: case 0x34: case 0x35: case 0x36: case 0x37: { /* if-eq .. if-le */
                int32_t x = (int32_t)I32(A), y = (int32_t)I32(B);
                int32_t off = (int16_t)cu[pc0 + 1];
                int t = op - 0x32;
                int take = 0;
                switch (t) {
                    /* References are compared by their full 64-bit value here;
                     * int operands have zero-extended upper halves. */
                    case 0: take = R(A) == R(B); break;
                    case 1: take = R(A) != R(B); break;
                    case 2: take = x < y; break;
                    case 3: take = x >= y; break;
                    case 4: take = x > y; break;
                    case 5: take = x <= y; break;
                }
                f.pc = take ? (uint32_t)((int32_t)pc0 + off) : pc0 + 2;
                break;
            }
            case 0x38: case 0x39: case 0x3a: case 0x3b: case 0x3c: case 0x3d: { /* if-eqz .. if-lez */
                uint64_t raw = R(u0 >> 8);
                int32_t x = (int32_t)(uint32_t)raw;
                int32_t off = (int16_t)cu[pc0 + 1];
                int t = op - 0x38;
                int take = 0;
                switch (t) {
                    case 0: take = raw == 0; break;
                    case 1: take = raw != 0; break;
                    case 2: take = x < 0; break;
                    case 3: take = x >= 0; break;
                    case 4: take = x > 0; break;
                    case 5: take = x <= 0; break;
                }
                f.pc = take ? (uint32_t)((int32_t)pc0 + off) : pc0 + 2;
                break;
            }
            case 0x44: case 0x45: case 0x46: case 0x47: case 0x48: case 0x49: case 0x4a: { /* aget* */
                uint32_t a = u0 >> 8, b = cu[pc0 + 1] & 0xff, c = cu[pc0 + 1] >> 8;
                uint64_t v = 0;
                char et = 0;
                if (arrayGet(env, OBJ(b), (int32_t)I32(c), &et, &v) != 0) {
                    if (handlePending(&f, env) < 0) goto done;
                    break;
                }
                if (op == 0x45) SETW(a, v);
                else if (op == 0x46) R(a) = v;
                else R(a) = (uint32_t)v;
                NEXT(2);
                break;
            }
            case 0x4b: case 0x4c: case 0x4d: case 0x4e: case 0x4f: case 0x50: case 0x51: { /* aput* */
                uint32_t a = u0 >> 8, b = cu[pc0 + 1] & 0xff, c = cu[pc0 + 1] >> 8;
                uint64_t v;
                if (op == 0x4c) v = wideGet(f.r, a);
                else v = R(a);
                if (arrayPut(env, OBJ(b), (int32_t)I32(c), v) != 0) {
                    if (handlePending(&f, env) < 0) goto done;
                    break;
                }
                NEXT(2);
                break;
            }
            case 0x52: case 0x53: case 0x54: case 0x55: case 0x56: case 0x57: case 0x58: { /* iget* */
                uint32_t a = A, b = B;
                uint32_t fidx = cu[pc0 + 1];
                DexField *fd;
                ApakJValue v;
                void *o = OBJ(b);
                if (!o) {
                    throwNew(env, "java/lang/NullPointerException", "");
                    if (handlePending(&f, env) < 0) goto done;
                    break;
                }
                if (fidx >= m->file->nfields) break;
                fd = &m->file->fields[fidx];
                fieldRead(env, o, fd, 0, &v);
                switch (op) {
                    case 0x53: SETW(a, (uint64_t)v.j); break;
                    case 0x54: R(a) = (uint64_t)(uintptr_t)v.l; break;
                    case 0x55: R(a) = v.z ? 1 : 0; break;
                    case 0x56: R(a) = (uint32_t)(int32_t)v.b; break;
                    case 0x57: R(a) = (uint32_t)v.c; break;
                    case 0x58: R(a) = (uint32_t)(int32_t)v.s; break;
                    default: R(a) = (uint32_t)v.i; break;
                }
                NEXT(2);
                break;
            }
            case 0x59: case 0x5a: case 0x5b: case 0x5c: case 0x5d: case 0x5e: case 0x5f: { /* iput* */
                uint32_t a = A, b = B;
                uint32_t fidx = cu[pc0 + 1];
                DexField *fd;
                ApakJValue v;
                void *o = OBJ(b);
                if (!o) {
                    throwNew(env, "java/lang/NullPointerException", "");
                    if (handlePending(&f, env) < 0) goto done;
                    break;
                }
                if (fidx >= m->file->nfields) break;
                fd = &m->file->fields[fidx];
                memset(&v, 0, sizeof v);
                switch (op) {
                    case 0x5a: v.j = (int64_t)wideGet(f.r, a); break;
                    case 0x5b: v.l = OBJ(a); break;
                    case 0x5c: v.z = (uint8_t)R(a); break;
                    case 0x5d: v.b = (int8_t)R(a); break;
                    case 0x5e: v.c = (uint16_t)R(a); break;
                    case 0x5f: v.s = (int16_t)R(a); break;
                    default: v.i = (int32_t)R(a); break;
                }
                fieldWrite(env, o, fd, 0, &v);
                NEXT(2);
                break;
            }
            case 0x60: case 0x61: case 0x62: case 0x63: case 0x64: case 0x65: case 0x66: { /* sget* */
                uint32_t a = u0 >> 8;
                uint32_t fidx = cu[pc0 + 1];
                DexField *fd;
                ApakJValue v;
                if (fidx >= m->file->nfields) break;
                fd = &m->file->fields[fidx];
                if (!fd->owner) fd->owner = findFieldOwner(findClassModel(fd->cls), fd->name, fd->type);
                ensureInit(env, fd->owner);
                if (excCheck(env)) {
                    int h = handlePending(&f, env);
                    if (h < 0) goto done;
                    continue;
                }
                fieldRead(env, NULL, fd, 1, &v);
                switch (op) {
                    case 0x61: SETW(a, (uint64_t)v.j); break;
                    case 0x62: R(a) = (uint64_t)(uintptr_t)v.l; break;
                    case 0x63: R(a) = v.z ? 1 : 0; break;
                    case 0x64: R(a) = (uint32_t)(int32_t)v.b; break;
                    case 0x65: R(a) = (uint32_t)v.c; break;
                    case 0x66: R(a) = (uint32_t)(int32_t)v.s; break;
                    default: R(a) = (uint32_t)v.i; break;
                }
                NEXT(2);
                break;
            }
            case 0x67: case 0x68: case 0x69: case 0x6a: case 0x6b: case 0x6c: case 0x6d: { /* sput* */
                uint32_t a = u0 >> 8;
                uint32_t fidx = cu[pc0 + 1];
                DexField *fd;
                ApakJValue v;
                if (fidx >= m->file->nfields) break;
                fd = &m->file->fields[fidx];
                if (!fd->owner) fd->owner = findFieldOwner(findClassModel(fd->cls), fd->name, fd->type);
                ensureInit(env, fd->owner);
                if (excCheck(env)) {
                    int h = handlePending(&f, env);
                    if (h < 0) goto done;
                    continue;
                }
                memset(&v, 0, sizeof v);
                switch (op) {
                    case 0x68: v.j = (int64_t)wideGet(f.r, a); break;
                    case 0x69: v.l = OBJ(a); break;
                    case 0x6a: v.z = (uint8_t)R(a); break;
                    case 0x6b: v.b = (int8_t)R(a); break;
                    case 0x6c: v.c = (uint16_t)R(a); break;
                    case 0x6d: v.s = (int16_t)R(a); break;
                    default: v.i = (int32_t)R(a); break;
                }
                fieldWrite(env, NULL, fd, 1, &v);
                NEXT(2);
                break;
            }
            case 0x6e: case 0x6f: case 0x70: case 0x71: case 0x72: { /* invoke-* 35c */
                int kind = (op == 0x6e || op == 0x72) ? 0 : (op == 0x6f ? 1 : (op == 0x70 ? 1 : 2));
                /* 35c: A (argument word count) is the high nibble, G (fifth
                 * register) the low nibble of the second byte. */
                int count = (int)((u0 >> 12) & 0xf);
                uint16_t regs[8];
                uint32_t midx = cu[pc0 + 1];
                if (count > 5) {
                    throwNew(env, "java/lang/VerifyError", "invoke 35c count");
                    if (handlePending(&f, env) < 0) goto done;
                    continue;
                }
                uint32_t w = cu[pc0 + 2];
                regs[0] = w & 0xf;
                regs[1] = (w >> 4) & 0xf;
                regs[2] = (w >> 8) & 0xf;
                regs[3] = (w >> 12) & 0xf;
                regs[4] = (u0 >> 8) & 0xf;
                if (invokeDex(&f, env, kind, midx, regs, count) != 0) {
                    int h = handlePending(&f, env);
                    if (h < 0) goto done;
                    if (h > 0) continue;
                    throwNew(env, "java/lang/VerifyError", "invoke failed without an exception");
                    goto done;
                }
                {
                    int h = handlePending(&f, env);
                    if (h < 0) goto done;
                    if (h > 0) continue;
                }
                NEXT(3);
                break;
            }
            case 0x74: case 0x75: case 0x76: case 0x77: case 0x78: { /* invoke-* 3rc */
                int kind = (op == 0x74 || op == 0x78) ? 0 : (op == 0x75 ? 1 : (op == 0x76 ? 1 : 2));
                int count = (int)(u0 >> 8);
                uint16_t first = cu[pc0 + 1];
                uint32_t midx = cu[pc0 + 2];
                uint16_t regs[256];
                int i2;
                if ((uint32_t)(first + count) > m->registers) goto bad_register;
                for (i2 = 0; i2 < count; i2++) regs[i2] = (uint16_t)(first + i2);
                if (invokeDex(&f, env, kind, midx, regs, count) != 0) {
                    int h = handlePending(&f, env);
                    if (h < 0) goto done;
                    if (h > 0) continue;
                    throwNew(env, "java/lang/VerifyError", "invoke failed without an exception");
                    goto done;
                }
                {
                    int h = handlePending(&f, env);
                    if (h < 0) goto done;
                    if (h > 0) continue;
                }
                NEXT(3);
                break;
            }
            case 0x7b: case 0x7c: { /* neg-int, not-int */
                int32_t x = (int32_t)I32(B);
                R(A) = (uint32_t)(int32_t)(op == 0x7b ? -x : ~x);
                NEXT(1);
                break;
            }
            case 0x7d: case 0x7e: { /* neg-long, not-long */
                int64_t x = (int64_t)WIDE(B);
                SETW(A, op == 0x7d ? -x : ~x);
                NEXT(1);
                break;
            }
            case 0x7f: R(A) = f32bits(-f32((uint32_t)R(B))); NEXT(1); break;
            case 0x80: SETW(A, f64bits(-f64(WIDE(B)))); NEXT(1); break;
            case 0x81: SETW(A, (int64_t)(int32_t)I32(B)); NEXT(1); break;
            case 0x82: R(A) = f32bits((float)(int32_t)I32(B)); NEXT(1); break;
            case 0x83: SETW(A, f64bits((double)(int32_t)I32(B))); NEXT(1); break;
            case 0x84: R(A) = (uint32_t)(int32_t)(int8_t)I32(B); NEXT(1); break;
            case 0x85: R(A) = f32bits((float)(int64_t)WIDE(B)); NEXT(1); break;
            case 0x86: SETW(A, f64bits((double)(int64_t)WIDE(B))); NEXT(1); break;
            case 0x87:
                R(A) = (uint32_t)floatToInt(f32((uint32_t)R(B)));
                NEXT(1);
                break;
            case 0x88:
                SETW(A, (uint64_t)floatToLong(f32((uint32_t)R(B))));
                NEXT(1);
                break;
            case 0x89: R(A) = f32bits((float)f64(WIDE(B))); NEXT(1); break;
            case 0x8a:
                R(A) = (uint32_t)floatToInt(f64(WIDE(B)));
                NEXT(1);
                break;
            case 0x8b:
                SETW(A, (uint64_t)floatToLong(f64(WIDE(B))));
                NEXT(1);
                break;
            case 0x8c: SETW(A, f64bits((double)f32((uint32_t)R(B)))); NEXT(1); break;
            case 0x8d: R(A) = (uint32_t)(int32_t)(int8_t)R(B); NEXT(1); break;
            case 0x8e: R(A) = (uint32_t)(uint16_t)R(B); NEXT(1); break;
            case 0x8f: R(A) = (uint32_t)(int32_t)(int16_t)R(B); NEXT(1); break;
            case 0x90: case 0x91: case 0x92: case 0x93: case 0x94: case 0x95: case 0x96: case 0x97: case 0x98:
            case 0x99: case 0x9a: { /* int binop */
                uint32_t a = u0 >> 8, b = cu[pc0 + 1] & 0xff, c = cu[pc0 + 1] >> 8;
                int32_t x = (int32_t)I32(b), y = (int32_t)I32(c);
                switch (op) {
                    case 0x90: R(a) = (uint32_t)(x + y); break;
                    case 0x91: R(a) = (uint32_t)(x - y); break;
                    case 0x92: R(a) = (uint32_t)(x * y); break;
                    case 0x93:
                        if (y == 0) {
                            throwNew(env, "java/lang/ArithmeticException", "/ by zero");
                            if (handlePending(&f, env) < 0) goto done;
                            continue; /* pc is the handler now */
                        }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0x80000000u : (uint32_t)(x / y);
                        break;
                    case 0x94:
                        if (y == 0) {
                            throwNew(env, "java/lang/ArithmeticException", "% by zero");
                            if (handlePending(&f, env) < 0) goto done;
                            continue;
                        }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0 : (uint32_t)(x % y);
                        break;
                    case 0x95: R(a) = (uint32_t)(x & y); break;
                    case 0x96: R(a) = (uint32_t)(x | y); break;
                    case 0x97: R(a) = (uint32_t)(x ^ y); break;
                    case 0x98: R(a) = (uint32_t)(x << (y & 31)); break;
                    case 0x99: R(a) = (uint32_t)(x >> (y & 31)); break;
                    case 0x9a: R(a) = (uint32_t)x >> (y & 31); break;
                }
                NEXT(2);
                break;
            }
            case 0x9b: case 0x9c: case 0x9d: case 0x9e: case 0x9f: case 0xa0: case 0xa1: case 0xa2: case 0xa3:
            case 0xa4: case 0xa5: { /* long binop */
                uint32_t a = u0 >> 8, b = cu[pc0 + 1] & 0xff, c = cu[pc0 + 1] >> 8;
                int64_t x = (int64_t)wideGet(f.r, b), y = (int64_t)wideGet(f.r, c);
                switch (op) {
                    case 0x9b: SETW(a, (uint64_t)(x + y)); break;
                    case 0x9c: SETW(a, (uint64_t)(x - y)); break;
                    case 0x9d: SETW(a, (uint64_t)(x * y)); break;
                    case 0x9e:
                        if (y == 0) {
                            throwNew(env, "java/lang/ArithmeticException", "/ by zero");
                            if (handlePending(&f, env) < 0) goto done;
                            continue;
                        }
                        SETW(a, (x == (int64_t)0x8000000000000000ULL && y == -1) ? (uint64_t)x
                                                                                   : (uint64_t)(x / y));
                        break;
                    case 0x9f:
                        if (y == 0) {
                            throwNew(env, "java/lang/ArithmeticException", "% by zero");
                            if (handlePending(&f, env) < 0) goto done;
                            continue;
                        }
                        SETW(a, (x == (int64_t)0x8000000000000000ULL && y == -1) ? 0 : (uint64_t)(x % y));
                        break;
                    case 0xa0: SETW(a, (uint64_t)(x & y)); break;
                    case 0xa1: SETW(a, (uint64_t)(x | y)); break;
                    case 0xa2: SETW(a, (uint64_t)(x ^ y)); break;
                    case 0xa3: SETW(a, (uint64_t)(x << (y & 63))); break;
                    case 0xa4: SETW(a, (uint64_t)(x >> (y & 63))); break;
                    case 0xa5: SETW(a, ((uint64_t)x) >> (y & 63)); break;
                }
                NEXT(2);
                break;
            }
            case 0xa6: case 0xa7: case 0xa8: case 0xa9: case 0xaa: { /* float binop */
                uint32_t a = u0 >> 8, b = cu[pc0 + 1] & 0xff, c = cu[pc0 + 1] >> 8;
                float x = f32((uint32_t)R(b)), y = f32((uint32_t)R(c));
                switch (op) {
                    case 0xa6: R(a) = f32bits(x + y); break;
                    case 0xa7: R(a) = f32bits(x - y); break;
                    case 0xa8: R(a) = f32bits(x * y); break;
                    case 0xa9: R(a) = f32bits(x / y); break;
                    default: R(a) = f32bits(fmodf(x, y)); break;
                }
                NEXT(2);
                break;
            }
            case 0xab: case 0xac: case 0xad: case 0xae: case 0xaf: { /* double binop */
                uint32_t a = u0 >> 8, b = cu[pc0 + 1] & 0xff, c = cu[pc0 + 1] >> 8;
                double x = f64(wideGet(f.r, b)), y = f64(wideGet(f.r, c));
                switch (op) {
                    case 0xab: SETW(a, f64bits(x + y)); break;
                    case 0xac: SETW(a, f64bits(x - y)); break;
                    case 0xad: SETW(a, f64bits(x * y)); break;
                    case 0xae: SETW(a, f64bits(x / y)); break;
                    default: SETW(a, f64bits(fmod(x, y))); break;
                }
                NEXT(2);
                break;
            }
            case 0xb0: case 0xb1: case 0xb2: case 0xb3: case 0xb4: case 0xb5: case 0xb6: case 0xb7: case 0xb8:
            case 0xb9: case 0xba: { /* int /2addr */
                int32_t x = (int32_t)I32(A), y = (int32_t)I32(B);
                switch (op) {
                    case 0xb0: R(A) = (uint32_t)(x + y); break;
                    case 0xb1: R(A) = (uint32_t)(x - y); break;
                    case 0xb2: R(A) = (uint32_t)(x * y); break;
                    case 0xb3:
                        if (y == 0) { throwNew(env, "java/lang/ArithmeticException", "/ by zero"); if (handlePending(&f, env) < 0) goto done; continue; }
                        R(A) = (x == (int32_t)0x80000000u && y == -1) ? 0x80000000u : (uint32_t)(x / y);
                        break;
                    case 0xb4:
                        if (y == 0) { throwNew(env, "java/lang/ArithmeticException", "% by zero"); if (handlePending(&f, env) < 0) goto done; continue; }
                        R(A) = (x == (int32_t)0x80000000u && y == -1) ? 0 : (uint32_t)(x % y);
                        break;
                    case 0xb5: R(A) = (uint32_t)(x & y); break;
                    case 0xb6: R(A) = (uint32_t)(x | y); break;
                    case 0xb7: R(A) = (uint32_t)(x ^ y); break;
                    case 0xb8: R(A) = (uint32_t)(x << (y & 31)); break;
                    case 0xb9: R(A) = (uint32_t)(x >> (y & 31)); break;
                    case 0xba: R(A) = (uint32_t)x >> (y & 31); break;
                }
                NEXT(1);
                break;
            }
            case 0xbb: case 0xbc: case 0xbd: case 0xbe: case 0xbf: case 0xc0: case 0xc1: case 0xc2: case 0xc3:
            case 0xc4: case 0xc5: { /* long /2addr */
                int64_t x = (int64_t)WIDE(A), y = (int64_t)WIDE(B);
                switch (op) {
                    case 0xbb: SETW(A, (uint64_t)(x + y)); break;
                    case 0xbc: SETW(A, (uint64_t)(x - y)); break;
                    case 0xbd: SETW(A, (uint64_t)(x * y)); break;
                    case 0xbe:
                        if (y == 0) { throwNew(env, "java/lang/ArithmeticException", "/ by zero"); if (handlePending(&f, env) < 0) goto done; continue; }
                        SETW(A, (x == (int64_t)0x8000000000000000ULL && y == -1) ? (uint64_t)x : (uint64_t)(x / y));
                        break;
                    case 0xbf:
                        if (y == 0) { throwNew(env, "java/lang/ArithmeticException", "% by zero"); if (handlePending(&f, env) < 0) goto done; continue; }
                        SETW(A, (x == (int64_t)0x8000000000000000ULL && y == -1) ? 0 : (uint64_t)(x % y));
                        break;
                    case 0xc0: SETW(A, (uint64_t)(x & y)); break;
                    case 0xc1: SETW(A, (uint64_t)(x | y)); break;
                    case 0xc2: SETW(A, (uint64_t)(x ^ y)); break;
                    case 0xc3: SETW(A, (uint64_t)(x << (y & 63))); break;
                    case 0xc4: SETW(A, (uint64_t)(x >> (y & 63))); break;
                    case 0xc5: SETW(A, ((uint64_t)x) >> (y & 63)); break;
                }
                NEXT(1);
                break;
            }
            case 0xc6: case 0xc7: case 0xc8: case 0xc9: case 0xca: { /* float /2addr */
                float x = f32((uint32_t)R(A)), y = f32((uint32_t)R(B));
                switch (op) {
                    case 0xc6: R(A) = f32bits(x + y); break;
                    case 0xc7: R(A) = f32bits(x - y); break;
                    case 0xc8: R(A) = f32bits(x * y); break;
                    case 0xc9: R(A) = f32bits(x / y); break;
                    default: R(A) = f32bits(fmodf(x, y)); break;
                }
                NEXT(1);
                break;
            }
            case 0xcb: case 0xcc: case 0xcd: case 0xce: case 0xcf: { /* double /2addr */
                double x = f64(WIDE(A)), y = f64(WIDE(B));
                switch (op) {
                    case 0xcb: SETW(A, f64bits(x + y)); break;
                    case 0xcc: SETW(A, f64bits(x - y)); break;
                    case 0xcd: SETW(A, f64bits(x * y)); break;
                    case 0xce: SETW(A, f64bits(x / y)); break;
                    default: SETW(A, f64bits(fmod(x, y))); break;
                }
                NEXT(1);
                break;
            }
            case 0xd0: case 0xd1: case 0xd2: case 0xd3: case 0xd4: case 0xd5: case 0xd6: case 0xd7: { /* lit16 */
                uint32_t a = A, b = B;
                int32_t x = (int32_t)I32(b), y = (int16_t)cu[pc0 + 1];
                switch (op) {
                    case 0xd0: R(a) = (uint32_t)(x + y); break;
                    case 0xd1: R(a) = (uint32_t)(y - x); break;
                    case 0xd2: R(a) = (uint32_t)(x * y); break;
                    case 0xd3:
                        if (y == 0) { throwNew(env, "java/lang/ArithmeticException", "/ by zero"); if (handlePending(&f, env) < 0) goto done; continue; }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0x80000000u : (uint32_t)(x / y);
                        break;
                    case 0xd4:
                        if (y == 0) { throwNew(env, "java/lang/ArithmeticException", "% by zero"); if (handlePending(&f, env) < 0) goto done; continue; }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0 : (uint32_t)(x % y);
                        break;
                    case 0xd5: R(a) = (uint32_t)(x & y); break;
                    case 0xd6: R(a) = (uint32_t)(x | y); break;
                    default: R(a) = (uint32_t)(x ^ y); break;
                }
                NEXT(2);
                break;
            }
            case 0xd8: case 0xd9: case 0xda: case 0xdb: case 0xdc: case 0xdd: case 0xde: case 0xdf: case 0xe0:
            case 0xe1: case 0xe2: { /* lit8 */
                uint32_t a = A;
                int32_t x = (int32_t)I32(B), y = (int8_t)(cu[pc0 + 1] & 0xff);
                switch (op) {
                    case 0xd8: R(a) = (uint32_t)(x + y); break;
                    case 0xd9: R(a) = (uint32_t)(y - x); break;
                    case 0xda: R(a) = (uint32_t)(x * y); break;
                    case 0xdb:
                        if (y == 0) { throwNew(env, "java/lang/ArithmeticException", "/ by zero"); if (handlePending(&f, env) < 0) goto done; continue; }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0x80000000u : (uint32_t)(x / y);
                        break;
                    case 0xdc:
                        if (y == 0) { throwNew(env, "java/lang/ArithmeticException", "% by zero"); if (handlePending(&f, env) < 0) goto done; continue; }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0 : (uint32_t)(x % y);
                        break;
                    case 0xdd: R(a) = (uint32_t)(x & y); break;
                    case 0xde: R(a) = (uint32_t)(x | y); break;
                    case 0xdf: R(a) = (uint32_t)(x ^ y); break;
                    case 0xe0: R(a) = (uint32_t)(x << (y & 31)); break;
                    case 0xe1: R(a) = (uint32_t)(x >> (y & 31)); break;
                    case 0xe2: R(a) = (uint32_t)x >> (y & 31); break;
                }
                NEXT(2);
                break;
            }
            default:
                fprintf(stderr,
                        DEX_TAG "%s.%s%s: opcode 0x%02x at %u is not implemented (invoke-custom, MethodHandle and "
                                "DEX loaded at run time are not executed)\n",
                        m->owner ? m->owner->name : "?", m->name, m->sig, op, pc0);
                throwNew(env, "java/lang/UnsupportedOperationException", "Dalvik opcode");
                if (handlePending(&f, env) < 0) {
                    rc = -1;
                    goto done;
                }
                continue;
        }
    }
    fprintf(stderr, DEX_TAG "%s.%s%s ran off the end of its code\n", m->owner ? m->owner->name : "?", m->name, m->sig);
    throwNew(env, "java/lang/VerifyError", "ran off the end");
    rc = -1;
    goto done;
bad_register:
    throwNew(env, "java/lang/VerifyError", "register operand outside the method");
    rc = -1;
done:
    if (lf) localFramePop(env, (!excCheck(env) && m->ret == 'L') ? out->l : NULL);
    free(r);
    g_depth--;
    return rc;
}

/* ── binding ─────────────────────────────────────────────────────────── */

static void dexTrampoline(ApakJCall *c) {
    DexMethod *m = (DexMethod *)apak_jniVmData(c->method);
    void *env = c->env;
    ApakJValue out;
    if (!m) return;
    memset(&out, 0, sizeof out);
    localFramePush(env);
    if (execMethod(env, m, c->self, c->args, &out) == 0) {
        if (m->ret == 'L' && out.l) {
            c->ret.l = localFramePop(env, out.l);
        } else {
            localFramePop(env, NULL);
            c->ret = out;
        }
    } else {
        localFramePop(env, NULL);
    }
}

void apak_dexvmBind(void) {
    int i, k;
    if (!g_nclasses) return;
    for (i = 0; i < g_nclasses; i++) {
        DexClass *c = g_classList[i];
        c->jclass = apak_jniVmDeclareClass(c->name, c->superName);
    }
    for (i = 0; i < g_nclasses; i++) {
        DexClass *c = g_classList[i];
        if (!c->jclass) continue;
        for (k = 0; k < c->nfields; k++) {
            DexField *fd = c->fields[k];
            apak_jniVmDeclareField(c->jclass, fd->name, fd->type, fd->isStatic, fd->access);
        }
        staticValuesApply(c);
    }
    for (i = 0; i < g_nclasses; i++) {
        DexClass *c = g_classList[i];
        if (!c->jclass) continue;
        for (k = 0; k < c->nmethods; k++) {
            DexMethod *m = c->methods[k];
            ApakJImpl impl = (m->code && !m->isNative && !m->isAbstract) ? dexTrampoline : NULL;
            apak_jniVmDeclareMethod(c->jclass, m->name, m->sig, m->isStatic, m->access, impl, m);
        }
    }
    fprintf(stderr, DEX_TAG "bound %d class%s (%zu with bytecode) to the Java environment\n", g_nclasses,
            g_nclasses == 1 ? "" : "es", g_codeMethods);
}

/* ── activity entry points ───────────────────────────────────────────── */

static void normalizeName(const char *in, char *out, size_t cap) {
    size_t n = 0;
    if (!in) in = "";
    while (*in == '.' || *in == '/') in++;
    while (*in && n + 1 < cap) {
        out[n++] = *in == '.' ? '/' : *in;
        in++;
    }
    out[n] = '\0';
}

static void reportPending(void *env, const char *where) {
    if (!excCheck(env)) return;
    apak_jniExceptionReport(env, where);
}

static int callActivityMethod(void *env, const char *clsName, const char *name, const char *sig) {
    DexClass *c = findClassModel(clsName);
    void *cls, *mid;
    if (!c || !findMethodOwner(c, name, sig)) return 0;
    cls = jcFind(env, clsName);
    if (!cls) return 0;
    mid = jniMethod(env, cls, name, sig, 0);
    if (!mid) return 0;
    {
        ApakJValue r, a;
        memset(&a, 0, sizeof a);
        callJava(env, 0, apak_jniActivity(), cls, mid, 'V', &a, &r);
    }
    if (excCheck(env)) {
        reportPending(env, "a Java activity");
        return -1;
    }
    return 0;
}

int apak_dexvmCanRun(const char *activity) {
    char name[512];
    DexClass *c;
    if (!g_nclasses || !activity) return 0;
    normalizeName(activity, name, sizeof name);
    c = findClassModel(name);
    if (!c) return 0;
    if (findMethodOwner(c, "<init>", "()V")) return 1;
    if (findMethodOwner(c, "onCreate", "(Landroid/os/Bundle;)V")) return 1;
    return 0;
}

int apak_dexvmHasMethod(const char *className, const char *name, const char *sig) {
    char norm[512];
    DexClass *c;
    if (!className || !name || !sig) return 0;
    normalizeName(className, norm, sizeof norm);
    c = findClassModel(norm);
    return c && findMethodOwner(c, name, sig) != NULL;
}

int apak_dexvmStartActivity(void) {
    void *env = apak_jniMainEnv();
    const ApakJniConfig *cfg = apak_jniConfig();
    char name[512];
    DexClass *c;
    ApakJObject *act;
    if (!env || !cfg) return -1;
    normalizeName(cfg->activityClass, name, sizeof name);
    c = findClassModel(name);
    if (!c) return -1;
    act = apak_jniActivity();
    if (!act) return -1;
    {
        int failed = 0;
        if (findMethodOwner(c, "<init>", "()V")) {
            void *cls = jcFind(env, name);
            void *mid = cls ? jniMethod(env, cls, "<init>", "()V", 0) : NULL;
            if (mid) {
                ApakJValue r;
                callJava(env, 1, act, cls, mid, 'V', NULL, &r);
                if (excCheck(env)) {
                    reportPending(env, "a Java activity's constructor");
                    failed = 1;
                }
            }
        }
        if (failed) return -1; /* no object to run onCreate on */
        if (callActivityMethod(env, name, "onCreate", "(Landroid/os/Bundle;)V") != 0) failed = 1;
        return failed ? -1 : 0;
    }
}

void apak_dexvmActivityEvent(int event) {
    const char *name = NULL, *sig = "()V";
    void *env = apak_jniMainEnv();
    const ApakJniConfig *cfg = apak_jniConfig();
    char clsName[512];
    if (!env || !cfg || !g_nclasses) return;
    normalizeName(cfg->activityClass, clsName, sizeof clsName);
    switch (event) {
        case APAK_DEX_LIFECYCLE_CREATE: name = "onCreate"; sig = "(Landroid/os/Bundle;)V"; break;
        case APAK_DEX_LIFECYCLE_START: name = "onStart"; break;
        case APAK_DEX_LIFECYCLE_RESUME: name = "onResume"; break;
        case APAK_DEX_LIFECYCLE_PAUSE: name = "onPause"; break;
        case APAK_DEX_LIFECYCLE_STOP: name = "onStop"; break;
        case APAK_DEX_LIFECYCLE_DESTROY: name = "onDestroy"; break;
        default: return;
    }
    callActivityMethod(env, clsName, name, sig);
}

void apak_dexvmReport(void) {
    if (!g_nclasses) return;
    fprintf(stderr, DEX_TAG "ran %zu interpreted call%s, %zu bytecode op%s; %zu class%s, %zu method%s with code\n",
            g_execCalls, g_execCalls == 1 ? "" : "s", g_execOps, g_execOps == 1 ? "" : "s", (size_t)g_nclasses,
            g_nclasses == 1 ? "" : "es", g_codeMethods, g_codeMethods == 1 ? "" : "s");
}

size_t apak_dexvmClassCount(void) { return (size_t)g_nclasses; }
size_t apak_dexvmCodeCount(void) { return g_codeMethods; }

int apak_dexvmLoad(const char *apkPath) {
    ApakZip *z;
    char err[256];
    size_t total = 0;
    int i;
    if (!apkPath || !*apkPath) return 0;
    if (g_nclasses) return 1;
    g_classBuckets = (DexClass **)calloc(CLASS_BUCKETS, sizeof *g_classBuckets);
    if (!g_classBuckets) return 0;
    err[0] = '\0';
    z = apak_zipOpen(apkPath, err, sizeof err);
    if (!z) {
        fprintf(stderr, DEX_TAG "no DEX: %s\n", err[0] ? err : "the APK is unreadable");
        return 0;
    }
    for (i = 1; i <= DEX_MAX_FILES; i++) {
        char entryName[32];
        const ApakZipEntry *e;
        uint8_t *data;
        size_t len = 0;
        DexFile *f;
        if (i == 1) snprintf(entryName, sizeof entryName, "classes.dex");
        else snprintf(entryName, sizeof entryName, "classes%d.dex", i);
        e = apak_zipFind(z, entryName);
        if (!e) break;
        if (total + e->size > DEX_MAX_TOTAL) {
            fprintf(stderr, DEX_TAG "%s would put the DEX over %u MB\n", entryName, DEX_MAX_TOTAL >> 20);
            break;
        }
        data = (uint8_t *)apak_zipReadAll(z, e, DEX_MAX_FILE, &len, err, sizeof err);
        if (!data) {
            fprintf(stderr, DEX_TAG "%s: %s\n", entryName, err[0] ? err : "unreadable");
            continue;
        }
        f = (DexFile *)calloc(1, sizeof *f);
        if (!f) {
            free(data);
            continue;
        }
        if (parseDex(f, data, len) != 0) {
            fprintf(stderr, DEX_TAG "%s is not a DEX this runtime can read\n", entryName);
            free(f->strings);
            free(f->types);
            free(f->protos);
            free(f->fields);
            free(f->methods);
            free(f);
            free(data);
            continue;
        }
        {
            DexFile **grown = (DexFile **)realloc(g_files, ((size_t)g_nfiles + 1) * sizeof *grown);
            if (!grown) {
                free(f);
                free(data);
                break;
            }
            g_files = grown;
            g_files[g_nfiles++] = f;
        }
        total += len;
    }
    apak_zipClose(z);
    if (!g_nclasses) {
        fprintf(stderr, DEX_TAG "the APK carries no classes.dex\n");
        return 0;
    }
    fprintf(stderr, DEX_TAG "%d class%s, %zu method%s with bytecode, from %d DEX file%s\n", g_nclasses,
            g_nclasses == 1 ? "" : "es", g_codeMethods, g_codeMethods == 1 ? "" : "s", g_nfiles,
            g_nfiles == 1 ? "" : "s");
    return 1;
}

void apak_dexvmFree(void) {
    int i, k;
    for (i = 0; i < g_nclasses; i++) {
        DexClass *c = g_classList[i];
        free(c->name);
        free(c->superName);
        free(c->methods);
        free(c->fields);
        free(c->staticFields);
        free(c);
    }
    free(g_classList);
    g_classList = NULL;
    g_nclasses = 0;
    for (i = 0; i < g_nfiles; i++) {
        DexFile *f = g_files[i];
        for (k = 0; k < (int)f->nprotos; k++) free((void *)f->protos[k].sig);
        free(f->strings);
        free(f->types);
        free(f->protos);
        free(f->fields);
        free(f->methods);
        free(f->data);
        free(f);
    }
    free(g_files);
    g_files = NULL;
    g_nfiles = 0;
    free(g_classBuckets);
    g_classBuckets = NULL;
    for (i = 0; i < 1024; i++) {
        NameEnt *e = g_nameBuckets[i];
        while (e) {
            NameEnt *next = e->next;
            free(e->s);
            free(e);
            e = next;
        }
        g_nameBuckets[i] = NULL;
    }
}
