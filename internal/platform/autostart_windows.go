//go:build windows

package platform

import (
	"os"

	"golang.org/x/sys/windows/registry"
)

const autostartRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const autostartValueName = "NowQsVRMCompanion"

// legacyAutostartValueName 是 v0.49 改名前的启动项名，启用/关闭时顺手清理。
const legacyAutostartValueName = "VRMCompanion"

// SetAutostart 写入/删除当前用户的启动项（HKCU Run）。
func SetAutostart(enabled bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartRunKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if !enabled {
		if err := k.DeleteValue(autostartValueName); err != nil && err != registry.ErrNotExist {
			return err
		}
		_ = k.DeleteValue(legacyAutostartValueName)
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := k.SetStringValue(autostartValueName, `"`+exe+`"`); err != nil {
		return err
	}
	_ = k.DeleteValue(legacyAutostartValueName)
	return nil
}

// IsAutostartEnabled 返回注册表中是否已有启动项。
func IsAutostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartRunKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(autostartValueName)
	return err == nil
}
