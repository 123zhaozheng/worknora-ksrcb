<script setup lang="ts">
import { computed } from 'vue'
import type { BankModelState } from './bankModelPolicy'

const props = defineProps<{ state: BankModelState; id: string; compact?: boolean; dotOnly?: boolean }>()
const check = computed(() => props.state.policy?.checks[props.id])
const result = computed(() => {
  if (props.state.checking.has(props.id)) return 'checking'
  if (props.state.failed.has(props.id)) return 'error'
  if (!props.state.policy) return 'unavailable'
  if (!check.value) return 'unchecked'
  return check.value.ok ? 'passed' : 'failed'
})
const labels = {
  checking: '检测中…', error: '检测请求失败，请重试', unavailable: '检测记录不可用',
  unchecked: '未检测', passed: '检测通过', failed: '检测失败',
}
const recorded = computed(() => result.value === 'passed' || result.value === 'failed')
const time = computed(() => check.value && new Date(check.value.at).toLocaleString('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
}))
const fullTime = computed(() => recorded.value && check.value ? new Date(check.value.at).toLocaleString('zh-CN') : undefined)
</script>

<template>
  <span v-if="dotOnly" class="status-dot" :class="result" role="img" :aria-label="labels[result]"
    :title="[labels[result], fullTime].filter(Boolean).join(' · ')" />
  <span v-else class="check-status" :class="[result, { compact }]" role="status" :title="fullTime">
    <span class="check-label">{{ labels[result] }}</span>
    <template v-if="recorded && check">
      <time :datetime="check.at">{{ time }}</time>
      <slot :latency="check.latency_ms" />
    </template>
  </span>
</template>

<style scoped>
.check-status {
  display: inline-flex;
  align-items: center;
  gap: 0 var(--app-space-1);
  flex-wrap: wrap;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  font-variant-numeric: tabular-nums;
  line-height: 1.5;
}
.check-label { display: inline-flex; align-items: center; gap: 6px; }
.status-dot, .compact .check-label::before {
  content: '';
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: var(--app-radius-pill);
  background: currentColor;
}
.status-dot { color: var(--app-ink-3); }
.status-dot.passed, .compact.passed .check-label { color: var(--app-status-ok); }
.status-dot.checking, .checking .check-label { color: var(--app-status-pending); }
.status-dot.failed, .status-dot.error, .failed .check-label, .error .check-label { color: var(--app-status-danger); }
time { white-space: nowrap; }
.compact time {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
}
</style>
