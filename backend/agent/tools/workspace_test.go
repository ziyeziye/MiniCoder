package tools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceResolve(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{name: "relative file", path: "nested/file.go"},
		{name: "absolute inside", path: filepath.Join(nested, "file.go")},
		{name: "parent traversal", path: "../outside.go", wantErr: true},
		{name: "absolute outside", path: filepath.Dir(dir), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ws.Resolve(tt.path)
			if tt.wantErr && err == nil {
				t.Fatalf("expected error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
