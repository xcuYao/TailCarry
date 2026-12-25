// Package config persists lightweight user preferences for tailcarry-desktop
// in the OS user config directory, with automatic fallback to legacy tsdrop config.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Clipboard sync mode constants and defaults.
const (
	ClipboardModeAuto   = "auto"
	ClipboardModeManual = "manual"
	DefaultMaxImageMB   = 20
)

// ClipboardConfig holds user preferences for cross-device clipboard sync.
type ClipboardConfig struct {
	Enabled    bool   `json:"enabled"`
	Mode       string `json:"mode,omitempty"`         // "auto" (default) | "manual"
	MaxImageMB int    `json:"max_image_mb,omitempty"` // default 20
}

// EffectiveMode returns the normalized sync mode ("auto" or "manual").
func (c ClipboardConfig) EffectiveMode() string {
	if c.Mode == ClipboardModeManual {
		return ClipboardModeManual
	}
	return ClipboardModeAuto
}

// EffectiveMaxImageMB returns the configured image size limit in MB, defaulting to 20.
func (c ClipboardConfig) EffectiveMaxImageMB() int {
	if c.MaxImageMB > 0 {
		return c.MaxImageMB
	}
	return DefaultMaxImageMB
}

// Config holds user-configurable settings.
type Config struct {
	Inbox           string            `json:"inbox,omitempty"`
	SSHUsers        map[string]string `json:"sshUsers,omitempty"`
	ShowTray        *bool             `json:"showTray,omitempty"`
	Language        string            `json:"language,omitempty"` // "" / "auto" | "zh-CN" | "en"
	AllowAllTailnet bool              `json:"allowAllTailnet,omitempty"`
	Clipboard       ClipboardConfig   `json:"clipboard,omitempty"`
}

// DefaultShowTray returns the platform default for showing the system tray / menu bar icon:
// hidden by default on macOS, shown by default on Windows and Linux.
func DefaultShowTray(goos string) bool {
	return goos != "darwin"
}

// EffectiveShowTray returns the configured tray preference or the platform default.
func (c Config) EffectiveShowTray(goos string) bool {
	if c.ShowTray != nil {
		return *c.ShowTray
	}
	return DefaultShowTray(goos)
}

// Path returns the config.json path inside os.UserConfigDir().
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tailcarry", "config.json"), nil
}

// LegacyPath returns the legacy tsdrop config.json path for smooth migration.
func LegacyPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tsdrop", "config.json"), nil
}

// Load reads config.json; if the new TailCarry config does not exist yet, it
// transparently falls back to the legacy tsdrop config so user preferences
// (such as custom inbox path and SSH users) are preserved.
func Load() (Config, error) {
	p, err := Path()
	if err != nil {
		return Config{}, err
	}
	if _, statErr := os.Stat(p); os.IsNotExist(statErr) {
		if legacy, lerr := LegacyPath(); lerr == nil {
			if _, lstat := os.Stat(legacy); lstat == nil {
				return LoadFrom(legacy)
			}
		}
	}
	return LoadFrom(p)
}

// LoadFrom reads a config file from path.
func LoadFrom(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Save writes cfg to the default config path.
func Save(cfg Config) error {
	p, err := Path()
	if err != nil {
		return err
	}
	return SaveTo(p, cfg)
}

// SaveTo writes cfg atomically to path.
func SaveTo(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
