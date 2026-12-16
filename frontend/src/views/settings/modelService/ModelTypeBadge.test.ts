import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import { createI18n } from 'vue-i18n'
import zhCN from '../../../i18n/locales/zh-CN'
import { fixture } from '../../../test-utils/vueFixture.ts'

test('每类模型都显示对应的中文用途和图标，选择器中只显示图标', async context => {
  const source = readFileSync(new URL('./ModelTypeBadge.vue', import.meta.url), 'utf8')
  const script = compileScript(parse(source).descriptor, { id: 'model-type', inlineTemplate: true })
  const badge = fixture(context).evaluate(script.content, { vue }).default
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zhCN } })
  const render = (type: string, iconOnly: boolean) => {
    const app = vue.createSSRApp(badge, { type, iconOnly })
    app.use(i18n)
    app.component('KxzIcon', (props: { name: string }) => vue.h('svg', { 'data-icon': props.name }))
    return renderToString(app)
  }

  for (const [type, label, icon] of [
    ['KnowledgeQA', '语言模型', 'chat'],
    ['Embedding', '向量', 'layers'],
    ['Rerank', '重排', 'model-rank'],
    ['VLLM', '多模态', 'model-multimodal'],
  ]) {
    const full = await render(type, false)
    assert.ok(full.includes(label))
    assert.ok(full.includes(`data-icon="${icon}"`))
    const compact = await render(type, true)
    assert.ok(compact.includes(`data-icon="${icon}"`))
    assert.ok(!compact.includes(label))
  }
})
