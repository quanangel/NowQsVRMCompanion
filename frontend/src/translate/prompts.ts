import { t } from '../i18n'

export function buildTranslatePrompt(targetLabel: string): string {
  return t('translate.prompt', { lang: targetLabel })
}
