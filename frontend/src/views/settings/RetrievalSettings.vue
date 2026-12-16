<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { get, put } from '@/utils/request'
import { listModels } from '@/api/model'
import { modelName, type ModelPolicy } from './bankModelPolicy'

defineEmits<{ models: [] }>()

const endpoint = '/api/v1/bank/space/admin/retrieval'
const modes = { hybrid: '混合', keyword: '关键词', vector: '向量' } as const
const fields = [
  { key: 'recall', label: '召回深度', min: 10, max: 100, step: 1 },
  { key: 'top_k', label: '保留条数', min: 1, max: 10, step: 1 },
  { key: 'threshold', label: '重排阈值', min: 0, max: 1, step: 0.01 },
] as const
type Field = typeof fields[number]
type Options = { mode: keyof typeof modes; rerank: boolean; recall: number; top_k: number; threshold: number }
type Settings = Options & { revision: number }
type Reply<T> = { success: boolean; data: T }
const initial: Options = { mode: 'hybrid', recall: 10, rerank: true, top_k: 10, threshold: 0.2 }
const draft = reactive<Options>({ ...initial })
const saved = ref<Settings>()
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const models = ref<{ rerank: string; embedding: string }>()
const modelError = ref(false)
const lifetime = new AbortController()
const keys = Object.keys(initial) as (keyof Options)[]
const dirty = computed(() => !!saved.value && keys.some(key => draft[key] !== saved.value![key]))
const atInitial = computed(() => keys.every(key => draft[key] === initial[key]))
const disabled = computed(() => loading.value || saving.value || !!error.value)
const invalid = computed(() => fields.find(field => !validField(draft, field)))
const canSave = computed(() => dirty.value && !disabled.value && !invalid.value)

function validField(settings: Options, field: Field) {
  const value = settings[field.key]
  return Number.isFinite(value) && value >= field.min && value <= field.max &&
    (field.key === 'threshold' || Number.isInteger(value))
}

function reset() {
  if (saved.value && !saving.value) {
    const { mode, rerank, recall, top_k, threshold } = saved.value
    Object.assign(draft, { mode, rerank, recall, top_k, threshold })
  }
}

function restore() {
  if (!disabled.value) Object.assign(draft, initial)
}

function adopt(reply: Reply<Settings>) {
  const data = reply?.data
  if (reply?.success !== true || !data || !Number.isSafeInteger(data.revision) || data.revision < 0 ||
      !Object.hasOwn(modes, data.mode) || typeof data.rerank !== 'boolean' ||
      !fields.every(field => validField(data, field))) throw new Error()
  const { mode, rerank, recall, top_k, threshold } = data
  saved.value = { revision: data.revision, mode, rerank, recall, top_k, threshold }
  Object.assign(draft, { mode, rerank, recall, top_k, threshold })
}

async function load() {
  if (saving.value) return
  loading.value = true
  error.value = ''
  try {
    const reply = await get<Reply<Settings>>(endpoint, { signal: lifetime.signal })
    if (!lifetime.signal.aborted) adopt(reply)
  } catch {
    if (!lifetime.signal.aborted) error.value = '未能读取检索设置，请重新加载。'
  } finally {
    if (!lifetime.signal.aborted) loading.value = false
  }
}

async function save() {
  if (!canSave.value || !saved.value) return
  saving.value = true
  try {
    const reply = await put<Reply<Settings>>(endpoint, { revision: saved.value.revision, ...draft })
    if (lifetime.signal.aborted) return
    adopt(reply)
    MessagePlugin.success('检索设置已保存')
  } catch (reason: any) {
    if (lifetime.signal.aborted) return
    error.value = reason?.status === 409 || reason?.$httpStatus === 409
      ? '其他管理员已更新检索设置。请重新加载最新配置后再修改。'
      : '未能确认保存结果，请重新加载后核对。'
  } finally {
    if (!lifetime.signal.aborted) saving.value = false
  }
}

async function loadModels() {
  modelError.value = false
  try {
    const [reply, list] = await Promise.all([
      get<Reply<ModelPolicy>>('/api/v1/bank/space/admin/model-policy', { signal: lifetime.signal }),
      listModels(),
    ])
    if (lifetime.signal.aborted) return
    const defaults = reply?.data?.defaults
    if (reply?.success !== true || !defaults || typeof defaults.embedding !== 'string' ||
        typeof defaults.rerank !== 'string') throw new Error()
    function describe(id: string, type: 'Embedding' | 'Rerank') {
      if (!id) return '未配置'
      const model = list.find(item => item.id === id && item.type === type && item.is_builtin === true)
      if (!model) return '原模型不可用'
      const dimension = model.parameters.embedding_parameters?.dimension
      const suffix = type === 'Embedding' ? ` · ${dimension ? `${dimension} 维` : '维度未知'}` : ''
      return modelName(model) + suffix + (model.status === 'active' ? '' : ' · 不可用')
    }
    models.value = { embedding: describe(defaults.embedding, 'Embedding'), rerank: describe(defaults.rerank, 'Rerank') }
  } catch {
    if (!lifetime.signal.aborted) modelError.value = true
  }
}

let pendingLeave: Promise<boolean> | undefined
function confirmLeave() {
  if (saving.value) return false
  if (!dirty.value) return true
  if (pendingLeave) return pendingLeave
  pendingLeave = new Promise<boolean>(resolve => {
    const dialog = DialogPlugin.confirm({
      header: '放弃未保存的检索设置？', body: '离开后，本次修改将丢失。',
      confirmBtn: '放弃修改', cancelBtn: '继续编辑',
      onConfirm: () => finish(true), onClose: () => finish(false),
    })
    function finish(leave: boolean) {
      pendingLeave = undefined
      resolve(leave)
      dialog.destroy()
    }
  })
  return pendingLeave
}

onMounted(() => { void load(); void loadModels() })
onBeforeUnmount(() => lifetime.abort())
defineExpose({ dirty, saving, reset, confirmLeave })
</script>

<template>
  <section class="bank-settings retrieval" aria-labelledby="retrieval-title">
    <header class="retrieval-head">
      <h2 id="retrieval-title">检索设置</h2>
      <p>仅作用于昆小知首页问答。标题独立检索，不受下方正文检索参数影响。</p>
    </header>
    <div v-if="error" class="notice" role="alert">
      <span>{{ error }}{{ dirty ? '重新加载将丢弃当前草稿。' : '' }}</span>
      <button id="retrieval-reload" type="button" @click="load">重新加载</button>
    </div>
    <div v-if="loading" class="bank-state" role="status">正在加载检索设置…</div>
    <form v-else-if="saved" novalidate @submit.prevent="save">
      <div class="bank-group">
        <div class="bank-row mode-row">
          <div class="bank-row__text">
            <span id="retrieval-mode-label" class="bank-row__title">检索方式</span>
            <span class="bank-row__desc">{{ draft.mode === 'hybrid' ? '结合关键词匹配和向量语义检索。' :
              draft.mode === 'keyword' ? '通过关键词匹配正文。' : '通过向量匹配语义相近的正文。' }}</span>
          </div>
          <div class="modes" role="radiogroup" aria-labelledby="retrieval-mode-label">
            <label v-for="(label, mode) in modes" :key="mode">
              <input v-model="draft.mode" type="radio" name="mode" :value="mode" :disabled="disabled" />
              <span>{{ label }}</span>
            </label>
          </div>
        </div>
        <div class="bank-row bank-row--inline">
          <div class="bank-row__text">
            <label class="bank-row__title" for="retrieval-rerank">启用重排</label>
            <span class="bank-row__desc">{{ draft.rerank ? '使用重排模型对候选片段重新评分。' : '按原召回顺序保留片段，召回深度和阈值暂不生效。' }}</span>
          </div>
          <input id="retrieval-rerank" v-model="draft.rerank" type="checkbox" role="switch" :disabled="disabled" />
        </div>
        <div v-for="field in fields" :key="field.key" class="bank-row bank-row--inline parameter-row">
          <div class="bank-row__text">
            <label class="bank-row__title" :for="`retrieval-${field.key}`">{{ field.label }}</label>
            <span :id="`hint-${field.key}`" class="bank-row__desc">
              <template v-if="field.key === 'recall'">仅开启重排时有效，最多重排 50 条。</template>
              <template v-else-if="field.key === 'top_k'">每组、每个检索词最多保留的片段数。</template>
              <template v-else>允许设为 0。无匹配时系统可能降低阈值或保留首条，并在答案中提示。</template>
            </span>
          </div>
          <div class="number-control">
            <input type="range" :aria-label="`调节${field.label}`" :min="field.min" :max="field.max" :step="field.step"
              :value="draft[field.key]" :disabled="disabled || (!draft.rerank && field.key !== 'top_k')"
              @input="draft[field.key] = ($event.target as HTMLInputElement).valueAsNumber" />
            <input :id="`retrieval-${field.key}`" v-model.number="draft[field.key]" type="number"
              :min="field.min" :max="field.max" :step="field.key === 'threshold' ? 'any' : 1"
              :aria-describedby="`hint-${field.key}`" :aria-invalid="!validField(draft, field)"
              :disabled="disabled || (!draft.rerank && field.key !== 'top_k')" required />
          </div>
        </div>
      </div>
      <div v-if="invalid" class="notice" role="alert">
        {{ invalid.label }}须为 {{ invalid.min }} 至 {{ invalid.max }} 之间的{{ invalid.key === 'threshold' ? '数值' : '整数' }}。
        {{ !draft.rerank && invalid.key !== 'top_k' ? '请开启重排后修正或撤销修改。' : '' }}
      </div>
      <details class="parameter-help">
        <summary>检索参数说明</summary>
        <p>召回深度（MatchCount）是上游召回预算，重排池最多 50 条，实际数量可能更少。</p>
        <p>保留条数（Top K）是每个向量模型分组、每个检索词在{{ draft.rerank ? '重排后' : '原召回顺序下' }}最多保留的片段数。</p>
      </details>
      <div class="model-heading">
        <h3>全行默认模型</h3>
        <button id="retrieval-models" type="button" :disabled="saving" @click="$emit('models')">
          前往模型服务更换<KxzIcon name="chevron-right" size="14px" aria-hidden="true" />
        </button>
      </div>
      <div v-if="modelError" class="notice" role="alert">
        未能读取全行默认模型
        <button type="button" @click="loadModels">重试</button>
      </div>
      <div v-else-if="models" class="bank-group model-summary">
        <div><span>重排</span><strong id="retrieval-rank-model" :title="models.rerank">{{ models.rerank }}</strong></div>
        <div><span>向量</span><strong id="retrieval-vector-model" :title="models.embedding">{{ models.embedding }}</strong></div>
      </div>
      <div v-else class="bank-state" role="status">正在读取全行默认模型…</div>
      <p class="risk">已有库沿用原向量绑定。直接更换向量模型或维度可能导致索引不兼容，请新建知识库并重新入库。</p>
      <footer>
        <button id="retrieval-restore" type="button" :disabled="disabled || atInitial" @click="restore">恢复初始值</button>
        <span v-if="dirty" role="status">尚未保存</span>
        <button id="retrieval-undo" type="button" :disabled="!dirty || saving || loading" @click="reset">撤销</button>
        <button id="retrieval-save" type="submit" :disabled="!canSave">{{ saving ? '保存中…' : '保存更改' }}</button>
      </footer>
    </form>
  </section>
</template>

<style scoped src="./bank/bankSettings.css"></style>
<style scoped>
.retrieval { font-size:var(--app-text-base); line-height:1.55 }
.retrieval-head { margin-bottom:var(--app-space-4); padding-right:var(--app-space-6) }
.retrieval-head p, .risk, .bank-row__desc, .notice, footer span {
  margin:0; font-size:var(--app-text-sm); color:var(--app-ink-2); line-height:1.6;
}
.bank-row { padding-block:var(--app-space-3) }
.bank-row__desc { display:block; margin-top:2px }
.parameter-help { margin-top: var(--app-space-2); color: var(--app-ink-2); font-size: var(--app-text-sm); }
.parameter-help summary { width: fit-content; padding-block: var(--app-space-1); cursor: pointer; }
.parameter-help p { margin: var(--app-space-1) 0; }
.parameter-help summary:focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: 2px; }
.number-control, .modes { flex:none; display:grid; width:248px; max-width:100%; align-items:center }
.modes { grid-template-columns:repeat(3,1fr); background:var(--app-hover); border-radius:var(--app-radius-md); padding:3px; box-sizing:border-box }
.modes label { position:relative }
.modes input { position:absolute; inset:0; width:100%; height:100%; opacity:0; margin:0; cursor:pointer }
.modes span { display:block; padding:4px; text-align:center; color:var(--app-ink-2); border-radius:var(--app-radius-sm) }
.modes input:checked + span { background:var(--app-bg); color:var(--app-ink); font-weight:500 }
.modes input:focus-visible + span, button:focus-visible, input:is([type=checkbox],[type=range]):focus-visible { outline:2px solid var(--app-focus-border); outline-offset:2px }
input { margin:0; accent-color:var(--app-ink); cursor:pointer }
input[type=checkbox] {
  appearance:none; flex:none; width:36px; height:20px; border-radius:var(--app-radius-pill);
  padding:3px; background:var(--app-line-strong); box-sizing:border-box;
}
input[type=checkbox]::before { display:block; content:''; width:14px; height:14px; border-radius:50%; background:var(--app-bg) }
input[type=checkbox]:checked { background:var(--app-ink) }
input[type=checkbox]:checked::before { transform:translateX(16px) }
.number-control { grid-template-columns:minmax(0,1fr) 76px; gap:var(--app-space-4) }
input[type=range] { width:100%; min-width:0 }
input[type=number] {
  box-sizing:border-box; width:100%; height:32px; border:1px solid var(--app-line-strong);
  border-radius:var(--app-radius-md); padding-inline:var(--app-space-2); background:var(--app-bg);
  color:var(--app-ink); font:inherit; font-variant-numeric:tabular-nums; text-align:center; cursor:text;
}
input[aria-invalid=true] { border-color:var(--app-status-danger) }
button { display:inline-flex; align-items:center; justify-content:center; border:0; padding:0; background:none; color:var(--app-ink); font:inherit; cursor:pointer }
button:hover:enabled { text-decoration:underline }
button:disabled, input:disabled:not([type=radio]), .modes input:disabled + span { opacity:.48; cursor:default }
.model-heading, .notice, footer { display:flex; align-items:center; gap:var(--app-space-3); flex-wrap:wrap }
.model-heading { justify-content:space-between; margin:var(--app-space-4) 0 var(--app-space-2) }
h3 { font-size:var(--app-text-base); margin:0; font-weight:600 }
.model-heading button { font-size:var(--app-text-sm); color:var(--app-ink-2) }
.model-summary { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)) }
.model-summary div { display:flex; align-items:center; gap:var(--app-space-3); padding:var(--app-space-3) var(--app-space-4) }
.model-summary div+div { border-left:1px solid var(--app-line) }
.model-summary span { flex:none; font-size:var(--app-text-sm); color:var(--app-ink-2) }
.model-summary strong { font-weight:500; overflow:hidden; white-space:nowrap; text-overflow:ellipsis }
.risk { margin-top:var(--app-space-2) }
.notice { padding:var(--app-space-2) 0 }
.notice button { text-decoration:underline }
footer { margin-top:var(--app-space-4); padding-top:var(--app-space-3); border-top:1px solid var(--app-line) }
footer button { min-height:32px }
#retrieval-restore { margin-right:auto; color:var(--app-ink-2) }
#retrieval-save { background:var(--app-ink); color:var(--app-bg); padding-inline:var(--app-space-4); border-radius:var(--app-radius-md) }
#retrieval-save:hover:enabled { opacity:.9; text-decoration:none }
@container bank-settings (max-width:660px) {
  .modes { width:100% }
  .number-control { width:34%; gap:var(--app-space-2) }
}
@container bank-settings (max-width:500px) {
  .number-control { width:76px; grid-template-columns:1fr }
  input[type=range] { display:none }
  .model-summary { grid-template-columns:minmax(0,1fr) }
  .model-summary div+div { border:0; border-top:1px solid var(--app-line) }
  footer span { order:-1; flex-basis:100% }
}

.retrieval-head h2 { margin: 0 0 4px; font-size: var(--app-page-title); line-height: 1.3; }
.model-heading > button { color: var(--app-focus-border); }
.risk { padding: 8px 12px; margin-top: 8px; border-radius: var(--app-radius-md); background: var(--app-sidebar); }
@container bank-settings (max-width: 540px) {
  .bank-row.parameter-row { flex-direction: column; }
}
</style>
