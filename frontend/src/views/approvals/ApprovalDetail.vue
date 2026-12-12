<script setup lang="ts">
// Right-hand pane of the approval center: one request, its timeline and the decision area.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import {
  GRANT_LEVELS, atLeast, bankSpace,
  type ApprovalDetail, type ApprovalKind, type GrantLevel, type RegistrationDetail, type RequestStatus, type ShareRequest,
} from '@/api/bankSpace'
import { KIND_ICON, errorText, formatDateTime, httpStatus, stepStatus, type TimelineItem } from './format'
import ApprovalTimeline from './ApprovalTimeline.vue'
import StatusPill from './StatusPill.vue'

const props = defineProps<{ kind: ApprovalKind; id: string; canDecide: boolean; meId?: string }>()
const emit = defineEmits<{ changed: [status?: RequestStatus]; back: [] }>()
const { t } = useI18n()

const detail = ref<ApprovalDetail | null>(null)
const loading = ref(false), problem = ref<'' | 'missing' | 'failed'>(''), busy = ref<'' | 'approve' | 'reject' | 'withdraw'>('')
const comment = ref(''), level = ref<GrantLevel>('read'), watermark = ref(false), commentError = ref('')
let call: AbortController | undefined

const share = computed(() => detail.value && detail.value.kind !== 'registration' ? detail.value as ShareRequest : null)
const reg = computed(() => detail.value?.kind === 'registration' ? detail.value as RegistrationDetail : null)
const heading = computed(() => ({
  registration: t('bankAdmin.approvals.headRegistration'),
  department_share: t('bankAdmin.approvals.headDepartment'),
  plaza_publish: t('bankAdmin.approvals.headPlaza'),
})[props.kind])
const levelOptions = computed(() => {
  const requested = share.value?.level
  return GRANT_LEVELS.filter(l => requested && atLeast(requested, l)).map(l => ({ value: l, label: t(`bankSpace.level.${l}`) }))
})
const pending = computed(() => detail.value?.status === 'pending')
const decidable = computed(() => props.canDecide && pending.value)
const withdrawable = computed(() => !!share.value && pending.value && !!props.meId && share.value.applicant.user_id === props.meId)
const targetText = computed(() => {
  const s = share.value
  if (!s) return ''
  if (s.kind === 'plaza_publish') return t('bankAdmin.approvals.targetPlaza')
  const name = s.target.department_name || '—'
  return typeof s.target.member_count === 'number' ? t('bankAdmin.approvals.targetMembers', { name, count: s.target.member_count }) : name
})
const approverNames = computed(() => {
  const a = detail.value?.approver
  if (!a) return ''
  return a.names?.length ? a.names.join('、') : t(`bankSpace.approver.${a.kind}`)
})
const title = computed(() => reg.value?.username ?? share.value?.kb.name ?? '')
const steps = computed<TimelineItem[]>(() => (detail.value?.timeline ?? []).map(s => ({
  title: s.label,
  content: [s.actor_name, formatDateTime(s.at)].filter(Boolean).join(' · '),
  status: stepStatus(s.state),
})))

function resetForm(d: ApprovalDetail | null) {
  comment.value = ''; commentError.value = ''
  if (d && d.kind !== 'registration') { level.value = d.level; watermark.value = d.watermark }
}
async function load() {
  call?.abort(); const c = call = new AbortController()
  loading.value = true; problem.value = ''
  try {
    const d = await bankSpace.approval(props.kind, props.id, c.signal)
    if (c.signal.aborted) return
    detail.value = d; resetForm(d)
  } catch (e) {
    if (c.signal.aborted) return
    const s = httpStatus(e)
    problem.value = s === 404 || s === 403 ? 'missing' : 'failed'
    detail.value = null
  } finally { if (!c.signal.aborted) loading.value = false }
}
watch(() => [props.kind, props.id], () => { detail.value = null; void load() }, { immediate: true })
onBeforeUnmount(() => call?.abort())

async function run(kind: 'approve' | 'reject' | 'withdraw', action: () => Promise<ApprovalDetail>, done: string) {
  if (busy.value) return
  busy.value = kind
  try {
    const next = await action()
    if (next && typeof next === 'object' && 'kind' in next) { detail.value = next; resetForm(next) } else await load()
    MessagePlugin.success(done)
    emit('changed', detail.value?.status)
  } catch (e) {
    const s = httpStatus(e)
    if (s === 409 || s === 404) { MessagePlugin.warning(t('bankAdmin.common.conflict')); await load(); emit('changed') }
    else if (s === 403) MessagePlugin.error(t('bankAdmin.common.denied'))
    else MessagePlugin.error(errorText(e, t('bankAdmin.common.actionFailed')))
  } finally { busy.value = '' }
}
function approve() {
  const s = share.value
  const body = s
    ? { comment: comment.value.trim() || undefined, level: level.value, watermark: watermark.value || s.watermark, allow_download: atLeast(level.value, 'download') }
    : { comment: comment.value.trim() || undefined }
  void run('approve', () => bankSpace.approve(props.kind, props.id, body), t('bankAdmin.approvals.approved'))
}
function reject() {
  const text = comment.value.trim()
  if (!text) { commentError.value = t('bankAdmin.approvals.rejectNeedsComment'); return }
  void run('reject', () => bankSpace.reject(props.kind, props.id, text), t('bankAdmin.approvals.rejected'))
}
function withdraw() {
  void run('withdraw', () => bankSpace.withdrawRequest(props.id), t('bankAdmin.approvals.withdrawn'))
}
watch(comment, () => { if (comment.value.trim()) commentError.value = '' })
defineExpose({ reload: load })
</script>

<template>
  <section class="approval-detail" :aria-busy="loading" aria-labelledby="approval-detail-title">
    <div class="approval-detail__content">
      <t-button class="approval-detail__back" variant="text" @click="emit('back')"><template #icon><t-icon name="chevron-left" /></template>{{ t('bankAdmin.approvals.back') }}</t-button>

      <div v-if="loading && !detail" class="approval-detail__skeleton" role="status" :aria-label="t('bankAdmin.common.loading')">
        <span class="app-skeleton" style="width:22%;height:14px" /><span class="app-skeleton" style="width:48%;height:24px" />
        <span class="app-skeleton" style="width:100%;height:120px" /><span class="app-skeleton" style="width:60%;height:14px" /><span class="app-skeleton" style="width:40%;height:14px" />
      </div>
      <div v-else-if="problem" class="approval-detail__state" role="alert">
        <span class="approval-detail__glyph" aria-hidden="true"><t-icon :name="problem === 'missing' ? 'search-error' : 'error-circle'" size="20px" /></span>
        <p>{{ problem === 'missing' ? t('bankAdmin.approvals.notFound') : t('bankAdmin.approvals.detailFailed') }}</p>
        <t-button v-if="problem === 'failed'" variant="outline" @click="load"><template #icon><t-icon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
      </div>

      <template v-else-if="detail">
        <header class="approval-detail__head">
          <div class="approval-detail__eyebrow">
            <span class="approval-detail__kind"><t-icon :name="KIND_ICON[detail.kind]" size="14px" aria-hidden="true" />{{ heading }}</span>
            <StatusPill :status="detail.status" />
            <span v-if="detail.escalated && pending" class="approval-detail__esc">{{ t('bankAdmin.approvals.escalated') }}</span>
          </div>
          <h2 id="approval-detail-title">{{ title || heading }}</h2>
          <p class="approval-detail__sub">
            <template v-if="pending">{{ t('bankAdmin.approvals.waitingFor', { names: approverNames }) }}</template>
            <template v-else-if="share?.decided_by_name && share.decided_at">{{ t('bankAdmin.approvals.decidedBy', { name: share.decided_by_name, at: formatDateTime(share.decided_at) }) }}</template>
            <template v-else-if="detail.decided_at">{{ formatDateTime(detail.decided_at) }}</template>
          </p>
        </header>

        <dl v-if="reg" class="approval-grid">
          <div><dt>{{ t('bankAdmin.approvals.name') }}</dt><dd>{{ reg.username }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.email') }}</dt><dd>{{ reg.email }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.department') }}</dt><dd>{{ reg.department?.name || '—' }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.createdAt') }}</dt><dd class="num">{{ formatDateTime(reg.created_at) }}</dd></div>
        </dl>
        <dl v-else-if="share" class="approval-grid">
          <div><dt>{{ t('bankAdmin.approvals.library') }}</dt><dd>{{ share.kb.name }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.documents') }}</dt><dd class="num">{{ t('bankAdmin.approvals.documentsValue', { count: share.kb.document_count }) }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.applicant') }}</dt><dd>{{ share.applicant.name }}<span v-if="share.applicant.department_name" class="muted"> · {{ share.applicant.department_name }}</span></dd></div>
          <div><dt>{{ t('bankAdmin.approvals.target') }}</dt><dd>{{ targetText }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.level') }}</dt><dd><AccessLevelTag :level="share.level" exact hint /></dd></div>
          <div v-if="share.decided_level && share.decided_level !== share.level"><dt>{{ t('bankAdmin.approvals.decidedLevel') }}</dt><dd><AccessLevelTag :level="share.decided_level" exact hint /></dd></div>
          <div><dt>{{ t('bankAdmin.approvals.watermark') }}</dt><dd>{{ share.watermark ? t('bankAdmin.approvals.on') : t('bankAdmin.approvals.off') }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.reshare') }}</dt><dd>{{ share.reshare ? t('bankAdmin.approvals.allowed') : t('bankAdmin.approvals.notAllowed') }}</dd></div>
          <div v-if="share.category"><dt>{{ t('bankAdmin.approvals.category') }}</dt><dd>{{ share.category }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.createdAt') }}</dt><dd class="num">{{ formatDateTime(share.created_at) }}</dd></div>
          <div v-if="share.note" class="wide"><dt>{{ t('bankAdmin.approvals.note') }}</dt><dd class="pre">{{ share.note }}</dd></div>
        </dl>
        <p v-if="reg && decidable" class="approval-detail__note"><t-icon name="info-circle" size="14px" aria-hidden="true" />{{ t('bankAdmin.approvals.registrationNote') }}</p>

        <div v-if="detail.comment" class="approval-comment">
          <span>{{ t('bankAdmin.approvals.commentResult') }}</span><p class="pre">{{ detail.comment }}</p>
        </div>

        <template v-if="steps.length">
          <h3 class="approval-detail__section">{{ t('bankAdmin.approvals.timeline') }}</h3>
          <ApprovalTimeline :steps="steps" />
        </template>
      </template>
    </div>

    <form v-if="detail && decidable" class="approval-decide" @submit.prevent="approve">
      <label class="approval-field">
        <span class="visually-hidden">{{ t('bankAdmin.approvals.commentLabel') }}</span>
        <t-textarea v-model="comment" :placeholder="t('bankAdmin.approvals.commentPlaceholder')" :autosize="{ minRows: 2, maxRows: 5 }" :maxlength="500" :status="commentError ? 'error' : 'default'" :tips="commentError" />
      </label>
      <div class="approval-decide__bar">
        <div v-if="share" class="approval-adjust">
          <label class="approval-inline">
            <span>{{ t('bankAdmin.approvals.adjustLevel') }}</span>
            <t-select v-model="level" :options="levelOptions" size="small" :popup-props="{ overlayInnerStyle: { minWidth: '160px' } }" />
          </label>
          <t-tooltip :content="t('bankAdmin.approvals.adjustHint')"><t-icon name="help-circle" size="14px" class="approval-help" :aria-label="t('bankAdmin.approvals.adjustHint')" /></t-tooltip>
          <span class="approval-inline">
            <span id="approval-watermark">{{ t('bankAdmin.approvals.forceWatermark') }}</span>
            <t-tooltip :content="t('bankAdmin.approvals.forceWatermarkHint')" :disabled="!share.watermark">
              <t-switch v-model="watermark" size="small" :disabled="share.watermark" aria-labelledby="approval-watermark" />
            </t-tooltip>
          </span>
        </div>
        <div class="approval-actions">
          <t-button theme="danger" variant="text" :loading="busy === 'reject'" :disabled="!!busy" @click="reject">{{ t('bankAdmin.approvals.reject') }}</t-button>
          <t-button theme="primary" type="submit" :loading="busy === 'approve'" :disabled="!!busy"><template #icon><t-icon name="check" /></template>{{ t('bankAdmin.approvals.approve') }}</t-button>
        </div>
      </div>
    </form>
    <div v-else-if="detail && withdrawable" class="approval-decide approval-decide--plain">
      <t-popconfirm :content="t('bankAdmin.approvals.withdrawConfirm')" @confirm="withdraw">
        <t-button variant="outline" :loading="busy === 'withdraw'"><template #icon><t-icon name="rollback" /></template>{{ t('bankAdmin.approvals.withdraw') }}</t-button>
      </t-popconfirm>
    </div>
  </section>
</template>

<style scoped>
.approval-detail{box-sizing:border-box;flex:1;display:flex;flex-direction:column;min-width:0;min-height:100%;color:var(--app-ink);container-type:inline-size}
.approval-detail__content{padding:var(--app-space-4) var(--app-space-5);min-width:0}
.approval-detail__back{display:none;margin:calc(-1 * var(--app-space-2)) 0 var(--app-space-3) calc(-1 * var(--app-space-2))}
.approval-detail__head{margin-bottom:var(--app-space-3)}
.approval-detail__eyebrow{display:flex;flex-wrap:wrap;align-items:center;gap:var(--app-space-2);margin-bottom:var(--app-space-2)}
.approval-detail__kind{display:inline-flex;align-items:center;gap:6px;color:var(--app-ink-2);font-size:var(--app-text-sm);font-weight:500}
.approval-detail__esc{color:var(--app-status-pending);font-size:var(--app-text-sm);font-weight:500}
h2{margin:0;font-size:var(--app-text-3xl);font-weight:600;line-height:1.35;letter-spacing:-.005em;overflow-wrap:anywhere}
.approval-detail__sub{margin:var(--app-space-1) 0 0;color:var(--app-ink-2);font-size:var(--app-text-base);min-height:20px}
.approval-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,262px),1fr));column-gap:var(--app-space-4);margin:0;border-top:1px solid var(--app-line)}
.approval-grid>div{display:flex;align-items:baseline;gap:var(--app-space-2);min-height:34px;padding:var(--app-space-1) 0;box-sizing:border-box;border-bottom:1px solid var(--app-line)}
.approval-grid .wide{grid-column:1 / -1}
dt{flex:none;width:72px;color:var(--app-ink-3);font-size:var(--app-text-md)}
dd{flex:1;min-width:0;margin:0;overflow-wrap:anywhere;line-height:22px}
.num{font-variant-numeric:tabular-nums}
.muted{color:var(--app-ink-3)}
.pre{white-space:pre-wrap}
.approval-detail__note{display:flex;align-items:center;gap:6px;margin:var(--app-space-3) 0 0;color:var(--app-ink-2);font-size:var(--app-text-sm)}
.approval-comment{margin-top:var(--app-space-5);padding:var(--app-space-3) var(--app-space-4);border-left:2px solid var(--app-line-strong);background:var(--app-sidebar);border-radius:0 var(--app-radius-md) var(--app-radius-md) 0}
.approval-comment span{color:var(--app-ink-3);font-size:var(--app-text-sm)}
.approval-comment p{margin:var(--app-space-1) 0 0;line-height:22px}
.approval-detail__section{margin:var(--app-space-4) 0 var(--app-space-2);font-size:var(--app-text-base);font-weight:600;color:var(--app-ink)}
.approval-decide{position:sticky;bottom:0;z-index:1;margin-top:auto;display:grid;gap:var(--app-space-2);padding:var(--app-space-3) var(--app-space-5);border-top:1px solid var(--app-line);background:var(--app-surface)}
@keyframes approval-decide-in{from{opacity:0;transform:translateY(8px)}to{opacity:1;transform:none}}
.approval-decide--plain{display:flex;align-items:center;justify-content:flex-end;gap:var(--app-space-3)}
.approval-decide__bar{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:var(--app-space-3)}
.approval-field{display:grid;min-width:0}
.visually-hidden{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.approval-adjust{display:flex;flex-wrap:wrap;align-items:center;gap:var(--app-space-2) var(--app-space-4);color:var(--app-ink-2);font-size:var(--app-text-md)}
.approval-inline{display:inline-flex;align-items:center;gap:var(--app-space-2)}
.approval-inline :deep(.t-select__wrap){width:120px}
.approval-help{margin-left:calc(-1 * var(--app-space-3));color:var(--app-ink-3);cursor:help}
.approval-actions{display:flex;justify-content:flex-end;gap:var(--app-space-2);margin-left:auto}
.approval-detail__skeleton{display:grid;gap:var(--app-space-4)}
.approval-detail__skeleton span{display:block}
.approval-detail__state{display:grid;justify-items:center;gap:var(--app-space-3);padding:var(--app-space-10) var(--app-space-4);color:var(--app-ink-2);text-align:center}
.approval-detail__state p{margin:0}
.approval-detail__glyph{display:grid;place-items:center;width:40px;height:40px;border:1px solid var(--app-line);border-radius:var(--app-radius-lg);background:var(--app-sidebar);color:var(--app-ink-2)}
@container (max-width:600px){
  .approval-grid{grid-template-columns:1fr}
}
@media (max-width:960px){.approval-detail__back{display:inline-flex}}
@media (max-width:560px){
  .approval-detail__content{padding:var(--app-space-4)}
  .approval-decide{padding:var(--app-space-3) var(--app-space-4) var(--app-space-4)}
  .approval-actions{width:100%}
  .approval-actions :deep(.t-button){flex:1;min-height:44px}
}
</style>
