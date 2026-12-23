//go:build darwin

package updater

import (
	"context"
	"os/exec"
	"time"
)

func readSystemProxy() systemProxy {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "scutil", "--proxy").Output()
	if err != nil {
		return systemProxy{}
	}
	return parseScutilProxy(string(out))
}
