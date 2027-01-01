//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package mediaaudit

import (
	"os"
	"syscall"
)

// OpenChild refuses a symlink or a blocking FIFO replacement between stat and
// open. Callers must additionally verify a regular descriptor and identity.
func OpenChild(root *os.Root, name string) (*os.File, error) {
	if root == nil || !safeName(name) {
		return nil, os.ErrInvalid
	}
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
