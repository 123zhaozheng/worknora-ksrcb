import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { restoreDialogFocus } from '../../composables/useCompactViewport.ts'
import * as vueI18n from 'vue-i18n'
import { createI18n } from 'vue-i18n'
import { renderToString } from 'vue/server-renderer'
import zhCN from '../../i18n/locales/zh-CN.ts'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import * as libraryModels from './bankLibraryModels.ts'

const { libraryModelId } = libraryModels
const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zhCN } })
const i18nDependency = {
  useI18n: () => ({
    t: (key: string, params: Record<string, unknown> = {}) => i18n.global.t(key, params),
    locale: i18n.global.locale,
  }),
}

test('新库只认全行配置，不采用历史个人覆盖值', () => {
  const shared = { id: 'shared', type: 'Embedding', status: 'active', is_builtin: true }
  const personal = { ...shared, id: 'personal', is_builtin: false, is_default: true }
  assert.equal(libraryModelId([personal], 'Embedding'), null)
  assert.equal(libraryModelId([personal, shared], 'Embedding'), 'shared')
  assert.equal(libraryModelId([shared, { ...personal, default_for: ['Embedding'] }], 'Embedding'), 'shared')
  assert.equal(libraryModelId([{ ...personal, default_for: ['Embedding'] }], 'Embedding'), null)
  assert.equal(libraryModelId([shared, { ...shared, id: 'other', default_for: ['Embedding'] }], 'Embedding'), null)
  assert.equal(libraryModelId([{ ...shared, id: ' ' }], 'Embedding'), null)
  assert.equal(libraryModelId([shared], 'KnowledgeQA'), null)
})

test('缺少、失效和冲突的默认模型不按列表顺序猜测', () => {
  const first = { id: 'one', type: 'KnowledgeQA', status: 'active', is_builtin: true }
  const second = { ...first, id: 'two' }
  assert.equal(libraryModelId([], 'KnowledgeQA'), null)
  assert.equal(libraryModelId([first, second], 'KnowledgeQA'), null)
  assert.equal(libraryModelId([first, { ...second, is_default: true }], 'KnowledgeQA'), 'two')
  assert.equal(libraryModelId([{ ...first, is_default: true }, { ...second, is_default: true }], 'KnowledgeQA'), null)
  assert.equal(libraryModelId([first, { ...second, is_default: true, status: 'download_failed' }], 'KnowledgeQA'), null)
})

const endpoint = '/api/v1/bank/space/model-usage'
const usage: libraryModels.ModelUsage = {
  text: { id: 'text-id', name: '文本甲', source: 'bank' },
  embedding: { id: 'vector-id', name: '向量乙', dimension: 1024, source: 'bank' },
  rerank: { source: 'missing' },
}

function dialog(context: TestContext, department = false) {
  const host = fixture(context)
  const auth = vue.reactive({ currentUserId: 'owner', effectiveTenantId: 1, isSystemAdmin: false })
  const me = vue.ref({ user_id: 'owner', administered_departments: [{ id: 'first' }, { id: 'other/&' }] })
  const get = context.mock.fn(async (_url: string, _config: { signal: AbortSignal }) => ({ success: true, data: usage }))
  const create = context.mock.fn(async (_body: Record<string, unknown>) => ({ success: true, data: { id: 'kb' }, kb_id: 'kb' }))
  const onClose = context.mock.fn(), onSuccess = context.mock.fn()
  const router = {
    resolve: context.mock.fn((_route: unknown) => ({ href: '/platform/settings?section=models' })),
  }
  const mounted = host.component(new URL('./CreateLibraryDialog.vue', import.meta.url), {
    '@/composables/useCompactViewport': { restoreDialogFocus },
    'vue-router': { useRouter: () => router },
    '@/stores/auth': { useAuthStore: () => auth },
    '@/utils/request': { get },
    '@/api/knowledge-base': { createKnowledgeBase: create },
    '@/api/bankSpace': { useBankMe: () => ({ me, ensure() {} }), bankSpace: { createDepartmentLibrary: create } },
  }, { department, onClose, onSuccess })
  mounted.vm.name = '流程制度'
  return { ...mounted, auth, me, get, create, onClose, onSuccess, router }
}

function summaryRenderer(context: TestContext) {
  const { descriptor } = parse(readFileSync(new URL('./LibraryModelSummary.vue', import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'summary', inlineTemplate: true })
  const summary = fixture(context).evaluate(script.content, {
    vue,
    'vue-i18n': vueI18n,
    './bankLibraryModels': libraryModels,
    '@/components/BankModelIcon.vue': { __esModule: true, default: () => vue.h('svg') },
    '@/utils/request': { get: async () => ({ success: true, data: usage }) },
  }).default
  return (data: libraryModels.ModelUsage, isAdmin = false, missingRequired: string[] = []) => {
    const blocked = missingRequired.length ? `${missingRequired.join('、')}模型未就绪，请联系管理员。` : ''
    const app = vue.createSSRApp(summary, {
      title: '预计使用的模型', disabled: false, isAdmin,
      models: { usage: data, blocked, missingRequired, failed: false, change: '', loading: false },
    })
    app.use(createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zhCN } }))
    return renderToString(app)
  }
}

test('摘要仅显示脱敏名称、维度和来源，明确重排在提问时解析', async context => {
  const render = summaryRenderer(context)
  const html = await render({ ...usage, text: { source: 'bound', name: '历史文本模型' } })
  assert.match(html, /<dt>文本<\/dt>.*历史文本模型.*本库绑定.*<dt>本库向量模型<\/dt>.*向量乙.*1024 维.*全行默认.*<dt>提问时重排<\/dt>.*未配置/s)
  assert.doesNotMatch(html, /<dt>向量<\/dt>/)
  assert.equal(html.match(/<svg/g)?.length, 2)
  assert.doesNotMatch(html, /vector-id|<select|<input/)
  const failed = await render({ ...usage, rerank: { source: 'unavailable', error: 'private-error' } })
  assert.match(failed, /全行默认.*提问时重排.*不可用/s)
  assert.doesNotMatch(failed, /private-error|text-id/)
})

test('缺模型合并未配置行并保留可用配置，管理员与员工指引分开', async context => {
  const render = summaryRenderer(context)
  const missing: libraryModels.ModelUsage = {
    text: { source: 'missing' },
    embedding: { source: 'missing' },
    rerank: { source: 'missing' },
  }
  const admin = await render(missing, true, ['文本', '向量'])
  assert.equal(admin.match(/未配置/g)?.length, 1)
  assert.match(admin, /<dt>未配置<\/dt>.*文本、本库向量模型、提问时重排/s)
  assert.match(admin, /先在设置 → 模型服务配置文本和向量模型。/)
  assert.doesNotMatch(admin, /请联系管理员/)
  const staff = await render(missing, false, ['文本', '向量'])
  assert.match(staff, /文本、向量模型未就绪，请联系管理员。/)
  assert.doesNotMatch(staff, /先在设置/)
  const partial = await render({
    text: { id: 'text-id', name: '文本甲', source: 'bank' },
    embedding: { source: 'missing' },
    rerank: { source: 'missing' },
  }, true, ['向量'])
  assert.equal(partial.match(/未配置/g)?.length, 1)
  assert.match(partial, /<dt>文本<\/dt>.*文本甲.*全行默认.*<dt>未配置<\/dt>.*本库向量模型、提问时重排/s)
  assert.match(partial, /先在设置 → 模型服务配置向量模型。/)
})

test('库摘要仅在绑定时核对全行默认，刷新与失败重试不沿用旧默认', async context => {
  const host = fixture(context)
  const defaultUsage: libraryModels.ModelUsage = {
    text: { id: 'default-text', name: '全行文本', source: 'bank' },
    embedding: { id: 'global-vec', name: '全行向量', dimension: 1536, source: 'bank' },
    rerank: { source: 'missing' },
  }
  const get = context.mock.fn(async (_url: string, _config?: { signal: AbortSignal }) => ({
    success: true, data: structuredClone(defaultUsage),
  }))
  const models = vue.shallowReactive({
    usage: {
      ...usage,
      embedding: { id: 'bound-vec', name: '本库向量', dimension: 1024, source: 'bound' as const },
    } as libraryModels.ModelUsage,
    loading: false,
    failed: false,
    change: '',
    blocked: '',
    refresh: context.mock.fn(),
    reset() {},
  })
  const mounted = host.component(new URL('./LibraryModelSummary.vue', import.meta.url), {
    'vue-i18n': i18nDependency,
    '@/utils/request': { get },
  }, { title: '模型使用情况', disabled: false, models })
  const vm = mounted.vm
  await flush()
  assert.equal(get.mock.callCount(), 1)
  assert.equal(get.mock.calls[0].arguments[0], endpoint)
  assert.equal(vm.defaults.usage.embedding.id, 'global-vec')
  assert.deepEqual(JSON.parse(JSON.stringify(vm.globalDefault)), {
    id: 'global-vec', name: '全行向量', dimension: 1536,
  })
  assert.equal(vm.differsFromDefault, true)
  assert.equal(vm.defaultSummary, '全行向量 · 1536 维')
  const labels = vm.rows.map((row: { label: string }) => row.label)
  assert.deepEqual(structuredClone(labels), ['文本', '本库向量模型', '提问时重排'])
  assert.equal(labels.includes('向量'), false)

  models.usage = {
    ...models.usage,
    embedding: { id: 'global-vec', name: '全行向量', dimension: 1536, source: 'bound' },
  }
  await flush()
  assert.equal(get.mock.callCount(), 2)
  assert.equal(vm.differsFromDefault, false)

  models.usage = {
    ...models.usage,
    embedding: { id: 'global-vec', name: '全行向量', dimension: 1536, source: 'bank' },
  }
  await flush()
  assert.equal(get.mock.callCount(), 2)
  assert.equal(vm.defaults.usage, undefined)
  assert.equal(vm.differsFromDefault, false)

  get.mock.mockImplementationOnce(async () => { throw new Error('network') })
  models.usage = {
    ...models.usage,
    embedding: { id: 'bound-2', name: '本库向量二', dimension: 768, source: 'bound' },
  }
  await flush()
  assert.equal(get.mock.callCount(), 3)
  assert.equal(vm.defaults.failed, true)
  assert.match(vm.defaultError, /无法核对全行默认模型/)
  assert.equal(vm.globalDefault, undefined)
  await vm.defaults.refresh()
  assert.equal(get.mock.callCount(), 4)
  assert.equal(vm.defaults.failed, false)
  assert.equal(vm.globalDefault.id, 'global-vec')

  models.usage = {
    ...models.usage,
    embedding: { id: '   ', name: '空白', source: 'bound' },
  }
  await flush()
  assert.equal(get.mock.callCount(), 4)
  assert.equal(vm.defaults.usage, undefined)
})

test('知识库模型只读摘要展示本库向量维度与全行默认差异', async context => {
  const host = fixture(context)
  const get = context.mock.fn(async (_url: string, _config?: { signal: AbortSignal }) => ({
    success: true,
    data: {
      text: { source: 'missing' },
      embedding: { id: 'global-vec', name: '全行向量', dimension: 1536, source: 'bank' },
      rerank: { source: 'missing' },
    },
  }))
  const config = { llmModelId: 'chat-1', embeddingModelId: 'bound-vec', wikiSynthesisModelId: '' }
  const allModels = [{
    id: 'bound-vec', name: 'bge-bound', display_name: '本库向量',
    parameters: { embedding_parameters: { dimension: 1024 } },
  }]
  const mounted = host.component(new URL('./settings/KBModelConfig.vue', import.meta.url), {
    'vue-i18n': i18nDependency,
    '@/utils/request': { get },
    '@/stores/ui': { useUIStore: () => ({ openSettings: context.mock.fn() }) },
  }, { config, hasFiles: true, ragEnabled: true, wikiEnabled: false, allModels })
  const vm = mounted.vm
  await flush()
  assert.equal(get.mock.callCount(), 1)
  assert.equal(get.mock.calls[0].arguments[0], endpoint)
  assert.equal(vm.embeddingName, '本库向量')
  assert.equal(vm.embeddingDimension, '1024 维')
  assert.equal(vm.differsFromDefault, true)
  assert.equal(vm.defaultSummary, '全行向量 · 1536 维')
})

test('旧覆盖来源返回时不展示或提交过期配置，刷新全行策略后允许继续', async context => {
  const { vm, get, create } = dialog(context)
  await flush()
  for (const retired of ['workspace', 'tenant']) {
    const legacy = { ...usage, text: { ...usage.text, source: retired } }
    get.mock.mockImplementationOnce(async () => ({ success: true, data: legacy as libraryModels.ModelUsage }))
    await vm.submit()
    assert.equal(vm.models.usage, undefined)
    assert.equal(vm.models.failed, true)
    assert.equal(vm.canCreate, false)
    assert.equal(create.mock.callCount(), 0)
    await vm.models.refresh()
    assert.equal(vm.canCreate, true)
    assert.equal(vm.models.usage.text.source, 'bank')
  }
})

test('个人建库提交前重新解析，变化时保留草稿，确认后只提交最新文本和向量', async context => {
  const { vm, get, create } = dialog(context)
  await flush()
  const data: libraryModels.ModelUsage = {
    ...usage, text: { ...usage.text, id: 'new-id' }, embedding: { ...usage.embedding, dimension: 768 },
    rerank: { name: '重排丙', source: 'bank' },
  }
  get.mock.mockImplementation(async () => ({ success: true, data }))
  await vm.submit()
  assert.equal(create.mock.callCount(), 0)
  assert.match(vm.models.change, /文本、向量、提问时重排.*变化/)
  assert.equal(vm.name, '流程制度')
  assert.equal(vm.models.usage.embedding.dimension, 768)
  await Promise.all([vm.submit(), vm.submit()])
  assert.deepEqual(get.mock.calls.map(call => call.arguments[0]), [endpoint, endpoint, endpoint])
  assert.equal(create.mock.callCount(), 1)
  assert.deepEqual(structuredClone(create.mock.calls[0].arguments[0]), {
    name: '流程制度', description: '', type: 'document', document_policy: 0,
    summary_model_id: 'new-id', embedding_model_id: 'vector-id',
  })
})

test('切换部门立即失效，旧响应不覆盖新部门，提交前同部门复核', async context => {
  const { vm, get, create, me } = dialog(context, true)
  await flush()
  let finish!: (reply: { success: boolean; data: libraryModels.ModelUsage }) => void
  get.mock.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  const pending = vm.models.refresh()
  vm.departmentId = 'other/&'
  assert.equal(vm.models.usage, undefined)
  assert.equal(get.mock.calls[1].arguments[1].signal.aborted, true)
  await flush()
  finish({ success: true, data: { ...usage, text: { source: 'unavailable' } } })
  await pending
  assert.equal(vm.models.usage.text.name, '文本甲')
  const data: libraryModels.ModelUsage = { ...usage, embedding: { ...usage.embedding, source: 'single' } }
  get.mock.mockImplementation(async () => ({ success: true, data }))
  await vm.submit()
  assert.match(vm.models.change, /向量模型已变化/)
  assert.equal(create.mock.callCount(), 0)
  await vm.submit()
  const first = `${endpoint}?department_id=first`, other = `${endpoint}?department_id=other%2F%26`
  assert.deepEqual(get.mock.calls.map(call => call.arguments[0]), [first, first, other, other, other])
  assert.equal(create.mock.calls[0].arguments[0].department_id, 'other/&')
  me.value.administered_departments = []
  await flush()
  assert.equal(vm.models.usage, undefined)
  assert.equal(get.mock.callCount(), 5)
})

test('复核期间切换部门不创建，目标部门缺少向量模型时阻塞', async context => {
  const { vm, get, create } = dialog(context, true)
  await flush()
  const pending = vm.submit()
  get.mock.mockImplementationOnce(async () => ({
    success: true, data: { ...usage, text: { source: 'bank', name: '已配置文本' }, embedding: { source: 'missing' } },
  }))
  vm.departmentId = 'other/&'
  await pending
  await flush()
  assert.equal(get.mock.calls[1].arguments[1].signal.aborted, true)
  assert.deepEqual(vm.models.missingRequired, ['向量'])
  assert.equal(vm.models.blocked, '向量模型未就绪，请联系管理员。')
  assert.equal(vm.canCreate, false)
  await vm.submit()
  assert.equal(create.mock.callCount(), 0)
})

test('预览过期后自动刷新，刷新失败或缺少必需模型时禁止使用旧值提交', async context => {
  const { vm, get, create, close } = dialog(context)
  await flush()
  assert.equal(vm.canCreate, true)
  get.mock.mockImplementationOnce(async () => { throw new Error('network') })
  context.mock.timers.tick(60_000)
  assert.equal(vm.canCreate, false)
  await flush()
  assert.equal(vm.models.usage, undefined)
  assert.equal(vm.models.failed, true)
  await vm.submit()
  for (const data of [
    { ...usage, text: { source: 'missing' } },
    { ...usage, embedding: { ...usage.embedding, source: 'unavailable' } },
    { ...usage, text: { ...usage.text, id: ' ' } },
  ] satisfies libraryModels.ModelUsage[]) {
    get.mock.mockImplementationOnce(async () => ({ success: true, data }))
    await vm.models.refresh()
    assert.match(vm.models.blocked, /文本|向量/)
    assert.equal(vm.canCreate, false)
    await vm.submit()
  }
  await vm.models.refresh()
  assert.equal(vm.canCreate, true)
  get.mock.mockImplementationOnce(async () => ({ success: false, data: usage }))
  await vm.submit()
  assert.equal(vm.models.usage, undefined)
  assert.equal(create.mock.callCount(), 0)
  await vm.models.refresh()
  close()
  const count = get.mock.callCount()
  context.mock.timers.tick(60_000)
  assert.equal(get.mock.callCount(), count)
})

test('复核期间换人再切回也不能提交旧草稿或显示原模型', async context => {
  const { vm, auth, get, create, onClose } = dialog(context)
  await flush()
  const pending = vm.submit()
  auth.currentUserId = 'new'
  auth.currentUserId = 'owner'
  await pending
  assert.equal(onClose.mock.callCount(), 1)
  assert.equal(get.mock.calls[1].arguments[1].signal.aborted, true)
  assert.equal(vm.models.usage, undefined)
  assert.equal(create.mock.callCount(), 0)
})

test('部门库写入后切换工作区，迟到的成功响应不会跳转', async context => {
  const { vm, auth, create, onClose, onSuccess } = dialog(context, true)
  await flush()
  create.mock.mockImplementationOnce(async () => {
    auth.effectiveTenantId = 2
    return { success: true, data: { id: 'kb' }, kb_id: 'kb' }
  })
  await vm.submit()
  assert.equal(create.mock.callCount(), 1)
  assert.equal(onClose.mock.callCount(), 1)
  assert.equal(onSuccess.mock.callCount(), 0)
})

test('管理员缺必需模型时另页打开模型服务，刷新模型后仍可使用建库草稿', async context => {
  const { vm, auth, get, onClose, router } = dialog(context)
  await flush()
  const missing: libraryModels.ModelUsage = {
    text: { source: 'missing' },
    embedding: { source: 'missing' },
    rerank: { source: 'missing' },
  }
  get.mock.mockImplementation(async () => ({ success: true, data: missing }))
  auth.isSystemAdmin = true
  vm.name = '保留草稿'
  await vm.models.refresh()
  await flush()
  assert.equal(vm.canCreate, false)
  assert.equal(vm.modelSetupRequired, true)
  assert.equal(vm.modelSettingsHref, '/platform/settings?section=models')
  auth.isSystemAdmin = false
  await flush()
  assert.equal(vm.modelSetupRequired, false)
  auth.isSystemAdmin = true
  await flush()
  assert.deepEqual(structuredClone(router.resolve.mock.calls[0].arguments[0]), { name: 'settings', query: { section: 'models' } })
  get.mock.mockImplementation(async () => ({ success: true, data: usage }))
  await vm.models.refresh()
  assert.equal(vm.modelSetupRequired, false)
  assert.equal(vm.canCreate, true)
  assert.equal(onClose.mock.callCount(), 0)
  assert.equal(vm.name, '保留草稿')
  const { descriptor } = parse(readFileSync(new URL('./CreateLibraryDialog.vue', import.meta.url), 'utf8'))
  const template = descriptor.template?.content ?? ''
  assert.match(template, /<LibraryModelSummary[^>]*:is-admin="isAdmin"/)
  assert.match(template, /<t-button v-if="modelSetupRequired"[^>]*:href="modelSettingsHref"[^>]*target="_blank"[^>]*rel="noopener"/)
})
