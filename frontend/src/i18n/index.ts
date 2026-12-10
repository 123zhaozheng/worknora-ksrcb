import { createI18n, type I18n } from 'vue-i18n'
import zhCN from './locales/zh-CN.ts'

/** The bank edition ships a single UI language. */
export const APP_LOCALE = 'zh-CN' as const

const i18n: I18n<Record<string, any>, {}, {}, string, false> = createI18n({
  legacy: false,
  locale: APP_LOCALE,
  fallbackLocale: APP_LOCALE,
  globalInjection: true,
  // Some translations intentionally embed `<strong>` markup rendered through sanitised v-html.
  warnHtmlMessage: false,
  messages: { [APP_LOCALE]: zhCN as Record<string, any> },
})

if (typeof document !== 'undefined' && document.documentElement) {
  document.documentElement.lang = APP_LOCALE
}

/** Kept for bootstrap compatibility: messages are bundled, so this resolves immediately. */
export function initI18n(): Promise<typeof APP_LOCALE> {
  return Promise.resolve(APP_LOCALE)
}

export default i18n
