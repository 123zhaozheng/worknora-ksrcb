import {getCurrentUser} from '@/api/auth'
import type {ControlledDepartment} from '@/api/bankControlled'

// A registration form, cached profile or department name is not evidence of membership.
export async function approvedDepartment(user:string,tenant:string|number):Promise<ControlledDepartment|undefined>{
  const me=await getCurrentUser()
  if(!me.success || me.data?.user.id!==user || String(me.data.user.tenant_id)!==String(tenant)) return
  const d=me.data.user.bank_department
  return d?.id && d.name ? {id:d.id,name:d.name} : undefined
}
