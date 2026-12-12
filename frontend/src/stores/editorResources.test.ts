import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import * as vue from 'vue'
import * as pinia from 'pinia'
import * as resources from './resourceCache.ts'
import * as access from './storageEngineAccess.ts'
import { fixture } from '../test-utils/vueFixture.ts'

function setup(t: TestContext, admin = false) {
  const capabilities: Record<string, unknown> = {}
  const info = { graph_database_engine: undefined as unknown }
  const system = {
    getDeploymentCapabilities: t.mock.fn(async () => ({ data: { capabilities } })),
    getSystemInfo: t.mock.fn(async () => ({ data: info })),
    getStorageEngineConfig: t.mock.fn(async () => ({ data: { default_provider: 's3' } })),
    getStorageEngineStatus: t.mock.fn(async () => ({ data: { engines: [{ name: 's3' }] } })),
  }
  const { useEditorResourcesStore } = fixture(t).evaluate(readFileSync(new URL('./editorResources.ts', import.meta.url), 'utf8'), {
    vue, pinia, '@/api/system': system, '@/stores/auth': { useAuthStore: () => ({ isSystemAdmin: admin }) },
    './resourceCache': resources, './storageEngineAccess': access,
  })
  const root = pinia.createPinia()
  t.after(() => pinia.disposePinia(root))
  return { store: useEditorResourcesStore(root), capabilities, info, system }
}

test('the knowledge editor uses only public capability metadata for non-admins', async t => {
  const { store, capabilities, system } = setup(t)
  for (const flag of [undefined, false, true]) {
    capabilities['knowledge.graph'] = { supported: flag }
    await Promise.all([store.ensureGraphAvailability(), store.ensureGraphAvailability()])
    assert.equal(store.graphEnabled, flag ?? null)
  }
  assert.equal(system.getDeploymentCapabilities.mock.callCount(), 3)
  await store.ensureStorageEngine()
  assert.equal(system.getSystemInfo.mock.callCount(), 0)
  assert.equal(system.getStorageEngineConfig.mock.callCount(), 0)
  assert.equal(system.getStorageEngineStatus.mock.callCount(), 0)
  store.invalidate()
  assert.equal(store.graphEnabled, null)
})

test('admin keeps legacy engine detection while upgrading, including invalid responses', async t => {
  const { store, capabilities, info } = setup(t, true)
  for (const value of [undefined, null, false, 42, '', '   ', 'Neo4j', 'Memgraph', ' FutureEngine ', 'Not Enabled']) {
    info.graph_database_engine = value
    await store.ensureGraphAvailability()
    const expected = typeof value === 'string' && value.trim() ? value !== 'Not Enabled' : null
    assert.equal(store.graphEnabled, expected)
  }
  capabilities['knowledge.graph'] = { supported: true }
  await store.ensureGraphAvailability(true)
  assert.equal(store.graphEnabled, true)
  await store.ensureStorageEngine()
  assert.equal(store.resolveUsableStorageProvider(), 's3')
})
