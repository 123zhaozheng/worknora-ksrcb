<script setup lang="ts">
// 用户组 (mockup 06_groups): personal groups the user creates and maintains,
// used to grant a library to several people at once (contract §3.6).
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { bankSpace, useBankMe, type GroupDetail, type GroupSummary } from '@/api/bankSpace'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import AppIconButton from '@/components/AppIconButton.vue'
import MemberPicker from '@/components/bank/MemberPicker.vue'
import { errorText, httpStatus, initials, type PickedSubject } from '@/components/bank/shareModel'

type Member = GroupDetail['members'][number]

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const { me, ensure } = useBankMe()
void ensure()

const groups = ref<GroupSummary[]>([])
const listLoading = ref(true)
const listError = ref('')
const detail = ref<GroupDetail | null>(null)
const detailLoading = ref(false)
const detailError = ref('')
const busy = ref<Record<string, boolean>>({})
const picked = ref<PickedSubject[]>([])
const renaming = ref(false)
const renameValue = ref('')
const createVisible = ref(false)
const createName = ref('')
const createField = ref<{ focus: () => void }>()
const groupTitle = ref<HTMLElement>()
const creating = ref(false)
const createError = ref('')
let detailController: AbortController | null = null

const selectedId = computed(() => String((route.params as Record<string, unknown>).groupId || ''))
const canMaintain = computed(() => detail.value?.my_role === 'owner' || detail.value?.my_role === 'maintainer')
const isOwner = computed(() => detail.value?.my_role === 'owner')
const memberRows = computed<Array<Member & { isOwner?: boolean }>>(() => {
  const d = detail.value
  if (!d) return []
  const rows: Array<Member & { isOwner?: boolean }> = d.members.filter(m => m.user_id !== d.owner.user_id)
  // The owner is not always listed among members; when it is me, my own department fills the gap.
  const ownerDept = d.members.find(m => m.user_id === d.owner.user_id)?.department_name
    || (me.value?.user_id === d.owner.user_id ? me.value?.department?.name : undefined)
  return [{ user_id: d.owner.user_id, name: d.owner.name, department_name: ownerDept, role: 'maintainer', isOwner: true }, ...rows]
})
const excludeKeys = computed(() => memberRows.value.map(m => `user:${m.user_id}`))
const roleOptions = computed(() => (['maintainer', 'member'] as const).map(r => ({ value: r, label: t(`bankShare.groups.role.${r}`) })))

async function loadGroups() {
  listLoading.value = true; listError.value = ''
  try {
    groups.value = await bankSpace.groups()
    if (!selectedId.value && groups.value.length && window.matchMedia?.('(min-width: 961px)').matches) select(groups.value[0].id, true)
  } catch (e) {
    listError.value = errorText(e) || t('bankShare.common.loadFailed')
  } finally {
    listLoading.value = false
  }
}
async function loadDetail(id: string) {
  detailController?.abort()
  detailController = null
  if (detail.value?.id !== id) detail.value = null
  renaming.value = false; picked.value = []
  if (!id) { detailLoading.value = false; detailError.value = ''; return }
  const call = new AbortController(); detailController = call
  detailLoading.value = true; detailError.value = ''
  try {
    const d = await bankSpace.group(id, call.signal)
    if (detailController === call) detail.value = d
  } catch (e) {
    if (detailController !== call) return
    detail.value = null
    detailError.value = httpStatus(e) === 404 || httpStatus(e) === 403 ? t('bankShare.groups.notFound') : (errorText(e) || t('bankShare.common.loadFailed'))
  } finally {
    if (detailController === call) detailLoading.value = false
  }
}
void loadGroups()
watch(selectedId, id => void loadDetail(id), { immediate: true })
onBeforeUnmount(() => { detailController?.abort(); flashTimers.forEach(clearTimeout) })

function select(id: string, replace = false) {
  const target = { name: 'userGroups', params: id ? { groupId: id } : {} }
  void (replace ? router.replace(target) : router.push(target))
}
function patchSummary(id: string, patch: Partial<GroupSummary>) {
  groups.value = groups.value.map(g => (g.id === id ? { ...g, ...patch } : g))
}
const setBusy = (key: string, on: boolean) => {
  if (on) busy.value = { ...busy.value, [key]: true }
  else { const { [key]: _drop, ...rest } = busy.value; busy.value = rest }
}

// ---- create / rename / dissolve ----
function openCreate() { createName.value = ''; createError.value = ''; createVisible.value = true }
async function create() {
  const name = createName.value.trim()
  if (!name) { createError.value = t('bankShare.groups.nameRequired'); createField.value?.focus(); return }
  if (creating.value) return
  creating.value = true; createError.value = ''
  try {
    const g = await bankSpace.createGroup(name)
    groups.value = [g, ...groups.value.filter(x => x.id !== g.id)]
    createVisible.value = false
    MessagePlugin.success(t('bankShare.groups.created'))
    select(g.id)
  } catch (e) {
    createError.value = errorText(e) || t('bankShare.common.loadFailed')
  } finally {
    creating.value = false
  }
}
function startRename() { if (!detail.value) return; renameValue.value = detail.value.name; renaming.value = true }
function cancelRename() {
  renaming.value = false
  void nextTick(() => groupTitle.value?.querySelector<HTMLButtonElement>('.group-title__edit')?.focus())
}
async function saveRename() {
  const d = detail.value, name = renameValue.value.trim()
  if (!d || d.id !== selectedId.value || !renaming.value || !name || busy.value[`rename:${d.id}`]) return
  if (name === d.name) { cancelRename(); return }
  const before = d.name
  setBusy(`rename:${d.id}`, true)
  detail.value = { ...d, name }; patchSummary(d.id, { name }); cancelRename()
  try {
    await bankSpace.renameGroup(d.id, name)
    MessagePlugin.success(t('bankShare.groups.renamed'))
  } catch (e) {
    if (detail.value?.id === d.id) detail.value = { ...detail.value, name: before }
    patchSummary(d.id, { name: before })
    MessagePlugin.error(`${t('bankShare.common.saveFailed')}${errorText(e) ? `：${errorText(e)}` : ''}`)
  } finally { setBusy(`rename:${d.id}`, false) }
}
function confirm(body: string, run: () => Promise<void>) {
  const dlg = DialogPlugin.confirm({
    header: t('bankShare.common.confirm'), body, theme: 'warning', placement: 'center',
    confirmBtn: { content: t('bankShare.common.confirm'), theme: 'danger' }, cancelBtn: t('bankShare.common.cancel'),
    onConfirm: async () => { dlg.destroy(); await run() }, onClose: () => dlg.destroy(),
  })
}
function dissolve() {
  const d = detail.value
  if (!d) return
  confirm(t('bankShare.groups.dissolveConfirm', { name: d.name }), async () => {
    setBusy('dissolve', true)
    try {
      await bankSpace.deleteGroup(d.id)
      groups.value = groups.value.filter(g => g.id !== d.id)
      detail.value = null
      MessagePlugin.success(t('bankShare.groups.dissolved'))
      select(groups.value[0]?.id || '', true)
    } catch (e) {
      MessagePlugin.error(t('bankShare.common.actionFailed', { message: errorText(e) || '' }))
    } finally {
      setBusy('dissolve', false)
    }
  })
}

// ---- members ----
watch(picked, async list => {
  const d = detail.value, person = list[0]
  if (!d || !person) return
  picked.value = []
  if (memberRows.value.some(m => m.user_id === person.id)) { MessagePlugin.info(t('bankShare.groups.alreadyMember', { name: person.name })); return }
  const row: Member = { user_id: person.id, name: person.name, department_name: person.detail, role: 'member' }
  detail.value = { ...d, members: [...d.members, row] }
  patchSummary(d.id, { member_count: (groups.value.find(g => g.id === d.id)?.member_count ?? 0) + 1 })
  setBusy(person.id, true)
  try {
    await bankSpace.addGroupMember(d.id, person.id, 'member')
    MessagePlugin.success(t('bankShare.groups.added', { name: person.name }))
  } catch (e) {
    if (detail.value?.id === d.id) detail.value = { ...detail.value, members: detail.value.members.filter(m => m.user_id !== person.id) }
    patchSummary(d.id, { member_count: Math.max(0, (groups.value.find(g => g.id === d.id)?.member_count ?? 1) - 1) })
    MessagePlugin.error(t('bankShare.common.actionFailed', { message: errorText(e) || '' }))
  } finally {
    setBusy(person.id, false)
  }
})
async function changeRole(m: Member, role: 'maintainer' | 'member') {
  const d = detail.value
  if (!d || role === m.role) return
  const swap = (r: 'maintainer' | 'member') => {
    if (detail.value?.id === d.id) detail.value = { ...detail.value, members: detail.value.members.map(x => (x.user_id === m.user_id ? { ...x, role: r } : x)) }
  }
  swap(role); setBusy(m.user_id, true)
  try {
    await bankSpace.setGroupMemberRole(d.id, m.user_id, role)
    flash(m.user_id)
    MessagePlugin.success(t('bankShare.groups.roleChanged'))
  } catch (e) {
    swap(m.role)
    MessagePlugin.error(`${t('bankShare.common.saveFailed')}${errorText(e) ? `：${errorText(e)}` : ''}`)
  } finally {
    setBusy(m.user_id, false)
  }
}
function removeMember(m: Member) {
  const d = detail.value
  if (!d) return
  confirm(t('bankShare.groups.removeMemberConfirm', { name: m.name }), async () => {
    const before = d.members
    detail.value = { ...d, members: d.members.filter(x => x.user_id !== m.user_id) }
    setBusy(m.user_id, true)
    try {
      await bankSpace.removeGroupMember(d.id, m.user_id)
      patchSummary(d.id, { member_count: Math.max(0, (groups.value.find(g => g.id === d.id)?.member_count ?? 1) - 1) })
      MessagePlugin.success(t('bankShare.groups.memberRemoved', { name: m.name }))
    } catch (e) {
      if (detail.value?.id === d.id) detail.value = { ...detail.value, members: before }
      MessagePlugin.error(`${t('bankShare.common.removeFailed')}${errorText(e) ? `：${errorText(e)}` : ''}`)
    } finally {
      setBusy(m.user_id, false)
    }
  })
}
const memberCount = computed(() => {
  const d = detail.value
  if (!d) return 0
  return groups.value.find(g => g.id === d.id)?.member_count ?? memberRows.value.length
})
const avatarTone = (name: string) => {
  let h = 0
  for (const ch of name || '') h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return `tone-${h % 4}`
}
// app-flash on a member row after its role was saved.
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
const kbLink = (kbId: string) => ({ name: 'knowledgeBaseDetail', params: { kbId }, query: { tab: 'access' } })
</script>

<template>
  <div class="user-groups" :class="{ 'has-selection': !!selectedId }">
    <header class="user-groups__head">
      <h1 class="user-groups__title">{{ t('bankShare.groups.title') }}<span v-if="!listLoading && groups.length" class="user-groups__count">{{ groups.length }}</span></h1>
      <t-button v-if="groups.length" theme="primary" @click="openCreate"><template #icon><t-icon name="add" /></template>{{ t('bankShare.groups.create') }}</t-button>
    </header>

    <div class="user-groups__body app-enter" :class="{ 'is-empty': !groups.length && !selectedId }">
      <nav class="group-list" :aria-label="t('bankShare.groups.title')">
        <div v-if="listLoading" class="group-list__items" role="status" :aria-label="t('bankShare.common.loading')">
          <div v-for="i in 3" :key="i" class="group-item group-item--skeleton"><i class="app-skeleton sk-box" /><span class="sk-lines"><i class="app-skeleton sk-line" /><i class="app-skeleton sk-line sk-line--short" /></span></div>
        </div>
        <div v-else-if="listError" class="group-list__state" role="alert">
          <p class="muted">{{ listError }}</p>
          <t-button variant="outline" size="small" @click="loadGroups">{{ t('bankShare.common.retry') }}</t-button>
        </div>
        <div v-else-if="!groups.length" class="group-empty">
          <span class="state-icon"><t-icon name="usergroup" size="20px" /></span>
          <strong>{{ t('bankShare.groups.empty') }}</strong>
          <t-button theme="primary" @click="openCreate">{{ t('bankShare.groups.create') }}</t-button>
        </div>
        <ul v-else class="group-list__items app-stagger">
          <li v-for="(g, i) in groups" :key="g.id" :style="{ '--i': i }">
            <button type="button" class="group-item" :class="{ 'is-active': g.id === selectedId }" :aria-current="g.id === selectedId ? 'true' : undefined" @click="select(g.id)">
              <span class="group-badge" aria-hidden="true"><t-icon name="usergroup" size="16px" /></span>
              <span class="group-item__text">
                <span class="group-item__name">{{ g.name }}</span>
                <span class="group-item__meta">{{ t('bankShare.groups.memberCount', { count: g.member_count }) }}<template v-if="g.my_role === 'member' && g.owner_name"> · {{ t('bankShare.groups.createdBy', { name: g.owner_name }) }}</template></span>
              </span>
              <span v-if="g.my_role === 'maintainer'" class="role-pill">{{ t('bankShare.groups.role.maintainer') }}</span>
              <t-icon name="chevron-right" size="16px" class="group-item__chevron" />
            </button>
          </li>
        </ul>
      </nav>

      <main v-if="groups.length || selectedId" class="group-detail">
        <button v-if="selectedId" type="button" class="group-detail__back" @click="select('', true)"><t-icon name="chevron-left" size="15px" />{{ t('bankShare.groups.back') }}</button>
        <div v-if="!selectedId" class="group-detail__state">
          <span class="state-icon"><t-icon name="usergroup" size="20px" /></span>
          <p class="muted">{{ t('bankShare.groups.noneSelected') }}</p>
        </div>
        <div v-else-if="detailLoading && !detail" class="group-panel" role="status" :aria-label="t('bankShare.common.loading')">
          <div class="group-head"><i class="app-skeleton sk-badge" /><span class="sk-lines"><i class="app-skeleton sk-line sk-line--title" /><i class="app-skeleton sk-line sk-line--short" /></span></div>
          <div v-for="i in 3" :key="i" class="sk-row"><i class="app-skeleton sk-avatar" /><i class="app-skeleton sk-line" /></div>
        </div>
        <div v-else-if="detailError" class="group-detail__state" role="alert">
          <span class="state-icon"><t-icon name="error-circle" size="20px" /></span>
          <p class="muted">{{ detailError }}</p>
          <t-button variant="outline" size="small" @click="loadDetail(selectedId)">{{ t('bankShare.common.retry') }}</t-button>
        </div>
        <template v-else-if="detail">
          <section :key="detail.id" class="group-panel app-enter" aria-labelledby="group-detail-title">
            <header class="group-head">
              <span class="group-badge group-badge--lg" aria-hidden="true"><t-icon name="usergroup" size="20px" /></span>
              <div class="group-head__text">
                <div ref="groupTitle" class="group-title app-reveal-host" @keydown.esc="renaming && cancelRename()">
                  <template v-if="renaming">
                    <t-input v-model="renameValue" autofocus :maxlength="50" class="group-title__input" :aria-label="t('bankShare.groups.rename')" @enter="saveRename" />
                    <AppIconButton icon="check" :label="t('common.save')" :disabled="!renameValue.trim()" @click="saveRename" />
                    <AppIconButton icon="close" :label="t('common.cancel')" @click="cancelRename" />
                  </template>
                  <template v-else>
                    <h2 id="group-detail-title" :title="detail.name" @dblclick="canMaintain && !busy[`rename:${detail.id}`] && startRename()">{{ detail.name }}</h2>
                    <AppIconButton v-if="canMaintain" icon="edit-1" size="16px" class="app-reveal group-title__edit"
                      :label="t('bankShare.groups.rename')" :disabled="busy[`rename:${detail.id}`]" @click="startRename" />
                  </template>
                </div>
                <p class="group-head__meta">
                  <span class="tabular">{{ t('bankShare.groups.memberCount', { count: memberCount }) }}</span>
                  <template v-if="detail.my_role !== 'owner'"><span aria-hidden="true">·</span><span>{{ t('bankShare.groups.createdBy', { name: detail.owner.name }) }}</span></template>
                  <span class="role-pill">{{ t(`bankShare.groups.role.${detail.my_role}`) }}</span>
                </p>
              </div>
            </header>

            <div v-if="canMaintain" class="group-add">
              <label class="group-add__label">{{ t('bankShare.groups.addMember') }}</label>
              <MemberPicker v-model="picked" :with-groups="false" :multiple="false" :exclude="excludeKeys" :placeholder="t('bankShare.groups.addMemberPlaceholder')" />
            </div>
            <p v-else class="group-note"><t-icon name="info-circle" size="16px" />{{ t('bankShare.groups.readOnly') }}</p>

            <div class="member-table" role="table" :aria-label="t('bankShare.groups.colMember')">
              <div class="member-row member-row--head" role="row">
                <span role="columnheader">{{ t('bankShare.groups.colMember') }}</span>
                <span role="columnheader">{{ t('bankShare.groups.colDept') }}</span>
                <span role="columnheader">{{ t('bankShare.groups.colRole') }}</span>
                <span role="columnheader" class="sr-only">{{ t('bankShare.groups.colActions') }}</span>
              </div>
              <TransitionGroup name="member" tag="div" role="rowgroup">
                <div v-for="m in memberRows" :key="m.user_id" class="member-row app-reveal-host" role="row"
                  :class="{ 'is-busy': busy[m.user_id], 'app-flash': flashed[m.user_id] }">
                  <span class="member-row__who" role="cell">
                    <span class="subject-avatar" :class="avatarTone(m.name)" aria-hidden="true">{{ initials(m.name) }}</span>
                    <span class="member-row__name">
                      <strong><span :title="m.name">{{ m.name }}</span><em v-if="m.user_id === me?.user_id">{{ t('bankShare.common.me') }}</em></strong>
                      <small class="member-row__dept-narrow">{{ m.department_name || '—' }}</small>
                    </span>
                  </span>
                  <span class="member-row__dept" role="cell">{{ m.department_name || '—' }}</span>
                  <span class="member-row__role" role="cell">
                    <span v-if="m.isOwner" class="role-text">{{ t('bankShare.groups.role.owner') }}</span>
                    <t-select v-else-if="canMaintain" :value="m.role" :options="roleOptions" size="small" borderless class="member-row__select" :disabled="busy[m.user_id]"
                      :aria-label="`${m.name} ${t('bankShare.groups.colRole')}`" @change="(v: unknown) => changeRole(m, v as 'maintainer' | 'member')" />
                    <span v-else class="role-text">{{ t(`bankShare.groups.role.${m.role}`) }}</span>
                  </span>
                  <span class="member-row__actions" role="cell">
                    <t-button v-if="canMaintain && !m.isOwner" variant="text" size="small" class="app-reveal remove-button" :disabled="busy[m.user_id]" @click="removeMember(m)">{{ t('bankShare.groups.removeMember') }}</t-button>
                  </span>
                </div>
              </TransitionGroup>
              <div v-if="memberRows.length <= 1" class="member-table__empty">
                <t-icon name="user-add" size="16px" /><span>{{ t('bankShare.groups.membersEmpty') }}</span>
              </div>
            </div>
          </section>

          <section class="group-panel" aria-labelledby="group-libraries-title">
            <header class="group-panel__head">
              <h3 id="group-libraries-title">{{ t('bankShare.groups.libraries') }}</h3>
              <span v-if="detail.libraries.length" class="group-panel__count">{{ t('bankShare.groups.librariesCount', { count: detail.libraries.length }) }}</span>
            </header>
            <div v-if="!detail.libraries.length" class="library-empty">
              <span class="state-icon"><t-icon name="folder" size="18px" /></span>
              <span class="library-empty__text"><strong>{{ t('bankShare.groups.librariesEmpty') }}</strong></span>
              <RouterLink :to="{name:'spaceLibraries',params:{space:'personal'}}">前往个人知识库设置共享</RouterLink>
            </div>
            <ul v-else class="library-list app-stagger">
              <li v-for="(lib, i) in detail.libraries" :key="lib.kb_id" :style="{ '--i': i }">
                <router-link :to="kbLink(lib.kb_id)" class="library-link" :aria-label="t('bankShare.groups.openLibrary', { name: lib.name })">
                  <span class="library-link__icon" aria-hidden="true"><t-icon name="folder" size="16px" /></span>
                  <span class="library-link__name">{{ lib.name }}</span>
                  <AccessLevelTag :level="lib.level" />
                  <t-icon name="chevron-right" size="16px" class="library-link__chevron" />
                </router-link>
              </li>
            </ul>
          </section>

          <details v-if="isOwner" :key="detail.id" class="group-danger">
            <summary>危险操作</summary>
            <p>解散后，成员将失去通过此用户组获得的知识库权限。</p>
            <t-button variant="outline" theme="danger" :loading="busy.dissolve" @click="dissolve">{{ t('bankShare.groups.dissolve') }}</t-button>
          </details>
        </template>
      </main>
    </div>

    <t-dialog attach="body" placement="center" v-model:visible="createVisible" :header="t('bankShare.groups.createTitle')" width="min(420px, 94vw)"
      :close-on-overlay-click="!creating" :close-on-esc-keydown="!creating" destroy-on-close dialog-class-name="group-create-dialog"
      @opened="createField?.focus()">
      <form class="create-form" @submit.prevent="create">
        <label class="create-form__label" for="bank-group-name">{{ t('bankShare.groups.nameLabel') }}</label>
        <t-input id="bank-group-name" ref="createField" v-model="createName" :aria-label="t('bankShare.groups.nameLabel')"
          :maxlength="50" :placeholder="t('bankShare.groups.namePlaceholder')" :status="createError ? 'error' : 'default'"
          @input="createError = ''" @enter="create" />
        <p v-if="createError" class="create-form__error" role="alert">{{ createError }}</p>
      </form>
      <template #footer>
        <div class="create-actions">
          <t-button variant="text" :disabled="creating" @click="createVisible = false">{{ t('bankShare.common.cancel') }}</t-button>
          <t-button theme="primary" :loading="creating" @click="create">{{ t('bankShare.groups.create') }}</t-button>
        </div>
      </template>
    </t-dialog>
  </div>
</template>

<style scoped>
.user-groups{box-sizing:border-box;width:100%;max-width:calc(1200px + 2 * var(--app-page-pad));margin:0 auto;padding:var(--app-space-8) var(--app-page-pad) var(--app-space-10);display:flex;flex-direction:column;gap:var(--app-space-5);height:100%;overflow-y:auto}
.user-groups__head{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-4)}
.user-groups__title{display:flex;align-items:baseline;gap:var(--app-space-2);margin:0;font-size:var(--app-page-title);font-weight:600;color:var(--app-ink)}
.user-groups__count{color:var(--app-ink-3);font-size:var(--app-text-lg);font-weight:400;font-variant-numeric:tabular-nums}
.muted{margin:0;color:var(--app-ink-3);font-size:var(--app-text-sm)}
.sr-only{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.tabular{font-variant-numeric:tabular-nums}
.user-groups__body.is-empty{grid-template-columns:minmax(0,1fr)}
.user-groups__body{display:grid;grid-template-columns:300px minmax(0,1fr);gap:var(--app-space-5);align-items:start}
.state-icon{display:inline-flex;align-items:center;justify-content:center;flex:none;width:36px;height:36px;border-radius:50%;background:var(--app-sidebar);color:var(--app-ink-2)}

/* list */
.group-list{position:sticky;top:0;border-right:1px solid var(--app-line);padding-right:var(--app-space-3)}
.group-list__state{display:flex;flex-direction:column;align-items:flex-start;gap:var(--app-space-2);padding:var(--app-space-4)}
.group-list__items{list-style:none;margin:0;padding:var(--app-space-1);display:flex;flex-direction:column;gap:2px}
.group-item{display:flex;align-items:center;gap:var(--app-space-3);width:100%;min-height:56px;padding:var(--app-space-2) var(--app-space-3);border:0;border-radius:var(--app-radius-md);background:none;color:var(--app-ink);font:inherit;text-align:left;cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.group-item:hover{background:var(--app-hover)}
.group-item:focus-visible{outline:2px solid var(--app-ink);outline-offset:-2px}
.group-item.is-active{background:var(--app-selected)}
.group-item.is-active .group-item__name{font-weight:600}
.group-item.is-active .group-badge{border-color:transparent;background:transparent;color:var(--app-ink)}
.group-item__text{display:flex;flex-direction:column;gap:2px;flex:1;min-width:0}
.group-item__name{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:500}
.group-item__meta{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--app-text-sm);color:var(--app-ink-3);font-variant-numeric:tabular-nums}
.group-item__chevron{flex:none;color:var(--app-ink-3);display:none}
.group-badge{display:inline-flex;align-items:center;justify-content:center;flex:none;width:32px;height:32px;box-sizing:border-box;border:1px solid var(--app-line);border-radius:var(--app-radius-md);background:var(--app-surface);color:var(--app-ink-2);transition:background-color var(--app-motion-fast) var(--app-ease-out),color var(--app-motion-fast) var(--app-ease-out)}
.group-badge--lg{width:44px;height:44px;border-radius:var(--app-radius-lg);background:var(--app-sidebar);border-color:transparent}
.role-pill{display:inline-flex;align-items:center;flex:none;height:22px;padding:0 var(--app-space-2);border-radius:var(--app-radius-pill);border:1px solid var(--app-line);color:var(--app-ink-2);font-size:var(--app-text-xs);font-weight:500;white-space:nowrap}
.role-text{display:inline-flex;align-items:center;min-height:28px;padding:0 var(--app-space-2);font-size:var(--app-text-sm);color:var(--app-ink-2)}
.group-empty{display:flex;flex-direction:column;align-items:center;gap:var(--app-space-2);padding:var(--app-space-8) var(--app-space-4);text-align:center}
.group-empty strong{font-weight:500;color:var(--app-ink)}

/* detail */
.group-detail{display:flex;flex-direction:column;gap:var(--app-space-4);min-width:0}
.group-detail__back{display:none;align-items:center;gap:2px;padding:2px 0;border:0;background:none;color:var(--app-ink-2);font:inherit;font-size:var(--app-text-sm);cursor:pointer;align-self:flex-start;min-height:44px}
.group-detail__state{display:flex;flex-direction:column;align-items:center;gap:var(--app-space-3);padding:var(--app-space-10) var(--app-space-4);border:1px dashed var(--app-line-strong);border-radius:var(--app-radius-xl);color:var(--app-ink-3)}
.group-panel{display:flex;flex-direction:column;gap:var(--app-space-3);padding:var(--app-space-2) 0}
.group-panel__head{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-3)}
.group-panel__head h3{margin:0;font-size:var(--app-text-md);font-weight:600;color:var(--app-ink)}
.group-panel__count{font-size:var(--app-text-sm);color:var(--app-ink-3);font-variant-numeric:tabular-nums}
.group-head{display:flex;align-items:center;gap:var(--app-space-4)}
.group-head__text{display:flex;flex-direction:column;gap:var(--app-space-1);min-width:0;flex:1}
.group-title{--app-icon-button:32px;display:flex;align-items:center;gap:var(--app-space-1);min-height:32px}
.group-title h2{margin:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--app-text-xl);font-weight:600;color:var(--app-ink)}
.group-title__input{min-width:0;max-width:320px}
.group-title__edit{color:var(--app-ink-3)}
.group-head__meta{display:flex;flex-wrap:wrap;gap:var(--app-space-1) var(--app-space-2);margin:0;font-size:var(--app-text-sm);color:var(--app-ink-3)}
.group-add{display:flex;flex-direction:column;gap:var(--app-space-2);max-width:480px}
.group-add__label{font-size:var(--app-text-sm);font-weight:500;color:var(--app-ink-2)}
.group-note{display:flex;align-items:center;gap:var(--app-space-2);margin:0;padding:var(--app-space-2) var(--app-space-3);border-radius:var(--app-radius-md);background:var(--app-sidebar);color:var(--app-ink-2);font-size:var(--app-text-sm)}

.member-table{container:group-members / inline-size;display:flex;flex-direction:column}
.member-row{display:grid;grid-template-columns:minmax(160px,1.5fr) minmax(100px,1fr) 128px 64px;align-items:center;gap:var(--app-space-3);min-height:var(--app-row-h);padding:0 var(--app-space-2);margin:0 calc(-1 * var(--app-space-2));border-bottom:1px solid var(--app-line);border-radius:var(--app-radius-md);transition:background-color var(--app-motion-fast) var(--app-ease-out),opacity var(--app-motion-fast) var(--app-ease-out)}
.member-row:not(.member-row--head):hover{background:var(--app-hover)}
.member-row:not(.member-row--head):last-child{border-bottom:0}
.member-row--head{min-height:32px;border-radius:0;color:var(--app-ink-3);font-size:var(--app-text-xs);font-weight:500}
.member-row.is-busy{opacity:.65}
.member-row__who{display:flex;align-items:center;gap:var(--app-space-3);min-width:0}
.member-row__name{display:flex;flex-direction:column;min-width:0}
.member-row__name strong{display:flex;align-items:center;gap:var(--app-space-2);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:500;color:var(--app-ink)}
.member-row__name strong span{min-width:0;overflow:hidden;text-overflow:ellipsis}
.member-row__name em{font-style:normal;font-size:var(--app-text-xs);font-weight:500;color:var(--app-ink-3);padding:0 6px;border-radius:var(--app-radius-pill);background:var(--app-sidebar)}
.member-row__dept-narrow{display:none;font-size:var(--app-text-sm);color:var(--app-ink-3)}
.member-row__dept{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--app-text-sm);color:var(--app-ink-2)}
.member-row__select{width:116px}
.member-row__actions{display:flex;justify-content:flex-end}
.remove-button{color:var(--app-ink-3)}
.remove-button:hover{color:var(--app-status-danger)}
.member-table__empty{display:flex;align-items:center;gap:var(--app-space-2);padding:var(--app-space-4) 0 0;color:var(--app-ink-3);font-size:var(--app-text-sm)}
.subject-avatar{display:inline-flex;align-items:center;justify-content:center;flex:none;width:32px;height:32px;border-radius:50%;font-size:var(--app-text-xs);font-weight:600;color:var(--app-ink-2);background:var(--app-sidebar)}
.subject-avatar.tone-0{background:color-mix(in srgb,var(--app-ink) 6%,var(--app-surface))}
.subject-avatar.tone-1{background:color-mix(in srgb,var(--app-ink) 10%,var(--app-surface))}
.subject-avatar.tone-2{background:color-mix(in srgb,var(--app-ink) 15%,var(--app-surface))}
.subject-avatar.tone-3{background:color-mix(in srgb,var(--app-ink) 21%,var(--app-surface));color:var(--app-ink)}
.member-enter-from,.member-leave-to{opacity:0;transform:translateY(-4px)}
.member-enter-active,.member-leave-active{transition:opacity var(--app-motion-base) var(--app-ease-out),transform var(--app-motion-base) var(--app-ease-out)}
.member-move{transition:transform var(--app-motion-base) var(--app-ease-out)}

.library-list{list-style:none;margin:0;padding:0;border-top:1px solid var(--app-line)}
.library-list li{border-bottom:1px solid var(--app-line)}
.library-list li:last-child{border-bottom:0}
.library-link{display:flex;align-items:center;gap:var(--app-space-3);min-height:var(--app-row-h);padding:0 var(--app-space-2);margin:0 calc(-1 * var(--app-space-2));border-radius:var(--app-radius-md);color:var(--app-ink);text-decoration:none;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.library-link:hover{background:var(--app-hover)}
.library-link:focus-visible{outline:2px solid var(--app-ink);outline-offset:-2px}
.library-link__icon{display:inline-flex;align-items:center;justify-content:center;flex:none;width:28px;height:28px;border-radius:var(--app-radius-sm);background:var(--app-sidebar);color:var(--app-ink-2)}
.library-link__name{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:500}
.library-link__chevron{flex:none;color:var(--app-ink-3);transition:transform var(--app-motion-fast) var(--app-ease-out)}
.library-link:hover .library-link__chevron{transform:translateX(2px)}
.library-empty{display:flex;align-items:center;gap:var(--app-space-3);padding-top:var(--app-space-2);border-top:1px solid var(--app-line);flex-wrap:wrap}
.library-empty a{font-size:var(--app-text-sm);color:var(--app-ink-2);text-underline-offset:3px}
.library-empty__text{display:flex;flex-direction:column;gap:2px;min-width:0}
.library-empty__text strong{font-weight:500;color:var(--app-ink)}

.group-danger{color:var(--app-ink-2);padding-top:var(--app-space-3);border-top:1px solid var(--app-line);font-size:var(--app-text-md)}
.group-danger summary{cursor:pointer;width:fit-content;line-height:36px}
.group-danger p{margin:var(--app-space-2) 0}

.create-form{display:flex;flex-direction:column;gap:var(--app-space-2)}
.create-form__label{font-size:var(--app-text-sm);font-weight:500;color:var(--app-ink-2)}
.create-form__error{margin:0;color:var(--app-status-danger);font-size:var(--app-text-sm)}

/* skeleton, same shapes as the content */
.group-item--skeleton{cursor:default}
.sk-box{width:32px;height:32px;flex:none;border-radius:var(--app-radius-md)}
.sk-badge{width:44px;height:44px;flex:none;border-radius:var(--app-radius-lg)}
.sk-lines{display:flex;flex-direction:column;gap:var(--app-space-2);flex:1}
.sk-line{display:block;height:12px;width:70%}
.sk-line--short{width:40%}
.sk-line--title{height:18px;width:45%}
.sk-row{display:flex;align-items:center;gap:var(--app-space-3);min-height:var(--app-row-h);border-bottom:1px solid var(--app-line)}
.sk-avatar{width:32px;height:32px;flex:none;border-radius:50%}

@media (prefers-reduced-motion:reduce){
  .group-item,.group-badge,.member-row,.library-link,.library-link__chevron,.member-enter-active,.member-leave-active,.member-move{transition:none}
}
@media (max-width:1100px){.user-groups__body{grid-template-columns:260px minmax(0,1fr)}}
@media (max-width:960px){
  .user-groups{padding:var(--app-space-4) var(--app-space-4) var(--app-space-8);gap:var(--app-space-4)}
  .user-groups__head{flex-direction:column;align-items:stretch}
  .user-groups__head > .t-button{width:100%;min-height:44px}
  .user-groups__body{grid-template-columns:minmax(0,1fr)}
  .group-list{position:static}
  .user-groups.has-selection .user-groups__head{display:none}
  .user-groups.has-selection .group-list{display:none}
  .user-groups:not(.has-selection) .group-detail{display:none}
  .group-detail__back{display:inline-flex}
  .group-item__chevron{display:inline-flex}
  .group-panel{padding:var(--app-space-4)}
  .group-title{--app-icon-button:var(--app-control-h)}
  .group-title .group-title__edit{opacity:1}
  .group-add{max-width:none}
  .library-link{min-height:52px;margin:0;padding:0}
  .group-danger{flex-direction:column;align-items:stretch}
  .group-danger > .t-button{min-height:44px}
}
@container group-members (max-width:560px){
  .member-row{grid-template-columns:minmax(0,1fr) auto auto;padding:var(--app-space-2) 0;margin:0;border-radius:0}
  .member-row:not(.member-row--head):hover{background:none}
  .member-row--head,.member-row__dept{display:none}
  .member-row__dept-narrow{display:block}
  .member-row__select{width:104px}
  .member-row__actions :deep(.t-button){min-height:44px}
  .member-row__actions .app-reveal{opacity:1}
  .member-row__select :deep(.t-input){height:44px}
  .role-text{min-height:44px}
}
@container group-members (max-width:330px){
  .member-row{grid-template-columns:minmax(0,1fr) auto;row-gap:0}
  .member-row__who{grid-column:1/-1}
  .member-row__role{padding-left:var(--app-space-8)}
}
</style>

<style>
/* Teleported create dialog: full-width actions and 44px targets on phones. */
.group-create-dialog .create-actions{display:flex;justify-content:flex-end;gap:var(--app-space-2)}
@media (max-width:600px){
  .group-create-dialog .create-actions > .t-button{flex:1;min-height:44px}
  .group-create-dialog .t-input{height:44px}
}
</style>
