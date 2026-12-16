<script setup lang="ts">
defineProps<{ name: string; switchable?: boolean }>()
</script>

<template>
  <button type="button" class="breadcrumb-link" :title="name">
    <span class="name-text">{{ name }}</span>
    <KxzIcon v-if="switchable" name="chevron-down" size="16px" aria-hidden="true" />
  </button>
</template>

<style scoped>
.breadcrumb-link {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  box-sizing: border-box;
  width: max-content;
  max-width: min(480px, 100%);
  min-height: 32px;
  padding: 0 var(--app-space-1);
  /* Do not subtract the optical inset from max-content: that clips a CJK
     glyph when the switcher is inside a shrink-to-fit breadcrumb. */
  position: relative;
  inset-inline-start: calc(-1 * var(--app-space-1));
  border: 0;
  border-radius: var(--app-radius-md);
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: start;
  cursor: pointer;
}
.breadcrumb-link:focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: 2px; }
.breadcrumb-link :deep(.t-icon) { align-self: center; flex: none; color: var(--app-ink-2); }
.name-text {
  min-width: 0;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
  overflow-wrap: anywhere;
  white-space: normal;
}
@media (max-width: 720px) {
  .breadcrumb-link { min-height: 44px; }
}
@media (hover: hover) {
  .breadcrumb-link:hover:enabled { background: var(--app-hover); }
}
</style>
