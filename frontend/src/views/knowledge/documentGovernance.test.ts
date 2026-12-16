import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { restoreDialogFocus } from '../../composables/useCompactViewport.ts'
import { renderToString } from 'vue/server-renderer'
import type { Governance, GovernanceChange } from '../../api/bankGovernance.ts'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import * as policy from './documentPolicy.ts'

const source = (file: string) => readFileSync(new URL(file, import.meta.url), 'utf8')
const defaults: Governance = {
  revision: 3, classification: false, sensitive: false, review: false, review_owner: '', review_days: 0,
  output: false, restrict_download: false, restrict_print: false, watermark: false,
}
const initial = policy.VERSIONS | policy.REVIEW | policy.ALL_FILES
const labels = ['普通', '受限', '严控']
const modelUsage = {
  text: { id: 'text-default', name: '文本甲', source: 'bank' },
  embedding: { id: 'embedding-default', name: '向量乙', source: 'builtin', dimension: 1024 },
  rerank: { source: 'missing' },
}

test('新建仅渲染三个轻量预设，编辑保留三个独立策略位，启用后可选范围', async context => {
  const host = fixture(context)
  const { descriptor } = parse(source('./DocumentOptions.vue'))
  const script = compileScript(descriptor, { id: 'options', inlineTemplate: true })
  const options = host.evaluate(script.content, { vue, './documentPolicy': policy }).default
  const render = (presetsOnly: boolean, modelValue: number) => {
    const app = vue.createSSRApp(options, { presetsOnly, modelValue })
    for (const tag of ['t-button', 'KxzIcon', 't-switch', 't-select']) {
      app.component(tag, vue.defineComponent({ setup: (_, { slots }) => () => vue.h(tag, slots.default?.()) }))
    }
    return renderToString(app)
  }
  const off = await render(true, 0)
  assert.match(off, /时效资料.*制度规范.*关闭/s)
  assert.doesNotMatch(off, /<t-switch|<t-select/)
  const on = await render(true, policy.ALL_FILES | policy.DATES)
  assert.doesNotMatch(on, /<t-switch/)
  assert.match(on, /<t-select/)
  const edit = await render(false, initial)
  assert.equal(edit.match(/<t-switch/g)?.length, 3)
  assert.match(edit, /<t-select/)
})

for (const department of [false, true]) {
  test(`${department ? '部门' : '个人'}库新建只发送预设策略，默认关闭，取消保留原选项`, async context => {
    const create = context.mock.fn(async (_body: { document_policy: number }) => ({
      success: true, data: { id: 'kb' }, kb_id: 'kb',
    }))
    const get = context.mock.fn(async (_url: string) => ({ success: true, data: modelUsage }))
    const { vm } = fixture(context).component(new URL('./CreateLibraryDialog.vue', import.meta.url), {
      '@/composables/useCompactViewport': { restoreDialogFocus },
      'vue-router': { useRouter: () => ({ resolve: () => ({ href: '/platform/settings?section=models' }) }) },
      '@/stores/auth': { useAuthStore: () => ({ currentUserId: 'owner' }) },
      '@/utils/request': { get },
      '@/api/knowledge-base': { createKnowledgeBase: create },
      '@/api/bankSpace': {
        useBankMe: () => ({ ensure() {}, me: vue.ref({ user_id: 'owner', administered_departments: [{ id: 'dept' }] }) }),
        bankSpace: { createDepartmentLibrary: create },
      },
    }, { department })
    await flush()
    vm.name = '测试库'
    assert.equal(vm.applied, 0)
    vm.draft = policy.POLICY_FEATURES | policy.ALL_FILES
    vm.back(true)
    assert.equal(vm.presetSummary, '制度规范 · 全库统一')
    vm.draft = 0
    vm.back()
    await vm.submit()
    const url = '/api/v1/bank/space/model-usage' + (department ? '?department_id=dept' : '')
    assert.deepEqual(get.mock.calls.map(call => call.arguments[0]), [url, url])
    const body = create.mock.calls[0].arguments[0]
    assert.equal(body.document_policy, policy.DATES | policy.VERSIONS | policy.REVIEW | policy.ALL_FILES)
    assert.equal('governance' in body, false)
    if (department) {
      assert.equal(Reflect.get(body, 'department_id'), 'dept')
      assert.equal('embedding_model_id' in body || 'summary_model_id' in body, false)
    } else {
      assert.equal(Reflect.get(body, 'embedding_model_id'), 'embedding-default')
      assert.equal(Reflect.get(body, 'summary_model_id'), 'text-default')
      assert.equal('rerank_model_id' in body, false)
      vm.kind = 'faq'
      await vm.submit()
      assert.equal(create.mock.calls[1].arguments[0].document_policy, 0)
      assert.equal(Reflect.get(create.mock.calls[1].arguments[0], 'type'), 'faq')
    }
  })
}

test('治理读取与存量策略更新使用同一库、转义路径和请求封装，拒绝不完整快照', async context => {
  const { evaluate } = fixture(context)
  const data = { policy: initial, governance: { ...defaults }, labels }
  const request = {
    get: context.mock.fn(async (_url: string, _config: { signal: AbortSignal }) => ({ success: true, data })),
    put: context.mock.fn(async (_url: string, _body: GovernanceChange) => ({ success: true, data: { queued: 8 } })),
  }
  const dependencies = { vue, '@/utils/request': request }
  const { bankGovernance } = evaluate(source('../../api/bankGovernance.ts'), {
    ...dependencies, './bankSpace': evaluate(source('../../api/bankSpace.ts'), dependencies),
  })
  const base = '/api/v1/bank/space/libraries/a%2Fb'
  const { signal } = new AbortController()
  assert.equal(await bankGovernance.get('a/b', signal), data)
  assert.equal(request.get.mock.calls[0].arguments[0], `${base}/governance`)
  assert.equal(request.get.mock.calls[0].arguments[1].signal, signal)
  const body = { policy: initial, governance: data.governance, expected: initial, scan: true }
  assert.equal((await bankGovernance.changePolicy('a/b', body)).queued, 8)
  assert.deepEqual([...request.put.mock.calls[0].arguments], [`${base}/documents/policy`, body])
  data.labels = []
  await assert.rejects(bankGovernance.get('a/b'), /无法读取/)
  data.labels = labels
  Reflect.deleteProperty(data, 'labels')
  await assert.rejects(bankGovernance.get('a/b'), /无法读取/)
  data.labels = labels
  Reflect.deleteProperty(data.governance, 'review_owner')
  await assert.rejects(bankGovernance.get('a/b'), /无法读取/)
})

test('复核提醒按字符校验责任人和整数周期，输出限制至少勾选一项', () => {
  const review = { ...defaults, review: true, review_owner: '𠮷'.repeat(64), review_days: 1 }
  assert.equal(policy.governanceErrors(review).owner, '')
  for (const review_owner of ['  ', '𠮷'.repeat(65)]) assert.ok(policy.governanceErrors({ ...review, review_owner }).owner)
  for (const review_days of [1, 3650]) assert.equal(policy.governanceErrors({ ...review, review_days }).days, '')
  for (const review_days of [0, 1.5, 3651, NaN]) assert.ok(policy.governanceErrors({ ...review, review_days }).days)
  assert.ok(policy.governanceErrors({ ...defaults, output: true }).output)
  for (const flag of ['restrict_download', 'restrict_print', 'watermark']) {
    assert.equal(policy.governanceErrors({ ...defaults, output: true, [flag]: true }).output, '')
  }
})

async function panel(context: TestContext, config = defaults) {
  const host = fixture(context)
  const governanceSaved = vue.shallowRef<{ kbId: string; queued: number }>()
  const get = context.mock.fn(async () => ({ policy: initial, governance: config, labels }))
  const changePolicy = context.mock.fn(async (_id: string, _body: GovernanceChange) => ({ queued: 5 }))
  const { descriptor } = parse(source('./DocumentGovernance.vue'))
  const script = compileScript(descriptor, { id: 'governance' }).content
  const compiled = host.evaluate(script, {
    vue, './documentPolicy': policy, './DocumentOptions.vue': {},
    '@/api/bankGovernance': { governanceSaved, bankGovernance: { get, changePolicy } },
    'tdesign-vue-next': { MessagePlugin: { success() {} } },
  })
  const { vm, close } = host.mount(compiled.default, { kbId: 'managed', onSaved: () => close() })
  await flush()
  return { vm, draft: vm.$.setupState, close, changePolicy, get, governanceSaved }
}

test('单改治理保留各策略位和旧版本，关闭提醒和输出保留配置，不默认扫描', async context => {
  const config = { ...defaults, review: true, review_owner: '张三', review_days: 180, output: true, restrict_print: true }
  const { vm, draft, changePolicy } = await panel(context, config)
  await vm.save()
  assert.equal(changePolicy.mock.callCount(), 0)
  draft.settings.review = false
  draft.settings.output = false
  draft.settings.classification = true
  await vm.save()
  const [id, body] = changePolicy.mock.calls[0].arguments
  assert.equal(id, 'managed')
  assert.deepEqual(structuredClone(body), {
    policy: initial, expected: initial, scan: false,
    governance: { ...config, review: false, output: false, classification: true },
  })
})

test('入库复核可单独开启，扫描主动勾选，复核提醒和输出规则无效时不会写入', async context => {
  const { vm, draft, governanceSaved, changePolicy } = await panel(context)
  draft.scan = true
  draft.policy = 0
  assert.equal(draft.scan, false)
  draft.policy = policy.REVIEW
  draft.scan = true
  draft.settings.review = true
  await vm.save()
  Object.assign(draft.settings, { review_owner: ' 李四 ', review_days: 90, output: true })
  await vm.save()
  assert.equal(changePolicy.mock.callCount(), 0)
  draft.settings.watermark = true
  await Promise.all([vm.save(), vm.save()])
  assert.equal(changePolicy.mock.callCount(), 1)
  const body = changePolicy.mock.calls[0].arguments[1]
  assert.equal(body.policy, policy.REVIEW)
  assert.equal(body.expected, initial)
  assert.equal(body.scan, true)
  assert.equal(body.governance.review_owner, '李四')
  assert.equal(governanceSaved.value?.queued, 5)
})

test('并发冲突保留草稿并停止重试，重新加载后使用新的策略和治理版本', async context => {
  const { vm, draft, changePolicy, get } = await panel(context)
  changePolicy.mock.mockImplementationOnce(async () => { throw { status: 409 } })
  draft.settings.sensitive = true
  await vm.save()
  assert.equal(draft.settings.sensitive, true)
  assert.equal(vm.canSave, false)
  await vm.save()
  assert.equal(changePolicy.mock.callCount(), 1)
  get.mock.mockImplementationOnce(async () => ({ policy: 0, governance: { ...defaults, revision: 4 }, labels }))
  await draft.load()
  assert.equal(vm.dirty, false)
  draft.policy = policy.DATES
  await vm.save()
  const body = changePolicy.mock.calls[1].arguments[1]
  assert.equal(body.expected, 0)
  assert.equal(body.governance.revision, 4)
  assert.equal(body.governance.sensitive, false)
})

test('离开库后迟到的保存响应不会触发刷新或提示', async context => {
  const { vm, draft, close, governanceSaved } = await panel(context)
  draft.settings.sensitive = true
  const pending = vm.save()
  close()
  await pending
  assert.equal(governanceSaved.value, undefined)
})

test('后端不支持治理时清空之前的草稿，两种编辑器共用的面板没有可保存设置', async context => {
  const { vm, draft, get, changePolicy } = await panel(context)
  draft.settings.review = true
  get.mock.mockImplementationOnce(async () => { throw { status: 404 } })
  await draft.load()
  assert.equal(vm.ready, false)
  assert.equal(vm.canSave, false)
  assert.equal(draft.settings, undefined)
  await vm.save()
  assert.equal(changePolicy.mock.callCount(), 0)
})

async function editor(context: TestContext, section: string | null, type: string, canManage: boolean, permission = 'admin') {
  const getKnowledgeBaseById = context.mock.fn(async (id: string) => ({
    success: true, data: { id, name: '原名称', description: ' 简介 ', type, my_permission: permission },
  }))
  const get = context.mock.fn(async (_url: string, _config: { signal: AbortSignal }) => ({
    success: true, data: { ...modelUsage, text: { source: 'bound', name: '历史文本模型' } },
  }))
  const auth = vue.reactive({ isSystemAdmin: false, currentUserId: 'owner', effectiveTenantId: 1 })
  const updateKnowledgeBase = context.mock.fn(async (_id: string, _body: object) => ({ success: true }))
  const myAccess = context.mock.fn(async () => ({ can_manage: canManage, can_govern: canManage }))
  const success = context.mock.fn()
  const { vm } = fixture(context).component(new URL('./BankLibraryEditor.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth },
    '@/utils/request': { get },
    '@/stores/ui': { useUIStore: () => ({ kbEditorInitialSection: section }) },
    '@/utils/kbPermission': { permissionCanEditKB: (role: string) => role !== 'viewer' },
    '@/composables/useModalShell': { useModalShell: () => ({}) },
    '@/api/knowledge-base': { getKnowledgeBaseById, updateKnowledgeBase },
    '@/api/bankSpace': { bankSpace: { myAccess } },
  }, { visible: true, mode: 'edit', kbId: 'kb', initialType: type, onSuccess: success })
  await flush()
  return { vm, success, getKnowledgeBaseById, updateKnowledgeBase, myAccess, get, auth }
}

test('文档管理入口只检查行内权限，无原生库读写也能完成治理保存', async context => {
  const { vm, success, getKnowledgeBaseById, updateKnowledgeBase, get } = await editor(context, 'governance', 'document', true)
  assert.equal(vm.canGovern, true)
  assert.equal(vm.governanceExpanded, true)
  assert.equal(getKnowledgeBaseById.mock.callCount(), 0)
  assert.equal(get.mock.callCount(), 0)
  vm.saved('kb')
  await vm.save()
  assert.equal(updateKnowledgeBase.mock.callCount(), 0)
  assert.equal(success.mock.calls[0].arguments[0], 'kb')
})

test('普通编辑器只读展示本库绑定，切库和切换工作区清除旧结果，读取失败仍可保存名称', async context => {
  const { vm, get, auth, updateKnowledgeBase } = await editor(context, null, 'document', true)
  assert.equal(get.mock.calls[0].arguments[0], '/api/v1/bank/space/model-usage?kb_id=kb')
  assert.equal(vm.models.usage.text.name, '历史文本模型')
  vm.$.props.kbId = 'other/kb'
  assert.equal(vm.models.usage, undefined)
  await flush()
  assert.equal(get.mock.calls[1].arguments[0], '/api/v1/bank/space/model-usage?kb_id=other%2Fkb')
  get.mock.mockImplementationOnce(async () => { throw new Error('private') })
  auth.effectiveTenantId = 2
  assert.equal(vm.models.usage, undefined)
  await flush()
  assert.equal(vm.models.failed, true)
  vm.name = '新名称'
  await vm.save()
  assert.equal(updateKnowledgeBase.mock.calls[0].arguments[0], 'other/kb')
})

test('普通编辑器按权限分离治理和名称修改，单改名称不改动说明', async context => {
  const { vm, updateKnowledgeBase } = await editor(context, null, 'document', true)
  assert.equal(vm.canGovern, true)
  assert.equal(vm.governanceExpanded, false)
  await vm.save()
  assert.equal(updateKnowledgeBase.mock.callCount(), 0)
  vm.name = '新名称'
  vm.saved('kb')
  assert.equal(updateKnowledgeBase.mock.callCount(), 0)
  assert.equal(vm.changed, true)
  await vm.save()
  assert.deepEqual(structuredClone(updateKnowledgeBase.mock.calls[0].arguments[1]), { name: '新名称', description: ' 简介 ' })
})

test('收起治理保留草稿，保存时展开显示校验反馈，重新编辑恢复默认收起', async context => {
  const { vm, updateKnowledgeBase } = await editor(context, null, 'document', true)
  const save = context.mock.fn()
  vm.governance = { ready: true, dirty: true, canSave: true, save }
  await vm.saveGovernance()
  assert.equal(vm.governanceExpanded, true)
  assert.equal(save.mock.callCount(), 1)
  assert.equal(updateKnowledgeBase.mock.callCount(), 0)
  await vm.load()
  assert.equal(vm.governanceExpanded, false)
})

test('原生只读的行内管理者看得到治理，不能改库名', async context => {
  const { vm, updateKnowledgeBase } = await editor(context, null, 'document', true, 'viewer')
  assert.equal(vm.canGovern, true)
  assert.equal(vm.original, undefined)
  assert.equal(vm.models.usage.text.source, 'bound')
  vm.name = '改名'
  await vm.save()
  assert.equal(updateKnowledgeBase.mock.callCount(), 0)
})

test('文档库编辑者没有治理入口', async context => {
  const { vm } = await editor(context, null, 'document', false)
  assert.equal(vm.canGovern, false)
})

test('常见问答库沿用原编辑流程，不请求行内治理权限', async context => {
  const { vm, myAccess } = await editor(context, null, 'faq', true)
  assert.equal(vm.canGovern, false)
  assert.equal(myAccess.mock.callCount(), 0)
})

test('常见问答库的治理直达回退至原编辑入口', async context => {
  const { vm, myAccess } = await editor(context, 'governance', 'faq', true)
  assert.equal(vm.governanceOnly, false)
  assert.equal(vm.canGovern, false)
  assert.equal(myAccess.mock.callCount(), 0)
})

async function fullEditor(context: TestContext, type: string, canManage: boolean, section?: string) {
  const nativeSave = context.mock.fn()
  const success = context.mock.fn()
  const myAccess = context.mock.fn(async () => ({ can_manage: canManage, can_govern: canManage }))
  const { vm } = fixture(context).component(new URL('./KnowledgeBaseEditorModal.vue', import.meta.url), {
    '@/api/knowledge-base': {
      getKnowledgeBaseById: async () => ({ data: { id: 'kb', type, name: '库名', embedding_model_id: 'model' } }),
      listKnowledgeFiles: async () => ({ total: 1 }), fetchImageAttrSchema: async () => null,
      mergeImageActions: () => ({}), updateKnowledgeBase: nativeSave,
    },
    '@/api/initialization': { updateKBConfig: nativeSave },
    '@/api/bankSpace': { bankSpace: { myAccess } },
    '@/stores/ui': { useUIStore: () => ({ kbEditorInitialSection: section }) },
    '@/stores/auth': { useAuthStore: () => ({ hasRole: () => true }) },
    '@/stores/chatResources': { useChatResourcesStore: () => ({ ensureModels() {} }) },
    '@/stores/editorResources': { useEditorResourcesStore: () => ({
      ensureStorageEngine() {}, resolveUsableStorageProvider: () => 'local',
    }) },
    '@/utils/imageProcessingConfig': { resolveImagePipelineFromKb: () => 'default' },
    '@/utils/imageAttrDisplay': {}, '@/utils/clipboard': {}, '@/utils/modelDefaults': {},
    '@/config/contextualGuides': { KB_EDITOR_FOCUS_SECTION_EVENT: 'focus-section' },
    '@/composables/useModalShell': { useModalShell: ({ snapshot }: { snapshot: () => unknown }) => {
      let clean = ''
      return { markClean: () => { clean = JSON.stringify(snapshot()) }, isDirty: () => clean !== JSON.stringify(snapshot()) }
    } },
    'tdesign-vue-next': { MessagePlugin: { info() {} } },
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
  }, { visible: true, mode: 'edit', kbId: 'kb', onSuccess: success })
  await flush()
  return { vm, nativeSave, success, myAccess }
}

test('完整编辑器默认停在基本信息，保存治理不会触发原生更新或丢失其他草稿', async context => {
  const { vm, nativeSave, success } = await fullEditor(context, 'document', true)
  assert.equal(vm.currentSection, 'basic')
  vm.formData.name = '待保存'
  vm.selectSection('governance')
  assert.equal(vm.currentSection, 'governance')
  await vm.handleSubmit()
  await vm.doSubmit()
  vm.governanceUpdated('kb')
  assert.equal(nativeSave.mock.callCount(), 0)
  assert.equal(success.mock.calls[0].arguments[0], 'kb')
  assert.equal(vm.currentSection, 'basic')
  assert.equal(vm.formData.name, '待保存')
  assert.equal(vm.formData.modelConfig.embeddingModelId, 'model')
})

for (const type of ['faq', 'document']) {
  test(`完整编辑器隐藏${type === 'faq' ? '常见问答库' : '非管理者'}的治理直达`, async context => {
    const { vm, myAccess } = await fullEditor(context, type, type === 'faq', 'governance')
    assert.equal(vm.canGovern, false)
    assert.equal(vm.currentSection, 'basic')
    assert.equal(myAccess.mock.callCount(), type === 'faq' ? 0 : 1)
  })
}

test('管理设置定位统一编辑器，只有当前库的扫描结果切到待确认', async context => {
  const governanceSaved = vue.shallowRef<{ kbId: string; queued: number }>()
  const openKBSettings = context.mock.fn()
  const documents = context.mock.fn(async () => ({ items: [], policy: 0, total: 0 }))
  const { vm } = fixture(context).component(new URL('./DocumentManagement.vue', import.meta.url), {
    '@/api/bankSpace': { bankSpace: { documents } }, '@/api/bankGovernance': { governanceSaved },
    '@/components/bank/documentNotices': { provideNotices: () => ({}) },
    '@/stores/ui': { useUIStore: () => ({ openKBSettings }) },
  }, { kbId: 'kb', manager: true })
  await flush()
  vm.configure()
  assert.deepEqual([...openKBSettings.mock.calls[0].arguments], ['kb', 'governance'])
  vm.q = '关键词'
  governanceSaved.value = { kbId: 'other', queued: 4 }
  await flush()
  assert.equal(vm.filter, 'all')
  governanceSaved.value = { kbId: 'kb', queued: 2 }
  await flush()
  context.mock.timers.tick(300)
  assert.equal(vm.q, '')
  assert.equal(vm.filter, 'pending')
  assert.equal(documents.mock.callCount(), 2)
})
