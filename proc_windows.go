//go:build windows

package main

import (
	"fmt"
	"math"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"

	"nowqsvrmcompanion/i18n"
)

const createNoWindow = 0x08000000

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
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

func listVoicesCmd() *exec.Cmd {
	script := `Add-Type -AssemblyName System.Speech; ` +
		`$s = New-Object System.Speech.Synthesis.SpeechSynthesizer; ` +
		`$s.GetInstalledVoices() | Where-Object { $_.Enabled } | ForEach-Object { ` +
		`$_.VoiceInfo.Name + '|' + $_.VoiceInfo.Culture.Name + '|' + $_.VoiceInfo.Gender }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

// clipboardReadCmd 读取剪贴板文本（UTF-8 输出）。
func clipboardReadCmd() *exec.Cmd {
	script := `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; Get-Clipboard -Raw`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

// asrRecognizersCmd 枚举已安装的语音识别引擎。
func asrRecognizersCmd() *exec.Cmd {
	script := `Add-Type -AssemblyName System.Speech; ` +
		`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`[System.Speech.Recognition.SpeechRecognitionEngine]::InstalledRecognizers() | ForEach-Object { ` +
		`$_.Name + '|' + $_.Culture + '|' + $_.Id }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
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
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

type cmdHandle struct {
	cmd *exec.Cmd
}

func (h *cmdHandle) Wait() error { return h.cmd.Wait() }

func (h *cmdHandle) Kill() error {
	if h.cmd.Process != nil {
		return h.cmd.Process.Kill()
	}
	return nil
}

func startProcess(cmd *exec.Cmd, text string) (processHandle, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		_, _ = stdin.Write([]byte(text))
		_ = stdin.Close()
	}()
	return &cmdHandle{cmd: cmd}, nil
}

func openPath(path string) error {
	return shellOpen(path)
}

// openFile 用系统默认程序打开文件。
// 使用 ShellExecuteW 而非 cmd /c start：后者不会转义 cmd.exe 元字符，
// 形如 "a&calc.exe" 的合法文件名会被当作命令分隔符执行任意命令（命令注入）。
func openFile(path string) error {
	return shellOpen(path)
}

// shellOpen 通过 shell32.ShellExecuteW 以默认关联打开文件/目录，不经过 cmd.exe。
func shellOpen(path string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return i18n.E("err.openFailed", err)
	}
	return nil
}
