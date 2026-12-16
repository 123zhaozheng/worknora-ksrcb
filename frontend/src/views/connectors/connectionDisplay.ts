import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'
import type { Connection } from '@/api/personalConnector'

type DisplayStatus = '有效' | '已过期' | '已撤销'
type DisplayRow = { connection: Connection; inactive: boolean; status: DisplayStatus }
const expiresAtOf = (connection: Connection) => new Date(connection.expires_at).getTime()

// This clock describes the list UI only. The server still owns authorization.
export function useConnectionDisplay(connections: Readonly<Ref<readonly Connection[]>>, clock = () => Date.now()) {
  const displayedAt = ref(clock())
  let timer: ReturnType<typeof setTimeout> | undefined

  const sections = computed(() => {
    const active: DisplayRow[] = []
    const history: DisplayRow[] = []
    const now = displayedAt.value
    for (const connection of connections.value) {
      const revoked = !!connection.revoked_at
      const expired = expiresAtOf(connection) <= now
      const row: DisplayRow = {
        connection,
        inactive: revoked || expired,
        status: revoked ? '已撤销' : expired ? '已过期' : '有效',
      }
      if (row.inactive) history.push(row)
      else active.push(row)
    }
    return [
      { key: 'active', title: '有效连接', items: active },
      { key: 'history', title: '历史连接', items: history },
    ].filter(section => section.items.length)
  })

  function syncDisplayClock() {
    clearTimeout(timer)
    timer = undefined
    const now = displayedAt.value = clock()
    let next = Infinity
    for (const connection of connections.value) {
      if (connection.revoked_at) continue
      const expiresAt = expiresAtOf(connection)
      if (expiresAt > now && expiresAt < next) next = expiresAt
    }
    // One callback per next deadline. Keep long delays within the JS timer limit.
    if (Number.isFinite(next)) timer = setTimeout(syncDisplayClock, Math.min(next - now, 2_147_483_647))
  }
  function syncWhenVisible() {
    if (document.visibilityState === 'visible') syncDisplayClock()
  }

  watch(connections, syncDisplayClock, { immediate: true, flush: 'sync' })
  if (typeof document !== 'undefined') document.addEventListener('visibilitychange', syncWhenVisible)
  if (typeof window !== 'undefined') window.addEventListener('focus', syncDisplayClock)
  onScopeDispose(() => {
    clearTimeout(timer)
    if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', syncWhenVisible)
    if (typeof window !== 'undefined') window.removeEventListener('focus', syncDisplayClock)
  })
  return { sections }
}
