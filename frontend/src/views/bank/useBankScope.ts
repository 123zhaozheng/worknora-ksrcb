import { nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { issue } from '@/api/bankDirectory'

// Read receipts are scoped to the signed-in account and active tenant. Never keep
// old names or affordances when either changes, or re-run a possibly successful write.
export function useBankScope<T>(read:(signal:AbortSignal)=>Promise<T>, reset:()=>void=()=>{}) {
  const auth=useAuthStore(), data=shallowRef<T|null>(null), loading=ref(false), saving=ref(false)
  const problem=ref(''), receipt=ref('')
  let readCall:AbortController|undefined, writeCall:AbortController|undefined
  function flush(){readCall?.abort();writeCall?.abort();data.value=null;loading.value=false;saving.value=false;receipt.value='';problem.value='';reset()}
  async function reload(silent=false) {
    readCall?.abort();const call=readCall=new AbortController();data.value=null
    if(!auth.currentUserId||!auth.effectiveTenantId) return
    if(!silent){problem.value='';receipt.value='';reset()}
    loading.value=true
    try {const reply=await read(call.signal);if(!call.signal.aborted)data.value=reply}
    catch(e){if(!call.signal.aborted){problem.value=issue(e).message;reset()}}
    finally{if(!call.signal.aborted)loading.value=false}
  }
  async function change(fn:(s:AbortSignal)=>Promise<unknown>, success:string) {
    if(saving.value||loading.value||!data.value)return
    const call=writeCall=new AbortController();saving.value=true;problem.value='';receipt.value=''
    try {
      await fn(call.signal);if(call.signal.aborted)return
      reset();await reload(true);if(!call.signal.aborted&&data.value)receipt.value=success
    }catch(e){
      if(!call.signal.aborted){
        const p=issue(e);problem.value=p.message
        if(p.status===403||p.status===404||p.status===409){reset();await reload(true)}
      }
    }finally{if(!call.signal.aborted)saving.value=false}
  }
  watch([()=>auth.currentUserId,()=>auth.effectiveTenantId],()=>{flush();void reload()},{immediate:true,flush:'sync'})
  onBeforeUnmount(flush)
  return {data,loading,saving,receipt,problem,reload,change}
}
export function useFormFocus(){
  const heading=ref<HTMLElement|null>(null);let trigger:HTMLElement|null=null,key=''
  function open(e:Event){trigger=e.currentTarget as HTMLElement;key=trigger.closest('details')?.querySelector<HTMLElement>('summary')?.dataset.bankFocus||trigger.dataset.bankFocus||'';void nextTick(()=>heading.value?.focus())}
  function restore(){const old=trigger;trigger=null;void nextTick(()=>{const replacement=key?document.querySelector<HTMLElement>('[data-bank-focus="'+CSS.escape(key)+'"]'):null;const visibleOld=old?.isConnected&&old.getClientRects().length?old:null;(visibleOld||replacement||document.querySelector<HTMLElement>('.bank-panel h1[tabindex="-1"]'))?.focus()})}
  return {heading,open,restore}
}
