package main

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLunarxEpisodeURL(t *testing.T) {
	ep, ok := lunarxIsEpisodeURL("https://lunarx.cz/anime/174427/1/1")
	if !ok || ep.Slug != "174427" || ep.Season != 1 || ep.Episode != 1 || ep.AniListID != 174427 {
		t.Fatalf("episode URL parsed as %+v (%v)", ep, ok)
	}
	if _, ok := lunarxIsEpisodeURL("https://lunarx.cz/anime/174427"); ok {
		t.Fatal("a series page is not an episode page")
	}
	if _, ok := lunarxIsEpisodeURL("https://example.com/anime/174427/1/1"); ok {
		t.Fatal("another host is not a Lunar episode")
	}
	if embed, ok := lunarxFlixCloudEmbed("https://flixcloud.cc/e/diyjosv49jsw?v=2"); !ok || embed == "" {
		t.Fatalf("FlixCloud embed not recognised (%v)", ok)
	}
	if _, ok := lunarxFlixCloudEmbed("https://flixcloud.cc/"); ok {
		t.Fatal("FlixCloud home is not an embed")
	}
}

func TestLunarxFlixFields(t *testing.T) {
	got := lunarxFlixFields("3411645edcc7ddf8")
	want := lunarxFlixFieldNames{
		keyField:      "kf_6013ba66",
		ivField:       "ivf_78fbe2df",
		containerName: "cd_385cf6e3",
		arrayName:     "ad_413f33cf",
		objectName:    "od_ec4d8794",
		tokenField:    "7f617d8938cf3b0e_38cf3b0e",
		keyFrag2Field: "83aab248fb361853_464e3fc7",
	}
	if got != want {
		t.Fatalf("field map = %+v, want %+v", got, want)
	}
}

func TestLunarxSvelteResolve(t *testing.T) {
	data := []any{
		map[string]any{"name": float64(1), "count": float64(2), "list": float64(3)},
		"hello",
		float64(0),
		[]any{float64(1), float64(2)},
	}
	root, ok := lunarxSvelteResolve(data, 0).(map[string]any)
	if !ok {
		t.Fatal("root did not resolve to an object")
	}
	if root["name"] != "hello" {
		t.Fatalf("name = %v", root["name"])
	}
	if n, ok := root["count"].(float64); !ok || n != 0 {
		t.Fatalf("count = %#v", root["count"])
	}
	list, ok := root["list"].([]any)
	if !ok || len(list) != 2 || list[0] != "hello" || list[1] != float64(0) {
		t.Fatalf("list = %#v", root["list"])
	}
}

func TestLunarxDecryptFlixPlaylist(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	plain := []byte("#EXTM3U\n#EXTINF:6.0,\nseg0.ts\n")
	obfuscated := make([]byte, len(plain))
	for i := range plain {
		obfuscated[i] = plain[i] ^ key[i%len(key)]
	}
	encoded := base64.StdEncoding.EncodeToString(obfuscated)
	got, err := lunarxDecryptFlixPlaylist([]byte(encoded), key)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("decrypt = %q, %v", got, err)
	}
	if got, err := lunarxDecryptFlixPlaylist(plain, nil); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("plain playlist = %q, %v", got, err)
	}
}

func TestLunarxRelayDecryptsFlixPlaylist(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	plain := []byte("#EXTM3U\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\",IV=0x00000000000000000000000000000001\n" +
		"#EXTINF:6.0,\nhttps://fernbucket.cc/seg0.png\n")
	obfuscated := make([]byte, len(plain))
	for i := range plain {
		obfuscated[i] = plain[i] ^ key[i%len(key)]
	}
	encoded := base64.StdEncoding.EncodeToString(obfuscated)
	var keyReferer string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/key.bin") {
			keyReferer = r.Header.Get("Referer")
			_, _ = w.Write([]byte("0123456789abcdef"))
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte(encoded))
	}))
	defer upstream.Close()
	relay, err := newMediaRelayServer()
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	videoURL := relay.urlForWithOptions(upstream.URL+"/video.m3u8", mediaRelayRouteOptions{
		xorKey:  key,
		referer: "https://flixcloud.cc/",
	})
	resp, err := http.Get(videoURL)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(body, []byte("#EXTM3U")) {
		t.Fatalf("relay playlist HTTP %d: %.120q", resp.StatusCode, body)
	}
	keyRoute, segmentRoute := "", ""
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, "#EXT-X-KEY:") {
			if i := strings.Index(line, `URI="`); i >= 0 {
				rest := line[i+len(`URI="`):]
				if j := strings.Index(rest, `"`); j >= 0 {
					keyRoute = rest[:j]
				}
			}
		} else if line != "" && !strings.HasPrefix(line, "#") {
			segmentRoute = line
		}
	}
	if !strings.HasPrefix(keyRoute, relay.base+"/r/") {
		t.Fatalf("key URI was not rewritten to the relay: %q", keyRoute)
	}
	if !strings.HasPrefix(segmentRoute, relay.base+"/r/") || !strings.HasSuffix(segmentRoute, ".ts") {
		t.Fatalf("image-named segment URI was not rewritten to a .ts relay route: %q", segmentRoute)
	}
	keyResp, err := http.Get(keyRoute)
	if err != nil {
		t.Fatal(err)
	}
	keyResp.Body.Close()
	if keyResp.StatusCode != http.StatusOK || keyReferer != "https://flixcloud.cc/" {
		t.Fatalf("relay key request HTTP %d, Referer %q", keyResp.StatusCode, keyReferer)
	}
}

func TestLunarxParseFlixMaster(t *testing.T) {
	base, _ := url.Parse("https://fetch8.flixcloud.cc/_v8/tok/master.m3u8")
	master := []byte("#EXTM3U\n" +
		"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"audio\",LANGUAGE=\"eng\",NAME=\"English\",DEFAULT=YES,AUTOSELECT=YES,URI=\"../audio/audio.m3u8\"\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=5184,RESOLUTION=1920x1080,AUDIO=\"audio\",CODECS=\"avc1.64001f,mp4a.40.2\"\n" +
		"../video/video.m3u8\n")
	video, audio, err := lunarxParseFlixMaster(master, base, 0)
	if err != nil {
		t.Fatal(err)
	}
	if video != "https://fetch8.flixcloud.cc/_v8/video/video.m3u8" {
		t.Fatalf("video = %q", video)
	}
	if audio != "https://fetch8.flixcloud.cc/_v8/audio/audio.m3u8" {
		t.Fatalf("audio = %q", audio)
	}
}

func TestLunarxFlixWasmKeys(t *testing.T) {
	decode := func(s string) []byte {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	payload := decode("AGFzbQEAAAABEQNgAX8AYAV/f39/fwBgAAF/AwQDAAECBQMBAAEGBgF/AUEACwcZBAZtZW1vcnkCAAJfcwAAAl9yAAECX2MAAgrXAQMGACAAJAALjwEBA39BACEFA0ACQCAFIARPDQAgACAFai0AACABIAVqLQAAcyACIAVqLQAAcyEGIAZBAHRB/wFxIAZBCHZyIQYgBkEAdEH/AXEgBkEIdnIhBiAGQYEBakH/AXEhBiAGQQ5zIQYgBUHJAGwjAGpB/wFxIQcgBiAHcyEGIAMgBWogBjoAACAFQQFqIQUMAQsLCz0BAX9BACEAA0ACQCAAQSBPDQBBkBAgAGpB0A8gAGotAABB8A8gAGotAABzOgAAIABBAWohAAwBCwtBkBALC0cBAEHQDwtAJ0JfeaCIcSSYx8XebHh5KqUWwbC+CIN9HFrSSqpiv85K3art1/7Dp99swqweKiwhYHoEVwQo7Jb9pTQ4QAMvhA==")
	seed := "3411645edcc7ddf8"
	seedValue := uint32(0x3411645e)
	keyMaterial, playlistKey, err := lunarxFlixWasmKeys(payload, seedValue,
		decode("DEHoo0WWdTJLH8ufGWPpr/vEbapmrBiqEbc6wJ6OT64="),
		decode("GmgLoGB7Xoqf1R+8rXSUHrxzctbjFXIj1g4BqxYOLDU="),
		decode("fhmK5rNSznDaVaJf5A0+Uz9moGDaxIaIR2eBPHc9TnQ="))
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(keyMaterial); got != "b91814519b857c1a27c1c172158696c8196bce5afcabc761392efdc7d4934c4b" {
		t.Fatalf("key material = %s", got)
	}
	if got := hex.EncodeToString(playlistKey); got != "6d9ff5947776b28347ab07727252550bc56cc5e7ba206febe1ffe672ea61904a" {
		t.Fatalf("playlist key = %s", got)
	}
	_ = seed
}

func TestLunarxMetaContent(t *testing.T) {
	html := `<html><head><title>Zombie - Episode 1 | Lunar</title>` +
		`<meta name="description" content="Watch &amp; stream.">` +
		`<meta property="og:image" content="https://lunarx.cz/api/og/anime?slug=1&amp;season=1"></head></html>`
	if got := lunarxMetaContent(html, "description"); got != "Watch & stream." {
		t.Fatalf("description = %q", got)
	}
	if got := lunarxMetaContent(html, "og:image"); !strings.Contains(got, "slug=1&season=1") {
		t.Fatalf("og:image = %q", got)
	}
	if got := lunarxDocumentTitle(html); got != "Zombie - Episode 1 | Lunar" {
		t.Fatalf("title = %q", got)
	}
}
