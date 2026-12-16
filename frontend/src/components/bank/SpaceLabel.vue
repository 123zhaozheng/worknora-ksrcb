<script setup lang="ts">
// Space marker: monochrome line icon + label. Never coloured badges.
import { useI18n } from 'vue-i18n'
import type { Space } from '@/api/bankSpace'
const props = withDefaults(defineProps<{ space: Space; iconOnly?: boolean }>(), { iconOnly: false })
const { t } = useI18n()
const icon = { personal: 'user', department: 'building', plaza: 'internet' } as const
</script>
<template>
  <span class="space-label" :title="t(`bankSpace.space.${props.space}`)">
    <KxzIcon :name="icon[props.space]" size="16px" /><span v-if="!props.iconOnly">{{ t(`bankSpace.space.${props.space}`) }}</span>
  </span>
</template>
<style scoped>
.space-label{display:inline-flex;align-items:center;gap:6px;color:var(--app-ink-2);font-size:var(--app-text-sm)}
</style>
