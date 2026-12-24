package main

// plugshare.go — sharing plugins to Supabase and installing plugins other
// people shared (Chat → Plug AI).
//
// Shared plugins live in one Supabase table, community_plugins (see
// plugin_shares.sql): one row per plugin id with its manifest and text files
// as JSON. Sharing packs a plugin folder from plugins/, checks the same size
// limits the local catalogue uses, and upserts it through the public REST key
// the other community features already use. Downloading lists the table,
// shows what a plugin asks for, and installs it only after the user allows it
// — never over an installed plugin, and never with unsafe paths or files.
//
// The sheet pickers (setsheet.go) are modal over Chat, like a message's file
// list: D-pad moves, A chooses, B closes.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// plugShareTimeout bounds one Supabase request.
const plugShareTimeout = 12 * time.Second

// plugShareRecord is one row of community_plugins, and the shape shared
// between the uploader and the downloader.
type plugShareRecord struct {
	ID          string            `json:"id"`
	Title       string            `json:"title,omitempty"`
	Version     string            `json:"version,omitempty"`
	Author      string            `json:"author,omitempty"`
	Description string            `json:"description,omitempty"`
	Permissions []string          `json:"permissions"`
	Manifest    json.RawMessage   `json:"manifest,omitempty"`
	Files       map[string]string `json:"files,omitempty"`
	UpdatedAt   string            `json:"updated_at,omitempty"`
}

// plugSharePlan is what installing one shared plugin will do.
type plugSharePlan struct {
	Info        PluginInfo
	Permissions []string
}

// ── Supabase requests ────────────────────────────────────────────────────

// plugShareError shortens a Supabase error and adds the setup hint when the
// table has not been created yet.
func plugShareError(err error) string {
	if err == nil {
		return ""
	}
	msg := firstLine(err.Error())
	low := strings.ToLower(msg)
	if strings.Contains(low, "community_plugins") &&
		(strings.Contains(low, "does not exist") || strings.Contains(low, "find the table") || strings.Contains(low, "schema cache")) {
		msg += " — run player/plugin_shares.sql in the Supabase SQL editor"
	}
	return msg
}

// plugShareRequest sends one Supabase REST request and decodes the answer
// into out when it is not nil.
func plugShareRequest(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, gameStatsSupabaseBase+path, reader)
	if err != nil {
		return err
	}
	gameStatsSupabaseHeaders(req)
	if method == "POST" {
		req.Header.Set("Prefer", "resolution=merge-duplicates,return=minimal")
	}
	client := &http.Client{Timeout: plugShareTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(data))
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &e) == nil && e.Message != "" {
			msg = e.Message
		}
		if msg == "" {
			msg = fmt.Sprintf("status %d", resp.StatusCode)
		}
		return errors.New(msg)
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return err
		}
	}
	return nil
}

// plugShareList lists the shared plugins, newest first.
func plugShareList(ctx context.Context) ([]plugShareRecord, error) {
	var out []plugShareRecord
	err := plugShareRequest(ctx, "GET",
		"/rest/v1/community_plugins?select=id,title,version,author,description,permissions,updated_at&order=updated_at.desc&limit=100",
		nil, &out)
	return out, err
}

// plugShareFetch reads one shared plugin with its manifest and files.
func plugShareFetch(ctx context.Context, id string) (plugShareRecord, error) {
	var out []plugShareRecord
	err := plugShareRequest(ctx, "GET",
		"/rest/v1/community_plugins?id=eq."+url.QueryEscape(id)+
			"&select=id,title,version,author,description,permissions,manifest,files,updated_at&limit=1",
		nil, &out)
	if err != nil {
		return plugShareRecord{}, err
	}
	if len(out) == 0 {
		return plugShareRecord{}, errors.New("that plugin is no longer shared")
	}
	return out[0], nil
}

// plugShareUpload stores rec in community_plugins, replacing a row with the
// same plugin id.
func plugShareUpload(ctx context.Context, rec plugShareRecord) error {
	if rec.Permissions == nil {
		rec.Permissions = []string{}
	}
	rec.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return plugShareRequest(ctx, "POST", "/rest/v1/community_plugins", rec, nil)
}

// ── Packing, checking and installing ─────────────────────────────────────

// plugShareInstalled reports whether a plugin folder exists locally.
func plugShareInstalled(id string) bool {
	root := pluginDir
	if root == "" {
		root = "plugins"
	}
	_, err := os.Stat(filepath.Join(root, id, "plugin.json"))
	return err == nil
}

// plugSharePack reads an installed plugin folder into a share record. Only
// regular text files within the share limits are accepted.
func plugSharePack(id string) (plugShareRecord, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !pluginNamePattern().MatchString(id) {
		return plugShareRecord{}, errors.New("not a safe plugin id")
	}
	root := pluginDir
	if root == "" {
		root = "plugins"
	}
	dir := filepath.Join(root, id)
	manifestData, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return plugShareRecord{}, errors.New("the plugin has no readable plugin.json")
	}
	if len(manifestData) > plugAIFileMax {
		return plugShareRecord{}, errors.New("plugin.json is too large to share")
	}
	var info PluginInfo
	if err := json.Unmarshal(manifestData, &info); err != nil {
		return plugShareRecord{}, errors.New("plugin.json is not valid JSON")
	}
	if problem := plugSchemaProblem(info.SchemaVersion); problem != "" {
		return plugShareRecord{}, errors.New(problem)
	}
	if info.SDKVersion > 0 {
		return plugShareRecord{}, errors.New("Go SDK plugins cannot be shared")
	}
	entry := plugAIEntryPath(plugManifestEntry(info))
	if entry == "" {
		return plugShareRecord{}, errors.New("the manifest names no entry script")
	}
	perms, unknown := plugPermsDeclared(info)
	if len(unknown) > 0 {
		return plugShareRecord{}, fmt.Errorf("it asks for an unknown permission %q", unknown[0])
	}
	if perms == nil {
		perms = []string{}
	}
	rec := plugShareRecord{
		ID:          id,
		Title:       plugTitle(id, info.Title),
		Version:     strings.TrimSpace(info.Version),
		Author:      strings.TrimSpace(info.Author),
		Description: strings.TrimSpace(info.Description),
		Permissions: perms,
		Manifest:    append(json.RawMessage(nil), manifestData...),
		Files:       map[string]string{},
	}
	count, total := 0, 0
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("skipping %s: not a regular file", relSlash)
		}
		if relSlash == "plugin.json" {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Size() > plugAIFileMax {
			return fmt.Errorf("%s is larger than %d KB", relSlash, plugAIFileMax/1024)
		}
		count++
		if count > plugAIMaxFiles {
			return fmt.Errorf("too many files (at most %d)", plugAIMaxFiles)
		}
		total += int(fi.Size())
		if total > plugAITotalMax {
			return fmt.Errorf("the plugin is larger than %d KB", plugAITotalMax/1024)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
			return fmt.Errorf("%s is not a text file", relSlash)
		}
		rec.Files[relSlash] = string(b)
		return nil
	})
	if err != nil {
		return plugShareRecord{}, err
	}
	files, err := plugAICleanFiles(entry, rec.Files)
	if err != nil {
		return plugShareRecord{}, err
	}
	rec.Files = files
	return rec, nil
}

// plugShareInspect checks a shared record before it is installed. Pure.
func plugShareInspect(rec plugShareRecord) (plugSharePlan, error) {
	id := strings.ToLower(strings.TrimSpace(rec.ID))
	if !pluginNamePattern().MatchString(id) {
		return plugSharePlan{}, errors.New("not a safe plugin id")
	}
	if len(bytes.TrimSpace(rec.Manifest)) == 0 {
		return plugSharePlan{}, errors.New("the shared plugin has no manifest")
	}
	if len(rec.Manifest) > plugAIFileMax {
		return plugSharePlan{}, errors.New("plugin.json is too large to install")
	}
	var info PluginInfo
	if err := json.Unmarshal(rec.Manifest, &info); err != nil {
		return plugSharePlan{}, errors.New("plugin.json is not valid JSON")
	}
	if problem := plugSchemaProblem(info.SchemaVersion); problem != "" {
		return plugSharePlan{}, errors.New(problem)
	}
	if info.SDKVersion > 0 {
		return plugSharePlan{}, errors.New("Go SDK plugins cannot be installed from sharing")
	}
	entry := plugAIEntryPath(plugManifestEntry(info))
	if entry == "" {
		return plugSharePlan{}, errors.New("the manifest names no entry script")
	}
	if _, err := plugAICleanFiles(entry, rec.Files); err != nil {
		return plugSharePlan{}, err
	}
	perms, unknown := plugPermsDeclared(info)
	if len(unknown) > 0 {
		return plugSharePlan{}, fmt.Errorf("it asks for an unknown permission %q", unknown[0])
	}
	info.Name = id
	info.Entry = entry
	info.Entrypoint = ""
	return plugSharePlan{Info: info, Permissions: perms}, nil
}

// plugShareInstall writes a shared record into plugins/<id>. It never
// overwrites an installed plugin and removes a half-written folder on error.
func plugShareInstall(rec plugShareRecord) (PluginInfo, error) {
	plan, err := plugShareInspect(rec)
	if err != nil {
		return PluginInfo{}, err
	}
	id := plan.Info.Name
	root := pluginDir
	if root == "" {
		root = "plugins"
	}
	dest := filepath.Join(root, id)
	if _, err := os.Stat(dest); err == nil {
		return PluginInfo{}, errors.New("that plugin is already installed")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return PluginInfo{}, err
	}
	if err := os.Mkdir(dest, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return PluginInfo{}, errors.New("that plugin is already installed")
		}
		return PluginInfo{}, err
	}
	cleanup := func(err error) (PluginInfo, error) {
		_ = os.RemoveAll(dest)
		return PluginInfo{}, err
	}
	if err := os.WriteFile(filepath.Join(dest, "plugin.json"), rec.Manifest, 0o644); err != nil {
		return cleanup(err)
	}
	names := make([]string, 0, len(rec.Files))
	for name := range rec.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		target := filepath.Join(dest, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return cleanup(err)
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(strings.ToLower(name), ".sh") {
			mode = 0o755
		}
		if err := os.WriteFile(target, []byte(rec.Files[name]), mode); err != nil {
			return cleanup(err)
		}
	}
	return plan.Info, nil
}

// ── The sheet UI ─────────────────────────────────────────────────────────

// chatPlugSheet is the modal picker for Plug AI's Share and Download actions;
// chatprofile.go routes its keys, pad and clicks while it is open.
var chatPlugSheet setSheetState

// plugShareDownloadList backs the Download sheet's option values.
var plugShareDownloadList []plugShareRecord

// plugSharePermsNote is the one-line permission summary shown on a card.
func plugSharePermsNote(perms []string) string {
	if len(perms) == 0 {
		return "asks for no permissions"
	}
	return "permissions: " + strings.Join(perms, ", ")
}

// plugShareOpenMenu is the Plug AI tab's own action (Y): both Share and
// Download in one picker, so they stay reachable even when the tab strip has
// no room for the chips.
func plugShareOpenMenu() {
	chatStopInlineTyping()
	setSheetOpen(&chatPlugSheet, "Plug AI", "Make, share and install plugins", []setOption{
		{Value: "share", Label: "Share a plugin", Note: "Upload one of your installed plugins to Supabase"},
		{Value: "download", Label: "Download plugins", Note: "Browse plugins other people shared on Supabase"},
	}, "", func(value string) {
		switch value {
		case "share":
			plugShareOpenShare()
		case "download":
			plugShareOpenDownload()
		}
	})
}

// plugShareOpenShare lists the installed plugins to upload.
func plugShareOpenShare() {
	chatStopInlineTyping()
	if !IsOnline() && !netReconnecting() {
		showToast("Connect to the internet to share plugins", ToastInfo())
		return
	}
	entries := plugCatalogEntries()
	if len(entries) == 0 {
		showToast("No plugins installed to share", ToastInfo())
		return
	}
	options := make([]setOption, 0, len(entries))
	for _, e := range entries {
		label := e.Title
		if e.Version != "" {
			label += " v" + e.Version
		}
		note := e.Name
		if e.Author != "" {
			note += " · " + e.Author
		}
		options = append(options, setOption{Value: e.Name, Label: label, Note: note})
	}
	setSheetOpen(&chatPlugSheet, "Share a plugin", "Uploads it to the community on Supabase", options, "", func(value string) {
		plugShareConfirm(value)
	})
}

// plugShareConfirm asks before a plugin is uploaded.
func plugShareConfirm(id string) {
	title := plugTitle(id, "")
	if e, ok := plugEntryNamed(id); ok {
		title = e.Title
	}
	options := []setOption{
		{Value: "yes", Label: "Share " + title, Note: "Anyone can download it from Plug AI → Download plugins"},
		{Value: "no", Label: "Cancel", Note: "Uploads nothing"},
	}
	setSheetOpen(&chatPlugSheet, "Share "+title+"?", "The plugin's files go to Supabase", options, "no", func(value string) {
		if value == "yes" {
			plugShareStart(id)
		}
	})
}

// plugShareStart packs and uploads one plugin on a goroutine.
func plugShareStart(id string) {
	ShowToast("Sharing "+id+"…", ToastKindInfo)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), plugShareTimeout*2)
		defer cancel()
		rec, err := plugSharePack(id)
		if err == nil {
			err = plugShareUpload(ctx, rec)
		}
		plugMainPost(func() {
			if err != nil {
				msg := plugShareError(err)
				plugAIAppendAnswer("Could not share " + id + ": " + msg)
				ShowToast("Could not share "+id, ToastKindWarning)
				return
			}
			plugAIAppendAnswer(fmt.Sprintf("Shared \"%s\" (%s) to the community. Other people can install it from Plug AI → Download plugins.", rec.Title, rec.ID))
			ShowToast("Shared "+rec.Title, ToastKindSuccess)
		})
	}()
}

// plugShareOpenDownload lists the plugins shared on Supabase.
func plugShareOpenDownload() {
	chatStopInlineTyping()
	if !IsOnline() && !netReconnecting() {
		showToast("Connect to the internet to download plugins", ToastInfo())
		return
	}
	plugShareDownloadList = nil
	setSheetOpen(&chatPlugSheet, "Download plugins", "Community plugins shared on Supabase", []setOption{
		{Value: "__loading__", Label: "Loading…", Note: "Checking the community"},
	}, "", func(string) {})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), plugShareTimeout)
		defer cancel()
		recs, err := plugShareList(ctx)
		plugMainPost(func() { plugShareShowDownload(recs, err) })
	}()
}

// plugShareShowDownload fills the Download sheet with the fetched list.
func plugShareShowDownload(recs []plugShareRecord, err error) {
	if !chatPlugSheet.open {
		return
	}
	chatPlugSheet.scroll = 0
	chatPlugSheet.cursor = 0
	chatPlugSheet.current = ""
	if err != nil {
		chatPlugSheet.options = []setOption{{Value: "__close__", Label: "Close", Note: "Could not load: " + plugShareError(err)}}
		chatPlugSheet.choose = func(string) {}
		return
	}
	valid := make([]plugShareRecord, 0, len(recs))
	options := make([]setOption, 0, len(recs))
	for _, r := range recs {
		id := strings.ToLower(strings.TrimSpace(r.ID))
		if !pluginNamePattern().MatchString(id) {
			continue
		}
		r.ID = id
		title := strings.TrimSpace(r.Title)
		if title == "" {
			title = plugTitle(id, "")
		}
		label := title
		if v := strings.TrimSpace(r.Version); v != "" {
			label += " v" + v
		}
		note := ""
		if a := strings.TrimSpace(r.Author); a != "" {
			note = "by " + a + " · "
		}
		note += plugSharePermsNote(r.Permissions)
		if plugShareInstalled(id) {
			note += " · installed"
		}
		valid = append(valid, r)
		options = append(options, setOption{Value: strconv.Itoa(len(valid) - 1), Label: label, Note: note})
	}
	plugShareDownloadList = valid
	if len(options) == 0 {
		options = []setOption{{Value: "__close__", Label: "No plugins shared yet", Note: "Share one from Plug AI to put it here"}}
	}
	chatPlugSheet.options = options
	chatPlugSheet.choose = plugShareDownloadChosen
}

// plugShareDownloadChosen fetches the chosen plugin into a confirm sheet.
func plugShareDownloadChosen(value string) {
	if value == "__close__" {
		return
	}
	idx, err := strconv.Atoi(value)
	if err != nil || idx < 0 || idx >= len(plugShareDownloadList) {
		return
	}
	rec := plugShareDownloadList[idx]
	title := plugTitle(rec.ID, rec.Title)
	if plugShareInstalled(rec.ID) {
		ShowToast(title+" is already installed", ToastKindInfo)
		return
	}
	plugShareOpenInstall(rec.ID, title)
}

// plugShareOpenInstall fetches one shared plugin and asks the owner to allow
// what it asks for.
func plugShareOpenInstall(id, title string) {
	setSheetOpen(&chatPlugSheet, "Install "+title+"?", "Fetching the plugin from Supabase", []setOption{
		{Value: "__loading__", Label: "Loading…", Note: "Checking its files and permissions"},
	}, "", func(string) {})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), plugShareTimeout)
		defer cancel()
		rec, err := plugShareFetch(ctx, id)
		var plan plugSharePlan
		if err == nil {
			rec.ID = id
			plan, err = plugShareInspect(rec)
		}
		plugMainPost(func() { plugShareShowConfirm(rec, plan, err) })
	}()
}

// plugShareShowConfirm shows the permission consent card for a fetched plugin.
// Cancel holds the focus, so a second A by habit installs nothing.
func plugShareShowConfirm(rec plugShareRecord, plan plugSharePlan, err error) {
	if !chatPlugSheet.open {
		return
	}
	chatPlugSheet.scroll = 0
	title := strings.TrimSpace(rec.Title)
	if title == "" {
		title = plugTitle(rec.ID, "")
	}
	if err != nil {
		chatPlugSheet.options = []setOption{{Value: "__close__", Label: "Close", Note: "Could not install: " + plugShareError(err)}}
		chatPlugSheet.cursor = 0
		chatPlugSheet.choose = func(string) {}
		return
	}
	permsNote := plugSharePermsNote(plan.Permissions)
	if len(plan.Permissions) > 0 {
		permsNote = "asks for " + permsNote
	}
	chatPlugSheet.options = []setOption{
		{Value: "install", Label: "Install and allow", Note: title + " " + permsNote},
		{Value: "cancel", Label: "Cancel", Note: "Installs nothing. Plugins run with JukaHub's permissions and are not sandboxed."},
	}
	chatPlugSheet.current = "cancel"
	chatPlugSheet.cursor = 1
	chatPlugSheet.choose = func(value string) {
		if value == "install" {
			plugShareInstallStart(rec, plan)
		}
	}
}

// plugShareInstallStart writes the plugin on a goroutine, then grants its
// permissions and rescans on the main thread.
func plugShareInstallStart(rec plugShareRecord, plan plugSharePlan) {
	title := plugTitle(rec.ID, rec.Title)
	ShowToast("Installing "+title+"…", ToastKindInfo)
	go func() {
		if _, err := plugShareInstall(rec); err != nil {
			msg := plugShareError(err)
			plugMainPost(func() {
				plugAIAppendAnswer("Could not install \"" + title + "\": " + msg)
				ShowToast("Could not install "+title, ToastKindWarning)
			})
			return
		}
		plugMainPost(func() {
			if c := appConfig; c != nil {
				if len(plan.Permissions) > 0 {
					plugPermsGrant(c, rec.ID, plan.Permissions)
				}
				LoadPlugins(c)
			}
			plugAIAppendAnswer(fmt.Sprintf("Installed \"%s\" (%s) from the community. Find it in Settings → Plugins and the Start menu under Plugins.", title, rec.ID))
			ShowToast(title+" installed — find it in Settings → Plugins", ToastKindSuccess)
		})
	}()
}
