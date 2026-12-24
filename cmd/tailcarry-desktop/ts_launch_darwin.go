//go:build darwin

package main

import "os/exec"

func launchTailscaleApp() error {
	return exec.Command("open", "-a", "Tailscale").Start()
}
