package bankconnector

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func bankAgentToolsMigrationSQL(dialect, direction string) ([]byte, error) {
	if dialect == "postgres" {
		return os.ReadFile("../../migrations/versioned/000154_bank_agent_tools." + direction + ".sql")
	}
	return os.ReadFile("../../migrations/sqlite/000070_bank_agent_tools." + direction + ".sql")
}

func applyBankAgentToolsMigration(t *testing.T, s *Store) {
	t.Helper()
	raw, err := bankAgentToolsMigrationSQL(s.db.Dialector.Name(), "up")
	require.NoError(t, err)
	require.NoError(t, s.db.Exec(string(raw)).Error)
}

func TestGrantPolicyValidationV2FirstRelease(t *testing.T) {
	kb := uuid.NewString()
	encoded, err := json.Marshal(GrantPolicy{
		KBID:        kb,
		Actions:     []string{"list_documents"},
		Modes:       []string{},
		AllowRerank: false,
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"kb_id":"`+kb+`","actions":["list_documents"],"modes":[],"allow_rerank":false}`, string(encoded))

	valid := []GrantPolicy{
		{KBID: kb, Actions: []string{"list_documents", "read_document"}, Modes: []string{}},
		{KBID: kb, Actions: []string{"search_knowledge"}, Modes: []string{"literal"}},
		{
			KBID:        kb,
			Actions:     []string{"update_document", "search_knowledge", "add_document", "read_document"},
			Modes:       []string{"keyword", "hybrid"},
			AllowRerank: true,
		},
	}
	for _, policy := range valid {
		normalized, err := NormalizeGrantPolicy(policy)
		require.NoError(t, err)
		require.NoError(t, normalized.Validate())
		require.NotNil(t, normalized.Modes)
	}
	canonical, err := NormalizeGrantPolicy(valid[2])
	require.NoError(t, err)
	require.Equal(t, []string{"search_knowledge", "read_document", "add_document", "update_document"}, canonical.Actions)
	require.Equal(t, []string{"hybrid", "keyword"}, canonical.Modes)
	require.True(t, canonical.AllowsAction("update_document"))
	require.True(t, canonical.AllowsMode("keyword"))
	require.False(t, canonical.AllowsAction("delete_document"))

	rejected := []GrantPolicy{
		{KBID: kb, Actions: []string{}, Modes: []string{}},
		{KBID: "not-a-uuid", Actions: []string{"list_documents"}},
		{KBID: kb, Actions: []string{"delete_document"}},
		{KBID: kb, Actions: []string{"list_knowledge_bases"}},
		{KBID: kb, Actions: []string{"grep_chunks"}},
		{KBID: kb, Actions: []string{"read_document", "read_document"}},
		{KBID: kb, Actions: []string{"search_knowledge"}},
		{KBID: kb, Actions: []string{"read_document"}, Modes: []string{"keyword"}},
		{KBID: kb, Actions: []string{"search_knowledge"}, Modes: []string{"hybrid", "hybrid"}},
		{KBID: kb, Actions: []string{"search_knowledge"}, Modes: []string{"fulltext"}},
		{KBID: kb, Actions: []string{"search_knowledge", "read_document"}, Modes: []string{"literal"}, AllowRerank: true},
		{KBID: kb, Actions: []string{"read_document"}, Modes: []string{}, AllowRerank: true},
	}
	for _, policy := range rejected {
		_, err := NormalizeGrantPolicy(policy)
		require.ErrorIs(t, err, invalid)
	}

	parsed, err := ParseGrantPolicy([]byte(
		`{"kb_id":"` + kb + `","actions":["list_documents"],"modes":[],"allow_rerank":false}`,
	))
	require.NoError(t, err)
	require.Equal(t, []string{"list_documents"}, parsed.Actions)
	for _, raw := range [][]byte{
		[]byte(`{"kb_id":"` + kb + `","actions":["list_documents"],"modes":[],"allow_rerank":false,"unknown":1}`),
		[]byte(`{"kb_id":"` + kb + `","actions":["list_documents"],"modes":[]} {}`),
		[]byte(`null`),
		[]byte(``),
	} {
		_, err := ParseGrantPolicy(raw)
		require.ErrorIs(t, err, invalid)
	}
}

func TestV2GrantPolicyPersistenceAndLegacyIsolation(t *testing.T) {
	for _, tc := range []struct {
		name string
		pg   bool
	}{
		{name: "SQLite", pg: false},
		{name: "PostgreSQL", pg: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, o, kb, _ := fixture(t, tc.pg)
			db := s.db
			expires := time.Now().UTC().Add(time.Hour)
			parentToken := "legacy-parent-" + uuid.NewString()
			childToken := "legacy-child-" + uuid.NewString()
			legacyParent := connection{
				ID:        uuid.NewString(),
				TenantID:  o.tenant,
				UserID:    o.user,
				AppName:   "legacy",
				Tools:     "list_knowledge_bases,list_documents,grep_chunks",
				TokenHash: hash(parentToken),
				ExpiresAt: expires,
			}
			require.NoError(t, db.Create(&legacyParent).Error)
			parentID := legacyParent.ID
			legacyChild := grant{
				ScopeKind:    "personal",
				ID:           uuid.NewString(),
				TenantID:     o.tenant,
				UserID:       o.user,
				KBID:         kb,
				AppName:      legacyParent.AppName,
				Tools:        "list_knowledge_bases,list_documents",
				TokenHash:    hash(childToken),
				ExpiresAt:    expires,
				ConnectionID: &parentID,
			}
			require.NoError(t, db.Create(&legacyChild).Error)
			require.NoError(t, db.Exec(
				"INSERT INTO bank_connector_events(id, grant_id, action, occurred_at) VALUES(?,?,?,?)",
				uuid.NewString(), legacyParent.ID, "issue", time.Now().UTC(),
			).Error)

			legacyCredential := credential{id: legacyChild.ID, digest: hash(childToken)}
			_, err := s.prove(db, legacyCredential, "list_documents", false)
			require.NoError(t, err, "legacy parent remains usable before upgrade")

			applyBankAgentToolsMigration(t, s)
			isV2, err := IsV2Connection(db, legacyParent.ID)
			require.NoError(t, err)
			require.False(t, isV2)
			_, found, err := LoadGrantPolicy(db, legacyChild.ID)
			require.NoError(t, err)
			require.False(t, found)
			intents, err := LoadConnectionGrantIntents(db, legacyParent.ID)
			require.NoError(t, err)
			require.Empty(t, intents)
			_, err = s.prove(db, legacyCredential, "list_documents", false)
			require.NoError(t, err, "upgrade does not take away legacy access")

			err = SaveGrantPolicy(db, legacyChild.ID, GrantPolicy{
				KBID:    kb,
				Actions: []string{"list_documents"},
				Modes:   []string{},
			})
			require.ErrorIs(t, err, invalid, "legacy parent must be marked v2 first")

			down, err := bankAgentToolsMigrationSQL(db.Dialector.Name(), "down")
			require.NoError(t, err)
			require.NoError(t, db.Exec(string(down)).Error, "pristine new tables roll back")
			var preserved int64
			require.NoError(t, db.Model(&connection{}).Where("id = ?", legacyParent.ID).Count(&preserved).Error)
			require.EqualValues(t, 1, preserved)
			require.NoError(t, db.Model(&grant{}).Where("id = ?", legacyChild.ID).Count(&preserved).Error)
			require.EqualValues(t, 1, preserved)
			require.NoError(t, db.Table("bank_connector_events").Count(&preserved).Error)
			require.EqualValues(t, 1, preserved)

			applyBankAgentToolsMigration(t, s)
			require.NoError(t, MarkConnectionV2(db, legacyParent.ID))
			isV2, err = IsV2Connection(db, legacyParent.ID)
			require.NoError(t, err)
			require.True(t, isV2)
			var parentTools, childTools string
			require.NoError(t, db.Table("bank_connector_connections").Select("tools").
				Where("id = ?", legacyParent.ID).Row().Scan(&parentTools))
			require.Equal(t, ConnectorV2ToolsMarker, parentTools)
			require.NoError(t, db.Table("bank_connector_grants").Select("tools").
				Where("id = ?", legacyChild.ID).Row().Scan(&childTools))
			require.Equal(t, ConnectorV2ToolsMarker, childTools)
			_, err = s.prove(db, legacyCredential, "list_documents", false)
			require.ErrorIs(t, err, denied)
			_, err = s.prove(db, legacyCredential, "list_knowledge_bases", false)
			require.ErrorIs(t, err, denied)

			personalKB := uuid.NewString()
			publishedKB := uuid.NewString()
			personalID := uuid.NewString()
			publishedID := uuid.NewString()
			for _, child := range []grant{
				{
					ScopeKind: "personal", ID: personalID, TenantID: o.tenant, UserID: o.user,
					KBID: personalKB, AppName: legacyParent.AppName, Tools: "legacy-tools",
					TokenHash: hash("personal-" + uuid.NewString()), ExpiresAt: expires, ConnectionID: &parentID,
				},
				{
					ScopeKind: "published", ID: publishedID, TenantID: o.tenant, UserID: o.user,
					KBID: publishedKB, AppName: legacyParent.AppName, Tools: "legacy-tools",
					TokenHash: hash("published-" + uuid.NewString()), ExpiresAt: expires, ConnectionID: &parentID,
				},
			} {
				require.NoError(t, db.Create(&child).Error)
			}

			require.NoError(t, SaveGrantPolicy(db, legacyChild.ID, GrantPolicy{
				KBID:    kb,
				Actions: []string{"list_documents", "read_document"},
				Modes:   []string{},
			}))
			err = SaveGrantPolicy(db, legacyChild.ID, GrantPolicy{
				KBID:    personalKB,
				Actions: []string{"list_documents"},
				Modes:   []string{},
			})
			require.ErrorIs(t, err, invalid)
			err = SaveGrantPolicy(db, publishedID, GrantPolicy{
				KBID:    publishedKB,
				Actions: []string{"list_documents", "add_document"},
				Modes:   []string{},
			})
			require.ErrorIs(t, err, invalid)
			err = SaveGrantPolicy(db, personalID, GrantPolicy{
				KBID:    personalKB,
				Actions: []string{"delete_document"},
				Modes:   []string{},
			})
			require.ErrorIs(t, err, invalid)

			personalPolicy := GrantPolicy{
				KBID:        personalKB,
				Actions:     []string{"update_document", "search_knowledge", "add_document", "list_documents"},
				Modes:       []string{"keyword", "hybrid"},
				AllowRerank: true,
			}
			require.NoError(t, SaveGrantPolicy(db, personalID, personalPolicy))
			publishedPolicy := GrantPolicy{
				KBID:    publishedKB,
				Actions: []string{"search_knowledge", "list_documents"},
				Modes:   []string{"literal"},
			}
			require.NoError(t, SaveGrantPolicy(db, publishedID, publishedPolicy))

			loaded, found, err := LoadGrantPolicy(db, personalID)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, []string{"list_documents", "search_knowledge", "add_document", "update_document"}, loaded.Actions)
			require.Equal(t, []string{"hybrid", "keyword"}, loaded.Modes)
			require.True(t, loaded.AllowRerank)

			intents, err = LoadConnectionGrantIntents(db, legacyParent.ID)
			require.NoError(t, err)
			require.Len(t, intents, 3)
			seen := map[string]GrantIntent{}
			for _, intent := range intents {
				seen[intent.GrantID] = intent
			}
			require.True(t, seen[personalID].Policy.AllowRerank)
			require.Equal(t, "published", seen[publishedID].ScopeKind)
			require.False(t, seen[publishedID].Policy.AllowRerank)

			// A corrupt persisted policy is an error, never a silent legacy grant.
			require.NoError(t, db.Exec(
				"UPDATE bank_connector_grant_policies SET policy = ? WHERE grant_id = ?",
				`{"kb_id":"invalid"}`, publishedID,
			).Error)
			_, _, err = LoadGrantPolicy(db, publishedID)
			require.ErrorIs(t, err, invalid)

			// A missing parent marker also fails closed.
			require.NoError(t, db.Exec(
				"DELETE FROM bank_connector_connection_v2 WHERE connection_id = ?",
				legacyParent.ID,
			).Error)
			_, _, err = LoadGrantPolicy(db, legacyChild.ID)
			require.ErrorIs(t, err, invalid)

			require.Error(t, db.Exec(string(down)).Error, "durable v2 policies block rollback")
			require.NoError(t, db.Table("bank_connector_events").Count(&preserved).Error)
			require.EqualValues(t, 1, preserved)
		})
	}
}
