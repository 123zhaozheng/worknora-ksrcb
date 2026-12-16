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
import EmptyState from '@/components/EmptyState.vue'
import MemberPicker from '@/components/bank/MemberPicker.vue'
import { errorText, httpStatus, type PickedSubject } from '@/components/bank/shareModel'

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
const librariesExpanded = ref(false)
const visibleLibraries = computed(() => {
  const libraries = detail.value?.libraries ?? []
  return librariesExpanded.value ? libraries : libraries.slice(0, 4)
})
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
  if (detail.value?.id !== id) {
    detail.value = null
    librariesExpanded.value = false
  }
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
onBeforeUnmount(() => detailController?.abort())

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
function confirm(label: string, body: string, run: () => Promise<void>) {
  const options = {
    role: 'alertdialog', 'aria-modal': true, 'aria-label': label,
    width: 'min(400px, calc(100vw - 32px))', header: label, body, theme: 'danger' as const, placement: 'center' as const,
    confirmBtn: { content: label, theme: 'danger' as const }, cancelBtn: t('bankShare.common.cancel'),
    onConfirm: async () => { dlg.destroy(); await run() }, onClose: () => dlg.destroy(),
  }
  const dlg = DialogPlugin.confirm(options)
}
function dissolve() {
  const d = detail.value
  if (!d) return
  confirm(t('bankShare.groups.dissolve'), t('bankShare.groups.dissolveConfirm', { name: d.name }), async () => {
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
  confirm(t('bankShare.groups.removeMember'), t('bankShare.groups.removeMemberConfirm', { name: m.name }), async () => {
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
const kbLink = (kbId: string) => ({ name: 'knowledgeBaseDetail', params: { kbId }, query: { tab: 'access' } })
</script>

<template>
  <div class="user-groups" :class="{ 'has-selection': !!selectedId }">
    <header class="user-groups__head">
      <h1 class="user-groups__title">{{ t('bankShare.groups.title') }}<span v-if="!listLoading && groups.length" class="user-groups__count">{{ groups.length }}</span></h1>
      <t-button v-if="groups.length" theme="primary" @click="openCreate"><template #icon><KxzIcon name="add" size="16px" /></template>{{ t('bankShare.groups.create') }}</t-button>
    </header>

    <div class="user-groups__body" :class="{ 'is-empty': !groups.length && !selectedId }">
      <nav class="group-list" :aria-label="t('bankShare.groups.title')">
        <div v-if="listLoading" class="group-list__items" role="status" :aria-label="t('bankShare.common.loading')">
          <div v-for="i in 3" :key="i" class="group-item group-item--skeleton"><i class="app-skeleton sk-box" /><span class="sk-lines"><i class="app-skeleton sk-line" /><i class="app-skeleton sk-line sk-line--short" /></span></div>
        </div>
        <div v-else-if="listError" class="group-list__state" role="alert">
          <p class="muted">{{ listError }}</p>
          <t-button variant="outline" size="small" @click="loadGroups">{{ t('bankShare.common.retry') }}</t-button>
        </div>
        <EmptyState v-else-if="!groups.length" role="status" icon="usergroup" :title="t('bankShare.groups.empty')"
          description="把经常一起查阅资料的同事放在一组，共享时即可选择整个组。">
          <t-button theme="primary" @click="openCreate">{{ t('bankShare.groups.create') }}</t-button>
        </EmptyState>
        <ul v-else class="group-list__items">
          <li v-for="g in groups" :key="g.id">
            <button type="button" class="group-item" :class="{ 'is-active': g.id === selectedId }" :aria-current="g.id === selectedId ? 'true' : undefined" @click="select(g.id)">
              <span class="group-badge" aria-hidden="true"><KxzIcon name="usergroup" size="16px" /></span>
              <span class="group-item__text">
                <span class="group-item__name">{{ g.name }}</span>
                <span class="group-item__meta">{{ t('bankShare.groups.memberCount', { count: g.member_count }) }}<template v-if="g.my_role === 'member' && g.owner_name"> · {{ t('bankShare.groups.createdBy', { name: g.owner_name }) }}</template></span>
              </span>
              <span v-if="g.my_role === 'maintainer'" class="role-pill">{{ t('bankShare.groups.role.maintainer') }}</span>
              <KxzIcon name="chevron-right" size="16px" class="group-item__chevron" />
            </button>
          </li>
        </ul>
      </nav>

      <main v-if="groups.length || selectedId" class="group-detail">
        <button v-if="selectedId" type="button" class="group-detail__back" @click="select('', true)"><KxzIcon name="chevron-left" size="15px" />{{ t('bankShare.groups.back') }}</button>
        <div v-if="!selectedId" class="group-detail__state">
          <span class="state-icon"><KxzIcon name="usergroup" size="20px" /></span>
          <p class="muted">{{ t('bankShare.groups.noneSelected') }}</p>
        </div>
        <div v-else-if="detailLoading && !detail" class="group-panel" role="status" :aria-label="t('bankShare.common.loading')">
          <div class="group-head"><i class="app-skeleton sk-badge" /><span class="sk-lines"><i class="app-skeleton sk-line sk-line--title" /><i class="app-skeleton sk-line sk-line--short" /></span></div>
          <div v-for="i in 3" :key="i" class="sk-row"><i class="app-skeleton sk-avatar" /><i class="app-skeleton sk-line" /></div>
        </div>
        <div v-else-if="detailError" class="group-detail__state" role="alert">
          <span class="state-icon"><KxzIcon name="error-circle" size="20px" /></span>
          <p class="muted">{{ detailError }}</p>
          <t-button variant="outline" size="small" @click="loadDetail(selectedId)">{{ t('bankShare.common.retry') }}</t-button>
        </div>
        <template v-else-if="detail">
          <section :key="detail.id" class="group-panel" aria-labelledby="group-detail-title">
            <header class="group-head">
              <span class="group-badge group-badge--lg" aria-hidden="true"><KxzIcon name="usergroup" size="20px" /></span>
              <div class="group-head__text">
                <div ref="groupTitle" class="group-title" :class="{ 'is-editing': renaming }" @keydown.esc="renaming && cancelRename()">
                  <template v-if="renaming">
                    <t-input v-model="renameValue" autofocus :maxlength="50" class="group-title__input" :aria-label="t('bankShare.groups.rename')" @enter="saveRename" />
                    <AppIconButton icon="check" :label="t('common.save')" :disabled="!renameValue.trim()" @click="saveRename" />
                    <AppIconButton icon="close" :label="t('common.cancel')" @click="cancelRename" />
                  </template>
                  <template v-else>
                    <h2 id="group-detail-title" :title="detail.name" @dblclick="canMaintain && !busy[`rename:${detail.id}`] && startRename()">{{ detail.name }}</h2>
                    <AppIconButton v-if="canMaintain" icon="edit-1" size="16px" class="group-title__edit"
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

          </section>

          <section class="group-panel group-libraries" aria-labelledby="group-libraries-title">
            <header class="group-panel__head">
              <h3 id="group-libraries-title">{{ t('bankShare.groups.libraries') }}</h3>
              <span v-if="detail.libraries.length" class="group-panel__count">{{ t('bankShare.groups.librariesCount', { count: detail.libraries.length }) }}</span>
            </header>
            <div v-if="!detail.libraries.length" class="library-empty">
              <span class="state-icon"><KxzIcon name="folder" size="18px" /></span>
              <span class="library-empty__text"><strong>{{ t('bankShare.groups.librariesEmpty') }}</strong></span>
              <RouterLink :to="{name:'spaceLibraries',params:{space:'personal'}}">前往个人知识库设置共享</RouterLink>
            </div>
            <ul v-else class="library-list" id="group-authorizations">
              <li v-for="lib in visibleLibraries" :key="lib.kb_id">
                <router-link :to="kbLink(lib.kb_id)" class="library-link" :aria-label="t('bankShare.groups.openLibrary', { name: lib.name })">
                  <span class="library-link__icon" aria-hidden="true"><KxzIcon name="folder" size="18px" /></span>
                  <span class="library-link__name">{{ lib.name }}</span>
                  <AccessLevelTag :level="lib.level" exact />
                  <KxzIcon name="chevron-right" size="16px" class="library-link__chevron" />
                </router-link>
              </li>
            </ul>
            <button v-if="detail.libraries.length > 4" class="library-toggle" type="button"
              aria-controls="group-authorizations" :aria-expanded="librariesExpanded" @click="librariesExpanded = !librariesExpanded">
              {{ librariesExpanded ? '收起' : '展开其余 ' + (detail.libraries.length - 4) + ' 个知识库' }}
              <KxzIcon :name="librariesExpanded ? 'chevron-up' : 'chevron-down'" size="16px" aria-hidden="true" />
            </button>
          </section>

          <section class="group-panel" aria-labelledby="group-add-label">
            <div v-if="canMaintain" class="group-add">
              <h3 id="group-add-label" class="group-add__label">{{ t('bankShare.groups.addMember') }}</h3>
              <MemberPicker roster v-model="picked" aria-labelledby="group-add-label" :with-groups="false" :multiple="false" :exclude="excludeKeys" :placeholder="t('bankShare.groups.addMemberPlaceholder')" />
            </div>
            <p v-else class="group-note" id="group-add-label"><KxzIcon name="info-circle" size="16px" />{{ t('bankShare.groups.readOnly') }}</p>

            <p v-if="memberRows.length === 1 && canMaintain" class="group-owner">
              <KxzIcon name="user-add" size="16px" aria-hidden="true" />
              <span>{{ memberRows[0].name }}{{ memberRows[0].department_name ? ' · ' + memberRows[0].department_name : '' }} 创建了此组，可在上方搜索并添加同事。</span>
            </p>
            <div v-else class="member-table" role="table" :aria-label="t('bankShare.groups.colMember')">
              <div class="member-row member-row--head" role="row">
                <span role="columnheader">{{ t('bankShare.groups.colMember') }}</span>
                <span role="columnheader">{{ t('bankShare.groups.colDept') }}</span>
                <span role="columnheader">{{ t('bankShare.groups.colRole') }}</span>
                <span role="columnheader"><span class="sr-only">{{ t('bankShare.groups.colActions') }}</span></span>
              </div>
              <div role="rowgroup">
                <div v-for="m in memberRows" :key="m.user_id" class="member-row" role="row"
                  :class="{ 'is-busy': busy[m.user_id] }">
                  <span class="member-row__who" role="cell">
                    <span class="subject-avatar" aria-hidden="true">{{ Array.from(m.name.trim())[0] || '?' }}</span>
                    <span class="member-row__name">
                      <strong><span :title="m.name">{{ m.name }}</span><em v-if="m.user_id === me?.user_id">{{ t('bankShare.common.me') }}</em></strong>
                      <small class="member-row__dept-narrow">{{ m.department_name || '—' }}</small>
                    </span>
                  </span>
                  <span class="member-row__dept" role="cell">{{ m.department_name || '—' }}</span>
                  <span class="member-row__role" role="cell">
                    <span v-if="m.isOwner" class="role-text">{{ t('bankShare.groups.role.owner') }}</span>
                    <t-select v-else-if="canMaintain" :value="m.role" :options="roleOptions" size="small" class="member-row__select" :disabled="busy[m.user_id]"
                      :aria-label="`${m.name} ${t('bankShare.groups.colRole')}`" @change="(v: unknown) => changeRole(m, v as 'maintainer' | 'member')" />
                    <span v-else class="role-text">{{ t(`bankShare.groups.role.${m.role}`) }}</span>
                  </span>
                  <span class="member-row__actions" role="cell">
                    <t-button v-if="canMaintain && !m.isOwner" variant="text" size="small" class="remove-button" :disabled="busy[m.user_id]" @click="removeMember(m)">{{ t('bankShare.groups.removeMember') }}</t-button>
                  </span>
                </div>
              </div>
            </div>
          </section>

          <details v-if="isOwner" :key="detail.id" class="group-danger">
            <summary><KxzIcon name="chevron-right" size="14px" aria-hidden="true" />危险操作</summary>
            <p>解散后，成员将失去通过此用户组获得的知识库权限。</p>
            <t-button variant="outline" theme="danger" :loading="busy.dissolve" @click="dissolve">{{ t('bankShare.groups.dissolve') }}</t-button>
          </details>
        </template>
      </main>
    </div>

    <t-dialog attach="body" placement="center" role="dialog" aria-modal="true" :aria-label="t('bankShare.groups.createTitle')" v-model:visible="createVisible" :header="t('bankShare.groups.createTitle')" width="min(400px, calc(100vw - 32px))" :close-btn="!creating"
      :close-on-overlay-click="!creating" :close-on-esc-keydown="!creating" destroy-on-close dialog-class-name="group-create-dialog"
      @opened="createField?.focus()">
      <form class="create-form" @submit.prevent="create">
        <label class="create-form__label" for="bank-group-name">{{ t('bankShare.groups.nameLabel') }}</label>
        <t-input id="bank-group-name" ref="createField" v-model="createName" :aria-label="t('bankShare.groups.nameLabel')"
          :maxlength="50" :placeholder="t('bankShare.groups.namePlaceholder')" :status="createError ? 'error' : 'default'"
          @input="createError = ''" @enter="create" />
        <div class="create-hint">
          <span v-if="createError" class="create-form__error" role="alert">{{ createError }}</span>
          <span v-if="createName.length >= 40" class="create-count">{{ createName.length }} / 50</span>
        </div>
      </form>
      <template #footer>
        <div class="create-actions">
          <t-button variant="outline" :disabled="creating" @click="createVisible = false">{{ t('bankShare.common.cancel') }}</t-button>
          <t-button theme="primary" :loading="creating" @click="create">{{ t('bankShare.groups.create') }}</t-button>
        </div>
      </template>
    </t-dialog>
  </div>
</template>

<style scoped>
.user-groups{box-sizing:border-box;width:100%;max-width:1264px;margin:0 auto;padding:32px;display:flex;flex-direction:column;gap:24px;color:var(--kx-ink);height:100%;min-width:0;overflow:auto}
.user-groups__head{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-4)}
.user-groups__title{display:flex;align-items:baseline;gap:var(--app-space-2);margin:0;font:600 var(--app-text-4xl)/32px var(--kx-font);letter-spacing:0;color:var(--app-ink)}
.user-groups__count{color:var(--app-ink-2);font:400 var(--app-text-lg)/20px var(--kx-font);font-variant-numeric:tabular-nums}
.muted{margin:0;color:var(--app-ink-2);font-size:var(--app-text-sm)}
.sr-only{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.tabular{font-variant-numeric:tabular-nums}
.user-groups__body.is-empty{grid-template-columns:minmax(0,1fr)}
.user-groups__body{display:grid;grid-template-columns:minmax(232px,25%) minmax(0,1fr);flex:1;min-height:0;overflow:hidden;border:1px solid var(--kx-line);border-radius:var(--app-radius-xl);background:var(--kx-paper)}
.state-icon{display:inline-flex;align-items:center;justify-content:center;flex:none;width:40px;height:40px;border-radius:var(--app-radius-lg);background:var(--app-sidebar);color:var(--app-ink-2)}

/* list */
.group-list { min-width:0; overflow:auto; }
.is-empty .group-list { display:grid; align-items:center; }
@media (min-width:961px) {
  .user-groups__body:not(.is-empty) .group-list { border-right:1px solid var(--kx-line); }
  .user-groups__body.is-empty { flex:none; min-height:300px; box-sizing:border-box; }
  .user-groups__body.is-empty :deep(.wk-empty-state__icon) { inline-size:44px; block-size:44px; }
}
.group-list__state{display:flex;flex-direction:column;align-items:flex-start;gap:var(--app-space-2);padding:var(--app-space-4)}
.group-list__items{list-style:none;margin:0;padding:8px;display:flex;flex-direction:column}
.group-item{position:relative;display:flex;align-items:center;gap:var(--app-space-3);width:100%;min-height:64px;padding:8px 12px;border:0;border-radius:var(--app-radius-md);background:none;color:var(--app-ink);font:inherit;text-align:left;cursor:pointer;transition:background-color var(--app-motion-instant) var(--kx-ease)}
.group-item:hover{background:var(--app-hover)}
.group-item:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:-2px;transition:none}
.group-item.is-active{background:var(--app-selected)}
.group-item.is-active .group-item__name{font-weight:600}
.group-item.is-active .group-badge{background:var(--kx-jade);border-color:transparent;color:var(--kx-paper)}
.group-item__text{display:flex;flex-direction:column;gap:2px;flex:1;min-width:0}
.group-item__name{overflow-wrap:anywhere;font:500 var(--app-text-base)/22px var(--kx-font)}
.group-item__meta{overflow-wrap:anywhere;font:400 var(--app-text-sm)/20px var(--kx-font);color:var(--app-ink-2);font-variant-numeric:tabular-nums}
.group-item__chevron{flex:none;color:var(--app-ink-3);display:none}
.group-badge{display:inline-flex;align-items:center;justify-content:center;flex:none;width:32px;height:32px;box-sizing:border-box;border:1px solid var(--app-line);border-radius:var(--app-radius-md);background:var(--app-surface);color:var(--app-ink-2);transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.group-badge--lg{width:44px;height:44px;border-radius:var(--app-radius-lg);background:var(--kx-side);border-color:var(--kx-line)}
.role-pill { display:inline-flex; align-items:center; flex:none; height:22px; padding-inline:8px; border-radius:var(--app-radius-xs); background:var(--kx-side); color:var(--kx-sub); font:500 var(--app-text-xs)/18px var(--kx-font); }
.role-text{display:inline-flex;align-items:center;min-height:28px;padding:0 var(--app-space-2);font-size:var(--app-text-sm);color:var(--app-ink-2)}

/* detail */
.group-detail { display:flex; flex-direction:column; min-width:0; min-height:0; padding:24px 28px; overflow:auto; }
.group-libraries { margin-block:16px 20px; border-top:1px solid var(--kx-line); padding-top:16px; container:group-libraries / inline-size; }
.group-panel.group-libraries { gap:8px; }
.group-detail__back{display:none;align-items:center;gap:2px;padding:2px 0;border:0;background:none;color:var(--app-ink-2);font:inherit;font-size:var(--app-text-sm);cursor:pointer;align-self:flex-start;min-height:44px}
.group-detail__state{display:flex;flex-direction:column;align-items:center;gap:var(--app-space-3);padding:var(--app-space-10) var(--app-space-4);color:var(--app-ink-2)}
.group-panel{display:flex;flex-direction:column;gap:12px;min-width:0}
.group-panel__head { display:flex; align-items:center; gap:8px; }
.group-panel h3 { margin:0; font:600 var(--app-text-lg)/24px var(--kx-font); color:var(--kx-ink); }
.group-panel__count { font:400 var(--app-text-sm)/20px var(--kx-font); color:var(--kx-sub); font-variant-numeric:tabular-nums; }
.group-head { display:flex; align-items:center; gap:12px; }
.group-head__text{display:flex;flex-direction:column;gap:var(--app-space-1);min-width:0;flex:1}
.group-title{--app-icon-button:32px;display:flex;align-items:center;gap:var(--app-space-1);min-height:32px}
.group-title h2{margin:0;min-width:0;overflow-wrap:anywhere;font-size:var(--app-text-2xl);line-height:28px;font-weight:600;color:var(--app-ink)}
.group-title__input{min-width:0;max-width:320px}
.group-title .group-title__edit{width:36px;height:36px;color:var(--kx-sub);border-radius:var(--app-radius-lg)}
.group-title.is-editing :deep(.t-input) { height:32px; }
.group-title.is-editing button { width:32px; height:32px; }
.group-head__meta{display:flex;flex-wrap:wrap;gap:var(--app-space-1) var(--app-space-2);margin:0;font-size:var(--app-text-sm);color:var(--app-ink-2)}
.group-add { display:flex; justify-content:space-between; align-items:center; flex-wrap:wrap; gap:8px 12px; }
.group-add .member-picker { width:min(284px,100%); }
.group-add :deep(.t-input) { height:36px; }
.group-note{display:flex;align-items:center;gap:var(--app-space-2);margin:0;padding:var(--app-space-2) var(--app-space-3);border-radius:var(--app-radius-md);background:var(--app-sidebar);color:var(--app-ink-2);font-size:var(--app-text-sm)}

.member-table { container:group-members / inline-size; display:flex; flex-direction:column; border:1px solid var(--kx-line); border-radius:var(--app-radius-lg); }
.member-row { display:grid; grid-template-columns:31% 25% minmax(104px,1fr) 56px; align-items:center; min-height:48px; padding:8px 16px; box-sizing:border-box; border-bottom:1px solid var(--kx-line); transition:background-color var(--app-motion-instant) var(--kx-ease); }
.member-row:last-child { border-radius:0 0 var(--app-radius-lg) var(--app-radius-lg); }
.member-row:not(.member-row--head):hover{background:var(--app-hover)}
.member-row:not(.member-row--head):last-child{border-bottom:0}
.member-row--head { min-height:40px; border-radius:var(--app-radius-lg) var(--app-radius-lg) 0 0; background:var(--kx-bg); color:var(--kx-sub); font:500 var(--app-text-sm)/20px var(--kx-font); }
.member-row.is-busy{opacity:.65}
.member-row__who{display:flex;align-items:center;gap:8px;min-width:0}
.member-row__name{display:flex;flex-direction:column;min-width:0}
.member-row__name strong{display:flex;align-items:center;gap:var(--app-space-2);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:500;color:var(--app-ink)}
.member-row__name strong span{min-width:0;overflow:hidden;text-overflow:ellipsis}
.member-row__name em{font-style:normal;font-size:var(--app-text-xs);font-weight:500;color:var(--app-ink-2);padding:0 6px;border-radius:var(--app-radius-pill);background:var(--app-sidebar)}
.member-row__dept-narrow{display:none;font-size:var(--app-text-sm);color:var(--app-ink-2)}
.member-row__dept{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--app-text-sm);color:var(--app-ink-2)}
.member-row__select { --app-control-line:transparent; width:104px; min-width:0; margin-left:-9px; }
.member-row__select :deep(.t-input) { height:32px; padding-inline:8px; border:1px solid transparent; border-radius:var(--app-radius-sm); transition:border-color var(--app-motion-instant) var(--kx-ease); }
.member-row__select :deep(.t-input:hover), .member-row__select :deep(.t-input:focus-within) { --app-control-line:var(--kx-edge); border-color:var(--kx-edge); }
.member-row__role .role-text { padding:0; font:400 var(--app-text-base)/22px var(--kx-font); color:var(--kx-ink); }
.member-row__actions :deep(.t-button) { height:32px; }
.member-row__actions{display:flex;justify-content:flex-end}
.remove-button{color:var(--app-ink-2)}
.remove-button:hover{color:var(--app-status-danger)}
.group-owner{display:flex;align-items:center;gap:var(--app-space-2);margin:0;overflow-wrap:anywhere;color:var(--app-ink-2);font-size:var(--app-text-sm)}
.subject-avatar { display:inline-flex; align-items:center; justify-content:center; flex:none; width:26px; height:26px; border-radius:50%; font:500 var(--app-text-xs)/18px var(--kx-font); color:var(--kx-jade); background:var(--kx-on); }
.library-list { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:4px 16px; margin:0; padding:0; list-style:none; }
@container group-libraries (max-width:583px) { .library-list { grid-template-columns:minmax(0,1fr); } }
.library-list li:nth-child(n+5) { animation:expand-libraries var(--app-motion-fast) var(--kx-ease); }
@keyframes expand-libraries { from { opacity:0; } to { opacity:1; } }
.library-link { display:flex; box-sizing:border-box; min-height:44px; gap:10px; align-items:center; padding:8px 12px; border-radius:var(--app-radius-lg); background:var(--kx-bg); color:var(--kx-ink); text-decoration:none; transition:background-color var(--app-motion-instant) var(--kx-ease); }
.library-toggle { display:inline-flex; height:36px; gap:6px; align-items:center; align-self:start; padding-inline:8px; border:none; border-radius:var(--app-radius-lg); background:none; color:var(--kx-sub); font:500 var(--app-text-sm)/20px var(--kx-font); cursor:pointer; }
.library-link:hover,.library-toggle:hover { background:var(--kx-hover); }
.library-link:focus-visible,.library-toggle:focus-visible { outline:2px solid var(--kx-key); outline-offset:2px; }
.library-link__icon { display:inline-flex; flex:none; }
.library-link__name { flex:1; min-width:0; overflow-wrap:anywhere; font:550 var(--app-text-base)/22px var(--kx-font); }
.library-link__chevron { flex:none; color:var(--kx-sub); }
.library-empty{display:flex;align-items:center;gap:var(--app-space-3);padding-block:4px;flex-wrap:wrap}
.library-empty a{font-size:var(--app-text-sm);color:var(--app-ink-2);text-underline-offset:3px}
.library-empty__text{display:flex;flex-direction:column;gap:2px;min-width:0}
.library-empty__text strong{font-weight:500;color:var(--app-ink)}

.group-danger{margin-top:20px;padding-top:12px;color:var(--app-ink-2);border-top:1px solid var(--app-line);font-size:var(--app-text-sm)}
.group-danger[open]{padding-bottom:12px}
.group-danger summary:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.group-danger summary { cursor:pointer; width:fit-content; display:flex; align-items:center; gap:4px; font:500 var(--app-text-sm)/20px var(--kx-font); min-height:32px; list-style:none; }
.group-danger summary :deep(svg) { transition:transform var(--app-motion-fast) var(--kx-ease); }
.group-danger[open] summary :deep(svg) { transform:rotate(90deg); }
.create-hint { display:flex; align-items:center; min-height:18px; color:var(--kx-sub); font:400 var(--app-text-xs)/18px var(--kx-font); }
.create-count { margin-left:auto; font-variant-numeric:tabular-nums; }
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
  .group-item,.group-badge,.member-row,.library-link,.group-danger summary :deep(svg),.member-row__select :deep(.t-input){transition:none}
  .library-list li:nth-child(n+5){animation:none}
}
@media (max-width:960px){
  .user-groups{padding:var(--app-space-4) var(--app-space-4) var(--app-space-8);gap:var(--app-space-4)}
  .user-groups__head{flex-direction:column;align-items:stretch}
  .user-groups__head > .t-button{width:100%;min-height:44px}
  .user-groups__body{grid-template-columns:minmax(0,1fr);flex:none}
  .group-detail{padding:16px}
  .group-list{position:static;max-height:none}
  .user-groups.has-selection .user-groups__head{display:none}
  .user-groups.has-selection .group-list{display:none}
  .user-groups:not(.has-selection) .group-detail{display:none}
  .group-detail__back{display:inline-flex}
  .group-item__chevron{display:inline-flex}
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
.group-create-dialog.t-dialog { box-sizing:border-box; padding:24px; border-radius:var(--app-radius-overlay); }
.group-create-dialog .t-dialog__header { font:600 var(--app-text-dialog)/26px var(--kx-font); }
.group-create-dialog .create-actions{display:flex;justify-content:flex-end;gap:var(--app-space-2)}
@media (max-width:600px){
  .group-create-dialog .create-actions > .t-button{flex:1;min-height:44px}
  .group-create-dialog .t-input{height:44px}
}
</style>
