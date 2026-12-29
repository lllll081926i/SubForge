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

var barButton = s.Of(StyleFlatBtn, s.Background(ColSidebar), s.BorderWidth(0), s.Height(30), s.FontSize(13), s.TextColor(s.Hex("#BECBD9")), s.Hover(s.Background(ColHover)))

func timingTools(store *app.Store, wide *mui.Memo[bool]) {
	mui.PopoverMenuButton("视频", func(m *mui.Menu) {
		m.Item("打开视频…").Shortcut(mui.Cmd|mui.Shift, mui.KeyO).OnClick(store.BrowseOpenVideo)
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
		m.Submenu("片源亮度", func(m *mui.Menu) {
			for i, label := range []string{"SDR · BT.709", "HDR10 · PQ", "HLG · BT.2020"} {
				m.Item(label).Radio(store.SourceRangeMode.Peek() == i).OnClick(func() { store.SetSourceRangeMode(i) })
			}
			m.Separator()
			m.Item("将 HDR 转为 SDR 预览").Checked(store.VideoToneMap.Peek()).OnClick(func() { store.VideoToneMap.Set(!store.VideoToneMap.Peek()) })
		}).Trailing([]string{"SDR", "HDR10", "HLG"}[store.SourceRangeMode.Peek()])
		m.Separator()
		m.Item("上一帧").Shortcut(mui.Alt, mui.KeyLeft).OnClick(func() { store.StepVideoFrames(-1) })
		m.Item("下一帧").Shortcut(mui.Alt, mui.KeyRight).OnClick(func() { store.StepVideoFrames(1) })
		m.Separator()
		m.Item("放大画面").Shortcut(mui.Cmd, mui.KeyEqual).OnClick(func() { store.ZoomVideo(1.25) })
		m.Item("缩小画面").Shortcut(mui.Cmd, mui.KeyMinus).OnClick(func() { store.ZoomVideo(0.8) })
		m.Item("还原画面").Shortcut(mui.Cmd, mui.Key0).OnClick(store.ResetVideoView)
	}).Style(barButton).Tooltip(func() string {
		return fmt.Sprintf("画面缩放 %.0f%% · 滚轮缩放，Alt 拖动平移", store.VideoZoom.Get()*100)
	})
	mui.PopoverMenuButton("音频", func(m *mui.Menu) {
		for i, mode := range []string{"hybrid", "wave", "spec"} {
			m.Item([]string{"波形与语谱", "仅波形", "仅语谱"}[i]).Radio(store.AudioViewMode.Peek() == mode).OnClick(func() { store.AudioViewMode.Set(mode) })
		}
		m.Separator()
		m.Submenu("分段试听", func(m *mui.Menu) {
			for i, key := range []string{"Q", "W", "E", "R"} {
				m.Item([]string{"起点前半秒", "起点后半秒", "终点前半秒", "终点后半秒"}[i]).Trailing(key).OnClick(func() { store.AuditionSnippet(key) })
			}
		})
		m.Item("调整音节").Checked(store.KaraokeMode.Peek()).OnClick(func() { store.KaraokeMode.Set(!store.KaraokeMode.Peek()) })
		m.Item("吸附到关键帧").Checked(store.OnnxSnap.Peek()).OnClick(func() { store.OnnxSnap.Set(!store.OnnxSnap.Peek()) })
		m.Separator()
		m.Item("放大波形").OnClick(func() { store.ZoomWaveform(2) })
		m.Item("缩小波形").OnClick(func() { store.ZoomWaveform(0.5) })
		m.Item("显示完整音轨").OnClick(store.ResetWaveformZoom)
	}).Style(barButton).Tooltip("波形、语谱和音节")
	VSep()
	mui.DynamicOn(wide.Get, func(show bool) {
		if show {
			mui.Button("−").Label("缩小波形").Tooltip("缩小波形").Style(barButton).OnClick(func() { store.ZoomWaveform(0.5) })
			mui.Button(func() string { return fmt.Sprintf("%.2g×", store.WaveZoom.Get()) }).Tooltip("显示完整音轨").Style(barButton, s.Width(44), s.PaddingX(3), s.TextColor(ColText)).OnClick(store.ResetWaveformZoom)
			mui.Button("+").Label("放大波形").Tooltip("放大波形").Style(barButton).OnClick(func() { store.ZoomWaveform(2) })
			VSep()
		}
	})
	mui.Switch(store.OnnxSnap, "吸附").Tooltip("拖动时吸附到附近的关键帧")
}

func typesetTools(store *app.Store, wide *mui.Memo[bool]) {
	tools := []string{"位置", "透视", "矩形遮罩", "矢量遮罩", "吸管", "旋转", "缩放"}
	mui.DynamicOn(wide.Get, func(show bool) {
		if show {
			group := mui.Segmented(store.TSTool, tools...)
			group.Label("排版工具")
			for i := range tools {
				group.Choice(i).Style(s.PaddingX(5), s.FontSize(12))
			}
			return
		}
		mui.Dynamic(func() {
			mui.PopoverMenuButton("画布 · "+tools[store.TSTool.Get()], func(m *mui.Menu) {
				for i, name := range tools {
					m.Item(name).Radio(store.TSTool.Peek() == i).OnClick(func() { store.TSTool.Set(i) })
				}
			}).Style(barButton)
		})
	})
}

func masteringTools(store *app.Store, wide *mui.Memo[bool]) {
	profiles := [...]string{
		pgs.ProfileScenaristSafe:      "兼容优先",
		pgs.ProfileScenaristDirectMux: "Scenarist",
		pgs.ProfileBluRayStandardSUP:  "蓝光 SUP",
		pgs.ProfileStreaming4KSUP:     "4K SUP",
	}
	mui.Dynamic(func() {
		mui.PopoverMenuButton(profiles[store.SUPProfile.Get()], func(m *mui.Menu) {
			for i, name := range profiles {
				m.Item(name).Radio(store.SUPProfile.Peek() == i).OnClick(func() { store.SUPProfile.Set(i) })
			}
		}).Style(barButton, s.TextColor(ColText)).Tooltip("选择输出规格")
	})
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
