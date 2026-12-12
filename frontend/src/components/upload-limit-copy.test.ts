import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { createI18n } from 'vue-i18n'

import zhCN from '../i18n/locales/zh-CN.ts'

const messages = {
  'zh-CN': zhCN,
}

test('knowledge upload hints interpolate the configured limit in every locale', () => {
  const size = 73

  for (const locale of Object.keys(messages)) {
    const i18n = createI18n({ legacy: false, locale, messages })
    const pdfDoc = i18n.global.t('knowledgeBase.pdfDocFormat', { size })
    const textMarkdown = i18n.global.t('knowledgeBase.textMarkdownFormat', { size })
    const documentLimit = i18n.global.t('knowledgeBase.documentSizeLimit', { size })

    assert.match(pdfDoc, /73/, `${locale}: pdf/doc hint`)
    assert.match(textMarkdown, /73/, `${locale}: text/markdown hint`)
    assert.match(documentLimit, /73/, `${locale}: document limit`)
  }
})

test('the drag overlay passes the runtime limit to both format hints', () => {
  const source = readFileSync(new URL('./upload-mask.vue', import.meta.url), 'utf8')
  assert.match(source, /import \{ MAX_FILE_SIZE_MB \} from '@\/utils'/)
  assert.match(source, /\$t\('knowledgeBase\.pdfDocFormat', \{ size: MAX_FILE_SIZE_MB \}\)/)
  assert.match(source, /\$t\('knowledgeBase\.textMarkdownFormat', \{ size: MAX_FILE_SIZE_MB \}\)/)
})

test('only editors see the upload hint and runtime size limit in an empty library', () => {
  const source = readFileSync(new URL('./empty-knowledge.vue', import.meta.url), 'utf8')
  const description = source.match(/<template v-if="canEdit" #description>([\s\S]*?)<\/template>/)?.[1]
  assert.ok(description)
  assert.match(source, /import \{ MAX_FILE_SIZE_MB \} from '@\/utils'/)
  assert.match(description, /knowledgeBase\.emptyKnowledgeDragDrop/)
  assert.match(description, /\$t\('knowledgeBase\.documentSizeLimit', \{ size: MAX_FILE_SIZE_MB \}\)/)
})
