import test from 'node:test'
import assert from 'node:assert/strict'
import {controlledReadError,isVisibilityRefusal} from './readOutcome'
test('403 and privacy-preserving 404 have the same generic contact hint',()=>{
 for(const status of [403,404]){
  assert.equal(isVisibilityRefusal(status),true)
  assert.equal(controlledReadError(status),'readDenied')
 }
})
test('version conflict does not look like a visibility refusal',()=>{
 assert.equal(isVisibilityRefusal(409),false)
 assert.equal(controlledReadError(409),'oldSource')
})
test('timeouts and network or backend failures do not become permission claims',()=>{
 for(const status of [undefined,401,429,500,503]){
  assert.equal(isVisibilityRefusal(status),false)
  assert.equal(controlledReadError(status),'unavailable')
 }
})
