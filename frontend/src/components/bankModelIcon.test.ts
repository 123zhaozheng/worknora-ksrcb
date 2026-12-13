import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import { fixture } from '../test-utils/vueFixture.ts'

test('本地商标按厂商或模型匹配，自定义连接不冒充原厂', async context => {
  const require = createRequire(import.meta.url)
  const source = readFileSync(new URL('./BankModelIcon.vue', import.meta.url), 'utf8')
  const compiled = compileScript(parse(source).descriptor, { id: 'brand', inlineTemplate: true })
  const icon = fixture(context).evaluate(compiled.content, { vue }, path => {
    assert.match(path, /^@lobehub\/icons-static-svg\/icons\/\w+\.svg$/)
    assert.match(readFileSync(require.resolve(path), 'utf8'), /<svg/)
    return { __esModule: true, default: path }
  }).default
  const render = (provider: string, model = '') => renderToString(vue.createSSRApp(icon, { provider, model }))
  for (const [vendor, file] of [['openai', 'openai'], ['Claude', 'claude'], ['Gemini', 'gemini'],
    ['deepseek', 'deepseek'], ['zhipu', 'zhipu'], ['aliyun', 'alibabacloud']]) {
    assert.ok((await render(vendor)).includes(`/${file}.svg`))
  }
  assert.match(await render('', 'vendor/qwen3-embedding'), /qwen\.svg/)
  assert.match(await render('generic', 'gpt-4'), /<svg/)
  assert.match(await render('未知厂商'), /<svg/)
})
