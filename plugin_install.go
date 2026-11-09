package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var pluginIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// InstallZipBase64 从 zip（base64）安装插件：要求包含 manifest.json（根目录或单层子目录）。
// 返回安装后的插件 ID；同名插件会被覆盖。
func (s *PluginService) InstallZipBase64(fileName string, b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return "", fmt.Errorf("安装包数据无效")
	}
	if len(raw) > 32<<20 {
		return "", fmt.Errorf("安装包过大（>32MB）")
	}

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("不是有效的 zip：%w", err)
	}

	manifestPath := ""
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		p := path.Clean(f.Name)
		if strings.HasSuffix(p, "manifest.json") && strings.Count(p, "/") <= 1 {
			manifestPath = p
			break
		}
	}
	if manifestPath == "" {
		return "", fmt.Errorf("安装包缺少 manifest.json（需在根目录或单层子目录）")
	}

	manifestData, err := readZipFile(zr, manifestPath)
	if err != nil {
		return "", err
	}
	var m pluginManifest
	if err := json.Unmarshal(manifestData, &m); err != nil {
		return "", fmt.Errorf("manifest 解析失败: %w", err)
	}
	if !pluginIDPattern.MatchString(m.ID) {
		return "", fmt.Errorf("插件 id 非法：%q", m.ID)
	}
	if m.Entry.Command == "" || m.APIVersion != "1" {
		return "", fmt.Errorf("manifest 缺少 entry.command 或 apiVersion 不受支持")
	}

	base := path.Dir(manifestPath)
	if base == "." {
		base = ""
	}

	s.mu.Lock()
	if old, ok := s.plugins[m.ID]; ok && old.rt != nil {
		old.rt.stop()
	}
	s.mu.Unlock()

	target := filepath.Join(s.dir, m.ID)
	if err := os.RemoveAll(target); err != nil {
		return "", err
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", err
	}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := path.Clean(f.Name)
		if base != "" {
			if !strings.HasPrefix(name, base+"/") {
				continue
			}
			name = strings.TrimPrefix(name, base+"/")
		}
		if name == "" || name == "." || strings.Contains(name, "..") {
			continue
		}
		dest := filepath.Join(target, filepath.FromSlash(name))
		rel, err := filepath.Rel(target, dest)
		if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.Create(dest)
		if err != nil {
			rc.Close()
			return "", err
		}
		_, err = io.Copy(out, rc)
		rc.Close()
		out.Close()
		if err != nil {
			return "", err
		}
	}

	s.discover()
	s.emitChanged()
	return m.ID, nil
}

func readZipFile(zr *zip.Reader, name string) ([]byte, error) {
	for _, f := range zr.File {
		if path.Clean(f.Name) == name {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, 4<<20))
		}
	}
	return nil, fmt.Errorf("安装包内文件缺失：%s", name)
}
