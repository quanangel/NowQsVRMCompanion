//go:build windows

package voice

import (
	"fmt"
	"math"
	"os/exec"
	"strings"
	"syscall"

	"nowqsvrmcompanion/internal/platform"
)

// localASRAvailable Windows 有 SAPI 听写，本地识别可用。
const localASRAvailable = true

// parseVoices 解析 PowerShell 枚举输出（name|culture|gender 行）。
func parseVoices(out []byte) []VoiceInfo { return parsePipeVoices(out) }

func psQuote(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func sapiSynthCmd(wavPath string, voiceName string, rate float64) *exec.Cmd {
	sapiRate := 0
	if rate > 0 {
		sapiRate = int(math.Round((rate - 1) * 10))
	}
	if sapiRate < -10 {
		sapiRate = -10
	}
	if sapiRate > 10 {
		sapiRate = 10
	}

	script := `Add-Type -AssemblyName System.Speech; ` +
		`$s = New-Object System.Speech.Synthesis.SpeechSynthesizer; ` +
		`$s.Volume = 100; ` +
		fmt.Sprintf(`$s.Rate = %d; `, sapiRate)
	if strings.TrimSpace(voiceName) != "" {
		script += fmt.Sprintf(`try { $s.SelectVoice('%s') } catch {}; `, psQuote(voiceName))
	}
	script += fmt.Sprintf(
		`$s.SetOutputToWaveFile('%s'); `+
			`$t = [Console]::In.ReadToEnd(); `+
			`if ($t) { $s.Speak($t) }; `+
			`$s.Dispose()`, psQuote(wavPath))
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: platform.CreateNoWindow}
	return cmd
}

func listVoicesCmd() *exec.Cmd {
	script := `Add-Type -AssemblyName System.Speech; ` +
		`$s = New-Object System.Speech.Synthesis.SpeechSynthesizer; ` +
		`$s.GetInstalledVoices() | Where-Object { $_.Enabled } | ForEach-Object { ` +
		`$_.VoiceInfo.Name + '|' + $_.VoiceInfo.Culture.Name + '|' + $_.VoiceInfo.Gender }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: platform.CreateNoWindow}
	return cmd
}

// asrRecognizersCmd 枚举已安装的语音识别引擎。
func asrRecognizersCmd() *exec.Cmd {
	script := `Add-Type -AssemblyName System.Speech; ` +
		`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`[System.Speech.Recognition.SpeechRecognitionEngine]::InstalledRecognizers() | ForEach-Object { ` +
		`$_.Name + '|' + $_.Culture + '|' + $_.Id }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: platform.CreateNoWindow}
	return cmd
}

// asrListenCmd 录音并做一次听写识别，识别文本写到 stdout（UTF-8）。
func asrListenCmd(recognizerID string, seconds int) *exec.Cmd {
	ctor := "New-Object System.Speech.Recognition.SpeechRecognitionEngine"
	if strings.TrimSpace(recognizerID) != "" {
		ctor += " '" + psQuote(recognizerID) + "'"
	}
	script := fmt.Sprintf(
		`Add-Type -AssemblyName System.Speech; `+
			`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; `+
			`$r = %s; `+
			`$r.LoadGrammar((New-Object System.Speech.Recognition.DictationGrammar)); `+
			`$r.SetInputToDefaultAudioDevice(); `+
			`try { $res = $r.Recognize([TimeSpan]::FromSeconds(%d)) } finally { $r.Dispose() }; `+
			`if ($res) { [Console]::Out.Write($res.Text) }`,
		ctor, seconds)
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: platform.CreateNoWindow}
	return cmd
}
