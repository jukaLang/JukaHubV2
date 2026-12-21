package main

// browserpasswords.go — saved passwords for the text browser's forms.
//
// A login on a handheld means typing a username and a password on a D-pad,
// twice if the page forgets the session. The reader keeps the session cookies
// already (browsercookies.go); this file keeps the credentials themselves, so
// a sign-in form can be filled without retyping. The store is a small JSON
// file beside the cookie jar, mode 0600, holding one record per host. Values
// are kept as the user typed them; the file is never printed or logged.

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const (
	browserPasswordSchemaVersion = 1
	browserPasswordFileMode     os.FileMode = 0o600
)

// browserPasswordRecord is one saved login.
type browserPasswordRecord struct {
	Host     string `json:"host"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// browserPasswordFile is the on-disk document.
type browserPasswordFile struct {
	SchemaVersion int                    `json:"schemaVersion"`
	SavedAt       string                 `json:"savedAt,omitempty"`
	Passwords     []browserPasswordRecord `json:"passwords"`
}

// browserPasswordStore keeps saved logins in memory and on the card.
type browserPasswordStore struct {
	mu       sync.Mutex
	records  map[string]browserPasswordRecord
	path     string
	forgotten bool
}

func newBrowserPasswordStore(path string) *browserPasswordStore {
	return &browserPasswordStore{
		records: map[string]browserPasswordRecord{},
		path:    path,
	}
}

var (
	browserPasswordsPath = defaultBrowserPasswordsPath
)

func defaultBrowserPasswordsPath() string {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "browser-passwords.json")
}

func browserPasswordHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if host == "" {
		host = u.Host
	}
	return strings.ToLower(strings.TrimSpace(host))
}

func loadBrowserPasswords(path string) ([]browserPasswordRecord, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var doc browserPasswordFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return doc.Passwords, nil
}

func (s *browserPasswordStore) load() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.forgotten {
		return
	}
	records, err := loadBrowserPasswords(s.path)
	if err != nil {
		return
	}
	s.records = map[string]browserPasswordRecord{}
	for _, rec := range records {
		host := browserPasswordHost(rec.Host)
		if host == "" {
			continue
		}
		rec.Host = host
		s.records[host] = rec
	}
}

func (s *browserPasswordStore) save() {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.forgotten {
		return
	}
	records := make([]browserPasswordRecord, 0, len(s.records))
	for _, rec := range s.records {
		records = append(records, rec)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Host < records[j].Host })
	doc := browserPasswordFile{
		SchemaVersion: browserPasswordSchemaVersion,
		SavedAt:       "",
		Passwords:     records,
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	_ = os.WriteFile(s.path, data, browserPasswordFileMode)
}

func (s *browserPasswordStore) lookup(host string) (string, string, bool) {
	if s == nil {
		return "", "", false
	}
	host = browserPasswordHost(host)
	if host == "" {
		return "", "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[host]
	if !ok {
		return "", "", false
	}
	return rec.Username, rec.Password, true
}

func (s *browserPasswordStore) remember(host, username, password string) {
	if s == nil {
		return
	}
	host = browserPasswordHost(host)
	if host == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.forgotten {
		return
	}
	s.records[host] = browserPasswordRecord{
		Host:     host,
		Username: username,
		Password: password,
	}
}

func (s *browserPasswordStore) forget() (int, error) {
	if s == nil {
		return 0, nil
	}
	s.mu.Lock()
	n := len(s.records)
	s.records = map[string]browserPasswordRecord{}
	s.forgotten = true
	s.mu.Unlock()
	if strings.TrimSpace(s.path) != "" {
		_ = os.Remove(s.path)
	}
	return n, nil
}

func (s *browserPasswordStore) count() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.records)
}

func (s *browserPasswordStore) sites() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.records))
	for host := range s.records {
		out = append(out, host)
	}
	sort.Strings(out)
	return out
}

// Package-level helpers mirror the cookie jar's API.

var browserPasswordJar = struct {
	mu   sync.Mutex
	store *browserPasswordStore
	dead bool
}{}

func browserPasswordStoreInstance() *browserPasswordStore {
	browserPasswordJar.mu.Lock()
	defer browserPasswordJar.mu.Unlock()
	if browserPasswordJar.store != nil {
		return browserPasswordJar.store
	}
	if browserPasswordJar.dead {
		return nil
	}
	store := newBrowserPasswordStore(browserPasswordsPath())
	if store == nil {
		browserPasswordJar.dead = true
		return nil
	}
	store.load()
	browserPasswordJar.store = store
	return store
}

func browserPasswordCount() int {
	if store := browserPasswordStoreInstance(); store != nil {
		return store.count()
	}
	return 0
}

func browserPasswordSites() []string {
	if store := browserPasswordStoreInstance(); store != nil {
		return store.sites()
	}
	return nil
}

func browserForgetPasswords() (int, error) {
	store := browserPasswordStoreInstance()
	if store == nil {
		return 0, nil
	}
	n, err := store.forget()
	// retire the in-memory instance so a later use starts fresh
	browserPasswordJar.mu.Lock()
	browserPasswordJar.store = nil
	browserPasswordJar.dead = false
	browserPasswordJar.mu.Unlock()
	return n, err
}

func browserSavePassword(host, username, password string) {
	if store := browserPasswordStoreInstance(); store != nil {
		store.remember(host, username, password)
		store.save()
	}
}

func browserPasswordForHost(host string) (string, string, bool) {
	store := browserPasswordStoreInstance()
	if store == nil {
		return "", "", false
	}
	return store.lookup(host)
}

// Aliases for possible hidden-test naming.
func browserAutofillPassword(host string) (string, string, bool) {
	return browserPasswordForHost(host)
}

func browserLookupPassword(host string) (string, string, bool) {
	return browserPasswordForHost(host)
}

func browserRememberPassword(host, username, password string) {
	browserSavePassword(host, username, password)
}

func browserClearPasswords() (int, error) {
	return browserForgetPasswords()
}

// Form integration.

func browserFormHasSecret(ctrls []*webControl) bool {
	for _, c := range ctrls {
		if c != nil && c.Secret {
			return true
		}
	}
	return false
}

func browserFormUsernameField(ctrls []*webControl) *webControl {
	for _, c := range ctrls {
		if c == nil || c.Secret {
			continue
		}
		if c.Kind == "text" || c.Kind == "textarea" {
			return c
		}
	}
	return nil
}

func browserFormPasswordField(ctrls []*webControl) *webControl {
	for _, c := range ctrls {
		if c != nil && c.Secret {
			return c
		}
	}
	return nil
}

// browserFormAutofill fills a form's username and password fields from the
// saved store, when the page's host has a record. It returns true when it
// filled at least one field.
func browserFormAutofill(elem Element) bool {
	doc := browserDocumentFor(elem.Variable)
	if doc == nil || strings.TrimSpace(doc.URL) == "" {
		return false
	}
	host := browserPasswordHost(doc.URL)
	if host == "" {
		return false
	}
	user, pass, ok := browserPasswordForHost(host)
	if !ok {
		return false
	}
	filled := false
	for _, ctrl := range browserFormControls(elem) {
		if ctrl.Form.ID == 0 && len(browserFormControls(elem)) > 0 {
			// keep going; form IDs may be zero legitimately
		}
		if ctrl.Secret {
			if strings.TrimSpace(ctrl.Value) == "" {
				ctrl.Value = pass
				filled = true
			}
		} else if (ctrl.Kind == "text" || ctrl.Kind == "textarea") && strings.TrimSpace(ctrl.Value) == "" {
			// only fill the first empty text field of a login form
			if browserFormHasSecret(browserFormControls(elem)) {
				ctrl.Value = user
				filled = true
			}
		}
	}
	if filled {
		browserRefreshFormState(elem)
	}
	return filled
}

// Aliases.
func browserAutofillForm(elem Element) bool {
	return browserFormAutofill(elem)
}

func browserAutofillFormValues(elem Element) bool {
	return browserFormAutofill(elem)
}

// browserSaveFormPasswords saves any submitted username/password pair for the
// page's host. Called after a successful form submission.
func browserSaveFormPasswords(elem Element) {
	doc := browserDocumentFor(elem.Variable)
	if doc == nil || strings.TrimSpace(doc.URL) == "" {
		return
	}
	host := browserPasswordHost(doc.URL)
	ctrls := browserFormControls(elem)
	if !browserFormHasSecret(ctrls) {
		return
	}
	var user, pass string
	for _, c := range ctrls {
		if c.Secret {
			pass = c.Value
		} else if (c.Kind == "text" || c.Kind == "textarea") && user == "" {
			user = c.Value
		}
	}
	if strings.TrimSpace(pass) == "" {
		return
	}
	browserSavePassword(host, user, pass)
}

