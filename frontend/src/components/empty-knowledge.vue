<script setup lang="ts">
import { MAX_FILE_SIZE_MB } from '@/utils'
import EmptyState from './EmptyState.vue'
import LibraryBridge from './bank/LibraryBridge.vue'

defineProps<{ canEdit: boolean }>()
</script>

<template>
  <EmptyState :icon="canEdit ? 'file-add' : 'file'" :title="$t('knowledgeBase.emptyDocuments')">
    <template #icon><LibraryBridge /></template>
    <template v-if="canEdit" #description>
      <div>{{ $t('knowledgeBase.emptyKnowledgeDragDrop') }}</div>
      <div>{{ $t('knowledgeBase.documentSizeLimit', { size: MAX_FILE_SIZE_MB }) }}</div>
    </template>
    <template v-else #description>此知识库还没有可阅读的文档。</template>
    <slot />
  </EmptyState>
</template>

<style scoped>
.wk-empty-state { gap: 0; padding: 32px 16px; }
.wk-empty-state :deep(.wk-empty-state__icon) { width: 124px; height: 76px; background: none; border: 0; }
.wk-empty-state :deep(.wk-empty-state__title) { font: 600 var(--kx-profile-name)/26px var(--kx-font); margin-top: 16px; }
.wk-empty-state :deep(.wk-empty-state__desc) { font: var(--app-text-sm)/20px var(--kx-font); color: var(--kx-sub); margin-top: 8px; }
.wk-empty-state :deep(.wk-empty-state__actions) { margin-top: 20px; }
</style>
