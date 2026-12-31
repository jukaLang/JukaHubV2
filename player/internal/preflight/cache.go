package preflight

import (
	"strings"
	"sync"
)

// Cache remembers the BIOS, ABI and library answers. Their inputs change
// rarely, so the key is the core, the firmware's hash and the BIOS folder's
// stamp: replacing a firmware, a core or a BIOS file changes the key by itself.
type Cache struct {
	mu sync.Mutex
	m  map[string][]Check
}

func NewCache() *Cache { return &Cache{m: map[string][]Check{}} }

func (c *Cache) Reset() {
	c.mu.Lock()
	c.m = map[string][]Check{}
	c.mu.Unlock()
}

func (d *Doctor) cached(kind string, req Request, run func() []Check) []Check {
	if d.Cache == nil {
		return run()
	}
	key := strings.Join([]string{kind, req.System, req.Core, req.CorePath, req.FirmwareHash, req.BIOSStamp}, "\x00")
	d.Cache.mu.Lock()
	hit, ok := d.Cache.m[key]
	d.Cache.mu.Unlock()
	if ok {
		return append([]Check(nil), hit...)
	}
	out := run()
	d.Cache.mu.Lock()
	if len(d.Cache.m) > 256 {
		d.Cache.m = map[string][]Check{}
	}
	d.Cache.m[key] = append([]Check(nil), out...)
	d.Cache.mu.Unlock()
	return out
}
