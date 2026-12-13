import assert from 'node:assert/strict'
import test from 'node:test'
import type { ModelConfig } from '@/api/model'
import { bankCandidate, candidateSignature, draftCandidate, matchesBuiltin } from './bankModelCandidates.ts'
import { additions, mergeCandidates } from './bankModelRelease.ts'

const base = 'https://proxy.example.org/team-a/v1'
const row = draftCandidate('vendor/vector:1', '在线', undefined, 'embedding')
row.dimension = 1024
row.checked = candidateSignature(row)
const item = bankCandidate(row, 'generic', base)

test('精确匹配已部署项目，排除同名私有项、不同厂商、连接、用途或维度', () => {
  const model: ModelConfig = {
    id: 'deployed', is_builtin: true, name: row.name, source: 'remote', type: 'Embedding',
    parameters: { base_url: base + '/', provider: 'generic', embedding_parameters: { dimension: 1024 } },
  }
  assert.ok(matchesBuiltin(item, model))
  for (const fields of [
    { id: '' }, { is_builtin: false }, { type: 'KnowledgeQA' as const }, { name: row.name.toUpperCase() },
    { parameters: { ...model.parameters, base_url: base + '/other' } },
    { parameters: { ...model.parameters, provider: 'openai' } },
    { parameters: { ...model.parameters, embedding_parameters: { dimension: 768 } } },
  ]) assert.equal(matchesBuiltin(item, { ...model, ...fields }), false)
})

test('跨连接累加，重复选择保留新 ID，增量仅含非敏感字段且不声明默认', () => {
  const original = mergeCandidates([], [item, item])
  const merged = mergeCandidates(original, [item, { ...item, base: base + '/other' }])
  assert.equal(merged.length, 2)
  assert.equal(merged[0].id, original[0].id)
  assert.notEqual(merged[0].id, merged[1].id)
  assert.ok(merged[0].id.length <= 64)
  const yaml = additions(merged)
  assert.equal(yaml.match(/is_default: false/g)?.length, 2)
  assert.match(yaml, /name: "vendor\/vector:1"/)
  assert.match(yaml, /dimension: 1024/)
  assert.doesNotMatch(yaml, /builtin_models|credential|key|header|secret|true/i)
  assert.throws(() => bankCandidate({ ...row, dimension: 768 }, 'generic', base))
  for (const address of ['https://host/?key=foo', 'https://a:b@host/path', 'https://host/${HOME}']) {
    assert.throws(() => bankCandidate(row, 'generic', address))
  }
})
