# Department workspace: browser acceptance inventory

Route: `/platform/department`. Use two departments, a real scoped administrator,
a tenant policy administrator without the department flag, a reader, an author with no catalog grant, a second department, and an unaffiliated account. Use only synthetic data. Record one screenshot per visible control/action and distinguish native end-to-end checks from response-fixture browser checks. This is an inventory, not a report that these cases passed.

| Scope | Controls / evidence |
|---|---|
| Knowledge shelf | Current department name from `whoami`, department workspace entry, open from the desktop shelf and compact navigation; no department link for unaffiliated identity. |
| Department roles | Admin sees department libraries by default and separate “My library access”; employee sees only personal grants grouped by own department / explicit cross-department. Tenant policy admin alone must not see management. Direct URL without a bank membership shows no department names and offers retry. |
| Management tab | Click managed tab; click access tab, then back; Left/Right, Home/End keys move tab focus. Search for a name, clear, try no results. Show fresh-tenant empty inventory; do not list another department’s libraries. |
| New library | Open, close (X), reopen, cancel; Escape closes. Empty/whitespace and over 80 Unicode characters must not save. Enter name and save; capture confirmation and new row. Created empty library is not a content grant. |
| Rename | Open a permitted row, try current name (no save), change name, cancel; reopen, change name, save, verify server-confirmed list. Row with can_rename=false has no rename control. |
| Grant readers | Open access modal; expose member selector, no auto-selection, own and other departments’ members absent; choose a real same-department member; capture unassigned state, grant, receipt. Reopen and reselect; capture direct-grant state, revoke, receipt. Check empty membership and X/cancel separately. No claim of unrestricted reading. |
| Access tab | Filter, empty state, own and cross-department rows; click a granted catalog entry, author-only entry and go Back from each. Permission chips follow the returned scope. Management-only catalog rows are not reading links. |
| Stale / unavailable | Simulate revoked role/scope (403), stale policy revision (409), and network error; screenshot error, retry/refresh action and actual result separately. No automatic writes on retry. Identity/workspace switch during an in-flight request must not restore old rows or dialogs. |
| Mobile / accessibility | 375px viewport, short and long names, keyboard search and role tabs, native modal tab containment, Escape and focus return. Test large type, 100% and 200% zoom; do not infer Windows Chrome 109 from Linux Chromium. |

Selectors live on the actual visible native controls: `dept-nav`, `dept-admin-tab`,
`dept-access-tab`, `dept-search`, `dept-create`, `dept-rename`, `dept-name`,
`dept-readers`, `dept-member`, `dept-grant`, `dept-revoke`, `dept-save`,
`dept-close`, `dept-cancel`, `dept-open`, `dept-refresh`, `dept-retry`.
