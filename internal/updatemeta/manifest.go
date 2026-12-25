// Package updatemeta 定义主程序更新清单（latest.json）与发布说明的同源格式。
// 不依赖 Wails/配置，发布脚本 cmd/release-manifest 与运行时 internal/updater 共用。
package updatemeta

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const (
	SchemaVersion = 1

	ChannelStable = "stable"

	// 官方更新源固定为 GitHub Release 的 latest.json（不提供自定义更新源设置）。
	OfficialRepoURL      = "https://github.com/quanangel/NowQsVRMCompanion"
	OfficialManifestURL  = "https://github.com/quanangel/NowQsVRMCompanion/releases/latest/download/latest.json"
	OfficialReleasesPage = "https://github.com/quanangel/NowQsVRMCompanion/releases"
)

// 清单中的资产类型。同一平台/架构可能有多种安装形态，运行时按当前运行形态挑选。
const (
	KindExe         = "exe"          // Windows 便携 exe（自替换）
	KindPortableZip = "portable-zip" // Windows 便携 zip（备用）
	KindLinuxBinary = "linux-binary" // Linux 裸二进制（可写目录自替换）
	KindAppImage    = "appimage"     // Linux AppImage（自替换）
	KindDeb         = "deb"          // Debian/Ubuntu 包（手动安装）
	KindRPM         = "rpm"          // Fedora/RHEL 包（手动安装）
	KindPkgZst      = "pkg.tar.zst"  // Arch 包（手动安装）
	KindMacZip      = "macos-zip"    // macOS universal .app zip（自替换）
)

// Notes 为同一版本的中英双语更新说明（Markdown），Release 正文与清单共用同一来源。
type Notes struct {
	Zh string `json:"zh"`
	En string `json:"en"`
}

// Asset 描述一个发布资产及其校验信息。
type Asset struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest 是 latest.json 的结构（schemaVersion=1）。
type Manifest struct {
	SchemaVersion int     `json:"schemaVersion"`
	Version       string  `json:"version"`
	PublishedAt   string  `json:"publishedAt"`
	Channel       string  `json:"channel"`
	PageURL       string  `json:"pageUrl"`
	MinAppVersion string  `json:"minAppVersion,omitempty"`
	Notes         Notes   `json:"notes"`
	Assets        []Asset `json:"assets"`
}

// ReleaseNotesFile 是 release-notes/vX.Y.Z.json 的结构，Release 正文与清单同源。
type ReleaseNotesFile struct {
	Version string `json:"version"`
	Notes   Notes  `json:"notes"`
}

// Version 为只接受稳定版 x.y.z（可带前导 v）的语义化版本。
type Version struct {
	Major int
	Minor int
	Patch int
}

var stableVersionRe = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)$`)

// ParseStableVersion 解析稳定版版本号；带预发布/构建后缀或其他格式返回错误。
func ParseStableVersion(raw string) (Version, error) {
	m := stableVersionRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return Version{}, fmt.Errorf("invalid stable version %q (expected x.y.z)", raw)
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	patch, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return Version{}, fmt.Errorf("invalid stable version %q", raw)
	}
	return Version{Major: major, Minor: minor, Patch: patch}, nil
}

// String 返回规范的 x.y.z 字符串。
func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// CompareVersions 比较两个稳定版本号；a>b 返回 1，a<b 返回 -1，相等返回 0。
func CompareVersions(a, b string) (int, error) {
	va, err := ParseStableVersion(a)
	if err != nil {
		return 0, err
	}
	vb, err := ParseStableVersion(b)
	if err != nil {
		return 0, err
	}
	for _, pair := range [][2]int{{va.Major, vb.Major}, {va.Minor, vb.Minor}, {va.Patch, vb.Patch}} {
		if pair[0] > pair[1] {
			return 1, nil
		}
		if pair[0] < pair[1] {
			return -1, nil
		}
	}
	return 0, nil
}

// ParseManifest 解析并严格校验更新清单。allowLoopback 仅供本地测试使用，生产为 false。
func ParseManifest(data []byte, allowLoopback bool) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	if err := ValidateManifest(&m, allowLoopback); err != nil {
		return nil, err
	}
	return &m, nil
}

// ValidateManifest 校验清单字段、官方 URL 范围、资产命名与哈希格式。
func ValidateManifest(m *Manifest, allowLoopback bool) error {
	if m == nil {
		return fmt.Errorf("empty manifest")
	}
	if m.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported manifest schemaVersion %d", m.SchemaVersion)
	}
	if _, err := ParseStableVersion(m.Version); err != nil {
		return err
	}
	if m.Channel != ChannelStable {
		return fmt.Errorf("unsupported channel %q", m.Channel)
	}
	if strings.TrimSpace(m.PublishedAt) == "" {
		return fmt.Errorf("missing publishedAt")
	}
	if strings.TrimSpace(m.Notes.Zh) == "" || strings.TrimSpace(m.Notes.En) == "" {
		return fmt.Errorf("notes.zh and notes.en are required")
	}
	if m.MinAppVersion != "" {
		if _, err := ParseStableVersion(m.MinAppVersion); err != nil {
			return fmt.Errorf("invalid minAppVersion: %w", err)
		}
	}
	if err := validateReleaseURL(m.PageURL, allowLoopback); err != nil {
		return fmt.Errorf("pageUrl: %w", err)
	}
	if len(m.Assets) == 0 {
		return fmt.Errorf("manifest has no assets")
	}
	seen := map[string]bool{}
	for i := range m.Assets {
		a := &m.Assets[i]
		if a.OS == "" || a.Arch == "" || a.Kind == "" {
			return fmt.Errorf("asset #%d missing os/arch/kind", i)
		}
		if err := validateAssetName(a.Name); err != nil {
			return fmt.Errorf("asset #%d: %w", i, err)
		}
		if err := validateAssetURL(a.URL, allowLoopback); err != nil {
			return fmt.Errorf("asset %q url: %w", a.Name, err)
		}
		if a.Size <= 0 {
			return fmt.Errorf("asset %q invalid size", a.Name)
		}
		if !isLowerHexSHA256(a.SHA256) {
			return fmt.Errorf("asset %q invalid sha256", a.Name)
		}
		key := a.OS + "/" + a.Arch + "/" + a.Kind
		if seen[key] {
			return fmt.Errorf("duplicate asset %s", key)
		}
		seen[key] = true
	}
	return nil
}

func validateAssetName(name string) error {
	if name == "" || name != path.Base(name) || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid asset name %q", name)
	}
	return nil
}

func isLowerHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// ValidateReleaseURL 供运行时在打开发布页前复核 URL 是否属于官方 Release 路径。
func ValidateReleaseURL(raw string, allowLoopback bool) error {
	return validateReleaseURL(raw, allowLoopback)
}

// validateReleaseURL 限制清单/资产/发布页只能指向官方 GitHub 仓库的 Release 路径。
func validateReleaseURL(raw string, allowLoopback bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return err
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("unexpected url components")
	}
	host := strings.ToLower(u.Hostname())
	if (host == "127.0.0.1" || host == "localhost") && allowLoopback {
		if u.Scheme != "http" && u.Scheme != "https" {
			return fmt.Errorf("unsupported scheme %q", u.Scheme)
		}
		return nil
	}
	if u.Scheme != "https" || host != "github.com" || u.Port() != "" {
		return fmt.Errorf("only official GitHub release URLs are allowed")
	}
	prefix := "/quanangel/NowQsVRMCompanion/releases/"
	if !strings.HasPrefix(u.Path, prefix) {
		return fmt.Errorf("url outside official repository releases")
	}
	return nil
}

func validateAssetURL(raw string, allowLoopback bool) error {
	if err := validateReleaseURL(raw, allowLoopback); err != nil {
		return err
	}
	u, _ := url.Parse(raw)
	if allowLoopback && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") {
		return nil
	}
	if !strings.Contains(u.Path, "/releases/download/") && !strings.Contains(u.Path, "/releases/latest/download/") {
		return fmt.Errorf("asset url must be a release download")
	}
	return nil
}

// ParseReleaseNotes 解析 release-notes/vX.Y.Z.json 并校验版本与双语说明。
func ParseReleaseNotes(data []byte) (*ReleaseNotesFile, error) {
	var f ReleaseNotesFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse release notes: %w", err)
	}
	if _, err := ParseStableVersion(f.Version); err != nil {
		return nil, err
	}
	if strings.TrimSpace(f.Notes.Zh) == "" || strings.TrimSpace(f.Notes.En) == "" {
		return nil, fmt.Errorf("release notes require notes.zh and notes.en")
	}
	return &f, nil
}

// TagForVersion 返回带 v 前缀的发布标签。
func TagForVersion(version string) string {
	return "v" + strings.TrimPrefix(strings.TrimSpace(version), "v")
}

// BuildReleaseBody 由同源双语说明生成 GitHub Release 正文；正文中的更新内容与 latest.json 完全一致。
func BuildReleaseBody(tag string, notes Notes) string {
	var b strings.Builder
	b.WriteString("## NowQsVRMCompanion ")
	b.WriteString(tag)
	b.WriteString("\n\n### 更新内容 / What's New\n\n")
	b.WriteString(strings.TrimSpace(notes.Zh))
	b.WriteString("\n\n### English / What's New\n\n")
	b.WriteString(strings.TrimSpace(notes.En))
	b.WriteString("\n\n### 下载 / Downloads\n")
	b.WriteString("- **Windows**: `NowQsVRMCompanion.exe`（便携版）或 `NowQsVRMCompanion-portable.zip`（含图标与说明）\n")
	b.WriteString("- **Linux x86_64**（GTK4 / WebKitGTK 6.0）: `NowQsVRMCompanion-linux-amd64`、`NowQsVRMCompanion.deb`、`NowQsVRMCompanion.rpm`、`NowQsVRMCompanion.pkg.tar.zst`、`nowqsvrmcompanion-x86_64.AppImage`\n")
	b.WriteString("- **Linux armhf**（Debian 10 / TinkerBoard，GTK3）: `NowQsVRMCompanion_<version>-1_armhf.deb`（目标机本地构建后手动上传 / built on TinkerBoard and uploaded manually）\n")
	b.WriteString("- **macOS**: `NowQsVRMCompanion-macos-universal.zip`（universal arm64 + amd64，ad-hoc 签名 / ad-hoc signed）\n")
	b.WriteString("- **更新清单**: `latest.json`（应用内「设置 → 关于 → 软件更新」使用 / used by in-app updates）\n\n")
	b.WriteString("> 安装包未做代码签名；rpm/Arch 包、AppImage、NSIS/MSIX 尚未做实机验证，详见 README。\n")
	return b.String()
}
