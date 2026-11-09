package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ProviderConfig struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // local | cloud
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"` // DPAPI 加密后的 base64
	Model   string `json:"model"`
}

type WindowConfig struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type Config struct {
	Window    WindowConfig      `json:"window"`
	ModelPath string            `json:"modelPath"`
	View      ViewSettings      `json:"view"`
	Idle      IdleSettings      `json:"idle"`
	Shortcuts ShortcutSettings  `json:"shortcuts"`
	UI        UISettings        `json:"ui"`
	Plugins   PluginSettings    `json:"plugins"`
	Autostart bool              `json:"autostart"`
	LLM       LLMSettings       `json:"llm"`
	Voice     VoiceSettings     `json:"voice"`
	Translate TranslateSettings `json:"translate"`
}

// PluginSettings 插件的启用状态与配置值（默认全部启用，禁用项列入 Disabled）。
type PluginSettings struct {
	Disabled     []string                     `json:"disabled"`
	Config       map[string]map[string]string `json:"config"`
	ToolsEnabled bool                         `json:"toolsEnabled"`
	// Toolbar 记录哪些插件允许显示在主界面按钮组（默认不显示）。
	Toolbar map[string]bool `json:"toolbar"`
	// Shortcuts 记录插件专属全局快捷键（空=不绑定）。
	Shortcuts map[string]string `json:"shortcuts"`
}

func (p *PluginSettings) IsDisabled(id string) bool {
	for _, v := range p.Disabled {
		if v == id {
			return true
		}
	}
	return false
}

func (p *PluginSettings) SetDisabled(id string, disabled bool) {
	out := make([]string, 0, len(p.Disabled)+1)
	for _, v := range p.Disabled {
		if v != id {
			out = append(out, v)
		}
	}
	if disabled {
		out = append(out, id)
	}
	p.Disabled = out
}

func (p *PluginSettings) Values(id string) map[string]string {
	if p.Config == nil {
		return nil
	}
	return p.Config[id]
}

func (p *PluginSettings) SetValues(id string, values map[string]string) {
	if p.Config == nil {
		p.Config = map[string]map[string]string{}
	}
	p.Config[id] = values
}

func (p *PluginSettings) ShowInToolbar(id string) bool {
	return p.Toolbar[id]
}

func (p *PluginSettings) SetShowInToolbar(id string, show bool) {
	if p.Toolbar == nil {
		p.Toolbar = map[string]bool{}
	}
	if show {
		p.Toolbar[id] = true
	} else {
		delete(p.Toolbar, id)
	}
}

func (p *PluginSettings) Shortcut(id string) string {
	return strings.TrimSpace(p.Shortcuts[id])
}

func (p *PluginSettings) SetShortcut(id, accelerator string) {
	if p.Shortcuts == nil {
		p.Shortcuts = map[string]string{}
	}
	accelerator = strings.TrimSpace(accelerator)
	if accelerator == "" {
		delete(p.Shortcuts, id)
		return
	}
	p.Shortcuts[id] = accelerator
}

// UISettings 面板窗口行为。
type UISettings struct {
	OpenAtCursor bool `json:"openAtCursor"` // 打开对话/翻译窗口时定位到鼠标位置
}

// ShortcutSettings 全局快捷键（空字符串=禁用该动作）。
type ShortcutSettings struct {
	Enabled            bool   `json:"enabled"`
	ToggleVisible      string `json:"toggleVisible"`
	OpenChat           string `json:"openChat"`
	OpenTranslate      string `json:"openTranslate"`
	OpenSettings       string `json:"openSettings"`
	ToggleClickThrough string `json:"toggleClickThrough"`
	VoiceInput         string `json:"voiceInput"`
	Palette            string `json:"palette"`
	TranslateClipboard string `json:"translateClipboard"`
}

func (s *ShortcutSettings) Normalize() {
	s.ToggleVisible = strings.TrimSpace(s.ToggleVisible)
	s.OpenChat = strings.TrimSpace(s.OpenChat)
	s.OpenTranslate = strings.TrimSpace(s.OpenTranslate)
	s.OpenSettings = strings.TrimSpace(s.OpenSettings)
	s.ToggleClickThrough = strings.TrimSpace(s.ToggleClickThrough)
	s.VoiceInput = strings.TrimSpace(s.VoiceInput)
	s.Palette = strings.TrimSpace(s.Palette)
	s.TranslateClipboard = strings.TrimSpace(s.TranslateClipboard)
}

// IdleSettings 控制长时间无操作时的打盹行为。
type IdleSettings struct {
	NapEnabled      bool `json:"napEnabled"`
	NapAfterMinutes int  `json:"napAfterMinutes"`
}

func (v *IdleSettings) Normalize() {
	if v.NapAfterMinutes <= 0 {
		v.NapAfterMinutes = 5
	}
	if v.NapAfterMinutes < 1 {
		v.NapAfterMinutes = 1
	}
	if v.NapAfterMinutes > 60 {
		v.NapAfterMinutes = 60
	}
}

// ViewSettings 控制模型的显示大小与观察角度。
type ViewSettings struct {
	Scale float64 `json:"scale"` // 相对自动全身取景的缩放，1=自动
	Yaw   float64 `json:"yaw"`   // 水平环绕角度（度）
	Pitch float64 `json:"pitch"` // 俯仰角度（度）
}

func (v *ViewSettings) Normalize() {
	if v.Scale <= 0 {
		v.Scale = 1
	}
	if v.Scale < 0.3 {
		v.Scale = 0.3
	}
	if v.Scale > 3 {
		v.Scale = 3
	}
	if v.Yaw < -180 {
		v.Yaw = -180
	}
	if v.Yaw > 180 {
		v.Yaw = 180
	}
	if v.Pitch < -89 {
		v.Pitch = -89
	}
	if v.Pitch > 89 {
		v.Pitch = 89
	}
}

type LLMSettings struct {
	ActiveProvider   string           `json:"activeProvider"`
	FallbackProvider string           `json:"fallbackProvider"`
	OfflineOnly      bool             `json:"offlineOnly"`
	Providers        []ProviderConfig `json:"providers"`
}

type VoiceSettings struct {
	TTSEnabled        bool          `json:"ttsEnabled"`
	Provider          string        `json:"provider"`          // sapi | openai | voicevox
	Volume            int           `json:"volume"`            // 0-100
	Rate              float64       `json:"rate"`              // 语速倍率 0.5-2.0
	ASRRecognizer     string        `json:"asrRecognizer"`     // SAPI 识别引擎 ID，空=默认
	ASRAutoSpeakReply bool          `json:"asrAutoSpeakReply"` // 语音输入触发的回复强制朗读
	ASRProvider       string        `json:"asrProvider"`       // sapi | openai
	ASRCloudProvider  string        `json:"asrCloudProvider"`  // 复用云端 provider ID
	ASRModel          string        `json:"asrModel"`          // whisper-1 / SenseVoiceSmall
	ASRLanguage       string        `json:"asrLanguage"`       // auto | zh | yue | en ...
	SAPI              SAPIVoice     `json:"sapi"`
	OpenAI            OpenAIVoice   `json:"openai"`
	Voicevox          VoicevoxVoice `json:"voicevox"`
}

type SAPIVoice struct {
	VoiceName string `json:"voiceName"` // 空=系统默认
}

type OpenAIVoice struct {
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"` // DPAPI 加密后的 base64
	Model   string `json:"model"`
	Voice   string `json:"voice"`
}

type VoicevoxVoice struct {
	URL       string `json:"url"`
	StyleID   int    `json:"styleId"`
	StyleName string `json:"styleName"`
}

// UnmarshalJSON 兼容旧版配置：旧的顶层 voiceName 字段迁移到 sapi.voiceName。
func (v *VoiceSettings) UnmarshalJSON(data []byte) error {
	type alias VoiceSettings
	aux := struct {
		*alias
		LegacyVoiceName string `json:"voiceName"`
	}{alias: (*alias)(v)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if v.SAPI.VoiceName == "" && aux.LegacyVoiceName != "" {
		v.SAPI.VoiceName = aux.LegacyVoiceName
	}
	return nil
}

func (v *VoiceSettings) Normalize() {
	if v.Provider == "" {
		v.Provider = "sapi"
	}
	if v.Rate <= 0 {
		v.Rate = 1
	}
	if v.Rate < 0.5 {
		v.Rate = 0.5
	}
	if v.Rate > 2 {
		v.Rate = 2
	}
	if v.OpenAI.BaseURL == "" {
		v.OpenAI.BaseURL = "https://api.openai.com"
	}
	if v.OpenAI.Model == "" {
		v.OpenAI.Model = "tts-1"
	}
	if v.OpenAI.Voice == "" {
		v.OpenAI.Voice = "alloy"
	}
	if v.Voicevox.URL == "" {
		v.Voicevox.URL = "http://127.0.0.1:50021"
	}
	if v.ASRProvider == "" {
		v.ASRProvider = "sapi"
	}
	if v.ASRCloudProvider == "" {
		v.ASRCloudProvider = "openai"
	}
	if v.ASRModel == "" {
		v.ASRModel = "whisper-1"
	}
	if v.ASRLanguage == "" {
		v.ASRLanguage = "auto"
	}
	if v.Volume < 0 {
		v.Volume = 0
	}
	if v.Volume > 100 {
		v.Volume = 100
	}
}

type TranslateSettings struct {
	TargetLang string `json:"targetLang"` // zh | en | ja ...
	AutoSpeak  bool   `json:"autoSpeak"`
}

func ConfigDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "vrm-companion")
}

func ConfigPath() string {
	return filepath.Join(ConfigDir(), "config.json")
}

func Default() *Config {
	return &Config{
		Window: WindowConfig{
			X:      0,
			Y:      0,
			Width:  400,
			Height: 640,
		},
		ModelPath: "",
		View: ViewSettings{
			Scale: 1,
			Yaw:   0,
			Pitch: 0,
		},
		Idle: IdleSettings{
			NapEnabled:      true,
			NapAfterMinutes: 5,
		},
		Shortcuts: ShortcutSettings{
			Enabled:            true,
			ToggleVisible:      "Ctrl+Alt+H",
			OpenChat:           "Ctrl+Alt+C",
			OpenTranslate:      "Ctrl+Alt+F",
			OpenSettings:       "Ctrl+Alt+S",
			ToggleClickThrough: "Ctrl+Alt+T",
			VoiceInput:         "Ctrl+Alt+V",
			Palette:            "Ctrl+Shift+Space",
			TranslateClipboard: "Ctrl+Alt+X",
		},
		UI: UISettings{OpenAtCursor: true},
		LLM: LLMSettings{
			ActiveProvider:   "ollama",
			FallbackProvider: "openai",
			OfflineOnly:      false,
			Providers: []ProviderConfig{
				{
					ID:      "ollama",
					Name:    "Ollama (本地)",
					Kind:    "local",
					BaseURL: "http://localhost:11434",
					Model:   "",
				},
				{
					ID:      "openai",
					Name:    "OpenAI 兼容 (云端)",
					Kind:    "cloud",
					BaseURL: "https://api.openai.com",
					APIKey:  "",
					Model:   "gpt-4o-mini",
				},
			},
		},
		Voice: VoiceSettings{
			TTSEnabled:        false,
			Provider:          "sapi",
			Volume:            80,
			Rate:              1,
			ASRAutoSpeakReply: true,
			ASRProvider:       "sapi",
			ASRCloudProvider:  "openai",
			ASRModel:          "whisper-1",
			ASRLanguage:       "auto",
			SAPI:              SAPIVoice{},
			OpenAI: OpenAIVoice{
				BaseURL: "https://api.openai.com",
				Model:   "tts-1",
				Voice:   "alloy",
			},
			Voicevox: VoicevoxVoice{
				URL:     "http://127.0.0.1:50021",
				StyleID: 0,
			},
		},
		Translate: TranslateSettings{
			TargetLang: "zh",
			AutoSpeak:  false,
		},
	}
}

func Load() (*Config, error) {
	cfg := Default()
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}
	cfg.Voice.Normalize()
	cfg.View.Normalize()
	cfg.Idle.Normalize()
	cfg.Shortcuts.Normalize()
	return cfg, nil
}

func Save(cfg *Config) error {
	if err := os.MkdirAll(ConfigDir(), 0o755); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ConfigPath(), data, 0o600)
}
