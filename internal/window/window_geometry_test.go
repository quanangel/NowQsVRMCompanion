package window

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func testScreens() []*application.Screen {
	return []*application.Screen{
		{ID: "primary", X: 0, Y: 0, Bounds: application.Rect{X: 0, Y: 0, Width: 1280, Height: 720}},
		{ID: "left", X: -1920, Y: 0, Bounds: application.Rect{X: -1920, Y: 0, Width: 1920, Height: 1080}},
	}
}

func TestPositionVisibleOnScreens(t *testing.T) {
	screens := testScreens()
	cases := []struct {
		name       string
		x, y, w, h int
		want       bool
	}{
		// Windows 最小化停靠坐标（150% DPI 下 -32000 → -21333），最小化插件窗被误存后必须判为不可见
		{"minimized parked 150%", -21333, -21333, 480, 420, false},
		{"minimized parked 100%", -32000, -32000, 720, 660, false},
		{"normal on primary", 320, 122, 490, 912, true},
		{"normal negative monitor", -1500, 100, 720, 660, true},
		{"partially visible right edge", 1100, 100, 720, 660, true},
		{"tiny sliver off right edge", 1270, 100, 720, 660, false},
		{"below all screens", 100, 2000, 720, 660, false},
		{"zero size uses fallback rect", 100, 100, 0, 0, true},
		{"zero size off-screen", -21333, -21333, 0, 0, false},
	}
	for _, tc := range cases {
		if got := positionVisibleOnScreens(tc.x, tc.y, tc.w, tc.h, screens); got != tc.want {
			t.Errorf("%s: positionVisibleOnScreens(%d,%d,%d,%d) = %v, want %v", tc.name, tc.x, tc.y, tc.w, tc.h, got, tc.want)
		}
	}
}

func TestPositionVisibleNoScreens(t *testing.T) {
	// 平台尚未缓存显示器信息时不做限制，保持原行为
	if !positionVisibleOnScreens(-21333, -21333, 480, 420, nil) {
		t.Fatal("empty screen list should be treated as visible")
	}
}
