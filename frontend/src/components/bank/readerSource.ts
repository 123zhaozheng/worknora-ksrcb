import { shallowRef } from 'vue'
import type { AnswerCitation } from '@/api/bankSpace'

export type ReaderSource = { id: string; kbId: string; updatedAt: string; citation: AnswerCitation }
export type SourceChunk = {
  id: string; knowledge_id: string; knowledge_base_id: string; chunk_index: number; content_revision: number
  is_enabled: boolean; index_status: string; start_at: number; content: string
}
export type MergedPage = { markdown: string; offsets: Map<string, number> }
export const readerSource = shallowRef<ReaderSource>()

export function joinAtOverlap(merged: string, next: string, overlap: number) {
  if (!Number.isSafeInteger(overlap) || overlap <= 0 || overlap > next.length) return
  const characters = Array.from(next)
  if (characters.length < overlap) return
  const prefix = characters.slice(0, overlap).join('')
  if (merged.endsWith(prefix)) return merged + next.slice(prefix.length)
}

export function sourcePages(citation: AnswerCitation, pageSize: number, total: number) {
  let lower = 1
  let upper = Math.ceil(total / pageSize)
  const index = citation.chunk_index
  return (page: number, chunks: SourceChunk[]) => {
    if (!chunks.length || !Number.isSafeInteger(index) || index < 0) return
    if (chunks.some(chunk => chunk.id === citation.chunk_id)) return page
    if (index > chunks[chunks.length - 1].chunk_index) lower = page + 1
    else if (index < chunks[0].chunk_index) upper = page - 1
    else return
    if (lower > upper) return
    const estimate = Math.floor(index / pageSize) + 1
    return estimate >= lower && estimate <= upper ? estimate : Math.floor((lower + upper) / 2)
  }
}

export function sourceOffset(source: ReaderSource, chunks: SourceChunk[], merged: MergedPage) {
  const { citation } = source
  const chunk = chunks.find(item => item.id === citation.chunk_id)
  const offset = merged.offsets.get(citation.chunk_id)
  if (!chunk || offset === undefined || chunk.knowledge_id !== source.id || citation.document_id !== source.id ||
    chunk.knowledge_base_id !== source.kbId || chunk.chunk_index !== citation.chunk_index ||
    chunk.content_revision !== citation.revision || !chunk.is_enabled || chunk.index_status !== 'ready') return

  const start = citation.start - chunk.start_at
  const end = citation.end - chunk.start_at
  const characters = Array.from(chunk.content)
  if (!Number.isSafeInteger(start) || !Number.isSafeInteger(end) || start < 0 || start >= end || end > characters.length ||
    characters.slice(start, end).join('') !== citation.sentence) return
  const local = characters.slice(0, start).join('').length
  const position = offset + local
  if (position >= 0 && merged.markdown.startsWith(chunk.content.slice(local), position)) return position
}

export function renderedSpan(markdown: string, position: number, sentence: string, content: string, renderText: (value: string) => string) {
  const begin = '⟦\uE000⟧'
  const finish = '⟦\uE001⟧'
  if (!sentence.trim() || !markdown.startsWith(sentence, position) ||
    [begin, finish].some(marker => markdown.includes(marker) || content.includes(marker))) return
  const leading = sentence.match(/^(?:\|[ \t]*|(?:[-*+]|\d+\.)[ \t]+)/)?.[0].length ?? 0
  const trailing = sentence.match(/[ \t]*\|$/)?.[0].length ?? 0
  const left = position + leading
  const right = position + sentence.length - trailing
  if (left >= right) return
  const probe = renderText(markdown.slice(0, left) + begin + markdown.slice(left, right) + finish + markdown.slice(right))
  const start = probe.indexOf(begin)
  const end = probe.indexOf(finish) - begin.length
  if (start < 0 || end <= start || probe.replace(begin, '').replace(finish, '') !== content) return
  if (content.slice(start, end).trim()) return { start, end }
}

let selectedSource: Range | undefined
export function clearSourceHighlight() {
  globalThis.CSS?.highlights?.delete('knowledge-source')
  if (selectedSource) {
    const selection = document.getSelection()
    if (selection?.rangeCount && selection.getRangeAt(0) === selectedSource) selection.removeAllRanges()
    selectedSource = undefined
  }
}

export function highlightSource(root: HTMLElement, merged: MergedPage, position: number, sentence: string, renderMarkdown: (text: string) => string) {
  const span = renderedSpan(merged.markdown, position, sentence, root.textContent ?? '', markdown => {
    const template = document.createElement('template')
    template.innerHTML = renderMarkdown(markdown)
    return template.content.textContent ?? ''
  })
  if (!span) return false
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  const range = document.createRange()
  let offset = 0
  while (walker.nextNode()) {
    const node = walker.currentNode as Text
    const limit = offset + node.length
    if (span.start >= offset && span.start < limit) range.setStart(node, span.start - offset)
    if (span.end <= limit) {
      range.setEnd(node, span.end - offset)
      break
    }
    offset = limit
  }
  if (range.collapsed) return false
  if (typeof Highlight !== 'undefined' && globalThis.CSS?.highlights) {
    CSS.highlights.set('knowledge-source', new Highlight(range))
  } else {
    const selection = document.getSelection()
    if (!selection) return false
    selection.removeAllRanges()
    selection.addRange(range)
    selectedSource = range
  }
  const scroll = root.closest<HTMLElement>('.reading-scroll')
  if (scroll) {
    const center = () => {
      if (!root.isConnected || !root.contains(range.startContainer)) return
      const rect = range.getBoundingClientRect()
      scroll.scrollTop += rect.top - scroll.getBoundingClientRect().top - Math.max(0, (scroll.clientHeight - rect.height) / 2)
    }
    center()
    requestAnimationFrame(() => {
      if (selectedSource === range || CSS.highlights?.get('knowledge-source')?.has(range)) center()
    })
  } else range.startContainer.parentElement?.scrollIntoView({ block: 'center' })
  return true
}
