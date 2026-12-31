package main

import (
	"strings"
	"testing"
)

// TestChatStructuredLines covers how Juka AI answers become headings, bullets,
// numbered steps and code lines. The bubble bullets and headings come from
// these kinds and markers.
func TestChatStructuredLines(t *testing.T) {
	answer := "Try this first.\n\n" +
		"## Steps\n" +
		"1. Open **Settings**.\n" +
		"2. Pick [Storage](https://example.com/storage).\n" +
		"   - then tap `Clear cache`\n" +
		"- Keep `plugin_shares.sql` safe.\n" +
		"```sh\n" +
		"echo hi\n" +
		"```\n" +
		"What I checked:\n" +
		"Storage has 3 GB free.\n"
	lines := chatStructuredLines(answer)
	want := []struct {
		kind   chatLineKind
		text   string
		marker string
		gap    bool
		depth  int
	}{
		{chatLinePlain, "Try this first.", "", false, 0},
		{chatLineHeading, "Steps", "", true, 0},
		{chatLineNumber, "Open Settings.", "1.", false, 0},
		{chatLineNumber, "Pick Storage (https://example.com/storage).", "2.", false, 0},
		{chatLineBullet, "then tap Clear cache", "•", false, 1},
		{chatLineBullet, "Keep plugin_shares.sql safe.", "•", false, 0},
		{chatLineCode, "echo hi", "", false, 0},
		{chatLineHeading, "What I checked", "", true, 0},
		{chatLinePlain, "Storage has 3 GB free.", "", false, 0},
	}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(lines), len(want), lines)
	}
	for i, w := range want {
		got := lines[i]
		if got.kind != w.kind || got.text != w.text || got.marker != w.marker || got.gapBefore != w.gap || got.depth != w.depth {
			t.Fatalf("line %d = %+v, want %+v", i, got, w)
		}
	}
}

// TestChatStructuredLinesPlain keeps ordinary prose as plain lines and does
// not treat a normal sentence with a colon as a section title.
func TestChatStructuredLinesPlain(t *testing.T) {
	lines := chatStructuredLines("Open Settings: then choose Display and change the wallpaper.\n" +
		"Use *.log files and groq_api_key as shown.")
	if len(lines) != 2 {
		t.Fatalf("lines = %+v", lines)
	}
	for i, line := range lines {
		if line.kind != chatLinePlain || line.marker != "" {
			t.Fatalf("line %d = %+v, want plain", i, line)
		}
	}
	if lines[1].text != "Use *.log files and groq_api_key as shown." {
		t.Fatalf("identifiers changed: %q", lines[1].text)
	}
	if lines := chatStructuredLines("---\n\n"); len(lines) != 0 {
		t.Fatalf("rule only text made lines: %+v", lines)
	}
}

// TestChatAnswerPromptsKeepStructure checks the prompts still ask for the
// headings, bullets and numbered steps the bubble renders.
func TestChatAnswerPromptsKeepStructure(t *testing.T) {
	for name, prompt := range map[string]string{"chat": groqSystemPrompt, "agent": aiAgentPrompt} {
		for _, want := range []string{"heading", "bullet", "numbered", "plain text"} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("%s prompt does not ask for %q", name, want)
			}
		}
	}
}

func TestChatLooksLikeHeading(t *testing.T) {
	for _, s := range []string{"Steps:", "What I checked:"} {
		if !chatLooksLikeHeading(s) {
			t.Fatalf("%q should be a heading", s)
		}
	}
	for _, s := range []string{"Open Settings: then choose Display.", "https://example.com:", "Is this right?"} {
		if chatLooksLikeHeading(s) {
			t.Fatalf("%q should not be a heading", s)
		}
	}
}
