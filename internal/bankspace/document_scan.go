package bankspace

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/document"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// The durable queue is the set of tagged rows without a suggestion. One
// worker processes short batches round-robin, outside the policy transaction.
// Opening a pending page also resumes interrupted work after a restart.
type documentScans struct {
	sync.Mutex
	queue   []kbRow
	running bool
}

func (s *Service) enqueueScan(kb kbRow) {
	q := &s.scans
	q.Lock()
	defer q.Unlock()
	for _, entry := range q.queue {
		if entry.ID == kb.ID {
			return
		}
	}
	q.queue = append(q.queue, kb)
	if !q.running {
		q.running = true
		go s.scanDocuments()
	}
}

func (s *Service) scanDocuments() {
	q := &s.scans
	for {
		q.Lock()
		if len(q.queue) == 0 {
			q.running = false
			q.Unlock()
			return
		}
		kb := q.queue[0]
		q.queue = q.queue[1:]
		q.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		more, err := scanBatch(s.db.WithContext(ctx), kb)
		if err != nil {
			logger.Warnf(ctx, "Document scan interrupted in library %s: %v", kb.ID, err)
		}
		cancel()
		if more && err == nil {
			s.enqueueScan(kb)
		}
	}
}

func unscanned(db *gorm.DB, kb kbRow) *gorm.DB {
	return controlRows(db, kb).Where("document_state IN ? AND parse_status=? AND COALESCE(document_suggestion,'')=''", []string{types.DocPending, types.DocSuggested}, types.ParseStatusCompleted)
}

func scanBatch(db *gorm.DB, kb kbRow) (bool, error) {
	const batch = 8
	var files []controlledFile
	err := unscanned(db, kb).Select("id,title,document_revision").Order("created_at DESC,id").Limit(batch).Find(&files).Error
	if err != nil {
		return false, err
	}
	for _, file := range files {
		_, suggestion, err := inspectText(db, kb, file)
		if err != nil {
			return false, err
		}
		data, _ := json.Marshal(suggestion)
		err = unscanned(db, kb).Where("id=? AND document_revision=?", file.ID, file.DocumentRevision).
			Update("document_suggestion", string(data)).Error
		if err != nil {
			return false, err
		}
	}
	return len(files) == batch, nil
}

func (f controlledFile) cachedSuggestion() *document.Suggestion {
	var out document.Suggestion
	if f.DocumentSuggestion == "" || json.Unmarshal([]byte(f.DocumentSuggestion), &out) != nil {
		return nil
	}
	return &out
}

func inspectText(db *gorm.DB, kb kbRow, file controlledFile) (string, document.Suggestion, error) {
	text, large, err := fileText(db, kb, file.ID)
	if err != nil {
		return "", document.Suggestion{}, err
	}
	if large {
		return "", document.Suggestion{TooLarge: true}, nil
	}
	if cached := file.cachedSuggestion(); cached != nil {
		return text, *cached, nil
	}
	return text, document.Extract(file.Title, text), nil
}
