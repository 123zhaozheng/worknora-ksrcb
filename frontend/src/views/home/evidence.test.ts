import assert from 'node:assert/strict'
import test from 'node:test'
import type { Answer } from '../../api/bankSpace'
import { highestClassification } from '../../components/bank/classification.ts'
import { citedSentences, missingParts, rankingNotice } from './evidence.ts'

const sample: Answer = {
  id: 'q', scope: 'all', time: '', question: '时限', outcome: 'answer', partial: false, degraded: false,
  documents: [{ id: 'd', title: '清算', kb_id: 'kb', library: '运营', readable: false, revision: 2, updated_at: '' }],
  citations: [{ document_id: 'd', chunk_id: 'c', chunk_index: 1, start: 2, end: 7, sentence: '当日完成。', revision: 1 }],
  watermarked: true,
}

test('only displays evidence paired with a document and a chunk', () => {
  assert.deepEqual(citedSentences({ ...sample, documents: [] }), [])
  assert.deepEqual(citedSentences({ ...sample, citations: [{ ...sample.citations[0], chunk_id: '' }] }), [])
  assert.equal(citedSentences(sample)[0].document.readable, false)
  assert.equal(citedSentences(sample)[0].citation.sentence, '当日完成。')
})

test('related, unavailable and empty results cannot promote a passage to an answer', () => {
  for (const outcome of ['related', 'unavailable', 'none'] as const) {
    assert.deepEqual(citedSentences({ ...sample, outcome }), [])
  }
})

test('classification never silently downgrades a source with missing metadata', () => {
  assert.equal(highestClassification([{ classification:'内部' }, { custom_metadata:{ 密级:'秘密' } }]), '秘密')
  assert.equal(highestClassification([{ classification:'内部' }, {}]), undefined)
  assert.equal(highestClassification([{ classification:'机密' }, {}]), '机密')
})

test('重排未配置、调用失败和部分子问无依据区分展示', () => {
  assert.equal(rankingNotice(sample), '')
  assert.match(rankingNotice({ ...sample, rerank_outcome: 'no_model' }), /未配置/)
  assert.match(rankingNotice({ ...sample, rerank_outcome: 'disabled' }), /已关闭/)
  assert.match(rankingNotice({ ...sample, rerank_outcome: 'model_error' }), /回退/)
  const parts = [{ citations: [0] }, { citations: [] }]
  assert.equal(missingParts({ ...sample, parts }), '第 2 问')
  assert.equal(missingParts({ ...sample, parts, outcome: 'none' }), '')
})
