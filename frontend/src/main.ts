import './wailsTransport'
import { createApp, defineAsyncComponent } from 'vue'
import { Events } from '@wailsio/runtime'
import App from './App.vue'
import * as ConfigService from '../bindings/nowqsvrmcompanion/internal/config/configservice'
import { i18n, setLocale } from './i18n'

// 全局主题（设置→通用）：light 白底玻璃 / dark 现暗色；html dataset 驱动 style.css 浅色覆盖。
// 所有窗口共用本入口，故一处注入全窗口生效；config:changed 时实时切换无需重开。
async function applyTheme() {
  try {
    const v = await ConfigService.GetView()
    document.documentElement.dataset.theme = v.ui.theme === 'dark' ? 'dark' : 'light'
  } catch {
    /* 取不到配置时保持深色基线 */
  }
}

// 全局语言（设置→通用）：auto 由宿主按系统 UI 语言解析为 zh/en，与主题同一注入/刷新模式。
async function applyLanguage() {
  try {
    setLocale(await ConfigService.EffectiveLanguage())
  } catch {
    /* 取不到配置时保持中文基线 */
  }
}
void applyTheme()
void applyLanguage()
Events.On('config:changed', () => {
  void applyTheme()
  void applyLanguage()
})

const which = new URLSearchParams(window.location.search).get('window')

// 按窗口懒加载：每个独立窗口只拉取自己的代码块，
// 主窗口的 three.js/VRM 依赖不会进入设置/翻译/面板等窗口的加载路径。
const root = which === 'settings'
  ? defineAsyncComponent(() => import('./SettingsWindow.vue'))
  : which === 'chat'
    ? defineAsyncComponent(() => import('./ChatWindow.vue'))
    : which === 'translate'
      ? defineAsyncComponent(() => import('./TranslateWindow.vue'))
      : which === 'palette'
        ? defineAsyncComponent(() => import('./PaletteWindow.vue'))
        : which === 'plugin-panel'
          ? defineAsyncComponent(() => import('./PluginPanelWindow.vue'))
          : which === 'plugin-settings'
            ? defineAsyncComponent(() => import('./PluginSettingsWindow.vue'))
            : which === 'plugins'
              ? defineAsyncComponent(() => import('./PluginsWindow.vue'))
              : which === 'skills'
                ? defineAsyncComponent(() => import('./SkillsWindow.vue'))
                : App

createApp(root).use(i18n).mount('#app')
