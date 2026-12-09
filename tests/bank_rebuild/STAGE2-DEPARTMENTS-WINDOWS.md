# Stage 2 functional audit: departments, content, roles, Windows

This is an additive plan, not a result. Keep the existing W1 receipt, Stage 2
fixture tests, native Linux acceptance and Windows Chrome acceptance separate.
Do not claim a hosted browser or Linux screenshot is a Windows result.
Run only on the coordinator's private, source/binary/frontend pinned candidate.

## Fixture and evidence gate

- Fresh, isolated, synthetic tenant; labelled **运营管理部**, **授信管理部**,
  **风险合规部**. Use separate real sign-ins/profiles for three department
  actors, author, assigned independent reviewer, bank policy administrator,
  and a native admin without bank-policy rights. Some labels may share a role
  but never a session or the self-review role. Verify the authoritative current
  workspace/member/department against the visible label before each test.
- Use the publication owner's immutable synthetic Chinese fixture manifest.
  Include everyday approval and retention details, authored title/body,
  clause numbers, conflict pair, and distinct old/current revision. Never use
  real bank documents, people, IDs, production systems, or public routes.
  Upload and approve via the normal scoped workflow; a seeded active/indexed
  controlled file is not evidence for this chain. Ordinary lexical checks
  may seed separately, through the ordinary permitted interface.
- For the same known controlled document, keep the same record, published
  version, and reader session across negative/allow/revoke checks. Record
  policy revisions separately; don't confuse a refreshed scope with a changed
  document. Use only the ordinary admin rule workflow or its documented,
  authorized API for changes to this disposable fixture. A pre-provisioned
  temporary rule is not a passed approval UI test. If time-bound grant,
  revision update, or explicit revocation isn't available, mark that action
  unrun or blocked. Never change the test host's clock.
- Genuine Windows Chrome requires actual Windows OS and executable/version
  evidence, a new isolated browser profile, a verified candidate bound to
  private/local loopback, and a viewport/scale receipt. Do not install fonts,
  adjust system settings, touch existing services or use a public tunnel.
  If the exact candidate/browser cannot be connected this way, mark Windows
  blocked. Linux evidence can be useful under its own heading only.
- For Chinese font evidence, record the rendered family/style and glyph count
  for representative department label, navigation, and document body from
  Chromium DevTools platform-font usage where available. An installed font list
  or configured CSS stack alone doesn't prove what rendered. Capture the
  Chinese UI while it is legible; check missing glyphs, line wrapping, clipped
  labels and dropdown bounds. No compositing, mock, screenshot reuse, or
  in-image data edits. Keep notes/annotations in the separate screenshot index.

## Each action gets its own evidence

An ID below is a scenario. Suffix separately observed steps with a stable
sub-ID (for example, `S2-DP-07a` through `S2-DP-07c`) and never count a hidden
API/SQLite check as another screenshot. Report expected versus actual,
pass/fail/blocked, UTC, exact commit/build/browser/viewport, acting department
and role alias, result/receipt where safe, one genuine evidence image and
its SHA-256 per visible step. Do not write credentials, tokens, full policies,
fixture databases, raw logs, or browser profiles into the evidence package.

| ID | Normal journey | What must be observed |
| --- | --- | --- |
| S2-DP-01 | Sign in individually as all three departmental actors | Each sees its own trusted current department label and its own authorized workspace; actor/tenant matches native identity. Take three distinct screens. |
| S2-DP-02 | Open current department library via native menu and catalogue | Actor and library department labels remain visible and correct; unauthorized departments add no hidden titles, counts or excerpts. |
| S2-DP-03 | Navigate catalogue, library, detail and Back; refresh and sign in as a different role in a separate profile | Navigation works for scope, labels stay matched, no cached old-role result after revalidation. Screenshot each transition. |
| S2-DP-04 | Owner-author uploads its ordinary realistic synthetic Chinese work instruction into the owned controlled library | Picker/success/provenance shown, body canonical, real private row; independently check file is not released and not visible from another account. |
| S2-DP-05 | Different reviewer receives submitted workflow, returns with reason, author revises/resubmits, reviewer approves/reconciles | Separate screenshots: pending, return reason in each role, revision, approve pending indexing, active after actual worker completion. No reviewer equality or hidden backend substitution. |
| S2-DP-06 | Owning department searches authoritative body questions rather than file name, selects a result and opens citation | Show exact correct body paragraph, pinned record/version and approved scope. Record search input, result list, opened citation/derived text separately. Run 2–3 natural query terms verified against the synthetic bodies. |
| S2-DP-07 | A different department normally follows known fixture link without a grant, including ordinary catalogue and controlled search controls if available | Neutral denied response, no document title, body, excerpt, counts or private library label; distinguish a neutral screen from a native 404 receipt. |
| S2-DP-08 | Authorized policy admin looks up needed same-fixture scope and grants the explicitly approved other-department actor only Catalog/Search/Read/Cite with verified UTC expiry | Capture actual supported grant action (or label as fixture provisioning only), policy revision and effect; independent review only if product exposes it. Shared department label by itself is not authorization. |
| S2-DP-09 | Same other-department actor opens the same released document during authorized window | New trusted scope and badge/expiry only if actually present, exact unchanged document/version, allowed body/citation; no extra department or document becomes visible. |
| S2-DP-10 | Admin revokes that grant, then affected reader reopens the already selected/cached reference by normal click/refresh | Separate revoke action, stale-state handling, neutral deny, refreshed no-data result; no old title, body or counts in the newly revalidated state. Already viewed/copied text is not retroactively erased. |
| S2-DP-11 | Separate short-lived explicit grant for same scope is allowed just before real UTC expiry, then recheck after expiry | Screenshot actual authenticated before/after states. Same document and version; no scope/title/body after normal revalidation. Do not conflate revocation with expiry. |
| S2-DP-12 | In ordinary scope controls, select one then two allowed native libraries using dropdown/button and meaning-based lexical query | Actual scope chips/catalogue and correct in-scope hit(s) for A then A+B; no outside library or title-only stand-in. An ordinary query does not authorize governed content. |
| S2-DP-13 | Normal explicit selection combines a valid scope with controlled/unavailable scope, including one stale selection from test fixture | No partial results or untrusted metadata. Record native neutral response, UI state, return to permitted scope; don't count a disabled UI as backend proof. |
| S2-DP-14 | Authorized reader opens related source comparison/revision navigation using the natural shared-term query | Show actual current/related sources and their citations only. Don't imply AI conflict resolution. Superseded text must not become current or searchable by its unique old literal. |
| S2-DP-15 | Scoped policy administrator opens audit, changes supported actor-independent filters (outcome/date), gets allow and deny receipts | Verified tenant scope and minimal fields; no body/title/query/credentials. Observe filter selection, results, no-results if supported; no audit export claim. |
| S2-DP-16 | Native administrator with no bank-policy grant opens normal menu and tries documented audit/settings navigation | No policy/audit metadata despite ordinary admin abilities; separate actual role identity, menu and neutral denial. |
| S2-WIN-01 | On authentic Windows Chrome, inspect Chinese glyph rendering in navigation, department label, ordinary catalog, and controlled body/citation | Separate actual screens with OS/browser/viewport and actual glyph/font usage evidence when available; visual clips/boxes are defects, not alternate fonts to install. |
| S2-WIN-02 | On the same Windows build, operate representative input, file dropdown, search scope controls and reader size/page controls | Mouse/keyboard and visible focus/placement per operation. Separate genuine desktop images; limited-width resizing is Chrome viewport simulation, not mobile-device proof. |

Do not describe upload, ordinary lexical results, permission effects, or Chinese
glyph checks as production or model verification. Preserve failed attempts if
re-run; retain component-only receipts, mock results, and genuine Windows
browser evidence as different categories.

## Candidate fixture pins and concrete Chinese checks

Publication fixture source is commit
`bf07f432bdcccf8382e1fc129400dd82d87cf7a3`,
`internal/bankpublication/testdata/zh-workflows/QA-README.txt`. Verify the
manifest and files are actually in the integrated candidate before using them.
Values below are deliberately invented.

- **运营管理部**: use body term「人工对账例外单」or「班次交接单」in the same
  logical release. In `ops-reconcile-window-v1.md` expect 16:40 / 45 日 until
  `-v2.md` is approved and natively reconciled; then only the actual current
  17:10 / 60 日 paragraph. Capture old active, private/reviewing new draft,
  publish new, current citation, and the old previously approved pin after
  normal reopening. `ops-holiday-backfill.md` gives a separate body query
  「补录理由」and distinguishes when the event happened from when it was entered.
- **授信管理部**: `credit-spare-review.md` via「模拟测算」or「用途标识」;
  `credit-counter-retest.md` via「蓝夹复核凭条」. A legitimately authorized
  reader can cite its synthetic clause「可以先行归还红标样件」. A reader who has no
  risk-department grant must not silently receive the other department's clause.
- **风险合规部**: `risk-exception-retention.md` has a deliberately contrasting
  rule「核验待办关闭前不得归还」in the same synthetic vignette; compare only the
  permitted sources using independent sessions. In
  `risk-quarter-access-review.md`, look for「本季变更清单」or「授权有效期」.
  A fixture actor genuinely granted both controlled scopes may see each text
  with department and current document citation, not a guessed merged answer.
- Search first with 2–3 meaningful, exact body terms above; titles are not
  sufficient for acceptance. Note both positive hits and the uninvolved or
  expired principal's actual no-result path. Keep example workflow dates
  distinct from the system's real UTC policy expiration.
