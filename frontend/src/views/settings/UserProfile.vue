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
      <!-- 用户名 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('tenant.api.usernameLabel') }}</label>
        </div>
        <div class="setting-control">
          <span class="info-value">{{ userInfo?.username || '-' }}</span>
        </div>
      </div>

      <!-- 邮箱 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('tenant.api.emailLabel') }}</label>
        </div>
        <div class="setting-control">
          <span class="info-value">{{ userInfo?.email || '-' }}</span>
        </div>
      </div>

      <div class="setting-row">
        <div class="setting-info"><label>所属部门</label></div>
        <div class="setting-control"><span class="info-value">{{departmentName || (userInfo?.is_system_admin?'系统管理员（不隶属部门）':'未分配')}}</span></div>
      </div>

      <!-- 修改密码 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('bankAdmin.login.password') }}</label>
        </div>
        <div class="setting-control setting-password">
          <p id="password-impact" class="desc">
            {{ oidcOnlyLogin
              ? $t('userProfile.changePassword.oidcOnlyDescription')
              : $t('userProfile.changePassword.description') }}
          </p>
          <template v-if="!oidcOnlyLogin">
            <t-button aria-describedby="password-impact" variant="outline" @click="passwordDialogVisible = true">{{ $t('userProfile.changePassword.label') }}</t-button>
            <t-dialog attach="body" placement="center" :visible="passwordDialogVisible" destroy-on-close
              :header="$t('userProfile.changePassword.label')" width="min(var(--app-dialog-sm), calc(100vw - 32px))"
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
        </div>
      </div>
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

watch(passwordDialogVisible, (open) => {
  if (!open) {
    resetPasswordForm()
    return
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

<style lang="less" scoped>
@import (reference) '@/components/css/settings-section.less';

.user-profile {
  width: 100%;
  max-width: var(--app-settings-max);
}

.section-header {
  .settings-section-header();
}

.loading-inline {
  display: flex;
  align-items: center;
  gap:var(--app-space-3);
  padding:var(--app-space-10) 0;
  justify-content: center;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
}

.error-inline {
  padding:var(--app-space-5) 0;
}

.settings-group {
  .settings-group();
}

.setting-row {
  .setting-row();
}

.setting-info {
  .setting-info();
}

.setting-control {
  .setting-control();

  .info-value {
    font-size: var(--app-text-base);
    color: var(--td-text-color-primary);
    text-align: left;
    overflow-wrap: anywhere;
  }

  .info-value--muted {
    color: var(--td-text-color-placeholder);
  }

}

@media (max-width: 720px) {
  .setting-row { gap: var(--app-space-3); }
  .setting-control { max-width: 75%; }
}

.password-dialog-hint {
  margin:0 0 var(--app-space-3);
  font-size: var(--app-text-md);
  line-height: 1.55;
  color: var(--td-text-color-secondary);
}

.password-dialog-form {
  :deep(.t-form__controls > .t-input__extra) { position: static; white-space: normal; }
  :deep(.t-form__item) {
    margin-bottom:var(--app-space-4);

    &:last-child {
      margin-bottom:var(--app-space-1);
    }
  }
}

.section-header :deep(h2) {
  font-size: var(--app-page-title);
  line-height: 1.3;
  color: var(--app-ink);
}
.settings-group {
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  background: var(--app-surface);
  box-shadow: none;
}
.setting-row { display: grid; grid-template-columns: minmax(80px, 20%) minmax(0, 1fr); }
.setting-info, .setting-control { max-width: none; }
.setting-control { justify-content: flex-start; }
.setting-password { align-items: center; flex-wrap: wrap; gap: var(--app-space-3); }
.setting-password .desc { margin: 0; color: var(--app-ink-2); font-size: var(--app-text-sm); }
@media (max-width: 480px) {
  .setting-row { grid-template-columns: minmax(0, 1fr); gap: var(--app-space-1); }
}
</style>
