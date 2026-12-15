<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { atLeast } from '@/api/bankSpace'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import { visibleLibrary } from '@/views/spaces/libraryDisplay'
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
  scopeLibraries, libraries: libraryHits, files: fileHits, run, loadMore,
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
let resizing: Animation | undefined
function place() {
  const el = dialog.value
  if (!el) return
  const home = document.getElementById('home-search')?.getBoundingClientRect()
  const viewport = window.visualViewport
  const height = viewport?.height ?? window.innerHeight
  const top = viewport?.offsetTop ?? 0
  const anchored = home && home.top > 0 && home.bottom < height && home.width >= Math.min(400, window.innerWidth - 32)
  const width = Math.min(800, anchored ? home.width : window.innerWidth - 32)
  const y = Math.max(12, Math.min(anchored ? home.top - 8 : height * .12, height - 420))
  el.style.setProperty('--from-width', `${anchored ? home.width : width}px`)
  el.style.width = `${width}px`
  el.style.left = `${anchored ? home.left + home.width / 2 : window.innerWidth / 2}px`
  el.style.top = `${top + y}px`
  el.style.maxHeight = `${Math.max(140, height - y - 16)}px`
}
function open(q = '', sc: Scope = 'all', prompt = '', requestedMode: SearchMode = 'ask') {
  const el = dialog.value
  if (!el) return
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
function close(clearLink = true) {
  if (!visible.value) return
  resizing?.cancel()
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
  if (e.clientX < rect.left || e.clientX > rect.right || e.clientY < rect.top || e.clientY > rect.bottom) close()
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
  open('', route.name === 'home' ? homeScope.value : 'all')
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
})
// Animate just the floating surface when suggestions become results. The
// underlying page never participates in measuring or sizing this transition.
watch([searching, hits], async () => {
  const el = dialog.value
  if (!el?.open || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const from = el.getBoundingClientRect().height
  resizing?.cancel()
  await nextTick()
  if (!el.open || !from) return
  const to = el.getBoundingClientRect().height
  if (Math.abs(from - to) < 2) return
  const style = getComputedStyle(el)
  resizing = el.animate([{height: from + 'px'}, {height: to + 'px'}], {
    duration: parseFloat(style.getPropertyValue('--app-motion-base')),
    easing: style.getPropertyValue('--app-ease-out').trim(),
  })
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
  dialog.value?.close()
})
</script>

<template>
  <dialog id="knowledge-search" ref="dialog" class="palette" :aria-label="t('bankHome.topbar.search')"
    @cancel.prevent="close()" @click="outside" @keydown.tab="dialog && trapDialogTab($event, dialog, input ?? null)">
    <div class="field">
      <t-icon name="search" size="20px" />
      <input ref="input" v-model="question" autofocus type="text" inputmode="search" maxlength="200" autocomplete="off"
        role="combobox" aria-autocomplete="list" :aria-expanded="visible" aria-controls="knowledge-hits"
        :aria-activedescendant="selected >= 0 ? 'hit-' + selected : undefined" :placeholder="placeholder"
        :aria-label="t('bankHome.search.label')" :title="question" @keydown="onInputKey" />
      <button v-if="draft" type="button" class="clear" :aria-label="t('bankHome.search.clear')" @click="question = ''; input?.focus()">
        <t-icon name="close-circle" size="17px" />
      </button>
      <button v-if="keyword" type="button" class="submit" @click="submitCurrent">
        {{ t(mode === 'ask' ? 'bankHome.search.ask' : 'bankHome.search.submit') }}
      </button>
      <button type="button" class="dismiss" :aria-label="t('bankHome.search.close')" @click="close()">
        <kbd>Esc</kbd><span>{{ t('common.cancel') }}</span>
      </button>
    </div>

    <div ref="list" class="results">
      <AnswerCard v-if="mode === 'ask' && visible && submitted" :query="submitted" :scope="scope" :submission="submission" :session-id="answerSession"
        @navigate="close(false)" @retry="ask" @reset="question = ''; input?.focus()" />
      <div class="modes" role="group" :aria-label="t('bankHome.search.modeLabel')">
        <button v-for="item in searchModes" :key="item" type="button" :aria-pressed="mode === item" @click="selectMode(item)">
          {{ t(`bankHome.search.mode.${item}`) }}
        </button>
      </div>
      <div class="scopes" role="group" :aria-label="t('bankHome.search.scopeLabel')">
        <button v-for="space in scopes" :key="space" type="button" :aria-pressed="scope === space" @click="selectScope(space)">
          {{ t(`bankHome.search.scope.${space}`) }}
          <span v-if="scope === 'all' && catalog.length" :title="`可访问 ${scopeCount(space)} 个知识库`">{{ scopeCount(space) }} 库</span>
        </button>
      </div>
      <div id="knowledge-hits" role="listbox" :aria-label="keyword ? t('bankHome.search.resultsTitle', { q: keyword }) : t('bankHome.search.label')"
        :aria-busy="searching">
        <section v-for="group in groups" :key="group.title" role="group" :aria-label="group.title">
          <h2>{{ group.title }}</h2>
          <RouterLink v-for="(hit, i) in group.items" :id="'hit-' + (group.offset + i)" :key="hit.kb.kb_id + '/' + (hit.documentId || '')"
            class="hit" :to="detail(hit)" role="option" tabindex="-1" :aria-selected="selected === group.offset + i"
            @click.exact="close(false)">
            <t-icon class="hit-icon" :name="hit.documentId ? 'file' : hit.kb.type === 'faq' ? 'chat-bubble-help' : 'book'" size="18px" />
            <span class="hit-name" :title="hit.title"><template v-for="(part, j) in titleParts(hit.title)" :key="j"><mark v-if="j === 1">{{ part }}</mark><template v-else>{{ part }}</template></template></span>
            <small>
              {{ hit.documentId ? hit.kb.name : t(`bankHome.search.scopeIn.${hit.kb.space}`) }}
            </small>
            <AccessLevelTag :level="hit.kb.my_level" hint />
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
          {{ t(failed ? 'bankHome.search.failed' : 'bankHome.search.documentsUnavailable') }}
          <button type="button" @click="run">{{ t('bankHome.state.retry') }}</button>
        </p>
        <p v-else-if="!hits.length && !(mode === 'ask' && submitted)" class="notice">{{ emptyMessage }}
          <button v-if="scope !== 'all'" type="button" @click="selectScope('all')">{{ t('bankHome.search.searchAll') }}</button>
          <button v-else-if="!keyword && mode === 'ask'" type="button" @click="close(); router.push({ name: 'plaza' })">浏览共享广场</button>
        </p>
      </div>
    </div>

    <footer v-if="keyword" aria-hidden="true">
      <span v-if="hits.length"><kbd>↑</kbd><kbd>↓</kbd>{{ t('bankHome.search.navigate') }}</span>
      <span><kbd>Enter</kbd>{{ t(selected >= 0 ? 'bankHome.search.open' : mode === 'ask' ? 'bankHome.search.ask' : 'bankHome.search.submit') }}</span>
    </footer>
  </dialog>
</template>

<style scoped>
.palette {
  position:fixed;inset:auto;transform:translateX(-50%);box-sizing:border-box;max-width:none;margin:0;padding:0;
  border:1px solid var(--app-line-strong);border-radius:calc(var(--app-radius-xl) + var(--app-space-1));
  background:var(--app-bg);color:var(--app-ink);box-shadow:var(--app-elev-3);
  overflow:hidden;overscroll-behavior:contain;
}
.palette[open]{display:flex;flex-direction:column;animation:lift var(--app-motion-base) var(--app-ease-out)}
.palette::backdrop{background:color-mix(in srgb,var(--app-ink) 15%,transparent);animation:veil var(--app-motion-base) var(--app-ease-out)}
@keyframes lift{
  from{width:var(--from-width);transform:translate(-50%,8px);clip-path:inset(0 0 calc(100% - 56px) round var(--app-radius-xl))}
  to{clip-path:inset(0 round var(--app-radius-xl))}
}
@keyframes veil{from{opacity:0}}
.palette button{display:inline-flex;align-items:center;justify-content:center;margin:0;border:0;background:none;color:inherit;font:inherit;cursor:pointer}
.palette button:focus-visible,.hit:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:-2px}
.field{display:flex;align-items:center;flex:none;gap:var(--app-space-3);height:56px;padding:0 var(--app-space-4);color:var(--app-ink-2)}
.field input{flex:1;min-width:0;appearance:none;padding:0;height:44px;margin:0;background:none;border:0;border-radius:0;box-shadow:none;outline:none;color:var(--app-ink);caret-color:var(--app-ink);font:400 var(--app-text-xl)/1.5 var(--app-font-family)}
.field input:not(:focus){overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.field input::placeholder{color:var(--app-ink-2)}
.field button{padding:0;height:32px;min-width:32px;border-radius:var(--app-radius-sm)}
.field button:hover{background:var(--app-hover);color:var(--app-ink)}
.field .submit{padding-inline:var(--app-space-2);background:var(--app-selected);color:var(--app-ink);font-weight:500}
.dismiss span{display:none}
.palette kbd{display:inline-grid;place-items:center;min-width:18px;height:20px;padding:0 var(--app-space-1);border-radius:var(--app-radius-xs);background:var(--app-sidebar);font:500 var(--app-text-sm)/1 var(--app-font-family);box-sizing:border-box}
.dismiss kbd{height:24px;padding-inline:var(--app-space-2)}
.modes,.scopes{display:flex;align-items:center;flex:none;padding:var(--app-space-2);gap:var(--app-space-2)}
.modes{padding-bottom:0}
.scopes{border-bottom:1px solid var(--app-line)}
.modes button,.scopes button{height:30px;padding:0 var(--app-space-3);color:var(--app-ink-2);font-size:var(--app-text-sm);border-radius:var(--app-radius-pill)}
.modes button span,.scopes button span{margin-left:var(--app-space-1);color:var(--app-ink-2)}
.modes button:hover,.scopes button:hover{background:var(--app-hover)}
.modes button[aria-pressed="true"],.scopes button[aria-pressed="true"]{font-weight:600;background:var(--app-selected);color:var(--app-ink)}
.results{min-height:0;max-height:min(70vh,680px);overflow-y:auto;overscroll-behavior:contain;padding:var(--app-space-2);scroll-padding-block:var(--app-space-2)}
.results h2{margin:0;padding:var(--app-space-2) var(--app-space-3) var(--app-space-1);font-size:var(--app-text-sm);font-weight:500;line-height:1.5;color:var(--app-ink-2)}
.hit{display:grid;grid-template-columns:auto minmax(0,1fr) auto auto;align-items:center;column-gap:var(--app-space-3);min-height:46px;padding:0 var(--app-space-3);border-radius:var(--app-radius-md);color:inherit;text-decoration:none;font-size:var(--app-text-lg);transition:background-color var(--app-motion-instant) var(--app-ease-out)}
.hit:hover,.hit[aria-selected="true"]{background:var(--app-hover)}
.hit-name,.hit small{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.hit small{max-width:min(36vw,320px);font-size:var(--app-text-md);color:var(--app-ink-2)}
.hit-icon{color:var(--app-ink-2)}
.hit mark{color:inherit;font-weight:600;background:var(--app-selected);border-radius:var(--app-radius-xs)}
.pending{display:grid;gap:var(--app-space-5);padding:var(--app-space-4) var(--app-space-3)}
.pending span{height:18px;width:45%}
.pending span:nth-child(2){width:64%}
.notice{margin:0;padding:var(--app-space-8) var(--app-space-4);text-align:center;color:var(--app-ink-2);font-size:var(--app-text-base)}
.notice button{color:var(--app-ink);text-decoration:underline;text-underline-offset:3px}
.more{width:calc(100% - var(--app-space-4));min-height:36px;margin:var(--app-space-1) var(--app-space-2) var(--app-space-2);border:1px solid var(--app-line);border-radius:var(--app-radius-md);color:var(--app-ink-2);font-size:var(--app-text-sm)}
.more:hover{background:var(--app-hover);color:var(--app-ink)}
.more:disabled{opacity:.6;cursor:default}
footer,footer span{display:flex;align-items:center;gap:var(--app-space-1)}
footer{flex:none;padding:var(--app-space-2) var(--app-space-5);border-top:1px solid var(--app-line);font-size:var(--app-text-sm);color:var(--app-ink-2);gap:var(--app-space-4)}
@media(max-width:720px){
  .field{height:52px;padding:0 var(--app-space-2) 0 var(--app-space-3);gap:var(--app-space-1)}
  .field input{padding-left:var(--app-space-1)}
  .field button,.modes button,.scopes button,.notice button{min-height:44px;min-width:44px}
  .dismiss kbd,footer{display:none}
  .dismiss span{display:block;font-size:var(--app-text-base);color:var(--app-ink)}
  .modes,.scopes{gap:var(--app-space-3);padding-inline:var(--app-space-3);overflow-x:auto;overflow-y:hidden}
  .modes button,.scopes button{flex:none;white-space:nowrap}
  .hit{grid-template-columns:auto minmax(0,1fr) auto;gap:2px var(--app-space-2);min-height:44px;padding:var(--app-space-2);font-size:var(--app-text-base)}
  .hit-icon{grid-row:1/3}
  .hit :deep(.access-level){grid-row:1/3;grid-column:3}
  .modes button span,.scopes button span{display:none}
  .hit-name{display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;white-space:normal;overflow-wrap:anywhere}
  .hit small{grid-column:2;max-width:none;font-size:var(--app-text-sm)}
}
@media(prefers-reduced-motion:reduce){
  .palette[open],.palette::backdrop{animation:none}
  .modes button::after,.scopes button::after,.arrow,.hit{transition:none}
}
</style>
