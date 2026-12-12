import assert from 'node:assert/strict'
import test from 'node:test'
import type { BankSettings, Grant } from '../../../api/bankSpace'
import { grantConcern, documentConcerns } from './governance.ts'

test('only organization-wide grant exceptions are listed for manual review', () => {
  const settings = { department_default_level: 'read', plaza_max_level: 'download' } as BankSettings
  const grant = (type: string, level: string) => ({ subject: { type }, level }) as Grant
  assert.equal(grantConcern(grant('plaza','edit'), settings), '超过广场权限上限')
  assert.equal(grantConcern(grant('department','download'), settings), '高于部门默认权限')
  assert.equal(grantConcern(grant('plaza','download'), settings), '')
  assert.equal(grantConcern(grant('group','edit'), settings), '')
})

test('unknown review dates are not overdue and issuer is not the owner', () => {
  const inspect = (custom_metadata: Record<string,string>) =>
    documentConcerns({id:'doc', knowledge_base_id:'kb', custom_metadata}, '2026-12-12')
  assert.equal(inspect({issuer:'部门', last_review:'2026-02-30'}).overdue, false)
  assert.equal(inspect({issuer:'部门'}).owner, false)
  assert.equal(inspect({responsible_person:'张三'}).owner, true)
  assert.equal(inspect({last_review:'2025-12-11'}).overdue, true)
  assert.equal(inspect({last_review:'2025-12-12'}).overdue, false)
  assert.equal(inspect({next_review:'2026-12-12',last_review:'2024-12-01'}).overdue, false)
  assert.equal(inspect({next_review:'2026-12-11'}).overdue, true)
  assert.equal(inspect({下次复核:'2026-12-11'}).overdue, true)
})
