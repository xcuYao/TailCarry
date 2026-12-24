//go:build windows

package i18n

import "syscall"

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultUILanguage   = kernel32.NewProc("GetUserDefaultUILanguage")
)

// DetectOSLanguage queries the Windows user UI language via GetUserDefaultUILanguage.
func DetectOSLanguage() string {
	r, _, _ := procGetUserDefaultUILanguage.Call()
	// Primary language ID is lower 10 bits; LANG_CHINESE = 0x04.
	if (r & 0x3FF) == 0x04 {
		return LangZH
	}
	return LangEN
}
