// Package voice 汇集语音域（记录 158 结构重构批 2）：
// VoiceService（TTS：SAPI / OpenAI 兼容 / VOICEVOX，WAV 事件驱动口型）与
// AsrService（Windows SAPI 本地听写 + 云端 Whisper 方言识别）。
// 各平台命令构造（voice_proc_*.go）与解析（voice_parse.go）随包内聚；
// 进程启动/超时经 internal/platform。
package voice
