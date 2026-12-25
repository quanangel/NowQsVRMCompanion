package updater

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"nowqsvrmcompanion/internal/platform"
)

// openPath 用系统默认方式打开目录或 URL（Windows ShellExecuteW / macOS open / Linux xdg-open）。
func openPath(p string) error {
	return platform.OpenPath(p)
}

// canWriteDir 通过创建并删除探针临时文件判断目录是否可写。
// 用于决定 AppImage/裸二进制/.app 是否走自动替换；不可写时降级为下载后手动安装。
func canWriteDir(dir string) bool {
	if dir == "" {
		return false
	}
	f, err := os.CreateTemp(dir, ".nowqs-update-write-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// copyFileSync 复制文件并 fsync，用于跨卷替换程序或复制辅助进程。
func copyFileSync(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, perm)
}

// copyDirSync 递归复制目录（跨卷移动 .app 包时的兜底），保留文件权限位。
func copyDirSync(src, dst string) error {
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
		info, err := d.Info()
		if err != nil {
			return err
		}
		perm := info.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		return copyFileSync(p, target, perm)
	})
}
