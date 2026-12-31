/* volume_keys.h - the handheld's volume keys, for the stream's volume card.
 *
 * The volume keys belong to the firmware: keymon reads them from the kernel's
 * input devices and moves the level. chiaki-stream reads the same devices (and
 * never grabs them, so keymon still gets every press) only to know when a
 * press happened, and then shows JukaHub's own volume card with the level the
 * firmware's settings file reports. The keys are never mapped to a console
 * button: L3 and R3 are the L1 + L2 and R1 + R2 chords instead (stream_input.h).
 *
 * Everything but the device poll is plain data - the record parser understands
 * both the 16-byte (32-bit) and 24-byte (64-bit) input_event layouts - so it is
 * unit tested on a host (tests/test_volume_keys.c).
 */
#ifndef JUKAHUB_VOLUME_KEYS_H
#define JUKAHUB_VOLUME_KEYS_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

/* Where the kernel's input devices are. The host tests point this at an empty
 * folder, so a test run never reads a real key. */
#ifndef VK_INPUT_DIR
#define VK_INPUT_DIR "/dev/input"
#endif

#define VK_MAX_DEVICES 8    /* devices read at once */
#define VK_EVENT_QUEUE 8    /* edges one vk_poll can return */
#define VK_READ_RECORDS 32  /* input_event records one read takes in */

/* The kernel's EV_KEY, KEY_VOLUMEDOWN and KEY_VOLUMEUP (linux/input-event-
 * codes.h). Spelled out here so the parser builds where that header is not. */
#define VK_EV_KEY 1
#define VK_KEY_VOLUMEDOWN 114
#define VK_KEY_VOLUMEUP 115
#define VK_KEY_MAX 115

typedef enum {
    VK_KEY_UP = 0,
    VK_KEY_DOWN
} VkKey;

/* One edge of one volume key: the press, a repeat while it is held, or the
 * release. A repeat is not a new click, but it is a new volume step on a held
 * key, so the card follows it. */
typedef struct {
    VkKey key;
    bool press;
    bool repeat;
} VkEdge;

typedef struct {
    int fds[VK_MAX_DEVICES];
    int count;
} VolumeKeys;

/* The input_event size a read of n bytes implies: 24 bytes on 64-bit kernels
 * (the handheld) and 16 on 32-bit ones. The kernel returns whole records only,
 * so the length decides; 48 is two 64-bit records, never three 32-bit ones. */
size_t vk_record_size(size_t n);

/* One input_event record, decoded. False for a record too short or of a type
 * that no one writes (which is what a record read at the wrong size looks
 * like). */
bool vk_parse_record(const uint8_t *record, size_t len, uint16_t *type, uint16_t *code, int32_t *value);

/* Every volume-key edge in a read, walking whole records of the size the read
 * implies. At most max edges are written. */
size_t vk_events_from_buffer(const uint8_t *buf, size_t len, VkEdge *out, size_t max);

/* Opens the devices in dir that report the volume keys, without grabbing any of
 * them. Returns how many were opened: 0 where none can be (a desktop without
 * permission, or no such folder), and the stream then shows no volume card. */
int vk_open(VolumeKeys *vk, const char *dir);
void vk_close(VolumeKeys *vk);

/* Every edge the open devices have since the last call, at most max. */
size_t vk_poll(VolumeKeys *vk, VkEdge *out, size_t max);

#endif
