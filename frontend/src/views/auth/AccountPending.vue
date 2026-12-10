<script setup lang="ts">
import {useRouter} from 'vue-router'
import {useAuthStore} from '@/stores/auth'
import {logout} from '@/api/auth'
const auth=useAuthStore(), router=useRouter()
async function leave(){try{await logout()}finally{auth.logout();await router.replace('/login')}}
</script>
<template><main class="pending-account"><section><h1>账号暂未启用</h1><p>请联系本行管理员确认注册审核结果。</p><button type="button" @click="leave">返回登录</button></section></main></template>
<style scoped>.pending-account{min-height:100vh;display:grid;place-items:center;padding:var(--app-space-6);color:#163527;background:#f8faf8}.pending-account section{max-width:380px}.pending-account button{min-height:40px;background:#265c43;color:white;border:0;border-radius:var(--app-radius-md);padding:0 var(--app-space-5);cursor:pointer}</style>
