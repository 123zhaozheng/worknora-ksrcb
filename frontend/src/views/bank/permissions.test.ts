import test from 'node:test'
import assert from 'node:assert/strict'
import {nextAssignment,nextRoles,directoryDepartmentName} from './permissions'
const m={department_id:'ops',active:true}
test('new employee can be delegated department creation without manager promotion',()=>{
 assert.deepEqual(nextAssignment(undefined,'ops',true,false,true,'contributor'),{department_id:'ops',active:true,department_manager:false,can_create_library:true})
})
test('a move never copies manager or creator rights',()=>{
 assert.deepEqual(nextAssignment(m,'risk',true,true,true,'owner'),{department_id:'risk',active:true,department_manager:false,can_create_library:false})
})
test('suspension and reactivation do not reinstate old delegation',()=>{
 for(const [old,enabled] of [[true,false],[false,true]] as const){
  const a=nextAssignment({...m,active:old},'ops',enabled,true,true,'admin');assert.equal(a.department_manager,false);assert.equal(a.can_create_library,false)
 }
})
test('viewer cannot be delegated creator or manager',()=>{
 const a=nextAssignment(m,'ops',true,true,true,'viewer');assert.equal(a.department_manager,false);assert.equal(a.can_create_library,false)
})
test('revocation of editable roles preserves a role outside assignable scope',()=>{
 assert.deepEqual(nextRoles({roles:['author','reviewer'],assignable_roles:['author','reader']},[]),['reviewer'])
})
test('new grant cannot inject a role outside the returned assignable set',()=>{
 assert.deepEqual(nextRoles({roles:[],assignable_roles:['reader']},['author','reader']),['reader'])
})
test('when all three roles are assignable only explicit selections survive',()=>{
 assert.deepEqual(nextRoles({roles:['author','reader'],assignable_roles:['reader','author','reviewer']},['reviewer']),['reviewer'])
})

test('two unlabeled legacy departments are distinguishable without typing an ID',()=>{
 const a=directoryDepartmentName({id:'OPS'}),b=directoryDepartmentName({id:'RISK',name:' '})
 assert.notEqual(a,b);assert.match(a,/OPS/);assert.match(b,/RISK/)
 assert.equal(directoryDepartmentName({id:'OPS',name:'运营管理部'}),'运营管理部')
})
