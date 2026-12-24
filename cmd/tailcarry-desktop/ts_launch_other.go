//go:build !darwin && !windows

package main

import "errors"

func launchTailscaleApp() error {
	return errors.New("please start tailscaled / Tailscale manually on this OS")
}
