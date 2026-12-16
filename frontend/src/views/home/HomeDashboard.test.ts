import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { parse } from '@vue/compiler-sfc'
import { reactive, ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

const emptyOverview = {
  personal: { total: 0, items: [] },
  department: { total: 0, items: [], department: null },
  plaza: { total: 0, items: [] },
  recent: [],
}

function mountHome(t: TestContext, canCreate: { value: boolean }) {
  const createPersonal = t.mock.fn()
  const auth = reactive({ currentUserId: 'u1', isSystemAdmin: false, hasRole: () => canCreate.value })
  const { vm } = fixture(t).component(new URL('./HomeDashboard.vue', import.meta.url), {
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    '@/api/bankSpace': {
      bankSpace: {
        overview: async () => emptyOverview,
        documentTasks: async () => [],
      },
      useBankMe: () => ({ me: ref(null) }),
    },
    '@/stores/auth': { useAuthStore: () => auth },
    '@/views/platform/libraryActions': { useLibraryActions: () => ({ libraryRevision: ref(0), createPersonal }) },
    '@/views/spaces/libraryDisplay': {
      formatUpdated: () => '', shareStateOf: () => ({ tone: 'idle', label: '' }), visibleLibrary: () => true,
    },
    './searchControls': { searchModeIcons: { ask: 'chat', search: 'search' } },
    './searchFocus': { homeMode: ref('ask'), homeScope: ref('all'), requestSearch: () => {}, shortcutKey: 'Ctrl K' },
    './useKnowledgeSearch': { scopes: ['all', 'personal'], searchModes: ['ask', 'search'] },
  })
  return { vm, createPersonal }
}

test('zero home opens authorized personal creation or personal libraries instead of empty plaza', async t => {
  const canCreate = ref(true)
  const { vm, createPersonal } = mountHome(t, canCreate)
  await flush()
  assert.equal(vm.emptyOverview, true)
  assert.equal(vm.canCreatePersonal, true)
  vm.createPersonal()
  assert.equal(createPersonal.mock.callCount(), 1)
  canCreate.value = false
  await flush()
  assert.equal(vm.canCreatePersonal, false)
  const { descriptor } = parse(readFileSync(new URL('./HomeDashboard.vue', import.meta.url), 'utf8'))
  const template = descriptor.template?.content ?? ''
  const start = template.indexOf('<section v-if="emptyOverview"')
  const end = template.indexOf('</section>', start)
  assert.ok(start >= 0 && end > start)
  const emptySection = template.slice(start, end)
  assert.match(emptySection, /<button v-if="canCreatePersonal"[^>]*@click="createPersonal"/)
  assert.match(emptySection, /<RouterLink v-else[^>]*name: 'spaceLibraries', params: \{ space: 'personal' \}/)
  assert.doesNotMatch(emptySection, /name: 'plaza'/)
})
