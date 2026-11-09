export interface ChatMessageView {
  id: number
  role: 'user' | 'assistant'
  text: string
  streaming?: boolean
  provider?: string
  kind?: string
  error?: string
  ts?: number
}

export interface DeltaEvent {
  requestId: string
  provider: string
  kind: string
  content: string
  done: boolean
  error?: string
}

export interface ParsedReply {
  emotion?: string
  motions: string[]
  text: string
}
