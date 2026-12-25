// Package updater 实现主程序更新：检查 GitHub Release 的 latest.json、下载校验资产、
// 退出后由辅助模式替换程序并重启。只替换程序本身，不触碰配置/插件/模型等用户数据。
package updater

import (
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/appmeta"
	"nowqsvrmcompanion/internal/updatemeta"
	"nowqsvrmcompanion/settings"
)

const (
	StatusIdle        = "idle"
	StatusChecking    = "checking"
	StatusUpToDate    = "up_to_date"
	StatusAvailable   = "available"
	StatusDownloading = "downloading"
	StatusVerifying   = "verifying"
	StatusStaged      = "staged"
	StatusApplying    = "applying"
	StatusError       = "error"

	autoCheckInterval = 24 * time.Hour
	manifestMaxBytes  = 1 << 20
	manifestTimeout   = 20 * time.Second
	downloadTimeout   = 15 * time.Minute
	userAgentPrefix   = "NowQsVRMCompanion/"
	updateStateEvent  = "update:state"
	updatesDirName    = "updates"
)

// State 是设置「关于 → 软件更新」展示的完整状态快照，也是 update:state 事件载荷。
type State struct {
	Status          string  `json:"status"`
	CurrentVersion  string  `json:"currentVersion"`
	LatestVersion   string  `json:"latestVersion"`
	CheckedAt       string  `json:"checkedAt"`
	PublishedAt     string  `json:"publishedAt"`
	PageURL         string  `json:"pageUrl"`
	NotesZh         string  `json:"notesZh"`
	NotesEn         string  `json:"notesEn"`
	AssetKind       string  `json:"assetKind"`
	AssetName       string  `json:"assetName"`
	AssetSize       int64   `json:"assetSize"`
	AssetSHA256     string  `json:"assetSha256"`
	AutoInstall     bool    `json:"autoInstall"`
	ManualOnly      bool    `json:"manualOnly"`
	DownloadedBytes int64   `json:"downloadedBytes"`
	Progress        float64 `json:"progress"`
	InstallCommand  string  `json:"installCommand"`
	DownloadDir     string  `json:"downloadDir"`
	Error           string  `json:"error"`
	AutoCheck       bool    `json:"autoCheck"`
	LastCheckAt     string  `json:"lastCheckAt"`
	Platform        string  `json:"platform"`
	Arch            string  `json:"arch"`
}

// Options 允许测试注入时钟、清单地址、HTTP 客户端与平台行为；生产由 NewService 填默认值。
type Options struct {
	Config        *settings.Config
	Save          func()
	ConfigDir     string
	ManifestURL   string
	AllowLoopback bool
	Target        Target
	HTTPClient    *http.Client
	Now           func() time.Time
	CanWriteDir   func(string) bool
	Emit          func(name string, data any)
	Quit          func()
	startApply    func(planPath string) error
}

// Service 是 Wails 绑定的主程序更新服务。
type Service struct {
	cfg           *settings.Config
	save          func()
	configDir     string
	manifestURL   string
	allowLoopback bool
	target        Target
	now           func() time.Time
	canWriteDir   func(string) bool
	emit          func(name string, data any)
	quit          func()
	startApply    func(planPath string) error
	manifestHTTP  *http.Client
	downloadHTTP  *http.Client

	opMu sync.Mutex // 串行化检查/下载/安装操作
	mu   sync.Mutex
	st   State
	// 以下字段在 opMu 下写入、mu 下读取（状态快照/安装前校验）。
	manifest   *updatemeta.Manifest
	asset      *updatemeta.Asset
	plan       targetPlan
	stagedPath string
}

// NewService 创建使用官方 GitHub Release 更新源的生产服务。
func NewService(cfg *settings.Config, save func()) *Service {
	return NewServiceWithOptions(Options{Config: cfg, Save: save})
}

// NewServiceWithOptions 创建可注入依赖的服务（测试/内部使用）。
func NewServiceWithOptions(opts Options) *Service {
	s := &Service{
		cfg:           opts.Config,
		save:          opts.Save,
		configDir:     opts.ConfigDir,
		manifestURL:   opts.ManifestURL,
		allowLoopback: opts.AllowLoopback,
		target:        opts.Target,
		now:           opts.Now,
		canWriteDir:   opts.CanWriteDir,
		emit:          opts.Emit,
		quit:          opts.Quit,
		startApply:    opts.startApply,
	}
	if s.configDir == "" {
		s.configDir = settings.ConfigDir()
	}
	if s.manifestURL == "" {
		s.manifestURL = updatemeta.OfficialManifestURL
	}
	if s.target.OS == "" && s.target.Executable == "" {
		s.target = DetectTarget()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.canWriteDir == nil {
		s.canWriteDir = canWriteDir
	}
	if s.quit == nil {
		s.quit = func() {}
	}
	if s.save == nil {
		s.save = func() {}
	}
	if opts.HTTPClient != nil {
		s.manifestHTTP = opts.HTTPClient
		s.downloadHTTP = opts.HTTPClient
	} else {
		s.manifestHTTP = &http.Client{Timeout: manifestTimeout}
		s.downloadHTTP = &http.Client{Timeout: downloadTimeout}
	}
	s.st = State{
		Status:         StatusIdle,
		CurrentVersion: appmeta.Version,
		AutoCheck:      s.autoCheckEnabled(),
		Platform:       s.target.OS,
		Arch:           s.target.Arch,
	}
	return s
}

// Attach 注入 Wails 事件发送与退出回调（main 在 application.New 之后调用）。
func Attach(s *Service, emit func(name string, data any), quit func()) {
	if emit != nil {
		s.emit = emit
	}
	if quit != nil {
		s.quit = quit
	}
}

func (s *Service) autoCheckEnabled() bool {
	if s.cfg == nil {
		return true
	}
	settings.RLock()
	on := s.cfg.Updates.AutoCheck
	settings.RUnlock()
	return on
}

func (s *Service) lastCheckAt() string {
	if s.cfg == nil {
		return ""
	}
	settings.RLock()
	ts := s.cfg.Updates.LastAutoCheckAt
	settings.RUnlock()
	return ts
}

func (s *Service) recordCheckAttempt(ts string) {
	if s.cfg == nil {
		return
	}
	settings.Lock()
	s.cfg.Updates.LastAutoCheckAt = ts
	settings.Unlock()
	s.save()
}

func (s *Service) snapshot() State {
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	st.AutoCheck = s.autoCheckEnabled()
	return st
}

func (s *Service) updateState(fn func(*State)) State {
	s.mu.Lock()
	fn(&s.st)
	st := s.st
	emit := s.emit
	s.mu.Unlock()
	if emit != nil {
		emit(updateStateEvent, st)
	}
	return st
}

// GetUpdateState 返回当前状态快照（读取前刷新自动检查开关）。
func (s *Service) GetUpdateState() State {
	return s.snapshot()
}

// SetAutoCheck 保存自动检查开关。
func (s *Service) SetAutoCheck(enabled bool) error {
	if s.cfg == nil {
		return nil
	}
	settings.Lock()
	s.cfg.Updates.AutoCheck = enabled
	settings.Unlock()
	s.save()
	s.updateState(func(st *State) { st.AutoCheck = enabled })
	return nil
}

// CheckUpdate 手动检查更新（force=true 始终发起请求；force=false 遵守 24 小时自动节流）。
// 手动检查失败会写入 State.Error 并返回；自动检查失败只记录日志、不打扰界面。
func (s *Service) CheckUpdate(force bool) State {
	return s.check(force, true)
}

// AutoCheck 供启动后调用：未开启或 24 小时内已检查则直接返回；失败静默。
func (s *Service) AutoCheck() {
	_ = s.check(false, false)
}

func (s *Service) check(force bool, manual bool) State {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	cur := s.snapshot()
	if cur.Status == StatusDownloading || cur.Status == StatusVerifying || cur.Status == StatusApplying {
		return cur
	}
	if !force {
		if !s.autoCheckEnabled() {
			return cur
		}
		if !s.autoCheckDue() {
			return cur
		}
	}
	prev := cur
	now := s.now().UTC()
	ts := now.Format(time.RFC3339)
	s.recordCheckAttempt(ts)

	if manual {
		s.updateState(func(st *State) {
			st.Status = StatusChecking
			st.Error = ""
			st.LastCheckAt = ts
			st.CurrentVersion = appmeta.Version
		})
	}
	m, err := s.fetchManifest()
	if err != nil {
		if manual {
			s.updateState(func(st *State) {
				st.Status = StatusError
				st.Error = err.Error()
				st.LastCheckAt = ts
			})
			return s.snapshot()
		}
		log.Printf("[updater] automatic check failed: %v", err)
		return s.snapshot()
	}
	cmp, err := updatemeta.CompareVersions(appmeta.Version, m.Version)
	if err != nil {
		if manual {
			e := i18n.E("err.updateManifestInvalid", err)
			s.updateState(func(st *State) {
				st.Status = StatusError
				st.Error = e.Error()
				st.LastCheckAt = ts
			})
			return s.snapshot()
		}
		log.Printf("[updater] automatic check invalid version: %v", err)
		return s.snapshot()
	}
	checkedAt := now.Format(time.RFC3339)
	if cmp >= 0 {
		s.mu.Lock()
		s.manifest = m
		s.asset = nil
		s.plan = targetPlan{}
		s.stagedPath = ""
		s.mu.Unlock()
		s.updateState(func(st *State) {
			st.Status = StatusUpToDate
			st.Error = ""
			st.LatestVersion = m.Version
			st.CheckedAt = checkedAt
			st.LastCheckAt = ts
			st.PublishedAt = m.PublishedAt
			st.PageURL = m.PageURL
			st.NotesZh = ""
			st.NotesEn = ""
			st.AssetKind = ""
			st.AssetName = ""
			st.AssetSize = 0
			st.AssetSHA256 = ""
			st.AutoInstall = false
			st.ManualOnly = false
			st.DownloadedBytes = 0
			st.Progress = 0
			st.InstallCommand = ""
			st.DownloadDir = ""
		})
		return s.snapshot()
	}

	plan := planForTarget(s.target, s.canWriteDir)
	if m.MinAppVersion != "" {
		if c, err := updatemeta.CompareVersions(appmeta.Version, m.MinAppVersion); err == nil && c < 0 {
			plan = targetPlan{} // 版本过旧：只引导到发布页手动下载
		}
	}
	asset := selectAsset(m, s.target, plan.AssetKind)
	autoInstall := asset != nil && plan.AutoInstall
	downloadDir := ""
	if asset != nil {
		downloadDir = filepath.Join(s.configDir, updatesDirName, m.Version)
	}
	s.mu.Lock()
	s.manifest = m
	s.asset = asset
	s.plan = plan
	s.stagedPath = ""
	s.mu.Unlock()
	s.updateState(func(st *State) {
		st.Status = StatusAvailable
		st.Error = ""
		st.LatestVersion = m.Version
		st.CheckedAt = checkedAt
		st.LastCheckAt = ts
		st.PublishedAt = m.PublishedAt
		st.PageURL = m.PageURL
		st.NotesZh = m.Notes.Zh
		st.NotesEn = m.Notes.En
		st.AssetKind = ""
		st.AssetName = ""
		st.AssetSize = 0
		st.AssetSHA256 = ""
		st.AutoInstall = autoInstall
		st.ManualOnly = asset == nil
		st.DownloadedBytes = 0
		st.Progress = 0
		st.InstallCommand = ""
		st.DownloadDir = downloadDir
		if asset != nil {
			st.AssetKind = asset.Kind
			st.AssetName = asset.Name
			st.AssetSize = asset.Size
			st.AssetSHA256 = asset.SHA256
		}
	})
	if !manual {
		log.Printf("[updater] update available: %s -> %s (asset=%v auto=%v)", prev.CurrentVersion, m.Version, asset != nil, autoInstall)
	}
	return s.snapshot()
}

func (s *Service) autoCheckDue() bool {
	last := s.lastCheckAt()
	if last == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, last)
	if err != nil {
		return true
	}
	return s.now().UTC().Sub(t) >= autoCheckInterval
}

func (s *Service) fetchManifest() (*updatemeta.Manifest, error) {
	req, err := http.NewRequest(http.MethodGet, s.manifestURL, nil)
	if err != nil {
		return nil, i18n.E("err.updateManifestRequest", err)
	}
	req.Header.Set("User-Agent", userAgentPrefix+appmeta.Version)
	req.Header.Set("Accept", "application/json")
	resp, err := s.manifestHTTP.Do(req)
	if err != nil {
		return nil, i18n.E("err.updateManifestRequest", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, i18n.E("err.updateManifestStatus", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, manifestMaxBytes+1))
	if err != nil {
		return nil, i18n.E("err.updateManifestRequest", err)
	}
	if len(body) > manifestMaxBytes {
		return nil, i18n.E("err.updateManifestTooBig")
	}
	m, err := updatemeta.ParseManifest(body, s.allowLoopback)
	if err != nil {
		return nil, i18n.E("err.updateManifestInvalid", err)
	}
	return m, nil
}

// DismissUpdate 将「稍后」处理落为 idle（保留上次检查时间，手动检查可再次发现）。
func (s *Service) DismissUpdate() {
	s.updateState(func(st *State) {
		if st.Status == StatusAvailable || st.Status == StatusStaged || st.Status == StatusError {
			st.Status = StatusIdle
			st.Error = ""
		}
	})
}

// OpenReleasePage 用系统浏览器打开当前版本的 GitHub Release 页面（无匹配资产或版本过旧时的手动下载入口）。
func (s *Service) OpenReleasePage() error {
	st := s.snapshot()
	raw := strings.TrimSpace(st.PageURL)
	if raw == "" {
		raw = updatemeta.OfficialReleasesPage
	}
	if err := updatemeta.ValidateReleaseURL(raw, s.allowLoopback); err != nil {
		return i18n.E("err.openFailed", err)
	}
	if err := openPath(raw); err != nil {
		return i18n.E("err.openFailed", err)
	}
	return nil
}

// OpenDownloadFolder 打开已下载更新所在目录（手动安装形态）。
func (s *Service) OpenDownloadFolder() error {
	s.mu.Lock()
	staged := s.stagedPath
	dir := s.st.DownloadDir
	s.mu.Unlock()
	if staged != "" {
		dir = filepath.Dir(staged)
	}
	if dir == "" {
		return i18n.E("err.updateNoDownload")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return i18n.E("err.openFailed", err)
	}
	if err := openPath(dir); err != nil {
		return i18n.E("err.openFailed", err)
	}
	return nil
}
