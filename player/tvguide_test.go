package main

import (
	"testing"
	"time"
)

func TestParseXMLTVTime(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  string
		ok    bool
	}{
		{"20261127120000 +0000", "2026-11-27T12:00:00Z", true},
		{"20261127130000 +0100", "2026-11-27T12:00:00Z", true},
		{"20261127120000", "", true}, // parsed in local time; only validity checked
		{"short", "", false},
		{"20261127120000 +0", "", false},
	} {
		got, ok := parseXMLTVTime(tc.value)
		if ok != tc.ok {
			t.Fatalf("parse %q ok = %v, want %v", tc.value, ok, tc.ok)
		}
		if ok && tc.want != "" && got.UTC().Format(time.RFC3339) != tc.want {
			t.Errorf("parse %q = %s, want %s", tc.value, got.UTC().Format(time.RFC3339), tc.want)
		}
	}
}

func TestXMLTVNowNext(t *testing.T) {
	doc := []byte(`<tv>
	  <channel id="news"><display-name>News</display-name></channel>
	  <programme start="20261127120000 +0000" stop="20261127130000 +0000" channel="news"><title>Noon news</title></programme>
	  <programme start="20261127130000 +0000" stop="20261127140000 +0000" channel="news"><title>Afternoon</title></programme>
	  <programme start="20261127120000 +0000" stop="20261127130000 +0000" channel="sport"><title>Game</title></programme>
	</tv>`)
	guide, err := parseXMLTV(doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(guide.Channels) != 1 || len(guide.Programmes) != 3 {
		t.Fatalf("guide = %+v", guide)
	}
	at := time.Date(2026, 11, 27, 12, 30, 0, 0, time.UTC)
	now, next := xmltvNowNext(guide, "news", "", at)
	if now != "Noon news" || next != "Afternoon" {
		t.Fatalf("now/next = %q, %q", now, next)
	}
	before, _ := xmltvNowNext(guide, "news", "", at.Add(-time.Hour))
	if before != "" {
		t.Fatalf("a future programme was reported as now: %q", before)
	}
	if _, err := parseXMLTV([]byte("<tv><broken")); err == nil {
		t.Fatal("malformed XML was accepted")
	}
}
