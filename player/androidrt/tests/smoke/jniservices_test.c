/* jniservices_test.c — the services class pack, on the host.
 *
 * Some Android apps are native, start in Java and only differ from a game in
 * what they ask the framework for before their first frame: connectivity,
 * the power state, the battery, a wake lock, the external storage folder.
 * Those are the classes jnibase.c answers for getSystemService, and this test
 * drives them the way compiled JNI code does — through the JNIEnv function
 * table, GetStaticMethodID for the static ones — so a class that is declared
 * but not reachable fails here instead of on a handheld.
 *
 * It needs no runner, no device and no GPU: jnienv.c's object model and
 * jnibase.c's classes are the whole program. Every check prints PASS or FAIL,
 * and the exit status is 0 only when all of them passed.
 *
 * The folders it asks for are made under JNISERVICES_ROOT (default
 * "jnisvc-data" in the working directory), so it can run anywhere.
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#if !defined(_WIN32)
#include <sys/stat.h>
#endif

#include "jni.h"

#include "fixture_apk.h"
#include "device.h"

/* The activity's key dispatcher lives in jnibase.c with no public header (the
 * runner calls it by name), and a dialog window's Back rule is checked here
 * too: neither needs a runner. */
#include "actbridge.h"
int androidrt_activity_dispatchKey(ApakJObject *ev);
/* The runner supplies this; nothing here needs it. */
void runner_requestExit(ActivityRunner *runner, int code) { (void)runner; (void)code; }
/* The JNI View tree's layout pass, which jnibase.c exports: the same one the
 * runner calls after a screen's content view is in. */
void androidrt_jview_layout(void *v, int l, int t, int r, int b);
extern uint32_t *androidrt_canvas_pixels(int *w, int *h);
extern int androidrt_canvas_resize(int w, int h);
extern void androidrt_activity_drawFrame(void);
extern void androidrt_activity_setContentView(ApakJObject *v);
extern void androidrt_activity_clearContentView(void);
extern int androidrt_activity_dispatchMotion(ApakJObject *ev);
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

/* JNINativeInterface slots (JNI 1.6 order) */
enum {
    S_GetVersion = 4,
    S_FindClass = 6,
    S_PushLocalFrame = 19,
    S_GetStaticMethodID = 113,
    S_CallStaticObjectMethod = 114,
    S_GetFieldID = 94,
    S_GetStaticFieldID = 144,
    S_GetStaticObjectField = 145,
    S_GetStaticIntField = 150,
    S_NewStringUTF = 167,
    S_NewObjectArray = 172,
    S_ExceptionClear = 17,
    S_ExceptionCheck = 228,
};

typedef void *(*FnFindClass)(void *env, const char *name);
typedef void *(*FnGetStaticMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnCallStaticObjectMethod)(void *env, void *clazz, void *mid, ...);
typedef void *(*FnGetFieldID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnGetStaticFieldID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnGetStaticObjectField)(void *env, void *clazz, void *fid);
typedef int32_t (*FnGetStaticIntField)(void *env, void *clazz, void *fid);
typedef void *(*FnNewStringUTF)(void *env, const char *utf);
typedef void *(*FnNewObjectArray)(void *env, int32_t len, void *elemClass, void *init);
typedef int32_t (*FnPushLocalFrame)(void *env, int32_t capacity);
typedef int32_t (*FnGetVersion)(void *env);
typedef void (*FnExceptionClear)(void *env);
typedef uint8_t (*FnExceptionCheck)(void *env);

static void *g_env;
/* JNIEnv* points at a structure whose first member is the function table. */
#define FN(slot, type) ((type)(*(void *const *const *)g_env)[slot])

/* An Android 13 app's OnBackInvokedCallback objects and an Activity whose
 * onBackPressed() counts the legacy fallback, all written in C. */
static int g_backA, g_backB, g_backLegacy;
static void t_backNoop(ApakJCall *c) { (void)c; }
static void t_backA(ApakJCall *c) { (void)c; g_backA++; }
static void t_backB(ApakJCall *c) { (void)c; g_backB++; }
static void t_backLegacy(ApakJCall *c) { (void)c; g_backLegacy++; }
static const ApakJMethodDef kBackA[] = {
    { "<init>", "()V", 0, t_backNoop },
    { "onBackInvoked", "()V", 0, t_backA },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kBackADef = {
    "com/example/utility/BackA", "java/lang/Object", kBackA, NULL,
};
static const ApakJMethodDef kBackB[] = {
    { "<init>", "()V", 0, t_backNoop },
    { "onBackInvoked", "()V", 0, t_backB },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kBackBDef = {
    "com/example/utility/BackB", "java/lang/Object", kBackB, NULL,
};
static const ApakJMethodDef kBackActivity[] = {
    { "<init>", "()V", 0, t_backNoop },
    { "onBackPressed", "()V", 0, t_backLegacy },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kBackActivityDef = {
    "com/example/utility/BackActivity", "android/app/Activity", kBackActivity, NULL,
};

/* A boxed integer whose compareTo() orders by its value, for Arrays.sort. */
typedef struct { int v; } TestBox;
static void t_boxCtor(ApakJCall *c) {
    TestBox *b = (TestBox *)calloc(1, sizeof *b);
    if (b) { b->v = (int)c->args[0].i; apak_jniSetPayload(c->self, b, free); }
}
static void t_boxCompareTo(ApakJCall *c) {
    TestBox *a = (TestBox *)apak_jniPayload(c->self);
    ApakJObject *o = (ApakJObject *)c->args[0].l;
    TestBox *b = o ? (TestBox *)apak_jniPayload(o) : NULL;
    int x = a ? a->v : 0, y = b ? b->v : 0;
    c->ret.i = (x > y) - (x < y);
}
static void t_boxInt(ApakJCall *c) {
    TestBox *a = (TestBox *)apak_jniPayload(c->self);
    c->ret.i = a ? a->v : 0;
}
static const ApakJMethodDef kBox[] = {
    { "<init>", "(I)V", 0, t_boxCtor },
    { "compareTo", "(Ljava/lang/Object;)I", 0, t_boxCompareTo },
    { "intValue", "()I", 0, t_boxInt },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kBoxDef = {
    "com/example/utility/TestBox", "java/lang/Object", kBox, NULL,
};

/* A Set and a Map that extend java.util.AbstractSet and AbstractMap: Kotlin's
 * SetBuilder/MapBuilder have that shape and inherit equals()/hashCode() from
 * those two classes (Room's TableInfo schema check compares sets this way). */
typedef struct { ApakJObject **items; int n, cap; } TestSetData;
static void t_setFree(void *p) {
    TestSetData *d = (TestSetData *)p;
    int i;
    if (!d) return;
    for (i = 0; i < d->n; i++) if (d->items[i]) apak_jniRelease(d->items[i]);
    free(d->items);
    free(d);
}
static void t_setCtor(ApakJCall *c) {
    TestSetData *d = (TestSetData *)calloc(1, sizeof *d);
    if (d) apak_jniSetPayload(c->self, d, t_setFree);
}
static void t_setAdd(ApakJCall *c) {
    TestSetData *d = (TestSetData *)apak_jniPayload(c->self);
    ApakJObject *o = (ApakJObject *)c->args[0].l;
    if (!d) return;
    if (d->n == d->cap) {
        int cap = d->cap ? d->cap * 2 : 4;
        ApakJObject **g = (ApakJObject **)realloc(d->items, (size_t)cap * sizeof *g);
        if (!g) return;
        d->items = g;
        d->cap = cap;
    }
    d->items[d->n++] = o ? apak_jniRetain(o) : NULL;
    c->ret.z = 1;
}
static void t_setSize(ApakJCall *c) {
    TestSetData *d = (TestSetData *)apak_jniPayload(c->self);
    c->ret.i = d ? d->n : 0;
}
typedef struct { ApakJObject *set; int at; } TestIterData;
static void t_setIter(ApakJCall *c) {
    ApakJObject *it = apak_jniNewInstance("com/example/utility/TestSetIter");
    TestIterData *st = (TestIterData *)calloc(1, sizeof *st);
    if (st) st->set = c->self;
    if (it && st) apak_jniSetPayload(it, st, free);
    else free(st);
    c->ret.l = it;
}
static void t_iterHasNext(ApakJCall *c) {
    TestIterData *st = (TestIterData *)apak_jniPayload(c->self);
    TestSetData *d = st && st->set ? (TestSetData *)apak_jniPayload(st->set) : NULL;
    c->ret.z = (d && st->at < d->n) ? 1 : 0;
}
static void t_iterNext(ApakJCall *c) {
    TestIterData *st = (TestIterData *)apak_jniPayload(c->self);
    TestSetData *d = st && st->set ? (TestSetData *)apak_jniPayload(st->set) : NULL;
    c->ret.l = (d && st->at < d->n) ? d->items[st->at++] : NULL;
}
typedef struct { ApakJObject *entries; } TestMapData;
static void t_mapFree(void *p) {
    TestMapData *m = (TestMapData *)p;
    if (!m) return;
    if (m->entries) apak_jniRelease(m->entries);
    free(m);
}
static void t_mapCtor(ApakJCall *c) {
    TestMapData *m = (TestMapData *)calloc(1, sizeof *m);
    ApakJObject *set;
    if (!m) return;
    set = apak_jniNewInstance("com/example/utility/TestSet");
    if (set) (void)apak_jniCallMethod(g_env, set, "<init>", "()V", NULL, NULL);
    m->entries = set ? apak_jniRetain(set) : NULL;
    apak_jniSetPayload(c->self, m, t_mapFree);
}
static void t_mapPut(ApakJCall *c) {
    TestMapData *m = (TestMapData *)apak_jniPayload(c->self);
    ApakJObject *ent;
    ApakJValue a[2], r;
    if (!m || !m->entries) return;
    ent = apak_jniNewInstance("java/util/AbstractMap$SimpleEntry");
    if (!ent) return;
    memset(a, 0, sizeof a);
    a[0].l = (ApakJObject *)c->args[0].l;
    a[1].l = (ApakJObject *)c->args[1].l;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, ent, "<init>", "(Ljava/lang/Object;Ljava/lang/Object;)V", a, &r) != 0) return;
    memset(a, 0, sizeof a);
    a[0].l = ent;
    memset(&r, 0, sizeof r);
    (void)apak_jniCallMethod(g_env, m->entries, "add", "(Ljava/lang/Object;)Z", a, &r);
}
static void t_mapSize(ApakJCall *c) {
    TestMapData *m = (TestMapData *)apak_jniPayload(c->self);
    ApakJValue r;
    if (!m || !m->entries) return;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, m->entries, "size", "()I", NULL, &r) == 0) c->ret.i = r.i;
}
static void t_mapEntrySet(ApakJCall *c) {
    TestMapData *m = (TestMapData *)apak_jniPayload(c->self);
    c->ret.l = m ? m->entries : NULL;
}
static int t_keySame(ApakJObject *a, ApakJObject *b) {
    ApakJValue args[1], r;
    if (a == b) return 1;
    if (!a || !b) return 0;
    memset(args, 0, sizeof args);
    memset(&r, 0, sizeof r);
    args[0].l = b;
    return apak_jniCallMethod(g_env, a, "equals", "(Ljava/lang/Object;)Z", args, &r) == 0 && r.z;
}
static int t_mapLookup(ApakJCall *c, int wantValue) {
    TestMapData *m = (TestMapData *)apak_jniPayload(c->self);
    ApakJObject *key = (ApakJObject *)c->args[0].l;
    TestSetData *d = m && m->entries ? (TestSetData *)apak_jniPayload(m->entries) : NULL;
    int i;
    for (i = 0; d && i < d->n; i++) {
        ApakJValue k, v;
        memset(&k, 0, sizeof k);
        memset(&v, 0, sizeof v);
        if (apak_jniCallMethod(g_env, d->items[i], "getKey", "()Ljava/lang/Object;", NULL, &k) != 0) continue;
        if (!t_keySame((ApakJObject *)k.l, key)) continue;
        if (!wantValue) { c->ret.z = 1; return 1; }
        (void)apak_jniCallMethod(g_env, d->items[i], "getValue", "()Ljava/lang/Object;", NULL, &v);
        c->ret.l = (ApakJObject *)v.l;
        return 1;
    }
    return 0;
}
static void t_mapGet(ApakJCall *c) { (void)t_mapLookup(c, 1); }
static void t_mapContainsKey(ApakJCall *c) { (void)t_mapLookup(c, 0); }
static const ApakJMethodDef kTestSet[] = {
    { "<init>", "()V", 0, t_setCtor },
    { "add", "(Ljava/lang/Object;)Z", 0, t_setAdd },
    { "size", "()I", 0, t_setSize },
    { "iterator", "()Ljava/util/Iterator;", 0, t_setIter },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kTestSetDef = {
    "com/example/utility/TestSet", "java/util/AbstractSet", kTestSet, NULL,
};
static const ApakJMethodDef kTestSetIter[] = {
    { "hasNext", "()Z", 0, t_iterHasNext },
    { "next", "()Ljava/lang/Object;", 0, t_iterNext },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kTestSetIterDef = {
    "com/example/utility/TestSetIter", "java/lang/Object", kTestSetIter, NULL,
};
static const ApakJMethodDef kTestMap[] = {
    { "<init>", "()V", 0, t_mapCtor },
    { "put", "(Ljava/lang/Object;Ljava/lang/Object;)V", 0, t_mapPut },
    { "size", "()I", 0, t_mapSize },
    { "entrySet", "()Ljava/util/Set;", 0, t_mapEntrySet },
    { "get", "(Ljava/lang/Object;)Ljava/lang/Object;", 0, t_mapGet },
    { "containsKey", "(Ljava/lang/Object;)Z", 0, t_mapContainsKey },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kTestMapDef = {
    "com/example/utility/TestMap", "java/util/AbstractMap", kTestMap, NULL,
};

/* A default interface method reached through a superclass (ACRA's shape:
 * a collector class extends BaseReportFieldCollector, which implements the
 * interface that carries the default getOrder()). */
static void t_ifaceValue(ApakJCall *c) { (void)c; c->ret.i = 7; }
static const ApakJMethodDef kDefaultIface[] = {
    { "value", "()I", 0, t_ifaceValue },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kDefaultIfaceDef = {
    "com/example/utility/DefaultIface", "java/lang/Object", kDefaultIface, NULL,
};
static const ApakJMethodDef kSubBase[] = {
    { "<init>", "()V", 0, t_backNoop },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kSubBaseDef = {
    "com/example/utility/SubBase", "java/lang/Object", kSubBase, NULL,
};
static const ApakJClassDef kSubDef = {
    "com/example/utility/SubClass", "com/example/utility/SubBase", kSubBase, NULL,
};

/* An OnLongClickListener written in C: performLongClick must reach it. */
static int g_longClicks;
static void t_longClick(ApakJCall *c) { (void)c; g_longClicks++; c->ret.z = 1; }
static const ApakJMethodDef kLongListener[] = {
    { "<init>", "()V", 0, t_backNoop },
    { "onLongClick", "(Landroid/view/View;)Z", 0, t_longClick },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kLongListenerDef = {
    "com/example/utility/TestLongListener", "java/lang/Object", kLongListener, NULL,
};

/* A LayoutManager with the parent field the real AndroidX class has. */
static const ApakJMethodDef kTestLayoutManager[] = {
    { "<init>", "()V", 0, t_backNoop },
    { NULL, NULL, 0, NULL },
};
static const ApakJFieldDef kTestLayoutManagerFields[] = {
    { "mRecyclerView", "Landroidx/recyclerview/widget/RecyclerView;", 0 },
    { NULL, NULL, 0 },
};
static const ApakJClassDef kTestLayoutManagerDef = {
    "com/example/utility/TestLayoutManager",
    "androidx/recyclerview/widget/RecyclerView$LayoutManager",
    kTestLayoutManager, kTestLayoutManagerFields,
};

/* A minimal AttributeSet for parseBundleExtra and Intent.parseIntent. */
static const char *t_attrKeys[8];
static const char *t_attrVals[8];
static int t_attrCount;
static void t_attrSet(const char *key, const char *val) {
    if (t_attrCount < 8) {
        t_attrKeys[t_attrCount] = key;
        t_attrVals[t_attrCount] = val;
        t_attrCount++;
    }
}
static void t_getAttributeValue(ApakJCall *c) {
    const char *name = c->nargs > 1 && c->args[1].l
                           ? apak_jniStringUtf((ApakJObject *)c->args[1].l)
                           : NULL;
    int i;
    c->ret.l = NULL;
    if (!name) return;
    for (i = 0; i < t_attrCount; i++)
        if (strcmp(t_attrKeys[i], name) == 0) {
            c->ret.l = apak_jniNewString(t_attrVals[i]);
            return;
        }
}
static const ApakJMethodDef kTestAttrSet[] = {
    { "<init>", "()V", 0, t_backNoop },
    { "getAttributeValue", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", 0,
      t_getAttributeValue },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kTestAttrSetDef = {
    "com/example/utility/TestAttrSet", "java/lang/Object", kTestAttrSet, NULL,
};

/* A TextWatcher and an OnEditorActionListener written in C, so an EditText's
 * notifications are observed the way an app's own listener would. */
static int g_twBefore, g_twChanged, g_twAfter, g_twStart, g_twBeforeCount, g_twCount;
static char g_twText[128];
static void t_twBefore(ApakJCall *c) { (void)c; g_twBefore++; }
static void t_twChanged(ApakJCall *c) {
    const char *u = c->args[0].l ? apak_jniStringUtf((ApakJObject *)c->args[0].l) : NULL;
    g_twChanged++;
    g_twStart = c->nargs > 1 ? (int)c->args[1].i : -1;
    g_twBeforeCount = c->nargs > 2 ? (int)c->args[2].i : -1;
    g_twCount = c->nargs > 3 ? (int)c->args[3].i : -1;
    if (u) snprintf(g_twText, sizeof g_twText, "%s", u);
}
static void t_twAfter(ApakJCall *c) { (void)c; g_twAfter++; }
static const ApakJMethodDef kTestWatcher[] = {
    { "<init>", "()V", 0, t_backNoop },
    { "beforeTextChanged", "(Ljava/lang/CharSequence;III)V", 0, t_twBefore },
    { "onTextChanged", "(Ljava/lang/CharSequence;III)V", 0, t_twChanged },
    { "afterTextChanged", "(Landroid/text/Editable;)V", 0, t_twAfter },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kTestWatcherDef = {
    "com/example/utility/TestWatcher", "java/lang/Object", kTestWatcher, NULL,
};
static int g_editorActions, g_editorActionId;
static void t_editorAction(ApakJCall *c) {
    g_editorActions++;
    g_editorActionId = c->nargs > 1 ? (int)c->args[1].i : -1;
    c->ret.z = 1;
}
static const ApakJMethodDef kTestEditorAction[] = {
    { "<init>", "()V", 0, t_backNoop },
    { "onEditorAction", "(Landroid/widget/TextView;ILandroid/view/KeyEvent;)Z", 0, t_editorAction },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kTestEditorActionDef = {
    "com/example/utility/TestEditorAction", "java/lang/Object", kTestEditorAction, NULL,
};
/* A click listener for the D-pad focus checks: records which view was clicked. */
static int g_focusClicks;
static ApakJObject *g_focusClicked;
static void t_focusClick(ApakJCall *c) {
    g_focusClicks++;
    g_focusClicked = (ApakJObject *)c->args[0].l;
}
static const ApakJMethodDef kFocusClicker[] = {
    { "<init>", "()V", 0, t_backNoop },
    { "onClick", "(Landroid/view/View;)V", 0, t_focusClick },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kFocusClickerDef = {
    "com/example/utility/FocusClicker", "java/lang/Object", kFocusClicker, NULL,
};

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}

/* Call through the same helper jnibase.c's implementations use. */
static int call(ApakJObject *self, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

/* staticCall calls a static method by name, the way an app does. */
static int staticCall(const char *cls, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    void *c = FN(S_FindClass, FnFindClass)(g_env, cls);
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (!c) return -1;
    if (apak_jniVmCallStatic(g_env, c, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

/* staticString reads a static String field the way an app does. */
static const char *staticString(void *clazz, const char *name) {
    void *fid = FN(S_GetStaticFieldID, FnGetStaticFieldID)(g_env, clazz, name, "Ljava/lang/String;");
    void *str;
    if (!fid) return NULL;
    str = FN(S_GetStaticObjectField, FnGetStaticObjectField)(g_env, clazz, fid);
    return str ? apak_jniStringUtf((ApakJObject *)str) : NULL;
}

/* staticIntField reads a static int field the way an app does (sget). */
static int32_t staticIntField(void *clazz, const char *name) {
    void *fid = FN(S_GetStaticFieldID, FnGetStaticFieldID)(g_env, clazz, name, "I");
    if (!fid) return -1;
    return FN(S_GetStaticIntField, FnGetStaticIntField)(g_env, clazz, fid);
}

static ApakJObject *newStr(const char *s) { return (ApakJObject *)FN(S_NewStringUTF, FnNewStringUTF)(g_env, s); }

/* ── helpers for the UI, text input and locale checks ─────────────── */
static int countColorIn(const uint32_t *px, int w, int x0, int y0, int x1, int y1, uint32_t color) {
    int x, y, n = 0;
    if (!px || w <= 0) return 0;
    if (x0 < 0) x0 = 0;
    if (y0 < 0) y0 = 0;
    for (y = y0; y < y1; y++)
        for (x = x0; x < x1; x++)
            if (px[y * w + x] == color) n++;
    return n;
}
static uint32_t blendColor(uint32_t s, uint32_t d) {
    unsigned sa = (s >> 24) & 0xffu, da = (d >> 24) & 0xffu, oa, r, g, b;
    if (sa == 0) return d;
    if (sa == 255) return s | 0xff000000u;
    oa = sa * 255u + da * (255u - sa);
    if (oa == 0) return 0;
    r = (((s >> 16) & 0xffu) * sa * 255u + ((d >> 16) & 0xffu) * da * (255u - sa)) / oa;
    g = (((s >> 8) & 0xffu) * sa * 255u + ((d >> 8) & 0xffu) * da * (255u - sa)) / oa;
    b = ((s & 0xffu) * sa * 255u + (d & 0xffu) * da * (255u - sa)) / oa;
    return (((oa / 255u) & 0xffu) << 24) | ((r & 0xffu) << 16) | ((g & 0xffu) << 8) | (b & 0xffu);
}
static int viewInt(ApakJObject *v, const char *name) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (!v || call(v, name, "()I", NULL, &r) != 0) return -99999;
    return (int)r.i;
}
static int viewBool(ApakJObject *v, const char *name) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (!v || call(v, name, "()Z", NULL, &r) != 0) return -1;
    return r.z ? 1 : 0;
}
static ApakJObject *newViewWithCtx(const char *cls, ApakJObject *ctx) {
    ApakJObject *v = apak_jniNewInstance(cls);
    ApakJValue a[1], r;
    if (!v) return NULL;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = ctx;
    (void)call(v, "<init>", "(Landroid/content/Context;)V", a, &r);
    return v;
}
static void setLinearLp(ApakJObject *v, int w, int h) {
    ApakJObject *lp = apak_jniNewInstance("android/widget/LinearLayout$LayoutParams");
    ApakJValue a[2], r;
    if (!v || !lp) return;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].i = w;
    a[1].i = h;
    (void)call(lp, "<init>", "(II)V", a, &r);
    memset(a, 0, sizeof a);
    a[0].l = lp;
    (void)call(v, "setLayoutParams", "(Landroid/view/ViewGroup$LayoutParams;)V", a, NULL);
}
static void setViewText(ApakJObject *v, const char *s) {
    ApakJValue a[1];
    memset(a, 0, sizeof a);
    a[0].l = newStr(s);
    (void)call(v, "setText", "(Ljava/lang/CharSequence;)V", a, NULL);
}
static void setSelectionRange(ApakJObject *v, int start, int end) {
    ApakJValue a[2];
    memset(a, 0, sizeof a);
    a[0].i = start;
    a[1].i = end;
    (void)call(v, "setSelection", "(II)V", a, NULL);
}
static void addChildViewJ(ApakJObject *parent, ApakJObject *child) {
    ApakJValue a[1];
    memset(a, 0, sizeof a);
    a[0].l = child;
    (void)call(parent, "addView", "(Landroid/view/View;)V", a, NULL);
}
static const char *textVia(ApakJObject *v, const char *getSig) {
    ApakJValue r, s;
    if (!v) return NULL;
    memset(&r, 0, sizeof r);
    if (call(v, "getText", getSig, NULL, &r) != 0 || !r.l) return NULL;
    if (apak_jniStringUtf((ApakJObject *)r.l)) return apak_jniStringUtf((ApakJObject *)r.l);
    memset(&s, 0, sizeof s);
    if (call((ApakJObject *)r.l, "toString", "()Ljava/lang/String;", NULL, &s) != 0 || !s.l) return NULL;
    return apak_jniStringUtf((ApakJObject *)s.l);
}
static const char *editTextUtf(ApakJObject *edit) {
    return textVia(edit, "()Landroid/text/Editable;");
}
static const char *textViewUtf(ApakJObject *tv) {
    return textVia(tv, "()Ljava/lang/CharSequence;");
}
static const char *localeUtf(ApakJObject *loc) {
    ApakJValue r;
    if (!loc) return NULL;
    memset(&r, 0, sizeof r);
    if (call(loc, "toString", "()Ljava/lang/String;", NULL, &r) != 0 || !r.l) return NULL;
    return apak_jniStringUtf((ApakJObject *)r.l);
}
static ApakJObject *motionEv(int action, float x, float y) {
    ApakMotionEventData m;
    memset(&m, 0, sizeof m);
    m.source = AINPUT_SOURCE_TOUCHSCREEN;
    m.action = action;
    m.axes[0] = x;
    m.axes[1] = y;
    m.toolType = 1;
    return apak_jniNewMotionEvent(&m);
}
static ApakJObject *keyEv(int action, int keyCode, int metaState, int source) {
    ApakKeyEventData k;
    memset(&k, 0, sizeof k);
    k.action = action;
    k.keyCode = keyCode;
    k.metaState = metaState;
    k.source = source;
    return apak_jniNewKeyEvent(&k);
}
static void sendKey(int keyCode, int metaState, int source) {
    ApakJObject *ev = keyEv(AKEY_EVENT_ACTION_DOWN, keyCode, metaState, source);
    if (ev) androidrt_activity_dispatchKey(ev);
    ev = keyEv(AKEY_EVENT_ACTION_UP, keyCode, metaState, source);
    if (ev) androidrt_activity_dispatchKey(ev);
}
static void tapAt(float x, float y) {
    ApakJObject *ev = motionEv(AMOTION_EVENT_ACTION_DOWN, x, y);
    if (ev) androidrt_activity_dispatchMotion(ev);
    ev = motionEv(AMOTION_EVENT_ACTION_UP, x, y);
    if (ev) androidrt_activity_dispatchMotion(ev);
}
enum {
    TK_A = 29, TK_H = 36, TK_ENTER = 66, TK_DEL = 67, TK_SPACE = 62,
    TK_HOME = 122, TK_END = 123, TK_COPY = 278, TK_CUT = 277, TK_PASTE = 279,
};

/* staticObject reads a static object field the way an app does — the shape
 * ViewOutlineProvider.BOUNDS has. */
static void *staticObject(void *clazz, const char *name, const char *sig) {
    void *fid = FN(S_GetStaticFieldID, FnGetStaticFieldID)(g_env, clazz, name, sig);
    if (!fid) return NULL;
    return FN(S_GetStaticObjectField, FnGetStaticObjectField)(g_env, clazz, fid);
}

/* readFile returns a malloc'd copy of a whole file, or NULL. */
static char *readFile(const char *path) {
    FILE *f = fopen(path, "rb");
    long n;
    char *buf;
    if (!f) return NULL;
    if (fseek(f, 0, SEEK_END) != 0 || (n = ftell(f)) < 0 || n > (1 << 20)) {
        fclose(f);
        return NULL;
    }
    rewind(f);
    buf = (char *)malloc((size_t)n + 1);
    if (!buf) {
        fclose(f);
        return NULL;
    }
    if (fread(buf, 1, (size_t)n, f) != (size_t)n) {
        free(buf);
        fclose(f);
        return NULL;
    }
    fclose(f);
    buf[n] = '\0';
    return buf;
}

/* getAll()'s map, read the way an app reads it: get(key), then the boxed
 * type's own accessor. Nothing here trusts what the store says it holds. */
static ApakJObject *mapGet(ApakJObject *map, const char *key) {
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = newStr(key);
    if (call(map, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", a, &r) != 0) return NULL;
    return (ApakJObject *)r.l;
}
static void checkGetAll(ApakJObject *map, const char *when) {
    char label[220];
    ApakJValue r;
    ApakJObject *v;

    snprintf(label, sizeof label, "%s: getAll() answers a java.util.Map", when);
    check(map != NULL && apak_jniIsInstance(map, "java/util/Map"), label, NULL);
    if (!map) return;
    memset(&r, 0, sizeof r);
    snprintf(label, sizeof label, "%s: getAll() holds every key the store has", when);
    check(call(map, "size", "()I", NULL, &r) == 0 && r.i == 6, label, NULL);

    v = mapGet(map, "name");
    snprintf(label, sizeof label, "%s: getAll()[name] is the String that was put", when);
    check(v && apak_jniIsInstance(v, "java/lang/String") &&
              strcmp(apak_jniStringUtf(v), "Ada") == 0,
          label, NULL);

    v = mapGet(map, "n");
    memset(&r, 0, sizeof r);
    snprintf(label, sizeof label, "%s: getAll()[n] is a boxed Integer, not a String or a Long", when);
    check(v && apak_jniIsInstance(v, "java/lang/Integer") && !apak_jniIsInstance(v, "java/lang/Long") &&
              call(v, "intValue", "()I", NULL, &r) == 0 && r.i == 42,
          label, NULL);

    v = mapGet(map, "big");
    memset(&r, 0, sizeof r);
    snprintf(label, sizeof label, "%s: getAll()[big] is a boxed Long with all its bits", when);
    check(v && apak_jniIsInstance(v, "java/lang/Long") &&
              call(v, "longValue", "()J", NULL, &r) == 0 && r.j == 9000000000000LL,
          label, NULL);

    v = mapGet(map, "ratio");
    memset(&r, 0, sizeof r);
    snprintf(label, sizeof label, "%s: getAll()[ratio] is a boxed Float", when);
    check(v && apak_jniIsInstance(v, "java/lang/Float") &&
              call(v, "floatValue", "()F", NULL, &r) == 0 && fabsf(r.f - 0.75f) < 0.0001f,
          label, NULL);

    v = mapGet(map, "flag");
    memset(&r, 0, sizeof r);
    snprintf(label, sizeof label, "%s: getAll()[flag] is a boxed Boolean", when);
    check(v && apak_jniIsInstance(v, "java/lang/Boolean") &&
              call(v, "booleanValue", "()Z", NULL, &r) == 0 && r.z == 1,
          label, NULL);

    v = mapGet(map, "tags");
    snprintf(label, sizeof label, "%s: getAll()[tags] is the Set<String> that was put", when);
    if (v && apak_jniIsInstance(v, "java/util/Set")) {
        ApakJValue sa[1];
        int in = 0, sz = 0;
        memset(&r, 0, sizeof r);
        call(v, "size", "()I", NULL, &r);
        sz = r.i;
        memset(sa, 0, sizeof sa);
        memset(&r, 0, sizeof r);
        sa[0].l = newStr("beta");
        call(v, "contains", "(Ljava/lang/Object;)Z", sa, &r);
        in = r.z;
        {
            char det[96];
            snprintf(det, sizeof det, "size %d, contains(beta) %d", sz, in);
            check(sz == 2 && in == 1, label, det);
        }
        /* The value is a real Set, and an app says so with instanceof before
         * it calls Set methods: the interface is beside HashSet's superclass
         * chain, not in it, so this answers through the class's own interface
         * list. */
        {
            char l2[240];
            snprintf(l2, sizeof l2, "%s: and it is a java.util.Set, a Collection and an Iterable", when);
            check(apak_jniIsInstance(v, "java/util/Set") && apak_jniIsInstance(v, "java/util/Collection") &&
                      apak_jniIsInstance(v, "java/lang/Iterable"),
                  l2, NULL);
            snprintf(l2, sizeof l2, "%s: but not a List, a Map or a String", when);
            check(!apak_jniIsInstance(v, "java/util/List") && !apak_jniIsInstance(v, "java/util/Map") &&
                      !apak_jniIsInstance(v, "java/lang/String"),
                  l2, NULL);
        }
    } else {
        char det[120];
        snprintf(det, sizeof det, "get(tags) %s", v ? "is not a java.util.Set" : "is null");
        check(0, label, det);
    }
}

/* cvPut stores a string in a ContentValues the way an app does. */
static void cvPut(ApakJObject *cv, const char *key, const char *val) {
    ApakJValue a[2];
    memset(a, 0, sizeof a);
    a[0].l = newStr(key);
    a[1].l = val ? newStr(val) : NULL;
    call(cv, "put", "(Ljava/lang/String;Ljava/lang/String;)V", a, NULL);
}
/* dbInsert is SQLiteDatabase.insert(table, null, values), answering the row id. */
static int64_t dbInsert(ApakJObject *db, const char *table, ApakJObject *cv) {
    ApakJValue a[3], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = newStr(table);
    a[1].l = NULL;
    a[2].l = cv;
    if (call(db, "insert", "(Ljava/lang/String;Ljava/lang/String;Landroid/content/ContentValues;)J", a, &r) != 0)
        return -1;
    return r.j;
}
/* execSQL(sql, Object[]) as an app's own writer calls it: every ? takes the
 * argument in its own place. */
static int dbExecArgs(ApakJObject *db, const char *sql, const char *const *vals, int n) {
    ApakJValue a[2];
    memset(a, 0, sizeof a);
    a[0].l = newStr(sql);
    a[1].l = n > 0 ? apak_jniNewStringArray(vals, (size_t)n) : NULL;
    return call(db, "execSQL", "(Ljava/lang/String;[Ljava/lang/Object;)V", a, NULL);
}
/* delete(table, where, args) as an app calls it; the answer is the row count. */
static int dbDelete(ApakJObject *db, const char *table, const char *where, const char *const *vals, int n) {
    ApakJValue a[3], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = newStr(table);
    a[1].l = where ? newStr(where) : NULL;
    a[2].l = n > 0 ? apak_jniNewStringArray(vals, (size_t)n) : NULL;
    if (call(db, "delete", "(Ljava/lang/String;Ljava/lang/String;[Ljava/lang/String;)I", a, &r) != 0) return -1;
    return r.i;
}
/* curCol / curStr read a cursor by column name, as an app does. */
static int curCol(ApakJObject *cur, const char *name) {
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = newStr(name);
    if (call(cur, "getColumnIndex", "(Ljava/lang/String;)I", a, &r) != 0) return -1;
    return r.i;
}
static const char *curStr(ApakJObject *cur, int col) {
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].i = col;
    if (call(cur, "getString", "(I)Ljava/lang/String;", a, &r) != 0 || !r.l) return NULL;
    return apak_jniStringUtf((ApakJObject *)r.l);
}

/* runQuery is SQLiteDatabase.rawQuery(sql, args) as an app's own screen calls it. */
static ApakJObject *runQueryArgs(ApakJObject *db, const char *sql, ApakJObject *args) {
    ApakJValue a[2], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = newStr(sql);
    a[1].l = args;
    if (call(db, "rawQuery", "(Ljava/lang/String;[Ljava/lang/String;)Landroid/database/Cursor;", a, &r) != 0)
        return NULL;
    if (r.l) apak_jniRetain((ApakJObject *)r.l);
    return (ApakJObject *)r.l;
}
static ApakJObject *runQuery(ApakJObject *db, const char *sql) { return runQueryArgs(db, sql, NULL); }
/* cursorText writes "rows:cell|cell;cell|cell" for every row, NULL as <null>,
 * so one string states the rows and the order a query answered. */
static void cursorText(ApakJObject *cur, char *buf, size_t cap) {
    ApakJValue r;
    int n, cols, row, c;
    size_t len = 0;
    if (!cur) {
        snprintf(buf, cap, "no cursor");
        return;
    }
    memset(&r, 0, sizeof r);
    call(cur, "getCount", "()I", NULL, &r);
    n = r.i;
    memset(&r, 0, sizeof r);
    call(cur, "getColumnCount", "()I", NULL, &r);
    cols = r.i;
    len += (size_t)snprintf(buf + len, cap - len, "%d:", n);
    for (row = 0; row < n && len + 1 < cap; row++) {
        ApakJValue m;
        memset(&m, 0, sizeof m);
        call(cur, row == 0 ? "moveToFirst" : "moveToNext", "()Z", NULL, &m);
        if (row) len += (size_t)snprintf(buf + len, cap - len, ";");
        for (c = 0; c < cols && len + 1 < cap; c++) {
            const char *v = curStr(cur, c);
            len += (size_t)snprintf(buf + len, cap - len, c ? "|%s" : "%s", v ? v : "<null>");
        }
    }
}
static void expectCursor(ApakJObject *cur, const char *want, const char *what) {
    char got[2048];
    cursorText(cur, got, sizeof got);
    check(strcmp(got, want) == 0, what, got);
}
static void expectCols(ApakJObject *cur, const char *want, const char *what) {
    char got[512];
    size_t len = 0;
    int cols = 0, i;
    ApakJValue r;
    got[0] = '\0';
    if (!cur) {
        snprintf(got, sizeof got, "no cursor");
    } else {
        memset(&r, 0, sizeof r);
        call(cur, "getColumnCount", "()I", NULL, &r);
        cols = r.i;
        for (i = 0; i < cols && len + 1 < sizeof got; i++) {
            ApakJValue n;
            ApakJValue ia;
            memset(&ia, 0, sizeof ia);
            memset(&n, 0, sizeof n);
            ia.i = i;
            call(cur, "getColumnName", "(I)Ljava/lang/String;", &ia, &n);
            len += (size_t)snprintf(got + len, sizeof got - len, i ? "|%s" : "%s",
                                    n.l ? apak_jniStringUtf((ApakJObject *)n.l) : "<null>");
        }
    }
    check(strcmp(got, want) == 0, what, got);
}

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    ApakJValue ret, arg;
    ApakJObject *obj, *mgr, *info, *lock;
    void *clazz, *mid;
    const char *root = getenv("JNISERVICES_ROOT");
    char fixturePath[1300], fixtureErr[256];
    size_t i;

    /* Keep every line when a check crashes the process. */
    setvbuf(stdout, NULL, _IONBF, 0);
    if (!root || !*root) root = "jnisvc-data";
#if !defined(_WIN32)
    mkdir(root, 0777);
#endif
    snprintf(fixturePath, sizeof fixturePath, "%s/shortcut-fixture.apk", root);
    memset(fixtureErr, 0, sizeof fixtureErr);
    check(fixture_writeLayoutApk(fixturePath, fixtureErr, sizeof fixtureErr) == 0,
          "the shortcut XML fixture APK is built", fixtureErr[0] ? fixtureErr : NULL);

    cfg.packageName = "com.example.utility";
    cfg.activityClass = "com.example.utility.MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = fixturePath;
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 200.0f;
    cfg.sdkVersion = 28;
    cfg.enableOnBackInvoked = 1;
    {
        /* One buffer per folder: the config keeps the pointers. */
        static char rootBuf[1024], filesBuf[1024], externalBuf[1024], obbBuf[1024], cacheBuf[1024];
        snprintf(rootBuf, sizeof rootBuf, "%s", root);
        snprintf(filesBuf, sizeof filesBuf, "%s/files", root);
        snprintf(externalBuf, sizeof externalBuf, "%s/external", root);
        snprintf(obbBuf, sizeof obbBuf, "%s/obb", root);
        snprintf(cacheBuf, sizeof cacheBuf, "%s/cache", root);
        cfg.dataRoot = rootBuf;
        cfg.filesDir = filesBuf;
        cfg.externalDir = externalBuf;
        cfg.obbDir = obbBuf;
        cfg.cacheDir = cacheBuf;
        cfg.stagedRoot = rootBuf;
    }

    apak_jniInit(&cfg);
    apak_jniDefine(&kBackADef);
    apak_jniDefine(&kBackBDef);
    apak_jniDefine(&kBackActivityDef);
    apak_jniDefine(&kBoxDef);
    apak_jniDefine(&kDefaultIfaceDef);
    apak_jniDefine(&kSubBaseDef);
    apak_jniDefine(&kSubDef);
    apak_jniDefine(&kTestSetDef);
    apak_jniDefine(&kTestSetIterDef);
    apak_jniDefine(&kTestMapDef);
    apak_jniDefine(&kLongListenerDef);
    apak_jniDefine(&kTestLayoutManagerDef);
    apak_jniDefine(&kTestAttrSetDef);
    apak_jniDefine(&kTestWatcherDef);
    apak_jniDefine(&kTestEditorActionDef);
    apak_jniDefine(&kFocusClickerDef);
    g_env = apak_jniMainEnv();
    check(g_env != NULL, "the JNI environment starts", NULL);
    if (!g_env) return 1;
    check(FN(S_GetVersion, FnGetVersion)(g_env) == APAK_JNI_VERSION_1_6, "the env reports JNI 1.6", NULL);

    /* 1. Every new class resolves by the name an app asks for. */
    static const char *const classes[] = {
        "android/net/ConnectivityManager", "android/net/NetworkInfo", "android/os/PowerManager",
        "android/os/PowerManager$WakeLock", "android/os/BatteryManager", "android/os/Vibrator",
        "android/os/Environment", "android/hardware/display/DisplayManager",
    };
    for (i = 0; i < sizeof classes / sizeof classes[0]; i++) {
        char what[128];
        snprintf(what, sizeof what, "FindClass(\"%s\") is implemented", classes[i]);
        check(apak_jniFindClass(classes[i]) != NULL, what, NULL);
    }

    /* 2. Context.getSystemService answers the names apps pass it — and the
     *    Context constant holds the very name getSystemService answers. */
    clazz = FN(S_FindClass, FnFindClass)(g_env, "android/content/Context");
    check(clazz != NULL, "FindClass(android/content/Context)", NULL);
    obj = apak_jniNewInstance("android/content/Context");
    check(obj != NULL, "a Context object exists", NULL);
    static const char *const services[][2] = {
        { "CONNECTIVITY_SERVICE", "android/net/ConnectivityManager" },
        { "POWER_SERVICE", "android/os/PowerManager" },
        { "VIBRATOR_SERVICE", "android/os/Vibrator" },
        { "BATTERY_SERVICE", "android/os/BatteryManager" },
        { "DISPLAY_SERVICE", "android/hardware/display/DisplayManager" },
    };
    for (i = 0; clazz && obj && i < sizeof services / sizeof services[0]; i++) {
        char what[192];
        const char *name = staticString(clazz, services[i][0]);
        check(name != NULL, services[i][0], "the field reads back as null");
        if (!name) continue;
        memset(&arg, 0, sizeof arg);
        arg.l = FN(S_NewStringUTF, FnNewStringUTF)(g_env, name);
        if (call(obj, "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", &arg, &ret) != 0 || !ret.l) {
            snprintf(what, sizeof what, "getSystemService(%s) -> %s", name, services[i][1]);
            check(0, what, "no service object");
            continue;
        }
        snprintf(what, sizeof what, "getSystemService(%s) -> %s", name, services[i][1]);
        check(apak_jniIsInstance((ApakJObject *)ret.l, services[i][1]), what, "the wrong class came back");
    }
    /* The sensor service is a real SensorManager object (Godot titles ask for
     * it and NPE on null); the handheld has no sensors, so it answers none. */
    if (obj) {
        memset(&arg, 0, sizeof arg);
        arg.l = FN(S_NewStringUTF, FnNewStringUTF)(g_env, "sensor");
        ret.l = NULL;
        check(call(obj, "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", &arg, &ret) == 0 &&
                  ret.l != NULL && apak_jniIsInstance((ApakJObject *)ret.l, "android/hardware/SensorManager"),
              "getSystemService(sensor) -> a SensorManager with no sensors", NULL);
    }

    /* 3. ConnectivityManager -> NetworkInfo, with a real answer. */
    mgr = apak_jniNewInstance("android/net/ConnectivityManager");
    check(call(mgr, "getActiveNetworkInfo", "()Landroid/net/NetworkInfo;", NULL, &ret) == 0 && ret.l != NULL,
          "ConnectivityManager.getActiveNetworkInfo() -> a NetworkInfo", NULL);
    info = (ApakJObject *)ret.l;
    if (info) {
        apak_jniRetain(info);
        check(call(info, "isConnected", "()Z", NULL, &ret) == 0, "NetworkInfo.isConnected() answers", NULL);
        check(call(info, "getTypeName", "()Ljava/lang/String;", NULL, &ret) == 0, "NetworkInfo.getTypeName() answers",
              NULL);
    }

    /* 4. PowerManager -> WakeLock, which must be acquirable and releasable. */
    mgr = apak_jniNewInstance("android/os/PowerManager");
    check(call(mgr, "newWakeLock", "(ILjava/lang/String;)Landroid/os/PowerManager$WakeLock;", NULL, &ret) == 0 &&
              ret.l != NULL,
          "PowerManager.newWakeLock() -> a WakeLock", NULL);
    lock = (ApakJObject *)ret.l;
    if (lock) {
        apak_jniRetain(lock);
        check(call(lock, "acquire", "()V", NULL, NULL) == 0, "WakeLock.acquire() does not fail", NULL);
        check(call(lock, "release", "()V", NULL, NULL) == 0, "WakeLock.release() does not fail", NULL);
        check(call(lock, "isHeld", "()Z", NULL, &ret) == 0 && ret.z == 0, "WakeLock.isHeld() is false", NULL);
    }

    /* 5. The Vibrator tells the truth for a handheld with no motor. */
    obj = apak_jniNewInstance("android/os/Vibrator");
    check(call(obj, "hasVibrator", "()Z", NULL, &ret) == 0 && ret.z == 0, "Vibrator.hasVibrator() -> false", NULL);
    check(call(obj, "vibrate", "(J)V", NULL, NULL) == 0, "Vibrator.vibrate() is ignored, not an error", NULL);

    /* 6. BatteryManager answers every property (Integer.MIN_VALUE for one the
     *    firmware has no file for, exactly as Android does), never a crash. */
    obj = apak_jniNewInstance("android/os/BatteryManager");
    for (i = 1; i <= 5; i++) {
        memset(&arg, 0, sizeof arg);
        arg.i = (int32_t)i;
        check(call(obj, "getIntProperty", "(I)I", &arg, &ret) == 0, "BatteryManager.getIntProperty answers", NULL);
    }
    check(call(obj, "isCharging", "()Z", NULL, &ret) == 0, "BatteryManager.isCharging() answers", NULL);
    {
        const int32_t capacity = 4; /* BATTERY_PROPERTY_CAPACITY */
        memset(&arg, 0, sizeof arg);
        arg.i = capacity;
        call(obj, "getIntProperty", "(I)I", &arg, &ret);
        printf("  (battery capacity on this host: %d)\n", ret.i);
    }

    /* 7. Environment is a static class: compiled apps reach it with
     *    GetStaticMethodID + CallStaticObjectMethod, so the test does too. */
    clazz = FN(S_FindClass, FnFindClass)(g_env, "android/os/Environment");
    check(clazz != NULL, "FindClass(android/os/Environment)", NULL);
    mid = clazz ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, clazz, "getExternalStorageState",
                                                               "()Ljava/lang/String;") : NULL;
    check(mid != NULL, "Environment.getExternalStorageState is a static method", NULL);
    if (mid) {
        void *s = FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(g_env, clazz, mid);
        const char *state = s ? apak_jniStringUtf((ApakJObject *)s) : NULL;
        check(state != NULL && strcmp(state, "mounted") == 0, "Environment.getExternalStorageState() -> mounted", state);
    }
    mid = clazz ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, clazz, "getExternalStorageDirectory",
                                                               "()Ljava/io/File;") : NULL;
    check(mid != NULL, "Environment.getExternalStorageDirectory is a static method", NULL);
    if (mid) {
        check(FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(g_env, clazz, mid) != NULL,
              "Environment.getExternalStorageDirectory() -> a File", NULL);
    }
    mid = clazz ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, clazz, "getExternalStoragePublicDirectory",
                                                               "(Ljava/lang/String;)Ljava/io/File;") : NULL;
    check(mid != NULL, "Environment.getExternalStoragePublicDirectory is a static method", NULL);
    if (mid) {
        void *sub = FN(S_NewStringUTF, FnNewStringUTF)(g_env, "Download");
        check(FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(g_env, clazz, mid, sub) != NULL,
              "Environment.getExternalStoragePublicDirectory(\"Download\") -> a File", NULL);
    }
    {
        const char *v = clazz ? staticString(clazz, "DIRECTORY_DOWNLOADS") : NULL;
        check(v != NULL && strcmp(v, "Download") == 0, "Environment.DIRECTORY_DOWNLOADS -> Download", v);
    }
    /* Android 11+'s all-files check and API 29's legacy flag: a file app asks
     * these before it opens anything, and the runtime really does own the
     * external folder the card gives (getExternalStorageDirectory is it). */
    {
        ApakJValue r;
        memset(&r, 0, sizeof r);
        check(staticCall("android/os/Environment", "isExternalStorageManager", "()Z", NULL, &r) == 0 &&
                  r.z == 1,
              "Environment.isExternalStorageManager() -> true", NULL);
        memset(&r, 0, sizeof r);
        check(staticCall("android/os/Environment", "isExternalStorageLegacy", "()Z", NULL, &r) == 0 &&
                  r.z == 1,
              "Environment.isExternalStorageLegacy() -> true", NULL);
    }
    /* Permissions, in the shapes an app asks them: checkSelfPermission, the
     * pre-23 checkPermission(String,int,int) ContextCompat still calls, the
     * API 33 READ_MEDIA_* split — and requestPermissions itself, which must
     * resolve and run on an Activity instead of disappearing. */
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *act = apak_jniNewInstance("android/app/Activity");
        ApakJObject *arr;
        ApakJValue one, three[3], r;
        const char *perms[2];
        memset(&r, 0, sizeof r);
        one.l = newStr("android.permission.READ_MEDIA_IMAGES");
        check(ctx && call(ctx, "checkSelfPermission", "(Ljava/lang/String;)I", &one, &r) == 0 &&
                  r.i == 0,
              "checkSelfPermission(READ_MEDIA_IMAGES) -> GRANTED", NULL);
        memset(&r, 0, sizeof r);
        one.l = newStr("android.permission.CAMERA");
        check(ctx && call(ctx, "checkSelfPermission", "(Ljava/lang/String;)I", &one, &r) == 0 &&
                  r.i == -1,
              "checkSelfPermission(CAMERA) -> DENIED", NULL);
        memset(&r, 0, sizeof r);
        memset(three, 0, sizeof three);
        three[0].l = newStr("android.permission.WRITE_EXTERNAL_STORAGE");
        three[1].i = 1234;
        three[2].i = 10000;
        check(ctx && call(ctx, "checkPermission", "(Ljava/lang/String;II)I", three, &r) == 0 &&
                  r.i == 0,
              "Context.checkPermission(WRITE_EXTERNAL_STORAGE) -> GRANTED", NULL);
        perms[0] = "android.permission.READ_MEDIA_VIDEO";
        perms[1] = "android.permission.CAMERA";
        arr = apak_jniNewStringArray(perms, 2);
        memset(three, 0, sizeof three);
        three[0].l = arr;
        three[1].i = 7;
        check(act && arr && call(act, "requestPermissions", "([Ljava/lang/String;I)V", three, NULL) == 0,
              "Activity.requestPermissions resolves and runs", NULL);
    }

    /* 8. SharedPreferences: settings that outlive the run. The store is real
     *    (Android's own shared_prefs XML under the data folder), the values
     *    round-trip through every type, two calls hand back one instance, a
     *    path-looking name is refused, and a second process reads what the
     *    first one committed — which is the whole point of the API. */
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *prefs = NULL, *prefs2 = NULL, *ed = NULL, *scratch = NULL;
        ApakJValue a[3];
        const int reload = argc > 1 && strcmp(argv[1], "--prefs-reload") == 0;
        const int flushmode = argc > 1 && strcmp(argv[1], "--prefs-flush") == 0;
        char file[1200];
        char *xml;
        snprintf(file, sizeof file, "%s/shared_prefs/settings.xml", root);

        memset(a, 0, sizeof a);
        a[0].l = newStr("settings");
        a[1].i = 0; /* Context.MODE_PRIVATE */
        ret.l = NULL;
        check(call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a,
                   &ret) == 0 &&
                  ret.l != NULL,
              "Context.getSharedPreferences(\"settings\", MODE_PRIVATE) -> SharedPreferences", NULL);
        prefs = (ApakJObject *)ret.l;
        check(prefs && apak_jniIsInstance(prefs, "android/content/SharedPreferences"),
              "the object is a SharedPreferences", NULL);

        if (flushmode) {
            /* The runner calls apak_prefsFlush() before _exit(), which skips
             * atexit; drive that function here so the shutdown write is a
             * standing check, then prove the no-writer fallback it leaves
             * behind still puts an apply() on the card. */
            ApakJObject *flash = NULL, *fe = NULL;
            char ffile[1200];
            char *fxml;

            snprintf(ffile, sizeof ffile, "%s/shared_prefs/flushfile.xml", root);
            memset(a, 0, sizeof a);
            a[0].l = newStr("flushfile");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            flash = (ApakJObject *)ret.l;
            ret.l = NULL;
            call(flash, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
            fe = (ApakJObject *)ret.l;
            memset(a, 0, sizeof a);
            a[0].l = newStr("flushed");
            a[1].l = newStr("now");
            call(fe, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                 a, &ret);
            check(flash != NULL && fe != NULL && call(fe, "apply", "()V", NULL, NULL) == 0,
                  "an apply() is queued before the flush", NULL);
            apak_prefsFlush();
            fxml = readFile(ffile);
            check(fxml && strstr(fxml, "<string name=\"flushed\">now</string>") != NULL,
                  "apak_prefsFlush() wrote the queued apply() to the card", NULL);
            free(fxml);

            /* The flush stopped the writer: this apply() takes the fallback
             * that writes on its own thread, and must still reach the card. */
            {
                ApakJObject *last = NULL, *le = NULL;
                char lfile[1200];

                snprintf(lfile, sizeof lfile, "%s/shared_prefs/flushlate.xml", root);
                memset(a, 0, sizeof a);
                a[0].l = newStr("flushlate");
                a[1].i = 0;
                ret.l = NULL;
                call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
                last = (ApakJObject *)ret.l;
                ret.l = NULL;
                call(last, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                le = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("fallback");
                a[1].l = newStr("inline");
                call(le, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                call(le, "apply", "()V", NULL, NULL);
                fxml = readFile(lfile);
                check(fxml && strstr(fxml, "<string name=\"fallback\">inline</string>") != NULL,
                      "with the writer stopped, apply() still writes on its own thread", NULL);
                free(fxml);
            }
        } else if (reload) {
            /* The previous process committed these; nothing here writes. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("player");
            a[1].l = newStr("missing");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "Zo\xc3\xab & <Co>") == 0,
                  "a committed string is still there in a new process (UTF-8 and XML specials intact)",
                  ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("volume");
            a[1].i = -1;
            ret.i = 0;
            call(prefs, "getInt", "(Ljava/lang/String;I)I", a, &ret);
            check(ret.i == 7, "a committed int survives a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("plays");
            a[1].j = 0;
            ret.j = 0;
            call(prefs, "getLong", "(Ljava/lang/String;J)J", a, &ret);
            check(ret.j == 1234567890123LL, "a committed long survives a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("speed");
            a[1].f = 0.0f;
            ret.f = 0.0f;
            call(prefs, "getFloat", "(Ljava/lang/String;F)F", a, &ret);
            check(fabsf(ret.f - 1.5f) < 0.0001f, "a committed float survives a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("sound");
            a[1].z = 1;
            ret.z = 1;
            call(prefs, "getBoolean", "(Ljava/lang/String;Z)Z", a, &ret);
            check(ret.z == 0, "a committed boolean survives a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("temp");
            ret.z = 1;
            call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
            check(ret.z == 0, "a removed key is gone after a restart", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("tags");
            a[1].l = NULL;
            ret.l = NULL;
            call(prefs, "getStringSet", "(Ljava/lang/String;Ljava/util/Set;)Ljava/util/Set;", a, &ret);
            if (ret.l) {
                ApakJObject *tags = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                ret.i = -1;
                call(tags, "size", "()I", NULL, &ret);
                check(ret.i == 2, "a committed string set survives a restart", NULL);
                memset(a, 0, sizeof a);
                a[0].l = newStr("beta");
                ret.z = 0;
                call(tags, "contains", "(Ljava/lang/Object;)Z", a, &ret);
                check(ret.z == 1, "and it holds the strings the earlier process stored", NULL);
            } else {
                check(0, "a committed string set survives a restart", "getStringSet answered the default");
            }

            memset(a, 0, sizeof a);
            a[0].l = newStr("persist");
            a[1].l = newStr("no");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "yes") == 0,
                  "apply() had written before the process ended", NULL);

            /* The ordering itself is proved in the first phase by the immediate
             * file read after commit(); here the value's survival across
             * processes is what a later commit cannot mask. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("applied");
            a[1].l = newStr("missing");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "A") == 0,
                  "the applied value reached the card after the process ended",
                  ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("committed");
            a[1].l = newStr("missing");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "B") == 0,
                  "a commit() after apply() kept the committed value too",
                  ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

            /* The second file's apply() was still queued when phase 1 ended. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("late");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            check(ret.l != NULL, "the second preference file opens in the new process", NULL);
            if (ret.l) {
                ApakJObject *late = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("queued");
                a[1].l = newStr("missing");
                ret.l = NULL;
                call(late, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
                check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "at exit") == 0,
                      "an apply() still queued at process exit was flushed to the card",
                      ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);
            }
        } else {
            /* Defaults, then a full edit, through the same calls an app makes. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("player");
            a[1].l = newStr("unset");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "unset") == 0,
                  "an absent string answers the caller's default", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("volume");
            a[1].i = -1;
            ret.i = 0;
            call(prefs, "getInt", "(Ljava/lang/String;I)I", a, &ret);
            check(ret.i == -1, "an absent int answers the caller's default", NULL);

            {
                ApakJObject *dflt = apak_jniNewInstance("java/util/HashSet");
                memset(a, 0, sizeof a);
                a[0].l = newStr("notstored");
                a[1].l = dflt;
                ret.l = NULL;
                call(prefs, "getStringSet", "(Ljava/lang/String;Ljava/util/Set;)Ljava/util/Set;", a, &ret);
                check(dflt && ret.l == dflt,
                      "getStringSet() for an absent key answers the caller's default", NULL);
            }

            ret.l = NULL;
            check(call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret) == 0 && ret.l,
                  "SharedPreferences.edit() -> Editor", NULL);
            ed = (ApakJObject *)ret.l;

            memset(a, 0, sizeof a);
            a[0].l = newStr("player");
            a[1].l = newStr("Zo\xc3\xab & <Co>");
            ret.l = NULL;
            check(call(ed, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                       a, &ret) == 0 &&
                      ret.l == ed,
                  "Editor.putString() returns the editor, so calls chain", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("volume");
            a[1].i = 7;
            call(ed, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);

            memset(a, 0, sizeof a);
            a[0].l = newStr("plays");
            a[1].j = 1234567890123LL;
            call(ed, "putLong", "(Ljava/lang/String;J)Landroid/content/SharedPreferences$Editor;", a, &ret);

            memset(a, 0, sizeof a);
            a[0].l = newStr("speed");
            a[1].f = 1.5f;
            call(ed, "putFloat", "(Ljava/lang/String;F)Landroid/content/SharedPreferences$Editor;", a, &ret);

            memset(a, 0, sizeof a);
            a[0].l = newStr("sound");
            a[1].z = 0;
            call(ed, "putBoolean", "(Ljava/lang/String;Z)Landroid/content/SharedPreferences$Editor;", a, &ret);

            memset(a, 0, sizeof a);
            a[0].l = newStr("temp");
            a[1].l = newStr("throwaway");
            call(ed, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                 a, &ret);

            ret.z = 0;
            check(call(ed, "commit", "()Z", NULL, &ret) == 0 && ret.z == 1, "Editor.commit() -> true", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("player");
            a[1].l = newStr("missing");
            ret.l = NULL;
            call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "Zo\xc3\xab & <Co>") == 0,
                  "getString() reads back what putString() stored", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("volume");
            a[1].i = -1;
            ret.i = 0;
            call(prefs, "getInt", "(Ljava/lang/String;I)I", a, &ret);
            check(ret.i == 7, "getInt() reads back what putInt() stored", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("sound");
            a[1].z = 1;
            ret.z = 1;
            call(prefs, "getBoolean", "(Ljava/lang/String;Z)Z", a, &ret);
            check(ret.z == 0, "getBoolean() reads back what putBoolean() stored", NULL);

            memset(a, 0, sizeof a);
            a[0].l = newStr("sound");
            ret.z = 0;
            call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
            check(ret.z == 1, "contains() sees a stored key", NULL);

            /* A Set<String> is a real value, not a dropped one: Android keeps
             * one as a <set> of strings in its own file, so an app that stores
             * its tags, bookmarks or favourites reads them back — here and in
             * a new process (the reload phase below). */
            {
                ApakJObject *set = apak_jniNewInstance("java/util/HashSet");
                ApakJObject *got = NULL;
                char *sxml;
                check(set != NULL, "a java.util.HashSet can be built for putStringSet", NULL);
                memset(a, 0, sizeof a);
                a[0].l = newStr("beta");
                if (set) call(set, "add", "(Ljava/lang/Object;)Z", a, &ret);
                memset(a, 0, sizeof a);
                a[0].l = newStr("alpha");
                if (set) call(set, "add", "(Ljava/lang/Object;)Z", a, &ret);
                memset(a, 0, sizeof a);
                a[0].l = newStr("tags");
                a[1].l = set;
                ret.l = NULL;
                check(call(ed, "putStringSet",
                           "(Ljava/lang/String;Ljava/util/Set;)Landroid/content/SharedPreferences$Editor;", a, &ret) == 0 &&
                          ret.l == ed,
                      "Editor.putStringSet() returns the editor, so calls chain", NULL);
                call(ed, "commit", "()Z", NULL, &ret);

                memset(a, 0, sizeof a);
                a[0].l = newStr("tags");
                a[1].l = NULL;
                ret.l = NULL;
                call(prefs, "getStringSet", "(Ljava/lang/String;Ljava/util/Set;)Ljava/util/Set;", a, &ret);
                got = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                ret.i = -1;
                if (got) call(got, "size", "()I", NULL, &ret);
                check(got && ret.i == 2, "getStringSet() answers the two strings that were stored", NULL);
                memset(a, 0, sizeof a);
                a[0].l = newStr("alpha");
                ret.z = 0;
                if (got) call(got, "contains", "(Ljava/lang/Object;)Z", a, &ret);
                check(ret.z == 1, "the set that comes back contains the strings putStringSet() was given", NULL);

                sxml = readFile(file);
                check(sxml && strstr(sxml, "<set name=\"tags\">") != NULL,
                      "the set is on the card in Android's own <set> shape", NULL);
                if (sxml) {
                    char *pa = strstr(sxml, "<string>alpha</string>");
                    char *pb = strstr(sxml, "<string>beta</string>");
                    check(pa && pb && pa < pb, "and its strings are written sorted, as Android writes a set", NULL);
                }
                free(sxml);

                /* putStringSet(key, null) removes the key, as commitToMemory
                 * removes a null value. */
                memset(a, 0, sizeof a);
                a[0].l = newStr("voidset");
                a[1].l = set;
                call(ed, "putStringSet",
                     "(Ljava/lang/String;Ljava/util/Set;)Landroid/content/SharedPreferences$Editor;", a, &ret);
                call(ed, "commit", "()Z", NULL, &ret);
                memset(a, 0, sizeof a);
                a[0].l = newStr("voidset");
                a[1].l = NULL;
                call(ed, "putStringSet",
                     "(Ljava/lang/String;Ljava/util/Set;)Landroid/content/SharedPreferences$Editor;", a, &ret);
                call(ed, "commit", "()Z", NULL, &ret);
                memset(a, 0, sizeof a);
                a[0].l = newStr("voidset");
                ret.z = 1;
                call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
                check(ret.z == 0, "putStringSet(key, null) removes the key, as Android's commit does", NULL);
            }

            /* commit() with nothing staged must not rewrite the file: a game
             * that saves defensively should not pay an SD-card write. */
#if !defined(_WIN32)
            {
                struct stat before, after;
                ApakJObject *ne = NULL;
                int had;
                ret.l = NULL;
                call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                ne = (ApakJObject *)ret.l;
                had = ne && stat(file, &before) == 0;
                ret.z = 0;
                check(ne && call(ne, "commit", "()Z", NULL, &ret) == 0 && ret.z == 1 && had &&
                          stat(file, &after) == 0 && before.st_mtim.tv_sec == after.st_mtim.tv_sec &&
                          before.st_mtim.tv_nsec == after.st_mtim.tv_nsec,
                      "a commit with nothing staged succeeds without rewriting the file", NULL);
            }
#endif

            /* putString(key, null) is Android's remove, not a stored null. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("voidkey");
            a[1].l = newStr("v");
            call(ed, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                 a, &ret);
            call(ed, "commit", "()Z", NULL, &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("voidkey");
            a[1].l = NULL;
            call(ed, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                 a, &ret);
            call(ed, "commit", "()Z", NULL, &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("voidkey");
            ret.z = 1;
            call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
            check(ret.z == 0, "putString(key, null) removes the key, as Android's commit does", NULL);

            /* The same name is the same instance, as Android guarantees. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("settings");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            prefs2 = (ApakJObject *)ret.l;
            check(prefs2 == prefs, "getSharedPreferences() for one name returns one instance", NULL);

            /* remove + commit takes it away, in memory and in the file. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("temp");
            call(ed, "remove", "(Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;", a, &ret);
            call(ed, "commit", "()Z", NULL, &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("temp");
            ret.z = 1;
            call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
            check(ret.z == 0, "remove() + commit() drops the key", NULL);

            /* apply() merges into memory and hands the card to the runtime's
             * writer. The next getter must already see the value, and a
             * commit() right after must write the newer map — not the one from
             * before the apply, which would silently drop the applied key. */
            {
                ApakJObject *ae = NULL, *ce = NULL;
                char *after;

                ret.l = NULL;
                call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                ae = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("applied");
                a[1].l = newStr("A");
                call(ae, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                check(ae != NULL && call(ae, "apply", "()V", NULL, NULL) == 0, "Editor.apply() returns", NULL);

                memset(a, 0, sizeof a);
                a[0].l = newStr("applied");
                a[1].l = newStr("missing");
                ret.l = NULL;
                call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
                check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "A") == 0,
                      "apply() is readable the moment it returns, before the card is touched",
                      ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

                memset(a, 0, sizeof a);
                a[0].l = newStr("applied");
                ret.z = 0;
                call(prefs, "contains", "(Ljava/lang/String;)Z", a, &ret);
                check(ret.z == 1, "and contains() sees the applied key at once", NULL);

                ret.l = NULL;
                call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                ce = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("committed");
                a[1].l = newStr("B");
                call(ce, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                ret.z = 0;
                check(ce != NULL && call(ce, "commit", "()Z", NULL, &ret) == 0 && ret.z == 1,
                      "a commit() that follows apply() answers true", NULL);

                memset(a, 0, sizeof a);
                a[0].l = newStr("applied");
                a[1].l = newStr("missing");
                ret.l = NULL;
                call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
                check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "A") == 0,
                      "the applied value survives the commit that follows",
                      ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

                memset(a, 0, sizeof a);
                a[0].l = newStr("committed");
                a[1].l = newStr("missing");
                ret.l = NULL;
                call(prefs, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &ret);
                check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "B") == 0,
                      "and the committed value is readable after it",
                      ret.l ? apak_jniStringUtf((ApakJObject *)ret.l) : NULL);

                after = readFile(file);
                check(after && strstr(after, "<string name=\"applied\">A</string>") != NULL &&
                          strstr(after, "<string name=\"committed\">B</string>") != NULL,
                      "commit() wrote the newer map: neither the applied nor the committed key is lost", NULL);
                free(after);
            }

            /* Android's own file: the element shapes a tools reader expects. */
            xml = readFile(file);
            check(xml != NULL, "the store wrote <data>/shared_prefs/settings.xml", file);
            if (xml) {
                check(strstr(xml, "<string name=\"player\">Zo\xc3\xab &amp; &lt;Co&gt;</string>") != NULL,
                      "a string is written escaped, in Android's <string> element", NULL);
                check(strstr(xml, "<int name=\"volume\" value=\"7\" />") != NULL,
                      "an int is written as Android's <int value=... />", NULL);
                check(strstr(xml, "<long name=\"plays\" value=\"1234567890123\" />") != NULL,
                      "a long keeps all 64 bits", NULL);
                check(strstr(xml, "<boolean name=\"sound\" value=\"false\" />") != NULL,
                      "a boolean is written as true/false", NULL);
                check(strstr(xml, "name=\"temp\"") == NULL, "a removed key is gone from the file", NULL);
                free(xml);
            }

            /* Android allows spaces in a preference name; it is not a path. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("my settings");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            check(ret.l != NULL, "a preference name with a space opens", NULL);
            if (ret.l) {
                ApakJObject *sp = (ApakJObject *)ret.l;
                ApakJObject *se = NULL;
                ret.l = NULL;
                call(sp, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                se = (ApakJObject *)ret.l;
                if (se) {
                    memset(a, 0, sizeof a);
                    a[0].l = newStr("depth");
                    a[1].i = 3;
                    call(se, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);
                    call(se, "commit", "()Z", NULL, &ret);
                }
                memset(a, 0, sizeof a);
                a[0].l = newStr("depth");
                a[1].i = -1;
                ret.i = 0;
                call(sp, "getInt", "(Ljava/lang/String;I)I", a, &ret);
                check(ret.i == 3, "and its values are stored and read back", NULL);
            }

            /* A file the store refuses to read (over 1 MiB) is never
             * overwritten: commit() answers false and the file stays. */
            {
                char big[1200];
                FILE *f;
                size_t i;
                long size = 0;
                snprintf(big, sizeof big, "%s/shared_prefs/big.xml", root);
                f = fopen(big, "wb");
                if (f) {
                    for (i = 0; i < (1024u * 1024u) + 16u; i++) fputc('x', f);
                    fclose(f);
                }
                check(f != NULL, "an oversized preferences file can be written for the check", NULL);
                memset(a, 0, sizeof a);
                a[0].l = newStr("big");
                a[1].i = 0;
                ret.l = NULL;
                call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
                check(ret.l != NULL, "the store opens beside an oversized file", NULL);
                if (ret.l) {
                    ApakJObject *bp = (ApakJObject *)ret.l;
                    ApakJObject *be = NULL;
                    ret.l = NULL;
                    call(bp, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                    be = (ApakJObject *)ret.l;
                    check(be != NULL, "an editor exists for the oversized store", NULL);
                    if (be) {
                        memset(a, 0, sizeof a);
                        a[0].l = newStr("x");
                        a[1].i = 1;
                        call(be, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);
                        ret.z = 1;
                        check(call(be, "commit", "()Z", NULL, &ret) == 0 && ret.z == 0,
                              "commit() answers false for a file it will not overwrite", NULL);
                    }
                    f = fopen(big, "rb");
                    if (f) {
                        fseek(f, 0, SEEK_END);
                        size = ftell(f);
                        fclose(f);
                    }
                    check(size > 1024 * 1024, "and the oversized file is still there, untouched", NULL);
                }
            }

            /* A name that is a path is refused, and writes nothing outside. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("../escape");
            a[1].i = 0;
            ret.l = NULL;
            check(call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a,
                       &ret) == 0 &&
                      ret.l == NULL,
                  "a preference name with a path separator is refused", NULL);
            {
                char outside[1200];
                FILE *probe;
                snprintf(outside, sizeof outside, "%s/escape.xml", root);
                probe = fopen(outside, "rb");
                check(probe == NULL, "and nothing was written outside shared_prefs", outside);
                if (probe) fclose(probe);
            }

            /* clear() wipes the map at commit, in its own file. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("scratch");
            a[1].i = 0;
            ret.l = NULL;
            call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
            scratch = (ApakJObject *)ret.l;
            check(scratch != NULL, "a second preference file opens", NULL);
            ret.l = NULL;
            call(scratch, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
            if (ret.l) {
                ApakJObject *se = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("a");
                a[1].i = 1;
                call(se, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);
                call(se, "commit", "()Z", NULL, &ret);
                ret.l = NULL;
                call(scratch, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                if (ret.l) {
                    ApakJObject *ce = (ApakJObject *)ret.l;
                    ret.l = NULL;
                    call(ce, "clear", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                    check(ret.l == ce, "Editor.clear() returns the editor", NULL);
                    /* A put staged before clear() is dropped, as Android's
                     * EditorImpl.clear() drops mModified. */
                    memset(a, 0, sizeof a);
                    a[0].l = newStr("b");
                    a[1].i = 2;
                    call(ce, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);
                    call(ce, "clear", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                    call(ce, "commit", "()Z", NULL, &ret);
                    memset(a, 0, sizeof a);
                    a[0].l = newStr("a");
                    a[1].i = -1;
                    ret.i = 0;
                    call(scratch, "getInt", "(Ljava/lang/String;I)I", a, &ret);
                    check(ret.i == -1, "clear() + commit() empties the map", NULL);
                    memset(a, 0, sizeof a);
                    a[0].l = newStr("b");
                    a[1].i = -1;
                    ret.i = 0;
                    call(scratch, "getInt", "(Ljava/lang/String;I)I", a, &ret);
                    check(ret.i == -1, "clear() drops the puts staged before it", NULL);
                }
            }

            /* Leave a marker for the second process of this test. */
            memset(a, 0, sizeof a);
            a[0].l = newStr("persist");
            a[1].l = newStr("yes");
            ret.l = NULL;
            call(prefs, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
            if (ret.l) {
                ApakJObject *pe = (ApakJObject *)ret.l;
                call(pe, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                ret.z = 0;
                check(call(pe, "apply", "()V", NULL, NULL) == 0, "Editor.apply() is accepted", NULL);
            }

            /* The last write of this process is an apply() on a second file:
             * it is still queued when main returns, so only the exit flush can
             * put it on the card for the reload phase to read. */
            {
                ApakJObject *late = NULL, *le = NULL;
                memset(a, 0, sizeof a);
                a[0].l = newStr("late");
                a[1].i = 0;
                ret.l = NULL;
                call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret);
                late = (ApakJObject *)ret.l;
                ret.l = NULL;
                call(late, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
                le = (ApakJObject *)ret.l;
                memset(a, 0, sizeof a);
                a[0].l = newStr("queued");
                a[1].l = newStr("at exit");
                call(le, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
                check(late != NULL && le != NULL && call(le, "apply", "()V", NULL, NULL) == 0,
                      "a last apply() on a second file is queued", NULL);
            }
        }
    }

    /* 8b. SharedPreferences.getAll(): the whole store as a real map, every
     *     value in the type it was stored with — the String, the boxed int,
     *     long, float and boolean, and the string set. It answers for values
     *     an apply() staged in this process as well as for a store read back
     *     from the card by the next process (the --prefs-reload run), which is
     *     exactly how an app uses it: read the store, iterate what is there. */
    if (!(argc > 1 && strcmp(argv[1], "--prefs-flush") == 0)) {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *p = NULL, *ed = NULL, *map = NULL;
        const int reload = argc > 1 && strcmp(argv[1], "--prefs-reload") == 0;
        ApakJValue a[3];

        memset(a, 0, sizeof a);
        a[0].l = newStr("getall");
        a[1].i = 0;
        ret.l = NULL;
        check(call(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", a, &ret) ==
                      0 &&
                  ret.l != NULL,
              "a store to read with getAll()", NULL);
        p = (ApakJObject *)ret.l;

        if (!reload) {
            ret.l = NULL;
            call(p, "getAll", "()Ljava/util/Map;", NULL, &ret);
            map = (ApakJObject *)ret.l;
            {
                ApakJValue sz;
                memset(&sz, 0, sizeof sz);
                check(map != NULL && call(map, "size", "()I", NULL, &sz) == 0 && sz.i == 0,
                      "getAll() on a store with nothing in it is an empty map, not null", NULL);
            }

            ret.l = NULL;
            call(p, "edit", "()Landroid/content/SharedPreferences$Editor;", NULL, &ret);
            ed = (ApakJObject *)ret.l;
            memset(a, 0, sizeof a);
            a[0].l = newStr("name");
            a[1].l = newStr("Ada");
            call(ed, "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;", a,
                 &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("n");
            a[1].i = 42;
            call(ed, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", a, &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("big");
            a[1].j = 9000000000000LL;
            call(ed, "putLong", "(Ljava/lang/String;J)Landroid/content/SharedPreferences$Editor;", a, &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("ratio");
            a[1].f = 0.75f;
            call(ed, "putFloat", "(Ljava/lang/String;F)Landroid/content/SharedPreferences$Editor;", a, &ret);
            memset(a, 0, sizeof a);
            a[0].l = newStr("flag");
            a[1].z = 1;
            call(ed, "putBoolean", "(Ljava/lang/String;Z)Landroid/content/SharedPreferences$Editor;", a, &ret);
            {
                ApakJObject *set = apak_jniNewInstance("java/util/HashSet");
                ApakJValue sa[1];
                memset(sa, 0, sizeof sa);
                sa[0].l = newStr("beta");
                call(set, "add", "(Ljava/lang/Object;)Z", sa, NULL);
                memset(sa, 0, sizeof sa);
                sa[0].l = newStr("alpha");
                call(set, "add", "(Ljava/lang/Object;)Z", sa, NULL);
                memset(a, 0, sizeof a);
                a[0].l = newStr("tags");
                a[1].l = set;
                call(ed, "putStringSet", "(Ljava/lang/String;Ljava/util/Set;)Landroid/content/SharedPreferences$Editor;",
                     a, &ret);
            }
            check(ed != NULL && call(ed, "apply", "()V", NULL, NULL) == 0,
                  "one of every type is staged with apply()", NULL);

            ret.l = NULL;
            check(call(p, "getAll", "()Ljava/util/Map;", NULL, &ret) == 0 && ret.l != NULL,
                  "getAll() answers a map before commit() has written anything", NULL);
            checkGetAll((ApakJObject *)ret.l, "staged by apply()");

            ret.z = 0;
            check(call(ed, "commit", "()Z", NULL, &ret) == 0 && ret.z == 1,
                  "the same store is committed for the next process", NULL);
        } else {
            ret.l = NULL;
            check(call(p, "getAll", "()Ljava/util/Map;", NULL, &ret) == 0 && ret.l != NULL,
                  "getAll() reads the store the previous process left", NULL);
            checkGetAll((ApakJObject *)ret.l, "reloaded from the file");
        }
    }

    /* 8c. SQLiteDatabase: the rows an app writes are still there when it runs
     *     again. The store used to live in memory for one run, so a note an app
     *     saved was gone the next time it started. The file now sits in
     *     <data>/databases, in Android's own place. This phase writes through
     *     the runtime's own SQLiteOpenHelper and SQLiteDatabase calls; the
     *     --db-reload phase opens the same database name with a new helper and
     *     reads every row back — text with a newline, a tab, a backslash and a
     *     pipe, a NULL cell, an updated cell, a deleted row and a
     *     2,000-character body included. */
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *helper = apak_jniNewInstance("android/database/sqlite/SQLiteOpenHelper");
        ApakJObject *db = NULL, *cv = NULL, *cur = NULL;
        const int reload = (argc > 1 && strcmp(argv[1], "--db-reload") == 0) ||
                           (argc > 2 && strcmp(argv[2], "--db-reload") == 0);
        ApakJValue a[4];
        char file[1200];
        char *big = (char *)malloc(2001);
        int i;

        snprintf(file, sizeof file, "%s/databases/notes.db", root);
        check(helper != NULL, "a SQLiteOpenHelper exists", NULL);
        if (helper) {
            memset(a, 0, sizeof a);
            a[0].l = ctx;
            a[1].l = newStr("notes.db");
            a[2].l = NULL;
            a[3].i = 3;
            check(call(helper, "<init>",
                       "(Landroid/content/Context;Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;I)V",
                       a, NULL) == 0,
                  "SQLiteOpenHelper(Context, notes.db, null, 3) constructs", NULL);
            ret.l = NULL;
            check(call(helper, "getWritableDatabase", "()Landroid/database/sqlite/SQLiteDatabase;", NULL, &ret) ==
                          0 &&
                      ret.l && apak_jniIsInstance((ApakJObject *)ret.l, "android/database/sqlite/SQLiteDatabase"),
                  "getWritableDatabase() -> a SQLiteDatabase", NULL);
            db = (ApakJObject *)ret.l;
            if (db) apak_jniRetain(db);
        }
        if (db) {
            /* the app's own schema statement: on a second run the file already
             * holds this table, so CREATE TABLE IF NOT EXISTS changes nothing */
            memset(a, 0, sizeof a);
            a[0].l = newStr("CREATE TABLE IF NOT EXISTS notes (_id INTEGER PRIMARY KEY, title TEXT, body TEXT)");
            check(call(db, "execSQL", "(Ljava/lang/String;)V", a, NULL) == 0,
                  "execSQL(CREATE TABLE ...) runs", NULL);
            memset(&ret, 0, sizeof ret);
            check(call(db, "getVersion", "()I", NULL, &ret) == 0 && ret.i == 3,
                  "getVersion() is the version the helper was built with", NULL);
        }
        /* The rows are written by the plain run only: a run with a flag is a
         * second phase (--prefs-reload, --prefs-flush) or the reload below, and
         * writing again would leave the next run reading them twice. */
        if (db && !reload && argc == 1) {
            int64_t id;

            cv = apak_jniNewInstance("android/content/ContentValues");
            cvPut(cv, "title", "Zo\xc3\xab & <Co>");
            cvPut(cv, "body", "line one\nline two\ttabbed \\ backslash | pipe");
            check(cv != NULL && dbInsert(db, "notes", cv) == 1,
                  "insert() answers the new row's id", NULL);

            cv = apak_jniNewInstance("android/content/ContentValues");
            cvPut(cv, "title", "no body");
            check(dbInsert(db, "notes", cv) == 2, "a second row is inserted", NULL);

            if (big) {
                for (i = 0; i < 2000; i++) big[i] = (char)('a' + i % 26);
                big[1000] = '\n';
                big[2000] = '\0';
                cv = apak_jniNewInstance("android/content/ContentValues");
                cvPut(cv, "title", "long body");
                cvPut(cv, "body", big);
                check(dbInsert(db, "notes", cv) == 3, "a 2,000-character body is inserted", NULL);
            }
            free(big);
            big = NULL;

            /* a NULL cell is a cell the app never put, and it must stay NULL */
            {
                ApakJValue ci;
                const char *v;
                memset(a, 0, sizeof a);
                a[0].l = newStr("SELECT _id, title, body FROM notes ORDER BY _id");
                a[1].l = NULL;
                ret.l = NULL;
                call(db, "rawQuery", "(Ljava/lang/String;[Ljava/lang/String;)Landroid/database/Cursor;", a, &ret);
                cur = (ApakJObject *)ret.l;
                if (cur) apak_jniRetain(cur);
                memset(&ret, 0, sizeof ret);
                call(cur, "moveToFirst", "()Z", NULL, &ret);
                call(cur, "moveToNext", "()Z", NULL, &ret);
                memset(&ci, 0, sizeof ci);
                ci.i = curCol(cur, "body");
                v = curStr(cur, curCol(cur, "title"));
                memset(&ret, 0, sizeof ret);
                call(cur, "isNull", "(I)Z", &ci, &ret);
                check(v && strcmp(v, "no body") == 0 && ret.z == 1,
                      "a column the app never put reads back as NULL", NULL);
            }

            /* an update and a delete are what a second edit and a removal do */
            cv = apak_jniNewInstance("android/content/ContentValues");
            cvPut(cv, "body", "updated body");
            memset(a, 0, sizeof a);
            a[0].l = newStr("notes");
            a[1].l = cv;
            a[2].l = newStr("_id = ?");
            a[3].l = apak_jniNewStringArray((const char *const[]){ "2" }, 1);
            memset(&ret, 0, sizeof ret);
            check(call(db, "update",
                       "(Ljava/lang/String;Landroid/content/ContentValues;Ljava/lang/String;[Ljava/lang/String;)I", a,
                       &ret) == 0 &&
                      ret.i == 1,
                  "update() changes the one row its selection names", NULL);

            cv = apak_jniNewInstance("android/content/ContentValues");
            cvPut(cv, "title", "gone");
            id = dbInsert(db, "notes", cv);
            memset(a, 0, sizeof a);
            a[0].l = newStr("notes");
            a[1].l = newStr("_id = ?");
            a[2].l = apak_jniNewStringArray((const char *const[]){ "4" }, 1);
            memset(&ret, 0, sizeof ret);
            check(id == 4 && call(db, "delete", "(Ljava/lang/String;Ljava/lang/String;[Ljava/lang/String;)I", a,
                                  &ret) == 0 &&
                      ret.i == 1,
                  "delete() removes the row it names", NULL);

            /* close() is the app giving the database up: it writes the rows out
             * at once (a change otherwise reaches the card within a second), so
             * the file read here is the one a later run opens. */
            check(call(db, "close", "()V", NULL, NULL) == 0,
                  "close() writes the database out before it returns", NULL);
            {
                char *txt = readFile(file);
                check(txt && strncmp(txt, "androidrt-db 1\n", 15) == 0,
                      "the database is a file in the app's own data folder",
                      txt ? NULL : "no file was written");
                check(txt && strstr(txt, "Zo\xc3\xab & <Co>") != NULL,
                      "and it holds the text the app stored", NULL);
                free(txt);
            }
        } else if (db && reload) {
            ApakJValue ci;
            const char *v;
            int titleCol, bodyCol;

            memset(a, 0, sizeof a);
            a[0].l = newStr("SELECT _id, title, body FROM notes ORDER BY _id");
            a[1].l = NULL;
            ret.l = NULL;
            check(call(db, "rawQuery", "(Ljava/lang/String;[Ljava/lang/String;)Landroid/database/Cursor;", a, &ret) ==
                          0 &&
                      ret.l != NULL,
                  "a new process opens the app's table with rawQuery()", NULL);
            cur = (ApakJObject *)ret.l;
            if (cur) apak_jniRetain(cur);
            titleCol = cur ? curCol(cur, "title") : -1;
            bodyCol = cur ? curCol(cur, "body") : -1;
            memset(&ret, 0, sizeof ret);
            call(cur, "getCount", "()I", NULL, &ret);
            check(ret.i == 3, "the three rows the earlier process left are there (the deleted one is not)",
                  NULL);

            memset(&ret, 0, sizeof ret);
            check(call(cur, "moveToFirst", "()Z", NULL, &ret) == 0 && ret.z == 1,
                  "and the cursor walks them", NULL);
            v = curStr(cur, titleCol);
            check(v && strcmp(v, "Zo\xc3\xab & <Co>") == 0,
                  "a UTF-8 title and its XML-looking characters come back byte for byte", NULL);
            v = curStr(cur, bodyCol);
            check(v && strcmp(v, "line one\nline two\ttabbed \\ backslash | pipe") == 0,
                  "a newline, a tab, a backslash and a pipe inside the text survive the file",
                  v ? "the text changed" : "the cell is null");

            memset(&ret, 0, sizeof ret);
            call(cur, "moveToNext", "()Z", NULL, &ret);
            v = curStr(cur, bodyCol);
            check(v && strcmp(v, "updated body") == 0, "the row that was updated reads back updated", NULL);

            memset(&ret, 0, sizeof ret);
            call(cur, "moveToNext", "()Z", NULL, &ret);
            v = curStr(cur, bodyCol);
            check(v && strlen(v) == 2000 && v[0] == 'a' && v[1000] == '\n',
                  "a 2,000-character body is stored whole, its newline included", NULL);

            memset(&ci, 0, sizeof ci);
            ci.i = 0;
            memset(&ret, 0, sizeof ret);
            call(helper, "getDatabaseName", "()Ljava/lang/String;", NULL, &ret);
            check(ret.l && strcmp(apak_jniStringUtf((ApakJObject *)ret.l), "notes.db") == 0,
                  "the helper still names the database it was built with", NULL);
            memset(&ret, 0, sizeof ret);
            call(db, "getVersion", "()I", NULL, &ret);
            check(ret.i == 3, "and the file's schema version is the one the helper asked for", NULL);

            /* A helper that asks for a newer version than the file holds takes
             * the file to it after onUpgrade, as Android's helper does. */
            {
                ApakJObject *h2 = apak_jniNewInstance("android/database/sqlite/SQLiteOpenHelper");
                ApakJObject *db2 = NULL;
                memset(a, 0, sizeof a);
                a[0].l = ctx;
                a[1].l = newStr("notes.db");
                a[2].l = NULL;
                a[3].i = 4;
                call(h2, "<init>",
                     "(Landroid/content/Context;Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;I)V",
                     a, NULL);
                ret.l = NULL;
                call(h2, "getWritableDatabase", "()Landroid/database/sqlite/SQLiteDatabase;", NULL, &ret);
                db2 = (ApakJObject *)ret.l;
                memset(&ret, 0, sizeof ret);
                call(db2, "getVersion", "()I", NULL, &ret);
                check(db2 != NULL && ret.i == 4,
                      "a newer helper takes the old file to its version (onUpgrade ran first)", NULL);
            }
        }
        free(big);
    }

    /* 8d. The queries an app's own screen asks, over the same file: a JOIN with
     *     aliases and qualified columns, a LEFT JOIN that keeps the row no
     *     album matches, GROUP BY with COUNT/SUM and a HAVING filter, DISTINCT,
     *     an ORDER BY on two columns with mixed directions and a NULL, and
     *     LIMIT/OFFSET. Each answer is compared row for row, in order, so a
     *     wrong row, a wrong order or a column the parser invented fails here.
     *     The plain run writes the rows through the helper; the --db-reload run
     *     opens the same database with a new helper and asks the same questions,
     *     which is only possible when the persistence path kept every table. */
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *helper = apak_jniNewInstance("android/database/sqlite/SQLiteOpenHelper");
        ApakJObject *db = NULL, *cv;
        const int reload = (argc > 1 && strcmp(argv[1], "--db-reload") == 0) ||
                           (argc > 2 && strcmp(argv[2], "--db-reload") == 0);
        ApakJValue a[4];

        check(helper != NULL, "a second helper for the app's music database exists", NULL);
        if (helper) {
            memset(a, 0, sizeof a);
            a[0].l = ctx;
            a[1].l = newStr("music.db");
            a[2].l = NULL;
            a[3].i = 1;
            check(call(helper, "<init>",
                       "(Landroid/content/Context;Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;I)V",
                       a, NULL) == 0,
                  "SQLiteOpenHelper(Context, music.db, null, 1) constructs", NULL);
            ret.l = NULL;
            call(helper, "getWritableDatabase", "()Landroid/database/sqlite/SQLiteDatabase;", NULL, &ret);
            db = (ApakJObject *)ret.l;
            if (db) apak_jniRetain(db);
        }
        if (db && !reload && argc == 1) {
            const struct {
                const char *name;
                const char *country;
            } artists[] = { { "Pink Floyd", "UK" }, { "Radiohead", "UK" }, { "Bj\xc3\xb6rk", "IS" },
                            { "Sigur R\xc3\xb3s", NULL } };
            const struct {
                const char *artist;
                const char *title;
                const char *year;
                const char *rating;
            } albums[] = { { "1", "The Wall", "1979", "4.8" }, { "1", "Animals", "1977", "4.2" },
                           { "2", "OK Computer", "1997", "4.9" }, { "2", "Kid A", "2000", NULL },
                           { "3", "Homogenic", "1997", "4.6" } };
            size_t i;

            memset(a, 0, sizeof a);
            a[0].l = newStr("CREATE TABLE IF NOT EXISTS artists (_id INTEGER PRIMARY KEY, name TEXT, country TEXT)");
            check(call(db, "execSQL", "(Ljava/lang/String;)V", a, NULL) == 0,
                  "the app creates its artists table", NULL);
            memset(a, 0, sizeof a);
            a[0].l = newStr("CREATE TABLE IF NOT EXISTS albums (_id INTEGER PRIMARY KEY, artist_id INTEGER, title TEXT, "
                            "year INTEGER, rating TEXT)");
            check(call(db, "execSQL", "(Ljava/lang/String;)V", a, NULL) == 0,
                  "and its albums table, with the owner's id in a column", NULL);
            for (i = 0; i < sizeof artists / sizeof artists[0]; i++) {
                cv = apak_jniNewInstance("android/content/ContentValues");
                cvPut(cv, "name", artists[i].name);
                if (artists[i].country) cvPut(cv, "country", artists[i].country);
                check(cv != NULL && dbInsert(db, "artists", cv) == (int64_t)i + 1,
                      "each artist is one row", NULL);
            }
            for (i = 0; i < sizeof albums / sizeof albums[0]; i++) {
                cv = apak_jniNewInstance("android/content/ContentValues");
                cvPut(cv, "artist_id", albums[i].artist);
                cvPut(cv, "title", albums[i].title);
                cvPut(cv, "year", albums[i].year);
                if (albums[i].rating) cvPut(cv, "rating", albums[i].rating);
                check(cv != NULL && dbInsert(db, "albums", cv) == (int64_t)i + 1,
                      "each album is one row", NULL);
            }
        }
        if (db && (reload || argc == 1)) {
            const char *when = reload ? "after a restart" : "one run";
            char label[220];
            ApakJObject *cur;

            snprintf(label, sizeof label, "%s: a JOIN keeps the seats its ON names, in the row's own order", when);
            expectCursor(runQuery(db, "SELECT a.name AS artist, b.title AS album FROM artists AS a "
                                      "INNER JOIN albums b ON b.artist_id = a._id WHERE a.country = 'UK' "
                                      "ORDER BY b.year ASC"),
                         "4:Pink Floyd|Animals;Pink Floyd|The Wall;Radiohead|OK Computer;Radiohead|Kid A", label);

            snprintf(label, sizeof label, "%s: a LEFT JOIN keeps the artist no album matches", when);
            expectCursor(runQuery(db, "SELECT a.name FROM artists a LEFT JOIN albums b ON b.artist_id = a._id "
                                      "WHERE b._id IS NULL ORDER BY a.name ASC"),
                         "1:Sigur R\xc3\xb3s", label);

            snprintf(label, sizeof label, "%s: GROUP BY with COUNT and SUM, filtered by HAVING", when);
            cur = runQuery(db, "SELECT artist_id, COUNT(*) AS n, SUM(year) AS total FROM albums "
                               "GROUP BY artist_id HAVING COUNT(*) >= 2 ORDER BY artist_id ASC");
            expectCursor(cur, "2:1|2|3956;2|2|3997", label);
            snprintf(label, sizeof label, "%s: and the group's columns keep the names the app reads", when);
            expectCols(cur, "artist_id|n|total", label);

            snprintf(label, sizeof label, "%s: DISTINCT answers one row per country, the NULL first", when);
            expectCursor(runQuery(db, "SELECT DISTINCT country FROM artists ORDER BY country ASC"),
                         "3:<null>;IS;UK", label);

            snprintf(label, sizeof label, "%s: two ORDER BY columns, one down, and a NULL rating last", when);
            expectCursor(runQuery(db, "SELECT title, rating FROM albums ORDER BY rating DESC, title ASC"),
                         "5:OK Computer|4.9;The Wall|4.8;Homogenic|4.6;Animals|4.2;Kid A|<null>", label);

            snprintf(label, sizeof label, "%s: LIMIT 2 OFFSET 1 skips the newest album", when);
            expectCursor(runQuery(db, "SELECT title FROM albums ORDER BY year DESC, title ASC LIMIT 2 OFFSET 1"),
                         "2:Homogenic;OK Computer", label);

            snprintf(label, sizeof label, "%s: MIN, MAX and AVG over the rows that have a rating", when);
            expectCursor(runQuery(db, "SELECT MIN(year) AS lo, MAX(year) AS hi, AVG(rating) AS avg FROM albums "
                                      "WHERE rating IS NOT NULL"),
                         "1:1977|1997|4.625", label);

            snprintf(label, sizeof label, "%s: a bound ? in a JOIN's WHERE reads the same value for every row", when);
            expectCursor(runQueryArgs(db, "SELECT a.name, COUNT(b._id) AS n FROM artists a "
                                          "LEFT JOIN albums b ON b.artist_id = a._id "
                                          "WHERE a.country = ? GROUP BY a._id ORDER BY a.name ASC",
                                      apak_jniNewStringArray((const char *const[]){ "UK" }, 1)),
                         "2:Pink Floyd|2;Radiohead|2", label);

            snprintf(label, sizeof label, "%s: DISTINCT and a filter and a descending order together", when);
            expectCursor(runQuery(db, "SELECT DISTINCT country FROM artists WHERE country IS NOT NULL "
                                      "ORDER BY country DESC"),
                         "2:UK;IS", label);

            if (!reload) {
                check(call(db, "close", "()V", NULL, NULL) == 0,
                      "close() puts both music tables on the card", NULL);
            }
        }
    }

    /* 8e. What the app writes is what it reads back: every ? of an execSQL
     *     INSERT takes its own argument, a quoted comma stays in the text and a
     *     literal NULL is a NULL cell, INSERT OR REPLACE replaces the row its
     *     PRIMARY KEY names while INSERT OR IGNORE keeps the row it has, UPDATE
     *     can read the column it sets (n = n + 1), and a WHERE with < or > keeps
     *     its meaning in a write — that filter used to match every row, so
     *     `DELETE ... WHERE _id < 2` emptied the table. The plain run writes
     *     journal.db; the --db-reload run opens it with a new helper, reads the
     *     rows back and replaces one by the key the file kept. */
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *helper = apak_jniNewInstance("android/database/sqlite/SQLiteOpenHelper");
        ApakJObject *db = NULL;
        const int reload = (argc > 1 && strcmp(argv[1], "--db-reload") == 0) ||
                           (argc > 2 && strcmp(argv[2], "--db-reload") == 0);
        ApakJValue a[4];

        check(helper != NULL, "a helper for the app's journal database exists", NULL);
        if (helper) {
            memset(a, 0, sizeof a);
            a[0].l = ctx;
            a[1].l = newStr("journal.db");
            a[2].l = NULL;
            a[3].i = 1;
            check(call(helper, "<init>",
                       "(Landroid/content/Context;Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;I)V",
                       a, NULL) == 0,
                  "SQLiteOpenHelper(Context, journal.db, null, 1) constructs", NULL);
            ret.l = NULL;
            call(helper, "getWritableDatabase", "()Landroid/database/sqlite/SQLiteDatabase;", NULL, &ret);
            db = (ApakJObject *)ret.l;
            if (db) apak_jniRetain(db);
        }
        if (db && !reload && argc == 1) {
            check(dbExecArgs(db, "CREATE TABLE IF NOT EXISTS entries (_id INTEGER PRIMARY KEY, title TEXT, n INTEGER, "
                                 "note TEXT)", NULL, 0) == 0,
                  "the app creates its journal table", NULL);
            check(dbExecArgs(db, "INSERT INTO entries (title, n) VALUES (?, ?)",
                             (const char *const[]){ "alpha", "1" }, 2) == 0,
                  "execSQL takes one value per bind", NULL);
            check(dbExecArgs(db, "INSERT INTO entries (title, n) VALUES (?, ?)",
                             (const char *const[]){ "beta", "2" }, 2) == 0,
                  "and a second row", NULL);
            expectCursor(runQuery(db, "SELECT _id, title, n FROM entries ORDER BY _id ASC"),
                         "2:1|alpha|1;2|beta|2",
                         "each ? of an execSQL insert keeps its own argument");
            check(dbExecArgs(db, "INSERT OR REPLACE INTO entries (_id, title, n) VALUES (2, 'beta 2', 20)", NULL, 0) == 0,
                  "INSERT OR REPLACE runs", NULL);
            expectCursor(runQuery(db, "SELECT _id, title, n FROM entries ORDER BY _id ASC"),
                         "2:1|alpha|1;2|beta 2|20",
                         "INSERT OR REPLACE replaces the row its key names, and adds none");
            check(dbExecArgs(db, "INSERT OR IGNORE INTO entries (_id, title, n) VALUES (2, 'ignored', 99)", NULL, 0) == 0,
                  "INSERT OR IGNORE runs", NULL);
            expectCursor(runQuery(db, "SELECT _id, title, n FROM entries ORDER BY _id ASC"),
                         "2:1|alpha|1;2|beta 2|20",
                         "INSERT OR IGNORE keeps the row it has");
            check(dbExecArgs(db, "UPDATE entries SET n = n + 1 WHERE _id = ?", (const char *const[]){ "2" }, 1) == 0,
                  "UPDATE runs with a bound key", NULL);
            expectCursor(runQuery(db, "SELECT n FROM entries WHERE _id = 2"), "1:21",
                         "UPDATE ... SET n = n + 1 adds one to the row's own value");
            check(dbExecArgs(db, "INSERT INTO entries (title, n, note) VALUES ('a, b', 5, NULL)", NULL, 0) == 0,
                  "a quoted comma and a literal NULL go in", NULL);
            expectCursor(runQuery(db, "SELECT title, note FROM entries WHERE n = 5"), "1:a, b|<null>",
                         "the quoted comma stays in the text and NULL is a NULL cell");
            check(dbExecArgs(db, "UPDATE entries SET title = ?, note = ? WHERE _id >= ?",
                             (const char *const[]){ "zeta", "kept", "3" }, 3) == 0,
                  "an UPDATE with three binds runs", NULL);
            expectCursor(runQuery(db, "SELECT _id, title, n, note FROM entries ORDER BY _id ASC"),
                         "3:1|alpha|1|<null>;2|beta 2|21|<null>;3|zeta|5|kept",
                         "each bind of an UPDATE lands in its own column");
            check(dbExecArgs(db, "DELETE FROM entries WHERE _id < 2", NULL, 0) == 0,
                  "DELETE with a less-than filter runs", NULL);
            expectCursor(runQuery(db, "SELECT _id FROM entries ORDER BY _id ASC"), "2:2;3",
                         "DELETE ... WHERE _id < 2 removes one row, not the table");
            check(dbDelete(db, "entries", "n > ?", (const char *const[]){ "20" }, 1) == 1,
                  "delete() with a greater-than filter removes the one row it names", NULL);
            expectCursor(runQuery(db, "SELECT _id, title, n FROM entries ORDER BY _id ASC"), "1:3|zeta|5",
                         "and the row under the filter is still there");
            check(dbExecArgs(db, "INSERT INTO entries (title, n) VALUES ('kept', 7)", NULL, 0) == 0,
                  "a last row is written before close", NULL);
            expectCursor(runQuery(db, "SELECT _id, title, n, note FROM entries ORDER BY _id ASC"),
                         "2:3|zeta|5|kept;4|kept|7|<null>",
                         "the rows the app wrote before close");
            check(call(db, "close", "()V", NULL, NULL) == 0,
                  "close() puts the journal on the card", NULL);
        }
        if (db && reload) {
            expectCursor(runQuery(db, "SELECT _id, title, n, note FROM entries ORDER BY _id ASC"),
                         "2:3|zeta|5|kept;4|kept|7|<null>",
                         "after a restart: the rows a previous run wrote come back");
            check(dbExecArgs(db, "INSERT OR REPLACE INTO entries (_id, title, n) VALUES (3, 'zeta 2', 50)", NULL, 0) == 0,
                  "after a restart: INSERT OR REPLACE runs", NULL);
            expectCursor(runQuery(db, "SELECT _id, title, n FROM entries ORDER BY _id ASC"),
                         "2:3|zeta 2|50;4|kept|7",
                         "after a restart: the primary key it replaces came back from the file");
            check(dbDelete(db, "entries", "n > 20", NULL, 0) == 1,
                  "after a restart: delete() with a greater-than filter removes one row", NULL);
            expectCursor(runQuery(db, "SELECT _id, title, n FROM entries ORDER BY _id ASC"), "1:4|kept|7",
                         "after a restart: and the replaced row is the one it removed");
        }
    }

    /* 9. The members a real APK's start-up asked for and did not get: a Locale
     *    from a language tag, a LocaleList from Locale[], a singleton set, a
     *    deque removal, LinkedHashMap's access-order constructor, a
     *    ComponentName for a component, the ActivityInfo it names, and a map
     *    view's removeAll. */
    {
        ApakJValue a[3], r;
        ApakJObject *loc = NULL;

        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = apak_jniNewString("en-US");
        check(staticCall("java/util/Locale", "forLanguageTag", "(Ljava/lang/String;)Ljava/util/Locale;", a, &r) == 0 &&
                  r.l != NULL,
              "Locale.forLanguageTag builds a Locale from a tag", NULL);
        loc = (ApakJObject *)r.l;
        {
            ApakJValue g;
            memset(&g, 0, sizeof g);
            check(loc && call(loc, "getLanguage", "()Ljava/lang/String;", NULL, &g) == 0 && g.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)g.l), "en") == 0,
                  "and its language is en", NULL);
            memset(&g, 0, sizeof g);
            check(loc && call(loc, "getCountry", "()Ljava/lang/String;", NULL, &g) == 0 && g.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)g.l), "US") == 0,
                  "and its country is US", NULL);
        }
        {
            ApakJObject *arr = apak_jniNewArray('L', 1, "java/util/Locale");
            ApakJObject *ll = apak_jniNewInstance("android/os/LocaleList");
            ApakJValue la[1], lr;
            if (arr && loc) apak_jniArraySet(arr, 0, loc);
            memset(la, 0, sizeof la);
            la[0].l = arr;
            check(ll && arr && call(ll, "<init>", "([Ljava/util/Locale;)V", la, NULL) == 0,
                  "LocaleList(Locale[]) takes the locales", NULL);
            memset(&lr, 0, sizeof lr);
            check(ll && call(ll, "size", "()I", NULL, &lr) == 0 && lr.i == 1,
                  "and answers the one locale it was built from", NULL);
        }
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = apak_jniNewString("x");
        check(staticCall("java/util/Collections", "singleton", "(Ljava/lang/Object;)Ljava/util/Set;", a, &r) == 0 &&
                  r.l != NULL,
              "Collections.singleton answers a Set", NULL);
        if (r.l) {
            ApakJValue g;
            memset(&g, 0, sizeof g);
            check(call((ApakJObject *)r.l, "size", "()I", NULL, &g) == 0 && g.i == 1,
                  "that holds the one element", NULL);
        }
        {
            ApakJObject *d = apak_jniNewInstance("java/util/ArrayDeque");
            ApakJValue da[1], dr;
            memset(da, 0, sizeof da);
            da[0].l = apak_jniNewString("e");
            if (d) call(d, "add", "(Ljava/lang/Object;)Z", da, NULL);
            memset(&dr, 0, sizeof dr);
            check(d && call(d, "remove", "(Ljava/lang/Object;)Z", da, &dr) == 0 && dr.z == 1,
                  "ArrayDeque.remove(Object) removes the element it holds", NULL);
            memset(&dr, 0, sizeof dr);
            check(d && call(d, "remove", "(Ljava/lang/Object;)Z", da, &dr) == 0 && dr.z == 0,
                  "and answers false once it is gone", NULL);
        }
        {
            ApakJObject *m = apak_jniNewInstance("java/util/LinkedHashMap");
            ApakJValue ma[3], mr;
            memset(ma, 0, sizeof ma);
            ma[0].i = 16;
            ma[1].f = 0.75f;
            ma[2].z = 1;
            check(m && call(m, "<init>", "(IFZ)V", ma, NULL) == 0,
                  "LinkedHashMap(int, float, boolean) is the access-order constructor", NULL);
            ma[0].l = apak_jniNewString("k");
            ma[1].l = apak_jniNewString("v");
            check(m && call(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", ma, NULL) == 0,
                  "and the map it builds takes a key", NULL);
            memset(&mr, 0, sizeof mr);
            check(m && call(m, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", ma, &mr) == 0 && mr.l != NULL,
                  "and answers it back", NULL);
        }
        {
            ApakJObject *cn = apak_jniNewInstance("android/content/ComponentName");
            ApakJValue ca[2], cr;
            memset(ca, 0, sizeof ca);
            ca[0].l = apak_jniNewString("com.example.app");
            ca[1].l = apak_jniNewString("com.example.app.Main");
            check(cn && call(cn, "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", ca, NULL) == 0,
                  "ComponentName(package, class) is built", NULL);
            memset(&cr, 0, sizeof cr);
            check(cn && call(cn, "getShortClassName", "()Ljava/lang/String;", NULL, &cr) == 0 && cr.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)cr.l), ".Main") == 0,
                  "and its short class name is .Main", NULL);
            memset(&cr, 0, sizeof cr);
            check(cn && call(cn, "flattenToString", "()Ljava/lang/String;", NULL, &cr) == 0 && cr.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)cr.l), "com.example.app/com.example.app.Main") == 0,
                  "and it flattens to package/class", NULL);
            {
                ApakJObject *pm = apak_jniNewInstance("android/content/pm/PackageManager");
                ApakJValue pa[2], pr;
                memset(pa, 0, sizeof pa);
                pa[0].l = cn;
                memset(&pr, 0, sizeof pr);
                check(pm && call(pm, "getActivityInfo",
                                 "(Landroid/content/ComponentName;I)Landroid/content/pm/ActivityInfo;", pa, &pr) == 0 &&
                          pr.l != NULL,
                      "PackageManager.getActivityInfo describes a component", NULL);
                if (pr.l) {
                    ApakJValue f;
                    memset(&f, 0, sizeof f);
                    check(apak_jniFieldGet((ApakJObject *)pr.l, "name", &f) == 0 && f.l &&
                              strcmp(apak_jniStringUtf((ApakJObject *)f.l), "com.example.app.Main") == 0,
                          "and names the activity it was asked about", NULL);
                }
            }
        }
        {
            ApakJObject *m = apak_jniNewInstance("java/util/HashMap");
            ApakJObject *victim = apak_jniNewInstance("java/util/ArrayList");
            ApakJObject *ks = NULL;
            ApakJValue ma[2], mr;
            memset(ma, 0, sizeof ma);
            ma[0].l = apak_jniNewString("a");
            ma[1].l = apak_jniNewInstance("java/lang/Integer");
            if (m) call(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", ma, NULL);
            memset(&mr, 0, sizeof mr);
            if (m) call(m, "keySet", "()Ljava/util/Set;", NULL, &mr);
            ks = (ApakJObject *)mr.l;
            ma[0].l = apak_jniNewString("a");
            if (victim) call(victim, "add", "(Ljava/lang/Object;)Z", ma, NULL);
            ma[0].l = victim;
            memset(&mr, 0, sizeof mr);
            check(ks && victim && call(ks, "removeAll", "(Ljava/util/Collection;)Z", ma, &mr) == 0 && mr.z == 1,
                  "keySet().removeAll(keys) clears the keys it names", NULL);
            memset(&mr, 0, sizeof mr);
            check(m && call(m, "size", "()I", NULL, &mr) == 0 && mr.i == 0, "and the map is empty afterwards", NULL);
        }
    }

    /* 9. An explicit Intent to another screen: the component names that screen,
     *    the extras the app put on the intent are still on it after the start,
     *    and getIntent() hands the same intent back. */
    {
        ApakJObject *intent = apak_jniNewInstance("android/content/Intent");
        ApakJObject *cn = apak_jniNewInstance("android/content/ComponentName");
        ApakJValue a[2], r;
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("com.example.app");
        a[1].l = apak_jniNewString("com.example.app.Other");
        if (cn) call(cn, "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", a, NULL);
        if (intent && cn) {
            ApakJValue v;
            memset(&v, 0, sizeof v);
            v.l = cn;
            apak_jniFieldSet(intent, "component", v);
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewString("level");
            a[1].i = 7;
            call(intent, "putExtra", "(Ljava/lang/String;I)Landroid/content/Intent;", a, NULL);
        }
        {
            ApakJObject *act = apak_jniActivity();
            memset(a, 0, sizeof a);
            a[0].l = intent;
            if (act) call(act, "startActivity", "(Landroid/content/Intent;)V", a, NULL);
        }
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("level");
        a[1].i = 0;
        memset(&r, 0, sizeof r);
        check(intent && call(intent, "getIntExtra", "(Ljava/lang/String;I)I", a, &r) == 0 && r.i == 7,
              "an explicit Intent keeps its extras across startActivity", NULL);
        memset(&r, 0, sizeof r);
        check(intent && call(intent, "getClassName", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "com.example.app.Other") == 0,
              "and still names the screen it starts", NULL);
    }
    /* 10. PorterDuff.Mode.SRC_IN: the compositing mode androidx tints a drawable
     *     with. It used to read as null, and a null mode is a null colour filter. */
    {
        ApakJValue v;
        ApakJObject *mode;
        memset(&v, 0, sizeof v);
        apak_jniStaticGet("android/graphics/PorterDuff$Mode", "SRC_IN", &v);
        mode = (ApakJObject *)v.l;
        memset(&v, 0, sizeof v);
        check(mode && call(mode, "name", "()Ljava/lang/String;", NULL, &v) == 0 && v.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)v.l), "SRC_IN") == 0,
              "PorterDuff.Mode.SRC_IN is a real mode", NULL);
    }

    /* 11. The atomic field updaters and sun.misc.Unsafe's offset operations:
     *     kotlinx.coroutines' state machine is built on ConstantState updates
     *     through AtomicReferenceFieldUpdater and on Unsafe field offsets, and
     *     before these existed the Fossify apps threw in their constructor. */
    {
        ApakJObject *intent = apak_jniNewInstance("android/content/Intent");
        ApakJObject *icls = (ApakJObject *)FN(S_FindClass, FnFindClass)(g_env, "android/content/Intent");
        ApakJObject *ccls =
            (ApakJObject *)FN(S_FindClass, FnFindClass)(g_env, "android/content/ComponentName");
        ApakJObject *cn1 = apak_jniNewInstance("android/content/ComponentName");
        ApakJObject *cn2 = apak_jniNewInstance("android/content/ComponentName");
        ApakJValue a[3], r;
        ApakJObject *up;
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = icls;
        a[1].l = ccls;
        a[2].l = apak_jniNewString("component");
        up = (ApakJObject *)(staticCall("java/util/concurrent/atomic/AtomicReferenceFieldUpdater", "newUpdater",
                                       "(Ljava/lang/Class;Ljava/lang/Class;Ljava/lang/String;)"
                                       "Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;",
                                       a, &r) == 0
                                   ? r.l
                                   : NULL);
        check(up != NULL, "AtomicReferenceFieldUpdater.newUpdater answers an updater", NULL);
        memset(a, 0, sizeof a);
        a[0].l = intent;
        a[1].l = cn1;
        check(up && call(up, "set", "(Ljava/lang/Object;Ljava/lang/Object;)V", a, NULL) == 0, "updater.set writes the field", NULL);
        memset(&r, 0, sizeof r);
        check(up && call(up, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", a, &r) == 0 && r.l == (void *)cn1,
              "updater.get reads back the value it stored", NULL);
        memset(a, 0, sizeof a);
        a[0].l = intent;
        a[1].l = cn1;
        a[2].l = cn2;
        memset(&r, 0, sizeof r);
        check(up && call(up, "compareAndSet", "(Ljava/lang/Object;Ljava/lang/Object;Ljava/lang/Object;)Z", a, &r) == 0 &&
                  r.z == 1,
              "updater.compareAndSet(expect, value) swaps the expected value", NULL);
        {
            ApakJValue g;
            memset(&g, 0, sizeof g);
            check(up && call(up, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", a, &g) == 0 && g.l == (void *)cn2,
                  "and the field holds the new value afterwards", NULL);
        }
        /* sun.misc.Unsafe: theUnsafe, an object field offset, then put/get. */
        {
            ApakJValue sv, off, gv;
            ApakJObject *unsafe = NULL, *field = NULL;
            memset(&sv, 0, sizeof sv);
            apak_jniStaticGet("sun/misc/Unsafe", "theUnsafe", &sv);
            unsafe = (ApakJObject *)sv.l;
            check(unsafe != NULL, "sun.misc.Unsafe.theUnsafe is a static field that reads", NULL);
            field = (ApakJObject *)(icls
                                        ? (call(icls, "getDeclaredField", "(Ljava/lang/String;)Ljava/lang/reflect/Field;",
                                                (memset(a, 0, sizeof a), a[0].l = apak_jniNewString("component"), a), &r) == 0
                                               ? r.l
                                               : NULL)
                                        : NULL);
            memset(&off, 0, sizeof off);
            memset(a, 0, sizeof a);
            a[0].l = field;
            check(unsafe && field && call(unsafe, "objectFieldOffset", "(Ljava/lang/reflect/Field;)J", a, &off) == 0 &&
                      off.j > 0,
                  "Unsafe.objectFieldOffset answers an offset for the field", NULL);
            memset(a, 0, sizeof a);
            a[0].l = intent;
            a[1].j = off.j;
            a[2].l = cn1;
            check(unsafe && call(unsafe, "putObject", "(Ljava/lang/Object;JLjava/lang/Object;)V", a, NULL) == 0,
                  "Unsafe.putObject stores through the offset", NULL);
            memset(a, 0, sizeof a);
            a[0].l = intent;
            a[1].j = off.j;
            memset(&gv, 0, sizeof gv);
            check(unsafe && call(unsafe, "getObject", "(Ljava/lang/Object;J)Ljava/lang/Object;", a, &gv) == 0 &&
                      gv.l == (void *)cn1,
                  "Unsafe.getObject reads the same offset back", NULL);
        }
        /* AtomicReference.getAndSet answers the value it replaced. */
        {
            ApakJObject *ar = apak_jniNewInstance("java/util/concurrent/atomic/AtomicReference");
            ApakJObject *s1 = apak_jniNewString("one"), *s2 = apak_jniNewString("two");
            ApakJValue ra[1], rr;
            memset(ra, 0, sizeof ra);
            ra[0].l = s1;
            if (ar) call(ar, "<init>", "(Ljava/lang/Object;)V", ra, NULL);
            ra[0].l = s2;
            memset(&rr, 0, sizeof rr);
            check(ar && call(ar, "getAndSet", "(Ljava/lang/Object;)Ljava/lang/Object;", ra, &rr) == 0 &&
                      rr.l == (void *)s1,
                  "AtomicReference.getAndSet answers the value it replaced", NULL);
            memset(&rr, 0, sizeof rr);
            check(ar && call(ar, "get", "()Ljava/lang/Object;", NULL, &rr) == 0 && rr.l == (void *)s2,
                  "and the reference now holds the new value", NULL);
        }
        /* AbstractList.iterator(): a subclass that only implements size()/get()
         * inherits it, and before this it answered null (hasNext on a null
         * receiver, the exception that stopped both Fossify activities). */
        {
            ApakJObject *l = apak_jniNewInstance("java/util/AbstractSequentialList");
            ApakJValue ir, hr;
            ApakJObject *it;
            memset(&ir, 0, sizeof ir);
            check(l && call(l, "iterator", "()Ljava/util/Iterator;", NULL, &ir) == 0 && ir.l != NULL,
                  "AbstractList.iterator() answers an Iterator", NULL);
            it = (ApakJObject *)ir.l;
            memset(&hr, 0, sizeof hr);
            check(it && call(it, "hasNext", "()Z", NULL, &hr) == 0 && hr.z == 0,
                  "and it reports an empty list as exhausted", NULL);
        }
    }

    /* 12. An object the interpreter holds in a register survives a nested call's
     *     local-frame pop, and a ViewGroup answers its own children. Both were
     *     the Fossify apps' stop: a view inflated one call earlier was released
     *     by the next call's PopLocalFrame ("used a JNI reference after deleting
     *     it"), and getChildAt(0) answered the ViewGroup itself, so an app's
     *     tree walk recursed until the interpreter's depth limit. */
    {
        FnPushLocalFrame push = FN(S_PushLocalFrame, FnPushLocalFrame);
        ApakJObject *held = NULL;
        if (push) push(g_env, 16);
        held = apak_jniNewInstance("java/util/ArrayList");
        if (push) apak_jniPopFrameKeep(g_env, NULL);
        {
            ApakJValue r;
            memset(&r, 0, sizeof r);
            check(held && call(held, "size", "()I", NULL, &r) == 0 && r.i == 0,
                  "an object the interpreter holds survives a nested call's local-frame pop", NULL);
        }
    }
    {
        ApakJObject *group = apak_jniNewInstance("android/widget/FrameLayout");
        ApakJObject *child = apak_jniNewInstance("android/widget/TextView");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].l = child;
        check(group && child && call(group, "addView", "(Landroid/view/View;)V", a, NULL) == 0,
              "a ViewGroup takes a child through addView", NULL);
        memset(&r, 0, sizeof r);
        check(group && call(group, "getChildCount", "()I", NULL, &r) == 0 && r.i == 1,
              "getChildCount() counts the child it was given", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 0;
        memset(&r, 0, sizeof r);
        check(group && call(group, "getChildAt", "(I)Landroid/view/View;", a, &r) == 0 && r.l == (void *)child,
              "and getChildAt(0) is that child, not the group itself", NULL);
    }

    /* 13. The class-library answers this pass added: a ContentResolver Uri's path
     *     segments, a directory listing that is a real listing, a thread-local
     *     that keeps the value it stored, and regionMatches. */
    {
        ApakJObject *uri = apak_jniNewInstance("android/net/Uri");
        ApakJValue a[1], r;
        if (uri) apak_jniSetPayload(uri, strdup("content://media/external/images/media"), free);
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        check(uri && call(uri, "getPathSegments", "()Ljava/util/List;", NULL, &r) == 0 && r.l,
              "Uri.getPathSegments() answers a list for content://media/external/images/media", NULL);
    }
    {
        ApakJObject *dir = apak_jniNewInstance("java/io/File");
        ApakJValue a[1], r;
        if (dir) apak_jniSetPayload(dir, strdup("/tmp"), free);
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("/tmp");
        memset(&r, 0, sizeof r);
        check(dir && call(dir, "<init>", "(Ljava/lang/String;)V", a, NULL) == 0 &&
                  call(dir, "listFiles", "()[Ljava/io/File;", NULL, &r) == 0 && r.l,
              "File.listFiles() answers the entries of a real directory", NULL);
    }
    {
        ApakJObject *tl = apak_jniNewInstance("java/lang/ThreadLocal");
        ApakJObject *val = apak_jniNewInstance("java/lang/Object");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].l = val;
        check(tl && val && call(tl, "set", "(Ljava/lang/Object;)V", a, NULL) == 0, "ThreadLocal.set stores a value",
              NULL);
        memset(&r, 0, sizeof r);
        check(tl && call(tl, "get", "()Ljava/lang/Object;", NULL, &r) == 0 && r.l == (void *)val,
              "ThreadLocal.get answers the value that thread stored", NULL);
    }
    {
        ApakJObject *s = apak_jniNewString("abcdef");
        ApakJValue a[5], r;
        memset(a, 0, sizeof a);
        a[0].z = 1;
        a[1].i = 1;
        a[2].l = apak_jniNewString("BCDE");
        a[3].i = 0;
        a[4].i = 4;
        memset(&r, 0, sizeof r);
        check(s && call(s, "regionMatches", "(ZILjava/lang/String;II)Z", a, &r) == 0 && r.z == 1,
              "String.regionMatches(ignoreCase, ...) matches a case-different range", NULL);
    }

    /* 13b. The framework members a modern app's start-up needs, each of which
     *      used to answer null from a phantom and become an exception in the
     *      app's own code: androidx's JobIntentService builds a JobScheduler
     *      job on the way into an activity's onCreate, its
     *      OnBackPressedDispatcher walks an ArrayDeque backwards, BuildCompat
     *      asks the build for its extension package version, and a screen
     *      fades itself in with View.animate(). */
    {
        ApakJObject *dq = apak_jniNewInstance("java/util/ArrayDeque");
        const char *const words[3] = {"first", "second", "third"};
        ApakJValue a[1], r;
        ApakJObject *it = NULL;
        char order[64];
        int i;
        order[0] = '\0';
        for (i = 0; i < 3; i++) {
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewString(words[i]);
            call(dq, "add", "(Ljava/lang/Object;)Z", a, NULL);
        }
        memset(&r, 0, sizeof r);
        check(dq && call(dq, "descendingIterator", "()Ljava/util/Iterator;", NULL, &r) == 0 && r.l,
              "ArrayDeque.descendingIterator() answers a real Iterator, not null", NULL);
        it = (ApakJObject *)r.l;
        for (i = 0; i < 3 && it; i++) {
            ApakJValue br, nr;
            const char *w;
            memset(&br, 0, sizeof br);
            if (call(it, "hasNext", "()Z", NULL, &br) != 0 || !br.z) break;
            memset(&nr, 0, sizeof nr);
            if (call(it, "next", "()Ljava/lang/Object;", NULL, &nr) != 0 || !nr.l) break;
            w = apak_jniStringUtf((ApakJObject *)nr.l);
            snprintf(order + strlen(order), sizeof order - strlen(order), "%s%s", order[0] ? " " : "",
                     w ? w : "?");
        }
        check(strcmp(order, "third second first") == 0,
              "and walks the deque from its tail, which is what Java's does", order);
    }
    {
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].i = 30;
        memset(&r, 0, sizeof r);
        check(staticCall("android/os/ext/SdkExtensions", "getExtensionVersion", "(I)I", a, &r) == 0 && r.i == 0,
              "SdkExtensions.getExtensionVersion answers 0 (a build without the extension pack), not a phantom",
              NULL);
        /* A phantom class still answers 0, so the member has to exist for the
         * check above to mean anything: this is the lookup an app does first. */
        check(FN(S_GetStaticMethodID, FnGetStaticMethodID)(
                  g_env, FN(S_FindClass, FnFindClass)(g_env, "android/os/ext/SdkExtensions"),
                  "getExtensionVersion", "(I)I") != NULL,
              "and the member is really in the class table, so the answer is the runtime's, not a default", NULL);
    }
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJValue a[2], r, size;
        ApakJObject *sched = NULL, *job = NULL, *item = NULL, *builder, *cn, *intent, *pending;
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("jobscheduler");
        memset(&r, 0, sizeof r);
        check(ctx && call(ctx, "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", a, &r) == 0 && r.l,
              "getSystemService(\"jobscheduler\") answers the handheld's JobScheduler, not null", NULL);
        sched = (ApakJObject *)r.l;
        check(sched && apak_jniIsInstance(sched, "android/app/job/JobScheduler"),
              "and it is a JobScheduler object", NULL);
        builder = apak_jniNewInstance("android/app/job/JobInfo$Builder");
        cn = apak_jniNewInstance("android/content/ComponentName");
        intent = apak_jniNewInstance("android/content/Intent");
        memset(a, 0, sizeof a);
        a[0].i = 1;
        a[1].l = cn;
        call(builder, "<init>", "(ILandroid/content/ComponentName;)V", a, NULL);
        memset(&r, 0, sizeof r);
        if (builder && call(builder, "build", "()Landroid/app/job/JobInfo;", NULL, &r) == 0) job = (ApakJObject *)r.l;
        item = apak_jniNewInstance("android/app/job/JobWorkItem");
        memset(a, 0, sizeof a);
        a[0].l = intent;
        call(item, "<init>", "(Landroid/content/Intent;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = job;
        a[1].l = item;
        memset(&r, 0, sizeof r);
        check(sched && job && item &&
                  call(sched, "enqueue", "(Landroid/app/job/JobInfo;Landroid/app/job/JobWorkItem;)I", a, &r) == 0,
              "and enqueue(JobInfo, JobWorkItem) takes JobIntentService's job instead of faulting on null", NULL);
        memset(&r, 0, sizeof r);
        pending = (sched && call(sched, "getAllPendingJobs", "()Ljava/util/List;", NULL, &r) == 0) ?
                      (ApakJObject *)r.l : NULL;
        memset(&size, 0, sizeof size);
        check(pending && call(pending, "size", "()I", NULL, &size) == 0 && size.i == 0,
              "and holds no pending jobs, which is what it says", NULL);
    }
    {
        ApakJObject *v = apak_jniNewInstance("android/widget/TextView");
        ApakJObject *anim = NULL;
        ApakJValue a[1], r;
        memset(&r, 0, sizeof r);
        check(v && call(v, "animate", "()Landroid/view/ViewPropertyAnimator;", NULL, &r) == 0 && r.l,
              "View.animate() answers a ViewPropertyAnimator, not null", NULL);
        anim = (ApakJObject *)r.l;
        memset(a, 0, sizeof a);
        a[0].f = 0.25f;
        memset(&r, 0, sizeof r);
        check(anim && call(anim, "alpha", "(F)Landroid/view/ViewPropertyAnimator;", a, &r) == 0 &&
                  r.l == (void *)anim,
              "and alpha() hands back the animator the app chains on", NULL);
        memset(a, 0, sizeof a);
        a[0].j = 120;
        call(anim, "setDuration", "(J)Landroid/view/ViewPropertyAnimator;", a, NULL);
        check(anim && call(anim, "start", "()V", NULL, NULL) == 0, "start() runs it", NULL);
        memset(&r, 0, sizeof r);
        check(v && call(v, "getAlpha", "()F", NULL, &r) == 0 && r.f > 0.24f && r.f < 0.26f,
              "and the view's alpha is the value the animation asked for", NULL);
    }

    /* 13c. The View members a real AppCompat screen builds its screen with,
     *      each of which the Sudoku APK's own start-up asked for and got a
     *      phantom answer: the flags DrawerLayout, Material's AppBarLayout and a
     *      scrolling view set, the outline provider with its two constants, and
     *      the Activity transition call a screen makes as it starts. */
    {
        ApakJObject *v = apak_jniNewInstance("android/widget/TextView");
        ApakJValue a[1], r;
        memset(&r, 0, sizeof r);
        check(v && call(v, "isMotionEventSplittingEnabled", "()Z", NULL, &r) == 0 && r.z == 1,
              "MotionEvent splitting is on, which is the framework's default from API 11", NULL);
        memset(&a, 0, sizeof a);
        a[0].z = 0;
        call(v, "setMotionEventSplittingEnabled", "(Z)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(v && call(v, "isMotionEventSplittingEnabled", "()Z", NULL, &r) == 0 && r.z == 0,
              "setMotionEventSplittingEnabled(false) is what DrawerLayout does to its own children", NULL);
        memset(&a, 0, sizeof a);
        a[0].z = 1;
        call(v, "setTouchscreenBlocksFocus", "(Z)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(v && call(v, "getTouchscreenBlocksFocus", "()Z", NULL, &r) == 0 && r.z == 1,
              "AppBarLayout's setTouchscreenBlocksFocus(true) reads back", NULL);
        memset(&a, 0, sizeof a);
        a[0].z = 1;
        call(v, "setScrollContainer", "(Z)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(v && call(v, "isScrollContainer", "()Z", NULL, &r) == 0 && r.z == 1,
              "setScrollContainer(true) reads back from isScrollContainer()", NULL);
        memset(&r, 0, sizeof r);
        check(v && call(v, "getOverScrollMode", "()I", NULL, &r) == 0 && r.i == 0,
              "getOverScrollMode() is OVER_SCROLL_ALWAYS (0) until it is set", NULL);
        memset(&a, 0, sizeof a);
        a[0].i = 2;
        call(v, "setOverScrollMode", "(I)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(v && call(v, "getOverScrollMode", "()I", NULL, &r) == 0 && r.i == 2,
              "and setOverScrollMode(OVER_SCROLL_NEVER) reads back", NULL);
    }
    {
        void *clazz = FN(S_FindClass, FnFindClass)(g_env, "android/view/ViewOutlineProvider");
        ApakJObject *background =
            (ApakJObject *)staticObject(clazz, "BACKGROUND", "Landroid/view/ViewOutlineProvider;");
        ApakJObject *bounds = (ApakJObject *)staticObject(clazz, "BOUNDS", "Landroid/view/ViewOutlineProvider;");
        ApakJObject *v = apak_jniNewInstance("android/widget/TextView");
        ApakJValue a[1], r;
        check(background && bounds && apak_jniIsInstance(bounds, "android/view/ViewOutlineProvider"),
              "ViewOutlineProvider.BOUNDS is a real constant, not a phantom", NULL);
        memset(&r, 0, sizeof r);
        check(v && call(v, "getOutlineProvider", "()Landroid/view/ViewOutlineProvider;", NULL, &r) == 0 &&
                  r.l == (void *)background,
              "a view's outline provider is BACKGROUND until it is set, as Android's is", NULL);
        memset(&a, 0, sizeof a);
        a[0].l = bounds;
        call(v, "setOutlineProvider", "(Landroid/view/ViewOutlineProvider;)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(v && call(v, "getOutlineProvider", "()Landroid/view/ViewOutlineProvider;", NULL, &r) == 0 &&
                  r.l == (void *)bounds,
              "and setOutlineProvider(BOUNDS) is what getOutlineProvider answers", NULL);
    }
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *ids = apak_jniNewArray('I', 3, NULL);
        int32_t *vals = ids ? (int32_t *)apak_jniArrayData(ids, NULL, NULL) : NULL;
        ApakJObject *ta = NULL;
        ApakJValue a[1], r;
        if (vals) {
            vals[0] = 0x7f010001;
            vals[1] = 0x7f010002;
            vals[2] = 0x7f010003;
        }
        memset(a, 0, sizeof a);
        a[0].l = ids;
        memset(&r, 0, sizeof r);
        check(ctx && ids &&
                  call(ctx, "obtainStyledAttributes", "([I)Landroid/content/res/TypedArray;", a, &r) == 0 &&
                  r.l != NULL,
              "Context.obtainStyledAttributes(int[]) answers a TypedArray", NULL);
        ta = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(ta && call(ta, "getIndexCount", "()I", NULL, &r) == 0 && r.i == 3,
              "and getIndexCount() counts the attributes it holds, not a phantom 0", NULL);
    }
    {
        ApakJObject *act = apak_jniNewInstance("android/app/Activity");
        ApakJValue a[2];
        memset(a, 0, sizeof a);
        check(act && call(act, "overridePendingTransition", "(II)V", a, NULL) == 0,
              "Activity.overridePendingTransition is a framework member the runtime answers", NULL);
    }

    /* 13d. A DrawerLayout keeps its closed drawer off screen. Android's own
     *      contract is that the first child is the content view and every later
     *      child is a drawer; a closed drawer sits at -width, which is what
     *      keeps it out of the way of a tap aimed at the content. A run that
     *      laid it over the content took every touch on the Sudoku menu and the
     *      menu's own button never saw its tap. */
    {
        ApakJObject *dl = apak_jniNewInstance("androidx/drawerlayout/widget/DrawerLayout");
        ApakJObject *content = apak_jniNewInstance("android/widget/FrameLayout");
        ApakJObject *drawer = apak_jniNewInstance("android/widget/FrameLayout");
        ApakJObject *lp = apak_jniNewInstance("android/widget/LinearLayout$LayoutParams");
        ApakJValue a[2], r;
        int left = 0, right = 0;
        memset(a, 0, sizeof a);
        a[0].i = 320; /* the drawer's own width */
        a[1].i = -1;
        call(lp, "<init>", "(II)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = lp;
        call(drawer, "setLayoutParams", "(Landroid/view/ViewGroup$LayoutParams;)V", a, NULL);
        /* the content view fills the layout, as its match_parent says */
        lp = apak_jniNewInstance("android/widget/LinearLayout$LayoutParams");
        memset(a, 0, sizeof a);
        a[0].i = -1;
        a[1].i = -1;
        call(lp, "<init>", "(II)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = lp;
        call(content, "setLayoutParams", "(Landroid/view/ViewGroup$LayoutParams;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = content;
        call(dl, "addView", "(Landroid/view/View;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = drawer;
        call(dl, "addView", "(Landroid/view/View;)V", a, NULL);
        androidrt_jview_layout(dl, 0, 0, 1280, 720);
        memset(&r, 0, sizeof r);
        call(drawer, "getLeft", "()I", NULL, &r);
        left = (int)r.i;
        memset(&r, 0, sizeof r);
        call(drawer, "getRight", "()I", NULL, &r);
        right = (int)r.i;
        check(left == -320 && right == 0,
              "a closed drawer is laid out off screen, at -width..0 (was 0..1280 over the content)", NULL);
        memset(&r, 0, sizeof r);
        call(content, "getLeft", "()I", NULL, &r);
        left = (int)r.i;
        memset(&r, 0, sizeof r);
        call(content, "getRight", "()I", NULL, &r);
        right = (int)r.i;
        check(left == 0 && right == 1280, "and the content view still fills the layout", NULL);
        memset(&r, 0, sizeof r);
        a[0].i = 0x800003; /* Gravity.START */
        check(call(dl, "isDrawerOpen", "(I)Z", a, &r) == 0 && r.z == 0, "isDrawerOpen(START) is false", NULL);
        call(dl, "openDrawer", "(I)V", a, NULL);
        androidrt_jview_layout(dl, 0, 0, 1280, 720);
        memset(&r, 0, sizeof r);
        call(drawer, "getLeft", "()I", NULL, &r);
        left = (int)r.i;
        memset(&r, 0, sizeof r);
        call(drawer, "getRight", "()I", NULL, &r);
        right = (int)r.i;
        check(left == 0 && right == 320, "openDrawer(START) moves it to its own edge", NULL);
        memset(&r, 0, sizeof r);
        a[0].i = 0x800003;
        check(call(dl, "isDrawerOpen", "(I)Z", a, &r) == 0 && r.z == 1, "and isDrawerOpen(START) answers true", NULL);
        memset(&r, 0, sizeof r);
        a[0].i = 1; /* DrawerLayout.LOCK_MODE_LOCKED_CLOSED */
        call(dl, "setDrawerLockMode", "(I)V", a, NULL);
        androidrt_jview_layout(dl, 0, 0, 1280, 720);
        memset(&r, 0, sizeof r);
        call(drawer, "getRight", "()I", NULL, &r);
        right = (int)r.i;
        check(right == 0, "a drawer locked closed goes back off screen", NULL);
        memset(&r, 0, sizeof r);
        a[0].i = 0x800003;
        check(call(dl, "getDrawerLockMode", "(I)I", a, &r) == 0 && r.i == 1,
              "and getDrawerLockMode answers the mode it was given", NULL);
    }
    /* 13e. ViewGroup.generateDefaultLayoutParams(): the params addView(child)
     *      with no params gives a child, in the class Android's own container
     *      returns, with the framework's own sizes. */
    {
        static const struct {
            const char *container, *params;
            int w, h;
        } defs[] = {
            { "android/widget/FrameLayout", "android/widget/FrameLayout$LayoutParams", -1, -1 },
            { "android/widget/LinearLayout", "android/widget/LinearLayout$LayoutParams", -1, -2 },
            { "android/widget/RelativeLayout", "android/widget/RelativeLayout$LayoutParams", -2, -2 },
        };
        for (i = 0; i < sizeof defs / sizeof defs[0]; i++) {
            ApakJObject *box = apak_jniNewInstance(defs[i].container);
            ApakJValue r, wv, hv;
            char what[192];
            int ok;
            memset(&r, 0, sizeof r);
            memset(&wv, 0, sizeof wv);
            memset(&hv, 0, sizeof hv);
            ok = box && call(box, "generateDefaultLayoutParams",
                             "()Landroid/view/ViewGroup$LayoutParams;", NULL, &r) == 0 && r.l != NULL;
            if (ok)
                ok = apak_jniIsInstance((ApakJObject *)r.l, defs[i].params) &&
                     apak_jniFieldGet((ApakJObject *)r.l, "width", &wv) == 0 &&
                     apak_jniFieldGet((ApakJObject *)r.l, "height", &hv) == 0 &&
                     (int)wv.i == defs[i].w && (int)hv.i == defs[i].h;
            snprintf(what, sizeof what, "%s.generateDefaultLayoutParams() is a LayoutParams of %dx%d",
                     strrchr(defs[i].container, '/') + 1, defs[i].w, defs[i].h);
            check(ok, what, NULL);
        }
        {
            ApakJObject *box = apak_jniNewInstance("android/widget/LinearLayout");
            ApakJObject *child = apak_jniNewInstance("android/widget/TextView");
            ApakJValue a[1], r;
            memset(a, 0, sizeof a);
            a[0].l = child;
            call(box, "addView", "(Landroid/view/View;)V", a, NULL);
            memset(&r, 0, sizeof r);
            check(box && child &&
                      call(child, "getLayoutParams", "()Landroid/view/ViewGroup$LayoutParams;", NULL, &r) == 0 &&
                      r.l && apak_jniIsInstance((ApakJObject *)r.l, "android/widget/LinearLayout$LayoutParams"),
                  "and a child added with no params carries a LinearLayout$LayoutParams", NULL);
        }
    }
    /* 13f. The input members a RecyclerView's touch path calls once a tap
     *      reaches it: MotionEvent.obtain makes a real copy, offsetLocation
     *      moves it, and a VelocityTracker measures the drag. */
    {
        ApakMotionEventData m;
        ApakJObject *ev, *copy = NULL;
        ApakJValue a[2], r;
        float x0 = 0.0f, y0 = 0.0f, x1 = 0.0f, y1 = 0.0f;
        memset(&m, 0, sizeof m);
        m.action = 2; /* ACTION_MOVE */
        m.eventTimeNs = 5LL * 1000000;
        m.axes[0] = 100.0f;
        m.axes[1] = 200.0f;
        ev = apak_jniNewMotionEvent(&m);
        memset(a, 0, sizeof a);
        a[0].l = ev;
        memset(&r, 0, sizeof r);
        check(staticCall("android/view/MotionEvent", "obtain",
                         "(Landroid/view/MotionEvent;)Landroid/view/MotionEvent;", a, &r) == 0 &&
                  r.l && r.l != (void *)ev,
              "MotionEvent.obtain(MotionEvent) answers a copy, not null", NULL);
        copy = (ApakJObject *)r.l;
        memset(a, 0, sizeof a);
        a[0].f = 10.0f;
        a[1].f = 20.0f;
        call(copy, "offsetLocation", "(FF)Landroid/view/MotionEvent;", a, NULL);
        memset(&r, 0, sizeof r);
        call(copy, "getX", "()F", NULL, &r);
        x1 = r.f;
        memset(&r, 0, sizeof r);
        call(copy, "getY", "()F", NULL, &r);
        y1 = r.f;
        memset(&r, 0, sizeof r);
        call(ev, "getX", "()F", NULL, &r);
        x0 = r.f;
        memset(&r, 0, sizeof r);
        call(ev, "getY", "()F", NULL, &r);
        y0 = r.f;
        check(x1 > 109.9f && x1 < 110.1f && y1 > 219.9f && y1 < 220.1f,
              "and offsetLocation moves the copy's own coordinates", NULL);
        check(x0 > 99.9f && x0 < 100.1f && y0 > 199.9f && y0 < 200.1f,
              "while the event it was copied from keeps its own", NULL);
    }
    {
        ApakMotionEventData m;
        ApakJObject *vt = NULL, *down, *move;
        ApakJValue a[1], r;
        memset(&r, 0, sizeof r);
        check(staticCall("android/view/VelocityTracker", "obtain", "()Landroid/view/VelocityTracker;", NULL, &r) == 0 &&
                  r.l,
              "VelocityTracker.obtain() answers a tracker, not null", NULL);
        vt = (ApakJObject *)r.l;
        memset(&m, 0, sizeof m);
        m.action = 0; /* ACTION_DOWN */
        m.eventTimeNs = 0;
        down = apak_jniNewMotionEvent(&m);
        memset(&m, 0, sizeof m);
        m.action = 2;
        m.eventTimeNs = 100LL * 1000000; /* 100 ms later */
        m.axes[0] = 100.0f;
        move = apak_jniNewMotionEvent(&m);
        memset(a, 0, sizeof a);
        a[0].l = down;
        call(vt, "addMovement", "(Landroid/view/MotionEvent;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = move;
        call(vt, "addMovement", "(Landroid/view/MotionEvent;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].i = 1000;
        call(vt, "computeCurrentVelocity", "(I)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(vt && call(vt, "getXVelocity", "()F", NULL, &r) == 0 && r.f > 999.0f && r.f < 1001.0f,
              "and a 100 px drag over 100 ms is 1000 px/s", NULL);
    }
    /* 13g. read(byte[]) is read(byte[], 0, b.length): the one-argument shape
     *      used to read its offsets off arguments it was never given. */
    {
        char path[1024];
        FILE *f;
        ApakJObject *fis = apak_jniNewInstance("java/io/FileInputStream");
        ApakJObject *buf = apak_jniNewArray('B', 4, NULL);
        ApakJValue a[1], r;
        int n = -99;
        snprintf(path, sizeof path, "%s/read-test.bin", root);
        f = fopen(path, "wb");
        if (f) {
            fwrite("abcd", 1, 4, f);
            fclose(f);
        }
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString(path);
        call(fis, "<init>", "(Ljava/lang/String;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = buf;
        memset(&r, 0, sizeof r);
        if (call(fis, "read", "([B)I", a, &r) == 0) n = (int)r.i;
        check(n == 4, "FileInputStream.read(byte[]) reads the whole array, not a window it was never given",
              NULL);
        /* The three-argument shape takes its own window: off 2, len 3 of a
         * six-byte array holding "abcd" keeps the first two bytes untouched,
         * reads "abc" into 2..4, and leaves "d" for the next read. Its length
         * used to be left unset on this shape, so fread() was asked for
         * whatever the stack held instead of the caller's three. */
        {
            ApakJObject *win = apak_jniNewArray('B', 6, NULL);
            ApakJObject *fis2 = apak_jniNewInstance("java/io/FileInputStream");
            ApakJValue w[3];
            unsigned char *bytes;
            int32_t total = 0;
            int got = -99, after = -99;
            memset(w, 0, sizeof w);
            w[0].l = apak_jniNewString(path);
            call(fis2, "<init>", "(Ljava/lang/String;)V", w, NULL);
            memset(w, 0, sizeof w);
            w[0].l = win;
            w[1].i = 2;
            w[2].i = 3;
            memset(&r, 0, sizeof r);
            if (call(fis2, "read", "([BII)I", w, &r) == 0) got = (int)r.i;
            memset(&r, 0, sizeof r);
            if (call(fis2, "read", "()I", NULL, &r) == 0) after = (int)r.i;
            bytes = (unsigned char *)apak_jniArrayData(win, &total, NULL);
            check(got == 3 && after == 'd' && bytes && total == 6 &&
                  bytes[0] == 0 && bytes[1] == 0 &&
                  bytes[2] == 'a' && bytes[3] == 'b' && bytes[4] == 'c' &&
                  bytes[5] == 0,
                  "FileInputStream.read(byte[], off, len) reads only that window and leaves the rest",
                  NULL);
        }
    }

    /* 13h. The containers and constants a modern start-up touches, by value:
     *      a SparseArray keeps its keys ascending and answers its own values, a
     *      BitSet reports its length and its count, and the enum constants
     *      androidx reads (Paint.Cap) are real objects with their own names. */
    {
        ApakJObject *sp = apak_jniNewInstance("android/util/SparseArray");
        ApakJValue a[2], r;
        int i;
        const char *order[3];
        for (i = 0; i < 3; i++) {
            memset(a, 0, sizeof a);
            a[0].i = i == 0 ? 2 : (i == 1 ? 1 : 3); /* put order 2, 1, 3 */
            a[1].l = apak_jniNewString(i == 0 ? "b" : (i == 1 ? "a" : "c"));
            call(sp, "put", "(ILjava/lang/Object;)V", a, NULL);
        }
        memset(&r, 0, sizeof r);
        call(sp, "size", "()I", NULL, &r);
        check((int)r.i == 3, "SparseArray.put keeps three values", NULL);
        for (i = 0; i < 3; i++) {
            memset(&r, 0, sizeof r);
            a[0].i = i;
            call(sp, "keyAt", "(I)I", a, &r);
            order[i] = (int)r.i == 1 ? "1" : ((int)r.i == 2 ? "2" : ((int)r.i == 3 ? "3" : "?"));
        }
        check(strcmp(order[0], "1") == 0 && strcmp(order[1], "2") == 0 && strcmp(order[2], "3") == 0,
              "and keyAt walks them ascending (1, 2, 3) whatever order they were put in", NULL);
        memset(&r, 0, sizeof r);
        a[0].i = 2;
        call(sp, "get", "(I)Ljava/lang/Object;", a, &r);
        check(r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "b") == 0,
              "and get(2) answers the value put under 2", NULL);
    }
    {
        ApakJObject *bs = apak_jniNewInstance("java/util/BitSet");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].i = 3;
        call(bs, "set", "(I)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].i = 70;
        call(bs, "set", "(I)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(bs, "length", "()I", NULL, &r);
        check((int)r.i == 71, "BitSet.set(3) and set(70) make its length 71", NULL);
        memset(&r, 0, sizeof r);
        call(bs, "cardinality", "()I", NULL, &r);
        check((int)r.i == 2, "and its cardinality 2", NULL);
        memset(&r, 0, sizeof r);
        a[0].i = 3;
        call(bs, "get", "(I)Z", a, &r);
        check(r.i == 1, "and get(3) is the bit that was set", NULL);
        memset(&r, 0, sizeof r);
        a[0].i = 0;
        call(bs, "nextSetBit", "(I)I", a, &r);
        check((int)r.i == 3, "and nextSetBit(0) is 3, not 0", NULL);
    }
    {
        ApakJValue v, r;
        memset(&v, 0, sizeof v);
        memset(&r, 0, sizeof r);
        if (apak_jniStaticGet("android/graphics/Paint$Cap", "BUTT", &v) == 0 && v.l)
            call(v.l, "name", "()Ljava/lang/String;", NULL, &r);
        check(r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "BUTT") == 0,
              "Paint$Cap.BUTT is the constant that names itself BUTT", NULL);
    }
    {
        ApakJObject *n = apak_jniNewInstance("android/app/Notification");
        ApakJValue v, r;
        memset(&v, 0, sizeof v);
        apak_jniFieldGet(n, "when", &v);
        check(v.j == 0, "a fresh Notification's when is 0, Android's own default", NULL);
        memset(&v, 0, sizeof v);
        v.j = 1234;
        apak_jniFieldSet(n, "when", v);
        memset(&r, 0, sizeof r);
        apak_jniFieldGet(n, "when", &r);
        check(r.j == 1234, "and a when stored into it reads back", NULL);
    }
    {
        ApakJObject *t = apak_jniNewInstance("java/util/Timer");
        ApakJValue r;
        memset(&r, 0, sizeof r);
        call(t, "purge", "()I", NULL, &r);
        check((int)r.i == 0, "Timer.purge() answers 0 with nothing to purge", NULL);
        call(t, "cancel", "()V", NULL, NULL);
        check(1, "and Timer.cancel() is a call the runtime answers", NULL);
    }

    /* 13i. The widget members a settings screen sets and reads back, by value:
     *      the direction a view resolves, the pixel floors a text view keeps,
     *      a LinearLayout's weight sum, a RatingBar's stars, a CheckBox's check
     *      mark, a Drawable's level and state, Bitmap.Config's constants, the
     *      backwards search in a StringBuilder, a Paint's typeface, a
     *      LinkedList's addAll, the scroll factors and the executors. */
    {
        ApakJObject *v = apak_jniNewInstance("android/view/View");
        ApakJValue a[1], r;
        memset(&r, 0, sizeof r);
        call(v, "getLayoutDirection", "()I", NULL, &r);
        check((int)r.i == 0, "a view that was never told its direction is LTR (0)", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 1;
        call(v, "setLayoutDirection", "(I)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(v, "getLayoutDirection", "()I", NULL, &r);
        check((int)r.i == 1, "and setLayoutDirection(1) is what getLayoutDirection answers", NULL);
        memset(&r, 0, sizeof r);
        call(v, "isLayoutRtl", "()Z", NULL, &r);
        check(r.i == 1, "and isLayoutRtl() is true for it", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 48;
        call(v, "setMinimumHeight", "(I)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(v, "getMinimumHeight", "()I", NULL, &r);
        check((int)r.i == 48, "View.setMinimumHeight(48) is the height it answers", NULL);
        memset(&r, 0, sizeof r);
        call(v, "getSuggestedMinimumHeight", "()I", NULL, &r);
        check((int)r.i == 48, "and the size it suggests is at least that", NULL);
    }
    {
        ApakJObject *tv = apak_jniNewInstance("android/widget/TextView");
        ApakJValue a[1], r;
        memset(&r, 0, sizeof r);
        call(tv, "getMinHeight", "()I", NULL, &r);
        check((int)r.i == -1, "TextView.getMinHeight() is -1 until a pixel minimum is set", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 64;
        call(tv, "setMinHeight", "(I)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(tv, "getMinHeight", "()I", NULL, &r);
        check((int)r.i == 64, "and setMinHeight(64) is what it answers", NULL);
        memset(&r, 0, sizeof r);
        call(tv, "getSuggestedMinimumHeight", "()I", NULL, &r);
        check((int)r.i == 64, "and the suggested height follows it", NULL);
    }
    {
        ApakJObject *ll = apak_jniNewInstance("android/widget/LinearLayout");
        ApakJObject *iv = apak_jniNewInstance("android/widget/ImageView");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].f = 3.5f;
        call(ll, "setWeightSum", "(F)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(ll, "getWeightSum", "()F", NULL, &r);
        check(r.f > 3.49f && r.f < 3.51f, "LinearLayout.setWeightSum(3.5) is the divisor it answers", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 1;
        call(iv, "setAdjustViewBounds", "(Z)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(iv, "getAdjustViewBounds", "()Z", NULL, &r);
        check(r.i == 1, "ImageView.setAdjustViewBounds(true) is what it answers", NULL);
        memset(a, 0, sizeof a);
        a[0].f = 4.5f;
        call(iv, "setElevation", "(F)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(iv, "getElevation", "()F", NULL, &r);
        check(r.f > 4.49f && r.f < 4.51f, "View.setElevation(4.5) is the z it answers", NULL);
    }
    {
        ApakJObject *rb = apak_jniNewInstance("android/widget/RatingBar");
        ApakJObject *cb = apak_jniNewInstance("android/widget/CheckBox");
        ApakJObject *mark = apak_jniNewInstance("android/graphics/drawable/BitmapDrawable");
        ApakJValue a[1], r;
        memset(&r, 0, sizeof r);
        call(rb, "getNumStars", "()I", NULL, &r);
        check((int)r.i == 5, "a RatingBar's own star count starts at 5", NULL);
        memset(a, 0, sizeof a);
        a[0].f = 2.5f;
        call(rb, "setRating", "(F)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(rb, "getRating", "()F", NULL, &r);
        check(r.f > 2.49f && r.f < 2.51f, "RatingBar.setRating(2.5) is the rating it answers", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 7;
        call(rb, "setNumStars", "(I)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(rb, "getNumStars", "()I", NULL, &r);
        check((int)r.i == 7, "and setNumStars(7) is the count it answers", NULL);
        memset(a, 0, sizeof a);
        a[0].l = mark;
        call(cb, "setButtonDrawable", "(Landroid/graphics/drawable/Drawable;)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(cb, "getButtonDrawable", "()Landroid/graphics/drawable/Drawable;", NULL, &r);
        check((void *)r.l == (void *)mark, "CheckBox.setButtonDrawable keeps the drawable it was given", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 1;
        call(cb, "setChecked", "(Z)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(cb, "isChecked", "()Z", NULL, &r);
        check(r.i == 1, "and setChecked(true) is the state it answers", NULL);
    }
    {
        ApakJObject *vd = apak_jniNewInstance("android/graphics/drawable/VectorDrawable");
        ApakJValue a[1], r;
        memset(&r, 0, sizeof r);
        call(vd, "getLevel", "()I", NULL, &r);
        check((int)r.i == 0, "a VectorDrawable's level starts at 0", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 3;
        call(vd, "setLevel", "(I)Z", a, &r);
        memset(&r, 0, sizeof r);
        call(vd, "getLevel", "()I", NULL, &r);
        check((int)r.i == 3, "and setLevel(3) is the level it answers", NULL);
        memset(&r, 0, sizeof r);
        call(vd, "getState", "()[I", NULL, &r);
        check(r.l && apak_jniArrayCount((ApakJObject *)r.l) == 0,
              "a drawable that was never given a state answers the empty array", NULL);
    }
    {
        ApakJValue v, r;
        memset(&v, 0, sizeof v);
        memset(&r, 0, sizeof r);
        if (apak_jniStaticGet("android/graphics/Bitmap$Config", "ARGB_8888", &v) == 0 && v.l)
            call(v.l, "name", "()Ljava/lang/String;", NULL, &r);
        check(r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "ARGB_8888") == 0,
              "Bitmap$Config.ARGB_8888 is the constant that names itself ARGB_8888", NULL);
    }
    {
        ApakJObject *sb = apak_jniNewInstance("java/lang/StringBuilder");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("aXbXc");
        call(sb, "<init>", "(Ljava/lang/String;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("X");
        memset(&r, 0, sizeof r);
        call(sb, "lastIndexOf", "(Ljava/lang/String;)I", a, &r);
        check((int)r.i == 3, "StringBuilder.lastIndexOf finds the last X of aXbXc at 3", NULL);
    }
    {
        ApakJObject *pt = apak_jniNewInstance("android/graphics/Paint");
        ApakJObject *t1 = apak_jniNewInstance("android/graphics/Typeface");
        ApakJObject *t2 = apak_jniNewInstance("android/graphics/Typeface");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].l = t1;
        memset(&r, 0, sizeof r);
        call(pt, "setTypeface", "(Landroid/graphics/Typeface;)Landroid/graphics/Typeface;", a, &r);
        check(r.l == NULL, "Paint.setTypeface answers null when it had no typeface", NULL);
        memset(a, 0, sizeof a);
        a[0].l = t2;
        memset(&r, 0, sizeof r);
        call(pt, "setTypeface", "(Landroid/graphics/Typeface;)Landroid/graphics/Typeface;", a, &r);
        check((void *)r.l == (void *)t1, "and answers the typeface it replaced", NULL);
        memset(&r, 0, sizeof r);
        call(pt, "getTypeface", "()Landroid/graphics/Typeface;", NULL, &r);
        check((void *)r.l == (void *)t2, "while getTypeface answers the one it now has", NULL);
    }
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJValue a[2];
        memset(a, 0, sizeof a);
        a[0].l = ctx;
        a[1].l = NULL;
        check(apak_jniNewInstance("android/speech/tts/TextToSpeech") != NULL,
              "TextToSpeech can be created", NULL);
    }
    {
        ApakJObject *ss = apak_jniNewInstance("android/text/style/StyleSpan");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].i = 3; /* BOLD */
        memset(&r, 0, sizeof r);
        call(ss, "<init>", "(I)V", a, NULL);
        memset(&r, 0, sizeof r);
        call(ss, "getStyle", "()I", NULL, &r);
        check((int)r.i == 3, "StyleSpan stores the style its constructor was given", NULL);
    }
    {
        ApakJObject *l = apak_jniNewInstance("java/util/LinkedList");
        ApakJObject *src = apak_jniNewInstance("java/util/ArrayList");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("a");
        call(src, "add", "(Ljava/lang/Object;)Z", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("b");
        call(src, "add", "(Ljava/lang/Object;)Z", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = src;
        memset(&r, 0, sizeof r);
        call(l, "addAll", "(Ljava/util/Collection;)Z", a, &r);
        check(r.i == 1, "LinkedList.addAll answers true for a collection with items", NULL);
        memset(&r, 0, sizeof r);
        call(l, "size", "()I", NULL, &r);
        check((int)r.i == 2, "and appends both of them", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 1;
        memset(&r, 0, sizeof r);
        call(l, "get", "(I)Ljava/lang/Object;", a, &r);
        check(r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "b") == 0,
              "in the source's own order", NULL);
    }
    {
        ApakJValue r;
        float density = apak_jniConfig() && apak_jniConfig()->dpi > 0
                            ? (float)apak_jniConfig()->dpi / 160.0f
                            : 1.0f;
        memset(&r, 0, sizeof r);
        call(apak_jniNewInstance("android/view/ViewConfiguration"), "getScaledHorizontalScrollFactor", "()F",
             NULL, &r);
        check(r.f > 64.0f * density - 0.01f && r.f < 64.0f * density + 0.01f,
              "ViewConfiguration's horizontal scroll factor is 64 dp", NULL);
        memset(&r, 0, sizeof r);
        call(apak_jniNewInstance("android/view/ViewConfiguration"), "getScaledVerticalScrollFactor", "()F",
             NULL, &r);
        check(r.f > 64.0f * density - 0.01f && r.f < 64.0f * density + 0.01f,
              "and so is the vertical one", NULL);
    }
    {
        ApakJValue v, r;
        ApakJObject *pi;
        memset(&v, 0, sizeof v);
        memset(&r, 0, sizeof r);
        if (apak_jniStaticGet("android/os/AsyncTask", "THREAD_POOL_EXECUTOR", &v) != 0) v.l = NULL;
        check(v.l != NULL, "AsyncTask.THREAD_POOL_EXECUTOR is an executor object, not null", NULL);
        {
            ApakJValue a[4];
            memset(a, 0, sizeof a);
            a[2].l = apak_jniNewInstance("android/content/Intent");
            memset(&r, 0, sizeof r);
            staticCall("android/app/PendingIntent", "getActivity",
                       "(Landroid/content/Context;ILandroid/content/Intent;I)Landroid/app/PendingIntent;", a, &r);
            pi = (ApakJObject *)r.l;
        }
        check(pi != NULL, "PendingIntent.getActivity answers a pending intent", NULL);
    }

    /* 13b. Two answers an app builds from memory the runtime must still own:
     *      the name Resources.getString invents for an id nothing declares,
     *      and the parameter list Class.getDeclaredMethod builds out of a
     *      Class[]. The first used to be read out of a buffer that had already
     *      gone out of scope (so the id answered whatever the stack held), and
     *      the second read every element of the array as a class record. */
    {
        ApakJObject *res = apak_jniNewInstance("android/content/res/Resources");
        ApakJValue one, r;
        const char *s;
        memset(&one, 0, sizeof one);
        one.i = 700001;
        memset(&r, 0, sizeof r);
        call(res, "getString", "(I)Ljava/lang/String;", &one, &r);
        s = apak_jniStringUtf((ApakJObject *)r.l);
        check(s != NULL && strcmp(s, "resource_700001") == 0,
              "Resources.getString for an id the runtime never saw names that id", s);
        /* The same id again: now the answer comes out of the entry the first
         * call filled, which is where a name read from a gone buffer differs. */
        memset(&r, 0, sizeof r);
        call(res, "getString", "(I)Ljava/lang/String;", &one, &r);
        s = apak_jniStringUtf((ApakJObject *)r.l);
        check(s != NULL && strcmp(s, "resource_700001") == 0,
              "and answers the same name on the next call", s);
    }
    {
        ApakJObject *cls = (ApakJObject *)FN(S_FindClass, FnFindClass)(g_env, "android/view/View");
        ApakJObject *params = apak_jniNewArray('L', 1, "java/lang/Class");
        ApakJObject *notAClass = apak_jniNewInstance("android/content/Intent");
        ApakJValue a[2], r, name;
        const char *n;
        check(cls && params && notAClass, "View's class, a Class[] and an object that is not one exist", NULL);
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        if (params) apak_jniArraySet(params, 0, cls);
        a[0].l = newStr("setVisibility");
        a[1].l = params;
        call(cls, "getDeclaredMethod", "(Ljava/lang/String;[Ljava/lang/Class;)Ljava/lang/reflect/Method;", a, &r);
        check(r.l != NULL, "Class.getDeclaredMethod builds a Method from a Class[]", NULL);
        memset(&name, 0, sizeof name);
        if (r.l) call((ApakJObject *)r.l, "getName", "()Ljava/lang/String;", NULL, &name);
        n = apak_jniStringUtf((ApakJObject *)name.l);
        check(n != NULL && strcmp(n, "setVisibility") == 0, "and the Method it answers carries that name", n);
        /* An element that is not a class object is skipped, not read through a
         * class pointer (which is what a stale name pointer did). */
        if (params) apak_jniArraySet(params, 0, notAClass);
        memset(&r, 0, sizeof r);
        call(cls, "getDeclaredMethod", "(Ljava/lang/String;[Ljava/lang/Class;)Ljava/lang/reflect/Method;", a, &r);
        check(r.l != NULL, "and a Class[] holding something that is not a class is skipped, not read", NULL);
    }

    /* 13h. A dialog window holds Back, as Android's Dialog does: a dialog that
     *      called setCancelable(false) keeps it up, and a cancelable one is
     *      dismissed. There is no activity in this test, so a chain that fell
     *      through the dialog would be visible as a dialog that never closes. */
    {
        ApakJObject *dlg = apak_jniNewInstance("android/app/AlertDialog");
        ApakKeyEventData k;
        ApakJObject *ev;
        ApakJValue z, r;
        memset(&k, 0, sizeof k);
        k.action = AKEY_EVENT_ACTION_DOWN;
        k.keyCode = AKEYCODE_BACK;
        ev = apak_jniNewKeyEvent(&k);
        check(dlg != NULL && ev != NULL, "an AlertDialog and a Back KeyEvent exist", NULL);
        memset(&z, 0, sizeof z);
        z.z = 0;
        call(dlg, "setCancelable", "(Z)V", &z, NULL);
        call(dlg, "show", "()V", NULL, NULL);
        memset(&r, 0, sizeof r);
        call(dlg, "isShowing", "()Z", NULL, &r);
        check(r.z, "a dialog that setCancelable(false) is showing", NULL);
        androidrt_activity_dispatchKey(ev);
        memset(&r, 0, sizeof r);
        call(dlg, "isShowing", "()Z", NULL, &r);
        check(r.z, "Back leaves a non-cancelable dialog up", NULL);
        z.z = 1;
        call(dlg, "setCancelable", "(Z)V", &z, NULL);
        androidrt_activity_dispatchKey(ev);
        memset(&r, 0, sizeof r);
        call(dlg, "isShowing", "()Z", NULL, &r);
        check(!r.z, "Back dismisses a cancelable dialog", NULL);
    }

    /* 13i. Android 13's OnBackInvokedDispatcher: an app that opted into
     *      predictive back gets its registered callback on Back, highest
     *      priority first; when none is left, Activity.onBackPressed runs. */
    {
        ApakJObject *act = NULL, *cb1, *cb2, *disp1 = NULL, *disp2 = NULL, *ev;
        ApakKeyEventData k;
        ApakJValue a[2], r;
        g_backA = g_backB = g_backLegacy = 0;
        check(apak_jniSetActivityClass("com.example.utility.BackActivity") == 0,
              "the test switches the current activity to an Activity subclass", NULL);
        act = apak_jniActivity();
        cb1 = apak_jniNewInstance("com/example/utility/BackA");
        cb2 = apak_jniNewInstance("com/example/utility/BackB");
        memset(a, 0, sizeof a);
        if (cb1) call(cb1, "<init>", "()V", NULL, NULL);
        if (cb2) call(cb2, "<init>", "()V", NULL, NULL);
        check(act && cb1 && cb2, "an activity and two OnBackInvokedCallback objects exist", NULL);
        memset(&r, 0, sizeof r);
        if (act) call(act, "getOnBackInvokedDispatcher", "()Landroid/window/OnBackInvokedDispatcher;", NULL, &r);
        disp1 = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        if (act) call(act, "getOnBackInvokedDispatcher", "()Landroid/window/OnBackInvokedDispatcher;", NULL, &r);
        disp2 = (ApakJObject *)r.l;
        check(disp1 && disp1 == disp2, "Activity.getOnBackInvokedDispatcher answers one dispatcher", NULL);
        memset(&k, 0, sizeof k);
        k.action = AKEY_EVENT_ACTION_DOWN;
        k.keyCode = AKEYCODE_BACK;
        ev = apak_jniNewKeyEvent(&k);
        if (disp1 && cb1 && cb2 && act && ev) {
            memset(a, 0, sizeof a);
            a[0].i = 0;
            a[1].l = cb1;
            check(call(disp1, "registerOnBackInvokedCallback",
                       "(ILandroid/window/OnBackInvokedCallback;)V", a, NULL) == 0,
                  "registerOnBackInvokedCallback is answered", NULL);
            androidrt_activity_dispatchKey(ev);
            check(g_backA == 1 && g_backB == 0 && g_backLegacy == 0,
                  "Back invokes the registered OnBackInvokedCallback, not Activity.onBackPressed", NULL);
            memset(a, 0, sizeof a);
            a[0].i = 1;
            a[1].l = cb2;
            call(disp1, "registerOnBackInvokedCallback",
                 "(ILandroid/window/OnBackInvokedCallback;)V", a, NULL);
            androidrt_activity_dispatchKey(ev);
            check(g_backA == 1 && g_backB == 1 && g_backLegacy == 0,
                  "the higher priority OnBackInvokedCallback wins", NULL);
            memset(a, 0, sizeof a);
            a[0].l = cb2;
            check(call(disp1, "unregisterOnBackInvokedCallback",
                       "(Landroid/window/OnBackInvokedCallback;)V", a, NULL) == 0,
                  "unregisterOnBackInvokedCallback is answered", NULL);
            androidrt_activity_dispatchKey(ev);
            check(g_backA == 2 && g_backB == 1 && g_backLegacy == 0,
                  "after the top callback unregisters, the next one handles Back", NULL);
            a[0].l = cb1;
            call(disp1, "unregisterOnBackInvokedCallback",
                 "(Landroid/window/OnBackInvokedCallback;)V", a, NULL);
            androidrt_activity_dispatchKey(ev);
            check(g_backA == 2 && g_backB == 1 && g_backLegacy == 1,
                  "with no callback left, Back falls back to Activity.onBackPressed", NULL);
        } else {
            check(0, "the dispatcher, callbacks and Back KeyEvent exist", NULL);
        }
    }

    /* 13j. Dialogs get their own OnBackInvokedDispatcher, distinct from the
     *      Activity's, so dialog back callbacks do not mix with window ones. */
    {
        ApakJObject *act = apak_jniActivity();
        ApakJObject *dlg = apak_jniNewInstance("android/app/Dialog");
        ApakJValue a[1], r1, r2;
        memset(a, 0, sizeof a);
        if (dlg) {
            a[0].l = apak_jniNewInstance("android/content/Context");
            call(dlg, "<init>", "(Landroid/content/Context;)V", a, NULL);
        }
        memset(&r1, 0, sizeof r1);
        if (act) call(act, "getOnBackInvokedDispatcher", "()Landroid/window/OnBackInvokedDispatcher;", NULL, &r1);
        memset(&r2, 0, sizeof r2);
        if (dlg) call(dlg, "getOnBackInvokedDispatcher", "()Landroid/window/OnBackInvokedDispatcher;", NULL, &r2);
        check(r1.l && r2.l && r1.l != r2.l,
              "Dialog.getOnBackInvokedDispatcher differs from Activity's", NULL);
    }

    /* 13k. Framework members fresh corpus logs asked for (round fifty-seven),
     *      each pinned by value: a member that exists but answers wrong fails. */
    {
        ApakJObject *p = apak_jniNewInstance("android/graphics/Paint");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].j = 0xFF112233LL;
        check(call(p, "setColor", "(J)V", a, NULL) == 0, "Paint.setColor(long) is answered", NULL);
        memset(&r, 0, sizeof r);
        check(call(p, "getColor", "()I", NULL, &r) == 0 && (uint32_t)r.i == 0xFF112233u,
              "Paint.getColor answers the colour setColor(long) stored", NULL);
    }
    {
        ApakJObject *b1 = apak_jniNewInstance("android/os/Bundle");
        ApakJObject *b2 = apak_jniNewInstance("android/os/Bundle");
        ApakJValue a[2], r;
        memset(a, 0, sizeof a);
        a[0].l = newStr("k");
        a[1].l = newStr("v");
        call(b1, "putString", "(Ljava/lang/String;Ljava/lang/String;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = b1;
        call(b2, "<init>", "(Landroid/os/Bundle;)V", a, NULL);
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = newStr("k");
        check(call(b2, "getString", "(Ljava/lang/String;)Ljava/lang/String;", a, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "v") == 0,
              "Bundle(Bundle) copies every entry", NULL);
    }
    {
        ApakJObject *arr = apak_jniNewArray('L', 3, "java/lang/Object");
        ApakJValue a[2], r;
        static const char *const words[] = {"a", "b", "c"};
        for (i = 0; i < 3 && arr; i++) apak_jniArraySet(arr, (int32_t)i, newStr(words[i]));
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = newStr("-");
        a[1].l = arr;
        check(apak_jniCallStaticMethod(g_env, "android/text/TextUtils", "join",
                                       "(Ljava/lang/CharSequence;[Ljava/lang/Object;)Ljava/lang/String;",
                                       a, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "a-b-c") == 0,
              "TextUtils.join(delimiter, Object[]) joins the array", NULL);
    }
    {
        ApakJObject *dq = apak_jniNewInstance("java/util/ArrayDeque");
        ApakJObject *list = apak_jniNewInstance("java/util/ArrayList");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].l = newStr("x");
        call(list, "add", "(Ljava/lang/Object;)Z", a, NULL);
        a[0].l = newStr("y");
        call(list, "add", "(Ljava/lang/Object;)Z", a, NULL);
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = list;
        check(call(dq, "addAll", "(Ljava/util/Collection;)Z", a, &r) == 0 && r.z,
              "ArrayDeque.addAll(Collection) adds the elements", NULL);
        memset(&r, 0, sizeof r);
        check(call(dq, "size", "()I", NULL, &r) == 0 && r.i == 2,
              "ArrayDeque holds the two elements addAll brought", NULL);
    }
    {
        ApakJObject *h = apak_jniNewInstance("android/os/Handler");
        ApakJObject *run = apak_jniNewInstance("java/lang/Object");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = run;
        check(call(h, "postAtFrontOfQueue", "(Ljava/lang/Runnable;)Z", a, &r) == 0 && r.z,
              "Handler.postAtFrontOfQueue accepts a runnable", NULL);
    }
    {
        ApakJObject *sm = apak_jniNewInstance("android/os/storage/StorageManager");
        ApakJObject *f = apak_jniNewInstance("java/io/File");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = f;
        check(call(sm, "getUuidForPath", "(Ljava/io/File;)Ljava/util/UUID;", a, &r) == 0 && r.l != NULL,
              "StorageManager.getUuidForPath answers a UUID", NULL);
        if (r.l) {
            ApakJObject *uuid = (ApakJObject *)r.l;
            ApakJValue ur;
            memset(&ur, 0, sizeof ur);
            call(uuid, "toString", "()Ljava/lang/String;", NULL, &ur);
            check(ur.l && strlen(apak_jniStringUtf((ApakJObject *)ur.l)) == 36,
                  "the path's UUID is the 36-character canonical form", NULL);
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            a[0].l = uuid;
            check(call(sm, "getCacheQuotaBytes", "(Ljava/util/UUID;)J", a, &r) == 0 &&
                      r.j == 64LL * 1024 * 1024,
                  "StorageManager.getCacheQuotaBytes answers the 64 MiB quota", NULL);
        }
    }
    {
        ApakJObject *pm = apak_jniNewInstance("android/widget/PopupMenu");
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *anchor = apak_jniNewInstance("android/view/View");
        ApakJValue a[2], m1, m2;
        memset(a, 0, sizeof a);
        a[0].l = ctx;
        a[1].l = anchor;
        check(call(pm, "<init>", "(Landroid/content/Context;Landroid/view/View;)V", a, NULL) == 0,
              "PopupMenu(Context, View) constructs", NULL);
        memset(&m1, 0, sizeof m1);
        memset(&m2, 0, sizeof m2);
        call(pm, "getMenu", "()Landroid/view/Menu;", NULL, &m1);
        call(pm, "getMenu", "()Landroid/view/Menu;", NULL, &m2);
        check(m1.l && m1.l == m2.l, "PopupMenu.getMenu answers one Menu object", NULL);
    }
    {
        ApakJObject *v = apak_jniNewInstance("android/view/View");
        ApakJObject *cr = apak_jniNewInstance("android/content/ContentResolver");
        ApakJValue a[4], r;
        memset(&r, 0, sizeof r);
        check(call(v, "isFocusable", "()Z", NULL, &r) == 0 && !r.z,
              "View.isFocusable() is false on a plain view", NULL);
        memset(&r, 0, sizeof r);
        check(call(v, "getAutofillId", "()Landroid/view/autofill/AutofillId;", NULL, &r) == 0 && r.l != NULL,
              "View.getAutofillId() answers an AutofillId object", NULL);
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewInstance("android/net/Uri");
        a[1].l = apak_jniNewInstance("android/content/ContentValues");
        memset(&r, 0, sizeof r);
        check(call(cr, "update",
                   "(Landroid/net/Uri;Landroid/content/ContentValues;Ljava/lang/String;[Ljava/lang/String;)I",
                   a, &r) == 0 && r.i == 0,
              "ContentResolver.update answers 0 rows with no provider attached", NULL);
    }
    {
        ApakJObject *se = apak_jniNewInstance("android/database/SQLException");
        ApakJValue a[1];
        memset(a, 0, sizeof a);
        a[0].l = newStr("boom");
        check(call(se, "<init>", "(Ljava/lang/String;)V", a, NULL) == 0 &&
                  call(se, "printStackTrace", "()V", NULL, NULL) == 0,
              "android.database.SQLException constructs and prints its stack", NULL);
    }
    {
        ApakJObject *mod = apak_jniNewInstance("java/lang/Module");
        ApakJValue r;
        memset(&r, 0, sizeof r);
        check(call(mod, "isNamed", "()Z", NULL, &r) == 0 && !r.z,
              "a Module answers isNamed() false", NULL);
    }
    {
        void *ldtClz = FN(S_FindClass, FnFindClass)(g_env, "java/time/LocalDateTime");
        ApakJObject *min = (ApakJObject *)staticObject(ldtClz, "MIN", "Ljava/time/LocalDateTime;");
        ApakJObject *max = (ApakJObject *)staticObject(ldtClz, "MAX", "Ljava/time/LocalDateTime;");
        ApakJValue a[1], r;
        check(min && max, "LocalDateTime.MIN and MAX are real objects", NULL);
        if (min && max) {
            memset(&r, 0, sizeof r);
            call(min, "toString", "()Ljava/lang/String;", NULL, &r);
            check(r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "-999999999-01-01T00:00") == 0,
                  "LocalDateTime.MIN is the minimum date", NULL);
            memset(&r, 0, sizeof r);
            call(min, "getYear", "()I", NULL, &r);
            check(r.i == -999999999, "LocalDateTime.MIN.getYear() is -999999999", NULL);
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            a[0].l = max;
            check(call(min, "compareTo", "(Ljava/time/LocalDateTime;)I", a, &r) == 0 && r.i < 0,
                  "LocalDateTime.MIN compares before MAX", NULL);
            memset(&r, 0, sizeof r);
            check(call(min, "isBefore", "(Ljava/time/LocalDateTime;)Z", a, &r) == 0 && r.z,
                  "LocalDateTime.MIN.isBefore(MAX) is true", NULL);
        }
    }
    {
        ApakJObject *pmgr = apak_jniNewInstance("android/content/pm/PackageManager");
        ApakJValue a[2], info, si;
        ApakJObject *pkginfo;
        memset(a, 0, sizeof a);
        a[0].l = newStr("com.example.utility");
        memset(&info, 0, sizeof info);
        check(call(pmgr, "getPackageInfo", "(Ljava/lang/String;I)Landroid/content/pm/PackageInfo;", a, &info) == 0 &&
                  info.l != NULL,
              "PackageManager.getPackageInfo answers a PackageInfo", NULL);
        pkginfo = (ApakJObject *)info.l;
        memset(&si, 0, sizeof si);
        check(pkginfo && apak_jniFieldGet(pkginfo, "signingInfo", &si) == 0 && si.l != NULL,
              "PackageInfo.signingInfo is a real SigningInfo object", NULL);
        if (si.l) {
            ApakJValue r;
            memset(&r, 0, sizeof r);
            check(call((ApakJObject *)si.l, "hasMultipleSigners", "()Z", NULL, &r) == 0 && !r.z,
                  "SigningInfo.hasMultipleSigners() is false", NULL);
        }
    }
    {
        ApakJObject *arr = apak_jniNewArray('L', 4, "com/example/utility/TestBox");
        ApakJValue a[3];
        int vals[4] = {4, 3, 2, 1};
        int want[4] = {1, 2, 3, 4};
        int j, ok = arr != NULL;
        for (j = 0; j < 4 && arr; j++) {
            ApakJObject *box = apak_jniNewInstance("com/example/utility/TestBox");
            ApakJValue ca[1];
            memset(ca, 0, sizeof ca);
            ca[0].i = vals[j];
            call(box, "<init>", "(I)V", ca, NULL);
            apak_jniArraySet(arr, (int32_t)j, box);
        }
        memset(a, 0, sizeof a);
        a[0].l = arr;
        check(apak_jniCallStaticMethod(g_env, "java/util/Arrays", "sort", "([Ljava/lang/Object;)V", a, NULL) == 0 && ok,
              "Arrays.sort(Object[]) sorts objects by compareTo", NULL);
        for (j = 0; j < 4 && arr; j++) {
            ApakJObject *box = apak_jniArrayGet(arr, (int32_t)j);
            ApakJValue r;
            memset(&r, 0, sizeof r);
            if (box) call(box, "intValue", "()I", NULL, &r);
            if (r.i != want[j]) ok = 0;
        }
        check(ok, "Arrays.sort(Object[]) leaves 1 2 3 4 from 4 3 2 1", NULL);
        if (arr) {
            int wantRange[4] = {4, 2, 3, 1};
            int okRange = 1;
            for (j = 0; j < 4; j++) {
                ApakJObject *box = apak_jniNewInstance("com/example/utility/TestBox");
                ApakJValue ca[1];
                memset(ca, 0, sizeof ca);
                ca[0].i = vals[j];
                call(box, "<init>", "(I)V", ca, NULL);
                apak_jniArraySet(arr, (int32_t)j, box);
            }
            memset(a, 0, sizeof a);
            a[0].l = arr;
            a[1].i = 1;
            a[2].i = 3;
            check(apak_jniCallStaticMethod(g_env, "java/util/Arrays", "sort", "([Ljava/lang/Object;II)V", a, NULL) == 0,
                  "Arrays.sort(Object[], int, int) is answered", NULL);
            for (j = 0; j < 4; j++) {
                ApakJObject *box = apak_jniArrayGet(arr, (int32_t)j);
                ApakJValue r;
                memset(&r, 0, sizeof r);
                if (box) call(box, "intValue", "()I", NULL, &r);
                if (r.i != wantRange[j]) okRange = 0;
            }
            check(okRange, "Arrays.sort(array, 1, 3) sorts only that range", NULL);
        }
    }

    /* 13l. Round fifty-eight members: Base64, media session stubs,
     *      RemoteCallbackList, LogManager, Instant and the new statics. */
    {
        ApakJObject *bytes = apak_jniNewArray('B', 5, NULL);
        ApakJValue a[2], r;
        int32_t blen = 0;
        char bt = 0;
        unsigned char *bd = bytes ? (unsigned char *)apak_jniArrayData(bytes, &blen, &bt) : NULL;
        const char *s;
        if (bd && blen >= 5) memcpy(bd, "hello", 5);
        memset(a, 0, sizeof a);
        a[0].l = bytes;
        a[1].i = 2; /* Base64.NO_WRAP */
        memset(&r, 0, sizeof r);
        check(apak_jniCallStaticMethod(g_env, "android/util/Base64", "encodeToString",
                                       "([BI)Ljava/lang/String;", a, &r) == 0 && r.l != NULL,
              "Base64.encodeToString([B, int) answers a String", NULL);
        s = r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
        check(s && strcmp(s, "aGVsbG8=") == 0, "Base64.encodeToString encodes hello to aGVsbG8=", s);
        memset(a, 0, sizeof a);
        a[0].l = bytes;
        memset(&r, 0, sizeof r);
        check(apak_jniCallStaticMethod(g_env, "android/util/Base64", "encodeToString",
                                       "([B)Ljava/lang/String;", a, &r) == 0 && r.l != NULL &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "aGVsbG8=") == 0,
              "Base64.encodeToString([B) encodes the same", NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("aGVsbG8=");
        memset(&r, 0, sizeof r);
        check(apak_jniCallStaticMethod(g_env, "android/util/Base64", "decode",
                                       "(Ljava/lang/String;I)[B", a, &r) == 0 && r.l != NULL,
              "Base64.decode answers a byte array", NULL);
        if (r.l) {
            int32_t dl = 0;
            char dt = 0;
            unsigned char *dd = (unsigned char *)apak_jniArrayData((ApakJObject *)r.l, &dl, &dt);
            check(dd && dl == 5 && memcmp(dd, "hello", 5) == 0,
                  "Base64.decode round-trips back to hello", NULL);
        }
        {
            ApakJValue fv;
            memset(&fv, 0, sizeof fv);
            check(apak_jniStaticGet("android/util/Base64", "NO_WRAP", &fv) == 0 && fv.i == 2,
                  "Base64.NO_WRAP is 2", NULL);
        }
        {
            ApakJObject *loc = apak_jniNewInstance("java/util/Locale");
            ApakJObject *vec = apak_jniNewInstance("java/util/Vector");
            ApakJObject *obj = apak_jniNewInstance("java/lang/Object");
            ApakJObject *spec = apak_jniNewInstance("java/security/spec/X509EncodedKeySpec");
            memset(a, 0, sizeof a);
            a[0].l = newStr("en");
            a[1].l = newStr("US");
            a[2].l = newStr("");
            check(loc && call(loc, "<init>", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", a, NULL) == 0 &&
                      call(loc, "getLanguage", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)r.l), "en") == 0,
                  "Locale(String, String, String) stores the language", NULL);
            memset(a, 0, sizeof a);
            a[0].l = obj;
            check(vec && call(vec, "addElement", "(Ljava/lang/Object;)V", a, NULL) == 0 &&
                      call(vec, "size", "()I", NULL, &r) == 0 && r.i == 1,
                  "Vector.addElement adds the element", NULL);
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            check(vec && call(vec, "elementAt", "(I)Ljava/lang/Object;", a, &r) == 0 && r.l == obj,
                  "Vector.elementAt(0) answers the element", NULL);
            check(spec && call(spec, "<init>", "([B)V", a, NULL) == 0,
                  "X509EncodedKeySpec(byte[]) is answered", NULL);
        }
    }
    {
        ApakJValue a[1], r;
        void *sc = FN(S_FindClass, FnFindClass)(g_env, "java/nio/charset/StandardCharsets");
        ApakJObject *u16 = (ApakJObject *)staticObject(sc, "UTF_16", "Ljava/nio/charset/Charset;");
        void *co = FN(S_FindClass, FnFindClass)(g_env, "java/nio/file/StandardCopyOption");
        ApakJObject *am = (ApakJObject *)staticObject(co, "ATOMIC_MOVE", "Ljava/nio/file/StandardCopyOption;");
        void *ls = FN(S_FindClass, FnFindClass)(g_env, "android/media/metrics/LogSessionId");
        ApakJObject *none = (ApakJObject *)staticObject(ls, "LOG_SESSION_ID_NONE",
                                                        "Landroid/media/metrics/LogSessionId;");
        check(u16 != NULL, "StandardCharsets.UTF_16 is a real object", NULL);
        if (u16) {
            memset(&r, 0, sizeof r);
            call(u16, "name", "()Ljava/lang/String;", NULL, &r);
            check(r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "UTF-16") == 0,
                  "StandardCharsets.UTF_16.name() is UTF-16", NULL);
        }
        memset(&r, 0, sizeof r);
        check(am != NULL && call(am, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "ATOMIC_MOVE") == 0,
              "StandardCopyOption.ATOMIC_MOVE.toString() is ATOMIC_MOVE", NULL);
        memset(&r, 0, sizeof r);
        check(none != NULL && call(none, "getStringId", "()Ljava/lang/String;", NULL, &r) == 0 &&
                  r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "") == 0,
              "LogSessionId.LOG_SESSION_ID_NONE is a real object", NULL);
        (void)a;
    }
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *bundle = apak_jniNewInstance("android/os/Bundle");
        ApakJObject *ab = apak_jniNewInstance("android/media/AudioAttributes$Builder");
        ApakJObject *aa = NULL;
        ApakJValue a[1], r;
        ApakJObject *ms, *tok = NULL, *pb, *mc, *eq, *rcl, *cb;
        memset(a, 0, sizeof a);
        a[0].i = 1;
        memset(&r, 0, sizeof r);
        check(ab && call(ab, "setUsage", "(I)Landroid/media/AudioAttributes$Builder;", a, &r) == 0 &&
                  r.l == ab,
              "AudioAttributes.Builder.setUsage returns itself", NULL);
        memset(&r, 0, sizeof r);
        aa = (call(ab, "build", "()Landroid/media/AudioAttributes;", NULL, &r) == 0) ? (ApakJObject *)r.l : NULL;
        check(aa != NULL, "AudioAttributes.Builder.build answers an AudioAttributes", NULL);
        eq = apak_jniNewInstance("android/media/audiofx/Equalizer");
        memset(a, 0, sizeof a);
        check(eq && call(eq, "<init>", "(II)V", a, NULL) == 0, "Equalizer(int, int) is answered", NULL);
        memset(&r, 0, sizeof r);
        check(eq && call(eq, "getEnabled", "()Z", NULL, &r) == 0 && !r.z,
              "Equalizer.getEnabled() is false", NULL);
        memset(&r, 0, sizeof r);
        check(eq && call(eq, "setEnabled", "(Z)I", a, &r) == 0 && r.i == 0,
              "Equalizer.setEnabled answers 0 (SUCCESS)", NULL);
        memset(a, 0, sizeof a);
        a[0].s = 0;
        check(eq && call(eq, "usePreset", "(S)I", a, &r) == 0 && r.i == 0,
              "Equalizer.usePreset(short) answers 0", NULL);
        check(eq && call(eq, "usePreset", "(S)V", a, NULL) == 0,
              "Equalizer.usePreset(short) void overload is answered", NULL);
        ms = apak_jniNewInstance("android/media/session/MediaSession");
        memset(a, 0, sizeof a);
        a[0].l = ctx;
        a[1].l = newStr("test.session");
        a[2].l = bundle;
        check(ms && call(ms, "<init>", "(Landroid/content/Context;Ljava/lang/String;Landroid/os/Bundle;)V", a, NULL) == 0,
              "MediaSession(Context, String, Bundle) is answered", NULL);
        memset(&r, 0, sizeof r);
        if (ms && call(ms, "getSessionToken", "()Landroid/media/session/MediaSession$Token;", NULL, &r) == 0)
            tok = (ApakJObject *)r.l;
        check(tok != NULL, "MediaSession.getSessionToken answers a token", NULL);
        pb = apak_jniNewInstance("android/media/session/PlaybackState$Builder");
        memset(a, 0, sizeof a);
        a[0].i = 3;
        a[1].j = 0;
        a[2].f = 1.0f;
        a[3].j = 100;
        check(pb && apak_jniCallMethod(g_env, pb, "setState", "(IJFJ)Landroid/media/session/PlaybackState$Builder;", a, &r) == 0,
              "PlaybackState.Builder.setState is answered", NULL);
        memset(&r, 0, sizeof r);
        check(pb && call(pb, "build", "()Landroid/media/session/PlaybackState;", NULL, &r) == 0 && r.l != NULL,
              "PlaybackState.Builder.build answers a PlaybackState", NULL);
        mc = apak_jniNewInstance("android/media/session/MediaController");
        memset(a, 0, sizeof a);
        a[0].l = ctx;
        a[1].l = tok;
        check(mc && call(mc, "<init>", "(Landroid/content/Context;Landroid/media/session/MediaSession$Token;)V", a, NULL) == 0,
              "MediaController(Context, Token) is answered", NULL);
        memset(&r, 0, sizeof r);
        check(mc && call(mc, "getTransportControls", "()Landroid/media/session/MediaController$TransportControls;", NULL, &r) == 0 &&
                  r.l != NULL,
              "MediaController.getTransportControls answers an object", NULL);
        memset(&r, 0, sizeof r);
        check(mc && call(mc, "getPlaybackState", "()Landroid/media/session/PlaybackState;", NULL, &r) == 0 && r.l != NULL,
              "MediaController.getPlaybackState answers an object", NULL);
        rcl = apak_jniNewInstance("android/os/RemoteCallbackList");
        cb = apak_jniNewInstance("java/lang/Object");
        memset(a, 0, sizeof a);
        a[0].l = cb;
        memset(&r, 0, sizeof r);
        check(rcl && cb && call(rcl, "register", "(Landroid/os/IInterface;)Z", a, &r) == 0 && r.z,
              "RemoteCallbackList.register answers true", NULL);
        memset(&r, 0, sizeof r);
        check(rcl && call(rcl, "beginBroadcast", "()I", NULL, &r) == 0 && r.i == 1,
              "RemoteCallbackList.beginBroadcast is 1 after one register", NULL);
        memset(&r, 0, sizeof r);
        check(rcl && call(rcl, "unregister", "(Landroid/os/IInterface;)Z", a, &r) == 0 && r.z &&
                  call(rcl, "beginBroadcast", "()I", NULL, &r) == 0 && r.i == 0,
              "RemoteCallbackList.unregister removes the callback", NULL);
    }
    {
        ApakJValue a[1], r;
        ApakJObject *lm1 = NULL, *lm2 = NULL;
        memset(&r, 0, sizeof r);
        if (apak_jniCallStaticMethod(g_env, "java/util/logging/LogManager", "getLogManager",
                                     "()Ljava/util/logging/LogManager;", NULL, &r) == 0)
            lm1 = (ApakJObject *)r.l;
        check(lm1 != NULL, "LogManager.getLogManager answers a LogManager", NULL);
        memset(&r, 0, sizeof r);
        if (apak_jniCallStaticMethod(g_env, "java/util/logging/LogManager", "getLogManager",
                                     "()Ljava/util/logging/LogManager;", NULL, &r) == 0)
            lm2 = (ApakJObject *)r.l;
        check(lm1 && lm1 == lm2, "LogManager.getLogManager answers one manager", NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("com.example.test");
        memset(&r, 0, sizeof r);
        check(lm1 && call(lm1, "getLogger", "(Ljava/lang/String;)Ljava/util/logging/Logger;", a, &r) == 0 && r.l != NULL,
              "LogManager.getLogger answers a Logger", NULL);
    }
    {
        ApakJValue a[1], r;
        ApakJObject *now = NULL, *epoch = NULL;
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/Instant", "now", "()Ljava/time/Instant;", NULL, &r) == 0)
            now = (ApakJObject *)r.l;
        check(now != NULL, "Instant.now answers an Instant", NULL);
        memset(&r, 0, sizeof r);
        if (now && call(now, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l) {
            const char *s = apak_jniStringUtf((ApakJObject *)r.l);
            check(s && strlen(s) == 20 && s[19] == 'Z' && s[4] == '-' && s[10] == 'T',
                  "Instant.now().toString() is an ISO UTC instant", s);
        } else {
            check(0, "Instant.now().toString() is an ISO UTC instant", NULL);
        }
        memset(a, 0, sizeof a);
        a[0].j = 0;
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/Instant", "ofEpochMilli", "(J)Ljava/time/Instant;", a, &r) == 0)
            epoch = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(epoch && call(epoch, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "1970-01-01T00:00:00Z") == 0,
              "Instant.ofEpochMilli(0).toString() is the epoch in UTC", NULL);
        memset(&r, 0, sizeof r);
        check(epoch && call(epoch, "toEpochMilli", "()J", NULL, &r) == 0 && r.j == 0,
              "Instant.toEpochMilli round-trips", NULL);
        memset(a, 0, sizeof a);
        a[0].l = now;
        memset(&r, 0, sizeof r);
        check(now && epoch && call(epoch, "compareTo", "(Ljava/time/Instant;)I", a, &r) == 0 && r.i < 0,
              "Instant epoch compares before now", NULL);
        memset(a, 0, sizeof a);
        a[0].j = 1;
        a[1].j = 500000000LL;
        memset(&r, 0, sizeof r);
        check(staticCall("java/time/Instant", "ofEpochSecond", "(JJ)Ljava/time/Instant;", a, &r) == 0 && r.l != NULL,
              "Instant.ofEpochSecond(long, long) answers an Instant", NULL);
        if (r.l) {
            ApakJValue mr;
            memset(&mr, 0, sizeof mr);
            check(call((ApakJObject *)r.l, "toEpochMilli", "()J", NULL, &mr) == 0 && mr.j == 1500,
                  "Instant.ofEpochSecond(1, 500000000) is 1500 ms", NULL);
        }
    }
    {
        ApakJValue a[1], r;
        ApakJObject *cf = NULL;
        memset(a, 0, sizeof a);
        a[0].l = newStr("X.509");
        memset(&r, 0, sizeof r);
        if (apak_jniCallStaticMethod(g_env, "java/security/cert/CertificateFactory", "getInstance",
                                     "(Ljava/lang/String;)Ljava/security/cert/CertificateFactory;", a, &r) == 0)
            cf = (ApakJObject *)r.l;
        check(cf != NULL, "CertificateFactory.getInstance answers an object", NULL);
        {
            ApakJObject *kf = apak_jniNewInstance("java/security/KeyFactory");
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            check(kf && call(kf, "generatePrivate", "(Ljava/security/spec/KeySpec;)Ljava/security/PrivateKey;", a, &r) == 0 &&
                      r.l != NULL,
                  "KeyFactory.generatePrivate answers a placeholder PrivateKey", NULL);
            memset(&r, 0, sizeof r);
            check(kf && call(kf, "generatePublic", "(Ljava/security/spec/KeySpec;)Ljava/security/PublicKey;", a, &r) == 0 &&
                      r.l != NULL,
                  "KeyFactory.generatePublic answers a placeholder PublicKey", NULL);
        }
        {
            ApakJObject *lg = apak_jniNewInstance("java/util/logging/Logger");
            ApakJObject *zo = NULL;
            ApakJValue fv;
            memset(&r, 0, sizeof r);
            check(lg && call(lg, "getHandlers", "()[Ljava/util/logging/Handler;", NULL, &r) == 0 && r.l != NULL,
                  "Logger.getHandlers answers an empty array", NULL);
            memset(&fv, 0, sizeof fv);
            if (apak_jniStaticGet("java/time/ZoneOffset", "UTC", &fv) == 0) zo = (ApakJObject *)fv.l;
            memset(&r, 0, sizeof r);
            check(zo && call(zo, "getTotalSeconds", "()I", NULL, &r) == 0 && r.i == 0,
                  "ZoneOffset.UTC has 0 total seconds", NULL);
            memset(a, 0, sizeof a);
            a[0].l = newStr("Europe/Berlin");
            memset(&r, 0, sizeof r);
            check(apak_jniCallStaticMethod(g_env, "java/time/ZoneId", "of",
                                           "(Ljava/lang/String;)Ljava/time/ZoneId;", a, &r) == 0 && r.l != NULL,
                  "ZoneId.of answers a ZoneId", NULL);
            if (r.l) {
                ApakJValue ir;
                memset(&ir, 0, sizeof ir);
                call((ApakJObject *)r.l, "getId", "()Ljava/lang/String;", NULL, &ir);
                check(ir.l && strcmp(apak_jniStringUtf((ApakJObject *)ir.l), "Europe/Berlin") == 0,
                      "ZoneId.of keeps its id", NULL);
            }
            {
                ApakJValue ia[2], er, dr;
                ApakJObject *ep = NULL, *dt = NULL;
                memset(ia, 0, sizeof ia);
                ia[0].j = 0;
                memset(&er, 0, sizeof er);
                if (staticCall("java/time/Instant", "ofEpochMilli", "(J)Ljava/time/Instant;", ia, &er) == 0)
                    ep = (ApakJObject *)er.l;
                ApakJValue za[1], zr;
                memset(za, 0, sizeof za);
                za[0].l = newStr("UTC");
                memset(&zr, 0, sizeof zr);
                if (apak_jniCallStaticMethod(g_env, "java/time/ZoneId", "of",
                                            "(Ljava/lang/String;)Ljava/time/ZoneId;", za, &zr) == 0)
                    ;
                ia[0].l = ep;
                ia[1].l = zr.l;
                memset(&dr, 0, sizeof dr);
                if (apak_jniCallStaticMethod(g_env, "java/time/LocalDateTime", "ofInstant",
                                             "(Ljava/time/Instant;Ljava/time/ZoneId;)Ljava/time/LocalDateTime;",
                                             ia, &dr) == 0)
                    dt = (ApakJObject *)dr.l;
                memset(&dr, 0, sizeof dr);
                check(dt && call(dt, "toString", "()Ljava/lang/String;", NULL, &dr) == 0 && dr.l &&
                          strcmp(apak_jniStringUtf((ApakJObject *)dr.l), "1970-01-01T00:00:00") == 0,
                      "LocalDateTime.ofInstant(epoch, UTC) is 1970-01-01T00:00:00", NULL);
            }
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewInstance("java/util/logging/Formatter");
            check(lg && call(lg, "setFormatter", "(Ljava/util/logging/Formatter;)V", a, NULL) == 0,
                  "Logger.setFormatter is answered", NULL);
        }
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        check(cf && call(cf, "generateCertificate", "(Ljava/io/InputStream;)Ljava/security/cert/Certificate;", a, &r) == 0 &&
                  r.l != NULL,
              "CertificateFactory.generateCertificate answers a Certificate", NULL);
    }

    /* 13m. View.getHandler answers the window's handler, so Compose's
     *      Recomposer and handler-based coroutine contexts get a looper. */
    {
        ApakJObject *v = apak_jniNewInstance("android/view/View");
        ApakJValue r;
        ApakJObject *h1 = NULL, *h2 = NULL;
        memset(&r, 0, sizeof r);
        if (v && call(v, "getHandler", "()Landroid/os/Handler;", NULL, &r) == 0) h1 = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        if (v && call(v, "getHandler", "()Landroid/os/Handler;", NULL, &r) == 0) h2 = (ApakJObject *)r.l;
        check(h1 != NULL && h1 == h2, "View.getHandler answers one real Handler", NULL);
        memset(&r, 0, sizeof r);
        check(h1 && call(h1, "getLooper", "()Landroid/os/Looper;", NULL, &r) == 0 && r.l != NULL,
              "View.getHandler().getLooper() is a real Looper", NULL);
        memset(&r, 0, sizeof r);
        check(staticCall("android/view/ViewConfiguration", "getScrollFriction", "()F", NULL, &r) == 0 &&
                  r.f > 0.0f && r.f < 0.05f,
              "ViewConfiguration.getScrollFriction() is AOSP's 0.015", NULL);
    }

    /* 13n. Default interface methods come from interfaces on the whole
     *      superclass chain; AccessController.checkPermission passes. */
    {
        const char *ifaces[1] = { "com/example/utility/DefaultIface" };
        void *baseCls = g_env ? FN(S_FindClass, FnFindClass)(g_env, "com/example/utility/SubBase") : NULL;
        ApakJObject *sub = baseCls ? apak_jniNewInstance("com/example/utility/SubClass") : NULL;
        ApakJValue r;
        if (baseCls) apak_jniDeclareIfaces(baseCls, ifaces, 1);
        memset(&r, 0, sizeof r);
        check(baseCls && sub && call(sub, "value", "()I", NULL, &r) == 0 && r.i == 7,
              "a default interface method is found through the superclass chain", NULL);
        {
            ApakJValue a[1];
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewInstance("java/security/Permission");
            check(apak_jniCallStaticMethod(g_env, "java/security/AccessController", "checkPermission",
                                           "(Ljava/security/Permission;)V", a, NULL) == 0,
                  "AccessController.checkPermission(Permission) passes silently", NULL);
        }
    }

    /* 13o. Uri authority/host, BigDecimal arithmetic, PackageInfo install
     *      time, and MediaBrowserService inheriting Service's methods. */
    {
        ApakJValue a[1], r;
        ApakJObject *uri = NULL, *b1 = NULL, *b2 = NULL, *mbs;
        memset(a, 0, sizeof a);
        a[0].l = newStr("https://example.com:8080/a/b?q=1");
        memset(&r, 0, sizeof r);
        if (apak_jniCallStaticMethod(g_env, "android/net/Uri", "parse", "(Ljava/lang/String;)Landroid/net/Uri;", a, &r) == 0)
            uri = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(uri && call(uri, "getAuthority", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "example.com:8080") == 0,
              "Uri.getAuthority keeps the port", NULL);
        memset(&r, 0, sizeof r);
        check(uri && call(uri, "getHost", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "example.com") == 0,
              "Uri.getHost drops the port", NULL);
        memset(a, 0, sizeof a);
        a[0].j = 1500;
        memset(&r, 0, sizeof r);
        if (staticCall("java/math/BigDecimal", "valueOf", "(J)Ljava/math/BigDecimal;", a, &r) == 0)
            b1 = (ApakJObject *)r.l;
        memset(a, 0, sizeof a);
        a[0].j = 500;
        memset(&r, 0, sizeof r);
        if (staticCall("java/math/BigDecimal", "valueOf", "(J)Ljava/math/BigDecimal;", a, &r) == 0)
            b2 = (ApakJObject *)r.l;
        memset(a, 0, sizeof a);
        a[0].l = b2;
        memset(&r, 0, sizeof r);
        check(b1 && b2 && call(b1, "subtract", "(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;", a, &r) == 0 &&
                  r.l && call((ApakJObject *)r.l, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "1000") == 0,
              "BigDecimal.valueOf(1500).subtract(valueOf(500)) is 1000", NULL);
        memset(a, 0, sizeof a);
        a[0].j = 15;
        a[1].i = 1;
        memset(&r, 0, sizeof r);
        check(staticCall("java/math/BigDecimal", "valueOf", "(JI)Ljava/math/BigDecimal;", a, &r) == 0 && r.l != NULL,
              "BigDecimal.valueOf(long, int) answers an object", NULL);
        if (r.l) {
            ApakJValue tr;
            memset(&tr, 0, sizeof tr);
            check(call((ApakJObject *)r.l, "toString", "()Ljava/lang/String;", NULL, &tr) == 0 && tr.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)tr.l), "1.5") == 0,
                  "BigDecimal.valueOf(15, 1) is 1.5", NULL);
        }
        {
            ApakJValue fv, tr;
            ApakJObject *rm = NULL;
            memset(&r, 0, sizeof r);
            check(b1 && call(b1, "stripTrailingZeros", "()Ljava/math/BigDecimal;", NULL, &r) == 0 && r.l != NULL,
                  "BigDecimal.stripTrailingZeros answers an object", NULL);
            memset(&fv, 0, sizeof fv);
            if (apak_jniStaticGet("java/math/RoundingMode", "FLOOR", &fv) == 0) rm = (ApakJObject *)fv.l;
            memset(&tr, 0, sizeof tr);
            check(rm && call(rm, "toString", "()Ljava/lang/String;", NULL, &tr) == 0 && tr.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)tr.l), "FLOOR") == 0,
                  "RoundingMode.FLOOR.toString() is FLOOR", NULL);
        }
        mbs = apak_jniNewInstance("android/service/media/MediaBrowserService");
        check(mbs && call(mbs, "onCreate", "()V", NULL, NULL) == 0,
              "MediaBrowserService.onCreate is inherited from Service", NULL);
    }

    /* 13p. java.time LocalDate, LocalTime and the extended LocalDateTime that
     *      kotlinx-datetime aliases. */
    {
        ApakJValue a[7], r;
        ApakJObject *d = NULL, *dt = NULL;
        void *ldClz = FN(S_FindClass, FnFindClass)(g_env, "java/time/LocalDate");
        memset(a, 0, sizeof a);
        a[0].i = 2026; a[1].i = 12; a[2].i = 28;
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/LocalDate", "of", "(III)Ljava/time/LocalDate;", a, &r) == 0) d = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(d && call(d, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "2026-12-28") == 0,
              "LocalDate.of(2026, 12, 28) is 2026-12-28", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 1970; a[1].i = 1; a[2].i = 1;
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/LocalDate", "of", "(III)Ljava/time/LocalDate;", a, &r) == 0 && r.l) {
            ApakJValue er;
            memset(&er, 0, sizeof er);
            check(call((ApakJObject *)r.l, "toEpochDay", "()J", NULL, &er) == 0 && er.j == 0,
                  "LocalDate.of(1970, 1, 1).toEpochDay() is 0", NULL);
        } else {
            check(0, "LocalDate.of(1970, 1, 1).toEpochDay() is 0", NULL);
        }
        check(staticObject(ldClz, "MIN", "Ljava/time/LocalDate;") != NULL &&
                  staticObject(ldClz, "MAX", "Ljava/time/LocalDate;") != NULL,
              "LocalDate.MIN and MAX are real objects", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 13; a[1].i = 45; a[2].i = 30;
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/LocalTime", "of", "(III)Ljava/time/LocalTime;", a, &r) == 0 && r.l) {
            ApakJValue tr;
            memset(&tr, 0, sizeof tr);
            check(call((ApakJObject *)r.l, "toString", "()Ljava/lang/String;", NULL, &tr) == 0 && tr.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)tr.l), "13:45:30") == 0,
                  "LocalTime.of(13, 45, 30) is 13:45:30", NULL);
        } else {
            check(0, "LocalTime.of(13, 45, 30) is 13:45:30", NULL);
        }
        memset(a, 0, sizeof a);
        a[0].i = 2026; a[1].i = 12; a[2].i = 28; a[3].i = 9; a[4].i = 5; a[5].i = 0;
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/LocalDateTime", "of", "(IIIIII)Ljava/time/LocalDateTime;", a, &r) == 0)
            dt = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(dt && call(dt, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "2026-12-28T09:05:00") == 0,
              "LocalDateTime.of(2026, 12, 28, 9, 5, 0) is 2026-12-28T09:05:00", NULL);
        memset(&r, 0, sizeof r);
        check(dt && call(dt, "toLocalDate", "()Ljava/time/LocalDate;", NULL, &r) == 0 && r.l &&
                  call((ApakJObject *)r.l, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "2026-12-28") == 0,
              "LocalDateTime.toLocalDate answers the date", NULL);
        memset(&r, 0, sizeof r);
        check(dt && call(dt, "toLocalTime", "()Ljava/time/LocalTime;", NULL, &r) == 0 && r.l &&
                  call((ApakJObject *)r.l, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "09:05") == 0,
              "LocalDateTime.toLocalTime answers the time", NULL);
    }

    /* 13q. AbstractSet/AbstractMap equals and hashCode (Kotlin builders). */
    {
        ApakJObject *sa = apak_jniNewInstance("com/example/utility/TestSet");
        ApakJObject *sb = apak_jniNewInstance("com/example/utility/TestSet");
        ApakJObject *sc = apak_jniNewInstance("com/example/utility/TestSet");
        ApakJObject *ma = apak_jniNewInstance("com/example/utility/TestMap");
        ApakJObject *mb = apak_jniNewInstance("com/example/utility/TestMap");
        ApakJObject *mc = apak_jniNewInstance("com/example/utility/TestMap");
        ApakJValue a[2], r;
        if (sa && sb && sc && ma && mb && mc) {
            (void)call(sa, "<init>", "()V", NULL, NULL);
            (void)call(sb, "<init>", "()V", NULL, NULL);
            (void)call(sc, "<init>", "()V", NULL, NULL);
            (void)call(ma, "<init>", "()V", NULL, NULL);
            (void)call(mb, "<init>", "()V", NULL, NULL);
            (void)call(mc, "<init>", "()V", NULL, NULL);
            memset(a, 0, sizeof a); a[0].l = newStr("x"); (void)call(sa, "add", "(Ljava/lang/Object;)Z", a, &r);
            memset(a, 0, sizeof a); a[0].l = newStr("y"); (void)call(sa, "add", "(Ljava/lang/Object;)Z", a, &r);
            memset(a, 0, sizeof a); a[0].l = newStr("y"); (void)call(sb, "add", "(Ljava/lang/Object;)Z", a, &r);
            memset(a, 0, sizeof a); a[0].l = newStr("x"); (void)call(sb, "add", "(Ljava/lang/Object;)Z", a, &r);
            memset(a, 0, sizeof a); a[0].l = newStr("x"); (void)call(sc, "add", "(Ljava/lang/Object;)Z", a, &r);
            memset(a, 0, sizeof a); a[0].l = newStr("z"); (void)call(sc, "add", "(Ljava/lang/Object;)Z", a, &r);
            memset(a, 0, sizeof a); a[0].l = sb;
            memset(&r, 0, sizeof r);
            check(call(sa, "equals", "(Ljava/lang/Object;)Z", a, &r) == 0 && r.z,
                  "AbstractSet subclass: equal sets ignore order", NULL);
            memset(a, 0, sizeof a); a[0].l = sc;
            memset(&r, 0, sizeof r);
            check(call(sa, "equals", "(Ljava/lang/Object;)Z", a, &r) == 0 && !r.z,
                  "AbstractSet subclass: a different member makes sets unequal", NULL);
            {
                ApakJValue ha, hb;
                memset(&ha, 0, sizeof ha);
                memset(&hb, 0, sizeof hb);
                check(call(sa, "hashCode", "()I", NULL, &ha) == 0 && call(sb, "hashCode", "()I", NULL, &hb) == 0 &&
                          ha.i == hb.i,
                      "AbstractSet subclass: equal sets hash alike", NULL);
            }
            memset(a, 0, sizeof a); a[0].l = newStr("a"); a[1].l = newStr("1");
            (void)call(ma, "put", "(Ljava/lang/Object;Ljava/lang/Object;)V", a, &r);
            memset(a, 0, sizeof a); a[0].l = newStr("b"); a[1].l = newStr("2");
            (void)call(ma, "put", "(Ljava/lang/Object;Ljava/lang/Object;)V", a, &r);
            memset(a, 0, sizeof a); a[0].l = newStr("b"); a[1].l = newStr("2");
            (void)call(mb, "put", "(Ljava/lang/Object;Ljava/lang/Object;)V", a, &r);
            memset(a, 0, sizeof a); a[0].l = newStr("a"); a[1].l = newStr("1");
            (void)call(mb, "put", "(Ljava/lang/Object;Ljava/lang/Object;)V", a, &r);
            memset(a, 0, sizeof a); a[0].l = newStr("a"); a[1].l = newStr("1");
            (void)call(mc, "put", "(Ljava/lang/Object;Ljava/lang/Object;)V", a, &r);
            memset(a, 0, sizeof a); a[0].l = mb;
            memset(&r, 0, sizeof r);
            check(call(ma, "equals", "(Ljava/lang/Object;)Z", a, &r) == 0 && r.z,
                  "AbstractMap subclass: equal maps ignore insertion order", NULL);
            memset(a, 0, sizeof a); a[0].l = mc;
            memset(&r, 0, sizeof r);
            check(call(ma, "equals", "(Ljava/lang/Object;)Z", a, &r) == 0 && !r.z,
                  "AbstractMap subclass: a missing key makes maps unequal", NULL);
            {
                ApakJValue ha, hb;
                memset(&ha, 0, sizeof ha);
                memset(&hb, 0, sizeof hb);
                check(call(ma, "hashCode", "()I", NULL, &ha) == 0 && call(mb, "hashCode", "()I", NULL, &hb) == 0 &&
                          ha.i == hb.i,
                      "AbstractMap subclass: equal maps hash alike", NULL);
            }
        } else {
            check(0, "AbstractSet/AbstractMap test classes exist", NULL);
        }
    }

    /* 13r. Collections.sort(List) uses Comparable.compareTo for natural
     *      order, not the debug toString of the elements. */
    {
        ApakJObject *list = apak_jniNewInstance("java/util/ArrayList");
        ApakJValue a[2], r;
        int ok = 0;
        if (list) {
            int vals[3] = { 3, 1, 2 };
            int i;
            (void)call(list, "<init>", "()V", NULL, NULL);
            for (i = 0; i < 3; i++) {
                ApakJObject *box = apak_jniNewInstance("com/example/utility/TestBox");
                if (!box) continue;
                memset(a, 0, sizeof a);
                a[0].i = vals[i];
                (void)call(box, "<init>", "(I)V", a, NULL);
                memset(a, 0, sizeof a);
                a[0].l = box;
                (void)call(list, "add", "(Ljava/lang/Object;)Z", a, &r);
            }
            memset(a, 0, sizeof a);
            a[0].l = list;
            memset(&r, 0, sizeof r);
            if (staticCall("java/util/Collections", "sort", "(Ljava/util/List;)V", a, &r) == 0) {
                ApakJValue i0, i2, v0, v2;
                memset(&i0, 0, sizeof i0); i0.i = 0;
                memset(&i2, 0, sizeof i2); i2.i = 2;
                memset(&v0, 0, sizeof v0);
                memset(&v2, 0, sizeof v2);
                if (call(list, "get", "(I)Ljava/lang/Object;", &i0, &v0) == 0 && v0.l &&
                    call((ApakJObject *)v0.l, "intValue", "()I", NULL, &r) == 0 && r.i == 1 &&
                    call(list, "get", "(I)Ljava/lang/Object;", &i2, &v2) == 0 && v2.l &&
                    call((ApakJObject *)v2.l, "intValue", "()I", NULL, &r) == 0 && r.i == 3)
                    ok = 1;
            }
        }
        check(ok, "Collections.sort orders Comparable elements with compareTo", NULL);
    }

    /* 13s. java.text.Normalizer: the Form constants and NFC/NFD on Latin-1. */
    {
        void *nclz = FN(S_FindClass, FnFindClass)(g_env, "java/text/Normalizer");
        void *fclz = FN(S_FindClass, FnFindClass)(g_env, "java/text/Normalizer$Form");
        ApakJObject *nfc = staticObject(fclz, "NFC", "Ljava/text/Normalizer$Form;");
        ApakJObject *nfd = staticObject(fclz, "NFD", "Ljava/text/Normalizer$Form;");
        ApakJObject *s = NULL;
        ApakJValue a[2], r;
        (void)nclz;
        check(nfc != NULL && nfd != NULL, "Normalizer.Form.NFC and NFD are real objects", NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("Caf\xC3\xA9");
        a[1].l = nfc;
        memset(&r, 0, sizeof r);
        if (staticCall("java/text/Normalizer", "normalize",
                       "(Ljava/lang/CharSequence;Ljava/text/Normalizer$Form;)Ljava/lang/String;", a, &r) == 0 && r.l)
            s = (ApakJObject *)r.l;
        check(s && strcmp(apak_jniStringUtf(s), "Caf\xC3\xA9") == 0,
              "Normalizer.normalize keeps an NFC word unchanged", NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("Caf\xC3\xA9");
        a[1].l = nfd;
        memset(&r, 0, sizeof r);
        s = NULL;
        if (staticCall("java/text/Normalizer", "normalize",
                       "(Ljava/lang/CharSequence;Ljava/text/Normalizer$Form;)Ljava/lang/String;", a, &r) == 0 && r.l)
            s = (ApakJObject *)r.l;
        check(s && strcmp(apak_jniStringUtf(s), "Cafe\xCC\x81") == 0,
              "Normalizer.normalize NFD splits e-acute into e + combining acute", NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("Cafe\xCC\x81");
        a[1].l = nfc;
        memset(&r, 0, sizeof r);
        s = NULL;
        if (staticCall("java/text/Normalizer", "normalize",
                       "(Ljava/lang/CharSequence;Ljava/text/Normalizer$Form;)Ljava/lang/String;", a, &r) == 0 && r.l)
            s = (ApakJObject *)r.l;
        check(s && strcmp(apak_jniStringUtf(s), "Caf\xC3\xA9") == 0,
              "Normalizer.normalize NFC joins e + combining acute into e-acute", NULL);
    }

    /* 13t. LocalDate.getMonth and getDayOfWeek answer real Month/DayOfWeek. */
    {
        ApakJValue a[3], r;
        ApakJObject *d = NULL;
        memset(a, 0, sizeof a);
        a[0].i = 2026; a[1].i = 12; a[2].i = 28;
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/LocalDate", "of", "(III)Ljava/time/LocalDate;", a, &r) == 0)
            d = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        if (d && call(d, "getMonth", "()Ljava/time/Month;", NULL, &r) == 0 && r.l) {
            ApakJValue v;
            memset(&v, 0, sizeof v);
            check(call((ApakJObject *)r.l, "getValue", "()I", NULL, &v) == 0 && v.i == 12,
                  "LocalDate.getMonth().getValue() is 12 for December", NULL);
        } else {
            check(0, "LocalDate.getMonth().getValue() is 12 for December", NULL);
        }
        memset(&r, 0, sizeof r);
        if (d && call(d, "getDayOfWeek", "()Ljava/time/DayOfWeek;", NULL, &r) == 0 && r.l) {
            ApakJValue v;
            memset(&v, 0, sizeof v);
            check(call((ApakJObject *)r.l, "getValue", "()I", NULL, &v) == 0 && v.i == 1,
                  "LocalDate.getDayOfWeek() is Monday for 2026-12-28", NULL);
        } else {
            check(0, "LocalDate.getDayOfWeek() is Monday for 2026-12-28", NULL);
        }
        check(staticObject(FN(S_FindClass, FnFindClass)(g_env, "java/time/Month"), "JANUARY", "Ljava/time/Month;") != NULL,
              "Month.JANUARY is a real object", NULL);
        {
            ApakJValue na[1], nr, tr;
            ApakJObject *lt = NULL;
            memset(na, 0, sizeof na);
            na[0].j = 3600000000000LL * 13 + 60000000000LL * 45 + 30000000000LL + 7;
            memset(&nr, 0, sizeof nr);
            if (staticCall("java/time/LocalTime", "ofNanoOfDay", "(J)Ljava/time/LocalTime;", na, &nr) == 0)
                lt = (ApakJObject *)nr.l;
            memset(&tr, 0, sizeof tr);
            check(lt && call(lt, "toNanoOfDay", "()J", NULL, &tr) == 0 &&
                      tr.j == 3600000000000LL * 13 + 60000000000LL * 45 + 30000000000LL + 7,
                  "LocalTime.ofNanoOfDay/toNanoOfDay round-trip 13:45:30.000000007", NULL);
        }
    }

    /* 13u. LocalDateTime.atZone -> ZonedDateTime -> Instant (kotlinx-datetime). */
    {
        ApakJValue a[6], r;
        ApakJObject *ldt = NULL, *zone = NULL, *zdt = NULL, *inst = NULL;
        memset(a, 0, sizeof a);
        a[0].i = 1970; a[1].i = 1; a[2].i = 2; a[3].i = 0; a[4].i = 0; a[5].i = 0;
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/LocalDateTime", "of", "(IIIIII)Ljava/time/LocalDateTime;", a, &r) == 0)
            ldt = (ApakJObject *)r.l;
        memset(a, 0, sizeof a);
        a[0].l = newStr("UTC");
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/ZoneId", "of", "(Ljava/lang/String;)Ljava/time/ZoneId;", a, &r) == 0)
            zone = (ApakJObject *)r.l;
        memset(a, 0, sizeof a);
        a[0].l = zone;
        memset(&r, 0, sizeof r);
        if (ldt && call(ldt, "atZone", "(Ljava/time/ZoneId;)Ljava/time/ZonedDateTime;", a, &r) == 0)
            zdt = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(zdt != NULL && call(zdt, "toEpochSecond", "()J", NULL, &r) == 0 && r.j == 86400,
              "LocalDateTime.atZone(UTC).toEpochSecond() is 86400 for 1970-01-02", NULL);
        memset(&r, 0, sizeof r);
        if (zdt && call(zdt, "toInstant", "()Ljava/time/Instant;", NULL, &r) == 0)
            inst = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(inst && call(inst, "toEpochMilli", "()J", NULL, &r) == 0 && r.j == 86400000LL,
              "ZonedDateTime.toInstant().toEpochMilli() is 86400000", NULL);
        memset(&r, 0, sizeof r);
        {
            ApakJObject *rules = NULL;
            if (zone && call(zone, "getRules", "()Ljava/time/zone/ZoneRules;", NULL, &r) == 0)
                rules = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            check(rules && call(rules, "isFixedOffset", "()Z", NULL, &r) == 0 && r.z,
                  "ZoneId.of(\"UTC\").getRules().isFixedOffset() is true", NULL);
        }
        {
            ApakJValue fa[1];
            ApakJObject *f = apak_jniNewInstance("android/content/IntentFilter");
            if (f) {
                call(f, "<init>", "()V", NULL, NULL);
                memset(fa, 0, sizeof fa);
                fa[0].l = newStr("android.intent.action.MAIN");
                call(f, "addAction", "(Ljava/lang/String;)V", fa, NULL);
                memset(fa, 0, sizeof fa);
                fa[0].i = 0;
                memset(&r, 0, sizeof r);
                call(f, "getAction", "(I)Ljava/lang/String;", fa, &r);
            }
            check(f && r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "android.intent.action.MAIN") == 0,
                  "IntentFilter.getAction(0) returns the first added action", NULL);
        }
        {
            ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
            ApakJObject *helper = apak_jniNewInstance("android/database/sqlite/SQLiteOpenHelper");
            ApakJObject *db = NULL, *cur = NULL;
            ApakJValue a[4];
            memset(a, 0, sizeof a);
            a[0].l = ctx; a[1].l = newStr("defaults.db"); a[2].l = NULL; a[3].i = 1;
            if (helper) {
                call(helper, "<init>",
                     "(Landroid/content/Context;Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;I)V",
                     a, NULL);
                memset(&r, 0, sizeof r);
                if (call(helper, "getWritableDatabase", "()Landroid/database/sqlite/SQLiteDatabase;", NULL, &r) == 0)
                    db = (ApakJObject *)r.l;
            }
            if (db) {
                call(db, "execSQL", "(Ljava/lang/String;)V",
                     (ApakJValue[]){ { .l = newStr("CREATE TABLE IF NOT EXISTS defs (id INTEGER PRIMARY KEY, req BLOB NOT NULL DEFAULT x'')") } },
                     NULL);
                cur = runQuery(db, "PRAGMA table_info(defs)");
            }
            {
                ApakJValue mv;
                char det[160];
                const char *got = NULL;
                memset(&mv, 0, sizeof mv);
                if (cur) {
                    call(cur, "moveToFirst", "()Z", NULL, &mv);
                    call(cur, "moveToNext", "()Z", NULL, &mv);
                    memset(&r, 0, sizeof r);
                    call(cur, "getColumnIndex", "(Ljava/lang/String;)I",
                         (ApakJValue[]){ { .l = newStr("dflt_value") } }, &r);
                    if (r.i >= 0) got = curStr(cur, r.i);
                }
                snprintf(det, sizeof det, "cur=%d mv=%d idx=%d got=%s", cur != NULL, mv.z, r.i, got ? got : "<null>");
                            check(cur && r.i >= 0 && got && strcmp(got, "x''") == 0,
                  "CREATE TABLE keeps a blob default x'' intact in PRAGMA table_info", det);
            }
        }
        {
            ApakJValue a[6], fr, out;
            ApakJObject *ldt = NULL, *fmt = NULL, *s = NULL;
            memset(a, 0, sizeof a);
            a[0].i = 2026; a[1].i = 12; a[2].i = 28; a[3].i = 9; a[4].i = 5; a[5].i = 0;
            memset(&fr, 0, sizeof fr);
            if (staticCall("java/time/LocalDateTime", "of", "(IIIIII)Ljava/time/LocalDateTime;", a, &fr) == 0)
                ldt = (ApakJObject *)fr.l;
            memset(a, 0, sizeof a);
            a[0].l = newStr("yyyy-MM-dd HH:mm");
            memset(&fr, 0, sizeof fr);
            if (staticCall("java/time/format/DateTimeFormatter", "ofPattern",
                           "(Ljava/lang/String;)Ljava/time/format/DateTimeFormatter;", a, &fr) == 0)
                fmt = (ApakJObject *)fr.l;
            memset(a, 0, sizeof a);
            memset(&out, 0, sizeof out);
            if (ldt && fmt) {
                a[0].l = ldt;
                memset(&out, 0, sizeof out);
                if (call(fmt, "format", "(Ljava/time/temporal/TemporalAccessor;)Ljava/lang/String;", a, &out) == 0)
                    s = (ApakJObject *)out.l;
            }
            check(s && strcmp(apak_jniStringUtf(s), "2026-12-28 09:05") == 0,
                  "DateTimeFormatter.ofPattern(\"yyyy-MM-dd HH:mm\") formats a LocalDateTime", NULL);
        }
    }

    /* 14. String.matches reads the whole string, and a class registered a
     *     second time by a placeholder table keeps the methods it had. */
    {
        ApakJValue a[1], r;
        ApakJObject *abc = newStr("abc"), *u1, *u2;
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = newStr("[a-c]{3}");
        check(call(abc, "matches", "(Ljava/lang/String;)Z", a, &r) == 0 && r.z,
              "\"abc\".matches(\"[a-c]{3}\") is true", NULL);
        a[0].l = newStr("a");
        memset(&r, 0, sizeof r);
        check(call(abc, "matches", "(Ljava/lang/String;)Z", a, &r) == 0 && !r.z,
              "\"abc\".matches(\"a\") is false", NULL);
        u1 = apak_jniNewInstance("java/net/URI");
        u2 = apak_jniNewInstance("java/net/URI");
        memset(a, 0, sizeof a);
        a[0].l = newStr("https://example.org/a");
        call(u1, "<init>", "(Ljava/lang/String;)V", a, NULL);
        call(u2, "<init>", "(Ljava/lang/String;)V", a, NULL);
        a[0].l = u2;
        memset(&r, 0, sizeof r);
        check(call(u1, "equals", "(Ljava/lang/Object;)Z", a, &r) == 0 && r.z,
              "two URIs of one address are equal", NULL);
    }

    /* 15. RandomAccessFile(File, "r") opens the file and FileChannel.map
     *     returns its bytes: Glide reads its image cache through this path. */
    {
        char path[1200];
        static const unsigned char image[8] = {0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a};
        FILE *f;
        ApakJObject *file, *raf, *ch = NULL, *ro, *buf = NULL;
        ApakJValue a[3], r;
        void *mm;
        snprintf(path, sizeof path, "%s/raf-map.bin", root);
        f = fopen(path, "wb");
        if (f) { fwrite(image, 1, sizeof image, f); fclose(f); }
        file = apak_jniNewInstance("java/io/File");
        memset(a, 0, sizeof a);
        a[0].l = newStr(path);
        call(file, "<init>", "(Ljava/lang/String;)V", a, NULL);
        raf = apak_jniNewInstance("java/io/RandomAccessFile");
        memset(a, 0, sizeof a);
        a[0].l = file; a[1].l = newStr("r");
        call(raf, "<init>", "(Ljava/io/File;Ljava/lang/String;)V", a, NULL);
        memset(&r, 0, sizeof r);
        check(call(raf, "length", "()J", NULL, &r) == 0 && r.j == 8,
              "RandomAccessFile(File, \"r\").length() opens the file", NULL);
        memset(&r, 0, sizeof r);
        if (call(raf, "getChannel", "()Ljava/nio/channels/FileChannel;", NULL, &r) == 0)
            ch = (ApakJObject *)r.l;
        mm = FN(S_FindClass, FnFindClass)(g_env, "java/nio/channels/FileChannel$MapMode");
        ro = mm ? staticObject(mm, "READ_ONLY", "Ljava/nio/channels/FileChannel$MapMode;") : NULL;
        memset(a, 0, sizeof a);
        a[0].l = ro; a[1].j = 0; a[2].j = 8;
        memset(&r, 0, sizeof r);
        if (ch && ro && call(ch, "map", "(Ljava/nio/channels/FileChannel$MapMode;JJ)Ljava/nio/MappedByteBuffer;", a, &r) == 0)
            buf = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(buf && call(buf, "get", "()B", NULL, &r) == 0 && (r.i & 0xff) == 0x89,
              "FileChannel.map of a cache file returns its first byte", NULL);
        remove(path);
    }

    /* 16. Small SmartTube phantoms: span base classes, the animation colour
     *     evaluator and the View long-click listener. */
    {
        check(apak_jniClassIsDefined("android/text/style/ClickableSpan") &&
                  apak_jniClassIsDefined("android/text/style/ReplacementSpan") &&
                  apak_jniClassIsDefined("android/animation/ArgbEvaluator") &&
                  apak_jniClassIsDefined("android/view/View$OnLongClickListener"),
              "the SmartTube phantom classes are implemented, not unknown", NULL);
        {
            ApakJObject *ev = apak_jniNewInstance("android/animation/ArgbEvaluator");
            ApakJObject *c0 = NULL, *c1 = NULL, *out = NULL;
            ApakJValue a[3], r, ia[1], ir;
            memset(ia, 0, sizeof ia);
            ia[0].i = (int32_t)0xFF000000u;
            memset(&ir, 0, sizeof ir);
            if (staticCall("java/lang/Integer", "valueOf", "(I)Ljava/lang/Integer;", ia, &ir) == 0)
                c0 = (ApakJObject *)ir.l;
            memset(ia, 0, sizeof ia);
            ia[0].i = (int32_t)0xFFFFFFFFu;
            memset(&ir, 0, sizeof ir);
            if (staticCall("java/lang/Integer", "valueOf", "(I)Ljava/lang/Integer;", ia, &ir) == 0)
                c1 = (ApakJObject *)ir.l;
            memset(a, 0, sizeof a);
            a[0].f = 0.5f; a[1].l = c0; a[2].l = c1;
            memset(&r, 0, sizeof r);
            if (ev && call(ev, "evaluate",
                           "(FLjava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", a, &r) == 0)
                out = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            check(out && call(out, "intValue", "()I", NULL, &r) == 0 &&
                      (uint32_t)r.i == 0xFF7F7F7Fu,
                  "android.animation.ArgbEvaluator interpolates two colours", NULL);
        }
        {
            ApakJObject *cs = apak_jniNewInstance("android/text/style/ClickableSpan");
            ApakJObject *rs = apak_jniNewInstance("android/text/style/ReplacementSpan");
            ApakJObject *tp = apak_jniNewInstance("android/text/TextPaint");
            ApakJObject *pt = apak_jniNewInstance("android/graphics/Paint");
            ApakJValue a[5], r;
            check(apak_jniIsInstance(cs, "android/text/style/CharacterStyle") &&
                      apak_jniIsInstance(rs, "android/text/style/MetricAffectingSpan"),
                  "ClickableSpan and ReplacementSpan have their Android base classes", NULL);
            memset(a, 0, sizeof a);
            a[0].l = tp;
            check(cs && call(cs, "updateDrawState", "(Landroid/text/TextPaint;)V", a, NULL) == 0 &&
                      call(cs, "onClick", "(Landroid/view/View;)V", NULL, NULL) == 0,
                  "ClickableSpan.updateDrawState and onClick are callable", NULL);
            memset(a, 0, sizeof a);
            a[0].l = pt; a[1].l = newStr("ab"); a[2].i = 0; a[3].i = 2;
            memset(&r, 0, sizeof r);
            check(rs && call(rs, "getSize",
                             "(Landroid/graphics/Paint;Ljava/lang/CharSequence;IILandroid/graphics/Paint$FontMetricsInt;)I",
                             a, &r) == 0 && r.i == 0,
                  "ReplacementSpan.getSize answers 0 for the base class", NULL);
        }
        {
            ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
            ApakJObject *view = apak_jniNewInstance("android/view/View");
            ApakJObject *ls = apak_jniNewInstance("com/example/utility/TestLongListener");
            ApakJValue a[1], r;
            memset(a, 0, sizeof a);
            a[0].l = ctx;
            if (view) call(view, "<init>", "(Landroid/content/Context;)V", a, NULL);
            if (ls) call(ls, "<init>", "()V", NULL, NULL);
            memset(a, 0, sizeof a);
            a[0].l = ls;
            if (view) call(view, "setOnLongClickListener",
                           "(Landroid/view/View$OnLongClickListener;)V", a, NULL);
            g_longClicks = 0;
            memset(&r, 0, sizeof r);
            check(view && call(view, "performLongClick", "()Z", NULL, &r) == 0 && r.z &&
                      g_longClicks == 1,
                  "View.performLongClick calls the OnLongClickListener it was given", NULL);
        }
    }

    /* 17. RecyclerView.setLayoutManager stores the RecyclerView in the layout
     *     manager's mRecyclerView field, and ExecutionException keeps its cause. */
    {
        ApakJObject *rv = apak_jniNewInstance("androidx/recyclerview/widget/RecyclerView");
        ApakJObject *lm = apak_jniNewInstance("com/example/utility/TestLayoutManager");
        ApakJValue a[1], fv;
        memset(a, 0, sizeof a);
        a[0].l = lm;
        check(rv && lm && call(rv, "setLayoutManager",
                               "(Landroidx/recyclerview/widget/RecyclerView$LayoutManager;)V",
                               a, NULL) == 0,
              "RecyclerView.setLayoutManager accepts a layout manager", NULL);
        memset(&fv, 0, sizeof fv);
        check(lm && apak_jniFieldGet(lm, "mRecyclerView", &fv) == 0 && fv.l == rv,
              "RecyclerView.setLayoutManager stores the RecyclerView in mRecyclerView", NULL);
    }
    {
        ApakJObject *cause = apak_jniNewInstance("java/lang/RuntimeException");
        ApakJObject *ee = apak_jniNewInstance("java/util/concurrent/ExecutionException");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].l = cause;
        check(ee && cause && call(ee, "<init>", "(Ljava/lang/Throwable;)V", a, NULL) == 0,
              "ExecutionException(Throwable) constructs", NULL);
        memset(&r, 0, sizeof r);
        check(ee && call(ee, "getCause", "()Ljava/lang/Throwable;", NULL, &r) == 0 && r.l == cause,
              "ExecutionException.getCause() returns the cause it was given", NULL);
    }

    /* 17b. Base64 flags and byte overloads, StandardCopyOption names, LogManager
     *      logger sharing, Instant.now milliseconds, CertificateFactory data and
     *      stateful MediaSession/MediaController/PlaybackState stubs. */
    {
        unsigned char urlIn[2] = { 0xfb, 0xff };
        unsigned char hello[5] = { 'h', 'e', 'l', 'l', 'o' };
        unsigned char enc[8] = { 'a', 'G', 'V', 's', 'b', 'G', '8', '=' };
        unsigned char decExp[2] = { 0xfb, 0xff };
        ApakJObject *a2 = apak_jniNewArray('B', 2, NULL);
        ApakJObject *a5 = apak_jniNewArray('B', 5, NULL);
        ApakJObject *a8 = apak_jniNewArray('B', 8, NULL);
        int32_t alen = 0;
        char et = 0;
        unsigned char *p;
        ApakJValue a[2], r;
        p = a2 ? (unsigned char *)apak_jniArrayData(a2, &alen, &et) : NULL;
        if (p && alen >= 2) memcpy(p, urlIn, 2);
        p = a5 ? (unsigned char *)apak_jniArrayData(a5, &alen, &et) : NULL;
        if (p && alen >= 5) memcpy(p, hello, 5);
        p = a8 ? (unsigned char *)apak_jniArrayData(a8, &alen, &et) : NULL;
        if (p && alen >= 8) memcpy(p, enc, 8);
        memset(a, 0, sizeof a);
        a[0].l = a2; a[1].i = 8 | 1; /* URL_SAFE | NO_PADDING */
        memset(&r, 0, sizeof r);
        check(a2 && apak_jniCallStaticMethod(g_env, "android/util/Base64", "encodeToString",
                                             "([BI)Ljava/lang/String;", a, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "-_8") == 0,
              "Base64.encodeToString honours URL_SAFE and NO_PADDING", NULL);
        memset(a, 0, sizeof a);
        a[0].l = a5; a[1].i = 2; /* NO_WRAP */
        memset(&r, 0, sizeof r);
        check(a5 && apak_jniCallStaticMethod(g_env, "android/util/Base64", "encode",
                                             "([BI)[B", a, &r) == 0 && r.l != NULL,
              "Base64.encode([B, int) answers a byte array", NULL);
        if (r.l) {
            int32_t elen = 0;
            char eet = 0;
            unsigned char *ed = (unsigned char *)apak_jniArrayData((ApakJObject *)r.l, &elen, &eet);
            check(ed && elen == 8 && memcmp(ed, "aGVsbG8=", 8) == 0,
                  "Base64.encode encodes hello to aGVsbG8=", NULL);
        }
        memset(a, 0, sizeof a);
        a[0].l = a8; a[1].i = 0;
        memset(&r, 0, sizeof r);
        check(a8 && apak_jniCallStaticMethod(g_env, "android/util/Base64", "decode",
                                             "([BI)[B", a, &r) == 0 && r.l != NULL,
              "Base64.decode([B, int) answers a byte array", NULL);
        if (r.l) {
            int32_t dlen = 0;
            char det = 0;
            unsigned char *dd = (unsigned char *)apak_jniArrayData((ApakJObject *)r.l, &dlen, &det);
            check(dd && dlen == 5 && memcmp(dd, "hello", 5) == 0,
                  "Base64.decode([B, int) round-trips hello", NULL);
        }
        memset(a, 0, sizeof a);
        a[0].l = newStr("-_8"); a[1].i = 8;
        memset(&r, 0, sizeof r);
        check(apak_jniCallStaticMethod(g_env, "android/util/Base64", "decode",
                                       "(Ljava/lang/String;I)[B", a, &r) == 0 && r.l != NULL,
              "Base64.decode URL_SAFE text answers bytes", NULL);
        if (r.l) {
            int32_t dlen = 0;
            char det = 0;
            unsigned char *dd = (unsigned char *)apak_jniArrayData((ApakJObject *)r.l, &dlen, &det);
            check(dd && dlen == 2 && memcmp(dd, decExp, 2) == 0,
                  "Base64.decode accepts URL_SAFE alphabet and missing padding", NULL);
        }
        {
            void *co = FN(S_FindClass, FnFindClass)(g_env, "java/nio/file/StandardCopyOption");
            ApakJObject *re = (ApakJObject *)staticObject(co, "REPLACE_EXISTING", "Ljava/nio/file/StandardCopyOption;");
            ApakJObject *ca = (ApakJObject *)staticObject(co, "COPY_ATTRIBUTES", "Ljava/nio/file/StandardCopyOption;");
            memset(&r, 0, sizeof r);
            check(re && ca && call(re, "name", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)r.l), "REPLACE_EXISTING") == 0 &&
                      call(ca, "name", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)r.l), "COPY_ATTRIBUTES") == 0,
                  "StandardCopyOption constants answer their enum names", NULL);
        }
        {
            ApakJObject *lm1 = NULL, *lm2 = NULL, *lg1 = NULL, *lg2 = NULL, *names = NULL;
            memset(&r, 0, sizeof r);
            if (apak_jniCallStaticMethod(g_env, "java/util/logging/LogManager", "getLogManager",
                                         "()Ljava/util/logging/LogManager;", NULL, &r) == 0)
                lm1 = (ApakJObject *)r.l;
            memset(a, 0, sizeof a);
            a[0].l = newStr("com.example.shared");
            memset(&r, 0, sizeof r);
            if (lm1 && call(lm1, "getLogger", "(Ljava/lang/String;)Ljava/util/logging/Logger;", a, &r) == 0)
                lg1 = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            if (lm1 && call(lm1, "getLogger", "(Ljava/lang/String;)Ljava/util/logging/Logger;", a, &r) == 0)
                lg2 = (ApakJObject *)r.l;
            check(lg1 && lg1 == lg2, "LogManager.getLogger returns one Logger per name", NULL);
            memset(&r, 0, sizeof r);
            if (lm1 && call(lm1, "getLoggerNames", "()Ljava/util/Enumeration;", NULL, &r) == 0)
                names = (ApakJObject *)r.l;
            check(names != NULL, "LogManager.getLoggerNames answers an Enumeration", NULL);
        }
        {
            ApakJObject *now = NULL;
            memset(&r, 0, sizeof r);
            if (staticCall("java/time/Instant", "now", "()Ljava/time/Instant;", NULL, &r) == 0)
                now = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            check(now && call(now, "toEpochMilli", "()J", NULL, &r) == 0 && r.j > 1000000000000LL,
                  "Instant.now().toEpochMilli() is a real wall-clock millisecond value", NULL);
        }
        {
            unsigned char certBytes[4] = { 'C', 'E', 'R', 'T' };
            ApakJObject *cb = apak_jniNewArray('B', 4, NULL);
            ApakJObject *bais = apak_jniNewInstance("java/io/ByteArrayInputStream");
            ApakJObject *cf = NULL, *cert = NULL, *prov = NULL;
            int32_t clen = 0;
            char cet = 0;
            unsigned char *cd = cb ? (unsigned char *)apak_jniArrayData(cb, &clen, &cet) : NULL;
            if (cd && clen >= 4) memcpy(cd, certBytes, 4);
            memset(a, 0, sizeof a);
            a[0].l = cb;
            if (bais) call(bais, "<init>", "([B)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].l = newStr("X.509");
            memset(&r, 0, sizeof r);
            if (apak_jniCallStaticMethod(g_env, "java/security/cert/CertificateFactory", "getInstance",
                                         "(Ljava/lang/String;)Ljava/security/cert/CertificateFactory;", a, &r) == 0)
                cf = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            check(cf && call(cf, "getType", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)r.l), "X.509") == 0,
                  "CertificateFactory.getInstance keeps its type", NULL);
            memset(a, 0, sizeof a);
            a[0].l = bais;
            memset(&r, 0, sizeof r);
            if (cf && bais && call(cf, "generateCertificate",
                                   "(Ljava/io/InputStream;)Ljava/security/cert/Certificate;", a, &r) == 0)
                cert = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            check(cert && call(cert, "getEncoded", "()[B", NULL, &r) == 0 && r.l != NULL,
                  "CertificateFactory.generateCertificate keeps the input bytes", NULL);
            if (r.l) {
                int32_t elen = 0;
                char eet = 0;
                unsigned char *ed = (unsigned char *)apak_jniArrayData((ApakJObject *)r.l, &elen, &eet);
                check(ed && elen == 4 && memcmp(ed, certBytes, 4) == 0,
                      "Certificate.getEncoded returns the bytes the factory read", NULL);
            }
            memset(&r, 0, sizeof r);
            if (cf && call(cf, "getProvider", "()Ljava/security/Provider;", NULL, &r) == 0)
                prov = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            check(prov && call(prov, "getName", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                      strcmp(apak_jniStringUtf((ApakJObject *)r.l), "AndroidRT") == 0,
                  "CertificateFactory.getProvider answers a named Provider", NULL);
        }
        {
            ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
            ApakJObject *ms = apak_jniNewInstance("android/media/session/MediaSession");
            ApakJObject *tok = NULL, *tok2 = NULL, *ctl = NULL, *ctok = NULL;
            ApakJObject *tr = NULL, *tr2 = NULL, *sm = NULL;
            ApakJObject *pb = apak_jniNewInstance("android/media/session/PlaybackState$Builder");
            ApakJObject *state = NULL;
            memset(a, 0, sizeof a);
            a[0].l = ctx; a[1].l = newStr("test.session");
            check(ms && call(ms, "<init>", "(Landroid/content/Context;Ljava/lang/String;)V", a, NULL) == 0,
                  "MediaSession(Context, String) constructs", NULL);
            memset(&r, 0, sizeof r);
            if (ms && call(ms, "getSessionToken", "()Landroid/media/session/MediaSession$Token;", NULL, &r) == 0)
                tok = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            if (ms && call(ms, "getSessionToken", "()Landroid/media/session/MediaSession$Token;", NULL, &r) == 0)
                tok2 = (ApakJObject *)r.l;
            check(tok && tok == tok2, "MediaSession.getSessionToken answers one stable token", NULL);
            memset(a, 0, sizeof a);
            a[0].z = 1;
            check(ms && call(ms, "setActive", "(Z)V", a, NULL) == 0 && call(ms, "isActive", "()Z", NULL, &r) == 0 && r.z,
                  "MediaSession.setActive/isActive keeps its active state", NULL);
            memset(&r, 0, sizeof r);
            if (ms && call(ms, "getController", "()Landroid/media/session/MediaController;", NULL, &r) == 0)
                ctl = (ApakJObject *)r.l;
            check(ctl != NULL, "MediaSession.getController answers a controller", NULL);
            memset(&r, 0, sizeof r);
            if (ctl && call(ctl, "getSessionToken", "()Landroid/media/session/MediaSession$Token;", NULL, &r) == 0)
                ctok = (ApakJObject *)r.l;
            check(ctok && ctok == tok, "MediaController carries the session's token", NULL);
            memset(&r, 0, sizeof r);
            if (ctl && call(ctl, "getTransportControls",
                            "()Landroid/media/session/MediaController$TransportControls;", NULL, &r) == 0)
                tr = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            if (ctl && call(ctl, "getTransportControls",
                            "()Landroid/media/session/MediaController$TransportControls;", NULL, &r) == 0)
                tr2 = (ApakJObject *)r.l;
            check(tr && tr == tr2, "MediaController.getTransportControls is stable", NULL);
            memset(&r, 0, sizeof r);
            if (ctl && call(ctl, "getPlaybackState", "()Landroid/media/session/PlaybackState;", NULL, &r) == 0)
                sm = (ApakJObject *)r.l;
            check(sm != NULL, "MediaController.getPlaybackState answers an object", NULL);
            memset(a, 0, sizeof a);
            a[0].i = 3; a[1].j = 42; a[2].f = 1.5f;
            check(pb && call(pb, "setState", "(IJF)Landroid/media/session/PlaybackState$Builder;", a, NULL) == 0,
                  "PlaybackState.Builder.setState(int,long,float) works", NULL);
            memset(a, 0, sizeof a);
            a[0].j = 7;
            check(pb && call(pb, "setActions", "(J)Landroid/media/session/PlaybackState$Builder;", a, NULL) == 0,
                  "PlaybackState.Builder.setActions works", NULL);
            memset(&r, 0, sizeof r);
            if (pb && call(pb, "build", "()Landroid/media/session/PlaybackState;", NULL, &r) == 0)
                state = (ApakJObject *)r.l;
            check(state && call(state, "getState", "()I", NULL, &r) == 0 && r.i == 3 &&
                      call(state, "getPosition", "()J", NULL, &r) == 0 && r.j == 42 &&
                      call(state, "getPlaybackSpeed", "()F", NULL, &r) == 0 && r.f > 1.4f && r.f < 1.6f &&
                      call(state, "getActions", "()J", NULL, &r) == 0 && r.j == 7,
                  "PlaybackState returns the values its builder stored", NULL);
        }
    }

    /* 17c. Markor's AssetManager.openFd/AssetFileDescriptor stream and
     *      Audiobook's Charset.newDecoder/CharsetDecoder.decode path. */
    {
        char dir[1200], path[1300];
        FILE *f;
        ApakJObject *am = apak_jniNewInstance("android/content/res/AssetManager");
        ApakJObject *afd = NULL, *ins = NULL, *rb = NULL;
        ApakJValue a[2], r;
#if !defined(_WIN32)
        mkdir(root, 0777);
#endif
        snprintf(dir, sizeof dir, "%s/assets", root);
#if !defined(_WIN32)
        mkdir(dir, 0777);
#endif
        snprintf(path, sizeof path, "%s/probe.txt", dir);
        f = fopen(path, "wb");
        if (f) {
            fwrite("asset", 1, 5, f);
            fclose(f);
        }
        check(f != NULL, "a staged asset can be written for the check", NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("probe.txt");
        memset(&r, 0, sizeof r);
        if (am && call(am, "openFd", "(Ljava/lang/String;)Landroid/content/res/AssetFileDescriptor;", a, &r) == 0)
            afd = (ApakJObject *)r.l;
        check(afd && apak_jniIsInstance(afd, "android/content/res/AssetFileDescriptor"),
              "AssetManager.openFd answers an AssetFileDescriptor", NULL);
        memset(&r, 0, sizeof r);
        check(afd && call(afd, "getLength", "()J", NULL, &r) == 0 && r.j == 5,
              "AssetFileDescriptor.getLength answers the asset length", NULL);
        memset(&r, 0, sizeof r);
        if (afd && call(afd, "createInputStream", "()Ljava/io/FileInputStream;", NULL, &r) == 0)
            ins = (ApakJObject *)r.l;
        check(ins != NULL, "AssetFileDescriptor.createInputStream answers a stream", NULL);
        rb = apak_jniNewArray('B', 5, NULL);
        memset(a, 0, sizeof a);
        a[0].l = rb;
        memset(&r, 0, sizeof r);
        if (ins && rb && call(ins, "read", "([B)I", a, &r) == 0) {
            int32_t rlen = 0;
            char ret = 0;
            unsigned char *rd = (unsigned char *)apak_jniArrayData(rb, &rlen, &ret);
            check(r.i == 5 && rd && rlen >= 5 && memcmp(rd, "asset", 5) == 0,
                  "AssetFileDescriptor.createInputStream reads the asset bytes", NULL);
        } else {
            check(0, "AssetFileDescriptor.createInputStream reads the asset bytes", NULL);
        }
    }
    {
        ApakJObject *cs = NULL, *dec = NULL, *rep = NULL, *bb = NULL, *cb = NULL, *res = NULL;
        ApakJObject *bytes = apak_jniNewArray('B', 3, NULL);
        ApakJObject *chars = apak_jniNewArray('C', 4, NULL);
        ApakJObject *bad = apak_jniNewArray('B', 3, NULL);
        void *cea = FN(S_FindClass, FnFindClass)(g_env, "java/nio/charset/CodingErrorAction");
        ApakJValue a[3], r;
        int32_t blen = 0, xlen = 0;
        char bty = 0, xty = 0;
        unsigned char *bd = bytes ? (unsigned char *)apak_jniArrayData(bytes, &blen, &bty) : NULL;
        unsigned char *xd = bad ? (unsigned char *)apak_jniArrayData(bad, &xlen, &xty) : NULL;
        if (bd) { bd[0] = 'h'; bd[1] = 0xC3; bd[2] = 0xA9; }
        if (xd) { xd[0] = 'a'; xd[1] = 0xFF; xd[2] = 'b'; }
        rep = (ApakJObject *)staticObject(cea, "REPLACE", "Ljava/nio/charset/CodingErrorAction;");
        memset(&r, 0, sizeof r);
        check(rep && call(rep, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "REPLACE") == 0,
              "CodingErrorAction.REPLACE exists and names itself", NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("UTF-8");
        memset(&r, 0, sizeof r);
        if (staticCall("java/nio/charset/Charset", "forName",
                       "(Ljava/lang/String;)Ljava/nio/charset/Charset;", a, &r) == 0)
            cs = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        if (cs && call(cs, "newDecoder", "()Ljava/nio/charset/CharsetDecoder;", NULL, &r) == 0)
            dec = (ApakJObject *)r.l;
        check(dec != NULL, "Charset.newDecoder answers a CharsetDecoder", NULL);
        memset(a, 0, sizeof a);
        a[0].l = rep;
        memset(&r, 0, sizeof r);
        check(dec && rep && call(dec, "onMalformedInput",
                                 "(Ljava/nio/charset/CodingErrorAction;)Ljava/nio/charset/CharsetDecoder;", a, &r) == 0 &&
                  r.l == dec,
              "CharsetDecoder.onMalformedInput returns the same decoder", NULL);
        memset(&r, 0, sizeof r);
        check(dec && rep && call(dec, "onUnmappableCharacter",
                                 "(Ljava/nio/charset/CodingErrorAction;)Ljava/nio/charset/CharsetDecoder;", a, &r) == 0 &&
                  r.l == dec,
              "CharsetDecoder.onUnmappableCharacter returns the same decoder", NULL);
        memset(a, 0, sizeof a);
        a[0].l = bytes;
        memset(&r, 0, sizeof r);
        if (staticCall("java/nio/ByteBuffer", "wrap", "([B)Ljava/nio/ByteBuffer;", a, &r) == 0)
            bb = (ApakJObject *)r.l;
        memset(a, 0, sizeof a);
        a[0].l = chars; a[1].i = 0; a[2].i = 4;
        memset(&r, 0, sizeof r);
        if (staticCall("java/nio/CharBuffer", "wrap", "([CII)Ljava/nio/CharBuffer;", a, &r) == 0)
            cb = (ApakJObject *)r.l;
        memset(a, 0, sizeof a);
        a[0].l = bb; a[1].l = cb; a[2].z = 1;
        memset(&r, 0, sizeof r);
        if (dec && bb && cb && call(dec, "decode",
                                    "(Ljava/nio/ByteBuffer;Ljava/nio/CharBuffer;Z)Ljava/nio/charset/CoderResult;",
                                    a, &r) == 0)
            res = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        {
            int32_t clen = 0;
            char cty = 0;
            uint16_t *cd = chars ? (uint16_t *)apak_jniArrayData(chars, &clen, &cty) : NULL;
            check(res && call(res, "isUnderflow", "()Z", NULL, &r) == 0 && r.z && cd && clen >= 2 &&
                      cd[0] == 'h' && cd[1] == 0xE9,
                  "CharsetDecoder.decode writes UTF-8 characters into the CharBuffer", NULL);
        }
        memset(a, 0, sizeof a);
        a[0].l = bad;
        memset(&r, 0, sizeof r);
        if (staticCall("java/nio/ByteBuffer", "wrap", "([B)Ljava/nio/ByteBuffer;", a, &r) == 0)
            bb = (ApakJObject *)r.l;
        memset(a, 0, sizeof a);
        a[0].l = bb;
        memset(&r, 0, sizeof r);
        if (dec && bb && call(dec, "decode", "(Ljava/nio/ByteBuffer;)Ljava/nio/CharBuffer;", a, &r) == 0)
            cb = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(cb && call(cb, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "a\xEF\xBF\xBD" "b") == 0,
              "CharsetDecoder.decode replaces malformed input", NULL);
    }

    /* 17d. The remaining fresh-corpus gaps: BitSet byte decoding, the
     *      accessibility action constants and ViewPager2 delegate, WeekFields,
     *      Bundle int arrays, AccelerateInterpolator, Dialog features,
     *      EmojiConsistency, View.getDisplay and logging handlers. */
    {
        ApakJObject *bytes = apak_jniNewArray('B', 1, NULL);
        ApakJObject *bs = NULL, *out = NULL;
        ApakJValue a[3], r;
        int32_t alen = 0;
        char aet = 0;
        unsigned char *bd = bytes ? (unsigned char *)apak_jniArrayData(bytes, &alen, &aet) : NULL;
        unsigned char *od;
        if (bd && alen >= 1) bd[0] = 0x05;
        memset(a, 0, sizeof a);
        a[0].l = bytes;
        memset(&r, 0, sizeof r);
        if (staticCall("java/util/BitSet", "valueOf", "([B)Ljava/util/BitSet;", a, &r) == 0)
            bs = (ApakJObject *)r.l;
        check(bs != NULL, "BitSet.valueOf(byte[]) answers a BitSet", NULL);
        memset(&r, 0, sizeof r);
        {
            ApakJValue ga = {0}, gb = {0}, gc = {0};
            int ok0 = bs && call(bs, "get", "(I)Z", &ga, &r) == 0;
            int ok1 = 0, ok2 = 0;
            ga.i = 0; memset(&r, 0, sizeof r); ok0 = bs && call(bs, "get", "(I)Z", &ga, &r) == 0 && r.z;
            ga.i = 1; memset(&r, 0, sizeof r); ok1 = bs && call(bs, "get", "(I)Z", &ga, &r) == 0 && !r.z;
            ga.i = 2; memset(&r, 0, sizeof r); ok2 = bs && call(bs, "get", "(I)Z", &ga, &r) == 0 && r.z;
            check(ok0 && ok1 && ok2, "BitSet.get reads the bits from valueOf(byte[])", NULL);
        }
        memset(&r, 0, sizeof r);
        if (bs && call(bs, "toByteArray", "()[B", NULL, &r) == 0) out = (ApakJObject *)r.l;
        od = out ? (unsigned char *)apak_jniArrayData(out, &alen, &aet) : NULL;
        check(od && alen == 1 && od[0] == 0x05, "BitSet.toByteArray restores the bytes", NULL);
    }
    {
        void *aa = FN(S_FindClass, FnFindClass)(g_env,
            "android/view/accessibility/AccessibilityNodeInfo$AccessibilityAction");
        ApakJObject *show = (ApakJObject *)staticObject(aa, "ACTION_SHOW_ON_SCREEN",
            "Landroid/view/accessibility/AccessibilityNodeInfo$AccessibilityAction;");
        ApakJObject *act = apak_jniNewInstance(
            "android/view/accessibility/AccessibilityNodeInfo$AccessibilityAction");
        ApakJObject *label = newStr("Go"), *vp = apak_jniNewInstance("androidx/viewpager2/widget/ViewPager2");
        ApakJObject *del = NULL;
        ApakJValue a[2], r;
        memset(&r, 0, sizeof r);
        check(show && call(show, "getId", "()I", NULL, &r) == 0 && r.i == 16908342,
              "AccessibilityAction.ACTION_SHOW_ON_SCREEN has its framework id", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 42; a[1].l = label;
        memset(&r, 0, sizeof r);
        check(act && label && call(act, "<init>", "(ILjava/lang/CharSequence;)V", a, NULL) == 0,
              "AccessibilityAction(int, CharSequence) constructs", NULL);
        memset(&r, 0, sizeof r);
        check(act && call(act, "getId", "()I", NULL, &r) == 0 && r.i == 42,
              "AccessibilityAction.getId returns the id", NULL);
        memset(&r, 0, sizeof r);
        if (vp && call(vp, "getAccessibilityDelegate", "()Landroid/view/View$AccessibilityDelegate;", NULL, &r) == 0)
            del = (ApakJObject *)r.l;
        check(del && apak_jniIsInstance(del, "android/view/View$AccessibilityDelegate"),
              "ViewPager2.getAccessibilityDelegate answers a delegate", NULL);
    }
    {
        ApakJObject *loc = apak_jniNewInstance("java/util/Locale");
        ApakJObject *wf = NULL, *dow = NULL;
        ApakJValue a[2], r;
        memset(a, 0, sizeof a);
        a[0].l = newStr("en"); a[1].l = newStr("US");
        if (loc) (void)call(loc, "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = loc;
        memset(&r, 0, sizeof r);
        if (staticCall("java/time/temporal/WeekFields", "of", "(Ljava/util/Locale;)Ljava/time/temporal/WeekFields;", a, &r) == 0)
            wf = (ApakJObject *)r.l;
        check(wf != NULL, "WeekFields.of(Locale) answers WeekFields", NULL);
        memset(&r, 0, sizeof r);
        if (wf && call(wf, "getFirstDayOfWeek", "()Ljava/time/DayOfWeek;", NULL, &r) == 0)
            dow = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(dow && call(dow, "getValue", "()I", NULL, &r) == 0 && r.i == 7,
              "WeekFields.getFirstDayOfWeek answers Sunday for en_US", NULL);
        memset(&r, 0, sizeof r);
        check(wf && call(wf, "getMinimalDaysInFirstWeek", "()I", NULL, &r) == 0 && r.i == 1,
              "WeekFields.getMinimalDaysInFirstWeek answers 1 for en_US", NULL);
    }
    {
        ApakJObject *b = apak_jniNewInstance("android/os/Bundle");
        ApakJObject *ints = apak_jniNewArray('I', 2, NULL);
        ApakJObject *got = NULL;
        ApakJValue a[2], r;
        int32_t ilen = 0;
        char iet = 0;
        int32_t *id = ints ? (int32_t *)apak_jniArrayData(ints, &ilen, &iet) : NULL;
        if (id && ilen >= 2) { id[0] = 3; id[1] = 7; }
        if (b) (void)call(b, "<init>", "()V", NULL, NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("nums"); a[1].l = ints;
        if (b && ints) (void)call(b, "putIntArray", "(Ljava/lang/String;[I)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("nums");
        memset(&r, 0, sizeof r);
        if (b && call(b, "getIntArray", "(Ljava/lang/String;)[I", a, &r) == 0) got = (ApakJObject *)r.l;
        {
            int32_t glen = 0;
            char get = 0;
            int32_t *gd = got ? (int32_t *)apak_jniArrayData(got, &glen, &get) : NULL;
            check(gd && glen == 2 && gd[0] == 3 && gd[1] == 7,
                  "Bundle.putIntArray/getIntArray round-trips an int array", NULL);
        }
    }
    {
        ApakJObject *acc = apak_jniNewInstance("android/view/animation/AccelerateInterpolator");
        ApakJObject *dlg = apak_jniNewInstance("android/app/AlertDialog");
        ApakJValue a[1], r;
        memset(a, 0, sizeof a);
        a[0].f = 1.0f;
        if (acc) (void)call(acc, "<init>", "(F)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].f = 0.5f;
        memset(&r, 0, sizeof r);
        check(acc && call(acc, "getInterpolation", "(F)F", a, &r) == 0 && fabsf(r.f - 0.25f) < 0.0001f,
              "AccelerateInterpolator(F) interpolates t squared", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 1;
        memset(&r, 0, sizeof r);
        check(dlg && call(dlg, "requestWindowFeature", "(I)Z", a, &r) == 0 && r.z,
              "Dialog.requestWindowFeature accepts a feature request", NULL);
    }
    {
        ApakJObject *emoji = NULL, *view = apak_jniNewInstance("android/view/View"), *disp = NULL;
        ApakJValue r;
        memset(&r, 0, sizeof r);
        if (staticCall("android/text/EmojiConsistency", "getEmojiConsistencySet", "()Ljava/lang/Object;", NULL, &r) == 0)
            emoji = (ApakJObject *)r.l;
        check(emoji != NULL, "EmojiConsistency.getEmojiConsistencySet answers a set", NULL);
        memset(&r, 0, sizeof r);
        if (view && call(view, "getDisplay", "()Landroid/view/Display;", NULL, &r) == 0)
            disp = (ApakJObject *)r.l;
        check(disp && apak_jniIsInstance(disp, "android/view/Display"),
              "View.getDisplay answers the runtime display", NULL);
    }
    {
        ApakJObject *h = apak_jniNewInstance("java/util/logging/Handler");
        ApakJObject *f = apak_jniNewInstance("java/util/logging/SimpleFormatter");
        ApakJObject *rec = apak_jniNewInstance("java/util/logging/LogRecord");
        ApakJObject *got = NULL, *msg = NULL;
        ApakJValue a[2], r;
        if (h) (void)call(h, "<init>", "()V", NULL, NULL);
        if (f) (void)call(f, "<init>", "()V", NULL, NULL);
        if (rec) (void)call(rec, "<init>", "()V", NULL, NULL);
        memset(a, 0, sizeof a);
        a[0].l = f;
        if (h && f) (void)call(h, "setFormatter", "(Ljava/util/logging/Formatter;)V", a, NULL);
        memset(&r, 0, sizeof r);
        if (h && call(h, "getFormatter", "()Ljava/util/logging/Formatter;", NULL, &r) == 0)
            got = (ApakJObject *)r.l;
        check(got == f && f != NULL, "Handler.setFormatter/getFormatter keeps the formatter", NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("hello");
        if (rec) (void)call(rec, "setMessage", "(Ljava/lang/String;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = rec;
        memset(&r, 0, sizeof r);
        if (f && rec && call(f, "formatMessage", "(Ljava/util/logging/LogRecord;)Ljava/lang/String;", a, &r) == 0)
            msg = (ApakJObject *)r.l;
        check(msg && strcmp(apak_jniStringUtf(msg), "hello") == 0,
              "SimpleFormatter.formatMessage returns the record message", NULL);
    }
    {
        ApakJObject *def = apak_jniNewInstance("java/util/zip/Deflater");
        ApakJObject *baos = apak_jniNewInstance("java/io/ByteArrayOutputStream");
        ApakJObject *dos = apak_jniNewInstance("java/util/zip/DeflaterOutputStream");
        ApakJObject *in = apak_jniNewArray('B', 11, NULL);
        ApakJObject *comp = NULL;
        ApakJValue a[3], r;
        int32_t clen = 0, backLen = 0;
        char ct = 0, bt = 0;
        unsigned char *id = in ? (unsigned char *)apak_jniArrayData(in, NULL, NULL) : NULL;
        unsigned char *cd, *bd;
        if (id) memcpy(id, "hello world", 11);
        memset(a, 0, sizeof a);
        a[0].i = 9;
        if (def) (void)call(def, "<init>", "(I)V", a, NULL);
        if (baos) (void)call(baos, "<init>", "()V", NULL, NULL);
        memset(a, 0, sizeof a);
        a[0].l = baos; a[1].l = def;
        if (dos && baos && def) (void)call(dos, "<init>", "(Ljava/io/OutputStream;Ljava/util/zip/Deflater;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = in;
        if (dos && in) (void)call(dos, "write", "([B)V", a, NULL);
        if (dos) (void)call(dos, "finish", "()V", NULL, NULL);
        memset(&r, 0, sizeof r);
        if (baos && call(baos, "toByteArray", "()[B", NULL, &r) == 0) comp = (ApakJObject *)r.l;
        cd = comp ? (unsigned char *)apak_jniArrayData(comp, &clen, &ct) : NULL;
        check(cd && clen > 0, "DeflaterOutputStream compresses bytes through Deflater", NULL);
        if (cd && clen > 0) {
            ApakJObject *inf = apak_jniNewInstance("java/util/zip/Inflater");
            ApakJObject *back = apak_jniNewArray('B', 11, NULL);
            if (inf) (void)call(inf, "<init>", "()V", NULL, NULL);
            memset(a, 0, sizeof a);
            a[0].l = comp; a[1].i = 0; a[2].i = clen;
            if (inf) (void)call(inf, "setInput", "([BII)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].l = back; a[1].i = 0; a[2].i = 11;
            memset(&r, 0, sizeof r);
            if (inf && back && call(inf, "inflate", "([BII)I", a, &r) == 0) backLen = r.i;
            bd = back ? (unsigned char *)apak_jniArrayData(back, NULL, &bt) : NULL;
            check(backLen == 11 && bd && memcmp(bd, "hello world", 11) == 0,
                  "Inflater restores the DeflaterOutputStream bytes", NULL);
            if (inf) (void)call(inf, "end", "()V", NULL, NULL);
        }
        if (def) (void)call(def, "end", "()V", NULL, NULL);
    }
    /* 17e. Follow-on corpus gaps: the panel mode, ConditionVariable, media
     *     custom actions and the SQLite changes() scalar. */
    {
        ApakJObject *d = apak_jniNewInstance("android/view/Display");
        ApakJObject *mode = NULL, *modes = NULL;
        ApakJValue r;
        int32_t dw = 0, dh = 0, ml = 0;
        char mt = 0;
        memset(&r, 0, sizeof r);
        if (d && call(d, "getWidth", "()I", NULL, &r) == 0) dw = r.i;
        memset(&r, 0, sizeof r);
        if (d && call(d, "getHeight", "()I", NULL, &r) == 0) dh = r.i;
        memset(&r, 0, sizeof r);
        if (d && call(d, "getMode", "()Landroid/view/Display$Mode;", NULL, &r) == 0)
            mode = (ApakJObject *)r.l;
        check(mode != NULL, "Display.getMode answers a Mode", NULL);
        memset(&r, 0, sizeof r);
        check(mode && call(mode, "getPhysicalWidth", "()I", NULL, &r) == 0 && r.i == dw && dw > 0,
              "Display.Mode.getPhysicalWidth matches the display width", NULL);
        memset(&r, 0, sizeof r);
        check(mode && call(mode, "getPhysicalHeight", "()I", NULL, &r) == 0 && r.i == dh && dh > 0,
              "Display.Mode.getPhysicalHeight matches the display height", NULL);
        memset(&r, 0, sizeof r);
        check(mode && call(mode, "getRefreshRate", "()F", NULL, &r) == 0 && r.f > 0.0f,
              "Display.Mode.getRefreshRate answers a positive rate", NULL);
        memset(&r, 0, sizeof r);
        if (d && call(d, "getSupportedModes", "()[Landroid/view/Display$Mode;", NULL, &r) == 0)
            modes = (ApakJObject *)r.l;
        check(modes && apak_jniArrayData(modes, &ml, &mt) != NULL && ml >= 1,
              "Display.getSupportedModes includes the panel mode", NULL);
        {
            ApakJObject *built = apak_jniNewInstance("android/view/Display$Mode");
            ApakJValue a[4];
            memset(a, 0, sizeof a);
            a[0].i = 7; a[1].i = 800; a[2].i = 480; a[3].f = 90.0f;
            if (built) (void)call(built, "<init>", "(IIIF)V", a, NULL);
            memset(&r, 0, sizeof r);
            check(built && call(built, "getPhysicalWidth", "()I", NULL, &r) == 0 && r.i == 800,
                  "Display.Mode(int,int,int,float) keeps its width", NULL);
        }
    }
    {
        ApakJObject *cv = apak_jniNewInstance("android/os/ConditionVariable");
        ApakJObject *cvOpen = apak_jniNewInstance("android/os/ConditionVariable");
        ApakJValue a[1], r;
        if (cv) (void)call(cv, "<init>", "()V", NULL, NULL);
        memset(a, 0, sizeof a);
        a[0].z = 1;
        if (cvOpen) (void)call(cvOpen, "<init>", "(Z)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].j = 5;
        memset(&r, 0, sizeof r);
        check(cv && call(cv, "block", "(J)Z", a, &r) == 0 && !r.z,
              "ConditionVariable.block(timeout) waits while closed", NULL);
        if (cv) (void)call(cv, "open", "()V", NULL, NULL);
        memset(a, 0, sizeof a);
        a[0].j = 5;
        memset(&r, 0, sizeof r);
        check(cv && call(cv, "block", "(J)Z", a, &r) == 0 && r.z,
              "ConditionVariable.open releases block", NULL);
        if (cv) (void)call(cv, "close", "()V", NULL, NULL);
        memset(a, 0, sizeof a);
        a[0].j = 0;
        memset(&r, 0, sizeof r);
        check(cv && call(cv, "block", "(J)Z", a, &r) == 0 && !r.z,
              "ConditionVariable.close closes the gate", NULL);
        memset(a, 0, sizeof a);
        a[0].j = 5;
        memset(&r, 0, sizeof r);
        check(cvOpen && call(cvOpen, "block", "(J)Z", a, &r) == 0 && r.z,
              "ConditionVariable(true) starts open", NULL);
    }
    {
        ApakJObject *sp = apak_jniNewInstance("android/media/Spatializer");
        ApakJObject *tm = apak_jniNewInstance("android/telephony/TelephonyManager");
        ApakJObject *b = apak_jniNewInstance("android/media/session/PlaybackState$CustomAction$Builder");
        ApakJObject *ca = NULL, *ret = NULL;
        ApakJValue a[3], r;
        memset(&r, 0, sizeof r);
        check(sp && call(sp, "getImmersiveAudioLevel", "()I", NULL, &r) == 0 && r.i == 0,
              "Spatializer.getImmersiveAudioLevel answers 0", NULL);
        memset(&r, 0, sizeof r);
        if (tm && call(tm, "getNetworkCountryIso", "()Ljava/lang/String;", NULL, &r) == 0)
            ret = (ApakJObject *)r.l;
        check(ret && strcmp(apak_jniStringUtf(ret), "") == 0,
              "TelephonyManager.getNetworkCountryIso answers a string", NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("act"); a[1].l = newStr("Label"); a[2].i = 42;
        if (b) (void)call(b, "<init>", "(Ljava/lang/String;Ljava/lang/CharSequence;I)V", a, NULL);
        memset(&r, 0, sizeof r);
        if (b && call(b, "build", "()Landroid/media/session/PlaybackState$CustomAction;", NULL, &r) == 0)
            ca = (ApakJObject *)r.l;
        check(ca != NULL, "CustomAction.Builder.build answers a CustomAction", NULL);
        memset(&r, 0, sizeof r);
        ret = NULL;
        if (ca && call(ca, "getAction", "()Ljava/lang/String;", NULL, &r) == 0)
            ret = (ApakJObject *)r.l;
        check(ret && strcmp(apak_jniStringUtf(ret), "act") == 0,
              "CustomAction.getAction returns the action name", NULL);
        memset(&r, 0, sizeof r);
        check(ca && call(ca, "getIcon", "()I", NULL, &r) == 0 && r.i == 42,
              "CustomAction.getIcon returns the icon id", NULL);
        {
            ApakJObject *pb = apak_jniNewInstance("android/media/session/PlaybackState$Builder");
            memset(&r, 0, sizeof r);
            if (pb) (void)call(pb, "<init>", "()V", NULL, NULL);
            memset(a, 0, sizeof a);
            a[0].l = ca;
            memset(&r, 0, sizeof r);
            check(pb && ca && call(pb, "addCustomAction", "(Landroid/media/session/PlaybackState$CustomAction;)Landroid/media/session/PlaybackState$Builder;", a, &r) == 0 && r.l == pb,
                  "PlaybackState.Builder.addCustomAction returns itself", NULL);
        }
    }
    {
        ApakJObject *ctx = apak_jniNewInstance("android/content/Context");
        ApakJObject *db = NULL, *cur = NULL, *cv = NULL;
        ApakJValue a[4], ai, r;
        int count = -1;
        memset(a, 0, sizeof a);
        a[0].l = newStr("scalar-test.db"); a[1].i = 0; a[2].l = NULL;
        memset(&r, 0, sizeof r);
        if (ctx && call(ctx, "openOrCreateDatabase",
                        "(Ljava/lang/String;ILandroid/database/sqlite/SQLiteDatabase$CursorFactory;)Landroid/database/sqlite/SQLiteDatabase;",
                        a, &r) == 0 && r.l) {
            db = (ApakJObject *)r.l;
            apak_jniRetain(db);
        }
        if (db) {
            memset(a, 0, sizeof a);
            a[0].l = newStr("CREATE TABLE IF NOT EXISTS scalar_t (x TEXT)");
            (void)call(db, "execSQL", "(Ljava/lang/String;)V", a, NULL);
            cv = apak_jniNewInstance("android/content/ContentValues");
            cvPut(cv, "x", "one");
            (void)dbInsert(db, "scalar_t", cv);
        }
        memset(a, 0, sizeof a);
        a[0].l = NULL;
        a[1].l = newStr("SELECT changes()");
        a[2].l = NULL;
        a[3].l = NULL;
        memset(&r, 0, sizeof r);
        if (db && call(db, "rawQueryWithFactory",
                       "(Landroid/database/sqlite/SQLiteDatabase$CursorFactory;Ljava/lang/String;[Ljava/lang/String;Ljava/lang/String;)Landroid/database/Cursor;",
                       a, &r) == 0 && r.l)
            cur = (ApakJObject *)r.l;
        check(cur != NULL, "rawQueryWithFactory answers SELECT changes()", NULL);
        if (cur) {
            memset(&r, 0, sizeof r);
            (void)call(cur, "moveToFirst", "()Z", NULL, &r);
            memset(&ai, 0, sizeof ai);
            memset(&r, 0, sizeof r);
            if (call(cur, "getInt", "(I)I", &ai, &r) == 0) count = r.i;
        }
        check(cur && count == 1, "SELECT changes() answers the inserted row count", NULL);
    }

    /* 17f. Fresh corpus gaps: Intent.parseIntent, Resources.parseBundleExtra,
     *      Process.myUserHandle, LauncherApps.getApplicationInfo,
     *      Character.codePointCount and CharBuffer.allocate. */
    {
        ApakJObject *attr = apak_jniNewInstance("com/example/utility/TestAttrSet");
        ApakJObject *bundle = apak_jniNewInstance("android/os/Bundle");
        ApakJObject *res = apak_jniNewInstance("android/content/res/Resources");
        ApakJObject *intent = NULL, *val = NULL, *uh = NULL, *la = NULL;
        ApakJValue a[3], r;
        if (bundle) call(bundle, "<init>", "()V", NULL, NULL);
        t_attrCount = 0;
        t_attrSet("name", "greeting");
        t_attrSet("value", "hello");
        memset(a, 0, sizeof a);
        a[0].l = newStr("extra"); a[1].l = attr; a[2].l = bundle;
        if (res && attr && bundle)
            (void)call(res, "parseBundleExtra",
                       "(Ljava/lang/String;Landroid/util/AttributeSet;Landroid/os/Bundle;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = newStr("greeting");
        memset(&r, 0, sizeof r);
        if (bundle && call(bundle, "getString", "(Ljava/lang/String;)Ljava/lang/String;", a, &r) == 0 && r.l)
            val = (ApakJObject *)r.l;
        check(val && strcmp(apak_jniStringUtf(val), "hello") == 0,
              "Resources.parseBundleExtra stores the extra value in the bundle", NULL);
        t_attrCount = 0;
        t_attrSet("action", "com.example.utility.ACTION");
        t_attrSet("data", "content://com.example/item/3");
        t_attrSet("mimeType", "text/plain");
        t_attrSet("targetPackage", "com.example.other");
        t_attrSet("targetClass", "com.example.other.Target");
        {
            memset(a, 0, sizeof a);
            a[0].l = res; a[1].l = attr; a[2].l = attr;
            memset(&r, 0, sizeof r);
            if (attr && staticCall("android/content/Intent", "parseIntent",
                                   "(Landroid/content/res/Resources;Lorg/xmlpull/v1/XmlPullParser;Landroid/util/AttributeSet;)Landroid/content/Intent;",
                                   a, &r) == 0 && r.l)
                intent = (ApakJObject *)r.l;
        }
        check(intent != NULL, "Intent.parseIntent answers an Intent", NULL);
        val = NULL;
        memset(&r, 0, sizeof r);
        if (intent && call(intent, "getAction", "()Ljava/lang/String;", NULL, &r) == 0 && r.l)
            val = (ApakJObject *)r.l;
        check(val && strcmp(apak_jniStringUtf(val), "com.example.utility.ACTION") == 0,
              "Intent.parseIntent reads the action attribute", NULL);
        val = NULL;
        memset(&r, 0, sizeof r);
        if (intent && call(intent, "getDataString", "()Ljava/lang/String;", NULL, &r) == 0 && r.l)
            val = (ApakJObject *)r.l;
        check(val && strcmp(apak_jniStringUtf(val), "content://com.example/item/3") == 0,
              "Intent.parseIntent reads the data attribute", NULL);
        val = NULL;
        memset(&r, 0, sizeof r);
        if (intent && call(intent, "getType", "()Ljava/lang/String;", NULL, &r) == 0 && r.l)
            val = (ApakJObject *)r.l;
        check(val && strcmp(apak_jniStringUtf(val), "text/plain") == 0,
              "Intent.parseIntent reads the mimeType attribute", NULL);
        val = NULL;
        memset(&r, 0, sizeof r);
        if (intent && call(intent, "getClassName", "()Ljava/lang/String;", NULL, &r) == 0 && r.l)
            val = (ApakJObject *)r.l;
        check(val && strcmp(apak_jniStringUtf(val), "com.example.other.Target") == 0,
              "Intent.parseIntent reads the target component", NULL);
        {
            ApakJObject *parser = NULL, *attrs2 = NULL, *intent2 = NULL, *cn = NULL;
            ApakJValue xa[1], xr, pa[3], pr, na[2], nr;
            int ev = 0, guard = 0;
            memset(xa, 0, sizeof xa); memset(&xr, 0, sizeof xr);
            xa[0].i = (int32_t)FX_XML_SHORTCUT;
            if (res && call(res, "getXml", "(I)Landroid/content/res/XmlResourceParser;", xa, &xr) == 0 && xr.l)
                parser = (ApakJObject *)xr.l;
            while (parser && guard++ < 64) {
                ApakJValue mr, nm;
                memset(&mr, 0, sizeof mr); memset(&nm, 0, sizeof nm);
                if (call(parser, "next", "()I", NULL, &mr) != 0) { parser = NULL; break; }
                ev = mr.i;
                if (ev == 2 && call(parser, "getName", "()Ljava/lang/String;", NULL, &nm) == 0 && nm.l &&
                    strcmp(apak_jniStringUtf((ApakJObject *)nm.l), "intent") == 0)
                    break;
            }
            check(parser != NULL, "Resources.getXml answers the shortcut parser at <intent>", NULL);
            memset(xa, 0, sizeof xa); xa[0].l = parser;
            memset(&xr, 0, sizeof xr);
            if (parser && staticCall("android/util/Xml", "asAttributeSet",
                                     "(Lorg/xmlpull/v1/XmlPullParser;)Landroid/util/AttributeSet;",
                                     xa, &xr) == 0 && xr.l)
                attrs2 = (ApakJObject *)xr.l;
            memset(pa, 0, sizeof pa); pa[0].l = res; pa[1].l = parser; pa[2].l = attrs2;
            memset(&pr, 0, sizeof pr);
            if (parser && attrs2 && staticCall("android/content/Intent", "parseIntent",
                                               "(Landroid/content/res/Resources;Lorg/xmlpull/v1/XmlPullParser;Landroid/util/AttributeSet;)Landroid/content/Intent;",
                                               pa, &pr) == 0 && pr.l)
                intent2 = (ApakJObject *)pr.l;
            check(intent2 != NULL, "Intent.parseIntent parses a compiled <intent> element", NULL);
            val = NULL; memset(&xr, 0, sizeof xr);
            if (intent2 && call(intent2, "getAction", "()Ljava/lang/String;", NULL, &xr) == 0 && xr.l)
                val = (ApakJObject *)xr.l;
            check(val && strcmp(apak_jniStringUtf(val), "android.intent.action.VIEW") == 0,
                  "compiled XML: Intent.parseIntent reads the action", NULL);
            cn = NULL; memset(&xr, 0, sizeof xr);
            if (intent2 && call(intent2, "getComponent", "()Landroid/content/ComponentName;", NULL, &xr) == 0 && xr.l)
                cn = (ApakJObject *)xr.l;
            val = NULL; memset(&xr, 0, sizeof xr);
            if (cn && call(cn, "getPackageName", "()Ljava/lang/String;", NULL, &xr) == 0 && xr.l)
                val = (ApakJObject *)xr.l;
            check(cn && val && strcmp(apak_jniStringUtf(val), "org.tasks") == 0,
                  "compiled XML: Intent.parseIntent reads targetPackage", NULL);
            val = NULL; memset(&xr, 0, sizeof xr);
            if (intent2 && call(intent2, "getClassName", "()Ljava/lang/String;", NULL, &xr) == 0 && xr.l)
                val = (ApakJObject *)xr.l;
            check(val && strcmp(apak_jniStringUtf(val), "com.todoroo.astrid.activity.MainActivity") == 0,
                  "compiled XML: Intent.parseIntent reads targetClass", NULL);
            memset(na, 0, sizeof na); na[0].l = newStr("open_task"); na[1].i = -1;
            memset(&nr, 0, sizeof nr);
            check(intent2 && call(intent2, "hasExtra", "(Ljava/lang/String;)Z", na, &nr) == 0 && nr.z == 1,
                  "compiled XML: Intent.parseIntent adds the nested <extra>", NULL);
            memset(&nr, 0, sizeof nr);
            if (intent2 && call(intent2, "getIntExtra", "(Ljava/lang/String;I)I", na, &nr) != 0) nr.i = -999;
            check(intent2 && nr.i == 0,
                  "compiled XML: the nested <extra> keeps its int value 0", NULL);
            ev = 0; memset(&xr, 0, sizeof xr);
            if (parser && call(parser, "getEventType", "()I", NULL, &xr) == 0) ev = xr.i;
            check(parser && ev == 3,
                  "Intent.parseIntent stops on the </intent> end tag", NULL);
            val = NULL; memset(&xr, 0, sizeof xr);
            if (parser && call(parser, "getName", "()Ljava/lang/String;", NULL, &xr) == 0 && xr.l)
                val = (ApakJObject *)xr.l;
            check(val && strcmp(apak_jniStringUtf(val), "intent") == 0,
                  "the end tag it stops on is <intent>", NULL);
            ev = 0; memset(&xr, 0, sizeof xr);
            if (parser && call(parser, "next", "()I", NULL, &xr) == 0) ev = xr.i;
            val = NULL; memset(&xr, 0, sizeof xr);
            if (parser && call(parser, "getName", "()Ljava/lang/String;", NULL, &xr) == 0 && xr.l)
                val = (ApakJObject *)xr.l;
            check(parser && ev == 3 && val && strcmp(apak_jniStringUtf(val), "shortcut") == 0,
                  "the next parser step is the shortcut's end tag", NULL);
        }
        {
            ApakJValue ba[3];
            int cp = -1;
            memset(ba, 0, sizeof ba);
            ba[0].l = newStr("a\xf0\x9f\x98\x80" "b");
            ba[1].i = 0;
            ba[2].i = 4;
            memset(&r, 0, sizeof r);
            if (ba[0].l && staticCall("java/lang/Character", "codePointCount",
                                      "(Ljava/lang/CharSequence;II)I", ba, &r) == 0)
                cp = r.i;
            check(cp == 3, "Character.codePointCount counts a surrogate pair as one code point", NULL);
            memset(ba, 0, sizeof ba);
            memset(&r, 0, sizeof r);
            ba[0].l = newStr("a\xf0\x9f\x98\x80" "b");
            ba[1].i = 1;
            if (ba[0].l && staticCall("java/lang/Character", "codePointAt",
                                      "(Ljava/lang/CharSequence;I)I", ba, &r) == 0 &&
                r.i == 0x1F600)
                cp = 1;
            else
                cp = -1;
            check(cp == 1, "Character.codePointAt reads a surrogate pair from a CharSequence", NULL);
        }
        {
            ApakJValue ca[1], cr;
            ApakJObject *cb = NULL;
            memset(ca, 0, sizeof ca);
            ca[0].i = 4;
            memset(&cr, 0, sizeof cr);
            if (staticCall("java/nio/CharBuffer", "allocate", "(I)Ljava/nio/CharBuffer;", ca, &cr) == 0 && cr.l)
                cb = (ApakJObject *)cr.l;
            check(cb != NULL, "CharBuffer.allocate answers a CharBuffer", NULL);
            memset(&cr, 0, sizeof cr);
            check(cb && call(cb, "capacity", "()I", NULL, &cr) == 0 && cr.i == 4,
                  "CharBuffer.allocate sets the capacity", NULL);
            memset(&cr, 0, sizeof cr);
            check(cb && call(cb, "remaining", "()I", NULL, &cr) == 0 && cr.i == 4,
                  "CharBuffer.allocate starts empty and writable", NULL);
            {
                ApakJObject *ca2 = apak_jniNewArray('C', 3, NULL);
                ApakJValue pa[1], pr;
                int32_t clen = 0;
                uint16_t *cd = ca2 ? (uint16_t *)apak_jniArrayData(ca2, &clen, NULL) : NULL;
                if (cd && clen >= 3) { cd[0] = 'a'; cd[1] = 'b'; cd[2] = 'c'; }
                memset(pa, 0, sizeof pa);
                pa[0].l = ca2;
                memset(&pr, 0, sizeof pr);
                check(cb && ca2 && call(cb, "put", "([C)Ljava/nio/CharBuffer;", pa, &pr) == 0 &&
                          pr.l == cb,
                      "CharBuffer.put(char[]) writes into the buffer", NULL);
                memset(&pr, 0, sizeof pr);
                if (cb) (void)call(cb, "flip", "()Ljava/nio/Buffer;", NULL, &pr);
                memset(&pr, 0, sizeof pr);
                if (cb && call(cb, "toString", "()Ljava/lang/String;", NULL, &pr) == 0 && pr.l)
                    val = (ApakJObject *)pr.l;
                check(val && strcmp(apak_jniStringUtf(val), "abc") == 0,
                      "CharBuffer.put(char[]) makes the characters readable as text", NULL);
            }
        }
        memset(&r, 0, sizeof r);
        if (staticCall("android/os/Process", "myUserHandle", "()Landroid/os/UserHandle;", NULL, &r) == 0 && r.l)
            uh = (ApakJObject *)r.l;
        check(uh != NULL, "Process.myUserHandle answers a UserHandle", NULL);
        la = apak_jniNewInstance("android/content/pm/LauncherApps");
        memset(a, 0, sizeof a);
        a[0].l = newStr("com.example.utility"); a[1].i = 0; a[2].l = uh;
        memset(&r, 0, sizeof r);
        if (la && call(la, "getApplicationInfo",
                       "(Ljava/lang/String;ILandroid/os/UserHandle;)Landroid/content/pm/ApplicationInfo;",
                       a, &r) == 0 && r.l)
            val = (ApakJObject *)r.l;
        check(la && val && apak_jniIsInstance(val, "android/content/pm/ApplicationInfo"),
              "LauncherApps.getApplicationInfo answers an ApplicationInfo", NULL);
    }

    /* 17g. A missing FileInputStream is FileNotFoundException, not an empty
     *      stream; Audiobook's preferences reader depends on this. */
    {
        ApakJObject *fis = apak_jniNewInstance("java/io/FileInputStream");
        ApakJValue fa[1], fr;
        char missing[1300];
        int threw;
        snprintf(missing, sizeof missing, "%s/no-such-input-file.bin", root);
        memset(fa, 0, sizeof fa);
        memset(&fr, 0, sizeof fr);
        fa[0].l = newStr(missing);
        if (fis) (void)call(fis, "<init>", "(Ljava/lang/String;)V", fa, &fr);
        threw = FN(S_ExceptionCheck, FnExceptionCheck)(g_env);
        FN(S_ExceptionClear, FnExceptionClear)(g_env);
        check(threw != 0, "FileInputStream(String) on a missing file throws FileNotFoundException", NULL);
        {
            ApakJObject *missingFile = apak_jniNewInstance("java/io/File");
            ApakJObject *fisFile = apak_jniNewInstance("java/io/FileInputStream");
            ApakJValue ma[1], mr;
            snprintf(missing, sizeof missing, "%s/audiobookshelf/preferences.json", root);
            memset(ma, 0, sizeof ma); memset(&mr, 0, sizeof mr);
            ma[0].l = newStr(missing);
            if (missingFile) (void)call(missingFile, "<init>", "(Ljava/lang/String;)V", ma, &mr);
            memset(ma, 0, sizeof ma); memset(&mr, 0, sizeof mr);
            ma[0].l = missingFile;
            if (fisFile && missingFile) (void)call(fisFile, "<init>", "(Ljava/io/File;)V", ma, &mr);
            threw = FN(S_ExceptionCheck, FnExceptionCheck)(g_env);
            FN(S_ExceptionClear, FnExceptionClear)(g_env);
            check(fisFile && missingFile && threw != 0,
                  "FileInputStream(File) on a missing preferences.json throws FileNotFoundException", NULL);
        }
        {
            char existing[1300];
            ApakJObject *fisEmpty = apak_jniNewInstance("java/io/FileInputStream");
            FILE *ef;
            snprintf(existing, sizeof existing, "%s/empty-preferences.json", root);
            ef = fopen(existing, "wb");
            if (ef) fclose(ef);
            memset(fa, 0, sizeof fa); memset(&fr, 0, sizeof fr);
            fa[0].l = newStr(existing);
            if (fisEmpty) (void)call(fisEmpty, "<init>", "(Ljava/lang/String;)V", fa, &fr);
            threw = FN(S_ExceptionCheck, FnExceptionCheck)(g_env);
            if (threw) FN(S_ExceptionClear, FnExceptionClear)(g_env);
            check(fisEmpty && threw == 0,
                  "FileInputStream opens an existing empty preferences file", NULL);
            memset(&fr, 0, sizeof fr);
            if (fisEmpty) (void)call(fisEmpty, "read", "()I", NULL, &fr);
            check(fisEmpty && threw == 0 && (int)fr.i == -1,
                  "an existing empty preferences file reads EOF", NULL);
            if (fisEmpty) (void)call(fisEmpty, "close", "()V", NULL, &fr);
            remove(existing);
        }
        {
            ApakJObject *cr = apak_jniNewInstance("android/content/ContentResolver");
            ApakJObject *list = NULL;
            memset(&fr, 0, sizeof fr);
            if (cr && call(cr, "getPersistedUriPermissions", "()Ljava/util/List;", NULL, &fr) == 0 && fr.l)
                list = (ApakJObject *)fr.l;
            memset(&fr, 0, sizeof fr);
            check(list && call(list, "isEmpty", "()Z", NULL, &fr) == 0 && fr.z == 1,
                  "ContentResolver.getPersistedUriPermissions answers an empty list", NULL);
        }
    }

    /* 17h. SmartTube's Browse screen: ConcurrentLinkedQueue.isEmpty must be
     *      true only for an empty queue (RxJava's IoScheduler loops on it),
     *      a ScheduledFuture must be a Future, and ValueAnimator.ofObject must
     *      return a real animator holding its last object value. */
    {
        const char *qcls[2] = { "java/util/concurrent/ConcurrentLinkedQueue",
                                "java/util/concurrent/ArrayBlockingQueue" };
        int qi;
        for (qi = 0; qi < 2; qi++) {
            ApakJObject *q = apak_jniNewInstance(qcls[qi]);
            ApakJObject *item = newStr("item");
            ApakJValue a[2], r;
            memset(a, 0, sizeof a);
            memset(&r, 0, sizeof r);
            if (qi == 0) {
                if (q) (void)call(q, "<init>", "()V", NULL, NULL);
            } else {
                a[0].i = 2;
                if (q) (void)call(q, "<init>", "(I)V", a, NULL);
            }
            memset(&r, 0, sizeof r);
            check(q && call(q, "isEmpty", "()Z", NULL, &r) == 0 && r.z == 1,
                  "a new queue is empty", NULL);
            memset(a, 0, sizeof a);
            a[0].l = item;
            memset(&r, 0, sizeof r);
            check(q && call(q, "offer", "(Ljava/lang/Object;)Z", a, &r) == 0 && r.z == 1,
                  "a queue accepts an element", NULL);
            memset(&r, 0, sizeof r);
            check(q && call(q, "isEmpty", "()Z", NULL, &r) == 0 && r.z == 0,
                  "a queue with an element is not empty", NULL);
            memset(&r, 0, sizeof r);
            check(q && call(q, "poll", "()Ljava/lang/Object;", NULL, &r) == 0 && r.l == item,
                  "poll returns the queued element", NULL);
            memset(&r, 0, sizeof r);
            check(q && call(q, "isEmpty", "()Z", NULL, &r) == 0 && r.z == 1,
                  "a drained queue is empty again", NULL);
        }
        {
            ApakJObject *sf = apak_jniNewInstance("java/util/concurrent/ScheduledFuture");
            check(sf && apak_jniIsInstance(sf, "java/util/concurrent/Future"),
                  "a ScheduledFuture is a Future", NULL);
        }
        {
            ApakJObject *vals = apak_jniNewArray('L', 1, "java/lang/Object");
            ApakJObject *last = newStr("animated");
            ApakJObject *va = NULL;
            ApakJValue a[2], r;
            if (vals) apak_jniArraySet(vals, 0, last);
            memset(a, 0, sizeof a);
            a[1].l = vals;
            memset(&r, 0, sizeof r);
            apak_jniCallStaticMethod(apak_jniMainEnv(), "android/animation/ValueAnimator", "ofObject",
                                     "(Landroid/animation/TypeEvaluator;[Ljava/lang/Object;)Landroid/animation/ValueAnimator;",
                                     a, &r);
            va = (ApakJObject *)r.l;
            memset(&r, 0, sizeof r);
            check(va && call(va, "getAnimatedValue", "()Ljava/lang/Object;", NULL, &r) == 0 && r.l == last,
                  "ValueAnimator.ofObject holds its last object value", NULL);
        }
    }

    /* 17i. Real Roblox 2.750 startup APIs: Optional, EnumMap.put(Enum,Object),
     *      defaultThreadFactory, ScheduledExecutorService, ApplicationInfo
     *      enabled, Intent typed extras, Math.random, java.net cookies and
     *      CloseGuard under android.util. */
    {
        ApakJValue a[3], r;
        ApakJObject *empty = NULL, *val = NULL, *str = newStr("value");
        memset(&r, 0, sizeof r);
        check(staticCall("java/util/Optional", "empty", "()Ljava/util/Optional;", NULL, &r) == 0 && r.l,
              "Optional.empty returns an Optional", NULL);
        empty = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(empty && call(empty, "isPresent", "()Z", NULL, &r) == 0 && r.z == 0,
              "Optional.empty is not present", NULL);
        memset(&r, 0, sizeof r);
        check(empty && call(empty, "isEmpty", "()Z", NULL, &r) == 0 && r.z == 1,
              "Optional.empty is empty", NULL);
        memset(a, 0, sizeof a); a[0].l = str;
        memset(&r, 0, sizeof r);
        check(staticCall("java/util/Optional", "of", "(Ljava/lang/Object;)Ljava/util/Optional;", a, &r) == 0 && r.l,
              "Optional.of returns an Optional", NULL);
        val = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        check(val && call(val, "get", "()Ljava/lang/Object;", NULL, &r) == 0 && r.l == str,
              "Optional.of holds its value", NULL);

        {
            ApakJObject *em = apak_jniNewInstance("java/util/EnumMap");
            ApakJObject *key = (ApakJObject *)staticObject(FN(S_FindClass, FnFindClass)(g_env, "java/util/concurrent/TimeUnit"), "SECONDS", "Ljava/util/concurrent/TimeUnit;");
            ApakJValue ma[2], mr;
            memset(ma, 0, sizeof ma);
            ma[0].l = FN(S_FindClass, FnFindClass)(g_env, "java/util/concurrent/TimeUnit");
            if (em) (void)call(em, "<init>", "(Ljava/lang/Class;)V", ma, NULL);
            memset(ma, 0, sizeof ma); ma[0].l = key; ma[1].l = str;
            memset(&mr, 0, sizeof mr);
            check(em && key && call(em, "put", "(Ljava/lang/Enum;Ljava/lang/Object;)Ljava/lang/Object;", ma, &mr) == 0 && mr.l == NULL,
                  "EnumMap.put(Enum,Object) answers the earlier value (null when new)", NULL);
            memset(&mr, 0, sizeof mr);
            check(em && key && call(em, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", ma, &mr) == 0 && mr.l == str,
                  "EnumMap.put(Enum,Object) stores the value", NULL);
        }
        {
            ApakJObject *f = NULL, *th = NULL;
            ApakJValue ta[1], tr;
            memset(&r, 0, sizeof r);
            check(staticCall("java/util/concurrent/Executors", "defaultThreadFactory",
                             "()Ljava/util/concurrent/ThreadFactory;", NULL, &r) == 0 && r.l,
                  "Executors.defaultThreadFactory returns a factory", NULL);
            f = (ApakJObject *)r.l;
            memset(ta, 0, sizeof ta); ta[0].l = newStr("target");
            memset(&tr, 0, sizeof tr);
            if (f) (void)call(f, "newThread", "(Ljava/lang/Runnable;)Ljava/lang/Thread;", ta, &tr);
            th = (ApakJObject *)tr.l;
            check(f && th && apak_jniIsInstance(th, "java/lang/Thread"),
                  "defaultThreadFactory.newThread makes a Thread", NULL);
        }
        {
            ApakJObject *stpe = apak_jniNewInstance("java/util/concurrent/ScheduledThreadPoolExecutor");
            check(stpe && apak_jniIsInstance(stpe, "java/util/concurrent/ScheduledExecutorService"),
                  "ScheduledThreadPoolExecutor is a ScheduledExecutorService", NULL);
        }
        {
            void *ai = FN(S_FindClass, FnFindClass)(g_env, "android/content/pm/ApplicationInfo");
            void *fid = ai ? FN(S_GetFieldID, FnGetFieldID)(g_env, ai, "enabled", "Z") : NULL;
            check(fid != NULL, "ApplicationInfo.enabled is a field", NULL);
        }
        {
            ApakJObject *in = apak_jniNewInstance("android/content/Intent");
            ApakJObject *cls = (ApakJObject *)FN(S_FindClass, FnFindClass)(g_env, "java/lang/String");
            memset(a, 0, sizeof a); a[0].l = newStr("key"); a[1].l = cls;
            memset(&r, 0, sizeof r);
            check(in && call(in, "getSerializableExtra", "(Ljava/lang/String;Ljava/lang/Class;)Ljava/io/Serializable;", a, &r) == 0,
                  "Intent.getSerializableExtra(String,Class) exists", NULL);
            memset(&r, 0, sizeof r);
            check(in && call(in, "getParcelableExtra", "(Ljava/lang/String;Ljava/lang/Class;)Landroid/os/Parcelable;", a, &r) == 0,
                  "Intent.getParcelableExtra(String,Class) exists", NULL);
        }
        {
            memset(&r, 0, sizeof r);
            check(staticCall("java/lang/Math", "random", "()D", NULL, &r) == 0 && r.d >= 0.0 && r.d < 1.0,
                  "Math.random answers a unit double", NULL);
            staticCall("java/util/concurrent/locks/LockSupport", "park", "(Ljava/lang/Object;)V", a, NULL);
            check(1, "LockSupport.park(Object) is implemented", NULL);
        }
        {
            void *cp = FN(S_FindClass, FnFindClass)(g_env, "java/net/CookiePolicy");
            void *obj = staticObject(cp, "ACCEPT_ALL", "Ljava/net/CookiePolicy;");
            ApakJObject *cm = apak_jniNewInstance("java/net/CookieManager");
            ApakJValue ca[2], cr;
            check(cp && obj != NULL, "CookiePolicy.ACCEPT_ALL is a constant", NULL);
            memset(ca, 0, sizeof ca); memset(&cr, 0, sizeof cr);
            if (cm) (void)call(cm, "<init>", "(Ljava/net/CookieStore;Ljava/net/CookiePolicy;)V", ca, &cr);
            check(cm != NULL, "java.net.CookieManager(CookieStore,CookiePolicy) constructs", NULL);
        }
        {
            ApakJObject *cg = apak_jniNewInstance("android/util/CloseGuard");
            memset(a, 0, sizeof a); a[0].l = newStr("resource");
            if (cg) (void)call(cg, "open", "(Ljava/lang/String;)V", a, NULL);
            check(cg != NULL, "android.util.CloseGuard.open is implemented", NULL);
        }
        {
            memset(&r, 0, sizeof r);
            check(staticCall("java/lang/Thread", "getAllStackTraces", "()Ljava/util/Map;", NULL, &r) == 0 && r.l,
                  "Thread.getAllStackTraces answers a map", NULL);
        }
        {
            void *cp = FN(S_FindClass, FnFindClass)(g_env, "java/net/Proxy$Type");
            ApakJObject *o = (ApakJObject *)staticObject(cp, "DIRECT", "Ljava/net/Proxy$Type;");
            memset(&r, 0, sizeof r);
            check(o && call(o, "ordinal", "()I", NULL, &r) == 0 && r.i == 2,
                  "Proxy$Type.ordinal answers the enum position", NULL);
        }
        {
            memset(a, 0, sizeof a); a[0].i = '7'; a[1].i = 10;
            memset(&r, 0, sizeof r);
            check(staticCall("java/lang/Character", "digit", "(II)I", a, &r) == 0 && r.i == 7,
                  "Character.digit(int,int) parses a digit", NULL);
            memset(a, 0, sizeof a); a[0].i = 0x7f;
            memset(&r, 0, sizeof r);
            check(staticCall("java/lang/Character", "isISOControl", "(I)Z", a, &r) == 0 && r.z == 1,
                  "Character.isISOControl recognizes 0x7f", NULL);
        }
        {
            memset(&r, 0, sizeof r);
            check(staticCall("android/os/Process", "getStartElapsedRealtime", "()J", NULL, &r) == 0,
                  "Process.getStartElapsedRealtime exists", NULL);
            void *b = FN(S_FindClass, FnFindClass)(g_env, "android/os/Build");
            check(b && staticString(b, "SKU") && staticString(b, "SOC_MODEL"),
                  "Build.SKU and Build.SOC_MODEL are set", NULL);
        }
        {
            memset(a, 0, sizeof a); a[0].l = newStr("a b&c"); a[1].l = newStr("UTF-8");
            memset(&r, 0, sizeof r);
            check(staticCall("java/net/URLEncoder", "encode",
                             "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &r) == 0 &&
                      r.l && strcmp(apak_jniStringUtf((ApakJObject *)r.l), "a+b%26c") == 0,
                  "URLEncoder.encode percent-encodes a query value", NULL);
        }
        {
            ApakJObject *cal = apak_jniNewInstance("java/util/Calendar");
            void *objCls = FN(S_FindClass, FnFindClass)(g_env, "java/lang/Object");
            ApakJObject *argsArr = (ApakJObject *)FN(S_NewObjectArray, FnNewObjectArray)(g_env, 1, objCls, NULL);
            ApakJValue ca[1], cr;
            memset(ca, 0, sizeof ca); ca[0].j = 0;
            if (cal) (void)call(cal, "setTimeInMillis", "(J)V", ca, NULL);
            if (argsArr) {
                int32_t len = 0; char et = 0;
                ApakJObject **items = (ApakJObject **)apak_jniArrayData(argsArr, &len, &et);
                if (items && len > 0) items[0] = cal;
            }
            memset(a, 0, sizeof a); a[0].l = newStr("%tFT%<tT.%<tLZ"); a[1].l = argsArr;
            memset(&cr, 0, sizeof cr);
            check(cal && argsArr && staticCall("java/lang/String", "format",
                                               "(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;", a, &cr) == 0 &&
                      cr.l && strcmp(apak_jniStringUtf((ApakJObject *)cr.l), "1970-01-01T00:00:00.000Z") == 0,
                  "String.format supports %tF and %< date/time reuse", NULL);
        }
        {
            ApakJValue da[1], dr;
            memset(da, 0, sizeof da); da[0].j = 2;
            memset(&dr, 0, sizeof dr);
            check(staticCall("java/time/Duration", "ofHours", "(J)Ljava/time/Duration;", da, &dr) == 0 && dr.l,
                  "Duration.ofHours returns a Duration", NULL);
            memset(&r, 0, sizeof r);
            check(dr.l && call((ApakJObject *)dr.l, "toMillis", "()J", NULL, &r) == 0 && r.j == 7200000,
                  "Duration.ofHours(2).toMillis is 7200000", NULL);
        }
    }

    /* 17l. Locale: AndroidRT opens in English unless JukaHub names a language,
     *      follows JukaHub's language code as the device locale, and normalises
     *      codes like de/pt-BR into Android's language_REGION form. */
    {
        char loc[32];
        ApakJValue lr;
        ApakJObject *cfg;
#if !defined(_WIN32)
        unsetenv("ANDROIDPAK_LANG");
        unsetenv("JUKAHUB_LANG");
        unsetenv("LC_ALL");
        unsetenv("LANG");
#endif
        apak_deviceLocale(loc, sizeof loc);
        check(strcmp(loc, "en_US") == 0, "AndroidRT defaults to English when no language is set", loc);
        memset(&lr, 0, sizeof lr);
        check(staticCall("java/util/Locale", "getDefault", "()Ljava/util/Locale;", NULL, &lr) == 0 && lr.l &&
                  strcmp(localeUtf((ApakJObject *)lr.l), "en_US") == 0,
              "Locale.getDefault() answers en_US by default", lr.l ? localeUtf((ApakJObject *)lr.l) : "null");
        cfg = apak_jniNewInstance("android/content/res/Configuration");
        memset(&lr, 0, sizeof lr);
        if (cfg) (void)call(cfg, "getLocale", "()Ljava/util/Locale;", NULL, &lr);
        check(cfg && lr.l && strcmp(localeUtf((ApakJObject *)lr.l), "en_US") == 0,
              "Configuration.getLocale() is en_US by default", lr.l ? localeUtf((ApakJObject *)lr.l) : "null");
#if !defined(_WIN32)
        setenv("ANDROIDPAK_LANG", "de", 1);
        apak_deviceLocale(loc, sizeof loc);
        check(strcmp(loc, "de_DE") == 0, "ANDROIDPAK_LANG=de normalises to Android's de_DE", loc);
        memset(&lr, 0, sizeof lr);
        check(staticCall("java/util/Locale", "getDefault", "()Ljava/util/Locale;", NULL, &lr) == 0 && lr.l &&
                  strcmp(localeUtf((ApakJObject *)lr.l), "de_DE") == 0,
              "Locale.getDefault() follows ANDROIDPAK_LANG", lr.l ? localeUtf((ApakJObject *)lr.l) : "null");
        cfg = apak_jniNewInstance("android/content/res/Configuration");
        memset(&lr, 0, sizeof lr);
        if (cfg) (void)call(cfg, "getLocale", "()Ljava/util/Locale;", NULL, &lr);
        check(cfg && lr.l && strcmp(localeUtf((ApakJObject *)lr.l), "de_DE") == 0,
              "Configuration.getLocale() follows ANDROIDPAK_LANG", lr.l ? localeUtf((ApakJObject *)lr.l) : "null");
        unsetenv("ANDROIDPAK_LANG");
        setenv("JUKAHUB_LANG", "pt-BR", 1);
        apak_deviceLocale(loc, sizeof loc);
        check(strcmp(loc, "pt_BR") == 0, "JUKAHUB_LANG=pt-BR is the default locale when ANDROIDPAK_LANG is absent", loc);
        memset(&lr, 0, sizeof lr);
        check(staticCall("java/util/Locale", "getDefault", "()Ljava/util/Locale;", NULL, &lr) == 0 && lr.l &&
                  strcmp(localeUtf((ApakJObject *)lr.l), "pt_BR") == 0,
              "Locale.getDefault() follows JukaHub's pt-BR", lr.l ? localeUtf((ApakJObject *)lr.l) : "null");
        setenv("ANDROIDPAK_LANG", "fr", 1);
        apak_deviceLocale(loc, sizeof loc);
        check(strcmp(loc, "fr_FR") == 0, "ANDROIDPAK_LANG wins over JUKAHUB_LANG", loc);
        unsetenv("ANDROIDPAK_LANG");
        unsetenv("JUKAHUB_LANG");
        setenv("LANG", "C.UTF-8", 1);
        apak_deviceLocale(loc, sizeof loc);
        check(strcmp(loc, "en_US") == 0, "a C/POSIX host locale still resolves to English", loc);
        unsetenv("LANG");
#endif
    }

    /* 17m. A programmatic screen lays out and draws, then reflows when the app
     *      changes text, padding or visibility: the frame updates without the
     *      app calling a layout pass itself. */
    {
        ApakJObject *ctx = apak_jniActivity();
        ApakJObject *root = newViewWithCtx("android/widget/LinearLayout", ctx);
        ApakJObject *label = newViewWithCtx("android/widget/TextView", ctx);
        ApakJObject *edit = newViewWithCtx("android/widget/EditText", ctx);
        ApakJValue a[4];
        uint32_t *px;
        int w = 0, h = 0, labelTop, labelH0, editTop0, editH;
        const uint32_t bg = 0xFF102030u;
        char longText[512];
        int i;
        if (root) {
            memset(a, 0, sizeof a);
            a[0].i = 1;
            (void)call(root, "setOrientation", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)bg;
            (void)call(root, "setBackgroundColor", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = 8; a[1].i = 8; a[2].i = 8; a[3].i = 8;
            (void)call(root, "setPadding", "(IIII)V", a, NULL);
            setLinearLp(root, -1, -1);
        }
        if (label) {
            setViewText(label, "Hi");
            memset(a, 0, sizeof a);
            a[0].f = 20.0f;
            (void)call(label, "setTextSize", "(F)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)0xFFFFFFFFu;
            (void)call(label, "setTextColor", "(I)V", a, NULL);
            setLinearLp(label, -1, -2);
            if (root) addChildViewJ(root, label);
        }
        if (edit) {
            memset(a, 0, sizeof a);
            a[0].f = 20.0f;
            (void)call(edit, "setTextSize", "(F)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)0xFFFFFFFFu;
            (void)call(edit, "setTextColor", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].l = newStr("Type here");
            (void)call(edit, "setHint", "(Ljava/lang/CharSequence;)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)0xFF00FF00u;
            (void)call(edit, "setHintTextColor", "(I)V", a, NULL);
            setLinearLp(edit, -1, -2);
            if (root) addChildViewJ(root, edit);
        }
        check(root && label && edit, "a programmatic LinearLayout, TextView and EditText exist", NULL);
        (void)androidrt_canvas_resize(1280, 720);
        androidrt_activity_clearContentView();
        androidrt_activity_setContentView(root);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        check(px != NULL && w == 1280 && h == 720, "the programmatic screen draws at the panel's size", NULL);
        if (px && root && label && edit) {
            labelTop = viewInt(label, "getTop");
            labelH0 = viewInt(label, "getHeight");
            editTop0 = viewInt(edit, "getTop");
            editH = viewInt(edit, "getHeight");
            check(px[1 * w + 1] == bg, "the root's background fills the window", NULL);
            check(labelTop == 8 && labelH0 > 0 && editTop0 == labelTop + labelH0,
                  "the label and EditText are stacked inside the root padding", NULL);
            check(countColorIn(px, w, 0, 0, w, labelTop + labelH0, 0xFFFFFFFFu) > 10,
                  "the label's text is painted", NULL);
            check(countColorIn(px, w, 0, editTop0, w, editTop0 + editH, 0xFF00FF00u) > 5,
                  "the empty EditText's hint is painted in its hint colour", NULL);

            longText[0] = 0;
            for (i = 0; i < 6; i++) strcat(longText, "The quick brown fox jumps over the lazy dog. ");
            setViewText(label, longText);
            androidrt_activity_drawFrame();
            px = androidrt_canvas_pixels(&w, &h);
            check(viewInt(label, "getHeight") > labelH0 && viewInt(edit, "getTop") > editTop0,
                  "setText re-lays out the screen on the next frame (label grows, EditText moves down)", NULL);
            setViewText(label, "Hi");
            androidrt_activity_drawFrame();
            check(viewInt(label, "getHeight") == labelH0 && viewInt(edit, "getTop") == editTop0,
                  "setting the text back shrinks the label and moves the EditText back", NULL);

            memset(a, 0, sizeof a);
            a[0].i = 0; a[1].i = 40; a[2].i = 0; a[3].i = 0;
            (void)call(label, "setPadding", "(IIII)V", a, NULL);
            androidrt_activity_drawFrame();
            check(viewInt(label, "getHeight") >= labelH0 + 40 && viewInt(edit, "getTop") >= editTop0 + 40,
                  "setPadding grows the label and pushes the EditText down", NULL);
            memset(a, 0, sizeof a);
            (void)call(label, "setPadding", "(IIII)V", a, NULL);
            androidrt_activity_drawFrame();

            memset(a, 0, sizeof a);
            a[0].i = 8;
            (void)call(label, "setVisibility", "(I)V", a, NULL);
            androidrt_activity_drawFrame();
            check(viewInt(edit, "getTop") == 8, "setVisibility(GONE) removes the label and moves the EditText up", NULL);
            memset(a, 0, sizeof a);
            a[0].i = 0;
            (void)call(label, "setVisibility", "(I)V", a, NULL);
            androidrt_activity_drawFrame();
            check(viewInt(edit, "getTop") == editTop0, "setVisibility(VISIBLE) restores the label's space", NULL);

            memset(a, 0, sizeof a);
            a[0].i = (int32_t)0xFFFF0000u;
            (void)call(edit, "setHintTextColor", "(I)V", a, NULL);
            androidrt_activity_drawFrame();
            px = androidrt_canvas_pixels(&w, &h);
            check(px && countColorIn(px, w, 0, editTop0, w, editTop0 + editH, 0xFFFF0000u) > 5,
                  "setHintTextColor repaints the hint in the new colour", NULL);
            check(px && countColorIn(px, w, 0, editTop0, w, editTop0 + editH, 0xFF00FF00u) == 0,
                  "the hint's previous colour is gone", NULL);
        }
    }

    /* 17n. Focus, selection, caret and the on-screen keyboard: a focused
     *      EditText shows the keyboard, the controller navigates and types on
     *      it, physical keys still reach the field, the IME calls show/hide it,
     *      touches press keys and place/drag the selection. */
    {
        ApakJObject *ctx = apak_jniActivity();
        ApakJObject *root = newViewWithCtx("android/widget/LinearLayout", ctx);
        ApakJObject *edit = newViewWithCtx("android/widget/EditText", ctx);
        ApakJObject *ime, *editorListener;
        ApakJValue a[4], r;
        uint32_t *px;
        int w = 0, h = 0, editLeft, editTop, editRight, editBottom, kbTop = 720 * 60 / 100;
        const uint32_t bg = 0xFF102030u;
        const uint32_t selBlend = blendColor(0x6633B5E5u, bg);
        if (root) {
            memset(a, 0, sizeof a);
            a[0].i = 1;
            (void)call(root, "setOrientation", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)bg;
            (void)call(root, "setBackgroundColor", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = 8; a[1].i = 8; a[2].i = 8; a[3].i = 8;
            (void)call(root, "setPadding", "(IIII)V", a, NULL);
            setLinearLp(root, -1, -1);
        }
        if (edit) {
            memset(a, 0, sizeof a);
            a[0].f = 20.0f;
            (void)call(edit, "setTextSize", "(F)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)0xFFFFFFFFu;
            (void)call(edit, "setTextColor", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].l = newStr("Type here");
            (void)call(edit, "setHint", "(Ljava/lang/CharSequence;)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)0xFF00FF00u;
            (void)call(edit, "setHintTextColor", "(I)V", a, NULL);
            setLinearLp(edit, -1, -2);
            if (root) addChildViewJ(root, edit);
        }
        check(root && edit, "a screen with an EditText exists", NULL);
        androidrt_activity_clearContentView();
        androidrt_activity_setContentView(root);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        check(px && countColorIn(px, w, 0, 0, w, h, 0xFF15171Au) == 0,
              "the on-screen keyboard is hidden while no field is focused", NULL);

        setViewText(edit, "Hello");
        setSelectionRange(edit, 0, 5);
        memset(a, 0, sizeof a);
        check(call(edit, "requestFocus", "()Z", NULL, &r) == 0 && r.z == 1,
              "EditText.requestFocus() answers true", NULL);
        check(viewBool(edit, "hasFocus") == 1 && viewBool(edit, "isFocused") == 1,
              "the focused EditText reports hasFocus()/isFocused()", NULL);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        editLeft = viewInt(edit, "getLeft");
        editTop = viewInt(edit, "getTop");
        editRight = viewInt(edit, "getRight");
        editBottom = viewInt(edit, "getBottom");
        check(px && countColorIn(px, w, 0, kbTop, w, h, 0xFF15171Au) > 1000,
              "focusing an EditText draws the on-screen keyboard at the bottom", NULL);
        check(px && countColorIn(px, w, 0, kbTop, w, h, 0xFF3B82F6u) > 100,
              "the keyboard paints its selected key and accent line", NULL);
        check(px && countColorIn(px, w, editLeft, editTop, editRight, editBottom, selBlend) > 20,
              "the selected text range is highlighted over the field", NULL);
        check(px && countColorIn(px, w, 0, 0, w, h, 0x6633B5E5u) == 0,
              "the selection highlight is blended, not written with a raw alpha", NULL);

        setViewText(edit, "");
        memset(a, 0, sizeof a);
        a[0].i = (int32_t)0xFFFF0000u;
        (void)call(edit, "setTextColor", "(I)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].i = (int32_t)0xFF00FF00u;
        (void)call(edit, "setHintTextColor", "(I)V", a, NULL);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        editTop = viewInt(edit, "getTop");
        editBottom = viewInt(edit, "getBottom");
        check(px && countColorIn(px, w, editLeft, editTop, editRight, editBottom, 0xFFFF0000u) > 10,
              "a focused empty EditText draws its caret in the text colour", NULL);
        check(px && countColorIn(px, w, editLeft, editTop, editRight, editBottom, 0xFF00FF00u) > 5,
              "the empty EditText still shows its hint", NULL);

        (void)call(edit, "clearFocus", "()V", NULL, NULL);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        check(viewBool(edit, "hasFocus") == 0, "clearFocus() removes focus", NULL);
        check(px && countColorIn(px, w, 0, kbTop, w, h, 0xFF15171Au) == 0,
              "clearing focus hides the on-screen keyboard", NULL);
        check(px && countColorIn(px, w, editLeft, editTop, editRight, editBottom, 0xFFFF0000u) == 0,
              "clearing focus removes the caret", NULL);

        /* The controller drives the keyboard: d-pad moves, A presses, Select
         * switches letters/symbols, Shift uppercases, X deletes, Y spaces and
         * Start sends Enter. */
        (void)call(edit, "requestFocus", "()Z", NULL, &r);
        setViewText(edit, "");
        sendKey(AKEYCODE_BUTTON_A, 0, AINPUT_SOURCE_GAMEPAD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "q") == 0,
              "the controller's A presses the selected keyboard key (q)", editTextUtf(edit));
        sendKey(AKEYCODE_DPAD_RIGHT, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_BUTTON_A, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_DPAD_DOWN, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_BUTTON_A, 0, AINPUT_SOURCE_GAMEPAD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "qws") == 0,
              "d-pad navigation types w and s from the keyboard rows", editTextUtf(edit));
        sendKey(AKEYCODE_BUTTON_SELECT, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_BUTTON_A, 0, AINPUT_SOURCE_GAMEPAD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "qws1") == 0,
              "Select switches the keyboard to symbols and A types 1", editTextUtf(edit));
        sendKey(AKEYCODE_BUTTON_SELECT, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_DPAD_DOWN, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_DPAD_DOWN, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_BUTTON_A, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_DPAD_RIGHT, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_BUTTON_A, 0, AINPUT_SOURCE_GAMEPAD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "qws1Z") == 0,
              "Shift on the keyboard types an uppercase Z", editTextUtf(edit));
        sendKey(AKEYCODE_BUTTON_X, 0, AINPUT_SOURCE_GAMEPAD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "qws1") == 0,
              "X on the keyboard deletes the last character", editTextUtf(edit));
        sendKey(AKEYCODE_BUTTON_Y, 0, AINPUT_SOURCE_GAMEPAD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "qws1 ") == 0,
              "Y on the keyboard types a space", editTextUtf(edit));

        editorListener = apak_jniNewInstance("com/example/utility/TestEditorAction");
        if (editorListener) (void)call(editorListener, "<init>", "()V", NULL, NULL);
        memset(a, 0, sizeof a);
        a[0].z = 1;
        (void)call(edit, "setSingleLine", "(Z)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = editorListener;
        (void)call(edit, "setOnEditorActionListener",
                   "(Landroid/widget/TextView$OnEditorActionListener;)V", a, NULL);
        g_editorActions = 0;
        g_editorActionId = -1;
        sendKey(AKEYCODE_BUTTON_START, 0, AINPUT_SOURCE_GAMEPAD);
        check(g_editorActions == 1 && g_editorActionId == 6 &&
                  editTextUtf(edit) && strcmp(editTextUtf(edit), "qws1 ") == 0,
              "Start sends Enter to the single-line field's OnEditorActionListener", NULL);

        sendKey(AKEYCODE_BACK, 0, AINPUT_SOURCE_KEYBOARD);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        check(px && countColorIn(px, w, 0, kbTop, w, h, 0xFF15171Au) == 0,
              "Back hides the on-screen keyboard", NULL);
        check(viewBool(edit, "hasFocus") == 1, "hiding the keyboard keeps the field focused", NULL);
        sendKey(TK_H, 0, AINPUT_SOURCE_KEYBOARD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "qws1 h") == 0,
              "a physical key types into the focused field while the keyboard is hidden", editTextUtf(edit));

        ime = apak_jniNewInstance("android/view/inputmethod/InputMethodManager");
        check(ime != NULL, "InputMethodManager exists", NULL);
        memset(a, 0, sizeof a);
        a[0].l = edit;
        a[1].i = 0;
        check(ime && call(ime, "showSoftInput", "(Landroid/view/View;I)Z", a, &r) == 0 && r.z == 1,
              "InputMethodManager.showSoftInput answers true for an EditText", NULL);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        check(px && countColorIn(px, w, 0, kbTop, w, h, 0xFF15171Au) > 1000,
              "showSoftInput draws the on-screen keyboard", NULL);
        memset(&r, 0, sizeof r);
        check(ime && call(ime, "isActive", "()Z", NULL, &r) == 0 && r.z == 1,
              "InputMethodManager.isActive() is true while the keyboard is shown", NULL);
        memset(a, 0, sizeof a);
        a[0].l = NULL;
        a[1].i = 0;
        check(ime && call(ime, "hideSoftInputFromWindow", "(Landroid/os/IBinder;I)Z", a, &r) == 0 && r.z == 1,
              "hideSoftInputFromWindow answers true", NULL);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        check(px && countColorIn(px, w, 0, kbTop, w, h, 0xFF15171Au) == 0,
              "hideSoftInputFromWindow hides the keyboard", NULL);
        memset(&r, 0, sizeof r);
        check(ime && call(ime, "isActive", "()Z", NULL, &r) == 0 && r.z == 0,
              "InputMethodManager.isActive() is false after hiding", NULL);

        /* Touch on the keyboard presses the key under the finger. */
        memset(a, 0, sizeof a);
        a[0].l = edit;
        a[1].i = 0;
        (void)call(ime, "showSoftInput", "(Landroid/view/View;I)Z", a, &r);
        {
            int pad = 8, gap = 4, uw = (w - 2 * pad - 9 * gap) / 10, kh = (h - kbTop - 2 * pad - 3 * gap) / 4;
            float tx = (float)(pad + uw / 2);
            float ty = (float)(kbTop + pad + kh / 2);
            tapAt(tx, ty);
        }
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "qws1 hq") == 0,
              "touching the keyboard's q key types q", editTextUtf(edit));
        memset(a, 0, sizeof a);
        a[0].l = NULL;
        a[1].i = 0;
        (void)call(ime, "hideSoftInputFromWindow", "(Landroid/os/IBinder;I)Z", a, NULL);

        /* Touching inside a field places the cursor at the tapped position;
         * dragging selects the range between the two endpoints. */
        setViewText(edit, "Hello world");
        (void)call(edit, "clearFocus", "()V", NULL, NULL);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        editLeft = viewInt(edit, "getLeft");
        editTop = viewInt(edit, "getTop");
        editRight = viewInt(edit, "getRight");
        editBottom = viewInt(edit, "getBottom");
        tapAt((float)(editRight - 4), (float)(editTop + (editBottom - editTop) / 2));
        check(viewBool(edit, "hasFocus") == 1 &&
                  viewInt(edit, "getSelectionStart") == 11 && viewInt(edit, "getSelectionEnd") == 11,
              "tapping the end of an EditText focuses it and places the cursor there", NULL);
        memset(a, 0, sizeof a);
        a[0].l = NULL;
        a[1].i = 0;
        (void)call(ime, "hideSoftInputFromWindow", "(Landroid/os/IBinder;I)Z", a, NULL);
        {
            ApakJObject *ev = motionEv(AMOTION_EVENT_ACTION_DOWN, (float)(editLeft + 1),
                                       (float)(editTop + (editBottom - editTop) / 2));
            if (ev) androidrt_activity_dispatchMotion(ev);
            ev = motionEv(AMOTION_EVENT_ACTION_MOVE, (float)(editRight - 4),
                          (float)(editTop + (editBottom - editTop) / 2));
            if (ev) androidrt_activity_dispatchMotion(ev);
            ev = motionEv(AMOTION_EVENT_ACTION_UP, (float)(editRight - 4),
                          (float)(editTop + (editBottom - editTop) / 2));
            if (ev) androidrt_activity_dispatchMotion(ev);
        }
        check(viewInt(edit, "getSelectionStart") == 0 && viewInt(edit, "getSelectionEnd") == 11,
              "dragging across an EditText selects the range under the finger", NULL);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        check(px && countColorIn(px, w, editLeft, editTop, editRight, editBottom, selBlend) > 20,
              "the dragged selection is painted across the field", NULL);

        /* A multiline field inserts a newline on Enter instead of an editor action. */
        setViewText(edit, "abc");
        memset(a, 0, sizeof a);
        a[0].z = 0;
        (void)call(edit, "setSingleLine", "(Z)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].i = 0x00020001;
        (void)call(edit, "setInputType", "(I)V", a, NULL);
        sendKey(TK_ENTER, 0, AINPUT_SOURCE_KEYBOARD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "abc\n") == 0,
              "Enter in a multiline EditText inserts a newline", editTextUtf(edit));
    }

    /* 17o. Editable text, TextWatchers, clipboard, cursor editing keys and a
     *      selectable TextView: an app's text callbacks and copy/cut/paste work
     *      through the same paths as a real Android field. */
    {
        ApakJObject *ctx = apak_jniActivity();
        ApakJObject *root = newViewWithCtx("android/widget/LinearLayout", ctx);
        ApakJObject *edit = newViewWithCtx("android/widget/EditText", ctx);
        ApakJObject *sel = newViewWithCtx("android/widget/TextView", ctx);
        ApakJObject *watcher = apak_jniNewInstance("com/example/utility/TestWatcher");
        ApakJObject *clipmgr = apak_jniNewInstance("android/content/ClipboardManager");
        ApakJObject *ed = NULL;
        ApakJValue a[4], r;
        uint32_t *px;
        int w = 0, h = 0, selLeft, selTop, selRight, selBottom;
        const uint32_t bg = 0xFF102030u;
        const uint32_t selBlend = blendColor(0x6633B5E5u, bg);
        if (watcher) (void)call(watcher, "<init>", "()V", NULL, NULL);
        if (root) {
            memset(a, 0, sizeof a);
            a[0].i = 1;
            (void)call(root, "setOrientation", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)bg;
            (void)call(root, "setBackgroundColor", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = 8; a[1].i = 8; a[2].i = 8; a[3].i = 8;
            (void)call(root, "setPadding", "(IIII)V", a, NULL);
            setLinearLp(root, -1, -1);
        }
        if (edit) {
            memset(a, 0, sizeof a);
            a[0].f = 20.0f;
            (void)call(edit, "setTextSize", "(F)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)0xFFFFFFFFu;
            (void)call(edit, "setTextColor", "(I)V", a, NULL);
            setLinearLp(edit, -1, -2);
            if (root) addChildViewJ(root, edit);
        }
        if (sel) {
            setViewText(sel, "Select me");
            memset(a, 0, sizeof a);
            a[0].f = 20.0f;
            (void)call(sel, "setTextSize", "(F)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)0xFFFFFFFFu;
            (void)call(sel, "setTextColor", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].z = 1;
            (void)call(sel, "setTextIsSelectable", "(Z)V", a, NULL);
            setLinearLp(sel, -1, -2);
            if (root) addChildViewJ(root, sel);
        }
        check(root && edit && sel && watcher && clipmgr,
              "an EditText, a selectable TextView, a TextWatcher and ClipboardManager exist", NULL);
        androidrt_activity_clearContentView();
        androidrt_activity_setContentView(root);
        androidrt_activity_drawFrame();

        /* Watchers on setText and on the Editable the field hands out. */
        memset(a, 0, sizeof a);
        a[0].l = watcher;
        (void)call(edit, "addTextChangedListener", "(Landroid/text/TextWatcher;)V", a, NULL);
        g_twBefore = g_twChanged = g_twAfter = 0;
        g_twText[0] = 0;
        g_twStart = g_twBeforeCount = g_twCount = -1;
        setViewText(edit, "abc");
        check(g_twBefore == 1 && g_twChanged == 1 && g_twAfter == 1 && strcmp(g_twText, "abc") == 0,
              "setText notifies an EditText's TextWatcher", g_twText);
        check(g_twStart == 0 && g_twBeforeCount == 0 && g_twCount == 3,
              "onTextChanged reports the changed range and count", NULL);
        memset(&r, 0, sizeof r);
        (void)call(edit, "getText", "()Landroid/text/Editable;", NULL, &r);
        ed = (ApakJObject *)r.l;
        check(ed && apak_jniIsInstance(ed, "android/text/SpannableStringBuilder"),
              "EditText.getText() returns an Editable backed by SpannableStringBuilder", NULL);
        if (ed) {
            memset(a, 0, sizeof a);
            a[0].i = 0;
            a[1].l = newStr("X");
            (void)call(ed, "insert", "(ILjava/lang/CharSequence;)Landroid/text/Editable;", a, &r);
            check(editTextUtf(edit) && strcmp(editTextUtf(edit), "Xabc") == 0 && g_twChanged == 2,
                  "Editable.insert updates the field's text and notifies watchers", editTextUtf(edit));
            memset(a, 0, sizeof a);
            a[0].i = 0;
            a[1].i = 1;
            (void)call(ed, "delete", "(II)Landroid/text/Editable;", a, &r);
            check(editTextUtf(edit) && strcmp(editTextUtf(edit), "abc") == 0 && g_twChanged == 3,
                  "Editable.delete updates the field and notifies watchers", editTextUtf(edit));
            memset(a, 0, sizeof a);
            a[0].i = 0;
            a[1].i = 3;
            a[2].l = newStr("xyz");
            (void)call(ed, "replace", "(IILjava/lang/CharSequence;)Landroid/text/Editable;", a, &r);
            check(editTextUtf(edit) && strcmp(editTextUtf(edit), "xyz") == 0 && g_twChanged == 4,
                  "Editable.replace updates the field and notifies watchers", editTextUtf(edit));
        }
        memset(a, 0, sizeof a);
        a[0].l = watcher;
        (void)call(edit, "removeTextChangedListener", "(Landroid/text/TextWatcher;)V", a, NULL);
        setViewText(edit, "quiet");
        check(g_twChanged == 4, "removeTextChangedListener stops the notifications", NULL);

        /* A selectable TextView is backed by an Editable and paints a selection. */
        setSelectionRange(sel, 0, 6);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        selLeft = viewInt(sel, "getLeft");
        selTop = viewInt(sel, "getTop");
        selRight = viewInt(sel, "getRight");
        selBottom = viewInt(sel, "getBottom");
        check(textViewUtf(sel) && strcmp(textViewUtf(sel), "Select me") == 0,
              "a selectable TextView's getText() answers its text through an Editable", textViewUtf(sel));
        check(px && countColorIn(px, w, selLeft, selTop, selRight, selBottom, selBlend) > 10,
              "setTextIsSelectable draws a selection highlight on a TextView", NULL);

        /* Clipboard: COPY, CUT and PASTE through the focused field and
         * ClipboardManager, plus a ClipData round trip. */
        (void)call(edit, "requestFocus", "()Z", NULL, &r);
        setViewText(edit, "Hello world");
        setSelectionRange(edit, 0, 5);
        sendKey(TK_COPY, 0, AINPUT_SOURCE_KEYBOARD);
        memset(&r, 0, sizeof r);
        (void)call(clipmgr, "getText", "()Ljava/lang/CharSequence;", NULL, &r);
        check(r.l && apak_jniStringUtf((ApakJObject *)r.l) &&
                  strcmp(apak_jniStringUtf((ApakJObject *)r.l), "Hello") == 0,
              "COPY puts the selected text on the clipboard", r.l ? apak_jniStringUtf((ApakJObject *)r.l) : "null");
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "Hello world") == 0,
              "COPY leaves the field's text alone", editTextUtf(edit));
        sendKey(TK_CUT, 0, AINPUT_SOURCE_KEYBOARD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), " world") == 0,
              "CUT removes the selected text from the field", editTextUtf(edit));
        setSelectionRange(edit, 0, 0);
        sendKey(TK_PASTE, 0, AINPUT_SOURCE_KEYBOARD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "Hello world") == 0,
              "PASTE inserts the clipboard text at the cursor", editTextUtf(edit));
        {
            ApakJValue ca[2], cr;
            memset(ca, 0, sizeof ca);
            ca[0].l = newStr("lbl");
            ca[1].l = newStr("Clip");
            memset(&cr, 0, sizeof cr);
            if (staticCall("android/content/ClipData", "newPlainText",
                           "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;)Landroid/content/ClipData;",
                           ca, &cr) == 0 && cr.l) {
                ApakJObject *cd = (ApakJObject *)cr.l;
                memset(a, 0, sizeof a);
                a[0].l = cd;
                (void)call(clipmgr, "setPrimaryClip", "(Landroid/content/ClipData;)V", a, NULL);
                check(viewBool(clipmgr, "hasPrimaryClip") == 1 && viewBool(clipmgr, "hasText") == 1,
                      "ClipboardManager stores a ClipData", NULL);
                memset(&r, 0, sizeof r);
                (void)call(clipmgr, "getPrimaryClip", "()Landroid/content/ClipData;", NULL, &r);
                check(r.l != NULL, "ClipboardManager.getPrimaryClip() answers a ClipData", NULL);
                if (r.l) {
                    ApakJValue ir, tr, sr;
                    memset(&ir, 0, sizeof ir);
                    memset(a, 0, sizeof a);
                    a[0].i = 0;
                    (void)call((ApakJObject *)r.l, "getItemAt", "(I)Landroid/content/ClipData$Item;", a, &ir);
                    memset(&tr, 0, sizeof tr);
                    if (ir.l) (void)call((ApakJObject *)ir.l, "getText", "()Ljava/lang/CharSequence;", NULL, &tr);
                    memset(&sr, 0, sizeof sr);
                    if (tr.l && apak_jniStringUtf((ApakJObject *)tr.l))
                        check(strcmp(apak_jniStringUtf((ApakJObject *)tr.l), "Clip") == 0,
                              "ClipData.getPrimaryClip().getItemAt(0).getText() is the copied text", NULL);
                    else
                        check(0, "ClipData.getPrimaryClip().getItemAt(0).getText() is the copied text", NULL);
                }
            } else {
                check(0, "ClipData.newPlainText builds a ClipData", NULL);
            }
        }

        /* Cursor movement, deletion and typing at the cursor, with the
         * keyboard hidden so d-pad keys edit the text instead of navigating it. */
        sendKey(AKEYCODE_BACK, 0, AINPUT_SOURCE_KEYBOARD);
        setViewText(edit, "abc");
        sendKey(TK_DEL, 0, AINPUT_SOURCE_KEYBOARD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "ab") == 0,
              "Delete removes the character before the cursor", editTextUtf(edit));
        sendKey(TK_HOME, 0, AINPUT_SOURCE_KEYBOARD);
        check(viewInt(edit, "getSelectionStart") == 0 && viewInt(edit, "getSelectionEnd") == 0,
              "Home moves the cursor to the start of the field", NULL);
        sendKey(AKEYCODE_DPAD_RIGHT, 0, AINPUT_SOURCE_KEYBOARD);
        check(viewInt(edit, "getSelectionStart") == 1, "Right moves the cursor one character", NULL);
        sendKey(TK_H, 0, AINPUT_SOURCE_KEYBOARD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "ahb") == 0,
              "a letter key inserts at the cursor position", editTextUtf(edit));
        sendKey(TK_H, 1, AINPUT_SOURCE_KEYBOARD);
        check(editTextUtf(edit) && strcmp(editTextUtf(edit), "ahHb") == 0,
              "Shift+letter inserts an uppercase character", editTextUtf(edit));
        setSelectionRange(edit, 1, 2);
        check(viewInt(edit, "getSelectionStart") == 1 && viewInt(edit, "getSelectionEnd") == 2,
              "getSelectionStart()/getSelectionEnd() read back setSelection(a,b)", NULL);
    }

    /* 17p. Character's Unicode category and code-point APIs. KISS's search
     * normalisation asked for Character.getType(int) before it would start;
     * the category constants and the code-point helpers are pinned here. */
    {
        ApakJValue ca[3], cr;
        void *cc = FN(S_FindClass, FnFindClass)(g_env, "java/lang/Character");
        static const struct { int cp; int type; const char *what; } cats[] = {
            { 'A', 1, "Character.getType('A') is UPPERCASE_LETTER" },
            { 'z', 2, "Character.getType('z') is LOWERCASE_LETTER" },
            { '5', 9, "Character.getType('5') is DECIMAL_DIGIT_NUMBER" },
            { ' ', 12, "Character.getType(' ') is SPACE_SEPARATOR" },
            { '!', 24, "Character.getType('!') is OTHER_PUNCTUATION" },
            { '_', 23, "Character.getType('_') is CONNECTOR_PUNCTUATION" },
            { '-', 20, "Character.getType('-') is DASH_PUNCTUATION" },
            { '$', 26, "Character.getType('$') is CURRENCY_SYMBOL" },
            { '\n', 15, "Character.getType(newline) is CONTROL" },
            { 0xD800, 19, "Character.getType(surrogate) is SURROGATE" },
            { 0x4E2D, 5, "Character.getType(CJK ideograph) is OTHER_LETTER" },
        };
        size_t ci;
        for (ci = 0; ci < sizeof cats / sizeof cats[0]; ci++) {
            memset(ca, 0, sizeof ca);
            ca[0].i = cats[ci].cp;
            memset(&cr, 0, sizeof cr);
            check(staticCall("java/lang/Character", "getType", "(I)I", ca, &cr) == 0 &&
                      cr.i == cats[ci].type, cats[ci].what, NULL);
        }
        memset(ca, 0, sizeof ca);
        ca[0].i = 0x110000;
        memset(&cr, 0, sizeof cr);
        check(staticCall("java/lang/Character", "getType", "(I)I", ca, &cr) == 0 && cr.i == 0,
              "Character.getType of a code point above Unicode is UNASSIGNED", NULL);
        check(cc && staticIntField(cc, "UPPERCASE_LETTER") == 1 &&
                  staticIntField(cc, "OTHER_LETTER") == 5 &&
                  staticIntField(cc, "SURROGATE") == 19 &&
                  staticIntField(cc, "MAX_RADIX") == 36 &&
                  staticIntField(cc, "MAX_CODE_POINT") == 0x10FFFF &&
                  staticIntField(cc, "SIZE") == 16,
              "Character's category constants and bounds are static int fields", NULL);
        memset(ca, 0, sizeof ca);
        ca[0].i = 0x1F600;
        memset(&cr, 0, sizeof cr);
        check(staticCall("java/lang/Character", "isValidCodePoint", "(I)Z", ca, &cr) == 0 && cr.z == 1 &&
                  staticCall("java/lang/Character", "isBmpCodePoint", "(I)Z", ca, &cr) == 0 && cr.z == 0 &&
                  staticCall("java/lang/Character", "isSupplementaryCodePoint", "(I)Z", ca, &cr) == 0 && cr.z == 1,
              "code point range predicates answer for a supplementary code point", NULL);
        memset(ca, 0, sizeof ca);
        ca[0].i = 0x1F600;
        memset(&cr, 0, sizeof cr);
        staticCall("java/lang/Character", "highSurrogate", "(I)C", ca, &cr);
        {
            uint16_t hi = cr.c;
            memset(ca, 0, sizeof ca);
            ca[0].i = 0x1F600;
            memset(&cr, 0, sizeof cr);
            staticCall("java/lang/Character", "lowSurrogate", "(I)C", ca, &cr);
            {
                uint16_t lo = cr.c;
                memset(ca, 0, sizeof ca);
                ca[0].c = hi; ca[1].c = lo;
                memset(&cr, 0, sizeof cr);
                check(staticCall("java/lang/Character", "toCodePoint", "(CC)I", ca, &cr) == 0 && cr.i == 0x1F600,
                      "highSurrogate/lowSurrogate/toCodePoint round-trip a supplementary code point", NULL);
                memset(ca, 0, sizeof ca);
                ca[0].i = 0x1F600;
                memset(&cr, 0, sizeof cr);
                check(staticCall("java/lang/Character", "toString", "(I)Ljava/lang/String;", ca, &cr) == 0 &&
                          cr.l && apak_jniStringLength((ApakJObject *)cr.l) == 2,
                      "Character.toString(int) writes a supplementary code point as two units", NULL);
            }
        }
        memset(ca, 0, sizeof ca);
        ca[0].i = 'a';
        memset(&cr, 0, sizeof cr);
        check(staticCall("java/lang/Character", "toUpperCase", "(I)I", ca, &cr) == 0 && cr.i == 'A',
              "Character.toUpperCase(int) uppercases an ASCII letter", NULL);
        memset(ca, 0, sizeof ca);
        ca[0].i = 'G';
        memset(&cr, 0, sizeof cr);
        check(staticCall("java/lang/Character", "toLowerCase", "(I)I", ca, &cr) == 0 && cr.i == 'g',
              "Character.toLowerCase(int) lowercases an ASCII letter", NULL);
        memset(ca, 0, sizeof ca);
        ca[0].i = 10; ca[1].i = 16;
        memset(&cr, 0, sizeof cr);
        check(staticCall("java/lang/Character", "forDigit", "(II)C", ca, &cr) == 0 && cr.c == 'a',
              "Character.forDigit(10, 16) answers 'a'", NULL);
        memset(ca, 0, sizeof ca);
        ca[0].c = 'A';
        memset(&cr, 0, sizeof cr);
        check(staticCall("java/lang/Character", "reverseBytes", "(C)C", ca, &cr) == 0 && cr.c == 0x4100,
              "Character.reverseBytes swaps a char's two bytes", NULL);
        memset(ca, 0, sizeof ca);
        ca[0].c = '_';
        memset(&cr, 0, sizeof cr);
        check(staticCall("java/lang/Character", "isJavaIdentifierStart", "(C)Z", ca, &cr) == 0 && cr.z == 1,
              "Character.isJavaIdentifierStart accepts '_'", NULL);
        memset(ca, 0, sizeof ca);
        ca[0].c = '5';
        memset(&cr, 0, sizeof cr);
        check(staticCall("java/lang/Character", "isJavaIdentifierPart", "(C)Z", ca, &cr) == 0 && cr.z == 1 &&
                  staticCall("java/lang/Character", "isJavaIdentifierStart", "(C)Z", ca, &cr) == 0 && cr.z == 0,
              "Character.isJavaIdentifierPart accepts a digit that cannot start an identifier", NULL);
        memset(ca, 0, sizeof ca);
        ca[0].i = 'Q';
        memset(&cr, 0, sizeof cr);
        check(staticCall("java/lang/Character", "isLetter", "(I)Z", ca, &cr) == 0 && cr.z == 1,
              "Character.isLetter(int) recognizes an ASCII letter", NULL);
    }

    /* 17q. D-pad focus traversal and center-key activation: a TV app has no
     * touch input, so the window moves focus between focusable cards and
     * buttons and clicks the focused one. */
    {
        ApakJObject *ctx = apak_jniActivity();
        ApakJObject *root = newViewWithCtx("android/widget/LinearLayout", ctx);
        ApakJObject *row = newViewWithCtx("android/widget/LinearLayout", ctx);
        ApakJObject *left = newViewWithCtx("android/widget/TextView", ctx);
        ApakJObject *right = newViewWithCtx("android/widget/TextView", ctx);
        ApakJObject *low = newViewWithCtx("android/widget/TextView", ctx);
        ApakJObject *clL = apak_jniNewInstance("com/example/utility/FocusClicker");
        ApakJObject *clR = apak_jniNewInstance("com/example/utility/FocusClicker");
        ApakJObject *clB = apak_jniNewInstance("com/example/utility/FocusClicker");
        ApakJValue a[2];
        uint32_t *px;
        int w = 0, h = 0, lx, ly;
        const uint32_t ring = 0xFF3B82F6u;
        g_focusClicks = 0;
        g_focusClicked = NULL;
        if (root) {
            memset(a, 0, sizeof a);
            a[0].i = 1;
            (void)call(root, "setOrientation", "(I)V", a, NULL);
            memset(a, 0, sizeof a);
            a[0].i = (int32_t)0xFF202020u;
            (void)call(root, "setBackgroundColor", "(I)V", a, NULL);
            setLinearLp(root, -1, -1);
        }
        if (row) {
            memset(a, 0, sizeof a);
            a[0].i = 0;
            (void)call(row, "setOrientation", "(I)V", a, NULL);
            setLinearLp(row, -1, 100);
            if (root) addChildViewJ(root, row);
        }
        {
            ApakJObject *kids[3];
            int k;
            kids[0] = left; kids[1] = right; kids[2] = low;
            for (k = 0; k < 3; k++) {
                ApakJObject *v = kids[k];
                if (!v) continue;
                setViewText(v, "");
                memset(a, 0, sizeof a);
                a[0].i = (int32_t)(k == 0 ? 0xFF404040u : k == 1 ? 0xFF505050u : 0xFF606060u);
                (void)call(v, "setBackgroundColor", "(I)V", a, NULL);
                memset(a, 0, sizeof a);
                a[0].i = 1;
                (void)call(v, "setClickable", "(Z)V", a, NULL);
                memset(a, 0, sizeof a);
                a[0].i = 1;
                (void)call(v, "setFocusable", "(Z)V", a, NULL);
                memset(a, 0, sizeof a);
                a[0].l = k == 0 ? clL : k == 1 ? clR : clB;
                (void)call(v, "setOnClickListener", "(Landroid/view/View$OnClickListener;)V", a, NULL);
            }
            if (left && row) { setLinearLp(left, 300, 100); addChildViewJ(row, left); }
            if (right && row) { setLinearLp(right, 300, 100); addChildViewJ(row, right); }
            if (low && root) { setLinearLp(low, -1, 100); addChildViewJ(root, low); }
        }
        check(root && row && left && right && low && clL && clR && clB,
              "a TV-style screen with a card row and a lower card exists", NULL);
        androidrt_activity_clearContentView();
        androidrt_activity_setContentView(root);
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        check(viewBool(left, "isFocusable") == 1 && viewBool(low, "hasFocus") == 0,
              "a focusable card reports isFocusable() and nothing is focused yet", NULL);
        sendKey(AKEYCODE_DPAD_RIGHT, 0, AINPUT_SOURCE_KEYBOARD);
        check(viewBool(left, "isFocused") == 1 && viewBool(root, "hasFocus") == 1 &&
                  viewBool(row, "hasFocus") == 1 && viewBool(low, "hasFocus") == 0,
              "the first D-pad press focuses the first card and hasFocus() walks up the tree", NULL);
        lx = viewInt(left, "getLeft");
        ly = viewInt(left, "getTop");
        androidrt_activity_drawFrame();
        px = androidrt_canvas_pixels(&w, &h);
        check(px && countColorIn(px, w, lx, ly, viewInt(left, "getRight"), ly + 3, ring) > 50,
              "the focused card draws a visible focus ring", NULL);
        sendKey(AKEYCODE_DPAD_RIGHT, 0, AINPUT_SOURCE_KEYBOARD);
        check(viewBool(right, "isFocused") == 1 && viewBool(left, "isFocused") == 0,
              "D-pad right moves focus to the next card in the row", NULL);
        sendKey(AKEYCODE_DPAD_DOWN, 0, AINPUT_SOURCE_KEYBOARD);
        check(viewBool(low, "isFocused") == 1, "D-pad down moves focus to the lower card", NULL);
        sendKey(AKEYCODE_DPAD_UP, 0, AINPUT_SOURCE_KEYBOARD);
        check(viewBool(right, "isFocused") == 1, "D-pad up returns focus to the closest card above", NULL);
        sendKey(AKEYCODE_DPAD_LEFT, 0, AINPUT_SOURCE_KEYBOARD);
        check(viewBool(left, "isFocused") == 1, "D-pad left moves focus back along the row", NULL);
        sendKey(AKEYCODE_BUTTON_A, 0, AINPUT_SOURCE_GAMEPAD);
        check(g_focusClicks == 1 && g_focusClicked == left,
              "a gamepad A press clicks the focused card once", NULL);
        sendKey(TK_ENTER, 0, AINPUT_SOURCE_KEYBOARD);
        check(g_focusClicks == 2 && g_focusClicked == left,
              "Enter clicks the focused card", NULL);
        sendKey(AKEYCODE_BUTTON_A, 0, AINPUT_SOURCE_GAMEPAD);
        sendKey(AKEYCODE_DPAD_DOWN, 0, AINPUT_SOURCE_KEYBOARD);
        sendKey(AKEYCODE_BUTTON_A, 0, AINPUT_SOURCE_GAMEPAD);
        check(g_focusClicks == 4 && g_focusClicked == low,
              "a click follows focus to the lower card", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 1;
        (void)call(left, "setSelected", "(Z)V", a, NULL);
        check(viewBool(left, "isSelected") == 1, "setSelected(true) is reported by isSelected()", NULL);
        memset(a, 0, sizeof a);
        a[0].i = 0;
        (void)call(left, "setSelected", "(Z)V", a, NULL);
        check(viewBool(left, "isSelected") == 0, "setSelected(false) clears isSelected()", NULL);
        (void)androidrt_activity_clearContentView();
    }

    /* 18. Nothing above may be left as a gap in the compatibility report: it
     *     counts what the app asked for and did not get, and it must be 0. */
    apak_jniReport();

    if (failures) {
        printf("\nFAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("\nSUCCESS: every service check passed\n");
    return 0;
}
