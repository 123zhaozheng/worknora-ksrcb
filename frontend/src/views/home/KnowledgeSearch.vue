<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { atLeast } from '@/api/bankSpace'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import { formatUpdated, visibleLibrary } from '@/views/spaces/libraryDisplay'
import { searchModeIcons } from './searchControls'
import AnswerCard from './AnswerCard.vue'
import { useAuthStore } from '@/stores/auth'
import { restoreDialogFocus, trapDialogTab } from '@/composables/useCompactViewport'
import { useLibraryActions } from '@/views/platform/libraryActions'
import { homeMode, homeScope, searchFocusRequest } from './searchFocus'
import { scopes, searchModes, useKnowledgeSearch, type Hit, type Scope, type SearchMode } from './useKnowledgeSearch'

const { t } = useI18n()
const route = useRoute(), router = useRouter(), auth = useAuthStore()
const { libraryRevision } = useLibraryActions()
const searchIdentity = () => `${auth.currentUserId}:${auth.effectiveTenantId}:${auth.currentTenantRole}:${libraryRevision.value}`
const {
  visible, draft, keyword, mode, scope, searching, loadingMore, failed, docsUnavailable, hasMore,
  scopeLibraries, emptyCatalog, libraries: libraryHits, files: fileHits, run, loadMore,
} = useKnowledgeSearch(searchIdentity)
const suggestion = ref('')
const submitted = ref('')
const submission = ref(0)
// The card is unmounted while the user edits a follow-up. Keep the
// conversation on the dialog and discard it when its scope changes.
const answerSession = ref('')
watch([visible, scope, mode], () => { answerSession.value = '' }, { flush: 'sync' })
const question = computed({
  get: () => suggestion.value || draft.value,
  set(value: string) {
    submitted.value = ''
    suggestion.value = ''
    draft.value = value
  },
})
function ask() {
  if (mode.value !== 'ask') return
  const value = question.value.trim().slice(0, 200)
  if (!value) return
  if (!answerSession.value) {
    const bytes = crypto.getRandomValues(new Uint8Array(16))
    answerSession.value = Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('')
  }
  submitted.value = value
  submission.value++
  selected.value = -1
  if (list.value) list.value.scrollTop = 0
}
const scoped = computed(() => scopeLibraries.value.filter(visibleLibrary))
const catalog = computed(() => [...new Map(scoped.value.map(item => [item.kb_id, item])).values()])
const scopeCount = (key: Scope) => key === 'all' ? catalog.value.length : scoped.value.filter(item => item.space === key).length
const libraries = computed(() => libraryHits.value.filter(hit => visibleLibrary(hit.kb)))
const files = computed(() => fileHits.value.filter(hit => visibleLibrary(hit.kb)))
const dialog = ref<HTMLDialogElement>()
const input = ref<HTMLInputElement>()
const list = ref<HTMLElement>()
const selected = ref(-1)
const placeholder = computed(() => t(`bankHome.search.placeholder.${mode.value}`))
const groups = computed(() => {
  if (mode.value === 'document') {
    return files.value.length ? [{ title: t('bankHome.search.documents'), items: files.value, offset: 0 }] : []
  }
  if (mode.value === 'library') {
    return libraries.value.length ? [{ title: t('bankHome.search.libraries'), items: libraries.value, offset: 0 }] : []
  }
  return !submitted.value && libraries.value.length
    ? [{ title: t('bankHome.continue.title'), items: libraries.value, offset: 0 }]
    : []
})
const hits = computed(() => groups.value.flatMap(group => group.items))
const emptyMessage = computed(() => {
  if (mode.value === 'ask') return keyword.value ? t('bankHome.search.askHint') : t('bankHome.search.emptyScope')
  if (mode.value === 'document') return keyword.value ? t('bankHome.search.noDocuments') : t('bankHome.search.documentHint')
  return keyword.value ? t('bankHome.search.noLibraries') : t('bankHome.search.libraryHint')
})
const detail = (hit: Hit) => ({
  name: 'knowledgeBaseDetail', params: { kbId: hit.kb.kb_id },
  query: hit.documentId && atLeast(hit.kb.my_level, 'read') ? { knowledge_id: hit.documentId } : {},
})
function titleParts(title: string) {
  const i = keyword.value ? title.toLowerCase().indexOf(keyword.value.toLowerCase()) : -1
  const end = i + keyword.value.length
  return i < 0 ? [title] : [title.slice(0, i), title.slice(i, end), title.slice(end)]
}

let opener: HTMLElement | null = null
function place() {
  const el = dialog.value
  if (!el) return
  const viewport = window.visualViewport
  const height = viewport?.height ?? window.innerHeight
  const compact = window.innerWidth <= 720
  el.style.top = ((viewport?.offsetTop ?? 0) + (compact ? 12 : height * .12)) + 'px'
  el.style.maxHeight = (compact ? height - 24 : Math.min(height * .76, 720)) + 'px'
}
function open(q = '', sc: Scope = 'all', prompt = '', requestedMode: SearchMode = 'ask') {
  const el = dialog.value
  if (!el) return
  exit?.cancel()
  exit = undefined
  if (!el.open) {
    opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const nextMode = searchModes.includes(requestedMode) ? requestedMode : 'ask'
    mode.value = nextMode
    if (route.name === 'home') homeMode.value = nextMode
    scope.value = sc
    suggestion.value = prompt
    draft.value = q.slice(0, 200)
    submitted.value = ''
    place()
    visible.value = true
    if (nextMode === 'ask' && (prompt || q.trim())) ask()
    el.showModal()
  }
  input.value?.focus({ preventScroll: true })
  input.value?.select()
}
// Keep the native modal and its focus trap until dismissal completes. Route
// changes and identity invalidation still close immediately.
let exit: Animation | undefined
function dismiss() {
  const el = dialog.value
  if (!el?.open || exit) return
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) { close(); return }
  exit = el.animate([{ opacity: 1, transform: 'none' }, { opacity: 0, transform: 'translateY(4px)' }],
    { duration: 120, easing: 'cubic-bezier(.2,.75,.2,1)' })
  exit.onfinish = () => close()
}
function close(clearLink = true) {
  exit?.cancel()
  exit = undefined
  if (!visible.value) return
  dialog.value?.close()
  visible.value = false
  submitted.value = ''
  suggestion.value = ''
  draft.value = ''
  scope.value = 'all'
  mode.value = 'ask'
  selected.value = -1
  if (clearLink && route.name === 'home' && route.query.q) {
    const { q, scope: _scope, ...query } = route.query
    void router.replace({ query, hash: route.hash })
  }
  if (clearLink) restoreDialogFocus(opener)
  opener = null
}
function outside(e: MouseEvent) {
  if (e.target !== dialog.value) return
  const rect = dialog.value!.getBoundingClientRect()
  if (e.clientX < rect.left || e.clientX > rect.right || e.clientY < rect.top || e.clientY > rect.bottom) dismiss()
}
function shortcut(e: KeyboardEvent) {
  if (!(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey || e.key.toLowerCase() !== 'k' || e.defaultPrevented || e.isComposing) return
  if (!visible.value) {
    // TDesign keeps closed dialogs in the DOM. Only a visible overlay owns the shortcut.
    const overlays = document.querySelectorAll<HTMLElement>('.t-dialog__ctx .t-dialog, .t-drawer--open, .settings-modal-shell, .bell-panel, .fp-panel, [aria-modal="true"], dialog[open]')
    for (const overlay of overlays) {
      if (overlay.getClientRects().length && getComputedStyle(overlay).visibility !== 'hidden') return
    }
  }
  e.preventDefault()
  open('', route.name === 'home' ? homeScope.value : 'all', '', route.name === 'home' ? homeMode.value : 'ask')
}
function selectMode(next: SearchMode) {
  if (mode.value === next) { input.value?.focus(); return }
  if (suggestion.value) {
    draft.value = suggestion.value
    suggestion.value = ''
  }
  submitted.value = ''
  mode.value = next
  if (route.name === 'home') homeMode.value = next
  selected.value = -1
  if (list.value) list.value.scrollTop = 0
  input.value?.focus({ preventScroll: true })
}
function selectScope(sc: Scope) {
  if (scope.value === sc) { input.value?.focus(); return }
  if (suggestion.value) {
    draft.value = suggestion.value
    suggestion.value = ''
  }
  submitted.value = ''
  scope.value = sc
  if (route.name === 'home') homeScope.value = sc
  selected.value = -1
  if (list.value) list.value.scrollTop = 0
  input.value?.focus({ preventScroll: true })
}
function submitCurrent() {
  if (mode.value === 'ask') ask()
  else if (keyword.value) void run()
}
function onInputKey(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  if (e.key === 'Enter') {
    e.preventDefault()
    const hit = hits.value[selected.value]
    if (hit) void router.push(detail(hit)).then(() => close(false))
    else submitCurrent()
  } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    move(e.key === 'ArrowDown' ? 1 : -1)
  }
}
function move(step: number) {
  const n = hits.value.length
  if (!n) return
  selected.value = selected.value < 0 ? (step > 0 ? 0 : n - 1) : (selected.value + step + n) % n
  document.getElementById('hit-' + selected.value)?.scrollIntoView({ block: 'nearest' })
}
watch([keyword, scope, mode, visible], () => {
  selected.value = -1
  if (list.value) list.value.scrollTop = 0
})
watch(hits, value => {
  if (selected.value >= value.length) selected.value = -1
  if (mode.value !== 'ask' && keyword.value && value.length && selected.value < 0) selected.value = 0
})
watch(searchFocusRequest, ({ query, scope: requestedScope, question: prompt, mode: requestedMode }) =>
  open(query, requestedScope, prompt, requestedMode))
watch([() => auth.currentUserId, () => auth.effectiveTenantId, () => auth.currentTenantRole], () => close(false), { flush: 'sync' })
watch(libraryRevision, () => close())
watch([() => route.path, () => route.name === 'home' ? route.fullPath : ''], () => {
  close(false)
  // Legacy /knowledge-search?q=... links land on the home route. Page-local
  // query parameters in the other tabs must never activate the global search.
  if (route.name === 'home' && typeof route.query.q === 'string' && route.query.q.trim()) {
    const q = route.query.q.slice(0, 200), sc = route.query.scope as Scope
    void nextTick(() => open(q, scopes.includes(sc) ? sc : 'all', '', 'ask'))
  }
}, { immediate: true })

// The responsive sidebar mounts/unmounts on the same resize. Measure after Vue updates the layout.
function resize() { if (visible.value) void nextTick(() => { if (visible.value) place() }) }
onMounted(() => {
  window.addEventListener('keydown', shortcut)
  window.addEventListener('resize', resize)
  window.visualViewport?.addEventListener('resize', resize)
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', shortcut)
  window.removeEventListener('resize', resize)
  window.visualViewport?.removeEventListener('resize', resize)
  exit?.cancel()
  dialog.value?.close()
})
</script>

<template>
  <dialog id="knowledge-search" ref="dialog" class="palette" :aria-label="t('bankHome.topbar.search')"
    @cancel.prevent="dismiss" @click="outside" @keydown.tab="dialog && trapDialogTab($event, dialog, input ?? null)">
    <div class="field">
      <KxzIcon name="search" size="20px" aria-hidden="true" />
      <input ref="input" v-model="question" autofocus type="text" inputmode="search" maxlength="200" autocomplete="off"
        role="combobox" aria-autocomplete="list" :aria-expanded="visible" aria-controls="knowledge-hits"
        :aria-activedescendant="selected >= 0 ? 'hit-' + selected : undefined" :placeholder="placeholder"
        :aria-label="t('bankHome.search.label')" :title="question" @keydown="onInputKey" />
      <button v-if="draft" type="button" class="clear" :aria-label="t('bankHome.search.clear')" @click="question = ''; input?.focus()">
        <KxzIcon name="close-circle" size="17px" aria-hidden="true" />
      </button>
      <button v-if="keyword" type="button" class="submit" @click="submitCurrent">
        {{ t(mode === 'ask' ? 'bankHome.search.ask' : 'bankHome.search.submit') }}
      </button>
      <button type="button" class="dismiss" :aria-label="t('bankHome.search.close')" @click="dismiss">
        <kbd>Esc</kbd><span>{{ t('common.cancel') }}</span>
      </button>
    </div>

    <div ref="list" class="results">
      <div v-if="!emptyCatalog" class="search-options">
        <div class="modes" role="group" :aria-label="t('bankHome.search.modeLabel')">
          <button v-for="item in searchModes" :key="item" type="button" :aria-pressed="mode === item" @click="selectMode(item)">
            <KxzIcon :name="searchModeIcons[item]" size="16px" aria-hidden="true" />
            {{ t(`bankHome.search.mode.${item}`) }}
          </button>
        </div>
        <div class="scopes" role="group" :aria-label="t('bankHome.search.scopeLabel')">
          <button v-for="space in scopes" :key="space" type="button" :aria-pressed="scope === space" @click="selectScope(space)">
            {{ t(`bankHome.search.scope.${space}`) }}
            <span v-if="scope === 'all' && catalog.length > 1 && scopeCount(space) > 0" :title="`可访问 ${scopeCount(space)} 个知识库`">{{ scopeCount(space) }} 库</span>
          </button>
        </div>
      </div>
      <AnswerCard v-if="mode === 'ask' && visible && submitted" :query="submitted" :scope="scope" :submission="submission" :session-id="answerSession"
        @navigate="close(false)" @retry="ask" @reset="question = ''; input?.focus()" />
      <div id="knowledge-hits" role="listbox" :aria-label="keyword ? t('bankHome.search.resultsTitle', { q: keyword }) : t('bankHome.search.label')"
        :aria-busy="searching">
        <section v-for="group in groups" :key="group.title" role="group" :aria-label="group.title">
          <h2>{{ group.title }}</h2>
          <RouterLink v-for="(hit, i) in group.items" :id="'hit-' + (group.offset + i)" :key="hit.kb.kb_id + '/' + (hit.documentId || '')"
            class="hit" :to="detail(hit)" role="option" tabindex="-1" :aria-selected="selected === group.offset + i"
            @click.exact="close(false)">
            <KxzIcon class="hit-icon" :name="hit.documentId ? 'file' : hit.kb.type === 'faq' ? 'chat-bubble-help' : 'book'" size="18px" aria-hidden="true" />
            <span class="hit-name" :title="hit.title"><template v-for="(part, j) in titleParts(hit.title)" :key="j"><mark v-if="j === 1">{{ part }}</mark><template v-else>{{ part }}</template></template></span>
            <small class="hit-meta">
              <span>{{ hit.documentId ? hit.kb.name : t(`bankHome.search.scopeIn.${hit.kb.space}`) }}</span>
              <template v-if="!hit.documentId">
                <span>{{ t('bankHome.continue.docs', { count: hit.kb.document_count }) }}</span>
                <time v-if="formatUpdated(hit.kb.updated_at, t)" :datetime="hit.kb.updated_at" :title="hit.kb.updated_at">
                  {{ formatUpdated(hit.kb.updated_at, t) }}
                </time>
              </template>
            </small>
            <AccessLevelTag :level="hit.kb.my_level" exact hint />
            <KxzIcon class="hit-arrow" name="chevron-right" size="16px" aria-hidden="true" />
          </RouterLink>
        </section>
      </div>
      <button v-if="hasMore && hits.length && !searching && !failed && !docsUnavailable" type="button" class="more"
        :disabled="loadingMore" @click="loadMore">
        {{ t(loadingMore ? 'bankHome.search.loading' : 'bankHome.search.loadMore') }}
      </button>
      <div role="status" aria-live="polite">
        <div v-if="searching" class="pending" :aria-label="t('bankHome.search.loading')">
          <span v-for="n in 3" :key="n" class="app-skeleton" />
        </div>
        <p v-else-if="failed || docsUnavailable" class="notice">
          <KxzIcon name="error-circle" size="24px" aria-hidden="true" />
          {{ t(failed ? 'bankHome.search.failed' : 'bankHome.search.documentsUnavailable') }}
          <button type="button" @click="run">{{ t('bankHome.state.retry') }}</button>
        </p>
        <p v-else-if="!hits.length && !(mode === 'ask' && submitted)" class="notice">
          <KxzIcon :name="emptyCatalog ? 'book' : 'search'" size="24px" aria-hidden="true" />
          <span><span v-if="emptyCatalog">{{ t(`bankHome.search.scope.${scope}`) }} · </span>{{ emptyMessage }}</span>
          <button v-if="scope !== 'all'" type="button" @click="selectScope('all')">{{ t('bankHome.search.searchAll') }}</button>
          <button v-else-if="emptyCatalog" type="button" @click="close(); router.push({ name: 'spaceLibraries', params: { space: 'personal' } })">查看个人知识库</button>
          <button v-else-if="keyword && mode !== 'ask'" type="button" @click="question = ''; input?.focus()">{{ t('bankHome.search.clear') }}</button>
        </p>
      </div>
    </div>

    <footer v-if="keyword" aria-hidden="true">
      <span v-if="hits.length"><kbd>↑</kbd><kbd>↓</kbd>{{ t('bankHome.search.navigate') }}</span>
      <span :class="{ 'open-hint': selected >= 0 }"><kbd>Enter</kbd>{{ t(selected >= 0 ? 'bankHome.search.open' : mode === 'ask' ? 'bankHome.search.ask' : 'bankHome.search.submit') }}</span>
    </footer>
  </dialog>
</template>

<style scoped src="./searchControls.css"></style>
<style scoped>
.palette {
  position: fixed;
  inset: auto 0;
  box-sizing: border-box;
  width: min(800px, 100vw - 32px);
  max-width: none;
  padding: 0;
  margin: 0 auto;
  overflow: hidden;
  border: 1px solid var(--kx-edge);
  border-radius: var(--app-radius-overlay);
  box-shadow: var(--kx-shadow);
  background: var(--kx-paper);
  color: var(--kx-ink);
  font: 400 var(--app-text-base)/22px var(--kx-font);
}
.palette::backdrop { background: #17191452; }
.palette[open] {
  display: flex;
  flex-direction: column;
}
@media (prefers-reduced-motion: no-preference) {
  .palette[open] { animation: palette-in var(--app-motion-slow) var(--kx-ease); }
}
@keyframes palette-in { from { opacity: 0; transform: translateY(6px); } }
.palette :where(button) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: pointer;
}
.palette :is(button, a):focus-visible { outline: 2px solid var(--kx-key); outline-offset: 2px; }
.field {
  display: flex;
  align-items: center;
  gap: 12px;
  flex: none;
  height: 64px;
  padding: 0 20px;
  box-shadow: inset 0 -1px var(--kx-line);
  color: var(--kx-note);
}
.field:focus-within { box-shadow: inset 0 -2px var(--kx-key); }
.field input {
  flex: 1;
  min-width: 0;
  border: 0;
  padding: 0;
  outline: 0;
  background: transparent;
  color: var(--kx-ink);
  font: 400 var(--app-text-lg)/24px var(--kx-font);
}
.field input::placeholder { color: var(--kx-note); }
.clear { width: 32px; height: 32px; border-radius: var(--app-radius-sm); }
.clear:hover, .dismiss:hover, .more:hover, .notice button:hover { background: var(--kx-hover); }
.submit, .more, .notice button {
  min-height: 36px;
  padding: 0 12px;
  border-radius: var(--app-radius-lg);
  font-weight: 500;
}
.notice button { margin-top: 4px; border: 1px solid var(--kx-edge); }
.submit { background: var(--kx-ink); color: var(--kx-paper); }
.dismiss { border-radius: var(--app-radius-xs); }
.dismiss span { display: none; }
.dismiss kbd { height: 24px; line-height: 22px; }
.results {
  min-height: 0;
  padding: 16px 12px;
  overflow: auto;
  overscroll-behavior: contain;
}
.search-options {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  margin: -4px 8px 16px;
  gap: 8px;
}
.scopes button { gap: 4px; }
.scopes span { font: 400 var(--app-text-xs)/18px var(--kx-font); font-variant-numeric: tabular-nums; }
h2 {
  margin: 0 12px 8px;
  color: var(--kx-note);
  font: 500 var(--app-text-xs)/18px var(--kx-font);
}
.hit {
  display: grid;
  grid-template-columns: 18px minmax(0,1fr) auto 16px;
  grid-template-rows: auto auto;
  align-items: center;
  gap: 2px 12px;
  padding: 10px 12px;
  border-radius: var(--app-radius-lg);
  text-decoration: none;
  color: var(--kx-ink);
  transition: background var(--app-motion-instant) var(--kx-ease);
}
.hit:hover { background: var(--kx-hover); }
.hit[aria-selected=true] { background: var(--kx-on); }
.hit > :not(.hit-name, .hit-meta) { grid-row: 1 / 3; }
.hit-icon { color: var(--kx-jade); }
.hit-name, .hit-meta { grid-column: 2; }
.hit-name, .hit-meta span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.hit-name { grid-row: 1; font-weight: 500; }
.hit-meta {
  grid-row: 2;
  display: flex;
  gap: 8px;
  color: var(--kx-note);
  font: 400 var(--app-text-xs)/18px var(--kx-font);
}
.hit-meta time { flex: none; }
.hit-arrow { color: var(--kx-sub); }
mark { background: none; font-weight: 700; color: inherit; }
.more { width: 100%; margin-top: 8px; }
.more:disabled { opacity: .6; cursor: default; }
.notice {
  box-sizing: border-box;
  min-height: 168px;
  margin: 0;
  padding: 24px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  text-align: center;
  color: var(--kx-sub);
}
.pending { display: grid; gap: 8px; }
.app-skeleton { height: 56px; border-radius: var(--app-radius-lg); }
footer, footer span { display: flex; align-items: center; gap: 6px; }
footer {
  padding: 12px 20px;
  border-top: 1px solid var(--kx-line);
  justify-content: space-between;
  color: var(--kx-note);
  font: 400 var(--app-text-xs)/18px var(--kx-font);
}
.open-hint { color: var(--kx-jade); }
kbd {
  box-sizing: border-box;
  height: 20px;
  padding: 0 5px;
  border: 1px solid var(--kx-edge);
  border-radius: var(--app-radius-xs);
  font: 400 var(--app-text-xs)/18px var(--kx-font);
}
@media (max-width: 720px), (pointer: coarse) {
  footer, .dismiss kbd { display: none; }
  .dismiss span { display: inline; }
  .field { gap: 4px; padding-inline: 12px; }
  .field button, .more, .notice button { min-height: 44px; min-width: 44px; }
  .hit { grid-template-columns: 18px minmax(0,1fr) auto; column-gap: 8px; padding-inline: 8px; }
  .hit-arrow { display: none; }
}
</style>
