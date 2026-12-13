// 人设 = 用户可编辑的身份描述 + 固定的输出协议。
// 协议部分（emotion/motion 标签与创作规则）不开放编辑，保证流式解析稳定。

import { t } from '../i18n'
import { BUILTIN_MOTIONS } from './protocol'

export interface PersonaConfig {
  name: string
  personality: string
  extra: string
}

export const DEFAULT_PERSONA: PersonaConfig = {
  name: '小伴',
  personality: '你性格温柔、好奇、略带俏皮，说话简短自然，像朋友聊天。',
  extra: '',
}

// buildPersona 按当前人设配置拼装系统提示词；空字段回退默认值。
// motions 为 motions 目录中的自定义动作名（不含扩展名），仅非内置名会追加到协议。
export function buildPersona(p?: Partial<PersonaConfig> | null, motions?: string[]): string {
  const name = (p?.name ?? '').trim() || DEFAULT_PERSONA.name
  const personality = (p?.personality ?? '').trim() || DEFAULT_PERSONA.personality
  const extra = (p?.extra ?? '').trim()
  let head = t('agent.head', { name, personality })
  if (extra) {
    head += `\n\n${t('agent.extraHead')}\n${extra}`
  }
  let protocol = t('agent.protocol')
  const custom = [...new Set((motions ?? []).map((m) => m.toLowerCase().trim()))]
    .filter((m) => m.length > 0 && m.length <= 48 && !m.includes('[') && !m.includes(']'))
    .filter((m) => !BUILTIN_MOTIONS.has(m))
    .slice(0, 8)
  if (custom.length > 0) {
    protocol += `\n\n${t('agent.customMotions', { list: custom.join('、') })}`
  }
  return `${head}\n\n${protocol}`
}