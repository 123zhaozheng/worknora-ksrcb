import {get, patch, post} from '@/utils/request'
export type BankDepartment = {id:string;name:string;enabled:boolean}
export type BankEnrollment = {id:string;username:string;email:string;department_id:string;department_name:string;status:'pending';created_at:string}
const base='/api/v1/system/admin/bank'
interface Reply<T=unknown> { success:boolean; data:T }
function confirm<T>(reply:Reply<T>) {
  if(reply.success!==true) throw new Error('服务未确认操作。')
  return reply.data
}
export async function bankDirectory(signal:AbortSignal) {
  const [d,e] = await Promise.all([get<Reply<BankDepartment[]>>(base+'/departments',{signal}),get<Reply<BankEnrollment[]>>(base+'/enrollments',{signal})])
  return {departments:confirm(d),enrollments:confirm(e)}
}
export async function createDepartment(name:string) { confirm(await post<Reply>(base+'/departments',{name})) }
export async function setDepartmentStatus(id:string,enabled:boolean) { confirm(await patch<Reply>(base+'/departments/'+encodeURIComponent(id),{enabled})) }
export async function decideEnrollment(id:string,decision:'approve'|'reject') { confirm(await post<Reply>(base+'/enrollments/'+encodeURIComponent(id)+'/'+decision)) }
