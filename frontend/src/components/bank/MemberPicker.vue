<script setup lang="ts">
// People / user-group picker for grants: remote directory search plus the
// caller's own groups, multi-select chips. Used by the share dialog and by
// the user-group page (users only).
import { computed, h, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { bankSpace, type DirectoryUser, type GroupSummary } from '@/api/bankSpace'
import type { PickedSubject } from './shareModel'

const props = withDefaults(defineProps<{
  modelValue: PickedSubject[]
  withGroups?: boolean
  multiple?: boolean
  exclude?: string[]
  placeholder?: string
  disabled?: boolean
  roster?: boolean
}>(), { withGroups: true, multiple: true, exclude: () => [], placeholder: '', disabled: false })
const emit = defineEmits<{ 'update:modelValue': [value: PickedSubject[]] }>()
const { t } = useI18n()

const key = (s: Pick<PickedSubject, 'type' | 'id'>) => `${s.type}:${s.id}`
const query = ref('')
const users = ref<DirectoryUser[]>([])
const groups = ref<GroupSummary[]>([])
const searching = ref(false)
const known = new Map<string, PickedSubject>()
let timer: ReturnType<typeof setTimeout> | undefined
let controller: AbortController | null = null

async function loadGroups() {
  if (!props.withGroups) return
  try { groups.value = await bankSpace.groups() } catch { groups.value = [] }
}
void loadGroups()

async function runSearch(q: string) {
  controller?.abort()
  const call = new AbortController(); controller = call
  searching.value = true
  try {
    const found = await bankSpace.directoryUsers(q, call.signal)
    if (controller === call) users.value = found
  } catch {
    if (controller === call) users.value = []
  } finally {
    if (controller === call) searching.value = false
  }
}
function onSearch(q: string) {
  query.value = q
  clearTimeout(timer)
  timer = setTimeout(() => void runSearch(q.trim()), 250)
}
onBeforeUnmount(() => { clearTimeout(timer); controller?.abort() })
watch(() => props.withGroups, v => { if (v && !groups.value.length) void loadGroups() })

const excluded = computed(() => new Set(props.exclude))
const selectedKeys = computed(() => props.modelValue.map(key))
for (const s of props.modelValue) known.set(key(s), s)

const options = computed(() => {
  const q = query.value.trim().toLowerCase()
  const groupItems: PickedSubject[] = props.withGroups
    ? groups.value.filter(g => !q || g.name.toLowerCase().includes(q))
      .map(g => ({ type: 'group' as const, id: g.id, name: g.name, detail: t('bankShare.members.groupDetail', { count: g.member_count }) }))
    : []
  const userItems: PickedSubject[] = users.value.map(u => ({ type: 'user' as const, id: u.user_id, name: u.name, detail: u.department_name || u.email }))
  for (const s of [...groupItems, ...userItems]) known.set(key(s), s)
  // Keep selected chips labelled even when they are outside the current results.
  for (const s of props.modelValue) {
    const list = s.type === 'group' ? groupItems : userItems
    if (!list.some(x => x.id === s.id)) list.push(s)
  }
  const toOption = (s: PickedSubject) => ({
    value: key(s), label: s.detail ? `${s.name} · ${s.detail}` : s.name,
    disabled: excluded.value.has(key(s)),
    content: props.roster ? () => h('span', { class: 'roster-person' }, [
      h('span', { class: 'roster-initial', 'aria-hidden': 'true' }, Array.from(s.name)[0]),
      h('span', [h('strong', s.name), h('small', s.detail)]),
    ]) : undefined,
  })
  const out: Array<{ group: string; children: ReturnType<typeof toOption>[] }> = []
  if (groupItems.length) out.push({ group: t('bankShare.dialog.pickerGroups'), children: groupItems.map(toOption) })
  const candidates = props.roster ? userItems.filter(s => !excluded.value.has(key(s))) : userItems
  if (candidates.length) out.push({ group: t('bankShare.dialog.pickerUsers'), children: candidates.map(toOption) })
  return out
})

function onChange(value: unknown) {
  const list = (Array.isArray(value) ? value : value ? [value] : []) as string[]
  emit('update:modelValue', list.map(k => known.get(k)).filter((x): x is PickedSubject => !!x))
}
function onFocus() { if (!users.value.length && !searching.value) void runSearch('') }
const acceptAll = () => true
</script>

<template>
  <t-select class="member-picker" :value="props.multiple ? selectedKeys : selectedKeys[0]" :options="options"
    :popup-props="roster ? { overlayClassName: 'group-roster-popup' } : undefined"
    :multiple="props.multiple" filterable :filter="acceptAll" clearable :disabled="props.disabled"
    :loading="searching" :placeholder="props.placeholder || t('bankShare.dialog.pickerPlaceholder')"
    :empty="searching ? t('bankShare.dialog.pickerSearching') : t('bankShare.dialog.pickerEmpty')"
    :min-collapsed-num="6" @search="onSearch" @focus="onFocus" @change="onChange">
    <template v-if="roster" #prefixIcon><KxzIcon name="search" size="16px" /></template>
  </t-select>
</template>

<style scoped>
.member-picker{width:100%}
</style>

<style>
.group-roster-popup .t-select__dropdown-inner { max-height:280px; }
.group-roster-popup .t-select-option { height:48px; border-radius:var(--app-radius-lg); }
.group-roster-popup .roster-person { display:flex; align-items:center; gap:8px; }
.group-roster-popup .roster-initial { display:grid; place-items:center; width:28px; height:28px; border-radius:50%; flex:none; color:var(--kx-jade); background:var(--kx-on); font:500 var(--app-text-sm)/20px var(--kx-font); }
.group-roster-popup .roster-person > span:last-child { min-width:0; }
.group-roster-popup .roster-person :is(strong,small) { display:block; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; font:500 var(--app-text-base)/22px var(--kx-font); }
.group-roster-popup .roster-person small { font:400 var(--app-text-xs)/18px var(--kx-font); color:var(--kx-sub); }
</style>
