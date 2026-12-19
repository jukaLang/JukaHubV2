package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"time"
)

// Key metadata for tracking encryption key versions
type KeyInfo struct {
	ID         string
	CreatedAt  time.Time
	IsDefault  bool
	IsEnhanced bool // Enhanced encryption uses per-value salts
}

// Global key info (set when the lazy key is first used)
var currentKeyInfo KeyInfo

// currentKeyLegacyID is the ID values written before 2026-11-17 carry for the
// same 64-hex JUKAHUB_CRYPTO_KEY ("env-" + its first 8 hex characters). It is
// only compared, never logged: it holds key material.
var currentKeyLegacyID string

// Default key material. These literals are intentionally public: every copy of
// the binary derives the same key, which is what lets a config encrypted on a
// PC decrypt on the handheld. They are obfuscation, not a security boundary.
const (
	defaultSecretText = "JukaHub-Secure-Encryption-Key-2024-v2"

	defaultSaltText = "JukaHub-Salt-2024-Secure-Enhancement-v3"
)

// encryptionSalt is a global salt used for key derivation (not per-value)
// This adds an extra layer of protection against precomputed attacks
var encryptionSalt = func() []byte {
	// Try to load salt from environment
	if envSalt := os.Getenv("JUKAHUB_CRYPTO_SALT"); envSalt != "" {
		if salt, err := hex.DecodeString(envSalt); err == nil && len(salt) >= 16 {
			logDebug("crypto", "Using custom crypto salt (len=%d)", len(salt))
			return salt
		}
	}
	// Default: use a built-in salt (NOT ideal for production, set JUKAHUB_CRYPTO_SALT)
	defaultSalt := []byte(defaultSaltText)
	if len(defaultSalt) > 32 {
		defaultSalt = defaultSalt[:32]
	}
	for len(defaultSalt) < 32 {
		defaultSalt = append(defaultSalt, 0)
	}
	logDebug("crypto", "Using built-in crypto salt (set JUKAHUB_CRYPTO_SALT for production)")
	return defaultSalt
}()

// deriveKeyFromSecret derives a 32-byte AES key from a secret using HKDF-like expansion.
// This is more secure than simple padding/truncation.
func deriveKeyFromSecret(secret, salt []byte) []byte {
	// Use HMAC-SHA256 as a KDF (similar to HKDF-Extract)
	mac := hmac.New(sha256.New, salt)
	mac.Write(secret)
	hmacResult := mac.Sum(nil)

	// If we need more than 32 bytes, do another iteration
	if len(hmacResult) >= 32 {
		return hmacResult[:32]
	}

	// Expand further if needed (HKDF-Expand style)
	key := make([]byte, 32)
	copy(key, hmacResult)
	for i := len(hmacResult); i < 32; i++ {
		mac := hmac.New(sha256.New, salt)
		mac.Write(hmacResult)
		mac.Write([]byte{byte(i)})
		hmacResult = mac.Sum(nil)
		copy(key[i:], hmacResult)
	}
	return key
}

// legacyDecryptionKeys returns keys that earlier builds used for the same key
// ID ("default-v3-enhanced"). The salt literal used to be fed to the KDF
// untrimmed; a later change normalised it to 32 bytes, which silently changed
// the derived key. Configs written by the older builds therefore fail with a
// bare "message authentication failed" even though the value is intact, so
// decryption retries with the original derivation.
//
// Custom key material (JUKAHUB_CRYPTO_KEY / JUKAHUB_CRYPTO_SALT) is never
// guessed: those values can only come from the user who set them.
func legacyDecryptionKeys() [][]byte {
	if os.Getenv("JUKAHUB_CRYPTO_KEY") != "" || os.Getenv("JUKAHUB_CRYPTO_SALT") != "" {
		return nil
	}
	return [][]byte{deriveKeyFromSecret([]byte(defaultSecretText), []byte(defaultSaltText))}
}

//

// getCryptoKey returns the player's encryption key, loading the device store
// on first use. Defined in secretstore.go's loadCryptoKey.
func getCryptoKey() []byte {
	cryptoKeyOnce.Do(loadCryptoKey)
	return cryptoKey
}

// zeroizeKey securely clears the key from memory when the program exits.
// This is a best-effort measure; Go's garbage collector may have copies.
func zeroizeKey() {
	// Create a copy to zeroize (the original cryptoKey will remain until GC)
	keyCopy := make([]byte, len(cryptoKey))
	copy(keyCopy, cryptoKey)
	for i := range keyCopy {
		keyCopy[i] = 0
	}
}

// Register deferred key zeroization on program exit.
func init() {
	// Best-effort cleanup on exit
	Cleanup = append(Cleanup, zeroizeKey)
}

// EncryptString encrypts any plaintext string using AES-GCM with per-value nonce.
// Returns format: ENC:<keyID>/<hex(nonce+ciphertext)>
// Each encryption produces a unique ciphertext even for the same plaintext.
func EncryptString(plaintext string) (string, error) {
	key := getCryptoKey()
	return EncryptStringWithKey(plaintext, key, cryptoKeyInfo().ID)
}

// EncryptStringWithKey encrypts plaintext with a specific key and key ID.
// This is useful for testing or key migration scenarios.
func EncryptStringWithKey(plaintext string, key []byte, keyID string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	// Format: ENC:<keyID>/<hex(nonce+ciphertext)>
	// The nonce is prepended to ciphertext and both are hex-encoded
	return fmt.Sprintf("ENC:%s/%s", keyID, hex.EncodeToString(ciphertext)), nil
}

// DecryptString decrypts an ENC:<hex> value back to plaintext.
// If the value doesn't start with "ENC:", it's returned as-is (legacy plain text).
// Supports both old format (ENC:<hex>) and new format (ENC:<keyID>/<hex>).
// The old built-in key is tried only for values that name the old key ID (or
// use the old prefix): a value written by another device's device key must not
// silently fall back to a key compiled into every copy of the app.
func DecryptString(token string) (string, error) {
	if token == "" {
		return "", nil
	}
	if !strings.HasPrefix(token, "ENC:") {
		return token, nil
	}

	cipherData := strings.TrimPrefix(token, "ENC:")
	keyID := ""
	cipherHex := cipherData
	legacyFormat := true

	// Parse new format: ENC:<keyID>/<hex>
	if idx := strings.Index(cipherData, "/"); idx > 0 {
		keyID = cipherData[:idx]
		cipherHex = cipherData[idx+1:]
		legacyFormat = false
	}

	data, err := hex.DecodeString(cipherHex)
	if err != nil {
		return "", fmt.Errorf("invalid encrypted token format: %w", err)
	}
	plaintext, err := decryptData(data, legacyKeyMayOpen(keyID, legacyFormat))
	if err != nil {
		if hint := keyMismatchHint(keyID); hint != "" {
			return "", fmt.Errorf("decryption failed: %s", hint)
		}
		if legacyFormat {
			return "", fmt.Errorf("decryption failed (legacy format): %w", err)
		}
		return "", fmt.Errorf("decryption failed: %w", err)
	}
	return string(plaintext), nil
}

// keyMismatchHint explains a decryption failure when the value names a key the
// running build is not using. Without it, a wrong JUKAHUB_CRYPTO_KEY looks like
// corrupted data and sends people looking for the wrong problem.
func keyMismatchHint(keyID string) string {
	info := cryptoKeyInfo()
	if keyID == "" || keyID == info.ID ||
		(currentKeyLegacyID != "" && strings.EqualFold(keyID, currentKeyLegacyID)) {
		return ""
	}
	if strings.HasPrefix(keyID, "device-") {
		return fmt.Sprintf("value was encrypted on another device (key %q); this device uses %q, so enter the secret again here", keyID, info.ID)
	}
	return fmt.Sprintf("value was encrypted with key %q but this build uses %q; start the app with the JUKAHUB_CRYPTO_KEY (and salt) that created it", keyID, info.ID)
}

// legacyKeyMayOpen says whether the old built-in key is allowed to open a
// value. It is only a migration path: values carrying a device key ID are never
// offered to the built-in key, even if the value is corrupt.
func legacyKeyMayOpen(keyID string, legacyFormat bool) bool {
	if keyID == "" || legacyFormat {
		return true
	}
	return strings.EqualFold(keyID, "default-v3-enhanced")
}

// decryptData opens AES-GCM data with the active key and, for a legacy value
// only, with the keys of earlier builds that share the old key ID. Only the
// active key is ever used for encryption.
func decryptData(data []byte, allowLegacy bool) ([]byte, error) {
	plaintext, currentErr := decryptAESGCM(getCryptoKey(), data)
	if currentErr == nil {
		return plaintext, nil
	}
	if allowLegacy {
		for _, key := range legacyDecryptionKeys() {
			if old, err := decryptAESGCM(key, data); err == nil {
				return old, nil
			}
		}
	}
	return nil, currentErr
}

// decryptAESGCM performs AES-GCM decryption with the given key. Errors carry no
// "decryption failed" prefix so callers can add their own context.
func decryptAESGCM(key, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}
	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("cipher: %w", err)
	}
	return plaintext, nil
}

// EncryptAPIToken is a convenience wrapper that logs encryption for audit purposes.
// Use this for API keys, tokens, and other sensitive credentials.
func EncryptAPIToken(plaintext string, keyName string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	encrypted, err := EncryptString(plaintext)
	if err != nil {
		return "", fmt.Errorf("failed to encrypt %s: %w", keyName, err)
	}
	logDebug("crypto", "Encrypted %s", keyName)
	return encrypted, nil
}

// cryptoDecryptWarned holds the keys whose failure to decrypt was logged.
var cryptoDecryptWarned sync.Map

// DecryptAPIToken decrypts and returns an API token, logging failures.
// It distinguishes three outcomes so callers can tell "not encrypted" from
// "decryption failed" instead of collapsing both into an empty string.
func DecryptAPIToken(encrypted string, keyName string) (string, error) {
	if encrypted == "" {
		return "", fmt.Errorf("%s: empty encrypted value", keyName)
	}
	if !strings.HasPrefix(encrypted, "ENC:") {
		return "", fmt.Errorf("%s: value is not encrypted (missing ENC: prefix)", keyName)
	}
	decrypted, err := DecryptString(encrypted)
	if err != nil {
		// Asked again every time the value is read (a minute apart in the
		// 2026-12-18 report, JH-2RTNEY: a card moved to another handheld), so
		// it is said once per key, not once per read.
		if _, seen := cryptoDecryptWarned.LoadOrStore(keyName, true); !seen {
			logWarn("crypto", "Failed to decrypt %s: %v", keyName, err)
		}
		if strings.HasPrefix(err.Error(), "decryption failed") {
			return "", fmt.Errorf("%s: %w", keyName, err)
		}
		return "", fmt.Errorf("%s: decryption failed: %w", keyName, err)
	}
	if decrypted == "" {
		return "", fmt.Errorf("%s: decrypted to empty value", keyName)
	}
	return decrypted, nil
}
