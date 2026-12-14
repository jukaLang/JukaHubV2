/* listview_test.c — a ListView's rows come from the app's adapter.
 *
 * In Android a list is Java: ListView asks the adapter getCount() and
 * getView(), then places what it returns. Before this round a ListView was a
 * plain View in this runtime, so an app whose first screen is a list (notes,
 * settings, a feed) drew an empty rectangle. This test drives the new path
 * with no runner and no device:
 *
 *   1. a real ArrayAdapter over a java.util.List, inside a ListView: the
 *      rows are built, carry the items' text and fill the list;
 *   2. the list's own answers — getCount, getItemAtPosition, performItemClick
 *      with the app's OnItemClickListener — are the adapter's;
 *   3. notifyDataSetChanged after an add rebuilds the rows;
 *   4. a custom adapter class written in C (the shape an app's own adapter
 *      subclass has: getCount and getView interpreted from its own code) is
 *      called for every row;
 *   5. a long list scrolls: smoothScrollToPosition moves the first visible row.
 *
 * Every check prints PASS or FAIL, and the exit status is 0 only when all
 * of them passed.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "jni.h"

/* The runner and the activity bridge supply these; nothing here needs them. */
#include "actbridge.h"
void runner_requestExit(ActivityRunner *runner, int code) {
    (void)runner;
    (void)code;
}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}
/* The JNI View tree's measure/layout passes, exported by jnibase.c: the same
 * pair the runner calls for a screen's content view. */
void androidrt_jview_measure(void *v, int w, int h);
void androidrt_jview_layout(void *v, int l, int t, int r, int b);
int androidrt_activity_dispatchMotion(ApakJObject *ev);

static int failures;

static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}

/* Call a Java method the way an app (and jnibase.c's own code) does. */
static int call(ApakJObject *self, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(NULL, self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}

static const char *textOf(ApakJObject *o) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (!o || call(o, "getText", "()Ljava/lang/CharSequence;", NULL, &r) != 0) return NULL;
    return r.l ? apak_jniStringUtf((ApakJObject *)r.l) : NULL;
}

static ApakJObject *childAt(ApakJObject *list, int i) {
    ApakJValue a[1], r;
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].i = i;
    if (call(list, "getChildAt", "(I)Landroid/view/View;", a, &r) != 0) return NULL;
    return (ApakJObject *)r.l;
}

static int childCount(ApakJObject *list) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (call(list, "getChildCount", "()I", NULL, &r) != 0) return -1;
    return r.i;
}

static int intAnswer(ApakJObject *o, const char *name, const char *sig, ApakJValue *args) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (call(o, name, sig, args, &r) != 0) return -1000000;
    return (int)r.i;
}

/* ── the app's own adapter, in C: getCount and getView are its code ─── */
static int g_customViews;

static void t_noop(ApakJCall *c) { (void)c; }

static void t_getCount(ApakJCall *c) { c->ret.i = 2; }

static void t_getView(ApakJCall *c) {
    char buf[32];
    ApakJValue a[1];
    ApakJObject *tv, *s;
    int pos = (int)c->args[0].i;
    tv = apak_jniNewInstance("android/widget/TextView");
    if (!tv) return;
    snprintf(buf, sizeof buf, "custom %d", pos);
    s = apak_jniNewString(buf);
    memset(a, 0, sizeof a);
    a[0].l = s;
    call(tv, "setText", "(Ljava/lang/CharSequence;)V", a, NULL);
    g_customViews++;
    c->ret.l = tv;
}

static const ApakJMethodDef kCustomAdapter[] = {
    { "<init>", "()V", 0, t_noop },
    { "getCount", "()I", 0, t_getCount },
    { "getView", "(ILandroid/view/View;Landroid/view/ViewGroup;)Landroid/view/View;", 0, t_getView },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kCustomAdapterDef = {
    "com/example/list/TestAdapter", "android/widget/BaseAdapter", kCustomAdapter, NULL,
};

/* ── the app's OnItemClickListener ──────────────────────────────────── */
static int g_clickPos = -1;

static void t_onItemClick(ApakJCall *c) { g_clickPos = (int)c->args[2].i; }

static const ApakJMethodDef kClicker[] = {
    { "<init>", "()V", 0, t_noop },
    { "onItemClick", "(Landroid/widget/AdapterView;Landroid/view/View;IJ)V", 0, t_onItemClick },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kClickerDef = {
    "com/example/list/Clicker", "java/lang/Object", kClicker, NULL,
};

/* ── a row's own clickable child ────────────────────────────────────── */
static int g_viewClicks;

static void t_viewClick(ApakJCall *c) {
    (void)c;
    g_viewClicks++;
}

static const ApakJMethodDef kViewClicker[] = {
    { "<init>", "()V", 0, t_noop },
    { "onClick", "(Landroid/view/View;)V", 0, t_viewClick },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kViewClickerDef = {
    "com/example/list/ViewClicker", "java/lang/Object", kViewClicker, NULL,
};

/* An adapter whose row is a FrameLayout holding a Button with a click
 * listener: the shape a list row with a star, a checkbox or a delete button
 * has. Its getView builds the tree in code, as an app does. */
static void t_buttonGetCount(ApakJCall *c) { c->ret.i = 1; }

static void t_buttonGetView(ApakJCall *c) {
    ApakJValue a[1];
    ApakJObject *row, *button, *ctx, *listener, *label;
    (void)c;
    row = apak_jniNewInstance("android/widget/FrameLayout");
    button = apak_jniNewInstance("android/widget/Button");
    ctx = apak_jniNewInstance("android/content/Context");
    listener = apak_jniNewInstance("com/example/list/ViewClicker");
    label = apak_jniNewString("press");
    (void)ctx;
    if (!row || !button) return;
    memset(a, 0, sizeof a);
    a[0].l = label;
    call(button, "setText", "(Ljava/lang/CharSequence;)V", a, NULL);
    memset(a, 0, sizeof a);
    a[0].f = 20.0f;
    call(button, "setTextSize", "(F)V", a, NULL);
    memset(a, 0, sizeof a);
    a[0].l = listener;
    call(button, "setOnClickListener", "(Landroid/view/View$OnClickListener;)V", a, NULL);
    memset(a, 0, sizeof a);
    a[0].l = button;
    call(row, "addView", "(Landroid/view/View;)V", a, NULL);
    c->ret.l = row;
}

static const ApakJMethodDef kButtonAdapter[] = {
    { "<init>", "()V", 0, t_noop },
    { "getCount", "()I", 0, t_buttonGetCount },
    { "getView", "(ILandroid/view/View;Landroid/view/ViewGroup;)Landroid/view/View;", 0, t_buttonGetView },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kButtonAdapterDef = {
    "com/example/list/ButtonAdapter", "android/widget/BaseAdapter", kButtonAdapter, NULL,
};

/* A MotionEvent the runtime's own dispatch reads, the way the runner makes
 * one from the input queue. */
static ApakJObject *motion(int action, float x, float y) {
    ApakJObject *ev = apak_jniNewInstance("android/view/MotionEvent");
    ApakMotionEventData *d = calloc(1, sizeof *d);
    if (!ev || !d) {
        free(d);
        return NULL;
    }
    d->source = AINPUT_SOURCE_TOUCHSCREEN;
    d->action = action;
    d->axes[0] = x;
    d->axes[1] = y;
    apak_jniSetPayload(ev, d, free);
    return ev;
}

/* newItems builds a java.util.ArrayList of "prefix0" … "prefix<n-1>". */
static ApakJObject *newItems(const char *prefix, int n) {
    ApakJObject *items = apak_jniNewInstance("java/util/ArrayList");
    ApakJValue a[1];
    int i;
    if (!items) return NULL;
    for (i = 0; i < n; i++) {
        char buf[32];
        ApakJObject *s;
        snprintf(buf, sizeof buf, "%s%d", prefix, i);
        s = apak_jniNewString(buf);
        memset(a, 0, sizeof a);
        a[0].l = s;
        call(items, "add", "(Ljava/lang/Object;)Z", a, NULL);
    }
    return items;
}

static ApakJObject *newAdapter(ApakJObject *ctx, ApakJObject *items) {
    ApakJObject *a = apak_jniNewInstance("android/widget/ArrayAdapter");
    ApakJValue args[3];
    if (!a) return NULL;
    memset(args, 0, sizeof args);
    args[0].l = ctx;
    args[1].i = 0x01090003;   /* android.R.layout.simple_list_item_1 */
    args[2].l = items;
    call(a, "<init>", "(Landroid/content/Context;ILjava/util/List;)V", args, NULL);
    return a;
}

static void setAdapter(ApakJObject *list, ApakJObject *adapter) {
    ApakJValue a[1];
    memset(a, 0, sizeof a);
    a[0].l = adapter;
    call(list, "setAdapter", "(Landroid/widget/ListAdapter;)V", a, NULL);
}

int main(void) {
    static ApakJniConfig cfg;
    static char rootBuf[1024], filesBuf[1024], externalBuf[1024], obbBuf[1024], cacheBuf[1024];
    const char *root = getenv("JNISERVICES_ROOT");
    ApakJObject *ctx, *items, *adapter, *list, *listener;
    ApakJValue a[3], r;
    int n;

    setvbuf(stdout, NULL, _IONBF, 0);
    if (!root || !*root) root = "listview-data";

    cfg.packageName = "com.example.list";
    cfg.activityClass = "com.example.list.MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = "game.apk";
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 320;
    cfg.panelH = 480;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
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

    apak_jniInit(&cfg);
    apak_jniDefine(&kCustomAdapterDef);
    apak_jniDefine(&kClickerDef);
    apak_jniDefine(&kViewClickerDef);
    apak_jniDefine(&kButtonAdapterDef);
    check(apak_jniEnabled(), "the Java environment started", NULL);
    check(apak_jniFindClass("android/widget/ArrayAdapter") != NULL, "android.widget.ArrayAdapter exists", NULL);
    check(apak_jniFindClass("android/widget/ListView") != NULL, "android.widget.ListView exists", NULL);
    check(apak_jniFindClass("android/widget/AdapterView$OnItemClickListener") != NULL,
          "AdapterView.OnItemClickListener is a class", NULL);

    /* 1. A real ArrayAdapter inside a ListView: three rows, their own text. */
    ctx = apak_jniNewInstance("android/content/Context");
    items = newItems("item", 3);
    adapter = newAdapter(ctx, items);
    list = apak_jniNewInstance("android/widget/ListView");
    setAdapter(list, adapter);
    androidrt_jview_measure(list, 320, 480);
    androidrt_jview_layout(list, 0, 0, 320, 480);

    n = childCount(list);
    {
        char buf[120];
        snprintf(buf, sizeof buf, "%d children after the adapter was set", n);
        check(n == 3, "a ListView with a three-item adapter has three rows", buf);
    }
    {
        const char *t = textOf(childAt(list, 0));
        check(t && strcmp(t, "item0") == 0, "the first row carries the first item's text", t);
    }
    {
        const char *t = textOf(childAt(list, 2));
        check(t && strcmp(t, "item2") == 0, "the last row carries the last item's text", t);
    }
    check(intAnswer(list, "getCount", "()I", NULL) == 3, "ListView.getCount() is the adapter's count", NULL);
    {
        ApakJValue g[1];
        ApakJValue rr;
        memset(g, 0, sizeof g);
        memset(&rr, 0, sizeof rr);
        g[0].i = 1;
        check(call(list, "getItemAtPosition", "(I)Ljava/lang/Object;", g, &rr) == 0 &&
                  rr.l && strcmp(apak_jniStringUtf((ApakJObject *)rr.l), "item1") == 0,
              "getItemAtPosition(1) is the adapter's second item", NULL);
    }

    /* 2. A tap's item click runs the app's own listener, with the position. */
    listener = apak_jniNewInstance("com/example/list/Clicker");
    memset(a, 0, sizeof a);
    a[0].l = listener;
    call(list, "setOnItemClickListener", "(Landroid/widget/AdapterView$OnItemClickListener;)V", a, NULL);
    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    a[0].l = childAt(list, 1);
    a[1].i = 1;
    a[2].j = 1;
    check(call(list, "performItemClick", "(Landroid/view/View;IJ)Z", a, &r) == 0 && r.z,
          "performItemClick runs", NULL);
    check(g_clickPos == 1, "the app's OnItemClickListener got position 1", NULL);

    /* 2b. A real touch, through the runtime's own input dispatch: a DOWN and
     * UP that do not move press the row under the finger and run the app's
     * listener with that row's position. */
    {
        ApakJObject *down = apak_jniNewInstance("android/view/MotionEvent");
        ApakJObject *up = apak_jniNewInstance("android/view/MotionEvent");
        ApakMotionEventData *dd = calloc(1, sizeof *dd);
        ApakMotionEventData *du = calloc(1, sizeof *du);
        int handledDown = 0, handledUp = 0;
        g_clickPos = -1;
        if (dd && du && down && up) {
            dd->source = AINPUT_SOURCE_TOUCHSCREEN;
            dd->action = AMOTION_EVENT_ACTION_DOWN;
            dd->axes[0] = 10.0f;
            dd->axes[1] = 10.0f;
            *du = *dd;
            du->action = AMOTION_EVENT_ACTION_UP;
            apak_jniSetPayload(down, dd, free);
            apak_jniSetPayload(up, du, free);
            handledDown = androidrt_activity_dispatchMotion(down);
            handledUp = androidrt_activity_dispatchMotion(up);
        }
        check(handledDown && handledUp, "a tap on a list is consumed by the list", NULL);
        check(g_clickPos == 0, "the tap ran the app's listener for the row under it", NULL);
    }

    /* 2c. A row's own clickable child takes the tap, not the list: a star, a
     * checkbox or a delete button inside a row must still get the event. This
     * runtime's own View dispatch delivers it (there is no content view in
     * this test to drive that half), so what is checked here is the list's
     * half: the DOWN and the UP are left alone, and no item click runs. */
    {
        ApakJObject *rowList = apak_jniNewInstance("android/widget/ListView");
        ApakJObject *ev;
        int down = 1, up = 1;
        g_viewClicks = 0;
        g_clickPos = -1;
        setAdapter(rowList, apak_jniNewInstance("com/example/list/ButtonAdapter"));
        memset(a, 0, sizeof a);
        a[0].l = listener;
        call(rowList, "setOnItemClickListener", "(Landroid/widget/AdapterView$OnItemClickListener;)V", a, NULL);
        androidrt_jview_measure(rowList, 320, 480);
        androidrt_jview_layout(rowList, 0, 0, 320, 480);
        ev = motion(AMOTION_EVENT_ACTION_DOWN, 10.0f, 10.0f);
        if (ev) down = androidrt_activity_dispatchMotion(ev);
        ev = motion(AMOTION_EVENT_ACTION_UP, 10.0f, 10.0f);
        if (ev) up = androidrt_activity_dispatchMotion(ev);
        check(!down && !up, "the list leaves a row's own button the tap", NULL);
        check(g_clickPos == -1, "the list's item listener did not take it", NULL);
    }

    /* 3. notifyDataSetChanged after an add rebuilds the rows, and insert puts
     * the object at the index ArrayAdapter.insert(object, index) names. */
    {
        ApakJObject *s = apak_jniNewString("item3");
        ApakJObject *ins = apak_jniNewString("inserted");
        ApakJValue ia[2], ir, gi[1];
        memset(a, 0, sizeof a);
        a[0].l = s;
        call(adapter, "add", "(Ljava/lang/Object;)V", a, NULL);
        call(adapter, "notifyDataSetChanged", "()V", NULL, NULL);
        androidrt_jview_measure(list, 320, 480);
        androidrt_jview_layout(list, 0, 0, 320, 480);
        n = childCount(list);
        check(n == 4, "notifyDataSetChanged put the added item on screen", NULL);
        check(intAnswer(list, "getCount", "()I", NULL) == 4, "the list's count followed the adapter", NULL);
        memset(ia, 0, sizeof ia);
        memset(&ir, 0, sizeof ir);
        ia[0].l = ins;
        ia[1].i = 0;
        call(adapter, "insert", "(Ljava/lang/Object;I)V", ia, NULL);
        check(intAnswer(adapter, "getCount", "()I", NULL) == 5, "insert added one item", NULL);
        memset(gi, 0, sizeof gi);
        gi[0].i = 0;
        check(call(adapter, "getItem", "(I)Ljava/lang/Object;", gi, &ir) == 0 && ir.l &&
                  strcmp(apak_jniStringUtf((ApakJObject *)ir.l), "inserted") == 0,
              "insert put its object at the index it was given", NULL);
    }

    /* 3b. setSelection before the first measure still lands, which is what an
     * app does in onCreate. */
    {
        ApakJObject *many = newItems("sel", 20);
        ApakJObject *selList = apak_jniNewInstance("android/widget/ListView");
        ApakJValue p[1];
        setAdapter(selList, newAdapter(ctx, many));
        memset(p, 0, sizeof p);
        p[0].i = 10;
        call(selList, "setSelection", "(I)V", p, NULL);
        androidrt_jview_measure(selList, 320, 120);
        androidrt_jview_layout(selList, 0, 0, 320, 120);
        check(intAnswer(selList, "getFirstVisiblePosition", "()I", NULL) > 0,
              "setSelection before the first layout still scrolls", NULL);
    }

    /* 3c. A drag scrolls: DOWN then MOVE up the list, without an item click. */
    {
        ApakJObject *many = newItems("drag", 20);
        ApakJObject *dragList = apak_jniNewInstance("android/widget/ListView");
        ApakJObject *ev;
        int first;
        g_clickPos = -1;
        setAdapter(dragList, newAdapter(ctx, many));
        androidrt_jview_measure(dragList, 320, 120);
        androidrt_jview_layout(dragList, 0, 0, 320, 120);
        ev = motion(AMOTION_EVENT_ACTION_DOWN, 10.0f, 100.0f);
        if (ev) androidrt_activity_dispatchMotion(ev);
        ev = motion(AMOTION_EVENT_ACTION_MOVE, 10.0f, 10.0f);
        if (ev) androidrt_activity_dispatchMotion(ev);
        ev = motion(AMOTION_EVENT_ACTION_UP, 10.0f, 10.0f);
        if (ev) androidrt_activity_dispatchMotion(ev);
        androidrt_jview_measure(dragList, 320, 120);
        androidrt_jview_layout(dragList, 0, 0, 320, 120);
        first = intAnswer(dragList, "getFirstVisiblePosition", "()I", NULL);
        check(first > 0, "a drag scrolls the list", NULL);
        check(g_clickPos == -1, "the drag did not also press a row", NULL);
    }

    /* 4. A custom adapter class: getCount/getView are the app's own code. */
    {
        ApakJObject *custom = apak_jniNewInstance("com/example/list/TestAdapter");
        ApakJObject *l2 = apak_jniNewInstance("android/widget/ListView");
        const char *t;
        g_customViews = 0;
        setAdapter(l2, custom);
        androidrt_jview_measure(l2, 320, 480);
        androidrt_jview_layout(l2, 0, 0, 320, 480);
        check(childCount(l2) == 2, "the custom adapter's two rows exist", NULL);
        t = textOf(childAt(l2, 0));
        check(t && strcmp(t, "custom 0") == 0, "the first custom row is the view its getView built", t);
        t = textOf(childAt(l2, 1));
        check(t && strcmp(t, "custom 1") == 0, "the second custom row too", t);
        check(g_customViews == 2, "getView was called once per row", NULL);
    }

    /* 5. A long list scrolls: the first visible row moves with the position. */
    {
        ApakJObject *many = newItems("row", 20);
        ApakJObject *longList = apak_jniNewInstance("android/widget/ListView");
        ApakJValue p[1];
        int first;
        setAdapter(longList, newAdapter(ctx, many));
        androidrt_jview_measure(longList, 320, 120);
        androidrt_jview_layout(longList, 0, 0, 320, 120);
        first = intAnswer(longList, "getFirstVisiblePosition", "()I", NULL);
        check(first == 0, "an unscrolled list starts at position 0", NULL);
        memset(p, 0, sizeof p);
        p[0].i = 10;
        call(longList, "smoothScrollToPosition", "(I)V", p, NULL);
        androidrt_jview_measure(longList, 320, 120);
        androidrt_jview_layout(longList, 0, 0, 320, 120);
        first = intAnswer(longList, "getFirstVisiblePosition", "()I", NULL);
        {
            char buf[80];
            snprintf(buf, sizeof buf, "first visible position is %d", first);
            check(first > 0, "smoothScrollToPosition(10) moved the visible rows", buf);
        }
    }

    if (failures == 0) printf("SUCCESS: every ListView check passed\n");
    else printf("FAILED: %d ListView check(s)\n", failures);
    return failures == 0 ? 0 : 1;
}
