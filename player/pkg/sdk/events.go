package sdk

import (
	"fmt"
	"sync"
	"time"
)

// Event names a plugin can subscribe to.
const (
	EventAppLaunched           = "app.launched"
	EventGameExited            = "game.exited"
	EventSessionProfileChanged = "session.profile_changed"
)

var knownEvents = map[string]bool{
	EventAppLaunched:           true,
	EventGameExited:            true,
	EventSessionProfileChanged: true,
}

// Event is delivered to a subscribed plugin through Plugin.OnEvent.
type Event struct {
	Name string            `json:"name"`
	Time time.Time         `json:"time"`
	Data map[string]string `json:"data,omitempty"`
}

// Value returns one field of the event, or "".
func (e Event) Value(key string) string {
	if e.Data == nil {
		return ""
	}
	return e.Data[key]
}

// Events is a plugin's subscription set. The host checks IsSubscribed before
// it calls Plugin.OnEvent.
type Events struct {
	mu    sync.Mutex
	names map[string]bool
}

// Subscribe adds one or more event names. Unknown names return an error.
func (e *Events) Subscribe(names ...string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, name := range names {
		if !knownEvents[name] {
			return fmt.Errorf("sdk: unknown event %q", name)
		}
	}
	if e.names == nil {
		e.names = map[string]bool{}
	}
	for _, name := range names {
		e.names[name] = true
	}
	return nil
}

// Unsubscribe removes event names.
func (e *Events) Unsubscribe(names ...string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, name := range names {
		delete(e.names, name)
	}
}

// IsSubscribed reports whether the plugin asked for name, or for "*".
func (e *Events) IsSubscribed(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.names[name] || e.names["*"]
}

// Subscriptions returns the subscribed names.
func (e *Events) Subscriptions() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, 0, len(e.names))
	for name := range e.names {
		out = append(out, name)
	}
	return out
}
