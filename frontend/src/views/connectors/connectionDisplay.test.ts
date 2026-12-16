import assert from 'node:assert/strict'
import test from 'node:test'
import { effectScope, ref } from 'vue'
import type { Connection } from '@/api/personalConnector'
import { useConnectionDisplay } from './connectionDisplay'

test('a connection crosses the expiry boundary once, with matching section and badge', t => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  let now = Date.UTC(2026, 11, 16, 2)
  const at = (delta: number) => new Date(now + delta).toISOString()
  const connections = ref<Connection[]>([
    { id: 'short', app_name: '短时演练', libraries: [], expires_at: at(1000) },
    { id: 'long', app_name: '常规演练', libraries: [], expires_at: at(4000) },
    { id: 'revoked', app_name: '已撤销演练', libraries: [], expires_at: at(500), revoked_at: at(0) },
  ])
  const scope = effectScope()
  const model = scope.run(() => useConnectionDisplay(connections, () => now))!
  t.after(() => scope.stop())
  const snapshot = () => model.sections.value.map(section => [
    section.key, section.items.map(row => [row.connection.id, row.status, row.inactive]),
  ])
  assert.deepEqual(snapshot(), [
    ['active', [['short', '有效', false], ['long', '有效', false]]],
    ['history', [['revoked', '已撤销', true]]],
  ])
  now += 999
  t.mock.timers.tick(999)
  assert.equal(model.sections.value[0].items[0].status, '有效')
  now++
  t.mock.timers.tick(1)
  assert.deepEqual(snapshot(), [
    ['active', [['long', '有效', false]]],
    ['history', [['short', '已过期', true], ['revoked', '已撤销', true]]],
  ])
  now += 3000
  t.mock.timers.tick(3000)
  assert.deepEqual(snapshot(), [
    ['history', [['short', '已过期', true], ['long', '已过期', true], ['revoked', '已撤销', true]]],
  ])
})

test('replacing the list cancels obsolete deadlines and disposal cleans up the timer', t => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  let now = Date.UTC(2026, 11, 16, 2)
  const readClock = t.mock.fn(() => now)
  const makeRow = (id: string, delay: number): Connection => ({
    id, app_name: id, libraries: [], expires_at: new Date(now + delay).toISOString(),
  })
  const connections = ref([makeRow('old', 1000)])
  const scope = effectScope()
  const model = scope.run(() => useConnectionDisplay(connections, readClock))!
  t.after(() => scope.stop())
  connections.value = [makeRow('new', 2500)]
  const before = readClock.mock.calls.length
  now += 1000
  t.mock.timers.tick(1000)
  assert.equal(readClock.mock.calls.length, before)
  assert.equal(model.sections.value[0].items[0].connection.id, 'new')
  scope.stop()
  now += 1500
  t.mock.timers.tick(1500)
  assert.equal(readClock.mock.calls.length, before)
})
