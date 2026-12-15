import assert from 'node:assert/strict'
import test from 'node:test'
import type { BankCandidate } from './bankModelCandidates.ts'
import { additions, mergeCandidates } from './bankModelRelease.ts'

const base = 'https://gateway.example/team-a/v1'
const embedding: BankCandidate = {
  name: 'vendor/bge-m3',
  type: 'Embedding',
  provider: 'generic',
  base,
  dimension: 1024,
}
const chat: BankCandidate = {
  name: 'vendor/chat-v2',
  type: 'KnowledgeQA',
  provider: 'openai',
  base,
}

test('发布候选按名称、类型、厂商、连接地址和维度去重并保留已有 ID', () => {
  const first = mergeCandidates([], [embedding, { ...embedding }])
  assert.equal(first.length, 1)
  assert.match(first[0].id, /^bank-embedding-[0-9a-f]{32}$/)
  assert.ok(first[0].id.length <= 64)

  const merged = mergeCandidates(first, [
    embedding,
    { ...embedding, base: base + '/other' },
    { ...embedding, dimension: 768 },
    chat,
  ])
  assert.equal(merged.length, 4)
  assert.equal(merged[0].id, first[0].id)
  assert.equal(new Set(merged.map(item => item.id)).size, merged.length)
  assert.deepEqual(merged[0], first[0])
  assert.deepEqual(
    merged.map(({ id: _id, ...item }) => item),
    [embedding, { ...embedding, base: base + '/other' }, { ...embedding, dimension: 768 }, chat],
  )
  assert.equal(first.length, 1)
})

test('无凭据增量清单只序列化白名单字段，向量带实测维度且不声明默认', () => {
  const unsafeInput = { ...embedding, api_key: 'sk-never-serialize', extra_config: { secret: 'hidden' } }
  const items = mergeCandidates([], [unsafeInput as BankCandidate, chat])
  const yaml = additions(items)

  assert.equal((yaml.match(/^  - id: "bank-/gm) || []).length, 2)
  assert.equal((yaml.match(/is_default: false/g) || []).length, 2)
  assert.match(yaml, /type: Embedding/)
  assert.match(yaml, /type: KnowledgeQA/)
  assert.match(yaml, /name: "vendor\/bge-m3"/)
  assert.match(yaml, /provider: "generic"/)
  assert.match(yaml, /base_url: "https:\/\/gateway\.example\/team-a\/v1"/)
  assert.match(yaml, /embedding_parameters:\n        dimension: 1024/)
  assert.equal((yaml.match(/embedding_parameters:/g) || []).length, 1)
  assert.doesNotMatch(yaml, /api_key|credential|secret|authorization|header|extra_config|is_builtin|is_default: true/i)
})
