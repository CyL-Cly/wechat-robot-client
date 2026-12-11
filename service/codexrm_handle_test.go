package service

import (
	"context"
	"testing"
	"time"

	"wechat-robot-client/interface/plugin"
	"wechat-robot-client/model"
)

func TestQueuedFollowUpRunsBeforePrimaryTurnCompletes(t *testing.T) {
	r := &codexRuntime{}
	finishPrimary := make(chan struct{})
	defer close(finishPrimary)
	followUp := make(chan *codexTurn, 1)
	primary := codexJob{op: "codex", run: func(_ *codexTurn, started func(string, string)) {
		started("thread-1", "turn-1")
		<-finishPrimary
	}}
	if reply := r.enqueueSession("wxid_peer", false, primary); reply != "" {
		t.Fatal(reply)
	}
	supplement := codexJob{op: "codex", run: func(active *codexTurn, _ func(string, string)) {
		followUp <- active
	}}
	if reply := r.enqueueSession("wxid_peer", false, supplement); reply != "" {
		t.Fatal(reply)
	}
	select {
	case active := <-followUp:
		if active == nil || active.threadID != "thread-1" || active.turnID != "turn-1" {
			t.Fatalf("follow-up did not target the active turn: %#v", active)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("follow-up waited for the primary reply")
	}
}

func TestSteerFallbackRequiresDefiniteRejection(t *testing.T) {
	for _, message := range []string{"no active turn to steer", "thread not loaded: original", "method not allowed"} {
		if !steerRejected(message, "original") {
			t.Fatalf("lost follow-up after explicit rejection %q", message)
		}
	}
	for _, message := range []string{"结果待确认", "无权操作该会话", "Agent 离线，恢复后请重新提交。"} {
		if steerRejected(message, "original") {
			t.Fatalf("resubmitted a follow-up after %q", message)
		}
	}
}

func TestReplyAllowlistBlocksRoomsAndStrangers(t *testing.T) {
	t.Setenv("CODEXRM_REPLY_ALLOWLIST", "")
	if !replyAllowed("wxid_peer") {
		t.Fatal("empty allowlist should allow a private wxid")
	}
	if replyAllowed("123@chatroom") || replyAllowed("wxid_peer@chatroom") {
		t.Fatal("chatroom must be blocked")
	}
	t.Setenv("CODEXRM_REPLY_ALLOWLIST", "wxid_kue_a, wxid_69i_b")
	if !replyAllowed("wxid_kue_a") || !replyAllowed("wxid_69i_b") {
		t.Fatal("listed peers were rejected")
	}
	if replyAllowed("wxid_other") || replyAllowed("123@chatroom") {
		t.Fatal("unlisted target was allowed")
	}
}

func TestPrivateCommandMessagesSkipMemory(t *testing.T) {
	// Command messages must return before accessing the memory store.
	memory := &MemoryService{}
	for _, message := range []model.Message{
		{Type: model.MsgTypeText, FromWxID: "wxid_peer", SenderWxID: "wxid_peer", Content: " \t/status"},
		{Type: model.MsgTypeText, FromWxID: "wxid_peer", SenderWxID: "wxid_bot", Content: "当前空闲", MessageSource: model.CommandReplySource},
	} {
		memory.NotifyMessage(context.Background(), &message)
	}
}

func TestRetiredChatCommandsStopBeforeDispatch(t *testing.T) {
	for _, text := range []string{
		"#\u8fc7\u6ed1\u5757\u5bc6\u94a5",
		"#AI\u64ad\u5ba2 sample",
		"#\u5f55\u5165\u77e5\u8bc6\u5e93 docs",
		"#\u52a0\u5165\u9ed1\u540d\u5355",
		"#\u5207\u6362\u804a\u5929\u6a21\u578b gpt-test",
	} {
		message := &model.Message{Content: text, SenderWxID: "wxid_peer", FromWxID: "wxid_peer"}
		(&MessageService{}).ProcessTextMessage(message, nil)
		runtime := &codexRuntime{}
		if !runtime.Handle(&plugin.MessageContext{Message: message, MessageContent: text}) {
			t.Errorf("private chat did not consume %q", text)
		}
		message.IsChatRoom, message.IsAtMe, message.FromWxID = true, true, "group@chatroom"
		if !runtime.Handle(&plugin.MessageContext{Message: message, MessageContent: "@bot\u2005 " + text}) {
			t.Errorf("group chat did not consume %q", text)
		}
	}
	for _, text := range []string{"", "/help", "how do I use #\u5207\u6362\u804a\u5929\u6a21\u578b?", "#topic"} {
		if isRetiredChatCommand(&model.Message{}, text) {
			t.Errorf("filtered ordinary text or a Codex command: %q", text)
		}
	}
}
