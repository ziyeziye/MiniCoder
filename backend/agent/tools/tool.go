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

// DefaultMaxOutputBytes 是所有工具默认返回给模型的最大输出长度。
const DefaultMaxOutputBytes = 20 * 1024

// Tool 是模型可调用工具的统一接口：Info 暴露 schema，Execute 执行 JSON 参数。
type Tool interface {
	Info() *schema.ToolInfo
	Execute(ctx context.Context, arguments string) string
}

// BaseTool 放置所有工具共享的运行依赖，避免每个工具重复处理 workspace 和输出限制。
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

// DecodeArgs 统一解析模型传入的 JSON 参数，空参数按零值处理。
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

// ErrorResult 统一工具错误前缀，方便模型识别失败并决定下一步。
func ErrorResult(format string, args ...any) string {
	return "Error: " + fmt.Sprintf(format, args...)
}

// TruncateOutput 限制工具输出体量，防止长命令结果或大文件内容撑爆上下文。
func TruncateOutput(s string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxOutputBytes
	}
	if len(s) <= maxBytes {
		return s
	}
	// 和上下文压缩一样保留头尾：头部有命令/文件开头，尾部常有测试失败、panic 或最终统计。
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

// NewChangeTracker 创建线程安全的文件变更记录器。
func NewChangeTracker() *ChangeTracker {
	return &ChangeTracker{files: map[string]struct{}{}}
}

// Add 记录被写工具修改过的文件，供 /diff 等交互命令使用。
func (t *ChangeTracker) Add(path string) {
	if t == nil {
		return
	}
	// 工具可能并发执行，变更记录必须加锁；用 map 去重，避免同一文件多次编辑后重复展示。
	t.mu.Lock()
	defer t.mu.Unlock()
	t.files[path] = struct{}{}
}

// List 返回排序后的变更文件列表，保证 CLI 输出稳定。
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

// Reset 清空当前会话的变更记录。
func (t *ChangeTracker) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.files = map[string]struct{}{}
}
