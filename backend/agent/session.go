package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
)

const maxSessionIDLen = 100

var unsafeSessionChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Session 是落盘保存的完整会话结构。
type Session struct {
	ID       string            `json:"id"`
	Model    string            `json:"model"`
	SavedAt  string            `json:"saved_at"`
	Messages []*schema.Message `json:"messages"`
}

// SessionInfo 是列表展示用的轻量会话信息，不加载完整消息内容到 UI 层。
type SessionInfo struct {
	ID      string
	Model   string
	SavedAt string
	Preview string
}

// SaveSession 将会话保存到用户目录，返回最终规范化后的 session ID。
func SaveSession(messages []*schema.Message, model, sessionID string) (string, error) {
	if err := os.MkdirAll(sessionsDir(), 0o755); err != nil {
		return "", err
	}
	// sessionID 可能来自用户输入，必须先规范化再参与路径拼接，避免写到会话目录之外。
	id := normalizeSessionID(sessionID)
	data := Session{
		ID:       id,
		Model:    model,
		SavedAt:  time.Now().Format("2006-01-02 15:04:05"),
		Messages: messages,
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(sessionPath(id), raw, 0o644); err != nil {
		return "", err
	}
	return id, nil
}

// LoadSession 按 session ID 读取历史消息；失败时返回 ok=false，方便 CLI 给出恢复提示。
func LoadSession(sessionID string) ([]*schema.Message, string, bool) {
	raw, err := os.ReadFile(sessionPath(sessionID))
	if err != nil {
		return nil, "", false
	}
	var data Session
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, "", false
	}
	return data.Messages, data.Model, true
}

// ListSessions 返回最近保存的会话摘要，避免一次性展示过多历史文件。
func ListSessions() []SessionInfo {
	entries, err := os.ReadDir(sessionsDir())
	if err != nil {
		return nil
	}
	var infos []SessionInfo
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		// 单个会话文件损坏时直接跳过，列表命令仍应尽量展示其他可用会话。
		raw, err := os.ReadFile(filepath.Join(sessionsDir(), entry.Name()))
		if err != nil {
			continue
		}
		var data Session
		if err := json.Unmarshal(raw, &data); err != nil {
			continue
		}
		infos = append(infos, SessionInfo{
			ID:      firstNonEmpty(data.ID, strings.TrimSuffix(entry.Name(), ".json")),
			Model:   firstNonEmpty(data.Model, "?"),
			SavedAt: firstNonEmpty(data.SavedAt, "?"),
			Preview: sessionPreview(data.Messages),
		})
	}
	sort.Slice(infos, func(i, j int) bool {
		return infos[i].SavedAt > infos[j].SavedAt
	})
	if len(infos) > 20 {
		return infos[:20]
	}
	return infos
}

func sessionPreview(messages []*schema.Message) string {
	for _, msg := range messages {
		if msg != nil && msg.Role == schema.User && msg.Content != "" {
			// 预览取第一条用户消息，让 /sessions 更像任务列表，而不是展示内部工具结果。
			if len(msg.Content) > 80 {
				return msg.Content[:80]
			}
			return msg.Content
		}
	}
	return ""
}

func sessionsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".minicoder/sessions"
	}
	return filepath.Join(home, ".minicoder", "sessions")
}

func sessionPath(sessionID string) string {
	return filepath.Join(sessionsDir(), normalizeSessionID(sessionID)+".json")
}

// normalizeSessionID 去掉路径和危险字符，确保用户输入不会写出 sessions 目录。
func normalizeSessionID(sessionID string) string {
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return fmt.Sprintf("session_%s_%s", time.Now().Format("20060102_150405"), uuid.NewString()[:8])
	}
	// 同时处理 Unix 和 Windows 风格路径，只取最后一段，防止 "../x" 或 "a/b" 影响落盘位置。
	id = strings.ReplaceAll(id, "\\", "/")
	parts := strings.Split(id, "/")
	id = parts[len(parts)-1]
	id = unsafeSessionChars.ReplaceAllString(id, "-")
	id = strings.Trim(id, ".-_")
	if len(id) > maxSessionIDLen {
		id = strings.Trim(id[:maxSessionIDLen], ".-_")
	}
	if id == "" {
		return normalizeSessionID("")
	}
	return id
}
