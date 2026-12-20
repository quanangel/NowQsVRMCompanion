package platform

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// mainHitRegionState 保存主窗的交互掩码（由前端按渲染结果生成）与手动整窗穿透开关。
// 掩码位图按行优先打包：索引 = y*cols + x，字节内低位优先；1 表示该格可接收鼠标。
type mainHitRegionState struct {
	mu           sync.RWMutex
	win          *application.WebviewWindow
	cols, rows   int
	bits         []byte
	hasMask      bool
	clickThrough bool
}

var mainHitRegion mainHitRegionState

func storeMainHitWindow(win *application.WebviewWindow) {
	mainHitRegion.mu.Lock()
	mainHitRegion.win = win
	mainHitRegion.mu.Unlock()
}

func loadMainHitWindow() *application.WebviewWindow {
	mainHitRegion.mu.RLock()
	win := mainHitRegion.win
	mainHitRegion.mu.RUnlock()
	return win
}

func storeMainHitMask(cols, rows int, bits []byte) {
	mainHitRegion.mu.Lock()
	mainHitRegion.cols = cols
	mainHitRegion.rows = rows
	mainHitRegion.bits = append(mainHitRegion.bits[:0], bits...)
	mainHitRegion.hasMask = true
	mainHitRegion.mu.Unlock()
}

func storeMainClickThrough(on bool) {
	mainHitRegion.mu.Lock()
	mainHitRegion.clickThrough = on
	mainHitRegion.mu.Unlock()
}

func loadMainClickThrough() bool {
	mainHitRegion.mu.RLock()
	on := mainHitRegion.clickThrough
	mainHitRegion.mu.RUnlock()
	return on
}

func snapshotMainHitMask() (cols, rows int, bits []byte, ok bool) {
	mainHitRegion.mu.RLock()
	defer mainHitRegion.mu.RUnlock()
	if !mainHitRegion.hasMask || mainHitRegion.cols <= 0 || mainHitRegion.rows <= 0 {
		return 0, 0, nil, false
	}
	bits = append([]byte(nil), mainHitRegion.bits...)
	return mainHitRegion.cols, mainHitRegion.rows, bits, true
}

// mainHitAllows 判断主窗本地像素坐标是否落在可交互格内。
// ready=false 表示前端尚未上报掩码（保持整窗可交互）；越界按透明处理。
func mainHitAllows(localX, localY, width, height int) (allow, ready bool) {
	if width <= 0 || height <= 0 || localX < 0 || localY < 0 || localX >= width || localY >= height {
		return false, true
	}
	mainHitRegion.mu.RLock()
	defer mainHitRegion.mu.RUnlock()
	if !mainHitRegion.hasMask || mainHitRegion.cols <= 0 || mainHitRegion.rows <= 0 {
		return true, false
	}
	cx := localX * mainHitRegion.cols / width
	cy := localY * mainHitRegion.rows / height
	idx := cy*mainHitRegion.cols + cx
	if cx < 0 || cx >= mainHitRegion.cols || cy < 0 || cy >= mainHitRegion.rows || (idx>>3) >= len(mainHitRegion.bits) {
		return false, true
	}
	return (mainHitRegion.bits[idx>>3]>>(uint(idx)&7))&1 != 0, true
}
