package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

var barButton = s.Of(StyleFlatBtn, s.Height(30), s.FontSize(13), s.TextColor(ColToolText))

func timingTools(store *app.Store, wide *mui.Memo[bool]) {
	menuButton("视频", func(m *mui.Menu) {
		m.Item("打开视频…").Icon(menuIcons["file-video"]).Shortcut(mui.Cmd|mui.Shift, mui.KeyO).OnClick(store.BrowseOpenVideo)
		m.Item("显示安全框").Checked(store.BDLiveLint.Peek()).OnClick(func() { store.BDLiveLint.Set(!store.BDLiveLint.Peek()) })
		m.Separator()
		m.Submenu("画面比例", func(m *mui.Menu) {
			for _, mode := range []media.LetterboxMode{media.LetterboxNone, media.Letterbox16x9, media.Letterbox16x10, media.Letterbox4x3} {
				label := "补齐至 " + string(mode)
				if mode == media.LetterboxNone {
					label = "原始比例"
				}
				m.Item(label).Radio(store.VideoPadMode.Peek() == string(mode)).OnClick(func() { store.SetVideoLetterboxPreset(mode) })
			}
			m.Item("自定义黑边…").Radio(store.VideoPadMode.Peek() == string(media.LetterboxCustom)).OnClick(func() { store.PadModalOpen.Set(true) })
			m.Separator()
			m.Item("切换黑边比例").Shortcut(mui.Cmd, mui.KeyL).OnClick(store.CycleVideoLetterboxPreset)
			m.Item("让字幕匹配新画面").OnClick(store.SyncScriptToLetterboxedVideo)
		}).Trailing(store.VideoPadSummary.Peek())
		m.Item("将 HDR 转为 SDR 预览").Checked(store.VideoToneMap.Peek()).OnClick(func() { store.VideoToneMap.Set(!store.VideoToneMap.Peek()) })
		m.Separator()
		m.Item("上一帧").Icon(menuIcons["step-back"]).Shortcut(mui.Alt, mui.KeyLeft).OnClick(func() { store.StepVideoFrames(-1) })
		m.Item("下一帧").Icon(menuIcons["step-forward"]).Shortcut(mui.Alt, mui.KeyRight).OnClick(func() { store.StepVideoFrames(1) })
		m.Separator()
		m.Item("放大画面").Icon(menuIcons["plus"]).Shortcut(mui.Cmd, mui.KeyEqual).OnClick(func() { store.ZoomVideo(1.25) })
		m.Item("缩小画面").Icon(menuIcons["minus"]).Shortcut(mui.Cmd, mui.KeyMinus).OnClick(func() { store.ZoomVideo(0.8) })
		m.Item("还原画面").Shortcut(mui.Cmd, mui.Key0).OnClick(store.ResetVideoView)
	}).Style(barButton, s.PaddingX(5)).Tooltip(func() string {
		return store.VideoInfoSummary.Get() + "\n" + fmt.Sprintf("画面缩放 %.0f%% · 滚轮缩放，Alt 拖动平移", store.VideoZoom.Get()*100)
	})
	cycleButton("片源亮度", []modeOption[int]{{0, "scan-line", "SDR"}, {1, "sun-medium", "HDR10"}, {2, "chart-spline", "HLG"}}, store.SourceRangeMode.Get, store.SetSourceRangeMode, false)
	menuButton("音频", func(m *mui.Menu) {
		m.Submenu("分段试听", func(m *mui.Menu) {
			for i, key := range []string{"Q", "W", "E", "R"} {
				m.Item([]string{"起点前半秒", "起点后半秒", "终点前半秒", "终点后半秒"}[i]).Trailing(key).OnClick(func() { store.AuditionSnippet(key) })
			}
		})
		m.Item("调整音节").Checked(store.KaraokeMode.Peek()).OnClick(func() { store.KaraokeMode.Set(!store.KaraokeMode.Peek()) })
		m.Separator()
		m.Item("放大波形").OnClick(func() { store.ZoomWaveform(2) })
		m.Item("缩小波形").OnClick(func() { store.ZoomWaveform(0.5) })
		m.Item("显示完整音轨").OnClick(store.ResetWaveformZoom)
	}).Style(barButton, s.PaddingX(5)).Tooltip("分段试听、音节和缩放")
	cycleButton("音频视图", []modeOption[string]{{"hybrid", "layers", "波形与语谱"}, {"wave", "audio-lines", "仅波形"}, {"spec", "chart-no-axes-column", "仅语谱"}}, store.AudioViewMode.Get, store.AudioViewMode.Set, false)
	VSep()
	mui.DynamicOn(wide.Get, func(show bool) {
		if show {
			iconButton("minus", "缩小波形").Style(s.Width(24)).OnClick(func() { store.ZoomWaveform(0.5) })
			mui.Button(func() string { return fmt.Sprintf("%.2g×", store.WaveZoom.Get()) }).Tooltip("显示完整音轨").Style(barButton, s.Width(44), s.PaddingX(3), s.TextColor(ColText)).OnClick(store.ResetWaveformZoom)
			iconButton("plus", "放大波形").Style(s.Width(24)).OnClick(func() { store.ZoomWaveform(2) })
			VSep()
		}
	})
	toggleIcon("magnet", "吸附", store.OnnxSnap)
}

func typesetTools(store *app.Store, wide *mui.Memo[bool]) {
	tools := []string{"位置", "透视", "矩形遮罩", "矢量遮罩", "吸管", "旋转", "缩放"}
	mui.DynamicOn(wide.Get, func(show bool) {
		if show {
			group := segments(store.TSTool, tools...)
			group.Label("排版工具")
			for i := range tools {
				group.Choice(i).Style(s.PaddingX(5), s.FontSize(12))
			}
			return
		}
		mui.Dynamic(func() {
			menuButton("画布 · "+tools[store.TSTool.Get()], func(m *mui.Menu) {
				for i, name := range tools {
					m.Item(name).Radio(store.TSTool.Peek() == i).OnClick(func() { store.TSTool.Set(i) })
				}
			}).Style(barButton)
		})
	})
}

func masteringTools(store *app.Store, wide *mui.Memo[bool]) {
	cycleButton("输出规格", []modeOption[int]{
		{int(pgs.ProfileScenaristDirectMux), "disc-3", "Scenarist"},
		{int(pgs.ProfileScenaristSafe), "shield-check", "兼容优先"},
		{int(pgs.ProfileBluRayStandardSUP), "disc", "蓝光 SUP"},
		{int(pgs.ProfileStreaming4KSUP), "clapperboard", "4K SUP"},
	}, store.SUPProfile.Get, store.SUPProfile.Set, true).Style(s.Width(105), s.Justify(s.Start))
	VSep()
	mui.Text(func() string {
		label := []string{"SDR · BT.709", "HDR10", "HLG"}[store.SubRangeMode.Get()]
		if store.SubRangeMode.Get() != 0 {
			label += fmt.Sprintf(" %.0f%%", store.SUPHDRScale.Get())
		}
		if wide.Get() && store.SUPReport.Get() != nil && len(store.SUPDisplaySets) > 0 {
			label += fmt.Sprintf(" · 对比 %.0f%%", store.SUPSplitCurtain.Get())
		}
		return label
	}).Style(StyleMuted)
}

func transcriptionTools(store *app.Store, expanded *mui.Signal[bool], wide *mui.Memo[bool]) {
	mui.Dynamic(func() {
		if !wide.Get() && len(store.ASRSegments.Get()) > 0 && !store.ASRRunning.Get() {
			return
		}
		if strings.TrimSpace(store.ASRLocalEndpoint.Get()) == "" {
			Pill("本机离线", ColSuccess)
		} else {
			Pill("外部服务", ColAccent)
		}
		if wide.Get() && store.MCPEnabled.Get() {
			Pill("MCP 已开启", ColSuccess)
		}
	})
	mui.Button("连接设置").Style(barButton).OnClick(func() { expanded.Set(!expanded.Peek()) })
	mui.Dynamic(func() {
		if len(store.ASRSegments.Get()) > 0 && !store.ASRRunning.Get() {
			mui.Button("添加到字幕").Style(StyleGhostBtn).OnClick(func() { store.CommitASRToDocument() })
		}
	})
}
