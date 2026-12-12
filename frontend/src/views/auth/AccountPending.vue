<script setup lang="ts">
// Signed-in account without an active workspace: under the new model this means the
// registration is still awaiting approval or an administrator deactivated the account.
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import BrandMark from '@/components/BrandMark.vue'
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
  <main class="pending-account">
    <div class="pending-account__mark"><BrandMark />{{ t('bankAdmin.brand.name') }}</div>
    <section class="app-enter" aria-labelledby="pending-title">
      <span class="pending-account__glyph" aria-hidden="true"><t-icon name="time" size="22px" /></span>
      <h1 id="pending-title">{{ t('bankAdmin.pending.title') }}</h1>
      <p>{{ t('bankAdmin.pending.desc') }}</p>
      <div class="pending-account__actions">
        <t-button theme="primary" :loading="checking" @click="check"><template #icon><t-icon name="refresh" /></template>{{ t('bankAdmin.pending.check') }}</t-button>
        <t-button variant="outline" @click="leave">{{ t('bankAdmin.pending.leave') }}</t-button>
      </div>
    </section>
    <p class="pending-account__help">{{ t('bankAdmin.login.help') }}</p>
  </main>
</template>
<style scoped>
.pending-account{box-sizing:border-box;min-height:100vh;display:grid;grid-template-rows:40px minmax(0,1fr) auto;justify-items:center;padding:var(--app-space-6) clamp(var(--app-space-6),4.4vw,calc(var(--app-space-10) * 2));background:var(--app-bg);color:var(--app-ink)}
.pending-account__mark{justify-self:start;display:flex;align-items:center;gap:var(--app-space-2);font-size:var(--app-text-lg);font-weight:600;letter-spacing:.01em}
.pending-account__help{margin:0;color:var(--app-ink-3);font-size:var(--app-text-sm);text-align:center}
.pending-account section{align-self:center;margin:var(--app-space-6) 0;box-sizing:border-box;width:min(100%,420px);padding:var(--app-space-8);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);background:var(--app-surface);box-shadow:var(--app-elev-1)}
.pending-account__glyph{display:grid;place-items:center;width:44px;height:44px;border-radius:var(--app-radius-lg);border:1px solid var(--app-line);background:var(--app-sidebar);color:var(--app-ink-2)}
h1{margin:var(--app-space-4) 0 var(--app-space-2);font-size:var(--app-page-title);font-weight:600;line-height:1.3}
p{margin:0;color:var(--app-ink-2);line-height:22px}
.pending-account__actions{display:flex;flex-wrap:wrap;gap:var(--app-space-3);margin-top:var(--app-space-6)}
@media (max-width:480px){
  .pending-account{padding:var(--app-space-3) var(--app-space-4) var(--app-space-6)}
  .pending-account section{padding:var(--app-space-6) var(--app-space-5)}
  .pending-account__actions :deep(.t-button){flex:1;min-height:44px}
}
</style>
