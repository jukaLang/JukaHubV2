/* json_test.c — org.json (JSONObject / JSONArray) on the host.
 *
 * An Android app decodes a server's reply, a saved file or a settings blob
 * with org.json. The class table declared both classes as phantoms, so every
 * getString() answered null and a reply looked empty; these are real. This
 * test drives them through the same apak_jniCallMethod() the interpreter
 * uses, with no runner, device or GPU: parsing (objects, arrays, strings and
 * their escapes, integral/float numbers, true/false/null), the typed getters
 * and their JSONException when a key is missing or a value has the wrong
 * type, the opt* getters' defaults, put/remove, the keys() iterator and
 * names(), and toString()/toString(n) writing the object back out.
 *
 * Every check prints PASS or FAIL and the exit status is 0 only when all of
 * them passed; a thrown JSONException is reported once through the JNI
 * exception report (which also clears it), which is what the smoke script
 * reads to pin the message.
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "jni.h"

/* The runner supplies these; nothing here needs them. */
void runner_requestExit(void) {}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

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

static int call(ApakJObject *self, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}
static ApakJObject *str(const char *s) { return s ? apak_jniNewString(s) : NULL; }
static int eq(ApakJObject *o, const char *want) {
    const char *s = apak_jniStringUtf(o);
    return s && strcmp(s, want) == 0;
}
/* The result of a method that takes one String. */
static ApakJValue callName(ApakJObject *self, const char *name, const char *sig, const char *arg) {
    ApakJValue a[2], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = str(arg);
    call(self, name, sig, a, &r);
    return r;
}
/* optString(name, fallback): the fallback is the second String argument. */
static ApakJObject *optString(ApakJObject *o, const char *name, const char *fallback) {
    ApakJValue a[2], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = str(name);
    a[1].l = str(fallback);
    call(o, "optString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", a, &r);
    return (ApakJObject *)r.l;
}
static ApakJObject *newJson(const char *cls, const char *text) {
    ApakJObject *o = apak_jniNewInstance(cls);
    ApakJValue a[2], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = str(text);
    if (o) call(o, "<init>", "(Ljava/lang/String;)V", a, &r);
    return o;
}
static ApakJObject *newJsonObject(const char *text) { return newJson("org/json/JSONObject", text); }
static ApakJObject *newJsonArray(const char *text) { return newJson("org/json/JSONArray", text); }
static int pending(void) { return apak_jniExceptionPending(g_env); }
/* Report (and clear) a pending exception, so the next call is not poisoned. */
static void clear(void) { apak_jniExceptionReport(g_env, "json"); }
/* A mistyped or missing read is an exception, not a value: check the class
 * the message names through the report line the smoke script greps. */
static int threw(const char *what) {
    int p = pending();
    check(p, what, NULL);
    clear();
    return p;
}
static ApakJObject *getObject(ApakJObject *o, const char *name) {
    return (ApakJObject *)callName(o, "getJSONObject", "(Ljava/lang/String;)Lorg/json/JSONObject;", name).l;
}
static ApakJObject *getArray(ApakJObject *o, const char *name) {
    return (ApakJObject *)callName(o, "getJSONArray", "(Ljava/lang/String;)Lorg/json/JSONArray;", name).l;
}
static ApakJObject *putInt(ApakJObject *o, const char *name, int32_t v) {
    ApakJValue a[2], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = str(name);
    a[1].i = v;
    call(o, "put", "(Ljava/lang/String;I)Lorg/json/JSONObject;", a, &r);
    return (ApakJObject *)r.l;
}
static ApakJObject *putString(ApakJObject *o, const char *name, const char *v) {
    ApakJValue a[2], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = str(name);
    a[1].l = v ? str(v) : NULL;
    call(o, "put", "(Ljava/lang/String;Ljava/lang/Object;)Lorg/json/JSONObject;", a, &r);
    return (ApakJObject *)r.l;
}
static ApakJObject *putDouble(ApakJObject *o, const char *name, double v) {
    ApakJValue a[2], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = str(name);
    a[1].d = v;
    call(o, "put", "(Ljava/lang/String;D)Lorg/json/JSONObject;", a, &r);
    return (ApakJObject *)r.l;
}
static ApakJObject *putBool(ApakJObject *o, const char *name, int v) {
    ApakJValue a[2], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = str(name);
    a[1].z = (uint8_t)(v != 0);
    call(o, "put", "(Ljava/lang/String;Z)Lorg/json/JSONObject;", a, &r);
    return (ApakJObject *)r.l;
}
static ApakJObject *arrPutInt(ApakJObject *o, int32_t v) {
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].i = v;
    call(o, "put", "(I)Lorg/json/JSONArray;", a, &r);
    return (ApakJObject *)r.l;
}
static ApakJObject *arrPutString(ApakJObject *o, const char *v) {
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = v ? str(v) : NULL;
    call(o, "put", "(Ljava/lang/Object;)Lorg/json/JSONArray;", a, &r);
    return (ApakJObject *)r.l;
}
static ApakJObject *arrPutDouble(ApakJObject *o, double v) {
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].d = v;
    call(o, "put", "(D)Lorg/json/JSONArray;", a, &r);
    return (ApakJObject *)r.l;
}
static ApakJObject *arrPutAtInt(ApakJObject *o, int32_t at, int32_t v) {
    ApakJValue a[2], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].i = at;
    a[1].i = v;
    call(o, "put", "(II)Lorg/json/JSONArray;", a, &r);
    return (ApakJObject *)r.l;
}

int main(void) {
    static ApakJniConfig cfg;
    ApakJObject *obj, *arr, *nested, *tags, *it, *names;
    ApakJValue r;
    int i;
    const char *text =
        "{\"name\":\"Ada\",\"age\":36,\"score\":1.5,\"ok\":true,\"tags\":[\"a\",\"b\"],"
        "\"none\":null,\"nested\":{\"k\":42}}";

    setvbuf(stdout, NULL, _IONBF, 0);
    cfg.packageName = "com.example.notes";
    cfg.activityClass = "com.example.notes.MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = "app.apk";
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 200.0f;
    cfg.sdkVersion = 30;
    cfg.dataRoot = "json-data";
    cfg.filesDir = "json-data/files";
    cfg.externalDir = "json-data/external";
    cfg.obbDir = "json-data/obb";
    cfg.cacheDir = "json-data/cache";

    apak_jniInit(&cfg);
    g_env = apak_jniMainEnv();
    check(g_env != NULL, "the JNI environment starts", NULL);
    if (!g_env) return 1;

    /* 1. Both classes are implemented, not phantoms. */
    check(apak_jniFindClass("org/json/JSONObject") != NULL,
          "FindClass(\"org/json/JSONObject\") is implemented", NULL);
    check(apak_jniFindClass("org/json/JSONArray") != NULL,
          "FindClass(\"org/json/JSONArray\") is implemented", NULL);

    /* 2. A reply is parsed and read back by type. */
    obj = newJsonObject(text);
    check(obj != NULL && !pending(), "a JSON reply parses without an exception", NULL);
    if (pending()) clear();
    if (!obj) return 1;
    check(eq(callName(obj, "getString", "(Ljava/lang/String;)Ljava/lang/String;", "name").l, "Ada"),
          "getString(\"name\") answers \"Ada\"", NULL);
    check(callName(obj, "getInt", "(Ljava/lang/String;)I", "age").i == 36,
          "getInt(\"age\") answers 36", NULL);
    check(callName(obj, "getDouble", "(Ljava/lang/String;)D", "score").d == 1.5,
          "getDouble(\"score\") answers 1.5", NULL);
    check(callName(obj, "getBoolean", "(Ljava/lang/String;)Z", "ok").z == 1,
          "getBoolean(\"ok\") answers true", NULL);
    check(callName(obj, "length", "()I", NULL).i == 7, "length() counts the seven keys", NULL);

    /* 3. A nested array and object are real objects, not nulls. */
    tags = getArray(obj, "tags");
    check(tags != NULL, "getJSONArray(\"tags\") answers an array", NULL);
    if (tags) {
        ApakJValue a[1];
        memset(a, 0, sizeof a);
        a[0].i = 0;
        check(call(tags, "length", "()I", NULL, &r) == 0 && r.i == 2, "the array holds two values", NULL);
        check(eq(call(tags, "getString", "(I)Ljava/lang/String;", a, &r) == 0 ? r.l : NULL, "a"),
              "getString(0) answers \"a\"", NULL);
    }
    nested = getObject(obj, "nested");
    check(nested != NULL, "getJSONObject(\"nested\") answers an object", NULL);
    if (nested)
        check(callName(nested, "getInt", "(Ljava/lang/String;)I", "k").i == 42,
              "the nested object answers getInt(\"k\") = 42", NULL);

    /* 4. A JSON null is a present key with a null value, as on Android. */
    check(callName(obj, "has", "(Ljava/lang/String;)Z", "none").z == 1,
          "has(\"none\") is true for an explicit null", NULL);
    check(callName(obj, "isNull", "(Ljava/lang/String;)Z", "none").z == 1, "isNull(\"none\") is true", NULL);
    check(callName(obj, "isNull", "(Ljava/lang/String;)Z", "name").z == 0,
          "isNull(\"name\") is false for a string", NULL);
    check(callName(obj, "get", "(Ljava/lang/String;)Ljava/lang/Object;", "none").l == NULL,
          "get(\"none\") answers null", NULL);
    check(!pending(), "reading an explicit null leaves no exception", NULL);
    if (pending()) clear();
    check(eq(optString(obj, "none", "d"), "d"),
          "optString(\"none\", \"d\") answers the fallback", NULL);

    /* 5. A missing key throws Android's JSONException; opt* answers a default. */
    callName(obj, "getString", "(Ljava/lang/String;)Ljava/lang/String;", "missing");
    threw("getString(\"missing\") throws JSONException");
    check(callName(obj, "optInt", "(Ljava/lang/String;I)I", "missing").i == 0,
          "optInt(\"missing\") answers 0", NULL);
    {
        ApakJValue a[2];
        memset(a, 0, sizeof a);
        a[0].l = str("missing");
        a[1].i = 7;
        check(call(obj, "optInt", "(Ljava/lang/String;I)I", a, &r) == 0 && r.i == 7,
              "optInt(\"missing\", 7) answers 7", NULL);
        a[0].l = str("age");
        check(call(obj, "optInt", "(Ljava/lang/String;I)I", a, &r) == 0 && r.i == 36,
              "optInt(\"age\", 7) answers 36", NULL);
    }
    check(!pending(), "the opt* getters leave no exception", NULL);
    if (pending()) clear();

    /* 6. A value of the wrong type is refused, not converted silently. */
    callName(obj, "getInt", "(Ljava/lang/String;)I", "name");
    threw("getInt(\"name\") throws JSONException");
    callName(obj, "getJSONObject", "(Ljava/lang/String;)Lorg/json/JSONObject;", "tags");
    threw("getJSONObject(\"tags\") throws JSONException");
    check(callName(obj, "optJSONObject", "(Ljava/lang/String;)Lorg/json/JSONObject;", "tags").l == NULL,
          "optJSONObject(\"tags\") answers null", NULL);

    /* 7. Writing the object back out gives compact JSON in key order. */
    check(call(obj, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && eq((ApakJObject *)r.l, text),
          "toString() writes the reply back out unchanged", NULL);

    /* 8. Escapes are decoded once and written back escaped. */
    {
        const char *escaped = "{\"s\":\"a\\\"b\\\\c\\nd\\u00e9\"}";
        ApakJObject *e = newJsonObject(escaped);
        ApakJObject *v = e ? callName(e, "getString", "(Ljava/lang/String;)Ljava/lang/String;", "s").l : NULL;
        check(v != NULL && apak_jniStringLength(v) == 8 && apak_jniStringChars(v)[0] == 'a' &&
                  apak_jniStringChars(v)[1] == '"' && apak_jniStringChars(v)[3] == '\\' &&
                  apak_jniStringChars(v)[5] == '\n' && apak_jniStringChars(v)[7] == 0xE9,
              "an escape is decoded to the character it names", NULL);
        /* Android writes a printable non-ASCII character as itself: only the
         * escapes it names (and a control character) are written escaped. */
        if (e) {
            check(call(e, "toString", "()Ljava/lang/String;", NULL, &r) == 0 &&
                      eq((ApakJObject *)r.l, "{\"s\":\"a\\\"b\\\\c\\nd\u00e9\"}"),
                  "the escapes are written back as JSON writes them", NULL);
        }
    }

    /* 9. Numbers keep Java's boxes: int, long, and Double for a fraction. */
    {
        ApakJObject *n = newJsonObject("{\"big\":3000000000,\"e\":1e10,\"m\":-0.5}");
        check(n && callName(n, "getLong", "(Ljava/lang/String;)J", "big").j == 3000000000LL,
              "an integral number past int range is a Long", NULL);
        check(n && callName(n, "getDouble", "(Ljava/lang/String;)D", "big").d == 3000000000.0,
              "getDouble reads that Long as a double", NULL);
        if (n) {
            check(call(n, "toString", "()Ljava/lang/String;", NULL, &r) == 0 &&
                      eq((ApakJObject *)r.l, "{\"big\":3000000000,\"e\":1.0E10,\"m\":-0.5}"),
                  "a Long and a Double are written as Java writes them", NULL);
        }
    }

    /* 10. put() stores, replaces, removes and refuses NaN. */
    obj = apak_jniNewInstance("org/json/JSONObject");
    check(putInt(obj, "a", 1) == obj, "put(\"a\", 1) answers the object itself", NULL);
    putString(obj, "b", "x");
    putBool(obj, "c", 1);
    check(call(obj, "length", "()I", NULL, &r) == 0 && r.i == 3, "three put()s make three keys", NULL);
    check(call(obj, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && eq((ApakJObject *)r.l,
                                                                          "{\"a\":1,\"b\":\"x\",\"c\":true}"),
          "a built object writes compact JSON", NULL);
    putInt(obj, "a", 2);
    check(call(obj, "length", "()I", NULL, &r) == 0 && r.i == 3, "put() on an existing key does not add one", NULL);
    check(callName(obj, "getInt", "(Ljava/lang/String;)I", "a").i == 2, "put() replaced the value", NULL);
    check(eq((ApakJObject *)callName(obj, "remove", "(Ljava/lang/String;)Ljava/lang/Object;", "b").l, "x"),
          "remove(\"b\") answers the removed value", NULL);
    check(callName(obj, "has", "(Ljava/lang/String;)Z", "b").z == 0, "the removed key is gone", NULL);
    putString(obj, "a", NULL);
    check(callName(obj, "has", "(Ljava/lang/String;)Z", "a").z == 0,
          "put(name, null) removes the key, as Android's JSONObject does", NULL);
    check(call(obj, "length", "()I", NULL, &r) == 0 && r.i == 1, "one key is left", NULL);
    putDouble(obj, "z", (double)NAN);
    threw("put(name, NaN) throws JSONException");

    /* 11. toString(indent) indents the nesting. */
    obj = newJsonObject("{\"a\":1}");
    check(call(obj, "toString", "(I)Ljava/lang/String;", (ApakJValue[]){ {.i = 2} }, &r) == 0 &&
              eq((ApakJObject *)r.l, "{\n  \"a\": 1\n}"),
          "toString(2) indents the object", NULL);

    /* 12. JSONArray parses and reads by index, and refuses a range. */
    arr = newJsonArray("[1,2.5,\"x\",null,true]");
    check(arr != NULL && !pending(), "a JSON array parses without an exception", NULL);
    if (pending()) clear();
    if (arr) {
        check(call(arr, "length", "()I", NULL, &r) == 0 && r.i == 5, "the array holds five values", NULL);
        check(call(arr, "getInt", "(I)I", (ApakJValue[]){ {.i = 0} }, &r) == 0 && r.i == 1,
              "getInt(0) answers 1", NULL);
        check(call(arr, "getDouble", "(I)D", (ApakJValue[]){ {.i = 1} }, &r) == 0 && r.d == 2.5,
              "getDouble(1) answers 2.5", NULL);
        check(eq(call(arr, "getString", "(I)Ljava/lang/String;", (ApakJValue[]){ {.i = 2} }, &r) == 0 ? r.l : NULL,
                  "x"),
              "getString(2) answers \"x\"", NULL);
        check(call(arr, "isNull", "(I)Z", (ApakJValue[]){ {.i = 3} }, &r) == 0 && r.z == 1,
              "isNull(3) is true for the null value", NULL);
        check(call(arr, "getBoolean", "(I)Z", (ApakJValue[]){ {.i = 4} }, &r) == 0 && r.z == 1,
              "getBoolean(4) answers true", NULL);
        check(call(arr, "get", "(I)Ljava/lang/Object;", (ApakJValue[]){ {.i = 9} }, &r) == 0,
              "get(9) answers instead of crashing", NULL);
        threw("get(9) throws JSONException");
        check(call(arr, "opt", "(I)Ljava/lang/Object;", (ApakJValue[]){ {.i = 9} }, &r) == 0 && r.l == NULL,
              "opt(9) answers null out of range", NULL);
        check(call(arr, "toString", "()Ljava/lang/String;", NULL, &r) == 0 &&
                  eq((ApakJObject *)r.l, "[1,2.5,\"x\",null,true]"),
              "the array writes itself back out", NULL);
        check(call(arr, "remove", "(I)Ljava/lang/Object;", (ApakJValue[]){ {.i = 0} }, &r) == 0 &&
                  (r.l != NULL ? 1 : 0) && call(arr, "length", "()I", NULL, &r) == 0 && r.i == 4,
              "remove(0) drops one value", NULL);
    }

    /* 13. A built array appends and refuses an index past the end. */
    arr = apak_jniNewInstance("org/json/JSONArray");
    arrPutInt(arr, 1);
    arrPutString(arr, "x");
    arrPutDouble(arr, 1.5);
    check(call(arr, "toString", "()Ljava/lang/String;", NULL, &r) == 0 && eq((ApakJObject *)r.l, "[1,\"x\",1.5]"),
          "a built array writes compact JSON", NULL);
    check(arrPutAtInt(arr, 3, 4) == arr, "put(3, 4) appends at the end", NULL);
    check(call(arr, "length", "()I", NULL, &r) == 0 && r.i == 4, "the append made four values", NULL);
    check(arrPutAtInt(arr, 5, 9) == arr, "put(5, 9) answers instead of crashing", NULL);
    threw("put past the end throws JSONException");

    /* 14. keys() walks the names in the order they were put, names() lists them. */
    obj = newJsonObject("{\"one\":1,\"two\":2,\"three\":3}");
    it = (ApakJObject *)callName(obj, "keys", "()Ljava/util/Iterator;", "").l;
    check(it != NULL, "keys() answers an iterator", NULL);
    if (obj) {
        names = call(obj, "names", "()Lorg/json/JSONArray;", NULL, &r) == 0 ? (ApakJObject *)r.l : NULL;
        check(names != NULL, "names() answers an array", NULL);
        if (names) check(call(names, "length", "()I", NULL, &r) == 0 && r.i == 3, "names() holds the three keys", NULL);
    }
    if (it) {
        static const char *const want[] = {"one", "two", "three"};
        for (i = 0; i < 3; i++) {
            ApakJObject *k = NULL;
            if (call(it, "hasNext", "()Z", NULL, &r) == 0 && r.z && call(it, "next", "()Ljava/lang/Object;", NULL, &r) == 0)
                k = (ApakJObject *)r.l;
            check(eq(k, want[i]), i == 0 ? "keys() starts with \"one\"" : (i == 1 ? "then \"two\"" : "then \"three\""),
                  NULL);
        }
        check(call(it, "hasNext", "()Z", NULL, &r) == 0 && r.z == 0, "keys() ends after the last name", NULL);
        call(it, "next", "()Ljava/lang/Object;", NULL, &r);
        threw("next() past the end throws NoSuchElementException");
    }

    /* 15. Text that is not JSON is refused, and so is text after the value. */
    newJsonObject("{\"a\":}");
    threw("a value missing after ':' throws JSONException");
    newJsonObject("{\"a\":1} trailing");
    threw("text after the object throws JSONException");
    newJsonArray("{\"a\":1}");
    threw("a JSON array built from an object throws JSONException");

    /* 16. A settings-shaped round trip: what is written is what reads back. */
    obj = apak_jniNewInstance("org/json/JSONObject");
    putString(obj, "user", "ada");
    putInt(obj, "level", 7);
    putDouble(obj, "volume", 0.25);
    putBool(obj, "muted", 0);
    if (call(obj, "toString", "()Ljava/lang/String;", NULL, &r) == 0) {
        const char *saved = apak_jniStringUtf((ApakJObject *)r.l);
        ApakJObject *back = saved ? newJsonObject(saved) : NULL;
        check(back != NULL, "the written settings parse back", NULL);
        if (back) {
            check(eq(callName(back, "getString", "(Ljava/lang/String;)Ljava/lang/String;", "user").l, "ada"),
                  "the string survives the round trip", NULL);
            check(callName(back, "getInt", "(Ljava/lang/String;)I", "level").i == 7,
                  "the int survives the round trip", NULL);
            check(callName(back, "getDouble", "(Ljava/lang/String;)D", "volume").d == 0.25,
                  "the double survives the round trip", NULL);
            check(callName(back, "getBoolean", "(Ljava/lang/String;)Z", "muted").z == 0,
                  "the boolean survives the round trip", NULL);
        }
    }

    if (failures) {
        printf("FAILED: %d org.json check(s)\n", failures);
        return 1;
    }
    printf("SUCCESS: every org.json check passed\n");
    return 0;
}
