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
    formRef.value?.$el.querySelector<HTMLInputElement>('.t-form__controls.t-is-error input')?.focus({ preventScroll: true })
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
  <main class="register-page">
    <AuthBrandPanel class="register-page__brand" />
    <section class="register-page__main" aria-labelledby="register-title">
      <p class="register-login">{{ t('bankAdmin.register.haveAccount') }}<router-link to="/login">{{ t('bankAdmin.register.toLogin') }}</router-link></p>
      <div class="register-card app-enter">
        <h1 id="register-title">{{ firstAdmin ? t('bankAdmin.register.titleFirstAdmin') : t('bankAdmin.register.title') }}</h1>

        <div v-if="checking && !options" class="register-state" role="status"><t-loading size="small" />{{ t('bankAdmin.register.checking') }}</div>

        <div v-else-if="failed" class="register-state register-state--block">
          <p>{{ t('bankAdmin.register.optionsFailed') }}</p>
          <t-button variant="outline" @click="load"><template #icon><t-icon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
        </div>

        <div v-else-if="stage === 'setup_locked'" class="register-notice" role="status">
          <t-icon name="time" size="20px" aria-hidden="true" />
          <div><strong>{{ t('bankAdmin.register.setupLocked') }}</strong><p>{{ t('bankAdmin.register.setupLockedDesc') }}</p></div>
        </div>

        <div v-else-if="!open" class="register-notice" role="status">
          <t-icon name="info-circle" size="20px" aria-hidden="true" /><div><p>{{ t('bankAdmin.register.closed') }}</p></div>
        </div>

        <div v-else-if="employee && !departments.length" class="register-state register-state--block">
          <p>{{ t('bankAdmin.register.noDepartments') }}</p>
          <t-button variant="outline" :loading="checking" @click="load"><template #icon><t-icon name="refresh" /></template>{{ t('bankAdmin.register.reloadDepartments') }}</t-button>
        </div>

        <template v-else>
          <p v-if="firstAdmin" class="register-card__sub">{{ t('bankAdmin.register.subtitleFirstAdmin') }}</p>
          <t-form ref="formRef" :data="form" :rules="rules" label-align="top" :required-mark="false" :colon="false" class="register-form" scroll-to-first-error="smooth" @submit="onSubmit">
            <t-form-item :label="t('bankAdmin.register.name')" name="name">
              <t-input v-model="form.name" :placeholder="t('bankAdmin.register.namePlaceholder')" autocomplete="name" :maxlength="50" />
            </t-form-item>
            <t-form-item :label="t('bankAdmin.register.email')" name="email">
              <t-input v-model="form.email" :placeholder="t('bankAdmin.register.emailPlaceholder')" autocomplete="email" :maxlength="255" />
            </t-form-item>
            <t-form-item v-if="employee" :label="t('bankAdmin.register.department')" name="department_id" class="register-form__dept">
              <t-select v-model="form.department_id" :options="departmentOptions" filterable :placeholder="t('bankAdmin.register.departmentPlaceholder')" />
            </t-form-item>
            <Transition name="register-hint" mode="out-in">
              <p v-if="hint" :key="hint" class="register-hint" role="status" aria-live="polite"><t-icon :name="picked ? 'user-checked' : 'info-circle'" size="14px" aria-hidden="true" />{{ hint }}</p>
            </Transition>
            <t-form-item :label="t('bankAdmin.register.password')" name="password" :help="complex ? t('bankAdmin.register.passwordRuleComplex') : t('bankAdmin.register.passwordRuleSimple')">
              <t-input v-model="form.password" type="password" autocomplete="new-password" :maxlength="32" />
            </t-form-item>
            <t-form-item :label="t('bankAdmin.register.confirm')" name="confirm">
              <t-input v-model="form.confirm" type="password" autocomplete="new-password" :maxlength="32" />
            </t-form-item>
            <p v-if="error" class="register-error" role="alert"><t-icon name="error-circle" size="16px" aria-hidden="true" />{{ error }}</p>
            <t-button type="submit" theme="primary" block size="large" class="register-submit" :loading="busy" :disabled="checking">{{ submitLabel }}</t-button>
          </t-form>
        </template>
      </div>
      <p class="register-help">{{ t('bankAdmin.register.help') }}</p>
    </section>
  </main>
</template>

<style scoped>
.register-page{box-sizing:border-box;display:grid;grid-template-columns:minmax(0,45fr) minmax(0,55fr);min-height:100vh;background:var(--app-bg);color:var(--app-ink)}
.register-page__main{box-sizing:border-box;display:grid;grid-template-rows:40px minmax(0,1fr) auto;grid-template-areas:"top" "card" "foot";min-height:100vh;padding:var(--app-space-6) clamp(var(--app-space-8),4.4vw,calc(var(--app-space-10) * 2))}
.register-card{grid-area:card;align-self:center;justify-self:center;box-sizing:border-box;width:min(100%,400px);padding:var(--app-space-6) 0}
h1{margin:0;font-size:calc(var(--app-text-4xl) + var(--app-space-1));font-weight:600;line-height:1.25;letter-spacing:-.01em}
.register-card__sub{margin:var(--app-space-2) 0 0;color:var(--app-ink-2);font-size:var(--app-text-base);line-height:22px}
.register-form{margin-top:var(--app-space-6)}
.register-form :deep(.t-form__item){margin-bottom:var(--app-space-4)}
.register-form :deep(.t-form__controls > .t-input__extra){position:static;white-space:normal}
.register-form :deep(.t-form__label){font-weight:500;color:var(--app-ink);padding-bottom:var(--app-space-1)}
.register-form :deep(.t-input),.register-form :deep(.t-select .t-input){height:40px}
.register-form :deep(.t-input__help),.register-form :deep(.t-form__help){color:var(--app-ink-3);font-size:var(--app-text-sm)}
.register-hint{display:flex;align-items:center;gap:6px;margin:calc(-1 * var(--app-space-2)) 0 var(--app-space-4);color:var(--app-ink-2);font-size:var(--app-text-sm);line-height:18px}
.register-hint .t-icon{flex:none;color:var(--app-ink-3)}
.register-hint-enter-active,.register-hint-leave-active{transition:opacity var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-fast) var(--app-ease-out)}
.register-hint-enter-from,.register-hint-leave-to{opacity:0;transform:translateY(-2px)}
.register-error{display:flex;align-items:center;gap:var(--app-space-1);margin:0 0 var(--app-space-3);color:var(--td-error-color);font-size:var(--app-text-base)}
.register-submit{margin-top:var(--app-space-4)}
.register-login{grid-area:top;align-self:center;justify-self:end;margin:0;color:var(--app-ink-2);font-size:var(--app-text-base)}
.register-help{grid-area:foot;justify-self:end;margin:0;color:var(--app-ink-3);font-size:var(--app-text-sm)}
.register-login a{margin-left:var(--app-space-1);color:var(--app-ink);font-weight:500;text-decoration:underline;text-decoration-color:var(--app-line-strong);text-underline-offset:3px;transition:text-decoration-color var(--app-motion-fast) var(--app-ease-out)}
.register-login a:hover{text-decoration-color:var(--app-ink)}
.register-login a:focus-visible{outline:2px solid var(--td-brand-color);outline-offset:2px;border-radius:var(--app-radius-xs)}
.register-state{display:flex;align-items:center;gap:var(--app-space-2);margin-top:var(--app-space-6);color:var(--app-ink-2)}
.register-state--block{flex-direction:column;align-items:flex-start;gap:var(--app-space-3)}
.register-state p{margin:0;line-height:22px}
.register-notice{display:flex;gap:var(--app-space-3);margin-top:var(--app-space-6);padding:var(--app-space-4);border:1px solid var(--app-line);border-radius:var(--app-radius-lg);background:var(--app-surface);color:var(--app-ink-2)}
.register-notice .t-icon{flex:none;color:var(--app-ink-2)}
.register-notice strong{display:block;margin-bottom:var(--app-space-1);color:var(--app-ink);font-weight:600}
.register-notice p{margin:0;line-height:22px}
@media (max-width:768px){
  .register-page{grid-template-columns:1fr;grid-template-rows:auto 1fr}
  .register-page__main{min-height:0;grid-template-rows:auto auto auto;grid-template-areas:"card" "top" "foot";align-content:start;padding:var(--app-space-6) var(--app-space-4) var(--app-space-8)}
  .register-card{align-self:start;width:100%;padding:0}
  h1{font-size:var(--app-text-4xl)}
  .register-login{justify-self:stretch;margin-top:var(--app-space-6);padding-top:var(--app-space-5);border-top:1px solid var(--app-line);text-align:center}
  .register-help{justify-self:center;margin-top:var(--app-space-6);text-align:center}
  .register-form :deep(.t-input),.register-form :deep(.t-select .t-input){height:44px}
}
</style>
