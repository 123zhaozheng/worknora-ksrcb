import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { reactive } from 'vue'
import type { Connection, ConnectionModel } from '@/api/bankModelService'
import type { ReleaseItem } from '../bankModelRelease'
import { flush, makeConnection, makeModel, plain, testFixture } from './modelServiceTestUtils.ts'

const file = new URL('./ProviderModelList.vue', import.meta.url)

async function list(context: TestContext, connection: Connection) {
  const { i18n, mount } = testFixture(context)
  const checkModel = context.mock.fn(async (_id: string, _signal?: AbortSignal) => ({
    ok: true, at: '2026-12-15T10:00:00Z', latency_ms: 12,
  }))
  const deleteModel = context.mock.fn(async (_id: string) => undefined)
  const routerPush = context.mock.fn(async () => undefined)
  class ModelInUseError extends Error {}
  const service = { checkModel }
  const { vm } = mount(file, {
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
    onRefresh: context.mock.fn(),
  }, { webGlobals: true })
  await flush()
  return { vm, i18n, deleteModel, checkModel }
}

for (const keyConfigured of [false, true]) {
  test(`${keyConfigured ? '已配置密钥' : '无已存密钥'}时发布清单去重、无凭据且排除失效与已删除模型`, async context => {
    const secret = 'server-only-secret-42'
    const credential = keyConfigured ? { api_key: secret } : {}
    const models = [
      makeModel('gpt-4o', 'KnowledgeQA', credential),
      makeModel('bge-m3', 'Embedding', {
        dimension: 1024,
        usage: { libraries: 2, default_for: ['embedding'] },
        locked_fields: ['name', 'base_url', 'dimension'],
        ...credential,
      }),
      makeModel('rerank-v1', 'Rerank', credential),
      makeModel('unchecked-chat', 'KnowledgeQA', { check: undefined }),
      makeModel('bad-dimension', 'Embedding', { dimension: 64 }),
      makeModel('vision-v1', 'VLLM'),
      makeModel('failed-download', 'KnowledgeQA', { status: 'download_failed' }),
      makeModel('deleted-chat', 'KnowledgeQA', { status: 'deleted' }),
    ]
    const connection = reactive(makeConnection(models, {
      key_configured: keyConfigured,
      base_url: 'https://gateway.example/v1///',
      ...credential,
    }))
    const result = await list(context, connection)
    const { vm } = result

    assert.deepEqual(
      Array.from(vm.releaseableModels, (item: ConnectionModel) => item.name),
      ['gpt-4o', 'bge-m3', 'rerank-v1'],
    )
    for (const model of models.slice(3)) assert.equal(vm.releaseCandidate(model), null)

    vm.addAllToRelease()
    assert.equal(vm.releaseItems.length, 3)
    assert.equal(vm.releaseOpen, true)
    const stableIds = plain<ReleaseItem[]>(vm.releaseItems).map(item => item.id)
    vm.addToRelease(models[1])
    vm.addAllToRelease()
    assert.equal(vm.releaseItems.length, 3)
    assert.deepEqual(plain<ReleaseItem[]>(vm.releaseItems).map(item => item.id), stableIds)

    const fragment = vm.releaseFragment
    assert.equal((fragment.match(/is_default: false/g) || []).length, 3)
    assert.match(fragment, /name: "gpt-4o"/)
    assert.match(fragment, /name: "bge-m3"/)
    assert.match(fragment, /base_url: "https:\/\/gateway\.example\/v1"/)
    assert.equal((fragment.match(/dimension:/g) || []).length, 1)
    assert.match(fragment, /dimension: 1024/)
    assert.doesNotMatch(fragment, /api_key|credential|secret|authorization|header|is_default: true/i)
    assert.equal(fragment.includes(secret), false)
    assert.doesNotMatch(fragment, /\/\/\/"/)

    vm.addToRelease(models[6])
    vm.addToRelease(models[7])
    assert.equal(vm.releaseItems.length, 3)
    assert.ok(vm.rowNotices[models[6].id])
    assert.ok(vm.rowNotices[models[7].id])

    const rerank = connection.models.find(item => item.name === 'rerank-v1')
    assert.ok(rerank)
    rerank.status = 'deleted'
    await flush()
    assert.equal(vm.releaseFragment.includes('rerank-v1'), false)
    assert.match(vm.releaseFragment, /gpt-4o/)
    connection.base_url = 'https://gateway.example/v1?token=1'
    await flush()
    assert.equal(vm.releaseFragment, '')
  })
}

for (const [label, baseUrl] of [
  ['带凭据的 userinfo', 'https://user:pass@gateway.example/v1'],
  ['仅用户名 userinfo', 'https://user@gateway.example/v1'],
  ['query', 'https://gateway.example/v1?api_key=leak'],
  ['fragment', 'https://gateway.example/v1#fragment'],
]) {
  test(`发布清单排除含 ${label} 的链接`, async context => {
    const model = makeModel('gpt-4o', 'KnowledgeQA')
    const { vm } = await list(context, makeConnection([model], { base_url: baseUrl }))
    assert.equal(vm.releaseCandidate(model), null)
    assert.equal(vm.releaseableModels.length, 0)
    vm.addToRelease(model)
    assert.equal(vm.releaseItems.length, 0)
  })
}

test('被使用的向量模型显示锁定范围并在删除前拦截，检测通过后仍可加入发布清单', async context => {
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

  vm.addToRelease(locked)
  assert.equal(vm.releaseItems.length, 1)
  assert.equal(vm.releaseItems[0].dimension, 1024)
})

test('视觉模型列表使用真实检测结果并反馈真实复测', async context => {
  const vision = makeModel('vision-v1', 'VLLM', { check: undefined })
  const { vm, i18n, checkModel } = await list(context, makeConnection([vision]))
  assert.equal(vm.checkInfo(vision).text, i18n.global.t('modelSettings.service.common.checks.unchecked'))

  const check = { ok: false, at: '2026-12-15T10:00:00Z', latency_ms: 26 }
  checkModel.mock.mockImplementation(async () => check)
  await vm.checkOne(vision)
  assert.equal(checkModel.mock.calls[0].arguments[0], vision.id)
  assert.equal(
    vm.notice,
    i18n.global.t('modelSettings.service.list.checkFailedNotice', { name: 'vision-v1' }),
  )

  vm.onParamsSaved({ id: vision.id, check })
  assert.equal(
    vm.notice,
    i18n.global.t('modelSettings.service.list.saveCheckFailed', { name: 'vision-v1' }),
  )
})
