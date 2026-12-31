//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package citymap

import (
	"errors"
	"os"
	"syscall"
)

// Hold an OS advisory lock for exactly one process per persistent store.
// A crash releases the lock automatically; the next process recovers
// outstanding reservations as unknown, never as eligible retries.
func openUnifiedLock(path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, errors.New("unified research store already owned")
	}
	return f, nil
}
