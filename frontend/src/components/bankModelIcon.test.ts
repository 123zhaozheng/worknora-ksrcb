import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import test, { type TestContext } from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import { renderToString } from 'vue/server-renderer'
import { fixture } from '../test-utils/vueFixture.ts'

type ProviderCase = {
  ctor: string
  id: string
  /** Lobe file basename when the frontend ships the mark. */
  lobe?: string
  backend?: boolean
}

// Mirrors internal/models/providers/builtin.go (31 entries). The constructor
// column ties this table to builtin.go so adding/removing a provider fails
// here instead of silently falling through to the generic icon.
const PROVIDERS: ProviderCase[] = [
  { ctor: 'newAliyunProvider()', id: 'aliyun', lobe: 'alibabacloud' },
  { ctor: 'newAnthropicProvider()', id: 'anthropic', lobe: 'anthropic' },
  { ctor: 'newAzureOpenaiProvider()', id: 'azure_openai', lobe: 'azure' },
  { ctor: 'newCohereProvider()', id: 'cohere', lobe: 'cohere' },
  { ctor: 'newDeepseekProvider()', id: 'deepseek', lobe: 'deepseek' },
  { ctor: 'newGeminiProvider()', id: 'gemini', lobe: 'gemini' },
  { ctor: 'newGenericProvider()', id: 'generic' },
  { ctor: 'newGpustackProvider()', id: 'gpustack', backend: true },
  { ctor: 'newHuggingFaceTEIProvider()', id: 'huggingface_tei', lobe: 'huggingface' },
  { ctor: 'newHunyuanProvider()', id: 'hunyuan', lobe: 'hunyuan' },
  { ctor: 'newJinaProvider()', id: 'jina', lobe: 'jina' },
  { ctor: 'newLitellmProvider()', id: 'litellm', backend: true },
  { ctor: 'newLkeapProvider()', id: 'lkeap', lobe: 'tencentcloud' },
  { ctor: 'newLongcatProvider()', id: 'longcat', lobe: 'longcat' },
  { ctor: 'newMimoProvider()', id: 'mimo', lobe: 'xiaomimimo' },
  { ctor: 'newMinimaxProvider()', id: 'minimax', lobe: 'minimax' },
  { ctor: 'newModelscopeProvider()', id: 'modelscope', lobe: 'modelscope' },
  { ctor: 'newMoonshotProvider()', id: 'moonshot', lobe: 'moonshot' },
  { ctor: 'newNovitaProvider()', id: 'novita', lobe: 'novita' },
  { ctor: 'newNvidiaProvider()', id: 'nvidia', lobe: 'nvidia' },
  { ctor: 'newOpenaiProvider()', id: 'openai', lobe: 'openai' },
  { ctor: 'newOpenrouterProvider()', id: 'openrouter', lobe: 'openrouter' },
  { ctor: 'newPineconeProvider()', id: 'pinecone', backend: true },
  { ctor: 'newQianfanProvider()', id: 'qianfan', lobe: 'baiducloud' },
  { ctor: 'newQiniuProvider()', id: 'qiniu', lobe: 'qiniu' },
  { ctor: 'newRequestyProvider()', id: 'requesty', backend: true },
  { ctor: 'newRuncrateProvider()', id: 'runcrate', backend: true },
  { ctor: 'newSiliconflowProvider()', id: 'siliconflow', lobe: 'siliconcloud' },
  { ctor: 'newVolcengineProvider()', id: 'volcengine', lobe: 'volcengine' },
  { ctor: 'newWeKnoraCloudProvider()', id: 'weknoracloud', backend: true },
  { ctor: 'newZhipuProvider()', id: 'zhipu', lobe: 'zhipu' },
]

const LOBE_PATH = /^@lobehub\/icons-static-svg\/icons\/(\w+)\.svg$/

function dataIcon(label: string): string {
  return `data:image/svg+xml;base64,${Buffer.from(label, 'utf8').toString('base64')}`
}

function load(context: TestContext) {
  const host = fixture(context)
  const require = createRequire(import.meta.url)

  const providerIcons = host.evaluate(
    readFileSync(new URL('./providerIcons.ts', import.meta.url), 'utf8'),
    {},
    path => {
      const match = LOBE_PATH.exec(path)
      assert.ok(match, `unexpected lobe import: ${path}`)
      const file = require.resolve(path)
      assert.match(readFileSync(file, 'utf8'), /<svg/)
      return { __esModule: true, default: path }
    },
  )

  const backendIcons: Record<string, string> = {
    gpustack: dataIcon('backend-gpustack'),
    litellm: dataIcon('backend-litellm'),
    pinecone: dataIcon('backend-pinecone'),
    requesty: dataIcon('backend-requesty'),
    runcrate: dataIcon('backend-runcrate'),
    weknoracloud: dataIcon('backend-weknoracloud'),
  }
  const iconCalls: string[] = []

  const source = readFileSync(new URL('./BankModelIcon.vue', import.meta.url), 'utf8')
  const compiled = compileScript(parse(source).descriptor, { id: 'brand', inlineTemplate: true })
  const icon = host.evaluate(compiled.content, {
    vue,
    './providerIcons': providerIcons,
    '@/stores/modelProviders': {
      useModelProvidersStore: () => ({
        iconFor: (id?: string | null) => {
          if (id) iconCalls.push(id)
          return backendIcons[id || ''] || ''
        },
      }),
    },
  }).default

  const render = (props: Record<string, unknown>) => renderToString(vue.createSSRApp(icon, props))
  return { render, providerIcons, backendIcons, iconCalls }
}

test('builtin.go 的 31 个 provider 均有非兜底图标（generic 除外）', async context => {
  const builtinSource = readFileSync(new URL('../../../internal/models/providers/builtin.go', import.meta.url), 'utf8')
  const constructors = builtinSource.match(/new[A-Z]\w+Provider\(\)/g) || []
  assert.equal(constructors.length, 31)
  assert.deepEqual(new Set(constructors), new Set(PROVIDERS.map(row => row.ctor)))
  assert.equal(PROVIDERS.length, 31)
  assert.equal(new Set(PROVIDERS.map(row => row.id)).size, 31)

  const { render, providerIcons, backendIcons, iconCalls } = load(context)
  for (const row of PROVIDERS) {
    iconCalls.length = 0
    const html = await render({ provider: row.id, model: 'gpt-4' })
    if (row.lobe) {
      assert.equal(
        providerIcons.providerLobeIcon(row.id),
        `@lobehub/icons-static-svg/icons/${row.lobe}.svg`,
        `${row.id} should map to the ${row.lobe} lobe mark`,
      )
      assert.ok(html.includes(`/icons/${row.lobe}.svg`), `${row.id} should render ${row.lobe}.svg`)
      assert.doesNotMatch(html, /data:image/, `${row.id} must prefer its lobe mark`)
    } else if (row.backend) {
      assert.equal(providerIcons.providerLobeIcon(row.id), undefined, `${row.id} has no lobe mark`)
      assert.ok(html.includes(backendIcons[row.id]), `${row.id} should render the backend embedded icon`)
      assert.deepEqual(iconCalls, [row.id], `${row.id} should ask the provider catalog for its icon`)
      assert.doesNotMatch(html, /openai\.svg/, `${row.id} must not borrow the model family brand`)
    } else {
      assert.equal(row.id, 'generic')
      assert.match(html, /<svg/, 'generic provider renders the built-in generic fallback')
      assert.doesNotMatch(html, /<img|openai\.svg|gpt/, 'generic + gpt-4 must not impersonate OpenAI')
      assert.deepEqual(iconCalls, [], 'generic uses the built-in fallback, not a model-name lookup')
    }
  }
})

test('模型名前缀只在 provider 为空时使用，并补齐 minimax/ernie/doubao/llama/mistral/o 系列', async context => {
  const { render, providerIcons } = load(context)
  const cases: Array<[string, string]> = [
    ['vendor/qwen3-embedding', 'qwen'],
    ['MiniMax-M3', 'minimax'],
    ['hunyuan-turbo', 'hunyuan'],
    ['ernie-4.5-turbo-128k', 'wenxin'],
    ['doubao-1-5-pro-32k', 'doubao'],
    ['meta-llama/Llama-3.1-70B', 'meta'],
    ['llama-3.1-8b-instruct', 'meta'],
    ['mistral-large-latest', 'mistral'],
    ['gpt-4o-mini', 'openai'],
    ['o1-mini', 'openai'],
    ['o3-mini', 'openai'],
    ['o4-mini-high', 'openai'],
  ]
  for (const [model, file] of cases) {
    assert.equal(
      providerIcons.modelLobeIcon(model),
      `@lobehub/icons-static-svg/icons/${file}.svg`,
      `${model} should map to ${file}.svg`,
    )
    const html = await render({ provider: '', model })
    assert.ok(html.includes(`/icons/${file}.svg`), `${model} should render ${file}.svg`)
  }
  assert.equal(providerIcons.modelLobeIcon('unknown-model'), undefined)
})

test('generic 与自定义连接禁止按模型名冒充原厂，后端图标兜底含 overlay 自定义图标', async context => {
  const { render, backendIcons, iconCalls } = load(context)

  for (const provider of ['generic', 'my-gateway', 'vendor-custom']) {
    iconCalls.length = 0
    const html = await render({ provider, model: 'openai/gpt-4' })
    assert.match(html, /<svg/, `${provider} + openai/gpt-4 falls back to the generic mark`)
    assert.doesNotMatch(html, /<img|openai\.svg/, `${provider} must not borrow the OpenAI mark from the model name`)
    if (provider === 'generic') assert.deepEqual(iconCalls, [])
  }

  // An overlay provider id absent from both the lobe table and builtin.go
  // still gets its backend catalog icon, and still no model-name fallback.
  backendIcons['overlay-vendor'] = dataIcon('overlay-vendor')
  iconCalls.length = 0
  const overlay = await render({ provider: 'overlay-vendor', model: 'gpt-4' })
  assert.ok(overlay.includes(backendIcons['overlay-vendor']))
  assert.deepEqual(iconCalls, ['overlay-vendor'])
  assert.doesNotMatch(overlay, /openai\.svg/)
})

test('可选 icon 属性用于后端卡片，lobe 品牌优先，非 data:image 的地址被拒绝', async context => {
  const { render, backendIcons, providerIcons } = load(context)
  const explicit = dataIcon('explicit-custom')

  const card = await render({ provider: 'litellm', icon: explicit })
  assert.ok(card.includes(explicit))
  assert.ok(!card.includes(backendIcons.litellm))

  const generic = await render({ provider: 'generic', model: 'gpt-4', icon: explicit })
  assert.ok(generic.includes(explicit))
  assert.doesNotMatch(generic, /openai\.svg/)

  const lobeWins = await render({ provider: 'cohere', icon: explicit })
  assert.ok(lobeWins.includes('/icons/cohere.svg'))
  assert.ok(!lobeWins.includes(explicit), 'frontend lobe mark wins over the backend Cohere icon')

  const noProvider = await render({ provider: '', model: '', icon: explicit })
  assert.ok(noProvider.includes(explicit))

  assert.equal(providerIcons.validBackendIcon('https://evil.example/icon.svg'), '')
  assert.equal(providerIcons.validBackendIcon('javascript:alert(1)'), '')
  const rejected = await render({ provider: 'litellm', icon: 'https://evil.example/icon.svg' })
  assert.ok(rejected.includes(backendIcons.litellm), 'invalid explicit icon falls through to the catalog icon')
  const rejectedNoBackend = await render({ provider: 'overlay-missing', icon: 'https://evil.example/icon.svg' })
  assert.match(rejectedNoBackend, /<svg/)
  assert.doesNotMatch(rejectedNoBackend, /<img|evil\.example/)
})
