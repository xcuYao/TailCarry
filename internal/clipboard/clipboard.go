// Package clipboard implements cross-platform clipboard reading, writing,
// sensitive-content filtering, 20-item history, and tailnet synchronization.
package clipboard

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// ContentType identifies the kind of clipboard payload.
type ContentType string

const (
	TypeText  ContentType = "text"
	TypeImage ContentType = "image"
)

// Sentinel errors returned by clipboard backends and syncer.
var (
	ErrUnsupported = errors.New("clipboard sync is not supported on this platform")
	ErrSensitive   = errors.New("clipboard contains sensitive/concealed content")
	ErrEmpty       = errors.New("clipboard is empty or has no supported text/image content")
	ErrBusy        = errors.New("clipboard is busy")
	ErrTooLarge    = errors.New("clipboard image exceeds max size limit")
	ErrDisabled    = errors.New("clipboard sync is disabled")
	ErrInvalid     = errors.New("invalid clipboard payload")
)

const (
	retryAttempts = 5
	retryDelay    = 50 * time.Millisecond
)

// SourceHandoff is a sentinel SourceApp value indicating macOS Universal Clipboard (Handoff).
const SourceHandoff = "__handoff__"

// Item represents a decoded clipboard item ready for local read/write.
type Item struct {
	Type      ContentType
	Data      []byte // TypeText: UTF-8 bytes; TypeImage: PNG bytes
	SourceApp string // Optional source application name or SourceHandoff
}

// Hash returns the hex-encoded SHA-256 hash of the item's raw bytes.
func (it Item) Hash() string {
	return HashBytes(it.Data)
}

// LogSummary returns a privacy-safe summary suitable for logs (never logs content).
func (it Item) LogSummary() string {
	h := it.Hash()
	if len(h) > 8 {
		h = h[:8]
	}
	return fmt.Sprintf("type=%s size=%d hash=%s", it.Type, len(it.Data), h)
}

// HashBytes computes hex-encoded SHA-256 of b.
func HashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Timing records per-stage latency in milliseconds across sender and receiver.
// All durations are measured with monotonic clocks on each host (immune to clock skew).
type Timing struct {
	ReadMs    int64 `json:"read_ms,omitempty"`     // sender: OS clipboard read + PNG conversion
	PeersMs   int64 `json:"peers_ms,omitempty"`    // sender: resolving online peers
	EncodeMs  int64 `json:"encode_ms,omitempty"`   // sender: SHA-256 + base64/payload encoding
	RecvMs    int64 `json:"recv_ms,omitempty"`     // receiver: HTTP body transfer + JSON/base64 decode + hash verify
	WriteMs   int64 `json:"write_ms,omitempty"`    // receiver: OS clipboard write (+ Windows pngToDIB)
	PushRTTMs int64 `json:"push_rtt_ms,omitempty"` // sender-only: total fanout HTTP round-trip time
}

// HasData reports whether any timing stage was recorded.
func (t Timing) HasData() bool {
	return t.ReadMs > 0 || t.PeersMs > 0 || t.EncodeMs > 0 || t.RecvMs > 0 || t.WriteMs > 0 || t.PushRTTMs > 0
}

// TotalMs returns the sum of sender + receiver stages for a synced entry.
func (t Timing) TotalMs() int64 {
	return t.ReadMs + t.PeersMs + t.EncodeMs + t.RecvMs + t.WriteMs
}

// Payload is the JSON wire format exchanged over POST/GET /api/v1/clipboard.
type Payload struct {
	ID        string      `json:"id"`
	Type      ContentType `json:"type"`
	Content   string      `json:"content"`              // text: UTF-8 string; image: base64-encoded PNG
	Hash      string      `json:"hash"`                 // SHA-256 hex of raw bytes
	Origin    string      `json:"origin"`               // originating tailnet device name
	SourceApp string      `json:"source_app,omitempty"` // originating app name (or SourceHandoff)
	TS        int64       `json:"ts"`                   // Unix milliseconds
	Timing    *Timing     `json:"timing,omitempty"`     // optional per-stage latency breakdown
}

// EncodePayload converts an Item into a wire Payload.
func EncodePayload(id, origin string, ts int64, it Item) Payload {
	p := Payload{
		ID:        id,
		Type:      it.Type,
		Hash:      it.Hash(),
		Origin:    origin,
		SourceApp: it.SourceApp,
		TS:        ts,
	}
	if it.Type == TypeImage {
		p.Content = base64.StdEncoding.EncodeToString(it.Data)
	} else {
		p.Content = string(it.Data)
	}
	return p
}

// DecodeItem validates and decodes a wire Payload into an Item.
func (p Payload) DecodeItem(maxImageBytes int64) (Item, error) {
	var raw []byte
	switch p.Type {
	case TypeText:
		if p.Content == "" {
			return Item{}, fmt.Errorf("%w: empty text", ErrInvalid)
		}
		if !utf8.ValidString(p.Content) {
			return Item{}, fmt.Errorf("%w: invalid UTF-8 text", ErrInvalid)
		}
		raw = []byte(p.Content)
	case TypeImage:
		if p.Content == "" {
			return Item{}, fmt.Errorf("%w: empty image", ErrInvalid)
		}
		b, err := base64.StdEncoding.DecodeString(p.Content)
		if err != nil {
			return Item{}, fmt.Errorf("%w: invalid base64 image: %v", ErrInvalid, err)
		}
		if maxImageBytes > 0 && int64(len(b)) > maxImageBytes {
			return Item{}, ErrTooLarge
		}
		raw = b
	default:
		return Item{}, fmt.Errorf("%w: unsupported type %q", ErrInvalid, p.Type)
	}
	gotHash := HashBytes(raw)
	if p.Hash != "" && p.Hash != gotHash {
		return Item{}, fmt.Errorf("%w: hash mismatch", ErrInvalid)
	}
	return Item{Type: p.Type, Data: raw, SourceApp: p.SourceApp}, nil
}

// LogSummary returns a privacy-safe summary of the payload.
func (p Payload) LogSummary() string {
	h := p.Hash
	if len(h) > 8 {
		h = h[:8]
	}
	return fmt.Sprintf("id=%s origin=%s type=%s content_len=%d hash=%s", p.ID, p.Origin, p.Type, len(p.Content), h)
}

// Backend abstracts OS-level clipboard access.
type Backend interface {
	Supported() bool
	ChangeCount() uint64
	Read(maxImageBytes int64) (Item, error)
	Write(Item) error
}

// Supported reports whether the current OS supports clipboard sync.
func Supported() bool {
	return NewBackend().Supported()
}

func readWithRetry(b Backend, maxImageBytes int64) (Item, error) {
	var lastErr error
	for i := 0; i < retryAttempts; i++ {
		it, err := b.Read(maxImageBytes)
		if err == nil {
			return it, nil
		}
		lastErr = err
		if !errors.Is(err, ErrBusy) && !errors.Is(err, ErrEmpty) {
			return Item{}, err
		}
		if i+1 < retryAttempts {
			time.Sleep(retryDelay)
		}
	}
	return Item{}, lastErr
}

func writeWithRetry(b Backend, it Item) error {
	var lastErr error
	for i := 0; i < retryAttempts; i++ {
		err := b.Write(it)
		if err == nil {
			return nil
		}
		lastErr = err
		if !errors.Is(err, ErrBusy) {
			return err
		}
		if i+1 < retryAttempts {
			time.Sleep(retryDelay)
		}
	}
	return lastErr
}
