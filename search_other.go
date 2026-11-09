//go:build !windows

package main

import (
	"os"
	"path/filepath"
)

func knownFolders() []searchRoot {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []searchRoot{
		{Path: filepath.Join(home, "Desktop"), Label: "桌面"},
		{Path: filepath.Join(home, "Documents"), Label: "文档"},
		{Path: filepath.Join(home, "Downloads"), Label: "下载"},
	}
}
