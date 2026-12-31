//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package httpapi

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
)

// Exclusive across rolling server processes sharing the persistent volume.
// The lock protects new physical requests; verified immutable bytes remain readable.
func lockCuratedSource(ctx context.Context, path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if ctx.Err() != nil {
			f.Close()
			return nil, ctx.Err()
		}
		e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if e == nil {
			return f, nil
		}
		if !errors.Is(e, syscall.EWOULDBLOCK) && !errors.Is(e, syscall.EAGAIN) {
			f.Close()
			return nil, e
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}
