import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { createServer, type ViteDevServer } from 'vite'
import vue from '@vitejs/plugin-vue'
import { createSSRApp, h, type Component } from 'vue'
import { renderToString } from 'vue/server-renderer'

let server: ViteDevServer
let AppTabs: Component
before(async () => {
  server = await createServer({
    configFile: false, optimizeDeps: { noDiscovery: true, entries: [] },
    plugins: [vue()], server: { middlewareMode: true }, appType: 'custom',
  })
  AppTabs = (await server.ssrLoadModule('/src/components/AppTabs.vue')).default
})
after(async () => { await server?.close() })

async function render(value: string, disabled = false) {
  const items = [
    { value: 'restricted', label: '不可用', disabled: true },
    { value: 'pending', label: '待我审批', count: 12, pending: true },
    { value: 'done', label: '已处理', count: 0 },
  ]
  return renderToString(createSSRApp({
    render: () => h(AppTabs, { value, items, label: '审批中心', panelId: 'inbox', disabled }),
  }))
}

test('tab labels and counts share a named rail with one active keyboard stop', async () => {
  const html = await render('done')
  assert.match(html, /role="tablist" aria-label="审批中心"/)
  assert.equal(html.match(/aria-controls="inbox"/g)?.length, 3)
  assert.equal(html.match(/tabindex="0"/g)?.length, 1)
  assert.match(html, /id="inbox-tab-done"[^>]*aria-selected="true" tabindex="0"/)
  assert.match(html, /class="[^"]*is-pending[^"]*"[^>]*>12</)
  assert.match(html, /class="app-tabs__count"[^>]*>0</)
})

test('when the active view is outside the rail, the first eligible tab stays reachable', async () => {
  const html = await render('access')
  assert.match(html, /id="inbox-tab-pending"[^>]*tabindex="0"/)
  assert.doesNotMatch(html, /aria-selected="true"/)
})

test('a busy model panel keeps its selected label but disables all switches', async () => {
  const html = await render('pending', true)
  assert.doesNotMatch(html, /tabindex="0"/)
  assert.equal(html.match(/<button[^>]* disabled/g)?.length, 3)
  assert.match(html, /id="inbox-tab-pending"[^>]*aria-selected="true"/)
})
