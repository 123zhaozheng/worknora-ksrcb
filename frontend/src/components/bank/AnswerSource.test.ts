import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import type { AnswerCitation, AnswerDocument } from '../../api/bankSpace'
import { fixture } from '../../test-utils/vueFixture.ts'

const doc: AnswerDocument = {
  id: 'doc', kb_id: 'kb', title: '示例', library: '测试库', readable: true, revision: 2, updated_at: '2026-01-01T00:00:00Z',
}
const citation: AnswerCitation = {
  document_id: doc.id, chunk_id: 'part', chunk_index: 26, revision: 4, start: 15, end: 20, sentence: '当日完成。',
}

function setup(context: TestContext, props = {}) {
  const harness = fixture(context)
  const calls: string[] = []
  const readerSource: { value?: { citation: AnswerCitation } } = {}
  const access = { can_preview: true, level: 'read' }
  const detail = {
    id: doc.id, knowledge_base_id: doc.kb_id, document_revision: doc.revision, updated_at: doc.updated_at,
    parse_status: 'completed', enable_status: 'enabled',
  }
  const history = [{ id: 'audit', documents: [doc], citations: [citation] }]
  const route = { name: 'knowledgeBaseDetail', params: { kbId: doc.kb_id }, query: { knowledge_id: doc.id } }
  const router = {
    currentRoute: { value: { ...route, name: 'home' } },
    push: async (target: typeof route): Promise<unknown> => {
      calls.push('push')
      assert.equal(JSON.stringify(target), JSON.stringify(route))
      router.currentRoute.value = target
      return undefined
    },
  }
  harness.window.addEventListener('weknora:open-knowledge', event => {
    calls.push('reopen')
    assert.equal((event as CustomEvent).detail.kbId, doc.kb_id)
    assert.equal((event as CustomEvent).detail.knowledgeId, doc.id)
  })
  const bankSpace = {
    myAccess: async () => { calls.push('access'); return access },
    answerHistory: async () => { calls.push('history'); return history },
  }
  const mounted = harness.component(new URL('./AnswerSource.vue', import.meta.url), {
    './readerSource': { readerSource },
    'vue-router': { useRouter: () => router },
    '@/api/bankSpace': { bankSpace, atLeast: (level: string) => level === 'read' },
    '@/api/knowledge-base': { getKnowledgeDetails: async () => { calls.push('detail'); return { success: true, data: detail } } },
  }, { doc, citation, number: 1, onNavigate: () => calls.push('navigate'), ...props })
  return { ...mounted, calls, readerSource, access, history, detail, router, route }
}

test('首次跳转仅传文档 ID，同文重开走原生事件并重新交付位置', async context => {
  const { vm, calls, readerSource } = setup(context)
  await vm.openSource()
  assert.deepEqual(calls, ['access', 'detail', 'push', 'navigate'])
  const first = readerSource.value
  assert.equal(first?.citation, citation)
  readerSource.value = undefined
  await vm.openSource()
  assert.deepEqual(calls.slice(4), ['access', 'detail', 'reopen', 'navigate'])
  assert.notEqual(readerSource.value, first)
  assert.deepEqual(readerSource.value, first)
})

test('仅检索可展开来源，不取详情也不跳转', async context => {
  const { vm, calls, readerSource } = setup(context, { doc: { ...doc, readable: false } })
  await vm.openSource()
  vm.leave({ type: 'pointerleave', pointerType: 'touch' })
  assert.equal(vm.expanded, true)
  assert.equal(vm.readable, false)
  assert.deepEqual(calls, [])
  assert.equal(readerSource.value, undefined)
})

test('审计脱敏摘句只展示已脱敏来源', async context => {
  const { vm, calls } = setup(context, { auditId: 'audit', citation: { ...citation, sentence: '联系〔已脱敏〕。' } })
  await vm.openSource()
  assert.equal(vm.masked, true)
  assert.equal(vm.readable, false)
  assert.deepEqual(calls, [])
})

test('实时流中的等长脱敏摘句只展示核准摘录，不核读或跳转', async context => {
  const { vm, calls, readerSource } = setup(context, { citation: { ...citation, sentence: '联系＊＊＊＊＊＊＊＊＊＊＊。' } })
  await vm.openSource()
  assert.equal(vm.masked, true)
  assert.equal(vm.readable, false)
  assert.deepEqual(calls, [])
  assert.equal(readerSource.value, undefined)
})

test('审计点击时重验历史，撤权、换块或换版后不打开原文', async context => {
  const { vm, history, readerSource, calls, router, route } = setup(context, { auditId: 'audit' })
  router.currentRoute.value = route
  await vm.openSource()
  assert.deepEqual(calls, ['history', 'reopen', 'navigate'])
  readerSource.value = undefined
  history[0].citations = [{ ...citation, revision: 5 }]
  await vm.openSource()
  history.length = 0
  await vm.openSource()
  assert.deepEqual(calls.slice(3), ['history', 'history'])
  assert.match(vm.notice, /权限或原文有变动/)
  assert.equal(readerSource.value, undefined)
})

test('当前权限降级时不取详情，文档版本变化时不导航', async context => {
  const { vm, calls, access, detail } = setup(context)
  access.level = 'search_only'
  await vm.openSource()
  access.level = 'read'
  access.can_preview = false
  await vm.openSource()
  assert.match(vm.notice, /权限/)
  access.can_preview = true
  detail.document_revision++
  await vm.openSource()
  assert.match(vm.notice, /原文有变动/)
  assert.deepEqual(calls, ['access', 'access', 'access', 'detail'])
})

test('核验中关闭不会延迟跳转，导航被拦截清除待定位内容', async context => {
  const { vm, calls, router, close, readerSource } = setup(context)
  router.push = async () => ({ type: 'aborted' })
  await vm.openSource()
  assert.equal(readerSource.value, undefined)
  assert.match(vm.notice, /未能打开/)
  const pending = vm.openSource()
  close()
  await pending
  assert.deepEqual(calls, ['access', 'detail', 'access'])
})

test('导航被重定向时不残留原文和定位状态', async context => {
  const { vm, calls, router, readerSource } = setup(context)
  router.push = async () => undefined
  await vm.openSource()
  assert.equal(readerSource.value, undefined)
  assert.deepEqual(calls, ['access', 'detail'])
  assert.match(vm.notice, /未能打开/)
})

test('键盘进入来源链接时保留展开，Escape 收起并返回引用按钮', context => {
  const { vm } = setup(context)
  const events: string[] = []
  vm.trigger = { focus: () => events.push('focus') }
  vm.expanded = true
  vm.leave({ type: 'focusout', currentTarget: { contains: () => true } })
  assert.equal(vm.expanded, true)
  vm.dismiss({ preventDefault: () => events.push('prevent'), stopPropagation: () => events.push('stop') })
  assert.deepEqual(events, ['prevent', 'stop', 'focus'])
  assert.equal(vm.expanded, false)
})
