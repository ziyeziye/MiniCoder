package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testWorkspace(t *testing.T) *Workspace {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "tool.txt"), []byte("alpha\nbeta\nalpha beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func TestListFilesTool(t *testing.T) {
	ws := testWorkspace(t)
	out := NewListFilesTool(ws).Execute(context.Background(), `{"pattern":"*.go"}`)
	if !strings.Contains(out, "main.go") {
		t.Fatalf("expected main.go, got %q", out)
	}
	if strings.Contains(out, "tool.txt") {
		t.Fatalf("did not expect tool.txt, got %q", out)
	}
}

func TestReadFileTool(t *testing.T) {
	ws := testWorkspace(t)
	out := NewReadFileTool(ws).Execute(context.Background(), `{"path":"pkg/tool.txt","offset":2,"limit":1}`)
	if !strings.Contains(out, "2\tbeta") {
		t.Fatalf("expected numbered beta line, got %q", out)
	}
	if strings.Contains(out, "alpha beta") {
		t.Fatalf("limit was not honored, got %q", out)
	}
}

func TestGrepTool(t *testing.T) {
	ws := testWorkspace(t)
	out := NewGrepTool(ws).Execute(context.Background(), `{"pattern":"alpha","path":"pkg","glob":"*.txt"}`)
	if !strings.Contains(out, "pkg/tool.txt:1:alpha") || !strings.Contains(out, "pkg/tool.txt:3:alpha beta") {
		t.Fatalf("expected grep matches, got %q", out)
	}
}

func TestRunCommandTool(t *testing.T) {
	ws := testWorkspace(t)
	out := NewRunCommandTool(ws).Execute(context.Background(), `{"command":"pwd","timeout_seconds":2}`)
	if !strings.Contains(out, ws.Root) {
		t.Fatalf("expected workspace pwd, got %q", out)
	}
}

func TestRunCommandToolBlocksDangerousCommand(t *testing.T) {
	ws := testWorkspace(t)
	out := NewRunCommandTool(ws).Execute(context.Background(), `{"command":"rm -rf /","timeout_seconds":2}`)
	if !strings.Contains(out, "blocked dangerous command") {
		t.Fatalf("expected dangerous command block, got %q", out)
	}
}

func TestWriteAndEditFileTools(t *testing.T) {
	ws := testWorkspace(t)
	tracker := NewChangeTracker()

	writeOut := NewWriteFileTool(ws, tracker).Execute(context.Background(), `{"file_path":"new.txt","content":"hello\nworld\n"}`)
	if !strings.Contains(writeOut, "Wrote 2 lines") {
		t.Fatalf("unexpected write output: %q", writeOut)
	}

	editOut := NewEditFileTool(ws, tracker).Execute(context.Background(), `{"file_path":"new.txt","old_string":"hello","new_string":"hi"}`)
	if !strings.Contains(editOut, "Edited new.txt") || !strings.Contains(editOut, "-hello") || !strings.Contains(editOut, "+hi") {
		t.Fatalf("unexpected edit output: %q", editOut)
	}

	files := tracker.List()
	if len(files) != 1 || !strings.HasSuffix(files[0], "new.txt") {
		t.Fatalf("changed files not tracked: %#v", files)
	}
}

func TestEditFileRequiresUniqueOldString(t *testing.T) {
	ws := testWorkspace(t)
	out := NewEditFileTool(ws, NewChangeTracker()).Execute(context.Background(), `{"file_path":"pkg/tool.txt","old_string":"alpha","new_string":"gamma"}`)
	if !strings.Contains(out, "appears 2 times") {
		t.Fatalf("expected uniqueness error, got %q", out)
	}
}

func TestGlobTool(t *testing.T) {
	ws := testWorkspace(t)
	out := NewGlobTool(ws, NewChangeTracker()).Execute(context.Background(), `{"pattern":"*.go"}`)
	if !strings.Contains(out, "main.go") {
		t.Fatalf("expected main.go, got %q", out)
	}
	recursive := NewGlobTool(ws, NewChangeTracker()).Execute(context.Background(), `{"pattern":"**/*.txt"}`)
	if !strings.Contains(recursive, "pkg/tool.txt") {
		t.Fatalf("expected recursive txt match, got %q", recursive)
	}
}

func TestTruncateOutput(t *testing.T) {
	out := TruncateOutput(strings.Repeat("a", 100), 20)
	if !strings.Contains(out, "output truncated") {
		t.Fatalf("expected truncation marker, got %q", out)
	}
}
