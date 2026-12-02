//go:build !windows && !linux && !darwin

package main

import (
	"os/exec"
)

// 其余平台（如 *BSD）的保底桩：功能降级但不阻塞编译。

const localASRAvailable = false

func sapiSynthCmd(wavPath string, voiceName string, rate float64) *exec.Cmd {
	return exec.Command("sh", "-c", `echo "TTS is only supported on Windows/macOS/Linux"`)
}

func listVoicesCmd() *exec.Cmd {
	return exec.Command("sh", "-c", `true`)
}

func parseVoices(out []byte) []VoiceInfo { return parsePipeVoices(out) }

func asrRecognizersCmd() *exec.Cmd {
	return exec.Command("sh", "-c", `true`)
}

func asrListenCmd(recognizerID string, seconds int) *exec.Cmd {
	return exec.Command("sh", "-c", `echo "ASR is only supported on Windows"`)
}

func clipboardReadCmd() *exec.Cmd {
	return exec.Command("sh", "-c", `true`)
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
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &cmdHandle{cmd: cmd}, nil
}

func openPath(path string) error {
	return exec.Command("xdg-open", path).Start()
}

func openFile(path string) error {
	return exec.Command("xdg-open", path).Start()
}
