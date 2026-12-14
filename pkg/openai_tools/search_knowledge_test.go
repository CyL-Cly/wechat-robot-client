package openaitools

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"wechat-robot-client/interface/ai"
	"wechat-robot-client/model"
	"wechat-robot-client/pkg/robotctx"
	"wechat-robot-client/vars"

	"gorm.io/datatypes"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type promptKnowledgeService struct {
	ai.KnowledgeService
}

func TestSearchKnowledgePromptIsRequestLocal(t *testing.T) {
	dsn := fmt.Sprintf("file:openai-tools-%d?mode=memory&cache=shared", time.Now().UnixNano())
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
	if err := db.AutoMigrate(&model.KnowledgeCategory{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE chat_room_settings (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		chat_room_id TEXT,
		knowledge_categories JSON
	)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, category := range []*model.KnowledgeCategory{
		{Code: "alpha", Type: model.KnowledgeCategoryTypeText, Name: "Alpha docs"},
		{Code: "beta", Type: model.KnowledgeCategoryTypeText, Name: "Beta docs"},
	} {
		if err := db.Create(category).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, settings := range []*model.ChatRoomSettings{
		{ChatRoomID: "room-a@chatroom", KnowledgeCategories: datatypes.JSON(`["alpha"]`)},
		{ChatRoomID: "room-b@chatroom", KnowledgeCategories: datatypes.JSON(`["beta"]`)},
	} {
		if err := db.Exec(`INSERT INTO chat_room_settings (chat_room_id, knowledge_categories) VALUES (?, ?)`, settings.ChatRoomID, settings.KnowledgeCategories).Error; err != nil {
			t.Fatal(err)
		}
	}
	oldDB := vars.DB
	vars.DB = db
	t.Cleanup(func() { vars.DB = oldDB })

	tool := &SearchKnowledgeTool{KnowledgeService: &promptKnowledgeService{}}
	const iterations = 25
	start := make(chan struct{})
	errs := make(chan error, iterations*2)
	var wg sync.WaitGroup
	for _, item := range []struct {
		room    string
		want    string
		notWant string
	}{
		{room: "room-a@chatroom", want: "alpha", notWant: "beta"},
		{room: "room-b@chatroom", want: "beta", notWant: "alpha"},
	} {
		item := item
		for i := 0; i < iterations; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				robotCtx := &robotctx.RobotContext{FromWxID: item.room}
				prompt, err := tool.BuildSystemPrompt(context.Background(), robotCtx)
				if err != nil {
					errs <- err
					return
				}
				if !strings.Contains(prompt, item.want) || strings.Contains(prompt, item.notWant) {
					errs <- fmt.Errorf("room %s received wrong prompt %q", item.room, prompt)
					return
				}
				if len(robotCtx.KnowledgeBaseCodes) != 1 || robotCtx.KnowledgeBaseCodes[0] != item.want {
					errs <- fmt.Errorf("room %s received codes %v", item.room, robotCtx.KnowledgeBaseCodes)
					return
				}
				errs <- nil
			}()
		}
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}
