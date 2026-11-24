<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { store } from '../stores/app'
import * as ConfigService from '../../bindings/nowqsvrmcompanion/configservice'
import * as LLMService from '../../bindings/nowqsvrmcompanion/llmservice'
import * as VoiceService from '../../bindings/nowqsvrmcompanion/voiceservice'
import * as WindowService from '../../bindings/nowqsvrmcompanion/windowservice'
import * as ShortcutService from '../../bindings/nowqsvrmcompanion/shortcutservice'
import * as AsrService from '../../bindings/nowqsvrmcompanion/asrservice'
import * as PluginService from '../../bindings/nowqsvrmcompanion/pluginservice'
import * as SkillService from '../../bindings/nowqsvrmcompanion/skillservice'
import * as WebSearchService from '../../bindings/nowqsvrmcompanion/websearchservice'
import { startRecording, stopRecording } from '../voice/recorder'
import type { ProviderConfig } from '../../bindings/nowqsvrmcompanion/settings/models'
import type { VoiceInfo, VoicevoxStyleInfo, AsrRecognizer, PluginInfo, SkillInfo } from '../../bindings/nowqsvrmcompanion/models'
import { speak } from '../voice/tts'
import { langLabel } from '../translate/translator'
import { clearHistory } from '../history'
import { DEFAULT_PERSONA } from '../agent/persona'
import SuggestInput from './SuggestInput.vue'

const TTS_MODELS = ['tts-1', 'tts-1-hd', 'gpt-4o-mini-tts']
const TTS_VOICES = ['alloy', 'echo', 'fable', 'onyx', 'nova', 'shimmer']
const ASR_MODELS = ['whisper-1', 'FunAudioLLM/SenseVoiceSmall', 'gpt-4o-mini-transcribe']

const props = withDefaults(defineProps<{ standalone?: boolean }>(), { standalone: false })

const busy = ref(false)
const note = ref('')
const modelSuggestions = ref<string[]>([])
const modelLoading = ref(false)
const voices = ref<VoiceInfo[]>([])
const voicevoxStyles = ref<VoicevoxStyleInfo[]>([])
const recognizers = ref<AsrRecognizer[]>([])
const plugins = ref<PluginInfo[]>([])
const pluginError = ref('')
const toolsEnabled = ref(false)
const skills = ref<SkillInfo[]>([])
const skillError = ref('')
const skillsAutoUse = ref(false)
const webSearchEnabled = ref(true)
const autostart = ref(false)
const apiKeyInput = ref('')
const unsubs: Array<() => void> = []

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
    if (plugins.value.length === 0) void loadPlugins()
    if (skills.value.length === 0) void loadSkills()
    void PluginService.ToolsEnabled().then((v) => (toolsEnabled.value = !!v)).catch(() => undefined)
    void SkillService.AutoUse().then((v) => (skillsAutoUse.value = !!v)).catch(() => undefined)
    void WebSearchService.Enabled().then((v) => (webSearchEnabled.value = !!v)).catch(() => undefined)
    void ConfigService.IsAutostart().then((v) => (autostart.value = !!v)).catch(() => undefined)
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

onMounted(() => {
  unsubs.push(
    Events.On('plugins:changed', () => {
      if (plugins.value.length > 0) void loadPlugins()
    }),
  )
})

onBeforeUnmount(() => {
  for (const off of unsubs) off()
})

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
      flash('录音中…（5 秒）')
      await new Promise((r) => window.setTimeout(r, 5000))
      stopRecording()
      const rec = await session.done
      if (!rec) {
        flash('未录到声音')
        return
      }
      const text = await AsrService.TranscribeCloud({
        audioBase64: rec.base64,
        mimeType: rec.mime,
        providerId: store.config.voice.asrCloudProvider,
        model: store.config.voice.asrModel,
        language: store.config.voice.asrLanguage,
      })
      flash(text.trim() ? `识别：${text}` : '未识别到语音')
      return
    }
    const text = await AsrService.Listen(8)
    flash(text.trim() ? `识别：${text}` : '未识别到语音')
  } catch (e) {
    flash(`识别失败：${e}`)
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

async function loadPlugins(refresh = false) {
  pluginError.value = ''
  try {
    plugins.value = (refresh ? await PluginService.Reload() : await PluginService.ListPlugins()) ?? []
  } catch (e) {
    pluginError.value = `读取插件失败：${e}`
  }
}

async function openPluginSettings(p: PluginInfo) {
  try {
    await WindowService.ShowPluginSettings(p.id, p.name)
  } catch (e) {
    pluginError.value = `打开插件设置失败：${e}`
  }
}

async function loadSkills(refresh = false) {
  skillError.value = ''
  try {
    skills.value = (refresh ? await SkillService.Reload() : await SkillService.ListSkills()) ?? []
  } catch (e) {
    skillError.value = `读取技能失败：${e}`
  }
}

async function toggleSkill(sk: SkillInfo, enabled: boolean) {
  try {
    await SkillService.SetEnabled(sk.id, enabled)
    await loadSkills()
  } catch (e) {
    skillError.value = String(e)
  }
}

async function saveSkillsAutoUse() {
  try {
    await SkillService.SetAutoUse(skillsAutoUse.value)
  } catch (e) {
    skillError.value = String(e)
  }
}

async function saveWebSearchEnabled() {
  try {
    await WebSearchService.SetEnabled(webSearchEnabled.value)
    flash(webSearchEnabled.value ? '已开启联网搜索' : '已关闭联网搜索')
  } catch (e) {
    webSearchEnabled.value = !webSearchEnabled.value
    skillError.value = String(e)
  }
}

async function openSkillsDir() {
  try {
    await SkillService.OpenSkillsDir()
  } catch (e) {
    skillError.value = String(e)
  }
}

async function installSkillZip(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  busy.value = true
  try {
    const buf = new Uint8Array(await file.arrayBuffer())
    let bin = ''
    const step = 0x8000
    for (let i = 0; i < buf.length; i += step) {
      bin += String.fromCharCode(...buf.subarray(i, i + step))
    }
    const id = await SkillService.InstallZipBase64(file.name, btoa(bin))
    await loadSkills(true)
    flash(`已安装技能：${id}`)
  } catch (err) {
    skillError.value = `安装失败：${err}`
  } finally {
    busy.value = false
  }
}

async function deleteSkill(sk: SkillInfo) {
  if (!window.confirm(`确定删除技能「${sk.name}」？此操作不可撤销。`)) return
  busy.value = true
  try {
    await SkillService.DeleteSkill(sk.id)
    await loadSkills()
    flash(`已删除技能：${sk.name}`)
  } catch (e) {
    skillError.value = `删除失败：${e}`
  } finally {
    busy.value = false
  }
}

async function saveToolsEnabled() {
  try {
    await PluginService.SetToolsEnabled(toolsEnabled.value)
  } catch (e) {
    pluginError.value = String(e)
  }
}

async function togglePlugin(p: PluginInfo, enabled: boolean) {
  try {
    await PluginService.SetEnabled(p.id, enabled)
    await loadPlugins()
  } catch (e) {
    pluginError.value = String(e)
  }
}

async function openPluginsDir() {
  try {
    await PluginService.OpenPluginsDir()
  } catch (e) {
    pluginError.value = String(e)
  }
}

async function installPluginZip(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  busy.value = true
  try {
    const buf = new Uint8Array(await file.arrayBuffer())
    let bin = ''
    const step = 0x8000
    for (let i = 0; i < buf.length; i += step) {
      bin += String.fromCharCode(...buf.subarray(i, i + step))
    }
    const id = await PluginService.InstallZipBase64(file.name, btoa(bin))
    await loadPlugins(true)
    flash(`已安装插件：${id}`)
  } catch (err) {
    pluginError.value = `安装失败：${err}`
  } finally {
    busy.value = false
  }
}

async function saveAutostart() {
  try {
    await ConfigService.SetAutostart(autostart.value)
    flash(autostart.value ? '已开启开机自启' : '已关闭开机自启')
  } catch (e) {
    autostart.value = !autostart.value
    flash(`设置失败：${e}`)
  }
}

async function wipeHistory() {
  await clearHistory()
  void Events.Emit('chat:history-cleared', {})
  flash('对话历史已清空')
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
    flash(`读取模型状态失败：${e}`)
  }
}

async function refreshConfig() {
  try {
    store.config = await ConfigService.GetView()
    store.avatars = (await ConfigService.ListAvatarModels()) ?? []
    store.hasAvatar = store.avatars.length > 0
  } catch (e) {
    flash(`读取配置失败：${e}`)
  }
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
    flash('人设已保存，下一条消息生效')
  } catch (e) {
    flash(`保存人设失败：${e}`)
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
    flash(`已切换：${name}`)
  } catch (e) {
    flash(`切换失败：${e}`)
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
    flash(`切换通道失败：${e}`)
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
    flash(`切换服务商失败：${e}`)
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
    flash(`设置仅本地失败：${e}`)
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
    flash('已保存')
  } catch (e) {
    flash(`保存失败：${e}`)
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
    if (!quiet) flash(list?.length ? `找到 ${list.length} 个模型` : '未找到模型（服务未运行？）')
  } catch (e) {
    if (!quiet) flash(`列出模型失败：${e}`)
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
    flash(`保存语音设置失败：${e instanceof Error ? e.message : e}`)
    return false
  }
}

async function testVoice() {
  if (!(await saveVoice())) return
  busy.value = true
  try {
    await speak(`你好，我是${personaDraft.name.trim() || DEFAULT_PERSONA.name}。`)
    flash('已发送播放（由主窗口播放；无声请检查系统音量）')
  } catch (e) {
    flash(`TTS 播放失败：${e}`)
  } finally {
    busy.value = false
  }
}

async function saveTranslate() {
  try {
    await ConfigService.SaveTranslate(store.config.translate.targetLang, store.config.translate.autoSpeak)
    notifyChanged()
  } catch (e) {
    flash(`保存翻译设置失败：${e}`)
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
    flash(`保存显示设置失败：${e}`)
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
    flash(`保存待机设置失败：${e}`)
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
    flash(`保存界面设置失败：${e}`)
  }
}

function previewNap() {
  void Events.Emit('companion:nap-preview', {})
}

const shortcutLabels: Record<string, string> = {
  toggleVisible: '显示/隐藏',
  openChat: '打开对话',
  openTranslate: '打开翻译',
  openSettings: '打开设置',
  toggleClickThrough: '点击穿透',
  voiceInput: '语音输入',
  palette: '命令面板',
  translateClipboard: '翻译剪贴板',
}

function reportShortcutStatuses(statuses: Awaited<ReturnType<typeof ShortcutService.SaveShortcuts>>) {
  const list = statuses ?? []
  const failed = list.filter((s) => !s.ok)
  if (failed.length > 0) {
    flash(`部分失败：${failed.map((s) => `${shortcutLabels[s.action] ?? s.action}（${s.error}）`).join('；')}`)
  } else {
    flash(list.length > 0 ? `已应用 ${list.length} 个快捷键` : '快捷键已停用')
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
    flash(`保存失败：${e}`)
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
    flash(`重置失败：${e}`)
  } finally {
    busy.value = false
  }
}

async function pickAvatarFile() {
  try {
    await ConfigService.OpenModelsDir()
    flash('把 .vrm 文件放入目录后，点击刷新列表')
  } catch (e) {
    flash(`打开目录失败：${e}`)
  }
}
</script>

<template>
  <Transition name="panel">
    <div v-if="props.standalone || store.ui.settingsOpen" class="settings" @pointerdown.stop>
      <div class="settings-header" title="按住标题栏可拖动窗口">
        <span class="chat-title">设置</span>
        <span v-if="note" class="settings-note">{{ note }}</span>
        <button class="icon-btn" title="关闭" @click="closePanel">×</button>
      </div>

      <div class="settings-body">
        <section class="sec">
          <h3>模型</h3>
          <div class="row">
            <select
              class="grow"
              :value="store.config.modelPath"
              :disabled="busy"
              @change="pickAvatar(($event.target as HTMLSelectElement).value)"
            >
              <option value="" disabled>选择模型…</option>
              <option v-for="name in store.avatars" :key="name" :value="name">{{ name }}</option>
            </select>
            <button class="mini-btn" @click="refreshConfig">刷新</button>
            <button class="mini-btn" @click="pickAvatarFile">目录</button>
          </div>
          <div v-if="!store.avatars.length" class="hint">
            models 目录暂无 .vrm 文件，点击「目录」放入模型后刷新
          </div>
        </section>

        <section class="sec">
          <h3>人设</h3>
          <div class="field">
            <label>昵称</label>
            <input
              type="text"
              maxlength="20"
              v-model="personaDraft.name"
              :disabled="busy"
              placeholder="小伴"
            />
          </div>
          <div class="field-col">
            <label>性格与说话风格</label>
            <textarea
              rows="3"
              maxlength="300"
              v-model="personaDraft.personality"
              :disabled="busy"
            ></textarea>
          </div>
          <div class="field-col">
            <label>补充设定（可选）</label>
            <textarea
              rows="4"
              maxlength="2000"
              v-model="personaDraft.extra"
              :disabled="busy"
              placeholder="背景故事、口癖、对用户的称呼、话题边界等"
            ></textarea>
          </div>
          <div class="row">
            <button class="mini-btn" :disabled="busy" @click="savePersona">保存人设</button>
            <button class="mini-btn" :disabled="busy" @click="resetPersona">恢复默认</button>
          </div>
          <div class="hint">情绪/动作标签等回复格式固定，不受补充设定影响；保存后下一条消息生效</div>
        </section>

        <section class="sec">
          <h3>显示</h3>
          <div class="field">
            <label>大小 {{ scalePct }}%</label>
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
            <label>水平 {{ Math.round(store.config.view.yaw) }}°</label>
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
            <label>垂直 {{ Math.round(store.config.view.pitch) }}°</label>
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
            <button class="mini-btn" :disabled="busy" @click="resetView">重置视角</button>
            <span class="hint">大小 100% = 自动全身取景</span>
          </div>
        </section>

        <section class="sec">
          <h3>待机</h3>
          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.idle.napEnabled"
                @change="saveIdle"
              /> 空闲时打盹
            </label>
            <button class="mini-btn" :disabled="busy" @click="previewNap">预览打盹</button>
          </div>
          <div class="field">
            <label>空闲 {{ store.config.idle.napAfterMinutes }} 分</label>
            <input
              type="range"
              min="1"
              max="30"
              step="1"
              v-model.number="store.config.idle.napAfterMinutes"
              @change="saveIdle"
            />
          </div>
          <div class="hint">超过设定时间无键鼠操作 → 低头闭眼打盹；一动就醒</div>
        </section>

        <section class="sec">
          <h3>界面</h3>
          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.ui.openAtCursor"
                @change="saveUI"
              /> 对话/翻译窗口在鼠标位置打开
            </label>
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.ui.chatAlwaysOnTop"
                @change="saveUI"
              /> 对话窗口置顶
            </label>
            <label class="check">
              <input type="checkbox" v-model="autostart" @change="saveAutostart" /> 开机自启
            </label>
          </div>
          <div class="hint">两个窗口均可拖动、调整大小，内容自适应布局</div>
          <div class="row">
            <button class="mini-btn" :disabled="busy" @click="wipeHistory">清空对话历史</button>
          </div>
        </section>

        <section class="sec">
          <h3>快捷键</h3>
          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.shortcuts.enabled"
                @change="saveShortcuts"
              /> 启用全局快捷键
            </label>
            <button class="mini-btn primary" :disabled="busy" @click="saveShortcuts">保存并应用</button>
            <button class="mini-btn" :disabled="busy" @click="resetShortcuts">重置默认</button>
          </div>
          <template v-if="store.config.shortcuts.enabled">
            <div class="field">
              <label>显隐</label>
              <input
                v-model="store.config.shortcuts.toggleVisible"
                :disabled="busy"
                placeholder="Ctrl+Alt+H"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>对话</label>
              <input
                v-model="store.config.shortcuts.openChat"
                :disabled="busy"
                placeholder="Ctrl+Alt+C"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>翻译</label>
              <input
                v-model="store.config.shortcuts.openTranslate"
                :disabled="busy"
                placeholder="Ctrl+Alt+F"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>设置</label>
              <input
                v-model="store.config.shortcuts.openSettings"
                :disabled="busy"
                placeholder="Ctrl+Alt+S"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>穿透</label>
              <input
                v-model="store.config.shortcuts.toggleClickThrough"
                :disabled="busy"
                placeholder="Ctrl+Alt+T"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>语音</label>
              <input
                v-model="store.config.shortcuts.voiceInput"
                :disabled="busy"
                placeholder="Ctrl+Alt+V"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>面板</label>
              <input
                v-model="store.config.shortcuts.palette"
                :disabled="busy"
                placeholder="Ctrl+Shift+Space"
                @change="saveShortcuts"
              />
            </div>
            <div class="field">
              <label>剪贴板</label>
              <input
                v-model="store.config.shortcuts.translateClipboard"
                :disabled="busy"
                placeholder="Ctrl+Alt+X"
                @change="saveShortcuts"
              />
            </div>
          </template>
          <div class="hint">
            格式：Ctrl+Alt+H / Ctrl+Shift+Space；留空不绑定；被其他程序占用会提示失败
          </div>
        </section>

        <section class="sec">
          <h3>插件</h3>
          <div class="row">
            <label class="check">
              <input type="checkbox" v-model="toolsEnabled" :disabled="busy" @change="saveToolsEnabled" />
              启用 LLM 工具调用
            </label>
            <span class="hint">开启后插件命令可由模型自动调用（非流式；模型需支持 tools，90 秒无响应会自动回退普通对话）</span>
          </div>
          <div class="row">
            <button class="mini-btn" :disabled="busy" @click="loadPlugins(true)">刷新</button>
            <button class="mini-btn" :disabled="busy" @click="openPluginsDir">打开目录</button>
            <label class="mini-btn" :style="{ opacity: busy ? 0.5 : 1 }">
              安装 zip
              <input type="file" accept=".zip" style="display: none" :disabled="busy" @change="installPluginZip" />
            </label>
          </div>
          <div v-if="plugins.length === 0" class="hint">
            暂无插件。目录：%APPDATA%\NowQsVRMCompanion\plugins\&lt;id&gt;\manifest.json
          </div>
          <div v-for="p in plugins" :key="p.id" class="plugin-card">
            <div class="provider-item" :class="{ on: p.enabled }">
              <label class="check">
                <input
                  type="checkbox"
                  :checked="p.enabled"
                  :disabled="busy || !!p.error"
                  @change="togglePlugin(p, ($event.target as HTMLInputElement).checked)"
                />
                {{ p.name }}
                <span class="p-fb">v{{ p.version }}</span>
              </label>
              <span class="p-fb plugin-commands">{{ (p.commands ?? []).map((c) => '/' + c.name).join(' ') }}</span>
              <button class="mini-btn plugin-settings-btn" :disabled="busy" @click="openPluginSettings(p)">设置</button>
            </div>
          </div>
          <div v-if="pluginError" class="hint" style="color: #ffb4b4">{{ pluginError }}</div>
          <div v-for="p in plugins.filter((x) => x.error)" :key="p.id + '-err'" class="hint" style="color: #ffb4b4">
            {{ p.name || p.id }}：{{ p.error }}
          </div>
          <div class="hint">
            插件以独立进程运行；每个插件在主界面最多显示 1 个按钮（默认隐藏），可在插件「设置」中开启并绑定快捷键；命令可在对话输入 /命令 或命令面板（Ctrl+Shift+Space）执行
          </div>
        </section>

        <section class="sec">
          <h3>技能</h3>
          <div class="row">
            <label class="check">
              <input type="checkbox" v-model="skillsAutoUse" :disabled="busy" @change="saveSkillsAutoUse" />
              允许模型自动选择技能
            </label>
            <span class="hint">关闭后仍可在对话输入 /skill &lt;id&gt; &lt;请求&gt; 手动调用</span>
          </div>
          <div class="row">
            <button class="mini-btn" :disabled="busy" @click="loadSkills(true)">刷新</button>
            <button class="mini-btn" :disabled="busy" @click="openSkillsDir">打开目录</button>
            <label class="mini-btn" :style="{ opacity: busy ? 0.5 : 1 }">
              安装 zip
              <input type="file" accept=".zip" style="display: none" :disabled="busy" @change="installSkillZip" />
            </label>
          </div>
          <div v-if="skills.length === 0" class="hint">
            暂无技能。技能是包含 SKILL.md 的目录，也可打包成 zip 安装到 %APPDATA%\NowQsVRMCompanion\skills\&lt;id&gt;\
          </div>
          <div v-for="sk in skills" :key="sk.id" class="plugin-card">
            <div class="provider-item" :class="{ on: sk.enabled }">
              <label class="check">
                <input
                  type="checkbox"
                  :checked="sk.enabled"
                  :disabled="busy || !!sk.error"
                  @change="toggleSkill(sk, ($event.target as HTMLInputElement).checked)"
                />
                {{ sk.name }}
                <span class="p-fb">v{{ sk.version }}</span>
              </label>
              <span class="p-fb plugin-commands">{{ sk.description }}</span>
              <button class="mini-btn plugin-settings-btn" :disabled="busy" @click="deleteSkill(sk)">删除</button>
            </div>
            <div class="hint">使用：/skill {{ sk.id }} &lt;你的请求&gt;</div>
          </div>
          <div v-if="skillError" class="hint" style="color: #ffb4b4">{{ skillError }}</div>
          <div v-for="sk in skills.filter((x) => x.error)" :key="sk.id + '-err'" class="hint" style="color: #ffb4b4">
            {{ sk.name || sk.id }}：{{ sk.error }}
          </div>
          <div class="hint">
            技能格式：SKILL.md（YAML frontmatter：name/description/version）+ 正文说明；对话中用 /skill 调用，或开启自动选择后由模型决定
          </div>
        </section>

        <section class="sec">
          <h3>联网搜索</h3>
          <div class="row">
            <label class="check">
              <input type="checkbox" v-model="webSearchEnabled" :disabled="busy" @change="saveWebSearchEnabled" />
              允许联网搜索（Bing）
            </label>
            <span class="hint">开启后模型可调用 web_search；也可在对话输入 /search 关键词</span>
          </div>
          <div class="hint">搜索请求会发送到 Bing；不需要 Chrome/Playwright，使用的是轻量 RSS 搜索。</div>
        </section>

        <section class="sec">
          <h3>对话通道</h3>
          <div class="row">
            <label class="radio">
              <input
                type="radio"
                :checked="store.gateway.activeKind !== 'cloud'"
                :disabled="busy"
                @change="setChannel('local')"
              /> 本地
            </label>
            <label class="radio">
              <input
                type="radio"
                :checked="store.gateway.activeKind === 'cloud'"
                :disabled="busy"
                @change="setChannel('cloud')"
              /> 云端
            </label>
            <label class="check">
              <input type="checkbox" :checked="store.gateway.offlineOnly" :disabled="busy" @change="toggleOffline" />
              仅本地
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
              <span class="p-kind" :class="p.kind">{{ p.kind === 'cloud' ? '云' : '本' }}</span>
              <span class="p-fb" v-if="p.id === store.gateway.fallbackProvider && p.id !== store.gateway.activeProvider">备</span>
            </label>
          </div>
        </section>

        <section v-if="editing.id" class="sec">
          <h3>提供商：{{ editing.name }}</h3>
          <div class="field">
            <label>地址</label>
            <input v-model="editing.baseUrl" :disabled="busy" placeholder="http://127.0.0.1:11434" />
          </div>
          <div class="field">
            <label>模型</label>
            <SuggestInput
              v-model="editing.model"
              :options="modelSuggestions"
              :disabled="busy"
              :loading="modelLoading"
              placeholder="qwen2.5:7b"
              empty-text="未找到模型（服务未运行？）"
              @toggle="onModelMenuToggle"
            />
          </div>
          <div class="field" v-if="editing.kind === 'cloud'">
            <label>API Key</label>
            <input
              v-model="editing.apiKey"
              type="password"
              :disabled="busy"
              placeholder="留空保持不变（加密存储）"
              autocomplete="off"
            />
          </div>
          <div class="row">
            <button class="mini-btn" :disabled="busy" @click="loadModelList(false)">刷新模型</button>
            <button class="mini-btn primary" :disabled="busy" @click="saveProvider">保存</button>
          </div>
        </section>

        <section class="sec">
          <h3>语音（TTS）</h3>
          <div class="field">
            <label>引擎</label>
            <select v-model="store.config.voice.provider" :disabled="busy" @change="saveVoice">
              <option value="sapi">本地 SAPI（零依赖）</option>
              <option value="openai">云端 OpenAI 兼容</option>
              <option value="voicevox">VOICEVOX 本地引擎</option>
            </select>
          </div>

          <template v-if="store.config.voice.provider === 'sapi'">
            <div class="field">
              <label>语音</label>
              <select
                v-model="store.config.voice.sapi.voiceName"
                :disabled="busy || !voices.length"
                @change="saveVoice"
              >
                <option value="">系统默认</option>
                <option v-for="v in voices" :key="v.name" :value="v.name">{{ voiceLabel(v) }}</option>
              </select>
              <button class="mini-btn" :disabled="busy" title="重新枚举已安装语音" @click="loadVoices(true)">
                刷新
              </button>
            </div>
            <div v-if="!voices.length" class="hint">
              未检测到语音包，可到 Windows 设置 → 时间和语言 → 语音 安装
            </div>
            <div class="hint">方言/粤语：安装 Windows「香港粤语」语音包后，上方会出现 zh-HK 语音可选</div>
          </template>

          <template v-else-if="store.config.voice.provider === 'openai'">
            <div class="field">
              <label>地址</label>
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
                :placeholder="store.config.voice.openai.apiKey ? '已加密保存（留空保持不变）' : 'sk-…'"
                autocomplete="off"
                @change="saveVoice"
              />
            </div>
            <div class="field">
              <label>模型</label>
              <SuggestInput
                v-model="store.config.voice.openai.model"
                :options="TTS_MODELS"
                :disabled="busy"
                @change="saveVoice"
              />
            </div>
            <div class="field">
              <label>音色</label>
              <SuggestInput
                v-model="store.config.voice.openai.voice"
                :options="TTS_VOICES"
                :disabled="busy"
                @change="saveVoice"
              />
            </div>
            <div class="hint">兼容 OpenAI /v1/audio/speech 的服务（如硅基流动 CosyVoice），合成 WAV 后本地播放</div>
          </template>

          <template v-else>
            <div class="field">
              <label>引擎地址</label>
              <input
                v-model="store.config.voice.voicevox.url"
                :disabled="busy"
                placeholder="http://127.0.0.1:50021"
                @change="saveVoice"
              />
            </div>
            <div class="field">
              <label>角色</label>
              <select
                v-model.number="store.config.voice.voicevox.styleId"
                :disabled="busy || !voicevoxStyles.length"
                @change="saveVoice"
              >
                <option v-for="s in voicevoxStyles" :key="s.styleId" :value="s.styleId">
                  {{ voicevoxLabel(s) }}
                </option>
              </select>
              <button class="mini-btn" :disabled="busy" title="重新读取引擎角色" @click="loadVoicevoxStyles">
                刷新
              </button>
            </div>
            <div v-if="!voicevoxStyles.length" class="hint">
              未连接 VOICEVOX 引擎（先启动本地引擎，默认 http://127.0.0.1:50021）
            </div>
          </template>

          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.voice.ttsEnabled"
                @change="saveVoice"
              /> TTS 朗读回复
            </label>
            <button class="mini-btn" @click="testVoice">测试</button>
          </div>
          <div class="field">
            <label>音量 {{ store.config.voice.volume }}</label>
            <input
              type="range"
              min="0"
              max="100"
              v-model.number="store.config.voice.volume"
              @change="saveVoice"
            />
          </div>
          <div class="field">
            <label>语速 {{ (store.config.voice.rate ?? 1).toFixed(1) }}×</label>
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

        <section class="sec">
          <h3>语音输入（ASR）</h3>
          <div class="field">
            <label>方式</label>
            <select v-model="store.config.voice.asrProvider" :disabled="busy" @change="saveVoice">
              <option value="sapi">本地 SAPI（离线）</option>
              <option value="openai">云端 Whisper（支持粤语等方言）</option>
            </select>
          </div>

          <template v-if="store.config.voice.asrProvider === 'sapi'">
            <div class="field">
              <label>引擎</label>
              <select
                v-model="store.config.voice.asrRecognizer"
                :disabled="busy || !recognizers.length"
                @change="saveVoice"
              >
                <option value="">系统默认</option>
                <option v-for="r in recognizers" :key="r.id" :value="r.id">{{ asrLabel(r) }}</option>
              </select>
              <button class="mini-btn" :disabled="busy" @click="loadRecognizers(true)">刷新</button>
            </div>
            <div v-if="!recognizers.length" class="hint">
              未检测到识别引擎，可在 Windows 设置 → 时间和语言 → 语音 安装
            </div>
          </template>

          <template v-else>
            <div class="field">
              <label>提供商</label>
              <select v-model="store.config.voice.asrCloudProvider" :disabled="busy" @change="saveVoice">
                <option v-for="p in cloudProviders" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select>
            </div>
            <div class="field">
              <label>模型</label>
              <SuggestInput
                v-model="store.config.voice.asrModel"
                :options="ASR_MODELS"
                :disabled="busy"
                @change="saveVoice"
              />
            </div>
            <div class="field">
              <label>语言</label>
              <select v-model="store.config.voice.asrLanguage" :disabled="busy" @change="saveVoice">
                <option value="auto">自动检测（含方言）</option>
                <option value="yue">粤语（yue，部分服务）</option>
                <option value="zh">中文（zh）</option>
                <option value="en">English（en）</option>
                <option value="ja">日本語（ja）</option>
                <option value="ko">한국어（ko）</option>
              </select>
            </div>
            <div class="hint">
              云端识别需要所选 Provider 配置 API Key；粤语建议「自动检测」或 SenseVoice 模型
            </div>
            <div v-if="!asrCloudReady" class="hint" style="color: #ffb4b4">
              当前 Provider 未配置 Key（或非云端），语音识别将自动回退本地 SAPI
            </div>
          </template>

          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                v-model="store.config.voice.asrAutoSpeakReply"
                @change="saveVoice"
              /> 语音输入后朗读回复
            </label>
            <button class="mini-btn" :disabled="busy" @click="testAsr">录音测试</button>
          </div>
          <div class="hint">聊天框点「话」开始录音，说完自动识别并发送（最长 60 秒）</div>
        </section>

        <section class="sec">
          <h3>翻译</h3>
          <div class="row">
            <label>目标语言</label>
            <select v-model="store.config.translate.targetLang" @change="saveTranslate">
              <option value="zh">{{ langLabel('zh') }}（自动判断英/中）</option>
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
              /> 自动朗读译文
            </label>
          </div>
        </section>
      </div>
    </div>
  </Transition>
</template>
