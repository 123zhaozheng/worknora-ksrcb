// Formatting helpers shared by the approval center and the public registration status page.
import type { ApprovalKind, RequestStatus, TimelineStep } from '@/api/bankSpace'

type T = (key: string, values?: Record<string, unknown>) => string
const pad = (n: number) => String(n).padStart(2, '0')

export function formatDateTime(iso?: string | null): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

/** 刚刚 / N 分钟前 / N 小时前 / 昨天 / N 天前 / MM-DD (or YYYY-MM-DD across years). */
export function relativeTime(iso: string | undefined, t: T, now = new Date()): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const minutes = Math.floor((now.getTime() - d.getTime()) / 60000)
  if (minutes < 1) return t('bankAdmin.approvals.time.justNow')
  if (minutes < 60) return t('bankAdmin.approvals.time.minutes', { n: minutes })
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  if (d.getTime() >= startOfToday) return t('bankAdmin.approvals.time.hours', { n: Math.max(1, Math.floor(minutes / 60)) })
  const days = Math.ceil((startOfToday - d.getTime()) / 86400000)
  if (days <= 1) return t('bankAdmin.approvals.time.yesterday')
  if (days < 7) return t('bankAdmin.approvals.time.days', { n: days })
  const md = `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  return d.getFullYear() === now.getFullYear() ? md : `${d.getFullYear()}-${md}`
}

export const STATUS_THEME: Record<RequestStatus, 'warning' | 'success' | 'danger' | 'default'> = {
  pending: 'warning', approved: 'success', rejected: 'danger', withdrawn: 'default',
}
export const KIND_THEME: Record<ApprovalKind, 'default' | 'primary' | 'warning'> = {
  registration: 'default', department_share: 'primary', plaza_publish: 'warning',
}
export const KIND_ICON: Record<ApprovalKind, string> = {
  registration: 'user-add', department_share: 'usergroup', plaza_publish: 'app',
}

/** One row of the shared vertical timeline (ApprovalTimeline.vue). */
export type TimelineItem = { title: string; content?: string; status: 'finish' | 'process' | 'error' | 'default' }

/** Maps a contract timeline state onto a TDesign step status. */
export function stepStatus(state: TimelineStep['state']): 'finish' | 'process' | 'error' | 'default' {
  return state === 'done' ? 'finish' : state === 'current' ? 'process' : state === 'rejected' ? 'error' : 'default'
}

/** Normalised HTTP status from the request helper's rejection payload. */
export function httpStatus(error: unknown): number | undefined {
  const s = (error as { status?: unknown } | null)?.status
  return typeof s === 'number' ? s : undefined
}
export function errorText(error: unknown, fallback: string): string {
  const m = (error as { message?: unknown } | null)?.message
  return typeof m === 'string' && m.trim() ? m : fallback
}
