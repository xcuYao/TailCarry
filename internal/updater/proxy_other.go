//go:build !darwin

package updater

func readSystemProxy() systemProxy {
	return systemProxy{}
}
