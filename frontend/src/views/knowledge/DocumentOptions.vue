<script setup lang="ts">
import { ALL_FILES, DATES, features, POLICY_FEATURES, policyPresets } from './documentPolicy'
defineProps<{ presetsOnly?: boolean }>()
const policy = defineModel<number>({ required: true })
function preset(mask: number) {
  policy.value = mask ? (policy.value & ALL_FILES) | mask : 0
}
</script>

<template>
  <div class="policy-options">
    <div class="quick-picks" role="group" aria-label="入库预设">
      <t-button v-for="item in policyPresets"
        :key="item.value" :variant="(policy & POLICY_FEATURES) === item.value ? 'base' : 'outline'"
        :theme="(policy & POLICY_FEATURES) === item.value ? 'primary' : 'default'" :aria-pressed="(policy & POLICY_FEATURES) === item.value"
        @click="preset(item.value)">
        <template #icon><KxzIcon :name="item.icon" /></template>{{ item.label }}
      </t-button>
    </div>
    <p v-if="presetsOnly">时效资料仅开启有效期管理。制度规范同时开启有效期管理、版本管理和入库复核。</p>
    <div v-else class="feature-list">
      <div v-for="f in features" :key="f.bit" class="feature">
        <KxzIcon :name="f.icon" size="18px" />
        <div><strong>{{ f.label }}</strong><p>{{ f.help }}</p></div>
        <t-switch :aria-label="f.label" :value="!!(policy & f.bit)" @change="preset((policy & POLICY_FEATURES) ^ f.bit)" />
      </div>
    </div>
    <div v-if="policy || !presetsOnly" class="scope">
      <div v-if="policy" class="scope-row">
        <strong>适用范围</strong>
        <t-select aria-label="适用范围" :value="policy & ALL_FILES" :options="[{value:0,label:'按文档选择'}, {value:ALL_FILES,label:'全库统一'}]"
          @change="(v: any) => policy = (policy & POLICY_FEATURES) | Number(v)" />
      </div>
      <p>{{ !policy ? '入库规则均已关闭。可单独开启，也可选择上方预设。' : policy & ALL_FILES ? '每份新上传的文件都执行所选规则，适合专门的制度库。' : '上传时按需选择，普通资料照常入库。' }}</p>
    </div>
  </div>
</template>

<style scoped>
.policy-options{display:grid;gap:var(--app-space-4);color:var(--app-ink);font-size:var(--app-text-base)}
.quick-picks,.scope-row,.feature{display:flex;align-items:center;gap:var(--app-space-2)}
.quick-picks{flex-wrap:wrap}
.quick-picks>:last-child{margin-left:auto}
.feature{gap:var(--app-space-3);padding:var(--app-space-4) 0;border-bottom:1px solid var(--app-line)}
.feature:first-child{padding-top:0}
.feature:last-child{padding-bottom:0;border:none}
.feature>div{flex:1;min-width:0}
.feature>.t-icon{color:var(--app-ink-2);flex:none}
.feature :deep(.t-switch){flex:none}
strong{font-weight:500}
p{font-size:var(--app-text-sm);color:var(--app-ink-2);line-height:1.65;margin:var(--app-space-1) 0 0}
.scope{background:var(--app-hover);padding:var(--app-space-3) var(--app-space-4);border-radius:var(--app-radius-lg)}
.scope-row{justify-content:space-between;margin-bottom:var(--app-space-2)}
.scope-row :deep(.t-select__wrap){width:128px}
@media(max-width:440px){.quick-picks :deep(.t-button){padding:0 var(--app-space-2);font-size:var(--app-text-md);min-height:40px}.quick-picks :deep(.t-icon){display:none}.feature>.t-icon{display:none}.feature>div{font-size:var(--app-text-base)}}
@media(max-width:355px){.quick-picks :deep(.t-button){padding-inline:var(--app-space-1)}}
</style>
