package main

import (
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"vrm-companion/llm"
	"vrm-companion/settings"
)

// LLMService 是暴露给前端的 LLM 网关入口（Bindings）。
type LLMService struct {
	gw *llm.Gateway
}

func (s *LLMService) Chat(req llm.ChatRequest) error {
	return s.gw.Chat(req)
}

func (s *LLMService) ListModels(providerID string) ([]llm.ModelInfo, error) {
	return s.gw.ListModels(providerID)
}

func (s *LLMService) GetState() llm.GatewayState {
	return s.gw.GetState()
}

func (s *LLMService) SetProvider(id string) error {
	return s.gw.SetProvider(id)
}

func (s *LLMService) SetChannel(kind string) error {
	return s.gw.SetChannel(kind)
}

func (s *LLMService) SetOfflineOnly(b bool) {
	s.gw.SetOfflineOnly(b)
}

func (s *LLMService) SaveProvider(pc settings.ProviderConfig) error {
	return s.gw.SaveProvider(pc)
}

// WindowService 管理桌面窗口行为。
type WindowService struct {
	app         *application.App
	win         *application.WebviewWindow
	settingsWin *application.WebviewWindow
}

func (s *WindowService) SetClickThrough(on bool) {
	if s.win != nil {
		s.win.SetIgnoreMouseEvents(on)
	}
}

func (s *WindowService) IsClickThrough() bool {
	if s.win == nil {
		return false
	}
	return s.win.IsIgnoreMouseEvents()
}

func (s *WindowService) Hide() {
	if s.win != nil {
		s.win.Hide()
	}
}

func (s *WindowService) Show() {
	if s.win != nil {
		s.win.Show()
	}
}

func (s *WindowService) ToggleVisible() {
	if s.win == nil {
		return
	}
	if s.win.IsVisible() {
		s.win.Hide()
	} else {
		s.win.Show()
	}
}

func (s *WindowService) SetPosition(x, y int) {
	if s.win != nil {
		s.win.SetPosition(x, y)
	}
}

func (s *WindowService) GetPosition() (int, int) {
	if s.win == nil {
		return 0, 0
	}
	return s.win.Position()
}

func (s *WindowService) Center() {
	if s.win != nil {
		s.win.Center()
	}
}

// ShowSettings 打开独立的设置窗口（不影响主窗口/角色位置）。
func (s *WindowService) ShowSettings() {
	if s.settingsWin == nil {
		return
	}
	s.settingsWin.Show()
	s.settingsWin.Focus()
}

func (s *WindowService) HideSettings() {
	if s.settingsWin != nil {
		s.settingsWin.Hide()
	}
}

func (s *WindowService) ToggleSettings() {
	if s.settingsWin == nil {
		return
	}
	if s.settingsWin.IsVisible() {
		s.settingsWin.Hide()
	} else {
		s.settingsWin.Show()
		s.settingsWin.Focus()
	}
}

// VoiceInfo 描述一个已安装的 SAPI 语音。
type VoiceInfo struct {
	Name    string `json:"name"`
	Culture string `json:"culture"`
	Gender  string `json:"gender"`
}

// VoiceService 使用 Windows SAPI 做本地 TTS（零依赖）。
type VoiceService struct {
	app          *application.App
	cfg          *settings.Config
	mu           sync.Mutex
	cmd          processHandle
	voices       []VoiceInfo
	voicesLoaded bool
}

type processHandle interface {
	Kill() error
	Wait() error
}

// ListVoices 枚举已安装语音（缓存，refresh=true 强制刷新）。
func (v *VoiceService) ListVoices(refresh bool) ([]VoiceInfo, error) {
	v.mu.Lock()
	if v.voicesLoaded && !refresh {
		cached := v.voices
		v.mu.Unlock()
		return cached, nil
	}
	v.mu.Unlock()

	out, err := listVoicesCmd().Output()
	if err != nil {
		return nil, fmt.Errorf("枚举语音失败: %w", err)
	}
	var list []VoiceInfo
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 3 {
			continue
		}
		list = append(list, VoiceInfo{
			Name:    strings.TrimSpace(parts[0]),
			Culture: strings.TrimSpace(parts[1]),
			Gender:  strings.TrimSpace(parts[2]),
		})
	}

	v.mu.Lock()
	v.voices = list
	v.voicesLoaded = true
	v.mu.Unlock()
	return list, nil
}

func (v *VoiceService) Speak(text string) error {
	if text == "" {
		return nil
	}
	vs := v.cfg.Voice
	vs.Normalize()
	log.Printf("[TTS] Speak provider=%s len=%d vol=%d", vs.Provider, len(text), vs.Volume)

	v.Stop()
	v.app.Event.Emit("voice:state", true)
	defer v.app.Event.Emit("voice:state", false)

	var err error
	switch vs.Provider {
	case "openai":
		err = v.speakOpenAI(text, vs)
	case "voicevox":
		err = v.speakVoicevox(text, vs)
	default:
		err = v.speakSAPI(text, vs)
	}
	if err != nil {
		log.Printf("[TTS] provider=%s failed: %v", vs.Provider, err)
	}
	return err
}

func (v *VoiceService) speakSAPI(text string, vs settings.VoiceSettings) error {
	handle, err := startProcess(sapiCommand(vs.Volume, vs.SAPI.VoiceName), text)
	if err != nil {
		return fmt.Errorf("启动 TTS 失败: %w", err)
	}
	return v.waitHandle(handle)
}

// waitHandle 登记当前播放进程并等待结束（等待期间可被 Stop 打断）。
func (v *VoiceService) waitHandle(handle processHandle) error {
	v.mu.Lock()
	v.cmd = handle
	v.mu.Unlock()
	waitErr := handle.Wait()
	v.mu.Lock()
	v.cmd = nil
	v.mu.Unlock()
	return waitErr
}

func (v *VoiceService) Stop() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.cmd != nil {
		_ = v.cmd.Kill()
		v.cmd = nil
	}
}
