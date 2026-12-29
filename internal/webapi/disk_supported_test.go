//go:build linux || windows

package webapi

import "testing"

func TestDiskUsageRealFilesystem(t *testing.T) {
	total, avail, err := diskUsage(t.TempDir())
	if err != nil || total == 0 || avail == 0 || avail > total {
		t.Fatalf("diskUsage = total %d avail %d err %v", total, avail, err)
	}
}
