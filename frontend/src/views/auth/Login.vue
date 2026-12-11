<template>
  <main class="auth-layout">
    <header class="brand"><span class="brand-mark" aria-hidden="true"><t-icon name="book-open" size="18px" /></span>昆小知</header>
    <section class="auth-card" aria-labelledby="auth-title">
      <h1 id="auth-title">{{ !isRegistration ? '登录' : policy?.stage === 'first_admin' ? '创建首位管理员' : '注册账号' }}</h1>

      <template v-if="!isRegistration">
        <p class="lede">行内知识库，按部门管理与授权</p>
        <p v-if="receipt" role="status" class="receipt">{{ receipt }}</p>
        <form @submit.prevent="signIn">
          <label for="login-email">工作邮箱</label>
          <input id="login-email" v-model.trim="email" type="email" autocomplete="username" required maxlength="255" />
          <label for="login-password">密码</label>
          <input id="login-password" v-model="password" type="password" autocomplete="current-password" required />
          <p v-if="error" role="alert">{{ error }}</p>
          <button class="primary" :disabled="busy"><t-icon :name="busy ? 'loading' : 'login'" size="18px" aria-hidden="true" />{{ busy ? '登录中…' : '登录' }}</button>
        </form>
        <router-link v-if="registrationOpen" class="secondary" to="/register"><t-icon name="user-add" size="18px" aria-hidden="true" />注册账号</router-link>
        <p v-else-if="policy?.stage === 'setup_locked'" class="hint">首次设置尚未开放，请联系部署管理员。</p>
        <button v-else-if="!config && !checking" class="text-button" @click="loadPolicy">重新检查注册状态</button>
      </template>

      <template v-else>
        <p v-if="checking && !config" class="hint" role="status">正在查看注册状态…</p>
        <template v-else-if="!config || !policy">
          <p class="hint" role="status">暂时无法获取注册信息。</p>
          <button class="secondary" @click="loadPolicy">重试</button>
        </template>
        <p v-else-if="!registrationOpen" class="hint">{{ policy.stage === 'setup_locked' ? '首次设置尚未开放，请联系部署管理员。' : '当前未开放注册，请联系管理员。' }}</p>
        <template v-else-if="policy.stage === 'employee' && !policy.departments.length">
          <p class="hint">暂无可选部门，请联系管理员添加部门后再注册。</p>
          <button class="secondary" :disabled="checking" @click="loadPolicy">刷新部门</button>
        </template>
        <template v-else>
          <p class="intro">{{ policy.stage === 'first_admin' ? '此账号用于管理部门和核验员工注册。' : '选择所属部门，核验后即可登录。' }}</p>
          <form @submit.prevent="signUp">
            <label for="reg-name">姓名或用户名</label>
            <input id="reg-name" v-model.trim="name" autocomplete="name" minlength="2" maxlength="50" required />
            <template v-if="policy.stage === 'employee'">
              <label for="reg-department">所属部门</label>
              <select id="reg-department" v-model="departmentID" required>
                <option disabled value="">请选择部门</option>
                <option v-for="d in policy.departments" :key="d.id" :value="d.id">{{ d.name }}</option>
              </select>
            </template>
            <label for="reg-email">工作邮箱</label>
            <input id="reg-email" v-model.trim="email" type="email" autocomplete="email" maxlength="255" required />
            <label for="reg-password">设置密码</label>
            <input id="reg-password" v-model="password" type="password" autocomplete="new-password" minlength="8" maxlength="32" required aria-describedby="password-rule" />
            <small id="password-rule">{{ config.complex_password_enabled ? '8–32 位，含大小写字母、数字和特殊字符' : '8–32 位，含字母和数字' }}</small>
            <label for="reg-confirm">确认密码</label>
            <input id="reg-confirm" v-model="confirmation" type="password" autocomplete="new-password" required />
            <p v-if="error" role="alert">{{ error }}</p>
            <button class="primary" :disabled="busy || checking">{{ busy ? '正在提交…' : policy.stage === 'first_admin' ? '创建管理员账号' : '提交注册申请' }}</button>
          </form>
        </template>
        <router-link class="back" to="/login">返回登录</router-link>
      </template>
    </section>
  </main>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getAuthConfig, login, register, userInfoFromApi, type AuthConfigResponse } from '@/api/auth'
import { useAuthStore } from '@/stores/auth'
import { PASSWORD_SPECIAL_CHAR_REGEX } from '@/utils/passwordPolicy'

const route = useRoute(), router = useRouter(), auth = useAuthStore()
const isRegistration = computed(() => route.path === '/register')
const config = ref<AuthConfigResponse | null>(null)
const policy = computed(() => config.value?.bank_registration)
const registrationOpen = computed(() => config.value?.registration_mode === 'self_serve' &&
  (policy.value?.stage === 'employee' || policy.value?.stage === 'first_admin'))
const checking = ref(false), busy = ref(false), error = ref(''), receipt = ref('')
const name = ref(''), email = ref(''), password = ref(''), confirmation = ref(''), departmentID = ref('')
let version = 0
async function loadPolicy() {
  const current = ++version
  checking.value = true
  try {
    const response = await getAuthConfig()
    if (current !== version) return
    config.value = response.success ? response : null
    if (!policy.value?.departments.some(d => d.id === departmentID.value)) departmentID.value = ''
  } finally { if (current === version) checking.value = false }
}
watch(isRegistration, () => {
  error.value = ''; password.value = ''; confirmation.value = ''
  if (isRegistration.value) receipt.value = ''
  void loadPolicy()
}, { immediate:true })

async function signIn() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    const res = await login({ email:email.value, password:password.value })
    if (!res.success || !res.user || !res.token) { error.value = '邮箱或密码不正确，或账号尚未开通。'; return }
    const tenant = res.active_tenant ?? res.tenant
    auth.setUser(userInfoFromApi(res.user, tenant?.id)); auth.setToken(res.token)
    if (res.refresh_token) auth.setRefreshToken(res.refresh_token)
    auth.setMemberships(res.memberships ?? [])
    auth.setSelectedTenant(null, null)
    if (tenant) {
      auth.setTenant({ id:String(tenant.id), name:tenant.name, owner_id:res.user.id, created_at:tenant.created_at || '', updated_at:tenant.updated_at || '' })
    } else auth.setTenant(null)
    if (!await auth.refreshFromAuthMe()) { auth.logout(); error.value = '未能确认登录状态，请重试。'; return }
    await router.replace('/platform/knowledge-bases')
  } finally { busy.value = false }
}

async function signUp() {
  if (busy.value || checking.value || !registrationOpen.value || !policy.value) return
  const employee = policy.value.stage === 'employee'
  if (employee && !policy.value.departments.some(d => d.id === departmentID.value)) { error.value = '请选择当前在用的部门。'; return }
  if (password.value !== confirmation.value) { error.value = '两次输入的密码不一致。'; return }
  if (!/[a-zA-Z]/.test(password.value) || !/\d/.test(password.value) || (config.value?.complex_password_enabled &&
    (!/[a-z]/.test(password.value) || !/[A-Z]/.test(password.value) || !PASSWORD_SPECIAL_CHAR_REGEX.test(password.value)))) {
    error.value = '密码不符合要求，请按上方提示修改。'; return
  }
  busy.value = true; error.value = ''
  try {
    const res = await register({ username:name.value, email:email.value, password:password.value, ...(employee ? { department_id:departmentID.value } : {}) })
    if (!res.success) { error.value = res.message || '提交失败，请确认注册信息。'; await loadPolicy(); return }
    receipt.value = res.registration_status === 'first_admin' ? '管理员账号已创建，请登录。' : '申请已提交。管理员核验部门后，即可登录。'
    password.value = ''; confirmation.value = ''; departmentID.value = ''; name.value = ''
    await router.replace('/login')
  } finally { busy.value = false }
}
</script>

<style scoped>
/* 登录：浅底上一张 400px 的表单面，品牌在左上，字段与主按钮同高同宽。 */
.auth-layout{min-height:100vh;box-sizing:border-box;display:flex;flex-direction:column;padding:0 var(--app-space-6) var(--app-space-10);background:var(--app-bg);color:var(--app-ink)}
.brand{display:flex;align-items:center;gap:var(--app-space-2);height:64px;font-size:var(--app-text-xl);font-weight:600}
.brand-mark{display:grid;place-items:center;width:32px;height:32px;border-radius:var(--app-radius-md);color:var(--td-text-color-anti);background:var(--td-brand-color)}
.auth-card{box-sizing:border-box;width:min(100%,400px);margin:auto;padding:var(--app-space-8);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);background:var(--app-surface);box-shadow:0 1px 2px color-mix(in srgb,var(--app-ink) 5%,transparent),0 8px 24px color-mix(in srgb,var(--app-ink) 6%,transparent)}
h1{margin:0 0 var(--app-space-1);font-size:var(--app-page-title);font-weight:600;line-height:1.3}
.lede{margin:0 0 var(--app-space-2);color:var(--app-ink-2);font-size:var(--app-text-base);line-height:22px}
form{display:flex;flex-direction:column}
.intro,.hint,.receipt{margin:var(--app-space-2) 0 var(--app-space-4);color:var(--app-ink-2);line-height:1.6;font-size:var(--app-text-base)}
.receipt{padding:var(--app-space-2) var(--app-space-3);border-radius:var(--app-radius-md);background:var(--app-selected);color:var(--app-on-selected)}
label{margin:var(--app-space-4) 0 var(--app-space-1);font-size:var(--app-text-base);font-weight:500}
input,select,button,.secondary{font:inherit;box-sizing:border-box;width:100%;min-height:40px;border-radius:var(--app-radius-md)}
input,select{padding:0 var(--app-space-3);background:var(--app-surface);border:1px solid var(--app-line-strong);color:var(--app-ink);transition:border-color var(--app-motion-fast) ease,box-shadow var(--app-motion-fast) ease}
input:hover,select:hover{border-color:var(--app-ink-3)}
input:focus,select:focus{outline:0;border-color:var(--td-brand-color);box-shadow:0 0 0 3px var(--td-brand-color-focus)}
small{margin:var(--app-space-1) 0 0;font-size:var(--app-text-sm);line-height:1.4;color:var(--app-ink-3)}
button:focus-visible,a:focus-visible{outline:2px solid var(--td-brand-color);outline-offset:2px}
button,.secondary{cursor:pointer;font-weight:500}
.primary{display:inline-flex;align-items:center;justify-content:center;gap:var(--app-space-2);margin-top:var(--app-space-6);border:0;background:var(--td-brand-color);color:var(--td-text-color-anti);transition:background-color var(--app-motion-fast) ease}
.primary:hover{background:var(--td-brand-color-hover)}
button:disabled{opacity:.65;cursor:wait}
.secondary{display:flex;align-items:center;justify-content:center;gap:var(--app-space-2);margin-top:var(--app-space-3);border:1px solid var(--app-line);background:var(--app-surface);color:var(--app-ink);text-decoration:none;transition:background-color var(--app-motion-fast) ease}
.secondary:hover{background:var(--app-hover)}
.back,.text-button{display:inline-block;margin-top:var(--app-space-4);color:var(--app-on-selected);font-size:var(--app-text-base)}
.text-button{min-height:0;width:auto;padding:0;border:0;background:none;text-align:left;text-decoration:underline}
[role=alert]{margin:var(--app-space-3) 0 0;color:var(--td-error-color);font-size:var(--app-text-base)}
@media(min-width:768px){.brand{padding-left:2vw}}
@media(max-width:480px){.auth-layout{padding:0 var(--app-space-4) var(--app-space-8)}.auth-card{padding:var(--app-space-6) var(--app-space-5)}}
</style>
