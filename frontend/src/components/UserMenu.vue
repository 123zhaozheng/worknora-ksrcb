<script setup lang="ts">
function leavesMenu(e: FocusEvent) { const next = e.relatedTarget; return next instanceof Node && !box.value?.contains(next) }
import {computed,ref,useId,nextTick,onMounted,onUnmounted} from 'vue'
import {useRouter} from 'vue-router'
import {useAuthStore} from '@/stores/auth'
import {useUIStore} from '@/stores/ui'
import {logout} from '@/api/auth'
const auth=useAuthStore(),ui=useUIStore(),router=useRouter()
const name=computed(()=>auth.user?.username||auth.user?.email||'我的账户')
const open=ref(false), id=useId(), box=ref<HTMLElement>(), trigger=ref<HTMLButtonElement>(), first=ref<HTMLButtonElement>()
function toggle(){open.value=!open.value;if(open.value) void nextTick(()=>first.value?.focus())}
function close(restore=false){open.value=false;if(restore) void nextTick(()=>trigger.value?.focus())}
function outside(event:PointerEvent){if(event.target instanceof Node&&!box.value?.contains(event.target))close()}
function settings(){close();ui.openSettings('userprofile');void router.push({path:'/platform/settings',query:{section:'userprofile'}})}
async function signout(){close();try{await logout()}finally{auth.logout();await router.replace('/login')}}
onMounted(()=>{document.addEventListener('pointerdown',outside);void auth.ensureAuthMe()})
onUnmounted(()=>document.removeEventListener('pointerdown',outside))
</script>
<template><div ref="box" class="account" @keydown.esc.prevent.stop="close(true)" @focusout="(e:FocusEvent)=>{if(leavesMenu(e))close()}">
<button ref="trigger" type="button" data-guide="user-menu" class="identity" :aria-controls="open?id:undefined" :aria-expanded="open" @click="toggle"><span class="avatar">{{ name.slice(0,1) }}</span><strong>{{name}}</strong><t-icon name="chevron-up" /></button>
<div v-if="open" :id="id" class="actions">
<button ref="first" type="button" @click="settings"><t-icon name="user" />{{ $t('general.personalSettings') }}</button>
<button type="button" @click="signout"><t-icon name="logout" />{{ $t('auth.logout') }}</button>
</div></div></template>
<style scoped>.account{position:relative}.account button{display:flex;align-items:center;gap:var(--app-space-3);background:none;border:0;color:inherit;font:inherit;cursor:pointer;text-align:left;min-height:40px;padding:var(--app-space-1) var(--app-space-2);border-radius:var(--app-radius-sm);width:100%}.account button:hover,.account button:focus-visible{background:var(--library-active);color:var(--library-on-active)}.identity strong{flex:1;text-overflow:ellipsis;overflow:hidden;white-space:nowrap}.avatar{width:30px;height:30px;display:grid;place-items:center;background:var(--library-active);border-radius:7px;color:var(--library-on-active)}.actions{position:absolute;bottom:calc(100% + 5px);left:0;right:0;background:var(--library-paper,#fff);border:1px solid var(--library-line);box-shadow:0 6px 18px #10251c17;padding:var(--app-space-1);border-radius:var(--app-radius-md);z-index:4}</style>