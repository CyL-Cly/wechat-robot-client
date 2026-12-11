package openaitools

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/openai/openai-go/v3"
	"gorm.io/gorm"
	"wechat-robot-client/pkg/robotctx"
	"wechat-robot-client/pkg/wxhistory"
)

type groupHistoryTool struct{ db *gorm.DB }

func (t groupHistoryTool) GetOpenAITool(rc *robotctx.RobotContext) *openai.ChatCompletionToolUnionParam {
	if rc == nil || !strings.HasSuffix(rc.FromWxID, "@chatroom") || rc.MessageID <= 0 {
		return nil
	}
	tool := openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
		Name: wxhistory.Name, Description: openai.String(wxhistory.Description), Parameters: wxhistory.Parameters(),
	})
	return &tool
}

func (t groupHistoryTool) BuildSystemPrompt(context.Context, *robotctx.RobotContext) (string, error) {
	return "", nil
}

func (t groupHistoryTool) ExecuteToolCall(ctx context.Context, rc *robotctx.RobotContext, call openai.ChatCompletionMessageToolCallUnion) (string, bool, error) {
	if t.GetOpenAITool(rc) == nil {
		return "只能查询当前群聊", false, nil
	}
	var args wxhistory.Query
	decoder := json.NewDecoder(strings.NewReader(call.Function.Arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return "历史查询参数无效", false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	page, err := wxhistory.LoadOlder(ctx, t.db, rc.FromWxID, rc.MessageID-1, args)
	if err != nil {
		return err.Error(), false, nil
	}
	return page.JSON(), false, nil
}
