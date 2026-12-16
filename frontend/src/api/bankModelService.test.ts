import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { fixture } from '../test-utils/vueFixture.ts'

const source = readFileSync(new URL('./bankModelService.ts', import.meta.url), 'utf8')

function connection(id = 'c1', name = '智云网关') {
  return {
    id,
    scope: 'bank' as const,
    provider: 'generic',
    display_name: name,
    base_url: 'https://zy.example/v1',
    models_url: 'https://zy.example/v1/models',
    enabled: true,
    key_configured: true,
    key_set_at: '2026-12-15T08:00:00Z',
    last_fetch_at: '2026-12-15T08:10:00Z',
    editable: true,
    models: [{
      id: `${id}-m1`,
      name: 'bge-m3',
      display_name: 'bge-m3',
      type: 'Embedding' as const,
      dimension: 1024,
      context_window: 8192,
      max_output_tokens: 4096,
      temperature: 0.2,
      status: 'active',
      check: { ok: true, at: '2026-12-15T08:12:00Z', latency_ms: 17 },
      usage: { libraries: 22, default_for: ['embedding'] as ('text' | 'embedding' | 'rerank')[] },
      locked_fields: ['name', 'base_url', 'dimension'],
    }],
  }
}

function load(context: TestContext, overrides: Record<string, unknown> = {}) {
  const host = fixture(context)
  const request = {
    get: context.mock.fn(async (..._args: any[]) => ({ success: true, data: null })),
    post: context.mock.fn(async (..._args: any[]) => ({ success: true, data: null })),
    put: context.mock.fn(async (..._args: any[]) => ({ success: true, data: null })),
    patch: context.mock.fn(async (..._args: any[]) => ({ success: true, data: null })),
    del: context.mock.fn(async (..._args: any[]) => ({ success: true, data: null })),
    ...overrides,
  }
  const api = host.evaluate(source, { '@/utils/request': request })
  return { api, ...request, host }
}

test('仅接受全行连接，删除资格来自后端显式布尔值，不从可编辑推断', context => {
  const { api } = load(context)
  const raw = connection()
  assert.throws(() => api.parseConnection({ ...raw, scope: 'workspace' }))
  assert.equal(api.parseConnection(raw).deletable, undefined)
  const named = api.parseConnection({
    ...raw, deletable: false, models: [{ ...raw.models[0], deletable: true }],
  })
  assert.equal(named.deletable, false)
  assert.equal(named.models[0].deletable, true)
  assert.equal(api.parseConnection({ ...raw, deletable: 'true' }).deletable, undefined)
})

test('连接列表按契约投影并剥离任何密钥字段', async context => {
  const raw = connection()
  const leaked = {
    ...raw,
    api_key: 'server-secret',
    app_secret: 'app-secret',
    models: raw.models.map(model => ({ ...model, api_key: 'model-secret' })),
  }
  const get = context.mock.fn(async (_url: string): Promise<any> => ({ success: true, data: [leaked] }))
  const { api } = load(context, { get })
  const list = await api.bankModelService.listConnections()
  assert.equal(get.mock.calls[0].arguments[0], '/api/v1/bank/space/admin/model-connections')
  assert.deepEqual(structuredClone(list), [raw])
  assert.equal(JSON.stringify(list).includes('secret'), false)

  get.mock.mockImplementationOnce(async () => ({ success: true, data: { connections: [raw] } }))
  assert.deepEqual(structuredClone(await api.bankModelService.listConnections()), [raw])
})

test('密钥变更先返回同步清单，确认后逐项返回结果且响应中的密钥字段不保留', async context => {
  const raw = connection()
  const put = context.mock.fn(async (_url: string, _body: unknown): Promise<any> => ({
    success: true,
    data: {
      requires_confirmation: true,
      models: [{ id: raw.models[0].id, name: 'bge-m3', display_name: 'bge-m3' }],
      api_key: 'echoed-secret',
    },
  }))
  const { api } = load(context, { put })
  const preview = await api.bankModelService.updateConnection('c/1', { api_key: 'sk-one-time' })
  assert.equal(put.mock.calls[0].arguments[0], '/api/v1/bank/space/admin/model-connections/c%2F1')
  assert.deepEqual(structuredClone(put.mock.calls[0].arguments[1]), { api_key: 'sk-one-time' })
  assert.equal(preview.requires_confirmation, true)
  assert.deepEqual(structuredClone(preview.credential_models), [
    { id: raw.models[0].id, name: 'bge-m3', display_name: 'bge-m3' },
  ])
  assert.equal(JSON.stringify(preview).includes('echoed-secret'), false)

  put.mock.mockImplementationOnce(async () => ({
    success: true,
    data: {
      connection: raw,
      results: [
        { model_id: raw.models[0].id, name: 'bge-m3', ok: true },
        { model_id: 'm2', name: 'rerank-v2', ok: false, error: '认证失败' },
      ],
    },
  }))
  const done = await api.bankModelService.updateConnection('c/1', {
    api_key: 'sk-one-time',
    confirm_models: [raw.models[0].id, 'm2'],
  })
  assert.deepEqual(structuredClone(put.mock.calls[1].arguments[1]), {
    api_key: 'sk-one-time',
    confirm_models: [raw.models[0].id, 'm2'],
  })
  assert.deepEqual(structuredClone(done.connection), raw)
  assert.equal(done.requires_confirmation, false)
  assert.equal(done.results.length, 2)
  assert.deepEqual(structuredClone(done.failed), [
    { model_id: 'm2', name: 'rerank-v2', ok: false, error: '认证失败' },
  ])
})

test('409 使用清单从多种包装解析为 InUseConflictError', async context => {
  const libraries = [
    { id: 'kb-1', name: '制度库', documents: 12 },
    { id: 'kb-2', name: '信贷手册', documents: 7 },
  ]
  const canonical = { code: 'embedding_in_use', libraries, total: 9 }
  const { api, put } = load(context)

  assert.deepEqual(structuredClone(api.parseInUseConflict(canonical)), canonical)
  assert.deepEqual(structuredClone(api.parseInUseConflict({ error: { code: 'embedding_in_use', details: canonical } })), canonical)
  assert.deepEqual(structuredClone(api.parseInUseConflict({ code: 'embedding_in_use', details: { libraries } })), {
    code: 'embedding_in_use', libraries, total: 2,
  })
  assert.deepEqual(structuredClone(api.parseInUseConflict({ data: { code: 'embedding_in_use', libraries, total: 9 } })), canonical)
  assert.equal(api.parseInUseConflict({
    error: { code: 'embedding_in_use', details: { libraries: [{ id: 'kb-1', name: 'x', documents: -1 }], total: 1 } },
  }), null)
  assert.equal(api.parseInUseConflict({ code: 'other', libraries, total: 2 }), null)

  const failure = {
    $httpStatus: 409,
    status: 409,
    success: false,
    message: '该连接包含被使用的向量模型',
    error: { code: 'embedding_in_use', details: { libraries, total: 9 } },
  }
  put.mock.mockImplementationOnce(async () => { throw failure })
  await assert.rejects(
    api.bankModelService.updateConnection('c1', { base_url: 'https://other.example/v1' }),
    (reason: any) => {
      assert.ok(reason instanceof api.InUseConflictError)
      assert.equal(reason.status, 409)
      assert.equal(reason.message, '该连接包含被使用的向量模型')
      assert.deepEqual(structuredClone(reason.conflict), { code: 'embedding_in_use', libraries, total: 9 })
      return true
    },
  )

  put.mock.mockImplementationOnce(async () => { throw { status: 409, message: '普通冲突' } })
  await assert.rejects(
    api.bankModelService.updateConnection('c1', { enabled: false }),
    (reason: any) => {
      assert.ok(reason instanceof api.ModelServiceError)
      assert.equal(reason instanceof api.InUseConflictError, false)
      assert.equal(reason.status, 409)
      return true
    },
  )
})

test('发现、候选检测、参数编辑与业务失败信封按契约解析', async context => {
  const raw = connection()
  const post = context.mock.fn(async (url: string, _body?: unknown, _config?: unknown): Promise<any> => {
    if (url.endsWith('/discover')) {
      return {
        success: true,
        data: {
          models: ['m1', 'm1', { name: 'm2', type: 'Embedding' }],
          purposes: { m1: 'KnowledgeQA' },
          truncated: true,
        },
      }
    }
    if (url.endsWith('/candidate-check')) return { success: true, data: { ok: true, dimension: 1024 } }
    if (url.endsWith('/model-check')) {
      return { success: true, data: { ok: true, at: '2026-12-15T08:12:00Z', latency_ms: 17 } }
    }
    throw new Error(`unexpected POST ${url}`)
  })
  const patch = context.mock.fn(async (_url: string, _body: unknown): Promise<any> => ({
    success: true,
    data: {
      model: { ...raw.models[0], context_window: 32768 },
      check: { ok: true, at: '2026-12-15T08:12:00Z', latency_ms: 17 },
    },
  }))
  const get = context.mock.fn(async (): Promise<any> => ({ success: false, message: '无权访问' }))
  const { api } = load(context, { post, patch, get })

  const discovered = await api.bankModelService.discover('c1', { api_key: 'sk-discover' })
  assert.deepEqual(structuredClone(discovered), {
    models: ['m1', 'm2'],
    purposes: { m1: 'KnowledgeQA', m2: 'Embedding' },
    truncated: true,
  })
  assert.deepEqual(structuredClone(post.mock.calls[0].arguments[1]), { api_key: 'sk-discover' })

  const candidate = await api.bankModelService.checkCandidate('c1', { name: 'm2', type: 'Embedding' })
  assert.deepEqual(structuredClone(candidate), { ok: true, dimension: 1024 })

  const patched = await api.bankModelService.patchModel('m1', { context_window: 32768, temperature: 0.2 })
  assert.equal(patch.mock.calls[0].arguments[0], '/api/v1/bank/space/admin/models/m1')
  assert.deepEqual(structuredClone(patch.mock.calls[0].arguments[1]), {
    context_window: 32768,
    temperature: 0.2,
  })
  assert.equal(patched.model?.context_window, 32768)
  assert.equal(patched.check?.ok, true)

  const checked = await api.bankModelService.checkModel('m1')
  assert.equal(checked.latency_ms, 17)

  await assert.rejects(
    api.bankModelService.listConnections(),
    (reason: any) => reason instanceof api.ModelServiceError && reason.message === '无权访问',
  )
})

test('视觉模型候选检测提交 VLLM 类型并解析真实结果', async context => {
  const post = context.mock.fn(async (_url: string, _body?: unknown): Promise<any> => ({
    success: true,
    data: { ok: false, reason: '上游视觉模型返回空内容' },
  }))
  const { api } = load(context, { post })
  const result = await api.bankModelService.checkCandidate('c1', {
    provider: 'generic',
    name: 'qwen-vl-max',
    type: 'VLLM',
  })

  assert.equal(post.mock.calls[0].arguments[0], '/api/v1/bank/space/admin/model-connections/c1/candidate-check')
  assert.deepEqual(structuredClone(post.mock.calls[0].arguments[1]), {
    provider: 'generic',
    name: 'qwen-vl-max',
    type: 'VLLM',
  })
  assert.deepEqual(structuredClone(result), { ok: false, reason: '上游视觉模型返回空内容' })
})
