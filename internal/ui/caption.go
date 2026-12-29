package ui

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
)

const CaptionHeight = 48

// 按钮铺满标题栏高度。拖动区只接收按钮以外的点击。
func captionControls(store *app.Store) {
	mui.Row().Style(s.Height(s.Fill), s.Shrink(0), s.Gap(0), s.Padding(0)).Children(func() {
		captionButton("最小化", store.Minimize)
		mui.Dynamic(func() {
			if store.Maximized.Get() {
				captionButton("还原", store.ToggleMaximize)
			} else {
				captionButton("最大化", store.ToggleMaximize)
			}
		})
		captionButton("关闭窗口", store.Quit)
	})
}

func captionButton(name string, action func()) {
	hover, pressed := ColHover, ColBorderStrong
	if name == "关闭窗口" {
		hover, pressed = s.Hex("#CA3546"), s.Hex("#A72C3D")
	}
	button := mui.ButtonBase().Label(name).Tooltip(name).Style(
		s.Width(48), s.Height(s.Fill), s.Shrink(0), s.Radius(0), s.Padding(0),
		s.Background(ColSidebar), s.Hover(s.Background(hover)), s.Pressed(s.Background(pressed)), AnimFast,
	).OnClick(func() {
		if action != nil {
			action()
		}
	})
	if name == "最大化" || name == "还原" {
		button.MaximizeButton()
	}
	button.Draw(func(p *mui.Painter, r mui.Rect) {
		x, y := r.X+r.W/2, r.Y+r.H/2
		line := func(x1, y1, x2, y2 float32) { p.Line(x+x1, y+y1, x+x2, y+y2, 1.2, ColText) }
		switch name {
		case "最小化":
			line(-5, 0, 5, 0)
		case "最大化":
			p.Border(mui.Rect{X: x - 5, Y: y - 5, W: 10, H: 10}, ColText, 1, 0)
		case "还原":
			p.Border(mui.Rect{X: x - 5, Y: y - 3, W: 8, H: 8}, ColText, 1, 0)
			line(-3, -4.5, 5, -4.5)
			line(4.5, -5, 4.5, 3)
		case "关闭窗口":
			p.StrokePolyline([][2]float32{{x - 5, y - 5}, {x + 5, y + 5}}, 1.3, ColText)
			p.StrokePolyline([][2]float32{{x - 5, y + 5}, {x + 5, y - 5}}, 1.3, ColText)
		}
	})
}
