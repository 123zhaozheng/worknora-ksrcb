import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import * as vue from 'vue'
import * as vueI18n from 'vue-i18n'
import { createI18n } from 'vue-i18n'
import type {
  Connection,
  ConnectionModel,
  CredentialSyncModel,
  CredentialSyncResultItem,
  ModelCheck,
  UpdateConnectionInput,
} from '@/api/bankModelService'
import zhCN from '../../../i18n/locales/zh-CN.ts'
import { providerTitles } from './providerTitles.ts'
import { fixture as vueFixture } from '../../../test-utils/vueFixture.ts'
import { flush, makeConnection, makeModel, plain, testFixture } from './modelServiceTestUtils.ts'

const providerListFile = new URL('./ProviderList.vue', import.meta.url)
const providerDetailFile = new URL('./ProviderDetail.vue', import.meta.url)
const pageFile = new URL('./ModelServicePage.vue', import.meta.url)
const apiSource = readFileSync(new URL('../../../api/bankModelService.ts', import.meta.url), 'utf8')
const hookSource = readFileSync(new URL('./useModelService.ts', import.meta.url), 'utf8')
const connectionsPath = '/api/v1/bank/space/admin/model-connections'
const checkPath = '/api/v1/bank/space/admin/model-check'

type ApiReply<T = unknown> = { success: boolean; data: T }
type KeySubmitOutcome = {
  status: 'done' | 'confirmation' | 'failed' | 'stale'
  results: CredentialSyncResultItem[]
  checks: Record<string, { state: 'passed' | 'failed' | 'error' | 'skipped'; latency_ms?: number; error?: string }>
  message?: string
  targets?: CredentialSyncModel[]
}
type SubmitKey = (apiKey: string, confirmModels: string[], signal: AbortSignal) => Promise<KeySubmitOutcome>
type CheckConnection = (signal: AbortSignal) => Promise<{ ok: boolean; message: string }>

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(res => { resolve = res })
  return { promise, resolve }
}

async function settle() {
  await flush()
  await flush()
}

function detail(
  context: TestContext,
  options: {
    connection?: ReturnType<typeof makeConnection>
    draft?: { display_name: string; base_url: string }
    dirty?: boolean
    submitKey?: SubmitKey
    checkConnection?: CheckConnection
  } = {},
) {
  const host = vueFixture(context)
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zhCN } })
  const connection = vue.reactive(options.connection ?? makeConnection())
  const draft = vue.reactive(options.draft ?? {
    display_name: connection.display_name,
    base_url: connection.base_url,
  })
  const submitKey = context.mock.fn<SubmitKey>(options.submitKey ?? (async () => ({
    status: 'done', results: [], checks: {},
  })))
  const checkConnection = context.mock.fn<CheckConnection>(
    options.checkConnection ?? (async () => ({ ok: true, message: '' })),
  )
  const messageClose = context.mock.fn()
  const messageSuccess = context.mock.fn((_message: string) => Promise.resolve({ close() {} }))
  const messageError = context.mock.fn((_message: string) => Promise.resolve({ close() {} }))
  const mounted = host.component(providerDetailFile, {
    'vue-i18n': { ...vueI18n, useI18n: () => i18n.global },
    'tdesign-vue-next': { MessagePlugin: { success: messageSuccess, error: messageError, close: messageClose } },
  }, {
    connection,
    draft,
    dirty: options.dirty ?? false,
    saving: false,
    loading: false,
    submitKey,
    retryChecks: context.mock.fn(async () => ({})),
    checkConnection,
  })
  const vm = mounted.vm.$.setupState
  return {
    vm,
    close: mounted.close,
    connection,
    draft,
    submitKey,
    checkConnection,
    messageSuccess,
    messageError,
    messageClose,
    i18n,
  }
}

test('服务商列表按启用状态分组，搜索不改变分组归属', async context => {
  const { i18n, mount } = testFixture(context)
  const connections = [
    makeConnection([makeModel('chat-1', 'KnowledgeQA')], {
      id: 'enabled-1', display_name: '智云网关', provider: 'generic', enabled: true,
    }),
    makeConnection([], {
      id: 'disabled-1', display_name: '停用网关', provider: 'openai', enabled: false,
    }),
  ]
  const { vm } = mount(providerListFile, {
    '@/stores/modelProvidersState': { pickLocalized: (_labels: unknown, _locale: string, fallback: string) => fallback },
  }, {
    connections,
    providers: [],
    selectedId: 'enabled-1',
    disabled: false,
    togglingIds: [],
    onSelect: context.mock.fn(),
    onToggle: context.mock.fn(),
  }, { webGlobals: true })
  assert.deepEqual(plain(vm.groups.map((group: { key: string; label: string; items: Connection[] }) => ({
    key: group.key,
    label: group.label,
    ids: group.items.map(item => item.id),
  }))), [
    { key: 'enabled', label: i18n.global.t('bankAdmin.modelService.providerList.enabled'), ids: ['enabled-1'] },
    { key: 'disabled', label: i18n.global.t('bankAdmin.modelService.providerList.disabled'), ids: ['disabled-1'] },
  ])
  vm.query = 'gateway.example'
  await flush()
  assert.equal(vm.filtered.length, 2)
  vm.query = '停用'
  await flush()
  assert.deepEqual(plain(vm.filtered.map((item: Connection) => item.id)), ['disabled-1'])
  assert.equal(vm.groups.length, 1)
  assert.equal(vm.groups[0].key, 'disabled')
})

test('被使用的向量模型锁定连接地址，未保存连接草稿时禁止改密钥', async context => {
  const locked = makeModel('embed-1', 'Embedding', {
    dimension: 1024,
    usage: { libraries: 2, default_for: ['embedding'] },
    locked_fields: ['name', 'base_url', 'dimension', 'provider', 'spec', 'source'],
  })
  const connection = makeConnection([locked], { key_configured: false, editable: true })
  const { vm, submitKey } = detail(context, {
    connection,
    draft: { display_name: connection.display_name, base_url: 'https://other.example/v1' },
    dirty: true,
  })
  assert.equal(vm.addressLockedByUsage, true)
  assert.equal(vm.addressInputDisabled, true)
  assert.equal(vm.addressBlocked, true)
  assert.equal(vm.canSave, false)
  assert.equal(vm.canDelete, false)
  vm.startKeyChange()
  assert.equal(vm.keyEditing, false)
  vm.keyInput = { value: 'sk-dirty-secret', focus() {} }
  vm.submitKey()
  assert.equal(vm.keyInput.value, '')
  assert.equal(submitKey.mock.callCount(), 0)
  assert.match(vm.keyNotice, /先保存或撤销连接信息修改/)
})

test('空连接保存密钥后继续锁定地址', async context => {
  const connection = makeConnection([], { key_configured: false, editable: true })
  const { vm, connection: liveConnection, draft, submitKey } = detail(context, { connection })
  assert.equal(vm.addressLockedByKey, false)

  vm.startKeyChange()
  assert.equal(vm.keyEditing, true)
  assert.deepEqual(plain(vm.targetModels), [])
  const secret = 'sk-empty-save-42'
  vm.keyInput = { value: secret, focus() {} }
  vm.onKeyInput({ target: { value: secret } })
  const pending = vm.submitKey()
  assert.equal(submitKey.mock.callCount(), 1)
  assert.equal(submitKey.mock.calls[0].arguments[0], secret)
  assert.deepEqual(plain(submitKey.mock.calls[0].arguments[1]), [])
  assert.equal(vm.keyInput.value, '')
  await pending
  assert.equal(vm.keyEditing, false)
  assert.equal(vm.keyOutcome.status, 'done')
  assert.equal(vm.results.length, 0)

  liveConnection.key_configured = true
  draft.base_url = 'https://other.example/v1'
  await flush()
  assert.equal(vm.addressLockedByKey, true)
  assert.equal(vm.addressInputDisabled, true)
  assert.equal(vm.addressBlocked, true)
})

test('密钥只在提交瞬间读取并清空，按服务端清单确认且只重试失败项', async context => {
  const models = [
    makeModel('chat-1', 'KnowledgeQA'),
    makeModel('embed-1', 'Embedding', {
      dimension: 1024,
      usage: { libraries: 2, default_for: ['embedding'] },
      locked_fields: ['name', 'base_url', 'dimension'],
    }),
    makeModel('rerank-1', 'Rerank'),
  ]
  const connection = makeConnection(models, { key_configured: false, editable: true })
  const first = deferred<KeySubmitOutcome>()
  const { vm, submitKey, i18n } = detail(context, {
    connection,
    submitKey: () => first.promise,
  })
  vm.startKeyChange()
  assert.equal(vm.keyEditing, true)
  const secret = 'sk-one-time-42'
  vm.keyInput = { value: secret, focus() {} }
  vm.onKeyInput({ target: { value: secret } })
  const pending = vm.submitKey()
  assert.equal(vm.keyInput.value, '')
  assert.equal(submitKey.mock.callCount(), 1)
  assert.equal(submitKey.mock.calls[0].arguments[0], secret)
  assert.deepEqual(plain(submitKey.mock.calls[0].arguments[1]), ['model-chat-1', 'model-embed-1', 'model-rerank-1'])
  assert.ok(submitKey.mock.calls[0].arguments[2] instanceof AbortSignal)
  assert.equal(JSON.stringify([vm.keyEntered, vm.keyNotice, vm.keyOutcome, vm.confirmTargets]).includes(secret), false)

  const targets = [
    { id: 'model-chat-1', name: 'chat-1', display_name: 'chat-1' },
    { id: 'model-embed-1', name: 'embed-1', display_name: 'embed-1' },
    { id: 'model-rerank-1', name: 'rerank-1', display_name: 'rerank-1' },
  ]
  first.resolve({ status: 'confirmation', results: [], checks: {}, targets })
  await pending
  assert.equal(vm.keyEditing, true)
  assert.deepEqual(plain(vm.confirmTargets), targets)
  assert.equal(vm.keyNotice, i18n.global.t('bankAdmin.modelService.providerDetail.keyConfirmAgain'))

  const second = deferred<KeySubmitOutcome>()
  submitKey.mock.mockImplementationOnce(() => second.promise)
  vm.keyInput = { value: secret, focus() {} }
  vm.onKeyInput({ target: { value: secret } })
  const retryPending = vm.submitKey()
  assert.equal(vm.keyInput.value, '')
  assert.deepEqual(plain(submitKey.mock.calls[1].arguments[1]), ['model-chat-1', 'model-embed-1', 'model-rerank-1'])
  second.resolve({
    status: 'done',
    results: [
      { model_id: 'model-chat-1', name: 'chat-1', ok: true },
      { model_id: 'model-embed-1', name: 'embed-1', ok: true },
      { model_id: 'model-rerank-1', name: 'rerank-1', ok: false, error: '更新密钥失败，可重试' },
    ],
    checks: { 'model-embed-1': { state: 'failed' } },
  })
  await retryPending
  assert.equal(vm.keyEditing, false)
  assert.equal(vm.failedSyncItems.length, 1)
  assert.equal(vm.vectorWarnings.length, 1)
  assert.match(vm.vectorWarnings[0], /影响 2 个库/)

  vm.retryFailedSync()
  assert.equal(vm.keyEditing, true)
  assert.equal(vm.keyMode, 'retry')
  assert.deepEqual(plain(vm.targetModels.map((item: CredentialSyncModel) => item.id)), ['model-rerank-1'])
  const third = deferred<KeySubmitOutcome>()
  submitKey.mock.mockImplementationOnce(() => third.promise)
  vm.keyInput = { value: secret, focus() {} }
  vm.onKeyInput({ target: { value: secret } })
  const lastPending = vm.submitKey()
  assert.deepEqual(plain(submitKey.mock.calls[2].arguments[1]), ['model-rerank-1'])
  third.resolve({
    status: 'done',
    results: [{ model_id: 'model-rerank-1', name: 'rerank-1', ok: true }],
    checks: {},
  })
  await lastPending
  assert.equal(vm.failedSyncItems.length, 0)
  assert.equal(vm.vectorWarnings.length, 0)
  assert.equal(JSON.stringify([vm.results, vm.checks, vm.keyOutcome]).includes(secret), false)
})

test('视觉模型按真实复测状态展示标签并参与连接检测', async context => {
  const vision = makeModel('vision-1', 'VLLM', { check: undefined })
  const submitKey: SubmitKey = async () => ({
    status: 'done',
    results: [{ model_id: vision.id, name: vision.name, ok: true }],
    checks: { [vision.id]: { state: 'failed' } },
  })
  const { vm, i18n, checkConnection } = detail(context, {
    connection: makeConnection([vision], { key_configured: false, editable: true }),
    submitKey,
  })

  assert.equal(vm.canCheck, true)
  await vm.runConnectionCheck()
  assert.equal(checkConnection.mock.callCount(), 1)

  vm.startKeyChange()
  const secret = 'sk-vision-label-42'
  vm.keyInput = { value: secret, focus() {} }
  vm.onKeyInput({ target: { value: secret } })
  await vm.submitKey()
  assert.equal(vm.keyOutcome.status, 'done')
  assert.equal(
    vm.checkLabel(vm.results[0]),
    i18n.global.t('bankAdmin.modelService.providerDetail.checkFailed'),
  )
})

test('连接检测成功经顶部消息反馈并保留耗时，重复检测不叠加旧消息', async context => {
  const connection = makeConnection([makeModel('chat-1', 'KnowledgeQA')])
  const first = deferred<{ ok: boolean; message: string }>()
  const second = deferred<{ ok: boolean; message: string }>()
  let calls = 0
  const checkConnection = context.mock.fn<CheckConnection>(signal => {
    assert.ok(signal instanceof AbortSignal)
    calls += 1
    return calls === 1 ? first.promise : second.promise
  })
  const { vm, messageSuccess, messageError, messageClose } = detail(context, { connection, checkConnection })

  const pendingFirst = vm.runConnectionCheck()
  assert.equal(vm.checking, true)
  await vm.runConnectionCheck()
  assert.equal(checkConnection.mock.callCount(), 1)
  assert.equal(messageSuccess.mock.callCount(), 0)

  first.resolve({ ok: true, message: '检测通过 · 1004 ms' })
  await pendingFirst
  await settle()
  assert.equal(vm.checking, false)
  assert.equal(messageSuccess.mock.callCount(), 1)
  assert.equal(messageSuccess.mock.calls[0].arguments[0], '检测通过 · 1004 ms')
  assert.equal(messageError.mock.callCount(), 0)
  assert.equal(messageClose.mock.callCount(), 0)

  const pendingSecond = vm.runConnectionCheck()
  assert.equal(messageClose.mock.callCount(), 1)
  assert.equal(vm.checking, true)
  second.resolve({ ok: true, message: '检测通过 · 218 ms' })
  await pendingSecond
  await settle()
  assert.equal(checkConnection.mock.callCount(), 2)
  assert.equal(messageSuccess.mock.callCount(), 2)
  assert.equal(messageSuccess.mock.calls[1].arguments[0], '检测通过 · 218 ms')
  assert.equal(messageError.mock.callCount(), 0)

})

test('连接检测未通过与请求异常经顶部错误消息反馈', async context => {
  let calls = 0
  const checkConnection = context.mock.fn<CheckConnection>(async () => {
    calls += 1
    if (calls === 1) return { ok: false, message: '检测未通过，请核对密钥、地址或模型配置。' }
    throw new Error('offline')
  })
  const { vm, messageSuccess, messageError, messageClose, i18n } = detail(context, { checkConnection })

  await vm.runConnectionCheck()
  await settle()
  assert.equal(vm.checking, false)
  assert.equal(messageError.mock.callCount(), 1)
  assert.equal(
    messageError.mock.calls[0].arguments[0],
    '检测未通过，请核对密钥、地址或模型配置。',
  )
  assert.equal(messageSuccess.mock.callCount(), 0)
  assert.equal(vm.keyNotice, '')

  await vm.runConnectionCheck()
  await settle()
  assert.equal(messageError.mock.callCount(), 2)
  assert.equal(
    messageError.mock.calls[1].arguments[0],
    i18n.global.t('bankAdmin.modelService.common.checkRequestFailed'),
  )
  assert.equal(messageSuccess.mock.callCount(), 0)
  assert.equal(messageClose.mock.callCount(), 1)
})

test('切换连接后旧检测结果与已显示的旧消息均被抑制', async context => {
  const pendingCheck = deferred<{ ok: boolean; message: string }>()
  let firstSignal: AbortSignal | undefined
  let calls = 0
  const checkConnection = context.mock.fn<CheckConnection>(signal => {
    calls += 1
    if (calls === 1) {
      firstSignal = signal
      return pendingCheck.promise
    }
    return Promise.resolve({ ok: true, message: '检测通过 · 86 ms' })
  })
  const { vm, connection, messageSuccess, messageError, messageClose } = detail(context, { checkConnection })

  const pending = vm.runConnectionCheck()
  assert.equal(vm.checking, true)
  connection.id = 'conn-2'
  pendingCheck.resolve({ ok: true, message: '检测通过 · 1004 ms' })
  await pending
  await flush()
  assert.equal(firstSignal?.aborted, true)
  assert.equal(vm.checking, false)
  assert.equal(messageSuccess.mock.callCount(), 0)
  assert.equal(messageError.mock.callCount(), 0)

  await vm.runConnectionCheck()
  await settle()
  assert.equal(messageSuccess.mock.callCount(), 1)
  assert.equal(messageSuccess.mock.calls[0].arguments[0], '检测通过 · 86 ms')
  assert.equal(messageClose.mock.callCount(), 0)

  connection.id = 'conn-3'
  await flush()
  assert.equal(messageClose.mock.callCount(), 1)
})

test('卸载会取消未完成的连接检测并抑制过期消息', async context => {
  const pendingCheck = deferred<{ ok: boolean; message: string }>()
  let signal: AbortSignal | undefined
  const checkConnection = context.mock.fn<CheckConnection>(nextSignal => {
    signal = nextSignal
    return pendingCheck.promise
  })
  const { vm, close, messageSuccess, messageError, messageClose } = detail(context, { checkConnection })

  const pending = vm.runConnectionCheck()
  assert.equal(vm.checking, true)
  close()
  assert.equal(signal?.aborted, true)
  pendingCheck.resolve({ ok: true, message: '检测通过 · 1004 ms' })
  await pending
  await settle()
  assert.equal(messageSuccess.mock.callCount(), 0)
  assert.equal(messageError.mock.callCount(), 0)
  assert.equal(messageClose.mock.callCount(), 0)
})

test('连接页兼容真实 M1 响应：旧模型只读、向量锁和扁平密钥回执', async context => {
  const m1Connection = {
    id: 'conn-1', scope: 'bank', provider: 'generic', display_name: '智云网关',
    base_url: 'https://gateway.example/v1', models_url: 'https://gateway.example/v1/models',
    enabled: true, key_configured: true, key_set_at: '2026-12-15T08:00:00Z',
    last_fetch_at: '2026-12-15T08:10:00Z', editable: true, locked: true,
    models: [
      {
        id: 'chat-1', name: 'qwen-max', display_name: '对话一号', type: 'KnowledgeQA',
        context_window: 131072, max_output_tokens: 8192, temperature: 0.3, top_p: 0.85,
        status: 'active', check: { ok: true, at: '2026-12-15T08:11:00Z', latency_ms: 24 },
        usage: { libraries: 0, default_for: [] }, locked_fields: [],
      },
      {
        id: 'embed-1', name: 'bge-m3', display_name: '向量一号', type: 'Embedding', dimension: 1024,
        status: 'active', check: { ok: true, at: '2026-12-15T08:12:00Z', latency_ms: 31 },
        usage: { libraries: 2, default_for: ['embedding'] },
        locked_fields: ['name', 'base_url', 'dimension', 'provider', 'spec', 'source'],
      },
      {
        id: 'vision-1', name: 'qwen-vl-max', display_name: '视觉一号', type: 'VLLM',
        status: 'active', check: { ok: true, at: '2026-12-15T08:13:00Z', latency_ms: 26 },
        usage: { libraries: 0, default_for: [] }, locked_fields: [],
      },
      {
        id: 'legacy-asr', name: 'whisper', display_name: '历史语音', type: 'ASR',
        status: 'active', usage: { libraries: 0, default_for: [] }, locked_fields: [],
      },
    ],
  }
  const { models: _models, ...connectionView } = m1Connection
  const affected = [
    { id: 'chat-1', name: 'qwen-max', display_name: '对话一号', type: 'KnowledgeQA' },
    { id: 'embed-1', name: 'bge-m3', display_name: '向量一号', type: 'Embedding' },
    { id: 'vision-1', name: 'qwen-vl-max', display_name: '视觉一号', type: 'VLLM' },
  ]
  const m1Confirmation = {
    ...connectionView, editable: true, locked: true,
    models: affected, credential_models: affected, requires_confirmation: true,
  }
  const m1Results = [
    { model_id: 'chat-1', name: 'qwen-max', display_name: '对话一号', ok: true },
    { model_id: 'embed-1', name: 'bge-m3', display_name: '向量一号', ok: false, error: '更新密钥失败，可重试', retryable: true },
    { model_id: 'vision-1', name: 'qwen-vl-max', display_name: '视觉一号', ok: true },
  ]
  const m1Done = {
    ...connectionView, editable: true, locked: true, key_configured: true,
    models: affected, credential_models: affected, requires_confirmation: false,
    results: m1Results, failed: m1Results.filter(item => !item.ok), sync_results: m1Results,
  }

  let putStage: 'confirm' | 'done' = 'confirm'
  const get = context.mock.fn(async (url: string, _config?: { signal?: AbortSignal }): Promise<ApiReply> => {
    assert.equal(url, connectionsPath)
    return { success: true, data: [structuredClone(m1Connection)] }
  })
  const put = context.mock.fn(async (_url: string, _body: UpdateConnectionInput): Promise<ApiReply> => ({
    success: true, data: structuredClone(putStage === 'confirm' ? m1Confirmation : m1Done),
  }))
  const post = context.mock.fn(async (url: string, body: { id: string }): Promise<ApiReply<ModelCheck>> => {
    if (url === checkPath) return { success: true, data: { ok: true, at: '2026-12-15T08:20:00Z', latency_ms: 19 } }
    throw new Error(`Unexpected POST ${url} ${body.id}`)
  })
  const request = { get, put, post, patch: context.mock.fn(), del: context.mock.fn() }
  const host = vueFixture(context)
  const api = host.evaluate(apiSource, { '@/utils/request': request })
  const hook = host.evaluate(hookSource, { vue, '@/api/bankModelService': api })
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zhCN } })
  const { vm } = host.component(pageFile, {
    'vue-i18n': { ...vueI18n, useI18n: () => i18n.global },
    './useModelService': hook,
    '@/api/bankModelService': api,
    '@/utils/request': request,
    '@/stores/auth': { useAuthStore: () => ({ isSystemAdmin: true, currentUserId: 'admin', effectiveTenantId: 1 }) },
    '@/stores/modelProviders': {
      useModelProvidersStore: () => ({
        ensureLoaded: async () => {},
        providersFor: () => [],
        labelFor: (_id: string) => '',
        providerById: () => undefined,
      }),
    },
    '@/stores/modelProvidersState': { pickLocalized: (_labels: unknown, _locale: string, fallback: string) => fallback },
    'vue-router': { useRoute: () => ({ query: {} }) },
    'tdesign-vue-next': {
      MessagePlugin: { success: context.mock.fn(), warning: context.mock.fn(), error: context.mock.fn() },
    },
  }, {})
  await settle()
  assert.equal(vm.connections.length, 1)
  assert.equal(vm.connections[0].id, 'conn-1')
  assert.deepEqual(plain(vm.connections[0].models.map((item: ConnectionModel) => item.id)), ['chat-1', 'embed-1', 'vision-1'])
  assert.equal(vm.connections[0].models[0].top_p, 0.85)
  assert.deepEqual(plain(vm.connections[0].legacyModels), [
    { id: 'legacy-asr', name: 'whisper', display_name: '历史语音', type: 'ASR', status: 'active' },
  ])
  assert.deepEqual(plain(vm.connections[0].models[1].locked_fields), [
    'name', 'base_url', 'dimension', 'provider', 'spec', 'source',
  ])
  assert.equal(vm.connections[0].models[1].usage.libraries, 2)

  const secret = 'sk-m1-confirm-42'
  const signal = new AbortController().signal
  const confirmation = await vm.submitConnectionKey(secret, [], signal)
  assert.equal(confirmation.status, 'confirmation')
  assert.deepEqual(plain(confirmation.targets), affected.map(item => ({
    id: item.id, name: item.name, display_name: item.display_name,
  })))
  assert.deepEqual(plain(put.mock.calls[0].arguments[1]), { api_key: secret })

  putStage = 'done'
  const done = await vm.submitConnectionKey(secret, ['chat-1', 'embed-1', 'vision-1'], signal)
  assert.equal(done.status, 'done')
  assert.deepEqual(plain(done.results), [
    { model_id: 'chat-1', name: 'qwen-max', ok: true },
    { model_id: 'embed-1', name: 'bge-m3', ok: false, error: '更新密钥失败，可重试' },
    { model_id: 'vision-1', name: 'qwen-vl-max', ok: true },
  ])
  assert.deepEqual(plain(put.mock.calls[1].arguments[1]), {
    api_key: secret, confirm_models: ['chat-1', 'embed-1', 'vision-1'],
  })
  assert.deepEqual(plain(post.mock.calls.map(call => call.arguments.slice(0, 2))), [
    [checkPath, { id: 'chat-1' }],
    [checkPath, { id: 'vision-1' }],
  ])
  assert.equal(done.checks['chat-1'].state, 'passed')
  assert.equal(done.checks['vision-1'].state, 'passed')
  assert.equal(done.checks['legacy-asr'], undefined)
  assert.equal(get.mock.callCount(), 2)
  assert.equal(JSON.stringify([confirmation, done, vm.error, vm.connections, vm.syncResults]).includes(secret), false)

  const retried = await vm.retryConnectionChecks(['vision-1', 'legacy-asr'], signal)
  assert.deepEqual(plain(retried), { 'vision-1': { state: 'passed', latency_ms: 19 } })
  assert.equal(post.mock.callCount(), 3)
  assert.deepEqual(plain(post.mock.calls[2].arguments[1]), { id: 'vision-1' })

  m1Connection.models = m1Connection.models.filter(model => model.id === 'vision-1')
  await vm.retryLoad()
  const checked = await vm.checkSelectedConnection(signal)
  assert.equal(checked.ok, true)
  assert.equal(post.mock.callCount(), 4)
  assert.deepEqual(plain(post.mock.calls[3].arguments[1]), { id: 'vision-1' })
})

test('模型页汇总用途、连接和密钥草稿；取消离开保留，写入中不允许丢弃', async context => {
  const host = vueFixture(context)
  const get = async () => ({ success: true, data: [] })
  const request = { get }
  const api = host.evaluate(apiSource, { '@/utils/request': request })
  const hook = host.evaluate(hookSource, { vue, '@/api/bankModelService': api })
  let prompt!: { onConfirm: () => void; onClose: () => void }
  const { vm } = host.component(pageFile, {
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    './useModelService': hook,
    '@/api/bankModelService': api,
    '@/utils/request': request,
    '@/stores/auth': { useAuthStore: () => ({ isSystemAdmin: true }) },
    '@/stores/modelProviders': { useModelProvidersStore: () => ({ ensureLoaded: async () => {} }) },
    '@/stores/modelProvidersState': {},
    'vue-router': { useRoute: () => ({ query: {} }) },
    'tdesign-vue-next': {
      DialogPlugin: { confirm: (options: typeof prompt) => {
        prompt = options
        return { destroy() {} }
      } },
    },
  })
  await settle()
  assert.equal(vm.confirmLeave(), true)
  vm.slotsBar = { dirty: true, saving: false, reset() { vm.slotsBar.dirty = false } }
  const pending = vm.confirmLeave()
  assert.equal(vm.confirmLeave(), pending)
  prompt.onClose()
  assert.equal(await pending, false)
  assert.equal(vm.defaultsDirty, true)
  vm.slotsBar.saving = true
  assert.equal(vm.confirmLeave(), false)
  vm.slotsBar.saving = false
  vm.reset()
  assert.equal(vm.confirmLeave(), true)
  vm.detail = { keyEditing: true, keyBusy: false, cancelKeyEditor() { vm.detail.keyEditing = false } }
  const discard = vm.confirmLeave()
  prompt.onConfirm()
  assert.equal(await discard, true)
  vm.reset()
  assert.equal(vm.confirmLeave(), true)
  vm.connections = [makeConnection()]
  await vm.selectConnection(vm.connections[0].id)
  vm.draft.display_name = '未保存的连接名称'
  assert.equal(vm.detailDirty, true)
  vm.reset()
  assert.equal(vm.confirmLeave(), true)
})

test('历史网关地址仅在配置字段显示，别名按连接 ID 稳定编号且保留自定义名称', () => {
  const addresses = ['http://localhost/v1', 'aigw.example.com', '127.0.0.1:5363', '[::1]:5363',
    '2001:db8::beef', 'localhost', 'intranet', 'internal:8999', 'http://127.0.0.1:5363/v1']
  const connections = [...addresses, '行内服务 V3.2', 'OpenAI', 'OpenAI · 1'].map((name, index) =>
    makeConnection([], {
      id: 'id' + index, provider: 'openai', display_name: name, base_url: 'http://intranet/api',
    }))
  const labels = providerTitles(connections, () => 'OpenAI', '其他服务')
  const reordered = providerTitles([...connections].reverse(), () => 'OpenAI', '其他服务')
  for (const [index, address] of addresses.entries()) {
    const item = connections[index]
    assert.equal(item.display_name, address)
    assert.equal(labels.get(item.id), 'OpenAI · ' + (index + 2))
    assert.equal(reordered.get(item.id), labels.get(item.id))
  }
  assert.equal(new Set(labels.values()).size, connections.length)
  assert.equal(labels.get('id9'), '行内服务 V3.2')
  assert.equal(labels.get('id10'), 'OpenAI')
  assert.equal(providerTitles([connections[2]], () => 'https://address.invalid', '其他服务').get('id2'), '其他服务')
})
