package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestVKKanaConvert(t *testing.T) {
	cases := []struct {
		raw, hira, rest string
	}{
		{"nihongo", "にほんご", ""},
		{"gakkou", "がっこう", ""},
		{"kya", "きゃ", ""},
		{"kan", "かん", ""},
		{"kani", "かに", ""},
		{"kanpai", "かんぱい", ""},
		{"konnichiwa", "こんにちわ", ""},
		{"konnichiha", "こんにちは", ""},
		{"toukyou", "とうきょう", ""},
		{"ko-hi-", "こーひー", ""},
		{"sha", "しゃ", ""},
		{"tsu", "つ", ""},
		{"fa", "ふぁ", ""},
		{"xtu", "っ", ""},
		{"situ", "しつ", ""},
		{"zibun", "じぶん", ""},
		{"matcha", "まっちゃ", ""},
		{"n", "ん", ""},
		{"k", "", "k"},
		{"ky", "", "ky"},
		{"ny", "", "ny"},
		{"nya", "にゃ", ""},
		{"nihong", "にほん", "g"},
	}
	for _, c := range cases {
		hira, rest := vkKanaConvert(c.raw)
		if hira != c.hira || rest != c.rest {
			t.Errorf("vkKanaConvert(%q) = %q, %q; want %q, %q", c.raw, hira, rest, c.hira, c.rest)
		}
	}
}

func TestVKKataFromHira(t *testing.T) {
	if got := vkKataFromHira("にほんご"); got != "ニホンゴ" {
		t.Fatalf("katakana = %q, want ニホンゴ", got)
	}
	if got := vkKataFromHira("こーひー"); got != "コーヒー" {
		t.Fatalf("katakana with long mark = %q, want コーヒー", got)
	}
}

func TestVKKanaCandidates(t *testing.T) {
	cands, pending, preedit := vkKanaStateFor("kan")
	if pending != "" || preedit != "かん" {
		t.Fatalf("kan state: pending %q preedit %q", pending, preedit)
	}
	if len(cands) != 3 || cands[0].text != "かん" || cands[1].text != "カン" || cands[2].text != "kan" {
		t.Fatalf("kan candidates = %+v", cands)
	}
	if cands[0].clear || cands[1].clear || !cands[2].clear {
		t.Fatalf("kan clear flags = %+v, want converted false and literal true", cands)
	}

	cands, pending, preedit = vkKanaStateFor("nihong")
	if pending != "g" || preedit != "にほんg" {
		t.Fatalf("nihong state: pending %q preedit %q", pending, preedit)
	}
	if len(cands) != 3 || cands[0].text != "にほん" || cands[1].text != "ニホン" || cands[2].text != "nihong" {
		t.Fatalf("nihong candidates = %+v", cands)
	}

	cands, pending, preedit = vkKanaStateFor("k")
	if pending != "" || preedit != "k" || len(cands) != 1 || cands[0].text != "k" || !cands[0].clear {
		t.Fatalf("k state = %+v pending %q preedit %q", cands, pending, preedit)
	}
}

func TestVKPinyinSplit(t *testing.T) {
	cases := []struct {
		raw  string
		segs []string
		rest string
	}{
		{"nihao", []string{"ni", "hao"}, ""},
		{"zhongguo", []string{"zhong", "guo"}, ""},
		{"fangan", []string{"fang", "an"}, ""},
		{"xian", []string{"xian"}, ""},
		{"woshih", []string{"wo", "shi"}, "h"},
		{"xyz", nil, "xyz"},
		{"", nil, ""},
	}
	for _, c := range cases {
		segs, rest := vkPinyinSplit(c.raw)
		if strings.Join(segs, "|") != strings.Join(c.segs, "|") || rest != c.rest {
			t.Errorf("vkPinyinSplit(%q) = %v, %q; want %v, %q", c.raw, segs, rest, c.segs, c.rest)
		}
	}
}

func TestVKPinyinCandidates(t *testing.T) {
	if cands, pending, _ := vkPinyinStateFor("ni"); len(cands) == 0 || cands[0].text != "你" || pending != "" {
		t.Fatalf("ni = %+v pending %q", cands, pending)
	}
	if cands, _, _ := vkPinyinStateFor("zhong"); len(cands) == 0 || cands[0].text != "中" {
		t.Fatalf("zhong = %+v", cands)
	}
	if cands, _, _ := vkPinyinStateFor("nihao"); len(cands) == 0 || cands[0].text != "你好" {
		t.Fatalf("nihao = %+v, want 你好 first", cands)
	}
	if cands, _, _ := vkPinyinStateFor("zhongguo"); len(cands) == 0 || cands[0].text != "中国" {
		t.Fatalf("zhongguo = %+v, want 中国 first", cands)
	}
	if cands, _, _ := vkPinyinStateFor("xiexie"); len(cands) == 0 || cands[0].text != "谢谢" {
		t.Fatalf("xiexie = %+v, want 谢谢 first", cands)
	}
	if cands, _, _ := vkPinyinStateFor("woaini"); len(cands) == 0 || cands[0].text != "我爱你" {
		t.Fatalf("woaini = %+v, want 我爱你 first", cands)
	}
	if cands, _, _ := vkPinyinStateFor("woshi"); len(cands) == 0 || cands[0].text != "我是" || len([]rune(cands[0].text)) != 2 {
		t.Fatalf("woshi = %+v, want 我是 first", cands)
	}
	if cands, pending, _ := vkPinyinStateFor("nih"); len(cands) == 0 || cands[0].text != "你" || pending != "h" {
		t.Fatalf("nih = %+v pending %q", cands, pending)
	}
	if cands, _, _ := vkPinyinStateFor("q"); len(cands) != 1 || cands[0].text != "q" || !cands[0].clear {
		t.Fatalf("q = %+v, want literal q", cands)
	}
	if cands, _, _ := vkPinyinStateFor("z"); len(cands) != 1 || cands[0].text != "z" || !cands[0].clear {
		t.Fatalf("z = %+v, want literal z", cands)
	}
	if cands, _, _ := vkPinyinStateFor("lve"); len(cands) == 0 || cands[0].text != "略" {
		t.Fatalf("lve = %+v, want 略 first", cands)
	}
	if cands, _, _ := vkPinyinStateFor("nve"); len(cands) == 0 || cands[0].text != "虐" {
		t.Fatalf("nve = %+v, want 虐 first", cands)
	}
	for _, tc := range []struct{ raw, want string }{
		{"hao", "好"}, {"guo", "国"}, {"wo", "我"}, {"shi", "是"}, {"ren", "人"},
	} {
		cands, _, _ := vkPinyinStateFor(tc.raw)
		if len(cands) == 0 || cands[0].text != tc.want {
			t.Errorf("%s first candidate = %+v, want %s", tc.raw, cands, tc.want)
		}
	}
}

// TestVKPinyinTablesWellFormed catches a phrase whose pinyin uses a syllable
// the table does not have, and a syllable key that can never match ASCII input.
func TestVKPinyinTablesWellFormed(t *testing.T) {
	vkPinyinSyllables, _ := vkPinyinTable()
	if len(vkPinyinSyllables) < 300 {
		t.Fatalf("pinyin table has %d syllables, want at least 300", len(vkPinyinSyllables))
	}
	for key, list := range vkPinyinSyllables {
		if key == "" {
			t.Fatal("empty pinyin syllable key")
		}
		for i := 0; i < len(key); i++ {
			if key[i] < 'a' || key[i] > 'z' {
				t.Errorf("syllable key %q has a non a-z byte", key)
				break
			}
		}
		if len(list) == 0 || list[0] == "" {
			t.Errorf("syllable %q has no characters", key)
		}
		seen := make(map[string]bool, len(list))
		for _, ch := range list {
			if seen[ch] {
				t.Errorf("syllable %q repeats %q", key, ch)
			}
			seen[ch] = true
		}
	}
	for key, phrase := range vkPinyinPhraseTable() {
		segs, rest := vkPinyinSplit(key)
		if rest != "" || len(segs) == 0 {
			t.Errorf("phrase %q splits to %v with leftover %q", key, segs, rest)
		}
		if len([]rune(phrase)) != len(segs) {
			t.Errorf("phrase %q = %q has %d chars for %d syllables", key, phrase, len([]rune(phrase)), len(segs))
		}
	}
}

// vkIMETestSetup puts the keyboard on a layout with composition, with an empty
// scene field, and restores everything the test touches.
func vkIMETestSetup(t *testing.T, layout string) *Config {
	t.Helper()
	c := vkLangTestSetup(t, map[string]interface{}{
		vkKeyLayouts: layout + ",en-US",
		vkKeyLayout:  layout,
		vkKeySounds:  false,
	})
	oldActive, oldCaret, oldInput, oldIME := virtualKeyboardActive, vkCaret, inputTextBuffer, vkIME
	oldWrites := userConfigWritesEnabled
	virtualKeyboardActive, vkCaret = true, -1
	inputTextBuffer = ""
	vkIME = vkIMEStore{}
	vkTarget = vkTargetScene
	userConfigWritesEnabled = false
	t.Cleanup(func() {
		virtualKeyboardActive, vkCaret, inputTextBuffer, vkIME = oldActive, oldCaret, oldInput, oldIME
		userConfigWritesEnabled = oldWrites
	})
	// vkLangTestSetup owns vkLayoutSig and vkTarget; refresh the layout cache.
	vkLayoutSig = ""
	vkLayoutChanged()
	return c
}

func TestVKComposeLayoutsExist(t *testing.T) {
	ja, zh := vkLayoutByID("ja"), vkLayoutByID("zh")
	if ja == nil || ja.Compose != "kana" || ja.Lang != "ja" || ja.Short != "JA" {
		t.Fatalf("ja layout = %+v", ja)
	}
	if zh == nil || zh.Compose != "pinyin" || zh.Lang != "zh" || zh.Short != "ZH" {
		t.Fatalf("zh layout = %+v", zh)
	}
	if vkComposeModeFor(vkLayoutByID("en-US")) != vkComposeNone {
		t.Fatal("en-US must not compose")
	}
}

func TestVKComposePinyinFlow(t *testing.T) {
	c := vkIMETestSetup(t, "zh")
	if got := vkStripModeNow(); got != vkStripCompose {
		t.Fatalf("strip mode = %v, want vkStripCompose", got)
	}
	if got := vkStripCount(); got != 3 {
		t.Fatalf("strip count = %d, want 3", got)
	}
	if vkStripHasContent() {
		t.Fatal("empty composition offered strip content")
	}
	if got := vkStripTip(); !strings.Contains(got, "pinyin") {
		t.Fatalf("tip = %q, want pinyin hint", got)
	}

	// Typing letters composes, and nothing reaches the field yet.
	vkTypeText("n", c)
	vkTypeText("i", c)
	if inputTextBuffer != "" {
		t.Fatalf("field = %q before commit, want empty", inputTextBuffer)
	}
	if vkIME.raw != "ni" || vkIMEPreeditDisplay() != "ni" {
		t.Fatalf("raw %q preedit %q", vkIME.raw, vkIMEPreeditDisplay())
	}
	// Backspace edits the composition, not the field.
	vkBackspace(c)
	if vkIME.raw != "n" || inputTextBuffer != "" {
		t.Fatalf("after backspace raw %q field %q", vkIME.raw, inputTextBuffer)
	}
	// A pending letter stays while the complete syllable is chosen.
	vkTypeText("i", c)
	vkTypeText("h", c)
	if vkIME.raw != "nih" || vkIME.pending != "h" {
		t.Fatalf("after nih raw %q pending %q", vkIME.raw, vkIME.pending)
	}
	if !vkIMECommitCandidate(0, c) {
		t.Fatal("candidate 0 did not commit")
	}
	if inputTextBuffer != "你" || vkIME.raw != "h" {
		t.Fatalf("after committing 你: field %q raw %q", inputTextBuffer, vkIME.raw)
	}
	vkTypeText("a", c)
	vkTypeText("o", c)
	vkTypeText(" ", c) // space commits the first candidate, no space inserted
	if inputTextBuffer != "你好" || vkIME.raw != "" {
		t.Fatalf("after hao + space: field %q raw %q", inputTextBuffer, vkIME.raw)
	}
	vkTypeText(" ", c) // nothing composing: a normal space
	if inputTextBuffer != "你好 " {
		t.Fatalf("second space: field %q, want 你好 + space", inputTextBuffer)
	}

	// Uppercase letters from a shifted key compose the same way.
	vkTypeText("H", c)
	vkTypeText("A", c)
	vkTypeText("O", c)
	if vkIME.raw != "hao" {
		t.Fatalf("uppercase raw = %q, want hao", vkIME.raw)
	}
	if !vkIMECommitCandidate(1, c) {
		t.Fatal("second candidate did not commit")
	}
	if got := inputTextBuffer; got != "你好 号" {
		t.Fatalf("second candidate: field %q, want 你好 号", got)
	}

	// Punctuation commits the composition first, then inserts itself.
	vkTypeText("n", c)
	vkTypeText("i", c)
	vkTypeText("!", c)
	if got := inputTextBuffer; got != "你好 号你!" {
		t.Fatalf("literal after compose: field %q", got)
	}
}

func TestVKComposeKanaFlow(t *testing.T) {
	c := vkIMETestSetup(t, "ja")
	if vkStripModeNow() != vkStripCompose {
		t.Fatalf("strip mode = %v, want vkStripCompose", vkStripModeNow())
	}
	for _, ch := range []string{"k", "a", "n"} {
		vkTypeText(ch, c)
	}
	if vkIME.raw != "kan" || vkIME.preedit != "かん" {
		t.Fatalf("kan raw %q preedit %q", vkIME.raw, vkIME.preedit)
	}
	// The strip stays hidden without the script face, so the tip explains it.
	if got := vkStripTip(); !strings.Contains(got, "romaji") {
		t.Fatalf("kana tip = %q", got)
	}
	vkTypeText(" ", c)
	if got := inputTextBuffer; got != "かん" {
		t.Fatalf("field after space = %q, want かん", got)
	}
	if vkIME.raw != "" {
		t.Fatalf("raw after commit = %q", vkIME.raw)
	}

	// A trailing unfinished syllable stays composing after the converted part.
	for _, ch := range []string{"n", "i", "h", "o", "n", "g"} {
		vkTypeText(ch, c)
	}
	if vkIME.pending != "g" || vkIME.preedit != "にほんg" {
		t.Fatalf("pending %q preedit %q", vkIME.pending, vkIME.preedit)
	}
	if !vkIMECommitCandidate(0, c) {
		t.Fatal("kana candidate 0 did not commit")
	}
	if got := inputTextBuffer; got != "かんにほん" {
		t.Fatalf("field after kana commit = %q", got)
	}
	if vkIME.raw != "g" {
		t.Fatalf("pending raw after commit = %q, want g", vkIME.raw)
	}
	// The next space commits the leftover literal letter.
	vkTypeText(" ", c)
	if got := inputTextBuffer; got != "かんにほんg" || vkIME.raw != "" {
		t.Fatalf("after pending commit: field %q raw %q", got, vkIME.raw)
	}

	// The literal candidate commits the whole raw string.
	for _, ch := range []string{"n", "i", "h", "o", "n", "g"} {
		vkTypeText(ch, c)
	}
	if !vkIMECommitCandidate(2, c) {
		t.Fatal("literal kana candidate did not commit")
	}
	if got := inputTextBuffer; got != "かんにほんgnihong" || vkIME.raw != "" {
		t.Fatalf("literal commit: field %q raw %q", got, vkIME.raw)
	}

	// Escape cancels the composition without touching the field.
	vkTypeText("k", c)
	if !vkIMECancel() || vkIME.raw != "" {
		t.Fatalf("cancel left raw %q", vkIME.raw)
	}
	if got := inputTextBuffer; got != "かんにほんgnihong" {
		t.Fatalf("cancel changed the field: %q", got)
	}
}

func TestVKComposeHidesWhereStripIsHidden(t *testing.T) {
	c := vkIMETestSetup(t, "zh")
	vkTarget = vkTargetWiFi
	if got := vkStripModeNow(); got != vkStripHidden {
		t.Fatalf("secret target strip mode = %v, want hidden", got)
	}
	oldPass := wifiPassphraseBuffer
	t.Cleanup(func() { wifiPassphraseBuffer = oldPass })
	wifiPassphraseBuffer = ""
	vkTypeText("n", c)
	vkTypeText("i", c)
	if wifiPassphraseBuffer != "ni" || vkIME.raw != "" {
		t.Fatalf("secret field %q raw %q; want direct letters", wifiPassphraseBuffer, vkIME.raw)
	}
	vkTarget = vkTargetScene
	if got := vkStripModeNow(); got != vkStripCompose {
		t.Fatalf("scene strip mode = %v, want vkStripCompose", got)
	}
}

func TestVKComposeCutByLayoutChange(t *testing.T) {
	c := vkIMETestSetup(t, "zh")
	vkTypeText("n", c)
	vkTypeText("i", c)
	if vkIME.raw != "ni" {
		t.Fatalf("raw = %q", vkIME.raw)
	}
	vkLayoutChanged()
	if vkIME.raw != "" || len(vkIME.cands) != 0 {
		t.Fatalf("layout change kept composition: %+v", vkIME)
	}
	if vkStripModeNow() != vkStripCompose {
		t.Fatal("zh layout did not compose after vkLayoutChanged")
	}
}

func TestVKPhysicalPreeditEvent(t *testing.T) {
	old := textPreedit
	t.Cleanup(func() { textPreedit = old })
	textPreeditClear()

	e := &sdl.TextEditingEvent{}
	copy(e.Text[:], "にほん")
	e.Start, e.Length = 1, 3
	handleTextEditingEvent(e)
	if textPreedit != "にほん" {
		t.Fatalf("preedit = %q, want にほん", textPreedit)
	}

	// An empty pre-edit (the system committed or cancelled) clears it.
	handleTextEditingEvent(&sdl.TextEditingEvent{})
	if textPreedit != "" {
		t.Fatalf("empty editing event left preedit %q", textPreedit)
	}
	textPreeditClear()
}
