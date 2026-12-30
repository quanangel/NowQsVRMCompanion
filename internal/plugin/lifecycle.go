package plugin

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/shortcut"
)

// PluginWindowHooks 由窗口层实现（Attach 注入），插件安装/更新/卸载后联动插件窗口。
// 调用方不持 PluginService 锁，避免与 WindowService 互锁。
type PluginWindowHooks interface {
	NotifyPluginUpdated(id, title string, hasPanel bool)
	NotifyPluginRemoved(id string)
}

// ShortcutRefresher 由 shortcut.ShortcutService 实现（Attach 注入），插件清单变化后重注册快捷键。
type ShortcutRefresher interface {
	ApplyShortcuts() []shortcut.ShortcutStatus
}

// 文件系统操作可注入（测试替换以模拟 Windows 句柄占用/改名失败）。
var (
	fsRename    = os.Rename
	fsRemoveAll = os.RemoveAll

	// fsRetryAttempts/fsRetryDelay：Windows 上进程退出或杀软扫描后句柄释放偶有延迟，
	// 对目录改名/删除做短重试（总计约 2s）；其他平台失败即返回。
	fsRetryAttempts = 20
	fsRetryDelay    = 100 * time.Millisecond
)

// retryFS 对文件系统操作做短重试（仅 Windows 等待后重试，其他平台直接返回）。
func retryFS(op func() error) error {
	err := op()
	if runtime.GOOS != "windows" {
		return err
	}
	for i := 1; i < fsRetryAttempts && err != nil; i++ {
		time.Sleep(fsRetryDelay)
		err = op()
	}
	return err
}

// removeOrderLocked 从排序登记表移除插件 id（调用方须持 s.mu）。
func (s *PluginService) removeOrderLocked(id string) {
	for i, v := range s.order {
		if v == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			return
		}
	}
}

// stopPluginRuntimeLocked 只停止目标插件的运行时并确认进程退出（调用方须持 s.mu）。
// 返回替换前旧运行时是否存活；停止超时返回错误，调用方应中止文件替换。
func (s *PluginService) stopPluginRuntimeLocked(id string) (wasRunning bool, err error) {
	pl, ok := s.plugins[id]
	if !ok || pl.rt == nil {
		return false, nil
	}
	wasRunning = pl.rt.isAlive()
	if err := pl.rt.stopChecked(); err != nil {
		return wasRunning, err
	}
	pl.rt = nil
	return wasRunning, nil
}

// reloadPluginEntryLocked 只重新读取目标插件目录并更新登记（不触碰其他插件及其运行时）。
// 目录已不存在或清单无效时从登记表移除并返回 nil。
func (s *PluginService) reloadPluginEntryLocked(id string) *loadedPlugin {
	seen := map[string]string{}
	for otherID, pl := range s.plugins {
		if otherID == id || pl.manifest == nil {
			continue
		}
		for _, cmd := range pl.manifest.Contributes.Commands {
			seen[cmd.Name] = otherID
		}
	}
	pluginDir := filepath.Join(s.dir, id)
	pl := s.loadPluginDirLocked(id, pluginDir, seen)
	s.removeOrderLocked(id)
	delete(s.plugins, id)
	if pl == nil {
		return nil
	}
	key := pl.info.ID
	if key == "" {
		key = id
	}
	s.plugins[key] = pl
	s.order = append(s.order, key)
	sort.Strings(s.order)
	return pl
}

// manifestHasEvent 判断清单是否声明了某事件（不读服务登记表，可无锁调用）。
func manifestHasEvent(m *pluginManifest, name string) bool {
	if m == nil {
		return false
	}
	for _, e := range m.Contributes.Events {
		if e == name {
			return true
		}
	}
	return false
}

// afterPluginChange 安装/更新成功后联动窗口与运行时（不持 s.mu 调用）：
//   - 通知窗口层：面板/设置窗由前端按事件载荷重载，子页面关闭；
//   - 更新前在运行的插件自动拉起新运行时；新装且声明 app.startup 的插件补发启动事件；
//   - 启动事件只发给目标插件，不广播给其他插件。
func (s *PluginService) afterPluginChange(pl *loadedPlugin, wasRunning bool, freshInstall bool) {
	if pl == nil {
		return
	}
	id := pl.info.ID
	title := ""
	hasPanel := false
	s.mu.Lock()
	if cur := s.plugins[id]; cur != nil {
		title = cur.info.Name
		hasPanel = cur.info.Panel != nil && !cur.hasError()
	}
	s.mu.Unlock()
	if s.winHooks != nil {
		s.winHooks.NotifyPluginUpdated(id, title, hasPanel)
	}
	if pl.hasError() || s.cfg.Plugins.IsDisabled(id) {
		return
	}
	startup := manifestHasEvent(pl.manifest, "app.startup")
	if !wasRunning && !(freshInstall && startup) {
		return
	}
	go func() {
		if err := s.ensureRunning(pl); err != nil {
			log.Printf("[plugin] restart after change failed id=%s: %v", id, err)
			return
		}
		if !startup {
			return
		}
		s.mu.Lock()
		var rt *pluginRuntime
		if cur := s.plugins[id]; cur != nil {
			rt = cur.rt
		}
		s.mu.Unlock()
		if rt != nil {
			_, _ = rt.call("event", map[string]any{
				"name":    "app.startup",
				"payload": map[string]any{"version": "0.30"},
			}, 2*time.Second)
		}
	}()
}

// extractPluginStaging 把 zip 中 base 前缀内容解压到 staging 临时目录（先清理残留）。
func extractPluginStaging(extract func(dst string) error, staging string) error {
	if err := retryFS(func() error { return fsRemoveAll(staging) }); err != nil {
		return err
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	if err := extract(staging); err != nil {
		_ = fsRemoveAll(staging)
		return err
	}
	return nil
}

// swapPluginDir 用 staging 目录替换 target 目录：
// target → .<id>.old，staging → target；任一步失败都把 .old 回滚为 target，旧版本保持可用。
// 成功后清理 .old（失败只记日志，下次启动 sweepPluginTempDirs 清扫）。
func swapPluginDir(dir, id, staging string) error {
	target := filepath.Join(dir, id)
	old := filepath.Join(dir, "."+id+".old")
	_ = retryFS(func() error { return fsRemoveAll(old) })
	hadOld := false
	if _, err := os.Stat(target); err == nil {
		if err := retryFS(func() error { return fsRename(target, old) }); err != nil {
			_ = fsRemoveAll(staging)
			return i18n.E("err.pluginReplace", err)
		}
		hadOld = true
	} else if !os.IsNotExist(err) {
		_ = fsRemoveAll(staging)
		return err
	}
	if err := retryFS(func() error { return fsRename(staging, target) }); err != nil {
		if hadOld {
			if rerr := retryFS(func() error { return fsRename(old, target) }); rerr != nil {
				log.Printf("[plugin] rollback old dir failed id=%s: %v", id, rerr)
			}
		}
		_ = fsRemoveAll(staging)
		return i18n.E("err.pluginReplace", err)
	}
	if hadOld {
		if err := retryFS(func() error { return fsRemoveAll(old) }); err != nil {
			log.Printf("[plugin] cleanup old dir failed id=%s: %v", id, err)
		}
	}
	return nil
}

// sweepPluginTempDirs 清理上次安装/更新/卸载遗留的临时目录：
//   - .<id>.old：目标目录缺失时先恢复（中断的交换回滚），否则删除；
//   - .<id>.install：删除。
func (s *PluginService) sweepPluginTempDirs() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || !strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(s.dir, name)
		switch {
		case strings.HasSuffix(name, ".install"):
			if err := retryFS(func() error { return fsRemoveAll(full) }); err != nil {
				log.Printf("[plugin] cleanup leftover staging failed %s: %v", name, err)
			}
		case strings.HasSuffix(name, ".old"):
			id := strings.TrimSuffix(strings.TrimPrefix(name, "."), ".old")
			if id == "" {
				continue
			}
			target := filepath.Join(s.dir, id)
			if _, err := os.Stat(target); os.IsNotExist(err) {
				if err := retryFS(func() error { return fsRename(full, target) }); err == nil {
					log.Printf("[plugin] restored interrupted swap id=%s", id)
					continue
				}
			}
			if err := retryFS(func() error { return fsRemoveAll(full) }); err != nil {
				log.Printf("[plugin] cleanup leftover old dir failed %s: %v", name, err)
			}
		}
	}
}
