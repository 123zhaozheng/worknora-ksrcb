<template>
  <div class="model-settings">
    <div class="section-header">
      <div class="section-header__top">
        <div class="model-title">
          <h2>模型服务</h2>
          <t-popup placement="bottom-left" trigger="hover" show-arrow>
            <button type="button" class="model-title-help" :aria-label="$t('modelSettings.builtinModels.title')">
              <t-icon name="help-circle" size="16px" />
            </button>
            <template #content>
              <div class="builtin-models-hint" role="note">
                <p class="builtin-hint-label">{{ $t('modelSettings.builtinModels.title') }}</p>
                <p class="builtin-hint-text">
                  {{ $t(authStore.isSystemAdmin
                    ? 'modelSettings.builtinModels.descriptionAdmin'
                    : 'modelSettings.builtinModels.description') }}
                </p>
                <p v-if="authStore.isSystemAdmin" class="builtin-hint-text">新增模型仅供当前工作区使用。修改内置模型会影响全行使用它的知识库，请勿直接更换已有索引的向量模型或维度。</p>
                <a class="doc-link" :href="docsUrl('models')" target="_blank"
                  rel="noopener noreferrer">
                  {{ $t('modelSettings.builtinModels.viewGuide') }}
                  <t-icon name="link" class="link-icon" />
                </a>
              </div>
            </template>
          </t-popup>
        </div>
        <div class="model-header-actions">
          <t-button
            v-if="authStore.hasRole('admin')"
            type="button"
            theme="default"
            variant="outline"
            class="model-header-action"
            @click="showDebugDrawer = true"
          >
            <template #icon><play-circle-icon /></template>
            {{ $t('modelSettings.actions.debugModel') }}
          </t-button>
          <t-button v-if="authStore.isSystemAdmin" id="model-discovery-open" data-guide="settings-add-model"
            class="add-model" :theme="muteAdd ? 'default' : 'primary'" :variant="muteAdd ? 'outline' : 'base'"
            :disabled="loading || loadError || state.saving" @click="openDiscovery()">
            <template #icon><add-icon /></template>
            添加服务商
          </t-button>
          <t-button v-else-if="authStore.hasRole('admin')" data-guide="settings-add-model" class="add-model"
            :theme="muteAdd ? 'default' : 'primary'" :variant="muteAdd ? 'outline' : 'base'" @click="openAddDialog">
            <template #icon><add-icon /></template>
            {{ $t('modelSettings.actions.addModel') }}
          </t-button>
        </div>
      </div>
    </div>

    <div v-if="loading" class="models-loading" role="status" aria-label="正在加载模型服务">
      <div v-if="authStore.isSystemAdmin" class="loading-slots">
        <span v-for="item in purposes" :key="item.key" class="app-skeleton" />
      </div>
      <span v-for="index in 3" :key="index" class="app-skeleton" />
    </div>
    <div v-else-if="loadError" class="empty-state" role="alert">
      未能加载模型列表
      <t-button theme="default" variant="outline" size="small" @click="loadModels">重新加载</t-button>
    </div>
    <template v-else>
      <BankModelDefaults v-if="authStore.isSystemAdmin" :state="state" :models="allModels"
        :connections="connections" :drawer-open="drawerOpen" @save="saveDefaults" @reload="loadModels"
        @configure="openDiscovery(undefined, $event)">
        <template #model-meta="{ model }">
          <span v-if="model.type === 'KnowledgeQA' && model.parameters.context_window" :title="contextWindowTitle(model.parameters.context_window)">
            {{ formatContextWindow(model.parameters.context_window) }} 上下文 ·
          </span>
          <span class="slot-vendor">{{ vendorLabel(model.parameters.provider, model.source, backendTypeToModelType[model.type]) }}</span>
        </template>
      </BankModelDefaults>
      <BankModelRelease v-if="authStore.isSystemAdmin && releaseItems.length"
        :items="releaseItems" :models="allModels" :state="state" @edit="editById" @refresh="loadModels"
        @remove="id => releaseItems = releaseItems.filter(item => item.id !== id)" @clear="releaseItems = []"
        @more="openDiscovery()" />
      <section class="providers" data-guide="settings-models" aria-label="服务商">
        <header class="provider-tools">
          <h3>服务商</h3>
          <span class="provider-count">{{ filteredGroups.length }} 个连接</span>
          <div class="provider-filters">
            <select v-model="activeTypeFilter" aria-label="筛选模型用途">
              <option value="all">全部用途</option>
              <option v-for="type in MODEL_TAB_TYPES" :key="type" :value="type">{{ typeLabel(type) }}</option>
            </select>
            <t-input v-model="modelQuery" placeholder="搜索服务商、模型或域名" aria-label="搜索服务商、模型或域名" clearable>
              <template #prefix-icon><t-icon name="search" size="16px" /></template>
            </t-input>
          </div>
        </header>
        <div v-if="!filteredGroups.length" class="empty-state">
          <t-icon :name="allModels.length ? 'search' : 'server'" size="20px" aria-hidden="true" />
          {{ allModels.length ? '没有匹配的模型' : '暂无模型服务' }}
          <t-button v-if="allModels.length" variant="text" theme="default" size="small"
            @click="modelQuery = ''; activeTypeFilter = 'all'">清除筛选</t-button>
          <t-button v-else-if="authStore.isSystemAdmin" variant="outline" theme="default"
            :disabled="state.saving" @click="openDiscovery()">添加服务商</t-button>
          <t-button v-else-if="authStore.hasRole('admin')" variant="outline" theme="default"
            @click="openAddDialog">{{ $t('modelSettings.actions.addModel') }}</t-button>
        </div>
        <article v-for="group in filteredGroups" :key="group.key" class="provider-card">
          <div class="provider-identity">
            <BankModelIcon :provider="group.provider" :model="group.items[0].name" :size="24" />
            <span class="provider-name">
              <strong :title="group.vendor">{{ group.vendor }}</strong>
              <span :title="group.host">{{ group.host }}</span>
            </span>
          </div>
          <div class="model-chips">
            <button v-for="model in group.items.slice(0, 3)" :key="model.id" type="button" class="model-card model-chip"
              :class="[`model-card--${model._modelType}`, { 'model-card--builtin': model.isBuiltin }]"
              :disabled="!canEditModel(model) || state.saving" :title="modelDescription(model)"
              :aria-label="`编辑${typeLabel(model._modelType)}模型 ${modelDisplayName(model)}`"
              @click="editModel(model._modelType, model)">
              <span class="model-purpose">{{ typeLabel(model._modelType) }}</span>
              <span class="model-card__title">{{ modelDisplayName(model) }}</span>
              <ModelCheckStatus v-if="model.purpose && authStore.isSystemAdmin && model.status === 'active'"
                :state="state" :id="model.id" dot-only />
              <span v-else class="activation" :class="{ active: model.status === 'active' }" :title="modelStatus(model.status)" />
            </button>
            <button v-if="group.items.length > 3" type="button" class="model-chip more-models"
              :aria-label="`查看 ${group.vendor} 的全部模型`" @click="openGroup = group.key">
              +{{ group.items.length - 3 }}
            </button>
          </div>
          <div class="provider-actions">
            <t-button v-if="authStore.isSystemAdmin" class="fetch-models" size="small" variant="text" theme="default"
              :disabled="state.saving" :aria-label="`获取模型 ${group.vendor} ${group.host}`" @click="openDiscovery(group)">
              获取模型
            </t-button>
            <div class="provider-header">
              <t-button size="small" variant="outline" theme="default" :aria-label="`配置 ${group.vendor} ${group.host}`"
                @click="openGroup = group.key">
                <template #icon><t-icon name="setting" /></template>配置
              </t-button>
            </div>
          </div>
        </article>
      </section>
    </template>

    <SettingDrawer :visible="!!currentGroup" title="服务商配置" :description="currentGroup?.label"
      :z-index="2200" width="520px" hide-footer @update:visible="visible => { if (!visible) openGroup = '' }">
      <template v-if="currentGroup" #headerIcon>
        <BankModelIcon :provider="currentGroup.provider" :model="currentGroup.items[0].name" :size="24" />
      </template>
      <div v-if="currentGroup" class="connection-panel">
        <p>每个模型单独管理凭据。检测使用已保存的配置，编辑器内的测试仅验证草稿。</p>
        <p v-if="currentGroup.items.some(model => model.isBuiltin)" class="connection-warning">修改内置模型会影响全行使用它的知识库。请勿直接更换已有索引的向量模型或维度。</p>
        <article v-for="model in currentGroup.items" :key="model.id" class="connection-item">
          <div class="connection-title">
            <span class="model-purpose">{{ typeLabel(model._modelType) }}</span>
            <strong>{{ modelDisplayName(model) }}</strong>
            <t-button size="small" variant="outline" theme="default" :disabled="!canEditModel(model) || state.saving"
              :aria-label="`编辑 ${modelDisplayName(model)}`" @click="editModel(model._modelType, model)">
              <template #icon><t-icon name="edit-1" /></template>编辑
            </t-button>
            <t-popconfirm v-if="canDeleteModel(model)" :popup-props="{ attach: 'body', zIndex: 2300 }"
              :content="$t('modelSettings.confirmDelete', { name: modelDisplayName(model) })"
              :confirm-btn="{ content: $t('common.delete'), theme: 'danger' }"
              :cancel-btn="{ content: $t('common.cancel') }" placement="bottom-right"
              @confirm="deleteModel(model._modelType, model.id)">
              <t-button class="model-delete" theme="default" shape="square" variant="text" size="small"
                :disabled="state.saving" :aria-label="`删除 ${modelDisplayName(model)}`" :title="`删除 ${modelDisplayName(model)}`">
                <template #icon><t-icon name="delete" /></template>
              </t-button>
            </t-popconfirm>
          </div>
          <div class="connection-details">
            <span>{{ scopeLabel(model) }}</span>
            <span class="activation" :class="{ active: model.status === 'active' }">{{ modelStatus(model.status) }}</span>
            <span v-if="model._modelType === 'embedding'">{{ model.dimension ? `${model.dimension} 维` : '维度未知' }}</span>
            <span v-if="model._modelType === 'chat' || model._modelType === 'vllm'" :title="contextWindowTitle(model.contextWindow)">
              {{ formatContextWindow(model.contextWindow) }} 上下文
            </span>
            <span v-if="model.supportsVision || model.capabilities?.input?.includes('image')">支持图像</span>
            <span v-if="model.defaultFor.length">工作区默认</span>
            <span v-if="model.credentials?.api_key">密钥{{ model.credentials.api_key.configured ? '已配置' : '未配置' }}</span>
            <span v-if="model.credentials?.app_secret?.configured">应用密钥已配置</span>
          </div>
          <div v-if="model.purpose && authStore.isSystemAdmin" class="connection-check">
            <ModelCheckStatus v-slot="{ latency }" :state="state" :id="model.id">{{ latency }} 毫秒</ModelCheckStatus>
            <t-button size="small" theme="default" variant="text" :loading="state.checking.has(model.id)"
              :disabled="!state.policy || state.saving || !!state.error" :aria-label="`检测 ${modelDisplayName(model)}`"
              @click="state.check(model.id)">检测</t-button>
          </div>
          <p v-else>请在编辑器内测试连接。</p>
        </article>
        <p v-if="state.error" role="alert">{{ state.error }}</p>
      </div>
    </SettingDrawer>

    <t-dialog
      attach="body" placement="center"
      v-model:visible="showUsageDialog"
      :header="$t('modelSettings.usage.title')"
      :footer="false"
      width="min(680px, calc(100vw - 32px))"
      destroy-on-close
    >
      <div v-if="usageConflict" class="model-usage-dialog">
        <p class="model-usage-dialog__description">
          {{ $t('modelSettings.usage.description', { name: usageConflictModelName }) }}
        </p>

        <div class="model-usage-dialog__content">
          <section v-if="usageConflict.knowledge_bases.length" class="model-usage-group">
            <h3>
              {{ $t('modelSettings.usage.knowledgeBases', {
                count: modelUsageResourceCount(usageConflict.knowledge_bases, usageConflict.knowledge_base_total)
              }) }}
            </h3>
            <ul>
              <li v-for="resource in usageConflict.knowledge_bases" :key="resource.id">
                <div class="model-usage-resource">
                  <strong>{{ resource.name || resource.id }}</strong>
                  <div class="model-usage-bindings">
                    <t-tag
                      v-for="(binding, index) in resource.bindings"
                      :key="`${binding}-${index}`"
                      size="small"
                      variant="light"
                    >
                      {{ $t(modelUsageBindingI18nKey(binding)) }}
                    </t-tag>
                  </div>
                </div>
                <t-button
                  theme="primary"
                  variant="text"
                  size="small"
                  @click="openUsageResource('knowledge_base', resource.id, resource.bindings)"
                >
                  {{ $t('modelSettings.usage.openConfiguration') }}
                </t-button>
              </li>
            </ul>
            <p
              v-if="modelUsageListTruncated(usageConflict.knowledge_bases, usageConflict.knowledge_base_total)"
              class="model-usage-truncated"
            >
              {{ $t('modelSettings.usage.truncated', {
                shown: usageConflict.knowledge_bases.length,
                total: modelUsageResourceCount(usageConflict.knowledge_bases, usageConflict.knowledge_base_total)
              }) }}
            </p>
          </section>

          <section v-if="usageConflict.agents.length" class="model-usage-group">
            <h3>{{ $t('modelSettings.usage.agents', {
              count: modelUsageResourceCount(usageConflict.agents, usageConflict.agent_total)
            }) }}</h3>
            <ul>
              <li v-for="resource in usageConflict.agents" :key="resource.id">
                <div class="model-usage-resource">
                  <strong>{{ resource.name || resource.id }}</strong>
                  <div class="model-usage-bindings">
                    <t-tag
                      v-for="(binding, index) in resource.bindings"
                      :key="`${binding}-${index}`"
                      size="small"
                      variant="light"
                    >
                      {{ $t(modelUsageBindingI18nKey(binding)) }}
                    </t-tag>
                  </div>
                </div>
              </li>
            </ul>
            <p
              v-if="modelUsageListTruncated(usageConflict.agents, usageConflict.agent_total)"
              class="model-usage-truncated"
            >
              {{ $t('modelSettings.usage.truncated', {
                shown: usageConflict.agents.length,
                total: modelUsageResourceCount(usageConflict.agents, usageConflict.agent_total)
              }) }}
            </p>
          </section>

          <section v-if="usageConflict.long_term_memory.bindings.length" class="model-usage-group">
            <h3>{{ $t('modelSettings.usage.longTermMemory') }}</h3>
            <div class="model-usage-memory">
              <div class="model-usage-bindings">
                <t-tag
                  v-for="(binding, index) in usageConflict.long_term_memory.bindings"
                  :key="`${binding}-${index}`"
                  size="small"
                  variant="light"
                >
                  {{ $t(modelUsageBindingI18nKey(binding)) }}
                </t-tag>
              </div>
            </div>
          </section>
        </div>

        <div class="model-usage-dialog__actions">
          <t-button @click="showUsageDialog = false">{{ $t('common.close') }}</t-button>
        </div>
      </div>
    </t-dialog>

    <!-- 模型编辑器抽屉 -->
    <ModelEditorDialog v-model:visible="showDialog" :model-type="currentModelType" :model-data="editingModel"
      :save-model="handleModelSave" @credentials-changed="loadModels" />
    <ModelDebugDrawer v-model:visible="showDebugDrawer" :models="allModels" />
    <BankModelDiscovery v-if="authStore.isSystemAdmin && showDiscovery" :existing="allModels"
      :providers="providersStore.providersFor('')"
      :initial-base="discoveryBase" :initial-provider="discoveryProvider" :initial-purpose="discoveryPurpose"
      @manual="openAddDialog()" @existing="editById" @release="addToRelease"
      @close="showDiscovery = false" @completed="loadModels" />

  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, nextTick, onMounted, onBeforeUnmount, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { AddIcon, PlayCircleIcon } from 'tdesign-icons-vue-next'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import ModelEditorDialog from '@/components/ModelEditorDialog.vue'
import ModelDebugDrawer from '@/components/ModelDebugDrawer.vue'
import BankModelIcon from '@/components/BankModelIcon.vue'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import BankModelDefaults from './BankModelDefaults.vue'
import BankModelDiscovery from './BankModelDiscovery.vue'
import BankModelRelease from './BankModelRelease.vue'
import { mergeCandidates, type ReleaseItem } from './bankModelRelease'
import type { BankCandidate } from './bankModelCandidates'
import ModelCheckStatus from './ModelCheckStatus.vue'
import { groupConnections, modelStatus, purposes, useBankModelPolicy, type Purpose } from './bankModelPolicy'
import {
  listModels,
  createModel,
  updateModel as updateModelAPI,
  deleteModel as deleteModelAPI,
  ModelInUseError,
  modelUsageBindingI18nKey,
  modelUsageKnowledgeBaseSection,
  modelUsageListTruncated,
  modelUsageResourceCount,
  modelUsageResourceRoute,
  type ModelConfig,
  type ModelUsageDetails,
  type ModelUsageResourceKind,
} from '@/api/model'
import { useAuthStore } from '@/stores/auth'
import { useUIStore } from '@/stores/ui'
import { focusKbEditorSection } from '@/config/contextualGuides'
import { useChatResourcesStore } from '@/stores/chatResources'
import { useModelProvidersStore } from '@/stores/modelProviders'
import { docsUrl } from '@/utils/docsUrl'
import { matchesResourceQuery } from '@/utils/resourceListSearch'
import { useAssistantDataChange } from '@/utils/assistantDataChange'
import {
  formatContextWindow,
  isDefaultContextWindow,
  effectiveContextWindow,
} from '@/utils/contextWindow'

const { t, locale } = useI18n()
const authStore = useAuthStore()
const uiStore = useUIStore()
const chatResources = useChatResourcesStore()
const providersStore = useModelProvidersStore()
const router = useRouter()
const route = useRoute()
type ModelType = 'chat' | 'embedding' | 'rerank' | 'vllm' | 'asr'
type FilterType = 'all' | ModelType

const showDialog = ref(false)
const showDebugDrawer = ref(false)
const showDiscovery = ref(false)
const releaseItems = ref<ReleaseItem[]>([])
watch(() => [authStore.currentUserId, authStore.effectiveTenantId, authStore.isSystemAdmin], () => {
  showDiscovery.value = false
  showDialog.value = false
  editingModel.value = null
  releaseItems.value = []
  state.reset()
  void loadModels()
})
const discoveryBase = ref('')
const discoveryProvider = ref('')
const discoveryPurpose = ref<Purpose['type'] | ''>('')
const showUsageDialog = ref(false)
const usageConflict = ref<ModelUsageDetails | null>(null)
const usageConflictModelName = ref('')
const currentModelType = ref<ModelType>('chat')
const editingModel = ref<any>(null)
const loading = ref(true)
const activeTypeFilter = ref<FilterType>('all')
const modelQuery = ref('')

const MODEL_TAB_TYPES: ModelType[] = ['chat', 'embedding', 'rerank', 'vllm', 'asr']
const KNOWLEDGE_BASE_EDITOR_HOST_ROUTES = new Set([
  'home',
  'knowledgeBaseList',
  'spaceLibraries',
  'plaza',
  'knowledgeBaseDetail',
  'globalCreatChat',
  'kbCreatChat',
  'chat',
])
watch(
  () => uiStore.settingsInitialSubSection,
  (sub) => {
    if (sub && MODEL_TAB_TYPES.includes(sub as ModelType)) {
      activeTypeFilter.value = sub as FilterType
    }
  },
  { immediate: true },
)

// 模型列表数据
const allModels = ref<ModelConfig[]>([])
const loadError = ref(false)
const openGroup = ref('')
const state = reactive(useBankModelPolicy(() => authStore.isSystemAdmin, () => allModels.value))
const drawerOpen = computed(() => !!openGroup.value || showDialog.value || showDebugDrawer.value || showDiscovery.value || showUsageDialog.value)
const muteAdd = computed(() => drawerOpen.value || state.changes.length > 0)

async function saveDefaults() {
  if (await state.save()) MessagePlugin.success('已更新全行默认模型')
}

// 后端 type → 前端分组 type 的映射
const backendTypeToModelType: Record<string, ModelType> = {
  KnowledgeQA: 'chat',
  Embedding: 'embedding',
  Rerank: 'rerank',
  VLLM: 'vllm',
  ASR: 'asr'
}

// 将后端模型格式转换为旧的前端格式（附带 _modelType 便于渲染）
// apiKey is always blank here: the server's main GET response does not
// include it (see internal/handler/dto/model.go — ModelParametersDTO omits
// secret fields). Credential read/write happens inside the editor dialog
// via the dedicated /credentials subresource.
function convertToLegacyFormat(model: ModelConfig) {
  return {
    id: model.id!,
    name: model.name,
    displayName: model.display_name || '',
    source: model.source,
    modelName: model.name,
    baseUrl: model.parameters.base_url || '',
    apiKey: '',
    provider: model.parameters.provider || '',
    dimension: model.parameters.embedding_parameters?.dimension,
    supportsDimensionOverride: model.parameters.embedding_parameters?.supports_dimension_override || false,
    isBuiltin: model.is_builtin || false,
    purpose: purposes.find(item => item.type === model.type)?.key,
    status: model.status,
    defaultFor: model.default_for ?? [],
    supportsVision: model.parameters.supports_vision || false,
    contextWindow: model.parameters.context_window || undefined,
    maxConcurrency: model.parameters.max_concurrency,
    maxOutputTokens: model.parameters.max_output_tokens || undefined,
    customHeaders: model.parameters.custom_headers
      ? Object.entries(model.parameters.custom_headers).map(([key, value]) => ({ key, value: String(value) }))
      : [],
    // 厂商额外字段 / 高级覆盖原样带入编辑器（thinking_control 单独拆出，仅旧数据才有）
    extraConfig: Object.fromEntries(
      Object.entries(model.parameters.extra_config || {}).filter(([key]) => key !== 'thinking_control'),
    ) as Record<string, string>,
    thinkingControl: model.parameters.extra_config?.thinking_control || '',
    spec: model.parameters.spec || null,
    capabilities: model.capabilities,
    _modelType: backendTypeToModelType[model.type] || 'chat' as ModelType,
    // Preserve the credential metadata map so the editor dialog can render
    // the "Configured" state without an extra round-trip.
    credentials: model.credentials,
  }
}

type ModelRow = ReturnType<typeof convertToLegacyFormat>
const allLegacyModels = computed(() => allModels.value.map(convertToLegacyFormat))
const isBankDefault = (model: ModelRow) => !!model.isBuiltin && !!model.purpose &&
  !!model.id && state.policy?.defaults[model.purpose] === model.id

const scopeLabel = (model: ModelRow) => {
  if (!model.isBuiltin) return '工作区私有'
  if (isBankDefault(model)) return '全行默认'
  return model.status === 'active' ? '全行可用' : '全行内置'
}

const typeLabel = (type: ModelType) => {
  const map: Record<ModelType, string> = {
    chat: '文本', embedding: '向量', rerank: '重排', vllm: '视觉', asr: '语音',
  }
  return map[type]
}

const sourceLabel = (type: ModelType) => {
  // vllm / asr 的 remote 文案特殊，其余走通用 remote 文案
  if (type === 'vllm' || type === 'asr') {
    return t('modelSettings.source.openaiCompatible')
  }
  return t('modelSettings.source.remote')
}

// Maps a backend `provider` id (e.g. "openai", "aliyun", "weknoracloud")
// to the vendor's localized name from the backend catalog (modelProviders
// store), so the model card and the editor dropdown always agree. Falls
// back to the raw id when the catalog has not loaded yet, and to '' when
// the backend didn't store a provider — caller falls back to sourceLabel().
const providerLabel = (id?: string): string => {
  if (!id) return ''
  return providersStore.labelFor(id, String(locale.value || '')) || id
}

// What the vendor chip on a card shows. Keeps the chip text uniformly
// short so cards line up:
//   local  → "Ollama"
//   remote → provider's localized short name (e.g. "腾讯云 LKEAP",
//            "阿里云 DashScope"). For the catch-all "generic" provider
//            we render a single short word ("自定义" / "Custom") — the
//            editor dropdown's longer "自定义 (OpenAI兼容接口)" label
//            blows out the card chip row, and the "OpenAI 兼容" framing
//            isn't meaningful to most end users (they didn't pick "I
//            want OpenAI compatibility", they just pasted a base URL).
const vendorLabel = (provider: string | undefined, source: ModelConfig['source'], type: ModelType): string => {
  if (source === 'local') return 'Ollama'
  if (provider === 'generic') return t('modelSettings.source.custom')
  return providerLabel(provider) || sourceLabel(type)
}

const modelDisplayName = (model: any) => {
  const displayName = typeof model.displayName === 'string' ? model.displayName.trim() : ''
  return displayName || model.name
}

function modelDescription(model: ModelRow) {
  return [modelDisplayName(model), scopeLabel(model), modelStatus(model.status)].join(' · ')
}

const contextWindowTitle = (tokens?: number) => {
  if (isDefaultContextWindow(tokens)) {
    return t('model.editor.contextWindowDefaultHint', { value: formatContextWindow(tokens) })
  }
  return t('model.editor.contextWindowTokens', { count: effectiveContextWindow(tokens) })
}

const groups = computed(() => groupConnections(allLegacyModels.value).map(group => {
  const first = group.items[0]
  const provider = first.source === 'local' ? 'ollama' : first.provider
  const vendor = vendorLabel(provider, first.source, first._modelType)
  return { ...group, vendor, provider, label: `${vendor} · ${group.host}` }
}))
const currentGroup = computed(() => groups.value.find(group => group.key === openGroup.value))
const connections = computed(() => {
  const labels = new Map<string, string>()
  for (const group of groups.value) {
    for (const model of group.items) labels.set(model.id, group.label)
  }
  return labels
})
const filteredGroups = computed(() => groups.value.map(group => ({
  ...group,
  items: group.items.filter(model =>
    (activeTypeFilter.value === 'all' || model._modelType === activeTypeFilter.value) &&
    matchesResourceQuery({ name: modelDisplayName(model), description: `${group.label} ${model.name}` }, modelQuery.value))
    .sort((first, second) => Number(isBankDefault(second)) - Number(isBankDefault(first))),
})).filter(group => group.items.length))

let listGeneration = 0
onBeforeUnmount(() => { listGeneration++ })
const loadModels = async () => {
  const turn = ++listGeneration
  loading.value = true
  loadError.value = false
  openGroup.value = ''
  void providersStore.ensureLoaded('').catch(() => {})
  try {
    const [models] = await Promise.all([listModels(), state.load()])
    if (turn !== listGeneration) return
    allModels.value = models
    // 设置页自己 listModels 之后立刻写回全行级缓存。否则对话输入栏 /
    // 智能体编辑器会继续拿 60s TTL 里的旧 context_window，刷新页面才对。
    chatResources.replaceModels(models)
  } catch {
    if (turn !== listGeneration) return
    allModels.value = []
    loadError.value = true
  } finally {
    if (turn === listGeneration) loading.value = false
  }
}

function discoveryAddress(value: string) {
  const base = value.trim().replace(/\/+$/, '')
  if (!/^https?:\/\//.test(base) || /[?#\\\s]/.test(base)) return ''
  try {
    const url = new URL(base)
    return url.username || url.password ? '' : base
  } catch {
    return ''
  }
}

function openDiscovery(group?: typeof groups.value[number], purpose: Purpose['type'] | '' = '') {
  if (!authStore.isSystemAdmin || loading.value || loadError.value || state.saving) return
  openGroup.value = ''
  discoveryBase.value = group ? discoveryAddress(group.items[0].baseUrl) : ''
  discoveryProvider.value = group?.provider ?? ''
  discoveryPurpose.value = purpose
  showDiscovery.value = true
}

function addToRelease(items: BankCandidate[]) {
  if (!authStore.isSystemAdmin) return
  releaseItems.value = mergeCandidates(releaseItems.value, items)
  nextTick(() => document.querySelector('.model-settings .release')?.scrollIntoView({ block: 'nearest' }))
}

function editById(id: string) {
  const model = allLegacyModels.value.find(item => item.id === id)
  if (model && canEditModel(model)) editModel(model._modelType, model)
}

const openAddDialog = () => {
  currentModelType.value = discoveryPurpose.value
    ? backendTypeToModelType[discoveryPurpose.value]
    : activeTypeFilter.value === 'all' ? 'chat' : activeTypeFilter.value
  editingModel.value = null
  showDialog.value = true
}

// Tenant Admin+ manages tenant models; only SystemAdmin manages shared
// built-in models. The backend repeats this distinction authoritatively.
const canEditModel = (model: any) =>
  model.isBuiltin ? authStore.isSystemAdmin : authStore.hasRole('admin')

// Built-in lifecycle remains deployment-managed (YAML / SQL). The UI only
// exposes configuration and credential editing to SystemAdmin.
const canDeleteModel = (model: any) =>
  authStore.hasRole('admin') && !model.isBuiltin

// 编辑模型
const editModel = (type: ModelType, model: any) => {
  if (model.isBuiltin && !authStore.isSystemAdmin) {
    MessagePlugin.warning(t('modelSettings.toasts.builtinCannotEdit'))
    return
  }
  if (!model.isBuiltin && !authStore.hasRole('admin')) {
    return
  }
  openGroup.value = ''
  currentModelType.value = type
  editingModel.value = { ...model }
  showDialog.value = true
}

// 保存模型
const handleModelSave = async (modelData: any) => {
  const saveType: ModelType = modelData.modelType ?? currentModelType.value
  currentModelType.value = saveType

  try {
    if (!modelData.modelName || !modelData.modelName.trim()) {
      throw new Error(t('modelSettings.toasts.nameRequired'))
    }

    if (modelData.modelName.trim().length > 100) {
      throw new Error(t('modelSettings.toasts.nameTooLong'))
    }

    if (modelData.displayName && modelData.displayName.trim().length > 100) {
      throw new Error(t('modelSettings.toasts.displayNameTooLong'))
    }

    if (modelData.source === 'remote') {
      if (!modelData.baseUrl || !modelData.baseUrl.trim()) {
        throw new Error(t('modelSettings.toasts.baseUrlRequired'))
      }

      try {
        new URL(modelData.baseUrl.trim())
      } catch {
        throw new Error(t('modelSettings.toasts.baseUrlInvalid'))
      }
    }

    if (saveType === 'embedding') {
      if (!modelData.dimension || modelData.dimension < 128 || modelData.dimension > 4096) {
        throw new Error(t('modelSettings.toasts.dimensionInvalid'))
      }
    }

    const customHeadersMap: Record<string, string> = {}
    if (Array.isArray(modelData.customHeaders)) {
      for (const item of modelData.customHeaders) {
        const key = (item?.key ?? '').trim()
        const value = (item?.value ?? '').trim()
        if (key && value) {
          customHeadersMap[key] = value
        }
      }
    }

    // api_key flows in only on initial create (modelData.apiKey is wiped on
    // every edit-mode open). Edits to existing models commit credentials via
    // the /credentials subresource (handled inside ModelEditorDialog).
    const trimmedApiKey = (modelData.apiKey ?? '').trim()
    const apiKeyFields: { api_key?: string } =
      !editingModel.value && trimmedApiKey ? { api_key: trimmedApiKey } : {}
    const trimmedAppSecret = (modelData.appSecret ?? '').trim()
    const appSecretFields: { app_secret?: string } =
      !editingModel.value && trimmedAppSecret ? { app_secret: trimmedAppSecret } : {}
    // extra_config: vendor extra fields + advanced overrides (already trimmed
    // by the editor) plus the legacy thinking_control for rows that still
    // carry it. Empty values are dropped so cleared keys disappear.
    const extraConfig: Record<string, string> = {}
    if (modelData.source === 'remote') {
      for (const [key, value] of Object.entries(modelData.extraConfig || {})) {
        const trimmed = String(value ?? '').trim()
        if (key && trimmed) extraConfig[key] = trimmed
      }
      const legacyThinking = String(modelData.thinkingControl || '').trim()
      if (saveType === 'chat' && legacyThinking) {
        extraConfig.thinking_control = legacyThinking
      } else {
        delete extraConfig.thinking_control
      }
    }
    // Always send extra_config for remote models, even when it ends up empty:
    // PUT /models/:id restores the stored map when the field is absent
    // (internal/handler/model.go), so omitting it would make "clear the last
    // vendor field / protocol override" silently no-op. Local rows keep the
    // omit-when-empty behaviour — this form never edits their extra_config.
    const extraConfigFields = modelData.source === 'remote'
      ? { extra_config: extraConfig }
      : {}

    // parameters.spec: keep whatever the row already had, replace compat with
    // the (validated) JSON from the advanced textarea; drop spec when empty.
    const specText = String(modelData.specCompat ?? '').trim()
    const baseSpec = (modelData.spec && typeof modelData.spec === 'object') ? { ...modelData.spec } : {}
    if (specText) {
      const compat = JSON.parse(specText)
      if (!compat || typeof compat !== 'object' || Array.isArray(compat)) {
        throw new Error(t('model.editor.advanced.compat.invalid'))
      }
      baseSpec.compat = compat
    } else {
      delete baseSpec.compat
    }
    const specFields = Object.keys(baseSpec).length > 0 ? { spec: baseSpec } : {}

    const apiModelData: ModelConfig = {
      name: modelData.modelName.trim(),
      display_name: modelData.displayName?.trim() || '',
      type: getModelType(saveType),
      source: modelData.source,
      description: '',
      parameters: {
        base_url: modelData.baseUrl?.trim() || '',
        ...apiKeyFields,
        ...appSecretFields,
        provider: modelData.provider || '',
        ...extraConfigFields,
        ...(Object.keys(customHeadersMap).length > 0 ? { custom_headers: customHeadersMap } : {}),
        ...(saveType === 'embedding' && modelData.dimension ? {
          embedding_parameters: {
            dimension: modelData.dimension,
            truncate_prompt_tokens: 0,
            supports_dimension_override: modelData.supportsDimensionOverride ?? false
          }
        } : {}),
        ...(saveType === 'vllm' ? {
          supports_vision: true
        } : saveType === 'chat' ? {
          supports_vision: modelData.supportsVision ?? false
        } : {}),
        ...((saveType === 'chat' || saveType === 'vllm')
          && Number(modelData.contextWindow) >= 1024
          ? { context_window: Math.round(Number(modelData.contextWindow)) }
          : {}),
        ...((saveType === 'chat' || saveType === 'vllm')
          && Number(modelData.maxOutputTokens) > 0
          ? { max_output_tokens: Math.round(Number(modelData.maxOutputTokens)) }
          : {}),
        ...specFields,
        // 后台并发上限：仅 chat/embedding/vllm 受治理，>0 才写入（0/空沿用全局默认）。
        ...(['chat', 'embedding', 'vllm'].includes(saveType)
          && Number(modelData.maxConcurrency) > 0
          ? { max_concurrency: Number(modelData.maxConcurrency) }
          : {})
      }
    }

    if (editingModel.value && editingModel.value.id) {
      await updateModelAPI(editingModel.value.id, apiModelData)
      MessagePlugin.success(t('modelSettings.toasts.updated'))
    } else {
      await createModel(apiModelData)
      MessagePlugin.success(t('modelSettings.toasts.added'))
    }

    await loadModels()
  } catch (error: any) {
    throw error
  }
}

// 删除模型
const deleteModel = async (_type: ModelType, modelId: string) => {
  const model = allModels.value.find(m => m.id === modelId)
  if (model?.is_builtin) {
    MessagePlugin.warning(t('modelSettings.toasts.builtinCannotDelete'))
    return
  }

  try {
    await deleteModelAPI(modelId)
    MessagePlugin.success(t('modelSettings.toasts.deleted'))
    await loadModels()
  } catch (error: any) {
    console.error('删除模型失败:', error)
    if (error instanceof ModelInUseError) {
      openGroup.value = ''
      usageConflict.value = error.details
      usageConflictModelName.value = model?.display_name || model?.name || modelId
      showUsageDialog.value = true
      return
    }
    MessagePlugin.error(error.message || t('modelSettings.toasts.deleteFailed'))
  }
}

const openUsageResource = async (
  kind: ModelUsageResourceKind,
  id: string,
  bindings: readonly string[] = [],
) => {
  showUsageDialog.value = false
  const knowledgeBaseSection = modelUsageKnowledgeBaseSection(bindings)
  // The UI store can outlive the route component that owns the KB editor.
  // Only focus an existing editor when the current route still mounts one;
  // otherwise a stale visible/id pair would make a direct Settings page no-op.
  const routeName = router.currentRoute.value.name
  const canFocusExistingKnowledgeBase = kind === 'knowledge_base'
    && uiStore.showKBEditorModal
    && uiStore.currentKBId === id
    && typeof routeName === 'string'
    && KNOWLEDGE_BASE_EDITOR_HOST_ROUTES.has(routeName)

  uiStore.closeSettings()
  await nextTick()

  if (canFocusExistingKnowledgeBase) {
    // Keep unsaved edits when the referenced KB is already open underneath
    // global Settings; only move the existing editor to the relevant section.
    focusKbEditorSection(knowledgeBaseSection)
    return
  }

  if (kind === 'knowledge_base') {
    uiStore.closeKBEditor()
    await nextTick()
  }
  // Both the KB editor and global Settings can already be open underneath the
  // usage dialog. Flush their false state before reusing either component so
  // its visible watcher reloads the target object instead of keeping stale data.
  await router.push(modelUsageResourceRoute(kind, id, bindings))
  if (kind === 'knowledge_base') {
    uiStore.openKBSettings(id, knowledgeBaseSection)
  }
}

// 获取后端模型类型
function getModelType(type: ModelType): 'KnowledgeQA' | 'Embedding' | 'Rerank' | 'VLLM' | 'ASR' {
  const typeMap = {
    chat: 'KnowledgeQA' as const,
    embedding: 'Embedding' as const,
    rerank: 'Rerank' as const,
    vllm: 'VLLM' as const,
    asr: 'ASR' as const
  }
  return typeMap[type]
}

const openRequestedModel = () => {
  const id = typeof route.query.model_id === 'string' ? route.query.model_id : ''
  if (!id || loading.value) return
  const model = allLegacyModels.value.find(m => m.id === id)
  const { model_id: _id, ...rest } = route.query
  void router.replace({ path: route.path, query: rest })
  if (model) editModel(model._modelType, model)
  else MessagePlugin.warning(t('modelSettings.toasts.linkedModelMissing'))
}

watch(() => route.query.model_id, openRequestedModel)

onMounted(async () => {
  await loadModels()
  openRequestedModel()
})
useAssistantDataChange(() => { void loadModels() }, { areas: ['model'] })
</script>

<style lang="less" scoped>
@import (reference) '@/components/css/settings-section.less';

.model-settings {
  width: 100%;
  min-width: 0;
  color: var(--app-ink);
  container-type: inline-size;
  padding-bottom: var(--app-space-6);
}

.section-header {
  .settings-section-header();
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  margin-bottom: var(--app-space-5);

  &__top {
    flex-wrap: wrap;
    gap: var(--app-space-2);
    padding-right: var(--app-space-5);
  }

  h2 { margin: 0; font-family: var(--app-font-serif); font-weight: 600; }
}

.model-title {
  display: flex;
  align-items: center;
  gap: 6px;
}

.model-title-help {
  .settings-title-help();
}

.model-header-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-3);

  .t-button {
    height: var(--app-control-h);
    padding-inline: var(--app-space-4);
    font-size: var(--app-text-base);
    font-weight: 500;
    border-radius: var(--app-radius-md);
  }
}

.model-settings .t-button:focus-visible, .provider-filters select:focus-visible, .connection-panel .t-button:focus-visible {
  outline: 2px solid var(--app-ink);
  outline-offset: 2px;
}

.builtin-models-hint {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-width: min(320px, calc(100vw - 64px));
  padding: 4px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  line-height: 20px;
}

.builtin-hint-label {
  margin: 0;
  color: var(--td-text-color-primary);
  font-weight: 500;
}

.builtin-hint-text {
  margin: 0;
}

.builtin-models-hint .doc-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--td-brand-color);
  text-decoration: none;

  &:hover { text-decoration: underline; }
}

.providers, .connection-panel, .models-loading, .loading-slots {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--app-space-3);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.6;
}

.loading-slots {
  grid-template-columns: repeat(3, minmax(0, 1fr));
  margin-bottom: var(--app-space-5);
  span { min-height: 148px; }
}
.models-loading > span { min-height: 64px; }
.providers { margin-top: var(--app-space-6); gap: var(--app-space-2); }

.provider-tools, .provider-identity, .model-chips, .provider-actions,
.connection-title, .connection-details, .connection-check, .empty-state {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.provider-tools { margin-bottom: var(--app-space-1); }
.provider-tools h3 {
  font-family: var(--app-font-serif);
  color: var(--app-ink);
  font-size: var(--app-text-lg);
  font-weight: 600;
  margin: 0;
}
.provider-count { font-variant-numeric: tabular-nums; }

.provider-filters {
  margin-left: auto;
  display: grid;
  grid-template-columns: 96px minmax(0, 1fr);
  gap: var(--app-space-2);
  width: min(100%, 320px);
  select {
    height: 32px;
    padding: 0 var(--app-space-2);
    background: var(--app-surface);
    border: 1px solid var(--app-line-strong);
    border-radius: var(--app-radius-md);
    color: var(--app-ink);
    font: inherit;
    cursor: pointer;
  }
  :deep(.t-input__wrap) { min-width: 0; width: 100%; }
  :deep(.t-input) { height: 32px; border-radius: var(--app-radius-md); font-size: var(--app-text-sm); }
}

.provider-card, .connection-item, .empty-state {
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-xl);
  overflow: hidden;
  background: var(--app-bg);
}

.empty-state {
  justify-content: center;
  flex-wrap: wrap;
  color: var(--app-ink-2);
  padding: var(--app-space-5) var(--app-space-2);
  font-size: var(--app-text-base);
}

.provider-card {
  display: grid;
  grid-template-columns: 23% minmax(0, 1fr) auto;
  align-items: center;
  gap: var(--app-space-3);
  padding: var(--app-space-3) var(--app-space-4);
  box-sizing: border-box;
  transition: border-color var(--app-motion-fast) var(--app-ease-out);
  &:hover, &:focus-within { border-color: var(--app-line-strong); }
}
.provider-identity { min-width: 0; color: var(--app-ink); gap: var(--app-space-3); }
.provider-name { display: grid; grid-template-columns: minmax(0, 1fr); line-height: 1.5; }
.provider-name span { color: var(--app-ink-2); }
.provider-actions {
  gap: var(--app-space-1);
  .t-button { min-height: 32px; padding-inline: var(--app-space-2); white-space: nowrap; font-weight: 500; }
}
.provider-header { display: flex; }

.provider-name, .connection-title strong {
  flex: 1;
  min-width: 0;
}

.provider-name strong, .connection-title strong, .model-card__title {
  color: var(--app-ink);
  font-weight: 500;
  font-size: var(--app-text-base);
}

.provider-name > *, .model-card__title, .slot-vendor {
  min-width: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.provider-name strong { font-weight: 600; }

.model-chips { min-width: 0; flex-wrap: wrap; gap: 6px; }
.model-chips .model-chip { max-width:calc(50% - 3px); }
.model-chips .more-models { padding-inline:10px; background:var(--app-bg); color:var(--app-ink-2); font-size:var(--app-text-sm); }

.model-chip {
  box-sizing: border-box;
  display: inline-flex;
  max-width: 100%;
  min-width: 0;
  min-height: 32px;
  gap: 6px;
  align-items: center;
  padding: var(--app-space-1) var(--app-space-2) var(--app-space-1) var(--app-space-1);
  background: var(--app-surface);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  font: inherit;
  color: inherit;
  transition: background-color var(--app-motion-fast) var(--app-ease-out), border-color var(--app-motion-fast) var(--app-ease-out);
  &:enabled { cursor: pointer; }
  &:enabled:hover { background: var(--app-hover); border-color: var(--app-line-strong); }
  &:focus-visible { outline: 2px solid var(--app-ink); outline-offset: 2px; }
}

.model-purpose {
  padding: 1px 6px;
  border-radius: var(--app-radius-sm);
  background: var(--app-bg);
  white-space: nowrap;
  color: var(--app-ink-2);
  font-weight: 500;
  font-size: var(--app-text-sm);
}
.activation {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 6px;
  &::before {
    content: '';
    width: 7px;
    height: 7px;
    box-sizing: border-box;
    border-radius: 50%;
    border: 1px solid var(--app-ink-2);
  }
  &.active { color: var(--app-ink); }
  &.active::before { background: var(--app-status-ok); border-color: var(--app-status-ok); }
}

.connection-panel p { margin: 0; }
.connection-warning { padding: var(--app-space-3); border-radius: var(--app-radius-md); background: var(--app-surface); }
.connection-item { padding: var(--app-space-3) var(--app-space-4); }
.connection-item .model-purpose { background: var(--app-surface); }
.model-delete { color: var(--app-ink-2); &:hover { color: var(--app-status-danger); } }
.connection-title strong { overflow-wrap: anywhere; }
.connection-title .t-button, .connection-check .t-button { flex: none; min-height: 28px; }
.connection-details {
  gap: var(--app-space-1) var(--app-space-3);
  flex-wrap: wrap;
  margin-block: var(--app-space-2);
  font-variant-numeric: tabular-nums;
}
.connection-check {
  border-top: 1px solid var(--app-line);
  padding-top: var(--app-space-2);
  justify-content: space-between;
}

@container (max-width: 690px) {
  .provider-card { padding-inline: var(--app-space-3); gap: var(--app-space-2); grid-template-columns: 26% minmax(0, 1fr) auto; }
  .provider-identity { gap: var(--app-space-2); }
}

@container (max-width: 610px) {
  .loading-slots { grid-template-columns: minmax(0, 1fr); }
  .provider-tools { flex-wrap: wrap; }
  .provider-filters { width: 100%; }
  .provider-filters select, .provider-filters :deep(.t-input), .provider-actions .t-button,
  .model-chip, .empty-state .t-button { min-height: 44px; }
  .provider-card { grid-template-columns: minmax(0, 1fr) auto; }
  .provider-actions { grid-column: 2; grid-row: 1; }
  .model-chips { grid-column: 1/-1; }
  .model-chips .model-chip { max-width:100%; }
}

@container (max-width: 440px) {
  .section-header__top { padding-right: 0; }
  .model-title-help { width: 44px; height: 44px; }
  .model-header-actions { gap: var(--app-space-2); }
  .model-header-actions .t-button { min-height: 44px; padding-inline: var(--app-space-2); }
  .provider-filters { grid-template-columns: 84px minmax(0, 1fr); }
}

@media (max-width: 720px) {
  .connection-panel .t-button { min-width: 44px; min-height: 44px; }
}

.model-usage-dialog__description {
  margin: 0 0 16px;
  color: var(--td-text-color-secondary);
  line-height: 1.6;
}

.model-usage-dialog__content {
  max-height: min(58vh, 560px);
  overflow-y: auto;
  padding-right: 4px;
}

.model-usage-group {
  & + & {
    margin-top: 20px;
  }

  h3 {
    margin: 0 0 8px;
    font-size: var(--app-text-base);
    font-weight: 600;
    color: var(--td-text-color-primary);
  }

  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-md);
    overflow: hidden;
  }

  li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 10px 12px;

    & + li {
      border-top: 1px solid var(--td-component-stroke);
    }
  }
}

.model-usage-truncated {
  margin: 8px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  line-height: 1.5;
}

.model-usage-resource {
  min-width: 0;

  strong {
    display: block;
    margin-bottom: 6px;
    overflow: hidden;
    color: var(--td-text-color-primary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.model-usage-bindings {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.model-usage-memory {
  padding: 10px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
}

.model-usage-dialog__actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 20px;
}

</style>
