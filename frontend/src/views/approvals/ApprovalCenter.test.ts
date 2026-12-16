import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { reactive, ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

const rows = [
  { id: 'r1', kind: 'registration', status: 'pending' },
  { id: 'p1', kind: 'plaza_publish', status: 'approved' },
]

async function setup(t: TestContext, params = {}, desktop = true) {
  const route = reactive({ params, query: {} })
  const replace = async (next: any) => { Object.assign(route, next) }
  const f = fixture(t)
  Object.assign(f.window, { matchMedia: () => ({ matches: desktop }) })
  const { vm } = f.component(new URL('./ApprovalCenter.vue', import.meta.url), {
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    'vue-router': { useRoute: () => route, useRouter: () => ({ replace }) },
    '@/stores/auth': { useAuthStore: () => ({ isSystemAdmin: true }) },
    '@/api/bankSpace': {
      useBankMe: () => ({ me: ref({ is_system_admin: true }), ensure: async () => {} }),
      bankSpace: { approvals: async ({ kind, q }: any) => ({
        items: q ? [] : rows.filter(row => !kind || row.kind === kind),
      }) },
    },
  })
  await flush()
  return vm
}

test('filtering cannot leave an unrelated approval selected or actionable', async t => {
  const vm = await setup(t)
  assert.equal(vm.selectedKey, 'registration:r1')
  vm.kind = 'plaza_publish'
  await flush()
  assert.equal(vm.selectedKey, 'plaza_publish:p1')
  vm.query = 'no result'
  await flush()
  assert.equal(vm.selectionPending, true)
  t.mock.timers.tick(300)
  await flush()
  assert.equal(vm.selectedKey, '')
  assert.equal(vm.isEmpty, true)
  vm.clearFilters()
  await flush()
  t.mock.timers.tick(300)
  await flush()
  assert.equal(vm.selectedKey, 'registration:r1')
  vm.status = 'approved'
  await flush()
  assert.equal(vm.selectedKey, 'plaza_publish:p1')
})

test('an approval deep link stays selected on entry even if absent from the inbox', async t => {
  const vm = await setup(t, { kind: 'registration', id: 'already-handled' })
  assert.equal(vm.selectedKey, 'registration:already-handled')
})

test('mobile filters keep the list visible until a user opens an approval', async t => {
  const vm = await setup(t, {}, false)
  vm.kind = 'plaza_publish'
  await flush()
  assert.equal(vm.selectedKey, '')
  vm.select(rows[1])
  await flush()
  assert.equal(vm.selectedKey, 'plaza_publish:p1')
})

test('switching inboxes drops the old search and type before selecting a new detail', async t => {
  const vm = await setup(t)
  vm.kind = 'plaza_publish'
  vm.query = '旧关键词'
  await flush()
  vm.selectBox('done')
  await flush()
  t.mock.timers.tick(300)
  await flush()
  assert.equal(vm.query, '')
  assert.equal(vm.debounced, '')
  assert.equal(vm.kind, '')
  assert.equal(vm.status, '')
  assert.equal(vm.selectedKey, 'registration:r1')
})
