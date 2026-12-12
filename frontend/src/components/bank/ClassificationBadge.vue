<script setup lang="ts">
import StatusBadge from './StatusBadge.vue'
import { classificationOf } from './classification'

defineProps<{ source: unknown }>()
</script>
<template>
  <StatusBadge :label="classificationOf(source) || '未标注'" :title="`密级 · ${classificationOf(source) || '来源未标注密级'}`" />
</template>
