<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { getMcpEndpointToolCatalog, listMcpEndpoints, type McpEndpointToolCatalog } from '@/api/mcp-endpoint'
import { groupKnowledgeTools, summarizeEndpoints, type ConfiguredScope } from './catalog'
import { copy as connectorCopy } from './messages'
import PersonalConnectorGrants from './PersonalConnectorGrants.vue'

const auth = useAuthStore()
const { t, te } = useI18n()
const copy = computed(() => connectorCopy)
const catalog = shallowRef<McpEndpointToolCatalog | null>(null)
const scopes = shallowRef<Map<string, ConfiguredScope> | null>(null)
const catalogFailed = ref(false)
const configFailed = ref(false)
const configuredOnly = ref(false)
const sections = computed(() => catalog.value ? groupKnowledgeTools(catalog.value, scopes.value, configuredOnly.value) : [])
const accessSettings = { path: '/platform/settings', query: { section: 'integration-mcpserver' } }

function toolText(name: string, description = false, scoped = false) {
  const key = 'integrations.mcpserver.tools.' + name + (description ? (scoped ? 'ScopedDesc' : 'Desc') : '')
  return te(key) ? t(key) : description ? '' : name
}

let generation = 0
function reload() {
  const current = ++generation
  catalog.value = null
  scopes.value = null
  configuredOnly.value = false
  catalogFailed.value = false
  configFailed.value = false
  if (!auth.currentUserId || !auth.effectiveTenantId) {
    catalogFailed.value = true
    return
  }
  // Either read may fail independently; lack of configuration data is never a zero.
  void getMcpEndpointToolCatalog().then(response => {
    if (current !== generation) return
    if (response.success && response.data) catalog.value = response.data
    else catalogFailed.value = true
  }).catch(() => { if (current === generation) catalogFailed.value = true })
  if (!auth.isSystemAdmin) return
  void listMcpEndpoints().then(response => {
    if (current !== generation) return
    if (response.success && Array.isArray(response.data)) scopes.value = summarizeEndpoints(response.data)
    else configFailed.value = true
  }).catch(() => { if (current === generation) configFailed.value = true })
}
watch([() => auth.currentUserId, () => auth.effectiveTenantId, () => auth.isSystemAdmin], reload,
  { immediate: true, flush: 'sync' })
onBeforeUnmount(() => { generation++ })
</script>

<template>
  <main class="connectors" aria-labelledby="connectors-title">
    <div class="connectors__body">
      <header class="connectors__head">
        <div>
          <h1 id="connectors-title">{{ copy.title }}</h1>
          <p>{{ copy.intro }}</p>
        </div>
        <RouterLink v-if="auth.isSystemAdmin" class="connectors__manage" :to="accessSettings">
          <t-icon name="setting" size="16px" aria-hidden="true" />{{ copy.manage }}
        </RouterLink>
      </header>
      <PersonalConnectorGrants />

      <div v-if="catalogFailed" class="connectors__message" role="status">
        <t-icon name="error-circle" size="16px" aria-hidden="true" />{{ copy.unavailable }} <button type="button" @click="reload"><t-icon name="refresh" size="16px" aria-hidden="true" />{{ copy.retry }}</button>
      </div>
      <p v-else-if="!catalog" class="connectors__message" role="status"><t-loading size="16px" />{{ copy.loading }}</p>
      <template v-else>
        <div v-if="auth.isSystemAdmin" class="connectors__modes" role="group" :aria-label="copy.filter">
          <button type="button" :aria-pressed="!configuredOnly" @click="configuredOnly = false"><t-icon name="tools" size="16px" aria-hidden="true" />{{ copy.all }}</button>
          <button type="button" :aria-pressed="configuredOnly" :disabled="!scopes" @click="configuredOnly = true"><t-icon name="check-circle" size="16px" aria-hidden="true" />{{ copy.configured }}</button>
        </div>
        <p v-if="configFailed" class="connectors__message" role="status">
          <t-icon name="error-circle" size="16px" aria-hidden="true" />{{ copy.unknown }} <button type="button" @click="reload"><t-icon name="refresh" size="16px" aria-hidden="true" />{{ copy.retry }}</button>
        </p>

        <section v-for="section in sections" :key="section.group" class="connectors__section" :aria-labelledby="'group-' + section.group">
          <h2 :id="'group-' + section.group">
            <t-icon :name="section.group === 'ingest' ? 'edit' : section.group === 'wiki' ? 'book-open' : 'search'" size="17px" aria-hidden="true" />
            {{ t('integrations.mcpserver.groups.' + section.group) }}
            <span class="connectors__count">{{ section.tools.length }}</span>
          </h2>
          <ul>
            <li v-for="tool in section.tools" :key="tool.name">
              <details>
                <summary>
                  <span class="connectors__name">{{ toolText(tool.name) }}</span>
                  <span v-if="scopes" class="connectors__state" :class="{ 'is-configured': scopes.has(tool.name) }"
                    :title="scopes.has(tool.name) ? copy.configured : copy.notConfigured"
                    :aria-label="scopes.has(tool.name) ? copy.configured : copy.notConfigured" role="img">
                    <t-icon :name="scopes.has(tool.name) ? 'check-circle-filled' : 'minus-circle'" size="16px" aria-hidden="true" />
                  </span>
                  <t-icon class="connectors__arrow" name="chevron-right" size="15px" aria-hidden="true" />
                </summary>
                <div class="connectors__detail">
                  <p v-if="toolText(tool.name, true, tool.requires_selected_kb)">{{ toolText(tool.name, true, tool.requires_selected_kb) }}</p>
                  <code>{{ tool.name }}</code>
                  <p v-if="scopes?.has(tool.name)" class="connectors__scope" :title="copy.scope">
                    <t-icon :name="scopes.get(tool.name) === 'workspace' ? 'layers' : 'folder'" size="14px" aria-hidden="true" />
                    {{ scopes.get(tool.name) === 'workspace' ? copy.workspace : copy.selected }}
                  </p>
                </div>
              </details>
            </li>
          </ul>
        </section>
        <p v-if="!sections.length" class="connectors__message" role="status">{{ configuredOnly ? copy.noConfigured : copy.noTools }}</p>
        <details class="connectors__rules">
          <summary><t-icon name="info-circle" size="15px" aria-hidden="true" />{{ copy.policy }}
            <t-icon class="connectors__arrow" name="chevron-right" size="15px" aria-hidden="true" />
          </summary>
          <p>{{ copy.rules }}</p>
        </details>
      </template>
    </div>
  </main>
</template>

<style scoped>
.connectors {
  flex: 1; min-height: 0; min-width: 0; overflow: auto;
  background: var(--library-paper, var(--td-bg-color-container));
  color: var(--library-ink, var(--td-text-color-primary));
  --ink-muted: var(--library-muted, var(--td-text-color-secondary));
  --line: var(--library-line, var(--td-component-stroke));
  --shelf: var(--library-shelf, var(--td-bg-color-secondarycontainer));
  --on-active: var(--library-on-active, var(--td-success-color-8));
}
.connectors__body { max-width: var(--app-page-max); margin-inline: auto; padding: var(--app-space-6) var(--app-page-pad) var(--app-space-10); }
.connectors__head { display: flex; align-items: flex-start; justify-content: space-between; gap:var(--app-space-4); }
.connectors h1 { margin: 0; font-size: var(--app-page-title); font-weight: 600; line-height: 1.3; }
.connectors__head p { color: var(--ink-muted); margin:var(--app-space-1) 0 0; font-size: var(--app-text-base); line-height: 22px; }
.connectors__manage { display: inline-flex; align-items: center; gap:var(--app-space-2); min-height: var(--app-control-h); white-space: nowrap;
  padding:0 var(--app-space-3); border: 1px solid var(--line); border-radius: var(--app-radius-md); color: inherit; text-decoration: none; }
.connectors__manage:hover, .connectors summary:hover { background: var(--shelf); }
.connectors__modes { display: flex; gap:var(--app-space-5); align-items: center; margin:var(--app-space-5) 0 var(--app-space-5); border-bottom: 1px solid var(--line); }
.connectors button { font: inherit; cursor: pointer; }
.connectors__modes button { display: inline-flex; align-items: center; gap: var(--app-space-2); color: var(--ink-muted); background: transparent; border: 0; border-bottom: 2px solid transparent; margin-bottom: -1px; padding:0 2px; min-height: 40px; }
.connectors__modes button:hover { color: var(--library-ink); }
.connectors__modes button[aria-pressed="true"] { color: var(--library-ink); border-bottom-color: var(--td-brand-color); font-weight: 600; }
.connectors__modes button:disabled { cursor: default; opacity: .65; }
.connectors__head { margin-bottom: var(--app-space-5); }
.connectors__section { margin: var(--app-space-6) 0 0; }
.connectors h2 { margin:0 0 var(--app-space-1); display: flex; align-items: center; gap:var(--app-space-2); font-size: var(--app-text-md); font-weight: 600;
  color: var(--ink-muted); padding:0 var(--app-space-3); }
.connectors__count { margin-inline-start:auto; font-size: var(--app-text-sm); color: var(--ink-muted); font-variant-numeric: tabular-nums; }
.connectors ul { list-style: none; padding:0; margin:0; border: 1px solid var(--line); border-radius: var(--app-radius-lg); background: var(--library-paper, var(--app-surface)); overflow: hidden; }
.connectors li { border-bottom: 1px solid var(--line); }
.connectors li:last-child { border-bottom: 0; }
.connectors summary { list-style: none; display: flex; align-items: center; gap:var(--app-space-3); cursor: pointer; min-height: var(--app-row-h); padding:0 var(--app-space-4); transition: background-color var(--app-motion-fast) ease; }
.connectors summary::-webkit-details-marker { display: none; }
.connectors__name { flex: 1; min-width: 0; overflow-wrap: anywhere; font-size: var(--app-text-base); }
.connectors__state { display: inline-flex; color: var(--ink-muted); opacity: .6; }
.connectors__state.is-configured { color: var(--on-active); opacity: 1; }
.connectors__arrow { flex: none; color: var(--ink-muted); transition: transform var(--app-motion-fast) ease-out; }
details[open] > summary .connectors__arrow { transform: rotate(90deg); }
.connectors__detail { padding:0 var(--app-space-4) var(--app-space-4); }
.connectors__detail p, .connectors__rules p { margin:0 0 var(--app-space-2); line-height: 1.6; color: var(--ink-muted); }
.connectors__detail code { font: var(--app-text-sm)/1.8 var(--app-font-family-mono); border-radius: var(--app-radius-xs); background: var(--shelf); padding:2px var(--app-space-2); overflow-wrap: anywhere; }
.connectors__detail .connectors__scope { display: flex; align-items: center; gap:var(--app-space-1); font-size: var(--app-text-sm); margin:var(--app-space-2) 0 0; }
.connectors__rules { color: var(--ink-muted); font-size: var(--app-text-md); }
.connectors__rules summary { width: fit-content; gap:var(--app-space-2); padding:0 var(--app-space-2); }
.connectors__rules p { max-width: 70ch; padding-inline:var(--app-space-2); }
.connectors__message { margin:var(--app-space-6) 0; color: var(--ink-muted); }
.connectors__message button { border: 1px solid var(--line); background: transparent; padding:var(--app-space-1) var(--app-space-3); border-radius: var(--app-radius-sm); color: inherit; min-height: var(--app-control-h); display: inline-flex; align-items: center; gap: var(--app-space-1); }
.connectors :is(a,button,summary):focus-visible { outline: 2px solid var(--td-brand-color); outline-offset: 2px; }
@media (max-width: 520px) {
  .connectors__body { padding:var(--app-space-4); }
  .connectors__head { align-items: flex-start; }
  .connectors__manage { min-height: 44px; }
  .connectors__modes { margin-block:var(--app-space-4); }
}
@media (prefers-reduced-motion: reduce) { .connectors__arrow { transition: none; } }
</style>
