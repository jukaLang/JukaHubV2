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
#if !defined(_WIN32)
#include <unistd.h> /* dup/dup2: the log is fd 2 on this host */
#else
static int setenv(const char *name, const char *value, int overwrite) {
    (void)overwrite;
    return _putenv_s(name, value);
}
#endif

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

static const char *read_str_of(const char *cls, const char *name) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0 || !v.l) return NULL;
    return apak_jniStringUtf((ApakJObject *)v.l);
}

static void expect_long_of(const char *cls, const char *name, int64_t want);

static void expect_str(const char *name, const char *want) {
    const char *got = read_str_of("test/HelloActivity", name);
    char buf[320];
    if (!got) {
        snprintf(buf, sizeof buf, "field test/HelloActivity.%s is missing", name);
        check(0, name, buf);
        return;
    }
    snprintf(buf, sizeof buf, "want \"%s\", got \"%s\"", want, got);
    check(strcmp(got, want) == 0, name, strcmp(got, want) == 0 ? NULL : buf);
}

static void expect_clock(const char *name) {
    ApakJValue v;
    char buf[160];
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet("test/HelloActivity", name, &v) != 0) {
        snprintf(buf, sizeof buf, "field test/HelloActivity.%s is missing", name);
        check(0, name, buf);
        return;
    }
    snprintf(buf, sizeof buf, "got %lld, want a positive instant", (long long)v.j);
    check(v.j > 0, name, v.j > 0 ? NULL : buf);
}

static void expect_long_of(const char *cls, const char *name, int64_t want) {
    ApakJValue v;
    char buf[160];
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0) {
        snprintf(buf, sizeof buf, "field %s.%s is missing", cls, name);
        check(0, name, buf);
        return;
    }
    snprintf(buf, sizeof buf, "want %lld, got %lld", (long long)want, (long long)v.j);
    check(v.j == want, name, v.j == want ? NULL : buf);
}

static void expect_dbl_of(const char *cls, const char *name, double want) {
    ApakJValue v;
    char buf[160];
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0) {
        snprintf(buf, sizeof buf, "field %s.%s is missing", cls, name);
        check(0, name, buf);
        return;
    }
    snprintf(buf, sizeof buf, "want %g, got %g", want, v.d);
    check(v.d == want, name, v.d == want ? NULL : buf);
}

static void expect_float_of(const char *cls, const char *name, float want) {
    ApakJValue v;
    char buf[160];
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0) {
        snprintf(buf, sizeof buf, "field %s.%s is missing", cls, name);
        check(0, name, buf);
        return;
    }
    snprintf(buf, sizeof buf, "want %g, got %g", (double)want, (double)v.f);
    check(v.f == want, name, v.f == want ? NULL : buf);
}

/* A signed zero compares equal to the other zero, so Java's negative zero is
 * observable only through the bits an app would look at too. */
static void expect_bits_of(const char *cls, const char *name, uint64_t bits) {
    ApakJValue v;
    uint64_t got;
    char buf[160];
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0) {
        snprintf(buf, sizeof buf, "field %s.%s is missing", cls, name);
        check(0, name, buf);
        return;
    }
    memcpy(&got, &v.d, sizeof got);
    snprintf(buf, sizeof buf, "want bits %llx, got %llx",
             (unsigned long long)bits, (unsigned long long)got);
    check(got == bits, name, got == bits ? NULL : buf);
}

static void expect_int_of(const char *cls, const char *name, int32_t want) {
    ApakJValue v;
    char buf[128];
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0) {
        snprintf(buf, sizeof buf, "field %s.%s is missing", cls, name);
        check(0, name, buf);
        return;
    }
    snprintf(buf, sizeof buf, "want %d, got %d", (int)want, (int)v.i);
    check(v.i == want, name, v.i == want ? NULL : buf);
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
    const char *rec;
    const char *plain;
    int32_t seed = -1;

    /* The runner's own log lines go to stderr while this fixture's checks go
     * to stdout. Redirected to one file, block-buffered stdout could be
     * flushed in the middle of a check line, so a reader greps a truncated
     * "PASS: " (the check is there, the line is cut). Line buffering makes
     * every check one write, and stderr can then only land between lines. */
    setvbuf(stdout, NULL, _IOLBF, 0);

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
    setenv("ANDROIDRT_SMOKE_ENV", "smoke", 1); /* System.getenv() reads this */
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
    /* The screen's class is the APK's own and has no entry in the JNI table: it
     * has to be resolved through the DEX index and start from there, which is
     * how a startActivity() to a second screen works. */
    check(apak_jniSetActivityClass("test/HelloActivity") == 0,
          "a screen class absent from the JNI table resolves through the DEX index", NULL);
#if !defined(_WIN32)
    /* System.out and System.err go through the log, which is fd 2 on this
     * host: capture it around the launch so the fixture's own prints are
     * checked instead of assumed. */
    {
        int saved = dup(2);
        FILE *sink = fopen("system-out.log", "w");
        if (sink) dup2(fileno(sink), 2);
        check(apak_dexvmStartActivityClass("test/HelloActivity") == 0,
              "and the screen it names starts", NULL);
        fflush(stderr);
        if (sink) {
            dup2(saved, 2);
            fclose(sink);
        }
        if (saved >= 0) close(saved);
    }
#else
    check(apak_dexvmStartActivityClass("test/HelloActivity") == 0, "and the screen it names starts", NULL);
#endif

    expect_int("counter", 20);   /* counted loop + sput */
    expect_int("twice", 40);     /* sget, mul-int/2addr */
    expect_int("sum", 65);       /* new-array, aput/aget, array-length */
    expect_int("helper", 7);     /* new-instance, direct ctor, virtual call */
    expect_int("helper2", 8);    /* the override found through the base ref */
    expect_int("signByte", -1);   /* int-to-byte sign-extends 255 */
    expect_int("convNegLow", -5);  /* int-to-long: low half of -5 */
    expect_int("convNegHigh", -1); /* int-to-long: high half sign-extends */
    expect_int("convPos", 1000);   /* long-to-int reads the low half back */
    expect_long_of("test/HelloActivity", "overlapWide", -2147483647LL); /* move-wide v2,v1 keeps both halves */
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
    expect_int("range", 123);      /* invoke-static/range: v2..v4 reach the callee as v0..v2 */
    expect_int("listSize", 1);     /* ArrayList.size() is the real element count */
    expect_int("listFirst", 1001); /* ArrayList.get(0) is the element add() stored */
    expect_int("listMiss", 1);     /* get() past the end is a catchable Java exception */
    expect_int("lit8Add", 8);      /* add-int/lit8 reads unit1's high byte as the literal */
    expect_int("lit8Sub", 7);      /* and its low byte as the source register (9 + -2) */
    expect_int("iface", 1);        /* a class_def interface list satisfies a check-cast */
    expect_int("notIface", 0);    /* and a class that does not implement it is not one */
        expect_int("switchHit", 20);  /* packed-switch payload unit count and offsets */

    /* java.lang.System: the clock, arraycopy in both array kinds, getenv. */
    expect_clock("sysMillis");
    expect_clock("sysNanos");
    expect_int("sysCopy", 66);    /* int[]: dst[0] stayed 0, 11+22+33 arrived */
    expect_str("sysCopyText", "y"); /* String[]: dst[1] is the source's second */
    expect_str("sysEnv", "smoke");   /* getenv(name) reads the environment */
    expect_int("sysEnvAll", 1);      /* getenv() is a Map holding that name */
    expect_int("sysBad", 1);        /* an arraycopy type mismatch is caught */
    expect_int("sysBadOk", 0);      /* ... and the instruction after it never ran */

    /* StringBuilder/StringBuffer: chaining, insert/deleteCharAt/substring. */
    expect_str("sbFmt", "v=42true2.0");
    expect_str("sbIns", "Hell!o");
    expect_int("sbInsIdx", 4);
    expect_str("sbSub", "ll!");
    expect_str("sbBuf", "7fub");

    /* String.format: the conversions and flags it supports, and a refusal. */
    expect_str("fmt1", "s-42-true-A");
    expect_str("fmt2", "00042|ab  |ff|2.50|1,234,567|%");
    expect_str("fmt3", "7!");
    expect_int("fmtBlocked", 1);    /* %e is refused, not printed */
    expect_int("fmtOk", 0);

    /* ArrayList: a slot insert, and iterator remove keeping the rest. */
    expect_str("listStr", "[a, b, c]");
    expect_int("listIdx", 1);
    expect_int("listIterSize", 2);
    expect_int("listIterGone", 0);
    expect_str("listAfter", "[a, c]");

    /* The Collection methods an app calls on its own list and set: a copy
     * constructor, addAll appending in order, lastIndexOf, toArray's length
     * and retainAll keeping only what the other collection holds. */
    expect_int("listAllSize", 4);
    expect_int("listLast", 2);
    expect_int("listArrLen", 4);
    expect_int("listRetainSize", 2);
    /* HashSet answers the same methods and still de-duplicates. */
    expect_int("setAllSize", 1);
    expect_int("setAllHas", 1);
    expect_int("setArrLen", 1);
    /* HashMap: a default for a missing key, the old value kept by putIfAbsent,
     * and putAll copying every entry of the source map. */
    expect_str("mapDefault", "dflt");
    expect_str("mapAbsent", "{k=3}");
    expect_int("mapPutAll", 2);

    /* HashMap: Java's text shapes, and iterator remove. */
    expect_str("mapStr", "{k1=1}");
    expect_str("mapKeyList", "[k1]");
    expect_str("mapValues", "[1]");
    expect_str("mapEntryList", "[k1=1]");
    expect_int("mapIterSize", 0);
    expect_int("mapIterGone", 0);

    /* Boxed equality/hashing/text agree with Java. */
    expect_int("boxEq", 1);
    expect_int("boxHash", 1000);
    expect_int("boxEqCross", 0);   /* an Integer never equals a Long */
    expect_str("dblText", "3.0");
    expect_str("fltText", "1.5");

    /* invoke-custom: test.Concat's call sites are D8's shapes — a recipe, a
     * plain makeConcat, and a lambda metafactory this runtime refuses. The
     * two concat strings must equal what StringConcatFactory builds, and the
     * refusal must be a Java exception its handler caught (contained), not a
     * process abort. */
    rec = read_str_of("test/Concat", "recipe");
    check(rec && strcmp(rec, "s=hi n=7") == 0, "invoke-custom recipe: an argument and a constant",
          rec ? rec : "the field is null");
    plain = read_str_of("test/Concat", "plain");
    check(plain && strcmp(plain, "xy") == 0, "invoke-custom makeConcat: every argument in order",
          plain ? plain : "the field is null");
    expect_int_of("test/Concat", "lambdaBlocked", 1); /* the app caught it */
    expect_int_of("test/Concat", "lambdaOk", 0);      /* the next instruction never ran */

    /* LambdaMetafactory: test.Lambdas builds each function object for real
     * from its call site and invokes it, so these are computed by the
     * lambdas' own bytecode — a static target, a captured argument, a
     * captured receiver method (called through the interface) and an unbound
     * method reference whose int return is boxed for the SAM. The
     * altMetafactory shape stays a refusal the app's handler catches. */
    expect_int_of("test/HelloActivity", "lambdaTicked", 1);
    expect_int_of("test/HelloActivity", "lambdaApplied", 8);
    expect_int_of("test/HelloActivity", "lambdaAgain", 10);
    expect_int_of("test/HelloActivity", "lambdaUsed", 4);
    expect_int_of("test/HelloActivity", "lambdaHits", 1);
    expect_int_of("test/HelloActivity", "lambdaLen", 5);
    expect_int_of("test/HelloActivity", "lambdaOk", 0);
    expect_int_of("test/HelloActivity", "lambdaBlocked", 1);

    /* StringBuilder and ArrayList are real framework classes: Kotlin's string
     * templates and a startup's list construction run instead of answering
     * null and failing the next call. */
    rec = read_str_of("test/HelloActivity", "sbText");
    check(rec && strcmp(rec, "abA7") == 0, "StringBuilder append: a string, a char and an int",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "sbLen", 4);
    rec = read_str_of("test/HelloActivity", "sbReversed");
    check(rec && strcmp(rec, "7Aba") == 0, "StringBuilder reverse", rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "listTextSize", 2);
    rec = read_str_of("test/HelloActivity", "listGet");
    check(rec && strcmp(rec, "yo") == 0, "ArrayList.get returns the stored element",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "listHas", 1);
    expect_int_of("test/HelloActivity", "listRemoved", 1);
    expect_int_of("test/HelloActivity", "listAfterRemove", 1);
    expect_int_of("test/HelloActivity", "listIterHas", 1);
    rec = read_str_of("test/HelloActivity", "listIterNext");
    check(rec && strcmp(rec, "yo") == 0, "ArrayList iterator yields the element",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "listIterDone", 0);

    /* HashMap is a real framework class: a map a startup builds in onCreate
     * answers the previous value from put, its stored values from get, and
     * iterates exactly the keys and entries that are in it. */
    rec = read_str_of("test/HelloActivity", "mapFirst");
    check(rec == NULL, "HashMap.put on a new key answers null", rec ? rec : NULL);
    rec = read_str_of("test/HelloActivity", "mapOld");
    check(rec && strcmp(rec, "1") == 0, "HashMap.put on a stored key answers the old value",
          rec ? rec : "the field is null");
    rec = read_str_of("test/HelloActivity", "mapOver");
    check(rec && strcmp(rec, "uno") == 0, "HashMap.put replaces the stored value",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "mapOverSize", 1);
    rec = read_str_of("test/HelloActivity", "mapNullGet");
    check(rec && strcmp(rec, "n") == 0, "HashMap.get(null) finds the null key",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "mapHasValue", 1);
    rec = read_str_of("test/HelloActivity", "mapRemoved");
    check(rec && strcmp(rec, "uno") == 0, "HashMap.remove answers the removed value",
          rec ? rec : "the field is null");
    rec = read_str_of("test/HelloActivity", "mapGone");
    check(rec == NULL, "a removed key's get answers null", rec ? rec : NULL);
    expect_int_of("test/HelloActivity", "mapGoneHas", 0);
    rec = read_str_of("test/HelloActivity", "mapBoxed");
    check(rec && strcmp(rec, "seven") == 0, "a boxed key is found by value",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "mapBoxHas", 1);
    rec = read_str_of("test/HelloActivity", "mapLong");
    check(rec == NULL, "an equal Long is a different key than the Integer", rec ? rec : NULL);
    expect_int_of("test/HelloActivity", "mapLongHas", 0);
    rec = read_str_of("test/HelloActivity", "mapSameString");
    check(rec && strcmp(rec, "v") == 0, "an equal String instance finds the entry",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "mapSameHas", 1);
    rec = read_str_of("test/HelloActivity", "mapResized");
    check(rec && strcmp(rec, "v13") == 0, "a key past the 16-entry resize is reachable",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "mapSize", 22);
    expect_int_of("test/HelloActivity", "mapKeys", 22);
    expect_int_of("test/HelloActivity", "mapEntries", 22);
    expect_int_of("test/HelloActivity", "mapEntryLen", 52);
    expect_int_of("test/HelloActivity", "mapCleared", 0);
    expect_int_of("test/HelloActivity", "mapClearEmpty", 1);

    /* String's text helpers and the boxed parse/format helpers: a startup
     * splits, replaces and compares text, and parses numbers back out. */
    expect_int_of("test/HelloActivity", "splitCount", 2);
    rec = read_str_of("test/HelloActivity", "splitFirst");
    check(rec && strcmp(rec, "a") == 0, "split's first piece is the text before the separator",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "splitLead", 3); /* the leading empty piece is kept */
    expect_int_of("test/HelloActivity", "splitLimit", 4); /* a negative limit keeps trailing empties */
    expect_int_of("test/HelloActivity", "splitBlocked", 0); /* a regex separator is not a refusal */
    expect_int_of("test/HelloActivity", "splitOk", 1);      /* so the instruction after it ran */
    expect_int_of("test/HelloActivity", "splitRegexCount", 2); /* "a1b".split("\\d") is two pieces */
    rec = read_str_of("test/HelloActivity", "splitRegexSecond");
    check(rec && strcmp(rec, "b") == 0, "a regex split keeps the text after the match",
          rec ? rec : "the field is null");
    /* java.util.regex through the interpreter: the pattern the real title
     * stopped on, compiled and run instead of handed to POSIX regcomp. */
    expect_int_of("test/HelloActivity", "regexFound", 1);
    expect_int_of("test/HelloActivity", "regexStart", 4);
    rec = read_str_of("test/HelloActivity", "regexGroup");
    check(rec && strcmp(rec, "v12") == 0, "Pattern v[0-9]+ finds and groups v12",
          rec ? rec : "the field is null");
    rec = read_str_of("test/HelloActivity", "replacedChar");
    check(rec && strcmp(rec, "HeLLo") == 0, "String.replace(char, char) replaces every match",
          rec ? rec : "the field is null");
    rec = read_str_of("test/HelloActivity", "replacedSeq");
    check(rec && strcmp(rec, "HeLLo") == 0,
          "String.replace(CharSequence, CharSequence) replaces every match",
          rec ? rec : "the field is null");
    rec = read_str_of("test/HelloActivity", "concatText");
    check(rec && strcmp(rec, "abcd") == 0, "String.concat appends the other text",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "cmpText", -1);
    expect_int_of("test/HelloActivity", "lastText", 3);
    expect_int_of("test/HelloActivity", "indexText", 3);
    expect_int_of("test/HelloActivity", "charsLen", 3);
    expect_int_of("test/HelloActivity", "charsMid", 98); /* 'b' */
    rec = read_str_of("test/HelloActivity", "charText");
    check(rec && strcmp(rec, "Z") == 0, "String.valueOf(char) makes a one-character String",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "intFromText", 42);
    expect_int_of("test/HelloActivity", "longFromText", -7);
    rec = read_str_of("test/HelloActivity", "hexText");
    check(rec && strcmp(rec, "ff") == 0, "Integer.toHexString is lowercase hex",
          rec ? rec : "the field is null");
    rec = read_str_of("test/HelloActivity", "longText");
    check(rec && strcmp(rec, "9") == 0, "Long.toString(long) is decimal text",
          rec ? rec : "the field is null");
    rec = read_str_of("test/HelloActivity", "boolText");
    check(rec && strcmp(rec, "true") == 0, "Boolean.toString(boolean) is Java's text",
          rec ? rec : "the field is null");

    /* java.lang.Math: the app's arithmetic through the framework, including
     * the edge cases Java pins down (abs overflow, round ties, signed zero). */
    expect_int_of("test/HelloActivity", "mathAbs", 5);
    expect_int_of("test/HelloActivity", "mathAbsMin", (int32_t)0x80000000);
    expect_int_of("test/HelloActivity", "mathMax", 7);
    expect_int_of("test/HelloActivity", "mathMin", 3);
    expect_int_of("test/HelloActivity", "mathFloorDiv", -4);
    expect_int_of("test/HelloActivity", "mathFloorMod", 1);
    expect_long_of("test/HelloActivity", "mathAbsLong", 5);
    expect_long_of("test/HelloActivity", "mathMaxLong", 7);
    expect_dbl_of("test/HelloActivity", "mathAbsD", 2.5);
    expect_dbl_of("test/HelloActivity", "mathFloor", -1.0);
    expect_bits_of("test/HelloActivity", "mathCeil", 0x8000000000000000ull);
    expect_bits_of("test/HelloActivity", "mathMaxZero", 0x0);
    expect_bits_of("test/HelloActivity", "mathMinZero", 0x8000000000000000ull);
    expect_dbl_of("test/HelloActivity", "mathSqrt", 3.0);
    expect_dbl_of("test/HelloActivity", "mathPow", 1024.0);
    expect_dbl_of("test/HelloActivity", "mathSin0", 0.0);
    expect_dbl_of("test/HelloActivity", "mathCos0", 1.0);
    expect_dbl_of("test/HelloActivity", "mathToDeg", 45.0);
    expect_dbl_of("test/HelloActivity", "mathToRad", 3.141592653589793);
    expect_int_of("test/HelloActivity", "mathRoundF", 3);
    expect_long_of("test/HelloActivity", "mathRoundTie", 3);
    expect_long_of("test/HelloActivity", "mathRoundNeg", -2);
    expect_long_of("test/HelloActivity", "mathPiRound", 3142);
    expect_long_of("test/HelloActivity", "mathERound", 2718);

    /* java.util.Random: Java's own 48-bit LCG, so a seeded stream is the
     * device's exact sequence; a second generator with the same seed agrees
     * and setSeed takes effect. */
    expect_int_of("test/HelloActivity", "randInt", -1170105035);
    expect_int_of("test/HelloActivity", "randBound", 63);
    expect_long_of("test/HelloActivity", "randLong", -5843495416241995736LL);
    expect_dbl_of("test/HelloActivity", "randDouble", 0.30871945533265976);
    expect_int_of("test/HelloActivity", "randFloat", 277);
    expect_int_of("test/HelloActivity", "randBool", 1);
    expect_int_of("test/HelloActivity", "randAgain", -1170105035);
    expect_int_of("test/HelloActivity", "randSeed", -1156638823);

    /* java.util.Date: a millisecond instant, setTime, and Java's toString. */
    expect_long_of("test/HelloActivity", "dateZero", 0);
    expect_long_of("test/HelloActivity", "dateSet", 5000);
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet("test/HelloActivity", "dateNow", &v) == 0) {
        char buf[128];
        snprintf(buf, sizeof buf, "got %lld", (long long)v.j);
        check(v.j > 1500000000000LL, "Date() reads the clock",
              v.j > 1500000000000LL ? NULL : buf);
    } else
        check(0, "dateNow is present", "apak_jniStaticGet failed");
    rec = read_str_of("test/HelloActivity", "dateText");
    check(rec && strlen(rec) >= 20 && strstr(rec, " 20") != NULL,
          "Date.toString has Java's shape", rec ? rec : "the field is null");

    /* Bundle and Intent extras: typed values in and back out, Java's
     * defaults, getString(name, default), and a logged, catchable refusal
     * for the Serializable that cannot be carried. */
    expect_int_of("test/HelloActivity", "bundleCount", 7);
    expect_long_of("test/HelloActivity", "bundleBig", 9);
    rec = read_str_of("test/HelloActivity", "bundleName");
    check(rec && strcmp(rec, "Juka") == 0, "Bundle.getString returns the stored text",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "bundleKey", 1);
    expect_int_of("test/HelloActivity", "bundleNoKey", 0);
    expect_int_of("test/HelloActivity", "bundleDefault", 42);
    rec = read_str_of("test/HelloActivity", "bundleStrDefault");
    check(rec && strcmp(rec, "dflt") == 0,
          "Bundle.getString(name, default) answers the default", rec ? rec : "the field is null");
    expect_long_of("test/HelloActivity", "bundleLongDefault", 9);
    expect_int_of("test/HelloActivity", "bundleBool", 1);
    expect_float_of("test/HelloActivity", "bundleFloat", 1.5f);
    expect_dbl_of("test/HelloActivity", "bundleDouble", 3.0);
    expect_int_of("test/HelloActivity", "bundleArrLen", 2);
    rec = read_str_of("test/HelloActivity", "bundleArr");
    check(rec && strcmp(rec, "q") == 0, "a String[] element comes back out of the Bundle",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "bundleSize", 7);
    rec = read_str_of("test/HelloActivity", "bundleSerializable");
    check(rec && strcmp(rec, "ok") == 0, "a String put as Serializable comes back",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "serializeBlocked", 1); /* the app caught it */
    expect_int_of("test/HelloActivity", "serializeOk", 0);      /* the next instruction never ran */
    expect_int_of("test/HelloActivity", "intentCount", 7);
    rec = read_str_of("test/HelloActivity", "intentName");
    check(rec && strcmp(rec, "Juka") == 0, "Intent.get*Extra reads the stored value",
          rec ? rec : "the field is null");
    expect_int_of("test/HelloActivity", "intentHas", 1);
    expect_int_of("test/HelloActivity", "intentNoHas", 0);
    expect_int_of("test/HelloActivity", "intentDefault", 42);
    expect_int_of("test/HelloActivity", "extrasCount", 7);
    rec = read_str_of("test/HelloActivity", "extrasName");
    check(rec && strcmp(rec, "Juka") == 0, "getExtras() hands the values to a Bundle",
          rec ? rec : "the field is null");
    /* ── the everyday startup calls, run by test/Startup.run ─────────── */
    expect_int_of("test/HelloActivity", "jParse", 42);      /* Integer.parseInt("42") */
    expect_int_of("test/HelloActivity", "jRadix", 31);      /* parseInt("1f", 16) */
    expect_str("jHex", "ff");                               /* Integer.toHexString(255) */
    expect_str("jBin", "1010");
    expect_str("jOct", "10");
    expect_long_of("test/HelloActivity", "jLong", 9000000000LL);
    expect_str("jLongHex", "ff");
    expect_str("jDblText", "2.5");                          /* parseDouble(" 2.5 ") then toString */
    expect_str("jFltText", "1.5");                          /* Float.toString(1.5f) */
    expect_int_of("test/HelloActivity", "jBoolParse", 1);
    expect_str("jTrim", "hi");
    expect_str("jUpper", "ABC");
    expect_int_of("test/HelloActivity", "jCmpIC", 0);
    expect_int_of("test/HelloActivity", "jEqIC", 1);
    expect_str("jRepeat", "ababab");
    expect_int_of("test/HelloActivity", "jIdx", 2);         /* "banana".indexOf('n') */
    expect_int_of("test/HelloActivity", "jIdxFrom", 4);
    expect_int_of("test/HelloActivity", "jLastIdx", 5);
    expect_int_of("test/HelloActivity", "jStartsAt", 1);
    expect_int_of("test/HelloActivity", "jSplitCount", 3);
    expect_str("jSplitFirst", "a");
    expect_int_of("test/HelloActivity", "jSplitLimit", 2);
    expect_int_of("test/HelloActivity", "jSortFirst", 1);   /* Arrays.sort({3,1,2}) */
    expect_int_of("test/HelloActivity", "jSortLast", 3);
    expect_int_of("test/HelloActivity", "jFill", 7);        /* Arrays.fill(b, 7) */
    expect_int_of("test/HelloActivity", "fillHit", 44);      /* fill-array-data, payload last */
    expect_str("jJoin", "[1; 2; 3]");                       /* toString.trim.toUpperCase.replace */
    expect_int_of("test/HelloActivity", "jCopyLen", 5);     /* Arrays.copyOf(a, 5) */
    expect_int_of("test/HelloActivity", "jCopyVal", 2);
    expect_str("jRangeText", "[2, 3]");                     /* Arrays.copyOfRange(a, 1, 3) */
    expect_int_of("test/HelloActivity", "jEqArrays", 1);
    expect_str("jCharArr", "[x, y]");
    expect_str("jBoolArr", "[true, false]");
    expect_str("jStrSort", "[a, b, c]");                    /* Arrays.sort(String[]) */
    expect_int_of("test/HelloActivity", "jCharDigit", 1);
    expect_int_of("test/HelloActivity", "jCharLetter", 1);
    expect_int_of("test/HelloActivity", "jCharSpace", 1);
    expect_str("jCharUpper", "Q");                          /* Character.toUpperCase('q') */
    expect_int_of("test/HelloActivity", "jCharDigitVal", 10); /* Character.digit('A', 16) */
    expect_int_of("test/HelloActivity", "jProp", 1);        /* line.separator is \n */
    expect_str("jPropFile", "/");
    expect_str("jPropOs", "Linux");
    expect_int_of("test/HelloActivity", "jSysOut", 1);
    expect_int_of("test/HelloActivity", "jSysErr", 1);
    expect_int_of("test/HelloActivity", "jObjEq", 1);
    expect_int_of("test/HelloActivity", "jObjReq", 1);
    expect_int_of("test/HelloActivity", "jObjDeep", 1);
    expect_int_of("test/HelloActivity", "jArrBs", 1);
    expect_int_of("test/HelloActivity", "jDeepEq", 1);
    expect_int_of("test/HelloActivity", "jCollSize", 1);
    expect_str("jListFirst", "first");
    expect_int_of("test/HelloActivity", "jCollMin", 1);
    expect_int_of("test/HelloActivity", "jComp", -1);
    expect_int_of("test/HelloActivity", "jVecSize", 1);
    expect_int_of("test/HelloActivity", "jStackSize", 1);
    expect_str("jStackTop", "top");
    expect_str("jPropVal", "val");
    expect_int_of("test/HelloActivity", "jTokCount", 3);
    expect_str("jTokNext", "a");
    expect_int_of("test/HelloActivity", "jRegexMatches", 1);
    expect_str("jRegexGroup", "b");
    expect_str("jRegexReplace", "X xyz");
    expect_int_of("test/HelloActivity", "jBaosSize", 2);
    expect_str("jBaosStr", "hi");
    expect_int_of("test/HelloActivity", "jBaisRead", 104);
    expect_int_of("test/HelloActivity", "jSrReady", 1);
    expect_str("jBrLine", "a");
    expect_str("jBwStr", "hi");
    expect_str("jFileRoundtrip", "pw:42");
        expect_str("jPwText", "X7\n");
    expect_int("jCalYear", 2026);
    expect_str("jTzId", "GMT");
    expect_str("jSdfText", "2026-12-03 00:00:00");
    expect_int("jDisInt", 0x12345678);
    expect_str("jDisUtf", "hi");
    expect_int("jRafInt", 0xCAFEBABE);
    expect_str("jRafUtf", "raf");
    expect_str("jBiText", "12345678901234567890");

/* The refusals are catchable with the right class, never a crash. */
    expect_int_of("test/Trap", "nfeCaught", 1);
    expect_int_of("test/Trap", "nfeOk", 0);
    expect_int_of("test/Trap", "aioCaught", 1);
    expect_int_of("test/Trap", "aioOk", 0);
    expect_int_of("test/Trap", "nulCaught", 1);
    expect_int_of("test/Trap", "nulOk", 0);

#if !defined(_WIN32)
    {
        char log[8192];
        size_t n = 0;
        FILE *f = fopen("system-out.log", "r");
        if (f) {
            n = fread(log, 1, sizeof log - 1, f);
            fclose(f);
        }
        log[n] = '\0';
        check(strstr(log, "[System.out]") && strstr(log, "startup: out"),
              "System.out.println reached the log", n ? NULL : "nothing was logged");
        check(strstr(log, "[System.out]") && strstr(log, "42") != NULL,
              "System.out.println(int) logged the value", NULL);
        check(strstr(log, "[System.err]") && strstr(log, "startup: err"),
              "System.err.println reached the log", NULL);
        remove("system-out.log");
    }
#endif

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
