/* typeassign_test.c — instanceof against the runtime's own interfaces.
 *
 * Java puts an interface beside a class's superclass, not in its chain:
 * HashSet's superclasses are AbstractSet → AbstractCollection → Collection →
 * Object, so `x instanceof java.util.Set` cannot be answered by walking them.
 * The runtime keeps the interfaces a class implements in a list of its own
 * (`kBaseIfaces` in src/jnibase.c, attached by apak_jniDefineBaseIfaces), and
 * this test is the proof that the answers are Java's: true for every interface
 * a value really implements (directly, through another interface, or through a
 * superclass), false for the ones it does not — an app that branches on
 * `instanceof Set`/`Map`/`Collection` takes the right path, and one that asks
 * `instanceof List` about a HashMap still takes the wrong one only if it
 * should.
 *
 * `apak_jniIsInstance` is the same function the DEX's `instance-of` and
 * `check-cast` reach (dexvm.c calls jniIsA for both), so this covers the
 * runtime's internal assignability path as well as the JNI IsInstanceOf one.
 *
 * Usage: typeassign_test   (working directory for the empty data folder)
 */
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

static int failures;

static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}

/* Yes/no for one object against one class or interface name, with the label
 * and the answer in the failure line so a wrong matrix entry is readable. */
static int isA(ApakJObject *o, const char *cls) { return apak_jniIsInstance(o, cls); }
static void checkIs(ApakJObject *o, const char *cls, int want, const char *what) {
    int got = isA(o, cls);
    char detail[200];
    snprintf(detail, sizeof detail, "%s answered %s, wanted %s", cls, got ? "true" : "false",
             want ? "true" : "false");
    check(got == want, what, detail);
}

int main(void) {
    static ApakJniConfig cfg;
    ApakJObject *set, *map, *list, *linked, *treeMap, *treeSet, *str, *sb, *num, *obj;

    setvbuf(stdout, NULL, _IONBF, 0);

    cfg.packageName = "com.example.typeassign";
    cfg.activityClass = "com.example.typeassign.Main";
    cfg.versionName = "1.0";
    cfg.apkPath = "typeassign.apk"; /* absent: no DEX, no resources */
    cfg.stagedRoot = ".";
    cfg.dataRoot = "typeassign-data";
    cfg.filesDir = "typeassign-data/files";
    cfg.externalDir = "typeassign-data/external";
    cfg.cacheDir = "typeassign-data/cache";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 320;
    cfg.panelH = 240;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
    apak_jniInit(&cfg);

    check(apak_jniEnabled(), "the Java environment started", NULL);

    /* The objects an app builds and then tests before it uses them. */
    set = apak_jniNewInstance("java/util/HashSet");
    map = apak_jniNewInstance("java/util/HashMap");
    list = apak_jniNewInstance("java/util/ArrayList");
    linked = apak_jniNewInstance("java/util/LinkedList");
    treeMap = apak_jniNewInstance("java/util/TreeMap");
    treeSet = apak_jniNewInstance("java/util/TreeSet");
    str = apak_jniNewString("hello");
    sb = apak_jniNewInstance("java/lang/StringBuilder");
    num = apak_jniNewInstance("java/lang/Integer");
    obj = apak_jniNewInstance("java/lang/Object");
    check(set && map && list && linked && treeMap && treeSet && str && sb && num && obj,
          "the runtime builds the objects an app branches on", NULL);
    if (!set || !map || !list) return 1;

    /* ── the four interfaces an app really asks about ─────────────────── */
    checkIs(set, "java/util/Set", 1, "a HashSet is a java.util.Set");
    checkIs(map, "java/util/Map", 1, "a HashMap is a java.util.Map");
    checkIs(list, "java/util/List", 1, "an ArrayList is a java.util.List");
    checkIs(set, "java/util/Collection", 1, "and a HashSet is a Collection (through Set)");
    checkIs(map, "java/util/Collection", 0, "a HashMap is not a Collection");
    checkIs(set, "java/lang/Iterable", 1, "and reaches Iterable through Collection");
    checkIs(list, "java/lang/Iterable", 1, "so does an ArrayList");

    /* ── the interfaces of the other concrete classes ────────────────── */
    checkIs(linked, "java/util/List", 1, "a LinkedList is a List");
    checkIs(linked, "java/util/Deque", 1, "and a Deque");
    checkIs(linked, "java/util/Queue", 1, "which is a Queue (through Deque)");
    checkIs(linked, "java/util/Collection", 1, "and a Collection");
    checkIs(set, "java/io/Serializable", 1, "a HashSet is Serializable");
    checkIs(map, "java/io/Serializable", 1, "so is a HashMap");
    checkIs(list, "java/io/Serializable", 1, "and an ArrayList");
    checkIs(list, "java/lang/Cloneable", 1, "an ArrayList is Cloneable");
    checkIs(list, "java/util/RandomAccess", 1, "and gives random access");
    /* LinkedList's real superclass chain: AbstractSequentialList → AbstractList
     * → AbstractCollection → Collection, so a cast to an abstract collection
     * works as it does in Java. */
    checkIs(linked, "java/util/AbstractSequentialList", 1, "a LinkedList is an AbstractSequentialList");
    checkIs(linked, "java/util/AbstractList", 1, "and an AbstractList (through its superclass)");
    checkIs(linked, "java/util/AbstractCollection", 1, "and an AbstractCollection");
    checkIs(treeMap, "java/util/SortedMap", 1, "a TreeMap is a SortedMap");
    checkIs(treeMap, "java/util/NavigableMap", 1, "and a NavigableMap (through SortedMap)");
    checkIs(treeMap, "java/util/Map", 1, "and still a Map");
    checkIs(treeSet, "java/util/NavigableSet", 1, "a TreeSet is a NavigableSet");
    checkIs(treeSet, "java/util/Set", 1, "which is a Set (through SortedSet)");
    checkIs(str, "java/lang/CharSequence", 1, "a String is a CharSequence");
    checkIs(str, "java/lang/Comparable", 1, "and Comparable");
    checkIs(sb, "java/lang/CharSequence", 1, "a StringBuilder is a CharSequence too");
    checkIs(num, "java/lang/Comparable", 1, "an Integer is Comparable");
    checkIs(num, "java/lang/Number", 1, "and a Number, through its superclass");

    /* ── and false for everything it is not ─────────────────────────── */
    checkIs(set, "java/util/List", 0, "a HashSet is not a List");
    checkIs(set, "java/util/Map", 0, "nor a Map");
    checkIs(set, "java/util/Runnable", 0, "nor a Runnable");
    checkIs(set, "java/lang/String", 0, "nor a String");
    checkIs(map, "java/util/Set", 0, "a HashMap is not a Set");
    checkIs(map, "java/util/List", 0, "nor a List");
    checkIs(map, "java/util/Deque", 0, "nor a Deque");
    checkIs(list, "java/util/Set", 0, "an ArrayList is not a Set");
    checkIs(list, "java/util/Map", 0, "nor a Map");
    checkIs(str, "java/util/List", 0, "a String is not a List");
    checkIs(num, "java/lang/String", 0, "an Integer is not a String");
    checkIs(num, "java/lang/Long", 0, "and not a Long");
    checkIs(obj, "java/lang/CharSequence", 0, "a plain Object is not a CharSequence");
    check(apak_jniIsInstance(NULL, "java/lang/Object") == 0, "and null is an instance of nothing", NULL);

    /* ── the superclass answers a plain cast still needs ─────────────── */
    checkIs(map, "java/util/AbstractMap", 1, "a HashMap is still an AbstractMap");
    checkIs(list, "java/util/AbstractList", 1, "an ArrayList is still an AbstractList");
    checkIs(set, "java/lang/Object", 1, "and every one of them is an Object");
    checkIs(apak_jniNewInstance("java/util/LinkedHashMap"), "java/util/HashMap", 1,
            "a LinkedHashMap keeps HashMap in its superclass chain");

    /* ── the runtime's parcelables: what a saved state is written with ─── */
    {
        ApakJObject *bundle = apak_jniNewInstance("android/os/Bundle");
        ApakJObject *parcel = apak_jniNewInstance("android/os/Parcel");
        ApakJObject *intent = apak_jniNewInstance("android/content/Intent");
        ApakJObject *bitmap = apak_jniNewInstance("android/graphics/Bitmap");
        ApakJObject *rect = apak_jniNewInstance("android/graphics/Rect");
        ApakJObject *uri = apak_jniNewInstance("android/net/Uri");

        check(bundle && parcel && intent && bitmap && rect && uri,
              "the runtime builds the objects a saved state is carried in", NULL);
        checkIs(bundle, "android/os/Parcelable", 1, "a Bundle is a Parcelable");
        checkIs(bundle, "java/lang/Cloneable", 1, "and Cloneable, as Bundle is");
        checkIs(bundle, "java/util/Map$Entry", 0, "a Bundle is not a Map.Entry");
        checkIs(bundle, "java/util/Set", 0, "nor a Set");
        checkIs(bundle, "java/util/List", 0, "nor a List");
        checkIs(bundle, "java/lang/CharSequence", 0, "nor a CharSequence");
        checkIs(bundle, "java/util/Iterator", 0, "nor an Iterator");
        /* Java's Parcel is not a Parcelable: it parcels other objects and
         * nothing parcels it. Answering true would send an app down a path
         * that calls writeToParcel on something that has none. */
        checkIs(parcel, "android/os/Parcelable", 0,
                "a Parcel is not a Parcelable, as in Android (it parcels, it is not parcelled)");
        checkIs(parcel, "java/util/Map$Entry", 0, "a Parcel is not a Map.Entry either");
        checkIs(intent, "android/os/Parcelable", 1, "an Intent is a Parcelable");
        checkIs(intent, "java/lang/Cloneable", 1, "and Cloneable");
        checkIs(intent, "java/util/Map", 0, "an Intent is not a Map");
        checkIs(bitmap, "android/os/Parcelable", 1, "a Bitmap is a Parcelable");
        checkIs(rect, "android/os/Parcelable", 1, "a Rect is a Parcelable");
        checkIs(uri, "android/os/Parcelable", 1, "a Uri is a Parcelable");
        checkIs(uri, "java/lang/Comparable", 1, "and Comparable");
        checkIs(uri, "java/lang/CharSequence", 0, "but not a CharSequence");
        checkIs(map, "android/os/Parcelable", 0, "a HashMap is not a Parcelable");
        checkIs(str, "java/util/Map$Entry", 0, "a String is not a Map.Entry");
    }

    /* ── map entries: what entrySet() and its iterator hand out ─────────── */
    {
        ApakJObject *entries = NULL, *it = NULL, *entry = NULL, *key = NULL, *val = NULL;
        ApakJObject *keyIt = NULL, *keyOnly = NULL;
        ApakJValue a[2], r;

        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("a");
        a[1].l = apak_jniNewInstance("java/lang/Integer");
        apak_jniCallMethod(apak_jniMainEnv(), map, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;",
                           a, &r);

        memset(&r, 0, sizeof r);
        if (apak_jniCallMethod(apak_jniMainEnv(), map, "entrySet", "()Ljava/util/Set;", NULL, &r) == 0)
            entries = (ApakJObject *)r.l;
        checkIs(entries, "java/util/Set", 1, "a HashMap's entrySet() is a Set");
        checkIs(entries, "java/util/Collection", 1, "and a Collection");
        checkIs(entries, "java/util/Map$Entry", 0, "but not a Map.Entry");

        memset(&r, 0, sizeof r);
        if (entries && apak_jniCallMethod(apak_jniMainEnv(), entries, "iterator", "()Ljava/util/Iterator;", NULL, &r) == 0)
            it = (ApakJObject *)r.l;
        checkIs(it, "java/util/Iterator", 1, "its iterator is a java.util.Iterator");
        checkIs(it, "java/util/Map$Entry", 0, "and not a Map.Entry");

        memset(&r, 0, sizeof r);
        if (it && apak_jniCallMethod(apak_jniMainEnv(), it, "next", "()Ljava/lang/Object;", NULL, &r) == 0)
            entry = (ApakJObject *)r.l;
        checkIs(entry, "java/util/Map$Entry", 1, "an entry from entrySet().iterator() is a java.util.Map$Entry");
        checkIs(entry, "java/io/Serializable", 1, "and Serializable, as AbstractMap.SimpleEntry is");
        checkIs(entry, "java/util/Collection", 0, "an entry is not a Collection");
        checkIs(entry, "java/util/Set", 0, "nor a Set");
        checkIs(entry, "java/lang/String", 0, "nor a String");

        /* the entry still behaves as the entry it claims to be */
        memset(&r, 0, sizeof r);
        if (entry && apak_jniCallMethod(apak_jniMainEnv(), entry, "getKey", "()Ljava/lang/Object;", NULL, &r) == 0)
            key = (ApakJObject *)r.l;
        memset(&r, 0, sizeof r);
        if (entry && apak_jniCallMethod(apak_jniMainEnv(), entry, "getValue", "()Ljava/lang/Object;", NULL, &r) == 0)
            val = (ApakJObject *)r.l;
        check(key && val && apak_jniIsInstance(key, "java/lang/String") &&
                  strcmp(apak_jniStringUtf(key), "a") == 0 && apak_jniIsInstance(val, "java/lang/Integer"),
              "and getKey()/getValue() still answer with the key and value that were put", NULL);

        /* the key set's iterator hands out keys, which are not entries */
        memset(&r, 0, sizeof r);
        if (apak_jniCallMethod(apak_jniMainEnv(), map, "keySet", "()Ljava/util/Set;", NULL, &r) == 0 && r.l)
            entries = (ApakJObject *)r.l;
        checkIs(entries, "java/util/Set", 1, "keySet() is a Set too");
        memset(&r, 0, sizeof r);
        if (entries && apak_jniCallMethod(apak_jniMainEnv(), entries, "iterator", "()Ljava/util/Iterator;", NULL, &r) == 0)
            keyIt = (ApakJObject *)r.l;
        checkIs(keyIt, "java/util/Iterator", 1, "whose iterator is an Iterator");
        memset(&r, 0, sizeof r);
        if (keyIt && apak_jniCallMethod(apak_jniMainEnv(), keyIt, "next", "()Ljava/lang/Object;", NULL, &r) == 0)
            keyOnly = (ApakJObject *)r.l;
        check(keyOnly && apak_jniIsInstance(keyOnly, "java/lang/String") &&
                  !apak_jniIsInstance(keyOnly, "java/util/Map$Entry"),
              "and its next() is the String key, not a Map.Entry", NULL);
    }

    /* ── the streams an app closes, and the one iterator that had no parent ── */
    {
        ApakJObject *baos = apak_jniNewInstance("java/io/ByteArrayOutputStream");
        ApakJObject *writer = apak_jniNewInstance("java/io/StringWriter");
        ApakJObject *file = apak_jniNewInstance("java/io/File");
        ApakJObject *cow = apak_jniNewInstance("java/util/concurrent/CopyOnWriteArrayList");
        ApakJValue r;

        checkIs(baos, "java/io/Closeable", 1, "an output stream is Closeable");
        checkIs(baos, "java/io/Flushable", 1, "and Flushable");
        checkIs(baos, "java/lang/AutoCloseable", 1, "and an AutoCloseable, through Closeable");
        checkIs(baos, "android/os/Parcelable", 0, "but not a Parcelable");
        checkIs(writer, "java/lang/Appendable", 1, "a Writer is an Appendable");
        checkIs(file, "java/lang/Comparable", 1, "a File is Comparable");
        memset(&r, 0, sizeof r);
        if (apak_jniCallMethod(apak_jniMainEnv(), cow, "iterator", "()Ljava/util/Iterator;", NULL, &r) == 0)
            checkIs((ApakJObject *)r.l, "java/util/Iterator", 1,
                    "a copy-on-write list's iterator is an Iterator too");
    }

    /* ── array covariance: String[] is a CharSequence[] and an Enum[] ──────── */
    {
        ApakJObject *strs = apak_jniNewArray('L', 2, "java/lang/String");
        ApakJObject *ints = apak_jniNewArray('L', 2, "java/lang/Integer");
        ApakJObject *prims = apak_jniNewArray('I', 2, NULL);
        ApakJObject *tables = apak_jniNewArray('L', 2, "[Ljava/lang/String;");
        ApakJObject *objArr = apak_jniNewArray('L', 2, "java/lang/Object");

        check(strs && ints && prims && tables && objArr, "the array objects are built", NULL);
        checkIs(strs, "[Ljava/lang/Object;", 1, "a String[] is an Object[]");
        checkIs(strs, "[Ljava/lang/CharSequence;", 1, "and a CharSequence[] (array covariance)");
        checkIs(strs, "[Ljava/lang/String;", 1, "and still a String[]");
        checkIs(strs, "[Ljava/lang/Integer;", 0, "but not an Integer[]");
        checkIs(strs, "java/lang/Cloneable", 1, "and a String[] is Cloneable");
        checkIs(strs, "java/io/Serializable", 1, "and Serializable");
        checkIs(ints, "[Ljava/lang/Number;", 1, "an Integer[] is a Number[]");
        checkIs(ints, "[Ljava/lang/CharSequence;", 0, "but not a CharSequence[]");
        checkIs(prims, "[I", 1, "an int[] is still an int[]");
        checkIs(prims, "[Ljava/lang/Object;", 0, "but not an Object[] (a primitive array is only Cloneable/Serializable)");
        checkIs(prims, "java/lang/Cloneable", 1, "an int[] is Cloneable");
        checkIs(tables, "[Ljava/lang/Object;", 1, "a String[][] is an Object[]");
        checkIs(tables, "[[Ljava/lang/String;", 1, "and a String[][]");
        checkIs(tables, "[[Ljava/lang/CharSequence;", 1, "and a CharSequence[][] (covariant in the component)");
        checkIs(objArr, "[Ljava/lang/String;", 0, "an Object[] is not a String[]");
    }

    printf("%s: %d check%s failed\n", failures ? "FAILURE" : "SUCCESS", failures, failures == 1 ? "" : "s");
    return failures ? 1 : 0;
}
