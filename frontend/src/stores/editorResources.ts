import { defineStore } from 'pinia'
import { ref } from 'vue'
import {
  getStorageEngineConfig,
  getStorageEngineStatus,
  getDeploymentCapabilities,
  getParserEngines,
  getSystemInfo,
  type StorageEngineStatusItem,
  type ParserEngineInfo,
} from '@/api/system'
import { useAuthStore } from '@/stores/auth'
import { isStorageConfigDenied } from './storageEngineAccess'
import { createCachedResource } from './resourceCache'

export function pickUsableStorageProvider(
  candidate: string | undefined,
  engines: StorageEngineStatusItem[],
  allowedProviders: string[],
): string {
  const provider = candidate?.trim() || ''
  const isUsable = (name: string) => {
    if (!name) return false
    const status = engines.find((item) => item.name === name)
    if (status) return status.allowed !== false && status.available !== false
    if (engines.length > 0) return false
    if (allowedProviders.length > 0) return allowedProviders.includes(name)
    return false
  }

  if (isUsable(provider)) return provider
  const fallback = engines.find((item) => item.allowed !== false && item.available !== false)?.name
  if (fallback) return fallback
  return allowedProviders[0] || provider || 'local'
}

type EditorResourceKey = 'storageEngine' | 'parserEngines' | 'graphAvailability'

export const useEditorResourcesStore = defineStore('editorResources', () => {
  const storageConfig = ref<Awaited<ReturnType<typeof getStorageEngineConfig>>['data'] | null>(null)
  const storageStatus = ref<StorageEngineStatusItem[]>([])
  const storageAllowedProviders = ref<string[]>([])
  const parserEngines = ref<ParserEngineInfo[]>([])
  const graphEnabled = ref<boolean | null>(null)

  const storageEngineResource = createCachedResource(
    async () => {
      if (!useAuthStore().isSystemAdmin) return { configRes: null, statusRes: null }
      const [configRes, statusRes] = await Promise.all([
        getStorageEngineConfig().catch((error: unknown) => {
          if (isStorageConfigDenied(error)) return null
          throw error
        }),
        getStorageEngineStatus(),
      ])
      return { configRes, statusRes }
    },
    ({ configRes, statusRes }) => {
      storageConfig.value = configRes?.data ?? null
      storageStatus.value = statusRes?.data?.engines ?? []
      storageAllowedProviders.value = statusRes?.data?.allowed_providers ?? []
    },
  )

  const parserEnginesResource = createCachedResource(
    async () => {
      const resp = await getParserEngines()
      return resp?.data && Array.isArray(resp.data) ? resp.data : []
    },
    (rows) => {
      parserEngines.value = rows
    },
  )

  const graphAvailabilityResource = createCachedResource(
    async () => {
      const { data } = await getDeploymentCapabilities()
      const supported = data?.capabilities?.['knowledge.graph']?.supported
      if (typeof supported === 'boolean') return supported
      if (!useAuthStore().isSystemAdmin) return null
      const info = await getSystemInfo()
      const value = info?.data?.graph_database_engine
      const engine = typeof value === 'string' ? value.trim() : ''
      return engine ? engine !== 'Not Enabled' : null
    },
    enabled => { graphEnabled.value = enabled },
  )

  const resources = {
    storageEngine: storageEngineResource,
    parserEngines: parserEnginesResource,
    graphAvailability: graphAvailabilityResource,
  }

  async function ensureStorageEngine(force = false): Promise<void> {
    return storageEngineResource.ensure(force)
  }

  function resolveUsableStorageProvider(candidate?: string): string {
    return pickUsableStorageProvider(
      candidate,
      storageStatus.value || [],
      storageAllowedProviders.value || [],
    )
  }

  async function ensureParserEngines(force = false): Promise<void> {
    return parserEnginesResource.ensure(force)
  }

  async function ensureGraphAvailability(force = false): Promise<void> {
    return graphAvailabilityResource.ensure(force)
  }

  function invalidate(...keys: EditorResourceKey[]) {
    if (keys.length === 0) {
      ;(Object.keys(resources) as EditorResourceKey[]).forEach((k) => resources[k].invalidate())
      storageConfig.value = null
      storageStatus.value = []
      storageAllowedProviders.value = []
      parserEngines.value = []
      graphEnabled.value = null
      return
    }
    keys.forEach((k) => resources[k].invalidate())
  }

  return {
    storageConfig,
    storageStatus,
    storageAllowedProviders,
    parserEngines,
    graphEnabled,
    ensureStorageEngine,
    resolveUsableStorageProvider,
    ensureParserEngines,
    ensureGraphAvailability,
    invalidate,
  }
})
