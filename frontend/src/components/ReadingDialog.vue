<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { restoreDialogFocus, trapDialogTab } from '@/composables/useCompactViewport'

defineProps<{title:string; closeLabel:string; id?:string; printRestricted?:boolean}>()
const emit=defineEmits<{close:[]}>()
const titleId=useId(), dialog=ref<HTMLDialogElement|null>(null)
const dismiss=ref<HTMLButtonElement|null>(null)
const origin=document.activeElement instanceof HTMLElement ? document.activeElement : null
const backdropPress = ref(false)
onMounted(() => {
  dialog.value!.showModal()
  document.documentElement.classList.add('reader-dialog-open')
  dismiss.value?.focus({preventScroll:true})
})
onBeforeUnmount(() => {
  // close() exits the browser top layer before returning focus to the list.
  dialog.value?.close()
  if (!document.querySelector('.reading-dialog[open]')) {
    document.documentElement.classList.remove('reader-dialog-open')
  }
  restoreDialogFocus(origin)
})
defineExpose({focusClose:() => dismiss.value?.focus({preventScroll:true})})
// Only user dismissal animates. Permission/navigation changes still tear down instantly.
let leaving = false
function dismissReader() {
  if (leaving) return
  const el = dialog.value
  if (!el || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return emit('close')
  leaving = true
  const exit = el.animate([{ opacity: 1 }, { opacity: 0, transform: 'translateY(8px) scale(.99)' }], {
    duration: 120, easing: 'cubic-bezier(.2,.75,.2,1)', fill: 'forwards',
  })
  exit.onfinish = () => { if (el.open) emit('close') }
}
function onBackdropClick(event:MouseEvent) {
  if (backdropPress.value && event.target===dialog.value) dismissReader()
  backdropPress.value=false
}
</script>

<template>
  <Teleport to="body">
    <dialog ref="dialog" :id="id" class="reading-dialog" :class="{ 'reading-dialog--restricted': printRestricted }" :aria-labelledby="titleId"
      @cancel.prevent="dismissReader" @keydown="dialog && trapDialogTab($event,dialog,dismiss)" @pointerdown="backdropPress=$event.target===dialog" @click="onBackdropClick">
      <div class="reading-window">
        <header class="reading-titlebar">
          <slot name="icon"><KxzIcon name="file" size="20px" /></slot>
          <h2 :id="titleId" :title="title">{{ title }}</h2>
          <div v-if="$slots.tools" class="reading-toolbar"><slot name="tools" /></div>
          <button ref="dismiss" type="button" class="reading-control" :title="closeLabel" :aria-label="closeLabel" @click="dismissReader">
            <KxzIcon name="close" size="20px" />
          </button>
        </header>
        <div class="reading-stage"><slot /></div>
      </div>
    </dialog>
  </Teleport>
</template>

<style>
/* The dialog is a top-layer element, not a drawer inside the scrolling workspace. */
.reading-dialog {
  --reader-desk: var(--kx-side);
  --reader-surface: var(--kx-paper);
  --reader-line: var(--kx-line);
  --reader-padding: 40px 48px;
  --reader-gutter: 24px;
  box-sizing: border-box;
  padding: 0;
  width: min(1720px, calc(100vw - 96px));
  height: min(1100px, calc(100vh - 48px));
  max-width: 100vw;
  max-height: 100vh;
  margin: auto;
  overflow: hidden;
  color: var(--kx-ink);
  background: var(--reader-surface);
  border: 1px solid var(--reader-line);
  border-radius: var(--app-radius-overlay);
  box-shadow: 0 14px 48px #171c191f;
}
:root.reader-dialog-open { overflow: hidden; }
.reading-dialog[open] { animation: reader-in var(--app-motion-slow) var(--kx-ease); }
@keyframes reader-in { from { opacity: 0; transform: translateY(8px) scale(.99); } }
.reading-dialog::backdrop { background: #151a1657; }
[theme-mode="dark"] .reading-dialog { box-shadow: 0 14px 48px #0006; }
[theme-mode="dark"] .reading-dialog::backdrop { background: #080a098c; }
.reading-window { height: 100%; display: flex; flex-direction: column; min-width: 0; }
.reading-titlebar, .reading-toolbar, .reading-controls { display: flex; align-items: center; gap: 12px; }
.reading-titlebar {
  padding: 0 20px;
  min-height: 60px;
  border-bottom: 1px solid var(--reader-line);
  box-sizing: border-box;
  flex: none;
}
.reading-dialog .reading-titlebar > :first-child {
  width: 20px;
  height: 20px;
  flex: none;
  color: var(--kx-sub);
}
.reading-titlebar > :is(.document-source-icon,.artifact-file-icon) > svg { width: 20px; height: 20px; }
.reading-titlebar .document-source-icon__badge { display: none; }
.reading-titlebar h2 {
  flex: 1;
  margin: 0;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font: 600 var(--app-text-lg)/24px var(--kx-font);
}
.reading-toolbar { flex-wrap: wrap; min-width: 0; max-width: 78%; }
.reading-controls { gap: 2px; flex-wrap: wrap; font: var(--app-text-base)/22px var(--kx-font); }
.reading-controls:empty { display: none; }
.reading-controls > span { min-width: 44px; text-align: center; font-variant-numeric: tabular-nums; }
.reading-mode-label { color: var(--kx-sub); font: var(--app-text-sm)/20px var(--kx-font); margin-right: 14px; }
.reading-tools-end { margin-inline-start: auto; }
.reading-control {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 36px;
  min-height: 36px;
  padding: 0 6px;
  font: var(--app-text-base)/22px var(--kx-font);
  color: inherit;
  cursor: pointer;
  border: none;
  border-radius: var(--app-radius-lg);
  background: transparent;
  transition: background-color var(--app-motion-instant) var(--kx-ease);
}
.reading-control:hover:not(:disabled), .reading-control[aria-pressed=true] { background: var(--kx-hover); }
.reading-control:disabled { opacity: .5; cursor: default; }
.reading-control:focus-visible { outline: 2px solid var(--kx-key); outline-offset: 2px; }
.reading-scroll:focus-visible { outline: 2px solid var(--kx-key); outline-offset: -2px; }
.reading-stage {position:relative; flex:1; min-height:0; min-width:0; overflow:hidden; background:var(--reader-desk)}
.reading-scroll {height:100%; overflow:auto; overscroll-behavior:contain; box-sizing:border-box; padding:var(--reader-gutter);scroll-padding-block-start:20px}
.reading-paper {
  box-sizing: border-box;
  width: min(100%, 760px);
  min-height: min(100%, 420px);
  margin: 0 auto;
  padding: var(--reader-padding);
  border: 1px solid var(--reader-line);
  border-radius: var(--app-radius-xs);
  background: var(--reader-surface);
  overflow-wrap: anywhere;
  font: var(--app-text-lg)/1.875 var(--kx-font);
}
.reading-paper > h3 { margin: 0 0 16px; font: 600 var(--app-text-4xl)/32px var(--kx-font); }
/* Keep reader zoom relative to the Markdown root, not drawer typography. */
.reading-dialog .reading-paper .md-content, .reading-stage .markdown-body { font: var(--app-text-lg)/1.875 var(--kx-font); color: var(--kx-ink); }
.reading-dialog :is(.reading-paper .md-content, .markdown-body) :is(p,li,ul,ol,dl,dt,dd,blockquote,table,th,td,summary,pre) {
  font-size: inherit;
  line-height: 1.875;
}
.reading-dialog :is(.reading-paper .md-content, .markdown-body) p { margin: 0 0 16px; }
.reading-dialog :is(.reading-paper .md-content, .markdown-body) :is(h1,h2,h3,h4,h5,h6) {
  margin: 24px 0 8px;
  font-weight: 600;
  font-size: 1.125em;
  line-height: 1.555556;
  letter-spacing: normal;
  transition: none;
}
.reading-dialog :is(.reading-paper .md-content, .markdown-body) h1 { font-size: 1.5em; line-height: 1.333333; }
.reading-paper .md-content blockquote,.reading-stage .markdown-body blockquote {
  border-inline-start: 2px solid var(--app-line-strong);
  padding-inline-start: 12px;
  color: var(--app-ink-2);
}
.reading-paper pre {margin:0; font:inherit; line-height:1.75; white-space:pre-wrap}
.reading-status {margin:auto; padding:48px 20px; line-height:1.6; text-align:center}
@media (max-width:1180px) { .reading-dialog { --reader-padding: 28px 32px; } }
@media (max-width:860px) {
  .reading-titlebar { flex-wrap: wrap; gap: 4px 12px; padding: 8px 16px; }
  .reading-toolbar { order: 1; flex-basis: 100%; max-width: none; gap: 4px; }
}
@media (max-width:720px) {
  .reading-dialog { width: calc(100vw - 16px); height: calc(100vh - 16px); --reader-padding: 20px 16px; --reader-gutter: 8px; }
}
@media (pointer:coarse) {
  .reading-control { min-width: 44px; min-height: 44px; }
}

/* Give text formats a real page without constraining spreadsheets, video or slides. */
.reading-stage .document-preview:not(.is-fullscreen) .preview-markdown,
.reading-stage .document-preview:not(.is-fullscreen) .preview-text {border:0;border-radius:0;background:var(--reader-desk);padding:var(--reader-gutter);box-sizing:border-box}
.reading-stage .document-preview:not(.is-fullscreen) .preview-markdown .markdown-body,
.reading-stage .document-preview:not(.is-fullscreen) .preview-text .code-preview {
  flex:none;box-sizing:border-box;width:min(100%, 760px);min-height:100%;margin:0 auto;
  padding:var(--reader-padding);border:1px solid var(--reader-line);border-radius:var(--app-radius-xs);background:var(--reader-surface);color:inherit
}
.reading-stage .document-preview:not(.is-fullscreen) .preview-text {overflow:auto}
.reading-stage .document-preview:not(.is-fullscreen) .preview-text .code-preview {overflow:visible;height:auto;white-space:pre-wrap;word-break:break-word}
.reading-stage .preview-text .code-preview > code.hljs {white-space:pre-wrap;overflow-wrap:anywhere;word-break:break-word}
.reading-stage .document-preview:not(.is-fullscreen) .preview-pdf {border:0;border-radius:0}
.reading-stage .document-preview:not(.is-fullscreen) .pdf-source-viewer__scroller {overscroll-behavior:contain}
.reading-paper audio {max-width:100%}
@media print {
  /* Preserve the original output restriction with an explicit dialog state class. */
  :root.reader-dialog-open body > :not(.reading-dialog[open]) { display:none !important }
  .reading-dialog[open] { width:100%; height:100%; border:none; box-shadow:none }
  .reading-dialog .reading-toolbar,.reading-dialog .reading-titlebar button,.reading-dialog nav { display:none }
  .reading-dialog.reading-dialog--restricted { display:none !important }
}
</style>
