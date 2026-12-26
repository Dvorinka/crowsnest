//go:build !windows

package logs

import (
	"os"
	"syscall"
)

// fileIdentity returns the device and inode numbers for rotation detection.
func fileIdentity(info os.FileInfo) (uint64, uint64) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), uint64(st.Ino)
	}
	return 0, 0
}
