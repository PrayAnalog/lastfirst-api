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

func TestReadModuleSkipsFilesThatGoIgnores(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"main.go", "_old.go", ".draft.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := readModule(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files["main.go"] == nil {
		t.Errorf("got %d files, want only main.go", len(files))
	}
}

func TestReadModuleReportsSymlinkedDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "_hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("_hidden", filepath.Join(dir, "order")); err != nil {
		t.Fatal(err)
	}
	if _, err := readModule(dir); err == nil {
		t.Error("got no error for a package directory that is a symlink")
	}
}
