package peerapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"tailcarry/internal/clipboard"
	"tailcarry/internal/config"
	"tailcarry/internal/events"
	"tailcarry/internal/peerapi"
	"tailcarry/internal/sender"
	"tailcarry/internal/tsclient"
)

func newTestServer(t *testing.T, allow string, trust func(netip.Addr) bool) (*httptest.Server, string, *tsclient.Fake) {
	t.Helper()
	dir := t.TempDir()
	st, err := peerapi.NewStore(dir, 10<<20)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := events.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fake := &tsclient.Fake{
		SelfPeer: tsclient.Peer{Name: "mac", OS: "macOS", IPs: []netip.Addr{netip.MustParseAddr("100.64.0.10")}, Self: true},
		PeerList: []tsclient.Peer{
			{Name: "win-pc", OS: "windows", Login: "alice@example.com", IPs: []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")}},
		},
	}
	srv := &peerapi.Server{
		TS:        fake,
		Store:     st,
		Events:    ev,
		Allow:     peerapi.ParseAllowList(allow),
		Version:   "test",
		TrustAddr: trust,
		Logf:      func(string, ...any) {},
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, dir, fake
}

func TestAuthRejection(t *testing.T) {
	// Default TrustAddr rejects 127.0.0.1 (non-Tailscale IP).
	ts, _, _ := newTestServer(t, "", nil)
	resp, err := http.Get(ts.URL + "/api/v1/hello")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-tailscale IP: got %d, want 403", resp.StatusCode)
	}

	// WhoIs failure rejects.
	ts2, _, fake2 := newTestServer(t, "", func(netip.Addr) bool { return true })
	fake2.PeerList = nil
	resp, err = http.Get(ts2.URL + "/api/v1/hello")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unknown whois: got %d, want 403", resp.StatusCode)
	}

	// AllowList mismatch rejects.
	ts3, _, _ := newTestServer(t, "my-nas,tag:server", func(netip.Addr) bool { return true })
	resp, err = http.Get(ts3.URL + "/api/v1/hello")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("allowlist mismatch: got %d, want 403", resp.StatusCode)
	}
}

func TestEndToEndSenderToPeerAPI(t *testing.T) {
	ts, dir, _ := newTestServer(t, "win-pc", func(netip.Addr) bool { return true })
	cli := &sender.Client{BaseURL: ts.URL, HTTPClient: ts.Client()}
	target := tsclient.Peer{Name: "mac"}
	ctx := context.Background()

	// Probe
	h, err := cli.Probe(ctx, target)
	if err != nil || h.App != "tsdrop" || h.Name != "mac" {
		t.Fatalf("Probe = (%+v, %v)", h, err)
	}

	// File
	srcDir := t.TempDir()
	payload := bytes.Repeat([]byte("tsdrop-payload-0123456789"), 2000)
	srcFile := filepath.Join(srcDir, "demo.bin")
	if err := os.WriteFile(srcFile, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	wantSum := sha256.Sum256(payload)
	wantHex := hex.EncodeToString(wantSum[:])

	var lastSent int64
	saved, err := cli.SendFile(ctx, target, srcFile, func(sent, total int64) {
		lastSent = sent
	})
	if err != nil {
		t.Fatalf("SendFile: %v", err)
	}
	if saved.Name != "demo.bin" || saved.SHA256 != wantHex || saved.Size != int64(len(payload)) {
		t.Fatalf("unexpected saved: %+v", saved)
	}
	if lastSent != int64(len(payload)) {
		t.Fatalf("progress lastSent=%d, want %d", lastSent, len(payload))
	}
	if gotBytes, err := os.ReadFile(filepath.Join(dir, saved.Name)); err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("saved file content mismatch (%v)", err)
	}
}

type memClipBackend struct {
	cc   uint64
	item clipboard.Item
}

func (m *memClipBackend) Supported() bool     { return true }
func (m *memClipBackend) ChangeCount() uint64 { return m.cc }
func (m *memClipBackend) Read(int64) (clipboard.Item, error) {
	if len(m.item.Data) == 0 {
		return clipboard.Item{}, clipboard.ErrEmpty
	}
	return m.item, nil
}
func (m *memClipBackend) Write(it clipboard.Item) error {
	m.item = it
	m.cc++
	return nil
}

func TestEndToEndClipboardPushAndPull(t *testing.T) {
	dir := t.TempDir()
	st, err := peerapi.NewStore(dir, 10<<20)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := events.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fake := &tsclient.Fake{
		SelfPeer: tsclient.Peer{Name: "mac", OS: "macOS", IPs: []netip.Addr{netip.MustParseAddr("100.64.0.10")}, Self: true},
		PeerList: []tsclient.Peer{
			{Name: "win-pc", OS: "windows", IPs: []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")}},
		},
	}
	be := &memClipBackend{}
	syncer := clipboard.NewSyncer(clipboard.Options{
		Backend: be,
		TS:      fake,
		Config:  config.ClipboardConfig{Enabled: true, Mode: config.ClipboardModeAuto},
		Logf:    func(string, ...any) {},
	})
	srv := &peerapi.Server{
		TS:        fake,
		Store:     st,
		Events:    ev,
		Clipboard: syncer,
		Allow:     peerapi.ParseAllowList("win-pc"),
		Version:   "test",
		TrustAddr: func(netip.Addr) bool { return true },
		Logf:      func(string, ...any) {},
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	cli := &sender.Client{BaseURL: ts.URL, HTTPClient: ts.Client()}
	target := tsclient.Peer{Name: "mac"}
	ctx := context.Background()

	// Push text
	wantItem := clipboard.Item{Type: clipboard.TypeText, Data: []byte("剪贴板同步测试")}
	p := clipboard.EncodePayload("win-pc-1", "win-pc", 1700000000000, wantItem)
	if err := cli.PushClipboard(ctx, target, p); err != nil {
		t.Fatalf("PushClipboard: %v", err)
	}
	if string(be.item.Data) != "剪贴板同步测试" {
		t.Fatalf("backend clipboard = %q", be.item.Data)
	}

	// GET /api/v1/clipboard must not expose local clipboard contents.
	resp, err := ts.Client().Get(ts.URL + "/api/v1/clipboard")
	if err != nil {
		t.Fatalf("GET /api/v1/clipboard: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("GET /api/v1/clipboard should be rejected, got 200")
	}

	// Disabled returns 403
	syncer.UpdateConfig(ctx, config.ClipboardConfig{Enabled: false})
	if err := cli.PushClipboard(ctx, target, p); err == nil {
		t.Fatalf("expected error when clipboard disabled")
	}
}

func TestSameOwnerDefaultAuth(t *testing.T) {
	dir := t.TempDir()
	st, err := peerapi.NewStore(dir, 10<<20)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := events.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	localIPs := []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")}
	makeSrv := func(self, caller tsclient.Peer, allowAll bool) *httptest.Server {
		fake := &tsclient.Fake{
			SelfPeer: self,
			PeerList: []tsclient.Peer{caller},
		}
		srv := &peerapi.Server{
			TS:              fake,
			Store:           st,
			Events:          ev,
			AllowAllTailnet: allowAll,
			Version:         "test",
			TrustAddr:       func(netip.Addr) bool { return true },
			Logf:            func(string, ...any) {},
		}
		return httptest.NewServer(srv.Handler())
	}

	selfPersonal := tsclient.Peer{Name: "nec", DNSName: "nec.tailc9246.ts.net", Login: "alice@example.com", IPs: []netip.Addr{netip.MustParseAddr("100.64.0.10")}, Self: true}
	selfTagged := tsclient.Peer{Name: "mac", DNSName: "mac.tailc9246.ts.net", Login: "tagged-devices", Tags: []string{"tag:home"}, IPs: []netip.Addr{netip.MustParseAddr("100.64.0.11")}, Self: true}

	// 1. Same owner untagged -> 200
	s1 := makeSrv(selfPersonal, tsclient.Peer{Name: "my-win", DNSName: "my-win.tailc9246.ts.net", Login: "alice@example.com", IPs: localIPs}, false)
	defer s1.Close()
	if resp, err := s1.Client().Get(s1.URL + "/api/v1/hello"); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("same-owner peer: err=%v status=%v, want 200", err, resp)
	}

	// 2. Same tailnet tagged peer (e.g. Mac with tag:home -> personal Windows) -> 200
	s2 := makeSrv(selfPersonal, tsclient.Peer{Name: "mac", DNSName: "mac.tailc9246.ts.net", Login: "tagged-devices", Tags: []string{"tag:home"}, IPs: localIPs}, false)
	defer s2.Close()
	if resp, err := s2.Client().Get(s2.URL + "/api/v1/hello"); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("same-tailnet tagged peer: err=%v status=%v, want 200", err, resp)
	}

	// 3. Personal Windows -> tagged Mac (same tailnet) -> 200
	s3 := makeSrv(selfTagged, tsclient.Peer{Name: "nec", DNSName: "nec.tailc9246.ts.net", Login: "alice@example.com", IPs: localIPs}, false)
	defer s3.Close()
	if resp, err := s3.Client().Get(s3.URL + "/api/v1/hello"); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("personal -> same-tailnet tagged self: err=%v status=%v, want 200", err, resp)
	}

	// 4. External shared device (different account & different tailnet) -> 403 by default
	s4 := makeSrv(selfPersonal, tsclient.Peer{Name: "friend-mac", DNSName: "friend-mac.tail99999.ts.net", Login: "bob@example.com", IPs: localIPs}, false)
	defer s4.Close()
	if resp, err := s4.Client().Get(s4.URL + "/api/v1/hello"); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("shared peer default: err=%v status=%v, want 403", err, resp)
	}

	// 5. External shared tagged device (different tailnet) -> 403 by default
	s5 := makeSrv(selfTagged, tsclient.Peer{Name: "ext-srv", DNSName: "ext-srv.tail99999.ts.net", Login: "tagged-devices", Tags: []string{"tag:server"}, IPs: localIPs}, false)
	defer s5.Close()
	if resp, err := s5.Client().Get(s5.URL + "/api/v1/hello"); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("external tagged peer default: err=%v status=%v, want 403", err, resp)
	}

	// 6. AllowAllTailnet=true -> external shared peer allowed (200)
	s6 := makeSrv(selfPersonal, tsclient.Peer{Name: "friend-mac", DNSName: "friend-mac.tail99999.ts.net", Login: "bob@example.com", IPs: localIPs}, true)
	defer s6.Close()
	if resp, err := s6.Client().Get(s6.URL + "/api/v1/hello"); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("shared peer with AllowAllTailnet: err=%v status=%v, want 200", err, resp)
	}
}
