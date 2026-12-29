// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
)

func luaAutomationDialog(store *app.Store) {
	mui.Dialog(store.LuaModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(600))

		DialogHeader("Lua Automation 4 兼容引擎 · LuaJIT 2.1", func() {
			if store.Lua.HasLuaJIT() {
				Pill("lua51.dll 已挂载", ColSuccess)
			} else {
				Pill("Go 兼容运行器", ColAccent)
			}
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() {
				store.LuaModalOpen.Set(false)
			})
		})

		// CVE-2026-92705 Security Guard notice banner (flat tinted strip)
		mui.Row().Style(
			s.Width(s.Fill),
			s.Background(ColWarning.Alpha(0.10)),
			s.PaddingX(16),
			s.PaddingY(8),
			s.Align(s.Center),
		).Children(func() {
			mui.Text("外部脚本可以修改字幕。仅运行已检查并信任的脚本。").Style(s.FontSize(11), s.TextColor(ColWarning))
		})
		HairlineH()

		// Installed Automation 4 Scripts List
		mui.Column().Style(s.Width(s.Fill), s.MaxHeight(245), s.Overflow(s.Scroll), s.Padding(16), s.Gap(6)).Children(func() {
			mui.Text("已注册 Automation 4 宏脚本").Style(StyleSectionLabel)
			for i, sc := range store.Lua.Scripts() {
				script := sc
				mui.Row().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.PaddingY(4),
				).Children(func() {
					mui.Column().Style(s.Gap(2)).Children(func() {
						mui.Text(script.Name+" ("+script.Version+")").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ColText))
						mui.Text(script.Description).Style(StyleMuted)
					})
					mui.Dynamic(func() {
						if store.LuaSelectedIdx.Get() == i {
							Pill("当前脚本", ColAccent)
						} else {
							mui.Button("选用").Style(StyleGhostBtn).OnClick(func() { store.LuaSelectedIdx.Set(i) })
						}
					})
					trusted := mui.NewSignal(script.Trusted)
					mui.Dynamic(func() {
						if trusted.Get() {
							Pill("已信任", ColSuccess)
							return
						}
						mui.Button("授予信任").Style(StyleWarnBtn).OnClick(func() {
							store.Lua.TrustScript(script.SHA256)
							trusted.Set(true)
							store.LuaSelectedIdx.Set(i)
						})
					})
				})
			}
		})
		HairlineH()

		// Modernized rendering of aegisub.dialog.display(cfg, buttons)
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Text("模板参数").Style(StyleSectionLabel)

			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("展开粒度").Style(StyleMuted)
				mui.Select(store.LuaModeParam, []string{
					"音节级 (syl)",
					"逐字级 (char)",
					"整行级 (line)",
				}).Label("展开粒度")
			})

			sliderRow("高斯模糊系数", store.LuaBlurParam, 0, 10, "%.1f")
			mui.Checkbox(store.LuaBDCheck, "运行后校验母版码率")
		})

		DialogFooter(s.End, func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() {
				store.LuaModalOpen.Set(false)
			})
			mui.Button("运行所选脚本").Style(StyleAccentBtn).OnClick(func() {
				store.RunLuaMacro()
			})
		})
	})
}
