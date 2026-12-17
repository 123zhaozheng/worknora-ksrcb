import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

async function setup(
  t: TestContext, role: 'owner' | 'member', addGroupMember?: (id: string, user: string) => Promise<unknown>,
) {
  const owner = { user_id: 'owner', name: '林清越', department_name: '运营管理部' }
  const member = { user_id: 'member', name: '柳之宁', department_name: '小微金融部', role: 'member' }
  const group = { id: 'g', owner, members: [member], my_role: role }
  const me = ref({ user_id: role, department: { name: '旧部门' } })
  const { vm } = fixture(t).component(new URL('./UserGroups.vue', import.meta.url), {
    'vue-router': { useRoute: () => ({ params: { groupId: 'g' } }), useRouter: () => ({}) },
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    '@/api/bankSpace': {
      bankSpace: { groups: async () => [], group: async () => group, addGroupMember },
      useBankMe: () => ({ me, ensure: async () => {} }),
    },
    'tdesign-vue-next': { MessagePlugin: { success: t.mock.fn(), error: t.mock.fn() }, DialogPlugin: {} },
    '@/components/bank/shareModel': { errorText: () => '', httpStatus: () => 500 },
  })
  await flush()
  return vm
}

for (const role of ['owner', 'member'] as const) {
  test(`the ${role} reads the owner's current department only from the group response`, async t => {
    const vm = await setup(t, role)
    assert.equal(vm.memberRows.length, 2)
    assert.equal(vm.memberRows[0].isOwner, true)
    assert.equal(vm.memberRows[0].department_name, '运营管理部')
    assert.equal(vm.memberRows[1].department_name, '小微金融部')
    delete vm.detail.owner.department_name
    assert.equal(vm.memberRows[0].department_name, undefined)
    assert.equal(vm.canMaintain, role === 'owner')
  })
}

test('adding members uses the returned department, never picker email or a stale directory label', async t => {
  const added = { user_id: 'u3', name: '程远', role: 'member' }
  const moved = { user_id: 'u4', name: '林禾', role: 'member', department_name: '风险管理部' }
  const pending = new Map<string, (value: unknown) => void>()
  const vm = await setup(t, 'owner', (_id, uid) =>
    new Promise(resolve => pending.set(uid, resolve)))
  vm.picked = [{ id: 'u3', name: added.name, detail: 'u3@example.invalid' }]
  await flush()
  assert.equal(vm.memberRows[2].department_name, undefined)
  vm.picked = [{ id: 'u4', name: moved.name, detail: '旧部门' }]
  await flush()
  pending.get('u4')!({ members: [added, moved] })
  await flush()
  pending.get('u3')!({ members: [added] })
  await flush()
  assert.equal(vm.memberRows[2].department_name, undefined)
  assert.equal(vm.memberRows[3].department_name, '风险管理部')
})
