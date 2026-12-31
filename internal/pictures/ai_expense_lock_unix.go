//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package pictures

import (
	"errors"
	"os"
	"syscall"
)

func lockAIExpenses(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, ErrAIExpenseUnavailable
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errAIExpenseLockBusy
		}
		return nil, ErrAIExpenseUnavailable
	}
	return f, nil
}
