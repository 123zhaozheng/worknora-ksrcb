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
      width: 'min(432px, calc(100vw - 32px))',
      dialogClassName: 'rule-discard',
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
      <section class="rule-group">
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
            <span class="bank-row__control"><t-select v-model="draft.approver_rule" :options="ruleOptions" :disabled="saving" class="reg-select-wide" :popup-props="{ overlayClassName: 'reg-options' }" aria-labelledby="rs-rule" /></span>
          </div>
          <div class="bank-row">
            <span class="bank-row__text"><span id="rs-escalate" class="bank-row__title">{{ t('bankAdmin.settings.registration.escalate') }}</span><span class="bank-row__desc">{{ t('bankAdmin.settings.registration.escalateDesc') }}</span></span>
            <span class="bank-row__control"><t-select v-model="draft.escalate_after_days" :options="escalateOptions" :disabled="saving || draft.approver_rule === 'system_admin_only'" class="reg-select-wide" :popup-props="{ overlayClassName: 'reg-options' }" aria-labelledby="rs-escalate" /></span>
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
      </section>

      <section class="rule-group">
        <h3 class="bank-group-title">{{ t('bankAdmin.settings.registration.panelSharing') }}</h3>
        <div class="bank-group">
          <div class="rule-fixed">
            <div class="bank-row">
              <span class="bank-row__text"><span class="bank-row__title">{{ t('bankAdmin.settings.registration.shareDepartment') }}</span></span>
              <span class="bank-row__control bank-row__value"><KxzIcon name="usergroup" size="14px" aria-hidden="true" />{{ t('bankAdmin.settings.registration.shareDepartmentValue') }}</span>
            </div>
            <div class="bank-row">
              <span class="bank-row__text"><span class="bank-row__title">{{ t('bankAdmin.settings.registration.sharePlaza') }}</span></span>
              <span class="bank-row__control bank-row__value"><KxzIcon name="user-safety" size="14px" aria-hidden="true" />{{ t('bankAdmin.settings.registration.sharePlazaValue') }}</span>
            </div>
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
      </section>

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
.settings-registration .bank-settings__head { margin-bottom: 24px; }
.reg-body::-webkit-scrollbar { width: 5px; }
.reg-body::-webkit-scrollbar-thumb { background: var(--kx-edge); border-radius: var(--app-radius-segment); }
.rule-group {
  display: grid;
  grid-template-columns: 144px minmax(0, 1fr);
  gap: 16px;
  border-top: 1px solid var(--kx-line);
  padding-top: 6px;
}
.rule-group + .rule-group { margin-top: 16px; }
.rule-group h3 {
  margin: 0;
  padding-top: 14px;
  font: 600 var(--app-text-label)/24px var(--kx-font);
  color: var(--kx-jade);
}
.rule-group .bank-group { border: none; border-radius: 0; }
.rule-group .bank-row { padding: 8px 0; gap: 16px; min-height: 52px; }
.rule-group .bank-row__desc { line-height: 20px; }
.rule-group :deep(.t-switch[role=switch]) { --switch-time: var(--app-motion-fast); }
.rule-group :deep(.t-switch[role=switch]:not(.t-is-checked)) { background: var(--kx-edge); }
.rule-group :deep(.t-switch[role=switch]::after) { inset: -8px -2px -8px -4px; }
.reg-departments-link { min-height: 36px; font-size: var(--app-text-sm); }
.rule-fixed {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  padding: 8px 0;
}
.rule-fixed .bank-row {
  display: grid;
  gap: 6px;
  justify-content: start;
  padding: 12px 16px;
  border: 0;
  border-radius: var(--app-radius-inset);
  background: var(--kx-bg);
}
.rule-fixed .bank-row__value {
  background: none;
  padding: 0;
  gap: 8px;
  font-size: var(--app-text-sm);
  line-height: 20px;
  max-width: 100%;
  justify-content: flex-start;
}
.reg-select-wide, .reg-seg { width: 280px; max-width: 100%; }
.reg-select-wide :deep(.t-input) { padding-inline: 10px; height: 36px; }
.reg-seg {
  display: flex;
  box-sizing: border-box;
  height: 36px;
  padding: 2px;
  gap: 2px;
  border-radius: var(--app-radius-lg);
  background: var(--kx-side);
}
.reg-seg :deep(.t-radio-group__bg-block) { display: none; }
.reg-seg :deep(.t-radio-button) {
  min-width: 0;
  flex: 1;
  justify-content: center;
  height: 100%;
  margin: 0;
  border-radius: var(--app-radius-segment);
  color: var(--kx-sub);
  transition: background-color var(--app-motion-fast) var(--kx-ease), color var(--app-motion-instant) var(--kx-ease);
}
.reg-seg :deep(.t-radio-button:hover) { color: var(--kx-ink); }
.reg-seg :deep(.t-radio-button.t-is-checked) {
  color: var(--kx-ink);
  font-weight: 500;
  background: var(--kx-paper);
  box-shadow: 0 1px 2px #1619160d;
}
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
@media (min-width: 1080px) and (max-height: 800px) {
  .settings-registration .bank-settings__head { margin-bottom: 16px; }
  .rule-group { padding-top: 4px; }
  .rule-group + .rule-group { margin-top: 12px; }
}
@media (max-width: 1140px) {
  .rule-group { grid-template-columns: minmax(0, 1fr); gap: 8px; }
}
@media (max-width: 960px) {
  .rule-group .bank-row:not(.bank-row--inline) { flex-direction: column; align-items: stretch; gap: 6px; }
  .rule-group .bank-row__control { max-width: 100%; justify-content: flex-start; }
  .reg-select-wide, .reg-seg { width: 100%; }
  .bank-savebar__text { flex: 1; }
}
@media (max-width: 720px), (pointer: coarse) {
  .reg-departments-link { min-width: 44px; min-height: 44px; }
  .rule-group :deep(.t-switch[role=switch]::after) { inset: -12px -2px -12px -6px; }
  .reg-select-wide :deep(.t-input), .reg-seg, .bank-savebar :deep(.t-button) { min-height: 44px; }
  .bank-savebar { padding-block: 10px; }
}
@media (max-width: 720px) {
  .rule-fixed { grid-template-columns: 1fr; gap: 8px; }
}
</style>
<style>
.reg-options .t-popup__content { border: 1px solid var(--kx-line); padding: 4px; border-radius: var(--app-radius-inset); }
.reg-options .t-select__list { padding: 0; }
.reg-options .t-select-option { height: 36px; margin: 0; }
</style>
