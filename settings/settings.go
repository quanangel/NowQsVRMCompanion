package settings

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"nowqsvrmcompanion/i18n"
)

// cfgMu 是共享 Config 的全局读写锁。所有对 Config 字段的读写、以及 Save 的序列化
// 都应持有它，避免跨服务数据竞争与 marshal 期间的撕裂读。
// 锁顺序约定：服务自身 mutex（外层）→ cfgMu（内层）；Save 只取 cfgMu 读锁。
// 写入方须在调用 Save 之前释放 cfgMu 写锁（Save 内部会取读锁，不可重入）。
var cfgMu sync.RWMutex

func Lock()    { cfgMu.Lock() }
func Unlock()  { cfgMu.Unlock() }
func RLock()   { cfgMu.RLock() }
func RUnlock() { cfgMu.RUnlock() }

type ProviderConfig struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // local | cloud
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"` // DPAPI 加密后的 base64
	Model   string `json:"model"`
}

// WindowConfig 记录单个窗口的位置、尺寸、开启状态与位置是否已记录（记录 177）。
// Open 不带 omitempty：缺字段的旧配置在 Load 时以 Default 为基底合并，主窗保持默认开启；
// 显式保存 open=false 时必须落盘，重启后才能保持隐藏。
// Positioned 用于区分「从未记录过位置」与「用户把窗口放在 (0,0)」，前者沿用默认居中。
type WindowConfig struct {
	X          int  `json:"x"`
	Y          int  `json:"y"`
	Width      int  `json:"width"`
	Height     int  `json:"height"`
	Open       bool `json:"open"`
	Positioned bool `json:"positioned,omitempty"`
}

// PluginWindowState 记录插件窗口（面板/子页面/设置窗）的几何、开启状态与重建所需元数据。
type PluginWindowState struct {
	WindowConfig
	PluginID   string `json:"pluginId,omitempty"`
	Title      string `json:"title,omitempty"`
	Page       string `json:"page,omitempty"`
	Kind       string `json:"kind,omitempty"`
	ID         string `json:"id,omitempty"`
	Chrome     *bool  `json:"chrome,omitempty"`
	Fullscreen bool   `json:"fullscreen,omitempty"`
}

// WindowsSettings 各独立面板与插件窗口的持久化状态（记录 177）。
type WindowsSettings struct {
	Settings       WindowConfig                 `json:"settings"`
	Plugins        WindowConfig                 `json:"plugins"`
	Skills         WindowConfig                 `json:"skills"`
	Translate      WindowConfig                 `json:"translate"`
	Palette        WindowConfig                 `json:"palette"`
	PluginPanels   map[string]PluginWindowState `json:"pluginPanels,omitempty"`
	PluginPages    map[string]PluginWindowState `json:"pluginPages,omitempty"`
	PluginSettings map[string]PluginWindowState `json:"pluginSettings,omitempty"`
}

type Config struct {
	Window     WindowConfig      `json:"window"`
	ChatWindow WindowConfig      `json:"chatWindow"` // 对话窗口几何与开启状态（零值=未保存过，用默认尺寸/居中）
	Windows    WindowsSettings   `json:"windows"`    // 其他面板与插件窗口状态（记录 177）
	ModelPath  string            `json:"modelPath"`
	View       ViewSettings      `json:"view"`
	Idle       IdleSettings      `json:"idle"`
	Shortcuts  ShortcutSettings  `json:"shortcuts"`
	UI         UISettings        `json:"ui"`
	Updates    UpdateSettings    `json:"updates"`
	Persona    PersonaSettings   `json:"persona"`
	Plugins    PluginSettings    `json:"plugins"`
	Skills     SkillSettings     `json:"skills"`
	WebSearch  WebSearchSettings `json:"webSearch"`
	Autostart  bool              `json:"autostart"`
	LLM        LLMSettings       `json:"llm"`
	Voice      VoiceSettings     `json:"voice"`
	Translate  TranslateSettings `json:"translate"`
}

// PersonaSettings 角色人设：昵称、性格描述与用户补充设定。
// 输出协议（emotion/motion 标签）由前端固定拼装，不开放编辑。
type PersonaSettings struct {
	Name        string `json:"name"`        // 昵称，默认「小伴」
	Personality string `json:"personality"` // 性格与说话风格描述
	Extra       string `json:"extra"`       // 补充设定（背景、口癖、边界等自由文本）
}

const (
	DefaultPersonaName        = "小伴"
	DefaultPersonaPersonality = "你性格温柔、好奇、略带俏皮，说话简短自然，像朋友聊天。"
)

func (p *PersonaSettings) Normalize() {
	p.Name = strings.TrimSpace(p.Name)
	p.Personality = strings.TrimSpace(p.Personality)
	p.Extra = strings.TrimSpace(p.Extra)
	if p.Name == "" {
		p.Name = DefaultPersonaName
	}
	if p.Personality == "" {
		p.Personality = DefaultPersonaPersonality
	}
	// 按 rune 截断，避免超长人设挤占上下文或切断多字节字符。
	if r := []rune(p.Name); len(r) > 20 {
		p.Name = string(r[:20])
	}
	if r := []rune(p.Personality); len(r) > 300 {
		p.Personality = string(r[:300])
	}
	if r := []rune(p.Extra); len(r) > 2000 {
		p.Extra = string(r[:2000])
	}
}

// 官方插件市场源（记录 179）：索引位于独立插件仓库的 market/index.json。
// 记录 201 起指向正式发布仓库 GitHub；旧开发仓库地址在 Load 时自动迁移。
const (
	OfficialMarketSourceID = "official"
	OfficialMarketURL      = "https://raw.githubusercontent.com/quanangel/NowQsVRMCompanionPlugin/main/market/index.json"
)

var legacyOfficialMarketURLs = map[string]bool{
	"http://git.nowqs.top/NowQs/vrm-companion-plugin/raw/branch/main/market/index.json":  true,
	"https://git.nowqs.top/NowQs/vrm-companion-plugin/raw/branch/main/market/index.json": true,
}

// MarketSource 插件市场源。URL 指向 schemaVersion=1 的市场索引；Name 为空时官方源按当前语言显示，
// 第三方源回退为 URL 主机名。
type MarketSource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

// DefaultMarketSources 返回默认市场源列表（仅官方源，启用）。
func DefaultMarketSources() []MarketSource {
	return []MarketSource{{ID: OfficialMarketSourceID, Name: "", URL: OfficialMarketURL, Enabled: true}}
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
	// ActionShortcuts 记录插件声明的动作快捷键（pluginID → actionID → 加速键）。
	// 键存在=用户覆盖（空串=解绑），不存在=用 manifest 声明的默认值。
	ActionShortcuts map[string]map[string]string `json:"actionShortcuts"`
	// MarketSources 插件市场源（记录 179）。nil=旧配置未写过，按默认官方源处理；
	// 显式 [] 表示用户删除了全部源，不再自动补回。
	MarketSources    []MarketSource `json:"marketSources"`
	AutoCheckUpdates bool           `json:"autoCheckUpdates"`
}

// MarketSourcesList 返回市场源副本；nil 视为默认官方源。
func (p *PluginSettings) MarketSourcesList() []MarketSource {
	if p.MarketSources == nil {
		return DefaultMarketSources()
	}
	out := make([]MarketSource, len(p.MarketSources))
	copy(out, p.MarketSources)
	return out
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

// ActionShortcut 返回动作快捷键的用户覆盖值；ok=false 表示未覆盖（用 manifest 默认）。
func (p *PluginSettings) ActionShortcut(pluginID, actionID string) (string, bool) {
	m := p.ActionShortcuts[pluginID]
	if m == nil {
		return "", false
	}
	v, ok := m[actionID]
	return strings.TrimSpace(v), ok
}

// SetActionShortcut 保存动作快捷键覆盖（空串=解绑，仍保留键以区别于默认值）。
func (p *PluginSettings) SetActionShortcut(pluginID, actionID, accelerator string) {
	if p.ActionShortcuts == nil {
		p.ActionShortcuts = map[string]map[string]string{}
	}
	m := p.ActionShortcuts[pluginID]
	if m == nil {
		m = map[string]string{}
		p.ActionShortcuts[pluginID] = m
	}
	m[actionID] = strings.TrimSpace(accelerator)
}

// SkillSettings 技能的启用状态与自动调用开关（默认全部启用，禁用项列入 Disabled）。
type SkillSettings struct {
	Disabled []string `json:"disabled"`
	AutoUse  bool     `json:"autoUse"` // 允许模型通过工具调用自动选择技能
	Seeded   []string `json:"seeded"`  // 已播种的内置技能，避免删除后反复恢复
}

// WebSearchSettings 控制原生的 Bing RSS 联网搜索工具。
type WebSearchSettings struct {
	Enabled bool `json:"enabled"`
}

func (s *SkillSettings) IsSeeded(id string) bool {
	for _, v := range s.Seeded {
		if v == id {
			return true
		}
	}
	return false
}

func (s *SkillSettings) SetSeeded(id string) {
	if s.IsSeeded(id) {
		return
	}
	s.Seeded = append(s.Seeded, id)
}

func (s *SkillSettings) IsDisabled(id string) bool {
	for _, v := range s.Disabled {
		if v == id {
			return true
		}
	}
	return false
}

func (s *SkillSettings) SetDisabled(id string, disabled bool) {
	out := make([]string, 0, len(s.Disabled)+1)
	for _, v := range s.Disabled {
		if v != id {
			out = append(out, v)
		}
	}
	if disabled {
		out = append(out, id)
	}
	s.Disabled = out
}

// UpdateSettings 主程序更新设置：默认开启自动检查（每 24 小时最多一次，无跳过版本）。
// AutoCheck 依赖 Load 时以 Default 为基底合并：旧配置缺该字段保持 true，显式 false 才关闭。
type UpdateSettings struct {
	AutoCheck       bool   `json:"autoCheck"`
	LastAutoCheckAt string `json:"lastAutoCheckAt,omitempty"` // RFC3339 UTC，上次检查尝试时间（自动/手动共用节流）
}

// UISettings 面板窗口行为。
type UISettings struct {
	OpenAtCursor    bool   `json:"openAtCursor"`    // 打开对话/翻译窗口时定位到鼠标位置
	ChatAlwaysOnTop bool   `json:"chatAlwaysOnTop"` // 对话窗口置顶（默认 false）
	MainAlwaysOnTop bool   `json:"mainAlwaysOnTop"` // 主窗口置顶（默认 false）
	ClickThrough    bool   `json:"clickThrough"`    // 主窗口鼠标穿透（默认 false；设置/快捷键/面板/托盘共用）
	Theme           string `json:"theme"`           // 插件面板/弹窗主题：light 白底玻璃 | dark 深色（默认 light）
	Language        string `json:"language"`        // 界面语言：auto 跟随系统 | zh 中文 | en 英文（默认 auto）
}

// Normalize 主题仅允许 light/dark，其余回退 light；语言仅允许 auto/zh/en，其余回退 auto。
func (u *UISettings) Normalize() {
	if u.Theme != "dark" && u.Theme != "light" {
		u.Theme = "light"
	}
	if u.Language != "zh" && u.Language != "en" {
		u.Language = "auto"
	}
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

// legacyConfigDirName 是 v0.49 项目改名前的配置目录名，仅用于旧数据迁移。
const legacyConfigDirName = "vrm-companion"

func ConfigDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "NowQsVRMCompanion")
}

// migrateLegacyDir 把旧 vrm-companion 目录整体迁到新名字（配置/会话/插件/技能/模型）。
// 新目录已存在则不动；重命名失败（如文件被占用）时退化为逐文件复制。
func migrateLegacyDir() {
	newDir := ConfigDir()
	if _, err := os.Stat(newDir); err == nil {
		return
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return
	}
	oldDir := filepath.Join(base, legacyConfigDirName)
	if info, err := os.Stat(oldDir); err != nil || !info.IsDir() {
		return
	}
	if err := os.Rename(oldDir, newDir); err == nil {
		return
	}
	_ = copyDir(oldDir, newDir)
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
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
			Open:   true, // 旧配置缺 open 字段时合并保留 true；主窗口默认显示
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
		UI:      UISettings{OpenAtCursor: true, ChatAlwaysOnTop: false, MainAlwaysOnTop: false, Theme: "light", Language: "auto"},
		Updates: UpdateSettings{AutoCheck: true},
		Persona: PersonaSettings{
			Name:        DefaultPersonaName,
			Personality: DefaultPersonaPersonality,
		},
		Plugins:   PluginSettings{MarketSources: DefaultMarketSources()},
		Skills:    SkillSettings{Disabled: []string{}, Seeded: []string{}},
		WebSearch: WebSearchSettings{Enabled: true},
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
	migrateLegacyDir()
	cfg := Default()
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, i18n.E("err.configRead", err)
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, i18n.E("err.configParse", err)
	}
	cfg.Voice.Normalize()
	cfg.View.Normalize()
	cfg.Idle.Normalize()
	cfg.Shortcuts.Normalize()
	cfg.Persona.Normalize()
	cfg.UI.Normalize()
	if cfg.Plugins.MarketSources == nil {
		cfg.Plugins.MarketSources = DefaultMarketSources()
	}
	for i := range cfg.Plugins.MarketSources {
		src := &cfg.Plugins.MarketSources[i]
		if src.ID == OfficialMarketSourceID && legacyOfficialMarketURLs[strings.TrimSpace(src.URL)] {
			src.URL = OfficialMarketURL
		}
	}
	return cfg, nil
}

func Save(cfg *Config) error {
	// marshal 期间持读锁，避免与其它 goroutine 的字段写入竞争。
	cfgMu.RLock()
	data, err := json.MarshalIndent(cfg, "", "  ")
	cfgMu.RUnlock()
	if err != nil {
		return err
	}
	dir := ConfigDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return i18n.E("err.configDir", err)
	}
	// 原子写：先写唯一临时文件再 rename，避免并发保存交错截断导致 config.json 损坏。
	tmp, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, ConfigPath()); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}
