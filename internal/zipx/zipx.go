// Package zipx 提供插件/技能 zip 安装的公共解析与解压能力（记录 158）：
// zip-slip 防护、解压总量/单文件/文件数上限，供 internal/skill 与 plugin 安装共用。
package zipx

import (
	"archive/zip"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"nowqsvrmcompanion/i18n"
)

// 解压防护上限：压缩包本身限 32MB，但解压后可能膨胀（zip bomb），故另限总量/单文件/文件数。
const (
	maxTotalBytes = 256 << 20 // 解压后总大小上限 256MB
	maxFileBytes  = 64 << 20  // 单文件上限 64MB
	maxFiles      = 2000      // 文件数上限
)

// ReadFile 从 zip 读取指定文件内容（上限 4MB）。
func ReadFile(zr *zip.Reader, name string) ([]byte, error) {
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
	return nil, i18n.E("err.zipFileMissing", name)
}

// Extract 把 zip 内 base 子树解压到 target，带 zip-slip 防护与解压大小/数量上限。
func Extract(zr *zip.Reader, base, target string) error {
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
		if count > maxFiles {
			return i18n.E("err.zipTooManyFiles", maxFiles)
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
		n, err := io.Copy(out, io.LimitReader(rc, maxFileBytes+1))
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
		if n > maxFileBytes {
			return i18n.E("err.zipFileTooBig", name, maxFileBytes>>20)
		}
		total += n
		if total > maxTotalBytes {
			return i18n.E("err.zipExtractTooBig", maxTotalBytes>>20)
		}
	}
	return nil
}
