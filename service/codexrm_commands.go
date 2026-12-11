package service

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"wechat-robot-client/model"
	"wechat-robot-client/pkg/codexrm"
	"wechat-robot-client/vars"
)

func (r *codexRuntime) Commands() ([]CodexRMCommandView, error) {
	_ = r.syncLocalCommands()
	repo := r.repo()
	rows, err := repo.Commands()
	if err != nil {
		return nil, err
	}
	grants, err := repo.AllGrants()
	if err != nil {
		return nil, err
	}
	byCommand := map[string][]string{}
	for _, grant := range grants {
		byCommand[grant.CommandName] = append(byCommand[grant.CommandName], grant.WeChatID)
	}
	out := make([]CodexRMCommandView, 0, len(rows))
	for _, row := range rows {
		out = append(out, CodexRMCommandView{
			ID: row.ID, Name: row.Name, Help: row.Help, HandlerType: row.HandlerType, Enabled: row.Enabled,
			Timeout: row.TimeoutSec, Params: row.Params, WebURL: row.WebURL, WebMethod: row.WebMethod,
			ResponseField: row.ResponseField, HeaderConfigured: row.WebHeaderVal != "",
			AllowedWeChatIDs: byCommand[row.Name], Status: row.Status,
		})
	}
	return out, nil
}

type CodexRMCommandInput struct {
	Name          string `json:"name"`
	Help          string `json:"help"`
	Timeout       int    `json:"timeout"`
	Params        string `json:"params"`
	WebURL        string `json:"web_url"`
	WebMethod     string `json:"web_method"`
	ResponseField string `json:"response_field"`
	HeaderName    string `json:"header_name"`
	HeaderValue   string `json:"header_value"`
}

func (r *codexRuntime) SaveWebCommand(in CodexRMCommandInput) error {
	name := strings.TrimSpace(in.Name)
	if !validCodexCommand(name) || name == "help" || name == "new" || name == "status" || name == "stop" {
		return errors.New("命令名无效")
	}
	if in.WebURL == "" || (!strings.HasPrefix(in.WebURL, "https://") && !strings.HasPrefix(in.WebURL, "http://")) {
		return errors.New("接口地址无效")
	}
	params := strings.TrimSpace(in.Params)
	if params == "" {
		params = "[]"
	}
	var parsed []struct {
		Name string `json:"name"`
		In   string `json:"in"`
	}
	if json.Unmarshal([]byte(params), &parsed) != nil {
		return errors.New("参数定义无效")
	}
	seen := map[string]bool{}
	for _, param := range parsed {
		paramName := strings.TrimSpace(param.Name)
		invalid := paramName == "" || seen[paramName]
		for _, r := range paramName {
			if r <= 32 {
				invalid = true
			}
		}
		if invalid {
			return errors.New("参数定义无效")
		}
		if param.In != "query" && param.In != "json" {
			return errors.New("参数定义无效")
		}
		seen[paramName] = true
	}
	repo := r.repo()
	current, err := repo.CommandByName(name)
	if err != nil {
		return err
	}
	if current != nil {
		return errors.New("命令名冲突")
	}
	current = &model.CodexRMCommand{Name: name, HandlerType: "web", Status: "registered", Enabled: false}
	current.Help = in.Help
	current.TimeoutSec = in.Timeout
	if current.TimeoutSec <= 0 || current.TimeoutSec > 30 {
		current.TimeoutSec = 10
	}
	current.MaxBytes = 4000
	current.MinArgs = len(parsed)
	current.MaxArgs = len(parsed)
	current.Params = params
	current.WebURL = in.WebURL
	method := strings.ToUpper(in.WebMethod)
	if method != "POST" {
		method = "GET"
	}
	current.WebMethod = method
	current.ResponseField = in.ResponseField
	if in.HeaderName != "" {
		current.WebHeaderName = in.HeaderName
		if in.HeaderValue != "" {
			current.WebHeaderVal = in.HeaderValue
		}
	}
	return repo.SaveCommand(current)
}

func validCodexCommand(name string) bool {
	if name == "" || len(name) > 32 {
		return false
	}
	for i, ch := range name {
		ok := ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-'
		if i == 0 && (ch < 'a' || ch > 'z') {
			return false
		}
		if !ok {
			return false
		}
	}
	return true
}

func (r *codexRuntime) SetCommandEnabled(name string, enabled bool) error {
	repo := r.repo()
	row, err := repo.CommandByName(name)
	if err != nil || row == nil {
		return errors.New("命令不存在")
	}
	if enabled && row.HandlerType == "local" {
		if err = r.syncLocalCommands(); err != nil {
			return errors.New("命令未在 Agent 登记")
		}
		row, err = repo.CommandByName(name)
		if err != nil || row == nil || row.Status == "missing" {
			return errors.New("命令未在 Agent 登记")
		}
	}
	row.Enabled = enabled
	if err = repo.SaveCommand(row); err != nil {
		return err
	}
	return r.pushPolicy()
}

func (r *codexRuntime) SetCommandUsers(name string, wxids []string) error {
	row, err := r.repo().CommandByName(name)
	if err != nil || row == nil {
		return errors.New("命令不存在")
	}
	clean := make([]string, 0, len(wxids))
	seen := map[string]bool{}
	for _, wxid := range wxids {
		wxid = strings.TrimSpace(wxid)
		if wxid == "" || strings.Contains(wxid, "@chatroom") || seen[wxid] {
			continue
		}
		seen[wxid] = true
		clean = append(clean, wxid)
	}
	if err = r.repo().ReplaceGrants(name, clean); err != nil {
		return err
	}
	return r.pushPolicy()
}

func (r *codexRuntime) Access(wxid string) (CodexRMAccessView, error) {
	row, err := r.repo().Access(wxid)
	if err != nil {
		return CodexRMAccessView{}, err
	}
	grants, err := r.repo().Grants(wxid)
	if err != nil {
		return CodexRMAccessView{}, err
	}
	view := CodexRMAccessView{WeChatID: wxid, Mode: "text"}
	if row != nil {
		view.Enabled = row.Enabled
		view.CodexRMProfile = row.CodexRMProfile
		if row.Mode == "tools" || row.Mode == "admin" {
			view.Mode = row.Mode
		}
	}
	for _, grant := range grants {
		view.Commands = append(view.Commands, grant.CommandName)
	}
	return view, nil
}

func (r *codexRuntime) SaveAccess(wxid string, enabled bool, mode string, commands []string, profile *model.CodexRMProfile) error {
	if wxid == "" || strings.Contains(wxid, "@chatroom") {
		return errors.New("无效的微信用户")
	}
	if mode != "tools" && mode != "admin" {
		mode = "text"
	}
	if profile != nil && !validCodexProfile(*profile) {
		return errors.New("工作区、模型或提示词无效")
	}
	clean := []string{}
	seen := map[string]bool{}
	for _, name := range commands {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		row, err := r.repo().CommandByName(name)
		if err != nil || row == nil {
			return errors.New("命令不存在")
		}
		seen[name] = true
		clean = append(clean, name)
	}
	if err := r.repo().SaveAccessAndGrants(wxid, enabled, mode, profile, clean); err != nil {
		return err
	}
	return r.pushPolicy()
}

func (r *codexRuntime) syncLocalCommands() error {
	relay := r.currentRelay()
	if relay == nil {
		if err := r.connect(); err != nil {
			return nil
		}
		relay = r.currentRelay()
		if relay == nil {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := relay.Call(ctx, "codexrm/wx/commands/list", map[string]any{})
	if err != nil {
		return err
	}
	var payload struct {
		Cwd      string `json:"cwd"`
		Commands []struct {
			Name    string `json:"name"`
			Help    string `json:"help"`
			MaxArgs int    `json:"maxArgs"`
		} `json:"commands"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return errors.New("命令列表无效")
	}
	r.mu.Lock()
	r.agentCwd = payload.Cwd
	r.mu.Unlock()
	repo := r.repo()
	seen := map[string]bool{}
	for _, item := range payload.Commands {
		seen[item.Name] = true
		current, err := repo.CommandByName(item.Name)
		if err != nil {
			return err
		}
		if current == nil {
			if err = repo.SaveCommand(&model.CodexRMCommand{Name: item.Name, Help: item.Help, HandlerType: "local", Enabled: false, TimeoutSec: 15, MaxBytes: 4000, MaxArgs: item.MaxArgs, Status: "registered"}); err != nil {
				return err
			}
			continue
		}
		if current.HandlerType == "local" {
			current.Help, current.MaxArgs, current.Status = item.Help, item.MaxArgs, "registered"
			if err = repo.SaveCommand(current); err != nil {
				return err
			}
			continue
		}
		if current.Name == item.Name && current.HandlerType != "local" {
			current.Status = "conflict"
			if err = repo.SaveCommand(current); err != nil {
				return err
			}
		}
	}
	rows, err := repo.Commands()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.HandlerType == "local" && !seen[row.Name] {
			row.Status = "missing"
			row.Enabled = false
			if err = repo.SaveCommand(&row); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *codexRuntime) pushPolicy() error {
	relay := r.currentRelay()
	if relay == nil {
		return nil
	}
	return r.syncPolicy(relay)
}

// The relay can stay up while the Agent restarts and loses its in-memory policy.
// Reapply the current policy before forwarding actions that need Agent authorization.
func (r *codexRuntime) prepareRelay() (*codexrm.Relay, error) {
	if err := r.connect(); err != nil {
		return nil, err
	}
	relay := r.currentRelay()
	if relay == nil {
		return nil, errors.New("Agent 离线，恢复后请重新提交。")
	}
	if err := r.syncPolicy(relay); err != nil {
		return nil, err
	}
	return relay, nil
}

func (r *codexRuntime) syncPolicy(relay *codexrm.Relay) error {
	r.policyMu.Lock()
	defer r.policyMu.Unlock()
	repo := r.repo()
	commands, err := repo.Commands()
	if err != nil {
		return err
	}
	access, err := repo.AllAccess()
	if err != nil {
		return err
	}
	grants, err := repo.AllGrants()
	if err != nil {
		return err
	}
	local := map[string]bool{}
	enabled := []string{}
	for _, command := range commands {
		if command.HandlerType == "local" && command.Status == "registered" {
			local[command.Name] = true
			if command.Enabled {
				enabled = append(enabled, command.Name)
			}
		}
	}
	policyAccess := map[string]any{}
	for _, row := range access {
		names := []string{}
		for _, grant := range grants {
			if grant.WeChatID == row.WeChatID && local[grant.CommandName] {
				names = append(names, grant.CommandName)
			}
		}
		mode := "text"
		if row.Mode == "tools" || row.Mode == "admin" {
			mode = row.Mode
		}
		policyAccess[row.WeChatID] = map[string]any{"enabled": row.Enabled, "mode": mode, "commands": names, "workspace": row.Workspace, "model": row.Model, "prompt": row.Prompt}
	}
	groups, err := repo.EnabledGroups()
	if err != nil {
		return err
	}
	policyGroups := map[string]model.CodexRMGroup{}
	for _, group := range groups {
		policyGroups[group.GroupID] = group
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	summaries := map[string]model.CodexRMProfile{}
	rooms, _ := NewChatRoomSettingsService(ctx).GetAllEnableAISummary()
	for _, room := range rooms {
		if room == nil || !validCodexGroup(room.ChatRoomID) {
			continue
		}
		group, err := repo.Group(room.ChatRoomID)
		if err == nil && group != nil {
			summaries[room.ChatRoomID] = group.CodexRMProfile
		}
	}
	moments, _ := NewMomentsService(ctx).GetFriendCircleSettings()
	autoMoments := moments != nil && ((moments.AutoComment != nil && *moments.AutoComment) ||
		(moments.AutoLike != nil && *moments.AutoLike))
	global, _ := NewGlobalSettingsService(ctx).GetGlobalSettings()
	memory := global != nil && (global.MemoryEnabled == nil || *global.MemoryEnabled) && vars.MemoryService != nil
	_, err = relay.Call(ctx, "codexrm/wx/policy/set", map[string]any{
		"enabled": enabled, "access": policyAccess, "groups": policyGroups, "summaries": summaries, "moments": autoMoments, "memory": memory,
	})
	if err != nil {
		log.Printf("codexrm task=policy command=policy status=failed")
	}
	return err
}
