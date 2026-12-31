package main

// tvguide.go — now/next from an XMLTV file. M3U playlists can name one with
// url-tvg; the parsing and the time comparison are pure so a hand-written
// guide can be tested without a network or a display.

import (
	"encoding/xml"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

type xmltvChannel struct {
	ID      string `xml:"id,attr"`
	Display string `xml:"display-name"`
}

type xmltvProgramme struct {
	Start   string `xml:"start,attr"`
	Stop    string `xml:"stop,attr"`
	Channel string `xml:"channel,attr"`
	Title   string `xml:"title"`
	Desc    string `xml:"desc"`
}

type xmltvGuide struct {
	Channels   []xmltvChannel
	Programmes []xmltvProgramme
}

// parseXMLTV reads the parts a now/next card needs. Unknown elements and
// attributes are ignored; malformed XML is an error, as it would be for any
// file the user pointed at.
func parseXMLTV(data []byte) (xmltvGuide, error) {
	var doc struct {
		Channels   []xmltvChannel   `xml:"channel"`
		Programmes []xmltvProgramme `xml:"programme"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return xmltvGuide{}, err
	}
	return xmltvGuide{Channels: doc.Channels, Programmes: doc.Programmes}, nil
}

// parseXMLTVTime reads XMLTV's "20061127120000 +0000" / "20061127120000" form.
// A missing zone is treated as local time, which is how bare XMLTV files are
// normally written.
func parseXMLTVTime(value string) (time.Time, bool) {
	v := strings.TrimSpace(value)
	if len(v) < 14 {
		return time.Time{}, false
	}
	layout := "20060102150405"
	zone := strings.TrimSpace(v[14:])
	if zone != "" {
		if len(zone) != 5 || (zone[0] != '+' && zone[0] != '-') {
			return time.Time{}, false
		}
		offset, err := time.Parse("-0700", zone)
		if err != nil {
			return time.Time{}, false
		}
		t, err := time.ParseInLocation(layout, v[:14], offset.Location())
		return t, err == nil
	}
	t, err := time.ParseInLocation(layout, v[:14], time.Local)
	return t, err == nil
}

// xmltvNowNext returns the programme covering now and the next one after it.
// Times outside a programme leave the slot empty rather than guessing.
func xmltvNowNext(guide xmltvGuide, channel, label string, now time.Time) (nowTitle, nextTitle string) {
	if channel == "" {
		channel = label
	}
	var candidates []xmltvProgramme
	for _, p := range guide.Programmes {
		if channel != "" && !strings.EqualFold(p.Channel, channel) {
			continue
		}
		start, ok := parseXMLTVTime(p.Start)
		if !ok {
			continue
		}
		stop, ok := parseXMLTVTime(p.Stop)
		if !ok || !stop.After(start) {
			continue
		}
		candidates = append(candidates, p)
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, _ := parseXMLTVTime(candidates[i].Start)
		b, _ := parseXMLTVTime(candidates[j].Start)
		return a.Before(b)
	})
	for _, p := range candidates {
		start, _ := parseXMLTVTime(p.Start)
		stop, _ := parseXMLTVTime(p.Stop)
		if !now.Before(start) && now.Before(stop) {
			nowTitle = strings.TrimSpace(p.Title)
		}
		if nowTitle != "" && now.Before(start) {
			nextTitle = strings.TrimSpace(p.Title)
			break
		}
	}
	return nowTitle, nextTitle
}

// handleTVGuideCommand handles `JukaHub --tvguide <guide.xml> [channel id]`.
func handleTVGuideCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--tvguide" {
		return false, 0
	}
	if len(args) < 2 || len(args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --tvguide <guide.xml> [channel id]")
		return true, 2
	}
	data, err := os.ReadFile(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: TV guide:", err)
		return true, 1
	}
	guide, err := parseXMLTV(data)
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: TV guide:", err)
		return true, 1
	}
	channel := ""
	label := ""
	for _, c := range guide.Channels {
		if len(args) == 3 && (c.ID == args[2] || c.Display == args[2]) {
			channel, label = c.ID, c.Display
			break
		}
	}
	if channel == "" && len(args) == 3 {
		channel = args[2]
	}
	nowTitle, nextTitle := xmltvNowNext(guide, channel, label, time.Now())
	if nowTitle == "" && nextTitle == "" {
		fmt.Println("nothing scheduled now")
		return true, 0
	}
	fmt.Printf("Now: %s\n", nowTitle)
	if nextTitle != "" {
		fmt.Printf("Next: %s\n", nextTitle)
	}
	return true, 0
}
