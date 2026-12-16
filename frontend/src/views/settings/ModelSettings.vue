<template>
  <ModelServicePage ref="page" />
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import ModelServicePage from './modelService/ModelServicePage.vue'

const page = ref<InstanceType<typeof ModelServicePage>>()
defineExpose({
  dirty: computed(() => !!page.value?.dirty),
  saving: computed(() => !!page.value?.saving),
  reset: () => page.value?.reset(),
  confirmLeave: () => page.value?.confirmLeave() ?? true,
})
</script>
