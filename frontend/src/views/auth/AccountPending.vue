<script setup lang="ts">
// Signed-in account without an active workspace: under the new model this means the
// registration is still awaiting approval or an administrator deactivated the account.
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import AuthBrandPanel from './AuthBrandPanel.vue'
import { logout } from '@/api/auth'
import { useBankMe } from '@/api/bankSpace'
import { HOME_PATH } from './signIn'

const { t } = useI18n()
const auth = useAuthStore(), router = useRouter()
const checking = ref(false)
async function check() {
  if (checking.value) return
  checking.value = true
  try {
    if (await auth.refreshFromAuthMe() && auth.hasValidTenant) { await router.replace(HOME_PATH); return }
    MessagePlugin.info(t('bankAdmin.pending.stillPending'))
  } catch { MessagePlugin.info(t('bankAdmin.pending.stillPending')) }
  finally { checking.value = false }
}
async function leave() {
  try { await logout() } finally { useBankMe().clear(); auth.logout(); await router.replace('/login') }
}
</script>
<template>
  <main class="pending-account auth-screen">
    <section class="auth-stack" aria-labelledby="pending-title">
      <div class="auth-frame">
        <AuthBrandPanel />
        <h1 id="pending-title">{{ t('bankAdmin.pending.title') }}</h1>
        <p>{{ t('bankAdmin.pending.desc') }}</p>
        <div class="pending-account__actions">
          <t-button theme="primary" :loading="checking" @click="check"><template #icon><KxzIcon name="refresh" aria-hidden="true" /></template>{{ t('bankAdmin.pending.check') }}</t-button>
          <t-button variant="outline" @click="leave">{{ t('bankAdmin.pending.leave') }}</t-button>
        </div>
      </div>
      <p class="auth-help-text">{{ t('bankAdmin.login.help') }}</p>
    </section>
  </main>
</template>
<style scoped src="./authFrame.css"></style>
<style scoped>
.auth-frame > p { margin: var(--app-space-2) 0 0; color: var(--app-ink-2); line-height: 22px; }
.pending-account__actions { display: flex; flex-wrap: wrap; gap: var(--app-space-2); margin-top: var(--app-space-4); }
@media (max-width:480px) {
  .pending-account__actions :deep(.t-button) { min-height:44px; }
}
</style>
