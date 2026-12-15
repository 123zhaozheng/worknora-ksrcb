<script setup lang="ts">
import { computed, ref } from 'vue'
import { useModelProvidersStore } from '@/stores/modelProviders'
import {
  isBuiltinGenericProvider,
  modelLobeIcon,
  providerLobeIcon,
  validBackendIcon,
} from './providerIcons'

const props = withDefaults(defineProps<{
  provider?: string
  model?: string
  /** Explicit backend catalog / custom icon; ignored when lobe has a brand. */
  icon?: string
  size?: number
}>(), { size: 18 })

const failed = ref('')
const logo = computed(() => {
  const provider = props.provider?.trim() || ''
  if (!provider) {
    const byModel = modelLobeIcon(props.model)
    if (byModel) return byModel
    return validBackendIcon(props.icon) || undefined
  }

  // 1. Frontend lobe brand table wins (including over the backend generic
  //    icon for Cohere and similar vendors).
  const byProvider = providerLobeIcon(provider)
  if (byProvider) return byProvider

  // 2. Backend catalog icon (built-in embedded SVG or an overlay custom icon).
  //    A present provider id — `generic` and custom connections included —
  //    never falls back to the model name: a model called "gpt-4" on a
  //    generic gateway is not an OpenAI model. `generic` itself stays on the
  //    built-in generic mark unless the caller passes an explicit icon.
  const explicit = validBackendIcon(props.icon)
  if (explicit) return explicit
  if (!isBuiltinGenericProvider(provider)) {
    try {
      const fromStore = validBackendIcon(useModelProvidersStore().iconFor(provider))
      if (fromStore) return fromStore
    } catch {
      // No active Pinia (e.g. an isolated render) — use the generic fallback.
    }
  }

  // 3. Generic fallback rendered by the template.
  return undefined
})
</script>

<template>
  <img v-if="logo && logo !== failed" class="bank-brand" alt="" :width="size" :height="size" :src="logo"
    @error="failed = logo || ''" />
  <svg v-else class="bank-brand" aria-hidden="true" :width="size" :height="size" viewBox="0 0 24 24"
    fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round">
    <rect x="3" y="4" width="18" height="7" rx="2" />
    <rect x="3" y="13" width="18" height="7" rx="2" />
    <path d="M7 7.5h1m-1 9h1" />
  </svg>
</template>

<style scoped>
.bank-brand{flex:none;vertical-align:middle;object-fit:contain}
</style>
