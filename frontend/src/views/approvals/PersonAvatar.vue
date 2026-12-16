<script setup lang="ts">
// Name initial on a stable grey tone derived from the name (never coloured).
import { computed } from 'vue'
const props = withDefaults(defineProps<{ name: string; size?: number }>(), { size: 24 })
const TONES = [0.06, 0.08, 0.1, 0.12, 0.14] as const
const tone = computed(() => {
  let h = 0
  for (const ch of props.name || '') h = (h * 31 + (ch.codePointAt(0) ?? 0)) >>> 0
  return TONES[h % TONES.length]
})
const initial = computed(() => Array.from((props.name || '?').trim())[0]?.toUpperCase() ?? '?')
</script>
<template>
  <span class="person-avatar" aria-hidden="true"
    :style="{ width: `${size}px`, height: `${size}px`, '--avatar-shade': tone }"
    :class="{ 'is-sm': size <= 22 }">{{ initial }}</span>
</template>
<style scoped>
.person-avatar{flex:none;display:inline-grid;place-items:center;border-radius:var(--app-radius-pill);background:rgba(var(--app-ink-rgb),var(--avatar-shade));color:var(--app-ink);font-size:var(--app-text-sm);font-weight:600;line-height:1;user-select:none}
.person-avatar.is-sm{font-size:var(--app-text-xs)}
</style>
