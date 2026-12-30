// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ass"
)

func asrStudioView(store *app.Store, connections *mui.Signal[bool]) {
	mui.Split(store.Layout.ASRLeftWidth,
		func() { asrConfigAndCatalogCard(store) },
		func() { asrResultsAndMCPCard(store, connections) },
	).Gap(1).Handle(6).Limits(mui.SplitLimits{FirstMin: 360, SecondMin: 380}).Reset(480).Style(s.Width(s.Fill), s.Height(s.Fill))
}

func asrConfigAndCatalogCard(store *app.Store) {
	mui.Column().Style(StylePane).Children(func() {
		mui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Background(ColSidebar), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Dynamic(func() {
				if !store.HasAudio.Get() {
					mui.Text("选择带有对白的视频，也可以直接拖入窗口。").Style(StyleMuted)
					actionButton("file-video", "选择视频…").Style(StyleAccentBtn, s.Width(s.Fill)).OnClick(store.BrowseOpenVideo)
					return
				}
				mui.Text(store.ASRStage).Style(StyleMuted)
				if store.ASRRunning.Get() {
					mui.ProgressBar(store.ASRProgress).Style(s.Width(s.Fill), s.Height(6), s.Radius(3))
					mui.Button("停止转写").Style(StyleWarnBtn, s.Width(s.Fill)).OnClick(store.CancelASR)
					return
				}
				if strings.TrimSpace(store.ASRLocalEndpoint.Get()) != "" {
					mui.Text("开始转写后，音频将发送到下方填写的服务。").Style(StyleMuted)
				}
				label := "开始转写"
				if len(store.ASRSegments.Get()) > 0 {
					label = "重新转写并替换结果"
				}
				mui.Button(label).Style(StyleAccentBtn, s.Width(s.Fill)).OnClick(store.RunLocalASR)
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Background(ColCanvas), s.Overflow(s.Scroll)).Children(func() {
			// Hardware + Auto-tuned optimal profile + merged 2-column switches
			mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
				mui.Text("转写选项").Style(StyleSectionLabel)
				mui.Text("人名和术语").Style(StyleMuted)
				mui.TextInput(store.ASRContextPrompt).Placeholder("多个词用逗号分隔").Style(StyleInput, s.Width(s.Fill))

				// Clean 2-column switch grid (compact, balanced, generous whitespace)
				mui.Row().Style(s.Width(s.Fill), s.Gap(16), s.PaddingY(4)).Children(func() {
					mui.Column().Style(s.Grow(1), s.Gap(8)).Children(func() {
						mui.Switch(store.ASRVAD, "按停顿分段")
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
				mui.Text("离线模型").Style(StyleSectionLabel)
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
							Pill("离线", ColAccent)
							mui.Text(model.Languages).Style(StyleMuted)
						})

					})

					mui.Dynamic(func() {
						if model.Installed {
							Pill("可用", ColSuccess)
						} else {
							Pill("缺少文件", ColWarning)
						}
					})
				})
				HairlineH()
			}
			mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
				mui.Text("外部语音服务（可选）").Style(StyleSectionLabel)
				mui.TextInput(store.ASRLocalEndpoint).Placeholder("留空使用离线模型").Style(StyleInput, s.Width(s.Fill))
			})
		})
	})
}

func asrResultsAndMCPCard(store *app.Store, expanded *mui.Signal[bool]) {
	mui.Column().Style(StylePane).Children(func() {
		mui.Dynamic(func() {
			if !expanded.Get() {
				return
			}
			PaneHeader("外部连接", func() {
				mui.Dynamic(func() {
					if store.MCPEnabled.Get() {
						Pill("运行中", ColSuccess)
						mui.Button("停止 MCP").Style(StyleWarnBtn).OnClick(func() {
							store.StopMCPServer()
						})
					} else {
						mui.Button("启动 MCP").Style(StyleAccentBtn).OnClick(func() {
							if _, err := store.StartMCPServer(store.MCPAddr.Peek()); err != nil {
								store.Notify("MCP 启动失败: " + err.Error())
							}
						})
					}
				})
			})

			mui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Padding(16), s.Gap(10), s.Background(ColCanvas)).Children(func() {
				mui.Text("开启 MCP 后，本机其他应用可读取和修改字幕。").Style(StyleMuted)
				mui.Text(func() string { return "http://" + store.MCPAddr.Get() + "/mcp" }).Style(StyleMono)
				mui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					mui.Text("AI 服务地址").Style(StyleMuted)
					mui.TextInput(store.CopilotEndpoint).Style(StyleMonoInput, s.Grow(1))
					mui.Text("模型").Style(StyleMuted)
					mui.TextInput(store.CopilotModel).Style(StyleMonoInput, s.Width(160))
				})

				mui.Dynamic(func() {
					logs := store.MCPAuditLog.Get()
					if len(logs) == 0 {
						return
					}
					mui.Text("最近操作").Style(StyleSectionLabel)
					for _, l := range logs[:min(3, len(logs))] {
						mui.Text("  " + l).Style(StyleMono)
					}
				})
			})

			HairlineH()

		})

		mui.Column().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Shrink(1),
			s.MinHeight(0),
			s.Background(ColCard),
			s.Overflow(s.Scroll),
		).Children(func() {
			mui.Dynamic(func() {
				segs := store.ASRSegments.Get()
				if len(segs) == 0 {
					mui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(230), s.Padding(36), s.Gap(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						mui.Box().Style(s.Background(ColAccentSoft), s.Radius(18), s.Padding(16)).Children(func() {
							glyph("audio-lines", 36).Style(s.TextColor(ColAccent))
						})
						if store.ASRRunning.Get() {
							mui.Text("正在转写对白…").Style(StyleTitle)
							mui.Text("可以切换到其他工作区继续编辑。").Style(StyleMuted)
						} else {
							mui.Text("转写结果").Style(StyleTitle, s.FontSize(17))
							mui.Text("识别出的对白会显示在这里，方便逐句试听和校对。").Style(StyleMuted)
						}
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
								if store.HasAudio.Get() {
									actionButton("play", "试听").Style(StyleFlatBtn).OnClick(func() { store.Listen(seg.StartMS, seg.EndMS) })
								}
								mui.Text(fmt.Sprintf("%s → %s", ass.FormatTimestamp(seg.StartMS), ass.FormatTimestamp(seg.EndMS))).Style(StyleMono)
								if seg.Speaker != "" {
									Pill(seg.Speaker, ColPurple)
								}
								if seg.Confidence > 0 {
									Pill(fmt.Sprintf("置信度 %.0f%%", seg.Confidence*100), confCol)
								}
							})
							draft := mui.NewSignal(seg.Text)
							mui.TextInput(draft).Style(StyleInput, s.Width(s.Fill), s.FontSize(14))
							mui.Watch(draft.Get, func(_, _ string) {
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
