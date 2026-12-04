package main

import (
	"embed"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"nowqsvrmcompanion/settings"
)

// 内置示例插件随应用分发（与 builtin-skills 同模式）：Linux/macOS 安装包不再
// 出现「插件列表为空」——此前示例只存在于仓库 examples/，Windows 靠手工同步。
// nowqs.screen 清单声明 platforms=["windows"]，其他平台播种后由平台门禁降级。
//
//go:embed examples/demo.echo examples/nowqs.notes examples/nowqs.screen examples/plugin-template
var builtinPluginsFS embed.FS

// seedBuiltins 首次运行时把内置示例插件写入用户插件目录。
// 已播种过的插件不会在删除后自动恢复（Seeded 标记保存在 config.json）；
// 目标目录已有 manifest.json（用户手工安装/修改过）时不覆盖，仅记录标记。
func (s *PluginService) seedBuiltins() {
	entries, err := fs.ReadDir(builtinPluginsFS, "examples")
	if err != nil {
		return
	}
	changed := false
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		settings.RLock()
		seeded := s.cfg.Plugins.IsSeeded(id)
		settings.RUnlock()
		if seeded {
			continue
		}
		target := filepath.Join(s.dir, id)
		if _, err := os.Stat(filepath.Join(target, "manifest.json")); err != nil {
			if err := copyPluginTree("examples/"+id, target); err != nil {
				log.Printf("[plugin] seed builtin %s failed: %v", id, err)
				continue
			}
		}
		settings.Lock()
		s.cfg.Plugins.SetSeeded(id)
		settings.Unlock()
		changed = true
	}
	if changed {
		s.save()
	}
}

func copyPluginTree(root, target string) error {
	return fs.WalkDir(builtinPluginsFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		dest := filepath.Join(target, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		data, err := builtinPluginsFS.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0o644)
	})
}
