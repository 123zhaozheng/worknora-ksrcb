<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { bankSpace } from '@/api/bankSpace'
import { getKnowledgeBaseById, updateKnowledgeBase } from '@/api/knowledge-base'
import { useModalShell } from '@/composables/useModalShell'
import { useAuthStore } from '@/stores/auth'
import { useUIStore } from '@/stores/ui'
import { permissionCanEditKB } from '@/utils/kbPermission'
import { get } from '@/utils/request'
import { useLibraryModels } from './bankLibraryModels'
import LibraryModelSummary from './LibraryModelSummary.vue'
import CreateLibraryDialog from './CreateLibraryDialog.vue'
import DocumentGovernance from './DocumentGovernance.vue'
import KnowledgeBaseEditorModal from './KnowledgeBaseEditorModal.vue'

const props = defineProps<{ visible: boolean; mode: 'create' | 'edit'; kbId?: string; initialType?: 'document' | 'faq' }>()
const emit = defineEmits<{ 'update:visible': [value: boolean]; success: [id: string] }>()
const auth = useAuthStore(), uiStore = useUIStore()
const models = useLibraryModels(get)
const governanceOnly = computed(() => props.mode === 'edit' && props.initialType !== 'faq' &&
  uiStore.kbEditorInitialSection === 'governance')
const adminEdit = computed(() => auth.isSystemAdmin && props.mode === 'edit' && !governanceOnly.value)
const name = ref(''), description = ref(''), loading = ref(false), saving = ref(false), err = ref('')
const original = ref<{ name: string; description: string }>()
const canGovern = ref(false)
const governanceExpanded = ref(false)
const governance = ref<InstanceType<typeof DocumentGovernance>>()
const busy = computed(() => saving.value || !!governance.value?.saving)
const changed = computed(() => !!original.value &&
  (name.value !== original.value.name || description.value !== original.value.description))
const shell = useModalShell({
  visible: () => props.visible && props.mode === 'edit' && !adminEdit.value && !busy.value,
  close: () => emit('update:visible', false),
  snapshot: () => [changed.value, !!governance.value?.dirty],
  ignoreEscape: () => true,
})
let generation = 0

async function load() {
  const gen = ++generation
  const id = props.kbId
  models.reset()
  original.value = undefined
  governanceExpanded.value = governanceOnly.value
  name.value = description.value = err.value = ''
  canGovern.value = saving.value = loading.value = false
  if (!props.visible || adminEdit.value || props.mode !== 'edit' || !id || !auth.currentUserId) return
  loading.value = true
  try {
    let documentLibrary = governanceOnly.value
    if (!governanceOnly.value) {
      const reply = await getKnowledgeBaseById(id)
      if (gen !== generation) return
      if (!reply.success || reply.data?.id !== id) throw new Error()
      const kb = reply.data
      documentLibrary = kb.type === 'document' || kb.type === ''
      if (!kb.my_permission || permissionCanEditKB(kb.my_permission)) {
        name.value = kb.name
        description.value = kb.description || ''
        original.value = { name: name.value, description: description.value }
        void models.load({ kb_id: id })
      }
    }
    if (documentLibrary) {
      const access = await bankSpace.myAccess(id)
      if (gen !== generation) return
      canGovern.value = access.can_manage && !!access.can_govern
      if (!original.value && canGovern.value && !governanceOnly.value) void models.load({ kb_id: id })
    }
    if (!original.value && !canGovern.value) err.value = '没有权限修改此知识库的设置。'
  } catch {
    if (gen === generation && !original.value) err.value = '无法读取知识库设置，请重试。'
  } finally {
    if (gen === generation) loading.value = false
  }
}
watch([() => props.visible, () => props.mode, () => props.kbId, adminEdit, governanceOnly,
  () => auth.currentUserId, () => auth.effectiveTenantId], load, { immediate: true, flush: 'sync' })
onBeforeUnmount(() => { generation++ })

function saved(id: string) {
  emit('success', id)
  if (!changed.value && !governance.value?.dirty) emit('update:visible', false)
}
function saveGovernance() {
  if (busy.value || !governance.value?.canSave) return
  governanceExpanded.value = true
  return governance.value.save()
}
async function save() {
  const id = props.kbId
  if (!id || !original.value || !changed.value || busy.value || !name.value.trim()) return
  const gen = generation
  const fields = {
    name: name.value === original.value.name ? name.value : name.value.trim(),
    description: description.value === original.value.description ? description.value : description.value.trim(),
  }
  err.value = ''
  saving.value = true
  try {
    const reply = await updateKnowledgeBase(id, fields)
    if (gen !== generation) return
    if (!reply.success) throw new Error()
    name.value = fields.name
    description.value = fields.description
    original.value = fields
    saved(id)
  } catch {
    if (gen === generation) err.value = '未能保存名称与说明，请重试。'
  } finally {
    if (gen === generation) saving.value = false
  }
}
</script>
<template>
  <CreateLibraryDialog v-if="visible && mode==='create'" :initial-type="initialType"
    @close="emit('update:visible',false)" @success="id=>{emit('update:visible',false);emit('success',id)}"/>
  <KnowledgeBaseEditorModal v-else-if="adminEdit && visible" v-bind="props" @update:visible="emit('update:visible',$event)" @success="emit('success',$event)"/>
  <t-dialog v-else attach="body" placement="center" :visible="visible" destroy-on-close dialog-class-name="bank-library-editor"
    :header="governanceOnly && governance?.ready ? '文档治理' : '编辑知识库'" width="min(var(--app-dialog-md), calc(100vw - 24px))"
    :close-on-overlay-click="!busy" :close-on-esc-keydown="!busy" :close-btn="!busy" @close="shell.requestClose">
    <div class="library-body">
      <form v-if="original" class="library-form" @submit.prevent="save">
        <label>名称<input v-model="name" autofocus required maxlength="50" :disabled="busy"/></label>
        <label>说明（选填）<textarea v-model="description" rows="2" maxlength="200" :disabled="busy"/></label>
      </form>
      <LibraryModelSummary v-if="original || (canGovern && !governanceOnly)" :models="models" title="模型使用情况" :disabled="busy" />
      <p v-if="err" role="alert">{{ err }} <t-button v-if="!original" variant="outline" size="small" @click="load">重试</t-button></p>
      <p v-else-if="loading && !original" role="status">正在读取…</p>
      <div v-if="canGovern && kbId && visible" :inert="saving">
        <button v-if="!governanceOnly && governance?.ready" type="button" class="governance-toggle"
          :aria-expanded="governanceExpanded" :disabled="busy" @click="governanceExpanded = !governanceExpanded">
          <KxzIcon name="file-setting" size="18px" aria-hidden="true" />
          <span>文档治理</span>
          <small v-if="governance.dirty">未保存</small>
          <KxzIcon :name="governanceExpanded ? 'chevron-up' : 'chevron-down'" aria-hidden="true" />
        </button>
        <DocumentGovernance v-show="governanceExpanded || !governance?.ready" ref="governance" :kb-id="kbId" @saved="saved" />
      </div>
    </div>
    <template #footer>
      <div class="library-actions">
        <t-button theme="default" variant="outline" :disabled="busy" @click="shell.requestClose">取消</t-button>
        <t-button v-if="original && (changed || !governance?.dirty)" :variant="governance?.dirty ? 'outline' : 'base'"
          :loading="saving" :disabled="busy || !changed || !name.trim()" @click="save">
          {{ canGovern ? '保存基本信息' : '保存' }}
        </t-button>
        <t-button v-if="canGovern && governance?.ready && (!original || governance.dirty)" :loading="governance.saving"
          :disabled="busy || !governance?.canSave" @click="saveGovernance">保存治理设置</t-button>
      </div>
    </template>
  </t-dialog>
</template>
<style scoped>
:global(.t-dialog.bank-library-editor){height:var(--app-dialog-sheet-height)}
:global(.t-dialog.bank-library-editor .t-dialog__body){flex:1}
.library-body,.library-form,.library-form label{display:grid;gap:var(--app-space-2);min-width:0}
.library-body,.library-form{gap:var(--app-space-4)}
.library-body{padding:var(--app-space-1)}
.library-form input,.library-form textarea{box-sizing:border-box;font:inherit;border:1px solid var(--app-line-strong);border-radius:var(--app-radius-sm);padding:var(--app-space-2);min-height:40px;max-width:100%;color:inherit;background:var(--td-bg-color-container)}
.governance-toggle:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.governance-toggle{display:flex;align-items:center;gap:var(--app-space-2);width:100%;padding:var(--app-space-3) 0;border:0;border-top:1px solid var(--app-line);background:transparent;color:var(--app-ink);font:inherit;font-weight:600;text-align:left;cursor:pointer}
.governance-toggle span{flex:1}
.governance-toggle:hover,.governance-toggle small{color:var(--td-brand-color)}
.library-body [role=alert]{color:var(--app-status-danger)}
.library-actions{display:flex;flex-wrap:wrap;justify-content:flex-end;gap:var(--app-space-2)}
.library-actions :deep(.t-button + .t-button){margin-left:0}
@media(max-width:560px){
  :global(.t-dialog.bank-library-editor){padding:var(--app-space-5) var(--app-space-4)}
  .library-actions :deep(.t-button){padding-inline:var(--app-space-2);min-height:40px}
}
@media(max-width:355px){
  .library-actions :deep(.t-button){padding-inline:var(--app-space-1)}
}
</style>
