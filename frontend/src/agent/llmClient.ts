import { Events } from '@wailsio/runtime'
import * as LLMService from '../../bindings/nowqsvrmcompanion/internal/agent/llmservice'
import type { ChatRequest, Message } from '../../bindings/nowqsvrmcompanion/llm/models'
import type { DeltaEvent } from '../types'
import type { ToolActivityEvent } from '../types'

export type { ChatRequest, Message }

/** 订阅 Go 网关推送的流式 token。传入 requestId 时只接收本请求的事件（避免跨窗口串流）。返回取消订阅函数。 */
export function subscribeDeltas(cb: (delta: DeltaEvent) => void, requestId?: string): () => void {
  return Events.On('llm:delta', (ev: any) => {
    const d = ev.data as DeltaEvent
    if (requestId && d.requestId !== requestId) return
    cb(d)
  })
}

/** 订阅工具/技能执行事件（开始、完成、失败）。传入 requestId 时只接收本请求的事件。 */
export function subscribeToolEvents(cb: (event: ToolActivityEvent) => void, requestId?: string): () => void {
  return Events.On('llm:tool', (ev: any) => {
    const e = ev.data as ToolActivityEvent
    if (requestId && e.requestId !== requestId) return
    cb(e)
  })
}

/** 发起对话；Promise 在流式输出结束后 resolve。requestId 用于流式事件归属过滤。 */
export async function chat(messages: Message[], model = '', requestId = ''): Promise<void> {
  const req: ChatRequest = { messages, model, requestId }
  await LLMService.Chat(req)
}
