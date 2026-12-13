package skill

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"nowqsvrmcompanion/settings"
)

// seedBuiltins 首次运行时把随应用内置的技能写入用户技能目录。
// 已播种过的技能不会在删除后自动恢复（Seeded 标记保存在 config.json）。
// builtinFS 由根 embeds.go 注入（go:embed 相对源文件目录，资源保留在仓库根）。
func (s *SkillService) seedBuiltins() {
	if s.builtinFS == nil {
		return
	}
	entries, err := fs.ReadDir(s.builtinFS, "builtin-skills")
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
		seeded := s.cfg.Skills.IsSeeded(id)
		settings.RUnlock()
		if seeded {
			continue
		}
		target := filepath.Join(s.dir, id)
		if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err != nil {
			if err := copyEmbeddedTree(s.builtinFS, "builtin-skills/"+id, target); err != nil {
				log.Printf("[skill] seed builtin %s failed: %v", id, err)
				continue
			}
		}
		settings.Lock()
		s.cfg.Skills.SetSeeded(id)
		settings.Unlock()
		changed = true
	}
	if changed {
		s.save()
	}
}

func copyEmbeddedTree(src fs.FS, root, target string) error {
	return fs.WalkDir(src, root, func(p string, d fs.DirEntry, err error) error {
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
		data, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0o644)
	})
}
