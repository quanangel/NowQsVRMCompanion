//go:build windows

package search

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const userShellFoldersKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`

// knownFolders 通过注册表解析桌面/文档/下载（支持重定向到其他盘）。
func knownFolders() []searchRoot {
	values := []struct{ name, label string }{
		{"Desktop", "search.desktop"},
		{"Personal", "search.documents"},
		{"{374DE290-123F-4565-9164-39C4925E467B}", "search.downloads"},
	}

	var out []searchRoot
	k, err := registry.OpenKey(registry.CURRENT_USER, userShellFoldersKey, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		for _, v := range values {
			raw, _, err := k.GetStringValue(v.name)
			if err != nil || raw == "" {
				continue
			}
			p := os.ExpandEnv(raw)
			if p != "" {
				out = append(out, searchRoot{Path: p, Label: v.label})
			}
		}
	}
	if len(out) == 0 {
		return fallbackFolders()
	}
	return out
}

func fallbackFolders() []searchRoot {
	home := os.Getenv("USERPROFILE")
	if home == "" {
		return nil
	}
	return []searchRoot{
		{Path: filepath.Join(home, "Desktop"), Label: "search.desktop"},
		{Path: filepath.Join(home, "Documents"), Label: "search.documents"},
		{Path: filepath.Join(home, "Downloads"), Label: "search.downloads"},
	}
}
