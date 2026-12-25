<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Events } from '@wailsio/runtime'
import { store } from '../stores/app'
import * as ConfigService from '../../bindings/nowqsvrmcompanion/internal/config/configservice'
import * as LLMService from '../../bindings/nowqsvrmcompanion/internal/agent/llmservice'
import * as VoiceService from '../../bindings/nowqsvrmcompanion/internal/voice/voiceservice'
import * as WindowService from '../../bindings/nowqsvrmcompanion/internal/window/windowservice'
import * as ShortcutService from '../../bindings/nowqsvrmcompanion/internal/shortcut/shortcutservice'
import * as AsrService from '../../bindings/nowqsvrmcompanion/internal/voice/asrservice'
import * as WebSearchService from '../../bindings/nowqsvrmcompanion/internal/websearch/websearchservice'
import * as UpdateService from '../../bindings/nowqsvrmcompanion/internal/updater/service'
import { startRecording, stopRecording } from '../voice/recorder'
import type { AppInfo } from '../../bindings/nowqsvrmcompanion/internal/config/models'
import type { State as UpdateState } from '../../bindings/nowqsvrmcompanion/internal/updater/models'
import type { ProviderConfig } from '../../bindings/nowqsvrmcompanion/settings/models'
import type { VoiceInfo, VoicevoxStyleInfo, AsrRecognizer } from '../../bindings/nowqsvrmcompanion/internal/voice/models'
import { speak } from '../voice/tts'
import { langLabel } from '../translate/translator'
import { clearHistory } from '../history'
import { DEFAULT_PERSONA } from '../agent/persona'
import SuggestInput from './SuggestInput.vue'
import MarkdownText from './MarkdownText.vue'

const TTS_MODELS = ['tts-1', 'tts-1-hd', 'gpt-4o-mini-tts']
const TTS_VOICES = ['alloy', 'echo', 'fable', 'onyx', 'nova', 'shimmer']
const ASR_MODELS = ['whisper-1', 'FunAudioLLM/SenseVoiceSmall', 'gpt-4o-mini-transcribe']

const props = withDefaults(defineProps<{ standalone?: boolean }>(), { standalone: false })

const { t, te, locale } = useI18n()

const busy = ref(false)
const note = ref('')
const modelSuggestions = ref<string[]>([])
const modelLoading = ref(false)
const voices = ref<VoiceInfo[]>([])
const voicevoxStyles = ref<VoicevoxStyleInfo[]>([])
const recognizers = ref<AsrRecognizer[]>([])
const webSearchEnabled = ref(true)
const autostart = ref(false)
const apiKeyInput = ref('')

// 分类页签：每页只展示本类节，避免十几节排成一条长滚动列
const tab = ref<'llm' | 'voice' | 'avatar' | 'persona' | 'general' | 'about'>('llm')
const tabs = [
  { id: 'llm', label: 'settings.tabs.llm' },
  { id: 'voice', label: 'settings.tabs.voice' },
  { id: 'avatar', label: 'settings.tabs.avatar' },
  { id: 'persona', label: 'settings.tabs.persona' },
  { id: 'general', label: 'settings.tabs.general' },
  { id: 'about', label: 'settings.tabs.about' },
] as const
const bodyEl = ref<HTMLElement | null>(null)
const appInfo = ref<AppInfo | null>(null)
let appInfoLoading = false

async function loadAppInfo() {
  if (appInfo.value || appInfoLoading) return
  appInfoLoading = true
  try {
    appInfo.value = await ConfigService.GetAppInfo()
  } catch (e) {
    flash(t('settings.about.infoFailed', { err: e }))
  } finally {
    appInfoLoading = false
  }
}

// 主程序更新：状态由 Go 侧 update:state 事件推送，打开关于页时拉取一次快照。
const updateState = ref<UpdateState | null>(null)
const updateBusy = ref(false)
let updateStateLoading = false
const unsubs: Array<() => void> = []

async function loadUpdateState() {
  if (updateState.value || updateStateLoading) return
  updateStateLoading = true
  try {
    updateState.value = await UpdateService.GetUpdateState()
  } catch (e) {
    flash(t('settings.update.loadFailed', { err: e }))
  } finally {
    updateStateLoading = false
  }
}

unsubs.push(
  Events.On('update:state', (ev) => {
    const st = ev.data as UpdateState | null
    if (st && typeof st.status === 'string') updateState.value = st
  }),
)

onBeforeUnmount(() => {
  for (const off of unsubs) off()
})

const updateChecking = computed(() => {
  const s = updateState.value?.status
  return s === 'checking' || s === 'downloading' || s === 'verifying' || s === 'applying'
})

const updateNotes = computed(() => {
  const st = updateState.value
  if (!st) return ''
  return locale.value.startsWith('zh') ? st.notesZh || st.notesEn : st.notesEn || st.notesZh
})

const updateStatusText = computed(() => {
  const st = updateState.value
  if (!st) return ''
  switch (st.status) {
    case 'checking':
      return t('settings.update.statusChecking')
    case 'up_to_date':
      return t('settings.update.statusUpToDate', { version: `v${st.latestVersion || st.currentVersion}` })
    case 'available':
      return t('settings.update.statusAvailable', {
        current: `v${st.currentVersion}`,
        latest: `v${st.latestVersion}`,
      })
    case 'downloading':
      return t('settings.update.statusDownloading', {
        percent: Math.round((st.progress || 0) * 100),
        done: formatBytes(st.downloadedBytes),
        total: formatBytes(st.assetSize),
      })
    case 'verifying':
      return t('settings.update.statusVerifying')
    case 'staged':
      return st.autoInstall
        ? t('settings.update.statusStagedAuto')
        : t('settings.update.statusStagedManual')
    case 'applying':
      return t('settings.update.statusApplying')
    case 'error':
      return t('settings.update.statusError', { err: st.error || t('settings.update.unknownError') })
    default:
      return t('settings.update.statusIdle')
  }
})

function formatBytes(n: number): string {
  if (!n || n < 0) return '0 B'
  if (n < 1024) return `${n} B`
  const units = ['KB', 'MB', 'GB']
  let v = n / 1024
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(1)} ${units[i]}`
}

function formatUpdateTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(locale.value.startsWith('zh') ? 'zh-CN' : 'en-US')
}

async function refreshUpdateState() {
  try {
    updateState.value = await UpdateService.GetUpdateState()
  } catch {
    /* keep last snapshot */
  }
}

async function onAutoCheckChange(e: Event) {
  const enabled = (e.target as HTMLInputElement).checked
  try {
    await UpdateService.SetAutoCheck(enabled)
    if (updateState.value) updateState.value = { ...updateState.value, autoCheck: enabled }
  } catch (err) {
    if (updateState.value) updateState.value = { ...updateState.value, autoCheck: !enabled }
    flash(t('settings.update.setAutoCheckFailed', { err }))
  }
}

async function checkUpdate() {
  if (updateBusy.value) return
  updateBusy.value = true
  try {
    updateState.value = await UpdateService.CheckUpdate(true)
  } catch (e) {
    flash(t('settings.update.actionFailed', { err: e }))
  } finally {
    updateBusy.value = false
  }
}

async function downloadUpdate() {
  if (updateBusy.value) return
  updateBusy.value = true
  try {
    await UpdateService.DownloadUpdate()
  } catch (e) {
    flash(t('settings.update.actionFailed', { err: e }))
  } finally {
    await refreshUpdateState()
    updateBusy.value = false
  }
}

async function installUpdate() {
  const st = updateState.value
  if (!st || updateBusy.value) return
  if (st.platform === 'darwin' && !window.confirm(t('settings.update.macConfirm'))) return
  updateBusy.value = true
  try {
    await UpdateService.InstallUpdate()
  } catch (e) {
    flash(t('settings.update.actionFailed', { err: e }))
  } finally {
    await refreshUpdateState()
    updateBusy.value = false
  }
}

async function dismissUpdate() {
  try {
    await UpdateService.DismissUpdate()
    await refreshUpdateState()
  } catch (e) {
    flash(t('settings.update.actionFailed', { err: e }))
  }
}

async function openUpdateFolder() {
  try {
    await UpdateService.OpenDownloadFolder()
  } catch (e) {
    flash(t('settings.update.actionFailed', { err: e }))
  }
}

async function openUpdateReleasePage() {
  try {
    await UpdateService.OpenReleasePage()
  } catch (e) {
    flash(t('settings.update.actionFailed', { err: e }))
  }
}

async function copyInstallCommand() {
  const cmd = updateState.value?.installCommand
  if (!cmd) return
  try {
    if (!navigator.clipboard?.writeText) throw new Error('clipboard unavailable')
    await navigator.clipboard.writeText(cmd)
    flash(t('settings.update.copied'))
  } catch (e) {
    flash(t('settings.update.copyFailed', { err: e }))
  }
}

const aboutLinks = computed(() => [
  { label: t('settings.about.linkRepo'), url: 'https://github.com/quanangel/NowQsVRMCompanion' },
  { label: t('settings.about.linkReleases'), url: 'https://github.com/quanangel/NowQsVRMCompanion/releases' },
  { label: t('settings.about.linkIssues'), url: 'https://github.com/quanangel/NowQsVRMCompanion/issues' },
  { label: t('settings.about.linkPlugins'), url: 'https://github.com/quanangel/NowQsVRMCompanionPlugin' },
  {
    label: t('settings.about.linkPluginGuide'),
    url:
      locale.value.startsWith('zh')
        ? 'https://github.com/quanangel/NowQsVRMCompanionPlugin/blob/main/PLUGINS.zh-CN.md'
        : 'https://github.com/quanangel/NowQsVRMCompanionPlugin/blob/main/PLUGINS.md',
  },
])

async function openAboutLink(url: string) {
  try {
    await ConfigService.OpenURL(url)
  } catch (e) {
    flash(t('settings.about.openFailed', { err: e }))
  }
}

async function openConfigDir() {
  try {
    await ConfigService.OpenConfigDir()
  } catch (e) {
    flash(t('settings.about.openFailed', { err: e }))
  }
}

async function openLogFile() {
  try {
    await ConfigService.OpenLogFile()
  } catch (e) {
    flash(t('settings.about.openFailed', { err: e }))
  }
}

async function openPluginsDir() {
  try {
    await ConfigService.OpenPluginsDir()
  } catch (e) {
    flash(t('settings.about.openFailed', { err: e }))
  }
}

watch(tab, () => {
  void nextTick(() => {
    if (bodyEl.value) bodyEl.value.scrollTop = 0
  })
  if (tab.value === 'about') {
    void loadAppInfo()
    void loadUpdateState()
  }
})

// 人设草稿：多行文本用显式「保存」提交，避免每次失焦都写盘。
const personaDraft = reactive({ name: '', personality: '', extra: '' })
watch(
  () => store.config.persona,
  (p) => {
    personaDraft.name = p?.name ?? DEFAULT_PERSONA.name
    personaDraft.personality = p?.personality ?? DEFAULT_PERSONA.personality
    personaDraft.extra = p?.extra ?? ''
  },
  { immediate: true, deep: true },
)

watch(
  () => props.standalone || store.ui.settingsOpen,
  (open) => {
    if (!open) return
    if (voices.value.length === 0) void loadVoices()
    if (recognizers.value.length === 0) void loadRecognizers()
    void WebSearchService.Enabled().then((v) => (webSearchEnabled.value = !!v)).catch(() => undefined)
    void ConfigService.IsAutostart().then((v) => (autostart.value = !!v)).catch(() => undefined)
    if (tab.value === 'about') {
      void loadAppInfo()
      void loadUpdateState()
    }
    if (store.config.voice.provider === 'voicevox') void loadVoicevoxStyles()
    fixAsrProvider()
  },
  { immediate: true },
)

watch(
  () => store.config.voice.provider,
  (provider) => {
    if (provider === 'voicevox' && voicevoxStyles.value.length === 0) void loadVoicevoxStyles()
  },
)

function notifyChanged() {
  void Events.Emit('config:changed', {})
}

async function closePanel() {
  if (props.standalone) {
    void Events.Emit('ui:settings-closed', {})
    try {
      await WindowService.HideSettings()
    } catch {
      /* ignore */
    }
  } else {
    store.ui.settingsOpen = false
  }
}

async function loadVoices(force = false) {
  try {
    voices.value = (await VoiceService.ListVoices(force)) ?? []
  } catch {
    voices.value = []
  }
}

async function loadVoicevoxStyles() {
  try {
    voicevoxStyles.value = (await VoiceService.ListVoicevoxStyles()) ?? []
  } catch {
    voicevoxStyles.value = []
  }
}

async function loadRecognizers(force = false) {
  try {
    recognizers.value = (await AsrService.ListRecognizers(force)) ?? []
  } catch {
    recognizers.value = []
  }
}

function asrLabel(r: AsrRecognizer): string {
  return `${r.name} (${r.culture})`
}

async function testAsr() {
  busy.value = true
  try {
    if (store.config.voice.asrProvider === 'openai') {
      const session = await startRecording(10000)
      flash(t('settings.flash.recording'))
      await new Promise((r) => window.setTimeout(r, 5000))
      stopRecording()
      const rec = await session.done
      if (!rec) {
        flash(t('settings.flash.noAudio'))
        return
      }
      const text = await AsrService.TranscribeCloud({
        audioBase64: rec.base64,
        mimeType: rec.mime,
        providerId: store.config.voice.asrCloudProvider,
        model: store.config.voice.asrModel,
        language: store.config.voice.asrLanguage,
      })
      flash(text.trim() ? t('settings.flash.recognized', { text }) : t('settings.flash.noSpeech'))
      return
    }
    const text = await AsrService.Listen(8)
    flash(text.trim() ? t('settings.flash.recognized', { text }) : t('settings.flash.noSpeech'))
  } catch (e) {
    flash(t('settings.flash.asrFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

function voiceLabel(v: VoiceInfo): string {
  return `${v.name} (${v.culture})`
}

function voicevoxLabel(s: VoicevoxStyleInfo): string {
  return `${s.speakerName} / ${s.styleName}`
}

async function saveWebSearchEnabled() {
  try {
    await WebSearchService.SetEnabled(webSearchEnabled.value)
    flash(webSearchEnabled.value ? t('settings.flash.webSearchOn') : t('settings.flash.webSearchOff'))
  } catch (e) {
    webSearchEnabled.value = !webSearchEnabled.value
    flash(t('settings.flash.webSearchSaveFailed', { err: e }))
  }
}

// 插件/技能管理已拆为独立窗口，这里仅保留入口。
function openPluginsManager() {
  void WindowService.ShowPlugins()
}

function openSkillsManager() {
  void WindowService.ShowSkills()
}

async function saveAutostart() {
  try {
    await ConfigService.SetAutostart(autostart.value)
    flash(autostart.value ? t('settings.flash.autostartOn') : t('settings.flash.autostartOff'))
  } catch (e) {
    autostart.value = !autostart.value
    flash(t('settings.flash.setFailed', { err: e }))
  }
}

async function wipeHistory() {
  await clearHistory()
  void Events.Emit('chat:history-cleared', {})
  flash(t('settings.flash.historyCleared'))
}

const providers = computed(() => store.gateway.providers ?? [])
const cloudProviders = computed(() => providers.value.filter((p) => p.kind === 'cloud'))
const asrCloudReady = computed(() => {
  const p = providers.value.find((x) => x.id === store.config.voice.asrCloudProvider)
  return !!p && p.kind === 'cloud' && p.apiKey === 'encrypted'
})

function fixAsrProvider() {
  if (store.config.voice.asrProvider !== 'openai') return
  const clouds = cloudProviders.value
  if (!clouds.length) return
  if (clouds.some((p) => p.id === store.config.voice.asrCloudProvider)) return
  const pick = clouds.find((p) => p.apiKey === 'encrypted') ?? clouds[0]
  store.config.voice.asrCloudProvider = pick.id
  void saveVoice()
}

const editing = reactive({
  id: '',
  name: '',
  kind: 'local',
  baseUrl: '',
  model: '',
  apiKey: '',
})

watch(
  () => store.gateway.activeProvider,
  (id) => loadProvider(id),
  { immediate: true },
)

function loadProvider(id: string) {
  const pc = providers.value.find((p) => p.id === id) ?? providers.value[0]
  if (!pc) return
  editing.id = pc.id
  editing.name = pc.name
  editing.kind = pc.kind
  editing.baseUrl = pc.baseUrl
  editing.model = pc.model
  editing.apiKey = ''
  modelSuggestions.value = []
  void loadModelList(true)
}

async function refreshGateway() {
  try {
    store.gateway = await LLMService.GetState()
    loadProvider(store.gateway.activeProvider)
  } catch (e) {
    flash(t('settings.flash.gatewayReadFailed', { err: e }))
  }
}

async function refreshConfig() {
  try {
    store.config = await ConfigService.GetView()
    store.avatars = (await ConfigService.ListAvatarModels()) ?? []
    store.hasAvatar = store.avatars.length > 0
  } catch (e) {
    flash(t('settings.flash.configReadFailed', { err: e }))
  }
}

async function refreshMotions(silent = false) {
  try {
    store.motions = (await ConfigService.ListMotionModels()) ?? []
    if (!silent) flash(t('settings.flash.motionsRefreshed', { n: store.motions.length }))
    void Events.Emit('motion:library-changed', {})
  } catch (e) {
    flash(t('settings.flash.motionReadFailed', { err: e }))
  }
}

async function openMotionsDir() {
  try {
    await ConfigService.OpenMotionsDir()
    flash(t('settings.flash.putVrma'))
  } catch (e) {
    flash(t('settings.flash.openDirFailed', { err: e }))
  }
}

function previewMotion(name: string) {
  void Events.Emit('motion:preview', { name })
  flash(t('settings.flash.previewMotion', { name }))
}

function flash(msg: string) {
  note.value = msg
  setTimeout(() => {
    if (note.value === msg) note.value = ''
  }, 2500)
}

async function savePersona() {
  busy.value = true
  try {
    await ConfigService.SavePersona({ ...personaDraft })
    store.config = await ConfigService.GetView()
    notifyChanged()
    flash(t('settings.flash.personaSaved'))
  } catch (e) {
    flash(t('settings.flash.personaSaveFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

function resetPersona() {
  personaDraft.name = DEFAULT_PERSONA.name
  personaDraft.personality = DEFAULT_PERSONA.personality
  personaDraft.extra = ''
}

async function pickAvatar(name: string) {
  if (!name || name === store.config.modelPath) return
  busy.value = true
  try {
    await ConfigService.SaveSelectedModel(name)
    await refreshConfig()
    notifyChanged()
    flash(t('settings.flash.switched', { name }))
  } catch (e) {
    flash(t('settings.flash.switchFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

async function setChannel(kind: string) {
  busy.value = true
  try {
    await LLMService.SetChannel(kind)
    await refreshGateway()
    notifyChanged()
  } catch (e) {
    flash(t('settings.flash.channelFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

async function selectProvider(id: string) {
  if (id === store.gateway.activeProvider) return
  busy.value = true
  try {
    await LLMService.SetProvider(id)
    await refreshGateway()
    notifyChanged()
  } catch (e) {
    flash(t('settings.flash.providerFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

async function toggleOffline(e: Event) {
  const on = (e.target as HTMLInputElement).checked
  busy.value = true
  try {
    await LLMService.SetOfflineOnly(on)
    await refreshGateway()
    notifyChanged()
  } catch (e) {
    flash(t('settings.flash.offlineFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

async function saveProvider() {
  const pc = providers.value.find((p) => p.id === editing.id)
  if (!pc) return
  busy.value = true
  try {
    const updated: ProviderConfig = {
      ...pc,
      baseUrl: editing.baseUrl.trim(),
      model: editing.model.trim(),
      apiKey: editing.apiKey.trim() ? editing.apiKey.trim() : pc.apiKey,
    }
    await LLMService.SaveProvider(updated)
    editing.apiKey = ''
    await refreshGateway()
    notifyChanged()
    flash(t('settings.flash.saved'))
  } catch (e) {
    flash(t('settings.flash.saveFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

async function loadModelList(quiet = false) {
  const id = editing.id
  if (!quiet) busy.value = true
  modelLoading.value = true
  try {
    const list = await LLMService.ListModels(id)
    if (editing.id !== id) return // 已切换提供商，丢弃过期结果
    modelSuggestions.value = (list ?? []).map((m) => m.id)
    if (!quiet) flash(list?.length ? t('settings.flash.modelsFound', { n: list.length }, list.length) : t('settings.modelsEmpty'))
  } catch (e) {
    if (!quiet) flash(t('settings.flash.listModelsFailed', { err: e }))
  } finally {
    modelLoading.value = false
    if (!quiet) busy.value = false
  }
}

// 模型候选菜单展开时若列表为空则静默补加载（提供商切换/保存后也会自动加载）。
function onModelMenuToggle() {
  if (modelSuggestions.value.length === 0 && !modelLoading.value) void loadModelList(true)
}

async function saveVoice(): Promise<boolean> {
  store.ui.speaking = false
  const payload = JSON.parse(JSON.stringify(store.config.voice)) as typeof store.config.voice
  const typed = apiKeyInput.value.trim()
  if (typed) payload.openai.apiKey = typed
  try {
    await ConfigService.SaveVoice(payload)
    const view = await ConfigService.GetView()
    store.config.voice = view.voice
    apiKeyInput.value = ''
    notifyChanged()
    return true
  } catch (e) {
    flash(t('settings.flash.voiceSaveFailed', { err: e instanceof Error ? e.message : e }))
    return false
  }
}

async function testVoice() {
  if (!(await saveVoice())) return
  busy.value = true
  try {
    await speak(t('settings.testGreeting', { name: personaDraft.name.trim() || DEFAULT_PERSONA.name }))
    flash(t('settings.flash.ttsSent'))
  } catch (e) {
    flash(t('settings.flash.ttsFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

async function saveTranslate() {
  try {
    await ConfigService.SaveTranslate(store.config.translate.targetLang, store.config.translate.autoSpeak)
    notifyChanged()
  } catch (e) {
    flash(t('settings.flash.translateSaveFailed', { err: e }))
  }
}

const scalePct = computed({
  get: () => Math.round((store.config.view?.scale ?? 1) * 100),
  set: (value: number) => {
    if (store.config.view) store.config.view.scale = value / 100
  },
})

async function saveView() {
  try {
    await ConfigService.SaveView(JSON.parse(JSON.stringify(store.config.view)))
    const view = await ConfigService.GetView()
    store.config.view = view.view
    notifyChanged()
  } catch (e) {
    flash(t('settings.flash.viewSaveFailed', { err: e }))
  }
}

async function resetView() {
  store.config.view = { scale: 1, yaw: 0, pitch: 0 }
  await saveView()
}

async function saveIdle() {
  try {
    await ConfigService.SaveIdle(JSON.parse(JSON.stringify(store.config.idle)))
    const view = await ConfigService.GetView()
    store.config.idle = view.idle
    notifyChanged()
  } catch (e) {
    flash(t('settings.flash.idleSaveFailed', { err: e }))
  }
}

async function saveUI() {
  try {
    await ConfigService.SaveUI(JSON.parse(JSON.stringify(store.config.ui)))
    const view = await ConfigService.GetView()
    store.config.ui = view.ui
    await WindowService.ApplyUI()
    notifyChanged()
  } catch (e) {
    flash(t('settings.flash.uiSaveFailed', { err: e }))
  }
}

function previewNap() {
  void Events.Emit('companion:nap-preview', {})
}

function shortcutLabel(action: string): string {
  const key = `settings.scLabels.${action}`
  return te(key) ? t(key) : action
}

function reportShortcutStatuses(statuses: Awaited<ReturnType<typeof ShortcutService.SaveShortcuts>>) {
  const list = statuses ?? []
  const failed = list.filter((s) => !s.ok)
  if (failed.length > 0) {
    flash(t('settings.flash.shortcutPartial', { list: failed.map((s) => t('settings.shortcutItem', { label: shortcutLabel(s.action), err: s.error })).join(t('settings.listSep')) }))
  } else {
    flash(list.length > 0 ? t('settings.flash.shortcutsApplied', { n: list.length }, list.length) : t('settings.flash.shortcutsDisabled'))
  }
}

async function saveShortcuts() {
  busy.value = true
  try {
    const payload = JSON.parse(JSON.stringify(store.config.shortcuts))
    const statuses = await ShortcutService.SaveShortcuts(payload)
    const view = await ConfigService.GetView()
    store.config.shortcuts = view.shortcuts
    reportShortcutStatuses(statuses)
  } catch (e) {
    flash(t('settings.flash.saveFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

async function resetShortcuts() {
  busy.value = true
  try {
    const statuses = await ShortcutService.ResetShortcuts()
    const view = await ConfigService.GetView()
    store.config.shortcuts = view.shortcuts
    reportShortcutStatuses(statuses)
  } catch (e) {
    flash(t('settings.flash.resetFailed', { err: e }))
  } finally {
    busy.value = false
  }
}

async function pickAvatarFile() {
  try {
    await ConfigService.OpenModelsDir()
    flash(t('settings.flash.putVrm'))
  } catch (e) {
    flash(t('settings.flash.openDirFailed', { err: e }))
  }
}
</script>

<template>
  <Transition name="panel">
    <div v-if="props.standalone || store.ui.settingsOpen" class="settings" @pointerdown.stop>
      <div class="settings-header" :title="t('settings.dragHint')">
        <span class="chat-title">{{ t('settings.title') }}</span>
        <span v-if="note" class="settings-note">{{ note }}</span>
        <button class="icon-btn" :title="t('settings.close')" @click="closePanel">×</button>
      </div>

      <div class="settings-tabs">
        <button v-for="tb in tabs" :key="tb.id" :class="{ on: tab === tb.id }" @click="tab = tb.id">{{ t(tb.label) }}</button>
      </div>

      <div ref="bodyEl" class="settings-body">
        <section v-show="tab === 'avatar'" class="sec">
          <h3>{{ t('settings.avatarModel') }}</h3>
          <div class="row">
            <select
              class="grow"
              :value="store.config.modelPath"
              :disabled="busy"
              @change="pickAvatar(($event.target as HTMLSelectElement).value)"
            >
              <option value="" disabled>{{ t('settings.selectModel') }}</option>
              <option v-for="name in store.avatars" :key="name" :value="name">{{ name }}</option>
            </select>
            <button class="mini-btn" @click="refreshConfig">{{ t('settings.refresh') }}</button>
            <button class="mini-btn" @click="pickAvatarFile">{{ t('settings.openDir') }}</button>
          </div>
          <div v-if="!store.avatars.length" class="hint">
            {{ t('settings.noModels') }}
          </div>
        </section>

        <section v-show="tab === 'avatar'" class="sec">
          <h3>{{ t('settings.motions') }}</h3>
          <div class="row">
            <span class="hint grow">{{ t('settings.motionsHint') }}</span>
            <button class="mini-btn" @click="refreshMotions()">{{ t('settings.refresh') }}</button>
            <button class="mini-btn" @click="openMotionsDir">{{ t('settings.openMotionDir') }}</button>
          </div>
          <div v-if="!store.motions.length" class="hint">{{ t('settings.noMotions') }}</div>
          <div v-else class="motion-list">
            <button
              v-for="name in store.motions"
              :key="name"
              class="mini-btn"
              :title="t('settings.playMotion')"
              @click="previewMotion(name)"
            >▶ {{ name }}</button>
          </div>
        </section>

        <section v-show="tab === 'persona'" class="sec">
          <h3>{{ t('settings.persona') }}</h3>
          <div class="field">
            <label>{{ t('settings.nickname') }}</label>
            <input
              type="text"
              maxlength="20"
              v-model="personaDraft.name"
              :disabled="busy"
              placeholder="小伴"
            />
          </div>
          <div class="field-col">
            <label>{{ t('settings.personality') }}</label>
            <textarea
              rows="3"
              maxlength="300"
              v-model="personaDraft.personality"
              :disabled="busy"
            ></textarea>
          </div>
          <div class="field-col">
            <label>{{ t('settings.extra') }}</label>
            <textarea
              rows="4"
              maxlength="2000"
              v-model="personaDraft.extra"
              :disabled="busy"
              :placeholder="t('settings.extraPlaceholder')"
            ></textarea>
          </div>
          <div class="row">
            <button class="mini-btn" :disabled="busy" @click="savePersona">{{ t('settings.savePersona') }}</button>
            <button class="mini-btn" :disabled="busy" @click="resetPersona">{{ t('settings.restoreDefaults') }}</button>
          </div>
          <div class="hint">{{ t('settings.personaHint') }}</div>
        </section>

        <section v-show="tab === 'avatar'" class="sec">
          <h3>{{ t('settings.display') }}</h3>
          <div class="field">
            <label>{{ t('settings.size', { pct: scalePct }) }}</label>
            <input
              type="range"
              min="30"
              max="250"
              step="5"
              v-model.number="scalePct"
              @change="saveView"
            />
          </div>
          <div class="field">
            <label>{{ t('settings.yaw', { deg: Math.round(store.config.view.yaw) }) }}</label>
            <input
              type="range"
              min="-60"
              max="60"
              step="1"
              v-model.number="store.config.view.yaw"
              @change="saveView"
            />
          </div>
          <div class="field">
            <label>{{ t('settings.pitch', { deg: Math.round(store.config.view.pitch) }) }}</label>
            <input
              type="range"
              min="-30"
              max="30"
              step="1"
              v-model.number="store.config.view.pitch"
              @change="saveView"
            />
          </div>
          <div class="row">
            <button class="mini-btn" :disabled="busy" @click="resetView">{{ t('settings.resetView') }}</button>
            <span class="hint">{{ t('settings.sizeHint') }}</span>
          </div>
        </section>

        <section v-show="tab === 'avatar'" class="sec">
          <h3>{{ t('settings.idle') }}</h3>
          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.idle.napEnabled"
                @change="saveIdle"
              /> {{ t('settings.napEnabled') }}
            </label>
            <button class="mini-btn" :disabled="busy" @click="previewNap">{{ t('settings.previewNap') }}</button>
          </div>
          <div class="field">
            <label>{{ t('settings.napAfter', { min: store.config.idle.napAfterMinutes }) }}</label>
            <input
              type="range"
              min="1"
              max="30"
              step="1"
              v-model.number="store.config.idle.napAfterMinutes"
              @change="saveIdle"
            />
          </div>
          <div class="hint">{{ t('settings.napHint') }}</div>
        </section>

        <section v-show="tab === 'general'" class="sec">
          <h3>{{ t('settings.interface') }}</h3>
          <div class="row">
            <label class="check">{{ t('settings.theme') }}
              <select v-model="store.config.ui.theme" :disabled="busy" @change="saveUI">
                <option value="light">{{ t('settings.themeLight') }}</option>
                <option value="dark">{{ t('settings.themeDark') }}</option>
              </select>
            </label>
            <label class="check">{{ t('settings.language') }}
              <select v-model="store.config.ui.language" :disabled="busy" @change="saveUI">
                <option value="auto">{{ t('settings.languageAuto') }}</option>
                <option value="zh">中文</option>
                <option value="en">English</option>
              </select>
            </label>
          </div>
          <div class="hint">{{ t('settings.languageHint') }}</div>
          <div class="hint">{{ t('settings.themeHint') }}</div>
          <div class="check-col">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.ui.openAtCursor"
                @change="saveUI"
              /> {{ t('settings.openAtCursor') }}
            </label>
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.ui.chatAlwaysOnTop"
                @change="saveUI"
              /> {{ t('settings.chatAlwaysOnTop') }}
            </label>
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.ui.mainAlwaysOnTop"
                @change="saveUI"
              /> {{ t('settings.mainAlwaysOnTop') }}
            </label>
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.ui.clickThrough"
                @change="saveUI"
              /> {{ t('settings.clickThrough') }}
            </label>
            <label class="check">
              <input type="checkbox" v-model="autostart" @change="saveAutostart" /> {{ t('settings.autostart') }}
            </label>
          </div>
          <div class="hint">{{ t('settings.clickThroughHint') }}</div>
          <div class="hint">{{ t('settings.windowsHint') }}</div>
          <div class="row">
            <button class="mini-btn" :disabled="busy" @click="wipeHistory">{{ t('settings.wipeHistory') }}</button>
          </div>
        </section>

        <section v-show="tab === 'general'" class="sec">
          <h3>{{ t('settings.shortcuts') }}</h3>
          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.shortcuts.enabled"
                @change="saveShortcuts"
              /> {{ t('settings.shortcutsEnabled') }}
            </label>
            <button class="mini-btn primary" :disabled="busy" @click="saveShortcuts">{{ t('settings.saveAndApply') }}</button>
            <button class="mini-btn" :disabled="busy" @click="resetShortcuts">{{ t('settings.resetDefaults') }}</button>
          </div>
          <template v-if="store.config.shortcuts.enabled">
            <div class="shortcut-grid">
            <div class="field">
              <label>{{ t('settings.sc.toggleVisible') }}</label>
              <input
                v-model="store.config.shortcuts.toggleVisible"
                :disabled="busy"
                placeholder="Ctrl+Alt+H"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.sc.openChat') }}</label>
              <input
                v-model="store.config.shortcuts.openChat"
                :disabled="busy"
                placeholder="Ctrl+Alt+C"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.sc.openTranslate') }}</label>
              <input
                v-model="store.config.shortcuts.openTranslate"
                :disabled="busy"
                placeholder="Ctrl+Alt+F"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.sc.openSettings') }}</label>
              <input
                v-model="store.config.shortcuts.openSettings"
                :disabled="busy"
                placeholder="Ctrl+Alt+S"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.sc.toggleClickThrough') }}</label>
              <input
                v-model="store.config.shortcuts.toggleClickThrough"
                :disabled="busy"
                placeholder="Ctrl+Alt+T"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.voice') }}</label>
              <input
                v-model="store.config.shortcuts.voiceInput"
                :disabled="busy"
                placeholder="Ctrl+Alt+V"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.sc.palette') }}</label>
              <input
                v-model="store.config.shortcuts.palette"
                :disabled="busy"
                placeholder="Ctrl+Shift+Space"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.sc.translateClipboard') }}</label>
              <input
                v-model="store.config.shortcuts.translateClipboard"
                :disabled="busy"
                placeholder="Ctrl+Alt+X"
                @change="saveShortcuts"
              />
            </div>
            </div>
          </template>
          <div class="hint">{{ t('settings.scFormatHint') }}</div>
        </section>

        <section v-show="tab === 'general'" class="sec">
          <h3>{{ t('settings.pluginsSkills') }}</h3>
          <div class="row">
            <button class="mini-btn" @click="openPluginsManager">{{ t('settings.pluginsManager') }}</button>
            <button class="mini-btn" @click="openSkillsManager">{{ t('settings.skillsManager') }}</button>
          </div>
          <div class="hint">{{ t('settings.pluginsSkillsHint') }}</div>
        </section>

        <section v-show="tab === 'llm'" class="sec">
          <h3>{{ t('settings.channel') }}</h3>
          <div class="row">
            <label class="radio">
              <input
                type="radio"
                :checked="store.gateway.activeKind !== 'cloud'"
                :disabled="busy"
                @change="setChannel('local')"
              /> {{ t('settings.local') }}
            </label>
            <label class="radio">
              <input
                type="radio"
                :checked="store.gateway.activeKind === 'cloud'"
                :disabled="busy"
                @change="setChannel('cloud')"
              /> {{ t('settings.cloud') }}
            </label>
            <label class="check">
              <input type="checkbox" :checked="store.gateway.offlineOnly" :disabled="busy" @change="toggleOffline" />
              {{ t('settings.offlineOnly') }}
            </label>
          </div>
          <div class="provider-list">
            <label v-for="p in providers" :key="p.id" class="provider-item" :class="{ on: p.id === store.gateway.activeProvider }">
              <input
                type="radio"
                name="provider"
                :value="p.id"
                :checked="p.id === store.gateway.activeProvider"
                :disabled="busy"
                @change="selectProvider(p.id)"
              />
              <span class="p-name">{{ p.name }}</span>
              <span class="p-kind" :class="p.kind">{{ p.kind === 'cloud' ? t('settings.kindCloud') : t('settings.kindLocal') }}</span>
              <span class="p-fb" v-if="p.id === store.gateway.fallbackProvider && p.id !== store.gateway.activeProvider">{{ t('settings.fallback') }}</span>
            </label>
          </div>
        </section>

        <section v-if="editing.id" v-show="tab === 'llm'" class="sec">
          <h3>{{ t('settings.provider', { name: editing.name }) }}</h3>
          <div class="field">
            <label>{{ t('settings.baseUrl') }}</label>
            <input v-model="editing.baseUrl" :disabled="busy" placeholder="http://127.0.0.1:11434" />
          </div>
          <div class="field">
            <label>{{ t('settings.model') }}</label>
            <SuggestInput
              v-model="editing.model"
              :options="modelSuggestions"
              :disabled="busy"
              :loading="modelLoading"
              placeholder="qwen2.5:7b"
              :empty-text="t('settings.modelsEmpty')"
              @toggle="onModelMenuToggle"
            />
          </div>
          <div class="field" v-if="editing.kind === 'cloud'">
            <label>API Key</label>
            <input
              v-model="editing.apiKey"
              type="password"
              :disabled="busy"
              :placeholder="t('settings.apiKeyPlaceholder')"
              autocomplete="off"
            />
          </div>
          <div class="row">
            <button class="mini-btn" :disabled="busy" @click="loadModelList(false)">{{ t('settings.refreshModels') }}</button>
            <button class="mini-btn primary" :disabled="busy" @click="saveProvider">{{ t('settings.save') }}</button>
          </div>
        </section>

        <section v-show="tab === 'llm'" class="sec">
          <h3>{{ t('settings.webSearch') }}</h3>
          <div class="row">
            <label class="check">
              <input type="checkbox" v-model="webSearchEnabled" :disabled="busy" @change="saveWebSearchEnabled" />
              {{ t('settings.webSearchAllow') }}
            </label>
            <span class="hint">{{ t('settings.webSearchHint1') }}</span>
          </div>
          <div class="hint">{{ t('settings.webSearchHint2') }}</div>
        </section>

        <section v-show="tab === 'voice'" class="sec">
          <h3>{{ t('settings.tts') }}</h3>
          <div class="field">
            <label>{{ t('settings.engine') }}</label>
            <select v-model="store.config.voice.provider" :disabled="busy" @change="saveVoice">
              <option value="sapi">{{ t('settings.ttsSapi') }}</option>
              <option value="openai">{{ t('settings.ttsOpenai') }}</option>
              <option value="voicevox">{{ t('settings.ttsVoicevox') }}</option>
            </select>
          </div>

          <template v-if="store.config.voice.provider === 'sapi'">
            <div class="field">
              <label>{{ t('settings.voice') }}</label>
              <select
                v-model="store.config.voice.sapi.voiceName"
                :disabled="busy || !voices.length"
                @change="saveVoice"
              >
                <option value="">{{ t('settings.systemDefault') }}</option>
                <option v-for="v in voices" :key="v.name" :value="v.name">{{ voiceLabel(v) }}</option>
              </select>
              <button class="mini-btn" :disabled="busy" :title="t('settings.reenumerateVoices')" @click="loadVoices(true)">
                {{ t('settings.refresh') }}
              </button>
            </div>
            <div v-if="!voices.length" class="hint">{{ t('settings.noVoices') }}</div>
            <div class="hint">{{ t('settings.cantoneseHint') }}</div>
          </template>

          <template v-else-if="store.config.voice.provider === 'openai'">
            <div class="field">
              <label>{{ t('settings.baseUrl') }}</label>
              <input
                v-model="store.config.voice.openai.baseUrl"
                :disabled="busy"
                placeholder="https://api.openai.com"
                @change="saveVoice"
              />
            </div>
            <div class="field">
              <label>Key</label>
              <input
                v-model="apiKeyInput"
                type="password"
                :disabled="busy"
                :placeholder="store.config.voice.openai.apiKey ? t('settings.keySavedPlaceholder') : 'sk-…'"
                autocomplete="off"
                @change="saveVoice"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.model') }}</label>
              <SuggestInput
                v-model="store.config.voice.openai.model"
                :options="TTS_MODELS"
                :disabled="busy"
                @change="saveVoice"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.timbre') }}</label>
              <SuggestInput
                v-model="store.config.voice.openai.voice"
                :options="TTS_VOICES"
                :disabled="busy"
                @change="saveVoice"
              />
            </div>
            <div class="hint">{{ t('settings.openaiTtsHint') }}</div>
          </template>

          <template v-else>
            <div class="field">
              <label>{{ t('settings.engineUrl') }}</label>
              <input
                v-model="store.config.voice.voicevox.url"
                :disabled="busy"
                placeholder="http://127.0.0.1:50021"
                @change="saveVoice"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.character') }}</label>
              <select
                v-model.number="store.config.voice.voicevox.styleId"
                :disabled="busy || !voicevoxStyles.length"
                @change="saveVoice"
              >
                <option v-for="s in voicevoxStyles" :key="s.styleId" :value="s.styleId">
                  {{ voicevoxLabel(s) }}
                </option>
              </select>
              <button class="mini-btn" :disabled="busy" :title="t('settings.rereadStyles')" @click="loadVoicevoxStyles">
                {{ t('settings.refresh') }}
              </button>
            </div>
            <div v-if="!voicevoxStyles.length" class="hint">{{ t('settings.noVoicevox') }}</div>
          </template>

          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.voice.ttsEnabled"
                @change="saveVoice"
              /> {{ t('settings.ttsEnabled') }}
            </label>
            <button class="mini-btn" @click="testVoice">{{ t('settings.test') }}</button>
          </div>
          <div class="field">
            <label>{{ t('settings.volume', { v: store.config.voice.volume }) }}</label>
            <input
              type="range"
              min="0"
              max="100"
              v-model.number="store.config.voice.volume"
              @change="saveVoice"
            />
          </div>
          <div class="field">
            <label>{{ t('settings.rate', { v: (store.config.voice.rate ?? 1).toFixed(1) }) }}</label>
            <input
              type="range"
              min="0.5"
              max="2"
              step="0.1"
              v-model.number="store.config.voice.rate"
              @change="saveVoice"
            />
          </div>
        </section>

        <section v-show="tab === 'voice'" class="sec">
          <h3>{{ t('settings.asr') }}</h3>
          <div class="field">
            <label>{{ t('settings.method') }}</label>
            <select v-model="store.config.voice.asrProvider" :disabled="busy" @change="saveVoice">
              <option value="sapi">{{ t('settings.asrSapi') }}</option>
              <option value="openai">{{ t('settings.asrOpenai') }}</option>
            </select>
          </div>

          <template v-if="store.config.voice.asrProvider === 'sapi'">
            <div class="field">
              <label>{{ t('settings.engine') }}</label>
              <select
                v-model="store.config.voice.asrRecognizer"
                :disabled="busy || !recognizers.length"
                @change="saveVoice"
              >
                <option value="">{{ t('settings.systemDefault') }}</option>
                <option v-for="r in recognizers" :key="r.id" :value="r.id">{{ asrLabel(r) }}</option>
              </select>
              <button class="mini-btn" :disabled="busy" @click="loadRecognizers(true)">{{ t('settings.refresh') }}</button>
            </div>
            <div v-if="!recognizers.length" class="hint">{{ t('settings.noRecognizers') }}</div>
          </template>

          <template v-else>
            <div class="field">
              <label>{{ t('settings.providerLabel') }}</label>
              <select v-model="store.config.voice.asrCloudProvider" :disabled="busy" @change="saveVoice">
                <option v-for="p in cloudProviders" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select>
            </div>
            <div class="field">
              <label>{{ t('settings.model') }}</label>
              <SuggestInput
                v-model="store.config.voice.asrModel"
                :options="ASR_MODELS"
                :disabled="busy"
                @change="saveVoice"
              />
            </div>
            <div class="field">
              <label>{{ t('settings.asrLanguage') }}</label>
              <select v-model="store.config.voice.asrLanguage" :disabled="busy" @change="saveVoice">
                <option value="auto">{{ t('settings.asrAuto') }}</option>
                <option value="yue">{{ t('settings.asrYue') }}</option>
                <option value="zh">{{ t('settings.asrZh') }}</option>
                <option value="en">{{ t('settings.asrEn') }}</option>
                <option value="ja">{{ t('settings.asrJa') }}</option>
                <option value="ko">{{ t('settings.asrKo') }}</option>
              </select>
            </div>
            <div class="hint">{{ t('settings.asrCloudHint') }}</div>
            <div v-if="!asrCloudReady" class="hint" style="color: #ffb4b4">
              {{ t('settings.asrNoKey') }}
            </div>
          </template>

          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.voice.asrAutoSpeakReply"
                @change="saveVoice"
              /> {{ t('settings.asrAutoSpeak') }}
            </label>
            <button class="mini-btn" :disabled="busy" @click="testAsr">{{ t('settings.testAsr') }}</button>
          </div>
          <div class="hint">{{ t('settings.asrHint') }}</div>
        </section>

        <section v-show="tab === 'general'" class="sec">
          <h3>{{ t('settings.translate') }}</h3>
          <div class="row">
            <label>{{ t('settings.targetLang') }}</label>
            <select v-model="store.config.translate.targetLang" @change="saveTranslate">
              <option value="zh">{{ t('settings.targetZhAuto', { lang: langLabel('zh') }) }}</option>
              <option value="en">{{ langLabel('en') }}</option>
              <option value="ja">{{ langLabel('ja') }}</option>
            </select>
          </div>
          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.translate.autoSpeak"
                @change="saveTranslate"
              /> {{ t('settings.autoSpeak') }}
            </label>
          </div>
        </section>

        <section v-show="tab === 'about'" class="sec about-hero">
          <div class="about-head">
            <img class="about-logo" src="/nowqs-logo.svg" alt="NowQs" />
            <div class="about-brand-text">
              <div class="about-brand">
                <span class="about-name">{{ t('settings.about.appName') }}</span>
                <span class="about-version">v{{ appInfo?.version || '—' }}</span>
              </div>
              <div class="about-desc">{{ t('settings.about.tagline') }}</div>
            </div>
          </div>
        </section>

        <section v-show="tab === 'about'" class="sec">
          <h3>{{ t('settings.about.versionInfo') }}</h3>
          <div class="about-rows">
            <div class="about-row">
              <span class="about-label">{{ t('settings.about.version') }}</span>
              <span class="about-value">{{ appInfo ? `v${appInfo.version}` : t('settings.about.loading') }}</span>
            </div>
            <div class="about-row">
              <span class="about-label">{{ t('settings.about.platform') }}</span>
              <span class="about-value">{{ appInfo ? `${appInfo.platform} / ${appInfo.arch}` : t('settings.about.loading') }}</span>
            </div>
            <div class="about-row">
              <span class="about-label">{{ t('settings.about.pluginApi') }}</span>
              <span class="about-value">{{ t('settings.about.pluginApiValue') }}</span>
            </div>
          </div>
        </section>

        <section v-show="tab === 'about'" class="sec update-sec">
          <h3>{{ t('settings.update.title') }}</h3>
          <div class="about-rows">
            <div class="about-row">
              <span class="about-label">{{ t('settings.update.current') }}</span>
              <span class="about-value">v{{ updateState?.currentVersion || appInfo?.version || '—' }}</span>
            </div>
            <div v-if="updateState?.lastCheckAt" class="about-row">
              <span class="about-label">{{ t('settings.update.lastCheck') }}</span>
              <span class="about-value">{{ formatUpdateTime(updateState.lastCheckAt) }}</span>
            </div>
          </div>
          <label class="check">
            <input
              type="checkbox"
              :checked="updateState?.autoCheck ?? true"
              :disabled="!updateState || updateBusy"
              @change="onAutoCheckChange"
            />
            {{ t('settings.update.autoCheck') }}
          </label>
          <div class="hint">{{ t('settings.update.autoCheckHint') }}</div>
          <div class="row">
            <button
              class="mini-btn primary"
              :disabled="!updateState || updateChecking || updateBusy"
              @click="checkUpdate"
            >{{ updateState?.status === 'checking' ? t('settings.update.checking') : t('settings.update.check') }}</button>
            <button
              v-if="updateState && ['available', 'staged', 'error'].includes(updateState.status)"
              class="mini-btn"
              :disabled="updateBusy"
              @click="openUpdateReleasePage"
            >{{ t('settings.update.openRelease') }}</button>
            <button
              v-if="updateState && ['available', 'staged', 'error'].includes(updateState.status)"
              class="mini-btn"
              :disabled="updateBusy"
              @click="dismissUpdate"
            >{{ t('settings.update.later') }}</button>
          </div>
          <div v-if="updateState" class="update-status" :class="`is-${updateState.status}`">
            {{ updateStatusText }}
          </div>
          <div
            v-if="updateState && (updateState.status === 'downloading' || updateState.status === 'verifying')"
            class="update-progress"
          >
            <div
              class="update-progress-bar"
              :style="{ width: `${Math.round((updateState.progress || 0) * 100)}%` }"
            ></div>
          </div>

          <template v-if="updateState?.status === 'available'">
            <div v-if="updateState.manualOnly" class="hint">{{ t('settings.update.manualOnlyHint') }}</div>
            <div v-else class="row">
              <button class="mini-btn primary" :disabled="updateBusy" @click="downloadUpdate">
                {{ t('settings.update.downloadWithSize', { size: formatBytes(updateState.assetSize) }) }}
              </button>
            </div>
          </template>

          <template v-if="updateState?.status === 'staged'">
            <template v-if="updateState.autoInstall">
              <div v-if="updateState.platform === 'darwin'" class="update-warning">
                {{ t('settings.update.macWarning') }}
              </div>
              <div class="row">
                <button class="mini-btn primary" :disabled="updateBusy" @click="installUpdate">
                  {{ t('settings.update.installRestart') }}
                </button>
              </div>
            </template>
            <template v-else>
              <div class="hint">{{ t('settings.update.manualInstallHint') }}</div>
              <div v-if="updateState.installCommand" class="update-command">
                <code>{{ updateState.installCommand }}</code>
                <button class="mini-btn" @click="copyInstallCommand">{{ t('settings.update.copyCommand') }}</button>
              </div>
              <div class="row">
                <button class="mini-btn" @click="openUpdateFolder">{{ t('settings.update.openDownloadFolder') }}</button>
              </div>
            </template>
          </template>

          <template v-if="updateState?.status === 'error'">
            <div v-if="updateState.assetName && !updateState.manualOnly" class="row">
              <button class="mini-btn primary" :disabled="updateBusy" @click="downloadUpdate">
                {{ t('settings.update.retryDownload') }}
              </button>
            </div>
            <div v-if="updateState.downloadDir" class="row">
              <button class="mini-btn" @click="openUpdateFolder">{{ t('settings.update.openDownloadFolder') }}</button>
            </div>
          </template>

          <div
            v-if="updateNotes && updateState && !['idle', 'checking', 'up_to_date'].includes(updateState.status)"
            class="update-notes"
          >
            <div class="update-notes-title">
              {{ t('settings.update.notesTitle', { version: `v${updateState.latestVersion}` }) }}
            </div>
            <MarkdownText :text="updateNotes" />
          </div>
        </section>

        <section v-show="tab === 'about'" class="sec">
          <h3>{{ t('settings.about.links') }}</h3>
          <div class="about-links">
            <button
              v-for="lk in aboutLinks"
              :key="lk.url"
              class="mini-btn"
              @click="openAboutLink(lk.url)"
            >{{ lk.label }}</button>
          </div>
        </section>

        <section v-show="tab === 'about'" class="sec">
          <h3>{{ t('settings.about.data') }}</h3>
          <div class="about-rows">
            <div class="about-row">
              <span class="about-label">{{ t('settings.about.configDir') }}</span>
              <span class="about-value about-path" :title="appInfo?.configDir">{{ appInfo?.configDir || '—' }}</span>
            </div>
            <div class="row">
              <button class="mini-btn" @click="openConfigDir">{{ t('settings.about.openConfigDir') }}</button>
            </div>
            <div class="about-row">
              <span class="about-label">{{ t('settings.about.logFile') }}</span>
              <span class="about-value about-path" :title="appInfo?.logPath">{{ appInfo?.logPath || '—' }}</span>
            </div>
            <div class="row">
              <button class="mini-btn" @click="openLogFile">{{ t('settings.about.openLog') }}</button>
            </div>
            <div class="about-row">
              <span class="about-label">{{ t('settings.about.pluginsDir') }}</span>
              <span class="about-value about-path" :title="appInfo?.pluginsDir">{{ appInfo?.pluginsDir || '—' }}</span>
            </div>
            <div class="row">
              <button class="mini-btn" @click="openPluginsDir">{{ t('settings.about.openPluginsDir') }}</button>
            </div>
          </div>
        </section>

        <section v-show="tab === 'about'" class="sec">
          <h3>{{ t('settings.about.credits') }}</h3>
          <div class="hint">{{ t('settings.about.creditsText') }}</div>
          <div class="hint">{{ t('settings.about.licenseText') }}</div>
          <div class="about-copy">{{ t('settings.about.copyright') }}</div>
        </section>
      </div>
    </div>
  </Transition>
</template>
