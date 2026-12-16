<script setup lang="ts">
// Filters the current list only. Global search lives in the platform shell.
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'

defineProps<{ placeholder: string }>()
const query = defineModel<string>({ required: true })
const { t } = useI18n()
const field = ref<HTMLInputElement>()

function clear() {
  query.value = ''
  field.value?.focus()
}
function onKey(event: KeyboardEvent) {
  if (!event.isComposing && event.key === 'Escape' && query.value) {
    event.preventDefault()
    event.stopPropagation()
    clear()
  }
}
</script>

<template>
  <div class="list-search" role="search" :aria-label="placeholder" @click.self="field?.focus()">
    <KxzIcon name="search" size="16px" />
    <input ref="field" v-model="query" type="text" inputmode="search" :placeholder="placeholder" :aria-label="placeholder"
      autocomplete="off" @keydown="onKey" />
    <button v-if="query" type="button" :aria-label="t('bankHome.search.clear')" @click="clear">
      <KxzIcon name="close-circle" size="15px" />
    </button>
  </div>
</template>

<style scoped>
.list-search{display:flex;align-items:center;gap:var(--app-space-2);width:232px;min-width:0;height:var(--app-control-h);box-sizing:border-box;padding:0 var(--app-space-1) 0 var(--app-space-3);border:1px solid var(--app-line);border-radius:var(--app-radius-md);background:var(--app-surface);color:var(--app-ink-2);cursor:text;transition:border-color var(--app-motion-fast) var(--app-ease-out),box-shadow var(--app-motion-fast) var(--app-ease-out)}
.list-search>.t-icon{pointer-events:none;flex:none}
.list-search:hover{border-color:var(--app-line-strong)}
.list-search:focus-within{border-color:var(--app-focus-border);box-shadow:var(--app-field-focus);transition:none}
.list-search input{flex:1;min-width:0;height:100%;padding:0;appearance:none;border:0;outline:0;box-shadow:none;background:transparent;font:400 var(--app-text-base)/1.4 var(--app-font-family);color:var(--app-ink)}
.list-search input::placeholder{color:var(--app-ink-2)}
.list-search button{display:grid;place-items:center;flex:none;width:28px;height:28px;padding:0;border:0;background:none;color:var(--app-ink-2);border-radius:var(--app-radius-sm);cursor:pointer}
.list-search button:hover,.list-search button:focus-visible{color:var(--app-ink);background:var(--app-hover)}
@media(max-width:720px){.list-search{height:44px;padding-right:0}.list-search button{width:44px;height:44px}.list-search input{font-size:var(--app-text-xl)}}
</style>
