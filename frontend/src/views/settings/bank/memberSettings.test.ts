import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { compileTemplate, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import type { AdminMember, Paged } from '../../../api/bankSpace'
import { fixture, flush } from '../../../test-utils/vueFixture.ts'

const file = new URL('./MemberSettings.vue', import.meta.url)
const { descriptor } = parse(readFileSync(file, 'utf8'), { filename: file.pathname })
const template = compileTemplate({
  source: descriptor.template!.content, filename: file.pathname, id: 'member-settings-test',
})
const members: AdminMember[] = ['林宁', '周岚'].map((name, index) => ({
  name, user_id: String(index), email: 'member' + index + '@example.com', department: null,
  is_system_admin: false, is_department_admin: false, active: true, created_at: '2026-12-16T00:00:00Z',
}))

async function setup(t: TestContext) {
  const host = fixture(t)
  const calls: {
    params: Record<string, unknown>
    signal: AbortSignal
    resolve: (result: Paged<AdminMember>) => void
    reject: (error: unknown) => void
  }[] = []
  const updateMember = t.mock.fn(async (_id: string, _body: { department_id?: string; active?: boolean }): Promise<AdminMember> => members[0])
  const admin = {
    members: (params: Record<string, unknown>, signal: AbortSignal) =>
      new Promise<Paged<AdminMember>>((resolve, reject) => calls.push({ params, signal, resolve, reject })),
    departments: async () => [],
    updateMember,
  }
  const { vm } = host.component(file, {
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    '@/stores/auth': { useAuthStore: () => ({ currentUserId: 'self' }) },
    '@/api/bankSpace': { bankSpace: { admin } },
    'tdesign-vue-next': { MessagePlugin: { success: t.mock.fn() }, DialogPlugin: {} },
  })
  const runtime = { ...vue, resolveComponent: (name: string) => name }
  const render = host.evaluate(template.code, { vue: runtime }).render
  const html = () => renderToString(vue.createSSRApp({ render: () => render(vm.$.setupState, []) }))
  async function query(value: string) {
    vm.query = value
    await flush()
    const loading = await html()
    assert.match(loading, /app-skeleton/)
    assert.doesNotMatch(loading, /member-dept|member-active|member-pager/)
    t.mock.timers.tick(300)
    await flush()
    return calls[calls.length - 1]
  }
  calls[0].resolve({ items: members, total: 45 })
  await flush()
  assert.match(await html(), /member-pager/)
  return { vm, calls, query, html, updateMember }
}

test('changing the search cancels prior requests, resets pagination and ignores late results', async t => {
  const { vm, query, html, calls } = await setup(t)
  vm.onPage({ current: 2, pageSize: 20 })
  const stale = await query('林')
  assert.equal(calls[1].signal.aborted, true)
  const latest = await query('周岚')
  assert.equal(stale.signal.aborted, true)
  assert.deepEqual({ ...latest.params }, { q: '周岚', department_id: undefined, roles: undefined, status: undefined, page: 1, page_size: 20 })
  latest.resolve({ items: [members[1]], total: 1 })
  stale.resolve({ items: members, total: 45 })
  calls[1].reject({ status: 503 })
  await flush()
  assert.deepEqual(vm.rows.map((row: AdminMember) => row.name), ['周岚'])
  assert.doesNotMatch(await html(), /林宁|member-pager|role="alert"/)
})

test('a failed search hides stale actions and retries with the current department and query', async t => {
  const { vm, calls, query, html, updateMember } = await setup(t)
  vm.department = 'd2'
  await flush()
  calls[1].resolve({ items: members, total: 45 })
  await flush()
  const failed = await query('林宁')
  failed.reject({ status: 503 })
  await flush()
  const error = await html()
  assert.match(error, /role="alert"/)
  assert.match(error, /bankAdmin\.common\.retry/)
  assert.doesNotMatch(error, /member-pager|member-dept|member-active|app-skeleton/)
  vm.onPage({ current: 2, pageSize: 20 })
  vm.move(members[0], 'd3')
  vm.toggleActive(members[0], true)
  assert.equal(calls.length, 3)
  assert.equal(updateMember.mock.callCount(), 0)
  const retry = vm.load()
  assert.deepEqual({ ...calls[3].params }, { q: '林宁', department_id: 'd2', roles: undefined, status: undefined, page: 1, page_size: 20 })
  calls[3].resolve({ items: [members[0]], total: 1 })
  await retry
  assert.deepEqual(vm.rows.map((row: AdminMember) => row.name), ['林宁'])
  assert.doesNotMatch(await html(), /周岚|member-pager|role="alert"/)
})

test('a successful zero-result query offers clear filters', async t => {
  const { query, html } = await setup(t)
  const request = await query('查无此人')
  request.resolve({ items: [], total: 0 })
  await flush()
  const result = await html()
  assert.match(result, /bankAdmin\.settings\.members\.empty/)
  assert.match(result, /bankAdmin\.approvals\.clearFilters/)
  assert.doesNotMatch(result, /林宁|member-pager|role="alert"|app-skeleton/)
})

test('the directory commits a department change once, only after explicit confirmation', async t => {
  const { vm, updateMember } = await setup(t)
  vm.departments = [{ id: 'd1', name: '渠道运营部', enabled: true }, { id: 'd2', name: '旧部门', enabled: false }]
  vm.move(members[0], 'd2')
  assert.equal(vm.transfer, null)
  vm.move(members[0], 'd1')
  assert.equal(vm.transfer.target.name, '渠道运营部')
  vm.transfer = null
  vm.confirmMove()
  assert.equal(updateMember.mock.callCount(), 0)
  vm.move(members[0], 'd1')
  vm.confirmMove()
  vm.confirmMove()
  assert.equal(updateMember.mock.callCount(), 1)
  const [id, body] = updateMember.mock.calls[0].arguments
  assert.equal(id, '0')
  assert.deepEqual({ ...body }, { department_id: 'd1' })
  await flush()
})

test('role and status apply to the whole directory, reset the page and cancel stale filters', async t => {
  const { vm, html, calls } = await setup(t)
  vm.onPage({ current: 2, pageSize: 20 })
  await flush()
  calls[1].resolve({ items: members, total: 45 })
  await flush()
  vm.filterModel = { role: ['department', 'system'], status: 'active', department: 'd1' }
  await flush()
  assert.equal(calls.length, 3)
  const current = calls[2]
  assert.deepEqual({ ...current.params }, {
    q: undefined, department_id: 'd1', roles: ['department', 'system'], status: 'active', page: 1, page_size: 20,
  })
  current.resolve({ items: [{ ...members[1], is_department_admin: true }], total: 1 })
  await flush()
  const result = await html()
  assert.match(result, /周岚/)
  assert.doesNotMatch(result, /本页筛选|本页没有匹配成员|member-pager/)
  vm.roles = ['member']
  await flush()
  vm.clearFilters()
  await flush()
  assert.ok(calls[3].signal.aborted)
  assert.equal(calls[4].params.roles, undefined)
  assert.equal(calls[4].params.status, undefined)
  calls[4].resolve({ items: members, total: 45 })
  calls[3].resolve({ items: [], total: 0 })
  await flush()
  assert.match(await html(), /member-pager/)
})

test('a status change removing the last match returns to the previous page', async t => {
  const { vm, calls } = await setup(t)
  vm.status = 'inactive'
  await flush()
  calls[1].resolve({ items: members, total: 21 })
  await flush()
  vm.onPage({ current: 2, pageSize: 20 })
  const off = { ...members[0], active: false }
  calls[2].resolve({ items: [off], total: 21 })
  await flush()
  vm.toggleActive(off, true)
  await flush()
  assert.equal(calls[3].params.page, 2)
  assert.equal(calls[3].params.status, 'inactive')
  calls[3].resolve({ items: [], total: 20 })
  await flush()
  assert.equal(calls[4].params.page, 1)
  calls[4].resolve({ items: [off], total: 20 })
  await flush()
  assert.equal(vm.page, 1)
  assert.equal(vm.total, 20)
  assert.equal(vm.loading, false)
})

test('changing page size restarts at page one and allows switching back to twenty', async t => {
  const { vm, calls, html } = await setup(t)
  vm.onPage({ current: 2, pageSize: 50 })
  assert.equal(calls[1].params.page, 1)
  assert.equal(calls[1].params.page_size, 50)
  calls[1].resolve({ items: members, total: 45 })
  await flush()
  assert.match(await html(), /member-pager/)
})
