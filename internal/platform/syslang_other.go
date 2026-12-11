//go:build !windows

package platform

import (
	"os"
	"os/exec"
	"runtime"
	"time"
)

// SystemLanguage 非 Windows 平台：优先 locale 环境变量（LC_ALL > LC_MESSAGES > LANG）；
// macOS GUI 进程常无 LANG，回退 `defaults read -g AppleLanguages` 取首选语言。
func SystemLanguage() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return parseLanguageTag(v)
		}
	}
	if runtime.GOOS == "darwin" {
		out, err := OutputWithTimeout(exec.Command("defaults", "read", "-g", "AppleLanguages"), 3*time.Second)
		if err == nil {
			if s := firstQuoted(string(out)); s != "" {
				return parseLanguageTag(s)
			}
		}
	}
	return "en"
}
