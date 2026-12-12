<script setup lang="ts">
// Public, unauthenticated status page for a pending registration (contract §3.2).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { bankRegistration, type ApplicationStatus } from '@/api/bankSpace'
import { formatDateTime, httpStatus } from '../approvals/format'
import ApprovalTimeline from '../approvals/ApprovalTimeline.vue'
import StatusPill from '../approvals/StatusPill.vue'
import AuthBrandPanel from './AuthBrandPanel.vue'

const { t } = useI18n()
const route = useRoute()
const id = computed(() => String(route.params.id || ''))
const app = ref<ApplicationStatus | null>(null)
const loading = ref(false), problem = ref<'' | 'missing' | 'failed'>('')
let version = 0, alive = true

async function load(manual = false) {
  const turn = ++version
  if (!id.value) { problem.value = 'missing'; return }
  loading.value = true; problem.value = ''
  try {
    const next = await bankRegistration.application(id.value)
    if (turn !== version || !alive) return
    app.value = next
    if (manual) MessagePlugin.success(t('bankAdmin.status.refreshed'))
  } catch (e) {
    if (turn !== version || !alive) return
    const s = httpStatus(e)
    problem.value = s === 404 || s === 400 ? 'missing' : 'failed'
    if (problem.value === 'missing') app.value = null
  } finally { if (turn === version) loading.value = false }
}
watch(id, () => load(), { immediate: true })
onBeforeUnmount(() => { alive = false })

const approverText = computed(() => {
  const a = app.value?.approver
  if (!a) return t('bankAdmin.status.stepWait', { approver: t('bankSpace.approver.system_admin') })
  return a.kind === 'department_admin' && a.department_name
    ? t('bankAdmin.status.stepWaitDepartment', { department: a.department_name })
    : t('bankAdmin.status.stepWait', { approver: t(`bankSpace.approver.${a.kind}`) })
})
type Step = { title: string; content?: string; status: 'finish' | 'process' | 'error' | 'default' }
const steps = computed<Step[]>(() => {
  const a = app.value
  if (!a) return []
  const decided = formatDateTime(a.decided_at)
  return [
    { title: t('bankAdmin.status.stepSubmit'), content: formatDateTime(a.created_at), status: 'finish' },
    { title: approverText.value, content: a.status === 'pending' ? '' : decided, status: a.status === 'pending' ? 'process' : a.status === 'rejected' ? 'error' : 'finish' },
    a.status === 'rejected'
      ? { title: t('bankAdmin.status.stepRejected'), content: a.comment || '', status: 'error' }
      : { title: a.status === 'approved' ? t('bankAdmin.status.stepApproved') : t('bankAdmin.status.stepActivate'), content: a.status === 'approved' ? decided : '', status: a.status === 'approved' ? 'finish' : 'default' },
  ]
})
const desc = computed(() => app.value ? t(`bankAdmin.status.${app.value.status}Desc`) : '')
</script>

<template>
  <main class="status-page">
    <AuthBrandPanel />
    <section class="status-page__main" aria-labelledby="status-title">
      <router-link v-if="app?.status !== 'approved'" class="status-link" to="/login">{{ t('bankAdmin.status.toLogin') }}</router-link>
      <div class="status-card app-enter">
        <div class="status-card__head">
          <div>
            <h1 id="status-title">{{ t('bankAdmin.status.title') }}</h1>
            <p v-if="id" class="status-card__sub">{{ t('bankAdmin.status.subtitle', { id: id.slice(0, 8).toUpperCase() }) }}</p>
          </div>
          <StatusPill v-if="app" :status="app.status" />
        </div>

        <div v-if="loading && !app" class="status-skeleton" role="status" :aria-label="t('bankAdmin.common.loading')">
          <span class="app-skeleton" style="width:80%" /><span class="app-skeleton" style="width:55%" /><span class="app-skeleton" style="width:65%" />
        </div>
        <div v-else-if="problem === 'missing'" class="status-notice" role="alert">
          <t-icon name="search-error" size="20px" aria-hidden="true" /><p>{{ t('bankAdmin.status.notFound') }}</p>
        </div>
        <template v-else>
          <div v-if="problem === 'failed'" class="status-notice" role="alert">
            <t-icon name="error-circle" size="20px" aria-hidden="true" /><p>{{ t('bankAdmin.common.loadFailed') }}</p>
          </div>
          <template v-if="app">
            <p class="status-desc">{{ desc }}</p>
            <ApprovalTimeline class="status-steps" :steps="steps" />
            <dl class="status-grid">
              <div><dt>{{ t('bankAdmin.status.applicant') }}</dt><dd>{{ app.username }}</dd></div>
              <div><dt>{{ t('bankAdmin.status.department') }}</dt><dd>{{ app.department_name || '—' }}</dd></div>
              <div><dt>{{ t('bankAdmin.status.submittedAt') }}</dt><dd class="num">{{ formatDateTime(app.created_at) }}</dd></div>
              <div v-if="app.decided_at"><dt>{{ t('bankAdmin.status.decidedAt') }}</dt><dd class="num">{{ formatDateTime(app.decided_at) }}</dd></div>
              <div v-if="app.comment" class="wide"><dt>{{ t('bankAdmin.status.comment') }}</dt><dd>{{ app.comment }}</dd></div>
            </dl>
          </template>
        </template>

        <div class="status-actions">
          <t-button v-if="app?.status === 'approved'" theme="primary" @click="$router.push('/login')"><template #icon><t-icon name="login" /></template>{{ t('bankAdmin.status.toLogin') }}</t-button>
          <t-button v-else-if="app?.status === 'rejected' || problem === 'missing'" theme="primary" variant="outline" @click="$router.push({ name: 'register' })">{{ t('bankAdmin.status.registerAgain') }}</t-button>
          <t-button v-if="problem !== 'missing'" variant="outline" :loading="loading" @click="load(true)"><template #icon><t-icon name="refresh" /></template>{{ t('bankAdmin.common.refresh') }}</t-button>
          <span v-if="app?.status === 'pending'" class="status-actions__note">{{ t('bankAdmin.status.bookmark') }}</span>
        </div>
      </div>
      <p class="status-help">{{ t('bankAdmin.register.help') }}</p>
    </section>
  </main>
</template>

<style scoped>
.status-page{box-sizing:border-box;display:grid;grid-template-columns:minmax(0,45fr) minmax(0,55fr);min-height:100vh;background:var(--app-bg);color:var(--app-ink)}
.status-page__main{box-sizing:border-box;display:grid;grid-template-rows:40px minmax(0,1fr) auto;grid-template-areas:"top" "card" "foot";min-height:100vh;padding:var(--app-space-6) clamp(var(--app-space-8),4.4vw,calc(var(--app-space-10) * 2))}
.status-card{grid-area:card;align-self:center;justify-self:center;margin:var(--app-space-6) 0;box-sizing:border-box;width:min(100%,480px);padding:var(--app-space-8);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);background:var(--app-surface);box-shadow:var(--app-elev-1)}
.status-card__head{display:flex;align-items:flex-start;justify-content:space-between;gap:var(--app-space-3)}
h1{margin:0;font-size:var(--app-page-title);font-weight:600;line-height:1.3;letter-spacing:-.005em}
.status-card__sub{margin:var(--app-space-1) 0 0;color:var(--app-ink-3);font-size:var(--app-text-sm);font-family:var(--app-font-family-mono);letter-spacing:.02em}
.status-desc{margin:var(--app-space-5) 0 var(--app-space-6);color:var(--app-ink-2);line-height:22px}
.status-steps{margin-bottom:var(--app-space-6)}
.status-grid{display:grid;grid-template-columns:1fr 1fr;gap:var(--app-space-4) var(--app-space-6);margin:0;padding:var(--app-space-5) 0 0;border-top:1px solid var(--app-line)}
.status-grid .wide{grid-column:1 / -1}
dt{color:var(--app-ink-3);font-size:var(--app-text-sm);margin-bottom:2px}
dd{margin:0;color:var(--app-ink);overflow-wrap:anywhere;line-height:22px}
.num{font-variant-numeric:tabular-nums}
.status-actions{display:flex;flex-wrap:wrap;align-items:center;gap:var(--app-space-3);margin-top:var(--app-space-6);padding-top:var(--app-space-5);border-top:1px solid var(--app-line)}
.status-link{grid-area:top;align-self:center;justify-self:end;color:var(--app-ink);font-weight:500;text-decoration:underline;text-decoration-color:var(--app-line-strong);text-underline-offset:3px;transition:text-decoration-color var(--app-motion-fast) var(--app-ease-out)}
.status-link:hover{text-decoration-color:var(--app-ink)}
.status-link:focus-visible{outline:2px solid var(--td-brand-color);outline-offset:2px}
.status-actions__note{margin-left:auto;color:var(--app-ink-3);font-size:var(--app-text-sm)}
.status-help{grid-area:foot;justify-self:end;margin:0;color:var(--app-ink-3);font-size:var(--app-text-sm)}
.status-skeleton{display:grid;gap:var(--app-space-3);margin-top:var(--app-space-6)}
.status-skeleton span{display:block;height:14px}
.status-notice{display:flex;gap:var(--app-space-3);align-items:flex-start;margin-top:var(--app-space-5);padding:var(--app-space-3) var(--app-space-4);border:1px solid var(--app-line);border-radius:var(--app-radius-lg);background:var(--app-sidebar);color:var(--app-ink-2)}
.status-notice p{margin:0;line-height:22px}
@media (max-width:768px){
  .status-page{grid-template-columns:1fr;grid-template-rows:auto 1fr}
  .status-page__main{min-height:0;grid-template-rows:auto auto auto;grid-template-areas:"card" "top" "foot";align-content:start;padding:var(--app-space-5) var(--app-space-4) var(--app-space-8)}
  .status-card{align-self:start;width:100%;margin:0;padding:var(--app-space-5)}
  .status-link{justify-self:center;margin-top:var(--app-space-5);min-height:44px;display:inline-flex;align-items:center}
  .status-help{justify-self:center;margin-top:var(--app-space-2);text-align:center}
  .status-grid{grid-template-columns:1fr}
}
</style>
