import { createApp } from 'vue'
import App from './App.vue'
import SettingsWindow from './SettingsWindow.vue'
import ChatWindow from './ChatWindow.vue'
import TranslateWindow from './TranslateWindow.vue'
import PaletteWindow from './PaletteWindow.vue'
import PluginPanelWindow from './PluginPanelWindow.vue'
import PluginSettingsWindow from './PluginSettingsWindow.vue'

const which = new URLSearchParams(window.location.search).get('window')

const root = which === 'settings'
  ? SettingsWindow
  : which === 'chat'
    ? ChatWindow
    : which === 'translate'
      ? TranslateWindow
      : which === 'palette'
        ? PaletteWindow
        : which === 'plugin-panel'
          ? PluginPanelWindow
          : which === 'plugin-settings'
            ? PluginSettingsWindow
            : App

createApp(root).mount('#app')