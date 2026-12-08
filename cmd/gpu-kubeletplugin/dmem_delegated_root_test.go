package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A delegated cgroup root (LXC node) has no dmem.capacity; the region comes from kubepods.slice/dmem.max.
func TestDmemRegionDelegatedRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "cgroup.controllers"), []byte("cpu memory dmem\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "kubepods.slice"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "kubepods.slice", "dmem.max"), []byte("drm/0000:c7:00.0/vram max\ndrm/0000:83:00.0/vram max\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, ok := dmemRegion(root, "0000:C7:00.0"); !ok || r != "drm/0000:c7:00.0/vram" {
		t.Fatalf("got %q %v", r, ok)
	}
	if _, ok := dmemRegion(root, "0000:03:00.0"); ok {
		t.Fatal("region for a missing GPU")
	}
}
