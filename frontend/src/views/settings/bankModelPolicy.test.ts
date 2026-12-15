import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import * as search from '../../utils/resourceListSearch.ts'
import * as providerState from '../../stores/modelProvidersState.ts'
import type { ModelConfig } from '../../api/model'
import type { ModelPolicy } from './bankModelPolicy'

const policyUrl = '/api/v1/bank/space/admin/model-policy'
const checkUrl = '/api/v1/bank/space/admin/model-check'
const passed = { ok: true, at: '2026-12-13T08:12:00Z', latency_ms: 17 }
const defaults = { text: 'old', embedding: 'vector', rerank: '' }
const settingsFile = new URL('./ModelSettings.vue', import.meta.url)
const source = readFileSync(new URL('./bankModelPolicy.ts', import.meta.url), 'utf8')
const i18n = { useI18n: () => ({ t: (key: string) => key, locale: vue.ref('zh-CN') }) }

function model(id: string, extra: Partial<ModelConfig> = {}): ModelConfig {
  return {
    id, name: id, type: 'KnowledgeQA', status: 'active', source: 'remote', is_builtin: true,
    parameters: { provider: 'vendor', base_url: 'https://example.org/api' }, ...extra,
  }
}

async function page(context: TestContext, admin = true) {
  const host = fixture(context)
  const auth = vue.reactive({ isSystemAdmin: admin, hasRole: () => true })
  const models = [
    model('old', { display_name: '行内文本' }),
    model('next', { is_default: true, default_for: ['KnowledgeQA'] }),
    model('local', { is_builtin: false, is_default: true }),
    model('off', { status: 'download_failed' }),
    model('vector', {
      type: 'Embedding', parameters: { provider: 'vendor', base_url: 'https://example.org/other', embedding_parameters: { dimension: 1024 } },
    }),
    model('rank', { type: 'Rerank', parameters: { provider: 'other', base_url: 'https://user:password@host.org/path?key=secret' } }),
    model('vision', { type: 'VLLM' }),
  ]
  const policy: ModelPolicy = { revision: 0, origin: 'builtin', defaults: { ...defaults }, checks: { old: passed, vector: passed } }
  const get = context.mock.fn(async (_url: string) => ({ success: true, data: structuredClone(policy) }))
  const post = context.mock.fn(async (_url: string, { id }: { id: string }) => {
    policy.checks[id] = { ...passed }
    return { success: true, data: { ...passed } }
  })
  const put = context.mock.fn(async (_url: string, body: Pick<ModelPolicy, 'revision' | 'defaults'>) => {
    policy.defaults = { ...body.defaults }
    policy.origin = 'bank'
    policy.revision++
    return { success: true, data: structuredClone(policy) }
  })
  const listModels = context.mock.fn(async () => structuredClone(models))
  const service = host.evaluate(`import { URL } from 'url'\n${source}`, {
    vue, url: { URL }, '@/utils/request': { get, post, put },
  })
  const mounted = host.component(settingsFile, {
    './bankModelPolicy': service,
    '@/api/model': { listModels },
    '@/stores/auth': { useAuthStore: () => auth },
    '@/stores/ui': { useUIStore: () => ({}) },
    '@/stores/modelProviders': { useModelProvidersStore: () => ({
      ensureLoaded: async () => {}, labelFor: (id: string) => id, iconFor: () => '',
    }) },
    '@/stores/chatResources': { useChatResourcesStore: () => ({ replaceModels() {} }) },
    '@/config/contextualGuides': {}, '@/utils/docsUrl': {}, '@/utils/resourceListSearch': search, '@/utils/contextWindow': {},
    'vue-i18n': i18n, 'vue-router': { useRouter: () => ({}), useRoute: () => ({ query: {} }) },
    'tdesign-vue-next': { MessagePlugin: { success() {} } }, 'tdesign-icons-vue-next': {},
  })
  await flush()
  return { ...mounted, host, service, auth, get, post, put, policy, listModels, state: mounted.vm.state }
}

test('全行默认只取已保存策略，工作区覆盖、私有、停用和用途不符的项不能替代', async context => {
  const { vm, state, get, put } = await page(context)
  assert.equal(get.mock.calls[0].arguments[0], policyUrl)
  const labels = vm.allLegacyModels.map(vm.scopeLabel)
  assert.deepEqual(labels.slice(0, 5), ['全行默认', '全行可用', '工作区私有', '全行内置', '全行默认'])
  for (const id of ['local', 'off', 'vector', 'missing', '']) {
    state.policy.checks[id] = passed
    state.draft.text = id
    assert.equal(await state.save(), false)
  }
  state.draft.text = 'next'
  assert.equal(state.canSave, false)
  await state.check('next')
  assert.equal(state.canSave, true)
  assert.equal(vm.scopeLabel(vm.allLegacyModels[1]), '全行可用')
  await vm.saveDefaults()
  assert.equal(put.mock.callCount(), 1)
  assert.deepEqual(structuredClone(put.mock.calls[0].arguments), [
    policyUrl, { revision: 0, defaults: { ...defaults, text: 'next' } },
  ])
  assert.equal(state.policy.revision, 1)
  assert.equal(state.policy.origin, 'bank')
  assert.equal(vm.scopeLabel(vm.allLegacyModels[1]), '全行默认')
  assert.equal(state.changes.length, 0)
})

test('同厂商不同地址独立分组，搜索不改变连接标识，展示不泄露路径、账号或参数', async context => {
  const { vm } = await page(context)
  assert.equal(vm.groups.length, 3)
  assert.equal(vm.connections.get('old'), vm.connections.get('next'))
  assert.equal(vm.connections.get('vector'), 'vendor · example.org · 连接 2')
  assert.equal(vm.connections.get('rank'), 'other · host.org')
  vm.activeTypeFilter = 'embedding'
  vm.modelQuery = 'vendor example.org'
  assert.equal(vm.filteredGroups.length, 1)
  assert.equal(vm.filteredGroups[0].label, vm.connections.get('vector'))
  vm.editById('old')
  assert.equal(vm.currentGroup.key, vm.groups[0].key)
  assert.equal(vm.keyEditing, 'old')
  vm.toggleKeyEditor('old')
  assert.equal(vm.keyEditing, '')
  const template = readFileSync(settingsFile, 'utf8')
  assert.match(template, /'model-card--builtin': model\.isBuiltin[\s\S]*?@click="openGroup = group\.key"/)
  assert.doesNotMatch(template, /copyModel|common\.copy|modelCopyName|ModelEditorDialog|ModelDebugDrawer|openAddDialog/)
})

test('检测逐项并行、同项去重，失败或不完整的结果不能沿用上一次成功', async context => {
  const { state, post, put } = await page(context)
  state.draft.text = 'next'
  const first = state.check('next')
  const second = state.check('rank')
  assert.equal(state.checking.size, 2)
  const duplicate = state.check('next')
  assert.equal(state.canSave, false)
  await Promise.all([first, second, duplicate, state.check('vision')])
  assert.deepEqual(structuredClone(post.mock.calls.map(call => call.arguments)), [
    [checkUrl, { id: 'next' }], [checkUrl, { id: 'rank' }],
  ])
  assert.equal(state.canSave, true)
  post.mock.mockImplementationOnce(async () => ({ success: true, data: { ...passed, ok: false } }))
  await state.check('next')
  assert.equal(state.policy.checks.next.ok, false)
  assert.equal(state.canSave, false)
  for (const invalid of [{ ...passed, at: 'invalid' }, { ...passed, latency_ms: -1 }]) {
    await state.check('next')
    post.mock.mockImplementationOnce(async () => ({ success: true, data: invalid }))
    await state.check('next')
    assert.equal(state.failed.has('next'), true)
    assert.equal(await state.save(), false)
  }
  assert.equal(put.mock.callCount(), 0)
})

test('首次切换也核对沿用模板项的检测，后续仅校验变更槽位', async context => {
  const { state, policy } = await page(context)
  delete policy.checks.vector
  await state.load()
  await state.check('next')
  state.draft.text = 'next'
  assert.equal(state.canSave, false)
  await state.check('vector')
  assert.equal(await state.save(), true)
  delete policy.checks.vector
  await state.load()
  state.draft.text = 'old'
  assert.equal(state.canSave, true)
})

test('版本冲突不写回草稿且禁止盲目重试，重载后以服务器版本为准', async context => {
  const { state, put, policy } = await page(context)
  await state.check('rank')
  state.draft.rerank = 'rank'
  put.mock.mockImplementationOnce(async () => { throw { $httpStatus: 409 } })
  const saving = state.save()
  assert.equal(await state.save(), false)
  assert.equal(await saving, false)
  assert.equal(state.policy.defaults.rerank, '')
  assert.match(state.error, /其他管理员/)
  assert.equal(await state.save(), false)
  assert.equal(put.mock.callCount(), 1)
  policy.revision = 2
  policy.origin = 'bank'
  await state.load()
  assert.equal(state.policy.revision, 2)
  assert.equal(state.draft.rerank, '')
})

test('凭据刷新保留同版待选模型，失效与迟到的检测不得授权保存', async context => {
  const { vm, state, policy, post, close } = await page(context)
  await state.check('next')
  state.draft.text = 'next'
  assert.equal(state.canSave, true)
  let finish!: () => void
  post.mock.mockImplementationOnce(() => new Promise(resolve => {
    finish = () => resolve({ success: true, data: passed })
  }))
  const checking = state.check('next')
  delete policy.checks.next
  await vm.loadModels()
  finish()
  await checking
  assert.equal(state.draft.text, 'next')
  assert.equal(state.policy.checks.next, undefined)
  assert.equal(state.canSave, false)
  await state.check('next')
  const saving = state.save()
  close()
  assert.equal(await saving, false)
  assert.equal(state.policy, undefined)
})

test('无管理权限不调用策略接口，读取异常与空模板分开处理', async context => {
  const { vm, auth, state, get, post, listModels } = await page(context, false)
  await state.check('old')
  assert.equal(get.mock.callCount(), 0)
  assert.equal(post.mock.callCount(), 0)
  get.mock.mockImplementationOnce(async () => { throw new Error() })
  auth.isSystemAdmin = true
  await flush()
  assert.match(state.error, /重新加载/)
  assert.equal(state.policy, undefined)
  listModels.mock.mockImplementationOnce(async () => { throw new Error() })
  await vm.loadModels()
  assert.equal(vm.loadError, true)
  await vm.loadModels()
  assert.equal(vm.loadError, false)
  assert.equal(state.error, '')
})

test('三槽展示来源、向量维度、检测时间与限制，空模板明确提示', async context => {
  const { host, service, state, vm } = await page(context)
  const compile = (name: string, deps = {}) => {
    const { descriptor } = parse(readFileSync(new URL(`./${name}.vue`, import.meta.url), 'utf8'))
    const script = compileScript(descriptor, { id: name, inlineTemplate: true })
    return host.evaluate(script.content, {
      vue, './bankModelPolicy': service, '@/components/BankModelIcon.vue': { __esModule: true, default: () => vue.h('svg') }, ...deps,
    })
  }
  const slots = compile('BankModelDefaults', { './ModelCheckStatus.vue': compile('ModelCheckStatus') }).default
  const render = (models: ModelConfig[]) => {
    const connections = new slots.props.connections.type(vm.connections)
    const app = vue.createSSRApp(slots, { state, models, connections })
    app.component('t-icon', () => null)
    app.component('t-button', () => null)
    return renderToString(app)
  }
  await state.check('old')
  const html = await render(vm.allModels)
  assert.match(html, /部署模板.*行内文本.*检测通过.*datetime="2026-12-13T08:12:00Z".*1024 维.*重排.*未配置/s)
  assert.match(html, /仅可选择已启用且检测通过的内置模型/)
  assert.doesNotMatch(html, /value="local"|password|secret/)
  assert.match(await render([]), /未配置全行内置模型/)
})

test('原生编辑需清除全部凭据才能改连接，凭据变更立即刷新策略并保留表单', async context => {
  const { host, vm, state, policy, get } = await page(context)
  await state.check('old')
  const fields = { api_key: { configured: true }, app_secret: { configured: true } }
  const original = vue.reactive({ ...vm.allLegacyModels[0], credentials: structuredClone(fields) })
  const remove = context.mock.fn(async (_id: string, field: keyof typeof fields) => {
    fields[field].configured = false
    delete policy.checks.old
  })
  const update = context.mock.fn(async () => {
    fields.api_key.configured = true
    delete policy.checks.old
    return { fields: structuredClone(fields) }
  })
  const check = context.mock.fn(async (_payload: { modelId?: string }) => ({ available: true }))
  const save = context.mock.fn(async () => {})
  const warning = context.mock.fn()
  const editorFile = new URL('../../components/ModelEditorDialog.vue', import.meta.url)
  const { vm: editor } = host.component(editorFile, {
    'vue-i18n': i18n,
    'tdesign-vue-next': { MessagePlugin: { warning, success() {}, error() {} } },
    '@/stores/modelProviders': { useModelProvidersStore: () => ({
      ensureLoaded: async () => {}, providersFor: () => [], providerById: () => undefined, isLoading: () => false,
    }) },
    '@/api/initialization': { checkOllamaStatus: async () => ({ available: false }), checkRemoteModel: check },
    '@/api/model': { putModelCredentials: update, deleteModelCredentialField: remove },
    '@/stores/modelProvidersState': providerState,
    '@/utils/reasoningEffort': {}, '@/utils/contextWindow': {}, '@/utils/clipboard': {},
    '@/components/modelEditorSourceState': {}, '@/utils/weknoraCloudModels': {}, '@/utils/docsUrl': { docsUrl: () => '' },
  }, {
    visible: true, modelData: original, modelType: 'chat', saveModel: save, onCredentialsChanged: vm.loadModels,
  })
  await flush()
  assert.match(readFileSync(settingsFile, 'utf8'), /putModelCredentials\(model\.id, \{ api_key: key \}\)[\s\S]*?await loadModels\(\)/)
  assert.match(readFileSync(editorFile, 'utf8'), /v-model="formData\.baseUrl" :disabled="connectionLocked"/)
  assert.equal(editor.connectionLocked, true)
  assert.equal(editor.credentialFields.length, 2)
  editor.formData.displayName = '尚未保存的名称'
  editor.formData.provider = 'different'
  await editor.handleConfirm()
  assert.equal(save.mock.callCount(), 0)
  assert.match(warning.mock.calls[0].arguments[0], /先移除/)
  editor.formData.provider = original.provider
  editor.remoteChecked = true
  await editor.credentialApi.save({ api_key: 'replacement' })
  await flush()
  assert.equal(editor.remoteChecked, false)
  assert.equal(state.policy.checks.old, undefined)
  assert.equal(editor.formData.displayName, '尚未保存的名称')
  await editor.credentialApi.remove('api_key')
  assert.equal(editor.connectionLocked, true)
  await editor.credentialApi.remove('app_secret')
  await flush()
  assert.equal(editor.connectionLocked, false)
  assert.equal(get.mock.callCount(), 4)
  editor.formData.baseUrl = 'https://other.example.org'
  assert.equal(editor.connectionChanged, true)
  await assert.rejects(editor.credentialApi.save({ api_key: 'new' }), /请先保存新连接/)
  assert.equal(update.mock.callCount(), 1)
  await editor.checkRemoteAPI()
  assert.equal(check.mock.calls[0].arguments[0].modelId, undefined)
  editor.formData.baseUrl = original.baseUrl
  original.credentials = { ...fields, secret_key: { configured: true } }
  assert.equal(editor.hasLegacyCredential, true)
  assert.equal(editor.connectionLocked, true)
  editor.handleProviderChange('other')
  assert.equal(editor.formData.baseUrl, original.baseUrl)
})
