//go:build windows

package updater

import (
	"syscall"
	"unsafe"
)

const (
	shcneUpdateItem   = 0x00002000
	shcneAssocChanged = 0x08000000
	shcnfIDList       = 0x0000
	shcnfPathW        = 0x0005
)

var (
	shell32            = syscall.NewLazyDLL("shell32.dll")
	procSHChangeNotify = shell32.NewProc("SHChangeNotify")
)

// notifyShellIconChanged asks Windows Explorer to invalidate its cached icon
// for exe and refresh desktop/taskbar shortcuts immediately after an in-place update.
func notifyShellIconChanged(exePath string) {
	if p, err := syscall.UTF16PtrFromString(exePath); err == nil {
		procSHChangeNotify.Call(shcneUpdateItem, shcnfPathW, uintptr(unsafe.Pointer(p)), 0)
	}
	procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}
