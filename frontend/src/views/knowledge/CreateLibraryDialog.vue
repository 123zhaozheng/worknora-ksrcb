<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { restoreDialogFocus } from '@/composables/useCompactViewport'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { get } from '@/utils/request'
import { bankSpace, useBankMe } from '@/api/bankSpace'
import { createKnowledgeBase } from '@/api/knowledge-base'
import { useLibraryModels } from './bankLibraryModels'
import LibraryModelSummary from './LibraryModelSummary.vue'
import DocumentOptions from './DocumentOptions.vue'
import { POLICY_FEATURES, policyPresets, policySummary } from './documentPolicy'

const props = defineProps<{ department?: boolean; initialType?: 'document' | 'faq' }>()
const emit = defineEmits<{ close: []; success: [id:string] }>()
const auth = useAuthStore()
const isAdmin = computed(() => !!auth.isSystemAdmin)
const router = useRouter()
const modelSettingsRoute = { name: 'settings', query: { section: 'models' } }
const modelSettingsHref = computed(() => router.resolve(modelSettingsRoute).href)
const models = useLibraryModels(get)
const { me, ensure, refresh } = useBankMe()
if (props.department) {
  if (me.value && me.value.user_id !== auth.currentUserId) void refresh()
  else void ensure()
}
const departments = computed(() => me.value && me.value.user_id === auth.currentUserId ? me.value.administered_departments : [])
const departmentId = ref('')
watch(departments, list => {
  if (!list.some(d => d.id === departmentId.value))
    departmentId.value = (list.find(d => d.id === me.value?.department?.id) ?? list[0])?.id ?? ''
}, { immediate: true })
const name = ref(''), description = ref(''), showDescription = ref(false), kind = ref(props.initialType ?? 'document')
const policy = ref(0), draft = ref(0), advanced = ref(false), error = ref(''), saving = ref(false)
const more = ref<HTMLButtonElement>()
const dialogOpen = ref(false)
const nameInput = ref<HTMLInputElement>()
const errorMessage = ref<HTMLElement>()
const backButton = ref<HTMLButtonElement>()
const opener = document.activeElement === document.body ? null : document.activeElement as HTMLElement | null
let closed = false
watch(() => props.department ? departmentId.value : undefined, id => {
  if (closed) return
  error.value = ''
  if (id === '') models.reset()
  else void models.load(id ? { department_id: id } : 'personal')
}, { immediate: true, flush: 'sync' })
const canCreate = computed(() => !!name.value.trim() && !saving.value && (!props.department || !!departmentId.value) &&
  !!models.usage && !models.loading && !models.blocked)
const modelSetupRequired = computed(() => !advanced.value && isAdmin.value &&
  !!models.usage && !models.loading && !models.failed && !!models.blocked)
// TDesign registers its Escape handler and locks page scrolling on the open transition.
onMounted(() => { dialogOpen.value = true })
watch(advanced, active => {
  if (active) backButton.value?.focus()
}, { flush: 'post' })
watch(error, message => {
  if (message) errorMessage.value?.scrollIntoView({ block: 'nearest' })
}, { flush: 'post' })
const options = [
  { value: 'document', label: '文档库', icon: 'file-copy', help: '上传文件、整理资料' },
  { value: 'faq', label: '常见问答库', icon: 'chat-bubble-help', help: '维护标准问题和答案' },
] as const
const applied = computed(() => kind.value === 'document' ? policy.value : 0)
const presetSummary = computed(() => {
  const preset = policyPresets.find(item => item.value === (applied.value & POLICY_FEATURES))
  return [preset?.label, policySummary(applied.value).scope].filter(Boolean).join(' · ')
})
function back(apply = false) {
  if (apply) policy.value = draft.value
  advanced.value = false
  nextTick(() => more.value?.focus())
}
function dismiss() {
  if (closed) return
  closed = true
  models.reset()
  emit('close')
}
function close() {
  if (saving.value) return
  if (advanced.value) back()
  else {
    dialogOpen.value = false
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) finishClose()
  }
}
// The owner unmounts on close; allow the paper to leave before returning focus.
function finishClose(event?: AnimationEvent) {
  if (closed || dialogOpen.value || (event && event.animationName !== 'create-lib-out')) return
  dismiss()
  nextTick(() => restoreDialogFocus(opener, document.querySelector<HTMLElement>('.context-create .create-btn')))
}
watch([() => auth.currentUserId, () => auth.effectiveTenantId], dismiss, { flush: 'sync' })
onBeforeUnmount(() => { closed = true })
async function submit() {
  if (advanced.value) { back(true); return }
  if (!canCreate.value || closed) return
  saving.value = true
  error.value = ''
  const fields = { name: name.value.trim(), description: description.value.trim(), document_policy: applied.value }
  const department = departmentId.value
  try {
    const usage = await models.refresh(true)
    if (!usage || usage !== models.usage || closed) return
    let id: string
    if (props.department) {
      const reply = await bankSpace.createDepartmentLibrary({ ...fields, department_id: department })
      id = reply.kb_id
    } else {
      const reply = await createKnowledgeBase({ ...fields, type: kind.value,
        embedding_model_id: usage.embedding.id, summary_model_id: usage.text.id })
      if (!reply.success || !reply.data?.id) throw new Error('创建未完成，请刷新列表后重试。')
      id = reply.data.id
    }
    if (id && !closed && (!props.department || department === departmentId.value)) emit('success', id)
  } catch (e: any) {
    if (!closed && (!props.department || department === departmentId.value)) {
      error.value = e?.error?.message || e?.message || '创建未完成，请刷新列表后重试。'
    }
  } finally { saving.value = false }
}
</script>

<template>
  <t-dialog attach="body" placement="center" :visible="dialogOpen" @opened="nameInput?.focus()" dialog-class-name="create-lib" width="min(560px, calc(100vw - 24px))" class="create-lib-wrap" :close-on-overlay-click="false"
    :close-btn="!advanced && !saving" :close-on-esc-keydown="!saving" @close="close" @animationend="finishClose" @closed="finishClose">
    <template #header>
      <div class="create-head">
        <button v-if="advanced" ref="backButton" type="button" aria-label="返回" class="create-back" @click="back()"><KxzIcon name="arrow-left" size="19px"/></button>
        <div class="create-heading">
          <h2>{{ advanced ? '入库预设' : '新建知识库' }}</h2>
          <div v-if="advanced" class="create-sub create-sub--name" :title="name.trim()">{{ name.trim() || '文档库' }}</div>
          <div v-else-if="department" class="create-sub">
            <KxzIcon name="building" size="14px" />
            <select v-if="departments.length > 1" v-model="departmentId" aria-label="所属部门" :disabled="saving">
              <option v-for="d in departments" :key="d.id" :value="d.id">{{ d.name }}</option>
            </select>
            <span v-else>{{ departments[0]?.name || '部门空间' }}</span> · 按部门默认权限共享
          </div>
          <div v-else class="create-sub"><KxzIcon name="lock-on" size="14px" />个人空间 · 仅自己可见</div>
        </div>
      </div>
    </template>
    <div v-if="advanced" class="create-field create-advanced">
      <DocumentOptions v-model="draft" presets-only />
      <p class="create-sub">建库后可在「文档管理 → 管理设置」中调整单项规则和其他治理设置。</p>
    </div>
    <form v-else class="create-body app-enter" @submit.prevent="submit">
      <div class="create-field">
        <div class="create-label">
          <label for="bank-library-name">知识库名称</label>
          <button type="button" class="desc-btn" :aria-expanded="showDescription" @click="showDescription = !showDescription">
            <KxzIcon :name="showDescription ? 'chevron-up' : 'add'" size="14px"/>
            {{ showDescription ? '收起简介' : description ? '编辑简介' : '添加简介' }}
          </button>
        </div>
        <input id="bank-library-name" ref="nameInput" v-model="name" class="create-input" required :maxlength="department ? 80 : 50"
          :disabled="saving" :placeholder="kind === 'faq' ? '例如，网点服务常见问答' : '例如，零售信贷业务手册'" />
        <textarea v-if="showDescription" v-model="description" rows="2" class="create-input" aria-label="简介" maxlength="200"
          placeholder="简单介绍收录的资料和适用场景（选填）" :disabled="saving" />
      </div>
      <div v-if="!department" class="create-field">
        <span class="create-label">内容类型</span>
        <div class="create-types" role="group" aria-label="内容类型">
          <button v-for="opt in options" :key="opt.value" type="button" :disabled="saving" :aria-pressed="kind===opt.value" @click="kind=opt.value">
            <KxzIcon :name="opt.icon" size="20px"/><span>{{ opt.label }}<small>{{ opt.help }}</small></span><i aria-hidden="true" />
          </button>
        </div>
      </div>
      <button v-if="kind==='document'" ref="more" class="create-more" type="button" :disabled="saving" @click="draft=policy;advanced=true">
        <KxzIcon name="control-platform" size="18px"/><span>入库预设</span><small>{{ presetSummary }}</small><KxzIcon name="chevron-right" size="16px"/>
      </button>
      <span v-else class="create-sub">创建后可逐条添加或批量导入问答。</span>
      <LibraryModelSummary v-if="!department || departmentId" :models="models" :is-admin="isAdmin" title="预计使用的模型" :disabled="saving" />
      <p v-if="error" ref="errorMessage" class="create-error" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <t-button theme="default" variant="outline" :disabled="saving" @click="close">取消</t-button>
      <t-button v-if="modelSetupRequired" theme="primary" :href="modelSettingsHref" target="_blank"
        rel="noopener" aria-label="去配置模型（在新标签页打开）">
        去配置模型
        <template #suffix><KxzIcon name="jump" size="14px" /></template>
      </t-button>
      <t-button v-else theme="primary" :loading="saving" :disabled="!advanced && !canCreate" @click="submit">
        {{ advanced ? '应用设置' : '创建知识库' }}
      </t-button>
    </template>
  </t-dialog>
</template>

<style>
@keyframes create-lib-in{from{opacity:0;transform:translateY(8px) scale(.99)}to{opacity:1;transform:none}}
@keyframes create-lib-out{to{opacity:0;transform:translateY(8px) scale(.99)}}
.create-lib-wrap.t-dialog-zoom__vue-enter-active .t-dialog.create-lib{animation:create-lib-in var(--app-motion-slow) var(--kx-ease) both}
.create-lib-wrap.t-dialog-zoom__vue-leave-active .t-dialog.create-lib{animation:create-lib-out var(--app-motion-instant) var(--kx-ease) both}
.create-lib-wrap.t-dialog-zoom__vue-leave-active .t-dialog__mask{animation-duration:var(--app-motion-instant)}
@media(prefers-reduced-motion:reduce){
  .t-dialog__ctx.create-lib-wrap:is(.t-dialog-zoom__vue-enter-active,.t-dialog-zoom__vue-leave-active) :is(.t-dialog.create-lib,.t-dialog__mask){animation:none}
}
.t-dialog.create-lib{
  --lib-pad:24px;
  display:flex;flex-direction:column;height:auto;max-height:calc(100vh - 48px);box-sizing:border-box;
  padding:0;overflow:hidden;border:1px solid var(--app-line);border-radius:var(--app-radius-overlay);
  box-shadow:var(--kx-shadow);color:var(--app-ink);background:var(--app-surface);
}
.create-lib > :is(.t-dialog__header,.t-dialog__body,.t-dialog__footer) {
  min-width: 0;
  width: 100%;
  box-sizing: border-box;
}
.create-lib .t-dialog__header{padding:24px var(--lib-pad) 20px;align-items:flex-start;border-bottom:1px solid var(--kx-line)}
.create-lib .t-dialog__header .t-dialog__close{
  flex:none;box-sizing:border-box;justify-content:center;width:36px;height:36px;padding:0;
  margin-block-start:-4px;font-size:var(--app-text-dialog);border-radius:var(--app-radius-lg);
  transition:background-color var(--app-motion-instant) var(--kx-ease)
}
.create-lib .t-dialog__header,.create-lib .t-dialog__footer{flex:none;box-sizing:border-box}
.create-lib .t-dialog__body{min-height:0;overflow:auto;overscroll-behavior:contain;padding:20px var(--lib-pad);color:var(--kx-ink)}
.create-lib .t-dialog__footer{display:flex;justify-content:flex-end;gap:12px;padding:16px var(--lib-pad);border-top:1px solid var(--kx-line)}
.create-lib .t-dialog__footer .t-button{margin:0;height:36px;padding-inline:12px;border-radius:var(--app-radius-lg)}
.create-lib .t-dialog__footer .t-button--theme-primary{padding-inline:16px;min-width:100px}
@media(max-width:720px),(pointer:coarse){
  .t-dialog.create-lib{--lib-pad:16px}
  .create-lib .t-dialog__footer .t-button{min-height:44px}
}
</style>
<style scoped>
.create-head,.create-label,.create-types button,.desc-btn,.create-more{display:flex;align-items:center;gap:var(--app-space-3)}
.create-head,.create-heading{min-width:0}
.create-head h2{margin:0;font:600 var(--app-text-2xl)/28px var(--kx-font)}
.create-sub,.create-body small,.desc-btn{font-size:var(--app-text-sm);line-height:20px;color:var(--app-ink-2);font-weight:400}
.create-sub:not(.create-sub--name){display:flex;align-items:center;gap:6px;flex-wrap:wrap}
.create-sub{margin-top:var(--app-space-1);overflow-wrap:anywhere}
.create-sub--name{white-space:nowrap;text-overflow:ellipsis;overflow:hidden}
.create-sub select{height:32px;max-width:min(100%,240px);color:var(--kx-ink);background:var(--kx-paper);border:1px solid var(--kx-edge);border-radius:var(--app-radius-lg);padding-inline:8px}
.create-back{display:grid;place-items:center;width:36px;height:36px;cursor:pointer;border:1px solid var(--app-line);color:var(--app-ink);background:var(--app-bg);border-radius:var(--app-radius-pill)}
.create-body,.create-field{display:grid;grid-template-columns:minmax(0,1fr);gap:16px;font:400 var(--app-text-base)/22px var(--kx-font)}
.create-field{gap:var(--app-space-2)}
.create-label{justify-content:space-between;font-weight:500}
.create-body button{box-sizing:border-box;cursor:pointer;border:0;font-family:inherit;transition:background-color var(--app-motion-fast),border-color var(--app-motion-fast)}
.desc-btn{gap:var(--app-space-1);padding:0;background:transparent}
.desc-btn:hover{color:var(--app-ink)}
.create-input{width:100%;min-width:0;box-sizing:border-box;border:1px solid var(--app-line-strong);border-radius:var(--app-radius-lg);font:inherit;height:40px;padding:8px 12px;color:var(--app-ink);background:var(--app-surface);resize:vertical}
textarea.create-input{min-height:68px}
@media(prefers-reduced-motion:no-preference){
  textarea.create-input{animation:create-desc var(--app-motion-base) var(--kx-ease)}
  .create-advanced{animation:create-advanced var(--app-motion-base) var(--kx-ease)}
}
@keyframes create-desc{from{opacity:0;transform:translateY(-4px)}}
@keyframes create-advanced{from{opacity:0;transform:translateX(8px)}}
.create-input::placeholder{color:var(--app-ink-2)}
.create-types{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--app-space-3)}
.create-types button,.create-more{font-size:inherit;font-weight:500;text-align:left;gap:10px;line-height:22px;color:inherit;border-radius:var(--app-radius-lg);padding:12px}
.create-types button{align-items:flex-start;background:var(--app-surface);border:1px solid var(--app-line-strong)}
.create-types button[aria-pressed=true]{border-color:var(--kx-jade);background:var(--kx-on)}
.create-types i{border-radius:50%;display:block;box-sizing:border-box;border:1px solid var(--app-line-strong);width:16px;height:16px;margin:3px 0 0 auto;flex:none}
.create-types button[aria-pressed=true] i{border:5px solid var(--kx-jade)}
.create-types small{display:block;margin-top:var(--app-space-1)}
.create-types .t-icon{margin-top:2px;flex:none}
.create-body .create-more{background:var(--kx-paper);border:1px solid var(--kx-line);padding-block:8px;min-height:44px}
.create-more small{margin-left:auto}
.create-more:hover,.create-types button:hover,.create-back:hover{background:var(--app-selected)}
.create-error{margin:0;color:var(--kx-bad);font:400 var(--app-text-sm)/20px var(--kx-font)}
@media(max-width:720px){.create-types{grid-template-columns:1fr}}

@media(max-width:510px){
  .create-input{font-size:var(--app-text-xl)}
  .create-types{gap:var(--app-space-2)}
  .create-types button{gap:6px;padding:var(--app-space-3) var(--app-space-2);font-size:var(--app-text-md)}
  .create-more{display:grid;grid-template-columns:auto 1fr auto;row-gap:2px}
  .create-more small{grid-area:2/2;margin:0}
  .create-more .t-icon:last-child{grid-area:1/3/3/4}
  .desc-btn{min-height:36px}
}
@media(max-width:355px){.create-types .t-icon{display:none}}
</style>
