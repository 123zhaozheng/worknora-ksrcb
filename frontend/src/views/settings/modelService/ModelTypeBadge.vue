<script setup lang="ts">
import type { ConnectionModelType } from '@/api/bankModelService'

defineProps<{ type: ConnectionModelType; iconOnly?: boolean }>()

const types = {
  KnowledgeQA: { icon: 'chat', label: 'modelSettings.service.common.types.qa' },
  Embedding: { icon: 'layers', label: 'modelSettings.service.common.types.embedding' },
  Rerank: { icon: 'model-rank', label: 'modelSettings.service.common.types.rerank' },
  VLLM: { icon: 'model-multimodal', label: 'modelSettings.service.common.types.vision' },
} satisfies Record<ConnectionModelType, { icon: string; label: string }>
</script>

<template>
  <KxzIcon v-if="iconOnly" :name="types[type].icon" class="capability-icon" size="15px" aria-hidden="true" />
  <span v-else class="model-type-badge">
    <KxzIcon :name="types[type].icon" class="capability-icon" size="14px" aria-hidden="true" />
    {{ $t(types[type].label) }}
  </span>
</template>

<style scoped>
.capability-icon {
  /* Keep fine glyphs legible in compact selectors without thickening the text. */
  stroke-width: 2.25;
  flex: none;
}
.model-type-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  flex: none;
  width: fit-content;
  height: 20px;
  box-sizing: border-box;
  padding: 0 6px;
  border: 1px solid transparent;
  border-radius: var(--app-radius-sm);
  color: var(--app-ink-2);
  background: var(--app-sidebar);
  font-size: var(--app-text-xs);
  font-weight: 500;
  line-height: 18px;
  letter-spacing: normal;
  white-space: nowrap;
  vertical-align: middle;
}
</style>
