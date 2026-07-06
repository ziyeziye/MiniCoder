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

// NewWorkspace 解析并校验工作区根目录，所有文件工具都以它作为安全边界。
func NewWorkspace(root string) (*Workspace, error) {
	if root == "" {
		root = "."
	}
	// 先转绝对路径再清理，后续 Resolve 才能用 filepath.Rel 稳定判断是否越界。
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

// Resolve 把模型传入的路径限制在工作区内，防止通过绝对路径或 .. 访问外部文件。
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

	// 绝对路径不是直接拒绝，而是允许指向 workspace 内部的绝对路径；
	// 这样工具既安全，也兼容模型从命令输出里复制出来的完整路径。
	rel, err := filepath.Rel(w.Root, target)
	if err != nil {
		return "", fmt.Errorf("resolve relative path: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path escapes workspace: %s", path)
	}
	return target, nil
}

// Relative 把绝对路径转成相对工作区路径，让工具输出更短、更稳定。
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
