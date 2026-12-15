import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileScript, compileTemplate, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import * as candidates from './bankModelCandidates.ts'

const admin = '/api/v1/bank/space/admin'
const first = { base_url: 'https://gateway.example/a', models_url: 'https://gateway.example/a/models' }
const second = { base_url: 'https://gateway.example/b', models_url: 'https://gateway.example/b/models' }
const file = new URL('./BankModelDiscovery.vue', import.meta.url)
const source = readFileSync(file, 'utf8')
const { descriptor } = parse(source, { filename: file.pathname })
const script = compileScript(descriptor, { id: 'discovery' })
const template = compileTemplate({ source: descriptor.template!.content, filename: file.pathname, id: 'discovery' })
const secret = 'one-time-private-value'
const names = ['chat-one', 'vector-one', 'rank-one', 'skip-me']

async function drawer(context: TestContext, options: {
  gateways?: typeof first[]
  existing?: object[]
  models?: string[]
} = {}) {
  const host = fixture(context)
  const get = context.mock.fn(async (_url: string) => ({ success: true, data: options.gateways ?? [first, second] }))
  const post = context.mock.fn(async (url: string, _body: any, _config: any): Promise<any> =>
    url === `${admin}/model-discovery`
      ? { success: true, data: { models: options.models ?? names } }
      : { success: true, data: { ok: true, dimension: 1024 } })
  const createModel = context.mock.fn(async (body: any) => ({ id: `new-${body.name}` }))
  const onCompleted = context.mock.fn()
  const onClose = context.mock.fn()
  const onRelease = context.mock.fn((_items: candidates.BankCandidate[]) => {})
  const { default: component } = host.evaluate(`import { URL } from 'url'\n${script.content}`, {
    vue, url: { URL }, '@/api/model': { createModel }, '@/utils/request': { get, post },
    './bankModelCandidates': candidates,
    '@/components/settings/SettingDrawer.vue': {}, '@/components/BankModelIcon.vue': { default: () => vue.h('svg') },
  })
  const mounted = host.mount(component, { existing: options.existing ?? [], onClose, onCompleted, onRelease })
  const vm = mounted.vm.$.setupState
  const render = host.evaluate(template.code, { vue }).render
  const html = () => {
    const app = vue.createSSRApp({ render: () => render(vm, []) })
    app.component('BankModelIcon', () => vue.h('svg'))
    app.component('SettingDrawer', { setup: (_props: unknown, { slots }: vue.SetupContext) => () => vue.h('aside', [
      slots.default?.(), slots['footer-extra']?.(), slots['footer-right']?.(),
    ]) })
    return renderToString(app)
  }
  function enterKey(value = secret) {
    vm.keyInput = { value }
    vm.keyEntered = true
  }
  function discover(gateway = first) {
    vm.selectedGateway = gateway.base_url
    vm.pathConfirmed = true
    enterKey()
    return vm.discover()
  }
  async function probe() {
    vm.consent = true
    await vm.probe()
  }
  await flush()
  return { vm, get, post, createModel, enterKey, discover, probe, html, onCompleted, onClose, onRelease, unmount: mounted.close }
}

test('只有系统管理员可打开发现抽屉，页面不再挂载原生编辑器，导入结束刷新', () => {
  const parent = readFileSync(new URL('./ModelSettings.vue', import.meta.url), 'utf8')
  assert.match(parent, /v-if="authStore\.isSystemAdmin" id="model-discovery-open"/)
  assert.match(parent, /<BankModelDiscovery v-if="authStore\.isSystemAdmin && showDiscovery"[\s\S]*?@completed="loadModels"/)
  assert.match(parent, /data-guide="settings-add-model"[\s\S]*?@click="openDiscovery\(\)"/)
  assert.doesNotMatch(parent, /@manual=|<ModelEditorDialog|<ModelDebugDrawer|openAddDialog|docsUrl/)
  assert.doesNotMatch(source, /copyModel|updateModel|model-policy|localStorage|sessionStorage|console\.|v-html/)
  assert.doesNotMatch(source, /KXZ_MODEL_DISCOVERY_GATEWAYS|原生编辑器|部署人员登记|目录配置/)
})

test('填写服务地址即出现密钥输入并按该地址获取，切换或改成无效地址均清空', async context => {
  const { vm, get, post, enterKey, html, onClose } = await drawer(context)
  assert.equal(get.mock.calls[0].arguments[0], `${admin}/gateways`)
  assert.doesNotMatch(await html(), /id="discovery-key"/)
  vm.selectedGateway = 'https://team.example/v1/'
  assert.equal(vm.pathConfirmed, true)
  const preview = await html()
  assert.ok(preview.includes('https://team.example/v1/models'))
  assert.match(preview, /id="discovery-key"[^>]*type="password"/)
  enterKey()
  await vm.discover()
  assert.equal(vm.keyInput.value, '')
  assert.deepEqual(structuredClone(post.mock.calls[0].arguments[1]), {
    base_url: 'https://team.example/v1', models_url: 'https://team.example/v1/models', api_key: secret,
  })
  assert.equal(vm.candidates.length, names.length)
  vm.selectedGateway = first.base_url
  assert.equal(vm.candidates.length, 0)
  assert.equal(vm.pathConfirmed, true)
  enterKey()
  vm.selectedGateway = 'https://admin:unsafe@team.example/v1?key=unsafe'
  assert.equal(vm.pathConfirmed, false)
  assert.equal(vm.keyInput.value, '')
  assert.doesNotMatch(await html(), /id="discovery-key"/)
  for (const invalid of ['https://team.example/v1/models', 'ftp://team.example/v1', 'team.example/v1']) {
    vm.selectedGateway = invalid
    assert.equal(vm.gateway, undefined, invalid)
  }
  enterKey()
  await vm.discover()
  assert.equal(post.mock.callCount(), 1)
  vm.selectedGateway = second.base_url
  enterKey()
  vm.close()
  assert.equal(onClose.mock.callCount(), 1)
  assert.equal(vm.keyInput.value, '')
})

test('部署限定已登记连接时，手填地址不出现密钥输入，常用连接仍可用', async context => {
  const { vm, get, html, enterKey } = await drawer(context)
  get.mock.mockImplementationOnce(async () => ({ success: true, data: [first], approved_only: true }))
  await vm.loadGateways()
  vm.selectedGateway = 'https://team.example/v1'
  assert.equal(vm.gateway, undefined)
  assert.match(await html(), /仅允许已登记的连接/)
  assert.doesNotMatch(await html(), /id="discovery-key"/)
  vm.selectedGateway = first.base_url
  assert.equal(vm.pathConfirmed, true)
  enterKey()
  get.mock.mockImplementationOnce(async () => { throw new Error('offline') })
  await vm.loadGateways()
  assert.equal(vm.keyInput.value, '')
  assert.doesNotMatch(await html(), /KXZ_MODEL_DISCOVERY_GATEWAYS|部署人员登记/)
})

test('名单异常条目不作为常用连接，空列表、重复名称和回显密钥的条目安全处理', async context => {
  const options = { gateways: [{ ...first, models_url: second.models_url }], models: [] as string[] }
  const { vm, discover, html, createModel } = await drawer(context, options)
  assert.equal(vm.gateways.length, 0)
  assert.doesNotMatch(await html(), /id="discovery-gateway"/)
  options.gateways.splice(0)
  options.gateways.push(first)
  await vm.loadGateways()
  assert.match(await html(), /id="discovery-gateway"/)
  await discover()
  assert.match(vm.message, /未返回可导入/)
  options.models.push('chat-one', 'chat-one', '', `echo-${secret}`, 'bad\nid')
  await discover()
  assert.deepEqual(Array.from(vm.candidates, (row: any) => row.name), ['chat-one'])
  assert.doesNotMatch(await html(), new RegExp(secret))
  assert.equal(vm.selection.length, 0)
  assert.equal(createModel.mock.callCount(), 0)
})

test('固定认证、重定向和接口错误精确匹配，未知消息一律不回显', async context => {
  const { vm, post, discover, html } = await drawer(context)
  for (const [status, message, expected] of [
    [400, '网关认证失败，请检查 API Key 和访问权限', /网关认证失败/],
    [401, secret, /网关认证失败/],
    [502, '网关要求重定向，请配置最终地址', /重定向.*最终地址/],
    [502, '网关未提供该模型列表接口，请核对地址前缀', /列表接口.*地址前缀/],
    [502, `网关要求重定向，请配置最终地址${secret}`, /暂时无法获取模型列表/],
    [400, `网关认证失败，请检查 API Key 和访问权限${secret}`, /未通过校验/],
    [429, secret, /频繁/],
    [504, secret, /超时/],
    [500, secret, /未能获取/],
  ] as const) {
    post.mock.mockImplementationOnce(async () => { throw { $httpStatus: status, message } })
    await discover()
    assert.match(vm.message, expected)
    assert.doesNotMatch(await html(), new RegExp(secret))
    assert.equal(vm.keyInput.value, '')
    assert.equal(vm.candidates.length, 0)
  }
})

test('发现会话超时后清除本次凭据、候选与确认', async context => {
  const { vm, discover, createModel } = await drawer(context)
  await discover()
  Object.assign(vm.candidates[0], { selected: true, type: 'KnowledgeQA' })
  vm.confirmed = true
  context.mock.timers.tick(600_000)
  assert.equal(vm.keyEntered, false)
  assert.match(vm.message, /已超时/)
  assert.equal(vm.candidates.length, 0)
  assert.equal(vm.confirmed, false)
  await vm.importSelected()
  assert.equal(createModel.mock.callCount(), 0)
})

test('批量保存途中超时，停止发送后续项并保留已提交项的检测结果', async context => {
  const { vm, discover, probe, createModel, html } = await drawer(context)
  await discover()
  for (const row of vm.candidates) Object.assign(row, { selected: true, type: 'KnowledgeQA' })
  await probe()
  vm.destination = 'workspace'
  vm.confirmed = true
  const pending = vm.importSelected()
  context.mock.timers.tick(600_000)
  await pending
  assert.equal(createModel.mock.callCount(), 1)
  assert.equal(vm.passed, 1)
  assert.equal(vm.candidates[1].result, 'expired')
  assert.match(await html(), /未保存，本次密钥已超时/)
})

test('同地址同用途的私有模型不重复创建，切换用途或调整维度后必须重新确认', async context => {
  const existing = [{
    name: 'chat-one', type: 'KnowledgeQA', source: 'remote', parameters: { base_url: first.base_url + '/', api_key: 'stored' },
  }]
  const { vm, discover, createModel, probe } = await drawer(context, { existing })
  await discover()
  const row = vm.candidates[0]
  row.selected = true
  assert.equal(vm.ready, false)
  row.type = 'KnowledgeQA'
  assert.match(vm.issue(row), /已有/)
  assert.equal(vm.ready, false)
  row.type = 'Embedding'
  for (const dimension of ['', 127, 128.5, 4097]) {
    row.dimension = dimension
    assert.equal(vm.ready, false)
  }
  row.dimension = 1024
  assert.equal(vm.ready, false)
  await probe()
  assert.equal(vm.ready, true)
  vm.confirmed = true
  row.dimension = 4096
  assert.equal(vm.confirmed, false)
  vm.confirmed = true
  row.type = 'Rerank'
  assert.equal(vm.confirmed, false)
  vm.confirmed = true
  vm.candidates[1].selected = true
  assert.equal(vm.confirmed, false)
  await vm.importSelected()
  assert.equal(createModel.mock.callCount(), 0)
  await discover(second)
  Object.assign(vm.candidates[0], { selected: true, type: 'KnowledgeQA' })
  await probe()
  vm.destination = 'workspace'
  vm.confirmed = true
  await vm.importSelected()
  const body = createModel.mock.calls[0].arguments[0]
  assert.equal(body.parameters.api_key, secret)
  assert.equal(body.parameters.base_url, second.base_url)
  assert.match(body.display_name, /gateway\.example\/b/)
})

test('导入仅发送明确勾选项，每项使用新 ID 检测，保存或检测失败均不阻断其余项', async context => {
  const { vm, post, createModel, discover, onCompleted, html, probe } = await drawer(context, {
    models: [...names, 'failing-check', 'failed-create'],
  })
  await discover()
  const types = ['KnowledgeQA', 'Embedding', 'Rerank', '', 'Rerank', 'KnowledgeQA']
  vm.candidates.forEach((row: any, index: number) => {
    Object.assign(row, { selected: !!types[index], type: types[index], dimension: 1024 })
  })
  await probe()
  const beforeSave = post.mock.callCount()
  const order: string[] = []
  createModel.mock.mockImplementation(async body => {
    order.push(body.name)
    if (body.name === 'rank-one' || body.name === 'failed-create') throw new Error(secret)
    return { id: `new-${body.name}` }
  })
  post.mock.mockImplementation(async (url, body) => {
    order.push(body.id)
    if (body.id === 'new-failing-check') throw { message: secret }
    return { success: true, data: { ok: body.id === 'new-chat-one' } }
  })
  await vm.importSelected()
  assert.equal(createModel.mock.callCount(), 0)
  vm.destination = 'workspace'
  vm.confirmed = true
  const pending = vm.importSelected()
  await vm.importSelected()
  await pending
  assert.deepEqual(order, ['chat-one', 'new-chat-one', 'vector-one', 'new-vector-one', 'rank-one', 'failing-check', 'new-failing-check', 'failed-create'])
  assert.deepEqual(Array.from(vm.candidates, (row: any) => row.result), ['passed', 'failed', 'unsaved', '', 'unknown', 'unsaved'])
  assert.equal(onCompleted.mock.callCount(), 1)
  assert.equal(vm.saved, 3)
  assert.equal(vm.passed, 1)
  const requests = createModel.mock.calls.map(call => call.arguments[0])
  assert.deepEqual(structuredClone(requests[1]), {
    name: 'vector-one', display_name: 'vector-one · gateway.example/a', type: 'Embedding', source: 'remote',
    parameters: { provider: 'generic', base_url: first.base_url, api_key: secret,
      embedding_parameters: { dimension: 1024, truncate_prompt_tokens: 0, supports_dimension_override: false } },
  })
  for (const body of requests) {
    assert.equal(body.parameters.api_key, secret)
    assert.equal(body.is_builtin, undefined)
    assert.equal(body.is_default, undefined)
    if (body.type !== 'Embedding') assert.equal(body.parameters.embedding_parameters, undefined)
  }
  for (const call of post.mock.calls.slice(beforeSave)) {
    assert.equal(call.arguments[0], `${admin}/model-check`)
    assert.deepEqual(Object.keys(call.arguments[1]), ['id'])
  }
  const result = await html()
  assert.match(result, /检测通过.*检测未通过.*保存未确认.*检测请求失败/s)
  assert.doesNotMatch(result, new RegExp(secret))
  await vm.importSelected()
  assert.equal(createModel.mock.callCount(), 5)
})

test('网关切换丢弃迟到的发现结果，卸载后不再发送下一条密钥或检测请求', async context => {
  const { vm, post, createModel, discover, unmount, onCompleted, probe } = await drawer(context)
  const stale = discover()
  vm.selectedGateway = second.base_url
  await stale
  assert.equal(post.mock.calls[0].arguments[2].signal.aborted, true)
  assert.equal(vm.candidates.length, 0)
  await discover(second)
  for (const row of vm.candidates) Object.assign(row, { selected: true, type: 'KnowledgeQA' })
  await probe()
  const count = post.mock.callCount()
  vm.destination = 'workspace'
  vm.confirmed = true
  const pending = vm.importSelected()
  unmount()
  await pending
  assert.equal(createModel.mock.callCount(), 1)
  assert.equal(post.mock.callCount(), count)
  assert.equal(onCompleted.mock.callCount(), 0)
})

test('目录与明确声明一致才预填，命名提示不会自动选中或改用途', () => {
  const vendor = {
    value: 'openai', label: 'OpenAI', description: '', defaultUrls: {}, modelTypes: ['chat', 'embedding'],
    models: [{ id: 'standard', type: 'embedding', name: '标准', dimension: 1024 }],
  }
  const vector = candidates.draftCandidate('standard', '在线', vendor, 'embedding')
  assert.equal(vector.type, 'Embedding')
  assert.equal(vector.dimension, 1024)
  assert.equal(vector.selected, false)
  assert.equal(candidates.draftCandidate('standard', '在线', vendor, 'chat').type, '')
  assert.equal(candidates.draftCandidate('unknown-embedding', '在线', vendor).type, '')
  assert.equal(candidates.draftCandidate('unknown', '在线', vendor, 'rerank').type, '')
  assert.equal(candidates.draftCandidate('unknown', '在线', vendor, 'rerank').unsupported, true)
  assert.equal(candidates.draftCandidate('unknown', '在线', vendor).unsupported, false)
  assert.equal(candidates.validCandidateID('vendor/name-v2'), true)
  assert.equal(candidates.validCandidateID('https://example.org/id'), false)
})

test('全行清单仅传实测规格，不复制私有模型或凭据，不改变默认', async context => {
  const existing = [{
    id: 'personal', name: 'vector-one', type: 'Embedding', source: 'remote', is_builtin: false,
    parameters: { provider: 'generic', base_url: first.base_url, api_key: 'stored', embedding_parameters: { dimension: 1024 } },
  }]
  const { vm, discover, probe, createModel, onRelease, onClose, html, post } = await drawer(context, { existing })
  await discover()
  Object.assign(vm.candidates[1], { type: 'Embedding', selected: true })
  vm.destination = 'bank'
  vm.configureBank()
  assert.equal(onRelease.mock.callCount(), 0)
  await probe()
  assert.equal(vm.destination, '')
  vm.destination = 'workspace'
  assert.equal(vm.ready, false)
  vm.confirmed = true
  vm.destination = 'bank'
  assert.equal(vm.confirmed, false)
  assert.match(await html(), /0 项已内置，1 项需部署/)
  await vm.importSelected()
  vm.configureBank()
  assert.deepEqual(Array.from(onRelease.mock.calls[0].arguments[0], item => ({ ...item })), [
    { name: 'vector-one', type: 'Embedding', provider: 'generic', base: first.base_url, dimension: 1024 },
  ])
  assert.equal(vm.keyInput.value, '')
  assert.equal(vm.candidates.length, 0)
  assert.equal(onClose.mock.callCount(), 1)
  assert.equal(createModel.mock.callCount(), 0)
  assert.equal(post.mock.callCount(), 2)
})

test('保存前单独确认推理地址，向量实测后回填，失败和切换厂商均不沿用检测', async context => {
  const { vm, discover, probe, post, createModel } = await drawer(context)
  await discover()
  const row = vm.candidates[1]
  Object.assign(row, { selected: true, type: 'Embedding' })
  await vm.probe()
  assert.equal(post.mock.callCount(), 1)
  await probe()
  const call = post.mock.calls[1].arguments
  assert.equal(call[0], `${admin}/model-candidate-check`)
  assert.equal(call[1].target_url, first.base_url + '/embeddings')
  assert.equal(row.dimension, 1024)
  assert.equal(vm.ready, true)
  row.dimension = 768
  await probe()
  assert.match(row.error, /实测 1024 维/)
  assert.equal(vm.ready, false)
  vm.changeProvider('anthropic')
  assert.equal(vm.pathConfirmed, false)
  assert.equal(vm.candidates.length, 0)
  assert.equal(createModel.mock.callCount(), 0)
})
