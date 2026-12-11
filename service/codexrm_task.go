package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

func (r *codexRuntime) runTask(ctx context.Context, scope map[string]any, instructions, content string, images []string) (string, error) {
	settings, err := r.repo().Settings()
	if err != nil {
		return "", err
	}
	if !settings.Enabled || settings.ClientToken == "" {
		return "", errors.New("请先配对并启用 Codex")
	}
	relay, err := r.prepareRelay()
	if err != nil {
		return "", err
	}
	// Keep enough room for images and for the model's output.
	if len(content) > 120000 {
		content = content[len(content)-120000:]
		for len(content) > 0 && !utf8.RuneStart(content[0]) {
			content = content[1:]
		}
	}
	input := []any{map[string]string{"type": "text", "text": content}}
	for _, image := range images {
		input = append(input, map[string]string{"type": "image", "url": image})
	}
	scope["instructions"] = instructions
	scope["input"] = input
	startCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	raw, err := relay.Call(startCtx, "codexrm/wx/task/start", scope)
	cancel()
	if err != nil {
		return "", err
	}
	var task struct{ ThreadID, TurnID string }
	if json.Unmarshal(raw, &task) != nil || task.ThreadID == "" || task.TurnID == "" {
		return "", errors.New("Codex 任务响应无效")
	}
	waitCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	result, err := relay.WaitTurn(waitCtx, task.ThreadID, task.TurnID)
	cancel()
	closeCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cleanup := map[string]string{"threadId": task.ThreadID}
	if err != nil {
		cleanup["turnId"] = task.TurnID
	}
	_, _ = relay.Call(closeCtx, "codexrm/wx/task/close", cleanup)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(result) == "" {
		return "", errors.New("Codex 返回空结果")
	}
	return result, nil
}
