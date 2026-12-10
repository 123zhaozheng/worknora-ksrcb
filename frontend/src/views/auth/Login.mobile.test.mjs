import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
const source = readFileSync(new URL('./Login.vue', import.meta.url), 'utf8')
test('bank sign-in keeps the primary form ahead of attribution with no marketing or autoplay', () => {
  assert.ok(source.indexOf('class="login-bar"') < source.indexOf('class="form-section"'))
  assert.ok(source.indexOf('class="form-section"') < source.indexOf('class="attribution"'))
  assert.doesNotMatch(source, /swiper|showcase-section|href="https?:/i)
  assert.match(source, /width:min\(100%,416px\)/)
})
test('keyboard-operable language choices and native auth paths remain available', () => {
  assert.match(source, /<button v-for="lang in languageOptions"/)
  assert.match(source, /@keydown\.esc=/)
  for (const handler of ['handleLogin', 'handleRegister', 'handleOIDCLogin']) assert.match(source, new RegExp('@(?:click|submit)="'+handler+'"'))
  assert.match(source, /registerByInvite\(/)
})
