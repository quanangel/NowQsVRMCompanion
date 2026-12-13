<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { store } from '../stores/app'
import { sendUserMessage } from '../agent/core'
import { toggleVoiceInput } from '../voice/voiceInput'
import { deleteSession, newSession, renameSession, switchSession } from '../history'
import * as WindowService from '../../bindings/nowqsvrmcompanion/internal/window/windowservice'
import * as ConfigService from '../../bindings/nowqsvrmcompanion/internal/config/configservice'
import * as PluginService from '../../bindings/nowqsvrmcompanion/internal/plugin/pluginservice'
import * as SkillService from '../../bindings/nowqsvrmcompanion/internal/skill/skillservice'
import type { PluginCommandEntry } from '../../bindings/nowqsvrmcompanion/internal/plugin/models'
import type { SkillInfo } from '../../bindings/nowqsvrmcompanion/internal/skill/models'
import type { SessionSummary } from '../../bindings/nowqsvrmcompanion/internal/session/models'
import type { ChatActivity, ChatAttachment } from '../types'
import { speak, stopSpeaking } from '../voice/tts'
import MarkdownText from './MarkdownText.vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{ standalone?: boolean }>(), { standalone: false })

const { t, locale } = useI18n()

interface SlashItem {
  label: string
  description: string
  insert: string
  kind: 'builtin' | 'plugin' | 'skill'
}

const listEl = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLTextAreaElement | null>(null)
const composing = ref(false)
const stickToBottom = ref(true)
const copiedId = ref(0)
const speakingId = ref(0)
const slashHidden = ref(false)
const slashIndex = ref(0)
const sidebarOpen = ref(true)
const editingSessionId = ref('')
const editingTitle = ref('')
const renameInputEl = ref<HTMLInputElement | null>(null)
const expandedActivities = ref<Record<string, boolean>>({})
const fileInputEl = ref<HTMLInputElement | null>(null)
const dragging = ref(false)
const attachError = ref('')

// 人设昵称/头像字跟随设置（config:changed 时 store.config 整体刷新）。
const personaName = computed(() => store.config.persona?.name?.trim() || '小伴')
const personaChar = computed(() => Array.from(personaName.value)[0] || '伴')

const MAX_ATTACHMENTS = 4
const MAX_IMAGE_INPUT_BYTES = 20 * 1024 * 1024
const MAX_IMAGE_BYTES = 6 * 1024 * 1024
const MAX_TEXT_BYTES = 1024 * 1024
const MAX_OTHER_BYTES = 8 * 1024 * 1024
const MAX_TOTAL_BYTES = 16 * 1024 * 1024
const pluginCommands = ref<PluginCommandEntry[]>([])
const skillList = ref<SkillInfo[]>([])
const busySince = ref(0)
const nowTick = ref(Date.now())
const unsubs: Array<() => void> = []
let workTimer = 0

const messages = computed(() => store.chat.messages)
const sessions = computed(() => store.chat.sessions)
const sessionId = computed(() => store.chat.sessionId)

const channelLabel = computed(() => {
  if (store.gateway.offlineOnly) return t('chat.offline')
  return store.gateway.activeKind === 'cloud' ? t('chat.cloud') : t('chat.local')
})

const activeProvider = computed(() =>
  (store.gateway.providers ?? []).find((p) => p.id === store.gateway.activeProvider),
)
const modelLabel = computed(
  () => activeProvider.value?.model || activeProvider.value?.name || store.gateway.activeProvider || '',
)

const workingSeconds = computed(() =>
  busySince.value ? Math.max(0, Math.floor((nowTick.value - busySince.value) / 1000)) : 0,
)

const suggestions = computed(() => [
  { label: t('chat.sug.findSkill'), text: t('chat.sug.findSkillText') },
  { label: t('chat.sug.translate'), text: '/tr ' },
  { label: t('chat.sug.weekly'), text: t('chat.sug.weeklyText') },
  { label: t('chat.sug.skills'), text: '/skills' },
])

const slashMode = computed<{ kind: 'command' | 'skill'; query: string } | null>(() => {
  const draft = store.chat.draft
  if (!draft.startsWith('/') || draft.includes('\n') || slashHidden.value) return null
  if (draft === '/skill' || draft === '/skill ') return { kind: 'skill', query: '' }
  const skillPrefix = draft.match(/^\/skill\s+(.*)$/)
  if (skillPrefix) {
    const query = skillPrefix[1] ?? ''
    if (query.includes(' ')) return null
    return { kind: 'skill', query: query.toLowerCase() }
  }
  if (draft.includes(' ')) return null
  return { kind: 'command', query: draft.slice(1).toLowerCase() }
})

const slashItems = computed<SlashItem[]>(() => {
  const mode = slashMode.value
  if (!mode) return []
  if (mode.kind === 'skill') {
    return skillList.value
      .filter((s) => s.enabled && (s.id + ' ' + s.name).toLowerCase().includes(mode.query))
      .slice(0, 12)
      .map((s) => ({
        label: `/skill ${s.id}`,
        description: s.name + (s.description ? ` · ${s.description}` : ''),
        insert: `/skill ${s.id} `,
        kind: 'skill' as const,
      }))
  }
  const q = mode.query
  const items: SlashItem[] = [
    { label: '/tr', description: t('chat.slash.tr'), insert: '/tr ', kind: 'builtin' },
    { label: '/search', description: t('chat.slash.search'), insert: '/search ', kind: 'builtin' },
    { label: '/skills', description: t('chat.slash.skills'), insert: '/skills', kind: 'builtin' },
    { label: '/skill', description: t('chat.slash.skill'), insert: '/skill ', kind: 'builtin' },
    ...pluginCommands.value.map((c) => ({
      label: `/${c.name}`,
      description: c.description || c.usage || c.pluginName,
      insert: `/${c.name} `,
      kind: 'plugin' as const,
    })),
  ]
  return items
    .filter((i) => !q || i.label.toLowerCase().includes(q) || i.description.toLowerCase().includes(q))
    .slice(0, 12)
})

const slashOpen = computed(() => !slashHidden.value && slashItems.value.length > 0)
const slashEl = ref<HTMLElement | null>(null)

watch(slashItems, () => {
  slashIndex.value = 0
  void nextTick(() => {
    if (slashEl.value) slashEl.value.scrollTop = 0
  })
})

// 键盘移动时让选中项滚动到可视区域（与命令面板一致）
watch(slashIndex, async (idx) => {
  await nextTick()
  const nodes = slashEl.value?.querySelectorAll<HTMLElement>('.oc-slash-item')
  nodes?.[idx]?.scrollIntoView({ block: 'nearest' })
})

watch(
  () => store.chat.draft,
  async () => {
    await nextTick()
    resizeInput()
  },
)

const tailLength = computed(() => {
  const last = messages.value[messages.value.length - 1]
  return last ? last.text.length : 0
})

watch(
  [() => messages.value.length, tailLength, () => store.ui.busy],
  async () => {
    if (stickToBottom.value) {
      await nextTick()
      scrollToBottom('auto')
    }
  },
)

watch(
  () => store.ui.busy,
  (busy) => {
    if (busy) {
      busySince.value = Date.now()
      nowTick.value = Date.now()
      if (workTimer) window.clearInterval(workTimer)
      workTimer = window.setInterval(() => {
        nowTick.value = Date.now()
      }, 1000)
    } else {
      if (workTimer) window.clearInterval(workTimer)
      workTimer = 0
    }
  },
  { immediate: true },
)

async function loadCommands() {
  try {
    pluginCommands.value = (await PluginService.GetCommands()) ?? []
  } catch {
    pluginCommands.value = []
  }
  try {
    skillList.value = (await SkillService.ListSkills()) ?? []
  } catch {
    skillList.value = []
  }
}

function refreshSlashData() {
  void loadCommands()
}

function formatTime(ts?: number): string {
  if (!ts) return ''
  return new Date(ts).toLocaleTimeString(locale.value === 'en' ? 'en-US' : 'zh-CN', { hour: '2-digit', minute: '2-digit' })
}

function providerLabel(m: { kind?: string }): string {
  if (m.kind === 'cloud') return t('chat.cloud')
  if (m.kind === 'local') return t('chat.local')
  return ''
}

function activityIcon(kind: string): string {
  if (kind === 'skill') return '✦'
  if (kind === 'plugin') return '⚙'
  if (kind === 'web') return '🌐'
  return '⚒'
}

function activityTitle(a: ChatActivity): string {
  const prefix = t(a.kind === 'skill' ? 'chat.act.skill' : a.kind === 'plugin' ? 'chat.act.plugin' : a.kind === 'web' ? 'chat.act.web' : 'chat.act.tool')
  return `${prefix} · ${a.name}`
}

function activityStatus(a: ChatActivity): string {
  if (a.status === 'running') return t('chat.running')
  if (a.status === 'error') return t('chat.failed')
  return t('chat.done')
}

function activityDuration(a: ChatActivity): string {
  return a.durationMs ? `${(a.durationMs / 1000).toFixed(1)}s` : ''
}

function prettyActivity(raw?: string): string {
  if (!raw) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

function toggleActivity(id: string) {
  expandedActivities.value[id] = !expandedActivities.value[id]
}

const pendingAttachments = computed(() => store.chat.pendingAttachments)

function formatSize(bytes: number): string {
  if (!bytes) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

const TEXT_EXTENSIONS = new Set([
  'txt', 'md', 'markdown', 'json', 'jsonl', 'csv', 'tsv', 'log', 'yaml', 'yml',
  'xml', 'html', 'htm', 'css', 'js', 'jsx', 'ts', 'tsx', 'vue', 'go', 'py',
  'rs', 'java', 'c', 'cpp', 'h', 'hpp', 'cs', 'rb', 'php', 'sh', 'ps1', 'sql',
])

const IMAGE_EXTENSIONS = new Set(['png', 'jpg', 'jpeg', 'webp', 'gif', 'bmp', 'svg', 'avif'])

function isTextFile(file: File): boolean {
  if (file.type.startsWith('text/')) return true
  const ext = file.name.split('.').pop()?.toLowerCase() ?? ''
  return TEXT_EXTENSIONS.has(ext)
}

function isImageFile(file: File): boolean {
  if (file.type.startsWith('image/')) return true
  const ext = file.name.split('.').pop()?.toLowerCase() ?? ''
  return IMAGE_EXTENSIONS.has(ext)
}

function loadImage(src: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = () => reject(new Error(t('chat.img.decode')))
    img.src = src
  })
}

/** 大图先缩到最长边 1600，再按原格式编码；PNG 优先保留透明度。 */
async function prepareImage(file: File): Promise<string> {
  const url = URL.createObjectURL(file)
  try {
    const img = await loadImage(url)
    let width = img.naturalWidth || img.width
    let height = img.naturalHeight || img.height
    if (!width || !height) throw new Error(t('chat.img.size'))
    const maxSide = 1600
    const scale = Math.min(1, maxSide / Math.max(width, height))
    width = Math.max(1, Math.round(width * scale))
    height = Math.max(1, Math.round(height * scale))

    const canvas = document.createElement('canvas')
    canvas.width = width
    canvas.height = height
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error(t('chat.img.canvas'))

    const keepPNG = file.type === 'image/png'
    if (!keepPNG) {
      ctx.fillStyle = '#fff'
      ctx.fillRect(0, 0, width, height)
    }
    ctx.drawImage(img, 0, 0, width, height)

    let dataUrl = canvas.toDataURL(keepPNG ? 'image/png' : 'image/jpeg', 0.88)
    if (!dataUrl.startsWith('data:image')) throw new Error(t('chat.img.encode'))
    if (dataUrl.length > MAX_IMAGE_BYTES && !keepPNG) {
      dataUrl = canvas.toDataURL('image/jpeg', 0.78)
    }
    return dataUrl
  } finally {
    URL.revokeObjectURL(url)
  }
}

function attachmentID(): string {
  return `att-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
}

async function addFiles(files: File[]) {
  attachError.value = ''
  // 每次 await 后重读实时数组：removeAttachment/发送会整体替换数组，持旧引用会静默丢附件；
  // 并发添加也按最新状态重算余量/总大小，免超限
  const cur = () => store.chat.pendingAttachments
  const totalOf = () => cur().reduce((sum, a) => sum + a.size, 0)
  const full = () => cur().length >= MAX_ATTACHMENTS
  for (const file of files) {
    if (full()) {
      attachError.value = t('chat.attachErr.maxCount', { n: MAX_ATTACHMENTS })
      break
    }
    if (totalOf() + file.size > MAX_TOTAL_BYTES) {
      attachError.value = t('chat.attachErr.total12')
      break
    }
    if (isImageFile(file)) {
      if (file.size > MAX_IMAGE_INPUT_BYTES) {
        attachError.value = t('chat.attachErr.image20', { name: file.name })
        continue
      }
      try {
        const dataUrl = await prepareImage(file)
        const storedSize = Math.ceil(dataUrl.length * 0.75)
        if (dataUrl.length > MAX_IMAGE_BYTES) {
          attachError.value = t('chat.attachErr.image6', { name: file.name })
          continue
        }
        if (full() || totalOf() + storedSize > MAX_TOTAL_BYTES) {
          attachError.value = t('chat.attachErr.total16')
          break
        }
        cur().push({ id: attachmentID(), name: file.name, type: file.type || 'image/*', size: storedSize, dataUrl })
      } catch {
        attachError.value = t('chat.attachErr.imageRead', { name: file.name })
      }
      continue
    }
    if (isTextFile(file)) {
      if (file.size > MAX_TEXT_BYTES) {
        attachError.value = t('chat.attachErr.text1', { name: file.name })
        continue
      }
      try {
        const text = await file.text()
        if (full() || totalOf() + file.size > MAX_TOTAL_BYTES) {
          attachError.value = t('chat.attachErr.total12')
          break
        }
        cur().push({ id: attachmentID(), name: file.name, type: file.type, size: file.size, text })
      } catch {
        attachError.value = t('chat.attachErr.fileRead', { name: file.name })
      }
      continue
    }
    if (file.size > MAX_OTHER_BYTES) {
      attachError.value = t('chat.attachErr.other8', { name: file.name })
      continue
    }
    cur().push({ id: attachmentID(), name: file.name, type: file.type, size: file.size })
  }
}

function onFileChange(e: Event) {
  const input = e.target as HTMLInputElement
  const files = Array.from(input.files ?? [])
  input.value = ''
  if (files.length) void addFiles(files)
}

function onDropFiles(e: DragEvent) {
  dragging.value = false
  const files = Array.from(e.dataTransfer?.files ?? [])
  if (files.length) void addFiles(files)
}

function onPasteFiles(e: ClipboardEvent) {
  const data = e.clipboardData
  if (!data) return
  const files = Array.from(data.files ?? [])
  if (files.length === 0 && data.items) {
    for (const item of Array.from(data.items)) {
      if (item.kind !== 'file') continue
      const file = item.getAsFile()
      if (file) files.push(file)
    }
  }
  if (files.length) {
    e.preventDefault()
    void addFiles(files)
  }
}

function removeAttachment(id: string) {
  store.chat.pendingAttachments = store.chat.pendingAttachments.filter((a) => a.id !== id)
}

function openFilePicker() {
  fileInputEl.value?.click()
}

function scrollToBottom(behavior: ScrollBehavior = 'smooth') {
  const el = listEl.value
  if (!el) return
  el.scrollTo({ top: el.scrollHeight, behavior })
  stickToBottom.value = true
}

function onScroll() {
  const el = listEl.value
  if (!el) return
  stickToBottom.value = el.scrollHeight - el.scrollTop - el.clientHeight < 90
}

function resizeInput() {
  const el = inputEl.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = `${Math.min(el.scrollHeight, 140)}px`
}

function onInput() {
  slashHidden.value = false
  resizeInput()
}

function chooseSlash(item: SlashItem) {
  store.chat.draft = item.insert
  slashHidden.value = item.insert !== '/skill '
  slashIndex.value = 0
  void nextTick(() => {
    inputEl.value?.focus()
    resizeInput()
  })
}

function submit() {
  if (store.ui.busy || (!store.chat.draft.trim() && store.chat.pendingAttachments.length === 0)) return
  void sendUserMessage(store.chat.draft)
}

function onKeydown(e: KeyboardEvent) {
  if (composing.value) return
  if (slashOpen.value) {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      slashIndex.value = (slashIndex.value + 1) % slashItems.value.length
      return
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      slashIndex.value = (slashIndex.value - 1 + slashItems.value.length) % slashItems.value.length
      return
    }
    if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey)) {
      e.preventDefault()
      const item = slashItems.value[slashIndex.value]
      if (!item) return
      if (e.key === 'Enter' && item.label === store.chat.draft.trim()) {
        submit()
        return
      }
      chooseSlash(item)
      return
    }
    if (e.key === 'Escape') {
      e.preventDefault()
      slashHidden.value = true
      return
    }
  }
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault()
    submit()
  }
}

function useSuggestion(text: string) {
  store.chat.draft = text
  slashHidden.value = false
  void nextTick(() => {
    inputEl.value?.focus()
    resizeInput()
  })
}

async function copyMessage(text: string, id: number) {
  try {
    await navigator.clipboard.writeText(text)
    copiedId.value = id
    window.setTimeout(() => {
      if (copiedId.value === id) copiedId.value = 0
    }, 1500)
  } catch {
    /* ignore */
  }
}

async function speakMessage(m: { id: number; text: string }) {
  if (speakingId.value === m.id) {
    await stopSpeaking()
    speakingId.value = 0
    return
  }
  speakingId.value = m.id
  try {
    await speak(m.text)
  } catch {
    /* ignore */
  } finally {
    if (speakingId.value === m.id) speakingId.value = 0
  }
}

async function startNewSession() {
  if (store.ui.busy) return
  await newSession()
  stickToBottom.value = true
  focusInput()
}

async function selectSession(id: string) {
  if (store.ui.busy || id === store.chat.sessionId) return
  await switchSession(id)
  stickToBottom.value = true
  await nextTick()
  scrollToBottom('auto')
  focusInput()
}

function beginRename(s: SessionSummary) {
  editingSessionId.value = s.id
  editingTitle.value = s.title
  void nextTick(() => renameInputEl.value?.focus())
}

async function commitRename(id: string) {
  if (editingSessionId.value !== id) return
  const title = editingTitle.value.trim()
  editingSessionId.value = ''
  if (!title) return
  const current = sessions.value.find((s) => s.id === id)
  if (current && current.title !== title) await renameSession(id, title)
}

function cancelRename() {
  editingSessionId.value = ''
}

async function removeSession(s: SessionSummary) {
  if (store.ui.busy) return
  if (!window.confirm(t('chat.confirmDelete', { title: s.title }))) return
  await deleteSession(s.id)
  stickToBottom.value = true
  focusInput()
}

function formatSessionTime(ts: number): string {
  if (!ts) return ''
  const d = new Date(ts)
  const now = new Date()
  if (d.toDateString() === now.toDateString()) {
    return d.toLocaleTimeString(locale.value === 'en' ? 'en-US' : 'zh-CN', { hour: '2-digit', minute: '2-digit' })
  }
  return `${d.getMonth() + 1}/${d.getDate()}`
}

function openSettings() {
  void WindowService.ShowSettings()
}

// 置顶开关：与设置→界面→「对话窗口置顶」同一配置，保存后立即生效并广播。
async function toggleTopmost() {
  const ui = { ...store.config.ui, chatAlwaysOnTop: !store.config.ui.chatAlwaysOnTop }
  try {
    await ConfigService.SaveUI(ui)
    store.config.ui = ui
    await WindowService.ApplyUI()
    void Events.Emit('config:changed', {})
  } catch {
    /* 保存失败保持原状态 */
  }
}

async function closePanel() {
  if (props.standalone) {
    await WindowService.HideChat()
  } else {
    store.ui.chatOpen = false
  }
}

function focusInput() {
  void nextTick(() => inputEl.value?.focus())
}

onMounted(() => {
  void loadCommands()
  unsubs.push(Events.On('plugins:changed', () => void loadCommands()))
  window.addEventListener('focus', refreshSlashData)
  focusInput()
})

onBeforeUnmount(() => {
  for (const off of unsubs) off()
  window.removeEventListener('focus', refreshSlashData)
  if (workTimer) window.clearInterval(workTimer)
})
</script>

<template>
  <Transition name="panel">
    <div
      v-if="props.standalone || store.ui.chatOpen"
      class="chat-panel oc-chat"
      :class="{ standalone: props.standalone, dragging }"
      @pointerdown.stop
      @dragover.prevent="dragging = true"
      @dragleave="dragging = false"
      @drop.prevent="onDropFiles"
    >
      <div class="oc-shell">
        <aside v-show="sidebarOpen" class="oc-sidebar">
          <div class="oc-sidebar-head">
            <span class="oc-sidebar-title">{{ t('chat.sessions') }}</span>
            <button class="oc-icon-btn" :title="t('chat.newSession')" @click="startNewSession">＋</button>
          </div>
          <div class="oc-session-list">
            <div
              v-for="s in sessions"
              :key="s.id"
              class="oc-session"
              :class="{ active: s.id === sessionId }"
              @click="selectSession(s.id)"
            >
              <div class="oc-session-main">
                <input
                  v-if="editingSessionId === s.id"
                  ref="renameInputEl"
                  v-model="editingTitle"
                  class="oc-session-rename"
                  @click.stop
                  @keydown.enter.prevent="commitRename(s.id)"
                  @keydown.esc.prevent="cancelRename"
                  @blur="commitRename(s.id)"
                />
                <template v-else>
                  <div class="oc-session-title">{{ s.title }}</div>
                  <div class="oc-session-preview">{{ s.preview || t('chat.emptyPreview') }}</div>
                </template>
              </div>
              <div class="oc-session-side">
                <span class="oc-session-time">{{ formatSessionTime(s.updatedAt) }}</span>
                <div v-if="editingSessionId !== s.id" class="oc-session-actions">
                  <button class="oc-session-action" :title="t('chat.rename')" @click.stop="beginRename(s)">{{ t('chat.renameShort') }}</button>
                  <button class="oc-session-action" :title="t('chat.del')" @click.stop="removeSession(s)">{{ t('chat.deleteShort') }}</button>
                </div>
              </div>
            </div>
            <div v-if="sessions.length === 0" class="oc-session-empty">{{ t('chat.noSessions') }}</div>
          </div>
          <div class="oc-sidebar-foot">{{ t('chat.sessionCount', { n: sessions.length }, sessions.length) }}</div>
        </aside>

        <div class="oc-main">
          <header class="oc-header">
            <button class="oc-icon-btn" :title="t('chat.toggleSidebar')" @click="sidebarOpen = !sidebarOpen">☰</button>
            <div class="oc-brand">
          <img class="oc-logo" src="/nowqs-logo.svg" alt="NowQs" />
          <div class="oc-brand-text">
            <div class="oc-title">{{ personaName }}</div>
            <div class="oc-subtitle">
              <span class="oc-dot" :class="store.gateway.activeKind"></span>
              {{ channelLabel }}
              <span v-if="modelLabel"> · {{ modelLabel }}</span>
            </div>
          </div>
        </div>
        <div class="oc-header-actions">
          <button class="oc-icon-btn" :title="t('chat.newSession')" @click="startNewSession">＋</button>
          <button
            class="oc-icon-btn"
            :class="{ 'oc-pin-off': !store.config.ui.chatAlwaysOnTop }"
            :title="store.config.ui.chatAlwaysOnTop ? t('chat.unpin') : t('chat.pin')"
            @click="toggleTopmost"
          >📌</button>
          <button class="oc-icon-btn" :title="t('chat.settings')" @click="openSettings">⚙</button>
          <button class="oc-icon-btn" :title="t('common.close')" @click="closePanel">×</button>
        </div>
      </header>

      <div ref="listEl" class="chat-list oc-list" @scroll="onScroll">
        <div v-if="messages.length === 0" class="oc-empty">
          <div class="oc-empty-avatar">{{ personaChar }}</div>
          <h2>{{ t('chat.emptyTitle') }}</h2>
          <p>{{ t('chat.emptySub') }}</p>
          <div class="oc-suggestions">
            <button v-for="s in suggestions" :key="s.label" class="oc-suggestion" @click="useSuggestion(s.text)">
              {{ s.label }}
            </button>
          </div>
        </div>

        <div v-for="m in messages" :key="m.id" class="oc-row" :class="m.role">
          <div v-if="m.role === 'assistant'" class="oc-avatar assistant">{{ personaChar }}</div>
          <div class="oc-message">
            <div class="oc-meta">
              <span class="oc-author">{{ m.role === 'user' ? t('chat.you') : personaName }}</span>
              <span v-if="m.streaming" class="oc-working">{{ t('chat.thinking', { s: workingSeconds }) }}</span>
              <span v-else class="oc-time">{{ formatTime(m.ts) }}</span>
              <span v-if="m.role === 'assistant' && providerLabel(m)" class="msg-badge">{{ providerLabel(m) }}</span>
            </div>
            <div v-if="m.activities?.length" class="oc-activities">
              <div v-for="a in m.activities" :key="a.id" class="oc-activity" :class="a.status">
                <button class="oc-activity-head" @click="toggleActivity(a.id)">
                  <span class="oc-activity-icon">{{ activityIcon(a.kind) }}</span>
                  <span class="oc-activity-name">{{ activityTitle(a) }}</span>
                  <span class="oc-activity-status">
                    <span class="oc-activity-dot"></span>
                    {{ activityStatus(a) }}
                    <template v-if="activityDuration(a)"> · {{ activityDuration(a) }}</template>
                  </span>
                  <span class="oc-activity-caret">{{ expandedActivities[a.id] ? '▾' : '▸' }}</span>
                </button>
                <div v-if="expandedActivities[a.id]" class="oc-activity-body">
                  <div v-if="a.arguments" class="oc-activity-section">
                    <label>{{ t('chat.args') }}</label>
                    <pre>{{ prettyActivity(a.arguments) }}</pre>
                  </div>
                  <div v-if="a.result" class="oc-activity-section">
                    <label>{{ t('chat.result') }}</label>
                    <pre>{{ a.result }}</pre>
                  </div>
                  <div v-if="a.error" class="oc-activity-section error">
                    <label>{{ t('chat.error') }}</label>
                    <pre>{{ a.error }}</pre>
                  </div>
                  <div v-if="!a.arguments && !a.result && !a.error" class="oc-activity-section">
                    <label>{{ t('chat.status') }}</label>
                    <pre>{{ activityStatus(a) }}</pre>
                  </div>
                </div>
              </div>
            </div>
            <div
              class="oc-bubble"
              :class="{ user: m.role === 'user', error: !!m.error, streaming: !!m.streaming }"
            >
              <div v-if="m.attachments?.length" class="oc-attachments">
                <div v-for="a in m.attachments" :key="a.id" class="oc-attachment">
                  <img v-if="a.dataUrl" :src="a.dataUrl" :alt="a.name" />
                  <span v-else class="oc-attachment-icon">📄</span>
                  <div class="oc-attachment-info">
                    <span class="oc-attachment-name">{{ a.name }}</span>
                    <span class="oc-attachment-size">{{ formatSize(a.size) }}</span>
                  </div>
                </div>
              </div>
              <MarkdownText v-if="m.text && !m.error" :text="m.text" />
              <span v-if="!m.text && m.streaming" class="oc-typing"><i></i><i></i><i></i></span>
              <span v-if="m.streaming && m.text" class="bubble-cursor">▍</span>
            </div>
            <div v-if="m.error" class="msg-error">{{ m.error }}</div>
            <div v-if="m.text && !m.error" class="oc-actions">
              <button class="oc-action" @click="copyMessage(m.text, m.id)">
                {{ copiedId === m.id ? t('chat.copied') : t('chat.copy') }}
              </button>
              <button v-if="m.role === 'assistant'" class="oc-action" @click="speakMessage(m)">
                {{ speakingId === m.id ? t('chat.stop') : t('chat.speak') }}
              </button>
            </div>
          </div>
          <div v-if="m.role === 'user'" class="oc-avatar user">{{ t('chat.you') }}</div>
        </div>
      </div>

      <button v-if="!stickToBottom" class="oc-jump" @click="scrollToBottom('smooth')">{{ t('chat.jumpBottom') }}</button>

      <div class="oc-composer-wrap">
        <div v-if="slashOpen" ref="slashEl" class="oc-slash">
          <div class="oc-slash-title">{{ slashMode?.kind === 'skill' ? t('chat.selectSkill') : t('chat.commands') }}</div>
          <button
            v-for="(item, idx) in slashItems"
            :key="item.label"
            class="oc-slash-item"
            :class="{ active: idx === slashIndex }"
            @mousedown.prevent="chooseSlash(item)"
            @mouseenter="slashIndex = idx"
          >
            <span class="oc-slash-label">{{ item.label }}</span>
            <span class="oc-slash-desc">{{ item.description }}</span>
          </button>
        </div>

        <div v-if="pendingAttachments.length > 0 || attachError" class="oc-pending-wrap">
          <div v-for="a in pendingAttachments" :key="a.id" class="oc-pending-item">
            <img v-if="a.dataUrl" :src="a.dataUrl" :alt="a.name" />
            <span v-else class="oc-pending-icon">📄</span>
            <div class="oc-pending-info">
              <span class="oc-pending-name">{{ a.name }}</span>
              <span class="oc-pending-size">{{ formatSize(a.size) }}</span>
            </div>
            <button class="oc-pending-remove" :title="t('chat.removeAttachment')" @click="removeAttachment(a.id)">×</button>
          </div>
          <div v-if="attachError" class="oc-attach-error">{{ attachError }}</div>
        </div>

        <input ref="fileInputEl" type="file" multiple style="display: none" @change="onFileChange" />

        <div class="oc-composer">
          <button class="oc-icon-btn oc-attach" :title="t('chat.attachTitle')" @click="openFilePicker">{{ t('chat.attach') }}</button>
          <button
            class="oc-icon-btn oc-voice"
            :class="{ on: store.ui.listening }"
            :title="store.ui.listening ? t('chat.listeningTitle') : t('chat.micTitle')"
            @click="toggleVoiceInput"
          >
            {{ store.ui.listening ? t('chat.listening') : t('chat.mic') }}
          </button>
          <textarea
            ref="inputEl"
            v-model="store.chat.draft"
            class="oc-input"
            rows="1"
            :placeholder="t('chat.inputPlaceholder', { name: personaName })"
            :disabled="store.ui.busy"
            @input="onInput"
            @keydown="onKeydown"
            @paste="onPasteFiles"
            @compositionstart="composing = true"
            @compositionend="composing = false"
          />
          <button
            class="oc-send"
            :disabled="store.ui.busy || (!store.chat.draft.trim() && pendingAttachments.length === 0)"
            :title="t('chat.send')"
            @click="submit"
          >
            ↑
          </button>
        </div>
        <div class="oc-hint">
          <span>{{ t('chat.composerHint') }}</span>
          <span>{{ store.chat.draft.length }}</span>
        </div>
      </div>
        </div>
      </div>
    </div>
  </Transition>
</template>
