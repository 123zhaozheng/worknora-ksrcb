import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

const providerModelListFile = new URL('./modelService/ProviderModelList.vue', import.meta.url)
const providerModelListSource = readFileSync(providerModelListFile, 'utf8')
const modelUsageSource = readFileSync(new URL('../../api/model/modelUsage.ts', import.meta.url), 'utf8')
const knowledgeBaseEditorSource = readFileSync(
  new URL('../knowledge/KnowledgeBaseEditorModal.vue', import.meta.url),
  'utf8',
)

const plain = (value: unknown) => JSON.parse(JSON.stringify(value))
function translate(key: string, params?: unknown) {
  if (!params || typeof params !== 'object') return key
  const values = Array.isArray(params) ? params : Object.values(params as Record<string, unknown>)
  return values.length ? `${key} ${values.map(value => String(value)).join(' ')}` : key
}

async function modelListFixture(context: TestContext) {
  const host = fixture(context)
  const modelUsage = host.evaluate(modelUsageSource, {})
  const calls: string[] = []
  const target = {
    id: 'model-1',
    name: 'model-one',
    display_name: 'Model One',
    type: 'KnowledgeQA',
    status: 'active',
    deletable: true,
    usage: { libraries: 0, default_for: [] },
    locked_fields: [],
  }
  const connection = {
    id: 'conn-1',
    scope: 'bank',
    provider: 'generic',
    display_name: 'Gateway',
    base_url: 'https://gateway.example/v1',
    models_url: 'https://gateway.example/v1/models',
    enabled: true,
    key_configured: false,
    editable: true,
    deletable: true,
    models: [target],
  }
  const route = vue.reactive({ name: 'home' })
  const uiStore = {
    showSettingsModal: true,
    showKBEditorModal: false,
    currentKBId: null as string | null,
    closeSettings: context.mock.fn(() => {
      calls.push('closeSettings')
      uiStore.showSettingsModal = false
    }),
    closeKBEditor: context.mock.fn(() => {
      calls.push('closeKBEditor')
      uiStore.showKBEditorModal = false
      uiStore.currentKBId = null
    }),
    openKBSettings: context.mock.fn((id: string, section?: string) => {
      calls.push(`openKBSettings:${id}:${section ?? ''}`)
      uiStore.showKBEditorModal = true
      uiStore.currentKBId = id
    }),
  }
  const router = {
    currentRoute: { value: route },
    push: context.mock.fn(async (to: unknown) => {
      calls.push('router.push')
      return to
    }),
  }
  const focusKbEditorSection = context.mock.fn((section: string) => {
    calls.push(`focusKbEditorSection:${section}`)
  })
  const deleteModel = context.mock.fn(async (_id: string) => {})
  const showError = context.mock.fn((_message: string) => {})
  const mounted = host.component(providerModelListFile, {
    'vue-router': { useRouter: () => router },
    '@/api/model': { ...modelUsage, deleteModel },
    '@/api/bankModelService': {
      bankModelService: {
        checkModel: context.mock.fn(async () => ({
          ok: true,
          at: '2026-12-15T08:00:00Z',
          latency_ms: 5,
        })),
      },
    },
    '@/config/contextualGuides': { focusKbEditorSection },
    '@/stores/ui': { useUIStore: () => uiStore },
    '@/utils/contextWindow': { formatContextWindow: (value: unknown) => String(value ?? '') },
    'vue-i18n': {
      useI18n: () => ({
        t: translate,
        te: () => false,
        locale: vue.reactive({ value: 'zh-CN' }),
      }),
    },
    'tdesign-vue-next': {
      MessagePlugin: { success() {}, error: showError, warning() {}, info() {} },
    },
    '@/i18n': { default: { global: { t: translate, te: () => false } } },
  }, { connection, onRefresh: context.mock.fn() })
  await flush()
  return {
    vm: mounted.vm.$.setupState,
    modelUsage,
    target,
    route,
    uiStore,
    router,
    focusKbEditorSection,
    deleteModel,
    showError,
    calls,
  }
}

test('model deletion opens structured usage groups from a conflict', async (context) => {
  const f = await modelListFixture(context)
  const details = {
    knowledge_bases: [
      { id: 'kb-alpha', name: 'KB Alpha', bindings: ['embedding_model'] },
      { id: 'kb-beta', name: 'KB Beta', bindings: ['vlm_model'] },
    ],
    knowledge_base_total: 3,
    agents: [{ id: 'agent-gamma', name: 'Agent Gamma', bindings: ['chat_model'] }],
    agent_total: 1,
    long_term_memory: { bindings: ['summary_model'] },
  }
  f.deleteModel.mock.mockImplementationOnce(async () => {
    throw new f.modelUsage.ModelInUseError(details)
  })

  f.vm.requestDelete(f.target)
  assert.equal(f.vm.confirmingId, f.target.id)
  await f.vm.confirmDelete(f.target)
  await flush()

  assert.equal(f.deleteModel.mock.callCount(), 1)
  assert.equal(f.deleteModel.mock.calls[0].arguments[0], f.target.id)
  assert.equal(f.vm.usageDialog, true)
  assert.equal(f.vm.usageGateMessage, '')
  assert.deepEqual(plain(f.vm.usageConflict), details)
  assert.equal(f.showError.mock.callCount(), 0)
  for (const group of [
    'usageConflict.knowledge_bases',
    'usageConflict.agents',
    'usageConflict.long_term_memory.bindings',
  ]) {
    assert.ok(providerModelListSource.includes(group), `template must render ${group}`)
  }
})

test('generic model deletion failures show one error message without opening the usage dialog', async (context) => {
  const f = await modelListFixture(context)
  for (const message of ['backend rejected removal', '']) {
    f.deleteModel.mock.mockImplementationOnce(async () => {
      throw new Error(message)
    })
    f.vm.requestDelete(f.target)
    await f.vm.confirmDelete(f.target)
    await flush()
    assert.equal(f.showError.mock.callCount(), 1)
    const detail = message || translate('modelSettings.service.common.retryLater')
    assert.equal(f.showError.mock.calls[0].arguments[0], translate('modelSettings.service.list.deleteFailed', { reason: detail }))
    f.showError.mock.resetCalls()
    assert.equal(f.vm.usageDialog, false)
    assert.equal(f.vm.usageConflict, null)
  }
})

test('an already open referenced knowledge base focuses its configuration section', async (context) => {
  const f = await modelListFixture(context)
  f.uiStore.showKBEditorModal = true
  f.uiStore.currentKBId = 'kb-alpha'
  f.route.name = 'home'
  f.vm.usageDialog = true

  await f.vm.openUsageResource('knowledge_base', 'kb-alpha', ['vlm_model'])

  assert.equal(f.vm.usageDialog, false)
  assert.equal(f.uiStore.closeSettings.mock.callCount(), 1)
  assert.equal(f.uiStore.closeKBEditor.mock.callCount(), 0)
  assert.equal(f.router.push.mock.callCount(), 0)
  assert.equal(f.uiStore.openKBSettings.mock.callCount(), 0)
  assert.deepEqual(f.focusKbEditorSection.mock.calls.map(call => call.arguments[0]), ['multimodal'])
  assert.deepEqual(f.calls, ['closeSettings', 'focusKbEditorSection:multimodal'])
})

test('a referenced knowledge base closes overlays, navigates, and opens its configuration section', async (context) => {
  const f = await modelListFixture(context)
  f.vm.usageDialog = true

  await f.vm.openUsageResource('knowledge_base', 'kb-beta', ['asr_model'])

  assert.equal(f.vm.usageDialog, false)
  assert.equal(f.uiStore.closeSettings.mock.callCount(), 1)
  assert.equal(f.uiStore.closeKBEditor.mock.callCount(), 1)
  assert.equal(f.router.push.mock.callCount(), 1)
  assert.deepEqual(plain(f.router.push.mock.calls[0].arguments[0]), {
    path: '/platform/knowledge-bases/kb-beta',
  })
  assert.equal(f.uiStore.openKBSettings.mock.callCount(), 1)
  assert.deepEqual(plain(f.uiStore.openKBSettings.mock.calls[0].arguments), ['kb-beta', 'asr'])
  assert.equal(f.focusKbEditorSection.mock.callCount(), 0)
  assert.deepEqual(f.calls, ['closeSettings', 'closeKBEditor', 'router.push', 'openKBSettings:kb-beta:asr'])
})

test('a non-host route does not focus a stale open editor for a referenced knowledge base', async (context) => {
  const f = await modelListFixture(context)
  f.uiStore.showKBEditorModal = true
  f.uiStore.currentKBId = 'kb-beta'
  f.route.name = 'settings'

  await f.vm.openUsageResource('knowledge_base', 'kb-beta', ['embedding_model'])

  assert.equal(f.focusKbEditorSection.mock.callCount(), 0)
  assert.equal(f.uiStore.closeSettings.mock.callCount(), 1)
  assert.equal(f.uiStore.closeKBEditor.mock.callCount(), 1)
  assert.equal(f.router.push.mock.callCount(), 1)
  assert.deepEqual(plain(f.uiStore.openKBSettings.mock.calls[0].arguments), ['kb-beta', 'models'])
  assert.deepEqual(f.calls, ['closeSettings', 'closeKBEditor', 'router.push', 'openKBSettings:kb-beta:models'])
})

test('a referenced agent closes settings and opens the matching agent configuration', async (context) => {
  const f = await modelListFixture(context)
  f.uiStore.showKBEditorModal = true
  f.uiStore.currentKBId = 'kb-alpha'

  await f.vm.openUsageResource('agent', 'agent-gamma', ['vlm_model'])

  assert.equal(f.uiStore.closeSettings.mock.callCount(), 1)
  assert.equal(f.uiStore.closeKBEditor.mock.callCount(), 0)
  assert.equal(f.uiStore.openKBSettings.mock.callCount(), 0)
  assert.equal(f.focusKbEditorSection.mock.callCount(), 0)
  assert.deepEqual(plain(f.router.push.mock.calls[0].arguments[0]), {
    path: '/platform/agents',
    query: { edit: 'agent-gamma', section: 'multimodal' },
  })
  assert.deepEqual(f.calls, ['closeSettings', 'router.push'])
})

test('knowledge base editor ignores stale loads across detail navigation', () => {
  assert.match(knowledgeBaseEditorSource, /(?:v-if|:loading)="loading"[\s\S]*:disabled="loading"/)
  assert.match(knowledgeBaseEditorSource, /isCurrentKBLoad\(generation, kbId\)/)
  assert.match(knowledgeBaseEditorSource, /generation !== kbEditorLoadGeneration \|\| !props\.visible/)
  assert.match(knowledgeBaseEditorSource, /setTimeout\(\(\) => \{\s*if \(props\.visible\) return\s*resetState\(\)/)
})
