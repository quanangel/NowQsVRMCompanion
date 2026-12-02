//go:build darwin

package main

import (
	"os/exec"
	"strconv"
)

// localASRAvailable macOS 无 SAPI 听写；本地识别不可用，云端 Whisper 不受影响。
const localASRAvailable = false

// sapiSynthCmd 沿用 Windows 时代的函数名，macOS 用系统自带 say 实现。
// --data-format=LEI16@22050 让 say 输出 WAV（默认 AIFF）；文本从 stdin 读取。
func sapiSynthCmd(wavPath string, voiceName string, rate float64) *exec.Cmd {
	args := []string{"-o", wavPath, "--data-format=LEI16@22050"}
	if voiceName != "" {
		args = append(args, "-v", voiceName)
	}
	wpm := int(rate * 190)
	if wpm < 60 {
		wpm = 60
	}
	if wpm > 400 {
		wpm = 400
	}
	args = append(args, "-r", strconv.Itoa(wpm))
	return exec.Command("say", args...)
}

// listVoicesCmd 枚举 say 语音（`say -v ?`），由 parseSayVoices 解析。
func listVoicesCmd() *exec.Cmd {
	return exec.Command("say", "-v", "?")
}

func parseVoices(out []byte) []VoiceInfo { return parseSayVoices(out) }

// asrRecognizersCmd 无本地识别引擎：输出空列表。
func asrRecognizersCmd() *exec.Cmd {
	return exec.Command("true")
}

func asrListenCmd(recognizerID string, seconds int) *exec.Cmd {
	return exec.Command("sh", "-c", "echo 'local ASR is not available on macOS' >&2; exit 1")
}

// clipboardReadCmd 读取剪贴板文本（UTF-8 输出）。
func clipboardReadCmd() *exec.Cmd {
	return exec.Command("pbpaste")
}
