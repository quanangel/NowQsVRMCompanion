package main

import (
	"strings"
	"time"

	"nowqsvrmcompanion/i18n"
)

// ClipboardService 读取系统剪贴板文本（供命令面板使用）。
type ClipboardService struct{}

func (c *ClipboardService) GetText() (string, error) {
	out, err := outputWithTimeout(clipboardReadCmd(), 5*time.Second)
	if err != nil {
		return "", i18n.E("err.clipboardRead", err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}
