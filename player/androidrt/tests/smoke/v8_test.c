/* v8_test.c — the V8/J2V8 bridge on the host.
 *
 * SmartTube (and other apps that bundle the J2V8 classes) creates a V8
 * runtime and evaluates the JavaScript that YouTube serves to solve the
 * player challenge. proc_v8.c runs a Node helper process and speaks a small
 * JSON-line protocol with it; this test drives that bridge through the same
 * JNI entry points the app calls, with no runner, device or GPU involved.
 *
 * Every check prints PASS or FAIL, and the exit status is 0 only when all of
 * them passed.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "jni.h"
#include "actbridge.h"
/* The runner supplies these; nothing here needs them. */
void runner_requestExit(ActivityRunner *runner, int code) { (void)runner; (void)code; }
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

/* JNINativeInterface slots (JNI 1.6 order) */
enum { S_ExceptionOccurred = 15, S_ExceptionClear = 17 };
typedef void *(*FnExceptionOccurred)(void *env);
typedef void (*FnExceptionClear)(void *env);
#define FN(slot, type) ((type)(*(void *const *const *)g_env)[slot])

static void *g_env;
static int failures;

static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}

/* Call a method on an object through the runtime's JNI helper. */
static int call(ApakJObject *self, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

/* Call a static method by class name, the way an app does. */
static int staticCall(const char *cls, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    void *c = apak_jniFindClass(cls);
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (!c) return -1;
    if (apak_jniVmCallStatic(g_env, c, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

/* run evaluates a script and returns its String result, or NULL on error.
 * The returned pointer is the runtime's string payload (valid until the next
 * call), so callers copy it before the next evaluation. */
static const char *run(ApakJObject *rt, const char *code) {
    ApakJValue a, r;
    memset(&a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a.l = (void *)apak_jniNewString(code);
    if (apak_jniCallMethod(g_env, rt, "executeStringScript",
                           "(Ljava/lang/String;)Ljava/lang/String;", &a, &r) != 0)
        return NULL;
    return r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
}

static int expectRun(ApakJObject *rt, const char *code, const char *want, const char *what) {
    char got[256];
    const char *s = run(rt, code);
    if (!s) {
        check(0, what, "no result");
        return 0;
    }
    snprintf(got, sizeof got, "%s", s);
    check(strcmp(got, want) == 0, what, got);
    return 1;
}

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    ApakJObject *rt, *rt2;
    ApakJValue a, r;
    (void)argc;
    (void)argv;

    setvbuf(stdout, NULL, _IONBF, 0);

    cfg.packageName = "com.example.utility";
    cfg.activityClass = "com.example.utility.MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = "game.apk";
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 200.0f;
    cfg.sdkVersion = 28;
    cfg.dataRoot = "v8-data";
    cfg.filesDir = "v8-data/files";
    cfg.externalDir = "v8-data/external";
    cfg.obbDir = "v8-data/obb";
    cfg.cacheDir = "v8-data/cache";

    apak_jniInit(&cfg);
    g_env = apak_jniMainEnv();
    check(g_env != NULL, "the JNI environment starts", NULL);
    if (!g_env) return 1;

    check(apak_jniFindClass("com/eclipsesource/v8/V8") != NULL,
          "com.eclipsesource.v8.V8 resolves", NULL);
    check(apak_jniFindClass("com/eclipsesource/v8/V8ScriptExecutionException") != NULL,
          "V8ScriptExecutionException resolves", NULL);

    memset(&a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    if (staticCall("com/eclipsesource/v8/V8", "createV8Runtime",
                   "()Lcom/eclipsesource/v8/V8;", &a, &r) != 0 || !r.l) {
        check(0, "V8.createV8Runtime answers a runtime", "createV8Runtime failed");
        printf("FAILED: %d V8 check(s) failed\n", failures);
        return 1;
    }
    rt = (ApakJObject *)r.l;
    check(rt != NULL, "V8.createV8Runtime answers a runtime", NULL);

    expectRun(rt, "1 + 2", "3", "executeStringScript evaluates 1 + 2");
    expectRun(rt, "'a' + 'b'", "ab", "executeStringScript concatenates strings");
    expectRun(rt, "JSON.stringify([1, 'x', true])", "[1,\"x\",true]",
              "executeStringScript reaches the host JSON object");
    expectRun(rt, "'h\\u00e9llo \\u2713'", "h\xc3\xa9llo \xe2\x9c\x93",
              "executeStringScript keeps UTF-8 text");

    memset(&a, 0, sizeof a);
    a.l = (void *)apak_jniNewString("var base = 40; function plus2(x) { return x + 2; }");
    check(call(rt, "executeVoidScript", "(Ljava/lang/String;)V", &a, NULL) == 0,
          "executeVoidScript defines variables and functions", NULL);
    expectRun(rt, "plus2(base)", "42", "a later script sees the earlier definitions");

    memset(&a, 0, sizeof a);
    a.l = (void *)apak_jniNewString("var ticked = 0; setTimeout(function() { ticked = 5; }, 0)");
    check(call(rt, "executeVoidScript", "(Ljava/lang/String;)V", &a, NULL) == 0,
          "executeVoidScript accepts a timeout callback", NULL);
    expectRun(rt, "String(ticked)", "5", "a zero-delay timeout runs before the script returns");

    /* A script that throws must raise a Java exception, not kill the helper. */
    memset(&a, 0, sizeof a);
    a.l = (void *)apak_jniNewString("throw new Error('boom')");
    {
        call(rt, "executeStringScript", "(Ljava/lang/String;)Ljava/lang/String;", &a, &r);
        int pending = apak_jniExceptionPending(g_env);
        check(pending, "a throwing script raises V8ScriptExecutionException",
              "no exception pending");
        if (pending) {
            ApakJObject *ex = (ApakJObject *)FN(S_ExceptionOccurred, FnExceptionOccurred)(g_env);
            const char *cn = ex ? apak_jniObjectClassName(ex) : NULL;
            ApakJValue msg;
            memset(&msg, 0, sizeof msg);
            check(cn && strcmp(cn, "com/eclipsesource/v8/V8ScriptExecutionException") == 0,
                  "the pending exception is a V8ScriptExecutionException", cn ? cn : "<null>");
            if (ex && call(ex, "getMessage", "()Ljava/lang/String;", NULL, &msg) == 0 && msg.l) {
                const char *m = apak_jniStringUtf((ApakJObject *)msg.l);
                check(m && strstr(m, "Error: boom") != NULL,
                      "the exception message carries the JavaScript error", m ? m : "<null>");
            } else {
                check(0, "the exception message carries the JavaScript error", "getMessage failed");
            }
            FN(S_ExceptionClear, FnExceptionClear)(g_env);
        }
    }
    expectRun(rt, "6 * 7", "42", "the runtime still evaluates after a script error");

    /* Releasing one runtime must not break the next one. */
    memset(&a, 0, sizeof a);
    check(call(rt, "release", "()V", &a, NULL) == 0, "V8.release returns", NULL);
    memset(&a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    if (staticCall("com/eclipsesource/v8/V8", "createV8Runtime",
                   "()Lcom/eclipsesource/v8/V8;", &a, &r) != 0 || !r.l) {
        check(0, "a second V8 runtime starts after release", "createV8Runtime failed");
    } else {
        rt2 = (ApakJObject *)r.l;
        expectRun(rt2, "2 + 3", "5", "a second V8 runtime starts after release");
        memset(&a, 0, sizeof a);
        call(rt2, "release", "()V", &a, NULL);
    }

    if (failures == 0) {
        printf("SUCCESS: every V8 check passed\n");
        return 0;
    }
    printf("FAILED: %d V8 check(s) failed\n", failures);
    return 1;
}
