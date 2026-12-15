import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import type {
  ModelConfig,
  ModelCredentialField,
  ModelCredentialsResponse,
} from '@/api/model'
import type {
  CandidateCheckInput,
  CandidateCheckResult,
  Connection,
  ModelCheck,
  ModelPatchInput,
  ModelPatchResult,
} from '@/api/bankModelService'
import { flush, makeConnection, makeModel, plain, testFixture, type TestModel } from './modelServiceTestUtils.ts'

const file = new URL('./ModelParamsDrawer.vue', import.meta.url)

type CredentialBody = Partial<Record<ModelCredentialField, string>>
type SavedPayload = { id: string; check?: ModelCheck; checkError?: string }

function detailFor(model: TestModel): ModelConfig {
  return {
    id: model.id,
    name: model.name,
    display_name: model.display_name,
    type: model.type,
    source: 'remote',
    parameters: {
      provider: 'generic',
      base_url: 'https://gateway.example/v1',
      context_window: model.context_window ?? 0,
      max_output_tokens: model.max_output_tokens ?? 0,
      max_concurrency: 0,
      supports_vision: false,
      spec: { api: 'responses' },
      custom_headers: { 'X-Team': 'bank' },
      extra_config: { tenant: 'default' },
      embedding_parameters: model.type === 'Embedding'
        ? { dimension: model.dimension ?? 1024 }
        : undefined,
    },
    credentials: {
      api_key: { configured: true },
      app_secret: { configured: false },
    },
  }
}

async function drawer(context: TestContext, options: {
  connection?: Connection
  model?: TestModel
  putModelCredentials?: (id: string, body: CredentialBody) => Promise<ModelCredentialsResponse>
  patchModel?: (id: string, patch: ModelPatchInput, signal?: AbortSignal) => Promise<ModelPatchResult>
  checkModel?: (id: string, signal?: AbortSignal) => Promise<ModelCheck>
  checkCandidate?: (id: string, input: CandidateCheckInput, signal?: AbortSignal) => Promise<CandidateCheckResult>
} = {}) {
  const { i18n, mount } = testFixture(context)
  const connection = options.connection ?? makeConnection()
  const model = options.model ?? makeModel('chat-v1', 'KnowledgeQA')
  const getModel = context.mock.fn(async (): Promise<ModelConfig> => detailFor(model))
  const putCredentialsImpl: NonNullable<typeof options.putModelCredentials> = options.putModelCredentials ??
    (async () => ({ fields: { api_key: { configured: true }, app_secret: { configured: false } } }))
  const patchModelImpl: NonNullable<typeof options.patchModel> = options.patchModel ?? (async () => ({ model }))
  const checkModelImpl: NonNullable<typeof options.checkModel> = options.checkModel ?? (async () => ({
    ok: true, at: '2026-12-15T10:00:00Z', latency_ms: 12,
  }))
  const checkCandidateImpl: NonNullable<typeof options.checkCandidate> = options.checkCandidate ?? (async () => ({
    ok: true, dimension: 1024,
  }))
  const putModelCredentials = context.mock.fn(putCredentialsImpl)
  const patchModel = context.mock.fn(patchModelImpl)
  const checkModel = context.mock.fn(checkModelImpl)
  const checkCandidate = context.mock.fn(checkCandidateImpl)
  const service = { patchModel, checkModel, checkCandidate }
  const onSaved = context.mock.fn((_result: SavedPayload) => {})
  const { vm } = mount(file, {
    '@/api/model': { getModel, putModelCredentials },
    '@/api/bankModelService': { bankModelService: service },
  }, {
    connection,
    model,
    onClose: context.mock.fn(),
    onSaved,
  })
  await flush()
  return {
    vm,
    i18n,
    model,
    putModelCredentials,
    patchModel,
    checkModel,
    checkCandidate,
    onSaved,
  }
}

test('采样小数以最短十进制回显，按实际修改字段 PATCH 并自动复测', async context => {
  const model = makeModel('chat-v1', 'KnowledgeQA', {
    temperature: Math.fround(0.2),
    top_p: Math.fround(0.9),
  })
  const result = await drawer(context, { model })
  const { vm, patchModel, checkModel, onSaved } = result

  assert.equal(vm.form.temperature, '0.2')
  assert.equal(vm.form.top_p, '0.9')
  assert.deepEqual(plain(vm.buildPatch()), { patch: {} })
  assert.equal(vm.canSave, false)

  vm.form.top_p = '0.95'
  assert.deepEqual(plain(vm.buildPatch()), { patch: { top_p: 0.95 } })
  vm.form.top_p = '0.9'
  vm.form.temperature = ''
  assert.deepEqual(plain(vm.buildPatch()), { patch: { temperature: null } })
  vm.form.temperature = '0.65'
  vm.form.context_window = '32768'
  assert.deepEqual(plain(vm.buildPatch()), {
    patch: { context_window: 32768, temperature: 0.65 },
  })

  await vm.save()
  assert.equal(patchModel.mock.calls[0].arguments[0], model.id)
  assert.deepEqual(plain(patchModel.mock.calls[0].arguments[1]), {
    context_window: 32768,
    temperature: 0.65,
  })
  assert.equal(checkModel.mock.callCount(), 1)
  assert.equal(checkModel.mock.calls[0].arguments[0], model.id)
  assert.equal(onSaved.mock.calls[0].arguments[0].id, model.id)
  assert.deepEqual(plain(onSaved.mock.calls[0].arguments[0].check), {
    ok: true,
    at: '2026-12-15T10:00:00Z',
    latency_ms: 12,
  })
  assert.equal(onSaved.mock.calls[0].arguments[0].checkError, '')
})

test('被使用的向量模型锁定身份、维度与高级字段，修改被拒且不触发实测或保存', async context => {
  const model = makeModel('bge-m3', 'Embedding', {
    dimension: 1024,
    usage: { libraries: 2, default_for: ['embedding'] },
    locked_fields: ['name', 'dimension', 'spec'],
  })
  const result = await drawer(context, { model })
  const { vm, i18n, patchModel, checkCandidate } = result
  const key = (name: string) => `modelSettings.service.params.${name}`

  assert.equal(vm.isLockedVector, true)
  assert.equal(vm.nameLocked, true)
  assert.equal(vm.dimensionLocked, true)
  assert.equal(vm.specLocked, true)
  assert.equal(vm.extraLocked, true)
  assert.equal(vm.lockMessage, i18n.global.t(key('lockLibraries'), { count: 2 }))

  const originalName = vm.form.name
  vm.form.name = 'renamed-bge-m3'
  assert.equal(vm.patchState.error, i18n.global.t(key('remoteIdLocked')))
  await vm.save()
  assert.equal(patchModel.mock.callCount(), 0)
  vm.form.name = originalName

  vm.form.dimension = 2048
  assert.equal(vm.patchState.error, i18n.global.t(key('dimensionLocked')))
  await vm.save()
  assert.equal(patchModel.mock.callCount(), 0)
  vm.form.dimension = 1024

  vm.form.spec = '{"api":"chat"}'
  assert.equal(vm.patchState.error, i18n.global.t(key('specLocked')))
  await vm.save()
  assert.equal(patchModel.mock.callCount(), 0)
  vm.form.spec = JSON.stringify({ api: 'responses' }, null, 2)

  vm.form.extra_config[0].value = 'changed'
  assert.equal(vm.patchState.error, i18n.global.t(key('extraLocked')))
  assert.equal(vm.canSave, false)
  await vm.measureDimension()
  assert.equal(checkCandidate.mock.callCount(), 0)
})

test('单独密钥只提交新值并复测，脏表单阻止更新且失败信息不回显密钥', async context => {
  const secret = 'sk-model-private-value-9'
  const result = await drawer(context)
  const { vm, i18n, putModelCredentials, checkModel, onSaved } = result

  vm.form.context_window = '16384'
  await flush()
  vm.apiKeyInput = { value: secret }
  await vm.saveCredentials()
  assert.equal(putModelCredentials.mock.callCount(), 0)
  assert.equal(
    vm.formError,
    i18n.global.t('modelSettings.service.params.credentialDirty'),
  )

  vm.form.context_window = '8192'
  await flush()
  putModelCredentials.mock.mockImplementationOnce(async (): Promise<ModelCredentialsResponse> => {
    throw new Error(`凭据被拒绝：${secret}`)
  })
  await vm.saveCredentials()
  assert.equal(putModelCredentials.mock.callCount(), 1)
  assert.equal(vm.apiKeyInput.value, '')
  assert.equal(vm.formError.includes(secret), false)
  assert.match(vm.formError, /\*\*\*/)
  assert.equal(checkModel.mock.callCount(), 0)

  vm.apiKeyInput = { value: secret }
  await vm.saveCredentials()
  assert.deepEqual(plain(putModelCredentials.mock.calls[1].arguments[1]), { api_key: secret })
  assert.equal(vm.apiKeyInput.value, '')
  assert.equal(checkModel.mock.callCount(), 1)
  assert.equal(onSaved.mock.callCount(), 1)
})

test('视觉模型参数与凭据变更后均执行真实复测', async context => {
  const model = makeModel('vision-v1', 'VLLM')
  const check: ModelCheck = { ok: false, at: '2026-12-15T10:00:00Z', latency_ms: 25 }
  const { vm, patchModel, putModelCredentials, checkModel, onSaved } = await drawer(context, {
    model,
    checkModel: async () => check,
  })

  vm.form.max_output_tokens = '4096'
  await flush()
  await vm.save()
  assert.deepEqual(plain(patchModel.mock.calls[0].arguments[1]), { max_output_tokens: 4096 })
  vm.form.max_output_tokens = '2048'
  await flush()

  vm.apiKeyInput = { value: 'sk-vllm-retest-18' }
  await vm.saveCredentials()

  assert.equal(putModelCredentials.mock.callCount(), 1)
  assert.deepEqual(checkModel.mock.calls.map(call => call.arguments[0]), [model.id, model.id])
  assert.deepEqual(plain(onSaved.mock.calls.map(call => call.arguments[0].check)), [check, check])
})
