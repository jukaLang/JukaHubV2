package main

import (
	"context"
	"errors"
	"testing"
)

// optionsEndBefore reports whether want is the single operand after the "--"
// terminator: exactly one argument follows it.
func optionsEndBefore(args []string, want string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--" {
			return i == len(args)-2 && args[i+1] == want
		}
	}
	return false
}

func TestYtDlpURLsFollowTheOptionTerminator(t *testing.T) {
	const page = "https://www.youtube.com/watch?v=dQw4w9WgXcQ"

	job := downloadJob{URL: page, Kind: downloadKindVideo}
	for name, args := range map[string][]string{
		"downloadArgs":      downloadArgs(t.TempDir(), job, &Config{}),
		"videoDownloadArgs": videoDownloadArgs(t.TempDir(), job, &Config{}),
		"ytdlArgs":          ytdlArgs(&Config{}, "", page, t.TempDir(), ytdlAttempt{name: "single file"}),
	} {
		if !optionsEndBefore(args, page) {
			t.Fatalf("%s: the page URL is not the operand after \"--\": %v", name, args)
		}
	}

	var got []string
	_, _ = resolveWithRunner(context.Background(), page, 720, nil, false,
		func(_ context.Context, args []string) (string, error) {
			if got == nil {
				got = args
			}
			return "", errors.New("stop after the first attempt")
		})
	if got == nil || !optionsEndBefore(got, page) {
		t.Fatalf("stream extraction: the source is not the operand after \"--\": %v", got)
	}
}

func TestChatYouTubeIDIsExactlyElevenURLSafeCharacters(t *testing.T) {
	valid := []string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ",
	}
	for _, u := range valid {
		if id := chatYouTubeID(u); id != "dQw4w9WgXcQ" {
			t.Fatalf("chatYouTubeID(%q) = %q, want the 11-character id", u, id)
		}
	}
	invalid := []string{
		// A query that breaks out of its quoting carries yt-dlp options.
		`https://www.youtube.com/watch?v=dQw4w9WgXcQ%22%20--print-to-file%20/tmp/x`,
		`https://www.youtube.com/watch?v=a%22%20--script=x`,
		// A channel path, a short id and an overlong one are not videos.
		"https://www.youtube.com/watch?v=abcdef",
		"https://youtu.be/abcdef",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQextra",
	}
	for _, u := range invalid {
		if id := chatYouTubeID(u); id != "" {
			t.Fatalf("chatYouTubeID(%q) = %q, want rejection", u, id)
		}
	}
}
