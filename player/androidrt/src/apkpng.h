/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* apkpng.h — PNG images, decoded here rather than by a library.
 *
 * An APK's drawables are PNGs (bitmaps, nine-patch frames, icons) as often as
 * they are XML, and an app's screen is mostly those pictures. The runtime has
 * no image library, so this is the decoder: a real PNG reader for the file
 * formats an APK actually ships — non-interlaced, magenta-free, palette,
 * grayscale and truecolour/alpha at the bit depths aapt emits.
 *
 * The DEFLATE stream inside a PNG is decoded by inflate.c (the same built-in
 * RFC 1951 decoder the zip reader uses), so nothing here links zlib. Chunk
 * CRC-32s are not checked: a corrupt IDAT is caught by the inflate decoder,
 * which insists on producing exactly the bytes the image's dimensions say.
 *
 * The pixels are 0xAARRGGBB, the order this runtime's software framebuffer
 * and android.graphics.Bitmap already use, so a decoded PNG can be drawn
 * without a conversion pass.
 */
#ifndef ANDROIDRT_APKPNG_H
#define ANDROIDRT_APKPNG_H

#include <stddef.h>
#include <stdint.h>

typedef struct ApakPng ApakPng;

/* Decode a whole PNG file. NULL with a reason in err when it is not PNG, when
 * it uses a feature this decoder does not implement (interlacing), or when the
 * image data is truncated or corrupt. */
ApakPng *apak_pngDecode(const void *data, size_t len, char *err, size_t cap);
void apak_pngClose(ApakPng *p);

int apak_pngWidth(const ApakPng *p);
int apak_pngHeight(const ApakPng *p);

/* w*h pixels, 0xAARRGGBB, row-major (row 0 first). */
const uint32_t *apak_pngPixels(const ApakPng *p);

/* Copy the pixels out (the caller owns the malloc'd buffer, NULL on OOM). */
uint32_t *apak_pngCopyPixels(const ApakPng *p, int *w, int *h);

#endif /* ANDROIDRT_APKPNG_H */
