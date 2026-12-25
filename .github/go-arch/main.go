package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: goarch <module dir>")
		os.Exit(2)
	}
	module, err := modulePath(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "goarch:", err)
		os.Exit(2)
	}
	files, err := readModule(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "goarch:", err)
		os.Exit(2)
	}
	found, err := violations(module, files)
	if err != nil {
		fmt.Fprintln(os.Stderr, "goarch:", err)
		os.Exit(2)
	}
	for _, key := range slices.Sorted(maps.Keys(found)) {
		fmt.Println(found[key])
	}
	if len(found) > 0 {
		os.Exit(1)
	}
}

func modulePath(dir string) (string, error) {
	command := exec.Command("go", "mod", "edit", "-json", filepath.Join(dir, "go.mod"))
	command.Stderr = os.Stderr
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("go mod edit: %w", err)
	}
	var parsed struct{ Module struct{ Path string } }
	if err := json.Unmarshal(output, &parsed); err != nil {
		return "", err
	}
	if parsed.Module.Path == "" {
		return "", fmt.Errorf("%s/go.mod has no module path", dir)
	}
	return parsed.Module.Path, nil
}

func readModule(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if file == dir {
				return nil
			}
			_, err := os.Stat(filepath.Join(file, "go.mod"))
			if err == nil || skipped(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		relative, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		if !strings.HasSuffix(relative, ".go") {
			return nil
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(relative)] = content
		return nil
	})
	return files, err
}

func skipped(name string) bool {
	return name == "vendor" || name == "testdata" ||
		strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}
