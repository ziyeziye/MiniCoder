package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/cloudwego/eino/schema"
)

const DefaultMaxOutputBytes = 20 * 1024

type Tool interface {
	Info() *schema.ToolInfo
	Execute(ctx context.Context, arguments string) string
}

type BaseTool struct {
	Workspace *Workspace
	MaxOutput int
	Tracker   *ChangeTracker
}

func (t BaseTool) outputLimit() int {
	if t.MaxOutput <= 0 {
		return DefaultMaxOutputBytes
	}
	return t.MaxOutput
}

func (t BaseTool) TrackerRef() *ChangeTracker {
	return t.Tracker
}

func DecodeArgs[T any](raw string) (T, error) {
	var args T
	if strings.TrimSpace(raw) == "" {
		return args, nil
	}
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return args, fmt.Errorf("invalid JSON arguments: %w", err)
	}
	return args, nil
}

func ErrorResult(format string, args ...any) string {
	return "Error: " + fmt.Sprintf(format, args...)
}

func TruncateOutput(s string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxOutputBytes
	}
	if len(s) <= maxBytes {
		return s
	}
	head := maxBytes / 2
	tail := maxBytes - head
	if head < 1 {
		head = maxBytes
		tail = 0
	}
	return s[:head] + fmt.Sprintf("\n... output truncated, %d bytes omitted ...\n", len(s)-maxBytes) + s[len(s)-tail:]
}

func stringParam(desc string, required bool) *schema.ParameterInfo {
	return &schema.ParameterInfo{
		Type:     schema.String,
		Desc:     desc,
		Required: required,
	}
}

func integerParam(desc string, required bool) *schema.ParameterInfo {
	return &schema.ParameterInfo{
		Type:     schema.Integer,
		Desc:     desc,
		Required: required,
	}
}

type ChangeTracker struct {
	mu    sync.RWMutex
	files map[string]struct{}
}

func NewChangeTracker() *ChangeTracker {
	return &ChangeTracker{files: map[string]struct{}{}}
}

func (t *ChangeTracker) Add(path string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.files[path] = struct{}{}
}

func (t *ChangeTracker) List() []string {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]string, 0, len(t.files))
	for path := range t.files {
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}

func (t *ChangeTracker) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.files = map[string]struct{}{}
}
