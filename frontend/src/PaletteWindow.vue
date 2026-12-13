<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import * as WindowService from '../bindings/nowqsvrmcompanion/internal/window/windowservice'
import * as ConfigService from '../bindings/nowqsvrmcompanion/internal/config/configservice'
import * as PluginService from '../bindings/nowqsvrmcompanion/internal/plugin/pluginservice'
import * as ClipboardService from '../bindings/nowqsvrmcompanion/internal/clipboard/clipboardservice'
import * as SearchService from '../bindings/nowqsvrmcompanion/internal/search/searchservice'
import type { PluginCommandEntry, PluginInfo } from '../bindings/nowqsvrmcompanion/internal/plugin/models'
import type { SearchItem } from '../bindings/nowqsvrmcompanion/internal/search/models'
import { useI18n } from 'vue-i18n'

interface PaletteItem {
  id: string
  title: string
  subtitle: string
  group: string
  keywords: string[]
  keepOpen?: boolean
  run: (args: string) => Promise<void> | void
}

const RECENT_KEY = 'vrc.palette.recent'
const MAX_RESULTS = 30

const { t } = useI18n()

const query = ref('')
const selected = ref(0)
const error = ref('')
const composing = ref(false)
const recentIds = ref<string[]>([])
const pluginCommands = ref<PluginCommandEntry[]>([])
const pluginPanels = ref<PluginInfo[]>([])
const clipText = ref('')
const searchItems = ref<SearchItem[]>([])
let searchTimer = 0
const inputEl = ref<HTMLInputElement | null>(null)
const listEl = ref<HTMLElement | null>(null)

// 键盘移动时让选中项滚动到可视区域
watch(selected, async (idx) => {
  await nextTick()
  const nodes = listEl.value?.querySelectorAll<HTMLElement>('.palette-item')
  nodes?.[idx]?.scrollIntoView({ block: 'nearest' })
})
const unsubs: Array<() => void> = []

function loadRecent() {
  try {
    const raw = localStorage.getItem(RECENT_KEY)
    recentIds.value = raw ? (JSON.parse(raw) as string[]) : []
  } catch {
    recentIds.value = []
  }
}

function rememberRecent(id: string) {
  if (!id) return
  const next = [id, ...recentIds.value.filter((x) => x !== id)].slice(0, 12)
  recentIds.value = next
  try {
    localStorage.setItem(RECENT_KEY, JSON.stringify(next))
  } catch {
    /* ignore */
  }
}

function clearRecent() {
  recentIds.value = []
  try {
    localStorage.removeItem(RECENT_KEY)
  } catch {
    /* ignore */
  }
}

const builtins = computed<PaletteItem[]>(() => [
  {
    id: 'builtin.chat',
    title: t('palette.chat'),
    subtitle: t('palette.chatSub'),
    group: 'command',
    keywords: ['chat', 'duihua', 'liaotian', 'dh', 'lt', '聊天'],
    run: () => WindowService.ShowChat(),
  },
  {
    id: 'builtin.translate',
    title: t('palette.translate'),
    subtitle: t('palette.translateSub'),
    group: 'command',
    keywords: ['translate', 'fanyi', 'fy', '翻译'],
    run: () => WindowService.ShowTranslate(),
  },
  {
    id: 'builtin.settings',
    title: t('palette.settings'),
    subtitle: t('palette.settingsSub'),
    group: 'command',
    keywords: ['settings', 'shezhi', 'sz', '设置'],
    run: () => WindowService.ShowSettings(),
  },
  {
    id: 'builtin.toggleVisible',
    title: t('palette.toggleVisible'),
    subtitle: t('palette.toggleVisibleSub'),
    group: 'command',
    keywords: ['hide', 'show', 'yincang', 'yc', '显示', '隐藏'],
    run: () => WindowService.ToggleVisible(),
  },
  {
    id: 'builtin.clickThrough',
    title: t('palette.clickThrough'),
    subtitle: t('palette.clickThroughSub'),
    group: 'command',
    keywords: ['clickthrough', 'chuangtou', 'ct', '穿透'],
    run: async () => {
      const on = await WindowService.IsClickThrough()
      await WindowService.SetClickThrough(!on)
      void Events.Emit('ui:click-through-changed', !on)
    },
  },
  {
    id: 'builtin.nap',
    title: t('palette.nap'),
    subtitle: t('palette.napSub'),
    group: 'avatar',
    keywords: ['nap', 'dadu', 'dz', '打盹'],
    run: () => {
      void Events.Emit('companion:nap-preview', {})
    },
  },
  {
    id: 'builtin.voice',
    title: t('palette.voice'),
    subtitle: t('palette.voiceSub'),
    group: 'command',
    keywords: ['voice', 'yuyin', 'yy', '语音'],
    run: async () => {
      await WindowService.ShowChat()
      void Events.Emit('chat:voice-input', {})
    },
  },
  {
    id: 'builtin.reloadModel',
    title: t('palette.reloadModel'),
    subtitle: t('palette.reloadModelSub'),
    group: 'avatar',
    keywords: ['reload', 'model', 'chongzai', 'cz', '模型'],
    run: () => {
      void Events.Emit('ui:reload-model', {})
    },
  },
  {
    id: 'builtin.resetView',
    title: t('palette.resetView'),
    subtitle: t('palette.resetViewSub'),
    group: 'avatar',
    keywords: ['view', 'reset', 'shijiao', 'sj', '视角'],
    run: async () => {
      await ConfigService.SaveView({ scale: 1, yaw: 0, pitch: 0 })
      void Events.Emit('config:changed', {})
    },
  },
  {
    id: 'builtin.modelsDir',
    title: t('palette.modelsDir'),
    subtitle: t('palette.modelsDirSub'),
    group: 'system',
    keywords: ['models', 'moxing', 'mx', '模型目录'],
    run: () => ConfigService.OpenModelsDir(),
  },
  {
    id: 'builtin.pluginsDir',
    title: t('palette.pluginsDir'),
    subtitle: t('palette.pluginsDirSub'),
    group: 'system',
    keywords: ['plugins', 'chajian', 'cj', '插件'],
    run: () => PluginService.OpenPluginsDir(),
  },
  {
    id: 'builtin.clearRecent',
    title: t('palette.clearRecent'),
    subtitle: t('palette.clearRecentSub'),
    group: 'system',
    keywords: ['clear', 'qingkong', 'qk', '最近'],
    keepOpen: true,
    run: () => {
      clearRecent()
      query.value = ''
      selected.value = 0
    },
  },
])

const pluginItems = computed<PaletteItem[]>(() =>
  pluginCommands.value.map((c) => ({
    id: `plugin:${c.pluginId}:${c.name}`,
    title: c.usage || `/${c.name}`,
    subtitle: `${c.pluginName}${c.description ? ' · ' + c.description : ''}`,
    group: 'plugin',
    keywords: [c.name, c.pluginName],
    run: async (args: string) => {
      const res = await PluginService.InvokeCommand(c.name, args)
      const text = (res?.text ?? '').trim()
      if (text) {
        void Events.Emit('ui:chat-reply', { text })
        void Events.Emit('chat:append', { text, speak: !!res?.speak })
      }
    },
  })),
)

const all = computed<PaletteItem[]>(() => [...builtins.value, ...clipboardItems.value, ...panelItems.value, ...pluginItems.value])

const panelItems = computed<PaletteItem[]>(() =>
  pluginPanels.value.map((p) => ({
    id: `panel:${p.id}`,
    title: t('palette.openPanel', { name: p.panel?.title ?? p.name }),
    subtitle: t('palette.panelSub', { name: p.name }),
    group: 'plugin',
    keywords: [p.panel?.title ?? p.name, p.name, 'panel', 'mianban', '面板'],
    run: async () => {
      await PluginService.OpenPanel(p.id)
    },
  })),
)

const clipboardItems = computed<PaletteItem[]>(() => {
  const text = clipText.value.trim()
  if (!text) return []
  const preview = text.replace(/\s+/g, ' ').slice(0, 60)
  return [
    {
      id: 'clip.translate',
      title: t('palette.clipTranslate'),
      subtitle: preview,
      group: 'clipboard',
      keywords: ['clipboard', 'jianqieban', 'jqb', 'fanyi', '剪贴板'],
      run: async () => {
        await WindowService.RequestTranslate(text)
      },
    },
    {
      id: 'clip.toChat',
      title: t('palette.clipToChat'),
      subtitle: preview,
      group: 'clipboard',
      keywords: ['paste', 'zhantie', 'jt', 'jianqieban', '剪贴板'],
      run: async () => {
        await WindowService.ShowChat()
        void Events.Emit('chat:fill', { text })
      },
    },
  ]
})

async function loadClipboard() {
  try {
    clipText.value = ((await ClipboardService.GetText()) ?? '').slice(0, 4000)
  } catch {
    clipText.value = ''
  }
}

function evalExpr(expr: string): number | null {
  const s = expr.replace(/\s+/g, '')
  if (!/^[0-9+\-*/().%]+$/.test(s) || !/[+\-*/%]/.test(s)) return null
  let i = 0
  const parseExpr = (): number => {
    let v = parseTerm()
    while (s[i] === '+' || s[i] === '-') {
      const op = s[i++]
      const r = parseTerm()
      v = op === '+' ? v + r : v - r
    }
    return v
  }
  const parseTerm = (): number => {
    let v = parseFactor()
    while (s[i] === '*' || s[i] === '/' || s[i] === '%') {
      const op = s[i++]
      const r = parseFactor()
      v = op === '*' ? v * r : op === '/' ? (r === 0 ? NaN : v / r) : v % r
    }
    return v
  }
  const parseFactor = (): number => {
    if (s[i] === '-') {
      i++
      return -parseFactor()
    }
    if (s[i] === '+') {
      i++
      return parseFactor()
    }
    if (s[i] === '(') {
      i++
      const v = parseExpr()
      if (s[i] === ')') i++
      return v
    }
    const start = i
    while (i < s.length && /[0-9.]/.test(s[i])) i++
    if (start === i) return NaN
    return parseFloat(s.slice(start, i))
  }
  try {
    const v = parseExpr()
    if (i !== s.length || !Number.isFinite(v)) return null
    return v
  } catch {
    return null
  }
}

function formatNumber(v: number): string {
  if (Number.isInteger(v)) return String(v)
  return String(Math.round(v * 1e8) / 1e8)
}

const calcItem = computed<PaletteItem | null>(() => {
  const q = query.value.trim()
  if (!q) return null
  const value = evalExpr(q)
  if (value === null) return null
  const text = formatNumber(value)
  return {
    id: 'calc',
    title: `= ${text}`,
    subtitle: t('palette.calcSub'),
    group: 'calc',
    keywords: [],
    keepOpen: false,
    run: async () => {
      try {
        await navigator.clipboard.writeText(text)
      } catch {
        /* ignore */
      }
    },
  }
})

let searchSeq = 0 // 代数：慢的旧查询后到不得覆盖新结果（快速输入+搜索延迟不均）
watch(query, (value) => {
  window.clearTimeout(searchTimer)
  const q = value.trim()
  if (!q) {
    searchItems.value = []
    return
  }
  searchTimer = window.setTimeout(() => {
    const seq = ++searchSeq
    void SearchService.Search(q)
      .then((list) => {
        if (seq !== searchSeq) return
        searchItems.value = list ?? []
      })
      .catch(() => {
        if (seq !== searchSeq) return
        searchItems.value = []
      })
  }, 160)
})

const searchPalette = computed<PaletteItem[]>(() =>
  searchItems.value.map((it) => ({
    id: `search:${it.path}`,
    title: it.title,
    subtitle: t('palette.searchSub', { kind: t(it.kind === 'app' ? 'palette.groups.app' : 'palette.groups.file'), path: it.subtitle }),
    group: it.kind === 'app' ? 'app' : 'file',
    keywords: [it.subtitle],
    run: async () => {
      await SearchService.OpenPath(it.path)
    },
  })),
)

const results = computed<PaletteItem[]>(() => {
  const q = query.value.trim().toLowerCase()
  const list: PaletteItem[] = []
  const calc = calcItem.value
  if (calc) list.push(calc)

  if (!q) {
    const byId = new Map(all.value.map((it) => [it.id, it]))
    for (const id of recentIds.value) {
      const it = byId.get(id)
      if (it) list.push(it)
    }
    const shown = new Set(list.map((it) => it.id))
    for (const it of all.value) {
      if (!shown.has(it.id)) list.push(it)
    }
    return list.slice(0, MAX_RESULTS)
  }

  const scored: Array<{ item: PaletteItem; score: number }> = []
  for (const item of all.value) {
    let score = 0
    const hay = [item.title, item.subtitle, ...item.keywords].map((x) => x.toLowerCase())
    for (const s of hay) {
      if (s.startsWith(q)) score = Math.max(score, 100)
      else if (s.includes(q)) score = Math.max(score, 50)
    }
    if (score > 0) scored.push({ item, score })
  }
  scored.sort((a, b) => b.score - a.score)
  for (const s of scored) list.push(s.item)
  for (const it of searchPalette.value) {
    if (list.length >= MAX_RESULTS) break
    list.push(it)
  }
  return list.slice(0, MAX_RESULTS)
})

// 结果变少时收敛选中索引
watch(
  () => results.value.length,
  (len) => {
    if (len === 0) {
      selected.value = 0
      return
    }
    if (selected.value > len - 1) selected.value = len - 1
  },
)

function move(index: number) {
  const len = results.value.length
  if (len === 0) return
  selected.value = (index + len) % len
}

function commandArgs(item: PaletteItem): string {
  const q = query.value.trim()
  const firstToken = q.split(/\s+/)[0]
  const head = firstToken.replace(/^\//, '')
  if (item.group === 'plugin' && head.toLowerCase() === item.keywords[0].toLowerCase()) {
    // 按原始首 token（含 "/"）长度截取，避免剥掉 "/" 后少算 1 个字符。
    return q.slice(firstToken.length).trim()
  }
  return ''
}

async function execute(item?: PaletteItem) {
  const target = item ?? results.value[selected.value]
  if (!target) return
  error.value = ''
  try {
    await target.run(commandArgs(target))
    if (target.id !== 'calc') rememberRecent(target.id)
    if (!target.keepOpen) {
      window.setTimeout(() => WindowService.HidePalette(), 60)
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

function onKeydown(e: KeyboardEvent) {
  if (composing.value) return
  if (e.key === 'Escape') {
    e.preventDefault()
    void WindowService.HidePalette()
    return
  }
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    move(selected.value + 1)
    return
  }
  if (e.key === 'ArrowUp') {
    e.preventDefault()
    move(selected.value - 1)
    return
  }
  if (e.key === 'Home') {
    e.preventDefault()
    move(0)
    return
  }
  if (e.key === 'End') {
    e.preventDefault()
    move(results.value.length - 1)
    return
  }
  if (e.key === 'Enter') {
    e.preventDefault()
    void execute()
  }
}

async function loadPlugins() {
  try {
    pluginCommands.value = (await PluginService.GetCommands()) ?? []
    const list = (await PluginService.ListPlugins()) ?? []
    pluginPanels.value = list.filter((p) => p.enabled && !!p.panel)
  } catch {
    pluginCommands.value = []
    pluginPanels.value = []
  }
}

onMounted(() => {
  loadRecent()
  void loadPlugins()
  void loadClipboard()
  window.setTimeout(() => inputEl.value?.focus(), 30)
  unsubs.push(Events.On('plugins:changed', () => void loadPlugins()))
  unsubs.push(Events.On('ui:panel', (ev) => {
    const d = ev.data as { name?: string; open?: boolean } | null
    if (d?.name === 'palette' && d.open) {
      void loadClipboard()
      // 记录 154：开面板兜底重拉插件命令——窗口隐藏期间 plugins:changed 可能漏收
      // （WebKit 进程回收等），确保禁用插件的命令不残留。
      void loadPlugins()
    }
  }))
})

onBeforeUnmount(() => {
  window.clearTimeout(searchTimer)
  for (const off of unsubs) off()
})
</script>

<template>
  <div class="palette" @pointerdown.stop>
    <input
      ref="inputEl"
      v-model="query"
      class="palette-input"
      :placeholder="t('palette.placeholder')"
      spellcheck="false"
      @keydown="onKeydown"
      @compositionstart="composing = true"
      @compositionend="composing = false"
      @input="selected = 0"
    />
    <div class="palette-list" ref="listEl">
      <div v-if="results.length === 0" class="palette-empty">{{ t('palette.empty') }}</div>
      <button
        v-for="(item, index) in results"
        :key="item.id"
        class="palette-item"
        :class="{ on: index === selected }"
        @mouseenter="selected = index"
        @click="execute(item)"
      >
        <span class="palette-group">{{ t('palette.groups.' + item.group) }}</span>
        <span class="palette-text">
          <span class="palette-title">{{ item.title }}</span>
          <span class="palette-sub">{{ item.subtitle }}</span>
        </span>
      </button>
    </div>
    <div v-if="error" class="palette-error">{{ error }}</div>
  </div>
</template>