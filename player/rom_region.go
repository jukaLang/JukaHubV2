package main

import "strings"

// romRegionTag returns a short region label read from a ROM's file name, or
// "" when none is found. It recognises the region tokens No-Intro and
// GoodTools put in parentheses, e.g. "(USA)", "(Europe)", "(Japan)",
// "(World)", "(Asia)", and a few common aliases.
func romRegionTag(name string) string {
	lower := strings.ToLower(name)
	// Look inside every parenthesised group; the region is usually the first
	// token of a group.
	for {
		i := strings.IndexByte(lower, '(')
		if i < 0 {
			break
		}
		j := strings.IndexByte(lower[i:], ')')
		if j < 0 {
			break
		}
		group := lower[i+1 : i+j]
		if r := regionFromGroup(group); r != "" {
			return r
		}
		lower = lower[i+j+1:]
	}
	return ""
}

func regionFromGroup(group string) string {
	// Split on common separators.
	fields := strings.FieldsFunc(group, func(r rune) bool {
		return r == ',' || r == ';' || r == '/' || r == ' ' || r == '-'
	})
	// A group that lists several short codes (En,Fr,De) is a language list,
	// not a region: only honour two-letter codes when they stand alone.
	allowShort := len(fields) == 1
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if !allowShort && len(f) <= 2 {
			continue
		}
		switch f {
		case "usa", "us", "u":
			return "USA"
		case "europe", "eu", "eur", "e":
			return "Europe"
		case "japan", "jp", "j", "ja":
			return "Japan"
		case "world", "w":
			return "World"
		case "asia", "as":
			return "Asia"
		case "australia", "au":
			return "Australia"
		case "brazil", "br":
			return "Brazil"
		case "canada", "ca":
			return "Canada"
		case "china", "cn", "ch":
			return "China"
		case "france", "fr":
			return "France"
		case "germany", "de", "ge":
			return "Germany"
		case "italy", "it":
			return "Italy"
		case "korea", "kr", "ko":
			return "Korea"
		case "spain", "es":
			return "Spain"
		case "uk", "united kingdom", "england":
			return "UK"
		case "russia", "ru":
			return "Russia"
		}
	}
	return ""
}