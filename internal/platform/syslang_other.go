//go:build !windows

package platform

import (
	"os"
	"os/exec"
	"runtime"
	"time"
)

// SystemLanguage 非 Windows 平台：
// Linux 优先 locale 环境变量（LC_ALL > LC_MESSAGES > LANG）。
// macOS 优先读取系统 UI 语言（`defaults read -g AppleLanguages`，失败回退 AppleLocale），
// 而非 locale 环境变量：GUI 进程若经 SSH/终端 `open` 启动会继承 LANG=C.UTF-8 等
// 与系统语言不一致的值（记录 214），导致「跟随系统」在中文系统上显示英文。
func SystemLanguage() string {
	if runtime.GOOS == "darwin" {
		if lang := macSystemLanguage(); lang != "" {
			return lang
		}
	}
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return parseLanguageTag(v)
		}
	}
	return "en"
}

// macSystemLanguage 读取 macOS 首选界面语言；两条 defaults 均失败时返回空串。
func macSystemLanguage() string {
	out, err := OutputWithTimeout(exec.Command("/usr/bin/defaults", "read", "-g", "AppleLanguages"), 3*time.Second)
	if err == nil {
		if tag := firstLanguageFromDefaults(string(out)); tag != "" {
			return parseLanguageTag(tag)
		}
	}
	out, err = OutputWithTimeout(exec.Command("/usr/bin/defaults", "read", "-g", "AppleLocale"), 3*time.Second)
	if err == nil {
		if tag := firstLanguageFromDefaults(string(out)); tag != "" {
			return parseLanguageTag(tag)
		}
	}
	return ""
}
