package plugins

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	pluginIface "wechat-robot-client/interface/plugin"
	"wechat-robot-client/model"
	"wechat-robot-client/pkg/robot"
	"wechat-robot-client/vars"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type wxhbSend struct {
	room    string
	targets []string
}

type fakeWxhbMessageService struct {
	pluginIface.MessageServiceIface
	mu    sync.Mutex
	sends []wxhbSend
}

func (s *fakeWxhbMessageService) GetChatRoomMember(chatRoomID, wechatID string) (*model.ChatRoomMember, error) {
	return &model.ChatRoomMember{ChatRoomID: chatRoomID, WechatID: wechatID}, nil
}
func (s *fakeWxhbMessageService) SendTextMessage(toWxID, _ string, at ...string) error {
	s.mu.Lock()
	s.sends = append(s.sends, wxhbSend{room: toWxID, targets: append([]string(nil), at...)})
	s.mu.Unlock()
	return nil
}

func TestWxhbNotifyUsesRequestLocalMembers(t *testing.T) {
	dsn := fmt.Sprintf("file:wxhb-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec(`CREATE TABLE chat_room_settings (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		chat_room_id TEXT,
		wxhb_notify_enabled BOOLEAN,
		wxhb_notify_member_list TEXT
	)`).Error; err != nil {
		t.Fatal(err)
	}
	enabled := true
	for _, settings := range []*model.ChatRoomSettings{
		{ChatRoomID: "room-a@chatroom", WxhbNotifyEnabled: &enabled, WxhbNotifyMemberList: stringPointer("target-a")},
		{ChatRoomID: "room-b@chatroom", WxhbNotifyEnabled: &enabled, WxhbNotifyMemberList: stringPointer("target-b")},
	} {
		if err := db.Exec(`INSERT INTO chat_room_settings (chat_room_id, wxhb_notify_enabled, wxhb_notify_member_list) VALUES (?, ?, ?)`,
			settings.ChatRoomID, settings.WxhbNotifyEnabled, settings.WxhbNotifyMemberList).Error; err != nil {
			t.Fatal(err)
		}
	}
	oldDB, oldRuntime := vars.DB, vars.RobotRuntime
	vars.DB = db
	vars.RobotRuntime = &robot.Robot{}
	t.Cleanup(func() { vars.DB, vars.RobotRuntime = oldDB, oldRuntime })

	messageService := &fakeWxhbMessageService{}
	handler := &ChatRoomWxhbNotifyPlugin{}
	const iterations = 20
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, room := range []string{"room-a@chatroom", "room-b@chatroom"} {
		room := room
		for i := 0; i < iterations; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				handler.Run(&pluginIface.MessageContext{
					Context: context.Background(),
					Message: &model.Message{
						Type:       model.MsgTypeApp,
						AppMsgType: model.AppMsgTypeRedEnvelopes,
						FromWxID:   room,
						SenderWxID: "sender",
						Content:    `<msg><appmsg><wcpayinfo><sceneid>1000</sceneid></wcpayinfo></appmsg></msg>`,
					},
					MessageService: messageService,
				})
			}()
		}
	}
	close(start)
	wg.Wait()

	messageService.mu.Lock()
	defer messageService.mu.Unlock()
	if len(messageService.sends) != iterations*2 {
		t.Fatalf("sent %d notifications, want %d", len(messageService.sends), iterations*2)
	}
	for _, send := range messageService.sends {
		want := "target-a"
		if send.room == "room-b@chatroom" {
			want = "target-b"
		}
		if len(send.targets) != 1 || send.targets[0] != want {
			t.Errorf("room %s notified %v, want %s", send.room, send.targets, want)
		}
	}
}

func stringPointer(value string) *string { return &value }

func TestBuildNotifyTargets(t *testing.T) {
	handler := &ChatRoomWxhbNotifyPlugin{}
	members := []string{" sender ", "target-a", "target-a", "", "target-b"}
	if got := handler.buildNotifyTargets(members, "sender", ""); len(got) != 2 || got[0] != "target-a" || got[1] != "target-b" {
		t.Fatalf("targets = %v", got)
	}
	if got := handler.buildNotifyTargets(members, "sender", "target-b"); len(got) != 1 || got[0] != "target-b" {
		t.Fatalf("exclusive targets = %v", got)
	}
	if got := handler.buildNotifyTargets(members, "sender", "not-listed"); len(got) != 0 {
		t.Fatalf("unexpected exclusive targets = %v", got)
	}
}
