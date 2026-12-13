<script setup lang="ts">
import { computed } from 'vue'
import type { BankModelState } from './bankModelPolicy'

const props = defineProps<{ state: BankModelState; id: string }>()
const check = computed(() => props.state.policy?.checks[props.id])
const time = computed(() => check.value && new Date(check.value.at).toLocaleString('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
}))
</script>

<template>
  <span class="check-status" role="status">
    <template v-if="state.checking.has(id)">检测中…</template>
    <template v-else-if="state.failed.has(id)">检测请求失败，请重试</template>
    <template v-else-if="!state.policy">检测记录不可用</template>
    <template v-else-if="check">
      <t-icon :name="check.ok ? 'check-circle' : 'close-circle'" size="14px" aria-hidden="true" />
      <span>{{ check.ok ? '检测通过' : '检测失败' }}</span>
      <time :datetime="check.at" :title="new Date(check.at).toLocaleString('zh-CN')">{{ time }}</time>
      <slot :latency="check.latency_ms" />
    </template>
    <template v-else>未检测</template>
  </span>
</template>

<style scoped>
.check-status{display:inline-flex;align-items:center;gap:var(--app-space-1);flex-wrap:wrap;font-size:var(--app-text-sm);font-variant-numeric:tabular-nums;line-height:1.6;color:var(--app-ink-2)}
.check-status .t-icon{color:var(--app-ink)}
time{margin-inline-start:2px}
</style>
