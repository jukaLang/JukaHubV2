package main

// activity_tracker.go — Play activity summary (ROADMAP_LOG.md).
//
// Pure helpers that group the playtime ledger (playtimeData) into today, this
// week and this month totals, plus a "top games" list, so a Play activity
// screen can show how the handheld has been used without opening each game's
// page. The helpers take the snapshot and a reference time, so they can be
// tested without a running app or a saved file.

import (
	"sort"
	"strings"
	"time"
)

// activityTrackerEntry is one row of a top-games list.
type activityTrackerEntry struct {
	System  string
	Title   string
	Seconds int64
}

// activityTrackerDayKey is the day key used by the ledger, for a given time.
func activityTrackerDayKey(t time.Time) string {
	return t.Format("2006-01-02")
}

// activityTrackerTotals groups the per-day ledger into today, this week (the
// last seven days, today included) and this month. Days whose keys do not parse
// are skipped.
func activityTrackerTotals(d playtimeData, now time.Time) (today, week, month int64) {
	todayKey := activityTrackerDayKey(now)
	weekStart := now.AddDate(0, 0, -6)
	for day, secs := range d.Days {
		if secs <= 0 {
			continue
		}
		parsed, err := time.Parse("2006-01-02", day)
		if err != nil {
			continue
		}
		if day == todayKey {
			today += secs
		}
		if !parsed.Before(weekStart) {
			week += secs
		}
		if parsed.Year() == now.Year() && parsed.Month() == now.Month() {
			month += secs
		}
	}
	return
}

// activityTrackerTopGames returns the games with the most recorded time, up to
// n entries, highest first. Ties break by key so the order is stable.
func activityTrackerTopGames(d playtimeData, n int) []activityTrackerEntry {
	type kv struct {
		key  string
		secs int64
	}
	items := make([]kv, 0, len(d.Games))
	for key, secs := range d.Games {
		if secs <= 0 {
			continue
		}
		items = append(items, kv{key: key, secs: secs})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].secs != items[j].secs {
			return items[i].secs > items[j].secs
		}
		return items[i].key < items[j].key
	})
	if n > 0 && len(items) > n {
		items = items[:n]
	}
	out := make([]activityTrackerEntry, 0, len(items))
	for _, it := range items {
		system, title := playtimeGameKeyParts(it.key)
		title = strings.TrimSpace(title)
		out = append(out, activityTrackerEntry{System: system, Title: title, Seconds: it.secs})
	}
	return out
}

// activityTrackerGameSeconds is one game's recorded time, or 0 when it has none.
func activityTrackerGameSeconds(d playtimeData, system, title string) int64 {
	return d.Games[playtimeGameKey(system, title)]
}
