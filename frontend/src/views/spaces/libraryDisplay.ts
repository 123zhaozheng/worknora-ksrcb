// Display helpers shared by the home, space and plaza pages.
import type { LibrarySummary } from '@/api/bankSpace'

type T = (key: string, values?: Record<string, unknown>) => string
export type ShareTone = 'idle' | 'ok' | 'pending' | 'danger'

export function visibleLibrary(lib: Pick<LibrarySummary, 'name'>) {
  return !/^x{4,}$/i.test(lib.name.trim())
}

/** The single most relevant share state of a library, strongest first. */
export function shareStateOf(lib: Pick<LibrarySummary, 'share_state'>, t: T): { tone: ShareTone; label: string } {
  const s = lib.share_state
  if (s?.plaza === 'published') return { tone: 'ok', label: t('bankSpace.shareState.plazaPublished') }
  if (s?.plaza === 'pending') return { tone: 'pending', label: t('bankSpace.shareState.plazaPending') }
  if (s?.department === 'shared') return { tone: 'ok', label: t('bankSpace.shareState.departmentShared') }
  if (s?.department === 'pending') return { tone: 'pending', label: t('bankSpace.shareState.departmentPending') }
  if ((s?.grant_count ?? 0) > 0) return { tone: 'ok', label: t('bankSpace.shareState.granted', { count: s.grant_count }) }
  return { tone: 'idle', label: t('bankSpace.shareState.private') }
}

/** Relative time for the last day/week, a calendar date otherwise. */
export function formatUpdated(iso: string | undefined | null, t: T, now = Date.now()): string {
  if (!iso) return ''
  const at = new Date(iso)
  const ms = at.getTime()
  if (Number.isNaN(ms)) return ''
  const diff = Math.max(0, now - ms)
  const min = Math.floor(diff / 60000)
  if (min < 1) return t('bankHome.time.justNow')
  if (min < 60) return t('bankHome.time.minutes', { n: min })
  const hours = Math.floor(min / 60)
  if (hours < 24) return t('bankHome.time.hours', { n: hours })
  const days = Math.floor(hours / 24)
  if (days < 7) return t('bankHome.time.days', { n: days })
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())}`
}

/** Owner line for a row: department libraries name the department, personal ones the person. */
export function ownerOf(lib: Pick<LibrarySummary, 'owner' | 'space'>): string {
  const o = lib.owner
  if (!o) return ''
  if (o.department_name && o.name && o.department_name !== o.name) return `${o.name} · ${o.department_name}`
  return o.name || o.department_name || ''
}
