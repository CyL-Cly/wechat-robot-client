package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"wechat-robot-client/interface/ai"
	pluginIface "wechat-robot-client/interface/plugin"
	"wechat-robot-client/model"
	"wechat-robot-client/pkg/robot"
	"wechat-robot-client/plugin"
	"wechat-robot-client/vars"
)

type countingMemoryService struct {
	ai.MemoryService
	count    atomic.Int32
	notified chan struct{}
}

func (s *countingMemoryService) NotifyMessage(context.Context, *model.Message) {
	s.count.Add(1)
	select {
	case s.notified <- struct{}{}:
	default:
	}
}

type countingTextPlugin struct {
	count atomic.Int32
	run   chan struct{}
}

func (p *countingTextPlugin) GetName() string                            { return "counting-text" }
func (p *countingTextPlugin) GetLabels() []string                        { return []string{"text"} }
func (p *countingTextPlugin) Match(*pluginIface.MessageContext) bool     { return true }
func (p *countingTextPlugin) PreAction(*pluginIface.MessageContext) bool { return true }
func (p *countingTextPlugin) PostAction(*pluginIface.MessageContext)     {}
func (p *countingTextPlugin) Run(*pluginIface.MessageContext) {
	p.count.Add(1)
	select {
	case p.run <- struct{}{}:
	default:
	}
}

func TestProcessMessageDuplicateSkipsSideEffects(t *testing.T) {
	db := openKnowledgeCorrectnessDB(t, &model.Message{}, &model.MessageReceipt{})
	for _, statement := range []string{
		`CREATE TABLE global_settings (id INTEGER PRIMARY KEY AUTOINCREMENT)`,
		`CREATE TABLE friend_settings (id INTEGER PRIMARY KEY AUTOINCREMENT, wechat_id TEXT)`,
		`CREATE TABLE contacts (id INTEGER PRIMARY KEY AUTOINCREMENT, wechat_id TEXT, last_active_at INTEGER)`,
		`INSERT INTO contacts (wechat_id, last_active_at) VALUES ('peer', 0)`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}

	oldDB, oldRuntime, oldPlugins, oldMemory, oldWebhook := vars.DB, vars.RobotRuntime, vars.MessagePlugin, vars.MemoryService, vars.Webhook
	memory := &countingMemoryService{notified: make(chan struct{}, 2)}
	textPlugin := &countingTextPlugin{run: make(chan struct{}, 2)}
	plugins := plugin.NewMessagePlugin()
	plugins.Register(textPlugin)
	vars.DB = db
	vars.RobotRuntime = &robot.Robot{RobotCode: "robot", WxID: "bot"}
	vars.MessagePlugin = plugins
	vars.MemoryService = memory
	vars.Webhook.URL = ""
	vars.Webhook.Headers = nil
	t.Cleanup(func() {
		vars.DB, vars.RobotRuntime, vars.MessagePlugin, vars.MemoryService, vars.Webhook = oldDB, oldRuntime, oldPlugins, oldMemory, oldWebhook
	})

	peer, bot, content := "peer", "bot", "hello"
	syncMessage := robot.SyncMessage{AddMsgs: []robot.Message{{
		NewMsgId:     9001,
		MsgId:        100,
		MsgType:      model.MsgTypeText,
		FromUserName: robot.SKBuiltinStringT{String: &peer},
		ToUserName:   robot.SKBuiltinStringT{String: &bot},
		Content:      robot.SKBuiltinStringT{String: &content},
		CreateTime:   time.Now().Unix(),
	}}}
	service := NewMessageService(context.Background())
	service.ProcessMessage(syncMessage)
	for name, ch := range map[string]<-chan struct{}{"memory": memory.notified, "plugin": textPlugin.run} {
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s side effect did not run on first delivery", name)
		}
	}

	service.ProcessMessage(syncMessage)
	select {
	case <-memory.notified:
		t.Fatal("memory side effect ran twice")
	case <-time.After(100 * time.Millisecond):
	}
	if memory.count.Load() != 1 || textPlugin.count.Load() != 1 {
		t.Fatalf("memory count=%d plugin count=%d, want one each", memory.count.Load(), textPlugin.count.Load())
	}
	var messageCount, receiptCount int64
	if err := db.Model(&model.Message{}).Where("msg_id = ?", 9001).Count(&messageCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.MessageReceipt{}).Where("robot_code = ? AND msg_id = ?", "robot", 9001).Count(&receiptCount).Error; err != nil {
		t.Fatal(err)
	}
	if messageCount != 1 || receiptCount != 1 {
		t.Fatalf("messages=%d receipts=%d, want one each", messageCount, receiptCount)
	}
}
