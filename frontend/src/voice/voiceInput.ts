import { store } from '../stores/app'
import { sendUserMessage } from '../agent/core'
import { listen, stopListening } from './asr'
import { cancelRecording, startRecording, stopRecording } from './recorder'
import * as AsrService from '../../bindings/nowqsvrmcompanion/asrservice'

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
    setHint('正在回复中，识别文本已填入输入框')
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
    setHint('正在等待回复，完成后再录音')
    return
  }

  const wantCloud = store.config.voice.asrProvider === 'openai'
  const useCloud = wantCloud && cloudConfigured()
  if (wantCloud && !useCloud) {
    setHint('云端识别未配置（Provider 或 Key），本次使用本地识别')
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
        setHint(`无法访问麦克风：${e instanceof Error ? e.message : String(e)}`)
        return
      }
      setHint('录音中…说完再点「听」结束（最长 60 秒）')
      const rec = await session.done
      if (cancelled || gen !== voiceGen) return
      if (!rec) {
        setHint('未录到声音，请检查麦克风')
        return
      }
      setHint('识别中…')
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
      setHint('正在聆听…请说话（60 秒内）')
      text = await listen(60)
      if (cancelled || gen !== voiceGen) return
    }

    if (cancelled || gen !== voiceGen) return
    if (!text.trim()) {
      setHint('未识别到语音，请检查麦克风或再说一次')
      return
    }
    await deliverText(text)
  } catch (e) {
    if (!cancelled) {
      setHint(`语音识别失败：${e instanceof Error ? e.message : String(e)}`)
    }
  } finally {
    store.ui.listening = false
  }
}