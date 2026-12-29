//go:build !linux && !windows

package webapi

import (
	"strings"
	"testing"
)

func TestDiskUsageRealFilesystem(t *testing.T) {
	total, avail, err := diskUsage(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "unsupported") || total != 0 || avail != 0 {
		t.Fatalf("unsupported platform diskUsage = total %d avail %d err %v", total, avail, err)
	}
}
