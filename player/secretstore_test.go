package main

// Tests for the device-bound secret store. They exercise the real platform
// key path (DPAPI on Windows, the 0600 file on Linux) rather than a fake cipher.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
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
	if n, complete, reason := migrateSecretJSONTrees([]string{root}, ""); n != 1 || !complete || reason != "" {
		t.Fatalf("migrated %d files (complete %v, reason %q), want 1, true, \"\"", n, complete, reason)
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

// A save that lands between the sweep's read and its write must win: writing
// the copy from a moment ago back would lose a player action.
func TestJSONStoreMigrationLeavesAConcurrentSaveAlone(t *testing.T) {
	useTestSecretKey(t)
	legacy, err := EncryptStringWithKey("old-password", legacySecretKeyForTest(), "default-v3-enhanced")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "mailcal.json")
	orig, _ := json.Marshal(map[string]interface{}{"password": legacy})
	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	newer := []byte(`{"password":"a-newer-value-written-during-the-sweep","note":"longer than the copy the sweep read"}`)
	prev := secretStoreReadFile
	secretStoreReadFile = func(p string) ([]byte, error) {
		data, err := os.ReadFile(p)
		if err == nil {
			// The player saves while the sweep is between its read and write.
			if werr := os.WriteFile(p, newer, 0o600); werr != nil {
				t.Fatal(werr)
			}
		}
		return data, err
	}
	t.Cleanup(func() { secretStoreReadFile = prev })

	changed, err := migrateSecretJSONFile(path)
	if changed || err != nil {
		t.Fatalf("migration changed %v, err %v; want a skip with no error", changed, err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(newer) {
		t.Fatalf("the concurrent save was overwritten: %s", got)
	}
}

// The card's runtime, caches and save snapshots are not secret stores: the
// sweep leaves them alone, so their size does not decide how long it takes and
// a damaged save manifest cannot end it as partial.
func TestSecretStoreSweepSkipsRuntimesCachesAndSaveSnapshots(t *testing.T) {
	useTestSecretKey(t)
	legacy, err := EncryptStringWithKey("legacy-secret", legacySecretKeyForTest(), "default-v3-enhanced")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]interface{}{"token": legacy})
	root := t.TempDir()
	snapshot := filepath.Join(root, "save-manager", "snapshots", "game")
	if err := os.MkdirAll(snapshot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapshot, "manifest.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeDir := filepath.Join(root, "androidrt", "runtime")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtimeDir, "settings.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(root, "mailcal.json")
	if err := os.WriteFile(live, body, 0o600); err != nil {
		t.Fatal(err)
	}

	changed, complete, reason := migrateSecretJSONTrees([]string{root}, "")
	if changed != 1 || !complete || reason != "" {
		t.Fatalf("changed %d, complete %v, reason %q; want 1, true, \"\"", changed, complete, reason)
	}
	raw, err := os.ReadFile(live)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "ENC:device-") {
		t.Fatalf("the live store was not resealed: %s", raw)
	}
	skipped, err := os.ReadFile(filepath.Join(runtimeDir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(skipped), legacy) {
		t.Fatalf("a runtime cache was swept: %s", skipped)
	}
}

func TestSecretStoreMigrationMarkerIsPerKey(t *testing.T) {
	marker := filepath.Join(t.TempDir(), secretStoreMigrationMarker)
	if secretStoreMigrationDoneAt(marker, "device-one") {
		t.Fatal("a missing marker reported the sweep as finished")
	}
	if err := markSecretStoreMigrationDoneAt(marker, "device-one"); err != nil {
		t.Fatal(err)
	}
	if !secretStoreMigrationDoneAt(marker, "device-one") {
		t.Fatal("the finished mark was not read back")
	}
	if complete, reason, ok := secretStoreMigrationStateAt(marker, "device-one"); !ok || !complete || reason != "" {
		t.Fatalf("complete mark = %v, %q, %v", complete, reason, ok)
	}
	if secretStoreMigrationDoneAt(marker, "device-two") {
		t.Fatal("a mark for another key skipped the sweep")
	}
	if err := markSecretStoreMigrationAt(marker, "device-two", false, "file limit (400)"); err != nil {
		t.Fatal(err)
	}
	if !secretStoreMigrationDoneAt(marker, "device-two") {
		t.Fatal("a partial mark did not stop the repeating sweep")
	}
	if complete, reason, ok := secretStoreMigrationStateAt(marker, "device-two"); !ok || complete || reason != "file limit (400)" {
		t.Fatalf("partial mark = %v, %q, %v", complete, reason, ok)
	}
}

func TestSecretStoreMigrationDirectOnly(t *testing.T) {
	useTestSecretKey(t)
	legacy, err := EncryptStringWithKey("top-token", legacySecretKeyForTest(), "default-v3-enhanced")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	nested := filepath.Join(root, "packages", "nested.json")
	if err := os.MkdirAll(filepath.Dir(nested), 0o755); err != nil {
		t.Fatal(err)
	}
	top := map[string]interface{}{"token": legacy}
	raw, _ := json.Marshal(top)
	if err := os.WriteFile(filepath.Join(root, "jukauser.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nested, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	changed, complete, reason := migrateSecretJSONDirect(root, "")
	if changed != 1 || !complete || reason != "" {
		t.Fatalf("direct pass migrated %d files (complete %v, reason %q), want 1, true, \"\"", changed, complete, reason)
	}
	for _, c := range []struct {
		path string
		want string
	}{
		{filepath.Join(root, "jukauser.json"), "ENC:device-"},
		{nested, legacy},
	} {
		data, err := os.ReadFile(c.path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), c.want) {
			t.Fatalf("%s = %s, want %s", c.path, data, c.want)
		}
	}
}

func TestSecretStoreMigrationOversizedStoreIsIncomplete(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "huge.json"), make([]byte, (4<<20)+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, complete, reason := migrateSecretJSONTrees([]string{dir}, ""); changed != 0 || complete || !strings.Contains(reason, "over the") {
		t.Fatalf("oversized store: changed %d, complete %v, reason %q; want 0, false, over-limit", changed, complete, reason)
	}
}

// secretStoreTestPlatform points P().DataDir at a temporary folder, so the
// startup path never reads or writes the developer's real data folder.
type secretStoreTestPlatform struct {
	trimuiLinuxPlatform
	dir string
}

func (p secretStoreTestPlatform) DataDir() (string, error) { return p.dir, nil }

// takeDeferredStartupTask removes the named task from the real post-first-frame
// queue and returns it. Tests run only their own task, not unrelated warm-up
// work queued by package init.
func takeDeferredStartupTask(name string) func() {
	deferredStartup.mu.Lock()
	defer deferredStartup.mu.Unlock()
	for i, task := range deferredStartup.tasks {
		if task.name != name {
			continue
		}
		fn := task.fn
		deferredStartup.tasks = append(deferredStartup.tasks[:i], deferredStartup.tasks[i+1:]...)
		return fn
	}
	return nil
}

func TestStartupSecretMigrationIsOneTimeAndStillChecksConfig(t *testing.T) {
	useTestSecretKey(t)
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	prev := platform
	platform = secretStoreTestPlatform{dir: data}
	t.Cleanup(func() { platform = prev })
	t.Chdir(root)

	legacy, err := EncryptStringWithKey("mail-password", legacySecretKeyForTest(), "default-v3-enhanced")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string, doc map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(doc)
		if err := os.WriteFile(filepath.Join(root, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("jukauser.json", map[string]interface{}{"password": legacy})
	write(filepath.Join("data", "mail.json"), map[string]interface{}{"password": legacy})

	configPath := filepath.Join(root, "jukaconfig.json")
	for takeDeferredStartupTask("secret-store-migration") != nil {
	}
	migrateStoredSecretsAtStartup(nil, configPath)
	for _, path := range []string{filepath.Join(root, "jukauser.json"), filepath.Join(data, "mail.json")} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), legacy) {
			t.Fatalf("%s was swept before the first frame: %s", path, raw)
		}
	}
	task := takeDeferredStartupTask("secret-store-migration")
	if task == nil {
		t.Fatal("the first start did not queue the secret-store sweep")
	}
	task()
	// The task starts the walk on its own goroutine; wait for it before the
	// test reads the files it rewrites.
	secretStoreMigrationRuns.Wait()
	for _, path := range []string{filepath.Join(root, "jukauser.json"), filepath.Join(data, "mail.json")} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "ENC:device-") {
			t.Fatalf("%s was not resealed on the first startup: %s", path, raw)
		}
	}
	if !secretStoreMigrationDoneAt(filepath.Join(data, secretStoreMigrationMarker), deviceKeyID(cryptoKey)) {
		t.Fatal("a complete first sweep was not marked finished")
	}

	// A file that appears after the one-time pass is left for its own save path;
	// the marker is what keeps every later start fast.
	write(filepath.Join("data", "late.json"), map[string]interface{}{"password": legacy})
	cfg := &Config{ChannelProfile: ChannelProfileConfig{Token: legacy}}
	migrateStoredSecretsAtStartup(cfg, configPath)
	if task := takeDeferredStartupTask("secret-store-migration"); task != nil {
		t.Fatal("a later start queued the one-time sweep again")
	}
	if !strings.HasPrefix(cfg.ChannelProfile.Token, "ENC:device-") {
		t.Fatal("the config was not checked when the tree sweep was skipped")
	}
	raw, err := os.ReadFile(filepath.Join(data, "late.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), legacy) {
		t.Fatal("the second startup swept a store after the marker was written")
	}
}

// The sweep walks a card folder that can hold a whole Android package tree.
// On a real card it took 26 s, and run on the frame loop it held the screen
// for all of it (report JH-33ZQVN). The queued task must start the walk and
// return, so the next frame is drawn while the walk goes on.
func TestQueuedSecretStoreSweepKeepsTheFrameFree(t *testing.T) {
	useTestSecretKey(t)
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	prevPlatform := platform
	platform = secretStoreTestPlatform{dir: data}
	t.Cleanup(func() { platform = prevPlatform })
	t.Chdir(root)

	for takeDeferredStartupTask("secret-store-migration") != nil {
	}
	prevSweep := secretStoreSweep
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	secretStoreSweep = func(string, string, []string, []string) {
		close(started)
		<-release
	}
	t.Cleanup(func() {
		unblock()
		secretStoreMigrationRuns.Wait()
		secretStoreSweep = prevSweep
	})

	migrateStoredSecretsAtStartup(nil, filepath.Join(root, "jukaconfig.json"))
	task := takeDeferredStartupTask("secret-store-migration")
	if task == nil {
		t.Fatal("the first start did not queue the secret-store sweep")
	}
	done := make(chan struct{})
	go func() {
		task()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the queued sweep held the caller while it walked")
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the queued sweep never started")
	}
	unblock()
	secretStoreMigrationRuns.Wait()
}

func TestSecretStoreMigrationIncompleteStateIsTerminal(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(t *testing.T, root string)
		want    string
	}{
		{
			name: "file limit",
			prepare: func(t *testing.T, root string) {
				t.Helper()
				for i := 0; i <= secretStoreMigrationLimit; i++ {
					path := filepath.Join(root, fmt.Sprintf("store-%03d.json", i))
					if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			},
			want: "file limit",
		},
		{
			name: "oversized store",
			prepare: func(t *testing.T, root string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, "huge.json"), make([]byte, (4<<20)+1), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			want: "over the",
		},
		{
			name: "unreadable file",
			prepare: func(t *testing.T, root string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, "mail.json"), []byte(`{"token":"x"}`), 0o600); err != nil {
					t.Fatal(err)
				}
				prev := secretStoreReadFile
				secretStoreReadFile = func(string) ([]byte, error) { return nil, errors.New("permission denied") }
				t.Cleanup(func() { secretStoreReadFile = prev })
			},
			want: "permission denied",
		},
		{
			name: "damaged JSON",
			prepare: func(t *testing.T, root string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, "mail.json"), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			want: "damaged JSON",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useTestSecretKey(t)
			root := t.TempDir()
			data := t.TempDir()
			prevPlatform := platform
			platform = secretStoreTestPlatform{dir: data}
			t.Cleanup(func() { platform = prevPlatform })
			tc.prepare(t, root)
			// The key the startup pass will see: getCryptoKey loads it from the
			// test's key file, as migrateStoredSecretsAtStartup does
			// (cryptoKey is empty until then, and its empty hash is no key ID).
			keyID := deviceKeyID(getCryptoKey())
			for takeDeferredStartupTask("secret-store-migration") != nil {
			}

			runSecretStoreMigration("", keyID, []string{root}, nil)
			marker := filepath.Join(data, secretStoreMigrationMarker)
			complete, reason, ok := secretStoreMigrationStateAt(marker, keyID)
			if !ok || complete || !strings.Contains(reason, tc.want) {
				t.Fatalf("marker = complete %v, reason %q, ok %v; want partial reason containing %q", complete, reason, ok, tc.want)
			}
			rawMarker, err := os.ReadFile(marker)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(rawMarker), "legacy-secret") {
				t.Fatalf("marker contains secret material: %s", rawMarker)
			}

			late := filepath.Join(root, "late.json")
			lateBody := []byte(`{"token":"legacy-secret"}`)
			if err := os.WriteFile(late, lateBody, 0o600); err != nil {
				t.Fatal(err)
			}
			runSecretStoreMigration("", keyID, []string{root}, nil)
			raw, err := os.ReadFile(late)
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != string(lateBody) {
				t.Fatal("a partial marker did not stop the sweep from repeating")
			}
		})
	}
}

func TestStartupPartialMarkerDoesNotQueueSweep(t *testing.T) {
	useTestSecretKey(t)
	root := t.TempDir()
	data := t.TempDir()
	prevPlatform := platform
	platform = secretStoreTestPlatform{dir: data}
	t.Cleanup(func() { platform = prevPlatform })
	t.Chdir(root)
	// The key the startup pass will see (migrateStoredSecretsAtStartup calls
	// getCryptoKey first): cryptoKey is empty until this call, and a marker
	// written for the empty hash's ID is a marker for another key.
	keyID := deviceKeyID(getCryptoKey())
	marker := filepath.Join(data, secretStoreMigrationMarker)
	if err := markSecretStoreMigrationAt(marker, keyID, false, "file limit (400)"); err != nil {
		t.Fatal(err)
	}
	for takeDeferredStartupTask("secret-store-migration") != nil {
	}
	migrateStoredSecretsAtStartup(nil, filepath.Join(root, "jukaconfig.json"))
	if task := takeDeferredStartupTask("secret-store-migration"); task != nil {
		t.Fatal("a partial marker queued the sweep again")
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
