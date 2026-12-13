import * as VoiceService from '../../bindings/nowqsvrmcompanion/internal/voice/voiceservice'

let speakingPromise: Promise<void> | null = null
let seq = 0

/** 使用 Windows SAPI 朗读文本（Go 侧执行，语音/音量取自配置）。 */
export async function speak(text: string): Promise<void> {
  const clean = text.trim()
  if (!clean) return
  const my = ++seq
  if (speakingPromise) {
    await VoiceService.Stop().catch(() => undefined)
  }
  speakingPromise = (async () => {
    try {
      await VoiceService.Speak(clean)
    } catch (err) {
      console.warn('TTS failed:', err)
      throw err
    } finally {
      if (my === seq) speakingPromise = null
    }
  })()
  return speakingPromise
}

export async function stopSpeaking(): Promise<void> {
  try {
    await VoiceService.Stop()
  } catch {
    /* ignore */
  }
}
