import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

function setup(t: TestContext, state = 'pending', onClose = () => {}) {
  const writes: any[] = []
  const { vm } = fixture(t).component(new URL('./DocumentReview.vue', import.meta.url), {
    'tdesign-vue-next': { MessagePlugin: { success() {} } },
    '@/api/bankSpace': { bankSpace: {
      inspect: async () => ({ suggestion: {}, text: '演示正文', events: [] }),
      documents: async () => ({ items: [] }),
      documentAction: async (_kb: string, _id: string, data: unknown) => { writes.push(data) },
    } },
  }, {
    kbId: 'demo', policy: 7, manager: true, today: '2026-12-12', onClose,
    file: { id: 'doc', title: '示例', document_state: state, parse_status: 'completed', document_features: 7, details: {} },
  })
  return { vm, writes }
}

test('Escape dismisses the active calendar before it closes the document draft', async context => {
  let closes = 0
  const { vm } = setup(context, 'pending', () => { closes++ })
  await flush()
  vm.form.number = '草稿'
  vm.datePopup('from').onVisibleChange(true)
  vm.datePopup('through').onVisibleChange(true)
  vm.datePopup('from').onVisibleChange(false)
  assert.equal(vm.datePopup('through').visible, true)
  vm.closeDialog({ trigger: 'esc' })
  assert.equal(vm.datePopup('through').visible, false)
  assert.equal(closes, 0)
  assert.equal(vm.form.number, '草稿')
  vm.closeDialog({ trigger: 'esc' })
  assert.equal(closes, 1)
})

test('document review catches invalid dates and an empty version before submitting', async t => {
  const { vm, writes } = setup(t)
  await flush()
  Object.assign(vm.form, { term: 'fixed', from: '2026-09-12', through: '2026-08-15' })
  await flush()
  await vm.submit('confirm')
  assert.match(vm.error, /早于/)
  vm.form.term = 'long'
  await flush()
  await vm.submit('confirm')
  assert.match(vm.error, /版本/)
  assert.equal(writes.length, 0)
  vm.form.version = 'v1'
  await vm.submit('confirm')
  assert.equal(writes.length, 1)
  assert.equal(writes[0].through, '')
})

test('canceling rejection discards the reason before a later approval', async t => {
  const { vm, writes } = setup(t, 'review')
  await flush()
  vm.selectedAction = 'reject'
  await flush()
  await vm.submit('reject')
  assert.match(vm.error, /原因/)
  assert.equal(writes.length, 0)
  vm.form.comment = '退回草稿'
  await flush()
  assert.equal(vm.error, '')
  vm.selectedAction = ''
  await flush()
  await vm.submit('approve')
  assert.equal(writes[0].comment, '')
})
