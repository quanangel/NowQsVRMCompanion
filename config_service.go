package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"vrm-companion/secrets"
	"vrm-companion/settings"
)

type AppConfigView struct {
	ModelPath string                     `json:"modelPath"`
	View      settings.ViewSettings      `json:"view"`
	Idle      settings.IdleSettings      `json:"idle"`
	Shortcuts settings.ShortcutSettings  `json:"shortcuts"`
	UI        settings.UISettings        `json:"ui"`
	Voice     settings.VoiceSettings     `json:"voice"`
	Translate settings.TranslateSettings `json:"translate"`
}

// ConfigService 向前端暴露本地配置与资源访问。
type ConfigService struct {
	cfg       *settings.Config
	save      func()
	modelsDir string
}

func NewConfigService(cfg *settings.Config, save func(), modelsDir string) *ConfigService {
	return &ConfigService{cfg: cfg, save: save, modelsDir: modelsDir}
}

func (s *ConfigService) GetView() AppConfigView {
	voice := s.cfg.Voice
	if voice.OpenAI.APIKey != "" {
		voice.OpenAI.APIKey = "encrypted"
	}
	return AppConfigView{
		ModelPath: s.cfg.ModelPath,
		View:      s.cfg.View,
		Idle:      s.cfg.Idle,
		Shortcuts: s.cfg.Shortcuts,
		UI:        s.cfg.UI,
		Voice:     voice,
		Translate: s.cfg.Translate,
	}
}

func (s *ConfigService) SaveUI(ui settings.UISettings) {
	s.cfg.UI = ui
	s.save()
}

// IsAutostart 返回注册表启动项当前状态。
func (s *ConfigService) IsAutostart() bool {
	return isAutostartEnabled()
}

// SetAutostart 启用/禁用开机自启（HKCU Run）。
func (s *ConfigService) SetAutostart(on bool) error {
	if err := setAutostart(on); err != nil {
		return fmt.Errorf("设置开机自启失败: %w", err)
	}
	s.cfg.Autostart = on
	s.save()
	return nil
}

func (s *ConfigService) SaveView(vs settings.ViewSettings) {
	vs.Normalize()
	s.cfg.View = vs
	s.save()
}

func (s *ConfigService) SaveIdle(is settings.IdleSettings) {
	is.Normalize()
	s.cfg.Idle = is
	s.save()
}

// ListAvatarModels 列出 models 目录下所有 .vrm 文件。
func (s *ConfigService) ListAvatarModels() ([]string, error) {
	entries, err := os.ReadDir(s.modelsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.EqualFold(filepath.Ext(name), ".vrm") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// ReadAvatarModel 以 base64 返回模型文件内容。
func (s *ConfigService) ReadAvatarModel(name string) (string, error) {
	path, err := s.safeModelPath(name)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

func (s *ConfigService) SaveSelectedModel(name string) {
	s.cfg.ModelPath = name
	s.save()
}

func (s *ConfigService) OpenModelsDir() error {
	if err := os.MkdirAll(s.modelsDir, 0o755); err != nil {
		return err
	}
	return openPath(s.modelsDir)
}

func (s *ConfigService) ModelsDir() string {
	return s.modelsDir
}

func (s *ConfigService) SaveVoice(vs settings.VoiceSettings) {
	vs.Normalize()
	vs.SAPI.VoiceName = strings.TrimSpace(vs.SAPI.VoiceName)
	vs.ASRRecognizer = strings.TrimSpace(vs.ASRRecognizer)
	vs.OpenAI.BaseURL = strings.TrimSpace(vs.OpenAI.BaseURL)
	vs.OpenAI.Model = strings.TrimSpace(vs.OpenAI.Model)
	vs.OpenAI.Voice = strings.TrimSpace(vs.OpenAI.Voice)
	vs.Voicevox.URL = strings.TrimSpace(vs.Voicevox.URL)
	vs.Voicevox.StyleName = strings.TrimSpace(vs.Voicevox.StyleName)

	key := strings.TrimSpace(vs.OpenAI.APIKey)
	if key == "" || key == "encrypted" {
		vs.OpenAI.APIKey = s.cfg.Voice.OpenAI.APIKey
	} else if enc, err := secrets.Encrypt(key); err == nil {
		vs.OpenAI.APIKey = enc
	}

	s.cfg.Voice = vs
	s.save()
}

func (s *ConfigService) SaveTranslate(targetLang string, autoSpeak bool) {
	s.cfg.Translate.TargetLang = targetLang
	s.cfg.Translate.AutoSpeak = autoSpeak
	s.save()
}

func (s *ConfigService) safeModelPath(name string) (string, error) {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." {
		return "", fmt.Errorf("非法模型文件名")
	}
	if !strings.EqualFold(filepath.Ext(base), ".vrm") {
		return "", fmt.Errorf("仅支持 .vrm 文件")
	}
	return filepath.Join(s.modelsDir, base), nil
}
