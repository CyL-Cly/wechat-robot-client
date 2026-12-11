package codexrm

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

// TurnFailedError marks a terminal failure, including failures recovered after a disconnect.
type TurnFailedError struct{ detail string }

func (e *TurnFailedError) Error() string {
	if e.detail == "" {
		return "Codex 任务执行失败"
	}
	return "Codex 任务执行失败：" + e.detail
}

type turnFailure struct {
	Message string `json:"message"`
}

func (f *turnFailure) asError() *TurnFailedError {
	if f == nil {
		return &TurnFailedError{}
	}
	return &TurnFailedError{detail: publicCodexError(f.Message)}
}

// SnapshotTurnFailure reads the same terminal error from thread history when the
// caller missed the turn/completed event. Only match the requested turn.
func SnapshotTurnFailure(raw json.RawMessage, turnID string) error {
	if turnID == "" {
		return nil
	}
	var result struct {
		Thread struct {
			Turns []struct {
				ID     string       `json:"id"`
				Status string       `json:"status"`
				Error  *turnFailure `json:"error"`
			} `json:"turns"`
		} `json:"thread"`
	}
	if json.Unmarshal(raw, &result) == nil {
		for _, turn := range result.Thread.Turns {
			if turn.ID == turnID && turn.Status == "failed" {
				return turn.Error.asError()
			}
		}
	}
	return nil
}

var (
	codexRequestMetadata = regexp.MustCompile(`(?i),?\s+(?:url:\s*\S+\s*)?request[ _-]?id:\s*\S+\s*$|(?i),\s*url:\s*\S+\s*$`)
	codexURL             = regexp.MustCompile(`(?i)\b(?:https?|wss?)://[^\s"'<>]+`)
	codexCredential      = regexp.MustCompile(`(?i)["']?\b(?:authorization|x-api-key|api[ _-]?key|access[ _-]?token|refresh[ _-]?token|token|password|secret|cookie|set-cookie)\b["']?\s*[:=]\s*(?:bearer\s+|basic\s+)?(?:"[^"\r\n]*"|'[^'\r\n]*'|[^\s,;\]}]+)|\b(?:bearer|basic)\s+[a-z0-9._~+/=-]+|\b(?:sk-|ak-)[a-z0-9_-]{8,}`)
)

func publicCodexError(text string) string {
	// Codex may append the upstream endpoint and request ID to a useful message.
	text = codexRequestMetadata.ReplaceAllString(strings.TrimSpace(text), "")
	text = codexURL.ReplaceAllString(text, "[地址已隐藏]")
	text = codexCredential.ReplaceAllString(text, "[凭据已隐藏]")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	const maxRunes = 360
	if runes := []rune(text); len(runes) > maxRunes {
		text = string(runes[:maxRunes]) + "…"
	}
	return text
}
