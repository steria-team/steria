//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package mediaaudit

import (
	"os"
	"syscall"
)

// OpenChild accepts only one stable regular child in a trusted os.Root.
// O_NONBLOCK makes a raced-in FIFO nonblocking; os.Root may resolve safe
// symlinks internally despite O_NOFOLLOW, so verify path and descriptor before
// returning. The caller still checks identity against its original stat and
// after the bounded read.
func OpenChild(root *os.Root, name string) (*os.File, error) {
	if root == nil || !safeName(name) {
		return nil, os.ErrInvalid
	}
	before, e := root.Lstat(name)
	if e != nil || !before.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	f, e := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	info, e := f.Stat()
	after, ae := root.Lstat(name)
	if e != nil || ae != nil || !info.Mode().IsRegular() || !after.Mode().IsRegular() || !os.SameFile(before, info) || !os.SameFile(before, after) {
		f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
}
