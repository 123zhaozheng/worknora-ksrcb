import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { reactive } from 'vue'
import type {
  CandidateCheckInput,
  CandidateCheckResult,
  Connection,
  CreateConnectionModelsInput,
  CreateModelsResult,
  DiscoverResult,
  ModelCheck,
} from '@/api/bankModelService'
import { flush, makeConnection, makeModel, plain, testFixture } from './modelServiceTestUtils.ts'

const file = new URL('./ModelFetchPanel.vue', import.meta.url)

type DiscoverInput = { api_key?: string }
type BatchCreateInput = CreateConnectionModelsInput & { api_key?: string }
type CandidateRow = {
  name: string
  selected: boolean
  declaredDimension: string
  measuredDimension?: number
  checkState: 'idle' | 'checking' | 'passed' | 'failed'
  checkError: string
  saveState: 'idle' | 'saving' | 'saved' | 'failed' | 'unknown'
  saveError: string
  canRetry: boolean
}

function candidate(rows: readonly CandidateRow[], name: string) {
  const row = rows.find(item => item.name === name)
  assert.ok(row)
  return row
}

function names(rows: readonly CandidateRow[]) {
  return Array.from(rows, row => row.name)
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(resolvePromise => {
    resolve = resolvePromise
  })
  return { promise, resolve }
}

test('获取和手动添加共用四种模型用途，仅获取列表允许忽略', async context => {
  const { vm } = await panel(context, { catalog: [] })
  const expected = [
    { value: 'KnowledgeQA', label: '语言模型' },
    { value: 'Embedding', label: '向量' },
    { value: 'Rerank', label: '重排' },
    { value: 'VLLM', label: '多模态' },
  ]
  assert.deepEqual(plain(vm.manualPurposes), expected)
  assert.deepEqual(plain(vm.purposeOptions), [...expected, { value: 'ignore', label: '忽略' }])
})

async function panel(context: TestContext, options: {
  connection?: Connection
  catalog?: string[]
  discover?: (id: string, input: DiscoverInput, signal?: AbortSignal) => Promise<DiscoverResult>
  checkCandidate?: (id: string, input: CandidateCheckInput, signal?: AbortSignal) => Promise<CandidateCheckResult>
  createModels?: (id: string, body: BatchCreateInput, signal?: AbortSignal) => Promise<CreateModelsResult>
  checkModel?: (id: string, signal?: AbortSignal) => Promise<ModelCheck>
} = {}) {
  const { i18n, mount } = testFixture(context)
  const connection = options.connection ?? makeConnection()
  const discoverImpl: NonNullable<typeof options.discover> = options.discover ?? (async () => ({
    models: options.catalog ?? ['gpt-4o', 'bge-m3', 'rerank-v1'],
    purposes: {},
    truncated: false,
  }))
  const checkCandidateImpl: NonNullable<typeof options.checkCandidate> =
    options.checkCandidate ?? (async (_id: string, input: CandidateCheckInput) => (
      input.type === 'Embedding' ? { ok: true, dimension: 1024 } : { ok: true }
    ))
  const createModelsImpl: NonNullable<typeof options.createModels> =
    options.createModels ?? (async (_id: string, body: BatchCreateInput) => ({
      results: body.models.map(entry => ({
        name: entry.name,
        ok: true,
        id: `new-${entry.name}`,
      })),
    }))
  const checkModelImpl: NonNullable<typeof options.checkModel> = options.checkModel ?? (async () => ({
    ok: true, at: '2026-12-15T10:00:00Z', latency_ms: 12,
  }))
  const discover = context.mock.fn(discoverImpl)
  const checkCandidate = context.mock.fn(checkCandidateImpl)
  const createModels = context.mock.fn(createModelsImpl)
  const checkModel = context.mock.fn(checkModelImpl)
  const api = { discover, checkCandidate, createModels, checkModel }
  const messages = { success: context.mock.fn(), warning: context.mock.fn(), error: context.mock.fn() }
  const { vm } = mount(file, {
    'tdesign-vue-next': { MessagePlugin: messages },
    '@/api/bankModelService': { bankModelService: api },
  }, {
    connection,
    initialMode: 'fetch',
    onClose: context.mock.fn(),
    onRefresh: context.mock.fn(),
  })
  await flush()
  return { vm, i18n, connection, discover, checkCandidate, createModels, checkModel, messages }
}

test('勾选向量候选会实测维度，声明值不一致时禁止保存，一致时按实测维度保存', async context => {
  const result = await panel(context)
  const { vm, checkCandidate, createModels, checkModel } = result
  const vector = candidate(vm.candidates, 'bge-m3')

  vm.selectRow(vector, true)
  await flush()
  assert.deepEqual(plain(checkCandidate.mock.calls[0].arguments[1]), {
    provider: 'generic',
    name: 'bge-m3',
    type: 'Embedding',
  })
  assert.equal(vector.measuredDimension, 1024)
  assert.equal(vm.isVerified(vector), true)

  vector.declaredDimension = '768'
  vm.onDeclaredChanged(vector)
  assert.match(vm.dimensionIssue(vector), /768.*1024/)
  assert.equal(vm.isVerified(vector), false)
  assert.equal(vm.preState(vector).kind, 'bad')
  assert.equal(vm.canSaveSelection, false)
  vm.saveSelected()
  await flush()
  assert.equal(createModels.mock.callCount(), 0)

  vector.declaredDimension = '1024'
  vm.onDeclaredChanged(vector)
  assert.equal(vm.dimensionIssue(vector), '')
  assert.equal(vm.preState(vector).kind, 'ok')
  vm.saveSelected()
  await flush()
  assert.deepEqual(plain(createModels.mock.calls[0].arguments[1]), {
    models: [{ name: 'bge-m3', type: 'Embedding', dimension: 1024 }],
  })
  assert.equal(checkModel.mock.calls[0].arguments[0], 'new-bge-m3')
  assert.equal(vector.saveState, 'saved')
  assert.equal(vector.selected, false)
})

test('视觉候选与手动检测调用真实候选检测', async context => {
  const { vm, i18n, checkCandidate } = await panel(context, { catalog: ['qwen-vl-max'] })
  const vision = candidate(vm.candidates, 'qwen-vl-max')
  assert.equal(vm.preState(vision).text, i18n.global.t('modelSettings.service.common.checks.unchecked'))

  vm.selectRow(vision, true)
  await vm.probeSelected()
  assert.deepEqual(plain(checkCandidate.mock.calls[0].arguments[1]), {
    provider: 'generic', name: 'qwen-vl-max', type: 'VLLM',
  })
  assert.equal(vision.checkState, 'passed')

  vm.setMode('manual')
  vm.manual.name = 'manual-vl'
  vm.manual.type = 'VLLM'
  vm.onManualIdentityChange()
  await vm.probeTarget(vm.manual)
  assert.deepEqual(plain(checkCandidate.mock.calls[1].arguments[1]), {
    provider: 'generic', name: 'manual-vl', type: 'VLLM',
  })
  assert.equal(vm.manual.checkState, 'passed')
})

test('视觉模型保存后执行真实复测并展示结果', async context => {
  const { vm, i18n, checkModel, messages } = await panel(context, {
    catalog: ['qwen-vl-max'],
    checkModel: async () => ({ ok: false, at: '2026-12-15T10:05:00Z', latency_ms: 31 }),
  })
  assert.equal(messages.success.mock.calls[0].arguments[0], i18n.global.t('modelSettings.service.fetch.fetched', { count: 1 }))
  const vision = candidate(vm.candidates, 'qwen-vl-max')
  vm.selectRow(vision, true)
  await flush()
  vm.saveSelected()
  await flush()

  assert.equal(checkModel.mock.callCount(), 1)
  assert.equal(checkModel.mock.calls[0].arguments[0], 'new-qwen-vl-max')
  assert.match(messages.warning.mock.calls[0].arguments[0], /1 项复测未通过/)
  assert.equal(vision.saveError, i18n.global.t('modelSettings.service.fetch.autoCheckNotPassed'))
  assert.equal(
    vm.saveStateText(vision),
    i18n.global.t('modelSettings.service.fetch.addedWithDetail', { detail: vision.saveError }),
  )
})

test('手动保存等待复测期间不提前报通过，失败后换 ID 重置', async context => {
  const pending = deferred<ModelCheck>()
  const connection = reactive(makeConnection())
  const { vm, i18n, checkModel } = await panel(context, {
    connection,
    catalog: [],
    checkModel: () => pending.promise,
  })
  vm.setMode('manual')
  vm.manual.name = 'manual-chat'
  vm.onManualIdentityChange()
  vm.saveManual()
  await flush()

  assert.equal(checkModel.mock.callCount(), 1)
  assert.equal(vm.manual.saveState, 'saving')
  assert.equal(vm.saveStateText(vm.manual), i18n.global.t('modelSettings.service.fetch.saving'))
  assert.equal(vm.manualPrecheckVisible, false)
  connection.models.push(makeModel('manual-chat', 'KnowledgeQA'))
  await flush()
  assert.equal(vm.manualDuplicate, false)

  pending.resolve({ ok: false, at: '2026-12-15T10:05:00Z', latency_ms: 31 })
  await flush()
  assert.equal(vm.manual.saveState, 'saved')
  assert.equal(vm.manual.saveError, i18n.global.t('modelSettings.service.fetch.autoCheckNotPassed'))
  assert.equal(
    vm.saveStateText(vm.manual),
    i18n.global.t('modelSettings.service.fetch.addedWithDetail', { detail: vm.manual.saveError }),
  )
  assert.equal(vm.manualDuplicate, false)

  vm.manual.name = 'manual-chat-2'
  vm.onManualIdentityChange()
  assert.equal(vm.manual.saveState, 'idle')
  assert.equal(vm.manualPrecheckVisible, true)
  assert.equal(vm.manualDuplicate, false)
})

test('批量保存等待自动检测期间不提前显示通过，复测失败与成功分别展示可信结果', async context => {
  const checks = [deferred<ModelCheck>(), deferred<ModelCheck>()]
  let checkIndex = 0
  const connection = reactive(makeConnection())
  const { vm, i18n, checkModel } = await panel(context, {
    connection,
    catalog: ['gpt-4o', 'rerank-v1'],
    checkModel: () => checks[checkIndex++].promise,
  })
  vm.selectVisible('all')
  vm.saveSelected()
  await flush()

  const chat = candidate(vm.candidates, 'gpt-4o')
  const rerank = candidate(vm.candidates, 'rerank-v1')
  assert.equal(chat.saveState, 'saving')
  assert.equal(rerank.saveState, 'saving')
  assert.equal(vm.saveStateText(chat), i18n.global.t('modelSettings.service.fetch.saving'))
  assert.equal(vm.saveStateText(rerank), i18n.global.t('modelSettings.service.fetch.saving'))

  checks[0].resolve({ ok: false, at: '2026-12-15T10:05:00Z', latency_ms: 20 })
  await flush()
  assert.equal(chat.saveState, 'saved')
  assert.equal(chat.saveError, i18n.global.t('modelSettings.service.fetch.autoCheckNotPassed'))
  assert.equal(
    vm.saveStateText(chat),
    i18n.global.t('modelSettings.service.fetch.addedWithDetail', { detail: chat.saveError }),
  )
  assert.equal(rerank.saveState, 'saving')
  assert.equal(vm.saveStateText(rerank), i18n.global.t('modelSettings.service.fetch.saving'))

  checks[1].resolve({ ok: true, at: '2026-12-15T10:06:00Z', latency_ms: 12 })
  await flush()
  assert.equal(rerank.saveState, 'saved')
  assert.equal(rerank.saveError, '')
  assert.equal(vm.saveStateText(rerank), i18n.global.t('modelSettings.service.fetch.addedPassed'))
  assert.deepEqual(checkModel.mock.calls.map(call => call.arguments[0]), ['new-gpt-4o', 'new-rerank-v1'])
})

test('批量保存部分失败后仅重试失败项，已成功项不会重复创建', async context => {
  const result = await panel(context)
  const { vm, createModels, checkModel } = result
  vm.selectVisible('all')
  await flush()
  assert.equal(candidate(vm.candidates, 'bge-m3').measuredDimension, 1024)

  let attempt = 0
  createModels.mock.mockImplementation(async (_id: string, body: BatchCreateInput): Promise<CreateModelsResult> => {
    attempt++
    if (attempt === 1) {
      return {
        results: [
          { name: 'gpt-4o', ok: true, id: 'saved-chat' },
          { name: 'bge-m3', ok: false, error: '维度写入失败' },
          { name: 'rerank-v1', ok: true, id: 'saved-rerank' },
        ],
      }
    }
    return { results: [{ name: body.models[0].name, ok: true, id: 'saved-embedding' }] }
  })
  checkModel.mock.mockImplementation(async (id: string): Promise<ModelCheck> => ({
    ok: id !== 'saved-rerank',
    at: '2026-12-15T10:05:00Z',
    latency_ms: 18,
  }))

  vm.saveSelected()
  await flush()
  assert.deepEqual(plain(createModels.mock.calls[0].arguments[1]), {
    models: [
      { name: 'gpt-4o', type: 'KnowledgeQA' },
      { name: 'bge-m3', type: 'Embedding', dimension: 1024 },
      { name: 'rerank-v1', type: 'Rerank' },
    ],
  })
  assert.equal(candidate(vm.candidates, 'gpt-4o').saveState, 'saved')
  assert.equal(candidate(vm.candidates, 'bge-m3').saveState, 'failed')
  assert.equal(candidate(vm.candidates, 'bge-m3').canRetry, true)
  assert.equal(candidate(vm.candidates, 'rerank-v1').saveState, 'saved')
  assert.ok(candidate(vm.candidates, 'rerank-v1').saveError)
  assert.deepEqual(names(vm.retryRows), ['bge-m3'])

  vm.retryFailed()
  await flush()
  assert.equal(createModels.mock.callCount(), 2)
  assert.deepEqual(plain(createModels.mock.calls[1].arguments[1]), {
    models: [{ name: 'bge-m3', type: 'Embedding', dimension: 1024 }],
  })
  assert.deepEqual(checkModel.mock.calls.map(call => call.arguments[0]), [
    'saved-chat', 'saved-rerank', 'saved-embedding',
  ])
  assert.equal(vm.retryRows.length, 0)
  assert.equal(candidate(vm.candidates, 'bge-m3').saveState, 'saved')
  assert.equal(candidate(vm.candidates, 'bge-m3').selected, false)
})

test('已存在模型和手动重名模型不会重复创建，合法手动模型只提交一次', async context => {
  const existing = makeModel('gpt-4o', 'KnowledgeQA')
  const result = await panel(context, {
    connection: makeConnection([existing]),
    catalog: ['gpt-4o', 'bge-m3'],
  })
  const { vm, createModels, checkModel } = result
  const existingRow = candidate(vm.candidates, 'gpt-4o')
  const vector = candidate(vm.candidates, 'bge-m3')

  assert.equal(vm.existingSame(existingRow), true)
  assert.equal(vm.canAttemptSave(existingRow), false)
  vm.selectRow(existingRow, true)
  assert.equal(existingRow.selected, false)
  vm.selectRow(vector, true)
  await flush()
  vm.saveSelected()
  await flush()
  assert.deepEqual(plain(createModels.mock.calls[0].arguments[1]), {
    models: [{ name: 'bge-m3', type: 'Embedding', dimension: 1024 }],
  })

  vm.setMode('manual')
  vm.manual.name = 'gpt-4o'
  vm.manual.type = 'KnowledgeQA'
  vm.onManualIdentityChange()
  assert.equal(vm.manualDuplicate, true)
  assert.equal(vm.manualPrecheckVisible, true)
  assert.equal(vm.canSaveManual, false)
  await vm.probeTarget(vm.manual)
  assert.equal(vm.manual.checkState, 'passed')
  await vm.persistTargets([vm.manual])
  assert.equal(createModels.mock.callCount(), 1)
  assert.ok(vm.manual.saveError)

  vm.manual.name = 'manual-chat'
  vm.onManualIdentityChange()
  vm.saveManual()
  await flush()
  assert.equal(createModels.mock.callCount(), 2)
  assert.deepEqual(plain(createModels.mock.calls[1].arguments[1]), {
    models: [{ name: 'manual-chat', type: 'KnowledgeQA' }],
  })
  assert.equal(checkModel.mock.callCount(), 2)
  assert.equal(vm.manual.saveState, 'saved')
})

test('无已存密钥时要求临时输入，密钥提交后清空且错误与状态均不回显', async context => {
  const secret = 'sk-one-time-private-42'
  const result = await panel(context, {
    connection: makeConnection([], { key_configured: false }),
    discover: async () => ({
      models: [secret, 'gpt-4o', 'bge-m3'],
      purposes: {},
      truncated: false,
    }),
  })
  const { vm, i18n, discover, checkCandidate, createModels } = result

  await vm.fetchModels()
  assert.equal(discover.mock.callCount(), 0)
  assert.equal(vm.sessionError, i18n.global.t('modelSettings.service.fetch.keyNeededToFetch'))

  vm.keyInput = { value: secret }
  await vm.fetchModels()
  assert.deepEqual(plain(discover.mock.calls[0].arguments[1]), { api_key: secret })
  assert.equal(vm.keyInput.value, '')
  assert.deepEqual(names(vm.candidates), ['gpt-4o', 'bge-m3'])

  const vector = candidate(vm.candidates, 'bge-m3')
  vm.selectRow(vector, true)
  await flush()
  assert.equal(checkCandidate.mock.callCount(), 0)
  checkCandidate.mock.mockImplementationOnce(async (): Promise<CandidateCheckResult> => {
    throw new Error(`认证失败：${secret}`)
  })
  vm.keyInput = { value: secret }
  await vm.probeTarget(vector)
  assert.equal(vm.keyInput.value, '')
  assert.equal(vector.checkState, 'failed')
  assert.equal(vector.checkError.includes(secret), false)
  assert.match(vector.checkError, /\*\*\*/)

  vm.keyInput = { value: secret }
  await vm.probeTarget(vector)
  assert.equal(vector.measuredDimension, 1024)
  vm.saveSelected()
  await flush()
  assert.equal(createModels.mock.callCount(), 0)
  assert.equal(vm.sessionError, i18n.global.t('modelSettings.service.fetch.keyNeededToSave'))

  vm.keyInput = { value: secret }
  vm.saveSelected()
  await flush()
  assert.deepEqual(plain(createModels.mock.calls[0].arguments[1]), {
    models: [{ name: 'bge-m3', type: 'Embedding', dimension: 1024 }],
    api_key: secret,
  })
  assert.equal(vm.keyInput.value, '')
  const exposed = JSON.stringify({
    sessionError: vm.sessionError,
    candidates: vm.candidates,
    manual: vm.manual,
    keyValue: vm.keyInput.value,
  })
  assert.equal(exposed.includes(secret), false)
})
