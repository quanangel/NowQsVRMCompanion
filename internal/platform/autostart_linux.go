//go:build linux

package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// Linux 自启动：XDG autostart .desktop 文件（GNOME/KDE 等主流桌面均支持）。

func autostartDesktopPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "autostart", "nowqsvrmcompanion.desktop"), nil
}

// SetAutostart 写入/删除当前用户的 autostart 项。
func SetAutostart(enabled bool) error {
	path, err := autostartDesktopPath()
	if err != nil {
		return err
	}
	if !enabled {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Desktop Entry 规范：Exec 用双引号包裹，反斜杠与双引号需转义。
	quoted := strings.ReplaceAll(exe, `\`, `\\`)
	quoted = strings.ReplaceAll(quoted, `"`, `\"`)
	content := "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=NowQsVRMCompanion\n" +
		"Exec=\"" + quoted + "\"\n" +
		"X-GNOME-Autostart-enabled=true\n"
	return os.WriteFile(path, []byte(content), 0o644)
}

// IsAutostartEnabled 返回 autostart 文件是否存在。
func IsAutostartEnabled() bool {
	path, err := autostartDesktopPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}
