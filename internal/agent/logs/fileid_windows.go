//go:build windows

package logs

import "os"

// fileIdentity relies on offset/size truncation checks on Windows, where the
// portable os.FileInfo does not expose Unix device and inode numbers.
func fileIdentity(info os.FileInfo) (uint64, uint64) {
	return 0, 0
}
