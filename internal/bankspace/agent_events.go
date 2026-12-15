package bankspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	AgentRequestRunning   = "running"
	AgentRequestCompleted = "completed"
	AgentRequestFailed    = "failed"
	AgentRequestCanceled  = "canceled"

	AgentDeliveryProgress    = "progress"
	AgentDeliveryGovernance  = "governance"
	AgentDeliverySegment     = "segment"
	AgentDeliveryFinal       = "final"
	AgentDeliveryInterrupted = "interrupted"
	AgentDeliveryError       = "error"

	SearchExcerptWindowLimit = 200
)

// ErrAgentTransactionRequired is returned by sequencing helpers that must
// participate in the caller's open database transaction.
var ErrAgentTransactionRequired = errors.New("agent state operation requires an active transaction")

type agentRequestRow struct {
	TenantID  uint64    `gorm:"column:tenant_id"`
	UserID    string    `gorm:"column:user_id"`
	RequestID string    `gorm:"column:request_id"`
	State     string    `gorm:"column:state"`
	Result    string    `gorm:"column:result"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (agentRequestRow) TableName() string { return "bank_agent_requests" }

// AgentRequest is the durable idempotency and lifecycle state of one homepage
// question. Result holds the already-approved JSON response, when complete.
type AgentRequest struct {
	RequestID string          `json:"request_id"`
	State     string          `json:"state"`
	Result    json.RawMessage `json:"result,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

func (row agentRequestRow) public() AgentRequest {
	request := AgentRequest{
		RequestID: row.RequestID,
		State:     row.State,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	}
	if row.Result != "" {
		request.Result = json.RawMessage(row.Result)
	}
	return request
}

type agentToolAttemptRow struct {
	TenantID   uint64    `gorm:"column:tenant_id"`
	UserID     string    `gorm:"column:user_id"`
	RequestID  string    `gorm:"column:request_id"`
	Seq        int       `gorm:"column:seq"`
	Tool       string    `gorm:"column:tool"`
	KBID       string    `gorm:"column:kb_id"`
	DocumentID string    `gorm:"column:document_id"`
	Mode       string    `gorm:"column:mode"`
	Status     string    `gorm:"column:status"`
	Detail     string    `gorm:"column:detail"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

func (agentToolAttemptRow) TableName() string { return "bank_agent_tool_attempts" }

// AgentToolAttempt records one executed or rejected homepage tool call.
// Detail is sanitized JSON metadata. KBID and DocumentID must be real resource
// identifiers, never redeemable tool handles.
type AgentToolAttempt struct {
	RequestID  string          `json:"request_id"`
	Seq        int             `json:"seq"`
	Tool       string          `json:"tool"`
	KBID       string          `json:"kb_id,omitempty"`
	DocumentID string          `json:"document_id,omitempty"`
	Mode       string          `json:"mode,omitempty"`
	Status     string          `json:"status"`
	Detail     json.RawMessage `json:"detail,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

func (row agentToolAttemptRow) public() AgentToolAttempt {
	attempt := AgentToolAttempt{
		RequestID:  row.RequestID,
		Seq:        row.Seq,
		Tool:       row.Tool,
		KBID:       row.KBID,
		DocumentID: row.DocumentID,
		Mode:       row.Mode,
		Status:     row.Status,
		CreatedAt:  row.CreatedAt,
	}
	if row.Detail != "" {
		attempt.Detail = json.RawMessage(row.Detail)
	}
	return attempt
}

type agentDeliveryRow struct {
	TenantID  uint64    `gorm:"column:tenant_id"`
	UserID    string    `gorm:"column:user_id"`
	RequestID string    `gorm:"column:request_id"`
	Seq       int       `gorm:"column:seq"`
	Kind      string    `gorm:"column:kind"`
	Content   string    `gorm:"column:content"`
	Payload   string    `gorm:"column:payload"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func (agentDeliveryRow) TableName() string { return "bank_agent_deliveries" }

// AgentDelivery is one ordered, approved event emitted for a homepage
// request. Seq matches the wire order and starts at one.
type AgentDelivery struct {
	RequestID string          `json:"request_id"`
	Seq       int             `json:"seq"`
	Kind      string          `json:"kind"`
	Content   string          `json:"content,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

func (row agentDeliveryRow) public() AgentDelivery {
	delivery := AgentDelivery{
		RequestID: row.RequestID,
		Seq:       row.Seq,
		Kind:      row.Kind,
		Content:   row.Content,
		CreatedAt: row.CreatedAt,
	}
	if row.Payload != "" {
		delivery.Payload = json.RawMessage(row.Payload)
	}
	return delivery
}

type searchExcerptWindowRow struct {
	TenantID         uint64 `gorm:"column:tenant_id"`
	UserID           string `gorm:"column:user_id"`
	KBID             string `gorm:"column:kb_id"`
	DocumentID       string `gorm:"column:document_id"`
	ChunkID          string `gorm:"column:chunk_id"`
	DocumentRevision int    `gorm:"column:document_revision"`
	StartOffset      int    `gorm:"column:start_offset"`
	EndOffset        int    `gorm:"column:end_offset"`
	SHA256           string `gorm:"column:sha256"`
}

func (searchExcerptWindowRow) TableName() string { return "bank_search_excerpt_windows" }

// SearchExcerptWindow is the single original-text window authorized for one
// employee, document and revision. It is fixed to ChunkID. Start and End are
// Unicode code-point offsets within that chunk, with End exclusive. Callers
// add the chunk's global StartAt when citing. SHA256 hashes the original UTF-8
// window before redaction.
type SearchExcerptWindow struct {
	KBID             string `json:"kb_id"`
	DocumentID       string `json:"document_id"`
	ChunkID          string `json:"chunk_id"`
	DocumentRevision int    `json:"document_revision"`
	Start            int    `json:"start"`
	End              int    `json:"end"`
	SHA256           string `json:"sha256"`
}

func (row searchExcerptWindowRow) public() SearchExcerptWindow {
	return SearchExcerptWindow{
		KBID:             row.KBID,
		DocumentID:       row.DocumentID,
		ChunkID:          row.ChunkID,
		DocumentRevision: row.DocumentRevision,
		Start:            row.StartOffset,
		End:              row.EndOffset,
		SHA256:           row.SHA256,
	}
}

func (window SearchExcerptWindow) tableRow(actor Actor) searchExcerptWindowRow {
	return searchExcerptWindowRow{
		TenantID:         actor.TenantID,
		UserID:           actor.UserID,
		KBID:             window.KBID,
		DocumentID:       window.DocumentID,
		ChunkID:          window.ChunkID,
		DocumentRevision: window.DocumentRevision,
		StartOffset:      window.Start,
		EndOffset:        window.End,
		SHA256:           window.SHA256,
	}
}

func boundedAgentText(value string, limit int) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) &&
		utf8.RuneCountInString(value) <= limit && strings.IndexFunc(value, unicode.IsControl) == -1
}

func validAgentActor(actor Actor) bool {
	return actor.TenantID != 0 && boundedAgentText(actor.UserID, 64)
}

func validAgentToken(value string, limit int) bool {
	if value == "" || len(value) > limit || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for index := 1; index < len(value); index++ {
		char := value[index]
		if char >= 'a' && char <= 'z' || char == '_' {
			continue
		}
		if char >= '0' && char <= '9' {
			continue
		}
		return false
	}
	return true
}

func validAgentMode(mode string) bool {
	switch mode {
	case "", "hybrid", "semantic", "keyword", "literal":
		return true
	}
	return false
}

func validAgentDeliveryKind(kind string) bool {
	switch kind {
	case AgentDeliveryProgress, AgentDeliveryGovernance, AgentDeliverySegment,
		AgentDeliveryFinal, AgentDeliveryInterrupted, AgentDeliveryError:
		return true
	}
	return false
}

func requireAgentTransaction(tx *gorm.DB) error {
	if tx == nil || tx.Statement == nil {
		return ErrAgentTransactionRequired
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return ErrAgentTransactionRequired
	}
	return nil
}

func validJSONMetadata(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", true
	}
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return "", false
	}
	return string(raw), true
}

// ClaimAgentRequest atomically creates a running request or returns the
// existing row. claimed is true only for the caller whose insert won. A
// duplicate caller must re-check live authorization before replaying Result
// and must not execute the same round again.
func ClaimAgentRequest(tx *gorm.DB, actor Actor, requestID string) (AgentRequest, bool, error) {
	if tx == nil || tx.Statement == nil {
		return AgentRequest{}, false, ErrUnavailable
	}
	if !validAgentActor(actor) || !boundedAgentText(requestID, 64) {
		return AgentRequest{}, false, invalid("无效的请求编号")
	}
	now := time.Now().UTC()
	row := agentRequestRow{
		TenantID:  actor.TenantID,
		UserID:    actor.UserID,
		RequestID: requestID,
		State:     AgentRequestRunning,
		CreatedAt: now,
		UpdatedAt: now,
	}
	insert := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if insert.Error != nil {
		return AgentRequest{}, false, insert.Error
	}
	if insert.RowsAffected == 1 {
		return row.public(), true, nil
	}
	var existing agentRequestRow
	err := tx.Where("tenant_id = ? AND user_id = ? AND request_id = ?", actor.TenantID, actor.UserID, requestID).
		Take(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AgentRequest{}, false, ErrConflict
	}
	if err != nil {
		return AgentRequest{}, false, err
	}
	return existing.public(), false, nil
}

// FinishAgentRequest closes a running request. Repeating the same terminal
// state and result is idempotent; attempting a different transition conflicts.
func FinishAgentRequest(tx *gorm.DB, actor Actor, requestID, state string, result []byte) error {
	if tx == nil || tx.Statement == nil {
		return ErrUnavailable
	}
	if !validAgentActor(actor) || !boundedAgentText(requestID, 64) {
		return invalid("无效的请求编号")
	}
	switch state {
	case AgentRequestCompleted, AgentRequestFailed, AgentRequestCanceled:
	default:
		return invalid("无效的请求状态")
	}
	if len(result) > 0 && !json.Valid(result) {
		return invalid("请求结果必须为有效 JSON")
	}
	if state == AgentRequestCompleted && len(result) == 0 {
		return invalid("已完成的请求必须包含结果")
	}
	resultText := string(result)
	update := tx.Table("bank_agent_requests").
		Where("tenant_id = ? AND user_id = ? AND request_id = ? AND state = ?",
			actor.TenantID, actor.UserID, requestID, AgentRequestRunning).
		Updates(map[string]any{
			"state":      state,
			"result":     resultText,
			"updated_at": time.Now().UTC(),
		})
	if update.Error != nil {
		return update.Error
	}
	if update.RowsAffected == 1 {
		return nil
	}
	var existing agentRequestRow
	err := tx.Table("bank_agent_requests").
		Where("tenant_id = ? AND user_id = ? AND request_id = ?", actor.TenantID, actor.UserID, requestID).
		Take(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if existing.State == state && existing.Result == resultText {
		return nil
	}
	return fmt.Errorf("%w：请求状态已变化", ErrConflict)
}

// AgentRequestStatus reads one actor-scoped request.
func AgentRequestStatus(tx *gorm.DB, actor Actor, requestID string) (AgentRequest, error) {
	if tx == nil || tx.Statement == nil {
		return AgentRequest{}, ErrUnavailable
	}
	if !validAgentActor(actor) || !boundedAgentText(requestID, 64) {
		return AgentRequest{}, invalid("无效的请求编号")
	}
	var row agentRequestRow
	err := tx.Where("tenant_id = ? AND user_id = ? AND request_id = ?", actor.TenantID, actor.UserID, requestID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AgentRequest{}, ErrNotFound
	}
	if err != nil {
		return AgentRequest{}, err
	}
	return row.public(), nil
}

// RecordAgentToolAttempt appends one ordered tool attempt inside tx. The
// request row update serializes sequence assignment and guarantees the request
// is still running in the same transaction as the attempt audit.
func RecordAgentToolAttempt(tx *gorm.DB, actor Actor, attempt AgentToolAttempt) (AgentToolAttempt, error) {
	if err := requireAgentTransaction(tx); err != nil {
		return AgentToolAttempt{}, err
	}
	if !validAgentActor(actor) || !boundedAgentText(attempt.RequestID, 64) {
		return AgentToolAttempt{}, invalid("无效的请求编号")
	}
	if !validAgentToken(attempt.Tool, 48) || !validAgentToken(attempt.Status, 32) || !validAgentMode(attempt.Mode) {
		return AgentToolAttempt{}, invalid("无效的工具尝试记录")
	}
	if attempt.KBID != "" && !boundedAgentText(attempt.KBID, 128) {
		return AgentToolAttempt{}, invalid("无效的知识库标识")
	}
	if attempt.DocumentID != "" && !boundedAgentText(attempt.DocumentID, 128) {
		return AgentToolAttempt{}, invalid("无效的文档标识")
	}
	detail, ok := validJSONMetadata(attempt.Detail)
	if !ok {
		return AgentToolAttempt{}, invalid("工具尝试详情必须为有效 JSON")
	}
	now := time.Now().UTC()
	lock := tx.Table("bank_agent_requests").
		Where("tenant_id = ? AND user_id = ? AND request_id = ? AND state = ?",
			actor.TenantID, actor.UserID, attempt.RequestID, AgentRequestRunning).
		Update("updated_at", now)
	if lock.Error != nil {
		return AgentToolAttempt{}, lock.Error
	}
	if lock.RowsAffected != 1 {
		var count int64
		if err := tx.Table("bank_agent_requests").
			Where("tenant_id = ? AND user_id = ? AND request_id = ?", actor.TenantID, actor.UserID, attempt.RequestID).
			Count(&count).Error; err != nil {
			return AgentToolAttempt{}, err
		}
		if count == 0 {
			return AgentToolAttempt{}, ErrNotFound
		}
		return AgentToolAttempt{}, fmt.Errorf("%w：请求已结束", ErrConflict)
	}
	var next int
	err := tx.Raw(`SELECT COALESCE(MAX(seq), 0) + 1 FROM bank_agent_tool_attempts
		WHERE tenant_id = ? AND user_id = ? AND request_id = ?`,
		actor.TenantID, actor.UserID, attempt.RequestID).Scan(&next).Error
	if err != nil {
		return AgentToolAttempt{}, err
	}
	row := agentToolAttemptRow{
		TenantID:   actor.TenantID,
		UserID:     actor.UserID,
		RequestID:  attempt.RequestID,
		Seq:        next,
		Tool:       attempt.Tool,
		KBID:       attempt.KBID,
		DocumentID: attempt.DocumentID,
		Mode:       attempt.Mode,
		Status:     attempt.Status,
		Detail:     detail,
		CreatedAt:  now,
	}
	if err := tx.Create(&row).Error; err != nil {
		return AgentToolAttempt{}, err
	}
	return row.public(), nil
}

// AgentToolAttempts returns one request's attempts in sequence order.
func AgentToolAttempts(tx *gorm.DB, actor Actor, requestID string) ([]AgentToolAttempt, error) {
	if tx == nil || tx.Statement == nil {
		return nil, ErrUnavailable
	}
	if !validAgentActor(actor) || !boundedAgentText(requestID, 64) {
		return nil, invalid("无效的请求编号")
	}
	var rows []agentToolAttemptRow
	if err := tx.Where("tenant_id = ? AND user_id = ? AND request_id = ?", actor.TenantID, actor.UserID, requestID).
		Order("seq ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]AgentToolAttempt, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.public())
	}
	return out, nil
}

// AppendAgentDelivery appends one approved stream event inside tx and assigns
// its wire sequence. Callers must commit the audit before writing the event to
// the client; any insert failure rolls back the transaction and delivery stops.
func AppendAgentDelivery(tx *gorm.DB, actor Actor, delivery AgentDelivery) (AgentDelivery, error) {
	if err := requireAgentTransaction(tx); err != nil {
		return AgentDelivery{}, err
	}
	if !validAgentActor(actor) || !boundedAgentText(delivery.RequestID, 64) {
		return AgentDelivery{}, invalid("无效的请求编号")
	}
	if !validAgentDeliveryKind(delivery.Kind) {
		return AgentDelivery{}, invalid("无效的交付事件类型")
	}
	if !utf8.ValidString(delivery.Content) {
		return AgentDelivery{}, invalid("交付内容必须为有效 UTF-8")
	}
	payload, ok := validJSONMetadata(delivery.Payload)
	if !ok {
		return AgentDelivery{}, invalid("交付详情必须为有效 JSON")
	}
	now := time.Now().UTC()
	lock := tx.Table("bank_agent_requests").
		Where("tenant_id = ? AND user_id = ? AND request_id = ? AND state = ?",
			actor.TenantID, actor.UserID, delivery.RequestID, AgentRequestRunning).
		Update("updated_at", now)
	if lock.Error != nil {
		return AgentDelivery{}, lock.Error
	}
	if lock.RowsAffected != 1 {
		var count int64
		if err := tx.Table("bank_agent_requests").
			Where("tenant_id = ? AND user_id = ? AND request_id = ?", actor.TenantID, actor.UserID, delivery.RequestID).
			Count(&count).Error; err != nil {
			return AgentDelivery{}, err
		}
		if count == 0 {
			return AgentDelivery{}, ErrNotFound
		}
		return AgentDelivery{}, fmt.Errorf("%w：请求已结束", ErrConflict)
	}
	var next int
	err := tx.Raw(`SELECT COALESCE(MAX(seq), 0) + 1 FROM bank_agent_deliveries
		WHERE tenant_id = ? AND user_id = ? AND request_id = ?`,
		actor.TenantID, actor.UserID, delivery.RequestID).Scan(&next).Error
	if err != nil {
		return AgentDelivery{}, err
	}
	row := agentDeliveryRow{
		TenantID:  actor.TenantID,
		UserID:    actor.UserID,
		RequestID: delivery.RequestID,
		Seq:       next,
		Kind:      delivery.Kind,
		Content:   delivery.Content,
		Payload:   payload,
		CreatedAt: now,
	}
	if err := tx.Create(&row).Error; err != nil {
		return AgentDelivery{}, err
	}
	return row.public(), nil
}

// AgentDeliveries returns one request's approved delivery events in order.
func AgentDeliveries(tx *gorm.DB, actor Actor, requestID string) ([]AgentDelivery, error) {
	if tx == nil || tx.Statement == nil {
		return nil, ErrUnavailable
	}
	if !validAgentActor(actor) || !boundedAgentText(requestID, 64) {
		return nil, invalid("无效的请求编号")
	}
	var rows []agentDeliveryRow
	if err := tx.Where("tenant_id = ? AND user_id = ? AND request_id = ?", actor.TenantID, actor.UserID, requestID).
		Order("seq ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]AgentDelivery, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.public())
	}
	return out, nil
}

func excerptWindowHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Text extracts the window from the original text of the window's locked
// chunk and verifies its original-text hash.
func (window SearchExcerptWindow) Text(originalChunk string) (string, bool) {
	if !utf8.ValidString(originalChunk) {
		return "", false
	}
	runes := []rune(originalChunk)
	if window.Start < 0 || window.End <= window.Start || window.End > len(runes) {
		return "", false
	}
	text := string(runes[window.Start:window.End])
	if excerptWindowHash(text) != window.SHA256 {
		return "", false
	}
	return text, true
}

// FixSearchExcerptWindow returns the single approved original-text window for
// actor, document and revision. On the first call it freezes the requested
// chunk and chunk-local range, capped to SearchExcerptWindowLimit code points.
// Later calls with that same chunk return the frozen window even when another
// range is requested, and verify its SHA-256 against originalChunk. A later
// call naming another chunk for the same document revision conflicts, so
// excerpts from multiple chunks can never be stitched together.
//
// B04 calls this inside its transaction with the authorized original single
// chunk before redaction. Callers add the chunk's global StartAt to window
// offsets when producing document-global citations.
func (s *Service) FixSearchExcerptWindow(
	tx *gorm.DB,
	actor Actor,
	kbID, documentID, chunkID string,
	documentRevision int,
	originalChunk string,
	requestedStart, requestedLimit int,
) (SearchExcerptWindow, string, error) {
	if err := requireAgentTransaction(tx); err != nil {
		return SearchExcerptWindow{}, "", err
	}
	if !validAgentActor(actor) || !boundedAgentText(kbID, 128) ||
		!boundedAgentText(documentID, 128) || !boundedAgentText(chunkID, 128) {
		return SearchExcerptWindow{}, "", invalid("无效的摘要窗口标识")
	}
	if documentRevision < 0 || requestedStart < 0 || requestedLimit <= 0 || !utf8.ValidString(originalChunk) {
		return SearchExcerptWindow{}, "", invalid("无效的摘要窗口范围")
	}
	runes := []rune(originalChunk)
	if requestedStart >= len(runes) {
		return SearchExcerptWindow{}, "", invalid("摘要窗口起点超出所在块原文")
	}
	limit := requestedLimit
	if limit > SearchExcerptWindowLimit {
		limit = SearchExcerptWindowLimit
	}
	end := requestedStart + limit
	if end > len(runes) {
		end = len(runes)
	}
	candidate := SearchExcerptWindow{
		KBID:             kbID,
		DocumentID:       documentID,
		ChunkID:          chunkID,
		DocumentRevision: documentRevision,
		Start:            requestedStart,
		End:              end,
		SHA256:           excerptWindowHash(string(runes[requestedStart:end])),
	}
	row := candidate.tableRow(actor)
	insert := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if insert.Error != nil {
		return SearchExcerptWindow{}, "", insert.Error
	}
	if insert.RowsAffected == 0 {
		var existing searchExcerptWindowRow
		err := tx.Where("tenant_id = ? AND user_id = ? AND kb_id = ? AND document_id = ? AND document_revision = ?",
			actor.TenantID, actor.UserID, kbID, documentID, documentRevision).Take(&existing).Error
		if err != nil {
			return SearchExcerptWindow{}, "", err
		}
		row = existing
	}
	window := row.public()
	if window.ChunkID != chunkID {
		return SearchExcerptWindow{}, "", fmt.Errorf("%w：该文档版本的摘要窗口已固定在另一块", ErrConflict)
	}
	text, ok := window.Text(originalChunk)
	if !ok {
		return SearchExcerptWindow{}, "", fmt.Errorf("%w：原文窗口内容已变化", ErrConflict)
	}
	return window, text, nil
}

// SearchExcerptWindowFor reads an existing fixed window without creating one.
func SearchExcerptWindowFor(
	tx *gorm.DB,
	actor Actor,
	kbID, documentID string,
	documentRevision int,
) (SearchExcerptWindow, bool, error) {
	if tx == nil || tx.Statement == nil {
		return SearchExcerptWindow{}, false, ErrUnavailable
	}
	if !validAgentActor(actor) || !boundedAgentText(kbID, 128) || !boundedAgentText(documentID, 128) || documentRevision < 0 {
		return SearchExcerptWindow{}, false, invalid("无效的摘要窗口标识")
	}
	var row searchExcerptWindowRow
	err := tx.Where("tenant_id = ? AND user_id = ? AND kb_id = ? AND document_id = ? AND document_revision = ?",
		actor.TenantID, actor.UserID, kbID, documentID, documentRevision).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return SearchExcerptWindow{}, false, nil
	}
	if err != nil {
		return SearchExcerptWindow{}, false, err
	}
	return row.public(), true, nil
}
