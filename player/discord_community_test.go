package main

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Every copy of JukaHub ships the community channel's token, so it has to be
// encrypted with the key every copy carries. Encrypting it with the device key
// of the machine that built the release (ENC:device-…) makes it unreadable on
// every handheld: Chat then says "community chat isn't set up on this device".
func TestShippedCommunityTokenUsesTheBuiltInKey(t *testing.T) {
	var plain string
	for _, path := range []string{"jukaconfig.json", "trimui/jukaconfig.device.json"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		var doc struct {
			ChannelProfile ChannelProfileConfig `json:"channel_profile"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		tok := strings.TrimSpace(doc.ChannelProfile.Token)
		if !strings.HasPrefix(tok, "ENC:") {
			t.Fatalf("%s: the community token is not encrypted: %.12q", path, tok)
		}
		keyID := strings.SplitN(strings.TrimPrefix(tok, "ENC:"), "/", 2)[0]
		if strings.HasPrefix(keyID, "device-") {
			t.Fatalf("%s: the community token is encrypted with a device key (%q), which no other device can open", path, keyID)
		}
		got, err := DecryptString(tok)
		if err != nil || strings.TrimSpace(got) == "" {
			t.Fatalf("%s: the community token does not open with the built-in key: %v", path, err)
		}
		if doc.ChannelProfile.ChannelID != defaultDiscordChannel {
			t.Errorf("%s: the community channel is %q, want %q", path, doc.ChannelProfile.ChannelID, defaultDiscordChannel)
		}
		if plain == "" {
			plain = got
		} else if got != plain {
			t.Errorf("%s: the community token differs from the other shipped config", path)
		}
	}
}

// The shipped community token stays in the built-in-key form. Saving the
// config used to re-seal it with the saving machine's device key, which is how
// a release came to ship ENC:device-… and leave every handheld without a token.
func TestMigrationKeepsTheShippedCommunityToken(t *testing.T) {
	_, data := cfgdocShippedBytes()
	var probe struct {
		ChannelProfile ChannelProfileConfig `json:"channel_profile"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		t.Fatal(err)
	}
	tok := strings.TrimSpace(probe.ChannelProfile.Token)
	if !strings.HasPrefix(tok, "ENC:"+builtInSecretKeyID+"/") {
		t.Fatalf("the shipped community token is not in the built-in-key form: %.20q", tok)
	}

	cfg := &Config{}
	cfg.ChannelProfile = ChannelProfileConfig{ChannelID: defaultDiscordChannel, Token: tok}
	cfg.Variables.Custom = map[string]interface{}{"discord_token": tok}
	if migrateConfigSecrets(cfg) {
		t.Fatal("migration rewrote the shipped community token")
	}
	if cfg.ChannelProfile.Token != tok {
		t.Fatalf("channel_profile.token was re-sealed: %.20q", cfg.ChannelProfile.Token)
	}
	if got, _ := cfg.Variables.Custom["discord_token"].(string); got != tok {
		t.Fatalf("discord_token was re-sealed: %.20q", got)
	}
}

// A card that already holds a community token from the build that shipped one
// encrypted on another device still opens the community channel: the shipped
// token is used instead of "community chat isn't set up". A channel the owner
// chose themselves never gets a token it did not have.
func TestDiscordCredsFallsBackToShippedCommunityToken(t *testing.T) {
	old := appConfig
	oldStatus := discordStatus
	t.Cleanup(func() {
		appConfig = old
		discordStatus = oldStatus
	})
	appConfig = &Config{}
	appConfig.Variables.Custom = map[string]interface{}{}
	foreign := "ENC:device-other/" + hex.EncodeToString(make([]byte, 48))

	appConfig.ChannelProfile = ChannelProfileConfig{ChannelID: defaultDiscordChannel, Token: foreign}
	tok, ch := discordCreds()
	if tok == "" || ch != defaultDiscordChannel {
		t.Fatalf("the community channel did not fall back to the shipped token: %q %q (%s)", tok, ch, discordStatus)
	}
	if want := discordShippedCommunityToken(); tok != want || want == "" {
		t.Fatalf("fallback token = %q, want the shipped one %q", tok, want)
	}

	appConfig.ChannelProfile = ChannelProfileConfig{ChannelID: "1234567890", Token: foreign}
	if tok, _ := discordCreds(); tok != "" {
		t.Error("a token the owner entered was replaced on a channel of their own")
	}
}

// Resetting the settings is not signing the owner out: a saved secret that
// opens on this device survives the reset, one that was encrypted on another
// device does not (the shipped settings are what work here).
func TestRecoveryResetKeepsSignInsThatOpen(t *testing.T) {
	enc, err := EncryptString("gsk_live_key")
	if err != nil {
		t.Fatal(err)
	}
	shipped := &Config{}
	shipped.Variables.Custom = map[string]interface{}{"theme_preset": "Shipped"}
	live := &Config{}
	live.Variables.Custom = map[string]interface{}{
		"groq_api_key":  enc,
		"discord_token": "ENC:device-other/" + hex.EncodeToString(make([]byte, 48)),
		"theme_preset":  "Live",
	}
	data, err := recoveryResetUser(shipped, live)
	if err != nil {
		t.Fatal(err)
	}
	var reset UserConfig
	if err := json.Unmarshal(data, &reset); err != nil {
		t.Fatal(err)
	}
	if reset.Variables.Custom["groq_api_key"] != enc {
		t.Error("the reset dropped a key that opens on this device")
	}
	if _, ok := reset.Variables.Custom["discord_token"]; ok {
		t.Error("the reset kept a secret encrypted on another device")
	}
	if reset.Variables.Custom["theme_preset"] != "Shipped" {
		t.Errorf("the reset kept a setting it should have reset: %v", reset.Variables.Custom["theme_preset"])
	}
}
