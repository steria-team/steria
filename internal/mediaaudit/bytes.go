// Package mediaaudit provides bounded, read-only file metadata. It never
// creates files, downloads content, decodes media or returns its bytes.
package mediaaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const MaxBytes = 5 << 20
const MaxScan = 5000

type Bytes struct {
	State       string `json:"state"`
	Size        int64  `json:"size,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	ContentType string `json:"content_type,omitempty"`
}

func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsAny(name, "/\\\x00")
}
func allowedType(contentType string) bool {
	return contentType == "image/jpeg" || contentType == "image/png"
}

func Memory(raw []byte, declared string) Bytes {
	if len(raw) == 0 || len(raw) > MaxBytes {
		return Bytes{State: "invalid_size", Size: int64(len(raw))}
	}
	ct := http.DetectContentType(raw)
	if !allowedType(ct) || ct != declared {
		return Bytes{State: "invalid_type", Size: int64(len(raw))}
	}
	sum := sha256.Sum256(raw)
	return Bytes{"present", int64(len(raw)), hex.EncodeToString(sum[:]), ct}
}

// File resolves exactly one safe child of a trusted, read-only os.Root.
// Symlinks, devices, concurrent changes, and oversized/unknown data fail closed.
func File(root *os.Root, name string) Bytes {
	if root == nil {
		return Bytes{State: "unavailable"}
	}
	if !safeName(name) {
		return Bytes{State: "invalid_path"}
	}
	before, e := root.Lstat(name)
	if os.IsNotExist(e) {
		return Bytes{State: "missing"}
	}
	if e != nil {
		return Bytes{State: "unavailable"}
	}
	if !before.Mode().IsRegular() {
		return Bytes{State: "invalid_path"}
	}
	if before.Size() <= 0 || before.Size() > MaxBytes {
		return Bytes{State: "invalid_size", Size: before.Size()}
	}
	f, e := OpenChild(root, name)
	if e != nil {
		return Bytes{State: "unavailable"}
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) || info.Size() != before.Size() || !info.ModTime().Equal(before.ModTime()) {
		return Bytes{State: "changed"}
	}
	h := sha256.New()
	var header [512]byte
	n, e := io.ReadFull(f, header[:min(int64(len(header)), info.Size())])
	if e != nil {
		return Bytes{State: "changed"}
	}
	ct := http.DetectContentType(header[:n])
	if !allowedType(ct) {
		return Bytes{State: "invalid_type", Size: info.Size()}
	}
	_, _ = h.Write(header[:n])
	count, e := io.Copy(h, io.LimitReader(f, info.Size()-int64(n)+1))
	after, statErr := root.Lstat(name)
	if e != nil || statErr != nil || !after.Mode().IsRegular() || !os.SameFile(info, after) || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) || count+int64(n) != info.Size() {
		return Bytes{State: "changed"}
	}
	return Bytes{"present", info.Size(), hex.EncodeToString(h.Sum(nil)), ct}
}

func Directory(root *os.Root) ([]os.DirEntry, string) {
	if root == nil {
		return nil, "unavailable"
	}
	f, e := root.Open(".")
	if e != nil {
		return nil, "unavailable"
	}
	defer f.Close()
	entries, e := f.ReadDir(MaxScan + 1)
	if e != nil && e != io.EOF {
		return nil, "unavailable"
	}
	if len(entries) > MaxScan {
		return nil, "scan_limit"
	}
	return entries, "complete"
}
