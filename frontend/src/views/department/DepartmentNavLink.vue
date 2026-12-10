<script setup lang="ts">
import { onBeforeUnmount, shallowRef, watch } from 'vue'
import { approvedDepartment } from './bankAffiliation'
import { controlledHttpStatus,getControlledIdentity, type ControlledDepartment } from '@/api/bankControlled'
import { useAuthStore } from '@/stores/auth'
import { useDepartmentLabels } from './labels'

defineEmits<{navigate:[]}>()
const auth = useAuthStore(), labels = useDepartmentLabels()
const department = shallowRef<ControlledDepartment>()
let call: AbortController | undefined
watch([() => auth.currentUserId, () => auth.effectiveTenantId], async ([user, tenant]) => {
  call?.abort()
  const request = call = new AbortController()
  department.value = undefined
  if (!user || !tenant) return
  try {
    const identity = await getControlledIdentity(request.signal)
    if (!request.signal.aborted && String(identity.tenant_id) === String(tenant) && identity.employee) {
      department.value = identity.department
      if (department.value) return
    }
    if (String(identity.tenant_id)!==String(tenant)) return
  } catch(e) { if(![403,404].includes(controlledHttpStatus(e)??0)) return }
  if(request.signal.aborted)return
  try { const d=await approvedDepartment(user,tenant);if(!request.signal.aborted)department.value=d } catch { /* Unverified membership has no shortcut. */ }
}, {immediate:true, flush:'sync'})
onBeforeUnmount(() => call?.abort())
</script>
<template>
  <RouterLink v-if="department" data-testid="dept-nav" class="department-link" active-class="current"
    :to="{name:'departmentWorkspace'}" @click="$emit('navigate')">
    <t-icon name="root-list" size="19px" />
    <span><strong>{{ department.name || department.id }}</strong><small>{{ labels.workspace }}</small></span>
    <t-icon name="chevron-right" size="14px" />
  </RouterLink>
</template>
<style scoped>
.department-link{margin-top:12px;display:flex;gap:10px;align-items:center;padding:8px 10px;border-radius:6px;text-decoration:none;color:var(--library-ink)}
.department-link>span{display:grid;flex:1;min-width:0;gap:2px}.department-link strong{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:14px;font-weight:600}
.department-link small,.department-link>.t-icon{color:var(--library-muted)}.department-link small{font-size:12px}
.department-link.current,.department-link:hover{color:var(--library-on-active);background:var(--library-active)}
.department-link:focus-visible{outline:2px solid var(--library-on-active);outline-offset:-2px}
</style>
