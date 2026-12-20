//go:build !windows && !(linux && cgo && gtk3)

package platform

import "github.com/wailsapp/wails/v3/pkg/application"

func StartMainHitRegion(win *application.WebviewWindow) {
	storeMainHitWindow(win)
}

func SetMainHitMask(cols, rows int, bits []byte) {
	storeMainHitMask(cols, rows, bits)
}

func SetMainClickThrough(on bool) {
	storeMainClickThrough(on)
}

func RefreshMainHitRegion() {}
