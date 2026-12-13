import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import * as availability from './utils/parserAvailability.ts'
import { shouldRejectKnowledgeFileType } from '../../utils/fileTypeVerification.ts'

const source = readFileSync(new URL('./KnowledgeBase.vue', import.meta.url), 'utf8')
const engines = [
  { Name: 'text', FileTypes: ['docx', 'txt', 'md'] },
  { Name: 'offline', FileTypes: ['docx', 'pdf', 'xls', 'url'], Available: false },
]

test('文档页不常驻格式提示，管理员在解析设置核对缺失格式', async context => {
  assert.doesNotMatch(source, /parser-hint|parserPending|unsupportedTypesHint/)
  assert.match(source, /selectDroppedFiles\(files, supportedFileTypes.value\)/)
  const host = fixture(context)
  const auth = vue.reactive({ isSystemAdmin: true })
  const ui = vue.reactive({ showSettingsModal: false, openSettings: context.mock.fn() })
  const resources = { parserEngines: engines, async ensureParserEngines() {} }
  const dependencies = {
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    pinia: { storeToRefs: vue.toRefs },
    '@/stores/auth': { useAuthStore: () => auth },
    '@/stores/ui': { useUIStore: () => ui },
    '@/stores/editorResources': { useEditorResourcesStore: () => resources },
    '@/views/knowledge/utils/parserAvailability': availability,
  }
  const settings = new URL('./settings/KBParserSettings.vue', import.meta.url)
  const { vm } = host.component(settings, dependencies)
  const embedded = host.component(settings, dependencies, { embedded: true })
  await flush()
  assert.deepEqual([...vm.pendingTypes], ['pdf', 'xls'])
  assert.deepEqual([...embedded.vm.pendingTypes], [])
  vm.handleEngineChange(['docx'], 'offline')
  assert.deepEqual([...vm.pendingTypes], ['docx', 'pdf', 'xls'])
  vm.handleEngineChange(['docx'], 'text')
  assert.deepEqual([...vm.pendingTypes], ['pdf', 'xls'])
  auth.isSystemAdmin = false
  assert.deepEqual([...vm.pendingTypes], [])
  vm.goToParserSettings()
  assert.equal(ui.openSettings.mock.callCount(), 0)
})

test('指定引擎必须支持相应扩展名，未加载时不推断缺少引擎', () => {
  const selected = availability.supportedParserTypes(engines, [{ engine: 'text', file_types: ['pdf'] }])
  assert.deepEqual(availability.missingParserTypes(engines, selected), ['pdf', 'xls'])
  assert.deepEqual(availability.missingParserTypes([], new Set()), [])
})

test('选择仅支持 xlsx 的引擎时，xls 保留可用引擎，上传只列本批格式', async context => {
  const resources = {
    parserEngines: [
      { Name: 'builtin', FileTypes: ['xls', 'xlsx'] },
      { Name: 'mineru', FileTypes: ['xlsx'] },
    ],
    async ensureParserEngines() {},
  }
  const host = fixture(context)
  const dependencies = {
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    pinia: { storeToRefs: vue.toRefs },
    '@/stores/auth': { useAuthStore: () => ({ isSystemAdmin: true }) },
    '@/stores/ui': { useUIStore: () => vue.reactive({ showSettingsModal: false }) },
    '@/stores/editorResources': { useEditorResourcesStore: () => resources },
    '@/views/knowledge/utils/parserAvailability': availability,
  }
  const settings = new URL('./settings/KBParserSettings.vue', import.meta.url)
  const { vm } = host.component(settings, dependencies, {
    parserEngineRules: [{ file_types: ['xls', 'xlsx'], engine: 'builtin' }],
  })
  const upload = host.component(settings, dependencies, { embedded: true, relevantExtensions: ['xls'] })
  await flush()
  assert.equal(vm.fileTypeGroups.length, 2)
  assert.equal(upload.vm.fileTypeGroups.length, 1)
  assert.deepEqual([...upload.vm.fileTypeGroups[0].extensions], ['xls'])
  vm.handleEngineChange(['xlsx'], 'mineru')
  assert.equal(vm.getEngineForGroup(['xls']), 'builtin')
  assert.equal(vm.getEngineForGroup(['xlsx']), 'mineru')
  assert.deepEqual([...vm.pendingTypes], [])
  const firstBatch = host.component(settings, dependencies, {
    embedded: true, relevantExtensions: ['xlsx'],
    parserEngineRules: [{ file_types: ['xls', 'xlsx'], engine: 'builtin' }],
  })
  await flush()
  firstBatch.vm.handleEngineChange(['xlsx'], 'mineru')
  const saved = firstBatch.vm.buildCompleteRules()
  const appended = host.component(settings, dependencies, {
    embedded: true, relevantExtensions: ['xlsx', 'xls'], parserEngineRules: saved,
  })
  await flush()
  assert.equal(saved.find((rule: { file_types: string[] }) => rule.file_types.includes('xls'))?.engine, 'builtin')
  assert.equal(appended.vm.getEngineForGroup(['xls']), 'builtin')
  assert.equal(appended.vm.getEngineForGroup(['xlsx']), 'mineru')
})

test('上传仅提示本批缺失的格式，保留可用文件，员工不显示管理员入口', context => {
  const host = fixture(context)
  const auth = { isSystemAdmin: true }
  const openSettings = context.mock.fn()
  const messages: Array<string | { content: () => vue.VNode }> = []
  const resources = { parserEngines: engines }
  const script = readFileSync(new URL('./utils/uploadSources.ts', import.meta.url), 'utf8')
  const { useUploadFileSelection } = host.evaluate(script, {
    vue,
    'vue-i18n': { useI18n: () => ({ t: (key: string, args?: { count: number }) => key + (args?.count ?? '') }) },
    'tdesign-vue-next': { MessagePlugin: { warning: (value: string) => messages.push(value) } },
    '@/stores/auth': { useAuthStore: () => auth },
    '@/stores/ui': { useUIStore: () => ({ openSettings }) },
    '@/stores/editorResources': { useEditorResourcesStore: () => resources },
    '@/utils': { kbFileTypeVerification: (file: File, silent: boolean, types: Set<string>) =>
      shouldRejectKnowledgeFileType(file.name, types) || file.size > 10 },
    './parserAvailability': availability,
  })
  const select = useUploadFileSelection()
  const supported = availability.supportedParserTypes(engines)
  const valid = new File([], 'manual.docx')
  const missing = new File([], 'unavailable.PDF')
  assert.equal(select([valid], supported)[0], valid)
  assert.equal(messages.length, 0)
  assert.equal(select([valid, missing, missing], supported)[0], valid)
  const parts = () => {
    const warning = messages.shift()
    assert.ok(warning && typeof warning !== 'string')
    return warning.content().children as [string, vue.VNode | string]
  }
  const [description, action] = parts()
  assert.match(description, /filesSkippedNoEngine2.*\.pdf/)
  assert.doesNotMatch(description, /xls|docx|unavailable/)
  assert.ok(typeof action !== 'string' && action.type === 'button')
  action.props!.onClick()
  assert.equal(openSettings.mock.calls[0].arguments[0], 'parser')
  auth.isSystemAdmin = false
  assert.equal(select([missing], supported).length, 0)
  assert.match(String(parts()[1]), /联系系统管理员/)
  assert.equal(select([new File([], '.hidden.pdf')], supported, true).length, 0)
  assert.equal(messages.length, 0)
  assert.equal(select([new File([], 'unknown.xyz'), new File(['x'.repeat(12)], 'big.txt')], supported).length, 0)
  assert.match(String(messages.shift()), /格式和大小/)
  resources.parserEngines = []
  assert.equal(select([missing], []).length, 1)
  assert.equal(messages.length, 0)
  resources.parserEngines = [engines[1]]
  assert.equal(select([missing], []).length, 0)
  assert.match(String(parts()[1]), /联系系统管理员/)
})
