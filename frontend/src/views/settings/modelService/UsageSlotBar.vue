<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import BankModelIcon from '@/components/BankModelIcon.vue'
import {
  bankModelService,
  type Connection,
  type ConnectionModel,
  type ModelCheck,
  type ModelPolicy,
  type SaveModelPolicyInput,
  type UsageSlot,
} from '@/api/bankModelService'
import EmbeddingSwitchDialog from './EmbeddingSwitchDialog.vue'

type SlotType = 'KnowledgeQA' | 'Embedding' | 'Rerank'
type EditableSlot = Exclude<UsageSlot, 'embedding'>
type Entry = { connection: Connection; model: ConnectionModel }
type CheckStatus = 'checking' | 'unchecked' | 'passed' | 'failed' | 'error'
type CheckView = { status: CheckStatus; text: string; title?: string; check?: ModelCheck }
type Choice = {
  id: string
  label: string
  model: string
  provider?: string
  eligible: boolean
  detail: string
  entry?: Entry
}
type ChoiceGroup = { key: string; label: string; choices: Choice[] }
type SlotDefinition = { key: UsageSlot; type: SlotType; label: string; icon: string }
type DraftSnapshot = Partial<Record<EditableSlot, string>>
type SwitchModel = {
  id: string
  name: string
  displayName: string
  dimension?: number
  provider?: string
  connectionName: string
  check?: ModelCheck
}

const props = defineProps<{ connections: Connection[] }>()
const emit = defineEmits<{ refresh: [] }>()

const copy = {
  title: '全行默认', subtitle: '仅对新建知识库生效',
  origin: { bank: '全行策略', builtin: '部署模板' },
  slots: { text: '对话与摘要', embedding: '向量', rerank: '重排' },
  checks: {
    checking: '检测中…', unchecked: '未检测',
    passed: '检测通过', failed: '检测失败', error: '检测请求失败，请重试',
  },
  draft: '草稿未保存', pending: '待保存',
  unconfigured: '未配置', unknownModel: '原模型不可用',
  unavailable: '不可用模型',
  unnamed: '未命名服务商', unknownDimension: '维度未知',
  change: '更换', choose: '选择',
  switchEmbedding: '更换全行默认向量模型', setEmbedding: '设置全行默认向量模型',
  chooseHint: '请选择已启用且检测通过的内置模型', noEligible: '暂无可选模型，请先启用并检测内置模型',
  previous: '原为',
  workspaceGroup: '工作区私有', workspaceReason: '工作区私有 · 需先配置为全行内置',
  disabledConnection: '服务商已停用', inactiveModel: '模型未启用',
  check: '检测', recheck: '重新检测',
  undo: '撤销', save: '保存默认', reload: '重新加载', loading: '正在读取全行默认配置…',
  checkedAt: '检测时间：',
  dimensionUnit: (value: number) => `${value} 维`, listSeparator: '、',
  notice: {
    saved: '已保存全行默认模型。',
    embeddingChanged: (name: string) => `全行默认向量模型已更换为 ${name}。`,
    embeddingChangedKept: (name: string) => `全行默认向量模型已更换为 ${name}，其他未保存草稿已保留。`,
  },
  errors: {
    load: '无法读取全行默认配置，请重试。', sync: '无法刷新全行配置，请重试。',
    save: '未能保存全行默认配置，请重试。',
    conflict: '全行默认配置已被其他管理员更新（revision 已变化），请重新加载后核对并保存。',
    checking: '正在检测所选模型，请稍候。',
    firstSave: '首次保存前，以下模型需启用并通过检测：', invalid: '以下模型当前不可作为全行默认，请更换或重新检测：',
  },
} as const

const definitions: readonly SlotDefinition[] = [
  { key: 'text', type: 'KnowledgeQA', label: copy.slots.text, icon: 'chat' },
  { key: 'embedding', type: 'Embedding', label: copy.slots.embedding, icon: 'layers' },
  { key: 'rerank', type: 'Rerank', label: copy.slots.rerank, icon: 'filter' },
]

const policy = ref<ModelPolicy>()
const draft = reactive<Record<UsageSlot, string>>({ text: '', embedding: '', rerank: '' })
const phase = ref<'idle' | 'loading' | 'syncing' | 'saving'>('idle')
const error = ref('')
const notice = ref('')
const conflict = ref(false)
const overrides = ref(new Map<string, CheckView>())
const switchOpen = ref(false)
const switchError = ref('')

let loadGeneration = 0
let loadController: AbortController | undefined
let viewEpoch = 0
let mounted = true
let deferredSync = false

const loading = computed(() => phase.value === 'loading')
const syncing = computed(() => phase.value === 'syncing')
const saving = computed(() => phase.value === 'saving')
const locked = computed(() => phase.value !== 'idle')
const switchBusy = computed(() => saving.value || syncing.value)
const entryMap = computed(() => new Map(props.connections
  .flatMap(connection => connection.models.map(model => ({ connection, model })))
  .map(entry => [entry.model.id, entry])))

function labelOf(entry: Entry) {
  return entry.model.display_name.trim() || entry.model.name.trim() || entry.model.id
}

function connectionName(connection: Connection) {
  return connection.display_name.trim() || connection.provider.trim() || copy.unnamed
}

function metaOf(entry: Entry, key: UsageSlot) {
  const meta: string[] = []
  if (key === 'embedding') {
    const dimension = entry.model.dimension
    meta.push(typeof dimension === 'number' && dimension > 0
      ? copy.dimensionUnit(dimension)
      : copy.unknownDimension)
  }
  meta.push(connectionName(entry.connection))
  return meta.join(' · ')
}

function makeCheck(status: CheckStatus, check?: ModelCheck): CheckView {
  const text = copy.checks[status]
  if ((status !== 'passed' && status !== 'failed') || !check) return { status, text }
  const date = new Date(check.at)
  const time = Number.isFinite(date.getTime()) ? date.toLocaleString('zh-CN') : check.at
  return {
    status,
    text: `${text} · ${check.latency_ms} ms`,
    title: `${copy.checkedAt}${time} · ${check.latency_ms} ms`,
    check,
  }
}

function checkInfo(entry: Entry): CheckView {
  const local = overrides.value.get(entry.model.id)
  if (local) return local
  const check = entry.model.check
  return check ? makeCheck(check.ok ? 'passed' : 'failed', check) : makeCheck('unchecked')
}

function isEligible(entry: Entry, type: SlotType) {
  return entry.model.type === type &&
    entry.connection.scope === 'bank' &&
    entry.connection.enabled &&
    entry.model.status === 'active' &&
    checkInfo(entry).status === 'passed'
}

function unavailableReason(entry: Entry) {
  if (entry.connection.scope === 'workspace') return copy.workspaceReason
  if (!entry.connection.enabled) return copy.disabledConnection
  if (entry.model.status !== 'active') return copy.inactiveModel
  return checkInfo(entry).text
}

function groupsFor(definition: SlotDefinition, missingId = ''): ChoiceGroup[] {
  const groups: ChoiceGroup[] = missingId ? [{
    key: '__missing__',
    label: copy.unavailable,
    choices: [{
      id: missingId,
      label: copy.unknownModel,
      model: missingId,
      eligible: false,
      detail: '',
    }],
  }] : []
  return groups.concat(props.connections.flatMap(connection => {
    const models = connection.models.filter(model => model.type === definition.type)
    if (!models.length) return []
    const choices: Choice[] = models.map(model => {
      const entry = { connection, model }
      const eligible = isEligible(entry, definition.type)
      return {
        id: model.id,
        label: labelOf(entry),
        model: model.name,
        provider: connection.provider || undefined,
        entry,
        eligible,
        detail: eligible ? checkInfo(entry).text : unavailableReason(entry),
      }
    }).sort((left, right) => Number(right.eligible) - Number(left.eligible))
    const label = connection.scope === 'workspace'
      ? `${connectionName(connection)} · ${copy.workspaceGroup}`
      : connectionName(connection)
    return [{ key: connection.id, label, choices }]
  }))
}

function valueOf(definition: SlotDefinition) {
  return definition.key === 'embedding'
    ? policy.value?.defaults.embedding ?? ''
    : draft[definition.key]
}

const slotViews = computed(() => definitions.map(definition => {
  const savedId = policy.value?.defaults[definition.key] ?? ''
  const selectedId = valueOf(definition)
  const selected = selectedId ? entryMap.value.get(selectedId) : undefined
  const previous = savedId ? entryMap.value.get(savedId) : undefined
  const missingSelected = !!selectedId && !selected
  const groups = groupsFor(definition, missingSelected ? selectedId : '')
  const choices = groups.flatMap(group => group.choices)
  const check = selected ? checkInfo(selected) : undefined
  return {
    ...definition,
    selectedId,
    selected,
    selectedEligible: !!selected && isEligible(selected, definition.type),
    missingSelected,
    changed: definition.key !== 'embedding' && savedId !== selectedId,
    selectedLabel: selected ? labelOf(selected) : '',
    previousLabel: previous ? labelOf(previous) : '',
    meta: selected ? metaOf(selected, definition.key) : '',
    check,
    checkAction: check?.status === 'checking' ? copy.checks.checking
      : check?.status === 'passed' ? copy.recheck : copy.check,
    groups,
    hasOptions: choices.length > 0,
    hasEligible: choices.some(choice => choice.eligible),
  }
}))

const embeddingView = computed(() => slotViews.value.find(item => item.key === 'embedding'))
const embeddingSavedId = computed(() => policy.value?.defaults.embedding ?? '')
const dirty = computed(() => !!policy.value &&
  (draft.text !== policy.value.defaults.text || draft.rerank !== policy.value.defaults.rerank))
const selectedChecking = computed(() => definitions.some(definition =>
  overrides.value.get(valueOf(definition))?.status === 'checking'))
const invalidLabels = computed(() => {
  if (!policy.value) return []
  const required = policy.value.revision === 0
    ? definitions.map(definition => ({ definition, id: valueOf(definition) }))
      .filter(item => !!item.id)
    : definitions.filter(definition =>
      definition.key !== 'embedding' && draft[definition.key] !== policy.value!.defaults[definition.key])
      .map(definition => ({ definition, id: draft[definition.key] }))
  return required.filter(({ definition, id }) => {
    const entry = entryMap.value.get(id)
    return !entry || !isEligible(entry, definition.type)
  }).map(({ definition }) => definition.label)
})
const validationMessage = computed(() => {
  if (!policy.value || conflict.value || !dirty.value) return ''
  if (selectedChecking.value) return copy.errors.checking
  if (!invalidLabels.value.length) return ''
  const prefix = policy.value.revision === 0 ? copy.errors.firstSave : copy.errors.invalid
  return `${prefix}${invalidLabels.value.join(copy.listSeparator)}`
})
const canSave = computed(() => dirty.value && !locked.value && !selectedChecking.value &&
  !conflict.value && invalidLabels.value.length === 0)

const switchFrom = computed<SwitchModel | undefined>(() => {
  if (!policy.value?.defaults.embedding) return undefined
  const entry = embeddingView.value?.selected
  return entry ? switchModel(entry) : {
    id: policy.value.defaults.embedding,
    name: policy.value.defaults.embedding,
    displayName: copy.unknownModel,
    connectionName: copy.unnamed,
  }
})

function switchModel(entry: Entry): SwitchModel {
  return {
    id: entry.model.id,
    name: entry.model.name,
    displayName: labelOf(entry),
    dimension: entry.model.dimension,
    provider: entry.connection.provider,
    connectionName: connectionName(entry.connection),
    check: checkInfo(entry).check,
  }
}

const switchOptions = computed<SwitchModel[]>(() => {
  const savedId = policy.value?.defaults.embedding
  return (embeddingView.value?.groups ?? [])
    .flatMap(group => group.choices)
    .filter(choice => choice.eligible && choice.entry && choice.id !== savedId)
    .map(choice => switchModel(choice.entry!))
})

function isConflictError(reason: unknown) {
  if (!reason || typeof reason !== 'object') return false
  const failure = reason as { status?: unknown; $httpStatus?: unknown }
  return failure.status === 409 || failure.$httpStatus === 409
}

function messageOf(reason: unknown, fallback: string) {
  if (reason && typeof reason === 'object' && typeof (reason as { message?: unknown }).message === 'string') {
    const message = (reason as { message: string }).message.trim()
    if (message) return message
  }
  return fallback
}

function setTargetError(target: 'main' | 'dialog', message: string) {
  if (target === 'dialog') switchError.value = message
  else error.value = message
}

function changedDrafts(base: ModelPolicy): DraftSnapshot {
  const pending: DraftSnapshot = {}
  if (draft.text !== base.defaults.text) pending.text = draft.text
  if (draft.rerank !== base.defaults.rerank) pending.rerank = draft.rerank
  return pending
}

function applyPolicy(next: ModelPolicy, pending: DraftSnapshot = {}) {
  policy.value = next
  overrides.value = new Map()
  draft.text = pending.text ?? next.defaults.text
  draft.embedding = next.defaults.embedding
  draft.rerank = pending.rerank ?? next.defaults.rerank
}

async function loadPolicy() {
  const previous = policy.value
  const pending = previous ? changedDrafts(previous) : {}
  const turn = ++loadGeneration
  viewEpoch++
  overrides.value = new Map()
  loadController?.abort()
  const controller = new AbortController()
  loadController = controller
  phase.value = previous ? 'syncing' : 'loading'
  try {
    const next = await bankModelService.getModelPolicy(controller.signal)
    if (turn !== loadGeneration || controller.signal.aborted) return
    const embeddingChanged = !!previous && previous.defaults.embedding !== next.defaults.embedding
    applyPolicy(next, pending)
    conflict.value = false
    error.value = ''
    if (embeddingChanged) {
      switchOpen.value = false
      switchError.value = ''
    }
  } catch {
    if (turn === loadGeneration && !controller.signal.aborted) {
      error.value = previous ? copy.errors.sync : copy.errors.load
    }
  } finally {
    if (turn === loadGeneration) {
      if (phase.value === 'loading' || phase.value === 'syncing') phase.value = 'idle'
      if (loadController === controller) loadController = undefined
    }
  }
}

async function persistPolicy(
  payload: Omit<SaveModelPolicyInput, 'revision'>,
  base: ModelPolicy,
  pending: DraftSnapshot,
  target: 'main' | 'dialog',
  successText: string,
) {
  if (phase.value !== 'idle') return
  phase.value = 'saving'
  notice.value = ''
  setTargetError(target, '')
  try {
    const next = await bankModelService.saveModelPolicy({ revision: base.revision, ...payload })
    if (!mounted) return
    applyPolicy(next, pending)
    conflict.value = false
    error.value = ''
    switchError.value = ''
    if (target === 'dialog') switchOpen.value = false
    notice.value = successText
    emit('refresh')
  } catch (reason) {
    if (!mounted) return
    if (isConflictError(reason)) {
      conflict.value = true
      error.value = copy.errors.conflict
      if (target === 'dialog') {
        switchOpen.value = false
        switchError.value = ''
      }
    } else {
      setTargetError(target, messageOf(reason, copy.errors.save))
    }
  } finally {
    if (mounted) {
      phase.value = 'idle'
      if (deferredSync) {
        deferredSync = false
        void loadPolicy()
      }
    }
  }
}

function saveDefaults() {
  const base = policy.value
  if (!base || !canSave.value) return
  void persistPolicy(
    { defaults: { ...base.defaults, text: draft.text, rerank: draft.rerank } },
    base,
    {},
    'main',
    copy.notice.saved,
  )
}

function confirmEmbeddingSwitch(targetId: string) {
  const base = policy.value
  const choice = switchOptions.value.find(item => item.id === targetId)
  if (!base || !choice || switchBusy.value || choice.id === base.defaults.embedding) return
  const pending = changedDrafts(base)
  const name = choice.displayName.trim() || choice.name.trim() || choice.id
  const kept = pending.text !== undefined || pending.rerank !== undefined
  void persistPolicy({
    defaults: { text: base.defaults.text, embedding: choice.id, rerank: base.defaults.rerank },
    embedding_change: { from: base.defaults.embedding, to: choice.id, acknowledged: true },
  }, base, pending, 'dialog', kept ? copy.notice.embeddingChangedKept(name) : copy.notice.embeddingChanged(name))
}

function setOverride(id: string, value: CheckView | undefined) {
  const next = new Map(overrides.value)
  if (value) next.set(id, value)
  else next.delete(id)
  overrides.value = next
}

async function runCheck(entry: Entry) {
  const id = entry.model.id
  if (locked.value || conflict.value || overrides.value.get(id)?.status === 'checking' ||
      entry.connection.scope !== 'bank' || entry.model.status !== 'active') return
  const epoch = viewEpoch
  setOverride(id, makeCheck('checking'))
  try {
    const result = await bankModelService.checkModel(id)
    if (!mounted || epoch !== viewEpoch) return
    setOverride(id, makeCheck(result.ok ? 'passed' : 'failed', result))
    emit('refresh')
  } catch (reason) {
    if (mounted && epoch === viewEpoch) {
      setOverride(id, { ...makeCheck('error'), title: messageOf(reason, copy.checks.error) })
    }
  }
}

function onSelectChange(key: UsageSlot, value: unknown) {
  if (key === 'embedding' || locked.value || conflict.value || typeof value !== 'string') return
  const view = slotViews.value.find(item => item.key === key)
  const choice = view?.groups.flatMap(group => group.choices)
    .find(item => item.id === value)
  if (!choice?.eligible) return
  draft[key] = value
  notice.value = ''
  if (!conflict.value) error.value = ''
}

function undoChanges() {
  if (!policy.value || locked.value) return
  draft.text = policy.value.defaults.text
  draft.embedding = policy.value.defaults.embedding
  draft.rerank = policy.value.defaults.rerank
  notice.value = ''
  if (!conflict.value) error.value = ''
}

function openEmbeddingSwitch() {
  if (locked.value || conflict.value || !policy.value) return
  switchError.value = ''
  switchOpen.value = true
}

function setSwitchOpen(value: boolean) {
  if (!value && switchBusy.value) return
  switchOpen.value = value
  if (!value) switchError.value = ''
}

watch(() => props.connections, () => {
  if (saving.value) {
    deferredSync = true
    return
  }
  void loadPolicy()
}, { deep: true })

onMounted(() => {
  void loadPolicy()
})

onBeforeUnmount(() => {
  mounted = false
  loadGeneration++
  viewEpoch++
  loadController?.abort()
  loadController = undefined
})
</script>

<template>
  <section class="usage-slots" :aria-label="copy.title">
    <header class="slots-head">
      <div class="slots-title">
        <h3>{{ copy.title }}</h3>
        <span>{{ copy.subtitle }}</span>
      </div>
      <div v-if="policy" class="slots-meta">
        <span v-if="dirty" class="tag is-pending">{{ copy.draft }}</span>
        <span class="tag" :title="`revision ${policy.revision}`">
          {{ policy.origin === 'bank' ? copy.origin.bank : copy.origin.builtin }}
        </span>
      </div>
    </header>

    <div v-if="error || conflict" class="alert-note" role="alert">
      <span>{{ conflict ? copy.errors.conflict : error }}</span>
      <t-button variant="text" size="small" class="link-action" :disabled="locked" @click="loadPolicy">
        {{ copy.reload }}
      </t-button>
    </div>

    <p v-if="loading && !policy" class="muted" role="status">{{ copy.loading }}</p>

    <template v-else-if="policy">
      <div class="slot-grid">
        <article
          v-for="item in slotViews"
          :key="item.key"
          class="slot-card"
          :class="{ 'is-changed': item.changed, 'is-unavailable': !!item.selectedId && !item.selectedEligible }"
        >
          <header class="slot-head">
            <span class="slot-icon"><t-icon :name="item.icon" size="20px" aria-hidden="true" /></span>
            <h4>{{ item.label }}</h4>

            <t-select
              v-if="item.key !== 'embedding'"
              class="slot-select-control"
              :value="item.selectedId || undefined"
              :placeholder="copy.choose"
              :disabled="locked || conflict || !item.hasOptions"
              :aria-label="`${item.selectedId ? copy.change : copy.choose}${item.label}`"
              :popup-props="{
                attach: 'body',
                zIndex: 2300,
                overlayClassName: 'usage-slot-select-popup',
                overlayInnerStyle: { width: 'min(360px, calc(100vw - 24px))' },
              }"
              size="small"
              @change="onSelectChange(item.key, $event)"
            >
              <template #valueDisplay>
                <span class="slot-select-label">{{ item.selectedId ? copy.change : copy.choose }}</span>
              </template>
              <t-option-group v-for="group in item.groups" :key="group.key" :label="group.label">
                <t-option
                  v-for="choice in group.choices"
                  :key="choice.id"
                  :value="choice.id"
                  :label="choice.label"
                  :title="choice.label"
                  :disabled="!choice.eligible"
                >
                  <span class="slot-option" :class="{ 'is-disabled': !choice.eligible }">
                    <BankModelIcon
                      v-if="choice.provider"
                      :provider="choice.provider"
                      :model="choice.model"
                      :size="16"
                    />
                    <span class="slot-option-copy">
                      <strong>{{ choice.label }}</strong>
                      <small v-if="choice.detail">{{ choice.detail }}</small>
                    </span>
                  </span>
                </t-option>
              </t-option-group>
            </t-select>

            <t-button
              v-else
              variant="outline"
              size="small"
              class="slot-button"
              :disabled="locked || conflict"
              aria-haspopup="dialog"
              :aria-expanded="switchOpen"
              :aria-label="embeddingSavedId ? copy.switchEmbedding : copy.setEmbedding"
              @click="openEmbeddingSwitch"
            >
              <template #icon><t-icon name="lock-on" aria-hidden="true" /></template>
              {{ embeddingSavedId ? copy.change : copy.choose }}
            </t-button>
          </header>

          <div class="slot-model">
            <template v-if="item.selected">
              <div class="slot-name">
                <BankModelIcon
                  :provider="item.selected.connection.provider"
                  :model="item.selected.model.name"
                  :size="18"
                />
                <strong :title="item.selectedLabel">{{ item.selectedLabel }}</strong>
              </div>
              <p :title="item.meta">{{ item.meta }}</p>
            </template>
            <template v-else>
              <strong class="empty-name">{{ item.selectedId ? copy.unknownModel : copy.unconfigured }}</strong>
              <p>{{ item.hasEligible ? copy.chooseHint : copy.noEligible }}</p>
            </template>
          </div>

          <div v-if="item.selectedId" class="slot-foot">
            <div v-if="item.selected" class="slot-check">
              <span class="status-dot" :class="item.check?.status" aria-hidden="true"></span>
              <span :title="item.check?.title">{{ item.check?.text }}</span>
              <t-button
                v-if="item.selected.connection.scope === 'bank' && item.selected.model.status === 'active'"
                variant="text"
                size="small"
                class="link-action"
                :disabled="locked || conflict || item.check?.status === 'checking'"
                :aria-label="`${item.checkAction} ${item.selectedLabel}`"
                @click="runCheck(item.selected)"
              >
                {{ item.checkAction }}
              </t-button>
            </div>
            <span v-if="item.changed" class="tag is-pending">{{ copy.pending }}</span>
          </div>

          <p v-if="item.changed" class="muted">{{ copy.previous }}：{{ item.previousLabel || copy.unknownModel }}</p>
        </article>
      </div>

      <div v-if="dirty" class="draft-bar">
        <p v-if="validationMessage" class="is-warning">{{ validationMessage }}</p>
        <div class="draft-actions">
          <t-button variant="outline" :disabled="locked" @click="undoChanges">{{ copy.undo }}</t-button>
          <t-button theme="primary" :loading="saving" :disabled="!canSave" @click="saveDefaults">{{ copy.save }}</t-button>
        </div>
      </div>
      <p v-if="notice" class="notice" role="status">{{ notice }}</p>
    </template>

    <EmbeddingSwitchDialog
      :visible="switchOpen"
      :from-model="switchFrom"
      :options="switchOptions"
      :busy="switchBusy"
      :save-error="switchError"
      @update:visible="setSwitchOpen"
      @confirm="confirmEmbeddingSwitch"
    />
  </section>
</template>

<style>
.usage-slot-select-popup .t-select-option {
  height: auto;
  min-height: 46px;
  padding-block: var(--app-space-1);
}
.usage-slot-select-popup .t-select-option > span {
  width: 100%;
  overflow: visible;
  white-space: normal;
}
</style>

<style scoped>
.usage-slots {
  container-type: inline-size;
  display: grid;
  gap: var(--app-space-2);
  min-width: 0;
  color: var(--app-ink);
  font-size: var(--app-text-md);
  line-height: 1.5;
}

.slots-head,
.slots-title,
.slots-meta,
.slot-head,
.slot-name,
.slot-check,
.slot-foot,
.draft-bar,
.draft-actions,
.alert-note {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
}

.slots-head,
.draft-bar {
  flex-wrap: wrap;
  justify-content: space-between;
}

.slots-title h3 {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 600;
}

.slots-title span,
.muted,
.draft-bar p {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--app-ink-2);
}

.slots-meta {
  margin-left: auto;
  flex-wrap: wrap;
}

.tag {
  display: inline-flex;
  align-items: center;
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-pill);
  background: var(--app-status-pending-bg);
  color: var(--app-status-pending);
  font-size: var(--app-text-xs);
  font-weight: 500;
  white-space: nowrap;
}

.alert-note {
  flex-wrap: wrap;
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-md);
  background: var(--app-status-danger-bg);
  color: var(--app-status-danger);
  font-size: var(--app-text-sm);
}

.alert-note span {
  flex: 1 1 240px;
  overflow-wrap: anywhere;
}

.link-action {
  min-height: 24px;
  padding: 0;
}

.slot-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--app-space-2);
}

.slot-card {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  min-width: 0;
  min-height: 145px;
  padding: var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-xl);
  background: var(--app-bg);
}

.slot-card.is-changed {
  border-color: var(--app-line-strong);
  background: var(--app-surface);
}

.slot-card.is-unavailable {
  border-color: var(--app-status-pending);
}

.slot-icon {
  display: grid;
  place-items: center;
  flex: none;
  width: 30px;
  height: 30px;
  border-radius: var(--app-radius-lg);
  background: var(--app-sidebar);
}

.slot-head h4 {
  flex: 1 1 auto;
  min-width: 0;
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-base);
  font-weight: 600;
}

.slot-select-control {
  flex: none;
  width: 76px;
  max-width: 76px;
  margin-left: auto;
}

.slot-select-control :deep(.t-select),
.slot-select-control :deep(.t-select-input),
.slot-select-control :deep(.t-input__wrap) {
  width: 100%;
  min-width: 0;
}

.slot-select-control :deep(.t-input) {
  padding-inline: var(--app-space-2);
}

.slot-select-label {
  white-space: nowrap;
}

.slot-button {
  flex: none;
  min-width: 74px;
  margin-left: auto;
}

.slot-option {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-2);
  min-width: 0;
  width: 100%;
  padding-block: 2px;
}

.slot-option.is-disabled {
  opacity: .55;
}

.slot-option-copy {
  display: grid;
  gap: 2px;
  min-width: 0;
}

.slot-option-copy strong {
  font-weight: 500;
  overflow-wrap: anywhere;
}

.slot-option-copy small {
  color: var(--app-ink-2);
  font-size: var(--app-text-xs);
  overflow-wrap: anywhere;
}

.slot-model {
  display: grid;
  gap: 2px;
  min-width: 0;
}

.slot-name {
  gap: var(--app-space-1);
}

.slot-name strong,
.empty-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--app-ink);
}

.empty-name {
  color: var(--app-ink-2);
  font-weight: 500;
}

.slot-model p {
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-sm);
  color: var(--app-ink-2);
}

.slot-foot {
  justify-content: space-between;
  flex-wrap: wrap;
  min-height: 28px;
  margin-top: auto;
}

.slot-check {
  flex-wrap: wrap;
  gap: var(--app-space-1);
  font-size: var(--app-text-sm);
  color: var(--app-ink-2);
  font-variant-numeric: tabular-nums;
}

.status-dot {
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: var(--app-radius-pill);
  background: var(--app-ink-3);
}

.status-dot.passed {
  background: var(--app-status-ok);
}

.status-dot.checking {
  background: var(--app-status-pending);
}

.status-dot.failed,
.status-dot.error {
  background: var(--app-status-danger);
}

.slot-check .link-action {
  margin-left: var(--app-space-1);
  font-size: var(--app-text-xs);
}

.draft-bar p {
  flex: 1 1 260px;
  overflow-wrap: anywhere;
}

.draft-bar p.is-warning {
  color: var(--app-status-pending);
}

.draft-actions {
  margin-left: auto;
}

.draft-actions :deep(.t-button + .t-button) {
  margin-left: 0;
}

.notice {
  margin: 0;
  color: var(--app-status-ok);
  font-size: var(--app-text-sm);
}

@container (max-width: 680px) {
  .slot-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@container (max-width: 560px) {
  .slot-select-control :deep(.t-input),
  .slot-button,
  .link-action,
  .draft-actions :deep(.t-button) {
    min-height: 44px;
  }

  .draft-actions {
    width: 100%;
  }

  .draft-actions :deep(.t-button) {
    flex: 1 1 120px;
  }
}
</style>
