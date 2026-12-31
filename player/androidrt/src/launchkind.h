/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* launchkind.h — what kind of entry the manifest's activity has, decided from
 * the APK's own DEX rather than from a class list.
 *
 * The runner needs this before it starts anything: a NativeActivity, a
 * GameActivity and an SDLActivity each have a native entry point, and a plain
 * framework Activity has none — its `onCreate` is bytecode that calls
 * `initialize(...)`, which the DEX interpreter (dexvm.c) can run as Tier 2.
 * Deciding it up front is still the difference between "drive the native
 * entry", "interpret the Java startup" and a process that waits for a native
 * main nobody will ever call (Shattered Pixel Dungeon's libGDX launcher used
 * to idle exactly that way).
 *
 * The superclass lookup is injected so the decision is testable without an
 * APK: the runner passes the DEX index, tests pass a table.
 */
#ifndef APAK_LAUNCHKIND_H
#define APAK_LAUNCHKIND_H

/* 1 when `cls` is known and its superclass name is written to `*superName`
 * (JNI form, "a/b/C"). 0 when the class is not in the APK. */
typedef int (*ApakSuperOf)(const char *cls, const char **superName);

enum {
    APAK_LAUNCH_NATIVE = 0,   /* android.app.NativeActivity, or unknown */
    APAK_LAUNCH_GAMEACTIVITY = 1, /* (a subclass of) androidx GameActivity */
    APAK_LAUNCH_JAVA_ONLY = 2, /* a framework Activity with nothing native between */
    /* (a subclass of) org.libsdl.app.SDLActivity: SDL2's Java activity is the
     * only caller of the game's SDL_main, and this runtime plays that part
     * itself (sdlrun.c) instead of refusing the APK. */
    APAK_LAUNCH_SDL2 = 3,
    /* com.yoyogames.runner.RunnerActivity: a Java shell whose native
     * libyoyo.so exports RunnerJNILib's natives. The runtime calls those
     * directly (gamerunner.c), not the shell's bytecode. */
    APAK_LAUNCH_GAMEMAKER = 4,
    /* A Godot game: its Java shell drives libgodot_android.so's GodotLib
     * natives, and the runtime plays that shell in C (godotrun.c). */
    APAK_LAUNCH_GODOT = 5
};

/* `activity` is the manifest's activity in either spelling ("a.b.C" or
 * "a/b/C"). Returns one of the constants above. */
int apak_launchKind(const char *activity, ApakSuperOf superOf);

/* The DEX walk can only see the activity's superclass chain. A Java activity
 * that is not an SDLActivity subclass can still be a shell around SDL2: the
 * APK carries SDL (and its Java classes) itself and exports SDL_main from its
 * own library, so the Java side only ever called nativeRunMain. Minetest is
 * that shape (net.minetest.minetest.MainActivity + libluanti.so exporting
 * SDL_main). `dexKind` is apak_launchKind's answer and `libraryExportsSdlMain`
 * says whether the main library exports SDL_main; a Java-only activity whose
 * library does is SDL2, not a refusal. */
int apak_launchKindResolve(int dexKind, int libraryExportsSdlMain);

#endif
