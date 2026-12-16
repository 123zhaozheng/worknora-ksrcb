<script setup lang="ts">
// 组织与部门 (contract §3.8): departments, their administrators and enablement.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { bankSpace, type AdminDepartment, type Person } from '@/api/bankSpace'
import { errorText, httpStatus } from '../../approvals/format'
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
  } catch (e) {
    nameError.value = httpStatus(e) === 409
      ? '名称已存在或记录已变更，请核对后重试。'
      : errorText(e, t('bankAdmin.common.actionFailed'))
    if (httpStatus(e) === 409) void load()
  }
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
    width: 'min(400px, calc(100vw - 32px))', header: row.name, body: t('bankAdmin.settings.departments.disableConfirm'), theme: 'warning',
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
const adminOptions = computed(() => found.value
  .filter(o => !adminValue.value.includes(o.value))
  .map(o => ({ value: o.value, label: o.hint ? `${o.label}（${o.hint}）` : o.label })))
function addAdmin(id: unknown) {
  if (typeof id === 'string' && known.value.has(id) && !adminValue.value.includes(id) && adminValue.value.length < 50) {
    adminValue.value.push(id)
  }
}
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
  if (!row || adminSaving.value || adminValue.value.length > 50) return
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
  <section class="bank-settings directory dept" aria-labelledby="bank-dept-title">
    <header class="bank-settings__head">
      <h2 id="bank-dept-title" class="bank-settings__title">{{ t('bankAdmin.settings.departments.title') }}<span v-if="!loading && !failed && rows.length" class="bank-settings__count">{{ query || enabled || admin ? visibleRows.length : rows.length }}</span></h2>
      <div v-if="rows.length || failed" class="bank-settings__actions bank-settings__tools">
        <template v-if="rows.length">
          <t-input v-model="query" class="bank-toolbar__search" clearable :placeholder="t('bankAdmin.settings.departments.searchPlaceholder')" :aria-label="t('bankAdmin.common.search')">
            <template #prefix-icon><KxzIcon name="search" /></template>
          </t-input>
          <FilterPopover variant="directory" v-model="filterModel" :groups="filterGroups" :defaults="{ enabled: '', admin: '' }" />
        </template>
        <t-button class="dept-add" theme="primary" @click="openName('add')"><template #icon><KxzIcon name="add" /></template>{{ t('bankAdmin.settings.departments.add') }}</t-button>
      </div>
    </header>

    <div v-if="failed && !rows.length" class="bank-state bank-state--block" role="alert">
      <span class="bank-glyph" aria-hidden="true"><KxzIcon name="error-circle" size="20px" /></span><p>{{ t('bankAdmin.common.loadFailed') }}</p>
      <t-button variant="outline" @click="load"><template #icon><KxzIcon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
    </div>
    <div v-else-if="!loading && !rows.length" class="bank-state bank-state--block dept-empty">
      <span class="bank-glyph" aria-hidden="true"><KxzIcon name="usergroup-add" size="24px" /></span>
      <strong>{{ t('bankAdmin.settings.departments.empty') }}</strong>
      <t-button class="dept-add" theme="primary" @click="openName('add')"><template #icon><KxzIcon name="add" /></template>{{ t('bankAdmin.settings.departments.add') }}</t-button>
    </div>
    <div v-else class="bank-table" :aria-busy="loading">
      <table class="bank-tbl">
        <colgroup><col class="dept-col-name" /><col class="dept-col-count" /><col /><col class="dept-col-enabled" /><col class="dept-col-actions" /></colgroup>
        <thead>
          <tr>
            <th scope="col">{{ t('bankAdmin.settings.departments.colName') }}</th>
            <th scope="col" class="num">在职成员</th>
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
              <strong class="dept-name">{{ row.name }}</strong>
            </td>
            <td class="num"><span class="dept-count">{{ row.member_count }}</span><span class="dept-unit">{{ t('bankAdmin.settings.departments.membersUnit') }}</span></td>
            <td class="dept-admins">
              <span v-if="row.admins.length" class="bank-chips">
                <span v-for="a in row.admins" :key="a.user_id" class="dept-admin"><PersonAvatar :name="a.name" :size="20" /><span tabindex="0" :title="a.name">{{ a.name }}</span></span>
              </span>
              <span v-else-if="row.enabled" class="directory-status is-pending">由系统管理员审批</span>
              <span v-else class="bank-muted">{{ t('bankAdmin.common.notSet') }}</span>
            </td>
            <td class="narrow"><div class="dept-status">
              <t-switch role="switch" :aria-checked="row.enabled" :disabled="busyId === row.id"
                :aria-disabled="busyId === row.id" :tabindex="busyId === row.id ? -1 : 0"
                :value="row.enabled" size="small" :loading="busyId === row.id" :aria-label="t('bankAdmin.settings.departments.enableLabel', { name: row.name })" @change="(v: unknown) => toggleEnabled(row, v)" />
              <span v-if="!row.enabled" class="bank-muted">{{ t('bankAdmin.settings.departments.disabledLabel') }}</span>
            </div></td>
            <td class="end">
              <span class="dept-actions">
                <t-button size="small" variant="text" :aria-label="t('bankAdmin.settings.departments.setAdminsTitle', { name: row.name })"
                  @click="openAdmins(row)">{{ t('bankAdmin.settings.departments.setAdmins') }}</t-button>
                <AppIconButton icon="edit-1" size="16px" :delay="400" :label="t('bankAdmin.settings.departments.rename') + '：' + row.name" placement="top" @click="openName('rename', row)" />
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <t-dialog attach="body" placement="center" dialog-class-name="bank-directory-dialog" :visible="!!nameDialog" :header="nameDialog?.mode === 'rename' ? t('bankAdmin.settings.departments.renameTitle') : t('bankAdmin.settings.departments.addTitle')"
      width="min(560px, calc(100vw - 32px))" :confirm-btn="{ content: t('bankAdmin.common.save'), loading: nameSaving }" :cancel-btn="t('bankAdmin.common.cancel')"
      destroy-on-close @opened="nameInput?.focus()" @confirm="saveName" @close="nameDialog = null">
      <form class="bank-field name-field" @submit.prevent="saveName">
        <span>{{ t('bankAdmin.settings.departments.nameLabel') }}</span>
        <t-input ref="nameInput" v-model="nameValue" :aria-label="t('bankAdmin.settings.departments.nameLabel')" @input="nameError = ''" :maxlength="80" :placeholder="t('bankAdmin.settings.departments.namePlaceholder')" :status="nameError ? 'error' : 'default'" :tips="nameError" @enter="saveName" />
      </form>
    </t-dialog>

    <t-dialog attach="body" placement="center" dialog-class-name="bank-directory-dialog" :visible="!!adminDialog" :header="adminDialog ? t('bankAdmin.settings.departments.setAdminsTitle', { name: adminDialog.name }) : ''"
      width="min(560px, calc(100vw - 32px))" :confirm-btn="{ content: t('bankAdmin.common.save'), loading: adminSaving }" :cancel-btn="t('bankAdmin.common.cancel')"
      destroy-on-close @confirm="saveAdmins" @close="adminDialog = null">
      <div class="bank-field">
        <span>{{ t('bankAdmin.settings.departments.colAdmins') }}</span>
        <t-select :value="''" :aria-label="t('bankAdmin.settings.departments.colAdmins')" :options="adminOptions"
          filterable :disabled="adminSaving || adminValue.length >= 50" :loading="searching" :popup-props="{ overlayInnerStyle: { maxHeight: '280px' } }"
          :placeholder="t('bankAdmin.settings.departments.adminsPlaceholder')" @search="searchUsers" @change="addAdmin" />
        <small>保存会替换当前部门的管理员名单。<span class="dept-limit">{{ adminValue.length }} / 50</span></small>
        <ul v-if="adminValue.length" class="dept-selected">
          <li v-for="(id, index) in adminValue" :key="id">
            <PersonAvatar :size="28" :name="known.get(id)?.label || ''" />
            <span>{{ known.get(id)?.label }} <small v-if="known.get(id)?.hint">{{ known.get(id)?.hint }}</small></span>
            <AppIconButton icon="close" size="16px" :label="'移除：' + known.get(id)?.label" :disabled="adminSaving" @click="adminValue.splice(index, 1)" />
          </li>
        </ul>
        <small v-else-if="adminDialog?.enabled" class="directory-status is-pending">未设置管理员，审批将由系统管理员承接。</small>
      </div>
    </t-dialog>
  </section>
</template>

<style scoped src="./bankSettings.css"></style>
<style scoped src="./directory.css"></style>
<style scoped>
.dept-name { font-weight: 550; overflow-wrap: anywhere; }
.dept-count { font-variant-numeric: tabular-nums; }
.dept-unit { margin-left: 4px; color: var(--kx-sub); font-size: var(--app-text-sm); }
.dept-admin { display: inline-flex; align-items: center; gap: 6px; min-height: 24px; font: 400 var(--app-text-sm)/20px var(--kx-font); }
.dept-admins .bank-chips { gap: 4px 12px; }
.dept-admins span { overflow-wrap: anywhere; }
.dept-status, .dept-actions { display: inline-flex; align-items: center; gap: 8px; vertical-align: middle; }
.dept-actions, .dept-selected { --app-icon-button: 36px; }
.dept-actions :deep(.t-button) { height: 32px; padding: 0 8px; color: var(--kx-sub); font-size: var(--app-text-sm); }
.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
.bank-field { gap: 8px; }
.name-field { min-height: 82px; align-content: start; }
.dept-limit { float: right; font: 400 var(--app-text-xs)/18px var(--kx-font); font-variant-numeric: tabular-nums; }
.dept-selected { max-height: 264px; overflow: auto; list-style: none; margin: 0; padding: 0; }
.dept-selected li { display: flex; gap: 8px; align-items: center; min-height: 44px; border-bottom: 1px solid var(--kx-line); }
.dept-selected li > span:nth-child(2) { flex: 1; overflow-wrap: anywhere; }
@container bank-settings (min-width: 661px) {
  .dept-admins .directory-status { white-space: nowrap; }
  .dept-col-name { width: calc((100% - 420px) * .4); }
  .dept-col-count { width: 116px; }
  .dept-col-enabled { width: 132px; }
  .dept-col-actions { width: 172px; }
}
@container bank-settings (max-width: 660px) {
  .bank-tbl td.narrow { margin-left: auto; }
  .bank-tbl td.dept-admins { min-width: 0; flex: 1; }
  .bank-tbl td.end { flex-basis: 100%; }
}
</style>
