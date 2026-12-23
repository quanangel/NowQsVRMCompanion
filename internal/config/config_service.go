package config

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/appmeta"
	"nowqsvrmcompanion/internal/platform"
	"nowqsvrmcompanion/secrets"
	"nowqsvrmcompanion/settings"
)

// AppInfo 供设置「关于」页展示的只读应用与运行环境信息。
type AppInfo struct {
	Version      string `json:"version"`
	PluginAPI    string `json:"pluginApi"`
	Platform     string `json:"platform"`
	Arch         string `json:"arch"`
	GoVersion    string `json:"goVersion"`
	WailsVersion string `json:"wailsVersion"`
	ConfigDir    string `json:"configDir"`
	LogPath      string `json:"logPath"`
	PluginsDir   string `json:"pluginsDir"`
	ModelsDir    string `json:"modelsDir"`
	MotionsDir   string `json:"motionsDir"`
}

type AppConfigView struct {
	ModelPath string                     `json:"modelPath"`
	View      settings.ViewSettings      `json:"view"`
	Idle      settings.IdleSettings      `json:"idle"`
	Shortcuts settings.ShortcutSettings  `json:"shortcuts"`
	UI        settings.UISettings        `json:"ui"`
	Persona   settings.PersonaSettings   `json:"persona"`
	Voice     settings.VoiceSettings     `json:"voice"`
	Translate settings.TranslateSettings `json:"translate"`
}

// ConfigService 向前端暴露本地配置与资源访问。
type ConfigService struct {
	cfg              *settings.Config
	save             func()
	modelsDir        string
	motionsDir       string
	onLanguageChange func()
}

// SetLanguageChangeHook 登记生效语言变化回调（托盘重建/窗口标题/插件广播，main 注入）。
func (s *ConfigService) SetLanguageChangeHook(f func()) { s.onLanguageChange = f }

func NewConfigService(cfg *settings.Config, save func(), modelsDir, motionsDir string) *ConfigService {
	return &ConfigService{cfg: cfg, save: save, modelsDir: modelsDir, motionsDir: motionsDir}
}

func (s *ConfigService) GetView() AppConfigView {
	settings.RLock()
	voice := s.cfg.Voice
	if voice.OpenAI.APIKey != "" {
		voice.OpenAI.APIKey = "encrypted"
	}
	view := AppConfigView{
		ModelPath: s.cfg.ModelPath,
		View:      s.cfg.View,
		Idle:      s.cfg.Idle,
		Shortcuts: s.cfg.Shortcuts,
		UI:        s.cfg.UI,
		Persona:   s.cfg.Persona,
		Voice:     voice,
		Translate: s.cfg.Translate,
	}
	settings.RUnlock()
	return view
}

// EffectiveLanguage 返回实际生效的界面语言（zh/en）：auto 时按系统 UI 语言解析。
// 前端与插件宿主共用此解析结果，保证全栈语言一致。
func (s *ConfigService) EffectiveLanguage() string {
	settings.RLock()
	lang := s.cfg.UI.Language
	settings.RUnlock()
	return effectiveLang(lang)
}

// effectiveLang 把 auto/非法值归一为 zh/en（auto 按系统 UI 语言解析）。
func effectiveLang(lang string) string {
	if lang == "zh" || lang == "en" {
		return lang
	}
	return platform.SystemLanguage()
}

func (s *ConfigService) SaveUI(ui settings.UISettings) {
	ui.Normalize()
	settings.Lock()
	oldLang := effectiveLang(s.cfg.UI.Language)
	s.cfg.UI = ui
	settings.Unlock()
	s.save()
	if effectiveLang(ui.Language) != oldLang && s.onLanguageChange != nil {
		s.onLanguageChange()
	}
}

// SavePersona 保存角色人设（昵称/性格/补充设定），空值回退默认。
func (s *ConfigService) SavePersona(ps settings.PersonaSettings) {
	ps.Normalize()
	settings.Lock()
	s.cfg.Persona = ps
	settings.Unlock()
	s.save()
}

// IsAutostart 返回注册表启动项当前状态。
func (s *ConfigService) IsAutostart() bool {
	return platform.IsAutostartEnabled()
}

// SetAutostart 启用/禁用开机自启（HKCU Run）。
func (s *ConfigService) SetAutostart(on bool) error {
	if err := platform.SetAutostart(on); err != nil {
		return i18n.E("err.autostart", err)
	}
	settings.Lock()
	s.cfg.Autostart = on
	settings.Unlock()
	s.save()
	return nil
}

func (s *ConfigService) SaveView(vs settings.ViewSettings) {
	vs.Normalize()
	settings.Lock()
	s.cfg.View = vs
	settings.Unlock()
	s.save()
}

func (s *ConfigService) SaveIdle(is settings.IdleSettings) {
	is.Normalize()
	settings.Lock()
	s.cfg.Idle = is
	settings.Unlock()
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

// ListMotionModels 列出 motions 目录下所有 .vrma 动画文件。
func (s *ConfigService) ListMotionModels() ([]string, error) {
	entries, err := os.ReadDir(s.motionsDir)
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
		if strings.EqualFold(filepath.Ext(name), ".vrma") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// ReadMotionModel 以 base64 返回 .vrma 动画文件内容。
func (s *ConfigService) ReadMotionModel(name string) (string, error) {
	path, err := s.safeMotionPath(name)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

// OpenMotionsDir 打开动作目录（不存在时创建）。
func (s *ConfigService) OpenMotionsDir() error {
	if err := os.MkdirAll(s.motionsDir, 0o755); err != nil {
		return err
	}
	return platform.OpenPath(s.motionsDir)
}

// MotionsDir 返回动作文件目录，便于前端提示路径。
func (s *ConfigService) MotionsDir() string {
	return s.motionsDir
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
	settings.Lock()
	s.cfg.ModelPath = name
	settings.Unlock()
	s.save()
}

func (s *ConfigService) OpenModelsDir() error {
	if err := os.MkdirAll(s.modelsDir, 0o755); err != nil {
		return err
	}
	return platform.OpenPath(s.modelsDir)
}

func (s *ConfigService) ModelsDir() string {
	return s.modelsDir
}

// GetAppInfo 返回设置「关于」页所需的应用版本、运行环境与本地目录信息。
func (s *ConfigService) GetAppInfo() AppInfo {
	dir := settings.ConfigDir()
	wailsVersion := ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range bi.Deps {
			if dep.Path == "github.com/wailsapp/wails/v3" {
				wailsVersion = dep.Version
				break
			}
		}
	}
	if wailsVersion == "" {
		wailsVersion = "v3.0.0-beta.34"
	}
	return AppInfo{
		Version:      appmeta.Version,
		PluginAPI:    appmeta.PluginAPIVersion,
		Platform:     runtime.GOOS,
		Arch:         runtime.GOARCH,
		GoVersion:    runtime.Version(),
		WailsVersion: wailsVersion,
		ConfigDir:    dir,
		LogPath:      filepath.Join(dir, "app.log"),
		PluginsDir:   filepath.Join(dir, "plugins"),
		ModelsDir:    s.modelsDir,
		MotionsDir:   s.motionsDir,
	}
}

// OpenConfigDir 打开用户配置目录。
func (s *ConfigService) OpenConfigDir() error {
	dir := settings.ConfigDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return i18n.E("err.openFailed", err)
	}
	if err := platform.OpenPath(dir); err != nil {
		return i18n.E("err.openFailed", err)
	}
	return nil
}

// OpenPluginsDir 打开用户插件目录。
func (s *ConfigService) OpenPluginsDir() error {
	dir := filepath.Join(settings.ConfigDir(), "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return i18n.E("err.openFailed", err)
	}
	if err := platform.OpenPath(dir); err != nil {
		return i18n.E("err.openFailed", err)
	}
	return nil
}

// OpenLogFile 打开 app.log；日志尚未生成时退化为打开配置目录。
func (s *ConfigService) OpenLogFile() error {
	p := filepath.Join(settings.ConfigDir(), "app.log")
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		if err := platform.OpenFile(p); err != nil {
			return i18n.E("err.openFailed", err)
		}
		return nil
	}
	return s.OpenConfigDir()
}

// OpenURL 仅允许打开本项目的 GitHub 官方链接，避免前端被注入任意 URL。
func (s *ConfigService) OpenURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") {
		return i18n.E("err.openFailed", fmt.Errorf("unsupported url"))
	}
	p := strings.TrimSuffix(u.Path, "/")
	allowed := false
	for _, prefix := range []string{"/quanangel/NowQsVRMCompanion", "/quanangel/NowQsVRMCompanionPlugin"} {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			allowed = true
			break
		}
	}
	if !allowed {
		return i18n.E("err.openFailed", fmt.Errorf("unsupported url"))
	}
	if err := platform.OpenPath(u.String()); err != nil {
		return i18n.E("err.openFailed", err)
	}
	return nil
}

func (s *ConfigService) SaveVoice(vs settings.VoiceSettings) error {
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
		settings.RLock()
		vs.OpenAI.APIKey = s.cfg.Voice.OpenAI.APIKey
		settings.RUnlock()
	} else {
		enc, err := secrets.Encrypt(key)
		if err != nil {
			// 加密失败绝不能把明文 Key 落盘：直接返回错误，保留原配置。
			return i18n.E("err.encryptKey", err)
		}
		vs.OpenAI.APIKey = enc
	}

	settings.Lock()
	s.cfg.Voice = vs
	settings.Unlock()
	s.save()
	return nil
}

func (s *ConfigService) SaveTranslate(targetLang string, autoSpeak bool) {
	settings.Lock()
	s.cfg.Translate.TargetLang = targetLang
	s.cfg.Translate.AutoSpeak = autoSpeak
	settings.Unlock()
	s.save()
}

func (s *ConfigService) safeModelPath(name string) (string, error) {
	return safeAssetPath(s.modelsDir, name, ".vrm", "err.vrmOnly")
}

func (s *ConfigService) safeMotionPath(name string) (string, error) {
	return safeAssetPath(s.motionsDir, name, ".vrma", "err.vrmaOnly")
}

// safeAssetPath 清洗文件名并校验扩展名，避免目录穿越读取任意文件。
func safeAssetPath(dir, name, ext, extErrKey string) (string, error) {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." {
		return "", i18n.E("err.badModelName")
	}
	if !strings.EqualFold(filepath.Ext(base), ext) {
		return "", i18n.E(extErrKey)
	}
	return filepath.Join(dir, base), nil
}
