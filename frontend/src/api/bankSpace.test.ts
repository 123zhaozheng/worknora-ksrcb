import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'
import type {
  Answer, AnswerCitation, AnswerDocument, AnswerStreamEvent,
} from './bankSpace'

const source = readFileSync(new URL('./bankSpace.ts', import.meta.url), 'utf8')

type FetchMock = (url: string, init: RequestInit) => Promise<any>
type Chunk = Uint8Array | string

function streamOf(chunks: Chunk[]) {
  const encoder = new TextEncoder()
  return new ReadableStream<Uint8Array>({
    start(controller) {
      for (const chunk of chunks) controller.enqueue(typeof chunk === 'string' ? encoder.encode(chunk) : chunk)
      controller.close()
    },
  })
}

function sse(kind: string, payload: unknown) {
  return `event: ${kind}\ndata: ${JSON.stringify(payload)}\n\n`
}

function loadApi(t: TestContext, options: {
  fetch?: FetchMock
  token?: string
  tenant?: string
  locale?: string
} = {}) {
  const store: Record<string, string> = {}
  if (options.token) store.weknora_token = options.token
  if (options.tenant) store.weknora_selected_tenant_id = options.tenant
  if (options.locale) store.locale = options.locale

  const get = t.mock.fn(async (_url: string, _config?: unknown) => ({ success: true, data: [] }))
  const post = t.mock.fn(async (url: string, _body?: unknown, _config?: unknown) => {
    if (url.endsWith('/feedback')) return { success: true, data: { value: '有帮助' } }
    if (url.endsWith('/answers')) return { success: true, data: { id: 'legacy' } }
    return { success: true, data: null }
  })
  const put = t.mock.fn(async () => ({ success: true, data: null }))
  const patch = t.mock.fn(async () => ({ success: true, data: null }))
  const del = t.mock.fn(async () => ({ success: true, data: null }))
  const refreshArgs: unknown[] = []
  const refreshAccessTokenShared = t.mock.fn(async (arg?: unknown) => {
    refreshArgs.push(arg)
    store.weknora_token = 'fresh-token'
    return 'fresh-token'
  })
  class StreamAuthError extends Error {
    constructor(readonly status: number) {
      super(`HTTP ${status}`)
      this.name = 'StreamAuthError'
    }
  }
  const isStreamAuthError = (error: unknown) => Boolean(
    error && typeof error === 'object' && (error as { name?: string }).name === 'StreamAuthError',
  )
  const runStreamWithAuthRetry = async (opts: any) => {
    try {
      return await opts.run(opts.initialToken)
    } catch (error) {
      if (!isStreamAuthError(error) || opts.isEmbed) throw error
      const refreshed = await opts.refreshAccessToken()
      if (!opts.isCurrent()) return undefined
      try {
        return await opts.run(refreshed)
      } catch (retryError) {
        if (isStreamAuthError(retryError)) throw new Error(opts.reloginMessage)
        throw retryError
      }
    }
  }
  const fetchMock: FetchMock = options.fetch ?? (async () => ({
    status: 200, ok: true, body: streamOf([]),
  }))
  const request = { get, post, put, patch, del, refreshAccessTokenShared }
  const auth = { StreamAuthError, refreshAccessTokenShared, runStreamWithAuthRetry, isStreamAuthError }
  const dependencies: Record<string, unknown> = {
    vue: { ref: (value: unknown) => ({ value }) },
    '@/utils/request': request,
    '@/utils/api-base': { getApiBaseUrl: () => '/app/weknora' },
    '@/utils/authRefresh': auth,
  }
  const exports: Record<string, any> = {}
  runInNewContext(ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText, {
    exports,
    console,
    AbortController,
    TextDecoder,
    TextEncoder,
    ReadableStream,
    DOMException,
    fetch: fetchMock,
    localStorage: {
      getItem: (key: string) => store[key] ?? null,
      setItem: (key: string, value: string) => { store[key] = String(value) },
      removeItem: (key: string) => { delete store[key] },
    },
    require(name: string) {
      if (!(name in dependencies)) throw new Error(`Unexpected dependency: ${name}`)
      return dependencies[name]
    },
  })
  return {
    api: exports as typeof import('./bankSpace'),
    fetchMock,
    get,
    post,
    refresh: refreshAccessTokenShared,
    refreshArgs,
  }
}

const doc: AnswerDocument = {
  id: 'doc', kb_id: 'kb', title: '青禾经营贷', library: '产品库',
  readable: true, revision: 2, updated_at: '2026-12-01T00:00:00Z',
}
const citation: AnswerCitation = {
  document_id: doc.id, chunk_id: 'chunk', chunk_index: 0,
  revision: 1, start: 0, end: 14, sentence: '青禾经营贷年化利率为3.1%。',
}
const partialAnswer: Answer = {
  id: 'answer', question: '青禾经营贷年化利率是多少？', scope: 'all', time: '2026-12-01T00:00:00Z',
  outcome: 'answer', partial: false, degraded: false, watermarked: false,
  documents: [doc], citations: [citation], parts: [{ citations: [0] }],
  generated_answer: '首段回答[1]。',
}

test('保留原 JSON 问答、问答历史和反馈客户端', async t => {
  const { api, get, post } = loadApi(t)
  const signal = new AbortController().signal
  const legacy = await api.bankSpace.ask('原问题', 'all', signal)
  assert.equal(legacy.id, 'legacy')
  const askCall = post.mock.calls[0]!
  assert.equal(askCall.arguments[0], '/api/v1/bank/space/answers')
  assert.deepEqual({ ...askCall.arguments[1] as object }, { query: '原问题', scope: 'all' })
  assert.equal((askCall.arguments[2] as { signal: AbortSignal }).signal, signal)

  assert.deepEqual(Array.from(await api.bankSpace.answerHistory(signal)), [])
  assert.equal(get.mock.calls[0]!.arguments[0], '/api/v1/bank/space/answers')
  assert.equal((get.mock.calls[0]!.arguments[1] as { signal: AbortSignal }).signal, signal)

  const feedback = await api.bankSpace.feedback('answer/1', '有帮助')
  assert.deepEqual({ ...feedback }, { value: '有帮助' })
  const feedbackCall = post.mock.calls[1]!
  assert.equal(feedbackCall.arguments[0], '/api/v1/bank/space/answers/answer%2F1/feedback')
  assert.deepEqual({ ...feedbackCall.arguments[1] as object }, { value: '有帮助' })
})

test('流式客户端跨分片解码中文，按冻结契约发送正文和沿用请求头', async t => {
  const finalText = '第一段：青禾经营贷年化利率为3.1%[1]。'
  const governanceAnswer = {
    watermarked: true, print_restricted: true, classification: '内部', unclassified: false, mixed: false,
  } as unknown as Answer
  const segmentAnswer: Answer = { ...partialAnswer, generated_answer: '首段：青禾经营贷[1]。' }
  const finalAnswer: Answer = { ...segmentAnswer, generated_answer: finalText }
  const payload = [
    sse('progress', { request_id: 'req-uuid', seq: 1, kind: 'progress', message: '正在核对来源' }),
    sse('governance', { request_id: 'req-uuid', seq: 2, kind: 'governance', answer: governanceAnswer }),
    sse('segment', { request_id: 'req-uuid', seq: 3, kind: 'segment', answer: segmentAnswer }),
    sse('final', { request_id: 'req-uuid', seq: 4, kind: 'final', answer: finalAnswer }),
  ].join('')
  const bytes = new TextEncoder().encode(payload)
  const firstNonAscii = bytes.findIndex(byte => byte >= 0x80)
  assert.ok(firstNonAscii > 0)
  const chunks = [
    bytes.slice(0, firstNonAscii + 1),
    bytes.slice(firstNonAscii + 1, firstNonAscii + 2),
    bytes.slice(firstNonAscii + 2),
  ]
  const calls: Array<{ url: string; init: RequestInit }> = []
  const fetchMock: FetchMock = async (url, init) => {
    calls.push({ url, init })
    return { status: 200, ok: true, body: streamOf(chunks) }
  }
  const { api } = loadApi(t, { fetch: fetchMock, token: 'access-token', tenant: 'tenant-7', locale: 'zh-CN' })
  const events: AnswerStreamEvent[] = []
  const result = await api.bankSpace.askStream({
    query: '年化利率？', scope: 'all', request_id: 'req-uuid', session_id: 'session-uuid',
  }, {
    signal: new AbortController().signal,
    onEvent: event => events.push(event),
  })
  assert.equal(result.generated_answer, finalText)
  assert.deepEqual(events.map(event => event.kind), ['progress', 'governance', 'segment', 'final'])
  assert.equal(events[2]!.answer?.generated_answer, '首段：青禾经营贷[1]。')
  assert.equal(calls.length, 1)
  assert.equal(calls[0]!.url, '/app/weknora/api/v1/bank/space/answers/stream')
  assert.equal(calls[0]!.init.method, 'POST')
  assert.deepEqual(JSON.parse(String(calls[0]!.init.body)), {
    query: '年化利率？', scope: 'all', request_id: 'req-uuid', session_id: 'session-uuid',
  })
  const headers = calls[0]!.init.headers as Record<string, string>
  assert.equal(headers.Authorization, 'Bearer access-token')
  assert.equal(headers.Accept, 'text/event-stream')
  assert.equal(headers['Content-Type'], 'application/json')
  assert.equal(headers['Accept-Language'], 'zh-CN')
  assert.equal(headers['X-Tenant-ID'], 'tenant-7')
  assert.equal(headers['X-Request-ID'], 'req-uuid')
})

test('回答流把 CRLF 当作一个换行，兼容跨字节、注释、混合换行和多行数据', async t => {
  const input = { query: '何时交接？', scope: 'all', request_id: 'line-boundary' } as const
  const payload = [
    ': keepalive\r\n\r\n',
    'event: progress\r\ndata: {"request_id":"line-boundary","seq":1,\r\ndata: "kind":"progress","message":"核对原文"}\r\n\r\n',
    'event: governance\rdata: {"request_id":"line-boundary","seq":2,"kind":"governance","answer":{}}\r\r',
    sse('final', { request_id: input.request_id, seq: 3, kind: 'final', answer: partialAnswer }),
  ].join('')
  const bytes = new TextEncoder().encode(payload)
  for (const chunks of [[payload], Array.from(bytes, byte => Uint8Array.of(byte))]) {
    const { api } = loadApi(t, { fetch: async () => ({ status: 200, ok: true, body: streamOf(chunks) }) })
    const events: AnswerStreamEvent[] = []
    const result = await api.bankSpace.askStream(input, { onEvent: event => events.push(event) })
    assert.equal(result.generated_answer, partialAnswer.generated_answer)
    assert.equal(events[0]?.message, '核对原文')
    assert.deepEqual(events.map(event => event.kind), ['progress', 'governance', 'final'])
  }
})

test('401 仅刷新后重放一次，复用同一 request_id 与正文', async t => {
  let attempts = 0
  const calls: Array<{ url: string; init: RequestInit }> = []
  const finalAnswer: Answer = { ...partialAnswer, generated_answer: '刷新后完成[1]。' }
  const payload = [
    sse('progress', { request_id: 'req-refresh', seq: 1, kind: 'progress' }),
    sse('governance', { request_id: 'req-refresh', seq: 2, kind: 'governance', answer: { watermarked: false } }),
    sse('final', { request_id: 'req-refresh', seq: 3, kind: 'final', answer: finalAnswer }),
  ].join('')
  const fetchMock: FetchMock = async (url, init) => {
    calls.push({ url, init })
    attempts++
    if (attempts === 1) return { status: 401, ok: false }
    return { status: 200, ok: true, body: streamOf([payload]) }
  }
  const loader = loadApi(t, { fetch: fetchMock, token: 'expired-token' })
  const result = await loader.api.bankSpace.askStream({
    query: '刷新重试', scope: 'personal', request_id: 'req-refresh',
  })
  assert.equal(result.id, finalAnswer.id)
  assert.equal(calls.length, 2)
  assert.equal(calls[0]!.init.body, calls[1]!.init.body)
  const body = JSON.parse(String(calls[0]!.init.body))
  assert.equal(body.request_id, 'req-refresh')
  assert.equal('session_id' in body, false)
  assert.equal((calls[0]!.init.headers as Record<string, string>).Authorization, 'Bearer expired-token')
  assert.equal((calls[1]!.init.headers as Record<string, string>).Authorization, 'Bearer fresh-token')
  assert.equal(loader.refresh.mock.calls.length, 1)
  const refreshOption = loader.refresh.mock.calls[0]!.arguments[0] as { messages: { pleaseRelogin: string } }
  assert.match(refreshOption.messages.pleaseRelogin, /重新登录/)
})

test('刷新后仍返回 401 时不循环请求并提示重新登录', async t => {
  let attempts = 0
  const fetchMock: FetchMock = async () => {
    attempts++
    return { status: 401, ok: false }
  }
  const loader = loadApi(t, { fetch: fetchMock, token: 'expired-token' })
  await assert.rejects(
    loader.api.bankSpace.askStream({ query: '再次失效', scope: 'all', request_id: 'req-401' }),
    error => /重新登录/.test(String((error as { message?: unknown }).message)),
  )
  assert.equal(attempts, 2)
  assert.equal(loader.refresh.mock.calls.length, 1)
})

test('interrupted 或提前 EOF 立即停止接收并抛出可识别中断', async t => {
  const governanceAnswer = { watermarked: true, print_restricted: false } as unknown as Answer
  const interruptedPayload = [
    sse('progress', { request_id: 'req-stop', seq: 1, kind: 'progress' }),
    sse('governance', { request_id: 'req-stop', seq: 2, kind: 'governance', answer: governanceAnswer }),
    sse('segment', { request_id: 'req-stop', seq: 3, kind: 'segment', answer: partialAnswer }),
    sse('interrupted', { request_id: 'req-stop', seq: 4, kind: 'interrupted', message: '审计失败，已停止交付。' }),
    sse('segment', {
      request_id: 'req-stop', seq: 5, kind: 'segment',
      answer: { ...partialAnswer, generated_answer: '不应继续交付' },
    }),
  ].join('')
  const { api } = loadApi(t, {
    fetch: async () => ({ status: 200, ok: true, body: streamOf([interruptedPayload]) }),
  })
  const events: AnswerStreamEvent[] = []
  await assert.rejects(
    api.bankSpace.askStream({ query: '中断', scope: 'all', request_id: 'req-stop' }, {
      onEvent: event => events.push(event),
    }),
    (error: unknown) => {
      const failure = error as { name?: string; kind?: string; message?: string }
      assert.equal(failure.name, 'AnswerStreamError')
      assert.equal(failure.kind, 'interrupted')
      assert.match(failure.message || '', /审计失败/)
      return true
    },
  )
  assert.deepEqual(events.map(event => event.kind), ['progress', 'governance', 'segment', 'interrupted'])

  const eofPayload = [
    sse('progress', { request_id: 'req-eof', seq: 1, kind: 'progress' }),
    sse('governance', { request_id: 'req-eof', seq: 2, kind: 'governance', answer: governanceAnswer }),
    sse('segment', { request_id: 'req-eof', seq: 3, kind: 'segment', answer: partialAnswer }),
  ].join('')
  const eof = loadApi(t, {
    fetch: async () => ({ status: 200, ok: true, body: streamOf([eofPayload]) }),
  })
  await assert.rejects(
    eof.api.bankSpace.askStream({ query: '断流', scope: 'all', request_id: 'req-eof' }),
    (error: unknown) => {
      const failure = error as { name?: string; kind?: string; message?: string }
      assert.equal(failure.name, 'AnswerStreamError')
      assert.equal(failure.kind, 'interrupted')
      assert.match(failure.message || '', /提前中断/)
      return true
    },
  )
})

test('校验 request_id、SSE 事件名和连续序号，异常立即停止', async t => {
  const badPayloads = [
    sse('progress', { request_id: 'other', seq: 1, kind: 'progress' }),
    sse('progress', { request_id: 'req-bad', seq: 1, kind: 'final', answer: partialAnswer }),
    sse('progress', { request_id: 'req-bad', seq: 1, kind: 'progress' }) +
      sse('final', { request_id: 'req-bad', seq: 3, kind: 'final', answer: partialAnswer }),
  ]
  for (const payload of badPayloads) {
    const { api } = loadApi(t, {
      fetch: async () => ({ status: 200, ok: true, body: streamOf([payload]) }),
    })
    await assert.rejects(
      api.bankSpace.askStream({ query: '协议校验', scope: 'all', request_id: 'req-bad' }),
      error => (error as { name?: string }).name === 'AnswerStreamError',
    )
  }
})

test('AbortController 停止正在读取的回答流并取消 reader', async t => {
  let cancelled = false
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(new TextEncoder().encode(
        sse('progress', { request_id: 'req-abort', seq: 1, kind: 'progress', message: '处理中' }),
      ))
    },
    cancel() {
      cancelled = true
    },
  })
  const { api } = loadApi(t, { fetch: async () => ({ status: 200, ok: true, body }) })
  const controller = new AbortController()
  const pending = api.bankSpace.askStream({
    query: '停止', scope: 'all', request_id: 'req-abort',
  }, {
    signal: controller.signal,
    onEvent: event => {
      if (event.kind === 'progress') controller.abort()
    },
  })
  await assert.rejects(pending, error => (error as { name?: string }).name === 'AbortError')
  assert.equal(cancelled, true)
})

test('非 2xx 响应读取服务端错误消息并保留状态与类型', async t => {
  const { api } = loadApi(t, {
    fetch: async () => ({
      status: 403, ok: false,
      json: async () => ({ error: { message: '当前账号无权追问该范围。' } }),
    }),
  })
  await assert.rejects(
    api.bankSpace.askStream({ query: '权限', scope: 'all', request_id: 'req-denied' }),
    (error: unknown) => {
      const failure = error as { name?: string; kind?: string; status?: number; message?: string }
      assert.equal(failure.name, 'AnswerStreamError')
      assert.equal(failure.kind, 'error')
      assert.equal(failure.status, 403)
      assert.match(failure.message || '', /无权追问/)
      return true
    },
  )
})
