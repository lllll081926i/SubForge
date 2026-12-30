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

		DialogHeader("字幕脚本", func() {
			if store.Lua.HasLuaJIT() {
				Pill("LuaJIT", ColSuccess)
			} else {
				Pill("内置模板", ColAccent)
			}
			iconButton("x", "关闭").OnClick(func() {
				store.LuaModalOpen.Set(false)
			})
		})

		for _, script := range store.Lua.Scripts() {
			if !script.Trusted {
				mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(8)).Children(func() {
					mui.Text("脚本可以修改字幕。请只信任来源可靠的脚本。").Style(StyleMuted)
				})
				break
			}
		}
		// Installed Automation 4 Scripts List
		mui.Column().Style(s.Width(s.Fill), s.MaxHeight(245), s.Overflow(s.Scroll), s.Padding(16), s.Gap(6)).Children(func() {
			mui.Text("可用脚本").Style(StyleSectionLabel)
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
						mui.Button("信任并选用").Style(StyleWarnBtn).OnClick(func() {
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
				mui.Text("应用方式").Style(StyleMuted)
				cycleButton("模板粒度", []modeOption[string]{{"syl", "whole-word", "按音节"}, {"char", "type", "逐字"}, {"line", "text-align-start", "整行"}}, store.LuaModeParam.Get, store.LuaModeParam.Set, true).Style(StyleGhostBtn, s.Width(96))
			})

			sliderRow("模糊程度", store.LuaBlurParam, 0, 10, "%.1f")
			mui.Checkbox(store.LuaBDCheck, "运行后校验母版码率")
		})

		DialogFooter(s.End, func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() {
				store.LuaModalOpen.Set(false)
			})
			mui.Button("运行脚本").Style(StyleAccentBtn).OnClick(func() {
				store.RunLuaMacro()
			})
		})
	})
}
