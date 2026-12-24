// Package i18n provides lightweight, zero-dependency Chinese/English
// localization with automatic OS language detection and live switching.
package i18n

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
)

const (
	LangAuto = "auto"
	LangZH   = "zh-CN"
	LangEN   = "en"
)

var current atomic.Value

func init() {
	current.Store(LangEN)
}

// Normalize maps a user preference or locale string to "auto", "zh-CN", or "en".
func NormalizePref(pref string) string {
	p := strings.ToLower(strings.TrimSpace(pref))
	switch {
	case p == "" || p == "auto":
		return LangAuto
	case strings.HasPrefix(p, "zh"):
		return LangZH
	default:
		return LangEN
	}
}

// Set configures the active UI language from a preference ("", "auto", "zh-CN", "en").
// Returns the resolved active language ("zh-CN" or "en").
func Set(pref string) string {
	norm := NormalizePref(pref)
	resolved := norm
	if norm == LangAuto {
		resolved = DetectOSLanguage()
	}
	current.Store(resolved)
	return resolved
}

// Current returns the currently active language ("zh-CN" or "en").
func Current() string {
	if v, ok := current.Load().(string); ok && v != "" {
		return v
	}
	return LangEN
}

// IsZH reports whether the active language is Chinese.
func IsZH() bool {
	return Current() == LangZH
}

// T returns the localized string for key in the active language.
func T(key string) string {
	lang := Current()
	if m, ok := catalog[lang]; ok {
		if s, ok := m[key]; ok {
			return s
		}
	}
	if s, ok := catalog[LangEN][key]; ok {
		return s
	}
	if s, ok := catalog[LangZH][key]; ok {
		return s
	}
	return key
}

// Tf formats a localized string for key with fmt.Sprintf arguments.
func Tf(key string, args ...any) string {
	return fmt.Sprintf(T(key), args...)
}

func detectEnvLanguage() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.ToLower(strings.TrimSpace(os.Getenv(k))); v != "" {
			if strings.HasPrefix(v, "zh") {
				return LangZH
			}
			return LangEN
		}
	}
	return LangEN
}
