<template>
  <div class="user-profile">
    <div class="section-header">
      <h2>我的账号</h2>
    </div>

    <!-- Loading -->
    <div v-if="loading" class="loading-inline">
      <t-loading size="small" />
      <span>{{ $t('tenant.loadingInfo') }}</span>
    </div>

    <!-- Error -->
    <div v-else-if="error" class="error-inline">
      <t-alert theme="error" :message="error">
        <template #operation>
          <t-button size="small" @click="loadInfo">{{ $t('tenant.retry') }}</t-button>
        </template>
      </t-alert>
    </div>

    <!-- Content -->
    <div v-else class="settings-group">
      <div class="setting-row profile-id">
        <div class="profile-initial" aria-hidden="true">{{ Array.from(userInfo?.username?.trim() || '·')[0] }}</div>
        <div>
          <strong>{{ userInfo?.username || '-' }}</strong>
          <span>{{ userInfo?.email || '-' }}</span>
        </div>
      </div>
      <dl class="setting-row profile-dept">
        <dt>所属部门</dt>
        <dd>
          <KxzIcon name="usergroup" size="18px" aria-hidden="true" />
          {{ departmentName || (userInfo?.is_system_admin ? '系统管理员（不隶属部门）' : '未分配') }}
        </dd>
      </dl>
      <section class="profile-security">
        <div class="setting-row">
          <h3>登录密码</h3>
          <t-button v-if="!oidcOnlyLogin" ref="changeButton" aria-describedby="password-impact"
            variant="outline" @click="passwordDialogVisible = true">{{ $t('userProfile.changePassword.label') }}</t-button>
        </div>
        <p id="password-impact">
          {{ oidcOnlyLogin
            ? $t('userProfile.changePassword.oidcOnlyDescription')
            : $t('userProfile.changePassword.description') }}
        </p>
        <template v-if="!oidcOnlyLogin">
          <t-dialog attach="body" placement="center" :visible="passwordDialogVisible" destroy-on-close
            :header="$t('userProfile.changePassword.label')" width="min(432px, calc(100vw - 32px))"
            class="profile-dialog" @opened="focusPassword" @closed="returnToSecurity"
            :close-on-overlay-click="!passwordSubmitting" :close-on-esc-keydown="!passwordSubmitting"
            :cancel-btn="{ content: $t('common.cancel'), disabled: passwordSubmitting }"
            :confirm-btn="{ content: $t('userProfile.changePassword.submit'), loading: passwordSubmitting }"
            @close="closePasswordDialog" @confirm="submitPasswordChange">
            <p class="password-dialog-hint">{{ $t('userProfile.changePassword.description') }}</p>
            <t-form
              ref="passwordFormRef"
              :data="passwordForm"
              :rules="passwordRules"
              label-align="top"
              class="password-dialog-form"
              @submit.prevent
            >
              <t-form-item :label="$t('userProfile.changePassword.currentLabel')" name="oldPassword">
                <t-input
                  v-model="passwordForm.oldPassword"
                  type="password"
                  autocomplete="current-password"
                  :disabled="passwordSubmitting"
                  :placeholder="$t('userProfile.changePassword.currentPlaceholder')"
                />
              </t-form-item>
              <t-form-item :label="$t('userProfile.changePassword.newLabel')" name="newPassword">
                <t-input
                  v-model="passwordForm.newPassword"
                  type="password"
                  autocomplete="new-password"
                  :disabled="passwordSubmitting"
                  :placeholder="$t('userProfile.changePassword.newPlaceholder')"
                />
              </t-form-item>
              <t-form-item :label="$t('userProfile.changePassword.confirmLabel')" name="confirmPassword">
                <t-input
                  v-model="passwordForm.confirmPassword"
                  type="password"
                  autocomplete="new-password"
                  :disabled="passwordSubmitting"
                  :placeholder="$t('userProfile.changePassword.confirmPlaceholder')"
                  @enter="submitPasswordChange"
                />
              </t-form-item>
            </t-form>
          </t-dialog>
        </template>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, watch } from 'vue'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import type { FormInstanceFunctions, FormRule } from 'tdesign-vue-next'
import {
  getCurrentUser,
  getAuthConfig,
  changePassword,
  logout as logoutApi,
  type UserInfo,
} from '@/api/auth'
import { useBankMe } from '@/api/bankSpace'
import { useAuthStore } from '@/stores/auth'
import { useI18n } from 'vue-i18n'
import { newPasswordRules } from '@/utils/passwordPolicy'

const { t } = useI18n()
const router = useRouter()
const authStore = useAuthStore()

const userInfo = ref<UserInfo | null>(null)
const departmentName=ref('')
const complexPasswordEnabled = ref(false)
const loading = ref(true)
const error = ref('')

const changeButton = ref<{ $el: HTMLButtonElement }>()
function returnToSecurity() {
  changeButton.value?.$el.focus({ preventScroll: true })
}
function focusPassword() {
  document.querySelector<HTMLInputElement>('.password-dialog-form input')?.focus()
}

const passwordDialogVisible = ref(false)
const passwordFormRef = ref<FormInstanceFunctions | null>(null)
const passwordSubmitting = ref(false)
const passwordForm = reactive({
  oldPassword: '',
  newPassword: '',
  confirmPassword: '',
})

const loadPasswordPolicy = async () => {
  try {
    const resp = await getAuthConfig()
    complexPasswordEnabled.value = !!resp.complex_password_enabled
  } catch {
    complexPasswordEnabled.value = false
  }
}

const oidcOnlyLogin = computed(
  () => userInfo.value?.preferences?.oidc_only_login === true,
)

watch(passwordDialogVisible, (open, _, onCleanup) => {
  if (!open) {
    resetPasswordForm()
    return
  }
  // The password form is teleported to <body>. Keep navigation and the
  // parent close button out of both the Tab order and the accessibility tree.
  const frame = changeButton.value?.$el.closest<HTMLElement>('.settings-modal')
  if (frame && !frame.inert) {
    frame.inert = true
    onCleanup(() => { frame.inert = false })
  }
  resetPasswordForm()
  void loadPasswordPolicy()
})

const passwordRules = computed<Record<string, FormRule[]>>(() => ({
  oldPassword: [
    { required: true, message: t('userProfile.changePassword.currentRequired'), type: 'error' },
  ],
  newPassword: newPasswordRules(t, complexPasswordEnabled.value, [
    {
      validator: (val: string) => val !== passwordForm.oldPassword,
      message: t('userProfile.changePassword.sameAsCurrent'),
      type: 'error',
    },
  ]),
  confirmPassword: [
    { required: true, message: t('auth.confirmPasswordRequired'), type: 'error' },
    {
      validator: (val: string) => val === passwordForm.newPassword,
      message: t('auth.passwordMismatch'),
      type: 'error',
      trigger: 'blur',
    },
  ],
}))

const loadInfo = async () => {
  try {
    loading.value = true
    error.value = ''
    const resp = await getCurrentUser()
    if ((resp as any).success && resp.data) {
      userInfo.value = resp.data.user
      departmentName.value = userInfo.value.bank_department?.name || ''
      void useBankMe().ensure().then(me=>{
        if(me?.department?.name) departmentName.value=me.department.name
      })
    } else {
      error.value = resp.message || t('tenant.messages.fetchFailed')
    }
  } catch (err: any) {
    error.value = err?.message || t('tenant.messages.networkError')
  } finally {
    loading.value = false
  }
}

const resetPasswordForm = () => {
  passwordForm.oldPassword = ''
  passwordForm.newPassword = ''
  passwordForm.confirmPassword = ''
  passwordFormRef.value?.clearValidate?.()
}

const closePasswordDialog = () => {
  if (passwordSubmitting.value) return
  passwordDialogVisible.value = false
  resetPasswordForm()
}

const submitPasswordChange = async () => {
  if (passwordSubmitting.value) return
  const result = await passwordFormRef.value?.validate?.()
  if (result !== true) return

  passwordSubmitting.value = true
  try {
    const resp = await changePassword({
      old_password: passwordForm.oldPassword,
      new_password: passwordForm.newPassword,
    })
    if (!resp.success) {
      MessagePlugin.error(resp.message || t('userProfile.changePassword.failed'))
      return
    }

    passwordDialogVisible.value = false
    MessagePlugin.success(t('userProfile.changePassword.success'))
    resetPasswordForm()

    // Backend revokes all sessions on success; mirror that locally and
    // force a fresh login with the new credential.
    try {
      await logoutApi()
    } catch {
      /* ignore — local cleanup still proceeds */
    }
    authStore.logout()
    router.push('/login')
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('userProfile.changePassword.failed'))
  } finally {
    passwordSubmitting.value = false
  }
}

onMounted(loadInfo)
</script>

<style scoped>
.user-profile {
  overflow-wrap: anywhere;
  font-size: var(--app-text-base);
  line-height: 22px;
  color: var(--kx-ink);
}
.section-header h2 {
  margin: 0 0 32px;
  font-size: var(--app-text-2xl);
  line-height: 28px;
  letter-spacing: 0;
  font-weight: 600;
}
.loading-inline, .setting-row, .profile-dept dd { display: flex; align-items: center; gap: 8px; }
.profile-id { gap: 16px; padding-bottom: 24px; border-bottom: 1px solid var(--kx-line); }
.profile-initial {
  display: grid;
  place-items: center;
  width: 56px;
  height: 56px;
  flex: none;
  color: var(--kx-jade);
  background: var(--kx-on);
  border-radius: 50%;
  font-size: var(--kx-initial);
  font-weight: 500;
}
.profile-id strong { font-size: var(--kx-profile-name); line-height: 26px; font-weight: 600; }
.profile-id span { display: block; margin-top: 3px; color: var(--kx-sub); }
.profile-dept { margin: 0; min-height: 72px; gap: 24px; border-bottom: 1px solid var(--kx-line); }
.profile-dept dt { color: var(--kx-sub); flex: 0 0 88px; }
.profile-dept dd { margin: 0; font-weight: 500; }
.profile-dept dd :deep(svg) { flex: none; color: var(--kx-jade); }
.profile-security { padding-top: 28px; }
.profile-security .setting-row { justify-content: space-between; }
.profile-security h3 { margin: 0; font: 600 var(--app-text-lg)/24px var(--kx-font); }
.profile-security p { margin: 8px 0 0; color: var(--kx-sub); }
.profile-security .t-button { height: 36px; padding-inline: 12px; border-color: var(--kx-edge); }

.password-dialog-hint { margin: 0; color: var(--kx-sub); font-size: var(--app-text-sm); line-height: 20px; }
.password-dialog-form { margin-top: 14px; }
.password-dialog-form :deep(.t-form__item:not(:last-of-type)) { margin-bottom: 14px; }
.password-dialog-form :deep(.t-form__label) { height: auto; line-height: 20px; padding-bottom: 8px; }
.password-dialog-form :deep(.t-input) { height: 40px; }
.password-dialog-form :deep(.t-input__tips) { margin-top: 8px; font-size: var(--app-text-sm); line-height: 20px; }
@media (max-width: 720px) {
  .section-header h2 { margin-bottom: 20px; }
  .profile-initial { width: 44px; height: 44px; font-size: var(--kx-profile-name); }
  .profile-dept { gap: 12px; }
  .profile-dept dt { flex-basis: 65px; }
}
@media (max-width: 720px), (pointer: coarse) {
  .profile-security .t-button { height: 44px; }
}
</style>
<style>
.profile-dialog .t-dialog__modal-default {
  padding: 24px;
  max-height: calc(100vh - 32px);
}
.profile-dialog .t-dialog__mask { background: #181a174d; }
.profile-dialog .t-dialog__close {
  flex: none;
  box-sizing: border-box;
  width: 32px;
  height: 32px;
  margin: -4px;
  font-size: var(--app-text-dialog);
}
.profile-dialog .t-dialog__footer .t-button:first-child { border: 1px solid var(--kx-line); background: transparent; }
.profile-dialog .t-dialog__footer .t-button:first-child:is(:hover, :focus-visible) { background: var(--kx-hover); }
.profile-dialog .t-dialog__header { font-size: var(--app-text-lg); line-height: 24px; }
.profile-dialog .t-dialog__body { padding-block: 14px 0; }
.profile-dialog .t-dialog__footer { margin: 24px 0 0; padding: 0; }
.profile-dialog .t-dialog__footer .t-button + .t-button { margin-left: 10px; }
@media (max-width: 720px), (pointer: coarse) {
  .profile-dialog .t-dialog__footer .t-button { min-height: 44px; }
}
</style>
