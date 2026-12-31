//go:build !windows

package main

// secretstore_unix.go — the device key file on Linux and TrimUI.
//
// On the Smart Pro the key is a random 32-byte file with mode 0600 in
// .userdata/jukahub on the card, not in the app's normal data folder: the Files
// screen and the FTP/SFTP shares expose Apps/JukaHub, while .userdata is the
// boot system's own hidden area. The raw key is mixed with /etc/machine-id, so
// copying the card to another unit produces a different AES key even though the
// file traveled with it. On a desktop Linux the same file lives under the
// user's config folder.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func platformSecretKeyPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exeDir := filepath.Dir(exe)

	if card := cardRootForExecutable(exeDir); card != "" {
		return filepath.Join(card, ".userdata", "jukahub", "secret.key"), nil
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "JukaHub", "secret.key"), nil
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".config", "JukaHub", "secret.key"), nil
	}
	return "", errors.New("no user config folder for the secret key")
}

// cardRootForExecutable finds the SD card root above Apps/JukaHub. A desktop
// checkout, including this repository, has no Apps component and stays on the
// normal user config path.
func cardRootForExecutable(exeDir string) string {
	clean := filepath.Clean(exeDir)
	parts := strings.Split(clean, string(filepath.Separator))
	for i := len(parts) - 1; i > 0; i-- {
		if !strings.EqualFold(parts[i], "Apps") {
			continue
		}
		if i == 0 {
			return ""
		}
		root := strings.Join(parts[:i], string(filepath.Separator))
		if root == "" {
			root = string(filepath.Separator)
		}
		// Only a card-like root is accepted. A random "Apps" folder in a
		// home directory is still a normal desktop install.
		if strings.HasPrefix(root, "/mnt/") || strings.HasPrefix(root, "/media/") || strings.HasPrefix(root, "/run/media/") {
			return root
		}
	}
	return ""
}

func readOrCreateDeviceSecretKey(path string) ([]byte, bool, error) {
	if data, err := os.ReadFile(path); err == nil {
		if len(data) == secretStoreKeySize {
			return linuxDeviceKey(data), false, nil
		}
		if err := quarantineDeviceSecretKey(path); err != nil {
			return nil, false, fmt.Errorf("%s holds %d bytes, want %d (and cannot move it aside: %w)", path, len(data), secretStoreKeySize, err)
		}
	} else if !os.IsNotExist(err) {
		return nil, false, err
	}

	raw, err := newRandomSecretKey()
	if err != nil {
		return nil, false, err
	}
	created, err := writeNewDeviceSecretKey(path, raw)
	if err != nil {
		return nil, false, err
	}
	if !created {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, false, readErr
		}
		if len(data) != secretStoreKeySize {
			return nil, false, fmt.Errorf("%s holds %d bytes, want %d", path, len(data), secretStoreKeySize)
		}
		return linuxDeviceKey(data), false, nil
	}
	return linuxDeviceKey(raw), true, nil
}

// linuxDeviceKey mixes the random file with a machine identity. A copied card
// therefore opens its config on the unit that wrote it, and asks for the
// secrets on another one.
func linuxDeviceKey(raw []byte) []byte {
	fingerprint := linuxMachineFingerprint()
	if fingerprint == "" {
		key := make([]byte, len(raw))
		copy(key, raw)
		return key
	}
	return deriveKeyFromSecret(raw, []byte("JukaHub device key v1: "+fingerprint))
}

// linuxMachineFingerprint combines the stable identities the unit offers. A
// stock image can ship the same /etc/machine-id on every card, so the SoC
// serial is included when the kernel exposes one; boot_id is deliberately not
// used because it changes on every boot and would strand every saved secret.
func linuxMachineFingerprint() string {
	var parts []string
	for _, path := range []string{
		"/etc/machine-id",
		"/var/lib/dbus/machine-id",
		"/proc/device-tree/serial-number",
		"/sys/class/socinfo/soc_id",
		"/sys/devices/soc0/serial_number",
		"/sys/devices/soc0/soc_id",
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if value := strings.TrimSpace(strings.Trim(string(data), "\x00")); value != "" {
			parts = append(parts, path+"="+value)
		}
	}
	if cpu, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(cpu), "\n") {
			key, value, ok := strings.Cut(line, ":")
			if ok && strings.EqualFold(strings.TrimSpace(key), "Serial") {
				if value = strings.TrimSpace(value); value != "" {
					parts = append(parts, "cpuinfo.serial="+value)
				}
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}
