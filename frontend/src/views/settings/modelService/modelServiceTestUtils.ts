import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import type { TestContext } from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import * as vueI18n from 'vue-i18n'
import { createI18n } from 'vue-i18n'
import type { Connection, ConnectionModel, ConnectionModelType } from '@/api/bankModelService'
import zhCN from '../../../i18n/locales/zh-CN'
import { fixture, flush } from '../../../test-utils/vueFixture.ts'

export { flush }

export type TestModel = ConnectionModel & {
  top_p?: number
  api_key?: string
  [key: string]: unknown
}
export type TestConnection = Connection & {
  api_key?: string
  [key: string]: unknown
}

export function testFixture(context: TestContext) {
  const host = fixture(context)
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': zhCN },
  })
  const i18nModule = { ...vueI18n, useI18n: () => i18n.global }

  function mountWithWebGlobals(
    file: URL,
    dependencies: Record<string, unknown>,
    props: Record<string, unknown>,
  ) {
    const { descriptor } = parse(readFileSync(file, 'utf8'), { filename: file.pathname })
    const script = compileScript(descriptor, { id: 'model-service-test' }).content
      .replace('__expose();', '')
      .replace('return __returned__', '__expose(__returned__); return __returned__')
    const require = createRequire(file)
    const component = host.evaluate(`const URL = require('__web').URL;\n${script}`, {
      vue,
      '@/utils/assistantDataChange': host.dataChange,
      __web: { URL },
      'vue-i18n': i18nModule,
      ...dependencies,
    }, (name: string) => {
      if (name.endsWith('.vue')) return { default: {} }
      if (name.startsWith('.')) return require(name)
      throw new Error(`Unexpected component dependency: ${name}`)
    }).default
    return host.mount(component, props)
  }

  function mount(
    file: URL,
    dependencies: Record<string, unknown>,
    props: Record<string, unknown>,
    options: { webGlobals?: boolean } = {},
  ) {
    const mounted = options.webGlobals
      ? mountWithWebGlobals(file, dependencies, props)
      : host.component(file, { 'vue-i18n': i18nModule, ...dependencies }, props)
    return { vm: mounted.vm.$.setupState }
  }

  return { i18n, mount }
}

export function makeModel(
  name: string,
  type: ConnectionModelType,
  extra: Partial<TestModel> = {},
): TestModel {
  return {
    id: `model-${name}`,
    name,
    display_name: name,
    type,
    dimension: type === 'Embedding' ? 1024 : undefined,
    context_window: type === 'Embedding' ? undefined : 8192,
    max_output_tokens: type === 'Embedding' ? undefined : 2048,
    temperature: type === 'KnowledgeQA' ? 0.2 : undefined,
    status: 'active',
    deletable: true,
    check: { ok: true, at: '2026-12-15T08:00:00Z', latency_ms: 12 },
    usage: { libraries: 0, default_for: [] },
    locked_fields: [],
    ...extra,
  }
}

export function makeConnection(
  models: ConnectionModel[] = [],
  extra: Partial<TestConnection> = {},
): TestConnection {
  return {
    id: 'conn-1',
    scope: 'bank',
    provider: 'generic',
    display_name: '智云网关',
    base_url: 'https://gateway.example/v1',
    models_url: 'https://gateway.example/v1/models',
    enabled: true,
    key_configured: true,
    editable: true,
    deletable: true,
    models,
    ...extra,
  }
}

export function plain<T>(value: T): T {
  return JSON.parse(JSON.stringify(value))
}
