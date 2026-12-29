//go:build windows

package webapi

import (
	"errors"
	"syscall"
	"unsafe"
)

var getDiskFreeSpaceExProc = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

func diskUsage(path string) (uint64, uint64, error) {
	dir, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var avail, total, totalFree uint64
	r1, _, callErr := getDiskFreeSpaceExProc.Call(
		uintptr(unsafe.Pointer(dir)),
		uintptr(unsafe.Pointer(&avail)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r1 == 0 {
		if callErr != nil {
			return 0, 0, callErr
		}
		return 0, 0, errors.New("GetDiskFreeSpaceEx failed")
	}
	if total == 0 {
		return 0, 0, errors.New("filesystem reports zero total bytes")
	}
	return total, avail, nil
}
