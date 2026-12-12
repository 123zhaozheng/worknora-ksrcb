import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

const router = readFileSync(new URL('./index.ts', import.meta.url), 'utf8')
const platformShell = readFileSync(new URL('../views/platform/index.vue', import.meta.url), 'utf8')

function routeBlock(name) {
  const at = router.indexOf(`name: "${name}"`)
  assert.notEqual(at, -1, `route ${name} not found`)
  return router.slice(router.lastIndexOf('{', at), router.indexOf('}', at) + 1)
}

test('platform shell is the only place that mounts the settings modal', () => {
  // Two copies each fetch their own data, so a save in one leaves the other stale.
  assert.equal(platformShell.match(/<Settings\b[^>]*\/>/g)?.length, 1)
  assert.doesNotMatch(router, /views\/settings\/Settings\.vue/)
})

test('/platform/settings keeps a route but renders nothing into the outlet', () => {
  const block = routeBlock('settings')
  assert.match(block, /path: "settings"/)
  assert.match(block, /component: SettingsRouteOutlet/)
  assert.match(router, /const SettingsRouteOutlet = defineComponent\(\{[^}]*render: \(\) => null/)
})

test('retired routes cannot load workspace, toolbox or chat; safe bookmarks discard invitation codes', () => {
  assert.doesNotMatch(router,/import\(.*views\/(?:organization|chat|toolbox|automation|artifacts|creatChat)\//)
  assert.match(router,/path: '\/join', redirect: libraryHome/)
  assert.match(router,/const libraryHome = \(\) => \(\{ name: 'home', query: \{\}, hash: ''/)
  assert.doesNotMatch(platformShell,/AssistantLauncher|GlobalCommandPalette|components\/menu\.vue/)
})

// Contract §5: the shell registers every space-sharing route by name and path.
const contractRoutes = [
  ['home', 'home', '../views/home/HomeDashboard.vue'],
  ['spaceLibraries', 'spaces/:space(personal|department)', '../views/spaces/SpaceLibraries.vue'],
  ['plaza', 'plaza', '../views/plaza/KnowledgePlaza.vue'],
  ['knowledgeBaseDetail', 'knowledge-bases/:kbId', '../views/knowledge/KnowledgeBase.vue'],
  ['userGroups', 'groups/:groupId?', '../views/groups/UserGroups.vue'],
  ['approvals', 'approvals/:kind?/:id?', '../views/approvals/ApprovalCenter.vue'],
  ['register', '/register', '../views/auth/Register.vue'],
  ['registrationStatus', '/register/status/:id', '../views/auth/RegistrationStatus.vue'],
]

test('every contract route is registered with its path and lazy component', () => {
  for (const [name, path, view] of contractRoutes) {
    const block = routeBlock(name)
    assert.ok(block.includes(`path: "${path}"`), `${name} path`)
    assert.ok(block.includes(`import("${view}")`), `${name} component`)
  }
})

test('public registration pages skip the auth guard like login', () => {
  for (const name of ['register', 'registrationStatus']) {
    assert.match(routeBlock(name), /requiresAuth: false, requiresInit: false/)
  }
})

test('root and the retired library list land on home; retired department screens are gone', () => {
  assert.match(router, /path: "\/",\s*redirect: libraryHome/)
  assert.match(router, /name: "Platform",\s*redirect: libraryHome/)
  const list = routeBlock('knowledgeBaseList')
  assert.match(list, /redirect: legacyLibraryList/)
  assert.doesNotMatch(list, /component:/)
  for (const retired of ['departmentWorkspace', 'controlledKnowledgeWorkspace', 'grantedLibraryReader']) {
    assert.doesNotMatch(router, new RegExp(`name: ?['"]${retired}['"]`))
  }
  assert.doesNotMatch(router, /views\/(?:department|knowledge\/controlled)\//)
  assert.doesNotMatch(router, /KnowledgeBaseList\.vue/)
  assert.doesNotMatch(router, /next\('\/platform\/knowledge-bases'\)/)
})

test('the shell mounts one sidebar and the create flows outside the detail page', () => {
  assert.match(platformShell, /<AppSidebar\b/)
  assert.doesNotMatch(platformShell, /KnowledgeWorkspaceNav|DepartmentNavLink/)
  assert.match(platformShell, /<BankLibraryEditor v-if="route.name !== 'knowledgeBaseDetail'"/)
  assert.match(platformShell, /<DepartmentLibraryDialog \/>/)
})
