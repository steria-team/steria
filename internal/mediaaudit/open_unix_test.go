//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package mediaaudit

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestReadOnlyByteFingerprintRejectFIFO(t *testing.T) {
	d := t.TempDir()
	if e := syscall.Mkfifo(filepath.Join(d, "fifo"), 0600); e != nil {
		t.Fatal(e)
	}
	r, e := os.OpenRoot(d)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if f, e := OpenChild(r, "fifo"); e == nil {
		f.Close()
		t.Fatal("FIFO opened")
	}
	if b := File(r, "fifo"); b.State != "invalid_path" {
		t.Fatal(b)
	}
}
