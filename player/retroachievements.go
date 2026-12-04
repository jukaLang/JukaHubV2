package main

// retroachievements.go — RetroAchievements on the handheld.
//
// The TrimUI usually already has an RA account configured: Cheevos keeps its
// Web API key in Saves/cheevos/apikey.txt, Spruce stores the username, and
// RetroArch's cheevos_username lives in the platform config. This module reads
// those files without changing them, then shows recent unlocks and completion
// progress in a controller-friendly overlay. The last successful sync is cached
// so the screen still works when Wi-Fi drops or the device boots offline.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	retroAchievementsEntryName = "RetroAchievements"

	raAPIBaseDefault = "https://retroachievements.org/API"

	raRecentWindowMinutes = 60 * 24 * 30 // 30 days of unlocks
	raMaxRecent           = 30
	raMaxProgress         = 30
	raCacheVersion        = 1
	raCacheTTL            = 10 * time.Minute
	raFetchTimeout        = 25 * time.Second
	raMaxResponseBytes    = 8 << 20
)

// raAPIBase is a variable so tests can point the client at an httptest server.
var raAPIBase = raAPIBaseDefault

// raHTTPClient is replaceable in tests.
var raHTTPClient = &http.Client{Timeout: raFetchTimeout}

// ── Credentials and settings ─────────────────────────────────────────────

type raSettings struct {
	Username string `json:"username"`
	APIKey   string `json:"apiKey,omitempty"`
}

type raCredentials struct {
	Username       string
	APIKey         string
	UsernameSource string
	KeySource      string
}

func (c raCredentials) complete() bool {
	return strings.TrimSpace(c.Username) != "" && strings.TrimSpace(c.APIKey) != ""
}

var (
	raSettingsPathOverride string
	raCachePathOverride    string

	// TrimUI/Spruce locations. These are read-only: JukaHub never edits the
	// Cheevos, Spruce or RetroArch files.
	raCheevosKeyPaths = []string{
		"/mnt/SDCARD/Saves/cheevos/apikey.txt",
		"/mnt/sdcard/Saves/cheevos/apikey.txt",
	}
	raSpruceConfigPaths = []string{
		"/mnt/SDCARD/Saves/spruce/spruce-config.json",
		"/mnt/sdcard/Saves/spruce/spruce-config.json",
	}
	raCheevosSettingsPaths = []string{
		"/mnt/SDCARD/Saves/cheevos/settings.json",
		"/mnt/sdcard/Saves/cheevos/settings.json",
	}
	// The config beside ra64.trimui comes first: the stock firmware and
	// CrossMix keep RetroArch's own config there (the launchers start it from
	// that folder with HOME set to it), and CrossMix's "Reset RetroArch
	// Configuration" restores that file. A .retroarch/retroarch.cfg found
	// first used to win even where RetroArch never reads it, so the low-battery
	// guard and the save manager read the wrong file.
	raRetroArchConfigPaths = []string{
		"/mnt/SDCARD/RetroArch/retroarch.cfg",
		"/mnt/SDCARD/RetroArch/.retroarch/retroarch.cfg",
		"/mnt/sdcard/RetroArch/retroarch.cfg",
		"/mnt/sdcard/RetroArch/.retroarch/retroarch.cfg",
	}
	raRetroArchConfigGlobs = []string{
		"/mnt/SDCARD/Saves/ra-configs/retroarch-*.cfg",
		"/mnt/sdcard/Saves/ra-configs/retroarch-*.cfg",
	}
)

var raSettingsState struct {
	mu     sync.Mutex
	loaded bool
	data   raSettings
}

var raCredentialState struct {
	mu     sync.Mutex
	loaded bool
	creds  raCredentials
}

func raSettingsPath() string {
	if raSettingsPathOverride != "" {
		return raSettingsPathOverride
	}
	if dir, err := P().DataDir(); err == nil && dir != "" {
		return filepath.Join(dir, "retroachievements.json")
	}
	return "retroachievements.json"
}

func raCachePath() string {
	if raCachePathOverride != "" {
		return raCachePathOverride
	}
	if dir, err := P().DataDir(); err == nil && dir != "" {
		return filepath.Join(dir, "retroachievements-cache.json")
	}
	return "retroachievements-cache.json"
}

func raLoadSettings() raSettings {
	raSettingsState.mu.Lock()
	defer raSettingsState.mu.Unlock()
	if raSettingsState.loaded {
		return raSettingsState.data
	}
	raSettingsState.loaded = true
	path := raSettingsPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			logRA("cannot read settings: %v", err)
		}
		return raSettings{}
	}
	var stored raSettings
	if err := json.Unmarshal(data, &stored); err != nil {
		// Never include the file content in the log: it holds the API key.
		logRA("settings file is not valid JSON")
		return raSettings{}
	}
	s := raSettings{Username: strings.TrimSpace(stored.Username)}
	storedKey := strings.TrimSpace(stored.APIKey)
	needsSeal := false
	switch {
	case storedKey == "":
	case isEncryptedSecret(storedKey):
		plain, err := DecryptAPIToken(storedKey, "retroachievements.apiKey")
		if err != nil {
			// A key from another device is not a corrupted file. Clear it and
			// let the RA settings screen ask for the key again.
			secretStoreNotice("retroachievements API key")
			needsSeal = true
		} else {
			s.APIKey = plain
		}
	default:
		// Older builds wrote the key in plaintext. Keep it usable now and
		// seal it on disk immediately below.
		s.APIKey = storedKey
		needsSeal = true
	}
	raSettingsState.data = s
	if needsSeal {
		if err := raWriteSettingsFile(s); err != nil {
			logRA("cannot seal settings: %v", err)
		}
	}
	return s
}

// raWriteSettingsFile writes the on-disk form: the API key is always an ENC:
// value when one is present. The in-memory raSettings stays plaintext so the
// request builder and the settings panel do not decrypt on every use.
func raWriteSettingsFile(next raSettings) error {
	next.Username = strings.TrimSpace(next.Username)
	next.APIKey = strings.TrimSpace(next.APIKey)
	if next.APIKey != "" && !isEncryptedSecret(next.APIKey) {
		sealed, err := EncryptAPIToken(next.APIKey, "retroachievements.apiKey")
		if err != nil {
			return err
		}
		next.APIKey = sealed
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return raWriteFileAtomic(raSettingsPath(), data, 0o600)
}

func raSaveSettings(next raSettings) error {
	next.Username = strings.TrimSpace(next.Username)
	next.APIKey = strings.TrimSpace(next.APIKey)
	if err := raWriteSettingsFile(next); err != nil {
		return err
	}
	raSettingsState.mu.Lock()
	raSettingsState.loaded = true
	raSettingsState.data = next
	raSettingsState.mu.Unlock()
	raInvalidateCredentialCache()
	return nil
}

func raInvalidateCredentialCache() {
	raCredentialState.mu.Lock()
	raCredentialState.loaded = false
	raCredentialState.creds = raCredentials{}
	raCredentialState.mu.Unlock()
}

// raEffectiveCredentials combines JukaHub's saved settings with the account
// already configured for Cheevos/RetroArch. A saved value always wins.
func raEffectiveCredentials() raCredentials {
	settings := raLoadSettings()
	raCredentialState.mu.Lock()
	defer raCredentialState.mu.Unlock()
	if raCredentialState.loaded {
		c := raCredentialState.creds
		if settings.Username != "" {
			c.Username = settings.Username
			c.UsernameSource = "JukaHub"
		}
		if settings.APIKey != "" {
			c.APIKey = settings.APIKey
			c.KeySource = "JukaHub"
		}
		return c
	}

	creds := raCredentials{}
	if settings.Username != "" {
		creds.Username = settings.Username
		creds.UsernameSource = "JukaHub"
	} else {
		creds.Username, creds.UsernameSource = raDetectUsername()
	}
	if settings.APIKey != "" {
		creds.APIKey = settings.APIKey
		creds.KeySource = "JukaHub"
	} else {
		creds.KeySource, creds.APIKey = raDetectAPIKey()
	}
	raCredentialState.creds = creds
	raCredentialState.loaded = true
	return creds
}

func raSettingsReady() bool { return raEffectiveCredentials().complete() }

func raNormalizeAPIKey(raw string) (string, error) {
	key := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	key = strings.Trim(key, "\"'")
	key = strings.TrimSpace(key)
	if len(key) != 32 {
		return "", fmt.Errorf("API key must be 32 letters or digits")
	}
	for _, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		return "", fmt.Errorf("API key must be 32 letters or digits")
	}
	return key, nil
}

func raNormalizeUsername(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("username cannot be empty")
	}
	if len(name) > 64 {
		return "", fmt.Errorf("username is too long")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("username contains invalid characters")
		}
	}
	return name, nil
}

func raDetectUsername() (string, string) {
	for _, path := range raSpruceConfigPaths {
		if name := raUsernameFromSpruce(path); name != "" {
			return name, "Spruce settings"
		}
	}
	for _, prefix := range raRetroArchConfigGlobs {
		matches, _ := filepath.Glob(prefix)
		sort.Strings(matches)
		for _, path := range matches {
			if name := raUsernameFromConfig(path); name != "" {
				return name, "RetroArch config"
			}
		}
	}
	for _, path := range raRetroArchConfigPaths {
		if name := raUsernameFromConfig(path); name != "" {
			return name, "RetroArch config"
		}
	}
	for _, path := range raCheevosSettingsPaths {
		if name := raUsernameFromCheevosSettings(path); name != "" {
			return name, "Cheevos app"
		}
	}
	return "", ""
}

func raDetectAPIKey() (string, string) {
	for _, path := range raCheevosKeyPaths {
		if key := raValidKeyFromFile(path); key != "" {
			return "Cheevos app", key
		}
	}
	for _, path := range raSpruceConfigPaths {
		if key := raWebAPIKeyFromSpruce(path); key != "" {
			return "Spruce settings", key
		}
	}
	return "", ""
}

func raUsernameFromConfig(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(raConfigValue(string(data), "cheevos_username"))
}

func raConfigValue(content, key string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || !strings.EqualFold(strings.TrimSpace(parts[0]), key) {
			continue
		}
		return strings.Trim(strings.TrimSpace(parts[1]), "\"'")
	}
	return ""
}

func raUsernameFromSpruce(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		MenuOptions map[string]json.RawMessage `json:"menuOptions"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return ""
	}
	for name, raw := range doc.MenuOptions {
		if !strings.Contains(strings.ToLower(name), "retroachievements") {
			continue
		}
		var opt struct {
			Username struct {
				Selected string `json:"selected"`
			} `json:"username"`
		}
		if json.Unmarshal(raw, &opt) == nil {
			if name := strings.TrimSpace(opt.Username.Selected); name != "" {
				return name
			}
		}
	}
	return ""
}

func raUsernameFromCheevosSettings(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc map[string]interface{}
	if json.Unmarshal(data, &doc) != nil {
		return ""
	}
	if name, ok := doc["username"].(string); ok {
		return strings.TrimSpace(name)
	}
	return ""
}

func raWebAPIKeyFromSpruce(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc interface{}
	if json.Unmarshal(data, &doc) != nil {
		return ""
	}
	if raw := raFindJSONString(doc, "webApiKey", 0); raw != "" {
		if key, err := raNormalizeAPIKey(raw); err == nil {
			return key
		}
	}
	return ""
}

// raFindJSONString finds an exact key in decoded JSON. It is only used for
// Spruce's webApiKey, never to hunt for arbitrary password fields.
func raFindJSONString(v interface{}, key string, depth int) string {
	if depth > 12 {
		return ""
	}
	switch node := v.(type) {
	case map[string]interface{}:
		if raw, ok := node[key].(string); ok {
			return strings.TrimSpace(raw)
		}
		for _, child := range node {
			if found := raFindJSONString(child, key, depth+1); found != "" {
				return found
			}
		}
	case []interface{}:
		for _, child := range node {
			if found := raFindJSONString(child, key, depth+1); found != "" {
				return found
			}
		}
	}
	return ""
}

func raValidKeyFromFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(raDecodeTextFile(data), "\n") {
		candidate := strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		candidate = strings.Trim(candidate, "\"'")
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if key, err := raNormalizeAPIKey(candidate); err == nil {
			return key
		}
	}
	return ""
}

// raDecodeTextFile accepts the UTF-8 and UTF-16 files Windows Notepad writes,
// because the Cheevos key file is commonly edited on a PC.
func raDecodeTextFile(data []byte) string {
	if len(data) >= 2 {
		switch {
		case data[0] == 0xff && data[1] == 0xfe:
			return string(utf16.Decode(raUTF16Words(data[2:], binary.LittleEndian)))
		case data[0] == 0xfe && data[1] == 0xff:
			return string(utf16.Decode(raUTF16Words(data[2:], binary.BigEndian)))
		}
	}
	return strings.TrimPrefix(string(data), "\ufeff")
}

func raUTF16Words(data []byte, order binary.ByteOrder) []uint16 {
	words := make([]uint16, 0, len(data)/2)
	for len(data) >= 2 {
		words = append(words, order.Uint16(data[:2]))
		data = data[2:]
	}
	return words
}

// ── Cache ────────────────────────────────────────────────────────────────

type raProfile struct {
	User            string `json:"user"`
	UserPic         string `json:"userPic"`
	MemberSince     string `json:"memberSince"`
	RichPresence    string `json:"richPresenceMsg"`
	TotalPoints     int    `json:"totalPoints"`
	TotalTruePoints int    `json:"totalTruePoints"`
	Motto           string `json:"motto"`
}

type raAchievement struct {
	Date          string `json:"Date"`
	HardcoreMode  int    `json:"HardcoreMode"`
	AchievementID int    `json:"AchievementID"`
	Title         string `json:"Title"`
	Description   string `json:"Description"`
	BadgeName     string `json:"BadgeName"`
	Points        int    `json:"Points"`
	TrueRatio     int    `json:"TrueRatio"`
	GameTitle     string `json:"GameTitle"`
	GameID        int    `json:"GameID"`
	ConsoleName   string `json:"ConsoleName"`
}

type raGameProgress struct {
	GameID                int    `json:"gameId"`
	Title                 string `json:"title"`
	ImageIcon             string `json:"imageIcon"`
	ConsoleName           string `json:"consoleName"`
	MaxPossible           int    `json:"maxPossible"`
	NumAwarded            int    `json:"numAwarded"`
	NumAwardedHardcore    int    `json:"numAwardedHardcore"`
	MostRecentAwardedDate string `json:"mostRecentAwardedDate"`
	HighestAwardKind      string `json:"highestAwardKind"`
	HighestAwardDate      string `json:"highestAwardDate"`
}

type raCompletionResponse struct {
	Count   int              `json:"Count"`
	Total   int              `json:"Total"`
	Results []raGameProgress `json:"Results"`
}

type raCache struct {
	Version   int              `json:"version"`
	Username  string           `json:"username"`
	UpdatedAt int64            `json:"updatedAt"`
	Profile   raProfile        `json:"profile"`
	Recent    []raAchievement  `json:"recent"`
	Progress  []raGameProgress `json:"progress"`
}

type raStateData struct {
	mu      sync.Mutex
	loaded  bool
	cache   raCache
	loading bool
	err     string
	reqID   int
}

var raState raStateData

func raEnsureCacheLoaded() {
	raState.mu.Lock()
	if raState.loaded {
		raState.mu.Unlock()
		return
	}
	raState.mu.Unlock()

	cache, err := raReadCacheFile()
	raState.mu.Lock()
	defer raState.mu.Unlock()
	if raState.loaded {
		return
	}
	if err == nil && cache.Version == raCacheVersion {
		raState.cache = cache
	}
	raState.loaded = true
}

func raReadCacheFile() (raCache, error) {
	data, err := os.ReadFile(raCachePath())
	if err != nil {
		return raCache{}, err
	}
	var cache raCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return raCache{}, err
	}
	return cache, nil
}

func raSaveCache(cache raCache) error {
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return raWriteFileAtomic(raCachePath(), data, 0o600)
}

func raWriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	// FAT32 (the SD card) and Windows do not implement Unix modes. The
	// requested mode is best-effort; failing the write over it would make the
	// whole feature unusable on the handheld.
	_ = os.Chmod(tmp, perm)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ── API ──────────────────────────────────────────────────────────────────

var (
	errRAAuth    = errors.New("retroachievements rejected the API key")
	errRANetwork = errors.New("retroachievements network error")
)

type raAPIError struct {
	Status  int
	Message string
}

func (e *raAPIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("retroachievements HTTP %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("retroachievements HTTP %d", e.Status)
}

func raFetchAll(ctx context.Context, creds raCredentials, client *http.Client) (raCache, error) {
	if client == nil {
		client = raHTTPClient
	}
	creds.Username = strings.TrimSpace(creds.Username)
	creds.APIKey = strings.TrimSpace(creds.APIKey)
	if !creds.complete() {
		return raCache{}, errRAAuth
	}

	var profile raProfile
	if err := raAPIGet(ctx, client, "API_GetUserProfile.php", creds, nil, &profile); err != nil {
		return raCache{}, err
	}
	if strings.TrimSpace(profile.User) == "" {
		return raCache{}, &raAPIError{Status: http.StatusOK, Message: "empty profile"}
	}

	var recent []raAchievement
	q := url.Values{}
	q.Set("m", strconv.Itoa(raRecentWindowMinutes))
	if err := raAPIGet(ctx, client, "API_GetUserRecentAchievements.php", creds, q, &recent); err != nil {
		return raCache{}, err
	}

	var completion raCompletionResponse
	q = url.Values{}
	q.Set("c", "500")
	q.Set("o", "0")
	if err := raAPIGet(ctx, client, "API_GetUserCompletionProgress.php", creds, q, &completion); err != nil {
		return raCache{}, err
	}

	now := time.Now()
	cache := raCache{
		Version:   raCacheVersion,
		Username:  profile.User,
		UpdatedAt: now.Unix(),
		Profile:   profile,
	}
	for _, a := range recent {
		if a.AchievementID == 101000001 || strings.TrimSpace(a.Title) == "" {
			continue
		}
		cache.Recent = append(cache.Recent, a)
	}
	sort.SliceStable(cache.Recent, func(i, j int) bool {
		return raTimeValue(cache.Recent[i].Date).After(raTimeValue(cache.Recent[j].Date))
	})
	if len(cache.Recent) > raMaxRecent {
		cache.Recent = cache.Recent[:raMaxRecent]
	}

	for _, g := range completion.Results {
		if g.MaxPossible <= 0 {
			continue
		}
		cache.Progress = append(cache.Progress, g)
	}
	sort.SliceStable(cache.Progress, func(i, j int) bool {
		return raTimeValue(cache.Progress[i].MostRecentAwardedDate).After(raTimeValue(cache.Progress[j].MostRecentAwardedDate))
	})
	if len(cache.Progress) > raMaxProgress {
		cache.Progress = cache.Progress[:raMaxProgress]
	}
	return cache, nil
}

func raAPIGet(ctx context.Context, client *http.Client, endpoint string, creds raCredentials, extra url.Values, out interface{}) error {
	q := url.Values{}
	for key, values := range extra {
		for _, value := range values {
			q.Add(key, value)
		}
	}
	q.Set("u", creds.Username)
	q.Set("y", creds.APIKey)
	requestURL := strings.TrimRight(raAPIBase, "/") + "/" + endpoint + "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		// Never surface the request URL: it contains the Web API key.
		return errRANetwork
	}
	req.Header.Set("User-Agent", "JukaHub/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w", errRANetwork)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, raMaxResponseBytes+1))
	if err != nil {
		return errRANetwork
	}
	if len(body) > raMaxResponseBytes {
		return &raAPIError{Status: resp.StatusCode, Message: "response too large"}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errRAAuth
	}
	if resp.StatusCode != http.StatusOK {
		return &raAPIError{Status: resp.StatusCode, Message: raBodyErrorMessage(body)}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return &raAPIError{Status: resp.StatusCode, Message: "unexpected response"}
	}
	return nil
}

func raBodyErrorMessage(body []byte) string {
	var payload struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &payload) == nil {
		msg := strings.TrimSpace(payload.Error)
		if msg == "" {
			msg = strings.TrimSpace(payload.Message)
		}
		if msg != "" {
			if len(msg) > 120 {
				msg = msg[:120]
			}
			return msg
		}
	}
	return "request failed"
}

func raFriendlyError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errRAAuth):
		return "RetroAchievements rejected this key — check Settings"
	case errors.Is(err, errRANetwork):
		return "Offline — showing saved achievements"
	}
	var apiErr *raAPIError
	if errors.As(err, &apiErr) {
		switch apiErr.Status {
		case http.StatusTooManyRequests:
			return "Rate limited by RetroAchievements — try again shortly"
		case http.StatusOK:
			return "RetroAchievements returned an unexpected response"
		default:
			if apiErr.Status >= 500 {
				return "RetroAchievements is unavailable — showing saved data"
			}
			return "Could not sync — showing saved achievements"
		}
	}
	return "Could not sync — showing saved achievements"
}

func raMaybeRefresh(force bool) {
	creds := raEffectiveCredentials()
	if !creds.complete() {
		return
	}
	raEnsureCacheLoaded()

	raState.mu.Lock()
	fresh := raState.cache.UpdatedAt > 0 &&
		strings.EqualFold(raState.cache.Username, creds.Username) &&
		time.Since(time.Unix(raState.cache.UpdatedAt, 0)) < raCacheTTL
	if raState.loading || (!force && fresh) {
		raState.mu.Unlock()
		return
	}
	raState.reqID++
	id := raState.reqID
	raState.loading = true
	raState.err = ""
	raState.mu.Unlock()

	go raRunFetch(id, creds)
}

func raRunFetch(id int, creds raCredentials) {
	ctx, cancel := context.WithTimeout(context.Background(), raFetchTimeout)
	defer cancel()
	cache, err := raFetchAll(ctx, creds, raHTTPClient)

	current := raEffectiveCredentials()
	if current.Username != creds.Username || current.APIKey != creds.APIKey {
		return
	}

	raState.mu.Lock()
	if raState.reqID != id {
		raState.mu.Unlock()
		return
	}
	raState.loading = false
	var previous raCache
	if err == nil {
		previous = raState.cache
		raState.cache = cache
		raState.loaded = true
		raState.err = ""
	} else {
		raState.err = raFriendlyError(err)
		logRA("sync failed: %s", raState.err)
	}
	raState.mu.Unlock()

	if err == nil {
		// Unlocks this sync brought celebrate like JukaHub's own trophies
		// (trophy_celebrate.go); the overlay waits until JukaHub is on screen.
		for _, a := range trophyRANewUnlocks(previous, cache) {
			trophyCelebrateRA(a.Title, a.GameTitle, a.Points)
		}
		if saveErr := raSaveCache(cache); saveErr != nil {
			logRA("cannot write cache: %v", saveErr)
		}
	}
}

func logRA(format string, args ...interface{}) {
	// Keep RA messages in one place so a rejected key never ends up in a
	// generic config line (the key itself is never passed here). Every caller
	// reports a failure, so these are warnings.
	logWarn("retroachievements", format, args...)
}

// ── Panel state ──────────────────────────────────────────────────────────

const (
	raEditNone = iota
	raEditUsername
	raEditAPIKey
)

type raPanelState struct {
	open     bool
	settings bool
	cursor   int
	scroll   int
	rows     int
	// The panel shows two lists side by side. column is the one the D-pad,
	// the wheel and the page keys move; the two scroll apart, so each keeps
	// its own cursor and scroll.
	column         int
	progressCursor int
	progressScroll int
	progressRows   int
	edit           int
	input          string
	returnEmu      bool // opened from the Emulators panel; B returns there
}

var raPanel raPanelState

type raRowHit struct {
	kind  string
	index int
	rect  sdl.Rect
}

var (
	raPanelRect    sdl.Rect
	raCloseRect    sdl.Rect
	raRefreshRect  sdl.Rect
	raSettingsRect sdl.Rect
	raRowHits      []raRowHit
)

const (
	raHitRecent   = "recent"
	raHitProgress = "progress"
	raHitUsername = "username"
	raHitAPIKey   = "apiKey"
	raHitPhone    = "phone"
)

// raSettingsRowPhone is the settings row that shows the code for the Phone
// Companion's RetroAchievements card (companion_accounts.go), after USERNAME
// (0) and WEB API KEY (1).
const raSettingsRowPhone = 2

func retroAchievementsSupported() bool {
	if IsTrimuiDevice() || P().IsHandheld() {
		return true
	}
	return raSettingsReady()
}

func retroAchievementsEmuEntry() emuEntry {
	creds := raEffectiveCredentials()
	detail := "Set up your account to sync unlocks"
	if creds.complete() {
		detail = creds.Username + " — recent unlocks and game progress"
	}
	return emuEntry{
		Name:   retroAchievementsEntryName,
		Detail: detail,
		Status: emuAvailable,
	}
}

func openRetroAchievementsPanel() {
	raOpenPanel(false)
}

// openRetroAchievementsPanelFromEmu opens RA from the Emulators list and makes
// B return to that list instead of dropping all the way back to the scene.
func openRetroAchievementsPanelFromEmu() {
	raOpenPanel(true)
}

func raOpenPanel(returnEmu bool) {
	qs.open = false
	toolsPanel.open = false
	emuPanel.open = false
	raPanel = raPanelState{open: true, returnEmu: returnEmu}
	raPanelRect = sdl.Rect{}
	raRowHits = nil
	raEnsureCacheLoaded()

	creds := raEffectiveCredentials()
	if !creds.complete() {
		raPanel.settings = true
		if creds.Username != "" {
			raPanel.cursor = 1
		}
	} else {
		raMaybeRefresh(false)
	}
	PlayActivateSound()
}

func closeRetroAchievementsPanel() {
	if !raPanel.open {
		return
	}
	returnEmu := raPanel.returnEmu
	raPanel.open = false
	raPanel.settings = false
	raPanel.edit = raEditNone
	raPanel.returnEmu = false
	if returnEmu {
		// The emulator cursor, scroll and cache were left intact while RA was
		// on top, so this restores the list exactly where the user left it.
		emuPanel.open = true
		raRowHits = nil
	}
	PlayBackSound()
}

func raPanelBack() {
	if raPanel.settings && raSettingsReady() {
		raPanel.settings = false
		raPanel.cursor = 0
		raPanel.scroll = 0
		PlayBackSound()
		return
	}
	closeRetroAchievementsPanel()
}

func raToggleSettings() {
	if raPanel.settings {
		if !raSettingsReady() {
			return
		}
		raPanel.settings = false
		raPanel.cursor = 0
		raPanel.scroll = 0
		PlayBackSound()
		return
	}
	raPanel.settings = true
	raPanel.cursor = 0
	creds := raEffectiveCredentials()
	if creds.Username != "" && creds.APIKey == "" {
		raPanel.cursor = 1
	}
	PlayActivateSound()
}

func raPanelMove(delta int) {
	if raPanel.settings {
		next := raPanel.cursor + delta
		if next < 0 {
			next = raSettingsRowPhone
		}
		if next > raSettingsRowPhone {
			next = 0
		}
		raPanel.cursor = next
		PlayNavSound()
		return
	}
	cursor, _, _, count := raFocusedColumn()
	if count == 0 {
		return
	}
	*cursor += delta
	if *cursor < 0 {
		*cursor = count - 1
	}
	if *cursor >= count {
		*cursor = 0
	}
	raClampFocused()
	PlayNavSound()
}

// raFocusedColumn is the cursor and scroll the D-pad, the wheel and the page
// keys move, with that column's row count and its list's length.
func raFocusedColumn() (cursor, scroll *int, rows, count int) {
	if raPanel.column == 1 {
		return &raPanel.progressCursor, &raPanel.progressScroll, raPanel.progressRows, raProgressCount()
	}
	return &raPanel.cursor, &raPanel.scroll, raPanel.rows, raAchievementCount()
}

// raClampFocused clamps the focused column's scroll so its cursor stays in
// view, at each column's own row pitch.
func raClampFocused() {
	cursor, scroll, rows, count := raFocusedColumn()
	raClampList(cursor, scroll, count, rows)
}

// raClampList keeps one column's cursor inside its list and its scroll with
// the cursor, the last row and the top. Pure, so both lists' scrolling is
// testable without a screen.
func raClampList(cursor, scroll *int, count, rows int) {
	if count <= 0 {
		*cursor = 0
		*scroll = 0
		return
	}
	if *cursor >= count {
		*cursor = count - 1
	}
	if *cursor < 0 {
		*cursor = 0
	}
	if rows <= 0 {
		rows = 6
	}
	if *cursor < *scroll {
		*scroll = *cursor
	}
	if *cursor >= *scroll+rows {
		*scroll = *cursor - rows + 1
	}
	if *scroll > count-rows {
		*scroll = count - rows
	}
	if *scroll < 0 {
		*scroll = 0
	}
}

func raClampScroll(count int) {
	raClampList(&raPanel.cursor, &raPanel.scroll, count, raPanel.rows)
}

func raClampProgressScroll(count int) {
	raClampList(&raPanel.progressCursor, &raPanel.progressScroll, count, raPanel.progressRows)
}

// raPanelColumn picks the list the D-pad moves: the panel's two columns
// scroll apart, so LEFT/RIGHT (and L / R) choose which one is focused.
func raPanelColumn(delta int) {
	if raPanel.settings || delta == 0 || !raPanel.open {
		return
	}
	column := raPanel.column + delta
	if column < 0 || column > 1 || column == raPanel.column {
		return
	}
	raPanel.column = column
	raClampFocused()
	PlayNavSound()
}

// raPageStep is how many rows a page key or a shoulder moves in the focused
// column, and at least one when the panel never rendered.
func raPageStep() int {
	rows := raPanel.rows
	if raPanel.column == 1 {
		rows = raPanel.progressRows
	}
	if rows < 1 {
		return 1
	}
	return rows
}

// raPageScroll is the scroll a page lands on: the cursor at the top of the
// view going down and at the bottom going up, so the rows the page reveals are
// the ones shown. Pure; raClampList then keeps it inside the list.
func raPageScroll(cursor, step, delta int) int {
	if delta < 0 {
		return cursor - step + 1
	}
	return cursor
}

// raPage moves the focused list by a whole screen, stopping at its ends: GAME
// PROGRESS showed five of the thirty fetched sets and nothing but the D-pad
// could move its focus. The view snaps to the page, because keeping the cursor
// merely visible left the rows a page up should reveal above the viewport.
func raPage(delta int) {
	if raPanel.settings || delta == 0 || !raPanel.open {
		return
	}
	cursor, scroll, _, count := raFocusedColumn()
	if count == 0 {
		return
	}
	step := raPageStep()
	next := *cursor + delta*step
	if next < 0 {
		next = 0
	}
	if next >= count {
		next = count - 1
	}
	*cursor = next
	*scroll = raPageScroll(next, step, delta)
	raClampFocused()
	PlayNavSound()
}

// raCursorTo moves the focused list to one row, stopping at its ends.
func raCursorTo(index int) {
	if raPanel.settings || !raPanel.open {
		return
	}
	cursor, _, _, count := raFocusedColumn()
	if count == 0 {
		return
	}
	if index < 0 {
		index = 0
	}
	if index >= count {
		index = count - 1
	}
	if *cursor == index {
		return
	}
	*cursor = index
	raClampFocused()
	PlayNavSound()
}

// handleRetroAchievementsWheel scrolls the focused list under the wheel. The
// panel had no wheel handler at all, so neither list could be moved with a
// mouse or a touchscreen.
func handleRetroAchievementsWheel(y int32) bool {
	if !raPanel.open || raPanel.settings || y == 0 {
		return false
	}
	cursor, _, _, count := raFocusedColumn()
	if count == 0 {
		return false
	}
	*cursor += -int(y) * 3
	if *cursor < 0 {
		*cursor = 0
	}
	if *cursor >= count {
		*cursor = count - 1
	}
	raClampFocused()
	return true
}

func raAchievementCount() int {
	creds := raEffectiveCredentials()
	raState.mu.Lock()
	defer raState.mu.Unlock()
	if !raCacheMatchesCreds(raState.cache, creds) {
		return 0
	}
	return len(raState.cache.Recent)
}

// raProgressCount is the fetched game-progress list's length, 0 for another
// account's cache.
func raProgressCount() int {
	creds := raEffectiveCredentials()
	raState.mu.Lock()
	defer raState.mu.Unlock()
	if !raCacheMatchesCreds(raState.cache, creds) {
		return 0
	}
	return len(raState.cache.Progress)
}

func raCacheMatchesCreds(cache raCache, creds raCredentials) bool {
	return strings.TrimSpace(creds.Username) != "" && strings.EqualFold(cache.Username, creds.Username)
}

// raOnCredentialsChanged drops the in-memory account snapshot. The next open
// re-reads the cache file, and raMaybeRefresh replaces it with the new user.
func raOnCredentialsChanged() {
	raState.mu.Lock()
	raState.loaded = false
	raState.cache = raCache{}
	raState.loading = false
	raState.err = ""
	raState.reqID++
	raState.mu.Unlock()
}

// raSettingsField maps the highlighted settings row to the field it edits: row
// 0 is USERNAME and row 1 the WEB API KEY (see raRenderSettings). The field
// constants start after raEditNone, so handing the zero-based cursor straight
// to raBeginCredentialEdit made A on USERNAME do nothing and A on the key row
// open the username editor.
func raSettingsField(cursor int) int {
	if cursor == 1 {
		return raEditAPIKey
	}
	return raEditUsername
}

// raSettingsActivate is A on a settings row: the two fields open the
// keyboard, the last row shows the code that opens the phone's card.
func raSettingsActivate(cursor int) {
	if cursor == raSettingsRowPhone {
		raFromPhone()
		return
	}
	raBeginCredentialEdit(raSettingsField(cursor))
}

func raBeginCredentialEdit(field int) {
	creds := raEffectiveCredentials()
	switch field {
	case raEditUsername:
		raPanel.input = creds.Username
	case raEditAPIKey:
		// Start empty: the existing key is masked, so seeding it with 32
		// bullets would only force the user to erase them before typing.
		raPanel.input = ""
	default:
		return
	}
	raPanel.edit = field
	vkOpenRetroAchievementsInput()
}

func raSubmitCredential(text string) {
	field := raPanel.edit
	raPanel.edit = raEditNone
	if field == raEditNone {
		return
	}
	settings := raLoadSettings()

	switch field {
	case raEditUsername:
		name, err := raNormalizeUsername(text)
		if err != nil {
			ShowToast(err.Error(), ToastKindWarning)
			return
		}
		settings.Username = name
	case raEditAPIKey:
		if strings.TrimSpace(text) == "" {
			// An empty field means cancel, not "erase my working key".
			return
		}
		key, err := raNormalizeAPIKey(text)
		if err != nil {
			ShowToast(err.Error(), ToastKindWarning)
			return
		}
		settings.APIKey = key
	default:
		return
	}
	if err := raSaveSettings(settings); err != nil {
		logRA("cannot save settings: %v", err)
		ShowToast("Could not save the RetroAchievements settings", ToastKindError)
		return
	}
	invalidateEmulatorCache()
	raOnCredentialsChanged()
	raEnsureCacheLoaded()
	creds := raEffectiveCredentials()
	if creds.complete() {
		raPanel.settings = false
		raPanel.cursor = 0
		raPanel.scroll = 0
		raMaybeRefresh(true)
		ShowToast("RetroAchievements connected as "+creds.Username, ToastKindSuccess)
	} else {
		raPanel.settings = true
		ShowToast("Account saved — add the other field to finish", ToastKindInfo)
	}
}

// ── Input ────────────────────────────────────────────────────────────────

func handleRetroAchievementsKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !raPanel.open {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		raPanelBack()
	case sdl.K_UP:
		raPanelMove(-1)
	case sdl.K_DOWN:
		raPanelMove(1)
	case sdl.K_LEFT:
		raPanelColumn(-1)
	case sdl.K_RIGHT:
		raPanelColumn(1)
	case sdl.K_PAGEUP:
		raPage(-1)
	case sdl.K_PAGEDOWN:
		raPage(1)
	case sdl.K_HOME:
		raCursorTo(0)
	case sdl.K_END:
		_, _, _, count := raFocusedColumn()
		raCursorTo(count - 1)
	case sdl.K_y, sdl.K_r:
		if !raSettingsReady() {
			raPanel.settings = true
			ShowToast("Set up RetroAchievements first", ToastKindInfo)
			return true
		}
		raPanel.settings = false
		raMaybeRefresh(true)
		ShowToast("Refreshing RetroAchievements…", ToastKindInfo)
	case sdl.K_x:
		raToggleSettings()
	case sdl.K_RETURN, sdl.K_SPACE:
		if raPanel.settings {
			raSettingsActivate(raPanel.cursor)
		}
	}
	return true
}

func ctrlRetroAchievements(e *sdl.ControllerButtonEvent, config *Config) bool {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		raPanelMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		raPanelMove(1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		raPanelColumn(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		raPanelColumn(1)
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		raPage(-1)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		raPage(1)
	case sdl.CONTROLLER_BUTTON_A:
		if raPanel.settings {
			raSettingsActivate(raPanel.cursor)
		}
	case sdl.CONTROLLER_BUTTON_X, sdl.CONTROLLER_BUTTON_START:
		raToggleSettings()
	case sdl.CONTROLLER_BUTTON_Y:
		if !raSettingsReady() {
			raPanel.settings = true
			ShowToast("Set up RetroAchievements first", ToastKindInfo)
			break
		}
		raPanel.settings = false
		raMaybeRefresh(true)
		ShowToast("Refreshing RetroAchievements…", ToastKindInfo)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		raPanelBack()
	}
	return true
}

func handleRetroAchievementsMouse(mx, my int32, config *Config) bool {
	if !raPanel.open {
		return false
	}
	if raCloseRect.W > 0 && pointInRect(mx, my, raCloseRect) {
		closeRetroAchievementsPanel()
		return true
	}
	if raRefreshRect.W > 0 && pointInRect(mx, my, raRefreshRect) {
		if !raSettingsReady() {
			raPanel.settings = true
			ShowToast("Set up RetroAchievements first", ToastKindInfo)
			return true
		}
		raPanel.settings = false
		raMaybeRefresh(true)
		ShowToast("Refreshing RetroAchievements…", ToastKindInfo)
		return true
	}
	if raSettingsRect.W > 0 && pointInRect(mx, my, raSettingsRect) {
		raToggleSettings()
		return true
	}
	for _, hit := range raRowHits {
		if !pointInRect(mx, my, hit.rect) {
			continue
		}
		switch hit.kind {
		case raHitRecent:
			raPanel.column = 0
			raPanel.cursor = hit.index
			raClampScroll(raAchievementCount())
		case raHitProgress:
			raPanel.column = 1
			raPanel.progressCursor = hit.index
			raClampProgressScroll(raProgressCount())
		case raHitUsername:
			raPanel.cursor = 0
			raBeginCredentialEdit(raEditUsername)
		case raHitAPIKey:
			raPanel.cursor = 1
			raBeginCredentialEdit(raEditAPIKey)
		case raHitPhone:
			raPanel.cursor = raSettingsRowPhone
			raFromPhone()
		}
		return true
	}
	if pointInRect(mx, my, raPanelRect) {
		return true
	}
	closeRetroAchievementsPanel()
	return true
}

// ── Rendering ────────────────────────────────────────────────────────────

func renderRetroAchievementsPanel(renderer *sdl.Renderer, config *Config) {
	if !raPanel.open || renderer == nil {
		return
	}
	font, _ := getCachedFont(config, "small")
	med, _ := getCachedFont(config, "medium")
	if font == nil {
		return
	}
	if med == nil {
		med = font
	}

	panelW := overlayCardWidth(screenWidth, 1120, 32)
	panelH := int32(620)
	if panelH > screenHeight-32 {
		panelH = screenHeight - 32
	}
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	raPanelRect = sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}
	raRowHits = raRowHits[:0]
	raCloseRect, raRefreshRect, raSettingsRect = sdl.Rect{}, sdl.Rect{}, sdl.Rect{}

	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH})
	drawOverlayCardAccent(renderer, panelX, panelY, panelW)

	// Header buttons are touch targets too.
	closeW := int32(84)
	refreshW := int32(104)
	settingsW := int32(104)
	btnGap := int32(8)
	// The cluster sits on the shared header's own inset and inside margin, so
	// the buttons line up with the title instead of 5px below it.
	btnY := panelY + UIPanelHeaderInset
	raCloseRect = sdl.Rect{X: panelX + panelW - OverlayPadX - closeW, Y: btnY, W: closeW, H: 34}
	if !raPanel.settings {
		raSettingsRect = sdl.Rect{X: raCloseRect.X - btnGap - settingsW, Y: btnY, W: settingsW, H: 34}
	}
	raRefreshRect = sdl.Rect{X: raSettingsRect.X - btnGap - refreshW, Y: btnY, W: refreshW, H: 34}
	if raPanel.settings {
		raRefreshRect.X = raCloseRect.X - btnGap - refreshW
	}
	raDrawButton(renderer, config, font, raRefreshRect, "Refresh")
	if !raPanel.settings {
		raDrawButton(renderer, config, font, raSettingsRect, "Settings")
	}
	raDrawButton(renderer, config, font, raCloseRect, "Close")

	creds := raEffectiveCredentials()
	raState.mu.Lock()
	cache := raState.cache
	loading := raState.loading
	syncErr := raState.err
	raState.mu.Unlock()
	if !raCacheMatchesCreds(cache, creds) {
		cache = raCache{}
	}

	status := "Not synced yet"
	statusCol := ColorTextTertiary()
	if loading {
		status = "Syncing with RetroAchievements…"
		statusCol = ColorTextSecondary()
	} else if syncErr != "" {
		status = syncErr
		statusCol = ToastWarnInk()
	} else if cache.UpdatedAt > 0 {
		status = "Synced " + raRelativeTime(time.Unix(cache.UpdatedAt, 0))
		statusCol = ColorTextTertiary()
	}
	subtitle := strings.TrimSpace(creds.Username)
	if subtitle == "" {
		subtitle = "Not connected"
	}
	if creds.complete() && !strings.EqualFold(cache.Username, creds.Username) && cache.Username != "" {
		subtitle = creds.Username + " · switching account"
	}
	subtitle += " · " + status
	// The title band is the shared page header. Its width stops short of the
	// button cluster, so the status line cannot run under Refresh/Close — the
	// same margin this panel has always ellipsised by.
	header := UIPanelHeader("RetroAchievements", subtitle, "favorites")
	header.SubtitleColor = statusCol
	headerH := UIPanelHeaderBand(config, header, 15)
	header = overlayHeaderOnCard(header, sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH})
	header.W = raRefreshRect.X - header.X - 16
	UIPageHeaderDraw(renderer, config, header)

	contentY := panelY + headerH
	footerY := panelY + panelH - 30
	if raPanel.settings {
		raRenderSettings(renderer, config, font, med, panelX+120, contentY, panelW-240, footerY-contentY-10, creds)
	} else {
		raRenderOverview(renderer, config, font, med, panelX, contentY, panelW, footerY, cache, creds, loading)
	}

	// The settings page is not a list: it names its own three keys and never
	// measures the list's five hints. On the list the column selector and the
	// refresh are the hints that give way first — LEFT and RIGHT still pick
	// the column — so the way out is never cut on a narrow card.
	var hints, droppable []FooterHint
	if raPanel.settings {
		hints = []FooterHint{{Button: "A", Label: "Edit"}, {Button: "Y", Label: "Refresh"}, {Button: "B", Label: "Back"}}
	} else {
		hints = []FooterHint{{Button: "D-Pad", Label: "Navigate"}, {Button: "X", Label: "Settings"},
			{Button: "Y", Label: "Refresh"}, {Button: "L / R", Label: "Column"}, {Button: "B", Label: "Close"}}
		// Refresh gives way first, then the column hint, then the navigation
		// hint: the keys all still work, and the way out never moves.
		droppable = []FooterHint{{Button: "D-Pad", Label: "Navigate"}, {Button: "L / R", Label: "Column"}, {Button: "Y", Label: "Refresh"}}
	}
	hint := overlayHintLine(font, panelW-2*OverlayPadX, hints, droppable)
	renderText(renderer, config, font, hint, ColorTextSecondary(), panelX+OverlayPadX, footerY)
	if loading {
		label := "Syncing…"
		lw, _, _ := measureUIText(font, label)
		renderText(renderer, config, font, label, ColorTextTertiary(), panelX+panelW-28-int32(lw), footerY)
	}
}

func raRenderOverview(renderer *sdl.Renderer, config *Config, font, med *ttf.Font, panelX, contentY, panelW, footerY int32, cache raCache, creds raCredentials, loading bool) {
	smallH := int32(font.Height())
	medH := int32(med.Height())
	// The shipped device config uses 24px for both "small" and "medium";
	// leave room for the name, points and rich-presence lines.
	profileH := int32(104)
	drawCard(renderer, panelX+OverlayPadX, contentY, panelW-2*OverlayPadX, profileH, 14)

	name := cache.Username
	if name == "" {
		name = creds.Username
	}
	if name == "" {
		name = "RetroAchievements"
	}
	renderText(renderer, config, med, name, ColorTextPrimary(), panelX+52, contentY+14)
	meta := "Waiting for the first sync"
	if cache.Profile.TotalPoints > 0 || cache.UpdatedAt > 0 {
		meta = fmt.Sprintf("%s points · %s true points", raNumber(cache.Profile.TotalPoints), raNumber(cache.Profile.TotalTruePoints))
	}
	renderText(renderer, config, font, meta, ColorTextSecondary(), panelX+52, contentY+14+medH+4)

	if cache.Profile.RichPresence != "" {
		playing := cache.Profile.RichPresence
		if !strings.HasPrefix(strings.ToLower(playing), "playing") {
			playing = "Playing: " + playing
		}
		renderText(renderer, config, font, ellipsize(font, playing, raPresenceRoom(panelW)), ColorTextTertiary(), panelX+52, contentY+14+medH+4+smallH+4)
	}
	if loading || (cache.UpdatedAt == 0 && creds.complete()) {
		label := "Syncing…"
		lw, _, _ := measureUIText(font, label)
		renderText(renderer, config, font, label, ColorTextTertiary(), panelX+panelW-52-int32(lw), contentY+14)
	}

	columnsY := contentY + profileH + 14
	columnsH := footerY - 10 - columnsY
	// The two columns come from one pure function, so the rows the
	// measured-text table sizes are exactly the rows this renderer draws.
	leftW, rightW := raOverviewColumns(panelW)
	leftX := panelX + OverlayPadX
	rightX := leftX + leftW + 16

	drawCard(renderer, leftX, columnsY, leftW, columnsH, 16)
	drawCard(renderer, rightX, columnsY, rightW, columnsH, 16)
	renderText(renderer, config, font, "RECENT UNLOCKS", ColorTextTertiary(), leftX+20, columnsY+14)
	renderText(renderer, config, font, "GAME PROGRESS", ColorTextTertiary(), rightX+20, columnsY+14)

	// Measured from the type: at the shipped 24px roles the "game · console"
	// line ended a few pixels into the row below the fixed 64px pitch.
	rowH := max32(64, medH+smallH+19)
	listY := columnsY + 40
	rows := int32((columnsH - 52) / rowH)
	if rows < 1 {
		rows = 1
	}
	raPanel.rows = int(rows)

	count := len(cache.Recent)
	if raPanel.cursor >= count {
		raPanel.cursor = count - 1
	}
	if raPanel.cursor < 0 {
		raPanel.cursor = 0
	}
	raClampScroll(count)

	if count == 0 {
		msg := "No unlocks in the last 30 days."
		if !creds.complete() {
			msg = "Connect your account to see unlocks."
		} else if loading {
			msg = "Fetching your recent unlocks…"
		}
		renderText(renderer, config, font, msg, ColorTextSecondary(), leftX+20, listY+8)
	} else {
		focusColor := installHighlight()
		for i := int32(0); i < rows; i++ {
			idx := raPanel.scroll + int(i)
			if idx >= count {
				break
			}
			a := cache.Recent[idx]
			r := sdl.Rect{X: leftX + 16, Y: listY + i*rowH, W: raRecentRowWidth(panelW), H: rowH - 8}
			raRowHits = append(raRowHits, raRowHit{kind: raHitRecent, index: idx, rect: r})
			selected := raPanel.column == 0 && idx == raPanel.cursor
			bg := WithAlpha(ColorSurfaceRow, 170)
			if selected {
				bg = WithAlpha(focusColor, 42)
			}
			fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, 11, bg)
			if selected {
				strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, 11, 1, focusColor)
			}
			tileCol := WithAlpha(accentColor, 210)
			if a.HardcoreMode == 0 {
				tileCol = WithAlpha(ColorTextTertiary(), 160)
			}
			fillRoundedRect(renderer, r.X+10, r.Y+10, 36, 36, 10, WithAlpha(tileCol, 45))
			pts := "+" + strconv.Itoa(a.Points)
			pw, ph, _ := measureUIText(font, pts)
			renderText(renderer, config, font, pts, tileCol, r.X+10+(36-int32(pw))/2, r.Y+10+(36-int32(ph))/2)

			// The relative time is right-aligned on the title's line, so the
			// title takes what it leaves: the fixed r.W-220 did not measure
			// it, and a long label ran under the time.
			when := raShortWhen(a.Date)
			timeCol := ColorTextTertiary()
			if a.HardcoreMode != 0 {
				when = "HC · " + when
				timeCol = accentColor
			}
			ww, _, _ := measureUIText(font, when)
			whenW := int32(ww)
			renderText(renderer, config, med, ellipsize(med, a.Title, raRecentTitleRoom(r.W, whenW)), ColorTextPrimary(), r.X+56, r.Y+6)
			game := a.GameTitle
			if a.ConsoleName != "" {
				game += " · " + a.ConsoleName
			}
			// The game line has the row to itself: the time is on the title's
			// line above it, so no relative time narrows this one.
			renderText(renderer, config, font, ellipsize(font, game, raRecentTitleRoom(r.W, 0)), ColorTextTertiary(), r.X+56, r.Y+6+medH+1)
			renderText(renderer, config, font, when, timeCol, r.X+r.W-12-whenW, r.Y+8)
		}
		if count > int(rows) {
			info := fmt.Sprintf("%d–%d of %d", raPanel.scroll+1, minInt(raPanel.scroll+int(rows), count), count)
			iw, _, _ := measureUIText(font, info)
			renderText(renderer, config, font, info, ColorTextTertiary(), leftX+leftW-20-int32(iw), columnsY+14)
			// The column names its range, so it gets the thumb GAME PROGRESS
			// draws beside it: two paged lists, one scrollbar, read as unequal.
			thumbFrac := float64(rows) / float64(count)
			scrollFrac := float64(raPanel.scroll) / float64(count-int(rows))
			drawScrollbar(renderer, leftX+leftW-6, listY, 3, int32(rows)*rowH-8, thumbFrac, scrollFrac)
		}
	}

	progress := cache.Progress
	if len(progress) == 0 {
		raPanel.progressRows = 0
		msg := "Progress appears after your first sync."
		if loading {
			msg = "Fetching completion progress…"
		}
		renderText(renderer, config, font, msg, ColorTextSecondary(), rightX+20, listY+8)
		return
	}
	progressRows := int((columnsH - 52) / 58)
	if progressRows < 1 {
		progressRows = 1
	}
	raPanel.progressRows = progressRows
	progressCount := len(progress)
	raClampProgressScroll(progressCount)
	// GAME PROGRESS pages like RECENT UNLOCKS: five rows fit the card of up
	// to thirty fetched sets, and only the D-pad could move its focus, so the
	// other twenty-five were unreachable with a mouse, a wheel or a page key.
	if progressCount > progressRows {
		info := fmt.Sprintf("%d–%d of %d", raPanel.progressScroll+1, minInt(raPanel.progressScroll+progressRows, progressCount), progressCount)
		iw, _, _ := measureUIText(font, info)
		renderText(renderer, config, font, info, ColorTextTertiary(), rightX+rightW-20-int32(iw), columnsY+14)
	}
	for i := 0; i < progressRows; i++ {
		idx := raPanel.progressScroll + i
		if idx >= progressCount {
			break
		}
		g := progress[idx]
		y := listY + int32(i)*58
		rX := rightX + 16
		rW := raProgressRowWidth(panelW)
		raRowHits = append(raRowHits, raRowHit{kind: raHitProgress, index: idx, rect: sdl.Rect{X: rX, Y: y, W: rW, H: 52}})
		fillRoundedRect(renderer, rX, y, rW, 52, 10, WithAlpha(ColorSurfaceRow, 150))
		if raPanel.column == 1 && idx == raPanel.progressCursor {
			strokeRoundedRect(renderer, rX, y, rW, 52, 10, 1, installHighlight())
		}
		pct := raAwardPercent(g.NumAwarded, g.MaxPossible)
		// The count is information the bar cannot show, so it is never
		// dropped for length: a narrow row shows the count alone (the bar's
		// fill is the percentage) and ellipsizes the title instead.
		label := raProgressLayout(font, pct, g.NumAwarded, g.MaxPossible, rW)
		lw, _, _ := measureUIText(font, label)
		labelW := int32(lw)
		renderText(renderer, config, font, ellipsize(font, g.Title, overlayRowTextRoom(rW, 10, labelW)), ColorTextPrimary(), rX+10, y+5)
		renderText(renderer, config, font, label, ColorTextSecondary(), rX+rW-10-labelW, y+5)
		barY := y + 36
		barW := rW - 20
		fillRoundedRect(renderer, rX+10, barY, barW, 6, 3, WithAlpha(ColorBorder, 110))
		if pct > 0 {
			fillRoundedRect(renderer, rX+10, barY, barW*int32(pct)/100, 6, 3, accentColor)
		}
	}
	if progressCount > progressRows {
		thumbFrac := float64(progressRows) / float64(progressCount)
		scrollFrac := float64(raPanel.progressScroll) / float64(progressCount-progressRows)
		drawScrollbar(renderer, rightX+rightW-6, listY, 3, int32(progressRows)*58-8, thumbFrac, scrollFrac)
	}
}

// raSettingsRowWidth is an account/settings row's width in the settings
// region's width regionW (the card less the 240 px its help column keeps).
func raSettingsRowWidth(regionW int32) int32 {
	return regionW - 48
}

// raOverviewColumns is the overview's two columns on a card of panelW: the
// RECENT UNLOCKS column (60% of the card less its 56 px inner inset) and the
// GAME PROGRESS column (from that split, past its own inset and the 16 px
// gap, to the card's 28 px right margin). Pure, so the row widths below are
// the numbers the renderer draws.
func raOverviewColumns(panelW int32) (left, right int32) {
	innerW := panelW - 56
	left = innerW * 60 / 100
	right = panelW - OverlayPadX - left - 44
	return
}

// raRecentRowWidth is a RECENT UNLOCKS row's width: the left column less
// the 16 px inset the row draws with at each side.
func raRecentRowWidth(panelW int32) int32 {
	left, _ := raOverviewColumns(panelW)
	return left - 32
}

// raRecentTitleRoom is a RECENT UNLOCKS title's room inside a row of rowW
// with a right-aligned relative time of besideW pixels: the row less its 56
// px left inset and 12 px right inset (the row's own 16 px insets are already
// outside rowW) and the 12 px gap. Pure.
func raRecentTitleRoom(rowW, besideW int32) int32 {
	return overlayTextRoom(rowW, 56, 12, besideW)
}

// raPresenceRoom is a profile card's rich-presence line room: the card less
// the 52 px its name and title start at and the 60 px on the right. Pure.
func raPresenceRoom(panelW int32) int32 {
	return overlayTextRoom(panelW, 52, 60, 0)
}

func raRenderSettings(renderer *sdl.Renderer, config *Config, font, med *ttf.Font, x, y, w, h int32, creds raCredentials) {
	drawCard(renderer, x, y, w, h, 16)
	renderText(renderer, config, med, "Account & sync", ColorTextPrimary(), x+24, y+18)
	renderText(renderer, config, font, "JukaHub reads the RetroAchievements account already set up for this SD card.", ColorTextTertiary(), x+24, y+18+int32(med.Height())+4)

	rowW := raSettingsRowWidth(w)
	rowH := int32(76)
	// The subtitle is 24px tall on the shipped device config; start the rows
	// below it rather than letting the first value overlap the second line.
	firstY := y + 78
	focusColor := installHighlight()
	rows := []struct {
		kind  string
		label string
		value string
	}{
		{raHitUsername, "USERNAME", creds.Username},
		{raHitAPIKey, "WEB API KEY", raKeyStatus(creds)},
		// Both fields at once, typed on the phone (companion_accounts.go).
		{raHitPhone, "FROM YOUR PHONE", "Scan a code, type both on your phone"},
	}
	for i, row := range rows {
		r := sdl.Rect{X: x + 24, Y: firstY + int32(i)*(rowH+8), W: rowW, H: rowH}
		raRowHits = append(raRowHits, raRowHit{kind: row.kind, index: i, rect: r})
		selected := raPanel.cursor == i
		bg := WithAlpha(ColorSurfaceRow, 190)
		if selected {
			bg = WithAlpha(focusColor, 40)
		}
		fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, 12, bg)
		if selected {
			strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, 12, 1, focusColor)
		}
		renderText(renderer, config, font, row.label, ColorTextTertiary(), r.X+16, r.Y+10)
		value := row.value
		if value == "" || (row.kind == raHitAPIKey && creds.APIKey == "") {
			value = "Not set"
		}
		verb := "Edit"
		if row.kind == raHitPhone {
			verb = "Show code"
		}
		a := hintLine(FooterHint{"A", verb})
		aw, _, _ := measureUIText(font, a)
		// The value shares its line with the right-aligned "A Show code": the
		// old fixed r.W-140 ran under it ("A Edit" is narrower, so it alone
		// stayed clear).
		renderText(renderer, config, med, ellipsize(med, value, overlayRowTextWidth(r.W, int32(aw))), ColorTextPrimary(), r.X+16, r.Y+30)
		renderText(renderer, config, font, a, ColorTextTertiary(), r.X+r.W-16-int32(aw), r.Y+30)
	}

	helpY := firstY + int32(len(rows))*(rowH+8) + 12
	lines := []string{
		"Create or copy your Web API key at retroachievements.org/settings → Keys.",
	}
	if strings.EqualFold(creds.KeySource, "Cheevos app") {
		lines = append(lines, "Using the key saved by the Cheevos app; JukaHub does not modify it.")
	} else if strings.EqualFold(creds.KeySource, "Spruce settings") {
		lines = append(lines, "Using Spruce's saved Web API key; JukaHub does not modify it.")
	} else {
		lines = append(lines, "The key is stored only in JukaHub's data folder and is never shown in full.")
	}
	for i, line := range lines {
		lineY := helpY + int32(i)*int32(font.Height()+4)
		// On a short screen the help gives way to the status line at the
		// bottom rather than running under it.
		if lineY+int32(font.Height()) > y+h-34 {
			break
		}
		renderText(renderer, config, font, ellipsize(font, line, w-48), ColorTextTertiary(), x+24, lineY)
	}
	if creds.complete() {
		renderText(renderer, config, font, "Ready to sync. Press Y to refresh now.", ColorTextSecondary(), x+24, y+h-30)
	} else {
		renderText(renderer, config, font, "A username and a 32-character Web API key are both required.", ToastWarnInk(), x+24, y+h-30)
	}
}

func raDrawButton(renderer *sdl.Renderer, config *Config, font *ttf.Font, rect sdl.Rect, label string) {
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	UIButton(renderer, config, rect, label, UIButtonStyle{
		Variant:    UIButtonCustom,
		Fill:       WithAlpha(ColorSurfaceRow, 200),
		Border:     ColorBorderSubtle,
		LabelColor: ColorTextSecondary(),
		Font:       font,
		Radius:     RadiusSM,
		NoShadow:   true,
	}, UIButtonState{})
}

// ── Formatting helpers ───────────────────────────────────────────────────

func raKeyStatus(creds raCredentials) string {
	if creds.APIKey == "" {
		return ""
	}
	source := strings.TrimSpace(creds.KeySource)
	if source == "" {
		source = "saved"
	}
	return "Set (32 chars) · " + source
}

// raNumber is n with thousands grouped (formatNumber).
func raNumber(n int) string { return formatNumber(int64(n)) }

func raAwardPercent(awarded, possible int) int {
	if possible <= 0 {
		return 0
	}
	pct := awarded * 100 / possible
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func raTimeValue(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		time.RFC3339,
		"2006-01-02T15:04:05",
	} {
		if t, err := time.ParseInLocation(layout, raw, time.UTC); err == nil {
			return t
		}
	}
	return time.Time{}
}

func raShortWhen(raw string) string {
	t := raTimeValue(raw)
	if t.IsZero() {
		if raw != "" {
			return raw
		}
		return ""
	}
	return raRelativeTime(t)
}

func raRelativeTime(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return formatDateNear(nil, t.Local(), time.Now())
	}
}

// raProgressRowWidth is a GAME PROGRESS row's width: the right column less
// the 16 px inset the row draws with at each side.
func raProgressRowWidth(panelW int32) int32 {
	_, right := raOverviewColumns(panelW)
	return right - 32
}

// raProgressLayout is a GAME PROGRESS row's label, short enough to fit the
// row without dropping the count: the percentage and the count, or the count
// alone when the full label would leave the set's title under 48 px (the bar's
// fill still shows the percentage), "Mastered" for a full set — the word says
// all were awarded — and the percentage alone only when the count is
// zero-information (a 0/0 set, where there is nothing to count yet). A count
// too wide even alone is ellipsized to the row rather than deleted.
func raProgressLayout(font *ttf.Font, pct, awarded, maxPossible int, rowW int32) string {
	if maxPossible > 0 && awarded >= maxPossible {
		return "Mastered"
	}
	if maxPossible == 0 {
		// 0/0: nothing to count yet, and the bar is empty too.
		return fmt.Sprintf("%d%%", pct)
	}
	content := rowW - 20
	full := fmt.Sprintf("%d%% · %d/%d", pct, awarded, maxPossible)
	if lw, _, _ := measureUIText(font, full); int32(lw) <= content && overlayRowTextRoom(rowW, 10, int32(lw)) >= 48 {
		return full
	}
	count := fmt.Sprintf("%d/%d", awarded, maxPossible)
	if lw, _, _ := measureUIText(font, count); int32(lw) > content {
		return ellipsize(font, count, content)
	}
	return count
}
