import { store } from '../stores/app'
import { sendUserMessage } from '../agent/core'
import { listen, stopListening } from './asr'
import { cancelRecording, startRecording, stopRecording } from './recorder'
import * as AsrService from '../../bindings/vrm-companion/asrservice'

let cancelled = false

function setHint(msg: string) {
  store.hint = msg
  window.setTimeout(() => {
    if (store.hint === msg) store.hint = ''
  }, 3000)
}

const cloudAsr = () => store.config.voice.asrProvider === 'openai'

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
  if (cloudAsr()) {
    cancelRecording()
  } else {
    await stopListening()
  }
  store.ui.listening = false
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

  cancelled = false
  store.ui.listening = true
  try {
    let text = ''

    if (cloudAsr()) {
      let session: Awaited<ReturnType<typeof startRecording>>
      try {
        session = await startRecording(60000)
      } catch (e) {
        setHint(`无法访问麦克风：${e instanceof Error ? e.message : String(e)}`)
        return
      }
      setHint('录音中…说完再点「听」结束（最长 60 秒）')
      const rec = await session.done
      if (cancelled) return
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
    } else {
      setHint('正在聆听…请说话（60 秒内）')
      text = await listen(60)
      if (cancelled) return
    }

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