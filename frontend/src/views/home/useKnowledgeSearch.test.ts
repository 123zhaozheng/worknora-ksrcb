import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

const kb = { kb_id: 'mine', name: '信贷制度', space: 'personal' }
const doc = (id: string, library = 'mine') => ({ id, knowledge_base_id: library, title: id })
type Page = { success: boolean; data: ReturnType<typeof doc>[]; has_more?: boolean }

function setup(t: TestContext, searchKnowledge: (q: string, offset: number) => Promise<Page>) {
  const f = fixture(t)
  const libraries = t.mock.fn(async ({ space, q }: {space: string; q?: string}) => {
    const items = space === 'personal' && (!q || kb.name.includes(q)) ? [kb] : []
    return { total: items.length, items }
  })
  const { useKnowledgeSearch } = f.evaluate(readFileSync(new URL('./useKnowledgeSearch.ts', import.meta.url), 'utf8'), {
    vue,
    '@/api/bankSpace': { bankSpace: { libraries, overview: async () => ({ recent: [kb] }) } },
    '@/api/knowledge-base': { searchKnowledge },
  })
  let search!: ReturnType<typeof import('./useKnowledgeSearch')['useKnowledgeSearch']>
  f.mount({ setup() { search = useKnowledgeSearch(); return {} } })
  search.visible.value = true
  async function type(value: string) {
    search.draft.value = value
    await vue.nextTick()
    t.mock.timers.tick(250)
    await flush()
  }
  return { search, type, libraries }
}

test('automatic search keeps document-only hits and excludes inaccessible libraries across pages and scopes', async t => {
  const { search, type } = setup(t, async (_, offset) => offset
    ? { success: true, data: [doc('三年规划')] }
    : { success: true, data: [doc('其他', 'unrelated')], has_more: true })
  await flush()
  assert.equal(search.libraries.value[0].title, kb.name)
  await type('三年')
  assert.equal(search.libraries.value.length, 0)
  assert.equal(search.files.value.length, 1)
  assert.equal(search.files.value[0].title, '三年规划')
  search.scope.value = 'department'
  await flush()
  assert.equal(search.files.value.length, 0)
})

test('late responses cannot overwrite newer results or repopulate a closed dialog', async t => {
  const finish = new Map<string, (reply: Page) => void>()
  const { search, type, libraries } = setup(t, q => new Promise(resolve => finish.set(q, resolve)))
  await flush()
  await type('旧')
  await type('新')
  finish.get('新')!({ success: true, data: [doc('新')] })
  await flush()
  finish.get('旧')!({ success: true, data: [doc('旧')] })
  await flush()
  assert.equal(search.files.value[0].title, '新')
  assert.equal(libraries.mock.calls.filter(c => !c.arguments[0].q).length, 3)
  await type('未完成')
  search.visible.value = false
  await flush()
  finish.get('未完成')!({ success: true, data: [doc('未完成')] })
  await flush()
  assert.equal(search.files.value.length, 0)
  assert.equal(search.searching.value, false)
})

test('document search failure leaves matching libraries available', async t => {
  const { search, type } = setup(t, async () => { throw new Error('offline') })
  await flush()
  await type('制度')
  assert.equal(search.docsUnavailable.value, true)
  assert.equal(search.libraries.value[0].title, kb.name)
})
