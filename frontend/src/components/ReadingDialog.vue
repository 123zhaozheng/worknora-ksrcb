<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { restoreDialogFocus, trapDialogTab } from '@/composables/useCompactViewport'

defineProps<{title:string; closeLabel:string; id?:string}>()
const emit=defineEmits<{close:[]}>()
const titleId=useId(), dialog=ref<HTMLDialogElement|null>(null)
const dismiss=ref<HTMLButtonElement|null>(null)
const origin=document.activeElement instanceof HTMLElement ? document.activeElement : null
const backdropPress = ref(false)
onMounted(() => {
  dialog.value!.showModal()
  dismiss.value?.focus({preventScroll:true})
})
onBeforeUnmount(() => {
  // close() exits the browser top layer before returning focus to the list.
  dialog.value?.close()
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
    <dialog ref="dialog" :id="id" class="reading-dialog" :aria-labelledby="titleId"
      @cancel.prevent="emit('close')" @keydown="dialog && trapDialogTab($event,dialog,dismiss)" @pointerdown="backdropPress=$event.target===dialog" @click="onBackdropClick">
      <div class="reading-window">
        <header class="reading-titlebar">
          <slot name="icon"><t-icon name="file" size="20px" /></slot>
          <h2 :id="titleId" :title="title">{{ title }}</h2>
          <button ref="dismiss" type="button" class="reading-control" :title="closeLabel" :aria-label="closeLabel" @click="emit('close')">
            <t-icon name="close" size="20px" />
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
  --reader-desk:var(--app-bg);
  --reader-surface:var(--td-bg-color-container);
  --reader-line:var(--app-line);
  box-sizing:border-box; padding:0; width:calc(100% - 96px); max-width:1720px;
  height:calc(100% - 48px); max-height:1100px; margin:auto; overflow:hidden;
  color:var(--td-text-color-primary); background:var(--reader-surface);
  border:1px solid var(--reader-line); border-radius:var(--app-radius-xl); box-shadow:var(--app-shadow-pop);
}
:root:has(.reading-dialog[open]) {overflow:hidden}
.reading-mode-label {color:var(--td-text-color-secondary);padding-inline:4px}
.reading-dialog::backdrop {background:color-mix(in srgb,var(--app-ink) 28%,transparent)}
.reading-window {height:100%; display:flex; flex-direction:column; min-width:0}
.reading-titlebar,.reading-toolbar {display:flex; align-items:center; gap:10px; padding:0 20px; box-sizing:border-box; border-bottom:1px solid var(--reader-line); flex:none}
.reading-titlebar {min-height:52px}
.reading-titlebar h2 {flex:1; margin:0; min-width:0; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-size:var(--app-text-lg); line-height:1.45; font-weight:600}
.reading-titlebar > .t-icon {color:var(--td-text-color-secondary)}
.reading-toolbar {min-height:46px; flex-wrap:wrap; gap:4px 12px; padding-top:3px; padding-bottom:3px}
.reading-controls {display:inline-flex; align-items:center; gap:2px; flex-wrap:wrap}
.reading-tools-end {margin-inline-start:auto}
.reading-control {display:inline-flex; align-items:center; justify-content:center; min-width:34px; min-height:34px; padding:0 6px; font:inherit; font-size:var(--app-text-md); font-variant-numeric:tabular-nums; color:inherit; cursor:pointer; border:none; border-radius:var(--app-radius-sm); background:transparent}
.reading-control:hover:not(:disabled),.reading-control[aria-pressed=true] {background:var(--app-hover)}
.reading-control:disabled {opacity:.35; cursor:default}
.reading-control:focus-visible,.reading-scroll:focus-visible {outline:2px solid var(--td-brand-color); outline-offset:-2px}
.reading-stage {position:relative; flex:1; min-height:0; min-width:0; overflow:hidden; background:var(--reader-desk)}
.reading-scroll {height:100%; overflow:auto; overscroll-behavior:contain; box-sizing:border-box; padding:clamp(14px,2.4vw,32px)}
.reading-paper {box-sizing:border-box; width:min(100%,calc(var(--app-reading-max) + 128px)); min-height:100%; margin:0 auto; padding:clamp(26px,5vw,76px); background:var(--reader-surface); border:1px solid var(--reader-line); box-shadow:0 1px 3px rgb(0 0 0 / 5%); overflow-wrap:anywhere}
.reading-paper h3 {margin:0 0 1em; line-height:1.4; font-size:clamp(20px,2vw,26px); font-weight:600}
.reading-paper .md-content,.reading-stage .markdown-body {font-size:var(--app-text-lg); line-height:1.75; color:var(--app-ink)}
.reading-paper pre {margin:0; font:inherit; line-height:1.85; white-space:pre-wrap}
.reading-status {margin:auto; padding:48px 20px; line-height:1.6; text-align:center}
@media(max-width:900px){.reading-dialog{width:calc(100% - 32px);height:calc(100% - 32px)}}
@media(max-width:600px){.reading-dialog{width:calc(100% - 12px);height:calc(100% - 16px);border-radius:9px}.reading-titlebar,.reading-toolbar{padding-inline:10px}.reading-scroll{padding:8px}.reading-control{min-height:40px;min-width:38px}.reading-paper{padding:24px 18px}.reading-toolbar{gap:2px 4px}}

/* Give text formats a real page without constraining spreadsheets, video or slides. */
.reading-stage .document-preview:not(.is-fullscreen) .preview-markdown,
.reading-stage .document-preview:not(.is-fullscreen) .preview-text {border:0;border-radius:0;background:var(--reader-desk);padding:clamp(10px,2vw,28px);box-sizing:border-box}
.reading-stage .document-preview:not(.is-fullscreen) .preview-markdown .markdown-body,
.reading-stage .document-preview:not(.is-fullscreen) .preview-text .code-preview {
  flex:none;box-sizing:border-box;width:min(100%,calc(var(--app-reading-max) + 128px));min-height:100%;margin:0 auto;
  padding:clamp(24px,4vw,64px);border:1px solid var(--reader-line);border-radius:0;background:var(--reader-surface);color:inherit
}
.reading-stage .document-preview:not(.is-fullscreen) .preview-text {overflow:auto}
.reading-stage .document-preview:not(.is-fullscreen) .preview-text .code-preview {overflow:visible;height:auto;white-space:pre-wrap;word-break:break-word}
.reading-stage .document-preview:not(.is-fullscreen) .preview-pdf {border:0;border-radius:0}
.reading-stage .document-preview:not(.is-fullscreen) .pdf-source-viewer__scroller {overscroll-behavior:contain}
.reading-paper audio {max-width:100%}
</style>
