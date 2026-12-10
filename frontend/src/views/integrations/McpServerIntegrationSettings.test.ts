import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'
import * as integration from './mcpServerIntegration'

const filename = new URL('./McpServerIntegrationSettings.vue', import.meta.url)
const { descriptor } = parse(readFileSync(filename, 'utf8'))
const script = compileScript(descriptor, { id: 'mcp-server-settings-test' }).content
  .replace(/__expose\([^;]*\);/g, '')
  .replace('return __returned__', '__expose(__returned__); return __returned__')
const compiled = ts.transpileModule(script, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText

const flush = async () => {
  await new Promise<void>(resolve => setImmediate(resolve))
  await vue.nextTick()
}

async function fixture() {
  const calls = { knowledgeBases: 0, sharedKnowledgeBases: 0, agents: 0 }
  const endpoint = {
    id: 'endpoint', name: 'Docs', description: '', enabled: true,
    knowledge_base_ids: ['own-kb'], tools: ['read_document'], default_agent_id: '',
    rate_limit_per_minute: 60,
  }
  const dependencies: Record<string, unknown> = {
    vue,
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    'tdesign-vue-next': { MessagePlugin: { error: assert.fail, warning: (text:string)=>assert.equal(text,'请选择明确可授权的知识库。') } },
    '@/stores/auth': { useAuthStore: () => ({isSystemAdmin:true,effectiveTenantId:7}) },
    '@/utils/clipboard': { copyWithToast: assert.fail },
    '@/composables/useApiBaseUrlDisplay': { useApiBaseUrlDisplay: () => ({ apiBaseUrlDisplay: vue.ref('https://example.com') }) },
    '@/components/settings/SettingDrawer.vue': { default: {} },
    '@/api/bankOrdinary': {getOrdinaryCandidates:async(tenant:number)=>{
      assert.equal(tenant,7);calls.knowledgeBases++;return [{id:'own-kb',name:'Own knowledge base'}]
    }},
    '@/api/mcp-endpoint': {
      listMcpEndpoints: async () => ({ data: [endpoint] }),
      getMcpEndpointToolCatalog: async () => ({ data: {
        groups: ['retrieve'],
        tools: [{ name: 'read_document', group: 'retrieve', destructive: false }],
        default_tools: ['read_document'],
      } }),
    },
    './mcpServerIntegration': integration,
  }
  const exports: any = {}
  runInNewContext(compiled, {
    exports,
    require(name: string) {
      assert.ok(name in dependencies, `Unexpected dependency: ${name}`)
      return dependencies[name]
    },
  })
  const component = exports.default
  component.render = () => null
  const renderer = vue.createRenderer<any, any>({
    createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
    insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {},
    parentNode: () => null, nextSibling: () => null,
  })
  const app = renderer.createApp(component)
  const state: any = app.mount({})
  await flush()
  return { state, endpoint, calls, close: () => app.unmount() }
}

test('connection settings -> configuration loads only bank-scoped native libraries, no spaces or agents', async t => {
  const f = await fixture()
  t.after(f.close)
  f.state.handleMenuClick({ value: 'connect' }, f.endpoint)
  assert.equal(f.state.wizardStep, 1)
  assert.deepEqual(f.calls, { knowledgeBases: 0, sharedKnowledgeBases: 0, agents: 0 })

  // Both the Back button and the configuration step use this handler.
  f.state.goToWizardStep(0)
  assert.equal(f.state.wizardStep, 0)
  assert.equal(f.state.kbLoading, true)
  await flush()

  assert.deepEqual(f.calls, { knowledgeBases: 1, sharedKnowledgeBases: 0, agents: 0 })
  assert.deepEqual(Array.from(f.state.kbOptions, (option: unknown) => ({ ...option as object })), [
    { value: 'own-kb', label: 'Own knowledge base' },

  ])
  assert.deepEqual([...f.state.form.knowledge_base_ids], ['own-kb'])
  assert.equal(f.state.kbLoading, false)

  f.state.goToWizardStep(0)
  await flush()
  assert.deepEqual(f.calls, { knowledgeBases: 1, sharedKnowledgeBases: 0, agents: 0 },
    'clicking the active configuration step must not reload options')
})

for (const mode of ['create', 'edit'] as const) {
  test(`direct ${mode} still loads configuration options`, async t => {
    const f = await fixture()
    t.after(f.close)
    if (mode === 'create') f.state.openCreate()
    else f.state.openEdit(f.endpoint)
    await flush()
    assert.equal(f.state.wizardStep, 0)
    assert.deepEqual(f.calls, { knowledgeBases: 1, sharedKnowledgeBases: 0, agents: 0 })
    assert.equal(f.state.kbOptions.length, 1)
    assert.deepEqual([...f.state.form.knowledge_base_ids], mode === 'create' ? [] : ['own-kb'])
  })
}

test('returning from connection settings preserves unsaved configuration', async t => {
  const f = await fixture()
  t.after(f.close)
  f.state.openEdit(f.endpoint)
  await flush()
  f.state.form.name = 'Edited name'
  f.state.form.knowledge_base_ids = ['own-kb']

  f.state.goToWizardStep(1)
  f.state.goToWizardStep(0)
  await flush()

  assert.equal(f.state.form.name, 'Edited name')
  assert.deepEqual([...f.state.form.knowledge_base_ids], ['own-kb'])
  assert.deepEqual([...f.endpoint.knowledge_base_ids], ['own-kb'])
  assert.deepEqual(f.calls, { knowledgeBases: 2, sharedKnowledgeBases: 0, agents: 0 },
    'returning to configuration must reload options even after an earlier load')
})


test('empty scopes are not saved even when every offered tool is read-only',async t=>{
  const f=await fixture();t.after(f.close);f.state.openCreate();await flush()
  f.state.form.name='已选工具';assert.equal(f.state.form.knowledge_base_ids.length,0)
  await f.state.saveForm()
  assert.equal(f.state.saving,false)
})
