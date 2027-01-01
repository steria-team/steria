package mediaaudit

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadOnlyByteFingerprint(t *testing.T) {
	raw := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x00}
	expected := fmt.Sprintf("%x", sha256.Sum256(raw))
	if b := Memory(raw, "image/jpeg"); b.State != "present" || b.SHA256 != expected || b.Size != int64(len(raw)) {
		t.Fatal(b)
	}
	if b := Memory(raw, "image/png"); b.State != "invalid_type" {
		t.Fatal(b)
	}
	if b := Memory(nil, "image/jpeg"); b.State != "invalid_size" {
		t.Fatal(b)
	}
	if b := Memory([]byte(strings.Repeat("x", MaxBytes+1)), "text/plain"); b.State != "invalid_size" {
		t.Fatal(b)
	}
	dir := t.TempDir()
	outside := t.TempDir()
	write := func(p string, b []byte) {
		t.Helper()
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(filepath.Join(dir, "good.jpg"), raw)
	write(filepath.Join(dir, "empty.jpg"), nil)
	write(filepath.Join(dir, "text.jpg"), []byte("not an image"))
	write(filepath.Join(dir, "large.jpg"), []byte(strings.Repeat("x", MaxBytes+1)))
	write(filepath.Join(outside, "external.jpg"), raw)
	if e := os.Symlink(filepath.Join(outside, "external.jpg"), filepath.Join(dir, "external.jpg")); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("good.jpg", filepath.Join(dir, "inside.jpg")); e != nil {
		t.Fatal(e)
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	for _, tc := range []struct{ name, state string }{{"good.jpg", "present"}, {"missing.jpg", "missing"}, {"empty.jpg", "invalid_size"}, {"large.jpg", "invalid_size"}, {"text.jpg", "invalid_type"}, {"inside.jpg", "invalid_path"}, {"external.jpg", "invalid_path"}, {"../external.jpg", "invalid_path"}, {"a/../good.jpg", "invalid_path"}, {"/absolute.jpg", "invalid_path"}, {"..", "invalid_path"}, {"x\\y.jpg", "invalid_path"}, {"\x00", "invalid_path"}} {
		b := File(root, tc.name)
		if b.State != tc.state {
			t.Fatal(tc, b)
		}
		if tc.state == "present" && b.SHA256 != expected {
			t.Fatal(b)
		}
	}
	if b := File(nil, "good.jpg"); b.State != "unavailable" {
		t.Fatal(b)
	}
	if entries, state := Directory(root); state != "complete" || len(entries) != 6 {
		t.Fatal(state, len(entries))
	}
	if _, state := Directory(nil); state != "unavailable" {
		t.Fatal(state)
	}
	root.Close()
	if b := File(root, "good.jpg"); b.State != "unavailable" {
		t.Fatal(b)
	}
	if _, state := Directory(root); state != "unavailable" {
		t.Fatal(state)
	}
}
func TestDirectoryBound(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i <= MaxScan; i++ {
		if e := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%05d", i)), nil, 0600); e != nil {
			t.Fatal(e)
		}
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	if rows, state := Directory(root); rows != nil || state != "scan_limit" {
		t.Fatal(len(rows), state)
	}
}

func TestReadOnlyByteFingerprintOpenChild(t *testing.T) {
	if _, e := OpenChild(nil, "x"); e == nil {
		t.Fatal("nil root")
	}
	d := t.TempDir()
	r, e := os.OpenRoot(d)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if _, e = OpenChild(r, "../outside"); e == nil {
		t.Fatal("traversal")
	}
	if e = os.WriteFile(filepath.Join(d, "target"), []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink("target", filepath.Join(d, "link")); e != nil {
		t.Fatal(e)
	}
	if f, e := OpenChild(r, "link"); e == nil {
		f.Close()
		t.Fatal("symlink followed")
	}
}
