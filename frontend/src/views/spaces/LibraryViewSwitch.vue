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
.library-view{--app-icon-button-width:32px;--app-icon-button-height:28px;display:inline-flex;flex:none;gap:2px;align-items:center;padding:1px;border:1px solid var(--app-line-strong);border-radius:var(--app-radius-sm);background:var(--app-surface)}
.library-view :deep([aria-pressed="true"]){color:var(--app-ink);background:var(--app-selected)}
@media(max-width:720px),(pointer:coarse){.library-view{--app-icon-button-width:44px;--app-icon-button-height:44px}}
</style>
