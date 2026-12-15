import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { compileTemplate, parse } from '@vue/compiler-sfc'

function sfc(file: string, id: string) {
  const filename = new URL(file, import.meta.url)
  const source = readFileSync(filename, 'utf8')
  const { descriptor } = parse(source, { filename: filename.pathname })
  assert.ok(descriptor.scriptSetup)
  assert.ok(descriptor.template)
  assert.doesNotThrow(() => compileTemplate({
    source: descriptor.template!.content,
    filename: filename.pathname,
    id,
  }))
  return { script: descriptor.scriptSetup!.content, template: descriptor.template!.content }
}

test('home mode and scope controls live only in the search box and recommendations stay ask', () => {
  const home = sfc('./HomeDashboard.vue', 'home-dashboard-search-modes')
  const start = home.template.indexOf('<div class="search-box">')
  const end = home.template.indexOf('<div v-if="questions.length"', start)
  assert.ok(start >= 0 && end > start)
  const searchBox = home.template.slice(start, end)
  assert.match(searchBox, /v-for="mode in searchModes"/)
  assert.match(searchBox, /v-for="space in scopes"/)
  assert.match(searchBox, /requestSearch\('', homeScope, '', homeMode\)/)
  assert.equal(home.template.match(/class="modes"/g)?.length, 1)
  assert.match(home.template, /requestSearch\(question\.keyword, homeScope, question\.text\)/)
  assert.match(home.script, /homeMode\.value = 'ask'/)
})

test('search dialog mounts AnswerCard only for ask and preserves explicit submit and IME handling', () => {
  const search = sfc('./KnowledgeSearch.vue', 'knowledge-search-modes')
  assert.match(search.template, /v-if="mode === 'ask' && visible && submitted"/)
  assert.match(search.template, /class="modes"/)
  assert.match(search.template, /v-for="item in searchModes"/)
  assert.match(search.template, /class="scopes"/)
  assert.match(search.template, /v-for="space in scopes"/)
  assert.match(search.template, /@click="submitCurrent"/)
  assert.match(search.template, /@click\.exact="close\(false\)"/)
  assert.match(search.script, /if \(mode\.value !== 'ask'\) return/)
  assert.match(search.script, /if \(e\.isComposing \|\| e\.keyCode === 229\) return/)
  assert.match(search.script, /if \(hit\).*router\.push\(detail\(hit\)\)/)
  assert.match(search.script, /else submitCurrent\(\)/)
  assert.match(search.script, /nextMode === 'ask' && \(prompt \|\| q\.trim\(\)\)/)
  assert.match(search.script, /open\(q, scopes\.includes\(sc\) \? sc : 'all', '', 'ask'\)/)
})
