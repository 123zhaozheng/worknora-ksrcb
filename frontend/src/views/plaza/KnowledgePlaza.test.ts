import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { reactive, ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

type PickerPage = { total: number; items: Record<string, unknown>[] }
async function setup(t: TestContext, count: number, personal?: PickerPage | 'fail') {
  const push = t.mock.fn(async (_to: unknown) => {})
  const auth = reactive({ currentUserId: 'first', hasRole: () => true })
  const route = reactive({ query: {} as Record<string, unknown> })
  const rows = Array.from({ length: count }, (_, i) => ({
    kb_id: String(i), type: 'document', document_count: 1, my_level: 'read',
  }))
  const calls: { id: string; signal: AbortSignal; resolve: (result: unknown) => void }[] = []
  const { vm, close } = fixture(t).component(new URL('./KnowledgePlaza.vue', import.meta.url), {
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    'vue-router': { useRoute: () => route, useRouter: () => ({ push, replace: (next: any) => Object.assign(route, next) }) },
    '@/stores/auth': { useAuthStore: () => auth },
    '@/views/platform/libraryActions': { useLibraryActions: () => ({ libraryRevision: ref(0) }) },
    '@/views/spaces/libraryDisplay': { visibleLibrary: () => true },
    '@/api/bankSpace': {
      PLAZA_CATEGORIES: [],
      bankSpace: { libraries: async ({ space, page }: any) => {
        if (space === 'personal' && personal) {
          if (personal === 'fail') throw new Error('network')
          return personal
        }
        return {
          items: page === 2 ? [{ ...rows[0], kb_id: 'second' }] : rows,
          total: count === 24 ? 25 : count,
        }
      } },
    },
    '@/api/knowledge-base': {
      listKnowledgeFiles: (id: string, _: unknown, { signal }: { signal: AbortSignal }) =>
        new Promise(resolve => calls.push({ id, signal, resolve })),
    },
  })
  await flush()
  return { auth, route, calls, vm, close, push }
}

const personalLibrary = (kbId: string, plaza: 'none' | 'pending' | 'published' = 'none') => ({
  kb_id: kbId, name: `个人库 ${kbId}`, type: 'document', document_count: 0, my_level: 'manage',
  share_state: { grant_count: 0, department: 'none', plaza },
})

test('the plaza fetches no hidden previews for a short list or restricted/empty/FAQ cards', async t => {
  const { vm, route, calls } = await setup(t, 2)
  assert.equal(calls.length, 0)
  vm.items[1].my_level = 'search_only'
  vm.items.push({ ...vm.items[0], kb_id: 'empty', document_count: 0 }, { ...vm.items[0], kb_id: 'faq', type: 'faq' })
  vm.view = 'grid'
  await flush()
  assert.equal(route.query.view, 'grid')
  assert.deepEqual(calls.map(c => c.id), ['0'])
  vm.levels = ['search_only']
  await flush()
  assert.ok(calls[0].signal.aborted)
  assert.equal(calls.length, 1)
})

test('a 24-row list stays idle; view, page, identity and unmount cancel old grid batches', async t => {
  const { vm, auth, calls, close } = await setup(t, 24)
  assert.equal(calls.length, 0)
  vm.view = 'grid'
  await flush()
  assert.equal(calls.length, 3)
  vm.view = 'list'
  await flush()
  for (const call of calls) {
    assert.ok(call.signal.aborted)
    call.resolve({ data: [{ id: 'late' }] })
  }
  await flush()
  assert.equal(calls.length, 3)
  assert.equal(Object.keys(vm.previews).length, 0)
  vm.view = 'grid'
  await flush()
  assert.equal(calls.length, 6)
  vm.onPage(2)
  await flush()
  assert.ok(calls.slice(3, 6).every(call => call.signal.aborted))
  assert.equal(calls[6].id, 'second')
  auth.currentUserId = 'other'
  await flush()
  assert.ok(calls[6].signal.aborted)
  assert.equal(calls.length, 8)
  calls[6].resolve({ data: [{ id: 'wrong-account' }] })
  await flush()
  assert.equal(vm.previews.second, undefined)
  close()
  assert.ok(calls[7].signal.aborted)
})

test('picker keeps an unsubmitted library actionable', async t => {
  const { vm, push } = await setup(t, 0, { total: 2, items: [personalLibrary('ready'), personalLibrary('sent', 'pending')] })
  await vm.openPicker()
  await flush()
  assert.equal(vm.hasEligible, true)
  assert.equal(vm.pickerConfirmDisabled, true)
  vm.chosen = 'ready'
  assert.equal(vm.pickerConfirmDisabled, false)
  vm.onPickerConfirm()
  assert.equal(vm.picker, false)
  assert.deepEqual(structuredClone(push.mock.calls[0].arguments[0]), {
    name: 'knowledgeBaseDetail', params: { kbId: 'ready' }, query: { tab: 'access' },
  })
})

test('picker distinguishes no library, all submitted and truncated results', async t => {
  const personal = { total: 0, items: [] as Record<string, unknown>[] }
  const { vm, push } = await setup(t, 0, personal)
  await vm.openPicker()
  await flush()
  assert.match(vm.pickerEmptyText, /还没有可发布/)
  assert.equal(vm.pickerConfirmLabel, '查看个人知识库')
  vm.onPickerConfirm()
  assert.deepEqual(structuredClone(push.mock.calls[0].arguments[0]), {
    name: 'spaceLibraries', params: { space: 'personal' },
  })

  personal.total = 2
  personal.items = [personalLibrary('pub', 'published'), personalLibrary('pend', 'pending')]
  await vm.openPicker()
  await flush()
  assert.equal(vm.pickerComplete, true)
  assert.equal(vm.hasEligible, true, 'published libraries may submit a new batch')
  assert.equal(vm.eligible(personalLibrary('pend', 'pending')), false)
  assert.equal(vm.eligible(personalLibrary('pub', 'published')), true)
  personal.items = [personalLibrary('a', 'pending'), personalLibrary('b', 'pending')]
  await vm.openPicker()
  await flush()
  assert.match(vm.pickerEmptyText, /都有正在审核的批次/)
  assert.doesNotMatch(vm.pickerEmptyText, /还没有可发布/)

  personal.total = 120
  personal.items = Array.from({ length: 100 }, (_, index) => personalLibrary(String(index), 'pending'))
  await vm.openPicker()
  await flush()
  assert.equal(vm.pickerComplete, false)
  assert.match(vm.pickerEmptyText, /前 100 个/)
  assert.doesNotMatch(vm.pickerEmptyText, /都已发布/)
  assert.equal(vm.pickerConfirmLabel, '查看个人知识库')
  assert.equal(vm.pickerConfirmDisabled, false)
})

test('picker keeps retry on error instead of claiming no library', async t => {
  const { vm, push } = await setup(t, 0, 'fail')
  await vm.openPicker()
  await flush()
  assert.equal(vm.pickerFailed, true)
  assert.equal(vm.pickerConfirmLabel, 'bankHome.plaza.pickerNext')
  assert.equal(vm.pickerConfirmDisabled, true)
  vm.onPickerConfirm()
  assert.equal(push.mock.callCount(), 0)
})
