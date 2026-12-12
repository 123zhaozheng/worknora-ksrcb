<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { RequestStatus } from '@/api/bankSpace'
import StatusBadge from '@/components/bank/StatusBadge.vue'

defineProps<{ status: RequestStatus; label?: string }>()
const { t } = useI18n()
</script>
<template>
  <StatusBadge :label="label || (status === 'pending' ? '审批中' : t(`bankSpace.status.${status}`))" />
</template>
