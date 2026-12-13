<script setup lang="ts">
import { computed } from 'vue'
import type { ModelConfig } from '@/api/model'
import BankModelIcon from '@/components/BankModelIcon.vue'
import { modelName, modelStatus, purposes, type BankModelState, type Purpose } from './bankModelPolicy'
import ModelCheckStatus from './ModelCheckStatus.vue'

const props = defineProps<{
  state: BankModelState
  models: ModelConfig[]
  connections: Map<string, string>
  drawerOpen?: boolean
}>()
defineEmits<{ save: []; reload: []; configure: [purpose: Purpose['type']] }>()

const icons = { text: 'chat', embedding: 'layers', rerank: 'filter' }
const origin = computed(() => props.state.policy?.origin === 'bank' ? '全行策略' : '部署模板')
const builtin = computed(() => props.models.filter(model => model.is_builtin && model.id))
const slots = computed(() => purposes.map(item => {
  const choices = builtin.value.filter(model => model.type === item.type)
  const saved = props.state.policy?.defaults[item.key]
  const selected = props.state.draft[item.key]
  return {
    ...item, saved, selected, choices,
    model: choices.find(model => model.id === selected),
    previous: choices.find(model => model.id === saved),
    selectable: choices.some(model => props.state.eligible(item, model)),
  }
}))

function dimensionText(model: ModelConfig) {
  const dimension = model.parameters.embedding_parameters?.dimension
  return dimension ? `${dimension} 维` : '维度未知'
}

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
    <header class="defaults-heading">
      <h3>全行默认</h3>
      <span v-if="state.policy && slots.some(item => item.saved)" class="origin" title="仅可选择已启用且检测通过的内置模型。">{{ origin }}</span>
    </header>
    <p v-if="state.error" class="issue" role="alert">
      {{ state.error }}
      <button type="button" @click="$emit('reload')">重新加载</button>
    </p>
    <p v-if="state.loading" role="status">正在读取全行配置…</p>
    <template v-else-if="state.policy">
      <div class="slot-grid">
        <article v-for="item in slots" :key="item.key" :class="{ changed: item.saved !== item.selected }">
          <div class="slot-header">
            <t-icon :name="icons[item.key]" size="20px" aria-hidden="true" />
            <h4>{{ item.label }}</h4>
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
            <div class="slot-body">
              <div class="slot-name" :title="modelName(item.model)">{{ modelName(item.model) }}</div>
              <div class="slot-info" :title="connections.get(item.selected)">
                <BankModelIcon :provider="item.model.source === 'local' ? 'ollama' : item.model.parameters.provider"
                  :model="item.model.name" :size="16" />
                <span v-if="item.key === 'embedding'">{{ dimensionText(item.model) }} ·</span>
                <slot name="model-meta" :model="item.model">{{ connections.get(item.selected) }}</slot>
              </div>
            </div>
            <p v-if="item.model.status !== 'active'" class="pending">{{ modelStatus(item.model.status) }}</p>
            <div class="slot-check">
              <ModelCheckStatus :state="state" :id="item.selected" compact />
              <span v-if="item.saved === item.selected" class="scope">全行默认</span>
              <span v-else class="scope pending">待保存</span>
              <button type="button" :disabled="state.saving || !!state.error || state.checking.has(item.selected)" :aria-label="`检测${item.label}模型`"
                @click="state.check(item.selected)">检测</button>
            </div>
          </template>
          <template v-else>
            <div class="slot-body">
              <div class="slot-name empty-name">{{ item.selected ? '原模型不可用' : '未配置' }}</div>
              <p v-if="item.choices.length">{{ item.selectable ? '可选择已检测的内置模型' : '请先在服务商配置中检测' }}</p>
              <p v-else>{{ item.key === 'rerank' ? '默认按召回顺序使用' : '暂缺内置模型，可能影响建库' }}</p>
            </div>
            <button type="button" class="configure" :disabled="state.saving" :aria-label="`去配置${item.label}模型`"
              @click="$emit('configure', item.type)">去配置<t-icon name="chevron-right" size="14px" aria-hidden="true" /></button>
          </template>
          <p v-if="item.saved !== item.selected" class="pending">原为{{ item.previous ? modelName(item.previous) : item.saved ? '不可用模型' : '未配置' }}</p>
        </article>
      </div>
      <p v-if="!slots.some(item => item.choices.length)" class="issue">
        未配置全行内置模型。请先部署模板，工作区私有模型不能设为全行默认。
      </p>
      <p v-if="state.changes.length && !state.busy && !state.canSave && !state.error" class="issue" role="alert">
        {{ state.policy.revision === 0 ? '首次保存前，请检测所有已选模型，包括沿用的部署默认项。' : '待保存的模型已不可用或未通过检测，请重新检测或更换。' }}
      </p>
      <div v-if="state.changes.length" class="save-actions">
        <p v-if="state.changes.some(item => item.key === 'embedding')">更换向量默认值只影响新建库，已有库的索引和绑定保持不变。</p>
        <t-button theme="default" variant="text" :disabled="state.saving"
          @click="state.draft = { ...state.policy.defaults }">撤销</t-button>
        <t-button :theme="drawerOpen ? 'default' : 'primary'" :variant="drawerOpen ? 'outline' : 'base'"
          :loading="state.saving" :disabled="!state.canSave" @click="$emit('save')">保存默认</t-button>
      </div>
    </template>
  </section>
</template>

<style scoped>
.bank-defaults {
  display: grid;
  gap: var(--app-space-2);
  grid-template-columns: minmax(0, 1fr);
  font-size: var(--app-text-sm);
  color: var(--app-ink-2);
  line-height: 1.6;
}
.slot-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--app-space-3);
}
article {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-xl);
  background: var(--app-bg);
  box-shadow: var(--app-elev-1);
}
article.changed { background: var(--app-surface); border-color: var(--app-line-strong); }
.defaults-heading, .slot-header, .slot-check, .slot-info, .switch-model, .save-actions, .configure {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}
.defaults-heading { margin-bottom: var(--app-space-1); }
.slot-header { min-height: 30px; color: var(--app-ink); }
h3, .slot-name { margin: 0; font-size: var(--app-text-lg); font-weight: 600; color: var(--app-ink); }
h4 { margin: 0; font-weight: 600; font-size: var(--app-text-base); }
.switch-model {
  position: relative;
  gap: var(--app-space-1);
  margin-left: auto;
  min-height: 28px;
  padding-inline: var(--app-space-2);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  font-weight: 500;
}
.switch-model select { position: absolute; inset: 0; opacity: 0; width: 100%; height: 100%; cursor: pointer; }
.switch-model:has(select:disabled), button:disabled { opacity: .55; }
.switch-model select:disabled, button:disabled { cursor: default; }
.switch-model:focus-within, button:focus-visible { outline: 2px solid var(--app-ink); outline-offset: 2px; }
.switch-model:hover { background: var(--app-hover); }
.slot-body { flex: 1; min-width: 0; }
.slot-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.empty-name { color: var(--app-ink-2); font-weight: 500; }
.slot-info {
  min-height: 20px;
  gap: var(--app-space-1);
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.slot-check { flex-wrap: wrap; row-gap: var(--app-space-1); }
.scope, .origin {
  border-radius: var(--app-radius-sm);
  background: var(--app-sidebar);
  color: var(--app-ink);
  font-weight: 500;
  padding: 2px var(--app-space-2);
}
.origin { color: var(--app-ink-2); }
.pending { color: var(--app-status-pending); }
button:not(.t-button) {
  border: 0;
  background: none;
  font: inherit;
  font-weight: 500;
  color: var(--app-ink);
  padding: 0;
  cursor: pointer;
  min-height: 28px;
}
.slot-check button { margin-left: auto; }
.configure { align-self: flex-start; gap: 2px; }
button:hover:not(:disabled), .issue button { text-decoration: underline; }
p { margin: 0; overflow-wrap: anywhere; }
.issue { padding: var(--app-space-2) var(--app-space-3); background: var(--app-surface); border-radius: var(--app-radius-md); }
.save-actions { flex-wrap: wrap; justify-content: flex-end; }
.save-actions .t-button { padding-inline:var(--app-space-3); }
.save-actions p { flex: 1 1 260px; }
@container (max-width: 700px) {
  .slot-grid { gap: var(--app-space-2); }
  article { padding-inline: var(--app-space-3); }
  .slot-header { gap: var(--app-space-1); }
  .slot-check { gap: var(--app-space-1); }
}
@container (max-width: 610px) {
  .slot-grid { grid-template-columns: minmax(0, 1fr); }
  article { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: var(--app-space-1) var(--app-space-2); padding-block: var(--app-space-2); }
  .slot-header, article > p { grid-column: 1/-1; gap: var(--app-space-2); }
  .slot-check { grid-column: 1/-1; gap: var(--app-space-2); }
  .configure { align-self: center; }
  .switch-model, button, .save-actions .t-button { box-sizing: border-box; min-height: 44px; min-width: 44px; }
}
</style>
