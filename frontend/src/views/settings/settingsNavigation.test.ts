import test from 'node:test'
import assert from 'node:assert/strict'
import { bankSection,bankSections } from './bankNavigation'
test('all admin routes, old integrations and unknown keys resolve to account for non-admins',()=>{
  for (const key of [...bankSections(true).map(s=>s.key),'settings','assistant','sandbox','claw','general','tenant','members','weknoracloud','integration-api','__proto__',null, ['models']]) assert.equal(bankSection(key,false),'userprofile')
})
test('system administrator still only gets bank settings',()=>{
  const explicit=['userprofile','bank-registration','bank-departments','bank-members','bank-governance','system-audit-log','models','retrieval','parser']
  assert.deepEqual(bankSections(true).map(x=>x.key),explicit)
  for(const id of explicit)assert.equal(bankSection(id,true),id)
  for(const id of ['system-global','ollama','sandbox','skills','integration-im','integration-claw','members','memory'])assert.equal(bankSection(id,true),'userprofile')
})
