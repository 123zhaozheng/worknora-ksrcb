<script setup lang="ts">
import KxzIcon from '@/components/KxzIcon.vue'
// The one account row at the foot of the sidebar: grey initial avatar, name and a
// menu with 个人资料 / 设置 / 系统管理 (system administrators) / 退出登录.
import { computed, nextTick, onMounted, onUnmounted, ref, useId } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { useUIStore } from '@/stores/ui'
import { useBankMe } from '@/api/bankSpace'
import { logout } from '@/api/auth'

const props = withDefaults(defineProps<{ collapsed?: boolean }>(), { collapsed: false })
const auth = useAuthStore(), ui = useUIStore(), router = useRouter(), bankMe = useBankMe(), { t } = useI18n()
const name = computed(() => bankMe.me.value?.name || auth.user?.username || auth.user?.email || t('bankHome.account.fallbackName'))
const department = computed(() => bankMe.me.value?.department?.name || '')
const isAdmin = computed(() => !!bankMe.me.value?.is_system_admin || auth.isSystemAdmin)
// 姓名首字头像：依据名字稳定取一个灰阶底色（不用彩色）。
const avatarShade = computed(() => {
  let h = 0
  for (const ch of name.value) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return h % 6
})
const initial = computed(() => Array.from(name.value.trim())[0]?.toUpperCase() ?? '')
const caption = computed(() => (department.value ? `${name.value} · ${department.value}` : name.value))

type Entry = { key: string; icon: string; label: string; run: () => void | Promise<void> }
const entries = computed<Entry[]>(() => [
  { key: 'profile', icon: 'user', label: t('bankHome.account.profile'), run: () => openSettings('userprofile') },
  // Ordinary members only have the account section, so 设置 would duplicate 个人资料.
  ...(isAdmin.value ? [
    { key: 'settings', icon: 'settings', label: t('bankHome.account.settings'), run: () => openSettings('models') },
    { key: 'admin', icon: 'control-platform', label: t('bankHome.account.admin'), run: () => openSettings('bank-registration') },
  ] : []),
])

const open = ref(false), id = useId(), box = ref<HTMLElement>(), trigger = ref<HTMLButtonElement>(), menu = ref<HTMLElement>()
const items = () => Array.from(menu.value?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') ?? [])
function toggle() { open.value ? close(true) : show() }
function show() { open.value = true; void nextTick(() => items()[0]?.focus()) }
function close(restore = false) { if (!open.value) return; open.value = false; if (restore) void nextTick(() => trigger.value?.focus()) }
function onMenuKey(e: KeyboardEvent) {
  const list = items(), i = list.indexOf(document.activeElement as HTMLButtonElement)
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); list[(i + (e.key === 'ArrowDown' ? 1 : -1) + list.length) % list.length]?.focus() }
  else if (e.key === 'Home' || e.key === 'End') { e.preventDefault(); (e.key === 'Home' ? list[0] : list.at(-1))?.focus() }
  else if (e.key === 'Tab') close()
}
function onTriggerKey(e: KeyboardEvent) { if ((e.key === 'ArrowUp' || e.key === 'ArrowDown') && !open.value) { e.preventDefault(); show() } }
function leavesMenu(e: FocusEvent) { const next = e.relatedTarget; return next instanceof Node && !box.value?.contains(next) }
function outside(event: PointerEvent) { if (event.target instanceof Node && !box.value?.contains(event.target)) close() }
function openSettings(section: string) {
  close()
  ui.openSettings(section)
  void router.push({ path: '/platform/settings', query: { section } })
}
async function signout() {
  close()
  try { await logout() } finally { bankMe.clear(); auth.logout(); await router.replace('/login') }
}
onMounted(() => { document.addEventListener('pointerdown', outside); void auth.ensureAuthMe() })
onUnmounted(() => document.removeEventListener('pointerdown', outside))
</script>

<template>
  <div ref="box" class="account" :class="{ 'account--collapsed': props.collapsed }" @keydown.esc.prevent.stop="close(true)" @focusout="(e: FocusEvent) => { if (leavesMenu(e)) close() }">
    <button ref="trigger" type="button" data-guide="user-menu" class="identity" :title="caption" :aria-label="props.collapsed ? caption : undefined"
      aria-haspopup="menu" :aria-controls="open ? id : undefined" :aria-expanded="open" @click="toggle" @keydown="onTriggerKey">
      <span class="avatar" :data-shade="avatarShade" aria-hidden="true">{{ initial }}</span>
      <span v-if="!props.collapsed" class="who">{{ name }}</span>
      <KxzIcon v-if="!props.collapsed" class="identity__chev" :class="{ 'is-open': open }" name="chevron-right" size="16px" />
    </button>
    <Transition name="account-pop">
      <div v-if="open" :id="id" ref="menu" class="menu" role="menu" :aria-label="t('bankHome.account.menu')" @keydown="onMenuKey">
        <p class="menu__who" aria-hidden="true"><strong>{{ name }}</strong><small v-if="department">{{ department }}</small></p>
        <button v-for="e in entries" :key="e.key" type="button" role="menuitem" class="menu__item" @click="e.run()"><KxzIcon :name="e.icon" size="16px" />{{ e.label }}</button>
        <hr class="menu__rule" />
        <button type="button" role="menuitem" class="menu__item" @click="signout"><KxzIcon name="logout" size="16px" />{{ t('bankHome.account.logout') }}</button>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.account{position:relative}
.identity{display:flex;align-items:center;gap:var(--app-space-2);width:100%;min-height:44px;padding:var(--app-space-1) var(--app-space-2);box-sizing:border-box;border:0;border-radius:var(--app-radius-md);background:none;color:var(--app-ink);font:inherit;text-align:left;cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.identity:hover,.identity[aria-expanded="true"]{background:var(--app-hover)}
.identity:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:-2px}
.account--collapsed .identity{justify-content:center;padding:var(--app-space-1) 0}
.avatar{flex:none;display:grid;place-items:center;width:28px;height:28px;border:1px solid var(--app-line);box-sizing:border-box;border-radius:var(--app-radius-pill);font-size:var(--app-text-sm);font-weight:600;background:var(--avatar-shade,#e8e8e8);color:var(--app-ink)}
/* 固定的 6 档暖灰保证旧 Chromium 和浅/深主题中都能读清姓名首字。 */
.avatar[data-shade="1"]{--avatar-shade:#dfdfdf}
.avatar[data-shade="2"]{--avatar-shade:#d6d6d6}
.avatar[data-shade="3"]{--avatar-shade:#c9c8c8}
.avatar[data-shade="4"]{--avatar-shade:#b6b6b6}
.avatar[data-shade="5"]{--avatar-shade:#a0a09f}
:root[theme-mode="dark"] .avatar{--avatar-shade:#302e2a}
:root[theme-mode="dark"] .avatar[data-shade="1"]{--avatar-shade:#3a3733}
:root[theme-mode="dark"] .avatar[data-shade="2"]{--avatar-shade:#44403b}
:root[theme-mode="dark"] .avatar[data-shade="3"]{--avatar-shade:#4f4a45}
:root[theme-mode="dark"] .avatar[data-shade="4"]{--avatar-shade:#5a5550}
:root[theme-mode="dark"] .avatar[data-shade="5"]{--avatar-shade:#655f5a}
.who{flex:1;min-width:0;overflow:hidden;font-size:var(--app-text-base);font-weight:500;text-overflow:ellipsis;white-space:nowrap}
.identity__chev{flex:none;color:var(--app-ink-2);transition:color var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-base) var(--app-ease-out)}
.identity:hover .identity__chev{color:var(--app-ink-2)}
.identity__chev.is-open{transform:rotate(-90deg);color:var(--app-ink)}
.menu{position:absolute;bottom:calc(100% + 6px);left:0;right:0;z-index:4;min-width:208px;padding:var(--app-space-1);box-sizing:border-box;background:var(--app-surface);border:1px solid var(--app-line);border-radius:var(--app-radius-lg);box-shadow:var(--app-elev-3);transform-origin:bottom left}
.account--collapsed .menu{right:auto}
.menu__who{display:grid;gap:2px;margin:0;padding:var(--app-space-2) var(--app-space-2) var(--app-space-2);line-height:1.35}
.menu__who strong{overflow:hidden;font-size:var(--app-text-base);font-weight:600;text-overflow:ellipsis;white-space:nowrap}
.menu__who small{overflow:hidden;color:var(--app-ink-3);font-size:var(--app-text-sm);text-overflow:ellipsis;white-space:nowrap}
.menu__item{display:flex;align-items:center;gap:var(--app-space-2);width:100%;min-height:36px;padding:0 var(--app-space-2);box-sizing:border-box;border:0;border-radius:var(--app-radius-sm);background:none;color:var(--app-ink);font:inherit;font-size:var(--app-text-base);text-align:left;cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.menu__item .t-icon{flex:none;color:var(--app-ink-2)}
.menu__item:hover{background:var(--app-hover)}
.menu__item:focus-visible{background:var(--app-hover);outline:2px solid var(--app-focus-border);outline-offset:-2px}
.menu__item:hover .t-icon,.menu__item:focus-visible .t-icon{color:var(--app-ink-2)}
.menu__rule{height:1px;margin:var(--app-space-1) calc(-1 * var(--app-space-1));border:0;background:var(--app-line)}
.account-pop-enter-active{transition:opacity var(--app-motion-base) var(--app-ease-out),transform var(--app-motion-base) var(--app-ease-spring)}
.account-pop-leave-active{transition:opacity var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-fast) var(--app-ease-out)}
.account-pop-enter-from,.account-pop-leave-to{opacity:0;transform:translateY(4px) scale(.97)}
@media (max-width:720px){.menu__item{min-height:44px}}
@media (prefers-reduced-motion:reduce){.account-pop-enter-active,.account-pop-leave-active,.identity,.identity__chev,.menu__item{transition:none}}
</style>
