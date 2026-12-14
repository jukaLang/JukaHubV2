package main

// secretstore.go — the encryption key belongs to this device.
//
// Until SEC-8 every installation derived the same key from a literal compiled
// into the binary. That made every ENC: value in a config readable by anyone
// who had the binary, and a config copied from one device opened on another as
// if it had never left home. The key now comes from the platform:
//
//   - Windows: a random 32-byte key sealed with DPAPI, so Windows will only
//     unseal it for the same user on the same machine.
//   - Linux/TrimUI: a random 32-byte key in a 0600 file in the hidden
//     .userdata/jukahub folder on the card (or the user's config folder on a
//     desktop), mixed with the machine's own id so copying the card does not
//     copy the usable key.
//
// JUKAHUB_CRYPTO_KEY still overrides the device store for scripted setups. A
// value from that variable keeps its old behaviour and is never written to the
// device store.
//
// Old values encrypted with the built-in key are opened once for migration and
// written back with the device key. A config from another device names a
// device key this machine does not have: the value stays unreadable, the
// affected setting is cleared so the UI asks for it again, and a notice says
// which settings need it.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// secretStoreKeySize is the AES-256 key size.
	secretStoreKeySize = 32

	// secretStoreKeyEnv names an explicit key file. It exists for scripted
	// installs and tests; normal users never need it.
	secretStoreKeyEnv = "JUKAHUB_SECRET_KEY_FILE"

	// secretStoreMigrationLimit bounds the JSON sweep. The data folder is a
	// handful of small stores, but a card can contain anything, and startup
	// must not walk an arbitrary tree.
	secretStoreMigrationLimit = 400
	// secretStoreMigrationMarker records that the JSON sweep finished with the
	// active device key. The sweep exists to reseal values from the old built-in
	// key once; without this it walked every store on every start.
	secretStoreMigrationMarker = ".secretstore-migrated"
)

// secretStoreMigrationMark is the persisted state. Key is a fingerprint, not
// key material; State is complete or partial so an interrupted sweep is
// terminal instead of repeating forever.
type secretStoreMigrationMark struct {
	Key    string `json:"key"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

const (
	secretStoreMigrationComplete = "complete"
	secretStoreMigrationPartial  = "partial"
)

var (
	cryptoKeyOnce sync.Once
	cryptoKey     []byte

	secretReentryMu    sync.Mutex
	secretReentryNames []string
)

// cryptoKeyInfo is the metadata for the active key. It initializes the lazy
// key on first use; callers that only display key state use this rather than
// touching the package variable directly.
func cryptoKeyInfo() KeyInfo {
	getCryptoKey()
	return currentKeyInfo
}

// resetCryptoKeyForTest forgets the process-wide key so a test can point
// JUKAHUB_SECRET_KEY_FILE at a fresh temporary file. Tests must not run in
// parallel with each other when they use it.
func resetCryptoKeyForTest() {
	cryptoKeyOnce = sync.Once{}
	cryptoKey = nil
	currentKeyInfo = KeyInfo{}
	currentKeyLegacyID = ""
	secretReentryMu.Lock()
	secretReentryNames = nil
	secretReentryMu.Unlock()
}

// loadCryptoKey chooses the active key. The environment variable path is kept
// exactly as it was before SEC-8: a custom key has a fingerprint ID, a
// passphrase is derived with the configured salt, and the built-in key is never
// a fallback for that installation.
func loadCryptoKey() {
	now := time.Now()

	if envKey := os.Getenv("JUKAHUB_CRYPTO_KEY"); envKey != "" {
		if len(envKey) == 64 {
			if key, err := hex.DecodeString(envKey); err == nil && len(key) == secretStoreKeySize {
				cryptoKey = key
				currentKeyInfo = KeyInfo{
					ID:         fmt.Sprintf("env-%x", sha256.Sum256(key))[:12],
					CreatedAt:  now,
					IsDefault:  false,
					IsEnhanced: true,
				}
				currentKeyLegacyID = "env-" + strings.ToLower(envKey[:8])
				logDebug("crypto", "Using encryption key from JUKAHUB_CRYPTO_KEY env var (key ID: %s)", currentKeyInfo.ID)
				return
			}
		}
		cryptoKey = deriveKeyFromSecret([]byte(envKey), encryptionSalt)
		currentKeyInfo = KeyInfo{
			ID:         "env-derived",
			CreatedAt:  now,
			IsDefault:  false,
			IsEnhanced: true,
		}
		logDebug("crypto", "Using derived key from JUKAHUB_CRYPTO_KEY (key ID: %s)", currentKeyInfo.ID)
		return
	}

	key, source, err := loadDeviceSecretKey()
	if err != nil {
		// Availability matters on a read-only card or a locked-down Windows
		// profile. Falling back keeps the app usable, but the posture view
		// and SecurityCheck say plainly that the key is the old built-in one.
		logWarn("crypto", "Device key store is unavailable (%v); using the built-in key", err)
		cryptoKey = deriveKeyFromSecret([]byte(defaultSecretText), encryptionSalt)
		currentKeyInfo = KeyInfo{
			ID:         "default-v3-enhanced",
			CreatedAt:  now,
			IsDefault:  true,
			IsEnhanced: true,
		}
		return
	}

	cryptoKey = key
	currentKeyInfo = KeyInfo{
		ID:         deviceKeyID(key),
		CreatedAt:  now,
		IsDefault:  false,
		IsEnhanced: true,
	}
	logDebug("crypto", "Using device-bound encryption key (%s, key ID: %s)", source, currentKeyInfo.ID)
}

// deviceKeyID is a non-secret fingerprint of a device key. It is embedded in
// every ENC: value so a copied config can name the device that wrote it.
func deviceKeyID(key []byte) string {
	sum := sha256.Sum256(key)
	return "device-" + hex.EncodeToString(sum[:4])
}

// secretStoreKeyPath is where the device key lives. Overrides win, then the
// platform implementation chooses a private location.
func secretStoreKeyPath() (string, error) {
	if path := strings.TrimSpace(os.Getenv(secretStoreKeyEnv)); path != "" {
		return path, nil
	}
	return platformSecretKeyPath()
}

// loadDeviceSecretKey reads or creates the platform key file.
func loadDeviceSecretKey() ([]byte, string, error) {
	path, err := secretStoreKeyPath()
	if err != nil {
		return nil, "", err
	}
	key, created, err := readOrCreateDeviceSecretKey(path)
	if err != nil {
		return nil, "", err
	}
	source := path
	if created {
		source = "created " + path
	}
	return key, source, nil
}

// ensureSecretKeyDir creates a private folder for a key file.
func ensureSecretKeyDir(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// MkdirAll does not tighten an existing folder. The key folder is a
	// private detail, so a folder a copied card left at 0755 is corrected.
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		_ = os.Chmod(dir, 0o700)
	}
	return nil
}

// quarantineDeviceSecretKey moves a key file this process cannot use aside. A
// sealed key copied from another Windows user or machine is unreadable here;
// leaving it in place would make every later start fall back to the built-in
// key, so the next secret could never be device-bound.
func quarantineDeviceSecretKey(path string) error {
	aside := fmt.Sprintf("%s.unreadable-%d", path, time.Now().UnixNano())
	if err := os.Rename(path, aside); err != nil {
		return err
	}
	logWarn("crypto", "A device key from another device or user was moved aside; a new key will be created")
	return nil
}

// writeNewDeviceSecretKey writes a newly generated key without replacing an
// existing one. O_EXCL makes two racing first runs agree on one key instead of
// each sealing its own copy.
func writeNewDeviceSecretKey(path string, key []byte) (bool, error) {
	if err := ensureSecretKeyDir(path); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return false, nil
		}
		return false, err
	}
	_, writeErr := f.Write(key)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if writeErr != nil {
			return false, writeErr
		}
		if syncErr != nil {
			return false, syncErr
		}
		return false, closeErr
	}
	_ = os.Chmod(path, 0o600)
	return true, nil
}

// newRandomSecretKey returns a fresh AES-256 key.
func newRandomSecretKey() ([]byte, error) {
	key := make([]byte, secretStoreKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generating device key: %w", err)
	}
	return key, nil
}

// secretStoreNotice records a setting whose value could not be opened. It is
// intentionally a set of names, never a value.
func secretStoreNotice(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	secretReentryMu.Lock()
	defer secretReentryMu.Unlock()
	for _, existing := range secretReentryNames {
		if existing == name {
			return
		}
	}
	secretReentryNames = append(secretReentryNames, name)
}

// secretReentryMessage words the one-time notice for values a copied config
// brought from another device. It never includes a stored value.
func secretReentryMessage() string {
	secretReentryMu.Lock()
	defer secretReentryMu.Unlock()
	if len(secretReentryNames) == 0 {
		return ""
	}
	names := append([]string(nil), secretReentryNames...)
	secretReentryNames = nil
	if len(names) > 3 {
		return "Some saved secrets were encrypted on another device and could not be opened here. Enter them again in Settings or the relevant account screen."
	}
	return "These saved secrets were encrypted on another device and need entering again: " + strings.Join(names, ", ") + "."
}

// takeSecretReentryNotice returns the pending notice once.
func takeSecretReentryNotice() string {
	return secretReentryMessage()
}

// secretReentryNamesSnapshot is for SecurityCheck without consuming the
// startup notice.
func secretReentryNamesSnapshot() []string {
	secretReentryMu.Lock()
	defer secretReentryMu.Unlock()
	return append([]string(nil), secretReentryNames...)
}

// isEncryptedSecret reports whether a value is an ENC: envelope.
func isEncryptedSecret(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), "ENC:")
}

// encryptedKeyID returns the key ID named by an ENC: value, or "" for the
// legacy ENC:<hex> form.
func encryptedKeyID(value string) string {
	body := strings.TrimPrefix(strings.TrimSpace(value), "ENC:")
	if idx := strings.Index(body, "/"); idx > 0 {
		return body[:idx]
	}
	return ""
}

// reencryptSecret returns value written with the active device key. It reports
// changed=false for a value already written with this key, and ok=false when
// the value cannot be opened. A legacy default-key value is opened through the
// migration fallback and then resealed.
func reencryptSecret(value, name string) (next string, changed, ok bool) {
	if !isEncryptedSecret(value) {
		return value, false, true
	}
	keyID := encryptedKeyID(value)
	if keyID != "" && keyID == cryptoKeyInfo().ID {
		return value, false, true
	}
	plain, err := DecryptString(value)
	if err != nil {
		logWarn("crypto", "Cannot open saved secret %s; it needs entering again", name)
		secretStoreNotice(name)
		return value, false, false
	}
	sealed, err := EncryptAPIToken(plain, name)
	if err != nil {
		logWarn("crypto", "Cannot reseal saved secret %s: %v", name, err)
		secretStoreNotice(name)
		return value, false, false
	}
	return sealed, true, true
}

// secretNameIsSecret decides whether a plaintext config setting should be
// sealed on sight. It deliberately ignores token type switches and URL/host
// settings: "discord_token_type": "bot" is not a credential, and neither is a
// token endpoint.
func secretNameIsSecret(name, value string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || strings.TrimSpace(value) == "" || len(strings.TrimSpace(value)) < 8 {
		return false
	}
	if isPlaceholderSecret(value) {
		return false
	}
	for _, suffix := range []string{
		"_type", "_url", "_uri", "_host", "_endpoint", "_enabled", "_mode",
		"_count", "_id", "_name", "_user", "_username", "_email", "_path",
		"_dir", "_folder", "_file", "_model", "_port", "_timeout", "_interval",
	} {
		if strings.HasSuffix(name, suffix) {
			return false
		}
	}
	// A setting called "token" is ambiguous ("bot"), but a name containing
	// one of these words and holding a long value is a credential in this
	// application's config.
	for _, word := range []string{"api_key", "apikey", "api-key", "access_key", "secret_key", "private_key", "password", "passwd", "token", "secret", "credential"} {
		if strings.Contains(name, word) {
			return true
		}
	}
	return false
}

// builtInSecretKeyID is the ID of the key every copy of JukaHub carries (the
// built-in fallback, crypto.go). A value written with it opens anywhere.
const builtInSecretKeyID = "default-v3-enhanced"

// secretSlotIsCommunityToken reports whether a config name holds the
// community channel's Discord token — the setting the shipped configs carry.
func secretSlotIsCommunityToken(name string) bool {
	return name == "channel_profile.token" || name == "discord_token"
}

// secretIsShippedCommunityToken reports whether value is the community token
// exactly as this build ships it (chat.go's discordShippedCommunityTokenEncrypted).
// Only that value is kept in the built-in-key form; a token the owner saved is
// re-sealed with the device key like every other legacy secret.
func secretIsShippedCommunityToken(value string) bool {
	value = strings.TrimSpace(value)
	if !strings.EqualFold(encryptedKeyID(value), builtInSecretKeyID) {
		return false
	}
	shipped := discordShippedCommunityTokenEncrypted()
	return shipped != "" && strings.EqualFold(value, shipped)
}

// migrateConfigSecrets seals plaintext credentials and rewrites every ENC:
// value that came from the old built-in key or another device. Unreadable
// values are cleared so the UI asks for them instead of showing an ENC: blob;
// the original bytes stay in the atomic backup if this is the same card.
func migrateConfigSecrets(config *Config) bool {
	if config == nil {
		return false
	}
	changed := false
	migrate := func(value, name string, set func(string)) {
		if strings.TrimSpace(value) == "" {
			return
		}
		if isEncryptedSecret(value) {
			// The community channel's token ships with the build, encrypted
			// with the built-in key so every copy can open it. Re-sealing it
			// with the running machine's device key would make the release's
			// own copy unreadable everywhere else (discord_community_test.go),
			// so the shipped value in that slot is left exactly as it is. A
			// token the owner saved is resealed like any other legacy secret.
			if secretSlotIsCommunityToken(name) && secretIsShippedCommunityToken(value) {
				return
			}
			next, didChange, ok := reencryptSecret(value, name)
			if !ok {
				// Leave the ciphertext on a device that cannot open it? No:
				// showing "ENC:..." as a token invites a user to paste it into
				// a form. Clearing it makes the next save record the empty
				// setting, and the notice tells them what to enter.
				set("")
				changed = true
				return
			}
			if didChange {
				set(next)
				changed = true
			}
			return
		}
		if secretNameIsSecret(name, value) {
			if sealed, err := EncryptAPIToken(strings.TrimSpace(value), name); err == nil {
				set(sealed)
				changed = true
			} else {
				logWarn("crypto", "Cannot encrypt plaintext secret %s: %v", name, err)
			}
		}
	}

	migrate(config.ChannelProfile.Token, "channel_profile.token", func(v string) {
		config.ChannelProfile.Token = v
	})
	if config.Variables.Custom != nil {
		for name, raw := range config.Variables.Custom {
			value, ok := raw.(string)
			if !ok {
				continue
			}
			migrate(value, name, func(v string) {
				config.Variables.Custom[name] = v
			})
		}
	}

	// Discord user (self-bot) tokens are not supported. Normalize old configs
	// to a bot token and support an explicit OAuth bearer token; anything else
	// means bot, which is the safe default.
	if raw, ok := config.Variables.Custom["discord_token_type"]; ok {
		if value, isString := raw.(string); isString {
			normalized := normalizeDiscordTokenType(value)
			if !strings.EqualFold(strings.TrimSpace(value), normalized) {
				config.Variables.Custom["discord_token_type"] = normalized
				changed = true
			}
		}
	}
	return changed
}

// normalizeDiscordTokenType accepts only bot and OAuth bearer tokens. A saved
// "user" setting becomes the bot default, because a self-bot token violates
// Discord's terms and is not a supported credential.
func normalizeDiscordTokenType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "bearer", "oauth", "oauth2":
		return "bearer"
	default:
		return "bot"
	}
}

// migrateJSONSecretStrings walks a decoded JSON document and reseals every ENC:
// string. It returns whether the document changed and whether any value could
// not be opened. It never logs a value.
func migrateJSONSecretStrings(v interface{}, label string) (interface{}, bool, bool) {
	switch value := v.(type) {
	case string:
		if !isEncryptedSecret(value) {
			return value, false, false
		}
		next, changed, ok := reencryptSecret(value, label)
		return next, changed, !ok
	case map[string]interface{}:
		changedAny, unreadable := false, false
		for key, item := range value {
			next, changed, bad := migrateJSONSecretStrings(item, label+"."+key)
			if changed {
				value[key] = next
				changedAny = true
			}
			if bad {
				unreadable = true
			}
		}
		return value, changedAny, unreadable
	case []interface{}:
		changedAny, unreadable := false, false
		for i, item := range value {
			next, changed, bad := migrateJSONSecretStrings(item, label)
			if changed {
				value[i] = next
				changedAny = true
			}
			if bad {
				unreadable = true
			}
		}
		return value, changedAny, unreadable
	default:
		return v, false, false
	}
}

// secretStoreReadFile is a test seam for a store that cannot be read. Tests on
// Windows cannot rely on file permissions to produce a read error.
var secretStoreReadFile = os.ReadFile

// migrateSecretJSONFile reseals the ENC: values in one JSON store. Writes go
// through AtomicWrite, so a power cut cannot leave a half-written store.
func migrateSecretJSONFile(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("not a regular file")
	}
	if info.Size() > 4<<20 {
		return false, fmt.Errorf("store is %d bytes, over the %d-byte migration limit", info.Size(), 4<<20)
	}
	data, err := secretStoreReadFile(path)
	if err != nil {
		return false, err
	}
	var doc interface{}
	if err := json.Unmarshal(data, &doc); err != nil {
		return false, fmt.Errorf("damaged JSON: %w", err)
	}
	next, changed, unreadable := migrateJSONSecretStrings(doc, filepath.Base(path))
	if unreadable {
		secretStoreNotice(filepath.Base(path))
	}
	if !changed {
		return false, nil
	}
	out, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return false, err
	}
	out = append(out, '\n')
	// The sweep now runs beside the app instead of on its frame loop, so a
	// save can land between the read above and this write. Putting the copy
	// read a moment ago back would lose that save: a file whose size or
	// modification time changed is left for its own save path, since the app
	// only writes values with the key it holds now.
	if now, err := os.Stat(path); err != nil || now.Size() != info.Size() || !now.ModTime().Equal(info.ModTime()) {
		return false, nil
	}
	if err := AtomicWrite(path, out, info.Mode().Perm()); err != nil {
		return false, err
	}
	return true, nil
}

// migrateSecretJSONTrees reseals known JSON stores under roots. The config
// itself is handled separately because it is a typed document; skipPath avoids
// touching it twice. complete is false when the walk hit the file limit, an
// unreadable/damaged store or a read/write error; reason names the first such
// stop so the caller can record a terminal partial state.
func migrateSecretJSONTrees(roots []string, skipPath string) (changed int, complete bool, reason string) {
	seenRoots := map[string]bool{}
	seenFiles := map[string]bool{}
	files := 0
	complete = true
	stop := func(why string) {
		complete = false
		if reason == "" {
			reason = why
		}
	}
	absSkip, _ := filepath.Abs(skipPath)
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil || seenRoots[abs] {
			continue
		}
		seenRoots[abs] = true
		if err := filepath.WalkDir(abs, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				stop(filepath.Base(path) + ": " + walkErr.Error())
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				// The root itself is always walked: a card can install the hub in a
				// folder whose name is in the skip list.
				skip := path != abs && secretStoreSweepSkip[strings.ToLower(name)]
				if name == ".git" || name == "node_modules" || name == "required" || skip {
					return filepath.SkipDir
				}
				return nil
			}
			if files >= secretStoreMigrationLimit {
				stop(fmt.Sprintf("file limit (%d)", secretStoreMigrationLimit))
				return filepath.SkipAll
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if !strings.EqualFold(filepath.Ext(path), ".json") {
				return nil
			}
			absPath, _ := filepath.Abs(path)
			if absPath == absSkip || seenFiles[absPath] {
				return nil
			}
			seenFiles[absPath] = true
			files++
			didChange, err := migrateSecretJSONFile(path)
			if err != nil {
				stop(filepath.Base(path) + ": " + err.Error())
				logWarn("crypto", "Could not migrate secrets in %s: %v", filepath.Base(path), err)
			}
			if didChange {
				changed++
			}
			return nil
		}); err != nil {
			stop(err.Error())
		}
	}
	return changed, complete, reason
}

// migrateSecretJSONDirect checks only the JSON files directly in root, not
// subdirectories. It covers jukauser.json and the other top-level user stores
// without walking an app's package, theme and browser trees.
func migrateSecretJSONDirect(root, skipPath string) (changed int, complete bool, reason string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, false, root + ": " + err.Error()
	}
	complete = true
	stop := func(why string) {
		complete = false
		if reason == "" {
			reason = why
		}
	}
	absSkip, _ := filepath.Abs(skipPath)
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		abs, _ := filepath.Abs(path)
		if abs == absSkip {
			continue
		}
		didChange, err := migrateSecretJSONFile(path)
		if err != nil {
			stop(entry.Name() + ": " + err.Error())
			logWarn("crypto", "Could not migrate secrets in %s: %v", entry.Name(), err)
		}
		if didChange {
			changed++
		}
	}
	return changed, complete, reason
}

// secretStoreMigrationMarkerPath is where the finished-sweep mark lives. It is
// in the data folder (never in a theme or the working folder's asset tree), and
// "" when there is nowhere safe to put it.
func secretStoreMigrationMarkerPath() string {
	if dir, err := P().DataDir(); err == nil && strings.TrimSpace(dir) != "" {
		return filepath.Join(dir, secretStoreMigrationMarker)
	}
	if cwd, err := os.Getwd(); err == nil && strings.TrimSpace(cwd) != "" {
		return filepath.Join(cwd, secretStoreMigrationMarker)
	}
	return ""
}

// secretStoreMigrationStateAt reports whether path carries a terminal mark for
// keyID. A mark from another key is ignored: that key change is exactly when
// the stores have to be swept again. complete is false for a partial sweep, but
// ok is still true because the sweep must not repeat forever.
func secretStoreMigrationStateAt(path, keyID string) (complete bool, reason string, ok bool) {
	if path == "" || keyID == "" {
		return false, "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, "", false
	}
	var mark secretStoreMigrationMark
	if err := json.Unmarshal(data, &mark); err != nil {
		return false, "", false
	}
	if mark.Key != keyID {
		return false, "", false
	}
	switch mark.State {
	case secretStoreMigrationComplete:
		return true, "", true
	case secretStoreMigrationPartial:
		return false, mark.Reason, true
	default:
		return false, "", false
	}
}

func secretStoreMigrationDoneAt(path, keyID string) bool {
	_, _, ok := secretStoreMigrationStateAt(path, keyID)
	return ok
}

// markSecretStoreMigrationAt persists only the key fingerprint and a short
// reason. It never contains a secret, ciphertext or the key itself.
func markSecretStoreMigrationAt(path, keyID string, complete bool, reason string) error {
	if path == "" || keyID == "" {
		return nil
	}
	mark := secretStoreMigrationMark{Key: keyID, State: secretStoreMigrationPartial, Reason: reason}
	if complete {
		mark.State = secretStoreMigrationComplete
		mark.Reason = ""
	}
	data, err := json.Marshal(mark)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return AtomicWrite(path, data, 0o600)
}

func markSecretStoreMigrationDoneAt(path, keyID string) error {
	return markSecretStoreMigrationAt(path, keyID, true, "")
}

// migrateStoredSecretsAtStartup is the one-time startup pass. It writes the
// config only when a value changed. The data-folder sweep is queued for after
// the first frame: it is potentially unbounded, and on the first boot after an
// upgrade it must not delay showing Home. Later starts skip it after a
// complete or partial mark for the active key; the config is still checked on
// every start because it is a single typed file and can be copied or edited.
func migrateStoredSecretsAtStartup(config *Config, configPath string) {
	// Create/open the device key even on a fresh install with no secrets yet.
	// Waiting until the first secret would make a copy of the empty config
	// look harmless and postpone the first-run failure to a later save.
	_ = getCryptoKey()
	keyID := deviceKeyID(cryptoKey)
	migrateConfigSecretsAt(config, configPath)
	marker := secretStoreMigrationMarkerPath()
	if complete, reason, ok := secretStoreMigrationStateAt(marker, keyID); ok {
		if !complete {
			logWarn("crypto", "Secret-store sweep previously stopped: %s; not retrying every start", reason)
		}
		return
	}
	var treeRoots, directRoots []string
	hasDataDir := false
	if dir, err := P().DataDir(); err == nil && dir != "" {
		treeRoots = append(treeRoots, dir)
		hasDataDir = true
	}
	if cwd, err := os.Getwd(); err == nil {
		if hasDataDir {
			directRoots = append(directRoots, cwd)
		} else {
			treeRoots = append(treeRoots, cwd)
		}
	}
	if len(treeRoots) == 0 && len(directRoots) == 0 {
		return
	}
	deferStartupTask("secret-store-migration", func() {
		queueSecretStoreMigration(configPath, keyID, treeRoots, directRoots)
	})
}

// secretStoreMigrationRuns counts the queued sweep, so its test can wait for
// the goroutine before it restores the platform and the working folder.
var secretStoreMigrationRuns sync.WaitGroup

// secretStoreSweepSkip names folders under the data folder that hold no live
// secret store: the Android runtime, caches, downloaded archives and save
// snapshots. They can be the bulk of the card (the first sweep spent 26 s
// inside one, JH-33ZQVN), and a save snapshot's manifest is metadata, not a
// store: a damaged one used to stop the sweep with a "damaged JSON" mark,
// which is why the log said the sweep stopped on a manifest.json.
var secretStoreSweepSkip = map[string]bool{
	"androidrt":        true,
	"backups":          true,
	"downloads":        true,
	"medialibrary":     true,
	"music-cache":      true,
	"narrate-cache":    true,
	"ports-shots":      true,
	"ps2-vulkan-probe": true,
	"save-manager":     true,
	"update-cache":     true,
	"voice-cache":      true,
}

// secretStoreSweep is the sweep the queued task starts. A test replaces it to
// hold the sweep open and show that the frame loop keeps running.
var secretStoreSweep = runSecretStoreMigration

// queueSecretStoreMigration starts the sweep on its own goroutine. The walk
// covers the whole data folder, which can hold an Android app's package tree
// and the card's backups: on a real card it took 26 s, and run on the frame
// loop it held the screen for all of it (report JH-33ZQVN). The sweep reads
// only JSON stores and the marker, and the typed config was already checked on
// the main thread, so nothing it does needs that thread.
func queueSecretStoreMigration(configPath, keyID string, treeRoots, directRoots []string) {
	secretStoreMigrationRuns.Add(1)
	go func() {
		defer secretStoreMigrationRuns.Done()
		secretStoreSweep(configPath, keyID, treeRoots, directRoots)
	}()
}

// runSecretStoreMigration is the queued half. It records both a complete and a
// partial terminal state, so a cap hit or a damaged store is examined once,
// logged with its reason, and never turns every later boot into a slow sweep.
func runSecretStoreMigration(configPath, keyID string, treeRoots, directRoots []string) {
	marker := secretStoreMigrationMarkerPath()
	if secretStoreMigrationDoneAt(marker, keyID) {
		return
	}
	changed, complete, reason := migrateSecretStores(nil, configPath, treeRoots, directRoots)
	if changed > 0 {
		logInfo("crypto", "Re-encrypted secrets in %s", pluralizeCount(changed, "stored JSON file", "stored JSON files"))
	}
	if !complete {
		if reason == "" {
			reason = "unspecified"
		}
		logWarn("crypto", "Secret-store sweep stopped: %s; recorded so it is not retried every start", reason)
	}
	if err := markSecretStoreMigrationAt(marker, keyID, complete, reason); err != nil {
		logWarn("crypto", "Could not record the secret-store migration: %v", err)
	}
}

// migrateStoredSecretsAt is the testable half: the caller supplies the roots
// to sweep, so a test never walks the developer's real app data.
func migrateStoredSecretsAt(config *Config, configPath string, roots []string) {
	changed, _, _ := migrateSecretStores(config, configPath, roots, nil)
	if changed > 0 {
		logInfo("crypto", "Re-encrypted secrets in %s", pluralizeCount(changed, "stored JSON file", "stored JSON files"))
	}
}

// migrateSecretStores runs the config migration, then the bounded tree sweep
// and the direct user-store pass. complete is false if any part could not be
// examined; reason names the first stop.
func migrateSecretStores(config *Config, configPath string, treeRoots, directRoots []string) (changed int, complete bool, reason string) {
	migrateConfigSecretsAt(config, configPath)
	complete = true
	for _, root := range directRoots {
		n, ok, why := migrateSecretJSONDirect(root, configPath)
		changed += n
		complete = complete && ok
		if !ok && reason == "" {
			reason = why
		}
	}
	for _, root := range treeRoots {
		n, ok, why := migrateSecretJSONTrees([]string{root}, configPath)
		changed += n
		complete = complete && ok
		if !ok && reason == "" {
			reason = why
		}
	}
	return changed, complete, reason
}

// migrateConfigSecretsAt reseals the design config when one of its values
// changed. Config is not covered by the one-time marker: a copied config can
// contain old values at any time.
func migrateConfigSecretsAt(config *Config, configPath string) {
	if config != nil {
		changed := migrateConfigSecrets(config)
		if changed && !IsXMLConfig(configPath) {
			if data, err := json.MarshalIndent(config, "", "  "); err == nil {
				data = append(data, '\n')
				perm := os.FileMode(0o644)
				if info, statErr := os.Stat(configPath); statErr == nil {
					perm = info.Mode().Perm()
				}
				if err := AtomicWrite(configPath, data, perm); err != nil {
					logWarn("crypto", "Could not save migrated config: %v", err)
				} else {
					logInfo("crypto", "Existing secrets were re-encrypted with this device's key")
				}
			}
		}
	}
}

// legacySecretKeyForTest exposes the old built-in key to the migration tests
// without letting production code call it directly.
func legacySecretKeyForTest() []byte {
	return deriveKeyFromSecret([]byte(defaultSecretText), []byte(defaultSaltText))
}

// secretStoreKeyFileLooksSealed reports whether a key file is opaque (DPAPI) or
// a raw random key. It is used by the platform tests, not at runtime.
func secretStoreKeyFileLooksSealed(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return len(data) > secretStoreKeySize && !json.Valid(data)
}
