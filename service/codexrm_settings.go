package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"wechat-robot-client/interface/plugin"
	"wechat-robot-client/model"
	"wechat-robot-client/pkg/codexrm"
	"wechat-robot-client/repository"
	"wechat-robot-client/vars"
)

var codexRM = &codexRuntime{}

func HandleCodexRM(ctx *plugin.MessageContext) bool { return codexRM.Handle(ctx) }

func CodexRM() *codexRuntime { return codexRM }

type codexRuntime struct {
	connectionMu     sync.Mutex
	policyMu         sync.Mutex
	groupConfigMu    sync.Mutex
	sessionQueues    map[string]chan codexJob
	groupHistory     map[string]groupHistoryTurn
	mu               sync.Mutex
	relay            *codexrm.Relay
	textOnlyVerified bool
	agentCwd         string
}

type CodexRMSettingsView struct {
	Enabled          bool   `json:"enabled"`
	Paired           bool   `json:"paired"`
	AgentOnline      bool   `json:"agent_online"`
	ServerURL        string `json:"server_url"`
	WorkspaceAlias   string `json:"workspace_alias"`
	TextOnlyVerified bool   `json:"text_only_verified"`
	AgentCwd         string `json:"agent_cwd"`
}

type CodexRMCommandView struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	Help             string   `json:"help"`
	HandlerType      string   `json:"handler_type"`
	Enabled          bool     `json:"enabled"`
	Timeout          int      `json:"timeout"`
	Params           string   `json:"params"`
	WebURL           string   `json:"web_url"`
	WebMethod        string   `json:"web_method"`
	ResponseField    string   `json:"response_field"`
	HeaderConfigured bool     `json:"header_configured"`
	AllowedWeChatIDs []string `json:"allowed_wechat_ids"`
	Status           string   `json:"status"`
}

type CodexRMAccessView struct {
	model.CodexRMProfile
	WeChatID string   `json:"wechat_id"`
	Enabled  bool     `json:"enabled"`
	Mode     string   `json:"mode"`
	Commands []string `json:"commands"`
}

func (r *codexRuntime) repo() *repository.CodexRM {
	return repository.NewCodexRMRepo(context.Background(), vars.DB)
}

func (r *codexRuntime) View() (CodexRMSettingsView, error) {
	row, err := r.repo().Settings()
	if err != nil {
		return CodexRMSettingsView{}, err
	}
	_ = r.ensureHealth(row)
	r.mu.Lock()
	online := row.Enabled && r.relay != nil && r.relay.AgentOnline()
	verified := online && r.textOnlyVerified
	cwd := r.agentCwd
	r.mu.Unlock()
	return CodexRMSettingsView{Enabled: row.Enabled, Paired: row.ClientToken != "", AgentOnline: online, ServerURL: row.ServerURL, WorkspaceAlias: row.WorkspaceAlias, TextOnlyVerified: verified, AgentCwd: cwd}, nil
}

func (r *codexRuntime) SaveSettings(enabled bool, serverURL, alias string) error {
	r.connectionMu.Lock()
	defer r.connectionMu.Unlock()
	serverURL = strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if serverURL != "" && !strings.HasPrefix(serverURL, "https://") && !strings.HasPrefix(serverURL, "http://") {
		return errors.New("CodexRM 地址无效")
	}
	row, err := r.repo().Settings()
	if err != nil {
		return err
	}
	if row.ClientToken != "" && row.ServerURL != serverURL {
		return errors.New("请先解除原授权，再修改 CodexRM 地址")
	}
	row.Enabled, row.ServerURL, row.WorkspaceAlias = enabled, serverURL, strings.TrimSpace(alias)
	if err = r.repo().SaveSettings(row); err != nil {
		return err
	}
	if !enabled {
		r.disconnectRelay()
	}
	return r.ensureHealth(row)
}

func (r *codexRuntime) Pair(code string) error {
	r.connectionMu.Lock()
	defer r.connectionMu.Unlock()
	row, err := r.repo().Settings()
	if err != nil {
		return err
	}
	if row.ServerURL == "" {
		return errors.New("请先填写 CodexRM 地址")
	}
	if row.ClientToken != "" {
		return errors.New("该机器人已配对，请先解除原授权")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	claimed, err := codexrm.Claim(ctx, row.ServerURL, strings.TrimSpace(code))
	if err != nil {
		return err
	}
	row.ClientID, row.ClientToken = claimed.ClientID, claimed.Token
	if err = r.repo().SaveSettings(row); err != nil {
		return err
	}
	if !row.Enabled {
		return nil
	}
	return r.connectLocked(row)
}

func (r *codexRuntime) Revoke() error {
	r.connectionMu.Lock()
	defer r.connectionMu.Unlock()
	row, err := r.repo().Settings()
	if err != nil {
		return err
	}
	if row.ClientToken != "" && row.ServerURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, row.ServerURL+"/api/v1/client/revoke", nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+row.ClientToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return errors.New("无法确认解除授权，请稍后重试")
		}
		_ = resp.Body.Close()
		if (resp.StatusCode < 200 || resp.StatusCode >= 300) && resp.StatusCode != http.StatusUnauthorized {
			return errors.New("无法确认解除授权，请稍后重试")
		}
	}
	r.disconnectRelay()
	row.ClientID, row.ClientToken = "", ""
	return r.repo().SaveSettings(row)
}

func (r *codexRuntime) disconnectRelay() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.relay != nil {
		r.relay.Close()
		r.relay = nil
	}
	r.textOnlyVerified = false
	r.agentCwd = ""
}

func (r *codexRuntime) ensureHealth(row *model.CodexRMSettings) error {
	repo := r.repo()
	current, err := repo.CommandByName("health")
	if err != nil {
		return err
	}
	url := ""
	if row.ServerURL != "" {
		url = row.ServerURL + "/api/v1/health"
	}
	if current == nil {
		return repo.SaveCommand(&model.CodexRMCommand{Name: "health", Help: "查询 CodexRM 健康状态", HandlerType: "web", TimeoutSec: 10, MaxBytes: 1000, MaxArgs: 0, WebURL: url, WebMethod: "GET", ResponseField: "ok", Status: "registered"})
	}
	if url != "" && current.WebURL != url {
		current.WebURL = url
		return repo.SaveCommand(current)
	}
	return nil
}

func (r *codexRuntime) connect() error {
	r.connectionMu.Lock()
	defer r.connectionMu.Unlock()
	row, err := r.repo().Settings()
	if err != nil {
		return err
	}
	return r.connectLocked(row)
}

func (r *codexRuntime) connectLocked(row *model.CodexRMSettings) error {
	if !row.Enabled || row.ClientToken == "" || row.ServerURL == "" {
		return errors.New("Agent 离线，恢复后请重新提交。")
	}
	r.mu.Lock()
	if r.relay != nil && r.relay.Online() {
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()
	relay, err := codexrm.DialRelay(context.Background(), row.ServerURL, row.ClientToken, r.answerGroupHistory)
	if err != nil {
		return errors.New("Agent 离线，恢复后请重新提交。")
	}
	r.mu.Lock()
	if r.relay != nil {
		r.relay.Close()
	}
	r.relay = relay
	r.textOnlyVerified = false
	r.agentCwd = ""
	r.mu.Unlock()
	return nil
}

func (r *codexRuntime) currentRelay() *codexrm.Relay {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.relay != nil && r.relay.Online() {
		return r.relay
	}
	return nil
}
