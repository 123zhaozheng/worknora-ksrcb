<script setup lang="ts">
// Tiled, low-contrast viewer watermark for previews of libraries whose access
// carries `watermark` (docs/bank/space-sharing-contract.md §1.2). It never
// takes pointer events, follows the theme ink colour through a CSS mask and
// moves into the fullscreen element so fullscreen previews keep it.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useBankMe } from '@/api/bankSpace'
import { useAuthStore } from '@/stores/auth'

const props = withDefaults(defineProps<{ cover?: 'container' | 'viewport' }>(), { cover: 'container' })
const { me, ensure } = useBankMe()
const auth = useAuthStore()
const fullscreenEl = ref<Element | null>(null)
const syncFullscreen = () => { fullscreenEl.value = document.fullscreenElement }
onMounted(() => {
  void ensure()
  syncFullscreen()
  document.addEventListener('fullscreenchange', syncFullscreen)
})
onBeforeUnmount(() => document.removeEventListener('fullscreenchange', syncFullscreen))

const today = () => {
  const d = new Date(), pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}
const lines = computed(() => {
  const name = me.value?.name || auth.user?.username || ''
  const email = me.value?.email || auth.user?.email || ''
  return [name, email, today()].filter(Boolean)
})
const escapeXml = (s: string) => s.replace(/[<>&'"]/g, c => ({ '<': '&lt;', '>': '&gt;', '&': '&amp;', "'": '&apos;', '"': '&quot;' })[c] as string)
const mask = computed(() => {
  const text = lines.value.map((line, i) =>
    `<text x="0" y="${i * 22}" font-size="14" font-family="sans-serif">${escapeXml(line)}</text>`).join('')
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="200"><g transform="translate(40 110) rotate(-22)">${text}</g></svg>`
  return `url("data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}")`
})
const style = computed(() => ({ WebkitMaskImage: mask.value, maskImage: mask.value }))
</script>

<template>
  <Teleport :to="(fullscreenEl as HTMLElement) || 'body'" :disabled="!fullscreenEl">
    <div class="preview-watermark" :class="{ 'is-viewport': props.cover === 'viewport' || !!fullscreenEl }" :style="style"
      aria-hidden="true" data-testid="preview-watermark" />
  </Teleport>
</template>

<style scoped>
.preview-watermark{position:absolute;inset:0;z-index:20;pointer-events:none;user-select:none;
  background:var(--app-ink);opacity:.07;-webkit-mask-repeat:repeat;mask-repeat:repeat;-webkit-mask-size:320px 200px;mask-size:320px 200px}
.preview-watermark.is-viewport{position:fixed;z-index:2400}
@media print{.preview-watermark{opacity:.12;print-color-adjust:exact;-webkit-print-color-adjust:exact}}
</style>
