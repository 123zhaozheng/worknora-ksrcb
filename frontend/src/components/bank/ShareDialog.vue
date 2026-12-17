<script setup lang="ts">
// Share dialog (mockup 03_share_dialog): choose the audience, then the level.
// Members/groups take effect immediately; department and plaza create
// approval requests (docs/bank/space-sharing-contract.md §1.3, §3.4).
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  bankSpace, useBankMe, PLAZA_CATEGORIES,
  type DirectoryDepartment, type GrantLevel, type LibraryAccess, type PlazaDocument,
} from '@/api/bankSpace'
import MemberPicker from './MemberPicker.vue'
import { clampLevel, errorText, httpStatus, levelChoices, shortTime, type PickedSubject, type ShareMode } from './shareModel'

const props = withDefaults(defineProps<{
  visible: boolean
  kbId: string
  kbName?: string
  access?: LibraryAccess | null
  initialMode?: ShareMode
  showAccessLink?: boolean
}>(), { kbName: '', access: null, initialMode: 'members' })
const emit = defineEmits<{ 'update:visible': [value: boolean]; done: [mode: ShareMode]; access: [] }>()
const { t } = useI18n()
const { me, ensure } = useBankMe()

const loaded = ref<LibraryAccess | null>(null)
const loading = ref(false)
const loadError = ref('')
const departments = ref<DirectoryDepartment[]>([])
const mode = ref<ShareMode>('members')
const picked = ref<PickedSubject[]>([])
const departmentId = ref('')
const category = ref('')
// Keep permissions and approval notes scoped to the selected audience.
function newDraft(watermark: boolean) {
  return { level: 'read' as GrantLevel, watermark, reshare: false, note: '' }
}
const initialDrafts = () => ({ members: newDraft(false), department: newDraft(true), plaza: newDraft(true) })
const drafts = ref(initialDrafts())
const draft = computed(() => drafts.value[mode.value])
const target = ref<HTMLElement>()
const submitting = ref(false)
const fieldError = ref('')

const access = computed(() => props.access || loaded.value)
const name = computed(() => props.kbName || access.value?.name || '')
const canManage = computed(() => !!access.value?.can_manage)
const canReshare = computed(() => !!access.value?.can_reshare)
const myLevel = computed(() => access.value?.my_level ?? null)
const policy = computed(() => access.value?.policy ?? { plaza_max_level: 'read' as GrantLevel, plaza_watermark: true })
const plazaGrant = computed(() => access.value?.grants.find(g => g.subject.type === 'plaza') ?? null)

const append = computed(() => mode.value === 'plaza' && !!plazaGrant.value)
const documents = ref<PlazaDocument[]>([])
const selected = ref<string[]>([])
const batchLoading = ref(false)
const batchError = ref('')
let batchRequest: AbortController | undefined

async function loadBatch() {
  batchRequest?.abort()
  const request = batchRequest = new AbortController()
  documents.value = []; selected.value = []; batchError.value = ''
  batchLoading.value = true
  try {
    const items = await bankSpace.plazaDocuments(props.kbId, request.signal)
    if (!request.signal.aborted) documents.value = items
  } catch (e) {
    if (!request.signal.aborted) batchError.value = errorText(e) || t('bankShare.common.loadFailed')
  } finally {
    if (!request.signal.aborted) batchLoading.value = false
  }
}
onBeforeUnmount(() => batchRequest?.abort())

const modeDefs = computed(() => ([
  { key: 'members' as const, icon: 'usergroup', reason: canManage.value || canReshare.value ? '' : t('bankShare.readonly.note') },
  {
    key: 'department' as const, icon: 'building',
    reason: !canManage.value ? t('bankShare.dialog.modeDisabledReshare')
      : access.value?.department_request?.status === 'pending' ? t('bankShare.dialog.modePending') : '',
  },
  {
    key: 'plaza' as const, icon: 'internet',
    reason: !canManage.value ? t('bankShare.dialog.modeDisabledReshare')
      : access.value?.plaza_request?.status === 'pending' ? t('bankShare.dialog.modePending') : '',
  },
]))
const modeEnabled = (key: ShareMode) => !modeDefs.value.find(m => m.key === key)?.reason

const choices = computed(() => levelChoices(mode.value, myLevel.value, policy.value.plaza_max_level))
const watermarkForced = computed(() => mode.value === 'plaza' && policy.value.plaza_watermark)
const selectedDept = computed(() => departments.value.find(d => d.id === departmentId.value) ?? null)
const deptOptions = computed(() => departments.value.map(d => ({
  value: d.id,
  label: t('bankShare.dialog.deptOption', { name: d.name, count: d.member_count }) + (d.id === me.value?.department?.id ? ` · ${t('bankShare.dialog.deptMine')}` : ''),
})))
const categoryOptions = PLAZA_CATEGORIES.map(c => ({ value: c, label: c }))
const banner = computed(() => {
  if (mode.value === 'members') return ''
  if (mode.value === 'plaza') return t('bankShare.dialog.bannerPlaza')
  const dept = selectedDept.value
  if (!dept) return t('bankShare.dialog.modes.department.caption')
  return dept.admins.length
    ? t('bankShare.dialog.bannerDept', { dept: dept.name, names: dept.admins.map(a => a.name).join('、') })
    : t('bankShare.dialog.bannerDeptNoAdmin', { dept: dept.name })
})
const isResharer = computed(() => !canManage.value && canReshare.value)

function applyModeDefaults() {
  if (append.value && plazaGrant.value) {
    category.value = plazaGrant.value.category || ''
    draft.value.level = plazaGrant.value.level
    draft.value.watermark = plazaGrant.value.watermark
  }
  draft.value.level = clampLevel(draft.value.level, choices.value)
  if (watermarkForced.value) draft.value.watermark = true
  fieldError.value = ''
}
watch(choices, applyModeDefaults)
watch([picked, departmentId, category, selected], () => { fieldError.value = '' })

let generation = 0
async function open() {
  const current = ++generation
  batchRequest?.abort()
  batchRequest = undefined
  documents.value = []; selected.value = []; batchError.value = ''; batchLoading.value = false
  picked.value = []; category.value = ''; departmentId.value = ''; fieldError.value = ''
  drafts.value = initialDrafts()
  departments.value = []
  loaded.value = null
  loadError.value = ''
  loading.value = !props.access
  if (!props.access) {
    try {
      const result = await bankSpace.access(props.kbId)
      if (current !== generation) return
      loaded.value = result
    } catch (e) {
      if (current !== generation) return
      loadError.value = errorText(e) || t('bankShare.dialog.loadFailed')
    } finally { if (current === generation) loading.value = false }
  }
  const wanted = props.initialMode
  mode.value = modeEnabled(wanted) ? wanted : (['members', 'department', 'plaza'] as ShareMode[]).find(modeEnabled) ?? 'members'
  applyModeDefaults()
  if (mode.value === 'plaza') void loadBatch()
  if (canManage.value) {
    const [user, list] = await Promise.all([ensure(), bankSpace.directoryDepartments().catch(() => [])])
    if (current !== generation) return
    departments.value = list
    departmentId.value = list.find(d => d.id === user?.department?.id)?.id ?? ''
  }
}
watch([() => props.visible, () => props.kbId], ([visible]) => {
  if (visible) void open()
  else { generation++; batchRequest?.abort() }
}, { immediate: true })

function selectMode(key: ShareMode) {
  if (!modeEnabled(key) || submitting.value) return
  mode.value = key
  if (key === 'plaza' && !batchRequest) void loadBatch()
}
function close() { if (!submitting.value) emit('update:visible', false) }

function validate(): boolean {
  if (mode.value === 'members' && !picked.value.length) fieldError.value = t('bankShare.dialog.pickRequired')
  else if (mode.value === 'department' && !selectedDept.value) fieldError.value = t('bankShare.dialog.deptRequired')
  else if (mode.value === 'plaza' && !append.value && !category.value) fieldError.value = t('bankShare.dialog.categoryRequired')
  else if (mode.value === 'plaza' && !selected.value.length) fieldError.value = t('bankShare.dialog.selectBatch')
  else fieldError.value = ''
  if (fieldError.value) nextTick(() => target.value?.scrollIntoView({ block: 'nearest' }))
  return !fieldError.value
}

async function submit() {
  if (submitting.value || loading.value || loadError.value || !modeEnabled(mode.value) || !validate()) return
  submitting.value = true
  const kb = props.kbId
  const { level, watermark, reshare, note } = draft.value
  try {
    if (mode.value === 'members') {
      const results = await Promise.allSettled(picked.value.map(s => bankSpace.addGrant(kb, {
        subject_type: s.type, subject_id: s.id, level, watermark, reshare,
      })))
      const failed = results.filter(r => r.status === 'rejected').length
      const ok = results.length - failed
      if (failed && !ok) throw (results.find(r => r.status === 'rejected') as PromiseRejectedResult).reason
      if (failed) MessagePlugin.warning(t('bankShare.dialog.partialFailed', { failed }))
      else MessagePlugin.success(t('bankShare.dialog.granted', { count: ok }))
    } else {
      await bankSpace.requestShare(kb, mode.value === 'department'
        ? { target: 'department', department_id: departmentId.value, level, watermark, reshare, note: note.trim() || undefined }
        : {
            target: 'plaza', level, watermark: watermarkForced.value || watermark, reshare: false,
            category: category.value, note: note.trim() || undefined,
            documents: documents.value.filter(d => selected.value.includes(d.id)).map(({ id, revision, updated_at }) => ({ id, revision, updated_at })),
          })
      MessagePlugin.success(t('bankShare.dialog.submitted'))
    }
    const done = mode.value
    submitting.value = false
    emit('update:visible', false)
    emit('done', done)
  } catch (e) {
    if (mode.value === 'plaza' && httpStatus(e) === 409) {
      MessagePlugin.warning(errorText(e) || t('bankShare.dialog.conflict'))
      void loadBatch()
      return
    }
    MessagePlugin.error(httpStatus(e) === 409 ? t('bankShare.dialog.conflict') : t('bankShare.common.actionFailed', { message: errorText(e) || t('bankShare.common.loadFailed') }))
  } finally {
    submitting.value = false
  }
}

const levelIcon: Record<GrantLevel, string> = { search_only: 'search', read: 'browse', download: 'download', edit: 'edit-1' }
const MODES: ShareMode[] = ['members', 'department', 'plaza']
const modeIndex = computed(() => Math.max(0, MODES.indexOf(mode.value)))
const levelHint = (c: { level: GrantLevel; reason?: 'plaza' | 'mine' }) => c.reason === 'plaza' ? t('bankShare.dialog.levelAbovePlaza')
  : c.reason === 'mine' ? t('bankShare.dialog.levelAboveMine') : t(`bankSpace.levelHint.${c.level}`)
function pickLevel(c: { level: GrantLevel; disabled: boolean }) { if (!c.disabled && !submitting.value) draft.value.level = c.level }

// Below 600px the dialog becomes a full-height sheet; the width prop is inline, so switch it here.
const narrowQuery = typeof window !== 'undefined' && window.matchMedia ? window.matchMedia('(max-width: 600px)') : null
const narrow = ref(!!narrowQuery?.matches)
const onNarrow = (e: MediaQueryListEvent) => { narrow.value = e.matches }
narrowQuery?.addEventListener('change', onNarrow)
onBeforeUnmount(() => { generation++; narrowQuery?.removeEventListener('change', onNarrow) })
const dialogWidth = computed(() => (narrow.value ? '100%' : 'min(var(--app-dialog-md), 94vw)'))
</script>

<template>
  <t-dialog attach="body" :visible="props.visible" :width="dialogWidth" placement="center" :close-on-overlay-click="!submitting" destroy-on-close
    dialog-class-name="share-dialog" :class="{ 'share-dialog--sheet': narrow }" @close="close">
    <template #header>
      <span class="share-head">
        <span class="share-head__name">{{ name ? t('bankShare.dialog.title', { name }) : t('bankShare.dialog.titleFallback') }}</span>
        <button v-if="showAccessLink" type="button" class="share-head__access" :disabled="submitting" @click="emit('access')">
          <KxzIcon name="usergroup" size="16px" />{{ t('bankShare.manageAccess') }}<KxzIcon name="chevron-right" size="14px" />
        </button>
      </span>
    </template>
    <div v-if="loading" class="share-dialog__state" role="status"><t-loading size="small" />{{ t('bankShare.common.loading') }}</div>
    <div v-else-if="loadError" class="share-dialog__state" role="alert">
      <span>{{ loadError }}</span>
      <t-button variant="outline" @click="open">{{ t('bankShare.common.retry') }}</t-button>
    </div>
    <form v-else class="share-dialog__body" @submit.prevent="submit">
      <div class="share-seg" role="radiogroup" :aria-label="t('bankShare.dialog.step1')" :style="{ '--seg-index': modeIndex }">
        <span class="share-seg__thumb" aria-hidden="true" />
        <t-tooltip v-for="m in modeDefs" :key="m.key" :content="m.reason || t(`bankShare.dialog.modes.${m.key}.caption`)" placement="bottom">
          <button type="button" role="radio" class="share-seg__item" :class="{ 'is-active': mode === m.key, 'is-disabled': !!m.reason }"
            :aria-checked="mode === m.key" :aria-disabled="!!m.reason" :aria-label="t(`bankShare.dialog.modes.${m.key}.title`)" @click="selectMode(m.key)">
            <KxzIcon :name="m.icon" size="16px" /><span>{{ t(`bankShare.dialog.modes.${m.key}.short`) }}</span>
          </button>
        </t-tooltip>
      </div>

      <Transition name="share-fade" mode="out-in">
        <div ref="target" :key="mode" class="share-target">
          <div v-if="mode === 'members'" class="share-field">
            <label class="share-field__label">{{ t('bankShare.members.add') }}</label>
            <MemberPicker v-model="picked" :disabled="submitting" />
          </div>
          <template v-else-if="mode === 'department'">
            <div class="share-field">
              <label class="share-field__label">{{ t('bankShare.dialog.targetDept') }}</label>
              <t-select v-model="departmentId" :options="deptOptions" filterable :disabled="submitting" />
            </div>
          </template>
          <div v-else class="share-field">
            <template v-if="!append">
              <label class="share-field__label">{{ t('bankShare.dialog.category') }}</label>
              <t-select v-model="category" :options="categoryOptions" :placeholder="t('bankShare.dialog.categoryPlaceholder')" :disabled="submitting" />
            </template>
            <div class="batch-head">
              <span class="share-field__label">{{ t('bankShare.dialog.batchTitle') }}</span>
              <span aria-live="polite">{{ t('bankShare.dialog.selected', { count: selected.length }) }}</span>
              <button v-if="documents.length" type="button" :disabled="submitting" @click="selected = selected.length === documents.length ? [] : documents.map(d => d.id)">
                {{ t(selected.length === documents.length ? 'bankShare.dialog.none' : 'bankShare.dialog.all') }}
              </button>
            </div>
            <p v-if="batchLoading" class="share-field__help" role="status">{{ t('bankShare.common.loading') }}</p>
            <div v-else-if="batchError" role="alert">{{ batchError }} <t-button variant="text" @click="loadBatch">{{ t('bankShare.common.retry') }}</t-button></div>
            <p v-else-if="!documents.length" class="share-field__help">{{ t('bankShare.dialog.emptyBatch') }}</p>
            <div v-else class="batch-files" role="group" :aria-label="t('bankShare.dialog.batchTitle')">
              <label v-for="file in documents" :key="file.id">
                <input v-model="selected" type="checkbox" :value="file.id" :disabled="submitting">
                <span :title="file.title">{{ file.title }}</span>
                <small>{{ shortTime(file.updated_at) }}</small>
              </label>
            </div>
          </div>
          <p v-if="fieldError" class="share-error" role="alert">{{ fieldError }}</p>
          <div v-if="mode !== 'members'" class="share-field share-note" :class="{ 'is-long': draft.note.length > 150 }">
            <label class="share-field__label">{{ t('bankShare.dialog.note') }}</label>
            <t-textarea v-model="draft.note" :maxlength="200" :autosize="{ minRows: 1, maxRows: 4 }" :placeholder="t('bankShare.dialog.notePlaceholder')" :disabled="submitting" />
          </div>
        </div>
      </Transition>

      <p v-if="append" class="share-field__help">{{ t('bankShare.dialog.batchPolicy') }} · {{ t(`bankSpace.level.${draft.level}`) }}</p>
      <section v-else class="share-section" :aria-label="t('bankShare.dialog.step2')">
        <h3 class="share-section__label">{{ t('bankShare.dialog.step2') }}</h3>
        <p v-if="isResharer && myLevel" class="share-field__help">{{ t('bankShare.dialog.resharerNote', { level: t(`bankSpace.level.${myLevel}`) }) }}</p>
        <p v-else-if="mode === 'plaza'" class="share-field__help">{{ t('bankShare.plaza.maxLevel', { level: t(`bankSpace.level.${policy.plaza_max_level}`) }) }}</p>
        <div class="level-list" role="radiogroup" :aria-label="t('bankShare.dialog.step2')">
          <button v-for="c in choices" :key="c.level" type="button" role="radio" class="level-option"
            :class="{ 'is-active': draft.level === c.level }" :aria-checked="draft.level === c.level" :disabled="c.disabled || submitting" @click="pickLevel(c)">
            <span class="level-option__icon"><KxzIcon :name="levelIcon[c.level]" size="16px" /></span>
            <span class="level-option__text"><strong>{{ t(`bankSpace.level.${c.level}`) }}</strong><small>{{ levelHint(c) }}</small></span>
            <span class="level-option__check" aria-hidden="true"><KxzIcon name="check" size="16px" /></span>
          </button>
        </div>
      </section>

      <section v-if="!append" class="share-section" :aria-label="t('bankShare.dialog.settings')">
        <h3 class="share-section__label">{{ t('bankShare.dialog.settings') }}</h3>
        <div class="setting-list">
          <div v-if="watermarkForced" class="setting-row is-locked">
            <span class="setting-row__text"><span>{{ t('bankShare.dialog.watermark') }}</span></span>
            <t-tooltip :content="t('bankShare.dialog.watermarkForced')"><span class="setting-lock" tabindex="0"><KxzIcon name="lock-on" size="14px" />{{ t('bankShare.dialog.watermarkLocked') }}</span></t-tooltip>
          </div>
          <label v-else class="setting-row">
            <span class="setting-row__text"><span>{{ t('bankShare.dialog.watermark') }}</span><small>{{ t('bankShare.dialog.watermarkHint') }}</small></span>
            <t-switch v-model="draft.watermark" :disabled="submitting" :aria-label="t('bankShare.dialog.watermark')" />
          </label>
          <label v-if="mode !== 'plaza'" class="setting-row">
            <span class="setting-row__text"><span>{{ t('bankShare.dialog.reshare') }}</span><small>{{ t('bankShare.dialog.reshareHint') }}</small></span>
            <t-switch v-model="draft.reshare" :disabled="submitting" :aria-label="t('bankShare.dialog.reshare')" />
          </label>
        </div>
      </section>

    </form>
    <template #footer>
      <div class="share-dialog__footer">
        <!-- Who acts next sits beside the action that triggers it. -->
        <p v-if="!loading && !loadError && banner" class="share-info" :class="{ 'is-approval': mode !== 'members' }" aria-live="polite">
          <i v-if="mode !== 'members'" class="share-info__dot" aria-hidden="true" /><KxzIcon v-else name="check-circle" size="14px" />
          <span>{{ banner }}</span>
        </p>
        <div class="share-dialog__actions">
          <t-button variant="text" :disabled="submitting" @click="close">{{ t('bankShare.common.cancel') }}</t-button>
        <t-button theme="primary" :loading="submitting" :disabled="loading || !!loadError || !modeEnabled(mode) || (mode === 'plaza' && !selected.length)" @click="submit">
          {{ mode === 'members' ? t('bankShare.dialog.grant') : t('bankShare.dialog.submit') }}
        </t-button>
        </div>
      </div>
    </template>
  </t-dialog>
</template>

<style scoped>
.share-head{display:flex;align-items:center;flex:1;gap:var(--app-space-3);min-width:0}
.share-head__access {
  display:inline-flex;
  flex:none;
  align-items:center;
  gap:var(--app-space-1);
  margin-left:auto;
  padding:var(--app-space-1) var(--app-space-2);
  min-height:32px;
  font:inherit;
  font-size:var(--app-text-md);
  font-weight:500;
  white-space:nowrap;
  background:transparent;
  border:0;
  border-radius:var(--app-radius-md);
  color:var(--app-ink-2);
  cursor:pointer;
}
.share-head__access:hover:not(:disabled) { color:var(--app-ink);background:var(--app-hover) }
.share-head__access:disabled { opacity:.5;cursor:wait }
@media (max-width:600px) {
  .share-head { gap:var(--app-space-1) }
  .share-head__access { min-height:44px;padding:0 var(--app-space-1) }
}
.share-head__name{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--app-text-lg);font-weight:600;color:var(--app-ink)}
.batch-head{display:flex;align-items:center;gap:var(--app-space-2);margin-top:var(--app-space-2);font-size:var(--app-text-sm);color:var(--kx-sub)}
.batch-head button{margin-left:auto;background:none;color:var(--kx-key);font:inherit;border:0;cursor:pointer}
.batch-files{max-height:156px;overflow:auto;border:1px solid var(--app-line);border-radius:var(--app-radius-lg)}
.batch-files label{display:flex;align-items:center;gap:var(--app-space-2);padding:8px 12px;cursor:pointer}
.batch-files label:hover,.batch-files label:focus-within{background:var(--kx-hover)}
.batch-files input{margin:0;accent-color:var(--kx-ink)}
.batch-files span{min-width:0;flex:1;text-overflow:ellipsis;white-space:nowrap;overflow:hidden}
.batch-files small{color:var(--kx-sub);font-variant-numeric:tabular-nums}
.share-dialog__body{display:flex;flex-direction:column;gap:var(--app-space-4)}
.share-dialog__state{display:flex;flex-direction:column;align-items:center;gap:var(--app-space-3);min-height:160px;justify-content:center;color:var(--app-ink-2)}

/* audience: segmented selector with a sliding thumb */
.share-seg{position:relative;display:grid;grid-template-columns:repeat(3,minmax(0,1fr));padding:3px;border-radius:var(--app-radius-pill);background:var(--app-hover)}
.share-seg__thumb{position:absolute;top:3px;bottom:3px;left:3px;width:calc((100% - 6px) / 3);border-radius:var(--app-radius-pill);background:var(--app-surface);box-shadow:var(--app-elev-1);transform:translateX(calc(var(--seg-index, 0) * 100%));transition:transform var(--app-motion-base) var(--app-ease-out)}
.share-seg__item{position:relative;z-index:1;display:inline-flex;align-items:center;justify-content:center;gap:6px;min-width:0;height:34px;padding:0 var(--app-space-2);border:0;border-radius:var(--app-radius-pill);background:none;color:var(--app-ink-2);font:inherit;font-size:var(--app-text-sm);font-weight:500;white-space:nowrap;cursor:pointer;transition:color var(--app-motion-fast) var(--app-ease-out)}
.share-seg__item:hover:not(.is-disabled){color:var(--app-ink)}
.share-seg__item.is-active{color:var(--app-ink)}
.share-seg__item.is-disabled{color:var(--app-ink-3);cursor:not-allowed;opacity:.6}
.share-seg__item:focus-visible{outline:2px solid var(--app-ink);outline-offset:-2px}
.share-target{display:flex;flex-direction:column;gap:var(--app-space-4)}
.share-fade-enter-active,.share-fade-leave-active{transition:opacity var(--app-motion-fast) var(--app-ease-out)}
.share-fade-enter-from,.share-fade-leave-to{opacity:0}

.share-field{display:flex;flex-direction:column;gap:var(--app-space-2)}
.share-field__label{font-size:var(--app-text-sm);font-weight:500;color:var(--app-ink-2)}
/* the 200-character counter only appears once it matters */
.share-note:not(.is-long) :deep(.t-textarea__info_wrapper),.share-note:not(.is-long) :deep(.t-textarea__limit){display:none}
.share-field__help{margin:0;font-size:var(--app-text-sm);color:var(--app-ink-3)}
.share-section{display:flex;flex-direction:column;gap:var(--app-space-2)}
.share-section__label{margin:0;font-size:var(--app-text-sm);font-weight:500;color:var(--app-ink-2)}

/* level rows */
.level-list{display:flex;flex-direction:column;gap:var(--app-space-1)}
.level-option{display:flex;align-items:center;gap:var(--app-space-3);width:100%;min-height:44px;padding:5px var(--app-space-3) 5px var(--app-space-2);border:1px solid var(--app-line);border-radius:var(--app-radius-md);background:var(--app-surface);color:var(--app-ink);font:inherit;text-align:left;cursor:pointer;transition:border-color var(--app-motion-fast) var(--app-ease-out),background-color var(--app-motion-fast) var(--app-ease-out),box-shadow var(--app-motion-fast) var(--app-ease-out)}
.level-option:hover:not(:disabled){border-color:var(--app-line-strong);background:var(--app-hover)}
.level-option:focus-visible{outline:2px solid var(--app-ink);outline-offset:1px}
.level-option.is-active{border-color:var(--app-ink);box-shadow:inset 0 0 0 .5px var(--app-ink);background:var(--app-surface)}
.level-option:disabled{cursor:not-allowed;background:var(--app-bg)}
.level-option:disabled .level-option__text strong{color:var(--app-ink-3)}
.level-option__icon{display:inline-flex;align-items:center;justify-content:center;flex:none;width:28px;height:28px;border-radius:var(--app-radius-sm);background:var(--app-sidebar);color:var(--app-ink-2)}
.level-option.is-active .level-option__icon{background:var(--app-ink);color:var(--app-surface)}
.level-option__text{display:flex;align-items:baseline;gap:var(--app-space-3);flex:1;min-width:0}
.level-option__text strong{flex:none;min-width:3.5em;font-size:var(--app-text-base);font-weight:500;color:var(--app-ink)}
.level-option__text small{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--app-text-sm);color:var(--app-ink-3)}
.level-option:disabled .level-option__icon{background:transparent;color:var(--app-ink-3)}
.level-option__check{display:inline-flex;flex:none;width:16px;color:var(--app-ink);opacity:0;transform:scale(.8);transition:opacity var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-fast) var(--app-ease-spring)}
.level-option.is-active .level-option__check{opacity:1;transform:none}

/* settings */
.setting-list{display:flex;flex-direction:column;border:1px solid var(--app-line);border-radius:var(--app-radius-md);overflow:hidden}
.setting-row{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-4);min-height:var(--app-row-h);padding:var(--app-space-2) var(--app-space-3);cursor:pointer}
.setting-row + .setting-row{border-top:1px solid var(--app-line)}
.setting-row__text{display:flex;flex-direction:column;gap:2px;min-width:0;color:var(--app-ink);font-size:var(--app-text-base)}
.setting-row__text small{font-size:var(--app-text-sm);color:var(--app-ink-3)}

.share-info{display:flex;align-items:flex-start;gap:var(--app-space-2);flex:1;min-width:0;margin:0;color:var(--app-ink-2);font-size:var(--app-text-sm);line-height:1.5;text-align:left}
.share-info :deep(.t-icon){flex:none;margin-top:2px;color:var(--app-ink-2)}
.share-info__dot{flex:none;width:7px;height:7px;margin:6px 3px 0;border-radius:50%;background:var(--app-status-pending)}
.setting-row.is-locked{cursor:default}
.setting-lock{display:inline-flex;align-items:center;gap:var(--app-space-1);flex:none;height:24px;padding:0 var(--app-space-2);border-radius:var(--app-radius-pill);background:var(--app-sidebar);color:var(--app-ink-2);font-size:var(--app-text-xs);font-weight:500;white-space:nowrap}
.share-error{margin:0;color:var(--app-status-danger);font-size:var(--app-text-sm)}
.share-dialog__footer{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-4)}
.share-dialog__actions{display:flex;flex:none;justify-content:flex-end;gap:var(--app-space-2);margin-left:auto}
.share-dialog__actions :deep(.t-button--theme-primary:not(:disabled)) { color:var(--app-surface) }
@media (prefers-reduced-motion:reduce){
  .share-seg__thumb,.share-seg__item,.level-option,.level-option__check,.share-fade-enter-active,.share-fade-leave-active{transition:none}
}
@media (max-width:600px){
  .share-seg__item{height:40px}
  .share-dialog__footer{flex-direction:column;align-items:stretch;gap:var(--app-space-3)}
  .share-dialog__actions{margin-left:0}
  .share-dialog__actions > .t-button{flex:1;min-height:44px}
  .level-option{min-height:56px}
  .level-option__text{flex-direction:column;align-items:flex-start;gap:2px}
  .level-option__text small{white-space:normal}
}
</style>

<style>
/* Teleported dialog chrome: calm header rule, scrollable body; a full-height sheet below 600px. */
.t-dialog.share-dialog .t-dialog__header{padding-bottom:var(--app-space-4);border-bottom:1px solid var(--app-line)}
.t-dialog.share-dialog{display:flex;flex-direction:column;box-sizing:border-box;height:var(--app-dialog-sheet-height)}
.t-dialog.share-dialog .t-dialog__header,.t-dialog.share-dialog .t-dialog__footer{flex:none}
.t-dialog.share-dialog .t-dialog__body{flex:1;min-height:0;overscroll-behavior:contain;overflow-y:auto;padding-top:var(--app-space-4)}
.t-dialog.share-dialog .t-dialog__footer{border-top:1px solid var(--app-line);padding-top:var(--app-space-3)}
.share-dialog--sheet .t-dialog__position.t-dialog--center{padding:0;align-items:stretch}
.share-dialog--sheet .t-dialog.share-dialog{display:flex;flex-direction:column;box-sizing:border-box;width:100%;height:100dvh;max-height:100dvh;max-width:100vw;margin:0;border:0;border-radius:0}
.share-dialog--sheet .t-dialog.share-dialog .t-dialog__header{flex:none}
.share-dialog--sheet .t-dialog.share-dialog .t-dialog__body{flex:1;min-height:0;max-height:none;overflow-y:auto;overscroll-behavior:contain}
.share-dialog--sheet .t-dialog.share-dialog .t-dialog__footer{flex:none;padding-bottom:calc(var(--app-space-3) + env(safe-area-inset-bottom))}
</style>
