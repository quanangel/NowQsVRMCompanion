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
		if path.Base(p) == "manifest.json" && strings.Count(p, "/") <= 1 {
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
	// 先解压到临时目录再交换：解压失败（磁盘满/超限/IO 错误）不得毁掉已装版本、留下失效登记。
	// 临时目录以 "." 开头，discover 跳过，免安装中途被当作同 ID 插件扫到。
	staging := filepath.Join(s.dir, "."+m.ID+".install")
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", err
	}
	if err := extractZip(zr, base, staging); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	if err := os.RemoveAll(target); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	if err := os.Rename(staging, target); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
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

// zip 解压防护上限：压缩包本身限 32MB，但解压后可能膨胀（zip bomb），故另限总量/单文件/文件数。
const (
	zipMaxTotalBytes = 256 << 20 // 解压后总大小上限 256MB
	zipMaxFileBytes  = 64 << 20  // 单文件上限 64MB
	zipMaxFiles      = 2000      // 文件数上限
)

// extractZip 把 zip 内 base 子树解压到 target，带 zip-slip 防护与解压大小/数量上限。
func extractZip(zr *zip.Reader, base, target string) error {
	var total int64
	count := 0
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
		// 仅拦截真正的 ".." 路径段（zip-slip）；"vendor..min.js" 这类合法文件名不应被误跳过。
		// path.Clean 后内部 "/../" 已被解析，残留危险只可能是前导 "../" 或纯 ".."；下方 Rel 再兜底。
		if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "../") {
			continue
		}
		dest := filepath.Join(target, filepath.FromSlash(name))
		rel, err := filepath.Rel(target, dest)
		if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			continue
		}
		count++
		if count > zipMaxFiles {
			return fmt.Errorf("安装包文件数过多（>%d）", zipMaxFiles)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(dest)
		if err != nil {
			rc.Close()
			return err
		}
		// LimitReader 多读 1 字节以检测超限（即便 zip 头声明的大小被伪造也能拦截）。
		n, err := io.Copy(out, io.LimitReader(rc, zipMaxFileBytes+1))
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
		if n > zipMaxFileBytes {
			return fmt.Errorf("安装包内文件过大：%s（>%dMB）", name, zipMaxFileBytes>>20)
		}
		total += n
		if total > zipMaxTotalBytes {
			return fmt.Errorf("安装包解压后过大（>%dMB）", zipMaxTotalBytes>>20)
		}
	}
	return nil
}
