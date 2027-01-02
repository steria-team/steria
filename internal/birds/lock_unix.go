//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package birds

import (
	"os"
	"syscall"
)

// Hold this descriptor until both synchronization workers have exited.
// Never unlink the lock file: another process may already have opened it.
func lockBirdSync(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
