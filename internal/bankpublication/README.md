# Controlled text publication

This backend slice handles manually authored plain text in a newly provisioned,
marked document library. No original file is stored or exposed. Legacy
libraries keep the upstream authoring path. Never mark an operating library
or enable this in a deployment whose native routes, background policies, and
reader scopes have not been integrated and tested.

* An authenticated author creates a private draft and assigns a different
  reviewer account. Assignment is not a grant to review. The current bank
  directory and native library roles determine whether that account can act.
  The reviewer sees a version only after its durable submit event; privately
  discarded drafts never enter the reviewer queue.
* Submit, return, approve, reconcile and withdraw require the version revision
  returned by the server. Return and withdrawal require a reason. Roles and
  the current native membership are checked inside the durable write; the
  transition, active pointer and minimal audit row commit together.
* Approval changes the state to indexing. The authorized reviewer may retry
  reconcile if the native task is pending or was not accepted. An already
  approved version retains the same native row ID and queue ID; a retry does
  not create another version. The task contains opaque IDs and loads the
  approved text from the store. It does not resolve attached resources or
  fan out into summaries, generated questions, graph or wiki features. A
  withdrawal blocks later eligibility and later worker selection; it does not
  purge content or guarantee cancellation of a worker already running.
* A reviewer reconciles once the native text row is complete, with enabled,
  persisted ready text, and due. This is a visibility predicate for scoped
  search and reading, not an independent health or readiness guarantee for an
  external vector or embedding provider.
  Drafts, old versions and active versions past their expiry are absent from
  the read projection. The prior active version remains current while a new
  version waits. The bank reader and search must consume this allow-list
  before issuing controlled retrieval and recheck current policy before
  returning content or citations. The projection is eligibility, not a read
  grant.
* The durable HTTP slice accepts bounded authored JSON text and one local
  UTF-8 `.txt`, `.md` or `.markdown` file. Uploads retain normalized literal
  text and small source provenance; they do not store, serve or link to the
  original file. This path does not accept URLs, external connectors, PDF,
  spreadsheets, embedded attachments, multiple simultaneous approvers,
  notifications or automatic reconcile.
  It does not establish deployment approval, production model/vendor
  authorization, infrastructure performance, or a disaster recovery SLA.

Endpoint: `GET/POST /api/v1/knowledge-bases/:id/bank-publication`.
Create POST requires `Idempotency-Key` with a canonical UUID. Fields:
`title`, `content`, `reviewer_id`, optional `record_id`, `effective_at`,
`expires_at`. For uploads send one multipart `file` part and one `metadata`
part with the same fields except `content`. The 65,536-byte file cap counts
the raw bytes including any byte-order mark and carriage returns. A UTF-8
byte-order mark and CRLF line endings are normalized; HTML, active links and
media declarations are unsupported. The authorized workflow row can show the
source kind/name, not the raw checksum. The original manual JSON path is
unchanged. Actions use
`POST /:record/versions/:version/{submit,return,approve,reconcile,withdraw}`
relative to that endpoint, with `expected_revision` and a `reason` for return
or withdrawal. A 202 approval means indexing, not published. A 409
`publication_not_ready` means reconcile did not switch the version. Refresh
the private queue after a conflict or unavailable response; a lost response
does not establish whether the durable transition committed.
