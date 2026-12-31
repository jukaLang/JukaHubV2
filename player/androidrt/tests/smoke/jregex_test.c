/* jregex_test.c — the Java-compatible regex engine behind java.util.regex.
 *
 * These are the behaviours a POSIX regcomp could not give an Android app:
 * \d/\w/\s and \b (POSIX has none), lazy quantifiers, (?:...), lookahead,
 * inline flags, Java's group and replacement rules, and a bounded answer for a
 * pattern that would otherwise backtrack without end.
 */
#include "jregex.h"

#include <stdio.h>
#include <string.h>
#include <stdlib.h>

static int fails;
static int checks;

static void ok(int cond, const char *what) {
    checks++;
    if (cond) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s\n", what);
        fails++;
    }
}

/* Find the first match and answer a static copy of one group's text, or NULL
 * when the group did not take part. */
static const char *groupText(const char *pattern, int flags, const char *text, int group) {
    static char buf[256];
    char err[128];
    int at = 0, caps[2 * 33];
    JreProg *p = jreCompile(pattern, flags, err, sizeof err, &at);
    int r, s, e;
    if (!p) { snprintf(buf, sizeof buf, "<compile error: %s>", err); return buf; }
    r = jreExec(p, text, 0, JRE_FIND, caps);
    if (r != 1) { jreFree(p); snprintf(buf, sizeof buf, "<no match>"); return buf; }
    if (group < 0 || group > jreGroupCount(p)) { jreFree(p); snprintf(buf, sizeof buf, "<no group>"); return buf; }
    s = caps[2 * group];
    e = caps[2 * group + 1];
    if (s < 0 || e < s) { jreFree(p); snprintf(buf, sizeof buf, "<unset>"); return buf; }
    if (e - s >= (int)sizeof buf) e = s + (int)sizeof buf - 1;
    memcpy(buf, text + s, (size_t)(e - s));
    buf[e - s] = 0;
    jreFree(p);
    return buf;
}

static int groupStart(const char *pattern, const char *text, int group) {
    char err[128];
    int at = 0, caps[2 * 33];
    JreProg *p = jreCompile(pattern, 0, err, sizeof err, &at);
    int r;
    if (!p) return -99;
    r = jreExec(p, text, 0, JRE_FIND, caps);
    if (r != 1) return -98;
    r = caps[2 * group];
    jreFree(p);
    return r;
}

static int groupCountOf(const char *pattern) {
    char err[128];
    int at = 0;
    JreProg *p = jreCompile(pattern, 0, err, sizeof err, &at);
    int n;
    if (!p) return -1;
    n = jreGroupCount(p);
    jreFree(p);
    return n;
}

static int modeMatchesF(const char *pattern, int flags, const char *text, int mode) {
    char err[128];
    int at = 0, caps[2 * 33];
    JreProg *p = jreCompile(pattern, flags, err, sizeof err, &at);
    int r;
    if (!p) return -1;
    r = jreExec(p, text, 0, mode, caps);
    jreFree(p);
    return r;
}

static int modeMatches(const char *pattern, const char *text, int mode) {
    char err[128];
    int at = 0, caps[2 * 33];
    JreProg *p = jreCompile(pattern, 0, err, sizeof err, &at);
    int r;
    if (!p) return -1;
    r = jreExec(p, text, 0, mode, caps);
    jreFree(p);
    return r;
}

static const char *replace(const char *pattern, const char *text, const char *repl) {
    static char buf[512];
    char err[128];
    int at = 0, caps[2 * 33];
    JreProg *p = jreCompile(pattern, 0, err, sizeof err, &at);
    size_t len = 0, cap = sizeof buf;
    int pos = 0, r;
    buf[0] = 0;
    if (!p) return "<compile error>";
    for (;;) {
        char *piece;
        int start = pos;
        r = jreExec(p, text, start, JRE_FIND, caps);
        if (r != 1) break;
        if (caps[0] > start) {
            size_t keep = (size_t)(caps[0] - start);
            if (len + keep < cap) { memcpy(buf + len, text + start, keep); len += keep; buf[len] = 0; }
        }
        piece = jreExpandReplacement(repl, text, caps, jreGroupCount(p));
        if (piece) {
            size_t plen = strlen(piece);
            if (len + plen < cap) { memcpy(buf + len, piece, plen); len += plen; buf[len] = 0; }
            free(piece);
        }
        pos = caps[1] > caps[0] ? caps[1] : caps[0] + 1;
        if (pos > (int)strlen(text)) break;
    }
    if (pos < (int)strlen(text) && len + strlen(text + pos) < cap) {
        strcat(buf, text + pos);
    }
    jreFree(p);
    return buf;
}

int main(void) {
    char err[128];
    int at = 0, caps[2 * 33];
    JreProg *p;

    /* the pattern the real title stopped on */
    ok(strcmp(groupText("v[0-9]+", 0, "app v12 beta", 0), "v12") == 0,
       "v[0-9]+ finds the version in a line of text");
    ok(groupStart("v[0-9]+", "app v12 beta", 0) == 4, "the version match starts at 4");

    /* Java shorthands: POSIX ERE reads \d as a literal 'd' */
    ok(strcmp(groupText("\\d+", 0, "a1b22", 0), "1") == 0, "\\d+ matches digits");
    ok(strcmp(groupText("\\w+@\\w+\\.\\w+", 0, "mail me at a.b@ex.com now", 0), "b@ex.com") == 0,
       "an e-mail pattern with \\w and an escaped dot finds the address");
    ok(strcmp(groupText("\\s+", 0, "a \t b", 0), " \t ") == 0, "\\s+ matches whitespace");
    ok(strcmp(groupText("\\bcat\\b", 0, "cats cat", 0), "cat") == 0 && groupStart("\\bcat\\b", "cats cat", 0) == 5,
       "\\b keeps a word boundary from matching inside a word");
    ok(strcmp(groupText("\\W+", 0, "ab-+cd", 0), "-+") == 0, "\\W+ matches non-word characters");

    /* quantifiers and their lazy form */
    ok(strcmp(groupText("a+", 0, "aaaa", 0), "aaaa") == 0, "a+ is greedy");
    ok(strcmp(groupText("a+?", 0, "aaaa", 0), "a") == 0, "a+? is lazy");
    ok(strcmp(groupText("a{2,3}", 0, "aaaa", 0), "aaa") == 0, "a{2,3} takes the most it can");
    ok(strcmp(groupText("a{2}", 0, "aaaa", 0), "aa") == 0, "a{2} takes exactly two");
    ok(modeMatches("a{3}", "aa", JRE_MATCHES) == 0, "a{3} refuses a two-letter text");

    /* groups, alternation, non-capturing groups */
    ok(groupCountOf("(\\d+)-(\\d+)") == 2, "two capturing groups are counted");
    ok(strcmp(groupText("(\\d+)-(\\d+)", 0, "x 12-34", 1), "12") == 0, "group 1 is the first half");
    ok(strcmp(groupText("(\\d+)-(\\d+)", 0, "x 12-34", 2), "34") == 0, "group 2 is the second half");
    ok(strcmp(groupText("(?:ab)+", 0, "ababx", 0), "abab") == 0 && groupCountOf("(?:ab)+") == 0,
       "(?:...) repeats without capturing");
    ok(strcmp(groupText("cat|dog", 0, "hotdog", 0), "dog") == 0, "alternation finds the second branch");
    ok(strcmp(groupText("(a)|(b)", 0, "b", 2), "b") == 0 &&
           strcmp(groupText("(a)|(b)", 0, "b", 1), "<unset>") == 0,
       "a group that did not take part stays unset");

    /* anchors */
    ok(strcmp(groupText("^b", JRE_MULTILINE, "a\nb", 0), "b") == 0, "^ matches after a newline with MULTILINE");
    ok(modeMatches("^b", "a\nb", JRE_FIND) == 0, "without MULTILINE ^ only matches the start");
    ok(groupStart("$", "abc\n", 0) == 3, "$ matches before a final newline");
    ok(modeMatches("\\Aabc\\z", "abc", JRE_MATCHES) == 1, "\\A and \\z anchor the whole text");

    /* classes */
    ok(strcmp(groupText("[a-c]+", 0, "xxabcxx", 0), "abc") == 0, "a character range matches");
    ok(strcmp(groupText("[^a-c]+", 0, "abcXYZ", 0), "XYZ") == 0, "a negated class matches the rest");
    ok(strcmp(groupText("[\\d-]+", 0, "ab12-3cd", 0), "12-3") == 0, "a shorthand works inside a class");
    ok(strcmp(groupText("\\x41", 0, "xAy", 0), "A") == 0, "\\x41 is A");
    ok(strcmp(groupText("\\u00e9", 0, "caf\u00e9", 0), "\u00e9") == 0, "\\u00e9 is e-acute");

    /* flags */
    ok(strcmp(groupText("abc", JRE_CASE_INSENSITIVE, "xABCy", 0), "ABC") == 0,
       "CASE_INSENSITIVE matches another case");
    ok(strcmp(groupText("(?i)abc", 0, "xABCy", 0), "ABC") == 0, "(?i) switches case folding on");
    ok(strcmp(groupText("[a-z]+", JRE_CASE_INSENSITIVE, "ABCd", 0), "ABCd") == 0,
       "CASE_INSENSITIVE folds a class range");
    ok(modeMatches("a.b", "a\nb", JRE_MATCHES) == 0, "without DOTALL a dot stops at a newline");
    ok(modeMatchesF("a.b", JRE_DOTALL, "a\nb", JRE_MATCHES) == 1, "DOTALL lets a dot cross a newline");
    ok(modeMatchesF("a.b", JRE_LITERAL, "a.b", JRE_MATCHES) == 1, "LITERAL quotes the whole pattern");

    /* lookahead */
    ok(strcmp(groupText("foo(?=bar)", 0, "foobar", 0), "foo") == 0, "a positive lookahead does not consume");
    ok(strcmp(groupText("foo(?!bar)", 0, "foobaz", 0), "foo") == 0, "a negative lookahead accepts the other text");
    ok(modeMatches("foo(?!bar)", "foobar", JRE_LOOKING_AT) == 0, "a negative lookahead refuses the named text");

    /* modes */
    ok(modeMatches("abc", "abc", JRE_MATCHES) == 1, "matches() takes the whole text");
    ok(modeMatches("abc", "abcd", JRE_MATCHES) == 0, "matches() refuses a longer text");
    ok(modeMatches("abc", "abcdef", JRE_LOOKING_AT) == 1, "lookingAt() takes a prefix");

    /* UTF-8: one dot is one character, not one byte */
    ok(modeMatches("^.$", "caf\u00e9" + 3, JRE_MATCHES) == 1, "a dot consumes a whole UTF-8 character");

    /* replacement: group references and escaped dollars */
    ok(strcmp(replace("(\\w+)@(\\w+)", "bob@example", "$2 at $1"), "example at bob") == 0,
       "replaceAll expands $1 and $2");
    ok(strcmp(replace("o", "foo", "\\$"), "f$$") == 0, "a backslash escapes a dollar in the replacement");

    /* a pattern that backtracks without bound answers instead of hanging */
    {
        char *longText = malloc(64);
        int i, r;
        for (i = 0; i < 40; i++) longText[i] = 'a';
        longText[40] = '!';
        longText[41] = 0;
        p = jreCompile("(a+)+b", 0, err, sizeof err, &at);
        r = p ? jreExec(p, longText, 0, JRE_FIND, caps) : -2;
        ok(p != NULL && r == -1, "a runaway pattern hits the step budget instead of hanging");
        jreFree(p);
        free(longText);
    }

    /* syntax the engine refuses rather than misreading */
    at = 0;
    p = jreCompile("(", 0, err, sizeof err, &at);
    ok(p == NULL && err[0], "an unclosed group is a syntax error");
    jreFree(p);
    p = jreCompile("a{3,1}", 0, err, sizeof err, &at);
    ok(p == NULL, "a backwards repetition range is a syntax error");
    jreFree(p);
    /* Backreferences: the Editor's keyword pattern carries one, and an app that
     * spells "(a)\\1" means the text its group took, not a syntax error. */
    ok(modeMatches("(a)\\1", "aa", JRE_MATCHES) == 1, "a backreference matches the group's text");
    ok(modeMatches("(a)\\1", "ab", JRE_MATCHES) == 0, "a backreference refuses different text");
    ok(modeMatchesF("(?i)(a)\\1", 0, "aA", JRE_MATCHES) == 1, "a fold-aware backreference matches aA");
    ok(strcmp(groupText("(\\w+) \\1", 0, "hey hey now", 1), "hey") == 0,
       "the group beside a backreference reports its own text");
    /* {n,} — an open-ended repetition, which used to be an illegal range. */
    ok(modeMatches("a{2,}", "aaaa", JRE_MATCHES) == 1, "a{2,} matches four");
    ok(modeMatches("a{2,}", "a", JRE_MATCHES) == 0, "a{2,} refuses one");
    /* More than 32 capturing groups: the Editor's keyword pattern has about a
     * thousand, and the old 32-group cap refused to compile it. */
    {
        char pat[512], text[128];
        size_t len = 0;
        int i, n = 40;
        JreProg *gp;
        int *caps;
        gp = NULL;
        for (i = 0; i < n; i++) len += (size_t)snprintf(pat + len, sizeof pat - len, "(a)");
        snprintf(pat + len, sizeof pat - len, "b");
        memset(text, 'a', (size_t)n);
        text[n] = 0;
        strcat(text, "b");
        gp = jreCompile(pat, 0, err, sizeof err, &at);
        ok(gp != NULL && jreGroupCount(gp) == n, "a pattern with forty groups compiles");
        caps = calloc(2 * (size_t)(n + 1), sizeof *caps);
        ok(gp != NULL && caps != NULL && jreExec(gp, text, 0, JRE_MATCHES, caps) == 1,
           "a pattern with forty groups matches");
        jreFree(gp);
        free(caps);
    }

    /* \p{...}: Java's property classes, inside a class and on its own. The
     * Editor's checklist pattern is what stopped its constructor before this:
     * a property name used to be read as a repetition of a literal. */
    ok(groupCountOf("\\p{Graph}") == 0, "a property class compiles");
    ok(strcmp(groupText("\\p{Graph}+", 0, "  abc  ", 0), "abc") == 0,
       "\\p{Graph}+ matches the printable run");
    ok(strcmp(groupText("\\P{Graph}+", 0, "ab\n\ncd", 0), "\n\n") == 0,
       "\\P{Graph}+ matches what is not printable");
    ok(modeMatches("\\p{Lu}", "A", JRE_MATCHES) == 1 &&
           modeMatches("\\p{Lu}", "a", JRE_MATCHES) == 0,
       "\\p{Lu} takes an uppercase letter only");
    ok(modeMatches("\\p{L}", "a", JRE_MATCHES) == 1 &&
           modeMatches("\\p{L}", "5", JRE_MATCHES) == 0,
       "\\p{L} takes a letter and not a digit");
    ok(modeMatches("\\p{Nd}+", "42", JRE_MATCHES) == 1, "\\p{Nd} takes a decimal digit");
    ok(modeMatches("\\p{P}", ".", JRE_MATCHES) == 1, "\\p{P} takes punctuation");
    /* Java's POSIX classes are US-ASCII only, so e-acute is not \p{Alpha};
     * the Unicode categories and Character's own tests do take it. */
    ok(modeMatches("\\p{Alpha}", "\u00e9", JRE_MATCHES) == 0,
       "\\p{Alpha} is US-ASCII, so it refuses e-acute");
    ok(modeMatches("\\p{L}", "\u00e9", JRE_MATCHES) == 1 &&
           modeMatches("\\p{javaLowerCase}", "\u00e9", JRE_MATCHES) == 1,
       "\\p{L} and \\p{javaLowerCase} take e-acute");
    ok(modeMatches("\\p{ASCII}", "a", JRE_MATCHES) == 1 &&
           modeMatches("\\p{ASCII}", "\u00e9", JRE_MATCHES) == 0,
       "\\p{ASCII} stops above U+007F");
    ok(modeMatches("\\p{IsLatin}", "a", JRE_MATCHES) == 1 &&
           modeMatches("\\p{IsLatin}", "\u03b1", JRE_MATCHES) == 0,
       "\\p{IsLatin} takes a Latin letter and not Greek alpha");
    ok(modeMatches("\\p{sc=Greek}", "\u03b1", JRE_MATCHES) == 1,
       "\\p{sc=Greek} takes Greek alpha");
    ok(modeMatches("\\p{InGreek_and_Coptic}", "\u03b1", JRE_MATCHES) == 1,
       "\\p{InGreek_and_Coptic} takes Greek alpha");
    ok(modeMatches("\\p{IsWhite_Space}", " ", JRE_MATCHES) == 1,
       "\\p{IsWhite_Space} takes a space");
    /* inside a class, beside its bytes, and negated */
    ok(strcmp(groupText("[\\p{L}\\d]+", 0, "ab1-", 0), "ab1") == 0,
       "a property works inside a class");
    ok(strcmp(groupText("[^\\p{L}]+", 0, "abc 12!", 0), " 12!") == 0,
       "a negated class with a property matches the rest");
    ok(modeMatches("\\P{L}", "1", JRE_MATCHES) == 1, "\\P{L} takes a non-letter");
    /* Java's fold: a case property under CASE_INSENSITIVE takes the other
     * case, as a folded class range does. */
    ok(modeMatchesF("\\p{Lu}", JRE_CASE_INSENSITIVE, "a", JRE_MATCHES) == 1,
       "CASE_INSENSITIVE folds \\p{Lu}");
    /* the Editor's own pattern, and a match on a checklist line */
    ok(groupCountOf("^\\s*(?:[-+*]|\\d+\\.)\\s+\\[(X|x|\\s)\\]\\s+(?=\\p{Graph}+)") == 1,
       "the Editor's checklist pattern with \\p{Graph} compiles");
    ok(strcmp(groupText("^\\s*(?:[-+*]|\\d+\\.)\\s+\\[(X|x|\\s)\\]\\s+(?=\\p{Graph}+)", 0,
                        "  - [X] buy milk", 1), "X") == 0,
       "and it reads the box of a checklist line");
    /* a property name it does not classify is a PatternSyntaxException */
    {
        JreProg *bad = jreCompile("\\p{Nope}", 0, err, sizeof err, &at);
        ok(bad == NULL && strcmp(err, "Unknown character property name {Nope}") == 0,
           "an unknown property name is a syntax error that names it");
        jreFree(bad);
        bad = jreCompile("\\p{Graph", 0, err, sizeof err, &at);
        ok(bad == NULL && strcmp(err, "Unclosed character family") == 0,
           "a property without its brace is a syntax error");
        jreFree(bad);
    }

    printf("%s: %d checks, %d failed\n", fails ? "FAIL" : "SUCCESS", checks, fails);
    return fails ? 1 : 0;
}
