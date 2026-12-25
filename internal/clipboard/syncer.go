package clipboard

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"tailcarry/internal/config"
	"tailcarry/internal/tsclient"
)

const (
	defaultPollInterval = 500 * time.Millisecond
	seenIDCapacity      = 256
	peerCacheTTL        = 10 * time.Second
)

// Pusher sends a clipboard Payload to a single tailnet peer.
type Pusher interface {
	PushClipboard(ctx context.Context, to tsclient.Peer, p Payload) error
}

// SyncEvent notifies UI/observers about clipboard sync or history updates.
type SyncEvent struct {
	Kind      string      // "received" | "pushed" | "history"
	Origin    string      // peer name for "received"
	Type      ContentType // "text" | "image"
	Size      int
	SentPeers []string // target peer names for "pushed"
}

// PushResult summarizes a manual or automatic push to tailnet peers.
type PushResult struct {
	Item        Item
	SentPeers   []string
	FailedCount int
}

// Syncer coordinates OS clipboard watching, loop prevention, deduplication,
// conflict resolution, history recording, and parallel fanout to online peers.
type Syncer struct {
	backend      Backend
	ts           tsclient.Client
	pusher       Pusher
	pollInterval time.Duration
	logf         func(format string, args ...any)
	onEvent      func(SyncEvent)

	history   *History
	bootNonce string
	seq       atomic.Uint64

	mu              sync.Mutex
	cfg             config.ClipboardConfig
	selfName        string
	lastChangeCount uint64
	lastRemoteHash  string
	lastAppliedTS   int64
	seenIDs         *idRing
	watchCancel     context.CancelFunc
	fanoutCancel    context.CancelFunc

	peerMu        sync.Mutex
	cachedPeers   []tsclient.Peer
	peersAt       time.Time
	hasReadyPeers bool
	readyPeers    []tsclient.Peer
}

// Options configures a new Syncer.
type Options struct {
	Backend      Backend
	TS           tsclient.Client
	Pusher       Pusher
	Config       config.ClipboardConfig
	PollInterval time.Duration
	HistoryLimit int
	Logf         func(format string, args ...any)
	OnEvent      func(SyncEvent)
}

// NewSyncer creates a Syncer. Call Start(ctx) to begin watching if enabled.
func NewSyncer(opts Options) *Syncer {
	b := opts.Backend
	if b == nil {
		b = NewBackend()
	}
	interval := opts.PollInterval
	if interval <= 0 {
		interval = defaultPollInterval
	}
	var nonceBytes [4]byte
	_, _ = rand.Read(nonceBytes[:])

	s := &Syncer{
		backend:      b,
		ts:           opts.TS,
		pusher:       opts.Pusher,
		pollInterval: interval,
		logf:         opts.Logf,
		onEvent:      opts.OnEvent,
		history:      NewHistory(opts.HistoryLimit),
		bootNonce:    hex.EncodeToString(nonceBytes[:]),
		cfg:          opts.Config,
		seenIDs:      newIDRing(seenIDCapacity),
	}
	if b.Supported() {
		s.lastChangeCount = b.ChangeCount()
	}
	return s
}

func (s *Syncer) printf(format string, args ...any) {
	if s.logf != nil {
		s.logf(format, args...)
	} else {
		log.Printf(format, args...)
	}
}

func (s *Syncer) emit(ev SyncEvent) {
	if s.onEvent != nil {
		s.onEvent(ev)
	}
}

// Supported reports whether the underlying OS backend is supported.
func (s *Syncer) Supported() bool {
	return s.backend.Supported()
}

// Config returns the current clipboard configuration.
func (s *Syncer) Config() config.ClipboardConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// MaxImageBytes returns the configured max image size in bytes.
func (s *Syncer) MaxImageBytes() int64 {
	s.mu.Lock()
	mb := s.cfg.EffectiveMaxImageMB()
	s.mu.Unlock()
	return int64(mb) << 20
}

// MaxPayloadBytes returns the HTTP request body limit for POST /api/v1/clipboard
// (accounts for base64 expansion of max PNG image plus JSON metadata overhead).
func (s *Syncer) MaxPayloadBytes() int64 {
	imgBytes := s.MaxImageBytes()
	return imgBytes*4/3 + (64 << 10)
}

// Start begins clipboard watching if enabled and supported.
func (s *Syncer) Start(ctx context.Context) {
	s.mu.Lock()
	enabled := s.cfg.Enabled
	s.mu.Unlock()
	if enabled && s.backend.Supported() {
		s.startWatcher(ctx)
	}
}

// UpdateConfig applies a new configuration at runtime, starting or stopping
// the watcher goroutine as needed.
func (s *Syncer) UpdateConfig(ctx context.Context, cfg config.ClipboardConfig) {
	s.mu.Lock()
	wasEnabled := s.cfg.Enabled
	s.cfg = cfg
	s.mu.Unlock()

	if !s.backend.Supported() {
		return
	}
	if cfg.Enabled && !wasEnabled {
		// Snapshot current changeCount so enabling doesn't immediately push stale clipboard contents.
		s.mu.Lock()
		s.lastChangeCount = s.backend.ChangeCount()
		s.mu.Unlock()
		s.startWatcher(ctx)
	} else if !cfg.Enabled && wasEnabled {
		s.stopWatcher()
	}
}

func (s *Syncer) startWatcher(parent context.Context) {
	s.mu.Lock()
	if s.watchCancel != nil {
		s.mu.Unlock()
		return
	}
	wctx, cancel := context.WithCancel(parent)
	s.watchCancel = cancel
	s.lastChangeCount = s.backend.ChangeCount()
	s.mu.Unlock()

	go s.watchLoop(wctx)
}

func (s *Syncer) stopWatcher() {
	s.mu.Lock()
	cancel := s.watchCancel
	s.watchCancel = nil
	fcancel := s.fanoutCancel
	s.fanoutCancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if fcancel != nil {
		fcancel()
	}
}

func (s *Syncer) watchLoop(ctx context.Context) {
	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.pollOnce(ctx)
		}
	}
}

// PollOnce checks for a local clipboard change once (exported for deterministic tests).
func (s *Syncer) PollOnce(ctx context.Context) {
	s.pollOnce(ctx)
}

func (s *Syncer) pollOnce(ctx context.Context) {
	s.mu.Lock()
	enabled := s.cfg.Enabled
	mode := s.cfg.EffectiveMode()
	maxImg := int64(s.cfg.EffectiveMaxImageMB()) << 20
	lastCC := s.lastChangeCount
	s.mu.Unlock()

	if !enabled || !s.backend.Supported() {
		return
	}
	cc := s.backend.ChangeCount()
	if cc == lastCC {
		return
	}
	s.mu.Lock()
	s.lastChangeCount = cc
	s.mu.Unlock()

	readStart := time.Now()
	it, err := readWithRetry(s.backend, maxImg)
	readMs := time.Since(readStart).Milliseconds()
	if err != nil {
		switch {
		case errors.Is(err, ErrSensitive):
			s.printf("clipboard: skipped sensitive content")
		case errors.Is(err, ErrTooLarge):
			s.printf("clipboard: skipped image exceeding %dMB limit", maxImg>>20)
		case errors.Is(err, ErrEmpty):
			// ignore empty or unsupported formats silently
		default:
			s.printf("clipboard: read failed: %v", err)
		}
		return
	}

	encStart := time.Now()
	hash := it.Hash()
	s.mu.Lock()
	if s.lastRemoteHash != "" && hash == s.lastRemoteHash {
		// Suppress loop caused by our own write from a remote peer.
		// Clear lastRemoteHash so a later intentional re-copy of the same content is treated as new.
		s.lastRemoteHash = ""
		s.mu.Unlock()
		return
	}
	s.lastRemoteHash = ""
	s.mu.Unlock()

	origin := s.resolveSelfName(ctx)
	payload := s.newLocalPayload(origin, it)
	encodeMs := time.Since(encStart).Milliseconds()
	timing := Timing{ReadMs: readMs, EncodeMs: encodeMs}
	payload.Timing = &timing

	s.history.Add(HistoryEntry{
		ID:        payload.ID,
		Type:      it.Type,
		Data:      it.Data,
		Hash:      hash,
		Origin:    origin,
		SourceApp: it.SourceApp,
		Local:     true,
		Timestamp: time.UnixMilli(payload.TS),
		Timing:    timing,
	})
	s.emit(SyncEvent{Kind: "history", Origin: origin, Type: it.Type, Size: len(it.Data)})

	if mode != config.ClipboardModeAuto {
		return
	}

	// Cancel any superseded in-flight fanout before launching a new one.
	s.mu.Lock()
	if s.fanoutCancel != nil {
		s.fanoutCancel()
	}
	fctx, fcancel := context.WithCancel(ctx)
	s.fanoutCancel = fcancel
	s.mu.Unlock()

	go func() {
		defer fcancel()
		res, peersMs, rttMs := s.fanoutTimed(fctx, payload)
		s.history.UpdateTiming(payload.ID, func(t *Timing) {
			t.PeersMs = peersMs
			t.PushRTTMs = rttMs
		})
		if len(res.SentPeers) > 0 {
			s.printf("clipboard: pushed %s to %d peer(s) (read=%dms peers=%dms enc=%dms rtt=%dms)",
				it.LogSummary(), len(res.SentPeers), readMs, peersMs, encodeMs, rttMs)
			s.emit(SyncEvent{
				Kind:      "pushed",
				Type:      it.Type,
				Size:      len(it.Data),
				SentPeers: res.SentPeers,
			})
		}
	}()
}

// ReceivePayload handles an incoming POST /api/v1/clipboard from a remote peer.
// It writes to the local clipboard and NEVER re-broadcasts to other peers.
func (s *Syncer) ReceivePayload(ctx context.Context, peer tsclient.Peer, p Payload) error {
	s.mu.Lock()
	enabled := s.cfg.Enabled
	maxImg := int64(s.cfg.EffectiveMaxImageMB()) << 20
	s.mu.Unlock()

	if !enabled {
		return ErrDisabled
	}
	if !s.backend.Supported() {
		return ErrUnsupported
	}

	selfName := s.resolveSelfName(ctx)
	if selfName != "" && p.Origin != "" && p.Origin == selfName {
		return nil
	}

	decodeStart := time.Now()
	it, err := p.DecodeItem(maxImg)
	decodeMs := time.Since(decodeStart).Milliseconds()
	if err != nil {
		return err
	}
	hash := it.Hash()

	s.mu.Lock()
	if p.ID != "" && s.seenIDs.Has(p.ID) {
		s.mu.Unlock()
		return nil
	}
	if p.TS > 0 && s.lastAppliedTS > 0 && p.TS < s.lastAppliedTS {
		s.mu.Unlock()
		s.printf("clipboard: ignored stale event %s (ts=%d < last=%d)", p.LogSummary(), p.TS, s.lastAppliedTS)
		return nil
	}
	// Mark remote hash before writing so the watcher ignores our own write.
	s.lastRemoteHash = hash
	if p.ID != "" {
		s.seenIDs.Add(p.ID)
	}
	if p.TS > s.lastAppliedTS {
		s.lastAppliedTS = p.TS
	}
	s.mu.Unlock()

	writeStart := time.Now()
	if err := writeWithRetry(s.backend, it); err != nil {
		s.printf("clipboard: write from %s failed (%s): %v", peer.Name, it.LogSummary(), err)
		return err
	}
	writeMs := time.Since(writeStart).Milliseconds()

	s.mu.Lock()
	s.lastChangeCount = s.backend.ChangeCount()
	s.mu.Unlock()

	var timing Timing
	if p.Timing != nil {
		timing = *p.Timing
	}
	timing.RecvMs += decodeMs
	timing.WriteMs = writeMs

	origin := p.Origin
	if origin == "" {
		origin = peer.Name
	}
	ts := time.Now()
	if p.TS > 0 {
		ts = time.UnixMilli(p.TS)
	}
	id := p.ID
	if id == "" {
		id = fmt.Sprintf("%s-%d", origin, ts.UnixMilli())
	}
	s.history.Add(HistoryEntry{
		ID:        id,
		Type:      it.Type,
		Data:      it.Data,
		Hash:      hash,
		Origin:    origin,
		SourceApp: p.SourceApp,
		Local:     false,
		Timestamp: ts,
		Timing:    timing,
	})
	s.printf("clipboard: received from %s (%s, total=%dms read=%dms peers=%dms enc=%dms recv=%dms write=%dms)",
		origin, it.LogSummary(), timing.TotalMs(), timing.ReadMs, timing.PeersMs, timing.EncodeMs, timing.RecvMs, timing.WriteMs)
	s.emit(SyncEvent{Kind: "received", Origin: origin, Type: it.Type, Size: len(it.Data)})
	return nil
}

// CurrentPayload reads the local clipboard for GET /api/v1/clipboard.
func (s *Syncer) CurrentPayload(ctx context.Context) (Payload, error) {
	s.mu.Lock()
	enabled := s.cfg.Enabled
	maxImg := int64(s.cfg.EffectiveMaxImageMB()) << 20
	s.mu.Unlock()

	if !enabled {
		return Payload{}, ErrDisabled
	}
	if !s.backend.Supported() {
		return Payload{}, ErrUnsupported
	}
	it, err := readWithRetry(s.backend, maxImg)
	if err != nil {
		return Payload{}, err
	}
	origin := s.resolveSelfName(ctx)
	return EncodePayload(s.nextEventID(origin), origin, time.Now().UnixMilli(), it), nil
}

// PushNow reads the local clipboard and pushes it to all online peers immediately.
// Sensitive content is always skipped and returns ErrSensitive.
func (s *Syncer) PushNow(ctx context.Context) (PushResult, error) {
	if !s.backend.Supported() {
		return PushResult{}, ErrUnsupported
	}
	maxImg := s.MaxImageBytes()
	readStart := time.Now()
	it, err := readWithRetry(s.backend, maxImg)
	readMs := time.Since(readStart).Milliseconds()
	if err != nil {
		return PushResult{}, err
	}
	encStart := time.Now()
	origin := s.resolveSelfName(ctx)
	payload := s.newLocalPayload(origin, it)
	encodeMs := time.Since(encStart).Milliseconds()
	timing := Timing{ReadMs: readMs, EncodeMs: encodeMs}
	payload.Timing = &timing

	res, peersMs, rttMs := s.fanoutTimed(ctx, payload)
	timing.PeersMs = peersMs
	timing.PushRTTMs = rttMs

	s.history.Add(HistoryEntry{
		ID:        payload.ID,
		Type:      it.Type,
		Data:      it.Data,
		Hash:      it.Hash(),
		Origin:    origin,
		SourceApp: it.SourceApp,
		Local:     true,
		Timestamp: time.UnixMilli(payload.TS),
		Timing:    timing,
	})

	res.Item = it
	s.emit(SyncEvent{
		Kind:      "pushed",
		Origin:    origin,
		Type:      it.Type,
		Size:      len(it.Data),
		SentPeers: res.SentPeers,
	})
	return res, nil
}

// History returns a snapshot of the recent clipboard history (newest first, up to 20).
func (s *Syncer) History() []HistoryEntry {
	return s.history.List()
}

// UseHistory writes a historical entry back to the local clipboard without re-broadcasting.
func (s *Syncer) UseHistory(id string) (HistoryEntry, error) {
	if !s.backend.Supported() {
		return HistoryEntry{}, ErrUnsupported
	}
	entry, ok := s.history.Get(id)
	if !ok {
		return HistoryEntry{}, ErrEmpty
	}
	it := Item{Type: entry.Type, Data: entry.Data, SourceApp: entry.SourceApp}

	s.mu.Lock()
	s.lastRemoteHash = entry.Hash
	s.mu.Unlock()

	if err := writeWithRetry(s.backend, it); err != nil {
		return HistoryEntry{}, err
	}

	s.mu.Lock()
	s.lastChangeCount = s.backend.ChangeCount()
	s.mu.Unlock()

	entry.Timestamp = time.Now()
	s.history.Add(entry)
	s.emit(SyncEvent{Kind: "history", Origin: entry.Origin, Type: entry.Type, Size: entry.Size})
	return entry, nil
}

// PushHistory writes a historical entry to the local clipboard and pushes it to all online peers.
func (s *Syncer) PushHistory(ctx context.Context, id string) (PushResult, error) {
	entry, err := s.UseHistory(id)
	if err != nil {
		return PushResult{}, err
	}
	it := Item{Type: entry.Type, Data: entry.Data, SourceApp: entry.SourceApp}
	encStart := time.Now()
	origin := s.resolveSelfName(ctx)
	payload := s.newLocalPayload(origin, it)
	encodeMs := time.Since(encStart).Milliseconds()
	payload.Timing = &Timing{EncodeMs: encodeMs}
	res, peersMs, rttMs := s.fanoutTimed(ctx, payload)
	s.history.UpdateTiming(entry.ID, func(t *Timing) {
		t.EncodeMs = encodeMs
		t.PeersMs = peersMs
		t.PushRTTMs = rttMs
	})
	res.Item = it
	s.emit(SyncEvent{
		Kind:      "pushed",
		Origin:    origin,
		Type:      it.Type,
		Size:      len(it.Data),
		SentPeers: res.SentPeers,
	})
	return res, nil
}

// DeleteHistory removes one entry from the clipboard history.
func (s *Syncer) DeleteHistory(id string) {
	if s.history.Delete(id) {
		s.emit(SyncEvent{Kind: "history"})
	}
}

// TogglePinHistory pins or unpins a history entry so it stays at the top
// and is never evicted by the 20-item cap.
func (s *Syncer) TogglePinHistory(id string) (bool, bool) {
	pinned, ok := s.history.TogglePin(id)
	if ok {
		s.emit(SyncEvent{Kind: "history"})
	}
	return pinned, ok
}

// ClearHistory removes all entries from the clipboard history.
func (s *Syncer) ClearHistory() {
	s.history.Clear()
	s.emit(SyncEvent{Kind: "history"})
}

func (s *Syncer) newLocalPayload(origin string, it Item) Payload {
	id := s.nextEventID(origin)
	now := time.Now().UnixMilli()

	s.mu.Lock()
	ts := now
	if ts <= s.lastAppliedTS {
		ts = s.lastAppliedTS + 1
	}
	s.lastAppliedTS = ts
	s.seenIDs.Add(id)
	s.mu.Unlock()

	return EncodePayload(id, origin, ts, it)
}

func (s *Syncer) nextEventID(origin string) string {
	n := s.seq.Add(1)
	if origin == "" {
		origin = "local"
	}
	return fmt.Sprintf("%s-%s-%d", origin, s.bootNonce, n)
}

func (s *Syncer) resolveSelfName(ctx context.Context) string {
	s.mu.Lock()
	name := s.selfName
	s.mu.Unlock()
	if name != "" || s.ts == nil {
		return name
	}
	tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if self, err := s.ts.Self(tctx); err == nil && self.Name != "" {
		s.mu.Lock()
		s.selfName = self.Name
		s.mu.Unlock()
		return self.Name
	}
	return ""
}

// SetReadyPeers supplies the probed list of peers that are actually running
// TailCarry. Once set, clipboard fanout targets only these peers instead of
// every online machine in the tailnet (avoiding 5s/15s firewall timeouts on
// NAS/VPS nodes that don't run TailCarry).
func (s *Syncer) SetReadyPeers(peers []tsclient.Peer) {
	cp := make([]tsclient.Peer, len(peers))
	copy(cp, peers)
	s.peerMu.Lock()
	s.hasReadyPeers = true
	s.readyPeers = cp
	s.peerMu.Unlock()
}

func (s *Syncer) onlinePeers(ctx context.Context) []tsclient.Peer {
	s.peerMu.Lock()
	if s.hasReadyPeers {
		out := make([]tsclient.Peer, len(s.readyPeers))
		copy(out, s.readyPeers)
		s.peerMu.Unlock()
		return out
	}
	if time.Since(s.peersAt) < peerCacheTTL && s.cachedPeers != nil {
		out := make([]tsclient.Peer, len(s.cachedPeers))
		copy(out, s.cachedPeers)
		s.peerMu.Unlock()
		return out
	}
	s.peerMu.Unlock()

	if s.ts == nil {
		return nil
	}

	tctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	peers, err := s.ts.Peers(tctx)
	if err != nil {
		return nil
	}
	var online []tsclient.Peer
	for _, p := range peers {
		if p.Online && !p.Self {
			online = append(online, p)
		}
	}
	s.peerMu.Lock()
	s.cachedPeers = online
	s.peersAt = time.Now()
	s.peerMu.Unlock()
	return online
}

func (s *Syncer) fanoutTimed(ctx context.Context, p Payload) (PushResult, int64, int64) {
	if s.pusher == nil {
		return PushResult{}, 0, 0
	}
	peersStart := time.Now()
	peers := s.onlinePeers(ctx)
	peersMs := time.Since(peersStart).Milliseconds()
	if len(peers) == 0 {
		return PushResult{}, peersMs, 0
	}
	// Attach peersMs to the outbound payload timing so the receiver sees it too.
	if p.Timing != nil {
		tCopy := *p.Timing
		tCopy.PeersMs = peersMs
		p.Timing = &tCopy
	} else {
		p.Timing = &Timing{PeersMs: peersMs}
	}

	timeout := 5 * time.Second
	if p.Type == TypeImage {
		timeout = 15 * time.Second
	}

	var (
		wg            sync.WaitGroup
		mu            sync.Mutex
		result        PushResult
		maxSuccessRTT int64
	)
	for _, peer := range peers {
		wg.Add(1)
		go func(target tsclient.Peer) {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			peerStart := time.Now()
			if err := s.pusher.PushClipboard(pctx, target, p); err != nil {
				mu.Lock()
				result.FailedCount++
				mu.Unlock()
				return
			}
			rtt := time.Since(peerStart).Milliseconds()
			if rtt < 1 {
				rtt = 1
			}
			mu.Lock()
			result.SentPeers = append(result.SentPeers, target.Name)
			if rtt > maxSuccessRTT {
				maxSuccessRTT = rtt
			}
			mu.Unlock()
		}(peer)
	}
	wg.Wait()
	return result, peersMs, maxSuccessRTT
}

// idRing is a bounded FIFO set of recently seen event IDs.
type idRing struct {
	cap   int
	order []string
	set   map[string]struct{}
}

func newIDRing(capacity int) *idRing {
	return &idRing{
		cap: capacity,
		set: make(map[string]struct{}, capacity),
	}
}

func (r *idRing) Has(id string) bool {
	_, ok := r.set[id]
	return ok
}

func (r *idRing) Add(id string) {
	if _, ok := r.set[id]; ok {
		return
	}
	if len(r.order) >= r.cap {
		oldest := r.order[0]
		r.order = r.order[1:]
		delete(r.set, oldest)
	}
	r.order = append(r.order, id)
	r.set[id] = struct{}{}
}
