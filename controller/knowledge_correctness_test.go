package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"wechat-robot-client/interface/ai"
	"wechat-robot-client/vars"

	"github.com/gin-gonic/gin"
)

type blockingKnowledgeService struct {
	ai.KnowledgeService
	started chan struct{}
	finish  chan struct{}
	done    chan error
}

func newBlockingKnowledgeService() *blockingKnowledgeService {
	return &blockingKnowledgeService{started: make(chan struct{}), finish: make(chan struct{}), done: make(chan error, 1)}
}
func (s *blockingKnowledgeService) ReindexAll(ctx context.Context) error {
	close(s.started)
	<-s.finish
	err := ctx.Err()
	s.done <- err
	return err
}

type blockingImageKnowledgeService struct {
	ai.ImageKnowledgeService
	started chan struct{}
	finish  chan struct{}
	done    chan error
}

func newBlockingImageKnowledgeService() *blockingImageKnowledgeService {
	return &blockingImageKnowledgeService{started: make(chan struct{}), finish: make(chan struct{}), done: make(chan error, 1)}
}
func (s *blockingImageKnowledgeService) ReindexAll(ctx context.Context) error {
	close(s.started)
	<-s.finish
	err := ctx.Err()
	s.done <- err
	return err
}

func newKnowledgeTestContext(method, target, body string) (*gin.Context, *httptest.ResponseRecorder, context.CancelFunc) {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	requestCtx, cancel := context.WithCancel(req.Context())
	req = req.WithContext(requestCtx)
	writer := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(writer)
	ctx.Request = req
	return ctx, writer, cancel
}

func waitReindexResult(t *testing.T, started <-chan struct{}, finish chan<- struct{}, done <-chan error) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("reindex task did not start")
	}
	close(finish)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("background context was canceled: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reindex task did not finish")
	}
}

func TestReindexHandlersOutliveRequestContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Run("text", func(t *testing.T) {
		service := newBlockingKnowledgeService()
		old := vars.KnowledgeService
		vars.KnowledgeService = service
		t.Cleanup(func() { vars.KnowledgeService = old })
		ctx, _, cancel := newKnowledgeTestContext(http.MethodPost, "/reindex", "")
		NewKnowledgeController().ReindexAll(ctx)
		cancel()
		waitReindexResult(t, service.started, service.finish, service.done)
	})
	t.Run("image", func(t *testing.T) {
		service := newBlockingImageKnowledgeService()
		old := vars.ImageKnowledgeService
		vars.ImageKnowledgeService = service
		t.Cleanup(func() { vars.ImageKnowledgeService = old })
		ctx, _, cancel := newKnowledgeTestContext(http.MethodPost, "/reindex-images", "")
		NewKnowledgeController().ReindexAllImages(ctx)
		cancel()
		waitReindexResult(t, service.started, service.finish, service.done)
	})
}

type reindexKnowledgeStub struct {
	ai.KnowledgeService
	calls atomic.Int32
	err   error
}

func (s *reindexKnowledgeStub) ReindexAll(context.Context) error {
	s.calls.Add(1)
	return s.err
}

type reindexMemoryStub struct {
	ai.MemoryService
	calls atomic.Int32
	err   error
}

func (s *reindexMemoryStub) ReindexAll(context.Context) error {
	s.calls.Add(1)
	return s.err
}

func TestReindexKnowledgeAndMemory(t *testing.T) {
	knowledge := &reindexKnowledgeStub{}
	memory := &reindexMemoryStub{}
	if err := reindexKnowledgeAndMemory(context.Background(), knowledge, memory); err != nil {
		t.Fatal(err)
	}
	if knowledge.calls.Load() != 1 || memory.calls.Load() != 1 {
		t.Fatalf("knowledge calls=%d memory calls=%d", knowledge.calls.Load(), memory.calls.Load())
	}
	knowledge.err = errors.New("forced knowledge failure")
	if err := reindexKnowledgeAndMemory(context.Background(), knowledge, memory); err == nil {
		t.Fatal("knowledge reindex error was swallowed")
	}
	if memory.calls.Load() != 1 {
		t.Fatal("memory reindex ran after knowledge failure")
	}
	knowledge.err = nil
	memory.err = errors.New("forced memory failure")
	if err := reindexKnowledgeAndMemory(context.Background(), knowledge, memory); err == nil {
		t.Fatal("memory reindex error was swallowed")
	}
}

type deleteKnowledgeStub struct {
	ai.KnowledgeService
	deletedID    int64
	deletedTitle string
}

func (s *deleteKnowledgeStub) DeleteDocumentByID(_ context.Context, id int64) error {
	s.deletedID = id
	return nil
}
func (s *deleteKnowledgeStub) DeleteDocument(_ context.Context, title string) error {
	s.deletedTitle = title
	return nil
}

func TestDeleteDocumentAcceptsIDOrTitle(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantID    int64
		wantTitle string
	}{
		{name: "ID only", body: `{"id":12}`, wantID: 12},
		{name: "title only", body: `{"title":"document"}`, wantTitle: "document"},
		{name: "ID takes precedence", body: `{"id":13,"title":"document"}`, wantID: 13},
		{name: "neither", body: `{}`},
		{name: "negative ID", body: `{"id":-1}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &deleteKnowledgeStub{}
			old := vars.KnowledgeService
			vars.KnowledgeService = service
			t.Cleanup(func() { vars.KnowledgeService = old })
			ctx, _, cancel := newKnowledgeTestContext(http.MethodPost, "/delete", tt.body)
			defer cancel()
			NewKnowledgeController().DeleteDocument(ctx)
			if service.deletedID != tt.wantID || service.deletedTitle != tt.wantTitle {
				t.Fatalf("deleted ID=%d title=%q, want ID=%d title=%q", service.deletedID, service.deletedTitle, tt.wantID, tt.wantTitle)
			}
		})
	}
}
