// Pure helpers shared by the share dialog, the access panel and the user-group
// page. Kept free of Vue so they can be unit-tested directly.
import { GRANT_LEVELS, atLeast, type AccessLevel, type GrantLevel, type ShareRequest } from '@/api/bankSpace'

export type PickedSubject = { type: 'user' | 'group'; id: string; name: string; detail?: string }
export type ShareMode = 'members' | 'department' | 'plaza'

export const subjectKey = (s: { type: string; id: string }) => `${s.type}:${s.id}`

/** Levels the current user may hand out: never above their own level; `manage` grants everything. */
export function grantableLevels(myLevel: AccessLevel | null | undefined): GrantLevel[] {
  return GRANT_LEVELS.filter(level => atLeast(myLevel, level))
}

export type LevelChoice = { level: GrantLevel; disabled: boolean; reason?: 'plaza' | 'mine' }

/**
 * The radio rows of the share dialog: edit is hidden for the plaza, levels
 * above the plaza ceiling or above the sharer's own level are disabled.
 */
export function levelChoices(mode: ShareMode, myLevel: AccessLevel | null | undefined, plazaMax: GrantLevel): LevelChoice[] {
  return GRANT_LEVELS
    .filter(level => !(mode === 'plaza' && level === 'edit'))
    .map(level => {
      if (!atLeast(myLevel, level)) return { level, disabled: true, reason: 'mine' as const }
      if (mode === 'plaza' && !atLeast(plazaMax, level)) return { level, disabled: true, reason: 'plaza' as const }
      return { level, disabled: false }
    })
}

/** Highest allowed level not above `wanted`, falling back to the lowest enabled one. */
export function clampLevel(wanted: GrantLevel, choices: LevelChoice[]): GrantLevel {
  const enabled = choices.filter(c => !c.disabled).map(c => c.level)
  if (enabled.includes(wanted)) return wanted
  const below = enabled.filter(level => atLeast(wanted, level))
  return below[below.length - 1] ?? enabled[0] ?? 'search_only'
}

export type RequestTone = 'idle' | 'ok' | 'pending' | 'danger'
export function requestTone(r: ShareRequest | null | undefined): RequestTone {
  if (!r) return 'idle'
  return r.status === 'pending' ? 'pending' : r.status === 'approved' ? 'ok' : r.status === 'rejected' ? 'danger' : 'idle'
}

/** Two-letter avatar text: last two CJK characters, or initials for latin names. */
export function initials(name: string | undefined | null): string {
  const n = (name || '').trim()
  if (!n) return '?'
  if (/[\u4e00-\u9fa5]/.test(n)) return n.length > 2 ? n.slice(-2) : n
  const parts = n.split(/[\s._@-]+/).filter(Boolean)
  return ((parts[0]?.[0] || '') + (parts[1]?.[0] || '')).toUpperCase() || n[0].toUpperCase()
}

export function shortTime(at?: string): string {
  if (!at) return ''
  const d = new Date(at)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function errorText(e: unknown): string {
  const anyE = e as { message?: string; response?: { data?: { message?: string } } } | null
  return anyE?.response?.data?.message || anyE?.message || ''
}

export function httpStatus(e: unknown): number | undefined {
  const anyE = e as { status?: number; $httpStatus?: number; response?: { status?: number } } | null
  const s = anyE?.response?.status ?? anyE?.$httpStatus ?? anyE?.status
  return typeof s === 'number' ? s : undefined
}
