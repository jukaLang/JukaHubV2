package main

// themeimage.go — the "Theme from image" Main button. It borrows the Files
// screen like the other in-app pickers: A on a picture makes a theme from it,
// installs it under a safe id and applies it at once. No operating-system file
// dialog is involved, so the same flow works on a handheld and on a PC.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// imageThemeID turns a picture's name into a slug the theme loader accepts.
// A short path hash keeps two pictures with the same name apart without
// making the theme's id unreadable.
func imageThemeID(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) < 2 {
		slug = "image"
	}
	if len(slug) > 30 {
		slug = strings.Trim(slug[:30], "-")
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(path))))
	return slug + "-" + hex.EncodeToString(sum[:])[:6]
}

// installImageTheme generates a theme from a picture, writes it into the
// themes folder and applies it live. The generated file is a normal theme, so
// the gallery, the schedule and a backup treat it like any other pick.
func installImageTheme(config *Config, path string) error {
	if config == nil {
		return errors.New("no configuration is loaded")
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	theme, err := themeFromImageFile(path, name)
	if err != nil {
		return err
	}
	if _, err := theme.toPreset(); err != nil {
		return err
	}
	id := imageThemeID(path)
	if isBuiltinThemeID(id) {
		id = "image-" + id
	}
	data, err := json.MarshalIndent(theme, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		return err
	}
	if err := AtomicWrite(filepath.Join(themeDir, id+".json"), data, 0o644); err != nil {
		return err
	}
	themeUpdateNoteInstalled(id, theme)
	forgetThemePreset(id)
	if _, failed := LoadThemeFiles(themeDir); failed[filepath.Join(themeDir, id+".json")] != nil {
		return failed[filepath.Join(themeDir, id+".json")]
	}
	if _, ok := themePresets[id]; !ok {
		return fmt.Errorf("theme %q did not load", id)
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	applyThemePreset(config, id, true)
	themeScheduleNoteManualPick(config, id)
	return nil
}

var themeImagePick struct {
	active    bool
	homeScene int
	seenFiles bool
	started   time.Time
}

func themeImagePickActive() bool { return themeImagePick.active }

// themeImagePickBegin opens Files with a theme-picking intent. The remembered
// scene lets a cancellation return to Main, not leave the user in Files.
func themeImagePickBegin(c *Config) bool {
	if c == nil || transitionPhase != "none" {
		return false
	}
	idx := sceneIndexExact(c, "FileExplorer")
	if idx < 0 {
		showToast("Files isn't part of this layout", ToastWarn())
		return false
	}
	themeImagePick.active = true
	themeImagePick.homeScene = currentSceneIndex
	themeImagePick.seenFiles = currentSceneIndex == idx
	themeImagePick.started = time.Now()
	feSelectionClear()
	if currentSceneIndex != idx {
		changeSceneTo(c, idx)
	}
	showToast("Choose a picture with A, or X on the focused one", ToastInfo())
	return true
}

func themeImagePickCancel() {
	themeImagePick.active = false
	themeImagePick.seenFiles = false
}

func themeImagePickReturn(c *Config) {
	idx := themeImagePick.homeScene
	if c == nil || idx < 0 || idx >= len(c.Scenes) || idx == currentSceneIndex {
		return
	}
	if n := len(sceneHistory); n > 0 && sceneHistory[n-1] == idx {
		sceneHistory = sceneHistory[:n-1]
		switchScene(c, idx, false)
		if pendingSceneIndex != idx {
			pushSceneHistory(idx)
		}
		return
	}
	changeSceneTo(c, idx)
}

func themeImagePickBack(c *Config) bool {
	if !themeImagePick.active {
		return false
	}
	if transitionPhase != "none" {
		return true
	}
	themeImagePickCancel()
	feSelectionClear()
	PlayBackSound()
	themeImagePickReturn(c)
	return true
}

func themeImagePickTick(c *Config) {
	if !themeImagePick.active {
		return
	}
	if feSceneActive(c) {
		themeImagePick.seenFiles = true
		return
	}
	if themeImagePick.seenFiles || time.Since(themeImagePick.started) > 3*time.Second {
		themeImagePickCancel()
	}
}

// themeImagePickChoose accepts only a regular image file that Files can see.
// A forged list row cannot turn into a path outside the active root.
func themeImagePickChoose(c *Config, path string) bool {
	if !themeImagePick.active || c == nil {
		return false
	}
	if transitionPhase != "none" {
		return true
	}
	resolved, err := regularFileWithin(feRoot(c), path)
	if err != nil || !isImageExtension(strings.ToLower(filepath.Ext(resolved))) {
		showToast("Choose an image file", ToastInfo())
		return true
	}
	if err := installImageTheme(c, resolved); err != nil {
		showToast("Could not make a theme: "+filesFriendlyError(err), ToastWarn())
		return true
	}
	themeImagePickCancel()
	feSelectionClear()
	themeImagePickReturn(c)
	return true
}

func themeImagePickFromFiles(c *Config, entry FileEntry) bool {
	if !themeImagePick.active || entry.IsDir || entry.Name == ".." {
		return false
	}
	return themeImagePickChoose(c, entry.Path)
}

func themeImagePickFocused(c *Config) bool {
	if !themeImagePick.active {
		return false
	}
	if filesNav.atLocations {
		showToast("Open a location, then choose a picture", ToastInfo())
		return true
	}
	if entry, ok := feFocusEntry(c); ok && entry.Name != ".." {
		return themeImagePickChoose(c, entry.Path)
	}
	return themeImagePickChoose(c, feCurrentPath(c))
}
