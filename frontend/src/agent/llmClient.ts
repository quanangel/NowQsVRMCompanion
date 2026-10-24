import { Events } from '@wailsio/runtime'
import * as LLMService from '../../bindings/vrm-companion/llmservice'
import type { ChatRequest, Message } from '../../bindings/vrm-companion/llm/models'
import type { DeltaEvent } from '../types'

export type { ChatRequest, Message }

/** 订阅 Go 网关推送的流式 token。返回取消订阅函数。 */
export function subscribeDeltas(cb: (delta: DeltaEvent) => void): () => void {
  return Events.On('llm:delta', (ev: any) => cb(ev.data as DeltaEvent))
}

/** 发起对话；Promise 在流式输出结束后 resolve。 */
export async function chat(messages: Message[], model = ''): Promise<void> {
  const req: ChatRequest = { messages, model }
  await LLMService.Chat(req)
}
