package main

// Tests for the device-bound secret store. They exercise the real platform
// key path (DPAPI on Windows, the 0600 file on Linux) rather than a fake cipher.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// useTestSecretKey points the process at a fresh key file under the test's temp
// folder and resets the lazy key. It returns the key path.
func useTestSecretKey(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret.key")
	t.Setenv(secretStoreKeyEnv, path)
	resetCryptoKeyForTest()
	t.Cleanup(resetCryptoKeyForTest)
	return path
}

func TestDeviceSecretKeyRoundTrip(t *testing.T) {
	path := useTestSecretKey(t)
	enc, err := EncryptString("device-bound-token")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "ENC:device-") {
		t.Fatalf("value does not name a device key: %s", enc)
	}
	got, err := DecryptString(enc)
	if err != nil {
		t.Fatalf("device-key value failed to decrypt: %v", err)
	}
	if got != "device-bound-token" {
		t.Fatalf("got %q", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the device key file was not created: %v", err)
	}
	if runtime.GOOS == "windows" {
		if !secretStoreKeyFileLooksSealed(path) {
			t.Fatal("the Windows key file is not DPAPI-sealed")
		}
	} else if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode = %v, want 0600", info.Mode().Perm())
	}
}

// A config copied to another device names a key this machine does not have.
// It must fail closed, with an explanation, rather than silently trying the
// built-in key.
func TestUnreadableKeyFileIsReplaced(t *testing.T) {
	path := useTestSecretKey(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not a device key"), 0o600); err != nil {
		t.Fatal(err)
	}
	resetCryptoKeyForTest()
	enc, err := EncryptString("new-device-secret")
	if err != nil {
		t.Fatalf("a bad key file prevented a new device key: %v", err)
	}
	if !strings.HasPrefix(enc, "ENC:device-") {
		t.Fatalf("new value is not device-bound: %s", enc)
	}
	matches, _ := filepath.Glob(path + ".unreadable-*")
	if len(matches) == 0 {
		t.Fatal("the unusable key file was not kept aside")
	}
}

func TestCopiedSecretDoesNotOpenOnAnotherDevice(t *testing.T) {
	useTestSecretKey(t)
	enc, err := EncryptString("belongs-to-device-a")
	if err != nil {
		t.Fatal(err)
	}

	other := filepath.Join(t.TempDir(), "other.key")
	t.Setenv(secretStoreKeyEnv, other)
	resetCryptoKeyForTest()

	if _, err := DecryptString(enc); err == nil {
		t.Fatal("a value from another device's key decrypted")
	} else if !strings.Contains(err.Error(), "another device") {
		t.Fatalf("the error does not explain the copy: %v", err)
	}
}

func TestMigrateConfigSealsPlaintextAndReencryptsLegacy(t *testing.T) {
	useTestSecretKey(t)
	legacy, err := EncryptStringWithKey("old-discord-token", legacySecretKeyForTest(), "default-v3-enhanced")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &Config{}
	cfg.ChannelProfile.Token = legacy
	cfg.Variables.Custom = map[string]interface{}{
		"groq_api_key":       "gsk_plaintext_secret_value",
		"ha_token":           "long-lived-home-assistant-token",
		"discord_token_type": "user",
		"token_endpoint":     "https://example.test/oauth/token",
	}
	if !migrateConfigSecrets(cfg) {
		t.Fatal("migration reported no change")
	}
	for _, name := range []string{"groq_api_key", "ha_token"} {
		got, _ := cfg.Variables.Custom[name].(string)
		if !strings.HasPrefix(got, "ENC:device-") {
			t.Fatalf("%s was not sealed: %q", name, got)
		}
		plain, err := DecryptString(got)
		if err != nil {
			t.Fatalf("%s does not open: %v", name, err)
		}
		if name == "groq_api_key" && plain != "gsk_plaintext_secret_value" {
			t.Fatalf("groq key changed: %q", plain)
		}
	}
	if !strings.HasPrefix(cfg.ChannelProfile.Token, "ENC:device-") {
		t.Fatalf("legacy discord token was not re-encrypted: %q", cfg.ChannelProfile.Token)
	}
	if got := cfg.Variables.Custom["discord_token_type"]; got != "bot" {
		t.Fatalf("user token type survived migration: %v", got)
	}
	if got, _ := cfg.Variables.Custom["token_endpoint"].(string); got != "https://example.test/oauth/token" {
		t.Fatalf("a token endpoint URL was mistaken for a secret: %q", got)
	}
}

func TestUnreadableConfigSecretIsClearedAndReported(t *testing.T) {
	useTestSecretKey(t)
	foreign, err := EncryptStringWithKey("not-this-device", deriveKeyFromSecret([]byte("other"), []byte("other-salt")), "device-ffffffff")
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other.key")
	t.Setenv(secretStoreKeyEnv, other)
	resetCryptoKeyForTest()

	cfg := &Config{}
	cfg.ChannelProfile.Token = foreign
	migrateConfigSecrets(cfg)
	if cfg.ChannelProfile.Token != "" {
		t.Fatalf("unreadable token was left visible: %q", cfg.ChannelProfile.Token)
	}
	if notice := takeSecretReentryNotice(); !strings.Contains(notice, "channel_profile.token") {
		t.Fatalf("no re-entry notice naming the setting: %q", notice)
	}
}

func TestStartupMigrationRewritesTheConfigFile(t *testing.T) {
	useTestSecretKey(t)
	legacy, err := EncryptStringWithKey("old-token", legacySecretKeyForTest(), "default-v3-enhanced")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "jukaconfig.json")
	cfg := &Config{}
	cfg.ChannelProfile.Token = legacy
	cfg.Variables.Custom = map[string]interface{}{"groq_api_key": "gsk_plaintext_secret_value"}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	migrateStoredSecretsAt(cfg, path, []string{root})

	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "gsk_plaintext_secret_value") {
		t.Fatal("startup migration left a plaintext secret on disk")
	}
	if !strings.Contains(string(onDisk), "ENC:device-") {
		t.Fatalf("startup migration did not write a device-key value: %s", onDisk)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatalf("atomic write kept no backup: %v", err)
	}
}

func TestJSONStoreMigrationReencryptsLegacyValues(t *testing.T) {
	useTestSecretKey(t)
	legacy, err := EncryptStringWithKey("mail-password", legacySecretKeyForTest(), "default-v3-enhanced")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "mailcal.json")
	doc := map[string]interface{}{"accounts": []interface{}{map[string]interface{}{"password": legacy}}}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if n := migrateSecretJSONTrees([]string{root}, ""); n != 1 {
		t.Fatalf("migrated %d files, want 1", n)
	}
	var got map[string]interface{}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	accounts := got["accounts"].([]interface{})
	value := accounts[0].(map[string]interface{})["password"].(string)
	if !strings.HasPrefix(value, "ENC:device-") {
		t.Fatalf("stored value was not resealed: %q", value)
	}
	if plain, err := DecryptString(value); err != nil || plain != "mail-password" {
		t.Fatalf("resealed value = %q, %v", plain, err)
	}
}

func TestRetroAchievementsKeyIsSealedAtRest(t *testing.T) {
	useTestSecretKey(t)
	path := filepath.Join(t.TempDir(), "retroachievements.json")
	raSettingsPathOverride = path
	raSettingsState.mu.Lock()
	raSettingsState.loaded = false
	raSettingsState.data = raSettings{}
	raSettingsState.mu.Unlock()
	t.Cleanup(func() {
		raSettingsPathOverride = ""
		raSettingsState.mu.Lock()
		raSettingsState.loaded = false
		raSettingsState.data = raSettings{}
		raSettingsState.mu.Unlock()
	})

	if err := raSaveSettings(raSettings{Username: "player", APIKey: "0123456789abcdef0123456789abcdef"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "0123456789abcdef0123456789abcdef") {
		t.Fatal("the RetroAchievements key was written in plaintext")
	}
	if !strings.Contains(string(raw), "ENC:device-") {
		t.Fatalf("the RetroAchievements key was not sealed: %s", raw)
	}

	raSettingsState.mu.Lock()
	raSettingsState.loaded = false
	raSettingsState.data = raSettings{}
	raSettingsState.mu.Unlock()
	got := raLoadSettings()
	if got.APIKey != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("loaded key = %q", got.APIKey)
	}
}

func TestRetroAchievementsPlaintextKeyMigratesOnLoad(t *testing.T) {
	useTestSecretKey(t)
	path := filepath.Join(t.TempDir(), "retroachievements.json")
	raSettingsPathOverride = path
	raSettingsState.mu.Lock()
	raSettingsState.loaded = false
	raSettingsState.data = raSettings{}
	raSettingsState.mu.Unlock()
	t.Cleanup(func() {
		raSettingsPathOverride = ""
		raSettingsState.mu.Lock()
		raSettingsState.loaded = false
		raSettingsState.data = raSettings{}
		raSettingsState.mu.Unlock()
	})
	raw := []byte(`{"username":"player","apiKey":"0123456789abcdef0123456789abcdef"}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got := raLoadSettings()
	if got.APIKey != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("loaded key = %q", got.APIKey)
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "0123456789abcdef0123456789abcdef") || !strings.Contains(string(sealed), "ENC:device-") {
		t.Fatalf("plaintext key was not sealed on load: %s", sealed)
	}
}

func TestDiscordUsesBotOrBearerOnly(t *testing.T) {
	if got := discordAuthCandidates("token-value", "user"); len(got) != 1 || got[0] != "Bot token-value" {
		t.Fatalf("user token type produced %v, want the bot header only", got)
	}
	if got := discordAuthCandidates("token-value", "bearer"); len(got) != 1 || got[0] != "Bearer token-value" {
		t.Fatalf("bearer type produced %v", got)
	}
	if got := discordAuthCandidates("Bot token-value", "bot"); len(got) != 1 || got[0] != "Bot token-value" {
		t.Fatalf("prefixed bot token produced %v", got)
	}
}
