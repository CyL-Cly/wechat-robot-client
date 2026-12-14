package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"wechat-robot-client/interface/ai"
	"wechat-robot-client/model"
	"wechat-robot-client/pkg/appx"
	"wechat-robot-client/repository"
	"wechat-robot-client/vars"

	"gorm.io/gorm"
)

const (
	// 知识库文档分块大小（字符数）
	chunkSize    = 1000
	chunkOverlap = 50
)

type knowledgeVectorStore interface {
	IndexKnowledge(ctx context.Context, robotCode string, docID int64, category, title, content string) (string, error)
	SearchKnowledge(ctx context.Context, robotCode string, query, category string, topK int) ([]ai.VectorSearchResult, error)
	SearchKnowledgeByCategories(ctx context.Context, robotCode string, query string, categories []string, topK int) ([]ai.VectorSearchResult, error)
	DeleteVectors(ctx context.Context, collection string, ids []string) error
}

// KnowledgeService 知识库管理服务
type KnowledgeService struct {
	db           *gorm.DB
	docRepo      *repository.KnowledgeDocument
	categoryRepo *repository.KnowledgeCategory
	vectorStore  knowledgeVectorStore
}

// NewKnowledgeService 创建知识库服务
func NewKnowledgeService(db *gorm.DB, vectorStore *VectorStoreService) *KnowledgeService {
	ctx := context.Background()
	return &KnowledgeService{
		db:           db,
		docRepo:      repository.NewKnowledgeDocumentRepo(ctx, db),
		categoryRepo: repository.NewKnowledgeCategoryRepo(ctx, db),
		vectorStore:  vectorStore,
	}
}

// validateCategory 校验分类是否存在
func (s *KnowledgeService) validateCategory(category string) error {
	if category == "" {
		return fmt.Errorf("分类不能为空")
	}
	cat, err := s.categoryRepo.GetByCodeAndType(category, model.KnowledgeCategoryTypeText)
	if err != nil {
		return fmt.Errorf("查询分类失败: %w", err)
	}
	if cat == nil {
		return fmt.Errorf("文本分类 %q 不存在，请先创建 type=text 的分类", category)
	}
	return nil
}

// AddDocument 添加知识库文档（自动分块并向量化）
func (s *KnowledgeService) AddDocument(ctx context.Context, title, content, source, category string) error {
	if err := s.validateCategory(category); err != nil {
		return err
	}

	exists, err := s.docRepo.ExistsByTitle(title)
	if err != nil {
		return fmt.Errorf("检查标题重复失败: %w", err)
	}
	if exists {
		return fmt.Errorf("标题 %q 已存在，请使用其他标题或更新已有文档", title)
	}

	// 对长文本进行分块
	chunks := splitTextIntoChunks(content, chunkSize, chunkOverlap)
	if len(chunks) == 0 {
		return fmt.Errorf("content is empty")
	}

	docs := make([]*model.KnowledgeDocument, 0, len(chunks))
	for i, chunk := range chunks {
		docs = append(docs, &model.KnowledgeDocument{
			Title:      title,
			Content:    chunk,
			Source:     source,
			Category:   category,
			ChunkIndex: i,
			ChunkTotal: len(chunks),
			Enabled:    true,
		})
	}

	if err := s.docRepo.BatchCreate(docs); err != nil {
		return fmt.Errorf("save documents: %w", err)
	}
	if s.vectorStore == nil {
		return nil
	}

	// 异步向量化
	go func() {
		bgCtx := context.Background()
		for _, doc := range docs {
			vectorID, err := s.vectorStore.IndexKnowledge(bgCtx, vars.RobotRuntime.RobotCode, doc.ID, doc.Category, doc.Title, doc.Content)
			if err != nil {
				log.Printf("[Knowledge] 向量化文档失败 %d: %v", doc.ID, err)
				continue
			}
			doc.VectorID = vectorID
			s.docRepo.Update(doc)
		}
	}()

	return nil
}

// UpdateDocument 更新知识库文档。新分块写入失败时保留旧分块和旧向量。
func (s *KnowledgeService) UpdateDocument(ctx context.Context, id int64, title, content, source string) error {
	chunks := splitTextIntoChunks(content, chunkSize, chunkOverlap)
	if len(chunks) == 0 {
		return fmt.Errorf("content is empty")
	}

	doc, err := s.docRepo.GetByID(id)
	if err != nil || doc == nil {
		return fmt.Errorf("文档不存在")
	}
	oldTitle := doc.Title
	if title != oldTitle {
		exists, err := s.docRepo.ExistsByTitle(title)
		if err != nil {
			return fmt.Errorf("检查标题重复失败: %w", err)
		}
		if exists {
			return fmt.Errorf("标题 %q 已存在，请使用其他标题", title)
		}
	}

	vectorIDs, err := s.docRepo.GetAllVectorIDs(oldTitle)
	if err != nil {
		return fmt.Errorf("get old vector ids: %w", err)
	}
	docs := make([]*model.KnowledgeDocument, 0, len(chunks))
	for i, chunk := range chunks {
		docs = append(docs, &model.KnowledgeDocument{
			Title:      title,
			Content:    chunk,
			Source:     source,
			Category:   doc.Category,
			ChunkIndex: i,
			ChunkTotal: len(chunks),
			Enabled:    doc.Enabled,
		})
	}
	if err := s.docRepo.ReplaceByTitle(oldTitle, docs); err != nil {
		return fmt.Errorf("save documents: %w", err)
	}

	// 数据库替换成功后才删除旧向量，失败路径仍可使用旧文档检索。
	if len(vectorIDs) > 0 && s.vectorStore != nil {
		if err := s.vectorStore.DeleteVectors(ctx, "knowledge", vectorIDs); err != nil {
			log.Printf("[Knowledge] 删除旧向量失败: %v", err)
		}
	}
	if s.vectorStore == nil {
		return nil
	}

	// 异步向量化
	go func() {
		bgCtx := context.Background()
		for _, d := range docs {
			vectorID, err := s.vectorStore.IndexKnowledge(bgCtx, vars.RobotRuntime.RobotCode, d.ID, d.Category, d.Title, d.Content)
			if err != nil {
				log.Printf("[Knowledge] 向量化文档失败 %d: %v", d.ID, err)
				continue
			}
			d.VectorID = vectorID
			if err := s.docRepo.Update(d); err != nil {
				log.Printf("[Knowledge] 保存文档向量 ID 失败 %d: %v", d.ID, err)
			}
		}
	}()

	return nil
}

// DeleteDocument 删除知识库文档（按 title 删除所有 chunks）
func (s *KnowledgeService) DeleteDocument(ctx context.Context, title string) error {
	// 获取所有向量 ID
	vectorIDs, err := s.docRepo.GetAllVectorIDs(title)
	if err != nil {
		return fmt.Errorf("get vector ids: %w", err)
	}

	// 从向量库删除
	if len(vectorIDs) > 0 && s.vectorStore != nil {
		if err := s.vectorStore.DeleteVectors(ctx, "knowledge", vectorIDs); err != nil {
			log.Printf("[Knowledge] 删除向量失败: %v", err)
		}
	}

	// 从数据库删除
	return s.docRepo.DeleteByTitle(title)
}

// DeleteDocumentByID 按 ID 删除单个文档
func (s *KnowledgeService) DeleteDocumentByID(ctx context.Context, id int64) error {
	doc, err := s.docRepo.GetByID(id)
	if err != nil || doc == nil {
		return fmt.Errorf("document not found")
	}
	if doc.VectorID != "" && s.vectorStore != nil {
		s.vectorStore.DeleteVectors(ctx, "knowledge", []string{doc.VectorID})
	}
	return s.docRepo.Delete(id)
}

// ListDocuments 分页获取知识库文档
func (s *KnowledgeService) ListDocuments(ctx context.Context, category string, pager appx.Pager) ([]*model.KnowledgeDocument, int64, error) {
	return s.docRepo.List(category, pager)
}

func (s *KnowledgeService) EnableDocument(ctx context.Context, id int64) error {
	doc, err := s.docRepo.GetByID(id)
	if err != nil {
		return err
	}
	if doc == nil {
		return fmt.Errorf("document not found")
	}
	return s.docRepo.SetEnabledByTitle(doc.Title, true)
}

func (s *KnowledgeService) DisableDocument(ctx context.Context, id int64) error {
	doc, err := s.docRepo.GetByID(id)
	if err != nil {
		return err
	}
	if doc == nil {
		return fmt.Errorf("document not found")
	}
	return s.docRepo.SetEnabledByTitle(doc.Title, false)
}

func (s *KnowledgeService) filterEnabledResults(results []ai.VectorSearchResult) ([]ai.VectorSearchResult, error) {
	if len(results) == 0 {
		return results, nil
	}
	ids := make([]int64, 0, len(results))
	for _, result := range results {
		id, err := strconv.ParseInt(result.Payload["doc_id"], 10, 64)
		if err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	enabledIDs, err := s.docRepo.GetEnabledDocumentIDs(ids)
	if err != nil {
		return nil, fmt.Errorf("检查知识库文档启用状态失败: %w", err)
	}
	filtered := make([]ai.VectorSearchResult, 0, len(results))
	for _, result := range results {
		id, err := strconv.ParseInt(result.Payload["doc_id"], 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		if _, enabled := enabledIDs[id]; enabled {
			filtered = append(filtered, result)
		}
	}
	return filtered, nil
}

// SearchKnowledge 搜索知识库（混合检索：向量 + 关键词）
func (s *KnowledgeService) SearchKnowledge(ctx context.Context, query, category string, limit int) ([]ai.VectorSearchResult, error) {
	if s.vectorStore == nil {
		return nil, fmt.Errorf("vector store not available")
	}
	results, err := s.vectorStore.SearchKnowledge(ctx, vars.RobotRuntime.RobotCode, query, category, limit)
	if err != nil {
		return nil, err
	}
	return s.filterEnabledResults(results)
}

func (s *KnowledgeService) SearchKnowledgeByCategories(ctx context.Context, query string, categories []string, limit int) ([]ai.VectorSearchResult, error) {
	if s.vectorStore == nil {
		return nil, fmt.Errorf("vector store not available")
	}
	results, err := s.vectorStore.SearchKnowledgeByCategories(ctx, vars.RobotRuntime.RobotCode, query, categories, limit)
	if err != nil {
		return nil, err
	}
	return s.filterEnabledResults(results)
}

// ReindexAll 重建所有知识库向量索引
func (s *KnowledgeService) ReindexAll(ctx context.Context) error {
	if s.vectorStore == nil {
		return fmt.Errorf("vector store not available")
	}
	page := 1
	pageSize := 100
	var reindexErrors []error
	for {
		docs, total, err := s.docRepo.List("", appx.Pager{
			PageIndex: page,
			PageSize:  pageSize,
			OffSet:    (page - 1) * pageSize,
		})
		if err != nil {
			return err
		}
		for _, doc := range docs {
			chunks, err := s.docRepo.GetByTitle(doc.Title)
			if err != nil {
				reindexErrors = append(reindexErrors, fmt.Errorf("读取文档 %q 分块失败: %w", doc.Title, err))
				continue
			}
			for _, chunk := range chunks {
				vectorID, err := s.vectorStore.IndexKnowledge(ctx, vars.RobotRuntime.RobotCode, chunk.ID, chunk.Category, chunk.Title, chunk.Content)
				if err != nil {
					reindexErrors = append(reindexErrors, fmt.Errorf("重建文档索引 %d 失败: %w", chunk.ID, err))
					continue
				}
				chunk.VectorID = vectorID
				if err := s.docRepo.Update(chunk); err != nil {
					reindexErrors = append(reindexErrors, fmt.Errorf("保存文档向量 ID %d 失败: %w", chunk.ID, err))
				}
			}
		}
		if int64(page*pageSize) >= total {
			break
		}
		page++
	}
	return errors.Join(reindexErrors...)
}

// splitTextIntoChunks 将文本按固定大小分块（带重叠）
func splitTextIntoChunks(text string, size, overlap int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	// First, try to split by two or more consecutive newlines (paragraphs)
	re := regexp.MustCompile(`(?:\r?\n[ \t]*){2,}\r?\n`)
	parts := re.Split(text, -1)

	var chunks []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}

		runes := []rune(p)
		if len(runes) <= size {
			chunks = append(chunks, p)
			continue
		}

		// If a paragraph is still too long, split it into fixed-size overlapping chunks
		start := 0
		for start < len(runes) {
			end := start + size
			end = min(end, len(runes))
			chunks = append(chunks, string(runes[start:end]))
			if end == len(runes) {
				break
			}
			start += size - overlap
			if start < 0 {
				start = 0
			}
		}
	}

	return chunks
}
