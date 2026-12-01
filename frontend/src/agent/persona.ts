// 人设 = 用户可编辑的身份描述 + 固定的输出协议。
// 协议部分（emotion/motion 标签与创作规则）不开放编辑，保证流式解析稳定。

import { t } from '../i18n'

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
export function buildPersona(p?: Partial<PersonaConfig> | null): string {
  const name = (p?.name ?? '').trim() || DEFAULT_PERSONA.name
  const personality = (p?.personality ?? '').trim() || DEFAULT_PERSONA.personality
  const extra = (p?.extra ?? '').trim()
  let head = t('agent.head', { name, personality })
  if (extra) {
    head += `\n\n${t('agent.extraHead')}\n${extra}`
  }
  return `${head}\n\n${t('agent.protocol')}`
}