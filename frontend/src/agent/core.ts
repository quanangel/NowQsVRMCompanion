import { store, pushMessage } from '../stores/app'
import { PERSONA } from './persona'
import { parseStream } from './protocol'
import { chat, subscribeDeltas } from './llmClient'
import { getStage } from '../three/current'
import { speak } from '../voice/tts'
import type { Message } from '../../bindings/vrm-companion/llm/models'
import { Events } from '@wailsio/runtime'
import * as WindowService from '../../bindings/vrm-companion/windowservice'

const HISTORY_LIMIT = 20

function toHistory(): Message[] {
  const out: Message[] = []
  for (const m of store.chat.messages) {
    if (m.error || m.streaming) continue
    out.push({ role: m.role, content: m.text })
    if (out.length >= HISTORY_LIMIT * 2) break
  }
  return out
}

export async function sendUserMessage(raw: string, opts?: { voice?: boolean }): Promise<void> {
  const text = raw.trim()
  if (!text || store.ui.busy) return
  store.chat.draft = ''

  if (text === '/tr' || text.startsWith('/tr ')) {
    const payload = text.slice(3).trim()
    if (payload) {
      await WindowService.ShowTranslate()
      void Events.Emit('translate:request', { text: payload })
    }
    return
  }

  pushMessage({ role: 'user', text })
  const msg = pushMessage({ role: 'assistant', text: '', streaming: true })

  store.ui.busy = true
  let buffer = ''
  let appliedMotions = 0

  const off = subscribeDeltas((d) => {
    if (d.kind) {
      msg.kind = d.kind
      msg.provider = d.provider
    }
    if (d.content) {
      buffer += d.content
      const parsed = parseStream(buffer)
      msg.text = parsed.text
      if (parsed.emotion) getStage()?.setEmotion(parsed.emotion)
      if (parsed.motions.length > appliedMotions) {
        for (const name of parsed.motions.slice(appliedMotions)) {
          getStage()?.playMotion(name)
        }
        appliedMotions = parsed.motions.length
      }
    }
    if (d.error) msg.error = d.error
  })

  try {
    await chat([{ role: 'system', content: PERSONA }, ...toHistory(), { role: 'user', content: text }])
  } catch (e) {
    msg.error = e instanceof Error ? e.message : String(e)
  } finally {
    off()
    store.ui.busy = false
    msg.streaming = false
    if (!msg.text.trim()) {
      msg.text = msg.error ? '（连接失败）' : '……'
    }
    void Events.Emit('ui:chat-reply', { text: msg.text, kind: msg.kind, provider: msg.provider })
    const wantSpeak = opts?.voice
      ? store.config.voice.asrAutoSpeakReply
      : store.config.voice.ttsEnabled
    if (wantSpeak) {
      store.ui.speaking = true
      speak(msg.text)
        .catch(() => undefined)
        .finally(() => {
          store.ui.speaking = false
        })
    }
  }
}
