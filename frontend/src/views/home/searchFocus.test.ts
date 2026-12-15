import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import * as vue from 'vue'
import { fixture } from '../../test-utils/vueFixture.ts'

test('search focus requests default to ask and carry an explicit home mode when supplied', t => {
  const host = fixture(t)
  const focus = host.evaluate(readFileSync(new URL('./searchFocus.ts', import.meta.url), 'utf8'), { vue })
  assert.equal(focus.homeMode.value, 'ask')
  assert.equal(focus.homeScope.value, 'all')
  assert.equal(focus.searchFocusRequest.value.mode, 'ask')

  focus.homeMode.value = 'document'
  focus.homeScope.value = 'plaza'
  focus.requestSearch()
  assert.equal(focus.searchFocusRequest.value.query, '')
  assert.equal(focus.searchFocusRequest.value.scope, 'all')
  assert.equal(focus.searchFocusRequest.value.question, '')
  assert.equal(focus.searchFocusRequest.value.mode, 'ask')
  assert.equal(focus.homeMode.value, 'document')
  assert.equal(focus.homeScope.value, 'plaza')

  focus.requestSearch('制度', 'personal', '完整问题', 'library')
  assert.equal(focus.searchFocusRequest.value.query, '制度')
  assert.equal(focus.searchFocusRequest.value.scope, 'personal')
  assert.equal(focus.searchFocusRequest.value.question, '完整问题')
  assert.equal(focus.searchFocusRequest.value.mode, 'library')
})
