<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BankModelIcon from '@/components/BankModelIcon.vue'
import {
  bankModelService,
  type ModelCheck,
  type ModelUsageDetail,
} from '@/api/bankModelService'

type SwitchModel = {
  id: string
  name: string
  displayName: string
  dimension?: number
  provider?: string
  connectionName: string
  check?: ModelCheck
}

const props = withDefaults(defineProps<{
  visible: boolean
  fromModel?: SwitchModel
  options: SwitchModel[]
  busy?: boolean
  saveError?: string
}>(), {
  busy: false,
  saveError: '',
})

const emit = defineEmits<{
  'update:visible': [value: boolean]
  confirm: [id: string]
}>()

const { t } = useI18n()

const usage = ref<ModelUsageDetail>()
const usageLoading = ref(false)
const usageFailed = ref(false)
const targetId = ref('')
const acknowledged = ref(false)
const confirmName = ref('')
const contentEl = ref<HTMLElement>()

let usageGeneration = 0
let usageController: AbortController | undefined

const fromId = computed(() => props.fromModel?.id.trim() ?? '')
const isSetting = computed(() => !fromId.value)
const title = computed(() => isSetting.value
  ? t('bankAdmin.modelService.embeddingSwitch.titleSet')
  : t('bankAdmin.modelService.embeddingSwitch.titleSwitch'))
const submitLabel = computed(() => isSetting.value
  ? t('bankAdmin.modelService.embeddingSwitch.confirmSet')
  : t('bankAdmin.modelService.embeddingSwitch.confirmSwitch'))
const target = computed(() => props.options.find(option => option.id === targetId.value))
const targetName = computed(() => target.value ? modelLabel(target.value) : '')
const libraries = computed(() => usage.value?.libraries ?? [])
const usageTotal = computed(() => Math.max(usage.value?.total ?? 0, libraries.value.length))
const usageComplete = computed(() => !!usage.value && libraries.value.length >= usageTotal.value)
const usageIncomplete = computed(() => !!usage.value && !usageLoading.value &&
  !usageFailed.value && !usageComplete.value)
const usageReady = computed(() => !fromId.value ||
  (!usageLoading.value && !usageFailed.value && usageComplete.value))
const canConfirm = computed(() => !!target.value && acknowledged.value &&
  confirmName.value.trim() === targetName.value && usageReady.value && !props.busy)

function modelLabel(model: SwitchModel) {
  return model.displayName.trim() || model.name.trim() || model.id
}

function dimensionText(dimension?: number, fallback?: number) {
  const value = [dimension, fallback].find(item =>
    typeof item === 'number' && Number.isFinite(item) && item > 0)
  return value
    ? t('bankAdmin.modelService.common.dimensionValue', { value })
    : t('bankAdmin.modelService.common.unknownDimension')
}

function modelMeta(model: SwitchModel, fallbackDimension?: number) {
  return [dimensionText(model.dimension, fallbackDimension), model.connectionName]
    .filter(Boolean)
    .join(' · ')
}

function optionText(option: SwitchModel) {
  return [
    modelLabel(option),
    modelMeta(option),
    option.check?.ok ? t('bankAdmin.modelService.embeddingSwitch.checkPassed') : '',
  ].filter(Boolean).join(' · ')
}

function fallbackLibraryDimension() {
  return libraries.value.find(library =>
    typeof library.dimension === 'number' && Number.isFinite(library.dimension) && library.dimension > 0)?.dimension
}

function spaceLabel(space?: string) {
  switch (space) {
    case 'personal': return t('bankAdmin.modelService.embeddingSwitch.spacesPersonal')
    case 'department': return t('bankAdmin.modelService.embeddingSwitch.spacesDepartment')
    case 'plaza': return t('bankAdmin.modelService.embeddingSwitch.spacesPlaza')
    default: return space || ''
  }
}

function resetConfirmation() {
  targetId.value = ''
  acknowledged.value = false
  confirmName.value = ''
}

function resetState() {
  usageGeneration++
  usageController?.abort()
  usageController = undefined
  usage.value = undefined
  usageLoading.value = false
  usageFailed.value = false
  resetConfirmation()
}

async function loadUsage() {
  const id = fromId.value
  const generation = ++usageGeneration
  usageController?.abort()
  usageController = undefined
  usage.value = undefined
  usageFailed.value = false
  if (!id) {
    usageLoading.value = false
    return
  }
  const controller = new AbortController()
  usageController = controller
  usageLoading.value = true
  try {
    const detail = await bankModelService.getModelUsage(id, controller.signal)
    if (generation !== usageGeneration || controller.signal.aborted) return
    usage.value = detail
  } catch {
    if (generation === usageGeneration && !controller.signal.aborted) usageFailed.value = true
  } finally {
    if (generation === usageGeneration) {
      usageLoading.value = false
      if (usageController === controller) usageController = undefined
    }
  }
}

function requestClose() {
  if (!props.busy) emit('update:visible', false)
}

function submit() {
  if (canConfirm.value && target.value) emit('confirm', target.value.id)
}

function focusContent() {
  void nextTick(() => {
    const control = contentEl.value?.querySelector<HTMLElement>('select:not(:disabled), input:not(:disabled)')
    const first = control || contentEl.value
    first?.focus()
  })
}

watch(() => props.visible, visible => {
  resetState()
  if (visible) void loadUsage()
}, { immediate: true })

watch(fromId, () => {
  if (!props.visible) return
  resetConfirmation()
  void loadUsage()
})

watch(targetId, () => {
  acknowledged.value = false
  confirmName.value = ''
})

watch(() => props.options.map(option => option.id), ids => {
  if (targetId.value && !ids.includes(targetId.value)) targetId.value = ''
})

onBeforeUnmount(() => {
  usageGeneration++
  usageController?.abort()
  usageController = undefined
})
</script>

<template>
  <t-dialog
    attach="body"
    placement="center"
    :visible="visible"
    :header="title"
    :footer="false"
    width="min(680px, calc(100vw - 24px))"
    :z-index="2300"
    dialog-class-name="embedding-switch-dialog"
    destroy-on-close
    :close-on-overlay-click="false"
    :close-on-esc-keydown="!busy"
    :close-btn="!busy"
    @opened="focusContent"
    @close="requestClose"
  >
    <div ref="contentEl" class="switch-content" tabindex="-1">
      <form class="switch-form" @submit.prevent="submit">
        <div class="switch-scroll">
          <section class="compare-grid" :aria-label="$t('bankAdmin.modelService.embeddingSwitch.compareLabel')">
            <article class="compare-card">
              <span class="compare-label">{{ $t('bankAdmin.modelService.embeddingSwitch.before') }}</span>
              <template v-if="fromModel">
                <div class="compare-name">
                  <BankModelIcon :provider="fromModel.provider" :model="fromModel.name" :size="20" />
                  <strong :title="modelLabel(fromModel)">{{ modelLabel(fromModel) }}</strong>
                </div>
                <p>{{ modelMeta(fromModel, fallbackLibraryDimension()) }}</p>
                <small v-if="fromModel.name !== modelLabel(fromModel)">
                  {{ $t('bankAdmin.modelService.embeddingSwitch.modelId') }} {{ fromModel.name }}
                </small>
              </template>
              <template v-else>
                <strong class="compare-empty">{{ $t('bankAdmin.modelService.embeddingSwitch.unsetModel') }}</strong>
                <p>{{ $t('bankAdmin.modelService.common.unknownDimension') }}</p>
              </template>
            </article>

            <span class="compare-arrow" aria-hidden="true">→</span>

            <article class="compare-card" :class="{ 'is-empty': !target }">
              <span class="compare-label">{{ $t('bankAdmin.modelService.embeddingSwitch.after') }}</span>
              <template v-if="target">
                <div class="compare-name">
                  <BankModelIcon :provider="target.provider" :model="target.name" :size="20" />
                  <strong :title="targetName">{{ targetName }}</strong>
                </div>
                <p>{{ modelMeta(target) }}</p>
                <small v-if="target.check?.ok" class="check-note">
                  {{ $t('bankAdmin.modelService.embeddingSwitch.checkPassed') }}
                </small>
                <small v-else-if="target.name !== targetName">
                  {{ $t('bankAdmin.modelService.embeddingSwitch.modelId') }} {{ target.name }}
                </small>
              </template>
              <template v-else>
                <strong class="compare-empty">{{ $t('bankAdmin.modelService.embeddingSwitch.chooseModel') }}</strong>
                <p>{{ $t('bankAdmin.modelService.common.unknownDimension') }}</p>
              </template>
            </article>
          </section>

          <label class="field-label" for="embedding-target-select">
            {{ $t('bankAdmin.modelService.embeddingSwitch.chooseModel') }}
          </label>
          <select
            id="embedding-target-select"
            v-model="targetId"
            class="field-control"
            :disabled="busy || !options.length"
          >
            <option value="" disabled>{{ $t('bankAdmin.modelService.embeddingSwitch.choosePlaceholder') }}</option>
            <option v-for="option in options" :key="option.id" :value="option.id">
              {{ optionText(option) }}
            </option>
          </select>
          <p v-if="!options.length" class="hint-note">{{ $t('bankAdmin.modelService.embeddingSwitch.noOptions') }}</p>

          <section class="usage-panel" aria-live="polite">
            <header>
              <strong>{{ $t('bankAdmin.modelService.embeddingSwitch.usageTitle') }}</strong>
              <span v-if="usage && !usageLoading && !usageFailed">
                {{ $t('bankAdmin.modelService.embeddingSwitch.usageCount', { count: usageTotal }) }}
              </span>
            </header>
            <p v-if="usageLoading" class="hint-note" role="status">
              {{ $t('bankAdmin.modelService.embeddingSwitch.usageLoading') }}
              <button type="button" @click="loadUsage">{{ $t('bankAdmin.modelService.common.retry') }}</button>
            </p>
            <p v-else-if="usageFailed" class="error-note" role="alert">
              {{ $t('bankAdmin.modelService.embeddingSwitch.usageFailed') }}
              <button type="button" @click="loadUsage">{{ $t('bankAdmin.modelService.common.retry') }}</button>
            </p>
            <p v-else-if="usageIncomplete" class="error-note" role="alert">
              {{ $t('bankAdmin.modelService.embeddingSwitch.usageIncomplete') }}
              <button type="button" @click="loadUsage">{{ $t('bankAdmin.modelService.common.retry') }}</button>
            </p>
            <template v-else-if="usage">
              <ul v-if="libraries.length" class="usage-list">
                <li v-for="library in libraries" :key="library.id">
                  <span class="library-name">
                    <strong :title="library.name">{{ library.name || library.id }}</strong>
                    <small v-if="library.space">{{ spaceLabel(library.space) }}</small>
                  </span>
                  <span class="library-meta">
                    {{ $t('bankAdmin.modelService.embeddingSwitch.documentsCount', { count: library.documents }) }}
                    <template v-if="library.dimension">
                      · {{ $t('bankAdmin.modelService.common.dimensionValue', { value: library.dimension }) }}
                    </template>
                  </span>
                </li>
              </ul>
              <p v-else class="hint-note">{{ $t('bankAdmin.modelService.embeddingSwitch.usageEmpty') }}</p>
            </template>
          </section>
        </div>

        <div class="confirm-area">
          <p v-if="saveError" class="error-note" role="alert">{{ saveError }}</p>
          <label class="check-row">
            <input v-model="acknowledged" type="checkbox" :disabled="busy || !target" />
            <span>{{ $t('bankAdmin.modelService.embeddingSwitch.acknowledge') }}</span>
          </label>
          <label class="field-label" for="embedding-confirm-name">
            {{ target
              ? $t('bankAdmin.modelService.embeddingSwitch.nameRequired', { name: targetName })
              : $t('bankAdmin.modelService.embeddingSwitch.namePrompt') }}
          </label>
          <input
            id="embedding-confirm-name"
            v-model="confirmName"
            class="field-control"
            type="text"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            :disabled="busy || !target"
            :placeholder="targetName"
          />
          <div class="dialog-actions">
            <t-button type="button" variant="outline" :disabled="busy" @click="requestClose">
              {{ $t('bankAdmin.modelService.common.cancel') }}
            </t-button>
            <t-button type="submit" theme="primary" :loading="busy" :disabled="!canConfirm">{{ submitLabel }}</t-button>
          </div>
        </div>
      </form>
    </div>
  </t-dialog>
</template>

<style>
.t-dialog.embedding-switch-dialog {
  display: flex;
  flex-direction: column;
  max-height: calc(100dvh - 24px);
  padding: 0;
  overflow: hidden;
  border-radius: var(--app-radius-overlay);
  background: var(--app-bg);
  color: var(--app-ink);
}
.t-dialog.embedding-switch-dialog .t-dialog__header {
  flex: none;
  padding: var(--app-space-4) var(--app-space-5) 0;
}
.t-dialog.embedding-switch-dialog .t-dialog__body {
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
  overflow: hidden;
  padding: var(--app-space-3) var(--app-space-5) var(--app-space-4);
}
@media (max-width: 560px) {
  .t-dialog.embedding-switch-dialog .t-dialog__header {
    padding: var(--app-space-4) var(--app-space-4) 0;
  }
  .t-dialog.embedding-switch-dialog .t-dialog__body {
    padding: var(--app-space-3) var(--app-space-4) var(--app-space-4);
  }
}
</style>

<style scoped>
.switch-content,
.switch-form {
  display: flex;
  flex-direction: column;
  min-width: 0;
  width: 100%;
}
.switch-content {
  min-height: 0;
  color: var(--app-ink);
  font-size: var(--app-text-md);
  line-height: 1.5;
}
.switch-content:focus {
  outline: none;
}
.switch-form {
  gap: var(--app-space-3);
  min-height: 0;
  max-height: calc(100dvh - 132px);
}
.switch-scroll {
  display: grid;
  gap: var(--app-space-3);
  min-height: 0;
  overflow: auto;
  padding: 2px;
}
.compare-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
  align-items: center;
  gap: var(--app-space-2);
}
.compare-card {
  display: grid;
  gap: var(--app-space-1);
  min-width: 0;
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  background: var(--app-surface);
}
.compare-card.is-empty {
  border-style: dashed;
  background: var(--app-bg);
}
.compare-label,
.compare-card p,
.compare-card small,
.hint-note,
.usage-panel header span,
.usage-list small,
.library-meta {
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}
.compare-name {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
}
.compare-name strong,
.compare-empty {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--app-ink);
  font-weight: 600;
}
.compare-card p {
  margin: 0;
  overflow-wrap: anywhere;
}
.compare-card small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.check-note {
  color: var(--app-status-ok);
}
.compare-arrow {
  color: var(--app-ink-3);
  font-size: var(--app-text-lg);
}
.field-label {
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--app-ink);
}
.field-control {
  box-sizing: border-box;
  width: 100%;
  min-height: 38px;
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
  background: var(--app-bg);
  color: var(--app-ink);
  font: inherit;
}
.field-control:focus {
  outline: none;
  border-color: var(--app-ink);
  box-shadow: 0 0 0 3px var(--app-line);
}
@supports (color: color-mix(in srgb, red, blue)) {
  .field-control:focus {
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--app-ink) 10%, transparent);
  }
}
.field-control:disabled,
.check-row:has(input:disabled) {
  cursor: default;
  opacity: .6;
}
.usage-panel {
  display: grid;
  gap: var(--app-space-2);
  min-width: 0;
  padding: var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  background: var(--app-surface);
}
.usage-panel header {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--app-space-2);
}
.usage-list {
  display: grid;
  gap: var(--app-space-1);
  max-height: 132px;
  margin: 0;
  padding: 0;
  overflow: auto;
  list-style: none;
}
.usage-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-3);
  padding: var(--app-space-1) var(--app-space-2);
  border-radius: var(--app-radius-sm);
  background: var(--app-bg);
}
.library-name {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: var(--app-space-1) var(--app-space-2);
  min-width: 0;
}
.library-name strong {
  overflow-wrap: anywhere;
  font-weight: 500;
}
.library-name small {
  padding: 0 var(--app-space-1);
  border-radius: var(--app-radius-sm);
  background: var(--app-sidebar);
}
.library-meta {
  flex: none;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.hint-note,
.error-note {
  margin: 0;
}
.error-note {
  color: var(--app-status-danger);
  font-size: var(--app-text-sm);
}
.hint-note button,
.error-note button {
  margin-left: var(--app-space-1);
  padding: 0;
  border: 0;
  background: none;
  color: var(--app-ink);
  font: inherit;
  font-weight: 500;
  text-decoration: underline;
  cursor: pointer;
}
.confirm-area {
  display: grid;
  flex: none;
  gap: var(--app-space-2);
  padding-top: var(--app-space-3);
  border-top: 1px solid var(--app-line);
}
.check-row {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-2);
  cursor: pointer;
  font-size: var(--app-text-sm);
}
.check-row input {
  flex: none;
  width: 16px;
  height: 16px;
  margin: 2px 0 0;
  accent-color: var(--app-ink);
}
.dialog-actions {
  display: flex;
  justify-content: flex-end;
  gap: var(--app-space-2);
  margin-top: var(--app-space-1);
}
.dialog-actions :deep(.t-button + .t-button) {
  margin-left: 0;
}
.field-control:focus-visible,
.check-row input:focus-visible,
.hint-note button:focus-visible,
.error-note button:focus-visible {
  outline: 2px solid var(--app-ink);
  outline-offset: 2px;
}
@media (max-width: 560px) {
  .compare-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .compare-arrow {
    display: none;
  }
  .usage-list li {
    align-items: flex-start;
    flex-direction: column;
    gap: 2px;
  }
  .field-control {
    min-height: 44px;
  }
  .dialog-actions :deep(.t-button) {
    flex: 1 1 132px;
    min-height: 44px;
  }
}
</style>
