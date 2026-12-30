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
		captionButton("最小化", "minus", store.Minimize)
		mui.Dynamic(func() {
			if store.Maximized.Get() {
				captionButton("还原", "copy", store.ToggleMaximize)
			} else {
				captionButton("最大化", "square", store.ToggleMaximize)
			}
		})
		captionButton("关闭窗口", "x", store.Quit)
	})
}

func captionButton(name, icon string, action func()) {
	hover, pressed, ink := ColHover, ColBorderStrong, ColText
	if name == "关闭窗口" {
		hover, pressed, ink = s.Hex("#CA3546"), s.Hex("#A72C3D"), s.Hex("#FFFFFF")
	}
	button := mui.ButtonBase().Label(name).Tooltip(name).Style(
		s.Width(48), s.Height(s.Fill), s.Shrink(0), s.Radius(0), s.Padding(0),
		s.Align(s.Center), s.Justify(s.Center), s.TextColor(ColText), s.Background(ColSidebar), s.Hover(s.Background(hover), s.TextColor(ink)), s.Pressed(s.Background(pressed), s.TextColor(ink)), AnimFast,
	).OnClick(func() {
		if action != nil {
			action()
		}
	})
	if name == "最大化" || name == "还原" {
		button.MaximizeButton()
	}
	button.Children(func() { glyph(icon, 17) })
}
