//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package aiauto

import "os"

func openLock(string) (*os.File, error) { return nil, ErrUnavailable }
