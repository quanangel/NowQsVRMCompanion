package main

import (
	"fmt"
	"strings"
	"time"
)

// ClipboardService 读取系统剪贴板文本（供命令面板使用）。
type ClipboardService struct{}

func (c *ClipboardService) GetText() (string, error) {
	out, err := outputWithTimeout(clipboardReadCmd(), 5*time.Second)
	if err != nil {
		return "", fmt.Errorf("读取剪贴板失败: %w", err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}
