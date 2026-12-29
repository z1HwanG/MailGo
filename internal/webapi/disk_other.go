//go:build !linux && !windows

package webapi

import "errors"

func diskUsage(path string) (uint64, uint64, error) {
	return 0, 0, errors.New("disk space collection is unsupported on this platform")
}
