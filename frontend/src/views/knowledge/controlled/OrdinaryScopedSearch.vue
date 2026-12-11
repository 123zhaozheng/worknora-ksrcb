<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, useId, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { controlledHttpStatus, getControlledIdentity } from '@/api/bankControlled'
import { getOrdinaryCandidates, searchOrdinaryLibraries, type OrdinaryLibrary, type OrdinaryHit } from '@/api/bankOrdinary'
import { useControlledLabels } from './labels'

const auth=useAuthStore(), labels=useControlledLabels()
const enabled=ref(false), inventoryFailed=ref(false), open=ref(false), inventoryBusy=ref(false), busy=ref(false)
const candidates=shallowRef<OrdinaryLibrary[]>([]), hits=shallowRef<OrdinaryHit[]|null>(null)
const selected=ref<string[]>([]), query=ref(''), error=ref<'scope'|'unknown'|''>('')
const trigger=ref<HTMLButtonElement|null>(null), heading=ref<HTMLElement|null>(null)
const host=ref<HTMLElement|null>(null), queryField=ref<HTMLInputElement|null>(null)
const panel=useId(), title=useId()
const names=computed(() => new Map(candidates.value.map(x => [x.id,x.name])))
const queryLength=computed(() => Array.from(query.value.trim()).length)
const canSearch=computed(() => enabled.value && open.value && !busy.value && !inventoryBusy.value &&
  selected.value.length>0 && selected.value.length<=2 && selected.value.every(id => names.value.has(id)) &&
  queryLength.value>0 && queryLength.value<=200)
let scopeCall:AbortController|undefined, searchCall:AbortController|undefined

async function loadScope(reset=false) {
  scopeCall?.abort()
  const call=scopeCall=new AbortController()
  candidates.value=[];selected.value=[];inventoryFailed.value=false;inventoryBusy.value=false
  if (reset) {
    searchCall?.abort();enabled.value=false;open.value=false;busy.value=false;hits.value=null;query.value='';error.value=''
  }
  const tenant=auth.effectiveTenantId, user=auth.currentUserId
  if (!tenant||!user) return
  inventoryBusy.value=true
  try {
    const receipt=await getControlledIdentity(call.signal)
    if (call.signal.aborted) return
    if (receipt.tenant_id!==tenant||!receipt.ordinary_scoped_search) {
      enabled.value=false;open.value=false;return
    }
    enabled.value=true
    const eligible=await getOrdinaryCandidates(tenant,call.signal)
    if (!call.signal.aborted) candidates.value=eligible
  } catch {
    if (!call.signal.aborted) inventoryFailed.value=true
  } finally {
    if (!call.signal.aborted) inventoryBusy.value=false
  }
}
function toggle() {
  if (open.value) {
    searchCall?.abort();busy.value=false;hits.value=null;error.value='';open.value=false
    void nextTick(() => trigger.value?.focus({preventScroll:true}))
  } else {
    open.value=true
    void nextTick(() => heading.value?.focus({preventScroll:true}))
  }
}
function closeOnEscape(event:KeyboardEvent) {
  if (!open.value) return
  event.preventDefault();event.stopPropagation();toggle()
}
function mark(id:string,event:Event) {
  if (busy.value||!names.value.has(id)) return
  const checked=(event.target as HTMLInputElement).checked
  selected.value=checked ? [...selected.value,id].slice(0,2) : selected.value.filter(value => value!==id)
  hits.value=null;error.value=''
}
async function search() {
  if (!canSearch.value) return
  searchCall?.abort()
  const call=searchCall=new AbortController()
  const input=query.value.trim(), scope=[...selected.value]
  const returnSearchFocus=host.value?.contains(document.activeElement)
  busy.value=true;hits.value=null;error.value=''
  try {
    const reply=await searchOrdinaryLibraries(scope,input,call.signal)
    if (!call.signal.aborted) hits.value=reply
  } catch (err) {
    if (call.signal.aborted) return
    const status=controlledHttpStatus(err)
    error.value=status===403||status===404 ? 'scope' : 'unknown'
    if (error.value==='scope') await loadScope()
  } finally {
    if (!call.signal.aborted) {
      busy.value=false
      void nextTick(() => {
        if (!call.signal.aborted && returnSearchFocus && open.value && document.activeElement===document.body) {
          (queryField.value??heading.value)?.focus({preventScroll:true})
        }
      })
    }
  }
}
watch([() => auth.currentUserId,() => auth.effectiveTenantId],() => loadScope(true),{immediate:true,flush:'sync'})
onBeforeUnmount(() => { scopeCall?.abort();searchCall?.abort() })
</script>

<template>
  <section v-if="enabled" ref="host" class="ordinary-scope" :aria-labelledby="title" @keydown.esc="closeOnEscape">
    <h2 :id="title">
      <button ref="trigger" class="ordinary-scope__toggle" type="button" :aria-expanded="open" :aria-controls="panel" @click="toggle">
        <t-icon name="search" size="16px" />{{ labels.ordinarySearch }}
        <t-icon :name="open?'chevron-up':'chevron-down'" size="16px" />
      </button>
    </h2>
    <div v-show="open" :id="panel" class="ordinary-scope__panel" :aria-busy="inventoryBusy||busy">
      <p ref="heading" tabindex="-1">{{ labels.ordinaryHint }}</p>
      <p v-if="inventoryBusy" role="status">{{ labels.loading }}</p>
      <div v-else-if="inventoryFailed" role="status">
        <p>{{ labels.unavailable }}</p>
        <t-button type="button" variant="outline" @click="loadScope()">{{ labels.retry }}</t-button>
      </div>
      <p v-else-if="!candidates.length" role="status">{{ labels.none }}</p>
      <form v-else @submit.prevent="search">
        <fieldset>
          <legend>{{ labels.ordinaryChoose }}</legend>
          <div class="ordinary-scope__checks">
            <label v-for="item in candidates" :key="item.id">
              <input type="checkbox" :checked="selected.includes(item.id)"
                :disabled="busy||(!selected.includes(item.id)&&selected.length>=2)" @change="mark(item.id,$event)" />
              {{ item.name }}
            </label>
          </div>
        </fieldset>
        <label class="ordinary-scope__query">
          <span>{{ labels.ordinaryQuery }}</span>
          <input ref="queryField" v-model="query" maxlength="400" :disabled="busy" @input="hits=null;error=''" />
        </label>
        <small v-if="queryLength>200" role="alert">{{ labels.queryLimit }}</small>
        <t-button type="submit" :loading="busy" :disabled="!canSearch">{{ labels.searchAction }}</t-button>
      </form>
      <p v-if="error" role="alert">{{ error==='scope' ? labels.ordinaryUnavailable : labels.failed }}</p>
      <p v-else-if="hits&&!hits.length" role="status">{{ labels.noMatch }}</p>
      <ol v-else-if="hits?.length" class="ordinary-scope__results">
        <li v-for="hit in hits" :key="hit.kb_id+'/'+hit.document_id">
          <router-link :to="{name:'knowledgeBaseDetail',params:{kbId:hit.kb_id},query:{knowledge_id:hit.document_id}}">{{ hit.title }}</router-link>
          <small>{{ names.get(hit.kb_id) }}</small>
          <p>{{ hit.excerpt }}</p>
        </li>
      </ol>
    </div>
  </section>
</template>

<style scoped>
.ordinary-scope { margin-block:var(--app-space-2) var(--app-space-2); min-width:0; overflow-wrap:anywhere; }
.ordinary-scope h2,.ordinary-scope p { margin:0; }
.ordinary-scope__toggle { display:inline-flex; align-items:center; min-height:32px; gap:var(--app-space-1); padding:0 var(--app-space-2);
  font:inherit; font-size:var(--app-text-md); font-weight:500; color:var(--app-ink-2); cursor:pointer;
  border:0; border-radius:var(--app-radius-sm); background:transparent; transition:background-color var(--app-motion-fast) ease,color var(--app-motion-fast) ease; }
.ordinary-scope__toggle:hover,.ordinary-scope__toggle[aria-expanded="true"] { background:var(--app-hover); color:var(--app-ink); }
.ordinary-scope__panel,.ordinary-scope form,.ordinary-scope__query { display:grid; gap:var(--app-space-3); }
.ordinary-scope__panel { margin-top:var(--app-space-2); padding:var(--app-space-4); border:1px solid var(--app-line); border-radius:var(--app-radius-lg); background:var(--app-bg); color:var(--app-ink-2); }
.ordinary-scope form { justify-items:start; }
.ordinary-scope fieldset { margin:0; padding:0; border:0; min-width:0; max-width:100%; }
.ordinary-scope legend { margin-bottom:var(--app-space-2); font-weight:600; color:var(--app-ink); }
.ordinary-scope__checks { display:flex; flex-wrap:wrap; gap:var(--app-space-1) var(--app-space-4); }
.ordinary-scope__checks label { display:flex; align-items:center; gap:var(--app-space-2); min-height:32px; color:var(--app-ink); }
.ordinary-scope__query { width:min(100%,28rem); }
.ordinary-scope__query span { font-weight:600; color:var(--app-ink); }
.ordinary-scope__query input { box-sizing:border-box; width:100%; min-height:var(--app-control-h); font:inherit; padding:0 var(--app-space-3);
  border:1px solid var(--app-line); border-radius:var(--app-radius-md);
  background:var(--app-surface); color:var(--app-ink); }
.ordinary-scope__query input:focus { outline:0; border-color:var(--td-brand-color); box-shadow:0 0 0 3px var(--td-brand-color-focus); }
.ordinary-scope :focus-visible { outline:2px solid var(--td-brand-color); outline-offset:2px; }
.ordinary-scope__results { display:grid; gap:var(--app-space-3); margin:0; padding-inline-start:var(--app-space-5); }
.ordinary-scope__results a { font-weight:500; color:var(--app-on-selected); }
.ordinary-scope__results small { display:block; color:var(--app-ink-3); }
@media (max-width:720px) { .ordinary-scope__toggle,.ordinary-scope__checks label { min-height:44px; } }
</style>
