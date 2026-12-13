import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import type { DocumentNotice } from '../../api/bankSpace.ts'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

type FileRow = { id: string; parse_status?: string; updated_at?: string }
type Rows = Record<string, DocumentNotice>
type Request = { kb: string; ids: string[]; signal: AbortSignal; resolve: (rows: Rows) => void; reject: () => void }
const source = readFileSync(new URL('./documentNotices.ts', import.meta.url), 'utf8')
const notice = (revision: number): DocumentNotice => ({ revision, config_revision: 1 })

test('扫描提示只随授权结果展示，待解析、失败和不完整均不提示未发现', async context => {
  const host = fixture(context)
  const { descriptor } = parse(readFileSync(new URL('./DocumentNotices.vue', import.meta.url), 'utf8'))
  const { content } = compileScript(descriptor, { id: 'notices', inlineTemplate: true })
  const row = vue.ref<DocumentNotice>(notice(1))
  const component = host.evaluate(content, {
    vue, './StatusBadge.vue': {}, '@/api/bankSpace': {},
    './documentNotices': { useNotices: () => ({ notice: row }) },
  }).default
  const render = (reader = true) => renderToString(vue.createSSRApp(component, { id: 'test', reader }))
  assert.doesNotMatch(await render(), /扫描|校验|疑似/)
  for (const [status, label] of [['pending', '等待解析'], ['partial', '扫描不完整'], ['failed', '扫描失败']] as const) {
    row.value.sensitive = { status, identity: 0, bank_card: 0 }
    const html = await render()
    assert.ok(html.includes(label))
    assert.doesNotMatch(html, /未发现/)
  }
  row.value.sensitive = { status: 'complete', identity: 0, bank_card: 0 }
  assert.match(await render(), /未发现疑似号码.*已解析文本.*出生日期.*校验位.*Luhn.*未命中仍可能有遗漏/s)
  assert.doesNotMatch(await render(false), /扫描|校验|疑似/)
  row.value.sensitive = { status: 'partial', identity: 2, bank_card: 1 }
  assert.match(await render(false), /疑似身份证号 2 处.*疑似银行卡号 1 处.*扫描不完整/)
  assert.doesNotMatch(await render(), /未发现/)
})

function setup(context: TestContext, initial: FileRow[], enabled = true) {
  const host = fixture(context)
  const calls: Request[] = []
  const kb = vue.ref('first')
  const access = vue.ref<{ notices: boolean; can_edit: boolean; level: string } | null>({
    notices: enabled, can_edit: true, level: 'edit',
  })
  const files = vue.ref(initial)
  const notices = (library: string, ids: string[], signal: AbortSignal) =>
    new Promise<Rows>((resolve, reject) => calls.push({ kb: library, ids: [...ids], signal, resolve, reject }))
  const { provideNotices } = host.evaluate(source, { vue, '@/api/bankSpace': { bankSpace: { notices } } })
  const { vm, close } = host.mount(vue.defineComponent({
    setup: () => provideNotices(() => kb.value, () => access.value, () => files.value),
  }))
  return { kb, files, access, calls, vm, close }
}

test('追加和重排复用在途及已完成项，阅读行与列表行共用更新时间', async context => {
  const first = { id: 'first', parse_status: 'completed', updated_at: 'day1' }
  const reader = { id: first.id, parse_status: first.parse_status }
  const { calls, files, vm } = setup(context, [first])
  files.value = [reader, first, { id: 'second' }]
  await flush()
  assert.equal(calls.length, 1)
  assert.equal(calls[0].signal.aborted, false)
  calls[0].resolve({ first: notice(1) })
  await flush()
  assert.deepEqual(calls[1].ids, ['second'])
  calls[1].resolve({})
  await flush()
  files.value = [{ id: 'second' }, first, { id: 'third' }]
  await flush()
  assert.deepEqual(calls[2].ids, ['third'])
  assert.equal(vm.items.first.revision, 1)
  calls[2].resolve({ third: notice(2) })
  await flush()
  files.value = [reader, ...files.value]
  await flush()
  assert.equal(calls.length, 3)
  files.value[2].updated_at = 'day2'
  await flush()
  assert.deepEqual(calls[3].ids, ['first'])
  assert.equal(vm.items.first, undefined)
  assert.equal(vm.items.third.revision, 2)
})

test('解析变化或移出列表时丢弃该条旧响应，保留同批其他结果', async context => {
  const { calls, files, vm } = setup(context, [{ id: 'changed', parse_status: 'pending' }, { id: 'removed' }, { id: 'same' }])
  files.value[0].parse_status = 'completed'
  files.value.splice(1, 1)
  await flush()
  calls[0].resolve({ changed: notice(1), removed: notice(1), same: notice(1) })
  await flush()
  assert.deepEqual(Object.keys(vm.items), ['same'])
  assert.deepEqual(calls[1].ids, ['changed'])
  calls[1].resolve({ changed: notice(2) })
  await flush()
  assert.equal(vm.items.changed.revision, 2)
})

test('阅读行先完成解析，重复的列表行稍后更新，旧批次不能覆盖最新状态', async context => {
  const { calls, files, vm } = setup(context, [
    { id: 'open', parse_status: 'pending' },
    { id: 'open', parse_status: 'pending', updated_at: 'day1' },
    { id: 'other' },
  ])
  calls[0].resolve({ open: notice(1), other: notice(1) })
  await flush()
  files.value[0].parse_status = 'completed'
  await flush()
  assert.deepEqual(calls[1].ids, ['open'])
  files.value[1].parse_status = 'completed'
  await flush()
  assert.equal(calls[1].signal.aborted, true)
  assert.deepEqual(calls[2].ids, ['open'])
  calls[2].resolve({ open: notice(3) })
  calls[1].resolve({ open: notice(2) })
  await flush()
  assert.equal(vm.items.open.revision, 3)
  assert.equal(vm.items.other.revision, 1)
})

test('阅读文档优先，去重后按 100 条分批并跳过空 ID', async context => {
  const rows = Array.from({ length: 205 }, (_, index) => ({ id: String(index), updated_at: 'day1' }))
  const { calls } = setup(context, [{ id: '204' }, { id: '' }, ...rows])
  assert.equal(calls[0].ids[0], '204')
  for (const index of [0, 1, 2]) {
    calls[index].resolve({})
    await flush()
  }
  assert.deepEqual(calls.map(call => call.ids.length), [100, 100, 5])
  assert.deepEqual(calls.flatMap(call => call.ids), ['204', ...rows.slice(0, -1).map(row => row.id)])
})

test('切换知识库、权限对象和原地降权均清空缓存，中止旧请求并忽略迟到结果', async context => {
  const { calls, access, files, kb, vm } = setup(context, [{ id: 'same' }])
  calls[0].resolve({ same: notice(1) })
  await flush()
  files.value.push({ id: 'added' })
  await flush()
  kb.value = 'second'
  assert.equal(calls[1].signal.aborted, true)
  assert.equal(vm.items.same, undefined)
  await flush()
  assert.equal(calls[2].kb, 'second')
  assert.deepEqual(calls[2].ids, ['same', 'added'])
  access.value = { notices: true, can_edit: true, level: 'manage' }
  await flush()
  assert.equal(calls[2].signal.aborted, true)
  access.value.can_edit = false
  await flush()
  assert.equal(calls[3].signal.aborted, true)
  calls[4].resolve({ same: notice(4) })
  await flush()
  calls[1].resolve({ added: notice(1) })
  calls[2].reject()
  calls[3].resolve({ same: notice(3) })
  await flush()
  assert.equal(vm.items.same.revision, 4)
  assert.equal(vm.items.added, undefined)
  assert.equal(vm.failed, false)
})

test('关闭、无权限、空库和卸载都不接收旧数据或发送新请求', async context => {
  const { calls, access, files, kb, vm, close } = setup(context, [{ id: 'doc' }], false)
  vm.refresh()
  vm.refresh('doc')
  await flush()
  assert.equal(calls.length, 0)
  access.value!.notices = true
  await flush()
  access.value!.notices = false
  await flush()
  assert.equal(calls[0].signal.aborted, true)
  calls[0].resolve({ doc: notice(1) })
  access.value = null
  files.value.push({ id: 'new' })
  await flush()
  assert.equal(vm.items.doc, undefined)
  kb.value = ''
  access.value = { notices: true, can_edit: false, level: 'read' }
  await flush()
  assert.equal(calls.length, 1)
  kb.value = 'second'
  await flush()
  const refresh = vm.refresh
  close()
  assert.equal(calls[1].signal.aborted, true)
  calls[1].reject()
  refresh('doc')
  refresh()
  await flush()
  assert.equal(calls.length, 2)
  assert.equal(vm.failed, false)
})

test('首批失败后继续加载后续批次，单条重试不清除其他失败项', async context => {
  const { calls, vm, files } = setup(context, Array.from({ length: 101 }, (_, index) => ({ id: String(index) })))
  calls[0].reject()
  await flush()
  assert.deepEqual(calls[1].ids, ['100'])
  calls[1].resolve({ 100: notice(1) })
  await flush()
  vm.refresh('0')
  await flush()
  assert.deepEqual(calls[2].ids, ['0'])
  calls[2].resolve({ 0: notice(2) })
  await flush()
  assert.equal(vm.failed, true)
  files.value = [{ id: '0' }, { id: '100' }]
  await flush()
  assert.equal(vm.failed, false)
  assert.equal(vm.items['100'].revision, 1)
  assert.equal(calls.length, 3)
})

test('单条刷新仅替换指定行，全局刷新和按钮点击均可重新请求所有行', async context => {
  const { calls, vm } = setup(context, [{ id: 'first' }, { id: 'second' }])
  calls[0].resolve({ first: notice(1), second: notice(1) })
  await flush()
  vm.refresh('missing')
  vm.refresh('second')
  await flush()
  assert.equal(calls.length, 2)
  assert.deepEqual(calls[1].ids, ['second'])
  assert.equal(vm.items.first.revision, 1)
  calls[1].reject()
  await flush()
  assert.equal(vm.failed, true)
  vm.refresh('second')
  await flush()
  assert.deepEqual(calls[2].ids, ['second'])
  calls[2].resolve({ second: notice(2) })
  await flush()
  assert.equal(vm.failed, false)
  assert.equal(vm.items.second.revision, 2)
  vm.refresh()
  await flush()
  assert.deepEqual(calls[3].ids, ['first', 'second'])
  calls[3].reject()
  await flush()
  assert.equal(vm.failed, true)
  vm.refresh(new Event('click'))
  await flush()
  assert.deepEqual(calls[4].ids, ['first', 'second'])
  calls[4].resolve({ first: notice(3) })
  await flush()
  assert.equal(vm.failed, false)
  assert.equal(vm.items.first.revision, 3)
  assert.equal(vm.items.second, undefined)
})
