package main

// lazyre.go — package-level patterns compiled at first use.
//
// A package variable set with regexp.MustCompile is compiled before main on
// every start, whether or not the run ever matches it, and these were most of
// what package main allocated before its first line. lazyRegexp compiles on
// the first call instead, and has the same method names, so callers read the
// same. lazyre_test.go compiles every one, so a bad pattern still fails CI
// rather than a user's screen.

import (
	"regexp"
	"sync"
)

type lazyRe struct {
	once    sync.Once
	pattern string
	re      *regexp.Regexp
}

// lazyRegexps lists every pattern, for the test. Only package variables are
// made with lazyRegexp, so it is filled before main on one goroutine.
var lazyRegexps []*lazyRe

func lazyRegexp(pattern string) *lazyRe {
	l := &lazyRe{pattern: pattern}
	lazyRegexps = append(lazyRegexps, l)
	return l
}

// Regexp is the compiled pattern.
func (l *lazyRe) Regexp() *regexp.Regexp {
	l.once.Do(func() { l.re = regexp.MustCompile(l.pattern) })
	return l.re
}

func (l *lazyRe) FindAllStringSubmatch(s string, n int) [][]string {
	return l.Regexp().FindAllStringSubmatch(s, n)
}

func (l *lazyRe) FindAllStringSubmatchIndex(s string, n int) [][]int {
	return l.Regexp().FindAllStringSubmatchIndex(s, n)
}

func (l *lazyRe) FindAllStringIndex(s string, n int) [][]int {
	return l.Regexp().FindAllStringIndex(s, n)
}

func (l *lazyRe) FindAllString(s string, n int) []string {
	return l.Regexp().FindAllString(s, n)
}

func (l *lazyRe) FindStringSubmatchIndex(s string) []int {
	return l.Regexp().FindStringSubmatchIndex(s)
}

func (l *lazyRe) FindStringSubmatch(s string) []string {
	return l.Regexp().FindStringSubmatch(s)
}

func (l *lazyRe) FindStringIndex(s string) []int {
	return l.Regexp().FindStringIndex(s)
}

func (l *lazyRe) FindString(s string) string {
	return l.Regexp().FindString(s)
}

func (l *lazyRe) FindSubmatch(b []byte) [][]byte {
	return l.Regexp().FindSubmatch(b)
}

func (l *lazyRe) MatchString(s string) bool {
	return l.Regexp().MatchString(s)
}

func (l *lazyRe) ReplaceAllString(src, repl string) string {
	return l.Regexp().ReplaceAllString(src, repl)
}

func (l *lazyRe) ReplaceAllStringFunc(src string, repl func(string) string) string {
	return l.Regexp().ReplaceAllStringFunc(src, repl)
}

func (l *lazyRe) Split(s string, n int) []string {
	return l.Regexp().Split(s, n)
}
