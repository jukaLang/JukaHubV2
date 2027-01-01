package main

import "testing"

func TestStoreLoadErrorTextAdvisesOnce(t *testing.T) {
	for in, want := range map[string]string{
		"You are offline — connect to Wi-Fi and try again": "You are offline — connect to Wi-Fi and try again.",
		"the site did not answer.":                         "the site did not answer — connect to Wi-Fi and try again.",
	} {
		if got := storeLoadErrorText(in); got != want {
			t.Errorf("storeLoadErrorText(%q) = %q, want %q", in, got, want)
		}
	}
}
