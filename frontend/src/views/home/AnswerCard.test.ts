import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { compileTemplate, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import type { Answer, AnswerCitation, AnswerDocument } from '../../api/bankSpace'
import { fixture } from '../../test-utils/vueFixture.ts'
import { citedSentences, missingParts, rankingNotice } from './evidence.ts'

const file = new URL('./AnswerCard.vue', import.meta.url)
const { descriptor } = parse(readFileSync(file, 'utf8'), { filename: file.pathname })
const template = compileTemplate({
  source: descriptor.template!.content,
  filename: file.pathname,
  id: 'answer-card-test',
})

const doc: AnswerDocument = {
  id: 'doc', kb_id: 'kb', title: '青禾经营贷', library: '产品库',
  readable: true, revision: 2, updated_at: '2026-12-01T00:00:00Z',
}
const citation: AnswerCitation = {
  document_id: doc.id, chunk_id: 'chunk', chunk_index: 0,
  revision: 1, start: 0, end: 14, sentence: '青禾经营贷年化利率为3.1%。',
}
const sample: Answer = {
  id: 'answer', question: '青禾经营贷年化利率是多少？', scope: 'all', time: '',
  outcome: 'answer', partial: false, degraded: false, watermarked: false,
  documents: [doc], citations: [citation],
}

function textOf(node: unknown): string {
  if (node == null || typeof node === 'boolean') return ''
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(textOf).join('')
  if (vue.isVNode(node)) return textOf(node.children)
  return ''
}

function renderText(host: ReturnType<typeof fixture>, answer: Answer) {
  const runtime = { ...vue, resolveComponent: (name: string) => name }
  const render = host.evaluate(template.code, { vue: runtime }).render as
    (ctx: unknown, cache: unknown[]) => unknown
  const citations = citedSentences(answer)
  return textOf(render({
    answer,
    pending: false,
    citations,
    sourceCount: new Set(citations.map(item => item.document.id)).size,
    rankingNotice,
    missingParts,
    choices: ['有帮助', '需改进'],
    saving: false,
    feedbackFailed: false,
    feedback: () => {},
    emit: () => {},
  }, []))
}

test('AI 归纳与原文摘答分区展示，未生成时只保留原文', context => {
  const host = fixture(context)
  const generated = renderText(host, { ...sample, generated_answer: '根据[1]，青禾经营贷年化利率为3.1%。' })
  assert.match(generated, /AI 归纳/)
  assert.match(generated, /由全行默认模型根据下方原文引用生成/)
  assert.match(generated, /原文摘答/)
  assert.match(generated, /根据\[1\]/)
  assert.match(generated, /青禾经营贷年化利率为3\.1%。/)
  const summaryAt = generated.indexOf('根据[1]')
  const excerptAt = generated.indexOf('原文摘答')
  assert.ok(summaryAt >= 0 && excerptAt > summaryAt, 'AI 归纳应在原文摘答之前单独展示')

  const fallback = renderText(host, sample)
  assert.doesNotMatch(fallback, /AI 归纳/)
  assert.match(fallback, /原文摘答/)
  assert.match(fallback, /青禾经营贷年化利率为3\.1%。/)
})
