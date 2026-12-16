<template>
  <div class="system-audit-log">
    <header class="section-header audit-page-header">
      <div class="audit-page-header__title">
        <h2>{{ t('system.globalSettings.audit.tabLabel') }}</h2>
        <p class="section-description">{{ t('system.globalSettings.audit.description') }}</p>
      </div>
      <button
        type="button"
        class="rq-refresh"
        :disabled="auditLoading"
        :title="t('system.globalSettings.audit.refresh')"
        :aria-label="t('system.globalSettings.audit.refresh')"
        @click="reloadAuditLog"
      >
        <KxzIcon
          :name="auditLoading ? 'loading' : 'refresh'"
          :class="{ 'rq-refresh-spin': auditLoading }"
        />
      </button>
    </header>

    <div class="audit-page-body">
      <div v-if="auditError" class="audit-page-branch audit-page-branch--error">
        <t-alert theme="error" :message="auditError">
          <template #operation>
            <t-button size="small" @click="reloadAuditLog">
              {{ t('system.globalSettings.audit.retry') }}
            </t-button>
          </template>
        </t-alert>
      </div>

      <div v-else-if="!auditEntries.length" class="audit-page-branch audit-page-branch--empty" role="status">
        <t-loading v-if="auditLoading" :text="t('system.globalSettings.audit.loading')" />
        <EmptyState v-else icon="file-paste" :title="t('system.globalSettings.audit.empty')" />
      </div>

      <div v-else class="audit-scroll-area narrow-scrollbar" ref="auditScrollRoot">
        <div class="data-table-shell audit-table-shell">
          <t-table
            row-key="id"
            :data="auditEntries"
            :columns="auditColumns"
            size="medium"
            hover
            @row-click="openAuditDetail"
          >
            <template #created_at="{ row }">
              <button type="button" class="audit-time" @click.stop="openAuditDetail({ row })">
                <span class="audit-time-date">{{ formatAuditDatePart(row.created_at) }}</span>
                <span class="audit-time-clock">{{ formatAuditTimePart(row.created_at) }}</span>
              </button>
            </template>
            <template #actor="{ row }">
              <div class="audit-actor">
                <span class="audit-actor-name" :title="row.actor_user_id ? auditActorLabel(row.actor_user_id) : undefined">
                  {{ row.actor_user_id ? auditActorLabel(row.actor_user_id) :
                    t('system.globalSettings.audit.systemActor') }}
                </span>
                <span v-if="row.actor_role" class="audit-actor-role">
                  {{ auditActorRoleLabel(row.actor_role) }}
                </span>
              </div>
            </template>
            <template #action="{ row }">
              <span class="audit-action">{{ formatAuditAction(row.action) }}</span>
            </template>
            <template #target="{ row }">
              <div class="audit-target">
                <span v-if="auditTargetKey(row)" class="audit-target-key" :title="auditTargetKey(row)">{{ auditTargetKey(row) }}</span>
                <span v-if="auditTargetDiff(row)" class="audit-target-diff" :title="auditTargetDiff(row)">{{ auditTargetDiff(row) }}</span>
                <span v-else-if="!auditTargetKey(row)" class="audit-target-empty">—</span>
              </div>
            </template>
            <template #outcome="{ row }">
              <span class="audit-outcome" :data-tone="auditOutcomeTheme(row.outcome)">
                {{ auditOutcomeLabel(row.outcome) }}
              </span>
            </template>
          </t-table>
        </div>

        <div ref="auditLoadSentinelEl" class="audit-load-sentinel" aria-hidden="true" />

        <div v-if="auditLoading && auditEntries.length > 0" class="audit-loading-more">
          <t-loading size="small" />
          <span>{{ t('system.globalSettings.audit.loading') }}</span>
        </div>

        <p v-if="!auditHasMore && auditEntries.length > 0 && !auditLoading" class="audit-end-hint">
          {{ t('system.globalSettings.audit.end') }}
        </p>
      </div>
    </div>

    <SettingDrawer
      v-model:visible="auditDetailVisible"
      class="audit-detail-drawer"
      :title="auditDetailTitle"
      :description="auditDetailDescription"
      icon="file-paste"
      width="640px"
      :min-width="480"
      :max-width="960"
      storage-key="setting-drawer:width:system-audit-detail"
      hide-footer
    >
      <template v-if="selectedAuditEntry">
        <section class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">
            {{ t('system.globalSettings.audit.drawer.sectionSummary') }}
          </h4>
          <dl class="audit-detail-fields">
            <div
              v-for="field in auditSummaryFields(selectedAuditEntry)"
              :key="field.key"
              class="audit-detail-field"
            >
              <dt>{{ field.label }}</dt>
              <dd :title="field.value">{{ field.value }}</dd>
            </div>
          </dl>
        </section>

        <section v-if="auditIdentifierFields(selectedAuditEntry).length > 0" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">
            {{ t('system.globalSettings.audit.drawer.sectionIdentifiers') }}
          </h4>
          <dl class="audit-detail-fields">
            <div
              v-for="field in auditIdentifierFields(selectedAuditEntry)"
              :key="field.key"
              class="audit-detail-field"
            >
              <dt>{{ field.label }}</dt>
              <dd class="mono" :title="field.value">{{ field.value }}</dd>
            </div>
          </dl>
        </section>

        <section v-if="auditRequestFields(selectedAuditEntry).length > 0" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">
            {{ t('system.globalSettings.audit.drawer.sectionRequest') }}
          </h4>
          <dl class="audit-detail-fields">
            <div
              v-for="field in auditRequestFields(selectedAuditEntry)"
              :key="field.key"
              class="audit-detail-field"
            >
              <dt>{{ field.label }}</dt>
              <dd class="mono" :title="field.value">{{ field.value }}</dd>
            </div>
          </dl>
        </section>

        <details v-if="selectedAuditEntry.details" :key="selectedAuditEntry.id" class="setting-drawer__section">
          <summary class="audit-raw-summary">{{ t('system.globalSettings.audit.expanded.details') }}</summary>
          <pre class="audit-detail-json mono">{{ auditDetailsJSON(selectedAuditEntry) }}</pre>
        </details>
      </template>
    </SettingDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  listSystemAuditLog,
  type AuditAction,
  type AuditLog,
  type AuditOutcome,
} from '@/api/system'
import EmptyState from '@/components/EmptyState.vue'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import { AUDIT_ACTION_I18N_ROOTS } from '@/i18n/auditActionRegistry'
import { auditActionLabel } from '@/i18n/auditActionLabel'
import { useAuthStore } from '@/stores/auth'

interface AuditDetailField {
  key: string
  label: string
  value: string
}

const authStore = useAuthStore()
const { t, tm, te, locale } = useI18n()

const auditEntries = ref<AuditLog[]>([])
const auditLoading = ref(false)
const auditError = ref('')
const auditCursor = ref<number>(0)
const auditHasMore = ref(true)
const AUDIT_PAGE_SIZE = 50

const auditScrollRoot = ref<HTMLElement | null>(null)
const auditLoadSentinelEl = ref<HTMLElement | null>(null)
let auditScrollObserver: IntersectionObserver | null = null

const auditDetailVisible = ref(false)
const selectedAuditEntry = ref<AuditLog | null>(null)

const auditColumns = computed(() => [
  { colKey: 'created_at', title: t('system.globalSettings.audit.columns.time'), width: '16%' },
  { colKey: 'actor', title: t('system.globalSettings.audit.columns.actor'), width: '20%' },
  { colKey: 'action', title: t('system.globalSettings.audit.columns.action'), width: '19%' },
  {
    colKey: 'target',
    title: t('system.globalSettings.audit.columns.target'),
  },
  { colKey: 'outcome', title: t('system.globalSettings.audit.columns.outcome'), width: 112, minWidth: 96, align: 'center' as const },
])

function formatAuditDatePart(s: string | undefined): string {
  if (!s) return '-'
  try {
    return new Intl.DateTimeFormat(locale.value || 'zh-CN', {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    }).format(new Date(s))
  } catch {
    return s
  }
}

function formatAuditTimePart(s: string | undefined): string {
  if (!s) return ''
  try {
    return new Intl.DateTimeFormat(locale.value || 'zh-CN', {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12: false,
    }).format(new Date(s))
  } catch {
    return ''
  }
}


// Treat the wire value as untrusted: don't let it address arbitrary i18n paths.
const knownOutcomes = new Set<AuditOutcome>(['success', 'denied', 'accepted', 'failed', 'partial', 'canceled'])
function auditOutcomeKey(outcome: AuditOutcome): string | null {
  const key = 'system.globalSettings.audit.outcome.' + outcome
  return knownOutcomes.has(outcome) && te(key) ? key : null
}

function auditOutcomeLabel(outcome: AuditOutcome): string {
  return t(auditOutcomeKey(outcome) ?? 'system.globalSettings.audit.unknownOutcome')
}

function auditOutcomeTheme(o: AuditOutcome): 'success' | 'danger' | 'warning' | 'default' {
  if (o === 'denied' || o === 'failed') return 'danger'
  if (o === 'partial' || o === 'accepted') return 'warning'
  if (o === 'success') return 'success'
  return 'default'
}

function formatAuditAction(action: AuditAction): string {
  return auditActionLabel({ tm }, AUDIT_ACTION_I18N_ROOTS.systemGlobal, action)
}

function auditActorLabel(userId: string): string {
  const me = authStore.user
  if (me && me.id === userId) {
    return me.username?.trim() || me.email?.trim() || userId.slice(0, 8)
  }
  return userId.slice(0, 8)
}

function auditActorRoleLabel(role: string): string {
  const key = `system.globalSettings.audit.actorRole.${role}`
  if (te(key)) return t(key)
  return role
}

function auditDetailsObject(row: AuditLog): Record<string, unknown> | null {
  if (row.details && typeof row.details === 'object') {
    return row.details as Record<string, unknown>
  }
  return null
}

function auditTargetKey(row: AuditLog): string {
  const details = auditDetailsObject(row)
  if (row.action === 'system.setting_changed') {
    if (row.target_type === 'tenant_storage_quota') {
      return t('system.globalSettings.audit.target.bulkQuota')
    }
    if (details && typeof details.key === 'string' && details.key) return details.key
    return row.target_id || row.target_type || ''
  }
  if (
    row.action === 'system.admin_promoted'
    || row.action === 'system.admin_revoked'
    || row.action === 'system.user_password_reset'
  ) {
    if (!details) return row.target_user_id ? row.target_user_id.slice(0, 8) : ''
    const name = typeof details.target_username === 'string' ? details.target_username : ''
    const mail = typeof details.target_email === 'string' ? details.target_email : ''
    if (name && mail) return `${name} (${mail})`
    return name || mail || (row.target_user_id ? row.target_user_id.slice(0, 8) : '')
  }
  if (
    row.action === 'system.queue_task_retried'
    || row.action === 'system.queue_task_run_now'
    || row.action === 'system.queue_task_cancelled'
    || row.action === 'system.queue_task_deleted'
  ) {
    const queue = details && typeof details.queue === 'string' ? details.queue : ''
    const taskID = details && typeof details.task_id === 'string' ? details.task_id : row.target_id
    return queue && taskID ? `${queue}:${taskID}` : taskID || queue
  }
  if (row.action === 'system.queue_archived_purged') {
    const queue = details && typeof details.queue === 'string' ? details.queue : ''
    return queue || row.target_id || ''
  }
  if (row.target_user_id) return row.target_user_id.slice(0, 8)
  if (row.target_id) {
    return row.target_type ? `${row.target_type}:${row.target_id}` : row.target_id
  }
  return ''
}

function auditTargetDiff(row: AuditLog): string {
  const details = auditDetailsObject(row)
  if (!details) return ''
  if (row.action === 'system.setting_changed') {
    if (row.target_type === 'tenant_storage_quota') {
      const affected = typeof details.affected === 'number' ? details.affected : null
      const gb = typeof details.quota_gb === 'number' ? details.quota_gb : null
      if (affected !== null && gb !== null) {
        return t('system.globalSettings.audit.target.bulkQuotaDiff', {
          count: String(affected),
          gb: String(gb),
        })
      }
      return ''
    }
    return formatSettingDiff(details)
  }
  if (row.action === 'system.admin_promoted' && typeof details.idempotent === 'boolean') {
    if (details.idempotent === true) {
      return t('system.globalSettings.audit.target.promoteIdempotent')
    }
    return ''
  }
  if (row.action === 'system.admin_revoked' && typeof details.changed === 'boolean') {
    if (details.changed === false) {
      return t('system.globalSettings.audit.target.revokeNoop')
    }
    return ''
  }
  if (row.action === 'rbac.access_denied' && typeof details.required_role === 'string') {
    return t('system.globalSettings.audit.target.requiredRole', { role: details.required_role })
  }
  return ''
}

const SETTING_DIFF_MAX_LEN = 80
function settingValue(v: unknown): string {
  if (v == null) return t('system.globalSettings.audit.target.valueNull')
  if (typeof v === 'string') return v
  try {
    return JSON.stringify(v)
  } catch {
    return String(v)
  }
}

function formatSettingDiff(details: Record<string, unknown>): string {
  const truncate = (s: string): string =>
    s.length > SETTING_DIFF_MAX_LEN ? s.slice(0, SETTING_DIFF_MAX_LEN - 1) + '…' : s
  const oldStr = truncate(settingValue(details.old_value))
  const newStr = truncate(settingValue(details.new_value))
  if (oldStr === newStr) return ''
  return `${oldStr} → ${newStr}`
}

function formatAuditDateTime(s: string | undefined): string {
  if (!s) return '—'
  const date = formatAuditDatePart(s)
  const time = formatAuditTimePart(s)
  return time ? `${date} ${time}` : date
}

function auditActorDisplay(row: AuditLog): string {
  if (!row.actor_user_id) {
    return t('system.globalSettings.audit.systemActor')
  }
  const name = auditActorLabel(row.actor_user_id)
  return row.actor_role ? `${name} (${auditActorRoleLabel(row.actor_role)})` : name
}

function auditSummaryFields(row: AuditLog): AuditDetailField[] {
  const fields: AuditDetailField[] = [
    {
      key: 'time',
      label: t('system.globalSettings.audit.columns.time'),
      value: formatAuditDateTime(row.created_at),
    },
    {
      key: 'actor',
      label: t('system.globalSettings.audit.columns.actor'),
      value: auditActorDisplay(row),
    },
    {
      key: 'action',
      label: t('system.globalSettings.audit.columns.action'),
      value: formatAuditAction(row.action),
    },
    {
      key: 'outcome',
      label: t('system.globalSettings.audit.columns.outcome'),
      value: auditOutcomeLabel(row.outcome),
    },
  ]

  if (!auditOutcomeKey(row.outcome)) {
    fields.push({
      key: 'rawOutcome',
      label: t('system.globalSettings.audit.drawer.rawOutcome'),
      value: row.outcome || '—',
    })
  }

  const targetKey = auditTargetKey(row)
  if (targetKey) {
    fields.push({
      key: 'target',
      label: t('system.globalSettings.audit.columns.target'),
      value: targetKey,
    })
  }

  const details = auditDetailsObject(row)
  if (row.action === 'system.setting_changed' && details && 'old_value' in details && 'new_value' in details) {
    fields.push(
      { key: 'oldValue', label: t('system.globalSettings.audit.drawer.oldValue'), value: settingValue(details.old_value) },
      { key: 'newValue', label: t('system.globalSettings.audit.drawer.newValue'), value: settingValue(details.new_value) },
    )
    return fields
  }

  const diff = auditTargetDiff(row)
  if (diff) {
    fields.push({
      key: 'targetDiff',
      label: t('system.globalSettings.audit.drawer.targetChange'),
      value: diff,
    })
  }

  return fields
}

function auditIdentifierFields(row: AuditLog): AuditDetailField[] {
  const fields: AuditDetailField[] = []
  if (row.actor_user_id) {
    fields.push({
      key: 'actorId',
      label: t('system.globalSettings.audit.expanded.actorId'),
      value: row.actor_user_id,
    })
  }
  if (row.target_user_id) {
    fields.push({
      key: 'targetUserId',
      label: t('system.globalSettings.audit.expanded.targetUserId'),
      value: row.target_user_id,
    })
  }
  if (row.target_type) {
    fields.push({
      key: 'targetType',
      label: t('system.globalSettings.audit.expanded.targetType'),
      value: row.target_type,
    })
  }
  if (row.target_id) {
    fields.push({
      key: 'targetId',
      label: t('system.globalSettings.audit.expanded.targetId'),
      value: row.target_id,
    })
  }
  return fields
}

function auditRequestFields(row: AuditLog): AuditDetailField[] {
  const fields: AuditDetailField[] = []
  if (row.request_method) {
    fields.push({
      key: 'method',
      label: t('system.globalSettings.audit.drawer.requestMethod'),
      value: row.request_method,
    })
  }
  if (row.request_path) {
    fields.push({
      key: 'path',
      label: t('system.globalSettings.audit.columns.path'),
      value: row.request_path,
    })
  }
  return fields
}

const auditDetailTitle = computed(() =>
  selectedAuditEntry.value ? formatAuditAction(selectedAuditEntry.value.action) : '',
)

const auditDetailDescription = computed(() =>
  selectedAuditEntry.value ? formatAuditDateTime(selectedAuditEntry.value.created_at) : '',
)

function openAuditDetail(context: { row: AuditLog }) {
  selectedAuditEntry.value = context.row
  auditDetailVisible.value = true
}

function auditDetailsJSON(row: AuditLog): string {
  if (row.details === null || row.details === undefined) return '{}'
  if (typeof row.details === 'string') return row.details
  try {
    return JSON.stringify(row.details, null, 2)
  } catch {
    return String(row.details)
  }
}

async function loadAuditLog(reset: boolean) {
  if (auditLoading.value) return
  if (!reset && !auditHasMore.value) return

  auditLoading.value = true
  auditError.value = ''
  try {
    const resp = await listSystemAuditLog({
      after_id: reset ? undefined : auditCursor.value || undefined,
      limit: AUDIT_PAGE_SIZE,
    })
    if (resp.success) {
      const rows = resp.data || []
      auditEntries.value = reset ? rows : [...auditEntries.value, ...rows]
      auditCursor.value = resp.next_cursor || 0
      auditHasMore.value = !!resp.next_cursor && rows.length > 0
    } else {
      auditError.value = resp.message || t('system.globalSettings.audit.errors.generic')
    }
  } catch (err: any) {
    const status = err?.status
    if (status === 403) {
      auditError.value = t('system.globalSettings.audit.forbidden')
    } else {
      auditError.value = err?.message || t('system.globalSettings.audit.errors.generic')
    }
  } finally {
    auditLoading.value = false
  }
}

function detachAuditInfiniteScroll() {
  auditScrollObserver?.disconnect()
  auditScrollObserver = null
}

function attachAuditInfiniteScroll() {
  detachAuditInfiniteScroll()
  const root = auditScrollRoot.value
  const sentinel = auditLoadSentinelEl.value
  if (!root || !sentinel) return

  auditScrollObserver = new IntersectionObserver(
    (entries) => {
      const hitBottom = entries.some((e) => e.isIntersecting)
      if (!hitBottom || !auditHasMore.value || auditLoading.value) return
      void loadAuditLog(false)
    },
    { root, rootMargin: '100px 0px', threshold: 0 },
  )
  auditScrollObserver.observe(sentinel)
}

function reloadAuditLog() {
  auditCursor.value = 0
  auditHasMore.value = true
  void loadAuditLog(true)
}

watch(
  () => [auditEntries.value.length, auditError.value],
  async () => {
    await nextTick()
    if (auditError.value) {
      detachAuditInfiniteScroll()
      return
    }
    attachAuditInfiniteScroll()
  },
  { flush: 'post' },
)

onMounted(async () => {
  await loadAuditLog(true)
  await nextTick()
  attachAuditInfiniteScroll()
})

onUnmounted(() => {
  detachAuditInfiniteScroll()
})
</script>

<style lang="less" scoped>
@import (reference) '@/components/css/settings-section.less';

.system-audit-log {
  width: 100%;
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.section-header {
  .settings-section-header();
}

.audit-page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.audit-page-header h2 {
  margin: 0 0 8px;
  font-size: var(--app-page-title);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.rq-refresh {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  width: 32px;
  height: 32px;
  padding: 0;
  border: none;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-placeholder);
  cursor: pointer;
  transition: color var(--app-motion-base) cubic-bezier(0.16, 1, 0.3, 1), background var(--app-motion-base) cubic-bezier(0.16, 1, 0.3, 1);

  :deep(.t-icon) {
    font-size: var(--app-text-sm);
  }

  &:hover:not(:disabled) {
    color: var(--td-brand-color);
    background: var(--td-bg-color-secondarycontainer);
  }

  &:focus-visible {
    outline: 2px solid var(--app-focus-border);
    outline-offset: 2px;
  }
  &:active:not(:disabled) {
    background: var(--td-bg-color-secondarycontainer);
  }

  &:disabled {
    cursor: default;
    opacity: 0.7;
  }
}

.rq-refresh-spin {
  animation: wk-spin 0.8s linear infinite;
}

.audit-page-body {
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.audit-page-branch {
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.audit-page-branch--error {
  justify-content: flex-start;
}

.audit-page-branch--empty {
  justify-content: center;
  align-items: center;
  flex: none;
  padding-top: var(--app-space-6);
  min-height: 140px;
}

.audit-scroll-area {
  flex: 1 1 auto;
  min-height: 0;
  max-height: calc(100vh - 260px);
  overflow-y: auto;
  overscroll-behavior: contain;
}

.audit-load-sentinel {
  height: 1px;
  width: 100%;
  pointer-events: none;
}

.audit-loading-more {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 12px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.audit-end-hint {
  text-align: center;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-disabled);
  padding: 8px 0 14px;
  margin: 0;
}

.audit-time {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  padding: 0;
  border: 0;
  background: none;
  font: inherit;
  line-height: 1.3;
  text-align: start;
  cursor: pointer;

  &:focus-visible {
    outline: 2px solid var(--app-focus-border);
    outline-offset: 2px;
  }
  .audit-time-date {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-secondary);
  }

  .audit-time-clock {
    font-size: var(--app-text-md);
    font-weight: 500;
    color: var(--td-text-color-primary);
    font-variant-numeric: tabular-nums;
  }
}

.audit-actor {
  display: flex;
  flex-direction: column;
  gap: 2px;
  line-height: 1.3;
  min-width: 0;

  .audit-actor-name {
    font-size: var(--app-text-md);
    font-weight: 500;
    color: var(--td-text-color-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .audit-actor-role {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-secondary);
  }
}

.audit-target {
  display: flex;
  flex-direction: column;
  gap: 4px;
  line-height: 1.35;
  min-width: 0;
  padding: 2px 0;

  .audit-target-key {
    font-size: var(--app-text-md);
    font-weight: 500;
    color: var(--td-text-color-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--td-font-family-mono);
  }

  .audit-target-diff {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-secondary);
    font-family: var(--td-font-family-mono);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    line-height: 1.4;
  }

  .audit-target-empty {
    color: var(--td-text-color-placeholder);
  }
}

.audit-detail-fields {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin: 0;
}

.audit-detail-field {
  display: grid;
  grid-template-columns: 88px minmax(0, 1fr);
  gap: 12px;
  align-items: baseline;
  margin: 0;

  dt {
    margin: 0;
    color: var(--td-text-color-placeholder);
    font-size: var(--app-text-sm);
    line-height: 1.45;
    white-space: nowrap;
  }

  dd {
    margin: 0;
    color: var(--td-text-color-primary);
    font-size: var(--app-text-md);
    line-height: 1.55;
    word-break: break-all;
  }
}

.audit-raw-summary {
  color: var(--app-ink-2);
  padding-block: var(--app-space-2);
  cursor: pointer;
  font-size: var(--app-text-sm);
  &:focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: 2px; }
}

.audit-detail-json {
  margin: 0;
  padding: 12px 14px;
  font-size: var(--app-text-sm);
  line-height: 1.55;
  color: var(--td-text-color-primary);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  white-space: pre-wrap;
  word-break: break-all;
  max-height: min(420px, 50vh);
  overflow: auto;
}

.mono {
  font-family: var(--td-font-family-mono);
}

.data-table-shell {
  overflow-x: auto;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--td-component-stroke);
  background-color: var(--td-bg-color-container);

  &:deep(thead th) {
    font-weight: 600;
    font-size: var(--app-text-md);
    background-color: var(--td-bg-color-secondarycontainer) !important;
  }

  &:deep(.t-table td),
  &:deep(.t-table th) {
    padding: 8px 12px;
    height: 40px;
    box-sizing: border-box;
    overflow-wrap: anywhere;
    vertical-align: middle;
  }
}

.audit-table-shell {
  &:deep(thead th) {
    position: sticky;
    top: 0;
    z-index: 2;
    box-shadow: inset 0 -1px 0 var(--td-component-stroke);
  }

  &:deep(.t-table tbody tr) {
    cursor: pointer;
  }

  &:deep(.t-table tbody tr:hover > td) {
    background-color: var(--td-bg-color-container-hover);
  }
}

.audit-action {
  display: inline-block;
  padding: 2px 8px;
  border-radius: var(--app-radius-xs);
  background: var(--app-sidebar);
  color: var(--app-ink-2);
  font-size: var(--app-text-xs);
}
.audit-outcome {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  min-height: 22px;
  padding: 0 8px;
  border-radius: var(--app-radius-pill);
  background: var(--app-sidebar);
  color: var(--app-ink-2);
  font-size: var(--app-text-xs);
  line-height: 1.5;
  max-width: 100%;
  box-sizing: border-box;
  overflow-wrap: anywhere;
}
.audit-outcome::before { flex: none; width: 6px; height: 6px; border-radius: 50%; background: currentColor; content: ""; }
.audit-outcome[data-tone="success"] { color: var(--app-ink); background: var(--app-sidebar); }
.audit-outcome[data-tone="danger"] { color: var(--app-status-danger); background: var(--app-status-danger-bg); }
.audit-outcome[data-tone="warning"] { color: var(--app-status-pending); background: var(--app-status-pending-bg); }
.audit-table-shell :deep(table) { width: 100%; table-layout: fixed; }
.system-audit-log { container: audit-log / inline-size; }
@container audit-log (max-width: 640px) {
  .audit-table-shell :deep(thead), .audit-table-shell :deep(colgroup) { display: none; }
  .audit-table-shell :deep(table), .audit-table-shell :deep(tbody) { display: block; }
  .audit-table-shell :deep(tbody tr) {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(96px, auto);
    align-items: center;
    gap: 8px;
    padding: 12px;
    border-bottom: 1px solid var(--app-line);
  }
  .audit-table-shell :deep(.t-table td) { min-width: 0; height: auto; padding: 0; border-bottom: 0; text-align: left; }
  .audit-table-shell :deep(td:nth-child(2)) { text-align: end; }
  .audit-table-shell :deep(td:nth-child(4)) { grid-column: 1 / -1; grid-row: 3; }
  .audit-table-shell :deep(td:nth-child(5)) { grid-column: 2; grid-row: 2; text-align: end; }
  .audit-time { min-height: 44px; justify-content: center; }
  .rq-refresh { width: 44px; height: 44px; }
}
</style>
