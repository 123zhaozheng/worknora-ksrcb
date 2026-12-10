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
    {allowed:w.can_read,icon:'browse',title:labels.value.canCatalog,expiry:w.catalog_expires_at,expiryLabel:labels.value.catalogExpiry},
    {allowed:w.can_author,icon:'edit',title:labels.value.author,expiry:w.author_expires_at,expiryLabel:labels.value.expiry},
    {allowed:w.can_review,icon:'check-rectangle',title:labels.value.reviewer,expiry:w.review_expires_at,expiryLabel:labels.value.expiry},
  ].filter(grant => grant.allowed)
})
</script>

<template>
  <div class="controlled-scope-details">
    <span v-if="workspace.department?.name" class="chip" :title="labels.ownerDepartment">
      <t-icon name="usergroup" size="14px" aria-hidden="true" /><span class="sr-only">{{ labels.ownerDepartment }}：</span>{{ workspace.department.name }}
    </span>
    <span v-if="currentDepartment && currentDepartment!==workspace.department?.name" class="chip chip--muted" :title="labels.myDepartment">
      <t-icon name="user" size="14px" aria-hidden="true" /><span class="sr-only">{{ labels.myDepartment }}：</span>{{ currentDepartment }}
    </span>
    <span class="controlled-scope-details__badges" role="group" :aria-label="labels.grantedActions">
      <span v-for="grant in grants" :key="grant.title" class="chip chip--grant" role="img"
        :aria-label="grant.title + (grant.expiry ? '，' + grant.expiryLabel + ' ' + formatter.format(new Date(grant.expiry)) + ' UTC' : '')"
        :title="grant.title + (grant.expiry ? ' · ' + grant.expiryLabel + ' ' + formatter.format(new Date(grant.expiry)) + ' UTC' : '')">
        <t-icon :name="grant.icon" size="14px" aria-hidden="true" /><t-icon v-if="grant.expiry" name="time" size="12px" aria-hidden="true" />
      </span>
      <span v-if="workspace.cross_department" class="chip chip--muted" role="img" :aria-label="labels.crossDepartment" :title="labels.crossDepartment">
        <t-icon name="swap" size="14px" aria-hidden="true" />
      </span>
    </span>
    <span v-if="explainCatalog&&workspace.can_read" class="chip chip--ghost" role="img" :aria-label="labels.catalogReadNote" :title="labels.catalogReadNote">
      <t-icon name="info-circle" size="14px" aria-hidden="true" />
    </span>
  </div>
</template>

<style scoped>
.controlled-scope-details { display:flex; align-items:center; flex-wrap:wrap; gap:var(--app-space-2); min-width:0; }
.controlled-scope-details__badges { display:inline-flex; align-items:center; gap:var(--app-space-1); }
.chip { display:inline-flex; align-items:center; gap:var(--app-space-1); height:24px; padding:0 var(--app-space-2); box-sizing:border-box;
  border-radius:var(--app-radius-pill); background:var(--library-shelf, var(--td-bg-color-secondarycontainer)); color:var(--library-ink, var(--td-text-color-primary));
  font-size:var(--app-text-sm); white-space:nowrap; }
.chip--grant { width:28px; padding:0; justify-content:center; background:var(--library-active, var(--td-brand-color-light)); color:var(--library-on-active, var(--td-brand-color)); }
.chip--grant:has(.t-icon + .t-icon) { width:auto; padding:0 var(--app-space-2); }
.chip--muted { color:var(--td-text-color-secondary); }
.chip--ghost { width:24px; padding:0; justify-content:center; background:transparent; color:var(--td-text-color-placeholder); }
.sr-only { position:absolute; width:1px; height:1px; overflow:hidden; clip:rect(0 0 0 0); white-space:nowrap; }
</style>
