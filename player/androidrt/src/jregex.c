/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* jregex.c — see jregex.h. A backtracking matcher over the Java subset of the
 * syntax, with a step budget: the handheld must never hang on a page's or an
 * app's pattern, and the caller turns a spent budget into the exception a Java
 * program would see.
 */
#include "jregex.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

/* Java itself has no 32-group limit: an app's syntax highlighter compiles a
 * keyword alternation as one group per word (the Editor's is over a thousand),
 * and a 32-group cap turned that into a PatternSyntaxException in its
 * constructor, before its window could be built. The per-match caps array is
 * sized from the pattern's own group count (jregex.h), so this only bounds what
 * one hostile pattern can ask the compiler to allocate — not every Matcher. */
#define JRE_MAX_GROUPS 8192
#define JRE_INF        1000000
#define JRE_MAX_STEPS  2000000
#define JRE_MAX_DEPTH  360
#define JRE_MAX_NODES  20000

enum {
    N_CHAR = 1,
    N_ANY,
    N_CLASS,
    N_BOL,
    N_EOL,
    N_TEXT_START,
    N_TEXT_END,   /* \z */
    N_TEXT_END_Z, /* \Z */
    N_WORDB,
    N_NWORDB,
    N_GROUP_OPEN,
    N_GROUP_CLOSE,
    N_BACKREF,   /* 1..\9: the text the referenced group captured */
    N_ALT,
    N_REPEAT,
    N_AGAIN,   /* a repetition's body has matched: one more, or go on? */
    N_LOOK,
    N_PROP    /* \p{...}: a property the class or atom asks about */
};

typedef struct JreNode {
    int op;
    struct JreNode *next;
    const struct JreNode *sub;
    const struct JreNode *alt;
    unsigned char set[32];
    int neg;
    int prop;    /* \p{...}: the property's index (see kProps) */
    int pneg;    /* \P{...}: the property negated */
    int min, max, greedy;
    int group;
    int look_neg;
    int fold;
    int dotall;
    int multiline;
    unsigned char bytes[4];
    int len;
    /* dyn is what a repetition's body goes on with once it has matched: the
     * dynamic continuation of the enclosing call, held on a stack-local node
     * so a repeat does not need a closure. */
    const struct JreNode *dyn;
    struct JreNode *tail;       /* end of the sub-chain, for splicing a continuation */
    struct JreNode *tail2;      /* and of the alternative's right branch */
    struct JreNode *poolNext;   /* the compile's own list, so nodes never move */
} JreNode;

struct JreProg {
    JreNode *root;
    JreNode *all;
    int count;
    char *pattern;
    int flags;
    int groups;
    int repeats;
};

typedef struct {
    const char *s;
    int pos, len;
    int flags;
    int groups;
    int repeats;
    int at;
    char err[120];
    int failed;
    JreProg *prog;
} Parser;

/* ── node pool ───────────────────────────────────────────────────── */

static JreNode *newNode(Parser *p) {
    JreProg *prog = p->prog;
    JreNode *n;
    if (prog->count >= JRE_MAX_NODES) {
        p->failed = 1;
        p->at = p->pos;
        snprintf(p->err, sizeof p->err, "pattern is too large");
        return NULL;
    }
    /* One allocation per node, kept on the compile's own list: a growing pool
     * would move the nodes an enclosing parse is still holding pointers to. */
    n = calloc(1, sizeof *n);
    if (!n) { p->failed = 1; snprintf(p->err, sizeof p->err, "out of memory"); return NULL; }
    prog->count++;
    n->poolNext = prog->all;
    prog->all = n;
    n->min = n->max = 1;
    return n;
}

static void fail(Parser *p, const char *what) {
    if (p->failed) return;
    p->failed = 1;
    p->at = p->pos;
    /* what is a caller's 200-byte message and err holds 120. */
    snprintf(p->err, sizeof p->err, "%.*s", (int)sizeof p->err - 1, what);
}


/* A sub-chain's last node is where the construct's continuation gets spliced
 * while it is being matched: `(a+)+b` hands the group's end to the outer
 * repetition's "another one?" node, which is only known at match time. */
static JreNode *chainTail(JreNode *chain) {
    JreNode *n = chain;
    if (!n) return NULL;
    while (n->next) n = n->next;
    return n;
}

/* ── character helpers ──────────────────────────────────────────── */

static int isWordByte(unsigned char c) {
    return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_';
}

static int isSpaceByte(unsigned char c) {
    return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == 11;
}

static unsigned char oppositeCase(unsigned char c) {
    if (c >= 'a' && c <= 'z') return (unsigned char)(c - 'a' + 'A');
    if (c >= 'A' && c <= 'Z') return (unsigned char)(c - 'A' + 'a');
    return c;
}

static void setAdd(unsigned char *set, unsigned char c, int fold) {
    set[c >> 3] |= (unsigned char)(1u << (c & 7));
    if (fold) {
        unsigned char o = oppositeCase(c);
        set[o >> 3] |= (unsigned char)(1u << (o & 7));
    }
}

static int setHas(const unsigned char *set, unsigned char c) {
    return (set[c >> 3] >> (c & 7)) & 1;
}

/* A UTF-8 character's length from its first byte (1 for ASCII and for a stray
 * continuation byte, so a malformed string still advances). */
static int charLen(const char *t, int pos, int end) {
    unsigned char c = (unsigned char)t[pos];
    int n, i;
    if (c < 0xc0) return 1;
    if ((c & 0xe0) == 0xc0) n = 2;
    else if ((c & 0xf0) == 0xe0) n = 3;
    else if ((c & 0xf8) == 0xf0) n = 4;
    else return 1;
    if (pos + n > end) return 1;
    for (i = 1; i < n; i++)
        if (((unsigned char)t[pos + i] & 0xc0) != 0x80) return 1;
    return n;
}

/* ── \p{...}: Java's Unicode property classes ─────────────────────
 *
 * A class here is a 256-bit set of bytes, so its literals are ASCII; a
 * property is asked about a whole character instead, which is why a class can
 * carry property terms beside its bytes (N_PROP nodes, asked about the decoded
 * code point). The classification is exact for ASCII and Latin-1; above those
 * it follows the blocks an app's text lives in (the Latin, Greek, Cyrillic,
 * Hebrew, Arabic, Devanagari, Thai, Hangul, Hiragana, Katakana and Han letter
 * blocks, combining marks, and the punctuation, symbol, number and private-use
 * blocks), and a code point outside every one of them is classified as an
 * unassigned code point. Java's names are read as letters and digits in any
 * case, with spaces, '_' or '-' between words, and `sc=`, `gc=`, `blk=` plus
 * their long forms pick the family a name means.
 */

/* Unicode's general categories, one bit each. */
enum {
    C_LU, C_LL, C_LT, C_LM, C_LO,
    C_MN, C_MC, C_ME,
    C_ND, C_NL, C_NO,
    C_PC, C_PD, C_PS, C_PE, C_PI, C_PF, C_PO,
    C_SM, C_SC, C_SK, C_SO,
    C_ZS, C_ZL, C_ZP,
    C_CC, C_CF, C_CO, C_CN
};
#define CAT(c) (1u << (c))

/* A property's family, and what each family needs. */
enum { PK_CAT, PK_POSIX, PK_BINARY, PK_JAVA, PK_SCRIPT, PK_BLOCK };

/* Java's POSIX classes (US-ASCII only), its java.lang.Character tests, and
 * the scripts this runtime classifies. */
enum {
    PX_LOWER, PX_UPPER, PX_ASCII, PX_ALPHA, PX_DIGIT, PX_ALNUM, PX_PUNCT,
    PX_GRAPH, PX_PRINT, PX_BLANK, PX_CNTRL, PX_XDIGIT, PX_SPACE
};
enum {
    B_ALPHABETIC, B_LETTER, B_IDEOGRAPHIC, B_LOWERCASE, B_UPPERCASE, B_TITLECASE,
    B_PUNCTUATION, B_CONTROL, B_WHITE_SPACE, B_DIGIT, B_HEX_DIGIT, B_JOIN_CONTROL,
    B_NONCHARACTER, B_ASSIGNED, B_CASED, B_CASE_IGNORABLE, B_ASCII
};
enum {
    J_LOWER, J_UPPER, J_ALPHA, J_IDEO, J_TITLE, J_DIGIT, J_DEFINED, J_LETTER,
    J_LETTERORDIGIT, J_IDSTART, J_IDPART, J_UIDSTART, J_UIDPART, J_IGNORABLE,
    J_SPACECHAR, J_WHITESPACE, J_ISOCONTROL, J_MIRRORED
};
enum {
    S_LATIN, S_GREEK, S_CYRILLIC, S_ARMENIAN, S_HEBREW, S_ARABIC, S_DEVANAGARI,
    S_THAI, S_HIRAGANA, S_KATAKANA, S_HAN, S_HANGUL, S_GEORGIAN
};

typedef struct {
    const char *name;    /* normalized: lowercase letters and digits only */
    unsigned char kind;
    unsigned char ax;    /* the POSIX/binary/java test, or a script id */
    unsigned int a, b;   /* a category mask, or a block's code point range */
} JrePropDef;

static int propCategory(unsigned long cp);
static int scriptHas(int id, unsigned long cp);
static int binaryIn(int which, unsigned long cp);
static int javaIn(int which, unsigned long cp);

/* The names Java accepts, in the form the lookup compares them. */
static const JrePropDef kProps[] = {
    /* Unicode general categories, and the one-letter groups */
    { "lu", PK_CAT, 0, CAT(C_LU), 0 }, { "ll", PK_CAT, 0, CAT(C_LL), 0 },
    { "lt", PK_CAT, 0, CAT(C_LT), 0 }, { "lm", PK_CAT, 0, CAT(C_LM), 0 },
    { "lo", PK_CAT, 0, CAT(C_LO), 0 },
    { "l", PK_CAT, 0, CAT(C_LU) | CAT(C_LL) | CAT(C_LT) | CAT(C_LM) | CAT(C_LO), 0 },
    { "mn", PK_CAT, 0, CAT(C_MN), 0 }, { "mc", PK_CAT, 0, CAT(C_MC), 0 },
    { "me", PK_CAT, 0, CAT(C_ME), 0 }, { "m", PK_CAT, 0, CAT(C_MN) | CAT(C_MC) | CAT(C_ME), 0 },
    { "nd", PK_CAT, 0, CAT(C_ND), 0 }, { "nl", PK_CAT, 0, CAT(C_NL), 0 },
    { "no", PK_CAT, 0, CAT(C_NO), 0 }, { "n", PK_CAT, 0, CAT(C_ND) | CAT(C_NL) | CAT(C_NO), 0 },
    { "pc", PK_CAT, 0, CAT(C_PC), 0 }, { "pd", PK_CAT, 0, CAT(C_PD), 0 },
    { "ps", PK_CAT, 0, CAT(C_PS), 0 }, { "pe", PK_CAT, 0, CAT(C_PE), 0 },
    { "pi", PK_CAT, 0, CAT(C_PI), 0 }, { "pf", PK_CAT, 0, CAT(C_PF), 0 },
    { "po", PK_CAT, 0, CAT(C_PO), 0 },
    { "p", PK_CAT, 0, CAT(C_PC) | CAT(C_PD) | CAT(C_PS) | CAT(C_PE) | CAT(C_PI) | CAT(C_PF) | CAT(C_PO), 0 },
    { "sm", PK_CAT, 0, CAT(C_SM), 0 }, { "sc", PK_CAT, 0, CAT(C_SC), 0 },
    { "sk", PK_CAT, 0, CAT(C_SK), 0 }, { "so", PK_CAT, 0, CAT(C_SO), 0 },
    { "s", PK_CAT, 0, CAT(C_SM) | CAT(C_SC) | CAT(C_SK) | CAT(C_SO), 0 },
    { "zs", PK_CAT, 0, CAT(C_ZS), 0 }, { "zl", PK_CAT, 0, CAT(C_ZL), 0 },
    { "zp", PK_CAT, 0, CAT(C_ZP), 0 }, { "z", PK_CAT, 0, CAT(C_ZS) | CAT(C_ZL) | CAT(C_ZP), 0 },
    { "cc", PK_CAT, 0, CAT(C_CC), 0 }, { "cf", PK_CAT, 0, CAT(C_CF), 0 },
    { "co", PK_CAT, 0, CAT(C_CO), 0 },
    { "cn", PK_CAT, 0, CAT(C_CN), 0 },
    { "c", PK_CAT, 0, CAT(C_CC) | CAT(C_CF) | CAT(C_CO) | CAT(C_CN), 0 },
    /* Java's POSIX classes: US-ASCII only */
    { "lower", PK_POSIX, PX_LOWER, 0, 0 }, { "upper", PK_POSIX, PX_UPPER, 0, 0 },
    { "ascii", PK_POSIX, PX_ASCII, 0, 0 }, { "alpha", PK_POSIX, PX_ALPHA, 0, 0 },
    { "digit", PK_POSIX, PX_DIGIT, 0, 0 }, { "alnum", PK_POSIX, PX_ALNUM, 0, 0 },
    { "punct", PK_POSIX, PX_PUNCT, 0, 0 }, { "graph", PK_POSIX, PX_GRAPH, 0, 0 },
    { "print", PK_POSIX, PX_PRINT, 0, 0 }, { "blank", PK_POSIX, PX_BLANK, 0, 0 },
    { "cntrl", PK_POSIX, PX_CNTRL, 0, 0 }, { "xdigit", PK_POSIX, PX_XDIGIT, 0, 0 },
    { "space", PK_POSIX, PX_SPACE, 0, 0 },
    /* Unicode binary properties (Java's \p{Is…} names) */
    { "alphabetic", PK_BINARY, B_ALPHABETIC, 0, 0 }, { "letter", PK_BINARY, B_LETTER, 0, 0 },
    { "ideographic", PK_BINARY, B_IDEOGRAPHIC, 0, 0 },
    { "lowercase", PK_BINARY, B_LOWERCASE, 0, 0 }, { "uppercase", PK_BINARY, B_UPPERCASE, 0, 0 },
    { "titlecase", PK_BINARY, B_TITLECASE, 0, 0 },
    { "punctuation", PK_BINARY, B_PUNCTUATION, 0, 0 }, { "control", PK_BINARY, B_CONTROL, 0, 0 },
    { "whitespace", PK_BINARY, B_WHITE_SPACE, 0, 0 }, { "digit", PK_BINARY, B_DIGIT, 0, 0 },
    { "hexdigit", PK_BINARY, B_HEX_DIGIT, 0, 0 },
    { "joincontrol", PK_BINARY, B_JOIN_CONTROL, 0, 0 },
    { "noncharactercodepoint", PK_BINARY, B_NONCHARACTER, 0, 0 },
    { "assigned", PK_BINARY, B_ASSIGNED, 0, 0 }, { "cased", PK_BINARY, B_CASED, 0, 0 },
    { "caseignorable", PK_BINARY, B_CASE_IGNORABLE, 0, 0 },
    /* java.lang.Character's own tests */
    { "javalowercase", PK_JAVA, J_LOWER, 0, 0 }, { "javauppercase", PK_JAVA, J_UPPER, 0, 0 },
    { "javaalphabetic", PK_JAVA, J_ALPHA, 0, 0 },
    { "javaideographic", PK_JAVA, J_IDEO, 0, 0 }, { "javatitlecase", PK_JAVA, J_TITLE, 0, 0 },
    { "javadigit", PK_JAVA, J_DIGIT, 0, 0 }, { "javadefined", PK_JAVA, J_DEFINED, 0, 0 },
    { "javaletter", PK_JAVA, J_LETTER, 0, 0 },
    { "javaletterordigit", PK_JAVA, J_LETTERORDIGIT, 0, 0 },
    { "javajavaidentifierstart", PK_JAVA, J_IDSTART, 0, 0 },
    { "javajavaidentifierpart", PK_JAVA, J_IDPART, 0, 0 },
    { "javaunicodeidentifierstart", PK_JAVA, J_UIDSTART, 0, 0 },
    { "javaunicodeidentifierpart", PK_JAVA, J_UIDPART, 0, 0 },
    { "javaidentifierignorable", PK_JAVA, J_IGNORABLE, 0, 0 },
    { "javaspacechar", PK_JAVA, J_SPACECHAR, 0, 0 },
    { "javawhitespace", PK_JAVA, J_WHITESPACE, 0, 0 },
    { "javaisocontrol", PK_JAVA, J_ISOCONTROL, 0, 0 },
    { "javamirrored", PK_JAVA, J_MIRRORED, 0, 0 },
    /* Unicode scripts (\p{IsLatin}, \p{sc=Latin}) */
    { "latin", PK_SCRIPT, S_LATIN, 0, 0 }, { "greek", PK_SCRIPT, S_GREEK, 0, 0 },
    { "cyrillic", PK_SCRIPT, S_CYRILLIC, 0, 0 }, { "armenian", PK_SCRIPT, S_ARMENIAN, 0, 0 },
    { "hebrew", PK_SCRIPT, S_HEBREW, 0, 0 }, { "arabic", PK_SCRIPT, S_ARABIC, 0, 0 },
    { "devanagari", PK_SCRIPT, S_DEVANAGARI, 0, 0 }, { "thai", PK_SCRIPT, S_THAI, 0, 0 },
    { "hiragana", PK_SCRIPT, S_HIRAGANA, 0, 0 }, { "katakana", PK_SCRIPT, S_KATAKANA, 0, 0 },
    { "han", PK_SCRIPT, S_HAN, 0, 0 }, { "hangul", PK_SCRIPT, S_HANGUL, 0, 0 },
    { "georgian", PK_SCRIPT, S_GEORGIAN, 0, 0 },
    /* Unicode blocks (\p{InGreek}, \p{blk=Greek}) */
    { "basiclatin", PK_BLOCK, 0, 0x00, 0x7f },
    { "latin1supplement", PK_BLOCK, 0, 0x80, 0xff },
    { "latinextendeda", PK_BLOCK, 0, 0x100, 0x17f },
    { "latinextendedb", PK_BLOCK, 0, 0x180, 0x24f },
    { "combiningdiacriticalmarks", PK_BLOCK, 0, 0x300, 0x36f },
    { "greek", PK_BLOCK, 0, 0x370, 0x3ff }, { "greekandcoptic", PK_BLOCK, 0, 0x370, 0x3ff },
    { "cyrillic", PK_BLOCK, 0, 0x400, 0x4ff },
    { "armenian", PK_BLOCK, 0, 0x530, 0x58f },
    { "hebrew", PK_BLOCK, 0, 0x590, 0x5ff },
    { "arabic", PK_BLOCK, 0, 0x600, 0x6ff },
    { "devanagari", PK_BLOCK, 0, 0x900, 0x97f },
    { "thai", PK_BLOCK, 0, 0xe00, 0xe7f },
    { "generalpunctuation", PK_BLOCK, 0, 0x2000, 0x206f },
    { "currencysymbols", PK_BLOCK, 0, 0x20a0, 0x20cf },
    { "arrows", PK_BLOCK, 0, 0x2190, 0x21ff },
    { "mathematicaloperators", PK_BLOCK, 0, 0x2200, 0x22ff },
    { "hiragana", PK_BLOCK, 0, 0x3040, 0x309f },
    { "katakana", PK_BLOCK, 0, 0x30a0, 0x30ff },
    { "cjkunifiedideographs", PK_BLOCK, 0, 0x4e00, 0x9fff },
    { "hangulsyllables", PK_BLOCK, 0, 0xac00, 0xd7af },
    { "privateusearea", PK_BLOCK, 0, 0xe000, 0xf8ff },
    { "halfwidthandfullwidthforms", PK_BLOCK, 0, 0xff00, 0xffef },
    { "emoticons", PK_BLOCK, 0, 0x1f600, 0x1f64f },
    { NULL, 0, 0, 0, 0 }
};

/* A code point's general category (see the block map above). */
static int propCategory(unsigned long cp) {
    if (cp < 0x80) {
        if (cp >= 'A' && cp <= 'Z') return C_LU;
        if (cp >= 'a' && cp <= 'z') return C_LL;
        if (cp >= '0' && cp <= '9') return C_ND;
        if (cp < 0x20 || cp == 0x7f) return C_CC;
        switch (cp) {
        case ' ': return C_ZS;
        case '_': return C_PC;
        case '(': case '[': case '{': return C_PS;
        case ')': case ']': case '}': return C_PE;
        case '$': case '+': case '<': case '=': case '>': case '|': case '`': case '~': return C_SM;
        case '^': return C_SK;
        default: return C_PO;
        }
    }
    if (cp < 0xa0) return C_CC;
    if (cp == 0xa0) return C_ZS;
    if (cp == 0xad) return C_CF;
    if (cp == 0xaa || cp == 0xba) return C_LO;
    if (cp == 0xb5) return C_LL;
    if (cp == 0xb2 || cp == 0xb3 || cp == 0xb9 || (cp >= 0xbc && cp <= 0xbe)) return C_NO;
    if (cp == 0xb1 || cp == 0xd7 || cp == 0xf7 || cp == 0xac) return C_SM;
    if (cp == 0xa8 || cp == 0xaf || cp == 0xb4 || cp == 0xb8) return C_SK;
    if (cp == 0xa6 || cp == 0xa9 || cp == 0xae || cp == 0xb0) return C_SO;
    if (cp >= 0xa2 && cp <= 0xa5) return C_SC;
    if (cp == 0xab) return C_PI;
    if (cp == 0xbb) return C_PF;
    if ((cp >= 0xc0 && cp <= 0xd6) || (cp >= 0xd8 && cp <= 0xde)) return C_LU;
    if (cp >= 0xe0 && cp <= 0xff) return C_LL;
    if (cp == 0xdf) return C_LL;
    if (cp >= 0x100 && cp <= 0x2af) {
        /* Latin Extended-A and B, and IPA: a letter, upper or lower by the
         * range's own pairing */
        return ((cp & 1) == 0 ? C_LU : C_LL);
    }
    if (cp >= 0x300 && cp <= 0x36f) return C_MN;
    if (cp >= 0x370 && cp <= 0x3ff) {
        if (cp == 0x387) return C_PO;
        if (cp == 0x37e) return C_PO;
        if (cp == 0x386 || (cp >= 0x388 && cp <= 0x38a) || cp == 0x38c || cp == 0x38e ||
            cp == 0x38f || (cp >= 0x391 && cp <= 0x3a1) || (cp >= 0x3a3 && cp <= 0x3ab))
            return C_LU;
        if ((cp >= 0x3ac && cp <= 0x3ce) || cp == 0x390 || cp == 0x3b0) return C_LL;
        if (cp >= 0x3d0 && cp <= 0x3ef) return C_LL;
        if ((cp >= 0x37a && cp <= 0x37d) || cp == 0x37f || cp == 0x384 || cp == 0x385 ||
            (cp == 0x3f3) || (cp == 0x3f4))
            return C_LM;
        return C_SK;
    }
    if (cp >= 0x400 && cp <= 0x52f) {
        if ((cp >= 0x400 && cp <= 0x42f) || (cp >= 0x460 && cp <= 0x481) ||
            (cp >= 0x48a && cp <= 0x4bf) || cp == 0x4c0 || (cp >= 0x4c1 && cp <= 0x4ce))
            return (cp & 1) && cp < 0x480 ? C_LL : C_LU;
        if (cp == 0x484 || cp == 0x485) return C_LM;
        if (cp == 0x483 || cp == 0x486 || cp == 0x488 || cp == 0x489) return C_MN;
        return C_LL;
    }
    if (cp >= 0x591 && cp <= 0x5f4) {
        if ((cp >= 0x591 && cp <= 0x5bd) || cp == 0x5bf || cp == 0x5c1 || cp == 0x5c2 ||
            cp == 0x5c4 || cp == 0x5c5 || cp == 0x5c7)
            return C_MN;
        return C_LO;
    }
    if (cp >= 0x600 && cp <= 0x6ff) {
        if ((cp >= 0x610 && cp <= 0x61a) || (cp >= 0x64b && cp <= 0x65f) || cp == 0x670 ||
            (cp >= 0x6d6 && cp <= 0x6dc) || (cp >= 0x6df && cp <= 0x6e4) || cp == 0x6e7 ||
            cp == 0x6e8 || (cp >= 0x6ea && cp <= 0x6ed))
            return C_MN;
        if ((cp >= 0x660 && cp <= 0x669) || (cp >= 0x6f0 && cp <= 0x6f9)) return C_ND;
        if (cp == 0x60c || cp == 0x61b || cp == 0x61f || cp == 0x6d4) return C_PO;
        return C_LO;
    }
    if (cp >= 0x900 && cp <= 0x97f) {
        if ((cp >= 0x93c && cp <= 0x94f) || (cp >= 0x951 && cp <= 0x954) || cp == 0x955 ||
            cp == 0x956 || cp == 0x962 || cp == 0x963)
            return C_MN;
        if (cp >= 0x966 && cp <= 0x96f) return C_ND;
        if (cp == 0x964 || cp == 0x965) return C_PO;
        return C_LO;
    }
    if (cp >= 0xe00 && cp <= 0xe7f) {
        if ((cp >= 0xe31 && cp <= 0xe3a) || (cp >= 0xe47 && cp <= 0xe4e)) return C_MN;
        if (cp >= 0xe50 && cp <= 0xe59) return C_ND;
        if (cp == 0xe3f) return C_SC;
        return C_LO;
    }
    if (cp >= 0x1e00 && cp <= 0x1eff) return (cp & 1) ? C_LL : C_LU;
    if (cp >= 0x2000 && cp <= 0x206f) {
        if (cp <= 0x200a) return C_ZS;
        if (cp == 0x2028) return C_ZL;
        if (cp == 0x2029) return C_ZP;
        if (cp == 0x202f || cp == 0x205f) return C_ZS;
        if ((cp >= 0x200b && cp <= 0x200f) || (cp >= 0x202a && cp <= 0x202e) ||
            (cp >= 0x2060 && cp <= 0x2064))
            return C_CF;
        if (cp == 0x2010 || cp == 0x2011 || cp == 0x2012 || cp == 0x2013 || cp == 0x2014 ||
            cp == 0x2015 || cp == 0x2018 || cp == 0x2019 || cp == 0x201c || cp == 0x201d ||
            cp == 0x2020 || cp == 0x2021 || cp == 0x2022 || cp == 0x2025 || cp == 0x2026 ||
            cp == 0x2030 || cp == 0x2031 || cp == 0x2032 || cp == 0x2033 || cp == 0x203d ||
            cp == 0x2044 || cp == 0x2052 || cp == 0x2053)
            return C_PO;
        if (cp == 0x2016 || cp == 0x2017) return C_PO;
        if (cp == 0x201a) return C_PS;
        if (cp == 0x201b) return C_PI;
        if (cp == 0x201e) return C_PS;
        if (cp == 0x201f) return C_PI;
        if (cp == 0x2039) return C_PI;
        if (cp == 0x203a) return C_PF;
        if (cp == 0x203b || cp == 0x203c) return C_PO;
        if (cp == 0x203e) return C_PC;
        if (cp >= 0x203f && cp <= 0x2040) return C_PC;
        if (cp == 0x2041 || cp == 0x2042 || cp == 0x2043) return C_PO;
        if (cp == 0x2045) return C_PS;
        if (cp == 0x2046) return C_PE;
        if (cp == 0x2054) return C_PC;
        if (cp == 0x2056) return C_PE;
        if (cp >= 0x2058 && cp <= 0x205e) return C_PO;
        return C_PO;
    }
    if (cp >= 0x20a0 && cp <= 0x20cf) return C_SC;
    if (cp >= 0x2190 && cp <= 0x21ff) return C_SM;
    if (cp >= 0x2200 && cp <= 0x22ff) return C_SM;
    if (cp >= 0x2300 && cp <= 0x23ff) return C_SO;
    if (cp >= 0x2500 && cp <= 0x25ff) return C_SO;
    if (cp >= 0x2600 && cp <= 0x26ff) return C_SO;
    if (cp >= 0x2700 && cp <= 0x27bf) return C_SO;
    if (cp >= 0x2e80 && cp <= 0x2fdf) return C_SO;
    if (cp >= 0x3000 && cp <= 0x303f) {
        if (cp == 0x3000) return C_ZS;
        if (cp == 0x3001 || cp == 0x3002 || cp == 0x3003) return C_PO;
        if (cp == 0x3008) return C_PS;
        if (cp == 0x3009) return C_PE;
        if (cp == 0x300a) return C_PS;
        if (cp == 0x300b) return C_PE;
        if (cp == 0x300c) return C_PS;
        if (cp == 0x300d) return C_PE;
        if (cp == 0x300e) return C_PS;
        if (cp == 0x300f) return C_PE;
        if (cp == 0x3010) return C_PS;
        if (cp == 0x3011) return C_PE;
        if (cp == 0x3014) return C_PS;
        if (cp == 0x3015) return C_PE;
        if (cp == 0x3016) return C_PS;
        if (cp == 0x3017) return C_PE;
        if (cp == 0x3018) return C_PS;
        if (cp == 0x3019) return C_PE;
        if (cp == 0x301a) return C_PS;
        if (cp == 0x301b) return C_PE;
        if (cp == 0x301e || cp == 0x301f) return C_PE;
        if (cp >= 0x3021 && cp <= 0x3029) return C_NL;
        if (cp >= 0x302a && cp <= 0x302f) return C_MN;
        if (cp >= 0x3031 && cp <= 0x3035) return C_LM;
        if (cp == 0x3037) return C_SO;
        if (cp >= 0x3038 && cp <= 0x303a) return C_NL;
        if (cp == 0x303b) return C_LM;
        if (cp == 0x303c || cp == 0x303d) return C_PO;
        return C_SO;
    }
    if (cp >= 0x3040 && cp <= 0x309f) return (cp >= 0x3099 && cp <= 0x309a) ? C_MN : C_LO;
    if (cp >= 0x30a0 && cp <= 0x30ff) {
        if (cp == 0x30fb) return C_PO;
        if (cp == 0x30fc) return C_LM;
        return C_LO;
    }
    if (cp >= 0x3100 && cp <= 0x312f) return C_LO;
    if (cp >= 0x3130 && cp <= 0x318f) return C_LO;
    if (cp >= 0x31f0 && cp <= 0x31ff) return C_LO;
    if (cp >= 0x3200 && cp <= 0x4dbf) return C_SO;
    if (cp >= 0x4e00 && cp <= 0x9fff) return C_LO;
    if (cp >= 0xa000 && cp <= 0xa4cf) return C_LO;
    if (cp >= 0xac00 && cp <= 0xd7ff) return C_LO;
    if (cp >= 0xe000 && cp <= 0xf8ff) return C_CO;
    if (cp >= 0xf900 && cp <= 0xfaff) return C_LO;
    if (cp >= 0xfb00 && cp <= 0xfb06) return C_LL;
    if (cp >= 0xfb1d && cp <= 0xfb4f) return C_LO;
    if (cp >= 0xfb50 && cp <= 0xfdfd) return C_LO;
    if (cp >= 0xfe20 && cp <= 0xfe2f) return C_MN;
    if (cp >= 0xfe30 && cp <= 0xfe4f) return C_PO;
    if (cp >= 0xfe70 && cp <= 0xfefe) return C_LO;
    if (cp >= 0xff00 && cp <= 0xffef) {
        if (cp == 0xff3f) return C_PC;
        if ((cp >= 0xff10 && cp <= 0xff19) || (cp >= 0xff21 && cp <= 0xff3a) ||
            (cp >= 0xff41 && cp <= 0xff5a))
            return (cp >= 0xff10 && cp <= 0xff19) ? C_ND
                 : (cp >= 0xff21 && cp <= 0xff3a) ? C_LU : C_LL;
        return C_LO;
    }
    if (cp >= 0x1f000 && cp <= 0x1faff) return C_SO;
    if (cp >= 0x20000 && cp <= 0x2fa1f) return C_LO;
    if (cp >= 0xf0000 && cp <= 0x10ffff) return C_CO;
    return C_CN;
}

/* ── scripts ─────────────────────────────────────────────────────── */

static int inRange(unsigned long cp, unsigned long lo, unsigned long hi) {
    return cp >= lo && cp <= hi;
}

static int scriptHas(int id, unsigned long cp) {
    switch (id) {
    case S_LATIN:
        return inRange(cp, 0x41, 0x5a) || inRange(cp, 0x61, 0x7a) || cp == 0xaa || cp == 0xba ||
               inRange(cp, 0xc0, 0xd6) || inRange(cp, 0xd8, 0xf6) || inRange(cp, 0xf8, 0x2b8) ||
               inRange(cp, 0x1e00, 0x1eff) || inRange(cp, 0x2c60, 0x2c7f) ||
               inRange(cp, 0xa720, 0xa7ff) || inRange(cp, 0xfb00, 0xfb06) ||
               inRange(cp, 0xff21, 0xff3a) || inRange(cp, 0xff41, 0xff5a);
    case S_GREEK:
        return inRange(cp, 0x370, 0x373) || inRange(cp, 0x375, 0x377) ||
               inRange(cp, 0x37a, 0x37d) || cp == 0x37f || cp == 0x384 || cp == 0x386 ||
               inRange(cp, 0x388, 0x38a) || cp == 0x38c || inRange(cp, 0x38e, 0x3a1) ||
               inRange(cp, 0x3a3, 0x3e1) || inRange(cp, 0x3f0, 0x3ff) ||
               inRange(cp, 0x1f00, 0x1ffe);
    case S_CYRILLIC:
        return inRange(cp, 0x400, 0x484) || inRange(cp, 0x487, 0x52f) ||
               inRange(cp, 0x1c80, 0x1c88) || inRange(cp, 0x2de0, 0x2dff) ||
               inRange(cp, 0xa640, 0xa69f);
    case S_ARMENIAN:
        return inRange(cp, 0x531, 0x556) || cp == 0x559 || inRange(cp, 0x55a, 0x55f) ||
               inRange(cp, 0x561, 0x587) || cp == 0x58a || inRange(cp, 0x58d, 0x58f) ||
               inRange(cp, 0xfb13, 0xfb17);
    case S_HEBREW:
        return inRange(cp, 0x591, 0x5c7) || inRange(cp, 0x5d0, 0x5ea) ||
               inRange(cp, 0x5ef, 0x5f4) || inRange(cp, 0xfb1d, 0xfb4f);
    case S_ARABIC:
        return inRange(cp, 0x600, 0x604) || inRange(cp, 0x606, 0x60b) ||
               inRange(cp, 0x60d, 0x61a) || inRange(cp, 0x61c, 0x61e) ||
               inRange(cp, 0x620, 0x63f) || inRange(cp, 0x641, 0x64a) ||
               inRange(cp, 0x656, 0x66f) || inRange(cp, 0x671, 0x6dc) ||
               inRange(cp, 0x6de, 0x6ff) || inRange(cp, 0x750, 0x77f) ||
               inRange(cp, 0x8a0, 0x8ff) || inRange(cp, 0xfb50, 0xfdfd) ||
               inRange(cp, 0xfe70, 0xfefc);
    case S_DEVANAGARI:
        return inRange(cp, 0x900, 0x950) || inRange(cp, 0x955, 0x963) ||
               inRange(cp, 0x966, 0x97f) || inRange(cp, 0xa8e0, 0xa8ff);
    case S_THAI:
        return inRange(cp, 0xe01, 0xe3a) || inRange(cp, 0xe3f, 0xe5b);
    case S_HIRAGANA:
        return inRange(cp, 0x3041, 0x3096) || inRange(cp, 0x309d, 0x309f) ||
               inRange(cp, 0x1b001, 0x1b11f);
    case S_KATAKANA:
        return inRange(cp, 0x30a1, 0x30fa) || inRange(cp, 0x30fd, 0x30ff) ||
               inRange(cp, 0x31f0, 0x31ff) || inRange(cp, 0x32d0, 0x32fe) ||
               inRange(cp, 0x3300, 0x3357) || inRange(cp, 0xff66, 0xff9d) || cp == 0x1b000;
    case S_HAN:
        return inRange(cp, 0x2e80, 0x2e99) || inRange(cp, 0x2f00, 0x2fd5) || cp == 0x3005 ||
               cp == 0x3007 || inRange(cp, 0x3021, 0x3029) || inRange(cp, 0x3038, 0x303b) ||
               inRange(cp, 0x3400, 0x4dbf) || inRange(cp, 0x4e00, 0x9fff) ||
               inRange(cp, 0xf900, 0xfaff) || inRange(cp, 0x20000, 0x2fa1f);
    case S_HANGUL:
        return inRange(cp, 0x1100, 0x11ff) || inRange(cp, 0x3130, 0x318f) ||
               inRange(cp, 0xa960, 0xa97f) || inRange(cp, 0xac00, 0xd7af) ||
               inRange(cp, 0xd7b0, 0xd7ff) || inRange(cp, 0xffa0, 0xffdc);
    case S_GEORGIAN:
        return inRange(cp, 0x10a0, 0x10c5) || inRange(cp, 0x10d0, 0x10fa) ||
               inRange(cp, 0x10fc, 0x10ff) || inRange(cp, 0x1c90, 0x1cbf) ||
               inRange(cp, 0x2d00, 0x2d2f);
    }
    return 0;
}

/* ── the property tests ─────────────────────────────────────────── */

static int posixIn(int which, unsigned long cp, int fold) {
    int alpha, digit;
    if (cp > 0x7f) return 0;   /* Java's POSIX classes are US-ASCII only */
    alpha = (cp >= 'a' && cp <= 'z') || (cp >= 'A' && cp <= 'Z');
    digit = cp >= '0' && cp <= '9';
    switch (which) {
    case PX_LOWER: return fold ? alpha : (cp >= 'a' && cp <= 'z');
    case PX_UPPER: return fold ? alpha : (cp >= 'A' && cp <= 'Z');
    case PX_ASCII: return 1;
    case PX_ALPHA: return alpha;
    case PX_DIGIT: return digit;
    case PX_ALNUM: return alpha || digit;
    case PX_PUNCT: return cp >= 0x21 && cp <= 0x7e && !alpha && !digit;
    case PX_GRAPH: return cp >= 0x21 && cp <= 0x7e;
    case PX_PRINT: return cp >= 0x20 && cp <= 0x7e;
    case PX_BLANK: return cp == ' ' || cp == '\t';
    case PX_CNTRL: return cp < 0x20 || cp == 0x7f;
    case PX_XDIGIT: return digit || (cp >= 'a' && cp <= 'f') || (cp >= 'A' && cp <= 'F');
    case PX_SPACE: return isSpaceByte((unsigned char)cp);
    }
    return 0;
}

static int binaryIn(int which, unsigned long cp) {
    int c = propCategory(cp);
    switch (which) {
    case B_ALPHABETIC: return c == C_LU || c == C_LL || c == C_LT || c == C_LM || c == C_LO || c == C_NL;
    case B_LETTER: return c == C_LU || c == C_LL || c == C_LT || c == C_LM || c == C_LO;
    case B_IDEOGRAPHIC: return c == C_LO && scriptHas(S_HAN, cp);
    case B_LOWERCASE: return c == C_LL;
    case B_UPPERCASE: return c == C_LU;
    case B_TITLECASE: return c == C_LT;
    case B_PUNCTUATION: return c >= C_PC && c <= C_PO;
    case B_CONTROL: return c == C_CC;
    case B_WHITE_SPACE: return c == C_ZS || c == C_ZL || c == C_ZP || cp == 0x85;
    case B_DIGIT: return c == C_ND;
    case B_HEX_DIGIT:
        return (cp >= '0' && cp <= '9') || (cp >= 'a' && cp <= 'f') || (cp >= 'A' && cp <= 'F') ||
               (cp >= 0xff10 && cp <= 0xff19) || (cp >= 0xff21 && cp <= 0xff26) ||
               (cp >= 0xff41 && cp <= 0xff46);
    case B_JOIN_CONTROL: return cp == 0x200c || cp == 0x200d;
    case B_NONCHARACTER:
        return inRange(cp, 0xfdd0, 0xfdef) || (cp & 0xfffe) == 0xfffe || cp > 0x10ffff;
    case B_ASSIGNED: return c != C_CN;
    case B_CASED: return c == C_LU || c == C_LL || c == C_LT;
    case B_CASE_IGNORABLE:
        return c == C_MN || c == C_ME || c == C_CF || c == C_LM || cp == 0x27 || cp == 0x2e ||
               cp == 0x3a || cp == 0xb7;
    case B_ASCII: return cp < 0x80;
    }
    return 0;
}

static int javaIn(int which, unsigned long cp) {
    int c = propCategory(cp);
    switch (which) {
    case J_LOWER: return c == C_LL;
    case J_UPPER: return c == C_LU;
    case J_ALPHA: return binaryIn(B_ALPHABETIC, cp);
    case J_IDEO: return binaryIn(B_IDEOGRAPHIC, cp);
    case J_TITLE: return c == C_LT;
    case J_DIGIT: return c == C_ND;
    case J_DEFINED: return c != C_CN;
    case J_LETTER: return binaryIn(B_LETTER, cp);
    case J_LETTERORDIGIT: return binaryIn(B_LETTER, cp) || c == C_ND;
    case J_IDSTART: return binaryIn(B_LETTER, cp) || c == C_NL || c == C_SC || c == C_PC;
    case J_IDPART:
        return javaIn(J_IDSTART, cp) || c == C_ND || c == C_MN || c == C_MC || c == C_CF;
    case J_UIDSTART: return binaryIn(B_LETTER, cp) || c == C_NL;
    case J_UIDPART:
        return javaIn(J_UIDSTART, cp) || c == C_ND || c == C_MN || c == C_MC || c == C_PC ||
               c == C_CF;
    case J_IGNORABLE:
        return c == C_CF || cp <= 0x08 || inRange(cp, 0x0e, 0x1b) || inRange(cp, 0x7f, 0x9f);
    case J_SPACECHAR: return c == C_ZS || c == C_ZL || c == C_ZP;
    case J_WHITESPACE:
        return javaIn(J_SPACECHAR, cp) || inRange(cp, 0x09, 0x0d) || inRange(cp, 0x1c, 0x1f) ||
               cp == 0x85;
    case J_ISOCONTROL: return cp <= 0x1f || inRange(cp, 0x7f, 0x9f);
    case J_MIRRORED:
        return cp == '(' || cp == ')' || cp == '<' || cp == '>' || cp == '[' || cp == ']' ||
               cp == '{' || cp == '}' || cp == 0xab || cp == 0xbb || cp == 0x2039 || cp == 0x203a;
    }
    return 0;
}

/* Is `cp` in property `id`? CASE_INSENSITIVE folds a case test the way it
 * folds a class range (Lower and Upper, Lu/Ll/Lt, the java* case tests), and
 * every other property is exact. */
static int propIn(int id, unsigned long cp, int fold) {
    const JrePropDef *d = &kProps[id];
    int c;
    switch (d->kind) {
    case PK_CAT:
        c = propCategory(cp);
        if ((d->a & CAT(c)) != 0) return 1;
        if (fold && (d->a & (CAT(C_LU) | CAT(C_LL) | CAT(C_LT))) != 0 && c <= C_LT) return 1;
        return 0;
    case PK_POSIX: return posixIn(d->ax, cp, fold);
    case PK_BINARY:
        if (fold) {
            if (d->ax == B_LOWERCASE || d->ax == B_UPPERCASE) return binaryIn(B_CASED, cp);
        }
        return binaryIn(d->ax, cp);
    case PK_JAVA:
        if (fold) {
            if (d->ax == J_LOWER || d->ax == J_UPPER) return javaIn(J_TITLE, cp) || javaIn(J_LOWER, cp) || javaIn(J_UPPER, cp);
        }
        return javaIn(d->ax, cp);
    case PK_SCRIPT: return scriptHas(d->ax, cp);
    case PK_BLOCK: return cp >= d->a && cp <= d->b;
    }
    return 0;
}

static const char *propAfterPrefix(const char *name, const char *prefix) {
    size_t n = strlen(prefix);
    return strncmp(name, prefix, n) == 0 ? name + n : NULL;
}

/* The table's index for a normalized name, or -1. */
static int propFind(const char *name) {
    const char *rest;
    int i, kind = -1;
    if (!*name) return -1;
    if ((rest = propAfterPrefix(name, "script")) != NULL) kind = PK_SCRIPT;
    else if ((rest = propAfterPrefix(name, "sc")) != NULL) kind = PK_SCRIPT;
    else if ((rest = propAfterPrefix(name, "generalcategory")) != NULL) kind = PK_CAT;
    else if ((rest = propAfterPrefix(name, "gc")) != NULL) kind = PK_CAT;
    else if ((rest = propAfterPrefix(name, "block")) != NULL) kind = PK_BLOCK;
    else if ((rest = propAfterPrefix(name, "blk")) != NULL) kind = PK_BLOCK;
    if (kind >= 0) {
        if (!*rest) return -1;
        for (i = 0; kProps[i].name; i++)
            if (kProps[i].kind == kind && strcmp(kProps[i].name, rest) == 0) return i;
        return -1;
    }
    for (i = 0; kProps[i].name; i++)
        if (strcmp(kProps[i].name, name) == 0) return i;
    /* \p{IsLatin} is a script, \p{IsAlphabetic} a binary property, and
     * \p{InGreek} a block, so the prefix picks the family. */
    if ((rest = propAfterPrefix(name, "is")) != NULL && *rest) {
        for (i = 0; kProps[i].name; i++)
            if (kProps[i].kind == PK_SCRIPT && strcmp(kProps[i].name, rest) == 0) return i;
        for (i = 0; kProps[i].name; i++)
            if (kProps[i].kind == PK_BINARY && strcmp(kProps[i].name, rest) == 0) return i;
        for (i = 0; kProps[i].name; i++)
            if (kProps[i].kind == PK_BLOCK && strcmp(kProps[i].name, rest) == 0) return i;
        return -1;
    }
    if ((rest = propAfterPrefix(name, "in")) != NULL && *rest) {
        for (i = 0; kProps[i].name; i++)
            if (kProps[i].kind == PK_BLOCK && strcmp(kProps[i].name, rest) == 0) return i;
        return -1;
    }
    return -1;
}

/* A property's index from the text between the braces, or -1 with Java's
 * "Unknown character property name {…}". */
static int propLookup(const char *raw, int len, char *err, size_t cap) {
    char name[64];
    int n = 0, i, id;
    for (i = 0; i < len && n < (int)sizeof name - 1; i++) {
        unsigned char c = (unsigned char)raw[i];
        if (c >= 'A' && c <= 'Z') name[n++] = (char)(c - 'A' + 'a');
        else if ((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) name[n++] = (char)c;
        else if (c >= 0x80) { n = 0; break; }
    }
    name[n] = 0;
    id = n ? propFind(name) : -1;
    if (id < 0 && err && cap)
        snprintf(err, cap, "Unknown character property name {%.*s}", len, raw);
    return id;
}

/* One UTF-8 character at pos: its code point in *cp and its byte length, or 0
 * when the bytes there are not one (a malformed string is not a match). */
static int utf8Decode(const char *t, int pos, int end, unsigned long *cp) {
    unsigned char c0, c1, c2, c3;
    int len;
    if (pos >= end) return 0;
    c0 = (unsigned char)t[pos];
    len = charLen(t, pos, end);
    switch (len) {
    case 1: *cp = c0; return 1;
    case 2:
        if (pos + 1 >= end) return 0;
        c1 = (unsigned char)t[pos + 1];
        *cp = ((unsigned long)(c0 & 0x1f) << 6) | (unsigned long)(c1 & 0x3f);
        return *cp >= 0x80 ? 2 : 0;
    case 3:
        if (pos + 2 >= end) return 0;
        c1 = (unsigned char)t[pos + 1];
        c2 = (unsigned char)t[pos + 2];
        *cp = ((unsigned long)(c0 & 0x0f) << 12) | ((unsigned long)(c1 & 0x3f) << 6) |
              (unsigned long)(c2 & 0x3f);
        return *cp >= 0x800 ? 3 : 0;
    case 4:
        if (pos + 3 >= end) return 0;
        c1 = (unsigned char)t[pos + 1];
        c2 = (unsigned char)t[pos + 2];
        c3 = (unsigned char)t[pos + 3];
        *cp = ((unsigned long)(c0 & 0x07) << 18) | ((unsigned long)(c1 & 0x3f) << 12) |
              ((unsigned long)(c2 & 0x3f) << 6) | (unsigned long)(c3 & 0x3f);
        return *cp >= 0x10000 && *cp <= 0x10ffff ? 4 : 0;
    }
    return 0;
}

/* ── parser ─────────────────────────────────────────────────────── */

static JreNode *parseAlt(Parser *p);

static int atEnd(Parser *p) { return p->pos >= p->len; }
static int peekCh(Parser *p) { return atEnd(p) ? -1 : (unsigned char)p->s[p->pos]; }

/* COMMENTS mode: whitespace and #-to-end-of-line are ignored outside a class. */
static void skipIgnorable(Parser *p) {
    if (!(p->flags & JRE_COMMENTS)) return;
    while (!atEnd(p)) {
        unsigned char c = (unsigned char)p->s[p->pos];
        if (isSpaceByte(c)) { p->pos++; continue; }
        if (c == '#') {
            while (!atEnd(p) && p->s[p->pos] != '\n') p->pos++;
            continue;
        }
        break;
    }
}

static int hexVal(int c) {
    if (c >= '0' && c <= '9') return c - '0';
    if (c >= 'a' && c <= 'f') return c - 'a' + 10;
    if (c >= 'A' && c <= 'F') return c - 'A' + 10;
    return -1;
}

/* One escape inside or outside a class: a literal byte sequence (out/outLen),
 * or one of \d \D \w \W \s \S as a set (classKind 2, or 3 when negated). */
static int parseEscape(Parser *p, unsigned char *out, int *outLen, unsigned char *set, int *classKind) {
    int c;
    *outLen = 0;
    *classKind = 0;
    if (atEnd(p)) { fail(p, "Unexpected end of pattern"); return 0; }
    c = (unsigned char)p->s[p->pos++];
    switch (c) {
    case 'n': out[0] = '\n'; *outLen = 1; return 1;
    case 'r': out[0] = '\r'; *outLen = 1; return 1;
    case 't': out[0] = '\t'; *outLen = 1; return 1;
    case 'f': out[0] = '\f'; *outLen = 1; return 1;
    case 'a': out[0] = 7; *outLen = 1; return 1;
    case 'e': out[0] = 27; *outLen = 1; return 1;
    case '0': out[0] = 0; *outLen = 1; return 1;
    case 'x': {
        int hi = p->pos < p->len ? hexVal((unsigned char)p->s[p->pos]) : -1;
        int lo = p->pos + 1 < p->len ? hexVal((unsigned char)p->s[p->pos + 1]) : -1;
        if (hi < 0 || lo < 0) { fail(p, "Illegal hexadecimal escape sequence"); return 0; }
        p->pos += 2;
        out[0] = (unsigned char)((hi << 4) | lo);
        *outLen = 1;
        return 1;
    }
    case 'u': {
        int cp = 0, i;
        for (i = 0; i < 4; i++) {
            int h = p->pos < p->len ? hexVal((unsigned char)p->s[p->pos]) : -1;
            if (h < 0) { fail(p, "Illegal Unicode escape sequence"); return 0; }
            cp = (cp << 4) | h;
            p->pos++;
        }
        if (cp < 0x80) { out[0] = (unsigned char)cp; *outLen = 1; }
        else if (cp < 0x800) {
            out[0] = (unsigned char)(0xc0 | (cp >> 6));
            out[1] = (unsigned char)(0x80 | (cp & 0x3f));
            *outLen = 2;
        } else {
            out[0] = (unsigned char)(0xe0 | (cp >> 12));
            out[1] = (unsigned char)(0x80 | ((cp >> 6) & 0x3f));
            out[2] = (unsigned char)(0x80 | (cp & 0x3f));
            *outLen = 3;
        }
        return 1;
    }
    case 'd': case 'D': case 'w': case 'W': case 's': case 'S': {
        int negated = c == 'D' || c == 'W' || c == 'S';
        int lower = c | 0x20;
        int i;
        *classKind = negated ? 3 : 2;
        memset(set, 0, 32);
        for (i = 0; i < 256; i++) {
            int in = 0;
            if (lower == 'd') in = i >= '0' && i <= '9';
            else if (lower == 'w') in = isWordByte((unsigned char)i);
            else in = isSpaceByte((unsigned char)i);
            if (in != negated) set[i >> 3] |= (unsigned char)(1u << (i & 7));
        }
        return 1;
    }
    default:
        /* An escaped punctuation mark is that mark: \\ \. \* \[ … */
        out[0] = (unsigned char)c;
        *outLen = 1;
        return 1;
    }
}

/* \p{...} and \P{...}, with p->pos on the 'p' or 'P': one term a class
 * carries beside its bytes, or an atom of its own. */
static JreNode *parseProperty(Parser *p) {
    int neg = (unsigned char)p->s[p->pos] == 'P';
    int start, id;
    char err[200];
    JreNode *n;
    p->pos++;
    if (peekCh(p) != '{') { fail(p, "Unknown character property name"); return NULL; }
    p->pos++;
    start = p->pos;
    while (!atEnd(p) && p->s[p->pos] != '}') p->pos++;
    if (atEnd(p)) { fail(p, "Unclosed character family"); return NULL; }
    id = propLookup(p->s + start, p->pos - start, err, sizeof err);
    p->pos++;                       /* past } */
    if (id < 0) {
        /* Java's index is where the name starts, not where the brace was. */
        p->pos = start;
        fail(p, err);
        return NULL;
    }
    n = newNode(p);
    if (!n) return NULL;
    n->op = N_PROP;
    n->prop = id;
    n->pneg = neg;
    n->fold = (p->flags & (JRE_CASE_INSENSITIVE | JRE_UNICODE_CASE)) != 0;
    return n;
}

static JreNode *parseClass(Parser *p) {
    JreNode *n = newNode(p);
    int first = 1;
    if (!n) return NULL;
    n->op = N_CLASS;
    n->fold = (p->flags & (JRE_CASE_INSENSITIVE | JRE_UNICODE_CASE)) != 0;
    if (peekCh(p) == '^') { n->neg = 1; p->pos++; }
    for (;;) {
        int c;
        skipIgnorable(p);
        if (atEnd(p)) { fail(p, "Unclosed character class"); return NULL; }
        c = (unsigned char)p->s[p->pos];
        if (c == ']' && !first) { p->pos++; break; }
        first = 0;
        if (c == '\\') {
            unsigned char lit[4], sub[32];
            int len = 0, kind = 0;
            p->pos++;
            if (peekCh(p) == 'p' || peekCh(p) == 'P') {
                JreNode *term = parseProperty(p);
                if (!term) return NULL;
                /* the class's bytes stay in its set; a property term hangs
                 * off sub, where classMatch asks it about a whole character */
                term->next = (JreNode *)n->sub;
                n->sub = term;
                continue;
            }
            if (!parseEscape(p, lit, &len, sub, &kind)) return NULL;
            if (kind) {
                int i;
                for (i = 0; i < 32; i++) n->set[i] |= sub[i];
                continue;
            }
            if (len == 1 && p->pos + 1 < p->len && p->s[p->pos] == '-' && p->s[p->pos + 1] != ']') {
                unsigned char hi = 0;
                int hlen = 1, hkind = 0;
                unsigned char hl[4], hs[32];
                p->pos++;
                if (p->s[p->pos] == '\\') { p->pos++; if (!parseEscape(p, hl, &hlen, hs, &hkind)) return NULL; }
                else hl[0] = (unsigned char)p->s[p->pos++];
                if (hkind || hlen != 1) { fail(p, "Illegal character range"); return NULL; }
                hi = hl[0];
                {
                    int i;
                    for (i = lit[0]; i <= (int)hi; i++) setAdd(n->set, (unsigned char)i, n->fold);
                }
                continue;
            }
            {
                int i;
                for (i = 0; i < len; i++) setAdd(n->set, lit[i], n->fold);
            }
            continue;
        }
        p->pos++;
        if (p->pos + 1 < p->len && p->s[p->pos] == '-' && p->s[p->pos + 1] != ']') {
            unsigned char hi;
            p->pos++;
            if (p->s[p->pos] == '\\') {
                unsigned char lit[4], sub[32];
                int len = 0, kind = 0;
                p->pos++;
                if (!parseEscape(p, lit, &len, sub, &kind)) return NULL;
                if (kind || len != 1) { fail(p, "Illegal character range"); return NULL; }
                hi = lit[0];
            } else {
                hi = (unsigned char)p->s[p->pos++];
            }
            if ((int)hi < c) { fail(p, "Illegal character range"); return NULL; }
            {
                int i;
                for (i = c; i <= (int)hi; i++) setAdd(n->set, (unsigned char)i, n->fold);
            }
            continue;
        }
        setAdd(n->set, (unsigned char)c, n->fold);
    }
    return n;
}

static JreNode *appendNode(JreNode *head, JreNode *tail) {
    JreNode *n;
    if (!head) return tail;
    if (!tail) return head;
    for (n = head; n->next; n = n->next) { }
    n->next = tail;
    return head;
}

static JreNode *literalNode(Parser *p, const unsigned char *bytes, int len) {
    JreNode *n = newNode(p);
    if (!n) return NULL;
    n->op = N_CHAR;
    n->len = len;
    memcpy(n->bytes, bytes, (size_t)len);
    n->fold = (p->flags & (JRE_CASE_INSENSITIVE | JRE_UNICODE_CASE)) != 0;
    return n;
}

static JreNode *parseAtom(Parser *p) {
    int c;
    skipIgnorable(p);
    if (atEnd(p)) { fail(p, "Unexpected end of pattern"); return NULL; }
    c = (unsigned char)p->s[p->pos];
    if (c == '(') {
        int outer = p->flags;
        p->pos++;
        if (peekCh(p) == '?') {
            p->pos++;
            c = peekCh(p);
            if (c == ':') {                      /* (?: non-capturing */
                JreNode *body;
                p->pos++;
                body = parseAlt(p);
                if (p->failed) return NULL;
                if (peekCh(p) != ')') { fail(p, "Unclosed group"); return NULL; }
                p->pos++;
                p->flags = outer;
                return body;
            }
            if (c == '=' || c == '!') {          /* lookahead */
                JreNode *n = newNode(p);
                if (!n) return NULL;
                n->op = N_LOOK;
                n->look_neg = c == '!';
                p->pos++;
                n->sub = parseAlt(p);
                if (p->failed) return NULL;
                if (peekCh(p) != ')') { fail(p, "Unclosed group"); return NULL; }
                p->pos++;
                p->flags = outer;
                return n;
            }
            if (c == '<') { fail(p, "Lookbehind is not supported"); return NULL; }
            {   /* (?i) and friends: the flags apply to what follows in this group */
                int on = 1, seen = 0;
                while (!atEnd(p)) {
                    int f = (unsigned char)p->s[p->pos];
                    int bit = 0;
                    if (f == '-') { on = 0; p->pos++; continue; }
                    if (f == 'i') bit = JRE_CASE_INSENSITIVE;
                    else if (f == 's') bit = JRE_DOTALL;
                    else if (f == 'm') bit = JRE_MULTILINE;
                    else if (f == 'u') bit = JRE_UNICODE_CASE;
                    else if (f == 'd') bit = JRE_UNIX_LINES;
                    else if (f == 'x') bit = JRE_COMMENTS;
                    else break;
                    if (on) p->flags |= bit; else p->flags &= ~bit;
                    seen = 1;
                    p->pos++;
                }
                if (!seen) { fail(p, "Unknown inline flag"); return NULL; }
                if (peekCh(p) == ':') {
                    /* (?is:...) - the flags apply only inside this group. */
                    JreNode *body;
                    p->pos++;
                    body = parseAlt(p);
                    if (p->failed) return NULL;
                    if (peekCh(p) != ')') { fail(p, "Unclosed group"); return NULL; }
                    p->pos++;
                    p->flags = outer;
                    return body;
                }
                if (peekCh(p) != ')') { fail(p, "Unknown inline flag"); return NULL; }
                p->pos++;
                return parseAtom(p);
            }
        }
        {   /* a capturing group: open, body, close */
            JreNode *open = newNode(p), *body, *close;
            if (!open) return NULL;
            if (p->groups >= JRE_MAX_GROUPS - 1) { fail(p, "Too many capturing groups"); return NULL; }
            open->op = N_GROUP_OPEN;
            open->group = ++p->groups;
            body = parseAlt(p);
            if (p->failed) return NULL;
            if (peekCh(p) != ')') { fail(p, "Unclosed group"); return NULL; }
            p->pos++;
            p->flags = outer;
            close = newNode(p);
            if (!close) return NULL;
            close->op = N_GROUP_CLOSE;
            close->group = open->group;
            /* The close node carries the open one so it can go on with what
             * follows the group once the body has matched. */
            close->alt = open;
            open->sub = appendNode(body, close);
            open->tail = chainTail((JreNode *)open->sub);
            return open;
        }
    }
    if (c == '[') {
        p->pos++;
        return parseClass(p);
    }
    if (c == '.') {
        JreNode *n = newNode(p);
        p->pos++;
        if (!n) return NULL;
        n->op = N_ANY;
        n->dotall = (p->flags & JRE_DOTALL) != 0;
        return n;
    }
    if (c == '^') {
        JreNode *n = newNode(p);
        p->pos++;
        if (!n) return NULL;
        n->op = N_BOL;
        n->multiline = (p->flags & (JRE_MULTILINE | JRE_UNIX_LINES)) != 0;
        return n;
    }
    if (c == '$') {
        JreNode *n = newNode(p);
        p->pos++;
        if (!n) return NULL;
        n->op = N_EOL;
        n->multiline = (p->flags & (JRE_MULTILINE | JRE_UNIX_LINES)) != 0;
        return n;
    }
    if (c == '*' || c == '+' || c == '?') {
        char what[40];
        snprintf(what, sizeof what, "Dangling meta character '%c'", c);
        fail(p, what);
        return NULL;
    }
    if (c == '\\') {
        unsigned char lit[4], set[32];
        int len = 0, kind = 0;
        p->pos++;
        c = peekCh(p);
        if (c == 'p' || c == 'P') return parseProperty(p);
        if (c == 'A' || c == 'z' || c == 'Z' || c == 'b' || c == 'B') {
            JreNode *n = newNode(p);
            p->pos++;
            if (!n) return NULL;
            n->op = c == 'A' ? N_TEXT_START : c == 'z' ? N_TEXT_END : c == 'Z' ? N_TEXT_END_Z : c == 'b' ? N_WORDB : N_NWORDB;
            return n;
        }
        if (c >= '1' && c <= '9') {     /* \1..: what group n captured */
            JreNode *n;
            int num = c - '0';
            p->pos++;
            /* Java reads two digits as one group number when groups go that
             * far; otherwise the second digit is a literal ("\10" is group 1
             * then "0" when there is no group 10). */
            if (!atEnd(p) && p->s[p->pos] >= '0' && p->s[p->pos] <= '9') {
                int two = num * 10 + (p->s[p->pos] - '0');
                if (two <= p->groups) { num = two; p->pos++; }
            }
            if (num > p->groups) {
                char what[48];
                snprintf(what, sizeof what, "No group %d", num);
                fail(p, what);
                return NULL;
            }
            n = newNode(p);
            if (!n) return NULL;
            n->op = N_BACKREF;
            n->group = num;
            n->fold = (p->flags & (JRE_CASE_INSENSITIVE | JRE_UNICODE_CASE)) != 0;
            return n;
        }
        if (c == 'Q') {                     /* \Q...\E is literal text */
            JreNode *head = NULL;
            p->pos++;
            while (!atEnd(p) && !(p->s[p->pos] == '\\' && p->s[p->pos + 1] == 'E')) {
                int len = charLen(p->s, p->pos, p->len);
                JreNode *lit = literalNode(p, (const unsigned char *)p->s + p->pos, len);
                if (!lit) return NULL;
                head = appendNode(head, lit);
                p->pos += len;
            }
            if (!atEnd(p)) p->pos += 2;     /* past \E */
            return head ? head : parseAtom(p);
        }
        if (!parseEscape(p, lit, &len, set, &kind)) return NULL;
        if (kind) {
            JreNode *n = newNode(p);
            if (!n) return NULL;
            n->op = N_CLASS;
            memcpy(n->set, set, 32);
            return n;
        }
        return literalNode(p, lit, len);
    }
    {
        int len = charLen(p->s, p->pos, p->len);
        JreNode *n = literalNode(p, (const unsigned char *)p->s + p->pos, len);
        p->pos += len;
        return n;
    }
}

static JreNode *parseRepeat(Parser *p) {
    JreNode *atom = parseAtom(p), *rep;
    int min = 1, max = 1, greedy = 1;
    if (p->failed || !atom) return atom;
    skipIgnorable(p);
    switch (peekCh(p)) {
    case '*': p->pos++; min = 0; max = JRE_INF; break;
    case '+': p->pos++; min = 1; max = JRE_INF; break;
    case '?': p->pos++; min = 0; max = 1; break;
    case '{': {
        int a = 0, b = -1, digits = 0;
        p->pos++;
        while (!atEnd(p) && p->s[p->pos] >= '0' && p->s[p->pos] <= '9') {
            a = a * 10 + (p->s[p->pos++] - '0');
            digits = 1;
            if (a > JRE_INF) a = JRE_INF;
        }
        if (peekCh(p) == ',') {
            int hasMax = 0;
            p->pos++;
            b = 0;
            digits = 1;
            while (!atEnd(p) && p->s[p->pos] >= '0' && p->s[p->pos] <= '9') {
                b = b * 10 + (p->s[p->pos++] - '0');
                hasMax = 1;
                if (b > JRE_INF) b = JRE_INF;
            }
            /* Java's {n,} is n or more; {n,m} still has to be m >= n. */
            if (!hasMax) b = JRE_INF;
        } else {
            b = a;
        }
        if (peekCh(p) != '}' || !digits) { fail(p, "Illegal repetition"); return NULL; }
        p->pos++;
        if (b < 0) b = JRE_INF;
        if (b < a) { fail(p, "Illegal repetition range"); return NULL; }
        min = a;
        max = b;
        break;
    }
    default:
        return atom;
    }
    if (peekCh(p) == '?') { greedy = 0; p->pos++; }
    else if (peekCh(p) == '+') { greedy = 1; p->pos++; }   /* possessive: greedy here */
    rep = newNode(p);
    if (!rep) return NULL;
    if (p->repeats >= JRE_MAX_GROUPS) { fail(p, "Too many repetitions"); return NULL; }
    rep->op = N_REPEAT;
    rep->group = ++p->repeats;
    rep->sub = atom;
    rep->tail = chainTail(atom);
    rep->min = min;
    rep->max = max;
    rep->greedy = greedy;
    return rep;
}

static JreNode *parseConcat(Parser *p) {
    JreNode *head = NULL;
    for (;;) {
        JreNode *atom;
        skipIgnorable(p);
        if (atEnd(p)) break;
        if (peekCh(p) == '|' || peekCh(p) == ')') break;
        atom = parseRepeat(p);
        if (p->failed) return head;
        if (!atom) break;
        head = appendNode(head, atom);
    }
    return head;
}

static JreNode *parseAlt(Parser *p) {
    JreNode *left = parseConcat(p);
    if (p->failed) return left;
    while (!atEnd(p) && peekCh(p) == '|') {
        JreNode *alt, *right;
        p->pos++;
        right = parseConcat(p);
        if (p->failed) return left;
        alt = newNode(p);
        if (!alt) return left;
        alt->op = N_ALT;
        alt->sub = left;
        alt->alt = right;
        alt->tail = chainTail(left);
        alt->tail2 = chainTail(right);
        left = alt;
    }
    return left;
}

JreProg *jreCompile(const char *pattern, int flags, char *err, size_t errcap, int *at) {
    Parser p;
    JreProg *prog;
    memset(&p, 0, sizeof p);
    p.s = pattern ? pattern : "";
    p.len = (int)strlen(p.s);
    p.flags = flags;
    prog = calloc(1, sizeof *prog);
    if (!prog) {
        if (err && errcap) snprintf(err, errcap, "out of memory");
        return NULL;
    }
    prog->pattern = strdup(p.s);
    prog->flags = flags;
    p.prog = prog;
    if (flags & JRE_LITERAL) {
        JreNode *head = NULL;
        int i;
        for (i = 0; i < p.len; i++) {
            JreNode *n = literalNode(&p, (const unsigned char *)p.s + i, 1);
            if (!n) break;
            head = appendNode(head, n);
        }
        prog->root = head;
    } else {
        prog->root = parseAlt(&p);
        if (!p.failed && !atEnd(&p)) fail(&p, "Unclosed group");
    }
    if (p.failed) {
        if (err && errcap) snprintf(err, errcap, "%s", p.err);
        if (at) *at = p.at;
        {
            JreNode *n, *next;
            for (n = prog->all; n; n = next) { next = n->poolNext; free(n); }
        }
        free(prog->pattern);
        free(prog);
        return NULL;
    }
    prog->groups = p.groups;
    prog->repeats = p.repeats;
    if (at) *at = p.len;
    return prog;
}

void jreFree(JreProg *p) {
    JreNode *n, *next;
    if (!p) return;
    for (n = p->all; n; n = next) {
        next = n->poolNext;
        free(n);
    }
    free(p->pattern);
    free(p);
}

int jreGroupCount(const JreProg *p) { return p ? p->groups : 0; }
const char *jrePattern(const JreProg *p) { return p && p->pattern ? p->pattern : ""; }
int jreFlags(const JreProg *p) { return p ? p->flags : 0; }

/* ── matcher ────────────────────────────────────────────────────── */

/* The tree's chains are static: linkChains gives every sub-chain's last node
 * the continuation its enclosing construct goes on with, so matching is just
 * following `next`. A repetition is the one dynamic case — its body's tail is
 * spliced to a stack-local "another one?" node for the length of the call. */

typedef struct {
    const char *t;
    int end;
    int *caps;
    int *rc;         /* repetitions taken, per repeat node (repeats+1 ints) */
    int *rp;         /* start of the last one, for an empty body */
    int *snap;       /* capture snapshots for alternation and lookahead */
    int snapStride;  /* ints per snapshot: 2 * (groups + 1) */
    int snapDepth;   /* snapshots in use */
    int snapMax;     /* snapshots the buffer holds */
    int steps;
    int depth;
    int overflow;
} Ctx;

/* The matcher's own arrays are sized from the pattern: an app's syntax
 * highlighter can compile a thousand-group alternation, and a fixed
 * JRE_MAX_GROUPS-sized struct here would be megabytes on the stack (and copied
 * at every alternation). These live on the heap for the length of one exec. */
#define JRE_SNAP_MAX 64

static int matchNode(const JreNode *n, int pos, Ctx *ctx);

/* Push a capture snapshot and answer its offset in ctx->snap. An offset rather
 * than a pointer because a nested alternation may grow the buffer, and the
 * caller still has to read its snapshot after that call returns. -1 means the
 * snapshot budget is spent, which the caller reports as a spent budget too. */
static int snapPush(Ctx *ctx) {
    int base, next;
    if (ctx->snapDepth == ctx->snapMax) {
        int *p;
        next = ctx->snapMax ? ctx->snapMax * 2 : 4;
        if (next > JRE_SNAP_MAX) next = JRE_SNAP_MAX;
        if (next == ctx->snapMax) return -1;
        p = realloc(ctx->snap, (size_t)next * (size_t)ctx->snapStride * sizeof(int));
        if (!p) return -1;
        ctx->snap = p;
        ctx->snapMax = next;
    }
    base = ctx->snapDepth * ctx->snapStride;
    ctx->snapDepth++;
    return base;
}

static int charEq(const JreNode *n, const char *t, int pos, int end) {
    int i;
    if (pos + n->len > end) return 0;
    for (i = 0; i < n->len; i++) {
        unsigned char a = (unsigned char)t[pos + i];
        unsigned char b = n->bytes[i];
        if (a == b) continue;
        if (n->fold && oppositeCase(a) == b) continue;
        return 0;
    }
    return 1;
}

/* A class matches a byte in its ASCII set, or a whole character that one
 * of its property terms takes (and then its own negation applies). */
static int classMatch(const JreNode *n, const char *t, int pos, int end) {
    unsigned char c = (unsigned char)t[pos];
    const JreNode *term;
    int in = c < 0x80 ? setHas(n->set, c) : 0;
    for (term = n->sub; term && !in; term = term->next) {
        unsigned long cp = 0;
        if (utf8Decode(t, pos, end, &cp) > 0 && propIn(term->prop, cp, n->fold) != term->pneg)
            in = 1;
    }
    return n->neg ? !in : in;
}

static int isWordAt(const Ctx *ctx, int pos) {
    return pos >= 0 && pos < ctx->end && isWordByte((unsigned char)ctx->t[pos]);
}

/* One step of a repetition: take the body once more (its tail spliced to the
 * "again" node) or go on with what follows. Greedy takes the body first, lazy
 * the continuation, and a body that matches nothing cannot repeat past its
 * minimum, so `(a*)*` cannot loop. */
static int repeatStep(const JreNode *rep, int pos, Ctx *ctx) {
    int id = rep->group;
    int count = ctx->rc[id];
    int more = count < rep->max && !(count > rep->min && pos == ctx->rp[id]);
    const JreNode *after = rep->next;
    JreNode again;
    int r;
    if (rep->greedy && more) {
        int savePos = ctx->rp[id];
        JreNode *tail = rep->tail;
        JreNode *saved = tail ? tail->next : NULL;
        memset(&again, 0, sizeof again);
        again.op = N_AGAIN;
        again.sub = rep;
        if (tail) tail->next = &again;
        ctx->rp[id] = pos;
        ctx->rc[id] = count + 1;
        r = matchNode(rep->sub, pos, ctx);
        if (tail) tail->next = saved;
        ctx->rp[id] = savePos;
        ctx->rc[id] = count;
        if (r >= 0) return r;
        if (ctx->overflow) return -1;
    }
    if (count >= rep->min) {
        r = matchNode(after, pos, ctx);
        if (r >= 0) return r;
        if (ctx->overflow) return -1;
    }
    if (!rep->greedy && more) {
        int savePos = ctx->rp[id];
        JreNode *tail = rep->tail;
        JreNode *saved = tail ? tail->next : NULL;
        memset(&again, 0, sizeof again);
        again.op = N_AGAIN;
        again.sub = rep;
        if (tail) tail->next = &again;
        ctx->rp[id] = pos;
        ctx->rc[id] = count + 1;
        r = matchNode(rep->sub, pos, ctx);
        if (tail) tail->next = saved;
        ctx->rp[id] = savePos;
        ctx->rc[id] = count;
        return r;
    }
    return -1;
}

static int matchNode(const JreNode *n, int pos, Ctx *ctx) {
    const JreNode *next;
    int r = -1;
    if (!n) return pos;
    if (++ctx->steps > JRE_MAX_STEPS) { ctx->overflow = 1; return -1; }
    if (++ctx->depth > JRE_MAX_DEPTH) { ctx->overflow = 1; ctx->depth--; return -1; }
    next = n->next;
    switch (n->op) {
    case N_CHAR:
        if (pos < ctx->end && charEq(n, ctx->t, pos, ctx->end))
            r = matchNode(next, pos + n->len, ctx);
        break;
    case N_ANY:
        if (pos < ctx->end && (n->dotall || ctx->t[pos] != '\n'))
            r = matchNode(next, pos + charLen(ctx->t, pos, ctx->end), ctx);
        break;
    case N_CLASS:
        if (pos < ctx->end && classMatch(n, ctx->t, pos, ctx->end))
            r = matchNode(next, pos + charLen(ctx->t, pos, ctx->end), ctx);
        break;
    case N_PROP: {
        unsigned long cp = 0;
        int len;
        if (pos >= ctx->end || (len = utf8Decode(ctx->t, pos, ctx->end, &cp)) <= 0) break;
        if (propIn(n->prop, cp, n->fold) != n->pneg) r = matchNode(next, pos + len, ctx);
        break;
    }
    case N_BOL:
        if (pos == 0 || (n->multiline && ctx->t[pos - 1] == '\n')) r = matchNode(next, pos, ctx);
        break;
    case N_EOL:
        if (pos == ctx->end || ctx->t[pos] == '\n' || (pos == ctx->end - 1 && ctx->t[pos] == '\n'))
            r = matchNode(next, pos, ctx);
        break;
    case N_TEXT_START:
        if (pos == 0) r = matchNode(next, pos, ctx);
        break;
    case N_TEXT_END:
        if (pos == ctx->end) r = matchNode(next, pos, ctx);
        break;
    case N_TEXT_END_Z:
        if (pos == ctx->end || (pos == ctx->end - 1 && ctx->t[pos] == '\n'))
            r = matchNode(next, pos, ctx);
        break;
    case N_WORDB:
        if (isWordAt(ctx, pos - 1) != isWordAt(ctx, pos)) r = matchNode(next, pos, ctx);
        break;
    case N_NWORDB:
        if (isWordAt(ctx, pos - 1) == isWordAt(ctx, pos)) r = matchNode(next, pos, ctx);
        break;
    case N_GROUP_OPEN: {
        int g = n->group;
        int saveS = ctx->caps[2 * g], saveE = ctx->caps[2 * g + 1];
        JreNode *tail = n->tail;
        JreNode *saved = tail ? tail->next : NULL;
        if (tail) tail->next = (JreNode *)next;
        ctx->caps[2 * g] = pos;
        ctx->caps[2 * g + 1] = -1;
        r = matchNode(n->sub, pos, ctx);
        if (tail) tail->next = saved;
        if (r < 0) {
            ctx->caps[2 * g] = saveS;
            ctx->caps[2 * g + 1] = saveE;
        }
        break;
    }
    case N_GROUP_CLOSE: {
        int g = n->group;
        int saveE = ctx->caps[2 * g + 1];
        ctx->caps[2 * g + 1] = pos;
        r = matchNode(next, pos, ctx);
        if (r < 0) ctx->caps[2 * g + 1] = saveE;
        break;
    }
    case N_ALT: {
        int base = snapPush(ctx);
        JreNode *tl = n->tail, *tr = n->tail2;
        JreNode *savedL = tl ? tl->next : NULL, *savedR = tr ? tr->next : NULL;
        size_t bytes = (size_t)ctx->snapStride * sizeof(int);
        if (base < 0) { ctx->overflow = 1; break; }
        memcpy(ctx->snap + base, ctx->caps, bytes);
        if (tl) tl->next = (JreNode *)next;
        r = matchNode(n->sub, pos, ctx);
        if (r < 0 && !ctx->overflow) {
            memcpy(ctx->caps, ctx->snap + base, bytes);
            if (tr) tr->next = (JreNode *)next;
            r = matchNode(n->alt, pos, ctx);
        }
        if (tl) tl->next = savedL;
        if (tr) tr->next = savedR;
        ctx->snapDepth--;
        break;
    }
    case N_REPEAT:
        r = repeatStep(n, pos, ctx);
        break;
    case N_AGAIN:
        /* The body ran into this node: one repetition just finished at pos. */
        r = repeatStep(n->sub, pos, ctx);
        break;
    case N_LOOK: {
        int base = snapPush(ctx);
        int q;
        size_t bytes = (size_t)ctx->snapStride * sizeof(int);
        if (base < 0) { ctx->overflow = 1; break; }
        memcpy(ctx->snap + base, ctx->caps, bytes);
        q = matchNode(n->sub, pos, ctx);
        memcpy(ctx->caps, ctx->snap + base, bytes);
        ctx->snapDepth--;
        if (!ctx->overflow && (n->look_neg ? (q < 0) : (q >= 0)))
            r = matchNode(next, pos, ctx);
        break;
    }
    case N_BACKREF: {
        int g = n->group;
        int gs = ctx->caps[2 * g], ge = ctx->caps[2 * g + 1];
        /* Java: a group that took no part in the match cannot be referenced
         * back to, so the backreference simply fails there. */
        if (gs >= 0 && ge >= gs) {
            int len = ge - gs, i, same = pos + len <= ctx->end;
            for (i = 0; same && i < len; i++) {
                unsigned char a = (unsigned char)ctx->t[pos + i];
                unsigned char b = (unsigned char)ctx->t[gs + i];
                if (a == b) continue;
                if (n->fold && oppositeCase(a) == b) continue;
                same = 0;
            }
            if (same) r = matchNode(next, pos + len, ctx);
        }
        break;
    }
    default:
        break;
    }
    ctx->depth--;
    return r;
}

int jreExec(const JreProg *p, const char *text, int start, int mode, int *caps) {
    Ctx ctx;
    int i, end, g;
    if (!p || !text || !caps) return 0;
    end = (int)strlen(text);
    if (start < 0) start = 0;
    if (start > end) return 0;
    memset(&ctx, 0, sizeof ctx);
    ctx.t = text;
    ctx.end = end;
    ctx.caps = caps;
    ctx.rc = calloc((size_t)p->repeats + 1, sizeof(int));
    ctx.rp = malloc(((size_t)p->repeats + 1) * sizeof(int));
    ctx.snapStride = 2 * (p->groups + 1);
    if (!ctx.rc || !ctx.rp) {
        free(ctx.rc);
        free(ctx.rp);
        return -1;
    }
    for (i = start; i <= end; i++) {
        int r;
        for (g = 0; g < 2 * (p->groups + 1); g++) caps[g] = -1;
        memset(ctx.rc, 0, ((size_t)p->repeats + 1) * sizeof(int));
        for (g = 0; g <= p->repeats; g++) ctx.rp[g] = -1;
        ctx.snapDepth = 0;
        ctx.steps = 0;
        ctx.depth = 0;
        ctx.overflow = 0;
        r = matchNode(p->root, i, &ctx);
        if (ctx.overflow) {
            free(ctx.rc);
            free(ctx.rp);
            free(ctx.snap);
            return -1;
        }
        if (r >= 0 && (mode == JRE_FIND || (mode == JRE_MATCHES ? r == end : 1))) {
            caps[0] = i;
            caps[1] = r;
            free(ctx.rc);
            free(ctx.rp);
            free(ctx.snap);
            return 1;
        }
        if (mode != JRE_FIND) {
            free(ctx.rc);
            free(ctx.rp);
            free(ctx.snap);
            return 0;
        }
    }
    free(ctx.rc);
    free(ctx.rp);
    free(ctx.snap);
    return 0;
}

/* ── replacement ────────────────────────────────────────────────── */

char *jreExpandReplacement(const char *repl, const char *text, const int *caps, int groups) {
    size_t cap = 64, len = 0;
    char *out = malloc(cap);
    const char *r;
    if (!out) return NULL;
    for (r = repl ? repl : ""; *r; r++) {
        char piece[2];
        const char *add = NULL;
        size_t addLen = 0;
        if (*r == '\\' && r[1]) {
            piece[0] = r[1];
            add = piece;
            addLen = 1;
            r++;
        } else if (*r == '$' && r[1] >= '0' && r[1] <= '9') {
            int g = r[1] - '0';
            if (r[1 + 1] >= '0' && r[1 + 1] <= '9') {
                int g2 = g * 10 + (r[1 + 1] - '0');
                if (g2 <= groups) { g = g2; r++; }
            }
            if (g <= groups) {
                int s = caps[2 * g], e = caps[2 * g + 1];
                if (s >= 0 && e >= s) { add = text + s; addLen = (size_t)(e - s); }
            }
            r++;
        } else {
            piece[0] = *r;
            add = piece;
            addLen = 1;
        }
        if (len + addLen + 1 > cap) {
            char *bigger;
            while (len + addLen + 1 > cap) cap *= 2;
            bigger = realloc(out, cap);
            if (!bigger) { free(out); return NULL; }
            out = bigger;
        }
        if (add && addLen) memcpy(out + len, add, addLen);
        len += addLen;
    }
    out[len] = 0;
    return out;
}
