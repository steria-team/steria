//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package httpapi

import (
	"context"
	"errors"
	"os"
)

func lockCuratedSource(context.Context, string) (*os.File, error) {
	return nil, errors.New("persistent curated source lock unavailable")
}
