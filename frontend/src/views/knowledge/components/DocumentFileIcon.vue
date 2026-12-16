<template>
  <span v-if="sourceType === 'manual' || sourceType === 'url'" class="document-source-icon"
    :class="`document-source-icon--${sourceType}`" aria-hidden="true">
    <svg viewBox="0 0 32 38" fill="none">
      <path class="file-sheet" d="M6 1.5h13L28.5 11v22A3.5 3.5 0 0 1 25 36.5H6A3.5 3.5 0 0 1 2.5 33V5A3.5 3.5 0 0 1 6 1.5Z" />
      <path class="file-fold" d="M19 1.5V8a3 3 0 0 0 3 3h6.5" />
      <path class="file-lines" d="M8 14h9M8 18h14" />
    </svg>
    <span class="document-source-icon__badge"><KxzIcon :name="sourceType === 'manual' ? 'edit' : 'link'" size="10px" /></span>
  </span>
  <FileTypeGlyph v-else :file-name="fileName" />
</template>

<script setup lang="ts">
import FileTypeGlyph from '@/components/FileTypeGlyph.vue';
defineProps<{ sourceType?: string; fileName: string }>();
</script>

<style scoped lang="less">
@import '@/components/css/artifact-file-icon.less';
.document-source-icon {
  position: relative;
  display: inline-flex;
  flex: 0 0 32px;
  width: 32px;
  height: 38px;
  color: var(--app-ink-3);
  &--url { color: var(--app-on-selected); }
  > svg { .artifact-file-icon-style(); color: inherit; }
  &__badge {
    position: absolute;
    right: 0;
    bottom: 1px;
    display: flex;
    align-items: center;
    justify-content: center;
    width: 18px;
    height: 13px;
    border-radius: var(--app-radius-xs);
    background: currentColor;
    .t-icon { color: var(--app-surface); font-size: var(--app-text-2xs); }
  }
}
.artifact-file-icon { width: 32px; height: 38px; }
</style>
