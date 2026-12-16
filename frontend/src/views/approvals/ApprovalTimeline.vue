<script setup lang="ts">
// Keep the public status page vertical. The inbox may lay three short steps side by side.
// The signed history uses quiet markers; the status badge carries the colour.
import type { TimelineItem } from './format'
defineProps<{ steps: TimelineItem[]; horizontal?: boolean }>()
</script>
<template>
  <ol class="timeline" :class="{ 'timeline--inbox': horizontal,
    'timeline--row': horizontal && steps.length === 3 && steps.every(step => step.title.length <= 9 && (step.content?.length ?? 0) <= 28) }">
    <li v-for="(s, i) in steps" :key="i" class="timeline__item" :class="`is-${s.status}`" :aria-current="s.status === 'process' ? 'step' : undefined">
      <span class="timeline__marker" aria-hidden="true">
        <KxzIcon v-if="s.status === 'finish'" name="check" size="12px" />
        <KxzIcon v-else-if="s.status === 'error'" name="close" size="12px" />
      </span>
      <span class="timeline__text">
        <span class="timeline__title">{{ s.title }}</span>
        <span v-if="s.content" class="timeline__content">{{ s.content }}</span>
      </span>
    </li>
  </ol>
</template>
<style scoped>
.timeline{list-style:none;margin:0;padding:0}
.timeline__item{position:relative;display:flex;gap:var(--app-space-3);padding-bottom:var(--app-space-4)}
.timeline__item:last-child{padding-bottom:0}
.timeline__item:not(:last-child)::before{content:'';position:absolute;left:9px;top:22px;bottom:2px;width:1px;background:var(--app-line-strong)}
.timeline__item.is-finish:not(:last-child)::before{background:var(--app-ink-3)}
.timeline__marker{flex:none;display:grid;place-items:center;box-sizing:border-box;width:19px;height:19px;margin-top:1px;border-radius:var(--app-radius-pill);border:1px solid var(--app-line-strong);background:var(--app-surface);color:var(--app-surface)}
.is-finish .timeline__marker{border-color:var(--app-ink);background:var(--app-ink)}
.is-process .timeline__marker{border-color:var(--app-ink-2);background:var(--app-surface)}
.is-process .timeline__marker::after{content:'';width:7px;height:7px;border-radius:var(--app-radius-pill);background:var(--app-ink-2)}
.is-error .timeline__marker{border-color:var(--app-ink-2);background:var(--app-sidebar);color:var(--app-ink)}
.timeline__text{display:grid;gap:2px;min-width:0}
.timeline__title{font-size:var(--app-text-base);font-weight:500;line-height:21px;color:var(--app-ink)}
.is-default .timeline__title{color:var(--app-ink-2);font-weight:400}
.timeline__content{color:var(--app-ink-2);font-size:var(--app-text-sm);line-height:18px;font-variant-numeric:tabular-nums;overflow-wrap:anywhere;white-space:pre-wrap}
.timeline--inbox .timeline__item { gap:8px; min-width:0; }
.timeline--inbox .timeline__marker { width:20px; height:20px; margin-top:0; }
.timeline--inbox .timeline__title { overflow-wrap:anywhere; line-height:22px; }
.timeline--inbox .timeline__content { font-size:var(--app-text-xs); }
@container (min-width:660px) {
  .timeline--row { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:16px; }
  .timeline--row .timeline__item { padding-bottom:0; }
  .timeline--row .timeline__item:not(:last-child)::before { left:24px; right:-8px; width:auto; top:10px; bottom:auto; height:1px; }
  .timeline--row .timeline__title { position:relative; width:fit-content; padding-right:8px; background:var(--kx-paper); }
}
</style>
