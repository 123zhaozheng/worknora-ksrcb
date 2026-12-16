<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { bankSpace, type DocumentPage, type ManagedFile, type MyAccess } from '@/api/bankSpace'
import { provideNotices } from '@/components/bank/documentNotices'
import DocumentNotices from '@/components/bank/DocumentNotices.vue'
import { governanceSaved } from '@/api/bankGovernance'
import { useUIStore } from '@/stores/ui'
import { policySummary, documentStatus, features } from './documentPolicy'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import DocumentReview from './DocumentReview.vue'

const props = defineProps<{ kbId:string; manager:boolean; initialFilter?:string; access?:MyAccess | null }>()
const emit = defineEmits<{ changed: [] }>()
const uiStore = useUIStore()
const results = ref<DocumentPage>()
const notices = provideNotices(() => props.kbId, () => props.access, () => results.value?.items ?? [])
const loading = ref(true), failed = ref(false), filter = ref('all'), q = ref(''), day = ref(''), page = ref(1)
const selected = ref<ManagedFile>()
const calendarOpen = ref(false)
const filters = [
  {value:'all',label:'全部受管文档'}, {value:'pending',label:'待确认'}, {value:'review',label:'待复核'},
  {value:'current',label:'按日期查有效版本'}, {value:'expiring',label:'30 天内到期'}, {value:'ordinary',label:'普通文件'},
]
watch(() => props.initialFilter, key => {
  if (key && filters.some(f => f.value === key)) filter.value = key
}, {immediate:true})
const enabled = computed(() => features.filter(f => (results.value?.policy ?? 0) & f.bit).map(f=>f.label).join('、'))
// The ordinary-file filter remains available even with no managed records.
const noRulesOrRecords = computed(() => !loading.value && !enabled.value &&
  results.value?.total === 0 && results.value.items.length === 0 && filter.value === 'all' && !q.value)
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
const refreshKey = ref(0)
watch(governanceSaved, change => {
  if (!change || change.kbId !== props.kbId || !props.manager) return
  governanceSaved.value = undefined
  retries = 0
  if (change.queued) {
    q.value = ''
    clearTimeout(timer)
    filter.value = 'pending'
    page.value = 1
  }
  refreshKey.value++
}, { immediate: true })
watch([filter,day], () => { page.value=1; calendarOpen.value=false })
watch([filter, day, page, refreshKey], load, {immediate:true})
watch(q, () => { clearTimeout(timer); timer=setTimeout(()=>{ if (page.value===1) void load(); else page.value=1 },240) }, {flush:'sync'})
onBeforeUnmount(()=>{ request?.abort();clearTimeout(timer);clearTimeout(refresh) })
function configure() {
  if (props.manager) uiStore.openKBSettings(props.kbId, 'governance')
}
function changed() {
  retries=0
  selected.value = undefined
  emit('changed')
  void load()
}
</script>

<template>
  <section class="management" aria-label="文档管理">
    <div v-if="failed" class="notice" role="alert">无法加载文档管理信息。<t-button variant="outline" @click="load">重试</t-button></div>
    <template v-else-if="results">
      <header v-if="!noRulesOrRecords" class="policy-head">
        <KxzIcon name="secured" size="22px" aria-hidden="true" />
        <div class="policy-facts">
          <h3>{{ enabled || '暂未开启入库规则' }}</h3>
          <p>{{ enabled ? policySummary(results.policy).scope : '按需开启有效期、版本管理或入库复核。已管理的文档保留原有规则。' }}</p>
        </div>
        <t-button v-if="manager && access?.can_govern" variant="outline" theme="default" @click="configure">
          <template #icon><KxzIcon name="setting"/></template>管理设置
        </t-button>
      </header>
      <div class="toolbar">
        <t-select v-model="filter" aria-label="文档状态" :options="filters" />
        <t-date-picker v-if="filter==='current'" v-model="day" clearable placeholder="今天"
          :popup-props="{ visible: calendarOpen, onVisibleChange: (visible: boolean) => calendarOpen = visible }"
          @change="calendarOpen=false" @keydown.esc="calendarOpen=false" />
        <t-input v-model="q" clearable aria-label="搜索文档名称" placeholder="搜索文档名称">
          <template #prefix-icon><KxzIcon name="search"/></template>
        </t-input>
        <t-tooltip content="刷新" placement="top">
          <t-button theme="default" variant="text" shape="square" aria-label="刷新" @click="load"><KxzIcon name="refresh" /></t-button>
        </t-tooltip>
        <small v-if="results.total" class="total">共 {{results.total}} 份</small>
      </div>
      <p v-if="filter==='current' && day && day!==results.today">显示 {{day}} 有效的已确认文档，右侧状态为今日状态。</p>
      <div v-if="noRulesOrRecords" class="notice" role="status">
        <KxzIcon name="file-setting" size="32px" aria-hidden="true" />
        <h3>暂未开启入库规则</h3>
        <p>开启后，可按有效期、版本或复核状态管理文档。</p>
        <t-button v-if="manager && access?.can_govern" theme="primary" @click="configure">管理设置</t-button>
      </div>
      <div v-else-if="!results.items.length" class="notice" role="status">
        <KxzIcon name="file-search" size="28px"/>
        {{ loading ? '正在读取…' : filter==='ordinary' ? '没有可加入管理的普通文件' : filter==='all' && !q ? '暂无受管文档' : '没有符合条件的文档' }}
        <p v-if="enabled && filter==='all' && !q">上传文件时应用规则，或从普通文件中选择已有资料。</p>
        <t-button v-if="filter==='all' && enabled && !q" theme="default" variant="outline" @click="filter='ordinary'">选择已有文件</t-button>
      </div>
      <div v-else class="records" :aria-busy="loading">
        <div class="record-head" aria-hidden="true">
          <span></span><span>文档名称</span><span class="term">有效期</span><span>今日状态</span><span></span>
        </div>
        <button v-for="file in results.items" :key="file.id" type="button" @click="selected=file">
          <KxzIcon name="file" size="18px" />
          <div class="file-name"><strong>{{ file.title }}</strong>
            <DocumentNotices :id="file.id" />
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
          <KxzIcon name="chevron-right" size="16px" />
        </button>
      </div>
      <button v-if="notices.failed.value" type="button" @click="notices.refresh()">治理提示加载失败，重试</button>
      <t-pagination v-if="results.total>25" v-model:current="page" :total="results.total" :page-size="25" :show-page-size="false" size="small" />
      <DocumentReview v-if="selected" :kb-id="kbId" :file="selected" :policy="results.policy" :today="results.today" :manager="manager" :access="access"
        @close="selected=undefined" @changed="changed"/>
    </template>
    <div v-else class="notice"><t-loading size="small"/></div>
  </section>
</template>

<style scoped>
.management{flex:1;min-height:0;overflow:auto;padding-bottom:var(--app-space-8);color:var(--app-ink)}
.policy-head,.toolbar,.state { display:flex; gap:12px; align-items:center; }
.policy-head { min-height:69px; box-sizing:border-box; border-bottom:1px solid var(--kx-line); padding:12px 16px; flex-wrap:wrap; }
.policy-facts { display:flex; align-items:baseline; gap:4px 12px; flex:1 1 240px; flex-wrap:wrap; }
h3 { font:600 var(--app-text-base)/22px var(--kx-font); margin:0; }
p,small { display:block; color:var(--kx-sub); font:var(--app-text-sm)/20px var(--kx-font); margin:0; }
.management > p { margin-top:8px; }
.toolbar { margin:16px 0 12px; flex-wrap:wrap; gap:8px; }
.toolbar > :first-child { width:180px; }
.toolbar > :deep(.t-date-picker) { width:148px; }
.toolbar > :deep(.t-input__wrap) { width:232px; }
.management :deep(.t-button), .toolbar :deep(.t-input) { min-height:36px; border-radius:var(--app-radius-lg); }
.total { margin:0 0 0 auto; font-variant-numeric:tabular-nums; }
.records button,.record-head {
  display:grid;
  grid-template-columns:20px minmax(0,1fr) 190px 100px 20px;
  align-items:center;
  gap:12px;
  padding-inline:16px;
}
.record-head { min-height:40px; color:var(--kx-sub); background:var(--kx-side); font:500 var(--app-text-sm)/20px var(--kx-font); }
.records button { min-height:64px; width:100%; font:inherit; color:inherit; text-align:left; border:0; border-bottom:1px solid var(--kx-line); padding-block:8px; background:transparent; cursor:pointer; }
.records button:hover { background:var(--kx-hover); }
.file-name { min-width:0; overflow-wrap:anywhere; }
.file-name strong { font:600 var(--app-text-label)/24px var(--kx-font); }
.file-name small { margin-top:2px; }
.term,.state { font:var(--app-text-sm)/20px var(--kx-font); font-variant-numeric:tabular-nums; }
.notice { display:flex; flex-direction:column; align-items:center; text-align:center; gap:12px; padding:40px 0; color:var(--kx-sub); }
@container kb-page (max-width:670px) {
  .term, .records button > :first-child, .record-head > :first-child { display:none; }
  .records button,.record-head { grid-template-columns:minmax(0,1fr) 88px 16px; padding-inline:0; gap:8px; }
  .policy-head { padding:12px; }
  .toolbar > :first-child { width:min(45%,160px); }
  .toolbar > :deep(.t-input__wrap) { max-width:100%; flex:1; min-width:120px; }
  .toolbar :deep(.t-button) { width:44px; height:44px; }
}
@container kb-page (max-width:330px) {
  .toolbar > :first-child { width:100%; }
}
</style>
