import * as AsrService from '../../bindings/nowqsvrmcompanion/internal/voice/asrservice'
import type { AsrRecognizer } from '../../bindings/nowqsvrmcompanion/internal/voice/models'

export type { AsrRecognizer }

let listening = false

export function isListening(): boolean {
  return listening
}

/** 录音识别（最长 seconds 秒）；返回识别文本，可能为空。 */
export async function listen(seconds = 15): Promise<string> {
  listening = true
  try {
    return (await AsrService.Listen(seconds)) ?? ''
  } finally {
    listening = false
  }
}

export async function stopListening(): Promise<void> {
  listening = false
  try {
    await AsrService.StopListening()
  } catch {
    /* ignore */
  }
}

export async function listRecognizers(refresh = false): Promise<AsrRecognizer[]> {
  try {
    return (await AsrService.ListRecognizers(refresh)) ?? []
  } catch {
    return []
  }
}