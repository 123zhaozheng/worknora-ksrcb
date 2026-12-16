<template>
  <main class="auth-layout auth-screen login-page">
    <div class="login-landscape" aria-hidden="true">
      <KunshanPaperArt />
    </div>
    <div class="institution">
      <strong>昆山农商银行</strong>
      <span>行内知识库</span>
    </div>
    <section class="auth-layout__main auth-stack" aria-labelledby="auth-title">
      <header class="login-identity">
        <BrandMark />
        <h1 v-if="firstSetup" id="auth-title">{{ t('bankAdmin.brand.name') }} · 首次设置</h1>
        <h1 v-else id="auth-title">{{ t('bankAdmin.login.title') }}{{ t('bankAdmin.brand.name') }}</h1>
      </header>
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
              <KxzIcon :name="reveal ? 'browse-off' : 'browse'" size="16px" aria-hidden="true" />
            </button>
          </span>
          <p v-if="error" id="login-error" role="alert"><KxzIcon name="error-circle" size="16px" aria-hidden="true" />{{ error }}</p>
          <button type="submit" class="primary" :disabled="busy" :aria-busy="busy">
            <KxzIcon v-if="busy" name="loading" size="16px" aria-hidden="true" />
            <span aria-live="polite">{{ busy ? t('bankAdmin.login.submitting') : t('bankAdmin.login.submit') }}</span>
          </button>
        </form>
        <p v-if="stage === 'setup_locked'" class="hint">{{ t('bankAdmin.login.setupLocked') }}</p>
        <button v-else-if="!registrationOpen && !config && !checking" type="button" class="text-button" @click="loadPolicy">{{ t('bankAdmin.login.recheck') }}</button>

        <div class="account-policy" :aria-busy="checking">
          <p v-if="registrationOpen && stage !== 'setup_locked' && !firstSetup" class="auth-secondary-text">
            {{ t('bankAdmin.login.noAccount') }}<router-link :to="{ name: 'register' }">{{ t('bankAdmin.login.register') }}</router-link>
          </p>
          <p v-if="accessText" class="access"><KxzIcon name="secured" size="16px" aria-hidden="true" />{{ accessText }}</p>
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
import BrandMark from '@/components/BrandMark.vue'
import KunshanPaperArt from './KunshanPaperArt.vue'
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
  finally { busy.value = false }
}
</script>

<style scoped src="./authFrame.css"></style>
<style scoped>
/* The drawing stays behind the form, outside the keyboard and reading order. */
.login-page {
  position: relative;
  isolation: isolate;
  grid-template-columns: minmax(0, 1fr);
  padding: var(--app-space-6) var(--app-space-4);
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", var(--app-system-cjk-fonts), sans-serif;
}
.login-landscape {
  position: absolute;
  inset: 0;
  overflow: hidden;
  z-index: -1;
  pointer-events: none;
  user-select: none;
  color: var(--app-ink);
  opacity: .86;
}
.login-landscape > svg {
  display: block;
  position: absolute;
  left: 50%;
  bottom: clamp(-6vw, 50vh - 33.5vw, 0px);
  transform: translateX(-50%);
  width: 100%;
  height: auto;
}
.institution {
  position: absolute;
  top: var(--app-space-8);
  left: var(--app-space-8);
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1;
}
.institution strong {
  color: var(--app-ink);
  font-size: var(--app-text-lg);
  letter-spacing: .04em;
  font-weight: 600;
}
.institution span {
  border-left: 1px solid var(--app-line-strong);
  padding-left: var(--app-space-3);
}
.login-identity {
  display: grid;
  justify-items: center;
  gap: var(--app-space-3);
  margin-bottom: var(--app-space-2);
}
.login-identity .brand-mark { width: 40px; height: 40px; }
.login-identity h1 {
  margin: 0;
  font-family: "Songti SC", "Source Han Serif SC", "Noto Serif CJK SC", var(--app-font-serif);
  font-size: var(--app-text-4xl);
  line-height: 1.35;
  font-weight: 600;
  letter-spacing: .06em;
}
.auth-card { width:min(100%,400px); border-radius: var(--app-radius-lg); }
form { display: flex; flex-direction: column; }
label {
  margin-bottom: var(--app-space-2);
  font-size: var(--app-text-base);
  line-height: 20px;
  font-weight: 500;
}
label ~ label { margin-top: var(--app-space-4); }
input, button { font: inherit; box-sizing: border-box; }
input {
  width: 100%;
  height: 40px;
  padding: 0 var(--app-space-3);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
  border: 1px solid var(--app-control-line);
  color: var(--app-ink);
}
input::placeholder { color: var(--app-ink-3); }
.auth-card input:focus {
  border-color: var(--app-focus-border);
  outline: 2px solid var(--app-focus-ring);
  outline-offset: 0;
}
.auth-card input[aria-invalid="true"] { border-color: var(--app-status-danger); }
.password { position: relative; display: block; }
.password input { padding-right: 44px; }
.password__toggle {
  position: absolute;
  inset: 4px 4px auto auto;
  display: grid;
  place-items: center;
  width: 32px;
  height: 32px;
  padding: 0;
  border: 0;
  border-radius: var(--app-radius-md);
  background: transparent;
  color: var(--app-ink-2);
  cursor: pointer;
}
.primary {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  width: 100%;
  height: 40px;
  margin-top: var(--app-space-6);
  border: 0;
  border-radius: var(--app-radius-md);
  background: var(--app-ink);
  color: var(--app-surface);
  font-weight: 500;
  cursor: pointer;
}
.auth-frame .setup-action { margin-top: 0; box-sizing: border-box; text-decoration: none; color: var(--app-surface); }
.setup-signin { margin-top: var(--app-space-5); padding-top: var(--app-space-5); border-top: 1px solid var(--app-line); }
.setup-signin .primary { color: var(--app-ink); background: var(--app-surface); border: 1px solid var(--app-line-strong); }
.primary:disabled { opacity: .65; cursor: wait; }
@media (hover: hover) {
  input:not(:focus, [aria-invalid="true"]):hover { border-color: var(--app-ink-2); }
  .password__toggle:hover { background: var(--app-hover); color: var(--app-ink); }
  .primary:hover:enabled, .setup-action:hover { background: var(--app-action-hover); }
  .setup-signin .primary:hover:enabled { background: var(--app-hover); }
  .auth-secondary-text a:hover { text-decoration-thickness: 2px; }
}
.receipt, .access, [role="alert"] {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin: 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 20px;
}
.receipt {
  margin-bottom: var(--app-space-4);
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-md);
  background: var(--app-sidebar);
}
[role="alert"] {
  margin-top: var(--app-space-2);
  color: var(--app-status-danger);
}
.account-policy {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
  min-height: 20px;
  border-top: 1px solid var(--app-line);
  margin-top: var(--app-space-5);
  padding-top: var(--app-space-4);
}
.account-policy[aria-busy="true"] { visibility: hidden; }
.account-policy[aria-busy="false"]:empty { display: none; }
.auth-secondary-text { margin: 0; border: 0; padding: 0; }
.account-policy > :only-child { margin-inline: auto; }
.access { gap: var(--app-space-1); }
.auth-card .t-icon { flex: none; }
.auth-help-text {
  width: auto;
  justify-self: center;
  padding-inline: var(--app-space-2);
  background: var(--app-bg);
}
.hint, .text-button {
  text-align: center;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 20px;
}
.hint { margin: var(--app-space-4) 0 0; }
.text-button {
  display: block;
  margin: var(--app-space-4) auto 0;
  padding: 0;
  border: 0;
  background: none;
  color: var(--app-focus-border);
  text-decoration: underline;
  text-underline-offset: 2px;
  cursor: pointer;
}
@media (prefers-reduced-motion: no-preference) {
  .auth-card { animation: paper-in var(--app-motion-fast) var(--app-ease-out); }
  .login-landscape { animation: paper-in var(--app-motion-base) var(--app-ease-out); }
  .primary, .password__toggle { transition: background-color var(--app-motion-instant); }
}
@keyframes paper-in { from { opacity: 0; } }
/* Keep the boat outside the fixed-width card, even on narrower desktops. */
@media (min-width: 821px) and (max-width: 1240px) {
  .login-landscape > svg { width: 1240px; bottom: -4vw; }
}
@media (max-width: 820px) and (max-height: 740px), (max-height: 480px) {
  .login-landscape { display: none; }
}
@media (max-width: 820px), (max-height: 640px) {
  .institution { position: static; }
  .login-page {
    grid-template-rows: auto 1fr;
    row-gap: var(--app-space-6);
  }
}
@media (max-width: 480px) {
  .login-page { padding-block: var(--app-space-5); }
  .auth-stack { gap: var(--app-space-3); }
  .auth-card { padding: var(--app-space-5); }
  .account-policy { justify-content: center; column-gap: var(--app-space-4); }
  input, .primary { height: 44px; }
  .password__toggle { width: 36px; height: 36px; }
}
</style>
