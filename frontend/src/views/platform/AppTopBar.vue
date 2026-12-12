<script setup lang="ts">
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import NotificationBell from '@/components/bank/NotificationBell.vue'
import { requestSearch, shortcutKey } from '@/views/home/searchFocus'

const props = defineProps<{ compact?: boolean; folded?: boolean }>()
const route = useRoute()
const { t } = useI18n()
</script>

<template>
  <div class="topbar" :class="{ 'topbar--compact': compact, 'topbar--folded': folded }" role="group" :aria-label="t('bankHome.topbar.label')">
    <button v-if="route.name !== 'home'" type="button" class="topbar__btn" aria-haspopup="dialog" aria-controls="knowledge-search"
      :aria-label="t('bankHome.topbar.search')" :title="`${t('bankHome.topbar.search')}  ${shortcutKey}`" @click="requestSearch()">
      <t-icon name="search" size="18px" />
    </button>
    <NotificationBell :compact="props.compact" />
  </div>
</template>

<style scoped>
.topbar{display:flex;align-items:center;flex:none;margin-left:auto}
.topbar--folded{margin-left:0;flex-direction:column}
.topbar__btn{display:grid;place-items:center;width:36px;height:36px;padding:0;border:0;border-radius:var(--app-radius-md);background:transparent;color:var(--app-ink-2);cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out),color var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-instant) var(--app-ease-out)}
.topbar__btn:hover{background:var(--app-hover);color:var(--app-ink)}
.topbar__btn:active{transform:scale(.94)}
.topbar__btn:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.topbar--compact .topbar__btn{width:44px;height:44px}
@media (prefers-reduced-motion:reduce){.topbar__btn{transition:none}}
</style>
