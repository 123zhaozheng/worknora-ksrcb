import { shallowRef } from 'vue'

export const readerSource = shallowRef<{ id: string; sentence: string; chunkIndex: number }>()

export function highlightSource(root: HTMLElement, sentence: string) {
  const nodes: Text[] = []
  const offsets: number[] = []
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  let content = ''
  while (walker.nextNode()) {
    const node = walker.currentNode as Text
    nodes.push(node)
    offsets.push(content.length)
    content += node.data
  }
  const start = content.indexOf(sentence)
  if (start < 0 || !sentence) return false
  const end = start + sentence.length
  let last = offsets.length - 1
  while (last > 0 && offsets[last] >= end) last--
  let first = last
  while (first > 0 && offsets[first] > start) first--
  const range = document.createRange()
  range.setStart(nodes[first], start - offsets[first])
  range.setEnd(nodes[last], end - offsets[last])
  if (typeof Highlight !== 'undefined' && CSS.highlights) {
    CSS.highlights.set('knowledge-source', new Highlight(range))
  } else {
    const selection = document.getSelection()
    selection?.removeAllRanges()
    selection?.addRange(range)
  }
  nodes[first].parentElement?.scrollIntoView({ block: 'center' })
  return true
}
