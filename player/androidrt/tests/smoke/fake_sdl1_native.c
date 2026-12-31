/* fake_sdl1_native.c — the APK's libsdl_main.so half of an SDL 1.2 game.
 *
 * SDL 1.2's Java SDLActivity declares nativeInit(String); this is its native
 * implementation, and it is the only caller of the game library's SDL_main.
 * The smoke test builds this as libsdl_main.so, with fake_sdl1app.so as the
 * main library that exports SDL_main, matching Meritous.
 */
#include "actbridge.h"

#include <pthread.h>
#include <stdio.h>

extern void fake_sdl1_record_init(void);
extern int SDL_main(int argc, char **argv);

/* Meritous's libsdl_main.so imports SDL_CreateThread and SDL_main, so its
 * nativeInit starts the game's main on its own thread and returns. Reproduce
 * that shape: init is recorded synchronously, SDL_main runs on the worker. */
static void *fake_sdl1_thread(void *arg) {
    (void)arg;
    (void)SDL_main(1, NULL);
    return NULL;
}

ANDROIDRT_EXPORT void Java_org_libsdl_app_SDLActivity_nativeInit(void *env, void *cls,
                                                                 void *libName) {
    pthread_t thread;
    (void)env;
    (void)cls;
    (void)libName;
    fprintf(stderr, "[fakesdl1] nativeInit\n");
    fake_sdl1_record_init();
    if (pthread_create(&thread, NULL, fake_sdl1_thread, NULL) == 0) {
        fprintf(stderr, "[fakesdl1] nativeInit returns before SDL_main\n");
        pthread_detach(thread);
    } else {
        (void)SDL_main(1, NULL);
    }
}
