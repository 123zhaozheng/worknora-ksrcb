<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import BrandMark from '@/components/BrandMark.vue'
const { t } = useI18n()
</script>

<template>
  <div class="auth-brand">
    <span class="auth-brand__mark"><BrandMark /></span>
    <span>{{ t('bankAdmin.brand.name') }}</span>
  </div>
</template>

<style scoped>
.auth-brand {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--app-ink);
}
.auth-brand__mark {
  display: grid;
  place-items: center;
  flex: none;
  width: 36px;
  height: 36px;
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  background: var(--app-sidebar);
}
.auth-brand :deep(.brand-mark) { width: 23px; height: 23px; }
.auth-brand :deep(.brand-mark *) { animation: none; }
</style>
