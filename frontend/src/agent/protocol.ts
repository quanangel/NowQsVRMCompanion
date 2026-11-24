import type { ParsedReply } from '../types'

const EMOTIONS = new Set(['happy', 'angry', 'sad', 'relaxed', 'surprised', 'neutral'])
const MOTIONS = new Set(['nod', 'shake', 'wave'])

const EMOTION_RE = /\[(?:emotion|e)\s*:\s*([a-zA-Z]+)\s*\]/gi
const MOTION_RE = /\[(?:motion|m)\s*:\s*([a-zA-Z]+)\s*\]/gi

/**
 * 解析流式累积缓冲区中的情绪/动作标签（允许出现在任意位置，兼容模型把标签写到句中）。
 * 返回时已剥离标签的可见文本。
 */
export function parseStream(buffer: string): ParsedReply {
  let text = buffer
  let emotion: string | undefined

  text = text.replace(EMOTION_RE, (_m, name: string) => {
    const n = name.toLowerCase()
    if (EMOTIONS.has(n)) emotion = n
    return ''
  })

  const motions: string[] = []
  text = text.replace(MOTION_RE, (_m, name: string) => {
    const n = name.toLowerCase()
    if (MOTIONS.has(n)) motions.push(n)
    return ''
  })

  return { emotion, motions, text: text.replace(/\n{3,}/g, '\n\n').trimStart() }
}

export function stripTags(text: string): string {
  return parseStream(text).text
}
