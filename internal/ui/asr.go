// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"

	"github.com/subforge/subforge/internal/ass"
)

func asrStudioView(store *app.Store) {
	mui.Split(store.Layout.ASRLeftWidth,
		func() { asrConfigAndCatalogCard(store) },
		func() { asrResultsAndMCPCard(store) },
	).Gap(1).Handle(6).Limits(mui.SplitLimits{FirstMin: 360, SecondMin: 380}).Reset(480).Style(s.Width(s.Fill), s.Height(s.Fill))
}

func asrConfigAndCatalogCard(store *app.Store) {
	mui.Column().Style(StylePane).Children(func() {
		PaneHeader("本地离线 ASR · Qwen3-ASR", func() {
			mui.Dynamic(func() {
				if store.ASRLocalEndpoint.Get() == "" {
					Pill("CPU · 离线", ColSuccess)
				} else {
					Pill("HTTP", ColWarning)
				}
			})
		})
		// Airy Primary Action Strip
		mui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Background(ColSidebar), s.PaddingX(16), s.PaddingY(14), s.Gap(10)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text(store.ASRStage).Style(StyleMuted)
				mui.Text(func() string {
					return fmt.Sprintf("%.0f%%", store.ASRProgress.Get()*100)
				}).Style(StyleMono)
			})
			mui.ProgressBar(store.ASRProgress).Style(s.Width(s.Fill), s.Height(6), s.Radius(3))
			mui.Dynamic(func() {
				if store.ASRRunning.Get() {
					mui.Button("停止转写").Style(StyleWarnBtn, s.Width(s.Fill)).OnClick(store.CancelASR)
				} else {
					mui.Button("开始转写").Style(StyleAccentBtn, s.Width(s.Fill)).OnClick(store.RunLocalASR)
				}
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Background(ColCanvas), s.Overflow(s.Scroll)).Children(func() {
			// Hardware + Auto-tuned optimal profile + merged 2-column switches
			mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
				mui.Text("语音服务地址 · 留空使用离线模型").Style(StyleSectionLabel)
				mui.TextInput(store.ASRLocalEndpoint).Style(StyleInput, s.Width(s.Fill))
				mui.Text("术语与人名 · 以逗号分隔").Style(StyleSectionLabel)
				mui.TextInput(store.ASRContextPrompt).Style(StyleInput, s.Width(s.Fill))

				// Clean 2-column switch grid (compact, balanced, generous whitespace)
				mui.Row().Style(s.Width(s.Fill), s.Gap(16), s.PaddingY(4)).Children(func() {
					mui.Column().Style(s.Grow(1), s.Gap(8)).Children(func() {
						mui.Switch(store.ASRVAD, "VAD 静音切分")
						mui.Switch(store.ASRDiarize, "估算说话人")
					})
					mui.Column().Style(s.Grow(1), s.Gap(8)).Children(func() {
						mui.Switch(store.ASRKeyframe, "吸附关键帧")
						mui.Switch(store.ASRKaraoke, "估算字级时间")
					})
				})
			})
			HairlineH()

			mui.Box().Style(s.Width(s.Fill), s.Background(ColSidebar), s.PaddingX(16), s.PaddingY(8)).Children(func() {
				mui.Text("本地语音模型目录").Style(StyleSectionLabel)
			})
			HairlineH()

			for _, m := range store.ASR.Catalog() {
				model := m
				mui.Row().Style(
					s.Width(s.Fill),
					s.PaddingX(16),
					s.PaddingY(12),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(10),
				).Children(func() {
					mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						mui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							mui.Text(model.Name).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ColText))
							mui.Textf("%d MB", model.SizeMB).Style(StyleMuted)
						})
						mui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
							Pill(string(model.Backend), ColAccent)
							mui.Text(model.Languages).Style(StyleMuted)
						})
						mui.Text(model.Summary).Style(s.FontSize(11), s.TextColor(ColTextMuted))
					})

					mui.Dynamic(func() {
						if model.Installed {
							Pill("已安装", ColSuccess)
						} else {
							Pill("缺少文件", ColWarning)
						}
					})
				})
				HairlineH()
			}
		})
	})
}

func asrResultsAndMCPCard(store *app.Store) {
	mui.Column().Style(StylePane).Children(func() {
		PaneHeader("协作与自动化 · MCP", func() {
			mui.Dynamic(func() {
				if store.MCPEnabled.Get() {
					Pill("运行中", ColSuccess)
					mui.Button("停止 MCP").Style(StyleWarnBtn).OnClick(func() {
						store.StopMCPServer()
					})
				} else {
					mui.Button("启动实时 MCP").Style(StyleAccentBtn).OnClick(func() {
						if _, err := store.StartMCPServer(store.MCPAddr.Peek()); err != nil {
							store.Notify("MCP 启动失败: " + err.Error())
						}
					})
				}
			})
		})

		mui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Padding(16), s.Gap(10), s.Background(ColCanvas)).Children(func() {
			mui.Text("启动 MCP 后，本机客户端可以读取和修改当前工程。").Style(StyleMuted)
			mui.Text(func() string { return "http://" + store.MCPAddr.Get() + "/mcp" }).Style(StyleMono)
			mui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				mui.Text("Copilot 接口").Style(StyleMuted)
				mui.TextInput(store.CopilotEndpoint).Style(StyleMonoInput, s.Grow(1))
				mui.Text("模型").Style(StyleMuted)
				mui.TextInput(store.CopilotModel).Style(StyleMonoInput, s.Width(160))
			})

			mui.Dynamic(func() {
				logs := store.MCPAuditLog.Get()
				if len(logs) == 0 {
					return
				}
				mui.Text("最近外部 AI 调用:").Style(StyleSectionLabel)
				for _, l := range logs[:min(3, len(logs))] {
					mui.Text("  " + l).Style(StyleMono)
				}
			})
		})

		HairlineH()

		PaneHeader("识别结果校对队列", func() {
			mui.Button("写入字幕轨").Style(StyleAccentBtn).OnClick(func() {
				store.CommitASRToDocument()
			})
		})

		mui.Column().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Shrink(1),
			s.MinHeight(0),
			s.Background(ColCanvas),
			s.Overflow(s.Scroll),
		).Children(func() {
			mui.Dynamic(func() {
				segs := store.ASRSegments.Get()
				if len(segs) == 0 {
					mui.Column().Style(s.Padding(24), s.Gap(6)).Children(func() {
						mui.Text("暂无待校对转写结果").Style(StyleTitle)
						mui.Text("点击左侧「开始转写」运行 Qwen3-ASR，或启动上方 MCP 服务由外部 AI 直接生成与润色字幕。").Style(StyleMuted)
					})
					return
				}
				for i, seg := range segs {
					confCol := ColSuccess
					if seg.Confidence < 0.78 {
						confCol = ColWarning
					}
					mui.Row().Style(
						s.Width(s.Fill),
						s.PaddingX(16),
						s.PaddingY(12),
						s.Align(s.Center),
						s.Justify(s.SpaceBetween),
						s.Gap(10),
					).Children(func() {
						mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
							mui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
								mui.Textf("#%d", i+1).Style(StyleMono)
								mui.Text(fmt.Sprintf("%s → %s", ass.FormatTimestamp(seg.StartMS), ass.FormatTimestamp(seg.EndMS))).Style(StyleMono)
								if seg.Speaker != "" {
									Pill(seg.Speaker, ColPurple)
								}
								if seg.Confidence > 0 {
									Pill(fmt.Sprintf("置信度 %.0f%%", seg.Confidence*100), confCol)
								}
							})
							draft := mui.NewSignal(seg.Text)
							mui.TextInput(draft).Style(StyleInput, s.Width(s.Fill), s.FontSize(14)).OnFocusLeave(func() {
								if text := draft.Peek(); text != segs[i].Text {
									current := store.ASRSegments.Peek()
									if len(current) > i && &current[0] == &segs[0] {
										current[i].Text = text
										current[i].Words = nil
									}
								}
							})
						})
					})
					HairlineH()
				}
			})
		})
	})
}
