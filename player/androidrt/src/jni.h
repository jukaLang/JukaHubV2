/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* jni.h — AndroidRT's Java Native Interface (internal API).
 *
 * There is no full Android Java VM in the runtime. jnienv.c implements the
 * JavaVM and JNIEnv function tables (JNI 1.6, the 233-slot table Android
 * exposes) on a small object model, and dexvm.c interprets an APK's own DEX
 * against it for the Java-startup tier: classes registered BY NAME whose methods and fields
 * are implemented in C, objects behind reference-counted handles (strings,
 * primitive/object arrays, instances, class objects, direct buffers), local
 * reference frames per thread, global and weak references, pending
 * exceptions, RegisterNatives tables the runtime can call back into, and
 * AttachCurrentThread for game threads.
 *
 * What is NOT implemented is never faked silently:
 *   FindClass of a class nobody implements returns NULL (the APK's own DEX
 *   classes become "phantom" classes so their lookups still succeed);
 *   GetMethodID/GetFieldID of a member nobody implements returns a phantom
 *   member whose calls return 0/false/0.0/null; and every such name is
 *   logged ONCE — those [androidrt][jni] lines are the compatibility report.
 *
 * Class packs (jnipack_*.c) add the Java classes one game family needs and
 * are selected by the manifest's package name.
 */
#ifndef ANDROIDRT_JNI_H
#define ANDROIDRT_JNI_H

#include <stdarg.h>
#include <stddef.h>
#include <stdint.h>

#define APAK_JNI_VERSION_1_6 0x00010006
#define APAK_JNI_OK          0
#define APAK_JNI_ERR         (-1)
#define APAK_JNI_EDETACHED   (-2)
#define APAK_JNI_EVERSION    (-3)
#define APAK_JNI_MAXARGS     128

/* jvalue: the same 8-byte union every JNI caller passes. */
typedef union ApakJValue {
    uint8_t z;
    int8_t b;
    uint16_t c;
    int16_t s;
    int32_t i;
    int64_t j;
    float f;
    double d;
    void *l;
} ApakJValue;

typedef struct ApakJObject ApakJObject;
typedef struct ApakJClass ApakJClass;
typedef struct ApakJMethod ApakJMethod;

/* One call into a C-implemented Java method. Objects in args are borrowed;
 * an object returned in ret.l becomes a local reference of the caller (the
 * implementation must not release it). */
typedef struct ApakJCall {
    void *env;                 /* the calling thread's JNIEnv*            */
    ApakJMethod *method;
    ApakJObject *self;         /* NULL for static methods                 */
    const ApakJValue *args;
    int nargs;
    ApakJValue ret;
} ApakJCall;

typedef void (*ApakJImpl)(ApakJCall *c);

typedef struct ApakJMethodDef {
    const char *name;
    const char *sig;           /* JNI descriptor, "(Ljava/lang/String;)I" */
    int isStatic;
    ApakJImpl impl;
} ApakJMethodDef;

typedef struct ApakJFieldDef {
    const char *name;
    const char *sig;
    int isStatic;
} ApakJFieldDef;

typedef struct ApakJClassDef {
    const char *name;               /* "com/mojang/minecraftpe/MainActivity" */
    const char *super;              /* NULL: java/lang/Object                */
    const ApakJMethodDef *methods;  /* {NULL}-terminated, may be NULL        */
    const ApakJFieldDef *fields;    /* {NULL}-terminated, may be NULL        */
} ApakJClassDef;

/* What the runtime tells the JNI layer about this launch. */
typedef struct ApakJniConfig {
    const char *packageName;   /* manifest package, "" when unknown       */
    const char *activityClass; /* launcher activity, dotted, "" if unknown */
    const char *versionName;
    const char *apkPath;
    const char *stagedRoot;
    const char *libDir;        /* staged lib/<abi>                       */
    const char *dataRoot;      /* ANDROIDPAK_DATA                        */
    const char *filesDir;      /* <data>/files    (internal storage)     */
    const char *externalDir;   /* <data>/external (external storage)     */
    const char *obbDir;
    const char *cacheDir;
    const char *model;         /* "TrimUI Smart Pro"                     */
    const char *board;         /* "tg5040"                               */
    int panelW, panelH;        /* the window the game draws into         */
    float dpi;                 /* physical dots per inch of the panel    */
    int sdkVersion;
    int enableOnBackInvoked;  /* manifest android:enableOnBackInvokedCallback */
    int gameActivity;          /* the entry is GameActivity, not NativeActivity */
    void *assetManager;        /* AAssetManager* behind AssetManager objects */
    /* exported symbol of the game's loaded libraries (Java_* natives) */
    void *(*resolveSymbol)(const char *name);
    /* System.loadLibrary: load lib<name>.so from the stage, 0 = loaded. */
    int (*loadLibrary)(const char *name);
    /* 1 when the APK's DEX defines the class; *super = its superclass */
    int (*classInApk)(const char *name, const char **superName);
    /* Called once, after the framework classes exist and before the activity
     * object is made: the bytecode VM (dexvm.c) declares the APK's own classes
     * and methods here, so the activity it creates is an instance of the real
     * class with its real members, not a phantom. */
    void (*bindApkClasses)(void);
} ApakJniConfig;

/* Lifecycle points the runtime reports to class packs. */
enum {
    APAK_JNI_EV_BEFORE_ONCREATE = 1, /* JNI_OnLoad done, activity object exists */
    APAK_JNI_EV_AFTER_ONCREATE,
    APAK_JNI_EV_RESUME,
    APAK_JNI_EV_PAUSE,
    APAK_JNI_EV_DESTROY,
};

typedef struct ApakJniPack {
    const char *name;                 /* "minecraft"                       */
    const char *const *packages;      /* NULL-terminated package names    */
    void (*define)(const ApakJniConfig *cfg);
    const char *activityClass;        /* JNI name of the activity class it implements */
    void (*event)(int event);
} ApakJniPack;

/* ── runner side ─────────────────────────────────────────────────────── */
void apak_jniAddPack(const ApakJniPack *pack);      /* before apak_jniInit */
void apak_jniInit(const ApakJniConfig *cfg);         /* main thread, once  */
const ApakJniConfig *apak_jniConfig(void);
int apak_jniEnabled(void);
/* System.loadLibrary's half: call a library's JNI_OnLoad. */
int apak_jniCallOnLoad(void *onLoad, const char *libName);
void apak_jniEvent(int event);
void apak_jniPump(void);                              /* main loop tick */
void apak_jniReport(void);                            /* at exit        */

/* The interpreter's zone (jnienv.c). A call or field read the DEX interpreter
 * makes adds its object reference here instead of to a JNI frame that never
 * ends; runner.c drains the zone at each drawn frame. */
void apak_jniInterpEnter(void);
void apak_jniLock(void);
void apak_jniUnlock(void);
int apak_jniMonitorEnter(void *o);
int apak_jniMonitorExit(void *o);
int apak_jniWait(void *o, long long ms, int ns);
void apak_jniNotify(void *o, int all);
void apak_jniInterpLeave(void);
size_t apak_jniZoneDrain(void);                       /* release, return how many */
size_t apak_jniZonePeak(void);
size_t apak_jniZoneReleased(void);
size_t apak_jniLocalCount(void);                      /* native-frame locals     */
void apak_prefsFlush(void);                           /* queued apply() writes; at exit */
void apak_dbFlush(void);                              /* a database's unwritten rows; at exit */

/* ── definitions (class packs) ───────────────────────────────────────── */
void apak_jniDefine(const ApakJClassDef *def);
void apak_jniDefineAll(const ApakJClassDef *defs);   /* {NULL}-terminated */
/* Like apak_jniDefine, but a method the class already has keeps its code. */
void apak_jniDefineFill(const ApakJClassDef *def);
void apak_jniDefineBase(void);                        /* jnibase.c       */
void apak_procv8_define(void);                        /* proc_v8.c        */

/* ── helpers for method implementations ─────────────────────────────── */
void *apak_jniMainEnv(void);
void *apak_jniThreadEnv(void);            /* this thread's env (attaches) */
ApakJObject *apak_jniActivity(void);
ApakJObject *apak_jniApplication(void);
void apak_jniApplicationStart(void);

/* New objects are "floating" (no reference yet): return them in ret.l,
 * store them in an array/field, or apak_jniRetain them. */
ApakJObject *apak_jniNewString(const char *utf8);
ApakJObject *apak_jniNewStringUtf16(const uint16_t *chars, int32_t len);
ApakJObject *apak_jniNewInstance(const char *className);
ApakJObject *apak_jniNewArray(char elemType, int32_t len, const char *elemClass);
ApakJObject *apak_jniNewByteArray(const void *data, size_t len);
ApakJObject *apak_jniNewStringArray(const char *const *items, size_t n);
ApakJObject *apak_jniNewIntArray(const int32_t *vals, size_t n);
int apak_jniArraySet(ApakJObject *array, int32_t index, ApakJObject *value);
int32_t apak_jniArrayCount(ApakJObject *array);              /* length, 0 when not an array */
ApakJObject *apak_jniArrayGet(ApakJObject *array, int32_t index); /* reference arrays; NULL when out of range */
void *apak_jniArrayData(ApakJObject *array, int32_t *len, char *elemType);
ApakJObject *apak_jniArrayClone(ApakJObject *array);
const char *apak_jniStringUtf(ApakJObject *str);   /* modified UTF-8, NULL if not a string */
int32_t apak_jniStringLength(ApakJObject *str);
const uint16_t *apak_jniStringChars(ApakJObject *str);
/* Replace a string object's contents (java/lang/String constructors). */
void apak_jniStringSet(ApakJObject *str, const uint16_t *chars, int32_t len);
void apak_jniStringSetUtf8(ApakJObject *str, const char *utf8, size_t len);
/* Class.forName / ClassLoader.loadClass ("com.foo.Bar" or "com/foo/Bar"). */
ApakJClass *apak_jniLoadClass(const char *name);
/* A class the app declared in a DEX it loaded itself (dalvik/system/
 * InMemoryDexClassLoader, DexClassLoader): classes from the APK's own
 * classes*.dex are bound to the interpreter (dexvm.c); a class from a DEX an
 * app loaded at run time is still a phantom that answers defaults. */
ApakJClass *apak_jniLoadDexClass(const char *name);
/* The invocation API's JNI_GetCreatedJavaVMs, for libraries that ask it. */
int32_t apak_jniGetCreatedJavaVMs(void **vms, int32_t cap, int32_t *count);
ApakJObject *apak_jniRetain(ApakJObject *o);
int apak_jniIsObject(const void *p);
/* Reflection objects (java.lang.reflect.Method/Constructor/Field) carry a
 * MethodData/FieldData payload; resolve it to the runtime's JNI member id so
 * FromReflectedMethod/FromReflectedField answer a real jmethodID/jfieldID. */
int apak_jniReflectedMethodInfo(ApakJObject *obj, const char **owner, const char **name, const char **sig,
                                int *isStatic);
int apak_jniReflectedFieldInfo(ApakJObject *obj, const char **owner, const char **name, const char **sig,
                               int *isStatic);
void apak_jniRelease(ApakJObject *o);

int apak_jniFieldSet(ApakJObject *obj, const char *name, ApakJValue v);
int apak_jniFieldGet(ApakJObject *obj, const char *name, ApakJValue *v);
int apak_jniStaticSet(const char *className, const char *name, ApakJValue v);
/* Read a static field by name (the VM's own statics included). 0 on success. */
int apak_jniStaticGet(const char *className, const char *name, ApakJValue *v);
/* Run a class's <clinit> if needed (reflection static access). */
void apak_dexvmEnsureInit(const char *className);
void apak_jniSetPayload(ApakJObject *obj, void *payload, void (*freeFn)(void *));
void *apak_jniPayload(ApakJObject *obj);
/* A JNI NewDirectByteBuffer's address and capacity (NULL/-1 otherwise). */
void *apak_jniDirectBuffer(ApakJObject *obj, int32_t *cap);

ApakJClass *apak_jniFindClass(const char *name);     /* registered or APK class */
int apak_jniClassIsDefined(const char *name);       /* exists in runtime or APK DEX */
ApakJClass *apak_jniClassOf(ApakJObject *obj);
ApakJClass *apak_jniAsClass(ApakJObject *obj);       /* a class object as its class */
ApakJClass *apak_jniSuperclass(ApakJClass *cls);
const char *apak_jniClassName(const ApakJClass *cls);
int apak_jniIsInstance(ApakJObject *obj, const char *className);
const char *apak_jniObjectClassName(ApakJObject *obj);
/* 1 when the object's class has no C-side implementation of its own methods
 * (an APK/interpreted or phantom class), so calling its methods via JNI only
 * creates phantom members. */
int apak_jniObjectIsApkOrPhantom(ApakJObject *obj);
/* Class.isAssignableFrom's relation: sub is sup, or a subclass/subinterface of
 * it (arrays included). */
int apak_jniIsSubclass(ApakJClass *sub, ApakJClass *sup);
/* The declared type letter of a field (Z B C S I J F D L), so reflection can
 * box a primitive value. A null obj reads a static field of className. */
int apak_jniFieldType(ApakJObject *obj, const char *className, const char *name, char *type);
/* Declared fields of a class, for Class.getDeclaredFields()/getFields(). */
int apak_jniDeclaredFieldCount(const char *className);
int apak_jniDeclaredFieldAt(const char *className, int index, const char **name, const char **sig, int *isStatic);
int apak_jniFieldSig(const char *className, const char *name, char *buf, size_t cap);
/* The n-th method a class itself declares under this name (its own table, not
 * its superclasses): count and descriptor, for reflection. */
int apak_jniClassMethodCount(const char *className, const char *name);
const char *apak_jniClassMethodSig(const char *className, const char *name, int index);
/* Every method a class itself declares, for Class.getDeclaredMethods(). */
int apak_jniDeclaredMethodCount(const char *className);
int apak_jniDeclaredMethodAt(const char *className, int index, const char **name, const char **sig, int *isStatic,
                             int *access);
/* The interfaces a class implements, and its raw DEX metadata (access flags,
 * class_def offset) for annotation and signature reflection. */
int apak_jniClassIfaces(const char *className, const char ***out);
int apak_dexvmClassMeta(const char *name, const uint8_t **data, size_t *len, uint32_t *classDefOff, uint32_t *access);
/* Invoke a Java method of self by name (virtual dispatch, phantoms
 * included). 0 when a method was invoked. */
/* One interface a class defined in the runtime's own tables implements
 * (java.util.AbstractList is a List, an ArrayList is a List and a
 * RandomAccess). A check-cast follows these like a class_def's list. */
typedef struct {
    const char *cls;
    const char *iface;
} ApakJIfaceDef;
void apak_jniDefineBaseIfaces(const ApakJIfaceDef *defs);
/* A Java activity through the DEX interpreter may construct framework classes
 * this runtime does not model: make unknown classes phantoms (the report still
 * lists them) instead of aborting onCreate on NoClassDefFoundError. */
void apak_jniUnknownClassesBecomePhantoms(void);
int apak_jniCallMethod(void *env, ApakJObject *self, const char *name, const char *sig, const ApakJValue *args,
                       ApakJValue *ret);
int apak_jniCallStaticMethod(void *env, const char *className, const char *name, const char *sig,
                             const ApakJValue *args, ApakJValue *ret);

/* ── device facts shared by the class packs (jnibase.c) ─────────────── */
int64_t apak_jniMemInfo(const char *key);  /* /proc/meminfo field in bytes, -1 unknown */
int64_t apak_jniProcessRss(void);          /* this process's resident set, bytes */
void apak_jniLocale(char *out, size_t cap); /* "en_US" from LANG/LC_ALL */
int apak_jniNetworkUp(void);                /* a non-loopback interface is up */
void apak_jniFinish(void);                  /* Activity.finish(): end the run */
/* Start another screen of this app: a new activity object of `clsName` becomes
 * the one this app runs, and the launch's activity class follows it, so the DEX
 * tier's onCreate/onStart/onResume reach that class. One screen runs at a time
 * (there is no back stack); 0 on success. */
int apak_jniSetActivityClass(const char *clsName);
void apak_jniActivityLifecycle(const char *method, int withBundle);
/* The new screen gets its own Window, WindowManager and decor view objects (the
 * ones the previous screen set its own delegate into are dropped). */
void apak_jniResetActivityWindow(void);
/* The new screen is themed by its own android:theme: the cached manifest theme
 * and the style the previous screen applied are dropped. */
void apak_jniResetActivityTheme(void);
/* The activity that started another screen has finished: the run carries on with
 * the screen it started (clears the finish request). */
void apak_jniUnfinish(void);
/* The thread that runs the Java activity: a screen start posted from another
 * thread is started from the activity's frame loop, not from that thread. */
void apak_jniMarkActivityThread(void);
int apak_jniOnActivityThread(void);

/* Input events as android.view.KeyEvent / MotionEvent objects (the
 * GameActivity bridge hands these to the game's natives). Times are ns. */
typedef struct ApakKeyEventData {
    int32_t deviceId, source, action, keyCode, repeatCount, metaState, flags, scanCode;
    int64_t eventTimeNs, downTimeNs;
} ApakKeyEventData;

#define APAK_MOTION_AXES 48
typedef struct ApakMotionEventData {
    int32_t deviceId, source, action, buttonState, metaState, flags;
    int64_t eventTimeNs, downTimeNs;
    float axes[APAK_MOTION_AXES];
    /* AMOTION_EVENT_TOOL_TYPE_*: 1 (finger) for the virtual mouse's touch,
     * 0 (unknown) for a stick, which is not a finger. */
    int32_t toolType;
} ApakMotionEventData;

ApakJObject *apak_jniNewKeyEvent(const ApakKeyEventData *d);
ApakJObject *apak_jniNewMotionEvent(const ApakMotionEventData *d);

void apak_jniThrow(void *env, const char *className, const char *message);
int apak_jniExceptionPending(void *env);
/* Describe and clear a pending exception (runtime-initiated calls). */
void apak_jniExceptionReport(void *env, const char *where);
void apak_jniExceptionLogKeep(void *env, const char *where);
int apak_jniHasMethod(const void *obj, const char *name, const char *sig);

/* Call a native method of the game: RegisterNatives entries first, then the
 * exported Java_<class>_<method> symbols. self NULL = static. Returns 0 when
 * a native was called, -1 when none exists (logged once). An object result
 * is retained for the caller (apak_jniRelease it). */
int apak_jniCallNative(void *env, ApakJObject *self, const char *className, const char *name, const char *sig,
                       const ApakJValue *args, ApakJValue *ret);
int apak_jniHasNative(const char *className, const char *name, const char *sig);
/* The descriptor a native was registered with ("" when unknown). */
const char *apak_jniNativeSig(const char *className, const char *name);

/* Run fn(arg) on the main loop (Android's Handler.post). */
void apak_jniPost(void (*fn)(void *arg), void *arg);
/* Main-thread hooks run on every apak_jniPump tick (at most 8; duplicates are
 * ignored). Used for things the framework would report on its own loop, such
 * as a movie reaching its end while the app waits for onCompletion. */
void apak_jniAddPumpHook(void (*fn)(void));

/* ── the bytecode VM's side (dexvm.c) ────────────────────────────────── */
/* Declare a class the APK's DEX defines as a real class: existing phantom
 * entries are upgraded in place, so objects made before a late bind still
 * see the members. Returns the class object (a jclass) or NULL. */
void *apak_jniVmDeclareClass(const char *name, const char *superName);
int apak_jniVmClassIsBoot(void *clsObj);
/* PopLocalFrame that hands the frame's references to the enclosing frame
 * instead of releasing them: the DEX interpreter keeps raw object pointers in
 * its registers, so a value it holds must outlive the call that created it. */
void *apak_jniPopFrameKeep(void *env, void *result);
/* Add (or upgrade) one method. impl is the interpreter trampoline for a
 * method with bytecode; NULL for a native or abstract method, whose call is
 * resolved against RegisterNatives/exports and logged when absent. */
int apak_jniVmDeclareMethod(void *clsObj, const char *name, const char *sig, int isStatic, int accessFlags,
                            ApakJImpl impl, void *vmData);
int apak_jniVmDeclareField(void *clsObj, const char *name, const char *sig, int isStatic, int accessFlags);
/* Attach the interfaces a class declares, for a caller that has its own class
 * model (the DEX bind reads them from each class_def; a test or a library
 * class states them here). instanceof/check-cast follow them. Returns how many
 * were added, or -1 when the class object is not one. */
int apak_jniDeclareIfaces(void *clsObj, const char *const *names, int n);
/* The real signature of the named method (by name and parameter list) on a
 * class or one it inherits: reflection's Method carries the method's own return
 * type, which invoke() needs. 1 when found. */
int apak_jniMethodSig(ApakJObject *classObj, const char *name, const char *params, char *out, size_t cap);
/* The cookie apak_jniVmDeclareMethod stored for a method (the interpreter's
 * own descriptor), read back inside the trampoline. */
void *apak_jniVmData(const ApakJMethod *method);
const char *apak_jniVmMethodName(const ApakJMethod *method);
const char *apak_jniVmMethodSig(const ApakJMethod *method);
char apak_jniVmMethodRet(const ApakJMethod *method);
int apak_jniVmMethodNargs(const ApakJMethod *method);
char apak_jniVmMethodArg(const ApakJMethod *method, int index);
/* Call a static method by name; args are already in JNI order. */
int apak_jniVmCallStatic(void *env, void *clsObj, const char *name, const char *sig, const ApakJValue *args,
                         ApakJValue *ret);
/* Activity.finish() was called: a Java-only activity has no native loop to
 * stop, so its runner checks this the way a native one checks exitCode. */
int apak_jniFinished(void);
/* The screen's teardown has started: Activity.isDestroyed() answers true from
 * this point on (Android sets the flag before onDestroy runs). */
void apak_jniMarkDestroyed(void);
int apak_jniDestroyed(void);

/* One [androidrt][jni] line per key for the whole run. */
void apak_jniLogOnce(const char *key, const char *fmt, ...) __attribute__((format(printf, 2, 3)));

#endif /* ANDROIDRT_JNI_H */
