<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppIconButton from '@/components/AppIconButton.vue'

const view = defineModel<'list' | 'grid'>({ required: true })
const { t } = useI18n()
</script>

<template>
  <div class="library-view" role="group" :aria-label="t('bankHome.spaces.viewLabel')">
    <AppIconButton icon="view-list" size="16px" :label="t('bankHome.spaces.viewList')" :aria-pressed="view === 'list'" @click="view = 'list'" />
    <AppIconButton icon="view-module" size="16px" :label="t('bankHome.spaces.viewGrid')" :aria-pressed="view === 'grid'" @click="view = 'grid'" />
  </div>
</template>

<style scoped>
.library-view {
  --app-icon-button-width:32px;
  --app-icon-button-height:30px;
  display:inline-flex;
  flex:none;
  align-items:center;
  padding:2px;
  border:1px solid var(--kx-line);
  border-radius:var(--app-radius-lg);
  background:var(--kx-side);
}
.library-view :deep(button){border-radius:var(--app-radius-sm)}
:root[theme-mode] .library-view :deep(button[aria-pressed="true"]){
  color:var(--kx-ink);
  background:var(--kx-paper);
  box-shadow:0 1px 2px #1619160D;
}
@media(max-width:720px),(pointer:coarse){.library-view{--app-icon-button-width:44px;--app-icon-button-height:44px}}
</style>
