import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import test from 'node:test'
import { iconGlyphs } from './iconGlyphs'
import { workspaceGlyphs } from './workspaceGlyphs'

const rail = new Set(Object.keys(iconGlyphs))
const names = new Set([...rail, ...Object.keys(workspaceGlyphs)])

test('workspace glyph aliases resolve in a single hop without shadowing navigation', () => {
  for (const [name, value] of Object.entries(workspaceGlyphs)) {
    assert.ok(!rail.has(name), name)
    if (typeof value === 'string') {
      assert.ok(rail.has(value), name + ' → ' + value)
      continue
    }
    for (const path of [value.base, value.detail]) {
      assert.match(path, /^M[- ,.\dAaCcHhLlMmQqSsTtVvZz]+$/, name)
    }
  }
})

function* views(dir: string): Generator<string> {
  for (const item of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, item.name)
    if (item.isDirectory()) yield* views(path)
    else if (item.name.endsWith('.vue')) yield path
  }
}

test('literal icon names in Vue views and common action props stay on the local collection', () => {
  const root = fileURLToPath(new URL('../', import.meta.url))
  const used = new Set<string>()
  for (const file of views(root)) {
    const text = readFileSync(file, 'utf8')
    for (const tag of text.matchAll(/<(KxzIcon|AppIconButton|EmptyState|StatusBadge|SettingDrawer)\b[^>]*>/g)) {
      const attr = tag[1] === 'KxzIcon' ? /\sname="([^"]+)"/ : /\sicon="([^"]+)"/
      const name = tag[0].match(attr)?.[1]
      if (name) {
        assert.ok(names.has(name), file.slice(root.length) + ': ' + name)
        used.add(name)
      }
    }
  }
  assert.ok(used.size >= 90, 'workspace views should exercise the collection')
})
