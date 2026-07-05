package agent

import (
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestNormalizeSessionID(t *testing.T) {
	id := normalizeSessionID("../bad/session id")
	if strings.Contains(id, "/") || strings.Contains(id, " ") || id == "" {
		t.Fatalf("unsafe normalized id: %q", id)
	}
}

func TestSessionPreview(t *testing.T) {
	preview := sessionPreview([]*schema.Message{schema.UserMessage(strings.Repeat("a", 100))})
	if len(preview) != 80 {
		t.Fatalf("preview length = %d", len(preview))
	}
}
