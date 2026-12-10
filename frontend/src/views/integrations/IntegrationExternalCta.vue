<template>
  <button
    type="button"
    class="ext-cta"
    :title="hint"
    @click="emit('click')"
  >
    <span class="ext-cta__badge" aria-hidden="true">
      <slot name="icon" />
    </span>
    <span class="ext-cta__label">{{ label }}</span>
    <span class="ext-cta__arrow-wrap" aria-hidden="true">
      <t-icon name="jump" class="ext-cta__arrow" />
    </span>
  </button>
</template>

<script setup lang="ts">
defineProps<{
  label: string
  hint?: string
}>()

const emit = defineEmits<{
  click: []
}>()
</script>
