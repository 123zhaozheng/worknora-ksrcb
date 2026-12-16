<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { documentStatus, type Controlled } from '@/views/knowledge/documentPolicy'
import DocumentNotices from './DocumentNotices.vue'
import StatusBadge from './StatusBadge.vue'
import { clearSourceHighlight, highlightSource, readerSource, sourceOffset, sourcePages, type MergedPage, type SourceChunk } from './readerSource'

type DocumentRow = { id: string; file_name?: string; title?: string; folder_path?: string; parse_status?: string }
const props = defineProps<{
  documents?: DocumentRow[]
  libraryName?: string
  details: {
    id: string; title: string; documentInfo?: Controlled & Record<string, string>; parse_status?: string; updated_at?: string
    md: SourceChunk[]; total: number; chunkLoading?: boolean; chunkLoadError?: string; detailLoadError?: boolean
  }
  page: number
  pageSize: number
  merged: MergedPage
  renderMarkdown: (text: string) => string
}>()
const emit = defineEmits<{ select: [document: DocumentRow]; page: [page: number] }>()
const info = computed(() => props.details.documentInfo ?? {})
const department = computed(() => info.value.responsible_department || info.value['责任部门'] || info.value.department)
const effectiveDate = computed(() => info.value.effective_from || info.value['生效日期'])
const versionLabel = computed(() => [
  info.value.document_version || info.value['版本'], info.value.document_number || info.value['文号'],
].filter(Boolean).join(' / '))
const status = computed(() => documentStatus(info.value))
const directory = computed(() => {
  const rows = [...(props.documents ?? [])].filter(row => row.parse_status !== 'draft')
  if (props.details.id && !rows.some(row => row.id === props.details.id)) rows.unshift(props.details)
  return rows
})
const paper = ref<HTMLElement>()
const headings = shallowRef<HTMLElement[]>([])
const selected = ref(0)
const sourceNotice = ref('')
let findPage: ReturnType<typeof sourcePages> | undefined
let observer: MutationObserver | undefined
function refreshHeadings() {
  if (!paper.value) return
  headings.value = Array.from(paper.value.querySelectorAll<HTMLElement>(':is(.md-content,.markdown-body) :is(h1,h2,h3)'))
}
function locate() {
  const target = readerSource.value
  const { details, page, pageSize, merged } = props
  if (!target || !paper.value) return
  if (details.detailLoadError) {
    readerSource.value = undefined
    return
  }
  if (target.id !== details.id || details.chunkLoading) return
  if (details.chunkLoadError) {
    sourceNotice.value = '引用所在页加载失败，请重新打开来源。'
  } else if (target.updatedAt !== details.updated_at || details.parse_status !== 'completed') {
    sourceNotice.value = '原文有变动，请重新提问。'
  } else {
    findPage ??= sourcePages(target.citation, pageSize, details.total)
    const next = findPage(page, details.md)
    if (next && next !== page) {
      sourceNotice.value = '正在定位引用…'
      emit('page', next)
      return
    }
    const position = sourceOffset(target, details.md, merged)
    const body = paper.value.querySelector<HTMLElement>('.md-content')
    if (position === undefined) {
      sourceNotice.value = '原文有变动或引用位置已失效，请重新提问。'
    } else {
      sourceNotice.value = '无法在当前阅读视图中定位引用句，请核对原文。'
      try {
        if (body && highlightSource(body, merged, position, target.citation.sentence, props.renderMarkdown)) sourceNotice.value = ''
      } catch {
        clearSourceHighlight()
      }
    }
  }
  readerSource.value = undefined
  findPage = undefined
}
function jump(index: number) {
  selected.value = index
  headings.value[index]?.scrollIntoView({ block: 'start' })
}
watch(() => props.details.id, () => {
  selected.value = 0
  findPage = undefined
  paper.value?.querySelector('.reading-scroll')?.scrollTo(0, 0)
}, { flush: 'post' })
watch(() => [props.details.id, props.details.updated_at, props.details.parse_status, props.details.detailLoadError,
  props.details.chunkLoading, props.page, props.merged], () => {
  clearSourceHighlight()
  sourceNotice.value = ''
  locate()
}, { flush: 'post' })
watch(readerSource, target => {
  if (!target || target.id !== props.details.id) return
  clearSourceHighlight()
  findPage = undefined
  locate()
}, { flush: 'post' })
onMounted(() => {
  if (!paper.value) return
  refreshHeadings()
  void nextTick(locate)
  observer = new MutationObserver(refreshHeadings)
  observer.observe(paper.value, { childList: true, subtree: true })
})
onBeforeUnmount(() => {
  observer?.disconnect()
  clearSourceHighlight()
})
</script>

<template>
  <div class="reader-layout" :class="{ 'has-outline': headings.length }">
    <nav class="directory" aria-label="文档目录">
      <h3>{{ libraryName || '文档目录' }}</h3>
      <template v-for="(row, index) in directory" :key="row.id">
        <p v-if="row.folder_path && row.folder_path !== directory[index-1]?.folder_path" :title="row.folder_path">
          {{ row.folder_path.split('/').slice(-2).join(' / ') }}
        </p>
        <button :aria-current="row.id === details.id ? 'page' : undefined" :title="row.file_name || row.title"
          @click="row.id !== details.id && $emit('select', row)">
          <KxzIcon name="file" size="15px" /> <span>{{ row.file_name || row.title }}</span>
        </button>
      </template>
    </nav>
    <section class="reading-body">
      <div v-if="details.id" class="facts">
        <span v-if="department">责任部门 <b>{{ department }}</b></span>
        <span v-if="effectiveDate">生效 <b>{{ effectiveDate }}</b></span>
        <DocumentNotices :id="details.id" reader :completed="details.parse_status === 'completed'" :updated-at="details.updated_at" />
        <span v-if="versionLabel">版本 / 文号 <code>{{ versionLabel }}</code></span>
        <span v-if="info.document_issuer">发文单位 <b>{{ info.document_issuer }}</b></span>
        <span v-if="info.valid_through">有效至 <b>{{ info.valid_through }}</b></span>
        <StatusBadge v-if="status" :label="status" />
        <span v-if="sourceNotice" role="status">{{ sourceNotice }}</span>
      </div>
      <div ref="paper" class="paper"><slot /></div>
    </section>
    <nav v-if="headings.length" class="outline" aria-label="本页大纲">
      <h3>本页大纲</h3>
      <button v-for="(heading, index) in headings" :key="index" :aria-current="selected === index ? 'location' : undefined"
        :style="{ paddingLeft: Number(heading.tagName[1]) * 8 + 'px' }" :title="heading.innerText" @click="jump(index)">
        <span>{{ heading.innerText }}</span>
      </button>
    </nav>
  </div>
</template>

<style scoped>
.reader-layout {
  display: grid;
  grid-template-columns: 240px minmax(0, 1fr);
  height: 100%;
  min-width: 0;
  font-size: var(--app-text-base);
  line-height: 1.55;
}
.reader-layout.has-outline { grid-template-columns: 240px minmax(0, 1fr) 192px; }
.reading-body { display: flex; flex-direction: column; min-width: 0; min-height: 0; }
.paper { position: relative; min-height: 0; flex: 1; }
nav {
  min-width: 0;
  overflow: auto;
  overscroll-behavior: contain;
  padding: 20px 12px;
  background: var(--kx-paper);
}
.directory { border-inline-end: 1px solid var(--app-line); }
.outline { border-inline-start: 1px solid var(--app-line); }
nav h3 {
  margin: 0 0 8px;
  padding: 4px 8px;
  font: 600 var(--app-text-base)/22px var(--kx-font);
  color: var(--app-ink);
  overflow-wrap: anywhere;
}
nav p {
  margin: 12px 8px 4px;
  font-size: var(--app-text-xs);
  color: var(--app-ink-2);
  overflow-wrap: anywhere;
}
nav button {
  position: relative;
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-height: 36px;
  padding: 8px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--app-ink-2);
  font: var(--app-text-sm)/20px var(--kx-font);
  transition: background var(--app-motion-instant) var(--kx-ease), color var(--app-motion-instant) var(--kx-ease);
  text-align: start;
  cursor: pointer;
}
nav button :deep(.t-icon) { flex: none; }
nav button span { min-width: 0; overflow-wrap: anywhere; }
.directory button[aria-current] { background: var(--kx-on); color: var(--kx-ink); font-weight: 600; }
.outline button[aria-current] { color: var(--kx-jade); font-weight: 600; }
.outline button[aria-current]::before {
  position: absolute;
  content: "";
  left: -4px;
  top: calc(50% - 10px);
  width: 2px;
  height: 20px;
  background: var(--kx-jade);
}
nav button:focus-visible { outline:2px solid var(--app-focus-border); outline-offset:-2px; }
@media (hover: hover) { nav button:hover { background: var(--app-hover); } }
/* An empty notices component may stay mounted for late governance updates. */
.facts:empty { display: none; }
.facts {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 16px;
  padding: 12px 24px;
  border-bottom: 1px solid var(--app-line);
  background: var(--app-surface);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 20px;
  max-height: 28%;
  overflow: auto;
  overflow-wrap: anywhere;
  overscroll-behavior: contain;
}
b,code { color: var(--app-ink); font-weight: 500; font-variant-numeric: tabular-nums; }
code { font-family: var(--app-font-family-mono); }
:global(::highlight(knowledge-source)) { background:var(--app-source-highlight-bg); color:var(--app-ink); }
@media(min-width:1251px) {
  .facts > span:not([role]) { flex: 1 1 282px; min-width: 0; }
  .facts :deep(.status-badge) { flex: 0 0 100px; }
}
@media(max-width:1180px) {
  .reader-layout.has-outline { grid-template-columns: 220px minmax(0,1fr); }
  .reader-layout { grid-template-columns: 220px minmax(0,1fr); }
  .outline { display:none; }
}
@media(max-width:860px) {
  .reader-layout,.reader-layout.has-outline { grid-template-columns: minmax(0,1fr); }
  .directory { display:none; }
  .facts { padding:8px;column-gap:8px; }
}
@media print {
  .reader-layout,.reader-layout.has-outline {display:block;height:auto}
  .facts{max-height:none}
}
</style>
