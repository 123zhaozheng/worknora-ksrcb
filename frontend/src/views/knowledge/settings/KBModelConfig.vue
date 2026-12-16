<template>
  <div class="kb-model-config">
    <div class="section-header">
      <h2>{{ $t('knowledgeEditor.models.title') }}</h2>
      <p class="section-description">{{ $t('knowledgeEditor.models.description') }}</p>
    </div>

    <div class="settings-group">
      <!-- LLM 大语言模型 -->
      <div class="setting-row" data-guide="kb-create-llm">
        <div class="setting-info">
          <label>{{ $t('knowledgeEditor.models.llmLabel') }} <span class="required">*</span></label>
          <p class="desc">{{ $t('knowledgeEditor.models.llmDesc') }}</p>
        </div>
        <div class="setting-control">
          <ModelSelector
            ref="llmSelectorRef"
            model-type="KnowledgeQA"
            :selected-model-id="config.llmModelId"
            :all-models="allModels"
            @update:selected-model-id="handleLLMChange"
            allow-add
            @add-model="handleAddModel('chat')"
            :placeholder="$t('knowledgeEditor.models.llmPlaceholder')"
          />
        </div>
      </div>

      <!-- Embedding 嵌入模型: RAG 检索启用时必填; 纯 Wiki 时可选(用于目录归类相似度) -->
      <div v-if="ragEnabled !== false || wikiEnabled" class="setting-row" data-guide="kb-create-embedding">
        <div class="setting-info">
          <label>
            {{ $t('knowledgeEditor.models.embeddingLabel') }}
            <span v-if="ragEnabled" class="required">*</span>
            <span v-else-if="wikiEnabled" class="optional">{{ $t('knowledgeEditor.models.embeddingOptional') }}</span>
          </label>
          <p class="desc">
            {{ (wikiEnabled && ragEnabled === false)
              ? $t('knowledgeEditor.models.embeddingWikiOptionalDesc')
              : $t('knowledgeEditor.models.embeddingDesc') }}
          </p>
        </div>
        <div class="setting-control setting-control--stacked">
          <ModelSelector
            v-if="!embeddingLocked"
            model-type="Embedding"
            :selected-model-id="config.embeddingModelId"
            :all-models="allModels"
            :clearable="ragEnabled === false && wikiEnabled"
            @update:selected-model-id="handleEmbeddingChange"
            allow-add
            @add-model="handleAddModel('embedding')"
            :placeholder="$t('knowledgeEditor.models.embeddingPlaceholder')"
          />
          <div class="embedding-summary" role="status" aria-live="polite">
            <div class="embedding-summary-main">
              <span class="embedding-summary-label">{{ $t('bankAdmin.modelService.knowledgeModel.embeddingLabelWithColon') }}</span>
              <BankModelIcon
                v-if="embeddingModel"
                family
                :provider="embeddingModel.parameters?.provider"
                :model="embeddingModel.name"
                :size="15"
              />
              <strong :title="embeddingName">{{ embeddingName }}</strong>
              <span v-if="embeddingDimension" class="embedding-summary-dimension">· {{ embeddingDimension }}</span>
            </div>
            <p v-if="embeddingLocked" class="locked-hint">
              <KxzIcon name="lock-on" class="locked-hint-icon" />
              <span>{{ $t('knowledgeEditor.models.embeddingLocked') }}</span>
            </p>
            <p v-if="differsFromDefault" class="embedding-difference">
              {{ $t('bankAdmin.modelService.knowledgeModel.differs') }}<template v-if="defaultSummary">（{{ $t('bankAdmin.modelService.knowledgeModel.defaultLabel') }}{{ defaultSummary }}）</template>
            </p>
            <p v-else-if="defaults.failed" class="embedding-difference">
              {{ $t('bankAdmin.modelService.kbModelConfig.defaultLoadFailed') }}
              <button type="button" @click="defaults.refresh()">{{ $t('bankAdmin.modelService.common.retry') }}</button>
            </p>
          </div>
        </div>
      </div>

      <!-- Wiki 合成模型 (仅当 Wiki 启用时显示) -->
      <div v-if="wikiEnabled" class="setting-row">
        <div class="setting-info">
          <label>{{ $t('knowledgeEditor.wiki.synthesisModelLabel') }}</label>
          <p class="desc">{{ $t('knowledgeEditor.wiki.synthesisModelTip') }}</p>
        </div>
        <div class="setting-control">
          <ModelSelector
            model-type="KnowledgeQA"
            :selected-model-id="config.wikiSynthesisModelId"
            :all-models="allModels"
            clearable
            @update:selected-model-id="handleWikiModelChange"
            allow-add
            @add-model="handleAddModel('knowledgeqa')"
            :placeholder="$t('knowledgeEditor.wiki.synthesisModelPlaceholder')"
          />
        </div>
      </div>

    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useUIStore } from '@/stores/ui'
import ModelSelector from '@/components/ModelSelector.vue'
import BankModelIcon from '@/components/BankModelIcon.vue'
import { useI18n } from 'vue-i18n'
import { get } from '@/utils/request'
import { useLibraryModels } from '../bankLibraryModels'

interface ModelConfig {
  llmModelId?: string
  embeddingModelId?: string
  vllmModelId?: string
  wikiSynthesisModelId?: string
}

interface Props {
  config: ModelConfig
  hasFiles: boolean
  wikiEnabled?: boolean
  ragEnabled?: boolean
  allModels?: any[]
}

const props = defineProps<Props>()

const emit = defineEmits<{
  'update:config': [value: ModelConfig]
}>()

const uiStore = useUIStore()
const { t } = useI18n()
const defaults = useLibraryModels(get)

const llmSelectorRef = ref<InstanceType<typeof ModelSelector>>()
const embeddingLocked = computed(() => props.ragEnabled && props.hasFiles)

const embeddingModel = computed(() => (props.allModels || []).find(model =>
  model?.id === props.config.embeddingModelId))
const embeddingName = computed(() => {
  const id = props.config.embeddingModelId?.trim()
  if (!id) return t('bankAdmin.modelService.kbModelConfig.unselected')
  const model = embeddingModel.value
  return model?.display_name?.trim() || model?.name?.trim() || id
})
const embeddingDimension = computed(() => {
  const model = embeddingModel.value
  const raw = model?.parameters?.embedding_parameters?.dimension ?? model?.dimension
  if (typeof raw === 'number' && Number.isFinite(raw) && raw > 0) {
    return t('bankAdmin.modelService.common.dimensionValue', { value: raw })
  }
  return props.config.embeddingModelId?.trim()
    ? t('bankAdmin.modelService.common.unknownDimension')
    : ''
})
const defaultEmbedding = computed(() => defaults.usage?.embedding)
const differsFromDefault = computed(() => {
  const id = props.config.embeddingModelId?.trim()
  const defaultId = defaultEmbedding.value?.id?.trim()
  return !!id && !!defaultId && id !== defaultId
})
const defaultSummary = computed(() => {
  const slot = defaultEmbedding.value
  if (!slot?.id) return ''
  return [
    slot.name || slot.id,
    slot.dimension ? t('bankAdmin.modelService.common.dimensionValue', { value: slot.dimension }) : '',
  ].filter(Boolean).join(' · ')
})

onMounted(() => {
  void defaults.load('personal')
})

const handleLLMChange = (modelId: string) => {
  emit('update:config', {
    ...props.config,
    llmModelId: modelId
  })
}

const handleEmbeddingChange = (modelId: string) => {
  emit('update:config', {
    ...props.config,
    embeddingModelId: modelId
  })
}

const handleWikiModelChange = (modelId: string) => {
  emit('update:config', {
    ...props.config,
    wikiSynthesisModelId: modelId
  })
}

const handleAddModel = (subSection: string) => {
  uiStore.openSettings('models', subSection)
}
</script>

<style lang="less" scoped>
.kb-model-config {
  width: 100%;
}

.section-header {
  margin-bottom: 20px;

  h2 {
    font-size: var(--app-text-3xl);
    font-weight: 600;
    color: var(--td-text-color-primary);
    margin: 0 0 6px 0;
  }

  .section-description {
    font-size: var(--app-text-base);
    color: var(--td-text-color-secondary);
    margin: 0;
    line-height: 1.5;
  }
}

.settings-group {
  display: flex;
  flex-direction: column;
  gap: 0;
}

.setting-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  padding: 16px 0;
  border-bottom: 1px solid var(--td-component-stroke);

  &:last-child {
    border-bottom: none;
  }
}

.setting-info {
  flex: 0 0 40%;
  max-width: 40%;
  padding-right: 24px;

  label {
    font-size: var(--app-text-lg);
    font-weight: 500;
    color: var(--td-text-color-primary);
    display: block;
    margin-bottom: 4px;

    .required {
      color: var(--td-error-color);
      margin-left: 2px;
    }

    .optional {
      color: var(--td-text-color-placeholder);
      font-size: var(--app-text-sm);
      font-weight: 400;
      margin-left: 4px;
    }
  }

  .desc {
    font-size: var(--app-text-md);
    color: var(--td-text-color-secondary);
    margin: 0;
    line-height: 1.5;
  }
}

.setting-control {
  flex: 0 0 55%;
  max-width: 55%;
  display: flex;
  justify-content: flex-end;
  align-items: flex-start;

  &--stacked {
    flex-direction: column;
    align-items: stretch;
    gap: 6px;
  }
}

.locked-hint {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 18px;
  color: var(--td-text-color-secondary);

  .locked-hint-icon {
    flex-shrink: 0;
    margin-top: 2px;
    font-size: var(--app-text-base);
    color: var(--td-text-color-placeholder);
  }
}

.embedding-summary {
  box-sizing: border-box;
  display: grid;
  gap: var(--app-space-1);
  width: 100%;
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-lg);
  background: var(--app-bg);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.5;
  text-align: left;
}

.embedding-summary-main {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-1) var(--app-space-2);
  min-width: 0;

  strong {
    min-width: 0;
    overflow-wrap: anywhere;
    color: var(--app-ink);
    font-weight: 500;
  }
}

.embedding-summary-label {
  color: var(--app-ink);
  font-weight: 500;
  white-space: nowrap;
}

.embedding-summary-dimension {
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.embedding-difference {
  margin: 0;
  overflow-wrap: anywhere;
  color: var(--app-status-pending);

  button {
    margin-left: var(--app-space-1);
    padding: 0;
    border: 0;
    background: none;
    color: var(--app-ink);
    font: inherit;
    font-weight: 500;
    text-decoration: underline;
    cursor: pointer;

    &:focus-visible {
      outline: 2px solid var(--app-ink);
      outline-offset: 2px;
    }
  }
}

@media (max-width: 720px) {
  .setting-row {
    flex-direction: column;
    gap: var(--app-space-2);
  }

  .setting-info {
    flex: 1 1 auto;
    max-width: 100%;
    padding-right: 0;
  }

  .setting-control {
    flex: 1 1 auto;
    width: 100%;
    max-width: 100%;
    justify-content: flex-start;
  }
}
</style>

