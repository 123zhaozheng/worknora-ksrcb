import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileScript, compileTemplate, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

const path = '/api/v1/bank/space/admin/retrieval'
const policyPath = '/api/v1/bank/space/admin/model-policy'
const initial = { mode: 'hybrid', recall: 10, rerank: true, top_k: 10, threshold: 0.2 }
const original = { revision: 7, mode: 'keyword', recall: 45, rerank: false, top_k: 4, threshold: 0 }
const file = new URL('./RetrievalSettings.vue', import.meta.url)
const { descriptor } = parse(readFileSync(file, 'utf8'), { filename: file.pathname })
const script = compileScript(descriptor, { id: 'retrieval' })
const template = compileTemplate({ source: descriptor.template!.content, filename: file.pathname, id: 'retrieval' })

async function settings(context: TestContext, options: { failModels?: boolean; failLoad?: boolean } = {}) {
  const host = fixture(context)
  const policy = { defaults: { rerank: 'rank', embedding: 'vector' } }
  const get = context.mock.fn(async (url: string) => {
    if (url === policyPath) return { success: !options.failModels, data: policy }
    assert.equal(url, path)
    return { success: !options.failLoad, data: { ...original, extra: 'private' } }
  })
  const put = context.mock.fn(async (_url: string, body: typeof original) => ({
    success: true, data: { ...body, revision: body.revision + 1 },
  }))
  const listModels = context.mock.fn(async () => [
    { type: 'Rerank', id: 'private', is_builtin: false, is_default: true, name: '工作区覆盖', parameters: {} },
    { type: 'Rerank', id: 'rank', is_builtin: true, name: '重排甲', status: 'active', parameters: { api_key: 'secret' } },
    { type: 'Embedding', id: 'vector', is_builtin: true, name: '向量乙', status: 'active',
      parameters: { embedding_parameters: { dimension: 1024 }, base_url: 'https://internal.example' } },
  ])
  const success = context.mock.fn()
  let dialog: any
  const bankModels = host.evaluate(readFileSync(new URL('./bankModelPolicy.ts', import.meta.url), 'utf8'), {
    vue, '@/utils/request': { get, put },
  })
  const component = host.evaluate(script.content, {
    vue, '@/utils/request': { get, put }, '@/api/model': { listModels }, './bankModelPolicy': bankModels,
    'tdesign-vue-next': {
      MessagePlugin: { success },
      DialogPlugin: { confirm: (options: any) => { dialog = options; return { destroy() {} } } },
    },
  }).default
  const mounted = host.mount(component)
  const vm = mounted.vm.$.setupState
  await flush()
  const render = host.evaluate(template.code, { vue }).render
  const html = () => renderToString(vue.createSSRApp({ render: () => render(vm, []) }).component('KxzIcon', () => null))
  return { vm, get, put, success, policy, html, close: mounted.close, dialog: () => dialog }
}

test('读取服务器版本，撤销和恢复初始值只改草稿，手动保存只发送约定字段', async context => {
  const { vm, get, put, success } = await settings(context)
  assert.deepEqual(get.mock.calls.map(call => call.arguments[0]), [path, policyPath])
  assert.equal(vm.draft.threshold, 0)
  await vm.save()
  vm.restore()
  assert.deepEqual({ ...vm.draft }, initial)
  assert.equal(vm.dirty, true)
  vm.reset()
  assert.equal(vm.draft.threshold, 0)
  assert.equal(vm.dirty, false)
  assert.equal(put.mock.callCount(), 0)
  vm.restore()
  const saving = vm.save()
  assert.equal(vm.confirmLeave(), false)
  await vm.save()
  await saving
  assert.equal(put.mock.callCount(), 1)
  assert.deepEqual(structuredClone(put.mock.calls[0].arguments), [path, { revision: 7, ...initial }])
  assert.equal(vm.dirty, false)
  assert.equal(success.mock.callCount(), 1)
  Object.assign(vm.draft, { mode: 'vector', threshold: 0, top_k: 1, recall: 100 })
  await vm.save()
  assert.deepEqual(structuredClone(put.mock.calls[1].arguments), [path, {
    revision: 8, mode: 'vector', threshold: 0, top_k: 1, recall: 100, rerank: true,
  }])
})

test('范围外、非整数和空值不可保存，阈值允许 0 到 1 的小数', async context => {
  const { vm, put } = await settings(context)
  for (const [key, values] of Object.entries({
    recall: [9, 101, 10.5, ''], top_k: [0, 11, 1.2, ''], threshold: [-0.1, 1.01, NaN, ''],
  })) {
    for (const value of values) {
      vm.draft[key] = value
      assert.equal(vm.invalid.key, key)
      await vm.save()
      vm.reset()
    }
  }
  assert.equal(put.mock.callCount(), 0)
  for (const threshold of [0.125, 1, 0]) {
    vm.draft.threshold = threshold
    assert.equal(vm.canSave, true)
    await vm.save()
  }
  assert.equal(put.mock.callCount(), 3)
})

test('关闭重排保留原顺序和 Top K，禁用召回深度与阈值，模型仅显示名称与维度', async context => {
  const { vm, html, policy } = await settings(context)
  const off = await html()
  assert.match(off, /仅作用于昆小知首页问答.*标题独立检索.*原召回顺序.*MatchCount.*最多 50 条/s)
  assert.match(off, /id="retrieval-recall"[^>]*disabled/)
  assert.match(off, /id="retrieval-threshold"[^>]*disabled/)
  assert.doesNotMatch(off, /id="retrieval-top_k"[^>]*disabled|工作区覆盖|secret|internal\.example|<select/)
  assert.match(off, /重排甲.*向量乙 · 1024 维.*索引不兼容/s)
  vm.draft.rerank = true
  const on = await html()
  assert.match(on, /每个向量模型分组、每个检索词在重排后/)
  assert.doesNotMatch(on, /id="retrieval-recall"[^>]*disabled/)
  policy.defaults.rerank = 'private'
  policy.defaults.embedding = ''
  await vm.loadModels()
  assert.deepEqual({ ...vm.models }, { rerank: '原模型不可用', embedding: '未配置' })
})

test('读取失败不会误用初始值，模型失败可独立重试，离开草稿需确认', async context => {
  const options = { failLoad: true, failModels: true }
  const { vm, put, dialog } = await settings(context, options)
  assert.equal(vm.saved, undefined)
  assert.match(vm.error, /重新加载/)
  await vm.save()
  assert.equal(put.mock.callCount(), 0)
  options.failLoad = false
  await vm.load()
  assert.equal(vm.modelError, true)
  vm.restore()
  assert.equal(vm.canSave, true)
  options.failModels = false
  await vm.loadModels()
  assert.equal(vm.modelError, false)
  assert.equal(vm.dirty, true)
  const leaving = vm.confirmLeave()
  assert.equal(vm.confirmLeave(), leaving)
  dialog().onClose()
  assert.equal(await leaving, false)
  const discard = vm.confirmLeave()
  dialog().onConfirm()
  assert.equal(await discard, true)
})

test('版本冲突保留草稿并阻止再次覆盖，组件卸载后丢弃迟到的响应', async context => {
  const { vm, put, close, success } = await settings(context)
  vm.restore()
  put.mock.mockImplementationOnce(async () => { throw { $httpStatus: 409 } })
  await vm.save()
  assert.match(vm.error, /其他管理员/)
  assert.equal(vm.dirty, true)
  await vm.save()
  assert.equal(put.mock.callCount(), 1)
  await vm.load()
  assert.equal(vm.dirty, false)
  vm.restore()
  const saving = vm.save()
  close()
  await saving
  assert.equal(success.mock.callCount(), 0)
  assert.equal(vm.saved.revision, 7)
})
