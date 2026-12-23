//go:build darwin

package main

import (
	"log"
	"os"
	"path/filepath"
	"syscall"
)

// initDesktopLog redirects stderr (including Go panics and ObjC runtime messages)
// to ~/Library/Logs/TailCarry/desktop.log when launched outside a terminal.
func initDesktopLog() {
	if st, err := os.Stderr.Stat(); err == nil && (st.Mode()&os.ModeCharDevice) != 0 {
		return // attached to a terminal
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	dir := filepath.Join(home, "Library", "Logs", "TailCarry")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	p := filepath.Join(dir, "desktop.log")
	if st, err := os.Stat(p); err == nil && st.Size() > 2<<20 {
		_ = os.Truncate(p, 0)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_ = syscall.Dup2(int(f.Fd()), int(os.Stderr.Fd()))
	log.SetOutput(f)
}
