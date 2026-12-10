import {del,get,post} from '@/utils/request'
export const readTools={list_knowledge_bases:'查看知识库信息',list_documents:'列出文档',grep_chunks:'检索段落',read_document:'读取文档'} as const
export const writeTools={add_document:'添加草稿',update_document:'修改本连接创建的草稿',delete_document:'删除本连接创建的草稿'} as const
export const publishedTools={list_published_documents:'列出已发布资料',search_published:'检索已发布资料',read_published_excerpt:'读取已授权的发布片段'} as const
export type ScopeKind='personal'|'published'
export type PersonalTool=keyof typeof readTools|keyof typeof writeTools|keyof typeof publishedTools
export type PersonalGrant={scope_kind?:ScopeKind;id:string;kb_id:string;app_name:string;tools:PersonalTool[];expires_at:string}
const path='/api/v1/bank/connector-grants'
export async function listPersonalGrants():Promise<PersonalGrant[]> {const r=await get(path);if(!r.success||!Array.isArray(r.data))throw Error('授权列表暂不可用');return r.data}
export async function createPersonalGrant(kb_id:string,app_name:string,tools:PersonalTool[],scope_kind:ScopeKind='personal'):Promise<{grant:PersonalGrant;path:string;token:string}> {
 const r=await post(path,{kb_id,app_name,tools,scope_kind})
 if(!r.success||!r.data?.grant?.id||r.data.path!=='/bank-mcp/'+r.data.grant.id||!r.data.token)throw Error('未取得连接信息')
 return {grant:r.data.grant,path:r.data.path,token:r.data.token}
}
export async function revokePersonalGrant(id:string){const r=await del(path+'/'+encodeURIComponent(id));if(!r.success)throw Error('撤销未确认')}

export async function eligiblePublishedLibraries():Promise<{kb_id:string;title:string}[]> {
 const r=await get(path+'/eligible-libraries');if(!r.success||!Array.isArray(r.data))throw Error('可授权的发布资料暂不可用');return r.data
}
