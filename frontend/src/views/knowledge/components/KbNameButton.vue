<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'

const props = defineProps<{ name: string; switchable?: boolean }>()
const text = ref<HTMLElement>()
const overflow = ref(0)
const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)')
const reduce = ref(reducedMotion.matches)
const updateMotion = () => { reduce.value = reducedMotion.matches }

function measure() {
  const el = text.value
  overflow.value = el ? Math.max(0, el.scrollWidth - el.clientWidth) : 0
}

let observer: ResizeObserver
onMounted(() => {
  observer = new ResizeObserver(measure)
  if (text.value) observer.observe(text.value)
  reducedMotion.addEventListener('change', updateMotion)
})
watch(() => props.name, measure, { flush: 'post' })
onUnmounted(() => {
  observer.disconnect()
  reducedMotion.removeEventListener('change', updateMotion)
})
</script>

<template>
  <button type="button" class="breadcrumb-link" :title="reduce && overflow ? name : undefined">
    <span class="name-window">
      <span ref="text" class="name-text" :class="{ scrollable: overflow && !reduce }"
        :style="{ '--name-offset': -overflow + 'px', '--name-duration': Math.max(0.6, overflow / 42) + 's' }">{{ name }}</span>
    </span>
    <t-icon v-if="switchable" name="chevron-down" size="16px" aria-hidden="true" />
  </button>
</template>

<style scoped>
.breadcrumb-link {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  box-sizing: border-box;
  max-width: 100%;
  height: max(36px, var(--app-icon-button));
  padding: 0 var(--app-space-3);
  border: 0;
  border-radius: var(--app-radius-md);
  background: transparent;
  color: inherit;
  font: inherit;
  letter-spacing: inherit;
  cursor: pointer;
  transition: background-color var(--app-motion-fast);
}
.breadcrumb-link:hover:enabled { background: var(--app-hover); }
.breadcrumb-link :deep(.t-icon) { flex: none; color: var(--app-ink-2); }
.name-window { min-width: 0; overflow: hidden; }
.name-text {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.breadcrumb-link:is(:hover, :focus-visible) .scrollable {
  overflow: visible;
  text-overflow: clip;
  animation: reveal-name var(--name-duration) linear var(--app-motion-base) forwards;
}
@keyframes reveal-name {
  to { transform: translateX(var(--name-offset)); }
}
</style>
