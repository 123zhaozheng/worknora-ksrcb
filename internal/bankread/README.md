# Controlled source reads

These API routes are admitted only under an upstream authenticated Web
request, existing Viewer permission, and, except for the catalog, the exact
native KB grant. Only the same native workspace is supported. API keys,
MCP/Agent automation, inherited send/stream contexts, and cross-workspace
shares are not accepted by this path.

All routes are under `/api/v1/bank/reading`.

| Method and suffix | Data |
| --- | --- |
| GET `/catalog` | Restricted list of allowed KB IDs and titles. No description, counts or provider settings. |
| GET `/:id` | Controlled shell with the same minimal metadata. |
| GET `/:id/sources` | Up to 100 authorized current source IDs, titles, publication and policy versions. |
| POST `/:id/search` with `{"query":"..."}` | Up to 20 currently authorized lexical text hits in that exact KB. Includes the safe excerpt and pinned chunk revision. |
| GET `/:id/sources/:document_id?version=N&policy=N&page=1` | One derived native text section. It is not an original file or a mapped physical PDF page. |
| GET `/:id/sources/:document_id/citations/:chunk_id?version=N&policy=N&chunk_version=N` | A single exact current native text chunk, with no claimed page number. |

Catalog, publication eligibility and required action reverification all
precede release. Search, derived-read and cite are separately checked; allowed
candidate IDs are bound in native SQL before matching and ordering. Empty
authorized bounds never query candidate content. The final allowed policy
revision and an atomic permission receipt are checked before emission, and no
query or source content enters that receipt. Rejection returns 404; a valid
current reader with stale pins receives 409; a store/audit failure returns 503
without data. Legitimately empty authorized results are 200 with `[]`.

Only the lifecycle adapter's authored plain-text native documents qualify.
There is no PDF coordinate claim, URL generation, image extraction, native
controlled AI answer, citation replay from chat history, or original-file
endpoint. These methods do not reopen unproven legacy paths. Native ordinary
catalogs omit controlled rows; native ordinary document catalog search
filters candidates before querying results or count.

Suggested focused verification once policy and publication lanes are present:

```sh
go test -tags sqlite_fts5 -count=1 ./internal/bankread
go test -tags sqlite_fts5 -count=1 +  -run 'TestNativeOrdinaryDocumentSearchLimitsBeforeRepository|TestDocumentSearchListsCallerTenantAfterExecutionSwitch' +  ./internal/application/service
```
