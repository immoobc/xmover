//go:build windows

package cleanup

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	kernel32    = syscall.NewLazyDLL("kernel32.dll")
	moveFileExW = kernel32.NewProc("MoveFileExW")
)

const movefileDelayUntilReboot = 0x00000004

// scheduleDeferredDeletion uses MoveFileEx with MOVEFILE_DELAY_UNTIL_REBOOT
// to schedule locked files for deletion on next Windows startup.
func scheduleDeferredDeletion(paths []string) error {
	var firstErr error
	for _, p := range paths {
		src, err := syscall.UTF16PtrFromString(p)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("utf16 convert %q: %w", p, err)
			}
			continue
		}
		ret, _, callErr := moveFileExW.Call(
			uintptr(unsafe.Pointer(src)),
			0, // nil destination = delete
			movefileDelayUntilReboot,
		)
		if ret == 0 {
			if firstErr == nil {
				firstErr = fmt.Errorf("MoveFileEx %q: %w", p, callErr)
			}
		}
	}
	return firstErr
}
