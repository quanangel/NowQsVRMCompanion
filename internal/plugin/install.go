package plugin

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/zipx"
)

var pluginIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// InstallZipBase64 从 zip（base64）安装插件：要求包含 manifest.json（根目录或单层子目录）。
// 返回安装后的插件 ID；同名插件会被覆盖。
func (s *PluginService) InstallZipBase64(fileName string, b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return "", i18n.E("err.zipData")
	}
	if len(raw) > 32<<20 {
		return "", i18n.E("err.zipTooBig")
	}

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", i18n.E("err.zipInvalid", err)
	}

	manifestPath := ""
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		p := path.Clean(f.Name)
		if path.Base(p) == "manifest.json" && strings.Count(p, "/") <= 1 {
			manifestPath = p
			break
		}
	}
	if manifestPath == "" {
		return "", i18n.E("err.zipNoManifest")
	}

	manifestData, err := zipx.ReadFile(zr, manifestPath)
	if err != nil {
		return "", err
	}
	var m pluginManifest
	if err := json.Unmarshal(manifestData, &m); err != nil {
		return "", i18n.E("err.manifestParse", err)
	}
	if !pluginIDPattern.MatchString(m.ID) {
		return "", i18n.E("err.pluginID", m.ID)
	}
	if m.Entry.Command == "" || m.APIVersion != "1" {
		return "", i18n.E("err.manifestEntry")
	}

	base := path.Dir(manifestPath)
	if base == "." {
		base = ""
	}

	// 与市场安装/更新/卸载串行，避免并发操作同一插件目录。
	s.marketMu.Lock()
	defer s.marketMu.Unlock()

	// 先解压到临时目录再原子交换：解压失败（磁盘满/超限/IO 错误）不得毁掉已装版本、留下失效登记。
	// 临时目录以 "." 开头，discover 跳过，免安装中途被当作同 ID 插件扫到。
	staging := filepath.Join(s.dir, "."+m.ID+".install")
	if err := extractPluginStaging(func(dst string) error { return zipx.Extract(zr, base, dst) }, staging); err != nil {
		return "", err
	}

	// 停止旧运行时 → 交换目录 → 重读登记 全程持 s.mu：期间其他调用不会在旧目录上重新拉起进程。
	s.mu.Lock()
	_, hadOld := s.plugins[m.ID]
	wasRunning, stopErr := s.stopPluginRuntimeLocked(m.ID)
	if stopErr != nil {
		s.mu.Unlock()
		_ = fsRemoveAll(staging)
		return "", stopErr
	}
	target := filepath.Join(s.dir, m.ID)
	_, statErr := os.Stat(target)
	dirExists := statErr == nil
	if err := swapPluginDir(s.dir, m.ID, staging); err != nil {
		s.mu.Unlock()
		return "", err
	}
	pl := s.reloadPluginEntryLocked(m.ID)
	s.mu.Unlock()
	if pl == nil {
		return "", i18n.E("plugin.errManifest")
	}
	action := "installed"
	if hadOld || dirExists {
		action = "updated"
	}
	s.emitPluginChanged(PluginChangeEvent{ID: m.ID, Action: action, Version: m.Version})
	if s.shortcuts != nil {
		s.shortcuts.ApplyShortcuts()
	}
	s.afterPluginChange(pl, wasRunning, action == "installed")
	return m.ID, nil
}
