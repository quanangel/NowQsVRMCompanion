//go:build linux

package voice

import (
	"os/exec"
	"strconv"
)

// localASRAvailable Linux 无 SAPI 听写；本地识别不可用，云端 Whisper 不受影响。
const localASRAvailable = false

// sapiSynthCmd 沿用 Windows 时代的函数名，Linux 用 espeak-ng 实现（需自行安装）。
// -w 输出 WAV；文本从 stdin 读取；-s 语速单位为词/分钟。
func sapiSynthCmd(wavPath string, voiceName string, rate float64) *exec.Cmd {
	args := []string{"-w", wavPath}
	if voiceName != "" {
		args = append(args, "-v", voiceName)
	}
	wpm := int(rate * 175)
	if wpm < 80 {
		wpm = 80
	}
	if wpm > 450 {
		wpm = 450
	}
	args = append(args, "-s", strconv.Itoa(wpm))
	return exec.Command("espeak-ng", args...)
}

// listVoicesCmd 枚举 espeak-ng 语音（--voices），由 parseEspeakVoices 解析。
func listVoicesCmd() *exec.Cmd {
	return exec.Command("espeak-ng", "--voices")
}

func parseVoices(out []byte) []VoiceInfo { return parseEspeakVoices(out) }

// asrRecognizersCmd 无本地识别引擎：输出空列表。
func asrRecognizersCmd() *exec.Cmd {
	return exec.Command("true")
}

func asrListenCmd(recognizerID string, seconds int) *exec.Cmd {
	return exec.Command("sh", "-c", "echo 'local ASR is not available on Linux' >&2; exit 1")
}
