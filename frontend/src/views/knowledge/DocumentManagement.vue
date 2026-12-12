<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { bankSpace, type DocumentPage, type ManagedFile } from '@/api/bankSpace'
import { describePolicy, documentStatus, features } from './documentPolicy'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import DocumentOptions from './DocumentOptions.vue'
import DocumentReview from './DocumentReview.vue'

const props = defineProps<{ kbId:string; manager:boolean; initialFilter?:string }>()
const emit = defineEmits<{ changed: [] }>()
const results = ref<DocumentPage>()
const loading = ref(true), failed = ref(false), filter = ref('all'), q = ref(''), day = ref(''), page = ref(1)
const editing = ref(false), draft = ref(0), scan = ref(false), saving = ref(false), error = ref('')
const selected = ref<ManagedFile>()
const calendarOpen = ref(false)
const errorMessage = ref<HTMLElement>()
watch(error, text => {
  if (text) errorMessage.value?.scrollIntoView({ block: 'nearest' })
}, { flush: 'post' })
const filters = [
  {value:'all',label:'全部受管文档'}, {value:'pending',label:'待确认'}, {value:'review',label:'待复核'},
  {value:'current',label:'按日期查有效版本'}, {value:'expiring',label:'30 天内到期'}, {value:'ordinary',label:'普通文件'},
]
watch(() => props.initialFilter, key => {
  if (key && filters.some(f => f.value === key)) filter.value = key
}, {immediate:true})
const enabled = computed(() => features.filter(f => (results.value?.policy ?? 0) & f.bit).map(f=>f.label).join('、'))
let request: AbortController | undefined
let timer: ReturnType<typeof setTimeout>
let refresh: ReturnType<typeof setTimeout>
let retries = 0
function hint(file:ManagedFile) {
  const s = file.suggestion
  if (!s || !(Number(file.document_features) & 1)) return ''
  if (s.too_large || s.conflict) return '日期需人工核对'
  if (s.through) return '识别到 ' + s.through + ' 到期'
  if (s.long_term) return '识别到长期有效'
  if (s.from) return '识别到 ' + s.from + ' 生效'
  return '未识别到明确日期'
}
async function load() {
  clearTimeout(refresh)
  request?.abort()
  const call = request = new AbortController()
  failed.value = false
  loading.value = true
  try {
    const data = await bankSpace.documents(props.kbId, { page:page.value, filter:filter.value, q:q.value, day:filter.value==='current'?day.value:'' }, call.signal)
    if (call.signal.aborted) return
    results.value = data
    const scanning = data.items.some(d => ['pending','suggested'].includes(d.document_state || '') && d.parse_status === 'completed' && !d.suggestion)
    if (!scanning) retries = 0
    else if (retries++ < 5) refresh = setTimeout(load, 2500)
    if (page.value > 1 && !data.items.length) page.value--
  } catch { if (!call.signal.aborted) failed.value = true }
  finally { if (!call.signal.aborted) loading.value = false }
}
watch([filter, day, page], load, {immediate:true})
watch([filter,day], () => { page.value=1; calendarOpen.value=false })
watch(q, () => { clearTimeout(timer); timer=setTimeout(()=>{ if (page.value===1) void load(); else page.value=1 },240) })
onBeforeUnmount(()=>{ request?.abort();clearTimeout(timer);clearTimeout(refresh) })
function configure() {
  draft.value = results.value?.policy ?? 0
  error.value = ''
  scan.value = false
  editing.value = true
}
function changed() {
  retries=0
  selected.value = undefined
  emit('changed')
  void load()
}
async function save() {
  if (saving.value || !results.value) return
  saving.value = true
  error.value = ''
  try {
    const { queued } = await bankSpace.changePolicy(props.kbId,{policy:draft.value,expected:results.value.policy,scan:!!draft.value && scan.value})
    editing.value = false
    MessagePlugin.success(queued ? '已保存，'+queued+' 份存量文件待确认' : '文档管理设置已保存')
    if (queued) { q.value='';filter.value='pending';page.value=1 }
    changed()
  } catch(e:any) { error.value=e?.error?.message || e?.message || '保存失败，请刷新后重试。' }
  finally { saving.value=false }
}
</script>

<template>
  <section class="management" aria-label="文档管理">
    <div v-if="failed" class="notice" role="alert">无法加载文档管理信息。<t-button variant="outline" @click="load">重试</t-button></div>
    <template v-else-if="results">
      <header class="policy-head">
        <div>
          <h3>{{ enabled || '暂未开启高级功能' }}</h3>
          <p>{{ enabled ? describePolicy(results.policy) : '按需开启有效期、版本管理或入库复核。已管理的文档保留原有规则。' }}</p>
        </div>
        <t-button v-if="manager" :variant="enabled ? 'outline' : 'base'" :theme="enabled ? 'default' : 'primary'" @click="configure">
          <template #icon><t-icon name="setting"/></template>{{ enabled ? '管理设置' : '开启高级功能' }}
        </t-button>
      </header>
      <div class="toolbar">
        <t-select v-model="filter" aria-label="文档状态" :options="filters" />
        <t-date-picker v-if="filter==='current'" v-model="day" clearable placeholder="今天"
          :popup-props="{ visible: calendarOpen, onVisibleChange: (visible: boolean) => calendarOpen = visible }"
          @change="calendarOpen=false" @keydown.esc="calendarOpen=false" />
        <t-input v-model="q" clearable aria-label="搜索文档名称" placeholder="搜索文档名称">
          <template #prefix-icon><t-icon name="search"/></template>
        </t-input>
        <t-tooltip content="刷新" placement="top">
          <t-button theme="default" variant="text" shape="square" aria-label="刷新" @click="load"><t-icon name="refresh" /></t-button>
        </t-tooltip>
        <small v-if="results.total" class="total">共 {{results.total}} 份</small>
      </div>
      <p v-if="filter==='current' && day && day!==results.today">显示 {{day}} 有效的已确认文档，右侧状态为今日状态。</p>
      <div v-if="!results.items.length" class="notice" role="status">
        <t-icon name="file-search" size="28px"/>
        {{ loading ? '正在读取…' : filter==='ordinary' ? '没有可加入管理的普通文件' : filter==='all' && !q ? '暂无受管文档' : '没有符合条件的文档' }}
        <p v-if="enabled && filter==='all' && !q">上传文件时应用规则，或从普通文件中选择已有资料。</p>
        <t-button v-if="filter==='all' && enabled && !q" theme="default" variant="outline" @click="filter='ordinary'">选择已有文件</t-button>
      </div>
      <div v-else class="records" :aria-busy="loading">
        <button v-for="file in results.items" :key="file.id" type="button" @click="selected=file">
          <t-icon name="file" size="18px" />
          <div class="file-name"><strong>{{ file.title }}</strong>
            <small>{{ [file.details.issuer || file.suggestion?.issuer, file.details.number || file.suggestion?.number, file.details.version || file.suggestion?.version].filter(Boolean).join(' · ') || (file.document_state==='suggested' ? '存量文件 · 确认前保留原可见范围' : '') }}</small>
          </div>
          <div class="term">
            <span v-if="hint(file) && !file.details.term">{{hint(file)}}</span>
            <span v-else>{{ file.effective_from ? file.effective_from+' 起' : '—' }}</span>
            <small v-if="file.withdrawn_on">{{file.withdrawn_on}} 废止</small>
            <small v-else-if="file.replaced_on">{{file.replaced_on}} 被替代</small>
            <small v-else-if="file.valid_through">{{file.valid_through}} 到期</small>
            <small v-else-if="file.details.term">{{file.details.term==='long'?'长期有效':'有效期未明确'}}</small>
          </div>
          <span class="state"><StatusBadge :label="file.parse_status==='completed' ? documentStatus(file,results.today) || '普通文件' : file.parse_status==='failed' ? '解析失败' : '未完成解析'" /></span>
          <t-icon name="chevron-right" />
        </button>
      </div>
      <t-pagination v-if="results.total>25" v-model:current="page" :total="results.total" :page-size="25" :show-page-size="false" size="small" />
      <DocumentReview v-if="selected" :kb-id="kbId" :file="selected" :policy="results.policy" :today="results.today" :manager="manager"
        @close="selected=undefined" @changed="changed"/>
      <t-dialog attach="body" placement="center" :visible="editing" destroy-on-close header="文档管理设置" width="min(536px,95vw)" :close-on-overlay-click="false"
        :confirm-btn="{content:'保存设置',loading:saving}" @close="!saving && (editing=false)" @confirm="save">
        <div class="edit-policy">
          <DocumentOptions v-model="draft" />
          <template v-if="draft">
            <t-checkbox v-model="scan">同时扫描现有文件</t-checkbox>
            <p>{{ scan ? '尚未管理的文件进入待确认列表，确认前保持原有可见范围。' : '只应用于新上传的文件，已有版本和待办保持不变。' }}</p>
          </template>
          <p v-else>关闭只影响新上传的文件。历史版本、已设定的效期和待复核记录都会保留。</p>
          <p v-if="error" ref="errorMessage" class="error" role="alert">{{error}}</p>
        </div>
      </t-dialog>
    </template>
    <div v-else class="notice"><t-loading size="small"/></div>
  </section>
</template>

<style scoped>
.management{flex:1;min-height:0;overflow:auto;padding-bottom:var(--app-space-8);color:var(--app-ink)}
.policy-head,.toolbar,.records button,.state{display:flex;gap:var(--app-space-3);align-items:center}
.policy-head{justify-content:space-between;background:var(--app-bg);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);padding:var(--app-space-4) var(--app-space-5);flex-wrap:wrap}
.policy-head :deep(.t-button--theme-primary) { color:var(--app-surface) }
h3{font-size:var(--app-text-lg);font-weight:600;margin:0}
p,small{display:block;color:var(--app-ink-2);font-size:var(--app-text-md);margin:var(--app-space-1) 0 0;line-height:1.6}
.toolbar{margin:var(--app-space-5) 0 var(--app-space-3);flex-wrap:wrap;gap:var(--app-space-2)}
.toolbar>:first-child{width:180px}
.total{margin:0 0 0 auto;font-variant-numeric:tabular-nums}
.toolbar :deep(.t-input__wrap){max-width:238px}
.records button{width:100%;font:inherit;color:inherit;text-align:left;border:0;border-top:1px solid var(--app-line);padding:var(--app-space-3);background:transparent;cursor:pointer}
.records button:hover{background:var(--app-hover)}
.file-name{flex:1;min-width:0;overflow-wrap:anywhere}
.file-name strong{font-size:var(--app-text-base);font-weight:500}
.term{width:190px;font-size:var(--app-text-md);font-variant-numeric:tabular-nums}
.state{font-size:var(--app-text-md);min-width:84px;gap:var(--app-space-2)}
.notice{display:flex;flex-direction:column;align-items:center;text-align:center;gap:var(--app-space-3);padding:var(--app-space-10) 0;color:var(--app-ink-2)}
.edit-policy{padding:var(--app-space-2) var(--app-space-1)}
.edit-policy :deep(.t-checkbox){margin-top:var(--app-space-4)}
.error{color:var(--app-status-danger)}
@container kb-page (max-width: 670px) {
  .term, .records button > .t-icon:first-child { display:none }
  .records button { padding-inline:0; gap:var(--app-space-2) }
  .state { min-width:auto }
  .policy-head { padding:var(--app-space-3) }
  .toolbar > :first-child { width:min(45%, 160px) }
  .toolbar :deep(.t-input__wrap) { max-width:100%; flex:1; min-width:120px }
  .toolbar :deep(.t-button) { width:44px; height:44px }
}
@container kb-page (max-width: 330px) {
  .toolbar > :first-child { width:100% }
}
</style>
