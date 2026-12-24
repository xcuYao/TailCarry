//go:build darwin

package i18n

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// DetectOSLanguage reads macOS preferred UI language via `defaults read -g AppleLanguages`.
func DetectOSLanguage() string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "defaults", "read", "-g", "AppleLanguages").Output()
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			s := strings.TrimSpace(line)
			s = strings.Trim(s, `()," `)
			if s == "" {
				continue
			}
			if strings.HasPrefix(strings.ToLower(s), "zh") {
				return LangZH
			}
			return LangEN
		}
	}
	return detectEnvLanguage()
}
