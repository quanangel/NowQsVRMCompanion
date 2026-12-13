import * as SessionService from '../bindings/nowqsvrmcompanion/internal/session/sessionservice'
import { store, nextMessageId } from './stores/app'
import type { HistoryItem, Session } from '../bindings/nowqsvrmcompanion/internal/session/models'
import type { ChatActivity } from './types'
import { t } from './i18n'

function applySession(session: Session): void {
  store.chat.sessionId = session.id
  store.chat.messages = (session.messages ?? []).map((it) => ({
    id: nextMessageId(),
    role: it.role === 'user' ? 'user' : 'assistant',
    text: it.text,
    provider: it.provider || undefined,
    kind: it.kind || undefined,
    ts: it.ts || Date.now(),
    activities: (it.activities ?? []).map((a) => ({
      id: a.id,
      kind: (a.kind as ChatActivity['kind']) || 'tool',
      name: a.name,
      arguments: a.arguments || undefined,
      result: a.result || undefined,
      error: a.error || undefined,
      status: (a.status as ChatActivity['status']) || 'done',
      startedAt: it.ts || Date.now(),
      durationMs: a.durationMs || undefined,
    })),
    attachments: (it.attachments ?? []).map((a) => ({
      id: a.id,
      name: a.name,
      type: a.type || '',
      size: a.size || 0,
      dataUrl: a.dataUrl || undefined,
      text: a.text || undefined,
    })),
  }))
}

function currentItems(): HistoryItem[] {
  return store.chat.messages
    .filter((m) => {
      if (m.streaming || m.error) return false
      const hasText = !!m.text.trim() && m.text !== '……'
      return hasText || (m.attachments?.length ?? 0) > 0
    })
    .map((m) => ({
      role: m.role,
      text: m.text,
      provider: m.provider ?? '',
      kind: m.kind ?? '',
      ts: m.ts ?? Date.now(),
      activities: (m.activities ?? [])
        .filter((a) => a.status !== 'running')
        .map((a) => ({
          id: a.id,
          kind: a.kind,
          name: a.name,
          arguments: a.arguments ?? '',
          result: a.result ?? '',
          error: a.error ?? '',
          status: a.status,
          durationMs: a.durationMs ?? 0,
        })),
      attachments: (m.attachments ?? []).map((a) => ({
        id: a.id,
        name: a.name,
        type: a.type,
        size: a.size,
        dataUrl: a.dataUrl ?? '',
        text: a.text ?? '',
      })),
    }))
}

/** 读取会话列表并载入当前会话（旧 history.json 会由 Go 端自动迁移）。 */
export async function loadHistory(): Promise<void> {
  try {
    const list = await SessionService.List()
    store.chat.sessions = list?.sessions ?? []
    if (list?.current) {
      applySession(await SessionService.Get(list.current))
      return
    }
    if (store.chat.sessions.length > 0) {
      await switchSession(store.chat.sessions[0].id)
      return
    }
    await newSession()
  } catch {
    /* ignore */
  }
}

/** 只刷新侧栏列表，不改动当前消息。 */
export async function refreshSessions(): Promise<void> {
  try {
    const list = await SessionService.List()
    store.chat.sessions = list?.sessions ?? []
    if (list?.current) store.chat.sessionId = list.current
  } catch {
    /* ignore */
  }
}

export async function newSession(title = t('history.newSession')): Promise<void> {
  try {
    const session = await SessionService.Create(title)
    store.chat.sessionId = session.id
    store.chat.messages = []
    await refreshSessions()
  } catch {
    /* ignore */
  }
}

export async function switchSession(id: string): Promise<void> {
  if (!id) return
  try {
    const session = await SessionService.Get(id)
    applySession(session)
    await SessionService.SetCurrent(id)
    await refreshSessions()
  } catch {
    /* ignore */
  }
}

export async function renameSession(id: string, title: string): Promise<void> {
  const clean = title.trim()
  if (!clean) return
  try {
    await SessionService.Rename(id, clean)
    await refreshSessions()
  } catch {
    /* ignore */
  }
}

export async function deleteSession(id: string): Promise<void> {
  try {
    await SessionService.Delete(id)
    const list = await SessionService.List()
    const sessions = list?.sessions ?? []
    store.chat.sessions = sessions
    if (id !== store.chat.sessionId) return
    if (list?.current) {
      applySession(await SessionService.Get(list.current))
      return
    }
    if (sessions.length > 0 && sessions[0]) {
      await switchSession(sessions[0].id)
      return
    }
    await newSession()
  } catch {
    /* ignore */
  }
}

/** 保存当前会话（空文本/错误/流式条目会跳过）。 */
export async function saveHistory(): Promise<void> {
  const items = currentItems()
  if (items.length === 0 && !store.chat.sessionId) return
  try {
    const id = await SessionService.Save(store.chat.sessionId, items)
    if (!store.chat.sessionId) store.chat.sessionId = id
    await refreshSessions()
  } catch {
    /* ignore */
  }
}

export async function clearHistory(): Promise<void> {
  try {
    await SessionService.ClearAll()
  } catch {
    /* ignore */
  }
  store.chat.messages = []
  store.chat.sessionId = ''
  store.chat.sessions = []
  await newSession()
}
