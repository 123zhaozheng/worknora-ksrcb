import type {Assignment, LibraryMember, LibraryRole, Person} from '@/api/bankDirectory'

/** Produce only a current assignment, never carry delegation across a move,
 * suspension or reactivation. The server independently enforces these rules. */
export function nextAssignment(previous:Pick<Person,'department_id'|'active'>|undefined, departmentId:string, active:boolean, manager:boolean, create:boolean, nativeRole?:string):Assignment {
 const transfer=Boolean(previous?.department_id&&previous.department_id!==departmentId)
 const allowed=active&&!transfer&&previous?.active!==false&&nativeRole!=='viewer'
 return {department_id:departmentId,active,department_manager:allowed&&manager,can_create_library:allowed&&create}
}
// An unassignable checkbox is informational. Never remove a right the caller
// cannot edit merely because the checked items were re-rendered.
export function nextRoles(person:Pick<LibraryMember,'roles'|'assignable_roles'>,picked:LibraryRole[]):LibraryRole[] {
 return (['reader','author','reviewer'] as const).filter(r=>person.assignable_roles.includes(r)?picked.includes(r):person.roles.includes(r))
}

// Legacy policy departments can lack a display label. Only the trusted
// directory page shows their stable code, to avoid binding the wrong unit.
export function directoryDepartmentName(d:{id:string;name?:string}) {
 return d.name?.trim() || '待命名部门（原部门编码：'+d.id+'）'
}
