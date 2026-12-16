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
      ? { title: t('bankAdmin.status.stepRejected'), status: 'error' }
      : { title: a.status === 'approved' ? t('bankAdmin.status.stepApproved') : t('bankAdmin.status.stepActivate'), content: a.status === 'approved' ? decided : '', status: a.status === 'approved' ? 'finish' : 'default' },
  ]
})
const desc = computed(() => app.value ? t(`bankAdmin.status.${app.value.status}Desc`) : '')
</script>

<template>
  <main class="status-page auth-screen">
    <section class="status-page__main auth-stack" aria-labelledby="status-title">
      <div class="status-card auth-frame">
        <AuthBrandPanel />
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
          <KxzIcon name="search-error" size="20px" aria-hidden="true" /><p>{{ t('bankAdmin.status.notFound') }}</p>
        </div>
        <template v-else>
          <div v-if="problem === 'failed'" class="status-notice" role="alert">
            <KxzIcon name="error-circle" size="20px" aria-hidden="true" /><p>{{ t('bankAdmin.common.loadFailed') }}</p>
          </div>
          <template v-if="app">
            <p class="status-desc">{{ desc }}</p>
            <ApprovalTimeline class="status-steps" :steps="steps" />
            <dl class="status-grid">
              <div><dt>{{ t('bankAdmin.status.applicant') }}</dt><dd>{{ app.username }}</dd></div>
              <div><dt>{{ t('bankAdmin.status.department') }}</dt><dd>{{ app.department_name || '—' }}</dd></div>
              <div><dt>{{ t('bankAdmin.status.submittedAt') }}</dt><dd class="num">{{ formatDateTime(app.created_at) }}</dd></div>
              <div v-if="app.decided_at"><dt>{{ t('bankAdmin.status.decidedAt') }}</dt><dd class="num">{{ formatDateTime(app.decided_at) }}</dd></div>
              <div v-if="app.comment" class="wide" :class="{ 'status-reason': app.status === 'rejected' }"><dt>{{ t('bankAdmin.status.comment') }}</dt><dd>{{ app.comment }}</dd></div>
            </dl>
          </template>
        </template>

        <div class="status-actions">
          <t-button v-if="app?.status === 'approved'" theme="primary" @click="$router.push('/login')"><template #icon><KxzIcon name="login" /></template>{{ t('bankAdmin.status.toLogin') }}</t-button>
          <t-button v-else-if="app?.status === 'rejected' || problem === 'missing'" theme="primary" @click="$router.push({ name: 'register' })">{{ t('bankAdmin.status.registerAgain') }}</t-button>
          <t-button v-if="problem !== 'missing'" variant="outline" :loading="loading" @click="load(true)"><template #icon><KxzIcon name="refresh" /></template>{{ t('bankAdmin.common.refresh') }}</t-button>
          <span v-if="app?.status === 'pending'" class="status-actions__note">{{ t('bankAdmin.status.bookmark') }}</span>
        </div>
        <p v-if="app?.status !== 'approved'" class="auth-secondary-text"><router-link to="/login">{{ t('bankAdmin.status.toLogin') }}</router-link></p>
      </div>
      <p class="auth-help-text">{{ t('bankAdmin.register.help') }}</p>
    </section>
  </main>
</template>

<style scoped src="./authFrame.css"></style>
<style scoped>
.status-card__head { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: var(--app-space-2); }
.status-card__sub { margin: var(--app-space-1) 0 0; color: var(--app-ink-2); font-size: var(--app-text-sm); font-variant-numeric: tabular-nums; }
.status-desc { margin: var(--app-space-4) 0; color: var(--app-ink-2); font-size: var(--app-text-base); line-height: 22px; }
.status-steps { margin-bottom: var(--app-space-4); }
.status-grid {
  display: grid;
  grid-template-columns: repeat(2,minmax(0,1fr));
  gap: var(--app-space-3) var(--app-space-4);
  margin: 0;
  padding: var(--app-space-4) 0 0;
  border-top: 1px solid var(--app-line);
}
.status-grid .wide { grid-column: 1 / -1; }
.status-grid .status-reason dd { color: var(--app-status-danger); }
dt { color: var(--app-ink-2); font-size: var(--app-text-sm); }
dd { margin: 2px 0 0; color: var(--app-ink); overflow-wrap: anywhere; line-height: 22px; }
.num { font-variant-numeric: tabular-nums; }
.status-actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--app-space-2); margin-top: var(--app-space-4); }
.status-actions__note { color: var(--app-ink-2); font-size: var(--app-text-sm); }
.status-skeleton { display: grid; gap: var(--app-space-3); margin-top: var(--app-space-4); }
.status-skeleton span { display: block; height: 14px; }
.status-notice { display: flex; gap: var(--app-space-2); align-items: flex-start; margin-top: var(--app-space-4); padding: var(--app-space-3); border-radius: var(--app-radius-lg); background: var(--app-sidebar); color: var(--app-ink-2); }
.status-notice p { margin: 0; line-height: 22px; }
</style>
