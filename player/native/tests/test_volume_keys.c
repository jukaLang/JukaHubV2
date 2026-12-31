/* Host tests for volume_keys.c: the input_event record parser and the edges it
 * makes of a read. The device side needs /dev/input, so only the folder that is
 * not there is checked here.
 *
 *   cc -std=gnu11 -Wall -Wextra -Wpedantic -I.. test_volume_keys.c ../volume_keys.c -o t && ./t
 */
#include "../volume_keys.h"

#include <stdio.h>
#include <string.h>

static int failures, checks;

#define CHECK(cond) do { checks++; if(!(cond)) { failures++; \
    fprintf(stderr, "%s:%d: CHECK(%s) failed\n", __FILE__, __LINE__, #cond); } } while(0)

static void put_le16(uint8_t *p, uint16_t v)
{
    p[0] = (uint8_t)(v & 0xFF);
    p[1] = (uint8_t)(v >> 8);
}

static void put_le32(uint8_t *p, int32_t v)
{
    uint32_t u = (uint32_t)v;
    p[0] = (uint8_t)(u & 0xFF);
    p[1] = (uint8_t)((u >> 8) & 0xFF);
    p[2] = (uint8_t)((u >> 16) & 0xFF);
    p[3] = (uint8_t)((u >> 24) & 0xFF);
}

/* One input_event of size bytes, with a zeroed timeval: the parser only reads
 * the trailing type, code and value. */
static void put_event(uint8_t *record, size_t size, uint16_t type, uint16_t code, int32_t value)
{
    memset(record, 0, size);
    put_le16(record + size - 8, type);
    put_le16(record + size - 6, code);
    put_le32(record + size - 4, value);
}

static void test_record_size(void)
{
    CHECK(vk_record_size(24) == 24);
    CHECK(vk_record_size(48) == 24); /* two 64-bit records, not three 32-bit ones */
    CHECK(vk_record_size(16) == 16);
    CHECK(vk_record_size(32) == 16);
    CHECK(vk_record_size(8) == 16);
    CHECK(vk_record_size(25) == 24);
}

static void test_parse_record(void)
{
    uint8_t record[24];
    uint16_t type, code;
    int32_t value;
    put_event(record, sizeof(record), VK_EV_KEY, VK_KEY_VOLUMEUP, 1);
    CHECK(vk_parse_record(record, sizeof(record), &type, &code, &value));
    CHECK(type == VK_EV_KEY && code == VK_KEY_VOLUMEUP && value == 1);
    put_event(record, sizeof(record), VK_EV_KEY, VK_KEY_VOLUMEDOWN, 0);
    CHECK(vk_parse_record(record, sizeof(record), &type, &code, &value));
    CHECK(code == VK_KEY_VOLUMEDOWN && value == 0);
    /* A record cut short, and one of a type nobody writes (what a read at the
     * wrong record size looks like). */
    CHECK(!vk_parse_record(record, 12, &type, &code, &value));
    put_event(record, sizeof(record), 9, VK_KEY_VOLUMEUP, 1);
    CHECK(!vk_parse_record(record, sizeof(record), &type, &code, &value));
}

static void test_edges_64bit(void)
{
    uint8_t buf[48];
    VkEdge edges[4];
    put_event(buf, 24, VK_EV_KEY, VK_KEY_VOLUMEUP, 1);
    put_event(buf + 24, 24, VK_EV_KEY, VK_KEY_VOLUMEUP, 0);
    CHECK(vk_events_from_buffer(buf, sizeof(buf), edges, 4) == 2);
    CHECK(edges[0].key == VK_KEY_UP && edges[0].press);
    CHECK(edges[1].key == VK_KEY_UP && !edges[1].press);
}

static void test_edges_32bit(void)
{
    uint8_t buf[32];
    VkEdge edges[4];
    put_event(buf, 16, VK_EV_KEY, VK_KEY_VOLUMEDOWN, 1);
    put_event(buf + 16, 16, VK_EV_KEY, VK_KEY_VOLUMEDOWN, 0);
    CHECK(vk_events_from_buffer(buf, sizeof(buf), edges, 4) == 2);
    CHECK(edges[0].key == VK_KEY_DOWN && edges[0].press);
    CHECK(edges[1].key == VK_KEY_DOWN && !edges[1].press);
}

static void test_repeats_and_other_keys(void)
{
    uint8_t buf[48];
    VkEdge edges[4];
    /* A repeat while held is another volume step, but not a new press. */
    put_event(buf, 24, VK_EV_KEY, VK_KEY_VOLUMEUP, 2);
    CHECK(vk_events_from_buffer(buf, 24, edges, 4) == 1);
    CHECK(edges[0].key == VK_KEY_UP && edges[0].press && edges[0].repeat);
    put_event(buf, 24, VK_EV_KEY, VK_KEY_VOLUMEDOWN, 1);
    CHECK(vk_events_from_buffer(buf, 24, edges, 4) == 1);
    CHECK(edges[0].key == VK_KEY_DOWN && edges[0].press && !edges[0].repeat);
    /* A sync frame and another key are not the volume's. */
    put_event(buf, 24, 0 /* EV_SYN */, VK_KEY_VOLUMEUP, 1);
    put_event(buf + 24, 24, VK_EV_KEY, 139 /* KEY_MENU */, 1);
    CHECK(vk_events_from_buffer(buf, sizeof(buf), edges, 4) == 0);
}

static void test_edge_cap_and_partial_record(void)
{
    uint8_t buf[72];
    VkEdge edges[2];
    put_event(buf, 24, VK_EV_KEY, VK_KEY_VOLUMEUP, 1);
    put_event(buf + 24, 24, VK_EV_KEY, VK_KEY_VOLUMEUP, 0);
    put_event(buf + 48, 24, VK_EV_KEY, VK_KEY_VOLUMEDOWN, 1);
    CHECK(vk_events_from_buffer(buf, sizeof(buf), edges, 2) == 2);
    /* Two records and half of a third: the half is not read as a record. */
    CHECK(vk_events_from_buffer(buf, 60, edges, 2) == 2);
    CHECK(vk_events_from_buffer(buf, 50, edges, 2) == 2);
}

static void test_devices_without_a_folder(void)
{
    VolumeKeys vk;
    VkEdge edge;
    memset(&vk, 0, sizeof(vk));
    CHECK(vk_open(&vk, "/nonexistent/jukahub-input") == 0);
    CHECK(vk_poll(&vk, &edge, 1) == 0);
    vk_close(&vk);
    CHECK(vk.count == 0);
}

int main(void)
{
    test_record_size();
    test_parse_record();
    test_edges_64bit();
    test_edges_32bit();
    test_repeats_and_other_keys();
    test_edge_cap_and_partial_record();
    test_devices_without_a_folder();
    printf("volume_keys: %d checks, %d failures\n", checks, failures);
    return failures ? 1 : 0;
}
