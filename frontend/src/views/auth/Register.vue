<script setup lang="ts">
// Public registration (contract §3.2). Department choice drives who approves; the
// native POST /auth/register still creates the account.
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin, type FormRule, type SubmitContext } from 'tdesign-vue-next'
import { getAuthConfig, register, type AuthConfigResponse } from '@/api/auth'
import { bankRegistration, type RegistrationOptions } from '@/api/bankSpace'
import { PASSWORD_SPECIAL_CHAR_REGEX } from '@/utils/passwordPolicy'
import AuthBrandPanel from './AuthBrandPanel.vue'
import { HOME_PATH, signInWithPassword } from './signIn'

const { t } = useI18n()
const router = useRouter()
const config = ref<AuthConfigResponse | null>(null)
const options = ref<RegistrationOptions | null>(null)
const checking = ref(true), failed = ref(false), busy = ref(false), error = ref('')
const formRef = ref<{ $el: HTMLFormElement }>()
const form = reactive({ name: '', email: '', department_id: '', password: '', confirm: '' })

const stage = computed(() => options.value?.stage)
const firstAdmin = computed(() => stage.value === 'first_admin')
const employee = computed(() => stage.value === 'employee')
// `first_admin` is always reachable during setup; employees need the native self-serve switch.
const open = computed(() => firstAdmin.value || (employee.value && config.value?.registration_mode === 'self_serve'))
const departments = computed(() => options.value?.departments ?? [])
const departmentOptions = computed(() => departments.value.map(d => ({ label: d.name, value: d.id })))
const picked = computed(() => departments.value.find(d => d.id === form.department_id))
const needsApproval = computed(() => employee.value && !!options.value?.requires_approval)
const complex = computed(() => !!config.value?.complex_password_enabled)

const hint = computed(() => {
  if (!employee.value) return ''
  if (!needsApproval.value) return t('bankAdmin.register.hintInstant')
  if (!picked.value) return ''
  return picked.value.has_admin ? t('bankAdmin.register.hintDepartment', { department: picked.value.name }) : t('bankAdmin.register.hintSystem')
})
const submitLabel = computed(() => busy.value ? t('bankAdmin.register.submitting')
  : firstAdmin.value ? t('bankAdmin.register.submitFirstAdmin')
  : needsApproval.value ? t('bankAdmin.register.submit') : t('bankAdmin.register.submitInstant'))

function passwordOk(v: string) {
  if (v.length < 8 || v.length > 32 || !/[a-zA-Z]/.test(v) || !/\d/.test(v)) return false
  return !complex.value || (/[a-z]/.test(v) && /[A-Z]/.test(v) && PASSWORD_SPECIAL_CHAR_REGEX.test(v))
}
const rules = computed<Record<string, FormRule[]>>(() => ({
  name: [{ validator: (v: string) => { const n = Array.from((v || '').trim()).length; return n >= 2 && n <= 50 }, message: t('bankAdmin.register.errName') }],
  email: [{ required: true, message: t('bankAdmin.register.errEmail') }, { email: true, message: t('bankAdmin.register.errEmail') }],
  department_id: employee.value ? [{ validator: (v: string) => departments.value.some(d => d.id === v), message: t('bankAdmin.register.errDepartment') }] : [],
  password: [{ validator: (v: string) => passwordOk(v || ''), message: t('bankAdmin.register.errPassword') }],
  confirm: [{ validator: (v: string) => !!v && v === form.password, message: t('bankAdmin.register.errConfirm') }],
}))

let version = 0
async function load() {
  const turn = ++version
  checking.value = true; failed.value = false
  try {
    const [cfg, opts] = await Promise.all([getAuthConfig(), bankRegistration.options()])
    if (turn !== version) return
    config.value = cfg.success ? cfg : null
    options.value = opts
    if (!opts.departments.some(d => d.id === form.department_id)) form.department_id = ''
  } catch {
    if (turn === version) { failed.value = true; options.value = null }
  } finally { if (turn === version) checking.value = false }
}
onMounted(load)

async function onSubmit(ctx: SubmitContext) {
  if (busy.value || !open.value) return
  if (ctx.validateResult !== true) {
    await nextTick()
    const input = formRef.value?.$el.querySelector<HTMLInputElement>('.t-form__controls.t-is-error input')
    if (input) {
      // Keep the label, input and message together, even after the keyboard resizes the viewport.
      input.focus({ preventScroll: true })
      const field = input.closest('.t-form__item') ?? input
      const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
      field.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: reduced ? 'auto' : 'smooth' })
    }
    return
  }
  busy.value = true; error.value = ''
  const email = form.email.trim(), password = form.password
  try {
    const res = await register({
      username: form.name.trim(), email, password,
      ...(employee.value ? { department_id: form.department_id } : {}),
    })
    if (!res.success) { error.value = res.message || t('bankAdmin.register.errSubmit'); void load(); return }
    if (res.registration_status === 'pending') {
      if (res.application_id) { await router.replace({ name: 'registrationStatus', params: { id: res.application_id } }); return }
      await router.replace({ path: '/login', query: { email } }); return
    }
    MessagePlugin.success(res.registration_status === 'first_admin' ? t('bankAdmin.register.createdFirstAdmin') : t('bankAdmin.register.createdActive'))
    if (await signInWithPassword(email, password).catch(() => false)) { await router.replace(HOME_PATH); return }
    MessagePlugin.warning(t('bankAdmin.register.signInFailed'))
    await router.replace({ path: '/login', query: { registered: '1', email } })
  } catch {
    error.value = t('bankAdmin.register.errSubmit')
  } finally { busy.value = false; form.password = ''; form.confirm = '' }
}
</script>

<template>
  <main class="register-page auth-screen">
    <AuthBrandPanel />
    <section class="register-page__main auth-stack" aria-labelledby="register-title">
      <div class="register-card auth-frame">
        <h1 id="register-title">{{ firstAdmin ? t('bankAdmin.register.titleFirstAdmin') : t('bankAdmin.register.title') }}</h1>

        <div v-if="checking && !options" class="register-state" role="status"><t-loading size="small" />{{ t('bankAdmin.register.checking') }}</div>

        <div v-else-if="failed" class="register-state register-state--block">
          <p>{{ t('bankAdmin.register.optionsFailed') }}</p>
          <t-button variant="outline" @click="load"><template #icon><KxzIcon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
        </div>

        <div v-else-if="stage === 'setup_locked'" class="register-notice" role="status">
          <KxzIcon name="time" size="20px" aria-hidden="true" />
          <div><strong>{{ t('bankAdmin.register.setupLocked') }}</strong><p>{{ t('bankAdmin.register.setupLockedDesc') }}</p></div>
        </div>

        <div v-else-if="!open" class="register-notice" role="status">
          <KxzIcon name="info-circle" size="20px" aria-hidden="true" /><div><p>{{ t('bankAdmin.register.closed') }}</p></div>
        </div>

        <div v-else-if="employee && !departments.length" class="register-state register-state--block">
          <p>{{ t('bankAdmin.register.noDepartments') }}</p>
          <t-button variant="outline" :loading="checking" @click="load"><template #icon><KxzIcon name="refresh" /></template>{{ t('bankAdmin.register.reloadDepartments') }}</t-button>
        </div>

        <template v-else>
          <p v-if="firstAdmin" class="register-card__sub">{{ t('bankAdmin.register.subtitleFirstAdmin') }}</p>
          <t-form ref="formRef" :data="form" :rules="rules" label-align="top" :required-mark="false" :colon="false" class="register-form" @submit="onSubmit">
            <t-form-item :label="t('bankAdmin.register.name')" name="name">
              <t-input v-model="form.name" :placeholder="t('bankAdmin.register.namePlaceholder')" autocomplete="name" :maxlength="50" />
            </t-form-item>
            <t-form-item :label="t('bankAdmin.register.email')" name="email">
              <t-input v-model="form.email" :placeholder="t('bankAdmin.register.emailPlaceholder')" autocomplete="email" :maxlength="255" />
            </t-form-item>
            <t-form-item v-if="employee" :label="t('bankAdmin.register.department')" name="department_id" class="register-form__dept">
              <t-select v-model="form.department_id" :options="departmentOptions" filterable :popup-props="{overlayClassName:'kx-registration-options'}" :aria-label="t('bankAdmin.register.department')" :placeholder="t('bankAdmin.register.departmentPlaceholder')" />
            </t-form-item>
            <p v-if="hint" class="register-hint" role="status"><KxzIcon :name="picked ? 'user-checked' : 'info-circle'" size="14px" aria-hidden="true" />{{ hint }}</p>
            <t-form-item :label="t('bankAdmin.register.password')" name="password" :help="complex ? t('bankAdmin.register.passwordRuleComplex') : t('bankAdmin.register.passwordRuleSimple')">
              <t-input v-model="form.password" type="password" autocomplete="new-password" :maxlength="32" />
            </t-form-item>
            <t-form-item :label="t('bankAdmin.register.confirm')" name="confirm">
              <t-input v-model="form.confirm" type="password" autocomplete="new-password" :maxlength="32" />
            </t-form-item>
            <p v-if="error" class="register-error" role="alert"><KxzIcon name="error-circle" size="16px" aria-hidden="true" />{{ error }}</p>
            <t-button type="submit" theme="primary" block size="large" class="register-submit" :loading="busy" :disabled="checking">{{ submitLabel }}</t-button>
          </t-form>
        </template>
        <p class="auth-secondary-text">{{ t('bankAdmin.register.haveAccount') }}<router-link to="/login">{{ t('bankAdmin.register.toLogin') }}</router-link></p>
      </div>
      <p v-if="!firstAdmin" class="auth-help-text">{{ t('bankAdmin.register.help') }}</p>
    </section>
  </main>
</template>

<style scoped src="./authFrame.css"></style>
<style scoped>
.register-card__sub { margin: var(--app-space-1) 0 0; color: var(--app-ink-2); font-size: var(--app-text-sm); line-height: 20px; }
.register-form { --field-gap: 16px; margin-top: 24px; }
@media (max-height:800px) and (min-width:1080px) {
  .register-form { --field-gap: 10px; margin-top: 18px; }
}
.register-form :deep(.t-form__item) { margin-bottom: var(--field-gap); scroll-margin-block: var(--app-space-3); }
.register-form :deep(.t-form__label) { font-weight: 500; color: var(--app-ink); height: auto; padding-bottom: 6px; line-height: 20px; }
.register-form :deep(.t-input), .register-form :deep(.t-select .t-input) { height: 44px; }
.register-form :deep(.t-form__controls > .t-input__extra) { position: static; white-space: normal; }
.register-form :deep(.t-input__help), .register-form :deep(.t-form__help) { color: var(--app-ink-2); font-size: var(--app-text-sm); }
.register-hint, .register-error, .register-state, .register-notice {
  display: flex;
  gap: var(--app-space-2);
  align-items: flex-start;
  margin: 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 20px;
}
.register-hint { margin: calc(4px - var(--field-gap)) 0 var(--field-gap); }
.register-hint .t-icon, .register-error .t-icon { flex: none; margin-top: 2px; }
.register-error { color: var(--app-status-danger); }
.register-submit { margin-top: var(--app-space-2); height: 44px; }
.register-state, .register-notice { margin-top: var(--app-space-4); }
.register-state--block { flex-direction: column; }
.register-notice { background: var(--app-sidebar); border-radius: var(--app-radius-lg); padding: var(--app-space-3); }
.register-notice strong { color: var(--app-ink); }
.register-notice p, .register-state p { margin: 0; }
.register-form :deep(.t-input__inner) { font-size: var(--app-text-lg); }
:global(.kx-registration-options .t-popup__content) {
  max-height: 226px;
  overflow-y: auto;
  padding: 4px;
  border-radius: var(--app-radius-inset);
  border: 1px solid var(--kx-line);
  box-shadow: var(--kx-shadow);
}
</style>
