<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  label: string
  tone?: 'idle' | 'ok' | 'pending' | 'danger'
  icon?: string
}>()
const text = computed(() => props.label === '已失效' ? '已过期' : props.label)
const color = computed(() => {
  if (props.tone) return props.tone
  if (['机密', '已驳回', '解析失败'].includes(text.value)) return 'danger'
  if (['待复核', '周期复核逾期', '已过期', '即将到期', '待确认', '审批中', '秘密'].includes(text.value)) return 'pending'
  if (['可编辑', '已授权', '已通过', '现行有效', '已复核'].includes(text.value)) return 'ok'
  return 'idle'
})
</script>

<template>
  <span class="status-badge" :data-tone="color">
    <t-icon v-if="icon" :name="icon" size="12px" aria-hidden="true" />{{ text }}
  </span>
</template>

<style scoped>
.status-badge{display:inline-flex;align-items:center;justify-content:center;gap:var(--app-space-1);width:fit-content;max-width:100%;box-sizing:border-box;min-height:22px;padding:0 var(--app-space-2);border-radius:var(--app-radius-pill);font:500 var(--app-text-sm)/1.5 var(--app-font-family);white-space:nowrap;color:var(--app-ink-2);background:var(--app-hover);vertical-align:middle}
[data-tone=ok]{color:var(--app-status-ok);background:var(--app-status-ok-bg)}
[data-tone=pending]{color:var(--app-status-pending);background:var(--app-status-pending-bg)}
[data-tone=danger]{color:var(--app-status-danger);background:var(--app-status-danger-bg)}
</style>
