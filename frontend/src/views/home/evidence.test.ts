import assert from 'node:assert/strict'
import test from 'node:test'
import { highestClassification } from '../../components/bank/classification.ts'
import { answerHistory, clearAnswers, recordAnswer } from './answerHistory.ts'
import { sourceSentence } from './evidence.ts'

test('extracts a complete sentence and does not promote fragment-only text', () => {
  assert.equal(sourceSentence('## 信贷\n\n利率调整。复核日期以原文为准。','复核'), '复核日期以原文为准。')
  assert.equal(sourceSentence('## 注意事项\n\n只有部分文字','文字'), undefined)
})

test('classification never silently downgrades a source with missing metadata', () => {
  assert.equal(highestClassification([{ classification:'内部' }, { custom_metadata:{ 密级:'秘密' } }]), '秘密')
  assert.equal(highestClassification([{ classification:'内部' }, {}]), undefined)
  assert.equal(highestClassification([{ classification:'机密' }, {}]), '机密')
})

test('in-memory feedback and citations are bound to one question and can be cleared', () => {
  const file = { id: 'd', title: '指引', library: '制度' }
  const sentence = '核对当前版本。'
  const id = recordAnswer('如何复核？', [file, file], [{
    document: { id: file.id, title: file.title, knowledge_base_id: 'kb' },
    passage: { id: 'c', knowledge_id: file.id, chunk_index: 0, content: sentence },
    kb: {
      kb_id: 'kb', name: file.library, type: 'document', description: '', space: 'department',
      owner: { name: '部门' }, watermark: false, my_level: 'read', document_count: 1, updated_at: '2026-12-01',
      share_state: { grant_count: 0, department: 'shared', plaza: 'none' },
    },
    sentence,
  }])
  const record = answerHistory.value[0]
  assert.equal(record.id, id)
  assert.equal(record.documents.length, 1)
  assert.equal(record.citations[0].chunk, 'c')
  assert.equal(record.answer, '核对当前版本。 [1]')
  record.feedback = '有帮助'
  recordAnswer('其他问题', [], [])
  assert.equal(answerHistory.value[1].feedback, '有帮助')
  assert.equal(answerHistory.value[0].feedback, undefined)
  clearAnswers()
  assert.equal(answerHistory.value.length, 0)
})
