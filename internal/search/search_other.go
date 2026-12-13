//go:build !windows

package search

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
		{Path: filepath.Join(home, "Desktop"), Label: "search.desktop"},
		{Path: filepath.Join(home, "Documents"), Label: "search.documents"},
		{Path: filepath.Join(home, "Downloads"), Label: "search.downloads"},
	}
}
