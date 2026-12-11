package platform

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"nowqsvrmcompanion/settings"
)

// IdleEvent 通知前端空闲状态变化。
type IdleEvent struct {
	Napping     bool `json:"napping"`
	IdleSeconds int  `json:"idleSeconds"`
}

// StartIdleLoop 轮询系统空闲时间，跨越阈值时推送 companion:idle（状态变化才发）。
func StartIdleLoop(app *application.App, cfg *settings.Config) {
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()

		napping := false
		for range ticker.C {
			sec := systemIdleSeconds()

			settings.RLock()
			napEnabled := cfg.Idle.NapEnabled
			napAfter := cfg.Idle.NapAfterMinutes
			settings.RUnlock()

			if !napEnabled {
				if napping {
					napping = false
					app.Event.Emit("companion:idle", IdleEvent{Napping: false, IdleSeconds: int(sec)})
				}
				continue
			}

			threshold := float64(napAfter) * 60
			shouldNap := sec >= threshold
			if shouldNap != napping {
				napping = shouldNap
				app.Event.Emit("companion:idle", IdleEvent{Napping: napping, IdleSeconds: int(sec)})
			}
		}
	}()
}
