//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package birds

import "os"

// Unknown lock semantics must not permit duplicate background writes.
func lockBirdSync(string) (*os.File, error) { return nil, errSource }
