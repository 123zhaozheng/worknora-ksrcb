package bankconnector

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestBankRegressionConnectorSharedSearch(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			store, employee, personalID, publisherID := fixture(t, engine == "postgres")
			ctx := actor(employee)
			publisher := bankspace.Actor{TenantID: 2, UserID: publisherID}
			personal := Library{KBID: personalID, Title: "个人规则", Kind: "personal"}
			share := func(name string, level bankspace.Level) (Library, string) {
				t.Helper()
				lib := Library{KBID: uuid.NewString(), Title: name, Kind: "published"}
				require.NoError(t, store.db.Exec(`INSERT INTO knowledge_bases
					(id, tenant_id, creator_id, name, type, is_temporary) VALUES (?, ?, ?, ?, 'document', FALSE)`,
					lib.KBID, publisher.TenantID, publisher.UserID, name).Error)
				grant, err := store.space.AddGrant(t.Context(), publisher, lib.KBID, bankspace.GrantInput{
					SubjectType: bankspace.SubjectUser, SubjectID: employee.user, Level: level,
				})
				require.NoError(t, err)
				return lib, grant.ID
			}
			counter, counterGrant := share("柜面操作", bankspace.LevelRead)
			settlement, settlementGrant := share("清算操作", bankspace.LevelDownload)
			training, _ := share("培训资料", bankspace.LevelSearchOnly)
			const query = "日终对账"
			add := func(lib Library, title, action string, control types.DocumentControl) passage {
				t.Helper()
				tenant := publisher.TenantID
				if lib == personal {
					tenant = employee.tenant
				}
				doc := types.Knowledge{
					TenantID: tenant, KnowledgeBaseID: lib.KBID, Title: query + title, Type: "file",
					ParseStatus: types.ParseStatusCompleted, EnableStatus: "enabled", DocumentControl: control,
				}
				require.NoError(t, store.db.Create(&doc).Error)
				result := passage{ID: doc.ID, Title: doc.Title, ChunkID: uuid.NewString(), Text: query + "时" + action + "。"}
				require.NoError(t, store.db.Exec(`INSERT INTO chunks
					(id, tenant_id, knowledge_base_id, knowledge_id, is_enabled, index_status, chunk_type, chunk_index, content)
					VALUES (?, ?, ?, ?, TRUE, 'ready', 'text', 0, ?)`,
					result.ChunkID, tenant, lib.KBID, doc.ID, result.Text).Error)
				return result
			}
			memo := add(personal, "备忘", "核对本人清单", types.DocumentControl{})
			window := add(counter, "柜面规程", "双人复点", types.DocumentControl{
				DocumentFeatures: types.RequireReview, DocumentState: types.DocApproved,
			})
			ledger := add(settlement, "清算规程", "核对总账", types.DocumentControl{})
			add(training, "培训版", "完成课堂练习", types.DocumentControl{})
			add(counter, "柜面规程送审稿", "生成试行报表", types.DocumentControl{
				DocumentFeatures: types.RequireReview, DocumentState: types.DocReview,
			})
			add(counter, "柜面规程旧版", "打印旧单", types.DocumentControl{
				DocumentFeatures: types.ManageDates, DocumentState: types.DocApproved, ValidThrough: "2001-01-01",
			})

			eligible, err := store.libraries(ctx, employee)
			require.NoError(t, err)
			require.ElementsMatch(t, []Library{personal, counter, settlement}, eligible)
			receipt, token, err := store.connect(ctx, employee, "合成对账助手",
				[]string{personal.KBID, counter.KBID, settlement.KBID},
				[]string{"grep_chunks", "list_published_documents", "search_published", "read_published_excerpt"})
			require.NoError(t, err)
			require.ElementsMatch(t, eligible, receipt.Libraries)
			client := binding{credential: credential{receipt.ID, hash(token)}, secret: token}
			call := func(tool string, input args) any {
				t.Helper()
				result, err := store.callConnection(bare(), client, tool, input)
				require.NoError(t, err, tool)
				return result
			}
			group := func(lib Library, hit passage) perLibrary {
				return perLibrary{KBID: lib.KBID, Data: []passage{hit}}
			}
			search := args{Query: query}
			require.ElementsMatch(t, eligible, call("list_knowledge_bases", args{}))
			require.Equal(t, []perLibrary{group(personal, memo)}, call("grep_chunks", search))
			require.ElementsMatch(t, []perLibrary{group(counter, window), group(settlement, ledger)}, call("search_published", search))
			require.Equal(t, []perLibrary{group(counter, passage{ID: window.ID, Title: window.Title})},
				call("list_published_documents", args{KB: counter.KBID}))
			require.Equal(t, group(counter, window), call("read_published_excerpt", args{ID: window.ID}))

			searchOnly := bankspace.LevelSearchOnly
			_, err = store.space.UpdateGrant(t.Context(), publisher, counter.KBID, counterGrant, bankspace.GrantPatch{Level: &searchOnly})
			require.NoError(t, err)
			require.ElementsMatch(t, []Library{personal, settlement}, call("list_knowledge_bases", args{}))
			require.Equal(t, []perLibrary{group(settlement, ledger)}, call("search_published", search))
			require.NoError(t, store.space.DeleteGrant(t.Context(), publisher, settlement.KBID, settlementGrant))
			require.Equal(t, []Library{personal}, call("list_knowledge_bases", args{}))
			result, err := store.callConnection(bare(), client, "search_published", search)
			require.ErrorIs(t, err, denied)
			require.Nil(t, result)
			require.Equal(t, []perLibrary{group(personal, memo)}, call("grep_chunks", search))
			require.NoError(t, store.disconnect(ctx, employee, receipt.ID))
			result, err = store.callConnection(bare(), client, "grep_chunks", search)
			require.ErrorIs(t, err, denied)
			require.Nil(t, result)
		})
	}
}
