<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { bankGovernance, governanceSaved, type Governance, type LibraryGovernance } from '@/api/bankGovernance'
import DocumentOptions from './DocumentOptions.vue'
import { governanceErrors, policySummary } from './documentPolicy'

const props = defineProps<{ kbId: string }>()
const emit = defineEmits<{ saved: [kbId: string] }>()
const original = shallowRef<LibraryGovernance>()
const settings = ref<Governance>()
const policy = ref(0), scan = ref(false), saving = ref(false)
const error = ref(''), conflict = ref(false), attempted = ref(false)
const panel = ref<HTMLElement>()
const ready = computed(() => !!original.value)
const dirty = computed(() => !!original.value && (scan.value || policy.value !== original.value.policy ||
  JSON.stringify(settings.value) !== JSON.stringify(original.value.governance)))
const canSave = computed(() => dirty.value && !saving.value && !conflict.value)
const errors = computed(() => settings.value && governanceErrors(settings.value))
const groups = [
  { key: 'policy', title: '入库规则', icon: 'file-setting', help: '有效期、版本管理和入库复核' },
  { key: 'classification', title: '密级管理', icon: 'tag', help: '按行内密级标注文档' },
  { key: 'sensitive', title: '敏感信息提示', icon: 'file-search', help: '管理者和编辑查看时按需检测' },
  { key: 'review', title: '复核提醒', icon: 'calendar', help: '设置责任人和复核周期' },
  { key: 'output', title: '输出限制', icon: 'secured', help: '下载、预览、打印和水印' },
] as const
const summary = computed(() => policySummary(policy.value))
let request: AbortController | undefined

async function load() {
  request?.abort()
  const call = request = new AbortController()
  original.value = settings.value = undefined
  error.value = ''
  saving.value = scan.value = conflict.value = attempted.value = false
  try {
    const data = await bankGovernance.get(props.kbId, call.signal)
    if (call.signal.aborted) return
    policy.value = data.policy
    settings.value = { ...data.governance }
    original.value = data
  } catch (reason: any) {
    if (!call.signal.aborted) error.value = reason?.message || '无法读取文档治理设置，请重试。'
  }
}
watch(() => props.kbId, load, { immediate: true, flush: 'sync' })
onBeforeUnmount(() => request?.abort())
watch(policy, value => { if (!value) scan.value = false }, { flush: 'sync' })

async function showError() {
  await nextTick()
  const alert = panel.value?.querySelector<HTMLElement>('[role="alert"]')
  const group = alert?.closest('details')
  if (group) group.open = true
  alert?.scrollIntoView({ block: 'nearest' })
}

async function save() {
  const current = original.value, draft = settings.value, call = request
  if (!canSave.value || !current || !draft || !call || call.signal.aborted) return
  attempted.value = true
  error.value = ''
  const issues = governanceErrors(draft)
  if (Object.values(issues).some(Boolean)) return showError()
  const governance = { ...draft, review_owner: draft.review_owner.trim(), revision: current.governance.revision }
  if (!draft.review) {
    const inactive = governanceErrors({ ...draft, review: true })
    if (inactive.owner) governance.review_owner = current.governance.review_owner
    if (inactive.days) governance.review_days = current.governance.review_days
  }
  const kbId = props.kbId
  saving.value = true
  try {
    const { queued } = await bankGovernance.changePolicy(kbId, {
      policy: policy.value, expected: current.policy, scan: !!policy.value && scan.value, governance,
    })
    if (call.signal.aborted) return
    original.value = undefined
    governanceSaved.value = { kbId, queued }
    MessagePlugin.success(queued ? `已保存，${queued} 份存量文件待确认` : '文档治理设置已保存')
    emit('saved', kbId)
    await nextTick()
    if (!call.signal.aborted) await load()
  } catch (reason: any) {
    if (call.signal.aborted) return
    conflict.value = (reason?.$httpStatus ?? reason?.status) === 409
    error.value = conflict.value ? '设置已被其他人修改。请重新加载并核对后再保存。'
      : reason?.error?.message || reason?.message || '文档治理设置保存失败，请重试。'
    await showError()
  } finally {
    if (!call.signal.aborted) saving.value = false
  }
}

defineExpose({ ready, dirty, saving, canSave, save })
</script>

<template>
  <section ref="panel" class="governance" :aria-label="ready ? '文档治理' : undefined">
    <p v-if="ready" class="intro">本库在各空间共用以下设置。关闭提醒或输出限制会保留已填配置。</p>
    <div v-if="settings && original" class="groups" :inert="saving" :aria-busy="saving">
      <details v-for="group in groups" :key="group.key">
        <summary>
          <KxzIcon :name="group.icon" size="19px" aria-hidden="true" />
          <span class="title">{{ group.title }}<small>{{ group.help }}</small></span>
          <span v-if="group.key === 'policy'" class="state" :class="{ active: policy }">
            {{ summary.label }}<span v-if="summary.scope" class="scope">{{ summary.scope }}</span>
          </span>
          <span v-else class="state" :class="{ active: settings[group.key] }">{{ settings[group.key] ? '已开启' : '未开启' }}</span>
          <KxzIcon name="chevron-down" class="chevron" aria-hidden="true" />
        </summary>
        <div class="body">
          <template v-if="group.key === 'policy'">
            <DocumentOptions v-model="policy" />
            <p>日期按上海自然日计算。更改或关闭规则只影响后续入库。已受管文件保留原有规则、历史版本和待办，失效、废止或已被替代的文件不会恢复。</p>
            <template v-if="policy">
              <t-checkbox v-model="scan">同时扫描现有文件</t-checkbox>
              <p>扫描会将未受管文件加入待确认列表，确认前保留原可见范围。启用入库复核后，提交确认的文件需经另一人复核。</p>
            </template>
          </template>
          <template v-else>
            <div class="toggle">
              <span>开启{{ group.title }}</span>
              <t-switch v-model="settings[group.key]" :aria-label="group.title" />
            </div>
            <p v-if="group.key === 'classification'">密级从低到高依次为{{ original.labels.join('、') }}。新旧文档均可标注，未设置密级的文档显示“未标注”。密级仅作提示，不改变访问权限。关闭后隐藏密级，保留已有标注。</p>
            <template v-else-if="group.key === 'sensitive'">
              <p>管理者和编辑查看新旧文档时，系统仅检查已解析文本。关闭后停止检测。系统只显示疑似号码的类型和数量，不保存样本，不拦截上传。</p>
              <p>18 位身份证号需通过首位、出生日期和校验位检查，13 至 19 位银行卡号需通过 Luhn 校验。命中仅供核对，无法确认号码真伪。未命中仍可能有遗漏。</p>
            </template>
            <template v-else-if="group.key === 'review'">
              <p>新旧文档从最近确认日算起，未确认的从创建日算起。文档更新后需重新确认。文档已有责任人时优先沿用。逾期仅提醒，不影响入库复核和文档效期。关闭后停止提醒。</p>
              <div v-if="settings.review" class="fields">
                <label>责任人显示名
                  <input v-model="settings.review_owner" type="text" required placeholder="最多 64 个字符" :aria-invalid="attempted && !!errors?.owner" />
                  <span v-if="attempted && errors?.owner" class="error" role="alert">{{ errors.owner }}</span>
                </label>
                <label>复核周期（天）
                  <input :value="settings.review_days || ''" type="number" required min="1" max="3650" step="1" placeholder="1–3650"
                    :aria-invalid="attempted && !!errors?.days" @input="settings.review_days = Number(($event.target as HTMLInputElement).value)" />
                  <span v-if="attempted && errors?.days" class="error" role="alert">{{ errors.days }}</span>
                </label>
              </div>
            </template>
            <template v-else>
              <p>适用于全库新旧文档。关闭后恢复原下载和原件预览权限，有阅读权限的用户可打印当前阅读视图。原有授权水印和广场强制水印始终保留。</p>
              <div v-if="settings.output" class="checks">
                <div>
                  <t-checkbox v-model="settings.restrict_download">仅管理者可下载和预览原件</t-checkbox>
                  <p>其他读者仅可查看解析文本。编辑仍可编辑手写文稿。始终遵守原有下载权限。</p>
                </div>
                <div>
                  <t-checkbox v-model="settings.restrict_print">仅管理者可在应用内打印</t-checkbox>
                  <p>仅打印当前阅读视图，无法阻止系统打印或截屏。</p>
                </div>
                <div>
                  <t-checkbox v-model="settings.watermark">强制显示水印</t-checkbox>
                  <p>水印覆盖预览、问答和应用内打印，不修改下载的原件。</p>
                </div>
                <span v-if="attempted && errors?.output" class="error" role="alert">{{ errors.output }}</span>
              </div>
            </template>
          </template>
        </div>
      </details>
    </div>
    <p v-else-if="!error" role="status">正在读取设置…</p>
    <p v-if="error" class="error" role="alert">
      {{ error }}
      <t-button v-if="!settings || conflict" theme="default" variant="outline" size="small" @click="load">
        {{ conflict ? '放弃修改并重新加载' : '重试' }}
      </t-button>
    </p>
  </section>
</template>

<style scoped>
.governance{color:var(--app-ink);font-size:var(--app-text-base);container-type:inline-size}
p,small,.state,.error{display:block;margin:0;font-size:var(--app-text-sm);line-height:1.65;color:var(--app-ink-2);font-weight:400}
.intro{margin-bottom:var(--app-space-4)}
.groups{border:1px solid var(--app-line);border-radius:var(--app-radius-xl)}
details+details{border-top:1px solid var(--app-line)}
summary,.toggle{display:flex;align-items:center;gap:var(--app-space-3);justify-content:space-between}
summary{padding:var(--app-space-4);list-style:none;cursor:pointer}
summary::-webkit-details-marker{display:none}
summary:focus-visible,input:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:-2px}
summary:hover,.active{color:var(--td-brand-color)}
summary>.t-icon{flex:none}
.title{flex:1;font-weight:500;min-width:0}
.state{text-align:right}
.scope::before{content:' · '}
details[open] .chevron{transform:rotate(180deg)}
.body,.checks,.fields,.fields label{display:grid;gap:var(--app-space-3);min-width:0}
.body{padding:0 var(--app-space-4) var(--app-space-4);overflow-wrap:anywhere}
.checks p{padding-left:var(--app-space-6)}
.toggle{padding-top:var(--app-space-3);border-top:1px solid var(--app-line)}
.fields{grid-template-columns:3fr 2fr}
.fields label{align-content:start;gap:var(--app-space-1)}
input{min-width:0;width:100%;box-sizing:border-box;padding:var(--app-space-2);font:inherit;color:inherit;background:var(--app-surface);border:1px solid var(--app-line-strong);border-radius:var(--app-radius-md)}
.error{color:var(--app-status-danger)}
p.error{margin-top:var(--app-space-3)}
@container (max-width:440px){
  .fields{grid-template-columns:1fr}
  .scope{display:block}
  .scope::before{content:none}
  summary{padding:var(--app-space-3);gap:var(--app-space-2)}
  summary>.t-icon:first-child{display:none}
  .body{padding:0 var(--app-space-3) var(--app-space-3)}
}
</style>
