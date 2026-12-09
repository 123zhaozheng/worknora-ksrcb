import { test } from 'node:test'
import assert from 'node:assert/strict'
import { nextMenuItem } from './keyboardMenu.ts'

test('sort radio-menu wraps ArrowDown/ArrowUp and handles Home/End', () => {
  assert.equal(nextMenuItem('ArrowDown', 2, 3), 0)
  assert.equal(nextMenuItem('ArrowUp', 0, 3), 2)
  assert.equal(nextMenuItem('Home', 2, 3), 0)
  assert.equal(nextMenuItem('End', 0, 3), 2)
})

test('sort radio-menu starts from the correct edge and does not hijack native keys', () => {
  assert.equal(nextMenuItem('ArrowDown', -1, 3), 0)
  assert.equal(nextMenuItem('ArrowUp', -1, 3), 2)
  assert.equal(nextMenuItem('ArrowDown', 0, 0), null)
  for (const key of ['Tab', 'Escape', 'Enter', ' ']) assert.equal(nextMenuItem(key, 1, 3), null)
})
