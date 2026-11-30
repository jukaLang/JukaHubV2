/* mockgl_test.c — the null GLES a GPU-less host draws against must keep
 * answering the entry points a real renderer asks for.
 *
 * run-smoke.sh builds tests/smoke/mock_gles.c as a libGLESv2 beside the mock
 * libEGL, and the loader binds a game's gl* imports to whatever that library
 * exports. Nothing in that binding is a compile error: a function deleted from
 * the mock comes back as "undefined symbol: glX (func, needed by libY.so)" in
 * a real title's run, and the app keeps going on a zero. This test names the
 * surface two real titles need — raylib (Glory of Rome, GL ES 2.0: blend,
 * depth, matrix and line state) and wgpu (GameBase, GL ES 3.0: vertex arrays,
 * samplers, queries, transform feedbacks) — so that removing one fails here
 * (at the link) instead of silently de-fanging the next run.
 */
#include <stdio.h>
#include <string.h>

static int failed;

static void check(int ok, const char *what) {
    printf("%s: %s\n", ok ? "PASS" : "FAIL", what);
    if (!ok) failed++;
}

/* GL ES 2.0 — the calls raylib makes while it sets its renderer up. */
void glBlendFuncSeparate(void);
void glBlendEquationSeparate(void);
void glClearDepthf(void);
void glDetachShader(void);
void glDepthFunc(void);
void glVertexAttrib1fv(void);
void glGetFloatv(unsigned pname, float *params);
unsigned glCreateShader(unsigned type);
unsigned glCreateProgram(void);
void glGenBuffers(int n, unsigned *ids);
void glGetIntegerv(unsigned pname, int *params);
void *glMapBufferRange(unsigned target, long offset, long length, unsigned access);
void *glMapBuffer(unsigned target, unsigned access);

/* GL ES 3.0 — what wgpu's GL backend builds its pipelines from. Attribute-less
 * prototypes are enough to prove the symbol is there: the test never calls the
 * ones with pointer arguments. */
void glGenVertexArrays(int n, unsigned *ids);
void glGenSamplers(int n, unsigned *ids);
void glGenQueries(int n, unsigned *ids);
void glGenTransformFeedbacks(int n, unsigned *ids);
void glGenFramebuffers(int n, unsigned *ids);
void glGenRenderbuffers(int n, unsigned *ids);
void glGenTextures(int n, unsigned *ids);
void glGenProgramPipelines(int n, unsigned *ids);
void glCreateVertexArrays(int n, unsigned *ids);
void glBindVertexArray(unsigned array);
void glBindSampler(unsigned unit, unsigned sampler);
void glBeginQuery(unsigned target, unsigned id);
void glEndQuery(unsigned target);
void glSamplerParameteri(unsigned sampler, unsigned pname, int param);
void glTexStorage2D(unsigned target, int levels, unsigned format, int w, int h);
void glDrawArraysInstanced(unsigned mode, int first, int count, int instances);
void glVertexAttribDivisor(unsigned index, unsigned divisor);
void glVertexAttribIPointer(unsigned index, int size, unsigned type, int stride, const void *pointer);
void glDrawBuffers(int n, const unsigned *bufs);
void glBlitFramebuffer(int sx0, int sy0, int sx1, int sy1, int dx0, int dy0, int dx1, int dy1,
                       unsigned mask, unsigned filter);
void glGetInternalformativ(unsigned target, unsigned internalformat, unsigned pname, int bufSize,
                           int *params);
const unsigned char *glGetString(unsigned name);
const unsigned char *glGetStringi(unsigned name, unsigned index);

static const struct {
    const char *name;
    const void *fn;
} surface[] = {
    {"glBlendFuncSeparate", (const void *)glBlendFuncSeparate},
    {"glBlendEquationSeparate", (const void *)glBlendEquationSeparate},
    {"glClearDepthf", (const void *)glClearDepthf},
    {"glDetachShader", (const void *)glDetachShader},
    {"glDepthFunc", (const void *)glDepthFunc},
    {"glVertexAttrib1fv", (const void *)glVertexAttrib1fv},
    {"glGetFloatv", (const void *)glGetFloatv},
    {"glCreateShader", (const void *)glCreateShader},
    {"glCreateProgram", (const void *)glCreateProgram},
    {"glGenBuffers", (const void *)glGenBuffers},
    {"glGetIntegerv", (const void *)glGetIntegerv},
    {"glGenVertexArrays", (const void *)glGenVertexArrays},
    {"glGenSamplers", (const void *)glGenSamplers},
    {"glGenQueries", (const void *)glGenQueries},
    {"glGenTransformFeedbacks", (const void *)glGenTransformFeedbacks},
    {"glGenFramebuffers", (const void *)glGenFramebuffers},
    {"glGenRenderbuffers", (const void *)glGenRenderbuffers},
    {"glGenTextures", (const void *)glGenTextures},
    {"glGenProgramPipelines", (const void *)glGenProgramPipelines},
    {"glCreateVertexArrays", (const void *)glCreateVertexArrays},
    {"glBindVertexArray", (const void *)glBindVertexArray},
    {"glBindSampler", (const void *)glBindSampler},
    {"glBeginQuery", (const void *)glBeginQuery},
    {"glEndQuery", (const void *)glEndQuery},
    {"glSamplerParameteri", (const void *)glSamplerParameteri},
    {"glTexStorage2D", (const void *)glTexStorage2D},
    {"glDrawArraysInstanced", (const void *)glDrawArraysInstanced},
    {"glVertexAttribDivisor", (const void *)glVertexAttribDivisor},
    {"glVertexAttribIPointer", (const void *)glVertexAttribIPointer},
    {"glDrawBuffers", (const void *)glDrawBuffers},
    {"glBlitFramebuffer", (const void *)glBlitFramebuffer},
    {"glGetInternalformativ", (const void *)glGetInternalformativ},
    {"glGetString", (const void *)glGetString},
};

int main(void) {
    char missing[512];
    size_t at = 0;
    missing[0] = '\0';
    for (size_t i = 0; i < sizeof surface / sizeof surface[0]; i++) {
        if (!surface[i].fn) {
            at += (size_t)snprintf(missing + at, sizeof missing - at, "%s%s",
                                   at ? ", " : "", surface[i].name);
        }
    }
    check(at == 0, at ? missing : "every GL entry point a real title asks for is exported");
    if (at) return 1;

    /* Numbers, not zeros: glow (wgpu's GL layer) asserts a handle is non-zero,
     * and a zero from a generator is a panic in the title. */
    unsigned a[2] = {0, 0}, b[2] = {0, 0};
    glGenVertexArrays(2, a);
    glGenBuffers(2, b);
    check(a[0] && a[1] && a[0] != a[1], "glGenVertexArrays hands out distinct non-zero names");
    check(b[0] && b[1] && b[0] != b[1] && b[0] != a[0], "glGenBuffers hands out names of its own");
    check(glCreateShader(0x8B31) != 0 && glCreateProgram() != 0, "shaders and programs are named");

    /* The state raylib reads: a matrix of zeros draws nothing, so the identity
     * is what a null GLES must answer. */
    float m[16];
    memset(m, 0xff, sizeof m);
    glGetFloatv(0x0BA7 /* GL_PROJECTION_MATRIX */, m);
    check(m[0] == 1.0f && m[5] == 1.0f && m[10] == 1.0f && m[15] == 1.0f && m[1] == 0.0f,
          "glGetFloatv answers the identity for a matrix");
    float lw = 0.0f;
    glGetFloatv(0x0B21 /* GL_LINE_WIDTH */, &lw);
    check(lw == 1.0f, "glGetFloatv answers the default line width");

    /* Skia (Cedinia) reads sample counts; a renderer that gets none rejects
     * every render target. */
    int samples[2] = {0, 0};
    glGetInternalformativ(0x8D40, 0x8058, 0x9380 /* GL_NUM_SAMPLE_COUNTS */, 2, samples);
    check(samples[0] == 2, "glGetInternalformativ reports two sample counts");
    glGetInternalformativ(0x8D40, 0x8058, 0x80A9 /* GL_SAMPLES */, 2, samples);
    check(samples[0] == 4 && samples[1] == 1, "glGetInternalformativ lists 4 and 1");

    /* The GL ES 3.2 limits a renderer derives its own from. The floors are the
     * spec's "Minimum Value" column (§6.2 State Tables): 12 vertex / 12
     * fragment uniform blocks, 60 combined blocks and 72 uniform-buffer
     * bindings in 3.2, 16384-byte block, 8 draw buffers and 8 colour
     * attachments, 16 vertex-attribute bindings, a 2048-byte attribute stride.
     * A renderer that reads 0 here rejects every pipeline — that is how
     * GameBase's Bevy/wgpu start went from "limit is 0" to a running window. */
    int v = 0;
    glGetIntegerv(0x8A2B /* GL_MAX_VERTEX_UNIFORM_BLOCKS */, &v);
    check(v == 12, "uniform blocks: 12 per vertex stage (ES 3.2 floor)");
    glGetIntegerv(0x8A2D /* GL_MAX_FRAGMENT_UNIFORM_BLOCKS */, &v);
    check(v == 12, "uniform blocks: 12 per fragment stage (ES 3.2 floor)");
    glGetIntegerv(0x8A2E /* GL_MAX_COMBINED_UNIFORM_BLOCKS */, &v);
    check(v == 60, "uniform blocks: 60 combined (ES 3.2 floor)");
    glGetIntegerv(0x8A2F /* GL_MAX_UNIFORM_BUFFER_BINDINGS */, &v);
    check(v == 72, "uniform buffer bindings: 72 (ES 3.2 floor)");
    glGetIntegerv(0x8A30 /* GL_MAX_UNIFORM_BLOCK_SIZE */, &v);
    check(v == 16384, "uniform block size: 16384 (ES 3.2 floor)");
    glGetIntegerv(0x8824 /* GL_MAX_DRAW_BUFFERS */, &v);
    check(v == 8, "draw buffers: 8 (ES 3.2 floor)");
    glGetIntegerv(0x8CDF /* GL_MAX_COLOR_ATTACHMENTS */, &v);
    check(v == 8, "colour attachments: 8 (ES 3.2 floor)");
    glGetIntegerv(0x82DA /* GL_MAX_VERTEX_ATTRIB_BINDINGS */, &v);
    check(v == 16, "vertex attribute bindings: 16 (ES 3.1/3.2 floor)");
    glGetIntegerv(0x88E5 /* GL_MAX_VERTEX_ATTRIB_STRIDE */, &v);
    check(v == 2048, "vertex attribute stride: 2048 (ES 3.1/3.2 floor)");

    int max = 0;
    glGetIntegerv(0x0D33 /* GL_MAX_TEXTURE_SIZE */, &max);
    check(max >= 2048, "glGetIntegerv answers a usable texture size");
    int exts = -1;
    glGetIntegerv(0x821D /* GL_NUM_EXTENSIONS */, &exts);
    check(exts == 2, "glGetIntegerv counts the two extensions the mock claims");
    check(strstr((const char *)glGetStringi(0x1F03, 0), "color_buffer_float") != NULL ||
              strstr((const char *)glGetStringi(0x1F03, 1), "color_buffer_float") != NULL,
          "EXT_color_buffer_float is claimed (ES 3.2 renders to float targets)");
    check(strstr((const char *)glGetString(0x1F03 /* GL_EXTENSIONS */), "GL_EXT_color_buffer_float") != NULL,
          "the extension string and the indexed list agree");
    check(strstr((const char *)glGetString(0x1F02 /* GL_VERSION */), "OpenGL ES 3.2") != NULL,
          "glGetString reports the ES 3.2 whose floors it answers");
    /* The integer form of that same version (ES 3.0 added it). An engine that
     * reads it and gets 0.0 thinks the context is older than the string says:
     * SuperTuxKart's Irrlicht logged "OpenGL version: 0.0", then "OpenGL
     * version is too old!" and quit. */
    int major = -1, minor = -1;
    glGetIntegerv(0x821B /* GL_MAJOR_VERSION */, &major);
    glGetIntegerv(0x821C /* GL_MINOR_VERSION */, &minor);
    check(major == 3 && minor == 2, "GL_MAJOR/MINOR_VERSION agree with the ES 3.2 string");
    check(strstr((const char *)glGetString(0x8B8C /* GL_SHADING_LANGUAGE_VERSION */), "3.20") != NULL,
          "the GLSL version is 3.20 (naga refuses cube arrays below it)");

    /* A map call must hand back writable storage of the requested length: the
     * caller writes through it before unmapping (GL ES 3.0 §2.10). */
    {
        const long len = 12 * 1000;
        unsigned char *p = (unsigned char *)glMapBufferRange(0x8892 /* GL_ARRAY_BUFFER */, 0, len,
                                                             0x0002 /* GL_MAP_WRITE_BIT */);
        check(p != NULL, "glMapBufferRange returns a pointer for a write range");
        if (p) {
            p[0] = 0xA5;
            p[len - 1] = 0x5A;
            check(p[0] == 0xA5 && p[len - 1] == 0x5A,
                  "the mapped range is writable to its last byte");
        }
        check(glMapBuffer(0x8892 /* GL_ARRAY_BUFFER */, 0x0002 /* GL_MAP_WRITE_BIT */) != NULL,
              "glMapBuffer (the ES 1/2 entry point) returns a pointer too");
    }

    if (failed) {
        printf("FAILED: %d check(s)\n", failed);
        return 1;
    }
    printf("SUCCESS: every null-GLES check passed\n");
    return 0;
}
