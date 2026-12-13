<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { bankSpace } from '@/api/bankSpace'
import StatusBadge from './StatusBadge.vue'
import { useNotices } from './documentNotices'

const props = defineProps<{ id: string; reader?: boolean; completed?: boolean; updatedAt?: string }>()
const { state, notice } = useNotices(() => props.id)
const saving = ref(false)
const error = ref('')
const review = computed(() => notice.value?.review)
const editable = computed(() => props.reader && props.updatedAt && state?.access()?.can_edit && !state.access()?.native_only)
const scanHelp = '仅检查已解析文本。身份证号需通过出生日期和校验位检查，银行卡号需通过 Luhn 校验。命中仅供核对，未命中仍可能有遗漏。'
const scan = computed(() => {
  const result = notice.value?.sensitive
  if (!result) return ''
  const messages: string[] = []
  if (result.identity) messages.push(`疑似身份证号 ${result.identity} 处`)
  if (result.bank_card) messages.push(`疑似银行卡号 ${result.bank_card} 处`)
  if (result.status === 'failed') messages.push('敏感信息扫描失败')
  if (result.status === 'partial') messages.push('敏感信息扫描不完整')
  if (result.status === 'pending') messages.push('等待解析后扫描')
  if (props.reader && result.status === 'complete' && !messages.length) messages.push('已扫描解析文本，未发现疑似号码')
  return messages.join(' · ')
})
watch(() => props.id, () => { error.value = '' })

async function save(change: { classification: string } | { reviewed: true }) {
  const row = notice.value
  if (!row || !editable.value || !props.updatedAt || !state || saving.value) return
  const kb = state.kb(), id = props.id
  saving.value = true
  error.value = ''
  try {
    await bankSpace.mark(kb, id, { revision: row.revision, config_revision: row.config_revision, updated_at: props.updatedAt, ...change })
    if (kb === state.kb()) state.refresh(id)
  } catch {
    if (kb === state.kb() && id === props.id) {
      error.value = '保存失败，请重新打开文档并核对最新设置。'
      state.refresh(id)
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <span v-if="notice || error || (reader && state?.failed.value)" class="document-notices">
    <template v-if="notice?.classification !== undefined">
      <label v-if="editable" class="level">密级
        <select :value="notice.classification" :disabled="saving" @change="save({ classification: ($event.target as HTMLSelectElement).value })">
          <option value="">未标注</option>
          <option v-for="label in state?.access()?.labels" :key="label" :value="label">{{ label }}</option>
        </select>
      </label>
      <StatusBadge v-else :label="notice.classification || '未标注'" :title="`密级 · ${notice.classification || '未标注'}`" />
    </template>
    <StatusBadge v-if="review?.overdue" label="周期复核逾期" :title="`应于 ${review.next} 前复核`" />
    <template v-if="reader && review">
      <span v-if="review.owner">责任人 {{ review.owner }}</span>
      <span>上次复核 {{ review.last || '—' }}</span>
      <span>下次复核 {{ review.next || '—' }}</span>
      <button v-if="editable && completed" type="button" :disabled="saving" @click="save({ reviewed: true })">确认已复核</button>
    </template>
    <template v-if="scan">
      <span class="scan" :class="{ warning: notice?.sensitive?.status !== 'complete' || notice?.sensitive?.identity || notice?.sensitive?.bank_card }"
        :title="reader ? undefined : scanHelp" role="status">{{ scan }}</span>
      <span v-if="reader" class="scan-help">{{ scanHelp }}</span>
    </template>
    <span v-if="error" role="alert">{{ error }}</span>
    <button v-if="reader && state?.failed.value" type="button" @click="state.refresh()">治理提示加载失败，重试</button>
  </span>
</template>

<style scoped>
.document-notices,.level{display:flex;flex-wrap:wrap;align-items:center;gap:var(--app-space-1) var(--app-space-2);font-size:var(--app-text-sm);color:var(--app-ink-2);line-height:1.6;white-space:normal}
.document-notices:empty{display:none}
select,button{border:1px solid var(--app-line-strong);color:var(--app-ink);border-radius:var(--app-radius-sm);background:var(--app-bg);font:inherit;cursor:pointer;min-height:26px;padding:0 var(--app-space-2)}
.warning,[role=alert]{color:var(--app-status-pending)}
.scan{overflow-wrap:anywhere}
.scan-help{flex-basis:100%;font-size:var(--app-text-sm);color:var(--app-ink-2)}
@media print{button{display:none}}
</style>
