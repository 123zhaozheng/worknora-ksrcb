import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileTemplate, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import type { VNode } from 'vue'
import { createI18n } from 'vue-i18n'
import type { SelectOptionGroup, TdOptionProps, TdSelectProps } from 'tdesign-vue-next'
import type {
  Connection,
  ConnectionModel,
  ModelCheck,
  ModelPolicy,
  ModelUsageDetail,
  SaveModelPolicyInput,
} from '@/api/bankModelService'
import zhCN from '../../../i18n/locales/zh-CN.ts'
import { fixture, flush } from '../../../test-utils/vueFixture.ts'

type Reply<T> = { success: boolean; data: T }
type RequestConfig = { signal?: AbortSignal }
type MountedVm = { $: { setupState: Record<string, unknown> } }

const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zhCN } })
const i18nDependency = {
  useI18n: () => ({
    t: (key: string, params: Record<string, unknown> = {}) => i18n.global.t(key, params),
    locale: i18n.global.locale,
  }),
}

const apiSource = readFileSync(new URL('../../../api/bankModelService.ts', import.meta.url), 'utf8')
const usageFile = new URL('./UsageSlotBar.vue', import.meta.url)
const dialogFile = new URL('./EmbeddingSwitchDialog.vue', import.meta.url)
const usageTemplate = compileTemplate({
  source: parse(readFileSync(usageFile, 'utf8'), { filename: usageFile.pathname }).descriptor.template!.content,
  filename: usageFile.pathname,
  id: 'usage-structure',
})
const policyPath = '/api/v1/bank/space/admin/model-policy'
const checkPath = '/api/v1/bank/space/admin/model-check'
const passed: ModelCheck = { ok: true, at: '2026-12-15T08:00:00Z', latency_ms: 18 }
const failed: ModelCheck = { ok: false, at: '2026-12-15T08:01:00Z', latency_ms: 42 }
const ModelIconStub = vue.defineComponent({
  name: 'BankModelIcon',
  props: { provider: String, model: String, size: Number, family: Boolean },
})
const KxzIconStub = vue.defineComponent({
  name: 'KxzIcon',
  props: { name: String, size: String },
})

function model(
  id: string,
  type: ConnectionModel['type'],
  extra: Partial<ConnectionModel> = {},
): ConnectionModel {
  return {
    id,
    name: id,
    display_name: id,
    type,
    status: 'active',
    usage: { libraries: 0, default_for: [] },
    locked_fields: [],
    ...extra,
  }
}

function baseConnections(): Connection[] {
  return [
    {
      id: 'c-bank', scope: 'bank', provider: 'deepseek', display_name: '行内网关',
      base_url: 'https://api.example/v1', models_url: 'https://api.example/v1/models',
      enabled: true, key_configured: true, editable: true,
      models: [
        model('chat-failed', 'KnowledgeQA', { name: 'qwen-failed', display_name: '失败助手', check: failed }),
        model('chat-ok-a', 'KnowledgeQA', { name: 'qwen-a', display_name: '助手甲', check: passed }),
        model('chat-unchecked', 'KnowledgeQA', { name: 'qwen-u', display_name: '待检助手' }),
        model('chat-off', 'KnowledgeQA', { name: 'qwen-off', display_name: '停用助手', status: 'disabled', check: passed }),
        model('chat-ok-b', 'KnowledgeQA', { name: 'qwen-b', display_name: '助手乙', check: passed }),
        model('embed-old', 'Embedding', { name: 'bge-old', display_name: '向量旧', dimension: 1024, check: passed }),
        model('embed-new', 'Embedding', { name: 'bge-new', display_name: '向量新', dimension: 768, check: passed }),
        model('embed-bad', 'Embedding', { name: 'bge-bad', display_name: '向量坏', dimension: 1024, check: failed }),
        model('rerank-ok-a', 'Rerank', { name: 'rerank-a', display_name: '重排甲', check: passed }),
        model('rerank-ok-b', 'Rerank', { name: 'rerank-b', display_name: '重排乙', check: passed }),
      ],
    },
    {
      id: 'c-managed', scope: 'bank', provider: 'generic', display_name: '自建网关',
      base_url: 'https://managed.example/v1', models_url: 'https://managed.example/v1/models',
      enabled: true, key_configured: false, editable: true,
      models: [
        model('managed-chat', 'KnowledgeQA', { name: 'managed-qwen', display_name: '自建助手', check: passed }),
        model('managed-embed', 'Embedding', { name: 'managed-bge', display_name: '自建向量', dimension: 512, check: passed }),
      ],
    },
    {
      id: 'c-off', scope: 'bank', provider: 'openai', display_name: '备用网关',
      base_url: 'https://off.example/v1', models_url: 'https://off.example/v1/models',
      enabled: false, key_configured: false, editable: true,
      models: [model('off-chat', 'KnowledgeQA', { name: 'off-qwen', display_name: '停用助手', check: passed })],
    },
  ]
}

function policyWith(
  defaults: ModelPolicy['defaults'] = {
    text: 'chat-ok-a', embedding: 'embed-old', rerank: 'rerank-ok-a',
  },
  revision = 4,
  origin: ModelPolicy['origin'] = 'bank',
): ModelPolicy {
  return { revision, origin, defaults: { ...defaults }, checks: {} }
}

async function settle() {
  await flush()
  await flush()
}

function usageFixture(
  context: TestContext,
  options: { connections?: Connection[]; policy?: ModelPolicy } = {},
) {
  const host = fixture(context)
  const state: { policy: ModelPolicy } = { policy: structuredClone(options.policy ?? policyWith()) }
  const connections = vue.reactive<Connection[]>(structuredClone(options.connections ?? baseConnections()))
  const get = context.mock.fn(async (url: string, _config?: RequestConfig): Promise<Reply<ModelPolicy>> => {
    if (url === policyPath) return { success: true, data: structuredClone(state.policy) }
    throw new Error(`Unexpected GET ${url}`)
  })
  const put = context.mock.fn(async (_url: string, body: SaveModelPolicyInput): Promise<Reply<ModelPolicy>> => {
    state.policy = {
      ...state.policy,
      revision: body.revision + 1,
      origin: 'bank',
      defaults: { ...body.defaults },
    }
    return { success: true, data: structuredClone(state.policy) }
  })
  const post = context.mock.fn(async (_url: string, _body: { id: string }): Promise<Reply<ModelCheck>> => ({
    success: true, data: structuredClone(passed),
  }))
  const api = host.evaluate(apiSource, {
    '@/utils/request': { get, post, put, patch: context.mock.fn(), del: context.mock.fn() },
  })
  const refresh = context.mock.fn()
  const messages = {
    success: context.mock.fn((_message: string) => {}),
    error: context.mock.fn((_message: string) => {}),
    warning: context.mock.fn((_message: string) => {}),
  }
  const mounted = host.component(usageFile, {
    'vue-i18n': i18nDependency,
    '@/api/bankModelService': api,
    '@/components/BankModelIcon.vue': { __esModule: true, default: ModelIconStub },
    'tdesign-vue-next': { MessagePlugin: messages },
  }, { connections, onRefresh: refresh })
  return {
    host,
    state,
    get,
    put,
    post,
    refresh,
    messages,
    vm: mounted.vm,
    setConnections(next: Connection[]) {
      connections.splice(0, connections.length, ...structuredClone(next))
    },
  }
}

function usageContext(vm: MountedVm) {
  return new Proxy(vm.$.setupState, {
    get(target, key) {
      if (key === '$t') {
        return (text: string, params: Record<string, unknown> = {}) => i18n.global.t(text, params)
      }
      return Reflect.get(target, key)
    },
  })
}

function childVNodes(vnode: VNode): VNode[] {
  const result: VNode[] = []
  const visit = (child: unknown) => {
    if (Array.isArray(child)) child.forEach(visit)
    else if (vue.isVNode(child)) result.push(child)
  }
  visit(vnode.children)
  return result
}

function usageRenderVNode(host: ReturnType<typeof fixture>, vm: MountedVm) {
  const runtime = {
    ...vue,
    resolveComponent: (name: string) => {
      if (name === 'BankModelIcon') return ModelIconStub
      if (name === 'KxzIcon') return KxzIconStub
      return name
    },
  }
  const render = host.evaluate(usageTemplate.code, { vue: runtime }).render as
    (ctx: unknown, cache: unknown[]) => VNode
  return render(usageContext(vm), [])
}

function usageVNodes(host: ReturnType<typeof fixture>, vm: MountedVm) {
  const result: VNode[] = []
  const seen = new Set<VNode>()
  const visit = (child: unknown) => {
    if (Array.isArray(child)) {
      child.forEach(visit)
      return
    }
    if (!vue.isVNode(child) || seen.has(child)) return
    seen.add(child)
    result.push(child)
    visit(child.children)
  }
  visit(usageRenderVNode(host, vm))
  return result
}

function usageSelectVNodes(host: ReturnType<typeof fixture>, vm: MountedVm) {
  return usageVNodes(host, vm).filter(node => node.type === 't-select')
}

function vnodeText(node: unknown): string {
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(vnodeText).join('')
  if (vue.isVNode(node)) return vnodeText(node.children)
  return ''
}

function optionsOf(vnode: VNode): SelectOptionGroup[] {
  const options = vnode.props?.options
  assert.ok(Array.isArray(options), 't-select 应通过 options 接收分组数据')
  return options as SelectOptionGroup[]
}

function optionView(option: TdOptionProps) {
  assert.equal(typeof option.content, 'function', '选项应提供自定义 content 渲染')
  const root = (option.content as () => VNode)()
  const nodes = childVNodes(root)
  const copy = nodes.find(node => node.type === 'span')
  const copyNodes = copy ? childVNodes(copy) : []
  const label = copyNodes.find(node => node.type === 'strong')
  const detail = copyNodes.find(node => node.type === 'small')
  return {
    icon: nodes.find(node => node.type === ModelIconStub),
    label: typeof label?.children === 'string' ? label.children : undefined,
    detail: typeof detail?.children === 'string' ? detail.children : undefined,
  }
}

function optionSnapshot(vnode: VNode) {
  return Array.from(optionsOf(vnode), group => ({
    group: group.group,
    children: Array.from(group.children, option => ({
      value: option.value,
      label: option.label,
      disabled: option.disabled === true,
    })),
  }))
}

test('实际 t-select 的 options 包含分组、禁选原因、图标与说明', async context => {
  const app = usageFixture(context, {
    policy: policyWith({ text: 'gone-chat', embedding: 'embed-old', rerank: 'rerank-ok-a' }),
  })
  await settle()
  const selects = usageSelectVNodes(app.host, app.vm)
  assert.equal(selects.length, 2)
  const [textSelect, rerankSelect] = selects

  assert.equal(textSelect.props?.value, 'gone-chat')
  assert.equal(textSelect.props?.disabled, false)
  const popupProps = textSelect.props?.['popup-props'] as TdSelectProps['popupProps']
  assert.equal(popupProps?.zIndex, 2300)
  const overlay = popupProps?.overlayInnerStyle
  assert.ok(overlay && typeof overlay === 'object')
  // 手册 17：单列面板 320，左右各留 16。
  assert.equal(overlay.width, 'min(320px, calc(100vw - 32px))')

  const groups = optionsOf(textSelect)
  assert.deepEqual(Array.from(groups, group => group.group), [
    '不可用模型', '行内网关', '自建网关', '备用网关',
  ])

  const missing = groups[0].children[0]
  assert.equal(missing.value, 'gone-chat')
  assert.equal(missing.title, '原模型不可用')
  assert.equal(missing.disabled, true)
  assert.deepEqual(optionView(missing), { icon: undefined, label: '原模型不可用', detail: undefined })

  const bankOptions = groups[1].children
  assert.deepEqual(Array.from(bankOptions, option => option.value),
    ['chat-ok-a', 'chat-ok-b', 'chat-failed', 'chat-unchecked', 'chat-off'])
  assert.deepEqual(Array.from(bankOptions.slice(0, 2), option => option.disabled), [false, false])

  const passedView = optionView(bankOptions[0])
  assert.equal(passedView.icon?.type, ModelIconStub)
  assert.equal(passedView.icon?.props?.provider, 'deepseek')
  assert.equal(passedView.icon?.props?.model, 'qwen-a')
  assert.equal(passedView.icon?.props?.size, 16)
  assert.equal(passedView.icon?.props?.family, true)
  assert.equal(passedView.label, '助手甲')
  assert.match(passedView.detail ?? '', /检测通过.*18 ms/)

  const byValue = new Map(Array.from(bankOptions, option => [String(option.value), option] as const))
  for (const [id, reason] of [
    ['chat-failed', /检测失败/], ['chat-unchecked', /未检测/], ['chat-off', /模型未启用/],
  ] as const) {
    const option = byValue.get(id)
    assert.ok(option)
    assert.equal(option.disabled, true)
    assert.match(optionView(option).detail ?? '', reason)
  }

  assert.ok(groups[2].children.length > 0)
  for (const option of Array.from(groups[2].children)) {
    assert.equal(option.disabled, false)
    const view = optionView(option)
    assert.equal(view.icon?.props?.provider, 'generic')
    assert.equal(view.icon?.props?.family, true)
    assert.match(view.detail ?? '', /检测通过/)
  }
  assert.equal(groups[3].children[0].disabled, true)
  assert.match(optionView(groups[3].children[0]).detail ?? '', /服务商已停用/)

  const rerankGroups = optionsOf(rerankSelect)
  assert.deepEqual(Array.from(rerankGroups, group => group.group), ['行内网关'])
  assert.deepEqual(Array.from(rerankGroups[0].children, option => option.value),
    ['rerank-ok-a', 'rerank-ok-b'])
  assert.deepEqual(Array.from(rerankGroups[0].children, option => option.disabled), [false, false])
})

test('已选模型显示对应型号的品牌标志', async context => {
  const app = usageFixture(context)
  await settle()
  const nodes = usageVNodes(app.host, app.vm)
  const icons = nodes.filter(node => node.type === ModelIconStub)
  assert.deepEqual(
    icons.map(icon => ({
      provider: icon.props?.provider,
      model: icon.props?.model,
      size: icon.props?.size,
      family: icon.props?.family === '' || icon.props?.family === true,
    })),
    [
      { provider: 'deepseek', model: 'qwen-a', size: 18, family: true },
      { provider: 'deepseek', model: 'bge-old', size: 18, family: true },
      { provider: 'deepseek', model: 'rerank-a', size: 18, family: true },
    ],
  )
  const slotButtons = nodes.filter(node =>
    node.type === 't-button' && node.props?.['aria-haspopup'] === 'dialog')
  assert.equal(slotButtons.length, 1)
  assert.equal(slotButtons[0].props?.['aria-describedby'], undefined)
})

test('三个槽位空态原因一致时只显示一条共享说明并关联到控件', async context => {
  const connections: Connection[] = [{
    id: 'c-empty', scope: 'bank', provider: 'deepseek', display_name: '行内网关',
    base_url: 'https://api.example/v1', models_url: 'https://api.example/v1/models',
    enabled: true, key_configured: true, editable: true, models: [],
  }]
  const app = usageFixture(context, {
    connections,
    policy: policyWith({ text: '', embedding: '', rerank: '' }, 0, 'builtin'),
  })
  await settle()
  const reason = i18n.global.t('bankAdmin.modelService.usageSlots.noEligible')
  assert.equal(app.vm.sharedEmptyReason, reason)
  const nodes = usageVNodes(app.host, app.vm)
  const notes = nodes.filter(node => node.type === 'p' && node.props?.class === 'slot-grid-note')
  assert.equal(notes.length, 1)
  assert.equal(notes[0].props?.id, 'usage-slot-shared-reason')
  assert.equal(notes[0].props?.role, 'status')
  assert.equal(vnodeText(notes[0]), reason)
  assert.equal(
    nodes.filter(node => node.type === 'p' && node.props?.class === 'slot-empty-reason').length,
    0,
  )
  const emptyNames = nodes.filter(node =>
    node.type === 'strong' && node.props?.class === 'empty-name')
  assert.equal(emptyNames.length, 3)
  for (const name of emptyNames) assert.equal(vnodeText(name), '未配置')
  const slotButton = nodes.find(node =>
    node.type === 't-button' && node.props?.['aria-haspopup'] === 'dialog')
  assert.equal(slotButton?.props?.['aria-describedby'], 'usage-slot-shared-reason')

  const directive = app.vm.$.setupState.vSlotInputDescription as {
    mounted(root: { querySelector: () => unknown }, binding: { value?: string }): void
    updated(root: { querySelector: () => unknown }, binding: { value?: string }): void
  }
  const attrs = new Map<string, string>()
  const input = {
    setAttribute: (key: string, value: string) => attrs.set(key, value),
    removeAttribute: (key: string) => attrs.delete(key),
  }
  const root = { querySelector: () => input }
  directive.mounted(root, { value: 'usage-slot-shared-reason' })
  assert.equal(attrs.get('aria-describedby'), 'usage-slot-shared-reason')
  directive.updated(root, { value: undefined })
  assert.equal(attrs.has('aria-describedby'), false)
})

test('各槽位阻断原因不同时保留各自的空态说明与关联标识', async context => {
  const connections: Connection[] = [
    {
      id: 'c-bank', scope: 'bank', provider: 'deepseek', display_name: '行内网关',
      base_url: 'https://api.example/v1', models_url: 'https://api.example/v1/models',
      enabled: true, key_configured: true, editable: true,
      models: [
        model('embed-failed', 'Embedding', { name: 'bge-bad', display_name: '向量坏', dimension: 1024, check: failed }),
      ],
    },
    {
      id: 'c-managed', scope: 'bank', provider: 'generic', display_name: '自建网关',
      base_url: 'https://managed.example/v1', models_url: 'https://managed.example/v1/models',
      enabled: false, key_configured: false, editable: true,
      models: [
        model('managed-chat', 'KnowledgeQA', { name: 'managed-qwen', display_name: '自建助手', check: passed }),
      ],
    },
  ]
  const app = usageFixture(context, {
    connections,
    policy: policyWith({ text: '', embedding: '', rerank: '' }, 0, 'builtin'),
  })
  await settle()
  const [textView, embeddingView, rerankView] = app.vm.slotViews
  assert.equal(app.vm.sharedEmptyReason, '')
  assert.match(textView.emptyReason, /服务商已停用/)
  assert.match(embeddingView.emptyReason, /检测失败/)
  assert.equal(
    rerankView.emptyReason,
    i18n.global.t('bankAdmin.modelService.usageSlots.noEligible'),
  )
  const nodes = usageVNodes(app.host, app.vm)
  assert.equal(
    nodes.filter(node => node.type === 'p' && node.props?.class === 'slot-grid-note').length,
    0,
  )
  const inlineNotes = nodes.filter(node =>
    node.type === 'p' && node.props?.class === 'slot-empty-reason')
  assert.deepEqual(
    inlineNotes.map(node => [node.props?.id, vnodeText(node)]),
    [
      ['usage-slot-reason-text', textView.emptyReason],
      ['usage-slot-reason-embedding', embeddingView.emptyReason],
      ['usage-slot-reason-rerank', rerankView.emptyReason],
    ],
  )
})

test('连接晚于策略返回时，两个实际 t-select 的 options 更新为完整分组', async context => {
  const app = usageFixture(context, { connections: [] })
  await settle()
  const before = usageSelectVNodes(app.host, app.vm)
  assert.equal(before.length, 2)
  assert.deepEqual(optionSnapshot(before[0]), [{
    group: '不可用模型',
    children: [{ value: 'chat-ok-a', label: '原模型不可用', disabled: true }],
  }])
  assert.deepEqual(optionSnapshot(before[1]), [{
    group: '不可用模型',
    children: [{ value: 'rerank-ok-a', label: '原模型不可用', disabled: true }],
  }])

  app.setConnections(baseConnections())
  await settle()
  const after = usageSelectVNodes(app.host, app.vm)
  assert.equal(after.length, 2)
  assert.equal(after[0].props?.value, 'chat-ok-a')
  assert.deepEqual(optionSnapshot(after[0]), [
    {
      group: '行内网关',
      children: [
        { value: 'chat-ok-a', label: '助手甲', disabled: false },
        { value: 'chat-ok-b', label: '助手乙', disabled: false },
        { value: 'chat-failed', label: '失败助手', disabled: true },
        { value: 'chat-unchecked', label: '待检助手', disabled: true },
        { value: 'chat-off', label: '停用助手', disabled: true },
      ],
    },
    {
      group: '自建网关',
      children: [{ value: 'managed-chat', label: '自建助手', disabled: false }],
    },
    {
      group: '备用网关',
      children: [{ value: 'off-chat', label: '停用助手', disabled: true }],
    },
  ])
  assert.deepEqual(optionSnapshot(after[1]), [{
    group: '行内网关',
    children: [
      { value: 'rerank-ok-a', label: '重排甲', disabled: false },
      { value: 'rerank-ok-b', label: '重排乙', disabled: false },
    ],
  }])
})

test('检测失败禁选并阻止保存，刷新连接后不沿用旧检测结果', async context => {
  const app = usageFixture(context)
  await settle()
  app.vm.onSelectChange('text', 'chat-ok-b')
  await settle()
  assert.equal(app.vm.draft.text, 'chat-ok-b')
  assert.equal(app.vm.canSave, true)
  for (const blocked of ['chat-failed', 'chat-unchecked', 'chat-off', 'off-chat']) {
    app.vm.onSelectChange('text', blocked)
    await flush()
    assert.equal(app.vm.draft.text, 'chat-ok-b')
  }

  let finishCheck!: (value: Reply<ModelCheck>) => void
  app.post.mock.mockImplementationOnce(() =>
    new Promise<Reply<ModelCheck>>(resolve => { finishCheck = resolve }))
  void app.vm.runCheck(app.vm.slotViews[0].selected)
  await flush()
  assert.equal(app.post.mock.calls[0].arguments[0], checkPath)
  assert.deepEqual(structuredClone(app.post.mock.calls[0].arguments[1]), { id: 'chat-ok-b' })
  assert.equal(app.vm.selectedChecking, true)
  assert.equal(app.vm.canSave, false)
  assert.match(app.vm.validationMessage, /正在检测所选模型/)
  app.vm.saveDefaults()
  await flush()
  assert.equal(app.put.mock.callCount(), 0)

  finishCheck({ success: true, data: structuredClone(failed) })
  await settle()
  assert.equal(app.messages.error.mock.callCount(), 1)
  assert.match(app.messages.error.mock.calls[0].arguments[0], /检测未通过/)
  app.messages.error.mock.resetCalls()
  assert.equal(app.vm.canSave, false)
  assert.equal(app.vm.slotViews[0].selectedEligible, false)
  assert.match(app.vm.validationMessage, /以下模型当前不可作为全行默认.*对话与摘要/)
  app.vm.saveDefaults()
  await flush()
  assert.equal(app.put.mock.callCount(), 0)

  let finishStale!: (value: Reply<ModelCheck>) => void
  app.post.mock.mockImplementationOnce(() =>
    new Promise<Reply<ModelCheck>>(resolve => { finishStale = resolve }))
  void app.vm.runCheck(app.vm.slotViews[0].selected)
  await flush()
  const refreshed = baseConnections()
  delete refreshed[0].models.find(model => model.id === 'chat-ok-b')!.check
  app.setConnections(refreshed)
  await settle()
  assert.equal(app.vm.draft.text, 'chat-ok-b')
  assert.equal(app.vm.canSave, false)
  const policyLoads = app.get.mock.callCount()
  finishStale({ success: true, data: structuredClone(passed) })
  await settle()
  assert.equal(app.get.mock.callCount(), policyLoads)
  assert.equal(app.vm.overrides.size, 0)
  assert.equal(app.messages.success.mock.callCount(), 0)
  assert.equal(app.vm.slotViews[0].selectedEligible, false)
  assert.equal(
    app.vm.slotViews[0].groups[0].choices
      .find((choice: { id: string; eligible: boolean }) => choice.id === 'chat-ok-b').eligible,
    false,
  )

  app.post.mock.mockImplementationOnce(async () => { throw new Error('检测服务不可用') })
  await app.vm.runCheck(app.vm.slotViews[0].selected)
  assert.equal(app.vm.slotViews[0].check.status, 'error')
  assert.equal(app.messages.error.mock.callCount(), 1)
  assert.deepEqual(
    structuredClone(app.messages.error.mock.calls[0].arguments),
    ['检测服务不可用'],
  )
})

test('首次选定对话模型自动保存，不要求重检未更改的部署默认', async context => {
  const connections = baseConnections()
  connections[0].models.find(model => model.id === 'rerank-ok-a')!.check = structuredClone(failed)
  const app = usageFixture(context, { connections, policy: policyWith(undefined, 0, 'builtin') })
  await settle()
  const change = usageSelectVNodes(app.host, app.vm)[0].props?.onChange as (id: string) => void
  change('chat-failed')
  change('chat-ok-a')
  assert.equal(app.put.mock.callCount(), 0)
  change('chat-ok-b')
  change('managed-chat')
  await settle()
  assert.equal(app.put.mock.callCount(), 1)
  assert.equal(app.put.mock.calls[0].arguments[0], policyPath)
  assert.deepEqual(structuredClone(app.put.mock.calls[0].arguments[1]), {
    revision: 0,
    defaults: { text: 'chat-ok-b', embedding: 'embed-old', rerank: 'rerank-ok-a' },
  })
  assert.equal(app.vm.dirty, false)
  assert.equal(app.messages.success.mock.callCount(), 1)
  assert.equal(
    app.messages.success.mock.calls[0].arguments[0],
    i18n.global.t('bankAdmin.modelService.usageSlots.noticeSaved'),
  )
  assert.equal(app.messages.error.mock.callCount(), 0)
  assert.equal(app.refresh.mock.callCount(), 1)
})

test('自建网关和重排都可直接生效，保存失败后不隐式重放草稿', async context => {
  const app = usageFixture(context)
  await settle()
  app.vm.selectDefault('text', 'managed-chat')
  await settle()
  assert.equal(app.put.mock.calls[0].arguments[1].defaults.text, 'managed-chat')
  app.vm.selectDefault('rerank', 'rerank-ok-b')
  await settle()
  assert.deepEqual(structuredClone(app.put.mock.calls[1].arguments[1]), {
    revision: 5, defaults: { text: 'managed-chat', embedding: 'embed-old', rerank: 'rerank-ok-b' },
  })
  app.put.mock.mockImplementationOnce(async () => { throw new Error('保存失败') })
  app.vm.selectDefault('text', 'chat-ok-a')
  await settle()
  assert.equal(app.vm.dirty, true)
  app.vm.selectDefault('rerank', 'rerank-ok-a')
  app.vm.selectDefault('embedding', 'embed-new')
  await settle()
  assert.equal(app.put.mock.callCount(), 3)
  app.vm.undoChanges()
  assert.equal(app.vm.draft.text, 'managed-chat')
  assert.equal(app.vm.dirty, false)
})

test('revision 冲突阻断再次保存，重新加载采用新 revision 且保留草稿', async context => {
  const app = usageFixture(context)
  await settle()
  app.vm.onSelectChange('text', 'chat-ok-b')
  app.vm.onSelectChange('rerank', 'rerank-ok-b')
  await flush()
  app.vm.saveDefaults()
  await settle()
  assert.equal(app.put.mock.callCount(), 1)
  assert.equal(app.state.policy.revision, 5)

  app.vm.onSelectChange('text', 'chat-ok-a')
  await settle()
  app.put.mock.mockImplementationOnce(async () => { throw { status: 409, message: 'conflict' } })
  app.vm.saveDefaults()
  await settle()
  assert.equal(app.put.mock.callCount(), 2)
  assert.equal(app.vm.conflict, true)
  assert.match(app.vm.error, /其他管理员/)
  assert.equal(app.messages.error.mock.callCount(), 0)
  assert.equal(app.messages.success.mock.callCount(), 1)
  assert.equal(app.vm.draft.text, 'chat-ok-a')
  assert.equal(app.vm.canSave, false)
  app.vm.saveDefaults()
  await settle()
  assert.equal(app.put.mock.callCount(), 2)

  app.state.policy = policyWith({ text: 'chat-ok-b', embedding: 'embed-old', rerank: 'rerank-ok-b' }, 6)
  await app.vm.loadPolicy()
  await settle()
  assert.equal(app.vm.conflict, false)
  assert.equal(app.vm.draft.text, 'chat-ok-a')
  assert.equal(app.vm.canSave, true)
  app.vm.saveDefaults()
  await settle()
  assert.equal(app.put.mock.callCount(), 3)
  assert.deepEqual(structuredClone(app.put.mock.calls[2].arguments[1]), {
    revision: 6,
    defaults: { text: 'chat-ok-a', embedding: 'embed-old', rerank: 'rerank-ok-b' },
  })
  assert.equal(app.refresh.mock.callCount(), 2)
})

test('普通保存失败使用 MessagePlugin.error，向量弹窗失败保留弹窗内错误', async context => {
  const app = usageFixture(context)
  await settle()
  app.vm.onSelectChange('text', 'chat-ok-b')
  await flush()
  app.put.mock.mockImplementationOnce(async () => { throw { status: 500, message: '网关超时' } })
  app.vm.saveDefaults()
  await settle()
  assert.equal(app.messages.error.mock.callCount(), 1)
  assert.deepEqual(structuredClone(app.messages.error.mock.calls[0].arguments), ['网关超时'])
  assert.equal(app.messages.success.mock.callCount(), 0)
  assert.equal(app.vm.error, '')
  assert.equal(app.vm.conflict, false)
  assert.equal(app.vm.draft.text, 'chat-ok-b')
  assert.equal(app.vm.canSave, true)

  app.vm.openEmbeddingSwitch()
  await flush()
  app.put.mock.mockImplementationOnce(async () => { throw { status: 500, message: '向量保存失败' } })
  app.vm.confirmEmbeddingSwitch('embed-new')
  await settle()
  assert.equal(app.messages.error.mock.callCount(), 1)
  assert.equal(app.messages.success.mock.callCount(), 0)
  assert.equal(app.vm.switchError, '向量保存失败')
  assert.equal(app.vm.switchOpen, true)
  assert.equal(app.vm.error, '')

  app.put.mock.mockImplementationOnce(async (_url: string, body: SaveModelPolicyInput) => ({
    success: true,
    data: policyWith({ ...app.state.policy.defaults, ...body.defaults }, body.revision + 1),
  }))
  app.vm.confirmEmbeddingSwitch('embed-new')
  await settle()
  assert.equal(app.vm.switchOpen, false)
  assert.equal(app.vm.switchError, '')
  assert.equal(app.messages.success.mock.callCount(), 1)
  assert.match(app.messages.success.mock.calls[0].arguments[0], /向量新/)
  assert.equal(app.messages.error.mock.callCount(), 1)
})

test('向量切换取消零修改，确认只保存向量并保留文本和重排草稿', async context => {
  const app = usageFixture(context)
  await settle()
  app.vm.onSelectChange('text', 'chat-ok-b')
  app.vm.onSelectChange('rerank', 'rerank-ok-b')
  await flush()
  app.vm.openEmbeddingSwitch()
  await flush()
  assert.equal(app.vm.switchOpen, true)
  assert.equal(app.vm.switchFrom.id, 'embed-old')
  assert.deepEqual(
    structuredClone(app.vm.switchOptions.map((option: { id: string }) => option.id)),
    ['embed-new', 'managed-embed'],
  )

  app.vm.setSwitchOpen(false)
  await flush()
  assert.equal(app.vm.switchOpen, false)
  assert.equal(app.vm.embeddingSavedId, 'embed-old')
  assert.equal(app.vm.draft.text, 'chat-ok-b')
  assert.equal(app.vm.draft.rerank, 'rerank-ok-b')
  assert.equal(app.put.mock.callCount(), 0)

  app.vm.openEmbeddingSwitch()
  await flush()
  let finishSave!: (value: Reply<ModelPolicy>) => void
  app.put.mock.mockImplementationOnce(() =>
    new Promise<Reply<ModelPolicy>>(resolve => { finishSave = resolve }))
  app.vm.confirmEmbeddingSwitch('embed-new')
  await flush()
  assert.equal(app.put.mock.callCount(), 1)
  const body = structuredClone(app.put.mock.calls[0].arguments[1])
  assert.deepEqual(body, {
    revision: 4,
    defaults: { text: 'chat-ok-a', embedding: 'embed-new', rerank: 'rerank-ok-a' },
    embedding_change: { from: 'embed-old', to: 'embed-new', acknowledged: true },
  })
  assert.equal(JSON.stringify(body).includes('chat-ok-b'), false)
  finishSave({
    success: true,
    data: policyWith({ text: 'chat-ok-a', embedding: 'embed-new', rerank: 'rerank-ok-a' }, 5),
  })
  await settle()
  assert.equal(app.vm.switchOpen, false)
  assert.equal(app.vm.policy.defaults.embedding, 'embed-new')
  assert.equal(app.vm.draft.text, 'chat-ok-b')
  assert.equal(app.vm.draft.rerank, 'rerank-ok-b')
  assert.equal(app.vm.dirty, true)
  assert.equal(app.vm.canSave, true)
  assert.equal(app.messages.success.mock.callCount(), 1)
  assert.match(app.messages.success.mock.calls[0].arguments[0], /向量新/)
  assert.match(app.messages.success.mock.calls[0].arguments[0], /其他未保存草稿已保留/)
  assert.equal(app.messages.error.mock.callCount(), 0)
  assert.equal(app.refresh.mock.callCount(), 1)
})

test('向量弹窗在清单加载、失败或不完整时阻止确认，重试完成后再要求勾选和同名', async context => {
  const host = fixture(context)
  let rejectUsage!: (reason?: unknown) => void
  const get = context.mock.fn((_url: string, _config?: RequestConfig): Promise<Reply<ModelUsageDetail>> =>
    new Promise<Reply<ModelUsageDetail>>((_resolve, reject) => { rejectUsage = reject }))
  const api = host.evaluate(apiSource, {
    '@/utils/request': {
      get, post: context.mock.fn(), put: context.mock.fn(), patch: context.mock.fn(), del: context.mock.fn(),
    },
  })
  const confirms = context.mock.fn((_id: string) => {})
  const updates = context.mock.fn((_visible: boolean) => {})
  const mounted = host.component(dialogFile, {
    'vue-i18n': i18nDependency,
    '@/api/bankModelService': api,
  }, {
    visible: true,
    fromModel: {
      id: 'embed-old', name: 'bge-old', displayName: '向量旧', dimension: 1024,
      provider: 'deepseek', connectionName: '行内网关',
    },
    options: [
      {
        id: 'embed-new', name: 'bge-new', displayName: '向量新', dimension: 768,
        provider: 'deepseek', connectionName: '行内网关', check: passed,
      },
      {
        id: 'embed-other', name: 'bge-other', displayName: '向量备选', dimension: 1024,
        provider: 'deepseek', connectionName: '行内网关', check: passed,
      },
    ],
    busy: false,
    saveError: '',
    onConfirm: confirms,
    'onUpdate:visible': updates,
  })
  const vm = mounted.vm
  await flush()
  assert.equal(get.mock.calls[0].arguments[0], '/api/v1/bank/space/admin/models/embed-old/usage')
  assert.equal(vm.usageLoading, true)
  assert.equal(vm.usageReady, false)
  vm.targetId = 'embed-new'
  await flush()
  vm.acknowledged = true
  vm.confirmName = '向量新'
  await flush()
  assert.equal(vm.canConfirm, false)
  vm.submit()
  assert.equal(confirms.mock.callCount(), 0)

  rejectUsage(new Error('network'))
  await settle()
  assert.equal(vm.usageFailed, true)
  assert.equal(vm.usageReady, false)
  get.mock.mockImplementationOnce(async (): Promise<Reply<ModelUsageDetail>> => ({
    success: true,
    data: {
      libraries: [{ id: 'kb-1', name: '旧库甲', space: 'personal', documents: 3, dimension: 1024 }],
      total: 3,
      default_for: ['embedding'],
    },
  }))
  await vm.loadUsage()
  await flush()
  assert.equal(get.mock.callCount(), 2)
  assert.equal(vm.usageIncomplete, true)
  assert.equal(vm.usageReady, false)
  assert.equal(vm.canConfirm, false)
  vm.submit()
  assert.equal(confirms.mock.callCount(), 0)

  get.mock.mockImplementationOnce(async (): Promise<Reply<ModelUsageDetail>> => ({
    success: true,
    data: {
      libraries: [
        { id: 'kb-1', name: '制度库', space: 'personal', documents: 12, dimension: 1024 },
        { id: 'kb-2', name: '信贷手册', space: 'department', documents: 7, dimension: 1024 },
        { id: 'kb-3', name: '共享资料', space: 'plaza', documents: 5 },
      ],
      total: 3,
      default_for: ['embedding'],
    },
  }))
  await vm.loadUsage()
  await flush()
  assert.equal(get.mock.callCount(), 3)
  assert.equal(vm.usageComplete, true)
  assert.equal(vm.usageReady, true)
  assert.equal(vm.usageTotal, 3)
  assert.equal(vm.libraries.length, 3)
  assert.deepEqual(
    ['personal', 'department', 'plaza'].map(vm.spaceLabel),
    ['个人知识库', '部门知识库', '共享知识广场'],
  )
  vm.acknowledged = false
  await flush()
  assert.equal(vm.canConfirm, false)
  vm.acknowledged = true
  vm.confirmName = '向量新2'
  await flush()
  assert.equal(vm.canConfirm, false)
  vm.confirmName = '向量新 '
  await flush()
  assert.equal(vm.canConfirm, true)
  vm.submit()
  await flush()
  assert.equal(confirms.mock.callCount(), 1)
  assert.deepEqual(structuredClone(confirms.mock.calls[0].arguments), ['embed-new'])

  vm.targetId = 'embed-other'
  await flush()
  assert.equal(vm.acknowledged, false)
  assert.equal(vm.confirmName, '')
  assert.equal(vm.canConfirm, false)
  const usageCalls = get.mock.callCount()
  vm.requestClose()
  await flush()
  assert.equal(get.mock.callCount(), usageCalls)
  assert.deepEqual(structuredClone(updates.mock.calls[0].arguments), [false])
  assert.equal(confirms.mock.callCount(), 1)

  const busyConfirms = context.mock.fn()
  const busyUpdates = context.mock.fn()
  const busy = host.component(dialogFile, {
    'vue-i18n': i18nDependency,
    '@/api/bankModelService': api,
  }, {
    visible: true,
    fromModel: { id: 'embed-old', name: 'bge-old', displayName: '向量旧', connectionName: '行内网关' },
    options: [],
    busy: true,
    saveError: '',
    onConfirm: busyConfirms,
    'onUpdate:visible': busyUpdates,
  })
  await flush()
  assert.equal(busy.vm.canConfirm, false)
  busy.vm.requestClose()
  assert.equal(busyConfirms.mock.callCount(), 0)
  assert.equal(busyUpdates.mock.callCount(), 0)
})

test('连接刷新时丢弃迟到的旧策略响应', async context => {
  const app = usageFixture(context)
  await settle()
  let finishOld!: (value: Reply<ModelPolicy>) => void
  let finishNew!: (value: Reply<ModelPolicy>) => void
  app.get.mock.mockImplementationOnce(() =>
    new Promise<Reply<ModelPolicy>>(resolve => { finishOld = resolve }))
  const first = baseConnections()
  first[0].display_name = '行内网关一'
  app.setConnections(first)
  await flush()
  app.get.mock.mockImplementationOnce(() =>
    new Promise<Reply<ModelPolicy>>(resolve => { finishNew = resolve }))
  const second = baseConnections()
  second[0].display_name = '行内网关二'
  app.setConnections(second)
  await flush()
  const refreshSignal = app.get.mock.calls[1]?.arguments[1]?.signal
  assert.ok(refreshSignal)
  assert.equal(refreshSignal.aborted, true)

  finishNew({ success: true, data: structuredClone(policyWith({ text: 'chat-ok-b', embedding: 'embed-old', rerank: 'rerank-ok-b' }, 8)) })
  await settle()
  assert.equal(app.vm.draft.text, 'chat-ok-b')
  finishOld({ success: true, data: structuredClone(policyWith(undefined, 7)) })
  await settle()
  assert.equal(app.vm.policy.revision, 8)
  assert.equal(app.vm.draft.text, 'chat-ok-b')
  assert.equal(app.vm.draft.rerank, 'rerank-ok-b')
  assert.equal(app.vm.error, '')
})
