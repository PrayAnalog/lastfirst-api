package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadModuleReportsUnreadableNestedModule(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "tools")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("go.mod", filepath.Join(nested, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if _, err := readModule(dir); err == nil {
		t.Error("got no error for a go.mod that cannot be read")
	}
}
