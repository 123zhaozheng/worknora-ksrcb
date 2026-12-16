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

const LOBE_PATH = /^@lobehub\/icons-static-svg\/icons\/([\w-]+)\.svg$/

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
      const svg = readFileSync(file, 'utf8')
      assert.match(svg, /<svg [^>]*fill="currentColor"/, path)
      assert.doesNotMatch(svg, /(?:fill|stroke)="(?!currentColor"|none")|gradient/i, path)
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
      assert.doesNotMatch(html, /<image|openai\.svg|gpt/, 'generic + gpt-4 must not impersonate OpenAI')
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
    assert.doesNotMatch(html, /<image|openai\.svg/, `${provider} must not borrow the OpenAI mark from the model name`)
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
  assert.doesNotMatch(rejectedNoBackend, /<image|evil\.example/)
})

test('family 模式按真实型号优先匹配模型家族，适配 generic/电信网关聚合', async context => {
  const { render, iconCalls } = load(context)
  const cases: Array<[string, string, string]> = [
    ['generic', 'deepseek-v4.1-flash-new', 'deepseek'],
    ['generic', 'Qwen/Qwen3-Rerank', 'qwen'],
    ['generic', 'TEXT-EMBEDDING-V3', 'qwen'],
    ['telecom-gateway', 'vendor/DeepSeek-V4.1-Flash-New', 'deepseek'],
    ['generic', 'Pro/Qwen/QWEN3-RERANK', 'qwen'],
    ['volcengine', 'deepseek-v4-1-flash-260910', 'deepseek'],
    ['siliconflow', 'Pro/Qwen/Qwen3-Rerank', 'qwen'],
  ]
  for (const [provider, model, file] of cases) {
    iconCalls.length = 0
    const html = await render({ provider, model, family: true })
    assert.ok(html.includes(`/icons/${file}.svg`), `${provider} + ${model} should render ${file}.svg`)
    assert.equal((html.match(/<image\b/g) || []).length, 1, model)
    assert.match(html, /<rect [^>]*fill="currentColor"/)
    assert.match(html, /mask-type="alpha"/)
    assert.doesNotMatch(html, /https?:\/\//, 'family marks stay local and never request a remote asset')
    assert.deepEqual(iconCalls, [], 'family lookup should not query the provider catalog')
  }
})

test('能力服务商的图标只按连接标识匹配，不把模型名当成服务商', async context => {
  const { render, providerIcons } = load(context)
  for (const id of ['ppio', 'vllm']) {
    const html = await render({ provider: id.toUpperCase() })
    assert.ok(html.includes('/icons/' + id + '.svg'))
    assert.match(html, /fill="currentColor"/)
    assert.equal(providerIcons.modelFamilyIcon(id + '-model'), undefined)
    assert.equal(providerIcons.modelLobeIcon(id + '-model'), undefined)
  }
})

test('目录镂空规则不影响所托管的模型；未知模型和未知网关使用不同的本地图形', async context => {
  const { render } = load(context)
  const logo = await render({ provider: 'gpustack', model: 'DeepSeek-V4.1', family: true })
  assert.match(logo, /deepseek\.svg/)
  assert.match(logo, /mask-type="alpha"/)
  assert.doesNotMatch(logo, /class="cutout"/)
  const model = await render({ provider: 'generic', family: true })
  const gateway = await render({ provider: 'generic' })
  assert.notEqual(model, gateway)
  for (const html of [model, gateway]) {
    assert.match(html, /focusable="false"/)
    assert.match(html, /stroke="currentColor"/)
    assert.doesNotMatch(html, /<image|<img/)
  }
})

test('模型家族映射覆盖命名空间、大小写及常见聚合模型', async context => {
  const { providerIcons } = load(context)
  const cases: Array<[string, string]> = [
    ['deepseek-ai/DeepSeek-V4.1-Flash-New', 'deepseek'],
    ['Qwen/Qwen3-Embedding-8B', 'qwen'],
    ['gpt-4o-mini', 'openai'],
    ['qwq-plus', 'qwen'],
    ['gemma-4-31b-it', 'gemma'],
    ['ZhipuAI/GLM-4.6', 'zhipu'],
    ['zai-org/chatglm3-6b', 'chatglm'],
    ['moonshotai/Kimi-K2.6', 'kimi'],
    ['x-ai/grok-4.6', 'grok'],
    ['baai/bge-m3', 'baai'],
    ['nvidia/llama-nemotron-rerank-vl-1b-v2', 'nvidia'],
    ['MiniMaxAI/MiniMax-M2.5', 'minimax'],
    ['cohere/command-r-plus', 'cohere'],
    ['voyage-3-large', 'voyage'],
    ['LongCat-Flash-Chat', 'longcat'],
  ]
  for (const [model, file] of cases) {
    assert.equal(
      providerIcons.modelFamilyIcon(model),
      `@lobehub/icons-static-svg/icons/${file}.svg`,
      `${model} should map to ${file}.svg`,
    )
  }
  assert.equal(providerIcons.modelFamilyIcon(''), undefined)
  assert.equal(providerIcons.modelFamilyIcon('vendor/'), undefined)
  assert.equal(providerIcons.modelFamilyIcon('qwen/'), undefined)
  assert.equal(providerIcons.modelLobeIcon(''), undefined)
  assert.equal(providerIcons.modelLobeIcon('vendor/'), undefined)
})

test('text-embedding 型号精确区分通义与 OpenAI，不按通用前缀猜测厂商', async context => {
  const { render, providerIcons } = load(context)

  for (const model of ['text-embedding-v3', 'Text-Embedding-V3', 'dashscope/text-embedding-v3', 'text-embedding-v4']) {
    const mark = providerIcons.modelFamilyIcon(model)
    assert.equal(
      mark,
      '@lobehub/icons-static-svg/icons/qwen.svg',
      `${model} should match the exact Tongyi text-embedding family`,
    )
  }

  for (const model of ['text-embedding-3-small', 'openai/text-embedding-3-large', 'text-embedding-ada-002']) {
    const mark = providerIcons.modelFamilyIcon(model)
    assert.equal(
      mark,
      '@lobehub/icons-static-svg/icons/openai.svg',
      `${model} should match OpenAI text-embedding`,
    )
  }

  for (const model of [
    'text-embedding-v9',
    'text-embedding-3',
    'text-embedding-3-custom',
    'text-embedding-custom',
    'text-embedding-v3-preview',
    'embedding-v1',
    'embedding-3',
    'multimodal-embedding-v1',
  ]) {
    assert.equal(providerIcons.modelFamilyIcon(model), undefined, `${model} must stay unassigned`)
  }

  const tongyi = await render({ provider: 'generic', model: 'dashscope/text-embedding-v3', family: true })
  assert.ok(tongyi.includes('/icons/qwen.svg'))
  assert.match(tongyi, /fill="currentColor"/)
  assert.doesNotMatch(tongyi, /<img |<span/)

  const unknown = await render({ provider: 'generic', model: 'text-embedding-custom', family: true })
  assert.match(unknown, /<svg/)
  assert.match(unknown, /stroke="currentColor"/)
  assert.doesNotMatch(unknown, /<image|\/icons\//)
})

test('family 模式优先于 provider，未知家族不猜测并保留中性或后端兜底', async context => {
  const { render, backendIcons, iconCalls } = load(context)

  const familyWins = await render({ provider: 'deepseek', model: 'qwen3-rerank', family: true })
  assert.ok(familyWins.includes('/icons/qwen.svg'))
  assert.ok(!familyWins.includes('/icons/deepseek.svg'))

  iconCalls.length = 0
  const genericUnknown = await render({ provider: 'generic', model: 'mystery-model-v1', family: true })
  assert.match(genericUnknown, /<svg/)
  assert.match(genericUnknown, /stroke="currentColor"/)
  assert.doesNotMatch(genericUnknown, /<image|\/icons\//)
  assert.deepEqual(iconCalls, [])

  const ambiguousEmbedding = await render({ provider: 'generic', model: 'embedding-v1', family: true })
  assert.match(ambiguousEmbedding, /<svg/)
  assert.doesNotMatch(ambiguousEmbedding, /<image|\/icons\//)

  // Default provider semantics stay strict: without the explicit family opt-in,
  // a generic gateway never borrows a model-family logo from the model name.
  iconCalls.length = 0
  const genericDefault = await render({ provider: 'generic', model: 'deepseek-v4.1-flash-new' })
  assert.match(genericDefault, /<svg/)
  assert.doesNotMatch(genericDefault, /<image|deepseek\.svg/)
  assert.deepEqual(iconCalls, [])

  backendIcons['family-overlay'] = dataIcon('family-overlay')
  iconCalls.length = 0
  const overlay = await render({ provider: 'family-overlay', model: 'opaque-model', family: true })
  assert.ok(overlay.includes(backendIcons['family-overlay']))
  assert.deepEqual(iconCalls, ['family-overlay'])
  assert.doesNotMatch(overlay, /openai\.svg/)
})

test('服务商与模型用 currentColor 绘制，保留目录图标的白色镂空', async context => {
  const { render } = load(context)
  for (const props of [
    { provider: 'openai' },
    { model: 'gpt-4o', family: true },
    { model: 'qwen3-rerank', family: true },
    { model: 'deepseek-chat', family: true },
    { provider: 'runcrate' },
  ]) {
    const html = await render(props)
    assert.match(html, /mask-type="alpha"/)
    assert.match(html, /fill="currentColor"/)
    assert.doesNotMatch(html, /-color\.svg|bank-brand--dark|<img /)
  }
  for (const provider of ['gpustack', 'litellm', 'pinecone', 'requesty', 'weknoracloud']) {
    const html = await render({ provider })
    assert.match(html, /mask-type="luminance"/)
    assert.match(html, /fill="currentColor"/)
    assert.match(html, /class="cutout"/)
  }
})
