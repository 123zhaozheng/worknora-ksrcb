<script setup lang="ts">
const actionIcon: Record<string, string> = { submit: 'send', approve: 'check-circle', return: 'rollback', withdraw: 'close-circle', reconcile: 'refresh' }
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { controlledHttpStatus, createControlledDraft, getControlledQueue, getControlledReviewers, performPublicationAction, uploadControlledDraft,
  type ControlledDraft, type ControlledQueue, type ControlledReviewer, type PublicationAction } from '@/api/bankControlled'
import { restoreDialogFocus } from '@/composables/useCompactViewport'
import { useControlledLabels } from './labels'

const props=defineProps<{kbId:string}>()
const emit=defineEmits<{invalidateScope:[]}>()
const labels=useControlledLabels()
type Problem='oldDraft'|'notReady'|'forbidden'|'unavailable'|'failed'|'fileFormat'|'fileLimit'|'fileInvalid'
const queue=shallowRef<ControlledQueue|null>(null)
const selected=shallowRef<{row:ControlledDraft; action:PublicationAction}|null>(null)
const title=ref(''), body=ref(''), reviewer=ref(''), record=ref(''), reason=ref('')
const reviewers=shallowRef<ControlledReviewer[]|null>(null), reviewersFailed=ref(false)
let reviewerCall: AbortController|undefined
// A revised version keeps its earlier reviewer even if the list no longer names them;
// the server decides whether that reviewer may still act.
const reviewerOptions=computed(() => {
  const list=(reviewers.value??[]).map(r => ({value:r.user_id,label:r.name ? (r.employee_id ? r.name+' · '+r.employee_id : r.name) : (r.employee_id||r.user_id)}))
  if (reviewer.value && !list.some(o => o.value===reviewer.value)) list.unshift({value:reviewer.value,label:reviewer.value})
  return list
})
async function loadReviewers() {
  reviewerCall?.abort()
  const call=reviewerCall=new AbortController()
  reviewersFailed.value=false
  try {
    const list=await getControlledReviewers(props.kbId,call.signal)
    if (call.signal.aborted) return
    reviewers.value=list
    if (!reviewer.value && list.length===1) reviewer.value=list[0].user_id
  } catch {
    if (!call.signal.aborted) { reviewers.value=null; reviewersFailed.value=true }
  }
}
const inputMode=ref<'text'|'file'>('text'), file=shallowRef<File|null>(null)
const fileInput=ref<HTMLInputElement|null>(null)
const loading=ref(false), saving=ref(false), receipt=ref(false)
const problem=ref<Problem|''>('')
const titleField=ref<HTMLInputElement|null>(null)
const confirmation=ref<HTMLElement|null>(null)
const fallback=ref<HTMLElement|null>(null)
const requireReason=computed(() => selected.value?.action==='return'||selected.value?.action==='withdraw')
const canUpload=computed(() => queue.value?.can_author===true && queue.value?.can_upload_text===true)
const big=computed(() => new TextEncoder().encode(title.value.trim()).length>512 ||
  (inputMode.value==='text' && new TextEncoder().encode(body.value).length>65536))
const fileProblem=computed(() => {
  if (!file.value) return ''
  if (!/\.(?:txt|md|markdown)$/i.test(file.value.name)) return 'fileFormat'
  if (!file.value.size||file.value.size>65536) return 'fileLimit'
  return ''
})
const canSave=computed(() => Boolean(queue.value?.can_author && !loading.value && !saving.value && !selected.value &&
  !big.value && title.value.trim() && /^[a-zA-Z0-9_-]{1,36}$/.test(reviewer.value.trim()) &&
  (inputMode.value==='file' ? canUpload.value && file.value && !fileProblem.value : body.value.trim())))
let readCall:AbortController|undefined, writeCall:AbortController|undefined
let actionOrigin:HTMLElement|null=null
let draftAttempt:{bodyKey:string;file:File|null;uuid:string}|undefined

const known=['draft','submitted','returned','indexing','published','superseded','withdrawn'] as const
function state(row:ControlledDraft) {
  if (row.active&&row.status==='published') return labels.value.active
  const status=row.status as typeof known[number]
  return known.includes(status) ? labels.value[status] : labels.value.unknown
}
function classify(err:unknown):Problem {
  const status=controlledHttpStatus(err)
  // Reconcile before native indexing finishes is not a stale draft.
  if (status===409 && (err as {code?:unknown}|null)?.code==='publication_not_ready') return 'notReady'
  return status===409 ? 'oldDraft' : status===403||status===404 ? 'forbidden' : 'failed'
}
function denyPublicationScope() {
  // A terminal denial makes the old parent receipt and the entire queue
  // unsafe to display. Stop requests; only the parent may verify fresh scope.
  readCall?.abort();writeCall?.abort()
  queue.value=null;loading.value=false;saving.value=false;receipt.value=false
  cancel(false);clear()
  emit('invalidateScope')
}
function freshKey() {
  if (typeof crypto.randomUUID==='function') return crypto.randomUUID()
  const b=crypto.getRandomValues(new Uint8Array(16));b[6]=(b[6]&15)|64;b[8]=(b[8]&63)|128
  const h=Array.from(b,x=>x.toString(16).padStart(2,'0')).join('')
  return [h.slice(0,8),h.slice(8,12),h.slice(12,16),h.slice(16,20),h.slice(20)].join('-')
}
function clearFile() {
  file.value=null
  if (fileInput.value) fileInput.value.value=''
}
function setInputMode(mode:'text'|'file') {
  if (mode===inputMode.value || (mode==='file' && !canUpload.value)) return
  inputMode.value=mode
  problem.value=''
  draftAttempt=undefined
  if (mode==='text') clearFile()
}
function selectFile(event:Event) {
  if (!canUpload.value) return
  file.value=(event.target as HTMLInputElement).files?.[0]??null
  problem.value=''
  if (!title.value.trim() && file.value && !fileProblem.value) title.value=file.value.name.replace(/\.[^.]+$/,'')
}
function clear() {
  title.value='';body.value='';reviewer.value='';record.value='';draftAttempt=undefined
  inputMode.value='text';clearFile()
}
async function load(reset=false) {
  readCall?.abort()
  const call=readCall=new AbortController()
  loading.value=true
  if (reset) { problem.value='';receipt.value=false }
  try {
    const reply=await getControlledQueue(props.kbId,call.signal)
    if (!call.signal.aborted) {
      queue.value=reply
      if (reply.can_author) void loadReviewers()
      if (!reply.can_author) clear()
      else if (!reply.can_upload_text && inputMode.value==='file') {
        inputMode.value='text';clearFile();draftAttempt=undefined
      }
    }
  } catch (err) {
    if (!call.signal.aborted) {
      queue.value=null
      const status=controlledHttpStatus(err)
      if (status===403||status===404) { denyPublicationScope();return }
      if (!problem.value) problem.value='unavailable'
    }
  } finally {
    if (!call.signal.aborted) loading.value=false
  }
}
function begin(row:ControlledDraft,action:PublicationAction,event:MouseEvent) {
  if (loading.value||saving.value||selected.value||!row.allowed_actions.includes(action)) return
  actionOrigin=event.currentTarget as HTMLElement
  selected.value={row,action};reason.value='';problem.value='';receipt.value=false
  void nextTick(() => confirmation.value?.focus({preventScroll:true}))
}
function rememberConfirmation(element:unknown) {
  if (element instanceof HTMLElement) confirmation.value=element
}
function cancel(focus=true) {
  const old=actionOrigin
  actionOrigin=null
  selected.value=null
  if (focus) void nextTick(() => restoreDialogFocus(old,fallback.value))
}
function revise(row:ControlledDraft) {
  if (!queue.value?.can_author||!row.allowed_actions.includes('submit')||row.status!=='returned') return
  inputMode.value='text';clearFile()
  record.value=row.record_id;title.value=row.title;body.value=row.content??'';reviewer.value=row.reviewer_id
  void nextTick(() => titleField.value?.focus({preventScroll:true}))
}
async function save() {
  if (!canSave.value) return
  const call=writeCall=new AbortController()
  const meta={title:title.value.trim(),reviewer_id:reviewer.value.trim(),record_id:record.value||undefined}
  const selectedFile=inputMode.value==='file' ? file.value : null
  const request={...meta,content:body.value}
  const bodyKey=JSON.stringify(selectedFile ? meta : request)
  if (draftAttempt?.bodyKey!==bodyKey || draftAttempt.file!==selectedFile) draftAttempt={bodyKey,file:selectedFile,uuid:freshKey()}
  saving.value=true;receipt.value=false;problem.value=''
  try {
    if (selectedFile) await uploadControlledDraft(props.kbId,meta,selectedFile,draftAttempt.uuid,call.signal)
    else await createControlledDraft(props.kbId,request,draftAttempt.uuid,call.signal)
    if (!call.signal.aborted) { clear();receipt.value=true;await load() }
  } catch (error) {
    if (!call.signal.aborted) {
      const status=controlledHttpStatus(error)
      problem.value=selectedFile&&status===415 ? 'fileFormat' : selectedFile&&status===413 ? 'fileLimit' :
        selectedFile&&status===400 ? 'fileInvalid' : classify(error)
      if (problem.value==='forbidden') denyPublicationScope()
    }
  } finally {
    if (!call.signal.aborted) saving.value=false
  }
}
async function confirm() {
  const action=selected.value
  if (!action || loading.value || saving.value || (requireReason.value&&!reason.value.trim())) return
  const call=writeCall=new AbortController()
  saving.value=true;receipt.value=false;problem.value=''
  try {
    await performPublicationAction(props.kbId,action.row,action.action,reason.value.trim(),call.signal)
    if (!call.signal.aborted) receipt.value=true
  } catch (error) {
    if (!call.signal.aborted) {
      problem.value=classify(error)
      if (problem.value==='forbidden') denyPublicationScope()
    }
  } finally {
    if (!call.signal.aborted) {
      // Never treat an indexing/accepted receipt as visibility. Reload current
      // grants and the actual lifecycle state, including an uncertain write.
      await load()
      if (!call.signal.aborted) { saving.value=false;cancel() }
    }
  }
}
watch(() => props.kbId,() => { writeCall?.abort();reviewerCall?.abort();reviewers.value=null;saving.value=false;queue.value=null;cancel(false);clear();void load(true) },
  {immediate:true,flush:'sync'})
onBeforeUnmount(() => { reviewerCall?.abort();readCall?.abort();writeCall?.abort() })
</script>

<template>
  <section ref="fallback" class="controlled-queue" tabindex="-1" aria-labelledby="controlled-queue-title">
    <header class="controlled-queue__row">
      <h2 id="controlled-queue-title">{{ labels.publications }}</h2>
      <t-button type="button" variant="text" shape="square" :aria-label="labels.refresh" :title="labels.refresh" :disabled="loading||saving" @click="cancel(false);load(true)"><template #icon><t-icon name="refresh" /></template></t-button>
    </header>
    <p v-if="loading" role="status" class="controlled-queue__status"><t-loading size="16px" />{{ labels.loading }}</p>
    <p v-if="problem" role="alert">{{ labels[problem] }}</p>
    <p v-else-if="receipt&&!loading" role="status">{{ labels.receipt }}</p>
    <form v-if="queue?.can_author" class="controlled-form" @submit.prevent="save">
      <div v-if="canUpload" role="group" :aria-label="labels.text" class="controlled-mode">
        <t-button type="button" variant="text" :aria-pressed="inputMode==='text'"
          :disabled="saving" @click="setInputMode('text')"><template #icon><t-icon name="edit-1" /></template>{{ labels.enterText }}</t-button>
        <t-button type="button" variant="text" :aria-pressed="inputMode==='file'"
          :disabled="saving" @click="setInputMode('file')"><template #icon><t-icon name="upload" /></template>{{ labels.selectTextFile }}</t-button>
      </div>
      <p v-if="inputMode==='text'&&!canUpload">{{ labels.plainOnly }}</p><p v-if="record" role="status">{{ labels.newVersion }}</p>
      <label><span>{{ labels.title }}</span><input ref="titleField" v-model="title" required maxlength="512" :disabled="saving" /></label>
      <label v-if="inputMode==='text'"><span>{{ labels.text }}</span>
        <textarea v-model="body" required rows="4" maxlength="65536" :disabled="saving" /></label>
      <template v-else-if="canUpload">
        <label><span>{{ labels.textFile }}</span><small>{{ labels.uploadHelp }}</small>
          <input ref="fileInput" type="file" accept=".txt,.md,.markdown" required :disabled="saving"
            :aria-invalid="Boolean(fileProblem)" @change="selectFile" />
        </label>
        <p v-if="fileProblem" role="alert">{{ labels[fileProblem] }}</p>
      </template>
      <label><span>{{ labels.reviewerId }}</span><small>{{ labels.reviewerHelp }}</small>
        <select v-model="reviewer" required data-testid="publication-reviewer" :disabled="saving||!reviewerOptions.length">
          <option disabled value="">{{ labels.reviewerPick }}</option>
          <option v-for="option in reviewerOptions" :key="option.value" :value="option.value">{{ option.label }}</option>
        </select></label>
      <p v-if="reviewersFailed" role="alert" class="controlled-queue__status"><t-icon name="error-circle" size="16px" aria-hidden="true" />{{ labels.reviewersUnavailable }}
        <t-button type="button" variant="text" shape="square" :aria-label="labels.retry" :title="labels.retry" @click="loadReviewers"><template #icon><t-icon name="refresh" /></template></t-button></p>
      <p v-else-if="reviewers&&!reviewerOptions.length" role="status" class="controlled-queue__status"><t-icon name="user-blocked" size="16px" aria-hidden="true" />{{ labels.noReviewers }}</p>
      <p v-if="big" role="alert">{{ labels.textLimit }}</p>
      <div class="controlled-queue__row controlled-form__actions">
        <t-button type="submit" :loading="saving&&!selected" :disabled="!canSave"><template #icon><t-icon name="save" /></template>{{ labels.save }}</t-button>
        <t-button type="button" variant="outline" :disabled="saving" @click="clear"><template #icon><t-icon name="clear" /></template>{{ labels.clear }}</t-button>
      </div>
    </form>
    <p v-if="queue&&!queue.rows.length&&!loading" class="controlled-queue__empty"><t-icon name="file-add" size="28px" aria-hidden="true" />{{ labels.none }}</p>
    <ul class="controlled-queue__drafts">
      <li v-for="row in queue?.rows||[]" :key="row.record_id+'/'+row.version">
        <div class="controlled-queue__row">
          <h3>{{ row.title }}</h3>
          <t-tag :theme="row.active?'success':'default'" variant="light">{{ state(row) }}</t-tag>
          <small class="controlled-queue__ver" :title="labels.publicVersion+' '+row.version+' · '+labels.revision+' '+row.revision">v{{ row.version }}.{{ row.revision }}</small>
        </div>
        <p v-if="row.source_name"><strong>{{ labels.filedAs }}：</strong>{{ row.source_name }}</p>
        <p v-if="row.reason"><strong>{{ labels.reason }}:</strong> {{ row.reason }}</p>
        <pre v-if="row.content" class="controlled-queue__preview">{{ row.content }}</pre>
        <div v-if="row.allowed_actions.length" class="controlled-queue__row controlled-form__actions">
          <t-button v-for="action in row.allowed_actions" :key="action" type="button" variant="outline"
            :theme="action==='withdraw'?'danger':'default'" :disabled="loading||saving||Boolean(selected)"
            @click="begin(row,action,$event)"><template #icon><t-icon :name="actionIcon[action]||'chevron-right'" /></template>{{ labels[action] }}</t-button>
          <t-button v-if="queue?.can_author&&row.status==='returned'&&row.allowed_actions.includes('submit')"
            type="button" variant="outline" :disabled="loading||saving||Boolean(selected)" @click="revise(row)"><template #icon><t-icon name="file-add" /></template>{{ labels.newVersion }}</t-button>
        </div>
        <form v-if="selected?.row.record_id===row.record_id&&selected.row.version===row.version" class="controlled-form controlled-form--confirm"
          @submit.prevent="confirm" @keydown.esc.stop.prevent="!saving&&cancel()">
          <h4 :ref="rememberConfirmation" tabindex="-1">{{ labels[selected.action] }}</h4>
          <p>{{ labels.confirmAction }}</p>
          <label v-if="requireReason"><span>{{ labels.reason }}</span><textarea v-model="reason" required rows="3" maxlength="400"
            :disabled="saving" /></label>
          <div class="controlled-queue__row controlled-form__actions">
            <t-button type="submit" :theme="selected.action==='withdraw'?'danger':'primary'" :loading="saving"
              :disabled="loading||saving||(requireReason&&!reason.trim())">{{ labels.confirm }}</t-button>
            <t-button type="button" variant="outline" :disabled="saving" @click="cancel()">{{ labels.cancel }}</t-button>
          </div>
        </form>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.controlled-queue { flex:1; min-height:0; min-width:0; padding:0 0 var(--app-space-8); }
.controlled-queue__row { display:flex; justify-content:space-between; align-items:center; flex-wrap:wrap; gap:var(--app-space-2); }
.controlled-queue__row h2,.controlled-queue__row h3 { margin:0; overflow-wrap:anywhere; }
.controlled-queue__drafts { display:grid; gap:var(--app-space-3); padding:0; list-style:none; }
.controlled-queue__drafts li { border:1px solid var(--app-line); border-radius:var(--app-radius-lg); background:var(--app-surface);
  padding:var(--app-space-3); min-width:0; overflow-wrap:anywhere; }
.controlled-form { display:grid; gap:var(--app-space-2); margin:var(--app-space-2) 0; }
.controlled-form label { min-width:0; display:grid; gap:var(--app-space-1); font-weight:500; color:var(--app-ink); }
.controlled-form p,.controlled-form h4 { margin:0; }
.controlled-form input,.controlled-form textarea,.controlled-form select { box-sizing:border-box; width:100%; min-height:var(--app-control-h); padding:0 var(--app-space-3); font:inherit; font-weight:400;
  color:var(--app-ink); background:var(--app-surface); border:1px solid var(--app-line-strong); border-radius:var(--app-radius-md); transition:border-color var(--app-motion-fast) ease,box-shadow var(--app-motion-fast) ease; }
.controlled-form textarea { padding:var(--app-space-2) var(--app-space-3); line-height:1.65; }
.controlled-form input:hover,.controlled-form textarea:hover,.controlled-form select:hover { border-color:var(--app-ink-3); }
.controlled-form input:focus-visible,.controlled-form textarea:focus-visible,.controlled-form select:focus-visible { outline:0; border-color:var(--td-brand-color); box-shadow:0 0 0 3px var(--td-brand-color-focus); }
.controlled-form__actions { justify-content:flex-start; }
/* 输入方式：分段切换，选中项白底，未选中项退为文字。 */
.controlled-mode { display:inline-flex; gap:2px; width:fit-content; padding:2px; border-radius:var(--app-radius-md); background:var(--app-hover); }
.controlled-mode :deep(.t-button) { height:32px; color:var(--app-ink-2); border-radius:var(--app-radius-sm); }
.controlled-mode :deep(.t-button[aria-pressed="true"]) { background:var(--app-surface); color:var(--app-ink); font-weight:600; box-shadow:0 1px 2px color-mix(in srgb,var(--app-ink) 10%,transparent); }
.controlled-form--confirm { border-top:1px solid var(--td-component-stroke); padding-top:var(--app-space-2); }
.controlled-queue pre { white-space:pre-wrap; overflow-wrap:anywhere; font:inherit; max-height:18rem; overflow:auto; }
.controlled-queue small { color:var(--app-ink-3); }
.controlled-queue__row h2 { font-size:var(--app-text-xl); font-weight:600; }
.controlled-queue__row h3 { flex:1; min-width:0; font-size:var(--app-text-lg); font-weight:600; }
.controlled-queue__drafts li { display:grid; gap:var(--app-space-3); padding:var(--app-space-4); }
.controlled-queue__drafts li p { margin:0; }
.controlled-queue__ver { font-variant-numeric:tabular-nums; }
.controlled-queue .controlled-queue__preview { margin:0; max-height:none; display:-webkit-box; -webkit-line-clamp:3; -webkit-box-orient:vertical; overflow:hidden;
  color:var(--td-text-color-secondary); font-size:var(--app-text-md); line-height:1.6; }
.controlled-queue__status { display:flex; align-items:center; gap:var(--app-space-2); color:var(--td-text-color-secondary); }
.controlled-queue__empty { display:grid; justify-items:center; gap:var(--app-space-3); padding:var(--app-space-10) var(--app-space-4); color:var(--td-text-color-secondary); text-align:center; }
.controlled-form { padding:var(--app-space-5); border:1px solid var(--app-line); border-radius:var(--app-radius-lg); background:var(--app-bg); gap:var(--app-space-4); }
.controlled-form--confirm { border:0; border-top:1px solid var(--td-component-stroke); border-radius:0; padding:var(--app-space-3) 0 0; }
.controlled-form small { color:var(--app-ink-3); font-weight:400; }
@media(max-width:720px) { .controlled-form input,.controlled-queue :deep(button) { min-height:44px; } }
</style>
