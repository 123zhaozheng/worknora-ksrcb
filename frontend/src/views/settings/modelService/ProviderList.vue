<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BankModelIcon from '@/components/BankModelIcon.vue'
import type { Connection } from '@/api/bankModelService'
import type { ModelProviderOption } from '@/api/initialization'
import { pickLocalized } from '@/stores/modelProvidersState'

type LegacyModel = { id: string; name: string; display_name?: string }
type ListConnection = Connection & { legacyModels?: LegacyModel[] }

const props = withDefaults(defineProps<{
  connections: ListConnection[]
  connectionLabels?: ReadonlyMap<string, string>
  providers?: ModelProviderOption[]
  selectedId?: string
  disabled?: boolean
}>(), { providers: () => [], selectedId: '', disabled: false })

const emit = defineEmits<{
  select: [id: string]
  add: []
  'add-provider': [provider: string]
}>()

const { locale, t } = useI18n()

const query = ref('')

function nameOf(connection: Connection) {
  return props.connectionLabels?.get(connection.id) || connection.display_name.trim() || t('bankAdmin.modelService.common.unnamedProvider')
}

function hostOf(baseUrl: string) {
  const raw = baseUrl.trim().replace(/\/+$/, '')
  if (!raw) return t('bankAdmin.modelService.providerList.local')
  try {
    return new URL(raw).host || raw
  } catch {
    return raw
  }
}

function providerLabel(provider: ModelProviderOption) {
  return pickLocalized(provider.labels, String(locale.value || ''), provider.label || provider.value)
}

const keyword = computed(() => query.value.trim().toLowerCase())

const filtered = computed(() => {
  if (!keyword.value) return props.connections
  return props.connections.filter(connection => {
    const models = connection.models.flatMap(model => [model.name, model.display_name])
    const legacy = connection.legacyModels?.flatMap(model => [model.name, model.display_name]) ?? []
    return [nameOf(connection), connection.display_name, connection.provider, connection.base_url, hostOf(connection.base_url), ...models, ...legacy]
      .filter(Boolean)
      .some(value => String(value).toLowerCase().includes(keyword.value))
  })
})

const filteredProviders = computed(() => {
  if (!keyword.value) return props.providers
  return props.providers.filter(provider => {
    const models = provider.models?.map(model => model.id) ?? []
    return [provider.value, providerLabel(provider), provider.description, ...models]
      .filter(Boolean)
      .some(value => String(value).toLowerCase().includes(keyword.value))
  })
})

const groups = computed(() => [
  {
    key: 'enabled',
    label: t('bankAdmin.modelService.providerList.enabled'),
    items: filtered.value.filter(connection => connection.enabled),
  },
  {
    key: 'disabled',
    label: t('bankAdmin.modelService.providerList.disabled'),
    items: filtered.value.filter(connection => !connection.enabled),
  },
].filter(group => group.items.length))

</script>

<template>
  <aside class="provider-list" :aria-label="$t('bankAdmin.modelService.providerList.label')">
    <div class="provider-list__head">
      <h2>{{ $t('bankAdmin.modelService.page.title') }}</h2>
      <label class="provider-search" :class="{ wide: !connections.length }">
        <KxzIcon name="search" size="16px" aria-hidden="true" />
        <input v-model="query" type="search" autocomplete="off"
          :placeholder="$t('bankAdmin.modelService.providerList.search')"
          :aria-label="$t('bankAdmin.modelService.providerList.searchLabel')"
          :disabled="!connections.length && !providers.length" />
      </label>
      <button v-if="connections.length" id="model-discovery-open" class="add-provider" type="button"
        data-guide="settings-add-model" :disabled="disabled" @click="emit('add')"
        :title="$t('bankAdmin.modelService.page.addProvider')"
        :aria-label="$t('bankAdmin.modelService.page.addProvider')">
        <KxzIcon name="add" size="18px" aria-hidden="true" />
      </button>
    </div>

    <div v-if="!connections.length && !providers.length" class="provider-list__empty">
      <KxzIcon name="server" size="20px" aria-hidden="true" />
      <strong>{{ $t('bankAdmin.modelService.providerList.empty') }}</strong>
      <span>{{ $t('bankAdmin.modelService.providerList.emptyHint') }}</span>
      <t-button size="small" variant="outline" theme="default" :disabled="disabled" @click="emit('add')">
        <template #icon><KxzIcon name="add" /></template>{{ $t('bankAdmin.modelService.providerList.add') }}
      </t-button>
    </div>

    <div v-else-if="!filtered.length && !filteredProviders.length" class="provider-list__empty">
      <KxzIcon name="search" size="20px" aria-hidden="true" />
      <strong>{{ $t('bankAdmin.modelService.providerList.noMatch') }}</strong>
      <t-button variant="text" size="small" @click="query = ''">
        {{ $t('bankAdmin.modelService.providerList.clear') }}
      </t-button>
    </div>

    <div v-else class="provider-list__scroll">
      <section v-for="group in groups" :key="group.key" class="provider-group">
        <h4>{{ group.label }}<span>{{ group.items.length }}</span></h4>
        <ul>
          <li v-for="item in group.items" :key="item.id" class="provider-row" :class="{ 'is-selected': item.id === selectedId }">
            <button type="button" class="provider-row__main" :title="nameOf(item)"
              :aria-current="item.id === selectedId ? 'true' : undefined" @click="emit('select', item.id)">
              <BankModelIcon :provider="item.provider" :size="18" />
              <span class="provider-row__text">
                <strong>{{ nameOf(item) }}</strong>
              </span>
              <span class="state-dot" :class="{ enabled: item.enabled }" aria-hidden="true" />
            </button>
          </li>
        </ul>
      </section>

      <section v-if="filteredProviders.length" class="provider-group provider-catalog"
        :aria-label="$t('bankAdmin.modelService.providerList.catalog')"
        :title="$t('bankAdmin.modelService.providerList.catalogHint')">
        <h4>{{ $t('bankAdmin.modelService.providerList.catalog') }}<span>{{ filteredProviders.length }}</span></h4>
        <ul>
          <li v-for="provider in filteredProviders" :key="provider.value">
            <button type="button" class="catalog-row" :disabled="disabled"
              :title="$t('bankAdmin.modelService.providerList.addCatalogProvider', { name: providerLabel(provider) })"
              :aria-label="$t('bankAdmin.modelService.providerList.addCatalogProvider', { name: providerLabel(provider) })"
              @click="emit('add-provider', provider.value)">
              <BankModelIcon :provider="provider.value" :size="18" />
              <span>{{ providerLabel(provider) }}</span>
              <KxzIcon name="add" size="14px" aria-hidden="true" />
            </button>
          </li>
        </ul>
      </section>
    </div>

  </aside>
</template>

<style scoped>
.provider-list {
  display:flex; flex-direction:column; min-width:0; min-height:0; box-sizing:border-box;
  padding:24px 12px 12px; border-right:1px solid var(--kx-line);
  background:var(--kx-paper); color:var(--kx-ink); font:400 14px/22px var(--kx-font);
}
.provider-list__head { display:grid; grid-template-columns:minmax(0,1fr) 36px; gap:16px 8px; }
.provider-list__head h2 {
  grid-column:1/-1; margin:0 8px; font:600 20px/28px var(--kx-font); letter-spacing:-.25px;
}
.provider-search, .provider-list button:not(.t-button) {
  display:flex; align-items:center; gap:8px; height:36px; padding:0 8px; border-radius:var(--app-radius-lg);
  box-sizing:border-box; transition:background-color var(--app-motion-instant) var(--kx-ease);
}
.provider-search { background:var(--kx-bg); color:var(--kx-sub); }
.provider-search.wide { grid-column:1/-1; }
.provider-search:focus-within { box-shadow:0 0 0 3px #285ca825; }
[theme-mode=dark] .provider-search:focus-within { box-shadow:0 0 0 3px #9dbdff33; }
.provider-search input {
  width:100%; min-width:0; appearance:none; background:none; border:0; outline:none;
  padding:0; color:var(--kx-ink); font:400 13px/20px var(--kx-font);
}
.provider-search input::placeholder { color:var(--kx-note); }
.provider-list button:not(.t-button) {
  width:100%; border:0; background:transparent; font:inherit; color:inherit; cursor:pointer; text-align:left;
}
.provider-list .add-provider:not(.t-button) { border:1px solid var(--kx-line); justify-content:center; }
.provider-list__scroll { overflow-y:auto; overscroll-behavior:contain; scrollbar-gutter:auto; }
.provider-group h4 { display:flex; gap:6px; margin:20px 8px 8px; font:500 12px/18px var(--kx-font); color:var(--kx-sub); }
.provider-group ul { list-style:none; margin:0; padding:0; }
.provider-list .provider-row__main:not(.t-button) { height:40px; }
.provider-row__text, .catalog-row span { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
.provider-row__text strong { font-weight:400; }
.provider-list .catalog-row:not(.t-button) { color:var(--kx-sub); }
.catalog-row :deep(.t-icon-add), .state-dot { margin-left:auto; }
.provider-list :deep(svg) { flex:none; }
.state-dot {
  flex:none; width:8px; height:8px; box-sizing:border-box; border-radius:50%; border:1px solid var(--kx-sub);
}
.state-dot.enabled { border-color:var(--kx-jade); background:var(--kx-jade); }
.provider-list button:not(.t-button):disabled { opacity:.46; cursor:not-allowed; }
.provider-list button:not(.t-button):enabled:hover { background:var(--kx-hover); }
.provider-list .is-selected button:not(.t-button) { background:var(--kx-on); }
.provider-list button:focus-visible { outline:2px solid var(--kx-key); outline-offset:-3px; }
.provider-list__empty { display:grid; justify-items:start; gap:8px; padding:20px 8px; color:var(--kx-sub); font-size:var(--app-text-sm); }
@media (max-width:965px) {
  .provider-list { border:0; border-bottom:1px solid var(--kx-line); max-height:240px; }
  .provider-list__head h2 { padding-right:44px; }
}
@media (max-width:720px) {
  .provider-list { max-height:196px; padding:16px; }
  .provider-list button:not(.t-button) { min-height:44px; }
}
</style>
