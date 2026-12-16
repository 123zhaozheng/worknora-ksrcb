<script setup lang="ts">
// 组织与部门 (contract §3.8): departments, their administrators and enablement.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { bankSpace, type AdminDepartment, type Person } from '@/api/bankSpace'
import { errorText, httpStatus } from '../../approvals/format'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import AppIconButton from '@/components/AppIconButton.vue'
import PersonAvatar from '../../approvals/PersonAvatar.vue'
import FilterPopover, { type FilterGroup, type FilterModel } from '@/components/bank/FilterPopover.vue'

const { t } = useI18n()
const rows = ref<AdminDepartment[]>([])
const loading = ref(true), failed = ref(false), busyId = ref('')
let call: AbortController | undefined

async function load() {
  call?.abort(); const c = call = new AbortController()
  loading.value = true; failed.value = false
  try {
    const next = await bankSpace.admin.departments(c.signal)
    if (!c.signal.aborted) rows.value = next
  } catch { if (!c.signal.aborted) failed.value = true }
  finally { if (!c.signal.aborted) loading.value = false }
}
onMounted(load)
onBeforeUnmount(() => call?.abort())

// The row that just changed flashes once (app-flash).
const flashId = ref('')
let flashTimer: ReturnType<typeof setTimeout> | undefined
function flash(id: string) { flashId.value = ''; clearTimeout(flashTimer); requestAnimationFrame(() => { flashId.value = id; flashTimer = setTimeout(() => { flashId.value = '' }, 900) }) }
function replaceRow(next: AdminDepartment | null | undefined) {
  if (next && typeof next === 'object' && 'id' in next) { rows.value = rows.value.map(r => r.id === next.id ? next : r); if (typeof requestAnimationFrame === 'function') flash(next.id) }
  else void load()
}
function fail(e: unknown) {
  const s = httpStatus(e)
  if (s === 409) { MessagePlugin.warning(t('bankAdmin.common.conflict')); void load(); return }
  MessagePlugin.error(s === 403 ? t('bankAdmin.common.denied') : errorText(e, t('bankAdmin.common.actionFailed')))
}

// ---- add / rename (one dialog, two modes) ----
const nameInput = ref<{ focus: () => void }>()
const nameDialog = ref<{ mode: 'add' | 'rename'; row?: AdminDepartment } | null>(null)
const nameValue = ref(''), nameError = ref(''), nameSaving = ref(false)
function openName(mode: 'add' | 'rename', row?: AdminDepartment) {
  nameDialog.value = { mode, row }; nameValue.value = row?.name ?? ''; nameError.value = ''
}
async function saveName() {
  const d = nameDialog.value, name = nameValue.value.trim()
  if (!d || nameSaving.value) return
  if (!name || Array.from(name).length > 80) { nameError.value = t('bankAdmin.settings.departments.nameRequired'); return }
  if (d.mode === 'rename' && d.row && name === d.row.name) { nameDialog.value = null; return }
  nameSaving.value = true
  try {
    if (d.mode === 'add') {
      const created = await bankSpace.admin.addDepartment(name)
      if (created && typeof created === 'object' && 'id' in created) rows.value = [...rows.value, created]
      else await load()
      MessagePlugin.success(t('bankAdmin.settings.departments.added'))
    } else if (d.row) {
      replaceRow(await bankSpace.admin.updateDepartment(d.row.id, { name }))
      MessagePlugin.success(t('bankAdmin.settings.departments.renamed'))
    }
    nameDialog.value = null
  } catch (e) { fail(e) }
  finally { nameSaving.value = false }
}

// ---- enabled switch ----
async function applyEnabled(row: AdminDepartment, enabled: boolean) {
  busyId.value = row.id
  try {
    replaceRow(await bankSpace.admin.updateDepartment(row.id, { enabled }))
    MessagePlugin.success(enabled ? t('bankAdmin.settings.departments.enabledToast') : t('bankAdmin.settings.departments.disabledToast'))
  } catch (e) { fail(e) }
  finally { busyId.value = '' }
}
function toggleEnabled(row: AdminDepartment, value: unknown) {
  const enabled = !!value
  if (enabled) { void applyEnabled(row, true); return }
  const dialog = DialogPlugin.confirm({
    header: row.name, body: t('bankAdmin.settings.departments.disableConfirm'), theme: 'warning',
    confirmBtn: t('bankAdmin.common.disable'), cancelBtn: t('bankAdmin.common.cancel'),
    onConfirm: () => { dialog.destroy(); void applyEnabled(row, false) },
    onClose: () => dialog.destroy(),
  })
}

// ---- administrators ----
type Option = { value: string; label: string; hint?: string }
const adminDialog = ref<AdminDepartment | null>(null)
const adminValue = ref<string[]>([]), adminSaving = ref(false), searching = ref(false)
const known = ref<Map<string, Option>>(new Map())
const found = ref<Option[]>([])
const adminOptions = computed(() => {
  const merged = new Map<string, Option>()
  for (const id of adminValue.value) { const o = known.value.get(id); if (o) merged.set(id, o) }
  for (const o of found.value) merged.set(o.value, o)
  return [...merged.values()].map(o => ({ value: o.value, label: o.hint ? `${o.label}（${o.hint}）` : o.label }))
})
function remember(list: Option[]) { const m = new Map(known.value); list.forEach(o => m.set(o.value, o)); known.value = m }
let searchCall: AbortController | undefined, searchTimer: ReturnType<typeof setTimeout> | undefined
async function openAdmins(row: AdminDepartment) {
  adminDialog.value = row
  const current = row.admins.map((p: Person) => ({ value: p.user_id, label: p.name }))
  remember(current); adminValue.value = current.map(o => o.value); found.value = current
  searching.value = true
  try {
    const page = await bankSpace.admin.members({ department_id: row.id, page: 1, page_size: 50 })
    const list = page.items.filter(m => m.active).map(m => ({ value: m.user_id, label: m.name, hint: m.email }))
    remember(list)
    if (adminDialog.value?.id === row.id) found.value = [...current, ...list.filter(o => !current.some(c => c.value === o.value))]
  } catch { /* the directory search below still works */ }
  finally { searching.value = false }
}
function searchUsers(q: string) {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(async () => {
    searchCall?.abort(); const c = searchCall = new AbortController()
    if (!q.trim()) return
    searching.value = true
    try {
      const users = await bankSpace.directoryUsers(q.trim(), c.signal)
      if (c.signal.aborted) return
      const list = users.map(u => ({ value: u.user_id, label: u.name, hint: u.department_name || u.email }))
      remember(list); found.value = list
    } catch { /* keep previous options */ }
    finally { if (!c.signal.aborted) searching.value = false }
  }, 250)
}
async function saveAdmins() {
  const row = adminDialog.value
  if (!row || adminSaving.value) return
  adminSaving.value = true
  try {
    replaceRow(await bankSpace.admin.setDepartmentAdmins(row.id, [...adminValue.value]))
    MessagePlugin.success(t('bankAdmin.settings.departments.adminsSaved'))
    adminDialog.value = null
  } catch (e) { fail(e) }
  finally { adminSaving.value = false }
}
onBeforeUnmount(() => { searchCall?.abort(); clearTimeout(searchTimer); clearTimeout(flashTimer) })
// Search and filters are local: the whole department list is loaded at once.
const query = ref(''), enabled = ref<'' | 'on' | 'off'>(''), admin = ref<'' | 'set' | 'unset'>('')
const visibleRows = computed(() => {
  const q = query.value.trim().toLowerCase()
  return rows.value.filter(r => (!q || r.name.toLowerCase().includes(q)) &&
    (!enabled.value || (enabled.value === 'on') === r.enabled) &&
    (!admin.value || (admin.value === 'set') === r.admins.length > 0))
})
const filterGroups = computed<FilterGroup[]>(() => [
  { key: 'enabled', label: t('bankShare.filter.enabled'), type: 'single', options: [
    { value: 'on', label: t('bankAdmin.settings.departments.filterOn'), count: rows.value.filter(r => r.enabled).length },
    { value: 'off', label: t('bankAdmin.settings.departments.disabledLabel'), count: rows.value.filter(r => !r.enabled).length }] },
  { key: 'admin', label: t('bankAdmin.settings.departments.colAdmins'), type: 'single', options: [
    { value: 'set', label: t('bankAdmin.settings.departments.filterAdminSet'), count: rows.value.filter(r => r.admins.length).length },
    { value: 'unset', label: t('bankAdmin.common.notSet'), count: rows.value.filter(r => !r.admins.length).length }] },
])
const filterModel = computed<FilterModel>({
  get: () => ({ enabled: enabled.value, admin: admin.value }),
  set: v => { enabled.value = (v.enabled || '') as '' | 'on' | 'off'; admin.value = (v.admin || '') as '' | 'set' | 'unset' },
})
function clearFilters() { query.value = ''; enabled.value = ''; admin.value = '' }
defineExpose({ load, rows })
</script>

<template>
  <section class="bank-settings" aria-labelledby="bank-dept-title">
    <header class="bank-settings__head">
      <h2 id="bank-dept-title" class="bank-settings__title">{{ t('bankAdmin.settings.departments.title') }}<span v-if="!loading && !failed && rows.length" class="bank-settings__count">{{ query || enabled || admin ? visibleRows.length : rows.length }}</span></h2>
      <div v-if="rows.length || failed" class="bank-settings__actions bank-settings__tools">
        <template v-if="rows.length">
          <t-input v-model="query" class="bank-toolbar__search" clearable :placeholder="t('bankAdmin.settings.departments.searchPlaceholder')" :aria-label="t('bankAdmin.common.search')">
            <template #prefix-icon><KxzIcon name="search" /></template>
          </t-input>
          <FilterPopover v-model="filterModel" :groups="filterGroups" :defaults="{ enabled: '', admin: '' }" />
        </template>
        <t-button class="dept-add" theme="primary" @click="openName('add')"><template #icon><KxzIcon name="add" /></template>{{ t('bankAdmin.settings.departments.add') }}</t-button>
      </div>
    </header>

    <div v-if="failed && !rows.length" class="bank-state bank-state--block" role="alert">
      <span class="bank-glyph" aria-hidden="true"><KxzIcon name="error-circle" size="20px" /></span><p>{{ t('bankAdmin.common.loadFailed') }}</p>
      <t-button variant="outline" @click="load"><template #icon><KxzIcon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
    </div>
    <div v-else-if="!loading && !rows.length" class="bank-state bank-state--block dept-empty">
      <KxzIcon name="usergroup-add" size="32px" aria-hidden="true" />
      <strong>{{ t('bankAdmin.settings.departments.empty') }}</strong>
      <t-button class="dept-add" theme="primary" @click="openName('add')"><template #icon><KxzIcon name="add" /></template>{{ t('bankAdmin.settings.departments.add') }}</t-button>
    </div>
    <div v-else class="bank-table" :aria-busy="loading">
      <table class="bank-tbl">
        <thead>
          <tr>
            <th scope="col">{{ t('bankAdmin.settings.departments.colName') }}</th>
            <th scope="col" class="num">{{ t('bankAdmin.settings.departments.colMembers') }}</th>
            <th scope="col">{{ t('bankAdmin.settings.departments.colAdmins') }}</th>
            <th scope="col" class="narrow">{{ t('bankAdmin.settings.departments.colEnabled') }}</th>
            <th scope="col" class="end"><span class="visually-hidden">{{ t('bankAdmin.settings.departments.colActions') }}</span></th>
          </tr>
        </thead>
        <tbody v-if="loading && !rows.length">
          <tr v-for="n in 4" :key="n" aria-hidden="true">
            <td class="grow"><span class="app-skeleton bank-skel" style="width:120px" /></td><td class="num"><span class="app-skeleton bank-skel" style="width:24px;margin-left:auto" /></td>
            <td><span class="app-skeleton bank-skel" style="width:96px" /></td><td><span class="app-skeleton bank-skel" style="width:36px;height:20px" /></td><td />
          </tr>
        </tbody>
        <tbody v-else-if="rows.length && !visibleRows.length">
          <tr><td colspan="5"><div class="bank-state bank-state--block"><span class="bank-glyph" aria-hidden="true"><KxzIcon name="filter" size="20px" /></span><p>{{ t('bankShare.filter.empty') }}</p>
            <t-button variant="outline" @click="clearFilters">{{ t('bankShare.filter.clear') }}</t-button></div></td></tr>
        </tbody>
        <tbody v-else :class="{ 'app-stagger': !loading }">
          <tr v-for="(row, i) in visibleRows" :key="row.id" class="app-reveal-host" :class="{ 'app-flash': flashId === row.id, 'is-off': !row.enabled }" :style="{ '--i': i }">
            <td class="grow">
              <span class="dept-name"><strong>{{ row.name }}</strong>
                <StatusBadge v-if="!row.admins.length && row.enabled" tone="pending" :label="t('bankAdmin.settings.departments.noAdmin')" />
              </span>
            </td>
            <td class="num"><span class="dept-count">{{ row.member_count }}</span><span class="dept-unit">{{ t('bankAdmin.settings.departments.membersUnit') }}</span></td>
            <td class="dept-admins">
              <span v-if="row.admins.length" class="bank-chips">
                <span v-for="a in row.admins" :key="a.user_id" class="bank-chip"><PersonAvatar :name="a.name" :size="20" /><span class="dept-admin-name" :title="a.name">{{ a.name }}</span></span>
              </span>
              <button v-else type="button" class="dept-set" @click="openAdmins(row)">{{ t('bankAdmin.common.notSet') }}<KxzIcon name="add" size="12px" aria-hidden="true" /></button>
            </td>
            <td class="narrow"><div class="dept-status">
              <t-switch role="switch" :aria-checked="row.enabled"
                :aria-disabled="busyId === row.id" :tabindex="busyId === row.id ? -1 : 0"
                :value="row.enabled" size="small" :loading="busyId === row.id" :aria-label="t('bankAdmin.settings.departments.enableLabel', { name: row.name })" @change="(v: unknown) => toggleEnabled(row, v)" />
            </div></td>
            <td class="end">
              <span class="dept-actions app-reveal">
                <AppIconButton icon="user-setting" :label="t('bankAdmin.settings.departments.setAdmins')" placement="top" @click="openAdmins(row)" />
                <AppIconButton icon="edit-1" :label="t('bankAdmin.settings.departments.rename')" placement="top" @click="openName('rename', row)" />
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <t-dialog attach="body" placement="center" :visible="!!nameDialog" :header="nameDialog?.mode === 'rename' ? t('bankAdmin.settings.departments.renameTitle') : t('bankAdmin.settings.departments.addTitle')"
      width="min(var(--app-dialog-w), calc(100vw - 32px))" :confirm-btn="{ content: t('bankAdmin.common.save'), loading: nameSaving }" :cancel-btn="t('bankAdmin.common.cancel')"
      destroy-on-close @opened="nameInput?.focus()" @confirm="saveName" @close="nameDialog = null">
      <form class="bank-field" @submit.prevent="saveName">
        <span>{{ t('bankAdmin.settings.departments.nameLabel') }}</span>
        <t-input ref="nameInput" v-model="nameValue" :aria-label="t('bankAdmin.settings.departments.nameLabel')" @input="nameError = ''" :maxlength="80" :placeholder="t('bankAdmin.settings.departments.namePlaceholder')" :status="nameError ? 'error' : 'default'" :tips="nameError" @enter="saveName" />
      </form>
    </t-dialog>

    <t-dialog attach="body" placement="center" :visible="!!adminDialog" :header="adminDialog ? t('bankAdmin.settings.departments.setAdminsTitle', { name: adminDialog.name }) : ''"
      width="min(var(--app-dialog-w), calc(100vw - 32px))" :confirm-btn="{ content: t('bankAdmin.common.save'), loading: adminSaving }" :cancel-btn="t('bankAdmin.common.cancel')"
      destroy-on-close @confirm="saveAdmins" @close="adminDialog = null">
      <div class="bank-field">
        <span>{{ t('bankAdmin.settings.departments.colAdmins') }}</span>
        <t-select v-model="adminValue" :aria-label="t('bankAdmin.settings.departments.colAdmins')" :options="adminOptions" multiple filterable clearable :loading="searching" :min-collapsed-num="4"
          :placeholder="t('bankAdmin.settings.departments.adminsPlaceholder')" @search="searchUsers" />
        <small>{{ t('bankAdmin.settings.departments.adminsHint') }}</small>
      </div>
    </t-dialog>
  </section>
</template>

<style scoped src="./bankSettings.css"></style>
<style scoped>
.dept-empty { padding-block: 60px; gap: var(--app-space-4); }
.dept-empty strong { color: var(--app-ink); font-size: var(--app-text-lg); font-weight: 500; }
.dept-name{display:inline-flex;flex-wrap:wrap;align-items:center;gap:var(--app-space-2)}
.dept-name strong{font-weight:500;overflow-wrap:anywhere}
.dept-admin-name{max-width:min(15ch,36vw);overflow:hidden;text-overflow:ellipsis}
.is-off .dept-name strong{color:var(--app-ink-3)}
.dept-count{font-weight:500}
.dept-unit{margin-left:2px;color:var(--app-ink-3);font-size:var(--app-text-sm)}
.dept-set{display:inline-flex;align-items:center;gap:4px;height:24px;padding:0 var(--app-space-2);border:1px dashed var(--app-line-strong);border-radius:var(--app-radius-pill);background:transparent;color:var(--app-ink-3);font:inherit;font-size:var(--app-text-sm);cursor:pointer;transition:color var(--app-motion-fast) var(--app-ease-out),border-color var(--app-motion-fast) var(--app-ease-out)}
.dept-set:hover{color:var(--app-ink);border-color:var(--app-ink-3)}
.dept-set:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.dept-actions{--app-icon-button:32px;display:inline-flex;gap:var(--app-space-1);justify-content:flex-end;vertical-align:middle}
.visually-hidden{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
@container bank-settings (max-width:660px){
  .dept-actions{--app-icon-button:var(--app-control-h)}
  /* Stacked row: name and the enable switch on one line; count, admins and actions below. */
  .bank-tbl td.grow{flex:1 1 calc(100% - 64px);order:0}
  .bank-tbl td.narrow{order:1}
  .bank-tbl td.num{order:2}
  .bank-tbl td.dept-admins{order:3;min-width:0;flex:1}
  .bank-tbl td.end{order:4}
}

.dept-status { display: flex; gap: 8px; align-items: center; }
.dept-actions { opacity: 1; }
@container bank-settings (max-width: 660px) {
  .bank-tbl td.grow { flex-basis: 100%; }
  .bank-tbl td.narrow { margin-left: auto; }
}
</style>
