import type { ParsedReply } from '../types'

const EMOTIONS = new Set(['happy', 'angry', 'sad', 'relaxed', 'surprised', 'neutral'])
const MOTIONS = new Set(['nod', 'shake', 'wave'])

const EMOTION_RE = /^\s*\[(?:emotion|e)\s*:\s*([a-zA-Z]+)\s*\]\s*/i
const MOTION_RE = /\[(?:motion|m)\s*:\s*([a-zA-Z]+)\s*\]/gi

/**
 * 解析流式累积缓冲区中的前缀标签协议：
 *   [emotion:happy][motion:wave]你好
 * 返回时已剥离标签的可见文本。
 */
export function parseStream(buffer: string): ParsedReply {
  let text = buffer
  let emotion: string | undefined

  const em = EMOTION_RE.exec(text)
  if (em) {
    const name = em[1].toLowerCase()
    if (EMOTIONS.has(name)) emotion = name
    text = text.slice(em[0].length)
  }

  const motions: string[] = []
  text = text.replace(MOTION_RE, (_m, name: string) => {
    const n = name.toLowerCase()
    if (MOTIONS.has(n)) motions.push(n)
    return ''
  })

  return { emotion, motions, text: text.trimStart() }
}

export function stripTags(text: string): string {
  return parseStream(text).text
}
