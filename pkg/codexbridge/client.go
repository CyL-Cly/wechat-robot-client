package codexbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// DefaultURL is used when the client is not running in Docker and no
// CODEX_BRIDGE_URL is set. Docker deployments should inject
// http://172.17.0.1:18100 (or a custom docker network URL).
const DefaultURL = "http://127.0.0.1:18100"

func URL() string {
	if v := strings.TrimSpace(os.Getenv("CODEX_BRIDGE_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return DefaultURL
}

type MCPServer struct {
	Name           string            `json:"name"`
	Enabled        bool              `json:"enabled"`
	Transport      string            `json:"transport"`
	Command        string            `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	WorkingDir     string            `json:"working_dir,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	URL            string            `json:"url,omitempty"`
	AuthType       string            `json:"auth_type,omitempty"`
	AuthToken      string            `json:"auth_token,omitempty"`
	BearerTokenEnv string            `json:"bearer_token_env,omitempty"`
}

type PanelChatSettings struct {
	Provider              string `json:"provider"`
	ChatBaseURL           string `json:"chat_base_url,omitempty"`
	ChatAPIKey            string `json:"chat_api_key,omitempty"`
	ChatModel             string `json:"chat_model,omitempty"`
	ImageRecognitionModel string `json:"image_recognition_model,omitempty"`
	ChatPrompt            string `json:"chat_prompt,omitempty"`
	MaxCompletionTokens   int    `json:"max_completion_tokens,omitempty"`
	ReasoningEffort       string `json:"reasoning_effort,omitempty"`
	CodexSandbox          string `json:"codex_sandbox,omitempty"`
	MemoryEnabled         bool   `json:"memory_enabled,omitempty"`
}

type ChatRequest struct {
	SessionKey   string            `json:"session_key"`
	Reset        bool              `json:"reset"`
	UserText     string            `json:"user_text"`
	Instructions string            `json:"instructions"`
	Images       []string          `json:"images,omitempty"`
	MCPServers   []MCPServer       `json:"mcp_servers,omitempty"`
	Settings     PanelChatSettings `json:"settings"`
}

type ChatResponse struct {
	ThreadID string `json:"thread_id"`
	Text     string `json:"text"`
	Resumed  bool   `json:"resumed"`
	Error    string `json:"error,omitempty"`
}

func IsCodexProvider(provider, model, baseURL string) bool {
	p := strings.ToLower(strings.TrimSpace(provider))
	switch p {
	case "codex_cli", "codex", "codex-cli", "codex_linux":
		return true
	case "openai_compatible", "openai", "openai-compatible", "openai_compat":
		return false
	case "":
		m := strings.ToLower(strings.TrimSpace(model))
		u := strings.ToLower(strings.TrimSpace(baseURL))
		if m == "codex" || strings.HasPrefix(m, "codex:") || strings.HasPrefix(m, "codex-") {
			return true
		}
		if u == "codex://cli" || strings.HasPrefix(u, "codex://") {
			return true
		}
		return false
	default:
		return false
	}
}

func SessionKey(robotID int64, fromWxID, senderWxID string, isChatRoom bool) string {
	if isChatRoom {
		return fmt.Sprintf("codex:%d:room:%s:sender:%s", robotID, fromWxID, senderWxID)
	}
	return fmt.Sprintf("codex:%d:friend:%s", robotID, fromWxID)
}

func Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	return postJSON[ChatResponse](ctx, "/v1/codex/chat", req)
}

func ResetSession(ctx context.Context, sessionKey string) error {
	if strings.TrimSpace(sessionKey) == "" {
		return nil
	}
	_, err := postJSON[map[string]any](ctx, "/v1/codex/reset-session", map[string]string{"session_key": sessionKey})
	return err
}

func postJSON[T any](ctx context.Context, path string, body any) (T, error) {
	var zero T
	payload, err := json.Marshal(body)
	if err != nil {
		return zero, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, URL()+path, bytes.NewReader(payload))
	if err != nil {
		return zero, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 3 * time.Minute}
	resp, err := client.Do(httpReq)
	if err != nil {
		return zero, fmt.Errorf("codex bridge: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return zero, fmt.Errorf("codex bridge: read failed")
	}
	var parsed T
	if err := json.Unmarshal(raw, &parsed); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return zero, fmt.Errorf("codex bridge: unexpected status %d", resp.StatusCode)
		}
		return zero, fmt.Errorf("codex bridge: unexpected response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Prefer a structured error field when present.
		var wrap struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &wrap)
		if wrap.Error != "" {
			return parsed, fmt.Errorf("codex bridge: %s", wrap.Error)
		}
		return parsed, fmt.Errorf("codex bridge: unexpected status %d", resp.StatusCode)
	}
	return parsed, nil
}
