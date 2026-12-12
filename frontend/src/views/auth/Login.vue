<template>
  <main class="auth-layout">
    <AuthBrandPanel class="auth-layout__brand" />
    <section class="auth-layout__main" aria-labelledby="auth-title">
      <p v-if="registrationOpen && stage !== 'setup_locked'" class="switch">{{ stage === 'first_admin' ? '' : t('bankAdmin.login.noAccount') }}<router-link class="secondary" :to="{ name: 'register' }">{{ stage === 'first_admin' ? t('bankAdmin.login.firstAdmin') : t('bankAdmin.login.register') }}</router-link></p>
      <div class="auth-card app-enter">
        <h1 id="auth-title">{{ t('bankAdmin.login.title') }}</h1>
        <p v-if="receipt" role="status" class="receipt"><t-icon name="check-circle" size="16px" aria-hidden="true" />{{ receipt }}</p>
        <form @submit.prevent="signIn">
          <label for="login-email">{{ t('bankAdmin.login.email') }}</label>
          <input id="login-email" v-model.trim="email" type="email" autocomplete="username" required maxlength="255" :placeholder="t('bankAdmin.login.emailPlaceholder')" />
          <label for="login-password">{{ t('bankAdmin.login.password') }}</label>
          <span class="password">
            <input id="login-password" v-model="password" :type="reveal ? 'text' : 'password'" autocomplete="current-password" required />
            <button type="button" class="password__toggle" :aria-label="reveal ? t('bankAdmin.login.hidePassword') : t('bankAdmin.login.showPassword')" :aria-pressed="reveal" @click="reveal = !reveal">
              <t-icon :name="reveal ? 'browse-off' : 'browse'" size="16px" aria-hidden="true" />
            </button>
          </span>
          <p v-if="error" role="alert"><t-icon name="error-circle" size="16px" aria-hidden="true" />{{ error }}</p>
          <button class="primary" :disabled="busy"><t-icon v-if="busy" name="loading" size="16px" aria-hidden="true" />{{ busy ? t('bankAdmin.login.submitting') : t('bankAdmin.login.submit') }}</button>
        </form>
        <p v-if="stage === 'setup_locked'" class="hint">{{ t('bankAdmin.login.setupLocked') }}</p>
        <button v-else-if="!registrationOpen && !config && !checking" type="button" class="text-button" @click="loadPolicy">{{ t('bankAdmin.login.recheck') }}</button>
        <p v-if="accessText" class="access"><t-icon name="secured" size="14px" aria-hidden="true" />{{ accessText }}</p>
      </div>
      <p class="auth-help">{{ t('bankAdmin.login.help') }}</p>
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

<style scoped>
/* 登录：与注册同一套左右分栏——左侧品牌栏（AuthBrandPanel），右侧 400px 的安静表单。 */
.auth-layout{box-sizing:border-box;display:grid;grid-template-columns:minmax(0,45fr) minmax(0,55fr);min-height:100vh;background:var(--app-bg);color:var(--app-ink)}
/* Right column mirrors the brand column: same top row (40px) and bottom line, form centred between. */
.auth-layout__main{box-sizing:border-box;display:grid;grid-template-rows:40px minmax(0,1fr) auto;grid-template-areas:"top" "card" "foot";min-height:100vh;padding:var(--app-space-6) clamp(var(--app-space-8),4.4vw,calc(var(--app-space-10) * 2))}
.auth-card{grid-area:card;align-self:center;justify-self:center;box-sizing:border-box;width:min(100%,400px);padding:var(--app-space-8) 0}
h1{margin:0 0 var(--app-space-6);font:600 var(--app-text-4xl)/1.4 var(--app-font-serif);letter-spacing:.03em}
form{display:flex;flex-direction:column}
.receipt{display:flex;align-items:center;gap:var(--app-space-2);margin:0 0 var(--app-space-4);padding:var(--app-space-2) var(--app-space-3);border:1px solid var(--app-line);border-radius:var(--app-radius-md);background:var(--app-surface);color:var(--app-ink);font-size:var(--app-text-base)}
label{margin:0 0 var(--app-space-1);font-size:var(--app-text-base);font-weight:500}
label~label{margin-top:var(--app-space-4)}
input,button,.secondary{font:inherit;box-sizing:border-box}
input{width:100%;height:40px;padding:0 var(--app-space-3);border-radius:var(--app-radius-md);background:var(--app-surface);border:1px solid var(--app-line-strong);color:var(--app-ink);transition:border-color var(--app-motion-fast) var(--app-ease-out),box-shadow var(--app-motion-fast) var(--app-ease-out)}
input::placeholder{color:var(--app-ink-3)}
input:hover{border-color:var(--app-ink-3)}
input:focus{outline:0;border-color:var(--app-focus-border);box-shadow:0 0 0 3px color-mix(in srgb,var(--app-ink) 8%,transparent)}
.password{position:relative;display:block}
.password input{padding-right:44px}
.password__toggle{position:absolute;top:2px;right:2px;display:grid;place-items:center;width:36px;height:36px;padding:0;border:0;border-radius:var(--app-radius-sm);background:transparent;color:var(--app-ink-3);cursor:pointer;transition:color var(--app-motion-fast) var(--app-ease-out),background-color var(--app-motion-fast) var(--app-ease-out)}
.password__toggle:hover{color:var(--app-ink);background:var(--app-hover)}
button:focus-visible,a:focus-visible{outline:2px solid var(--td-brand-color);outline-offset:2px}
.primary{display:inline-flex;align-items:center;justify-content:center;gap:var(--app-space-2);width:100%;height:40px;margin-top:var(--app-space-6);border:0;border-radius:var(--app-radius-md);background:var(--app-ink);color:var(--app-surface);font-weight:500;cursor:pointer;box-shadow:var(--app-elev-1);transition:background-color var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-instant) var(--app-ease-out)}
.primary:hover{background:color-mix(in srgb,var(--app-ink) 88%,var(--app-surface))}
.primary:active{transform:scale(.99)}
.primary:disabled{opacity:.65;cursor:wait}
.switch{grid-area:top;align-self:center;justify-self:end;margin:0;color:var(--app-ink-2);font-size:var(--app-text-base)}
.access{display:flex;align-items:center;justify-content:center;gap:6px;margin:var(--app-space-5) 0 0;color:var(--app-ink-3);font-size:var(--app-text-sm);line-height:18px}
.access .t-icon{flex:none}
.auth-help{grid-area:foot;justify-self:end;margin:0;color:var(--app-ink-3);font-size:var(--app-text-sm)}
.secondary{margin-left:var(--app-space-1);color:var(--app-ink);font-weight:500;text-decoration:underline;text-decoration-color:var(--app-line-strong);text-underline-offset:3px;transition:text-decoration-color var(--app-motion-fast) var(--app-ease-out)}
.secondary:hover{text-decoration-color:var(--app-ink)}
.hint{margin:var(--app-space-6) 0 0;color:var(--app-ink-2);font-size:var(--app-text-base);line-height:1.6;text-align:center}
.text-button{display:block;margin:var(--app-space-6) auto 0;padding:0;border:0;background:none;color:var(--app-ink-2);font-size:var(--app-text-base);text-decoration:underline;text-underline-offset:3px;cursor:pointer}
[role=alert]{display:flex;align-items:center;gap:var(--app-space-1);margin:var(--app-space-3) 0 0;color:var(--td-error-color);font-size:var(--app-text-base)}
@media(max-width:768px){
  .auth-layout{grid-template-columns:1fr;grid-template-rows:auto 1fr}
  .auth-layout__main{min-height:0;grid-template-rows:auto auto auto;grid-template-areas:"card" "top" "foot";align-content:start;padding:var(--app-space-6) var(--app-space-4) var(--app-space-8)}
  .auth-card{align-self:start;width:100%;padding:0}
  h1{font-size:var(--app-text-4xl);margin-bottom:var(--app-space-6)}
  .switch{justify-self:stretch;margin-top:var(--app-space-6);padding-top:var(--app-space-5);border-top:1px solid var(--app-line);text-align:center}
  .auth-help{justify-self:center;margin-top:var(--app-space-6);text-align:center}
  input,.primary{height:44px}
  .password__toggle{width:40px;height:40px}
}
</style>
