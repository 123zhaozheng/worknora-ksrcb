import { get, post } from '@/utils/request'

export type OrdinaryLibrary = { id:string; name:string }
export type OrdinaryHit = { kb_id:string; document_id:string; title:string; excerpt:string }
const validId=(value:unknown):value is string => typeof value==='string' && /^[A-Za-z0-9_-]{1,36}$/.test(value)
const object=(value:unknown):Record<string,unknown> => {
  if (value && typeof value==='object' && !Array.isArray(value)) return value as Record<string,unknown>
  throw new Error('Unexpected ordinary search response')
}
function rows(value:unknown):unknown[] {
  const response=object(value)
  if (response.success===true && Array.isArray(response.data)) return response.data
  throw new Error('Ordinary search service did not confirm success')
}
export async function getOrdinaryCandidates(tenant:number, signal?:AbortSignal):Promise<OrdinaryLibrary[]> {
  // Use the native, already authorized catalog. It excludes controlled libraries
  // before display. Do not mix other tenants, FAQs, wiki or ephemeral scopes.
  return rows(await get('/api/v1/knowledge-bases',{signal})).flatMap(value => {
    const row=object(value)
    if (row.tenant_id!==tenant || row.type!=='document' || row.is_temporary!==false ||
        !validId(row.id) || typeof row.name!=='string') return []
    return [{id:row.id,name:row.name}]
  })
}
export async function searchOrdinaryLibraries(kbIds:string[], query:string, signal?:AbortSignal):Promise<OrdinaryHit[]> {
  const length=Array.from(query).length
  if (!length||length>200||kbIds.length<1||kbIds.length>2||
      kbIds.some(id => !validId(id))||new Set(kbIds).size!==kbIds.length) throw new Error('Invalid ordinary search selection')
  const data=rows(await post('/api/v1/bank/ordinary/search',{kb_ids:kbIds,query},{signal}))
  if (data.length>20) throw new Error('Unexpected ordinary search result count')
  return data.map(value => {
    const row=object(value)
    if (!validId(row.kb_id)||!kbIds.includes(row.kb_id)||!validId(row.document_id)||
        typeof row.title!=='string'||typeof row.excerpt!=='string') throw new Error('Ordinary search result outside selected scope')
    return {kb_id:row.kb_id,document_id:row.document_id,title:row.title,excerpt:row.excerpt}
  })
}
