<script setup lang="ts">
import { useAuthStore } from '@/stores/auth'
import { getControlledIdentity } from '@/api/bankControlled'
import { useBankScope } from './useBankScope'
const auth=useAuthStore()
const {data,loading,problem,reload}=useBankScope(async signal=>{
 const x=await getControlledIdentity(signal)
 if(String(x.tenant_id)!==String(auth.effectiveTenantId))throw Error('身份已切换')
 return x
})
</script>
<template>
 <section v-if="data?.bank_directory_enabled||problem" class="bank-panel bank-profile" aria-labelledby="bank-profile-title">
  <h3 id="bank-profile-title">我的组织信息</h3>
  <p v-if="problem" role="status">暂时无法核实组织信息。 <button type="button" class="bank-btn" :disabled="loading" @click="reload()">重新加载</button></p>
  <p v-else-if="data?.assignment_status==='inactive'" role="status">任职已停用。如需恢复，请联系组织管理员。</p>
  <dl v-else-if="data"><div><dt>所属机构</dt><dd>{{data.organization?.name||'尚未分配'}}</dd></div>
    <div><dt>所属部门</dt><dd>{{data.department?.name||'尚未分配'}}</dd></div>
    <div><dt>当前职责</dt><dd>{{[data.directory_administrator?'组织管理员':'',data.department_manager?'部门知识库管理员':'',data.can_create_library&&!data.department_manager?'可创建部门库':''].filter(Boolean).join('、') || (data.employee?'部门员工':'未分配部门职责')}}</dd></div></dl>
  <p v-if="data&&!data.department?.name&&data.assignment_status!=='inactive'" class="bank-meta">需要分配或更正部门？请联系组织管理员。</p>
 </section>
</template>
<style src="./bank-ui.css"></style>
