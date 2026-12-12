import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'

const source = readFileSync(new URL('./KnowledgeBase.vue', import.meta.url), 'utf8')
const condition = source.match(/<p v-if="([^"]+)" class="parser-hint"/)?.[1]

function shouldShowParserHint(canEdit: boolean, unsupportedFileTypes: string[], isSystemAdmin = true, tab = 'documents'): boolean {
  assert.ok(condition, 'parser hint has a render condition')
  const render = new Function('canEdit', 'unsupportedFileTypes', 'authStore', 'shownKbTab', `return ${condition}`)
  return Boolean(render(canEdit, unsupportedFileTypes, { isSystemAdmin }, tab))
}

test('read-only users do not see the parser-engine warning (#4486)', () => {
  assert.equal(shouldShowParserHint(false, ['pdf']), false)
})

test('editable admins still see the parser-engine warning when needed (#4486)', () => {
  assert.equal(shouldShowParserHint(true, ['pdf']), true)
  assert.equal(shouldShowParserHint(true, []), false)
})

test('the parser-engine warning stays out of the management tab and non-admin workspaces', () => {
  assert.equal(shouldShowParserHint(true, ['pdf'], true, 'management'), false)
  assert.equal(shouldShowParserHint(true, ['pdf'], false), false)
})
