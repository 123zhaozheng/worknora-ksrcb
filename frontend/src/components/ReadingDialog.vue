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
function onBackdropClick(event:MouseEvent) {
  if (backdropPress.value && event.target===dialog.value) emit('close')
  backdropPress.value=false
}
</script>

<template>
  <Teleport to="body">
    <dialog ref="dialog" :id="id" class="reading-dialog" :class="{ 'reading-dialog--restricted': printRestricted }" :aria-labelledby="titleId"
      @cancel.prevent="emit('close')" @keydown="dialog && trapDialogTab($event,dialog,dismiss)" @pointerdown="backdropPress=$event.target===dialog" @click="onBackdropClick">
      <div class="reading-window">
        <header class="reading-titlebar">
          <slot name="icon"><KxzIcon name="file" size="20px" /></slot>
          <h2 :id="titleId" :title="title">{{ title }}</h2>
          <button ref="dismiss" type="button" class="reading-control" :title="closeLabel" :aria-label="closeLabel" @click="emit('close')">
            <KxzIcon name="close" size="20px" />
          </button>
        </header>
        <div v-if="$slots.tools" class="reading-toolbar"><slot name="tools" /></div>
        <div class="reading-stage"><slot /></div>
      </div>
    </dialog>
  </Teleport>
</template>

<style>
/* The dialog is a top-layer element, not a drawer inside the scrolling workspace. */
.reading-dialog {
  --reader-desk:var(--app-sidebar);
  --reader-surface:var(--td-bg-color-container);
  --reader-line:var(--app-line);
  box-sizing:border-box; padding:0; width:calc(100% - 96px); max-width:1720px;
  height:calc(100% - 48px); max-height:1100px; margin:auto; overflow:hidden;
  color:var(--td-text-color-primary); background:var(--reader-surface);
  border:1px solid var(--reader-line); border-radius:var(--app-radius-xl); box-shadow:var(--app-shadow-pop);
}
:root.reader-dialog-open {overflow:hidden}
.reading-mode-label {color:var(--td-text-color-secondary);padding-inline:4px}
.reading-dialog::backdrop {background:#1C1B1A47}
.reading-window {height:100%; display:flex; flex-direction:column; min-width:0}
.reading-titlebar,.reading-toolbar {display:flex; align-items:center; gap:12px; padding:0 20px; box-sizing:border-box; border-bottom:1px solid var(--reader-line); flex:none}
.reading-titlebar {min-height:52px; padding-block:8px}
.reading-titlebar h2 {flex:1; margin:0; min-width:0; overflow:hidden; text-overflow:ellipsis; overflow-wrap:anywhere; font:600 var(--app-text-lg)/1.4 var(--app-font-family)}
.reading-titlebar > .t-icon {color:var(--td-text-color-secondary)}
.reading-toolbar {min-height:46px; flex-wrap:wrap; gap:4px 12px; padding-top:3px; padding-bottom:3px}
.reading-controls {display:inline-flex; align-items:center; gap:2px; flex-wrap:wrap}
.reading-tools-end {margin-inline-start:auto}
.reading-control {display:inline-flex; align-items:center; justify-content:center; min-width:32px; min-height:32px; padding:0 6px; font:inherit; font-size:var(--app-text-md); font-variant-numeric:tabular-nums; color:inherit; cursor:pointer; border:none; border-radius:var(--app-radius-md); background:transparent}
.reading-control:hover:not(:disabled),.reading-control[aria-pressed=true] {background:var(--app-hover)}
.reading-control:disabled {opacity:.35; cursor:default}
.reading-control:focus-visible,.reading-scroll:focus-visible {outline:2px solid var(--td-brand-color); outline-offset:-2px}
.reading-stage {position:relative; flex:1; min-height:0; min-width:0; overflow:hidden; background:var(--reader-desk)}
.reading-scroll {height:100%; overflow:auto; overscroll-behavior:contain; box-sizing:border-box; padding:clamp(12px,1.75vw,24px);scroll-padding-block-start:16px}
.reading-paper {
  box-sizing: border-box;
  width: min(100%, 760px);
  min-height: min(100%, 420px);
  margin: 0 auto;
  padding: clamp(20px, 3vw, 48px);
  border: 1px solid var(--reader-line);
  border-radius: var(--app-radius-lg);
  background: var(--reader-surface);
  overflow-wrap: anywhere;
  font-size: var(--app-text-label, 15px);
  line-height: 1.75;
}
.reading-paper > h3 {margin:0 0 16px;font:600 var(--app-text-4xl)/1.4 var(--app-font-family)}
/* In parsed reading, descendants use the scaled Markdown root instead of the fixed drawer typography. */
.reading-dialog .reading-paper .md-content,
.reading-stage .markdown-body {font-size:var(--app-text-label, 15px);line-height:1.75;color:var(--app-ink)}
.reading-dialog .reading-paper .md-content :is(p,li,ul,ol,dl,dt,dd,blockquote,table,th,td,summary,pre) {
  font-size: inherit;
  line-height: 1.75;
}
.reading-dialog .reading-paper .md-content :is(h1,h2,h3,h4,h5,h6) {transition:none}
.reading-dialog .reading-paper .md-content :is(h1,h2,h3,h4),
.reading-stage .markdown-body :is(h1,h2,h3,h4) {font-weight:600;line-height:1.45;letter-spacing:normal}
.reading-dialog .reading-paper .md-content h1 {font-size:1.6em}
.reading-dialog .reading-paper .md-content h2 {font-size:1.333333em}
.reading-dialog .reading-paper .md-content h3 {font-size:1.133333em}
.reading-dialog .reading-paper .md-content h4 {font-size:1em}
.reading-dialog .reading-paper .md-content :is(h5,h6) {font-size:.933333em}
.reading-stage .markdown-body h1 {font-size:var(--app-text-4xl)}
.reading-stage .markdown-body h2 {font-size:var(--app-page-title, var(--app-text-3xl))}
.reading-stage .markdown-body h3 {font-size:calc(var(--app-text-lg) + 1px)}
.reading-stage .markdown-body h4 {font-size:var(--app-text-label, 15px)}
.reading-paper .md-content blockquote,.reading-stage .markdown-body blockquote {
  border-inline-start: 2px solid var(--app-line-strong);
  padding-inline-start: 12px;
  color: var(--app-ink-2);
}
.reading-paper pre {margin:0; font:inherit; line-height:1.75; white-space:pre-wrap}
.reading-status {margin:auto; padding:48px 20px; line-height:1.6; text-align:center}
@media(max-width:900px){.reading-dialog{width:calc(100% - 32px);height:calc(100% - 32px)}}
@media(max-width:600px){.reading-dialog{width:calc(100% - 12px);height:calc(100% - 16px);border-radius:var(--app-radius-xl)}.reading-titlebar,.reading-toolbar{padding-inline:12px}.reading-scroll{padding:8px}.reading-control{min-height:40px;min-width:38px}.reading-paper{padding:24px 18px}.reading-toolbar{gap:2px 4px}}

/* Give text formats a real page without constraining spreadsheets, video or slides. */
.reading-stage .document-preview:not(.is-fullscreen) .preview-markdown,
.reading-stage .document-preview:not(.is-fullscreen) .preview-text {border:0;border-radius:0;background:var(--reader-desk);padding:clamp(10px,2vw,28px);box-sizing:border-box}
.reading-stage .document-preview:not(.is-fullscreen) .preview-markdown .markdown-body,
.reading-stage .document-preview:not(.is-fullscreen) .preview-text .code-preview {
  flex:none;box-sizing:border-box;width:min(100%, 760px);min-height:100%;margin:0 auto;
  padding:clamp(24px,3vw,48px);border:1px solid var(--reader-line);border-radius:var(--app-radius-lg);background:var(--reader-surface);color:inherit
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
