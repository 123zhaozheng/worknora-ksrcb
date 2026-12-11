<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef } from 'vue'
import { controlledHttpStatus } from '@/api/bankControlled'
import { getDepartmentReaders, setDepartmentLibraryName, setDepartmentReader,
  type DepartmentLibraries, type DepartmentLibrary, type ReaderAssignments } from '@/api/bankDepartment'
import PublishedAccess from './PublishedAccess.vue'
import { useDepartmentLabels } from './labels'

const props = defineProps<{ catalog:DepartmentLibraries; query:string; self:string }>()
const emit = defineEmits<{refresh:[message?:string]}>()
const labels = useDepartmentLabels()
const visibleRows = computed(() => props.catalog.libraries.filter(row => row.name.toLocaleLowerCase().includes(props.query.trim().toLocaleLowerCase())))
const members = computed(() => props.catalog.members.filter(member => member.employee_id !== props.self))
type Intent = {kind:'published';row:DepartmentLibrary} | {kind:'create'} | {kind:'rename'|'readers'; row:DepartmentLibrary}
const intent = shallowRef<Intent>(), dialog = ref<HTMLDialogElement>(), busy = ref(false)
const saving = computed(() => busy.value && (intent.value?.kind !== 'readers' || !!assignments.value))
const field = ref(''), member = ref(''), assignments = shallowRef<ReaderAssignments>()
const problem = ref<'conflict'|'failed'|''>(''), input = ref<HTMLInputElement>()
const wasAssigned = computed(() => !!assignments.value?.employee_ids.includes(member.value))
const validName = computed(() => {
  const s = field.value.trim()
  return s.length > 0 && Array.from(s).length <= 80 && (intent.value?.kind !== 'rename' || s !== intent.value.row.name)
})
let call:AbortController|undefined, returnFocus:HTMLElement|null = null
function reset() {
  call?.abort(); call=undefined
  intent.value=undefined; busy.value=false; problem.value=''; assignments.value=undefined; member.value=''; field.value=''
}
function close() {
  dialog.value?.close()
  reset()
  void nextTick(() => returnFocus?.focus({preventScroll:true}))
}
function handleError(err:unknown) {
  const status = controlledHttpStatus(err)
  if (status===403 || status===401 || status===404) { close(); emit('refresh',labels.value.denied); return }
  problem.value = status===409?'conflict':'failed'
}
async function open(next:Intent, event:MouseEvent) {
  if (intent.value) return
  returnFocus=event.currentTarget as HTMLElement
  intent.value=next; field.value=next.kind==='rename'?next.row.name:''
  await nextTick(); dialog.value?.showModal()
  if (next.kind==='published') return
  if (next.kind!=='readers') { input.value?.focus(); return }
  const request=call=new AbortController(); busy.value=true
  try {
    const receipt=await getDepartmentReaders(next.row.kb_id,request.signal)
    if (request.signal.aborted) return
    if (receipt.revision!==props.catalog.revision) { problem.value='conflict'; return }
    assignments.value=receipt
  } catch(err) { if (!request.signal.aborted) handleError(err) }
  finally { if (!request.signal.aborted) busy.value=false }
}
async function save() {
  const action=intent.value
  if (!action || action.kind==='published' || busy.value || problem.value) return
  const reading=action.kind==='readers'
  if (reading ? (!assignments.value || !members.value.some(m=>m.employee_id===member.value)) : !validName.value) return
  const request=call=new AbortController(); busy.value=true
  try {
    let result:string
    if (action.kind==='readers') {
      const enable=!wasAssigned.value
      await setDepartmentReader(action.row.kb_id,member.value,enable,assignments.value!.revision,request.signal)
      result=enable?labels.value.granted:labels.value.revoked
    } else {
      await setDepartmentLibraryName(action.kind==='rename'?action.row.kb_id:undefined,field.value.trim(),props.catalog.revision,request.signal)
      result=action.kind==='rename'?labels.value.renamed:labels.value.created
    }
    if (!request.signal.aborted) { close(); emit('refresh',result) }
  } catch(err) { if (!request.signal.aborted) handleError(err) }
  finally { if (!request.signal.aborted) busy.value=false }
}
function reload() { close(); emit('refresh') }
onBeforeUnmount(() => call?.abort())
</script>

<template>
  <button type="button" class="action primary" data-testid="dept-create" @click="open({kind:'create'},$event)">
    <t-icon name="add" size="16px" />{{ labels.create }}
  </button>
  <ul v-if="visibleRows.length" class="management-list">
    <li v-for="row in visibleRows" :key="row.kb_id" class="grant-row">
      <span class="book-glyph"><t-icon name="book" size="19px" /></span>
      <span class="grant-copy"><strong>{{ row.name }}</strong></span>
      <div class="row-actions">
        <button v-if="row.can_rename" type="button" class="action icon" data-testid="dept-rename" :aria-label="labels.rename+'：'+row.name" :title="labels.rename" @click="open({kind:'rename',row},$event)"><t-icon name="edit" size="16px" aria-hidden="true" /></button>
        <button type="button" class="action icon" data-testid="dept-published-readers" :aria-label="'注册员工查阅：'+row.name" title="注册员工查阅" @click="open({kind:'published',row},$event)"><t-icon name="user-checked" size="16px" aria-hidden="true" /></button>
        <button type="button" class="action icon" data-testid="dept-readers" :aria-label="'目录成员授权：'+row.name" title="目录成员授权" @click="open({kind:'readers',row},$event)"><t-icon name="usergroup-add" size="16px" aria-hidden="true" /></button>
        <RouterLink class="action icon" :to="{name:'controlledKnowledgeWorkspace',params:{kbId:row.kb_id},query:{from:'department'}}" :aria-label="'打开：'+row.name" title="打开"><t-icon name="chevron-right" size="16px" aria-hidden="true" /></RouterLink>
      </div>
    </li>
  </ul>
  <div v-else class="empty" role="status"><t-icon name="folder-open" size="28px"/>
    <p>{{ query.trim() ? labels.noMatch : labels.noLibraries }}</p>
  </div>
  <dialog ref="dialog" class="dept-dialog" aria-labelledby="dept-dialog-title" @cancel.prevent="!saving && close()">
    <div v-if="intent?.kind==='published'"><header><h2 id="dept-dialog-title">{{intent.row.name}} · 注册员工查阅</h2><button class="action quiet icon" type="button" :aria-label="labels.close" :title="labels.close" @click="close"><t-icon name="close" size="18px" aria-hidden="true" /></button></header><PublishedAccess :library-id="intent.row.kb_id"/></div>
    <form v-else-if="intent" @submit.prevent="save">
      <header><h2 id="dept-dialog-title">{{ intent.kind==='create'?labels.create:intent.kind==='rename'?labels.rename:labels.readers }}</h2>
        <button type="button" class="action quiet" data-testid="dept-close" :disabled="saving" :aria-label="labels.close" @click="close"><t-icon name="close" size="18px"/></button>
      </header>
      <template v-if="intent.kind==='readers'">
        <p class="subject">{{ intent.row.name }}</p>
        <p v-if="busy && !assignments" role="status" class="form-hint"><t-loading size="16px" /> {{ labels.loading }}</p>
        <template v-else-if="assignments && !problem">
          <label v-if="members.length" class="dept-field">{{ labels.member }}
            <select v-model="member" data-testid="dept-member" :disabled="busy">
              <option disabled value="">{{ labels.select }}</option>
              <option v-for="person in members" :key="person.employee_id" :value="person.employee_id">
                {{ person.name || person.employee_id }} · {{ assignments.employee_ids.includes(person.employee_id) ? labels.assigned : labels.unassigned }}
              </option>
            </select>
          </label>
          <p v-else role="status" class="form-hint"><t-icon name="usergroup" size="16px" aria-hidden="true" /> {{ labels.noMembers }}</p>
          <p class="form-hint">{{ labels.accessNote }}</p>
        </template>
      </template>
      <template v-else>
        <label class="dept-field">{{ labels.name }}
          <input ref="input" v-model="field" data-testid="dept-name" type="text" autocomplete="off" :disabled="busy || !!problem" required>
        </label>
        <p v-if="Array.from(field.trim()).length>80" role="status" class="form-hint">{{ labels.nameLimit }} (≤ 80)</p>
        <p v-else-if="intent.kind==='create'" class="form-hint">{{ labels.createNote }}</p>
      </template>
      <p v-if="problem" role="alert">{{ labels[problem] }}</p>
      <footer><button type="button" class="action" data-testid="dept-cancel" :disabled="saving" @click="close">{{ labels.cancel }}</button>
        <button v-if="problem" type="button" class="action primary" data-testid="dept-refresh" @click="reload"><t-icon name="refresh" size="16px" aria-hidden="true" />{{ labels.refresh }}</button>
        <button v-else-if="intent.kind==='readers'" type="submit" class="action primary" :data-testid="wasAssigned?'dept-revoke':'dept-grant'"
          :disabled="busy || !assignments || !member"><t-icon :name="wasAssigned?'user-blocked':'user-add'" size="16px" aria-hidden="true" />{{ wasAssigned?labels.revoke:labels.grant }}</button>
        <button v-else type="submit" class="action primary" data-testid="dept-save" :disabled="busy || !validName"><t-icon name="check" size="16px" aria-hidden="true" />{{ labels.save }}</button>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
/* 新建按钮与上方搜索同一行靠右；窄屏回到自然流。 */
.action.primary[data-testid="dept-create"]{display:flex;margin:calc(-1 * (var(--app-control-h) + var(--app-space-2))) 0 var(--app-space-2) auto}
.management-list{list-style:none;margin:var(--app-space-3) 0 0;padding:0}.row-actions{display:flex;align-items:center;gap:2px}
.dept-dialog{box-sizing:border-box;width:min(var(--app-dialog-w),calc(100% - 32px));max-height:calc(100% - 32px);padding:var(--app-space-6);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);color:var(--app-ink);background:var(--app-surface);box-shadow:var(--app-shadow-pop)}
.dept-dialog::backdrop{background:color-mix(in srgb,var(--app-ink) 32%,transparent)}
.dept-dialog header,.dept-dialog footer{display:flex;gap:var(--app-space-3);align-items:center;justify-content:space-between}
.dept-dialog h2{margin:0;font-size:var(--app-text-2xl);font-weight:600;line-height:1.4}
.dept-dialog footer{justify-content:flex-end;gap:var(--app-space-2);margin-top:var(--app-space-6)}
.dept-dialog p{overflow-wrap:anywhere}
.dept-dialog .subject{font-weight:500;color:var(--app-ink-2);margin:var(--app-space-1) 0 var(--app-space-4)}
.dept-field{display:grid;gap:var(--app-space-2);margin:var(--app-space-4) 0 var(--app-space-2);font-size:var(--app-text-base);font-weight:500}
.dept-field input,.dept-field select{min-width:0;width:100%;min-height:var(--app-control-h);box-sizing:border-box;padding:0 var(--app-space-3);border:1px solid var(--app-line);border-radius:var(--app-radius-md);background:var(--app-surface);color:var(--app-ink);font:inherit;font-weight:400}
.dept-field input:focus,.dept-field select:focus{outline:0;border-color:var(--td-brand-color);box-shadow:0 0 0 3px var(--td-brand-color-focus)}
.form-hint{color:var(--app-ink-2);line-height:1.5;font-size:var(--app-text-md);margin:var(--app-space-2) 0 0}
@media(max-width:720px){.action.primary[data-testid="dept-create"]{margin:var(--app-space-2) 0}}
@media(max-width:420px){.row-actions{margin-left:auto}.grant-copy{min-width:100px}}
</style>
