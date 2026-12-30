//go:build !windows

package settings

import (
	"os"
	"syscall"
)

func lockManagedEnvFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
}

func unlockManagedEnvFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
