//go:build windows

package platform

// kernel32 复用 idle_windows.go 中的 LazyDLL。
var procGetUserDefaultUILanguage = kernel32.NewProc("GetUserDefaultUILanguage")

// SystemLanguage 按系统 UI 语言返回界面语言：中文（主语言 0x04）→ zh，其余 → en。
// 首期仅支持中/英，故非中文一律归入英文。
func SystemLanguage() string {
	r, _, _ := procGetUserDefaultUILanguage.Call()
	if r&0x3ff == 0x04 {
		return "zh"
	}
	return "en"
}
