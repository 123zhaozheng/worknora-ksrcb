import assert from 'node:assert/strict'
import test from 'node:test'
import type { McpEndpointToolCatalog } from '../../api/mcp-endpoint'
import { groupKnowledgeTools, summarizeEndpoints } from './catalog'

const catalog: McpEndpointToolCatalog = {
  groups:['retrieve', 'chat', 'wiki', 'ingest'],
  tools:[
    {name:'read_document',group:'retrieve',destructive:false},
    {name:'ask',group:'chat',destructive:false},
    {name:'search_knowledge',group:'retrieve',destructive:false},
    {name:'wiki_search',group:'wiki',destructive:false},
    {name:'delete_document',group:'ingest',destructive:true},
  ],
  default_tools:['read_document','wiki_search'],
}
const names = (groups: ReturnType<typeof groupKnowledgeTools>) => groups.flatMap(g => g.tools.map(t => t.name))

test('a native catalog exposes knowledge writes, not chat or invented tools', () => {
  assert.deepEqual(names(groupKnowledgeTools(catalog,null,false)), ['read_document','search_knowledge','wiki_search','delete_document'])
})

test('only actual enabled endpoint assignments count, not server defaults or disabled entries', () => {
  const scope = summarizeEndpoints([
    {enabled:false,tools:['wiki_search'],knowledge_base_ids:[]},
    {enabled:true,tools:['search_knowledge','retired_tool'],knowledge_base_ids:['demo-1']},
  ])
  assert.deepEqual(names(groupKnowledgeTools(catalog,scope,true)), ['search_knowledge'])
  assert.deepEqual(groupKnowledgeTools(catalog,null,true), [])
})

test('scope across enabled endpoints uses the broadest configured scope without carrying client details', () => {
  const some = {enabled:true,tools:['read_document','wiki_search'],knowledge_base_ids:['private-library-id'],
    path:'/not-for-members',token_hint:'not-for-members',name:'client-name'}
  const all = {enabled:true,tools:['read_document'],knowledge_base_ids:[]}
  for (const order of [[some,all],[all,some]]) {
    const scopes = summarizeEndpoints(order)
    assert.equal(scopes.get('read_document'),'workspace')
    assert.equal(scopes.get('wiki_search'),'selected')
    assert.equal(scopes.size,2)
    assert.doesNotMatch(JSON.stringify([...scopes]), /private|client-name|not-for-members/)
  }
})

test('empty or reduced catalogs do not synthesize capabilities', () => {
  assert.deepEqual(groupKnowledgeTools({...catalog,tools:[]},new Map(),false),[])
  assert.deepEqual(groupKnowledgeTools({...catalog,groups:['wiki']},new Map(),false).map(s=>s.group),['wiki'])
})

test('a persisted but ineligible whole-workspace write is not configured', () => {
  const e = {enabled:true,tools:['read_document','delete_document'],effective_tools:['read_document'],knowledge_base_ids:[]}
  assert.deepEqual([...summarizeEndpoints([e])], [['read_document','workspace']])
})
