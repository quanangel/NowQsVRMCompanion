package updater

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"nowqsvrmcompanion/internal/updatemeta"
)

// Target 描述当前运行实例的平台、架构与安装形态（测试可注入）。
type Target struct {
	OS         string
	Arch       string
	Executable string
	AppImage   string // Linux AppImage：APPIMAGE 环境变量指向的 .AppImage 文件
	OSRelease  string // Linux：/etc/os-release 内容，用于判断系统包类型
}

// DetectTarget 读取当前进程的平台/路径信息。
func DetectTarget() Target {
	exe, _ := os.Executable()
	if exe != "" {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
	}
	t := Target{
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		Executable: exe,
		AppImage:   strings.TrimSpace(os.Getenv("APPIMAGE")),
	}
	if runtime.GOOS == "linux" {
		if data, err := os.ReadFile("/etc/os-release"); err == nil {
			t.OSRelease = string(data)
		}
	}
	return t
}

type targetPlan struct {
	AssetKind   string
	TargetPath  string
	AutoInstall bool
}

// planForTarget 根据运行形态决定应下载的资产类型、替换目标路径以及是否允许自动替换。
// 权限判断通过 canWrite 注入：可写则自替换，不可写则降级为下载后引导手动安装。
func planForTarget(t Target, canWrite func(string) bool) targetPlan {
	switch t.OS {
	case "windows":
		if t.Executable == "" {
			return targetPlan{}
		}
		return targetPlan{
			AssetKind:   updatemeta.KindExe,
			TargetPath:  t.Executable,
			AutoInstall: canWrite(filepath.Dir(t.Executable)),
		}
	case "linux":
		if t.AppImage != "" {
			return targetPlan{
				AssetKind:   updatemeta.KindAppImage,
				TargetPath:  t.AppImage,
				AutoInstall: canWrite(filepath.Dir(t.AppImage)),
			}
		}
		if isSystemInstallPath(t.Executable) {
			// 系统包管理器安装（/usr、/opt 等）第一阶段不自动提权，只下载并提示手动安装。
			kind := linuxPackageKind(t.OSRelease)
			if kind == "" {
				return targetPlan{}
			}
			return targetPlan{AssetKind: kind, AutoInstall: false}
		}
		if t.Executable == "" {
			return targetPlan{}
		}
		return targetPlan{
			AssetKind:   updatemeta.KindLinuxBinary,
			TargetPath:  t.Executable,
			AutoInstall: canWrite(filepath.Dir(t.Executable)),
		}
	case "darwin":
		bundle := appBundlePath(t.Executable)
		if bundle == "" {
			// 非 .app 形态（例如开发时直接运行二进制）：可下载 zip 但不自动替换。
			return targetPlan{AssetKind: updatemeta.KindMacZip, AutoInstall: false}
		}
		return targetPlan{
			AssetKind:   updatemeta.KindMacZip,
			TargetPath:  bundle,
			AutoInstall: canWrite(filepath.Dir(bundle)),
		}
	default:
		return targetPlan{}
	}
}

func selectAsset(m *updatemeta.Manifest, t Target, kind string) *updatemeta.Asset {
	if kind == "" {
		return nil
	}
	for i := range m.Assets {
		a := &m.Assets[i]
		if a.Kind != kind || a.OS != t.OS {
			continue
		}
		if assetArchMatches(a.Arch, t) {
			return a
		}
	}
	return nil
}

func assetArchMatches(assetArch string, t Target) bool {
	if assetArch == t.Arch {
		return true
	}
	return t.OS == "darwin" && assetArch == "universal"
}

func isSystemInstallPath(exe string) bool {
	p := strings.ToLower(strings.ReplaceAll(filepath.ToSlash(strings.TrimSpace(exe)), "\\", "/"))
	if p == "" {
		return false
	}
	for _, prefix := range []string{"/usr/", "/opt/", "/snap/", "/var/lib/flatpak/", "/nix/store/"} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// linuxPackageKind 解析 /etc/os-release 的 ID/ID_LIKE 选择对应系统包类型；未知发行版返回空。
func linuxPackageKind(osRelease string) string {
	fields := map[string]string{}
	for _, line := range strings.Split(osRelease, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		fields[strings.TrimSpace(k)] = strings.ToLower(v)
	}
	hay := fields["ID"] + " " + fields["ID_LIKE"]
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(hay, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("debian", "ubuntu", "linuxmint", "pop", "kali", "raspbian"):
		return updatemeta.KindDeb
	case has("rhel", "fedora", "centos", "rocky", "almalinux", "ol", "opensuse", "suse"):
		return updatemeta.KindRPM
	case has("arch", "manjaro", "endeavouros"):
		return updatemeta.KindPkgZst
	default:
		return ""
	}
}

// appBundlePath 从可执行文件路径提取所在的 .app 包路径（macOS）。
func appBundlePath(exe string) string {
	if exe == "" {
		return ""
	}
	p := strings.ReplaceAll(exe, "\\", "/")
	lower := strings.ToLower(p)
	if strings.HasSuffix(lower, ".app") {
		return p
	}
	if idx := strings.Index(lower, ".app/"); idx >= 0 {
		return p[:idx+len(".app")]
	}
	return ""
}
