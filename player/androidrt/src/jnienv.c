/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* jnienv.c — the JavaVM and JNIEnv AndroidRT hands to games (see jni.h).
 *
 * Object model
 *   Every handle a game holds (jobject, jclass, jstring, jarray, jthrowable)
 *   is a pointer to an ApakJObject. Classes are objects too (their header is
 *   the first member of ApakJClass), so a jclass works wherever a jobject
 *   does. Lifetime is reference counting: a local reference in the calling
 *   thread's current frame, global/weak references, object-array slots and
 *   object fields each hold one count. An object whose count reaches zero is
 *   torn down but its memory parks in a quarantine ring (4096 entries) before
 *   it is freed, so a game that keeps using a reference it already deleted
 *   reads a dead object (logged once, treated as null) instead of freed
 *   memory. Classes, the activity object and interned constants are
 *   permanent.
 *
 * Threads
 *   JNIEnv is per thread (pthread key); the main thread's is the one
 *   ANativeActivity carries. GetEnv on a thread nobody attached attaches it
 *   (Android code calls GetEnv from threads it created itself and would
 *   otherwise crash on the JNI_EDETACHED path it never tested).
 *
 * Calls
 *   Call*Method(V/A) converts its arguments by the method descriptor (float
 *   varargs arrive as double), resolves virtual overrides by name+descriptor
 *   from the object's class upwards, and runs the C implementation, a native
 *   the game registered for that Java method, or — for phantom members — the
 *   descriptor's default. Natives the runtime itself calls (nativeRegisterThis,
 *   GameActivity's onStartNative ...) go through RegisterNatives tables first
 *   and the exported Java_<class>_<method> symbols second, invoked with
 *   integer and floating arguments in their AAPCS64 / SysV registers.
 */
#define _GNU_SOURCE
#include <ctype.h>
#include <errno.h>
#include <pthread.h>
#include <time.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "actbridge.h"
#include "jni.h"

#define JNI_TAG "[androidrt][jni] "
#define JNI_SLOTS 233 /* reserved0..3 + GetVersion .. GetObjectRefType */

#define OBJ_MAGIC   0x4f4a5041u /* "APJO" */
#define DEAD_MAGIC  0x44414544u /* "DEAD" */
#define METH_MAGIC  0x4d4a5041u
#define FIELD_MAGIC 0x464a5041u
#define ENV_MAGIC   0x454a5041u

enum { K_INSTANCE = 1, K_CLASS, K_STRING, K_ARRAY, K_DBUF };
#define F_PERMANENT 1u

enum { CALL_VIRTUAL = 0, CALL_NONVIRTUAL, CALL_STATIC };

typedef struct ApakJField ApakJField;

typedef struct PhantomSlot {
    ApakJField *field;
    ApakJValue v;
    struct PhantomSlot *next;
} PhantomSlot;

struct ApakJObject {
    uint32_t magic;
    uint16_t kind;
    uint16_t flags;
    ApakJClass *cls;
    int32_t refs;
    int32_t globals;
    ApakJValue *fields;
    int32_t nfields;
    PhantomSlot *extra;
    void *payload;
    void (*freePayload)(void *);
    pthread_mutex_t *monitor;
    pthread_t monOwner;
    int monHeld;
    int monDepth;
    union {
        struct {
            uint16_t *chars;
            int32_t len;
            char *utf;
            int32_t utfLen;
        } s;
        struct {
            char elem;
            int32_t len;
            void *data;
        } a;
        struct {
            void *addr;
            int64_t cap;
        } d;
    } u;
};

typedef struct NativeReg {
    char *name;
    char *sig;
    void *fn;
} NativeReg;

struct ApakJClass {
    ApakJObject obj; /* MUST be first: a jclass is a jobject */
    char *name;
    char *superName;
    ApakJClass *super;
    int superResolved;
    int phantom;     /* nothing implements it                         */
    int fromApk;     /* the APK's DEX defines it                       */
    int bootOwned;   /* a Java/Android boot class the runtime already implements */
    char **ifaces;   /* the interfaces the APK's class_def lists        */
    int nifaces, capIfaces;
    int ifacesLoaded;
    int stringKind;  /* instances are strings (java/lang/String)       */
    ApakJMethod **methods;
    size_t nmethods, capMethods;
    ApakJField **fields;
    size_t nfields, capFields;
    int linked;
    int32_t instanceFields;
    NativeReg *natives;
    size_t nnatives, capNatives;
    char arrayElem;  /* array classes: 'Z'..'D' or 'L'                  */
    ApakJClass *next;
};

struct ApakJMethod {
    uint32_t magic;
    ApakJClass *cls;
    char *name;
    char *sig;
    int isStatic;
    int phantom;
    char ret;
    int nargs;
    char args[APAK_JNI_MAXARGS];
    ApakJImpl impl;
    void *vmData;      /* the bytecode VM's descriptor for an impl, else NULL */
    int access;        /* Java access flags (Modifier bits)               */
    int calls;
};

struct ApakJField {
    uint32_t magic;
    ApakJClass *cls;
    char *name;
    char *sig;
    int isStatic;
    int phantom;
    char type;
    int32_t slot;      /* instance field slot, -1: stored per object in extra */
    ApakJValue value;  /* static value */
};

typedef struct ApakJEnv {
    const void *functions; /* MUST be first: JNIEnv* points at the table pointer */
    uint32_t magic;
    ApakJObject *pending;
    ApakJObject **locals;
    size_t nlocals, capLocals;
    size_t *frames;
    size_t nframes, capFrames;
    /* The interpreter's zone (see "the interpreter's zone" below): objects the
     * runtime returned to interpreted Java code, each held by one reference
     * the runtime owns until the enclosing drawn frame ends. */
    ApakJObject **zone;
    size_t nzone, capZone;
    size_t zonePeak, zoneReleased;
    int interpDepth; /* >0 while the DEX interpreter is running on this thread */
    int nativeDepth; /* >0 inside a native method (a game's own JNI code)   */
    int isMain;
} ApakJEnv;

typedef struct {
    const char *name;
    const char *signature;
    void *fnPtr;
} JNINativeMethodAbi;

/* ── globals ─────────────────────────────────────────────────────────── */

static pthread_mutex_t g_lock;
static pthread_once_t g_lockOnce = PTHREAD_ONCE_INIT;
static pthread_key_t g_envKey;
static ApakJEnv *g_mainEnv;
static int g_ready;
static int g_trace;
static int g_unknownPhantom;
static __thread int g_nativeDepth;

#define CLASS_BUCKETS 4096
static ApakJClass *g_classes[CLASS_BUCKETS];
static ApakJClass *g_objectClass, *g_classClass, *g_stringClass, *g_throwableClass;

static ApakJniConfig g_cfg;
static const ApakJniPack *g_packs[16];
static int g_npacks;
static const ApakJniPack *g_active[16];
static int g_nactive;
static ApakJObject *g_activity;

#define QUARANTINE 4096
static ApakJObject *g_dead[QUARANTINE];
static size_t g_deadPos;

static const void *g_table[JNI_SLOTS];
static const void *g_invoke[8];
static const void *g_vmPtr = g_invoke; /* JavaVM*: pointer to the invoke table pointer */

static void initLock(void) {
    pthread_mutexattr_t a;
    pthread_mutexattr_init(&a);
    pthread_mutexattr_settype(&a, PTHREAD_MUTEX_RECURSIVE);
    pthread_mutex_init(&g_lock, &a);
    pthread_mutexattr_destroy(&a);
}
static void lock(void) {
    pthread_once(&g_lockOnce, initLock);
    pthread_mutex_lock(&g_lock);
}
static void unlock(void) { pthread_mutex_unlock(&g_lock); }

/* ── logging: once per key ──────────────────────────────────────────── */

typedef struct LogKey {
    char *key;
    struct LogKey *next;
} LogKey;
#define LOG_BUCKETS 2048
static LogKey *g_logKeys[LOG_BUCKETS];
static size_t g_logCount;
static pthread_mutex_t g_logLock = PTHREAD_MUTEX_INITIALIZER;

static uint32_t strHash(const char *s) {
    uint32_t h = 2166136261u;
    while (*s) {
        h ^= (uint8_t)*s++;
        h *= 16777619u;
    }
    return h;
}

/* 1 the first time a key is seen. */
static int firstTime(const char *key) {
    uint32_t b = strHash(key) % LOG_BUCKETS;
    LogKey *k;
    int first = 0;
    pthread_mutex_lock(&g_logLock);
    for (k = g_logKeys[b]; k; k = k->next)
        if (strcmp(k->key, key) == 0) break;
    if (!k && g_logCount < 50000) {
        k = (LogKey *)malloc(sizeof *k);
        if (k) {
            k->key = strdup(key);
            k->next = g_logKeys[b];
            g_logKeys[b] = k;
            g_logCount++;
            first = 1;
        }
    }
    pthread_mutex_unlock(&g_logLock);
    return first;
}

void apak_jniLogOnce(const char *key, const char *fmt, ...) {
    va_list ap;
    if (!firstTime(key)) return;
    va_start(ap, fmt);
    fputs(JNI_TAG, stderr);
    vfprintf(stderr, fmt, ap);
    fputc('\n', stderr);
    va_end(ap);
}

/* ── the compatibility report ───────────────────────────────────────── */

typedef struct ReportItem {
    char *text;
    int called;
    struct ReportItem *next;
} ReportItem;
static ReportItem *g_unknownClasses, *g_apkClasses, *g_phantomMembers;
static size_t g_nUnknownClasses, g_nApkClasses, g_nPhantomMembers, g_nPhantomCalls;

static void reportAdd(ReportItem **list, size_t *count, const char *text) {
    ReportItem *r = (ReportItem *)calloc(1, sizeof *r);
    if (!r) return;
    r->text = strdup(text);
    r->next = *list;
    *list = r;
    (*count)++;
}

/* ── descriptors ─────────────────────────────────────────────────────── */

/* "(ILjava/lang/String;[F)V" → args "ILL", ret 'V'. -1 when malformed. */
static int parseSig(const char *sig, char *args, int *nargs, char *ret) {
    const char *p = sig;
    int n = 0;
    *nargs = 0;
    *ret = 'V';
    if (!p || *p != '(') return -1;
    p++;
    while (*p && *p != ')') {
        int isArray = *p == '[';
        char t;
        while (*p == '[') p++;
        if (*p == 'L') {
            const char *semi = strchr(p, ';');
            if (!semi) return -1;
            p = semi + 1;
            t = 'L';
        } else if (*p && strchr("ZBCSIJFD", *p)) {
            t = isArray ? 'L' : *p; /* arrays of anything are references */
            p++;
        } else {
            return -1;
        }
        if (n < APAK_JNI_MAXARGS) args[n] = t;
        n++;
    }
    if (*p != ')') return -1;
    p++;
    if (*p == '[' || *p == 'L') *ret = 'L';
    else if (*p && strchr("ZBCSIJFDV", *p)) *ret = *p;
    else return -1;
    if (n > APAK_JNI_MAXARGS) return -1;
    *nargs = n;
    return 0;
}

static char fieldType(const char *sig) {
    if (!sig || !*sig) return 'L';
    if (*sig == '[' || *sig == 'L') return 'L';
    return strchr("ZBCSIJFD", *sig) ? *sig : 'L';
}

static const char *defaultName(char t) {
    switch (t) {
        case 'V': return "nothing";
        case 'Z': return "false";
        case 'L': return "null";
        case 'F':
        case 'D': return "0.0";
        default: return "0";
    }
}

/* ── class registry ─────────────────────────────────────────────────── */

static void normalizeName(const char *in, char *out, size_t cap) {
    size_t n = 0;
    if (!in) in = "";
    /* A binary name in the default package is spelled ".Name" by the JNI
     * bindings Slint uses; the leading dot is not part of the class name. */
    while (*in == '.' || *in == '/') in++;
    while (*in && n + 1 < cap) {
        out[n++] = *in == '.' ? '/' : *in;
        in++;
    }
    out[n] = '\0';
}

static ApakJClass *registeredLocked(const char *name) {
    ApakJClass *c;
    for (c = g_classes[strHash(name) % CLASS_BUCKETS]; c; c = c->next)
        if (strcmp(c->name, name) == 0) return c;
    return NULL;
}

static ApakJClass *newClassLocked(const char *name, const char *superName) {
    ApakJClass *c = (ApakJClass *)calloc(1, sizeof *c);
    uint32_t b;
    if (!c) return NULL;
    c->obj.magic = OBJ_MAGIC;
    c->obj.kind = K_CLASS;
    c->obj.flags = F_PERMANENT;
    c->obj.cls = g_classClass;
    c->obj.refs = 1;
    c->name = strdup(name);
    c->superName = superName ? strdup(superName) : NULL;
    b = strHash(name) % CLASS_BUCKETS;
    c->next = g_classes[b];
    g_classes[b] = c;
    return c;
}

static ApakJClass *findClassLocked(const char *name, int allowPhantom);
int apak_dexClassIfaces(const char *name, const char ***out); /* dexvm.c */
static void ifacesAddLocked(ApakJClass *c, const char *name) {
    char **grown;
    if (!c || !name) return;
    if (c->nifaces == c->capIfaces) {
        int cap = c->capIfaces ? c->capIfaces * 2 : 4;
        grown = (char **)realloc(c->ifaces, (size_t)cap * sizeof *grown);
        if (!grown) return;
        c->ifaces = grown;
        c->capIfaces = cap;
    }
    c->ifaces[c->nifaces++] = strdup(name);
}
/* The APK's class_def lists the interfaces of classes the runtime also
 * defines itself (kBase's androidx/activity/ComponentActivity row), so the
 * list is read for every class once, not only for the APK's own phantoms. */
static void loadIfacesLocked(ApakJClass *c) {
    const char **ifaces = NULL;
    int n, i;
    if (!c || c->ifacesLoaded) return;
    c->ifacesLoaded = 1;
    n = apak_dexClassIfaces(c->name, &ifaces);
    for (i = 0; i < n; i++) ifacesAddLocked(c, ifaces[i]);
}

static ApakJClass *superOfLocked(ApakJClass *c) {
    if (!c || c->superResolved) return c ? c->super : NULL;
    c->superResolved = 1;
    if (c == g_objectClass) {
        c->super = NULL;
    } else if (c->superName && strcmp(c->superName, c->name) != 0) {
        c->super = findClassLocked(c->superName, 1);
        if (!c->super) {
            char key[600];
            snprintf(key, sizeof key, "nosuper %s", c->superName);
            apak_jniLogOnce(key, "class %s extends %s, which nothing implements — linked to java/lang/Object",
                            c->name, c->superName);
            c->super = g_objectClass;
        }
    } else {
        c->super = g_objectClass;
    }
    /* never a cycle */
    {
        ApakJClass *k = c->super;
        int depth = 0;
        while (k && depth++ < 64) {
            if (k == c) {
                c->super = g_objectClass;
                break;
            }
            k = k->superResolved ? k->super : NULL;
        }
    }
    if (c->super && c->super->stringKind) c->stringKind = 1;
    return c->super;
}

/* The runtime's own tables describe classes, not interfaces; a cast to
 * java.util.Collection from an ArrayList needs this list, which the APK's
 * class_def can never supply for a framework class. */
void apak_jniDefineBaseIfaces(const ApakJIfaceDef *defs) {
    int i;
    for (i = 0; defs && defs[i].cls; i++) {
        ApakJClass *c;
        lock();
        c = findClassLocked(defs[i].cls, 1);
        if (c) ifacesAddLocked(c, defs[i].iface);
        unlock();
    }
}
static ApakJClass *arrayClassLocked(const char *name) {
    ApakJClass *c = registeredLocked(name);
    if (c) return c;
    c = newClassLocked(name, "java/lang/Object");
    if (!c) return NULL;
    c->arrayElem = (name[1] == 'L' || name[1] == '[') ? 'L' : name[1];
    return c;
}

/* The APK's DEX classes become phantom classes; everything else unknown is
 * NULL (or a phantom with ANDROIDPAK_JNI_UNKNOWN=phantom). */
static ApakJClass *findClassLocked(const char *rawName, int allowPhantom) {
    char name[512];
    ApakJClass *c;
    const char *super = NULL;
    normalizeName(rawName, name, sizeof name);
    if (!name[0]) return NULL;
    c = registeredLocked(name);
    if (c) {
        loadIfacesLocked(c);
        return c;
    }
    if (name[0] == '[') return arrayClassLocked(name);
    if (!allowPhantom) return NULL;
    if (g_cfg.classInApk && g_cfg.classInApk(name, &super)) {
        char key[600];
        c = newClassLocked(name, super ? super : "java/lang/Object");
        if (!c) return NULL;
        c->phantom = 1;
        c->fromApk = 1;
        loadIfacesLocked(c);
        reportAdd(&g_apkClasses, &g_nApkClasses, name);
        snprintf(key, sizeof key, "apk %s", name);
        apak_jniLogOnce(key, "class %s is the APK's Java code (extends %s) — no implementation here; its members "
                             "answer with defaults", name, super ? super : "java/lang/Object");
        return c;
    }
    if (g_unknownPhantom) {
        char key[600];
        c = newClassLocked(name, "java/lang/Object");
        if (!c) return NULL;
        c->phantom = 1;
        /* not counted as an unknown class (the lookup did not fail) nor as an APK
         * class without implementation (it is a framework class this runtime
         * does not model); the line below names it once */
        snprintf(key, sizeof key, "phantom %s", name);
        apak_jniLogOnce(key, "class %s is unknown — phantom (ANDROIDPAK_JNI_UNKNOWN=phantom)", name);
        return c;
    }
    return NULL;
}

/* A Java activity runs through the DEX interpreter, which must be able to hold
 * an object of every framework class the app's code constructs, even one this
 * runtime does not model (ViewPager's android/widget/Scroller, androidx's
 * DataSetObservable). Phantom classes answer defaults and are listed in the
 * report; the alternative is an onCreate that aborts on NoClassDefFoundError. */
static int g_unknownPhantomWanted;
void apak_jniUnknownClassesBecomePhantoms(void) {
    lock();
    g_unknownPhantomWanted = 1;
    g_unknownPhantom = 1;
    unlock();
}

static void computeLayoutLocked(ApakJClass *c) {
    ApakJClass *s;
    int32_t base;
    size_t i;
    if (!c || c->linked) return;
    s = superOfLocked(c);
    if (s) computeLayoutLocked(s);
    base = s ? s->instanceFields : 0;
    for (i = 0; i < c->nfields; i++) {
        ApakJField *f = c->fields[i];
        if (!f->isStatic && !f->phantom) f->slot = base++;
    }
    c->instanceFields = base;
    c->linked = 1;
}

static ApakJMethod *newMethodLocked(ApakJClass *c, const char *name, const char *sig, int isStatic, ApakJImpl impl,
                                    int phantom) {
    ApakJMethod *m;
    if (c->nmethods == c->capMethods) {
        size_t cap = c->capMethods ? c->capMethods * 2 : 8;
        ApakJMethod **grown = (ApakJMethod **)realloc(c->methods, cap * sizeof *grown);
        if (!grown) return NULL;
        c->methods = grown;
        c->capMethods = cap;
    }
    m = (ApakJMethod *)calloc(1, sizeof *m);
    if (!m) return NULL;
    m->magic = METH_MAGIC;
    m->cls = c;
    m->name = strdup(name);
    m->sig = strdup(sig);
    m->isStatic = isStatic;
    m->phantom = phantom;
    m->impl = impl;
    m->access = isStatic ? 9 : 1;
    if (parseSig(sig, m->args, &m->nargs, &m->ret) != 0) {
        m->nargs = 0;
        m->ret = 'V';
        apak_jniLogOnce(sig, "malformed method descriptor %s.%s%s — treated as ()V", c->name, name, sig);
    }
    c->methods[c->nmethods++] = m;
    return m;
}

static ApakJField *newFieldLocked(ApakJClass *c, const char *name, const char *sig, int isStatic, int phantom) {
    ApakJField *f;
    if (c->nfields == c->capFields) {
        size_t cap = c->capFields ? c->capFields * 2 : 8;
        ApakJField **grown = (ApakJField **)realloc(c->fields, cap * sizeof *grown);
        if (!grown) return NULL;
        c->fields = grown;
        c->capFields = cap;
    }
    f = (ApakJField *)calloc(1, sizeof *f);
    if (!f) return NULL;
    f->magic = FIELD_MAGIC;
    f->cls = c;
    f->name = strdup(name);
    f->sig = strdup(sig);
    f->isStatic = isStatic;
    f->phantom = phantom;
    f->type = fieldType(sig);
    f->slot = -1;
    c->fields[c->nfields++] = f;
    return f;
}

/* A fill row (kObject) must not put Object's own equals/hashCode/toString on
 * a class whose parent already answers them: LinkedHashSet was listed with a
 * kObject row after java.util.HashSet, so the fill added obj_equals on the
 * child and shadowed HashSet's set-comparing equals. Room compares its
 * schema sets with LinkedHashSet.equals, so two equal sets came back false. */
static int ancestorHasMethodLocked(ApakJClass *p, const char *name, const char *sig, int isStatic) {
    int depth = 0;
    while (p && depth++ < 32) {
        size_t k;
        if (p->name && strcmp(p->name, "java/lang/Object") == 0) break;
        for (k = 0; k < p->nmethods; k++) {
            ApakJMethod *m = p->methods[k];
            if (m->isStatic == isStatic && strcmp(m->name, name) == 0 && strcmp(m->sig, sig) == 0 && m->impl)
                return 1;
        }
        if (!p->superName) break;
        p = registeredLocked(p->superName);
    }
    return 0;
}
static void defineClass(const ApakJClassDef *def, int fillOnly) {
    ApakJClass *c;
    size_t i;
    if (!def || !def->name) return;
    lock();
    c = registeredLocked(def->name);
    if (!c) c = newClassLocked(def->name, def->super);
    if (!c) {
        unlock();
        return;
    }
    c->phantom = 0;
    /* A fill row (kObject) only adds missing members. It must not replace the
     * superclass or members a real row already gave the class: java.util.List is
     * declared with super Collection and its methods, then a later kObject row
     * saying "List exists" used to reset its super to Object and hide every
     * List method. */
    if (def->super && (!fillOnly || !c->superName ||
                       (strcmp(c->superName, "java/lang/Object") == 0 &&
                        strcmp(def->super, "java/lang/Object") != 0))) {
        free(c->superName);
        c->superName = strdup(def->super);
        c->superResolved = 0;
        c->super = NULL;
    }
    for (i = 0; def->methods && def->methods[i].name; i++) {
        const ApakJMethodDef *md = &def->methods[i];
        size_t k;
        ApakJMethod *existing = NULL;
        for (k = 0; k < c->nmethods; k++) {
            ApakJMethod *m = c->methods[k];
            if (m->isStatic == md->isStatic && strcmp(m->name, md->name) == 0 && strcmp(m->sig, md->sig) == 0)
                existing = m;
        }
        if (existing && fillOnly && !existing->phantom) {
            continue;
        }
        if (!existing && fillOnly && c->superName &&
            ancestorHasMethodLocked(registeredLocked(c->superName), md->name, md->sig, md->isStatic)) {
            continue;
        }
        if (existing) {
            existing->impl = md->impl;
            existing->phantom = 0;
            existing->access = md->isStatic ? 9 : 1;
        } else {
            newMethodLocked(c, md->name, md->sig, md->isStatic, md->impl, 0);
        }
    }
    for (i = 0; def->fields && def->fields[i].name; i++) {
        const ApakJFieldDef *fd = &def->fields[i];
        size_t k;
        int found = 0;
        for (k = 0; k < c->nfields; k++)
            if (c->fields[k]->isStatic == fd->isStatic && strcmp(c->fields[k]->name, fd->name) == 0) found = 1;
        if (!found) newFieldLocked(c, fd->name, fd->sig, fd->isStatic, 0);
    }
    unlock();
}

void apak_jniDefine(const ApakJClassDef *def) { defineClass(def, 0); }

void apak_jniDefineFill(const ApakJClassDef *def) { defineClass(def, 1); }

void apak_jniDefineAll(const ApakJClassDef *defs) {
    size_t i;
    for (i = 0; defs && defs[i].name; i++) apak_jniDefine(&defs[i]);
}

/* ── UTF-16 ⇄ modified UTF-8 ────────────────────────────────────────── */

static int32_t utf8ToUtf16(const char *in, size_t len, uint16_t *out) {
    const uint8_t *p = (const uint8_t *)in, *end = p + len;
    int32_t n = 0;
    while (p < end) {
        uint32_t c = *p;
        if (c < 0x80) {
            p++;
        } else if ((c & 0xe0) == 0xc0 && p + 1 < end && (p[1] & 0xc0) == 0x80) {
            c = ((c & 0x1f) << 6) | (p[1] & 0x3f);
            p += 2;
        } else if ((c & 0xf0) == 0xe0 && p + 2 < end && (p[1] & 0xc0) == 0x80 && (p[2] & 0xc0) == 0x80) {
            c = ((c & 0x0f) << 12) | ((uint32_t)(p[1] & 0x3f) << 6) | (p[2] & 0x3f);
            p += 3;
        } else if ((c & 0xf8) == 0xf0 && p + 3 < end && (p[1] & 0xc0) == 0x80 && (p[2] & 0xc0) == 0x80 &&
                   (p[3] & 0xc0) == 0x80) {
            c = ((c & 0x07) << 18) | ((uint32_t)(p[1] & 0x3f) << 12) | ((uint32_t)(p[2] & 0x3f) << 6) | (p[3] & 0x3f);
            p += 4;
            if (c >= 0x10000) {
                c -= 0x10000;
                if (out) {
                    out[n] = (uint16_t)(0xd800 + (c >> 10));
                    out[n + 1] = (uint16_t)(0xdc00 + (c & 0x3ff));
                }
                n += 2;
                continue;
            }
        } else {
            c = 0xfffd;
            p++;
        }
        if (out) out[n] = (uint16_t)c;
        n++;
    }
    return n;
}

static size_t mutf8Len(const uint16_t *s, int32_t len) {
    size_t n = 0;
    int32_t i;
    for (i = 0; i < len; i++) n += (s[i] != 0 && s[i] < 0x80) ? 1 : s[i] < 0x800 ? 2 : 3;
    return n;
}

static size_t toMutf8(const uint16_t *s, int32_t len, char *out) {
    size_t n = 0;
    int32_t i;
    for (i = 0; i < len; i++) {
        uint16_t c = s[i];
        if (c != 0 && c < 0x80) {
            out[n++] = (char)c;
        } else if (c < 0x800) {
            out[n++] = (char)(0xc0 | (c >> 6));
            out[n++] = (char)(0x80 | (c & 0x3f));
        } else {
            out[n++] = (char)(0xe0 | (c >> 12));
            out[n++] = (char)(0x80 | ((c >> 6) & 0x3f));
            out[n++] = (char)(0x80 | (c & 0x3f));
        }
    }
    out[n] = '\0';
    return n;
}

/* ── objects ─────────────────────────────────────────────────────────── */

/* Every object this runtime creates for Java starts with one reference, held by
 * whoever created it: a native method that builds an object and returns it keeps
 * that reference for its caller (the return path in invoke() then makes it a
 * local of the calling frame as well), so nothing the native does while it is
 * still running — dropping a temporary, freeing a state that outlived its use —
 * can leave the caller with a pointer that was already destroyed. An object that
 * is created with no reference at all is destroyed by the first cleanup that
 * touches it, which is what `the game used a JNI reference after deleting it`
 * reported for a drawable a native had just returned. */
static ApakJObject *allocObject(ApakJClass *cls, int kind) {
    ApakJObject *o = (ApakJObject *)calloc(1, sizeof *o);
    if (!o) return NULL;
    o->magic = OBJ_MAGIC;
    o->kind = (uint16_t)kind;
    o->cls = cls;
    o->refs = 1;
    return o;
}

static ApakJObject *newStringObj(const uint16_t *chars, int32_t len) {
    ApakJObject *o = allocObject(g_stringClass, K_STRING);
    size_t ulen;
    if (!o) return NULL;
    if (len < 0) len = 0;
    o->u.s.chars = (uint16_t *)malloc(((size_t)len + 1) * sizeof(uint16_t));
    ulen = mutf8Len(chars, len);
    o->u.s.utf = (char *)malloc(ulen + 1);
    if (!o->u.s.chars || !o->u.s.utf) {
        free(o->u.s.chars);
        free(o->u.s.utf);
        free(o);
        return NULL;
    }
    if (len) memcpy(o->u.s.chars, chars, (size_t)len * sizeof(uint16_t));
    o->u.s.chars[len] = 0;
    o->u.s.len = len;
    o->u.s.utfLen = (int32_t)toMutf8(o->u.s.chars, len, o->u.s.utf);
    return o;
}

static void stringReplace(ApakJObject *o, const uint16_t *chars, int32_t len) {
    ApakJObject *fresh = newStringObj(chars, len);
    if (!fresh) return;
    free(o->u.s.chars);
    free(o->u.s.utf);
    o->u.s = fresh->u.s;
    free(fresh);
}

static ApakJObject *newStringUtf8(const char *utf8) {
    size_t len;
    int32_t n;
    uint16_t *buf;
    ApakJObject *o;
    if (!utf8) return NULL;
    len = strlen(utf8);
    n = utf8ToUtf16(utf8, len, NULL);
    buf = (uint16_t *)malloc(((size_t)n + 1) * sizeof *buf);
    if (!buf) return NULL;
    utf8ToUtf16(utf8, len, buf);
    o = newStringObj(buf, n);
    free(buf);
    return o;
}

static size_t elemSize(char t) {
    switch (t) {
        case 'Z':
        case 'B': return 1;
        case 'C':
        case 'S': return 2;
        case 'I':
        case 'F': return 4;
        case 'J':
        case 'D': return 8;
        default: return sizeof(void *);
    }
}

static ApakJObject *newArrayLocked(char elem, int32_t len, const char *elemClass) {
    char name[512];
    ApakJClass *cls;
    ApakJObject *o;
    if (len < 0) return NULL;
    if (elem == 'L') {
        const char *ec = elemClass && *elemClass ? elemClass : "java/lang/Object";
        if (ec[0] == '[') snprintf(name, sizeof name, "[%s", ec);
        else snprintf(name, sizeof name, "[L%s;", ec);
    } else {
        snprintf(name, sizeof name, "[%c", elem);
    }
    cls = arrayClassLocked(name);
    o = allocObject(cls, K_ARRAY);
    if (!o) return NULL;
    o->u.a.elem = elem;
    o->u.a.len = len;
    o->u.a.data = calloc(len ? (size_t)len : 1, elemSize(elem));
    if (!o->u.a.data) {
        free(o);
        return NULL;
    }
    return o;
}

static int isStringClass(ApakJClass *c) {
    int depth = 0;
    while (c && depth++ < 64) {
        if (c == g_stringClass || c->stringKind) return 1;
        c = superOfLocked(c);
    }
    return 0;
}

static ApakJObject *newInstanceLocked(ApakJClass *cls) {
    ApakJObject *o;
    if (!cls) return NULL;
    if (isStringClass(cls)) return newStringObj(NULL, 0);
    computeLayoutLocked(cls);
    o = allocObject(cls, K_INSTANCE);
    if (!o) return NULL;
    if (cls->instanceFields > 0) {
        o->fields = (ApakJValue *)calloc((size_t)cls->instanceFields, sizeof *o->fields);
        if (!o->fields) {
            free(o);
            return NULL;
        }
        o->nfields = cls->instanceFields;
    }
    return o;
}

static void releaseLocked(ApakJObject *o);

static void finalFree(ApakJObject *o) {
    PhantomSlot *s = o->extra;
    while (s) {
        PhantomSlot *next = s->next;
        free(s);
        s = next;
    }
    if (o->kind == K_STRING) {
        free(o->u.s.chars);
        free(o->u.s.utf);
    } else if (o->kind == K_ARRAY) {
        free(o->u.a.data);
    }
    free(o->fields);
    if (o->monitor) {
        pthread_mutex_destroy(o->monitor);
        free(o->monitor);
    }
    free(o);
}

/* ANDROIDPAK_JNI_DEBUG=1: the local-reference bookkeeping for drawable
 * objects, which is what makes a returned object's death visible. */
static int jniDebugOn(void) {
    static int on = -1;
    if (on < 0) {
        const char *e = getenv("ANDROIDPAK_JNI_DEBUG");
        on = e && *e && strcmp(e, "0") != 0;
    }
    return on;
}

static void destroyLocked(ApakJObject *o) {
    ApakJClass *k;
    PhantomSlot *s;
    int depth = 0;
    if (o->kind == K_ARRAY && o->u.a.elem == 'L') {
        ApakJObject **items = (ApakJObject **)o->u.a.data;
        int32_t i;
        for (i = 0; i < o->u.a.len; i++) {
            ApakJObject *v = items[i];
            items[i] = NULL;
            if (v) releaseLocked(v);
        }
    }
    for (k = o->kind == K_INSTANCE ? o->cls : NULL; k && depth++ < 64; k = k->superResolved ? k->super : NULL) {
        size_t i;
        for (i = 0; i < k->nfields; i++) {
            ApakJField *f = k->fields[i];
            if (!f->isStatic && f->type == 'L' && f->slot >= 0 && f->slot < o->nfields && o->fields[f->slot].l) {
                ApakJObject *v = (ApakJObject *)o->fields[f->slot].l;
                o->fields[f->slot].l = NULL;
                releaseLocked(v);
            }
        }
    }
    for (s = o->extra; s; s = s->next) {
        if (s->field->type == 'L' && s->v.l) {
            ApakJObject *v = (ApakJObject *)s->v.l;
            s->v.l = NULL;
            releaseLocked(v);
        }
    }
    if (o->freePayload && o->payload) o->freePayload(o->payload);
    o->payload = NULL;
    o->magic = DEAD_MAGIC;
    if (g_dead[g_deadPos]) finalFree(g_dead[g_deadPos]);
    g_dead[g_deadPos] = o;
    g_deadPos = (g_deadPos + 1) % QUARANTINE;
}

/* A permanent object is rooted, not exempt from counting. While an activity is
 * the running screen every reference taken on it (the window's view tags, the
 * layout inflater's context, ...) is counted as usual, because the screen stops
 * being permanent when another screen starts: the releases that then happen
 * (androidx replaces the four view-tree owner tags, the inflater switches
 * context) must land on counts that exist. Skipping the count while rooted made
 * the first screen die under its own startActivity()'s finish() call. */
static void retainLocked(ApakJObject *o) {
    if (o && o->magic == OBJ_MAGIC) o->refs++;
}

static void releaseLocked(ApakJObject *o) {
    if (!o || o->magic != OBJ_MAGIC) return;
    if (o->refs > 0) o->refs--;
    if (o->flags & F_PERMANENT) return; /* rooted: kept alive, its count still moves */
    if (o->refs <= 0) {
        o->refs = 0;
        destroyLocked(o);
    }
}

/* Validate a handle coming from the game. */
static ApakJObject *obj(const void *p) {
    ApakJObject *o = (ApakJObject *)p;
    if (!o) return NULL;
    /* A truncated 32-bit handle is not an object; fail closed rather than
     * following an address the DEX passed by mistake. */
    if ((uintptr_t)p < 4096) return NULL;
    if (o->magic == OBJ_MAGIC) return o;
    if (o->magic == DEAD_MAGIC) {
        apak_jniLogOnce("dead-ref", "the game used a JNI reference after deleting it — treated as null");
        return NULL;
    }
    apak_jniLogOnce("bad-ref", "the game passed %p, which is not a JNI reference — treated as null", p);
    return NULL;
}
int apak_jniIsObject(const void *p) { return obj(p) != NULL; }

static ApakJClass *cls(const void *p) {
    ApakJObject *o = obj(p);
    if (o && o->kind == K_CLASS) return (ApakJClass *)o;
    if (o) apak_jniLogOnce("not-class", "a jobject was passed where a jclass belongs — treated as null");
    return NULL;
}

static ApakJMethod *meth(const void *p) {
    ApakJMethod *m = (ApakJMethod *)p;
    if (!m) return NULL;
    if (m->magic == METH_MAGIC) return m;
    apak_jniLogOnce("bad-mid", "the game passed %p, which is not a jmethodID — call ignored", p);
    return NULL;
}

static ApakJField *fld(const void *p) {
    ApakJField *f = (ApakJField *)p;
    if (!f) return NULL;
    if (f->magic == FIELD_MAGIC) return f;
    apak_jniLogOnce("bad-fid", "the game passed %p, which is not a jfieldID — access ignored", p);
    return NULL;
}

/* ── environments, threads, local references ───────────────────────── */

static void envDestroy(void *p);

static void keyInit(void) {
    pthread_once(&g_lockOnce, initLock);
    pthread_key_create(&g_envKey, envDestroy);
}
static pthread_once_t g_keyOnce = PTHREAD_ONCE_INIT;

/* Every env this thread table created, so a frame can drain the zones of the
 * threads that are not the one drawing — the job generator's worker, for one.
 * Zone entries are only references the runtime added itself, and a release can
 * never destroy an object (see the zone's rule), so draining another thread's
 * zone is safe under the lock. */
static ApakJEnv *g_envs[16];
static int g_nenvs;

static ApakJEnv *newEnv(void) {
    ApakJEnv *e = (ApakJEnv *)calloc(1, sizeof *e);
    if (!e) return NULL;
    e->functions = g_table;
    e->magic = ENV_MAGIC;
    lock();
    if (g_nenvs < (int)(sizeof g_envs / sizeof g_envs[0])) g_envs[g_nenvs++] = e;
    unlock();
    return e;
}

static void envClearLocked(ApakJEnv *e) {
    size_t i;
    for (i = e->nlocals; i > 0; i--) releaseLocked(e->locals[i - 1]);
    e->nlocals = 0;
    for (i = e->nzone; i > 0; i--) releaseLocked(e->zone[i - 1]);
    e->nzone = 0;
    e->nframes = 0;
    if (e->pending) releaseLocked(e->pending);
    e->pending = NULL;
}

static void envDestroy(void *p) {
    ApakJEnv *e = (ApakJEnv *)p;
    int i;
    if (!e || e == g_mainEnv) return;
    lock();
    envClearLocked(e);
    for (i = 0; i < g_nenvs; i++)
        if (g_envs[i] == e) {
            memmove(&g_envs[i], &g_envs[i + 1], (size_t)(g_nenvs - i - 1) * sizeof *g_envs);
            g_nenvs--;
            break;
        }
    unlock();
    e->magic = 0;
    free(e->locals);
    free(e->frames);
    free(e->zone);
    free(e);
}

static ApakJEnv *threadEnv(int create) {
    ApakJEnv *e;
    pthread_once(&g_keyOnce, keyInit);
    e = (ApakJEnv *)pthread_getspecific(g_envKey);
    if (!e && create) {
        e = newEnv();
        if (e) pthread_setspecific(g_envKey, e);
    }
    return e;
}

static ApakJEnv *E(void *env) {
    ApakJEnv *e = (ApakJEnv *)env;
    if (e && e->magic == ENV_MAGIC) return e;
    return threadEnv(1);
}

static void addLocalLocked(ApakJEnv *e, ApakJObject *o) {
    if (!e || !o || o->magic != OBJ_MAGIC || (o->flags & F_PERMANENT)) return;
    if (e->nlocals == e->capLocals) {
        size_t cap = e->capLocals ? e->capLocals * 2 : 64;
        ApakJObject **grown = (ApakJObject **)realloc(e->locals, cap * sizeof *grown);
        if (!grown) return; /* the object stays floating: never freed, never dangling */
        e->locals = grown;
        e->capLocals = cap;
    }
    e->locals[e->nlocals++] = o;
    o->refs++;
    if (e->nlocals % 16384 == 0)
        fprintf(stderr, JNI_TAG "warning: a thread holds %zu local references (the game never deletes them)\n",
                e->nlocals);
}

static void zoneAddLocked(ApakJEnv *e, ApakJObject *o);

/* A reference for whoever asked. Every JNI function that hands an object back
 * goes through here (`NewObject`, `AllocObject`, `NewStringUTF`, the field
 * getters, `ToReflectedMethod`, ...), so this one place decides the owner:
 * a native method's JNI local, or the runtime's zone. See "the interpreter's
 * zone" below for the rule and why a zone drain is safe. */
static void *localRef(ApakJEnv *e, ApakJObject *o) {
    if (!o) return NULL;
    lock();
    if (e && !(o->flags & F_PERMANENT) && (e->interpDepth > 0 || e->nativeDepth == 0))
        zoneAddLocked(e, o);
    else
        addLocalLocked(e, o);
    unlock();
    return o;
}

/* ── the interpreter's zone ───────────────────────────────────────────
 *
 * OWNERSHIP RULE. A reference this runtime adds to an object it returns has
 * exactly one owner, and who that is depends on who asked:
 *
 *   * a NATIVE method (`nativeDepth > 0`: a game's or a helper library's own
 *     JNI code, running inside the `ffiCall` that entered it) gets a JNI local
 *     reference in its thread's list. The native owns it: DeleteLocalRef,
 *     PopLocalFrame and thread exit are what release it, exactly as JNI says,
 *     and nothing here ever drains that list behind the native's back.
 *   * the RUNTIME'S own code — the DEX interpreter (`interpDepth > 0`: a
 *     `Call*Method` or `Get*Field` made by interpreted Java bytecode) and this
 *     runtime's C method implementations — gets a reference in this zone. The
 *     zone is owned by the runtime and released at the enclosing drawn frame's
 *     end, which is the point where the work that asked is over.
 *
 * Why the zone is safe to drain, and why it cannot free something that is
 * still needed: every object starts with the reference its creator holds
 * (`allocObject` sets refs = 1) and every field, static field and object-array
 * slot that stores it takes a reference of its own (`fieldSet`, `staticSet`,
 * `apak_jniArraySet`). The zone adds one more. Draining releases *only that
 * one*: an object the app stored anywhere keeps at least one reference and
 * stays alive, and an object nothing else holds keeps the creator's reference,
 * exactly as it does today for a native caller that forgets DeleteLocalRef.
 * So a drain can never destroy an object, and no reference the app or a Java
 * caller owns is touched. What it does stop is the unbounded growth: before
 * this, every interpreted call and field read added a local to a frame that
 * never ended, and the Sudoku launch held 12,000,000+ of them.
 */
static void zoneAddLocked(ApakJEnv *e, ApakJObject *o) {
    if (!e || !o || o->magic != OBJ_MAGIC || (o->flags & F_PERMANENT)) return;
    if (e->nzone == e->capZone) {
        size_t cap = e->capZone ? e->capZone * 2 : 256;
        ApakJObject **grown = (ApakJObject **)realloc(e->zone, cap * sizeof *grown);
        if (!grown) return; /* stays alive on its creator's reference */
        e->zone = grown;
        e->capZone = cap;
    }
    e->zone[e->nzone++] = o;
    o->refs++;
    if (e->nzone > e->zonePeak) e->zonePeak = e->nzone;
}

void apak_jniInterpEnter(void) {
    ApakJEnv *e = threadEnv(1);
    if (e) e->interpDepth++;
}

void apak_jniInterpLeave(void) {
    ApakJEnv *e = threadEnv(0);
    if (e && e->interpDepth > 0) e->interpDepth--;
}


/* Release every reference a zone holds, and say how many. A frame drains every
 * env this runtime created: the work of one drawn frame can leave references in
 * more than one (the drawing thread's and a job worker's), and a drain only
 * ever drops the reference the runtime added, so no object can die of it. */
static size_t zoneDrainLocked(ApakJEnv *e) {
    size_t n = 0;
    if (!e) return 0;
    n = e->nzone;
    while (e->nzone > 0) releaseLocked(e->zone[--e->nzone]);
    e->zoneReleased += n;
    return n;
}

size_t apak_jniZoneDrain(void) {
    ApakJEnv *own = threadEnv(0);
    size_t n = 0;
    int i;
    lock();
    n += zoneDrainLocked(own);
    for (i = 0; i < g_nenvs; i++)
        if (g_envs[i] != own) n += zoneDrainLocked(g_envs[i]);
    unlock();
    return n;
}

/* The measured peak: the most references any thread's zone ever held at once,
 * and how many were released in all. */
size_t apak_jniZonePeak(void) {
    size_t peak = 0;
    int i;
    lock();
    for (i = 0; i < g_nenvs; i++)
        if (g_envs[i]->zonePeak > peak) peak = g_envs[i]->zonePeak;
    unlock();
    return peak;
}

size_t apak_jniZoneReleased(void) {
    size_t n = 0;
    int i;
    lock();
    for (i = 0; i < g_nenvs; i++) n += g_envs[i]->zoneReleased;
    unlock();
    return n;
}

/* The references a native caller's frames hold on this thread. Nothing drains
 * these — their owner is the native code — so this is the number a game that
 * never calls DeleteLocalRef makes visible. */
size_t apak_jniLocalCount(void) {
    ApakJEnv *e = threadEnv(0);
    return e ? e->nlocals : 0;
}

static int pushFrame(ApakJEnv *e) {
    lock();
    if (e->nframes == e->capFrames) {
        size_t cap = e->capFrames ? e->capFrames * 2 : 16;
        size_t *grown = (size_t *)realloc(e->frames, cap * sizeof *grown);
        if (!grown) {
            unlock();
            return -1;
        }
        e->frames = grown;
        e->capFrames = cap;
    }
    e->frames[e->nframes++] = e->nlocals;
    unlock();
    return 0;
}

static void popFrameLocked(ApakJEnv *e) {
    size_t start;
    if (!e->nframes) return;
    start = e->frames[--e->nframes];
    while (e->nlocals > start) releaseLocked(e->locals[--e->nlocals]);
}

/* ── exceptions ─────────────────────────────────────────────────────── */

static void setPending(ApakJEnv *e, ApakJObject *t) {
    lock();
    retainLocked(t);
    if (e->pending) releaseLocked(e->pending);
    e->pending = t;
    unlock();
}

static ApakJObject *newThrowableLocked(ApakJClass *c, const char *message) {
    ApakJObject *t;
    if (!c) c = g_throwableClass;
    t = newInstanceLocked(c);
    if (t && message) {
        t->payload = strdup(message);
        t->freePayload = free;
    }
    return t;
}

void apak_jniThrow(void *env, const char *className, const char *message) {
    ApakJEnv *e = E(env);
    ApakJObject *t;
    ApakJClass *k;
    if (getenv("ANDROIDRT_EXC_DEBUG"))
        fprintf(stderr, "[exc] throw %s: %s\n", className ? className : "?", message ? message : "");
    lock();
    k = findClassLocked(className, 1);
    t = newThrowableLocked(k, message);
    if (!t) {
        /* Never drop a throw: an unset exception turns a caught Java error
         * into a silent return that later looks like an internal VM fault. */
        if (getenv("ANDROIDRT_EXC_DEBUG"))
            fprintf(stderr, "[exc] throw could not make %s (class=%s, throwable=%s); using %s\n",
                    className ? className : "?", k ? "found" : "missing",
                    g_throwableClass ? "found" : "missing", g_objectClass ? "Object" : "none");
        t = allocObject(g_throwableClass ? g_throwableClass : g_objectClass, K_INSTANCE);
        if (t && message) {
            t->payload = strdup(message);
            t->freePayload = free;
        }
    }
    unlock();
    if (t) setPending(e, t);
}

int apak_jniExceptionPending(void *env) {
    ApakJEnv *e = E(env);
    return e && e->pending != NULL;
}

static void describe(ApakJObject *t, const char *where) {
    ApakJObject *cur = t;
    int depth;
    for (depth = 0; cur && depth < 32; depth++) {
        const char *msg = (const char *)cur->payload;
        ApakJValue cv;
        fprintf(stderr, JNI_TAG "%s%s%s: %s%s%s\n",
                depth == 0 ? "exception" : "caused by",
                where && depth == 0 ? " in " : "", where && depth == 0 ? where : "",
                cur && cur->cls ? cur->cls->name : "?", msg ? ": " : "", msg ? msg : "");
        memset(&cv, 0, sizeof cv);
        if (apak_jniFieldGet(cur, "cause", &cv) != 0 || !cv.l || cv.l == cur) break;
        cur = (ApakJObject *)cv.l;
    }
}

void apak_jniExceptionReport(void *env, const char *where) {
    ApakJEnv *e = E(env);
    ApakJObject *t;
    lock();
    t = e->pending;
    e->pending = NULL;
    unlock();
    if (!t) return;
    describe(t, where);
    lock();
    releaseLocked(t);
    unlock();
}

/* Log the pending exception but leave it pending: a class whose static
 * initialiser throws keeps that throwable for the caller to see, and the log
 * still needs its class and message to say what went wrong. */
void apak_jniExceptionLogKeep(void *env, const char *where) {
    ApakJEnv *e = E(env);
    ApakJObject *t;
    lock();
    t = e->pending;
    unlock();
    if (t) describe(t, where);
}

static ApakJMethod *findMethodLocked(ApakJClass *start, const char *name, const char *sig, int isStatic);
/* Does the object's class (or a parent or interface) answer this member with
 * real code? Used where a caller wants to try an optional method, such as
 * Comparable.compareTo during a natural-order sort, without turning the
 * absence into a phantom-member report. */
int apak_jniHasMethod(const void *obj, const char *name, const char *sig) {
    ApakJObject *o = (ApakJObject *)obj;
    ApakJMethod *m;
    if (!o || !o->cls) return 0;
    lock();
    m = findMethodLocked(o->cls, name, sig, 0);
    unlock();
    return m && m->impl != NULL;
}

/* ── members ─────────────────────────────────────────────────────────── */

/* A default method is inherited exactly like a superclass method, and a
 * minSdk-24 DEX keeps an interface's Java 8 bodies as real code on the
 * interface. Walking only the superclass chain missed them, so `hf1.c(...)`
 * — a call on an app class that implements an interface with a default body
 * — answered null and the Fossify apps died in onCreate. */
static ApakJMethod *findIfaceMethodLocked(ApakJClass *c, const char *name, const char *sig, int isStatic,
                                          int depth) {
    int i;
    if (!c || depth > 8) return NULL;
    loadIfacesLocked(c);
    for (i = 0; i < c->nifaces; i++) {
        ApakJClass *k = findClassLocked(c->ifaces[i], 1);
        ApakJMethod *d;
        size_t j;
        if (!k || k == c) continue;
        for (j = 0; j < k->nmethods; j++) {
            ApakJMethod *m = k->methods[j];
            if (m->isStatic == isStatic && m->impl && strcmp(m->name, name) == 0 &&
                strcmp(m->sig, sig) == 0)
                return m;
        }
        d = findIfaceMethodLocked(k, name, sig, isStatic, depth + 1);
        if (d) return d;
    }
    return NULL;
}
static ApakJMethod *findMethodLocked(ApakJClass *start, const char *name, const char *sig, int isStatic) {
    ApakJClass *c = start;
    ApakJMethod *stub = NULL;
    int depth = 0;
    while (c && depth++ < 64) {
        size_t i;
        for (i = 0; i < c->nmethods; i++) {
            ApakJMethod *m = c->methods[i];
            if (m->isStatic != isStatic || strcmp(m->name, name) != 0 || strcmp(m->sig, sig) != 0) continue;
            /* A stub created before the real method existed (a lookup that ran
             * while the class's superclass chain was not resolved yet) must not
             * shadow the inherited method it was standing in for: keep walking
             * and answer the stub only if nothing implements it. */
            if (m->impl) return m;
            if (!stub) stub = m;
        }
        c = superOfLocked(c);
    }
    /* A default method can come from an interface implemented by any class in
     * the chain, not only by the receiver class itself: ACRA's collectors
     * inherit Collector.getOrder() through BaseReportFieldCollector, and an
     * interface search on the receiver alone missed it. */
    {
        ApakJClass *walk = start;
        int steps = 0;
        while (walk && steps++ < 64) {
            ApakJMethod *d = findIfaceMethodLocked(walk, name, sig, isStatic, 0);
            if (d && d->impl) return d;
            walk = superOfLocked(walk);
        }
    }
    return stub;
}

static ApakJMethod *lookupMethod(ApakJClass *c, const char *name, const char *sig, int isStatic) {
    ApakJMethod *m;
    if (!c || !name || !sig) return NULL;
    lock();
    m = findMethodLocked(c, name, sig, isStatic);
    if (!m) {
        char key[640];
        m = newMethodLocked(c, name, sig, isStatic, NULL, 1);
        snprintf(key, sizeof key, "%s.%s%s", c->name, name, sig);
        reportAdd(&g_phantomMembers, &g_nPhantomMembers, key);
        if (firstTime(key))
            fprintf(stderr, JNI_TAG "%s %s.%s%s -> not implemented; calls return %s"
                                " (class has %u method(s), super %s)\n",
                    isStatic ? "GetStaticMethodID" : "GetMethodID", c->name, name, sig,
                    defaultName(m ? m->ret : 'V'), (unsigned)c->nmethods,
                    c->super ? c->super->name : "-");

    }
    unlock();
    if (g_trace) fprintf(stderr, JNI_TAG "trace: %s %s.%s%s\n", isStatic ? "GetStaticMethodID" : "GetMethodID",
                         c->name, name, sig);
    return m;
}

/* A field an interface declares is visible through a class that implements
 * it: Glide's CenterCrop.CHARSET is really Key.CHARSET. Java searches the
 * superinterfaces after the superclass chain. */
static ApakJField *findFieldInIfacesLocked(ApakJClass *k, const char *name, const char *sig, int isStatic, int depth) {
    int i;
    if (!k || depth > 16) return NULL;
    loadIfacesLocked(k);
    for (i = 0; i < k->nifaces; i++) {
        ApakJClass *ik = findClassLocked(k->ifaces[i], 1);
        size_t j;
        if (!ik || ik == k) continue;
        for (j = 0; j < ik->nfields; j++) {
            ApakJField *f = ik->fields[j];
            if (f->isStatic == isStatic && strcmp(f->name, name) == 0 && (!sig || strcmp(f->sig, sig) == 0)) return f;
        }
        {
            ApakJField *sub = findFieldInIfacesLocked(ik, name, sig, isStatic, depth + 1);
            if (sub) return sub;
        }
    }
    return NULL;
}

static ApakJField *findFieldLocked(ApakJClass *c, const char *name, const char *sig, int isStatic) {
    int depth = 0;
    while (c && depth++ < 64) {
        size_t i;
        ApakJField *ifield;
        for (i = 0; i < c->nfields; i++) {
            ApakJField *f = c->fields[i];
            if (f->isStatic == isStatic && strcmp(f->name, name) == 0 && (!sig || strcmp(f->sig, sig) == 0)) return f;
        }
        ifield = findFieldInIfacesLocked(c, name, sig, isStatic, 0);
        if (ifield) return ifield;
        c = superOfLocked(c);
    }
    return NULL;
}

static ApakJField *lookupField(ApakJClass *c, const char *name, const char *sig, int isStatic) {
    ApakJField *f;
    if (!c || !name || !sig) return NULL;
    lock();
    computeLayoutLocked(c);
    f = findFieldLocked(c, name, sig, isStatic);
    if (!f) {
        char key[640];
        f = newFieldLocked(c, name, sig, isStatic, 1);
        snprintf(key, sizeof key, "%s.%s:%s", c->name, name, sig);
        reportAdd(&g_phantomMembers, &g_nPhantomMembers, key);
        if (firstTime(key))
            fprintf(stderr, JNI_TAG "%s %s.%s %s -> not implemented; reads return %s until the game stores a value\n",
                    isStatic ? "GetStaticFieldID" : "GetFieldID", c->name, name, sig, defaultName(fieldType(sig)));
    }
    unlock();
    return f;
}

static ApakJValue *slotFor(ApakJObject *o, ApakJField *f, int create) {
    PhantomSlot *s;
    if (f->slot >= 0 && f->slot < o->nfields) return &o->fields[f->slot];
    for (s = o->extra; s; s = s->next)
        if (s->field == f) return &s->v;
    if (!create) return NULL;
    s = (PhantomSlot *)calloc(1, sizeof *s);
    if (!s) return NULL;
    s->field = f;
    s->next = o->extra;
    o->extra = s;
    return &s->v;
}

/* ── natives (registered or exported) ───────────────────────────────── */

static void mangle(const char *s, char *out, size_t cap, int isSig) {
    size_t n = 0;
    const uint8_t *p = (const uint8_t *)s;
    while (*p && n + 7 < cap) {
        uint8_t c = *p;
        if (isSig && (c == '(')) {
            p++;
            continue;
        }
        if (isSig && c == ')') break;
        if (isalnum(c)) out[n++] = (char)c;
        else if (c == '/') out[n++] = '_';
        else if (c == '_') {
            out[n++] = '_';
            out[n++] = '1';
        } else if (c == ';') {
            out[n++] = '_';
            out[n++] = '2';
        } else if (c == '[') {
            out[n++] = '_';
            out[n++] = '3';
        } else {
            n += (size_t)snprintf(out + n, cap - n, "_0%04x", c);
        }
        p++;
    }
    out[n] = '\0';
}

static void *exportedNative(const char *className, const char *name, const char *sig) {
    char mc[512], mm[256], ms[512], sym[1400];
    void *fn;
    if (!g_cfg.resolveSymbol) return NULL;
    mangle(className, mc, sizeof mc, 0);
    mangle(name, mm, sizeof mm, 0);
    snprintf(sym, sizeof sym, "Java_%s_%s", mc, mm);
    fn = g_cfg.resolveSymbol(sym);
    if (fn || !sig) return fn;
    mangle(sig, ms, sizeof ms, 1);
    snprintf(sym, sizeof sym, "Java_%s_%s__%s", mc, mm, ms);
    return g_cfg.resolveSymbol(sym);
}

/* The native for (class chain, name, sig): RegisterNatives first. */
static void *findNativeLocked(ApakJClass *c, const char *name, const char *sig, ApakJClass **owner) {
    int depth = 0;
    ApakJClass *k;
    for (k = c; k && depth++ < 64; k = superOfLocked(k)) {
        size_t i;
        for (i = 0; i < k->nnatives; i++)
            if (strcmp(k->natives[i].name, name) == 0 && strcmp(k->natives[i].sig, sig) == 0) {
                if (owner) *owner = k;
                return k->natives[i].fn;
            }
    }
    depth = 0;
    for (k = c; k && depth++ < 64; k = superOfLocked(k)) {
        void *fn = exportedNative(k->name, name, sig);
        if (fn) {
            if (owner) *owner = k;
            return fn;
        }
    }
    return NULL;
}

typedef uint64_t (*FfiInt)(uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t,
                           uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t,
                           uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t,
                           double, double, double, double, double, double, double, double);
typedef float (*FfiFloat)(uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t,
                          uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t,
                          uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t,
                          double, double, double, double, double, double, double, double);
typedef double (*FfiDouble)(uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t,
                            uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t,
                            uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t, uint64_t,
                            double, double, double, double, double, double, double, double);

/* Call fn(env, thisOrClass, args...) with each argument in the register the
 * ABI assigns it: the first 8 integer-class values in x0-x7 / rdi..r9, the
 * rest on the stack; float/double in v0-v7 / xmm0-7 (a float travels in the
 * low 32 bits). Up to 24 integer-class arguments: AGDK's long
 * onTouchEventNative takes 15 after env and this. */
static int ffiCall(void *fn, ApakJEnv *e, void *thisOrClass, const char *types, int nargs, const ApakJValue *args,
                   char ret, ApakJValue *out) {
    uint64_t gp[24] = { 0 };
    double fp[8] = { 0 };
    int ngp = 0, nfp = 0, i;
    gp[ngp++] = (uint64_t)(uintptr_t)e;
    gp[ngp++] = (uint64_t)(uintptr_t)thisOrClass;
    for (i = 0; i < nargs; i++) {
        char t = types[i];
        if (t == 'F' || t == 'D') {
            union {
                double d;
                float f[2];
                uint64_t u;
            } u;
            if (nfp >= 8) return -1;
            u.u = 0;
            if (t == 'F') u.f[0] = args[i].f;
            else u.d = args[i].d;
            fp[nfp++] = u.d;
        } else {
            uint64_t v;
            if (ngp >= 24) return -1;
            switch (t) {
                case 'Z': v = args[i].z; break;
                case 'B': v = (uint64_t)(int64_t)args[i].b; break;
                case 'C': v = args[i].c; break;
                case 'S': v = (uint64_t)(int64_t)args[i].s; break;
                case 'I': v = (uint64_t)(int64_t)args[i].i; break;
                case 'J': v = (uint64_t)args[i].j; break;
                default: v = (uint64_t)(uintptr_t)args[i].l; break;
            }
            gp[ngp++] = v;
        }
    }
    memset(out, 0, sizeof *out);
    if (ret == 'F') {
        out->f = ((FfiFloat)fn)(                                gp[0], gp[1], gp[2], gp[3], gp[4], gp[5], gp[6], gp[7], gp[8], gp[9],
                                gp[10], gp[11], gp[12], gp[13], gp[14], gp[15], gp[16], gp[17], gp[18], gp[19],
                                gp[20], gp[21], gp[22], gp[23], fp[0], fp[1], fp[2], fp[3], fp[4], fp[5],
                                fp[6], fp[7]);
    } else if (ret == 'D') {
        out->d = ((FfiDouble)fn)(                                 gp[0], gp[1], gp[2], gp[3], gp[4], gp[5], gp[6], gp[7], gp[8], gp[9],
                                 gp[10], gp[11], gp[12], gp[13], gp[14], gp[15], gp[16], gp[17], gp[18], gp[19],
                                 gp[20], gp[21], gp[22], gp[23], fp[0], fp[1], fp[2], fp[3], fp[4], fp[5],
                                 fp[6], fp[7]);
    } else {
        uint64_t r = ((FfiInt)fn)(                                  gp[0], gp[1], gp[2], gp[3], gp[4], gp[5], gp[6], gp[7], gp[8], gp[9],
                                  gp[10], gp[11], gp[12], gp[13], gp[14], gp[15], gp[16], gp[17], gp[18], gp[19],
                                  gp[20], gp[21], gp[22], gp[23], fp[0], fp[1], fp[2], fp[3], fp[4], fp[5],
                                  fp[6], fp[7]);
        switch (ret) {
            case 'Z': out->z = (uint8_t)(r & 0xff) ? 1 : 0; break;
            case 'B': out->b = (int8_t)r; break;
            case 'C': out->c = (uint16_t)r; break;
            case 'S': out->s = (int16_t)r; break;
            case 'I': out->i = (int32_t)r; break;
            case 'J': out->j = (int64_t)r; break;
            case 'L': out->l = (void *)(uintptr_t)r; break;
            default: break;
        }
    }
    return 0;
}

/* ── dispatch ────────────────────────────────────────────────────────── */

/* A helper the app loads from its own DEX is a phantom: its Java never runs,
 * so its members answer defaults. Three of those answers are dereferenced by
 * the caller (Slint reads the Rect of get_safe_area/get_view_rect and the text
 * of get_clipboard), and null there aborts the app, so they get honest
 * values: no insets, the panel the runtime presents, an empty clipboard. */
static void rectSetInt(ApakJObject *r, const char *field, int32_t v) {
    ApakJValue x;
    memset(&x, 0, sizeof x);
    x.i = v;
    apak_jniFieldSet(r, field, x);
}
static int phantomAnswer(ApakJEnv *e, const ApakJMethod *m, ApakJValue *ret) {
    if (strcmp(m->name, "get_safe_area") == 0 || strcmp(m->name, "get_view_rect") == 0) {
        int view = strcmp(m->name, "get_view_rect") == 0;
        ApakJObject *r = apak_jniNewInstance("android/graphics/Rect");
        if (!r) return 0;
        rectSetInt(r, "left", 0);
        rectSetInt(r, "top", 0);
        rectSetInt(r, "right", view ? apak_jniConfig()->panelW : 0);
        rectSetInt(r, "bottom", view ? apak_jniConfig()->panelH : 0);
        ret->l = localRef(e, r);
        return 1;
    }
    if (strcmp(m->name, "get_clipboard") == 0) {
        ret->l = localRef(e, apak_jniNewString(""));
        return 1;
    }
    /* An app whose Java activity is a shell over its own native engine usually
     * takes its storage locations from that activity by name — Minetest asks
     * for getUserDataPath() and getCachePath() before it will start, and a null
     * answer aborts it on its own `!path_cache.empty()` assertion. Those are
     * the same directories Context.getFilesDir()/getCacheDir() answer, so a
     * phantom name-based path getter answers the runtime's real path instead
     * of null. This is a shape, not a package: any get*()String whose name says
     * Cache, External or Path/Dir/Storage gets the matching directory. */
    if (m->ret == 'L' && strcmp(m->sig, "()Ljava/lang/String;") == 0 && strncmp(m->name, "get", 3) == 0) {
        const ApakJniConfig *cfg = apak_jniConfig();
        const char *p = NULL;
        if (strstr(m->name, "Cache")) p = cfg->cacheDir;
        else if (strstr(m->name, "External")) p = cfg->externalDir;
        else if (strstr(m->name, "Path") || strstr(m->name, "Dir") || strstr(m->name, "Storage")) p = cfg->filesDir;
        if (p && *p) {
            ret->l = localRef(e, apak_jniNewString(p));
            return 1;
        }
    }
    /* The same shell activity hands its native engine the panel metrics it
     * would otherwise read from the display (Minetest: getDisplayWidth(),
     * getDisplayHeight(), getDensity()); zeros are not "a small screen", they
     * are a division by zero in the engine. Answer the panel this runtime
     * presents, in pixels and in density-independent units. */
    if (m->ret == 'I' && strcmp(m->sig, "()I") == 0 && strncmp(m->name, "get", 3) == 0) {
        const ApakJniConfig *cfg = apak_jniConfig();
        if (strstr(m->name, "Width")) {
            ret->i = cfg->panelW;
            return 1;
        }
        if (strstr(m->name, "Height")) {
            ret->i = cfg->panelH;
            return 1;
        }
    }
    /* A title that asks its own Java whether a runtime permission is granted
     * (SRB2: SRB2Game.checkPermission(String)Z, before it will touch storage)
     * treats a false answer as fatal and quits through its error dialog. This
     * runtime installs no Android permission model and its process owns the
     * data directories it was given, so a boolean permission probe answers
     * granted — by shape (name says Permission, takes a String, returns Z),
     * not by package. */
    if (m->ret == 'Z' && strncmp(m->sig, "(Ljava/lang/String;", 18) == 0 && strstr(m->name, "ermission")) {
        ret->z = 1;
        return 1;
    }
    if (m->ret == 'F' && strcmp(m->sig, "()F") == 0 && strncmp(m->name, "get", 3) == 0 &&
        strstr(m->name, "Density")) {
        int dpi = apak_jniConfig()->dpi;
        ret->f = dpi > 0 ? (float)dpi / 160.0f : 1.0f;
        return 1;
    }
    return 0;
}

/* An implementation a class inherits from an INTERFACE (a Java 8 default
 * method) is as real as one from a superclass: `getBinding()` called
 * `Lazy.getValue()` through an interface and the walk stopped at the abstract
 * declaration, so the lazy answered null and the app read its binding's toolbar
 * on null. */
static ApakJMethod *findDefaultLocked(ApakJClass *k, const char *name, const char *sig, int depth) {
    int i;
    if (!k || depth > 8) return NULL;
    loadIfacesLocked(k);
    for (i = 0; i < k->nifaces; i++) {
        ApakJClass *ik = findClassLocked(k->ifaces[i], 1);
        ApakJMethod *d;
        size_t j;
        if (!ik) continue;
        for (j = 0; j < ik->nmethods; j++) {
            ApakJMethod *x = ik->methods[j];
            if (!x->isStatic && x->impl && !x->phantom && strcmp(x->name, name) == 0 &&
                strcmp(x->sig, sig) == 0)
                return x;
        }
        d = findDefaultLocked(ik, name, sig, depth + 1);
        if (d) return d;
    }
    return NULL;
}
static ApakJMethod *resolveVirtualLocked(ApakJObject *self, ApakJMethod *m) {
    ApakJClass *k;
    int depth = 0;
    if (!self || m->isStatic) return m;
    for (k = self->cls; k && depth++ < 64; k = superOfLocked(k)) {
        size_t i;
        for (i = 0; i < k->nmethods; i++) {
            ApakJMethod *c = k->methods[i];
            if (!c->isStatic && !c->phantom && c->impl && strcmp(c->name, m->name) == 0 && strcmp(c->sig, m->sig) == 0)
                return c;
        }
        if (findNativeLocked(k, m->name, m->sig, NULL)) return m; /* a game native on the way up */
        if (k == m->cls) break;
    }
    {
        ApakJMethod *d = findDefaultLocked(self->cls, m->name, m->sig, 0);
        if (d) return d;
    }
    return m;
}

const char *apak_jniInvokeReceiverName;

static void invoke(ApakJEnv *e, int mode, ApakJObject *self, ApakJClass *c, ApakJMethod *m, const ApakJValue *args,
                   ApakJValue *ret) {
    ApakJMethod *target = m;
    void *native = NULL;
    ApakJClass *owner = NULL;
    size_t startLocals = 0;
    memset(ret, 0, sizeof *ret);
    apak_jniInvokeReceiverName = NULL;
    if (self && self->cls) apak_jniInvokeReceiverName = self->cls->name;
    else if (c) apak_jniInvokeReceiverName = c->name;
    if (!m) return;
    lock();
    if (mode == CALL_VIRTUAL) target = resolveVirtualLocked(self, m);
    if (!target->impl) {
        ApakJClass *from = mode == CALL_STATIC ? (c ? c : m->cls) : (mode == CALL_VIRTUAL && self) ? self->cls : target->cls;
        native = findNativeLocked(from, target->name, target->sig, &owner);
    }
    target->calls++;
    unlock();
    if (g_trace)
        fprintf(stderr, JNI_TAG "trace: call %s.%s%s%s\n", target->cls->name, target->name, target->sig,
                target->impl ? "" : native ? " (game native)" : " (not implemented)");
    if (!target->isStatic && !self && mode != CALL_STATIC) {
        char key[640];
        snprintf(key, sizeof key, "null-this %s.%s%s", target->cls->name, target->name, target->sig);
        apak_jniLogOnce(key, "%s.%s%s called on a null object — returned %s", target->cls->name, target->name,
                        target->sig, defaultName(target->ret));
        return;
    }
    if (g_nativeDepth > 0)
        fprintf(stderr, "[unitydbg] fromNative %s.%s%s\n", target->cls->name, target->name, target->sig);
    if (target->impl) {
        ApakJCall call;
        memset(&call, 0, sizeof call);
        call.env = e;
        call.method = target;
        call.self = self;
        call.args = args;
        call.nargs = target->nargs;
        target->impl(&call);
        *ret = call.ret;
        /* A shim that writes the wrong arm of the return union (an int into an
         * Object return) hands back something no dereference can survive. */
        if (target->ret == 'L' && ret->l && (uintptr_t)ret->l < 4096) {
            fprintf(stderr, JNI_TAG "%s.%s%s returned %p, which is not an object — dropped\n",
                    target->cls->name, target->name, target->sig, ret->l);
            *ret = call.ret;
            ret->l = NULL;
        }
        if (target->ret == 'L' && ret->l) localRef(e, (ApakJObject *)ret->l);
        return;
    }
    if (native) {
        /* The native's own frame starts here: references it takes while it runs
         * are JNI locals it owns, not the runtime's, so the frame drain leaves
         * them alone. */
        int unitydbg = target->cls && target->cls->name &&
                       (strstr(target->cls->name, "unity3d") || strstr(target->cls->name, "androidgamesdk"));
        if (unitydbg)
            fprintf(stderr, "[unitydbg] native -> %s.%s%s\n", target->cls->name, target->name, target->sig);
        lock();
        e->nativeDepth++;
        startLocals = e->nlocals;
        unlock();
        g_nativeDepth++;
        ffiCall(native, e, mode == CALL_STATIC ? (void *)(c ? c : owner) : (void *)self, target->args, target->nargs,
                args, target->ret, ret);
        g_nativeDepth--;
        if (unitydbg)
            fprintf(stderr, "[unitydbg] native <- %s.%s%s ret=%d obj=%p\n", target->cls->name, target->name,
                    target->sig, ret->i, ret->l);
        lock();
        if (e->nativeDepth > 0) e->nativeDepth--;
        /* ANDROIDPAK_JNI_DEBUG: which native keeps its locals, and how many. */
        if (jniDebugOn() && e->nlocals > startLocals)
            fprintf(stderr, JNI_TAG "native %s.%s%s took %zu local reference(s) (%zu held)\n",
                    target->cls->name, target->name, target->sig, e->nlocals - startLocals, e->nlocals);
        unlock();
        return;
    }
    /* A builder method answers the builder itself so calls chain. An overload
     * this runtime has no implementation for still returns its own class, and
     * an answer of null is what NPEs on the very next call in the app's chain:
     * answer the receiver, which is what the platform's builder does. */
    if (!target->isStatic && self && target->ret == 'L' && mode == CALL_VIRTUAL) {
        const char *cls = self->cls ? self->cls->name : NULL;
        const char *rp = target->sig ? strrchr(target->sig, ')') : NULL;
        if (cls && strstr(cls, "Builder") && rp && rp[1] == 'L') {
            const char *semi = strchr(rp + 2, ';');
            size_t n = semi ? (size_t)(semi - (rp + 2)) : 0;
            if (n && n == strlen(cls) && strncmp(rp + 2, cls, n) == 0) {
                ret->l = self;
                localRef(e, self);
                return;
            }
        }
    }
    if (phantomAnswer(e, target, ret)) return;
    {
        char key[640];
        snprintf(key, sizeof key, "call %s.%s%s", target->cls->name, target->name, target->sig);
        if (firstTime(key)) {
            lock();
            g_nPhantomCalls++; /* the report reads both counters under the lock */
            reportAdd(&g_phantomMembers, &g_nPhantomMembers, key);
            unlock();
            fprintf(stderr, JNI_TAG "called %s.%s%s — not implemented, returned %s\n", target->cls->name, target->name,
                    target->sig, defaultName(target->ret));
            if (getenv("ANDROIDPAK_CLASS_DEBUG")) {
                /* which classes the lookup walked: a chain that stops short of
                 * the framework class that declares the member is the bug */
                ApakJClass *k2 = mode == CALL_VIRTUAL && self ? self->cls : target->cls;
                int d = 0;
                fprintf(stderr, JNI_TAG "class chain for %s: ", k2 ? k2->name : "?");
                for (; k2 && d++ < 40; k2 = superOfLocked(k2)) {
                    size_t mi;
                    int has = 0;
                    for (mi = 0; mi < k2->nmethods; mi++)
                        if (strcmp(k2->methods[mi]->name, target->name) == 0) {
                            fprintf(stderr, "[%s has %s%s static=%d phantom=%d impl=%p] ", k2->name, k2->methods[mi]->name,
                                    k2->methods[mi]->sig, k2->methods[mi]->isStatic, k2->methods[mi]->phantom,
                                    (void *)k2->methods[mi]->impl);
                            has = 1;
                        }
                    fprintf(stderr, "%s(%zu methods%s) <- ", k2->name, k2->nmethods, has ? ", named" : "");
                }
                fprintf(stderr, "END\n");
            }
        }
    }
}

static void argsFromVa(const ApakJMethod *m, va_list ap, ApakJValue *out) {
    int i;
    for (i = 0; i < m->nargs; i++) {
        out[i].j = 0;
        switch (m->args[i]) {
            case 'Z': out[i].z = (uint8_t)va_arg(ap, int); break;
            case 'B': out[i].b = (int8_t)va_arg(ap, int); break;
            case 'C': out[i].c = (uint16_t)va_arg(ap, int); break;
            case 'S': out[i].s = (int16_t)va_arg(ap, int); break;
            case 'I': out[i].i = va_arg(ap, int32_t); break;
            case 'J': out[i].j = va_arg(ap, int64_t); break;
            case 'F': out[i].f = (float)va_arg(ap, double); break;
            case 'D': out[i].d = va_arg(ap, double); break;
            default: out[i].l = va_arg(ap, void *); break;
        }
    }
}

static void argsFromA(const ApakJMethod *m, const ApakJValue *in, ApakJValue *out) {
    int i;
    for (i = 0; i < m->nargs; i++) {
        out[i].j = 0;
        if (!in) continue;
        switch (m->args[i]) {
            case 'Z': out[i].z = in[i].z; break;
            case 'B': out[i].b = in[i].b; break;
            case 'C': out[i].c = in[i].c; break;
            case 'S': out[i].s = in[i].s; break;
            case 'I': out[i].i = in[i].i; break;
            case 'F': out[i].f = in[i].f; break;
            default: out[i] = in[i]; break;
        }
    }
}

static ApakJValue callV(ApakJEnv *e, int mode, void *o, void *c, void *mid, va_list ap) {
    ApakJValue args[APAK_JNI_MAXARGS], r;
    ApakJMethod *m = meth(mid);
    memset(&r, 0, sizeof r);
    if (!m) {
        apak_jniLogOnce("null-mid", "a Call*Method with a null jmethodID — returned 0/null");
        return r;
    }
    argsFromVa(m, ap, args);
    invoke(e, mode, obj(o), cls(c), m, args, &r);
    return r;
}

static ApakJValue callA(ApakJEnv *e, int mode, void *o, void *c, void *mid, const ApakJValue *a) {
    ApakJValue args[APAK_JNI_MAXARGS], r;
    ApakJMethod *m = meth(mid);
    memset(&r, 0, sizeof r);
    if (!m) {
        apak_jniLogOnce("null-mid", "a Call*Method with a null jmethodID — returned 0/null");
        return r;
    }
    argsFromA(m, a, args);
    invoke(e, mode, obj(o), cls(c), m, args, &r);
    return r;
}

/* ── the JNI functions ──────────────────────────────────────────────── */

static int32_t jni_GetVersion(void *env) {
    (void)env;
    return APAK_JNI_VERSION_1_6;
}

static void *jni_DefineClass(void *env, const char *name, void *loader, const int8_t *buf, int32_t len) {
    (void)env;
    (void)loader;
    (void)buf;
    apak_jniLogOnce("DefineClass", "DefineClass(\"%s\", %d bytes) -> null: the runtime has no class compiler; "
                                   "classes come from the APK's own classes.dex at launch",
                    name ? name : "(null)", (int)len);
    return NULL;
}

static void *jni_FindClass(void *env, const char *name) {
    ApakJClass *c;
    (void)env;
    lock();
    c = findClassLocked(name, 1);
    unlock();
    if (g_trace) fprintf(stderr, JNI_TAG "trace: FindClass %s -> %s\n", name ? name : "(null)", c ? "ok" : "null");
    if (!c) {
        char key[600];
        snprintf(key, sizeof key, "FindClass %s", name ? name : "(null)");
        /* Once per name: a game asking every frame neither floods the log
         * nor grows the report (it used to gain an entry per call). */
        if (firstTime(key)) {
            if (name) {
                lock();
                reportAdd(&g_unknownClasses, &g_nUnknownClasses, name);
                unlock();
            }
            fprintf(stderr, JNI_TAG "FindClass (\"%.500s\") -> null (no implementation, not in the APK)\n",
                    name ? name : "(null)");
        }
    }
    return c;
}

static void *jni_FromReflectedMethod(void *env, void *method) {
    ApakJObject *o = obj(method);
    (void)env;
    return o && o->kind == K_INSTANCE && o->cls && strcmp(o->cls->name, "java/lang/reflect/Method") == 0 ? o->payload
                                                                                                       : NULL;
}

static void *jni_FromReflectedField(void *env, void *field) {
    ApakJObject *o = obj(field);
    (void)env;
    return o && o->kind == K_INSTANCE && o->cls && strcmp(o->cls->name, "java/lang/reflect/Field") == 0 ? o->payload
                                                                                                      : NULL;
}

static void *reflected(ApakJEnv *e, const char *className, void *member) {
    ApakJObject *o;
    lock();
    o = newInstanceLocked(findClassLocked(className, 1));
    if (o) o->payload = member;
    unlock();
    return localRef(e, o);
}

static void *jni_ToReflectedMethod(void *env, void *c, void *mid, uint8_t isStatic) {
    (void)c;
    (void)isStatic;
    return meth(mid) ? reflected(E(env), "java/lang/reflect/Method", mid) : NULL;
}

static void *jni_ToReflectedField(void *env, void *c, void *fid, uint8_t isStatic) {
    (void)c;
    (void)isStatic;
    return fld(fid) ? reflected(E(env), "java/lang/reflect/Field", fid) : NULL;
}

static void *jni_GetSuperclass(void *env, void *c) {
    ApakJClass *k = cls(c), *s;
    (void)env;
    if (!k) return NULL;
    lock();
    s = superOfLocked(k);
    unlock();
    return s;
}

/* Does the class (or a superclass) implement the interface, directly or
 * through an interface it extends? An Activity is a LifecycleOwner
 * through a superclass's class_def, so a cast must follow these. */
static int ifaceMatchLocked(ApakJClass *k, ApakJClass *sup, int depth) {
    int i;
    if (!k || !sup || depth > 16) return 0;
    for (i = 0; i < k->nifaces; i++) {
        if (strcmp(k->ifaces[i], sup->name) == 0) return 1;
        {
            ApakJClass *p = findClassLocked(k->ifaces[i], 1);
            if (p && p != k && ifaceMatchLocked(p, sup, depth + 1)) return 1;
        }
    }
    return 0;
}
static int isSubclassLocked(ApakJClass *sub, ApakJClass *sup) {
    int depth = 0;
    if (!sub || !sup) return 0;
    if (sup == g_objectClass) return 1;
    /* Desugar's nio attribute views (j$/nio/file/attribute/l etc.) are not
     * recorded as implementing BasicFileAttributeView (j$/.../d) in our DEX
     * model, so the cast in Files.move failed. Treat any desugar attribute
     * view as a BasicFileAttributeView. */
    if (sup && sup->name && strcmp(sup->name, "j$/nio/file/attribute/d") == 0 &&
        sub && sub->name && strncmp(sub->name, "j$/nio/file/attribute/", 22) == 0)
        return 1;
    /* Java's array hierarchy is not in the class table: every reference
     * array is an Object[], Cloneable and Serializable, while a primitive
     * array is only Cloneable/Serializable. A check-cast to Object[] in a
     * real app's constructor was rejected without this. */
    if (sub->arrayElem) {
        if (sub == sup) return 1;
        /* Array covariance: T[] is an instance of U[] when T is a subtype of
         * U. Kotlin 2's enum `<clinit>` casts its own State[] to Enum[] before
         * handing it to EnumEntriesKt.enumEntries; without this every modern
         * Kotlin enum failed with ClassCastException [Ljava/lang/Enum; during
         * class initialisation (androidx.lifecycle.Lifecycle$State, and the
         * androidx apps that use it). Both names are descriptors: `[Lcomp;`
         * for one dimension, `[[…` for the next. */
        if (sup->arrayElem && sub->name && sup->name && sub->name[0] == '[' && sup->name[0] == '[') {
            const char *sd = sub->name + 1, *pd = sup->name + 1;
            if (sd[0] == 'L' && pd[0] == 'L') {
                size_t sn = strlen(sd), pn = strlen(pd);
                if (sn >= 3 && pn >= 3 && sd[sn - 1] == ';' && pd[pn - 1] == ';' && sn - 2 < 480 && pn - 2 < 480) {
                    char sc[480], pc[480];
                    ApakJClass *sk, *pk;
                    memcpy(sc, sd + 1, sn - 2); sc[sn - 2] = '\0';
                    memcpy(pc, pd + 1, pn - 2); pc[pn - 2] = '\0';
                    sk = findClassLocked(sc, 1);
                    pk = findClassLocked(pc, 1);
                    if (sk && pk) return isSubclassLocked(sk, pk);
                }
            } else if (sd[0] == '[' && pd[0] == '[') {
                ApakJClass *sk = arrayClassLocked(sd);
                ApakJClass *pk = arrayClassLocked(pd);
                if (sk && pk) return isSubclassLocked(sk, pk);
            }
        }
        if (sub->arrayElem == 'L' || sub->arrayElem == '[') {
            if (strcmp(sup->name, "[Ljava/lang/Object;") == 0) return 1;
        }
        if (strcmp(sup->name, "java/lang/Cloneable") == 0 || strcmp(sup->name, "java/io/Serializable") == 0)
            return 1;
    }
    while (sub && depth++ < 64) {
        if (sub == sup) return 1;
        if (ifaceMatchLocked(sub, sup, 0)) return 1;
        sub = superOfLocked(sub);
    }
    return 0;
}

static uint8_t jni_IsAssignableFrom(void *env, void *a, void *b) {
    int r;
    (void)env;
    lock();
    r = isSubclassLocked(cls(a), cls(b));
    unlock();
    return (uint8_t)r;
}

static int32_t jni_Throw(void *env, void *t) {
    ApakJObject *o = obj(t);
    if (!o) return APAK_JNI_ERR;
    if (getenv("ANDROIDRT_EXC_DEBUG"))
        fprintf(stderr, "[exc] JNIThrow %s\n", apak_jniClassName(apak_jniClassOf(o)));
    setPending(E(env), o);
    return APAK_JNI_OK;
}

static int32_t jni_ThrowNew(void *env, void *c, const char *message) {
    ApakJClass *k = cls(c);
    ApakJObject *t;
    if (getenv("ANDROIDRT_EXC_DEBUG"))
        fprintf(stderr, "[exc] JNIThrowNew %s: %s\n", k && k->name ? k->name : "?", message ? message : "");
    lock();
    t = newThrowableLocked(k, message);
    unlock();
    if (!t) return APAK_JNI_ERR;
    setPending(E(env), t);
    return APAK_JNI_OK;
}

static void *jni_ExceptionOccurred(void *env) {
    ApakJEnv *e = E(env);
    ApakJObject *t;
    lock();
    t = e->pending;
    if (t) addLocalLocked(e, t);
    unlock();
    return t;
}

static void jni_ExceptionDescribe(void *env) { apak_jniExceptionReport(env, NULL); }

static void jni_ExceptionClear(void *env) {
    ApakJEnv *e = E(env);
    lock();
    if (e->pending) releaseLocked(e->pending);
    e->pending = NULL;
    unlock();
}

static void jni_FatalError(void *env, const char *msg) {
    (void)env;
    fprintf(stderr, JNI_TAG "FatalError(\"%s\")\n", msg ? msg : "");
    fflush(stderr);
    abort();
}

static int32_t jni_PushLocalFrame(void *env, int32_t capacity) {
    (void)capacity;
    return pushFrame(E(env)) == 0 ? APAK_JNI_OK : APAK_JNI_ERR;
}

static void *jni_PopLocalFrame(void *env, void *result) {
    ApakJEnv *e = E(env);
    ApakJObject *r = obj(result);
    lock();
    retainLocked(r);
    popFrameLocked(e);
    if (r) {
        addLocalLocked(e, r);
        releaseLocked(r);
    }
    unlock();
    return r;
}

/* PopLocalFrame, but the frame's other local references go to the enclosing
 * frame instead of being released. A native method holds jobjects in C locals
 * for as long as its frame lives, but the DEX interpreter holds raw pointers in
 * bytecode registers and in objects it created, and has no handle of its own to
 * tie them to a frame: an object it stored in a register and then passed to a
 * nested call was released by that call's PopLocalFrame while the caller still
 * pointed at it (`the game used a JNI reference after deleting it`, and a
 * getChildCount on a view inflated one call earlier). Keeping the frame's
 * references in the enclosing frame bounds their life to the outermost
 * interpreted call — the activity's onCreate, onResume or one frame — instead
 * of to the inner call that happened to create them. */
void *apak_jniPopFrameKeep(void *env, void *result) {
    ApakJEnv *e = E(env);
    ApakJObject *r = obj(result);
    lock();
    retainLocked(r);
    if (e->nframes) {
        size_t start = e->frames[--e->nframes];
        /* The outermost frame is the end of the interpreted call: nothing above
         * it holds the pointers, so everything this run created goes. */
        if (e->nframes == 0)
            while (e->nlocals > start) releaseLocked(e->locals[--e->nlocals]);
    }
    if (r) {
        /* The kept value follows the same ownership rule as any returned
         * object: interpreted callers and the runtime's own C get a zone
         * reference, a native method gets a JNI local. Keeping it in the
         * *enclosing* frame, as this did, meant the outermost interpreted call
         * (onCreate, or one drawn frame) never ended and its references were
         * never released — the 12,000,000 the Sudoku launch held. */
        localRef(e, r);
        releaseLocked(r);
    }
    unlock();
    return r;
}

static void *jni_NewGlobalRef(void *env, void *ref) {
    ApakJObject *o = obj(ref);
    (void)env;
    if (!o) return NULL;
    lock();
    retainLocked(o);
    o->globals++;
    unlock();
    return o;
}

static void jni_DeleteGlobalRef(void *env, void *ref) {
    ApakJObject *o = obj(ref);
    (void)env;
    if (!o) return;
    lock();
    if (o->globals > 0) {
        o->globals--;
        releaseLocked(o);
    } else if (!(o->flags & F_PERMANENT)) {
        apak_jniLogOnce("del-global", "DeleteGlobalRef of a reference that is not global — ignored");
    }
    unlock();
}

static void jni_DeleteLocalRef(void *env, void *ref) {
    ApakJEnv *e = E(env);
    ApakJObject *o = obj(ref);
    size_t i;
    if (!o || (o->flags & F_PERMANENT)) return;
    lock();
    for (i = e->nlocals; i > 0; i--) {
        if (e->locals[i - 1] == o) {
            memmove(&e->locals[i - 1], &e->locals[i], (e->nlocals - i) * sizeof *e->locals);
            e->nlocals--;
            releaseLocked(o);
            unlock();
            return;
        }
    }
    /* A reference in the runtime's zone: deleting it releases exactly the one
     * reference the runtime took for it, so the frame drain has one less. */
    for (i = e->nzone; i > 0; i--) {
        if (e->zone[i - 1] == o) {
            memmove(&e->zone[i - 1], &e->zone[i], (e->nzone - i) * sizeof *e->zone);
            e->nzone--;
            releaseLocked(o);
            unlock();
            return;
        }
    }
    unlock();
    /* a global ref deleted as local, or a local of another thread: harmless */
}

static uint8_t jni_IsSameObject(void *env, void *a, void *b) {
    (void)env;
    return a == b;
}

static void *jni_NewLocalRef(void *env, void *ref) { return localRef(E(env), obj(ref)); }

static int32_t jni_EnsureLocalCapacity(void *env, int32_t capacity) {
    (void)env;
    (void)capacity;
    return APAK_JNI_OK;
}

static void *jni_AllocObject(void *env, void *c) {
    ApakJClass *k = cls(c);
    ApakJObject *o;
    if (!k) return NULL;
    lock();
    o = newInstanceLocked(k);
    unlock();
    return localRef(E(env), o);
}

static void *newObjectWith(ApakJEnv *e, void *c, void *mid, const ApakJValue *args) {
    ApakJClass *k = cls(c);
    ApakJMethod *m = meth(mid);
    ApakJObject *o;
    ApakJValue r;
    if (!k) return NULL;
    lock();
    o = newInstanceLocked(k);
    retainLocked(o); /* survive the constructor */
    unlock();
    if (!o) return NULL;
    if (m) invoke(e, CALL_NONVIRTUAL, o, k, m, args, &r);
    lock();
    if (e->pending) {
        releaseLocked(o); /* the constructor threw */
        unlock();
        return NULL;
    }
    addLocalLocked(e, o);
    releaseLocked(o);
    unlock();
    return o;
}

static void *jni_NewObjectV(void *env, void *c, void *mid, va_list ap) {
    ApakJValue args[APAK_JNI_MAXARGS];
    ApakJMethod *m = meth(mid);
    memset(args, 0, sizeof args);
    if (m) argsFromVa(m, ap, args);
    return newObjectWith(E(env), c, mid, args);
}

static void *jni_NewObject(void *env, void *c, void *mid, ...) {
    va_list ap;
    void *o;
    va_start(ap, mid);
    o = jni_NewObjectV(env, c, mid, ap);
    va_end(ap);
    return o;
}

static void *jni_NewObjectA(void *env, void *c, void *mid, const ApakJValue *a) {
    ApakJValue args[APAK_JNI_MAXARGS];
    ApakJMethod *m = meth(mid);
    memset(args, 0, sizeof args);
    if (m) argsFromA(m, a, args);
    return newObjectWith(E(env), c, mid, args);
}

static void *jni_GetObjectClass(void *env, void *o) {
    ApakJObject *p = obj(o);
    (void)env;
    return p ? p->cls : NULL;
}

static uint8_t jni_IsInstanceOf(void *env, void *o, void *c) {
    ApakJObject *p = obj(o);
    int r;
    (void)env;
    if (!p) return 1; /* null is an instance of every class */
    lock();
    r = isSubclassLocked(p->cls, cls(c));
    if (getenv("ANDROIDRT_INSTANCE_DEBUG") && p->cls && p->cls->name &&
        (strstr(p->cls->name, "FragmentManager") || (cls(c) && cls(c)->name && strstr(cls(c)->name, "LifecycleEventObserver"))))
        fprintf(stderr, "[inst] %s instanceof %s -> %d (ifaces=%d)\n", p->cls->name,
                cls(c) && cls(c)->name ? cls(c)->name : "?", r, p->cls->nifaces);
    unlock();
    return (uint8_t)r;
}

static void *jni_GetMethodID(void *env, void *c, const char *name, const char *sig) {
    ApakJClass *k = cls(c);
    (void)env;
    if (!k) {
        char key[400];
        snprintf(key, sizeof key, "GetMethodID-null %s%s", name ? name : "", sig ? sig : "");
        apak_jniLogOnce(key, "GetMethodID(class=null, %.120s, %.200s) -> null", name ? name : "(null)",
                        sig ? sig : "(null)");
        return NULL;
    }
    return lookupMethod(k, name, sig, 0);
}

static void *jni_GetStaticMethodID(void *env, void *c, const char *name, const char *sig) {
    ApakJClass *k = cls(c);
    (void)env;
    if (!k) {
        char key[400];
        snprintf(key, sizeof key, "GetStaticMethodID-null %s%s", name ? name : "", sig ? sig : "");
        apak_jniLogOnce(key, "GetStaticMethodID(class=null, %.120s, %.200s) -> null", name ? name : "(null)",
                        sig ? sig : "(null)");
        return NULL;
    }
    return lookupMethod(k, name, sig, 1);
}

static void *jni_GetFieldID(void *env, void *c, const char *name, const char *sig) {
    ApakJClass *k = cls(c);
    (void)env;
    if (!k) {
        apak_jniLogOnce("GetFieldID-null", "GetFieldID(class=null, %.120s) -> null", name ? name : "(null)");
        return NULL;
    }
    return lookupField(k, name, sig, 0);
}

static void *jni_GetStaticFieldID(void *env, void *c, const char *name, const char *sig) {
    ApakJClass *k = cls(c);
    (void)env;
    if (!k) {
        apak_jniLogOnce("GetStaticFieldID-null", "GetStaticFieldID(class=null, %.120s) -> null", name ? name : "(null)");
        return NULL;
    }
    return lookupField(k, name, sig, 1);
}

/* Call<Type>Method / CallNonvirtual<Type>Method / CallStatic<Type>Method */
#define CALLS(Name, CType, member)                                                                                    \
    static CType jni_Call##Name##MethodV(void *env, void *o, void *m, va_list ap) {                                 \
        ApakJValue r = callV(E(env), CALL_VIRTUAL, o, NULL, m, ap);                                                  \
        return (CType)r.member;                                                                                      \
    }                                                                                                                \
    static CType jni_Call##Name##Method(void *env, void *o, void *m, ...) {                                         \
        va_list ap;                                                                                                  \
        CType v;                                                                                                     \
        va_start(ap, m);                                                                                             \
        v = jni_Call##Name##MethodV(env, o, m, ap);                                                                  \
        va_end(ap);                                                                                                  \
        return v;                                                                                                    \
    }                                                                                                                \
    static CType jni_Call##Name##MethodA(void *env, void *o, void *m, const ApakJValue *a) {                        \
        ApakJValue r = callA(E(env), CALL_VIRTUAL, o, NULL, m, a);                                                   \
        return (CType)r.member;                                                                                      \
    }                                                                                                                \
    static CType jni_CallNonvirtual##Name##MethodV(void *env, void *o, void *c, void *m, va_list ap) {              \
        ApakJValue r = callV(E(env), CALL_NONVIRTUAL, o, c, m, ap);                                                  \
        return (CType)r.member;                                                                                      \
    }                                                                                                                \
    static CType jni_CallNonvirtual##Name##Method(void *env, void *o, void *c, void *m, ...) {                      \
        va_list ap;                                                                                                  \
        CType v;                                                                                                     \
        va_start(ap, m);                                                                                             \
        v = jni_CallNonvirtual##Name##MethodV(env, o, c, m, ap);                                                     \
        va_end(ap);                                                                                                  \
        return v;                                                                                                    \
    }                                                                                                                \
    static CType jni_CallNonvirtual##Name##MethodA(void *env, void *o, void *c, void *m, const ApakJValue *a) {     \
        ApakJValue r = callA(E(env), CALL_NONVIRTUAL, o, c, m, a);                                                   \
        return (CType)r.member;                                                                                      \
    }                                                                                                                \
    static CType jni_CallStatic##Name##MethodV(void *env, void *c, void *m, va_list ap) {                           \
        ApakJValue r = callV(E(env), CALL_STATIC, NULL, c, m, ap);                                                   \
        return (CType)r.member;                                                                                      \
    }                                                                                                                \
    static CType jni_CallStatic##Name##Method(void *env, void *c, void *m, ...) {                                   \
        va_list ap;                                                                                                  \
        CType v;                                                                                                     \
        va_start(ap, m);                                                                                             \
        v = jni_CallStatic##Name##MethodV(env, c, m, ap);                                                            \
        va_end(ap);                                                                                                  \
        return v;                                                                                                    \
    }                                                                                                                \
    static CType jni_CallStatic##Name##MethodA(void *env, void *c, void *m, const ApakJValue *a) {                  \
        ApakJValue r = callA(E(env), CALL_STATIC, NULL, c, m, a);                                                    \
        return (CType)r.member;                                                                                      \
    }

CALLS(Object, void *, l)
CALLS(Boolean, uint8_t, z)
CALLS(Byte, int8_t, b)
CALLS(Char, uint16_t, c)
CALLS(Short, int16_t, s)
CALLS(Int, int32_t, i)
CALLS(Long, int64_t, j)
CALLS(Float, float, f)
CALLS(Double, double, d)

static void jni_CallVoidMethodV(void *env, void *o, void *m, va_list ap) { callV(E(env), CALL_VIRTUAL, o, NULL, m, ap); }
static void jni_CallVoidMethod(void *env, void *o, void *m, ...) {
    va_list ap;
    va_start(ap, m);
    jni_CallVoidMethodV(env, o, m, ap);
    va_end(ap);
}
static void jni_CallVoidMethodA(void *env, void *o, void *m, const ApakJValue *a) {
    callA(E(env), CALL_VIRTUAL, o, NULL, m, a);
}
static void jni_CallNonvirtualVoidMethodV(void *env, void *o, void *c, void *m, va_list ap) {
    callV(E(env), CALL_NONVIRTUAL, o, c, m, ap);
}
static void jni_CallNonvirtualVoidMethod(void *env, void *o, void *c, void *m, ...) {
    va_list ap;
    va_start(ap, m);
    jni_CallNonvirtualVoidMethodV(env, o, c, m, ap);
    va_end(ap);
}
static void jni_CallNonvirtualVoidMethodA(void *env, void *o, void *c, void *m, const ApakJValue *a) {
    callA(E(env), CALL_NONVIRTUAL, o, c, m, a);
}
static void jni_CallStaticVoidMethodV(void *env, void *c, void *m, va_list ap) {
    callV(E(env), CALL_STATIC, NULL, c, m, ap);
}
static void jni_CallStaticVoidMethod(void *env, void *c, void *m, ...) {
    va_list ap;
    va_start(ap, m);
    jni_CallStaticVoidMethodV(env, c, m, ap);
    va_end(ap);
}
static void jni_CallStaticVoidMethodA(void *env, void *c, void *m, const ApakJValue *a) {
    callA(E(env), CALL_STATIC, NULL, c, m, a);
}

/* ── fields ──────────────────────────────────────────────────────────── */

static ApakJValue fieldGet(ApakJEnv *e, void *o, void *fid) {
    ApakJValue v;
    ApakJObject *p = obj(o);
    ApakJField *f = fld(fid);
    v.j = 0;
    if (!p || !f) {
        if (!p && f) apak_jniLogOnce("field-null", "Get*Field on a null object — returned 0/null");
        return v;
    }
    lock();
    {
        ApakJValue *slot = slotFor(p, f, 0);
        if (slot) v = *slot;
        /* A field read hands the value to whoever asked: a local for a native
         * caller, a zone entry for interpreted code (see the zone's rule). */
        if (f->type == 'L' && v.l) localRef(e, (ApakJObject *)v.l);
    }
    unlock();
    return v;
}

static void storeTyped(ApakJValue *slot, char type, ApakJValue v) {
    ApakJValue n;
    n.j = 0;
    switch (type) {
        case 'Z': n.z = v.z; break;
        case 'B': n.b = v.b; break;
        case 'C': n.c = v.c; break;
        case 'S': n.s = v.s; break;
        case 'I': n.i = v.i; break;
        case 'F': n.f = v.f; break;
        default: n = v; break;
    }
    *slot = n;
}

static void fieldSet(void *o, void *fid, ApakJValue v) {
    ApakJObject *p = obj(o);
    ApakJField *f = fld(fid);
    ApakJValue *slot;
    if (!p || !f) {
        if (!p && f) apak_jniLogOnce("field-null-set", "Set*Field on a null object — ignored");
        return;
    }
    lock();
    slot = slotFor(p, f, 1);
    if (slot) {
        if (f->type == 'L') {
            ApakJObject *old = (ApakJObject *)slot->l, *nv = obj(v.l);
            if (old && (uintptr_t)old < 4096) {
                fprintf(stderr, "[androidrt][jni] BAD field write %s.%s:%s on %s (slot %d old %p nv %p)\n",
                        f->cls ? f->cls->name : "?", f->name, f->sig, p->cls ? p->cls->name : "?",
                        f->slot, (void *)old, (void *)nv);
                old = NULL;
            }
            retainLocked(nv);
            slot->l = nv;
            releaseLocked(old);
        } else {
            storeTyped(slot, f->type, v);
        }
    }
    unlock();
}

static ApakJValue staticGet(ApakJEnv *e, void *fid) {
    ApakJValue v;
    ApakJField *f = fld(fid);
    v.j = 0;
    if (!f) return v;
    lock();
    v = f->value;
    /* R8 keeps a few static final Charset constants on Glide's own classes;
     * the runtime's class view for an APK class did not pre-seed the value,
     * so answer the UTF-8 charset a Charset.forName("UTF-8") would build. */
    if (f->type == 'L' && !v.l && f->name && strcmp(f->name, "CHARSET") == 0 && f->cls && f->cls->name &&
        strstr(f->cls->name, "bumptech/glide")) {
        ApakJClass *sc = findClassLocked("java/nio/charset/StandardCharsets", 0);
        ApakJField *uf = sc ? findFieldLocked(sc, "UTF_8", "Ljava/nio/charset/Charset;", 1) : NULL;
        if (uf && uf->value.l) v = uf->value;
    }
    if (f->type == 'L' && v.l) localRef(e, (ApakJObject *)v.l);
    unlock();
    return v;
}

static void staticSet(void *fid, ApakJValue v) {
    ApakJField *f = fld(fid);
    if (!f) return;
    lock();
    if (f->type == 'L') {
        ApakJObject *old = (ApakJObject *)f->value.l, *nv = obj(v.l);
        retainLocked(nv);
        f->value.l = nv;
        releaseLocked(old);
    } else {
        storeTyped(&f->value, f->type, v);
    }
    unlock();
}

#define FIELDS(Name, CType, member)                                                                                   \
    static CType jni_Get##Name##Field(void *env, void *o, void *f) { return (CType)fieldGet(E(env), o, f).member; }  \
    static void jni_Set##Name##Field(void *env, void *o, void *f, CType val) {                                      \
        ApakJValue v;                                                                                                \
        (void)env;                                                                                                   \
        v.j = 0;                                                                                                     \
        v.member = val;                                                                                              \
        fieldSet(o, f, v);                                                                                           \
    }                                                                                                                \
    static CType jni_GetStatic##Name##Field(void *env, void *c, void *f) {                                          \
        (void)c;                                                                                                     \
        return (CType)staticGet(E(env), f).member;                                                                   \
    }                                                                                                                \
    static void jni_SetStatic##Name##Field(void *env, void *c, void *f, CType val) {                                \
        ApakJValue v;                                                                                                \
        (void)env;                                                                                                   \
        (void)c;                                                                                                     \
        v.j = 0;                                                                                                     \
        v.member = val;                                                                                              \
        staticSet(f, v);                                                                                             \
    }

FIELDS(Object, void *, l)
FIELDS(Boolean, uint8_t, z)
FIELDS(Byte, int8_t, b)
FIELDS(Char, uint16_t, c)
FIELDS(Short, int16_t, s)
FIELDS(Int, int32_t, i)
FIELDS(Long, int64_t, j)
FIELDS(Float, float, f)
FIELDS(Double, double, d)

/* ── strings ─────────────────────────────────────────────────────────── */

static const uint16_t kEmptyU16[1] = { 0 };

static ApakJObject *str(void *s, const char *what) {
    ApakJObject *o = obj(s);
    if (o && o->kind == K_STRING) return o;
    if (!o) {
        char key[96];
        snprintf(key, sizeof key, "%s-null", what);
        apak_jniLogOnce(key, "%s(null) — answered with an empty string", what);
    } else {
        apak_jniLogOnce("not-string", "%s on a %s, not a string — answered with an empty string", what,
                        o->cls ? o->cls->name : "?");
    }
    return NULL;
}

static void *jni_NewString(void *env, const uint16_t *chars, int32_t len) {
    ApakJObject *o;
    if (!chars && len > 0) return NULL;
    o = newStringObj(chars, len);
    return localRef(E(env), o);
}

static int32_t jni_GetStringLength(void *env, void *s) {
    ApakJObject *o = str(s, "GetStringLength");
    (void)env;
    return o ? o->u.s.len : 0;
}

static const uint16_t *jni_GetStringChars(void *env, void *s, uint8_t *isCopy) {
    ApakJObject *o = str(s, "GetStringChars");
    (void)env;
    if (isCopy) *isCopy = 0;
    return o ? o->u.s.chars : kEmptyU16;
}

static void jni_ReleaseStringChars(void *env, void *s, const uint16_t *chars) {
    (void)env;
    (void)s;
    (void)chars;
}

static void *jni_NewStringUTF(void *env, const char *utf) {
    if (!utf) return NULL;
    return localRef(E(env), newStringUtf8(utf));
}

static int32_t jni_GetStringUTFLength(void *env, void *s) {
    ApakJObject *o = str(s, "GetStringUTFLength");
    (void)env;
    return o ? o->u.s.utfLen : 0;
}

static const char *jni_GetStringUTFChars(void *env, void *s, uint8_t *isCopy) {
    ApakJObject *o = str(s, "GetStringUTFChars");
    (void)env;
    if (isCopy) *isCopy = 0;
    return o ? o->u.s.utf : "";
}

static void jni_ReleaseStringUTFChars(void *env, void *s, const char *utf) {
    (void)env;
    (void)s;
    (void)utf;
}

static void jni_GetStringRegion(void *env, void *s, int32_t start, int32_t len, uint16_t *buf) {
    ApakJObject *o = str(s, "GetStringRegion");
    if (!o || !buf) return;
    if (start < 0 || len < 0 || start > o->u.s.len - len) {
        apak_jniThrow(env, "java/lang/StringIndexOutOfBoundsException", "GetStringRegion");
        return;
    }
    memcpy(buf, o->u.s.chars + start, (size_t)len * sizeof *buf);
}

static void jni_GetStringUTFRegion(void *env, void *s, int32_t start, int32_t len, char *buf) {
    ApakJObject *o = str(s, "GetStringUTFRegion");
    if (!o || !buf) return;
    if (start < 0 || len < 0 || start > o->u.s.len - len) {
        apak_jniThrow(env, "java/lang/StringIndexOutOfBoundsException", "GetStringUTFRegion");
        return;
    }
    toMutf8(o->u.s.chars + start, len, buf);
}

static const uint16_t *jni_GetStringCritical(void *env, void *s, uint8_t *isCopy) {
    return jni_GetStringChars(env, s, isCopy);
}

static void jni_ReleaseStringCritical(void *env, void *s, const uint16_t *chars) {
    (void)env;
    (void)s;
    (void)chars;
}

/* ── arrays ──────────────────────────────────────────────────────────── */

static ApakJObject *arr(void *a, const char *what) {
    ApakJObject *o = obj(a);
    if (o && o->kind == K_ARRAY) return o;
    if (!o) {
        char key[96];
        snprintf(key, sizeof key, "%s-null", what);
        apak_jniLogOnce(key, "%s(null) — ignored", what);
    }
    return NULL;
}

static int32_t jni_GetArrayLength(void *env, void *a) {
    ApakJObject *o = arr(a, "GetArrayLength");
    (void)env;
    return o ? o->u.a.len : 0;
}

static void *jni_NewObjectArray(void *env, int32_t len, void *elemClass, void *init) {
    ApakJClass *ec = cls(elemClass);
    ApakJObject *o, *iv = obj(init);
    if (len < 0) {
        apak_jniThrow(env, "java/lang/NegativeArraySizeException", "NewObjectArray");
        return NULL;
    }
    lock();
    o = newArrayLocked('L', len, ec ? ec->name : "java/lang/Object");
    if (o && iv) {
        ApakJObject **items = (ApakJObject **)o->u.a.data;
        int32_t i;
        for (i = 0; i < len; i++) {
            items[i] = iv;
            retainLocked(iv);
        }
    }
    unlock();
    return localRef(E(env), o);
}

static void *jni_GetObjectArrayElement(void *env, void *a, int32_t i) {
    ApakJObject *o = arr(a, "GetObjectArrayElement"), *v;
    if (!o || o->u.a.elem != 'L') return NULL;
    if (i < 0 || i >= o->u.a.len) {
        apak_jniThrow(env, "java/lang/ArrayIndexOutOfBoundsException", "GetObjectArrayElement");
        return NULL;
    }
    v = ((ApakJObject **)o->u.a.data)[i];
    return localRef(E(env), v);
}

static void jni_SetObjectArrayElement(void *env, void *a, int32_t i, void *value) {
    ApakJObject *o = arr(a, "SetObjectArrayElement"), *v = obj(value), *old;
    if (!o || o->u.a.elem != 'L') return;
    if (i < 0 || i >= o->u.a.len) {
        apak_jniThrow(env, "java/lang/ArrayIndexOutOfBoundsException", "SetObjectArrayElement");
        return;
    }
    lock();
    old = ((ApakJObject **)o->u.a.data)[i];
    retainLocked(v);
    ((ApakJObject **)o->u.a.data)[i] = v;
    releaseLocked(old);
    unlock();
}

static void *newPrimArray(void *env, char t, int32_t len) {
    ApakJObject *o;
    if (len < 0) {
        apak_jniThrow(env, "java/lang/NegativeArraySizeException", "New<Type>Array");
        return NULL;
    }
    lock();
    o = newArrayLocked(t, len, NULL);
    unlock();
    return localRef(E(env), o);
}

static void *primData(void *a, char t, uint8_t *isCopy) {
    ApakJObject *o = arr(a, "Get<Type>ArrayElements");
    if (isCopy) *isCopy = 0;
    if (!o) return NULL;
    if (o->u.a.elem != t) {
        char key[64];
        snprintf(key, sizeof key, "array-type %c %c", o->u.a.elem, t);
        apak_jniLogOnce(key, "Get<Type>ArrayElements: a [%c array read as [%c", o->u.a.elem, t);
    }
    return o->u.a.data;
}

static void primRegion(void *env, void *a, char t, int32_t start, int32_t len, void *buf, int write) {
    ApakJObject *o = arr(a, write ? "Set<Type>ArrayRegion" : "Get<Type>ArrayRegion");
    size_t es = elemSize(t);
    if (!o || !buf) return;
    if (start < 0 || len < 0 || start > o->u.a.len - len) {
        apak_jniThrow(env, "java/lang/ArrayIndexOutOfBoundsException", write ? "Set<Type>ArrayRegion" : "Get<Type>ArrayRegion");
        return;
    }
    if (write) memcpy((char *)o->u.a.data + (size_t)start * es, buf, (size_t)len * es);
    else memcpy(buf, (char *)o->u.a.data + (size_t)start * es, (size_t)len * es);
}

#define ARRAYS(Name, CType, T)                                                                                        \
    static void *jni_New##Name##Array(void *env, int32_t len) { return newPrimArray(env, T, len); }                  \
    static CType *jni_Get##Name##ArrayElements(void *env, void *a, uint8_t *isCopy) {                               \
        (void)env;                                                                                                   \
        return (CType *)primData(a, T, isCopy);                                                                      \
    }                                                                                                                \
    static void jni_Release##Name##ArrayElements(void *env, void *a, CType *elems, int32_t mode) {                  \
        (void)env;                                                                                                   \
        (void)a;                                                                                                     \
        (void)elems;                                                                                                 \
        (void)mode;                                                                                                  \
    }                                                                                                                \
    static void jni_Get##Name##ArrayRegion(void *env, void *a, int32_t start, int32_t len, CType *buf) {            \
        primRegion(env, a, T, start, len, buf, 0);                                                                   \
    }                                                                                                                \
    static void jni_Set##Name##ArrayRegion(void *env, void *a, int32_t start, int32_t len, const CType *buf) {      \
        primRegion(env, a, T, start, len, (void *)buf, 1);                                                           \
    }

ARRAYS(Boolean, uint8_t, 'Z')
ARRAYS(Byte, int8_t, 'B')
ARRAYS(Char, uint16_t, 'C')
ARRAYS(Short, int16_t, 'S')
ARRAYS(Int, int32_t, 'I')
ARRAYS(Long, int64_t, 'J')
ARRAYS(Float, float, 'F')
ARRAYS(Double, double, 'D')

static void *jni_GetPrimitiveArrayCritical(void *env, void *a, uint8_t *isCopy) {
    ApakJObject *o = arr(a, "GetPrimitiveArrayCritical");
    (void)env;
    if (isCopy) *isCopy = 0;
    return o ? o->u.a.data : NULL;
}

static void jni_ReleasePrimitiveArrayCritical(void *env, void *a, void *carray, int32_t mode) {
    (void)env;
    (void)a;
    (void)carray;
    (void)mode;
}

/* ── natives, monitors, VM, buffers ─────────────────────────────────── */

static int32_t jni_RegisterNatives(void *env, void *c, const JNINativeMethodAbi *methods, int32_t n) {
    ApakJClass *k = cls(c);
    int32_t i;
    (void)env;
    if (!k || !methods || n < 0) {
        apak_jniLogOnce("RegisterNatives-null", "RegisterNatives on a null class — JNI_ERR");
        return APAK_JNI_ERR;
    }
    lock();
    for (i = 0; i < n; i++) {
        size_t j;
        int replaced = 0;
        if (!methods[i].name || !methods[i].signature || !methods[i].fnPtr) continue;
        for (j = 0; j < k->nnatives; j++) {
            if (strcmp(k->natives[j].name, methods[i].name) == 0 && strcmp(k->natives[j].sig, methods[i].signature) == 0) {
                k->natives[j].fn = methods[i].fnPtr;
                replaced = 1;
            }
        }
        if (replaced) continue;
        if (k->nnatives == k->capNatives) {
            size_t cap = k->capNatives ? k->capNatives * 2 : 16;
            NativeReg *grown = (NativeReg *)realloc(k->natives, cap * sizeof *grown);
            if (!grown) break;
            k->natives = grown;
            k->capNatives = cap;
        }
        k->natives[k->nnatives].name = strdup(methods[i].name);
        k->natives[k->nnatives].sig = strdup(methods[i].signature);
        k->natives[k->nnatives].fn = methods[i].fnPtr;
        k->nnatives++;
        if (getenv("ANDROIDPAK_DEBUG"))
            fprintf(stderr, JNI_TAG "RegisterNatives %s.%s%s\n", k->name, methods[i].name, methods[i].signature);
    }
    unlock();
    fprintf(stderr, JNI_TAG "RegisterNatives %s: %d method%s\n", k->name, (int)n, n == 1 ? "" : "s");
    return APAK_JNI_OK;
}

static int32_t jni_UnregisterNatives(void *env, void *c) {
    ApakJClass *k = cls(c);
    size_t i;
    (void)env;
    if (!k) return APAK_JNI_ERR;
    lock();
    for (i = 0; i < k->nnatives; i++) {
        free(k->natives[i].name);
        free(k->natives[i].sig);
    }
    k->nnatives = 0;
    unlock();
    return APAK_JNI_OK;
}

static pthread_mutex_t *monitorOf(ApakJObject *o) {
    lock();
    if (!o->monitor) {
        pthread_mutexattr_t a;
        o->monitor = (pthread_mutex_t *)malloc(sizeof *o->monitor);
        if (o->monitor) {
            pthread_mutexattr_init(&a);
            pthread_mutexattr_settype(&a, PTHREAD_MUTEX_RECURSIVE);
            pthread_mutex_init(o->monitor, &a);
            pthread_mutexattr_destroy(&a);
        }
    }
    unlock();
    return o->monitor;
}
static void monitorEnterObj(ApakJObject *p) {
    pthread_mutex_t *m = monitorOf(p);
    if (!m) return;
    if (p->monHeld && pthread_equal(p->monOwner, pthread_self())) {
        p->monDepth++;
        return;
    }
    pthread_mutex_lock(m);
    p->monOwner = pthread_self();
    p->monHeld = 1;
    p->monDepth = 1;
}
static void monitorExitObj(ApakJObject *p) {
    if (!p || !p->monitor) return;
    if (!p->monHeld || !pthread_equal(p->monOwner, pthread_self())) return;
    if (--p->monDepth > 0) return;
    p->monHeld = 0;
    p->monDepth = 0;
    pthread_mutex_unlock(p->monitor);
}
typedef struct JWait {
    ApakJObject *obj;
    pthread_mutex_t mu;
    pthread_cond_t cv;
    int notified;
    int waiters;
    struct JWait *next;
} JWait;
static pthread_mutex_t g_jwLock = PTHREAD_MUTEX_INITIALIZER;
static JWait *g_jwList;
static JWait *jwaitFor(ApakJObject *p, int create) {
    JWait *w;
    pthread_mutex_lock(&g_jwLock);
    for (w = g_jwList; w; w = w->next)
        if (w->obj == p) { pthread_mutex_unlock(&g_jwLock); return w; }
    if (!create) { pthread_mutex_unlock(&g_jwLock); return NULL; }
    w = (JWait *)calloc(1, sizeof *w);
    if (w) {
        w->obj = p;
        pthread_mutex_init(&w->mu, NULL);
        pthread_cond_init(&w->cv, NULL);
        w->next = g_jwList;
        g_jwList = w;
    }
    pthread_mutex_unlock(&g_jwLock);
    return w;
}
static int32_t jni_MonitorEnter(void *env, void *o) {
    ApakJObject *p = obj(o);
    (void)env;
    if (!p) return APAK_JNI_ERR;
    monitorEnterObj(p);
    return APAK_JNI_OK;
}

static int32_t jni_MonitorExit(void *env, void *o) {
    ApakJObject *p = obj(o);
    (void)env;
    if (!p || !p->monitor) return APAK_JNI_ERR;
    monitorExitObj(p);
    return APAK_JNI_OK;
}

void apak_jniLock(void) { lock(); }
void apak_jniUnlock(void) { unlock(); }
int apak_jniMonitorEnter(void *o) {
    ApakJObject *p = obj(o);
    if (!p) return APAK_JNI_ERR;
    monitorEnterObj(p);
    return APAK_JNI_OK;
}
int apak_jniMonitorExit(void *o) {
    ApakJObject *p = obj(o);
    if (!p || !p->monitor) return APAK_JNI_ERR;
    monitorExitObj(p);
    return APAK_JNI_OK;
}
int apak_jniWait(void *vo, long long ms, int ns) {
    ApakJObject *p = obj(vo);
    pthread_mutex_t *m;
    JWait *w;
    int savedDepth;
    int indefinite = (ms == 0 && ns == 0);
    int rc = 0;
    if (!p || !(m = monitorOf(p))) return -1;
    if (!p->monHeld || !pthread_equal(p->monOwner, pthread_self())) return -2;
    w = jwaitFor(p, 1);
    if (!w) return -1;
    pthread_mutex_lock(&w->mu);
    if (w->waiters == 0) w->notified = 0;
    w->waiters++;
    savedDepth = p->monDepth;
    p->monHeld = 0;
    p->monDepth = 0;
    pthread_mutex_unlock(m);
    if (indefinite) {
        while (w->notified == 0) pthread_cond_wait(&w->cv, &w->mu);
    } else {
        struct timespec ts;
        clock_gettime(CLOCK_REALTIME, &ts);
        ts.tv_sec += (time_t)(ms / 1000);
        ts.tv_nsec += (long)(ms % 1000) * 1000000L + ns;
        if (ts.tv_nsec >= 1000000000L) {
            ts.tv_sec += ts.tv_nsec / 1000000000L;
            ts.tv_nsec %= 1000000000L;
        }
        while (w->notified == 0) {
            int wr = pthread_cond_timedwait(&w->cv, &w->mu, &ts);
            if (wr == ETIMEDOUT) break;
        }
    }
    if (w->notified > 0) w->notified--;
    w->waiters--;
    if (w->waiters == 0) w->notified = 0;
    pthread_mutex_unlock(&w->mu);
    pthread_mutex_lock(m);
    p->monOwner = pthread_self();
    p->monHeld = 1;
    p->monDepth = savedDepth;
    return rc;
}
void apak_jniNotify(void *vo, int all) {
    ApakJObject *p = obj(vo);
    JWait *w;
    if (!p) return;
    w = jwaitFor(p, 0);
    if (!w) return;
    pthread_mutex_lock(&w->mu);
    if (w->waiters > 0) {
        if (all) w->notified = w->waiters;
        else if (w->notified < w->waiters) w->notified++;
        pthread_cond_broadcast(&w->cv);
    }
    pthread_mutex_unlock(&w->mu);
}
static int32_t jni_GetJavaVM(void *env, void **vm) {
    (void)env;
    if (vm) *vm = (void *)&g_vmPtr;
    return APAK_JNI_OK;
}

static void *jni_NewWeakGlobalRef(void *env, void *ref) { return jni_NewGlobalRef(env, ref); }
static void jni_DeleteWeakGlobalRef(void *env, void *ref) { jni_DeleteGlobalRef(env, ref); }

static uint8_t jni_ExceptionCheck(void *env) { return E(env)->pending != NULL; }

static void *jni_NewDirectByteBuffer(void *env, void *addr, int64_t cap) {
    ApakJObject *o;
    lock();
    o = allocObject(findClassLocked("java/nio/DirectByteBuffer", 0), K_DBUF);
    if (o) {
        if (!o->cls) o->cls = g_objectClass;
        o->u.d.addr = addr;
        o->u.d.cap = cap;
    }
    unlock();
    return localRef(E(env), o);
}

static void *jni_GetDirectBufferAddress(void *env, void *b) {
    ApakJObject *o = obj(b);
    (void)env;
    return o && o->kind == K_DBUF ? o->u.d.addr : NULL;
}

static int64_t jni_GetDirectBufferCapacity(void *env, void *b) {
    ApakJObject *o = obj(b);
    (void)env;
    return o && o->kind == K_DBUF ? o->u.d.cap : -1;
}

static int32_t jni_GetObjectRefType(void *env, void *ref) {
    ApakJObject *o = (ApakJObject *)ref;
    (void)env;
    if (!o || o->magic != OBJ_MAGIC) return 0;              /* JNIInvalidRefType   */
    return (o->globals > 0 || (o->flags & F_PERMANENT)) ? 2 /* JNIGlobalRefType    */
                                                        : 1; /* JNILocalRefType     */
}

/* ── JavaVM ──────────────────────────────────────────────────────────── */

static int32_t vm_DestroyJavaVM(void *vm) {
    (void)vm;
    return APAK_JNI_OK;
}

static int32_t vm_Attach(void *vm, void **env, void *args) {
    ApakJEnv *e;
    (void)vm;
    (void)args;
    e = threadEnv(1);
    if (env) *env = e;
    return e ? APAK_JNI_OK : APAK_JNI_ERR;
}

static int32_t vm_Detach(void *vm) {
    ApakJEnv *e;
    (void)vm;
    e = threadEnv(0);
    if (!e || e == g_mainEnv) return APAK_JNI_OK;
    pthread_setspecific(g_envKey, NULL);
    envDestroy(e);
    return APAK_JNI_OK;
}

static int32_t vm_GetEnv(void *vm, void **env, int32_t version) {
    (void)vm;
    if (version != 0x00010001 && version != 0x00010002 && version != 0x00010004 && version != APAK_JNI_VERSION_1_6) {
        if (env) *env = NULL;
        apak_jniLogOnce("GetEnv-version", "GetEnv(version 0x%x) -> JNI_EVERSION (Android supports up to 1.6)",
                        (unsigned)version);
        return APAK_JNI_EVERSION;
    }
    if (env) *env = threadEnv(1);
    return APAK_JNI_OK;
}

/* Exported for libraries that ask the invocation API (libnativehelper). */
int32_t apak_jniGetCreatedJavaVMs(void **vms, int32_t cap, int32_t *count);
int32_t apak_jniGetCreatedJavaVMs(void **vms, int32_t cap, int32_t *count) {
    if (count) *count = 1;
    if (vms && cap > 0) vms[0] = (void *)&g_vmPtr;
    return APAK_JNI_OK;
}

/* ── the tables ──────────────────────────────────────────────────────── */

#define T(i, f) g_table[i] = (const void *)(f)
#define T3(i, Name) T(i, jni_##Name), T((i) + 1, jni_##Name##V), T((i) + 2, jni_##Name##A)

static void buildTables(void) {
    T(4, jni_GetVersion);
    T(5, jni_DefineClass);
    T(6, jni_FindClass);
    T(7, jni_FromReflectedMethod);
    T(8, jni_FromReflectedField);
    T(9, jni_ToReflectedMethod);
    T(10, jni_GetSuperclass);
    T(11, jni_IsAssignableFrom);
    T(12, jni_ToReflectedField);
    T(13, jni_Throw);
    T(14, jni_ThrowNew);
    T(15, jni_ExceptionOccurred);
    T(16, jni_ExceptionDescribe);
    T(17, jni_ExceptionClear);
    T(18, jni_FatalError);
    T(19, jni_PushLocalFrame);
    T(20, jni_PopLocalFrame);
    T(21, jni_NewGlobalRef);
    T(22, jni_DeleteGlobalRef);
    T(23, jni_DeleteLocalRef);
    T(24, jni_IsSameObject);
    T(25, jni_NewLocalRef);
    T(26, jni_EnsureLocalCapacity);
    T(27, jni_AllocObject);
    T3(28, NewObject);
    T(31, jni_GetObjectClass);
    T(32, jni_IsInstanceOf);
    T(33, jni_GetMethodID);
    T3(34, CallObjectMethod);
    T3(37, CallBooleanMethod);
    T3(40, CallByteMethod);
    T3(43, CallCharMethod);
    T3(46, CallShortMethod);
    T3(49, CallIntMethod);
    T3(52, CallLongMethod);
    T3(55, CallFloatMethod);
    T3(58, CallDoubleMethod);
    T3(61, CallVoidMethod);
    T3(64, CallNonvirtualObjectMethod);
    T3(67, CallNonvirtualBooleanMethod);
    T3(70, CallNonvirtualByteMethod);
    T3(73, CallNonvirtualCharMethod);
    T3(76, CallNonvirtualShortMethod);
    T3(79, CallNonvirtualIntMethod);
    T3(82, CallNonvirtualLongMethod);
    T3(85, CallNonvirtualFloatMethod);
    T3(88, CallNonvirtualDoubleMethod);
    T3(91, CallNonvirtualVoidMethod);
    T(94, jni_GetFieldID);
    T(95, jni_GetObjectField);
    T(96, jni_GetBooleanField);
    T(97, jni_GetByteField);
    T(98, jni_GetCharField);
    T(99, jni_GetShortField);
    T(100, jni_GetIntField);
    T(101, jni_GetLongField);
    T(102, jni_GetFloatField);
    T(103, jni_GetDoubleField);
    T(104, jni_SetObjectField);
    T(105, jni_SetBooleanField);
    T(106, jni_SetByteField);
    T(107, jni_SetCharField);
    T(108, jni_SetShortField);
    T(109, jni_SetIntField);
    T(110, jni_SetLongField);
    T(111, jni_SetFloatField);
    T(112, jni_SetDoubleField);
    T(113, jni_GetStaticMethodID);
    T3(114, CallStaticObjectMethod);
    T3(117, CallStaticBooleanMethod);
    T3(120, CallStaticByteMethod);
    T3(123, CallStaticCharMethod);
    T3(126, CallStaticShortMethod);
    T3(129, CallStaticIntMethod);
    T3(132, CallStaticLongMethod);
    T3(135, CallStaticFloatMethod);
    T3(138, CallStaticDoubleMethod);
    T3(141, CallStaticVoidMethod);
    T(144, jni_GetStaticFieldID);
    T(145, jni_GetStaticObjectField);
    T(146, jni_GetStaticBooleanField);
    T(147, jni_GetStaticByteField);
    T(148, jni_GetStaticCharField);
    T(149, jni_GetStaticShortField);
    T(150, jni_GetStaticIntField);
    T(151, jni_GetStaticLongField);
    T(152, jni_GetStaticFloatField);
    T(153, jni_GetStaticDoubleField);
    T(154, jni_SetStaticObjectField);
    T(155, jni_SetStaticBooleanField);
    T(156, jni_SetStaticByteField);
    T(157, jni_SetStaticCharField);
    T(158, jni_SetStaticShortField);
    T(159, jni_SetStaticIntField);
    T(160, jni_SetStaticLongField);
    T(161, jni_SetStaticFloatField);
    T(162, jni_SetStaticDoubleField);
    T(163, jni_NewString);
    T(164, jni_GetStringLength);
    T(165, jni_GetStringChars);
    T(166, jni_ReleaseStringChars);
    T(167, jni_NewStringUTF);
    T(168, jni_GetStringUTFLength);
    T(169, jni_GetStringUTFChars);
    T(170, jni_ReleaseStringUTFChars);
    T(171, jni_GetArrayLength);
    T(172, jni_NewObjectArray);
    T(173, jni_GetObjectArrayElement);
    T(174, jni_SetObjectArrayElement);
    T(175, jni_NewBooleanArray);
    T(176, jni_NewByteArray);
    T(177, jni_NewCharArray);
    T(178, jni_NewShortArray);
    T(179, jni_NewIntArray);
    T(180, jni_NewLongArray);
    T(181, jni_NewFloatArray);
    T(182, jni_NewDoubleArray);
    T(183, jni_GetBooleanArrayElements);
    T(184, jni_GetByteArrayElements);
    T(185, jni_GetCharArrayElements);
    T(186, jni_GetShortArrayElements);
    T(187, jni_GetIntArrayElements);
    T(188, jni_GetLongArrayElements);
    T(189, jni_GetFloatArrayElements);
    T(190, jni_GetDoubleArrayElements);
    T(191, jni_ReleaseBooleanArrayElements);
    T(192, jni_ReleaseByteArrayElements);
    T(193, jni_ReleaseCharArrayElements);
    T(194, jni_ReleaseShortArrayElements);
    T(195, jni_ReleaseIntArrayElements);
    T(196, jni_ReleaseLongArrayElements);
    T(197, jni_ReleaseFloatArrayElements);
    T(198, jni_ReleaseDoubleArrayElements);
    T(199, jni_GetBooleanArrayRegion);
    T(200, jni_GetByteArrayRegion);
    T(201, jni_GetCharArrayRegion);
    T(202, jni_GetShortArrayRegion);
    T(203, jni_GetIntArrayRegion);
    T(204, jni_GetLongArrayRegion);
    T(205, jni_GetFloatArrayRegion);
    T(206, jni_GetDoubleArrayRegion);
    T(207, jni_SetBooleanArrayRegion);
    T(208, jni_SetByteArrayRegion);
    T(209, jni_SetCharArrayRegion);
    T(210, jni_SetShortArrayRegion);
    T(211, jni_SetIntArrayRegion);
    T(212, jni_SetLongArrayRegion);
    T(213, jni_SetFloatArrayRegion);
    T(214, jni_SetDoubleArrayRegion);
    T(215, jni_RegisterNatives);
    T(216, jni_UnregisterNatives);
    T(217, jni_MonitorEnter);
    T(218, jni_MonitorExit);
    T(219, jni_GetJavaVM);
    T(220, jni_GetStringRegion);
    T(221, jni_GetStringUTFRegion);
    T(222, jni_GetPrimitiveArrayCritical);
    T(223, jni_ReleasePrimitiveArrayCritical);
    T(224, jni_GetStringCritical);
    T(225, jni_ReleaseStringCritical);
    T(226, jni_NewWeakGlobalRef);
    T(227, jni_DeleteWeakGlobalRef);
    T(228, jni_ExceptionCheck);
    T(229, jni_NewDirectByteBuffer);
    T(230, jni_GetDirectBufferAddress);
    T(231, jni_GetDirectBufferCapacity);
    T(232, jni_GetObjectRefType);
    g_invoke[3] = (const void *)vm_DestroyJavaVM;
    g_invoke[4] = (const void *)vm_Attach;
    g_invoke[5] = (const void *)vm_Detach;
    g_invoke[6] = (const void *)vm_GetEnv;
    g_invoke[7] = (const void *)vm_Attach; /* AttachCurrentThreadAsDaemon */
}

/* ── bootstrap and the runner API ───────────────────────────────────── */

static char *dupOr(const char *s, const char *dflt) { return strdup(s ? s : dflt); }

int apak_jniEnabled(void) {
    const char *v = getenv("ANDROIDPAK_JNI");
    return !(v && strcmp(v, "off") == 0);
}

void apak_jniAddPack(const ApakJniPack *pack) {
    if (pack && g_npacks < (int)(sizeof g_packs / sizeof g_packs[0])) g_packs[g_npacks++] = pack;
}

static void bootstrapLocked(void) {
    ApakJClass *c;
    g_objectClass = newClassLocked("java/lang/Object", NULL);
    g_classClass = newClassLocked("java/lang/Class", "java/lang/Object");
    g_objectClass->obj.cls = g_classClass;
    g_classClass->obj.cls = g_classClass;
    g_stringClass = newClassLocked("java/lang/String", "java/lang/Object");
    g_stringClass->stringKind = 1;
    g_throwableClass = newClassLocked("java/lang/Throwable", "java/lang/Object");
    c = g_objectClass;
    c->superResolved = 1;
}

static const char *activityClassFor(char *buf, size_t cap) {
    int i;
    for (i = 0; i < g_nactive; i++)
        if (g_active[i]->activityClass) return g_active[i]->activityClass;
    if (g_cfg.activityClass && *g_cfg.activityClass) {
        normalizeName(g_cfg.activityClass, buf, cap);
        return buf;
    }
    return g_cfg.gameActivity ? "com/google/androidgamesdk/GameActivity" : "android/app/NativeActivity";
}

static void initOnce(const ApakJniConfig *cfg) {
    static ApakJniConfig empty;
    char actName[512];
    const char *act;
    ApakJClass *ac;
    int i;
    const char *unknown = getenv("ANDROIDPAK_JNI_UNKNOWN");
    if (g_ready) return;
    if (!cfg) cfg = &empty;
    g_trace = getenv("ANDROIDPAK_JNI_TRACE") && strcmp(getenv("ANDROIDPAK_JNI_TRACE"), "0") != 0;
    g_unknownPhantom = g_unknownPhantomWanted || (unknown && strcmp(unknown, "phantom") == 0);
    g_cfg = *cfg;
    g_cfg.packageName = dupOr(cfg->packageName, "");
    g_cfg.activityClass = dupOr(cfg->activityClass, "");
    g_cfg.versionName = dupOr(cfg->versionName, "");
    g_cfg.apkPath = dupOr(cfg->apkPath, "");
    g_cfg.stagedRoot = dupOr(cfg->stagedRoot, ".");
    g_cfg.libDir = dupOr(cfg->libDir, "");
    g_cfg.dataRoot = dupOr(cfg->dataRoot, ".");
    g_cfg.filesDir = dupOr(cfg->filesDir, g_cfg.dataRoot);
    g_cfg.externalDir = dupOr(cfg->externalDir, g_cfg.dataRoot);
    g_cfg.obbDir = dupOr(cfg->obbDir, g_cfg.dataRoot);
    g_cfg.cacheDir = dupOr(cfg->cacheDir, g_cfg.dataRoot);
    g_cfg.model = dupOr(cfg->model, "TrimUI Smart Pro");
    g_cfg.board = dupOr(cfg->board, "tg5040");
    if (g_cfg.panelW <= 0 || g_cfg.panelH <= 0) {
        g_cfg.panelW = 1280;
        g_cfg.panelH = 720;
    }
    if (g_cfg.dpi <= 0.0f) g_cfg.dpi = 296.0f;
    if (g_cfg.sdkVersion <= 0) g_cfg.sdkVersion = ANDROIDRT_SDK_VERSION;

    buildTables();
    pthread_once(&g_keyOnce, keyInit);
    g_mainEnv = threadEnv(1);
    if (g_mainEnv) g_mainEnv->isMain = 1;
    lock();
    bootstrapLocked();
    unlock();
    apak_jniDefineBase();
    /* The APK's own classes and bytecode, declared before anything can ask for
     * the activity: the object made below is then the app's real class. */
    if (g_cfg.bindApkClasses) g_cfg.bindApkClasses();
    g_nactive = 0;
    for (i = 0; i < g_npacks; i++) {
        int k;
        for (k = 0; g_packs[i]->packages && g_packs[i]->packages[k]; k++) {
            if (strcmp(g_packs[i]->packages[k], g_cfg.packageName) == 0) {
                g_active[g_nactive++] = g_packs[i];
                break;
            }
        }
    }
    for (i = 0; i < g_nactive; i++) {
        if (g_active[i]->define) g_active[i]->define(&g_cfg);
        fprintf(stderr, JNI_TAG "class pack \"%s\" for %s\n", g_active[i]->name, g_cfg.packageName);
    }

    act = activityClassFor(actName, sizeof actName);
    lock();
    ac = findClassLocked(act, 1);
    if (!ac) {
        /* the manifest names an activity no DEX index confirms: model it as
         * the framework class the entry point implies */
        ac = newClassLocked(act, g_cfg.gameActivity ? "com/google/androidgamesdk/GameActivity"
                                                    : "android/app/NativeActivity");
        if (ac) ac->phantom = 1;
    }
    g_activity = ac ? newInstanceLocked(ac) : NULL;
    if (g_activity) g_activity->flags |= F_PERMANENT;
    unlock();
    g_ready = 1;
    fprintf(stderr, JNI_TAG "Java environment: activity %s%s, JNI 1.6, %d class pack%s\n", ac ? ac->name : "?",
            ac && ac->phantom ? " (no implementation: defaults)" : "", g_nactive, g_nactive == 1 ? "" : "s");
}

void apak_jniInit(const ApakJniConfig *cfg) {
    if (!apak_jniEnabled()) return;
    initOnce(cfg);
}

const ApakJniConfig *apak_jniConfig(void) { return &g_cfg; }

/* The original actbridge.h entry points (ANDROIDPAK_JNI=off: NULL). */
void *apak_jniVM(void) {
    if (!apak_jniEnabled()) return NULL;
    initOnce(NULL);
    return (void *)&g_vmPtr;
}

void *apak_jniEnv(void) {
    if (!apak_jniEnabled()) return NULL;
    initOnce(NULL);
    return g_mainEnv;
}

void *apak_jniActivityObject(void) {
    if (!apak_jniEnabled()) return NULL;
    initOnce(NULL);
    return g_activity;
}

void *apak_jniMainEnv(void) { return g_mainEnv; }
void *apak_jniThreadEnv(void) { return threadEnv(1); }
ApakJObject *apak_jniActivity(void) { return g_activity; }

/* The thread that runs the Java activity's lifecycle and frame loop. Android
 * starts activities on its main thread only; a callback on another thread (a
 * Handler worker, a helper) posts the start instead of racing the window. */
static pthread_t g_activityThread;
static int g_activityThreadSet;
void apak_jniMarkActivityThread(void) {
    if (!g_activityThreadSet) {
        g_activityThread = pthread_self();
        g_activityThreadSet = 1;
    }
}
int apak_jniOnActivityThread(void) {
    return g_activityThreadSet && pthread_equal(pthread_self(), g_activityThread);
}

/* Another screen of this app starts: a new activity object of that class becomes
 * the one the app runs, and the launch's activity class follows it, so the DEX
 * tier's onCreate for it lands on that class. One screen runs at a time; the
 * screen that started it keeps its own object (and its own finish() is then
 * ignored, as Android's finished activity no longer owns the window). */
int apak_jniSetActivityClass(const char *clsName) {
    char name[512];
    ApakJClass *c;
    ApakJObject *a;
    if (!apak_jniEnabled() || !g_ready || !clsName || !*clsName) return -1;
    {
        const char *p = clsName;
        size_t i;
        for (i = 0; p[i] && i + 1 < sizeof name; i++) name[i] = p[i] == '.' ? '/' : p[i];
        name[i] = '\0';
    }
    lock();
    c = findClassLocked(name, 1);
    if (!c) {
        /* A class the app names that the table has not seen yet is resolved
         * through the DEX index (the same path Class.forName takes), so a screen
         * the manifest or an Intent names by string still starts. */
        unlock();
        c = apak_jniLoadClass(name);
        lock();
    }
    if (!c) {
        unlock();
        fprintf(stderr, "[androidrt][lifecycle] %s is not a class this runtime can make\n", name);
        return -1;
    }
    a = newInstanceLocked(c);
    if (!a) {
        unlock();
        fprintf(stderr, "[androidrt][lifecycle] %s could not be instantiated\n", name);
        return -1;
    }
    a->flags |= F_PERMANENT;
    if (g_activity && g_activity != a) {
        /* The screen that started this one keeps its own object: the app may
         * still hold it — a posted callback that calls finish(), a listener it
         * stored on a view — so the runtime keeps a reference of its own. Without
         * it the previous screen was destroyed as soon as anything dropped its
         * last handle, and the app's own callback then called finish() on a dead
         * reference ("no method TutorialActivity.finish()V (receiver class )",
         * NoSuchMethodError in a posted callback). */
        g_activity->flags &= ~(unsigned)F_PERMANENT;
        /* The runtime's own reference is the one the object was created with
         * (refs = 1); every retain taken while it was rooted was counted, so
         * its count is already the sum of its real owners. Never let it sit at
         * zero now that releases can reach it. */
        if (g_activity->refs < 1) g_activity->refs = 1;
    }
    g_activity = a;
    g_cfg.activityClass = strdup(name);
    unlock();
    /* the Window, its manager and the decor view belong to the screen that had
     * them: the new screen builds its own, and it is themed by its own
     * android:theme */
    apak_jniResetActivityWindow();
    apak_jniResetActivityTheme();
    return 0;
}


int apak_jniCallOnLoad(void *onLoad, const char *libName) {
    typedef int32_t (*OnLoad)(void *vm, void *reserved);
    int32_t v;
    if (!onLoad || !g_ready) return -1;
    fprintf(stderr, JNI_TAG "JNI_OnLoad of %s\n", libName ? libName : "?");
    pushFrame(g_mainEnv);
    v = ((OnLoad)onLoad)((void *)&g_vmPtr, NULL);
    lock();
    popFrameLocked(g_mainEnv);
    unlock();
    apak_jniExceptionReport(g_mainEnv, "JNI_OnLoad");
    if (v != 0x00010001 && v != 0x00010002 && v != 0x00010004 && v != APAK_JNI_VERSION_1_6)
        fprintf(stderr, JNI_TAG "%s: JNI_OnLoad returned version 0x%x — Android would refuse to load this library\n",
                libName ? libName : "?", (unsigned)v);
    return (int)v;
}

void apak_jniEvent(int event) {
    int i;
    for (i = 0; i < g_nactive; i++)
        if (g_active[i]->event) g_active[i]->event(event);
}

typedef struct Task {
    void (*fn)(void *);
    void *arg;
    struct Task *next;
} Task;
static Task *g_tasks, *g_tasksTail;
static pthread_mutex_t g_taskLock = PTHREAD_MUTEX_INITIALIZER;

void apak_jniPost(void (*fn)(void *arg), void *arg) {
    Task *t = (Task *)calloc(1, sizeof *t);
    if (!t) return;
    t->fn = fn;
    t->arg = arg;
    pthread_mutex_lock(&g_taskLock);
    if (g_tasksTail) g_tasksTail->next = t;
    else g_tasks = t;
    g_tasksTail = t;
    pthread_mutex_unlock(&g_taskLock);
}

#define PUMP_HOOKS 8
static void (*g_pumpHooks[PUMP_HOOKS])(void);

void apak_jniAddPumpHook(void (*fn)(void)) {
    int i;
    if (!fn) return;
    for (i = 0; i < PUMP_HOOKS; i++) {
        if (g_pumpHooks[i] == fn) return;
        if (!g_pumpHooks[i]) {
            g_pumpHooks[i] = fn;
            return;
        }
    }
}

void apak_jniPump(void) {
    int h;
    for (h = 0; h < PUMP_HOOKS; h++)
        if (g_pumpHooks[h]) g_pumpHooks[h]();
    for (;;) {
        Task *t;
        pthread_mutex_lock(&g_taskLock);
        t = g_tasks;
        if (t) {
            g_tasks = t->next;
            if (!g_tasks) g_tasksTail = NULL;
        }
        pthread_mutex_unlock(&g_taskLock);
        if (!t) break;
        if (g_mainEnv) pushFrame(g_mainEnv);
        t->fn(t->arg);
        if (g_mainEnv) {
            lock();
            popFrameLocked(g_mainEnv);
            unlock();
            apak_jniExceptionReport(g_mainEnv, "a posted callback");
            /* A posted callback is a boundary of its own: a native title that
             * posts work but has no drawn-frame loop of its own still gets its
             * runtime references released here (a drain only ever drops the one
             * reference the runtime added, so nothing it holds can die). */
            lock();
            zoneDrainLocked(g_mainEnv);
            unlock();
        }
        free(t);
    }
}

/* In the order the game asked (the list is built newest-first): the first
 * entries are what stops a game first, and JukaHub's launch toast names the
 * first one (androidpak.go). */
static void printList(const char *title, ReportItem *list, size_t count) {
    ReportItem *r, **order;
    size_t shown = 0, n = 0;
    if (!count) return;
    fprintf(stderr, JNI_TAG "report: %s (%zu):\n", title, count);
    order = (ReportItem **)malloc(count * sizeof *order);
    if (order) {
        for (r = list; r && n < count; r = r->next) order[n++] = r;
        for (; shown < n && shown < 60; shown++) fprintf(stderr, JNI_TAG "report:   %s\n", order[n - 1 - shown]->text);
        free(order);
    } else {
        for (r = list; r && shown < 60; r = r->next, shown++) fprintf(stderr, JNI_TAG "report:   %s\n", r->text);
    }
    if (count > shown) fprintf(stderr, JNI_TAG "report:   ... and %zu more (each was logged when first seen)\n", count - shown);
}

void apak_jniReport(void) {
    if (!g_ready) return;
    lock();
    fprintf(stderr, JNI_TAG "report: %zu unknown classes, %zu APK classes without implementation, %zu unimplemented "
                    "members (%zu called)\n",
            g_nUnknownClasses, g_nApkClasses, g_nPhantomMembers - g_nPhantomCalls, g_nPhantomCalls);
    printList("FindClass returned null for", g_unknownClasses, g_nUnknownClasses);
    printList("unimplemented members (\"call ...\" = the game called it)", g_phantomMembers, g_nPhantomMembers);
    fprintf(stderr, JNI_TAG "report: the interpreter's zone held at most %zu reference(s), %zu released at "
                    "frame boundaries, %zu still held; %zu native-frame local(s)\n",
            g_mainEnv ? g_mainEnv->zonePeak : 0, g_mainEnv ? g_mainEnv->zoneReleased : 0,
            g_mainEnv ? g_mainEnv->nzone : 0, g_mainEnv ? g_mainEnv->nlocals : 0);
    unlock();
}

/* ── helpers for implementations ────────────────────────────────────── */

ApakJObject *apak_jniNewString(const char *utf8) { return newStringUtf8(utf8); }
ApakJObject *apak_jniNewStringUtf16(const uint16_t *chars, int32_t len) { return newStringObj(chars, len); }

ApakJObject *apak_jniNewInstance(const char *className) {
    ApakJObject *o;
    lock();
    o = newInstanceLocked(findClassLocked(className, 1));
    unlock();
    /* A constructor that hands back nothing is what leaves an app's own field
     * null and its next call a null-receiver throw: name the class here, so
     * the log says which allocation the run was missing. */
    if (!o && className && getenv("ANDROIDPAK_LAYOUT_DEBUG"))
        fprintf(stderr, "[androidrt][jni] new %s produced no object\n", className);
    return o;
}

ApakJObject *apak_jniNewArray(char elemType, int32_t len, const char *elemClass) {
    ApakJObject *o;
    lock();
    o = newArrayLocked(elemType, len, elemClass);
    unlock();
    return o;
}

ApakJObject *apak_jniNewByteArray(const void *data, size_t len) {
    ApakJObject *o;
    if (len > 0x7fffffff) return NULL;
    o = apak_jniNewArray('B', (int32_t)len, NULL);
    if (o && len && data) memcpy(o->u.a.data, data, len);
    return o;
}

ApakJObject *apak_jniNewIntArray(const int32_t *vals, size_t n) {
    ApakJObject *o;
    if (n > 0x7fffffff) return NULL;
    o = apak_jniNewArray('I', (int32_t)n, NULL);
    if (o && n && vals) memcpy(o->u.a.data, vals, n * sizeof(int32_t));
    return o;
}

ApakJObject *apak_jniNewStringArray(const char *const *items, size_t n) {
    ApakJObject *o;
    size_t i;
    if (n > 0x7fffffff) return NULL;
    o = apak_jniNewArray('L', (int32_t)n, "java/lang/String");
    for (i = 0; o && i < n; i++) apak_jniArraySet(o, (int32_t)i, apak_jniNewString(items[i]));
    return o;
}

int apak_jniArraySet(ApakJObject *array, int32_t index, ApakJObject *value) {
    ApakJObject *old;
    if (!array || array->kind != K_ARRAY || array->u.a.elem != 'L' || index < 0 || index >= array->u.a.len) return -1;
    lock();
    old = ((ApakJObject **)array->u.a.data)[index];
    retainLocked(value);
    ((ApakJObject **)array->u.a.data)[index] = value;
    releaseLocked(old);
    unlock();
    return 0;
}

void *apak_jniArrayData(ApakJObject *array, int32_t *len, char *elemType) {
    if (!array || array->magic != OBJ_MAGIC || array->kind != K_ARRAY) {
        if (len) *len = 0;
        return NULL;
    }
    if (len) *len = array->u.a.len;
    if (elemType) *elemType = array->u.a.elem;
    return array->u.a.data;
}

/* An array's length and one of its elements, for the runtime's own callers
 * (a Java array answers array-length, but a C caller has no opcode to read). */
int32_t apak_jniArrayCount(ApakJObject *array) {
    int32_t n = 0;
    apak_jniArrayData(array, &n, NULL);
    return n;
}
ApakJObject *apak_jniArrayGet(ApakJObject *array, int32_t index) {
    int32_t n = 0;
    char et = 0;
    void *d;
    if (index < 0) return NULL;
    d = apak_jniArrayData(array, &n, &et);
    if (!d || et != 'L' || index >= n) return NULL;
    return ((ApakJObject **)d)[index];
}

const char *apak_jniStringUtf(ApakJObject *s) {
    return s && s->magic == OBJ_MAGIC && s->kind == K_STRING ? s->u.s.utf : NULL;
}

int32_t apak_jniStringLength(ApakJObject *s) {
    return s && s->magic == OBJ_MAGIC && s->kind == K_STRING ? s->u.s.len : 0;
}

/* String contents of an existing string object (String constructors). */
void apak_jniStringSet(ApakJObject *s, const uint16_t *chars, int32_t len);
void apak_jniStringSet(ApakJObject *s, const uint16_t *chars, int32_t len) {
    if (!s || s->magic != OBJ_MAGIC || s->kind != K_STRING) return;
    lock();
    stringReplace(s, chars, len);
    unlock();
}

void apak_jniStringSetUtf8(ApakJObject *s, const char *utf8, size_t len);
void apak_jniStringSetUtf8(ApakJObject *s, const char *utf8, size_t len) {
    int32_t n;
    uint16_t *buf;
    if (!s || !utf8) return;
    n = utf8ToUtf16(utf8, len, NULL);
    buf = (uint16_t *)malloc(((size_t)n + 1) * sizeof *buf);
    if (!buf) return;
    utf8ToUtf16(utf8, len, buf);
    apak_jniStringSet(s, buf, n);
    free(buf);
}

const uint16_t *apak_jniStringChars(ApakJObject *s);
const uint16_t *apak_jniStringChars(ApakJObject *s) {
    return s && s->magic == OBJ_MAGIC && s->kind == K_STRING ? s->u.s.chars : NULL;
}

ApakJObject *apak_jniRetain(ApakJObject *o) {
    lock();
    retainLocked(o);
    unlock();
    return o;
}

void apak_jniRelease(ApakJObject *o) {
    lock();
    releaseLocked(o);
    unlock();
}

static ApakJField *fieldByName(ApakJObject *o, const char *name, int isStatic, ApakJClass *c) {
    ApakJField *f;
    lock();
    if (!c && o) c = o->cls;
    if (c) computeLayoutLocked(c);
    f = c ? findFieldLocked(c, name, NULL, isStatic) : NULL;
    unlock();
    return f;
}

int apak_jniFieldSet(ApakJObject *o, const char *name, ApakJValue v) {
    ApakJField *f;
    if (!o || o->magic != OBJ_MAGIC) return -1;
    f = fieldByName(o, name, 0, NULL);
    if (!f) return -1;
    fieldSet(o, f, v);
    return 0;
}

int apak_jniFieldGet(ApakJObject *o, const char *name, ApakJValue *v) {
    ApakJField *f;
    ApakJValue *slot;
    if (!o || o->magic != OBJ_MAGIC || !v) return -1;
    f = fieldByName(o, name, 0, NULL);
    if (!f) return -1;
    lock();
    slot = slotFor(o, f, 0);
    v->j = 0;
    if (slot) *v = *slot;
    unlock();
    return 0;
}

int apak_jniStaticSet(const char *className, const char *name, ApakJValue v) {
    ApakJClass *c;
    ApakJField *f;
    apak_dexvmEnsureInit(className);
    lock();
    c = findClassLocked(className, 0);
    unlock();
    if (!c) return -1;
    f = fieldByName(NULL, name, 1, c);
    if (!f) return -1;
    staticSet(f, v);
    return 0;
}

int apak_jniStaticGet(const char *className, const char *name, ApakJValue *v) {
    ApakJClass *c;
    ApakJField *f;
    if (!v) return -1;
    apak_dexvmEnsureInit(className);
    lock();
    c = findClassLocked(className, 0);
    unlock();
    if (!c) return -1;
    f = fieldByName(NULL, name, 1, c);
    if (!f) return -1;
    *v = staticGet(g_mainEnv, f);
    return 0;
}

int apak_jniFieldType(ApakJObject *o, const char *className, const char *name, char *type) {
    ApakJClass *c = NULL;
    ApakJField *f = NULL;
    if (!name || !type) return -1;
    lock();
    if (o && o->magic == OBJ_MAGIC) {
        c = o->cls;
        if (c) computeLayoutLocked(c);
        f = c ? findFieldLocked(c, name, NULL, 0) : NULL;
    } else if (className) {
        c = findClassLocked(className, 0);
        if (c) {
            computeLayoutLocked(c);
            f = findFieldLocked(c, name, NULL, 1);
        }
    }
    if (f) *type = f->type;
    unlock();
    return f ? 0 : -1;
}

int apak_jniDeclaredFieldCount(const char *className) {
    ApakJClass *c;
    int n = 0;
    if (!className) return 0;
    lock();
    c = findClassLocked(className, 0);
    if (c) n = (int)c->nfields;
    unlock();
    return n;
}
int apak_jniFieldSig(const char *className, const char *name, char *buf, size_t cap) {
    ApakJClass *c;
    ApakJField *f = NULL;
    if (!className || !name || !buf || !cap) return -1;
    lock();
    c = findClassLocked(className, 0);
    if (c) f = findFieldLocked(c, name, NULL, 0);
    if (!f) f = c ? findFieldLocked(c, name, NULL, 1) : NULL;
    if (f) snprintf(buf, cap, "%s", f->sig ? f->sig : "");
    unlock();
    return f ? 0 : -1;
}
int apak_jniDeclaredFieldAt(const char *className, int index, const char **name, const char **sig, int *isStatic) {
    ApakJClass *c;
    ApakJField *f = NULL;
    if (!className || index < 0) return -1;
    lock();
    c = findClassLocked(className, 0);
    if (c && (size_t)index < c->nfields) f = c->fields[index];
    if (f) {
        if (name) *name = f->name;
        if (sig) *sig = f->sig;
        if (isStatic) *isStatic = f->isStatic;
    }
    unlock();
    return f ? 0 : -1;
}

int apak_jniDeclaredMethodCount(const char *className) {
    ApakJClass *c;
    int n = 0;
    if (!className) return 0;
    lock();
    c = findClassLocked(className, 0);
    if (c) n = (int)c->nmethods;
    unlock();
    return n;
}

int apak_jniDeclaredMethodAt(const char *className, int index, const char **name, const char **sig, int *isStatic,
                             int *access) {
    ApakJClass *c;
    ApakJMethod *m = NULL;
    if (!className || index < 0) return -1;
    lock();
    c = findClassLocked(className, 0);
    if (c && (size_t)index < c->nmethods) m = c->methods[index];
    if (m) {
        if (name) *name = m->name;
        if (sig) *sig = m->sig;
        if (isStatic) *isStatic = m->isStatic;
        if (access) *access = m->access;
    }
    unlock();
    return m ? 0 : -1;
}

int apak_jniClassIfaces(const char *className, const char ***out) {
    ApakJClass *c;
    int n = 0;
    if (!className) return 0;
    lock();
    c = findClassLocked(className, 0);
    if (c) {
        loadIfacesLocked(c);
        if (out) *out = (const char **)c->ifaces;
        n = c->nifaces;
    }
    unlock();
    return n;
}

void apak_jniSetPayload(ApakJObject *o, void *payload, void (*freeFn)(void *)) {
    if (!o || o->magic != OBJ_MAGIC) return;
    lock();
    if (o->freePayload && o->payload && o->payload != payload) o->freePayload(o->payload);
    o->payload = payload;
    o->freePayload = freeFn;
    unlock();
}

void *apak_jniPayload(ApakJObject *o) { return o && o->magic == OBJ_MAGIC ? o->payload : NULL; }

ApakJClass *apak_jniFindClass(const char *name) {
    ApakJClass *c;
    lock();
    c = findClassLocked(name, 1);
    unlock();
    return c;
}

int apak_jniClassIsDefined(const char *rawName) {
    char name[512];
    const char *superName = NULL;
    int ok;
    if (!rawName || !*rawName) return 0;
    normalizeName(rawName, name, sizeof name);
    if (!name[0]) return 0;
    lock();
    ok = findClassLocked(name, 0) != NULL;
    unlock();
    if (!ok && g_cfg.classInApk) ok = g_cfg.classInApk(name, &superName);
    return ok;
}

ApakJClass *apak_jniClassOf(ApakJObject *o) { return o && o->magic == OBJ_MAGIC ? o->cls : NULL; }
const char *apak_jniClassName(const ApakJClass *c) { return c ? c->name : ""; }

ApakJClass *apak_jniAsClass(ApakJObject *o) {
    return o && o->magic == OBJ_MAGIC && o->kind == K_CLASS ? (ApakJClass *)o : NULL;
}

ApakJClass *apak_jniSuperclass(ApakJClass *c) {
    ApakJClass *s;
    lock();
    s = superOfLocked(c);
    unlock();
    return s;
}

/* The n-th method a class declares under this name (its own table, not its
 * superclasses). Class.getConstructors() lists the <init> entries this way. */
int apak_jniClassMethodCount(const char *className, const char *name) {
    ApakJClass *c;
    size_t i;
    int n = 0;
    if (!className || !name) return 0;
    lock();
    c = findClassLocked(className, 0);
    if (c)
        for (i = 0; i < c->nmethods; i++) {
            ApakJMethod *m = c->methods[i];
            if (m && !m->phantom && m->name && strcmp(m->name, name) == 0) n++;
        }
    unlock();
    return n;
}
const char *apak_jniClassMethodSig(const char *className, const char *name, int index) {
    ApakJClass *c;
    size_t i;
    const char *sig = NULL;
    int k = 0;
    if (!className || !name || index < 0) return NULL;
    lock();
    c = findClassLocked(className, 0);
    if (c)
        for (i = 0; i < c->nmethods; i++) {
            ApakJMethod *m = c->methods[i];
            if (m && !m->phantom && m->name && strcmp(m->name, name) == 0) {
                if (k == index) {
                    sig = m->sig;
                    break;
                }
                k++;
            }
        }
    unlock();
    return sig;
}

int apak_jniCallMethod(void *env, ApakJObject *self, const char *name, const char *sig, const ApakJValue *args,
                       ApakJValue *ret) {
    ApakJValue local, conv[APAK_JNI_MAXARGS];
    ApakJMethod *m;
    if (!ret) ret = &local;
    memset(ret, 0, sizeof *ret);
    if (!self || self->magic != OBJ_MAGIC || !name || !sig) return -1;
    m = lookupMethod(self->cls, name, sig, 0);
    if (!m) return -1;
    argsFromA(m, args, conv);
    invoke(E(env ? env : g_mainEnv), CALL_VIRTUAL, self, NULL, m, conv, ret);
    if (m->ret == 'L' && ret->l) {
        /* invoke() made it a local of env; the caller treats it as borrowed */
    }
    return 0;
}

/* Call a static method of a named class (Method.invoke(null, ...)). */
int apak_jniCallStaticMethod(void *env, const char *className, const char *name, const char *sig,
                             const ApakJValue *args, ApakJValue *ret) {
    ApakJValue local, conv[APAK_JNI_MAXARGS];
    ApakJClass *c;
    ApakJMethod *m;
    if (!ret) ret = &local;
    memset(ret, 0, sizeof *ret);
    if (!className || !name || !sig) return -1;
    lock();
    c = findClassLocked(className, 1);
    m = c ? lookupMethod(c, name, sig, 1) : NULL;
    unlock();
    if (!m) return -1;
    argsFromA(m, args, conv);
    invoke(E(env ? env : g_mainEnv), CALL_STATIC, NULL, c, m, conv, ret);
    return 0;
}

const char *apak_jniObjectClassName(ApakJObject *o) {
    if (!o || o->magic != OBJ_MAGIC || o->kind != K_INSTANCE || !o->cls) return "?";
    return o->cls->name ? o->cls->name : "?";
}
int apak_jniObjectIsApkOrPhantom(ApakJObject *o) {
    if (!o || o->magic != OBJ_MAGIC || o->kind != K_INSTANCE || !o->cls) return 0;
    return o->cls->fromApk || o->cls->phantom;
}

int apak_jniIsInstance(ApakJObject *o, const char *className) {
    ApakJClass *c;
    int r;
    if (!o || o->magic != OBJ_MAGIC) return 0;
    lock();
    c = findClassLocked(className, 0);
    r = c && isSubclassLocked(o->cls, c);
    unlock();
    return r;
}

int apak_jniIsSubclass(ApakJClass *sub, ApakJClass *sup) {
    int r;
    if (!sub || !sup) return 0;
    lock();
    r = isSubclassLocked(sub, sup);
    unlock();
    return r;
}

/* The class object behind a ClassLoader/Class.forName request. */
ApakJClass *apak_jniLoadClass(const char *dottedOrSlashed);
ApakJClass *apak_jniLoadClass(const char *name) { return apak_jniFindClass(name); }

/* A DEX the app carried inside its own library (Slint's Java helper is a
 * ByteBuffer of bytecode handed to InMemoryDexClassLoader at startup). The
 * APK's own classes*.dex are bound to the interpreter (dexvm.c); a DEX loaded
 * at run time is not, so the class is a phantom: it exists, it has a name and
 * a superclass, and its members answer defaults. */
ApakJClass *apak_jniLoadDexClass(const char *rawName) {
    ApakJClass *c;
    char name[512], key[600];
    if (!rawName || !*rawName) return NULL;
    normalizeName(rawName, name, sizeof name); /* ".Name" and "a.b" are one class */
    if (!name[0]) return NULL;
    lock();
    c = findClassLocked(name, 1);
    if (!c) {
        c = newClassLocked(name, "java/lang/Object");
        if (c) {
            c->phantom = 1;
            c->fromApk = 1;
            reportAdd(&g_apkClasses, &g_nApkClasses, name);
            snprintf(key, sizeof key, "dex %s", name);
            apak_jniLogOnce(key, "class %s comes from a DEX the app loaded itself — its Java code is not "
                                 "executed here; its members answer with defaults", name);
        }
    }
    unlock();
    return c;
}

int apak_jniHasNative(const char *className, const char *name, const char *sig) {
    ApakJClass *c;
    void *fn;
    lock();
    c = findClassLocked(className, 1);
    fn = c ? findNativeLocked(c, name, sig, NULL) : NULL;
    unlock();
    return fn != NULL;
}

void *apak_jniDirectBuffer(ApakJObject *o, int32_t *cap) {
    if (cap) *cap = -1;
    if (!o || o->kind != K_DBUF) return NULL;
    if (cap) *cap = (int32_t)o->u.d.cap;
    return o->u.d.addr;
}

const char *apak_jniNativeSig(const char *className, const char *name) {
    ApakJClass *c;
    const char *sig = "";
    size_t i;
    lock();
    c = findClassLocked(className, 1);
    for (i = 0; c && i < c->nnatives; i++)
        if (strcmp(c->natives[i].name, name) == 0) {
            sig = c->natives[i].sig;
            break;
        }
    unlock();
    return sig;
}

int apak_jniCallNative(void *env, ApakJObject *self, const char *className, const char *name, const char *sig,
                       const ApakJValue *args, ApakJValue *ret) {
    ApakJEnv *e = E(env ? env : g_mainEnv);
    ApakJClass *c, *owner = NULL;
    void *fn;
    char types[APAK_JNI_MAXARGS], rt;
    int nargs, rc;
    ApakJValue local;
    if (!ret) ret = &local;
    memset(ret, 0, sizeof *ret);
    if (parseSig(sig, types, &nargs, &rt) != 0) return -1;
    lock();
    c = className ? findClassLocked(className, 1) : self ? self->cls : NULL;
    fn = c ? findNativeLocked(c, name, sig, &owner) : NULL;
    unlock();
    if (!fn) {
        char key[640];
        const char *registered = c ? apak_jniNativeSig(c->name, name) : "";
        snprintf(key, sizeof key, "no-native %s.%s%s", className ? className : "?", name, sig);
        if (registered[0])
            apak_jniLogOnce(key, "native %s.%s is registered as %s, the runtime expected %s — not called",
                            className ? className : "?", name, registered, sig);
        else
            apak_jniLogOnce(key, "the game has no native %s.%s%s (neither registered nor exported) — skipped",
                            className ? className : "?", name, sig);
        return -1;
    }
    fprintf(stderr, JNI_TAG "-> native %s.%s%s\n", owner ? owner->name : className ? className : "?", name, sig);
    pushFrame(e);
    rc = ffiCall(fn, e, self ? (void *)self : (void *)c, types, nargs, args, rt, ret);
    lock();
    if (rt == 'L' && ret->l) retainLocked((ApakJObject *)ret->l);
    popFrameLocked(e);
    unlock();
    if (rc != 0) {
        apak_jniLogOnce(name, "native %s%s has more register arguments than AndroidRT passes — not called", name, sig);
        return -1;
    }
    return 0;
}

/* ── the bytecode VM's declarations (dexvm.c) ───────────────────────── */

static int bootClassName(const char *n) {
    if (!n) return 0;
    if (strncmp(n, "java/", 5) == 0) return 1;
    if (strncmp(n, "android/", 8) == 0 && strncmp(n, "android/support/", 16) != 0 && strncmp(n, "android/arch/", 13) != 0)
        return 1;
    return 0;
}
void *apak_jniVmDeclareClass(const char *name, const char *superName) {
    ApakJClass *c;
    if (!name || !*name) return NULL;
    lock();
    c = findClassLocked(name, 0);
    if (!c) {
        c = newClassLocked(name, superName && *superName ? superName : "java/lang/Object");
        if (c) c->fromApk = 1;
    } else {
        int boot = !c->phantom && !c->fromApk && bootClassName(name);
        if (boot) c->bootOwned = 1;
        c->phantom = 0;
        c->fromApk = 1;
        if (!boot && superName && *superName && (!c->superName || strcmp(c->superName, superName) != 0)) {
            free(c->superName);
            c->superName = strdup(superName);
            c->superResolved = 0;
            c->super = NULL;
            c->linked = 0;
        }
    }
    unlock();
    return c;
}
int apak_jniVmClassIsBoot(void *clsObj) {
    ApakJClass *c = cls(clsObj);
    return c && c->bootOwned;
}

/* Attach the interfaces a class declares. The DEX bind reads them from the
 * class_def for every APK class (loadIfacesLocked); this is how a caller that
 * has its own class model — a test, or a runtime defining a library class —
 * states the same thing, so instanceof, check-cast and IsAssignableFrom answer
 * Java's way for it. Returns how many were added. */
/* The real signature of a method a Class declares or inherits under this name
 * and this parameter list. Reflection hands back a Method whose return type the
 * caller never named (Object[];Object; in Java's own getMethod shape), and
 * invoke() has to call the method's own signature. 1 when one was found. */
int apak_jniMethodSig(ApakJObject *classObj, const char *name, const char *params, char *out, size_t cap) {
    ApakJClass *c = cls(classObj);
    size_t plen = params ? strlen(params) : 0;
    int depth = 0;
    if (!c || !name || !out || !cap || !plen) return 0;
    lock();
    while (c && depth++ < 64) {
        size_t i;
        for (i = 0; i < c->nmethods; i++) {
            ApakJMethod *m = c->methods[i];
            if (m && !m->phantom && strcmp(m->name, name) == 0 && strncmp(m->sig, params, plen) == 0) {
                snprintf(out, cap, "%s", m->sig);
                unlock();
                return 1;
            }
        }
        c = superOfLocked(c);
    }
    unlock();
    return 0;
}

int apak_jniDeclareIfaces(void *clsObj, const char *const *names, int n) {
    ApakJClass *k = cls(clsObj);
    int i, added = 0;
    if (!k) return -1;
    lock();
    for (i = 0; i < n; i++) {
        int j, have = 0;
        if (!names || !names[i] || !*names[i]) continue;
        for (j = 0; j < k->nifaces; j++)
            if (strcmp(k->ifaces[j], names[i]) == 0) { have = 1; break; }
        if (have) continue;
        ifacesAddLocked(k, names[i]);
        /* The interface itself has to be a class of the table, or a cast to it
         * cannot resolve a target and answers false: an interface is a
         * class_def in the DEX (so the bind registers it); one stated here is
         * registered the same way, extending java/lang/Object. */
        if (!registeredLocked(names[i])) {
            ApakJClass *ic = newClassLocked(names[i], "java/lang/Object");
            if (ic) {
                ic->phantom = 1;
                ic->ifacesLoaded = 1;
            }
        }
        added++;
    }
    unlock();
    return added;
}

/* A few AndroidX classes are part of the APK's own DEX but their layout and
 * list plumbing is what the runtime implements in C: RecyclerView's adapter
 * and layout manager belong to this shim, the rest of the class stays the
 * app's own Java. */
static int keepShimImpl(const char *cls, const char *name) {
    if (!cls || !name) return 0;
    if (strncmp(cls, "com/eclipsesource/v8/", 21) == 0) return 1;
    if (strcmp(cls, "androidx/recyclerview/widget/RecyclerView") == 0)
        return strcmp(name, "setAdapter") == 0 || strcmp(name, "getAdapter") == 0 ||
               strcmp(name, "setLayoutManager") == 0 || strcmp(name, "getLayoutManager") == 0 ||
               strcmp(name, "swapAdapter") == 0 || strcmp(name, "setHasFixedSize") == 0 ||
               strcmp(name, "getChildViewHolder") == 0;
    return 0;
}
int apak_jniVmDeclareMethod(void *clsObj, const char *name, const char *sig, int isStatic, int accessFlags,
                            ApakJImpl impl, void *vmData) {
    ApakJClass *k = cls(clsObj);
    ApakJMethod *m = NULL;
    size_t i;
    if (!k || !name || !sig) return -1;
    lock();
    for (i = 0; i < k->nmethods; i++) {
        ApakJMethod *x = k->methods[i];
        if (x->isStatic == (isStatic ? 1 : 0) && strcmp(x->name, name) == 0 && strcmp(x->sig, sig) == 0) {
            m = x;
            break;
        }
    }
    {
        int existed = m != NULL;
        if (!m) m = newMethodLocked(k, name, sig, isStatic ? 1 : 0, impl, 0);
        if (!m) {
            unlock();
            return -1;
        }
        m->phantom = 0;
        m->access = accessFlags;
        if (existed && m->impl && impl && keepShimImpl(k->name, name)) {
            unlock();
            return 0;
        }
        m->impl = impl;
        m->vmData = vmData;
    }
    unlock();
    return 0;
}

int apak_jniVmDeclareField(void *clsObj, const char *name, const char *sig, int isStatic, int accessFlags) {
    ApakJClass *k = cls(clsObj);
    ApakJField *f = NULL;
    size_t i;
    (void)accessFlags;
    if (!k || !name || !sig) return -1;
    lock();
    for (i = 0; i < k->nfields; i++) {
        ApakJField *x = k->fields[i];
        if (x->isStatic == (isStatic ? 1 : 0) && strcmp(x->name, name) == 0 && strcmp(x->sig, sig) == 0) {
            f = x;
            break;
        }
    }
    if (!f) f = newFieldLocked(k, name, sig, isStatic ? 1 : 0, 0);
    if (!f) {
        unlock();
        return -1;
    }
    f->phantom = 0;
    /* Declared before anything is instantiated, so a recomputed layout has no
     * object to invalidate. */
    k->linked = 0;
    unlock();
    return 0;
}

void *apak_jniVmData(const ApakJMethod *method) {
    return method && method->magic == METH_MAGIC ? method->vmData : NULL;
}

const char *apak_jniVmMethodName(const ApakJMethod *method) {
    return method && method->magic == METH_MAGIC && method->name ? method->name : "";
}
const char *apak_jniVmMethodSig(const ApakJMethod *method) {
    return method && method->magic == METH_MAGIC && method->sig ? method->sig : "";
}
char apak_jniVmMethodRet(const ApakJMethod *method) {
    return method && method->magic == METH_MAGIC ? method->ret : 'V';
}
int apak_jniVmMethodNargs(const ApakJMethod *method) {
    return method && method->magic == METH_MAGIC ? method->nargs : 0;
}
char apak_jniVmMethodArg(const ApakJMethod *method, int index) {
    if (!method || method->magic != METH_MAGIC || index < 0 || index >= method->nargs) return 'L';
    return method->args[index];
}

int apak_jniVmCallStatic(void *env, void *clsObj, const char *name, const char *sig, const ApakJValue *args,
                         ApakJValue *ret) {
    ApakJValue local;
    ApakJClass *k = cls(clsObj);
    ApakJMethod *m;
    if (!ret) ret = &local;
    memset(ret, 0, sizeof *ret);
    if (!k || !name || !sig) return -1;
    m = lookupMethod(k, name, sig, 1);
    if (!m) return -1;
    invoke(E(env ? env : g_mainEnv), CALL_STATIC, NULL, k, m, args, ret);
    return 0;
}
/* clone(): the copy keeps the component class, so a cast back to the
 * original array type succeeds (Enum.values() is $VALUES.clone() and
 * androidx casts the result to its own enum array). */
ApakJObject *apak_jniArrayClone(ApakJObject *array) {
    ApakJObject *copy = NULL;
    const char *n;
    char comp[512];
    int32_t len;
    char elem;
    size_t w;
    if (!array || array->magic != OBJ_MAGIC || array->kind != K_ARRAY) return NULL;
    len = array->u.a.len;
    elem = array->u.a.elem;
    if (elem == 'L' || elem == '[') {
        n = (array->cls && array->cls->name) ? array->cls->name : "[Ljava/lang/Object;";
        if (n[0] == '[' && n[1] == 'L' && strlen(n) > 3) {
            snprintf(comp, sizeof comp, "%.*s", (int)(strlen(n) - 3), n + 2);
            copy = newArrayLocked('L', len, comp);
        } else if (n[0] == '[') {
            copy = newArrayLocked('L', len, n + 1);
        } else {
            copy = newArrayLocked('L', len, n);
        }
        w = sizeof(void *);
    } else {
        copy = newArrayLocked(elem, len, NULL);
        w = elemSize(elem);
    }
    if (copy && copy->u.a.data && array->u.a.data && len > 0)
        memcpy(copy->u.a.data, array->u.a.data, (size_t)len * w);
    return copy;
}
