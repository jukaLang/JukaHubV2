/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* dexvm.h — the Dalvik bytecode VM behind AndroidRT's Tier 2.
 *
 * Tier 1 runs an APK's native library and plays its Java side in C. This is
 * the other half: an interpreter for the APK's own classes*.dex, so a Java
 * `Activity.onCreate` can run and an app whose startup is Java can reach its
 * own code. It is the same object model either way — an interpreted method is
 * an ordinary method of the JNI layer's class (jni.h), so Java calling a
 * framework method lands in jnibase.c's C implementation, and Java calling a
 * `native` method lands in the loaded library through RegisterNatives or its
 * exported Java_* symbol.
 *
 * What it executes: the Dalvik instruction set an app's startup code uses —
 * moves, integer/long/float/double arithmetic, branches, switches, arrays,
 * instance/static fields, virtual/direct/super/static/interface calls,
 * objects, strings, classes, exceptions with try/catch handlers, static
 * initialisers, and `invoke-custom` through java.lang.invoke.StringConcat-
 * Factory (D8 compiles every `a + b` to that call site) and java.lang.
 * invoke.LambdaMetafactory (every lambda and method reference is a call
 * site: it becomes a real function object carrying its captured values and
 * forwarding to the implementation, so a listener, a Runnable or a
 * Comparator registered at startup works). What it does not:
 * `altMetafactory`'s serializable/marker form and a constructor
 * implementation handle — they throw a catchable UnsupportedOperationException
 * from the app's own method — `invoke-polymorphic` (MethodHandle), and a DEX
 * an app loads at run time (InMemoryDexClassLoader), whose classes stay
 * phantoms. Those are reported once per method, instead of being silently
 * mis-executed.
 *
 * The framework behind it is the part still being filled in: a Java activity
 * runs its lifecycle and its own logic, but there is no View/Canvas/Resources
 * UI tier yet, so a title that expects Android to draw its window presents
 * nothing. This header is the load/bind/run contract, not a claim that every
 * Java app works.
 */
#ifndef APAK_DEXVM_H
#define APAK_DEXVM_H

#include <stddef.h>

#include "jni.h"

enum {
    APAK_DEX_LIFECYCLE_CREATE = 1,
    APAK_DEX_LIFECYCLE_START,
    APAK_DEX_LIFECYCLE_POST_CREATE,
    APAK_DEX_LIFECYCLE_RESUME,
    APAK_DEX_LIFECYCLE_FOCUS_GAINED,
    APAK_DEX_LIFECYCLE_FOCUS_LOST,
    APAK_DEX_LIFECYCLE_PAUSE,
    APAK_DEX_LIFECYCLE_STOP,
    APAK_DEX_LIFECYCLE_DESTROY
};

/* Read every classes*.dex out of the APK and build the method/field model.
 * Call before apak_jniInit; returns 1 when at least one class was read. */
int apak_dexvmLoad(const char *apkPath);

/* Declare the loaded classes, fields and methods in the JNI environment.
 * jnienv calls this through ApakJniConfig.bindApkClasses during init, before
 * it creates the activity object, so that object is the app's real class. */
void apak_dexvmBind(void);

/* 1 when a DEX is loaded and the named activity (dotted or slashed) has a
 * constructor or onCreate bytecode in it, directly or through an APK
 * superclass. 0 means the honest Tier 1 refusal is still the right answer. */
int apak_dexvmCanRun(const char *activity);

/* 1 when the class defines name+sig with bytecode. */
int apak_dexvmHasMethod(const char *className, const char *name, const char *sig);

/* Run a class's <clinit> if it has not run yet (reflection reads its fields).
 * 0 on success or when the class has no bytecode model. */
int apak_dexvmEnsureClassInit(const char *className);

/* Run the activity's <init>()V if it has one and deliver onCreate(Bundle).
 * Returns 0 when onCreate was invoked (or found in a superclass), -1 when the
 * activity class is not there. A Java exception left pending is reported and
 * cleared here, because this is an entry point: the runner has no caller to
 * hand it to. */
int apak_dexvmStartActivity(void);
/* Start another screen of the app by class name (an explicit Intent's
 * component): that class becomes the activity this run drives. 0 on success. */
int apak_dexvmStartActivityClass(const char *clsName);
/* Run a class's own constructor on an object the runtime created (a decor view):
 * Android's field initialisers live there. 0 on success. */
int apak_dexvmRunCtor(void *jobj, const char *clsName);
int apak_dexvmRunCtorAttrs(void *jobj, const char *clsName, void *attrSet);
/* Run one named constructor (descriptor `sig`) with reflection's arguments:
 * Constructor.newInstance(Object[]) lands here when the Constructor names a
 * signature the class really declares. 0 on success. */
int apak_dexvmRunCtorSig(void *jobj, const char *clsName, const char *sig, const ApakJValue *args,
                         int nargs);

/* Deliver one further lifecycle callback (APAK_DEX_LIFECYCLE_*). Absent
 * methods are not a failure: an app that does not override onPause simply has
 * nothing to do. */
void apak_dexvmActivityEvent(int event);

/* The run's counters, one line to stderr (called at exit). */
void apak_dexvmReport(void);
void apak_dexvmTraceDump(void);
/* Name of the interpreted method currently on top of the VM stack, or "?" when
 * none. Written into buf; buf is always NUL-terminated when cap > 0. */
void apak_dexvmCurrentMethod(char *buf, size_t cap);
void apak_dexvmDumpStack(void);

/* Classes read and methods with bytecode, for the runner's summary line. */
size_t apak_dexvmClassCount(void);
size_t apak_dexvmCodeCount(void);

void apak_dexvmFree(void);

#endif /* APAK_DEXVM_H */
