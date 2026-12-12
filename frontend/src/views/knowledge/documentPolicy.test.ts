import test from 'node:test'
import assert from 'node:assert/strict'
import { bankDate, documentStatus, describePolicy, ALL_FILES, DATES, REVIEW } from './documentPolicy.ts'

test('上海日期、含截止日、替代日和未明确效期', () => {
  assert.equal(bankDate(Date.parse('2026-12-31T16:00:00Z')), '2027-01-01')
  const doc = {document_state:'approved', document_features:DATES, effective_from:'2026-01-01', valid_through:'2026-12-31'}
  assert.equal(documentStatus(doc,'2025-12-31'),'待生效')
  assert.equal(documentStatus(doc,'2026-01-01'),'现行有效')
  assert.equal(documentStatus(doc,'2026-12-31'),'即将到期')
  assert.equal(documentStatus(doc,'2027-01-01'),'已失效')
  assert.equal(documentStatus({...doc,replaced_on:'2026-02-01'},'2026-02-01'),'已被替代')
  assert.equal(documentStatus({...doc,valid_through:'',document_term:'unknown'},'2026-04-01'),'效期未明确')
  assert.equal(documentStatus({}),'')
})

test('快捷、混合和全库规则的描述', () => {
  assert.match(describePolicy(DATES),/按文档选择/)
  assert.match(describePolicy(ALL_FILES|DATES|REVIEW),/全库统一/)
  assert.equal(documentStatus({document_state:'review'}),'待复核')
})
