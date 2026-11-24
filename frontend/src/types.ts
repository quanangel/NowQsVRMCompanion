export interface ChatAttachment {
  id: string
  name: string
  type: string
  size: number
  dataUrl?: string
  text?: string
}

export interface ChatActivity {
  id: string
  kind: 'skill' | 'plugin' | 'tool' | 'web'
  name: string
  arguments?: string
  result?: string
  error?: string
  status: 'running' | 'done' | 'error'
  startedAt: number
  durationMs?: number
}

export interface ChatMessageView {
  id: number
  role: 'user' | 'assistant'
  text: string
  streaming?: boolean
  provider?: string
  kind?: string
  error?: string
  ts?: number
  activities?: ChatActivity[]
  attachments?: ChatAttachment[]
}

export interface ToolActivityEvent {
  id: string
  requestId?: string
  phase: 'start' | 'done' | 'error'
  kind: 'skill' | 'plugin' | 'tool' | 'web'
  name: string
  arguments?: string
  result?: string
  error?: string
  durationMs?: number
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
