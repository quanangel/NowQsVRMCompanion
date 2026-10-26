import { createApp } from 'vue'
import App from './App.vue'
import SettingsWindow from './SettingsWindow.vue'
import ChatWindow from './ChatWindow.vue'
import TranslateWindow from './TranslateWindow.vue'

const which = new URLSearchParams(window.location.search).get('window')

const root = which === 'settings'
  ? SettingsWindow
  : which === 'chat'
    ? ChatWindow
    : which === 'translate'
      ? TranslateWindow
      : App

createApp(root).mount('#app')