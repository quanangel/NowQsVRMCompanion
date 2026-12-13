import { store } from '../stores/app'
import { sendUserMessage } from '../agent/core'
import { listen, stopListening } from './asr'
import { cancelRecording, startRecording, stopRecording } from './recorder'
import * as AsrService from '../../bindings/nowqsvrmcompanion/internal/voice/asrservice'
import { t } from '../i18n'

let cancelled = false
let voiceGen = 0 // 代数：新一轮 toggle 使旧在途流程（含云端识别 await 期间）失效，免旧文本与新录音并发投递
let activeMode: 'sapi' | 'cloud' = 'sapi'

function setHint(msg: string) {
  store.hint = msg
  window.setTimeout(() => {
    if (store.hint === msg) store.hint = ''
  }, 3000)
}

async function deliverText(text: string) {
  if (store.ui.busy) {
    store.chat.draft = text
    setHint(t('voice.busyDraft'))
    return
  }
  await sendUserMessage(text, { voice: true })
}

async function cancelCurrent() {
  cancelled = true
  voiceGen++
  if (activeMode === 'cloud') {
    cancelRecording()
  } else {
    await stopListening()
  }
  store.ui.listening = false
}

const cloudConfigured = (): boolean => {
  if (store.config.voice.asrProvider !== 'openai') return false
  const id = store.config.voice.asrCloudProvider
  const p = (store.gateway.providers ?? []).find((x) => x.id === id)
  return !!p && p.kind === 'cloud' && p.apiKey === 'encrypted'
}

/** 聊天框「话」按钮 / 全局快捷键共用的语音输入开关。 */
export async function toggleVoiceInput(): Promise<void> {
  if (store.ui.listening) {
    await cancelCurrent()
    return
  }
  if (store.ui.busy) {
    setHint(t('voice.busyWait'))
    return
  }

  const wantCloud = store.config.voice.asrProvider === 'openai'
  const useCloud = wantCloud && cloudConfigured()
  if (wantCloud && !useCloud) {
    setHint(t('voice.cloudNotConfigured'))
  }

  cancelled = false
  const gen = ++voiceGen
  store.ui.listening = true
  try {
    let text = ''

    if (useCloud) {
      activeMode = 'cloud'
      let session: Awaited<ReturnType<typeof startRecording>>
      try {
        session = await startRecording(60000)
      } catch (e) {
        setHint(t('voice.micFailed', { err: e instanceof Error ? e.message : String(e) }))
        return
      }
      setHint(t('voice.recording'))
      const rec = await session.done
      if (cancelled || gen !== voiceGen) return
      if (!rec) {
        setHint(t('voice.noAudio'))
        return
      }
      setHint(t('voice.recognizing'))
      text = await AsrService.TranscribeCloud({
        audioBase64: rec.base64,
        mimeType: rec.mime,
        providerId: store.config.voice.asrCloudProvider,
        model: store.config.voice.asrModel,
        language: store.config.voice.asrLanguage,
      })
      if (cancelled || gen !== voiceGen) return // 云端识别 await 期间取消/新一轮：不再投递旧文本
    } else {
      activeMode = 'sapi'
      setHint(t('voice.listening'))
      text = await listen(60)
      if (cancelled || gen !== voiceGen) return
    }

    if (cancelled || gen !== voiceGen) return
    if (!text.trim()) {
      setHint(t('voice.noSpeech'))
      return
    }
    await deliverText(text)
  } catch (e) {
    if (!cancelled) {
      setHint(t('voice.asrFailed', { err: e instanceof Error ? e.message : String(e) }))
    }
  } finally {
    store.ui.listening = false
  }
}