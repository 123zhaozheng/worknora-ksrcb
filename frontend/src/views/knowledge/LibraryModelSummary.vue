<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import BankModelIcon from '@/components/BankModelIcon.vue'
import { modelRows, type useLibraryModels } from './bankLibraryModels'

const props = defineProps<{ models: ReturnType<typeof useLibraryModels>; title: string; disabled: boolean }>()
const notice = ref<HTMLElement>()
const message = computed(() => props.models.failed ? '无法读取模型配置，请重试。' : props.models.blocked || props.models.change)
watch(message, value => {
  if (value && props.disabled) notice.value?.scrollIntoView({ block: 'nearest' })
}, { flush: 'post' })
</script>

<template>
  <section class="model-summary" :aria-label="title" :aria-busy="models.loading">
    <header>
      <strong>{{ title }}</strong>
      <button type="button" :disabled="disabled || models.loading" @click="models.refresh()">
        {{ models.loading ? '读取中…' : models.failed ? '重试' : '刷新' }}
      </button>
    </header>
    <dl v-if="models.usage">
      <div v-for="row in modelRows(models.usage)" :key="row.label">
        <dt>{{ row.label }}</dt>
        <dd>
          <BankModelIcon v-if="!row.unavailable && row.name !== '按召回顺序'" :provider="row.provider" :model="row.name" :size="15" />
          <span :title="row.name">{{ row.name }}</span>
          <small v-if="row.dimension">{{ row.dimension }}</small>
        </dd>
        <dd :class="{ 'is-unavailable': row.unavailable }">{{ row.source }}</dd>
      </div>
    </dl>
    <p v-if="message" ref="notice" :role="models.failed || models.blocked ? 'alert' : 'status'">{{ message }}</p>
  </section>
</template>

<style scoped>
.model-summary{min-width:0;padding:var(--app-space-2) var(--app-space-3);border-radius:var(--app-radius-lg);background:var(--app-bg);font-size:var(--app-text-sm);line-height:1.6;color:var(--app-ink-2)}
header,dd{display:flex;align-items:center;gap:var(--app-space-2)}
header{justify-content:space-between}
strong{font-weight:500;color:var(--app-ink);font-size:var(--app-text-md)}
header button{background:none;border:0;padding:var(--app-space-1) 0;color:inherit;font:inherit;cursor:pointer}
header button:hover:not(:disabled){color:var(--app-ink);text-decoration:underline}
header button:disabled{cursor:default}
dl,dd{margin:0}
dl>div{display:grid;grid-template-columns:5em minmax(0,1fr) auto;gap:var(--app-space-2);align-items:center;padding-block:2px}
dd{min-width:0}
dd span{white-space:nowrap;overflow:hidden;text-overflow:ellipsis;color:var(--app-ink)}
small{white-space:nowrap;font:inherit;font-variant-numeric:tabular-nums}
p{margin:var(--app-space-1) 0 0;overflow-wrap:anywhere}
.is-unavailable,[role=status]{color:var(--app-status-pending)}
[role=alert]{color:var(--app-status-danger)}
@media(max-width:400px){
  .model-summary{padding-inline:var(--app-space-2)}
  dl>div,dd{gap:var(--app-space-1)}
}
</style>
