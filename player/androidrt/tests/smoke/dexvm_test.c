/* dexvm_test.c — the DEX interpreter runs a Java activity's bytecode.
 *
 * The fixture (mkdex.py) is a real classes.dex whose test.HelloActivity
 * extends android.app.Activity. Its onCreate is the shape every Java app has:
 * it calls super.onCreate, runs a counted loop, doubles a static with
 * arithmetic, builds and sums an int[], constructs two classes and calls an
 * overridden method through the base class, throws a NullPointerException and
 * catches it with an all-catch handler, then calls finish(). This drives the
 * same path the runner drives (load, bind, start) and reads the fields back
 * through the Java environment, so a wrong opcode shows up as a wrong number
 * rather than as a log line.
 *
 * Every check prints PASS or FAIL; the exit status is 0 only when all pass.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "dexvm.h"
#include "jni.h"

/* The runner supplies these; nothing here needs them. */
void runner_requestExit(void) {}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}

static int read_int(const char *name, int32_t *out) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet("test/HelloActivity", name, &v) != 0) return -1;
    *out = v.i;
    return 0;
}

static int read_int_of(const char *cls, const char *name, int32_t *out) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0) return -1;
    *out = v.i;
    return 0;
}

/* An activity that throws in its constructor or its onCreate: the launch must
 * fail at once, and a constructor failure must not call onCreate. */
static int runThrowingActivity(const char *apk, const char *activity) {
    ApakJniConfig cfg;
    int32_t ran = -1;
    int expected = getenv("DEXVM_EXPECT_ONCREATE") ? atoi(getenv("DEXVM_EXPECT_ONCREATE")) : 0;
    char buf[160];

    check(apak_dexvmLoad(apk) == 1, "the failure fixture's classes.dex opens", NULL);
    memset(&cfg, 0, sizeof cfg);
    cfg.packageName = "test";
    cfg.activityClass = activity;
    cfg.versionName = "1.0";
    cfg.apkPath = apk;
    cfg.stagedRoot = ".";
    cfg.libDir = ".";
    cfg.dataRoot = ".";
    cfg.filesDir = ".";
    cfg.externalDir = ".";
    cfg.obbDir = ".";
    cfg.cacheDir = ".";
    cfg.model = "Smoke";
    cfg.board = "smoke";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
    cfg.bindApkClasses = apak_dexvmBind;
    apak_jniInit(&cfg);

    check(apak_dexvmStartActivity() != 0, "a throwing activity fails the launch", NULL);
    if (read_int_of(activity, "onCreateRan", &ran) != 0) {
        check(0, "the activity's onCreateRan field is present", NULL);
    } else {
        snprintf(buf, sizeof buf, "want %d, got %d", expected, (int)ran);
        check(ran == expected, "onCreate ran only when the constructor did", ran == expected ? NULL : buf);
    }
    apak_dexvmReport();
    apak_jniReport();
    apak_dexvmFree();
    if (failures) {
        printf("FAILED: %d DEX interpreter check(s)\n", failures);
        return 1;
    }
    printf("SUCCESS: the throwing activity failed at once\n");
    return 0;
}

static void expect_int(const char *name, int32_t want) {
    int32_t got = -1;
    char buf[128];
    if (read_int(name, &got) != 0) {
        snprintf(buf, sizeof buf, "field %s is missing", name);
        check(0, name, buf);
        return;
    }
    snprintf(buf, sizeof buf, "want %d, got %d", (int)want, (int)got);
    check(got == want, name, got == want ? NULL : buf);
}

int main(int argc, char **argv) {
    ApakJniConfig cfg;
    ApakJValue v;
    const char *msg;
    int32_t seed = -1;

    if (argc < 2) {
        fprintf(stderr, "usage: %s path/to/fixture.apk\n", argv[0]);
        return 2;
    }
    if (getenv("DEXVM_TEST_ACTIVITY") && *getenv("DEXVM_TEST_ACTIVITY"))
        return runThrowingActivity(argv[1], getenv("DEXVM_TEST_ACTIVITY"));

    check(apak_dexvmLoad(argv[1]) == 1, "the fixture's classes.dex opens", NULL);
    check(apak_dexvmClassCount() >= 3, "HelloActivity, Helper and Helper2 are bound",
          "fewer than three classes were parsed");
    check(apak_dexvmCodeCount() >= 5, "the methods with bytecode were parsed", NULL);
    check(apak_dexvmCanRun("test.HelloActivity"), "the activity is runnable", NULL);
    check(apak_dexvmHasMethod("test.Helper", "value", "(I)I"), "Helper.value(I)I resolved", NULL);

    memset(&cfg, 0, sizeof cfg);
    cfg.packageName = "test";
    cfg.activityClass = "test.HelloActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = argv[1];
    cfg.stagedRoot = ".";
    cfg.libDir = ".";
    cfg.dataRoot = ".";
    cfg.filesDir = ".";
    cfg.externalDir = ".";
    cfg.obbDir = ".";
    cfg.cacheDir = ".";
    cfg.model = "Smoke";
    cfg.board = "smoke";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
    cfg.bindApkClasses = apak_dexvmBind;
    apak_jniInit(&cfg);

    check(apak_jniEnabled(), "the Java environment started", NULL);
    apak_dexvmStartActivity();

    expect_int("counter", 20);   /* counted loop + sput */
    expect_int("twice", 40);     /* sget, mul-int/2addr */
    expect_int("sum", 65);       /* new-array, aput/aget, array-length */
    expect_int("helper", 7);     /* new-instance, direct ctor, virtual call */
    expect_int("helper2", 8);    /* the override found through the base ref */
    expect_int("signByte", -1);  /* int-to-byte sign-extends 255 */
    expect_int("longCount", 2);  /* [J from four register words is two elements */
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet("test/HelloActivity", "longSecond", &v) == 0)
        check(v.j == 9, "filled-new-array stored both long elements", NULL);
    else
        check(0, "longSecond is present", "apak_jniStaticGet failed");
    expect_int("wrong", 0);      /* the instruction after a caught 1/0 never ran */
    expect_int("caught", 1);     /* throw null, catch-all handler */
    expect_int("caughtDiv", 1);  /* 1/0 (/2addr) reached the catch-all */
    expect_int("typedCaught", 1); /* a typed NPE handler beats the catch-all */
    expect_int("badCount", 1);   /* a 35c count above 5 throws VerifyError */
    expect_int("badArray", 1);   /* a NULL allocation with no exception throws one */
    expect_int("badOpcode", 1);  /* an unsupported opcode is catchable Java */
    expect_int("clinitFirst", 1);  /* the first <clinit> failure reaches the thrower */
    expect_int("clinitSecond", 1); /* later use is NoClassDefFoundError, not a silent read */
    expect_int("arrayCast", 1);    /* String[] passes a check-cast to Object[] */
    expect_int("staticCall", 1);   /* invoke-static of a framework method has no receiver */
    expect_int("pmOk", 1);         /* getPackageManager().getPackageInfo() returns an object */
    expect_int("setSize", 1);      /* HashSet.add() and size() are real Java state */
    expect_int("setHas", 1);       /* HashSet.contains() finds the same String */
    expect_int("setDup", 0);       /* HashSet rejects a duplicate String */
    expect_int("setRemove", 1);    /* HashSet.remove() drops it */
    expect_int("setEmpty", 1);     /* and isEmpty() follows the removal */
    expect_int("setBoxed", 1);     /* boxed Integer equality, not identity */
    expect_int("setIterHas", 1);   /* iterator sees the stored element */
    expect_int("setIterDone", 0);  /* and is exhausted after next() */
    expect_int("setCleared", 0);   /* clear() empties the set */
    expect_int("setClearEmpty", 1); /* isEmpty() after clear() */
    expect_int("setExhaust", 1);   /* exhausted next() throws, catchable */
    expect_int("rangeCount", 6);   /* filled-new-array/range may exceed five words */
    expect_int("switchHit", 20);   /* packed-switch payload unit count and offsets */
    check(apak_jniFinished() == 1, "finish() reached the runner", NULL);

    /* A long argument takes two registers; wide(41) returns 42. */
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet("test/HelloActivity", "wideSum", &v) == 0)
        check(v.j == 42, "wide parameter and return (wideSum == 42)", NULL);
    else
        check(0, "wideSum is present", "apak_jniStaticGet failed");

    /* static_values: 42 was never written by code; "hi" is a string index in
     * the encoded array that had to become a real java/lang/String. */
    if (read_int("seed", &seed) == 0)
        check(seed == 42, "encoded static int applied (seed == 42)", NULL);
    else
        check(0, "seed is present", "apak_jniStaticGet failed");
    memset(&v, 0, sizeof v);
    msg = apak_jniStaticGet("test/HelloActivity", "msg", &v) == 0 && v.l
              ? apak_jniStringUtf((ApakJObject *)v.l)
              : NULL;
    check(msg && strcmp(msg, "hi") == 0, "encoded static string applied (msg == \"hi\")", msg ? msg : "null");

    apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_PAUSE);
    apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_STOP);
    apak_dexvmActivityEvent(APAK_DEX_LIFECYCLE_DESTROY);
    apak_dexvmReport();
    apak_jniReport();
    apak_dexvmFree();

    if (failures) {
        printf("FAILED: %d DEX interpreter check(s)\n", failures);
        return 1;
    }
    printf("SUCCESS: every DEX interpreter check passed\n");
    return 0;
}
