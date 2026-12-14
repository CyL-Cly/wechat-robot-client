package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"wechat-robot-client/interface/ai"
	"wechat-robot-client/model"
	"wechat-robot-client/pkg/robot"
	"wechat-robot-client/vars"

	"gorm.io/datatypes"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fakeKnowledgeVectors struct {
	results       []ai.VectorSearchResult
	deletedIDs    []string
	indexedDocIDs []int64
	indexErr      error
}

func (f *fakeKnowledgeVectors) IndexKnowledge(_ context.Context, _ string, docID int64, _, _, _ string) (string, error) {
	f.indexedDocIDs = append(f.indexedDocIDs, docID)
	if f.indexErr != nil {
		return "", f.indexErr
	}
	return fmt.Sprintf("vector-%d", docID), nil
}
func (f *fakeKnowledgeVectors) SearchKnowledge(_ context.Context, _ string, _, _ string, _ int) ([]ai.VectorSearchResult, error) {
	return append([]ai.VectorSearchResult(nil), f.results...), nil
}
func (f *fakeKnowledgeVectors) SearchKnowledgeByCategories(_ context.Context, _ string, _ string, _ []string, _ int) ([]ai.VectorSearchResult, error) {
	return append([]ai.VectorSearchResult(nil), f.results...), nil
}
func (f *fakeKnowledgeVectors) DeleteVectors(_ context.Context, _ string, ids []string) error {
	f.deletedIDs = append(f.deletedIDs, ids...)
	return nil
}

func openKnowledgeCorrectnessDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:knowledge-%d?mode=memory&cache=shared", time.Now().UnixNano())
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

func seedKnowledgeDocument(t *testing.T, db *gorm.DB, title string) []*model.KnowledgeDocument {
	t.Helper()
	docs := []*model.KnowledgeDocument{
		{Title: title, Content: "old-content-0", Category: "general", ChunkIndex: 0, ChunkTotal: 3, VectorID: "old-vector-0", Enabled: true},
		{Title: title, Content: "old-content-1", Category: "general", ChunkIndex: 1, ChunkTotal: 3, VectorID: "old-vector-1", Enabled: true},
		{Title: title, Content: "old-content-2", Category: "general", ChunkIndex: 2, ChunkTotal: 3, VectorID: "old-vector-2", Enabled: true},
	}
	for _, doc := range docs {
		if err := db.Create(doc).Error; err != nil {
			t.Fatal(err)
		}
	}
	return docs
}

func TestUpdateDocumentFailurePreservesOldChunks(t *testing.T) {
	t.Run("blank content", func(t *testing.T) {
		db := openKnowledgeCorrectnessDB(t, &model.KnowledgeDocument{})
		seedKnowledgeDocument(t, db, "old-title")
		vectors := &fakeKnowledgeVectors{}
		svc := NewKnowledgeService(db, nil)
		svc.vectorStore = vectors
		if err := svc.UpdateDocument(context.Background(), 1, "old-title", " \n\t ", "manual"); err == nil {
			t.Fatal("blank update succeeded")
		}
		var count int64
		if err := db.Model(&model.KnowledgeDocument{}).Where("title = ?", "old-title").Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 3 || len(vectors.deletedIDs) != 0 {
			t.Fatalf("old chunks=%d deleted vectors=%v", count, vectors.deletedIDs)
		}
	})

	t.Run("insert failure rolls back", func(t *testing.T) {
		db := openKnowledgeCorrectnessDB(t, &model.KnowledgeDocument{})
		seedKnowledgeDocument(t, db, "old-title")
		if err := db.Exec(`CREATE TRIGGER reject_new_knowledge BEFORE INSERT ON knowledge_documents WHEN NEW.title = 'new-title' BEGIN SELECT RAISE(FAIL, 'forced insert failure'); END`).Error; err != nil {
			t.Fatal(err)
		}
		vectors := &fakeKnowledgeVectors{}
		svc := NewKnowledgeService(db, nil)
		svc.vectorStore = vectors
		if err := svc.UpdateDocument(context.Background(), 1, "new-title", "new-content", "manual"); err == nil {
			t.Fatal("forced insert failure was not returned")
		}
		var oldDocs []*model.KnowledgeDocument
		if err := db.Where("title = ?", "old-title").Order("chunk_index ASC").Find(&oldDocs).Error; err != nil {
			t.Fatal(err)
		}
		if len(oldDocs) != 3 {
			t.Fatalf("old document count = %d, want 3", len(oldDocs))
		}
		for i, doc := range oldDocs {
			want := fmt.Sprintf("old-vector-%d", i)
			if doc.VectorID != want {
				t.Errorf("chunk %d vector ID = %q, want %q", i, doc.VectorID, want)
			}
		}
		var newCount int64
		if err := db.Model(&model.KnowledgeDocument{}).Where("title = ?", "new-title").Count(&newCount).Error; err != nil {
			t.Fatal(err)
		}
		if newCount != 0 || len(vectors.deletedIDs) != 0 {
			t.Fatalf("new chunks=%d deleted old vectors=%v", newCount, vectors.deletedIDs)
		}
	})
}

func TestDisableDocumentFiltersAllChunksAndRestores(t *testing.T) {
	db := openKnowledgeCorrectnessDB(t, &model.KnowledgeDocument{})
	docs := seedKnowledgeDocument(t, db, "old-title")
	other := &model.KnowledgeDocument{Title: "other-title", Content: "other-content", Category: "general", Enabled: true}
	if err := db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	vectors := &fakeKnowledgeVectors{}
	for _, doc := range append(docs, other) {
		vectors.results = append(vectors.results, ai.VectorSearchResult{Payload: map[string]string{"doc_id": fmt.Sprint(doc.ID), "content": doc.Content}})
	}
	svc := NewKnowledgeService(db, nil)
	svc.vectorStore = vectors
	oldRuntime := vars.RobotRuntime
	vars.RobotRuntime = &robot.Robot{RobotCode: "test-robot"}
	t.Cleanup(func() { vars.RobotRuntime = oldRuntime })

	if err := svc.DisableDocument(context.Background(), docs[0].ID); err != nil {
		t.Fatal(err)
	}
	var enabledCount int64
	if err := db.Model(&model.KnowledgeDocument{}).Where("title = ? AND enabled = ?", "old-title", true).Count(&enabledCount).Error; err != nil {
		t.Fatal(err)
	}
	if enabledCount != 0 {
		t.Fatalf("enabled chunks after disable = %d", enabledCount)
	}
	keywordResults, err := svc.docRepo.SearchByKeyword("old-content", 10)
	if err != nil || len(keywordResults) != 0 {
		t.Fatalf("keyword results after disable = %d, %v", len(keywordResults), err)
	}
	for name, search := range map[string]func() ([]ai.VectorSearchResult, error){
		"single category": func() ([]ai.VectorSearchResult, error) {
			return svc.SearchKnowledge(context.Background(), "query", "general", 10)
		},
		"multiple categories": func() ([]ai.VectorSearchResult, error) {
			return svc.SearchKnowledgeByCategories(context.Background(), "query", []string{"general"}, 10)
		},
	} {
		results, err := search()
		if err != nil || len(results) != 1 || results[0].Payload["doc_id"] != fmt.Sprint(other.ID) {
			t.Errorf("%s results after disable = %#v, %v", name, results, err)
		}
	}

	if err := svc.EnableDocument(context.Background(), docs[0].ID); err != nil {
		t.Fatal(err)
	}
	results, err := svc.SearchKnowledge(context.Background(), "query", "general", 10)
	if err != nil || len(results) != 4 {
		t.Fatalf("results after re-enable = %d, %v", len(results), err)
	}
	keywordResults, err = svc.docRepo.SearchByKeyword("old-content", 10)
	if err != nil || len(keywordResults) != 3 {
		t.Fatalf("keyword results after re-enable = %d, %v", len(keywordResults), err)
	}
}

type fakeMemoryVectors struct {
	indexedIDs      []int64
	inputVectorIDs  []string
	failForMemoryID int64
}

func (f *fakeMemoryVectors) IndexMemory(_ context.Context, _ string, memoryID int64, vectorID, _, _, _, _, _, _ string, _ int64) (string, error) {
	f.indexedIDs = append(f.indexedIDs, memoryID)
	f.inputVectorIDs = append(f.inputVectorIDs, vectorID)
	if memoryID == f.failForMemoryID {
		return "", errors.New("forced memory index failure")
	}
	if vectorID == "" {
		return fmt.Sprintf("memory-vector-%d", memoryID), nil
	}
	return vectorID, nil
}
func (f *fakeMemoryVectors) EmbedMemoryQuery(context.Context, string) ([]float32, error) {
	return nil, nil
}
func (f *fakeMemoryVectors) SearchMemoriesByVector(context.Context, string, []float32, string, string, int) ([]ai.VectorSearchResult, error) {
	return nil, nil
}

func TestMemoryReindexAllRebuildsEveryRecord(t *testing.T) {
	db := openKnowledgeCorrectnessDB(t, &model.Memory{})
	memories := []*model.Memory{
		{RobotCode: "robot", Scope: model.MemoryScopeFriend, Category: model.MemoryCategoryFact, Content: "first", Hash: "hash-1", VectorID: "existing-vector", Participants: datatypes.JSON(`[]`)},
		{RobotCode: "robot", Scope: model.MemoryScopeFriend, Category: model.MemoryCategoryFact, Content: "second", Hash: "hash-2", Participants: datatypes.JSON(`[]`)},
	}
	for _, memory := range memories {
		if err := db.Create(memory).Error; err != nil {
			t.Fatal(err)
		}
	}
	vectors := &fakeMemoryVectors{}
	svc := NewMemoryService(db, nil)
	svc.vectorStore = vectors
	if err := svc.ReindexAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(vectors.indexedIDs) != 2 || vectors.inputVectorIDs[0] != "existing-vector" || vectors.inputVectorIDs[1] != "" {
		t.Fatalf("indexed IDs=%v input vector IDs=%v", vectors.indexedIDs, vectors.inputVectorIDs)
	}
	var second model.Memory
	if err := db.First(&second, memories[1].ID).Error; err != nil {
		t.Fatal(err)
	}
	if second.VectorID != fmt.Sprintf("memory-vector-%d", memories[1].ID) {
		t.Fatalf("new vector ID was not persisted: %q", second.VectorID)
	}

	vectors.failForMemoryID = memories[1].ID
	if err := svc.ReindexAll(context.Background()); err == nil {
		t.Fatal("memory reindex failure was swallowed")
	}
}
