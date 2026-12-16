<script setup lang="ts">
// 成员与角色 (contract §3.8 members): department reassignment, roles at a glance, activation.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin, type PageInfo } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { bankSpace, type AdminDepartment, type AdminMember } from '@/api/bankSpace'
import { errorText, formatDateTime, httpStatus } from '../../approvals/format'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import PersonAvatar from '../../approvals/PersonAvatar.vue'
import FilterPopover, { type FilterGroup, type FilterModel } from '@/components/bank/FilterPopover.vue'

const { t } = useI18n()
const auth = useAuthStore()
const selfId = computed(() => String(auth.currentUserId ?? ''))
const rows = ref<AdminMember[]>([]), total = ref(0)
const page = ref(1), pageSize = ref(20)
const query = ref(''), debounced = ref(''), department = ref('')
const departments = ref<AdminDepartment[]>([])
const loading = ref(true), failed = ref(false), busyId = ref('')
let call: AbortController | undefined, timer: ReturnType<typeof setTimeout> | undefined
const actionsLocked = computed(() => loading.value || failed.value)
const canPage = computed(() => !actionsLocked.value && total.value > pageSize.value)

// Role and status narrow the loaded page in the browser; department goes to the server.
type Role = 'system' | 'department' | 'member'
const roles = ref<string[]>([]), status = ref<'' | 'active' | 'inactive'>('')
const roleOf = (r: AdminMember): Role[] => {
  const out: Role[] = []
  if (r.is_system_admin) out.push('system')
  if (r.is_department_admin) out.push('department')
  return out.length ? out : ['member']
}
const visibleRows = computed(() => rows.value.filter(r =>
  (!roles.value.length || roleOf(r).some(x => roles.value.includes(x))) &&
  (!status.value || (status.value === 'active') === r.active)))
const filterGroups = computed<FilterGroup[]>(() => [
  { key: 'department', label: t('bankShare.filter.department'), type: 'select', placeholder: t('bankAdmin.settings.members.allDepartments'),
    options: departments.value.map(d => ({ value: d.id, label: d.name })) },
  { key: 'role', label: t('bankShare.filter.role') + '（本页）', type: 'multi',
    options: (['system', 'department', 'member'] as Role[]).map(r => ({ value: r, label: t(`bankAdmin.settings.members.role${r[0].toUpperCase()}${r.slice(1)}`) })) },
  { key: 'status', label: t('bankShare.filter.status') + '（本页）', type: 'single',
    options: [{ value: 'active', label: t('bankAdmin.settings.members.statusActive') }, { value: 'inactive', label: t('bankAdmin.settings.members.statusInactive') }] },
])
const filterModel = computed<FilterModel>({
  get: () => ({ department: department.value, role: roles.value, status: status.value }),
  set: v => { department.value = String(v.department || ''); roles.value = (v.role as string[]) || []; status.value = (v.status || '') as '' | 'active' | 'inactive' },
})
const filtering = computed(() => !!(query.value || department.value || roles.value.length || status.value))
function clearFilters() { query.value = ''; department.value = ''; roles.value = []; status.value = '' }
function moveOptions(row: AdminMember) {
  return departments.value.filter(d => d.enabled || d.id === row.department?.id).map(d => ({ value: d.id, label: d.name }))
}
const flashId = ref('')
let flashTimer: ReturnType<typeof setTimeout> | undefined

async function load() {
  clearTimeout(timer)
  timer = undefined
  const nextQuery = query.value.trim()
  if (nextQuery !== debounced.value) page.value = 1
  debounced.value = nextQuery
  call?.abort(); const c = call = new AbortController()
  loading.value = true; failed.value = false
  try {
    const res = await bankSpace.admin.members({ q: debounced.value || undefined, department_id: department.value || undefined, page: page.value, page_size: pageSize.value }, c.signal)
    if (c.signal.aborted) return
    rows.value = res.items; total.value = res.total
  } catch { if (!c.signal.aborted) failed.value = true }
  finally { if (!c.signal.aborted) loading.value = false }
}
async function loadDepartments() {
  try { departments.value = await bankSpace.admin.departments() } catch { departments.value = [] }
}
watch(query, () => {
  clearTimeout(timer)
  call?.abort()
  failed.value = false
  loading.value = true
  timer = setTimeout(load, 300)
})
watch(department, () => { page.value = 1; void load() })
onMounted(() => { void loadDepartments(); void load() })
onBeforeUnmount(() => { call?.abort(); clearTimeout(timer); clearTimeout(flashTimer) })
function onPage(info: PageInfo) {
  if (actionsLocked.value) return
  page.value = info.current; pageSize.value = info.pageSize; void load()
}
const day = (iso: string) => formatDateTime(iso).slice(0, 10)

function replaceRow(next: AdminMember | null | undefined) {
  if (next && typeof next === 'object' && 'user_id' in next) {
    rows.value = rows.value.map(r => r.user_id === next.user_id ? next : r)
    clearTimeout(flashTimer); flashId.value = next.user_id; flashTimer = setTimeout(() => { flashId.value = '' }, 900)
  } else void load()
}
async function update(row: AdminMember, body: { department_id?: string; active?: boolean }, done: string) {
  if (actionsLocked.value || !rows.value.some(member => member.user_id === row.user_id)) return
  busyId.value = row.user_id
  try { replaceRow(await bankSpace.admin.updateMember(row.user_id, body)); MessagePlugin.success(done) }
  catch (e) {
    const s = httpStatus(e)
    if (s === 409) { MessagePlugin.warning(t('bankAdmin.common.conflict')); void load() }
    else MessagePlugin.error(s === 403 ? t('bankAdmin.common.denied') : errorText(e, t('bankAdmin.common.actionFailed')))
  } finally { busyId.value = '' }
}
function move(row: AdminMember, value: unknown) {
  if (actionsLocked.value) return
  const id = String(value || '')
  if (!id || id === row.department?.id) return
  void update(row, { department_id: id }, t('bankAdmin.settings.members.moved'))
}
function toggleActive(row: AdminMember, value: unknown) {
  if (actionsLocked.value) return
  if (value) { void update(row, { active: true }, t('bankAdmin.settings.members.activated')); return }
  if (row.user_id === selfId.value) { MessagePlugin.warning(t('bankAdmin.settings.members.self')); return }
  const dialog = DialogPlugin.confirm({
    header: row.name, body: t('bankAdmin.settings.members.deactivateConfirm'), theme: 'warning',
    confirmBtn: t('bankAdmin.common.disable'), cancelBtn: t('bankAdmin.common.cancel'),
    onConfirm: () => { dialog.destroy(); void update(row, { active: false }, t('bankAdmin.settings.members.deactivated')) },
    onClose: () => dialog.destroy(),
  })
}
defineExpose({ load, rows })
</script>

<template>
  <section class="bank-settings" aria-labelledby="bank-member-title">
    <header class="bank-settings__head">
      <h2 id="bank-member-title" class="bank-settings__title">{{ t('bankAdmin.settings.members.title') }}
        <template v-if="!actionsLocked">
          <span v-if="roles.length || status" class="bank-settings__count">本页筛选 {{ visibleRows.length }} / {{ rows.length }}</span>
          <span v-else class="bank-settings__count" :aria-label="t('bankAdmin.settings.members.total', { n: total })">{{ total }}</span>
        </template>
      </h2>
      <div class="bank-settings__actions bank-settings__tools">
        <t-input v-model="query" class="bank-toolbar__search" clearable :placeholder="t('bankAdmin.settings.members.searchPlaceholder')" :aria-label="t('bankAdmin.common.search')">
          <template #prefix-icon><KxzIcon name="search" /></template>
        </t-input>
        <FilterPopover v-model="filterModel" :groups="filterGroups" :defaults="{ department: '', role: [], status: '' }" />
      </div>
    </header>

    <div v-if="failed" class="bank-state bank-state--block" role="alert">
      <span class="bank-glyph" aria-hidden="true"><KxzIcon name="error-circle" size="20px" /></span><p>{{ t('bankAdmin.common.loadFailed') }}</p>
      <t-button variant="outline" @click="load"><template #icon><KxzIcon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
    </div>
    <div v-else class="bank-table" :aria-busy="loading">
      <table class="bank-tbl">
        <thead>
          <tr>
            <th scope="col">{{ t('bankAdmin.settings.members.colName') }}</th>
            <th scope="col">{{ t('bankAdmin.settings.members.colDepartment') }}</th>
            <th scope="col">{{ t('bankAdmin.settings.members.colRole') }}</th>
            <th scope="col" class="narrow">{{ t('bankAdmin.settings.members.colActive') }}</th>
            <th scope="col" class="num">{{ t('bankAdmin.settings.members.colCreated') }}</th>
          </tr>
        </thead>
        <tbody v-if="loading">
          <tr v-for="n in 6" :key="n" aria-hidden="true">
            <td class="grow"><span class="member"><span class="app-skeleton" style="width:28px;height:28px;border-radius:var(--app-radius-pill)" /><span class="member__text"><span class="app-skeleton bank-skel" style="width:72px" /><span class="app-skeleton bank-skel" style="width:140px;margin-top:6px" /></span></span></td>
            <td><span class="app-skeleton bank-skel" style="width:96px" /></td><td><span class="app-skeleton bank-skel" style="width:56px" /></td>
            <td><span class="app-skeleton bank-skel" style="width:36px;height:20px" /></td><td class="num"><span class="app-skeleton bank-skel" style="width:76px;margin-left:auto" /></td>
          </tr>
        </tbody>
        <tbody v-else-if="!visibleRows.length">
          <tr><td colspan="5"><div class="bank-state bank-state--block"><span class="bank-glyph" aria-hidden="true"><KxzIcon name="user-search" size="20px" /></span><p>{{ t('bankAdmin.settings.members.empty') }}</p>
            <t-button v-if="filtering" variant="outline" @click="clearFilters">{{ t('bankAdmin.approvals.clearFilters') }}</t-button></div></td></tr>
        </tbody>
        <tbody v-else>
          <tr v-for="row in visibleRows" :key="row.user_id" :class="{ 'app-flash': flashId === row.user_id, 'is-off': !row.active }">
            <td class="grow">
              <span class="member">
                <PersonAvatar :name="row.name" :size="28" />
                <span class="member__text"><strong>{{ row.name }}<span v-if="row.user_id === selfId" class="member__self">{{ t('bankAdmin.settings.members.you') }}</span></strong><small>{{ row.email }}</small></span>
              </span>
            </td>
            <td class="member-dept">
              <t-select :value="row.department?.id" :options="moveOptions(row)" size="small" :placeholder="t('bankAdmin.settings.members.noDepartment')"
                :disabled="actionsLocked || busyId === row.user_id" :aria-label="t('bankAdmin.settings.members.colDepartment') + '：' + row.name" @change="(v: unknown) => move(row, v)" />
            </td>
            <td>
              <span class="bank-chips">
                <span v-if="row.is_system_admin" class="bank-role is-strong">{{ t('bankAdmin.settings.members.roleSystem') }}</span>
                <span v-if="row.is_department_admin" class="bank-role">{{ t('bankAdmin.settings.members.roleDepartment') }}</span>
                <span v-if="!row.is_system_admin && !row.is_department_admin" class="bank-muted">{{ t('bankAdmin.settings.members.roleMember') }}</span>
              </span>
            </td>
            <td class="narrow">
              <div class="member-status">
                <t-tooltip v-if="row.user_id === selfId && row.active" :content="t('bankAdmin.settings.members.self')" placement="top">
                  <span class="member-active" tabindex="0" :aria-label="'在职，' + t('bankAdmin.settings.members.self')">
                    <StatusBadge tone="ok" label="在职" />
                  </span>
                </t-tooltip>
                <t-switch v-else role="switch" :aria-checked="row.active"
                  :disabled="actionsLocked || busyId === row.user_id"
                  :aria-disabled="actionsLocked || busyId === row.user_id" :tabindex="actionsLocked || busyId === row.user_id ? -1 : 0"
                  :value="row.active" size="small" :loading="busyId === row.user_id"
                  :aria-label="t('bankAdmin.settings.members.activeLabel', { name: row.name })" @change="(v: unknown) => toggleActive(row, v)" />
              </div>
            </td>
            <td class="num member-created"><time class="bank-muted" :datetime="row.created_at" :title="formatDateTime(row.created_at)">{{ day(row.created_at) }}</time></td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-if="canPage" class="member-pager">
      <t-pagination :current="page" :page-size="pageSize" :total="total" size="small" :show-jumper="false" :page-size-options="[20, 50, 100]" @change="onPage" />
    </div>
  </section>
</template>

<style scoped src="./bankSettings.css"></style>
<style scoped>
.member{display:flex;align-items:center;gap:var(--app-space-3);min-width:0}
.member__text{display:grid;min-width:0}
.member__text strong{display:inline-flex;align-items:center;gap:6px;font-weight:500;line-height:20px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.member__text small{color:var(--app-ink-3);font-size:var(--app-text-sm);line-height:18px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.member__self{padding:0 6px;border-radius:var(--app-radius-xs);background:var(--app-selected);color:var(--app-ink-2);font-size:var(--app-text-xs);font-weight:500;line-height:18px}
.is-off .member__text strong,.is-off .member__text small{color:var(--app-ink-3)}
.member-dept{min-width:140px}
.member-dept :deep(.t-select__wrap){max-width:min(200px,100%)}
.member-active{display:inline-flex;vertical-align:middle;border-radius:var(--app-radius-pill)}
.member-active[tabindex]{cursor:help}
.member-active:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.member-pager{display:flex;justify-content:flex-end;margin-top:var(--app-space-3)}
@container bank-settings (max-width:660px){
  .member-dept{min-width:0}
  /* Stacked row: name on top; department, role and the active switch below, switch at the far right. */
  .bank-tbl td.narrow{order:3;margin-left:auto}
  .bank-tbl td.member-created{order:4}
}

.member-status { display: flex; align-items: center; gap: 8px; }
.member__self { background: var(--app-sidebar); }
.member__text strong { min-width: 0; flex-wrap: wrap; white-space: normal; overflow-wrap: anywhere; }
.member__text small { overflow-wrap: anywhere; white-space: normal; }
</style>
