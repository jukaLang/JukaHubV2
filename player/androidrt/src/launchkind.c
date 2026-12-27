/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* launchkind.c — see launchkind.h. */
#include "launchkind.h"

#include <string.h>

#define GAME_ACTIVITY_CLASS "com/google/androidgamesdk/GameActivity"
#define SDL_ACTIVITY_CLASS "org/libsdl/app/SDLActivity"
#define GAMEMAKER_ACTIVITY_CLASS "com/yoyogames/runner/RunnerActivity"

/* The framework Activity classes an app can extend without any native class in
 * between. A chain that reaches one of these ends in bytecode. */
static const char *const kJavaActivities[] = {
    "android/app/Activity",
    "android/app/ListActivity",
    "android/app/ExpandableListActivity",
    "android/app/TabActivity",
    "android/app/AliasActivity",
    NULL,
};

/* See launchkind.h: the DEX walk sees classes, the library's own exports see
 * the SDL2 the APK bundled instead of inheriting. */
int apak_launchKindResolve(int dexKind, int libraryExportsSdlMain) {
    if (dexKind == APAK_LAUNCH_JAVA_ONLY && libraryExportsSdlMain) return APAK_LAUNCH_SDL2;
    return dexKind;
}

int apak_launchKind(const char *activity, ApakSuperOf superOf) {
    char name[512];
    const char *cur = name, *super = NULL;
    size_t i;
    int depth, k;

    if (!activity || !*activity || !superOf) return APAK_LAUNCH_NATIVE;
    if (strlen(activity) >= sizeof name) return APAK_LAUNCH_NATIVE;
    strcpy(name, activity);
    for (i = 0; name[i]; i++)
        if (name[i] == '.') name[i] = '/';

    for (depth = 0; depth < 16 && cur; depth++) {
        if (strcmp(cur, GAME_ACTIVITY_CLASS) == 0) return APAK_LAUNCH_GAMEACTIVITY;
        if (strcmp(cur, SDL_ACTIVITY_CLASS) == 0) return APAK_LAUNCH_SDL2;
        if (strcmp(cur, GAMEMAKER_ACTIVITY_CLASS) == 0) return APAK_LAUNCH_GAMEMAKER;
        if (strcmp(cur, "android/app/NativeActivity") == 0) return APAK_LAUNCH_NATIVE;
        for (k = 0; kJavaActivities[k]; k++)
            if (strcmp(cur, kJavaActivities[k]) == 0) return APAK_LAUNCH_JAVA_ONLY;
        super = NULL;
        if (!superOf(cur, &super)) return APAK_LAUNCH_NATIVE; /* chain not readable: don't guess */
        cur = super;
    }
    return APAK_LAUNCH_NATIVE;
}
