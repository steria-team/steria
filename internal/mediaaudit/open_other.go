//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package mediaaudit

import "os"

// No proven nonblocking/no-follow open for this platform. Fail closed.
func OpenChild(root *os.Root, name string) (*os.File, error) { return nil, os.ErrInvalid }
