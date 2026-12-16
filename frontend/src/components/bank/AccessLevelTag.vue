<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccessLevel } from '@/api/bankSpace'
import StatusBadge from './StatusBadge.vue'

defineProps<{ level: AccessLevel; size?: 'small' | 'medium'; hint?: boolean; exact?: boolean }>()
const { t } = useI18n()
const focused = ref(false), hovered = ref(false)
const summary: Record<AccessLevel, AccessLevel> = {
  search_only: 'search_only', read: 'read', download: 'read', edit: 'edit', manage: 'edit',
}
const icon = { search_only: 'search', read: 'browse', download: 'download', edit: 'edit-1', manage: 'setting-1' }
</script>
<template>
  <t-tooltip :delay="hint ? 300 : undefined" :visible="focused || hovered" @visible-change="hovered = $event" :content="t(`bankSpace.levelHint.${level}`)" :disabled="!hint && level === summary[level]">
    <StatusBadge class="access-level" :tabindex="hint ? 0 : undefined"
      @focus="focused = true" @blur="focused = false" @keydown.esc="focused = hovered = false" kind="attribute" :label="t(`bankSpace.level.${exact ? level : summary[level]}`)"
      :icon="icon[level]" :aria-label="t(`bankSpace.levelHint.${level}`)" />
  </t-tooltip>
</template>
