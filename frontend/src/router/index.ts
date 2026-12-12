import { createRouter, createWebHistory } from 'vue-router'
import { defineComponent } from 'vue'
import type { RouteLocation, RouteLocationNormalized, RouteLocationRaw } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities'
import { autoSetup, userInfoFromApi } from '@/api/auth'
import type { DeploymentCapabilityKey } from '@/config/deploymentCapabilities'
import { MessagePlugin } from 'tdesign-vue-next'
import i18n from '@/i18n'

/** Lite /桌面 WebView 硬刷新时可能只打开 `/`，用 session 记住上次页面以便恢复 */
const LITE_LAST_PATH_KEY = 'weknora_lite_last_path'

// views/platform/index.vue always mounts the settings modal and opens it when
// the path is /platform/settings, so this route only has to own the URL.
// Rendering Settings.vue here would mount a second, independent copy.
const SettingsRouteOutlet = defineComponent({ name: 'SettingsRouteOutlet', render: () => null })

function isLiteEdition(authStore: ReturnType<typeof useAuthStore>) {
  return authStore.isLiteMode || localStorage.getItem('weknora_lite_mode') === 'true'
}

function isLiteSpaDefaultEntry(to: RouteLocationNormalized) {
  return (
    to.path === '/' ||
    to.path === '/platform' ||
    to.path === '/platform/home' ||
    to.path === '/platform/knowledge-bases' ||
    to.name === 'home' ||
    to.name === 'knowledgeBaseList'
  )
}

function isSafeLiteRestoreTarget(path: string) {
  return path.startsWith('/platform/') && !path.startsWith('/platform/organizations')
}

function hasPendingOIDCCallback() {
  if (typeof window === 'undefined') return false
  const hash = window.location.hash || ''
  return hash.includes('oidc_result=') || hash.includes('oidc_error=')
}

const libraryHome = () => ({ name: 'home', query: {}, hash: '' })
const HOME_PATH = '/platform/home'

// The retired flat list (/platform/knowledge-bases?scope=…&q=…) keeps working
// as a bookmark: "mine" opens the personal space, everything else the home page.
function legacyLibraryList(to: RouteLocation): RouteLocationRaw {
  const q = typeof to.query.q === 'string' && to.query.q ? { q: to.query.q } : {}
  if (to.query.scope === 'mine') return { name: 'spaceLibraries', params: { space: 'personal' }, query: q, hash: '' }
  return { name: 'home', query: q, hash: '' }
}

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: "/",
      redirect: libraryHome,
    },
    {
      path: "/login",
      name: "login",
      component: () => import("../views/auth/Login.vue"),
      meta: { requiresAuth: false, requiresInit: false }
    },
    {
      path: "/register",
      name: "register",
      component: () => import("../views/auth/Register.vue"),
      meta: { requiresAuth: false, requiresInit: false }
    },
    {
      path: "/register/status/:id",
      name: "registrationStatus",
      component: () => import("../views/auth/RegistrationStatus.vue"),
      meta: { requiresAuth: false, requiresInit: false }
    },
    { path: '/account/pending', name: 'bankAccountPending', component: () => import('../views/auth/AccountPending.vue'), meta: {requiresAuth:true,requiresTenant:false} },
    { path: '/onboarding/workspace', redirect: libraryHome },
    { path: '/join', redirect: libraryHome },
    { path: '/knowledgeBase', redirect: libraryHome },
    {
      path: "/platform",
      name: "Platform",
      redirect: libraryHome,
      component: () => import("../views/platform/index.vue"),
      meta: { requiresInit: true, requiresAuth: true },
      children: [
        {
          path: "tenant",
          redirect: "/platform/settings"
        },
        {
          path: "settings",
          name: "settings",
          component: SettingsRouteOutlet,
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "home",
          name: "home",
          component: () => import("../views/home/HomeDashboard.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "spaces/:space(personal|department)",
          name: "spaceLibraries",
          component: () => import("../views/spaces/SpaceLibraries.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "plaza",
          name: "plaza",
          component: () => import("../views/plaza/KnowledgePlaza.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          // Retired flat list; the name stays so router.push({name:'knowledgeBaseList'}) still lands on home.
          path: "knowledge-bases",
          name: "knowledgeBaseList",
          redirect: legacyLibraryList,
        },
        {
          path: "knowledge-bases/:kbId",
          name: "knowledgeBaseDetail",
          component: () => import("../views/knowledge/KnowledgeBase.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "groups/:groupId?",
          name: "userGroups",
          component: () => import("../views/groups/UserGroups.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "approvals/:kind?/:id?",
          name: "approvals",
          component: () => import("../views/approvals/ApprovalCenter.vue"),
          meta: { requiresInit: true, requiresAuth: true }
        },
        {
          path: "knowledge-search",
          // 旧路径保留为重定向：带上 q 回到首页的检索框
          redirect: (to) => {
            const q = to.query.q
            return { name: 'home', query: typeof q === 'string' && q ? { q } : {} }
          },
        },
        // Retired department / controlled-library screens: old bookmarks land on the new spaces.
        { path: 'department', redirect: { name: 'spaceLibraries', params: { space: 'department' } } },
        { path: 'granted-libraries/:kbId', redirect: (to) => ({ name: 'knowledgeBaseDetail', params: { kbId: to.params.kbId } }) },
        { path: 'controlled-libraries/:kbId', redirect: (to) => ({ name: 'knowledgeBaseDetail', params: { kbId: to.params.kbId } }) },
        {
          path: "connectors",
          alias: "/platform/agent-access",
          name: "connectors",
          component: () => import("../views/connectors/Connectors.vue"),
          meta: { requiresInit: true, requiresAuth: true, requiredCapability: 'integrations.mcpserver' }
        },
        { path: 'integrations', redirect: {name:'connectors'} },
        { path: 'system/:retired(.*)*', redirect: {name:'settings', query:{section:'userprofile'}} },
        { path: ':obsolete(.*)*', redirect: libraryHome },
      ],
    },
    // Dev-only markdown rendering test page
    ...(import.meta.env.DEV ? [{
      path: '/platform/dev/markdown',
      name: 'markdownTest',
      component: () => import('../views/dev/MarkdownTestPage.vue'),
      meta: { requiresAuth: false, requiresInit: false }
    }] : []),
  ],
});

// 持久化 auto-setup / login 返回的认证信息到 store
function persistLoginResponse(authStore: ReturnType<typeof useAuthStore>, response: any) {
  const activeTenant = response.active_tenant || response.tenant
  if (response.user && response.token) {
    const homeTenantId = response.user.tenant_id ?? activeTenant?.id ?? ''
    authStore.setUser(userInfoFromApi(response.user, homeTenantId))
    authStore.setToken(response.token)
    if (response.refresh_token) {
      authStore.setRefreshToken(response.refresh_token)
    }
    if (activeTenant) {
      authStore.setTenant({
        id: String(activeTenant.id) || '',
        name: activeTenant.name || '',
        owner_id: response.user.id || '',
        created_at: activeTenant.created_at || new Date().toISOString(),
        updated_at: activeTenant.updated_at || new Date().toISOString()
      })
    } else {
      authStore.setTenant(null)
    }
    if (Array.isArray(response.memberships)) {
      authStore.setMemberships(response.memberships)
    }
  }
}

async function hydrateSessionFromToken(authStore: ReturnType<typeof useAuthStore>) {
  const token = localStorage.getItem('weknora_token')
  if (!token) return false

  if (!authStore.token) {
    authStore.setToken(token)
  }

  const storedRefreshToken = localStorage.getItem('weknora_refresh_token')
  if (storedRefreshToken && !authStore.refreshToken) {
    authStore.setRefreshToken(storedRefreshToken)
  }

  // /auth/me 的落库逻辑只在 auth store 里维护一份（user / tenant / memberships /
  // capabilities），这里只负责先把 token 放进 store。请求本身与启动、侧栏共用去重。
  return authStore.refreshFromAuthMe()
}

let autoSetupAttempted = false
let liteDeepLinkRestoreDone = false

// 路由守卫：检查认证状态和系统初始化状态
router.beforeEach(async (to, from, next) => {
  const authStore = useAuthStore()

  // OIDC 回跳登录结果依赖 App.vue 在挂载后消费 URL hash。
  // 如果这里先按“未登录”拦截到 /login，会导致回调结果没有机会落盘。
  if (hasPendingOIDCCallback()) {
    next()
    return
  }

  // Lite：硬刷新后若落在默认首页，恢复本次会话中最后访问的 /platform 子路径
  if (!liteDeepLinkRestoreDone) {
    liteDeepLinkRestoreDone = true
    if (isLiteEdition(authStore)) {
      const saved = sessionStorage.getItem(LITE_LAST_PATH_KEY)
      if (saved && isSafeLiteRestoreTarget(saved) && isLiteSpaDefaultEntry(to)) {
        if (saved !== to.fullPath) {
          next(saved)
          return
        }
      }
    }
  }

  // 如果访问的是登录页面或初始化页面，直接放行
  if (to.meta.requiresAuth === false || to.meta.requiresInit === false) {
    // 如果已登录用户访问登录页面，重定向到首页
    if (to.path === '/login' && authStore.isLoggedIn) {
      next(authStore.hasValidTenant ? HOME_PATH : '/account/pending')
      return
    }
    next()
    return
  }

  // 检查用户认证状态
  if (to.meta.requiresAuth !== false) {
    if (!authStore.isLoggedIn) {
      const restored = await hydrateSessionFromToken(authStore)
      if (restored) {
        next(
          !authStore.hasValidTenant && to.meta.requiresTenant !== false
            ? '/account/pending'
            : to.fullPath,
        )
        return
      }

      if (!autoSetupAttempted) {
        autoSetupAttempted = true
        localStorage.removeItem('weknora_auto_setup_failed')
        try {
          const response = await autoSetup()
          if (response.success) {
            persistLoginResponse(authStore, response)
            authStore.setLiteMode(true)
            next(to.fullPath)
            return
          }
        } catch {
          // Auto-setup may be unavailable outside the native Lite shell.
        }
      }
      next('/login')
      return
    }
  }

  if (to.name === 'bankAccountPending' && authStore.hasValidTenant) { next(libraryHome()); return }
  if (to.meta.requiresTenant !== false && !authStore.hasValidTenant) {
    next('/account/pending')
    return
  }

  // 部署能力只描述“后端是否提供该功能”，不反映服务健康或是否已配置。
  // 探测失败时 Store 会 fail-open，真正的权限和可用性仍由后端接口校验。
  const deploymentCapabilities = useDeploymentCapabilitiesStore()
  await deploymentCapabilities.ensureLoaded()
  const requiredCapability = to.meta.requiredCapability as DeploymentCapabilityKey | undefined
  if (requiredCapability && !deploymentCapabilities.isSupported(requiredCapability)) {
    MessagePlugin.warning(i18n.global.t('settings.capabilityUnavailable'))
    next(HOME_PATH)
    return
  }

  // SystemAdmin gate — checked AFTER auth so a non-admin who's logged
  // out gets redirected to /login first (consistent with how the rest
  // of the auth flow works), and only an authenticated non-admin sees
  // the bounce. This is UI-only; the server enforces the real check.
  if (to.meta.requiresSystemAdmin === true) {
    if (!authStore.isSystemAdmin) {
      next(HOME_PATH)
      return
    }
  }

  next()
})

router.afterEach((to) => {
  if (!isLiteEdition(useAuthStore())) return
  if (to.path === '/login') return
  if (!to.path.startsWith('/platform')) return
  sessionStorage.setItem(LITE_LAST_PATH_KEY, to.fullPath)
})

export default router
