import { readFileSync, existsSync } from 'node:fs'
import test from 'node:test'
import assert from 'node:assert/strict'

const src = new URL('../../', import.meta.url)
const read = path => readFileSync(new URL(path, src), 'utf8')

test('the bank app mounts libraries, departments and outbound connectors rather than unrelated product screens', () => {
  const router = read('router/index.ts')
  const routedViews = [...router.matchAll(/import\(['"]\.\.\/views\/([^'"]+)['"]\)/g)].map(m => m[1])
  for (const required of ['knowledge/KnowledgeBaseList.vue','department/DepartmentWorkspace.vue','connectors/Connectors.vue']) {
    assert.ok(routedViews.includes(required), required)
  }
  assert.ok(!routedViews.some(view => /^(chat|creatChat|agent|artifacts|automation|embed|toolbox)\//.test(view)))
})

test('the knowledge file row has its own shared icon without loading a chat view', () => {
  const icon = read('views/knowledge/components/DocumentFileIcon.vue')
  assert.match(icon, /@\/components\/FileTypeGlyph\.vue/)
  assert.match(icon, /<FileTypeGlyph\b/)
  assert.doesNotMatch(icon, /views\/chat\//)
  assert.equal(existsSync(new URL('components/FileTypeGlyph.vue', src)), true)
})
