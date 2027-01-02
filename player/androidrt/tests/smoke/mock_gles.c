/* mock_gles.c — a fake libGLESv2 for the smoke tests of the present layer's
 * GLES binding: eglpresent.c binds the game's libGLESv2.so (and libGLESv3.so,
 * libGLESv1_CM.so) to the library beside the chosen libEGL, not to whatever
 * the library path finds first. run-smoke.sh builds one copy beside the mock
 * libEGL and a decoy on LD_LIBRARY_PATH; MOCKGLES_ID names the copy in
 * glGetString(GL_VERSION), so the game's own GL call says which one its
 * import reached.
 *
 * The surface below is a null GLES 2/3: every call succeeds, objects are
 * numbered, and nothing is drawn. It exists so a real renderer (Slint's GL
 * backend, for one) can walk its whole startup — shader, program, buffers,
 * draw, swap — against the mock EGL and be counted, on a machine with no GPU.
 */
#ifndef MOCKGLES_ID
#define MOCKGLES_ID "unnamed"
#endif

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define EXPORT __attribute__((visibility("default")))
#define VLOG(...)                                       \
    do {                                                \
        if (getenv("MOCKGPU_VERBOSE")) {                \
            fprintf(stderr, "[mockgles] " __VA_ARGS__); \
            fprintf(stderr, "\n");                      \
        }                                               \
    } while (0)

#define GL_EXTENSIONS 0x1F03
#define GL_VERSION 0x1F02
#define GL_VENDOR 0x1F00
#define GL_RENDERER 0x1F01
#define GL_SHADING_LANGUAGE_VERSION 0x8B8C
#define GL_MAX_TEXTURE_SIZE 0x0D33
#define GL_MAX_CUBE_MAP_TEXTURE_SIZE 0x851C
#define GL_MAX_RENDERBUFFER_SIZE 0x84E8
#define GL_MAX_VERTEX_ATTRIBS 0x8869
#define GL_MAX_TEXTURE_IMAGE_UNITS 0x8872
#define GL_MAX_VERTEX_TEXTURE_IMAGE_UNITS 0x8B4C
#define GL_MAX_COMBINED_TEXTURE_IMAGE_UNITS 0x8B4D
#define GL_MAX_VERTEX_UNIFORM_VECTORS 0x8DFB
#define GL_MAX_FRAGMENT_UNIFORM_VECTORS 0x8DFD
#define GL_MAX_VARYING_VECTORS 0x8DFC
#define GL_MAX_SAMPLES 0x8D57
#define GL_MAX_VIEWPORT_DIMS 0x0D3A
#define GL_NUM_COMPRESSED_TEXTURE_FORMATS 0x86A2
#define GL_COMPILE_STATUS 0x8B81
#define GL_LINK_STATUS 0x8B82
#define GL_ACTIVE_UNIFORMS 0x8B86
#define GL_ACTIVE_ATTRIBUTES 0x8B89
#define GL_ACTIVE_UNIFORM_MAX_LENGTH 0x8B87
#define GL_ACTIVE_ATTRIBUTE_MAX_LENGTH 0x8B8A
#define GL_FRAMEBUFFER_COMPLETE 0x8CD5
#define GL_VIEWPORT 0x0BA2
#define GL_SCISSOR_BOX 0x0C10
#define GL_MAX_3D_TEXTURE_SIZE 0x8073
#define GL_MAX_ARRAY_TEXTURE_LAYERS 0x88FF
#define GL_UNPACK_ALIGNMENT 0x0CF5
#define GL_PACK_ALIGNMENT 0x0D05
#define GL_TRUE 1

/* Every GL name this mock does not name itself resolves here: a renderer that
 * probes the whole GL surface (Skia does) gets a callable no-op instead of a
 * null pointer, which is what "a null GLES" means. It answers 0 (a null
 * pointer, a zero handle, an index of 0) because the caller may use the
 * result; a void function would leave whatever was in the register. */
EXPORT unsigned long mockgles_anyProc(void) { return 0; }

/* The extensions this null GLES claims. Short on purpose: each one is a promise
 * a renderer acts on, and every promise here is part of what an ES 3.2 device
 * has without being asked. EXT_color_buffer_float is the one wgpu needs to see
 * before it calls a 16-bit float texture a colour attachment — Bevy renders its
 * tonemapping pass into an Rgba16Float target, and with no such extension wgpu
 * marks the format unrenderable and rejects the pipeline ("Color state [0] is
 * invalid"). ES 3.2 made float colour buffers core (EXT_color_buffer_float was
 * folded into it), so a 3.2 driver that did not list it would still be expected
 * to render to them. */
static const char *const kExtensions[] = {
    "GL_EXT_color_buffer_float",
    "GL_EXT_color_buffer_half_float",
};
#define EXTENSION_COUNT ((int)(sizeof kExtensions / sizeof kExtensions[0]))

/* The entry points whose return value a renderer acts on. */
EXPORT const unsigned char *glGetStringi(unsigned name, unsigned index) {
    (void)name;
    if ((int)index < EXTENSION_COUNT) return (const unsigned char *)kExtensions[index];
    return (const unsigned char *)"";
}
/* GL ES 3.0 §2.10: a map call returns a pointer the caller may write through
 * (and read back when it asked for GL_MAP_READ_BIT); it only yields NULL on
 * running out of memory. SuperTuxKart's SP mesh uploader maps a vertex range and
 * writes its stride-12 vertices at offsets 0 and 8, so returning NULL there
 * faulted the uploader instead of the app being wrong. One scratch region is
 * enough: the double never hands out two live mappings at once, because a
 * renderer that maps, writes and unmaps to reach the screen does not need
 * overlapping maps to be modelled. */
static unsigned char *g_mapped;
static size_t g_mapped_size;
static void *mapping_of(size_t need) {
    if (need < 1) need = 1;
    if (need > g_mapped_size) {
        unsigned char *grown = realloc(g_mapped, need);
        if (!grown) return 0;
        memset(grown + g_mapped_size, 0, need - g_mapped_size);
        g_mapped = grown;
        g_mapped_size = need;
    }
    return g_mapped;
}
EXPORT void *glMapBufferRange(unsigned target, long offset, long length, unsigned access) {
    (void)target;
    (void)offset;
    (void)access;
    return mapping_of((size_t)(length > 0 ? length : 0));
}
EXPORT void *glMapBuffer(unsigned target, unsigned access) {
    (void)target;
    (void)access;
    return mapping_of(1);
}
EXPORT int glGetAttribLocation(unsigned program, const char *name) {
    (void)program;
    (void)name;
    return 0;
}
EXPORT int glGetFragDataLocation(unsigned program, const char *name) {
    (void)program;
    (void)name;
    return 0;
}
EXPORT int glGetFragDataIndex(unsigned program, const char *name) {
    (void)program;
    (void)name;
    return 0;
}
EXPORT unsigned glGetUniformBlockIndex(unsigned program, const char *name) {
    (void)program;
    (void)name;
    return 0;
}
EXPORT unsigned glGetProgramResourceIndex(unsigned program, unsigned type, const char *name) {
    (void)program;
    (void)type;
    (void)name;
    return 0;
}
EXPORT int glGetProgramResourceLocation(unsigned program, unsigned type, const char *name) {
    (void)program;
    (void)type;
    (void)name;
    return 0;
}
EXPORT void *glFenceSync(unsigned condition, unsigned flags) {
    static int fence;
    (void)condition;
    (void)flags;
    return (void *)&fence;
}
EXPORT unsigned char glIsSync(void *sync) {
    (void)sync;
    return 1;
}
EXPORT unsigned glClientWaitSync(void *sync, unsigned flags, unsigned long long timeout) {
    (void)sync;
    (void)flags;
    (void)timeout;
    return 0x911A; /* GL_ALREADY_SIGNALED */
}
EXPORT unsigned char glIsEnabled(unsigned cap) {
    (void)cap;
    return 0;
}
EXPORT unsigned char glIsProgram(unsigned program) {
    (void)program;
    return 1;
}
EXPORT unsigned char glIsShader(unsigned shader) {
    (void)shader;
    return 1;
}
EXPORT unsigned char glIsVertexArray(unsigned array) {
    (void)array;
    return 1;
}
EXPORT unsigned char glIsFramebuffer(unsigned fb) {
    (void)fb;
    return 0;
}
EXPORT unsigned char glIsRenderbuffer(unsigned rb) {
    (void)rb;
    return 0;
}
EXPORT unsigned char glIsBuffer(unsigned buffer) {
    (void)buffer;
    return 1;
}
/* Skia's GLES3 caps table asks the driver which sample counts an internal
 * format supports; a renderer that gets "none" then rejects every render
 * target. Answer "4 and 1" for a renderable format. */
EXPORT void glGetInternalformativ(unsigned target, unsigned internalformat, unsigned pname, int bufSize, int *params) {
    (void)target;
    (void)internalformat;
    if (!params || bufSize < 1) return;
    if (pname == 0x9380) {        /* GL_NUM_SAMPLE_COUNTS */
        params[0] = 2;
    } else if (pname == 0x80A9) { /* GL_SAMPLES: the count list */
        params[0] = 4;
        if (bufSize > 1) params[1] = 1;
    } else {
        params[0] = 0;
    }
    VLOG("glGetInternalformativ pname 0x%x -> %d", pname, params[0]);
}
EXPORT void glGetPointerv(unsigned pname, void **params) {
    (void)pname;
    if (params) *params = 0;
}

static int g_nextId = 1;
static int newId(void) { return g_nextId++; }

EXPORT const unsigned char *glGetString(unsigned name) {
    switch (name) {
        /* The version this null GLES claims is the one whose limits it answers:
         * OpenGL ES 3.2, at that specification's minimum values (see
         * glGetIntegerv). 3.2 rather than 3.0 because a real Android GPU
         * exposes 3.2 and a title's shaders may need what only 3.2 has —
         * GameBase's pbr pipelines use cube-array textures, and naga refuses
         * them under a GLSL ES 3.00 profile ("The selected version doesn't
         * support Features(CUBE_TEXTURES_ARRAY)"). Claiming 3.2 is only honest
         * if the numbers below are 3.2's floors, not 3.0's. */
        case GL_EXTENSIONS: {
            static char all[512];
            size_t at = 0;
            if (!all[0]) {
                for (int i = 0; i < EXTENSION_COUNT && at + 64 < sizeof all; i++) {
                    at += (size_t)snprintf(all + at, sizeof all - at, "%s%s", i ? " " : "", kExtensions[i]);
                }
            }
            return (const unsigned char *)all;
        }
        case GL_VERSION: return (const unsigned char *)("OpenGL ES 3.2 mockgles " MOCKGLES_ID);
        case GL_VENDOR: return (const unsigned char *)"mockgles";
        case GL_RENDERER: return (const unsigned char *)"mockgles (null GLES)";
        case GL_SHADING_LANGUAGE_VERSION: return (const unsigned char *)"OpenGL ES GLSL ES 3.20";
        default: return (const unsigned char *)"mockgles";
    }
}

EXPORT unsigned glGetError(void) { return 0; }
EXPORT unsigned glCreateShader(unsigned type) { (void)type; return (unsigned)newId(); }
EXPORT unsigned glCreateProgram(void) { return (unsigned)newId(); }
EXPORT int glGetUniformLocation(unsigned program, const char *name) { (void)program; (void)name; return newId(); }
EXPORT unsigned glCheckFramebufferStatus(unsigned target) { (void)target; return GL_FRAMEBUFFER_COMPLETE; }
EXPORT unsigned char glIsTexture(unsigned texture) { (void)texture; return 1; }

EXPORT void glGetShaderiv(unsigned shader, unsigned pname, int *params) {
    (void)shader;
    if (!params) return;
    switch (pname) {
        case GL_COMPILE_STATUS: *params = GL_TRUE; break;
        default: *params = 0; break;
    }
}
EXPORT void glGetProgramiv(unsigned program, unsigned pname, int *params) {
    (void)program;
    if (!params) return;
    switch (pname) {
        case GL_LINK_STATUS: *params = GL_TRUE; break;
        case GL_ACTIVE_UNIFORMS:
        case GL_ACTIVE_ATTRIBUTES: *params = 0; break;
        case GL_ACTIVE_UNIFORM_MAX_LENGTH:
        case GL_ACTIVE_ATTRIBUTE_MAX_LENGTH: *params = 64; break;
        default: *params = 0; break;
    }
}
EXPORT void glGetIntegerv(unsigned pname, int *params) {
    VLOG("glGetIntegerv enter 0x%x params=%p", pname, (void *)params);
    if (!params) return;

    switch (pname) {
        case GL_MAX_TEXTURE_SIZE: *params = 4096; break;
        case GL_MAX_CUBE_MAP_TEXTURE_SIZE: *params = 4096; break;
        case GL_MAX_RENDERBUFFER_SIZE: *params = 4096; break;
        case GL_MAX_VERTEX_ATTRIBS: *params = 16; break;
        case GL_MAX_TEXTURE_IMAGE_UNITS: *params = 16; break;
        case GL_MAX_VERTEX_TEXTURE_IMAGE_UNITS: *params = 16; break;
        case GL_MAX_COMBINED_TEXTURE_IMAGE_UNITS: *params = 32; break;
        case GL_MAX_VERTEX_UNIFORM_VECTORS: *params = 256; break;
        case GL_MAX_FRAGMENT_UNIFORM_VECTORS: *params = 256; break;
        /* Uniform blocks, at the numbers the OpenGL ES 3.0.6 specification
         * guarantees (§6.2 "State Tables", Table 6.31/6.32 "Implementation
         * Dependent … Shader Limits", column "Minimum Value"): 12 vertex and
         * 12 fragment uniform buffers per program, 24 combined, 24 uniform
         * buffer binding points on the context, a 16384-basic-machine-unit
         * block, and 1024/896 uniform components per stage. These are not
         * tuned to an app: they are the floor every ES 3.0 driver must meet,
         * and 0 is a value no ES 3.0 driver can report. wgpu's GL backend
         * derives max_dynamic_uniform_buffers_per_pipeline_layout from them
         * (a 0 there makes every bind-group layout with a dynamic offset
         * invalid), and Skia's caps table reads the same values. */
        /* The per-fragment-output and attachment limits, again the ES 3.0
         * minima (§6.2 Table 6.26/6.28: MAX_DRAW_BUFFERS 4, MAX_COLOR_
         * ATTACHMENTS 4). wgpu derives `max_color_attachments` from them and
         * refuses every render pipeline with a colour target when they are 0
         * ("The number of color attachments 1 exceeds the limit 0"). */
        /* ES 3.1's MAX_VERTEX_ATTRIB_STRIDE (floor 2048, §6.2 Table 20.43
         * "Implementation Dependent Vertex Shader Limits") and MAX_VERTEX_
         * ATTRIB_BINDINGS (floor 16, same table). wgpu derives its max_vertex_
         * buffer_array_stride and max_vertex_buffers from them, and refuses
         * every vertex-buffer layout when they read 0 ("Vertex buffer 0 stride
         * 88 exceeds the limit 0"). glow 0.14 asks for the stride under
         * 0x82E5, so that name is answered as the same limit. */
        case 0x88E5: *params = 2048; break;   /* GL_MAX_VERTEX_ATTRIB_STRIDE */
        case 0x82E5: *params = 2048; break;   /* the stride, under glow's name */
        case 0x82DA: *params = 16; break;     /* GL_MAX_VERTEX_ATTRIB_BINDINGS */
        case 0x8B4B: *params = 1024; break;   /* GL_MAX_VERTEX_UNIFORM_COMPONENTS */
        case 0x8824: *params = 8; break;      /* GL_MAX_DRAW_BUFFERS (ES 3.2 min) */
        case 0x8CDF: *params = 8; break;      /* GL_MAX_COLOR_ATTACHMENTS (ES 3.2 min) */
        case 0x8A2B: *params = 12; break;     /* GL_MAX_VERTEX_UNIFORM_BLOCKS */
        case 0x8A2D: *params = 12; break;     /* GL_MAX_FRAGMENT_UNIFORM_BLOCKS */
        case 0x8A2E: *params = 60; break;     /* GL_MAX_COMBINED_UNIFORM_BLOCKS (ES 3.2 min) */
        case 0x8A2F: *params = 72; break;     /* GL_MAX_UNIFORM_BUFFER_BINDINGS (ES 3.2 min) */
        case 0x8A30: *params = 16384; break;  /* GL_MAX_UNIFORM_BLOCK_SIZE */
        case 0x8A34: *params = 256; break;    /* GL_UNIFORM_BUFFER_OFFSET_ALIGNMENT */
        case 0x8B4A: *params = 1024; break;   /* GL_MAX_VERTEX_UNIFORM_COMPONENTS */
        case 0x8B49: *params = 896; break;    /* GL_MAX_FRAGMENT_UNIFORM_COMPONENTS */
        case GL_MAX_VARYING_VECTORS: *params = 16; break;
        case GL_MAX_SAMPLES: *params = 4; break;
        case 0x80A9: *params = 1; break; /* GL_SAMPLES of the default framebuffer */
        case GL_MAX_VIEWPORT_DIMS: params[0] = 16384; params[1] = 16384; break;
        case GL_NUM_COMPRESSED_TEXTURE_FORMATS: *params = 0; break;
        case GL_MAX_3D_TEXTURE_SIZE: *params = 2048; break;
        case 0x821D: *params = EXTENSION_COUNT; break; /* GL_NUM_EXTENSIONS */
        /* The integer form of the same version GL_VERSION spells out. A renderer
         * that parses the string and one that asks these two must agree: through
         * ES 2 there was only the string, so 3.x added these, and an engine that
         * reads them and gets 0 reads "OpenGL version: 0.0" — SuperTuxKart's
         * Irrlicht then logged "OpenGL: OpenGL version is too old!" and shut down
         * after ~1,100 frames of a 3.2-capable context. */
        case 0x821B: *params = 3; break; /* GL_MAJOR_VERSION */
        case 0x821C: *params = 2; break; /* GL_MINOR_VERSION */
        /* counts: a renderer that gets a non-zero count from these walks an
         * array it never filled, so they must say "none" */
        case 0x87FE: /* GL_NUM_PROGRAM_BINARY_FORMATS */
        case 0x87FF: /* GL_PROGRAM_BINARY_FORMATS (none written) */
        case 0x8DF9: /* GL_NUM_SHADER_BINARY_FORMATS */
        case 0x8DF8: /* GL_SHADER_BINARY_FORMATS */
            *params = 0;
            break;
        /* GL 4.3 limits, in case a caps builder asks */
        case 0x931D: /* GL_MAX_FRAMEBUFFER_WIDTH */
        case 0x931E: /* GL_MAX_FRAMEBUFFER_HEIGHT */
            *params = 4096;
            break;
        case 0x931F: *params = 256; break; /* GL_MAX_FRAMEBUFFER_LAYERS */
        case 0x9320: *params = 4; break;   /* GL_MAX_FRAMEBUFFER_SAMPLES */
        case 0x82E8: *params = 0x7FFFFFFF; break; /* GL_MAX_ELEMENT_INDEX */
        /* the framebuffer a renderer wraps: an id of its own rather than 0,
         * so a renderer that treats 0 as "the window system's framebuffer"
         * (and asks the platform about it) wraps a framebuffer this null GLES
         * answers for */
        case 0x8CA6: *params = 0; break; /* GL_FRAMEBUFFER_BINDING */
        case GL_MAX_ARRAY_TEXTURE_LAYERS: *params = 256; break;
        case GL_UNPACK_ALIGNMENT:
        case GL_PACK_ALIGNMENT: *params = 4; break;
        /* the presented framebuffer: the mock EGL's surface is the panel */
        case GL_VIEWPORT:
        case GL_SCISSOR_BOX:
            params[0] = 0;
            params[1] = 0;
            params[2] = 1280;
            params[3] = 720;
            break;
        default: *params = 0; break;
    }
    VLOG("glGetIntegerv 0x%x -> %d", pname, *params);
}
EXPORT void glGetShaderPrecisionFormat(unsigned shadertype, unsigned precisiontype, int *range, int *precision) {
    (void)shadertype;
    (void)precisiontype;
    if (range) { range[0] = 23; range[1] = 23; }
    if (precision) *precision = 23;
}
EXPORT void glGetProgramInfoLog(unsigned program, int bufsize, int *length, char *log) {
    (void)program;
    if (length) *length = 0;
    if (log && bufsize > 0) log[0] = '\0';
}
EXPORT void glGetShaderInfoLog(unsigned shader, int bufsize, int *length, char *log) {
    (void)shader;
    if (length) *length = 0;
    if (log && bufsize > 0) log[0] = '\0';
}

/* Handles and reads: numbered, and zero-filled. */
EXPORT void glGenBuffers(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT void glGenFramebuffers(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT void glGenRenderbuffers(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT void glGenTextures(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT void glGetBufferParameteriv(unsigned target, unsigned pname, int *params) {
    (void)target;
    (void)pname;
    if (params) *params = 0;
}
EXPORT void glGetFramebufferAttachmentParameteriv(unsigned target, unsigned attachment, unsigned pname, int *params) {
    (void)target;
    (void)attachment;
    (void)pname;
    if (params) *params = 0;
}
EXPORT void glGetRenderbufferParameteriv(unsigned target, unsigned pname, int *params) {
    (void)target;
    (void)pname;
    if (params) *params = 0;
}
EXPORT void glReadPixels(int x, int y, int w, int h, unsigned format, unsigned type, void *pixels) {
    (void)x;
    (void)y;
    (void)format;
    (void)type;
    if (pixels && w > 0 && h > 0) {
        /* one byte per pixel is enough for a caller that only wants "pixels" */
        unsigned char *p = (unsigned char *)pixels;
        for (long i = 0; i < (long)w * h; i++) p[i] = 0;
    }
}

/* GL ES 2.0 state queries. raylib (Glory of Rome) reads the default
 * framebuffer's state this way while it configures its own renderer; a renderer
 * that gets zeros for the matrices then draws nothing, so the identity is
 * answered where a matrix is asked for. */
EXPORT void glGetFloatv(unsigned pname, float *params) {
    static const float identity[16] = {1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1};
    if (!params) return;
    switch (pname) {
        case 0x0B21: *params = 1.0f; break;                   /* GL_LINE_WIDTH */
        case 0x0B22:                                          /* GL_LINE_WIDTH_RANGE */
        case 0x846E:                                          /* GL_ALIASED_LINE_WIDTH_RANGE */
            params[0] = 1.0f; params[1] = 1.0f; break;
        case 0x0B70: params[0] = 0.0f; params[1] = 1.0f; break; /* GL_DEPTH_RANGE */
        case 0x0B73: *params = 1.0f; break;                   /* GL_DEPTH_CLEAR_VALUE */
        case 0x0C22: params[0] = params[1] = params[2] = params[3] = 0.0f; break; /* GL_COLOR_CLEAR_VALUE */
        case 0x0BA6:                                          /* GL_MODELVIEW_MATRIX */
        case 0x0BA7:                                          /* GL_PROJECTION_MATRIX */
            for (int i = 0; i < 16; i++) params[i] = identity[i];
            break;
        default: *params = 0.0f; break;
    }
}
EXPORT void glGetBooleanv(unsigned pname, unsigned char *params) {
    (void)pname;
    if (params) *params = 0;
}

/* GL ES 3 objects. wgpu (GameBase's Bevy renderer) builds its pipelines out of
 * vertex-array objects, samplers, queries and transform feedbacks, and glow
 * refuses a zero name — so these hand out names rather than 0. */
EXPORT void glGenVertexArrays(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT void glDeleteVertexArrays(int n, const unsigned *ids) { (void)n; (void)ids; }
EXPORT void glBindVertexArray(unsigned array) { (void)array; }
EXPORT void glGenQueries(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT void glDeleteQueries(int n, const unsigned *ids) { (void)n; (void)ids; }
EXPORT void glBeginQuery(unsigned target, unsigned id) { (void)target; (void)id; }
EXPORT void glEndQuery(unsigned target) { (void)target; }
EXPORT void glGetQueryiv(unsigned target, unsigned pname, int *params) { (void)target; (void)pname; if (params) *params = 0; }
EXPORT void glGetQueryObjectuiv(unsigned id, unsigned pname, unsigned *params) { (void)id; (void)pname; if (params) *params = 0; }
EXPORT void glGenSamplers(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT void glDeleteSamplers(int n, const unsigned *ids) { (void)n; (void)ids; }
EXPORT void glBindSampler(unsigned unit, unsigned sampler) { (void)unit; (void)sampler; }
EXPORT void glSamplerParameteri(unsigned sampler, unsigned pname, int param) { (void)sampler; (void)pname; (void)param; }
EXPORT void glSamplerParameterf(unsigned sampler, unsigned pname, float param) { (void)sampler; (void)pname; (void)param; }
EXPORT void glSamplerParameteriv(unsigned sampler, unsigned pname, const int *params) { (void)sampler; (void)pname; (void)params; }
EXPORT void glGenTransformFeedbacks(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT void glDeleteTransformFeedbacks(int n, const unsigned *ids) { (void)n; (void)ids; }
EXPORT void glBindTransformFeedback(unsigned target, unsigned id) { (void)target; (void)id; }
EXPORT void glGenProgramPipelines(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT void glBindProgramPipeline(unsigned pipeline) { (void)pipeline; }
EXPORT void glDeleteProgramPipelines(int n, const unsigned *ids) { (void)n; (void)ids; }
EXPORT void glCreateVertexArrays(int n, unsigned *ids) { for (int i = 0; i < n; i++) ids[i] = (unsigned)newId(); }
EXPORT unsigned char glUnmapBuffer(unsigned target) { (void)target; return 1; }
EXPORT void glDeleteSync(void *sync) { (void)sync; }
EXPORT void glGetSynciv(void *sync, unsigned pname, int bufSize, int *length, int *values) {
    (void)sync;
    (void)pname;
    (void)bufSize;
    if (length) *length = 0;
    if (values) *values = 0;
}
EXPORT void glGetInteger64v(unsigned pname, long long *params) {
    if (!params) return;
    switch (pname) {
        /* The ES 3.0 spec asks for these in 64 bits: Table 6.32, minimum value
         * 16384 for MAX_UNIFORM_BLOCK_SIZE, 24 for MAX_UNIFORM_BUFFER_BINDINGS
         * (36 from ES 3.1 on, which this null GLES does not claim). */
        case 0x8A30: *params = 16384; break; /* GL_MAX_UNIFORM_BLOCK_SIZE */
        case 0x8A2F: *params = 72; break;    /* GL_MAX_UNIFORM_BUFFER_BINDINGS (ES 3.2 min) */
        default: *params = 0; break;
    }
}
EXPORT void glGetIntegeri_v(unsigned target, unsigned index, int *params) { (void)target; (void)index; if (params) *params = 0; }
EXPORT void glGetBooleani_v(unsigned target, unsigned index, unsigned char *params) { (void)target; (void)index; if (params) *params = 0; }
EXPORT void glDrawArraysInstanced(unsigned mode, int first, int count, int instances) { (void)mode; (void)first; (void)count; (void)instances; }
EXPORT void glDrawElementsInstanced(unsigned mode, int count, unsigned type, const void *indices, int instances) {
    (void)mode;
    (void)count;
    (void)type;
    (void)indices;
    (void)instances;
}
/* Constant vertex attributes: GL ES 2.0 §2.8 makes them core (glVertexAttrib1f..4f
 * and the *v forms), so a driver may not be missing them. Penguin Dash asks for
 * these two by name — they were the last two unresolved imports of the four
 * shipped titles, and an unresolved import is not a missing capability the title
 * could work around. Nothing reads the stored value on a null GLES that never
 * rasterises, which is the only reason keeping it would be dead weight; the call
 * itself must exist and return. */
EXPORT void glVertexAttrib3f(unsigned index, float x, float y, float z) {
    (void)index; (void)x; (void)y; (void)z;
}
EXPORT void glVertexAttrib4f(unsigned index, float x, float y, float z, float w) {
    (void)index; (void)x; (void)y; (void)z; (void)w;
}
EXPORT void glVertexAttribDivisor(unsigned index, unsigned divisor) { (void)index; (void)divisor; }
EXPORT void glVertexAttribIPointer(unsigned index, int size, unsigned type, int stride, const void *pointer) {
    (void)index;
    (void)size;
    (void)type;
    (void)stride;
    (void)pointer;
}
EXPORT void glDrawBuffers(int n, const unsigned *bufs) { (void)n; (void)bufs; }
EXPORT void glBlitFramebuffer(int sx0, int sy0, int sx1, int sy1, int dx0, int dy0, int dx1, int dy1, unsigned mask, unsigned filter) {
    (void)sx0;
    (void)sy0;
    (void)sx1;
    (void)sy1;
    (void)dx0;
    (void)dy0;
    (void)dx1;
    (void)dy1;
    (void)mask;
    (void)filter;
}
EXPORT void glTexStorage2D(unsigned target, int levels, unsigned format, int w, int h) {
    (void)target;
    (void)levels;
    (void)format;
    (void)w;
    (void)h;
}
EXPORT void glTexStorage3D(unsigned target, int levels, unsigned format, int w, int h, int d) {
    (void)target;
    (void)levels;
    (void)format;
    (void)w;
    (void)h;
    (void)d;
}
EXPORT void glBindBufferBase(unsigned target, unsigned index, unsigned buffer) { (void)target; (void)index; (void)buffer; }
EXPORT void glBindBufferRange(unsigned target, unsigned index, unsigned buffer, long offset, long size) {
    (void)target;
    (void)index;
    (void)buffer;
    (void)offset;
    (void)size;
}
EXPORT void glCopyBufferSubData(unsigned src, unsigned dst, long rs, long ds, long size) {
    (void)src;
    (void)dst;
    (void)rs;
    (void)ds;
    (void)size;
}

/* Everything else takes arguments and does nothing. */
#define NOOP(name) EXPORT void name(void) {}
NOOP(glBlendEquationSeparate)
NOOP(glBlendFuncSeparate)
NOOP(glClearDepthf)
NOOP(glDetachShader)
NOOP(glDepthFunc)
NOOP(glVertexAttrib1fv)
NOOP(glActiveTexture)
NOOP(glAttachShader)
NOOP(glBindAttribLocation)
NOOP(glBindBuffer)
NOOP(glBindFramebuffer)
NOOP(glBindRenderbuffer)
NOOP(glBindTexture)
NOOP(glBlendColor)
NOOP(glBlendEquation)
NOOP(glBlendFunc)
NOOP(glBufferData)
NOOP(glBufferSubData)
NOOP(glClear)
NOOP(glClearColor)
NOOP(glClearStencil)
NOOP(glColorMask)
NOOP(glCompileShader)
NOOP(glCompressedTexImage2D)
NOOP(glCompressedTexSubImage2D)
NOOP(glCopyTexSubImage2D)
NOOP(glCullFace)
NOOP(glDeleteBuffers)
NOOP(glDeleteFramebuffers)
NOOP(glDeleteProgram)
NOOP(glDeleteRenderbuffers)
NOOP(glDeleteShader)
NOOP(glDeleteTextures)
NOOP(glDepthMask)
NOOP(glDisable)
NOOP(glDisableVertexAttribArray)
NOOP(glDrawArrays)
NOOP(glDrawElements)
NOOP(glEnable)
NOOP(glEnableVertexAttribArray)
NOOP(glFinish)
NOOP(glFlush)
NOOP(glFramebufferRenderbuffer)
NOOP(glFramebufferTexture2D)
NOOP(glFrontFace)
NOOP(glGenerateMipmap)
NOOP(glLineWidth)
NOOP(glLinkProgram)
NOOP(glPixelStorei)
NOOP(glRenderbufferStorage)
NOOP(glScissor)
NOOP(glShaderSource)
NOOP(glStencilFunc)
NOOP(glStencilFuncSeparate)
NOOP(glStencilMask)
NOOP(glStencilMaskSeparate)
NOOP(glStencilOp)
NOOP(glStencilOpSeparate)
NOOP(glTexImage2D)
NOOP(glTexParameterf)
NOOP(glTexParameterfv)
NOOP(glTexParameteri)
NOOP(glTexParameteriv)
NOOP(glTexSubImage2D)
NOOP(glUniform1f)
NOOP(glUniform1fv)
NOOP(glUniform1i)
NOOP(glUniform1iv)
NOOP(glUniform2f)
NOOP(glUniform2fv)
NOOP(glUniform2i)
NOOP(glUniform2iv)
NOOP(glUniform3f)
NOOP(glUniform3fv)
NOOP(glUniform3i)
NOOP(glUniform3iv)
NOOP(glUniform4f)
NOOP(glUniform4fv)
NOOP(glUniform4i)
NOOP(glUniform4iv)
NOOP(glUniformMatrix2fv)
NOOP(glUniformMatrix3fv)
NOOP(glUniformMatrix4fv)
NOOP(glUseProgram)
NOOP(glVertexAttrib1f)
NOOP(glVertexAttrib2fv)
NOOP(glVertexAttrib3fv)
NOOP(glVertexAttrib4fv)
NOOP(glVertexAttribPointer)
NOOP(glViewport)

/* Entry points Unity 2018 resolves dynamically from libGLESv2.so. A missing
 * export leaves Unity's function pointer null and the engine jumps to 0, so
 * every name its GL loader looks up has a stub here. */
static unsigned char g_mockMap[1 << 20];
EXPORT void *glMapBufferOES(void) { return g_mockMap; }
EXPORT void *glMapBufferRangeEXT(void) { return g_mockMap; }
EXPORT unsigned char glUnmapBufferEXT(void) { return 1; }
EXPORT unsigned char glUnmapBufferOES(void) { return 1; }
EXPORT void glGetTexParameteriv(unsigned target, unsigned pname, int *params) {
    (void)target;
    (void)pname;
    if (params) *params = 0;
}
EXPORT void glGetTextureParameteriv(unsigned texture, unsigned pname, int *params) {
    (void)texture;
    (void)pname;
    if (params) *params = 0;
}
EXPORT void glGetActiveAttrib(unsigned program, unsigned index, int bufSize, int *length, int *size, unsigned *type,
                              char *name) {
    (void)program;
    (void)index;
    if (length) *length = 0;
    if (size) *size = 0;
    if (type) *type = 0;
    if (name && bufSize > 0) name[0] = 0;
}
EXPORT void glGetActiveUniform(unsigned program, unsigned index, int bufSize, int *length, int *size, unsigned *type,
                               char *name) {
    (void)program;
    (void)index;
    if (length) *length = 0;
    if (size) *size = 0;
    if (type) *type = 0;
    if (name && bufSize > 0) name[0] = 0;
}
EXPORT void glGetActiveUniformBlockName(unsigned program, unsigned index, int bufSize, int *length, char *name) {
    (void)program;
    (void)index;
    if (length) *length = 0;
    if (name && bufSize > 0) name[0] = 0;
}
EXPORT void glGetActiveUniformBlockiv(unsigned program, unsigned index, unsigned pname, int *params) {
    (void)program;
    (void)index;
    (void)pname;
    if (params) *params = 0;
}
EXPORT void glGetActiveUniformsiv(unsigned program, int count, const unsigned *indices, unsigned pname, int *params) {
    int i;
    (void)program;
    (void)indices;
    (void)pname;
    if (params)
        for (i = 0; i < count; i++) params[i] = 0;
}
EXPORT void glGetObjectLabel(unsigned identifier, unsigned name, int bufSize, int *length, char *label) {
    (void)identifier;
    (void)name;
    if (length) *length = 0;
    if (label && bufSize > 0) label[0] = 0;
}
EXPORT void glGetObjectLabelEXT(unsigned identifier, unsigned name, int bufSize, int *length, char *label) {
    (void)identifier;
    (void)name;
    if (length) *length = 0;
    if (label && bufSize > 0) label[0] = 0;
}
EXPORT void glGetObjectLabelKHR(unsigned identifier, unsigned name, int bufSize, int *length, char *label) {
    (void)identifier;
    (void)name;
    if (length) *length = 0;
    if (label && bufSize > 0) label[0] = 0;
}
EXPORT void glGetProgramInterfaceiv(unsigned program, unsigned pname, unsigned prop, int *params) {
    (void)program;
    (void)pname;
    (void)prop;
    if (params) *params = 0;
}
EXPORT void glGetProgramResourceName(unsigned program, unsigned interface, unsigned index, int bufSize, int *length,
                                     char *name) {
    (void)program;
    (void)interface;
    (void)index;
    if (length) *length = 0;
    if (name && bufSize > 0) name[0] = 0;
}
EXPORT void glGetProgramResourceiv(unsigned program, unsigned interface, unsigned index, int propCount,
                                   const unsigned *props, int bufSize, int *length, int *params) {
    int i;
    (void)program;
    (void)interface;
    (void)index;
    (void)props;
    if (length) *length = 0;
    if (params)
        for (i = 0; i < bufSize; i++) params[i] = 0;
}
EXPORT void glGetQueryObjectui64vEXT(unsigned id, unsigned pname, unsigned long long *params) {
    (void)id;
    (void)pname;
    if (params) *params = 0;
}
EXPORT void glGetQueryObjectui64vNV(unsigned id, unsigned pname, unsigned long long *params) {
    (void)id;
    (void)pname;
    if (params) *params = 0;
}
EXPORT void glGetUniformIndices(unsigned program, int count, const char *const *names, unsigned *indices) {
    int i;
    (void)program;
    (void)names;
    if (indices)
        for (i = 0; i < count; i++) indices[i] = 0;
}
EXPORT void glGetUniformiv(unsigned program, int location, int *params) {
    (void)program;
    (void)location;
    if (params) *params = 0;
}
EXPORT void glGetVertexAttribiv(unsigned index, unsigned pname, int *params) {
    (void)index;
    (void)pname;
    if (params) *params = 0;
}
NOOP(glBeginQueryEXT)
NOOP(glBindImageTexture)
NOOP(glBindVertexArrayOES)
NOOP(glBlendBarrierKHR)
NOOP(glBlendBarrierNV)
NOOP(glBlitFramebufferNV)
NOOP(glCopyImageSubData)
NOOP(glCopyImageSubDataEXT)
NOOP(glCopyImageSubDataOES)
NOOP(glCopyTexImage2D)
NOOP(glDebugMessageCallback)
NOOP(glDebugMessageCallbackKHR)
NOOP(glDebugMessageControl)
NOOP(glDebugMessageControlKHR)
NOOP(glDebugMessageInsert)
NOOP(glDebugMessageInsertKHR)
NOOP(glDeleteQueriesEXT)
NOOP(glDeleteVertexArraysOES)
NOOP(glDiscardFramebufferEXT)
NOOP(glDispatchCompute)
NOOP(glDispatchComputeIndirect)
NOOP(glDrawArraysIndirect)
NOOP(glDrawBuffersEXT)
NOOP(glDrawBuffersNV)
NOOP(glDrawElementsBaseVertexEXT)
NOOP(glDrawElementsBaseVertexOES)
NOOP(glDrawElementsIndirect)
NOOP(glDrawElementsInstancedBaseVertexEXT)
NOOP(glDrawElementsInstancedBaseVertexOES)
NOOP(glEndQueryEXT)
NOOP(glFlushMappedBufferRange)
NOOP(glFlushMappedBufferRangeEXT)
NOOP(glFramebufferTexture)
NOOP(glFramebufferTexture2DMultisampleEXT)
NOOP(glFramebufferTexture2DMultisampleIMG)
NOOP(glFramebufferTexture3D)
NOOP(glFramebufferTextureMultisampleMultiviewOVR)
NOOP(glFramebufferTextureMultiviewOVR)
NOOP(glGenQueriesEXT)
NOOP(glGenVertexArraysOES)
NOOP(glGetProgramBinaryOES)
NOOP(glLabelObjectEXT)
NOOP(glMemoryBarrier)
NOOP(glObjectLabel)
NOOP(glObjectLabelKHR)
NOOP(glPatchParameteri)
NOOP(glPatchParameteriEXT)
NOOP(glPatchParameteriOES)
NOOP(glPolygonOffset)
NOOP(glPopDebugGroup)
NOOP(glPopDebugGroupKHR)
NOOP(glPopGroupMarkerEXT)
NOOP(glProgramBinaryOES)
NOOP(glProgramUniform1fv)
NOOP(glProgramUniform1iv)
NOOP(glProgramUniform1uiv)
NOOP(glProgramUniform2fv)
NOOP(glProgramUniform2iv)
NOOP(glProgramUniform2uiv)
NOOP(glProgramUniform3fv)
NOOP(glProgramUniform3iv)
NOOP(glProgramUniform3uiv)
NOOP(glProgramUniform4fv)
NOOP(glProgramUniform4iv)
NOOP(glProgramUniform4uiv)
NOOP(glProgramUniformMatrix2fv)
NOOP(glProgramUniformMatrix2x3fv)
NOOP(glProgramUniformMatrix2x4fv)
NOOP(glProgramUniformMatrix3fv)
NOOP(glProgramUniformMatrix3x2fv)
NOOP(glProgramUniformMatrix3x4fv)
NOOP(glProgramUniformMatrix4fv)
NOOP(glProgramUniformMatrix4x2fv)
NOOP(glProgramUniformMatrix4x3fv)
NOOP(glPushDebugGroup)
NOOP(glPushDebugGroupKHR)
NOOP(glPushGroupMarkerEXT)
NOOP(glReadBufferNV)
NOOP(glRenderbufferStorageMultisampleAPPLE)
NOOP(glRenderbufferStorageMultisampleEXT)
NOOP(glRenderbufferStorageMultisampleIMG)
NOOP(glRenderbufferStorageMultisampleNV)
NOOP(glResolveMultisampleFramebufferAPPLE)
NOOP(glTexBuffer)
NOOP(glTexBufferEXT)
NOOP(glTexImage2DMultisample)
NOOP(glTexImage3DOES)
NOOP(glTexPageCommitmentARB)
NOOP(glTexPageCommitmentEXT)
NOOP(glTexStorage2DEXT)
NOOP(glTexStorage2DMultisample)
NOOP(glTexStorage3DEXT)
NOOP(glTexStorage3DMultisample)
NOOP(glTexSubImage3DOES)
NOOP(glTextureView)
NOOP(glTextureViewEXT)
NOOP(glTextureViewOES)
NOOP(glValidateProgram)

/* GLES 3.0/3.1 entry points Godot 3.x/4.x import. */
EXPORT void glReadBuffer(unsigned mode) { (void)mode; }
EXPORT void glVertexAttribI4ui(unsigned index, unsigned x, unsigned y, unsigned z, unsigned w) {
    (void)index; (void)x; (void)y; (void)z; (void)w;
}
EXPORT void glInvalidateFramebuffer(unsigned target, int count, const void *attachments) {
    (void)target; (void)count; (void)attachments;
}
EXPORT void glClearBufferfv(unsigned buffer, int drawbuffer, const float *value) {
    (void)buffer; (void)drawbuffer; (void)value;
}
EXPORT void glTexImage3D(unsigned target, int level, int internalformat, int width, int height, int depth, int border,
                         unsigned format, unsigned type, const void *pixels) {
    (void)target; (void)level; (void)internalformat; (void)width; (void)height; (void)depth; (void)border;
    (void)format; (void)type; (void)pixels;
}
EXPORT void glCompressedTexSubImage3D(unsigned target, int level, int x, int y, int z, int width, int height,
                                      int depth, unsigned format, int imageSize, const void *data) {
    (void)target; (void)level; (void)x; (void)y; (void)z; (void)width; (void)height; (void)depth;
    (void)format; (void)imageSize; (void)data;
}
EXPORT void glTexSubImage3D(unsigned target, int level, int x, int y, int z, int width, int height, int depth,
                            unsigned format, unsigned type, const void *pixels) {
    (void)target; (void)level; (void)x; (void)y; (void)z; (void)width; (void)height; (void)depth;
    (void)format; (void)type; (void)pixels;
}
EXPORT void glFramebufferTextureLayer(unsigned target, unsigned attachment, unsigned texture, int level, int layer) {
    (void)target; (void)attachment; (void)texture; (void)level; (void)layer;
}
EXPORT void glBeginTransformFeedback(unsigned mode) { (void)mode; }
EXPORT void glEndTransformFeedback(void) {}
EXPORT void glUniform1ui(int location, unsigned v0) { (void)location; (void)v0; }
EXPORT void glUniform1uiv(int location, int count, const unsigned *value) {
    (void)location; (void)count; (void)value;
}
EXPORT void glRenderbufferStorageMultisample(unsigned target, int samples, unsigned internalformat, int width,
                                             int height) {
    (void)target; (void)samples; (void)internalformat; (void)width; (void)height;
}
EXPORT void glProgramBinary(unsigned program, unsigned format, const void *binary, int length) {
    (void)program; (void)format; (void)binary; (void)length;
}
EXPORT void glGetProgramBinary(unsigned program, int bufSize, int *length, unsigned *format, void *binary) {
    (void)program; (void)bufSize; (void)format; (void)binary;
    if (length) *length = 0;
}
EXPORT void glUniformBlockBinding(unsigned program, unsigned blockIndex, unsigned binding) {
    (void)program; (void)blockIndex; (void)binding;
}
EXPORT void glTransformFeedbackVaryings(unsigned program, int count, const char *const *varyings,
                                        unsigned bufferMode) {
    (void)program; (void)count; (void)varyings; (void)bufferMode;
}
EXPORT void glProgramParameteri(unsigned program, unsigned pname, int value) {
    (void)program; (void)pname; (void)value;
}
EXPORT void glGetShaderSource(unsigned shader, int bufSize, int *length, char *source) {
    (void)shader; (void)bufSize; (void)source;
    if (length) *length = 0;
}
EXPORT void glVertexAttribI4i(unsigned index, int x, int y, int z, int w) {
    (void)index; (void)x; (void)y; (void)z; (void)w;
}
EXPORT void glUniform2ui(int location, unsigned v0, unsigned v1) { (void)location; (void)v0; (void)v1; }
EXPORT void glUniform3ui(int location, unsigned v0, unsigned v1, unsigned v2) {
    (void)location; (void)v0; (void)v1; (void)v2;
}
EXPORT void glUniform4ui(int location, unsigned v0, unsigned v1, unsigned v2, unsigned v3) {
    (void)location; (void)v0; (void)v1; (void)v2; (void)v3;
}
EXPORT void glUniform2uiv(int location, int count, const unsigned *value) {
    (void)location; (void)count; (void)value;
}
EXPORT void glUniform3uiv(int location, int count, const unsigned *value) {
    (void)location; (void)count; (void)value;
}
EXPORT void glUniform4uiv(int location, int count, const unsigned *value) {
    (void)location; (void)count; (void)value;
}
