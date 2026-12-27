package main

import (
	"regexp"
	"testing"
)

// A pattern made with lazyRegexp is no longer compiled at start-up, so a bad
// one would only panic when first used. Compile every one here instead.
func TestLazyRegexpsCompile(t *testing.T) {
	if len(lazyRegexps) < 70 {
		t.Fatalf("only %d lazy patterns are listed", len(lazyRegexps))
	}
	for _, l := range lazyRegexps {
		if _, err := regexp.Compile(l.pattern); err != nil {
			t.Errorf("%q: %v", l.pattern, err)
		}
	}
}
