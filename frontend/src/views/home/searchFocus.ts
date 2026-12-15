import { ref } from 'vue'
import type { Scope, SearchMode } from './useKnowledgeSearch'

// The platform owns a single search dialog. Opening it never navigates away from a list.
export const shortcutKey = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/i.test(navigator.platform || navigator.userAgent) ? '⌘K' : 'Ctrl K'
export const homeScope = ref<Scope>('all')
export const homeMode = ref<SearchMode>('ask')
export const searchFocusRequest = ref({
  query: '',
  scope: 'all' as Scope,
  question: '',
  mode: 'ask' as SearchMode,
})
export function requestSearch(query = '', scope: Scope = 'all', question = '', mode: SearchMode = 'ask') {
  searchFocusRequest.value = { query, scope, question, mode }
}
