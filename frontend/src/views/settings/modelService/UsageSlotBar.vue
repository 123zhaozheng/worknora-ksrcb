<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, reactive, ref, watch, type Directive } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin, type SelectOption } from 'tdesign-vue-next'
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

const props = defineProps<{
  connections: Connection[]
  connectionLabels?: ReadonlyMap<string, string>
}>()
const emit = defineEmits<{ refresh: [] }>()

const { t } = useI18n()

// TDesign Select/Input puts arbitrary ARIA attrs on its wrapper, not on the
// focusable single-select input. Keep the native control named before focus.
function labelSlotInput(root: HTMLElement, label: string) {
  root.querySelector('input')?.setAttribute('aria-label', label)
}
const vSlotInputLabel: Directive<HTMLElement, string> = {
  mounted: (root, binding) => labelSlotInput(root, binding.value),
  updated: (root, binding) => labelSlotInput(root, binding.value),
}

function describeSlotInput(root: HTMLElement, id: string | undefined) {
  const input = root.querySelector('input')
  if (!input) return
  if (id) input.setAttribute('aria-describedby', id)
  else input.removeAttribute('aria-describedby')
}
const vSlotInputDescription: Directive<HTMLElement, string | undefined> = {
  mounted: (root, binding) => describeSlotInput(root, binding.value),
  updated: (root, binding) => describeSlotInput(root, binding.value),
}

const definitions = computed<readonly SlotDefinition[]>(() => [
  { key: 'text', type: 'KnowledgeQA', label: t('bankAdmin.modelService.usageSlots.slotText'), icon: 'chat' },
  { key: 'embedding', type: 'Embedding', label: t('bankAdmin.modelService.usageSlots.slotEmbedding'), icon: 'layers' },
  { key: 'rerank', type: 'Rerank', label: t('bankAdmin.modelService.usageSlots.slotRerank'), icon: 'filter' },
])

const policy = ref<ModelPolicy>()
const draft = reactive<Record<UsageSlot, string>>({ text: '', embedding: '', rerank: '' })
const phase = ref<'idle' | 'loading' | 'syncing' | 'saving'>('idle')
const error = ref('')
const conflict = ref(false)
const overrides = ref(new Map<string, CheckView>())
const switchOpen = ref(false)
const switchTrigger = ref<{ $el?: HTMLElement }[]>([])
const switchError = ref('')

const sharedSlotReasonId = 'usage-slot-shared-reason'

let loadGeneration = 0
let loadController: AbortController | undefined
let viewEpoch = 0
let mounted = true
let deferredSync = false
let savedMessage: ReturnType<typeof MessagePlugin.success> | undefined
function dismissSavedMessage() {
  if (savedMessage) MessagePlugin.close(savedMessage)
  savedMessage = undefined
}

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
  return props.connectionLabels?.get(connection.id) || connection.display_name.trim() || connection.provider.trim() ||
    t('bankAdmin.modelService.common.unnamedProvider')
}

function metaOf(entry: Entry, key: UsageSlot) {
  const meta: string[] = []
  if (key === 'embedding') {
    const dimension = entry.model.dimension
    meta.push(typeof dimension === 'number' && dimension > 0
      ? t('bankAdmin.modelService.common.dimensionValue', { value: dimension })
      : t('bankAdmin.modelService.common.unknownDimension'))
  }
  meta.push(connectionName(entry.connection))
  return meta.join(' · ')
}

function checkText(status: CheckStatus): string {
  switch (status) {
    case 'checking': return t('bankAdmin.modelService.usageSlots.checkChecking')
    case 'unchecked': return t('bankAdmin.modelService.usageSlots.checkUnchecked')
    case 'passed': return t('bankAdmin.modelService.usageSlots.checkPassed')
    case 'failed': return t('bankAdmin.modelService.usageSlots.checkFailed')
    case 'error': return t('bankAdmin.modelService.common.checkRequestFailed')
  }
}

function makeCheck(status: CheckStatus, check?: ModelCheck): CheckView {
  const text = checkText(status)
  if ((status !== 'passed' && status !== 'failed') || !check) return { status, text }
  const date = new Date(check.at)
  const time = Number.isFinite(date.getTime()) ? date.toLocaleString('zh-CN') : check.at
  return {
    status,
    text: `${text} · ${check.latency_ms} ms`,
    title: t('bankAdmin.modelService.usageSlots.checkedAt', { time, latency: check.latency_ms }),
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
  if (!entry.connection.enabled) return t('bankAdmin.modelService.usageSlots.disabledConnection')
  if (entry.model.status !== 'active') return t('bankAdmin.modelService.usageSlots.inactiveModel')
  return checkInfo(entry).text
}

function emptyReasonFor(choices: readonly Choice[]) {
  if (choices.some(choice => choice.eligible)) {
    return t('bankAdmin.modelService.usageSlots.chooseHint')
  }
  const reasons = Array.from(new Set(choices
    .filter(choice => !choice.eligible && choice.entry && choice.detail)
    .map(choice => choice.detail)))
  return reasons.length
    ? reasons.join(t('bankAdmin.modelService.usageSlots.listSeparator'))
    : t('bankAdmin.modelService.usageSlots.noEligible')
}

function groupsFor(definition: SlotDefinition, missingId = ''): ChoiceGroup[] {
  const groups: ChoiceGroup[] = missingId ? [{
    key: '__missing__',
    label: t('bankAdmin.modelService.usageSlots.unavailable'),
    choices: [{
      id: missingId,
      label: t('bankAdmin.modelService.usageSlots.unknownModel'),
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
    const label = connectionName(connection)
    return [{ key: connection.id, label, choices }]
  }))
}

function selectOptionsFor(groups: readonly ChoiceGroup[]): SelectOption[] {
  return groups.map(group => ({
    group: group.label,
    children: group.choices.map(choice => ({
      value: choice.id,
      label: choice.label,
      title: choice.label,
      disabled: !choice.eligible,
      content: () => h('span', {
        class: ['slot-option', { 'is-disabled': !choice.eligible }],
      }, [
        choice.entry
          ? h(BankModelIcon, { provider: choice.provider, model: choice.model, size: 16, family: true })
          : null,
        h('span', { class: 'slot-option-copy' }, [
          h('strong', choice.label),
          choice.detail ? h('small', choice.detail) : null,
        ]),
      ]),
    })),
  }))
}

function valueOf(definition: SlotDefinition) {
  return definition.key === 'embedding'
    ? policy.value?.defaults.embedding ?? ''
    : draft[definition.key]
}

const slotViews = computed(() => definitions.value.map(definition => {
  const savedId = policy.value?.defaults[definition.key] ?? ''
  const selectedId = valueOf(definition)
  const selected = selectedId ? entryMap.value.get(selectedId) : undefined
  const previous = savedId ? entryMap.value.get(savedId) : undefined
  const missingSelected = !!selectedId && !selected
  const groups = groupsFor(definition, missingSelected ? selectedId : '')
  const choices = groups.flatMap(group => group.choices)
  const check = selected ? checkInfo(selected) : undefined
  const reasonId = `usage-slot-reason-${definition.key}`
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
    checkAction: check?.status === 'checking'
      ? t('bankAdmin.modelService.common.checking')
      : check?.status === 'passed'
        ? t('bankAdmin.modelService.usageSlots.recheck')
        : t('bankAdmin.modelService.common.check'),
    groups,
    selectOptions: selectOptionsFor(groups),
    hasOptions: choices.length > 0,
    emptyReason: selected ? '' : emptyReasonFor(choices),
    reasonId,
  }
}))

const sharedEmptyReason = computed(() => {
  const reason = slotViews.value[0]?.emptyReason
  return reason && slotViews.value.every(item => item.emptyReason === reason) ? reason : ''
})

function descriptionId(item: typeof slotViews.value[number]) {
  if (item.selected) return undefined
  return sharedEmptyReason.value ? sharedSlotReasonId : item.reasonId
}

const embeddingView = computed(() => slotViews.value.find(item => item.key === 'embedding'))
const embeddingSavedId = computed(() => policy.value?.defaults.embedding ?? '')
const dirty = computed(() => !!policy.value &&
  (draft.text !== policy.value.defaults.text || draft.rerank !== policy.value.defaults.rerank))
// An unavailable saved model still needs its warning, even if the
// connection list is empty. Only collapse an entirely unconfigured policy.
const unconfigured = computed(() => !props.connections.length && !dirty.value &&
  !!policy.value && !Object.values(policy.value.defaults).some(Boolean))
const selectedChecking = computed(() => definitions.value.some(definition =>
  overrides.value.get(valueOf(definition))?.status === 'checking'))
const invalidLabels = computed(() => {
  if (!policy.value) return []
  const required = definitions.value.filter(definition =>
    definition.key !== 'embedding' && draft[definition.key] !== policy.value!.defaults[definition.key])
    .map(definition => ({ definition, id: draft[definition.key] }))
  return required.filter(({ definition, id }) => {
    const entry = entryMap.value.get(id)
    return !entry || !isEligible(entry, definition.type)
  }).map(({ definition }) => definition.label)
})
const validationMessage = computed(() => {
  if (!policy.value || conflict.value || !dirty.value) return ''
  if (selectedChecking.value) return t('bankAdmin.modelService.usageSlots.checking')
  if (!invalidLabels.value.length) return ''
  const prefix = t('bankAdmin.modelService.usageSlots.invalid')
  return `${prefix}${invalidLabels.value.join(t('bankAdmin.modelService.usageSlots.listSeparator'))}`
})
const canSave = computed(() => dirty.value && !locked.value && !selectedChecking.value &&
  !conflict.value && invalidLabels.value.length === 0)

const switchFrom = computed<SwitchModel | undefined>(() => {
  if (!policy.value?.defaults.embedding) return undefined
  const entry = embeddingView.value?.selected
  return entry ? switchModel(entry) : {
    id: policy.value.defaults.embedding,
    name: policy.value.defaults.embedding,
    displayName: t('bankAdmin.modelService.usageSlots.unknownModel'),
    connectionName: t('bankAdmin.modelService.common.unnamedProvider'),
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
      error.value = previous
        ? t('bankAdmin.modelService.usageSlots.syncFailed')
        : t('bankAdmin.modelService.usageSlots.loadFailed')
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
  dismissSavedMessage()
  if (target === 'dialog') switchError.value = ''
  else error.value = ''
  try {
    const next = await bankModelService.saveModelPolicy({ revision: base.revision, ...payload })
    if (!mounted) return
    applyPolicy(next, pending)
    conflict.value = false
    error.value = ''
    switchError.value = ''
    if (target === 'dialog') switchOpen.value = false
    savedMessage = MessagePlugin.success(successText)
    emit('refresh')
  } catch (reason) {
    if (!mounted) return
    if (isConflictError(reason)) {
      conflict.value = true
      error.value = t('bankAdmin.modelService.usageSlots.conflict')
      if (target === 'dialog') {
        switchOpen.value = false
        switchError.value = ''
      }
    } else {
      const message = messageOf(reason, t('bankAdmin.modelService.usageSlots.saveFailed'))
      if (target === 'dialog') switchError.value = message
      else MessagePlugin.error(message)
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
    t('bankAdmin.modelService.usageSlots.noticeSaved'),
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
  }, base, pending, 'dialog', kept
    ? t('bankAdmin.modelService.usageSlots.embeddingChangedKept', { name })
    : t('bankAdmin.modelService.usageSlots.embeddingChanged', { name }))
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
    const name = labelOf(entry)
    if (result.ok) MessagePlugin.success(t('modelSettings.service.list.checkPassedNotice', { name }))
    else MessagePlugin.error(t('modelSettings.service.list.checkFailedNotice', { name }))
    emit('refresh')
  } catch (reason) {
    if (mounted && epoch === viewEpoch) {
      const message = messageOf(reason, t('bankAdmin.modelService.common.checkRequestFailed'))
      setOverride(id, {
        ...makeCheck('error'),
        title: message,
      })
      MessagePlugin.error(message)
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
  if (!conflict.value) error.value = ''
}

// A failed or conflicted edit remains a draft; never replay it implicitly.
function selectDefault(key: UsageSlot, value: unknown) {
  if (dirty.value || selectedChecking.value || switchOpen.value || !policy.value) return
  onSelectChange(key, value)
  if (dirty.value) saveDefaults()
}

function undoChanges() {
  if (!locked.value) discardDefaults()
}

function discardDefaults() {
  if (!policy.value || saving.value) return
  draft.text = policy.value.defaults.text
  draft.embedding = policy.value.defaults.embedding
  draft.rerank = policy.value.defaults.rerank
  if (!conflict.value) error.value = ''
}

defineExpose({ dirty, saving, reset: discardDefaults })

function openEmbeddingSwitch() {
  if (locked.value || conflict.value || !policy.value) return
  switchError.value = ''
  switchOpen.value = true
}

function returnToSwitch() {
  if (!switchOpen.value && mounted) switchTrigger.value[0]?.$el?.focus({ preventScroll: true })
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
  dismissSavedMessage()
  loadGeneration++
  viewEpoch++
  loadController?.abort()
  loadController = undefined
})
</script>

<template>
  <section class="usage-slots" :aria-label="$t('bankAdmin.modelService.usageSlots.title')">
    <header v-if="!unconfigured" class="slots-head">
      <div class="slots-title">
        <h3>{{ $t('bankAdmin.modelService.usageSlots.title') }}</h3>
        <p v-if="policy && sharedEmptyReason" :id="sharedSlotReasonId" class="slot-grid-note" role="status">
          {{ sharedEmptyReason }}
        </p>
        <span v-else>{{ $t('bankAdmin.modelService.usageSlots.subtitle') }}</span>
      </div>
      <div v-if="policy && (dirty || policy.origin !== 'bank')" class="slots-meta">
        <span v-if="dirty" role="status" class="tag is-pending">{{ saving
          ? $t('bankAdmin.modelService.usageSlots.saving')
          : $t('bankAdmin.modelService.usageSlots.draft') }}</span>
        <span v-if="policy.origin !== 'bank'" class="tag">{{ $t('bankAdmin.modelService.usageSlots.originBuiltin') }}</span>
      </div>
    </header>

    <div v-if="error || conflict" class="alert-note" role="alert">
      <span>{{ conflict ? $t('bankAdmin.modelService.usageSlots.conflict') : error }}</span>
      <t-button variant="text" size="small" class="link-action" :disabled="locked" @click="loadPolicy">
        {{ $t('bankAdmin.modelService.common.reload') }}
      </t-button>
    </div>

    <p v-if="loading && !policy" class="muted" role="status">
      {{ $t('bankAdmin.modelService.usageSlots.loading') }}
    </p>

    <template v-else-if="policy">
      <div v-if="!unconfigured" class="slot-grid">
        <article
          v-for="item in slotViews"
          :key="item.key"
          class="slot-card"
          :class="{ 'is-changed': item.changed }"
        >
          <header class="slot-head" :class="{ 'is-empty': sharedEmptyReason && !item.selectedId }">
            <span class="slot-icon"><KxzIcon :name="item.icon" size="18px" aria-hidden="true" /></span>
            <h4>{{ item.label }}</h4>
            <strong v-if="sharedEmptyReason && !item.selectedId" class="empty-name">
              {{ $t('bankAdmin.modelService.usageSlots.unconfigured') }}
            </strong>

            <t-select
              v-if="item.key !== 'embedding'"
              class="slot-control slot-select-control"
              :value="item.selectedId || undefined"
              :options="item.selectOptions"
              :filterable="item.groups.reduce((n, group) => n + group.choices.length, 0) > 8"
              :placeholder="$t('bankAdmin.modelService.common.choose')"
              :disabled="locked || conflict || dirty || selectedChecking || !item.hasOptions"
              v-slot-input-label="item.selectedId
                ? $t('bankAdmin.modelService.usageSlots.changeLabel', { label: item.label })
                : $t('bankAdmin.modelService.usageSlots.chooseLabel', { label: item.label })"
              v-slot-input-description="descriptionId(item)"
              :popup-props="{
                attach: 'body',
                zIndex: 2300,
                overlayClassName: 'usage-slot-select-popup',
                overlayInnerStyle: { width: 'min(360px, calc(100vw - 24px))' },
              }"
              @change="selectDefault(item.key, $event)"
            >
              <template #valueDisplay>
                <span class="slot-select-label">{{ item.selectedId
                  ? $t('bankAdmin.modelService.common.change')
                  : $t('bankAdmin.modelService.common.choose') }}</span>
              </template>
            </t-select>

            <t-button
              v-else
              variant="outline"
              ref="switchTrigger"
              class="slot-control slot-button"
              :disabled="locked || conflict"
              :aria-describedby="descriptionId(item)"
              aria-haspopup="dialog"
              :aria-expanded="switchOpen"
              :aria-label="embeddingSavedId
                ? $t('bankAdmin.modelService.usageSlots.switchEmbedding')
                : $t('bankAdmin.modelService.usageSlots.setEmbedding')"
              @click="openEmbeddingSwitch"
            >
              {{ embeddingSavedId
                ? $t('bankAdmin.modelService.common.change')
                : $t('bankAdmin.modelService.common.choose') }}
              <KxzIcon name="chevron-right" size="16px" aria-hidden="true" />
            </t-button>
          </header>

          <div v-if="item.selectedId || !sharedEmptyReason" class="slot-model">
            <template v-if="item.selected">
              <div class="slot-name">
                <BankModelIcon
                  :provider="item.selected.connection.provider"
                  :model="item.selected.model.name"
                  :size="18"
                  family
                />
                <strong :title="item.selectedLabel">{{ item.selectedLabel }}</strong>
              </div>
              <p :title="item.meta">{{ item.meta }}</p>
            </template>
            <template v-else>
              <strong class="empty-name">{{ item.selectedId
                ? $t('bankAdmin.modelService.usageSlots.unknownModel')
                : $t('bankAdmin.modelService.usageSlots.unconfigured') }}</strong>
              <p v-if="item.emptyReason && !sharedEmptyReason" :id="item.reasonId" class="slot-empty-reason">
                {{ item.emptyReason }}
              </p>
            </template>
          </div>

          <div v-if="item.selectedId" class="slot-foot">
            <div v-if="item.selected" class="slot-check">
              <span class="slot-status" :class="item.check?.status" :title="item.check?.title">
                <span class="status-dot" aria-hidden="true" />{{ item.check?.text }}
              </span>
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
            <span v-if="item.changed && !saving" class="tag is-pending">
              {{ $t('bankAdmin.modelService.usageSlots.pending') }}
            </span>
          </div>

          <p v-if="item.changed && !saving" class="muted">
            {{ $t('bankAdmin.modelService.usageSlots.previousValue', {
              name: item.previousLabel || $t('bankAdmin.modelService.usageSlots.unknownModel'),
            }) }}
          </p>
        </article>
      </div>

      <div v-if="dirty && !saving" class="draft-bar">
        <p v-if="validationMessage" class="is-warning">{{ validationMessage }}</p>
        <div class="draft-actions">
          <t-button theme="default" variant="text" :disabled="locked" @click="undoChanges">
            {{ $t('bankAdmin.modelService.common.undo') }}
          </t-button>
          <t-button theme="primary" class="slot-save" :disabled="!canSave" @click="saveDefaults">
            {{ $t('bankAdmin.modelService.usageSlots.save') }}
          </t-button>
        </div>
      </div>
    </template>

    <EmbeddingSwitchDialog
      :visible="switchOpen"
      :from-model="switchFrom"
      :options="switchOptions"
      :busy="switchBusy"
      :save-error="switchError"
      @update:visible="setSwitchOpen"
      @confirm="confirmEmbeddingSwitch"
      @closed="returnToSwitch"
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
.usage-slot-select-popup .slot-option {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-2);
  min-width: 0;
  width: 100%;
  padding-block: 2px;
}
.usage-slot-select-popup .slot-option.is-disabled {
  color: var(--app-ink-2);
  cursor: not-allowed;
}
.usage-slot-select-popup .slot-option-copy {
  display: grid;
  gap: 2px;
  min-width: 0;
}
.usage-slot-select-popup .slot-option-copy strong {
  font-weight: 500;
  overflow-wrap: anywhere;
}
.usage-slot-select-popup .slot-option-copy small {
  color: var(--app-ink-2);
  font-size: var(--app-text-xs);
  overflow-wrap: anywhere;
}
</style>

<style scoped>
.usage-slots {
  --slot-control-width: 76px;
  --slot-control-height: 28px;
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
  background: var(--app-sidebar);
  color: var(--app-ink-2);
  font-size: var(--app-text-xs);
  font-weight: 500;
  white-space: nowrap;
}

.tag.is-pending { color: var(--app-status-pending); background: var(--app-status-pending-bg); }
.tag.is-pending::before {
  width: 6px;
  height: 6px;
  margin-right: 4px;
  border-radius: 50%;
  background: currentColor;
  content: "";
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
  gap: var(--app-space-3);
}

.slot-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
  gap: var(--app-space-1);
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  background: var(--app-surface);
}
.slot-card.is-changed { border-color: var(--app-line-strong); }
.slot-head { min-height: var(--slot-control-height); flex-wrap: wrap; }
.slot-head.is-empty { gap: var(--app-space-1); }
.slot-icon {
  display: grid;
  place-items: center;
  flex: none;
  color: var(--app-ink-2);
}
.slot-head h4 {
  flex: 0 1 auto;
  min-width: 0;
  margin: 0;
  overflow-wrap: anywhere;
  font-size: var(--app-text-base);
  font-weight: 600;
}

.slot-control {
  box-sizing: border-box;
  flex: none;
  width: var(--slot-control-width);
  min-width: var(--slot-control-width);
  max-width: var(--slot-control-width);
  height: var(--slot-control-height);
  margin-left: auto;
}

.slot-select-control {
  display: flex;
  align-items: center;
}

.slot-select-control :deep(.t-select),
.slot-select-control :deep(.t-select-input),
.slot-select-control :deep(.t-input__wrap) {
  width: 100%;
  min-width: 0;
  height: 100%;
}

.slot-select-control :deep(.t-select) {
  display: block;
}

.slot-select-control :deep(.t-input) {
  box-sizing: border-box;
  height: 100%;
  padding-inline: var(--app-space-2);
  border-radius: var(--app-radius-md);
  font-size: var(--app-text-sm);
  background: var(--app-bg);
  border-color: var(--app-control-line);
}

.slot-select-control :deep(.t-input.t-is-focused),
.slot-button.t-button:focus-visible {
  border-color: var(--app-focus-border);
  box-shadow: var(--app-field-focus);
}
@media (hover: hover) {
  .slot-button.t-button:hover:enabled,
  .slot-select-control :deep(.t-input:hover:not(.t-is-disabled)) {
    border-color: var(--app-line-strong);
  }
}
.slot-select-label {
  white-space: nowrap;
}

.slot-button.t-button {
  padding-inline: var(--app-space-2);
  border-radius: var(--app-radius-md);
  font-size: var(--app-text-sm);
  background: var(--app-bg);
  border-color: var(--app-control-line);
}

.slot-button :deep(.t-button__text) {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
}

.slot-button :deep(.t-icon) { color: var(--app-ink-2); }
.slot-select-control :deep(.t-input:not(.t-is-disabled) input::placeholder) {
  color: var(--app-ink);
  opacity: 1;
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
.slot-model p:not(.slot-empty-reason) {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.slot-name strong,
.empty-name {
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: var(--app-text-label);
  font-weight: 600;
  color: var(--app-ink);
}

.empty-name {
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  font-weight: 400;
}

.slot-model p {
  margin: 0;
  overflow-wrap: anywhere;
  font-size: var(--app-text-xs);
  color: var(--app-ink-2);
}

.slot-grid-note {
  margin: 0;
  overflow-wrap: anywhere;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}

.slot-foot {
  flex-wrap: wrap;
  min-height: 24px;
}
.slot-check {
  flex: 1 1 100%;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: var(--app-space-1);
  color: var(--app-ink-2);
  font-size: var(--app-text-xs);
  font-variant-numeric: tabular-nums;
}
.slot-status {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  max-width: 100%;
  min-height: 22px;
  padding: 0 var(--app-space-2);
  border-radius: var(--app-radius-pill);
  background: var(--app-sidebar);
}
.status-dot {
  flex: none;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
}
.slot-status.passed { color: var(--app-status-ok); background: var(--app-status-ok-bg); }
.slot-status.checking { color: var(--app-status-pending); background: var(--app-status-pending-bg); }
.slot-status.failed,
.slot-status.error { color: var(--app-status-danger); background: var(--app-status-danger-bg); }
.slot-check .link-action { font-size: var(--app-text-xs); }
.draft-bar {
  padding: var(--app-space-2);
  border-radius: var(--app-radius-md);
  background: var(--app-sidebar);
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
.slot-save.t-button:not(:disabled) {
  background-color: var(--app-ink);
  color: var(--app-surface);
  border-color: var(--app-ink);
}
.slot-save.t-button:enabled:hover {
  background-color: var(--td-brand-color-hover);
  border-color: var(--td-brand-color-hover);
}

.draft-actions :deep(.t-button + .t-button) {
  margin-left: 0;
}

@container (max-width: 660px) {
  .slot-icon { display: none; }
  .slot-card { padding-inline: var(--app-space-2); }
  .slot-head { gap: var(--app-space-1); }
}
@container (max-width: 548px) {
  .slot-icon { display: grid; }
  .slot-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .slots-head {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .slots-title { display: contents; }
  .slots-title h3 { grid-row: 1; grid-column: 1; }
  .slots-title > span, .slot-grid-note { grid-row: 2; grid-column: 1 / -1; }
  .slots-meta { grid-row: 1; grid-column: 2; }
}

@media (max-width: 720px) {
  .usage-slots {
    --slot-control-height: 44px;
  }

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
