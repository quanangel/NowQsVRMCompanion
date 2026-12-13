//go:build linux

package clipboard

import (
	"os/exec"
)

// clipboardReadCmd 读取剪贴板文本：Wayland 优先 wl-paste，X11 用 xclip/xsel。
// 三者皆无时报错提示安装（wl-clipboard / xclip / xsel）。
func clipboardReadCmd() *exec.Cmd {
	script := `if [ -n "$WAYLAND_DISPLAY" ] && command -v wl-paste >/dev/null 2>&1; then ` +
		`exec wl-paste --no-newline; ` +
		`elif command -v xclip >/dev/null 2>&1; then ` +
		`exec xclip -selection clipboard -o; ` +
		`elif command -v xsel >/dev/null 2>&1; then ` +
		`exec xsel --clipboard --output; ` +
		`else echo "no clipboard tool: install wl-clipboard, xclip or xsel" >&2; exit 1; fi`
	return exec.Command("sh", "-c", script)
}
