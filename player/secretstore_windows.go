//go:build windows

package main

// secretstore_windows.go — DPAPI holds the device key.
//
// The random 32-byte key is sealed with CryptProtectData. Windows will unseal
// it only for the same user on the same machine, so copying %APPDATA%\JukaHub
// (or a whole config) to another PC does not carry a usable key with it.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func platformSecretKeyPath() (string, error) {
	if appData := os.Getenv("APPDATA"); appData != "" {
		return filepath.Join(appData, "JukaHub", "secret.key"), nil
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "JukaHub", "secret.key"), nil
	}
	return "", errors.New("no APPDATA or user config folder for the secret key")
}

func readOrCreateDeviceSecretKey(path string) ([]byte, bool, error) {
	if data, err := os.ReadFile(path); err == nil {
		key, unsealErr := unsealDeviceSecretKey(data)
		if unsealErr == nil {
			return key, false, nil
		}
		if err := quarantineDeviceSecretKey(path); err != nil {
			return nil, false, fmt.Errorf("cannot open the device key: %v (and cannot move it aside: %w)", unsealErr, err)
		}
	} else if !os.IsNotExist(err) {
		return nil, false, err
	}

	key, err := newRandomSecretKey()
	if err != nil {
		return nil, false, err
	}
	sealed, err := sealDeviceSecretKey(key)
	if err != nil {
		return nil, false, err
	}
	created, err := writeNewDeviceSecretKey(path, sealed)
	if err != nil {
		return nil, false, err
	}
	if !created {
		// Another process won the first-run race. Its file is the key.
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, false, readErr
		}
		key, readErr = unsealDeviceSecretKey(data)
		return key, false, readErr
	}
	return key, true, nil
}

func dataBlob(data []byte) windows.DataBlob {
	if len(data) == 0 {
		return windows.DataBlob{}
	}
	return windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
}

func sealDeviceSecretKey(key []byte) ([]byte, error) {
	in := dataBlob(key)
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	sealed := make([]byte, out.Size)
	copy(sealed, unsafe.Slice(out.Data, out.Size))
	return sealed, nil
}

func unsealDeviceSecretKey(sealed []byte) ([]byte, error) {
	in := dataBlob(sealed)
	var out windows.DataBlob
	var description *uint16
	if err := windows.CryptUnprotectData(&in, &description, nil, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	if description != nil {
		defer windows.LocalFree(windows.Handle(unsafe.Pointer(description)))
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	if out.Size < secretStoreKeySize {
		return nil, fmt.Errorf("sealed key is %d bytes, want %d", out.Size, secretStoreKeySize)
	}
	key := make([]byte, out.Size)
	copy(key, unsafe.Slice(out.Data, out.Size))
	return key[:secretStoreKeySize], nil
}
