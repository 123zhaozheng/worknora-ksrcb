import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { reactive } from 'vue'
import type { Connection, ModelCheck } from '@/api/bankModelService'
import { flush, makeConnection, makeModel, testFixture } from './modelServiceTestUtils.ts'

const file = new URL('./ProviderModelList.vue', import.meta.url)

async function list(context: TestContext, connection: Connection) {
  const { i18n, mount } = testFixture(context)
  const checkModel = context.mock.fn(async (_id: string, _signal?: AbortSignal) => ({
    ok: true, at: '2026-12-15T10:00:00Z', latency_ms: 12,
  }))
  const deleteModel = context.mock.fn(async (_id: string) => undefined)
  const routerPush = context.mock.fn(async () => undefined)
  const onRefresh = context.mock.fn()
  const message = {
    success: context.mock.fn(),
    warning: context.mock.fn(),
    error: context.mock.fn(),
  }
  class ModelInUseError extends Error {}
  const service = { checkModel }
  const { vm } = mount(file, {
    'tdesign-vue-next': { MessagePlugin: message },
    'vue-router': {
      useRouter: () => ({
        currentRoute: { value: { name: 'settings' } },
        push: routerPush,
      }),
    },
    '@/api/bankModelService': { bankModelService: service },
    '@/api/model': {
      ModelInUseError,
      deleteModel,
      modelUsageBindingI18nKey: (binding: string) => `modelSettings.service.usage.bindings.${binding}`,
      modelInUseErrorFromRequest: () => null,
      modelUsageKnowledgeBaseSection: () => undefined,
      modelUsageListTruncated: () => false,
      modelUsageResourceCount: (resources: unknown[]) => resources.length,
      modelUsageResourceRoute: () => '/models/usage',
    },
    '@/config/contextualGuides': { focusKbEditorSection: context.mock.fn() },
    '@/stores/ui': {
      useUIStore: () => ({
        showKBEditorModal: false,
        currentKBId: '',
        closeSettings: context.mock.fn(),
        closeKBEditor: context.mock.fn(),
        openKBSettings: context.mock.fn(),
      }),
    },
    '@/utils/contextWindow': {
      formatContextWindow: (value?: number) => value ? `${value} tokens` : '未设置',
    },
  }, {
    connection,
    disabled: false,
    onRefresh,
  }, { webGlobals: true })
  await flush()
  return { vm, i18n, deleteModel, checkModel, onRefresh, message }
}

for (const [reason, editable, deletable] of [
  ['受保护模型', true, false],
  ['缺失删除声明的历史模型', true, undefined],
  ['只读网关', false, true],
] as const) {
  test(reason + '不允许删除', async context => {
    const protectedModel = makeModel('protected', 'Rerank', { deletable })
    const { vm, deleteModel } = await list(context, makeConnection([protectedModel], { editable }))
    vm.requestDelete(protectedModel)
    assert.equal(vm.confirmingId, '')
    await vm.confirmDelete(protectedModel)
    assert.equal(deleteModel.mock.callCount(), 0)
  })
}

test('管理员自建模型只能确认后删除，确认时已设为默认则拦截', async context => {
  const model = makeModel('managed', 'KnowledgeQA')
  const { vm, deleteModel, onRefresh } = await list(context, makeConnection([model]))
  await vm.confirmDelete(model)
  assert.equal(deleteModel.mock.callCount(), 0)
  vm.requestDelete(model)
  model.usage.default_for = ['text']
  await vm.confirmDelete(model)
  assert.equal(deleteModel.mock.callCount(), 0)
  assert.equal(vm.usageDialog, true)
  model.usage.default_for = []
  vm.requestDelete(model)
  await vm.confirmDelete(model)
  assert.equal(deleteModel.mock.calls[0].arguments[0], model.id)
  assert.equal(onRefresh.mock.callCount(), 1)
})

test('被使用的向量模型显示锁定范围并在删除前拦截', async context => {
  const locked = makeModel('bge-locked', 'Embedding', {
    dimension: 1024,
    usage: { libraries: 2, default_for: ['embedding'] },
    locked_fields: ['name', 'base_url', 'dimension'],
  })
  const result = await list(context, makeConnection([locked]))
  const { vm, i18n, deleteModel } = result

  assert.equal(vm.isLockedVector(locked), true)
  assert.equal(
    vm.lockText(locked),
    i18n.global.t('modelSettings.service.list.lockLibraries', { count: 2 }),
  )
  assert.equal(vm.vectorUnavailable(locked), false)
  vm.requestDelete(locked)
  assert.equal(vm.usageDialog, true)
  assert.equal(
    vm.usageGateMessage,
    i18n.global.t('modelSettings.service.list.deleteBlockedVector', { count: 2 }),
  )
  assert.equal(deleteModel.mock.callCount(), 0)
})

test('检测与复测统一使用 MessagePlugin，进行中的重复触发不会重复请求或重复反馈', async context => {
  const model = makeModel('qwen-max', 'KnowledgeQA')
  const { vm, i18n, checkModel, onRefresh, message } = await list(context, makeConnection([model]))

  let finishCheck!: (value: ModelCheck) => void
  checkModel.mock.mockImplementationOnce(() => new Promise<ModelCheck>(resolve => {
    finishCheck = resolve
  }))
  const first = vm.checkOne(model)
  const duplicate = vm.checkOne(model)
  await duplicate
  assert.equal(checkModel.mock.callCount(), 1)
  assert.equal(vm.checkingIds.has(model.id), true)
  finishCheck({ ok: false, at: '2026-12-15T10:00:00Z', latency_ms: 26 })
  await first
  await flush()
  assert.equal(vm.checkingIds.has(model.id), false)
  assert.equal(message.error.mock.callCount(), 1)
  assert.equal(
    message.error.mock.calls[0].arguments[0],
    i18n.global.t('modelSettings.service.list.checkFailedNotice', { name: 'qwen-max' }),
  )
  assert.equal(message.success.mock.callCount(), 0)
  assert.equal(onRefresh.mock.callCount(), 1)

  checkModel.mock.mockImplementationOnce(async () => {
    throw new Error('network down')
  })
  await vm.checkOne(model)
  assert.equal(checkModel.mock.callCount(), 2)
  assert.equal(message.error.mock.callCount(), 2)
  assert.equal(
    message.error.mock.calls[1].arguments[0],
    i18n.global.t('modelSettings.service.list.checkRequestFailed', { reason: 'network down' }),
  )
  assert.equal(message.success.mock.callCount(), 0)
  assert.equal(onRefresh.mock.callCount(), 1)
  assert.equal(vm.checkingIds.has(model.id), false)

  const passed = { ok: true, at: '2026-12-15T10:01:00Z', latency_ms: 18 }
  vm.onParamsSaved({ id: model.id, check: passed })
  assert.equal(message.success.mock.callCount(), 1)
  assert.equal(
    message.success.mock.calls[0].arguments[0],
    i18n.global.t('modelSettings.service.list.savePassed', { name: 'qwen-max' }),
  )
  vm.onParamsSaved({ id: model.id, checkError: 'timeout' })
  assert.equal(message.error.mock.callCount(), 3)
  assert.equal(
    message.error.mock.calls[2].arguments[0],
    i18n.global.t('modelSettings.service.list.saveCheckError', { name: 'qwen-max', reason: 'timeout' }),
  )
  assert.equal(onRefresh.mock.callCount(), 3)
})

test('切换连接会中止旧检测，迟到结果不反馈，也不清除新连接同 ID 检测', async context => {
  const oldA = makeModel('old-a', 'KnowledgeQA', { id: 'shared-model' })
  const oldB = makeModel('old-b', 'Embedding')
  const connection = reactive(makeConnection([oldA, oldB]))
  const { vm, i18n, checkModel, onRefresh, message } = await list(context, connection)

  let finishOldA!: (value: ModelCheck) => void
  let rejectOldB!: (reason?: unknown) => void
  let finishNew!: (value: ModelCheck) => void
  checkModel.mock.mockImplementationOnce(() => new Promise<ModelCheck>(resolve => {
    finishOldA = resolve
  }))
  const oldARequest = vm.checkOne(oldA)
  checkModel.mock.mockImplementationOnce(() => new Promise<ModelCheck>((_resolve, reject) => {
    rejectOldB = reject
  }))
  const oldBRequest = vm.checkOne(oldB)
  assert.equal(checkModel.mock.callCount(), 2)
  const oldASignal = checkModel.mock.calls[0].arguments[1]
  const oldBSignal = checkModel.mock.calls[1].arguments[1]
  assert.ok(oldASignal)
  assert.ok(oldBSignal)
  assert.equal(oldASignal.aborted, false)
  assert.equal(oldBSignal.aborted, false)

  const newModel = makeModel('new-a', 'Rerank', { id: 'shared-model' })
  connection.models = [newModel]
  connection.id = 'conn-2'
  await flush()
  assert.equal(oldASignal.aborted, true)
  assert.equal(oldBSignal.aborted, true)
  assert.equal(vm.checkingIds.size, 0)

  checkModel.mock.mockImplementationOnce(() => new Promise<ModelCheck>(resolve => {
    finishNew = resolve
  }))
  const newRequest = vm.checkOne(newModel)
  assert.equal(checkModel.mock.callCount(), 3)
  assert.equal(checkModel.mock.calls[2].arguments[0], newModel.id)
  assert.equal(vm.checkingIds.has(newModel.id), true)

  finishOldA({ ok: true, at: '2026-12-15T10:00:00Z', latency_ms: 11 })
  rejectOldB(new Error('aborted'))
  await Promise.all([oldARequest, oldBRequest])
  await flush()
  assert.equal(message.success.mock.callCount(), 0)
  assert.equal(message.error.mock.callCount(), 0)
  assert.equal(onRefresh.mock.callCount(), 0)
  assert.equal(vm.checkingIds.has(newModel.id), true)

  finishNew({ ok: false, at: '2026-12-15T10:01:00Z', latency_ms: 27 })
  await newRequest
  await flush()
  assert.equal(message.success.mock.callCount(), 0)
  assert.equal(message.error.mock.callCount(), 1)
  assert.equal(
    message.error.mock.calls[0].arguments[0],
    i18n.global.t('modelSettings.service.list.checkFailedNotice', { name: 'new-a' }),
  )
  assert.equal(onRefresh.mock.callCount(), 1)
  assert.equal(vm.checkingIds.has(newModel.id), false)
})
