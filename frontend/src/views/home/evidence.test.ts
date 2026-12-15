import assert from 'node:assert/strict'
import test from 'node:test'
import type { Answer } from '../../api/bankSpace'
import { highestClassification } from '../../components/bank/classification.ts'
import {
  answerGovernance, applyAnswerGovernance, citedSentences, missingParts, rankingNotice,
} from './evidence.ts'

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

test('流式治理只保留水印、禁印和密级字段，并覆盖到累计快照', () => {
  const leaked = {
    ...sample,
    watermarked: true, print_restricted: true, classification: '秘密',
    unclassified: false, mixed: true, generated_answer: '治理事件不应携带正文',
  }
  const governance = answerGovernance(leaked)
  assert.deepEqual(governance, {
    watermarked: true, print_restricted: true, classification: '秘密', unclassified: false, mixed: true,
  })
  assert.equal('generated_answer' in governance, false)
  assert.equal('citations' in governance, false)
  assert.equal('documents' in governance, false)

  const snapshot: Answer = {
    ...sample,
    watermarked: false, print_restricted: false, classification: '普通',
    unclassified: false, mixed: false, generated_answer: '已核准正文[1]',
  }
  const merged = applyAnswerGovernance(snapshot, governance)
  assert.equal(merged.generated_answer, '已核准正文[1]')
  assert.equal(merged.watermarked, true)
  assert.equal(merged.print_restricted, true)
  assert.equal(merged.classification, '秘密')
  assert.equal(merged.unclassified, false)
  assert.equal(merged.mixed, true)
  assert.deepEqual(answerGovernance(undefined), {})
})

test('累计快照缺少引用或子问数组时不误报正文与缺据', () => {
  assert.deepEqual(citedSentences({ ...sample, citations: undefined } as unknown as Answer), [])
  assert.equal(missingParts({ ...sample, parts: [{ citations: undefined }] } as unknown as Answer), '第 1 问')
})
