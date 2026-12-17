import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

const share = {
  id: 's1', kind: 'plaza_publish', title: '运营交接', status: 'pending', key: 'todo:plaza_publish:s1',
  level: 'read', watermark: true, documents: [{ id: 'doc', title: '交接检查单', revision: 2, updated_at: '2026-12-17T01:00:00Z' }],
}
const registration = { id: 'r2', kind: 'registration', status: 'pending', title: '顾雨乔', key: 'todo:registration:r2' }

function setup(t: TestContext, api: Record<string, unknown> = {}) {
  const ctx = fixture(t)
  Object.assign(ctx.window, { matchMedia: () => ({ matches: false }) })
  const approve = t.mock.fn(async (_kind: string, _id: string, _body: object) => {})
  const reject = t.mock.fn(async (_kind: string, _id: string, _comment: string) => {})
  const refresh = t.mock.fn()
  const { vm } = ctx.component(new URL('./NotificationBell.vue', import.meta.url), {
    'vue-router': { useRoute: () => ({}) },
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    'tdesign-vue-next': { MessagePlugin: {} },
    '@/api/bankSpace': {
      bankSpace: { approve, reject, approval: async () => share, ...api },
      atLeast: (level: string) => ['download', 'edit'].includes(level),
      useBankMe: () => ({ me: ref({ pending_approvals: 128 }), refresh }),
    },
    '@/views/approvals/format': { relativeTime: () => '' },
    '@/composables/useCompactViewport': { trapDialogTab: () => {} },
  })
  return { vm, approve, reject, refresh }
}

test('shared approvals expose actual permissions before a single unchanged approval request', async t => {
  const { vm, approve, refresh } = setup(t)
  assert.equal(vm.countText, '99+')
  assert.equal(vm.count, 128)
  await vm.startApprove(share)
  assert.equal(approve.mock.callCount(), 0)
  assert.equal(vm.preview.level, 'read')
  await Promise.all([vm.decide(share, 'approve'), vm.decide(share, 'approve')])
  assert.equal(approve.mock.callCount(), 1)
  assert.deepEqual(structuredClone(approve.mock.calls[0].arguments), [
    share.kind, share.id, { level: 'read', watermark: true, allow_download: false },
  ])
  assert.equal(refresh.mock.callCount(), 0)
  t.mock.timers.tick(620)
  assert.equal(refresh.mock.callCount(), 1)
})

test('late details cannot confirm a different request; invalid reasons never reach the server', async t => {
  let finish!: (value: typeof share) => void
  const { vm, approve, reject } = setup(t, {
    approval: () => new Promise(resolve => { finish = resolve }),
  })
  const pending = vm.startApprove(share)
  vm.startReject(registration)
  finish(share)
  await pending
  assert.equal(vm.preview, undefined)
  await vm.decide(share, 'approve')
  assert.equal(approve.mock.callCount(), 0)
  vm.reason = '   '
  await vm.decide(registration, 'reject')
  assert.equal(vm.invalid, true)
  assert.equal(reject.mock.callCount(), 0)
  vm.reason = '请核实部门'
  vm.pick('all')
  await flush()
  assert.equal(vm.reason, '')
  assert.equal(vm.editing, undefined)
})

test('unavailable detail never fabricates permissions; a partial inbox is not a true empty state', async t => {
  const { vm, approve } = setup(t, {
    approval: async () => { throw new Error('detail unavailable') },
    approvals: async ({ box }: { box: string }) => {
      if (box === 'todo') throw new Error('todo unavailable')
      return { items: [share, share] }
    },
  })
  await vm.load()
  assert.equal(vm.failed, true)
  vm.pick('all')
  assert.equal(vm.failed, false)
  assert.equal(vm.partial, true)
  assert.equal(vm.rows.length, 1)
  await vm.startApprove(share)
  await vm.decide(share, 'approve')
  assert.equal(vm.preview, undefined)
  assert.equal(approve.mock.callCount(), 0)
})

test('a legacy plaza request without a version snapshot cannot be approved from notifications', async t => {
  const { vm, approve } = setup(t, { approval: async () => ({ ...share, documents: [] }) })
  await vm.startApprove(share)
  await vm.decide(share, 'approve')
  assert.equal(approve.mock.callCount(), 0)
})
