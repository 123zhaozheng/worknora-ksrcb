import { strict as assert } from 'node:assert'
import { existsSync, readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { DOC_PAGES, docsUrl } from './docsUrl'

const WEBSITE_DOCS = resolve(dirname(fileURLToPath(import.meta.url)), '../../../website-docs')

// VitePress default slugify for the headings we link to: explicit `{#id}`
// wins, otherwise lowercase with whitespace and punctuation collapsed to `-`.
function headingIds(markdown: string): Set<string> {
  const ids = new Set<string>()
  for (const line of markdown.split('\n')) {
    const m = /^#{1,6}\s+(.*?)\s*$/.exec(line)
    if (!m) continue
    const explicit = /\{#([^}]+)\}$/.exec(m[1])
    if (explicit) {
      ids.add(explicit[1])
      continue
    }
    ids.add(
      m[1]
        .toLowerCase()
        .replace(/[\s~`!@#$%^&*()+=[\]{}|\\;:'",.<>/?]+/g, '-')
        .replace(/^-+|-+$/g, ''),
    )
  }
  return ids
}

test('docsUrl points at the public docs site', () => {
  assert.equal(docsUrl('home'), 'https://weknora.weixin.qq.com/docs/')
  assert.equal(docsUrl('models'), 'https://weknora.weixin.qq.com/docs/03-features/06-models')
})
