//go:build darwin

package platform

import (
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
)

// macOS 自启动：用户级 LaunchAgent（RunAtLoad），下次登录时生效。

const launchAgentLabel = "top.nowqs.nowqsvrmcompanion"

func launchAgentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchAgentLabel+".plist"), nil
}

// SetAutostart 写入/删除当前用户的 LaunchAgent plist。
func SetAutostart(enabled bool) error {
	path, err := launchAgentPath()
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
	var exeXML bytes.Buffer
	if err := xml.EscapeText(&exeXML, []byte(exe)); err != nil {
		return err
	}
	content := `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n" +
		`<plist version="1.0">` + "\n<dict>\n" +
		"  <key>Label</key><string>" + launchAgentLabel + "</string>\n" +
		"  <key>ProgramArguments</key><array><string>" + exeXML.String() + "</string></array>\n" +
		"  <key>RunAtLoad</key><true/>\n" +
		"</dict>\n</plist>\n"
	return os.WriteFile(path, []byte(content), 0o644)
}

// IsAutostartEnabled 返回 LaunchAgent plist 是否存在。
func IsAutostartEnabled() bool {
	path, err := launchAgentPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}
