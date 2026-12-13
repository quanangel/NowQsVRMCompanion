import { store, pushMessage } from '../stores/app'
import { buildPersona } from './persona'
import { parseStream } from './protocol'
import { chat, subscribeDeltas, subscribeToolEvents } from './llmClient'
import { getStage } from '../three/current'
import { speak } from '../voice/tts'
import type { Message } from '../../bindings/nowqsvrmcompanion/llm/models'
import type { ChatActivity, ChatAttachment, ChatMessageView, ToolActivityEvent } from '../types'
import { Events } from '@wailsio/runtime'
import * as WindowService from '../../bindings/nowqsvrmcompanion/internal/window/windowservice'
import * as LLMService from '../../bindings/nowqsvrmcompanion/internal/agent/llmservice'
import * as PluginService from '../../bindings/nowqsvrmcompanion/internal/plugin/pluginservice'
import * as SkillService from '../../bindings/nowqsvrmcompanion/internal/skill/skillservice'
import * as WebSearchService from '../../bindings/nowqsvrmcompanion/internal/websearch/websearchservice'
import { saveHistory } from '../history'
import { t } from '../i18n'

const HISTORY_LIMIT = 20
// 历史总字符预算（约 8-12k tokens），配合 Ollama num_ctx=16384 留出人设/工具/当前消息余量。
const HISTORY_CHAR_BUDGET = 12000

// motions 目录文件 → VRMA 动作名（去扩展名、小写），供协议解析与系统提示词使用。
// 过滤空名/超长名/含标签括号的名字，避免系统提示词给出无法解析的动作。
function motionStems(): string[] {
  return store.motions
    .map((name) => name.replace(/\.vrma$/i, '').trim().toLowerCase())
    .filter((name) => name.length > 0 && name.length <= 48 && !name.includes('[') && !name.includes(']'))
}

let activeSkillPrompt = ''
let activeSkillName = ''

function applyToolEvent(msg: ChatMessageView, e: ToolActivityEvent) {
  if (!msg.activities) msg.activities = []
  const existing = msg.activities.find((a) => a.id === e.id)
  if (e.phase === 'start') {
    if (!existing) {
      msg.activities.push({
        id: e.id,
        kind: e.kind,
        name: e.name,
        arguments: e.arguments,
        status: 'running',
        startedAt: Date.now(),
      })
    }
    return
  }
  const item: ChatActivity =
    existing ??
    ({
      id: e.id,
      kind: e.kind,
      name: e.name,
      arguments: e.arguments,
      status: 'running',
      startedAt: Date.now(),
    } as ChatActivity)
  if (!existing) msg.activities.push(item)
  item.status = e.phase === 'error' ? 'error' : 'done'
  if (e.result) item.result = e.result
  if (e.error) item.error = e.error
  if (e.durationMs !== undefined) item.durationMs = e.durationMs
}

function flashSkill(name: string) {
  const hint = t('agent.skillLoaded', { name })
  store.hint = hint
  window.setTimeout(() => {
    if (store.hint === hint) store.hint = ''
  }, 3000)
}

function replyAssistant(text: string) {
  pushMessage({ role: 'assistant', text })
  void Events.Emit('ui:chat-reply', { text })
  void saveHistory()
}

async function showSkills(): Promise<void> {
  try {
    const list = (await SkillService.ListSkills()) ?? []
    if (list.length === 0) {
      replyAssistant(t('agent.noSkills'))
      return
    }
    const lines = list.map((s) => {
      const state = s.enabled ? '✅' : '⛔'
      const desc = s.description ? t('agent.descSep') + s.description : ''
      return `${state} /skill ${s.id} — ${s.name}${desc}`
    })
    const current = activeSkillName ? t('agent.currentSkill', { name: activeSkillName }) : ''
    replyAssistant(t('agent.skillsList', { lines: lines.join('\n'), current }))
  } catch (e) {
    replyAssistant(t('agent.skillsReadFailed', { err: e instanceof Error ? e.message : String(e) }))
  }
}

function toHistory(): Message[] {
  const imageByMessage = new Map<number, string[]>()
  let imageBudget = 4
  // 历史图片总字节预算：旧图每轮都会重发，超大 payload 易拖垮服务端运行器。
  let imageBytesBudget = 2 * 1024 * 1024
  for (let i = store.chat.messages.length - 1; i >= 0 && imageBudget > 0; i--) {
    const m = store.chat.messages[i]
    if (m.role !== 'user') continue
    const imgs = (m.attachments ?? []).filter((a) => a.dataUrl).map((a) => a.dataUrl as string)
    if (!imgs.length) continue
    const use: string[] = []
    for (const img of imgs) {
      if (imageBudget <= 0 || img.length > imageBytesBudget) break
      use.push(img)
      imageBudget--
      imageBytesBudget -= img.length
    }
    if (use.length) imageByMessage.set(m.id, use)
  }

  const out: Message[] = []
  // 从最新往回取，保留最近 HISTORY_LIMIT*2 条（跳过错误/流式中的消息），再恢复时间顺序。
  // 字符预算防止长会话（尤其含大段工具结果）撑爆模型上下文；超预算即停止纳入更旧消息。
  let budget = HISTORY_CHAR_BUDGET
  for (let i = store.chat.messages.length - 1; i >= 0; i--) {
    const m = store.chat.messages[i]
    if (m.error || m.streaming) continue
    let content = m.text
    const attachText = (m.attachments ?? [])
      .filter((a) => a.text)
      .map((a) => t('agent.attachText', { name: a.name }) + '\n' + a.text)
      .join('\n\n')
    if (attachText) content += (content ? '\n\n' : '') + attachText
    const imageNames = (m.attachments ?? []).filter((a) => a.dataUrl).map((a) => a.name)
    if (imageNames.length) content += (content ? '\n' : '') + t('agent.attachImageList', { names: imageNames.join(', ') })
    if (content.length > budget) {
      if (out.length > 0) break
      // 最新一条单独就超预算：按码点截断，避免切碎多字节字符。
      content = Array.from(content).slice(0, budget).join('') + t('agent.truncated')
    }
    budget -= content.length
    const images = imageByMessage.get(m.id)
    out.push(images && images.length > 0 ? { role: m.role, content, images } : { role: m.role, content })
    if (out.length >= HISTORY_LIMIT * 2) break
  }
  out.reverse()
  return out
}

function attachmentContext(attachments: ChatAttachment[]): string {
  const parts: string[] = []
  for (const a of attachments) {
    if (a.text) {
      parts.push(t('agent.attachFile', { name: a.name }) + '\n' + a.text)
    } else if (!a.dataUrl) {
      parts.push(t('agent.attachBinary', { name: a.name, type: a.type || t('agent.unknownType'), size: a.size }))
    }
  }
  return parts.join('\n\n')
}

export async function sendUserMessage(raw: string, opts?: { voice?: boolean }): Promise<void> {
  let text = raw.trim()
  const hasAttachments = store.chat.pendingAttachments.length > 0
  if ((!text && !hasAttachments) || store.ui.busy) return
  store.chat.draft = ''
  store.ui.busy = true // 立即上锁：/skill 加载等 await 期间双击 Enter 不得二次过闸（各早退路径负责解锁）

  if (text === '/skills' || text === '/skill') {
    await showSkills()
    store.ui.busy = false
    return
  }

  let skillPrompt = activeSkillPrompt
  let activatedSkill = ''
  if (text.startsWith('/skill ')) {
    const rest = text.slice(6).trim()
    const name = rest.split(/\s+/)[0] ?? ''
    if (!name) {
      await showSkills()
      store.ui.busy = false
      return
    }
    if (name === 'off' || name === 'clear' || name === '关闭') {
      activeSkillPrompt = ''
      activeSkillName = ''
      replyAssistant(t('agent.skillOff'))
      store.ui.busy = false
      return
    }
    const request = rest.slice(name.length).trim()
    try {
      activeSkillPrompt = await SkillService.GetSkillPrompt(name)
      activeSkillName = name
      skillPrompt = activeSkillPrompt
      activatedSkill = name
    } catch (e) {
      replyAssistant(t('agent.skillLoadFailed', { err: e instanceof Error ? e.message : String(e) }))
      store.ui.busy = false
      return
    }
    flashSkill(name)
    if (!request) {
      replyAssistant(t('agent.skillEnabled', { name }))
      store.ui.busy = false
      return
    }
    text = request
  }

  if (text === '/search' || text.startsWith('/search ')) {
    const query = text.slice(7).trim()
    if (!query) {
      replyAssistant(t('agent.searchUsage'))
      store.ui.busy = false
      return
    }
    try {
      const results = (await WebSearchService.Search(query, 5)) ?? []
      if (results.length === 0) {
        replyAssistant(t('agent.searchNone'))
        store.ui.busy = false
        return
      }
      const lines = results.map((r, i) => `${i + 1}. [${r.title}](${r.url})\n   ${r.snippet}`)
      replyAssistant(t('agent.searchHeader', { query }) + '\n\n' + lines.join('\n\n'))
    } catch (e) {
      replyAssistant(t('agent.searchFailed', { err: e instanceof Error ? e.message : String(e) }))
    }
    store.ui.busy = false
    return
  }

  if (text === '/tr' || text.startsWith('/tr ')) {
    const payload = text.slice(3).trim()
    if (payload) {
      try {
        await WindowService.RequestTranslate(payload)
      } catch {
        store.hint = t('agent.translateOpenFailed')
      }
    }
    store.ui.busy = false
    return
  }

  if (text.startsWith('/')) {
    const name = text.slice(1).split(/\s+/)[0] ?? ''
    const args = text.slice(1 + name.length).trim()
    const startedAt = Date.now()
    const activity: ChatActivity = {
      id: `manual-${startedAt}`,
      kind: 'plugin',
      name: `/${name}`,
      arguments: args,
      status: 'running',
      startedAt,
    }
    const msg = pushMessage({ role: 'assistant', text: '', streaming: true, activities: [activity] })
    store.ui.busy = true
    let ok = false
    try {
      const res = await PluginService.InvokeCommand(name, args)
      const out = (res?.text ?? '').trim() || t('agent.pluginNoOutput')
      msg.text = out
      activity.status = 'done'
      activity.result = out
      activity.durationMs = Date.now() - startedAt
      void Events.Emit('ui:chat-reply', { text: out })
      if (res?.speak || store.config.voice.ttsEnabled) {
        void speak(out).catch(() => undefined)
      }
      ok = true
    } catch (e) {
      const failure = e instanceof Error ? e.message : String(e)
      msg.text = t('toolbar.pluginFailed', { err: failure })
      msg.error = failure
      activity.status = 'error'
      activity.error = failure
      activity.durationMs = Date.now() - startedAt
      void Events.Emit('ui:chat-reply', { text: msg.text })
    } finally {
      msg.streaming = false
      store.ui.busy = false
      if (ok) void saveHistory()
    }
    return
  }

  const attachments = store.chat.pendingAttachments.slice()
  store.chat.pendingAttachments = []
  const history = toHistory()
  pushMessage({ role: 'user', text, attachments })
  const initialActivities: ChatActivity[] = []
  if (activatedSkill) {
    initialActivities.push({
      id: `skill-${Date.now()}`,
      kind: 'skill',
      name: activatedSkill,
      result: t('agent.skillActivityResult'),
      status: 'done',
      startedAt: Date.now(),
      durationMs: 0,
    })
  }
  const msg = pushMessage({ role: 'assistant', text: '', streaming: true, activities: initialActivities })

  store.ui.busy = true

  let outgoing = text
  const attachContext = attachmentContext(attachments)
  if (attachContext) outgoing = outgoing ? `${outgoing}\n\n${attachContext}` : attachContext
  const images = attachments.filter((a) => a.dataUrl).map((a) => a.dataUrl as string)
  if (!outgoing && images.length > 0) outgoing = t('agent.imageOnlyPrompt')
  try {
    const revised = await PluginService.BeforeSend(text)
    if (revised && revised.trim()) outgoing = revised
  } catch {
    /* 插件钩子失败不阻塞对话 */
  }

  const requestId = `chat-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
  let buffer = ''
  let appliedMotions = 0

  const off = subscribeDeltas((d) => {
    if (d.kind) {
      msg.kind = d.kind
      msg.provider = d.provider
    }
    if (d.content) {
      buffer += d.content
      const parsed = parseStream(buffer, motionStems())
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
  }, requestId)
  const offTool = subscribeToolEvents((e) => applyToolEvent(msg, e), requestId)

  try {
    const messages: Message[] = [
      { role: 'system', content: buildPersona(store.config.persona, motionStems()) },
    ]
    if (skillPrompt) messages.push({ role: 'system', content: skillPrompt })
    messages.push(...history)
    messages.push({ role: 'user', content: outgoing, images: images.length > 0 ? images : undefined })
    await chat(messages, '', requestId)
    // 流结束后向网关取回权威全文兜底，保证最终文本完整（事件仅作实时展示）
    const full = await LLMService.ReplyText(requestId)
    if (full && full !== buffer) {
      buffer = full
      const parsed = parseStream(buffer, motionStems())
      msg.text = parsed.text
      if (parsed.emotion) getStage()?.setEmotion(parsed.emotion)
      if (parsed.motions.length > appliedMotions) {
        for (const name of parsed.motions.slice(appliedMotions)) {
          getStage()?.playMotion(name)
        }
        appliedMotions = parsed.motions.length
      }
    }
  } catch (e) {
    msg.error = e instanceof Error ? e.message : String(e)
  } finally {
    off()
    offTool()
    store.ui.busy = false
    msg.streaming = false
    if (!msg.text.trim()) {
      msg.text = msg.error ? t('agent.connFailed') : '……'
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
