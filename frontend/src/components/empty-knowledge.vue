<script setup lang="ts">
import { MAX_FILE_SIZE_MB } from '@/utils'
import EmptyState from './EmptyState.vue'
import WaterTown from './bank/WaterTown.vue'

defineProps<{ canEdit: boolean }>()
</script>

<template>
  <EmptyState :icon="canEdit ? 'file-add' : 'file'" :title="$t('knowledgeBase.emptyDocuments')">
    <template #icon><WaterTown class="bridge" /></template>
    <template v-if="canEdit" #description>
      <div>{{ $t('knowledgeBase.emptyKnowledgeDragDrop') }}</div>
      <div>{{ $t('knowledgeBase.documentSizeLimit', { size: MAX_FILE_SIZE_MB }) }}</div>
    </template>
    <template v-else #description>此知识库还没有可阅读的文档。</template>
    <slot />
  </EmptyState>
</template>

<style scoped>
.bridge{width:96px;color:var(--app-ink-2)}
.wk-empty-state :deep(.wk-empty-state__icon){width:96px;background:none;border:none}
@media (max-height: 620px) {
  .wk-empty-state { padding-block: var(--app-space-3); }
}
</style>
