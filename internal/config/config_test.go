package config

import (
	"path/filepath"
	"testing"
)

func TestLoadSaveConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tailcarry", "config.json")
	cfg, err := LoadFrom(p)
	if err != nil || cfg.Inbox != "" {
		t.Fatalf("missing file load = (%+v, %v)", cfg, err)
	}
	want := Config{Inbox: "/tmp/my-inbox", SSHUsers: map[string]string{"my-nas": "admin"}}
	if err := SaveTo(p, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(p)
	if err != nil || got.Inbox != want.Inbox || got.SSHUsers["my-nas"] != "admin" {
		t.Fatalf("roundtrip = (%+v, %v), want %+v", got, err, want)
	}
	if got.EffectiveShowTray("darwin") {
		t.Fatalf("darwin default should be false")
	}
	if !got.EffectiveShowTray("windows") {
		t.Fatalf("windows default should be true")
	}
	tr := true
	want.ShowTray = &tr
	if err := SaveTo(p, want); err != nil {
		t.Fatal(err)
	}
	got2, err := LoadFrom(p)
	if err != nil || !got2.EffectiveShowTray("darwin") {
		t.Fatalf("expected ShowTray=true override on darwin, got (%+v, %v)", got2, err)
	}

	// Clipboard defaults when unset
	if got2.Clipboard.Enabled {
		t.Fatalf("clipboard default Enabled should be false")
	}
	if got2.Clipboard.EffectiveMode() != ClipboardModeAuto {
		t.Fatalf("clipboard default mode = %q, want %q", got2.Clipboard.EffectiveMode(), ClipboardModeAuto)
	}
	if got2.Clipboard.EffectiveMaxImageMB() != DefaultMaxImageMB {
		t.Fatalf("clipboard default max_image_mb = %d, want %d", got2.Clipboard.EffectiveMaxImageMB(), DefaultMaxImageMB)
	}

	want.Clipboard = ClipboardConfig{Enabled: true, Mode: ClipboardModeManual, MaxImageMB: 50}
	if err := SaveTo(p, want); err != nil {
		t.Fatal(err)
	}
	got3, err := LoadFrom(p)
	if err != nil {
		t.Fatal(err)
	}
	if !got3.Clipboard.Enabled || got3.Clipboard.EffectiveMode() != ClipboardModeManual || got3.Clipboard.EffectiveMaxImageMB() != 50 {
		t.Fatalf("clipboard roundtrip = %+v, want %+v", got3.Clipboard, want.Clipboard)
	}
}
