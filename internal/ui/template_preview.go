// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ass"
)

// templateGalleryPanel renders the non-destructive live-preview template studio:
// clicking any bilingual preset, VSFilterMod effect, fancy title, FX, TL note, lyrics, or karaoke
// immediately renders a live visual preview both in the cinema strip and on the main video canvas
// WITHOUT mutating store.Doc until the user explicitly clicks "应用".
func templateGalleryPanel(store *app.Store) {
	// 1. Compact SDR/HDR One-Click Mastering Bar
	mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(12), s.Gap(8)).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			mui.Text("SDR / HDR 字幕适配").Style(StyleSectionLabel)
			mui.Dynamic(func() {
				src := store.SourceRangeMode.Get()
				sub := store.SubRangeMode.Get()
				lbl := "片源 SDR · 字幕 SDR"
				col := ColSuccess
				if src == 1 {
					lbl = "片源 HDR10"
				} else if src == 2 {
					lbl = "片源 HLG"
				} else {
					lbl = "片源 SDR"
				}
				if sub == 1 {
					lbl += fmt.Sprintf(" · 字幕 HDR %.0f%%", store.SUPHDRScale.Get())
				} else if sub == 2 {
					lbl += fmt.Sprintf(" · 字幕 HLG %.0f%%", store.SUPHDRScale.Get())
				} else {
					lbl += " · 字幕 SDR 100%"
				}
				if src != sub {
					col = ColWarning
				}
				Pill(lbl, col)
			})
		})
		mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			mui.Button("SDR 提亮 100%").
				Tooltip("将 HDR 压暗字幕一键提亮还原为 SDR 纯白 (BT.709)").
				Style(StyleGhostBtn, s.Grow(1)).
				OnClick(func() { store.ApplySubtitleRange(ass.RangeSDR, 100) })
			mui.Button("HDR10 压暗").
				Tooltip("将 SDR 字幕一键压暗至 203 nits 参考白 (BT.2020)").
				Style(StyleGhostBtn, s.Grow(1)).
				OnClick(func() { store.ApplySubtitleRange(ass.RangeHDR10, store.SUPHDRScale.Peek()) })
			mui.Button("双版导出").
				Tooltip("一键同时导出 _SDR_BT709.ass 与 _HDR_BT2020.ass").
				Style(StyleAccentBtn).
				OnClick(func() {
					if _, _, err := store.ExportDualHDRSDR("exports"); err != nil {
						store.Notify("双版导出失败: " + err.Error())
					}
				})
		})
	})
	HairlineH()

	// 2. Built-in VSFilterMod Engine Strip
	mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(10), s.Gap(6)).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			mui.Text("内置滤镜引擎 (VSFilterMod)").Style(StyleSectionLabel)
			mui.Dynamic(func() {
				eng := store.FilterEngine.Get()
				if eng == 0 {
					Pill("内置 Mod · 免 DLL", ColAccent)
				} else if eng == 1 {
					Pill("严格 libass", ColSuccess)
				} else {
					Pill("CSRI DLL 桥接", ColPurple)
				}
			})
		})
		mui.Segmented(store.FilterEngine, "内置 Mod", "标准 libass", "CSRI DLL").
			Label("滤镜引擎").
			OnChange(func() { store.SetFilterEngine(store.FilterEngine.Peek()) })
	})
	HairlineH()

	// 3. Live Non-Destructive Cinema Preview Stage (免应用实时预览)
	liveTemplatePreviewStage(store)
	HairlineH()

	// 4. Category Tabs + Click-to-Preview Template List
	mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(10), s.Gap(8)).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
			cats := []string{"双语", "Mod特效", "花字", "屏幕字", "译注", "歌词KTV", "自定义"}
			for i, name := range cats {
				idx, label := i, name
				mui.Dynamic(func() {
					st := StyleFlatBtn
					if store.TemplateCatIdx.Get() == idx {
						st = StyleAccentBtn
					}
					mui.Button(label).Style(st).OnClick(func() { store.TemplateCatIdx.Set(idx) })
				})
			}
		})

		mui.Dynamic(func() {
			cat := store.TemplateCatIdx.Get()
			activePrev := store.PreviewPresetKey.Get()

			if cat == 6 {
				// Custom Templates + Multi-Language Custom Preview Text Capture
				customTemplates := store.CustomTemplates.Get()
				customTxt := store.CustomPreviewTxt.Get()

				mui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					mui.Text("从当前选中字幕行保存自定义模板，或将选中的不同语种设为自定义预览文本").Style(StyleMuted)
					mui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						mui.TextInput(store.CustomTplName).
							Placeholder("自定义模板名称（留空自动命名）").
							Style(StyleInput, s.Grow(1))
						mui.Button("保存模板").
							Tooltip("捕获当前选中行的样式、ASS/Mod 标签与多语种文本为可复用模板").
							Style(StyleAccentBtn).
							OnClick(func() { _, _ = store.CaptureSelectionAsCustomTemplate() })
					})
					mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						mui.Button("+ 选行语种作自定义文本").
							Tooltip("自动识别当前选中的中文/英文/日文等语种，立即用于免应用实时预览区").
							Style(StyleGhostBtn, s.Grow(1)).
							OnClick(func() { store.AddSelectedLanguagesToCustomPreviewText() })
						if len(customTxt) > 0 {
							mui.Button("恢复默认示例").Style(StyleFlatBtn).OnClick(func() { store.ClearCustomPreviewText() })
						}
					})
					if len(customTxt) > 0 {
						var tags []string
						for _, k := range []string{"zh", "en", "ja", "ko", "other"} {
							if v := strings.TrimSpace(customTxt[k]); v != "" {
								tags = append(tags, fmt.Sprintf("%s: %s", ass.LangDisplayName(ass.LangCode(k)), v))
							}
						}
						if len(tags) > 0 {
							mui.Box().Style(s.Width(s.Fill), s.PaddingX(10), s.PaddingY(6), s.Background(ColAccentSoft), s.Radius(5)).Children(func() {
								mui.Text("当前自定义预览文本 · " + strings.Join(tags, " | ")).Style(s.FontSize(11), s.TextColor(ColAccent))
							})
						}
					}

					if len(customTemplates) == 0 {
						mui.Text("暂无已保存的自定义模板。选中任意字幕行（支持同时选中文+外语多行）后点击「保存模板」即可创建。").Style(StyleMuted)
						return
					}
					for _, ct := range customTemplates {
						tpl := ct
						key := "custom:" + tpl.ID
						isPrev := activePrev == key
						badge := "自定义"
						badgeCol := ColSuccess
						if tpl.RequiresMod {
							badge = "自定义·Mod"
							badgeCol = ColPurple
						}
						customTemplateItemRow(
							tpl.Name,
							tpl.Description,
							badge,
							badgeCol,
							isPrev,
							func() { store.PreviewTemplate(key) },
							func() { store.ApplyCustomTemplate(tpl.ID) },
							func() { store.DeleteCustomTemplate(tpl.ID) },
						)
					}
				})
				return
			}

			if cat == 0 {
				// Bilingual Layout Presets (上中下英 / 上中下日 / 上英下中 / 上日下中 / 上中下外)
				mui.Text("默认：中文纯白微描边 · 外语亮土黄 #F2C96B 微描边（点击即预览）").Style(StyleMuted)
				for _, bp := range ass.BilingualPresetCatalog() {
					info := bp
					key := "layout:" + string(info.ID)
					isPrev := activePrev == key
					templateItemRow(
						info.Name,
						info.Description,
						"双语预设",
						ColAccent,
						isPrev,
						func() { store.PreviewTemplate(key) },
						func() { store.ApplyBilingualStylePreset(info.ID) },
					)
				}
				return
			}

			// Filter ASS & VSFilterMod tag presets by category
			var wanted []ass.TagPresetCategory
			switch cat {
			case 1:
				wanted = []ass.TagPresetCategory{ass.TagCatVSFilterMod}
			case 2:
				wanted = []ass.TagPresetCategory{ass.TagCatFancy}
			case 3:
				wanted = []ass.TagPresetCategory{ass.TagCatFX}
			case 4:
				wanted = []ass.TagPresetCategory{ass.TagCatTLNote}
			default:
				wanted = []ass.TagPresetCategory{ass.TagCatLyrics, ass.TagCatKaraoke}
			}

			for _, p := range ass.ASSTagPresetCatalog() {
				match := false
				for _, w := range wanted {
					if p.Category == w {
						match = true
						break
					}
				}
				if !match {
					continue
				}
				preset := p
				isPrev := activePrev == preset.ID
				badge := preset.StyleName
				badgeCol := ColTextMuted
				if preset.RequiresMod {
					badge = "Mod"
					badgeCol = ColPurple
				} else if preset.Category == ass.TagCatKaraoke {
					badge = "KTV"
					badgeCol = ColWarning
				}
				templateItemRow(
					preset.Name,
					preset.Description,
					badge,
					badgeCol,
					isPrev,
					func() { store.PreviewTemplate(preset.ID) },
					func() { store.ApplyASSTagPreset(preset.ID) },
				)
			}
		})
	})
}

func customTemplateItemRow(title, desc, badge string, badgeCol s.Color, isPreviewing bool, onPreview, onApply, onDelete func()) {
	bg := ColCanvas
	borderCol := ColBorder
	if isPreviewing {
		bg = ColAccentSoft
		borderCol = ColAccent.Alpha(0.45)
	}
	mui.Row().Style(
		s.Width(s.Fill),
		s.PaddingX(10),
		s.PaddingY(8),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(borderCol),
		s.Radius(6),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(8),
	).Children(func() {
		mui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2)).Children(func() {
			mui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				mui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ColText))
				mui.Box().Style(s.Background(badgeCol.Alpha(0.12)), s.Radius(4), s.PaddingX(5), s.PaddingY(1)).Children(func() {
					mui.Text(badge).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(badgeCol))
				})
			})
			mui.Text(desc).Style(s.FontSize(11), s.TextColor(ColTextMuted))
		})
		mui.Row().Style(s.Shrink(0), s.Gap(4)).Children(func() {
			prevLbl := "预览"
			prevSt := StyleFlatBtn
			if isPreviewing {
				prevLbl = "预览中"
				prevSt = StyleGhostBtn
			}
			mui.Button(prevLbl).Style(prevSt).OnClick(onPreview)
			mui.Button("应用").Style(StyleAccentBtn).OnClick(onApply)
			mui.Button("×").Tooltip("删除该自定义模板").Style(StyleFlatBtn).OnClick(onDelete)
		})
	})
}

func templateItemRow(title, desc, badge string, badgeCol s.Color, isPreviewing bool, onPreview, onApply func()) {
	bg := ColCanvas
	borderCol := ColBorder
	if isPreviewing {
		bg = ColAccentSoft
		borderCol = ColAccent.Alpha(0.45)
	}
	mui.Row().Style(
		s.Width(s.Fill),
		s.PaddingX(10),
		s.PaddingY(8),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(borderCol),
		s.Radius(6),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(8),
	).Children(func() {
		mui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2)).Children(func() {
			mui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				mui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ColText))
				mui.Box().Style(s.Background(badgeCol.Alpha(0.12)), s.Radius(4), s.PaddingX(5), s.PaddingY(1)).Children(func() {
					mui.Text(badge).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(badgeCol))
				})
			})
			mui.Text(desc).Style(s.FontSize(11), s.TextColor(ColTextMuted))
		})
		mui.Row().Style(s.Shrink(0), s.Gap(4)).Children(func() {
			prevLbl := "预览"
			prevSt := StyleFlatBtn
			if isPreviewing {
				prevLbl = "预览中"
				prevSt = StyleGhostBtn
			}
			mui.Button(prevLbl).Style(prevSt).OnClick(onPreview)
			mui.Button("应用").Style(StyleAccentBtn).OnClick(onApply)
		})
	})
}

// liveTemplatePreviewStage draws a true real-time cinema swatch of the hovered/selected template
// (including SDR vs HDR brightness calibration, pure white ZH + bright ochre foreign stack,
// VSFilterMod 4-corner gradients, neon glow, 3D slant, karaoke \kf sweep, and user custom multi-lang text)
// without modifying Doc.
func liveTemplatePreviewStage(store *app.Store) {
	mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(10), s.Gap(8)).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			mui.Text(func() string {
				key := store.PreviewPresetKey.Get()
				if key == "" {
					return "免应用实时预览"
				}
				return "👁 实时预览中 · 未修改工程"
			}).Style(StyleSectionLabel)
			mui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				mui.Button("+ 选行作文本").
					Tooltip("将当前选中的不同语种添加为自定义预览文本").
					Style(StyleFlatBtn).
					OnClick(func() { store.AddSelectedLanguagesToCustomPreviewText() })
				mui.Dynamic(func() {
					if store.PreviewPresetKey.Get() != "" {
						mui.Row().Style(s.Gap(4)).Children(func() {
							mui.Button("取消").Style(StyleFlatBtn).OnClick(func() { store.PreviewTemplate("") })
							mui.Button("应用").Style(StyleAccentBtn).OnClick(func() { store.ApplyPreviewedTemplate() })
						})
					}
				})
			})
		})

		// Crisp dark cinema stage rendering the real typography & color palette
		mui.Dynamic(func() {
			key := store.PreviewPresetKey.Get()
			subMode := store.SubRangeMode.Get()
			hdrPct := store.SUPHDRScale.Get()
			customTxt := store.CustomPreviewTxt.Get()
			_ = store.CustomTemplates.Get()

			luma := 1.0
			if subMode != 0 {
				luma = math.Max(0.45, math.Min(1.0, hdrPct/100.0))
			}

			scaleHex := func(r, g, b uint8) s.Color {
				return s.RGBA(
					uint8(math.Round(float64(r)*luma)),
					uint8(math.Round(float64(g)*luma)),
					uint8(math.Round(float64(b)*luma)),
					255,
				)
			}
			colWhite := scaleHex(255, 255, 255)
			colOchre := scaleHex(242, 201, 107) // #F2C96B 亮土黄色
			colCyan := scaleHex(56, 189, 248)
			colPink := scaleHex(255, 140, 180)

			// Determine what to render in the live preview strip
			activeLayout := store.ActiveBilingualPreset()
			if key == "" {
				key = "layout:" + string(activeLayout)
			}

			mui.Box().Style(
				s.Width(s.Fill),
				s.Height(92),
				s.Radius(6),
				s.Background(s.Hex("#141923")),
				s.BorderWidth(1),
				s.BorderColor(s.Hex("#263042")),
				s.PaddingX(14),
				s.PaddingY(10),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Overflow(s.Clip),
			).Children(func() {
				if strings.HasPrefix(key, "custom:") {
					cid := strings.TrimPrefix(key, "custom:")
					if tpl, ok := store.FindCustomTemplate(cid); ok {
						l1 := tpl.PrimarySample
						if l1 == "" {
							l1 = customTxt["zh"]
						}
						if l1 == "" {
							l1 = tpl.Name
						}
						l2 := tpl.SecondarySample
						if l2 == "" {
							l2 = customTxt["en"]
						}
						mui.Column().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
							mui.Text(l1).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(colWhite))
							if l2 != "" {
								mui.Text(l2).Style(s.FontSize(11), s.TextColor(colOchre))
							} else {
								sn := tpl.TagSnippet
								if len(sn) > 42 {
									sn = sn[:42] + "…"
								}
								mui.Text(sn).Style(s.FontSize(10), s.Font("monospace"), s.TextColor(s.Hex("#94A3B8")))
							}
						})
						return
					}
				}

				if strings.HasPrefix(key, "layout:") {
					lid := ass.BilingualPresetID(strings.TrimPrefix(key, "layout:"))
					zhOnTop := lid != ass.PresetENTopZHBot && lid != ass.PresetJATopZHBot
					zhLine := "静谧海港上空的夜色逐渐澄澈。"
					if z := strings.TrimSpace(customTxt["zh"]); z != "" {
						zhLine = z
					}
					secLine := "The night sky clears over the quiet harbor."
					switch lid {
					case ass.PresetZHTopJABot, ass.PresetJATopZHBot:
						secLine = "静かな港の夜空が澄み渡っていく。"
						if j := strings.TrimSpace(customTxt["ja"]); j != "" {
							secLine = j
						}
					case ass.PresetZHTopOtherBot:
						secLine = "Le ciel nocturne s'éclaircit sur le port."
						for _, k := range []string{"other", "ko", "en", "ja"} {
							if v := strings.TrimSpace(customTxt[k]); v != "" {
								secLine = v
								break
							}
						}
					default:
						if e := strings.TrimSpace(customTxt["en"]); e != "" {
							secLine = e
						}
					}
					mui.Column().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
						if zhOnTop {
							mui.Text(zhLine).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(colWhite))
							mui.Text(secLine).Style(s.FontSize(11), s.TextColor(colOchre))
						} else {
							mui.Text(secLine).Style(s.FontSize(11), s.TextColor(colOchre))
							mui.Text(zhLine).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(colWhite))
						}
					})
					return
				}

				p, ok := ass.FindASSTagPreset(key)
				if !ok {
					mui.Text("点击下方模板即可实时预览").Style(s.FontSize(12), s.TextColor(colWhite))
					return
				}

				// Style-faithful preview for each preset category
				titleCol := colWhite
				accentBg := s.Color{}
				borderAccent := s.Hex("#000000").Alpha(0)
				subHint := p.TagSnippet
				if len(subHint) > 44 {
					subHint = subHint[:44] + "…"
				}

				switch {
				case p.ID == "fancy_neon" || p.ID == "mod_vc_neon":
					titleCol = colWhite
					accentBg = colCyan.Alpha(0.18)
					borderAccent = colCyan.Alpha(0.70)
				case p.ID == "fancy_sakura":
					titleCol = colWhite
					accentBg = colPink.Alpha(0.16)
					borderAccent = colPink.Alpha(0.70)
				case p.ID == "fancy_gold" || p.ID == "fancy_variety" || p.ID == "mod_vc_sunset" || p.ID == "lyrics_foreign" || p.ID == "mod_moves4_bezier" || p.ID == "mod_rnd_sketch":
					titleCol = colOchre
					accentBg = colOchre.Alpha(0.12)
					borderAccent = colOchre.Alpha(0.45)
				case p.ID == "mod_jitter_shake":
					titleCol = colWhite
					accentBg = ColDanger.Alpha(0.18)
					borderAccent = ColDanger.Alpha(0.75)
				case p.Category == ass.TagCatKaraoke:
					// Show live two-tone karaoke sweep (bright ochre sung | pure white unsung)
					mui.Column().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						runes := []rune(p.SampleText)
						mid := max(1, len(runes)/2)
						mui.Row().Style(s.Align(s.Center), s.Gap(0)).Children(func() {
							mui.Text(string(runes[:mid])).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(colOchre))
							mui.Text(string(runes[mid:])).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(colWhite))
						})
						mui.Row().Style(s.Width(160), s.Height(3), s.Radius(2), s.Background(s.Hex("#334155")), s.Overflow(s.Clip)).Children(func() {
							mui.Box().Style(s.Width(84), s.Height(3), s.Background(colOchre))
						})
						mui.Text(subHint).Style(s.FontSize(10), s.Font("monospace"), s.TextColor(s.Hex("#94A3B8")))
					})
					return
				case p.ID == "tl_bilingual_inline":
					mui.Column().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
						mui.Text("今晚的月色真美").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(colWhite))
						mui.Text("The moon is beautiful tonight.").Style(s.FontSize(11), s.TextColor(colOchre))
					})
					return
				}

				mui.Column().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					mui.Box().Style(
						s.Background(accentBg),
						s.BorderWidth(1),
						s.BorderColor(borderAccent),
						s.Radius(5),
						s.PaddingX(10),
						s.PaddingY(4),
					).Children(func() {
						mui.Text(p.SampleText).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(titleCol))
					})
					mui.Text(subHint).Style(s.FontSize(10), s.Font("monospace"), s.TextColor(s.Hex("#94A3B8")))
				})
			})
		})
	})
}

// drawPreviewBadgeOnCanvas draws a sleek visual indicator on the main video viewport
// when non-destructive template preview or HDR/SDR calibration simulation is active.
func drawPreviewBadgeOnCanvas(p *mui.Painter, r mui.Rect, store *app.Store) {
	// Subtle tone cue when viewing HDR10/HLG source with SDR subtitles (or HDR dimmed subtitles)
	if store.SourceRangeMode.Peek() != 0 && store.SubRangeMode.Peek() != 0 && !store.VideoToneMap.Peek() {
		p.Fill(r, s.Hex("#000000").Alpha(0.12), 0)
	}
	if store.PreviewPresetKey.Peek() != "" {
		// Subtle accent top highlight border indicating non-destructive live preview mode
		p.Border(mui.Rect{X: r.X + 2, Y: r.Y + 2, W: max(float32(4), r.W-4), H: max(float32(4), r.H-4)}, ColAccent.Alpha(0.85), 2, 4)
	}
}
