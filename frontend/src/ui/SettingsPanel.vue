<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { store } from '../stores/app'
import * as ConfigService from '../../bindings/vrm-companion/configservice'
import * as LLMService from '../../bindings/vrm-companion/llmservice'
import * as VoiceService from '../../bindings/vrm-companion/voiceservice'
import * as WindowService from '../../bindings/vrm-companion/windowservice'
import type { ProviderConfig } from '../../bindings/vrm-companion/settings/models'
import type { VoiceInfo, VoicevoxStyleInfo } from '../../bindings/vrm-companion/models'
import { speak } from '../voice/tts'
import { langLabel } from '../translate/translator'

const props = withDefaults(defineProps<{ standalone?: boolean }>(), { standalone: false })

const busy = ref(false)
const note = ref('')
const modelSuggestions = ref<string[]>([])
const voices = ref<VoiceInfo[]>([])
const voicevoxStyles = ref<VoicevoxStyleInfo[]>([])
const apiKeyInput = ref('')

watch(
  () => props.standalone || store.ui.settingsOpen,
  (open) => {
    if (!open) return
    if (voices.value.length === 0) void loadVoices()
    if (store.config.voice.provider === 'voicevox') void loadVoicevoxStyles()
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
    await WindowService.HideSettings()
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

function voiceLabel(v: VoiceInfo): string {
  return `${v.name} (${v.culture})`
}

function voicevoxLabel(s: VoicevoxStyleInfo): string {
  return `${s.speakerName} / ${s.styleName}`
}

const providers = computed(() => store.gateway.providers ?? [])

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
}

async function refreshGateway() {
  store.gateway = await LLMService.GetState()
  loadProvider(store.gateway.activeProvider)
}

async function refreshConfig() {
  store.config = await ConfigService.GetView()
  store.avatars = (await ConfigService.ListAvatarModels()) ?? []
  store.hasAvatar = store.avatars.length > 0
}

function flash(msg: string) {
  note.value = msg
  setTimeout(() => {
    if (note.value === msg) note.value = ''
  }, 2500)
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

async function loadModelList() {
  busy.value = true
  try {
    const list = await LLMService.ListModels(editing.id)
    modelSuggestions.value = (list ?? []).map((m) => m.id)
    flash(list?.length ? `找到 ${list.length} 个模型` : '未找到模型（服务未运行？）')
  } finally {
    busy.value = false
  }
}

async function saveVoice() {
  store.ui.speaking = false
  const payload = JSON.parse(JSON.stringify(store.config.voice)) as typeof store.config.voice
  const typed = apiKeyInput.value.trim()
  if (typed) payload.openai.apiKey = typed
  await ConfigService.SaveVoice(payload)
  const view = await ConfigService.GetView()
  store.config.voice = view.voice
  apiKeyInput.value = ''
  notifyChanged()
}

async function testVoice() {
  await saveVoice()
  busy.value = true
  try {
    await speak('你好，我是小伴。')
    flash('播放完成（无声请检查系统音量与输出设备）')
  } catch (e) {
    flash(`TTS 播放失败：${e}`)
  } finally {
    busy.value = false
  }
}

async function saveTranslate() {
  await ConfigService.SaveTranslate(store.config.translate.targetLang, store.config.translate.autoSpeak)
  notifyChanged()
}

const scalePct = computed({
  get: () => Math.round((store.config.view?.scale ?? 1) * 100),
  set: (value: number) => {
    if (store.config.view) store.config.view.scale = value / 100
  },
})

async function saveView() {
  await ConfigService.SaveView(JSON.parse(JSON.stringify(store.config.view)))
  const view = await ConfigService.GetView()
  store.config.view = view.view
  notifyChanged()
}

async function resetView() {
  store.config.view = { scale: 1, yaw: 0, pitch: 0 }
  await saveView()
}

async function pickAvatarFile() {
  await ConfigService.OpenModelsDir()
  flash('把 .vrm 文件放入目录后，点击刷新列表')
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
            <input v-model="editing.model" :disabled="busy" list="model-suggestions" placeholder="qwen2.5:7b" />
            <datalist id="model-suggestions">
              <option v-for="m in modelSuggestions" :key="m" :value="m" />
            </datalist>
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
            <button class="mini-btn" :disabled="busy" @click="loadModelList">刷新模型</button>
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
              <input
                v-model="store.config.voice.openai.model"
                :disabled="busy"
                list="tts-model-list"
                @change="saveVoice"
              />
              <datalist id="tts-model-list">
                <option value="tts-1" />
                <option value="tts-1-hd" />
                <option value="gpt-4o-mini-tts" />
              </datalist>
            </div>
            <div class="field">
              <label>音色</label>
              <input
                v-model="store.config.voice.openai.voice"
                :disabled="busy"
                list="tts-voice-list"
                @change="saveVoice"
              />
              <datalist id="tts-voice-list">
                <option value="alloy" />
                <option value="echo" />
                <option value="fable" />
                <option value="onyx" />
                <option value="nova" />
                <option value="shimmer" />
              </datalist>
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
