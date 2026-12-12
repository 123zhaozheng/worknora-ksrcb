// 连接能力：员工按「能做什么」勾选，再按所选知识库的类型落到具体工具上。
// 纯函数，不依赖请求层，便于在组件测试中直接使用。
export type LibraryKind = 'personal' | 'published'
export type CapabilityKey = 'browse' | 'search' | 'read' | 'draft' | 'discard'
type Capability = { key: CapabilityKey; label: string; desc: string; icon: string; tools: string[]; read: boolean }

export const capabilities: readonly Capability[] = [
  { key: 'browse', label: '浏览目录', desc: '列出知识库和其中的文档', icon: 'view-list', tools: ['list_documents', 'list_published_documents'], read: true },
  { key: 'search', label: '检索', desc: '按关键词查找段落或已发布摘录', icon: 'search', tools: ['grep_chunks', 'search_published'], read: true },
  { key: 'read', label: '阅读', desc: '分页读取解析后的文字，不含原件和下载', icon: 'book-open', tools: ['read_document', 'read_published_excerpt'], read: true },
  { key: 'draft', label: '写入草稿', desc: '仅在本人未共享的个人库中新建或修改本连接的草稿，不发布', icon: 'edit', tools: ['add_document', 'update_document'], read: false },
  { key: 'discard', label: '删除草稿', desc: '仅删除本人未共享个人库中由本连接创建、未经人工改动的草稿', icon: 'delete', tools: ['delete_document'], read: false },
]
export const defaultCapabilities: CapabilityKey[] = ['browse', 'search', 'read']

const published = new Set(['list_published_documents', 'search_published', 'read_published_excerpt'])
export const kindOf = (tool: string): LibraryKind => (published.has(tool) ? 'published' : 'personal')

/** Tools for the chosen capabilities, limited to the kinds of library actually selected. */
export function toolsFor(keys: readonly string[], kinds: readonly LibraryKind[]): string[] {
  const out: string[] = []
  for (const c of capabilities) {
    if (!keys.includes(c.key)) continue
    for (const t of c.tools) if (kinds.includes(kindOf(t))) out.push(t)
  }
  return out
}

/** Capabilities a stored connection grants, for display. */
export function capabilitiesOf(tools: readonly string[]): Capability[] {
  return capabilities.filter((c) => c.tools.some((t) => tools.includes(t)))
}
