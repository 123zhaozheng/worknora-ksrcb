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
        :disabled="auditLoading" :aria-busy="auditLoading"
        :title="t('system.globalSettings.audit.refresh')"
        :aria-label="t('system.globalSettings.audit.refresh')"
        @click="reloadAuditLog"
      >
        <KxzIcon
          size="16px" :name="auditLoading ? 'loading' : 'refresh'"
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
        <div v-if="auditLoading" class="audit-skeleton" :aria-label="t('system.globalSettings.audit.loading')">
          <span v-for="line in 4" :key="line" aria-hidden="true" />
        </div>
        <EmptyState v-else icon="file-paste" :title="t('system.globalSettings.audit.empty')" />
      </div>

      <div v-else class="audit-scroll-area narrow-scrollbar" ref="auditScrollRoot">
        <div class="data-table-shell audit-table-shell">
          <table :aria-label="t('system.globalSettings.audit.tabLabel')">
            <thead>
              <tr><th v-for="column in auditColumns" :key="column" scope="col">{{ column }}</th></tr>
            </thead>
            <tbody v-for="group in auditDays" :key="group.rows[0].id">
              <tr class="audit-day"><th scope="rowgroup" colspan="5">{{ group.day }}</th></tr>
              <tr v-for="row in group.rows" :key="row.id" class="event-row" @click="openAuditDetail({ row }, $event)">
                <td :data-label="auditColumns[0]">
                  <button type="button" class="audit-time" :aria-label="formatAuditDateTime(row.created_at)"
                    @click.stop="openAuditDetail({ row })">
                    {{ formatAuditTimePart(row.created_at) || '—' }}
                    <KxzIcon name="arrow-right" size="12px" />
                  </button>
                </td>
                <td :data-label="auditColumns[1]">
                  <div class="audit-actor">
                    <span>{{ row.actor_user_id ? auditActorLabel(row.actor_user_id) : t('system.globalSettings.audit.systemActor') }}</span>
                    <span v-if="row.actor_role" class="audit-actor-role">{{ auditActorRoleLabel(row.actor_role) }}</span>
                  </div>
                </td>
                <td :data-label="auditColumns[2]">{{ formatAuditAction(row.action) }}</td>
                <td :data-label="auditColumns[3]">
                  <div class="audit-target">
                    <span v-if="auditTargetKey(row)">{{ auditTargetKey(row) }}</span>
                    <span v-if="auditTargetDiff(row)" class="audit-target-diff">{{ auditTargetDiff(row) }}</span>
                    <span v-else-if="!auditTargetKey(row)">—</span>
                  </div>
                </td>
                <td :data-label="auditColumns[4]">
                  <span class="audit-outcome" :data-tone="auditOutcomeTheme(row.outcome)">{{ auditOutcomeLabel(row.outcome) }}</span>
                </td>
              </tr>
            </tbody>
          </table>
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
      class="audit-detail-drawer bank-config-drawer"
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

const auditColumns = computed(() => ['time', 'actor', 'action', 'target', 'outcome']
  .map(key => t(`system.globalSettings.audit.columns.${key}`)))

// Group adjacent records only. A cursor boundary is not a day boundary.
const auditDays = computed(() => {
  const groups: { day: string; rows: AuditLog[] }[] = []
  for (const row of auditEntries.value) {
    const day = formatAuditDatePart(row.created_at)
    const previous = groups[groups.length - 1]
    if (previous?.day === day) previous.rows.push(row)
    else groups.push({ day, rows: [row] })
  }
  return groups
})

function formatAuditDatePart(s: string | undefined): string {
  if (!s) return '—'
  const date = new Date(s)
  if (Number.isNaN(date.getTime())) return s
  const pad = (number: number) => String(number).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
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

function openAuditDetail(context: { row: AuditLog }, event?: MouseEvent) {
  // A pointer click on a non-button cell also needs a visible return target.
  if (event?.currentTarget instanceof HTMLElement) event.currentTarget.querySelector('button')?.focus({ preventScroll: true })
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

<style scoped>
.system-audit-log {
  display: flex; flex-direction: column; min-height: 0; min-width: 0;
  font: 400 14px/22px var(--kx-font); color: var(--kx-ink); font-variant-numeric: tabular-nums;
}
.audit-page-header { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; margin-bottom: 24px; }
.audit-page-header h2 { margin: 0 0 8px; font: 600 20px/28px var(--kx-font); letter-spacing: -.25px; }
.section-description { margin: 0; color: var(--kx-sub); }
button { border: 0; background: none; font: inherit; cursor: pointer; padding: 0; color: inherit; }
button:focus-visible, summary:focus-visible { outline: 2px solid var(--kx-key); outline-offset: 2px; }
.rq-refresh {
  flex: none; width: 36px; height: 36px; border-radius: var(--app-radius-lg);
  color: var(--kx-sub); transition: background var(--app-motion-instant) var(--kx-ease);
}
.rq-refresh:enabled:hover { background: var(--kx-hover); }
.rq-refresh:disabled { opacity: .46; cursor: default; }
.audit-page-body { min-height: 0; }
.audit-page-branch--empty { display: grid; min-height: 240px; align-items: center; }
.audit-skeleton { display: grid; gap: 40px; }
.audit-skeleton span { height: 14px; border-radius: var(--app-radius-xs); background: var(--kx-side); }
.audit-scroll-area { max-height: min(640px, calc(100vh - 204px)); overflow-y: auto; overscroll-behavior: contain; }
.audit-load-sentinel { height: 1px; pointer-events: none; }
.audit-loading-more, .audit-end-hint { text-align: center; margin: 12px 0 0; color: var(--kx-note); font: 400 13px/20px var(--kx-font); }
.audit-table-shell { border: 1px solid var(--kx-line); border-radius: var(--app-radius-xl); overflow: clip; }
table { width: 100%; table-layout: fixed; border-spacing: 0; border-collapse: separate; text-align: left; }
th, td { box-sizing: border-box; overflow-wrap: anywhere; padding: 10px 16px; }
th { height: 36px; padding-block: 8px; text-align: left; font: 500 13px/20px var(--kx-font); color: var(--kx-sub); }
thead th { position: sticky; top: 0; z-index: 1; background: var(--kx-bg); }
thead th:first-child { width: 15%; }
thead th:nth-child(2) { width: 19%; }
thead th:nth-child(3) { width: 25%; }
thead th:last-child, td:last-child { width: 112px; text-align: center; }
td, .audit-day th { box-shadow: inset 0 1px var(--kx-line); }
td { height: 60px; line-height: 20px; transition: background var(--app-motion-fast) var(--kx-ease); }
.event-row { cursor: pointer; }
.event-row:is(:hover, :focus-within) td { background: var(--kx-hover); }
.audit-time { display: inline-flex; align-items: center; gap: 8px; min-height: 36px; line-height: 22px; font-variant-numeric: tabular-nums; }
.audit-time .t-icon { opacity: 0; color: var(--kx-note); transition: opacity var(--app-motion-instant) var(--kx-ease); }
.event-row:is(:hover, :focus-within) .t-icon { opacity: 1; }
.audit-actor, .audit-target { display: grid; min-width: 0; }
.audit-actor-role { color: var(--kx-sub); font-size: var(--app-text-sm); }
.audit-target { font-size: var(--app-text-sm); }
.audit-target-diff { color: var(--kx-note); }
.audit-outcome { display: inline-flex; align-items: center; gap: 6px; min-height: 22px; font: 500 12px/18px var(--kx-font); color: var(--kx-sub); }
.audit-outcome::before { content: ''; flex: none; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
.audit-outcome[data-tone=success] { color: var(--kx-ok); }
.audit-outcome[data-tone=danger] { color: var(--kx-bad); }
.audit-outcome[data-tone=warning] { color: var(--kx-warn); }
.audit-detail-fields { display: grid; gap: 14px; margin: 0; }
.audit-detail-field { display: grid; grid-template-columns: 104px minmax(0,1fr); gap: 16px; align-items: baseline; }
dt, .audit-raw-summary { color: var(--kx-sub); font: 400 13px/20px var(--kx-font); }
dd { margin: 0; overflow-wrap: anywhere; font-size: var(--app-text-base); line-height: 22px; }
.audit-raw-summary { cursor: pointer; padding-block: 8px; }
.audit-detail-json { margin: 0; padding: 12px; font-size: var(--app-text-xs); line-height: 18px; background: var(--kx-bg); border-radius: var(--app-radius-lg); white-space: pre-wrap; overflow-wrap: anywhere; }
.mono { font-family: var(--td-font-family-mono); }
@media (max-width: 1024px) {
  table, tbody, .audit-day, .audit-day th { display: block; }
  thead { display: none; }
  .audit-day th { background: var(--kx-bg); }
  .event-row { display: grid; padding: 12px 16px; gap: 4px; border-top: 1px solid var(--kx-line); }
  .event-row:is(:hover, :focus-within) { background: var(--kx-hover); }
  td, td:last-child {
    display: grid; grid-template-columns: 72px minmax(0,1fr); gap: 8px; align-items: center;
    width: auto; height: auto; padding: 0; text-align: left; box-shadow: none; justify-items: start;
  }
  td::before { content: attr(data-label); color: var(--kx-note); font-size: var(--app-text-sm); }
}
@media (max-width: 720px) {
  .audit-time, .rq-refresh { min-height: 44px; }
  .rq-refresh { width: 44px; }
  .audit-detail-field { grid-template-columns: minmax(0, 1fr); gap: 4px; }
}
</style>
