/* volume_keys.c - the handheld's volume keys (see volume_keys.h). */
#include "volume_keys.h"

#include <stdio.h>
#include <string.h>

#ifdef __linux__
#include <fcntl.h>
#include <linux/input.h>
#include <sys/ioctl.h>
#include <unistd.h>
#endif

/* EV_SYN..EV_MSC is the whole range anyone writes. */
#define VK_EV_MAX 5

/* input_devices opened: /dev/input/event0..31, as /sys and the kernel's own
 * CONFIG_INPUT_EVDEV allow. */
#define VK_DEVICE_COUNT 32

size_t vk_record_size(size_t n)
{
    if(n >= 24 && n % 24 == 0) return 24;
    if(n >= 16 && n % 16 == 0) return 16;
    if(n >= 24) return 24;
    return 16;
}

bool vk_parse_record(const uint8_t *record, size_t len, uint16_t *type, uint16_t *code, int32_t *value)
{
    if(!record || len < 16) return false;
    /* The layout is a timeval followed by type, code and value, and the timeval
     * is 8 bytes on 32-bit kernels and 16 on 64-bit ones: only the trailing
     * fields are read. */
    const uint8_t *tail = record + len - 8;
    *type = (uint16_t)((uint16_t)tail[0] | ((uint16_t)tail[1] << 8));
    *code = (uint16_t)((uint16_t)tail[2] | ((uint16_t)tail[3] << 8));
    uint32_t raw = (uint32_t)tail[4] | ((uint32_t)tail[5] << 8) |
                   ((uint32_t)tail[6] << 16) | ((uint32_t)tail[7] << 24);
    *value = (int32_t)raw;
    return *type <= VK_EV_MAX;
}

size_t vk_events_from_buffer(const uint8_t *buf, size_t len, VkEdge *out, size_t max)
{
    size_t count = 0;
    if(!buf || !out || !max) return 0;
    size_t size = vk_record_size(len);
    for(size_t at = 0; at + size <= len && count < max; at += size) {
        uint16_t type, code;
        int32_t value;
        if(!vk_parse_record(buf + at, size, &type, &code, &value)) continue;
        if(type != VK_EV_KEY) continue;
        VkKey key;
        if(code == VK_KEY_VOLUMEUP) key = VK_KEY_UP;
        else if(code == VK_KEY_VOLUMEDOWN) key = VK_KEY_DOWN;
        else continue;
        /* 1 is the press, 0 the release, 2 a repeat while held (a volume step
         * of its own, but not a second click). */
        if(value != 0 && value != 1 && value != 2) continue;
        out[count].key = key;
        out[count].press = value != 0;
        out[count].repeat = value == 2;
        count++;
    }
    return count;
}

#ifdef __linux__
static bool bit_set(const unsigned long *bits, unsigned int bit)
{
    unsigned int per = (unsigned int)(8 * sizeof(unsigned long));
    return ((bits[bit / per] >> (bit % per)) & 1ul) != 0;
}

/* Whether a device reports the volume keys at all. A device that cannot be
 * asked (an ioctl this kernel refuses) is left alone: reading every input
 * device in the handheld for the one that has the keys is not worth it. */
static bool device_has_volume_keys(int fd)
{
    unsigned long bits[4]; /* 256 keys, well past KEY_VOLUMEUP */
    memset(bits, 0, sizeof(bits));
    /* The length is the int EVIOCGBIT's _IOC arithmetic takes. */
    if(ioctl(fd, EVIOCGBIT(VK_EV_KEY, (int)sizeof(bits)), bits) < 0) return false;
    return bit_set(bits, VK_KEY_VOLUMEDOWN) || bit_set(bits, VK_KEY_VOLUMEUP);
}
#endif

int vk_open(VolumeKeys *vk, const char *dir)
{
    if(!vk) return 0;
    vk->count = 0;
#ifdef __linux__
    if(!dir || !dir[0]) dir = VK_INPUT_DIR;
    for(int i = 0; i < VK_DEVICE_COUNT && vk->count < VK_MAX_DEVICES; i++) {
        char path[96];
        snprintf(path, sizeof(path), "%s/event%d", dir, i);
        /* Not EVIOCGRAB: the firmware's key daemon keeps the press too, and
         * moves the level with it. */
        int fd = open(path, O_RDONLY | O_NONBLOCK | O_CLOEXEC);
        if(fd < 0) continue;
        if(!device_has_volume_keys(fd)) {
            close(fd);
            continue;
        }
        vk->fds[vk->count++] = fd;
    }
#else
    (void)dir;
#endif
    return vk->count;
}

void vk_close(VolumeKeys *vk)
{
    if(!vk) return;
#ifdef __linux__
    for(int i = 0; i < vk->count; i++) close(vk->fds[i]);
#endif
    vk->count = 0;
}

size_t vk_poll(VolumeKeys *vk, VkEdge *out, size_t max)
{
    size_t count = 0;
    if(!vk || !out || !max) return 0;
#ifdef __linux__
    uint8_t buf[VK_READ_RECORDS * 24];
    for(int i = 0; i < vk->count && count < max; i++) {
        for(;;) {
            ssize_t n = read(vk->fds[i], buf, sizeof(buf));
            if(n <= 0) break; /* nothing waiting (EAGAIN), or the device went */
            count += vk_events_from_buffer(buf, (size_t)n, out + count, max - count);
            if(count >= max) break;
        }
    }
#endif
    return count;
}
