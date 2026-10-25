//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

func sapiCommand(volume int, voiceName string) *exec.Cmd {
	return exec.Command("sh", "-c", `echo "TTS is only supported on Windows"`)
}

func listVoicesCmd() *exec.Cmd {
	return exec.Command("sh", "-c", `true`)
}

func playWavCmd(path string) *exec.Cmd {
	return exec.Command("sh", "-c", `echo "WAV playback is only supported on Windows"`)
}

func startCmd(cmd *exec.Cmd) (processHandle, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &cmdHandle{cmd: cmd}, nil
}

func asrRecognizersCmd() *exec.Cmd {
	return exec.Command("sh", "-c", `true`)
}

func asrListenCmd(recognizerID string, seconds int) *exec.Cmd {
	return exec.Command("sh", "-c", `echo "ASR is only supported on Windows"`)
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
	cmd := exec.Command("xdg-open", path)
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", path)
	}
	return cmd.Start()
}
