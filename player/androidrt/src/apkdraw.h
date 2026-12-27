/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* apkdraw.h — an APK's drawables, turned into pixels.
 *
 * `android:background="@drawable/bg"` and `android:src="@drawable/icon"` name
 * a resource, and resources.arsc resolves it to a file: a PNG (apkpng.c
 * decodes those) or a compiled XML drawable. Android's XML drawables are what
 * most apps draw their buttons and backgrounds with — a <shape> (a solid
 * colour, a rounded rectangle, an oval), a <selector> (the default state's
 * item, this runtime has no pressed state), a <layer-list>, a <ripple> (its
 * item) and a <vector> (an icon's paths). This module rasterises those into
 * 0xAARRGGBB pixels, sized the way the caller asks (a background fills its
 * view) or at the drawable's own intrinsic size (a vector's width/height).
 *
 * Only the Drawables that draw something are handled: nine-patch files draw
 * as the bitmap they are, a <bitmap> draws its src, and a drawable this
 * module does not know is a clear error with a reason, never a silently
 * blank view.
 */
#ifndef ANDROIDRT_APKDRAW_H
#define ANDROIDRT_APKDRAW_H

#include <stddef.h>
#include <stdint.h>

#include "apkres.h"
#include "apkzip.h"

typedef struct ApakDraw {
    int w, h;
    uint32_t *px;   /* 0xAARRGGBB, row-major */
} ApakDraw;

/* Load the drawable resource `id` from the APK `zip`. reqW/reqH <= 0 mean the
 * drawable's intrinsic size (a vector's width/height, a PNG's pixels); both
 * > 0 mean rasterise it for that size, which is what a background does.
 * NULL with a reason in err when the resource is not a drawable, when the
 * file cannot be read, or when the drawable is one this module does not
 * rasterise. */
ApakDraw *apak_drawLoad(ApakRes *res, ApakZip *zip, uint32_t id, int reqW, int reqH, int dpi, char *err,
                        size_t cap);

/* The same, for a file path a style resolved to (a theme's windowBackground
 * is a path once apkres has chased the reference chain). */
ApakDraw *apak_drawLoadPath(ApakRes *res, ApakZip *zip, const char *path, int reqW, int reqH, int dpi, char *err,
                            size_t cap);
void apak_drawClose(ApakDraw *d);

/* True when `path` names a drawable this module can rasterise (a .png or an
 * XML drawable) — the layouts use it to decide whether to keep the reference
 * or to report the attribute as not drawn. */
int apak_drawPathSupported(const char *path);

/* True when the drawable resource `id` is a <vector> (a compiled XML whose root
 * is <vector>): the runtime hands those out as a drawable object rather than a
 * flat Bitmap. */
int apak_drawIsVector(ApakRes *res, ApakZip *zip, uint32_t id);
int apak_drawIsLayerList(ApakRes *res, ApakZip *zip, uint32_t id);

#endif /* ANDROIDRT_APKDRAW_H */
