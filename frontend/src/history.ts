import * as HistoryService from '../bindings/vrm-companion/historyservice'
import { store, nextMessageId } from './stores/app'

/** 从本地 history.json 载入对话历史（仅首次或清空后调用）。 */
export async function loadHistory(): Promise<void> {
  try {
    const items = (await HistoryService.Load()) ?? []
    store.chat.messages = items.map((it) => ({
      id: nextMessageId(),
      role: it.role === 'user' ? 'user' : 'assistant',
      text: it.text,
      provider: it.provider || undefined,
      kind: it.kind || undefined,
      ts: it.ts || Date.now(),
    }))
  } catch {
    /* ignore */
  }
}

/** 把当前对话（去除流式/错误条目）持久化。 */
export async function saveHistory(): Promise<void> {
  const items = store.chat.messages
    .filter((m) => !m.streaming && !m.error && m.text.trim() && m.text !== '……')
    .map((m) => ({
      role: m.role,
      text: m.text,
      provider: m.provider ?? '',
      kind: m.kind ?? '',
      ts: m.ts ?? Date.now(),
    }))
  try {
    await HistoryService.Save(items)
  } catch {
    /* ignore */
  }
}

export async function clearHistory(): Promise<void> {
  try {
    await HistoryService.Clear()
  } catch {
    /* ignore */
  }
  store.chat.messages = []
}