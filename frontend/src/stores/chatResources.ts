import { subscribeAssistantDataChange } from '@/utils/assistantDataChange'
import { defineStore } from 'pinia'
import { ref, onScopeDispose } from 'vue'
import { listKnowledgeBases, getKnowledgeBaseById } from '@/api/knowledge-base'
import { listModels, type ModelConfig } from '@/api/model'
import { createCachedResource, createKeyedSnapshotCache } from './resourceCache'

type ResourceKey = 'knowledgeBases' | 'models'

// Keep the existing store ID for mounted selectors. The knowledge workspace
// has no chat, agent, legacy organization, web-search or sandbox endpoints.
export const useChatResourcesStore = defineStore('chatResources', () => {
  const rawKnowledgeBases = ref<any[]>([])
  const allModels = ref<ModelConfig[]>([])

  const knowledgeBasesResource = createCachedResource(
    async () => {
      const res: any = await listKnowledgeBases()
      return res?.data && Array.isArray(res.data) ? (res.data as any[]) : []
    },
    (data) => {
      rawKnowledgeBases.value = data
    },
  )

  const modelsResource = createCachedResource(
    async () => {
      const models = await listModels()
      return Array.isArray(models) ? models : []
    },
    (models) => {
      allModels.value = models
    },
  )

  const resources = { knowledgeBases: knowledgeBasesResource, models: modelsResource }

  const kbDetailCache = createKeyedSnapshotCache(async (kbId: string) => {
    try {
      const res: any = await getKnowledgeBaseById(kbId)
      return res?.data ?? null
    } catch {
      return null
    }
  })

  function ensureKnowledgeBases(force = false) {
    return knowledgeBasesResource.ensure(force)
  }

  async function ensureModels(force = false): Promise<void> {
    return modelsResource.ensure(force)
  }

  /** 用刚拉到的列表覆盖快照（设置页增删改模型之后调用），并作废飞行中的旧请求。 */
  function replaceModels(models: ModelConfig[]) {
    allModels.value = Array.isArray(models) ? models : []
    modelsResource.markLoaded()
  }

  /** 单个知识库详情（侧栏 + 详情页共用，去重并发请求） */
  async function fetchKnowledgeBaseById(kbId: string, force = false): Promise<any | null> {
    if (!kbId) return null
    return kbDetailCache.ensure(kbId, force)
  }

  function invalidateKnowledgeBaseDetail(kbId?: string) {
    kbDetailCache.invalidate(kbId)
  }

  function invalidate(...keys: ResourceKey[]) {
    if (keys.length === 0) {
      ;(Object.keys(resources) as ResourceKey[]).forEach((k) => resources[k].invalidate())
      rawKnowledgeBases.value = []
      allModels.value = []
      invalidateKnowledgeBaseDetail()
      return
    }
    keys.forEach((k) => resources[k].invalidate())
    if (keys.includes('knowledgeBases')) invalidateKnowledgeBaseDetail()
  }

  onScopeDispose(subscribeAssistantDataChange((changes) => {
    if (changes.some(change => ['knowledge_base', 'knowledge', 'faq', 'wiki'].includes(change.area))) {
      invalidate('knowledgeBases')
      void ensureKnowledgeBases(true).catch(() => {})
    }
    if (changes.some(change => change.area === 'model')) {
      invalidate('models')
      void ensureModels(true).catch(() => {})
    }
  }, { areas: ['knowledge_base', 'knowledge', 'faq', 'wiki', 'model'] }))

  return {
    rawKnowledgeBases,
    allModels,
    ensureKnowledgeBases,
    ensureModels,
    replaceModels,
    fetchKnowledgeBaseById,
    invalidateKnowledgeBaseDetail,
    invalidate,
  }
})
