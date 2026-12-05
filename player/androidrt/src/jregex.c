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
    N_LOOK
};

typedef struct JreNode {
    int op;
    struct JreNode *next;
    const struct JreNode *sub;
    const struct JreNode *alt;
    unsigned char set[32];
    int neg;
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
    snprintf(p->err, sizeof p->err, "%s", what);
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
                if (!seen || peekCh(p) != ')') { fail(p, "Unknown inline flag"); return NULL; }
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

static int classMatch(const JreNode *n, const char *t, int pos) {
    unsigned char c = (unsigned char)t[pos];
    int in = c < 0x80 ? setHas(n->set, c) : 0;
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
        if (pos < ctx->end && classMatch(n, ctx->t, pos))
            r = matchNode(next, pos + charLen(ctx->t, pos, ctx->end), ctx);
        break;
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
