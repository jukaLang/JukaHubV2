package main

// chatformat.go — readable structure for Juka AI's answers.
//
// Models answer in light markdown or with section labels, bullets and numbered
// steps. The chat bubble draws those as real structure: an accent bar and
// accent text for headings, a bullet or number in the gutter, hanging indents
// for wrapped points, and code blocks in secondary ink. Other people's
// messages stay plain text, exactly as they were typed.

import (
	"strings"

	"github.com/veandco/go-sdl2/ttf"
)

// chatLineKind is how a line of an answer is drawn.
type chatLineKind uint8

const (
	chatLinePlain chatLineKind = iota
	chatLineHeading
	chatLineBullet
	chatLineNumber
	chatLineCode
)

// chatStructuredLine is one parsed line before wrapping. depth indents nested
// bullets; marker is the gutter text ("•" or "3.").
type chatStructuredLine struct {
	kind      chatLineKind
	text      string
	marker    string
	depth     int
	gapBefore bool
}

// chatStructuredLines parses light markdown and plain section labels into
// lines the answer bubble can draw. Pure.
func chatStructuredLines(text string) []chatStructuredLine {
	text = chatTextReplacer.Replace(text)
	rawLines := strings.Split(text, "\n")
	out := make([]chatStructuredLine, 0, len(rawLines))
	pendingGap := false
	inCode := false
	hadLine := false

	emit := func(line chatStructuredLine) {
		if line.text == "" {
			return
		}
		if !hadLine {
			line.gapBefore = false
		} else if pendingGap {
			line.gapBefore = true
		} else if line.kind == chatLineHeading && out[len(out)-1].kind != chatLineHeading {
			// Put air around a section title even when the model did not.
			line.gapBefore = true
		}
		pendingGap = false
		hadLine = true
		out = append(out, line)
	}

	for _, raw := range rawLines {
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			if trimmed != "" {
				emit(chatStructuredLine{kind: chatLineCode, text: line})
			}
			continue
		}
		if trimmed == "" {
			if hadLine {
				pendingGap = true
			}
			continue
		}
		if chatIsRule(trimmed) {
			if hadLine {
				pendingGap = true
			}
			continue
		}
		leading := len(line) - len(strings.TrimLeft(line, " \t"))
		depth := leading / 2
		if depth > 2 {
			depth = 2
		}
		if heading, ok := chatMarkdownHeading(trimmed); ok {
			emit(chatStructuredLine{kind: chatLineHeading, text: chatStripInlineMarkdown(heading)})
			continue
		}
		if body, ok := chatBulletBody(trimmed); ok {
			emit(chatStructuredLine{
				kind: chatLineBullet, marker: "•",
				text: chatStripInlineMarkdown(strings.TrimSpace(body)), depth: depth,
			})
			continue
		}
		if marker, body, ok := chatNumberBody(trimmed); ok {
			emit(chatStructuredLine{
				kind: chatLineNumber, marker: marker,
				text: chatStripInlineMarkdown(strings.TrimSpace(body)), depth: depth,
			})
			continue
		}
		plain := chatStripInlineMarkdown(trimmed)
		if plain == "" {
			continue
		}
		if chatLooksLikeHeading(plain) {
			emit(chatStructuredLine{kind: chatLineHeading, text: strings.TrimSpace(strings.TrimSuffix(plain, ":"))})
			continue
		}
		emit(chatStructuredLine{kind: chatLinePlain, text: plain})
	}
	return out
}

// chatIsRule reports whether a line is a markdown horizontal rule.
func chatIsRule(s string) bool {
	bare := strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if len(bare) < 3 {
		return false
	}
	for _, r := range bare {
		if r != '-' && r != '*' && r != '_' {
			return false
		}
	}
	return true
}

// chatMarkdownHeading reads "# Title" or "### Title". ok is false for a line
// that only looks like a heading (for example "#1 issue").
func chatMarkdownHeading(s string) (string, bool) {
	n := 0
	for n < len(s) && s[n] == '#' {
		n++
	}
	if n == 0 || n > 6 || n >= len(s) || s[n] != ' ' {
		return "", false
	}
	title := strings.TrimSpace(strings.Trim(s[n:], "# "))
	return title, title != ""
}

// chatBulletBody reads "- item", "* item", "• item" and the like.
func chatBulletBody(s string) (string, bool) {
	for _, prefix := range []string{"- ", "* ", "• ", "· ", "– ", "— "} {
		if strings.HasPrefix(s, prefix) {
			return strings.TrimPrefix(s, prefix), true
		}
	}
	return "", false
}

// chatNumberBody reads "1. item" or "1) item".
func chatNumberBody(s string) (marker, body string, ok bool) {
	i := 0
	for i < len(s) && i < 3 && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i >= len(s) || (s[i] != '.' && s[i] != ')') {
		return "", "", false
	}
	if i+1 >= len(s) || s[i+1] != ' ' {
		return "", "", false
	}
	return s[:i] + ".", s[i+2:], true
}

// chatLooksLikeHeading reports whether a plain line is a short section label
// such as "Steps:" or "What I checked:".
func chatLooksLikeHeading(s string) bool {
	if !strings.HasSuffix(s, ":") || len([]rune(s)) > 56 {
		return false
	}
	if strings.Contains(s, "://") || strings.Contains(s, ". ") || strings.Contains(s, "? ") {
		return false
	}
	return strings.Count(s, " ") <= 7
}

// chatStripInlineMarkdown removes the decoration models put around words:
// bold, code ticks, strike-through, and [label](url) links. Underscores inside
// names such as groq_api_key are left alone.
func chatStripInlineMarkdown(s string) string {
	if s == "" {
		return s
	}
	s = chatMarkdownLinkText(s)
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "~~", "")
	s = strings.ReplaceAll(s, "`", "")
	// A whole line wrapped in single asterisks is italic; keep other
	// asterisks (for example "*.log") as typed.
	if len(s) > 2 && strings.HasPrefix(s, "*") && strings.HasSuffix(s, "*") &&
		!strings.HasPrefix(s, "**") && !strings.Contains(s[1:len(s)-1], "*") {
		s = s[1 : len(s)-1]
	}
	return strings.TrimSpace(s)
}

// chatMarkdownLinkText turns [label](url) into "label (url)" so the link is
// still shown and opened; a bare URL is left as it is.
func chatMarkdownLinkText(s string) string {
	for {
		open := strings.IndexByte(s, '[')
		if open < 0 {
			return s
		}
		close := strings.Index(s[open:], "](")
		if close < 0 {
			return s
		}
		close += open
		end := strings.IndexByte(s[close+2:], ')')
		if end < 0 {
			return s
		}
		end += close + 2
		label := strings.TrimSpace(s[open+1 : close])
		url := strings.TrimSpace(s[close+2 : end])
		replacement := label
		if url != "" && !strings.EqualFold(label, url) {
			replacement = label + " (" + url + ")"
		}
		s = s[:open] + replacement + s[end+1:]
	}
}

// chatWrapStructuredText lays out an AI answer with headings, bullets,
// numbered steps and code blocks. Each logical line is wrapped by the normal
// wrapper, then shifted for its gutter so wrapped lines align under the text.
func chatWrapStructuredText(font *ttf.Font, text string, maxW int32, maxLines int) chatTextLayout {
	if maxLines <= 0 {
		maxLines = chatMaxLines
	}
	if font == nil || maxW <= 0 {
		return chatWrapText(font, text, maxW, maxLines)
	}
	logical := chatStructuredLines(text)
	out := chatTextLayout{}
	for _, sl := range logical {
		if len(out.lines) >= maxLines {
			out.truncated = true
			break
		}
		if sl.gapBefore && len(out.lines) > 0 &&
			len(out.lines[len(out.lines)-1].segs) > 0 && len(out.lines) < maxLines {
			out.lines = append(out.lines, chatLine{kind: chatLinePlain})
		}
		if len(out.lines) >= maxLines {
			out.truncated = true
			break
		}
		base := int32(sl.depth) * chatPx(14)
		markerW := int32(0)
		textIndent := base
		if sl.marker != "" {
			markerW, _ = measureTextRaw(font, sl.marker)
			textIndent = base + markerW + chatPx(8)
		}
		if sl.kind == chatLineHeading || sl.kind == chatLineCode {
			base = 0
			textIndent = chatPx(12)
		}
		innerW := maxW - textIndent
		if innerW < chatPx(40) {
			base, textIndent, innerW = 0, 0, maxW
		}
		remaining := maxLines - len(out.lines)
		sub := chatWrapText(font, sl.text, innerW, remaining)
		if sub.truncated {
			out.truncated = true
		}
		for i := range sub.lines {
			line := sub.lines[i]
			for j := range line.segs {
				line.segs[j].x += textIndent
			}
			line.w += textIndent
			line.kind = sl.kind
			if i == 0 && sl.marker != "" {
				line.marker = sl.marker
				line.markerX = base
			}
			if line.w > out.width {
				out.width = line.w
			}
			out.lines = append(out.lines, line)
		}
	}
	return out
}
