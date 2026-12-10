import { get, patch, post, put } from '@/utils/request'
import type { ControlledDepartment } from './bankControlled'

export type DepartmentLibrary = { kb_id: string; name: string; can_rename: boolean }
export type DepartmentMember = { employee_id: string; name?: string }
export type DepartmentLibraries = {
  department: ControlledDepartment; revision: number; libraries: DepartmentLibrary[]; members: DepartmentMember[]
}
export type ReaderAssignments = { revision: number; employee_ids: string[] }
type Receipt = { revision: number; kb_id: string }
type Envelope<T> = { success: boolean; data: T }
const base = '/api/v1/bank/access/department/libraries'
const path = (kb: string) => base + '/' + encodeURIComponent(kb)
function unpack<T>(reply: Envelope<T>) {
  if (reply.success !== true || !reply.data) throw new Error('Department service did not confirm the request')
  return reply.data
}
export async function getDepartmentLibraries(signal: AbortSignal) {
  return unpack(await get<Envelope<DepartmentLibraries>>(base, { signal }))
}
export async function setDepartmentLibraryName(kb: string | undefined, name: string, revision: number, signal: AbortSignal) {
  const body = { name, revision }, config = { signal }
  return unpack(kb ? await patch<Envelope<Receipt>>(path(kb), body, config)
    : await post<Envelope<Receipt>>(base, body, config))
}
export async function getDepartmentReaders(kb: string, signal: AbortSignal) {
  return unpack(await get<Envelope<ReaderAssignments>>(path(kb) + '/readers', { signal }))
}
export async function setDepartmentReader(kb: string, employee_id: string, enabled: boolean, revision: number, signal: AbortSignal) {
  return unpack(await put<Envelope<Receipt>>(path(kb) + '/readers', { revision, employee_id, enabled }, { signal }))
}
