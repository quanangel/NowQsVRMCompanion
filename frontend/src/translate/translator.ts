import { store } from '../stores/app'
import { chat, subscribeDeltas } from '../agent/llmClient'
import { buildTranslatePrompt } from './prompts'
import { speak } from '../voice/tts'
import * as LLMService from '../../bindings/nowqsvrmcompanion/internal/agent/llmservice'

const CJK_RE = /[一-鿿぀-ヿ가-힯]/

function targetLabel(text: string): string {
  const cfg = store.config.translate.targetLang
  if (cfg === 'en') return 'English'
  if (cfg === 'ja') return '日本語'
  if (cfg === 'zh') {
    return CJK_RE.test(text) ? 'English' : '中文'
  }
  return cfg
}

const LABELS: Record<string, string> = {
  zh: '中文',
  en: 'English',
  ja: '日本語',
}

export async function translateText(text: string): Promise<void> {
  const source = text.trim()
  if (!source || store.ui.busy) return

  store.ui.translateOpen = true
  store.ui.chatOpen = false
  const target = targetLabel(source)
  Object.assign(store.translate, {
    active: true,
    streaming: true,
    source,
    result: '',
    target,
    error: '',
    draft: '',
  })

  store.ui.busy = true
  const requestId = `translate-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
  let buffer = ''

  const off = subscribeDeltas((d) => {
    if (d.content) {
      buffer += d.content
      store.translate.result = buffer
    }
    if (d.error) store.translate.error = d.error
  }, requestId)

  try {
    await chat([
      { role: 'system', content: buildTranslatePrompt(target) },
      { role: 'user', content: source },
    ], '', requestId)
    // 流结束后向网关取回权威全文兜底，保证最终文本完整（事件仅作实时展示）
    const full = await LLMService.ReplyText(requestId)
    if (full && full !== buffer) {
      buffer = full
      store.translate.result = full
    }
  } catch (e) {
    store.translate.error = e instanceof Error ? e.message : String(e)
  } finally {
    off()
    store.ui.busy = false
    store.translate.streaming = false
    if (store.config.translate.autoSpeak && buffer && !store.translate.error) {
      store.ui.speaking = true
      speak(buffer)
        .catch(() => undefined)
        .finally(() => {
          store.ui.speaking = false
        })
    }
  }
}

export const langLabel = (code: string): string => LABELS[code] ?? code
