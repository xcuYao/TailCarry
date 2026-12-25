package clipboard

import (
	"sync"
	"time"
)

// DefaultHistoryLimit is the maximum number of clipboard entries retained in memory.
const DefaultHistoryLimit = 20

// HistoryEntry is a single recorded clipboard item.
type HistoryEntry struct {
	ID        string
	Type      ContentType
	Data      []byte // UTF-8 text bytes or PNG bytes
	Hash      string
	Origin    string
	SourceApp string
	Local     bool
	Pinned    bool
	Size      int
	Width     int
	Height    int
	Timestamp time.Time
	Timing    Timing
}

// History stores the most recent clipboard entries in memory (newest first).
type History struct {
	mu      sync.RWMutex
	limit   int
	entries []HistoryEntry
}

// NewHistory creates a History capped at limit (defaults to DefaultHistoryLimit).
func NewHistory(limit int) *History {
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	return &History{limit: limit}
}

// Add inserts an entry at the front of the history. If an entry with the same
// Hash already exists, it is promoted to the front and updated.
func (h *History) Add(e HistoryEntry) {
	if e.Hash == "" {
		e.Hash = HashBytes(e.Data)
	}
	if e.Size == 0 {
		e.Size = len(e.Data)
	}
	if e.Type == TypeImage && (e.Width == 0 || e.Height == 0) {
		e.Width, e.Height = pngDimensions(e.Data)
	}
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now()
	}
	// Copy data slice so callers cannot mutate history internals.
	cp := make([]byte, len(e.Data))
	copy(cp, e.Data)
	e.Data = cp

	h.mu.Lock()
	defer h.mu.Unlock()
	for i, existing := range h.entries {
		if existing.Hash == e.Hash {
			if existing.Pinned {
				e.Pinned = true
			}
			h.entries = append(h.entries[:i], h.entries[i+1:]...)
			break
		}
	}
	h.entries = append([]HistoryEntry{e}, h.entries...)
	h.normalizeLocked()
}

// TogglePin toggles the Pinned flag on the entry with the given ID.
// Pinned entries stay at the top and are never evicted by the 20-item cap.
func (h *History) TogglePin(id string) (bool, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.entries {
		if h.entries[i].ID == id {
			h.entries[i].Pinned = !h.entries[i].Pinned
			pinned := h.entries[i].Pinned
			h.normalizeLocked()
			return pinned, true
		}
	}
	return false, false
}

func (h *History) normalizeLocked() {
	var pinned, regular []HistoryEntry
	for _, e := range h.entries {
		if e.Pinned {
			pinned = append(pinned, e)
		} else {
			regular = append(regular, e)
		}
	}
	maxRegular := h.limit - len(pinned)
	if maxRegular < 0 {
		maxRegular = 0
	}
	if len(regular) > maxRegular {
		regular = regular[:maxRegular]
	}
	h.entries = append(pinned, regular...)
}

// List returns a shallow snapshot of all entries (newest first).
func (h *History) List() []HistoryEntry {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]HistoryEntry, len(h.entries))
	copy(out, h.entries)
	return out
}

// Get returns the entry with the given ID.
func (h *History) Get(id string) (HistoryEntry, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, e := range h.entries {
		if e.ID == id {
			return e, true
		}
	}
	return HistoryEntry{}, false
}

// Delete removes the entry with the given ID. Returns true if removed.
func (h *History) Delete(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, e := range h.entries {
		if e.ID == id {
			h.entries = append(h.entries[:i], h.entries[i+1:]...)
			return true
		}
	}
	return false
}

// Clear removes all entries.
func (h *History) Clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = nil
}

// UpdateTiming updates timing stats for an existing history entry by ID.
func (h *History) UpdateTiming(id string, fn func(*Timing)) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.entries {
		if h.entries[i].ID == id {
			fn(&h.entries[i].Timing)
			return true
		}
	}
	return false
}
