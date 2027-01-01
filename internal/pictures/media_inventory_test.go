package pictures

import "testing"

func TestMediaInventoryDirectory(t *testing.T) {
	var absent *Service
	if absent.MediaInventoryDirectory() != "" {
		t.Fatal("nil service")
	}
	dir := t.TempDir()
	if (&Service{dir: dir}).MediaInventoryDirectory() != dir {
		t.Fatal("configured directory")
	}
}
