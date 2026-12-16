<script setup lang="ts">
import { computed } from 'vue'

type Tone = 'idle' | 'ok' | 'pending' | 'danger'
const props = defineProps<{
  label: string
  tone?: Tone
  icon?: string
  inline?: boolean
  kind?: 'status' | 'attribute'
}>()
const text = computed(() => props.label === '已失效' ? '已过期' : props.label)
const restrictedLevels = new Set(['内部', '秘密', '机密'])
const sensitivity = new Set([...restrictedLevels, '公开', '未标注', '按文档定级'])
const attribute = computed(() => props.kind === 'attribute' || sensitivity.has(text.value))
const tones: Record<string, Tone> = {
  已发布: 'ok', 已通过: 'ok', 已启用: 'ok', 已授权: 'ok', 现行有效: 'ok', 已复核: 'ok', 已解析: 'ok',
  待审批: 'pending', 待处理: 'pending', 审批中: 'pending', 解析中: 'pending', 待复核: 'pending',
  待确认: 'pending', 即将到期: 'pending', 周期复核逾期: 'pending',
  已驳回: 'danger', 解析失败: 'danger', 已过期: 'danger',
}
const color = computed(() => attribute.value ? 'idle' : props.tone || tones[text.value] || 'idle')
const statusIcon = computed(() => {
  if (props.icon) return props.icon
  if (restrictedLevels.has(text.value)) return 'lock-on'
  return color.value === 'ok' && !props.inline ? 'check' : undefined
})
</script>

<template>
  <span class="status-badge" :class="{ 'status-badge--inline': inline && !attribute }" :data-tone="color" :data-kind="attribute ? 'attribute' : 'status'">
    <KxzIcon v-if="statusIcon" :name="statusIcon" size="12px" aria-hidden="true" />
    <span v-else-if="!attribute" class="status-badge__dot" aria-hidden="true" />
    <span class="status-badge__label">{{ text }}</span>
  </span>
</template>

<style scoped>
.status-badge {
  --badge-dot: var(--app-status-idle-dot);
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  max-inline-size: 100%;
  min-block-size: 22px;
  box-sizing: border-box;
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-pill);
  color: var(--app-ink-2);
  background: var(--app-sidebar);
  font: 500 var(--app-text-xs)/1.5 var(--app-font-family);
  text-align: start;
  vertical-align: middle;
}
.status-badge__label { min-inline-size: 0; overflow-wrap: anywhere; }
.status-badge__dot {
  flex: none;
  width: 5px;
  height: 5px;
  border-radius: var(--app-radius-pill);
  background: var(--badge-dot);
}
.status-badge :deep(.t-icon) { flex: none; }
[data-kind="attribute"] { border-radius: var(--app-radius-xs); }
[data-tone="ok"] {
  --badge-dot: var(--app-status-ok-dot);
  color: var(--app-status-ok);
  background: var(--app-status-ok-bg);
}
[data-tone="pending"] {
  --badge-dot: var(--app-status-pending-dot);
  color: var(--app-status-pending);
  background: var(--app-status-pending-bg);
}
[data-tone="danger"] {
  --badge-dot: var(--app-status-danger-dot);
  color: var(--app-status-danger);
  background: var(--app-status-danger-bg);
}
.status-badge.status-badge--inline { gap:6px; min-block-size:18px; padding:0; background:none; }
.status-badge--inline .status-badge__dot { width:6px; height:6px; background:currentColor; }
</style>
