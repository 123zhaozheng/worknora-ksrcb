import { get, patch, post, put } from '@/utils/request'
export type Unit = {id:string; name:string; organization_id?:string}
export type Candidate = {user_id:string;name:string;native_role?:string}
export type Assignment = {department_id:string;active:boolean;department_manager:boolean;can_create_library:boolean}
export type Person = Candidate & Assignment & {protected?:boolean}
export type Directory = { revision:number; organizations:Unit[]; departments:Unit[]; members:Person[] }
export const roles = ['reader','author','reviewer'] as const
export type LibraryRole = typeof roles[number]
export const roleNames:Record<LibraryRole,string> = {reader:'查阅已发布资料',author:'投稿',reviewer:'复核'}
export type DeptLibrary = {id:string;name:string;organization?:Unit;department:Unit;can_manage:boolean}
export type Collection = {revision:number;department?:Unit;can_create:boolean;libraries:DeptLibrary[]}
export type LibraryMember = Candidate & {roles:LibraryRole[];assignable_roles:LibraryRole[];additional_policy?:boolean}
const root='/api/v1/bank', directory=root+'/access/directory', libs=root+'/libraries'
const id=(v:string)=>encodeURIComponent(v)
function unpack<T>(r:{success?:boolean;data?:T}) { if(r?.success!==true || r.data===undefined || r.data===null) throw Error('未能确认结果');return r.data }
const read=async<T>(url:string, signal?:AbortSignal, params?:object)=>unpack<T>(await get(url,{params,signal}))
export const getDirectory=(s?:AbortSignal)=>read<Directory>(directory,s)
export const getCandidates=(q:string,s?:AbortSignal)=>read<Candidate[]>(directory+'/candidates',s,{q})
export async function saveUnit(kind:'organizations'|'departments', values:{revision:number;name:string;organization_id?:string}, unit?:string,signal?:AbortSignal) {
  return unpack<{revision:number;id?:string}>(await (unit?put:post)(directory+'/'+kind+(unit?'/'+id(unit):''),values,{signal}))
}
export const archiveUnit=async(kind:'organizations'|'departments',unit:string,revision:number,signal?:AbortSignal)=>unpack(await post(directory+'/'+kind+'/'+id(unit)+'/archive',{revision},{signal}))
export const saveMember=async(user:string,values:Assignment & {revision:number},signal?:AbortSignal)=>unpack(await put(directory+'/members/'+id(user),values,{signal}))
export const getDeptLibraries=(s?:AbortSignal)=>read<Collection>(libs,s)
export const saveDeptLibrary=async(name:string,revision:number,library:string,signal?:AbortSignal)=>unpack<{revision:number;library:DeptLibrary}>(await (library?patch:post)(libs+(library?'/'+id(library):''),{name,revision},{signal}))
export const getLibraryMembers=(library:string,s?:AbortSignal)=>read<{revision:number;members:LibraryMember[]}>(libs+'/'+id(library)+'/members',s)
export const setLibraryRoles=async(library:string,user:string,revision:number,roles:LibraryRole[],signal?:AbortSignal)=>unpack(await put(libs+'/'+id(library)+'/members/'+id(user),{revision,roles},{signal}))
export const getReviewers=(library:string,s?:AbortSignal)=>read<{reviewers:Candidate[]}>(libs+'/'+id(library)+'/reviewers',s)

export function issue(err:unknown):{status:number;message:string} {
 const e=err as {status?:number;$httpStatus?:number;code?:string;error?:{code?:string}}
 const status=e?.$httpStatus??e?.status??0
 const code=e?.error?.code??e?.code
 if(code==='bank_library_setup_required')return {status,message:'知识库设置未完成，请联系平台管理员完成工作区配置后再建库。'}
 if(status===403||status===404) return {status,message:'当前账号无法访问此项。如果工作需要，请联系部门管理员。'}
 if(code==='directory_not_empty') return {status,message:'仍有部门、人员、知识库或授权在使用，不能归档。'}
 if(code==='directory_duplicate') return {status,message:'这个名称已存在，请换一个名称。'}
 if(status===409) return {status,message:'信息已经变化或存在冲突。请刷新后核对，再决定是否重新提交。'}
 if(status===400||status===422) return {status,message:'请检查名称、人员和职责。调岗时需先清除原部门职责。'}
 return {status,message:'暂时未能确认结果。请刷新当前信息，不要重复提交。'}
}
