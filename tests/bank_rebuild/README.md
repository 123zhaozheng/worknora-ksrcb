# Kunxiaozhi rebuild acceptance seam

This suite starts at official upstream WeKnora **v0.9.1**, commit
`71c32af9273482e0dad013d0e3bea2f4d719516c`. Run ordinary smoke there, then
repeat against each private immutable integration candidate. The comparison is
only evidence for the same test ID, fixture role and observed entry point.
`matrix.json` is a plan, not a results sheet or a complete R01–R49 crosswalk.

## Validate the harness

From repo root, on Linux with Python 3.10+ (stdlib only):

```sh
python3 -B tests/bank_rebuild/probe.py --lint
python3 -B -m unittest discover -s tests/bank_rebuild -p 'test_*.py'
```

The unit tests use stand-in HTTP responses. They produce no product or browser
evidence.

## Run the ordinary library smoke

The fixture owner starts a fresh WeKnora Lite server from an independently
verified source/build digest, with a private scratch SQLite database, an empty
separate local storage directory, no external credentials, and an unused
loopback listener. Use Go 1.26.0 from `go.mod` with CGO/compiler and upstream
`sqlite_fts5` tag. Stable build inputs (the full commit is required):

```sh
CGO_ENABLED=1 go build -tags sqlite_fts5 \
  -ldflags "-X github.com/Tencent/WeKnora/internal/handler.Edition=lite -X github.com/Tencent/WeKnora/internal/handler.Version=0.9.1 -X github.com/Tencent/WeKnora/internal/handler.CommitID=${COMMIT} -X google.golang.org/protobuf/reflect/protoregistry.conflictPolicy=warn" \
  -o "$SCRATCH/weknora" ./cmd/server
```

The fixture owner supplies the upstream `config/` and `migrations/` to this
scratch runtime, not to another checkout. Explicit stable runtime settings:
`SERVER_HOST=127.0.0.1`, unused `SERVER_PORT`, `DB_DRIVER=sqlite`,
`RETRIEVE_DRIVER=sqlite`, unique `DB_PATH`, `STORAGE_TYPE=local`, unique
`LOCAL_STORAGE_BASE_DIR`, `STREAM_MANAGER_TYPE=memory`, `REDIS_ADDR=`,
`NEO4J_ENABLE=false`, `ENABLE_GRAPH_RAG=false`,
`WEKNORA_SANDBOX_MODE=disabled`. Supply throwaway locally generated JWT/AES
values; no checked-in/shared secrets. Clear inherited service URLs and use
network policy that prevents egress. If setup requires embeddings, use only
a deterministic loopback synthetic adapter restricted to approved fixture
strings; do not infer provider connectivity, model relevance, or bank
integration. Reuse neither another lane's fixture nor a live server.

Seed exactly one ordinary library and at least one uniquely named synthetic
ordinary document through the native app. Assign a real test Viewer to it.
Pass an operator-owned private JSON file with no group/other permissions:

| Field | Meaning |
| --- | --- |
| `kind` | Literal `synthetic-local-bank-rebuild-v1` |
| `origin` | Explicit plain HTTP `127.0.0.1` and lane-owned unprivileged port |
| `commit` | Full lowercase Git commit, matching independently verified build |
| `edition` | `lite` for the procedure above |
| `viewer_token` | Local throwaway authenticated Viewer JWT, never stored in Git |
| `kb_id`, `doc_id` | Lowercase UUIDs of the ordinary fixture library and document |

```sh
umask 077
python3 -B tests/bank_rebuild/probe.py --fixture "$PRIVATE_FIXTURE" --commit "$COMMIT" \
  > "$SCRATCH/ordinary-api.jsonl"
```

The probe is strictly read-only. It uses native HTTP, ignores proxies and
redirects, and gates subsequent cases on a healthy runtime and exact reported
build/edition/SQLite schema plus the active native Viewer membership. The HTTP build label complements, but does not
replace, independent binary and frontend build verification. A nonzero exit
or any blocked case is not a pass. Do not enter or commit real credentials,
fixture JSON, database dumps, logs, browser profiles, or screenshots.

## Browser and controlled cases

Only run the planned browser rows when an immutable candidate actually exposes
them, with separate synthetic author/reviewer/reader/denied/auditor identities,
fresh fixtures and native product routes. Retain one distinct product
screenshot per measurable case (not from stand-ins or hidden orchestration).
Record full candidate SHA, binary/frontend digests, actual browser version,
OS, viewport, role alias, UTC, expectation and observed result, unique PNG
name/SHA-256 and any sanitized HTTP/storage evidence. Keep fail, blocked, not
run and fixture/stand-in results distinct. Report Windows/production and
external-service behavior as unverified unless separately observed.

For the ordinary desktop path, `browser.py` uses Python 3.11+ and Playwright
1.48+ with an independently verified local Chromium executable. Start with
the normal API fixture above plus a second owner-only synthetic JSON file
with these fields:

- `kind=synthetic-local-bank-browser-v1`, and matching `commit` and `origin`.
- `email` and `password` for the fresh ordinary Viewer, no shared credentials.
- `kb_name` and `doc_name` are the exact displayed names, both starting
  `BANK-REBUILD-`. Seed a fully indexed small ordinary text document.
- `index_sha256`, `main_asset` (`/assets/<entry>.js`) and `main_sha256`
  from the independently verified frontend build.

```sh
umask 077
python3 -B tests/bank_rebuild/browser.py --fixture "$PRIVATE_FIXTURE" \
  --browser-fixture "$PRIVATE_CHROMIUM_FIXTURE" --commit "$COMMIT" \
  --chromium "$VERIFIED_CHROMIUM" --chromium-sha256 "$VERIFIED_CHROMIUM_SHA256" \
  --output "$SCRATCH/ordinary-browser-new" > "$SCRATCH/ordinary-browser.jsonl"
```

Baseline browser rows use normal login, visible card and document clicks,
with no native UI state injected. They require real authenticated local
product results. This runner does not cover controlled roles or audit;
those planned rows are recorded separately when the candidate is available.

## 银行版发布对照夹具

`bank-release-fixture.json` 是两部门、六个人与一个服务主体的合成输入及预期结果。不是运行日志，也不能用该 JSON 直接构造“通过”截图。先在独立实例中由真实账户创建记录，把接口返回的 ID、凭据保存在仓库外临时目录。依次执行各状态；每个允许/拒绝结果记录角色、入口、预期、实际和版本；没有拿到有效授权的正例就是功能未通过，不是安全通过。撤销后仍使用同一会话重试旧引用。使用原始下载/机器接口必须另检，不能拿页面隐藏按钮替代服务端结果。未有真实模型、行内身份或运行环境的步骤单独标注。
