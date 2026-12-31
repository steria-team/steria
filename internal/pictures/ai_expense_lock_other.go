//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package pictures

import "os"

// Refuse paid dispatch on a platform without the single-writer store lock.
func lockAIExpenses(path string) (*os.File, error) {
	return nil, ErrAIExpenseUnavailable
}
