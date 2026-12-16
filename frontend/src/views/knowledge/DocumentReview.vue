<script setup lang="ts">
import { computed, ref, reactive, onBeforeUnmount, onMounted, nextTick, watch } from 'vue'
import { bankSpace, type ManagedFile, type DocumentSource, type MyAccess } from '@/api/bankSpace'
import PreviewWatermark from '@/components/bank/PreviewWatermark.vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { DATES, REVIEW, VERSIONS, documentStatus } from './documentPolicy'
import StatusBadge from '@/components/bank/StatusBadge.vue'

const props = defineProps<{ file:ManagedFile; policy:number; kbId:string; manager:boolean; today:string; access?: MyAccess | null }>()
const emit = defineEmits<{close:[];changed:[]}>()
const doc = props.file, info = doc.details, flags = doc.document_features ?? 0
const pending = ['pending','suggested'].includes(doc.document_state || '')
const ready = doc.parse_status === 'completed'
const form = reactive({ from:doc.effective_from || '', through:doc.valid_through || '', term:info.term || '',
  number:info.number || '', issuer:info.issuer || '', version:info.version || '', previous:info.previous || '', comment:'' })
const history = ref<ManagedFile[]>([]), source = ref<DocumentSource>(), comparison = ref<DocumentSource>()
const comparing = ref(false), loading = ref(true), busy = ref(false), error = ref(''), selectedAction = ref('')
const dialogOpen = ref(false)
const calendar = ref<'from' | 'through' | ''>('')
function datePopup(field: 'from' | 'through') {
  return {
    visible: calendar.value === field,
    onVisibleChange(visible: boolean) {
      if (visible) calendar.value = field
      else if (calendar.value === field) calendar.value = ''
    },
  }
}
function closeDialog({ trigger }: { trigger: string }) {
  if (trigger === 'esc' && calendar.value) calendar.value = ''
  else if (!busy.value) emit('close')
}
const reasonField = ref<HTMLElement>()
const errorMessage = ref<HTMLElement>()
const comparisonPanel = ref<HTMLElement>()
const dateType = ref<HTMLElement>(), endDate = ref<HTMLElement>(), versionName = ref<HTMLElement>()
function showError(text: string, field?: HTMLElement) {
  error.value = text
  nextTick(() => {
    field?.scrollIntoView({ block: 'center' })
    if (!field) errorMessage.value?.scrollIntoView({ block: 'nearest' })
  })
}
watch(selectedAction, action => {
  error.value = ''
  form.comment = ''
  if (action) {
    reasonField.value?.scrollIntoView({ block: 'center' })
    reasonField.value?.querySelector('textarea')?.focus({ preventScroll: true })
  }
}, { flush: 'post' })
watch(form, () => { error.value = '' })
watch(comparing, open => {
  if (open) comparisonPanel.value?.scrollIntoView({ block: 'nearest' })
}, { flush: 'post' })
const abort = new AbortController()
const before = computed(()=>history.value.find(d=>d.id===form.previous))
const previous = computed(()=>source.value?.related?.find(d=>d.id===form.previous))
const next = computed(()=>source.value?.related?.find(d=>d.id===info.next))
const actionNames: Record<string,string> = {manage:'加入管理',confirm:'确认属性',approve:'入库复核通过',reject:'退回',replace:'被新版替代',withdraw:'废止',ignore:'保留为普通文件',classification:'调整密级标注',periodic_review:'完成周期复核'}
function normalTitle(title:string) {
  return title.replace(/\.[a-z0-9]+$/i,'').replace(/(?:[（(【\[]?(?:20\d{2}年?|v\d+(?:\.\d+)*)(?:修订|修正)?版?[)）】\]]?|[\s_\-])/gi,'')
}
const match = computed(()=>history.value.find(v=>normalTitle(v.title) && normalTitle(v.title)===normalTitle(doc.title)))
async function load() {
  loading.value=true
  error.value=''
  try {
    const result=await bankSpace.inspect(props.kbId, doc.id, abort.signal)
    source.value=result
    if (pending) {
      const s=result.suggestion
      form.from ||= s.from || ''
      form.through ||= s.through || ''
      form.term ||= s.through ? 'fixed' : s.long_term ? 'long' : ''
      form.number ||= s.number || ''
      form.issuer ||= s.issuer || ''
      form.version ||= s.version || ''
    }
    if (flags & VERSIONS && pending) {
      await oldVersions('')
      if (!match.value && !form.previous && history.value.length === 25) {
        const name=normalTitle(doc.title)
        if (name) await oldVersions(name)
      }
    }
  } catch (e:any) {error.value=e?.message || '读取文档失败，请重试。'}
  finally {loading.value=false}
}
let query=0
async function oldVersions(keyword:string) {
  const id=++query
  const data=await bankSpace.documents(props.kbId,{filter:'previous',q:keyword},abort.signal)
  if (id===query) history.value=data.items.filter(d=>d.id!==doc.id)
}
async function searchVersions(keyword:string) {
  try {await oldVersions(keyword)}
  catch { showError('查询历史版本失败，请重试。') }
}
async function compare() {
  if (comparing.value) {comparing.value=false;return}
  error.value=''
  const id=form.previous
  try {
    const previous=await bankSpace.inspect(props.kbId,id,abort.signal)
    if (id!==form.previous) return
    if (!previous.text || !source.value?.text) {showError('没有完整的解析正文，请按原件核对版本。');return}
    comparison.value=previous
    comparing.value=true
  } catch { showError('暂时无法读取旧版，请重试。') }
}
const differences = computed(()=>{
  const lines=(text:string)=>text.split(/[\n。]+/).map(s=>s.trim()).filter(Boolean)
  const a=new Set(lines(comparison.value?.text || '')), b=new Set(lines(source.value?.text || ''))
  return [{name:'旧版独有',lines:[...a].filter(s=>!b.has(s))},{name:'新版独有',lines:[...b].filter(s=>!a.has(s))}]
})
const modelOptions = computed(()=>history.value.map(v=>({value:v.id,label:v.title+' · '+v.details.version})))
async function submit(action:string) {
  if(busy.value)return
  if (action==='confirm') {
    if ((flags & DATES) && !form.term) return showError('请选择有效期类型。', dateType.value)
    if ((flags & DATES) && form.term==='fixed') {
      if (!form.through) return showError('请选择截止日期。', endDate.value)
      if (form.from && form.through < form.from) return showError('截止日期不能早于生效日期。', endDate.value)
    }
    if ((flags & VERSIONS) && !form.version.trim()) return showError('请填写版本名称。', versionName.value)
  }
  if (['withdraw','reject'].includes(action) && !form.comment.trim()) return showError('请填写原因。', reasonField.value)
  busy.value=true
  error.value=''
  try {
    await bankSpace.documentAction(props.kbId,doc.id,{...form, from:form.from || '', through:form.term==='fixed' ? form.through || '' : '', previous:form.previous || '', action, revision:doc.document_revision ?? 0})
    MessagePlugin.success(action==='confirm' && flags & REVIEW ? '已提交，请另一位可编辑成员复核' : '已保存')
    emit('changed')
  } catch(e:any) {showError(e?.error?.message || e?.message || '操作失败，请刷新后重试。')}
  finally {busy.value=false}
}
onMounted(() => { dialogOpen.value = true; void load() })
onBeforeUnmount(()=>abort.abort())
</script>
<template>
  <t-dialog attach="body" placement="center" :visible="dialogOpen" :header="pending ? '确认文档属性' : doc.document_state==='review' ? '入库复核' : '文档记录'"
    width="min(var(--app-dialog-lg),96vw)" :close-on-overlay-click="false" @close="closeDialog">
    <div class="review" :class="{ restricted: access?.can_print === false }">
      <PreviewWatermark v-if="access?.watermark" />
      <div class="heading"><strong>{{doc.title}}</strong><StatusBadge :label="documentStatus(doc,today)||'普通文件'" /></div>
      <p v-if="info.comment">处理意见 · {{info.comment}}</p>
      <p v-if="!ready">解析完成后可确认属性。若解析失败，请先重新解析。</p>
      <div v-if="loading" class="busy"><t-loading size="small"/></div>
      <template v-else-if="source">
        <p v-if="source.suggestion.too_large" role="alert">正文超过自动识别上限，请核对原件并手动填写。</p>
        <div v-if="(pending || doc.document_state==='review') && ready && !source.suggestion.too_large" class="hint">
          <strong>{{source.suggestion.conflict ? '日期冲突或格式无效，请人工核对' : '识别结果仅供参考，请核对 OA 正式文件'}}</strong>
          <p v-for="(text,i) in source.suggestion.evidence" :key="i">{{text}}</p>
          <p v-if="(flags & DATES) && !source.suggestion.evidence?.length">未找到明确的效期条款，请根据原件填写。</p>
        </div>
        <dl v-if="!pending && doc.document_state && ready" class="fields facts">
          <div><dt>发文字号</dt><dd>{{ info.number || '未登记' }}</dd></div>
          <div><dt>发文部门</dt><dd>{{ info.issuer || '未登记' }}</dd></div>
          <template v-if="flags & DATES">
            <div><dt>生效日期</dt><dd>{{ doc.effective_from || '未指定' }}</dd></div>
            <div><dt>有效至（含当日）</dt><dd>{{ doc.valid_through || (info.term==='long' ? '长期有效' : '未明确') }}</dd></div>
          </template>
          <div v-if="flags & VERSIONS"><dt>版本名称</dt><dd>{{ info.version }}</dd></div>
          <div v-if="doc.withdrawn_on"><dt>废止日</dt><dd>{{doc.withdrawn_on}}</dd></div>
        </dl>
        <div v-if="pending && ready" class="fields">
          <label>发文字号<t-input v-model="form.number" placeholder="未登记" maxlength="100"/></label>
          <label>发文部门<t-input v-model="form.issuer" placeholder="未登记" maxlength="100"/></label>
          <template v-if="flags & DATES">
            <label>生效日期<t-date-picker v-model="form.from" placeholder="未明确" clearable :popup-props="datePopup('from')" @change="calendar=''" /></label>
            <label ref="dateType">有效期类型<t-select v-model="form.term" placeholder="请选择"
              :options="[{label:'明确截止日期',value:'fixed'},{label:'长期有效',value:'long'},{label:'未明确',value:'unknown'}]"/></label>
            <label v-if="form.term==='fixed'" ref="endDate">有效至（含当日）<t-date-picker v-model="form.through" :popup-props="datePopup('through')" @change="calendar=''" /></label>
          </template>
          <template v-if="flags & VERSIONS">
            <label ref="versionName">版本名称<t-input v-model="form.version" placeholder="例如，2026 年修订版" maxlength="100" /></label>
            <label>拟替代的旧版
              <t-select v-model="form.previous" filterable clearable :options="modelOptions" placeholder="不替代，独立成文" @search="searchVersions" @change="comparing=false"/>
            </label>
          </template>
        </div>
        <p v-if="pending && flags & DATES && !form.from">生效日留空时，从通过之日起可检索，已过期的文件除外。</p>
        <p v-if="doc.document_state==='suggested' && (flags & REVIEW)">提交后将暂停展示这份存量文件，复核通过后再按效期开放。</p>
        <p v-if="pending && flags & REVIEW">复核人须为其他可编辑成员，上传人和提交人均不能自行通过。</p>
        <div v-if="pending && match && !form.previous" class="hint">
          可能是《{{match.title.replace(/\.[a-z0-9]+$/i,'')}}》的修订版
          <t-button variant="text" size="small" @click="form.previous=match.id">关联旧版</t-button>
        </div>
        <div v-if="form.previous" class="version">
          <span>{{pending || doc.document_state==='review' ? '拟替代' : '上一版'}} · {{ before?.title || previous?.title || '历史版本' }}</span>
          <t-button variant="outline" theme="default" size="small" @click="compare">{{comparing?'收起对比':'对比正文'}}</t-button>
        </div>
        <p v-if="next">后续版本 · {{next.title}} {{next.version}} · {{next.from}} 生效</p>
        <p v-if="comparing">按解析后的句段比较，顺序变化和重复次数请核对原件。</p>
        <div v-if="comparing" ref="comparisonPanel" class="compare">
          <section v-for="side in differences" :key="side.name"><strong>{{side.name}}</strong>
            <p v-if="!side.lines.length">无差异句段</p><p v-for="(line,i) in side.lines" :key="i">{{line}}</p>
          </section>
        </div>
        <details><summary>查看解析正文</summary><pre>{{source.text || '暂无解析文本'}}</pre></details>
        <details v-if="source.events?.length"><summary>操作记录</summary>
          <p v-for="(e,i) in source.events" :key="i">{{actionNames[e.action] || e.action}} · {{e.name}} · {{new Date(e.at).toLocaleString('zh-CN')}}</p>
        </details>
        <p v-if="doc.document_state==='review' && !doc.may_review">等待其他可编辑成员复核。</p>
        <label v-if="selectedAction" ref="reasonField">{{selectedAction==='withdraw'?'废止':'退回'}}原因
          <t-textarea v-model="form.comment" :maxlength="200" placeholder="填写处理原因，操作将留痕"/>
        </label>
      </template>
    </div>
    <template #footer>
      <p ref="errorMessage" class="error" v-if="error" role="alert">{{error}}</p>
      <div class="review-actions">
        <t-button theme="default" variant="outline" :disabled="busy" @click="selectedAction?selectedAction='':emit('close')">取消</t-button>
        <t-button v-if="selectedAction" theme="danger" :loading="busy" @click="submit(selectedAction)">确认{{ selectedAction==='withdraw'?'废止':'退回' }}</t-button>
        <template v-else-if="source && !loading">
          <t-button v-if="!doc.document_state && policy" :loading="busy" @click="submit('manage')">加入待确认</t-button>
          <t-button v-if="doc.document_state==='suggested'" theme="default" variant="text" :disabled="busy" @click="submit('ignore')">保留为普通文件</t-button>
          <t-button v-if="pending && ready" :loading="busy" @click="submit('confirm')">{{flags & REVIEW?'提交复核':'确认并应用'}}</t-button>
          <template v-if="doc.may_review">
            <t-button theme="danger" variant="text" :disabled="busy" @click="selectedAction='reject'">退回</t-button>
            <t-button :loading="busy" :disabled="!ready" @click="submit('approve')">复核通过</t-button>
          </template>
          <t-button v-if="manager && doc.document_state==='approved' && !doc.replaced_on" theme="danger" variant="outline" @click="selectedAction='withdraw'">废止</t-button>
        </template>
        <t-button v-else-if="!loading" @click="load">重新加载</t-button>
      </div>
    </template>
  </t-dialog>
</template>
<style scoped>
.review{position:relative}
@media print{.review.restricted{display:none}}
.review{display:grid;gap:var(--app-space-4);padding:var(--app-space-1) var(--app-space-2);color:var(--app-ink);font-size:var(--app-text-base);overflow-wrap:anywhere}
.heading,.version,.review-actions{display:flex;gap:var(--app-space-3);align-items:center;justify-content:space-between;flex-wrap:wrap}
.review-actions{justify-content:flex-end;gap:var(--app-space-2)}
.heading strong{font-size:var(--app-text-xl);font-weight:600;flex:1}
p{font-size:var(--app-text-md);color:var(--app-ink-2);margin:0;line-height:1.65}
.hint,.compare section{padding:var(--app-space-3) var(--app-space-4);border-radius:var(--app-radius-lg);background:var(--app-hover);font-size:var(--app-text-md)}
.hint strong,.compare strong{font-weight:500}
.hint p,.compare p,details p{margin-top:var(--app-space-2);color:var(--app-ink)}
.fields,.compare{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--app-space-4)}
label{display:grid;gap:var(--app-space-2);font-size:var(--app-text-md)}
.facts{margin:0;border-block:1px solid var(--app-line);padding-block:var(--app-space-4)}
.facts dt{font-size:var(--app-text-md);color:var(--app-ink-2)}
.facts dd{margin:var(--app-space-1) 0 0;color:var(--app-ink);font-variant-numeric:tabular-nums;font-weight:500}
label :deep(.t-date-picker){width:100%}
summary{cursor:pointer;font-weight:500}
pre{white-space:pre-wrap;font:inherit;line-height:1.8}
.error{color:var(--app-status-danger);margin:0 0 var(--app-space-2);text-align:left;overflow-wrap:anywhere}
.busy{margin:auto}
@media(max-width:560px){.fields,.compare{grid-template-columns:1fr}.review{padding-inline:0}.review-actions{gap:var(--app-space-1)}}
</style>
