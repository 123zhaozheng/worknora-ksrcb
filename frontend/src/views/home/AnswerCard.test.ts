import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileScript, compileTemplate, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import type {
  Answer, AnswerCitation, AnswerDocument, AnswerStreamEvent, AnswerStreamInput,
  AnswerStreamOptions, Feedback,
} from '../../api/bankSpace'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import {
  answerGovernance, applyAnswerGovernance, citedSentences, missingParts, rankingNotice,
} from './evidence.ts'

const file = new URL('./AnswerCard.vue', import.meta.url)
const source = readFileSync(file, 'utf8')
const { descriptor } = parse(source, { filename: file.pathname })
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
const partialAnswer: Answer = {
  ...sample,
  generated_answer: '首段回答[1]，中文🌱。',
  parts: [{ citations: [0] }],
}

function textOf(node: unknown): string {
  if (node == null || typeof node === 'boolean') return ''
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(textOf).join('')
  if (vue.isVNode(node)) return textOf(node.children)
  return ''
}

async function settle() {
  for (let index = 0; index < 4; index++) await flush()
}

function renderText(host: ReturnType<typeof fixture>, answer?: Answer, overrides: Record<string, unknown> = {}) {
  const runtime = { ...vue, resolveComponent: (name: string) => name }
  const render = host.evaluate(template.code, { vue: runtime }).render as
    (ctx: unknown, cache: unknown[]) => unknown
  const citations = citedSentences(answer)
  return textOf(render({
    answer,
    pending: false,
    progressMessage: '',
    failureMessage: '',
    stopped: false,
    stopMessage: answer ? '已停止生成，以上为已核准的部分内容。' : '已停止生成。',
    citations,
    sourceCount: new Set(citations.map(item => item.document.id)).size,
    rankingNotice,
    missingParts,
    canFeedback: Boolean(answer?.id && citations.length),
    choices: ['有帮助', '需改进'],
    saving: false,
    feedbackFailed: false,
    feedback: () => {},
    stop: () => {},
    retryStream: () => {},
    emit: () => {},
    ...overrides,
  }, []))
}

function compileCard(host: ReturnType<typeof fixture>, bankSpace: unknown) {
  const script = compileScript(descriptor, { id: 'answer-card-stream-test' }).content
    .replace('__expose();', '')
    .replace('return __returned__', '__expose(__returned__); return __returned__')
  return host.evaluate(script, {
    vue,
    '@/api/bankSpace': { bankSpace },
    '@/components/bank/AnswerSource.vue': {},
    '@/components/bank/PreviewWatermark.vue': {},
    '@/components/bank/StatusBadge.vue': {},
    './evidence': { answerGovernance, applyAnswerGovernance, citedSentences, missingParts, rankingNotice },
  }).default
}

type StreamCall = {
  input: AnswerStreamInput
  options: AnswerStreamOptions
  resolve: (answer: Answer) => void
  reject: (error: unknown) => void
}

function createStreamApi(context: TestContext) {
  const calls: StreamCall[] = []
  const askStream = context.mock.fn((input: AnswerStreamInput, options: AnswerStreamOptions = {}) => {
    let resolve!: (answer: Answer) => void
    let reject!: (error: unknown) => void
    const promise = new Promise<Answer>((res, rej) => {
      resolve = res
      reject = rej
    })
    const call: StreamCall = { input, options, resolve, reject }
    calls.push(call)
    const abort = () => {
      const error = new Error('The operation was aborted.')
      error.name = 'AbortError'
      reject(error)
    }
    if (options.signal?.aborted) abort()
    else options.signal?.addEventListener('abort', abort, { once: true })
    return promise
  })
  const feedback = context.mock.fn(async (_id: string, value: Feedback) => ({ value }))
  return { bankSpace: { askStream, feedback }, calls, feedback }
}

function mountCard(
  context: TestContext,
  initial: { query: string; scope: 'all' | 'personal' | 'department' | 'plaza'; submission: number },
  api: ReturnType<typeof createStreamApi>,
  existingHost?: ReturnType<typeof fixture>,
) {
  const host = existingHost ?? fixture(context)
  const Card = compileCard(host, api.bankSpace)
  Card.render = () => null
  const props = vue.reactive({ ...initial })
  const exposed = vue.ref<any>()
  const renderer = vue.createRenderer<object, object>({
    createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
    insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {},
    parentNode: () => null, nextSibling: () => null,
  })
  let mounted = true
  const app = renderer.createApp({
    setup() {
      return () => vue.h(Card, {
        ...props,
        ref: (value: unknown) => { exposed.value = value },
      })
    },
  })
  app.mount({})
  const close = () => {
    if (!mounted) return
    mounted = false
    app.unmount()
  }
  context.after(close)
  return {
    host,
    card: exposed,
    async setProps(next: Partial<typeof initial>) {
      Object.assign(props, next)
      await settle()
    },
    close,
  }
}

function streamEvent(
  kind: AnswerStreamEvent['kind'],
  seq: number,
  requestId: string,
  extra: Partial<AnswerStreamEvent> = {},
): AnswerStreamEvent {
  return { request_id: requestId, seq, kind, ...extra }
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

test('流式状态提供进度、停止与失败重试，并保留治理标记', context => {
  const host = fixture(context)
  const pending = renderText(host, undefined, { pending: true, progressMessage: '正在核验来源权限' })
  assert.match(pending, /正在核验来源权限/)
  assert.match(pending, /停止生成/)

  const failed = renderText(host, { ...sample, generated_answer: '已核准片段' }, {
    pending: false,
    failureMessage: '回答连接提前中断，请重试。',
  })
  assert.match(failed, /已核准片段/)
  assert.match(failed, /回答连接提前中断/)
  assert.match(failed, /重试/)

  assert.match(descriptor.template!.content, /:class="\{ restricted: answer\?\.print_restricted \}"/)
  assert.match(descriptor.template!.content, /PreviewWatermark v-if="answer\?\.watermarked"/)
  assert.match(descriptor.template!.content, /v-if="canFeedback"/)
})

test('每次显式提问生成新 UUID，同范围追问复用会话，换范围与卸载清空', async context => {
  const api = createStreamApi(context)
  const mounted = mountCard(context, { query: '首问', scope: 'all', submission: 1 }, api)
  await settle()
  assert.equal(api.calls.length, 1)
  const first = api.calls[0]!
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i
  assert.match(first.input.request_id, uuid)
  assert.match(first.input.session_id!, uuid)
  assert.deepEqual(Object.keys(first.input).sort(), ['query', 'request_id', 'scope', 'session_id'])

  await mounted.setProps({ query: '同一弹层追问', submission: 2 })
  assert.equal(api.calls.length, 2)
  const second = api.calls[1]!
  assert.equal(first.options.signal?.aborted, true)
  assert.equal(second.input.session_id, first.input.session_id)
  assert.notEqual(second.input.request_id, first.input.request_id)
  assert.equal(second.input.query, '同一弹层追问')
  first.options.onEvent?.(streamEvent('governance', 1, first.input.request_id, {
    answer: { watermarked: true } as Answer,
  }))
  first.options.onEvent?.(streamEvent('segment', 2, first.input.request_id, { answer: partialAnswer }))
  await flush()
  assert.equal(mounted.card.value.answer, undefined)

  await mounted.setProps({ scope: 'department', submission: 3 })
  assert.equal(api.calls.length, 3)
  const third = api.calls[2]!
  assert.equal(second.options.signal?.aborted, true)
  assert.notEqual(third.input.session_id, second.input.session_id)
  assert.notEqual(third.input.request_id, second.input.request_id)
  assert.equal(third.input.scope, 'department')
  second.options.onEvent?.(streamEvent('governance', 1, second.input.request_id, {
    answer: { watermarked: true } as Answer,
  }))
  second.options.onEvent?.(streamEvent('segment', 2, second.input.request_id, { answer: partialAnswer }))
  await flush()
  assert.equal(mounted.card.value.answer, undefined)

  mounted.close()
  assert.equal(third.options.signal?.aborted, true)
  const reopened = mountCard(context, { query: '重新打开', scope: 'all', submission: 4 }, api, mounted.host)
  await settle()
  assert.equal(api.calls.length, 4)
  const fourth = api.calls[3]!
  assert.notEqual(fourth.input.session_id, third.input.session_id)
  assert.notEqual(fourth.input.request_id, third.input.request_id)
  reopened.close()
})

test('首段前必须完成治理，治理事件不展示正文，最终快照保留控制项与反馈', async context => {
  const api = createStreamApi(context)
  const mounted = mountCard(context, { query: '治理顺序', scope: 'all', submission: 1 }, api)
  await settle()
  const call = api.calls[0]!
  const requestId = call.input.request_id

  assert.throws(
    () => call.options.onEvent?.(streamEvent('segment', 1, requestId, { answer: partialAnswer })),
    /输出治理/,
  )
  assert.equal(mounted.card.value.answer, undefined)

  const governanceAnswer = {
    watermarked: true, print_restricted: true, classification: '秘密',
    unclassified: false, mixed: true, generated_answer: '治理事件不应展示正文',
  } as unknown as Answer
  call.options.onEvent?.(streamEvent('governance', 1, requestId, { answer: governanceAnswer }))
  await flush()
  assert.equal(mounted.card.value.answer, undefined)

  call.options.onEvent?.(streamEvent('segment', 2, requestId, { answer: partialAnswer }))
  await flush()
  const streamed = mounted.card.value.answer as Answer
  assert.equal(streamed.generated_answer, partialAnswer.generated_answer)
  assert.doesNotMatch(streamed.generated_answer!, /治理事件不应展示/)
  assert.equal(streamed.watermarked, true)
  assert.equal(streamed.print_restricted, true)
  assert.equal(streamed.classification, '秘密')
  assert.equal(mounted.card.value.pending, true)

  const finalAnswer: Answer = { ...partialAnswer, generated_answer: '最终回答[1]。' }
  call.options.onEvent?.(streamEvent('final', 3, requestId, { answer: finalAnswer }))
  call.resolve(finalAnswer)
  await settle()
  assert.equal(mounted.card.value.pending, false)
  assert.equal(mounted.card.value.answer.generated_answer, '最终回答[1]。')
  assert.equal(mounted.card.value.answer.watermarked, true)
  assert.equal(mounted.card.value.answer.print_restricted, true)
  assert.equal(mounted.card.value.answer.classification, '秘密')
  assert.equal(mounted.card.value.canFeedback, true)

  await mounted.card.value.feedback('有帮助')
  assert.equal(api.feedback.mock.calls.length, 1)
  assert.deepEqual(Array.from(api.feedback.mock.calls[0]!.arguments), [finalAnswer.id, '有帮助'])
  assert.equal(mounted.card.value.answer.feedback, '有帮助')
})

test('断流保留已核准片段，同一 request_id 重试并按 seq 去重', async context => {
  const api = createStreamApi(context)
  const mounted = mountCard(context, { query: '断流重试', scope: 'all', submission: 1 }, api)
  await settle()
  const first = api.calls[0]!
  const requestId = first.input.request_id
  const governanceAnswer = { watermarked: true, print_restricted: false, classification: '内部' } as unknown as Answer

  first.options.onEvent?.(streamEvent('governance', 1, requestId, { answer: governanceAnswer }))
  first.options.onEvent?.(streamEvent('segment', 2, requestId, { answer: partialAnswer }))
  await flush()
  assert.equal(mounted.card.value.answer.generated_answer, partialAnswer.generated_answer)

  first.reject(Object.assign(new Error('回答连接提前中断，请重试。'), { name: 'AnswerStreamError' }))
  await settle()
  assert.equal(mounted.card.value.pending, false)
  assert.match(mounted.card.value.failureMessage, /中断/)
  assert.equal(mounted.card.value.answer.generated_answer, partialAnswer.generated_answer)

  mounted.card.value.retryStream()
  await settle()
  assert.equal(api.calls.length, 2)
  const retry = api.calls[1]!
  assert.equal(retry.input.request_id, requestId)
  assert.equal(retry.input.session_id, first.input.session_id)

  const beforeDuplicate = mounted.card.value.answer
  retry.options.onEvent?.(streamEvent('governance', 1, requestId, { answer: governanceAnswer }))
  retry.options.onEvent?.(streamEvent('segment', 2, requestId, {
    answer: { ...partialAnswer, generated_answer: '重复重放不应覆盖' },
  }))
  await flush()
  assert.equal(mounted.card.value.answer, beforeDuplicate)
  assert.equal(mounted.card.value.answer.generated_answer, partialAnswer.generated_answer)
  assert.equal(mounted.card.value.pending, true)

  const finalAnswer: Answer = { ...partialAnswer, generated_answer: '续传完成[1]。' }
  retry.options.onEvent?.(streamEvent('final', 3, requestId, { answer: finalAnswer }))
  retry.resolve(finalAnswer)
  await settle()
  assert.equal(mounted.card.value.pending, false)
  assert.equal(mounted.card.value.failureMessage, '')
  assert.equal(mounted.card.value.answer.generated_answer, '续传完成[1]。')
  assert.equal(mounted.card.value.answer.watermarked, true)
})

test('停止后保留会话，重试用新的请求和治理事件', async context => {
  const api = createStreamApi(context)
  const mounted = mountCard(context, { query: '停止恢复', scope: 'all', submission: 1 }, api)
  await settle()
  const first = api.calls[0]!
  const requestId = first.input.request_id
  const governanceAnswer = { watermarked: true, classification: '内部' } as unknown as Answer
  first.options.onEvent?.(streamEvent('governance', 1, requestId, { answer: governanceAnswer }))
  await flush()

  mounted.card.value.stop()
  assert.equal(first.options.signal?.aborted, true)
  assert.equal(mounted.card.value.pending, false)
  assert.equal(mounted.card.value.stopped, true)
  first.options.onEvent?.(streamEvent('segment', 2, requestId, { answer: partialAnswer }))
  await flush()
  assert.equal(mounted.card.value.answer, undefined)

  mounted.card.value.retryStream()
  await settle()
  assert.equal(api.calls.length, 2)
  const retry = api.calls[1]!
  assert.notEqual(retry.input.request_id, requestId)
  assert.equal(retry.input.session_id, first.input.session_id)
  assert.equal(mounted.card.value.stopped, false)
  const restarted = retry.input.request_id
  retry.options.onEvent?.(streamEvent('governance', 1, restarted, { answer: governanceAnswer }))

  const finalAnswer: Answer = { ...partialAnswer, generated_answer: '恢复后的回答[1]。' }
  retry.options.onEvent?.(streamEvent('segment', 2, restarted, { answer: finalAnswer }))
  retry.options.onEvent?.(streamEvent('final', 3, restarted, { answer: finalAnswer }))
  retry.resolve(finalAnswer)
  await settle()
  assert.equal(mounted.card.value.pending, false)
  assert.equal(mounted.card.value.answer.generated_answer, '恢复后的回答[1]。')
  assert.equal(mounted.card.value.answer.watermarked, true)
})
