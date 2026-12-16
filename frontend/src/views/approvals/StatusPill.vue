<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { RequestStatus } from '@/api/bankSpace'
import StatusBadge from '@/components/bank/StatusBadge.vue'

defineProps<{ status: RequestStatus; label?: string; inline?: boolean }>()
const { t } = useI18n()
const tone = { pending: 'pending', approved: 'ok', rejected: 'danger', withdrawn: 'idle' } as const
</script>
<template>
  <StatusBadge :inline="inline" :tone="tone[status]" :label="label || t(`bankSpace.status.${status}`)" />
</template>
