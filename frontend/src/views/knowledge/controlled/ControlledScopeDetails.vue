<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ControlledWorkspace } from '@/api/bankControlled'
import { useControlledLabels } from './labels'

const props=defineProps<{workspace:ControlledWorkspace; currentDepartment?:string; explainCatalog?:boolean}>()
const labels=useControlledLabels()
const { locale }=useI18n()
const formatter=computed(() => new Intl.DateTimeFormat(locale.value, {
  dateStyle:'medium',timeStyle:'short',timeZone:'UTC',
}))
const grants=computed(() => {
  const w=props.workspace
  return [
    {allowed:w.can_read,title:labels.value.canCatalog,expiry:w.catalog_expires_at,expiryLabel:labels.value.catalogExpiry},
    {allowed:w.can_author,title:labels.value.author,expiry:w.author_expires_at,expiryLabel:labels.value.expiry},
    {allowed:w.can_review,title:labels.value.reviewer,expiry:w.review_expires_at,expiryLabel:labels.value.expiry},
  ].filter(grant => grant.allowed)
})
</script>

<template>
  <div class="controlled-scope-details">
    <dl v-if="currentDepartment||workspace.department?.name">
      <div v-if="currentDepartment">
        <dt>{{ labels.myDepartment }}</dt><dd>{{ currentDepartment }}</dd>
      </div>
      <div v-if="workspace.department?.name">
        <dt>{{ labels.ownerDepartment }}</dt><dd>{{ workspace.department.name }}</dd>
      </div>
    </dl>
    <div class="controlled-scope-details__badges" role="group" :aria-label="labels.grantedActions">
      <span v-for="grant in grants" :key="grant.title" class="controlled-scope-details__grant">
        <t-tag theme="primary" variant="light">{{ grant.title }}</t-tag>
        <small v-if="grant.expiry">{{ grant.expiryLabel }}：
          <time :datetime="grant.expiry">{{ formatter.format(new Date(grant.expiry)) }} UTC</time>
        </small>
      </span>
      <t-tag v-if="workspace.cross_department" theme="default" variant="light">{{ labels.crossDepartment }}</t-tag>
    </div>
    <small v-if="explainCatalog&&workspace.can_read">{{ labels.catalogReadNote }}</small>
  </div>
</template>

<style scoped>
.controlled-scope-details { display:grid; gap:var(--app-space-2); min-width:0; overflow-wrap:anywhere; }
.controlled-scope-details dl,.controlled-scope-details dl > div,.controlled-scope-details__badges {
  display:flex; align-items:baseline; flex-wrap:wrap; gap:var(--app-space-1) var(--app-space-3); margin:0;
}
.controlled-scope-details dt,.controlled-scope-details small { color:var(--td-text-color-secondary); }
.controlled-scope-details dd { margin:0; color:var(--td-text-color-primary); font-weight:500; }
.controlled-scope-details__grant { display:flex; flex-wrap:wrap; align-items:baseline; gap:var(--app-space-1); }
</style>
