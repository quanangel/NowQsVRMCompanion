import type { ParsedReply } from '../types'

const EMOTIONS = new Set(['happy', 'angry', 'sad', 'relaxed', 'surprised', 'neutral'])
export const BUILTIN_MOTIONS = new Set(['nod', 'shake', 'wave', 'cheer'])

const EMOTION_RE = /\[(?:emotion|e)\s*:\s*([a-zA-Z]+)\s*\]/gi
// 动作名允许自定义 .vrma 的文件名（含空格/中文），仍以 allowed 集合做白名单。
const MOTION_RE = /\[(?:motion|m)\s*:\s*([^\[\]]{1,48})\s*\]/gi

/**
 * 解析流式累积缓冲区中的情绪/动作标签（允许出现在任意位置，兼容模型把标签写到句中）。
 * extraMotions 用于接受 motions 目录中的自定义 .vrma 动作名。
 * 返回时已剥离标签的可见文本。
 */
export function parseStream(buffer: string, extraMotions?: Iterable<string>): ParsedReply {
  let text = buffer
  let emotion: string | undefined

  text = text.replace(EMOTION_RE, (_m, name: string) => {
    const n = name.toLowerCase()
    if (EMOTIONS.has(n)) emotion = n
    return ''
  })

  const allowed = new Set(BUILTIN_MOTIONS)
  if (extraMotions) {
    for (const name of extraMotions) {
      const n = name.toLowerCase().trim()
      if (n) allowed.add(n)
    }
  }

  const motions: string[] = []
  text = text.replace(MOTION_RE, (_m, name: string) => {
    const n = name.trim().toLowerCase()
    if (allowed.has(n)) motions.push(n)
    return ''
  })

  return { emotion, motions, text: text.replace(/\n{3,}/g, '\n\n').trimStart() }
}

export function stripTags(text: string): string {
  return parseStream(text).text
}
