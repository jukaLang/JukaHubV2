package sdk

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

// WidgetKind is the kind of settings widget a page can show.
type WidgetKind string

const (
	WidgetToggle WidgetKind = "toggle"
	WidgetList   WidgetKind = "list"
	WidgetButton WidgetKind = "button"
)

// Widget is one control on a plugin settings page. The host renders the same
// widgets with JukaHub's existing UI primitives.
type Widget struct {
	Kind     WidgetKind
	ID       string
	Label    string
	Value    bool
	Options  []string
	Selected string
	OnToggle func(bool)
	OnSelect func(string)
	OnPress  func()
}

// SettingsPage is one page a plugin registers in Settings → Plugins.
type SettingsPage struct {
	ID      string
	Title   string
	Widgets []Widget
}

// UI is a plugin's page registry. The player reads SettingsPages to draw them.
type UI struct {
	mu    sync.Mutex
	pages []SettingsPage
}

// RegisterSettingsPage adds or replaces one settings page.
func (u *UI) RegisterSettingsPage(page SettingsPage) error {
	page.ID = strings.TrimSpace(page.ID)
	page.Title = strings.TrimSpace(page.Title)
	if page.ID == "" {
		return errors.New("sdk: settings page needs an id")
	}
	if page.Title == "" {
		page.Title = page.ID
	}
	if len(page.Widgets) == 0 {
		return errors.New("sdk: settings page needs at least one widget")
	}
	seen := map[string]bool{}
	for i, w := range page.Widgets {
		w.ID = strings.TrimSpace(w.ID)
		w.Label = strings.TrimSpace(w.Label)
		if w.ID == "" {
			return fmt.Errorf("sdk: widget %d has no id", i)
		}
		if seen[w.ID] {
			return fmt.Errorf("sdk: duplicate widget id %q", w.ID)
		}
		seen[w.ID] = true
		if w.Label == "" {
			w.Label = w.ID
		}
		switch w.Kind {
		case WidgetToggle, WidgetList, WidgetButton:
		default:
			return fmt.Errorf("sdk: widget %q has unknown kind %q", w.ID, w.Kind)
		}
		if w.Kind == WidgetList && len(w.Options) == 0 {
			return fmt.Errorf("sdk: list widget %q has no options", w.ID)
		}
		page.Widgets[i] = w
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for i := range u.pages {
		if u.pages[i].ID == page.ID {
			u.pages[i] = clonePage(page)
			return nil
		}
	}
	u.pages = append(u.pages, clonePage(page))
	return nil
}

// SettingsPages returns a copy of the registered pages.
func (u *UI) SettingsPages() []SettingsPage {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := make([]SettingsPage, len(u.pages))
	for i, p := range u.pages {
		out[i] = clonePage(p)
	}
	return out
}

func clonePage(p SettingsPage) SettingsPage {
	out := p
	out.Widgets = make([]Widget, len(p.Widgets))
	for i, w := range p.Widgets {
		w.Options = append([]string(nil), w.Options...)
		out.Widgets[i] = w
	}
	return out
}
