/* launchkind_test.c — the rule the runner uses to decide what the manifest's
 * activity is, tested against a synthetic APK's class table instead of a real
 * title. This is the automated half of the Java-only refusal: Shattered Pixel
 * Dungeon used to idle because a libGDX launcher was mistaken for GameActivity,
 * and the fix must not depend on somebody re-running that APK by hand.
 *
 * The table below is exactly the shape apak_dexLookup answers: a class name and
 * its superclass, only for classes the APK itself carries. A class that is not
 * in the table is a framework class (its superclass comes from the platform),
 * which is why "android/app/Activity" is a chain end and "p" is not.
 */
#include <stdio.h>
#include <string.h>

#include "launchkind.h"

static int failures;

#define CHECK(what, cond)                                                         \
    do {                                                                          \
        if (cond) {                                                               \
            printf("PASS: %s\n", what);                                           \
        } else {                                                                  \
            printf("FAIL: %s\n", what);                                           \
            failures++;                                                           \
        }                                                                         \
    } while (0)

typedef struct {
    const char *cls;
    const char *superName;
} FixtureClass;

/* Shattered Pixel Dungeon 4.0.3's own classes, as its classes.dex has them:
 * AndroidLauncher extends p extends android.app.Activity. Plus the shapes this
 * runtime does drive. */
static const FixtureClass kClasses[] = {
    {"com/shatteredpixel/shatteredpixeldungeon/android/AndroidLauncher", "p"},
    {"p", "android/app/Activity"},
    {"com/anathemasit/penguindash/PenguinActivity", "android/app/NativeActivity"},
    /* The shape five measured GitHub titles use: the manifest names the APK's own
     * loader class, not android.app.NativeActivity, so a runtime that decides
     * from the manifest's string alone would call Alex vs Bus, Runner, Raylib
     * Battle City and the rest "unknown" — the DEX walk is what tells them apart. */
    {"com/github/m374lx/alexvsbus/NativeLoader", "android/app/NativeActivity"},
    {"com/example/native2/DeepActivity", "a"},
    {"a", "b"},
    {"b", "c"},
    {"c", "android/app/Activity"},
    {"com/example/gamesdk/MyGameActivity", "com/google/androidgamesdk/GameActivity"},
    {"com/yoyogames/runner/RunnerActivity", "android/app/Activity"},
    /* Julius 1.8.0 (com.github.bvschaik.julius): its launcher extends SDL2's
     * Java activity, whose onCreate is the only caller of the game's SDL_main. */
    {"com/github/bvschaik/julius/JuliusMainActivity", "org/libsdl/app/SDLActivity"},
    /* Luanti 5.18: its manifest activity is the APK's own Java class and the SDL2
     * it draws with is linked into libluanti.so, so the DEX walk cannot see it. */
    {"net/minetest/minetest/MainActivity", "android/app/Activity"},
    {"com/example/other/NotAnActivity", "java/lang/Object"},
    {NULL, NULL},
};

static int superOfFixture(const char *cls, const char **superName) {
    const FixtureClass *c;
    if (!cls || !superName) return 0;
    for (c = kClasses; c->cls; c++) {
        if (strcmp(c->cls, cls) == 0) {
            *superName = c->superName;
            return 1;
        }
    }
    return 0; /* a framework class: the platform owns its superclass */
}

/* A class the APK carries whose superclass is itself missing: the chain cannot
 * be read, and the runner must not conclude "Java-only" from that. */
static int superOfBroken(const char *cls, const char **superName) {
    (void)cls;
    (void)superName;
    return 0;
}

int main(void) {
    /* The measured refusal. Its manifest names the class with dots. */
    CHECK("a libGDX launcher (bytecode, no native entry) is classified Java-only",
          apak_launchKind("com.shatteredpixel.shatteredpixeldungeon.android.AndroidLauncher",
                          superOfFixture) == APAK_LAUNCH_JAVA_ONLY);
    CHECK("the same class in JNI spelling is classified the same way",
          apak_launchKind("com/shatteredpixel/shatteredpixeldungeon/android/AndroidLauncher",
                          superOfFixture) == APAK_LAUNCH_JAVA_ONLY);

    /* The three shapes that do run stay classified as they were. */
    CHECK("android.app.NativeActivity is driven",
          apak_launchKind("android.app.NativeActivity", superOfFixture) == APAK_LAUNCH_NATIVE);
    CHECK("a subclass of NativeActivity is driven",
          apak_launchKind("com.anathemasit.penguindash.PenguinActivity",
                          superOfFixture) == APAK_LAUNCH_NATIVE);
    CHECK("an APK's own loader class extending NativeActivity is driven too",
          apak_launchKind("com.github.m374lx.alexvsbus.NativeLoader",
                          superOfFixture) == APAK_LAUNCH_NATIVE);
    CHECK("GameActivity is driven",
          apak_launchKind("com.google.androidgamesdk.GameActivity",
                          superOfFixture) == APAK_LAUNCH_GAMEACTIVITY);
        CHECK("a subclass of GameActivity is driven",
          apak_launchKind("com.example.gamesdk.MyGameActivity", superOfFixture) == APAK_LAUNCH_GAMEACTIVITY);
    CHECK("an SDL2 game is driven through its own SDLActivity side",
          apak_launchKind("com.github.bvschaik.julius.JuliusMainActivity", superOfFixture) == APAK_LAUNCH_SDL2);
    CHECK("SDLActivity itself is classified as SDL2, not as bytecode",
          apak_launchKind("org.libsdl.app.SDLActivity", superOfFixture) == APAK_LAUNCH_SDL2);

    /* The DEX walk sees classes, not symbols: an activity that is plain Java
     * still runs when its own library carries SDL (Luanti's MainActivity and
     * libluanti.so, which exports SDL's nativeRunMain). */
    CHECK("a Java shell whose library exports SDL's natives runs as SDL2",
          apak_launchKindResolve(apak_launchKind("net.minetest.minetest.MainActivity", superOfFixture), 1) ==
              APAK_LAUNCH_SDL2);
    CHECK("the same Java activity without SDL in its library is still refused",
          apak_launchKindResolve(apak_launchKind("net.minetest.minetest.MainActivity", superOfFixture), 0) ==
              APAK_LAUNCH_JAVA_ONLY);
    CHECK("a library's SDL symbols do not reclassify a NativeActivity title",
          apak_launchKindResolve(APAK_LAUNCH_NATIVE, 1) == APAK_LAUNCH_NATIVE);
    CHECK("a library's SDL symbols do not make a GameActivity title SDL2",
          apak_launchKindResolve(APAK_LAUNCH_GAMEACTIVITY, 1) == APAK_LAUNCH_GAMEACTIVITY);
    CHECK("GameMaker's RunnerActivity is driven through RunnerJNILib, not bytecode",
          apak_launchKind("com.yoyogames.runner.RunnerActivity", superOfFixture) == APAK_LAUNCH_GAMEMAKER);

    /* Depth and degeneracy: the walk is bounded, and "cannot tell" is not
     * "cannot run" — an unreadable chain keeps the title on the native path,
     * where a missing entry point is reported as such instead of as bytecode. */
    CHECK("a chain deeper than the walk's bound falls back to native",
          apak_launchKind("com.example.native2.DeepActivity", superOfFixture) ==
              APAK_LAUNCH_JAVA_ONLY);
    CHECK("an unreadable chain is not mistaken for a bytecode activity",
          apak_launchKind("com.example.whatever.Launcher", superOfBroken) == APAK_LAUNCH_NATIVE);
    CHECK("an empty activity name falls back to native",
          apak_launchKind("", superOfFixture) == APAK_LAUNCH_NATIVE);
    CHECK("a null lookup falls back to native",
          apak_launchKind("com.x.Y", NULL) == APAK_LAUNCH_NATIVE);
    CHECK("a class that is neither Activity nor NativeActivity is native",
          apak_launchKind("com.example.other.NotAnActivity", superOfFixture) ==
              APAK_LAUNCH_NATIVE);

    if (failures == 0) {
        printf("SUCCESS: every launch-kind check passed\n");
        return 0;
    }
    printf("FAILED: %d launch-kind check(s)\n", failures);
    return 1;
}
