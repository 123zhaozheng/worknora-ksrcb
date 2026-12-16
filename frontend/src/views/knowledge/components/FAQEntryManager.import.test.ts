import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as Vue from 'vue'
import Papa from 'papaparse'
import * as XLSX from 'xlsx'

const require = createRequire(import.meta.url)
const filename = fileURLToPath(new URL('./FAQEntryManager.vue', import.meta.url))
const { descriptor } = parse(readFileSync(filename, 'utf8'), { filename })
const script = compileScript(descriptor, { id: 'faq-import-test' }).content
  .replace('__expose();', '')
  .replace('return __returned__', '__expose(__returned__); return __returned__')
const compiled = ts.transpileModule(script, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText

function fixture(listEntries?: (query: { page: number }) => Promise<unknown>, editable = true) {
  const requests: any[] = []
  const api = new Proxy({}, {
    get: (_, key) => async (...args: any[]) => {
      if (key === 'listFAQEntries' && listEntries) return listEntries(args[1])
      if (key === 'upsertFAQEntries' || key === 'createFAQEntry' || key === 'updateFAQEntry') requests.push(JSON.parse(JSON.stringify(args)))
      return { data: { items: [], list: [], total: 0 } }
    },
  })
  const exports: any = {}
  runInNewContext(compiled, {
    exports,
    require(id: string) {
      if (id === 'vue') return { ...Vue, onMounted() {}, onUnmounted() {} }
      if (id === 'papaparse' || id === 'xlsx') return require(id)
      if (id === 'vue-i18n') return { useI18n: () => ({ t: (key: string) => key }) }
      if (id === 'vue-router') return { useRouter: () => ({}) }
      if (id === 'tdesign-vue-next') return { MessagePlugin: { warning() {}, error() {}, success() {} } }
      if (id === '@/api/knowledge-base') return api
      if (id === '@/stores/auth') return { useAuthStore: () => ({ hasRole: () => true }) }
      if (id === '@/stores/organization') return { useOrganizationStore: () => ({ sharedKnowledgeBases: [] }) }
      if (id === '@/stores/chatResources') return { useChatResourcesStore: () => ({ rawKnowledgeBases: [] }) }
      if (id === '@/stores/ui') return { useUIStore: () => ({ clearSelectedTagIds() {} }) }
      if (id.includes('useConfirmDelete')) return { useConfirmDelete: () => ({}) }
      if (id.includes('assistantDataChange')) return { useAssistantDataChange() {} }
      return { default: {} }
    },
    localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    window: { addEventListener() {}, removeEventListener() {}, setTimeout, clearTimeout },
    requestAnimationFrame: (callback: () => void) => { callback(); return 0 },
    setTimeout, clearTimeout, setInterval, clearInterval, console,
  })
  const component = exports.default
  component.render = () => null
  const renderer = Vue.createRenderer<any, any>({
    createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
    insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {},
    parentNode: () => null, nextSibling: () => null,
  })
  const instance = Vue.ref<any>()
  const app = renderer.createApp({ render: () => Vue.h(component, {
    kbId: 'faq-kb', kbInfo: { id: 'faq-kb', type: 'faq', name: 'FAQ' }, knowledgeList: [],
    canEdit: editable, canManage: false, canDownload: false, ref: instance,
  }) })
  app.mount({})
  return { vm: instance.value, requests, close: () => app.unmount() }
}

test('FAQ empty onboarding requires a successful unfiltered zero; clearing a search keeps the input', async t => {
  const f = fixture(async () => ({ data: { data: [], total: 0 } }), false)
  t.after(f.close)
  assert.equal(f.vm.emptyFaq, false)
  f.vm.entrySearchKeyword = '柜面'
  await Vue.nextTick()
  await f.vm.loadEntries()
  assert.equal(f.vm.emptyFaq, false)
  f.vm.entrySearchKeyword = ''
  await Vue.nextTick()
  assert.equal(f.vm.emptyFaq, false)
  await f.vm.loadEntries()
  assert.equal(f.vm.emptyFaq, true)
  assert.equal(f.vm.faqCreateOptions.length, 0)
  f.vm.entryLoadFailed = true
  assert.equal(f.vm.emptyFaq, false)
})

test('FAQ saves pending answers, similar questions and exceptions without requiring a click on +', async t => {
  const f = fixture()
  t.after(f.close)
  f.vm.openEditor()
  f.vm.editorForm.standard_question = '  怎么用？  '
  f.vm.answerInput = '  '
  await f.vm.handleSubmitEntry()
  assert.equal(f.requests.length, 0)
  f.vm.answerInput = '操作说明 '
  f.vm.similarInput = ' 如何使用？'
  f.vm.negativeInput = '如何取消？'
  await f.vm.handleSubmitEntry()
  assert.deepEqual(f.requests, [['faq-kb', {
    standard_question: '怎么用？', answers: ['操作说明'],
    similar_questions: ['如何使用？'], negative_questions: ['如何取消？'],
  }]])
  f.vm.openEditor({ id: 3, ...f.requests[0][1] as Record<string, unknown> })
  f.vm.answerInput = '操作说明'
  await f.vm.handleSubmitEntry()
  assert.deepEqual(f.requests[1], ['faq-kb', 3, f.requests[0][1]])
})

test('FAQ uses the library permissions even if the account has a tenant administrator role', async t => {
  const f = fixture(undefined, false)
  t.after(f.close)
  assert.equal(f.vm.canSelectEntries, false)
  f.vm.editorForm.standard_question = '问题'
  f.vm.answerInput = '答案'
  await f.vm.handleSubmitEntry()
  assert.equal(f.requests.length, 0)
})

test('FAQ pagination pauses after a failed page and retries it without losing earlier entries', async t => {
  const pages: number[] = []
  const f = fixture(async ({ page }) => {
    pages.push(page)
    if (pages.length === 2) throw new Error('offline')
    return { data: { data: [{ id: page }], total: 2 } }
  })
  t.after(f.close)
  await f.vm.loadEntries()
  await f.vm.loadEntries(true)
  assert.equal(f.vm.entryLoadFailed, true)
  assert.equal(f.vm.hasMore, false)
  assert.equal(f.vm.entries.length, 1)
  f.vm.scrollContainer = { scrollTop: 0, clientHeight: 300, scrollHeight: 300 }
  f.vm.checkAndLoadMore()
  f.vm.handleScroll()
  assert.deepEqual(pages, [1, 2])
  await f.vm.loadEntries(true)
  assert.deepEqual(pages, [1, 2, 2])
  assert.equal(f.vm.entryLoadFailed, false)
  assert.deepEqual(Array.from(f.vm.entries, (e: any) => e.id), [1, 2])
})

test('a stale FAQ response cannot replace newer results or restart empty pagination', async t => {
  let resolveFirst!: (result: unknown) => void
  let calls = 0
  const f = fixture(async () => {
    if (++calls === 1) return new Promise(resolve => { resolveFirst = resolve })
    return { data: { data: [], total: 10 } }
  })
  t.after(f.close)
  const pending = f.vm.loadEntries()
  await f.vm.loadEntries()
  resolveFirst({ data: { data: [{ id: 99 }], total: 10 } })
  await pending
  assert.equal(f.vm.entries.length, 0)
  assert.equal(f.vm.emptyFaq, false)
  assert.equal(f.vm.hasMore, false)
  assert.equal(f.vm.loading, false)
})

for (const format of ['json', 'csv', 'xlsx']) {
  for (const setting of [true, false, undefined]) {
    test(`${format} import preserves operational fields (${setting}) in the submitted request`, async () => {
      const f = fixture()
      try {
        const entry = {
          standard_question: '如何联系支持？', answers: ['邮件联系', '电话联系'],
          similar_questions: ['怎样寻求帮助？'], negative_questions: [], tag_name: '支持',
          answer_strategy: setting === undefined ? undefined : setting ? 'all' : 'random',
          is_recommended: setting, is_enabled: setting,
        }
        const row = {
          '问题(必填)': entry.standard_question, '机器人回答(必填-多个用##分隔)': entry.answers.join('##'),
          '相似问题': entry.similar_questions.join('##'), '分类': entry.tag_name,
          '是否全部回复': setting === undefined ? '' : String(setting).toUpperCase(),
          '是否禁止被推荐': setting === undefined ? '' : String(!setting).toUpperCase(),
          '是否停用': setting === undefined ? '' : String(!setting).toUpperCase(),
        }
        const workbook = XLSX.utils.book_new()
        XLSX.utils.book_append_sheet(workbook, XLSX.utils.json_to_sheet([row]), 'FAQ')
        const file = {
          name: `import.${format}`,
          text: async () => format === 'json' ? JSON.stringify([entry]) : Papa.unparse([row]),
          arrayBuffer: async () => XLSX.write(workbook, { type: 'array', bookType: 'xlsx' }),
        }
        await f.vm.processFile(file)
        await f.vm.handleImport()
        assert.equal(f.requests.length, 1)
        const [kbId, payload] = f.requests[0]
        assert.equal(kbId, 'faq-kb')
        assert.equal(payload.mode, 'append')
        assert.deepEqual(payload.entries, [JSON.parse(JSON.stringify(entry))])
      } finally { f.close() }
    })
  }
}
