/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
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
 * String concatenation is executed: D8 compiles every `a + b` in Java 8 code
 * into invoke-custom through java.lang.invoke.StringConcatFactory, so the
 * call_site_ids and method_handles tables are read and the recipe (or
 * makeConcat) is built here rather than refused — a startup that builds a
 * message or a log tag no longer aborts. Not executed, and logged by name the
 * first time an app reaches for it: a lambda's LambdaMetafactory call site (it
 * needs a MethodHandle, so the call site throws UnsupportedOperationException
 * from the app's own method and its try/catch decides), invoke-polymorphic
 * (MethodHandle), and a DEX the app loads at run time
 * (InMemoryDexClassLoader) — those classes remain phantoms.
 */
#define _GNU_SOURCE
#include <math.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#if !defined(_WIN32)
#include <sys/mman.h>
#endif

#include "apkzip.h"
#include "dexvm.h"
#include <pthread.h>
#include "jni.h"

#define DEX_TAG "[androidrt][dexvm] "
#define DEX_MAX_FILE  (48u << 20)
#define DEX_MAX_TOTAL (96u << 20)
#define DEX_MAX_FILES 32
#define DEX_MAX_DEPTH 8192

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
    void *jitCode;          /* native code of the baseline JIT, NULL if interpreted */
    uint32_t jitSize;
    int jitState;           /* 0 not tried, 1 compiled, -1 stays interpreted  */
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
    uint32_t callSitesOff;   /* call_site_ids table (map_list): invoke-custom  */
    uint32_t nCallSites;
    uint32_t methodHandlesOff; /* method_handles table: const-method-handle     */
    uint32_t nMethodHandles;
};

struct DexClass {
    char *name;
    char *superName;        /* NULL for java/lang/Object                      */
    const char **ifaces;    /* names from the class_def's interfaces         */
    int nifaces;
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
    void *initOwner;        /* pthread_t of the thread running <clinit>       */
    int inApk;
    int bootOwned;          /* an Android/Java boot class the runtime already implements */
    uint32_t access;        /* class_def access_flags                        */
    uint32_t classDefOff;   /* offset of its class_def_item in file->data    */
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
/* Per-thread: a game's render thread and the runner's frame pump both enter
 * the interpreter, and the recursion guard must not be shared between them. */
static __thread int g_depth;
/* The name of the method running at each depth, for the overflow report. */
static __thread const struct DexMethod *g_stackName[DEX_MAX_DEPTH];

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

/* The id sections past class_defs are reachable only through the map_list:
 * call_site_ids (invoke-custom) and method_handles (const-method-handle)
 * have no header field, so a DEX compiled with D8 cannot be read without
 * them. */
static void parseMapTables(DexFile *f) {
    const uint8_t *h = f->data;
    uint32_t mapOff, n, i;
    if (!h || f->len < 0x70) return;
    mapOff = rd32(h + 0x34);
    if (!mapOff || (uint64_t)mapOff + 4 > f->len) return;
    n = rd32(h + mapOff);
    if ((uint64_t)4 + 12ull * n > f->len - mapOff) return;
    for (i = 0; i < n; i++) {
        const uint8_t *it = h + mapOff + 4 + 12u * i;
        uint16_t type = rd16(it);
        uint32_t size = rd32(it + 4), off = rd32(it + 8);
        if (type == 0x0007 && size && off && (uint64_t)off + 4ull * size <= f->len) {
            f->callSitesOff = off;
            f->nCallSites = size;
        } else if (type == 0x0008 && size && off && (uint64_t)off + 8ull * size <= f->len) {
            f->methodHandlesOff = off;
            f->nMethodHandles = size;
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
        c->access = rd32(p + 4);
        c->classDefOff = classOff + 32u * i;
        {
            /* A class's class_def lists the interfaces it implements after
             * its superclass; a check-cast to one of them must succeed,
             * which asked androidx's Activity to be a LifecycleOwner. */
            uint32_t ifOff = rd32(p + 12);
            if (ifOff && ifOff < len) {
                const uint8_t *ip = h + ifOff;
                uint32_t n = rd32(ip);
                if (n < 256 && (size_t)ifOff + 4 + 2u * n <= len) {
                    c->ifaces = (const char **)calloc(n, sizeof *c->ifaces);
                    if (c->ifaces) {
                        uint32_t k;
                        for (k = 0; k < n; k++)
                            c->ifaces[k] = classNameOf(dexType(f, rd16(ip + 4 + 2u * k)));
                        c->nifaces = (int)n;
                        if (getenv("ANDROIDRT_REG_DEBUG"))
                            fprintf(stderr, "IF %s %u\n", name, (unsigned)n);
                    }
                }
            }
        }
        c->file = f;
        c->staticValuesOff = rd32(p + 28);
        if (rd32(p + 24)) classDataParse(f, c, rd32(p + 24));
    }
    parseMapTables(f);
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
/* DEX encoded_value sign-extends signed integral values that use fewer bytes
 * than their type. -100 is one byte 0x9c, not the positive number 156. */
static uint64_t encodedSignExtend(uint64_t raw, int nbytes) {
    int bits;
    if (nbytes <= 0) return raw;
    bits = nbytes * 8;
    if (bits < 64 && (raw & (1ull << (bits - 1)))) raw |= (~0ull) << bits;
    return raw;
}
static const uint8_t *readEncoded(const uint8_t *p, const uint8_t *end, ApakJValue *out, char *kind) {
    uint8_t head, type, arg;
    uint64_t raw = 0;
    int i, n = 0;
    memset(out, 0, sizeof *out);
    *kind = 'V';
    if (p >= end) return end;
    head = *p++;
    type = head & 0x1f;
    arg = head >> 5;
    switch (type) {
        case 0x00: /* byte */
            for (i = 0; i <= arg && i < 8 && p < end; i++, n++) raw |= (uint64_t)(*p++) << (8 * i);
            out->i = (int32_t)(int8_t)encodedSignExtend(raw, n);
            *kind = 'I';
            break;
        case 0x02: /* short */
            for (i = 0; i <= arg && i < 8 && p < end; i++, n++) raw |= (uint64_t)(*p++) << (8 * i);
            out->i = (int32_t)(int16_t)encodedSignExtend(raw, n);
            *kind = 'I';
            break;
        case 0x03: /* char */
            for (i = 0; i <= arg && i < 8 && p < end; i++, n++) raw |= (uint64_t)(*p++) << (8 * i);
            out->i = (int32_t)(uint16_t)raw;
            *kind = 'I';
            break;
        case 0x04: /* int */
            for (i = 0; i <= arg && i < 8 && p < end; i++, n++) raw |= (uint64_t)(*p++) << (8 * i);
            out->i = (int32_t)encodedSignExtend(raw, n);
            *kind = 'I';
            break;
        case 0x06: /* long */
            for (i = 0; i <= arg && i < 8 && p < end; i++, n++) raw |= (uint64_t)(*p++) << (8 * i);
            out->j = (int64_t)encodedSignExtend(raw, n);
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
/* The interpreter's own frames keep their references in the enclosing frame
 * rather than releasing them: a bytecode register holds a raw pointer with no
 * local reference of its own, so a value created and stored in one call was
 * being released by the next nested call's PopLocalFrame. */
static void *localFrameKeep(void *env, void *result) { return apak_jniPopFrameKeep(env, result); }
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

/* ── resolution caches ───────────────────────────────────────────────────
 * Every interpreted invoke and field access used to repeat the same walk:
 * find the DEX class, walk its superclass chain for the method owner, look up
 * the class object and ask the JNI table for the method or field id. Those
 * answers never change during one DEX load, so each thread keeps a small
 * direct-mapped cache of them. A generation counter, bumped when the DEX
 * model is freed, invalidates every thread's entries at once. */
static uint32_t g_dexGen = 1;
/* ANDROIDRT_DEX_CACHE=0 turns the resolution caches off, for measuring
 * their effect without rebuilding the runtime. */
static int g_dexCacheOff = -1;
static int dexCacheOff(void) {
    if (g_dexCacheOff < 0) {
        const char *e = getenv("ANDROIDRT_DEX_CACHE");
        g_dexCacheOff = e && strcmp(e, "0") == 0;
    }
    return g_dexCacheOff;
}

#define INV_CACHE_SIZE 256
#define FLD_CACHE_SIZE 256

typedef struct InvCacheEnt {
    const DexMethod *caller;
    uint32_t midx;
    int kind;
    void *keyCls;       /* receiver class (virtual) or NULL (direct/static) */
    void *cls;
    void *mid;
    void *initOwner;    /* DexClass whose <clinit> must run, static calls   */
    uint32_t gen;
} InvCacheEnt;
static __thread InvCacheEnt g_invCache[INV_CACHE_SIZE];

typedef struct FldCacheEnt {
    const DexField *fd;
    int isStatic;
    void *cls;
    void *fid;
    uint32_t gen;
} FldCacheEnt;
static __thread FldCacheEnt g_fldCache[FLD_CACHE_SIZE];

static unsigned invSlot(const DexMethod *caller, uint32_t midx, int kind, void *keyCls) {
    uintptr_t h = (uintptr_t)caller;
    h = (h >> 4) ^ ((uintptr_t)midx * (uintptr_t)2654435761u) ^
        ((uintptr_t)kind * (uintptr_t)0x9e3779b1u) ^ ((uintptr_t)keyCls >> 4);
    return (unsigned)(h ^ (h >> 16)) & (INV_CACHE_SIZE - 1);
}
static InvCacheEnt *invCacheFind(const DexMethod *caller, uint32_t midx, int kind, void *keyCls) {
    InvCacheEnt *e;
    if (dexCacheOff()) return NULL;
    e = &g_invCache[invSlot(caller, midx, kind, keyCls)];
    if (e->gen == g_dexGen && e->caller == caller && e->midx == midx && e->kind == kind && e->keyCls == keyCls)
        return e;
    return NULL;
}
static void invCachePut(const DexMethod *caller, uint32_t midx, int kind, void *keyCls,
                        void *cls, void *mid, void *initOwner) {
    InvCacheEnt *e;
    if (dexCacheOff()) return;
    e = &g_invCache[invSlot(caller, midx, kind, keyCls)];
    e->caller = caller;
    e->midx = midx;
    e->kind = kind;
    e->keyCls = keyCls;
    e->cls = cls;
    e->mid = mid;
    e->initOwner = initOwner;
    e->gen = g_dexGen;
}
static unsigned fldSlot(const DexField *fd, int isStatic) {
    uintptr_t h = ((uintptr_t)fd >> 4) ^ (isStatic ? (uintptr_t)0x9e3779b1u : 0);
    return (unsigned)(h ^ (h >> 16)) & (FLD_CACHE_SIZE - 1);
}
static FldCacheEnt *fldCacheFind(const DexField *fd, int isStatic) {
    FldCacheEnt *e;
    if (dexCacheOff()) return NULL;
    e = &g_fldCache[fldSlot(fd, isStatic)];
    if (e->gen == g_dexGen && e->fd == fd && e->isStatic == isStatic) return e;
    return NULL;
}
static void fldCachePut(const DexField *fd, int isStatic, void *cls, void *fid) {
    FldCacheEnt *e;
    if (dexCacheOff()) return;
    e = &g_fldCache[fldSlot(fd, isStatic)];
    e->fd = fd;
    e->isStatic = isStatic;
    e->cls = cls;
    e->fid = fid;
    e->gen = g_dexGen;
}

/* The interpreter's gateway into JNI: every `Call*Method` and `Get*Field` it
 * makes goes through here or fieldRead below, so both bracket the JNI call with
 * apak_jniInterpEnter/Leave. That is what tells jnienv the asker is interpreted
 * Java code and its object reference belongs in the interpreter's zone (drained
 * at each drawn frame) rather than a native frame (which nobody here owns). */
static int callJavaBody(void *env, int kind, void *obj, void *cls, void *mid, char ret,
                        const ApakJValue *args, ApakJValue *out) {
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

static int callJava(void *env, int kind, void *obj, void *cls, void *mid, char ret, const ApakJValue *args,
                    ApakJValue *out) {
    int rc;
    apak_jniInterpEnter();
    rc = callJavaBody(env, kind, obj, cls, mid, ret, args, out);
    apak_jniInterpLeave();
    return rc;
}

static void fieldReadBody(void *env, void *obj, DexField *fd, int isStatic, ApakJValue *out) {
    const void *const *t = jt(env);
    /* Resolve the field on the declaring class in the DEX field_id, not the
     * object's runtime class: a subclass may shadow a field with the same
     * name (R8 does this with $r8$classId), and the opcode names which one. */
    void *cls, *fid;
    char ty;
    FldCacheEnt *ce = fldCacheFind(fd, isStatic);
    memset(out, 0, sizeof *out);
    if (ce) {
        cls = ce->cls;
        fid = ce->fid;
    } else {
        cls = jcFind(env, fd->cls);
        if (!cls) cls = isStatic ? NULL : jniClassOf(env, obj);
        if (!cls) return;
        fid = jniField(env, cls, fd->name, fd->type, isStatic);
        if (!fid) return;
        fldCachePut(fd, isStatic, cls, fid);
    }
    ty = (fd->type && (fd->type[0] == 'L' || fd->type[0] == '[')) ? 'L' : (fd->type ? fd->type[0] : 'I');
    {
        static int fdbg = -1;
        if (fdbg < 0) fdbg = getenv("ANDROIDPAK_FIELD_DEBUG") != NULL;
        if (fdbg && !isStatic && fd->name && fd->name[0] == '_')
            fprintf(stderr, "[fielddbg] read %s.%s ty=%c obj=%s\n", fd->cls ? fd->cls : "?", fd->name, ty,
                    obj ? apak_jniObjectClassName((ApakJObject *)obj) : "null");
    }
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
    if (getenv("ANDROIDPAK_FIELD_DEBUG") && !isStatic && fd->name && fd->name[0] == '_')
        fprintf(stderr, "[fielddbg]   value=%lld/%d\n", (long long)out->j, out->i);
}

static void fieldRead(void *env, void *obj, DexField *fd, int isStatic, ApakJValue *out) {
    apak_jniInterpEnter();
    fieldReadBody(env, obj, fd, isStatic, out);
    apak_jniInterpLeave();
}

static void fieldWrite(void *env, void *obj, DexField *fd, int isStatic, const ApakJValue *v) {
    const void *const *t = jt(env);
    void *cls, *fid;
    char ty;
    FldCacheEnt *ce = fldCacheFind(fd, isStatic);
    if (ce) {
        cls = ce->cls;
        fid = ce->fid;
    } else {
        cls = jcFind(env, fd->cls);
        if (!cls) cls = isStatic ? NULL : jniClassOf(env, obj);
        if (!cls) return;
        fid = jniField(env, cls, fd->name, fd->type, isStatic);
        if (!fid) return;
        fldCachePut(fd, isStatic, cls, fid);
    }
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
    if (getenv("ANDROIDPAK_FIELD_DEBUG") && !isStatic && fd->name && fd->name[0] == '_')
        fprintf(stderr, "[fielddbg] write %s.%s ty=%c value=%d obj=%s\n", fd->cls ? fd->cls : "?", fd->name, ty,
                v->i, obj ? apak_jniObjectClassName((ApakJObject *)obj) : "null");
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
 * DexField is not the declaring class's own, so it has no owner yet). An
 * interface's static field (Glide's Key.CHARSET reached as CenterCrop.CHARSET)
 * is declared by the interface the class implements, so the superinterfaces
 * are searched after the superclass chain, as the JVM resolves fields. */
static DexClass *findFieldOwnerInIfaces(DexClass *c, const char *name, const char *type, int depth) {
    int i, j;
    if (!c || depth > 16) return NULL;
    for (i = 0; i < c->nifaces; i++) {
        DexClass *ic = findClassModel(c->ifaces[i]);
        DexClass *sub;
        if (!ic || ic == c) continue;
        for (j = 0; j < ic->nfields; j++) {
            DexField *fd = ic->fields[j];
            if (fd->declared && strcmp(fd->name, name) == 0 && strcmp(fd->type, type) == 0) return ic;
        }
        sub = findFieldOwnerInIfaces(ic, name, type, depth + 1);
        if (sub) return sub;
    }
    return NULL;
}
static DexClass *findFieldOwner(DexClass *c, const char *name, const char *type) {
    int depth = 0;
    while (c && depth++ < 64) {
        int i;
        DexClass *ic;
        for (i = 0; i < c->nfields; i++) {
            DexField *fd = c->fields[i];
            if (fd->declared && strcmp(fd->name, name) == 0 && strcmp(fd->type, type) == 0) return c;
        }
        ic = findFieldOwnerInIfaces(c, name, type, 0);
        if (ic) return ic;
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
            /* encoded_type_addr_pair: the type index is uleb128 (a sleb128
             * read turns every index above 63 into a negative one) and the
             * address is the handler's bytecode address in code units. */
            int32_t typeIdx = (int32_t)uleb(&p, end);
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
    if (getenv("ANDROIDRT_DEXVM_LOG_CATCH"))
        fprintf(stderr, "[dexvm][catch] %s.%s %s at %u -> handler %d (%s)\n",
                f->m->cls ? f->m->cls : "?", f->m->name ? f->m->name : "?",
                f->m->sig ? f->m->sig : "?", (unsigned)f->pc, addr,
                ex ? apak_jniClassName(apak_jniClassOf((ApakJObject *)ex)) : "?");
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

static void reportPending(void *env, const char *where);
#define DEX_TRACE_RING 24
static char g_trace[DEX_TRACE_RING][200];
static int g_traceN;
static pthread_mutex_t g_initMu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t g_initCond = PTHREAD_COND_INITIALIZER;
static void ensureInit(void *env, DexClass *c) {
    DexMethod *clinit;
    ApakJValue r;
    pthread_t self = pthread_self();
    int state;
    if (!c || c->bootOwned) return;
    /* Once initialised, the answer never changes: skip the lock. */
    if (c->initState == 2) return;
    /* Do not start a new static initialiser while an exception is already
     * pending on this thread: execMethod would stop before the first opcode and
     * the failure would be wrongly pinned on this class, poisoning it with
     * NoClassDefFoundError for the rest of the run. */
    if (excCheck(env)) return;
    pthread_mutex_lock(&g_initMu);
    /* Another thread may be running <clinit>. Wait for it to finish; the
     * same thread may enter again (recursive class initialisation). */
    while (c->initState == 1 && !pthread_equal((pthread_t)c->initOwner, self))
        pthread_cond_wait(&g_initCond, &g_initMu);
    state = c->initState;
    if (state == 3) {
        pthread_mutex_unlock(&g_initMu);
        throwNew(env, "java/lang/NoClassDefFoundError", c->name);
        return;
    }
    if (state == 2 || state == 1) {
        pthread_mutex_unlock(&g_initMu);
        return;
    }
    c->initState = 1;
    c->initOwner = (void *)self;
    clinit = c->clinit;
    pthread_mutex_unlock(&g_initMu);
    if (clinit && clinit->code) {
        memset(&r, 0, sizeof r);
        if (execMethod(env, clinit, NULL, NULL, &r) != 0) {
            fprintf(stderr, DEX_TAG "static initialiser of %s failed%s\n", c->name,
                    excCheck(env) ? "" : " (no exception pending)");
            apak_jniExceptionLogKeep(env, "a static initialiser");
            if (!excCheck(env) && g_traceN > 0) {
                int last = g_traceN;
                int first = last > 16 ? last - 16 : 0;
                int i;
                fprintf(stderr, DEX_TAG "the last calls before the failed initialiser:\n");
                for (i = first; i < last; i++)
                    fprintf(stderr, DEX_TAG "    %s\n", g_trace[i % DEX_TRACE_RING]);
            }
            pthread_mutex_lock(&g_initMu);
            c->initState = 3;
            c->initOwner = NULL;
            pthread_cond_broadcast(&g_initCond);
            pthread_mutex_unlock(&g_initMu);
            /* What it threw stays pending, so the code that first used the
             * class can catch it; every caller checks for one. */
            return;
        }
    }
    pthread_mutex_lock(&g_initMu);
    c->initState = 2;
    c->initOwner = NULL;
    pthread_cond_broadcast(&g_initCond);
    pthread_mutex_unlock(&g_initMu);
}

/* JNI/reflection static field access and Class.forName must run <clinit> the
 * way Java does: WelcomeDestination.INSTANCE is set in <clinit>, so a
 * reflective Field.get(null) before any app code touched the class returned
 * null and broke kotlinx.serialization's object serializer lookup. */
void apak_dexvmEnsureInit(const char *className) {
    DexClass *c;
    if (!className || !*className) return;
    c = findClassModel(className);
    if (c) ensureInit(apak_jniMainEnv(), c);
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
        /* A class this runtime does not know is a phantom everywhere else; the
         * element class of an array carries no behaviour here, so a failed
         * lookup must not leave its exception pending — that is what turned
         * `new Foo[n]` into a null array and then into a NullPointerException
         * on the first read. */
        if (!cls && excCheck(env)) {
            excClear(env);
            cls = jcFind(env, "java/lang/Object");
        }
        arr = JFF(env, J_NewObjectArray, FnNewObjArr, env, len, cls, NULL);
    } else if (elem == '[') {
        /* The component is itself an array type ("[[L…;", "[[I"): an array of
         * arrays. This runtime's class table holds plain classes, so asking for
         * the component's *class* failed and `new T[n][m]` (GameBoard's
         * `field = new GameCell[size][size]`) allocated nothing at all — the
         * app then stored null into its field and read it back as a null array.
         * The outer level is an object array whose elements are arrays, which
         * is all length/get/put on it need. */
        /* Keep the full component descriptor: a `new Rect[n][]` array must be
         * an instance of `[[Landroid/graphics/Rect;` so clone() and
         * check-cast back to its own type pass. Using Object as the component
         * made every 2D array an Object[] and androidx's WindowInsetsCompat
         * threw ClassCastException on Rect[][].clone(). */
        void *cls = jcFind(env, desc + 1);
        if (!cls || excCheck(env)) {
            if (excCheck(env)) excClear(env);
            cls = jcFind(env, "java/lang/Object");
        }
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
    if (getenv("ANDROIDPAK_ARRAY_DEBUG") && desc && desc[1] == '[')
        fprintf(stderr, "[androidrt][array] new %s[%d] -> %p%s\n", desc, len, arr,
                excCheck(env) ? " (exception pending)" : "");
    return arr;
}

static int arrayGet(void *env, void *arr, int32_t idx, char *elem, uint64_t *out) {
    int32_t len = 0;
    char et = 0;
    void *data;
    if (!arr) {
        throwNew(env, "java/lang/NullPointerException", "array read on a null array");
        return -1;
    }
    data = apak_jniArrayData((ApakJObject *)arr, &len, &et);
    if (!data || idx < 0 || idx >= len) {
        if (getenv("ANDROIDPAK_ARRAY_DEBUG")) {
            int k;
            fprintf(stderr, "[androidrt][array] read oob idx=%d len=%d et=%c data=%p class=%s\n", idx, len, et ? et : '?',
                    data, apak_jniObjectClassName((ApakJObject *)arr));
            for (k = g_depth - 1; k >= 0 && k >= g_depth - 6; k--)
                if (g_stackName[k])
                    fprintf(stderr, "[androidrt][array]   frame %s.%s\n",
                            g_stackName[k]->owner ? g_stackName[k]->owner->name : "?", g_stackName[k]->name);
        }
        throwNew(env, "java/lang/ArrayIndexOutOfBoundsException", "array read past the end");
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
        throwNew(env, "java/lang/NullPointerException", "array write on a null array");
        return -1;
    }
    data = apak_jniArrayData((ApakJObject *)arr, &len, &et);
    if (!data || idx < 0 || idx >= len) {
        throwNew(env, "java/lang/ArrayIndexOutOfBoundsException", "array write past the end");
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

/* The last framework calls the interpreter made, so a failure inside one of
 * them can be traced back: the exception's message names only the operation
 * (e.g. "array read on a null array"), not the call that handed it a null. */
void apak_dexvmDumpTrace(void) {
    int i, start = g_traceN > 24 ? g_traceN - 24 : 0;
    for (i = start; i < g_traceN; i++) fprintf(stderr, "[exc]   %s\n", g_trace[i % DEX_TRACE_RING]);
}
static void arithDbg(DexMethod *m, uint32_t pc, const char *msg) {
    int i, start;
    fprintf(stderr, "[exc] arith %s in %s.%s%s pc=%u\n", msg,
            m && m->owner ? m->owner->name : "?", m && m->name ? m->name : "?",
            m && m->sig ? m->sig : "?", pc);
    start = g_traceN > 16 ? g_traceN - 16 : 0;
    for (i = start; i < g_traceN; i++) fprintf(stderr, "[exc]   %s\n", g_trace[i % DEX_TRACE_RING]);
}
#define THROW_ARITH(msg) do { if (getenv("ANDROIDRT_EXC_DEBUG")) arithDbg(f->m, pc0, msg); throwNew(env, "java/lang/ArithmeticException", msg); } while (0)

static int invokeDex(Frame *f, void *env, int kind, uint32_t midx, const uint16_t *regs, int count) {
    DexMethod *dm;
    ApakJValue a[APAK_JNI_MAXARGS];
    int ri = 0, ai = 0, i, expect, isStatic;
    void *obj = NULL, *cls = NULL, *mid = NULL;
    char ret;
    if (!f->m->file || midx >= f->m->file->nmethods) return -1;
    dm = &f->m->file->methods[midx];
    /* Caller and callee both: the callee alone loses which method made the
     * call, which is what a failure inside a framework method needs. */
    snprintf(g_trace[g_traceN++ % DEX_TRACE_RING], sizeof g_trace[0], "%s.%s -> %s.%s%s",
             f->m->owner ? f->m->owner->name : "?", f->m->name, dm->cls ? dm->cls : "?",
             dm->name ? dm->name : "?", dm->sig ? dm->sig : "?");
    {
        extern int androidrt_io_trace_active;
        if (androidrt_io_trace_active) fprintf(stderr, "[iotrace] %s\n", g_trace[(g_traceN - 1) % DEX_TRACE_RING]);
    }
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
            {
                /* Name the class and method whose receiver was null; the
                 * bare method name said nothing about the object. */
                char why[320];
                snprintf(why, sizeof why, "%s on a null receiver (%s.%s%s, called from %s.%s)", dm->name,
                         dm->cls ? dm->cls : "?", dm->name, dm->sig,
                         f->m->cls ? f->m->cls : "?", f->m->name);
                throwNew(env, "java/lang/NullPointerException", why);
            }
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
        /* JVM class initialization happens on the first invokestatic. A
         * native method has no DEX body, so execMethod never gets the chance
         * to run the target class's <clinit> (libtorrent4j loads its .so in
         * libtorrent_jni.<clinit> before its static natives are usable). */
        InvCacheEnt *ce = invCacheFind(f->m, midx, 2, NULL);
        if (ce) {
            cls = ce->cls;
            mid = ce->mid;
            if (ce->initOwner) ensureInit(env, (DexClass *)ce->initOwner);
            if (excCheck(env)) return -1;
        } else {
            DexClass *mc = findMethodOwner(findClassModel(dm->cls), dm->name, dm->sig);
            if (mc) {
                ensureInit(env, mc);
                if (excCheck(env)) return -1;
            }
            cls = jcFind(env, dm->cls);
            if (cls) mid = jniMethod(env, cls, dm->name, dm->sig, 1);
            if (cls && mid) invCachePut(f->m, midx, 2, NULL, cls, mid, mc);
        }
    } else if (kind == 1) {
        InvCacheEnt *ce = invCacheFind(f->m, midx, 1, NULL);
        if (ce) {
            cls = ce->cls;
            mid = ce->mid;
        } else {
            cls = jcFind(env, dm->cls);
            if (cls) mid = jniMethod(env, cls, dm->name, dm->sig, 0);
            if (cls && mid) invCachePut(f->m, midx, 1, NULL, cls, mid, NULL);
        }
    } else {
        cls = obj ? jniClassOf(env, obj) : NULL;
        InvCacheEnt *ce = invCacheFind(f->m, midx, 0, cls);
        if (ce) {
            mid = ce->mid;
        } else {
            if (cls) mid = jniMethod(env, cls, dm->name, dm->sig, 0);
            if (cls && mid) invCachePut(f->m, midx, 0, cls, cls, mid, NULL);
        }
    }
    if (!mid) {
        char msg[512];
        snprintf(msg, sizeof msg, "%s.%s%s", dm->cls ? dm->cls : "?", dm->name ? dm->name : "?",
                 dm->sig ? dm->sig : "?");
        fprintf(stderr, DEX_TAG "no method %s (kind %d, receiver class %s)\n", msg, kind,
                obj ? apak_jniClassName((const ApakJClass *)jniClassOf(env, obj)) : "-");
        throwNew(env, "java/lang/NoSuchMethodError", msg);
        return -1;
    }

    callJava(env, kind, obj, cls, mid, ret, a, &f->result);
    if (dm->name && (strcmp(dm->name, "setLayoutManager") == 0 || strcmp(dm->name, "getLayoutManager") == 0))

    f->hasResult = ret != 'V';
    return 0;
}

/* ── invoke-custom: StringConcatFactory, and the bootstraps we refuse ──
 *
 * Java 8 code compiled by D8 turns every string concatenation into
 * `invoke-custom` through java.lang.invoke.StringConcatFactory, and every
 * lambda into LambdaMetafactory. The DEX's call_site_ids table holds, per
 * call site, the bootstrap method handle, the call site's name and method
 * type, and static arguments (for concat: the recipe and its constants).
 *
 * Concat is executed here for real: the recipe is walked and every argument
 * is converted the way String.valueOf converts it (a String is itself, an
 * object is its toString(), a char is one character, a number is its decimal
 * form). A bootstrap this runtime cannot run (LambdaMetafactory, a
 * MethodHandle) throws UnsupportedOperationException from the app's own
 * method, so its try/catch sees it and the app keeps running: contained,
 * never silent and never a process abort.
 */

typedef struct Encoded {
    uint8_t type; /* encoded_value's value_type                         */
    uint8_t arg;  /* value_arg: the payload size - 1, or a handle type   */
    uint64_t raw; /* the payload; for an index, the index itself         */
} Encoded;

/* One encoded_value: a scalar or an index. NULL for a value this decoder
 * does not read (arrays, annotations), which a call site never needs. */
static const uint8_t *encodedNext(const uint8_t *p, const uint8_t *end, Encoded *v) {
    int size, i;
    uint64_t raw = 0;
    if (p >= end) return NULL;
    memset(v, 0, sizeof *v);
    v->type = (uint8_t)(*p & 0x1f);
    v->arg = (uint8_t)(*p >> 5);
    p++;
    switch (v->type) {
        case 0x1d: /* null */
        case 0x1e: /* boolean: the value is in value_arg */
            return p;
        case 0x16: { /* method handle: value_arg is the handle type, the
                      * payload a uleb128 index into method_handles */
            const uint8_t *q = p;
            v->raw = uleb(&q, end);
            return q;
        }
        case 0x00: case 0x02: case 0x03: case 0x04: /* byte short char int */
        case 0x06: case 0x10: case 0x11:            /* long float double   */
        case 0x15: case 0x17: case 0x18:            /* method type, string, type */
        case 0x19: case 0x1a: case 0x1b:            /* field, method, enum */
            size = (int)v->arg + 1;
            break;
        default:
            return NULL;
    }
    if (p + size > end || size > 8) return NULL;
    for (i = 0; i < size; i++) raw |= (uint64_t)p[i] << (8 * i);
    v->raw = raw;
    return p + size;
}

/* An integer encoded value is sign-extended from its payload width. */
static int64_t encodedInt(const Encoded *v) {
    int bytes = (int)v->arg + 1;
    uint64_t x = v->raw;
    if (bytes < 8) {
        uint64_t m = (uint64_t)1 << (bytes * 8 - 1);
        x &= (m << 1) - 1;
        if (x & m) x |= ~((m << 1) - 1);
    }
    return (int64_t)x;
}

typedef struct CallSite {
    DexMethod *bootstrap; /* the method handle's target method               */
    int handleType;       /* method_handle_type (4 is invoke-static)        */
    const char *name;     /* the call site's method name                   */
    const char *type;     /* the call site's method type (a proto's sig)    */
    Encoded args[16];     /* the static arguments, the recipe for concat   */
    int nargs;
} CallSite;

static int callSiteDecode(const DexFile *f, uint32_t index, CallSite *cs) {
    const uint8_t *h = f->data, *p, *end = f->data + f->len;
    uint32_t off, size, i;
    Encoded e;
    if (!f || !cs || !f->callSitesOff || !f->methodHandlesOff || index >= f->nCallSites) return -1;
    memset(cs, 0, sizeof *cs);
    off = rd32(h + f->callSitesOff + 4u * index);
    if (!off || (uint64_t)off >= f->len) return -1;
    p = h + off;
    size = uleb(&p, end);
    if (size < 3) return -1;
    /* The first three items are the bootstrap method handle, the call site's
     * name and its method type; anything after them is a static argument. */
    p = encodedNext(p, end, &e);
    if (!p || e.type != 0x16 || e.raw >= f->nMethodHandles) return -1;
    {
        const uint8_t *item = h + f->methodHandlesOff + 8u * (uint32_t)e.raw;
        uint16_t mid = rd16(item + 4);
        if (mid >= f->nmethods) return -1;
        cs->handleType = (int)rd16(item);
        cs->bootstrap = &f->methods[mid];
    }
    p = encodedNext(p, end, &e);
    if (!p || e.type != 0x17) return -1;
    cs->name = dexString(f, (uint32_t)e.raw);
    p = encodedNext(p, end, &e);
    if (!p || e.type != 0x15 || e.raw >= f->nprotos) return -1;
    cs->type = f->protos[(uint32_t)e.raw].sig;
    for (i = 3; i < size; i++) {
        if (cs->nargs >= (int)(sizeof cs->args / sizeof cs->args[0])) return -1;
        p = encodedNext(p, end, &cs->args[cs->nargs]);
        if (!p) return -1;
        cs->nargs++;
    }
    return cs->bootstrap && cs->name && cs->type ? 0 : -1;
}

/* UTF-16 -> modified UTF-8, which is what NewStringUTF reads: a BMP char is
 * 1-3 bytes, each surrogate half three bytes of its own (CESU-8), and NUL is
 * C0 80 so a string never ends early. */
static void *newStringFromUtf16(void *env, const uint16_t *chars, size_t len) {
    size_t i, n = 0;
    char *utf = (char *)malloc(len * 3 + 1);
    void *s;
    if (!utf) return NULL;
    for (i = 0; i < len; i++) {
        uint32_t c = chars[i];
        if (c == 0) {
            utf[n++] = (char)0xc0;
            utf[n++] = (char)0x80;
        } else if (c < 0x80) {
            utf[n++] = (char)c;
        } else if (c < 0x800) {
            utf[n++] = (char)(0xc0 | (c >> 6));
            utf[n++] = (char)(0x80 | (c & 0x3f));
        } else {
            utf[n++] = (char)(0xe0 | (c >> 12));
            utf[n++] = (char)(0x80 | ((c >> 6) & 0x3f));
            utf[n++] = (char)(0x80 | (c & 0x3f));
        }
    }
    utf[n] = '\0';
    s = jniString(env, utf);
    free(utf);
    return s;
}

typedef struct Utf16Buf {
    uint16_t *chars;
    size_t len, cap;
} Utf16Buf;

static int bufPut(Utf16Buf *b, const uint16_t *chars, size_t n) {
    if (b->len + n + 1 > b->cap) {
        size_t cap = b->cap ? b->cap : 64;
        uint16_t *grown;
        while (cap < b->len + n + 1) cap *= 2;
        grown = (uint16_t *)realloc(b->chars, cap * sizeof *grown);
        if (!grown) return -1;
        b->chars = grown;
        b->cap = cap;
    }
    if (n) memcpy(b->chars + b->len, chars, n * sizeof *chars);
    b->len += n;
    return 0;
}

static int bufPutAscii(Utf16Buf *b, const char *s) {
    uint16_t tmp[64];
    size_t n = 0;
    for (; s && *s && n < sizeof tmp / sizeof tmp[0]; s++) tmp[n++] = (uint16_t)(uint8_t)*s;
    return bufPut(b, tmp, n);
}

/* Append a Java String's characters; null is the string "null", as
 * String.valueOf answers for a null reference. */
static int bufPutString(Utf16Buf *b, void *s) {
    const uint16_t *chars;
    int32_t n;
    if (!s) return bufPutAscii(b, "null");
    chars = apak_jniStringChars((ApakJObject *)s);
    n = apak_jniStringLength((ApakJObject *)s);
    if (!chars || n < 0) return bufPutAscii(b, "null");
    return bufPut(b, chars, (size_t)n);
}

/* String.valueOf's conversion for one argument: a String is itself, a char is
 * one character, anything else is String.valueOf(primitive) or
 * String.valueOf(Object), the runtime's own Java methods. */
static int bufPutValue(Utf16Buf *b, void *env, const char *desc, const ApakJValue *v, void *obj) {
    void *cls;
    ApakJValue a, r;
    const char *sig;
    if (desc[0] == 'L' && strcmp(desc, "Ljava/lang/String;") == 0) return bufPutString(b, obj);
    if (desc[0] == 'C') {
        uint16_t c = (uint16_t)v->i;
        return bufPut(b, &c, 1);
    }
    cls = jcFind(env, "java/lang/String");
    if (!cls) return -1;
    memset(&a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    switch (desc[0]) {
        case 'Z': sig = "(Z)Ljava/lang/String;"; a.z = (uint8_t)(v->i != 0); break;
        case 'B': sig = "(I)Ljava/lang/String;"; a.i = (int32_t)v->i; break;
        case 'S': sig = "(I)Ljava/lang/String;"; a.i = (int32_t)v->i; break;
        case 'I': sig = "(I)Ljava/lang/String;"; a.i = (int32_t)v->i; break;
        case 'J': sig = "(J)Ljava/lang/String;"; a.j = v->j; break;
        case 'F': sig = "(F)Ljava/lang/String;"; a.f = v->f; break;
        case 'D': sig = "(D)Ljava/lang/String;"; a.d = v->d; break;
        default: sig = "(Ljava/lang/Object;)Ljava/lang/String;"; a.l = obj; break;
    }
    if (apak_jniVmCallStatic(env, cls, "valueOf", sig, &a, &r) != 0) return -1;
    return bufPutString(b, r.l);
}

/* One argument of the call site's method type: its descriptor, then its
 * value from the registers (a long or double takes two register words). */
static int concatArg(Utf16Buf *b, void *env, Frame *f, const uint16_t *regs, int count, int *ri,
                     const char *desc, size_t dlen) {
    char buf[128];
    ApakJValue v;
    void *obj = NULL;
    uint64_t w;
    memset(&v, 0, sizeof v);
    if (!desc || dlen == 0 || dlen >= sizeof buf) {
        throwNew(env, "java/lang/VerifyError", "call site type");
        return -1;
    }
    memcpy(buf, desc, dlen);
    buf[dlen] = '\0';
    if (buf[0] == 'J' || buf[0] == 'D') {
        if (*ri + 1 >= count || regs[*ri] + 1 >= f->m->registers) {
            throwNew(env, "java/lang/VerifyError", "invoke-custom register count");
            return -1;
        }
        w = wideGet(f->r, regs[*ri]);
        if (buf[0] == 'J') v.j = (int64_t)w;
        else v.d = f64(w);
        *ri += 2;
    } else {
        if (*ri >= count || regs[*ri] >= f->m->registers) {
            throwNew(env, "java/lang/VerifyError", "invoke-custom register count");
            return -1;
        }
        w = f->r[regs[*ri]];
        (*ri)++;
        switch (buf[0]) {
            case 'Z': v.i = (int32_t)(w != 0); break;
            case 'B': v.i = (int32_t)(int8_t)(w & 0xff); break;
            case 'S': v.i = (int32_t)(int16_t)(w & 0xffff); break;
            case 'C': v.i = (int32_t)(w & 0xffff); break;
            case 'I': v.i = (int32_t)(uint32_t)w; break;
            case 'F': v.f = f32((uint32_t)w); break;
            default: obj = (void *)(uintptr_t)w; break;
        }
    }
    return bufPutValue(b, env, buf, &v, obj);
}

static int concatConst(Utf16Buf *b, void *env, Frame *f, const Encoded *e) {
    char tmp[64];
    switch (e->type) {
        case 0x17: { /* string constant */
            const char *text = dexString(f->m->file, (uint32_t)e->raw);
            void *obj;
            if (!text) return -1;
            obj = jniString(env, text);
            return obj ? bufPutString(b, obj) : -1;
        }
        case 0x04: /* int */
            snprintf(tmp, sizeof tmp, "%d", (int)(int32_t)encodedInt(e));
            return bufPutAscii(b, tmp);
        case 0x06: /* long */
            snprintf(tmp, sizeof tmp, "%lld", (long long)encodedInt(e));
            return bufPutAscii(b, tmp);
        case 0x1d: /* null */
            return bufPutAscii(b, "null");
        case 0x1e: /* boolean */
            return bufPutAscii(b, e->raw ? "true" : "false");
        default:
            throwNew(env, "java/lang/UnsupportedOperationException", "concat constant type");
            return -1;
    }
}

/* One parameter's descriptor from a method type's signature. */
static int paramDesc(const char **pp, const char *endp, const char **out, size_t *outLen) {
    const char *p = *pp, *start = p;
    while (p < endp && *p == '[') p++;
    if (p >= endp || !*p) return -1;
    if (*p == 'L') {
        const char *semi = memchr(p, ';', (size_t)(endp - p));
        if (!semi) return -1;
        p = semi + 1;
    } else {
        p++;
    }
    *out = start;
    *outLen = (size_t)(p - start);
    *pp = p;
    return 0;
}

static int doStringConcat(void *env, Frame *f, const CallSite *cs, const uint16_t *regs, int count,
                          ApakJValue *out) {
    static const uint16_t empty[1] = { 0 };
    Utf16Buf b;
    const char *sig = cs->type, *endp, *p;
    const char *params[16];
    size_t plens[16];
    int isRecipe = cs->name && strcmp(cs->name, "makeConcatWithConstants") == 0;
    int nparams = 0, i, argi = 0, ri = 0, rc = -1;
    size_t nextConst = 1;
    uint16_t *recipe = NULL;
    int recipeLen = 0;
    memset(&b, 0, sizeof b);
    if (!isRecipe && !(cs->name && strcmp(cs->name, "makeConcat") == 0)) {
        throwNew(env, "java/lang/UnsupportedOperationException", "StringConcatFactory method");
        return -1;
    }
    endp = sig && sig[0] == '(' ? strchr(sig + 1, ')') : NULL;
    if (!endp) {
        throwNew(env, "java/lang/VerifyError", "call site type");
        return -1;
    }
    for (p = sig + 1; p < endp;) {
        if (nparams >= (int)(sizeof params / sizeof params[0]) ||
            paramDesc(&p, endp, &params[nparams], &plens[nparams]) != 0) {
            throwNew(env, "java/lang/VerifyError", "call site type");
            return -1;
        }
        nparams++;
    }
    if (isRecipe) {
        const Encoded *e = cs->nargs > 0 ? &cs->args[0] : NULL;
        const uint16_t *chars;
        const char *text;
        int32_t len = 0;
        void *obj;
        if (!e || e->type != 0x17 || !(text = dexString(f->m->file, (uint32_t)e->raw))) {
            throwNew(env, "java/lang/VerifyError", "concat recipe");
            return -1;
        }
        obj = jniString(env, text);
        if (!obj) {
            throwNew(env, "java/lang/OutOfMemoryError", "concat recipe");
            return -1;
        }
        chars = apak_jniStringChars((ApakJObject *)obj);
        len = apak_jniStringLength((ApakJObject *)obj);
        if (!chars || len < 0) {
            throwNew(env, "java/lang/IllegalStateException", "concat recipe");
            return -1;
        }
        recipeLen = (int)len;
        recipe = (uint16_t *)malloc(((size_t)len + 1) * sizeof *recipe);
        if (!recipe) {
            throwNew(env, "java/lang/OutOfMemoryError", "concat recipe");
            return -1;
        }
        if (len) memcpy(recipe, chars, (size_t)len * sizeof *recipe);
    }
    if (isRecipe) {
        /* \u0001 takes the next argument, \u0002 the next constant, the rest
         * is literal text. */
        for (i = 0; i < recipeLen; i++) {
            uint16_t ch = recipe[i];
            if (ch == 0x0001) {
                if (argi >= nparams) {
                    throwNew(env, "java/lang/VerifyError", "concat recipe arguments");
                    goto out;
                }
                if (concatArg(&b, env, f, regs, count, &ri, params[argi], plens[argi]) != 0) goto out;
                argi++;
            } else if (ch == 0x0002) {
                if (nextConst >= (size_t)cs->nargs) {
                    throwNew(env, "java/lang/VerifyError", "concat constants");
                    goto out;
                }
                if (concatConst(&b, env, f, &cs->args[nextConst]) != 0) goto out;
                nextConst++;
            } else if (bufPut(&b, &ch, 1) != 0) {
                throwNew(env, "java/lang/OutOfMemoryError", "concat");
                goto out;
            }
        }
        if (argi != nparams) {
            throwNew(env, "java/lang/VerifyError", "concat recipe arguments");
            goto out;
        }
    } else {
        for (argi = 0; argi < nparams; argi++)
            if (concatArg(&b, env, f, regs, count, &ri, params[argi], plens[argi]) != 0) goto out;
    }
    if (ri != count) {
        throwNew(env, "java/lang/VerifyError", "invoke-custom register count");
        goto out;
    }
    out->l = newStringFromUtf16(env, b.chars ? b.chars : empty, b.len);
    if (!out->l) {
        throwNew(env, "java/lang/OutOfMemoryError", "concat");
        goto out;
    }
    rc = 0;
out:
    free(recipe);
    free(b.chars);
    return rc;
}

/* ── LambdaMetafactory: real function objects ────────────────────────
 *
 * Java 8 code compiled by D8 turns every lambda and method reference into
 * an invoke-custom call site bootstrapped by
 * java.lang.invoke.LambdaMetafactory.metafactory, whose static arguments
 * are the SAM's erased type, the implementation's method handle and the
 * instantiated type (the specific one the DEX verified). This builds the
 * object the call site describes: a synthetic class implementing the
 * functional interface, one instance per execution, whose captured values
 * travel in the object's payload and whose SAM method forwards to the
 * implementation through this file's C trampoline.
 *
 * The forwarding is real dispatch, not a stand-in: the SAM method is
 * declared on the synthetic class with the trampoline, so a lambda that is
 * stored, passed or invoked many times runs the implementation's own
 * bytecode with the right receiver and arguments. Arguments and the return
 * are adapted the way the metafactory contract adapts them (a reference to
 * a primitive unboxes through Integer/Long/Float/Double/Boolean, a primitive
 * to a reference boxes through their valueOf, and primitive widening
 * converts), so `String::length` as a Function returns a boxed Integer.
 *
 * Shapes this runtime cannot honour stay a catchable
 * UnsupportedOperationException in the app's own method: a constructor
 * handle, altMetafactory's serializable/marker form, and boxing a
 * byte/short/char (there is no Byte/Short/Character wrapper). A silent
 * wrong value is never returned.
 */

#define LAMBDA_MAXARGS 16

typedef struct LambdaSite {
    DexFile *file;
    uint32_t index;     /* the call site's index in that DEX                */
    DexMethod *impl;    /* the implementation method handle's target        */
    int handleType;     /* 4 invoke-static, 5/7/8 an instance method        */
    const char *name;   /* the SAM method's name                            */
    const char *samSig; /* samMethodType: the declared SAM descriptor      */
    const char *instSig; /* instantiatedMethodType (the DEX-verified one)  */
    const char *factory; /* the call site's method type (the captured args) */
    void *cls;          /* the synthetic class (a jclass)                  */
} LambdaSite;

typedef struct LambdaInst {
    LambdaSite *site;
    int ncaps;
    char *kinds;       /* one per capture: 'L' for a reference          */
    ApakJValue *caps;
} LambdaInst;

static LambdaSite **g_lambdaSites;
static size_t g_nLambdaSites;
static unsigned g_lambdaSeq;

static int refDesc(const char *d) { return d && (d[0] == 'L' || d[0] == '['); }
static int intDesc(char c) { return c == 'Z' || c == 'B' || c == 'C' || c == 'S' || c == 'I'; }

/* Every parameter descriptor of a method type's signature. */
static int sigParams(const char *sig, const char **out, size_t *lens, int max) {
    const char *endp, *p;
    int n = 0;
    if (!sig || sig[0] != '(' || !(endp = strchr(sig + 1, ')'))) return -1;
    for (p = sig + 1; p < endp;) {
        if (n >= max || paramDesc(&p, endp, &out[n], &lens[n]) != 0) return -1;
        n++;
    }
    return n;
}

static int64_t intValueOf(char c, const ApakJValue *v) {
    switch (c) {
        case 'Z': return v->z ? 1 : 0;
        case 'B': return (int8_t)v->i;
        case 'C': return (uint16_t)v->i;
        case 'S': return (int16_t)v->i;
        case 'I': return (int32_t)v->i;
        default: return v->j;
    }
}

/* Primitive-to-primitive adaptation: widening only, as the metafactory
 * contract allows (a narrowing would be a verifier error the DEX never
 * produces). */
static int convertPrim(char from, char to, const ApakJValue *in, ApakJValue *out) {
    memset(out, 0, sizeof *out);
    if (from == to) {
        *out = *in;
        return 0;
    }
    if (intDesc(from)) {
        int64_t v = intValueOf(from, in);
        if (intDesc(to)) return -1;
        if (to == 'J') out->j = v;
        else if (to == 'F') out->f = (float)v;
        else if (to == 'D') out->d = (double)v;
        else return -1;
        return 0;
    }
    if (from == 'J') {
        if (to == 'F') out->f = (float)in->j;
        else if (to == 'D') out->d = (double)in->j;
        else return -1;
        return 0;
    }
    if (from == 'F') {
        if (to != 'D') return -1;
        out->d = (double)in->f;
        return 0;
    }
    return -1;
}

/* Unbox an object to a primitive through the wrapper's own method. */
static int unboxTo(void *env, void *obj, char to, ApakJValue *out) {
    static const struct {
        const char *cls, *name, *sig;
        char prim;
    } wrappers[] = {
        { "java/lang/Integer", "intValue", "()I", 'I' },
        { "java/lang/Long", "longValue", "()J", 'J' },
        { "java/lang/Boolean", "booleanValue", "()Z", 'Z' },
        { "java/lang/Float", "floatValue", "()F", 'F' },
        { "java/lang/Double", "doubleValue", "()D", 'D' },
    };
    ApakJValue r;
    size_t i;
    memset(out, 0, sizeof *out);
    if (!obj) {
        throwNew(env, "java/lang/NullPointerException", "lambda unboxing");
        return -1;
    }
    for (i = 0; i < sizeof wrappers / sizeof wrappers[0]; i++) {
        if (!apak_jniIsInstance((ApakJObject *)obj, wrappers[i].cls)) continue;
        memset(&r, 0, sizeof r);
        if (apak_jniCallMethod(env, (ApakJObject *)obj, wrappers[i].name, wrappers[i].sig, NULL, &r) != 0) return -1;
        return convertPrim(wrappers[i].prim, to, &r, out);
    }
    throwNew(env, "java/lang/ClassCastException", "lambda unboxing");
    return -1;
}

/* Box a primitive through its wrapper's valueOf; supported is 0 for a type
 * this runtime has no wrapper for (byte, short, char). */
static void *boxTo(void *env, char from, const ApakJValue *v, int *supported) {
    const char *cls, *sig;
    ApakJValue a, r;
    *supported = 1;
    switch (from) {
        case 'Z': cls = "java/lang/Boolean"; sig = "(Z)Ljava/lang/Boolean;"; break;
        case 'I': cls = "java/lang/Integer"; sig = "(I)Ljava/lang/Integer;"; break;
        case 'J': cls = "java/lang/Long"; sig = "(J)Ljava/lang/Long;"; break;
        case 'F': cls = "java/lang/Float"; sig = "(F)Ljava/lang/Float;"; break;
        case 'D': cls = "java/lang/Double"; sig = "(D)Ljava/lang/Double;"; break;
        default: *supported = 0; return NULL;
    }
    a = *v;
    memset(&r, 0, sizeof r);
    if (apak_jniVmCallStatic(env, jcFind(env, cls), "valueOf", sig, &a, &r) != 0) {
        *supported = 0;
        return NULL;
    }
    return r.l;
}

/* One value adapted to the implementation's parameter type: from is 'L' for
 * a reference, else the primitive's descriptor character. */
static int adaptArg(void *env, char from, const ApakJValue *in, void *obj, const char *toDesc,
                    ApakJValue *out) {
    int supported = 1;
    memset(out, 0, sizeof *out);
    if (refDesc(toDesc)) {
        if (from == 'L' || from == '[') {
            out->l = obj;
            return 0;
        }
        out->l = boxTo(env, from, in, &supported);
        if (out->l) return 0;
        if (!supported) {
            throwNew(env, "java/lang/UnsupportedOperationException", "lambda boxing byte/short/char");
            return -1;
        }
        throwNew(env, "java/lang/OutOfMemoryError", "lambda boxing");
        return -1;
    }
    if (from == 'L' || from == '[') return unboxTo(env, obj, toDesc[0], out);
    if (convertPrim(from, toDesc[0], in, out) != 0) {
        throwNew(env, "java/lang/UnsupportedOperationException", "lambda argument conversion");
        return -1;
    }
    return 0;
}

/* A method type's return character ('L' for a reference, 'V' for void). */
static char retChar(const char *sig) {
    const char *p = sig ? strchr(sig, ')') : NULL;
    if (!p || !p[1]) return 'V';
    return refDesc(p + 1) ? 'L' : p[1];
}

/* The method a method_handle encoded value names, and its handle type. */
static int handleDecode(const DexFile *f, const Encoded *e, int *type, DexMethod **method) {
    const uint8_t *h = f->data;
    uint16_t mid;
    if (!f || !e || e->type != 0x16 || !f->methodHandlesOff || e->raw >= f->nMethodHandles) return -1;
    {
        const uint8_t *item = h + f->methodHandlesOff + 8u * (uint32_t)e->raw;
        mid = rd16(item + 4);
        if (mid >= f->nmethods) return -1;
        *type = (int)rd16(item);
        *method = &f->methods[mid];
    }
    return (*method && (*method)->cls && (*method)->name && (*method)->sig) ? 0 : -1;
}

static void lambdaFreeInst(void *p) {
    LambdaInst *inst = (LambdaInst *)p;
    int i;
    if (!inst) return;
    for (i = 0; i < inst->ncaps; i++)
        if ((inst->kinds[i] == 'L' || inst->kinds[i] == '[') && inst->caps[i].l)
            apak_jniRelease((ApakJObject *)inst->caps[i].l);
    free(inst->kinds);
    free(inst->caps);
    free(inst);
}

/* The SAM method of the synthetic class: forward to the implementation with
 * its receiver, the captured values and the SAM's arguments, adapted. */
static void lambdaTrampoline(ApakJCall *c) {
    LambdaSite *site = c->method ? (LambdaSite *)apak_jniVmData(c->method) : NULL;
    LambdaInst *inst = (LambdaInst *)apak_jniPayload(c->self);
    void *env = c->env;
    const char *params[LAMBDA_MAXARGS];
    size_t plens[LAMBDA_MAXARGS];
    const char *sams[LAMBDA_MAXARGS];
    size_t slens[LAMBDA_MAXARGS];
    char effKind[LAMBDA_MAXARGS];
    ApakJValue eff[LAMBDA_MAXARGS];
    ApakJValue in[LAMBDA_MAXARGS];
    ApakJValue out;
    void *obj = NULL, *receiverObj = NULL;
    char implRet, samRet;
    int nparams, nsam, neff, direct, ai = 0, pi = 0, i;
    memset(&out, 0, sizeof out);
    memset(in, 0, sizeof in);
    memset(eff, 0, sizeof eff);
    if (!site || !inst) {
        throwNew(env, "java/lang/IllegalStateException", "lambda without a call site");
        return;
    }
    nparams = sigParams(site->impl->sig, params, plens, LAMBDA_MAXARGS);
    nsam = sigParams(site->instSig, sams, slens, LAMBDA_MAXARGS);
    if (nparams < 0 || nsam < 0 || nsam != c->nargs) {
        throwNew(env, "java/lang/IllegalStateException", "lambda SAM arity");
        return;
    }
    direct = site->handleType != 4;
    neff = inst->ncaps + nsam;
    if (neff > LAMBDA_MAXARGS || neff != nparams + (direct ? 1 : 0)) {
        throwNew(env, "java/lang/IllegalStateException", "lambda arity");
        return;
    }
    /* The invoked type: the captured values, then the SAM's arguments. */
    for (i = 0; i < inst->ncaps; i++) {
        effKind[i] = inst->kinds[i];
        eff[i] = inst->caps[i];
    }
    for (i = 0; i < nsam; i++) {
        effKind[inst->ncaps + i] = refDesc(sams[i]) ? 'L' : sams[i][0];
        eff[inst->ncaps + i] = c->args[i];
    }
    /* For a direct method handle (an instance method reference) the receiver
     * is the first argument of the invoked type: the first capture for a bound
     * reference such as counter::bump, the first SAM argument for an unbound
     * one such as String::length. */
    if (direct) {
        if (!(effKind[0] == 'L' || effKind[0] == '[')) {
            throwNew(env, "java/lang/IllegalStateException", "lambda receiver");
            return;
        }
        receiverObj = eff[0].l;
        pi = 1;
    }
    for (i = pi; i < neff; i++) {
        if (adaptArg(env, effKind[i], &eff[i], eff[i].l, params[ai], &in[ai]) != 0) return;
        ai++;
    }
    if (ai != nparams) {
        throwNew(env, "java/lang/IllegalStateException", "lambda arity");
        return;
    }
    if (!direct) {
        if (apak_jniVmCallStatic(env, jcFind(env, site->impl->cls), site->impl->name, site->impl->sig, in,
                                 &out) != 0) {
            if (!excCheck(env)) {
                throwNew(env, "java/lang/NoSuchMethodError", site->impl->name);
            }
            return;
        }
    } else {
        obj = receiverObj;
        if (!obj) {
            throwNew(env, "java/lang/NullPointerException", "lambda receiver");
            return;
        }
        if (apak_jniCallMethod(env, (ApakJObject *)obj, site->impl->name, site->impl->sig, in, &out) != 0) {
            if (!excCheck(env)) {
                throwNew(env, "java/lang/NoSuchMethodError", site->impl->name);
            }
            return;
        }
    }
    /* The return, adapted from the implementation's to the SAM's declared
     * type (the erased one the app's call site sees). */
    implRet = site->impl->ret;
    samRet = retChar(site->samSig);
    if (implRet == 'V') {
        if (samRet == 'V') return;
        if (samRet == 'L') {
            c->ret.l = NULL;
            return;
        }
        throwNew(env, "java/lang/IllegalStateException", "lambda return type");
        return;
    }
    if (samRet == 'L') {
        if (implRet == 'L') {
            c->ret.l = out.l;
            return;
        }
        {
            int supported = 1;
            void *boxed = boxTo(env, implRet, &out, &supported);
            if (!boxed) {
                if (!supported) {
                    throwNew(env, "java/lang/UnsupportedOperationException",
                             "lambda boxing byte/short/char");
                } else {
                    throwNew(env, "java/lang/OutOfMemoryError", "lambda boxing");
                }
                return;
            }
            c->ret.l = boxed;
        }
        return;
    }
    if (implRet == 'L') {
        if (unboxTo(env, out.l, samRet, &c->ret) != 0) return;
        return;
    }
    if (convertPrim(implRet, samRet, &out, &c->ret) != 0) {
        throwNew(env, "java/lang/IllegalStateException", "lambda return conversion");
    }
}

/* Build the function object one LambdaMetafactory.metafactory call site
 * describes, with the values this execution captured. */
static int makeLambda(void *env, Frame *f, uint32_t index, const CallSite *cs, const uint16_t *regs,
                      int count, ApakJValue *out) {
    LambdaSite *site = NULL;
    LambdaInst *inst;
    const char *fparams[LAMBDA_MAXARGS];
    size_t flens[LAMBDA_MAXARGS];
    const char *iface, *retDesc;
    int handleType = 0, nf, ri = 0, i, rc = -1;
    DexMethod *impl = NULL;
    void *clsObj, *obj;
    size_t k;
    if (cs->nargs < 3 || cs->args[0].type != 0x15 || cs->args[2].type != 0x15) {
        throwNew(env, "java/lang/VerifyError", "lambda call site");
        return -1;
    }
    if (handleDecode(f->m->file, &cs->args[1], &handleType, &impl) != 0) {
        throwNew(env, "java/lang/VerifyError", "lambda implementation handle");
        return -1;
    }
    if (handleType != 4 && handleType != 5 && handleType != 7 && handleType != 8) {
        throwNew(env, "java/lang/UnsupportedOperationException",
                 "LambdaMetafactory handle type (a constructor handle is not supported)");
        return -1;
    }
    retDesc = cs->type ? strchr(cs->type, ')') : NULL;
    if (!retDesc || !retDesc[1] || retDesc[1] != 'L') {
        throwNew(env, "java/lang/VerifyError", "lambda functional interface");
        return -1;
    }
    iface = classNameOf(retDesc + 1);
    for (k = 0; k < g_nLambdaSites; k++)
        if (g_lambdaSites[k]->file == f->m->file && g_lambdaSites[k]->index == index) {
            site = g_lambdaSites[k];
            break;
        }
    if (!site) {
        char clsName[96];
        LambdaSite **grown;
        site = (LambdaSite *)calloc(1, sizeof *site);
        if (!site) {
            throwNew(env, "java/lang/OutOfMemoryError", "lambda");
            return -1;
        }
        snprintf(clsName, sizeof clsName, "androidrt/lambda/CallSite$%u", ++g_lambdaSeq);
        site->file = f->m->file;
        site->index = index;
        site->impl = impl;
        site->handleType = handleType;
        site->name = cs->name;
        site->samSig = f->m->file->protos[(uint32_t)cs->args[0].raw].sig;
        site->instSig = f->m->file->protos[(uint32_t)cs->args[2].raw].sig;
        site->factory = cs->type;
        site->cls = apak_jniVmDeclareClass(internName(clsName, strlen(clsName)), iface);
        if (!site->cls ||
            apak_jniVmDeclareMethod(site->cls, site->name, site->samSig, 0, 0x1, lambdaTrampoline, site) != 0) {
            free(site);
            throwNew(env, "java/lang/IllegalStateException", "lambda class");
            return -1;
        }
        grown = (LambdaSite **)realloc(g_lambdaSites, (g_nLambdaSites + 1) * sizeof *grown);
        if (!grown) {
            free(site);
            throwNew(env, "java/lang/OutOfMemoryError", "lambda");
            return -1;
        }
        g_lambdaSites = grown;
        g_lambdaSites[g_nLambdaSites++] = site;
    }
    nf = sigParams(site->factory, fparams, flens, LAMBDA_MAXARGS);
    if (nf < 0 || nf > count) {
        throwNew(env, "java/lang/VerifyError", "lambda captured arguments");
        return -1;
    }
    clsObj = site->cls;
    obj = JFF(env, J_AllocObject, FnAlloc, env, clsObj);
    if (!obj) {
        throwNew(env, "java/lang/OutOfMemoryError", "lambda object");
        return -1;
    }
    inst = (LambdaInst *)calloc(1, sizeof *inst);
    if (!inst) {
        throwNew(env, "java/lang/OutOfMemoryError", "lambda");
        return -1;
    }
    inst->site = site;
    inst->ncaps = nf;
    inst->kinds = (char *)calloc(nf > 0 ? (size_t)nf : 1, 1);
    inst->caps = (ApakJValue *)calloc(nf > 0 ? (size_t)nf : 1, sizeof *inst->caps);
    if (!inst->kinds || !inst->caps) {
        lambdaFreeInst(inst);
        throwNew(env, "java/lang/OutOfMemoryError", "lambda");
        return -1;
    }
    for (i = 0; i < nf; i++) {
        int wide = !refDesc(fparams[i]) && (fparams[i][0] == 'J' || fparams[i][0] == 'D');
        char from = refDesc(fparams[i]) ? 'L' : fparams[i][0];
        if (wide) {
            if (ri + 1 >= count || regs[ri] + 1 >= f->m->registers) goto bad;
            if (from == 'J') inst->caps[i].j = (int64_t)wideGet(f->r, regs[ri]);
            else inst->caps[i].d = f64(wideGet(f->r, regs[ri]));
            ri += 2;
        } else {
            uint64_t v;
            if (ri >= count || regs[ri] >= f->m->registers) goto bad;
            v = f->r[regs[ri]];
            ri++;
            switch (from) {
                case 'Z': inst->caps[i].z = (uint8_t)(v != 0); break;
                case 'B': inst->caps[i].b = (int8_t)v; break;
                case 'C': inst->caps[i].c = (uint16_t)v; break;
                case 'S': inst->caps[i].s = (int16_t)v; break;
                case 'I': inst->caps[i].i = (int32_t)(uint32_t)v; break;
                case 'F': inst->caps[i].f = f32((uint32_t)v); break;
                default:
                    inst->caps[i].l = (void *)(uintptr_t)v;
                    apak_jniRetain((ApakJObject *)inst->caps[i].l);
                    break;
            }
        }
        inst->kinds[i] = from;
    }
    if (ri != count) goto bad;
    apak_jniSetPayload((ApakJObject *)obj, inst, lambdaFreeInst);
    out->l = obj;
    return 0;
bad:
    lambdaFreeInst(inst);
    throwNew(env, "java/lang/VerifyError", "lambda captured arguments");
    return rc;
}

static int invokeCustom(Frame *f, void *env, uint32_t index, const uint16_t *regs, int count) {
    CallSite cs;
    ApakJValue out;
    if (callSiteDecode(f->m->file, index, &cs) != 0) {
        throwNew(env, "java/lang/VerifyError", "call site index");
        return -1;
    }
    if (cs.bootstrap->cls && strcmp(cs.bootstrap->cls, "java/lang/invoke/StringConcatFactory") == 0) {
        memset(&out, 0, sizeof out);
        if (doStringConcat(env, f, &cs, regs, count, &out) != 0) return -1;
        f->result = out;
        f->hasResult = 1;
        return 0;
    }
    if (cs.bootstrap->cls && strcmp(cs.bootstrap->cls, "java/lang/invoke/LambdaMetafactory") == 0) {
        if (strcmp(cs.bootstrap->name, "metafactory") == 0) {
            memset(&out, 0, sizeof out);
            if (makeLambda(env, f, index, &cs, regs, count, &out) != 0) return -1;
            f->result = out;
            f->hasResult = 1;
            return 0;
        }
        {
            char msg[256];
            snprintf(msg, sizeof msg,
                     "LambdaMetafactory.%s is not executed here (its marker/serializable form is not supported)",
                     cs.bootstrap->name ? cs.bootstrap->name : "?");
            fprintf(stderr, DEX_TAG "%s.%s%s: invoke-custom call site %u — %s\n",
                    f->m->owner ? f->m->owner->name : "?", f->m->name, f->m->sig, index, msg);
            throwNew(env, "java/lang/UnsupportedOperationException", msg);
        }
        return -1;
    }
    {
        char msg[256];
        snprintf(msg, sizeof msg, "%s.%s is not executed here (only StringConcatFactory and LambdaMetafactory are)",
                 cs.bootstrap->cls ? cs.bootstrap->cls : "?", cs.bootstrap->name ? cs.bootstrap->name : "?");
        fprintf(stderr, DEX_TAG "%s.%s%s: invoke-custom call site %u — %s\n",
                f->m->owner ? f->m->owner->name : "?", f->m->name, f->m->sig, index, msg);
        throwNew(env, "java/lang/UnsupportedOperationException", msg);
    }
    return -1;
}

/* kind: 0 virtual, 1 nonvirtual (direct/super), 2 static */
/* A register operand the method does not have: the message names the
 * method, the opcode and the pc, so the failing instruction of an APK
 * can be found from the log instead of guessed. */
static void badRegister(void *env, DexMethod *m, uint8_t op, uint32_t pc0) {
    char msg[220];
    snprintf(msg, sizeof msg, "register operand outside the method: %s.%s%s op 0x%02x at %u with %d registers",
             m->owner ? m->owner->name : "?", m->name, m->sig, op, pc0, (int)m->registers);
    throwNew(env, "java/lang/VerifyError", msg);
}
/* The interpreter loop, extracted so the JIT can run one instruction through
 * the same semantics (maxSteps=1) and so execMethod can resume it at f->pc.
 * Returns 0 when the method returned (out filled), -1 on an unhandled exception
 * or malformed code, 1 when the step budget ran out before the next instruction. */
static int execLoop(void *env, DexMethod *m, Frame *f, ApakJValue *out, const uint16_t *cu, int maxSteps) {
    int rc = -1;
    int stepsLeft = maxSteps;
    while (f->pc < m->insnsSize) {
        if (maxSteps > 0) {
            if (stepsLeft <= 0) return 1;
            stepsLeft--;
        }
        uint32_t u0 = cu[f->pc];
        uint8_t op = (uint8_t)(u0 & 0xff);
        uint32_t A = (u0 >> 8) & 0xf, B = u0 >> 12;
        uint32_t idx = 0;
        uint32_t pc0 = f->pc;
        g_execOps++;
#define NEXT(n) (f->pc = pc0 + (n))
#define R(i) (f->r[(i)])
#define I32(i) ((uint32_t)f->r[(i)])
#define OBJ(i) ((void *)(uintptr_t)f->r[(i)])
#define WIDE(i) wideGet(f->r, (i))
#define SETW(i, x) wideSet(f->r, (i), (uint64_t)(x))
        switch (op) {
            case 0x00: /* nop */
                NEXT(1);
                break;
            case 0x01: /* move vA, vB */
                R(A) = R(B);
                NEXT(1);
                break;
            case 0x02: /* move/from16 (22x: the destination is 8 bits, the source 16) */
                if (cu[pc0 + 1] >= m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
                R(u0 >> 8) = R(cu[pc0 + 1]);
                NEXT(2);
                break;
            case 0x03: /* move/16 */
                if (cu[pc0 + 1] >= m->registers || cu[pc0 + 2] >= m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
                R(cu[pc0 + 1]) = R(cu[pc0 + 2]);
                NEXT(3);
                break;
            case 0x04: /* move-wide: read both halves before writing (the pairs can overlap) */
            {
                uint64_t w = wideGet(f->r, B);
                wideSet(f->r, A, w);
                NEXT(1);
                break;
            }
            case 0x05: {
                uint32_t a = u0 >> 8, b = cu[pc0 + 1];
                if (b + 1 >= m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
                uint64_t w = wideGet(f->r, (int)b);
                wideSet(f->r, (int)a, w);
                NEXT(2);
                break;
            }
            case 0x06: {
                uint32_t a = cu[pc0 + 1], b = cu[pc0 + 2];
                if (a + 1 >= m->registers || b + 1 >= m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
                uint64_t w = wideGet(f->r, (int)b);
                wideSet(f->r, (int)a, w);
                NEXT(3);
                break;
            }
            case 0x07: /* move-object */
                R(A) = R(B);
                NEXT(1);
                break;
            case 0x08: /* move-object/from16 (22x: the destination is 8 bits) */
                if (cu[pc0 + 1] >= m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
                R(u0 >> 8) = R(cu[pc0 + 1]);
                NEXT(2);
                break;
            case 0x09: /* move-object/16 */
                if (cu[pc0 + 1] >= m->registers || cu[pc0 + 2] >= m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
                R(cu[pc0 + 1]) = R(cu[pc0 + 2]);
                NEXT(3);
                break;
            case 0x0a: /* move-result */
                R(u0 >> 8) = (uint32_t)f->result.i;
                f->hasResult = 0;
                NEXT(1);
                break;
            case 0x0b: /* move-result-wide */
                SETW(u0 >> 8, f->result.j);
                f->hasResult = 0;
                NEXT(1);
                break;
            case 0x0c: /* move-result-object */
                R(u0 >> 8) = (uint64_t)(uintptr_t)f->result.l;
                f->hasResult = 0;
                NEXT(1);
                break;
            case 0x0d: /* move-exception */
                R(u0 >> 8) = (uint64_t)(uintptr_t)f->exception;
                f->exception = NULL;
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
                            if (getenv("ANDROIDRT_REG_DEBUG") || getenv("ANDROIDRT_CAST_DEBUG"))
                                fprintf(stderr, "CAST obj=%s target=%s in %s.%s\n",
                                        apak_jniClassName(apak_jniClassOf((ApakJObject *)o)),
                                        n, m->cls ? m->cls : "?", m->name ? m->name : "?");
                            throwNew(env, "java/lang/ClassCastException", n);
                            if (handlePending(f, env) < 0) goto done;
                            break;
                        }
                    }
                    NEXT(2);
                }
                break;
            }
            case 0x1d: /* monitor-enter */
            case 0x1e: { /* monitor-exit */
                void *o = OBJ(u0 >> 8);
                if (op == 0x1d) {
                    if (!o) {
                        throwNew(env, "java/lang/NullPointerException", "monitor-enter on a null receiver");
                        if (handlePending(f, env) < 0) goto done;
                        break;
                    }
                    apak_jniMonitorEnter(o);
                } else if (o) {
                    apak_jniMonitorExit(o);
                }
                NEXT(1);
                break;
            }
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
                    throwNew(env, "java/lang/NullPointerException", "array-length of a null array");
                    if (handlePending(f, env) < 0) goto done;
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
                    int h = handlePending(f, env);
                    if (h < 0) goto done;
                    continue;
                }
                c = jcFind(env, n);
                if (!c) {
                    /* A framework class this runtime does not implement itself
                     * (android/widget/Scroller, android/database/DataSetObservable)
                     * is still something the app may hold an object of: build a
                     * phantom instance, the same answer FindClass gives on the
                     * JNI side, so the code that constructs it keeps running. */
                    ApakJObject *ph = apak_jniNewInstance(n);
                    if (ph) {
                        R(u0 >> 8) = (uint64_t)(uintptr_t)ph;
                        NEXT(2);
                        break;
                    }
                    {
                        char why[320];
                        snprintf(why, sizeof why, "no class %s for new-instance", n);
                        throwNew(env, "java/lang/NoClassDefFoundError", why);
                        if (handlePending(f, env) < 0) goto done;
                        continue;
                    }
                }
                R(u0 >> 8) = (uint64_t)(uintptr_t)JFF(env, J_AllocObject, FnAlloc, env, c);
                NEXT(2);
                break;
            }
            case 0x23: { /* new-array */
                const char *d = dexType(m->file, cu[pc0 + 1]);
                int32_t len = (int32_t)I32(B);
                void *a = newArrayFor(env, d, len);
                if (getenv("ANDROIDPAK_ARRAY_DEBUG") && (!a || (d && d[0] == '[' && d[1] == '[')))
                    fprintf(stderr, "[androidrt][array] new %s of %d in %s.%s%s -> %s\n",
                            d ? d : "(no type)", len, m->cls, m->name, m->sig, a ? "a reference" : "null");
                if (!a && !excCheck(env)) throwNew(env, "java/lang/IllegalArgumentException", "array type");
                if (excCheck(env)) {
                    int h = handlePending(f, env);
                    if (h < 0) goto done;
                    continue;
                }
                R(A) = (uint64_t)(uintptr_t)a;
                NEXT(2);
                break;
            }
            case 0x24: /* filled-new-array (35c) */
            case 0x25: { /* filled-new-array/range (3rc) */
                /* Both forms put the type index in the first unit after the
                 * opcode. 3rc's second unit is the first register: reading it
                 * as the type made the register check fire on a type index
                 * (VerifyError in androidx's drawable manager constructor)
                 * and filled the array from the wrong type's slot. */
                const char *d = dexType(m->file, cu[pc0 + 1]);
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
					/* 35c names its registers in nibbles, so the /range
					 * bound check below never covered this form: a count
					 * with a register past the frame read outside it. */
					if (count > 5) {
						throwNew(env, "java/lang/VerifyError", "filled-new-array count");
						if (handlePending(f, env) < 0) goto done;
						continue;
					}
					for (k = 0; k < count; k++)
						if ((uint32_t)regs[k] >= m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
				} else {
                    count = (int)(u0 >> 8);
                    first = cu[pc0 + 2];
                    if ((uint32_t)(first + count) > m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
                }
                /* The 35c form has four register nibbles plus G, so at most
                 * five words. The /range form carries an 8-bit count and may
                 * fill an array of up to 255 words; rejecting it at five broke
                 * ordinary Java array literals. */
                if (op == 0x24 && count > 5) {
                    throwNew(env, "java/lang/VerifyError", "filled-new-array count");
                    if (handlePending(f, env) < 0) goto done;
                    continue;
                }
                if (!d || d[0] != '[' || count < 0) {
                    throwNew(env, "java/lang/VerifyError", "filled-new-array");
                    if (handlePending(f, env) < 0) goto done;
                    continue;
                }
                /* A long/double element takes two registers, so the count is
                 * in words and the array is half as long. */
                wide = d[1] == 'J' || d[1] == 'D';
                if (wide && (count & 1)) {
                    throwNew(env, "java/lang/VerifyError", "filled-new-array wide");
                    if (handlePending(f, env) < 0) goto done;
                    continue;
                }
                elems = wide ? count / 2 : count;
                arr = newArrayFor(env, d, elems);
                if (!arr) {
                    if (!excCheck(env)) throwNew(env, "java/lang/VerifyError", "array type");
                    if (handlePending(f, env) < 0) goto done;
                    continue;
                }
                for (k = 0; k < elems; k++) {
                    int rr = (op == 0x24) ? regs[wide ? 2 * k : k] : first + (wide ? 2 * k : k);
                    char et = d[1];
                    if (et == 'L' || et == '[') arrayPut(env, arr, k, R(rr));
                    else if (wide) arrayPut(env, arr, k, wideGet(f->r, rr));
                    else arrayPut(env, arr, k, (uint32_t)R(rr));
                }
                f->result.l = arr;
                f->hasResult = 1;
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
                int64_t at;
                int32_t len = 0;
                char et = 0;
                void *data;
                at = (int64_t)pc0 + off;
                /* The header is 8 bytes, so four code units; the data size
                 * is in bytes while insnsSize counts code units. Comparing
                 * either as eight code units refused every payload that sat
                 * near the end of its method, which is where dx puts them. */
                if (at < 0 || at + 4 > (int64_t)m->insnsSize) {
                    throwNew(env, "java/lang/VerifyError", "fill-array-data offset");
                    if (handlePending(f, env) < 0) goto done;
                    continue;
                }
                pay = (const uint8_t *)(cu + at);
                if (rd16(pay) != 0x0300) {
                    throwNew(env, "java/lang/VerifyError", "fill-array-data payload");
                    if (handlePending(f, env) < 0) goto done;
                    break;
                }
                width = rd16(pay + 2);
                size = rd32(pay + 4);
                if (width == 0 || width > 8 ||
                    (uint64_t)size * width + 8u > (uint64_t)(m->insnsSize - (uint32_t)at) * 2u) {
                    throwNew(env, "java/lang/VerifyError", "fill-array-data payload size");
                    if (handlePending(f, env) < 0) goto done;
                    continue;
                }
                data = apak_jniArrayData((ApakJObject *)arr, &len, &et);
                if (!data || (int32_t)size > len) {
                    throwNew(env, "java/lang/ArrayIndexOutOfBoundsException", "");
                    if (handlePending(f, env) < 0) goto done;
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
                /* Execution continues at the instruction after this one, which
                 * is always three code units on. The payload is data that sits
                 * wherever dx put it (at the end of the method, after a
                 * return-void, not next to the instruction that reads it), and
                 * no control flow ever enters it: the previous code added the
                 * payload's own length to pc0+3, so a payload that was not
                 * adjacent — every real APK's — jumped into the middle of a
                 * later instruction and the interpreter read half an opcode
                 * (`opcode 0xfb`, the high half of a sput-object's field index,
                 * is what stopped sudoku in androidx's R$styleable.<clinit>). */
                NEXT(3);
                break;
            }
            case 0x27: { /* throw */
                void *o = OBJ(u0 >> 8);
                if (!o) {
                    throwNew(env, "java/lang/NullPointerException", "throw of a null exception");
                } else {
                    if (getenv("ANDROIDRT_EXC_DEBUG")) {
                        const char *cn = apak_jniClassName(apak_jniClassOf(o));
                        fprintf(stderr, "[exc] athrow %s\n", cn ? cn : "?");
                    }
                    JFF(env, J_Throw, FnThrow, env, o);
                }
                if (handlePending(f, env) < 0) goto done;
                break;
            }
            case 0x28: { /* goto */
                int32_t off = (int8_t)(u0 >> 8);
                f->pc = pc0 + off;
                break;
            }
            case 0x29: { /* goto/16 */
                int32_t off = (int16_t)cu[pc0 + 1];
                f->pc = pc0 + off;
                break;
            }
            case 0x2a: { /* goto/32 */
                int32_t off = (int32_t)((uint32_t)cu[pc0 + 1] | ((uint32_t)cu[pc0 + 2] << 16));
                f->pc = pc0 + off;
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
                    if (handlePending(f, env) < 0) goto done;
                    continue;
                }
                pay = (const uint8_t *)(cu + pc0 + off);
                if (rd16(pay) != (op == 0x2b ? 0x0100 : 0x0200)) {
                    throwNew(env, "java/lang/VerifyError", "switch payload ident");
                    if (handlePending(f, env) < 0) goto done;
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
                    if (handlePending(f, env) < 0) goto done;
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
                f->pc = target == (uint32_t)-1 ? pc0 + 3 : (uint32_t)((int32_t)pc0 + (int32_t)target);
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
                double x = f64(wideGet(f->r, cu[pc0 + 1] & 0xff)), y = f64(wideGet(f->r, cu[pc0 + 1] >> 8));
                R(u0 >> 8) = (uint32_t)(isnan(x) || isnan(y) ? -1 : (x < y ? -1 : (x > y ? 1 : 0)));
                NEXT(2);
                break;
            }
            case 0x30: { /* cmpg-double */
                double x = f64(wideGet(f->r, cu[pc0 + 1] & 0xff)), y = f64(wideGet(f->r, cu[pc0 + 1] >> 8));
                R(u0 >> 8) = (uint32_t)(isnan(x) || isnan(y) ? 1 : (x < y ? -1 : (x > y ? 1 : 0)));
                NEXT(2);
                break;
            }
            case 0x31: { /* cmp-long */
                int64_t x = (int64_t)wideGet(f->r, cu[pc0 + 1] & 0xff), y = (int64_t)wideGet(f->r, cu[pc0 + 1] >> 8);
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
                f->pc = take ? (uint32_t)((int32_t)pc0 + off) : pc0 + 2;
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
                f->pc = take ? (uint32_t)((int32_t)pc0 + off) : pc0 + 2;
                break;
            }
            case 0x44: case 0x45: case 0x46: case 0x47: case 0x48: case 0x49: case 0x4a: { /* aget* */
                uint32_t a = u0 >> 8, b = cu[pc0 + 1] & 0xff, c = cu[pc0 + 1] >> 8;
                uint64_t v = 0;
                char et = 0;
                if (arrayGet(env, OBJ(b), (int32_t)I32(c), &et, &v) != 0) {
                    if (handlePending(f, env) < 0) goto done;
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
                if (op == 0x4c) v = wideGet(f->r, a);
                else v = R(a);
                if (arrayPut(env, OBJ(b), (int32_t)I32(c), v) != 0) {
                    if (handlePending(f, env) < 0) goto done;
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
                    char why[160];
                    if (getenv("ANDROIDPAK_DEX_DEBUG") && fidx < m->file->nfields) {
                        DexField *df = &m->file->fields[fidx];
                        fprintf(stderr, DEX_TAG "    NPE read at %s.%s%s pc=%u field %s.%s reg v%u\n",
                                m->cls ? m->cls : "?", m->name ? m->name : "?", m->sig ? m->sig : "",
                                pc0, df->cls ? df->cls : "?", df->name ? df->name : "?", b);
                    }
                    snprintf(why, sizeof why, "read of field %s on null", fidx < m->file->nfields &&
                             m->file->fields[fidx].name ? m->file->fields[fidx].name : "?");
                    throwNew(env, "java/lang/NullPointerException", why);
                    if (handlePending(f, env) < 0) goto done;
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
                    char why[160];
                    if (getenv("ANDROIDPAK_DEX_DEBUG") && fidx < m->file->nfields) {
                        DexField *df = &m->file->fields[fidx];
                        fprintf(stderr, DEX_TAG "    NPE write at %s.%s%s pc=%u field %s.%s reg v%u\n",
                                m->cls ? m->cls : "?", m->name ? m->name : "?", m->sig ? m->sig : "",
                                pc0, df->cls ? df->cls : "?", df->name ? df->name : "?", b);
                    }
                    snprintf(why, sizeof why, "write of field %s on null", fidx < m->file->nfields &&
                             m->file->fields[fidx].name ? m->file->fields[fidx].name : "?");
                    throwNew(env, "java/lang/NullPointerException", why);
                    if (handlePending(f, env) < 0) goto done;
                    break;
                }
                if (fidx >= m->file->nfields) break;
                fd = &m->file->fields[fidx];
                memset(&v, 0, sizeof v);
                switch (op) {
                    case 0x5a: v.j = (int64_t)wideGet(f->r, a); break;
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
                    int h = handlePending(f, env);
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
                    int h = handlePending(f, env);
                    if (h < 0) goto done;
                    continue;
                }
                memset(&v, 0, sizeof v);
                switch (op) {
                    case 0x68: v.j = (int64_t)wideGet(f->r, a); break;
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
                    if (handlePending(f, env) < 0) goto done;
                    continue;
                }
                uint32_t w = cu[pc0 + 2];
                regs[0] = w & 0xf;
                regs[1] = (w >> 4) & 0xf;
                regs[2] = (w >> 8) & 0xf;
                regs[3] = (w >> 12) & 0xf;
                regs[4] = (u0 >> 8) & 0xf;
                if (invokeDex(f, env, kind, midx, regs, count) != 0) {
                    int h = handlePending(f, env);
                    if (h < 0) goto done;
                    if (h > 0) continue;
                    throwNew(env, "java/lang/VerifyError", "invoke failed without an exception");
                    goto done;
                }
                {
                    int h = handlePending(f, env);
                    if (h < 0) goto done;
                    if (h > 0) continue;
                }
                NEXT(3);
                break;
            }
            case 0x74: case 0x75: case 0x76: case 0x77: case 0x78: { /* invoke-* 3rc */
                int kind = (op == 0x74 || op == 0x78) ? 0 : (op == 0x75 ? 1 : (op == 0x76 ? 1 : 2));
                int count = (int)(u0 >> 8);
                uint32_t midx = cu[pc0 + 1];
                uint16_t first = cu[pc0 + 2];
                uint16_t regs[256];
                int i2;
                if ((uint32_t)(first + count) > m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
                for (i2 = 0; i2 < count; i2++) regs[i2] = (uint16_t)(first + i2);
                if (invokeDex(f, env, kind, midx, regs, count) != 0) {
                    int h = handlePending(f, env);
                    if (h < 0) goto done;
                    if (h > 0) continue;
                    throwNew(env, "java/lang/VerifyError", "invoke failed without an exception");
                    goto done;
                }
                {
                    int h = handlePending(f, env);
                    if (h < 0) goto done;
                    if (h > 0) continue;
                }
                NEXT(3);
                break;
            }
            case 0xfc: case 0xfd: { /* invoke-custom */
                uint32_t csidx = cu[pc0 + 1];
                uint16_t regs[256];
                int count, first = 0, k;
                if (op == 0xfc) { /* 35c: A argument words, G the fifth register */
                    count = (int)((u0 >> 12) & 0xf);
                    regs[0] = (uint16_t)(cu[pc0 + 2] & 0xf);
                    regs[1] = (uint16_t)((cu[pc0 + 2] >> 4) & 0xf);
                    regs[2] = (uint16_t)((cu[pc0 + 2] >> 8) & 0xf);
                    regs[3] = (uint16_t)((cu[pc0 + 2] >> 12) & 0xf);
                    regs[4] = (uint16_t)((u0 >> 8) & 0xf);
                    if (count > 5) {
                        throwNew(env, "java/lang/VerifyError", "invoke-custom count");
                        if (handlePending(f, env) < 0) goto done;
                        continue;
                    }
                    for (k = 0; k < count; k++)
                        if (regs[k] >= m->registers) { badRegister(env, m, op, pc0); goto bad_register; }
                } else { /* /range: AA argument words from CCCC */
                    count = (int)(u0 >> 8);
                    first = (int)cu[pc0 + 2];
                    if ((uint32_t)(first + count) > m->registers || count > (int)(sizeof regs / sizeof regs[0]))
                        { badRegister(env, m, op, pc0); goto bad_register; }
                    for (k = 0; k < count; k++) regs[k] = (uint16_t)(first + k);
                }
                if (invokeCustom(f, env, csidx, regs, count) != 0) {
                    int h = handlePending(f, env);
                    if (h < 0) goto done;
                    if (h > 0) continue;
                    throwNew(env, "java/lang/VerifyError", "invoke-custom failed without an exception");
                    goto done;
                }
                {
                    int h = handlePending(f, env);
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
            case 0x84: R(A) = (uint32_t)I32(B); NEXT(1); break;   /* long-to-int: the low 32 bits (int-to-byte is 0x8d) */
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
            case 0x89: SETW(A, f64bits((double)f32((uint32_t)R(B)))); NEXT(1); break; /* float-to-double */
            case 0x8a:
                R(A) = (uint32_t)floatToInt(f64(WIDE(B)));
                NEXT(1);
                break;
            case 0x8b:
                SETW(A, (uint64_t)floatToLong(f64(WIDE(B))));
                NEXT(1);
                break;
            case 0x8c: R(A) = f32bits((float)f64(WIDE(B))); NEXT(1); break; /* double-to-float */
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
                            THROW_ARITH("/ by zero");
                            if (handlePending(f, env) < 0) goto done;
                            continue; /* pc is the handler now */
                        }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0x80000000u : (uint32_t)(x / y);
                        break;
                    case 0x94:
                        if (y == 0) {
                            THROW_ARITH("% by zero");
                            if (handlePending(f, env) < 0) goto done;
                            continue;
                        }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0 : (uint32_t)(x % y);
                        break;
                    case 0x95: R(a) = (uint32_t)(x & y); break;
                    case 0x96: R(a) = (uint32_t)(x | y); break;
                    case 0x97: R(a) = (uint32_t)(x ^ y); break;
                    case 0x98: R(a) = ((uint32_t)x << (y & 31)); break;
                    case 0x99: R(a) = (uint32_t)(x >> (y & 31)); break;
                    case 0x9a: R(a) = (uint32_t)x >> (y & 31); break;
                }
                NEXT(2);
                break;
            }
            case 0x9b: case 0x9c: case 0x9d: case 0x9e: case 0x9f: case 0xa0: case 0xa1: case 0xa2: case 0xa3:
            case 0xa4: case 0xa5: { /* long binop */
                uint32_t a = u0 >> 8, b = cu[pc0 + 1] & 0xff, c = cu[pc0 + 1] >> 8;
                int64_t x = (int64_t)wideGet(f->r, b), y = (int64_t)wideGet(f->r, c);
                switch (op) {
                    case 0x9b: SETW(a, (uint64_t)(x + y)); break;
                    case 0x9c: SETW(a, (uint64_t)(x - y)); break;
                    case 0x9d: SETW(a, (uint64_t)(x * y)); break;
                    case 0x9e:
                        if (y == 0) {
                            THROW_ARITH("/ by zero");
                            if (handlePending(f, env) < 0) goto done;
                            continue;
                        }
                        SETW(a, (x == (int64_t)0x8000000000000000ULL && y == -1) ? (uint64_t)x
                                                                                   : (uint64_t)(x / y));
                        break;
                    case 0x9f:
                        if (y == 0) {
                            THROW_ARITH("% by zero");
                            if (handlePending(f, env) < 0) goto done;
                            continue;
                        }
                        SETW(a, (x == (int64_t)0x8000000000000000ULL && y == -1) ? 0 : (uint64_t)(x % y));
                        break;
                    case 0xa0: SETW(a, (uint64_t)(x & y)); break;
                    case 0xa1: SETW(a, (uint64_t)(x | y)); break;
                    case 0xa2: SETW(a, (uint64_t)(x ^ y)); break;
                    case 0xa3: SETW(a, ((uint64_t)x << (y & 63))); break;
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
                double x = f64(wideGet(f->r, b)), y = f64(wideGet(f->r, c));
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
                        if (y == 0) { THROW_ARITH("/ by zero"); if (handlePending(f, env) < 0) goto done; continue; }
                        R(A) = (x == (int32_t)0x80000000u && y == -1) ? 0x80000000u : (uint32_t)(x / y);
                        break;
                    case 0xb4:
                        if (y == 0) { THROW_ARITH("% by zero"); if (handlePending(f, env) < 0) goto done; continue; }
                        R(A) = (x == (int32_t)0x80000000u && y == -1) ? 0 : (uint32_t)(x % y);
                        break;
                    case 0xb5: R(A) = (uint32_t)(x & y); break;
                    case 0xb6: R(A) = (uint32_t)(x | y); break;
                    case 0xb7: R(A) = (uint32_t)(x ^ y); break;
                    case 0xb8: R(A) = ((uint32_t)x << (y & 31)); break;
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
                        if (y == 0) { THROW_ARITH("/ by zero"); if (handlePending(f, env) < 0) goto done; continue; }
                        SETW(A, (x == (int64_t)0x8000000000000000ULL && y == -1) ? (uint64_t)x : (uint64_t)(x / y));
                        break;
                    case 0xbf:
                        if (y == 0) { THROW_ARITH("% by zero"); if (handlePending(f, env) < 0) goto done; continue; }
                        SETW(A, (x == (int64_t)0x8000000000000000ULL && y == -1) ? 0 : (uint64_t)(x % y));
                        break;
                    case 0xc0: SETW(A, (uint64_t)(x & y)); break;
                    case 0xc1: SETW(A, (uint64_t)(x | y)); break;
                    case 0xc2: SETW(A, (uint64_t)(x ^ y)); break;
                    case 0xc3: SETW(A, ((uint64_t)x << (y & 63))); break;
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
                        if (y == 0) { THROW_ARITH("/ by zero"); if (handlePending(f, env) < 0) goto done; continue; }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0x80000000u : (uint32_t)(x / y);
                        break;
                    case 0xd4:
                        if (y == 0) { THROW_ARITH("% by zero"); if (handlePending(f, env) < 0) goto done; continue; }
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
            case 0xe1: case 0xe2: { /* lit8 (22b: the destination is 8 bits) */
                uint32_t a = u0 >> 8;
                /* 22b's second unit is CC|BB: the literal is its high byte and
                 * the source register its low byte. Reading the source out of
                 * unit0's nibble (which holds the destination) and the literal
                 * out of BB made every add-int/lit8 compute a garbage value. */
                int32_t x = (int32_t)I32(cu[pc0 + 1] & 0xff);
                int32_t y = (int8_t)(cu[pc0 + 1] >> 8);
                switch (op) {
                    case 0xd8: R(a) = (uint32_t)(x + y); break;
                    case 0xd9: R(a) = (uint32_t)(y - x); break;
                    case 0xda: R(a) = (uint32_t)(x * y); break;
                    case 0xdb:
                        if (y == 0) { THROW_ARITH("/ by zero"); if (handlePending(f, env) < 0) goto done; continue; }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0x80000000u : (uint32_t)(x / y);
                        break;
                    case 0xdc:
                        if (y == 0) { THROW_ARITH("% by zero"); if (handlePending(f, env) < 0) goto done; continue; }
                        R(a) = (x == (int32_t)0x80000000u && y == -1) ? 0 : (uint32_t)(x % y);
                        break;
                    case 0xdd: R(a) = (uint32_t)(x & y); break;
                    case 0xde: R(a) = (uint32_t)(x | y); break;
                    case 0xdf: R(a) = (uint32_t)(x ^ y); break;
                    case 0xe0: R(a) = ((uint32_t)x << (y & 31)); break;
                    case 0xe1: R(a) = (uint32_t)(x >> (y & 31)); break;
                    case 0xe2: R(a) = (uint32_t)x >> (y & 31); break;
                }
                NEXT(2);
                break;
            }
            default:
                fprintf(stderr,
                        DEX_TAG "%s.%s%s: opcode 0x%02x at %u is not implemented (an unused opcode; "
                                "MethodHandle and a DEX loaded at run time are not executed either)\n",
                        m->owner ? m->owner->name : "?", m->name, m->sig, op, pc0);
                throwNew(env, "java/lang/UnsupportedOperationException", "Dalvik opcode");
                if (handlePending(f, env) < 0) {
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
    rc = -1;
done:
    return rc;
}
/* ── DEX-to-native baseline JIT ────────────────────────────────────────
 * dexvm started as an interpreter only. This compiles a method's DEX
 * bytecode into native machine code the first time it runs: moves, consts,
 * integer arithmetic, branches and returns are emitted inline, and the
 * operations that touch the Java environment (fields, arrays, invokes,
 * object construction, exceptions, string/class constants) call the same C
 * helpers the interpreter uses, with the frame in memory. Any instruction
 * without a native form runs one step through the interpreter loop
 * (execLoop with maxSteps=1) and, if it moved the pc (a switch target or a
 * caught exception), the JIT bails and the interpreter finishes the method
 * from there. A method that cannot be compiled stays interpreted.
 *
 * Two backends share the same compiler: x86-64 (Windows x64 and SysV) and
 * AArch64 (the TrimUI Smart Pro). Executable pages are allocated W^X:
 * written read-write, then made read-execute, with the instruction cache
 * flushed on AArch64.
 */
typedef struct JitCtx {
    void *env;
    DexMethod *m;
    Frame *f;
    ApakJValue *out;
    const uint16_t *cu;
} JitCtx;

#define JIT_CONTINUE 0
#define JIT_BAIL 1
#define JIT_DONE 2
#define JIT_EXC (-1)

static size_t g_jitMethods;
static size_t g_jitCalls;
static size_t g_jitFallbacks;
static size_t g_jitAhead;
static size_t g_jitAheadCalls;
static size_t g_jitCodeBytes;
static __thread int g_jitLooking;
static pthread_mutex_t g_jitMu = PTHREAD_MUTEX_INITIALIZER;

static const uint8_t kDexWidth[256] = {
    /* 0x00 */ 1,1,2,3,1,2,3,1,2,3,1,1,1,1,1,1,
    /* 0x10 */ 1,1,1,2,3,2,2,3,5,2,2,3,2,1,1,2,
    /* 0x20 */ 2,1,2,2,3,3,3,1,1,2,3,3,3,2,2,2,
    /* 0x30 */ 2,2,2,2,2,2,2,2,2,2,2,2,2,2,1,1,
    /* 0x40 */ 1,1,1,1,2,2,2,2,2,2,2,2,2,2,2,2,
    /* 0x50 */ 2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,
    /* 0x60 */ 2,2,2,2,2,2,2,2,2,2,2,2,2,2,3,3,
    /* 0x70 */ 3,3,3,1,3,3,3,3,3,1,1,1,1,1,1,1,
    /* 0x80 */ 1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,
    /* 0x90 */ 2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,
    /* 0xa0 */ 2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,
    /* 0xb0 */ 1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,
    /* 0xc0 */ 1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,
    /* 0xd0 */ 2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,
    /* 0xe0 */ 2,2,2,1,1,1,1,1,1,1,1,1,1,1,1,1,
    /* 0xf0 */ 1,1,1,1,1,1,1,1,1,1,4,4,3,3,2,2
};

/* ── single-step helpers ─────────────────────────────────────────────── */

static int jitOpStep(JitCtx *ctx, uint32_t pc) {
    Frame *f = ctx->f;
    int r;
    f->pc = pc;
    r = execLoop(ctx->env, ctx->m, f, ctx->out, ctx->cu, 1);
    if (r == 0) return JIT_DONE;
    if (r < 0) return JIT_EXC;
    {
        uint8_t op = (uint8_t)(ctx->cu[pc] & 0xff);
        uint32_t w = kDexWidth[op] ? kDexWidth[op] : 1;
        if (f->pc == pc + w) return JIT_CONTINUE;
    }
    return JIT_BAIL;
}

static int jitPending(Frame *f, void *env, uint32_t pc) {
    int h;
    f->pc = pc;
    h = handlePending(f, env);
    if (h < 0) return JIT_EXC;
    if (h > 0) return JIT_BAIL;
    return JIT_CONTINUE;
}

static int jitOpConst(JitCtx *ctx, uint32_t pc) {
    Frame *f = ctx->f;
    void *env = ctx->env;
    DexMethod *m = ctx->m;
    const uint16_t *cu = ctx->cu;
    uint32_t u0 = cu[pc];
    int op = u0 & 0xff;
    uint32_t a = u0 >> 8;
    if (op == 0x1a) {
        const char *s = dexString(m->file, cu[pc + 1]);
        f->r[a] = s ? (uint64_t)(uintptr_t)jniString(env, s) : 0;
        f->pc = pc + 2;
    } else if (op == 0x1b) {
        uint32_t idx = (uint32_t)cu[pc + 1] | ((uint32_t)cu[pc + 2] << 16);
        const char *s = dexString(m->file, idx);
        f->r[a] = s ? (uint64_t)(uintptr_t)jniString(env, s) : 0;
        f->pc = pc + 3;
    } else {
        const char *d = dexType(m->file, cu[pc + 1]);
        const char *n = d ? classNameOf(d) : NULL;
        f->r[a] = n ? (uint64_t)(uintptr_t)jcFind(env, n) : 0;
        f->pc = pc + 2;
    }
    return JIT_CONTINUE;
}

static int jitOpType(JitCtx *ctx, uint32_t pc) {
    Frame *f = ctx->f;
    void *env = ctx->env;
    DexMethod *m = ctx->m;
    const uint16_t *cu = ctx->cu;
    uint32_t u0 = cu[pc];
    int op = u0 & 0xff;
    if (op == 0x1f) {
        uint32_t a = u0 >> 8;
        const char *d = dexType(m->file, cu[pc + 1]);
        const char *n = d ? classNameOf(d) : NULL;
        void *o = (void *)(uintptr_t)f->r[a];
        if (o && n) {
            void *c = jcFind(env, n);
            if (c && !jniIsA(env, o, c)) {
                throwNew(env, "java/lang/ClassCastException", n);
                return jitPending(f, env, pc);
            }
        }
        f->pc = pc + 2;
    } else {
        uint32_t a = (u0 >> 8) & 0xf, b = u0 >> 12;
        const char *d = dexType(m->file, cu[pc + 1]);
        const char *n = d ? classNameOf(d) : NULL;
        void *o = (void *)(uintptr_t)f->r[b];
        void *c = n ? jcFind(env, n) : NULL;
        f->r[a] = (o && c && jniIsA(env, o, c)) ? 1 : 0;
        f->pc = pc + 2;
    }
    return JIT_CONTINUE;
}

static int jitOpNew(JitCtx *ctx, uint32_t pc) {
    Frame *f = ctx->f;
    void *env = ctx->env;
    DexMethod *m = ctx->m;
    const uint16_t *cu = ctx->cu;
    uint32_t u0 = cu[pc];
    uint32_t a = u0 >> 8;
    const char *d = dexType(m->file, cu[pc + 1]);
    const char *n = d ? classNameOf(d) : NULL;
    void *c;
    if (!n) {
        f->r[a] = 0;
        f->pc = pc + 2;
        return JIT_CONTINUE;
    }
    ensureInit(env, findClassModel(n));
    if (excCheck(env)) return jitPending(f, env, pc);
    c = jcFind(env, n);
    if (!c) {
        ApakJObject *ph = apak_jniNewInstance(n);
        if (ph) {
            f->r[a] = (uint64_t)(uintptr_t)ph;
            f->pc = pc + 2;
            return JIT_CONTINUE;
        }
        {
            char why[320];
            snprintf(why, sizeof why, "no class %s for new-instance", n);
            throwNew(env, "java/lang/NoClassDefFoundError", why);
            return jitPending(f, env, pc);
        }
    }
    f->r[a] = (uint64_t)(uintptr_t)JFF(env, J_AllocObject, FnAlloc, env, c);
    f->pc = pc + 2;
    return JIT_CONTINUE;
}

static int jitOpArray(JitCtx *ctx, uint32_t pc) {
    Frame *f = ctx->f;
    void *env = ctx->env;
    DexMethod *m = ctx->m;
    const uint16_t *cu = ctx->cu;
    uint32_t u0 = cu[pc];
    int op = u0 & 0xff;
    if (op == 0x21) {
        uint32_t a = (u0 >> 8) & 0xf, b = u0 >> 12;
        void *o = (void *)(uintptr_t)f->r[b];
        int32_t len = 0;
        char et = 0;
        if (!o) {
            throwNew(env, "java/lang/NullPointerException", "array-length of a null array");
            return jitPending(f, env, pc);
        }
        apak_jniArrayData((ApakJObject *)o, &len, &et);
        f->r[a] = (uint32_t)len;
        f->pc = pc + 1;
        return JIT_CONTINUE;
    }
    if (op == 0x23) {
        uint32_t a = (u0 >> 8) & 0xf, b = u0 >> 12;
        const char *d = dexType(m->file, cu[pc + 1]);
        int32_t len = (int32_t)(uint32_t)f->r[b];
        void *arr = newArrayFor(env, d, len);
        if (!arr && !excCheck(env)) throwNew(env, "java/lang/IllegalArgumentException", "array type");
        if (excCheck(env)) return jitPending(f, env, pc);
        f->r[a] = (uint64_t)(uintptr_t)arr;
        f->pc = pc + 2;
        return JIT_CONTINUE;
    }
    if (op >= 0x44 && op <= 0x4a) {
        uint32_t a = u0 >> 8, b = cu[pc + 1] & 0xff, c = cu[pc + 1] >> 8;
        uint64_t v = 0;
        char et = 0;
        if (arrayGet(env, (void *)(uintptr_t)f->r[b], (int32_t)(uint32_t)f->r[c], &et, &v) != 0)
            return jitPending(f, env, pc);
        if (op == 0x45) wideSet(f->r, (int)a, v);
        else if (op == 0x46) f->r[a] = v;
        else f->r[a] = (uint32_t)v;
        f->pc = pc + 2;
        return JIT_CONTINUE;
    }
    {
        uint32_t a = u0 >> 8, b = cu[pc + 1] & 0xff, c = cu[pc + 1] >> 8;
        uint64_t v = (op == 0x4c) ? wideGet(f->r, (int)a) : f->r[a];
        if (arrayPut(env, (void *)(uintptr_t)f->r[b], (int32_t)(uint32_t)f->r[c], v) != 0)
            return jitPending(f, env, pc);
        f->pc = pc + 2;
        return JIT_CONTINUE;
    }
}

static int jitOpField(JitCtx *ctx, uint32_t pc) {
    Frame *f = ctx->f;
    void *env = ctx->env;
    DexMethod *m = ctx->m;
    const uint16_t *cu = ctx->cu;
    uint32_t u0 = cu[pc];
    int op = u0 & 0xff;
    uint32_t fidx = cu[pc + 1];
    DexField *fd;
    ApakJValue v;
    if (fidx >= m->file->nfields) {
        f->pc = pc + 2;
        return JIT_CONTINUE;
    }
    fd = &m->file->fields[fidx];
    if (op >= 0x52 && op <= 0x5f) {
        uint32_t a = (u0 >> 8) & 0xf, b = u0 >> 12;
        void *o = (void *)(uintptr_t)f->r[b];
        if (!o) {
            char why[160];
            snprintf(why, sizeof why, "%s of field %s on null", op <= 0x58 ? "read" : "write",
                     fd->name ? fd->name : "?");
            throwNew(env, "java/lang/NullPointerException", why);
            return jitPending(f, env, pc);
        }
        if (op <= 0x58) {
            fieldRead(env, o, fd, 0, &v);
            switch (op) {
                case 0x53: wideSet(f->r, (int)a, (uint64_t)v.j); break;
                case 0x54: f->r[a] = (uint64_t)(uintptr_t)v.l; break;
                case 0x55: f->r[a] = v.z ? 1 : 0; break;
                case 0x56: f->r[a] = (uint32_t)(int32_t)v.b; break;
                case 0x57: f->r[a] = (uint32_t)v.c; break;
                case 0x58: f->r[a] = (uint32_t)(int32_t)v.s; break;
                default: f->r[a] = (uint32_t)v.i; break;
            }
        } else {
            memset(&v, 0, sizeof v);
            switch (op) {
                case 0x5a: v.j = (int64_t)wideGet(f->r, (int)a); break;
                case 0x5b: v.l = (void *)(uintptr_t)f->r[a]; break;
                case 0x5c: v.z = (uint8_t)f->r[a]; break;
                case 0x5d: v.b = (int8_t)f->r[a]; break;
                case 0x5e: v.c = (uint16_t)f->r[a]; break;
                case 0x5f: v.s = (int16_t)f->r[a]; break;
                default: v.i = (int32_t)f->r[a]; break;
            }
            fieldWrite(env, o, fd, 0, &v);
        }
        f->pc = pc + 2;
        return JIT_CONTINUE;
    }
    {
        uint32_t a = u0 >> 8;
        if (!fd->owner) fd->owner = findFieldOwner(findClassModel(fd->cls), fd->name, fd->type);
        ensureInit(env, fd->owner);
        if (excCheck(env)) return jitPending(f, env, pc);
        if (op <= 0x66) {
            fieldRead(env, NULL, fd, 1, &v);
            switch (op) {
                case 0x61: wideSet(f->r, (int)a, (uint64_t)v.j); break;
                case 0x62: f->r[a] = (uint64_t)(uintptr_t)v.l; break;
                case 0x63: f->r[a] = v.z ? 1 : 0; break;
                case 0x64: f->r[a] = (uint32_t)(int32_t)v.b; break;
                case 0x65: f->r[a] = (uint32_t)v.c; break;
                case 0x66: f->r[a] = (uint32_t)(int32_t)v.s; break;
                default: f->r[a] = (uint32_t)v.i; break;
            }
        } else {
            memset(&v, 0, sizeof v);
            switch (op) {
                case 0x68: v.j = (int64_t)wideGet(f->r, (int)a); break;
                case 0x69: v.l = (void *)(uintptr_t)f->r[a]; break;
                case 0x6a: v.z = (uint8_t)f->r[a]; break;
                case 0x6b: v.b = (int8_t)f->r[a]; break;
                case 0x6c: v.c = (uint16_t)f->r[a]; break;
                case 0x6d: v.s = (int16_t)f->r[a]; break;
                default: v.i = (int32_t)f->r[a]; break;
            }
            fieldWrite(env, NULL, fd, 1, &v);
        }
        f->pc = pc + 2;
        return JIT_CONTINUE;
    }
}

static int jitOpInvoke(JitCtx *ctx, uint32_t pc) {
    Frame *f = ctx->f;
    void *env = ctx->env;
    DexMethod *m = ctx->m;
    const uint16_t *cu = ctx->cu;
    uint32_t u0 = cu[pc];
    int op = u0 & 0xff;
    uint16_t regs[256];
    int kind, count, k, h;
    uint32_t midx = cu[pc + 1];
    if (op >= 0x6e && op <= 0x72) {
        uint32_t w = cu[pc + 2];
        kind = (op == 0x6e || op == 0x72) ? 0 : (op == 0x6f ? 1 : (op == 0x70 ? 1 : 2));
        count = (int)((u0 >> 12) & 0xf);
        if (count > 5) {
            throwNew(env, "java/lang/VerifyError", "invoke 35c count");
            return jitPending(f, env, pc);
        }
        regs[0] = w & 0xf;
        regs[1] = (w >> 4) & 0xf;
        regs[2] = (w >> 8) & 0xf;
        regs[3] = (w >> 12) & 0xf;
        regs[4] = (u0 >> 8) & 0xf;
    } else {
        uint16_t first = cu[pc + 2];
        kind = (op == 0x74 || op == 0x78) ? 0 : (op == 0x75 ? 1 : (op == 0x76 ? 1 : 2));
        count = (int)(u0 >> 8);
        if ((uint32_t)(first + count) > m->registers) {
            badRegister(env, m, (uint8_t)op, pc);
            return jitPending(f, env, pc);
        }
        for (k = 0; k < count && k < 256; k++) regs[k] = (uint16_t)(first + k);
        if (count > 256) count = 256;
    }
    if (invokeDex(f, env, kind, midx, regs, count) != 0) {
        h = jitPending(f, env, pc);
        if (h != JIT_CONTINUE) return h;
        throwNew(env, "java/lang/VerifyError", "invoke failed without an exception");
        return JIT_EXC;
    }
    h = jitPending(f, env, pc);
    if (h != JIT_CONTINUE) return h;
    f->pc = pc + 3;
    return JIT_CONTINUE;
}

static int jitOpThrow(JitCtx *ctx, uint32_t pc) {
    Frame *f = ctx->f;
    void *env = ctx->env;
    const uint16_t *cu = ctx->cu;
    uint32_t u0 = cu[pc];
    void *o = (void *)(uintptr_t)f->r[u0 >> 8];
    int h;
    if (!o) throwNew(env, "java/lang/NullPointerException", "throw of a null exception");
    else JFF(env, J_Throw, FnThrow, env, o);
    f->pc = pc;
    h = handlePending(f, env);
    if (h < 0) return JIT_EXC;
    if (h > 0) return JIT_BAIL;
    return JIT_CONTINUE;
}

/* ── machine-code buffer and shared emitter API ──────────────────────── */

typedef struct JitFix {
    size_t pos;          /* offset of the 4-byte/word displacement field */
    uint32_t target;     /* DEX pc, or 0xffffffff for the epilogue */
    int kind;            /* 0 = pc target, 1 = epilogue */
} JitFix;

typedef struct JitAsm {
    uint8_t *buf;
    size_t len, cap;
    int oom;
    uint32_t *pcOff;
    uint32_t epilogueOff;
    JitFix *fix;
    int nfix, capfix;
    uint32_t insnsSize;
} JitAsm;

static void jaGrow(JitAsm *a, size_t need) {
    if (a->oom) return;
    if (a->len + need <= a->cap) return;
    {
        size_t cap = a->cap ? a->cap * 2 : 4096;
        uint8_t *nb;
        while (cap < a->len + need) cap *= 2;
        nb = (uint8_t *)realloc(a->buf, cap);
        if (!nb) { a->oom = 1; return; }
        a->buf = nb;
        a->cap = cap;
    }
}
static void jaByte(JitAsm *a, uint8_t b) {
    jaGrow(a, 1);
    if (!a->oom) a->buf[a->len++] = b;
}
static void jaWord(JitAsm *a, uint32_t w) {
    jaByte(a, (uint8_t)(w & 0xff));
    jaByte(a, (uint8_t)((w >> 8) & 0xff));
    jaByte(a, (uint8_t)((w >> 16) & 0xff));
    jaByte(a, (uint8_t)((w >> 24) & 0xff));
}
static void jaQword(JitAsm *a, uint64_t q) {
    jaWord(a, (uint32_t)q);
    jaWord(a, (uint32_t)(q >> 32));
}
static void jaAddFix(JitAsm *a, size_t pos, uint32_t target, int kind) {
    if (a->nfix == a->capfix) {
        int cap = a->capfix ? a->capfix * 2 : 64;
        JitFix *nf = (JitFix *)realloc(a->fix, (size_t)cap * sizeof *nf);
        if (!nf) { a->oom = 1; return; }
        a->fix = nf;
        a->capfix = cap;
    }
    a->fix[a->nfix].pos = pos;
    a->fix[a->nfix].target = target;
    a->fix[a->nfix].kind = kind;
    a->nfix++;
}

/* The binop kinds jitEmitInsn passes to the backend's jaBinOp32: shared
 * by the x86-64 and aarch64 backends. */
enum { JOP_ADD = 1, JOP_SUB, JOP_RSUB, JOP_MUL, JOP_AND, JOP_OR, JOP_XOR, JOP_SHL, JOP_SHR, JOP_USHR };
#if defined(__x86_64__) || defined(_M_X64)
/* ── x86-64 backend ──────────────────────────────────────────────────── */
enum { XRAX = 0, XRCX = 1, XRDX = 2, XRBX = 3, XRSP = 4, XRBP = 5, XRSI = 6, XRDI = 7,
       XR8 = 8, XR9 = 9, XR10 = 10, XR11 = 11, XR12 = 12, XR13 = 13, XR14 = 14, XR15 = 15 };
enum { XCC_E = 4, XCC_NE = 5, XCC_L = 12, XCC_GE = 13, XCC_LE = 14, XCC_G = 15 };
#if defined(_WIN32)
#define X64_ARG0 XRCX
#define X64_ARG1 XRDX
#else
#define X64_ARG0 XRDI
#define X64_ARG1 XRSI
#endif

static void x64Rex(JitAsm *a, int w, int r, int x, int b) {
    uint8_t rex = (uint8_t)(0x40 | (w ? 8 : 0) | (r ? 4 : 0) | (x ? 2 : 0) | (b ? 1 : 0));
    if (rex != 0x40) jaByte(a, rex);
}
static void x64OpReg(JitAsm *a, int w, uint8_t op, int reg, int rm) {
    x64Rex(a, w, reg >= 8, 0, rm >= 8);
    jaByte(a, op);
    jaByte(a, (uint8_t)(0xc0 | ((reg & 7) << 3) | (rm & 7)));
}
static void x64OpMem(JitAsm *a, int w, uint8_t op, int reg, int base, int32_t disp) {
    x64Rex(a, w, reg >= 8, 0, base >= 8);
    jaByte(a, op);
    jaByte(a, (uint8_t)(0x80 | ((reg & 7) << 3) | (base & 7)));
    jaWord(a, (uint32_t)disp);
}
static void x64OpMemImm8(JitAsm *a, int w, int ext, int base, int32_t disp, uint8_t imm) {
    x64Rex(a, w, 0, 0, base >= 8);
    jaByte(a, 0x83);
    jaByte(a, (uint8_t)(0x80 | ((ext & 7) << 3) | (base & 7)));
    jaWord(a, (uint32_t)disp);
    jaByte(a, imm);
}
static void x64MovImm64(JitAsm *a, int reg, uint64_t v) {
    x64Rex(a, 1, 0, 0, reg >= 8);
    jaByte(a, (uint8_t)(0xb8 + (reg & 7)));
    jaQword(a, v);
}
static void x64MovImm32(JitAsm *a, int reg, uint32_t v) {
    x64Rex(a, 0, 0, 0, reg >= 8);
    jaByte(a, (uint8_t)(0xb8 + (reg & 7)));
    jaWord(a, v);
}
static void x64JmpPc(JitAsm *a, uint32_t target) {
    jaByte(a, 0xe9);
    jaAddFix(a, a->len, target, 0);
    jaWord(a, 0);
}
static void x64JccPc(JitAsm *a, int cc, uint32_t target) {
    jaByte(a, 0x0f);
    jaByte(a, (uint8_t)(0x80 | cc));
    jaAddFix(a, a->len, target, 0);
    jaWord(a, 0);
}
static void x64JmpEpi(JitAsm *a) {
    jaByte(a, 0xe9);
    jaAddFix(a, a->len, 0, 1);
    jaWord(a, 0);
}
static void x64JccEpi(JitAsm *a, int cc) {
    jaByte(a, 0x0f);
    jaByte(a, (uint8_t)(0x80 | cc));
    jaAddFix(a, a->len, 0, 1);
    jaWord(a, 0);
}
static void x64Push(JitAsm *a, int reg) {
    if (reg >= 8) jaByte(a, 0x41);
    jaByte(a, (uint8_t)(0x50 + (reg & 7)));
}
static void x64Pop(JitAsm *a, int reg) {
    if (reg >= 8) jaByte(a, 0x41);
    jaByte(a, (uint8_t)(0x58 + (reg & 7)));
}
/* mov r32, [r15 + v*8] */
static void x64LoadCell32(JitAsm *a, int reg, uint32_t v) {
    x64OpMem(a, 0, 0x8b, reg, XR15, (int32_t)(v * 8));
}
static void x64LoadCell64(JitAsm *a, int reg, uint32_t v) {
    x64OpMem(a, 1, 0x8b, reg, XR15, (int32_t)(v * 8));
}
static void x64StoreCell64(JitAsm *a, uint32_t v, int reg) {
    x64OpMem(a, 1, 0x89, reg, XR15, (int32_t)(v * 8));
}
static void x64StoreCell32(JitAsm *a, uint32_t v, int reg) {
    x64OpMem(a, 0, 0x89, reg, XR15, (int32_t)(v * 8));
}

static void jaPrologue(JitAsm *a) {
    x64Push(a, XRBP);
    x64Push(a, XRBX);
    x64Push(a, XR13);
    x64Push(a, XR15);
    jaByte(a, 0x48); jaByte(a, 0x83); jaByte(a, 0xec); jaByte(a, 72);
    x64OpReg(a, 1, 0x89, X64_ARG0, XRBX); /* mov rbx, arg0 */
    x64OpMem(a, 1, 0x8b, XRBP, XRBX, (int32_t)offsetof(JitCtx, f));
    x64OpMem(a, 1, 0x8b, XR13, XRBX, (int32_t)offsetof(JitCtx, out));
    x64OpMem(a, 1, 0x8b, XR15, XRBP, (int32_t)offsetof(Frame, r));
}
static void jaEpilogue(JitAsm *a) {
    jaByte(a, 0x48); jaByte(a, 0x83); jaByte(a, 0xc4); jaByte(a, 72);
    x64Pop(a, XR15);
    x64Pop(a, XR13);
    x64Pop(a, XRBX);
    x64Pop(a, XRBP);
    jaByte(a, 0xc3);
}
static void jaMovCell(JitAsm *a, uint32_t dst, uint32_t src) {
    x64LoadCell64(a, XRAX, src);
    x64StoreCell64(a, dst, XRAX);
}
static void jaMovWide(JitAsm *a, uint32_t dst, uint32_t src) {
    x64LoadCell32(a, XRAX, src);
    x64LoadCell32(a, XRCX, src + 1);
    x64StoreCell64(a, dst, XRAX);
    x64StoreCell64(a, dst + 1, XRCX);
}
static void jaConst32(JitAsm *a, uint32_t dst, uint32_t v) {
    x64MovImm32(a, XRAX, v);
    x64StoreCell64(a, dst, XRAX);
}
static void jaConst64(JitAsm *a, uint32_t dst, uint64_t v) {
    x64MovImm32(a, XRAX, (uint32_t)v);
    x64StoreCell64(a, dst, XRAX);
    x64MovImm32(a, XRAX, (uint32_t)(v >> 32));
    x64StoreCell64(a, dst + 1, XRAX);
}
static void jaMoveResult32(JitAsm *a, uint32_t dst) {
    x64OpMem(a, 0, 0x8b, XRAX, XRBP, (int32_t)offsetof(Frame, result));
    x64StoreCell64(a, dst, XRAX);
    x64OpMemImm8(a, 0, 7, XRBP, (int32_t)offsetof(Frame, hasResult), 0);
}
static void jaMoveResult64(JitAsm *a, uint32_t dst) {
    x64OpMem(a, 1, 0x8b, XRAX, XRBP, (int32_t)offsetof(Frame, result));
    x64OpReg(a, 0, 0x89, XRAX, XRCX); /* mov ecx, eax (low half, zero-extended) */
    x64StoreCell64(a, dst, XRCX);
    x64OpReg(a, 1, 0xc1, 5, XRAX); jaByte(a, 32); /* shr rax, 32 */
    x64StoreCell64(a, dst + 1, XRAX);
    x64OpMemImm8(a, 0, 7, XRBP, (int32_t)offsetof(Frame, hasResult), 0);
}
static void jaMoveResultObj(JitAsm *a, uint32_t dst) {
    x64OpMem(a, 1, 0x8b, XRAX, XRBP, (int32_t)offsetof(Frame, result));
    x64StoreCell64(a, dst, XRAX);
    x64OpMemImm8(a, 0, 7, XRBP, (int32_t)offsetof(Frame, hasResult), 0);
}
static void jaMoveException(JitAsm *a, uint32_t dst) {
    x64OpMem(a, 1, 0x8b, XRAX, XRBP, (int32_t)offsetof(Frame, exception));
    x64StoreCell64(a, dst, XRAX);
    x64MovImm32(a, XRAX, 0);
    x64OpMem(a, 1, 0x89, XRAX, XRBP, (int32_t)offsetof(Frame, exception));
}
static void jaReturnVoid(JitAsm *a) {
    x64OpReg(a, 0, 0x31, XRAX, XRAX);
    x64JmpEpi(a);
}
static void jaReturn32(JitAsm *a, uint32_t reg) {
    x64LoadCell32(a, XRAX, reg);
    x64OpMem(a, 0, 0x89, XRAX, XR13, 0);
    x64OpReg(a, 0, 0x31, XRAX, XRAX);
    x64JmpEpi(a);
}
static void jaReturn64(JitAsm *a, uint32_t reg) {
    x64LoadCell32(a, XRAX, reg);
    x64LoadCell32(a, XRCX, reg + 1);
    x64OpReg(a, 1, 0xc1, 4, XRCX); jaByte(a, 32); /* shl rcx, 32 */
    x64OpReg(a, 1, 0x09, XRCX, XRAX);              /* or rax, rcx */
    x64OpMem(a, 1, 0x89, XRAX, XR13, 0);
    x64OpReg(a, 0, 0x31, XRAX, XRAX);
    x64JmpEpi(a);
}
static void jaReturnObj(JitAsm *a, uint32_t reg) {
    x64LoadCell64(a, XRAX, reg);
    x64OpMem(a, 1, 0x89, XRAX, XR13, 0);
    x64OpReg(a, 0, 0x31, XRAX, XRAX);
    x64JmpEpi(a);
}
static void jaGoto(JitAsm *a, uint32_t target) { x64JmpPc(a, target); }
static void jaIf2(JitAsm *a, int op, uint32_t ra, uint32_t rb, uint32_t target) {
    int cc;
    if (op == 0x32 || op == 0x33) {
        x64LoadCell64(a, XRAX, ra);
        x64LoadCell64(a, XRCX, rb);
        x64OpReg(a, 1, 0x39, XRCX, XRAX); /* cmp rax, rcx */
        cc = op == 0x32 ? XCC_E : XCC_NE;
    } else {
        x64LoadCell32(a, XRAX, ra);
        x64LoadCell32(a, XRCX, rb);
        x64OpReg(a, 0, 0x39, XRCX, XRAX); /* cmp eax, ecx */
        cc = op == 0x34 ? XCC_L : op == 0x35 ? XCC_GE : op == 0x36 ? XCC_G : XCC_LE;
    }
    x64JccPc(a, cc, target);
}
static void jaIfZ(JitAsm *a, int op, uint32_t ra, uint32_t target) {
    int cc;
    if (op == 0x38 || op == 0x39) {
        x64OpMemImm8(a, 1, 7, XR15, (int32_t)(ra * 8), 0); /* cmp qword [r15+ra*8], 0 */
        cc = op == 0x38 ? XCC_E : XCC_NE;
    } else {
        x64OpMemImm8(a, 0, 7, XR15, (int32_t)(ra * 8), 0); /* cmp dword [r15+ra*8], 0 */
        cc = op == 0x3a ? XCC_L : op == 0x3b ? XCC_GE : op == 0x3c ? XCC_G : XCC_LE;
    }
    x64JccPc(a, cc, target);
}
static void jaBinOp32(JitAsm *a, int kind, uint32_t dst, uint32_t s1, uint32_t s2, int useImm, int32_t imm) {
    x64LoadCell32(a, XRAX, s1);
    if (kind == JOP_RSUB) {
        x64MovImm32(a, XRCX, (uint32_t)imm);
        x64OpReg(a, 0, 0x29, XRAX, XRCX); /* sub ecx, eax -> ecx = imm - s1 */
        x64StoreCell64(a, dst, XRCX);
        return;
    }
    if (useImm) {
        x64MovImm32(a, XRCX, (uint32_t)imm);
    } else {
        x64LoadCell32(a, XRCX, s2);
    }
    if (kind == JOP_MUL) {
        jaByte(a, 0x0f);
        jaByte(a, 0xaf);
        jaByte(a, (uint8_t)(0xc0 | ((XRAX & 7) << 3) | (XRCX & 7))); /* imul eax, ecx */
    }
    if (kind == JOP_ADD) x64OpReg(a, 0, 0x01, XRCX, XRAX);
    if (kind == JOP_SUB) x64OpReg(a, 0, 0x29, XRCX, XRAX);
    if (kind == JOP_AND) x64OpReg(a, 0, 0x21, XRCX, XRAX);
    else if (kind == JOP_OR) x64OpReg(a, 0, 0x09, XRCX, XRAX);
    else if (kind == JOP_XOR) x64OpReg(a, 0, 0x31, XRCX, XRAX);
    else if (kind == JOP_SHL || kind == JOP_SHR || kind == JOP_USHR) {
        int ext = kind == JOP_SHL ? 4 : kind == JOP_SHR ? 7 : 5;
        if (useImm) {
            jaByte(a, 0xc1);
            jaByte(a, (uint8_t)(0xc0 | (ext << 3) | 0));
            jaByte(a, (uint8_t)(imm & 31));
        } else {
            x64OpReg(a, 0, 0xd3, ext, XRAX);
        }
    }
    x64StoreCell64(a, dst, XRAX);
}
static void jaUnary32(JitAsm *a, int kind, uint32_t dst, uint32_t src) {
    /* kinds: 0 neg, 1 not, 2 int-to-byte, 3 int-to-char, 4 int-to-short */
    if (kind == 0) {
        x64LoadCell32(a, XRAX, src);
        jaByte(a, 0xf7); jaByte(a, 0xd8); /* neg eax */
    } else if (kind == 1) {
        x64LoadCell32(a, XRAX, src);
        jaByte(a, 0xf7); jaByte(a, 0xd0); /* not eax */
    } else {
        x64Rex(a, 0, 0, 0, 1); /* REX.B for r15 base */
        jaByte(a, 0x0f);
        jaByte(a, (uint8_t)(kind == 2 ? 0xbe : kind == 3 ? 0xb7 : 0xbf));
        jaByte(a, (uint8_t)(0x80 | (0 << 3) | 7));
        jaWord(a, (uint32_t)(src * 8));
    }
    x64StoreCell64(a, dst, XRAX);
}
/* int-to-long: sign-extend the 32-bit source into the two-cell wide value. */
static void jaIntToLong(JitAsm *a, uint32_t dst, uint32_t src) {
    x64LoadCell32(a, XRAX, src);
    x64OpReg(a, 0, 0x89, XRAX, XRCX);              /* mov ecx, eax */
    x64StoreCell64(a, dst, XRCX);                  /* low half */
    x64OpReg(a, 0, 0xc1, 7, XRCX); jaByte(a, 31);  /* sar ecx, 31 */
    x64StoreCell64(a, dst + 1, XRCX);              /* high half */
}
/* long-to-int: the low 32 bits of the wide source. */
static void jaLongToInt(JitAsm *a, uint32_t dst, uint32_t src) {
    x64LoadCell32(a, XRAX, src);
    x64StoreCell64(a, dst, XRAX);
}
static void jaHelperCall(JitAsm *a, void *fn, uint32_t pc) {
    x64MovImm64(a, XRAX, (uint64_t)(uintptr_t)fn);
    x64OpReg(a, 1, 0x89, XRBX, X64_ARG0); /* mov arg0, rbx */
    x64MovImm32(a, X64_ARG1, pc);
    x64OpReg(a, 0, 0xff, 2, XRAX); /* call rax */
    x64OpReg(a, 0, 0x85, XRAX, XRAX); /* test eax, eax */
    jaByte(a, 0x0f); jaByte(a, 0x84); /* jz rel32 */
    {
        size_t jz = a->len;
        jaWord(a, 0);
        jaByte(a, 0x83); jaByte(a, 0xf8); jaByte(a, 0x02); /* cmp eax, 2 */
        x64JccEpi(a, XCC_NE);
        x64OpReg(a, 0, 0x31, XRAX, XRAX);
        x64JmpEpi(a);
        {
            int32_t rel = (int32_t)(a->len - (jz + 4));
            a->buf[jz] = (uint8_t)rel; a->buf[jz + 1] = (uint8_t)(rel >> 8);
            a->buf[jz + 2] = (uint8_t)(rel >> 16); a->buf[jz + 3] = (uint8_t)(rel >> 24);
        }
    }
}
static int jaResolve(JitAsm *a) {
    int i;
    for (i = 0; i < a->nfix; i++) {
        size_t dest = a->fix[i].kind == 0 ? (a->fix[i].target < a->insnsSize ? a->pcOff[a->fix[i].target] : 0) : a->epilogueOff;
        int32_t rel;
        if (!dest) return 0;
        rel = (int32_t)((int64_t)dest - (int64_t)(a->fix[i].pos + 4));
        memcpy(a->buf + a->fix[i].pos, &rel, 4);
    }
    return !a->oom;
}
#elif defined(__aarch64__)
/* ── AArch64 backend ─────────────────────────────────────────────────── */
static void a64Emit(JitAsm *a, uint32_t insn) { jaWord(a, insn); }
static uint32_t a64MovReg(int rd, int rm) { return 0xAA0003E0u | ((uint32_t)rm << 16) | (uint32_t)rd; }
static uint32_t a64Movz(int rd, uint32_t imm16, int hw) {
    return 0xD2800000u | ((uint32_t)hw << 21) | ((imm16 & 0xffffu) << 5) | (uint32_t)rd;
}
static uint32_t a64Movk(int rd, uint32_t imm16, int hw) {
    return 0xF2800000u | ((uint32_t)hw << 21) | ((imm16 & 0xffffu) << 5) | (uint32_t)rd;
}
static void a64MovImm64(JitAsm *a, int rd, uint64_t v) {
    int hw;
    for (hw = 0; hw < 4; hw++) {
        uint32_t part = (uint32_t)((v >> (16 * hw)) & 0xffffu);
        if (hw == 0) a64Emit(a, a64Movz(rd, part, 0));
        else if (part) a64Emit(a, a64Movk(rd, part, hw));
    }
}
static uint32_t a64Mem(uint32_t base, int rt, int rn, int32_t off, int is64, int store) {
    uint32_t op = is64 ? (store ? 0xF9000000u : 0xF9400000u) : (store ? 0xB9000000u : 0xB9400000u);
    return op | ((uint32_t)(off / (is64 ? 8 : 4)) & 0x3fffu) << 10 | ((uint32_t)rn << 5) | (uint32_t)rt;
}
/* Load/store [rn + off] with rn = x21 (cells) or x20/x19/x22 (frame/ctx/out). */
static void a64Ldr(JitAsm *a, int rt, int rn, int32_t off, int is64) {
    if (off >= 0 && off < 32760 && (off & 3) == 0) {
        a64Emit(a, a64Mem(0, rt, rn, off, is64, 0));
    } else {
        a64MovImm64(a, 16, (uint64_t)(int64_t)off);
        a64Emit(a, 0x8B100000u | (16u << 16) | ((uint32_t)rn << 5) | 16u); /* add x16, rn, x16 */
        a64Emit(a, a64Mem(0, rt, 16, 0, is64, 0));
    }
}
static void a64Str(JitAsm *a, int rt, int rn, int32_t off, int is64) {
    if (off >= 0 && off < 32760 && (off & 3) == 0) {
        a64Emit(a, a64Mem(0, rt, rn, off, is64, 1));
    } else {
        a64MovImm64(a, 16, (uint64_t)(int64_t)off);
        a64Emit(a, 0x8B100000u | (16u << 16) | ((uint32_t)rn << 5) | 16u);
        a64Emit(a, a64Mem(0, rt, 16, 0, is64, 1));
    }
}
static void a64AddReg32(JitAsm *a, int rd, int rn, int rm) { a64Emit(a, 0x0B000000u | ((uint32_t)rm << 16) | ((uint32_t)rn << 5) | (uint32_t)rd); }
static void a64SubReg32(JitAsm *a, int rd, int rn, int rm) { a64Emit(a, 0x4B000000u | ((uint32_t)rm << 16) | ((uint32_t)rn << 5) | (uint32_t)rd); }
static void a64Mul32(JitAsm *a, int rd, int rn, int rm) { a64Emit(a, 0x1B000000u | ((uint32_t)rm << 16) | (31u << 10) | ((uint32_t)rn << 5) | (uint32_t)rd); }
static void a64And32(JitAsm *a, int rd, int rn, int rm) { a64Emit(a, 0x0A000000u | ((uint32_t)rm << 16) | ((uint32_t)rn << 5) | (uint32_t)rd); }
static void a64Orr32(JitAsm *a, int rd, int rn, int rm) { a64Emit(a, 0x2A000000u | ((uint32_t)rm << 16) | ((uint32_t)rn << 5) | (uint32_t)rd); }
static void a64Eor32(JitAsm *a, int rd, int rn, int rm) { a64Emit(a, 0x4A000000u | ((uint32_t)rm << 16) | ((uint32_t)rn << 5) | (uint32_t)rd); }
static void a64Lslv32(JitAsm *a, int rd, int rn, int rm) { a64Emit(a, 0x1AC02000u | ((uint32_t)rm << 16) | ((uint32_t)rn << 5) | (uint32_t)rd); }
static void a64Lsrv32(JitAsm *a, int rd, int rn, int rm) { a64Emit(a, 0x1AC02400u | ((uint32_t)rm << 16) | ((uint32_t)rn << 5) | (uint32_t)rd); }
static void a64Asrv32(JitAsm *a, int rd, int rn, int rm) { a64Emit(a, 0x1AC02800u | ((uint32_t)rm << 16) | ((uint32_t)rn << 5) | (uint32_t)rd); }
static void a64CmpReg32(JitAsm *a, int rn, int rm) { a64Emit(a, 0x6B00001Fu | ((uint32_t)rm << 16) | ((uint32_t)rn << 5)); }
static void a64CmpReg64(JitAsm *a, int rn, int rm) { a64Emit(a, 0xEB00001Fu | ((uint32_t)rm << 16) | ((uint32_t)rn << 5)); }
static void a64CmpImm32(JitAsm *a, int rn, uint32_t imm) { a64Emit(a, 0x7100001Fu | ((imm & 0xfffu) << 10) | ((uint32_t)rn << 5)); }
static void a64CmpImm64(JitAsm *a, int rn, uint32_t imm) { a64Emit(a, 0xF100001Fu | ((imm & 0xfffu) << 10) | ((uint32_t)rn << 5)); }
static void a64BcondFix(JitAsm *a, int cond, uint32_t target, int kind) {
    a64Emit(a, 0x54000000u | (uint32_t)cond);
    jaAddFix(a, a->len - 4, target, kind);
}
static void a64BFix(JitAsm *a, uint32_t target, int kind) {
    a64Emit(a, 0x14000000u);
    jaAddFix(a, a->len - 4, target, kind);
}
static void a64Uxtw(JitAsm *a, int rd, int rm) { a64Emit(a, 0x2A0003E0u | ((uint32_t)rm << 16) | (uint32_t)rd); }
static void a64LsrImm64(JitAsm *a, int rd, int rn, int shift) {
    a64Emit(a, 0xD3400000u | ((uint32_t)shift << 16) | (63u << 10) | ((uint32_t)rn << 5) | (uint32_t)rd);
}
static void a64Blr(JitAsm *a, int reg) { a64Emit(a, 0xD63F0000u | ((uint32_t)reg << 5)); }
static void a64Ret(JitAsm *a) { a64Emit(a, 0xD65F03C0u); }

static void jaPrologue(JitAsm *a) {
    a64Emit(a, 0xA9BF7BFDu); /* stp x29, x30, [sp, #-16]! */
    a64Emit(a, 0x910003FDu); /* mov x29, sp */
    a64Emit(a, 0xA9BF53F3u); /* stp x19, x20, [sp, #-16]! */
    a64Emit(a, 0xA9BF5BF5u); /* stp x21, x22, [sp, #-16]! */
    a64Emit(a, a64MovReg(19, 0)); /* x19 = ctx */
    a64Ldr(a, 20, 19, (int32_t)offsetof(JitCtx, f), 1);
    a64Ldr(a, 21, 20, (int32_t)offsetof(Frame, r), 1);
    a64Ldr(a, 22, 19, (int32_t)offsetof(JitCtx, out), 1);
}
static void jaEpilogue(JitAsm *a) {
    a64Emit(a, 0xA8C15BF5u); /* ldp x21, x22, [sp], #16 */
    a64Emit(a, 0xA8C153F3u); /* ldp x19, x20, [sp], #16 */
    a64Emit(a, 0xA8C17BFDu); /* ldp x29, x30, [sp], #16 */
    a64Ret(a);
}
static void jaMovCell(JitAsm *a, uint32_t dst, uint32_t src) {
    a64Ldr(a, 9, 21, (int32_t)(src * 8), 1);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
}
static void jaMovWide(JitAsm *a, uint32_t dst, uint32_t src) {
    a64Ldr(a, 9, 21, (int32_t)(src * 8), 0);
    a64Ldr(a, 10, 21, (int32_t)((src + 1) * 8), 0);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
    a64Str(a, 10, 21, (int32_t)((dst + 1) * 8), 1);
}
static void jaConst32(JitAsm *a, uint32_t dst, uint32_t v) {
    a64MovImm64(a, 9, v);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
}
static void jaConst64(JitAsm *a, uint32_t dst, uint64_t v) {
    a64MovImm64(a, 9, (uint32_t)v);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
    a64MovImm64(a, 9, (uint32_t)(v >> 32));
    a64Str(a, 9, 21, (int32_t)((dst + 1) * 8), 1);
}
static void jaMoveResult32(JitAsm *a, uint32_t dst) {
    a64Ldr(a, 9, 20, (int32_t)offsetof(Frame, result), 0);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
    a64MovImm64(a, 9, 0);
    a64Str(a, 9, 20, (int32_t)offsetof(Frame, hasResult), 0);
}
static void jaMoveResult64(JitAsm *a, uint32_t dst) {
    a64Ldr(a, 9, 20, (int32_t)offsetof(Frame, result), 1);
    a64Uxtw(a, 9, 9);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
    a64Ldr(a, 9, 20, (int32_t)offsetof(Frame, result), 1);
    a64LsrImm64(a, 9, 9, 32);
    a64Str(a, 9, 21, (int32_t)((dst + 1) * 8), 1);
    a64MovImm64(a, 9, 0);
    a64Str(a, 9, 20, (int32_t)offsetof(Frame, hasResult), 0);
}
static void jaMoveResultObj(JitAsm *a, uint32_t dst) {
    a64Ldr(a, 9, 20, (int32_t)offsetof(Frame, result), 1);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
    a64MovImm64(a, 9, 0);
    a64Str(a, 9, 20, (int32_t)offsetof(Frame, hasResult), 0);
}
static void jaMoveException(JitAsm *a, uint32_t dst) {
    a64Ldr(a, 9, 20, (int32_t)offsetof(Frame, exception), 1);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
    a64MovImm64(a, 9, 0);
    a64Str(a, 9, 20, (int32_t)offsetof(Frame, exception), 1);
}
static void jaReturnVoid(JitAsm *a) {
    a64Emit(a, 0x52800000u); /* mov w0, #0 */
    a64BFix(a, 0, 1);
}
static void jaReturn32(JitAsm *a, uint32_t reg) {
    a64Ldr(a, 9, 21, (int32_t)(reg * 8), 0);
    a64Str(a, 9, 22, 0, 0);
    a64Emit(a, 0x52800000u);
    a64BFix(a, 0, 1);
}
static void jaReturn64(JitAsm *a, uint32_t reg) {
    a64Ldr(a, 9, 21, (int32_t)(reg * 8), 0);
    a64Ldr(a, 10, 21, (int32_t)((reg + 1) * 8), 0);
    a64Emit(a, 0xAA000000u | (32u << 10) | ((uint32_t)10 << 16) | (9u << 5) | 9u); /* orr x9, x9, x10, lsl #32 */
    a64Str(a, 9, 22, 0, 1);
    a64Emit(a, 0x52800000u);
    a64BFix(a, 0, 1);
}
static void jaReturnObj(JitAsm *a, uint32_t reg) {
    a64Ldr(a, 9, 21, (int32_t)(reg * 8), 1);
    a64Str(a, 9, 22, 0, 1);
    a64Emit(a, 0x52800000u);
    a64BFix(a, 0, 1);
}
static void jaGoto(JitAsm *a, uint32_t target) { a64BFix(a, target, 0); }
static void jaIf2(JitAsm *a, int op, uint32_t ra, uint32_t rb, uint32_t target) {
    int cond;
    if (op == 0x32 || op == 0x33) {
        a64Ldr(a, 9, 21, (int32_t)(ra * 8), 1);
        a64Ldr(a, 10, 21, (int32_t)(rb * 8), 1);
        a64CmpReg64(a, 9, 10);
        cond = op == 0x32 ? 0 : 1;
    } else {
        a64Ldr(a, 9, 21, (int32_t)(ra * 8), 0);
        a64Ldr(a, 10, 21, (int32_t)(rb * 8), 0);
        a64CmpReg32(a, 9, 10);
        cond = op == 0x34 ? 11 : op == 0x35 ? 10 : op == 0x36 ? 12 : 13;
    }
    a64BcondFix(a, cond, target, 0);
}
static void jaIfZ(JitAsm *a, int op, uint32_t ra, uint32_t target) {
    int cond;
    if (op == 0x38 || op == 0x39) {
        a64Ldr(a, 9, 21, (int32_t)(ra * 8), 1);
        a64CmpImm64(a, 9, 0);
        cond = op == 0x38 ? 0 : 1;
    } else {
        a64Ldr(a, 9, 21, (int32_t)(ra * 8), 0);
        a64CmpImm32(a, 9, 0);
        cond = op == 0x3a ? 11 : op == 0x3b ? 10 : op == 0x3c ? 12 : 13;
    }
    a64BcondFix(a, cond, target, 0);
}
static void jaBinOp32(JitAsm *a, int kind, uint32_t dst, uint32_t s1, uint32_t s2, int useImm, int32_t imm) {
    a64Ldr(a, 9, 21, (int32_t)(s1 * 8), 0);
    if (kind == JOP_RSUB) {
        a64MovImm64(a, 10, (uint32_t)imm);
        a64SubReg32(a, 9, 10, 9);
        a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
        return;
    }
    if (useImm) a64MovImm64(a, 10, (uint32_t)imm);
    else a64Ldr(a, 10, 21, (int32_t)(s2 * 8), 0);
    switch (kind) {
        case JOP_ADD: a64AddReg32(a, 9, 9, 10); break;
        case JOP_SUB: a64SubReg32(a, 9, 9, 10); break;
        case JOP_MUL: a64Mul32(a, 9, 9, 10); break;
        case JOP_AND: a64And32(a, 9, 9, 10); break;
        case JOP_OR: a64Orr32(a, 9, 9, 10); break;
        case JOP_XOR: a64Eor32(a, 9, 9, 10); break;
        case JOP_SHL: a64Lslv32(a, 9, 9, 10); break;
        case JOP_SHR: a64Asrv32(a, 9, 9, 10); break;
        default: a64Lsrv32(a, 9, 9, 10); break;
    }
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
}
static void jaUnary32(JitAsm *a, int kind, uint32_t dst, uint32_t src) {
    a64Ldr(a, 9, 21, (int32_t)(src * 8), 0);
    if (kind == 0) a64Emit(a, 0x4B0003E0u | (9u << 16) | 9u); /* neg w9, w9 */
    else if (kind == 1) a64Emit(a, 0x2A2003E0u | (9u << 16) | 9u); /* mvn w9, w9 */
    else if (kind == 2) a64Emit(a, 0x13001C00u | (9u << 5) | 9u); /* sxtb w9, w9 */
    else if (kind == 3) a64Emit(a, 0x53003C00u | (9u << 5) | 9u); /* uxth w9, w9 */
    else a64Emit(a, 0x13003C00u | (9u << 5) | 9u); /* sxth w9, w9 */
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
}
/* int-to-long: sign-extend the 32-bit source into the two-cell wide value. */
static void jaIntToLong(JitAsm *a, uint32_t dst, uint32_t src) {
    a64Ldr(a, 9, 21, (int32_t)(src * 8), 0);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);          /* low half, upper zero */
    a64Emit(a, 0x131F7C00u | (9u << 5) | 9u);         /* asr w9, w9, #31 */
    a64Str(a, 9, 21, (int32_t)((dst + 1) * 8), 1);    /* high half */
}
/* long-to-int: the low 32 bits of the wide source. */
static void jaLongToInt(JitAsm *a, uint32_t dst, uint32_t src) {
    a64Ldr(a, 9, 21, (int32_t)(src * 8), 0);
    a64Str(a, 9, 21, (int32_t)(dst * 8), 1);
}
static void jaHelperCall(JitAsm *a, void *fn, uint32_t pc) {
    a64MovImm64(a, 16, (uint64_t)(uintptr_t)fn);
    a64Emit(a, a64MovReg(0, 19)); /* x0 = ctx */
    a64MovImm64(a, 1, pc);        /* w1 = pc */
    a64Blr(a, 16);
    {
        size_t cbz = a->len;
        a64Emit(a, 0x34000000u); /* cbz w0, cont */
        a64CmpImm32(a, 0, 2);
        a64BcondFix(a, 1, 0, 1); /* b.ne epilogue */
        a64Emit(a, 0x52800000u); /* mov w0, #0 */
        a64BFix(a, 0, 1);
        {
            int32_t off = (int32_t)((int64_t)a->len - (int64_t)cbz) >> 2;
            uint32_t insn = 0x34000000u | (((uint32_t)off & 0x7ffffu) << 5);
            memcpy(a->buf + cbz, &insn, 4);
        }
    }
}
static int jaResolve(JitAsm *a) {
    int i;
    for (i = 0; i < a->nfix; i++) {
        size_t dest = a->fix[i].kind == 0 ? (a->fix[i].target < a->insnsSize ? a->pcOff[a->fix[i].target] : 0) : a->epilogueOff;
        int32_t off;
        uint32_t insn;
        if (!dest) return 0;
        off = (int32_t)(((int64_t)dest - (int64_t)a->fix[i].pos) >> 2);
        memcpy(&insn, a->buf + a->fix[i].pos, 4);
        if ((insn & 0xFC000000u) == 0x14000000u) {
            insn = (insn & 0xFC000000u) | ((uint32_t)off & 0x03ffffffu);
        } else {
            insn = (insn & 0xFF00001Fu) | (((uint32_t)off & 0x7ffffu) << 5);
        }
        memcpy(a->buf + a->fix[i].pos, &insn, 4);
    }
    return !a->oom;
}
#else
static void jaPrologue(JitAsm *a) { (void)a; }
static void jaEpilogue(JitAsm *a) { (void)a; }
static void jaMovCell(JitAsm *a, uint32_t d, uint32_t s) { (void)a; (void)d; (void)s; }
static void jaMovWide(JitAsm *a, uint32_t d, uint32_t s) { (void)a; (void)d; (void)s; }
static void jaConst32(JitAsm *a, uint32_t d, uint32_t v) { (void)a; (void)d; (void)v; }
static void jaConst64(JitAsm *a, uint32_t d, uint64_t v) { (void)a; (void)d; (void)v; }
static void jaMoveResult32(JitAsm *a, uint32_t d) { (void)a; (void)d; }
static void jaMoveResult64(JitAsm *a, uint32_t d) { (void)a; (void)d; }
static void jaMoveResultObj(JitAsm *a, uint32_t d) { (void)a; (void)d; }
static void jaMoveException(JitAsm *a, uint32_t d) { (void)a; (void)d; }
static void jaReturnVoid(JitAsm *a) { (void)a; }
static void jaReturn32(JitAsm *a, uint32_t r) { (void)a; (void)r; }
static void jaReturn64(JitAsm *a, uint32_t r) { (void)a; (void)r; }
static void jaReturnObj(JitAsm *a, uint32_t r) { (void)a; (void)r; }
static void jaGoto(JitAsm *a, uint32_t t) { (void)a; (void)t; }
static void jaIf2(JitAsm *a, int o, uint32_t x, uint32_t y, uint32_t t) { (void)a; (void)o; (void)x; (void)y; (void)t; }
static void jaIfZ(JitAsm *a, int o, uint32_t x, uint32_t t) { (void)a; (void)o; (void)x; (void)t; }
static void jaBinOp32(JitAsm *a, int k, uint32_t d, uint32_t x, uint32_t y, int u, int32_t i) { (void)a; (void)k; (void)d; (void)x; (void)y; (void)u; (void)i; }
static void jaUnary32(JitAsm *a, int k, uint32_t d, uint32_t s) { (void)a; (void)k; (void)d; (void)s; }
static void jaIntToLong(JitAsm *a, uint32_t d, uint32_t s) { (void)a; (void)d; (void)s; }
static void jaLongToInt(JitAsm *a, uint32_t d, uint32_t s) { (void)a; (void)d; (void)s; }
static void jaHelperCall(JitAsm *a, void *fn, uint32_t pc) { (void)a; (void)fn; (void)pc; }
static int jaResolve(JitAsm *a) { (void)a; return 0; }
#endif

static int jitRegOk(const DexMethod *m, uint32_t r) { return r < m->registers; }
static int jitRegsOk(const DexMethod *m, uint32_t a, uint32_t b) { return a < m->registers && b < m->registers; }
static int jitRegPairOk(const DexMethod *m, uint32_t r) { return r + 1 < m->registers; }

static void *jitHelperFor(int op) {
    if (op >= 0x52 && op <= 0x6d) return (void *)jitOpField;
    if (op == 0x21 || op == 0x23 || (op >= 0x44 && op <= 0x51)) return (void *)jitOpArray;
    if ((op >= 0x6e && op <= 0x72) || (op >= 0x74 && op <= 0x78)) return (void *)jitOpInvoke;
    if (op >= 0x1a && op <= 0x1c) return (void *)jitOpConst;
    if (op == 0x22) return (void *)jitOpNew;
    if (op == 0x1f || op == 0x20) return (void *)jitOpType;
    if (op == 0x27) return (void *)jitOpThrow;
    return (void *)jitOpStep;
}

/* Emit one instruction; returns 0 when a register operand is outside the
 * method, which makes the whole method stay interpreted. */
static int jitEmitInsn(JitAsm *a, DexMethod *m, const uint16_t *cu, uint32_t pc) {
    uint32_t u0 = cu[pc];
    int op = u0 & 0xff;
    uint32_t A = (u0 >> 8) & 0xf, B = u0 >> 12;
    uint32_t a8 = u0 >> 8;
    switch (op) {
        case 0x00:
            return 1;
        case 0x01: case 0x07:
            if (!jitRegsOk(m, A, B)) return 0;
            jaMovCell(a, A, B);
            return 1;
        case 0x02: case 0x08:
            if (!jitRegsOk(m, a8, cu[pc + 1])) return 0;
            jaMovCell(a, a8, cu[pc + 1]);
            return 1;
        case 0x03: case 0x09:
            if (!jitRegsOk(m, cu[pc + 1], cu[pc + 2])) return 0;
            jaMovCell(a, cu[pc + 1], cu[pc + 2]);
            return 1;
        case 0x04:
            if (!jitRegPairOk(m, A) || !jitRegPairOk(m, B)) return 0;
            jaMovWide(a, A, B);
            return 1;
        case 0x05:
            if (!jitRegPairOk(m, a8) || !jitRegPairOk(m, cu[pc + 1])) return 0;
            jaMovWide(a, a8, cu[pc + 1]);
            return 1;
        case 0x06:
            if (!jitRegPairOk(m, cu[pc + 1]) || !jitRegPairOk(m, cu[pc + 2])) return 0;
            jaMovWide(a, cu[pc + 1], cu[pc + 2]);
            return 1;
        case 0x0a:
            if (!jitRegOk(m, a8)) return 0;
            jaMoveResult32(a, a8);
            return 1;
        case 0x0b:
            if (!jitRegPairOk(m, a8)) return 0;
            jaMoveResult64(a, a8);
            return 1;
        case 0x0c:
            if (!jitRegOk(m, a8)) return 0;
            jaMoveResultObj(a, a8);
            return 1;
        case 0x0d:
            if (!jitRegOk(m, a8)) return 0;
            jaMoveException(a, a8);
            return 1;
        case 0x0e:
            jaReturnVoid(a);
            return 1;
        case 0x0f:
            if (!jitRegOk(m, a8)) return 0;
            jaReturn32(a, a8);
            return 1;
        case 0x10:
            if (!jitRegPairOk(m, a8)) return 0;
            jaReturn64(a, a8);
            return 1;
        case 0x11:
            if (!jitRegOk(m, a8)) return 0;
            jaReturnObj(a, a8);
            return 1;
        case 0x12: {
            int32_t lit = (int32_t)((u0 >> 12) & 0xf);
            if (lit & 8) lit -= 16;
            if (!jitRegOk(m, A)) return 0;
            jaConst32(a, A, (uint32_t)lit);
            return 1;
        }
        case 0x13:
            if (!jitRegOk(m, a8)) return 0;
            jaConst32(a, a8, (uint32_t)(int32_t)(int16_t)cu[pc + 1]);
            return 1;
        case 0x14:
            if (!jitRegOk(m, a8)) return 0;
            jaConst32(a, a8, (uint32_t)cu[pc + 1] | ((uint32_t)cu[pc + 2] << 16));
            return 1;
        case 0x15:
            if (!jitRegOk(m, a8)) return 0;
            jaConst32(a, a8, (uint32_t)cu[pc + 1] << 16);
            return 1;
        case 0x16:
            if (!jitRegPairOk(m, a8)) return 0;
            jaConst64(a, a8, (uint64_t)(int64_t)(int16_t)cu[pc + 1]);
            return 1;
        case 0x17:
            if (!jitRegPairOk(m, a8)) return 0;
            jaConst64(a, a8, (uint64_t)(int64_t)(int32_t)((uint32_t)cu[pc + 1] | ((uint32_t)cu[pc + 2] << 16)));
            return 1;
        case 0x18: {
            uint64_t v;
            if (!jitRegPairOk(m, a8)) return 0;
            v = (uint64_t)cu[pc + 1] | ((uint64_t)cu[pc + 2] << 16) |
                ((uint64_t)cu[pc + 3] << 32) | ((uint64_t)cu[pc + 4] << 48);
            jaConst64(a, a8, v);
            return 1;
        }
        case 0x19:
            if (!jitRegPairOk(m, a8)) return 0;
            jaConst64(a, a8, (uint64_t)(int64_t)(int16_t)cu[pc + 1] << 48);
            return 1;
        case 0x28: case 0x29: case 0x2a: {
            int32_t off;
            int64_t target;
            if (op == 0x28) off = (int8_t)(u0 >> 8);
            else if (op == 0x29) off = (int16_t)cu[pc + 1];
            else off = (int32_t)((uint32_t)cu[pc + 1] | ((uint32_t)cu[pc + 2] << 16));
            target = (int64_t)pc + off;
            if (target < 0 || target >= (int64_t)m->insnsSize) return 0;
            jaGoto(a, (uint32_t)target);
            return 1;
        }
        case 0x32: case 0x33: case 0x34: case 0x35: case 0x36: case 0x37: {
            int64_t target = (int64_t)pc + (int16_t)cu[pc + 1];
            if (!jitRegsOk(m, A, B)) return 0;
            if (target < 0 || target >= (int64_t)m->insnsSize) return 0;
            jaIf2(a, op, A, B, (uint32_t)target);
            return 1;
        }
        case 0x38: case 0x39: case 0x3a: case 0x3b: case 0x3c: case 0x3d: {
            int64_t target = (int64_t)pc + (int16_t)cu[pc + 1];
            if (!jitRegOk(m, a8)) return 0;
            if (target < 0 || target >= (int64_t)m->insnsSize) return 0;
            jaIfZ(a, op, a8, (uint32_t)target);
            return 1;
        }
        case 0x7b: case 0x7c:
            if (!jitRegsOk(m, A, B)) return 0;
            jaUnary32(a, op == 0x7b ? 0 : 1, A, B);
            return 1;
        case 0x81:
            if (!jitRegsOk(m, A, B) || !jitRegPairOk(m, A)) return 0;
            jaIntToLong(a, A, B);
            return 1;
        case 0x84:
            if (!jitRegsOk(m, A, B)) return 0;
            jaLongToInt(a, A, B);
            return 1;
        case 0x8d: case 0x8e: case 0x8f:
            if (!jitRegsOk(m, A, B)) return 0;
            jaUnary32(a, op == 0x8d ? 2 : op == 0x8e ? 3 : 4, A, B);
            return 1;
        case 0x90: case 0x91: case 0x92: case 0x95: case 0x96: case 0x97: case 0x98: case 0x99: case 0x9a: {
            uint32_t rb = cu[pc + 1] & 0xff, rc = cu[pc + 1] >> 8;
            int kind = op == 0x90 ? JOP_ADD : op == 0x91 ? JOP_SUB : op == 0x92 ? JOP_MUL :
                       op == 0x95 ? JOP_AND : op == 0x96 ? JOP_OR : op == 0x97 ? JOP_XOR :
                       op == 0x98 ? JOP_SHL : op == 0x99 ? JOP_SHR : JOP_USHR;
            if (!jitRegsOk(m, a8, rb) || !jitRegOk(m, rc)) return 0;
            jaBinOp32(a, kind, a8, rb, rc, 0, 0);
            return 1;
        }
        case 0xb0: case 0xb1: case 0xb2: case 0xb5: case 0xb6: case 0xb7: case 0xb8: case 0xb9: case 0xba: {
            int kind = op == 0xb0 ? JOP_ADD : op == 0xb1 ? JOP_SUB : op == 0xb2 ? JOP_MUL :
                       op == 0xb5 ? JOP_AND : op == 0xb6 ? JOP_OR : op == 0xb7 ? JOP_XOR :
                       op == 0xb8 ? JOP_SHL : op == 0xb9 ? JOP_SHR : JOP_USHR;
            if (!jitRegsOk(m, A, B)) return 0;
            jaBinOp32(a, kind, A, A, B, 0, 0);
            return 1;
        }
        case 0xd0: case 0xd1: case 0xd2: case 0xd5: case 0xd6: case 0xd7: {
            int32_t lit = (int16_t)cu[pc + 1];
            int kind = op == 0xd0 ? JOP_ADD : op == 0xd1 ? JOP_RSUB : op == 0xd2 ? JOP_MUL :
                       op == 0xd5 ? JOP_AND : op == 0xd6 ? JOP_OR : JOP_XOR;
            if (!jitRegsOk(m, a8, B)) return 0;
            jaBinOp32(a, kind, a8, B, 0, 1, lit);
            return 1;
        }
        case 0xd8: case 0xd9: case 0xda: case 0xdd: case 0xde: case 0xdf: case 0xe0: case 0xe1: case 0xe2: {
            uint32_t rb = cu[pc + 1] & 0xff;
            int32_t lit = (int8_t)(cu[pc + 1] >> 8);
            int kind = op == 0xd8 ? JOP_ADD : op == 0xd9 ? JOP_RSUB : op == 0xda ? JOP_MUL :
                       op == 0xdd ? JOP_AND : op == 0xde ? JOP_OR : op == 0xdf ? JOP_XOR :
                       op == 0xe0 ? JOP_SHL : op == 0xe1 ? JOP_SHR : JOP_USHR;
            if (!jitRegsOk(m, a8, rb)) return 0;
            jaBinOp32(a, kind, a8, rb, 0, 1, lit);
            return 1;
        }
        default:
            jaHelperCall(a, jitHelperFor(op), pc);
            return 1;
    }
}

#if defined(_WIN32)
void *__stdcall VirtualAlloc(void *lpAddress, size_t dwSize, unsigned long flAllocationType, unsigned long flProtect);
int __stdcall VirtualProtect(void *lpAddress, size_t dwSize, unsigned long flNewProtect, unsigned long *lpflOldProtect);
int __stdcall VirtualFree(void *lpAddress, size_t dwSize, unsigned long dwFreeType);
#endif

static void jitFreeExec(void *p, size_t len) {
#if defined(_WIN32)
    (void)len;
    if (p) VirtualFree(p, 0, 0x8000 /* MEM_RELEASE */);
#else
    if (p && len) munmap(p, len);
#endif
}

static void *jitAllocExec(const uint8_t *code, size_t len) {
#if defined(_WIN32)
    void *p = VirtualAlloc(NULL, len, 0x3000 /* COMMIT|RESERVE */, 0x04 /* PAGE_READWRITE */);
    unsigned long old = 0;
    if (!p) return NULL;
    memcpy(p, code, len);
    if (!VirtualProtect(p, len, 0x20 /* PAGE_EXECUTE_READ */, &old)) {
        VirtualFree(p, 0, 0x8000);
        return NULL;
    }
    return p;
#else
    void *p = mmap(NULL, len, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (p == MAP_FAILED) return NULL;
    memcpy(p, code, len);
    __builtin___clear_cache((char *)p, (char *)p + len);
    if (mprotect(p, len, PROT_READ | PROT_EXEC) != 0) {
        munmap(p, len);
        return NULL;
    }
    return p;
#endif
}

/* Mark every reachable instruction start. Payloads (switch tables,
 * fill-array-data) are never reached and stay unmarked. */
static int jitReach(DexMethod *m, const uint16_t *cu, uint8_t *seen) {
    uint32_t *stack;
    int sp = 0;
    uint32_t n = m->insnsSize;
    stack = (uint32_t *)malloc(((size_t)n + 1) * sizeof *stack);
    if (!stack) return 0;
    seen[0] = 1;
    stack[sp++] = 0;
    while (sp > 0) {
        uint32_t pc = stack[--sp];
        uint32_t u0, w, op;
        int64_t next;
        if (pc >= n) goto bad;
        u0 = cu[pc];
        op = u0 & 0xff;
        w = kDexWidth[op];
        if (w == 0 || pc + w > n) goto bad;
        next = (int64_t)pc + w;
        if (op == 0x0e || (op >= 0x0f && op <= 0x11) || op == 0x27) {
            /* no successors */
        } else if (op == 0x28 || op == 0x29 || op == 0x2a) {
            int32_t off = op == 0x28 ? (int8_t)(u0 >> 8) : op == 0x29 ? (int16_t)cu[pc + 1]
                        : (int32_t)((uint32_t)cu[pc + 1] | ((uint32_t)cu[pc + 2] << 16));
            int64_t t = (int64_t)pc + off;
            if (t < 0 || t >= (int64_t)n) goto bad;
            if (!seen[t]) { seen[t] = 1; stack[sp++] = (uint32_t)t; }
        } else if (op >= 0x32 && op <= 0x3d) {
            int64_t t = (int64_t)pc + (int16_t)cu[pc + 1];
            if (t < 0 || t >= (int64_t)n) goto bad;
            if (!seen[t]) { seen[t] = 1; stack[sp++] = (uint32_t)t; }
            if (!seen[next]) { seen[next] = 1; stack[sp++] = (uint32_t)next; }
        } else if (op == 0x2b || op == 0x2c) {
            int32_t off = (int32_t)((uint32_t)cu[pc + 1] | ((uint32_t)cu[pc + 2] << 16));
            int64_t pay = (int64_t)pc + off;
            uint32_t size, k;
            const uint8_t *p;
            if (pay < 0 || pay + 4 > (int64_t)n) goto bad;
            p = (const uint8_t *)(cu + pay);
            if (rd16(p) != (op == 0x2b ? 0x0100u : 0x0200u)) goto bad;
            size = rd16(p + 2);
            if (op == 0x2b) {
                if (pay + 4 + 2 * (int64_t)size > (int64_t)n) goto bad;
                for (k = 0; k < size; k++) {
                    int64_t t = (int64_t)pc + (int32_t)rd32(p + 8 + 4 * k);
                    if (t < 0 || t >= (int64_t)n) goto bad;
                    if (!seen[t]) { seen[t] = 1; stack[sp++] = (uint32_t)t; }
                }
            } else {
                if (pay + 2 + 4 * (int64_t)size > (int64_t)n) goto bad;
                for (k = 0; k < size; k++) {
                    const uint8_t *targets = p + 4 + 4 * size;
                    int64_t t = (int64_t)pc + (int32_t)rd32(targets + 4 * k);
                    if (t < 0 || t >= (int64_t)n) goto bad;
                    if (!seen[t]) { seen[t] = 1; stack[sp++] = (uint32_t)t; }
                }
            }
            if (!seen[next]) { seen[next] = 1; stack[sp++] = (uint32_t)next; }
        } else {
            if (next < (int64_t)n && !seen[next]) { seen[next] = 1; stack[sp++] = (uint32_t)next; }
        }
    }
    /* exception handler addresses are reachable entry points too */
    if (m->tries && m->triesSize && m->handlers && m->file) {
        uint16_t i;
        const uint8_t *end = m->file->data + m->file->len;
        for (i = 0; i < m->triesSize; i++) {
            const uint8_t *t = m->tries + 8u * i;
            uint16_t off = rd16(t + 6);
            const uint8_t *p = m->handlers + off;
            int32_t size, k, cnt;
            if (p >= end) continue;
            size = sleb(&p, end);
            cnt = size < 0 ? (size == INT32_MIN ? 0 : -size) : size;
            for (k = 0; k < cnt && p < end; k++) {
                uint32_t addr;
                (void)uleb(&p, end);
                addr = uleb(&p, end);
                if (addr < n && !seen[addr]) { seen[addr] = 1; stack[sp++] = addr; }
            }
            if (size <= 0 && p < end) {
                uint32_t addr = uleb(&p, end);
                if (addr < n && !seen[addr]) { seen[addr] = 1; stack[sp++] = addr; }
            }
        }
    }
    free(stack);
    return 1;
bad:
    free(stack);
    return 0;
}

static void dexJitCompile(DexMethod *m) {
    JitAsm a;
    uint8_t *seen = NULL;
    const uint16_t *cu;
    uint32_t pc;
    int ok = 0;
#if !(defined(__x86_64__) || defined(_M_X64) || defined(__aarch64__))
    m->jitState = -1;
    return;
#endif
    if (!m || !m->code || m->isNative || m->isAbstract || m->insnsSize == 0) {
        if (m) m->jitState = -1;
        return;
    }
    {
        const char *env = getenv("ANDROIDRT_JIT");
        if (env && env[0] == '0' && env[1] == 0) {
            m->jitState = -1;
            return;
        }
    }
    pthread_mutex_lock(&g_jitMu);
    if (m->jitState != 0) {
        pthread_mutex_unlock(&g_jitMu);
        return;
    }
    cu = (const uint16_t *)(m->code + 16);
    seen = (uint8_t *)calloc((size_t)m->insnsSize + 1, 1);
    if (!seen) {
        m->jitState = -1;
        pthread_mutex_unlock(&g_jitMu);
        return;
    }
    memset(&a, 0, sizeof a);
    a.pcOff = (uint32_t *)calloc((size_t)m->insnsSize + 1, sizeof *a.pcOff);
    a.insnsSize = m->insnsSize;
    if (a.pcOff && jitReach(m, cu, seen)) {
        jaPrologue(&a);
        for (pc = 0; pc < m->insnsSize; pc++) {
            if (!seen[pc]) continue;
            a.pcOff[pc] = (uint32_t)a.len;
            if (!jitEmitInsn(&a, m, cu, pc)) {
                a.oom = 1;
                break;
            }
        }
        a.epilogueOff = (uint32_t)a.len;
        jaEpilogue(&a);
        if (!a.oom && jaResolve(&a) && a.len > 0) {
            void *exec = jitAllocExec(a.buf, a.len);
            if (exec) {
                m->jitCode = exec;
                m->jitSize = a.len;
                g_jitCodeBytes += a.len;
                ok = 1;
            }
        }
    }
    free(seen);
    free(a.buf);
    free(a.pcOff);
    free(a.fix);
    if (ok) {
        m->jitState = 1;
        g_jitMethods++;
    } else {
        m->jitState = -1;
    }
    pthread_mutex_unlock(&g_jitMu);
}

/* ── lookahead compilation ─────────────────────────────────────────────
 * When a method is compiled, the direct calls its bytecode makes (static,
 * direct, super and constructors) are compiled at the same time, so the
 * first call to each of them does not pay the compile step. The pass is
 * bounded per method and per run, and ANDROIDRT_JIT_LOOKAHEAD=0 turns it
 * off; the callees it compiles do not start a lookahead of their own.
 *
 * Executable memory is bounded too: lookahead stops once the total compiled
 * code reaches JIT_CODE_BUDGET, and it does not run at all when the host has
 * less than JIT_LOW_MEM_BYTES available (each method still compiles on its
 * first call). A 1 GB handheld should not hold many MB of executable pages.
 * ANDROIDRT_JIT_LOW_MEM=1 forces the low-memory answer for tests, and
 * ANDROIDRT_JIT_CODE_BUDGET sets a different byte ceiling. */
#define JIT_LOOKAHEAD_PER_METHOD 24
#define JIT_LOOKAHEAD_BUDGET 1024
#define JIT_CODE_BUDGET (4u * 1024u * 1024u)
#define JIT_LOW_MEM_BYTES (256ull * 1024ull * 1024ull)

static size_t jitCodeBudget(void) {
    static int tried;
    static size_t budget;
    if (!tried) {
        const char *e = getenv("ANDROIDRT_JIT_CODE_BUDGET");
        tried = 1;
        budget = JIT_CODE_BUDGET;
        if (e && *e) {
            char *end = NULL;
            unsigned long long v = strtoull(e, &end, 10);
            if (end && end != e && v > 0) budget = (size_t)v;
        }
    }
    return budget;
}

static int jitHostLowMemory(void) {
    const char *e = getenv("ANDROIDRT_JIT_LOW_MEM");
    if (e && e[0] == '1' && e[1] == 0) return 1;
#if defined(__linux__)
    {
        FILE *f = fopen("/proc/meminfo", "r");
        if (f) {
            char line[256];
            long long kb = -1;
            while (fgets(line, sizeof line, f)) {
                if (strncmp(line, "MemAvailable:", 13) == 0) {
                    kb = strtoll(line + 13, NULL, 10);
                    break;
                }
            }
            fclose(f);
            if (kb >= 0 && (unsigned long long)kb * 1024ull < JIT_LOW_MEM_BYTES) return 1;
        }
    }
#endif
    return 0;
}

static void dexJitLookahead(DexMethod *m) {
    const uint16_t *cu;
    uint32_t pc, n;
    int found = 0;
    static int offTried;
    static int off;
    static int lowTried;
    static int lowMem;
    if (!m || !m->code || m->jitState != 1 || g_jitLooking) return;
    if (!offTried) {
        offTried = 1;
        off = getenv("ANDROIDRT_JIT_LOOKAHEAD") && strcmp(getenv("ANDROIDRT_JIT_LOOKAHEAD"), "0") == 0;
    }
    if (!lowTried) {
        lowTried = 1;
        lowMem = jitHostLowMemory();
    }
    if (off || lowMem || g_jitAhead >= JIT_LOOKAHEAD_BUDGET || g_jitCodeBytes >= jitCodeBudget()) return;
    cu = (const uint16_t *)(m->code + 16);
    n = m->insnsSize;
    g_jitLooking = 1;
    for (pc = 0; pc < n && found < JIT_LOOKAHEAD_PER_METHOD && g_jitAhead < JIT_LOOKAHEAD_BUDGET &&
               g_jitCodeBytes < jitCodeBudget(); ) {
        uint32_t u0 = cu[pc];
        int op = (int)(u0 & 0xff);
        uint32_t w = kDexWidth[op] ? kDexWidth[op] : 1;
        if (pc + w > n) break;
        if ((op == 0x6f || op == 0x70 || op == 0x71 || op == 0x75 || op == 0x76 || op == 0x77) &&
            pc + w <= n && m->file && cu[pc + 1] < m->file->nmethods) {
            DexMethod *dm = &m->file->methods[cu[pc + 1]];
            DexClass *c = dm->cls ? findClassModel(dm->cls) : NULL;
            DexClass *owner = c ? findMethodOwner(c, dm->name, dm->sig) : NULL;
            DexMethod *callee = owner ? findMethodIn(owner, dm->name, dm->sig) : NULL;
            if (callee && callee != m && callee->code && !callee->isNative && !callee->isAbstract &&
                callee->jitState == 0) {
                dexJitCompile(callee);
                if (callee->jitState == 1) {
                    g_jitAhead++;
                    g_jitAheadCalls++;
                    found++;
                }
            }
        }
        pc += w;
    }
    g_jitLooking = 0;
}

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
    /* Guard against a method re-entering itself while attachBaseContext is on
     * the call stack (WhatsApp's attachBaseContext -> getFilesDir -> helper ->
     * getFilesDir spins forever). Refuse to re-enter a method that is already
     * on the stack when an attachBaseContext frame is present. */
    {
        int k, hasAttach = 0;
        for (k = 0; k < g_depth; k++) {
            if (g_stackName[k] && g_stackName[k]->name &&
                strcmp(g_stackName[k]->name, "attachBaseContext") == 0)
                hasAttach = 1;
        }
        if (hasAttach) {
            for (k = 0; k < g_depth; k++) {
                if (g_stackName[k] == m) {
                    /* WhatsApp's attachBaseContext recurses through getFilesDir
                     * and a helper. Throwing aborted the whole Application
                     * init; instead, break the cycle by returning null/0 so
                     * initialisation can continue. */
                    fprintf(stderr, DEX_TAG "re-entrant call during attachBaseContext: %s.%s, returning default\n",
                            m->owner ? m->owner->name : "?", m->name);
                    if (out) memset(out, 0, sizeof *out);
                    return 0;
                }
            }
        }
    }
    if (g_depth >= DEX_MAX_DEPTH) {
        /* Name the outer frames: the 16-entry call ring holds only the deepest
         * calls, and whether a run is 200 sequential property chains or one
         * chain that re-enters itself is the difference between "nesting is
         * deep" and "this method recurses forever". */
        char where[1400];
        int k, shown = 0;
        where[0] = '\0';
        for (k = 0; k < g_depth && shown < 24; k++) {
            size_t len = strlen(where);
            if (len + 60 >= sizeof where) break;
            snprintf(where + len, sizeof where - len, " %s.%s",
                     g_stackName[k] && g_stackName[k]->owner ? g_stackName[k]->owner->name : "?",
                     g_stackName[k] ? g_stackName[k]->name : "?");
            shown++;
        }
        fprintf(stderr, DEX_TAG "bytecode recursion at depth %d, outermost frames:%s\n", g_depth, where);
        throwNew(env, "java/lang/StackOverflowError", "bytecode recursion");
        return -1;
    }
    if (getenv("ANDROIDPAK_THREAD_DEBUG") && m->owner && m->owner->name && m->name &&
        (strstr(m->name, "applyChanges") || strstr(m->name, "recordModificationsOf") ||
         strstr(m->name, "drainPendingModifications") || strstr(m->name, "sendApplyNotifications")))
        fprintf(stderr, "[thr] %lu d=%d %s.%s\n", (unsigned long)pthread_self(), g_depth,
                m->owner->name, m->name);
    g_depth++;
    g_stackName[g_depth - 1] = m;
    g_execCalls++;
    /* ANDROIDPAK_TRACE=<substring>: every interpreted method whose class or name
     * contains it, in call order — the one log that shows the order a real APK's
     * start-up takes instead of only the stack at the stop. */
    {
        static const char *trace;
        static int traceTried;
        if (!traceTried) {
            traceTried = 1;
            trace = getenv("ANDROIDPAK_TRACE");
        }
        {
            static const char *tc;
            static int tcTried;
            const DexMethod *caller0 = g_depth > 1 ? g_stackName[g_depth - 2] : NULL;
            if (!tcTried) { tcTried = 1; tc = getenv("ANDROIDPAK_TRACE_CALLER"); }
            if (tc && *tc && caller0 && caller0->owner && strstr(caller0->owner->name, tc))
                fprintf(stderr, DEX_TAG "inner %s.%s -> %s.%s%s\n", caller0->owner->name, caller0->name,
                        m->owner ? m->owner->name : "?", m->name, m->sig);
        }
        if (trace && *trace && ((m->owner && strstr(m->owner->name, trace)) || strstr(m->name, trace))) {
            /* The caller is what makes a trace actionable: the method that
             * ran matters less than the frame that decided to run it. */
            const DexMethod *caller = g_depth > 1 ? g_stackName[g_depth - 2] : NULL;
            if (caller)
                fprintf(stderr, DEX_TAG "call %s.%s%s (from %s.%s)\n", m->owner ? m->owner->name : "?",
                        m->name, m->sig, caller->owner ? caller->owner->name : "?", caller->name);
            else
                fprintf(stderr, DEX_TAG "call %s.%s%s\n", m->owner ? m->owner->name : "?", m->name, m->sig);
        }
    }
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
    if (m->jitState == 0) {
        dexJitCompile(m);
        if (m->jitState == 1) dexJitLookahead(m);
    }
    if (m->jitCode) {
        JitCtx jctx;
        jctx.env = env;
        jctx.m = m;
        jctx.f = &f;
        jctx.out = out;
        jctx.cu = cu;
        g_jitCalls++;
        rc = ((int (*)(JitCtx *))m->jitCode)(&jctx);
        if (rc == 1) {
            g_jitFallbacks++;
            rc = execLoop(env, m, &f, out, cu, 0);
        }
    } else {
        rc = execLoop(env, m, &f, out, cu, 0);
    }
    /* ANDROIDPAK_DEX_TRACE_NAMES=<a,b,...>: the value each named method returned,
     * which is what a loop that never makes progress hides. */
    {
        static const char *names;
        static int tried;
        if (!tried) {
            tried = 1;
            names = getenv("ANDROIDPAK_DEX_TRACE_NAMES");
        }
        if (names && *names && m->name) {
            char buf[256];
            snprintf(buf, sizeof buf, ",%s,", m->name);
            if ((strstr(names, buf) || strncmp(names, m->name, strlen(m->name)) == 0) && !excCheck(env))
                fprintf(stderr, DEX_TAG "value of %s.%s = %d/%lld%s", m->owner ? m->owner->name : "?", m->name,
                        (int)out->i, (long long)out->j, "\n");
        }
    }
    if (lf) localFrameKeep(env, (!excCheck(env) && m->ret == 'L') ? out->l : NULL);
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
    /* A method the class table holds without a DEX behind it (a stub created
     * for a name lookup, or a default method resolved through an interface)
     * must not be executed: it has no code to run. */
    if (!m->file || !m->owner) {
        fprintf(stderr, DEX_TAG "refusing to run a method with no DEX behind it (%s)\n",
                m->name ? m->name : "?");
        return;
    }
    memset(&out, 0, sizeof out);
    /* j$/util/concurrent/ThreadLocalRandom.current() crashes in its bytecode
     * (reads a field on a null ThreadLocal result); return a fresh instance. */
    if (m->owner && m->owner->name &&
        strcmp(m->owner->name, "j$/util/concurrent/ThreadLocalRandom") == 0 &&
        m->name && strcmp(m->name, "current") == 0) {
        void *cc = jcFind(env, "j$/util/concurrent/ThreadLocalRandom");
        if (cc) {
            out.l = (ApakJObject *)JFF(env, J_AllocObject, FnAlloc, env, cc);
            localFramePush(env);
            c->ret.l = localFrameKeep(env, out.l);
            return;
        }
    }
    localFramePush(env);
    if (execMethod(env, m, c->self, c->args, &out) == 0) {
        if (m->ret == 'L' && out.l) {
            c->ret.l = localFrameKeep(env, out.l);
        } else {
            localFrameKeep(env, NULL);
            c->ret = out;
        }
    } else {
        localFrameKeep(env, NULL);
    }
}

static int isBootName(const char *n) {
    if (!n) return 0;
    if (strncmp(n, "java/", 5) == 0) return 1;
    if (strncmp(n, "android/", 8) == 0 && strncmp(n, "android/support/", 16) != 0 &&
        strncmp(n, "android/arch/", 13) != 0)
        return 1;
    return 0;
}
void apak_dexvmBind(void) {
    int i, k;
    if (!g_nclasses) return;
    for (i = 0; i < g_nclasses; i++) {
        DexClass *c = g_classList[i];
        c->jclass = apak_jniVmDeclareClass(c->name, c->superName);
        if (c->jclass && isBootName(c->name) && apak_jniVmClassIsBoot(c->jclass)) c->bootOwned = 1;
    }
    for (i = 0; i < g_nclasses; i++) {
        DexClass *c = g_classList[i];
        if (!c->jclass || c->bootOwned) continue;
        for (k = 0; k < c->nfields; k++) {
            DexField *fd = c->fields[k];
            apak_jniVmDeclareField(c->jclass, fd->name, fd->type, fd->isStatic, fd->access);
        }
        staticValuesApply(c);
    }
    for (i = 0; i < g_nclasses; i++) {
        DexClass *c = g_classList[i];
        if (!c->jclass || c->bootOwned) continue;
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
    {
        int k;
        if (g_depth > 0) {
            fprintf(stderr, DEX_TAG "current stack:\n");
            for (k = g_depth - 1; k >= 0 && k >= g_depth - 16; k--)
                if (g_stackName[k])
                    fprintf(stderr, DEX_TAG "    %s.%s%s\n",
                            g_stackName[k]->owner ? g_stackName[k]->owner->name : "?",
                            g_stackName[k]->name, g_stackName[k]->sig ? g_stackName[k]->sig : "");
        }
    }
    if (g_traceN > 0) {
        int last = g_traceN;
        int first = last > DEX_TRACE_RING ? last - DEX_TRACE_RING : 0;
        int i;
        fprintf(stderr, DEX_TAG "the calls that led here:\n");
        for (i = first; i < last; i++)
            fprintf(stderr, DEX_TAG "    %s\n", g_trace[i % DEX_TRACE_RING]);
    }
}

static int callActivityMethod(void *env, const char *clsName, const char *name, const char *sig, int boolArg) {
    DexClass *c = findClassModel(clsName);
    DexClass *owner;
    void *cls, *mid;
    if (!c) return -1;
    owner = findMethodOwner(c, name, sig);
    if (!owner) {
        /* a screen that declares no such callback is not a failure: Android's
         * base class answers it */
        return 0;
    }
    /* where the callback really lives: an app's screen inherits onCreate from
     * its own base class, and saying which class answers it (and whether that
     * class carries bytecode) is what makes a screen that starts but never
     * builds its content actionable */
    fprintf(stderr, DEX_TAG "%s.%s%s is declared by %s (%s)\n", clsName, name, sig, owner->name,
            findMethodIn(owner, name, sig) ? "with code" : "without code");
    cls = jcFind(env, clsName);
    if (!cls) {
        fprintf(stderr, DEX_TAG "%s has no class object to call %s on\n", clsName, name);
        return -1;
    }
    mid = jniMethod(env, cls, name, sig, 0);
    if (!mid) {
        fprintf(stderr, DEX_TAG "%s.%s%s has no method id\n", clsName, name, sig);
        return -1;
    }
    {
        ApakJValue r, a;
        memset(&a, 0, sizeof a);
        a.z = boolArg ? 1 : 0;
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

int apak_dexvmEnsureClassInit(const char *className) {
    char norm[512];
    DexClass *c;
    void *env = apak_jniMainEnv();
    if (!className || !env) return -1;
    normalizeName(className, norm, sizeof norm);
    c = findClassModel(norm);
    if (!c) return 0;
    ensureInit(env, c);
    if (excCheck(env)) {
        /* The C caller has no handler for it: report and clear. */
        reportPending(env, "a class's static initialiser");
        return -1;
    }
    return 0;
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
    if (!c) {
        /* A screen is started by class name; when the DEX index does not hold
         * it there is nothing to run, and saying which class is missing is what
         * makes the next gap actionable instead of a silent non-start. */
        fprintf(stderr, DEX_TAG "the class index has no %s, so that screen cannot run\n", name);
        return -1;
    }
    apak_jniApplicationStart();
    act = apak_jniActivity();
    if (!act) {
        fprintf(stderr, DEX_TAG "the activity object for %s could not be made\n", name);
        return -1;
    }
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
        if (callActivityMethod(env, name, "onCreate", "(Landroid/os/Bundle;)V", 0) != 0) failed = 1;
        return failed ? -1 : 0;
    }
}

/* An explicit start of another screen: the activity class follows the intent,
 * then the same create-and-onCreate path runs for it. */
/* Run a class's own constructor on an object the runtime created itself (a view
 * it made for the window's decor). Android's field initialisers live in the
 * constructor, so an object made without it starts with null fields — the
 * sub-decor's padding rect was the sudoku APK's stop. Runs the (Context)
 * constructor when the class has one, else the no-argument one. 0 on success. */
static int runCtorWithAttrs(void *jobj, const char *clsName, void *attrSet) {
    static const char *const sigs[3] = {"(Landroid/content/Context;Landroid/util/AttributeSet;)V",
                                        "(Landroid/content/Context;)V", "()V"};
    char name[512];
    DexClass *c;
    void *env = apak_jniMainEnv();
    void *cls;
    int i;
    if (!jobj || !clsName || !env) return -1;
    normalizeName(clsName, name, sizeof name);
    c = findClassModel(name);
    if (!c) return -1;
    cls = jcFind(env, name);
    if (!cls) return -1;
    for (i = 0; i < 3; i++) {
        void *mid;
        /* One value per parameter: the two-argument View constructor reads
         * both (Context and AttributeSet), and a single-slot array made
         * argsFromA read past its end — the garbage it passed as the
         * AttributeSet is what corrupted the view tree later on. */
        ApakJValue a[2], r;
        if (!findMethodOwner(c, "<init>", sigs[i])) continue;
        mid = jniMethod(env, cls, "<init>", sigs[i], 0);
        if (!mid) continue;
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        if (i < 2) a[0].l = apak_jniActivity();
        /* A real AttributeSet, as the framework's inflater passes: a view whose
         * constructor reads the tag it came from must not be handed null. */
        if (i == 0) a[1].l = attrSet ? attrSet : apak_jniNewInstance("android/util/AttributeSet");
        callJava(env, 1, jobj, cls, mid, 'V', i < 2 ? a : NULL, &r);
        if (excCheck(env)) {
            reportPending(env, "a view's constructor");
            return -1;
        }
        return 0;
    }
    return -1;
}
int apak_dexvmRunCtor(void *jobj, const char *clsName) { return runCtorWithAttrs(jobj, clsName, NULL); }
int apak_dexvmRunCtorAttrs(void *jobj, const char *clsName, void *attrSet) {
    return runCtorWithAttrs(jobj, clsName, attrSet);
}

int apak_dexvmRunCtorSig(void *jobj, const char *clsName, const char *sig, const ApakJValue *args,
                         int nargs) {
    char name[512];
    DexClass *c;
    void *env = apak_jniMainEnv();
    void *cls, *mid;
    ApakJValue a[APAK_JNI_MAXARGS], r;
    int i;
    if (!jobj || !clsName || !sig || !env) return -1;
    normalizeName(clsName, name, sizeof name);
    c = findClassModel(name);
    if (!c || !findMethodOwner(c, "<init>", sig)) return -1;
    cls = jcFind(env, name);
    if (!cls) return -1;
    mid = jniMethod(env, cls, "<init>", sig, 0);
    if (!mid) return -1;
    if (nargs < 0) nargs = 0;
    if (nargs > APAK_JNI_MAXARGS) nargs = APAK_JNI_MAXARGS;
    memset(a, 0, sizeof a);
    for (i = 0; args && i < nargs; i++) a[i] = args[i];
    memset(&r, 0, sizeof r);
    callJava(env, 1, jobj, cls, mid, 'V', nargs > 0 ? a : NULL, &r);
    if (excCheck(env)) {
        reportPending(env, "a constructor");
        return -1;
    }
    return 0;
}

int apak_dexvmStartActivityClass(const char *clsName) {
    int r;
    if (!clsName || !*clsName) return -1;
    if (apak_jniSetActivityClass(clsName) != 0) {
        fprintf(stderr, DEX_TAG "%s could not become the running screen (no class object)\n", clsName);
        return -1;
    }
    r = apak_dexvmStartActivity();
    if (r != 0)
        fprintf(stderr, DEX_TAG "%s could not start: its onCreate did not run to completion\n", clsName);
    return r;
}

/* Activity.isDestroyed() as the runtime answers it, through the class table
 * the app's own code reaches: -1 when no activity object exists. */
static int activityIsDestroyed(void *env) {
    ApakJObject *act = apak_jniActivity();
    ApakJValue r;
    if (!env || !act) return -1;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(env, act, "isDestroyed", "()Z", NULL, &r) != 0) return -1;
    return r.z ? 1 : 0;
}
static const char *destroyedText(int v) { return v < 0 ? "unknown" : v ? "true" : "false"; }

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
        case APAK_DEX_LIFECYCLE_POST_CREATE: name = "onPostCreate"; sig = "(Landroid/os/Bundle;)V"; break;
        case APAK_DEX_LIFECYCLE_RESUME: name = "onResume"; break;
        case APAK_DEX_LIFECYCLE_FOCUS_GAINED:
        case APAK_DEX_LIFECYCLE_FOCUS_LOST: name = "onWindowFocusChanged"; sig = "(Z)V"; break;
        case APAK_DEX_LIFECYCLE_PAUSE: name = "onPause"; break;
        case APAK_DEX_LIFECYCLE_STOP: name = "onStop"; break;
        case APAK_DEX_LIFECYCLE_DESTROY: name = "onDestroy"; break;
        default: return;
    }
    if (event == APAK_DEX_LIFECYCLE_PAUSE) apak_jniActivityLifecycle("onActivityPrePaused", 0);
    if (event == APAK_DEX_LIFECYCLE_STOP) apak_jniActivityLifecycle("onActivityPreStopped", 0);
    if (event == APAK_DEX_LIFECYCLE_DESTROY) {
        /* Android's Activity.performDestroy() sets mDestroyed before onDestroy
         * runs, so isDestroyed() answers false while the screen is alive and
         * true inside onDestroy and after it. The runtime answered false
         * everywhere before this round. */
        fprintf(stderr, "[androidrt] lifecycle: Activity.isDestroyed() answers %s before onDestroy\n",
                destroyedText(activityIsDestroyed(env)));
        apak_jniMarkDestroyed();
        apak_jniActivityLifecycle("onActivityPreDestroyed", 0);
        callActivityMethod(env, clsName, name, sig, 0);
        fprintf(stderr, "[androidrt] lifecycle: Activity.isDestroyed() answers %s after onDestroy\n",
                destroyedText(activityIsDestroyed(env)));
        return;
    }
    callActivityMethod(env, clsName, name, sig, event == APAK_DEX_LIFECYCLE_FOCUS_GAINED ? 1 : 0);
    if (event == APAK_DEX_LIFECYCLE_CREATE) apak_jniActivityLifecycle("onActivityPostCreated", 1);
    if (event == APAK_DEX_LIFECYCLE_START) apak_jniActivityLifecycle("onActivityPostStarted", 0);
    if (event == APAK_DEX_LIFECYCLE_RESUME) apak_jniActivityLifecycle("onActivityPostResumed", 0);
}

void apak_dexvmTraceDump(void) {
    int last = g_traceN;
    int first = last > DEX_TRACE_RING ? last - DEX_TRACE_RING : 0;
    int i;
    if (last <= 0) return;
    fprintf(stderr, DEX_TAG "the calls that led here:\n");
    for (i = first; i < last; i++)
        fprintf(stderr, DEX_TAG "    %s\n", g_trace[i % DEX_TRACE_RING]);
}

void apak_dexvmReport(void) {
    if (!g_nclasses) return;
    fprintf(stderr, DEX_TAG "ran %zu interpreted call%s, %zu bytecode op%s; %zu class%s, %zu method%s with code\n",
            g_execCalls, g_execCalls == 1 ? "" : "s", g_execOps, g_execOps == 1 ? "" : "s", (size_t)g_nclasses,
            g_nclasses == 1 ? "" : "es", g_codeMethods, g_codeMethods == 1 ? "" : "s");
    if (g_jitMethods || g_jitCalls)
        fprintf(stderr, DEX_TAG "jit: %zu method%s compiled (%zu by lookahead, %zu KiB of code), %zu native call%s, %zu fallback%s to the interpreter\n",
                g_jitMethods, g_jitMethods == 1 ? "" : "s", g_jitAheadCalls,
                (g_jitCodeBytes + 1023) / 1024, g_jitCalls, g_jitCalls == 1 ? "" : "s",
                g_jitFallbacks, g_jitFallbacks == 1 ? "" : "s");
}

void apak_dexvmDumpStack(void) {
    int k;
    for (k = g_depth - 1; k >= 0 && k >= g_depth - 8; k--)
        if (g_stackName[k])
            fprintf(stderr, "[dexvm][stack] %s.%s\n",
                    g_stackName[k]->owner ? g_stackName[k]->owner->name : "?", g_stackName[k]->name);
}

void apak_dexvmCurrentMethod(char *buf, size_t cap) {
    const struct DexMethod *m = NULL;
    if (cap == 0 || !buf) return;
    if (g_depth > 0 && g_depth <= DEX_MAX_DEPTH) m = g_stackName[g_depth - 1];
    if (m && m->owner && m->owner->name && m->name)
        snprintf(buf, cap, "%s.%s%s", m->owner->name, m->name, m->sig ? m->sig : "");
    else
        snprintf(buf, cap, "(none)");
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
    g_dexGen++;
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

int apak_dexClassIfaces(const char *name, const char ***out) {
    DexClass *c = name ? findClassModel(name) : NULL;
    if (!c || !out) return 0;
    *out = c->ifaces;
    return c->nifaces;
}

/* Raw DEX metadata of one class for annotation and generic-signature parsing
 * (jnibase.c reflection): its DEX buffer, class_def offset and access flags. */
int apak_dexvmClassMeta(const char *name, const uint8_t **data, size_t *len, uint32_t *classDefOff, uint32_t *access) {
    DexClass *c = name ? findClassModel(name) : NULL;
    if (!c || !c->file || !c->file->data) return 0;
    if (data) *data = c->file->data;
    if (len) *len = c->file->len;
    if (classDefOff) *classDefOff = c->classDefOff;
    if (access) *access = c->access;
    return 1;
}
