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

// ── 连接：一个应用一个地址和令牌，覆盖多个可见知识库 ─────────────────────────
export type LibraryKind='personal'|'published'
export const connectorModes=['hybrid','semantic','keyword','literal'] as const
export type ConnectorMode=(typeof connectorModes)[number]
export const connectorActions=['list_documents','search_knowledge','read_document','add_document','update_document'] as const
export type ConnectorAction=(typeof connectorActions)[number]
export type ConnectorLibrary={
 kb_id:string;title:string;kind:LibraryKind;read_only?:boolean
 /** 仅实际装配新版管理协议时由 GET /libraries 标记。 */
 schema_version?:2
 available_modes?:string[]
 allowed_actions?:string[]
 rerank_available?:boolean
 /** GET /connections 的 v2 逐库存储意图与可选的实际可用信息。 */
 actions?:string[]
 modes?:string[]
 allow_rerank?:boolean
}
export type Connection={id:string;app_name:string;tools?:PersonalTool[];libraries:ConnectorLibrary[];expires_at:string;revoked_at?:string;legacy?:boolean;schema_version?:2}
export type ConnectionTicket={connection:Connection;path:string;token:string}
export type ConnectorLibraryGrant={kb_id:string;actions:ConnectorAction[];modes:ConnectorMode[];allow_rerank:boolean}
export type CreateConnectionV2Request={schema_version:2;app_name:string;libraries:ConnectorLibraryGrant[]}
export async function listConnectorLibraries():Promise<ConnectorLibrary[]> {
 const r=await get(path+'/libraries');if(!r.success||!Array.isArray(r.data))throw Error('可见知识库暂不可用');return r.data
}
export async function listConnections():Promise<Connection[]> {
 const r=await get(path+'/connections');if(!r.success||!Array.isArray(r.data))throw Error('连接列表暂不可用');return r.data
}
export async function createConnection(app_name:string,kb_ids:string[],tools:PersonalTool[]):Promise<ConnectionTicket>
export async function createConnection(request:CreateConnectionV2Request):Promise<ConnectionTicket>
export async function createConnection(app_name_or_request:string|CreateConnectionV2Request,kb_ids?:string[],tools?:PersonalTool[]):Promise<ConnectionTicket> {
 const payload=typeof app_name_or_request==='string'
  ? {app_name:app_name_or_request,kb_ids,tools}
  : {
    schema_version:2 as const,
    app_name:app_name_or_request.app_name,
    libraries:app_name_or_request.libraries.map(({kb_id,actions,modes,allow_rerank})=>({
     kb_id,actions:[...actions],modes:[...modes],allow_rerank:Boolean(allow_rerank),
    })),
   }
 const r=await post(path+'/connections',payload)
 if(!r.success||!r.data?.connection?.id||r.data.path!=='/bank-mcp/'+r.data.connection.id||!r.data.token)throw Error('未取得连接信息')
 return {connection:r.data.connection,path:r.data.path,token:r.data.token}
}
export async function revokeConnection(id:string){const r=await del(path+'/connections/'+encodeURIComponent(id));if(!r.success)throw Error('撤销未确认')}
