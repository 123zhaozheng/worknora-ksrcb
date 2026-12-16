import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
const login = readFileSync(new URL('./Login.vue', import.meta.url), 'utf8')
const register = readFileSync(new URL('./Register.vue', import.meta.url), 'utf8')
test('login page is sign-in only and links to the separate registration route', () => {
  assert.match(login, /@submit\.prevent="signIn"/)
  assert.match(login, /name: 'register'/)
  assert.doesNotMatch(login, /signUp|isRegistration|department_id/)
  assert.doesNotMatch(login, /swiper|showcase-section|href="https?:/i)
  const frame = readFileSync(new URL('./authFrame.css', import.meta.url), 'utf8')
  assert.match(frame, /minmax\(0, 1.18fr\) minmax\(520px, 1fr\)/)
  assert.match(frame, /width: min\(100%, 488px\)/)
  assert.match(frame, /padding: 48px 56px/)
  assert.match(frame, /@media \(max-width: 720px\)/)
})
test('registration submits department_id through the native register call and routes pending applications to their status page', () => {
  assert.match(register, /register\(\{/)
  assert.match(register, /department_id: form\.department_id/)
  assert.match(register, /name: 'registrationStatus', params: \{ id: res\.application_id \}/)
  assert.match(register, /signInWithPassword\(/)
  assert.doesNotMatch(register, /emoji|linear-gradient|#[0-9a-f]{3,6}\b/i)
})
