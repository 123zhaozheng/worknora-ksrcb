package bankspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	testSensitiveIdentity = "99000020000229001X"
	testSensitiveCard     = "4111111111111111"
)

func TestSensitiveNumbers(t *testing.T) {
	for _, test := range []struct {
		name, text      string
		identity, cards int
	}{
		{"identity", "证件 " + testSensitiveIdentity + "、990000200002290028、99000020000229001x", 3, 0},
		{"grouped identity", "990000 20000229 001x", 1, 0},
		{"both checksums", "990000200002290052", 1, 0},
		{"invalid date and checksums", "990000200102290084、990000200002290029、4111111111111112", 0, 0},
		{"formatted", "４１１１ １１１１ １１１１ １１１１，6222-0000-0000-0000-004", 0, 2},
		{"masked", "990000********001X，4111 **** **** 1111", 0, 0},
		{"longer digit runs", "12345" + testSensitiveCard + "、" + testSensitiveIdentity + "33", 0, 0},
		{"repeated digits", "0000000000000000、8888888888888888", 0, 0},
		{"separate lines", "41111111\n11111111", 0, 0},
		{"space between values", testSensitiveIdentity + " " + testSensitiveCard + " " + testSensitiveCard, 1, 2},
		{"unrelated digits", "20260401 " + testSensitiveIdentity + " 123 " + testSensitiveCard, 1, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, SensitiveResult{Status: "complete", Identity: test.identity, BankCard: test.cards}, countSensitive([]rune(test.text), false))
		})
	}
}

type sensitiveFixture struct {
	db  *gorm.DB
	kb  kbRow
	seq int
}

func newSensitiveFixture(t *testing.T) *sensitiveFixture {
	t.Helper()
	db := newFixture(t).db
	require.NoError(t, db.AutoMigrate(&types.Chunk{}))
	return &sensitiveFixture{db: db, kb: kbRow{ID: "base", TenantID: 1}}
}

func (fixture *sensitiveFixture) document(t *testing.T, id, kind, status, metadata string) {
	t.Helper()
	require.NoError(t, fixture.db.Exec(`INSERT INTO knowledges
		(id,tenant_id,knowledge_base_id,type,parse_status,metadata,custom_metadata)
		VALUES(?,?,?,?,?,?,'{}')`, id, fixture.kb.TenantID, fixture.kb.ID, kind, status, metadata).Error)
}

func (fixture *sensitiveFixture) chunk(t *testing.T, id string, index, start int, text string) {
	t.Helper()
	fixture.seq++
	end := start + utf8.RuneCountInString(text)
	if start < 0 {
		start, end = 0, 0
	}
	require.NoError(t, fixture.db.Exec(`INSERT INTO chunks
		(id,seq_id,tenant_id,knowledge_base_id,knowledge_id,chunk_type,chunk_index,start_at,end_at,content)
		VALUES(?,?,?,?,?,'text',?,?,?,?)`, fmt.Sprint(fixture.seq), fixture.seq, fixture.kb.TenantID, fixture.kb.ID, id, index, start, end, text).Error)
}

func TestSensitiveScopeAndStatus(t *testing.T) {
	fixture := newSensitiveFixture(t)
	db, kb := fixture.db, fixture.kb
	var ids []string
	for _, id := range []string{"file", "no-text", "pending", "processing", "failed", "cancelled", "deleting", "deleted", "foreign", "other"} {
		fixture.document(t, id, "file", "completed", "{}")
		ids = append(ids, id)
	}
	require.NoError(t, db.Exec("UPDATE knowledges SET parse_status=id WHERE id IN ('pending','processing','failed','cancelled','deleting')").Error)
	require.NoError(t, db.Exec("UPDATE knowledges SET deleted_at=CURRENT_TIMESTAMP WHERE id='deleted'").Error)
	require.NoError(t, db.Exec("UPDATE knowledges SET tenant_id=2 WHERE id='foreign'").Error)
	require.NoError(t, db.Exec("UPDATE knowledges SET knowledge_base_id='elsewhere' WHERE id='other'").Error)
	fixture.document(t, "faq", "faq", "completed", "{}")
	fixture.document(t, "unrequested", "file", "completed", "{}")
	for _, id := range []string{"file", "pending", "failed", "unrequested", "foreign", "other", "deleted", "deleting", "faq"} {
		fixture.chunk(t, id, 0, 0, testSensitiveIdentity)
	}
	for index, change := range []string{"tenant_id=2", "knowledge_base_id='elsewhere'", "deleted_at=CURRENT_TIMESTAMP", "chunk_type='summary'", "chunk_type='parent_text'"} {
		fixture.chunk(t, "file", index+1, 100*(index+1), testSensitiveCard)
		require.NoError(t, db.Exec("UPDATE chunks SET "+change+" WHERE seq_id=?", fixture.seq).Error)
	}
	require.Empty(t, scanSensitive(db, kb, nil))
	results := scanSensitive(db, kb, append(ids, "file", "faq", "absent", ""))
	require.Equal(t, map[string]SensitiveResult{
		"file":       {Status: "complete", Identity: 1},
		"no-text":    {Status: "partial"},
		"pending":    {Status: "pending"},
		"processing": {Status: "pending"},
		"failed":     {Status: "failed"},
		"cancelled":  {Status: "failed"},
	}, results)
	data, err := json.Marshal(results["file"])
	require.NoError(t, err)
	require.JSONEq(t, `{"status":"complete","identity":1,"bank_card":0}`, string(data))
}

func TestSensitiveChunkBoundaries(t *testing.T) {
	fixture := newSensitiveFixture(t)
	for _, id := range []string{"overlap", "contiguous", "gap", "unknown", "conflict"} {
		fixture.document(t, id, "file_url", "completed", "{}")
	}
	fixture.chunk(t, "overlap", 2, 2, testSensitiveIdentity+"，"+testSensitiveCard)
	fixture.chunk(t, "overlap", 0, 0, "证件"+testSensitiveIdentity)
	fixture.chunk(t, "overlap", 1, 2, testSensitiveIdentity)
	fixture.chunk(t, "overlap", 3, 32, testSensitiveCard[11:]+"。"+testSensitiveCard)
	fixture.chunk(t, "contiguous", 0, 0, "甲"+testSensitiveIdentity[:9])
	fixture.chunk(t, "contiguous", 1, 10, testSensitiveIdentity[9:]+"；"+testSensitiveCard[:10])
	fixture.chunk(t, "contiguous", 2, 27, testSensitiveCard[7:])
	fixture.chunk(t, "gap", 0, 0, testSensitiveCard[:8])
	fixture.chunk(t, "gap", 1, 20, testSensitiveCard[8:])
	fixture.chunk(t, "unknown", 0, -1, "卡"+testSensitiveCard)
	fixture.chunk(t, "unknown", 1, -1, testSensitiveCard+"。")
	fixture.chunk(t, "conflict", 0, 0, "内容"+testSensitiveCard)
	fixture.chunk(t, "conflict", 1, 2, "已编辑："+testSensitiveIdentity)
	require.Equal(t, map[string]SensitiveResult{
		"overlap":    {Status: "complete", Identity: 1, BankCard: 2},
		"contiguous": {Status: "complete", Identity: 1, BankCard: 1},
		"gap":        {Status: "partial"},
		"unknown":    {Status: "complete", BankCard: 1},
		"conflict":   {Status: "partial", Identity: 1, BankCard: 1},
	}, scanSensitive(fixture.db, fixture.kb, []string{"overlap", "contiguous", "gap", "unknown", "conflict"}))
}

func TestSensitiveManualAndErrors(t *testing.T) {
	fixture := newSensitiveFixture(t)
	db, kb := fixture.db, fixture.kb
	fixture.document(t, "draft", "manual", "draft", `{"content":"`+testSensitiveCard+`","other":"`+testSensitiveIdentity+`"}`)
	fixture.document(t, "published", "manual", "completed", `{"content":"`+testSensitiveIdentity+`"}`)
	fixture.chunk(t, "published", 0, 0, testSensitiveCard)
	fixture.document(t, "bad", "manual", "draft", `{"content":`)
	fixture.document(t, "empty", "manual", "draft", `{"content":"  "}`)
	fixture.document(t, "large", "manual", "draft", `{"content":"`+strings.Repeat("字", sensitiveMaxManualRunes)+`"}`)
	fixture.document(t, "file", "url", "completed", "{}")
	require.NoError(t, db.Exec("DROP TABLE chunks").Error)
	require.Equal(t, map[string]SensitiveResult{
		"draft":     {Status: "complete", BankCard: 1},
		"published": {Status: "complete", Identity: 1},
		"bad":       {Status: "failed"},
		"empty":     {Status: "partial"},
		"large":     {Status: "partial"},
		"file":      {Status: "failed"},
	}, scanSensitive(db, kb, []string{"draft", "published", "bad", "empty", "large", "file"}))
	require.NoError(t, db.Exec("DROP TABLE knowledges").Error)
	require.Equal(t, SensitiveResult{Status: "failed"}, scanSensitive(db, kb, []string{"file"})["file"])
}

func TestSensitiveLimits(t *testing.T) {
	fixture := newSensitiveFixture(t)
	db, kb := fixture.db, fixture.kb
	fixture.document(t, "large", "file", "completed", "{}")
	fixture.chunk(t, "large", 0, 0, testSensitiveCard+strings.Repeat("字", sensitiveMaxChunkRunes)+testSensitiveIdentity)
	require.Equal(t, SensitiveResult{Status: "partial", BankCard: 1}, scanSensitive(db, kb, []string{"large"})["large"])
	fixture.document(t, "cut", "file", "completed", "{}")
	fixture.chunk(t, "cut", 0, 0, strings.Repeat("字", sensitiveMaxChunkRunes-len(testSensitiveCard))+testSensitiveCard+"12345")
	require.Equal(t, SensitiveResult{Status: "partial"}, scanSensitive(db, kb, []string{"cut"})["cut"])
	fixture.document(t, "many", "file", "completed", "{}")
	require.NoError(t, db.Exec(`WITH RECURSIVE seq(num) AS (
		SELECT 1 UNION ALL SELECT num+1 FROM seq WHERE num < ?)
		INSERT INTO chunks(id,seq_id,tenant_id,knowledge_base_id,knowledge_id,chunk_type,chunk_index,start_at,end_at,content)
		SELECT 'c'||num,num+?, ?, ?, 'many','text',num,num,num+1,'字' FROM seq`,
		sensitiveMaxChunks, fixture.seq, kb.TenantID, kb.ID).Error)
	require.Equal(t, SensitiveResult{Status: "complete"}, scanSensitive(db, kb, []string{"many"})["many"])
	fixture.seq += sensitiveMaxChunks
	fixture.chunk(t, "many", sensitiveMaxChunks+1, sensitiveMaxChunks+1, testSensitiveIdentity)
	require.Equal(t, SensitiveResult{Status: "partial"}, scanSensitive(db, kb, []string{"many"})["many"])
	var ids []string
	for index := range sensitiveMaxFiles {
		ids = append(ids, fmt.Sprint(index))
	}
	require.Equal(t, SensitiveResult{Status: "partial"}, scanSensitive(db, kb, append(ids, "many"))["many"])
}

func TestSensitiveSharedBudget(t *testing.T) {
	fixture := newSensitiveFixture(t)
	db, kb := fixture.db, fixture.kb
	fixture.document(t, "first", "file", "completed", "{}")
	fixture.document(t, "next", "file", "completed", "{}")
	fixture.document(t, "waiting", "file", "processing", "{}")
	fixture.chunk(t, "next", 0, 0, testSensitiveIdentity)
	require.NoError(t, db.Exec(`WITH RECURSIVE seq(num) AS (
		SELECT 1 UNION ALL SELECT num+1 FROM seq WHERE num < ?)
		INSERT INTO chunks(id,seq_id,tenant_id,knowledge_base_id,knowledge_id,chunk_type,chunk_index,start_at,end_at,content)
		SELECT 'budget'||num,num+1,?,?,'first','text',num,(num-1)*?,num*?,? FROM seq`,
		sensitiveMaxRunes/sensitiveMaxChunkRunes, kb.TenantID, kb.ID, sensitiveMaxChunkRunes, sensitiveMaxChunkRunes,
		strings.Repeat("a", sensitiveMaxChunkRunes)).Error)
	require.NoError(t, db.Exec("PRAGMA query_only=ON").Error)
	require.Equal(t, map[string]SensitiveResult{
		"first":   {Status: "complete"},
		"next":    {Status: "partial"},
		"waiting": {Status: "pending"},
	}, scanSensitive(db, kb, []string{"first", "next", "waiting"}))
	require.Equal(t, SensitiveResult{Status: "complete", Identity: 1}, scanSensitive(db, kb, []string{"next"})["next"])
}

func TestSensitivePostgresQueries(t *testing.T) {
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	kb := kbRow{ID: "base", TenantID: 7}
	mock.ExpectQuery(`SELECT .* FROM "knowledges" WHERE .*tenant_id=\$1 AND knowledge_base_id=\$2 .*id IN \(\$3,\$4,\$5\)`).
		WithArgs(kb.TenantID, kb.ID, "file", "note", "waiting", "deleting").
		WillReturnRows(sqlmock.NewRows([]string{"id", "type", "parse_status"}).
			AddRow("file", "file", "completed").AddRow("note", "manual", "draft").AddRow("waiting", "file", "processing"))
	mock.ExpectQuery(`SELECT id,substr\(CAST\(metadata AS TEXT\),1,\$1\) FROM "knowledges"`).
		WithArgs(sensitiveMaxManualRunes+1, kb.TenantID, kb.ID, "note", "deleting").
		WillReturnRows(sqlmock.NewRows([]string{"id", "metadata"}).AddRow("note", `{"content":"`+testSensitiveIdentity+`"}`))
	mock.ExpectQuery(`SELECT .*substr\(content,1,\$1\) FROM "chunks" WHERE .*tenant_id=\$2 AND knowledge_base_id=\$3 AND knowledge_id IN \(\$4\).*LIMIT \$6`).
		WithArgs(sensitiveMaxChunkRunes+1, kb.TenantID, kb.ID, "file", "text", sensitiveMaxChunks+1).
		WillReturnRows(sqlmock.NewRows([]string{"knowledge_id", "start_at", "end_at", "content"}).
			AddRow("file", 0, 16, testSensitiveCard).AddRow("file", 16, 17, "。").RowError(1, errors.New("read interrupted")))
	results := scanSensitive(db, kb, []string{"file", "note", "waiting", "file"})
	require.NoError(t, mock.ExpectationsWereMet())
	require.Equal(t, map[string]SensitiveResult{
		"file":    {Status: "failed"},
		"note":    {Status: "complete", Identity: 1},
		"waiting": {Status: "pending"},
	}, results)
}
