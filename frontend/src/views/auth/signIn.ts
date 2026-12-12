// Native WeKnora sign-in, shared by the login page and the post-registration
// auto sign-in so both establish the session in exactly the same way.
import { login, userInfoFromApi } from '@/api/auth'
import { useAuthStore } from '@/stores/auth'
import { useBankMe } from '@/api/bankSpace'

export const HOME_PATH = '/platform/home'

/** Returns `true` once the session is confirmed by /auth/me; the store is left logged out otherwise. */
export async function signInWithPassword(email: string, password: string): Promise<boolean> {
  const auth = useAuthStore()
  const res = await login({ email, password })
  if (!res.success || !res.user || !res.token) return false
  const tenant = res.active_tenant ?? res.tenant
  auth.setUser(userInfoFromApi(res.user, tenant?.id)); auth.setToken(res.token)
  if (res.refresh_token) auth.setRefreshToken(res.refresh_token)
  auth.setMemberships(res.memberships ?? [])
  auth.setSelectedTenant(null, null)
  if (tenant) {
    auth.setTenant({ id: String(tenant.id), name: tenant.name, owner_id: res.user.id, created_at: tenant.created_at || '', updated_at: tenant.updated_at || '' })
  } else auth.setTenant(null)
  // A previous account's identity must never leak into the new session's badges.
  useBankMe().clear()
  if (!await auth.refreshFromAuthMe()) { auth.logout(); return false }
  return true
}
