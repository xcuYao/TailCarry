//go:build !darwin && !windows

package i18n

// DetectOSLanguage falls back to POSIX locale environment variables.
func DetectOSLanguage() string {
	return detectEnvLanguage()
}
