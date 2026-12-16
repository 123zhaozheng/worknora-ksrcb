import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import { fixture } from '../../test-utils/vueFixture.ts'
import { classificationOf } from './classification.ts'

test('密级只为内部及以上显示锁，未标注不暗示限制或公开；完成状态不依赖颜色', async context => {
  const host = fixture(context)
  const load = (name: string, imports: Record<string, unknown>) => {
    const { descriptor } = parse(readFileSync(new URL('./' + name + '.vue', import.meta.url), 'utf8'))
    const { content } = compileScript(descriptor, { id: name, inlineTemplate: true })
    return host.evaluate(content, { vue, ...imports }).default
  }
  const badge = load('StatusBadge', {})
  const classification = load('ClassificationBadge', {
    './classification': { classificationOf }, './StatusBadge.vue': { default: badge, __esModule: true },
  })
  const render = (component: vue.Component, props: Record<string, unknown>) => {
    const app = vue.createSSRApp(component, props)
    app.component('KxzIcon', vue.defineComponent({ render: () => vue.h('i') }))
    return renderToString(app)
  }
  for (const level of ['公开', '内部', '秘密', '机密', undefined]) {
    const html = await render(classification, { source: { classification: level } })
    assert.ok(html.includes(level ?? '未标注'))
    assert.equal(html.includes('name="lock-on"'), Boolean(level && level !== '公开'))
  }
  assert.doesNotMatch(await render(badge, { label: '按文档定级' }), /lock-on/)
  assert.match(await render(badge, { label: '已发布' }), /name="check".*已发布/)
  assert.match(await render(badge, { label: '待处理' }), /data-tone="pending".*待处理/)
  assert.match(await render(badge, { label: '解析失败' }), /data-tone="danger".*解析失败/)
})
