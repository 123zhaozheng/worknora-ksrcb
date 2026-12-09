import { onMounted, onUnmounted, ref } from 'vue'

export function useCompactViewport() {
  const compact = ref(false)
  let match: MediaQueryList | undefined
  const sync = () => { compact.value = match?.matches ?? false }
  onMounted(() => {
    match = window.matchMedia('(max-width: 720px)')
    sync()
    match.addEventListener('change', sync)
  })
  onUnmounted(() => match?.removeEventListener('change', sync))
  return compact
}

const selector = 'a[href],button,input,select,textarea,summary,[tabindex]'

export function trapDialogTab(event: KeyboardEvent, root: HTMLElement, fallback: HTMLElement | null) {
  if (event.key !== 'Tab' || event.defaultPrevented) return
  const focusable = Array.from(root.querySelectorAll<HTMLElement>(selector)).filter(node =>
    node.tabIndex >= 0 && node.getClientRects().length > 0 && !node.matches(':disabled,[aria-disabled=true]') &&
    !node.closest('[hidden],[inert],[aria-hidden=true]') && getComputedStyle(node).visibility !== 'hidden',
  )
  const index = focusable.indexOf(document.activeElement as HTMLElement)
  if (index < 0 || (event.shiftKey ? index === 0 : index === focusable.length - 1)) {
    event.preventDefault()
    const next = event.shiftKey ? focusable.at(-1) : focusable[0]
    ;(next ?? fallback)?.focus({ preventScroll: true })
  }
}

export function restoreDialogFocus(opener: HTMLElement | null, fallback?: HTMLElement | null) {
  const target = opener?.isConnected && opener.getClientRects().length && !opener.matches(':disabled') &&
    !opener.closest('[hidden],[inert],[aria-hidden=true]') ? opener : fallback
  target?.focus({ preventScroll: true })
}
