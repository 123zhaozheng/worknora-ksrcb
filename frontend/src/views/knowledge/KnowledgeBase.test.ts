import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parse } from '@vue/compiler-sfc'
import test, { type TestContext } from 'node:test'
import * as vue from 'vue'
import * as stall from '../../utils/knowledgeProcessingStall.ts'
import { change, fixture, flush } from '../../test-utils/vueFixture.ts'

const editableAccess = { can_preview: true, can_download: true, can_manage: true, can_edit: true }
const readonlyAccess = { can_preview: true, can_download: true, can_manage: false, can_edit: false }

async function setup(t: TestContext, options: { access?: () => Promise<any>; permission?: string; hasRole?: (role: string) => boolean } = {}) {
  const translate = (key: string, _params?: unknown) => key
  const f = fixture(t)
  const route = vue.reactive({ params: { kbId: 'kb' }, query: {} })
  const hook = {
    cardList: vue.ref([{ id: 'doc', parse_status: 'completed' }]), total: vue.ref(1), moreIndex: vue.ref(-1),
    details: vue.reactive({ id: 'doc' }), getKnowled: t.mock.fn(async (_query?: { page: number }, _kbId?: string) => {}),
    getCardDetails: t.mock.fn(), getfDetails() {}, onVisibleChange() {},
  }
  const listKnowledgeFolders = t.mock.fn(async (_id: string) => ({ data: { folders: [] } }))
  const batchQueryKnowledge = t.mock.fn(async (query: string, _kbId?: string) => {
    const ids = new URLSearchParams(query).getAll('ids')
    return { success: true, data: hook.cardList.value.filter(card => ids.includes(card.id)).map(card => ({ ...card })) }
  })
  const fetchKnowledgeBaseById = t.mock.fn(async (_id: string, _force: boolean) => ({ id: 'kb', type: 'document' }))
  const myAccess = t.mock.fn(options.access ?? (async () => editableAccess))
  const uploadOpen = t.mock.fn(async () => ({ mode: 'manual' as const }))
  const api = {
    batchReparseKnowledge: t.mock.fn(async () => ({ success: true })),
    moveKnowledgeToFolder: t.mock.fn(async () => ({ success: true })),
    renameKnowledgeFolder: t.mock.fn(async () => ({ success: true, data: { moved_count: 1 } })),
    reparseKnowledge: t.mock.fn(async () => ({ success: true })),
    delKnowledgeDetails: t.mock.fn(async () => ({ success: true })),
    updateKnowledgeTagBatch: t.mock.fn(async () => ({ success: true })),
    createKnowledgeFromURL: t.mock.fn(async () => ({ success: true })),
  }
  let settle: () => void = () => {}
  const waitForKnowledgeDeletion = t.mock.fn((_ids: string[]) => new Promise<string>((resolve) => {
    settle = () => resolve('completed')
  }))
  const page = f.component(new URL('./KnowledgeBase.vue', import.meta.url), {
    './utils/uploadSources': { useUploadFileSelection: () => (files: File[]) => files },
    'vue-router': { useRoute: () => route, useRouter: () => ({ replace() {} }) },
    'vue-i18n': { useI18n: () => ({ t: translate }) },
    'tdesign-vue-next': { MessagePlugin: { success() {}, error() {}, info() {}, warning() {} } },
    '@/hooks/useKnowledgeBase': () => hook,
    '@/components/bank/documentNotices': { provideNotices: () => ({}) },
    '@/api/bankSpace': { bankSpace: { myAccess, access: async () => ({ can_reshare: false }) } },
    '@/stores/ui': { useUIStore: () => ({ clearSelectedTagIds() {} }) },
    '@/stores/organization': { useOrganizationStore: () => ({ sharedKnowledgeBases: [], getKBPermission: () => options.permission ?? 'owner' }) },
    '@/stores/auth': { useAuthStore: () => ({ hasRole: (role: string) => options.hasRole ? options.hasRole(role) : true }) },
    '@/stores/chatResources': { useChatResourcesStore: () => ({
      fetchKnowledgeBaseById, rawKnowledgeBases: [], async ensureKnowledgeBases() {},
    }) },
    '@/stores/editorResources': { useEditorResourcesStore: () => ({ parserEngines: [], async ensureParserEngines() {} }) },
    '@/stores/uploadConfirm': { useUploadConfirmStore: () => ({ open: uploadOpen }) },
    '@/stores/uploadTasks': { useUploadTasksStore: () => ({}) },
    '@/hooks/useMarqueeSelect': { useMarqueeSelect: () => ({}) },
    '@/composables/useAssistantPageContext': { useAssistantPageContext() {} },
    '@/utils/kbPermission': { permissionCanEditKB: () => true, permissionCanManageKB: () => true },
    '@/utils/knowledgeDeletion': { waitForKnowledgeDeletion }, '@/utils/knowledgeTrace': {},
    '@/utils/knowledgeProcessingStall': stall, '@/api/wiki': {}, '@/api/knowledge-base': {},
    '@/api/knowledge-base/index': {
      listKnowledgeFolders, listKnowledgeTags: async () => ({ data: { data: [], total: 0 } }),
      batchQueryKnowledge,
      ...api,
    },
  })
  await flush()
  page.vm.isCardDetails = true
  hook.getKnowled.mock.resetCalls()
  listKnowledgeFolders.mock.resetCalls()
  fetchKnowledgeBaseById.mock.resetCalls()
  return {
    ...f, ...page, route, hook, myAccess, listKnowledgeFolders, fetchKnowledgeBaseById, waitForKnowledgeDeletion, batchQueryKnowledge,
    uploadOpen, api,
    settleDeletion: () => settle(),
  }
}

test('empty library actions wait for the current grant, storage and unfiltered folder counts', async t => {
  const { vm, hook } = await setup(t)
  hook.cardList.value = []
  hook.total.value = 0
  vm.folderTree = { folders: [], total_document_count: 0, root_document_count: 0 }
  assert.equal(vm.emptyLibrary, true)
  assert.equal(vm.needsStorageSetup, true)
  assert.equal(vm.showUpload, false)
  vm.kbInfo.storage_backend_id = 'local'
  assert.equal(vm.needsStorageSetup, false)
  assert.equal(vm.showUpload, true)
  vm.accessLoading = true
  assert.equal(vm.showUpload, false)
  vm.accessLoading = false
  vm.accessFailed = true
  assert.equal(vm.showUpload, false)
  assert.equal(vm.emptyLibrary, false)
  vm.accessFailed = false
  vm.selectedFolderPath = 'branch'
  assert.equal(vm.emptyLibrary, false)
  vm.selectedFolderPath = ''
  vm.docSearchKeyword = '流程'
  assert.equal(vm.emptyLibrary, false)
})

test('原件受限时隐藏图册，刷新失败时关闭阅读器并保留水印', async context => {
  const { vm, myAccess } = await setup(context)
  vm.bankAccess = { can_preview: true, can_manage: false, can_download: false, parsed_only: true, watermark: true }
  vm.activeKbTab = 'gallery'
  assert.equal(vm.shownKbTab, 'documents')
  myAccess.mock.mockImplementationOnce(async () => { throw new Error('offline') })
  vm.onBankAccessChanged()
  assert.equal(vm.bankAccess.watermark, true)
  await flush()
  assert.equal(vm.isCardDetails, false)
  assert.equal(vm.accessFailed, true)
  assert.equal(vm.canDownloadKnowledge, false)
  assert.equal(vm.bankAccess.watermark, true)
  vm.onBankAccessChanged()
  await flush()
  assert.equal(vm.accessFailed, false)
})

test('sharing opens one dialog with an access destination, while readers go straight to their permissions', async t => {
  const { vm } = await setup(t)
  vm.bankAccess = { can_manage: true, can_edit: true }
  assert.equal(vm.kbViewTabs.some((tab: { key: string }) => tab.key === 'access'), false)
  vm.handleShare()
  assert.equal(vm.shareDialogVisible, true)
  assert.equal(vm.shownKbTab, 'documents')
  vm.openAccess()
  assert.equal(vm.shareDialogVisible, false)
  assert.equal(vm.shownKbTab, 'access')

  vm.activeKbTab = 'gallery'
  vm.bankAccess = { can_manage: false, can_edit: false }
  vm.handleShare()
  assert.equal(vm.shareDialogVisible, false)
  assert.equal(vm.shownKbTab, 'access')

  vm.activeKbTab = 'gallery'
  vm.bankCanReshare = true
  vm.handleShare()
  assert.equal(vm.shareDialogVisible, true)
  assert.equal(vm.shownKbTab, 'gallery')
})

test('management keeps a stable position for managers and respects editor and reader permissions', async t => {
  const { vm } = await setup(t)
  const keys = () => Array.from(vm.kbViewTabs, (tab: { key: string }) => tab.key)
  vm.bankAccess = { can_manage: true, can_edit: true }
  assert.deepEqual(keys(), ['documents', 'gallery', 'management'])
  vm.kbInfo.document_policy = 1
  assert.deepEqual(keys(), ['documents', 'gallery', 'management'])
  vm.bankAccess = { can_manage: false, can_edit: true }
  assert.deepEqual(keys(), ['documents', 'gallery', 'management'])
  vm.kbInfo.document_policy = 0
  assert.deepEqual(keys(), ['documents', 'gallery'])
  vm.bankAccess.has_managed = true
  assert.deepEqual(keys(), ['documents', 'gallery', 'management'])
  vm.activeKbTab = 'management'
  vm.bankAccess = { can_manage: false, can_edit: false, has_managed: true }
  assert.equal(vm.shownKbTab, 'documents')
  assert.deepEqual(keys(), ['documents', 'gallery'])
})

test('document batch selection stays local and does not offer contextual AI chat', async t => {
  const f = await setup(t)
  f.hook.cardList.value = ['selected-a', 'selected-b'].map(id => ({ id, parse_status: 'completed' }))
  await flush()
  f.vm.toggleSelectAll(true)
  assert.deepEqual([...f.vm.selectedIds], ['selected-a', 'selected-b'])
  f.vm.handleBatchCancel()
  assert.equal(f.vm.selectedIds.size, 0)
  const {descriptor} = parse(readFileSync(new URL('./KnowledgeBase.vue', import.meta.url), 'utf8'))
  assert.match(descriptor.template!.content, /<DocumentBatchBar/)
  assert.doesNotMatch(descriptor.template!.content, /AssistantActionsButton|#assistant/)
})

test('refreshes files and folders for the open KB and ignores unrelated areas and KBs', async t => {
  const f = await setup(t)
  f.emit(change('knowledge.create_manual', { knowledge_base_id: ['other'] }))
  f.emit(change('agent.create'))
  t.mock.timers.tick(300)
  assert.equal(f.hook.getKnowled.mock.callCount(), 0)
  f.emit(change('knowledge.create_manual', { knowledge_base_id: ['kb'] }))
  f.emit(change('knowledge.rename_folder', { knowledge_base_id: ['kb'] }))
  t.mock.timers.tick(300)
  await flush()
  assert.equal(f.hook.getKnowled.mock.callCount(), 1)
  assert.equal(f.listKnowledgeFolders.mock.callCount(), 1)
  assert.equal(f.listKnowledgeFolders.mock.calls[0].arguments[0], 'kb')
  assert.equal(f.hook.getCardDetails.mock.callCount(), 0)
})

test('reloads KB metadata with force without adding file requests beyond the existing loader', async t => {
  const f = await setup(t)
  await f.vm.loadKnowledgeBaseInfo('kb', true)
  await flush()
  const fileRequests = f.hook.getKnowled.mock.callCount()
  f.hook.getKnowled.mock.resetCalls()
  f.fetchKnowledgeBaseById.mock.resetCalls()
  f.emit(change('knowledge_base.generate_profile', { knowledge_base_id: ['kb'] }))
  t.mock.timers.tick(300)
  await flush()
  assert.deepEqual(Array.from(f.fetchKnowledgeBaseById.mock.calls[0].arguments), ['kb', true])
  assert.equal(f.fetchKnowledgeBaseById.mock.callCount(), 1)
  assert.equal(f.hook.getKnowled.mock.callCount(), fileRequests)
})

for (const operation of ['knowledge.update', 'knowledge.reparse', 'knowledge.cancel_parse', 'chunk.update', 'chunk.revert']) {
  test(`refreshes the open document on ${operation}`, async t => {
    const f = await setup(t)
    f.emit(change(operation, { knowledge_id: ['doc'] }))
    t.mock.timers.tick(300)
    await flush()
    assert.equal(f.hook.getCardDetails.mock.callCount(), 1)
    assert.deepEqual(structuredClone(f.hook.getCardDetails.mock.calls[0].arguments[0]), { id: 'doc' })
    assert.equal(f.hook.getKnowled.mock.callCount(), 1)
    assert.equal(f.vm.isCardDetails, true)
  })
}

test('ignores chunk changes in another document outside this knowledge base', async t => {
  const f = await setup(t)
  f.emit(change('chunk.update', { knowledge_id: ['other-doc'] }))
  t.mock.timers.tick(300)
  assert.equal(f.hook.getCardDetails.mock.callCount(), 0)
  assert.equal(f.hook.getKnowled.mock.callCount(), 0)
})

test('closes a deleted drawer even when the same burst includes an update', async t => {
  const f = await setup(t)
  f.emit(change('knowledge.update', { knowledge_id: ['doc'] }))
  f.emit(change('knowledge.batch_delete', { knowledge_base_id: ['kb'], knowledge_id: ['doc'] }))
  t.mock.timers.tick(300)
  assert.equal(f.vm.isCardDetails, false)
  assert.equal(f.hook.getCardDetails.mock.callCount(), 0)
})

test('refreshes ID-only changes outside the loaded page without refreshing an unrelated drawer', async t => {
  const f = await setup(t)
  f.emit(change('knowledge.delete', { knowledge_id: ['unloaded-doc'] }))
  t.mock.timers.tick(300)
  assert.equal(f.hook.getKnowled.mock.callCount(), 1)
  assert.equal(f.hook.getCardDetails.mock.callCount(), 0)
  assert.equal(f.vm.isCardDetails, true)
})

test('reloads the list again once a delete the assistant started has finished', async t => {
  const f = await setup(t)
  f.emit(change('knowledge.delete', { knowledge_id: ['doc'] }))
  t.mock.timers.tick(300)
  await flush()
  assert.equal(f.vm.isCardDetails, false)
  assert.equal(f.hook.getKnowled.mock.callCount(), 1)
  assert.deepEqual(Array.from(f.waitForKnowledgeDeletion.mock.calls[0].arguments[0] as string[]), ['doc'])
  f.settleDeletion()
  await flush()
  assert.equal(f.hook.getKnowled.mock.callCount(), 2)
})

test('uses the current route when a queued change fires', async t => {
  const f = await setup(t)
  f.emit(change('knowledge.create_manual', { knowledge_base_id: ['kb'] }))
  f.route.params.kbId = 'other'
  await flush()
  f.hook.getKnowled.mock.resetCalls()
  f.vm.isCardDetails = false
  t.mock.timers.tick(300)
  assert.equal(f.hook.getKnowled.mock.callCount(), 0)
})

test('batch reparse preserves loaded pages and updates statuses without reloading the list', async t => {
  const f = await setup(t)
  f.hook.cardList.value = Array.from({ length: 70 }, (_, i) => ({ id: `doc-${i}`, parse_status: 'completed' }))
  await flush()
  const cards = f.hook.cardList.value
  f.vm.selectedIds = new Set(['doc-69'])
  await f.vm.confirmBatchReparse()
  await flush()
  assert.equal(cards[69].parse_status, 'pending')
  t.mock.timers.tick(1500)
  await flush()
  assert.equal(f.vm.pendingReparseAck.has('doc-69'), false)
  assert.equal(f.batchQueryKnowledge.mock.calls[0].arguments[0], 'ids=doc-69')
  assert.equal(f.batchQueryKnowledge.mock.calls[0].arguments[1], 'kb')
  assert.equal(f.hook.getKnowled.mock.callCount(), 0)
  assert.equal(f.hook.cardList.value, cards)
  assert.equal(cards.length, 70)
  assert.equal(f.vm.docListLoading, false)
})

test('an older batch acknowledgement timeout does not clear a newer batch', async t => {
  const f = await setup(t)
  f.hook.cardList.value = [
    { id: 'older', parse_status: 'completed' },
    { id: 'newer', parse_status: 'completed' },
  ]
  f.batchQueryKnowledge.mock.mockImplementation(async (query: string) => ({
    success: true,
    data: new URLSearchParams(query).getAll('ids').map(id => ({ id, parse_status: 'completed' })),
  }))
  f.vm.selectedIds = new Set(['older'])
  await f.vm.confirmBatchReparse()
  await flush()
  for (let i = 0; i < 15; i++) {
    t.mock.timers.tick(400)
    await flush()
  }
  f.vm.selectedIds = new Set(['newer'])
  await f.vm.confirmBatchReparse()
  await flush()
  for (let i = 0; i < 15; i++) {
    t.mock.timers.tick(400)
    await flush()
  }
  assert.equal(f.vm.pendingReparseAck.has('older'), false)
  assert.equal(f.vm.pendingReparseAck.has('newer'), true)
  assert.equal(f.hook.getKnowled.mock.callCount(), 0)
})

test('batch acknowledgement waits stop once their own IDs are acknowledged', async t => {
  const f = await setup(t)
  f.hook.cardList.value = [
    { id: 'older', parse_status: 'completed' },
    { id: 'newer', parse_status: 'completed' },
  ]
  f.batchQueryKnowledge.mock.mockImplementation(async () => ({
    success: true,
    data: [
      { id: 'older', parse_status: 'processing' },
      { id: 'newer', parse_status: 'completed' },
    ],
  }))
  f.vm.selectedIds = new Set(['older', 'newer'])
  await f.vm.confirmBatchReparse()
  await flush()
  assert.equal(f.vm.pendingReparseAck.has('older'), true)
  assert.equal(f.vm.pendingReparseAck.has('newer'), true)
  t.mock.timers.tick(1500)
  await flush()
  assert.equal(f.vm.pendingReparseAck.has('older'), false)
  assert.equal(f.vm.pendingReparseAck.has('newer'), true)
  assert.equal(f.hook.cardList.value[0].parse_status, 'processing')
  assert.equal(f.hook.cardList.value[1].parse_status, 'pending')
  assert.equal(f.hook.getKnowled.mock.callCount(), 0)
})

test('accepts a rebuild completed between polls after the bounded acknowledgement window', async t => {
  const f = await setup(t)
  f.hook.cardList.value = [{ id: 'doc', parse_status: 'completed' }]
  f.batchQueryKnowledge.mock.mockImplementation(async () => ({
    success: true, data: [{ id: 'doc', parse_status: 'completed' }],
  }))
  f.vm.selectedIds = new Set(['doc'])
  await f.vm.confirmBatchReparse()
  await flush()
  for (let i = 0; i < 29; i++) {
    t.mock.timers.tick(400)
    await flush()
  }
  assert.equal(f.hook.cardList.value[0].parse_status, 'pending')
  t.mock.timers.tick(400)
  await flush()
  assert.equal(f.vm.pendingReparseAck.has('doc'), false)
  t.mock.timers.tick(1500)
  await flush()
  assert.equal(f.hook.cardList.value[0].parse_status, 'completed')
  assert.equal(f.hook.getKnowled.mock.callCount(), 0)
})

test('a pending rebuild does not reload another folder or KB after navigation or unmount', async t => {
  const f = await setup(t)
  f.hook.cardList.value = [{ id: 'doc', parse_status: 'completed' }]
  f.vm.selectedIds = new Set(['doc'])
  await f.vm.confirmBatchReparse()
  await flush()
  f.vm.selectedFolderPath = '/other-folder'
  await flush()
  f.route.params.kbId = 'other'
  await flush()
  f.hook.getKnowled.mock.resetCalls()
  for (let i = 0; i < 5; i++) {
    t.mock.timers.tick(400)
    await flush()
  }
  f.close()
  for (let i = 0; i < 30; i++) {
    t.mock.timers.tick(400)
    await flush()
  }
  assert.equal(f.hook.getKnowled.mock.callCount(), 0)
})


test('loads more documents without a scroll event when the viewport is not filled', async t => {
  const f = await setup(t)
  f.vm.docListLoading = true
  f.vm.knowledgeScroll = { scrollTop: 0, scrollHeight: 1800, clientHeight: 1800 }
  f.hook.cardList.value = Array.from({ length: 35 }, (_, id) => ({ id: String(id), parse_status: 'completed' }))
  f.hook.total.value = 75
  f.hook.getKnowled.mock.mockImplementation(async () => {
    const start = f.hook.cardList.value.length
    f.hook.cardList.value.push(...Array.from({ length: Math.min(35, 75 - start) }, (_, id) => ({
      id: String(start + id), parse_status: 'completed',
    })))
  })
  f.vm.docListLoading = false
  await flush()
  assert.deepEqual(f.hook.getKnowled.mock.calls.map(call => call.arguments[0]?.page), [2, 3])

  f.vm.handleScroll()
  await flush()
  assert.equal(f.hook.getKnowled.mock.callCount(), 2)
})


test('does not loop on an empty page and retries the same page on scroll', async t => {
  const f = await setup(t)
  f.vm.docListLoading = true
  f.vm.knowledgeScroll = { scrollTop: 0, scrollHeight: 1800, clientHeight: 1800 }
  f.hook.total.value = 75
  f.vm.docListLoading = false
  await flush()
  assert.deepEqual(f.hook.getKnowled.mock.calls.map(call => call.arguments[0]?.page), [2])

  f.vm.handleScroll()
  f.vm.handleScroll()
  await flush()
  assert.deepEqual(f.hook.getKnowled.mock.calls.map(call => call.arguments[0]?.page), [2, 2])
})

test('suspended, failed and recovered access gate edits and pending confirmations', async t => {
  let resolveAccess!: (value: unknown) => void
  const f = await setup(t, { access: () => new Promise(resolve => { resolveAccess = resolve }) })
  Object.assign(f.vm.kbInfo, { storage_backend_id: 'local', summary_model_id: 'llm', embedding_model_id: 'emb' })
  const dropped = { detail: { kbId: 'kb', files: [{ name: 'a.txt' }] } }
  assert.equal(f.vm.accessReady, false)
  assert.equal(f.vm.canEdit, false)
  assert.equal(f.vm.canMutateKnowledge, false)
  assert.equal(f.vm.ensureDocumentKbReady(), false)
  f.vm.handleKnowledgeFileDrop(dropped)
  assert.equal(f.uploadOpen.mock.callCount(), 0)

  resolveAccess(editableAccess)
  await flush()
  assert.equal(f.vm.accessReady, true)
  assert.equal(f.vm.canEdit, true)
  assert.equal(f.vm.canMutateKnowledge, true)
  assert.equal(f.vm.ensureDocumentKbReady(), true)
  f.vm.handleKnowledgeFileDrop(dropped)
  await flush()
  assert.equal(f.uploadOpen.mock.callCount(), 1)

  let fail = true
  f.myAccess.mock.mockImplementation(async () => {
    if (fail) throw { $httpStatus: 503 }
    return editableAccess
  })
  f.vm.selectedIds = new Set(['doc'])
  f.vm.batchMode = true
  f.vm.batchTagDialogVisible = true
  f.vm.onBankAccessChanged()
  await flush()
  assert.equal(f.vm.selectedIds.size, 0)
  assert.equal(f.vm.batchMode, false)
  assert.equal(f.vm.batchTagDialogVisible, false)
  assert.equal(f.vm.canManage, false)
  assert.equal(f.vm.canShareLibrary, false)
  assert.equal(f.vm.accessFailed, true)
  assert.equal(f.vm.accessReady, false)
  assert.equal(f.vm.canEdit, false)
  assert.equal(f.vm.canMutateKnowledge, false)
  assert.equal(f.vm.ensureDocumentKbReady(), false)
  f.vm.selectedIds = new Set(['doc'])
  await f.vm.confirmBatchReparse()
  await f.vm.moveKnowledgeIntoFolder(['doc'], 'folder')
  await f.vm.handleFolderRename({ from: 'docs', to: 'archive' })
  f.vm.confirmDeleteKnowledge(0, f.hook.cardList.value[0])
  await f.vm.submitReparse('doc')
  await f.vm.onBatchTagConfirm([])
  await f.vm.handleUploadConfirmResult({ mode: 'file', files: [], urls: ['https://example.com'] })
  assert.equal(f.api.batchReparseKnowledge.mock.callCount(), 0)
  assert.equal(f.api.moveKnowledgeToFolder.mock.callCount(), 0)
  assert.equal(f.api.renameKnowledgeFolder.mock.callCount(), 0)
  assert.equal(f.api.delKnowledgeDetails.mock.callCount(), 0)
  assert.equal(f.api.reparseKnowledge.mock.callCount(), 0)
  assert.equal(f.api.updateKnowledgeTagBatch.mock.callCount(), 0)
  assert.equal(f.api.createKnowledgeFromURL.mock.callCount(), 0)

  fail = false
  f.vm.onBankAccessChanged()
  await flush()
  assert.equal(f.vm.accessReady, true)
  assert.equal(f.vm.canEdit, true)
  assert.equal(f.vm.canMutateKnowledge, true)
  f.vm.selectedIds = new Set(['doc'])
  await f.vm.confirmBatchReparse()
  await f.vm.moveKnowledgeIntoFolder(['doc'], 'folder')
  await f.vm.submitReparse('doc')
  assert.equal(f.api.batchReparseKnowledge.mock.callCount(), 1)
  assert.equal(f.api.moveKnowledgeToFolder.mock.callCount(), 1)
  assert.equal(f.api.reparseKnowledge.mock.callCount(), 1)
})

test('explicit readonly keeps read access while hiding edits', async t => {
  const readonly = await setup(t, { access: async () => readonlyAccess })
  assert.equal(readonly.vm.accessReady, true)
  assert.equal(readonly.vm.canEdit, false)
  assert.equal(readonly.vm.canMutateKnowledge, false)
  assert.equal(readonly.vm.canDownloadKnowledge, true)
  assert.equal(readonly.vm.ensureDocumentKbReady(), false)
})

test('native initial 404 keeps fallback edit permissions', async t => {
  const native = await setup(t, { access: async () => { throw { $httpStatus: 404 } } })
  assert.equal(native.vm.bankAccess, null)
  assert.equal(native.vm.accessFailed, false)
  assert.equal(native.vm.accessReady, true)
  assert.equal(native.vm.canEdit, true)
  assert.equal(native.vm.canMutateKnowledge, true)
})

test('editor-only grants keep single-document edits without enabling move or batch mutations', async t => {
  const f = await setup(t, { permission: 'editor', hasRole: () => false })
  assert.equal(f.vm.canEdit, true)
  assert.equal(f.vm.canMutateKnowledge, false)
  f.vm.selectedIds = new Set(['doc'])
  await f.vm.submitReparse('doc')
  await f.vm.moveKnowledgeIntoFolder(['doc'], 'folder')
  await f.vm.confirmBatchReparse()
  assert.equal(f.api.reparseKnowledge.mock.callCount(), 1)
  assert.equal(f.api.moveKnowledgeToFolder.mock.callCount(), 0)
  assert.equal(f.api.batchReparseKnowledge.mock.callCount(), 0)
})

test('route switches lock edits until the new grant resolves', async t => {
  const f = await setup(t)
  let resolveAccess!: (value: unknown) => void
  f.myAccess.mock.mockImplementationOnce(() => new Promise(resolve => { resolveAccess = resolve }))
  f.route.params.kbId = 'other'
  assert.equal(f.vm.accessReady, false)
  assert.equal(f.vm.canEdit, false)
  assert.equal(f.vm.canMutateKnowledge, false)
  await flush()
  assert.equal(f.vm.accessReady, false)
  f.vm.selectedIds = new Set(['doc'])
  await f.vm.confirmBatchReparse()
  assert.equal(f.api.batchReparseKnowledge.mock.callCount(), 0)
  resolveAccess(editableAccess)
  await flush()
  assert.equal(f.vm.accessReady, true)
  assert.equal(f.vm.canEdit, true)
  assert.equal(f.vm.canMutateKnowledge, true)
})
