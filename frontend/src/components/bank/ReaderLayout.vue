<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { bankDate, documentStatus, type Controlled } from '@/views/knowledge/documentPolicy'
import ClassificationBadge from './ClassificationBadge.vue'
import StatusBadge from './StatusBadge.vue'
import { highlightSource, readerSource } from './readerSource'
import { reviewDates } from './reviewDates'

type DocumentRow = { id: string; file_name?: string; title?: string; folder_path?: string; parse_status?: string }
const props = defineProps<{
  documents?: DocumentRow[]
  libraryName?: string
  details: { id: string; title: string; documentInfo?: Controlled & Record<string, string>; chunkLoading?: boolean }
}>()
defineEmits<{ select: [document: DocumentRow] }>()
const info = computed(() => props.details.documentInfo ?? {})
const status = computed(() => documentStatus(info.value))
const review = computed(() => reviewDates(info.value))
const overdue = computed(() => !!review.value.next && review.value.next < bankDate())
const directory = computed(() => {
  const rows = [...(props.documents ?? [])].filter(row => row.parse_status !== 'draft')
  if (props.details.id && !rows.some(row => row.id === props.details.id)) rows.unshift(props.details)
  return rows
})
const paper = ref<HTMLElement>()
const headings = shallowRef<HTMLElement[]>([])
const selected = ref(0)
const targetMissed = ref(false)
let observer: MutationObserver | undefined
function refresh() {
  if (!paper.value) return
  headings.value = Array.from(paper.value.querySelectorAll<HTMLElement>(':is(.md-content,.markdown-body) :is(h1,h2,h3)'))
  const target = readerSource.value
  if (!target || target.id !== props.details.id || props.details.chunkLoading) return
  const body = paper.value.querySelector<HTMLElement>('.md-content')
  if (!body) return
  targetMissed.value = !highlightSource(body, target.sentence)
  if (!targetMissed.value) readerSource.value = undefined
}
function jump(index: number) {
  selected.value = index
  headings.value[index]?.scrollIntoView({ block: 'start' })
}
watch(() => props.details.id, () => {
  selected.value = 0
  targetMissed.value = false
  paper.value?.querySelector('.reading-scroll')?.scrollTo(0, 0)
  CSS.highlights?.delete('knowledge-source')
}, { flush: 'post' })
onMounted(() => {
  refresh()
  observer = new MutationObserver(refresh)
  observer.observe(paper.value!, { childList: true, subtree: true })
})
onBeforeUnmount(() => {
  observer?.disconnect()
  CSS.highlights?.delete('knowledge-source')
})
</script>

<template>
  <div class="reader-layout">
    <nav class="directory" aria-label="文档目录">
      <h3>{{ libraryName || '文档目录' }}</h3>
      <template v-for="(row, index) in directory" :key="row.id">
        <p v-if="row.folder_path && row.folder_path !== directory[index-1]?.folder_path" :title="row.folder_path">
          {{ row.folder_path.split('/').slice(-2).join(' / ') }}
        </p>
        <button :aria-current="row.id === details.id ? 'page' : undefined" :title="row.file_name || row.title"
          @click="row.id !== details.id && $emit('select', row)">
          <t-icon name="file" size="14px" /> <span>{{ row.file_name || row.title }}</span>
        </button>
      </template>
    </nav>
    <section class="reading-body">
      <div v-if="details.id" class="facts">
        <span>责任部门 <b>{{ info.responsible_department || info['责任部门'] || info.department || '未标注' }}</b></span>
        <span>生效 <b>{{ info.effective_from || info['生效日期'] || '—' }}</b></span>
        <span>上次复核 <b>{{ review.last || '—' }}</b></span>
        <span>下次复核 <b>{{ review.next || '—' }}</b></span>
        <span>密级 <ClassificationBadge :source="info" /></span>
        <span>版本 / 文号 <code>{{ [info.document_version || info['版本'], info.document_number || info['文号']].filter(Boolean).join(' / ') || '—' }}</code></span>
        <span v-if="info.document_issuer">发文单位 <b>{{ info.document_issuer }}</b></span>
        <span v-if="info.valid_through">有效至 <b>{{ info.valid_through }}</b></span>
        <StatusBadge v-if="status && !(overdue && status === '现行有效')" :label="status" />
        <StatusBadge v-if="overdue && status !== '待复核'" label="待复核" />
        <span v-if="targetMissed" role="status">原文有变动，未找到引用句。</span>
      </div>
      <div ref="paper" class="paper" :class="{ script: /话术/.test(details.title) }"><slot /></div>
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
.reader-layout,.reading-body{display:flex;min-width:0;height:100%;font-size:var(--app-text-base);line-height:1.65}
.reading-body{flex:1;flex-direction:column}
.paper{position:relative;min-height:0;flex:1}
.script :deep(.reading-paper){padding:var(--app-space-5);border-radius:var(--app-radius-xl);border:1px solid var(--app-line);background:var(--app-surface)}
nav{width:240px;box-sizing:border-box;overflow:auto;padding:var(--app-space-3);background:var(--app-surface);border-right:1px solid var(--app-line)}
.outline{width:220px;background:var(--app-bg);border-left:1px solid var(--app-line);border-right:0}
h3,p{margin:var(--app-space-2);overflow-wrap:anywhere;font-size:var(--app-text-sm);color:var(--app-ink-2)}
button{display:flex;gap:var(--app-space-2);align-items:center;width:100%;min-height:34px;padding-inline:var(--app-space-2);font:inherit;color:inherit;background:transparent;border:0;border-radius:var(--app-radius-md);cursor:pointer;text-align:left}
button span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
button:hover{background:var(--app-hover)}
button[aria-current]{background:var(--app-selected);font-weight:500}
.facts{display:flex;flex-wrap:wrap;align-items:center;gap:var(--app-space-1) var(--app-space-4);padding:var(--app-space-2) var(--app-space-4);border-bottom:1px solid var(--app-line);font-size:var(--app-text-sm);color:var(--app-ink-2);max-height:28%;overflow:auto;overflow-wrap:anywhere}
b,code{color:var(--app-ink);font-weight:500;font-variant-numeric:tabular-nums}
code{font-family:var(--app-font-family-mono)}
::highlight(knowledge-source){background:var(--app-source-highlight-bg);color:var(--app-ink)}
@media(max-width:1150px){.outline{display:none}}
@media(max-width:900px){.directory{display:none}.facts{padding:var(--app-space-2);column-gap:var(--app-space-2)}}
</style>
