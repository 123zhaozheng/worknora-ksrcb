import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { reactive } from 'vue'

import type { Connection } from '@/api/bankModelService'
import type { ModelConfig } from '@/api/model'

import { fixture, flush } from '../test-utils/vueFixture.ts'
import { filterModelsByType } from './modelSelectorFilter.ts'

const selectorSource = readFileSync(new URL('./ModelSelector.vue', import.meta.url), 'utf8')
const kbEditorSource = readFileSync(new URL('../views/knowledge/KnowledgeBaseEditorModal.vue', import.meta.url), 'utf8')
const providerModelListFile = new URL('../views/settings/modelService/ProviderModelList.vue', import.meta.url)
const modelUsageSource = readFileSync(new URL('../api/model/modelUsage.ts', import.meta.url), 'utf8')

function model(overrides: Partial<ModelConfig> & Pick<ModelConfig, 'id' | 'type'>): ModelConfig {
  return {
    name: overrides.name ?? overrides.id!,
    source: 'remote',
    parameters: {},
    ...overrides,
  }
}

const fixtures: ModelConfig[] = [
  model({ id: 'vllm-1', name: 'MiniMax-M3', display_name: 'MiniMax M3', type: 'VLLM' }),
  model({ id: 'chat-vision', name: 'MiniMax-M3', display_name: 'MiniMax M3', type: 'KnowledgeQA', parameters: { supports_vision: true } }),
  model({ id: 'chat-text', type: 'KnowledgeQA' }),
  model({ id: 'embed-vision', type: 'Embedding', parameters: { supports_vision: true } }),
  model({ id: 'embed-1', type: 'Embedding' }),
]

test('模型管理跳转仅限系统管理员；普通选择和清空仍按原有值回传', context => {
  const auth = reactive({ isSystemAdmin: false })
  const onAddModel = context.mock.fn()
  const update = context.mock.fn()
  const { vm } = fixture(context).component(new URL('./ModelSelector.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth },
    '@/stores/chatResources': { useChatResourcesStore: () => ({ allModels: [] }) },
    '@/utils/contextWindow': { modelHasContextWindow: () => false },
    '@/utils/modelDefaults': { isDefaultModelForType: () => false },
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    'tdesign-vue-next': { MessagePlugin: {} },
  }, { allModels: fixtures, modelType: 'Embedding', onAddModel, 'onUpdate:selectedModelId': update })
  const state = vm.$.setupState
  assert.match(selectorSource, /v-if="canAddModel"\s+value="__add_model__"/)
  auth.isSystemAdmin = true
  assert.equal(state.canAddModel, false)
  vm.$.props.allowAdd = true
  assert.equal(state.canAddModel, true)
  state.handleModelChange('__add_model__')
  assert.equal(onAddModel.mock.callCount(), 1)
  vm.$.props.disabled = true
  assert.equal(state.canAddModel, false)
  state.handleModelChange('__add_model__')
  vm.$.props.disabled = false
  auth.isSystemAdmin = false
  assert.equal(state.canAddModel, false)
  state.handleModelChange('__add_model__')
  assert.equal(onAddModel.mock.callCount(), 1)
  assert.equal(update.mock.callCount(), 0)
  state.handleModelChange('embed-1')
  state.handleModelChange(undefined)
  assert.deepEqual(update.mock.calls.map(call => call.arguments[0]), ['embed-1', ''])
})

test('VLLM selector includes native VLLM and vision-capable chat models', () => {
  const ids = filterModelsByType(fixtures, 'VLLM').map((m) => m.id)
  assert.deepEqual(ids, ['vllm-1', 'chat-vision'])
})

test('VLLM selector keeps the standard model-name presentation without type suffixes', () => {
  assert.match(selectorSource, /:label="modelDisplayName\(model\)"/)
  assert.doesNotMatch(selectorSource, /modelOptionTypeLabel|modelOptionLabel|vlmOptionType/)
})

async function deleteModelsFromProviderList(context: TestContext, connection: Connection) {
  const host = fixture(context)
  const modelUsage = host.evaluate(modelUsageSource, {})
  const deletedIds: string[] = []
  const deleteModel = context.mock.fn(async (id: string) => {
    deletedIds.push(id)
  })
  const mounted = host.component(providerModelListFile, {
    'vue-router': {
      useRouter: () => ({ currentRoute: reactive({ name: 'home' }), push: async () => {} }),
    },
    '@/api/model': { ...modelUsage, deleteModel },
    '@/api/bankModelService': { bankModelService: {} },
    '@/config/contextualGuides': { focusKbEditorSection() {} },
    '@/stores/ui': {
      useUIStore: () => ({
        showKBEditorModal: false,
        currentKBId: null,
        closeSettings() {},
        closeKBEditor() {},
        openKBSettings() {},
      }),
    },
    '@/utils/contextWindow': { formatContextWindow: (value: unknown) => String(value ?? '') },
    'vue-i18n': {
      useI18n: () => ({
        t: (key: string) => key,
        te: () => false,
        locale: reactive({ value: 'zh-CN' }),
      }),
    },
    'tdesign-vue-next': {
      MessagePlugin: { success() {}, error() {}, warning() {}, info() {} },
    },
    '@/i18n': { default: { global: { t: (key: string) => key, te: () => false } } },
  }, { connection, onRefresh() {} })
  const vm = mounted.vm.$.setupState
  await flush()
  for (const target of connection.models) {
    vm.requestDelete(target)
    await vm.confirmDelete(target)
  }
  return deletedIds
}

test('VLM selection, knowledge-base saves, and deletion preserve the selected model ID', async (context) => {
  assert.match(selectorSource, /:key="model\.id"[\s\S]*:value="model\.id"/)
  assert.match(selectorSource, /emit\('update:selectedModelId', value \|\| ''\)/)
  assert.match(kbEditorSource, /handleMultimodalVLLMChange[\s\S]*vllmModelId = modelId/)
  assert.match(kbEditorSource, /vlm_config = \{[\s\S]*model_id:[\s\S]*vllmModelId/)

  const connection: Connection = {
    id: 'conn-vlm',
    scope: 'bank',
    provider: 'generic',
    display_name: 'Gateway',
    base_url: 'https://example.com/v1',
    models_url: 'https://example.com/v1/models',
    enabled: true,
    key_configured: false,
    editable: true,
    deletable: true,
    models: [
      {
        id: 'vllm-1',
        name: 'MiniMax-M3',
        display_name: 'MiniMax M3',
        type: 'VLLM',
        status: 'active',
        usage: { libraries: 0, default_for: [] },
        locked_fields: [],
        deletable: true,
      },
      {
        id: 'chat-vision',
        name: 'MiniMax-M3',
        display_name: 'MiniMax M3',
        type: 'KnowledgeQA',
        status: 'active',
        usage: { libraries: 0, default_for: [] },
        locked_fields: [],
        deletable: true,
      },
    ],
  }
  const deletedIds = await deleteModelsFromProviderList(context, connection)
  assert.deepEqual(deletedIds, ['vllm-1', 'chat-vision'])
})

test('VLLM selector excludes non-vision chat and other types even with supports_vision', () => {
  const ids = filterModelsByType(fixtures, 'VLLM')
  assert.ok(!ids.some((m) => m.id === 'chat-text'))
  assert.ok(!ids.some((m) => m.id === 'embed-vision'))
})

test('non-VLLM selectors still filter strictly by type', () => {
  const ids = filterModelsByType(fixtures, 'KnowledgeQA').map((m) => m.id)
  assert.deepEqual(ids, ['chat-vision', 'chat-text'])
})
