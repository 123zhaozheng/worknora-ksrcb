import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import * as vue from 'vue'
import { fixture } from '../../../test-utils/vueFixture.ts'

const apiSource = readFileSync(new URL('../../../api/bankModelService.ts', import.meta.url), 'utf8')
const hookSource = readFileSync(new URL('./useModelService.ts', import.meta.url), 'utf8')

function connection(id = 'c1', name = '智云网关', extra: Record<string, unknown> = {}) {
  return {
    id,
    scope: 'bank' as const,
    provider: 'generic',
    display_name: name,
    base_url: 'https://zy.example/v1',
    models_url: 'https://zy.example/v1/models',
    enabled: true,
    key_configured: false,
    editable: true,
    models: [{
      id: `${id}-m1`,
      name: 'bge-m3',
      display_name: 'bge-m3',
      type: 'Embedding' as const,
      dimension: 1024,
      status: 'active',
      usage: { libraries: 0, default_for: [] as ('text' | 'embedding' | 'rerank')[] },
      locked_fields: [],
    }],
    ...extra,
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

function setup(context: TestContext, overrides: Record<string, unknown> = {}) {
  const host = fixture(context)
  const request = {
    get: context.mock.fn(async (..._args: any[]) => ({ success: true, data: [] })),
    post: context.mock.fn(async (..._args: any[]) => ({ success: true, data: null })),
    put: context.mock.fn(async (..._args: any[]) => ({ success: true, data: null })),
    patch: context.mock.fn(async (..._args: any[]) => ({ success: true, data: null })),
    del: context.mock.fn(async (..._args: any[]) => ({ success: true, data: null })),
    ...overrides,
  }
  const api = host.evaluate(apiSource, { '@/utils/request': request })
  const hook = host.evaluate(hookSource, { vue, '@/api/bankModelService': api })
  let state: any
  host.mount({
    setup() {
      state = hook.useModelService()
      return {}
    },
  })
  return { state, api, host, ...request }
}

function dump(state: any) {
  return JSON.stringify({
    connections: state.connections.value,
    selectedId: state.selectedId.value,
    selected: state.selected.value,
    draft: state.draft,
    loading: state.loading.value,
    saving: state.saving.value,
    discovering: state.discovering.value,
    error: state.error.value,
    conflict: state.conflict.value,
    credentialTargets: state.credentialTargets.value,
    syncResults: state.syncResults.value,
    discoverResult: state.discoverResult.value,
  })
}

test('并发加载与切换连接时按请求代次丢弃迟到响应', async context => {
  const first = deferred<unknown>()
  const second = deferred<unknown>()
  let calls = 0
  const get = context.mock.fn((_url: string, _config?: unknown): Promise<any> => {
    calls++
    return calls === 1 ? first.promise : second.promise
  })
  const { state, put } = setup(context, { get })

  const a = state.load()
  const b = state.load()
  assert.equal(calls, 2)
  second.resolve({ success: true, data: [connection('b', 'B服务'), connection('a', 'A服务')] })
  const listB = await b
  assert.deepEqual(listB.map((item: any) => item.id), ['b', 'a'])
  assert.deepEqual(state.connections.value.map((item: any) => item.id), ['b', 'a'])
  assert.equal(state.selectedId.value, 'b')
  assert.equal(state.draft.display_name, 'B服务')
  assert.equal(state.loading.value, false)

  first.resolve({ success: true, data: [connection('stale', '迟到服务')] })
  assert.equal(await a, null)
  assert.deepEqual(state.connections.value.map((item: any) => item.id), ['b', 'a'])
  assert.equal(state.selectedId.value, 'b')
  assert.equal(state.draft.display_name, 'B服务')
  assert.equal(state.loading.value, false)
  assert.equal(state.error.value, '')

  assert.equal(state.selectConnection('a'), true)
  assert.equal(state.draft.display_name, 'A服务')
  assert.equal(state.selectConnection('b'), true)
  assert.equal(state.draft.display_name, 'B服务')

  const pending = deferred<any>()
  put.mock.mockImplementationOnce(() => pending.promise)
  const saving = state.saveConnection({ display_name: 'B改名' })
  assert.equal(put.mock.callCount(), 1)
  assert.equal(put.mock.calls[0].arguments[0], '/api/v1/bank/space/admin/model-connections/b')
  assert.equal(state.selectConnection('a'), true)
  pending.reject({
    $httpStatus: 409,
    status: 409,
    message: 'B 连接冲突',
    error: {
      code: 'embedding_in_use',
      details: { libraries: [{ id: 'kb', name: '库', documents: 1 }], total: 1 },
    },
  })
  assert.equal(await saving, null)
  assert.equal(state.selectedId.value, 'a')
  assert.equal(state.draft.display_name, 'A服务')
  assert.equal(state.conflict.value, null)
  assert.equal(state.error.value, '')
  assert.equal(state.saving.value, false)
  assert.equal(state.connections.value.find((item: any) => item.id === 'b').display_name, 'B服务')
})

test('密钥只在提交请求体中出现，不进入响应式状态或错误文本', async context => {
  const secret = 'sk-one-time-secret-42'
  const raw = connection('c1', '智云网关')
  const firstPut = deferred<unknown>()
  const get = context.mock.fn(async () => ({ success: true, data: [raw] }))
  const put = context.mock.fn((_url: string, _body: unknown, _config?: unknown): Promise<any> => firstPut.promise)
  const post = context.mock.fn(async (..._args: any[]): Promise<any> => ({
    success: true,
    data: { models: ['safe-model'], purposes: {}, truncated: false },
  }))
  const { state } = setup(context, { get, put, post })

  await state.load()
  assert.equal(state.selectedId.value, 'c1')
  state.draft.base_url = 'https://new.example/v1'
  const saving = state.saveConnection({ api_key: secret })
  assert.deepEqual(structuredClone(put.mock.calls[0].arguments[1]), {
    base_url: 'https://new.example/v1',
    api_key: secret,
  })
  assert.equal(dump(state).includes(secret), false)
  assert.deepEqual(Object.keys(state.draft).sort(), ['base_url', 'display_name'])

  firstPut.resolve({
    success: true,
    data: {
      connection: {
        ...raw,
        base_url: 'https://new.example/v1',
        models_url: 'https://new.example/v1/models',
        key_configured: true,
        key_set_at: '2026-12-15T09:00:00Z',
        api_key: secret,
        models: raw.models.map(model => ({ ...model, api_key: secret })),
      },
    },
  })
  const saved = await saving
  assert.equal(saved.connection.base_url, 'https://new.example/v1')
  assert.equal(state.connections.value[0].base_url, 'https://new.example/v1')
  assert.equal(state.draft.base_url, 'https://new.example/v1')
  assert.equal(dump(state).includes(secret), false)

  put.mock.mockImplementationOnce(async () => {
    throw { status: 500, message: `网关拒绝密钥 ${secret}`, api_key: secret }
  })
  const failed = await state.saveConnection({ api_key: secret, display_name: '失败改名' })
  assert.equal(failed, null)
  assert.equal(state.error.value.includes(secret), false)
  assert.match(state.error.value, /\*\*\*/)
  assert.equal(dump(state).includes(secret), false)
  assert.deepEqual(Object.keys(state.draft).sort(), ['base_url', 'display_name'])

  const discoverResponse = deferred<unknown>()
  post.mock.mockImplementationOnce(() => discoverResponse.promise)
  const discovering = state.discover(secret)
  assert.deepEqual(structuredClone(post.mock.calls[0].arguments[1]), { api_key: secret })
  assert.equal(dump(state).includes(secret), false)
  discoverResponse.resolve({
    success: true,
    data: {
      models: ['safe-model', secret],
      purposes: { [secret]: 'KnowledgeQA' },
      truncated: false,
    },
  })
  const discovered = await discovering
  assert.deepEqual(structuredClone(discovered), { models: ['safe-model'], purposes: {}, truncated: false })
  assert.equal(dump(state).includes(secret), false)
})

test('409 使用清单写入冲突状态并保留使用库明细', async context => {
  const raw = connection('c1', '智云网关')
  const libraries = [
    { id: 'kb-1', name: '制度库', documents: 12 },
    { id: 'kb-2', name: '信贷手册', documents: 7 },
  ]
  const get = context.mock.fn(async (): Promise<any> => ({ success: true, data: [raw] }))
  const put = context.mock.fn(async (..._args: any[]): Promise<any> => {
    throw {
      $httpStatus: 409,
      status: 409,
      message: '地址被向量模型锁定',
      code: 'embedding_in_use',
      libraries,
      total: 9,
    }
  })
  const { state } = setup(context, { get, put })
  await state.load()
  assert.equal(state.selectedId.value, 'c1')

  const result = await state.saveConnection({ base_url: 'https://other.example/v1' })
  assert.equal(result, null)
  assert.deepEqual(JSON.parse(JSON.stringify(state.conflict.value)), { code: 'embedding_in_use', libraries, total: 9 })
  assert.equal(state.error.value, '地址被向量模型锁定')
  assert.equal(state.connections.value[0].base_url, raw.base_url)
  assert.equal(state.saving.value, false)

  state.clearConflict()
  assert.equal(state.conflict.value, null)
  assert.equal(state.error.value, '')
})
