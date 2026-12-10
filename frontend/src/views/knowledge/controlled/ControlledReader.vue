<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch, useId } from 'vue'
import { controlledHttpStatus, getControlledSources, getControlledText, searchControlledSources,
  type ControlledText, type ControlledWorkspace, type ControlledIdentity, type SourcePin } from '@/api/bankControlled'
import ReadingDialog from '@/components/ReadingDialog.vue'
import { restoreDialogFocus } from '@/composables/useCompactViewport'
import { useControlledLabels } from './labels'

const props=defineProps<{
  kbId:string
  verifyReadScope?:(signal:AbortSignal)=>Promise<{workspace:ControlledWorkspace; identity:ControlledIdentity; revision:number}>
}>()
const emit=defineEmits<{invalidateScope:[]; confirmScope:[workspace:ControlledWorkspace,identity:ControlledIdentity]}>()
const labels=useControlledLabels()
const rows=shallowRef<SourcePin[]>([])
const selected=shallowRef<SourcePin|null>(null)
const text=shallowRef<ControlledText|null>(null)
const listBusy=ref(false), textBusy=ref(false), listError=ref(false)
const textError=ref<'oldSource'|'unavailable'|''>('')
const scopeUnverified=ref(false)
const term=ref(''), applied=ref(''), zoom=ref(100)
const form=ref<HTMLFormElement|null>(null)
const results=ref<HTMLElement|null>(null), rowList=ref<HTMLElement|null>(null)
const reader=ref<InstanceType<typeof ReadingDialog>|null>(null)
const readerScroll=ref<HTMLElement|null>(null)
const resetZoom=ref<HTMLButtonElement|null>(null)
const panelId=useId(), resultsTitle=useId()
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
  listBusy.value=true; listError.value=false; rows.value=[]; applied.value=query
  closePanel(false)
  try {
    // Recovery is a new authorization and list/search, never a retry of
    // the rejected document pin. Concurrent policy changes fail closed.
    if (scopeUnverified.value && !props.verifyReadScope) throw Error('A new grant is required')
    const receipt=scopeUnverified.value ? await props.verifyReadScope!(call.signal) : null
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
      listError.value=true
      const status=controlledHttpStatus(error)
      if (status===403||status===404||status===409) invalidateScope()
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
  if (text.value) reader.value?.focusClose()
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
      textError.value=status===409 ? 'oldSource' : 'unavailable'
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
  <div class="controlled-reader-shell">
    <section ref="results" tabindex="-1" class="controlled-results" :aria-labelledby="resultsTitle"
      :aria-busy="listBusy">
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
        <p>{{ listError ? labels.unavailable : labels.refreshScope }}</p>
        <t-button v-if="!panelOpen" variant="outline" type="button" @click="refreshList">{{ labels.retry }}</t-button>
      </div>
      <p v-else-if="!rows.length" role="status">{{ applied ? labels.noMatch : labels.none }}</p>
      <ul ref="rowList" v-else>
        <li v-for="item in rows" :key="key(item)">
          <button class="controlled-source" type="button" aria-haspopup="dialog" :aria-controls="selected ? panelId : undefined"
            :aria-expanded="selected ? key(selected)===key(item) : false" @click="open(item,$event)">
            <strong>{{ item.title }}</strong>
            <span v-if="item.excerpt">{{ item.excerpt }}</span>
            <small>{{ labels.publicVersion }} {{ item.publication_version }}</small>
          </button>
        </li>
      </ul>
    </section>
    <ReadingDialog v-if="panelOpen" ref="reader" :id="panelId" :title="text?.title||selected?.title||labels.source"
      :close-label="labels.close" @close="closePanel()">
      <template #tools>
        <template v-if="text&&selected">
          <div v-if="!selected.chunk_id" class="reading-controls">
            <button class="reading-control" type="button" :aria-label="labels.previous" :title="labels.previous"
              :disabled="text.page<=1" @click="showPage(text.page-1)"><t-icon name="chevron-left" /></button>
            <span aria-live="polite">{{ labels.section }} {{ text.page }}</span>
            <button class="reading-control" type="button" :aria-label="labels.next" :title="labels.next"
              :disabled="!text.has_next" @click="showPage(text.page+1)"><t-icon name="chevron-right" /></button>
          </div>
          <div class="reading-controls">
            <button class="reading-control" type="button" :aria-label="labels.sizeOut" :title="labels.sizeOut"
              :disabled="zoom===80" @click="scale(-20,$event)"><t-icon name="remove" /></button>
            <button ref="resetZoom" class="reading-control" type="button" :aria-label="labels.sizeReset" :title="labels.sizeReset" @click="zoom=100">{{ zoom }}%</button>
            <button class="reading-control" type="button" :aria-label="labels.sizeIn" :title="labels.sizeIn"
              :disabled="zoom===180" @click="scale(20,$event)"><t-icon name="add" /></button>
          </div>
        </template>
        <small class="reading-tools-end" :title="labels.noOriginal">{{ labels.derived }}</small>
      </template>
      <p v-if="textBusy" class="reading-status" role="status">{{ labels.loading }}</p>
      <div v-else-if="textError" class="reading-status" role="alert">
        <p>{{ labels[textError] }}</p><t-button variant="outline" type="button" @click="refreshList">{{ labels.refresh }}</t-button>
      </div>
      <div v-else-if="text&&selected" ref="readerScroll" class="reading-scroll" tabindex="0" :aria-label="labels.derived">
        <article class="reading-paper"><h3>{{ text.title }}</h3><pre :style="{fontSize:zoom+'%'}">{{ text.text }}</pre>
          <p v-if="text.truncated">{{ labels.truncated }}</p>
          <footer>{{ labels.publicVersion }} {{ text.publication_version }} · {{ labels.policyVersion }} {{ text.policy_version }}</footer>
        </article>
      </div>
    </ReadingDialog>
  </div>
</template>

<style scoped>
.controlled-reader-shell { display:grid; grid-template-columns:minmax(0,1fr); min-height:0; min-width:0; gap:var(--app-space-3); flex:1; }
.controlled-results { min-height:0; min-width:0; display:flex; flex-direction:column; gap:var(--app-space-2); }
.controlled-results h2 { margin:0; font-size:var(--app-text-xl); }
.controlled-search { display:flex; flex-wrap:wrap; align-items:center; gap:var(--app-space-2); }
.controlled-search :deep(.t-input__wrap) { flex:1 1 12rem; min-width:0; }
.controlled-results ul { overflow:auto; min-height:0; padding:var(--app-space-1); margin:0; display:grid; align-content:start; gap:var(--app-space-2); list-style:none; }
.controlled-source { min-height:44px; background:var(--td-bg-color-container); color:var(--td-text-color-primary);
  border:1px solid var(--td-component-stroke); border-radius:var(--app-radius-sm); cursor:pointer; }
.controlled-source { display:grid; gap:var(--app-space-1); width:100%; padding:var(--app-space-2) var(--app-space-3); text-align:start; overflow-wrap:anywhere;
  font:inherit; line-height:1.5; }
.controlled-source:hover,.controlled-source[aria-expanded=true] { background:var(--td-bg-color-container-hover); border-color:var(--td-brand-color); }
.controlled-source span,small { color:var(--td-text-color-secondary); }
.reading-paper footer {margin-top:var(--app-space-8); font-size:var(--app-text-sm); color:var(--td-text-color-secondary)}
.controlled-source:focus-visible {outline:2px solid var(--td-brand-color);outline-offset:2px}
</style>
