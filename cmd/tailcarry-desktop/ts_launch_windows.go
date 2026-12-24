//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

func launchTailscaleApp() error {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	candidates := []string{
		filepath.Join(pf, "Tailscale", "tailscale-ipn.exe"),
		filepath.Join(pf, "Tailscale IPN", "tailscale-ipn.exe"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return exec.Command(c).Start()
		}
	}
	return exec.Command("cmd", "/c", "start", "", "tailscale-ipn").Start()
}
