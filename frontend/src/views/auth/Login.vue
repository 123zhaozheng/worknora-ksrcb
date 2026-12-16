<template>
  <main class="auth-layout auth-screen login-page">
    <AuthBrandPanel />
    <section class="auth-layout__main auth-stack" aria-labelledby="auth-title">
      <h1 id="auth-title">{{ firstSetup ? '首次设置' : t('bankAdmin.login.title') }}</h1>
      <div class="auth-card auth-frame">
        <router-link v-if="firstSetup" class="primary setup-action" :to="{ name: 'register' }">{{ t('bankAdmin.login.firstAdmin') }}</router-link>
        <p v-if="receipt" role="status" class="receipt"><KxzIcon name="check-circle" size="16px" aria-hidden="true" />{{ receipt }}</p>
        <form :class="{ 'setup-signin': firstSetup }" @submit.prevent="signIn">
          <label for="login-email">{{ t('bankAdmin.login.email') }}</label>
          <input id="login-email" v-model.trim="email" type="email" autocomplete="username" required maxlength="255" :aria-invalid="!!error" :aria-describedby="error ? 'login-error' : undefined" :placeholder="t('bankAdmin.login.emailPlaceholder')" />
          <label for="login-password">{{ t('bankAdmin.login.password') }}</label>
          <span class="password">
            <input id="login-password" v-model="password" :type="reveal ? 'text' : 'password'" autocomplete="current-password" required :aria-invalid="!!error" :aria-describedby="error ? 'login-error' : undefined" />
            <button type="button" class="password__toggle" :title="reveal ? t('bankAdmin.login.hidePassword') : t('bankAdmin.login.showPassword')" :aria-label="reveal ? t('bankAdmin.login.hidePassword') : t('bankAdmin.login.showPassword')" :aria-pressed="reveal" @click="reveal = !reveal">
              <KxzIcon :name="reveal ? 'browse-off' : 'browse'" size="18px" aria-hidden="true" />
            </button>
          </span>
          <p v-if="error" id="login-error" role="alert"><KxzIcon name="error-circle" size="16px" aria-hidden="true" />{{ error }}</p>
          <button type="submit" class="primary" :disabled="busy" :aria-busy="busy">
            <KxzIcon v-if="busy" name="loading" size="16px" aria-hidden="true" />
            <span aria-live="polite">{{ busy ? t('bankAdmin.login.submitting') : t('bankAdmin.login.submit') }}</span>
          </button>
        </form>
        <p v-if="stage === 'setup_locked'" class="hint">{{ t('bankAdmin.login.setupLocked') }}</p>
        <button v-else-if="(!config || !stage) && !checking" type="button" class="text-button" @click="loadPolicy">{{ t('bankAdmin.login.recheck') }}</button>

        <div v-if="!firstSetup && (accessText || registrationOpen && stage === 'employee')" class="account-policy" :aria-busy="checking">
          <p v-if="registrationOpen && stage === 'employee'" class="register-link">
            <router-link :to="{ name: 'register' }">{{ t('bankAdmin.login.register') }}</router-link>
          </p>
          <p v-if="accessText" class="access"><KxzIcon name="secured" size="14px" aria-hidden="true" />{{ accessText }}</p>
        </div>
      </div>
      <p v-if="!firstSetup" class="auth-help-text">{{ t('bankAdmin.login.help') }}</p>
    </section>
  </main>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getAuthConfig, type AuthConfigResponse } from '@/api/auth'
import { bankRegistration, type RegistrationOptions } from '@/api/bankSpace'
import AuthBrandPanel from './AuthBrandPanel.vue'
import { HOME_PATH, signInWithPassword } from './signIn'

// Login only; registration lives in Register.vue (route `register`).
const { t } = useI18n()
const route = useRoute(), router = useRouter()
const config = ref<AuthConfigResponse | null>(null)
const stage = ref<RegistrationOptions['stage'] | null>(null)
const registrationOpen = computed(() => config.value?.registration_mode === 'self_serve')
const firstSetup = computed(() => registrationOpen.value && stage.value === 'first_admin')
const requiresApproval = ref<boolean | null>(null)
// One factual line about how accounts get opened; nothing until the policy is known.
const accessText = computed(() => {
  if (!config.value || stage.value === 'setup_locked' || stage.value === 'first_admin') return ''
  if (!registrationOpen.value) return t('bankAdmin.login.accessManaged')
  return requiresApproval.value === false ? t('bankAdmin.login.accessInstant') : requiresApproval.value ? t('bankAdmin.login.accessApproval') : ''
})
const checking = ref(false), busy = ref(false), error = ref(''), reveal = ref(false)
const receipt = ref(route.query.registered === '1' ? t('bankAdmin.login.registered') : '')
const email = ref(typeof route.query.email === 'string' ? route.query.email : ''), password = ref('')
async function loadPolicy() {
  checking.value = true
  try {
    const [response, options] = await Promise.all([getAuthConfig(), bankRegistration.options().catch(() => null)])
    config.value = response.success ? response : null
    stage.value = options?.stage ?? null
    requiresApproval.value = options ? options.requires_approval : null
  } finally { checking.value = false }
}
onMounted(loadPolicy)

async function signIn() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    if (!await signInWithPassword(email.value, password.value)) { error.value = t('bankAdmin.login.errInvalid'); return }
    const redirect = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/platform/') ? route.query.redirect : HOME_PATH
    await router.replace(redirect)
  } catch { error.value = t('bankAdmin.login.errFailed') }
  finally {
    busy.value = false
    if (error.value) document.getElementById('login-password')?.focus()
  }
}
</script>

<style scoped src="./authFrame.css"></style>
<style scoped>
label { display: block; margin: 0 0 8px; font-weight: 500; line-height: 20px; }
label[for=login-password] { margin-top: 20px; }
input, .primary {
  width: 100%;
  height: 48px;
  box-sizing: border-box;
  padding: 0 12px;
  background: var(--kx-paper);
  border: 1px solid var(--kx-edge);
  border-radius: var(--app-radius-lg);
  color: var(--kx-ink);
  font: 400 16px/22px var(--kx-font);
  transition: border-color var(--app-motion-instant) var(--kx-ease);
}
input:hover { border-color: var(--kx-sub); }
input::placeholder { color: var(--kx-note); }
input[aria-invalid=true] { border-color: var(--kx-bad); }
.password { position: relative; display: block; }
.password input { padding-right: 44px; }
.password__toggle, .text-button {
  display: grid;
  place-items: center;
  border: none;
  padding: 0;
  color: var(--kx-sub);
  background: none;
  cursor: pointer;
  font: inherit;
}
.password__toggle { position: absolute; top: 4px; right: 4px; width: 32px; height: 40px; border-radius: var(--app-radius-sm); }
.password__toggle:hover { background: var(--kx-hover); color: var(--kx-ink); }
.primary {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  background: var(--kx-ink);
  color: var(--kx-paper);
  border-color: var(--kx-ink);
  text-decoration: none;
  font-weight: 500;
  cursor: pointer;
  transition: background-color var(--app-motion-instant) var(--kx-ease), transform var(--app-motion-instant) var(--kx-ease);
}
.primary:hover:not(:disabled) { background: var(--kx-jade); border-color: var(--kx-jade); }
.primary:active:not(:disabled) { transform: translateY(1px); transition-duration: var(--app-motion-press); }
.primary:disabled { opacity: .48; cursor: default; transition: none; }
form .primary { margin-top: 24px; }
.setup-signin { margin-top: 20px; padding-top: 20px; border-top: 1px solid var(--kx-line); }
.setup-signin .primary { background: var(--kx-paper); border-color: var(--kx-edge); color: var(--kx-ink); }
.setup-signin .primary:hover:not(:disabled) { background: var(--kx-hover); border-color: var(--kx-sub); }
.receipt, #login-error { display: flex; align-items: center; gap: 6px; margin: 0 0 16px; color: var(--kx-ok); }
#login-error { color: var(--kx-bad); font-size: var(--app-text-sm); line-height: 20px; margin: 8px 0 0; }
.account-policy, .hint, .text-button {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin: 24px 0 0;
  border-top: 1px solid var(--kx-line);
  padding-top: 18px;
  color: var(--kx-sub);
  width: 100%;
}
.access { display: inline-flex; align-items: center; gap: 4px; margin: 0; order: -1; }
.register-link { margin: 0 0 0 auto; }
@media (max-width: 720px), (pointer:coarse) {
  .primary { height: 44px; }
  .password__toggle { width: 44px; height: 44px; top: 2px; right: 0; }
}
@media (prefers-reduced-motion:reduce) {
  .primary:active:not(:disabled) { transform: none; }
  input, .primary { transition: none; }
}
</style>
