import { createApp, defineAsyncComponent } from 'vue'
import App from './App.vue'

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

createApp(root).mount('#app')
