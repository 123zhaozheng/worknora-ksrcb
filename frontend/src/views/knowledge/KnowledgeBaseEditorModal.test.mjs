import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

const source = readFileSync(new URL('./KnowledgeBaseEditorModal.vue', import.meta.url), 'utf8')

test('knowledge-only settings never mount external sync and resolve old section links against visible items', () => {
  assert.doesNotMatch(source, /DataSourceSettings|['"]datasource['"]|@\/api\/datasource/i)
  const body = source.match(/function focusVisibleSection\(section: string\) \{([\s\S]+?)\n\}/)?.[1]
  assert.ok(body)
  const focus = new Function('section', 'navItems', 'currentSection', body)
  const current = { value: 'models' }
  const items = { value: ['basic', 'models', 'parser', 'storage', 'activity'].map(key => ({ key })) }
  for (const [section, expected] of [['parser', 'parser'], ['storage', 'storage'], ['activity', 'activity'], ['datasource', 'basic'], ['faq', 'basic']]) {
    focus(section, items, current)
    assert.equal(current.value, expected)
  }
  assert.match(source, /if \(section\) focusVisibleSection\(section\)/)
  assert.match(source, /focusVisibleSection\(initialSection\)/)
})

test('editing a knowledge base closes the editor after a successful save', () => {
  assert.match(source, /emit\('success', kbId\)\s*handleClose\(\)/)
})

test('the first successful create stays open for follow-up configuration', () => {
  const createBranch = source.match(
    /if \(editorMode\.value === 'create'\) \{([\s\S]*?)^\s{4}\} else \{/m
  )?.[1]

  assert.ok(createBranch, 'expected to find the create branch')
  assert.doesNotMatch(createBranch, /handleClose\(\)/)
  assert.match(createBranch, /savedKbId\.value = createdKbId/)
})

test('save button labels distinguish create from save-and-close', () => {
  assert.match(
    source,
    /const saveButtonLabel = computed\(\(\) =>\s*editorMode\.value === 'create'\s*\? t\('knowledgeEditor\.buttons\.create'\)\s*: t\('knowledgeEditor\.buttons\.saveAndClose'\)\s*\)/
  )
})

test('shows a post-create hint after the first successful save', () => {
  assert.match(source, /const isPostCreateSession = computed\(\(\) => !!savedKbId\.value\)/)
  assert.match(source, /settings-footer-note/)
  assert.match(source, /knowledgeEditor\.postCreateHint\.followUpDesc/)
})

test('create mode seeds the full default image actions table', () => {
  // Regression: an empty imageActions in initFormData made the attribute panel
  // read `undefined.ocr.on` the moment the attribute switch was turned on in the
  // create dialog, crashing the modal.
  const initBlock = source.match(/const initFormData[\s\S]*?imageActions: ([^,]+),/)?.[1]
  assert.ok(initBlock, 'expected to find imageActions in initFormData')
  assert.match(initBlock, /mergeImageActions\(\)/)
})

test('edit mode forwards image_processing_config in the update payload', () => {
  // Regression: the edit branch built data.image_processing_config but never
  // put it into updateConfig, so KB-editor changes to the image classification
  // settings were silently dropped (create worked, later edits did not).
  const editBranch = source.match(
    /(\/\/ 编辑模式：分别更新基本信息[\s\S]*?await updateKnowledgeBase\(kbId, \{)/
  )?.[1]
  assert.ok(editBranch, 'expected to find the edit-mode update block')
  assert.match(editBranch, /if \(data\.image_processing_config\) \{\s*updateConfig\.image_processing_config = data\.image_processing_config\s*\}/)
})

test('Wiki auto-generation setting defaults on, loads from the KB, and is submitted', () => {
  assert.match(source, /autoGenerate: true/)
  assert.match(source, /autoGenerate: kb\.wiki_config\?\.auto_generate \?\? true/)
  assert.match(source, /auto_generate: formData\.value\.wikiConfig\?\.autoGenerate \?\? true/)
  assert.match(source, /auto_generate: formData\.value\.wikiConfig\.autoGenerate \?\? true/)
  assert.match(source, /knowledgeEditor\.wiki\.autoGenerateLabel/)
  assert.match(source, /knowledgeEditor\.wiki\.autoGenerateTip/)
})

test('basic info places name and description ahead of indexing and Wiki rules', () => {
  const basic = source.match(/<!-- 基本信息 -->([\s\S]*?)<!-- 模型配置 -->/)?.[1]
  assert.ok(basic)
  const type = basic.indexOf('knowledgeEditor.basic.typeDescription')
  const name = basic.indexOf('data-guide="kb-create-name"')
  const description = basic.indexOf('knowledgeEditor.basic.descriptionLabel')
  const indexing = basic.indexOf('knowledgeEditor.indexing.title')
  assert.ok(type >= 0 && name > type && description > name && indexing > description)
})

test('locked indexing strategies render a compact read-only row with the lock reason', () => {
  const lockedStart = source.indexOf('v-if="isIndexingLocked" class="indexing-locked-row"')
  const unlockedStart = source.indexOf('v-else class="indexing-checks"')
  assert.ok(lockedStart >= 0 && unlockedStart > lockedStart)
  const lockedRow = source.slice(lockedStart, unlockedStart)
  assert.match(lockedRow, /knowledgeEditor\.indexing\.searchTitle/)
  assert.match(lockedRow, /knowledgeEditor\.indexing\.wikiTitle/)
  assert.match(lockedRow, /knowledgeEditor\.indexing\.lockedTip/)
  assert.doesNotMatch(lockedRow, /@click|t-checkbox/)
  const rowStyle = source.match(/^\.indexing-locked-row \{([\s\S]*?)^\}/m)?.[1]
  assert.ok(rowStyle)
  assert.match(rowStyle, /min-height: 52px/)
})

test('Wiki long-form rules stay collapsed until 百科生成规则 is expanded', () => {
  assert.match(source, /const wikiRulesOpen = ref\(false\)/)
  const reset = source.match(/const resetState = \(\) => \{([\s\S]*?)\n\}/)?.[1]
  assert.ok(reset)
  assert.match(reset, /wikiRulesOpen\.value = false/)

  const block = source.match(/class="form-item wiki-rules-block"([\s\S]*?)<!-- AI 生成的知识库描述/)?.[1]
  assert.ok(block)
  assert.match(block, /:aria-expanded="wikiRulesOpen"/)
  assert.match(block, /<span>百科生成规则<\/span>/)
  const panel = block.match(/<div v-if="wikiRulesOpen" id="wiki-generation-rules" class="wiki-rules-panel">([\s\S]*)$/)?.[1]
  assert.ok(panel)
  assert.match(panel, /v-model="formData\.wikiConfig\.contentInstructions"/)
  assert.match(panel, /v-model="formData\.wikiConfig\.extractionInstructions"/)
  assert.match(panel, /:maxlength="4000"/)
})

test('image and audio off states keep one compact switch row within bounded content width', () => {
  const multimodal = source.match(/<!-- 多模态配置 -->([\s\S]*?)<!-- 音频处理（ASR）设置 -->/)?.[1]
  const asr = source.match(/<!-- 音频处理（ASR）设置 -->([\s\S]*?)<!-- 知识图谱 -->/)?.[1]
  assert.ok(multimodal && asr)
  assert.match(multimodal, /<div v-if="formData\.multimodalConfig\.enabled" class="section-header">/)
  assert.match(multimodal, /'setting-row--compact': !formData\.multimodalConfig\.enabled/)
  assert.match(multimodal, /knowledgeEditor\.multimodal\.description/)
  assert.match(asr, /<div v-if="formData\.asrConfig\.enabled" class="section-header">/)
  assert.match(asr, /'setting-row--compact': !formData\.asrConfig\.enabled/)
  assert.match(asr, /knowledgeEditor\.asr\.desc/)

  const sectionStyle = source.match(/\.section \{([\s\S]*?)\n\}/)?.[1]
  assert.ok(sectionStyle)
  assert.match(sectionStyle, /max-width: 760px/)
})
