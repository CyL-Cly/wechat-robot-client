package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"wechat-robot-client/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openCorrectnessDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:repository-%d?mode=memory&cache=shared", time.Now().UnixNano())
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
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDeleteChatRoomMembersScopesChatRoom(t *testing.T) {
	db := openCorrectnessDB(t, &model.ChatRoomMember{})
	repo := NewChatRoomMemberRepo(context.Background(), db)
	notLeft := false
	for _, room := range []string{"room-a", "room-b"} {
		if err := repo.Create(&model.ChatRoomMember{ChatRoomID: room, WechatID: "shared-user", IsLeaved: &notLeft}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.DeleteChatRoomMembers("room-a", []string{"shared-user"}); err != nil {
		t.Fatal(err)
	}
	roomA, err := repo.GetChatRoomMember("room-a", "shared-user")
	if err != nil || roomA == nil || roomA.IsLeaved == nil || !*roomA.IsLeaved || roomA.LeavedAt == nil {
		t.Fatalf("room A member = %#v, err=%v", roomA, err)
	}
	roomB, err := repo.GetChatRoomMember("room-b", "shared-user")
	if err != nil || roomB == nil || roomB.IsLeaved == nil || *roomB.IsLeaved || roomB.LeavedAt != nil {
		t.Fatalf("room B member changed: %#v, err=%v", roomB, err)
	}
}

func TestGlobalSettingsUpdateDistinguishesMissingAndEmpty(t *testing.T) {
	db := openCorrectnessDB(t)
	if err := db.Exec(`CREATE TABLE global_settings (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		chat_base_url TEXT DEFAULT '',
		chat_api_key TEXT DEFAULT '',
		chat_model TEXT DEFAULT '',
		chat_prompt TEXT,
		friend_sync_cron TEXT DEFAULT ''
	)`).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewGlobalSettingsRepo(context.Background(), db)
	original := &model.GlobalSettings{
		ChatBaseURL:    "http://original.local",
		ChatAPIKey:     "unchanged-test-value",
		ChatModel:      "original-model",
		ChatPrompt:     "original-prompt",
		FriendSyncCron: "protected-cron",
	}
	if err := db.Exec(`INSERT INTO global_settings
		(chat_base_url, chat_api_key, chat_model, chat_prompt, friend_sync_cron) VALUES (?, ?, ?, ?, ?)`,
		original.ChatBaseURL, original.ChatAPIKey, original.ChatModel, original.ChatPrompt, original.FriendSyncCron).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw("SELECT LAST_INSERT_ROWID()").Scan(&original.ID).Error; err != nil {
		t.Fatal(err)
	}

	update := func(payload string) *model.GlobalSettings {
		t.Helper()
		var settings model.GlobalSettings
		if err := json.Unmarshal([]byte(payload), &settings); err != nil {
			t.Fatal(err)
		}
		if err := repo.Update(&settings); err != nil {
			t.Fatal(err)
		}
		got, err := repo.GetGlobalSettings()
		if err != nil || got == nil {
			t.Fatalf("GetGlobalSettings() = %#v, %v", got, err)
		}
		return got
	}

	got := update(fmt.Sprintf(`{"id":%d,"chat_model":"new-model","friend_sync_cron":"attempted-change"}`, original.ID))
	if got.ChatBaseURL != original.ChatBaseURL || got.ChatPrompt != original.ChatPrompt || got.ChatAPIKey != original.ChatAPIKey {
		t.Fatalf("missing fields changed: %#v", got)
	}
	if got.ChatModel != "new-model" || got.FriendSyncCron != "protected-cron" {
		t.Fatalf("submitted or protected field mismatch: %#v", got)
	}

	got = update(fmt.Sprintf(`{"id":%d,"chat_base_url":"","chat_model":"","chat_prompt":""}`, original.ID))
	if got.ChatBaseURL != "" || got.ChatModel != "" || got.ChatPrompt != "" {
		t.Fatalf("explicit empty values were not saved: %#v", got)
	}

	got = update(fmt.Sprintf(`{"id":%d,"chat_base_url":"http://new.local","chat_model":"model-v2","chat_prompt":"prompt-v2"}`, original.ID))
	if got.ChatBaseURL != "http://new.local" || got.ChatModel != "model-v2" || got.ChatPrompt != "prompt-v2" {
		t.Fatalf("non-empty values were not saved: %#v", got)
	}
}

func TestCreateReceivedDeduplicatesSequentialAndConcurrent(t *testing.T) {
	db := openCorrectnessDB(t, &model.Message{}, &model.MessageReceipt{})
	repo := NewMessageRepo(context.Background(), db)
	created, err := repo.CreateReceived(&model.Message{MsgId: 1001, Content: "first"}, "robot-a")
	if err != nil || !created {
		t.Fatalf("first create = %v, %v", created, err)
	}
	created, err = repo.CreateReceived(&model.Message{MsgId: 1001, Content: "duplicate"}, "robot-a")
	if err != nil || created {
		t.Fatalf("duplicate create = %v, %v", created, err)
	}

	start := make(chan struct{})
	results := make(chan struct {
		created bool
		err     error
	}, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			created, err := repo.CreateReceived(&model.Message{MsgId: 2002, Content: "concurrent"}, "robot-a")
			results <- struct {
				created bool
				err     error
			}{created: created, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	createdCount := 0
	for result := range results {
		if result.err != nil {
			t.Fatalf("concurrent create error: %v", result.err)
		}
		if result.created {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatalf("concurrent created count = %d, want 1", createdCount)
	}
	created, err = repo.CreateReceived(&model.Message{MsgId: 2002}, "robot-b")
	if err != nil || !created {
		t.Fatalf("different robot scope = %v, %v", created, err)
	}

	var messageCount, receiptCount int64
	if err := db.Model(&model.Message{}).Where("msg_id = ?", 2002).Count(&messageCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.MessageReceipt{}).Where("msg_id = ?", 2002).Count(&receiptCount).Error; err != nil {
		t.Fatal(err)
	}
	if messageCount != 2 || receiptCount != 2 {
		t.Fatalf("messages=%d receipts=%d, want two robot-scoped rows", messageCount, receiptCount)
	}
}

type correctnessSQLRecorder struct {
	logger.Interface
	mu         sync.Mutex
	statements []string
}

func (r *correctnessSQLRecorder) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	r.mu.Lock()
	r.statements = append(r.statements, sql)
	r.mu.Unlock()
}

func TestAIMessageContextOrdersBeforeFind(t *testing.T) {
	recorder := &correctnessSQLRecorder{}
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DryRun: true, DisableAutomaticPing: true, Logger: recorder})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewMessageRepo(context.Background(), db)
	message := &model.Message{ID: 100, FromWxID: "peer", SenderWxID: "peer", CreatedAt: time.Now().Unix()}
	if _, err := repo.GetFriendAIMessageContext(message); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetChatRoomAIMessageContext(message); err != nil {
		t.Fatal(err)
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if len(recorder.statements) != 2 {
		t.Fatalf("recorded %d statements, want 2", len(recorder.statements))
	}
	for _, statement := range recorder.statements {
		if !strings.Contains(statement, "ORDER BY id ASC") {
			t.Errorf("query has no ascending order: %s", statement)
		}
	}
}
