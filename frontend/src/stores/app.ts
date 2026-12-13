import { reactive } from 'vue'
import type { ChatAttachment, ChatMessageView } from '../types'
import type { GatewayState } from '../../bindings/nowqsvrmcompanion/llm/models'
import type { ProviderConfig, VoiceSettings, TranslateSettings } from '../../bindings/nowqsvrmcompanion/settings/models'
import type { AppConfigView } from '../../bindings/nowqsvrmcompanion/internal/config/models'
import type { SessionSummary } from '../../bindings/nowqsvrmcompanion/internal/session/models'

export const store = reactive({
  ready: false,
  stageError: '',
  hint: '',
  ui: {
    chatOpen: false,
    settingsOpen: false,
    translateOpen: false,
    clickThrough: false,
    busy: false,
    speaking: false,
    napping: false,
    listening: false,
  },
  chat: {
    messages: [] as ChatMessageView[],
    draft: '',
    sessionId: '',
    sessions: [] as SessionSummary[],
    pendingAttachments: [] as ChatAttachment[],
  },
  translate: {
    active: false,
    streaming: false,
    source: '',
    result: '',
    target: '',
    error: '',
    draft: '',
  },
  gateway: {
    activeProvider: '',
    activeKind: '',
    offlineOnly: false,
    providers: [] as ProviderConfig[],
    fallbackProvider: '',
  } as GatewayState,
  config: {
    modelPath: '',
    view: { scale: 1, yaw: 0, pitch: 0 },
    idle: { napEnabled: true, napAfterMinutes: 5 },
shortcuts: {
      enabled: true,
      toggleVisible: 'Ctrl+Alt+H',
      openChat: 'Ctrl+Alt+C',
      openTranslate: 'Ctrl+Alt+F',
      openSettings: 'Ctrl+Alt+S',
      toggleClickThrough: 'Ctrl+Alt+T',
      voiceInput: 'Ctrl+Alt+V',
      palette: 'Ctrl+Shift+Space',
      translateClipboard: 'Ctrl+Alt+X',
    },
    ui: { openAtCursor: true, theme: 'light', language: 'auto' },
    persona: {
      name: '小伴',
      personality: '你性格温柔、好奇、略带俏皮，说话简短自然，像朋友聊天。',
      extra: '',
    },
    voice: {
      ttsEnabled: false,
      volume: 80,
      rate: 1,
      provider: 'sapi',
      asrRecognizer: '',
      asrAutoSpeakReply: true,
      asrProvider: 'sapi',
      asrCloudProvider: 'openai',
      asrModel: 'whisper-1',
      asrLanguage: 'auto',
      sapi: { voiceName: '' },
      openai: { baseUrl: 'https://api.openai.com', apiKey: '', model: 'tts-1', voice: 'alloy' },
      voicevox: { url: 'http://127.0.0.1:50021', styleId: 0, styleName: '' },
    } as VoiceSettings,
    translate: { targetLang: 'zh', autoSpeak: false } as TranslateSettings,
  } as AppConfigView,
  avatars: [] as string[],
  hasAvatar: false,
  motions: [] as string[],
})

let seq = 1
export function nextMessageId(): number {
  return seq++
}

export function pushMessage(msg: Omit<ChatMessageView, 'id'>): ChatMessageView {
  const full: ChatMessageView = { id: nextMessageId(), ts: msg.ts ?? Date.now(), ...msg }
  store.chat.messages.push(full)
  // 返回数组内的响应式代理：直接改原始对象不触发依赖（流式文本/自动滚动 watch 失效）
  return store.chat.messages[store.chat.messages.length - 1]
}

export function lastAssistant(): ChatMessageView | undefined {
  for (let i = store.chat.messages.length - 1; i >= 0; i--) {
    if (store.chat.messages[i].role === 'assistant') return store.chat.messages[i]
  }
  return undefined
}
