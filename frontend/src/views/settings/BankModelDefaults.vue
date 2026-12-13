<script setup lang="ts">
import { computed } from 'vue'
import type { ModelConfig } from '@/api/model'
import { modelName, modelStatus, purposes, type BankModelState, type Purpose } from './bankModelPolicy'
import ModelCheckStatus from './ModelCheckStatus.vue'

const props = defineProps<{
  state: BankModelState
  models: ModelConfig[]
  connections: Map<string, string>
}>()
defineEmits<{ save: []; reload: [] }>()

const builtin = computed(() => props.models.filter(model => model.is_builtin && model.id))
const slots = computed(() => purposes.map(item => {
  const choices = builtin.value.filter(model => model.type === item.type)
  const saved = props.state.policy?.defaults[item.key]
  const selected = props.state.draft[item.key]
  return {
    ...item, saved, selected, choices,
    model: choices.find(model => model.id === selected),
    previous: choices.find(model => model.id === saved),
  }
}))

function optionText(item: Purpose, model: ModelConfig) {
  const dimension = model.parameters.embedding_parameters?.dimension
  const status = props.state.policy?.defaults[item.key] === model.id ? '当前默认'
    : model.status !== 'active' ? modelStatus(model.status)
      : props.state.eligible(item, model) ? '检测通过' : '需通过检测'
  return [modelName(model), dimension && `${dimension} 维`, props.connections.get(model.id!), status].filter(Boolean).join(' · ')
}
</script>

<template>
  <section class="bank-defaults" aria-label="全行默认模型">
    <header>
      <h3>全行默认</h3>
      <span v-if="state.policy" class="origin">{{ state.policy.origin === 'bank' ? '全行策略' : '部署模板' }}</span>
      <div v-if="state.policy && state.changes.length" class="save-actions">
        <t-button size="small" theme="default" variant="text" :disabled="state.saving"
          @click="state.draft = { ...state.policy.defaults }">撤销</t-button>
        <t-button size="small" :loading="state.saving" :disabled="!state.canSave" @click="$emit('save')">保存默认</t-button>
      </div>
    </header>
    <p v-if="state.error" class="issue" role="alert">
      {{ state.error }}
      <button type="button" @click="$emit('reload')">重新加载</button>
    </p>
    <p v-if="state.loading" role="status">正在读取全行配置…</p>
    <template v-else-if="state.policy">
      <p v-if="!slots.some(item => item.choices.length)" class="issue">
        未配置全行内置模型。请先部署内置模型模板，新增的工作区私有模型不能设为全行默认。
      </p>
      <div class="slot-grid">
        <article v-for="item in slots" :key="item.key" :class="{ changed: item.saved !== item.selected }">
          <div class="slot-header">
            <t-icon :name="item.icon" size="16px" aria-hidden="true" />
            <strong>{{ item.label }}</strong>
            <label v-if="item.choices.length" class="switch-model">
              {{ item.selected ? '更换' : '选择' }}<t-icon name="chevron-down" size="14px" aria-hidden="true" />
              <select v-model="state.draft[item.key]" :aria-label="`更换全行默认${item.label}模型`"
                :disabled="state.busy || !!state.error">
                <option v-if="!item.previous" :value="item.saved">{{ item.saved ? '原模型不可用' : '未配置' }}</option>
                <option v-for="model in item.choices" :key="model.id" :value="model.id"
                  :disabled="model.id !== item.saved && !state.eligible(item, model)">{{ optionText(item, model) }}</option>
              </select>
            </label>
          </div>
          <template v-if="item.model">
            <div class="slot-name" :title="modelName(item.model)">{{ modelName(item.model) }}</div>
            <div class="slot-info">
              <span :title="connections.get(item.selected)">{{ connections.get(item.selected) }}</span>
              <small v-if="item.key === 'embedding'">{{ item.model.parameters.embedding_parameters?.dimension ? `${item.model.parameters.embedding_parameters.dimension} 维` : '维度未知' }}</small>
            </div>
            <div class="slot-check">
              <ModelCheckStatus :state="state" :id="item.selected" />
              <button type="button" :disabled="state.saving || !!state.error || state.checking.has(item.selected)" :aria-label="`检测${item.label}模型`"
                @click="state.check(item.selected)">检测</button>
            </div>
            <p v-if="item.model.status !== 'active'">{{ modelStatus(item.model.status) }}</p>
          </template>
          <template v-else>
            <div class="slot-name">{{ item.selected ? '原模型不可用' : '未配置' }}</div>
            <p>{{ item.choices.length ? '请先检测并选择内置模型' : item.key === 'rerank' ? '提问时可按召回顺序使用' : '缺少内置模型，可能影响建库' }}</p>
          </template>
          <p v-if="item.saved !== item.selected" class="pending">待保存 · 原为{{ item.previous ? modelName(item.previous) : item.saved ? '不可用模型' : '未配置' }}</p>
        </article>
      </div>
      <p v-if="state.changes.length && !state.busy && !state.canSave && !state.error" class="issue" role="alert">待保存的模型已不可用或未通过检测，请重新检测或更换。</p>
      <p v-if="state.changes.some(item => item.key === 'embedding')">更换向量默认值只影响新建库，已有库的索引和绑定保持不变。</p>
      <p v-if="slots.some(item => item.choices.length)">仅可切换到已启用且检测通过的内置模型。未更换的模型无需检测。</p>
    </template>
  </section>
</template>

<style scoped>
.bank-defaults{display:grid;gap:var(--app-space-2);grid-template-columns:minmax(0,1fr);font-size:var(--app-text-sm);color:var(--app-ink-2)}
header,.slot-header,.slot-check,.slot-info,.switch-model,.save-actions{display:flex;align-items:center;gap:var(--app-space-2)}
header{min-height:28px}
h3,.slot-name{color:var(--app-ink);font-size:var(--app-text-lg);font-weight:600;margin:0}
.origin{background:var(--app-hover);border-radius:var(--app-radius-sm);padding:2px var(--app-space-2)}
.save-actions,.switch-model{margin-left:auto}
.slot-grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));border-radius:var(--app-radius-xl);border:1px solid var(--app-line);background:var(--app-bg);overflow:hidden}
article{display:grid;grid-template-columns:minmax(0,1fr);align-content:start;padding:var(--app-space-3) var(--app-space-4);gap:var(--app-space-1)}
article+article{border-left:1px solid var(--app-line)}
article.changed{background:var(--app-selected)}
.slot-header{min-height:24px;gap:6px}
.slot-header strong{font-size:var(--app-text-base);font-weight:500;color:var(--app-ink)}
.switch-model{position:relative;gap:2px;min-height:24px}
.switch-model select{position:absolute;inset:0;opacity:0;width:100%;cursor:pointer}
.switch-model:has(select:disabled){opacity:.55}
.switch-model select:disabled{cursor:default}
.switch-model:focus-within{outline:2px solid var(--app-ink);outline-offset:2px;border-radius:var(--app-radius-xs)}
.switch-model:hover,button:hover:not(:disabled){color:var(--app-ink);text-decoration:underline}
.slot-name,.slot-info span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.slot-name{line-height:1.6}
.slot-info small{font:inherit;flex:none;white-space:nowrap}
.slot-check{justify-content:space-between;flex-wrap:wrap;gap:var(--app-space-1);margin-top:var(--app-space-1)}
button{border:0;background:none;font:inherit;color:var(--app-ink);padding:0;cursor:pointer;min-height:24px}
button:disabled{cursor:default;opacity:.55}
p{margin:0;line-height:1.65;overflow-wrap:anywhere}
.pending{color:var(--app-ink);font-weight:500}
.issue{padding:var(--app-space-2) var(--app-space-3);border:1px solid var(--app-line-strong);border-radius:var(--app-radius-md)}
.issue button{text-decoration:underline}
@container (max-width:660px){
  .slot-grid{grid-template-columns:minmax(0,1fr)}
  article{padding:var(--app-space-2) var(--app-space-3);grid-template-columns:minmax(0,1fr) auto;column-gap:var(--app-space-3)}
  article+article{border-left:0;border-top:1px solid var(--app-line)}
  .slot-header,article p{grid-column:1/-1}
  .slot-info{grid-column:1}
  .slot-check{grid-column:2;grid-row:2/4;flex-direction:column;align-items:end;justify-content:center;gap:0;margin:0}
}
@container (max-width:360px){
  .slot-check{grid-column:1/-1;grid-row:auto;flex-direction:row;align-items:center;justify-content:space-between}
  .slot-name,.slot-info{grid-column:1/-1}
  header{flex-wrap:wrap}
}
</style>
