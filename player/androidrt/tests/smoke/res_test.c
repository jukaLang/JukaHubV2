#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include "actbridge.h"

#include "actbridge.h"
void runner_requestExit(ActivityRunner *r, int c) { (void)r; (void)c; }
int android_surfaceProbe(int width, int height, int *works) { (void)width;(void)height;if(works)*works=0;return 0; }

extern int androidrt_res_getIdentifier(const char *name, const char *type);
extern void androidrt_res_setString(int id, const char *s);
extern const char *androidrt_res_getString(int id);
extern void androidrt_res_setInt(int id, int v);
extern int androidrt_res_getInt(int id);

int main(void) {
    int id = androidrt_res_getIdentifier("app_name", "string");
    if (id == 0) { printf("FAIL: getIdentifier returned 0\n"); return 1; }
    androidrt_res_setString(id, "HelloRes");
    const char *s = androidrt_res_getString(id);
    if (!s || strcmp(s, "HelloRes") != 0) { printf("FAIL: getString mismatch (%s)\n", s ? s : "(null)"); return 1; }
    int id2 = androidrt_res_getIdentifier("max_count", "integer");
    androidrt_res_setInt(id2, 42);
    if (androidrt_res_getInt(id2) != 42) { printf("FAIL: getInt mismatch\n"); return 1; }
    /* unknown id returns fallback non-null */
    const char *fb = androidrt_res_getString(999999);
    if (!fb) { printf("FAIL: fallback null\n"); return 1; }
    printf("PASS: resources getIdentifier/getString/getInt\n");
    return 0;
}