/* platform_features_test.c — the platform features that are easy to declare
 * and hard to make real, driven through the JNI layer the way an app does:
 *
 *   1. Google Play Services (gmspack.c): GoogleApiAvailability answers
 *      SUCCESS, ProviderInstaller installs and calls its listener back,
 *      GoogleApiClient builds, connects and calls onConnected, sign-in has
 *      an account with an email, Firebase has an instance id and a token
 *      naming the sender, Tasks fire onSuccess/onFailure/onComplete with the
 *      value they carry, and a GoogleMap keeps the camera it was moved to.
 *   2. Font fallback and shaping: Typeface.createFromFile loads a real face,
 *      a kerned pair measures narrower than its two glyphs, a combining mark
 *      adds no advance, and a glyph the face lacks is measured at the
 *      fallback face's own advance. The text width comes from a TextView's
 *      measured width, which is the runtime's real shaping path
 *      (ttfLineWidth), not the Paint placeholder.
 *   3. Cookie persistence: android.webkit.CookieManager writes its jar to
 *      <dataRoot>/webview-cookies.tsv, and a fresh process (this test
 *      re-executes itself with --cookie-verify) reads the cookies back;
 *      removeSessionCookies drops only session cookies and survives another
 *      restart, removeAllCookies leaves the jar empty.
 *
 * The DEX interpreter/JIT has its own test (dexvm_test.c). Every check prints
 * PASS, FAIL or SKIP; the exit status is 0 only when nothing failed.
 *
 * Usage: platform_features_test <root> [--cookie-verify | --cookie-verify2 |
 *                                    --cookie-verify3]
 * The root directory holds the runtime's dataRoot (cookies, gms id).
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#if defined(_WIN32)
#include <direct.h>
#include <process.h>
#define test_mkdir(p) _mkdir(p)
static int setenv(const char *name, const char *value, int overwrite) {
    (void)overwrite;
    return _putenv_s(name, value);
}
#else
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>
#define test_mkdir(p) mkdir(p, 0777)
#endif

#include "jni.h"

/* The runner supplies these; nothing here needs them. */
void runner_requestExit(void *runner, int code) { (void)runner; (void)code; }
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}
/* The View tree and framebuffer hooks jnibase.c exports. */
extern uint32_t *androidrt_canvas_pixels(int *w, int *h);
extern int androidrt_canvas_resize(int w, int h);
extern void androidrt_activity_drawFrame(void);
extern void androidrt_activity_setContentView(ApakJObject *v);
extern void androidrt_activity_clearContentView(void);

/* JNINativeInterface slots (JNI 1.6 order) */
enum { S_FindClass = 6, S_NewStringUTF = 167 };

typedef void *(*FnFindClass)(void *env, const char *name);
typedef void *(*FnNewStringUTF)(void *env, const char *utf);

static void *g_env;
#define FN(slot, type) ((type)(*(void *const *const *)g_env)[slot])

static int failures;
static int skipped;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}
static void skip(const char *what, const char *why) {
    printf("SKIP: %s%s%s\n", what, why ? " — " : "", why ? why : "");
    skipped++;
}

/* ── C-side listener classes, so the shim's callbacks are observed ───── */

static void t_noop(ApakJCall *c) { (void)c; }
static int g_taskSuccess, g_taskFailure, g_taskComplete;
static char g_taskSuccessStr[160];
static char g_taskFailureClass[80];
static char g_taskCompleteClass[80];
static void t_onSuccess(ApakJCall *c) {
    ApakJObject *o = c->nargs > 0 ? (ApakJObject *)c->args[0].l : NULL;
    const char *s = o ? apak_jniStringUtf(o) : NULL;
    g_taskSuccess++;
    g_taskSuccessStr[0] = 0;
    if (s) snprintf(g_taskSuccessStr, sizeof g_taskSuccessStr, "%s", s);
}
static void t_onFailure(ApakJCall *c) {
    ApakJObject *o = c->nargs > 0 ? (ApakJObject *)c->args[0].l : NULL;
    const char *cn = o ? apak_jniClassName(apak_jniClassOf(o)) : NULL;
    g_taskFailure++;
    if (cn) snprintf(g_taskFailureClass, sizeof g_taskFailureClass, "%s", cn);
}
static void t_onComplete(ApakJCall *c) {
    ApakJObject *o = c->nargs > 0 ? (ApakJObject *)c->args[0].l : NULL;
    const char *cn = o ? apak_jniClassName(apak_jniClassOf(o)) : NULL;
    g_taskComplete++;
    if (cn) snprintf(g_taskCompleteClass, sizeof g_taskCompleteClass, "%s", cn);
}
static const ApakJMethodDef kOnSuccess[] = {
    { "<init>", "()V", 0, t_noop },
    { "onSuccess", "(Ljava/lang/Object;)V", 0, t_onSuccess },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kOnSuccessDef = {
    "com/example/platform/TestOnSuccess", "java/lang/Object", kOnSuccess, NULL,
};
static const ApakJMethodDef kOnFailure[] = {
    { "<init>", "()V", 0, t_noop },
    { "onFailure", "(Ljava/lang/Exception;)V", 0, t_onFailure },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kOnFailureDef = {
    "com/example/platform/TestOnFailure", "java/lang/Object", kOnFailure, NULL,
};
static const ApakJMethodDef kOnComplete[] = {
    { "<init>", "()V", 0, t_noop },
    { "onComplete", "(Lcom/google/android/gms/tasks/Task;)V", 0, t_onComplete },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kOnCompleteDef = {
    "com/example/platform/TestOnComplete", "java/lang/Object", kOnComplete, NULL,
};
static int g_connected, g_suspended;
static void t_onConnected(ApakJCall *c) { (void)c; g_connected++; }
static void t_onSuspended(ApakJCall *c) { (void)c; g_suspended++; }
static const ApakJMethodDef kConnCb[] = {
    { "<init>", "()V", 0, t_noop },
    { "onConnected", "(Landroid/os/Bundle;)V", 0, t_onConnected },
    { "onConnectionSuspended", "(I)V", 0, t_onSuspended },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kConnCbDef = {
    "com/example/platform/TestConnectionCallbacks", "java/lang/Object", kConnCb, NULL,
};
static int g_providerInstalled;
static void t_providerInstalled(ApakJCall *c) { (void)c; g_providerInstalled++; }
static const ApakJMethodDef kProvCb[] = {
    { "<init>", "()V", 0, t_noop },
    { "onProviderInstalled", "()V", 0, t_providerInstalled },
    { "onProviderInstallFailed", "(I)V", 0, t_noop },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kProvCbDef = {
    "com/example/platform/TestProviderListener", "java/lang/Object", kProvCb, NULL,
};
static int g_mapReady;
static void t_mapReady(ApakJCall *c) {
    if (c->nargs > 0 && c->args[0].l) g_mapReady++;
}
static const ApakJMethodDef kMapCb[] = {
    { "<init>", "()V", 0, t_noop },
    { "onMapReady", "(Lcom/google/android/gms/maps/GoogleMap;)V", 0, t_mapReady },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kMapCbDef = {
    "com/example/platform/TestOnMapReady", "java/lang/Object", kMapCb, NULL,
};

/* ── helpers ─────────────────────────────────────────────────────────── */

static int call(ApakJObject *self, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(g_env, self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}
static int staticCall(const char *cls, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    void *c = FN(S_FindClass, FnFindClass)(g_env, cls);
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (!c) return -1;
    if (apak_jniVmCallStatic(g_env, c, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}
static ApakJObject *newStr(const char *s) { return (ApakJObject *)FN(S_NewStringUTF, FnNewStringUTF)(g_env, s); }
static void setText(ApakJObject *v, const char *s) {
    ApakJValue a[1];
    memset(a, 0, sizeof a);
    a[0].l = newStr(s);
    (void)call(v, "setText", "(Ljava/lang/CharSequence;)V", a, NULL);
}
static const char *strRet(const ApakJValue *r) {
    return r->l ? apak_jniStringUtf((ApakJObject *)r->l) : NULL;
}

/* ── 1. Google Play Services ─────────────────────────────────────────── */

static void testGms(void) {
    ApakJValue a[4], r;
    ApakJObject *ctx = apak_jniNewInstance("android/app/Activity");
    ApakJObject *gaa = NULL, *client = NULL, *acct = NULL, *iid = NULL, *fbm = NULL, *map = NULL;

    memset(&r, 0, sizeof r);
    check(staticCall("com/google/android/gms/common/GoogleApiAvailability", "getInstance",
                     "()Lcom/google/android/gms/common/GoogleApiAvailability;", NULL, &r) == 0 && r.l != NULL,
          "GoogleApiAvailability.getInstance() answers an instance", NULL);
    gaa = (ApakJObject *)r.l;
    memset(a, 0, sizeof a);
    a[0].l = ctx;
    memset(&r, 0, sizeof r);
    check(gaa && call(gaa, "isGooglePlayServicesAvailable", "(Landroid/content/Context;)I", a, &r) == 0 && r.i == 0,
          "isGooglePlayServicesAvailable answers SUCCESS (0)", NULL);
    memset(&r, 0, sizeof r);
    check(staticCall("com/google/android/gms/common/GooglePlayServicesUtil", "isGooglePlayServicesAvailable",
                     "(Landroid/content/Context;)I", a, &r) == 0 && r.i == 0,
          "GooglePlayServicesUtil.isGooglePlayServicesAvailable answers SUCCESS", NULL);
    memset(&r, 0, sizeof r);
    check(staticCall("com/google/android/gms/common/GooglePlayServicesUtil", "isPlayServicesAvailable",
                     "(Landroid/content/Context;)Z", a, &r) == 0 && r.z,
          "GooglePlayServicesUtil.isPlayServicesAvailable answers true", NULL);

    memset(a, 0, sizeof a);
    a[0].l = ctx;
    check(staticCall("com/google/android/gms/security/ProviderInstaller", "installIfNeeded",
                     "(Landroid/content/Context;)V", a, NULL) == 0,
          "ProviderInstaller.installIfNeeded succeeds", NULL);
    g_providerInstalled = 0;
    memset(a, 0, sizeof a);
    a[0].l = ctx;
    a[1].l = apak_jniNewInstance("com/example/platform/TestProviderListener");
    check(staticCall("com/google/android/gms/security/ProviderInstaller", "installIfNeededAsync",
                     "(Landroid/content/Context;Lcom/google/android/gms/security/ProviderInstaller$ProviderInstallListener;)V",
                     a, NULL) == 0 && g_providerInstalled == 1,
          "installIfNeededAsync calls onProviderInstalled on the listener", NULL);

    memset(a, 0, sizeof a);
    a[0].l = ctx;
    memset(&r, 0, sizeof r);
    check(staticCall("com/google/android/gms/auth/api/signin/GoogleSignIn", "getLastSignedInAccount",
                     "(Landroid/content/Context;)Lcom/google/android/gms/auth/api/signin/GoogleSignInAccount;",
                     a, &r) == 0 && r.l != NULL,
          "GoogleSignIn.getLastSignedInAccount answers the local account", NULL);
    acct = (ApakJObject *)r.l;
    memset(&r, 0, sizeof r);
    check(acct && call(acct, "getEmail", "()Ljava/lang/String;", NULL, &r) == 0 && r.l &&
              strchr(strRet(&r), '@') != NULL,
          "the signed-in account carries an email address", strRet(&r));

    g_connected = g_suspended = 0;
    {
        ApakJObject *builder = apak_jniNewInstance("com/google/android/gms/common/api/GoogleApiClient$Builder");
        ApakJObject *cb = apak_jniNewInstance("com/example/platform/TestConnectionCallbacks");
        ApakJValue sv;
        ApakJObject *api = NULL;
        memset(&sv, 0, sizeof sv);
        check(apak_jniStaticGet("com/google/android/gms/location/LocationServices", "API", &sv) == 0 && sv.l != NULL,
              "LocationServices.API is a static Api handle", NULL);
        api = (ApakJObject *)sv.l;
        check(builder != NULL, "GoogleApiClient.Builder constructs", NULL);
        if (builder) {
            memset(a, 0, sizeof a);
            a[0].l = api;
            (void)call(builder, "addApi", "(Lcom/google/android/gms/common/api/Api;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;",
                       a, NULL);
            memset(a, 0, sizeof a);
            a[0].l = cb;
            (void)call(builder, "addConnectionCallbacks",
                       "(Lcom/google/android/gms/common/api/GoogleApiClient$ConnectionCallbacks;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;",
                       a, NULL);
            memset(&r, 0, sizeof r);
            if (call(builder, "build", "()Lcom/google/android/gms/common/api/GoogleApiClient;", NULL, &r) == 0)
                client = (ApakJObject *)r.l;
            check(client != NULL, "Builder.build answers a GoogleApiClient", NULL);
            if (client) {
                (void)call(client, "connect", "()V", NULL, NULL);
                check(g_connected == 1, "connect() calls onConnected on the registered callbacks", NULL);
                memset(&r, 0, sizeof r);
                check(call(client, "isConnected", "()Z", NULL, &r) == 0 && r.z, "isConnected() answers true", NULL);
                (void)call(client, "disconnect", "()V", NULL, NULL);
                check(g_suspended == 1, "disconnect() calls onConnectionSuspended", NULL);
            }
        }
    }

    g_taskSuccess = g_taskFailure = g_taskComplete = 0;
    g_taskSuccessStr[0] = 0;
    {
        ApakJObject *task;
        memset(a, 0, sizeof a);
        a[0].l = newStr("hello");
        memset(&r, 0, sizeof r);
        check(staticCall("com/google/android/gms/tasks/Tasks", "forResult",
                         "(Ljava/lang/Object;)Lcom/google/android/gms/tasks/Task;", a, &r) == 0 && r.l != NULL,
              "Tasks.forResult answers a Task", NULL);
        task = (ApakJObject *)r.l;
        if (task) {
            memset(&r, 0, sizeof r);
            check(call(task, "isSuccessful", "()Z", NULL, &r) == 0 && r.z, "a forResult Task is successful", NULL);
            memset(&r, 0, sizeof r);
            check(call(task, "getResult", "()Ljava/lang/Object;", NULL, &r) == 0 && r.l &&
                      strcmp(strRet(&r), "hello") == 0,
                  "getResult() answers the value it was built with", strRet(&r));
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewInstance("com/example/platform/TestOnSuccess");
            (void)call(task, "addOnSuccessListener",
                       "(Lcom/google/android/gms/tasks/OnSuccessListener;)Lcom/google/android/gms/tasks/Task;", a, NULL);
            check(g_taskSuccess == 1 && strcmp(g_taskSuccessStr, "hello") == 0,
                  "addOnSuccessListener fires onSuccess with the result", g_taskSuccessStr);
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewInstance("com/example/platform/TestOnComplete");
            (void)call(task, "addOnCompleteListener",
                       "(Lcom/google/android/gms/tasks/OnCompleteListener;)Lcom/google/android/gms/tasks/Task;", a, NULL);
            check(g_taskComplete == 1 && strcmp(g_taskCompleteClass, "com/google/android/gms/tasks/Task") == 0,
                  "addOnCompleteListener fires onComplete with the Task", g_taskCompleteClass);
        }
        g_taskFailure = 0;
        g_taskFailureClass[0] = 0;
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewInstance("java/lang/RuntimeException");
        memset(&r, 0, sizeof r);
        check(staticCall("com/google/android/gms/tasks/Tasks", "forException",
                         "(Ljava/lang/Exception;)Lcom/google/android/gms/tasks/Task;", a, &r) == 0 && r.l != NULL,
              "Tasks.forException answers a failed Task", NULL);
        task = (ApakJObject *)r.l;
        if (task) {
            memset(&r, 0, sizeof r);
            check(call(task, "isSuccessful", "()Z", NULL, &r) == 0 && !r.z, "a forException Task is not successful", NULL);
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewInstance("com/example/platform/TestOnFailure");
            (void)call(task, "addOnFailureListener",
                       "(Lcom/google/android/gms/tasks/OnFailureListener;)Lcom/google/android/gms/tasks/Task;", a, NULL);
            check(g_taskFailure == 1 && strcmp(g_taskFailureClass, "java/lang/RuntimeException") == 0,
                  "addOnFailureListener fires onFailure with the exception", g_taskFailureClass);
        }
    }

    memset(a, 0, sizeof a);
    a[0].l = ctx;
    memset(&r, 0, sizeof r);
    check(staticCall("com/google/firebase/FirebaseApp", "initializeApp",
                     "(Landroid/content/Context;)Lcom/google/firebase/FirebaseApp;", a, &r) == 0 && r.l != NULL,
          "FirebaseApp.initializeApp answers the app", NULL);
    memset(&r, 0, sizeof r);
    check(staticCall("com/google/firebase/FirebaseApp", "getInstance", "()Lcom/google/firebase/FirebaseApp;",
                     NULL, &r) == 0 && r.l != NULL,
          "FirebaseApp.getInstance answers the app", NULL);
    memset(&r, 0, sizeof r);
    check(staticCall("com/google/firebase/iid/FirebaseInstanceId", "getInstance",
                     "()Lcom/google/firebase/iid/FirebaseInstanceId;", NULL, &r) == 0 && r.l != NULL,
          "FirebaseInstanceId.getInstance answers an instance", NULL);
    iid = (ApakJObject *)r.l;
    if (iid) {
        const char *id = NULL;
        memset(&r, 0, sizeof r);
        if (call(iid, "getId", "()Ljava/lang/String;", NULL, &r) == 0) id = strRet(&r);
        check(id && strlen(id) == (size_t)32, "FirebaseInstanceId.getId answers a 32-character instance id", id);
        memset(a, 0, sizeof a);
        a[0].l = newStr("1234567890");
        memset(&r, 0, sizeof r);
        if (call(iid, "getToken", "(Ljava/lang/String;)Ljava/lang/String;", a, &r) == 0) {
            const char *tok = strRet(&r);
            check(tok && strncmp(tok, "apk:", 4) == 0 && strstr(tok, ":1234567890") != NULL &&
                      id && strstr(tok, id) != NULL,
                  "FirebaseInstanceId.getToken(sender) answers a token naming the instance and the sender", tok);
        } else {
            check(0, "FirebaseInstanceId.getToken(sender) answers a token naming the instance and the sender", NULL);
        }
    }
    memset(&r, 0, sizeof r);
    check(staticCall("com/google/firebase/messaging/FirebaseMessaging", "getInstance",
                     "()Lcom/google/firebase/messaging/FirebaseMessaging;", NULL, &r) == 0 && r.l != NULL,
          "FirebaseMessaging.getInstance answers an instance", NULL);
    fbm = (ApakJObject *)r.l;
    if (fbm) {
        memset(&r, 0, sizeof r);
        if (call(fbm, "getToken", "()Lcom/google/android/gms/tasks/Task;", NULL, &r) == 0 && r.l) {
            ApakJObject *tokTask = (ApakJObject *)r.l;
            g_taskSuccess = 0;
            g_taskSuccessStr[0] = 0;
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewInstance("com/example/platform/TestOnSuccess");
            (void)call(tokTask, "addOnSuccessListener",
                       "(Lcom/google/android/gms/tasks/OnSuccessListener;)Lcom/google/android/gms/tasks/Task;", a, NULL);
            check(g_taskSuccess == 1 && strncmp(g_taskSuccessStr, "apk:", 4) == 0,
                  "FirebaseMessaging.getToken delivers a token to its listener", g_taskSuccessStr);
        } else {
            check(0, "FirebaseMessaging.getToken answers a Task", NULL);
        }
        memset(a, 0, sizeof a);
        a[0].l = newStr("news");
        memset(&r, 0, sizeof r);
        check(call(fbm, "subscribeToTopic", "(Ljava/lang/String;)Lcom/google/android/gms/tasks/Task;", a, &r) == 0 &&
                  r.l != NULL,
              "FirebaseMessaging.subscribeToTopic answers a Task", NULL);
    }

    g_mapReady = 0;
    {
        ApakJObject *mv = apak_jniNewInstance("com/google/android/gms/maps/MapView");
        ApakJObject *cb = apak_jniNewInstance("com/example/platform/TestOnMapReady");
        ApakJObject *ll, *update = NULL, *cam = NULL;
        ApakJValue sv;
        memset(a, 0, sizeof a);
        a[0].l = ctx;
        if (mv) (void)call(mv, "<init>", "(Landroid/content/Context;)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = cb;
        if (mv) (void)call(mv, "getMapAsync", "(Lcom/google/android/gms/maps/OnMapReadyCallback;)V", a, NULL);
        check(g_mapReady == 1, "MapView.getMapAsync calls onMapReady with a GoogleMap", NULL);
        map = apak_jniNewInstance("com/google/android/gms/maps/GoogleMap");
        ll = apak_jniNewInstance("com/google/android/gms/maps/model/LatLng");
        memset(a, 0, sizeof a);
        a[0].d = 48.2;
        a[1].d = 16.3;
        if (ll) (void)call(ll, "<init>", "(DD)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = ll;
        a[1].f = 12.5f;
        memset(&r, 0, sizeof r);
        if (staticCall("com/google/android/gms/maps/CameraUpdateFactory", "newLatLngZoom",
                       "(Lcom/google/android/gms/maps/model/LatLng;F)Lcom/google/android/gms/maps/CameraUpdate;", a, &r) == 0)
            update = (ApakJObject *)r.l;
        check(update != NULL, "CameraUpdateFactory.newLatLngZoom answers a CameraUpdate", NULL);
        if (map && update) {
            memset(a, 0, sizeof a);
            a[0].l = update;
            (void)call(map, "moveCamera", "(Lcom/google/android/gms/maps/CameraUpdate;)V", a, NULL);
            memset(&r, 0, sizeof r);
            if (call(map, "getCameraPosition", "()Lcom/google/android/gms/maps/model/CameraPosition;", NULL, &r) == 0)
                cam = (ApakJObject *)r.l;
            memset(&sv, 0, sizeof sv);
            check(cam && apak_jniFieldGet(cam, "zoom", &sv) == 0 && sv.f > 12.4f && sv.f < 12.6f,
                  "moveCamera keeps the zoom in the camera position", NULL);
            memset(&sv, 0, sizeof sv);
            if (cam && apak_jniFieldGet(cam, "target", &sv) == 0 && sv.l) {
                ApakJValue tr;
                const char *s;
                memset(&tr, 0, sizeof tr);
                call((ApakJObject *)sv.l, "toString", "()Ljava/lang/String;", NULL, &tr);
                s = strRet(&tr);
                check(s && strstr(s, "48.200000") != NULL && strstr(s, "16.300000") != NULL,
                      "moveCamera keeps the target latitude and longitude", s);
            } else {
                check(0, "moveCamera keeps the target latitude and longitude", NULL);
            }
        }
    }
}

/* ── 2. font fallback and shaping ────────────────────────────────────── */

static int fileExists(const char *p) {
    FILE *f = p && *p ? fopen(p, "rb") : NULL;
    if (!f) return 0;
    fclose(f);
    return 1;
}
static const char *pickFile(const char *const *paths, size_t n) {
    size_t i;
    for (i = 0; i < n; i++)
        if (fileExists(paths[i])) return paths[i];
    return NULL;
}
static ApakJObject *typefaceFromFile(const char *path) {
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = newStr(path);
    if (staticCall("android/graphics/Typeface", "createFromFile",
                   "(Ljava/lang/String;)Landroid/graphics/Typeface;", a, &r) != 0)
        return NULL;
    return (ApakJObject *)r.l;
}
/* A TextView's measured width is the runtime's shaped line width
 * (ttfLineWidth) plus the view's padding, which is zero here. */
static int textWidthPx(ApakJObject *tf, float size, const char *utf8) {
    ApakJObject *tv = apak_jniNewInstance("android/widget/TextView");
    ApakJObject *lp, *root;
    ApakJValue a[4], r;
    int w = -1;
    if (!tv) return -1;
    memset(a, 0, sizeof a);
    a[0].f = size;
    (void)call(tv, "setTextSize", "(F)V", a, NULL);
    if (tf) {
        memset(a, 0, sizeof a);
        a[0].l = tf;
        (void)call(tv, "setTypeface", "(Landroid/graphics/Typeface;)V", a, NULL);
    }
    setText(tv, utf8);
    memset(a, 0, sizeof a);
    (void)call(tv, "setPadding", "(IIII)V", a, NULL);
    lp = apak_jniNewInstance("android/widget/LinearLayout$LayoutParams");
    if (lp) {
        memset(a, 0, sizeof a);
        a[0].i = -2;
        a[1].i = -2;
        (void)call(lp, "<init>", "(II)V", a, NULL);
        memset(a, 0, sizeof a);
        a[0].l = lp;
        (void)call(tv, "setLayoutParams", "(Landroid/view/ViewGroup$LayoutParams;)V", a, NULL);
    }
    root = apak_jniNewInstance("android/widget/LinearLayout");
    if (!root) return -1;
    memset(a, 0, sizeof a);
    a[0].l = tv;
    (void)call(root, "addView", "(Landroid/view/View;)V", a, NULL);
    androidrt_canvas_resize(1280, 720);
    androidrt_activity_clearContentView();
    androidrt_activity_setContentView(root);
    androidrt_activity_drawFrame();
    memset(&r, 0, sizeof r);
    if (call(tv, "getMeasuredWidth", "()I", NULL, &r) == 0) w = r.i;
    return w;
}
static const char *g_fontPrimary;
static const char *g_fontFallback;

static void testFonts(void) {
    static const char *const primaryPaths[] = {
        "player/Inter-Regular.ttf", "../player/Inter-Regular.ttf", "../../player/Inter-Regular.ttf",
        "Inter-Regular.ttf", "C:/Windows/Fonts/arial.ttf",
        "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf", "/system/fonts/Roboto-Regular.ttf",
    };
    ApakJObject *tf = NULL, *ff = NULL;
    float size = 128.0f;
    int wn = 0;

    g_fontPrimary = getenv("PLATFORM_TEST_FONT");
    if (!g_fontPrimary || !*g_fontPrimary) g_fontPrimary = pickFile(primaryPaths, sizeof primaryPaths / sizeof primaryPaths[0]);
    if (!g_fontPrimary) {
        skip("a real font face is loaded with Typeface.createFromFile", "no TTF font found on this host");
        return;
    }
    tf = typefaceFromFile(g_fontPrimary);
    check(tf != NULL, "Typeface.createFromFile loads a real face", g_fontPrimary);
    if (!tf) return;
    {
        int w = textWidthPx(tf, size, "Hello");
        check(w > 0, "a TextView with the face measures a real width", NULL);
    }
    {
        static const char *const pairs[] = {"AV", "To", "Ta", "Va", "We", "LT", "Yo", "AW", "FA", "P."};
        size_t i;
        int found = 0;
        for (i = 0; i < sizeof pairs / sizeof pairs[0] && !found; i++) {
            char sa[2], sb[2];
            char detail[128];
            int wp, wa, wb;
            sa[0] = pairs[i][0];
            sa[1] = 0;
            sb[0] = pairs[i][1];
            sb[1] = 0;
            wp = textWidthPx(tf, size, pairs[i]);
            wa = textWidthPx(tf, size, sa);
            wb = textWidthPx(tf, size, sb);
            if (wp > 0 && wa > 0 && wb > 0 && wp < wa + wb) {
                snprintf(detail, sizeof detail, "%s=%d < %s=%d + %s=%d", pairs[i], wp, sa, wa, sb, wb);
                check(1, "a kerned pair measures narrower than the sum of its two glyphs", detail);
                found = 1;
            }
        }
        if (!found) check(0, "a kerned pair measures narrower than the sum of its two glyphs",
                          "no pair of AV,To,Ta,Va,We,LT,Yo,AW,FA,P. kerned in this face");
    }
    {
        int we = textWidthPx(tf, size, "e");
        int wmark = textWidthPx(tf, size, "e\xCC\x81");   /* e + COMBINING ACUTE ACCENT */
        int wspace = textWidthPx(tf, size, "\xC2\xB4");   /* SPACING ACUTE */
        int wboth = textWidthPx(tf, size, "e\xC2\xB4");
        check(we > 0 && wmark == we, "a combining mark adds no advance", NULL);
        check(wspace > 0 && wboth > we, "a spacing accent does add its own advance", NULL);
    }
    if (g_fontFallback && *g_fontFallback) ff = typefaceFromFile(g_fontFallback);
    if (!ff) {
        skip("a glyph the face lacks is measured at the fallback face's advance", "no fallback font configured");
        return;
    }
    wn = textWidthPx(tf, size, "\xCD\xB8"); /* U+0378, unassigned: .notdef in every face */
    {
        static const int probe[] = {0x0627, 0x05D0, 0x4E2D, 0x2605, 0x0E01, 0x0905};
        size_t i;
        int found = 0;
        for (i = 0; i < sizeof probe / sizeof probe[0] && !found; i++) {
            char s[8];
            int cp = probe[i], n = 0, wf, wp;
            char detail[160];
            if (cp < 0x800) {
                s[n++] = (char)(0xC0 | (cp >> 6));
                s[n++] = (char)(0x80 | (cp & 0x3F));
            } else {
                s[n++] = (char)(0xE0 | (cp >> 12));
                s[n++] = (char)(0x80 | ((cp >> 6) & 0x3F));
                s[n++] = (char)(0x80 | (cp & 0x3F));
            }
            s[n] = 0;
            wf = textWidthPx(ff, size, s);
            wp = textWidthPx(tf, size, s);
            if (wf > 0 && wp > 0 && wf != wn) {
                snprintf(detail, sizeof detail, "U+%04X primary=%d fallback=%d notdef=%d", cp, wp, wf, wn);
                check(wp == wf, "a glyph the face lacks is measured at the fallback face's advance", detail);
                found = 1;
            }
        }
        if (!found) skip("a glyph the face lacks is measured at the fallback face's advance",
                         "no probe glyph that the primary lacks and the fallback has");
    }
}

/* ── 3. cookie persistence across a restart ──────────────────────────── */

static char g_root[900];
static char g_cookieFile[1024];
static char g_argv0[1024];

static ApakJObject *cookieManager(void) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (staticCall("android/webkit/CookieManager", "getInstance", "()Landroid/webkit/CookieManager;", NULL, &r) != 0)
        return NULL;
    return (ApakJObject *)r.l;
}
static void cookieSet(ApakJObject *cm, const char *url, const char *value) {
    ApakJValue a[2];
    memset(a, 0, sizeof a);
    a[0].l = newStr(url);
    a[1].l = newStr(value);
    (void)call(cm, "setCookie", "(Ljava/lang/String;Ljava/lang/String;)V", a, NULL);
}
static const char *cookieGet(ApakJObject *cm, const char *url) {
    static char buf[1024];
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    a[0].l = newStr(url);
    memset(&r, 0, sizeof r);
    buf[0] = 0;
    if (call(cm, "getCookie", "(Ljava/lang/String;)Ljava/lang/String;", a, &r) == 0 && r.l) {
        const char *s = apak_jniStringUtf((ApakJObject *)r.l);
        if (s) snprintf(buf, sizeof buf, "%s", s);
    }
    return buf;
}
#if defined(_WIN32)
static int spawnSelf(const char *mode) {
    const char *av[4];
    av[0] = g_argv0;
    av[1] = g_root;
    av[2] = mode;
    av[3] = NULL;
    return (int)_spawnv(_P_WAIT, g_argv0, av);
}
#else
static int spawnSelf(const char *mode) {
    char cmd[2300];
    int rc;
    snprintf(cmd, sizeof cmd, "\"%s\" \"%s\" %s", g_argv0, g_root, mode);
    rc = system(cmd);
    if (rc == -1 || !WIFEXITED(rc)) return -1;
    return WEXITSTATUS(rc);
}
#endif

static void cookiePhaseSet(void) {
    ApakJObject *cm = cookieManager();
    char buf[8192];
    size_t n = 0;
    FILE *f;
    check(cm != NULL, "android.webkit.CookieManager.getInstance() answers a manager", NULL);
    if (!cm) return;
    cookieSet(cm, "https://example.com/app", "sid=abc123; Path=/; Max-Age=3600");
    cookieSet(cm, "https://example.com/app", "theme=dark");
    cookieSet(cm, "https://example.com/app", "tok=x%25y\tz; Max-Age=60");
    cookieSet(cm, "https://example.com/app", "dom=1; Domain=.example.com; Max-Age=60");
    (void)call(cm, "flush", "()V", NULL, NULL);
    {
        const char *got = cookieGet(cm, "https://example.com/app");
        check(strstr(got, "sid=abc123") && strstr(got, "theme=dark") && strstr(got, "tok=x%25y\tz") &&
                  strstr(got, "dom=1"),
              "the jar answers the cookies it was given", got);
    }
    f = fopen(g_cookieFile, "rb");
    if (f) {
        n = fread(buf, 1, sizeof buf - 1, f);
        fclose(f);
    }
    buf[n] = 0;
    check(f != NULL, "the jar writes webview-cookies.tsv under the data root", g_cookieFile);
    check(f && strstr(buf, "example.com\tsid\tabc123\t0") != NULL,
          "a Max-Age cookie is stored as persistent on disk", NULL);
    check(f && strstr(buf, "example.com\ttheme\tdark\t1") != NULL,
          "a cookie without Max-Age is stored as a session cookie on disk", NULL);
    check(f && strstr(buf, "x%2525y%09z") != NULL,
          "a percent and a tab in a value are escaped on disk", NULL);
}

static void cookiePhaseVerify(void) {
    ApakJObject *cm = cookieManager();
    const char *got;
    check(cm != NULL, "a fresh process gets the CookieManager", NULL);
    if (!cm) return;
    got = cookieGet(cm, "https://example.com/app");
    check(strstr(got, "sid=abc123") != NULL, "a fresh process reads the persistent cookie back from disk", got);
    check(strstr(got, "theme=dark") != NULL, "and the session cookie that was still in the jar at exit", got);
    check(strstr(got, "tok=x%25y\tz") != NULL, "with the escaped percent and tab restored", got);
    got = cookieGet(cm, "https://sub.example.com/other");
    check(strstr(got, "dom=1") != NULL, "a Domain cookie is answered to a subdomain", got);
    (void)call(cm, "removeSessionCookies", "()V", NULL, NULL);
    got = cookieGet(cm, "https://example.com/app");
    check(strstr(got, "sid=abc123") != NULL && strstr(got, "theme=dark") == NULL,
          "removeSessionCookies keeps the persistent cookie and drops the session one", got);
    check(spawnSelf("--cookie-verify2") == 0, "a second fresh process agrees on the session removal", NULL);
}
static void cookiePhaseVerify2(void) {
    ApakJObject *cm = cookieManager();
    const char *got;
    if (!cm) {
        check(0, "the third process gets the CookieManager", NULL);
        return;
    }
    got = cookieGet(cm, "https://example.com/app");
    check(strstr(got, "sid=abc123") != NULL && strstr(got, "theme=dark") == NULL,
          "the session removal survived a restart", got);
    (void)call(cm, "removeAllCookies", "()V", NULL, NULL);
    check(cookieGet(cm, "https://example.com/app")[0] == 0, "removeAllCookies empties the jar", NULL);
    check(spawnSelf("--cookie-verify3") == 0, "a third fresh process sees the emptied jar", NULL);
}
static void cookiePhaseVerify3(void) {
    ApakJObject *cm = cookieManager();
    ApakJValue r;
    check(cm != NULL, "the fourth process gets the CookieManager", NULL);
    if (!cm) return;
    check(cookieGet(cm, "https://example.com/app")[0] == 0, "the cleared jar stays empty after a restart", NULL);
    memset(&r, 0, sizeof r);
    check(call(cm, "hasCookies", "()Z", NULL, &r) == 0 && !r.z, "hasCookies answers false after the clear", NULL);
}

/* ── main ────────────────────────────────────────────────────────────── */

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    static char rootBuf[900], filesBuf[950], cacheBuf[950], extBuf[950], obbBuf[950];
    const char *mode = argc > 2 ? argv[2] : "all";
    static const char *const fallbackPaths[] = {
        "C:/Windows/Fonts/arial.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
        "/usr/share/fonts/truetype/noto/NotoSansArabic-Regular.ttf",
        "/system/fonts/DroidSansFallbackFull.ttf", "/system/fonts/DroidSansFallback.ttf",
        "/system/fonts/NotoSansSymbols-Regular.ttf", "NotoSansSymbols-Regular.ttf",
    };

    setvbuf(stdout, NULL, _IONBF, 0);
    if (argc < 2 || !argv[1][0]) {
        fprintf(stderr, "usage: %s <root> [--cookie-verify|--cookie-verify2|--cookie-verify3]\n", argv[0]);
        return 2;
    }
    snprintf(g_argv0, sizeof g_argv0, "%s", argv[0]);
    snprintf(g_root, sizeof g_root, "%s", argv[1]);
#if defined(_WIN32)
    {
        char *p;
        for (p = g_argv0; *p; p++)
            if (*p == '/') *p = '\\';
        for (p = g_root; *p; p++)
            if (*p == '/') *p = '\\';
    }
#endif
    snprintf(g_cookieFile, sizeof g_cookieFile, "%s/webview-cookies.tsv", g_root);

    /* The fallback list is read once, the first time a font loads: pick one
     * before apak_jniInit, which may create the default face already. */
    g_fontFallback = getenv("ANDROIDPAK_FONT_FALLBACK");
    if (!g_fontFallback || !*g_fontFallback) {
        const char *p = pickFile(fallbackPaths, sizeof fallbackPaths / sizeof fallbackPaths[0]);
        if (p) {
            setenv("ANDROIDPAK_FONT_FALLBACK", p, 1);
            g_fontFallback = getenv("ANDROIDPAK_FONT_FALLBACK");
        }
    }

    test_mkdir(g_root);
    snprintf(rootBuf, sizeof rootBuf, "%s", g_root);
    snprintf(filesBuf, sizeof filesBuf, "%s/files", g_root);
    snprintf(extBuf, sizeof extBuf, "%s/external", g_root);
    snprintf(obbBuf, sizeof obbBuf, "%s/obb", g_root);
    snprintf(cacheBuf, sizeof cacheBuf, "%s/cache", g_root);
    test_mkdir(filesBuf);
    cfg.packageName = "com.example.platform";
    cfg.activityClass = "com.example.platform.MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = "";
    cfg.stagedRoot = rootBuf;
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 200.0f;
    cfg.sdkVersion = 28;
    cfg.enableOnBackInvoked = 1;
    cfg.dataRoot = rootBuf;
    cfg.filesDir = filesBuf;
    cfg.externalDir = extBuf;
    cfg.obbDir = obbBuf;
    cfg.cacheDir = cacheBuf;

    apak_jniInit(&cfg);
    apak_jniDefine(&kOnSuccessDef);
    apak_jniDefine(&kOnFailureDef);
    apak_jniDefine(&kOnCompleteDef);
    apak_jniDefine(&kConnCbDef);
    apak_jniDefine(&kProvCbDef);
    apak_jniDefine(&kMapCbDef);
    g_env = apak_jniMainEnv();
    if (!g_env) {
        fprintf(stderr, "FAIL: the JNI environment starts\n");
        return 1;
    }

    if (strcmp(mode, "--cookie-verify") == 0) {
        cookiePhaseVerify();
        if (failures) printf("FAILED: %d check(s)\n", failures);
        return failures ? 1 : 0;
    }
    if (strcmp(mode, "--cookie-verify2") == 0) {
        cookiePhaseVerify2();
        if (failures) printf("FAILED: %d check(s)\n", failures);
        return failures ? 1 : 0;
    }
    if (strcmp(mode, "--cookie-verify3") == 0) {
        cookiePhaseVerify3();
        if (failures) printf("FAILED: %d check(s)\n", failures);
        return failures ? 1 : 0;
    }

    testGms();
    testFonts();
    cookiePhaseSet();
    check(spawnSelf("--cookie-verify") == 0, "a fresh process reads the jar back after a restart", NULL);

    if (failures) {
        printf("\nFAILED: %d check(s)%s\n", failures, skipped ? " (with skips)" : "");
        return 1;
    }
    printf("\nSUCCESS: every platform feature check passed (%d skipped)\n", skipped);
    return 0;
}
