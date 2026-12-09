//go:build cgo

package bankread

import (
	"context"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestNativeSQLBindsDocumentIDsAndSourceCoordinatesBeforeRecall(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:reader-native-fixture?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	for _, SQL := range []string{
		"CREATE TABLE knowledges (id TEXT,tenant_id INTEGER,knowledge_base_id TEXT,title TEXT,parse_status TEXT,enable_status TEXT,type TEXT,source TEXT,channel TEXT,deleted_at DATETIME)",
		"CREATE TABLE chunks (id TEXT,knowledge_id TEXT,tenant_id INTEGER,knowledge_base_id TEXT,content TEXT,chunk_type TEXT,index_status TEXT,is_enabled BOOL,chunk_index INTEGER,content_revision INTEGER,deleted_at DATETIME)",
		"INSERT INTO knowledges VALUES ('ok',9,'fictional','Allowed title','completed','enabled','manual','manual','bank_publication',NULL),('restricted',9,'fictional','Restricted title','completed','enabled','manual','manual','bank_publication',NULL),('outside',71,'fictional','Unrelated','completed','enabled','manual','manual','bank_publication',NULL)",
		"INSERT INTO chunks VALUES ('part-a','ok',9,'fictional','Literal %_40 and ordinary wording','text','ready',1,0,3,NULL),('nearby','ok',9,'fictional','Literal xX40','text','ready',1,1,0,NULL),('summary','ok',9,'fictional','Literal %_40 auto summary','summary','ready',1,2,0,NULL),('processing','ok',9,'fictional','Literal %_40 working data','text','processing',1,3,0,NULL),('blocked','restricted',9,'fictional','Literal %_40 restricted','text','ready',1,0,0,NULL),('wrong-place','ok',71,'fictional','Literal %_40 wrong parent','text','ready',1,0,0,NULL)",
	} {
		if err := db.Exec(SQL).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := nativeStoreFor(db, nil, "bank_publication")
	scope := Scope{TenantID: 9, LibraryID: "fictional", NativeAllowed: true}
	ctx := context.Background()
	hits, err := store.find(ctx, scope, []string{"ok", "outside"}, "%_40", 20)
	if err != nil || len(hits) != 1 || hits[0].ChunkID != "part-a" || hits[0].DocumentID != "ok" || hits[0].ChunkVersion != 3 {
		t.Fatalf("rows=%+v error=%v", hits, err)
	}
	out, err := store.list(ctx, scope, []string{"ok", "outside"}, 20)
	if err != nil || len(out) != 1 || out[0].DocumentTitle != "Allowed title" {
		t.Fatalf("list=%+v error=%v", out, err)
	}
	page, err := store.view(ctx, scope, "ok", "blocked", 0, 1)
	if err != nil || len(page) != 0 {
		t.Fatalf("foreign citation released: %+v %v", page, err)
	}
	if err := db.Exec("DROP TABLE chunks").Error; err != nil {
		t.Fatal(err)
	}
	empty, err := store.find(ctx, scope, nil, "%_40", 20)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty scope should not query the chunks table: %+v %v", empty, err)
	}
}
