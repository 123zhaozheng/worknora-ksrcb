<script setup lang="ts">
import StatusBadge from './StatusBadge.vue'
defineProps<{ tone: 'idle' | 'ok' | 'pending' | 'danger'; label: string }>()
</script>
<template>
  <StatusBadge class="share-state-dot" :tone="tone" :title="label"
    :label="tone === 'pending' ? '审批中' : label.startsWith('已授权') ? '已授权' : label" />
</template>
