package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"wechat-robot-client/interface/plugin"
	"wechat-robot-client/pkg/codexrm"
	"wechat-robot-client/vars"

	"wechat-robot-client/model"
)

func validCodexGroup(id string) bool {
	name, ok := strings.CutSuffix(id, "@chatroom")
	return ok && validGroupActor(name) && len(id) <= 64
}

func validGroupActor(id string) bool {
	return id != "" && len(id) <= 64 && !strings.ContainsAny(id, "@| \r\n\t")
}

func (r *codexRuntime) Group(id string) (*model.CodexRMGroup, error) {
	if !validCodexGroup(id) {
		return nil, errors.New("群 ID 无效")
	}
	return r.repo().Group(id)
}

func (r *codexRuntime) EnabledGroups() ([]model.CodexRMGroup, error) { return r.repo().EnabledGroups() }

func (r *codexRuntime) SaveGroup(row model.CodexRMGroup) error {
	if !validCodexGroup(row.GroupID) || (row.Trigger != "mention" && row.Trigger != "all") ||
		(row.Session != "shared" && row.Session != "member") || (row.Mode != "text" && row.Mode != "tools") {
		return errors.New("群设置无效")
	}
	if !validCodexProfile(row.CodexRMProfile) {
		return errors.New("工作区、模型或提示词无效")
	}
	if len(row.Members) > 500 || len(row.Admins) > 100 || len(row.Commands) > 100 {
		return errors.New("群成员名单过长")
	}
	for _, id := range append(slices.Clone(row.Members), row.Admins...) {
		if !validGroupActor(id) {
			return errors.New("成员 WxID 无效")
		}
	}
	for _, name := range row.Commands {
		command, err := r.repo().CommandByName(name)
		if err != nil {
			return err
		}
		if command == nil || command.HandlerType != "web" {
			return errors.New("群聊只允许授权已注册的 Web 查询命令")
		}
	}
	r.groupConfigMu.Lock()
	defer r.groupConfigMu.Unlock()
	return r.saveGroupLocked(row)
}

func (r *codexRuntime) saveGroupLocked(row model.CodexRMGroup) error {
	previous, err := r.Group(row.GroupID)
	if err != nil {
		return err
	}
	row.Revision = previous.Revision
	if row.Revision == "" || row.Enabled != previous.Enabled || row.Mode != previous.Mode || row.Session != previous.Session || row.Trigger != previous.Trigger || !slices.Equal(row.Admins, previous.Admins) || !slices.Equal(row.Members, previous.Members) || !slices.Equal(row.Commands, previous.Commands) || row.CodexRMProfile != previous.CodexRMProfile {
		var nonce [16]byte
		if _, err = rand.Read(nonce[:]); err != nil {
			return err
		}
		row.Revision = hex.EncodeToString(nonce[:])
	}
	if err = r.repo().SaveGroup(&row); err != nil {
		return err
	}
	return r.pushPolicy()
}

// The persisted key covers the group policy revision and, for private-in-group sessions, the actor.
func wxSessionKey(identity string) string {
	parts := strings.Split(identity, "|")
	if len(parts) != 4 {
		return identity
	}
	if parts[3] == "shared" {
		parts[1] = ""
	}
	digest := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return "g:" + hex.EncodeToString(digest[:30])
}

func robotActorParams(identity string, params map[string]any) map[string]any {
	parts := strings.Split(identity, "|")
	if len(parts) == 4 {
		params["groupId"], params["wxId"], params["groupRevision"] = parts[0], parts[1], parts[2]
	} else {
		params["wxId"] = identity
	}
	return params
}

func (r *codexRuntime) handleGroup(ctx *plugin.MessageContext, actor, groupID string) bool {
	message := ctx.Message
	if !message.IsChatRoom || !validCodexGroup(groupID) || !validGroupActor(actor) || vars.RobotRuntime == nil || actor == vars.RobotRuntime.WxID || !groupReplyAllowed(groupID) {
		return false
	}
	settings, err := r.repo().Settings()
	if err != nil || !settings.Enabled {
		return false
	}
	group, err := r.Group(groupID)
	if err != nil || !group.Enabled || group.Revision == "" {
		return false
	}
	member, err := ctx.MessageService.GetChatRoomMember(groupID, actor)
	if err != nil || (member != nil && member.IsBlacklisted != nil && *member.IsBlacklisted) {
		return true
	}
	text := strings.TrimSpace(ctx.MessageContent)
	if message.IsAtMe && strings.HasPrefix(text, "@") {
		if _, rest, ok := strings.Cut(text, "\u2005"); ok {
			text = strings.TrimSpace(rest)
		}
	}
	if group.Trigger == "mention" && !message.IsAtMe {
		return false
	}
	if len(group.Members) > 0 && !slices.Contains(group.Members, actor) {
		return true
	}
	identity := strings.Join([]string{groupID, actor, group.Revision, group.Session}, "|")
	scope := wxSessionKey(identity)
	var attachment *model.Message
	switch {
	case message.Type == model.MsgTypeImage:
		attachment = message
		text = "请描述这张图片，并结合当前对话回答。"
	case isCodexChatRecord(message):
		attachment = message
		text = "请概括这份聊天记录，并提取明确的待办事项。"
	case ctx.ReferMessage != nil && ctx.ReferMessage.IsChatRoom && ctx.ReferMessage.FromWxID == groupID && (isCodexChatRecord(ctx.ReferMessage) || ctx.ReferMessage.Type == model.MsgTypeImage):
		attachment = ctx.ReferMessage
	}
	commands := make([]codexrm.Command, 0, len(group.Commands))
	grants := map[string]bool{}
	if strings.HasPrefix(text, "/") {
		for _, name := range group.Commands {
			command, err := r.repo().CommandByName(name)
			if err != nil || command == nil || command.HandlerType != "web" {
				continue
			}
			commands = append(commands, codexrm.Command{Name: name, Help: command.Help, Kind: "web", Enabled: command.Enabled, MinArgs: command.MinArgs, MaxArgs: command.MaxArgs})
			grants[name] = true
		}
	}
	outcome := codexrm.Decide(codexrm.Input{GlobalEnabled: true, Enrolled: true, Mode: group.Mode, Text: text, Commands: commands, Grants: grants})
	if group.Session == "shared" && (outcome.Op == "new" || outcome.Op == "stop") && !slices.Contains(group.Admins, actor) {
		outcome.Op = "reply"
		outcome.Reply = "只有配置的群管理员可以重置或停止共享会话。"
	}
	if message.MsgId != 0 {
		duplicate, err := r.repo().BeginReceipt(message.MsgId, scope, outcome.Name)
		if err != nil || duplicate {
			return true
		}
	}
	job := codexJob{op: outcome.Op, run: func(active *codexTurn, started func(string, string)) {
		current, err := r.Group(groupID)
		if err != nil || !current.Enabled || current.Revision != group.Revision {
			outcome.Op = "reply"
			outcome.Reply = "群设置已变更，请重新提交。"
		}
		r.dispatch(ctx.MessageService, identity, groupID, message.MsgId, message.ID, text, attachment, outcome, active, started)
	}}
	switch outcome.Op {
	case "stop", "status":
		go job.run(nil, nil)
	default:
		if reply := r.enqueueSession(scope, true, job); reply != "" {
			outcome.Op = "reply"
			outcome.Reply = reply
			go job.run(nil, nil)
		}
	}
	return true
}

func (r *codexRuntime) currentGroupRoute(identity string) bool {
	parts := strings.Split(identity, "|")
	if len(parts) != 4 || !groupReplyAllowed(parts[0]) {
		return false
	}
	settings, err := r.repo().Settings()
	if err != nil || !settings.Enabled {
		return false
	}
	group, err := r.Group(parts[0])
	return err == nil && group.Enabled && group.Revision == parts[2] &&
		(len(group.Members) == 0 || slices.Contains(group.Members, parts[1]))
}

func validCodexProfile(profile model.CodexRMProfile) bool {
	return len(profile.Workspace) <= 1024 && len(profile.Model) <= 128 && len(profile.Prompt) <= 4096 && !strings.ContainsAny(profile.Workspace, "\x00\r\n") && !strings.ContainsAny(profile.Model, "\x00\r\n") && !strings.ContainsRune(profile.Prompt, 0)
}
