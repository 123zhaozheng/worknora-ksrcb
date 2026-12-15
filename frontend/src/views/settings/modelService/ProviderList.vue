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
  providers?: ModelProviderOption[]
  selectedId?: string
  disabled?: boolean
  togglingIds?: string[]
}>(), { providers: () => [], selectedId: '', disabled: false, togglingIds: () => [] })

const emit = defineEmits<{
  select: [id: string]
  toggle: [connection: Connection, enabled: boolean]
  add: []
  'add-provider': [provider: string]
}>()

const { locale } = useI18n()

const copy = {
  title: '服务商',
  search: '搜索服务商、地址或模型',
  searchLabel: '搜索服务商',
  enabled: '已启用',
  disabled: '未启用',
  catalog: '厂商目录',
  catalogHint: '选择厂商新建连接',
  empty: '暂无服务商连接',
  emptyHint: '可从厂商目录选择，或添加自定义服务商。',
  noMatch: '没有匹配的服务商',
  clear: '清除搜索',
  add: '添加自定义服务商',
  addCatalogProvider: (name: string) => `使用 ${name} 新建连接`,
  unnamed: '未命名服务商',
  local: '本地',
  readonly: '本地连接为只读',
  toggleLabel: (name: string, enabled: boolean) => `${enabled ? '停用' : '启用'} ${name}`,
  modelCount: (count: number) => `${count} 个模型`,
} as const

const query = ref('')

function nameOf(connection: Connection) {
  return connection.display_name.trim() || copy.unnamed
}

function hostOf(baseUrl: string) {
  const raw = baseUrl.trim().replace(/\/+$/, '')
  if (!raw) return copy.local
  try {
    return new URL(raw).host || raw
  } catch {
    return raw
  }
}

function modelCount(connection: ListConnection) {
  return connection.models.length + (connection.legacyModels?.length ?? 0)
}

function hintOf(connection: ListConnection) {
  const host = hostOf(connection.base_url)
  const name = nameOf(connection)
  if (host === copy.local || name.toLowerCase().includes(host.toLowerCase())) {
    return copy.modelCount(modelCount(connection))
  }
  return host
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
    return [nameOf(connection), connection.provider, connection.base_url, hostOf(connection.base_url), ...models, ...legacy]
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
  { key: 'enabled', label: copy.enabled, items: filtered.value.filter(connection => connection.enabled) },
  { key: 'disabled', label: copy.disabled, items: filtered.value.filter(connection => !connection.enabled) },
].filter(group => group.items.length))

function onToggle(connection: Connection, value: unknown) {
  emit('toggle', connection, value === true)
}
</script>

<template>
  <aside class="provider-list" aria-label="服务商列表">
    <div class="provider-list__head">
      <div class="provider-list__title">
        <h3>{{ copy.title }}</h3>
        <span>{{ connections.length }}</span>
      </div>
      <label class="provider-search">
        <t-icon name="search" size="16px" aria-hidden="true" />
        <input v-model="query" type="search" autocomplete="off" :placeholder="copy.search"
          :aria-label="copy.searchLabel" :disabled="!connections.length && !providers.length" />
      </label>
    </div>

    <div v-if="!connections.length && !providers.length" class="provider-list__empty">
      <t-icon name="server" size="20px" aria-hidden="true" />
      <strong>{{ copy.empty }}</strong>
      <span>{{ copy.emptyHint }}</span>
      <t-button size="small" variant="outline" theme="default" :disabled="disabled" @click="emit('add')">
        <template #icon><t-icon name="add" /></template>{{ copy.add }}
      </t-button>
    </div>

    <div v-else-if="!filtered.length && !filteredProviders.length" class="provider-list__empty">
      <t-icon name="search" size="20px" aria-hidden="true" />
      <strong>{{ copy.noMatch }}</strong>
      <t-button variant="text" size="small" @click="query = ''">{{ copy.clear }}</t-button>
    </div>

    <div v-else class="provider-list__scroll">
      <p v-if="!connections.length" class="provider-list__hint">{{ copy.emptyHint }}</p>
      <section v-for="group in groups" :key="group.key" class="provider-group">
        <h4>{{ group.label }}<span>{{ group.items.length }}</span></h4>
        <ul>
          <li v-for="item in group.items" :key="item.id" class="provider-row" :class="{ 'is-selected': item.id === selectedId }">
            <button type="button" class="provider-row__main" :title="nameOf(item)"
              :aria-current="item.id === selectedId ? 'true' : undefined" @click="emit('select', item.id)">
              <BankModelIcon :provider="item.provider" :size="20" />
              <span class="provider-row__text">
                <strong>{{ nameOf(item) }}</strong>
                <small>{{ hintOf(item) }}</small>
              </span>
            </button>
            <t-switch size="small" :value="item.enabled" :loading="togglingIds.includes(item.id)"
              :disabled="disabled || !item.editable || togglingIds.includes(item.id)"
              :aria-label="copy.toggleLabel(nameOf(item), item.enabled)"
              :title="!item.editable ? copy.readonly : copy.toggleLabel(nameOf(item), item.enabled)"
              @change="(value: unknown) => onToggle(item, value)" />
          </li>
        </ul>
      </section>

      <section v-if="filteredProviders.length" class="provider-group provider-catalog"
        :aria-label="copy.catalog" :title="copy.catalogHint">
        <h4>{{ copy.catalog }}<span>{{ filteredProviders.length }}</span></h4>
        <ul>
          <li v-for="provider in filteredProviders" :key="provider.value">
            <button type="button" class="catalog-row" :disabled="disabled" :title="copy.addCatalogProvider(providerLabel(provider))"
              :aria-label="copy.addCatalogProvider(providerLabel(provider))" @click="emit('add-provider', provider.value)">
              <BankModelIcon :provider="provider.value" :size="18" />
              <span>{{ providerLabel(provider) }}</span>
              <t-icon name="add" size="14px" aria-hidden="true" />
            </button>
          </li>
        </ul>
      </section>
    </div>

    <t-button class="provider-list__add" block variant="outline" theme="default" :disabled="disabled" @click="emit('add')">
      <template #icon><t-icon name="add" /></template>{{ copy.add }}
    </t-button>
  </aside>
</template>

<style scoped>
.provider-list {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  overflow: hidden;
  padding: var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-xl);
  background: var(--app-bg);
  color: var(--app-ink);
}
.provider-list__head {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--app-space-2);
  min-width: 0;
}
.provider-list__title {
  display: flex;
  align-items: baseline;
  gap: var(--app-space-2);
  min-width: 0;
}
.provider-list__title h3 {
  min-width: 0;
  margin: 0;
  overflow: hidden;
  font-family: var(--app-font-serif);
  font-size: var(--app-text-lg);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.provider-list__title span {
  flex: none;
  color: var(--app-ink-3);
  font-size: var(--app-text-sm);
}
.provider-search {
  display: flex;
  align-items: center;
  gap: 6px;
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  min-height: 32px;
  overflow: hidden;
  padding: 0 var(--app-space-2);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
  color: var(--app-ink-3);
}
.provider-search:focus-within {
  outline: 2px solid var(--app-ink);
  outline-offset: 1px;
}
.provider-search input {
  flex: 1 1 0;
  width: 0;
  min-width: 0;
  border: 0;
  outline: 0;
  background: transparent;
  color: var(--app-ink);
  font: inherit;
  font-size: var(--app-text-sm);
}
.provider-search input::placeholder {
  color: var(--app-ink-3);
}
.provider-list__hint {
  margin: 0;
  overflow-wrap: anywhere;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.5;
}
.provider-list__scroll {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--app-space-3);
  min-width: 0;
  max-height: min(52vh, 480px);
  overflow-x: hidden;
  overflow-y: auto;
  padding-right: 2px;
}
.provider-group {
  min-width: 0;
}
.provider-group h4 {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  margin: 0 0 var(--app-space-1);
  color: var(--app-ink-3);
  font-size: var(--app-text-sm);
  font-weight: 500;
}
.provider-group h4::after {
  content: '';
  flex: 1;
  height: 1px;
  background: var(--app-line);
}
.provider-group ul {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 2px;
  min-width: 0;
  margin: 0;
  padding: 0;
  list-style: none;
}
.provider-group li {
  min-width: 0;
  max-width: 100%;
}
.provider-row {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
  padding: 2px 6px 2px 2px;
  border-radius: var(--app-radius-lg);
}
.provider-row:hover {
  background: var(--app-hover);
}
.provider-row.is-selected {
  background: var(--app-selected);
}
.provider-row__main {
  flex: 1 1 0;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  overflow: hidden;
  padding: var(--app-space-2);
  border: 0;
  border-radius: var(--app-radius-md);
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.provider-row__main:focus-visible,
.catalog-row:focus-visible {
  outline: 2px solid var(--app-ink);
  outline-offset: -2px;
}
.provider-row :deep(.t-switch) {
  flex: none;
}
.provider-row__text {
  display: grid;
  flex: 1 1 auto;
  gap: 1px;
  min-width: 0;
  overflow: hidden;
}
.provider-row__text strong,
.provider-row__text small {
  display: block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.provider-row__text strong {
  font-size: var(--app-text-base);
  font-weight: 500;
}
.provider-row__text small {
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}
.catalog-row {
  box-sizing: border-box;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-height: 32px;
  overflow: hidden;
  padding: 0 var(--app-space-2);
  border: 0;
  border-radius: var(--app-radius-md);
  background: transparent;
  color: var(--app-ink-2);
  font: inherit;
  font-size: var(--app-text-sm);
  text-align: left;
  cursor: pointer;
}
.catalog-row span {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.catalog-row :deep(.t-icon) {
  flex: none;
}
.catalog-row:hover:enabled {
  background: var(--app-hover);
  color: var(--app-ink);
}
.catalog-row:disabled {
  opacity: .5;
  cursor: default;
}
.provider-list__empty {
  display: grid;
  justify-items: center;
  gap: var(--app-space-2);
  min-width: 0;
  padding: var(--app-space-6) var(--app-space-3);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  text-align: center;
  overflow-wrap: anywhere;
}
.provider-list__empty strong {
  color: var(--app-ink);
  font-size: var(--app-text-base);
  font-weight: 500;
}
.provider-list__add {
  width: 100%;
  min-height: var(--app-control-h);
}
@container (max-width: 660px) {
  .provider-list__scroll {
    max-height: 280px;
  }
}
@media (max-width: 720px) {
  .provider-search,
  .provider-row__main,
  .catalog-row,
  .provider-list__add {
    min-height: 44px;
  }
}
</style>
