package clipboard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"testing"
	"time"

	"tailcarry/internal/config"
	"tailcarry/internal/tsclient"
)

type fakeBackend struct {
	mu          sync.Mutex
	supported   bool
	changeCount uint64
	item        Item
	readErr     error
	writeErr    error
	writes      int
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{supported: true}
}

func (f *fakeBackend) Supported() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.supported
}

func (f *fakeBackend) ChangeCount() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changeCount
}

func (f *fakeBackend) Read(maxImageBytes int64) (Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return Item{}, f.readErr
	}
	if len(f.item.Data) == 0 {
		return Item{}, ErrEmpty
	}
	if f.item.Type == TypeImage && maxImageBytes > 0 && int64(len(f.item.Data)) > maxImageBytes {
		return Item{}, ErrTooLarge
	}
	cp := make([]byte, len(f.item.Data))
	copy(cp, f.item.Data)
	return Item{Type: f.item.Type, Data: cp}, nil
}

func (f *fakeBackend) Write(it Item) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return f.writeErr
	}
	cp := make([]byte, len(it.Data))
	copy(cp, it.Data)
	f.item = Item{Type: it.Type, Data: cp}
	f.changeCount++
	f.writes++
	return nil
}

func (f *fakeBackend) simulateUserCopy(it Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readErr = nil
	cp := make([]byte, len(it.Data))
	copy(cp, it.Data)
	f.item = Item{Type: it.Type, Data: cp}
	f.changeCount++
}

func (f *fakeBackend) simulateSensitiveCopy() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readErr = ErrSensitive
	f.changeCount++
}

type recordingPusher struct {
	mu      sync.Mutex
	pushes  []pushedCall
	forward map[string]*Syncer
}

type pushedCall struct {
	to      string
	payload Payload
}

func (r *recordingPusher) PushClipboard(ctx context.Context, to tsclient.Peer, p Payload) error {
	r.mu.Lock()
	r.pushes = append(r.pushes, pushedCall{to: to.Name, payload: p})
	target := r.forward[to.Name]
	r.mu.Unlock()
	if target != nil {
		return target.ReceivePayload(ctx, tsclient.Peer{Name: p.Origin}, p)
	}
	return nil
}

func (r *recordingPusher) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.pushes)
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestLoopPreventionAndReCopy(t *testing.T) {
	be := newFakeBackend()
	pusher := &recordingPusher{}
	ts := &tsclient.Fake{
		SelfPeer: tsclient.Peer{Name: "mac", Self: true},
		PeerList: []tsclient.Peer{
			{Name: "win-pc", Online: true, IPs: []netip.Addr{netip.MustParseAddr("100.64.0.2")}},
		},
	}
	s := NewSyncer(Options{
		Backend: be,
		TS:      ts,
		Pusher:  pusher,
		Config:  config.ClipboardConfig{Enabled: true, Mode: config.ClipboardModeAuto},
		Logf:    func(string, ...any) {},
	})

	// Receive from win-pc.
	p := EncodePayload("win-pc-1", "win-pc", time.Now().UnixMilli(), Item{Type: TypeText, Data: []byte("hello from win")})
	if err := s.ReceivePayload(context.Background(), tsclient.Peer{Name: "win-pc"}, p); err != nil {
		t.Fatalf("ReceivePayload: %v", err)
	}
	// Simulate OS bumping changeCount one extra time after write (like Windows multi-format write).
	be.mu.Lock()
	be.changeCount++
	be.mu.Unlock()

	s.PollOnce(context.Background())
	time.Sleep(40 * time.Millisecond)
	if pusher.count() != 0 {
		t.Fatalf("expected 0 pushes on echo, got %d", pusher.count())
	}

	// Now user explicitly re-copies the exact same text on mac: must be treated as a new event!
	be.simulateUserCopy(Item{Type: TypeText, Data: []byte("hello from win")})
	s.PollOnce(context.Background())
	waitFor(t, time.Second, func() bool { return pusher.count() == 1 })
}

func TestThreeDeviceNoAmplification(t *testing.T) {
	ctx := context.Background()
	beA, beB, beC := newFakeBackend(), newFakeBackend(), newFakeBackend()
	pA := tsclient.Peer{Name: "dev-a", Online: true, IPs: []netip.Addr{netip.MustParseAddr("100.64.0.1")}}
	pB := tsclient.Peer{Name: "dev-b", Online: true, IPs: []netip.Addr{netip.MustParseAddr("100.64.0.2")}}
	pC := tsclient.Peer{Name: "dev-c", Online: true, IPs: []netip.Addr{netip.MustParseAddr("100.64.0.3")}}

	mesh := &recordingPusher{forward: map[string]*Syncer{}}
	mk := func(be *fakeBackend, self tsclient.Peer, peers ...tsclient.Peer) *Syncer {
		return NewSyncer(Options{
			Backend: be,
			TS:      &tsclient.Fake{SelfPeer: self, PeerList: peers},
			Pusher:  mesh,
			Config:  config.ClipboardConfig{Enabled: true, Mode: config.ClipboardModeAuto},
			Logf:    func(string, ...any) {},
		})
	}
	sA := mk(beA, pA, pB, pC)
	sB := mk(beB, pB, pA, pC)
	sC := mk(beC, pC, pA, pB)
	mesh.forward["dev-a"] = sA
	mesh.forward["dev-b"] = sB
	mesh.forward["dev-c"] = sC

	// Copy on A.
	beA.simulateUserCopy(Item{Type: TypeText, Data: []byte("mesh test 中文")})
	sA.PollOnce(ctx)
	waitFor(t, time.Second, func() bool { return mesh.count() == 2 })

	// Poll B and C — neither should forward!
	sB.PollOnce(ctx)
	sC.PollOnce(ctx)
	time.Sleep(50 * time.Millisecond)

	if mesh.count() != 2 {
		t.Fatalf("expected exactly 2 pushes (A->B, A->C), got %d", mesh.count())
	}
	if beB.writes != 1 || beC.writes != 1 {
		t.Fatalf("expected 1 write each on B (%d) and C (%d)", beB.writes, beC.writes)
	}
	if string(beB.item.Data) != "mesh test 中文" || string(beC.item.Data) != "mesh test 中文" {
		t.Fatalf("unexpected clipboard content on B=%q C=%q", beB.item.Data, beC.item.Data)
	}

	// Duplicate delivery of the exact same event ID must be ignored.
	dup := mesh.pushes[0].payload
	if err := sB.ReceivePayload(ctx, pA, dup); err != nil {
		t.Fatalf("dup ReceivePayload: %v", err)
	}
	if beB.writes != 1 {
		t.Fatalf("duplicate event ID should not rewrite clipboard, writes=%d", beB.writes)
	}
}

func TestLastWriterWinsAndSensitiveSkip(t *testing.T) {
	ctx := context.Background()
	be := newFakeBackend()
	pusher := &recordingPusher{}
	s := NewSyncer(Options{
		Backend: be,
		TS: &tsclient.Fake{
			SelfPeer: tsclient.Peer{Name: "mac", Self: true},
			PeerList: []tsclient.Peer{{Name: "win", Online: true}},
		},
		Pusher: pusher,
		Config: config.ClipboardConfig{Enabled: true, Mode: config.ClipboardModeAuto, MaxImageMB: 1},
		Logf:   func(string, ...any) {},
	})

	now := time.Now().UnixMilli()
	newer := EncodePayload("win-2", "win", now+5000, Item{Type: TypeText, Data: []byte("newer")})
	older := EncodePayload("win-1", "win", now+1000, Item{Type: TypeText, Data: []byte("older")})

	if err := s.ReceivePayload(ctx, tsclient.Peer{Name: "win"}, newer); err != nil {
		t.Fatal(err)
	}
	if err := s.ReceivePayload(ctx, tsclient.Peer{Name: "win"}, older); err != nil {
		t.Fatal(err)
	}
	if string(be.item.Data) != "newer" {
		t.Fatalf("older event overwrote newer: got %q", be.item.Data)
	}

	// Sensitive content is skipped in both auto poll and manual push.
	be.simulateSensitiveCopy()
	s.PollOnce(ctx)
	time.Sleep(30 * time.Millisecond)
	if pusher.count() != 0 {
		t.Fatalf("sensitive content should not be pushed in auto mode")
	}
	if _, err := s.PushNow(ctx); !errors.Is(err, ErrSensitive) {
		t.Fatalf("PushNow on sensitive content = %v, want ErrSensitive", err)
	}

	// Oversized image (>1MB) rejected on receive.
	big := EncodePayload("win-3", "win", now+9000, Item{Type: TypeImage, Data: bytes.Repeat([]byte{0x89}, (1<<20)+10)})
	if err := s.ReceivePayload(ctx, tsclient.Peer{Name: "win"}, big); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized image = %v, want ErrTooLarge", err)
	}
}

func TestDisabledAndManualModeAndHistory(t *testing.T) {
	ctx := context.Background()
	be := newFakeBackend()
	pusher := &recordingPusher{}
	s := NewSyncer(Options{
		Backend: be,
		TS: &tsclient.Fake{
			SelfPeer: tsclient.Peer{Name: "mac", Self: true},
			PeerList: []tsclient.Peer{
				{Name: "win", Online: true},
				{Name: "offline-pc", Online: false},
			},
		},
		Pusher: pusher,
		Config: config.ClipboardConfig{Enabled: false, Mode: config.ClipboardModeAuto},
		Logf:   func(string, ...any) {},
	})

	// Disabled: rejects receive & current pull.
	p := EncodePayload("win-1", "win", time.Now().UnixMilli(), Item{Type: TypeText, Data: []byte("x")})
	if err := s.ReceivePayload(ctx, tsclient.Peer{Name: "win"}, p); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled ReceivePayload = %v, want ErrDisabled", err)
	}
	if _, err := s.CurrentPayload(ctx); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled CurrentPayload = %v, want ErrDisabled", err)
	}

	// Switch to manual mode: local copy records history but does NOT auto-push.
	s.UpdateConfig(ctx, config.ClipboardConfig{Enabled: true, Mode: config.ClipboardModeManual})
	for i := 1; i <= 25; i++ {
		be.simulateUserCopy(Item{Type: TypeText, Data: []byte(fmt.Sprintf("item-%d", i))})
		s.PollOnce(ctx)
	}
	time.Sleep(30 * time.Millisecond)
	if pusher.count() != 0 {
		t.Fatalf("manual mode should not auto-push, got %d", pusher.count())
	}

	// History capped at 20, newest first.
	hist := s.History()
	if len(hist) != DefaultHistoryLimit {
		t.Fatalf("history len = %d, want %d", len(hist), DefaultHistoryLimit)
	}
	if string(hist[0].Data) != "item-25" || string(hist[19].Data) != "item-6" {
		t.Fatalf("unexpected history bounds: first=%q last=%q", hist[0].Data, hist[19].Data)
	}

	// Selecting an older history item writes it to clipboard without pushing, and promotes it to top.
	chosen, err := s.UseHistory(hist[10].ID)
	if err != nil {
		t.Fatalf("UseHistory: %v", err)
	}
	if string(be.item.Data) != string(chosen.Data) {
		t.Fatalf("clipboard not updated to chosen history item")
	}
	s.PollOnce(ctx)
	if pusher.count() != 0 {
		t.Fatalf("UseHistory should not trigger push")
	}
	if s.History()[0].Hash != chosen.Hash {
		t.Fatalf("chosen item should be promoted to top of history")
	}

	// Manual PushNow only pushes to online peers (skips offline-pc).
	res, err := s.PushNow(ctx)
	if err != nil {
		t.Fatalf("PushNow: %v", err)
	}
	if len(res.SentPeers) != 1 || res.SentPeers[0] != "win" {
		t.Fatalf("SentPeers = %v, want [win]", res.SentPeers)
	}

	// Pinning an entry keeps it at the top and protects it from eviction.
	pinTarget := s.History()[5]
	pinned, ok := s.TogglePinHistory(pinTarget.ID)
	if !ok || !pinned {
		t.Fatalf("TogglePinHistory = (%v, %v), want (true, true)", pinned, ok)
	}
	for i := 26; i <= 50; i++ {
		be.simulateUserCopy(Item{Type: TypeText, Data: []byte(fmt.Sprintf("item-%d", i))})
		s.PollOnce(ctx)
	}
	histAfter := s.History()
	if len(histAfter) != DefaultHistoryLimit {
		t.Fatalf("history len after pin+evict = %d, want %d", len(histAfter), DefaultHistoryLimit)
	}
	if !histAfter[0].Pinned || histAfter[0].ID != pinTarget.ID {
		t.Fatalf("pinned item was not kept at top: got %+v", histAfter[0])
	}
}
