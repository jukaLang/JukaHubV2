/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* jregex.h — the regular-expression engine java.util.regex.Pattern is built on.
 *
 * AndroidRT used to hand Pattern.compile to the host's POSIX regcomp, which is
 * a different language: POSIX extended regular expressions have no \d, \w, \s,
 * \b, no lazy quantifiers, no (?:...), and no group references in a
 * replacement — and there is no regcomp at all on Windows, so the whole class
 * vanished there and a real title's startup stopped at its first
 * Pattern.compile. This is a self-contained backtracking engine over the
 * subset of Java's syntax apps actually use, compiled once and matched with a
 * step budget so a hostile pattern cannot hang the handheld.
 *
 * Syntax, Java's semantics:
 *   literals, `\n \r \t \f \a \e \0 \xHH \uHHHH` and `\\ \. \[ ...`
 *   `.` (DOTALL-aware), `^` `$` (MULTILINE-aware), `\A \z \Z \b \B`
 *   `\d \D \w \W \s \S` (Java's ASCII definitions)
 *   `\p{...}`/`\P{...}`, inside a class and on its own
 *   character classes `[...]`, `[^...]`, ranges, those shorthands inside
 *   groups `(...)`, `(?:...)`, lookahead `(?=...)` `(?!...)`
 *   alternation `|`
 *   quantifiers `* + ? {n} {n,} {n,m}`, lazy `?` and possessive `+` suffixes
 *   backreferences `\1`-`\9` (fold-aware under `(?i)`; a group that did not
 *   take part makes the reference fail, as Java's does)
 *   inline flags `(?i)`, `(?s)`, `(?m)`, `(?is)` applying to what follows
 *
 * Up to JRE_MAX_GROUPS capturing groups compile (an app's keyword alternation
 * can carry a thousand), and the per-match caps array is sized from the
 * pattern's own group count, so the cap bounds what one pattern may ask for
 * rather than how many groups a Matcher can hold.
 *
 * `\p{...}` and `\P{...}` are Java's property classes: the POSIX
 * classes (US-ASCII, as Java's are), the Unicode general categories, the
 * binary properties (`IsAlphabetic`, `IsWhite_Space`, …),
 * java.lang.Character's own tests (`javaLowerCase`, …), and the scripts
 * (`IsLatin`, `sc=Latin`) and blocks (`InGreek`, `blk=Greek`) in
 * jregex.c's table. The classification is exact for ASCII and Latin-1;
 * above those it follows the blocks an app's text lives in, and a code point
 * outside every one of them is an unassigned code point. A class is still a
 * 256-bit set of bytes, so a property term is what lets one match a
 * character a byte cannot. CASE_INSENSITIVE folds a case test (Lower and
 * Upper, Lu/Ll/Lt, the case-property names); every other property is exact.
 *
 * Not in it, and refused as a PatternSyntaxException rather than silently
 * misread: lookbehind, named groups, POSIX bracket expressions, and a
 * property name it does not classify (Java's own "Unknown character
 * property name {…}").
 *
 * Text is UTF-8 and offsets are byte offsets into it, so an ASCII pattern over
 * ASCII text reports exactly the indices Java does; `.` and a class consume a
 * whole UTF-8 character rather than one byte.
 */
#ifndef ANDROIDRT_JREGEX_H
#define ANDROIDRT_JREGEX_H

#include <stddef.h>

/* java.util.regex.Pattern's own values. */
#define JRE_UNIX_LINES          0x01
#define JRE_CASE_INSENSITIVE    0x02
#define JRE_COMMENTS            0x04
#define JRE_MULTILINE           0x08
#define JRE_LITERAL             0x10
#define JRE_DOTALL              0x20
#define JRE_UNICODE_CASE        0x40
#define JRE_UNICODE_CHARS       0x100

typedef struct JreProg JreProg;

/* Where a match may begin and end. */
#define JRE_FIND       0   /* any position, shortest leftmost match */
#define JRE_MATCHES    1   /* the whole text */
#define JRE_LOOKING_AT 2   /* a prefix of the text */

/* Compile a pattern. On a syntax error this answers NULL, writes the reason
 * into err (as Java's exception message would read) and sets *at to the byte
 * offset in the pattern the parser stopped at. flags are Pattern's. */
JreProg *jreCompile(const char *pattern, int flags, char *err, size_t errcap, int *at);
void jreFree(JreProg *p);

int jreGroupCount(const JreProg *p);
const char *jrePattern(const JreProg *p);
int jreFlags(const JreProg *p);

/* Match text[start..) in mode. caps must hold 2*(groupCount+1) ints; a group
 * that did not take part in the match is left at -1, group 0 is the whole
 * match. Answers 1 for a match, 0 for none, and -1 when the step budget ran
 * out before the answer was known (a pattern that backtracks without bound);
 * the caller decides what a Java program sees then. */
int jreExec(const JreProg *p, const char *text, int start, int mode, int *caps);

/* Expand a replacement string the way Matcher.replaceAll does: `$1`-`$9` (and
 * `$0`) are group texts, `${name}` is not supported and stays literal, and a
 * backslash escapes the next character. The result is malloc'd. */
char *jreExpandReplacement(const char *repl, const char *text, const int *caps, int groups);

#endif
