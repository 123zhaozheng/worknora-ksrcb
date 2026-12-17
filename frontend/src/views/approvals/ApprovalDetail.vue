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
const { t, locale } = useI18n()

const detail = ref<ApprovalDetail | null>(null)
const loading = ref(false), problem = ref<'' | 'missing' | 'failed'>(''), busy = ref<'' | 'approve' | 'reject' | 'withdraw'>('')
const commentField = ref<HTMLTextAreaElement>()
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
    if (s === 409 || s === 404) { MessagePlugin.warning(errorText(e, t('bankAdmin.common.conflict'))); await load(); emit('changed') }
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
  if (!text) { commentError.value = t('bankAdmin.approvals.rejectNeedsComment'); commentField.value?.focus(); return }
  void run('reject', () => bankSpace.reject(props.kind, props.id, text), t('bankAdmin.approvals.rejected'))
}
function withdraw() {
  void run('withdraw', () => bankSpace.withdrawRequest(props.id), t('bankAdmin.approvals.withdrawn'))
}
watch(comment, () => { if (comment.value.trim()) commentError.value = '' })
watch(comment, () => {
  const field = commentField.value
  if (!field) return
  // Re-measure after input so deletion can shrink the box as well.
  field.style.height = 'auto'
  field.style.height = (field.scrollHeight + field.offsetHeight - field.clientHeight) + 'px'
}, { flush: 'post' })
defineExpose({ reload: load })
</script>

<template>
  <section class="approval-detail" :aria-busy="loading" :aria-labelledby="detail && !problem ? 'approval-detail-title' : undefined">
    <div class="approval-detail__content">
      <t-button class="approval-detail__back" variant="text" @click="emit('back')"><template #icon><KxzIcon name="chevron-left" /></template>{{ t('bankAdmin.approvals.back') }}</t-button>

      <div v-if="loading && !detail" class="approval-detail__skeleton" role="status" :aria-label="t('bankAdmin.common.loading')">
        <span class="app-skeleton" style="width:22%;height:14px" /><span class="app-skeleton" style="width:48%;height:24px" />
        <span class="app-skeleton" style="width:100%;height:120px" /><span class="app-skeleton" style="width:60%;height:14px" /><span class="app-skeleton" style="width:40%;height:14px" />
      </div>
      <div v-else-if="problem" class="approval-detail__state" role="alert">
        <span class="approval-detail__glyph" aria-hidden="true"><KxzIcon :name="problem === 'missing' ? 'search-error' : 'error-circle'" size="20px" /></span>
        <p>{{ problem === 'missing' ? t('bankAdmin.approvals.notFound') : t('bankAdmin.approvals.detailFailed') }}</p>
        <t-button v-if="problem === 'failed'" variant="outline" @click="load"><template #icon><KxzIcon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
      </div>

      <template v-else-if="detail">
        <header class="approval-detail__head">
          <div class="approval-detail__eyebrow">
            <span class="approval-detail__kind"><KxzIcon :name="KIND_ICON[detail.kind]" size="14px" aria-hidden="true" />{{ heading }}</span>
            <StatusPill inline :status="detail.status" />
            <StatusPill inline v-if="detail.escalated && pending" status="pending" :label="t('bankAdmin.approvals.escalated')" />
          </div>
          <h2 id="approval-detail-title">{{ title || heading }}
            <span v-if="share" class="num">{{ t('bankAdmin.approvals.documentsValue', { count: share.kb.document_count }) }}</span>
          </h2>
          <p v-if="pending || detail.decided_at" class="approval-detail__sub">
            <template v-if="pending">{{ t('bankAdmin.approvals.waitingFor', { names: approverNames }) }}</template>
            <template v-else-if="share?.decided_by_name && share.decided_at">{{ t('bankAdmin.approvals.decidedBy', { name: share.decided_by_name, at: formatDateTime(share.decided_at) }) }}</template>
            <template v-else-if="detail.decided_at">{{ formatDateTime(detail.decided_at) }}</template>
          </p>
        </header>

        <dl v-if="reg" class="approval-grid approval-grid--registration">
          <div v-if="title !== reg.username"><dt>{{ t('bankAdmin.approvals.name') }}</dt><dd>{{ reg.username }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.department') }}</dt><dd>{{ reg.department?.name || '—' }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.email') }}</dt><dd>{{ reg.email }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.createdAt') }}</dt><dd class="num">{{ formatDateTime(reg.created_at) }}</dd></div>
        </dl>
        <div v-else-if="share" class="approval-target">
          <span>{{ t('bankAdmin.approvals.target') }}</span>
          <strong>{{ targetText }}</strong>
          <div class="approval-target__level">
            <span>{{ t('bankAdmin.approvals.level') }}</span>
            <AccessLevelTag :level="share.level" exact hint />
          </div>
        </div>
        <section v-if="share?.kind === 'plaza_publish'" class="approval-batch">
          <template v-if="share.documents?.length">
            <strong>{{ t('bankShare.dialog.batchScope') }}</strong>
            <ul>
              <li v-for="doc in share.documents" :key="doc.id">
                <span>{{ doc.title }}</span>
                <small>{{ t('bankShare.dialog.version', { revision: doc.revision, date: formatDateTime(doc.updated_at) }) }}</small>
              </li>
            </ul>
            <span v-if="share.is_append">{{ t('bankShare.dialog.batchPolicy') }}</span>
          </template>
          <span v-else>{{ t(pending ? 'bankShare.dialog.legacyPending' : 'bankShare.dialog.legacy') }}</span>
        </section>
        <dl v-if="share" class="approval-grid">
          <div><dt>{{ t('bankAdmin.approvals.applicant') }}</dt><dd>{{ share.applicant.name }}<span v-if="share.applicant.department_name" class="muted"> · {{ share.applicant.department_name }}</span></dd></div>
          <div v-if="share.decided_level && share.decided_level !== share.level"><dt>{{ t('bankAdmin.approvals.decidedLevel') }}</dt><dd><AccessLevelTag :level="share.decided_level" exact hint /></dd></div>
          <div><dt>{{ t('bankAdmin.approvals.watermark') }}</dt><dd>{{ share.watermark ? t('bankAdmin.approvals.on') : t('bankAdmin.approvals.off') }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.reshare') }}</dt><dd>{{ share.reshare ? t('bankAdmin.approvals.allowed') : t('bankAdmin.approvals.notAllowed') }}</dd></div>
          <div v-if="share.category"><dt>{{ t('bankAdmin.approvals.category') }}</dt><dd>{{ share.category }}</dd></div>
          <div><dt>{{ t('bankAdmin.approvals.createdAt') }}</dt><dd class="num">{{ formatDateTime(share.created_at) }}</dd></div>
          <div v-if="share.note" class="wide"><dt>{{ t('bankAdmin.approvals.note') }}</dt><dd class="pre">{{ share.note }}</dd></div>
        </dl>
        <p v-if="reg && decidable" class="approval-detail__note"><KxzIcon name="info-circle" size="14px" aria-hidden="true" />{{ t('bankAdmin.approvals.registrationNote') }}</p>

        <div v-if="detail.comment" class="approval-comment">
          <span>{{ t('bankAdmin.approvals.commentResult') }}</span><p class="pre">{{ detail.comment }}</p>
        </div>

        <template v-if="steps.length">
          <h3 class="approval-detail__section">{{ t('bankAdmin.approvals.timeline') }}</h3>
          <ApprovalTimeline :steps="steps" horizontal />
        </template>
      </template>
    </div>

    <form v-if="detail && decidable" class="approval-decide" @submit.prevent="approve">
      <div v-if="share && !share.is_append" class="approval-adjust">
        <label class="approval-inline">
          <span>{{ locale.startsWith('zh') ? '通过后权限' : t('bankAdmin.approvals.adjustLevel') }}</span>
          <t-select v-model="level" :popup-props="{ overlayInnerStyle: { width: '160px' } }" :options="levelOptions" :aria-label="t('bankAdmin.approvals.adjustLevel')" />
        </label>
        <span v-if="share.watermark" class="approval-watermark-lock" :title="t('bankAdmin.approvals.forceWatermarkHint')">
          <KxzIcon name="lock-on" size="14px" aria-hidden="true" />{{ t('bankAdmin.approvals.forceWatermark') }} · {{ t('bankAdmin.approvals.on') }}
        </span>
        <label v-else class="approval-inline">
          <span id="approval-watermark">{{ t('bankAdmin.approvals.forceWatermark') }}</span>
          <t-switch v-model="watermark" size="small" aria-labelledby="approval-watermark" />
        </label>
      </div>
      <div class="approval-decide__bar">
        <div class="approval-field">
          <label for="approval-comment">{{ t('bankAdmin.approvals.commentLabel') }}</label>
          <textarea ref="commentField" id="approval-comment" v-model="comment" rows="2" maxlength="500"
            :aria-invalid="!!commentError" aria-describedby="approval-comment-hint" />
          <small id="approval-comment-hint" :class="{ 'is-error': commentError }" :role="commentError ? 'alert' : undefined">
            {{ commentError || t('bankAdmin.approvals.commentPlaceholder') }}
            <span v-if="comment.length >= 450" class="num">{{ comment.length }} / 500</span>
          </small>
        </div>
        <div class="approval-actions">
          <t-button theme="danger" variant="outline" :loading="busy === 'reject'" :disabled="!!busy" @click="reject">{{ t('bankAdmin.approvals.reject') }}</t-button>
          <t-button theme="primary" type="submit" :loading="busy === 'approve'" :disabled="!!busy || (share?.kind === 'plaza_publish' && !share.documents?.length)"><template #icon><KxzIcon name="check" /></template>{{ reg && locale.startsWith('zh') ? '通过并开通' : t('bankAdmin.approvals.approve') }}</t-button>
        </div>
      </div>
    </form>
    <div v-else-if="detail && withdrawable" class="approval-decide approval-decide--plain">
      <t-popconfirm :popup-props="{ overlayInnerStyle: { width:'280px', padding:'16px', borderRadius:'var(--app-radius-xl)' } }" :content="t('bankAdmin.approvals.withdrawConfirm')" @confirm="withdraw">
        <t-button variant="outline" :loading="busy === 'withdraw'"><template #icon><KxzIcon name="rollback" /></template>{{ t('bankAdmin.approvals.withdraw') }}</t-button>
      </t-popconfirm>
    </div>
  </section>
</template>

<style scoped>
.approval-batch{margin-block:var(--app-space-4);font-size:var(--app-text-sm)}
.approval-batch ul{margin:var(--app-space-2) 0;padding:0;max-height:180px;overflow:auto;list-style:none;border-block:1px solid var(--app-line)}
.approval-batch li{display:flex;align-items:baseline;flex-wrap:wrap;gap:4px 12px;padding:8px 0;overflow-wrap:anywhere}
.approval-batch li+li{border-top:1px solid var(--app-line)}
.approval-batch small{margin-left:auto;color:var(--kx-sub);font-variant-numeric:tabular-nums}
.approval-detail{box-sizing:border-box;display:grid;grid-template-rows:minmax(0,1fr) auto;height:100%;min-width:0;color:var(--app-ink);container-type:inline-size}
.approval-detail__content{min-width:0;min-height:0;overflow:auto;overscroll-behavior:contain;padding:24px 28px}
.approval-detail__back{display:none;margin-bottom:12px}
.approval-detail__head{margin-bottom:16px}
.approval-detail__eyebrow{display:flex;flex-wrap:wrap;align-items:center;gap:8px;margin-bottom:8px}
.approval-detail__kind{display:inline-flex;align-items:center;gap:4px;color:var(--kx-sub);font:500 var(--app-text-sm)/20px var(--kx-font)}
h2 { margin:0; font:600 var(--app-text-request)/32px var(--kx-font); letter-spacing:0; overflow-wrap:anywhere; }
h2 .num { margin-left:8px; white-space:nowrap; color:var(--kx-sub); font:400 var(--app-text-sm)/20px var(--kx-font); letter-spacing:0; }
.approval-target { display:flex; align-items:center; flex-wrap:wrap; gap:12px; box-sizing:border-box; min-height:52px; padding:8px 16px; border-radius:var(--app-radius-lg); background:var(--kx-side); color:var(--kx-sub); font:400 var(--app-text-sm)/20px var(--kx-font); }
.approval-target strong { font:550 var(--app-text-label)/22px var(--kx-font); color:var(--kx-ink); overflow-wrap:anywhere; }
.approval-target__level { display:flex; align-items:center; margin-left:auto; gap:12px; }
.approval-target + .approval-grid { margin-top:8px; border-top:none; }
.approval-detail__sub{margin:4px 0 0;color:var(--app-ink-2);font-size:var(--app-text-sm);line-height:20px;overflow-wrap:anywhere}
.approval-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));column-gap:16px;margin:0;border-top:1px solid var(--app-line)}
.approval-grid--registration{grid-template-columns:minmax(0,1fr)}
.approval-grid>div{display:grid;grid-template-columns:64px minmax(0,1fr);align-items:baseline;gap:8px;min-height:40px;padding:8px 0;box-sizing:border-box;border-bottom:1px solid var(--app-line)}
.approval-grid .wide{grid-column:1 / -1}
dt{color:var(--app-ink-2);font-size:var(--app-text-sm);line-height:20px}
dd{min-width:0;margin:0;font-size:var(--app-text-base);overflow-wrap:anywhere;line-height:22px}
.num{font-variant-numeric:tabular-nums}
.muted{color:var(--app-ink-2)}
.pre{white-space:pre-wrap;overflow-wrap:anywhere}
.approval-detail__note{display:inline-flex;align-items:baseline;gap:4px;margin:16px 0 0;padding:4px 8px;border-radius:var(--app-radius-xs);background:var(--app-sidebar);color:var(--app-ink-2);font-size:var(--app-text-sm);line-height:20px}
.approval-detail__note .t-icon{align-self:center;flex:none}
.approval-comment{margin-top:16px;padding:8px 12px;border-left:2px solid var(--app-line-strong);background:var(--app-sidebar);border-radius:0 var(--app-radius-sm) var(--app-radius-sm) 0}
.approval-comment span{color:var(--app-ink-2);font-size:var(--app-text-sm)}
.approval-comment p{margin:4px 0 0;line-height:22px}
.approval-detail__section{margin:20px 0 12px;font:600 var(--app-text-lg)/24px var(--kx-font)}
.approval-decide{display:grid;gap:12px;padding:16px 28px 20px;border-top:1px solid var(--app-line);background:var(--app-surface)}
.approval-decide--plain{display:flex;justify-content:flex-end}
.approval-decide__bar{display:flex;align-items:flex-end;gap:16px;min-width:0}
.approval-field{display:grid;gap:4px;flex:1;min-width:0}
.approval-field label{font-size:var(--app-text-sm);font-weight:500;line-height:20px}
.approval-field textarea{box-sizing:border-box;min-height:54px;max-height:120px;width:100%;resize:none;padding:6px 10px;border:1px solid var(--kx-edge);border-radius:var(--app-radius-lg);background:var(--kx-paper);color:var(--kx-ink);font:400 var(--app-text-base)/20px var(--kx-font)}
.approval-field textarea[aria-invalid="true"]{border-color:var(--app-status-danger)}
.approval-field small{display:flex;justify-content:space-between;gap:8px;color:var(--app-ink-2);font-size:var(--app-text-xs);line-height:18px}
.approval-field small.is-error{color:var(--app-status-danger)}
.approval-adjust{display:flex;flex-wrap:wrap;align-items:center;gap:8px 16px;color:var(--app-ink-2);font-size:var(--app-text-sm)}
.approval-inline,.approval-watermark-lock{display:inline-flex;align-items:center;gap:8px;min-width:0}
.approval-inline :deep(.t-select__wrap){width:120px;min-width:0}
.approval-inline :deep(.t-switch.t-is-checked){background:var(--app-ink)}
.approval-watermark-lock{padding:4px 8px;border-radius:var(--app-radius-xs);background:var(--app-sidebar)}
.approval-actions{flex:none;display:flex;justify-content:flex-end;align-self:flex-end;gap:8px;padding-bottom:22px}
.approval-actions :deep(.t-button) { min-width:72px; height:36px; border-radius:var(--app-radius-lg); }
.approval-inline :deep(.t-input) { height:36px; }
.approval-detail__skeleton{display:grid;gap:16px}
.approval-detail__skeleton span{display:block}
.approval-detail__state{display:grid;justify-items:center;gap:12px;padding:32px 16px;color:var(--app-ink-2);text-align:center}
.approval-detail__state p{margin:0}
.approval-detail__glyph{display:grid;place-items:center;width:40px;height:40px;border:1px solid var(--app-line);border-radius:var(--app-radius-lg);background:var(--app-sidebar);color:var(--app-ink-2)}
@container (max-width:520px){.approval-grid{grid-template-columns:minmax(0,1fr)}}
@container (max-width:480px){.approval-decide__bar{display:grid;gap:8px}.approval-actions{padding-bottom:0}}
@media (max-width:960px){
  .approval-detail{display:flex;flex-direction:column;height:auto}
  .approval-detail__content{overflow:visible}
  .approval-detail__back{display:inline-flex}
  .approval-decide{position:sticky;bottom:0;z-index:1}
}
@media (max-width:560px){
  .approval-detail__content{padding:16px}
  .approval-decide{padding:12px}
}
</style>
