<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useModelProvidersStore } from '@/stores/modelProviders'
import {
  isBuiltinGenericProvider,
  modelFamilyIcon,
  normalizeProviderId,
  modelLobeIcon,
  providerLobeIcon,
  validBackendIcon,
} from './providerIcons'

const props = withDefaults(defineProps<{
  provider?: string
  model?: string
  /** Explicit backend catalog / custom icon; ignored when lobe has a brand. */
  icon?: string
  /** Model-row mode: match the real model family before the provider brand. */
  family?: boolean
  size?: number
}>(), { family: false, size: 18 })

const failed = ref('')
const maskId = 'model-brand-' + useId()
const mark = computed(() => {
  const provider = props.provider?.trim()
  // Only model rows may prefer a family over the gateway's own identity.
  const family = props.family ? modelFamilyIcon(props.model) : !provider && modelLobeIcon(props.model)
  return family || providerLobeIcon(provider)
})
const logo = computed(() => {
  if (mark.value) return mark.value
  const provider = props.provider?.trim()
  const explicit = validBackendIcon(props.icon)
  if (explicit || !provider || isBuiltinGenericProvider(provider)) return explicit
  try {
    return validBackendIcon(useModelProvidersStore().iconFor(provider))
  } catch {
    return ''
  }
})

// These catalog marks have opaque white letters or counters. Use their
// inverse luminance as coverage so those details stay transparent.
const cutout = computed(() => !mark.value && ['gpustack', 'litellm', 'pinecone', 'requesty', 'weknoracloud']
  .includes(normalizeProviderId(props.provider)))
</script>

<template>
  <svg class="bank-brand" aria-hidden="true" focusable="false" :width="size" :height="size" viewBox="0 0 24 24">
    <template v-if="logo && logo !== failed">
      <mask :id="maskId" :mask-type="cutout ? 'luminance' : 'alpha'">
        <image :href="logo" width="24" height="24" :class="{ cutout }" @error="failed = logo" />
      </mask>
      <rect width="24" height="24" fill="currentColor" :mask="'url(#' + maskId + ')'" />
    </template>
    <g v-else fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round">
      <!-- A model without a recognizable family is not a gateway. -->
      <path v-if="family" d="M12 2.5 21 7.4v9.2l-9 4.9-9-4.9V7.4ZM3 7.4l9 4.9 9-4.9M12 12.3v9.2M7.5 5l9 4.9" />
      <template v-else>
        <rect x="3" y="4" width="18" height="7" rx="2" />
        <rect x="3" y="13" width="18" height="7" rx="2" />
        <path d="M7 7.5h1m-1 9h1" />
      </template>
    </g>
  </svg>
</template>

<style scoped>
.bank-brand { flex: none; vertical-align: middle; pointer-events: none; }
.cutout { filter: grayscale(1) invert(1) brightness(3); }
</style>
