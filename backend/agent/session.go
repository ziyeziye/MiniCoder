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

type Session struct {
	ID       string            `json:"id"`
	Model    string            `json:"model"`
	SavedAt  string            `json:"saved_at"`
	Messages []*schema.Message `json:"messages"`
}

type SessionInfo struct {
	ID      string
	Model   string
	SavedAt string
	Preview string
}

func SaveSession(messages []*schema.Message, model, sessionID string) (string, error) {
	if err := os.MkdirAll(sessionsDir(), 0o755); err != nil {
		return "", err
	}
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

func normalizeSessionID(sessionID string) string {
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return fmt.Sprintf("session_%s_%s", time.Now().Format("20060102_150405"), uuid.NewString()[:8])
	}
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
