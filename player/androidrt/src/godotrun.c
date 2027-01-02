/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* godotrun.c — Godot's libgodot_android.so without its Java shell.
 *
 * A Godot Android APK is a Java activity (GodotApp / Godot) around
 * libgodot_android.so, whose exported Java_org_godotengine_godot_GodotLib_*
 * natives do the engine work. The Java shell only creates the EGL context
 * (GLSurfaceView), supplies GodotIO and the file/directory handlers, and calls
 * initialize -> setup -> newcontext -> resize -> step in a loop. This file
 * plays that shell in C: it defines the small Java classes the natives call
 * back into, creates an EGL window/context through the present layer, and
 * drives those same natives directly.
 */
#define _GNU_SOURCE
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/statvfs.h>
#include <time.h>
#include <unistd.h>

#include "actbridge.h"
#include "apkzip.h"
#include "device.h"
#include "eglhost.h"
#include "jni.h"

#define GODOT_LIB "org/godotengine/godot/GodotLib"
#define GO_TAG "[androidrt][godot] "

static const ApakJniConfig *g_cfg;
static ApakJObject *g_godot, *g_io, *g_dir, *g_file, *g_surface, *g_renderView;
static ApakJObject *g_godotLibClass;
static int g_winW = 1280, g_winH = 720;
static int g_newApi;
static int g_traceInput;
static int g_devAndroid[16], g_devJoy[16], g_devCount;
static float g_axisLast[16][6];
static int g_hatX[16], g_hatY[16];
static float g_mouseX, g_mouseY;

#define IMPL(name) static void name(ApakJCall *c)
#define ARG(i) ((ApakJObject *)c->args[i].l)
#define ARGS(i) apak_jniStringUtf(ARG(i))
#define RETS(s) (c->ret.l = apak_jniNewString(s))
#define RETO(o) (c->ret.l = (o))
#define RETI(v) (c->ret.i = (int32_t)(v))
#define RETJ(v) (c->ret.j = (int64_t)(v))
#define RETZ(v) (c->ret.z = (v) ? 1 : 0)
#define M(name, sig, impl) { name, sig, 0, impl }
#define S(name, sig, impl) { name, sig, 1, impl }
#define END { NULL, NULL, 0, NULL }

static int envInt(const char *name) {
    const char *v = getenv(name);
    return v && *v ? atoi(v) : 0;
}

/* ── asset helpers ──────────────────────────────────────────────────── */

static const char *stagedRoot(void) {
    if (g_cfg && g_cfg->stagedRoot && *g_cfg->stagedRoot) return g_cfg->stagedRoot;
    return getenv("ANDROIDPAK_STAGED");
}

/* "res://x" / "/x" / "x" → "x" relative to assets/ or the staged root. */
static const char *assetRel(const char *p) {
    if (!p) return "";
    if (strncmp(p, "res://", 6) == 0) p += 6;
    else if (strncmp(p, "assets://", 9) == 0) p += 9;
    else if (strncmp(p, "file:///android_asset/", 23) == 0) p += 23;
    while (*p == '/') p++;
    return p;
}

static unsigned char *assetReadAll(const char *rel, size_t *outLen) {
    char path[2048], entry[2048], err[160];
    const char *root = stagedRoot();
    FILE *f;
    struct stat st;
    ApakZip *apk;
    const ApakZipEntry *e;
    unsigned char *buf;
    size_t len = 0;
    if (outLen) *outLen = 0;
    if (!rel) rel = "";
    if (root && snprintf(path, sizeof path, "%s/assets/%s", root, rel) < (int)sizeof path &&
        stat(path, &st) == 0 && S_ISREG(st.st_mode) && st.st_size >= 0 && st.st_size < (64L << 20)) {
        f = fopen(path, "rb");
        if (f) {
            buf = (unsigned char *)malloc((size_t)st.st_size ? (size_t)st.st_size : 1);
            if (buf && fread(buf, 1, (size_t)st.st_size, f) == (size_t)st.st_size) {
                len = (size_t)st.st_size;
                fclose(f);
                if (outLen) *outLen = len;
                return buf;
            }
            free(buf);
            fclose(f);
        }
    }
    apk = android_apkArchive();
    if (apk && snprintf(entry, sizeof entry, "assets/%s", rel) < (int)sizeof entry) {
        e = apak_zipFind(apk, entry);
        if (e) {
            buf = (unsigned char *)apak_zipReadAll(apk, e, 64L << 20, &len, err, sizeof err);
            if (buf) {
                if (outLen) *outLen = len;
                return buf;
            }
        }
    }
    return NULL;
}

static int assetPathExists(const char *rel, int wantDir) {
    char path[2048], entry[2048];
    const char *root = stagedRoot();
    struct stat st;
    ApakZip *apk;
    if (!rel) rel = "";
    if (root && snprintf(path, sizeof path, "%s/assets/%s", root, rel) < (int)sizeof path &&
        stat(path, &st) == 0) {
        if (wantDir) return S_ISDIR(st.st_mode);
        return S_ISREG(st.st_mode);
    }
    apk = android_apkArchive();
    if (!apk) return 0;
    if (wantDir) {
        size_t i, plen;
        if (!rel[0]) {
            plen = 0;
            for (i = 0; i < apak_zipCount(apk); i++)
                if (apak_zipAt(apk, i)->nameLen > 7 && strncmp(apak_zipAt(apk, i)->name, "assets/", 7) == 0) return 1;
            return 0;
        }
        snprintf(entry, sizeof entry, "assets/%s/", rel);
        plen = strlen(entry);
        for (i = 0; i < apak_zipCount(apk); i++) {
            const ApakZipEntry *z = apak_zipAt(apk, i);
            if (z->nameLen >= plen && strncmp(z->name, entry, plen) == 0) return 1;
        }
        return 0;
    }
    if (snprintf(entry, sizeof entry, "assets/%s", rel) >= (int)sizeof entry) return 0;
    return apak_zipFind(apk, entry) != NULL;
}

static const char *resolveFsPath(const char *in, char *out, size_t cap) {
    const char *root = stagedRoot();
    if (!in) in = "";
    if (strncmp(in, "user://", 7) == 0) {
        snprintf(out, cap, "%s/%s", g_cfg && g_cfg->filesDir ? g_cfg->filesDir : ".", in + 7);
        return out;
    }
    if (strncmp(in, "res://", 6) == 0) {
        snprintf(out, cap, "%s/assets/%s", root && *root ? root : ".", assetRel(in));
        return out;
    }
    if (strncmp(in, "assets://", 9) == 0) {
        snprintf(out, cap, "%s/assets/%s", root && *root ? root : ".", assetRel(in));
        return out;
    }
    if (!*in) {
        snprintf(out, cap, "%s", g_cfg && g_cfg->filesDir ? g_cfg->filesDir : ".");
        return out;
    }
    snprintf(out, cap, "%s", in);
    return out;
}

/* The APK's assets/_cl_ command line, same binary format Java parses. */
static ApakJObject *godotCommandLine(void) {
    char *items[64];
    int n = 0, count, i;
    size_t len = 0, pos = 0;
    unsigned char *d = assetReadAll("_cl_", &len);
    if (d && len >= 4) {
        count = (int)((unsigned)d[0] | ((unsigned)d[1] << 8) | ((unsigned)d[2] << 16) | ((unsigned)d[3] << 24));
        pos = 4;
        if (count > 64) count = 64;
        for (i = 0; i < count && pos + 4 <= len; i++) {
            int sl = (int)((unsigned)d[pos] | ((unsigned)d[pos + 1] << 8) | ((unsigned)d[pos + 2] << 16) |
                           ((unsigned)d[pos + 3] << 24));
            pos += 4;
            if (sl < 0 || pos + (size_t)sl > len) break;
            if (sl > 0 && sl < 4096) {
                items[n] = (char *)malloc((size_t)sl + 1);
                if (items[n]) {
                    memcpy(items[n], d + pos, (size_t)sl);
                    items[n][sl] = '\0';
                    n++;
                }
            }
            pos += (size_t)sl;
        }
    }
    free(d);
    {
        ApakJObject *a = apak_jniRetain(apak_jniNewStringArray((const char *const *)items, (size_t)n));
        for (i = 0; i < n; i++) free(items[i]);
        return a;
    }
}

/* ── files: FileAccessHandler ───────────────────────────────────────── */

#define MAX_FILES 128
typedef struct {
    int used, eof;
    FILE *fp;
    unsigned char *mem;
    int64_t len, pos;
} GFile;
static GFile g_files[MAX_FILES];

static GFile *fileAt(int id) {
    int idx = id - 1;
    return (idx >= 0 && idx < MAX_FILES && g_files[idx].used) ? &g_files[idx] : NULL;
}

static void ensureParentDirs(const char *path) {
    char dir[2048];
    char *slash, *p;
    if (!path || strlen(path) >= sizeof dir) return;
    strcpy(dir, path);
    slash = strrchr(dir, '/');
    if (!slash || slash == dir) return;
    *slash = '\0';
    for (p = dir + 1; *p; p++) {
        if (*p == '/') {
            *p = '\0';
            mkdir(dir, 0777);
            *p = '/';
        }
    }
    mkdir(dir, 0777);
}

static void fileCloseOne(GFile *f) {
    if (!f) return;
    if (f->fp) fclose(f->fp);
    free(f->mem);
    memset(f, 0, sizeof *f);
}

IMPL(file_open) {
    const char *path = ARGS(0);
    int flags = c->nargs > 1 ? c->args[1].i : 1;
    char full[2048];
    GFile *f = NULL;
    int id;
    for (id = 0; id < MAX_FILES; id++)
        if (!g_files[id].used) {
            f = &g_files[id];
            break;
        }
    if (!f) { RETI(-1); return; }
    memset(f, 0, sizeof *f);
    if (path && (strncmp(path, "res://", 6) == 0 || strncmp(path, "assets://", 9) == 0)) {
        if (flags != 1 && flags != 3) { RETI(-1); return; }
        {
            size_t len = 0;
            unsigned char *d = assetReadAll(assetRel(path), &len);
            if (!d) { RETI(-1); return; }
            f->used = 1;
            f->mem = d;
            f->len = (int64_t)len;
            RETI(id + 1);
            return;
        }
    }
    resolveFsPath(path, full, sizeof full);
    if (flags & 2) ensureParentDirs(full);
    if (flags == 1) f->fp = fopen(full, "rb");
    else if (flags == 2) f->fp = fopen(full, "wb");
    else if (flags == 3) {
        f->fp = fopen(full, "r+b");
        if (!f->fp) f->fp = fopen(full, "w+b");
    } else if (flags == 7) f->fp = fopen(full, "w+b");
    else f->fp = fopen(full, (flags & 2) ? "w+b" : "rb");
    if (!f->fp) { RETI(-1); return; }
    f->used = 1;
    RETI(id + 1);
}

IMPL(file_close) {
    GFile *f = fileAt(c->args[0].i);
    if (f) fileCloseOne(f);
}
IMPL(file_flush) {
    GFile *f = fileAt(c->args[0].i);
    if (f && f->fp) fflush(f->fp);
}
IMPL(file_exists) {
    char full[2048];
    const char *path = ARGS(0);
    struct stat st;
    if (!path) { RETZ(0); return; }
    if (strncmp(path, "res://", 6) == 0 || strncmp(path, "assets://", 9) == 0) {
        RETZ(assetPathExists(assetRel(path), 0));
        return;
    }
    resolveFsPath(path, full, sizeof full);
    RETZ(stat(full, &st) == 0 && S_ISREG(st.st_mode));
}
IMPL(file_last_modified) {
    char full[2048];
    const char *path = ARGS(0);
    struct stat st;
    if (!path) { RETJ(0); return; }
    if (strncmp(path, "res://", 6) == 0 || strncmp(path, "assets://", 9) == 0) { RETJ(0); return; }
    resolveFsPath(path, full, sizeof full);
    RETJ(stat(full, &st) == 0 ? (int64_t)st.st_mtime : 0);
}
IMPL(file_last_accessed) {
    char full[2048];
    const char *path = ARGS(0);
    struct stat st;
    if (!path) { RETJ(0); return; }
    if (strncmp(path, "res://", 6) == 0 || strncmp(path, "assets://", 9) == 0) { RETJ(0); return; }
    resolveFsPath(path, full, sizeof full);
    RETJ(stat(full, &st) == 0 ? (int64_t)st.st_atime : 0);
}
IMPL(file_size) {
    char full[2048];
    const char *path = ARGS(0);
    struct stat st;
    if (!path) { RETJ(-1); return; }
    if (strncmp(path, "res://", 6) == 0 || strncmp(path, "assets://", 9) == 0) {
        size_t len = 0;
        unsigned char *d = assetReadAll(assetRel(path), &len);
        if (!d) { RETJ(-1); return; }
        free(d);
        RETJ((int64_t)len);
        return;
    }
    resolveFsPath(path, full, sizeof full);
    RETJ(stat(full, &st) == 0 && S_ISREG(st.st_mode) ? (int64_t)st.st_size : -1);
}
IMPL(file_resize) {
    GFile *f = fileAt(c->args[0].i);
    int64_t len = c->args[1].j;
    if (!f || !f->fp || len < 0) { RETI(1); return; }
    fflush(f->fp);
    RETI(ftruncate(fileno(f->fp), (off_t)len) == 0 ? 0 : 1);
}
IMPL(file_get_size) {
    GFile *f = fileAt(c->args[0].i);
    if (!f) { RETJ(0); return; }
    if (f->fp) {
        struct stat st;
        if (fstat(fileno(f->fp), &st) == 0) { RETJ((int64_t)st.st_size); return; }
        RETJ(0);
    } else RETJ(f->len);
}
IMPL(file_get_position) {
    GFile *f = fileAt(c->args[0].i);
    if (!f) { RETJ(0); return; }
    RETJ(f->fp ? (int64_t)ftello(f->fp) : f->pos);
}
IMPL(file_seek) {
    GFile *f = fileAt(c->args[0].i);
    int64_t off = c->args[1].j;
    if (!f) return;
    f->eof = 0;
    if (f->fp) fseeko(f->fp, (off_t)off, SEEK_SET);
    else f->pos = off < 0 ? 0 : (off > f->len ? f->len : off);
}
IMPL(file_seek_from_end) {
    GFile *f = fileAt(c->args[0].i);
    int64_t off = c->args[1].j;
    if (!f) return;
    f->eof = 0;
    if (f->fp) fseeko(f->fp, (off_t)off, SEEK_END);
    else {
        int64_t p = f->len + off;
        f->pos = p < 0 ? 0 : (p > f->len ? f->len : p);
    }
}
IMPL(file_read) {
    GFile *f = fileAt(c->args[0].i);
    int32_t cap = 0;
    void *addr;
    int n;
    if (!f) { RETI(0); return; }
    addr = (f->fp || f->mem) ? apak_jniDirectBuffer(ARG(1), &cap) : NULL;
    if (!addr || cap < 0) {
        RETI(0);
        return;
    }
    if (cap == 0) { RETI(0); return; }
    if (f->fp) {
        n = (int)fread(addr, 1, (size_t)cap, f->fp);
        if (n == 0 && feof(f->fp)) { f->eof = 1; RETI(0); return; }
        if (n < 0) { RETI(0); return; }
        RETI(n);
    } else {
        int64_t left = f->len - f->pos;
        if (left <= 0) { f->eof = 1; RETI(0); return; }
        n = (int)((int64_t)cap < left ? cap : left);
        memcpy(addr, f->mem + f->pos, (size_t)n);
        f->pos += n;
        RETI(n);
    }
}
IMPL(file_write) {
    GFile *f = fileAt(c->args[0].i);
    int32_t cap = 0;
    void *addr;
    if (!f || !f->fp) { RETZ(0); return; }
    addr = apak_jniDirectBuffer(ARG(1), &cap);
    if (!addr || cap < 0) { RETZ(0); return; }
    if (cap == 0) { RETZ(1); return; }
    if (fwrite(addr, 1, (size_t)cap, f->fp) > 0) { f->eof = 0; RETZ(1); return; }
    RETZ(0);
}
IMPL(file_is_eof) {
    GFile *f = fileAt(c->args[0].i);
    RETZ(f && f->eof);
}
IMPL(file_set_eof) {
    GFile *f = fileAt(c->args[0].i);
    if (f) f->eof = c->args[1].z ? 1 : 0;
}
IMPL(file_context) { RETO(apak_jniActivity()); }

/* ── directories: DirectoryAccessHandler ────────────────────────────── */

#define MAX_DIRS 64
typedef struct {
    int used, access, count, cur;
    char **names;
    unsigned char *isdir;
} GDir;
static GDir g_dirs[MAX_DIRS];

static void dirFree(GDir *d) {
    int i;
    if (!d) return;
    for (i = 0; i < d->count; i++) free(d->names[i]);
    free(d->names);
    free(d->isdir);
    memset(d, 0, sizeof *d);
}

static void dirAdd(GDir *d, const char *name, int isdir, int *cap) {
    if (d->count == *cap) {
        int ncap = *cap ? *cap * 2 : 32;
        char **nn = (char **)realloc(d->names, (size_t)ncap * sizeof *nn);
        unsigned char *nd = (unsigned char *)realloc(d->isdir, (size_t)ncap);
        if (!nn || !nd) {
            free(nn);
            free(nd);
            return;
        }
        d->names = nn;
        d->isdir = nd;
        *cap = ncap;
    }
    d->names[d->count] = strdup(name);
    if (!d->names[d->count]) return;
    d->isdir[d->count] = isdir ? 1 : 0;
    d->count++;
}

static int dirIsAssets(int access, const char *path) {
    if (access == 0) return 1;
    return path && (strncmp(path, "assets://", 9) == 0 || strncmp(path, "res://", 6) == 0);
}

IMPL(dir_open) {
    int access = c->args[0].i;
    const char *path = ARGS(1);
    GDir *d = NULL;
    int id, cap = 0;
    for (id = 0; id < MAX_DIRS; id++)
        if (!g_dirs[id].used) { d = &g_dirs[id]; break; }
    if (!d) { RETI(-1); return; }
    memset(d, 0, sizeof *d);
    d->access = access;
    if (dirIsAssets(access, path)) {
        const char *rel = assetRel(path);
        char **names = NULL;
        size_t n, i;
        if (!assetPathExists(rel, 1) && !assetPathExists(rel, 0)) { RETI(-1); return; }
        n = android_assetList(rel, &names);
        for (i = 0; i < n; i++) {
            char child[2048];
            snprintf(child, sizeof child, "%s%s%s", rel, rel[0] ? "/" : "", names[i]);
            dirAdd(d, names[i], assetPathExists(child, 1), &cap);
        }
        android_assetListFree(names, n);
    } else {
        char full[2048];
        DIR *dd;
        struct dirent *e;
        resolveFsPath(path, full, sizeof full);
        dd = opendir(full);
        if (!dd) { RETI(-1); return; }
        while ((e = readdir(dd)) != NULL) {
            char child[2048];
            struct stat st;
            int isdir = 0;
            if (strcmp(e->d_name, ".") == 0 || strcmp(e->d_name, "..") == 0) continue;
            snprintf(child, sizeof child, "%s/%s", full, e->d_name);
            if (stat(child, &st) == 0) isdir = S_ISDIR(st.st_mode);
            dirAdd(d, e->d_name, isdir, &cap);
        }
        closedir(dd);
    }
    d->used = 1;
    d->cur = 0;
    RETI(id + 1);
}
IMPL(dir_close) {
    int id = c->args[0].i - 1;
    if (id >= 0 && id < MAX_DIRS && g_dirs[id].used) dirFree(&g_dirs[id]);
}
IMPL(dir_next) {
    int id = c->args[0].i - 1;
    GDir *d = (id >= 0 && id < MAX_DIRS && g_dirs[id].used) ? &g_dirs[id] : NULL;
    if (!d || d->cur >= d->count) { RETS(""); return; }
    RETS(d->names[d->cur]);
    d->cur++;
}
IMPL(dir_is_dir) {
    int id = c->args[0].i - 1;
    GDir *d = (id >= 0 && id < MAX_DIRS && g_dirs[id].used) ? &g_dirs[id] : NULL;
    if (!d || d->cur <= 0 || d->cur > d->count) { RETZ(0); return; }
    RETZ(d->isdir[d->cur - 1]);
}
IMPL(dir_current_hidden) {
    int id = c->args[0].i - 1;
    GDir *d = (id >= 0 && id < MAX_DIRS && g_dirs[id].used) ? &g_dirs[id] : NULL;
    if (!d || d->cur <= 0 || d->cur > d->count) { RETZ(0); return; }
    RETZ(d->names[d->cur - 1][0] == '.');
}
IMPL(dir_exists) {
    int access = c->args[0].i;
    const char *path = ARGS(1);
    if (dirIsAssets(access, path)) {
        RETZ(assetPathExists(assetRel(path), 1));
        return;
    }
    {
        char full[2048];
        struct stat st;
        resolveFsPath(path, full, sizeof full);
        RETZ(stat(full, &st) == 0 && S_ISDIR(st.st_mode));
    }
}
IMPL(dir_file_exists) {
    int access = c->args[0].i;
    const char *path = ARGS(1);
    struct stat st;
    if (!path) { RETZ(0); return; }
    if (dirIsAssets(access, path)) {
        RETZ(assetPathExists(assetRel(path), 0));
        return;
    }
    {
        char full[2048];
        resolveFsPath(path, full, sizeof full);
        RETZ(stat(full, &st) == 0 && S_ISREG(st.st_mode));
    }
}
IMPL(dir_assets_file_exists) { RETZ(assetPathExists(assetRel(ARGS(0)), 0)); }
IMPL(dir_fs_file_exists) {
    char full[2048];
    struct stat st;
    resolveFsPath(ARGS(0), full, sizeof full);
    RETZ(stat(full, &st) == 0 && S_ISREG(st.st_mode));
}
IMPL(dir_make_dir) {
    char full[2048];
    if (dirIsAssets(c->args[0].i, ARGS(1))) { RETZ(0); return; }
    resolveFsPath(ARGS(1), full, sizeof full);
    RETZ(mkdir(full, 0777) == 0);
}
IMPL(dir_remove) {
    char full[2048];
    if (dirIsAssets(c->args[0].i, ARGS(1))) { RETZ(0); return; }
    resolveFsPath(ARGS(1), full, sizeof full);
    if (unlink(full) == 0) { RETZ(1); return; }
    RETZ(rmdir(full) == 0);
}
IMPL(dir_rename) {
    char from[2048], to[2048];
    if (dirIsAssets(c->args[0].i, ARGS(1))) { RETZ(0); return; }
    resolveFsPath(ARGS(1), from, sizeof from);
    resolveFsPath(ARGS(2), to, sizeof to);
    RETZ(rename(from, to) == 0);
}
IMPL(dir_drive_count) { RETI(c->args[0].i == 1 ? 1 : 0); }
IMPL(dir_drive) {
    int access = c->args[0].i, idx = c->args[1].i;
    if (access == 1 && idx == 0) { RETS(g_cfg && g_cfg->filesDir ? g_cfg->filesDir : "/"); return; }
    RETS("");
}
IMPL(dir_space_left) {
    struct statvfs st;
    const char *p = g_cfg && g_cfg->filesDir ? g_cfg->filesDir : ".";
    if (statvfs(p, &st) != 0) { RETJ(0); return; }
    RETJ((int64_t)st.f_bavail * (int64_t)st.f_frsize);
}

/* ── GodotIO ────────────────────────────────────────────────────────── */

IMPL(io_cache_dir) { RETS(g_cfg->cacheDir ? g_cfg->cacheDir : ""); }
IMPL(io_data_dir) { RETS(g_cfg->filesDir ? g_cfg->filesDir : ""); }
IMPL(io_temp_dir) {
    static char tmp[2048];
    const char *cache = g_cfg && g_cfg->cacheDir ? g_cfg->cacheDir : "";
    snprintf(tmp, sizeof tmp, "%s/tmp", cache);
    mkdir(tmp, 0777);
    RETS(tmp);
}
IMPL(io_cutouts) { RETO(apak_jniNewIntArray(NULL, 0)); }
IMPL(io_locale) {
    char loc[32];
    apak_jniLocale(loc, sizeof loc);
    RETS(loc);
}
IMPL(io_model) { RETS(g_cfg->model ? g_cfg->model : "TrimUI Smart Pro"); }
IMPL(io_scaled_density) {
    int dpi = g_cfg->dpi > 0 ? (int32_t)(g_cfg->dpi + 0.5f) : 160;
    c->ret.f = dpi >= 640 ? 4.0f : dpi >= 480 ? 3.0f : dpi >= 320 ? 2.0f : dpi >= 240 ? 1.5f :
               dpi >= 160 ? 1.0f : 0.75f;
}
IMPL(io_screen_dpi) { RETI(g_cfg->dpi > 0 ? (int32_t)(g_cfg->dpi + 0.5f) : 160); }
IMPL(io_orientation) { RETI(0); }
IMPL(io_refresh_rate) { c->ret.d = 60.0; }
IMPL(io_system_dir) {
    const char *p = g_cfg->externalDir && *g_cfg->externalDir ? g_cfg->externalDir : g_cfg->filesDir;
    (void)c->args[0].i;
    (void)c->args[1].z;
    RETS(p ? p : "");
}
IMPL(io_unique_id) { RETS("androidrt"); }
IMPL(io_safe_area) {
    int32_t v[4];
    v[0] = 0;
    v[1] = 0;
    v[2] = g_winW;
    v[3] = g_winH;
    RETO(apak_jniNewIntArray(v, 4));
}
IMPL(io_open_uri) { RETI(0); }
IMPL(io_noop) { (void)c; }

/* ── Godot / render view / TTS / net ───────────────────────────────── */

IMPL(gt_noop) { (void)c; }
IMPL(gt_true) { RETZ(1); }
IMPL(gt_false) { RETZ(0); }
IMPL(gt_zero_i) { RETI(0); }
IMPL(gt_neg_one_i) { RETI(-1); }
IMPL(gt_noop_str) { (void)c; }
IMPL(gt_null) { RETO(NULL); }
IMPL(gt_activity) { RETO(apak_jniActivity()); }
IMPL(gt_surface) { RETO(g_surface); }
IMPL(gt_dir) { RETO(g_dir); }
IMPL(gt_file) { RETO(g_file); }
IMPL(gt_render_view) { RETO(g_renderView); }
IMPL(gt_permissions) { RETO(apak_jniNewStringArray(NULL, 0)); }
IMPL(gt_command_line) { RETO(apak_jniNewStringArray(NULL, 0)); }
IMPL(gt_input_mapping) { RETS(""); }
IMPL(gt_gles_version) { RETI(0x00030002); }
IMPL(gt_clipboard) { RETO(NULL); }
IMPL(gt_cacerts) { RETS(""); }
IMPL(gt_on_video_v) { (void)c; }
IMPL(gt_on_video_z) { RETZ(1); }
IMPL(gt_create_instance) { RETI(0); }
IMPL(gt_rotated) { RETO(ARG(0)); }
IMPL(gt_run_runnable) {
    if (ARG(0)) apak_jniCallMethod(c->env, ARG(0), "run", "()V", NULL, NULL);
}
IMPL(gt_alert) {
    fprintf(stderr, GO_TAG "Godot alert: %s / %s\n", c->nargs > 0 && ARGS(0) ? ARGS(0) : "",
            c->nargs > 1 && ARGS(1) ? ARGS(1) : "");
}
IMPL(gt_alert_int) {
    fprintf(stderr, GO_TAG "Godot alert: %d / %d\n", c->nargs > 0 ? c->args[0].i : 0,
            c->nargs > 1 ? c->args[1].i : 0);
}
IMPL(gt_view_noop) { (void)c; }
IMPL(gt_view_input_handler) { RETO(apak_jniNewInstance("org/godotengine/godot/input/GodotInputHandler")); }
IMPL(gt_view_holder) { RETO(apak_jniNewInstance("android/view/SurfaceHolder")); }
IMPL(tts_voices) { RETO(apak_jniNewStringArray(NULL, 0)); }
IMPL(tts_false) { RETZ(0); }
IMPL(tts_state) { RETI(0); }
IMPL(tts_noop) { (void)c; }

static const ApakJMethodDef kGodot[] = {
    M("<init>", "()V", gt_noop),
    M("getActivity", "()Landroid/app/Activity;", gt_activity),
    M("getActivity", "()Landroidx/fragment/app/FragmentActivity;", gt_activity),
    M("getRenderView", "()Lorg/godotengine/godot/GodotView;", gt_render_view),
    M("getRenderView", "()Lorg/godotengine/godot/GodotRenderView;", gt_render_view),
    M("getSurface", "()Landroid/view/Surface;", gt_surface),
    M("getDirectoryAccessHandler", "()Lorg/godotengine/godot/io/directory/DirectoryAccessHandler;", gt_dir),
    M("getFileAccessHandler", "()Lorg/godotengine/godot/io/file/FileAccessHandler;", gt_file),
    M("getClipboard", "()Ljava/lang/String;", gt_clipboard),
    M("hasClipboard", "()Z", gt_false),
    M("setClipboard", "(Ljava/lang/String;)V", gt_noop),
    M("getGrantedPermissions", "()[Ljava/lang/String;", gt_permissions),
    M("isDarkModeSupported", "()Z", gt_false),
    M("isDarkMode", "()Z", gt_false),
    M("getAccentColor", "()I", gt_zero_i),
    M("getBaseColor", "()I", gt_zero_i),
    M("showDialog", "(Ljava/lang/String;Ljava/lang/String;[Ljava/lang/String;)V", gt_noop),
    M("showInputDialog", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", gt_noop),
    M("showFilePicker", "(Ljava/lang/String;Ljava/lang/String;I[Ljava/lang/String;)V", gt_noop),
    M("getCommandLine", "()[Ljava/lang/String;", gt_command_line),
    M("getInputFallbackMapping", "()Ljava/lang/String;", gt_input_mapping),
    M("getGLESVersionCode", "()I", gt_gles_version),
    M("getCACertificates", "()Ljava/lang/String;", gt_cacerts),
    M("beginBenchmarkMeasure", "(Ljava/lang/String;)V", gt_noop_str),
    M("endBenchmarkMeasure", "(Ljava/lang/String;)V", gt_noop_str),
    M("dumpBenchmark", "(Ljava/lang/String;)V", gt_noop_str),
    M("isActivityResumed", "()Z", gt_true),
    M("requestPermission", "(Ljava/lang/String;)Z", gt_true),
    M("requestPermissions", "()Z", gt_true),
    M("onGodotSetupCompleted", "()V", gt_noop),
    M("onGodotMainLoopStarted", "()V", gt_noop),
    M("onVideoInit", "()V", gt_on_video_v),
    M("onVideoInit", "()Z", gt_on_video_z),
    M("runOnUiThread", "(Ljava/lang/Runnable;)V", gt_run_runnable),
    M("runOnRenderThread", "(Ljava/lang/Runnable;)V", gt_run_runnable),
    M("setKeepScreenOn", "(Z)V", gt_noop),
    M("setButtonPausedState", "(Z)V", gt_noop),
    M("setState", "(I)V", gt_noop),
    M("vibrate", "(I)V", gt_noop),
    M("vibrate", "(II)V", gt_noop),
    M("onGodotTerminating", "()V", gt_noop),
    M("nativeBeginBenchmarkMeasure", "(Ljava/lang/String;Ljava/lang/String;)V", gt_noop),
    M("nativeEndBenchmarkMeasure", "(Ljava/lang/String;Ljava/lang/String;)V", gt_noop),
    M("nativeDumpBenchmark", "(Ljava/lang/String;)V", gt_noop),
    M("getGDExtensionConfigFiles", "()[Ljava/lang/String;", gt_permissions),
    M("checkInternalFeatureSupport", "(Ljava/lang/String;)Z", gt_false),
    M("nativeSignApk", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)I", gt_zero_i),
    M("nativeVerifyApk", "(Ljava/lang/String;)I", gt_zero_i),
    M("nativeEnableImmersiveMode", "(Z)V", gt_noop),
    M("isInImmersiveMode", "()Z", gt_false),
    M("setWindowColor", "(Ljava/lang/String;)V", gt_noop),
    M("nativeOnEditorWorkspaceSelected", "(Ljava/lang/String;)V", gt_noop),
    M("nativeBuildEnvConnect", "(Lorg/godotengine/godot/variant/Callable;)Z", gt_false),
    M("nativeBuildEnvDisconnect", "()V", gt_noop),
    M("nativeBuildEnvExecute", "(Ljava/lang/String;[Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Lorg/godotengine/godot/variant/Callable;Lorg/godotengine/godot/variant/Callable;)I", gt_neg_one_i),
    M("nativeBuildEnvCancel", "(I)V", gt_noop),
    M("nativeBuildEnvCleanProject", "(Ljava/lang/String;Ljava/lang/String;Lorg/godotengine/godot/variant/Callable;)V", gt_noop),
    M("initInputDevices", "()V", gt_noop),
    M("requestPointerCapture", "()V", gt_noop),
    M("releasePointerCapture", "()V", gt_noop),
    M("forceQuit", "()V", gt_noop),
    M("forceQuit", "(I)Z", gt_false),
    M("createNewGodotInstance", "([Ljava/lang/String;)I", gt_create_instance),
    M("createOffscreenGL", "()Z", gt_true),
    M("destroyOffscreenGL", "()V", gt_noop),
    M("setOffscreenGLCurrent", "(Z)V", gt_noop),
    M("getRotatedValues", "([F)[F", gt_rotated),
    M("obbIsCorrupted", "(Ljava/lang/String;Ljava/lang/String;)Z", gt_false),
    M("usesVulkan", "()Z", gt_false),
    M("meetsVulkanRequirements", "(Landroid/content/pm/PackageManager;)Z", gt_false),
    M("alert", "(IILjava/lang/Runnable;)V", gt_alert_int),
    M("alert", "(Ljava/lang/String;Ljava/lang/String;)V", gt_alert),
    M("alert", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/Runnable;)V", gt_alert),
    M("onCreate", "(Landroid/os/Bundle;)V", gt_noop),
    M("onStart", "()V", gt_noop),
    M("onResume", "()V", gt_noop),
    M("onPause", "()V", gt_noop),
    M("onStop", "()V", gt_noop),
    M("onDestroy", "()V", gt_noop),
    M("onAttach", "(Landroid/content/Context;)V", gt_noop),
    M("onDetach", "()V", gt_noop),
    M("onBackPressed", "()V", gt_noop),
    M("onNewIntent", "(Landroid/content/Intent;)V", gt_noop),
    M("onActivityResult", "(IILandroid/content/Intent;)V", gt_noop),
    M("onRequestPermissionsResult", "(I[Ljava/lang/String;[I)V", gt_noop),
    M("onSensorChanged", "(Landroid/hardware/SensorEvent;)V", gt_noop),
    M("onAccuracyChanged", "(Landroid/hardware/Sensor;I)V", gt_noop),
    M("onServiceConnected", "(Landroid/os/Messenger;)V", gt_noop),
    M("onDownloadProgress", "(Lcom/google/android/vending/expansion/downloader/DownloadProgressInfo;)V", gt_noop),
    M("onDownloadStateChanged", "(I)V", gt_noop),
    M("restart", "()V", gt_noop),
    M("UiChangeListener", "()V", gt_noop),
    S("getCurrentIntent", "()Landroid/content/Intent;", gt_null),
    END
};

static const ApakJMethodDef kGodotIO[] = {
    M("<init>", "()V", gt_noop),
    M("<init>", "(Landroid/app/Activity;)V", gt_noop),
    M("<init>", "(Lorg/godotengine/godot/Godot;)V", gt_noop),
    M("getCacheDir", "()Ljava/lang/String;", io_cache_dir),
    M("getTempDir", "()Ljava/lang/String;", io_temp_dir),
    M("getDataDir", "()Ljava/lang/String;", io_data_dir),
    M("getDisplayCutouts", "()[I", io_cutouts),
    M("getDisplayRotation", "()I", gt_zero_i),
    M("hasHardwareKeyboard", "()Z", gt_false),
    M("getLocale", "()Ljava/lang/String;", io_locale),
    M("getModel", "()Ljava/lang/String;", io_model),
    M("getScaledDensity", "()F", io_scaled_density),
    M("getScreenDPI", "()I", io_screen_dpi),
    M("getScreenOrientation", "()I", io_orientation),
    M("getScreenRefreshRate", "(D)D", io_refresh_rate),
    M("getSystemDir", "(IZ)Ljava/lang/String;", io_system_dir),
    M("getUniqueID", "()Ljava/lang/String;", io_unique_id),
    M("getWindowSafeArea", "()[I", io_safe_area),
    M("getDisplaySafeArea", "()[I", io_safe_area),
    M("hideKeyboard", "()V", io_noop),
    M("openURI", "(Ljava/lang/String;)I", io_open_uri),
    M("setEdit", "(Lorg/godotengine/godot/input/GodotEditText;)V", io_noop),
    M("setScreenOrientation", "(I)V", io_noop),
    M("showKeyboard", "(Ljava/lang/String;IIII)V", io_noop),
    END
};

static const ApakJMethodDef kDirHandler[] = {
    M("<init>", "()V", gt_noop),
    M("<init>", "(Landroid/content/Context;)V", gt_noop),
    M("assetsFileExists", "(Ljava/lang/String;)Z", dir_assets_file_exists),
    M("filesystemFileExists", "(Ljava/lang/String;)Z", dir_fs_file_exists),
    M("dirClose", "(I)V", dir_close),
    M("dirExists", "(ILjava/lang/String;)Z", dir_exists),
    M("dirIsDir", "(I)Z", dir_is_dir),
    M("dirNext", "(I)Ljava/lang/String;", dir_next),
    M("dirOpen", "(ILjava/lang/String;)I", dir_open),
    M("fileExists", "(ILjava/lang/String;)Z", dir_file_exists),
    M("getDrive", "(II)Ljava/lang/String;", dir_drive),
    M("getDriveCount", "(I)I", dir_drive_count),
    M("getSpaceLeft", "(I)J", dir_space_left),
    M("isCurrentHidden", "(I)Z", dir_current_hidden),
    M("makeDir", "(ILjava/lang/String;)Z", dir_make_dir),
    M("remove", "(ILjava/lang/String;)Z", dir_remove),
    M("rename", "(ILjava/lang/String;Ljava/lang/String;)Z", dir_rename),
    END
};

static const ApakJMethodDef kFileHandler[] = {
    M("<init>", "()V", gt_noop),
    M("<init>", "(Landroid/content/Context;)V", gt_noop),
    M("fileClose", "(I)V", file_close),
    M("fileExists", "(Ljava/lang/String;)Z", file_exists),
    M("fileFlush", "(I)V", file_flush),
    M("fileGetPosition", "(I)J", file_get_position),
    M("fileGetSize", "(I)J", file_get_size),
    M("fileLastModified", "(Ljava/lang/String;)J", file_last_modified),
    M("fileLastAccessed", "(Ljava/lang/String;)J", file_last_accessed),
    M("fileOpen", "(Ljava/lang/String;I)I", file_open),
    M("fileRead", "(ILjava/nio/ByteBuffer;)I", file_read),
    M("fileResize", "(IJ)I", file_resize),
    M("fileSeek", "(IJ)V", file_seek),
    M("fileSeekFromEnd", "(IJ)V", file_seek_from_end),
    M("fileSize", "(Ljava/lang/String;)J", file_size),
    M("fileWrite", "(ILjava/nio/ByteBuffer;)Z", file_write),
    M("getContext", "()Landroid/content/Context;", file_context),
    M("isFileEof", "(I)Z", file_is_eof),
    M("setFileEof", "(IZ)V", file_set_eof),
    END
};

static const ApakJMethodDef kRenderView[] = {
    M("getInputHandler", "()Lorg/godotengine/godot/input/GodotInputHandler;", gt_view_input_handler),
    M("getView", "()Landroid/view/SurfaceView;", gt_null),
    M("getHolder", "()Landroid/view/SurfaceHolder;", gt_view_holder),
    M("getSurface", "()Landroid/view/Surface;", gt_surface),
    M("queueEvent", "(Ljava/lang/Runnable;)V", gt_run_runnable),
    M("queueOnRenderThread", "(Ljava/lang/Runnable;)V", gt_run_runnable),
    M("onActivityPaused", "()V", gt_view_noop),
    M("onActivityResumed", "()V", gt_view_noop),
    M("onActivityStarted", "()V", gt_view_noop),
    M("onActivityStopped", "()V", gt_view_noop),
    M("onBackPressed", "()V", gt_view_noop),
    M("initInputDevices", "()V", gt_view_noop),
    M("canCapturePointer", "()Z", gt_false),
    M("configurePointerIcon", "(ILjava/lang/String;FF)V", gt_view_noop),
    M("setPointerIcon", "(I)V", gt_view_noop),
    M("requestPointerCapture", "()V", gt_view_noop),
    M("releasePointerCapture", "()V", gt_view_noop),
    M("onPointerCaptureChange", "(Z)V", gt_view_noop),
    M("blockingExitRenderer", "(J)Z", gt_true),
    M("startRenderer", "()V", gt_view_noop),
    END
};

static const ApakJMethodDef kTTS[] = {
    M("<init>", "()V", gt_noop),
    M("<init>", "(Landroid/app/Activity;)V", gt_noop),
    M("<init>", "(Landroid/content/Context;)V", gt_noop),
    M("updateTTS", "()V", tts_noop),
    M("getVoices", "()[Ljava/lang/String;", tts_voices),
    M("getState", "()I", tts_state),
    M("init", "()V", tts_noop),
    M("isPaused", "()Z", tts_false),
    M("isSpeaking", "()Z", tts_false),
    M("onDone", "(Ljava/lang/String;)V", tts_noop),
    M("onError", "(Ljava/lang/String;)V", tts_noop),
    M("onError", "(Ljava/lang/String;I)V", tts_noop),
    M("onRangeStart", "(Ljava/lang/String;III)V", tts_noop),
    M("onStart", "(Ljava/lang/String;)V", tts_noop),
    M("onStop", "(Ljava/lang/String;Z)V", tts_noop),
    M("pauseSpeaking", "()V", tts_noop),
    M("resumeSpeaking", "()V", tts_noop),
    M("speak", "(Ljava/lang/String;Ljava/lang/String;IFFJZ)V", tts_noop),
    M("stopSpeaking", "()V", tts_noop),
    END
};

static const ApakJMethodDef kNetUtils[] = {
    M("<init>", "()V", gt_noop),
    M("<init>", "(Landroid/app/Activity;)V", gt_noop),
    M("multicastLockAcquire", "()V", gt_noop),
    M("multicastLockRelease", "()V", gt_noop),
    END
};

static const ApakJMethodDef kSurfaceViewStub[] = {
    M("<init>", "(Landroid/content/Context;)V", gt_noop),
    END
};

static void godotDefineClasses(void) {
    static const ApakJClassDef defs[] = {
        { "org/godotengine/godot/Godot", "androidx/fragment/app/Fragment", kGodot, NULL },
        { "org/godotengine/godot/GodotIO", "java/lang/Object", kGodotIO, NULL },
        { "org/godotengine/godot/io/directory/DirectoryAccessHandler", "java/lang/Object", kDirHandler, NULL },
        { "org/godotengine/godot/io/file/FileAccessHandler", "java/lang/Object", kFileHandler, NULL },
        { "org/godotengine/godot/GodotView", "java/lang/Object", kRenderView, NULL },
        { "org/godotengine/godot/GodotRenderView", "java/lang/Object", kRenderView, NULL },
        { "org/godotengine/godot/tts/GodotTTS", "java/lang/Object", kTTS, NULL },
        { "org/godotengine/godot/utils/GodotNetUtils", "java/lang/Object", kNetUtils, NULL },
        { "org/godotengine/godot/input/GodotInputHandler", "java/lang/Object", NULL, NULL },
        { "android/view/SurfaceHolder", "java/lang/Object", NULL, NULL },
        { "android/view/SurfaceView", "android/view/View", kSurfaceViewStub, NULL },
        { NULL, NULL, NULL, NULL },
    };
    apak_jniDefineAll(defs);
}

/* ── GodotLib natives ───────────────────────────────────────────────── */

static int godotCall(const char *name, const char *sig, const ApakJValue *args, ApakJValue *ret) {
    if (g_traceInput && strcmp(name, "step") != 0)
        fprintf(stderr, GO_TAG "-> %s%s\n", name, sig);
    return apak_jniCallNative(apak_jniMainEnv(), g_godotLibClass, GODOT_LIB, name, sig, args, ret);
}

/* ── input: the queue's events as GodotLib's natives ────────────────── */

static int godotJoyForDevice(int androidId) {
    int i;
    for (i = 0; i < g_devCount; i++)
        if (g_devAndroid[i] == androidId) return g_devJoy[i];
    if (g_devCount == 0) return 0;
    return g_devJoy[0];
}

static void godotSyncDevices(void) {
    int32_t ids[16];
    int n = android_inputDeviceIds(ids, 16), i, j;
    for (i = 0; i < n; i++) {
        int known = 0;
        for (j = 0; j < g_devCount; j++)
            if (g_devAndroid[j] == ids[i]) { known = 1; break; }
        if (known || g_devCount >= 16) continue;
        {
            int jid = g_devCount;
            char name[40];
            ApakJValue a[3], r;
            ApakJObject *s;
            g_devAndroid[g_devCount] = ids[i];
            g_devJoy[g_devCount] = jid;
            g_devCount++;
            memset(&r, 0, sizeof r);
            for (j = 0; j < 6; j++) g_axisLast[jid][j] = 99.0f;
            g_hatX[jid] = g_hatY[jid] = 99;
            snprintf(name, sizeof name, "AndroidRT Gamepad %d", jid);
            s = apak_jniRetain(apak_jniNewString(name));
            memset(a, 0, sizeof a);
            a[0].i = jid;
            a[1].z = 1;
            a[2].l = s;
            godotCall("joyconnectionchanged", "(IZLjava/lang/String;)V", a, &r);
            apak_jniRelease(s);
            fprintf(stderr, GO_TAG "input: Android device %d is Godot joypad %d\n", ids[i], jid);
        }
    }
}

static int godotButtonForKey(int kc) {
    switch (kc) {
        case 96: return 0;   /* BUTTON_A */
        case 97: return 1;   /* BUTTON_B */
        case 99: return 2;   /* BUTTON_X */
        case 100: return 3;  /* BUTTON_Y */
        case 109: return 4;  /* BUTTON_SELECT */
        case 110: return 5;  /* BUTTON_MODE */
        case 108: return 6;  /* BUTTON_START */
        case 106: return 7;  /* BUTTON_THUMBL */
        case 107: return 8;  /* BUTTON_THUMBR */
        case 102: return 9;  /* BUTTON_L1 */
        case 103: return 10; /* BUTTON_R1 */
        case 19: return 11;  /* DPAD_UP */
        case 20: return 12;  /* DPAD_DOWN */
        case 21: return 13;  /* DPAD_LEFT */
        case 22: return 14;  /* DPAD_RIGHT */
        case 104: return 15; /* BUTTON_L2 */
        case 105: return 16; /* BUTTON_R2 */
        case 98: return 17;  /* BUTTON_C */
        case 101: return 18; /* BUTTON_Z */
        default:
            if (kc >= 188 && kc <= 199) return 20 + kc - 188;
            return -1;
    }
}

static int keyUnicode(int kc, int meta) {
    int shift = (meta & 1) != 0;
    if (kc >= 29 && kc <= 54) {
        int c = 'a' + kc - 29;
        return shift ? c - 32 : c;
    }
    if (kc >= 7 && kc <= 16) {
        static const char shifted[] = "!@#$%^&*()";
        int d = kc - 7;
        return shift ? shifted[d] : '0' + d;
    }
    switch (kc) {
        case 62: return ' ';
        case 66: return '\n';
        case 67: return '\b';
        case 61: return '\t';
        case 111: return 0x1b;
        default: return 0;
    }
}

static void godotKey(AInputEvent *ev) {
    int kc = AKeyEvent_getKeyCode(ev);
    int action = AKeyEvent_getAction(ev);
    int repeat = AKeyEvent_getRepeatCount(ev);
    int source = AInputEvent_getSource(ev);
    int deviceId = AInputEvent_getDeviceId(ev);
    int pressed = action == AKEY_EVENT_ACTION_DOWN;
    int game = ((source & AINPUT_SOURCE_GAMEPAD) == AINPUT_SOURCE_GAMEPAD) ||
               ((source & AINPUT_SOURCE_JOYSTICK) == AINPUT_SOURCE_JOYSTICK);
    ApakJValue a[5], r;
    if (g_traceInput)
        fprintf(stderr, GO_TAG "input: key %d %s source 0x%x dev %d repeat %d\n", kc, pressed ? "down" : "up",
                source, deviceId, repeat);
    if (game) {
        int btn = godotButtonForKey(kc);
        int jid = godotJoyForDevice(deviceId);
        if (btn < 0) return;
        if (pressed && repeat > 0) return;
        memset(&r, 0, sizeof r);
        memset(a, 0, sizeof a);
        a[0].i = jid;
        a[1].i = btn;
        a[2].z = pressed ? 1 : 0;
        godotCall("joybutton", "(IIZ)V", a, &r);
        return;
    }
    if (kc == 24 || kc == 25) return; /* volume keys */
    {
        int uni = keyUnicode(kc, AKeyEvent_getMetaState(ev));
        memset(&r, 0, sizeof r);
        memset(a, 0, sizeof a);
        if (g_newApi) {
            a[0].i = kc;
            a[1].i = uni;
            a[2].i = uni;
            a[3].z = pressed ? 1 : 0;
            a[4].z = repeat > 0 ? 1 : 0;
            godotCall("key", "(IIIZZ)V", a, &r);
        } else {
            a[0].i = uni;
            a[1].i = kc;
            a[2].i = uni;
            a[3].z = pressed ? 1 : 0;
            godotCall("key", "(IIIZ)V", a, &r);
        }
    }
}

static void godotAxis(int androidAxis, float value, int jid) {
    int ga = -1;
    switch (androidAxis) {
        case 0: ga = 0; break;   /* AXIS_X -> LEFT_X */
        case 1: ga = 1; break;   /* AXIS_Y -> LEFT_Y */
        case 12: ga = 2; break;  /* AXIS_RX -> RIGHT_X */
        case 13: ga = 3; break;  /* AXIS_RY -> RIGHT_Y */
        case 11: case 17: ga = 4; break; /* AXIS_Z / LTRIGGER -> TRIGGER_LEFT */
        case 14: case 18: ga = 5; break; /* AXIS_RZ / RTRIGGER -> TRIGGER_RIGHT */
        default: break;
    }
    if (ga < 0) return;
    if (g_axisLast[jid][ga] == value) return;
    g_axisLast[jid][ga] = value;
    {
        ApakJValue a[3], r;
        memset(&r, 0, sizeof r);
        memset(a, 0, sizeof a);
        a[0].i = jid;
        a[1].i = ga;
        a[2].f = value;
        godotCall("joyaxis", "(IIF)V", a, &r);
    }
}

static void godotMotion(AInputEvent *ev) {
    int source = AInputEvent_getSource(ev);
    if ((source & AINPUT_SOURCE_TOUCHSCREEN) == AINPUT_SOURCE_TOUCHSCREEN) {
        int action = AMotionEvent_getAction(ev);
        int masked = action & 0xff;
        int idx = (action >> 8) & 0xff;
        size_t pc = AMotionEvent_getPointerCount(ev);
        int n, i, pid = 0;
        float *data;
        char et = 0;
        ApakJObject *arr;
        ApakJValue a[5], r;
        if (pc < 1) pc = 1;
        if (pc > 10) pc = 10;
        n = (int)pc * 3;
        arr = apak_jniNewArray('F', n, NULL);
        if (!arr) return;
        data = (float *)apak_jniArrayData(arr, &n, &et);
        if (!data || et != 'F') return;
        for (i = 0; i < (int)pc; i++) {
            data[i * 3] = (float)AMotionEvent_getPointerId(ev, (size_t)i);
            data[i * 3 + 1] = AMotionEvent_getX(ev, (size_t)i);
            data[i * 3 + 2] = AMotionEvent_getY(ev, (size_t)i);
        }
        pid = AMotionEvent_getPointerId(ev, (size_t)(idx < (int)pc ? idx : 0));
        arr = apak_jniRetain(arr);
        if (g_traceInput)
            fprintf(stderr, GO_TAG "input: touch action %d pointer %d count %d at %.0f,%.0f\n", masked, pid,
                    (int)pc, data[1], data[2]);
        memset(&r, 0, sizeof r);
        memset(a, 0, sizeof a);
        a[0].i = masked;
        a[1].i = pid;
        a[2].i = (int)pc;
        a[3].l = arr;
        a[4].z = 0;
        godotCall("dispatchTouchEvent", "(III[FZ)V", a, &r);
        apak_jniRelease(arr);
        return;
    }
    if ((source & AINPUT_SOURCE_MOUSE) == AINPUT_SOURCE_MOUSE) {
        int action = AMotionEvent_getAction(ev) & 0xff;
        float x = AMotionEvent_getX(ev, 0), y = AMotionEvent_getY(ev, 0);
        float dx = x - g_mouseX, dy = y - g_mouseY;
        int buttons = (action == AMOTION_EVENT_ACTION_DOWN || action == AMOTION_EVENT_ACTION_MOVE) ? 1 : 0;
        ApakJValue a[11], r;
        g_mouseX = x;
        g_mouseY = y;
        memset(&r, 0, sizeof r);
        memset(a, 0, sizeof a);
        a[0].i = action;
        a[1].i = buttons;
        a[2].f = x;
        a[3].f = y;
        a[4].f = dx;
        a[5].f = dy;
        a[6].z = 0;      /* double_click */
        a[7].z = 0;      /* source_mouse_relative */
        a[8].f = 1.0f;   /* pressure */
        a[9].f = 0.0f;   /* tilt_x */
        a[10].f = 0.0f;  /* tilt_y */
        godotCall("dispatchMouseEvent", "(IIFFFFZZFFF)V", a, &r);
        return;
    }
    if ((source & (AINPUT_SOURCE_JOYSTICK | AINPUT_SOURCE_GAMEPAD)) != 0) {
        int jid = godotJoyForDevice(AInputEvent_getDeviceId(ev));
        float hx = AMotionEvent_getAxisValue(ev, 15, 0), hy = AMotionEvent_getAxisValue(ev, 16, 0);
        int ix = (int)(hx < 0 ? hx - 0.5f : hx + 0.5f), iy = (int)(hy < 0 ? hy - 0.5f : hy + 0.5f);
        godotAxis(0, AMotionEvent_getAxisValue(ev, 0, 0), jid);
        godotAxis(1, AMotionEvent_getAxisValue(ev, 1, 0), jid);
        godotAxis(11, AMotionEvent_getAxisValue(ev, 11, 0), jid);
        godotAxis(12, AMotionEvent_getAxisValue(ev, 12, 0), jid);
        godotAxis(13, AMotionEvent_getAxisValue(ev, 13, 0), jid);
        godotAxis(14, AMotionEvent_getAxisValue(ev, 14, 0), jid);
        godotAxis(17, AMotionEvent_getAxisValue(ev, 17, 0), jid);
        godotAxis(18, AMotionEvent_getAxisValue(ev, 18, 0), jid);
        if (ix != g_hatX[jid] || iy != g_hatY[jid]) {
            ApakJValue a[3], r;
            g_hatX[jid] = ix;
            g_hatY[jid] = iy;
            memset(&r, 0, sizeof r);
            memset(a, 0, sizeof a);
            a[0].i = jid;
            a[1].i = ix;
            a[2].i = iy;
            godotCall("joyhat", "(III)V", a, &r);
        }
    }
}

static void godotDeliverInput(void) {
    AInputQueue *q = android_inputQueueCurrent();
    AInputEvent *ev = NULL;
    if (!q) return;
    godotSyncDevices();
    while (AInputQueue_getEvent(q, &ev) >= 0 && ev) {
        int type = AInputEvent_getType(ev);
        if (type == AINPUT_EVENT_TYPE_KEY) godotKey(ev);
        else if (type == AINPUT_EVENT_TYPE_MOTION) godotMotion(ev);
        AInputQueue_finishEvent(q, ev, 1);
        ev = NULL;
    }
}

static int libHasString(const char *path, const char *needle) {
    FILE *f = path ? fopen(path, "rb") : NULL;
    unsigned char buf[65536 + 64];
    size_t nlen = strlen(needle), keep = 0, n;
    int found = 0;
    if (!f) return 0;
    while (!found && (n = fread(buf + keep, 1, sizeof buf - keep, f)) > 0) {
        size_t total = keep + n, i;
        for (i = 0; i + nlen <= total; i++)
            if (memcmp(buf + i, needle, nlen) == 0) { found = 1; break; }
        if (found) break;
        keep = nlen > 1 ? nlen - 1 : 0;
        if (keep && total > keep) memmove(buf, buf + total - keep, keep);
        else keep = 0;
    }
    fclose(f);
    return found;
}

/* ── EGL through the present layer ──────────────────────────────────── */

typedef struct {
    PFN_eglGetDisplay getDisplay;
    PFN_eglInitialize initialize;
    PFN_eglChooseConfig chooseConfig;
    PFN_eglCreateContext createContext;
    PFN_eglCreateWindowSurface createWindowSurface;
    PFN_eglMakeCurrent makeCurrent;
    PFN_eglSwapBuffers swapBuffers;
    PFN_eglDestroySurface destroySurface;
    PFN_eglDestroyContext destroyContext;
    PFN_eglTerminate terminate;
    EGLDisplay dpy;
    EGLSurface surf;
    EGLContext ctx;
    int w, h, frames;
} GodotEgl;

static int godotEglInit(GodotEgl *e, int w, int h) {
    EGLint major = 0, minor = 0, ncfg = 0;
    EGLConfig cfg = NULL;
    static const EGLint cfgAttrs[] = {
        EGL_SURFACE_TYPE, EGL_WINDOW_BIT,
        EGL_RENDERABLE_TYPE, EGL_OPENGL_ES3_BIT_KHR,
        EGL_RED_SIZE, 8, EGL_GREEN_SIZE, 8, EGL_BLUE_SIZE, 8,
        EGL_DEPTH_SIZE, 24, EGL_STENCIL_SIZE, 8,
        EGL_NONE
    };
    static const EGLint cfgAttrs2[] = {
        EGL_SURFACE_TYPE, EGL_WINDOW_BIT,
        EGL_RENDERABLE_TYPE, EGL_OPENGL_ES2_BIT,
        EGL_RED_SIZE, 8, EGL_GREEN_SIZE, 8, EGL_BLUE_SIZE, 8,
        EGL_DEPTH_SIZE, 24, EGL_STENCIL_SIZE, 8,
        EGL_NONE
    };
    static const EGLint ctxAttrs3[] = { EGL_CONTEXT_CLIENT_VERSION, 3, EGL_NONE };
    static const EGLint ctxAttrs2[] = { EGL_CONTEXT_CLIENT_VERSION, 2, EGL_NONE };
    memset(e, 0, sizeof *e);
    e->w = w;
    e->h = h;
    e->getDisplay = (PFN_eglGetDisplay)apak_presentEglProc("eglGetDisplay");
    e->initialize = (PFN_eglInitialize)apak_presentEglProc("eglInitialize");
    e->chooseConfig = (PFN_eglChooseConfig)apak_presentEglProc("eglChooseConfig");
    e->createContext = (PFN_eglCreateContext)apak_presentEglProc("eglCreateContext");
    e->createWindowSurface = (PFN_eglCreateWindowSurface)apak_presentEglProc("eglCreateWindowSurface");
    e->makeCurrent = (PFN_eglMakeCurrent)apak_presentEglProc("eglMakeCurrent");
    e->swapBuffers = (PFN_eglSwapBuffers)apak_presentEglProc("eglSwapBuffers");
    e->destroySurface = (PFN_eglDestroySurface)apak_presentEglProc("eglDestroySurface");
    e->destroyContext = (PFN_eglDestroyContext)apak_presentEglProc("eglDestroyContext");
    e->terminate = (PFN_eglTerminate)apak_presentEglProc("eglTerminate");
    if (!e->getDisplay || !e->initialize || !e->chooseConfig || !e->createContext ||
        !e->createWindowSurface || !e->makeCurrent || !e->swapBuffers) {
        fprintf(stderr, GO_TAG "the present layer has no EGL entry points\n");
        return -1;
    }
    e->dpy = e->getDisplay(EGL_DEFAULT_DISPLAY);
    if (e->dpy == EGL_NO_DISPLAY) {
        fprintf(stderr, GO_TAG "eglGetDisplay returned no display\n");
        return -1;
    }
    if (!e->initialize(e->dpy, &major, &minor)) {
        fprintf(stderr, GO_TAG "eglInitialize failed\n");
        return -1;
    }
    if (!e->chooseConfig(e->dpy, cfgAttrs, &cfg, 1, &ncfg) || ncfg < 1) {
        ncfg = 0;
        if (!e->chooseConfig(e->dpy, cfgAttrs2, &cfg, 1, &ncfg) || ncfg < 1) {
            fprintf(stderr, GO_TAG "eglChooseConfig failed (EGL %d.%d)\n", (int)major, (int)minor);
            return -1;
        }
    }
    e->ctx = e->createContext(e->dpy, cfg, EGL_NO_CONTEXT, ctxAttrs3);
    if (e->ctx == EGL_NO_CONTEXT) e->ctx = e->createContext(e->dpy, cfg, EGL_NO_CONTEXT, ctxAttrs2);
    if (e->ctx == EGL_NO_CONTEXT) {
        fprintf(stderr, GO_TAG "eglCreateContext failed\n");
        return -1;
    }
    e->surf = e->createWindowSurface(e->dpy, cfg, android_currentWindow(), NULL);
    if (e->surf == EGL_NO_SURFACE) {
        fprintf(stderr, GO_TAG "eglCreateWindowSurface failed\n");
        e->destroyContext(e->dpy, e->ctx);
        e->ctx = EGL_NO_CONTEXT;
        return -1;
    }
    if (!e->makeCurrent(e->dpy, e->surf, e->surf, e->ctx)) {
        fprintf(stderr, GO_TAG "eglMakeCurrent failed\n");
        e->destroySurface(e->dpy, e->surf);
        e->destroyContext(e->dpy, e->ctx);
        e->surf = EGL_NO_SURFACE;
        e->ctx = EGL_NO_CONTEXT;
        return -1;
    }
    fprintf(stderr, GO_TAG "EGL %d.%d window %dx%d ready\n", (int)major, (int)minor, w, h);
    return 0;
}

static void godotEglFini(GodotEgl *e) {
    if (!e->dpy) return;
    if (e->makeCurrent) e->makeCurrent(e->dpy, EGL_NO_SURFACE, EGL_NO_SURFACE, EGL_NO_CONTEXT);
    if (e->surf != EGL_NO_SURFACE && e->destroySurface) e->destroySurface(e->dpy, e->surf);
    if (e->ctx != EGL_NO_CONTEXT && e->destroyContext) e->destroyContext(e->dpy, e->ctx);
    if (e->terminate) e->terminate(e->dpy);
    e->surf = EGL_NO_SURFACE;
    e->ctx = EGL_NO_CONTEXT;
    e->dpy = EGL_NO_DISPLAY;
}

/* ── the run ────────────────────────────────────────────────────────── */

int runGodotActivity(ActivityRunner *runner, const char *libPath) {
    ApakJValue a[10], r;
    ApakJObject *assets = NULL, *tts = NULL, *cmd = NULL;
    GodotEgl egl;
    int w = 1280, h = 720, frames = 0, status = 0;
    int smokeLimit = envInt("ANDROIDRT_SMOKE_FRAMES");
    int smokeInput = envInt("ANDROIDRT_SMOKE_INPUT");
    int newApi;

    if (!apak_jniEnabled()) {
        fprintf(stderr, GO_TAG "%s is a Godot game and needs the Java environment — "
                        "ANDROIDPAK_JNI=off cannot run it\n", libPath);
        return 3;
    }
    g_cfg = apak_jniConfig();
    newApi = libHasString(libPath, "GodotRenderView");
    g_newApi = newApi;
    g_traceInput = envInt("ANDROIDPAK_INPUT_TRACE") || envInt("ANDROIDRT_SMOKE_INPUT");
    godotDefineClasses();
    if (!android_inputQueueCreate()) fprintf(stderr, GO_TAG "input: no input queue — input unavailable\n");

    g_godotLibClass = (ApakJObject *)apak_jniFindClass(GODOT_LIB);
    if (!g_godotLibClass) {
        fprintf(stderr, GO_TAG "the GodotLib class is unavailable\n");
        return 3;
    }

    g_godot = apak_jniRetain(apak_jniNewInstance("org/godotengine/godot/Godot"));
    g_io = apak_jniRetain(apak_jniNewInstance("org/godotengine/godot/GodotIO"));
    g_dir = apak_jniRetain(apak_jniNewInstance("org/godotengine/godot/io/directory/DirectoryAccessHandler"));
    g_file = apak_jniRetain(apak_jniNewInstance("org/godotengine/godot/io/file/FileAccessHandler"));
    g_surface = apak_jniRetain(apak_jniNewInstance("android/view/Surface"));
    g_renderView = apak_jniRetain(apak_jniNewInstance(newApi ? "org/godotengine/godot/GodotRenderView"
                                                              : "org/godotengine/godot/GodotView"));
    tts = apak_jniRetain(apak_jniNewInstance("org/godotengine/godot/tts/GodotTTS"));
    {
        ApakJObject *net = apak_jniRetain(apak_jniNewInstance("org/godotengine/godot/utils/GodotNetUtils"));
        ApakJObject *activity = apak_jniActivity();
        memset(&r, 0, sizeof r);
        apak_jniCallMethod(apak_jniMainEnv(), activity, "getAssets", "()Landroid/content/res/AssetManager;", NULL, &r);
        assets = (ApakJObject *)r.l;
        if (!assets) assets = apak_jniNewInstance("android/content/res/AssetManager");
        assets = apak_jniRetain(assets);

        memset(a, 0, sizeof a);
        a[0].l = g_godot;
        a[1].l = assets;
        a[2].l = g_io;
        a[3].l = net;
        a[4].l = g_dir;
        a[5].l = g_file;
        a[6].z = 0; /* use_apk_expansion */
        memset(&r, 0, sizeof r);
        apak_jniEvent(APAK_JNI_EV_BEFORE_ONCREATE);
        if (godotCall("initialize",
                      "(Lorg/godotengine/godot/Godot;Landroid/content/res/AssetManager;"
                      "Lorg/godotengine/godot/GodotIO;Lorg/godotengine/godot/utils/GodotNetUtils;"
                      "Lorg/godotengine/godot/io/directory/DirectoryAccessHandler;"
                      "Lorg/godotengine/godot/io/file/FileAccessHandler;Z)Z",
                      a, &r) != 0) {
            fprintf(stderr, GO_TAG "%s has no GodotLib.initialize native\n", libPath);
            apak_jniRelease(net);
            return 3;
        }
        fprintf(stderr, GO_TAG "GodotLib.initialize returned %d\n", r.z ? 1 : 0);
        apak_jniEvent(APAK_JNI_EV_AFTER_ONCREATE);
        apak_jniRelease(net);
    }

    w = g_cfg->panelW > 0 ? g_cfg->panelW : 1280;
    h = g_cfg->panelH > 0 ? g_cfg->panelH : 720;
    g_winW = w;
    g_winH = h;
    android_windowBackend(w, h);
    if (godotEglInit(&egl, w, h) != 0) {
        apak_jniRelease(assets);
        apak_jniRelease(tts);
        return 3;
    }

    cmd = godotCommandLine();
    memset(a, 0, sizeof a);
    a[0].l = cmd;
    a[1].l = tts;
    memset(&r, 0, sizeof r);
    if (godotCall("setup", "([Ljava/lang/String;Lorg/godotengine/godot/tts/GodotTTS;)Z", a, &r) != 0) {
        fprintf(stderr, GO_TAG "GodotLib.setup native is missing\n");
        status = 3;
        goto done;
    }
    fprintf(stderr, GO_TAG "GodotLib.setup returned %d (command line %d args)\n", r.z ? 1 : 0,
            cmd ? apak_jniArrayCount(cmd) : 0);
    if (!r.z) {
        status = 4;
        goto done;
    }
    apak_jniEvent(APAK_JNI_EV_RESUME);

    memset(a, 0, sizeof a);
    if (newApi) {
        a[0].l = g_surface;
        godotCall("newcontext", "(Landroid/view/Surface;)V", a, &r);
        memset(a, 0, sizeof a);
        a[0].l = g_surface;
        a[1].i = w;
        a[2].i = h;
        godotCall("resize", "(Landroid/view/Surface;II)V", a, &r);
    } else {
        godotCall("newcontext", "()V", NULL, &r);
        memset(a, 0, sizeof a);
        a[0].i = w;
        a[1].i = h;
        godotCall("resize", "(II)V", a, &r);
    }
    fprintf(stderr, GO_TAG "context created, entering step loop\n");
    godotSyncDevices();

    while (runner->running) {
        godotDeliverInput();
        if (smokeLimit > 0 && frames >= smokeLimit) {
            fprintf(stderr, GO_TAG "smoke: %d frames driven, ending run\n", smokeLimit);
            break;
        }
        if (smokeInput && frames == 3) {
            fprintf(stderr, GO_TAG "smoke: injecting BUTTON_A down/up\n");
            android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_DOWN, AKEYCODE_BUTTON_A, 0);
            android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_UP, AKEYCODE_BUTTON_A, 0);
            smokeInput = 0;
        }
        memset(&r, 0, sizeof r);
        if (godotCall("step", "()Z", NULL, &r) != 0) {
            fprintf(stderr, GO_TAG "GodotLib.step native is missing\n");
            status = 3;
            break;
        }
        if (!r.z) {
            fprintf(stderr, GO_TAG "GodotLib.step requested shutdown after %d frames\n", frames);
            break;
        }
        if (!egl.swapBuffers(egl.dpy, egl.surf)) {
            if (frames == 0) fprintf(stderr, GO_TAG "eglSwapBuffers failed\n");
        }
        frames++;
        if (frames == 1 || frames % 60 == 0)
            fprintf(stderr, GO_TAG "frames: %d\n", frames);
        apak_jniPump();
        android_pollOnce(16);
    }

done:
    fprintf(stderr, GO_TAG "ending after %d frames\n", frames);
    memset(&r, 0, sizeof r);
    godotCall("ondestroy", "()V", NULL, &r);
    apak_jniPump();
    godotEglFini(&egl);
    android_inputQueueDestroy(android_inputQueueCurrent());
    if (cmd) apak_jniRelease(cmd);
    if (tts) apak_jniRelease(tts);
    if (assets) apak_jniRelease(assets);
    if (g_godot) apak_jniRelease(g_godot);
    if (g_io) apak_jniRelease(g_io);
    if (g_dir) apak_jniRelease(g_dir);
    if (g_file) apak_jniRelease(g_file);
    if (g_surface) apak_jniRelease(g_surface);
    if (g_renderView) apak_jniRelease(g_renderView);
    if (runner->exitCode) status = runner->exitCode;
    return status;
}
