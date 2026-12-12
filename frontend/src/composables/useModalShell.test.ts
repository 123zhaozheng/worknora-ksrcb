import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'

const require = createRequire(import.meta.url)
const renderer = vue.createRenderer<any, any>({
  createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
  insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {},
  parentNode: () => null, nextSibling: () => null,
})

function fixture() {
  const overlays: { getClientRects: () => unknown[]; visibility: string }[] = []
  const document = {
    querySelectorAll: () => overlays,
    querySelector: () => overlays[0] || null,
  }
  const dialogs: any[] = []
  const warnings: string[] = []
  const window = Object.assign(new EventTarget(), { setInterval, clearInterval })
  const errors: unknown[][] = []
  const ui = vue.reactive({ showSettingsModal: false })
  const resources = {
    agentTypePresets: [], promptTemplates: null, storageStatus: [], skillCatalog: [],
    parserEngines: [
      { Name: 'builtin', Available: true, FileTypes: ['pdf', 'xlsx'] },
      { Name: 'anydoc', Available: true, FileTypes: ['pdf', 'xlsx'] },
    ],
    async prefetchAgentEditorDeps() {}, async ensureSkills() {}, async ensureSkillCatalog() {},
    async ensureParserEngines(_force = false) {},
  }
  const chat = {
    allModels: [{ id: 'model', type: 'KnowledgeQA', is_default: true, capabilities: { thinking_levels: ['auto', 'high'] } }],
    rawKnowledgeBases: [], webSearchProviders: [], sandboxConfigs: [],
    async ensureModels() {}, async ensureKnowledgeBases() {},
    async ensureWebSearchProviders() {}, async ensureSandboxConfigs() {},
  }
  const modules: Record<string, any> = {
    vue,
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key, locale: vue.ref('en') }) },
    'vue-router': { useRouter: () => ({}) },
    pinia: { storeToRefs: vue.toRefs },
    'tdesign-vue-next': {
      DialogPlugin: { confirm: (options: any) => { dialogs.push(options); return { destroy() {} } } },
      MessagePlugin: { success() {}, error() {}, warning(message: string) { warnings.push(message) } },
    },
    '@/stores/ui': { useUIStore: () => ui },
    '@/stores/auth': { useAuthStore: () => ({ hasRole: () => true }) },
    '@/stores/organization': { useOrganizationStore: () => ({ sharedKnowledgeBases: [] }) },
    '@/stores/chatResources': { useChatResourcesStore: () => chat },
    '@/stores/editorResources': { useEditorResourcesStore: () => resources },
    '@/stores/deploymentCapabilities': {
      useDeploymentCapabilitiesStore: () => ({ isSupported: () => true, async ensureLoaded() {} }),
    },
    '@/api/system': { isNamedSandboxBackend: () => true },
    '@/utils/clipboard': { copyWithToast() {} },
  }
  function evaluate(code: string) {
    const exports: any = {}
    const compiled = ts.transpileModule(code, {
      compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
    }).outputText
    runInNewContext(compiled, {
      exports, setTimeout, clearTimeout, CustomEvent,
      console: { ...console, error: (...args: unknown[]) => errors.push(args) },
      window, document, getComputedStyle: (node: { visibility: string }) => node,
      require(name: string) {
        if (modules[name]) return modules[name]
        if (name.endsWith('.vue')) return { default: {} }
        if (name.startsWith('@/')) return require('../' + name.slice(2))
        return require(name)
      },
    })
    return exports
  }
  modules['@/composables/useAssistantPageContext'] = { useAssistantPageContext() {} }
  modules['@/composables/useModalShell'] = evaluate(readFileSync(new URL('./useModalShell.ts', import.meta.url), 'utf8'))
  modules['@/utils/assistantDataChange'] = evaluate(readFileSync(new URL('../utils/assistantDataChange.ts', import.meta.url), 'utf8'))
  function mount(path: string, props: Record<string, any>) {
    const { descriptor } = parse(readFileSync(new URL(path, import.meta.url), 'utf8'))
    const script = compileScript(descriptor, { id: 'dirty-test' }).content
      .replace('__expose();', '')
      .replace('return __returned__', '__expose(__returned__); return __returned__')
    const component = evaluate(script).default
    component.render = () => null
    const instance = vue.ref<any>()
    const app = renderer.createApp({ render: () => vue.h(component, { ...props, ref: instance }) })
    app.mount({})
    return { vm: instance.value, unmount: () => { app.unmount(); assert.deepEqual(errors, []) } }
  }
  return { mount, window, overlays, useModalShell: modules['@/composables/useModalShell'].useModalShell, dialogs, resources, chat, ui, warnings, emit: modules['@/utils/assistantDataChange'].emitAssistantDataChange }
}

test('Escape leaves settings open while any child overlay is visible, even after a hidden dialog', () => {
  const { useModalShell, window, overlays } = fixture()
  let closed = 0
  const app = renderer.createApp({
    setup() {
      useModalShell({ visible: () => true, close: () => closed++ })
      return () => null
    },
  })
  app.mount({})
  const escape = () => window.dispatchEvent(Object.assign(new Event('keydown'), { key: 'Escape' }))
  try {
    overlays.push({ getClientRects: () => [], visibility: 'visible' })
    const child = { getClientRects: () => [{}], visibility: 'visible' }
    overlays.push(child)
    escape()
    assert.equal(closed, 0)
    child.visibility = 'hidden'
    escape()
    assert.equal(closed, 1)
  } finally {
    app.unmount()
  }
  escape()
  assert.equal(closed, 1)
})

async function settle() {
  // Drain asynchronous resource loading plus the Vue watchers it triggers.
  await new Promise<void>(resolve => setImmediate(resolve))
  await vue.nextTick()
}

for (const savedRules of [[], [{ file_types: ['xlsx'], engine: 'builtin', xlsx_first_row_as_header: true }]]) {
  test(`parser loading and refresh preserve ${savedRules.length ? 'partial' : 'empty'} saved rules`, async () => {
    const f = fixture()
    let release!: () => void
    f.resources.ensureParserEngines = () => new Promise<void>(resolve => { release = resolve })
    const updates: any[] = []
    const props = vue.reactive({
      parserEngineRules: savedRules,
      'onUpdate:parserEngineRules': (rules: any[]) => { updates.push(rules); props.parserEngineRules = rules },
    })
    const { vm, unmount } = f.mount('../views/knowledge/settings/KBParserSettings.vue', props)
    try {
      release()
      await settle()
      assert.equal(vm.getEngineForGroup(['pdf']), 'builtin', 'defaults are still displayed')
      assert.equal(updates.length, 0, 'loading must not mutate the parent form')
      f.ui.showSettingsModal = true
      await vue.nextTick()
      f.ui.showSettingsModal = false
      await vue.nextTick()
      release()
      await settle()
      assert.equal(updates.length, 0, 'refreshing available engines is not a user edit')
      vm.handleEngineChange(['pdf'], 'builtin')
      await vue.nextTick()
      assert.equal(updates.length, 1)
      assert.equal(updates[0].find((r: any) => r.file_types.includes('pdf')).engine, 'builtin')
      if (savedRules.length) {
        assert.equal(updates[0].find((r: any) => r.file_types.includes('xlsx')).xlsx_first_row_as_header, true)
      }
      vm.handleXLSXFirstRowAsHeaderChange(['xlsx'], false)
      assert.equal(updates.length, 2)
      assert.equal(updates[1].find((r: any) => r.file_types.includes('xlsx')).xlsx_first_row_as_header, false)
    } finally { unmount() }
  })
}

// Engine FileTypes copied from internal/infrastructure/docparser/engines.go, so
// a drift between the registry and the frontend default routing shows up here
// rather than as a "(default)" badge that fails on upload.
const registryEngines = [
  {
    Name: 'builtin', Available: true,
    FileTypes: ['docx', 'doc', 'pdf', 'md', 'markdown', 'xlsx', 'xls', 'pptx', 'ppt', 'epub',
      'html', 'htm', 'mhtml', 'xmind', 'jpg', 'jpeg', 'png', 'gif', 'bmp', 'tiff', 'webp',
      'mp3', 'wav', 'm4a', 'flac', 'ogg'],
  },
  {
    Name: 'simple', Available: true,
    FileTypes: ['md', 'markdown', 'txt', 'csv', 'json', 'jpg', 'jpeg', 'png', 'gif', 'bmp',
      'tiff', 'webp', 'mp3', 'wav', 'm4a', 'flac', 'ogg'],
  },
  { Name: 'anydoc', Available: true, FileTypes: ['docx', 'doc', 'xlsx', 'xls', 'pptx', 'ppt', 'pdf'] },
  { Name: 'markitdown', Available: true, FileTypes: ['docx', 'pptx', 'ppt'] },
]

async function mountParserSettings(engines: any[]) {
  const f = fixture()
  f.resources.parserEngines = engines
  const props = vue.reactive({ parserEngineRules: [], 'onUpdate:parserEngineRules': () => {} })
  const { vm, unmount } = f.mount('../views/knowledge/settings/KBParserSettings.vue', props)
  await settle()
  return { vm, unmount }
}

test('the default engine badge follows the backend per-type routing', async () => {
  const { vm, unmount } = await mountParserSettings(registryEngines)
  try {
    // PDF is the case anydoc cannot model: engines.go keeps it on builtin.
    assert.equal(vm.getEngineForGroup(['pdf']), 'builtin')
    for (const group of [['md', 'markdown'], ['txt'], ['csv'], ['json'], ['jpg', 'jpeg', 'png']]) {
      assert.equal(vm.getEngineForGroup(group), 'simple', `${group} stays on the Go reader`)
    }
    for (const group of [['docx', 'doc'], ['xlsx', 'xls'], ['pptx', 'ppt']]) {
      assert.equal(vm.getEngineForGroup(group), 'anydoc', `${group} prefers anydoc`)
    }
    assert.equal(vm.getEngineForGroup(['mhtml']), 'builtin', 'anydoc does not claim mhtml')
  } finally { unmount() }
})

test('with anydoc unavailable only ppt/pptx leave builtin for a pinned engine', async () => {
  const { vm, unmount } = await mountParserSettings(
    registryEngines.map(e => (e.Name === 'anydoc' ? { ...e, Available: false } : e)),
  )
  try {
    assert.equal(vm.getEngineForGroup(['pdf']), 'builtin')
    assert.equal(vm.getEngineForGroup(['pptx', 'ppt']), 'markitdown', 'knowledgebase.go pins ppt/pptx')
    assert.equal(vm.getEngineForGroup(['docx', 'doc']), 'builtin')
    assert.equal(vm.getEngineForGroup(['xlsx', 'xls']), 'builtin')
    assert.equal(vm.getEngineForGroup(['md', 'markdown']), 'simple')
  } finally { unmount() }
})
