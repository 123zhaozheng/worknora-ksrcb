<script setup lang="ts">
// 「访问与共享」 tab of a knowledge base (mockup 02_kb_access). Grants to
// people and groups apply immediately; department sharing and plaza
// publishing go through approvals (docs/bank/space-sharing-contract.md §3.4).
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import {
  bankSpace, GRANT_LEVELS, atLeast,
  type AccessLevel, type Grant, type GrantLevel, type LibraryAccess, type MyAccess, type ShareRequest,
} from '@/api/bankSpace'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import ShareDialog from '@/components/bank/ShareDialog.vue'
import { errorText, grantableLevels, httpStatus, initials, requestTone, shortTime, type ShareMode } from '@/components/bank/shareModel'

const props = withDefaults(defineProps<{ kbId: string; kbName?: string; refreshKey?: number; backLabel?: string; effective?: MyAccess | null }>(), {
  kbName: '', refreshKey: 0, backLabel: '',
})
const emit = defineEmits<{ back: []; changed: [] }>()
const { t } = useI18n()

const access = ref<LibraryAccess | null>(null)
const mine = ref<MyAccess | null>(null)
const loading = ref(true)
const loadError = ref('')
const busy = ref<Record<string, boolean>>({})
const dialogVisible = ref(false)
const dialogMode = ref<ShareMode>('members')
let controller: AbortController | null = null

async function load(quiet = false) {
  controller?.abort()
  const call = new AbortController(); controller = call
  if (!quiet) loading.value = true
  loadError.value = ''
  try {
    const data = await bankSpace.access(props.kbId, call.signal)
    if (controller !== call) return
    access.value = data; mine.value = null
  } catch (e) {
    if (controller !== call) return
    // A plain reader may not see the share list; fall back to their own level.
    if (httpStatus(e) === 403) {
      try { mine.value = await bankSpace.myAccess(props.kbId, call.signal); access.value = null; return } catch { /* show the error below */ }
    }
    if (!quiet || !access.value) loadError.value = errorText(e) || t('bankShare.common.loadFailed')
    else MessagePlugin.error(errorText(e) || t('bankShare.common.loadFailed'))
  } finally {
    if (controller === call) loading.value = false
  }
}
watch(() => props.kbId, id => { access.value = null; mine.value = null; if (id) void load() }, { immediate: true })
watch(() => props.refreshKey, () => void load(true))
onBeforeUnmount(() => { controller?.abort(); flashTimers.forEach(clearTimeout) })

const canManage = computed(() => !!access.value?.can_manage)
const canReshare = computed(() => !!access.value?.can_reshare)
const canGrant = computed(() => canManage.value || canReshare.value)
const myLevel = computed<AccessLevel | null>(() => access.value?.my_level ?? mine.value?.level ?? null)
const grants = computed(() => access.value?.grants ?? [])
const memberGrants = computed(() => grants.value.filter(g => g.subject.type === 'user' || g.subject.type === 'group'))
const departmentGrants = computed(() => grants.value.filter(g => g.subject.type === 'department'))
const plazaGrant = computed(() => grants.value.find(g => g.subject.type === 'plaza') ?? null)
const deptRequest = computed(() => access.value?.department_request ?? null)
const plazaRequest = computed(() => access.value?.plaza_request ?? null)
const policy = computed(() => access.value?.policy ?? null)
const levelOptions = computed(() => grantableLevels(myLevel.value).map(level => ({ value: level, label: t(`bankSpace.level.${level}`) })))
const editableGrant = (g: Grant) => canGrant.value && atLeast(myLevel.value, g.level)

// ---- summary strip ----
type Tone = 'ok' | 'pending' | 'danger' | 'idle'
const deptState = computed(() => departmentGrants.value.length ? 'shared' : deptRequest.value?.status === 'pending' ? 'pending'
  : deptRequest.value?.status === 'rejected' ? 'rejected' : 'none')
const plazaState = computed(() => plazaGrant.value ? 'published' : plazaRequest.value?.status === 'pending' ? 'pending'
  : plazaRequest.value?.status === 'rejected' ? 'rejected' : 'none')
const toneOf = (s: string): Tone => (s === 'shared' || s === 'published' ? 'ok' : s === 'pending' ? 'pending' : s === 'rejected' ? 'danger' : 'idle')
const strip = computed(() => {
  const n = memberGrants.value.length
  const users = memberGrants.value.filter(g => g.subject.type === 'user').length
  const dept = deptState.value, plaza = plazaState.value
  const deptSub = dept === 'shared' ? departmentGrants.value.map(g => g.subject.name).join('、')
    : dept === 'pending' && deptRequest.value ? requestStatusLabel(deptRequest.value)
      : ''
  const plazaSub = plaza === 'published' ? (plazaGrant.value?.category || '')
    : plaza === 'pending' && plazaRequest.value ? requestStatusLabel(plazaRequest.value)
      : ''
  return [
    {
      key: 'members', target: 'kb-access-members', tone: 'idle' as Tone, label: t('bankShare.strip.members'),
      // A count reads as a summary figure; the two approval-bound segments read as states.
      num: n || undefined, unit: t('bankShare.strip.membersUnit'),
      value: n ? '' : t('bankShare.strip.membersNone'),
      sub: n ? t('bankShare.strip.membersSub', { users, groups: n - users }) : '',
    },
    { key: 'department', target: 'kb-access-dept', tone: toneOf(dept), label: t('bankShare.strip.department'), value: t(`bankShare.strip.${dept}`), sub: deptSub },
    {
      key: 'plaza', target: 'kb-access-plaza', tone: toneOf(plaza), label: t('bankShare.strip.plaza'),
      value: t(`bankShare.strip.${plaza === 'none' ? 'unpublished' : plaza}`), sub: plazaSub,
    },
  ]
})
// The member count pops once when it changes after the first load.
const countBump = ref(0)
watch(() => memberGrants.value.length, (n, before) => { if (before && n !== before) countBump.value++ })
function jump(id: string) {
  const reduce = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  document.getElementById(id)?.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'start' })
}

// ---- row presentation ----
const avatarTone = (name: string) => {
  let h = 0
  for (const ch of name || '') h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return `tone-${h % 4}`
}
const flagText = (g: Grant) => [g.watermark ? t('bankShare.members.flagWatermark') : '', g.reshare ? t('bankShare.members.flagReshare') : ''].filter(Boolean)
// One open popover at a time: `level:<id>` or `more:<id>`.
const openMenu = ref('')
function onMenu(key: string, visible: boolean) {
  if (visible) openMenu.value = key
  else if (openMenu.value === key) openMenu.value = ''
}
function pickLevel(g: Grant, level: GrantLevel) {
  openMenu.value = ''
  if (level !== g.level) void patchGrant(g, { level })
}
// app-flash on a row after a saved change; re-armed on every change.
const flashed = ref<Record<string, boolean>>({})
const flashTimers = new Map<string, ReturnType<typeof setTimeout>>()
function flash(id: string) {
  const { [id]: _was, ...rest } = flashed.value
  flashed.value = rest
  clearTimeout(flashTimers.get(id))
  void nextTick(() => requestAnimationFrame(() => {
    flashed.value = { ...flashed.value, [id]: true }
    flashTimers.set(id, setTimeout(() => {
      const { [id]: _done, ...left } = flashed.value
      flashed.value = left; flashTimers.delete(id)
    }, 1000))
  }))
}

// ---- mutations with optimistic updates ----
function replaceGrant(next: Grant) {
  if (!access.value) return
  access.value = { ...access.value, grants: access.value.grants.map(g => (g.id === next.id ? next : g)) }
}
async function patchGrant(g: Grant, patch: Partial<Pick<Grant, 'level' | 'watermark' | 'reshare'>>) {
  if (busy.value[g.id]) return
  const before = { ...g }
  replaceGrant({ ...g, ...patch })
  busy.value = { ...busy.value, [g.id]: true }
  try {
    const saved = await bankSpace.updateGrant(props.kbId, g.id, patch)
    replaceGrant(saved && saved.id ? saved : { ...before, ...patch })
    flash(g.id)
    MessagePlugin.success(t('bankShare.common.saved'))
    emit('changed')
  } catch (e) {
    replaceGrant(before)
    MessagePlugin.error(`${t('bankShare.common.saveFailed')}${errorText(e) ? `：${errorText(e)}` : ''}`)
  } finally {
    const { [g.id]: _drop, ...rest } = busy.value; busy.value = rest
  }
}
function confirmAction(body: string, onConfirm: () => Promise<void>, theme: 'danger' | 'default' = 'danger') {
  const dlg = DialogPlugin.confirm({
    header: t('bankShare.common.confirm'), body, theme: theme === 'danger' ? 'warning' : 'info',
    confirmBtn: { content: t('bankShare.common.confirm'), theme: theme === 'danger' ? 'danger' : 'primary' },
    cancelBtn: t('bankShare.common.cancel'),
    onConfirm: async () => { dlg.hide(); await onConfirm() },
    onClose: () => dlg.hide(),
  })
}
function removeGrant(g: Grant, success: string, body: string) {
  confirmAction(body, async () => {
    if (!access.value) return
    const list = access.value.grants, index = list.findIndex(x => x.id === g.id)
    access.value = { ...access.value, grants: list.filter(x => x.id !== g.id) }
    try {
      await bankSpace.removeGrant(props.kbId, g.id)
      MessagePlugin.success(success)
      emit('changed')
      if (g.subject.type !== 'user' && g.subject.type !== 'group') void load(true)
    } catch (e) {
      if (access.value) {
        const restored = [...access.value.grants]; restored.splice(Math.max(0, index), 0, g)
        access.value = { ...access.value, grants: restored }
      }
      MessagePlugin.error(`${t('bankShare.common.removeFailed')}${errorText(e) ? `：${errorText(e)}` : ''}`)
    }
  })
}
function withdraw(r: ShareRequest) {
  confirmAction(t(r.kind === 'department_share' ? 'bankShare.department.withdrawConfirm' : 'bankShare.plaza.withdrawConfirm'), async () => {
    const key = `req:${r.id}`
    busy.value = { ...busy.value, [key]: true }
    try {
      const next = await bankSpace.withdrawRequest(r.id)
      if (access.value) {
        const field = r.kind === 'department_share' ? 'department_request' : 'plaza_request'
        access.value = { ...access.value, [field]: next && next.id ? next : { ...r, status: 'withdrawn' } }
      }
      MessagePlugin.success(t(r.kind === 'department_share' ? 'bankShare.department.withdrawn' : 'bankShare.plaza.withdrawn'))
      emit('changed')
    } catch (e) {
      MessagePlugin.error(httpStatus(e) === 409 ? t('bankShare.dialog.conflict') : t('bankShare.common.actionFailed', { message: errorText(e) || '' }))
      void load(true)
    } finally {
      const { [key]: _drop, ...rest } = busy.value; busy.value = rest
    }
  }, 'default')
}
function openDialog(mode: ShareMode) { dialogMode.value = mode; dialogVisible.value = true }
// Rows enter in sequence only when the list first arrives; later additions use
// the TransitionGroup enter and a one-off flash instead.
const staggering = ref(true)
let staggerTimer: ReturnType<typeof setTimeout> | undefined
watch(() => !!access.value, has => { if (has && staggering.value) { clearTimeout(staggerTimer); staggerTimer = setTimeout(() => { staggering.value = false }, 900) } })
onBeforeUnmount(() => clearTimeout(staggerTimer))
async function onDialogDone() {
  const before = new Set(memberGrants.value.map(g => g.id))
  emit('changed')
  await load(true)
  for (const g of memberGrants.value) if (!before.has(g.id)) flash(g.id)
}

// ---- request presentation ----
function requestStatusLabel(r: ShareRequest) {
  if (r.status === 'pending') return t(`bankShare.request.pending_${r.approver.kind}`)
  return t(`bankShare.request.${r.status}`)
}
function timelineMeta(step: ShareRequest['timeline'][number], r?: ShareRequest | null) {
  const meta = [step.actor_name, shortTime(step.at)].filter(Boolean).join(' · ')
  // The step being waited on names who it is waiting for.
  if (meta || step.state !== 'current' || !r?.approver.names.length) return meta
  return t('bankShare.request.waitingFor', { names: r.approver.names.join('、') })
}
const showDeptRequest = computed(() => !!deptRequest.value && (deptRequest.value.status !== 'approved' || !departmentGrants.value.length))
const showPlazaRequest = computed(() => !!plazaRequest.value && (plazaRequest.value.status !== 'approved' || !plazaGrant.value))
const deptPending = computed(() => deptRequest.value?.status === 'pending')
const plazaPending = computed(() => plazaRequest.value?.status === 'pending')
const ladder = [...GRANT_LEVELS].reverse()
// Readers (no share list, or a list they cannot change) see one calm panel: their level and the scale.
const readonlyLevel = computed<AccessLevel | null>(() => (mine.value && !access.value ? mine.value.level : access.value && !canGrant.value ? access.value.my_level : null))
const effective = computed(() => mine.value || props.effective)
const restricted = computed(() => effective.value?.can_download === false && atLeast(readonlyLevel.value, 'download'))
const capabilities = computed(() => (['search_only', 'read', 'download', 'edit'] as GrantLevel[]).map(level => ({
  level, on: atLeast(readonlyLevel.value, level) && (level !== 'download' || !restricted.value),
  text: level === 'read' && effective.value?.parsed_only ? '阅读解析正文' : t(`bankShare.readonly.cap.${level}`),
})))
</script>

<template>
  <div class="kb-access" :aria-busy="loading">
    <button v-if="props.backLabel" type="button" class="kb-access__back" @click="emit('back')">
      <KxzIcon name="chevron-left" size="15px" />{{ props.backLabel }}
    </button>

    <div v-if="loading && !access && !mine" class="kb-access__grid" role="status" :aria-label="t('bankShare.common.loading')">
      <div class="kb-access__main">
        <div class="access-summary access-summary--skeleton">
          <span v-for="i in 3" :key="i" class="summary-seg"><i class="app-skeleton sk-line sk-line--sm" /><i class="app-skeleton sk-line sk-line--md" /></span>
        </div>
        <div class="access-panel">
          <i class="app-skeleton sk-line sk-line--title" />
          <div v-for="i in 3" :key="i" class="sk-row"><i class="app-skeleton sk-avatar" /><i class="app-skeleton sk-line sk-line--md" /><i class="app-skeleton sk-line sk-line--tag" /></div>
        </div>
      </div>
      <div class="kb-access__aside"><div class="access-panel"><i class="app-skeleton sk-line sk-line--title" /><i v-for="i in 4" :key="i" class="app-skeleton sk-line sk-line--md" /></div></div>
    </div>
    <div v-else-if="loadError" class="kb-access__state" role="alert">
      <span class="state-icon"><KxzIcon name="error-circle" size="20px" /></span>
      <p>{{ loadError }}</p>
      <t-button variant="outline" @click="load()">{{ t('bankShare.common.retry') }}</t-button>
    </div>

    <div v-else-if="access || mine" class="kb-access__grid app-enter" :class="{ 'is-readonly': !!readonlyLevel }">
      <div class="kb-access__main">
        <!-- Readers: their own level and what it allows, nothing to manage. -->
        <section v-if="readonlyLevel" class="access-panel readonly" aria-labelledby="kb-access-mine-title">
          <header class="access-panel__head">
            <div class="access-panel__title"><h2 id="kb-access-mine-title">{{ t('bankShare.readonly.title') }}</h2><span class="title-note">{{ t('bankShare.readonly.note') }}</span></div>
          </header>
          <div class="readonly-hero">
            <StatusBadge v-if="restricted && readonlyLevel === 'download'" label="可阅读" />
            <AccessLevelTag v-else :level="readonlyLevel" size="medium" />
            <span v-if="effective?.parsed_only && effective.can_preview" class="readonly-hero__text">可阅读解析正文，原件预览和下载受限。</span>
            <span v-else-if="restricted" class="readonly-hero__text">当前权限不允许下载原件。</span>
            <span v-else class="readonly-hero__text">{{ t(`bankSpace.levelHint.${readonlyLevel}`) }}</span>
          </div>
          <ul class="readonly-caps" :aria-label="t('bankShare.readonly.capsLabel')">
            <li v-for="c in capabilities" :key="c.level" :class="{ 'is-on': c.on }">
              <KxzIcon :name="c.on ? 'check' : 'close'" size="14px" aria-hidden="true" />
              <span>{{ c.text }}</span>
              <span class="sr-only">{{ c.on ? t('bankShare.readonly.capOn') : t('bankShare.readonly.capOff') }}</span>
            </li>
          </ul>
          <p v-if="effective?.watermark" class="readonly-flag"><KxzIcon name="secured" size="14px" />{{ t('bankShare.readonly.watermarkOn') }}</p>
          <p v-if="effective?.can_preview && effective.can_print === false" class="readonly-flag">应用内打印受限</p>
          <div class="readonly-scale">
            <h3 class="readonly-scale__title">{{ t('bankShare.readonly.scaleTitle') }}</h3>
            <ol class="ladder ladder--row">
              <li v-for="level in GRANT_LEVELS" :key="level" class="ladder__step" :class="{ 'is-included': atLeast(readonlyLevel, level), 'is-current': readonlyLevel === level }">
                <i class="ladder__dot" aria-hidden="true" />
                <span class="ladder__body">
                  <span class="ladder__title"><AccessLevelTag :level="level" exact /><em v-if="readonlyLevel === level">{{ t('bankShare.ladder.current') }}</em></span>
                  <small>{{ t(`bankSpace.levelHint.${level}`) }}</small>
                </span>
              </li>
            </ol>
            <p class="ladder-foot__note">{{ t('bankShare.readonly.scaleNote') }}</p>
          </div>
        </section>

        <template v-else-if="access">
          <div class="access-summary" role="list">
            <button v-for="item in strip" :key="item.key" type="button" role="listitem" class="summary-seg"
              :aria-label="t('bankShare.strip.jump', { name: item.label })" @click="jump(item.target)">
              <span class="summary-seg__label">{{ item.label }}</span>
              <span v-if="item.num" class="summary-seg__value">
                <span :key="countBump" class="summary-seg__num" :class="{ 'app-count-bump': countBump > 0 }">{{ item.num }}</span><span class="summary-seg__unit">{{ item.unit }}</span>
              </span>
              <span v-else class="summary-seg__value"><i class="state-dot" :class="`is-${item.tone}`" aria-hidden="true" />{{ item.value }}</span>
              <span v-if="item.sub" class="summary-seg__sub">{{ item.sub }}</span>
            </button>
          </div>

          <p v-if="!canManage && myLevel" class="access-note">
            <KxzIcon name="info-circle" size="16px" />{{ t('bankShare.readonly.canReshare', { level: t(`bankSpace.level.${myLevel}`) }) }}
          </p>

          <!-- Members and groups -->
          <section id="kb-access-members" class="access-panel" aria-labelledby="kb-access-members-title">
            <header class="access-panel__head">
              <div class="access-panel__title">
                <h2 id="kb-access-members-title">{{ t('bankShare.members.title') }}</h2>
                <t-tooltip :content="t('bankShare.members.helper')"><span class="title-info" role="img" data-kxz-action tabindex="0" :aria-label="t('bankShare.members.helper')"><KxzIcon name="info-circle" size="14px" /></span></t-tooltip>
              </div>
              <t-button v-if="canGrant && memberGrants.length" variant="outline" @click="openDialog('members')">
                <template #icon><KxzIcon name="add" /></template>{{ t('bankShare.members.add') }}
              </t-button>
            </header>
            <div v-if="!memberGrants.length" class="access-empty">
              <span class="state-icon"><KxzIcon name="usergroup" size="20px" /></span>
              <strong>{{ t('bankShare.members.empty') }}</strong>
              <t-button v-if="canGrant" variant="outline" @click="openDialog('members')">
                <template #icon><KxzIcon name="add" /></template>{{ t('bankShare.members.add') }}
              </t-button>
            </div>
            <TransitionGroup v-else tag="ul" name="grant" class="grant-list" :class="{ 'app-stagger': staggering }">
              <li v-for="(g, i) in memberGrants" :key="g.id" class="grant-row app-reveal-host" :style="{ '--i': i }"
                :class="{ 'is-busy': busy[g.id], 'app-flash': flashed[g.id], 'is-open': openMenu.endsWith(`:${g.id}`) }">
                <span class="subject-avatar" :class="g.subject.type === 'group' ? 'is-group' : avatarTone(g.subject.name)" aria-hidden="true">
                  <KxzIcon v-if="g.subject.type === 'group'" name="usergroup" size="16px" />
                  <template v-else>{{ initials(g.subject.name) }}</template>
                </span>
                <span class="grant-row__name">
                  <strong>{{ g.subject.name }}</strong>
                  <small>{{ [t(`bankSpace.subject.${g.subject.type}`), g.subject.detail].filter(Boolean).join(' · ') }}</small>
                  <small class="grant-row__meta-narrow">{{ [...flagText(g), t('bankShare.members.grantedBy', { name: g.created_by_name || '—' })].join(' · ') }}</small>
                </span>
                <span class="grant-row__flags">
                  <t-tooltip v-if="g.watermark" :content="t('bankShare.ladder.watermark')">
                    <span class="flag-icon" role="img" tabindex="0" :aria-label="t('bankShare.ladder.watermarkTitle')"><KxzIcon name="secured" size="15px" /></span>
                  </t-tooltip>
                  <t-tooltip v-if="g.reshare" :content="t('bankShare.ladder.reshare')">
                    <span class="flag-icon" role="img" tabindex="0" :aria-label="t('bankShare.ladder.reshareTitle')"><KxzIcon name="share-1" size="15px" /></span>
                  </t-tooltip>
                </span>
                <span class="grant-row__by" :title="shortTime(g.created_at)">{{ t('bankShare.members.grantedBy', { name: g.created_by_name || '—' }) }}</span>
                <span class="grant-row__level">
                  <t-popup v-if="editableGrant(g)" trigger="click" placement="bottom-right" overlay-class-name="wk-popover kb-access-pop"
                    :visible="openMenu === `level:${g.id}`" @visible-change="(v: boolean) => onMenu(`level:${g.id}`, v)">
                    <button type="button" class="level-trigger" :disabled="busy[g.id]" aria-haspopup="listbox"
                      :aria-expanded="openMenu === `level:${g.id}`" :aria-label="`${t('bankShare.members.changeLevel')}：${t(`bankSpace.level.${g.level}`)}`">
                      <AccessLevelTag :level="g.level" exact /><KxzIcon name="chevron-down" size="14px" class="level-trigger__chevron" />
                    </button>
                    <template #content>
                      <div class="kb-access-menu" role="listbox" :aria-label="t('bankShare.members.changeLevel')">
                        <button v-for="o in levelOptions" :key="o.value" type="button" role="option" class="kb-access-menu__item"
                          :class="{ 'is-active': o.value === g.level }" :aria-selected="o.value === g.level" @click="pickLevel(g, o.value)">
                          <span class="kb-access-menu__text"><strong>{{ o.label }}</strong><small>{{ t(`bankSpace.levelHint.${o.value}`) }}</small></span>
                          <KxzIcon v-if="o.value === g.level" name="check" size="16px" class="kb-access-menu__check" />
                        </button>
                      </div>
                    </template>
                  </t-popup>
                  <AccessLevelTag v-else :level="g.level" hint />
                </span>
                <span class="grant-row__more app-reveal">
                  <t-popup v-if="editableGrant(g)" trigger="click" placement="bottom-right" overlay-class-name="wk-popover kb-access-pop"
                    :visible="openMenu === `more:${g.id}`" @visible-change="(v: boolean) => onMenu(`more:${g.id}`, v)">
                    <t-tooltip :content="t('bankShare.members.options')">
                      <t-button variant="text" shape="square" size="small" :disabled="busy[g.id]" :aria-label="t('bankShare.members.options')">
                        <template #icon><KxzIcon name="ellipsis" /></template>
                      </t-button>
                    </t-tooltip>
                    <template #content>
                      <div class="kb-access-menu kb-access-menu--options">
                        <p class="kb-access-menu__title">{{ t('bankShare.members.optionsTitle') }}</p>
                        <label class="kb-access-menu__setting">
                          <span class="kb-access-menu__text"><strong>{{ t('bankShare.ladder.watermarkTitle') }}</strong><small>{{ t('bankShare.ladder.watermarkText') }}</small></span>
                          <t-switch size="small" :value="g.watermark" :disabled="busy[g.id]" @change="(v: unknown) => patchGrant(g, { watermark: !!v })" />
                        </label>
                        <label class="kb-access-menu__setting">
                          <span class="kb-access-menu__text"><strong>{{ t('bankShare.ladder.reshareTitle') }}</strong><small>{{ t('bankShare.ladder.reshareText') }}</small></span>
                          <t-switch size="small" :value="g.reshare" :disabled="busy[g.id]" @change="(v: unknown) => patchGrant(g, { reshare: !!v })" />
                        </label>
                        <span class="kb-access-menu__sep" aria-hidden="true" />
                        <button type="button" class="kb-access-menu__item is-danger" :disabled="busy[g.id]"
                          @click="openMenu = ''; removeGrant(g, t('bankShare.common.removed'), t('bankShare.members.removeConfirm', { name: g.subject.name }))">
                          <KxzIcon name="delete" size="16px" /><span>{{ t('bankShare.members.removeAccess') }}</span>
                        </button>
                      </div>
                    </template>
                  </t-popup>
                </span>
              </li>
            </TransitionGroup>
          </section>

          <!-- Department -->
          <section id="kb-access-dept" class="access-panel" aria-labelledby="kb-access-dept-title">
            <header class="access-panel__head">
              <div class="access-panel__title">
                <h2 id="kb-access-dept-title">{{ t('bankShare.department.title') }}</h2>
                <span v-if="canManage" class="title-note">{{ t('bankShare.dialog.modes.department.caption') }}</span>
                <t-tooltip v-else :content="t('bankShare.department.reshareOnly')"><span class="title-info" role="img" data-kxz-action tabindex="0" :aria-label="t('bankShare.department.reshareOnly')"><KxzIcon name="info-circle" size="14px" /></span></t-tooltip>
              </div>
              <StatusBadge v-if="showDeptRequest && deptRequest" :tone="requestTone(deptRequest)"
                :title="requestStatusLabel(deptRequest)" :label="deptPending ? '审批中' : requestStatusLabel(deptRequest)" />
              <t-button v-else-if="canManage && departmentGrants.length" variant="outline" @click="openDialog('department')">{{ t('bankShare.department.apply') }}</t-button>
            </header>
            <TransitionGroup v-if="departmentGrants.length" tag="ul" name="grant" class="grant-list">
              <li v-for="g in departmentGrants" :key="g.id" class="grant-row grant-row--plain app-reveal-host">
                <span class="subject-avatar is-group" aria-hidden="true"><KxzIcon name="building-1" size="16px" /></span>
                <span class="grant-row__name">
                  <strong>{{ t('bankShare.department.sharedTo', { name: g.subject.name }) }}</strong>
                  <small>{{ [g.subject.detail, g.watermark ? t('bankSpace.watermark') : '', t('bankShare.members.grantedBy', { name: g.created_by_name || '—' })].filter(Boolean).join(' · ') }}</small>
                </span>
                <span class="grant-row__level"><AccessLevelTag :level="g.level" hint /></span>
                <span class="grant-row__remove">
                  <t-button v-if="canManage" variant="text" size="small" class="app-reveal remove-button"
                    @click="removeGrant(g, t('bankShare.department.cancelled'), t('bankShare.department.cancelConfirm', { name: g.subject.name }))">
                    {{ t('bankShare.department.cancel') }}
                  </t-button>
                </span>
              </li>
            </TransitionGroup>
            <div v-if="showDeptRequest && deptRequest" class="request-block" :class="{ 'has-top': departmentGrants.length }">
              <dl class="request-facts">
                <div><dt>{{ t('bankShare.request.targetLabel') }}</dt><dd>{{ deptRequest.target.department_name || '—' }}<span v-if="deptRequest.target.member_count" class="muted">{{ t('bankShare.department.sharedMeta', { count: deptRequest.target.member_count }) }}</span></dd></div>
                <div>
                  <dt>{{ t('bankShare.request.levelLabel') }}</dt>
                  <dd>
                    <AccessLevelTag :level="deptRequest.decided_level || deptRequest.level" />
                    <span v-if="!atLeast(deptRequest.decided_level || deptRequest.level, 'download')" class="muted">{{ t('bankShare.department.noDownload') }}</span>
                    <span v-if="deptRequest.watermark" class="muted">· {{ t('bankSpace.watermark') }}</span>
                  </dd>
                </div>
                <div v-if="deptRequest.approver.names.length">
                  <dt>{{ t('bankShare.request.approverLabel') }}</dt>
                  <dd>{{ deptRequest.approver.names.join('、') }}<span class="muted">{{ t(`bankSpace.approver.${deptRequest.approver.kind}`) }}</span></dd>
                </div>
                <div><dt>{{ t('bankShare.request.submittedLabel') }}</dt><dd>{{ shortTime(deptRequest.created_at) || '—' }}<template v-if="deptRequest.escalated && deptRequest.status === 'pending'"> · {{ t('bankShare.request.escalated') }}</template></dd></div>
                <div v-if="deptRequest.note" class="request-facts__wide"><dt>{{ t('bankShare.request.noteLabel') }}</dt><dd>{{ deptRequest.note }}</dd></div>
                <div v-if="deptRequest.comment" class="request-facts__wide"><dt>{{ t('bankShare.request.commentLabel') }}</dt><dd>{{ deptRequest.comment }}</dd></div>
              </dl>
              <ol v-if="deptRequest.timeline?.length" class="timeline" :aria-label="t('bankShare.request.timeline')">
                <li v-for="(step, i) in deptRequest.timeline" :key="i" class="timeline__step" :class="`is-${step.state}`">
                  <i class="timeline__dot" aria-hidden="true" />
                  <strong>{{ step.label }}</strong>
                  <small v-if="timelineMeta(step, deptRequest)">{{ timelineMeta(step, deptRequest) }}</small>
                </li>
              </ol>
              <div v-if="canManage" class="request-block__actions">
                <t-button v-if="deptPending" variant="outline" :loading="busy[`req:${deptRequest.id}`]" @click="withdraw(deptRequest)">{{ t('bankShare.department.withdraw') }}</t-button>
                <t-button v-else theme="primary" @click="openDialog('department')">{{ t('bankShare.department.reapply') }}</t-button>
              </div>
            </div>
            <div v-if="!departmentGrants.length && !showDeptRequest" class="state-block">
              <span class="state-icon"><KxzIcon name="building-1" size="18px" /></span>
              <span class="state-block__text"><strong>{{ t('bankShare.department.emptyTitle') }}</strong></span>
              <t-button v-if="canManage" variant="outline" @click="openDialog('department')">{{ t('bankShare.department.apply') }}</t-button>
            </div>
          </section>

          <!-- Plaza -->
          <section id="kb-access-plaza" class="access-panel" aria-labelledby="kb-access-plaza-title">
            <header class="access-panel__head">
              <div class="access-panel__title">
                <h2 id="kb-access-plaza-title">{{ t('bankShare.plaza.title') }}</h2>
                <span v-if="canManage" class="title-note">{{ t('bankShare.dialog.modes.plaza.caption') }}</span>
                <t-tooltip v-else :content="t('bankShare.plaza.reshareOnly')"><span class="title-info" role="img" data-kxz-action tabindex="0" :aria-label="t('bankShare.plaza.reshareOnly')"><KxzIcon name="info-circle" size="14px" /></span></t-tooltip>
              </div>
              <StatusBadge v-if="showPlazaRequest && plazaRequest" :tone="requestTone(plazaRequest)"
                :title="requestStatusLabel(plazaRequest)" :label="plazaPending ? '审批中' : requestStatusLabel(plazaRequest)" />
            </header>
            <div v-if="plazaGrant" class="grant-row grant-row--plain grant-row--single app-reveal-host">
              <span class="subject-avatar is-group" aria-hidden="true"><KxzIcon name="internet" size="16px" /></span>
              <span class="grant-row__name">
                <strong>{{ t('bankShare.plaza.published') }}</strong>
                <small v-if="plazaGrant.category || plazaGrant.watermark">{{ [plazaGrant.category, plazaGrant.watermark ? t('bankSpace.watermark') : ''].filter(Boolean).join(' · ') }}</small>
              </span>
              <span class="grant-row__level"><AccessLevelTag :level="plazaGrant.level" hint /></span>
              <span class="grant-row__remove">
                <t-button v-if="canManage" variant="text" size="small" class="app-reveal remove-button"
                  @click="removeGrant(plazaGrant, t('bankShare.plaza.unpublished'), t('bankShare.plaza.unpublishConfirm'))">
                  {{ t('bankShare.plaza.unpublish') }}
                </t-button>
              </span>
            </div>
            <div v-if="canManage && plazaGrant && !plazaPending" class="state-block">
              <span>{{ t('bankShare.dialog.bannerPlaza') }}</span>
              <t-button variant="outline" @click="openDialog('plaza')">{{ t('bankShare.dialog.append') }}</t-button>
            </div>
            <div v-if="showPlazaRequest && plazaRequest" class="request-block" :class="{ 'has-top': !!plazaGrant }">
              <dl class="request-facts">
                <div v-if="plazaRequest.documents?.length"><dt>{{ t('bankShare.dialog.batchTitle') }}</dt><dd>{{ t('bankShare.dialog.selected', { count: plazaRequest.documents.length }) }}</dd></div>
                <div><dt>{{ t('bankShare.request.categoryLabel') }}</dt><dd>{{ plazaRequest.category || '—' }}</dd></div>
                <div><dt>{{ t('bankShare.request.levelLabel') }}</dt><dd><AccessLevelTag :level="plazaRequest.decided_level || plazaRequest.level" /><span v-if="plazaRequest.watermark" class="muted">· {{ t('bankSpace.watermark') }}</span></dd></div>
                <div v-if="plazaRequest.approver.names.length">
                  <dt>{{ t('bankShare.request.approverLabel') }}</dt>
                  <dd>{{ plazaRequest.approver.names.join('、') }}<span class="muted">{{ t(`bankSpace.approver.${plazaRequest.approver.kind}`) }}</span></dd>
                </div>
                <div><dt>{{ t('bankShare.request.submittedLabel') }}</dt><dd>{{ shortTime(plazaRequest.created_at) || '—' }}</dd></div>
                <div v-if="plazaRequest.note" class="request-facts__wide"><dt>{{ t('bankShare.request.noteLabel') }}</dt><dd>{{ plazaRequest.note }}</dd></div>
                <div v-if="plazaRequest.comment" class="request-facts__wide"><dt>{{ t('bankShare.request.commentLabel') }}</dt><dd>{{ plazaRequest.comment }}</dd></div>
              </dl>
              <ol v-if="plazaRequest.timeline?.length" class="timeline" :aria-label="t('bankShare.request.timeline')">
                <li v-for="(step, i) in plazaRequest.timeline" :key="i" class="timeline__step" :class="`is-${step.state}`">
                  <i class="timeline__dot" aria-hidden="true" />
                  <strong>{{ step.label }}</strong>
                  <small v-if="timelineMeta(step, plazaRequest)">{{ timelineMeta(step, plazaRequest) }}</small>
                </li>
              </ol>
              <div v-if="canManage" class="request-block__actions">
                <t-button v-if="plazaPending" variant="outline" :loading="busy[`req:${plazaRequest.id}`]" @click="withdraw(plazaRequest)">{{ t('bankShare.plaza.withdraw') }}</t-button>
                <t-button v-else-if="!plazaGrant" theme="primary" @click="openDialog('plaza')">{{ t('bankShare.plaza.reapply') }}</t-button>
              </div>
            </div>
            <div v-if="!plazaGrant && !showPlazaRequest" class="state-block">
              <span class="state-icon"><KxzIcon name="internet" size="18px" /></span>
              <span class="state-block__text">
                <strong>{{ t('bankShare.plaza.emptyTitle') }}</strong>
                <small v-if="policy && canManage">{{ t('bankShare.plaza.maxLevel', { level: t(`bankSpace.level.${policy.plaza_max_level}`) }) }}<template v-if="policy.plaza_watermark"> · {{ t('bankShare.plaza.forcedWatermark') }}</template></small>
              </span>
              <t-button v-if="canManage" variant="outline" @click="openDialog('plaza')">{{ t('bankShare.plaza.apply') }}</t-button>
            </div>
          </section>
        </template>
      </div>

      <aside v-if="!readonlyLevel" class="kb-access__aside" :aria-label="t('bankShare.ladder.title')">
        <section class="access-panel access-panel--aside">
          <header class="ladder-head">
            <h2>{{ t('bankShare.ladder.title') }}</h2>
            <span v-if="myLevel" class="ladder-head__mine">{{ t('bankShare.ladder.mine') }}<AccessLevelTag :level="myLevel" /></span>
          </header>
          <ol class="ladder">
            <li v-for="level in ladder" :key="level" class="ladder__step" :class="{ 'is-included': atLeast(myLevel, level), 'is-current': myLevel === level }">
              <i class="ladder__dot" aria-hidden="true" />
              <span class="ladder__body">
                <span class="ladder__title"><AccessLevelTag :level="level" exact /><em v-if="myLevel === level">{{ t('bankShare.ladder.current') }}</em></span>
                <small>{{ t(`bankSpace.levelHint.${level}`) }}</small>
              </span>
            </li>
          </ol>
          <div class="ladder-foot">
            <p class="ladder-foot__note">{{ t('bankShare.ladder.footnote') }}</p>
          </div>
        </section>
      </aside>
    </div>

    <ShareDialog v-if="access && canGrant" v-model:visible="dialogVisible" :kb-id="props.kbId" :kb-name="props.kbName || access.name"
      :access="access" :initial-mode="dialogMode" @done="onDialogDone" />
  </div>
</template>

<style scoped>
.kb-access{flex:1;min-height:0;overflow-y:auto;padding:var(--app-space-1) 0 var(--app-space-10);box-sizing:border-box}
.kb-access__back{display:inline-flex;align-items:center;gap:2px;min-height:40px;margin:0 0 var(--app-space-2);padding:0;border:0;background:none;color:var(--app-ink-2);font:inherit;font-size:var(--app-text-sm);cursor:pointer}
.kb-access__state{display:flex;flex-direction:column;align-items:center;gap:var(--app-space-3);padding:var(--app-space-10) 0;color:var(--app-ink-2)}
.kb-access__state p{margin:0}
.kb-access__grid{display:grid;grid-template-columns:minmax(0,1fr) 296px;gap:var(--app-space-5);align-items:start;max-width:1200px}
.kb-access__main{display:flex;flex-direction:column;gap:var(--app-space-4);min-width:0}
.kb-access__aside{position:sticky;top:0;min-width:0}
.muted{color:var(--app-ink-3);font-size:var(--app-text-sm);margin:0}

/* summary strip: three segments that read like a sentence */
.access-summary{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));border:1px solid var(--app-line);border-radius:var(--app-radius-xl);background:var(--app-surface);box-shadow:var(--app-elev-1);overflow:hidden}
.summary-seg{display:flex;flex-direction:column;align-items:flex-start;gap:var(--app-space-1);min-width:0;padding:var(--app-space-4) var(--app-space-5);border:0;background:none;color:inherit;font:inherit;text-align:left;cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.summary-seg + .summary-seg{border-left:1px solid var(--app-line)}
.summary-seg:hover{background:var(--app-hover)}
.summary-seg:focus-visible{outline:2px solid var(--app-ink);outline-offset:-2px}
.summary-seg__label{font-size:var(--app-text-sm);color:var(--app-ink-3)}
.summary-seg__value{display:inline-flex;align-items:center;gap:var(--app-space-2);font-size:var(--app-text-lg);font-weight:600;color:var(--app-ink);font-variant-numeric:tabular-nums;line-height:1.4}
.summary-seg__num{display:inline-block;font-size:var(--app-text-3xl);font-weight:600;line-height:1.1;letter-spacing:-.01em;font-variant-numeric:tabular-nums}
.summary-seg__unit{margin-left:2px;font-size:var(--app-text-sm);font-weight:500;color:var(--app-ink-2)}
.summary-seg__value{min-height:28px}
.summary-seg__sub{font-variant-numeric:tabular-nums;max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--app-text-sm);color:var(--app-ink-3)}
.state-dot{flex:none;width:7px;height:7px;border-radius:50%;box-sizing:border-box;border:1px solid var(--app-line-strong);background:transparent}
.state-dot.is-ok{border-color:var(--app-ink);background:var(--app-ink)}
.state-dot.is-pending{border-color:var(--app-status-pending);background:var(--app-status-pending)}
.state-dot.is-danger{border-color:var(--app-status-danger);background:var(--app-status-danger)}

/* panels */
.access-note{display:flex;align-items:center;gap:var(--app-space-2);margin:0;padding:var(--app-space-2) var(--app-space-3);border-radius:var(--app-radius-md);background:var(--app-sidebar);color:var(--app-ink-2);font-size:var(--app-text-sm)}
.access-panel{display:flex;flex-direction:column;gap:var(--app-space-4);padding:var(--app-space-5);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);background:var(--app-surface);box-shadow:var(--app-elev-1);scroll-margin-top:var(--app-space-4)}
.access-panel__head{display:flex;align-items:flex-start;justify-content:space-between;gap:var(--app-space-4)}
.access-panel__head h2{margin:0;font-size:var(--app-text-md);font-weight:600;color:var(--app-ink)}
.access-panel__title{display:flex;align-items:center;flex-wrap:wrap;gap:var(--app-space-1) var(--app-space-2);min-width:0;min-height:32px}
.title-note{color:var(--app-ink-3);font-size:var(--app-text-sm)}
.title-info{display:inline-flex;color:var(--app-ink-3);cursor:help;border-radius:var(--app-radius-pill)}
.title-info:hover,.title-info:focus-visible{color:var(--app-ink)}
.title-info:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.kb-access__grid.is-readonly{grid-template-columns:minmax(0,1fr)}
.readonly{gap:var(--app-space-5)}
.readonly-hero{display:flex;align-items:center;gap:var(--app-space-3);flex-wrap:wrap}
.readonly-hero__text{color:var(--app-ink-2);font-size:var(--app-text-base)}
.readonly-caps{list-style:none;display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:var(--app-space-2) var(--app-space-5);margin:0;padding:var(--app-space-4);border-radius:var(--app-radius-lg);background:var(--app-bg)}
.readonly-caps li{display:flex;align-items:center;gap:var(--app-space-2);min-width:0;font-size:var(--app-text-sm);color:var(--app-ink-3)}
.readonly-caps li :deep(.t-icon){flex:none;color:var(--app-ink-3)}
.readonly-caps li.is-on{color:var(--app-ink)}
.readonly-caps li.is-on :deep(.t-icon){color:var(--app-ink)}
.readonly-scale{display:flex;flex-direction:column;gap:var(--app-space-3);padding-top:var(--app-space-4);border-top:1px solid var(--app-line)}
.readonly-scale__title{margin:0;font-size:var(--app-text-sm);font-weight:500;color:var(--app-ink-2)}
.ladder--row{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:var(--app-space-3)}
.ladder--row .ladder__step{grid-template-columns:minmax(0,1fr);gap:var(--app-space-2);padding:0}
.ladder--row .ladder__dot{margin:0}
.ladder--row .ladder__step:not(:last-child)::after{left:19px;right:calc(-1 * var(--app-space-3));top:5px;bottom:auto;width:auto;height:1px}
.ladder--row .ladder__step.is-current::after{background:var(--app-line)}
.sr-only{position:absolute;width:1px;height:1px;margin:-1px;padding:0;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap;border:0}
.readonly-flag{display:inline-flex;align-items:center;gap:var(--app-space-2);margin:0;color:var(--app-ink-2);font-size:var(--app-text-sm)}
.state-icon{display:inline-flex;align-items:center;justify-content:center;flex:none;width:36px;height:36px;border-radius:50%;background:var(--app-sidebar);color:var(--app-ink-2)}
.access-empty{display:flex;flex-direction:column;align-items:center;gap:var(--app-space-2);padding:var(--app-space-6) 0 var(--app-space-4);border-top:1px solid var(--app-line);text-align:center}
.access-empty strong{font-weight:500;color:var(--app-ink)}

/* who has access */
.grant-list{list-style:none;margin:0;padding:0;border-top:1px solid var(--app-line)}
.grant-row{display:grid;grid-template-columns:32px minmax(0,1fr) 56px minmax(0,11rem) 120px 32px;align-items:center;gap:var(--app-space-3);min-height:var(--app-row-h);padding:6px var(--app-space-2);margin:0 calc(-1 * var(--app-space-2));border-bottom:1px solid var(--app-line);border-radius:var(--app-radius-md);transition:background-color var(--app-motion-fast) var(--app-ease-out),opacity var(--app-motion-fast) var(--app-ease-out)}
.grant-row:last-child{border-bottom:0}
.grant-row:hover{background:var(--app-hover)}
.grant-row--plain{grid-template-columns:32px minmax(0,1fr) auto auto}
.grant-row--single{border-top:1px solid var(--app-line);border-bottom:0}
.grant-row.is-busy{opacity:.65}
.grant-row__name{display:flex;flex-direction:column;gap:2px;min-width:0}
.grant-row__name strong{font-weight:500;color:var(--app-ink);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.grant-row__name small{font-size:var(--app-text-sm);color:var(--app-ink-3);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.grant-row__meta-narrow{display:none}
.grant-row__flags{display:flex;align-items:center;justify-content:flex-end;gap:2px}
.flag-icon{display:inline-flex;align-items:center;justify-content:center;width:26px;height:26px;border-radius:var(--app-radius-sm);color:var(--app-ink-3);cursor:help;transition:color var(--app-motion-fast) var(--app-ease-out),background-color var(--app-motion-fast) var(--app-ease-out)}
.flag-icon:hover{color:var(--app-ink);background:var(--app-surface)}
.flag-icon:focus-visible{outline:2px solid var(--app-ink);outline-offset:1px}
.grant-row__by{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--app-text-xs);color:var(--app-ink-3);text-align:right}
.grant-row__level{display:flex;justify-content:flex-end}
.grant-row__more,.grant-row__remove{display:flex;justify-content:flex-end}
.grant-row.is-open .grant-row__more{opacity:1}
.grant-row.is-open{background:var(--app-hover)}
.level-trigger{display:inline-flex;align-items:center;gap:var(--app-space-1);min-height:32px;padding:0 var(--app-space-1) 0 var(--app-space-1);border:1px solid transparent;border-radius:var(--app-radius-md);background:none;font:inherit;cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out),border-color var(--app-motion-fast) var(--app-ease-out)}
.level-trigger:hover:not(:disabled),.level-trigger[aria-expanded='true']{background:var(--app-surface);border-color:var(--app-line)}
.grant-row:hover .level-trigger:not(:disabled){border-color:var(--app-line);background:var(--app-surface)}
.level-trigger:focus-visible{outline:2px solid var(--app-ink);outline-offset:1px}
.level-trigger:disabled{cursor:progress}
.level-trigger__chevron{color:var(--app-ink-3)}
.remove-button{color:var(--app-ink-3)}
.remove-button:hover{color:var(--app-status-danger)}
.subject-avatar{display:inline-flex;align-items:center;justify-content:center;flex:none;width:32px;height:32px;border-radius:50%;font-size:var(--app-text-xs);font-weight:600;letter-spacing:.02em;color:var(--app-ink);background:var(--app-sidebar)}
.subject-avatar.tone-0{background:rgba(var(--app-ink-rgb), .06)}
.subject-avatar.tone-1{background:rgba(var(--app-ink-rgb), .09)}
.subject-avatar.tone-2{background:rgba(var(--app-ink-rgb), .12)}
.subject-avatar.tone-3{background:rgba(var(--app-ink-rgb), .16);color:var(--app-ink)}
.subject-avatar.is-group{border-radius:var(--app-radius-md);background:var(--app-surface);border:1px solid var(--app-line);box-sizing:border-box}
.grant-enter-active{transition:opacity var(--app-motion-base) var(--app-ease-out),transform var(--app-motion-base) var(--app-ease-out)}
.grant-enter-from{opacity:0;transform:translateY(var(--app-space-1))}
.grant-leave-active{transition:opacity var(--app-motion-base) var(--app-ease-out),transform var(--app-motion-base) var(--app-ease-out)}
.grant-leave-to{opacity:0;transform:translateX(var(--app-space-2))}
.grant-move{transition:transform var(--app-motion-base) var(--app-ease-out)}

/* department / plaza state */
.request-block{display:flex;flex-direction:column;gap:var(--app-space-5);padding-top:var(--app-space-4);border-top:1px solid var(--app-line)}
.request-facts{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.5fr) minmax(0,1fr) minmax(0,.9fr);gap:var(--app-space-4) var(--app-space-5);margin:0}
.request-facts > div{min-width:0}
.request-facts__wide{grid-column:1 / -1}
.request-facts dt{margin:0 0 var(--app-space-1);font-size:var(--app-text-xs);color:var(--app-ink-3)}
.request-facts dd{display:flex;align-items:center;flex-wrap:wrap;gap:var(--app-space-1) var(--app-space-2);margin:0;color:var(--app-ink);font-size:var(--app-text-sm);line-height:1.6}
.timeline{list-style:none;display:grid;grid-auto-flow:column;grid-auto-columns:minmax(0,1fr);margin:0;padding:var(--app-space-4);border-radius:var(--app-radius-lg);background:var(--app-bg)}
.timeline__step{position:relative;display:flex;flex-direction:column;gap:2px;min-width:0;padding:var(--app-space-5) var(--app-space-3) 0 0}
.timeline__step::before{content:'';position:absolute;top:5px;left:16px;right:4px;height:1px;background:var(--app-line-strong)}
.timeline__step:last-child::before{display:none}
.timeline__dot{position:absolute;top:0;left:0;width:11px;height:11px;border-radius:50%;box-sizing:border-box;border:1.5px solid var(--app-line-strong);background:var(--app-surface)}
.timeline__step strong{font-size:var(--app-text-sm);font-weight:500;color:var(--app-ink-2)}
.timeline__step small{font-size:var(--app-text-xs);color:var(--app-ink-3);font-variant-numeric:tabular-nums;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.timeline__step.is-done .timeline__dot{border-color:var(--app-ink);background:var(--app-ink)}
.timeline__step.is-done::before{background:var(--app-ink)}
.timeline__step.is-done strong,.timeline__step.is-current strong,.timeline__step.is-rejected strong{color:var(--app-ink)}
.timeline__step.is-current .timeline__dot{border-color:var(--app-status-pending);background:var(--app-status-pending);box-shadow:0 0 0 3px #B4530938}
.timeline__step.is-rejected .timeline__dot{border-color:var(--app-status-danger);background:var(--app-status-danger)}
.request-block__actions{display:flex;justify-content:flex-end;gap:var(--app-space-2)}
.state-block{display:flex;align-items:center;gap:var(--app-space-3);padding-top:var(--app-space-4);border-top:1px solid var(--app-line)}
.state-block__text{display:flex;flex-direction:column;gap:2px;flex:1;min-width:0}
.state-block__text strong{font-weight:500;color:var(--app-ink)}
.state-block__text small{font-size:var(--app-text-sm);color:var(--app-ink-3)}

/* permission scale */
.access-panel--aside{gap:var(--app-space-4)}
.ladder-head{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-2);flex-wrap:wrap}
.ladder-head h2{margin:0;font-size:var(--app-text-md);font-weight:600;color:var(--app-ink)}
.ladder-head__mine{display:inline-flex;align-items:center;gap:var(--app-space-2);font-size:var(--app-text-xs);color:var(--app-ink-3)}
.ladder{list-style:none;margin:0;padding:0}
.ladder__step{position:relative;display:grid;grid-template-columns:16px minmax(0,1fr);gap:var(--app-space-3);padding:var(--app-space-2) var(--app-space-2) var(--app-space-3) 0;border-radius:var(--app-radius-md)}
.ladder__step:not(:last-child)::after{content:'';position:absolute;left:7px;top:26px;bottom:-12px;width:1px;background:var(--app-line)}
.ladder__dot{position:relative;z-index:1;display:block;width:11px;height:11px;margin:7px auto 0;border-radius:50%;box-sizing:border-box;border:1.5px solid var(--app-line-strong);background:var(--app-surface)}
.ladder__step.is-included .ladder__dot{border-color:var(--app-ink);background:var(--app-ink)}
.ladder__step.is-included::after{background:var(--app-ink)}
.ladder__step.is-current .ladder__dot{box-shadow:0 0 0 4px var(--app-selected)}
.ladder__body{display:flex;flex-direction:column;gap:var(--app-space-1);min-width:0}
.ladder__title{display:flex;align-items:center;gap:var(--app-space-2)}
.ladder__title em{font-style:normal;font-size:var(--app-text-xs);color:var(--app-ink-2);padding:0 6px;border:1px solid var(--app-line);border-radius:var(--app-radius-pill)}
.ladder__body small{font-size:var(--app-text-sm);line-height:1.55;color:var(--app-ink-3)}
.ladder__step:not(.is-included) .ladder__body small{color:var(--app-ink-3)}
.ladder-foot{display:flex;flex-direction:column;gap:var(--app-space-3);padding-top:var(--app-space-4);border-top:1px solid var(--app-line)}
.ladder-foot__note{margin:0;font-size:var(--app-text-sm);line-height:1.6;color:var(--app-ink-2)}

/* skeleton (same shapes as the content) */
.access-summary--skeleton .summary-seg{cursor:default;gap:var(--app-space-2)}
.sk-line{display:block;height:12px}
.sk-line--sm{width:40%}.sk-line--md{width:70%;height:14px}.sk-line--title{width:30%;height:16px}.sk-line--tag{width:64px;height:22px;margin-left:auto}
.sk-row{display:flex;align-items:center;gap:var(--app-space-3);min-height:var(--app-row-h);border-top:1px solid var(--app-line)}
.sk-avatar{width:32px;height:32px;border-radius:50%;flex:none}
.access-panel > .sk-line + .sk-line{margin-top:var(--app-space-1)}

@media (prefers-reduced-motion:reduce){
  .grant-enter-active,.grant-leave-active,.grant-move,.summary-seg,.level-trigger,.grant-row,.flag-icon{transition:none}
}
@media (max-width:1180px){
  .kb-access__grid{grid-template-columns:minmax(0,1fr)}
  .kb-access__aside{position:static}
  .access-panel--aside{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);column-gap:var(--app-space-8)}
  .ladder-head{grid-column:1 / -1}
  .ladder-foot{padding-top:0;border-top:0}
}
@media (max-width:1000px){
  .grant-row{grid-template-columns:32px minmax(0,1fr) auto 32px}
  .grant-row__flags,.grant-row__by{display:none}
  .grant-row__meta-narrow{display:block}
  .grant-row--plain{grid-template-columns:32px minmax(0,1fr) auto auto}
  .request-facts{grid-template-columns:repeat(2,minmax(0,1fr))}
  .readonly-caps{grid-template-columns:repeat(2,minmax(0,1fr))}
}
@media (max-width:600px){
  .kb-access__grid{gap:var(--app-space-4)}
  .access-summary{grid-template-columns:1fr}
  .summary-seg{display:grid;grid-template-columns:auto 1fr;grid-template-areas:'label value' 'sub sub';align-items:center;column-gap:var(--app-space-3);padding:var(--app-space-3) var(--app-space-4);min-height:44px}
  .summary-seg__label{grid-area:label}
  .summary-seg__value{grid-area:value;justify-self:end;font-size:var(--app-text-base)}
  .summary-seg__sub{grid-area:sub}
  .summary-seg + .summary-seg{border-left:0;border-top:1px solid var(--app-line)}
  .access-panel{padding:var(--app-space-4)}
  .access-panel__head{flex-wrap:wrap}
  .access-panel__head > .t-button,.access-empty > .t-button{width:100%;min-height:44px}
  .grant-row{grid-template-columns:32px minmax(0,1fr) auto 40px;margin:0;padding:var(--app-space-2) 0;border-radius:0}
  .grant-row:hover{background:none}
  .grant-row__remove{display:none}
  .grant-row--plain{grid-template-columns:32px minmax(0,1fr) auto}
  .grant-row--plain .grant-row__remove{display:flex;grid-column:2 / -1;justify-content:flex-start}
  .grant-row__more{opacity:1}
  .grant-row__more :deep(.t-button){width:40px;height:40px}
  .level-trigger{min-height:40px}
  .request-facts{grid-template-columns:1fr}
  .timeline{grid-auto-flow:row;gap:0;padding:var(--app-space-3) var(--app-space-4)}
  .timeline__step{padding:0 0 var(--app-space-3) var(--app-space-6)}
  .timeline__step:last-child{padding-bottom:0}
  .timeline__step::before{top:15px;left:5px;right:auto;bottom:-2px;width:1px;height:auto}
  .timeline__dot{top:4px}
  .request-block__actions > .t-button{flex:1;min-height:44px}
  .state-block{flex-wrap:wrap}
  .state-block > .t-button{width:100%;min-height:44px}
  .access-panel--aside{display:flex}
  .readonly-caps{grid-template-columns:1fr;padding:var(--app-space-3) var(--app-space-4)}
  .ladder--row{grid-template-columns:1fr;gap:0}
  .ladder--row .ladder__step{grid-template-columns:16px minmax(0,1fr);gap:var(--app-space-3);padding:var(--app-space-2) 0 var(--app-space-3)}
  .ladder--row .ladder__dot{margin:7px auto 0}
  .ladder--row .ladder__step:not(:last-child)::after{left:7px;right:auto;top:26px;bottom:-12px;width:1px;height:auto}
  .flag-icon{width:32px;height:32px}
}
</style>

<style>
/* Level menu and row options live in a teleported popup (wk-popover skin). */
.kb-access-menu{display:flex;flex-direction:column;gap:1px;min-width:248px;max-width:min(300px,calc(100vw - 24px));padding:var(--app-space-1)}
.kb-access-menu__item{display:flex;align-items:center;gap:var(--app-space-3);width:100%;min-height:44px;padding:var(--app-space-2) var(--app-space-3);border:0;border-radius:var(--app-radius-md);background:none;color:var(--app-ink);font:inherit;text-align:left;cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.kb-access-menu__item:hover:not(:disabled),.kb-access-menu__item:focus-visible{background:var(--app-hover);outline:0}
.kb-access-menu__item.is-active{background:var(--app-selected)}
.kb-access-menu__item.is-danger{color:var(--app-status-danger);gap:var(--app-space-2);font-size:var(--app-text-sm)}
.kb-access-menu__text{display:flex;flex-direction:column;gap:2px;flex:1;min-width:0}
.kb-access-menu__text strong{font-size:var(--app-text-sm);font-weight:500;color:var(--app-ink)}
.kb-access-menu__text small{font-size:var(--app-text-xs);line-height:1.5;color:var(--app-ink-3)}
.kb-access-menu__check{flex:none;color:var(--app-ink)}
.kb-access-menu__title{margin:0;padding:var(--app-space-2) var(--app-space-3) var(--app-space-1);font-size:var(--app-text-xs);font-weight:500;color:var(--app-ink-3)}
.kb-access-menu__setting{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-4);min-height:52px;padding:var(--app-space-2) var(--app-space-3);border-radius:var(--app-radius-md);cursor:pointer}
.kb-access-menu__setting:hover{background:var(--app-hover)}
.kb-access-menu--options{min-width:280px}
.kb-access-menu__sep{display:block;height:1px;margin:var(--app-space-1) var(--app-space-2);background:var(--app-line)}
@media (prefers-reduced-motion:reduce){.kb-access-menu__item{transition:none}}
</style>
