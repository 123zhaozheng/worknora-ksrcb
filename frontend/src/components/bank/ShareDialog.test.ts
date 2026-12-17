import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

function setup(t: TestContext) {
  const f = fixture(t)
  const requests: any[] = []
  const api = {
    GRANT_LEVELS: ['search_only','read','download','edit'],
    PLAZA_CATEGORIES: ['培训资料'],
    atLeast: () => true,
    useBankMe: () => ({ me: { value: null }, ensure: async () => ({ department: { id: 'mine' } }) }),
    bankSpace: {
      plazaDocuments: async () => ['a', 'b', 'c'].map(id => ({ id, title: id, revision: 2, updated_at: '2026-12-17T00:00:00Z' })),
      directoryDepartments: async () => [{ id: 'mine', name: '演示部', member_count: 1, admins: [] }],
      requestShare: async (_: string, body: unknown) => { requests.push(body) },
    },
  }
  const model = f.evaluate(readFileSync(new URL('./shareModel.ts', import.meta.url), 'utf8'), { '@/api/bankSpace': api })
  const { vm } = f.component(new URL('./ShareDialog.vue', import.meta.url), {
    'vue-i18n': { useI18n: () => ({ t: (k: string) => k }) },
    'tdesign-vue-next': { MessagePlugin: { success() {} } },
    '@/api/bankSpace': api, './shareModel': model,
  }, {
    visible: true, kbId: 'demo',
    access: { can_manage: true, my_level: 'manage', grants: [], policy: { plaza_max_level: 'read', plaza_watermark: true } },
  })
  return { vm, requests }
}

test('each share audience has a separate permission and note draft', async t => {
  const { vm, requests } = setup(t)
  await flush()
  vm.draft.level = 'edit'
  vm.draft.reshare = true
  vm.selectMode('department')
  await flush()
  assert.equal(vm.draft.level, 'read')
  assert.equal(vm.draft.reshare, false)
  vm.draft.note = '仅供部门审批人查看'
  vm.selectMode('plaza')
  await flush()
  assert.equal(vm.draft.note, '')
  vm.category = '培训资料'
  vm.selected = ['a', 'c']
  await vm.submit()
  assert.deepEqual(Array.from(requests[0].documents, (d: any) => d.id), ['a', 'c'])
  assert.equal(requests[0].documents[0].revision, 2)
  assert.equal(requests[0].documents[0].updated_at, '2026-12-17T00:00:00Z')
  assert.equal(requests.length, 1)
  assert.equal(requests[0].note, undefined)
  assert.equal(requests[0].watermark, true)
  vm.selectMode('department')
  assert.equal(vm.draft.note, '仅供部门审批人查看')
  vm.selectMode('members')
  assert.equal(vm.draft.level, 'edit')
  assert.equal(vm.draft.reshare, true)
  await vm.open()
  assert.equal(vm.draft.level, 'read')
  vm.selectMode('department')
  assert.equal(vm.draft.note, '')
})

test('sharing validates the target before writing and clears errors when corrected', async t => {
  const { vm, requests } = setup(t)
  await flush()
  vm.selectMode('plaza')
  await flush()
  await vm.submit()
  assert.equal(requests.length, 0)
  assert.equal(vm.fieldError, 'bankShare.dialog.categoryRequired')
  vm.category = '培训资料'
  await flush()
  assert.equal(vm.fieldError, '')
  await vm.submit()
  assert.equal(vm.fieldError, 'bankShare.dialog.selectBatch')
  assert.equal(requests.length, 0)
  vm.selectMode('department')
  vm.departmentId = 'missing'
  await flush()
  await vm.submit()
  assert.equal(requests.length, 0)
  assert.equal(vm.fieldError, 'bankShare.dialog.deptRequired')
})
