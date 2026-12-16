<script setup lang="ts">
// Calm vertical timeline shared by the approval detail and the public registration status page.
// The signed history uses quiet markers; the status badge carries the colour.
import type { TimelineItem } from './format'
defineProps<{ steps: TimelineItem[] }>()
</script>
<template>
  <ol class="timeline">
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
</style>
