package main

// artwork_closest.go — the last step of cover matching: the closest title.
//
// artworkIndex.match only accepts a cover whose title is the ROM's title once
// tags, articles and spacing are set aside. A ROM named "Zelda Minish Cap",
// "Pokemon Saphire" or "SuperMarioWorld2" passed none of those steps and got
// no picture at all. Some picture beats none, so when every exact step fails
// the cover whose title is plausibly the same game is taken, as long as it
// shares enough words with the ROM's: a subtitle or series word left out on
// one side, or a spelling slip. A shared series name alone is not enough.
//
// 2026-11-17 (Juka: "better to get more pics than less"): the bar is lower,
// and a title that is clearly the best on the list is taken even below it.
// 2026-12-07 (the GTA report): "same series" is not enough — another subtitle
// or another number is another game, and taking its cover was the reported
// wrong art — so the closest step now requires the same game
// (artworkClosestSameGame).

import (
	"sort"
	"strings"
)

// artworkStopWords count little toward a match: two titles sharing only "of"
// are not the same game.
var artworkStopWords = map[string]bool{
	"of": true, "in": true, "on": true, "to": true, "for": true, "vs": true,
	"de": true, "la": true, "le": true, "no": true, "at": true, "with": true,
	"game": true, "games": true, "from": true, "by": true,
}

const (
	// artworkClosestMinScore and artworkClosestMinCover are how alike the best
	// title must be: its overall score, and the share of the ROM's own words
	// it contains.
	artworkClosestMinScore = 0.32
	artworkClosestMinCover = 0.34
	// A title below that bar is still taken when it is clearly the best on
	// the list: at least these, artworkClosestLead ahead of the next other
	// title, and sharing a real word of artworkClosestLeadWord letters.
	artworkClosestLeadScore = 0.22
	artworkClosestLeadCover = 0.25
	artworkClosestLead      = 0.15
	artworkClosestLeadWord  = 4
	// artworkClosestMinLoose is the shortest run of letters a joined-up name
	// ("SuperMarioWorld2") may be matched on by its start alone.
	artworkClosestMinLoose = 5
)

// artworkClosestWords are a title's comparable words without the loose drop
// words ("version", "edition", "a").
func artworkClosestWords(tokens []string) []string {
	out := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if !artworkLooseDropWords[t] {
			out = append(out, t)
		}
	}
	return out
}

func artworkWordWeight(w string) float64 {
	if artworkStopWords[w] {
		return 0.3
	}
	return 1
}

func artworkIsNumber(w string) bool {
	if w == "" {
		return false
	}
	for _, r := range w {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// artworkWordsAlike reports how well two different words match: 0.6 when one
// starts the other and is at most five letters longer ("bros" / "brothers"), 0.8 for a one-letter slip in a long
// word ("saphire" / "sapphire"), else 0. Numbers must be equal.
func artworkWordsAlike(a, b string) float64 {
	if artworkIsNumber(a) || artworkIsNumber(b) {
		return 0
	}
	short, long := a, b
	if len(short) > len(long) {
		short, long = long, short
	}
	// Only a few letters longer: "super" does not start "supermarioworld2"
	// in this sense (closestJoined handles joined-up names).
	if len(short) >= 4 && len(long)-len(short) <= 5 && strings.HasPrefix(long, short) {
		return 0.6
	}
	if len(short) >= 5 && len(long)-len(short) <= 1 && artworkOneEdit(a, b) {
		return 0.8
	}
	return 0
}

// artworkOneEdit reports whether a becomes b by one inserted, deleted or
// changed byte.
func artworkOneEdit(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if len(a) == len(b) {
		return a[i+1:] == b[i+1:]
	}
	return a[i:] == b[i+1:]
}

// artworkClosestScore rates how alike a ROM's words and a cover title's words
// are, 0..~1, and the share of the ROM's weight the title contains.
func artworkClosestScore(rom, cand []string) (score, cover float64) {
	var romW, candW float64
	candSet := make(map[string]bool, len(cand))
	for _, w := range cand {
		if !candSet[w] {
			candSet[w] = true
			candW += artworkWordWeight(w)
		}
	}
	seen := make(map[string]bool, len(rom))
	var matched float64
	romNums, candNums := map[string]bool{}, map[string]bool{}
	for _, w := range cand {
		if artworkIsNumber(w) {
			candNums[w] = true
		}
	}
	for _, w := range rom {
		if seen[w] {
			continue
		}
		seen[w] = true
		weight := artworkWordWeight(w)
		romW += weight
		if artworkIsNumber(w) {
			romNums[w] = true
		}
		if candSet[w] {
			matched += weight
			continue
		}
		best := 0.0
		for c := range candSet {
			if a := artworkWordsAlike(w, c); a > best {
				best = a
			}
		}
		matched += weight * best
	}
	if romW <= 0 || candW <= 0 {
		return 0, 0
	}
	cover = matched / romW
	score = 0.65*cover + 0.35*min(1, matched/candW)
	if len(rom) > 0 && len(cand) > 0 && rom[0] == cand[0] {
		score += 0.08
	}
	// Numbers tell sequels apart: another number is a different game (still
	// the right series), a missing one is the first game or a spin-off.
	switch {
	case len(romNums) > 0 && len(candNums) > 0:
		shared := false
		for n := range romNums {
			if candNums[n] {
				shared = true
				break
			}
		}
		if !shared {
			score -= 0.2
		}
	case len(romNums) > 0:
		score -= 0.05
	case len(candNums) > 0:
		score -= 0.03
	}
	return score, cover
}

// closestSetup builds the word → titles lookup on first use; most consoles'
// ROMs all match exactly and never need it.
func (idx *artworkIndex) closestSetup() {
	idx.closeOnce.Do(func() {
		idx.byWord = make(map[string][]int)
		for i, key := range idx.keys {
			if key == "" {
				continue
			}
			seen := map[string]bool{}
			for _, w := range strings.Fields(key) {
				if artworkStopWords[w] || artworkLooseDropWords[w] || seen[w] {
					continue
				}
				seen[w] = true
				idx.byWord[w] = append(idx.byWord[w], i)
			}
		}
	})
}

// closest is the cover most like stem when match found none, "" and false when
// no title is alike enough. Ties go to the release that suits the ROM's tags
// (artworkCandidateScore), then the shorter name.
func (idx *artworkIndex) closest(stem string) (string, bool) {
	stem = strings.TrimSpace(stem)
	if idx == nil || len(idx.names) == 0 || stem == "" {
		return "", false
	}
	romTokens := artworkMatchTokens(stem)
	if alias, ok := artworkAliasFor(stem); ok {
		romTokens = artworkMatchTokens(alias)
	}
	rom := artworkClosestWords(romTokens)
	// Stop words alone ("Of the Game") never pick a cover: not by the score,
	// and not by closestJoined, whose 5-letter run "ofgame" would otherwise
	// start some title.
	realWord := false
	for _, w := range rom {
		if !artworkStopWords[w] {
			realWord = true
			break
		}
	}
	if !realWord {
		return "", false
	}
	idx.closestSetup()
	tags := artworkTags(stem)

	// Candidates share at least one real word with the ROM, exactly or
	// nearly (a prefix or a one-letter slip), so a whole console's list is
	// scored only when a word is unknown.
	cands := map[int]bool{}
	for _, w := range rom {
		if artworkStopWords[w] {
			continue
		}
		for _, i := range idx.byWord[w] {
			cands[i] = true
		}
	}
	if len(cands) == 0 {
		for word, list := range idx.byWord {
			alike := false
			for _, w := range rom {
				if !artworkStopWords[w] && artworkWordsAlike(w, word) > 0 {
					alike = true
					break
				}
			}
			if alike {
				for _, i := range list {
					cands[i] = true
				}
			}
		}
	}

	bestI, bestScore, bestTag := -1, 0.0, 0
	// The best title under the bar, and the best score of any other title,
	// for the "clearly ahead" rule.
	lowI, lowScore, lowTag, lowCover := -1, 0.0, 0, 0.0
	for i := range cands {
		cand := artworkClosestWords(strings.Fields(idx.keys[i]))
		if !artworkClosestSameGame(rom, cand) {
			continue // another game in the series is not this one
		}
		score, cover := artworkClosestScore(rom, cand)
		tag := artworkCandidateScore(tags, idx.names[i])
		if cover < artworkClosestMinCover || score < artworkClosestMinScore {
			if cover >= artworkClosestLeadCover && score >= artworkClosestLeadScore && artworkSharesRealWord(rom, cand) &&
				(lowI < 0 || score > lowScore+1e-9 ||
					(score > lowScore-1e-9 && (tag > lowTag || (tag == lowTag && artworkNameBefore(idx.names[i], idx.names[lowI]))))) {
				lowI, lowScore, lowTag, lowCover = i, score, tag, cover
			}
			continue
		}
		if bestI < 0 || score > bestScore+1e-9 ||
			(score > bestScore-1e-9 && (tag > bestTag || (tag == bestTag && artworkNameBefore(idx.names[i], idx.names[bestI])))) {
			bestI, bestScore, bestTag = i, score, tag
		}
	}
	if bestI >= 0 {
		return idx.names[bestI], true
	}
	// The joined fallback is for a title typed without spaces
	// ("SuperMarioWorld2"), ignoring its dump tags ("... (USA)"); a normally
	// spaced title already has its chance above, and joining it would make
	// "Final Fantasy 7" a prefix of "Final Fantasy 7 Remake".
	if !strings.ContainsAny(stripArtworkTagGroups(stem), " \t") {
		if name, ok := idx.closestJoined(rom, tags); ok {
			return name, true
		}
	}
	if lowI >= 0 && lowCover > 0 {
		// Clearly ahead: no other title (other releases of the same title
		// aside) comes within artworkClosestLead of it.
		runnerUp := 0.0
		for i := range cands {
			if idx.keys[i] == idx.keys[lowI] {
				continue
			}
			score, _ := artworkClosestScore(rom, artworkClosestWords(strings.Fields(idx.keys[i])))
			runnerUp = max(runnerUp, score)
		}
		if lowScore-runnerUp >= artworkClosestLead {
			return idx.names[lowI], true
		}
	}
	return "", false
}

// artworkSharesRealWord reports whether rom and cand share a word that is not
// a stop word and has at least artworkClosestLeadWord letters, so a title is
// never taken for sharing "of" or "3D".
func artworkSharesRealWord(rom, cand []string) bool {
	for _, w := range rom {
		if len(w) < artworkClosestLeadWord || artworkStopWords[w] || artworkIsNumber(w) {
			continue
		}
		for _, c := range cand {
			if c == w {
				return true
			}
		}
	}
	return false
}

// artworkEditionWords name another release of a game, not a subtitle of it.
// The no-spaces fallback rejects a matching prefix followed by one of these
// ("FinalFantasy7Remake", "MarioKart8Deluxe"), so the base title's cover is
// not used for another product.
var artworkEditionWords = map[string]bool{
	"remake": true, "remaster": true, "remastered": true, "deluxe": true,
	"definitive": true, "special": true, "anniversary": true, "ultimate": true,
	"complete": true, "goty": true, "hd": true, "collection": true,
	"trilogy": true, "compilation": true, "director": true, "directors": true,
	"cut": true, "redux": true, "enhanced": true, "extended": true,
	"gold": true, "legendary": true, "premium": true, "bundle": true,
	// Follow-ups a numbered base title is not: these are different games, not
	// the base game under a longer name.
	"rebirth": true, "intergrade": true, "royal": true, "strikers": true,
	"crisis": true, "core": true, "episode": true, "expansion": true,
	"standalone": true, "prequel": true, "sequel": true, "spinoff": true,
	"dlc": true, "soldier": true, "first": true,
}

// artworkClosestSameGame reports whether cand is plausibly the same game as
// rom, not another entry in its series: the last words must name the same game
// (equal, or a one-letter slip), and after that one title's remaining words
// must be a prefix or suffix of the other's — a subtitle or series word left
// out — not a different middle ("Liberty City Stories" is not "Vice City
// Stories" just because both end in "City Stories"). "Grand Theft Auto -
// Chinatown Wars" and "Grand Theft Auto - Sindaco Chronicles" share only their
// series' name, so the closest step no longer takes one for the other
// (2026-12-07).
func artworkClosestSameGame(rom, cand []string) bool {
	if len(rom) == 0 || len(cand) == 0 {
		return false
	}
	lastR, lastC := rom[len(rom)-1], cand[len(cand)-1]
	if lastR != lastC && artworkWordsAlike(lastR, lastC) == 0 {
		return false
	}
	// A one-word candidate (just the shared last word) names no game on its
	// own: "Super Metroid" must not take "Metroid"'s cover.
	if len(rom) < 2 || len(cand) < 2 {
		return false
	}
	// Compare what is left after the last word: one spelling slip in an
	// otherwise equal title ("Symphony"/"Symhony") is the same game; a
	// different middle ("Liberty"/"Vice") is not.
	r, c := rom[:len(rom)-1], cand[:len(cand)-1]
	if len(r) == len(c) {
		diffs := 0
		for i := range r {
			if r[i] == c[i] {
				continue
			}
			if artworkWordsAlike(r[i], c[i]) == 0 {
				return false
			}
			diffs++
		}
		return diffs <= 1
	}
	// Different lengths: common start, common end, and nothing of both in
	// between (a subtitle or series word left out).
	start := 0
	for start < len(r) && start < len(c) && r[start] == c[start] {
		start++
	}
	end := 0
	for end < len(r)-start && end < len(c)-start && r[len(r)-1-end] == c[len(c)-1-end] {
		end++
	}
	return start+end == len(r) || start+end == len(c)
}

// closestJoined matches a name typed without spaces ("SuperMarioWorld2") by
// the start of the joined-up titles: the cover whose joined title and the
// ROM's share the longest start, at least artworkClosestMinLoose letters and
// 70 % of the shorter one.
func (idx *artworkIndex) closestJoined(rom, tags []string) (string, bool) {
	joined := strings.Join(rom, "")
	if len(joined) < artworkClosestMinLoose {
		return "", false
	}
	var best []int
	bestLen := 0
	for key, list := range idx.loose {
		if !artworkSameNumbers(joined, key) {
			continue // a different number is a different game (Alpha 3 / Alpha 2)
		}
		if !strings.HasPrefix(key, joined) && !strings.HasPrefix(joined, key) {
			continue // only a prefix and a tail: "Sonic" is not "Sonic CD"
		}
		if len(key) > len(joined) && artworkJoinedEditionSuffix(key[len(joined):]) {
			continue // "FinalFantasy7Remake" is not "FinalFantasy7"
		}
		if len(joined) > len(key) && artworkJoinedEditionSuffix(joined[len(key):]) {
			continue // the ROM names the remake; the base cover is another product
		}
		if len(key) != len(joined) {
			short := joined
			if len(key) < len(short) {
				short = key
			}
			if !strings.ContainsAny(short, "0123456789") {
				continue // a shorter name with no number is not the longer title
			}
		}
		n := 0
		for n < len(key) && n < len(joined) && key[n] == joined[n] {
			n++
		}
		short := len(key)
		if len(joined) < short {
			short = len(joined)
		}
		// The shorter of the two must be (nearly) all shared: "supermario"
		// in "supermarioworld2", not "superm" of "supermetroid".
		if n < artworkClosestMinLoose || n*10 < short*7 {
			continue
		}
		switch {
		case n > bestLen:
			best, bestLen = append([]int(nil), list...), n
		case n == bestLen:
			best = append(best, list...)
		}
	}
	if len(best) == 0 {
		return "", false
	}
	return idx.best(best, tags), true
}

// artworkJoinedEditionSuffix reports a joined suffix that names another
// release ("deluxe", "remake", "specialedition") rather than a subtitle.
func artworkJoinedEditionSuffix(rest string) bool {
	for w := range artworkEditionWords {
		if strings.HasPrefix(rest, w) {
			return true
		}
	}
	return false
}

// artworkSameNumbers reports whether a and b hold the same numbers: a joined
// title typed without spaces keeps its sequel number, and another number is a
// different game ("streetfighteralpha3" / "streetfighteralpha2").
func artworkSameNumbers(a, b string) bool {
	nums := func(s string) map[string]bool {
		out := map[string]bool{}
		var cur strings.Builder
		for _, r := range s {
			if r >= '0' && r <= '9' {
				cur.WriteRune(r)
				continue
			}
			if cur.Len() > 0 {
				out[cur.String()] = true
				cur.Reset()
			}
		}
		if cur.Len() > 0 {
			out[cur.String()] = true
		}
		return out
	}
	x, y := nums(a), nums(b)
	if len(x) != len(y) {
		return false
	}
	for n := range x {
		if !y[n] {
			return false
		}
	}
	return true
}

// closestN is the Choose cover list (GAME-7, artwork_choose.go): up to n cover
// names most like stem, best first. The cover match would take comes first;
// then every title that shares a word with the ROM's, exactly or nearly,
// ordered by artworkClosestScore with no bar — the user looks at each one, so
// a weak candidate is still worth showing. The releases of one title count
// once, as the release that suits the ROM's tags.
func (idx *artworkIndex) closestN(stem string, n int) []string {
	stem = strings.TrimSpace(stem)
	if idx == nil || len(idx.names) == 0 || stem == "" || n <= 0 {
		return nil
	}
	out := make([]string, 0, n)
	taken := map[string]bool{}
	if name, ok := idx.match(stem); ok {
		out = append(out, name)
		if i, ok := idx.exact[strings.ToLower(name)]; ok {
			taken[idx.keys[i]] = true
		}
	}
	romTokens := artworkMatchTokens(stem)
	if alias, ok := artworkAliasFor(stem); ok {
		romTokens = artworkMatchTokens(alias)
	}
	rom := artworkClosestWords(romTokens)
	idx.closestSetup()
	byKey := map[string][]int{}
	add := func(list []int) {
		for _, i := range list {
			if key := idx.keys[i]; key != "" && !taken[key] {
				byKey[key] = append(byKey[key], i)
			}
		}
	}
	for _, w := range rom {
		if artworkStopWords[w] {
			continue
		}
		add(idx.byWord[w])
		for word, list := range idx.byWord {
			if word != w && artworkWordsAlike(w, word) > 0 {
				add(list)
			}
		}
	}
	type scored struct {
		key   string
		score float64
	}
	ranked := make([]scored, 0, len(byKey))
	for key, list := range byKey {
		// add may file one cover twice (an exact word and an alike one).
		seen := map[int]bool{}
		kept := list[:0]
		for _, i := range list {
			if !seen[i] {
				seen[i] = true
				kept = append(kept, i)
			}
		}
		byKey[key] = kept
		score, _ := artworkClosestScore(rom, artworkClosestWords(strings.Fields(key)))
		ranked = append(ranked, scored{key, score})
	}
	sort.Slice(ranked, func(a, b int) bool {
		if ranked[a].score != ranked[b].score {
			return ranked[a].score > ranked[b].score
		}
		return ranked[a].key < ranked[b].key
	})
	tags := artworkTags(stem)
	for _, r := range ranked {
		if len(out) >= n {
			break
		}
		out = append(out, idx.best(byKey[r.key], tags))
	}
	return out
}
