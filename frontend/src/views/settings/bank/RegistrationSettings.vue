<script setup lang="ts">
// 注册与审批 (contract §3.8 settings). Explicit save; nothing applies until 保存更改.
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { bankSpace, type AdminDepartment, type BankSettings } from '@/api/bankSpace'
import { errorText } from '../../approvals/format'

const { t } = useI18n()
const ESCALATE = [0, 1, 2, 3, 5, 7] as const
const LEVELS = ['search_only', 'read', 'download'] as const
const original = ref<BankSettings | null>(null)
const draft = reactive<BankSettings>({
  registration_requires_approval: true, approver_rule: 'department_first', escalate_after_days: 3,
  plaza_max_level: 'read', plaza_watermark: true, department_default_level: 'read',
})
const departments = ref<AdminDepartment[] | null>(null)
const loading = ref(true), failed = ref(false), saving = ref(false)
let call: AbortController | undefined

const dirty = computed(() => !!original.value && (Object.keys(draft) as (keyof BankSettings)[]).some(k => draft[k] !== original.value![k]))
const ruleOptions = computed(() => [
  { value: 'department_first', label: t('bankAdmin.settings.registration.ruleDepartmentFirst') },
  { value: 'system_admin_only', label: t('bankAdmin.settings.registration.ruleSystemOnly') },
])
const escalateOptions = computed(() => ESCALATE.map(n => ({ value: n, label: n ? t('bankAdmin.settings.registration.escalateDays', { n }) : t('bankAdmin.settings.registration.escalateNever') })))
const enabledDepartments = computed(() => (departments.value ?? []).filter(d => d.enabled))
const withoutAdmin = computed(() => enabledDepartments.value.filter(d => !d.admins.length))
const departmentAdminSummary = computed(() => {
  if (withoutAdmin.value.length) {
    return t('bankAdmin.settings.registration.adminsMissing', { names: withoutAdmin.value.map(d => d.name).join('、') })
  }
  return enabledDepartments.value.length ? t('bankAdmin.settings.registration.adminsAllSet') : '尚无在用部门'
})
const departmentAdminAction = computed(() => enabledDepartments.value.length
  ? t('bankAdmin.settings.departments.setAdmins')
  : `前往${t('bankAdmin.settings.navDepartments')}`)

function adopt(s: BankSettings) { original.value = { ...s }; Object.assign(draft, s) }
async function load() {
  call?.abort(); const c = call = new AbortController()
  loading.value = true; failed.value = false
  try {
    const [s, d] = await Promise.all([bankSpace.admin.settings(c.signal), bankSpace.admin.departments(c.signal).catch(() => null)])
    if (c.signal.aborted) return
    adopt(s); departments.value = d
  } catch { if (!c.signal.aborted) failed.value = true }
  finally { if (!c.signal.aborted) loading.value = false }
}
onMounted(load)
onBeforeUnmount(() => call?.abort())

async function save() {
  if (!dirty.value || saving.value) return
  saving.value = true
  try {
    const next = await bankSpace.admin.saveSettings({ ...draft })
    adopt(next ?? { ...draft })
    MessagePlugin.success(t('bankAdmin.settings.registration.savedToast'))
  } catch (e) { MessagePlugin.error(errorText(e, t('bankAdmin.common.actionFailed'))) }
  finally { saving.value = false }
}
function reset() { if (original.value) Object.assign(draft, original.value) }
function openDepartments() { window.dispatchEvent(new CustomEvent('settings-nav', { detail: { section: 'bank-departments' } })) }
let pendingLeave: Promise<boolean> | undefined
function confirmLeave() {
  if (saving.value) return false
  if (!dirty.value) return true
  if (pendingLeave) return pendingLeave
  pendingLeave = new Promise<boolean>(resolve => {
    const dialog = DialogPlugin.confirm({
      header: t('common.unsavedChanges.title'), body: t('common.unsavedChanges.body'), theme: 'warning',
      confirmBtn: { content: t('common.unsavedChanges.discard'), theme: 'danger' },
      cancelBtn: t('common.unsavedChanges.keepEditing'),
      onConfirm: () => finish(true),
      onClose: () => finish(false),
    })
    function finish(leave: boolean) {
      pendingLeave = undefined
      resolve(leave)
      dialog.destroy()
    }
  })
  return pendingLeave
}
defineExpose({ dirty, saving, save, reset, load, confirmLeave })
</script>

<template>
  <section class="bank-settings settings-registration" aria-labelledby="bank-reg-title">
    <header class="bank-settings__head">
      <h2 id="bank-reg-title" class="bank-settings__title">{{ t('bankAdmin.settings.registration.title') }}</h2>
    </header>

    <div v-if="loading && !original" class="bank-group" role="status" :aria-label="t('bankAdmin.common.loading')">
      <div v-for="n in 4" :key="n" class="bank-row"><span class="bank-row__text"><span class="app-skeleton bank-skel" style="width:160px" /><span class="app-skeleton bank-skel" style="width:260px;margin-top:8px" /></span><span class="app-skeleton bank-skel" style="width:120px;height:28px" /></div>
    </div>
    <div v-else-if="failed && !original" class="bank-state bank-state--block" role="alert">
      <span class="bank-glyph" aria-hidden="true"><KxzIcon name="error-circle" size="20px" /></span><p>{{ t('bankAdmin.common.loadFailed') }}</p>
      <t-button variant="outline" @click="load"><template #icon><KxzIcon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
    </div>

    <div v-else-if="original" class="reg-body">
      <h3 class="bank-group-title">{{ t('bankAdmin.settings.registration.panelRegistration') }}</h3>
      <div class="bank-group">
        <div class="bank-row bank-row--inline">
          <span class="bank-row__text"><span id="rs-approval" class="bank-row__title">{{ t('bankAdmin.settings.registration.requireApproval') }}</span><span class="bank-row__desc">{{ t('bankAdmin.settings.registration.requireApprovalDesc') }}</span></span>
          <span class="bank-row__control"><t-switch v-model="draft.registration_requires_approval" role="switch"
            :aria-checked="draft.registration_requires_approval" :disabled="saving" :aria-disabled="saving"
            :tabindex="saving ? -1 : 0" aria-labelledby="rs-approval" /></span>
        </div>
        <div class="bank-row">
          <span class="bank-row__text"><span id="rs-rule" class="bank-row__title">{{ t('bankAdmin.settings.registration.approverRule') }}</span></span>
          <span class="bank-row__control"><t-select v-model="draft.approver_rule" :options="ruleOptions" :disabled="saving" class="reg-select-wide" aria-labelledby="rs-rule" /></span>
        </div>
        <div class="bank-row">
          <span class="bank-row__text"><span id="rs-escalate" class="bank-row__title">{{ t('bankAdmin.settings.registration.escalate') }}</span><span class="bank-row__desc">{{ t('bankAdmin.settings.registration.escalateDesc') }}</span></span>
          <span class="bank-row__control"><t-select v-model="draft.escalate_after_days" :options="escalateOptions" :disabled="saving || draft.approver_rule === 'system_admin_only'" class="reg-select-wide" aria-labelledby="rs-escalate" /></span>
        </div>
        <div v-if="departments && draft.approver_rule === 'department_first'" class="bank-row">
          <span class="bank-row__text"><span class="bank-row__title">{{ t('bankAdmin.settings.registration.admins') }}</span>
            <span class="bank-row__desc">{{ departmentAdminSummary }}</span></span>
          <span class="bank-row__control">
            <span v-if="withoutAdmin.length" class="bank-warn">{{ t('bankAdmin.settings.departments.noAdmin') }}</span>
            <t-button class="reg-departments-link" variant="outline" size="small" :disabled="saving" @click="openDepartments">{{ departmentAdminAction }}<template #suffix><KxzIcon name="chevron-right" /></template></t-button>
          </span>
        </div>
      </div>

      <h3 class="bank-group-title">{{ t('bankAdmin.settings.registration.panelSharing') }}</h3>
      <div class="bank-group">
        <div class="bank-row">
          <span class="bank-row__text"><span class="bank-row__title">{{ t('bankAdmin.settings.registration.shareDepartment') }}</span></span>
          <span class="bank-row__control bank-row__value"><KxzIcon name="usergroup" size="14px" aria-hidden="true" />{{ t('bankAdmin.settings.registration.shareDepartmentValue') }}</span>
        </div>
        <div class="bank-row">
          <span class="bank-row__text"><span class="bank-row__title">{{ t('bankAdmin.settings.registration.sharePlaza') }}</span></span>
          <span class="bank-row__control bank-row__value"><KxzIcon name="user-safety" size="14px" aria-hidden="true" />{{ t('bankAdmin.settings.registration.sharePlazaValue') }}</span>
        </div>
        <div class="bank-row">
          <span class="bank-row__text"><span id="rs-plaza-max" class="bank-row__title">{{ t('bankAdmin.settings.registration.plazaMax') }}</span></span>
          <span class="bank-row__control">
            <t-radio-group v-model="draft.plaza_max_level" :disabled="saving" variant="default-filled" class="reg-seg" aria-labelledby="rs-plaza-max">
              <t-radio-button v-for="l in LEVELS" :key="l" :value="l">{{ t(`bankSpace.level.${l}`) }}</t-radio-button>
            </t-radio-group>
          </span>
        </div>
        <div class="bank-row bank-row--inline">
          <span class="bank-row__text"><span id="rs-plaza-wm" class="bank-row__title">{{ t('bankAdmin.settings.registration.plazaWatermark') }}</span></span>
          <span class="bank-row__control"><t-switch v-model="draft.plaza_watermark" role="switch"
            :aria-checked="draft.plaza_watermark" :disabled="saving" :aria-disabled="saving"
            :tabindex="saving ? -1 : 0" aria-labelledby="rs-plaza-wm" /></span>
        </div>
        <div class="bank-row">
          <span class="bank-row__text"><span id="rs-dept-level" class="bank-row__title">{{ t('bankAdmin.settings.registration.departmentDefault') }}</span><span class="bank-row__desc">{{ t('bankAdmin.settings.registration.departmentDefaultDesc') }}</span></span>
          <span class="bank-row__control">
            <t-radio-group v-model="draft.department_default_level" :disabled="saving" variant="default-filled" class="reg-seg" aria-labelledby="rs-dept-level">
              <t-radio-button v-for="l in LEVELS" :key="l" :value="l">{{ t(`bankSpace.level.${l}`) }}</t-radio-button>
            </t-radio-group>
          </span>
        </div>
      </div>

    </div>
    <div v-if="original && dirty" class="bank-savebar" role="region" :aria-label="t('bankAdmin.settings.registration.unsaved')">
        <span class="bank-savebar__text"><span class="bank-savebar__dot" aria-hidden="true" />{{ t('bankAdmin.settings.registration.unsaved') }}</span>
        <t-button variant="text" :disabled="saving" @click="reset">{{ t('bankAdmin.common.cancel') }}</t-button>
        <t-button theme="primary" :loading="saving" @click="save">{{ t('bankAdmin.common.saveChanges') }}</t-button>
    </div>
  </section>
</template>

<style scoped src="./bankSettings.css"></style>
<style scoped>
.settings-registration {
  display: grid;
  height: 100%;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: auto minmax(0, 1fr) auto;
}
.reg-body {
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 0 2px var(--app-space-3);
  scroll-padding-block: var(--app-space-3);
}
.reg-body .bank-group-title:not(:first-of-type) { margin-top: var(--app-space-5); }
.reg-body .bank-row { padding-block: var(--app-space-2); }
.reg-select-wide{width:280px}
/* Selects and segmented controls share one 280px column so their right and left edges line up. */
.reg-seg{display:flex;width:280px;max-width:100%;border-radius:var(--app-radius-md);background:var(--app-sidebar)}
.reg-seg :deep(.t-radio-group__bg-block){border-radius:var(--app-radius-md);background:var(--app-surface)}
.reg-seg :deep(.t-radio-button){flex:1;justify-content:center;border-radius:var(--app-radius-md)}
.reg-seg :deep(.t-radio-button.t-is-checked){color:var(--app-ink);font-weight:500}
.bank-savebar {
  box-sizing: border-box;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  min-height: 64px;
  padding-block: var(--app-space-2);
  border-top: 1px solid var(--app-line);
}
.bank-savebar__text {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-right: auto;
  color: var(--app-ink-2);
  font-size: var(--app-text-md);
}
.bank-savebar__dot {
  width: 6px;
  height: 6px;
  border-radius: var(--app-radius-pill);
  background: var(--app-status-pending);
}
@container bank-settings (max-width: 660px) {
  .reg-select-wide, .reg-seg { width: 100%; }
  .bank-savebar__text { flex: 1; }
}
@media (max-width: 720px), (pointer: coarse) {
  .reg-departments-link { min-width: 44px; min-height: 44px; }
  .bank-savebar :deep(.t-button) { min-height: 44px; }
}
.reg-seg :deep(.t-radio-button) { min-width: 0; }
.reg-seg :deep(.t-radio-group__bg-block) { transition: none; }
</style>
