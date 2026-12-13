<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { ModelConfig } from '@/api/model'
import BankModelIcon from '@/components/BankModelIcon.vue'
import ModelCheckStatus from './ModelCheckStatus.vue'
import { matchesBuiltin } from './bankModelCandidates'
import { modelName, purposes, type BankModelState } from './bankModelPolicy'
import { additions, type ReleaseItem } from './bankModelRelease'

const props = defineProps<{ state: BankModelState; models: ModelConfig[]; items: ReleaseItem[] }>()
defineEmits<{ edit: [id: string]; remove: [id: string]; refresh: []; more: []; clear: [] }>()
const status = ref('')
const entries = computed(() => props.items.map(item => ({
  item,
  purpose: purposes.find(purpose => purpose.type === item.type)!,
  matches: props.models.filter(model => matchesBuiltin(item, model)),
})))
const fragment = computed(() => additions(entries.value.filter(entry => !entry.matches.length).map(entry => entry.item)))
watch(fragment, () => { status.value = '' })
async function copy() {
  const text = fragment.value
  try {
    await navigator.clipboard.writeText(text)
    if (fragment.value === text) status.value = '已复制增量片段'
  } catch {
    status.value = '请展开片段，选中后手动复制。'
  }
}
</script>

<template>
  <section class="release" aria-label="全行配置清单">
    <header>
      <h3>全行配置清单</h3>
      <button type="button" @click="$emit('more')">继续添加</button>
      <button type="button" :disabled="state.busy" @click="$emit('refresh')">刷新内置项</button>
      <button type="button" @click="$emit('clear')">收起并清空</button>
    </header>
    <p>已清除本次密钥。清单仅在本页保留，清空不影响已部署模型和三槽草稿。</p>
    <article v-for="{ item, purpose, matches } in entries" :key="item.id" class="release-item">
      <div class="item-info">
        <BankModelIcon :provider="item.provider" :model="item.name" />
        <span>{{ purpose.label }}</span>
        <strong>{{ item.name }}</strong>
        <span v-if="item.dimension">{{ item.dimension }} 维</span>
        <button class="remove" type="button" :aria-label="`移除 ${item.name}`" @click="$emit('remove', item.id)">移除</button>
      </div>
      <p>{{ item.provider }} · {{ item.base }}</p>
      <div v-if="!matches.length" class="pending">待部署 · 请先将增量片段交给部署人员</div>
      <div v-for="model in matches" :key="model.id" class="match">
        <span :title="model.id">{{ modelName(model) }}{{ matches.length > 1 ? ` · ${model.id}` : '' }}</span>
        <ModelCheckStatus :state="state" :id="model.id!" compact />
        <button type="button" :disabled="state.busy" @click="$emit('edit', model.id!)">
          {{ model.credentials?.api_key?.configured ? '编辑配置' : '配置凭据' }}
        </button>
        <button type="button" :disabled="state.busy || !state.policy || !!state.error ||
          !model.credentials?.api_key?.configured" @click="state.check(model.id!)">检测</button>
        <button type="button" class="stage" :disabled="state.busy || !!state.error ||
          !model.credentials?.api_key?.configured || state.draft[purpose.key] === model.id || !state.eligible(purpose, model)"
          @click="state.draft[purpose.key] = model.id!">
          {{ state.draft[purpose.key] !== model.id ? '设为全行默认' : state.policy?.defaults[purpose.key] === model.id ? '全行默认' : '待保存' }}
        </button>
      </div>
    </article>
    <template v-if="fragment">
      <p>仅追加到完整模板的 <code>builtin_models</code> 下。请勿覆盖原文件。核对 ID 后在维护窗口部署，再刷新内置项。</p>
      <div class="export">
        <button type="button" @click="copy">复制无密钥增量片段</button>
        <span role="status">{{ status }}</span>
      </div>
      <details>
        <summary>查看 YAML 片段</summary>
        <pre>{{ fragment }}</pre>
      </details>
    </template>
    <p v-if="entries.some(entry => entry.matches.length)">逐项配置专用凭据并检测。“设为全行默认”只更新上方草稿，核对三槽后点击“保存默认”。</p>
  </section>
</template>

<style scoped>
.release { margin-top:var(--app-space-4); display:grid; grid-template-columns:minmax(0,1fr); gap:8px; padding:16px;
  border-radius:var(--app-radius-xl); background:var(--app-surface); border:1px solid var(--app-line);
  color:var(--app-ink-2); font-size:var(--app-text-sm); line-height:1.65; overflow-wrap:anywhere }
header,.item-info,.match,.export { display:flex; align-items:center; flex-wrap:wrap; gap:8px }
h3,p { margin:0 }
h3,strong { font-weight:600; color:var(--app-ink); font-size:var(--app-text-base) }
h3,.match>span:first-child { margin-right:auto }
article { padding:10px 0; display:grid; gap:4px; border-top:1px solid var(--app-line) }
.match { margin-top:4px }
.pending { color:var(--app-warning-ink, #85501e) }
button { font:inherit; color:var(--app-ink); cursor:pointer; background:var(--app-bg); border-radius:var(--app-radius-md);
  border:1px solid var(--app-line-strong); min-height:28px; padding:2px 9px }
button:hover:enabled { background:var(--app-hover) }
button:disabled { opacity:.55; cursor:default }
.remove { margin-left:auto; background:transparent; border:0 }
summary { cursor:pointer }
pre { margin:8px 0 0; background:var(--app-bg); padding:12px; border-radius:var(--app-radius-md); overflow:auto; max-height:240px }
</style>
