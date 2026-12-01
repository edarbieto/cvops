package shares

import (
	"sync"
	"time"
)

// viewWindow: repeat visits by the same visitor within this window count as one view, so
// reloads, polling while files are generated and duplicate requests do not inflate it.
const viewWindow = 30 * time.Minute

// views remembers recent (link, visitor) pairs in memory (single API instance, ADR-010).
type views struct {
	mu      sync.Mutex
	seen    map[string]time.Time
	sweptAt time.Time
	now     func() time.Time
}

func newViews() *views {
	return &views{seen: map[string]time.Time{}, now: time.Now}
}

// first reports whether this is the visitor's first visit to the link in the window.
func (v *views) first(link, visitor string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	if now.Sub(v.sweptAt) > viewWindow {
		for k, at := range v.seen {
			if now.Sub(at) > viewWindow {
				delete(v.seen, k)
			}
		}
		v.sweptAt = now
	}
	key := link + "|" + visitor
	if at, ok := v.seen[key]; ok && now.Sub(at) <= viewWindow {
		return false
	}
	v.seen[key] = now
	return true
}
