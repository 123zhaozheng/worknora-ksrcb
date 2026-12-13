import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { DOMParser } from '@xmldom/xmldom'
import { marked } from 'marked'
import { reactive, shallowRef } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import { normalizeSpuriousTablePrefixes } from '../../utils/markdownTableNormalize.ts'
import { clearSourceHighlight, joinAtOverlap, renderedSpan, sourceOffset, sourcePages, type ReaderSource, type SourceChunk } from './readerSource.ts'

const sentence = '当日完成。'
const chunk: SourceChunk = {
  id: 'second', knowledge_id: 'doc', knowledge_base_id: 'kb', chunk_index: 25, content_revision: 3,
  is_enabled: true, index_status: 'ready', start_at: 120, content: `🌱${sentence}${sentence}`,
}
const source: ReaderSource = {
  id: 'doc', kbId: 'kb', updatedAt: '2026-01-01T00:00:00Z',
  citation: { document_id: 'doc', chunk_id: chunk.id, chunk_index: 25, revision: 3, start: 126, end: 131, sentence },
}
const previous = { ...chunk, id: 'first', chunk_index: 0, start_at: 0, content: sentence }

function reader(context: TestContext) {
  const readerSource = shallowRef<ReaderSource>(source)
  const details = reactive({
    id: source.id, title: '示例', parse_status: 'completed', updated_at: source.updatedAt,
    md: [previous], total: 26, chunkLoading: true, chunkLoadError: '',
  })
  const merged = { markdown: previous.content, offsets: new Map([[previous.id, 0]]) }
  const requested: number[] = []
  const positions: number[] = []
  const { vm } = fixture(context).component(new URL('./ReaderLayout.vue', import.meta.url), {
    '@/views/knowledge/documentPolicy': { documentStatus: () => '' },
    './readerSource': {
      readerSource, sourceOffset, sourcePages, clearSourceHighlight,
      highlightSource: (_root: unknown, _merged: unknown, offset: number) => { positions.push(offset); return true },
    },
  }, {
    details, page: 1, pageSize: 25, merged, renderMarkdown: renderText,
    onPage: (page: number) => { requested.push(page); details.chunkLoading = true },
  })
  vm.paper = { querySelector: () => ({}) }
  return { readerSource, details, merged, vm, requested, positions }
}

function renderText(markdown: string) {
  const html = marked.parse(normalizeSpuriousTablePrefixes(markdown), { async: false, breaks: true, gfm: true })
  const body = new DOMParser().parseFromString(`<body>${html}</body>`, 'text/html').documentElement!
  return body.textContent ?? ''
}

test('跨页时第一页同句不能消耗引用，按目标块复核第二页', () => {
  const page = sourcePages(source.citation, 25, 26)
  assert.equal(page(1, [previous, { ...previous, chunk_index: 24 }]), 2)
  assert.equal(page(2, [chunk]), 2)
  assert.equal(sourceOffset(source, [previous], { markdown: sentence, offsets: new Map([[previous.id, 0]]) }), undefined)
  assert.equal(sourceOffset(source, [chunk], { markdown: chunk.content, offsets: new Map([[chunk.id, 0]]) }), 7)
})

test('重复长句按已核实的字符重叠量合并，保留后一个独立句子', () => {
  const repeated = '业务办理结束后请核对记录并及时归档。'
  const next = repeated.repeat(2)
  assert.equal(joinAtOverlap(next, next, repeated.length), repeated.repeat(3))
  assert.equal(joinAtOverlap(next, next, 0), undefined)
  assert.equal(joinAtOverlap(next, '其他内容', 2), undefined)
  assert.equal(joinAtOverlap('例𠮷', '𠮷字', 1), '例𠮷字')
})

test('同页新引用会重新核对，版本变化无需等待翻页', async context => {
  const { details, merged, positions, readerSource, vm } = reader(context)
  details.md = [chunk]
  merged.markdown = chunk.content
  merged.offsets.set(chunk.id, 0)
  details.chunkLoading = false
  await flush()
  readerSource.value = { ...source }
  await flush()
  assert.deepEqual(positions, [7, 7])
  details.updated_at = '2026-02-01T00:00:00Z'
  await flush()
  readerSource.value = { ...source }
  await flush()
  assert.match(vm.sourceNotice, /原文有变动/)
  assert.deepEqual(positions, [7, 7])
})

test('阅读器等目标页加载后才高亮，翻页时保留来源且只消费一次', async context => {
  const { details, merged, requested, positions, readerSource, vm } = reader(context)
  details.chunkLoading = false
  await flush()
  assert.deepEqual(requested, [2])
  assert.deepEqual(positions, [])
  assert.equal(readerSource.value, source)
  details.md = [chunk]
  merged.markdown = chunk.content
  merged.offsets.set(chunk.id, 0)
  details.chunkLoading = false
  await flush()
  assert.deepEqual(positions, [7])
  assert.equal(readerSource.value, undefined)
  assert.equal(vm.sourceNotice, '')
  details.chunkLoading = true
  await flush()
  details.chunkLoading = false
  await flush()
  assert.deepEqual(positions, [7])
})

test('阅读器检测到文档已变动时提示并清除待定位内容', async context => {
  const { details, requested, positions, readerSource, vm } = reader(context)
  details.updated_at = '2026-01-02T00:00:00Z'
  details.chunkLoading = false
  await flush()
  assert.deepEqual(requested, [])
  assert.deepEqual(positions, [])
  assert.match(vm.sourceNotice, /原文有变动/)
  assert.equal(readerSource.value, undefined)
})

test('目标页加载失败不会在旧页面降级匹配', async context => {
  const { details, positions, readerSource, vm } = reader(context)
  details.chunkLoading = false
  await flush()
  details.chunkLoadError = 'failed'
  details.chunkLoading = false
  await flush()
  assert.deepEqual(positions, [])
  assert.match(vm.sourceNotice, /加载失败/)
  assert.equal(readerSource.value, undefined)
})

test('块序号不连续时缩小页码范围，缺失块不会反复翻页', () => {
  const citation = { ...source.citation, chunk_index: 50 }
  const page = sourcePages(citation, 25, 67)
  assert.equal(page(1, [previous, { ...previous, chunk_index: 24 }]), 3)
  assert.equal(page(3, [{ ...previous, chunk_index: 51 }]), 2)
  assert.equal(page(2, [{ ...previous, chunk_index: 49 }]), undefined)
  assert.equal(sourcePages(citation, 25, 1)(1, [{ ...chunk, chunk_index: 50 }]), 1)
})

test('按 Go 字符位置核对同块重复句，再映射到合并页的 UTF-16 位置', () => {
  const prefix = `${sentence}\n\n`
  const markdown = prefix + chunk.content
  const merged = { markdown, offsets: new Map([[previous.id, 0], [chunk.id, prefix.length]]) }
  const position = sourceOffset(source, [previous, chunk], merged)
  assert.equal(position, markdown.lastIndexOf(sentence))
  const content = renderText(markdown)
  const span = renderedSpan(markdown, position, sentence, content, renderText)
  assert.equal(span?.start, content.lastIndexOf(sentence))
  assert.equal(content.slice(span?.start, span?.end), sentence)
})

test('块、文档、知识库、版本、可用性或字符范围不符时拒绝同句替代', () => {
  const merged = { markdown: chunk.content, offsets: new Map([[chunk.id, 0]]) }
  for (const change of [
    { id: 'other' }, { knowledge_id: 'other' }, { knowledge_base_id: 'other' }, { chunk_index: 24 },
    { content_revision: 4 }, { is_enabled: false }, { index_status: 'processing' }, { start_at: 119 },
    { content: `🌱${sentence}次日完成。` },
  ]) {
    assert.equal(sourceOffset(source, [{ ...chunk, ...change }], merged), undefined)
  }
  assert.equal(sourceOffset({ ...source, citation: { ...source.citation, end: 130 } }, [chunk], merged), undefined)
  assert.equal(sourceOffset(source, [chunk], { ...merged, markdown: sentence }), undefined)
})

test('表格按实际渲染单元格定位重复行，保留金额、标点和转义竖线', () => {
  const row = '| **甲\\|乙** | 12.50 元 |'
  const markdown = `| 项目 | 金额 |\n| --- | ---: |\n${row}\n| 丙 | 12.00 元 |\n${row}`
  const content = renderText(markdown)
  const span = renderedSpan(markdown, markdown.lastIndexOf(row), row, content, renderText)
  assert.equal(span?.start, content.lastIndexOf('甲|乙'))
  assert.equal(content.slice(span?.start, span?.end), '甲|乙\n12.50 元')
  assert.equal(renderedSpan(markdown, markdown.lastIndexOf(row), row, content.replaceAll('12.50', '12.51'), renderText), undefined)
})

test('行尾的加粗百分比保持 Markdown 原有强调边界', () => {
  const row = '| 样例 | **2.75%** |'
  const markdown = `| 名称 | 利率 |\n| --- | --- |\n${row}\n| 乙 | 1% |\n${row}`
  const content = renderText(markdown)
  const span = renderedSpan(markdown, markdown.lastIndexOf(row), row, content, renderText)
  assert.ok(span)
  assert.equal(span.start, content.lastIndexOf('样例'))
  assert.equal(content.slice(span.start, span.end), '样例\n2.75%')
})

test('表头及连续数据行可一起定位，合并页或渲染内容缺失时不猜位置', () => {
  const table = '| 条件 | 时限 |\n| --- | --- |\n| 工作日 | 当日 |\n| 假日 | 次日 |'
  const content = renderText(table)
  const span = renderedSpan(table, 0, table, content, renderText)
  assert.ok(span)
  assert.equal(content.slice(span.start, span.end).split(/\s+/).join(' '), '条件 时限 工作日 当日 假日 次日')
  assert.equal(renderedSpan(table, 1, table, content, renderText), undefined)
  assert.equal(renderedSpan(table, 0, table, content, () => content), undefined)
})
