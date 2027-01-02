package main

// spotify.go — Spotify links, embed previews and the optional Web API search.
//
// The Spotify screen (spotify_ui.go) plays the 30-second MP3 previews Spotify
// publishes on its embed pages. The embed page carries a __NEXT_DATA__ JSON
// blob with the track list and each track's audioPreview URL, so no Spotify
// account or Premium subscription is needed to listen through JukaHub's music
// player. Search is optional: it uses a free Spotify Web API app's Client ID
// and Client secret (the Client Credentials flow), stored encrypted in
// spotify.json beside the other settings.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	spotifyTokenURL   = "https://accounts.spotify.com/api/token"
	spotifySearchURL  = "https://api.spotify.com/v1/search"
	spotifyEmbedBase  = "https://open.spotify.com/embed/"
	spotifyOpenBase   = "https://open.spotify.com/"
	spotifyUserAgent  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36"
	spotifyEmbedLimit = 4 << 20
	spotifyAPILimit   = 2 << 20
	spotifyPreviewSec = 30
)

// ── Settings ──────────────────────────────────────────────────────────────

type spotifySettings struct {
	V            int    `json:"v"`
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
}

var spotifyStore struct {
	mu       sync.Mutex
	loaded   bool
	value    spotifySettings
	secret   string
	secretOK bool
}

var spotifySettingsPath = func() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "spotify.json")
}

func spotifyLoadLocked() {
	if spotifyStore.loaded {
		return
	}
	spotifyStore.loaded = true
	p := spotifySettingsPath()
	if p == "" {
		return
	}
	var s spotifySettings
	if _, err := readJSONWithBackup(p, &s); err == nil {
		spotifyStore.value = s
		if s.ClientSecret != "" {
			plain, derr := DecryptString(s.ClientSecret)
			if derr != nil {
				logWarn("spotify", "cannot read client secret: %v", derr)
			} else {
				spotifyStore.secret, spotifyStore.secretOK = plain, true
			}
		}
	} else if !os.IsNotExist(err) {
		logWarn("spotify", "ignoring spotify.json: %v", err)
	}
}

// spotifyCleanCredential trims and checks one Client ID or Client secret.
func spotifyCleanCredential(raw, label string) (string, error) {
	s := strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), "\"'`"))
	if s == "" {
		return "", fmt.Errorf("Paste the %s first", label)
	}
	if len(s) > 200 {
		return "", fmt.Errorf("That %s is far too long — copy it again", label)
	}
	for _, r := range s {
		if r <= ' ' || r > '~' {
			return "", fmt.Errorf("The %s has spaces or unusual characters — copy it again", label)
		}
	}
	return s, nil
}

// spotifyClient returns the stored Web API client ID and decrypted secret.
func spotifyClient() (string, string) {
	spotifyStore.mu.Lock()
	defer spotifyStore.mu.Unlock()
	spotifyLoadLocked()
	if !spotifyStore.secretOK {
		return strings.TrimSpace(spotifyStore.value.ClientID), ""
	}
	return strings.TrimSpace(spotifyStore.value.ClientID), strings.TrimSpace(spotifyStore.secret)
}

func spotifySearchReady() bool {
	id, secret := spotifyClient()
	return id != "" && secret != ""
}

func spotifySaveClient(clientID, clientSecret string) error {
	id, err := spotifyCleanCredential(clientID, "Spotify Client ID")
	if err != nil {
		return err
	}
	secret, err := spotifyCleanCredential(clientSecret, "Spotify Client secret")
	if err != nil {
		return err
	}
	enc, err := EncryptString(secret)
	if err != nil {
		return errors.New("could not encrypt the Client secret on this device")
	}
	spotifyStore.mu.Lock()
	defer spotifyStore.mu.Unlock()
	spotifyLoadLocked()
	next := spotifySettings{V: 1, ClientID: id, ClientSecret: enc}
	p := spotifySettingsPath()
	if p == "" {
		return errors.New("the settings folder is unavailable")
	}
	data, err := marshalStoreJSON(next)
	if err != nil {
		return err
	}
	if err := AtomicWrite(p, data, 0o600); err != nil {
		return err
	}
	spotifyStore.value = next
	spotifyStore.secret, spotifyStore.secretOK = secret, true
	spotifyTokenReset()
	return nil
}

// ── HTTP ──────────────────────────────────────────────────────────────────

var spotifyHTTP = sync.OnceValue(func() *http.Client {
	return &http.Client{Transport: ytTransport(), Timeout: 25 * time.Second}
})

func spotifyNetError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		err = ue.Err
	}
	return errors.New(firstLine(err.Error()))
}

// spotifyErrorText is a Spotify network or API error as a sentence for the
// screen.
func spotifyErrorText(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "Stopped"
	case errors.Is(err, context.DeadlineExceeded):
		return "Spotify did not answer in time"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "no such host"),
		strings.Contains(msg, "network is unreachable"),
		strings.Contains(msg, "connection refused"),
		strings.Contains(msg, "i/o timeout"),
		strings.Contains(msg, "TLS handshake timeout"):
		return "Could not reach Spotify — check the connection"
	case strings.Contains(msg, "certificate"):
		return "Could not verify Spotify's certificate — check the device's clock"
	}
	if msg == "" {
		return "Spotify did not answer"
	}
	if msg[0] >= 'a' && msg[0] <= 'z' {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	return msg
}

// ── Links and references ──────────────────────────────────────────────────

type spotifyRef struct {
	Kind string
	ID   string
}

func spotifyKindLabel(kind string) string {
	switch strings.ToLower(kind) {
	case "track":
		return "Track"
	case "album":
		return "Album"
	case "playlist":
		return "Playlist"
	case "artist":
		return "Artist"
	}
	return "Spotify"
}

func spotifyIDValid(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func (r spotifyRef) valid() bool {
	if !spotifyIDValid(r.ID) {
		return false
	}
	switch strings.ToLower(r.Kind) {
	case "track", "album", "playlist", "artist":
		return true
	}
	return false
}

func spotifyItemURL(kind, id string) string {
	return spotifyOpenBase + strings.ToLower(kind) + "/" + url.PathEscape(id)
}

func spotifyEmbedURL(kind, id string) string {
	return spotifyEmbedBase + strings.ToLower(kind) + "/" + url.PathEscape(id)
}

// spotifyParseLink reads an open.spotify.com URL or a spotify: URI. The kind
// and ID are returned for a track, album, playlist or artist link.
func spotifyParseLink(raw string) (spotifyRef, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return spotifyRef{}, false
	}
	if strings.HasPrefix(strings.ToLower(s), "spotify:") {
		parts := strings.Split(s, ":")
		if len(parts) >= 3 {
			kind := strings.ToLower(parts[1])
			id := strings.TrimSpace(parts[2])
			ref := spotifyRef{Kind: kind, ID: id}
			if ref.valid() {
				return ref, true
			}
		}
		return spotifyRef{}, false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return spotifyRef{}, false
	}
	host := strings.ToLower(u.Hostname())
	if host != "open.spotify.com" && host != "embed.spotify.com" && host != "play.spotify.com" {
		return spotifyRef{}, false
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := 0; i+1 < len(segments); i++ {
		kind := strings.ToLower(segments[i])
		ref := spotifyRef{Kind: kind, ID: strings.TrimSpace(segments[i+1])}
		if ref.valid() {
			return ref, true
		}
	}
	return spotifyRef{}, false
}

// spotifyFindLink finds a Spotify link inside a sentence, such as the text a
// phone shares from the Spotify app.
func spotifyFindLink(raw string) (spotifyRef, bool) {
	if ref, ok := spotifyParseLink(raw); ok {
		return ref, true
	}
	for _, field := range strings.Fields(raw) {
		field = strings.Trim(field, "<>()[]{}\"'.,;")
		if ref, ok := spotifyParseLink(field); ok {
			return ref, true
		}
	}
	return spotifyRef{}, false
}

func spotifyShortLink(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "spotify.link" || host == "spoti.fi"
}

// spotifyFindShortLink finds a spotify.link / spoti.fi URL in shared text.
func spotifyFindShortLink(raw string) string {
	if spotifyShortLink(raw) {
		return strings.TrimSpace(raw)
	}
	for _, field := range strings.Fields(raw) {
		field = strings.Trim(field, "<>()[]{}\"'.,;")
		if spotifyShortLink(field) {
			return field
		}
	}
	return ""
}

// spotifyResolveRef parses a link, following a spotify.link / spoti.fi short
// link when needed.
func spotifyResolveRef(ctx context.Context, raw string) (spotifyRef, error) {
	if ref, ok := spotifyFindLink(raw); ok {
		return ref, nil
	}
	short := spotifyFindShortLink(raw)
	if short == "" {
		return spotifyRef{}, errors.New("Paste a Spotify track, album, playlist or artist link")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, short, nil)
	if err != nil {
		return spotifyRef{}, err
	}
	req.Header.Set("User-Agent", spotifyUserAgent)
	resp, err := spotifyHTTP().Do(req)
	if err != nil {
		return spotifyRef{}, spotifyNetError(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.Request != nil && resp.Request.URL != nil {
		if ref, ok := spotifyFindLink(resp.Request.URL.String()); ok {
			return ref, nil
		}
	}
	return spotifyRef{}, errors.New("That link did not lead to a Spotify track, album, playlist or artist")
}

// ── Embed pages ───────────────────────────────────────────────────────────

type spotifyTrack struct {
	ID         string
	URI        string
	Title      string
	Subtitle   string
	DurationMs int
	PreviewURL string
	Playable   bool
}

type spotifyCollection struct {
	Kind     string
	ID       string
	Title    string
	Subtitle string
	URL      string
	Tracks   []spotifyTrack
}

type spotifyEmbedPreview struct {
	URL string `json:"url"`
}

type spotifyEmbedArtist struct {
	Name string `json:"name"`
}

type spotifyEmbedTrack struct {
	URI          string               `json:"uri"`
	Title        string               `json:"title"`
	Subtitle     string               `json:"subtitle"`
	Duration     int                  `json:"duration"`
	IsPlayable   bool                 `json:"isPlayable"`
	AudioPreview *spotifyEmbedPreview `json:"audioPreview"`
}

type spotifyEmbedEntity struct {
	Type         string               `json:"type"`
	ID           string               `json:"id"`
	URI          string               `json:"uri"`
	Name         string               `json:"name"`
	Title        string               `json:"title"`
	Subtitle     string               `json:"subtitle"`
	Duration     int                  `json:"duration"`
	IsPlayable   bool                 `json:"isPlayable"`
	AudioPreview *spotifyEmbedPreview `json:"audioPreview"`
	Artists      []spotifyEmbedArtist `json:"artists"`
	TrackList    []spotifyEmbedTrack  `json:"trackList"`
}

var spotifyNextDataRE = regexp.MustCompile(`(?s)<script[^>]*\bid=["']__NEXT_DATA__["'][^>]*>(.*?)</script>`)

func spotifyCleanText(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	return strings.Join(strings.Fields(s), " ")
}

func spotifyArtistNames(artists []spotifyEmbedArtist) string {
	names := make([]string, 0, len(artists))
	for _, a := range artists {
		if name := spotifyCleanText(a.Name); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

func spotifyTrackFromEmbed(t spotifyEmbedTrack) spotifyTrack {
	preview := ""
	if t.AudioPreview != nil {
		preview = strings.TrimSpace(t.AudioPreview.URL)
	}
	id := ""
	parts := strings.Split(strings.TrimSpace(t.URI), ":")
	if len(parts) >= 3 && parts[0] == "spotify" && parts[1] == "track" {
		id = parts[2]
	}
	title := spotifyCleanText(t.Title)
	if title == "" {
		title = "Untitled track"
	}
	return spotifyTrack{
		ID:         id,
		URI:        strings.TrimSpace(t.URI),
		Title:      title,
		Subtitle:   spotifyCleanText(t.Subtitle),
		DurationMs: t.Duration,
		PreviewURL: preview,
		Playable:   t.IsPlayable,
	}
}

func spotifyParseEmbed(data []byte, fallback spotifyRef) (spotifyCollection, error) {
	m := spotifyNextDataRE.FindSubmatch(data)
	if len(m) < 2 {
		return spotifyCollection{}, errors.New("Spotify sent a page without its player data")
	}
	var doc struct {
		Props struct {
			PageProps struct {
				State struct {
					Data struct {
						Entity spotifyEmbedEntity `json:"entity"`
					} `json:"data"`
				} `json:"state"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal(m[1], &doc); err != nil {
		return spotifyCollection{}, errors.New("Spotify's player data could not be read")
	}
	e := doc.Props.PageProps.State.Data.Entity
	kind := strings.ToLower(strings.TrimSpace(e.Type))
	if kind == "" {
		kind = strings.ToLower(fallback.Kind)
	}
	id := strings.TrimSpace(e.ID)
	if id == "" {
		id = fallback.ID
	}
	title := spotifyCleanText(e.Title)
	if title == "" {
		title = spotifyCleanText(e.Name)
	}
	if title == "" {
		title = spotifyKindLabel(kind)
	}
	subtitle := spotifyCleanText(e.Subtitle)
	if kind == "track" && len(e.Artists) > 0 {
		subtitle = spotifyArtistNames(e.Artists)
	}
	if subtitle == "" && kind == "track" {
		subtitle = "Track"
	}

	tracks := make([]spotifyTrack, 0, len(e.TrackList))
	if len(e.TrackList) > 0 {
		for _, t := range e.TrackList {
			tracks = append(tracks, spotifyTrackFromEmbed(t))
		}
	} else if kind == "track" || e.AudioPreview != nil {
		preview := ""
		if e.AudioPreview != nil {
			preview = strings.TrimSpace(e.AudioPreview.URL)
		}
		trackID := id
		if trackID == "" {
			parts := strings.Split(strings.TrimSpace(e.URI), ":")
			if len(parts) >= 3 && parts[1] == "track" {
				trackID = parts[2]
			}
		}
		tracks = append(tracks, spotifyTrack{
			ID:         trackID,
			URI:        strings.TrimSpace(e.URI),
			Title:      title,
			Subtitle:   subtitle,
			DurationMs: e.Duration,
			PreviewURL: preview,
			Playable:   e.IsPlayable,
		})
	}
	if len(tracks) == 0 && title == spotifyKindLabel(kind) {
		return spotifyCollection{}, errors.New("Spotify did not list anything for that link")
	}
	url := ""
	if kind != "" && id != "" {
		url = spotifyItemURL(kind, id)
	}
	return spotifyCollection{
		Kind:     kind,
		ID:       id,
		Title:    title,
		Subtitle: subtitle,
		URL:      url,
		Tracks:   tracks,
	}, nil
}

func spotifyFetchEmbed(ctx context.Context, kind, id string) (spotifyCollection, error) {
	ref := spotifyRef{Kind: strings.ToLower(strings.TrimSpace(kind)), ID: strings.TrimSpace(id)}
	if !ref.valid() {
		return spotifyCollection{}, errors.New("That is not a Spotify track, album, playlist or artist link")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spotifyEmbedURL(ref.Kind, ref.ID), nil)
	if err != nil {
		return spotifyCollection{}, err
	}
	req.Header.Set("User-Agent", spotifyUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := spotifyHTTP().Do(req)
	if err != nil {
		return spotifyCollection{}, spotifyNetError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return spotifyCollection{}, errors.New("Spotify could not find that link")
	}
	if resp.StatusCode != http.StatusOK {
		return spotifyCollection{}, fmt.Errorf("Spotify returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, spotifyEmbedLimit+1))
	if err != nil {
		return spotifyCollection{}, spotifyNetError(err)
	}
	if len(body) > spotifyEmbedLimit {
		return spotifyCollection{}, errors.New("That Spotify page is too large to read")
	}
	return spotifyParseEmbed(body, ref)
}

// ── Web API search (optional) ─────────────────────────────────────────────

type spotifySearchResult struct {
	Kind       string
	ID         string
	Title      string
	Subtitle   string
	DurationMs int
	PreviewURL string
}

var spotifyTokenCache struct {
	mu           sync.Mutex
	clientID     string
	clientSecret string
	token        string
	expires      time.Time
}

func spotifyTokenReset() {
	spotifyTokenCache.mu.Lock()
	spotifyTokenCache.token = ""
	spotifyTokenCache.expires = time.Time{}
	spotifyTokenCache.mu.Unlock()
}

func spotifyTokenError(status int, body []byte) error {
	var e struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &e)
	if e.Error == "invalid_client" || status == http.StatusUnauthorized || status == http.StatusBadRequest {
		return errors.New("Spotify did not accept the Client ID or Client secret — check them in Spotify for Developers")
	}
	if d := firstLine(e.ErrorDescription); d != "" {
		return fmt.Errorf("Spotify sign-in failed: %s", d)
	}
	if e.Error != "" {
		return fmt.Errorf("Spotify sign-in failed: %s", firstLine(e.Error))
	}
	return fmt.Errorf("Spotify sign-in failed (HTTP %d)", status)
}

func spotifyAccessToken(ctx context.Context, clientID, clientSecret string) (string, error) {
	spotifyTokenCache.mu.Lock()
	defer spotifyTokenCache.mu.Unlock()
	if spotifyTokenCache.token != "" &&
		spotifyTokenCache.clientID == clientID &&
		spotifyTokenCache.clientSecret == clientSecret &&
		time.Now().Before(spotifyTokenCache.expires.Add(-30*time.Second)) {
		return spotifyTokenCache.token, nil
	}
	form := url.Values{"grant_type": {"client_credentials"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, spotifyTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", spotifyUserAgent)
	req.SetBasicAuth(clientID, clientSecret)
	resp, err := spotifyHTTP().Do(req)
	if err != nil {
		return "", spotifyNetError(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", spotifyNetError(err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", spotifyTokenError(resp.StatusCode, body)
	}
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tr); err != nil || strings.TrimSpace(tr.AccessToken) == "" {
		return "", errors.New("Spotify sign-in returned no access token")
	}
	if tr.ExpiresIn <= 0 {
		tr.ExpiresIn = 3600
	}
	spotifyTokenCache.clientID = clientID
	spotifyTokenCache.clientSecret = clientSecret
	spotifyTokenCache.token = tr.AccessToken
	spotifyTokenCache.expires = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	return tr.AccessToken, nil
}

func spotifyAPIError(status int, body []byte) error {
	var e struct {
		Error struct {
			Status  int    `json:"status"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	msg := firstLine(e.Error.Message)
	switch status {
	case http.StatusUnauthorized:
		spotifyTokenReset()
		return errors.New("Spotify search sign-in expired — press Y to try again")
	case http.StatusForbidden:
		if strings.Contains(strings.ToLower(msg), "url blocked") {
			return errors.New("Spotify blocked the API request from this network")
		}
		return errors.New("Spotify refused the search — check the API app's settings")
	case http.StatusTooManyRequests:
		return errors.New("Spotify is rate limiting — wait a moment and try again")
	}
	if msg != "" {
		return fmt.Errorf("Spotify search failed: %s", msg)
	}
	return fmt.Errorf("Spotify search failed (HTTP %d)", status)
}

func spotifyJoinArtistAPI(artists []struct {
	Name string `json:"name"`
}) string {
	names := make([]string, 0, len(artists))
	for _, a := range artists {
		if name := spotifyCleanText(a.Name); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

func spotifySearch(ctx context.Context, clientID, clientSecret, query string) ([]spotifySearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("Type a song, album, artist or playlist to search for")
	}
	token, err := spotifyAccessToken(ctx, clientID, clientSecret)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("q", query)
	params.Set("type", "track,album,playlist,artist")
	params.Set("limit", "6")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spotifySearchURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", spotifyUserAgent)
	resp, err := spotifyHTTP().Do(req)
	if err != nil {
		return nil, spotifyNetError(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, spotifyAPILimit))
	if err != nil {
		return nil, spotifyNetError(err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, spotifyAPIError(resp.StatusCode, body)
	}
	var doc struct {
		Tracks struct {
			Items []struct {
				ID         string `json:"id"`
				Name       string `json:"name"`
				PreviewURL string `json:"preview_url"`
				DurationMs int    `json:"duration_ms"`
				Artists    []struct {
					Name string `json:"name"`
				} `json:"artists"`
				Album struct {
					Name string `json:"name"`
				} `json:"album"`
			} `json:"items"`
		} `json:"tracks"`
		Albums struct {
			Items []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
			} `json:"items"`
		} `json:"albums"`
		Playlists struct {
			Items []struct {
				ID    string `json:"id"`
				Name  string `json:"name"`
				Owner struct {
					DisplayName string `json:"display_name"`
				} `json:"owner"`
			} `json:"items"`
		} `json:"playlists"`
		Artists struct {
			Items []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"items"`
		} `json:"artists"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, errors.New("Spotify's search answer could not be read")
	}
	results := make([]spotifySearchResult, 0, 24)
	for _, t := range doc.Tracks.Items {
		if strings.TrimSpace(t.ID) == "" {
			continue
		}
		title := spotifyCleanText(t.Name)
		if title == "" {
			title = "Untitled track"
		}
		subtitle := spotifyJoinArtistAPI(t.Artists)
		if subtitle == "" {
			subtitle = spotifyCleanText(t.Album.Name)
		}
		if subtitle == "" {
			subtitle = "Track"
		}
		results = append(results, spotifySearchResult{
			Kind: "track", ID: strings.TrimSpace(t.ID), Title: title, Subtitle: subtitle,
			DurationMs: t.DurationMs, PreviewURL: strings.TrimSpace(t.PreviewURL),
		})
	}
	for _, a := range doc.Albums.Items {
		if strings.TrimSpace(a.ID) == "" {
			continue
		}
		title := spotifyCleanText(a.Name)
		if title == "" {
			title = "Untitled album"
		}
		subtitle := spotifyJoinArtistAPI(a.Artists)
		if subtitle == "" {
			subtitle = "Album"
		}
		results = append(results, spotifySearchResult{Kind: "album", ID: strings.TrimSpace(a.ID), Title: title, Subtitle: subtitle})
	}
	for _, p := range doc.Playlists.Items {
		if strings.TrimSpace(p.ID) == "" {
			continue
		}
		title := spotifyCleanText(p.Name)
		if title == "" {
			title = "Untitled playlist"
		}
		subtitle := "Playlist"
		if owner := spotifyCleanText(p.Owner.DisplayName); owner != "" {
			subtitle = "Playlist · " + owner
		}
		results = append(results, spotifySearchResult{Kind: "playlist", ID: strings.TrimSpace(p.ID), Title: title, Subtitle: subtitle})
	}
	for _, a := range doc.Artists.Items {
		if strings.TrimSpace(a.ID) == "" {
			continue
		}
		title := spotifyCleanText(a.Name)
		if title == "" {
			continue
		}
		results = append(results, spotifySearchResult{Kind: "artist", ID: strings.TrimSpace(a.ID), Title: title, Subtitle: "Artist"})
	}
	return results, nil
}
