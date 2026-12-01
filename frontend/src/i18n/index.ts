import { createI18n } from 'vue-i18n'
import zh from './zh'
import en from './en'

// 全局 i18n：所有窗口共用 main.ts 入口，故一处注入全窗口生效。
// 语言偏好在 config.ui.language（auto/zh/en），auto 由宿主按系统 UI 语言解析；
// config:changed 时实时切换无需重开（与主题同一模式）。
export const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  fallbackLocale: 'zh',
  messages: { zh, en },
})

// 非组件 TS（stores/agent 等）用的翻译函数。
export const t = i18n.global.t

export function setLocale(lang: string) {
  const l = lang === 'en' ? 'en' : 'zh'
  i18n.global.locale.value = l
  document.documentElement.lang = l === 'en' ? 'en' : 'zh-CN'
}
