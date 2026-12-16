import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

const source = readFileSync(new URL('./SettingDrawer.vue', import.meta.url), 'utf8')

test('the title row hosts compact header actions without replacing the step rail', () => {
  assert.match(source, /headerActionsId/)
  assert.match(source, /SETTING_DRAWER_HEADER_ACTIONS_ID/)
  assert.match(source, /header-actions/)
  assert.match(source, /header-extra/)
  assert.match(source, /setting-drawer__header-actions/)
  assert.match(source, /&:empty/)
})

test('drawer width never exceeds the viewport', () => {
  assert.match(source, /viewportWidth/)
  assert.match(source, /window.innerWidth/)
  assert.match(source, /max-width: 100vw/)
})

test('a portal drawer has a stable entry before its asynchronous fields and stays in the settings keyboard loop', () => {
  const parent = readFileSync(new URL('../SettingsModalShell.vue', import.meta.url), 'utf8')
  assert.ok(source.includes(`:role="drawerVisible ? 'dialog' : undefined"`))
  assert.ok(source.includes(':aria-modal="drawerVisible ? true : undefined"'))
  assert.ok(source.includes(':aria-hidden="drawerVisible ? undefined : true"'))
  assert.ok(source.includes(':tabindex="drawerVisible ? -1 : undefined"'))
  assert.match(source, /ref="focusTitle"[^>]+tabindex="-1"/)
  assert.ok(source.includes('panel?.contains(document.activeElement)'))
  assert.ok(source.includes("getComputedStyle(title).visibility === 'visible'"))
  assert.ok(source.includes('cancelAnimationFrame(frame)'))
  assert.match(parent, /nestedSurface = .*t-dialog.*t-drawer__content-wrapper/)
  assert.match(parent, /trapDialogTab\(event, child, child\)/)
  assert.match(parent, /removeEventListener\('keydown', containPortalTab\)/)
})
