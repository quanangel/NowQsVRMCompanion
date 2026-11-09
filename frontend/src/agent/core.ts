import { store, pushMessage } from '../stores/app'
import { PERSONA } from './persona'
import { parseStream } from './protocol'
import { chat, subscribeDeltas } from './llmClient'
import { getStage } from '../three/current'
import { speak } from '../voice/tts'
import type { Message } from '../../bindings/vrm-companion/llm/models'
import { Events } from '@wailsio/runtime'
import * as WindowService from '../../bindings/vrm-companion/windowservice'
import * as PluginService from '../../bindings/vrm-companion/pluginservice'
import { saveHistory } from '../history'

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

  if (text.startsWith('/')) {
    const name = text.slice(1).split(/\s+/)[0] ?? ''
    const args = text.slice(1 + name.length).trim()
    try {
      const res = await PluginService.InvokeCommand(name, args)
      const out = (res?.text ?? '').trim() || '（插件无输出）'
      pushMessage({ role: 'assistant', text: out })
      void Events.Emit('ui:chat-reply', { text: out })
      if (res?.speak || store.config.voice.ttsEnabled) {
        void speak(out)
      }
      void saveHistory()
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      pushMessage({ role: 'assistant', text: `插件命令失败：${msg}`, error: msg })
    }
    return
  }

  const history = toHistory()
  pushMessage({ role: 'user', text })
  const msg = pushMessage({ role: 'assistant', text: '', streaming: true })

  store.ui.busy = true

  let outgoing = text
  try {
    const revised = await PluginService.BeforeSend(text)
    if (revised && revised.trim()) outgoing = revised
  } catch {
    /* 插件钩子失败不阻塞对话 */
  }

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
    await chat([{ role: 'system', content: PERSONA }, ...history, { role: 'user', content: outgoing }])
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
    void saveHistory()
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
