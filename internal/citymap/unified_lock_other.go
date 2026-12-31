//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package citymap

import (
	"errors"
	"os"
)

func openUnifiedLock(string) (*os.File, error) {
	return nil, errors.New("durable unified research locking is unsupported on this platform")
}
