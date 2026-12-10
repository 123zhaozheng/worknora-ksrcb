import {get,post,put} from '@/utils/request'
export interface ManagedBankLibrary {kb_id:string;name:string;department_id:string;department_name:string}
export interface ManagedBankCatalogue {libraries:ManagedBankLibrary[]; departments:{id:string;name:string}[]}
export interface PublishedReader {user_id:string;name:string;assigned:boolean}
export interface PublishedAssignments {revision:number;candidates:PublishedReader[]}
const base='/api/v1/bank/access/enrolled-libraries'
const readers=(kb:string)=>base+'/'+encodeURIComponent(kb)+'/readers'
interface Reply<T> {success:boolean;data:T}
function confirmed<T>(r:Reply<T>):T {
  if(r.success!==true)throw new Error('服务未确认操作。')
  return r.data
}
export async function catalog(signal:AbortSignal){return confirmed(await get<Reply<ManagedBankCatalogue>>(base,{signal}))}
export async function create(department_id:string,name:string,signal:AbortSignal){confirmed(await post<Reply<unknown>>(base,{department_id,name},{signal}))}
export async function assignments(kb:string,signal:AbortSignal){return confirmed(await get<Reply<PublishedAssignments>>(readers(kb),{signal}))}
export async function assign(kb:string,user_id:string,assigned:boolean,revision:number,signal:AbortSignal){confirmed(await put<Reply<{kb_id:string;revision:number}>>(readers(kb),{user_id,assigned,revision},{signal}))}
