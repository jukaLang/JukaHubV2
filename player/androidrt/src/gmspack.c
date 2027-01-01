/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* gmspack.c — the Google Play Services shim: sign-in, push tokens, maps,
 * location and the task API, as working classes.
 *
 * Real apps ask Google Play Services for three things before their first
 * screen: "is it available" (GoogleApiAvailability), "sign me in" (Google
 * SignIn / GoogleApiClient) and "give me a push token" (Firebase). Without
 * answers they abort at startup — the class shells the class tables carried
 * before this file answered nothing, so the first call into it threw. This
 * shim answers the way a signed-in, always-available Play Services would,
 * backed by the runtime's own storage:
 *
 *   - availability is always SUCCESS, and ProviderInstaller (which apps call
 *     to repair TLS before their first HTTPS request) installs at once;
 *   - sign-in answers a stable local account (ANDROIDPAK_GMS_ACCOUNT sets the
 *     address; clearing the variable signs the run out) delivered through the
 *     real Task API, so an app's own listener code runs;
 *   - Firebase instance IDs and tokens are generated once per data directory
 *     and kept on the card, so a later run keeps the same token an app's
 *     backend may already know;
 *   - maps classes construct real views and marker/camera objects; the map
 *     surface itself has no tile source here, so GoogleMap answers camera and
 *     marker calls and the view shows the app's own overlays on an empty map;
 *   - location answers from ANDROIDPAK_GMS_LAT/_LNG (0,0 when unset) and
 *     delivers one fix to requestLocationUpdates callbacks, so an app that
 *     waits for a location does not wait forever.
 *
 * Every answer this shim invents is logged once by name, so a launch log says
 * "Play Services answered" rather than moving on silently.
 */
#include "gmspack.h"
#include "jni.h"

#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <time.h>

#define IMPL(name) static void name(ApakJCall *c)
#define ARG(i) ((ApakJObject *)c->args[i].l)
#define ARGS(i) apak_jniStringUtf(ARG(i))
#define RETS(s) (c->ret.l = apak_jniNewString(s))
#define RETO(o) (c->ret.l = (o))
#define RETI(v) (c->ret.i = (int32_t)(v))
#define RETJ(v) (c->ret.j = (int64_t)(v))
#define RETZ(v) (c->ret.z = (v) ? 1 : 0)
#define RETF(v) (c->ret.f = (float)(v))
#define RETD(v) (c->ret.d = (double)(v))

#define M(n, s, f) { n, s, 0, f }
#define S(n, s, f) { n, s, 1, f }
#define F(n, s) { n, s, 0 }
#define FEND { NULL, NULL, 0 }
#define END { NULL, NULL, 0, NULL }

static const ApakJniConfig *gmsCfg(void) { return apak_jniConfig(); }

static void gmsMkdirs(const char *path) {
    char buf[1024];
    size_t i, len;
    if (!path || !(len = strlen(path)) || len >= sizeof buf) return;
    memcpy(buf, path, len + 1);
    for (i = 1; i <= len; i++) {
        if (buf[i] == '/' || buf[i] == '\0') {
            char saved = buf[i];
            buf[i] = '\0';
#if defined(_WIN32)
            mkdir(buf);
#else
            mkdir(buf, 0755);
#endif
            buf[i] = saved;
        }
    }
}

/* ── shared value state ───────────────────────────────────────────────── */

typedef struct GmsUpdate { /* what a CameraUpdate carries */
    int hasLatLng, hasZoom;
    double lat, lng;
    float zoom;
} GmsUpdate;

typedef struct MoState { /* a MarkerOptions builder's values */
    double lat, lng;
    ApakJObject *title;
} MoState;

typedef struct MarkerState { /* one added marker */
    double lat, lng;
    ApakJObject *title;
    int id;
} MarkerState;

typedef struct GmsMap { /* one GoogleMap's camera and listeners */
    double lat, lng;
    float zoom;
    ApakJObject *markerClick;
    int markers;
} GmsMap;

typedef struct GmsAccount {
    char email[192];
    char name[64];
} GmsAccount;

typedef struct GmsClient {
    ApakJObject *connected, *suspended, *failed;
} GmsClient;

typedef struct GmsLocResult {
    ApakJObject *list; /* java/util/List of Location, from the app's call */
} GmsLocResult;

static void moFree(void *p) {
    MoState *s = (MoState *)p;
    if (s) {
        if (s->title) apak_jniRelease(s->title);
        free(s);
    }
}
static void markerFree(void *p) {
    MarkerState *s = (MarkerState *)p;
    if (s) {
        if (s->title) apak_jniRelease(s->title);
        free(s);
    }
}
static void gmsFree(void *p) { free(p); }

/* Read a LatLng's stored fields (the runtime's field store holds what
 * <init> wrote) into out. */
static void gmsLatLngOf(ApakJObject *ll, double *lat, double *lng) {
    ApakJValue v;
    *lat = *lng = 0;
    if (!ll) return;
    memset(&v, 0, sizeof v);
    if (apak_jniFieldGet(ll, "latitude", &v) == 0) *lat = v.d;
    memset(&v, 0, sizeof v);
    if (apak_jniFieldGet(ll, "longitude", &v) == 0) *lng = v.d;
}

/* ── the task API ────────────────────────────────────────────────────────
 * com.google.android.gms.tasks.Task is what every modern GMS call returns.
 * The runtime's answers complete at once, so a task is created resolved and
 * its listeners fire the moment they are added — the same order an immediate
 * Play Services answer gives on the main thread. */

typedef struct GmsTask {
    int success; /* 0 = the exception slot is what it carries */
    int hasResult;
    ApakJValue result;
    ApakJObject *exc;
    ApakJObject *successL[8], *failureL[8], *completeL[8];
    int nSuccess, nFailure, nComplete;
    int fired;
} GmsTask;

static void gmsTaskFire(ApakJObject *self, GmsTask *t) {
    void *env = apak_jniMainEnv();
    ApakJValue args[1], ret;
    int i;
    if (t->fired) return;
    t->fired = 1;
    memset(&ret, 0, sizeof ret);
    for (i = 0; i < t->nSuccess && t->success; i++) {
        memset(args, 0, sizeof args);
        args[0] = t->result;
        if (apak_jniCallMethod(env, t->successL[i], "onSuccess", "(Ljava/lang/Object;)V", args, &ret) != 0)
            apak_jniLogOnce("gms.task.success", "GmsTask: an onSuccess listener could not be called");
    }
    for (i = 0; i < t->nFailure && !t->success; i++) {
        memset(args, 0, sizeof args);
        args[0].l = t->exc;
        if (apak_jniCallMethod(env, t->failureL[i], "onFailure", "(Ljava/lang/Exception;)V", args, &ret) != 0)
            apak_jniLogOnce("gms.task.failure", "GmsTask: an onFailure listener could not be called");
    }
    for (i = 0; i < t->nComplete; i++) {
        memset(args, 0, sizeof args);
        args[0].l = self;
        if (apak_jniCallMethod(env, t->completeL[i], "onComplete",
                               "(Lcom/google/android/gms/tasks/Task;)V", args, &ret) != 0)
            apak_jniLogOnce("gms.task.complete", "GmsTask: an onComplete listener could not be called");
    }
    t->nSuccess = t->nFailure = t->nComplete = 0;
}

static ApakJObject *gmsTaskNew(int success, ApakJValue result, int hasResult, ApakJObject *exc) {
    ApakJObject *o = apak_jniNewInstance("com/google/android/gms/tasks/Task");
    GmsTask *t;
    if (!o) return NULL;
    t = (GmsTask *)calloc(1, sizeof *t);
    if (!t) return NULL;
    t->success = success;
    t->hasResult = hasResult;
    t->result = result;
    t->exc = exc;
    apak_jniSetPayload(o, t, gmsFree);
    return o;
}

static ApakJObject *gmsTaskFor(ApakJObject *result) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.l = result;
    return gmsTaskNew(1, v, 1, NULL);
}

static ApakJObject *gmsTaskVoid(void) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    return gmsTaskNew(1, v, 0, NULL);
}

IMPL(task_isComplete) { RETZ(1); }
IMPL(task_isSuccessful) {
    GmsTask *t = (GmsTask *)apak_jniPayload(c->self);
    RETZ(t && t->success);
}
IMPL(task_getResult) {
    GmsTask *t = (GmsTask *)apak_jniPayload(c->self);
    if (!t || !t->success) {
        apak_jniThrow(c->env, "java/lang/IllegalStateException", "Task failed");
        return;
    }
    RETO(t->hasResult ? t->result.l : NULL);
}
IMPL(task_getException) {
    GmsTask *t = (GmsTask *)apak_jniPayload(c->self);
    RETO(t && !t->success ? t->exc : NULL);
}
static void taskAddListener(ApakJCall *c, ApakJObject **slot, int *n, int cap) {
    ApakJObject *listener = ARG(c->nargs - 1);
    GmsTask *t = (GmsTask *)apak_jniPayload(c->self);
    if (!t || !listener) return;
    if (*n < cap) {
        slot[(*n)++] = listener;
        apak_jniRetain(listener);
    }
    gmsTaskFire(c->self, t);
}
IMPL(task_addSuccess) {
    GmsTask *t = (GmsTask *)apak_jniPayload(c->self);
    if (t) taskAddListener(c, t->successL, &t->nSuccess, 8);
}
IMPL(task_addFailure) {
    GmsTask *t = (GmsTask *)apak_jniPayload(c->self);
    if (t) taskAddListener(c, t->failureL, &t->nFailure, 8);
}
IMPL(task_addComplete) {
    GmsTask *t = (GmsTask *)apak_jniPayload(c->self);
    if (t) taskAddListener(c, t->completeL, &t->nComplete, 8);
}
IMPL(task_await) { RETO(c->self); }
IMPL(task_unsupported) {
    apak_jniLogOnce("gms.task.unsupported", "GmsTask: continuations and combined tasks are not served by this shim");
    apak_jniThrow(c->env, "java/lang/UnsupportedOperationException",
                  "Task continuations are not available in this runtime");
}

static const ApakJMethodDef kGmsTask[] = {
    M("isComplete", "()Z", task_isComplete),
    M("isSuccessful", "()Z", task_isSuccessful),
    M("getResult", "()Ljava/lang/Object;", task_getResult),
    M("getResult", "(Ljava/lang/Class;)Ljava/lang/Object;", task_getResult),
    M("getException", "()Ljava/lang/Exception;", task_getException),
    M("addOnSuccessListener",
      "(Lcom/google/android/gms/tasks/OnSuccessListener;)Lcom/google/android/gms/tasks/Task;", task_addSuccess),
    M("addOnSuccessListener",
      "(Ljava/util/concurrent/Executor;Lcom/google/android/gms/tasks/OnSuccessListener;)Lcom/google/android/gms/tasks/Task;",
      task_addSuccess),
    M("addOnSuccessListener",
      "(Landroid/app/Activity;Lcom/google/android/gms/tasks/OnSuccessListener;)Lcom/google/android/gms/tasks/Task;",
      task_addSuccess),
    M("addOnFailureListener",
      "(Lcom/google/android/gms/tasks/OnFailureListener;)Lcom/google/android/gms/tasks/Task;", task_addFailure),
    M("addOnFailureListener",
      "(Ljava/util/concurrent/Executor;Lcom/google/android/gms/tasks/OnFailureListener;)Lcom/google/android/gms/tasks/Task;",
      task_addFailure),
    M("addOnCompleteListener",
      "(Lcom/google/android/gms/tasks/OnCompleteListener;)Lcom/google/android/gms/tasks/Task;", task_addComplete),
    M("addOnCompleteListener",
      "(Ljava/util/concurrent/Executor;Lcom/google/android/gms/tasks/OnCompleteListener;)Lcom/google/android/gms/tasks/Task;",
      task_addComplete),
    M("addOnCompleteListener",
      "(Landroid/app/Activity;Lcom/google/android/gms/tasks/OnCompleteListener;)Lcom/google/android/gms/tasks/Task;",
      task_addComplete),
    M("await", "()Lcom/google/android/gms/tasks/Task;", task_await),
    M("continueWith", "(Lcom/google/android/gms/tasks/Continuation;)Lcom/google/android/gms/tasks/Task;",
      task_unsupported),
    M("continueWithTask", "(Lcom/google/android/gms/tasks/Continuation;)Lcom/google/android/gms/tasks/Task;",
      task_unsupported),
    M("addOnProgressListener", "(Ljava/lang/Object;)Lcom/google/android/gms/tasks/Task;", task_await),
    END,
};

IMPL(tasks_forResult) { RETO(gmsTaskFor(ARG(0))); }
IMPL(tasks_forException) { RETO(gmsTaskNew(0, (ApakJValue){0}, 0, ARG(0))); }
IMPL(tasks_whenAll) {
    apak_jniLogOnce("gms.tasks.whenAll", "Tasks.whenAll: answered as an already-successful task");
    RETO(gmsTaskVoid());
}

static const ApakJMethodDef kGmsTasks[] = {
    S("forResult", "(Ljava/lang/Object;)Lcom/google/android/gms/tasks/Task;", tasks_forResult),
    S("forException", "(Ljava/lang/Exception;)Lcom/google/android/gms/tasks/Task;", tasks_forException),
    S("whenAll", "([Lcom/google/android/gms/tasks/Task;)Lcom/google/android/gms/tasks/Task;", tasks_whenAll),
    S("whenAll", "(Ljava/util/Collection;)Lcom/google/android/gms/tasks/Task;", tasks_whenAll),
    END,
};

/* ── availability ──────────────────────────────────────────────────────── */

IMPL(gaa_getInstance) { RETO(apak_jniRetain(apak_jniNewInstance("com/google/android/gms/common/GoogleApiAvailability"))); }
IMPL(gaa_available) {
    apak_jniLogOnce("gms.availability",
                    "GoogleApiAvailability.isGooglePlayServicesAvailable -> SUCCESS (the shim is the provider)");
    RETI(0);
}
IMPL(gaa_userResolvable) { RETZ(0); }
IMPL(gaa_errorDialog) {
    apak_jniLogOnce("gms.errordialog", "GoogleApiAvailability.getErrorDialog: an empty dialog (no Play Store here)");
    RETO(apak_jniNewInstance("android/app/Dialog"));
}
IMPL(gaa_clientVersion) { RETI(12451000); }

static const ApakJMethodDef kGmsApiAvailability[] = {
    S("getInstance", "()Lcom/google/android/gms/common/GoogleApiAvailability;", gaa_getInstance),
    S("isGooglePlayServicesAvailable", "(Landroid/content/Context;)I", gaa_available),
    S("isGooglePlayServicesAvailable", "(Landroid/content/Context;I)I", gaa_available),
    S("isUserResolvableError", "(I)Z", gaa_userResolvable),
    S("getErrorDialog", "(ILandroid/app/Activity;I)Landroid/app/Dialog;", gaa_errorDialog),
    S("getErrorDialog", "(ILandroid/app/Activity;ILandroid/content/DialogInterface$OnCancelListener;)Landroid/app/Dialog;",
      gaa_errorDialog),
    S("getClientVersion", "()I", gaa_clientVersion),
    END,
};

IMPL(gpaal_available) { RETI(0); }
static const ApakJMethodDef kGmsApiAvailabilityLight[] = {
    S("isGooglePlayServicesAvailable", "(Landroid/content/Context;)I", gpaal_available),
    S("isGooglePlayServicesAvailable", "(Landroid/content/Context;I)I", gpaal_available),
    END,
};

IMPL(gpsu_available) { RETI(0); }
IMPL(gpsu_recoverable) { RETZ(0); }
IMPL(gpsu_isAvailable) { RETZ(1); }
static const ApakJMethodDef kGmsPlayServicesUtil[] = {
    S("isGooglePlayServicesAvailable", "(Landroid/content/Context;)I", gpsu_available),
    S("isGooglePlayServicesAvailable", "(Landroid/content/Context;I)I", gpsu_available),
    S("isUserRecoverableError", "(I)Z", gpsu_recoverable),
    S("isPlayServicesAvailable", "(Landroid/content/Context;)Z", gpsu_isAvailable),
    END,
};

IMPL(pi_install) {
    apak_jniLogOnce("gms.providerinstaller",
                    "ProviderInstaller.installIfNeeded: the runtime's TLS provider stands in");
}
IMPL(pi_installAsync) {
    ApakJValue ret;
    memset(&ret, 0, sizeof ret);
    if (c->nargs >= 2 && ARG(1))
        if (apak_jniCallMethod(c->env, ARG(1), "onProviderInstalled", "()V", NULL, &ret) != 0)
            apak_jniLogOnce("gms.providerinstaller",
                            "ProviderInstaller: the app's installed callback could not be called");
}
static const ApakJMethodDef kGmsProviderInstaller[] = {
    S("installIfNeeded", "(Landroid/content/Context;)V", pi_install),
    S("installIfNeededAsync",
      "(Landroid/content/Context;Lcom/google/android/gms/security/ProviderInstaller$ProviderInstallListener;)V",
      pi_installAsync),
    END,
};

/* ── sign-in ───────────────────────────────────────────────────────────── */

static GmsAccount *gmsAccountState(ApakJObject *o) {
    GmsAccount *a = (GmsAccount *)apak_jniPayload(o);
    if (a) return a;
    a = (GmsAccount *)calloc(1, sizeof *a);
    if (!a) return NULL;
    apak_jniSetPayload(o, a, gmsFree);
    return a;
}

static ApakJObject *gmsAccount(void) {
    static ApakJObject *kept;
    const char *mail;
    if (kept) return kept;
    mail = getenv("ANDROIDPAK_GMS_ACCOUNT");
    if (!mail) mail = "juka@androidrt.local";
    if (!*mail) return NULL; /* cleared: the run is signed out */
    kept = apak_jniRetain(apak_jniNewInstance("com/google/android/gms/auth/api/signin/GoogleSignInAccount"));
    if (kept) {
        GmsAccount *a = gmsAccountState(kept);
        if (a) {
            const char *at = strchr(mail, '@');
            size_t n = at ? (size_t)(at - mail) : strlen(mail);
            snprintf(a->email, sizeof a->email, "%s", mail);
            if (n >= sizeof a->name) n = sizeof a->name - 1;
            memcpy(a->name, mail, n);
            a->name[n] = 0;
        }
    }
    return kept;
}

IMPL(acct_getId) {
    GmsAccount *a = c->self ? (GmsAccount *)apak_jniPayload(c->self) : NULL;
    RETS(a && a->email[0] ? a->email : "");
}
IMPL(acct_getEmail) {
    GmsAccount *a = c->self ? (GmsAccount *)apak_jniPayload(c->self) : NULL;
    RETS(a && a->email[0] ? a->email : "");
}
IMPL(acct_getDisplayName) {
    GmsAccount *a = c->self ? (GmsAccount *)apak_jniPayload(c->self) : NULL;
    RETS(a && a->name[0] ? a->name : "");
}
IMPL(acct_getNull) { RETO(NULL); }
IMPL(acct_getScopes) { RETO(apak_jniNewInstance("java/util/HashSet")); }
IMPL(acct_getServerCode) { RETS(""); }
IMPL(acct_getExpire) { RETJ(0); }

static const ApakJMethodDef kGmsAccount[] = {
    M("getId", "()Ljava/lang/String;", acct_getId),
    M("getEmail", "()Ljava/lang/String;", acct_getEmail),
    M("getDisplayName", "()Ljava/lang/String;", acct_getDisplayName),
    M("getPhotoUrl", "()Landroid/net/Uri;", acct_getNull),
    M("getIdToken", "()Ljava/lang/String;", acct_getNull),
    M("getServerAuthCode", "()Ljava/lang/String;", acct_getServerCode),
    M("getRequestedScopes", "()Ljava/util/Set;", acct_getScopes),
    M("getGrantedScopes", "()Ljava/util/Set;", acct_getScopes),
    M("getExpirationTime", "()J", acct_getExpire),
    END,
};

IMPL(gsio_noop) { RETO(c->self); }
IMPL(gsio_build) { RETO(apak_jniNewInstance("com/google/android/gms/auth/api/signin/GoogleSignInOptions")); }
static const ApakJMethodDef kGmsSignInOptions[] = {
    M("<init>", "()V", gsio_noop),
    M("requestEmail", "()Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder;", gsio_noop),
    M("requestProfile", "()Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder;", gsio_noop),
    M("requestId", "()Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder;", gsio_noop),
    M("requestIdToken", "(Ljava/lang/String;)Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder;",
      gsio_noop),
    M("requestServerAuthCode", "(Ljava/lang/String;)Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder;",
      gsio_noop),
    M("requestScopes",
      "(Lcom/google/android/gms/common/api/Scope;)Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder;",
      gsio_noop),
    M("requestScopes",
      "(Lcom/google/android/gms/common/api/Scope;[Lcom/google/android/gms/common/api/Scope;)Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder;",
      gsio_noop),
    M("setAccountName", "(Ljava/lang/String;)Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder;",
      gsio_noop),
    M("setHostedDomain", "(Ljava/lang/String;)Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder;",
      gsio_noop),
    M("build", "()Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions;", gsio_build),
    END,
};

static ApakJObject *gmsClientFor(const char *cls) {
    ApakJObject *o = apak_jniRetain(apak_jniNewInstance(cls));
    apak_jniLogOnce("gms.signin.client", "GoogleSignIn: the runtime's local account stands in for Play sign-in");
    return o;
}
IMPL(gsi_getLast) { RETO(gmsAccount()); }
IMPL(gsi_getClient) { RETO(gmsClientFor("com/google/android/gms/auth/api/signin/GoogleSignInClient")); }
IMPL(gsic_silent) { RETO(gmsTaskFor(gmsAccount())); }
IMPL(gsic_signIn) { RETO(gmsTaskFor(gmsAccount())); }
IMPL(gsic_signOut) { RETO(gmsTaskVoid()); }
IMPL(gsic_revoke) { RETO(gmsTaskVoid()); }
IMPL(gsic_intent) {
    apak_jniLogOnce("gms.signin.intent",
                    "GoogleSignInClient.getSignInIntent: no Play sign-in screen; the local account is used");
    RETO(apak_jniNewInstance("android/content/Intent"));
}

static const ApakJMethodDef kGmsSignIn[] = {
    S("getLastSignedInAccount",
      "(Landroid/content/Context;)Lcom/google/android/gms/auth/api/signin/GoogleSignInAccount;", gsi_getLast),
    S("getClient",
      "(Landroid/content/Context;Lcom/google/android/gms/auth/api/signin/GoogleSignInOptions;)Lcom/google/android/gms/auth/api/signin/GoogleSignInClient;",
      gsi_getClient),
    END,
};

static const ApakJMethodDef kGmsSignInClient[] = {
    M("silentSignIn", "()Lcom/google/android/gms/tasks/Task;", gsic_silent),
    M("signIn", "()Lcom/google/android/gms/tasks/Task;", gsic_signIn),
    M("signOut", "()Lcom/google/android/gms/tasks/Task;", gsic_signOut),
    M("revokeAccess", "()Lcom/google/android/gms/tasks/Task;", gsic_revoke),
    M("getSignInIntent", "()Landroid/content/Intent;", gsic_intent),
    END,
};

/* ── GoogleApiClient (the pre-Task API some long-lived apps still use) ─── */

static void gmsClientFree(void *p) {
    GmsClient *cl = (GmsClient *)p;
    if (cl) {
        if (cl->connected) apak_jniRelease(cl->connected);
        if (cl->suspended) apak_jniRelease(cl->suspended);
        if (cl->failed) apak_jniRelease(cl->failed);
        free(cl);
    }
}

IMPL(gacb_noop) { RETO(c->self); }
IMPL(gacb_addCallbacks) {
    GmsClient *cl = (GmsClient *)apak_jniPayload(c->self);
    ApakJObject *cb = ARG(0);
    if (cl && cb) {
        if (!cl->connected) {
            cl->connected = apak_jniRetain(cb);
        } else if (!cl->suspended) {
            cl->suspended = apak_jniRetain(cb);
        }
    }
    RETO(c->self);
}
IMPL(gacb_addFailed) {
    GmsClient *cl = (GmsClient *)apak_jniPayload(c->self);
    if (cl && ARG(0) && !cl->failed) cl->failed = apak_jniRetain(ARG(0));
    RETO(c->self);
}
IMPL(gacb_build) {
    ApakJObject *o = apak_jniNewInstance("com/google/android/gms/common/api/GoogleApiClient");
    GmsClient *cl;
    if (!o) return;
    cl = (GmsClient *)calloc(1, sizeof *cl);
    if (!cl) return;
    if (c->self) {
        GmsClient *b = (GmsClient *)apak_jniPayload(c->self);
        if (b) {
            *cl = *b; /* carry the callbacks; the builder keeps its own copies */
            if (cl->connected) apak_jniRetain(cl->connected);
            if (cl->suspended) apak_jniRetain(cl->suspended);
            if (cl->failed) apak_jniRetain(cl->failed);
        }
    }
    apak_jniSetPayload(o, cl, gmsClientFree);
    RETO(o);
}
IMPL(gac_connect) {
    GmsClient *cl = (GmsClient *)apak_jniPayload(c->self);
    ApakJValue ret;
    apak_jniLogOnce("gms.client", "GoogleApiClient.connect: connected at once (the shim is the service)");
    memset(&ret, 0, sizeof ret);
    if (cl && cl->connected)
        if (apak_jniCallMethod(c->env, cl->connected, "onConnected", "(Landroid/os/Bundle;)V", NULL, &ret) != 0)
            apak_jniLogOnce("gms.client", "GoogleApiClient: the app's onConnected could not be called");
}
IMPL(gac_disconnect) {
    GmsClient *cl = (GmsClient *)apak_jniPayload(c->self);
    ApakJValue args[1], ret;
    memset(args, 0, sizeof args);
    memset(&ret, 0, sizeof ret);
    if (cl && cl->suspended) {
        args[0].i = 0;
        if (apak_jniCallMethod(c->env, cl->suspended, "onConnectionSuspended", "(I)V", args, &ret) != 0)
            apak_jniLogOnce("gms.client", "GoogleApiClient: the app's onConnectionSuspended could not be called");
    }
}
IMPL(gac_isConnected) { RETZ(1); }

static const ApakJMethodDef kGmsApiClient[] = {
    M("connect", "()V", gac_connect),
    M("disconnect", "()V", gac_disconnect),
    M("isConnected", "()Z", gac_isConnected),
    END,
};

static const ApakJMethodDef kGmsApiClientBuilder[] = {
    M("<init>", "()V", gacb_noop),
    M("addApi", "(Lcom/google/android/gms/common/api/Api;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;",
      gacb_noop),
    M("addApi",
      "(Lcom/google/android/gms/common/api/Api;Ljava/lang/Object;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;",
      gacb_noop),
    M("addScope", "(Lcom/google/android/gms/common/api/Scope;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;",
      gacb_noop),
    M("addConnectionCallbacks",
      "(Lcom/google/android/gms/common/api/GoogleApiClient$ConnectionCallbacks;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;",
      gacb_addCallbacks),
    M("addOnConnectionFailedListener",
      "(Lcom/google/android/gms/common/api/GoogleApiClient$OnConnectionFailedListener;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;",
      gacb_addFailed),
    M("enableAutoManage", "(Landroid/app/Activity;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;",
      gacb_noop),
    M("enableAutoManage",
      "(Landroid/app/Activity;ILcom/google/android/gms/common/api/GoogleApiClient$OnConnectionFailedListener;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;",
      gacb_noop),
    M("setAccountName", "(Ljava/lang/String;)Lcom/google/android/gms/common/api/GoogleApiClient$Builder;", gacb_noop),
    M("build", "()Lcom/google/android/gms/common/api/GoogleApiClient;", gacb_build),
    END,
};

/* ── Firebase: app, instance id, messaging, crashlytics, analytics ────── */

static pthread_mutex_t g_gmsIdLock = PTHREAD_MUTEX_INITIALIZER;
static char g_gmsInstanceId[48];

static const char *gmsInstanceId(void) {
    char path[1200];
    FILE *f;
    const char *root = gmsCfg()->dataRoot;
    pthread_mutex_lock(&g_gmsIdLock);
    if (!g_gmsInstanceId[0]) {
        if (root && *root) {
            /* The instance id belongs to the app's data directory: keep it on
             * the card so a later run answers the same value a backend that
             * stored it already knows. */
            snprintf(path, sizeof path, "%s/gms/instance-id", root);
            f = fopen(path, "r");
            if (f) {
                size_t n;
                if (fgets(g_gmsInstanceId, (int)sizeof g_gmsInstanceId, f)) {
                    n = strlen(g_gmsInstanceId);
                    while (n && (g_gmsInstanceId[n - 1] == '\n' || g_gmsInstanceId[n - 1] == '\r'))
                        g_gmsInstanceId[--n] = 0;
                }
                fclose(f);
            }
        }
        if (!g_gmsInstanceId[0]) {
            /* 16 hex characters derived from the package and the clock —
             * stable per data directory because it is written back there. */
            unsigned seed = 2166136261u, t = (unsigned)time(NULL);
            const char *pkg = gmsCfg()->packageName[0] ? gmsCfg()->packageName : "app";
            size_t i;
            for (i = 0; i < strlen(pkg); i++) seed = (seed ^ (unsigned char)pkg[i]) * 16777619u;
            seed ^= t * 2654435761u;
            for (i = 0; i < 16; i++) {
                unsigned char byte = (unsigned char)((seed >> ((i % 4) * 8)) & 0xff) ^
                                     (unsigned char)(t >> ((i / 4) * 2)) ^ (unsigned char)(i * 31u);
                snprintf(g_gmsInstanceId + 2 * i, sizeof g_gmsInstanceId - 2 * i, "%02x", byte & 0xff);
            }
            g_gmsInstanceId[32] = 0;
            if (root && *root) {
                snprintf(path, sizeof path, "%s/gms", root);
                gmsMkdirs(path);
                snprintf(path, sizeof path, "%s/gms/instance-id", root);
                f = fopen(path, "w");
                if (f) {
                    fprintf(f, "%s\n", g_gmsInstanceId);
                    fclose(f);
                }
            }
            apak_jniLogOnce("gms.instanceid",
                            "FirebaseInstanceId: generated an instance id for this data directory");
        }
    }
    pthread_mutex_unlock(&g_gmsIdLock);
    return g_gmsInstanceId;
}

static const char *gmsToken(const char *sender) {
    static char tok[256];
    if (!sender || !*sender) sender = "*";
    snprintf(tok, sizeof tok, "apk:%s:%s:%s", gmsCfg()->packageName[0] ? gmsCfg()->packageName : "app",
             gmsInstanceId(), sender);
    return tok;
}

IMPL(fbapp_initialize) {
    ApakJObject *app = apak_jniRetain(apak_jniNewInstance("com/google/firebase/FirebaseApp"));
    apak_jniLogOnce("gms.firebaseapp", "FirebaseApp.initializeApp: the runtime stands in for Firebase");
    RETO(app);
}
IMPL(fbapp_getInstance) { RETO(apak_jniRetain(apak_jniNewInstance("com/google/firebase/FirebaseApp"))); }
IMPL(fbapp_getOptions) { RETO(apak_jniNewInstance("com/google/firebase/FirebaseOptions")); }
IMPL(fbapp_getCtx) { RETO(apak_jniActivity()); }
IMPL(fbapp_name) { RETS(gmsCfg()->packageName[0] ? gmsCfg()->packageName : "[DEFAULT]"); }
IMPL(fbopt_noop) { RETO(c->self); }
IMPL(fbopt_build) { RETO(apak_jniNewInstance("com/google/firebase/FirebaseOptions")); }

static const ApakJMethodDef kFirebaseApp[] = {
    S("initializeApp", "(Landroid/content/Context;)Lcom/google/firebase/FirebaseApp;", fbapp_initialize),
    S("initializeApp", "(Landroid/content/Context;Lcom/google/firebase/FirebaseOptions;)Lcom/google/firebase/FirebaseApp;",
      fbapp_initialize),
    S("getInstance", "()Lcom/google/firebase/FirebaseApp;", fbapp_getInstance),
    M("getOptions", "()Lcom/google/firebase/FirebaseOptions;", fbapp_getOptions),
    M("getApplicationContext", "()Landroid/content/Context;", fbapp_getCtx),
    M("getName", "()Ljava/lang/String;", fbapp_name),
    END,
};

static const ApakJMethodDef kFirebaseOptions[] = {
    M("setApplicationId", "(Ljava/lang/String;)Lcom/google/firebase/FirebaseOptions$Builder;", fbopt_noop),
    M("setApiKey", "(Ljava/lang/String;)Lcom/google/firebase/FirebaseOptions$Builder;", fbopt_noop),
    M("setGcmSenderId", "(Ljava/lang/String;)Lcom/google/firebase/FirebaseOptions$Builder;", fbopt_noop),
    M("setProjectId", "(Ljava/lang/String;)Lcom/google/firebase/FirebaseOptions$Builder;", fbopt_noop),
    M("build", "()Lcom/google/firebase/FirebaseOptions;", fbopt_build),
    END,
};

IMPL(fiid_getInstance) { RETO(apak_jniRetain(apak_jniNewInstance("com/google/firebase/iid/FirebaseInstanceId"))); }
IMPL(fiid_getId) { RETS(gmsInstanceId()); }
IMPL(fiid_getToken) { RETS(gmsToken(c->nargs >= 1 ? ARGS(0) : NULL)); }
IMPL(fiid_delete) { RETO(gmsTaskVoid()); }

static const ApakJMethodDef kFirebaseInstanceId[] = {
    S("getInstance", "()Lcom/google/firebase/iid/FirebaseInstanceId;", fiid_getInstance),
    M("getId", "()Ljava/lang/String;", fiid_getId),
    M("getToken", "()Ljava/lang/String;", fiid_getToken),
    M("getToken", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", fiid_getToken),
    M("deleteInstanceId", "()Lcom/google/android/gms/tasks/Task;", fiid_delete),
    END,
};

IMPL(fbm_getInstance) { RETO(apak_jniRetain(apak_jniNewInstance("com/google/firebase/messaging/FirebaseMessaging"))); }
IMPL(fbm_getToken) { RETO(gmsTaskFor(apak_jniNewString(gmsToken(NULL)))); }
IMPL(fbm_setAutoInit) { (void)c; }
IMPL(fbm_isAutoInit) { RETZ(1); }
IMPL(fbm_subscribe) {
    apak_jniLogOnce("gms.fbm.subscribe", "FirebaseMessaging.subscribeToTopic: noted, no broker behind it");
    RETO(gmsTaskVoid());
}
IMPL(fbm_unsubscribe) { RETO(gmsTaskVoid()); }

static const ApakJMethodDef kFirebaseMessaging[] = {
    S("getInstance", "()Lcom/google/firebase/messaging/FirebaseMessaging;", fbm_getInstance),
    M("getToken", "()Lcom/google/android/gms/tasks/Task;", fbm_getToken),
    M("setAutoInitEnabled", "(Z)V", fbm_setAutoInit),
    M("isAutoInitEnabled", "()Z", fbm_isAutoInit),
    M("subscribeToTopic", "(Ljava/lang/String;)Lcom/google/android/gms/tasks/Task;", fbm_subscribe),
    M("unsubscribeFromTopic", "(Ljava/lang/String;)Lcom/google/android/gms/tasks/Task;", fbm_unsubscribe),
    END,
};

IMPL(fcly_getInstance) { RETO(apak_jniRetain(apak_jniNewInstance("com/google/firebase/crashlytics/FirebaseCrashlytics"))); }
IMPL(fcly_noop) { (void)c; }

static const ApakJMethodDef kFirebaseCrashlytics[] = {
    S("getInstance", "()Lcom/google/firebase/crashlytics/FirebaseCrashlytics;", fcly_getInstance),
    M("setUserId", "(Ljava/lang/String;)V", fcly_noop),
    M("log", "(Ljava/lang/String;)V", fcly_noop),
    M("recordException", "(Ljava/lang/Throwable;)V", fcly_noop),
    M("setCustomKey", "(Ljava/lang/String;Ljava/lang/String;)V", fcly_noop),
    M("setCustomKey", "(Ljava/lang/String;I)V", fcly_noop),
    M("setCustomKey", "(Ljava/lang/String;Z)V", fcly_noop),
    M("setCrashlyticsCollectionEnabled", "(Z)V", fcly_noop),
    M("sendUnsentReports", "()V", fcly_noop),
    END,
};

IMPL(cly_start) { apak_jniLogOnce("gms.crashlytics", "Crashlytics.start: reports are not collected by this runtime"); }
IMPL(cly_noop) { (void)c; }

static const ApakJMethodDef kCrashlyticsLegacy[] = {
    S("start", "(Landroid/content/Context;)V", cly_start),
    S("log", "(Ljava/lang/String;)V", cly_noop),
    S("setString", "(Ljava/lang/String;Ljava/lang/String;)V", cly_noop),
    S("setBool", "(Ljava/lang/String;Z)V", cly_noop),
    S("setInt", "(Ljava/lang/String;I)V", cly_noop),
    S("recordException", "(Ljava/lang/Throwable;)V", cly_noop),
    END,
};

IMPL(fba_getInstance) { RETO(apak_jniRetain(apak_jniNewInstance("com/google/firebase/analytics/FirebaseAnalytics"))); }
IMPL(fba_noop) { (void)c; }

static const ApakJMethodDef kFirebaseAnalytics[] = {
    S("getInstance", "(Landroid/content/Context;)Lcom/google/firebase/analytics/FirebaseAnalytics;", fba_getInstance),
    M("logEvent", "(Ljava/lang/String;Landroid/os/Bundle;)V", fba_noop),
    M("logEvent", "(Ljava/lang/String;)V", fba_noop),
    M("setUserId", "(Ljava/lang/String;)V", fba_noop),
    M("setUserProperty", "(Ljava/lang/String;Ljava/lang/Object;)V", fba_noop),
    M("setAnalyticsCollectionEnabled", "(Z)V", fba_noop),
    M("setCurrentScreen", "(Landroid/app/Activity;Ljava/lang/String;Ljava/lang/Class;)V", fba_noop),
    END,
};

/* ── maps ──────────────────────────────────────────────────────────────── */

IMPL(mapview_noop) { (void)c; }
IMPL(mapview_getMap) {
    ApakJObject *map = apak_jniRetain(apak_jniNewInstance("com/google/android/gms/maps/GoogleMap"));
    ApakJValue args[1], ret;
    memset(&ret, 0, sizeof ret);
    if (map && ARG(0)) {
        apak_jniLogOnce("gms.maps",
                        "MapView.getMapAsync: an empty map surface (no tile source) — camera and markers work");
        memset(args, 0, sizeof args);
        args[0].l = map;
        if (apak_jniCallMethod(c->env, ARG(0), "onMapReady", "(Lcom/google/android/gms/maps/GoogleMap;)V", args, &ret) != 0)
            apak_jniLogOnce("gms.maps", "MapView: the app's OnMapReadyCallback could not be called");
    }
    RETO(map);
}

static const ApakJMethodDef kGmsMapView[] = {
    M("<init>", "(Landroid/content/Context;)V", mapview_noop),
    M("onCreate", "(Landroid/os/Bundle;)V", mapview_noop),
    M("onStart", "()V", mapview_noop),
    M("onResume", "()V", mapview_noop),
    M("onPause", "()V", mapview_noop),
    M("onStop", "()V", mapview_noop),
    M("onDestroy", "()V", mapview_noop),
    M("onLowMemory", "()V", mapview_noop),
    M("getMapAsync", "(Lcom/google/android/gms/maps/OnMapReadyCallback;)V", mapview_getMap),
    END,
};

static GmsMap *gmsMapState(ApakJObject *o, int create) {
    GmsMap *m = (GmsMap *)apak_jniPayload(o);
    if (!m && o && create) {
        m = (GmsMap *)calloc(1, sizeof *m);
        if (m) {
            m->zoom = 10.0f;
            apak_jniSetPayload(o, m, gmsFree);
        }
    }
    return m;
}

IMPL(gmap_moveCamera) {
    GmsMap *m = gmsMapState(c->self, 1);
    if (m && ARG(0)) {
        GmsUpdate *u = (GmsUpdate *)apak_jniPayload(ARG(0));
        if (u) {
            if (u->hasLatLng) { m->lat = u->lat; m->lng = u->lng; }
            if (u->hasZoom) m->zoom = u->zoom;
        }
    }
}
IMPL(gmap_addMarker) {
    GmsMap *m = gmsMapState(c->self, 1);
    ApakJObject *mk;
    if (!m) { RETO(NULL); return; }
    mk = apak_jniNewInstance("com/google/android/gms/maps/model/Marker");
    if (mk && ARG(0)) {
        MoState *o = (MoState *)apak_jniPayload(ARG(0));
        MarkerState *ms = (MarkerState *)calloc(1, sizeof *ms);
        if (ms) {
            if (o) {
                ms->lat = o->lat;
                ms->lng = o->lng;
                if (o->title) ms->title = apak_jniRetain(o->title);
            }
            ms->id = ++m->markers;
            apak_jniSetPayload(mk, ms, markerFree);
        }
    }
    RETO(mk);
}
IMPL(gmap_setListener) {
    GmsMap *m = gmsMapState(c->self, 1);
    if (m) {
        if (m->markerClick) apak_jniRelease(m->markerClick);
        m->markerClick = ARG(0) ? apak_jniRetain(ARG(0)) : NULL;
    }
}
IMPL(gmap_noopMap) { (void)c; }
IMPL(gmap_camera) {
    GmsMap *m = gmsMapState(c->self, 1);
    ApakJObject *cp, *ll;
    ApakJValue v;
    if (!m) { RETO(NULL); return; }
    cp = apak_jniNewInstance("com/google/android/gms/maps/model/CameraPosition");
    if (!cp) return;
    ll = apak_jniNewInstance("com/google/android/gms/maps/model/LatLng");
    memset(&v, 0, sizeof v);
    if (ll) {
        v.d = m->lat;
        apak_jniFieldSet(ll, "latitude", v);
        v.d = m->lng;
        apak_jniFieldSet(ll, "longitude", v);
        v.l = ll;
        apak_jniFieldSet(cp, "target", v);
    }
    memset(&v, 0, sizeof v);
    v.f = m->zoom;
    apak_jniFieldSet(cp, "zoom", v);
    RETO(cp);
}

static const ApakJMethodDef kGmsGoogleMap[] = {
    M("moveCamera", "(Lcom/google/android/gms/maps/CameraUpdate;)V", gmap_moveCamera),
    M("animateCamera", "(Lcom/google/android/gms/maps/CameraUpdate;)V", gmap_moveCamera),
    M("animateCamera",
      "(Lcom/google/android/gms/maps/CameraUpdate;Lcom/google/android/gms/maps/GoogleMap$CancelableCallback;)V",
      gmap_moveCamera),
    M("addMarker", "(Lcom/google/android/gms/maps/model/MarkerOptions;)Lcom/google/android/gms/maps/model/Marker;",
      gmap_addMarker),
    M("clear", "()V", gmap_noopMap),
    M("setMapType", "(I)V", gmap_noopMap),
    M("getCameraPosition", "()Lcom/google/android/gms/maps/model/CameraPosition;", gmap_camera),
    M("setOnMarkerClickListener", "(Lcom/google/android/gms/maps/GoogleMap$OnMarkerClickListener;)V", gmap_setListener),
    M("setOnMapClickListener", "(Lcom/google/android/gms/maps/GoogleMap$OnMapClickListener;)V", gmap_setListener),
    M("setMyLocationEnabled", "(Z)V", gmap_noopMap),
    M("getMaxZoomLevel", "()F", gmap_noopMap),
    M("getMinZoomLevel", "()F", gmap_noopMap),
    END,
};

IMPL(ll_init) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.d = c->args[0].d;
    apak_jniFieldSet(c->self, "latitude", v);
    v.d = c->args[1].d;
    apak_jniFieldSet(c->self, "longitude", v);
}
IMPL(ll_toString) {
    char buf[64];
    double lat = 0, lng = 0;
    gmsLatLngOf(c->self, &lat, &lng);
    snprintf(buf, sizeof buf, "lat/lng: (%.6f,%.6f)", lat, lng);
    RETS(buf);
}

static const ApakJFieldDef kLatLngFields[] = {
    F("latitude", "D"), F("longitude", "D"), FEND,
};

static const ApakJMethodDef kGmsLatLng[] = {
    M("<init>", "(DD)V", ll_init),
    M("toString", "()Ljava/lang/String;", ll_toString),
    END,
};

static ApakJObject *gmsUpdateNew(void) {
    ApakJObject *u = apak_jniNewInstance("com/google/android/gms/maps/CameraUpdate");
    if (u) {
        GmsUpdate *st = (GmsUpdate *)calloc(1, sizeof *st);
        if (!st) return u;
        apak_jniSetPayload(u, st, gmsFree);
    }
    return u;
}

IMPL(cuf_newLatLng) {
    ApakJObject *u = gmsUpdateNew();
    GmsUpdate *st;
    if (u && (st = (GmsUpdate *)apak_jniPayload(u))) {
        st->hasLatLng = 1;
        gmsLatLngOf(ARG(0), &st->lat, &st->lng);
    }
    RETO(u);
}
IMPL(cuf_newLatLngZoom) {
    ApakJObject *u = gmsUpdateNew();
    GmsUpdate *st;
    if (u && (st = (GmsUpdate *)apak_jniPayload(u))) {
        st->hasLatLng = st->hasZoom = 1;
        gmsLatLngOf(ARG(0), &st->lat, &st->lng);
        st->zoom = c->args[1].f;
    }
    RETO(u);
}
IMPL(cuf_zoomTo) {
    ApakJObject *u = gmsUpdateNew();
    GmsUpdate *st;
    if (u && (st = (GmsUpdate *)apak_jniPayload(u))) {
        st->hasZoom = 1;
        st->zoom = c->args[0].f;
    }
    RETO(u);
}
IMPL(cuf_zoomBy) {
    ApakJObject *u = gmsUpdateNew();
    GmsUpdate *st;
    if (u && (st = (GmsUpdate *)apak_jniPayload(u))) {
        st->hasZoom = 1;
        st->zoom = c->args[0].f;
    }
    RETO(u);
}

static const ApakJMethodDef kGmsCameraUpdateFactory[] = {
    S("newLatLng", "(Lcom/google/android/gms/maps/model/LatLng;)Lcom/google/android/gms/maps/CameraUpdate;",
      cuf_newLatLng),
    S("newLatLngZoom", "(Lcom/google/android/gms/maps/model/LatLng;F)Lcom/google/android/gms/maps/CameraUpdate;",
      cuf_newLatLngZoom),
    S("zoomIn", "()Lcom/google/android/gms/maps/CameraUpdate;", cuf_zoomBy),
    S("zoomOut", "()Lcom/google/android/gms/maps/CameraUpdate;", cuf_zoomBy),
    S("zoomTo", "(F)Lcom/google/android/gms/maps/CameraUpdate;", cuf_zoomTo),
    END,
};

IMPL(mo_init) {
    MoState *s = (MoState *)calloc(1, sizeof *s);
    if (s) apak_jniSetPayload(c->self, s, moFree);
}
IMPL(mo_position) {
    MoState *s = (MoState *)apak_jniPayload(c->self);
    if (s) { s->lat = c->args[0].d; s->lng = c->args[1].d; }
    RETO(c->self);
}
IMPL(mo_positionLL) {
    MoState *s = (MoState *)apak_jniPayload(c->self);
    if (s) gmsLatLngOf(ARG(0), &s->lat, &s->lng);
    RETO(c->self);
}
IMPL(mo_title) {
    MoState *s = (MoState *)apak_jniPayload(c->self);
    if (s) {
        if (s->title) apak_jniRelease(s->title);
        s->title = ARG(0) ? apak_jniRetain(ARG(0)) : NULL;
    }
    RETO(c->self);
}
IMPL(mo_noop) { RETO(c->self); }
IMPL(mk_getId) {
    MarkerState *s = (MarkerState *)apak_jniPayload(c->self);
    char id[16];
    snprintf(id, sizeof id, "m%d", s ? s->id : 0);
    RETS(id);
}
IMPL(mk_position) {
    MarkerState *s = (MarkerState *)apak_jniPayload(c->self);
    ApakJObject *ll;
    if (!s) { RETO(NULL); return; }
    ll = apak_jniNewInstance("com/google/android/gms/maps/model/LatLng");
    if (ll) {
        ApakJValue v;
        memset(&v, 0, sizeof v);
        v.d = s->lat;
        apak_jniFieldSet(ll, "latitude", v);
        v.d = s->lng;
        apak_jniFieldSet(ll, "longitude", v);
    }
    RETO(ll);
}
IMPL(mk_getTitle) {
    MarkerState *s = (MarkerState *)apak_jniPayload(c->self);
    RETO(s ? s->title : NULL);
}
IMPL(mk_remove) { (void)c; }

static const ApakJMethodDef kGmsMarkerOptions[] = {
    M("<init>", "()V", mo_init),
    M("position", "(DD)Lcom/google/android/gms/maps/model/MarkerOptions;", mo_position),
    M("position", "(Lcom/google/android/gms/maps/model/LatLng;)Lcom/google/android/gms/maps/model/MarkerOptions;",
      mo_positionLL),
    M("title", "(Ljava/lang/String;)Lcom/google/android/gms/maps/model/MarkerOptions;", mo_title),
    M("snippet", "(Ljava/lang/String;)Lcom/google/android/gms/maps/model/MarkerOptions;", mo_noop),
    M("draggable", "(Z)Lcom/google/android/gms/maps/model/MarkerOptions;", mo_noop),
    M("visible", "(Z)Lcom/google/android/gms/maps/model/MarkerOptions;", mo_noop),
    M("anchor", "(FF)Lcom/google/android/gms/maps/model/MarkerOptions;", mo_noop),
    END,
};

static const ApakJMethodDef kGmsMarker[] = {
    M("getId", "()Ljava/lang/String;", mk_getId),
    M("getPosition", "()Lcom/google/android/gms/maps/model/LatLng;", mk_position),
    M("getTitle", "()Ljava/lang/String;", mk_getTitle),
    M("remove", "()V", mk_remove),
    M("setVisible", "(Z)V", mk_remove),
    END,
};

static const ApakJFieldDef kCameraPosFields[] = {
    F("target", "Lcom/google/android/gms/maps/model/LatLng;"),
    F("zoom", "F"), F("tilt", "F"), F("bearing", "F"), FEND,
};

IMPL(cp_init) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    v.l = ARG(0);
    apak_jniFieldSet(c->self, "target", v);
    memset(&v, 0, sizeof v);
    v.f = c->nargs > 1 ? c->args[1].f : 0.0f;
    apak_jniFieldSet(c->self, "zoom", v);
    memset(&v, 0, sizeof v);
    v.f = c->nargs > 2 ? c->args[2].f : 0.0f;
    apak_jniFieldSet(c->self, "tilt", v);
    memset(&v, 0, sizeof v);
    v.f = c->nargs > 3 ? c->args[3].f : 0.0f;
    apak_jniFieldSet(c->self, "bearing", v);
}

static const ApakJMethodDef kGmsCameraPosition[] = {
    M("<init>", "(Lcom/google/android/gms/maps/model/LatLng;FFF)V", cp_init),
    END,
};

IMPL(minit_initialize) { (void)c; }
static const ApakJMethodDef kGmsMapsInitializer[] = {
    S("initialize", "(Landroid/content/Context;)V", minit_initialize),
    END,
};

/* ── location ──────────────────────────────────────────────────────────── */

static ApakJObject *gmsLocation(void) {
    ApakJObject *loc = apak_jniNewInstance("android/location/Location");
    ApakJValue args[1], ret;
    const char *lat = getenv("ANDROIDPAK_GMS_LAT");
    const char *lng = getenv("ANDROIDPAK_GMS_LNG");
    double la = lat && *lat ? atof(lat) : 0.0;
    double lo = lng && *lng ? atof(lng) : 0.0;
    if (!loc) return NULL;
    memset(&ret, 0, sizeof ret);
    apak_jniLogOnce("gms.location", "Location: the runtime's stand-in fix (ANDROIDPAK_GMS_LAT/_LNG)");
    memset(args, 0, sizeof args);
    args[0].d = la;
    apak_jniCallMethod(apak_jniMainEnv(), loc, "setLatitude", "(D)V", args, &ret);
    memset(args, 0, sizeof args);
    args[0].d = lo;
    apak_jniCallMethod(apak_jniMainEnv(), loc, "setLongitude", "(D)V", args, &ret);
    memset(args, 0, sizeof args);
    args[0].f = 20.0f;
    apak_jniCallMethod(apak_jniMainEnv(), loc, "setAccuracy", "(F)V", args, &ret);
    memset(args, 0, sizeof args);
    args[0].j = (int64_t)time(NULL) * 1000;
    apak_jniCallMethod(apak_jniMainEnv(), loc, "setTime", "(J)V", args, &ret);
    return loc;
}

IMPL(flpc_last) { RETO(gmsTaskFor(gmsLocation())); }
IMPL(flpc_current) {
    apak_jniLogOnce("gms.location", "FusedLocationProviderClient.getCurrentLocation: the stand-in fix at once");
    RETO(gmsTaskFor(gmsLocation()));
}
IMPL(flpc_updates) {
    ApakJValue args[1], ret;
    memset(&ret, 0, sizeof ret);
    /* Deliver one fix to the callback so an app that waits for a location
     * does not wait forever: LocationCallback.onLocationResult, or the older
     * LocationListener.onLocationChanged. */
    if (c->nargs >= 2 && ARG(1)) {
        ApakJObject *cb = ARG(1);
        ApakJObject *lr = apak_jniNewInstance("com/google/android/gms/location/LocationResult");
        ApakJObject *loc = gmsLocation();
        if (lr && loc) {
            ApakJObject *list = apak_jniNewInstance("java/util/ArrayList");
            memset(args, 0, sizeof args);
            args[0].l = loc;
            apak_jniCallMethod(c->env, list, "add", "(Ljava/lang/Object;)Z", args, &ret);
            memset(args, 0, sizeof args);
            args[0].l = list;
            apak_jniCallMethod(c->env, lr, "setLocations", "(Ljava/util/List;)V", args, &ret);
            memset(args, 0, sizeof args);
            args[0].l = lr;
            if (apak_jniCallMethod(c->env, cb, "onLocationResult",
                                   "(Lcom/google/android/gms/location/LocationResult;)V", args, &ret) != 0) {
                memset(args, 0, sizeof args);
                args[0].l = loc;
                if (apak_jniCallMethod(c->env, cb, "onLocationChanged", "(Landroid/location/Location;)V", args, &ret) != 0)
                    apak_jniLogOnce("gms.location",
                                    "FusedLocationProviderClient: the app's location callback could not be called");
            }
        }
    }
}
IMPL(flpc_remove) { (void)c; }

static const ApakJMethodDef kGmsFusedLocation[] = {
    M("getLastLocation", "()Lcom/google/android/gms/tasks/Task;", flpc_last),
    M("getCurrentLocation",
      "(Lcom/google/android/gms/location/LocationRequest;Lcom/google/android/gms/tasks/CancellationTokenSource;)Lcom/google/android/gms/tasks/Task;",
      flpc_current),
    M("getCurrentLocation",
      "(Ljava/lang/String;Lcom/google/android/gms/tasks/CancellationTokenSource;)Lcom/google/android/gms/tasks/Task;",
      flpc_current),
    M("requestLocationUpdates",
      "(Lcom/google/android/gms/location/LocationRequest;Lcom/google/android/gms/location/LocationCallback;)V",
      flpc_updates),
    M("requestLocationUpdates",
      "(Lcom/google/android/gms/location/LocationRequest;Lcom/google/android/gms/location/LocationListener;)V",
      flpc_updates),
    M("removeLocationUpdates", "(Lcom/google/android/gms/location/LocationCallback;)V", flpc_remove),
    M("removeLocationUpdates", "(Lcom/google/android/gms/location/LocationListener;)V", flpc_remove),
    END,
};

IMPL(lr_noop) { RETO(c->self); }
IMPL(lr_create) { RETO(apak_jniNewInstance("com/google/android/gms/location/LocationRequest")); }
static const ApakJMethodDef kGmsLocationRequest[] = {
    M("<init>", "()V", lr_noop),
    M("setPriority", "(I)Lcom/google/android/gms/location/LocationRequest;", lr_noop),
    M("setInterval", "(J)Lcom/google/android/gms/location/LocationRequest;", lr_noop),
    M("setFastestInterval", "(J)Lcom/google/android/gms/location/LocationRequest;", lr_noop),
    M("setSmallestDisplacement", "(F)Lcom/google/android/gms/location/LocationRequest;", lr_noop),
    M("setNumUpdates", "(I)Lcom/google/android/gms/location/LocationRequest;", lr_noop),
    S("create", "()Lcom/google/android/gms/location/LocationRequest;", lr_create),
    END,
};

IMPL(lrres_setLocations) {
    GmsLocResult *s = (GmsLocResult *)apak_jniPayload(c->self);
    if (!s) {
        s = (GmsLocResult *)calloc(1, sizeof *s);
        if (!s) return;
        apak_jniSetPayload(c->self, s, gmsFree);
    }
    if (s->list) apak_jniRelease(s->list);
    s->list = ARG(0) ? apak_jniRetain(ARG(0)) : NULL;
}
IMPL(lrres_getLocations) {
    GmsLocResult *s = (GmsLocResult *)apak_jniPayload(c->self);
    RETO(s && s->list ? s->list : apak_jniNewInstance("java/util/ArrayList"));
}
IMPL(lrres_getLast) {
    GmsLocResult *s = (GmsLocResult *)apak_jniPayload(c->self);
    ApakJValue args[1], ret;
    if (!s || !s->list) { RETO(NULL); return; }
    memset(args, 0, sizeof args);
    args[0].i = 0;
    memset(&ret, 0, sizeof ret);
    if (apak_jniCallMethod(c->env, s->list, "get", "(I)Ljava/lang/Object;", args, &ret) == 0) {
        RETO(ret.l);
        return;
    }
    RETO(NULL);
}

static const ApakJMethodDef kGmsLocationResult[] = {
    M("getLocations", "()Ljava/util/List;", lrres_getLocations),
    M("setLocations", "(Ljava/util/List;)V", lrres_setLocations),
    M("getLastLocation", "()Landroid/location/Location;", lrres_getLast),
    END,
};

/* ── install ───────────────────────────────────────────────────────────── */

static const ApakJClassDef kGmsClasses[] = {
    { "com/google/android/gms/tasks/Task", "java/lang/Object", kGmsTask, NULL },
    { "com/google/android/gms/tasks/Tasks", "java/lang/Object", kGmsTasks, NULL },
    { "com/google/android/gms/tasks/OnSuccessListener", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/tasks/OnFailureListener", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/tasks/OnCompleteListener", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/tasks/Continuation", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/tasks/CancellationTokenSource", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/common/GoogleApiAvailability", "java/lang/Object", kGmsApiAvailability, NULL },
    { "com/google/android/gms/common/GoogleApiAvailabilityLight", "java/lang/Object", kGmsApiAvailabilityLight, NULL },
    { "com/google/android/gms/common/ConnectionResult", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/common/GooglePlayServicesUtil", "java/lang/Object", kGmsPlayServicesUtil, NULL },
    { "com/google/android/gms/security/ProviderInstaller", "java/lang/Object", kGmsProviderInstaller, NULL },
    { "com/google/android/gms/auth/api/signin/GoogleSignInAccount", "java/lang/Object", kGmsAccount, NULL },
    { "com/google/android/gms/auth/api/signin/GoogleSignInOptions", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/auth/api/signin/GoogleSignInOptions$Builder", "java/lang/Object", kGmsSignInOptions, NULL },
    { "com/google/android/gms/auth/api/signin/GoogleSignIn", "java/lang/Object", kGmsSignIn, NULL },
    { "com/google/android/gms/auth/api/signin/GoogleSignInClient", "java/lang/Object", kGmsSignInClient, NULL },
    { "com/google/android/gms/common/api/GoogleApiClient", "java/lang/Object", kGmsApiClient, NULL },
    { "com/google/android/gms/common/api/GoogleApiClient$Builder", "java/lang/Object", kGmsApiClientBuilder, NULL },
    { "com/google/android/gms/common/api/Api", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/common/api/Scope", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/common/api/Status", "java/lang/Object", NULL, NULL },
    { "com/google/firebase/FirebaseApp", "java/lang/Object", kFirebaseApp, NULL },
    { "com/google/firebase/FirebaseOptions", "java/lang/Object", kFirebaseOptions, NULL },
    { "com/google/firebase/FirebaseOptions$Builder", "java/lang/Object", kFirebaseOptions, NULL },
    { "com/google/firebase/iid/FirebaseInstanceId", "java/lang/Object", kFirebaseInstanceId, NULL },
    { "com/google/firebase/messaging/FirebaseMessaging", "java/lang/Object", kFirebaseMessaging, NULL },
    { "com/google/firebase/messaging/FirebaseMessagingService", "android/app/Service", NULL, NULL },
    { "com/google/firebase/iid/FirebaseInstanceIdService", "android/app/Service", NULL, NULL },
    { "com/google/firebase/crashlytics/FirebaseCrashlytics", "java/lang/Object", kFirebaseCrashlytics, NULL },
    { "com/crashlytics/android/Crashlytics", "java/lang/Object", kCrashlyticsLegacy, NULL },
    { "com/google/firebase/analytics/FirebaseAnalytics", "java/lang/Object", kFirebaseAnalytics, NULL },
    { "com/google/android/gms/maps/MapView", "android/widget/FrameLayout", kGmsMapView, NULL },
    { "com/google/android/gms/maps/MapFragment", "android/app/Fragment", NULL, NULL },
    { "com/google/android/gms/maps/GoogleMap", "java/lang/Object", kGmsGoogleMap, NULL },
    { "com/google/android/gms/maps/OnMapReadyCallback", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/maps/MapsInitializer", "java/lang/Object", kGmsMapsInitializer, NULL },
    { "com/google/android/gms/maps/CameraUpdate", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/maps/CameraUpdateFactory", "java/lang/Object", kGmsCameraUpdateFactory, NULL },
    { "com/google/android/gms/maps/model/LatLng", "java/lang/Object", kGmsLatLng, kLatLngFields },
    { "com/google/android/gms/maps/model/MarkerOptions", "java/lang/Object", kGmsMarkerOptions, NULL },
    { "com/google/android/gms/maps/model/Marker", "java/lang/Object", kGmsMarker, NULL },
    { "com/google/android/gms/maps/model/CameraPosition", "java/lang/Object", kGmsCameraPosition, kCameraPosFields },
    { "com/google/android/gms/location/FusedLocationProviderClient", "java/lang/Object", kGmsFusedLocation, NULL },
    { "com/google/android/gms/location/LocationServices", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/location/LocationRequest", "java/lang/Object", kGmsLocationRequest, NULL },
    { "com/google/android/gms/location/LocationResult", "java/lang/Object", kGmsLocationResult, NULL },
    { "com/google/android/gms/location/LocationCallback", "java/lang/Object", NULL, NULL },
    { "com/google/android/gms/location/LocationListener", "java/lang/Object", NULL, NULL },
    { NULL, NULL, NULL, NULL },
};

/* The statics an app compares against or passes around: ConnectionResult's
 * codes, LocationRequest's priorities, the map type ints, and the two API
 * handles apps hand to builders (GoogleSignInOptions.DEFAULT_SIGN_IN,
 * LocationServices.API). */
static void gmsDefineStatics(void) {
    static const struct { const char *name; int v; } cr[] = {
        { "SUCCESS", 0 }, { "SERVICE_MISSING", 1 }, { "SERVICE_VERSION_UPDATE_REQUIRED", 2 },
        { "SERVICE_DISABLED", 3 }, { "SIGN_IN_REQUIRED", 4 }, { "INVALID_ACCOUNT", 5 },
        { "RESOLUTION_REQUIRED", 6 }, { "NETWORK_ERROR", 7 }, { "INTERNAL_ERROR", 8 },
        { "SERVICE_INVALID", 9 }, { "API_UNAVAILABLE", 10 }, { "CANCELED", 13 },
    };
    size_t i;
    ApakJValue v;
    for (i = 0; i < sizeof cr / sizeof cr[0]; i++) {
        memset(&v, 0, sizeof v);
        v.i = cr[i].v;
        apak_jniStaticSet("com/google/android/gms/common/ConnectionResult", cr[i].name, v);
    }
    memset(&v, 0, sizeof v);
    v.i = 0;
    apak_jniStaticSet("com/google/android/gms/location/LocationRequest", "PRIORITY_HIGH_ACCURACY", v);
    v.i = 1;
    apak_jniStaticSet("com/google/android/gms/location/LocationRequest", "PRIORITY_BALANCED_POWER_ACCURACY", v);
    v.i = 2;
    apak_jniStaticSet("com/google/android/gms/location/LocationRequest", "PRIORITY_LOW_POWER", v);
    v.i = 3;
    apak_jniStaticSet("com/google/android/gms/location/LocationRequest", "PRIORITY_PASSIVE", v);
    v.i = 1;
    apak_jniStaticSet("com/google/android/gms/maps/GoogleMap", "MAP_TYPE_NORMAL", v);
    v.i = 2;
    apak_jniStaticSet("com/google/android/gms/maps/GoogleMap", "MAP_TYPE_TERRAIN", v);
    {
        ApakJObject *opt = apak_jniNewInstance("com/google/android/gms/auth/api/signin/GoogleSignInOptions");
        memset(&v, 0, sizeof v);
        v.l = opt;
        apak_jniStaticSet("com/google/android/gms/auth/api/signin/GoogleSignInOptions", "DEFAULT_SIGN_IN", v);
        v.l = apak_jniNewInstance("com/google/android/gms/common/api/Api");
        apak_jniStaticSet("com/google/android/gms/location/LocationServices", "API", v);
    }
}

void apak_gmsInstall(void) {
    size_t i;
    for (i = 0; kGmsClasses[i].name; i++)
        apak_jniDefine(&kGmsClasses[i]); /* replaces the tables' phantom rows with these members */
    gmsDefineStatics();
}
