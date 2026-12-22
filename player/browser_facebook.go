package main

// browser_facebook.go — Facebook and Instagram links.
//
// Facebook and Instagram wrap links that leave the site in a click-tracking
// link: l.facebook.com/l.php?u=…, lm.facebook.com/l.php?u=… and
// l.instagram.com/?u=…. That address answers with a "Leaving Facebook" page
// whose Continue button is script, so a reader that follows the wrapper stops
// at the warning instead of the page the link named. The destination is
// already in the u= parameter: unpack it before the load, the same way the
// search engine click-tracking links are unpacked.

import (
	"net/url"
	"strings"
)

// brwSocialClickTarget reads the destination out of a Facebook, Messenger or
// Instagram click-tracking link, or returns "" when u is not one.
func brwSocialClickTarget(u *url.URL) string {
	if u == nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	path := strings.TrimSuffix(u.Path, "/")
	shortHost := strings.HasPrefix(host, "l.") || strings.HasPrefix(host, "lm.")
	switch {
	case shortHost && (brwHostIs(host, "facebook.com") || brwHostIs(host, "messenger.com")):
		if path == "/l.php" || path == "/l" {
			return u.Query().Get("u")
		}
	case shortHost && brwHostIs(host, "instagram.com"):
		if path == "" || path == "/l.php" {
			return u.Query().Get("u")
		}
	}
	return ""
}
