<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch, useId } from 'vue'
import { controlledHttpStatus, getControlledSources, getControlledText, searchControlledSources,
  type ControlledText, type ControlledWorkspace, type ControlledIdentity, type SourcePin } from '@/api/bankControlled'
import { restoreDialogFocus, trapDialogTab, useCompactViewport } from '@/composables/useCompactViewport'
import { controlledReadError,isVisibilityRefusal } from './readOutcome'
import { useControlledLabels } from './labels'

const props=defineProps<{
  kbId:string
  verifyReadScope:(signal:AbortSignal)=>Promise<{workspace:ControlledWorkspace; identity:ControlledIdentity; revision:number}>
}>()
const emit=defineEmits<{invalidateScope:[]; confirmScope:[workspace:ControlledWorkspace,identity:ControlledIdentity]}>()
const labels=useControlledLabels()
const compact=useCompactViewport()
const rows=shallowRef<SourcePin[]>([])
const selected=shallowRef<SourcePin|null>(null)
const text=shallowRef<ControlledText|null>(null)
const listBusy=ref(false), textBusy=ref(false), listError=ref<'readDenied'|'unavailable'|''>('')
const textError=ref<ReturnType<typeof controlledReadError>|''>('')
const scopeUnverified=ref(false)
const term=ref(''), applied=ref(''), zoom=ref(100)
const form=ref<HTMLFormElement|null>(null)
const results=ref<HTMLElement|null>(null), rowList=ref<HTMLElement|null>(null), panel=ref<HTMLElement|null>(null)
const readerScroll=ref<HTMLElement|null>(null)
const close=ref<HTMLButtonElement|null>(null), resetZoom=ref<HTMLButtonElement|null>(null)
const panelId=useId(), readerTitle=useId(), resultsTitle=useId()
const queryTooLong=computed(() => Array.from(term.value.trim()).length>200)
const panelOpen=computed(() => Boolean(selected.value||textError.value))
let listCall:AbortController|undefined, textCall:AbortController|undefined
let opener:HTMLElement|null=null
let invalidatedOffset=0

const key=(s:SourcePin)=>[s.document_id,s.publication_version,s.policy_version,s.chunk_id??'',s.chunk_version??''].join('/')
function closePanel(focus=true) {
  const origin=opener
  opener=null
  textCall?.abort()
  selected.value=null; text.value=null; textBusy.value=false; textError.value=''
  if (focus) void nextTick(() => {
    if (!panelOpen.value) restoreDialogFocus(origin,form.value?.querySelector('input')??results.value)
  })
}
function invalidateScope() {
  if (!scopeUnverified.value) invalidatedOffset=rowList.value?.scrollTop??0
  scopeUnverified.value=true
  // Every cached result can carry the superseded policy revision.
  rows.value=[]; selected.value=null; text.value=null; opener=null
  emit('invalidateScope')
}
async function loadList(query:string,preserve=false) {
  const offset=preserve ? scopeUnverified.value ? invalidatedOffset : rowList.value?.scrollTop??0 : 0
  listCall?.abort()
  const call=listCall=new AbortController()
  listBusy.value=true; listError.value=''; rows.value=[]; applied.value=query
  closePanel(false)
  try {
    // Recovery is a new authorization and list/search, never a retry of
    // the rejected document pin. Concurrent policy changes fail closed.
    const receipt=scopeUnverified.value ? await props.verifyReadScope(call.signal) : null
    if (call.signal.aborted) return
    const response=query ? await searchControlledSources(props.kbId,query,call.signal)
      : await getControlledSources(props.kbId,call.signal)
    if (call.signal.aborted) return
    if (receipt && response.some(row => row.policy_version!==receipt.revision)) {
      throw new Error('Controlled sources did not match the current policy receipt')
    }
    rows.value=response
    if (receipt) {
      scopeUnverified.value=false; invalidatedOffset=0
      emit('confirmScope',receipt.workspace,receipt.identity)
    }
  } catch (error) {
    if (!call.signal.aborted) {
      const status=controlledHttpStatus(error)
      listError.value=isVisibilityRefusal(status)?'readDenied':'unavailable'
      if (listError.value==='readDenied'||status===409) invalidateScope()
    }
  } finally {
    if (!call.signal.aborted) {
      listBusy.value=false
      void nextTick(() => { if (!call.signal.aborted && rowList.value) rowList.value.scrollTop=offset })
    }
  }
}
function focusSearch() { void nextTick(() => form.value?.querySelector('input')?.focus({preventScroll:true})) }
function search() {
  if (!listBusy.value && !queryTooLong.value) void loadList(term.value.trim())
}
function refreshList() {
  if (listBusy.value) return
  focusSearch()
  void loadList(applied.value,true)
}
function clearFilter() {
  if (listBusy.value) return
  term.value=''
  focusSearch()
  void loadList('')
}
async function showPage(page:number) {
  const pin=selected.value
  if (!pin || textBusy.value) return
  if (panel.value?.contains(document.activeElement)) close.value?.focus({preventScroll:true})
  textCall?.abort()
  const call=textCall=new AbortController()
  text.value=null; textBusy.value=true; textError.value=''
  try {
    const reply=await getControlledText(props.kbId,pin,page,call.signal)
    if (!call.signal.aborted) {
      text.value=reply
      void nextTick(() => { if (!call.signal.aborted && readerScroll.value) readerScroll.value.scrollTop=0 })
    }
  } catch (error) {
    if (!call.signal.aborted) {
      const status=controlledHttpStatus(error)
      textError.value=controlledReadError(status)
      if(textError.value==='readDenied')listError.value='readDenied'
      invalidateScope()
    }
  } finally {
    if (!call.signal.aborted) textBusy.value=false
  }
}
function open(item:SourcePin,event:MouseEvent) {
  if (scopeUnverified.value) return
  if (textBusy.value && selected.value && key(selected.value)===key(item)) return
  textCall?.abort()
  textBusy.value=false
  opener=event.currentTarget as HTMLElement
  selected.value=item; zoom.value=100
  void showPage(1)
  void nextTick(() => close.value?.focus({preventScroll:true}))
}
function onPanelKey(event:KeyboardEvent) {
  if (event.defaultPrevented) return
  if (event.key==='Escape') {
    event.stopPropagation();event.preventDefault();closePanel()
  } else if (compact.value && panel.value) trapDialogTab(event,panel.value,close.value)
}
function scale(by:number,event:MouseEvent) {
  const size=Math.max(80,Math.min(180,zoom.value+by))
  if ((size===80||size===180) && event.currentTarget===document.activeElement) {
    resetZoom.value?.focus({preventScroll:true})
  }
  zoom.value=size
}
watch(() => props.kbId,() => {
  term.value='';scopeUnverified.value=false;invalidatedOffset=0
  void loadList('')
},{immediate:true,flush:'sync'})
onBeforeUnmount(() => { listCall?.abort();textCall?.abort() })
</script>

<template>
  <div class="controlled-reader-shell" :class="{ 'controlled-reader-shell--split': panelOpen&&!compact }">
    <section ref="results" tabindex="-1" class="controlled-results" :aria-labelledby="resultsTitle"
      :aria-busy="listBusy" :inert="compact&&panelOpen">
      <h2 :id="resultsTitle">{{ labels.read }}</h2>
      <form ref="form" class="controlled-search" @submit.prevent="search">
        <t-input v-model="term" :placeholder="labels.search" :aria-label="labels.search" clearable maxlength="400">
          <template #prefix-icon><t-icon name="search" size="16px" /></template>
        </t-input>
        <t-button type="submit" :loading="listBusy" :disabled="listBusy||queryTooLong">{{ labels.searchAction }}</t-button>
        <t-button v-if="applied" variant="outline" type="button" :disabled="listBusy" @click="clearFilter">{{ labels.resetSearch }}</t-button>
        <small v-if="queryTooLong" role="alert">{{ labels.queryLimit }}</small>
      </form>
      <p v-if="listBusy" role="status">{{ labels.loading }}</p>
      <div v-else-if="listError||scopeUnverified" :role="panelOpen?'status':'alert'">
        <p>{{ listError&&!panelOpen ? labels.unavailable : labels.refreshScope }}</p>
        <p v-if="listError==='readDenied'&&!panelOpen">{{ labels.accessContact }}</p>
        <t-button v-if="!panelOpen" variant="outline" type="button" @click="refreshList">{{ labels.retry }}</t-button>
      </div>
      <p v-else-if="!rows.length" role="status">{{ applied ? labels.noMatch : labels.none }}</p>
      <ul ref="rowList" v-else>
        <li v-for="item in rows" :key="key(item)">
          <button class="controlled-source" type="button" :aria-controls="selected ? panelId : undefined"
            :aria-expanded="selected ? key(selected)===key(item) : false" @click="open(item,$event)">
            <strong>{{ item.title }}</strong>
            <span v-if="item.excerpt">{{ item.excerpt }}</span>
            <small>{{ labels.publicVersion }} {{ item.publication_version }}</small>
          </button>
        </li>
      </ul>
    </section>
    <Transition name="controlled-reader">
      <section v-if="panelOpen" ref="panel" :id="panelId" class="controlled-reader"
        :role="compact?'dialog':'region'" :aria-modal="compact?true:undefined" :aria-labelledby="readerTitle"
        :aria-busy="textBusy" @keydown="onPanelKey">
        <header class="controlled-reader__heading">
          <div><small>{{ labels.derived }}</small><h2 :id="readerTitle">{{ text?.title||selected?.title||labels.source }}</h2></div>
          <button ref="close" class="controlled-reader__icon" type="button" :aria-label="labels.close" :title="labels.close"
            @click="closePanel()"><t-icon name="close" size="20px" /></button>
        </header>
        <p v-if="textBusy" role="status">{{ labels.loading }}</p>
        <div v-else-if="textError" role="alert">
          <p>{{ textError==='readDenied'?labels.unavailable:labels[textError] }}</p>
          <p v-if="textError==='readDenied'">{{ labels.accessContact }}</p>
          <t-button variant="outline" type="button" @click="refreshList">{{ labels.refresh }}</t-button>
        </div>
        <template v-else-if="text&&selected">
          <div class="controlled-reader__row">
            <span>{{ labels.publicVersion }} {{ text.publication_version }} · {{ labels.policyVersion }} {{ text.policy_version }}</span>
            <div class="controlled-reader__row">
              <button class="controlled-reader__icon" type="button" :aria-label="labels.sizeOut" :title="labels.sizeOut"
                :disabled="zoom===80" @click="scale(-20,$event)"><t-icon name="remove" size="18px" /></button>
              <button ref="resetZoom" class="controlled-reader__icon" type="button" :aria-label="labels.sizeReset"
                :title="labels.sizeReset" @click="zoom=100">{{ zoom }}%</button>
              <button class="controlled-reader__icon" type="button" :aria-label="labels.sizeIn" :title="labels.sizeIn"
                :disabled="zoom===180" @click="scale(20,$event)"><t-icon name="add" size="18px" /></button>
            </div>
          </div>
          <div ref="readerScroll" class="controlled-reader__text" tabindex="0" :aria-label="labels.derived">
            <pre :style="{fontSize:zoom+'%'}">{{ text.text }}</pre><p v-if="text.truncated">{{ labels.truncated }}</p>
          </div>
          <div v-if="!selected.chunk_id" class="controlled-reader__row">
            <t-button type="button" variant="outline" :disabled="text.page<=1" @click="showPage(text.page-1)">{{ labels.previous }}</t-button>
            <span aria-live="polite">{{ labels.section }} {{ text.page }}</span>
            <t-button type="button" variant="outline" :disabled="!text.has_next" @click="showPage(text.page+1)">{{ labels.next }}</t-button>
          </div>
          <small>{{ labels.noOriginal }}</small>
        </template>
      </section>
    </Transition>
  </div>
</template>

<style scoped>
.controlled-reader-shell { display:grid; grid-template-columns:minmax(0,1fr); min-height:0; min-width:0; gap:var(--app-space-3); flex:1; }
.controlled-reader-shell--split { grid-template-columns:minmax(12rem,.78fr) minmax(0,1.22fr); }
.controlled-results,.controlled-reader { min-height:0; min-width:0; display:flex; flex-direction:column; gap:var(--app-space-2); }
.controlled-results h2,.controlled-reader h2 { margin:0; font-size:var(--app-text-xl); }
.controlled-search,.controlled-reader__row { display:flex; flex-wrap:wrap; align-items:center; gap:var(--app-space-2); }
.controlled-search :deep(.t-input__wrap) { flex:1 1 12rem; min-width:0; }
.controlled-results ul { overflow:auto; min-height:0; padding:var(--app-space-1); margin:0; display:grid; align-content:start; gap:var(--app-space-2); list-style:none; }
.controlled-source,.controlled-reader__icon { min-height:44px; background:var(--td-bg-color-container); color:var(--td-text-color-primary);
  border:1px solid var(--td-component-stroke); border-radius:var(--app-radius-sm); cursor:pointer; }
.controlled-source { display:grid; gap:var(--app-space-1); width:100%; padding:var(--app-space-2) var(--app-space-3); text-align:start; overflow-wrap:anywhere;
  font:inherit; line-height:1.5; }
.controlled-source:hover,.controlled-source[aria-expanded=true] { background:var(--td-bg-color-container-hover); border-color:var(--td-brand-color); }
.controlled-source span,small { color:var(--td-text-color-secondary); }
.controlled-reader { padding:var(--app-space-4); border:1px solid var(--td-component-stroke);
  border-radius:var(--app-radius-md); background:var(--td-bg-color-container); }
.controlled-reader__row,.controlled-reader__heading { justify-content:space-between; }
.controlled-reader__heading { display:flex; gap:var(--app-space-2); overflow-wrap:anywhere; align-items:start; }
.controlled-reader__icon { display:inline-flex; align-items:center; justify-content:center; flex-shrink:0; min-width:44px; }
.controlled-reader__icon:disabled { opacity:.55; cursor:default; }
.controlled-reader__text { overflow:auto; overscroll-behavior:contain; min-width:0; min-height:0; flex:1; padding:var(--app-space-2); }
.controlled-reader__text pre { margin:0; font-family:inherit; line-height:1.6; white-space:pre-wrap; overflow-wrap:anywhere; }
.controlled-source:focus-visible,.controlled-reader__icon:focus-visible,.controlled-reader__text:focus-visible { outline:2px solid var(--td-brand-color); outline-offset:2px; }
.controlled-reader-enter-active,.controlled-reader-leave-active { transition:opacity var(--app-motion-base) ease; }
.controlled-reader-enter-from,.controlled-reader-leave-to { opacity:0; }
@media(max-width:720px) {
  .controlled-reader { position:fixed; inset:0; z-index:2300; overflow:hidden; border-radius:0; padding:var(--app-space-3); }
  .controlled-reader__row :deep(button),.controlled-search :deep(button),.controlled-search :deep(.t-input) { min-height:44px; }
}
@media(prefers-reduced-motion:reduce) { .controlled-reader-enter-active,.controlled-reader-leave-active { transition:none; } }
</style>
