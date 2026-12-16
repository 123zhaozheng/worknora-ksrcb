import assert from 'node:assert/strict'
import test from 'node:test'
import { ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import messages from '../../i18n/locales/zh-CN/system.ts'
import { auditActionLabel } from '../../i18n/auditActionLabel.ts'
import { AUDIT_ACTION_I18N_ROOTS } from '../../i18n/auditActionRegistry.ts'

test('audit list and detail agree for all outcomes; an unknown code appears only in its own field', async t => {
  const lookup = (key: string) => key.split('.').reduce((o: any, k) => o?.[k], messages)
  const { vm } = fixture(t).component(new URL('./SystemAuditLog.vue', import.meta.url), {
    'vue-i18n': { useI18n: () => ({
      locale: ref('zh-CN'), tm: lookup, te: (key: string) => typeof lookup(key) === 'string',
      t: (key: string) => lookup(key) ?? key,
    }) },
    '@/i18n/auditActionLabel': { auditActionLabel },
    '@/i18n/auditActionRegistry': { AUDIT_ACTION_I18N_ROOTS },
    '@/stores/auth': { useAuthStore: () => ({}) },
    '@/api/system': { listSystemAuditLog: async () => ({ success: true, data: [] }) },
  })
  await flush()
  const valid = { success: '成功', denied: '拒绝', accepted: '已受理', failed: '失败', partial: '部分完成', canceled: '已取消' }
  for (const [outcome, expected] of Object.entries({ ...valid, pending_v2: '未知结果', 'other.code': '未知结果' })) {
    assert.equal(vm.auditOutcomeLabel(outcome), expected)
    const fields = vm.auditSummaryFields({ outcome, action: 'system.setting_changed', details: { old_value: 0, new_value: false } })
    const detail = Object.fromEntries(fields.map((field: any) => [field.key, field.value]))
    assert.equal(detail.outcome, expected)
    assert.equal(detail.rawOutcome, expected === '未知结果' ? outcome : undefined)
    assert.equal(detail.oldValue, '0')
    assert.equal(detail.newValue, 'false')
  }
})

test('audit days follow local dates and merge the same day across cursor pages without sorting', async t => {
  const { vm } = fixture(t).component(new URL('./SystemAuditLog.vue', import.meta.url), {
    'vue-i18n': { useI18n: () => ({ locale: ref('zh-CN'), t: (key: string) => key }) },
    '@/i18n/auditActionLabel': { auditActionLabel },
    '@/i18n/auditActionRegistry': { AUDIT_ACTION_I18N_ROOTS },
    '@/stores/auth': { useAuthStore: () => ({}) },
    '@/api/system': { listSystemAuditLog: async () => ({ success: true, data: [] }) },
  })
  await flush()
  const item = (id: number, day: number) => ({ id, created_at: new Date(2026, 11, day, 0, 1).toISOString() })
  vm.auditEntries = Array.from({ length: 50 }, (_, i) => item(i, 16))
  vm.auditEntries.push(item(50, 16), item(51, 15))
  assert.deepEqual(Array.from(vm.auditDays, (g: any) => [g.day, g.rows.length]), [['2026-12-16', 51], ['2026-12-15', 1]])
  assert.equal(vm.auditDays[0].rows[50].id, 50)
})
