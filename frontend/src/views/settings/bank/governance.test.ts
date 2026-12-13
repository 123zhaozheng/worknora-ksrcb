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

test('周期队列沿用服务端按库判定的逾期和责任人，不再按固定天数推断', () => {
  assert.equal(documentConcerns({ overdue:false, owner:' ' }).owner, false)
  assert.equal(documentConcerns({ overdue:false, owner:'运营岗' }).owner, true)
  assert.equal(documentConcerns({ overdue:false, last:'2020-12-11' }).overdue, false)
  assert.equal(documentConcerns({ overdue:true, next:'2026-12-11' }).overdue, true)
})
