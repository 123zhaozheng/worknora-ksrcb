<template>
  <div class="wk-empty-state" :class="{ 'wk-empty-state--compact': compact }">
    <div v-if="$slots.icon || icon || image" class="wk-empty-state__icon" aria-hidden="true">
      <slot name="icon">
        <img v-if="image" :src="image" alt="" aria-hidden="true" />
        <KxzIcon v-else :name="icon" />
      </slot>
    </div>
    <div class="wk-empty-state__title">{{ title }}</div>
    <div v-if="description || $slots.description" class="wk-empty-state__desc">
      <slot name="description">{{ description }}</slot>
    </div>
    <div v-if="$slots.default" class="wk-empty-state__actions">
      <slot />
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * 统一的空状态：图标 / 标题 / 描述 / 操作区。
 * 列表页用 `icon`（本地图标名），需要插图时用 `image`；`compact` 用于抽屉、卡片等小容器。
 */
withDefaults(
  defineProps<{
    title: string
    description?: string
    icon?: string
    image?: string
    compact?: boolean
  }>(),
  { description: '', icon: '', image: '', compact: false },
)
</script>

<style lang="less" scoped>
.wk-empty-state {
  flex: 1;
  display: grid;
  justify-items: center;
  align-content: center;
  gap: var(--app-space-2);
  min-inline-size: 0;
  padding: var(--app-space-8) var(--app-space-4);
  text-align: center;
  overflow-wrap: anywhere;
}
.wk-empty-state--compact { padding: var(--app-space-5) var(--app-space-3); }

.wk-empty-state__icon {
  display: grid;
  place-items: center;
  inline-size: var(--app-space-10);
  block-size: var(--app-space-10);
  color: var(--app-ink-2);
  font-size: calc(var(--app-space-8) + var(--app-space-2));
  img { width: 100%; height: 100%; object-fit: contain; }
}
.wk-empty-state__title {
  color: var(--app-ink);
  font: 600 var(--app-text-label)/1.47 var(--app-font-family);
}
.wk-empty-state__desc {
  max-inline-size: 34ch;
  color: var(--app-ink-2);
  font: 400 var(--app-text-sm)/1.54 var(--app-font-family);
}
.wk-empty-state__actions {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  margin-top: var(--app-space-2);
}
</style>
