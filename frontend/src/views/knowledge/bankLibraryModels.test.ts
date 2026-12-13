import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import * as libraryModels from './bankLibraryModels.ts'

const { libraryModelId } = libraryModels

test('新库尊重工作区明确设置，不把个人模型自动选为全行默认项', () => {
  const shared = { id: 'shared', type: 'Embedding', status: 'active', is_builtin: true }
  const personal = { ...shared, id: 'personal', is_builtin: false, is_default: true }
  assert.equal(libraryModelId([personal], 'Embedding'), null)
  assert.equal(libraryModelId([personal, shared], 'Embedding'), 'shared')
  assert.equal(libraryModelId([shared, { ...personal, default_for: ['Embedding'] }], 'Embedding'), 'personal')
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
  text: { id: 'text-id', name: '文本甲', source: 'workspace' },
  embedding: { id: 'vector-id', name: '向量乙', dimension: 1024, source: 'bank' },
  rerank: { source: 'missing' },
}

function dialog(context: TestContext, department = false) {
  const host = fixture(context)
  const auth = vue.reactive({ currentUserId: 'owner', effectiveTenantId: 1 })
  const me = vue.ref({ user_id: 'owner', administered_departments: [{ id: 'first' }, { id: 'other/&' }] })
  const get = context.mock.fn(async (_url: string, _config: { signal: AbortSignal }) => ({ success: true, data: usage }))
  const create = context.mock.fn(async (_body: Record<string, unknown>) => ({ success: true, data: { id: 'kb' }, kb_id: 'kb' }))
  const onClose = context.mock.fn(), onSuccess = context.mock.fn()
  const mounted = host.component(new URL('./CreateLibraryDialog.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth },
    '@/utils/request': { get },
    '@/api/knowledge-base': { createKnowledgeBase: create },
    '@/api/bankSpace': { useBankMe: () => ({ me, ensure() {} }), bankSpace: { createDepartmentLibrary: create } },
  }, { department, onClose, onSuccess })
  mounted.vm.name = '流程制度'
  return { ...mounted, auth, me, get, create, onClose, onSuccess }
}

test('摘要仅显示脱敏名称、维度和来源，明确重排在提问时解析', async context => {
  const { descriptor } = parse(readFileSync(new URL('./LibraryModelSummary.vue', import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'summary', inlineTemplate: true })
  const summary = fixture(context).evaluate(script.content, {
    vue, './bankLibraryModels': libraryModels, '@/components/BankModelIcon.vue': { __esModule: true, default: () => vue.h('svg') },
  }).default
  const render = (data: libraryModels.ModelUsage) => renderToString(vue.createSSRApp(summary, {
    title: '模型使用情况', disabled: false, models: { usage: data },
  }))
  const html = await render({ ...usage, text: { source: 'bound', name: '历史文本模型' } })
  assert.match(html, /历史文本模型.*本库绑定.*向量乙.*1024 维.*全行默认.*提问时重排.*未配置/s)
  assert.equal(html.match(/<svg/g)?.length, 2)
  assert.doesNotMatch(html, /vector-id|<select|<input/)
  const failed = await render({ ...usage, rerank: { source: 'unavailable', error: 'private-error' } })
  assert.match(failed, /工作区默认.*提问时重排.*不可用/s)
  assert.doesNotMatch(failed, /private-error|text-id/)
})

test('个人建库提交前重新解析，变化时保留草稿，确认后只提交最新文本和向量', async context => {
  const { vm, get, create } = dialog(context)
  await flush()
  const data: libraryModels.ModelUsage = {
    ...usage, text: { ...usage.text, id: 'new-id' }, embedding: { ...usage.embedding, dimension: 768 },
    rerank: { name: '重排丙', source: 'tenant' },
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
    success: true, data: { ...usage, embedding: { source: 'missing' } },
  }))
  vm.departmentId = 'other/&'
  await pending
  await flush()
  assert.equal(get.mock.calls[1].arguments[1].signal.aborted, true)
  assert.match(vm.models.blocked, /向量/)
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
