<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BankModelIcon from '@/components/BankModelIcon.vue'
import { modelRows, useLibraryModels } from './bankLibraryModels'

type SlotKey = 'text' | 'embedding' | 'rerank'

const props = withDefaults(defineProps<{
  models: ReturnType<typeof useLibraryModels>
  title: string
  disabled: boolean
  isAdmin?: boolean
}>(), { isAdmin: false })
const defaults = useLibraryModels(async (url, config) => (await import('@/utils/request')).get(url, config))
const notice = ref<HTMLElement>()
const slotKeys: readonly SlotKey[] = ['text', 'embedding', 'rerank']
const { t } = useI18n()

const rows = computed(() => props.models.usage
  ? modelRows(props.models.usage).map((row, index) => ({
    ...row,
    key: slotKeys[index],
    label: slotKeys[index] === 'embedding'
      ? t('bankAdmin.modelService.knowledgeModel.embeddingLabel')
      : row.label,
  }))
  : [])
const missingRows = computed(() => {
  const missing = rows.value.filter(row => props.models.usage?.[row.key]?.source === 'missing')
  return missing.length > 1 ? missing : []
})
const visibleRows = computed(() => rows.value.filter(row => !missingRows.value.includes(row)))
const missingRowLabel = computed(() => missingRows.value.map(row => row.label).join('、'))
const message = computed(() => {
  if (props.models.failed) return t('bankAdmin.modelService.librarySummary.loadFailed')
  if (!props.models.blocked) return props.models.change
  if (!props.isAdmin) return props.models.blocked
  return `先在设置 → 模型服务配置${props.models.missingRequired.join('和')}模型。`
})
const embedding = computed(() => props.models.usage?.embedding)
const globalDefault = computed(() => {
  const slot = defaults.usage?.embedding
  if (!slot?.id?.trim()) return undefined
  const dimension = typeof slot.dimension === 'number' && Number.isFinite(slot.dimension) && slot.dimension > 0
    ? slot.dimension
    : undefined
  return { id: slot.id.trim(), name: slot.name || slot.id, dimension }
})
const differsFromDefault = computed(() => embedding.value?.source === 'bound' &&
  !!embedding.value.id &&
  !!globalDefault.value?.id &&
  embedding.value.id !== globalDefault.value.id)
const defaultSummary = computed(() => globalDefault.value
  ? [
    globalDefault.value.name,
    globalDefault.value.dimension
      ? t('bankAdmin.modelService.common.dimensionValue', { value: globalDefault.value.dimension })
      : '',
  ].filter(Boolean).join(' · ')
  : '')
const defaultError = computed(() => defaults.failed
  ? t('bankAdmin.modelService.librarySummary.defaultFailed')
  : '')

watch(message, value => {
  if (value && props.disabled) notice.value?.scrollIntoView({ block: 'nearest' })
}, { flush: 'post' })

watch(() => props.models.usage, usage => {
  if (usage?.embedding.source === 'bound' && usage.embedding.id?.trim()) {
    void defaults.load('personal')
  } else {
    defaults.reset()
  }
}, { immediate: true })
</script>

<template>
  <section class="model-summary" :aria-label="title" :aria-busy="models.loading">
    <header>
      <strong>{{ title }}</strong>
      <button type="button" :disabled="disabled || models.loading" @click="models.refresh()">
        {{ models.loading
          ? $t('bankAdmin.modelService.librarySummary.loading')
          : models.failed
            ? $t('bankAdmin.modelService.common.retry')
            : $t('bankAdmin.modelService.librarySummary.refresh') }}
      </button>
    </header>
    <dl v-if="rows.length">
      <div v-for="row in visibleRows" :key="row.key">
        <dt>{{ row.label }}</dt>
        <dd>
          <BankModelIcon
            v-if="!row.unavailable && row.name !== $t('bankAdmin.modelService.librarySummary.sortOrder')"
            family :provider="row.provider" :model="row.name" :size="16" />
          <span :title="row.name">{{ row.name }}</span>
          <small v-if="row.dimension && row.key !== 'embedding'">{{ row.dimension }}</small>
          <span v-else-if="row.dimension" class="embedding-dimension">· {{ row.dimension }}</span>
        </dd>
        <dd :class="{ 'is-unavailable': row.unavailable }">{{ row.source }}</dd>
      </div>
      <div v-if="missingRows.length" class="is-grouped">
        <dt>未配置</dt>
        <dd class="grouped-missing"><span :title="missingRowLabel">{{ missingRowLabel }}</span></dd>
      </div>
    </dl>
    <p v-if="differsFromDefault" class="embedding-compare" role="status">
      {{ $t('bankAdmin.modelService.knowledgeModel.differs') }}<template v-if="defaultSummary">（{{ $t('bankAdmin.modelService.knowledgeModel.defaultLabel') }}{{ defaultSummary }}）</template>
    </p>
    <p v-else-if="defaultError" class="embedding-compare" role="alert">
      {{ defaultError }}
      <button type="button" @click="defaults.refresh()">{{ $t('bankAdmin.modelService.common.retry') }}</button>
    </p>
    <p v-if="message" ref="notice" :role="models.failed || models.blocked ? 'alert' : 'status'">{{ message }}</p>
  </section>
</template>

<style scoped>
.model-summary {
  min-width: 0;
  padding-top: 12px;
  border-top: 1px solid var(--kx-line);
  font: 400 var(--app-text-sm)/20px var(--kx-font);
  color: var(--app-ink-2);
}
header,
dd {
  display: flex;
  align-items: center;
  gap: 6px;
}
header {
  justify-content: space-between;
}
strong {
  font-weight: 500;
  color: var(--app-ink);
  font-size: var(--app-text-md);
}
header button,
.embedding-compare button {
  padding: 0;
  border: 0;
  background: none;
  color: var(--app-ink);
  font: inherit;
  font-weight: 500;
  text-decoration: underline;
  cursor: pointer;
}
header button {
  padding: var(--app-space-1) 0;
  color: inherit;
  font-weight: inherit;
  text-decoration: none;
}
header button:hover:not(:disabled) {
  color: var(--app-ink);
  text-decoration: underline;
}
header button:disabled {
  cursor: default;
}
dl,
dd {
  margin: 0;
}
dl > div {
  display: grid;
  grid-template-columns: 96px minmax(0, 1fr) auto;
  gap: 6px;
  align-items: center;
  min-height: 26px;
}
dl > div.is-grouped {
  grid-template-columns: 96px minmax(0, 1fr);
}
.is-grouped dt,
.is-unavailable {
  justify-self: start;
  padding: 0 var(--app-space-1);
  border-radius: var(--app-radius-sm);
  background: var(--app-status-pending-bg);
  color: var(--app-status-pending);
  font-size: var(--app-text-xs);
  font-weight: 500;
}
dd + dd { font-size: var(--app-text-xs); }
dd {
  min-width: 0;
}
dd span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--app-ink);
}
.grouped-missing span {
  overflow: visible;
  white-space: normal;
}
.embedding-dimension {
  overflow: visible;
  color: var(--app-ink-2);
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
small {
  white-space: nowrap;
  font: inherit;
  font-variant-numeric: tabular-nums;
}
p {
  margin: var(--app-space-1) 0 0;
  overflow-wrap: anywhere;
}
.embedding-compare,
p[role="status"] {
  color: var(--app-ink-2);
}
p[role="alert"] { margin-top: 8px; color: var(--kx-bad); }
.embedding-compare button:focus-visible,
header button:focus-visible {
  outline: 2px solid var(--app-focus-border);
  outline-offset: 2px;
}
@media (max-width: 400px) {
  dl > div { grid-template-columns: 76px minmax(0, 1fr); }
  dd + dd { grid-column: 2; }
  dl > div,
  dd {
    gap: var(--app-space-1);
  }
}
</style>
