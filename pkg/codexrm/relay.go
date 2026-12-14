package codexrm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type ClaimResult struct {
	ClientID string
	Token    string
}

func Claim(ctx context.Context, serverURL, code string) (ClaimResult, error) {
	body, _ := json.Marshal(map[string]string{"code": code, "clientName": "wx-bot", "deviceType": "robot"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(serverURL, "/")+"/api/v1/client/claim", bytes.NewReader(body))
	if err != nil {
		return ClaimResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ClaimResult{}, err
	}
	defer resp.Body.Close()
	var payload struct {
		ClientID string `json:"clientId"`
		Token    string `json:"token"`
		Error    string `json:"error"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return ClaimResult{}, err
	}
	if resp.StatusCode != 200 || payload.Token == "" {
		if payload.Error == "" {
			payload.Error = "配对失败"
		}
		return ClaimResult{}, errors.New(payload.Error)
	}
	return ClaimResult{ClientID: payload.ClientID, Token: payload.Token}, nil
}

var ErrTurnInterrupted = errors.New("任务已停止")

type callResult struct {
	raw json.RawMessage
	err error
}

type turnWaiter struct {
	threadID string
	ch       chan json.RawMessage
}

type Relay struct {
	mu          sync.Mutex
	writeMu     sync.Mutex
	agentOnline bool
	conn        *websocket.Conn
	pending     map[string]chan callResult
	waiters     []*turnWaiter
	recent      map[string][]json.RawMessage
	closed      chan struct{}
	next        int
	onRequest   func(*Relay, string, json.RawMessage)
}

func DialRelay(ctx context.Context, serverURL, token string, handlers ...func(*Relay, string, json.RawMessage)) (*Relay, error) {
	base := strings.TrimRight(serverURL, "/")
	wsURL := base + "/api/v1/client/ws"
	wsURL = strings.Replace(wsURL, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1)
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second, Subprotocols: []string{"codexrm"}}
	conn, _, err := dialer.DialContext(ctx, wsURL, http.Header{"Authorization": []string{"Bearer " + token}})
	if err != nil {
		return nil, err
	}
	relay := &Relay{conn: conn, pending: map[string]chan callResult{}, recent: map[string][]json.RawMessage{}, closed: make(chan struct{})}
	if len(handlers) > 0 {
		relay.onRequest = handlers[0]
	}
	go relay.read(conn)
	return relay, nil
}

func (r *Relay) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.conn != nil {
		_ = r.conn.Close()
		r.conn = nil
	}
}

func (r *Relay) Online() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.conn != nil
}

func (r *Relay) AgentOnline() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.conn != nil && r.agentOnline
}

func (r *Relay) read(conn *websocket.Conn) {
	defer close(r.closed)
	defer conn.Close()
	for {
		var env struct {
			Type    string          `json:"type"`
			Status  string          `json:"status"`
			Message json.RawMessage `json:"message"`
			Error   string          `json:"error"`
		}
		if conn.ReadJSON(&env) != nil {
			r.failPending(errors.New("结果待确认"), true)
			return
		}
		if env.Type == "welcome" || env.Type == "agent_status" {
			r.mu.Lock()
			r.agentOnline = env.Status == "connected"
			r.mu.Unlock()
			continue
		}
		if env.Type == "error" {
			r.failPending(errors.New(relayFailure(env.Error)), false)
			continue
		}
		if env.Type != "server_message" || len(env.Message) == 0 {
			continue
		}
		var head struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.Unmarshal(env.Message, &head)
		if head.Method == "codexrm/wx/history/query" && r.onRequest != nil {
			r.onRequest(r, head.Method, head.Params)
			continue
		}
		if head.Method != "" || len(head.ID) == 0 || string(head.ID) == "null" {
			r.rememberNote(env.Message)
			continue
		}
		r.mu.Lock()
		ch := r.pending[string(head.ID)]
		delete(r.pending, string(head.ID))
		r.mu.Unlock()
		if ch != nil {
			ch <- callResult{raw: env.Message}
		}
	}
}

func relayFailure(message string) string {
	text := strings.TrimSpace(message)
	lower := strings.ToLower(text)
	if text == "" || strings.Contains(lower, "offline") || strings.Contains(text, "离线") {
		return "Agent 离线，恢复后请重新提交。"
	}
	return text
}

func (r *Relay) failPending(err error, dropConn bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if dropConn {
		r.conn = nil
	}
	for id, ch := range r.pending {
		ch <- callResult{err: err}
		delete(r.pending, id)
	}
}

func (r *Relay) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	r.mu.Lock()
	if r.conn == nil {
		r.mu.Unlock()
		return nil, errors.New("Agent 离线，恢复后请重新提交。")
	}
	r.next++
	id := strconv.Itoa(r.next)
	ch := make(chan callResult, 1)
	r.pending[id] = ch
	conn := r.conn
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.pending, id)
		r.mu.Unlock()
	}()
	number, _ := strconv.Atoi(id)
	message, _ := json.Marshal(map[string]any{"id": number, "method": method, "params": params})
	if err := r.write(ctx, conn, message); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, errors.New("结果待确认")
	case <-r.closed:
		return nil, errors.New("结果待确认")
	case result := <-ch:
		if result.err != nil {
			return nil, result.err
		}
		var resp struct {
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(result.raw, &resp) != nil {
			return nil, errors.New("命令执行失败")
		}
		if resp.Error != nil {
			message := publicCodexError(resp.Error.Message)
			if message == "" {
				return nil, errors.New("命令执行失败")
			}
			return nil, errors.New(message)
		}
		return resp.Result, nil
	}
}

func (r *Relay) write(ctx context.Context, conn *websocket.Conn, message []byte) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	if ctx.Err() != nil {
		return errors.New("请求已超时，请重试")
	}
	deadline := time.Now().Add(10 * time.Second)
	if callDeadline, ok := ctx.Deadline(); ok && callDeadline.Before(deadline) {
		deadline = callDeadline
	}
	_ = conn.SetWriteDeadline(deadline)
	if err := conn.WriteJSON(map[string]any{"type": "client_message", "message": json.RawMessage(message)}); err != nil {
		r.Close()
		return errors.New("结果待确认")
	}
	return nil
}

func (r *Relay) rememberNote(raw json.RawMessage) {
	var note struct {
		Params struct {
			ThreadID string `json:"threadId"`
		} `json:"params"`
	}
	_ = json.Unmarshal(raw, &note)
	r.mu.Lock()
	defer r.mu.Unlock()
	if note.Params.ThreadID != "" {
		buf := append(r.recent[note.Params.ThreadID], append(json.RawMessage(nil), raw...))
		if len(buf) > 32 {
			buf = buf[len(buf)-32:]
		}
		r.recent[note.Params.ThreadID] = buf
	}
	for _, waiter := range r.waiters {
		if waiter.threadID != "" && note.Params.ThreadID != "" && waiter.threadID != note.Params.ThreadID {
			continue
		}
		select {
		case waiter.ch <- raw:
		default:
		}
	}
}

func (r *Relay) WaitTurn(ctx context.Context, threadID, turnID string) (string, error) {
	ch := make(chan json.RawMessage, 64)
	waiter := &turnWaiter{threadID: threadID, ch: ch}
	r.mu.Lock()
	r.waiters = append(r.waiters, waiter)
	recent := append([]json.RawMessage(nil), r.recent[threadID]...)
	r.mu.Unlock()
	defer r.removeWaiter(waiter)
	var parts []string
	for _, raw := range recent {
		text, done, err := turnNote(raw, threadID, turnID, &parts)
		if done {
			return text, err
		}
	}
	for {
		select {
		case <-ctx.Done():
			return "", errors.New("结果待确认")
		case <-r.closed:
			return "", errors.New("结果待确认")
		case raw := <-ch:
			text, done, err := turnNote(raw, threadID, turnID, &parts)
			if done {
				return text, err
			}
		}
	}
}

func (r *Relay) removeWaiter(target *turnWaiter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.waiters[:0]
	for _, waiter := range r.waiters {
		if waiter != target {
			kept = append(kept, waiter)
		}
	}
	r.waiters = kept
}

func turnNote(raw json.RawMessage, threadID, turnID string, parts *[]string) (string, bool, error) {
	var note struct {
		Method string `json:"method"`
		Params struct {
			ThreadID string `json:"threadId"`
			TurnID   string `json:"turnId"`
			Item     struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
			Turn struct {
				ID     string       `json:"id"`
				Status string       `json:"status"`
				Error  *turnFailure `json:"error"`
				Items  []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"items"`
			} `json:"turn"`
		} `json:"params"`
	}
	if json.Unmarshal(raw, &note) != nil {
		return "", false, nil
	}
	if note.Params.ThreadID != "" && threadID != "" && note.Params.ThreadID != threadID {
		return "", false, nil
	}
	if note.Method == "codexrm/wx/textonly/blocked" {
		return "", true, errors.New("仅文本模式不可用")
	}
	if strings.Contains(note.Method, "agentMessage") && strings.TrimSpace(note.Params.Item.Text) != "" {
		if turnID == "" || note.Params.TurnID == "" || note.Params.TurnID == turnID {
			*parts = append(*parts, note.Params.Item.Text)
		}
	}
	if note.Method != "turn/completed" {
		return "", false, nil
	}
	if turnID != "" && note.Params.Turn.ID != "" && note.Params.Turn.ID != turnID {
		return "", false, nil
	}
	switch note.Params.Turn.Status {
	case "interrupted":
		return "", true, ErrTurnInterrupted
	case "failed":
		return "", true, note.Params.Turn.Error.asError()
	}
	var collected []string
	for _, item := range note.Params.Turn.Items {
		if item.Type == "agentMessage" && strings.TrimSpace(item.Text) != "" {
			collected = append(collected, item.Text)
		}
	}
	if len(collected) == 0 {
		collected = *parts
	}
	if len(collected) == 0 {
		return "", true, errors.New("（无文本结果）")
	}
	return strings.Join(collected, "\n"), true, nil
}
