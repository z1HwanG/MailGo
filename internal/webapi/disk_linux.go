//go:build linux

package webapi

import (
	"errors"
	"syscall"
)

func diskUsage(path string) (uint64, uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0, err
	}
	bsize := uint64(stat.Bsize)
	total := stat.Blocks * bsize
	avail := stat.Bavail * bsize
	if total == 0 {
		return 0, 0, errors.New("filesystem reports zero total bytes")
	}
	return total, avail, nil
}
