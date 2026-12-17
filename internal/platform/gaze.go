package platform

import (
	"math"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// GazePoint 是归一化视线向量：(-1..1, -1..1)，(0,0) 为角色眼睛位置。
type GazePoint struct {
	NX float64 `json:"nx"`
	NY float64 `json:"ny"`
}

// StartGazeLoop 轮询全局光标并推送 gaze:move（Windows 与 Linux/X11 有实现）。
func StartGazeLoop(app *application.App, win *application.WebviewWindow) {
	go func() {
		ticker := time.NewTicker(33 * time.Millisecond)
		defer ticker.Stop()

		var (
			winX, winY, winW, winH float64
			scale                  float64 = 1
			lastNX, lastNY         float64 = 2, 2
			ticks                  int
		)

		for range ticker.C {
			if win == nil || !win.IsVisible() {
				continue
			}

			ticks++
			if ticks == 1 || ticks%10 == 0 {
				x, y := win.Position()
				w, h := win.Size()
				if w <= 0 || h <= 0 {
					continue
				}
				winX, winY, winW, winH = float64(x), float64(y), float64(w), float64(h)
				if sc, err := win.GetScreen(); err == nil && sc != nil && sc.ScaleFactor > 0 {
					scale = float64(sc.ScaleFactor)
				}
			}
			if winW <= 0 || winH <= 0 {
				continue
			}

			cx, cy, ok := CursorPos()
			if !ok {
				continue
			}
			cxD := float64(cx) / scale
			cyD := float64(cy) / scale

			eyeX := winX + winW*0.5
			eyeY := winY + winH*0.18
			nx := clampf((cxD-eyeX)/(winW*1.4), -1, 1)
			ny := clampf((cyD-eyeY)/(winH*0.85), -1, 1)

			if math.Abs(nx-lastNX) < 0.005 && math.Abs(ny-lastNY) < 0.005 {
				continue
			}
			lastNX, lastNY = nx, ny
			app.Event.Emit("gaze:move", GazePoint{NX: nx, NY: ny})
		}
	}()
}

func clampf(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
