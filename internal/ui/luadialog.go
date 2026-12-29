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
			mui.Text("🛡 安全防护 (CVE-2026-92705)：外部工程附带的 Lua 脚本默认受限，禁止静默执行 os.execute / io.popen。").Style(s.FontSize(11), s.TextColor(ColWarning))
		})
		HairlineH()

		// Installed Automation 4 Scripts List
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(6)).Children(func() {
			mui.Text("已注册 Automation 4 宏脚本").Style(StyleSectionLabel)
			for _, sc := range store.Lua.Scripts() {
				script := sc
				mui.Row().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.PaddingY(4),
				).Children(func() {
					mui.Column().Style(s.Gap(2)).Children(func() {
						mui.Text(script.Name + " (" + script.Version + ")").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ColText))
						mui.Text(script.Description).Style(StyleMuted)
					})
					if script.Trusted {
						Pill("已信任", ColSuccess)
					} else {
						mui.Button("授予信任").Style(StyleWarnBtn).OnClick(func() {
							store.Lua.TrustScript(script.SHA256)
							store.Notify("已授予脚本信任: " + script.Name)
						})
					}
				})
			}
		})
		HairlineH()

		// Modernized rendering of aegisub.dialog.display(cfg, buttons)
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Text("aegisub.dialog.display 现代参数面板 (kara-templater)").Style(StyleSectionLabel)

			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("展开粒度 (dropdown)").Style(StyleMuted)
				mui.Select(store.LuaModeParam, []string{
					"音节级 (syl)",
					"逐字级 (char)",
					"整行级 (line)",
				}).Label("展开粒度")
			})

			sliderRow("高斯模糊系数 (floatedit)", store.LuaBlurParam, 0, 10, "%.1f")
			mui.Checkbox(store.LuaBDCheck, "生成后自动触发大金过水码率校验 (checkbox)")
		})

		DialogFooter(s.End, func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() {
				store.LuaModalOpen.Set(false)
			})
			mui.Button("▶ 在 LuaJIT 事务中执行").Style(StyleAccentBtn).OnClick(func() {
				store.RunLuaMacro()
			})
		})
	})
}
