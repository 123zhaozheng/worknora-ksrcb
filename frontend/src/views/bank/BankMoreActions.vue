<script setup lang="ts">
import {ref} from 'vue'
defineProps<{label:string}>()
const host=ref<HTMLDetailsElement|null>(null),trigger=ref<HTMLElement|null>(null)
function leave(e:FocusEvent){if(host.value?.open&&!host.value.contains(e.relatedTarget as Node|null))host.value.open=false}
function esc(){if(host.value?.open){host.value.open=false;trigger.value?.focus()}}
</script>
<template>
 <details class="bank-more" name="bank-unit-actions" ref="host" @keydown.esc.stop="esc" @focusout="leave">
   <summary class="bank-btn" :aria-label="label" ref="trigger" :data-bank-focus="label"><t-icon name="ellipsis" aria-hidden="true"/>更多</summary>
   <div class="bank-more-items"><slot/></div>
 </details>
</template>
