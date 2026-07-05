package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Workspace struct {
	Root string
}

func NewWorkspace(root string) (*Workspace, error) {
	if root == "" {
		root = "."
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("stat workspace: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("workspace is not a directory: %s", abs)
	}
	return &Workspace{Root: filepath.Clean(abs)}, nil
}

func (w *Workspace) Resolve(path string) (string, error) {
	if w == nil {
		return "", fmt.Errorf("workspace is not configured")
	}
	if strings.TrimSpace(path) == "" {
		path = "."
	}

	var target string
	if filepath.IsAbs(path) {
		target = filepath.Clean(path)
	} else {
		target = filepath.Clean(filepath.Join(w.Root, path))
	}

	rel, err := filepath.Rel(w.Root, target)
	if err != nil {
		return "", fmt.Errorf("resolve relative path: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path escapes workspace: %s", path)
	}
	return target, nil
}

func (w *Workspace) Relative(path string) string {
	if w == nil {
		return path
	}
	rel, err := filepath.Rel(w.Root, path)
	if err != nil {
		return path
	}
	if rel == "." {
		return "."
	}
	return rel
}
