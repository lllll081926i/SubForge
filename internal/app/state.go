// SPDX-License-Identifier: GPL-3.0-or-later
// Package app wires all SubForge core engines (ass, pgs, media, fx, lua, asr)
// into reactive MyGo UI signals, undoable transactions, and async workers.
package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/subforge/subforge/internal/asr"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/fx"
	"github.com/subforge/subforge/internal/lua"
	"github.com/subforge/subforge/internal/mcp"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

// EventRow 由界面线程维护，保存字幕表格当前显示的内容。
type EventRow struct {
	Index         int
	ID            uint64
	IsComment     bool
	Layer         int
	StartMS       int64
	EndMS         int64
	Style         string
	Actor         string
	RawText       string
	Frames        int
	CPS           float64
	StatusTag     string
	HasWarning    bool
	HasBDError    bool
	IsFoldHeader  bool
	FoldID        string
	FoldCount     int
	FoldCollapsed bool
}

// Store holds the complete reactive state of a SubForge studio window.
type Store struct {
	Quit               func()
	ChooseExportFolder func()
	Minimize           func()
	ToggleMaximize     func()
	Maximized          *ui.Signal[bool]
	HasAudio           *ui.Signal[bool]
	mu                 sync.Mutex
	savedRevision      uint64
	reportRevision     uint64
	reportOptions      pgs.EncodeOptions
	reportMode         ass.FilterEngineMode
	playbackDoc        *ass.Document
	ConfirmChange      func() bool
	closing            chan struct{}
	asrCancel          context.CancelFunc
	previewCancel      context.CancelFunc
	mediaCancel        context.CancelFunc
	frameRequest       *media.VideoDecoder
	LoadingAudio       bool

	Doc       *ass.Document
	History   *ass.History
	Video     *media.VideoDecoder
	Audio     *media.AudioTrack
	demoAudio *media.AudioTrack
	Renderer  *media.ASSRenderer
	Lua       *lua.Engine
	ASR       *asr.Engine

	// Bitmaps for zero-copy GPU video + subtitle rendering
	VideoBitmap *ui.Bitmap
	SubBitmap   *ui.Bitmap
	lastYUV     *media.FrameYUV

	// Workspace navigation, customizable persistent layout & modals
	ActiveTab          *ui.Signal[int] // 0=Timing, 1=Typeset, 2=SUP Mastering, 3=Local ASR & AI
	Layout             *LayoutSignals
	CommandState       *command.State
	LuaModalOpen       *ui.Signal[bool]
	HelpModalOpen      *ui.Signal[bool]
	FXPanelTab         *ui.Signal[int] // 0=基础调参, 1=AE动效曲线, 2=模板预览, 3=AI与体检
	BDLiveLint         *ui.Signal[bool]
	ToastText          *ui.Signal[string]
	ProjectTitle       *ui.Signal[string]
	ActiveFilePath     *ui.Signal[string]
	IsDirty            *ui.Signal[bool]
	RecentProjects     *ui.Signal[[]string]
	ExportBusy         *ui.Signal[bool]
	ExportProgress     *ui.Signal[float64]
	ExportProgressText *ui.Signal[string]
	VideoInfoSummary   *ui.Signal[string]
	VideoToneMap       *ui.Signal[bool]
	DocVersion         *ui.Signal[int]

	// SDR / HDR Mastering, Bilingual Presets, Built-in VSFilterMod Engine & Live Template Preview
	SourceRangeMode  *ui.Signal[int]    // 0=SDR BT.709, 1=HDR10 PQ, 2=HLG
	SubRangeMode     *ui.Signal[int]    // 0=SDR 100%, 1=HDR10 压暗, 2=HLG
	BilingualPreset  *ui.Signal[int]    // 0=上中下英, 1=上中下日, 2=上英下中, 3=上日下中, 4=上中下外
	FilterEngine     *ui.Signal[int]    // 0=SubForge内置Mod引擎, 1=标准libass严格兼容, 2=外置CSRI DLL桥接
	ModCSRIStatus    *ui.Signal[string] // ProbeVSFilterModCSRI() status
	PreviewPresetKey *ui.Signal[string] // Non-destructive live template preview key ("" = off)
	TemplateCatIdx   *ui.Signal[int]    // 0=双语规范, 1=VSFilterMod, 2=花字, 3=特效, 4=翻译注释, 5=歌词卡拉OK, 6=自定义
	FansubIssues     *ui.Signal[[]ass.FansubIssue]
	TextIssues       *ui.Signal[[]ass.TextCheckIssue]
	FontUsages       *ui.Signal[[]fx.FontUsage]

	// Custom Templates & Multi-Language Custom Preview Texts (persisted in .subforge_templates.json)
	CustomTemplates  *ui.Signal[[]ass.CustomTemplate]
	CustomPreviewTxt *ui.Signal[map[string]string]
	CustomTplName    *ui.Signal[string]

	// Bilingual Auto-Detect, Auto-Align & Merge Dialog
	BilingualModalOpen *ui.Signal[bool]
	BilingFileB        *ui.Signal[string]
	BilingPasteB       *ui.Signal[string]
	BilingInlineMode   *ui.Signal[bool]
	BilingAutoShift    *ui.Signal[bool]
	BilingSnapPrimary  *ui.Signal[bool]

	// Fansub Text Polish, Dialogue Punctuation-to-Space, Auto-Break & SDH Cleanup Dialog
	PolishModalOpen   *ui.Signal[bool]
	PolishPunctSpace  *ui.Signal[bool]
	PolishDropExclaim *ui.Signal[bool]
	PolishPangu       *ui.Signal[bool]
	PolishSDH         *ui.Signal[bool]
	PolishDualSpeaker *ui.Signal[bool]
	PolishWidthEllip  *ui.Signal[bool]
	PolishAutoBreak   *ui.Signal[bool]
	PolishAutoSplit   *ui.Signal[bool]
	PolishMaxZH       *ui.Signal[float64]
	PolishMaxEN       *ui.Signal[float64]

	// Aegisub Powerhouse Modals (Shift Times Ctrl+I, TPP, Select Lines, Translation Assistant)
	ShiftModalOpen     *ui.Signal[bool]
	ShiftAmount        *ui.Signal[string]
	ShiftUnit          *ui.Signal[int]
	ShiftBackward      *ui.Signal[bool]
	ShiftSelMode       *ui.Signal[string] // "all" | "selected" | "selection_onward"
	ShiftBoundMode     *ui.Signal[string] // "both" | "start_only" | "end_only"
	TPPModalOpen       *ui.Signal[bool]
	TPPEnableLead      *ui.Signal[bool]
	TPPLeadIn          *ui.Signal[float64]
	TPPLeadOut         *ui.Signal[float64]
	TPPEnableGap       *ui.Signal[bool]
	TPPGap             *ui.Signal[float64]
	TPPBias            *ui.Signal[float64]
	TPPEnableKF        *ui.Signal[bool]
	TPPKFBefore        *ui.Signal[float64]
	TPPKFAfter         *ui.Signal[float64]
	SelectModalOpen    *ui.Signal[bool]
	SelectPattern      *ui.Signal[string]
	SelectRegex        *ui.Signal[bool]
	SelectField        *ui.Signal[string]
	SelectAction       *ui.Signal[string]
	SelectMaxDurMS     *ui.Signal[string]
	SelectMinCPS       *ui.Signal[string]
	SelectOnlyComments *ui.Signal[bool]
	TransModalOpen     *ui.Signal[bool]
	TransOriginal      *ui.Signal[string]
	TransDraft         *ui.Signal[string]
	TransKeepBilingual *ui.Signal[bool]
	TSOrgX             *ui.Signal[float64]
	TSOrgY             *ui.Signal[float64]
	TSScaleX           *ui.Signal[float64]
	TSScaleY           *ui.Signal[float64]

	// Subtitle Import / Export / Format Converter & Multi-Format/Res/Style Batch Export
	IOModalOpen       *ui.Signal[bool]
	IOActiveMode      *ui.Signal[int] // 0=导入与单文件互转, 1=一键多格式/多分辨率批量导出
	IOImportPath      *ui.Signal[string]
	IOExportPath      *ui.Signal[string]
	IOPasteText       *ui.Signal[string]
	IOTargetFmt       *ui.Signal[int] // 0=ASS, 1=SRT (16:9), 2=VTT, 3=LRC, 4=TXT
	IOKeepHTML        *ui.Signal[bool]
	IOMergeBiling     *ui.Signal[bool]
	IOUTF8BOM         *ui.Signal[bool]
	IOPreviewText     *ui.Signal[string]
	BatchOutDir       *ui.Signal[string]
	BatchFmtASS       *ui.Signal[bool]
	BatchFmtSUP       *ui.Signal[bool]
	BatchFmtSRT       *ui.Signal[bool]
	BatchFmtVTT       *ui.Signal[bool]
	BatchRes720p      *ui.Signal[bool]
	BatchRes1080p     *ui.Signal[bool]
	BatchRes4K        *ui.Signal[bool]
	BatchRangeSDR     *ui.Signal[bool]
	BatchRangeHDR     *ui.Signal[bool]
	BatchStyleCurrent *ui.Signal[bool]
	BatchStyleZHEn    *ui.Signal[bool]
	BatchStyleZHJa    *ui.Signal[bool]
	BatchStyleZHOnly  *ui.Signal[bool]
	BatchIncludeTC    *ui.Signal[bool]
	BatchLastSummary  *ui.Signal[string]
	BatchProfileName  *ui.Signal[string]
	ExportProfiles    *ui.Signal[[]ExportProfile]
	BatchTasks        *ui.Signal[[]BatchTask]
	batchCancel       chan struct{}

	// Video Pan, Zoom & Vertical Letterbox Black-Bar Padding (16:9 / 16:10 / 4:3 / Manual Top+Bottom)
	VideoZoom         *ui.Signal[float64] // 0.5 .. 4.0
	VideoPanX         *ui.Signal[float64] // pixels
	VideoPanY         *ui.Signal[float64] // pixels
	PadModalOpen      *ui.Signal[bool]
	VideoPadMode      *ui.Signal[string]  // "none" | "16:9" | "16:10" | "4:3" | "custom"
	VideoPadTopPx     *ui.Signal[float64] // 0..600 px
	VideoPadBottomPx  *ui.Signal[float64] // 0..600 px
	VideoPadSummary   *ui.Signal[string]  // "原画" | "16:9 (+138/+138)" | ...
	ScriptModalOpen   *ui.Signal[bool]
	ScriptPlayResX    *ui.Signal[string]
	ScriptPlayResY    *ui.Signal[string]
	ScriptLayoutResX  *ui.Signal[string]
	ScriptLayoutResY  *ui.Signal[string]
	ScriptYCbCrMatrix *ui.Signal[string]
	ResSyncWarning    *ui.Signal[string]
	RetimeSrcStart    *ui.Signal[string]
	RetimeSrcEnd      *ui.Signal[string]
	RetimeDstStart    *ui.Signal[string]
	RetimeDstEnd      *ui.Signal[string]

	// Timing studio signals
	SelectedID      *ui.Signal[uint64]
	SelectedSet     *ui.Set[uint64]
	IsPlaying       *ui.Signal[bool]
	CurrentMS       *ui.Signal[int64]
	FilterMode      *ui.Signal[string] // "all" | "dialogue" | "fx" | "warn"
	ShowTracks      *ui.Signal[bool]
	ShowTags        *ui.Signal[bool]
	AudioViewMode   *ui.Signal[string] // "hybrid" | "wave" | "spec"
	WaveZoom        *ui.Signal[float64]
	KaraokeMode     *ui.Signal[bool]
	OnnxSnap        *ui.Signal[bool]
	SoftNewlineMode *ui.Signal[bool] // Shift+Enter emits \n instead of \N (Aegisub 3.5.0)
	EditText        *ui.Signal[string]
	EditStartStr    *ui.Signal[string]
	EditEndStr      *ui.Signal[string]
	EditStyle       *ui.Signal[string]
	EditActor       *ui.Signal[string]
	EditLayer       *ui.Signal[string]
	editOrigID      uint64
	editOrigText    string
	editLiveDirty   bool
	ActiveLineCPS   *ui.Signal[float64]
	Rows            *ui.Signal[[]EventRow]
	QCIssues        *ui.Signal[[]fx.QCIssue]
	Folds           []ass.FoldGroup

	// Native MyGo v1.0 ultra-fluid UX signals (Table Sort, Inline FindBar, ColorWell, Native Toast, Frame Cache)
	TableSort       *ui.Signal[ui.SortOrder]
	InlineFindOpen  *ui.Signal[bool]
	InlineFindQuery *ui.Signal[string]
	InlineFindIndex *ui.Signal[int]
	StylePrimaryCol *ui.Signal[style.Color]
	StyleOutlineCol *ui.Signal[style.Color]
	uiCtx           *ui.Context
	lastVideoFrame  int64

	// Find/Replace & Style Manager modals (including Aegisub 3.5.0 BorderStyle=4 & Encoding=-1)
	FindModalOpen     *ui.Signal[bool]
	FindQuery         *ui.Signal[string]
	FindReplacement   *ui.Signal[string]
	FindRegex         *ui.Signal[bool]
	FindScope         *ui.Signal[string] // "text" | "tags" | "all"
	StyleModalOpen    *ui.Signal[bool]
	StyleSelectedName *ui.Signal[string]
	StyleFontName     *ui.Signal[string]
	StyleFontSize     *ui.Signal[float64]
	StyleOutline      *ui.Signal[float64]
	StyleShadow       *ui.Signal[float64]
	StyleAlignment    *ui.Signal[int]
	StyleBold         *ui.Signal[bool]
	StyleItalic       *ui.Signal[bool]
	StyleBorderStyle  *ui.Signal[int]     // 1=Outline+Shadow, 3=Per-line Box, 4=libass Whole-Event Box
	StyleEncoding     *ui.Signal[int]     // 1=Default, -1=libass Bidi/RTL
	StylePrimaryColor *ui.Signal[string]  // &HAABBGGRR
	StyleOutlineColor *ui.Signal[string]  // &HAABBGGRR
	StyleScaleX       *ui.Signal[float64] // %
	StyleScaleY       *ui.Signal[float64] // %
	StyleSpacing      *ui.Signal[float64] // px

	// Typesetting & Native FX signals (0=\pos, 1=Quad, 2=Rect \clip, 3=Vector \clip(m l), 4=Eyedropper)
	TSTool           *ui.Signal[int]
	FXFontSize       *ui.Signal[float64]
	FXBorder         *ui.Signal[float64]
	FXBlur           *ui.Signal[float64]
	FXRotateZ        *ui.Signal[float64]
	FXFadeIn         *ui.Signal[float64]
	FXFadeOut        *ui.Signal[float64]
	FXGlowOn         *ui.Signal[bool]
	MotionCurveIdx   *ui.Signal[int]     // 0=疾出缓停, 1=弹性回弹, 2=缓入缓出, 3=线性匀速
	MotionDurMS      *ui.Signal[float64] // 120..1200 ms
	TSPosX           *ui.Signal[float64]
	TSPosY           *ui.Signal[float64]
	QuadCorners      [4][2]float64
	ClipRect         [4]float64 // [x1, y1, x2, y2]
	VectorClipPoints [][2]float64
	EyedropperASS    *ui.Signal[string]
	EyedropperHex    *ui.Signal[string]
	ActiveHandle     int // -1 none, 0..3 corner index

	// Scenarist SUP Mastering & Reverse Inspector signals
	SUPProfile        *ui.Signal[int]
	SUPHDRScale       *ui.Signal[float64]
	SUPMaxBitrate     *ui.Signal[float64]
	SUPForbidZero     *ui.Signal[bool]
	SUPPaletteAnim    *ui.Signal[bool]
	SUPDither         *ui.Signal[bool]
	SUPPESOffset      *ui.Signal[string]
	SUPSplitCurtain   *ui.Signal[float64]
	SUPAutoFixed      *ui.Signal[bool]
	SUPReport         *ui.Signal[*pgs.VerifyReport]
	SUPInspectSummary *ui.Signal[string]
	SUPDisplaySets    []pgs.DisplaySet

	// Lua Automation 4 signals
	LuaSelectedIdx *ui.Signal[int]
	LuaBlurParam   *ui.Signal[float64]
	LuaModeParam   *ui.Signal[string]
	LuaBDCheck     *ui.Signal[bool]

	// Local ASR, Multimodal AI Copilot & AI-Native MCP signals

	ASRModelID       *ui.Signal[string]
	ASRContextPrompt *ui.Signal[string]
	ASRLocalEndpoint *ui.Signal[string]
	ASRVAD           *ui.Signal[bool]

	ASRKeyframe *ui.Signal[bool]
	ASRDiarize  *ui.Signal[bool]
	ASRKaraoke  *ui.Signal[bool]

	ASRProgress *ui.Signal[float64]
	ASRStage    *ui.Signal[string]
	ASRSegments *ui.Signal[[]asr.TranscriptSegment]
	ASRRunning  *ui.Signal[bool]

	CopilotEndpoint *ui.Signal[string]
	CopilotModel    *ui.Signal[string]
	CopilotAPIKey   *ui.Signal[string]

	MCPAddr     *ui.Signal[string]
	MCPEnabled  *ui.Signal[bool]
	MCPStatus   *ui.Signal[string]
	MCPAuditLog *ui.Signal[[]string]

	DataDir           string
	Autosave          *ass.AutosaveManager
	playCancel        context.CancelFunc
	playGen           uint64
	mcpServer         *mcp.Server
	mcpHTTP           *http.Server
	mcpListener       net.Listener
	activeAudioPlayer *audio.Player
}

func NewStore() *Store {
	return NewStoreWithDataDir(ResolveAppDataDir())
}

// NewStoreWithDataDir constructs a Store whose layout, custom templates, and autosave
// files live inside dataDir (isolated from repo working directory and read-only install paths).
func NewStoreWithDataDir(dataDir string) *Store {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = ResolveAppDataDir()
	}
	_ = os.MkdirAll(dataDir, 0o755)
	doc := ass.SampleDocument()
	video := media.NewDemoVideoDecoder()
	audioTrack := media.NewDemoAudioTrack(24.0)
	rend := media.NewASSRenderer(1920, 1080)
	luaEng := lua.NewEngine(filepath.Join(".", "scripts"))
	asrEng := asr.NewEngine(filepath.Join(".", "models"))
	customLib := ass.LoadCustomTemplateLibrary(filepath.Join(dataDir, "templates.json"))

	st := &Store{
		DataDir: dataDir, closing: make(chan struct{}), savedRevision: doc.Version,
		Doc:     doc,
		History: ass.NewHistory(120),
		Video:   video,
		Audio:   audioTrack, demoAudio: audioTrack,
		Renderer:    rend,
		Lua:         luaEng,
		ASR:         asrEng,
		VideoBitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 640, 360))),
		SubBitmap:   ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 640, 360))),

		Maximized:          ui.NewSignal(false),
		HasAudio:           ui.NewSignal(false),
		ActiveTab:          ui.NewSignal(0),
		Layout:             NewLayoutSignals(filepath.Join(dataDir, "layout.json")),
		CommandState:       command.NewState(),
		LuaModalOpen:       ui.NewSignal(false),
		HelpModalOpen:      ui.NewSignal(false),
		FXPanelTab:         ui.NewSignal(2),
		BDLiveLint:         ui.NewSignal(false),
		ToastText:          ui.NewSignal("示例字幕 · 拖入视频或字幕即可开始"),
		ProjectTitle:       ui.NewSignal("星海 · 示例.ass"),
		ActiveFilePath:     ui.NewSignal(""),
		IsDirty:            ui.NewSignal(false),
		RecentProjects:     ui.NewSignalFunc(loadRecentProjectsFile(filepath.Join(dataDir, "recent_projects.json")), func(_, _ []string) bool { return false }),
		ExportBusy:         ui.NewSignal(false),
		ExportProgress:     ui.NewSignal(0.0),
		ExportProgressText: ui.NewSignal(""),
		VideoInfoSummary:   ui.NewSignal(formatVideoSummary(video.Meta())),
		VideoToneMap:       ui.NewSignal(true),
		DocVersion:         ui.NewSignal(1),

		SourceRangeMode:  ui.NewSignal(0),
		SubRangeMode:     ui.NewSignal(0),
		BilingualPreset:  ui.NewSignal(0),
		FilterEngine:     ui.NewSignal(0),
		ModCSRIStatus:    ui.NewSignal(media.ProbeVSFilterModCSRI().Summary),
		PreviewPresetKey: ui.NewSignal(""),
		TemplateCatIdx:   ui.NewSignal(0),
		FansubIssues:     ui.NewSignalFunc([]ass.FansubIssue(nil), func(_, _ []ass.FansubIssue) bool { return false }),
		TextIssues:       ui.NewSignalFunc([]ass.TextCheckIssue(nil), func(_, _ []ass.TextCheckIssue) bool { return false }),
		FontUsages:       ui.NewSignalFunc([]fx.FontUsage(nil), func(_, _ []fx.FontUsage) bool { return false }),

		CustomTemplates:  ui.NewSignalFunc(customLib.Templates, func(_, _ []ass.CustomTemplate) bool { return false }),
		CustomPreviewTxt: ui.NewSignalFunc(customLib.CustomPreviewTxt, func(_, _ map[string]string) bool { return false }),
		CustomTplName:    ui.NewSignal(""),

		BilingualModalOpen: ui.NewSignal(false),
		BilingFileB:        ui.NewSignal(""),
		BilingPasteB:       ui.NewSignal(""),
		BilingInlineMode:   ui.NewSignal(false),
		BilingAutoShift:    ui.NewSignal(true),
		BilingSnapPrimary:  ui.NewSignal(true),

		PolishModalOpen:   ui.NewSignal(false),
		PolishPunctSpace:  ui.NewSignal(true),
		PolishDropExclaim: ui.NewSignal(false),
		PolishPangu:       ui.NewSignal(true),
		PolishSDH:         ui.NewSignal(true),
		PolishDualSpeaker: ui.NewSignal(true),
		PolishWidthEllip:  ui.NewSignal(true),
		PolishAutoBreak:   ui.NewSignal(true),
		PolishAutoSplit:   ui.NewSignal(false),
		PolishMaxZH:       ui.NewSignal(16.0),
		PolishMaxEN:       ui.NewSignal(42.0),

		IOModalOpen:       ui.NewSignal(false),
		IOActiveMode:      ui.NewSignal(0),
		IOImportPath:      ui.NewSignal(""),
		IOExportPath:      ui.NewSignal(""),
		IOPasteText:       ui.NewSignal(""),
		IOTargetFmt:       ui.NewSignal(1), // Default quick convert to canonical 16:9 SRT
		IOKeepHTML:        ui.NewSignal(true),
		IOMergeBiling:     ui.NewSignal(true),
		IOUTF8BOM:         ui.NewSignal(true),
		IOPreviewText:     ui.NewSignal(""),
		BatchOutDir:       ui.NewSignal("exports/batch_release"),
		BatchFmtASS:       ui.NewSignal(true),
		BatchFmtSUP:       ui.NewSignal(true),
		BatchFmtSRT:       ui.NewSignal(true),
		BatchFmtVTT:       ui.NewSignal(false),
		BatchRes720p:      ui.NewSignal(true),
		BatchRes1080p:     ui.NewSignal(true),
		BatchRes4K:        ui.NewSignal(true),
		BatchRangeSDR:     ui.NewSignal(true),
		BatchRangeHDR:     ui.NewSignal(false),
		BatchStyleCurrent: ui.NewSignal(true),
		BatchStyleZHEn:    ui.NewSignal(false),
		BatchStyleZHJa:    ui.NewSignal(false),
		BatchStyleZHOnly:  ui.NewSignal(false),
		BatchIncludeTC:    ui.NewSignal(false),
		BatchLastSummary:  ui.NewSignal("选择要保存的字幕版本"),
		BatchProfileName:  ui.NewSignal("影视网发布"),
		ExportProfiles:    ui.NewSignalFunc(loadExportProfiles(filepath.Join(dataDir, "export_profiles.json")), func(_, _ []ExportProfile) bool { return false }),
		BatchTasks:        ui.NewSignalFunc([]BatchTask(nil), func(_, _ []BatchTask) bool { return false }),

		ShiftModalOpen:     ui.NewSignal(false),
		ShiftAmount:        ui.NewSignal("500"),
		ShiftUnit:          ui.NewSignal(0),
		ShiftBackward:      ui.NewSignal(false),
		ShiftSelMode:       ui.NewSignal("all"),
		ShiftBoundMode:     ui.NewSignal("both"),
		TPPModalOpen:       ui.NewSignal(false),
		TPPEnableLead:      ui.NewSignal(true),
		TPPLeadIn:          ui.NewSignal(50.0),
		TPPLeadOut:         ui.NewSignal(120.0),
		TPPEnableGap:       ui.NewSignal(true),
		TPPGap:             ui.NewSignal(280.0),
		TPPBias:            ui.NewSignal(0.8),
		TPPEnableKF:        ui.NewSignal(true),
		TPPKFBefore:        ui.NewSignal(120.0),
		TPPKFAfter:         ui.NewSignal(160.0),
		SelectModalOpen:    ui.NewSignal(false),
		SelectPattern:      ui.NewSignal(""),
		SelectRegex:        ui.NewSignal(false),
		SelectField:        ui.NewSignal("text"),
		SelectAction:       ui.NewSignal("set"),
		SelectMaxDurMS:     ui.NewSignal("0"),
		SelectMinCPS:       ui.NewSignal("0"),
		SelectOnlyComments: ui.NewSignal(false),
		TransModalOpen:     ui.NewSignal(false),
		TransOriginal:      ui.NewSignal(ass.StripTags(doc.Events[0].RawText)),
		TransDraft:         ui.NewSignal(""),
		TransKeepBilingual: ui.NewSignal(false),
		TSOrgX:             ui.NewSignal(960.0),
		TSOrgY:             ui.NewSignal(540.0),
		TSScaleX:           ui.NewSignal(100.0),
		TSScaleY:           ui.NewSignal(100.0),
		VideoZoom:          ui.NewSignal(1.0),
		VideoPanX:          ui.NewSignal(0.0),
		VideoPanY:          ui.NewSignal(0.0),
		PadModalOpen:       ui.NewSignal(false),
		VideoPadMode:       ui.NewSignal("none"),
		VideoPadTopPx:      ui.NewSignal(0.0),
		VideoPadBottomPx:   ui.NewSignal(0.0),
		VideoPadSummary:    ui.NewSignal("原画"),
		ScriptModalOpen:    ui.NewSignal(false),
		ScriptPlayResX:     ui.NewSignal("1920"),
		ScriptPlayResY:     ui.NewSignal("1080"),
		ScriptLayoutResX:   ui.NewSignal("1920"),
		ScriptLayoutResY:   ui.NewSignal("1080"),
		ScriptYCbCrMatrix:  ui.NewSignal("TV.709"),
		ResSyncWarning:     ui.NewSignal(""),
		RetimeSrcStart:     ui.NewSignal(ass.FormatTimestamp(doc.Events[0].StartMS)),
		RetimeSrcEnd:       ui.NewSignal(ass.FormatTimestamp(doc.Events[len(doc.Events)-1].EndMS)),
		RetimeDstStart:     ui.NewSignal(ass.FormatTimestamp(doc.Events[0].StartMS)),
		RetimeDstEnd:       ui.NewSignal(ass.FormatTimestamp(doc.Events[len(doc.Events)-1].EndMS)),

		SelectedID:      ui.NewSignal(doc.Events[0].ID),
		SelectedSet:     ui.NewSet(doc.Events[0].ID),
		IsPlaying:       ui.NewSignal(false),
		CurrentMS:       ui.NewSignal(doc.Events[0].StartMS + 400),
		FilterMode:      ui.NewSignal("all"),
		ShowTracks:      ui.NewSignal(false),
		ShowTags:        ui.NewSignal(false),
		AudioViewMode:   ui.NewSignal("hybrid"),
		WaveZoom:        ui.NewSignal(2.0),
		KaraokeMode:     ui.NewSignal(false),
		OnnxSnap:        ui.NewSignal(true),
		SoftNewlineMode: ui.NewSignal(false),
		EditText:        ui.NewSignal(doc.Events[0].RawText),
		EditStartStr:    ui.NewSignal(ass.FormatTimestamp(doc.Events[0].StartMS)),
		EditEndStr:      ui.NewSignal(ass.FormatTimestamp(doc.Events[0].EndMS)),
		EditStyle:       ui.NewSignal(doc.Events[0].Style),
		EditActor:       ui.NewSignal(doc.Events[0].Actor),
		EditLayer:       ui.NewSignal(fmt.Sprintf("L%d", doc.Events[0].Layer)),
		editOrigID:      doc.Events[0].ID,
		editOrigText:    doc.Events[0].RawText,
		ActiveLineCPS:   ui.NewSignal(fx.ComputeLineCPS(doc.Events[0])),
		Rows:            ui.NewSignalFunc([]EventRow(nil), func(_, _ []EventRow) bool { return false }),
		QCIssues:        ui.NewSignalFunc([]fx.QCIssue(nil), func(_, _ []fx.QCIssue) bool { return false }),

		TableSort:       ui.NewSignal(ui.SortOrder{}),
		InlineFindOpen:  ui.NewSignal(false),
		InlineFindQuery: ui.NewSignal(""),
		InlineFindIndex: ui.NewSignal(0),
		StylePrimaryCol: ui.NewSignal(ASSColorToStyle(doc.Styles[0].PrimaryColour)),
		StyleOutlineCol: ui.NewSignal(ASSColorToStyle(doc.Styles[0].OutlineColour)),
		lastVideoFrame:  -1,

		FindModalOpen:     ui.NewSignal(false),
		FindQuery:         ui.NewSignal(""),
		FindReplacement:   ui.NewSignal(""),
		FindRegex:         ui.NewSignal(false),
		FindScope:         ui.NewSignal("text"),
		StyleModalOpen:    ui.NewSignal(false),
		StyleSelectedName: ui.NewSignal("Default"),
		StyleFontName:     ui.NewSignal(doc.Styles[0].Fontname),
		StyleFontSize:     ui.NewSignal(doc.Styles[0].Fontsize),
		StyleOutline:      ui.NewSignal(doc.Styles[0].Outline),
		StyleShadow:       ui.NewSignal(doc.Styles[0].Shadow),
		StyleAlignment:    ui.NewSignal(doc.Styles[0].Alignment),
		StyleBold:         ui.NewSignal(doc.Styles[0].Bold != 0),
		StyleItalic:       ui.NewSignal(doc.Styles[0].Italic != 0),
		StyleBorderStyle:  ui.NewSignal(doc.Styles[0].BorderStyle),
		StyleEncoding:     ui.NewSignal(doc.Styles[0].Encoding),
		StylePrimaryColor: ui.NewSignal(doc.Styles[0].PrimaryColour),
		StyleOutlineColor: ui.NewSignal(doc.Styles[0].OutlineColour),
		StyleScaleX:       ui.NewSignal(doc.Styles[0].ScaleX),
		StyleScaleY:       ui.NewSignal(doc.Styles[0].ScaleY),
		StyleSpacing:      ui.NewSignal(doc.Styles[0].Spacing),

		TSTool:         ui.NewSignal(0),
		FXFontSize:     ui.NewSignal(56.0),
		FXBorder:       ui.NewSignal(2.5),
		FXBlur:         ui.NewSignal(2.0),
		FXRotateZ:      ui.NewSignal(0.0),
		FXFadeIn:       ui.NewSignal(250.0),
		FXFadeOut:      ui.NewSignal(250.0),
		FXGlowOn:       ui.NewSignal(true),
		MotionCurveIdx: ui.NewSignal(0),
		MotionDurMS:    ui.NewSignal(320.0),
		TSPosX:         ui.NewSignal(960.0),
		TSPosY:         ui.NewSignal(540.0),
		QuadCorners:    [4][2]float64{{680, 420}, {1240, 400}, {1220, 620}, {660, 640}},
		ClipRect:       [4]float64{320, 220, 1600, 860},
		EyedropperASS:  ui.NewSignal("&HFFFFFF&"),
		EyedropperHex:  ui.NewSignal("#FFFFFF"),
		ActiveHandle:   -1,

		SUPProfile:        ui.NewSignal(int(pgs.ProfileScenaristDirectMux)),
		SUPHDRScale:       ui.NewSignal(72.0),
		SUPMaxBitrate:     ui.NewSignal(12000.0),
		SUPForbidZero:     ui.NewSignal(true),
		SUPPaletteAnim:    ui.NewSignal(true),
		SUPDither:         ui.NewSignal(false),
		SUPPESOffset:      ui.NewSignal("01:00:00:00"),
		SUPSplitCurtain:   ui.NewSignal(50.0),
		SUPAutoFixed:      ui.NewSignal(false),
		SUPReport:         ui.NewSignal[*pgs.VerifyReport](nil),
		SUPInspectSummary: ui.NewSignal("拖入 SUP 文件即可检查其他字幕"),

		LuaSelectedIdx: ui.NewSignal(0),
		LuaBlurParam:   ui.NewSignal(2.5),
		LuaModeParam:   ui.NewSignal("syl"),
		LuaBDCheck:     ui.NewSignal(true),

		ASRModelID:       ui.NewSignal("qwen3-asr-0.6b-int8"),
		ASRContextPrompt: ui.NewSignal(""),
		ASRLocalEndpoint: ui.NewSignal(""),
		ASRVAD:           ui.NewSignal(true),

		ASRKeyframe: ui.NewSignal(true),
		ASRDiarize:  ui.NewSignal(false),
		ASRKaraoke:  ui.NewSignal(false),

		ASRProgress: ui.NewSignal(0.0),
		ASRStage:    ui.NewSignal("选择带有对白的视频"),
		ASRSegments: ui.NewSignalFunc([]asr.TranscriptSegment(nil), func(_, _ []asr.TranscriptSegment) bool { return false }),
		ASRRunning:  ui.NewSignal(false),

		CopilotEndpoint: ui.NewSignal("http://127.0.0.1:11434/v1"),
		CopilotModel:    ui.NewSignal("qwen2.5vl:7b"),
		CopilotAPIKey:   ui.NewSignal(""),

		MCPAddr:     ui.NewSignal("127.0.0.1:7410"),
		MCPEnabled:  ui.NewSignal(false),
		MCPStatus:   ui.NewSignal("未连接"),
		MCPAuditLog: ui.NewSignalFunc([]string(nil), func(_, _ []string) bool { return false }),
		Autosave:    ass.NewAutosaveManager(filepath.Join(dataDir, "autosave"), 12),
	}

	st.CheckVideoScriptSync()
	st.RefreshDerived()
	st.RefreshVideoFrame()
	return st
}

func (s *Store) Close() {
	select {
	case <-s.closing:
		return
	default:
		close(s.closing)
	}
	if s.previewCancel != nil {
		s.previewCancel()
	}
	if s.mediaCancel != nil {
		s.mediaCancel()
	}
	if s.asrCancel != nil {
		s.asrCancel()
	}
	s.StopPlayback()
	s.StopMCPServer()
	if s.activeAudioPlayer != nil {
		s.activeAudioPlayer.Close()
	}
	if s.Video != nil {
		_ = s.Video.Close()
	}
	if s.Renderer != nil {
		_ = s.Renderer.Close()
	}
	if s.Lua != nil {
		_ = s.Lua.Close()
	}
}

func (s *Store) Notify(msg string) {
	s.ToastText.Set(msg)
}

func (s *Store) RefreshDerived() {
	if s.reportRevision != s.Doc.Version {
		s.SUPReport.Set(nil)
		s.SUPDisplaySets = nil
	}
	s.publishPlaybackDoc()
	fps := s.Video.Meta().FPS()
	issues := fx.RunQC(s.Doc, fps)
	s.QCIssues.Set(issues)
	s.FansubIssues.Set(ass.LintFansubDocument(s.Doc, s.ActiveSubRangeMode(), s.ActiveFilterEngine()))
	s.TextIssues.Set(ass.CheckSubtitleTextQuality(s.Doc, int(s.PolishMaxZH.Peek()), int(s.PolishMaxEN.Peek())))

	issueByID := map[uint64]fx.QCIssue{}
	for _, iss := range issues {
		issueByID[iss.EventID] = iss
	}
	bdErrByID := map[uint64]bool{}
	if rep := s.SUPReport.Peek(); rep != nil && !rep.Passed {
		for _, iss := range rep.Issues {
			for _, id := range iss.EventIDs {
				bdErrByID[id] = true
			}
		}
	}

	// Build arch1t3cht Line Folding lookup maps
	foldFirst := map[uint64]*ass.FoldGroup{}
	foldHidden := map[uint64]bool{}
	for i := range s.Folds {
		fg := &s.Folds[i]
		if len(fg.EventIDs) == 0 {
			continue
		}
		foldFirst[fg.EventIDs[0]] = fg
		if fg.Collapsed {
			for _, id := range fg.EventIDs[1:] {
				foldHidden[id] = true
			}
		}
	}

	filter := s.FilterMode.Peek()
	rows := make([]EventRow, 0, len(s.Doc.Events))
	for i, ev := range s.Doc.Events {
		if foldHidden[ev.ID] {
			continue
		}
		_, hasQC := issueByID[ev.ID]
		hasBD := bdErrByID[ev.ID]
		isFX := ev.Style != "Default" && ev.Style != "ASR_Track"

		switch filter {
		case "dialogue":
			if isFX {
				continue
			}
		case "fx":
			if !isFX {
				continue
			}
		case "warn":
			if !hasQC && !hasBD {
				continue
			}
		}

		status := "正常"
		if ev.IsComment {
			status = "注释"
		} else if hasBD {
			status = "母版超限"
		} else if hasQC {
			status = qcStatusLabel(issueByID[ev.ID].Code)
		}
		frames := max(1, int(float64(ev.DurationMS())*fps/1000.0))
		cps := fx.ComputeLineCPS(ev)

		row := EventRow{
			Index:      i + 1,
			ID:         ev.ID,
			IsComment:  ev.IsComment,
			Layer:      ev.Layer,
			StartMS:    ev.StartMS,
			EndMS:      ev.EndMS,
			Style:      ev.Style,
			Actor:      ev.Actor,
			RawText:    ev.RawText,
			Frames:     frames,
			CPS:        cps,
			StatusTag:  status,
			HasWarning: hasQC,
			HasBDError: hasBD,
		}
		if fg := foldFirst[ev.ID]; fg != nil {
			row.IsFoldHeader = true
			row.FoldID = fg.ID
			row.FoldCount = len(fg.EventIDs)
			row.FoldCollapsed = fg.Collapsed
			if fg.Collapsed {
				row.RawText = fmt.Sprintf("[%s · 已折叠 %d 行] %s", fg.Name, len(fg.EventIDs), ev.RawText)
			}
		}
		rows = append(rows, row)
	}
	sortEventRows(rows, s.TableSort.Peek())
	s.Rows.Set(rows)
	if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
		s.editLiveDirty = false
		s.editOrigID = ev.ID
		s.editOrigText = ev.RawText
		if s.EditText.Peek() != ev.RawText {
			s.EditText.Set(ev.RawText)
		}
		s.SyncActiveEventMetaSignals(ev)
	}
	s.IsDirty.Set(s.Doc.Version != s.savedRevision)
	s.DocVersion.Update(func(v int) int { return v + 1 })
}

func (s *Store) SelectEvent(id uint64) {
	s.FlushActiveEdit()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return
	}
	s.SelectedID.Set(id)
	s.CurrentMS.Set((ev.StartMS + ev.EndMS) / 2)
	s.editLiveDirty = false
	s.editOrigID = ev.ID
	s.editOrigText = ev.RawText
	s.EditText.Set(ev.RawText)
	s.SyncActiveEventMetaSignals(ev)
	if x, y, ok := ass.ExtractPos(ev.RawText); ok {
		s.TSPosX.Set(x)
		s.TSPosY.Set(y)
	}
	s.RefreshVideoFrame()
}

// 拖动期间只保留一个解码任务。任务结束后重新读取播放头，略过中间位置。
func (s *Store) requestVideoFrame(video *media.VideoDecoder, fi int64) {
	if s.frameRequest == video {
		return
	}
	s.frameRequest = video
	go func() {
		_, err := video.DecodeFrame(fi)
		s.DispatchUI(func() {
			if s.frameRequest != video {
				return
			}
			s.frameRequest = nil
			if s.Video != video || s.IsPlaying.Peek() {
				return
			}
			if err != nil && !errors.Is(err, context.Canceled) && video.Meta().FrameIndexAt(s.CurrentMS.Peek()) == fi {
				s.Notify("视频解码失败 · " + err.Error())
				return
			}
			s.RefreshVideoFrame()
		})
	}()
}

func (s *Store) hasUI() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.uiCtx != nil
}

func (s *Store) RefreshVideoFrame() {
	if s.Video == nil || s.VideoBitmap == nil {
		return
	}
	ms := s.CurrentMS.Peek()
	fi := s.Video.Meta().FrameIndexAt(ms)
	if fi != s.lastVideoFrame || s.lastYUV == nil {
		yuv := s.Video.CachedFrame(fi)
		var err error
		if yuv == nil {
			if s.Video.IsFile() && s.hasUI() {
				s.requestVideoFrame(s.Video, fi)
				return
			}
			yuv, err = s.Video.DecodeFrame(fi)
		}
		if err != nil || yuv == nil {
			s.lastYUV = nil
			s.VideoBitmap.Update(image.NewRGBA(image.Rect(0, 0, 640, 360)))
			s.SubBitmap.Update(image.NewRGBA(image.Rect(0, 0, 640, 360)))
			s.Notify(fmt.Sprintf("视频解码失败 · %v", err))
			return
		}
		s.lastYUV = yuv
		s.lastVideoFrame = fi
		s.VideoBitmap.UpdateYUV(&ui.YUVImage{
			Format:  ui.I420,
			Width:   yuv.Width,
			Height:  yuv.Height,
			Planes:  [3][]byte{yuv.Y, yuv.U, yuv.V},
			Strides: [3]int{yuv.StrideY, yuv.StrideUV, yuv.StrideUV},
			Matrix:  ui.BT709,
		})
	}
	if s.Renderer != nil && s.SubBitmap != nil {
		renderDoc := s.Doc
		renderMS := ms
		if key := s.PreviewPresetKey.Peek(); key != "" {
			if strings.HasPrefix(key, "custom:") {
				if tpl, ok := s.FindCustomTemplate(strings.TrimPrefix(key, "custom:")); ok {
					renderDoc = ass.BuildCustomTemplatePreviewDoc(tpl, s.ActiveBilingualPreset(), s.ActiveSubRangeMode(), s.SUPHDRScale.Peek()/100.0)
				}
			} else {
				baseTxt := ""
				customTxt := s.CustomPreviewTxt.Peek()
				if zh := strings.TrimSpace(customTxt["zh"]); zh != "" {
					baseTxt = zh
				} else if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
					baseTxt = ass.StripTags(ev.RawText)
				}
				renderDoc = ass.BuildNonDestructivePreviewDoc(key, s.ActiveBilingualPreset(), s.ActiveSubRangeMode(), s.SUPHDRScale.Peek()/100.0, baseTxt)
			}
			renderMS = 900
		}
		subW, subH := 640, 360
		if s.lastYUV != nil && s.lastYUV.Width > 0 && s.lastYUV.Height > 0 {
			subW, subH = s.lastYUV.Width, s.lastYUV.Height
		}
		if rgba, err := s.Renderer.RenderCanvasRGBA(renderDoc, renderMS, subW, subH); err == nil {
			s.SubBitmap.Update(&image.RGBA{
				Pix:    rgba,
				Stride: subW * 4,
				Rect:   image.Rect(0, 0, subW, subH),
			})
		} else {
			s.SubBitmap.Update(image.NewRGBA(image.Rect(0, 0, subW, subH)))
			s.Notify(err.Error())
		}
	}
}

func (s *Store) UpdateActiveText(newText string) {
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil || ev.RawText == newText {
		return
	}
	_ = s.History.Commit(s.Doc, "编辑文本", func(d *ass.Document) error {
		if _, target := d.FindEventByID(id); target != nil {
			target.RawText = newText
		}
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
}

// PreviewActiveEventBoundary updates the active line's boundary live during a drag gesture
// without pushing redundant entries onto the Undo stack (call CommitActiveEventBoundary on release).
func (s *Store) PreviewActiveEventBoundary(ms int64, isEnd bool) {
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return
	}
	changed := false
	if isEnd {
		if ms > ev.StartMS+80 && ev.EndMS != ms {
			ev.EndMS = ms
			changed = true
		}
	} else {
		if ms < ev.EndMS-80 && ev.StartMS != ms {
			ev.StartMS = ms
			changed = true
		}
	}
	if changed {
		s.Doc.TouchEvent()
		s.publishPlaybackDoc()
		s.DocVersion.Update(func(v int) int { return v + 1 })
	}
}

// CommitActiveEventBoundary records a coalesced drag gesture as a single Undo history entry.
func (s *Store) CommitActiveEventBoundary(origStartMS, origEndMS int64) {
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return
	}
	finalStart, finalEnd := ev.StartMS, ev.EndMS
	if finalStart == origStartMS && finalEnd == origEndMS {
		return
	}
	// Restore original before History.Commit snapshots pre-state, then apply final bounds
	ev.StartMS, ev.EndMS = origStartMS, origEndMS
	_ = s.History.Commit(s.Doc, "调整时间轴", func(d *ass.Document) error {
		if _, target := d.FindEventByID(id); target != nil {
			target.StartMS = finalStart
			target.EndMS = finalEnd
		}
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("已更新行时间 → %s ~ %s", ass.FormatTimestamp(finalStart), ass.FormatTimestamp(finalEnd)))
}

func (s *Store) SetActiveEventBoundary(ms int64, isEnd bool) {
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return
	}
	_ = s.History.Commit(s.Doc, "调整时间轴", func(d *ass.Document) error {
		_, target := d.FindEventByID(id)
		if target == nil {
			return nil
		}
		if isEnd {
			if ms > target.StartMS+80 {
				target.EndMS = ms
			}
		} else {
			if ms < target.EndMS-80 {
				target.StartMS = ms
			}
		}
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("已更新行时间 → %s", ass.FormatTimestamp(ms)))
}

func (s *Store) reconcileSelectionAfterHistory() {
	id := s.SelectedID.Peek()
	if _, ev := s.Doc.FindEventByID(id); ev != nil {
		s.editOrigID = ev.ID
		s.editOrigText = ev.RawText
		s.EditText.Set(ev.RawText)
		s.SyncActiveEventMetaSignals(ev)
		return
	}
	if len(s.Doc.Events) > 0 {
		first := s.Doc.Events[0]
		s.SelectedSet.Clear()
		s.SelectedSet.Add(first.ID)
		s.SelectedID.Set(first.ID)
		s.editOrigID = first.ID
		s.editOrigText = first.RawText
		s.EditText.Set(first.RawText)
		s.SyncActiveEventMetaSignals(first)
	} else {
		s.SelectedSet.Clear()
		s.SelectedID.Set(0)
		s.editOrigID = 0
		s.editOrigText = ""
		s.EditText.Set("")
		s.SyncActiveEventMetaSignals(nil)
	}
}

func (s *Store) Undo() {
	s.FlushActiveEdit()
	if label, ok := s.History.Undo(s.Doc); ok {
		s.reconcileSelectionAfterHistory()
		s.RefreshDerived()
		s.RefreshVideoFrame()
		s.Notify("已撤销 · " + label)
	}
}

func (s *Store) Redo() {
	if label, ok := s.History.Redo(s.Doc); ok {
		s.reconcileSelectionAfterHistory()
		s.RefreshDerived()
		s.RefreshVideoFrame()
		s.Notify("已重做 · " + label)
	}
}

func auditionRange(mode string, start, end int64) (int64, int64) {
	switch mode {
	case "Q":
		return max(0, start-500), start
	case "W":
		return start, min(end, start+500)
	case "E":
		return max(start, end-500), end
	case "R":
		return end, end + 500
	default:
		return start, end
	}
}

func (s *Store) AuditionSnippet(mode string) {
	_, ev := s.Doc.FindEventByID(s.SelectedID.Peek())
	if ev == nil || s.Audio == nil {
		return
	}
	t0, t1 := auditionRange(mode, ev.StartMS, ev.EndMS)
	s.Listen(t0, t1)
}

func (s *Store) Listen(t0, t1 int64) {
	if s.Audio == nil || t1 <= t0 {
		return
	}
	s.StopPlayback()
	s.mu.Lock()
	dec := media.NewSegmentPCMDecoder(s.Audio, t0, t1)
	pl := audio.NewPlayer(dec)
	s.activeAudioPlayer = pl
	s.mu.Unlock()
	pl.Play()
	s.Notify(fmt.Sprintf("试听 %s – %s", ass.FormatTimestamp(t0), ass.FormatTimestamp(t1)))
}

// ApplyNativeFX applies the live FX Inspector settings to all selected subtitle lines.
func (s *Store) ApplyNativeFX(kind string) {
	if kind == "sushi" {
		s.chooseReferenceAudio()
		return
	}
	s.FlushActiveEdit()
	if kind == "fonts" {
		usages := fx.AnalyzeFonts(s.Doc)
		s.FontUsages.Set(usages)
		missing := 0
		missingGlyphs := 0
		totalGlyphs := 0
		for _, u := range usages {
			totalGlyphs += u.UniqueGlyphs
			missingGlyphs += len(u.MissingGlyphs)
			if u.Missing {
				missing++
			}
		}
		s.Notify(fmt.Sprintf("%d 个字体，%d 个字符 · 缺少 %d 个字体和 %d 个字形", len(usages), totalGlyphs, missing, missingGlyphs))
		return
	}
	id := s.SelectedID.Peek()
	sel := s.ActiveTargetIDs()
	var msg string
	_ = s.History.Commit(s.Doc, "应用原生 FX: "+kind, func(d *ass.Document) error {
		switch kind {
		case "glow":
			n := fx.ApplyBlurAndGlow(d, sel, s.FXBlur.Peek(), s.FXBorder.Peek()+1.5, "#38BDF8")
			msg = fmt.Sprintf("已为 %d 组字幕添加柔光", n)
		case "colorize":
			n := fx.ApplyColorizeGradient(d, sel, "#F8FAFC", "#38BDF8")
			msg = fmt.Sprintf("已为 %d 行添加渐变", n)
		case "fade":
			n := fx.ApplyFadeWorks(d, sel, int(s.FXFadeIn.Peek()), int(s.FXFadeOut.Peek()))
			msg = fmt.Sprintf("淡入 %d 毫秒，淡出 %d 毫秒 · 共 %d 行", int(s.FXFadeIn.Peek()), int(s.FXFadeOut.Peek()), n)
		case "hydra":
			n := fx.ApplyHYDRA(d, sel, map[string]string{
				"pos":  fmt.Sprintf("(%.0f,%.0f)", s.TSPosX.Peek(), s.TSPosY.Peek()),
				"fs":   fmt.Sprintf("%.0f", s.FXFontSize.Peek()),
				"bord": fmt.Sprintf("%.1f", s.FXBorder.Peek()),
				"blur": fmt.Sprintf("%.1f", s.FXBlur.Peek()),
				"frz":  fmt.Sprintf("%.0f", s.FXRotateZ.Peek()),
			})
			msg = fmt.Sprintf("已调整 %d 行的样式", n)
		case "fbf":
			n := fx.BakeFBF(d, sel, s.Video.Meta().FPS())
			msg = fmt.Sprintf("已将 %d 行转为逐帧字幕", n)
		case "cleanup":
			n := fx.ScriptCleanup(d)
			msg = fmt.Sprintf("已清理 %d 处标签或空行", n)
		case "centertimes":
			n := fx.CenterTimes(d, s.Video.Meta().FPS())
			msg = fmt.Sprintf("已将 %d 行对齐到帧中点", n)
		case "snapkf":
			n := fx.SnapToKeyframes(d, s.Video.Meta().KeyframesMS, 250)
			msg = fmt.Sprintf("已将 %d 处起止时间对齐到关键帧", n)
		case "typewriter":
			n := fx.ApplyTypewriter(d, sel, 55)
			msg = fmt.Sprintf("打字机逐字显现已应用至 %d 行", n)
		case "rgb_glitch":
			n := fx.ApplyRGBGlitch(d, sel, 4.5)
			msg = fmt.Sprintf("已为 %d 组字幕添加色彩分离", n)
		case "neon_pulse":
			n := fx.ApplyNeonPulse(d, sel, "#38BDF8")
			msg = fmt.Sprintf("已生成 %d 组呼吸光效", n)
		case "clip_wipe":
			n := fx.ApplyClipWipe(d, sel, 450)
			msg = fmt.Sprintf("矢量 \\clip 卷帘擦除已应用至 %d 行", n)
		case "karaoke_sparkle":
			n := fx.ApplyKaraokeSparkleFX(d, sel, "#38BDF8")
			msg = fmt.Sprintf("已生成 %d 颗星光", n)
		case "split_bilingual":
			n := fx.SplitBilingual(d, sel, "Default", "Secondary_Sub")
			msg = fmt.Sprintf("双语自动拆轨完成：已拆分 %d 行双语字幕", n)
		}
		return nil
	})
	if _, ev := s.Doc.FindEventByID(id); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	if msg != "" {
		s.Notify(msg)
	}
}

func (s *Store) CurrentPGOptions(autoFix bool) pgs.EncodeOptions {
	prof := pgs.ComplianceProfile(s.SUPProfile.Peek())
	opt := pgs.DefaultScenaristDirectOptions()
	if prof == pgs.ProfileScenaristSafe {
		opt = pgs.DefaultScenaristSafeOptions()
	} else {
		opt.Profile = prof
		if prof == pgs.ProfileStreaming4KSUP {
			opt.CanvasWidth, opt.CanvasHeight = 3840, 2160
		}
	}
	opt.MaxBitrateKbps = int(s.SUPMaxBitrate.Peek())
	opt.ForbidIndexZero = s.SUPForbidZero.Peek()
	opt.PaletteAnim = s.SUPPaletteAnim.Peek()
	opt.Dither = s.SUPDither.Peek()
	opt.PESOffsetTC = s.SUPPESOffset.Peek()
	opt.AutoFix = autoFix
	s.syncColorMatrixToPGOptions(&opt)
	return opt
}

func (s *Store) setMasteringReport(sets []pgs.DisplaySet, rep *pgs.VerifyReport, opt pgs.EncodeOptions) {
	s.reportRevision = s.Doc.Version
	s.reportOptions = opt
	s.reportMode = s.Renderer.FilterMode()
	s.SUPDisplaySets = sets
	s.SUPInspectSummary.Set("拖入 SUP 文件即可检查其他字幕")
	s.SUPReport.Set(rep)
	s.SUPAutoFixed.Set(opt.AutoFix && rep != nil && rep.Passed)
}

func (s *Store) InvalidateMasteringOptions() {
	if s.SUPReport.Peek() != nil && (s.reportOptions != s.CurrentPGOptions(s.reportOptions.AutoFix) || s.reportMode != s.Renderer.FilterMode()) {
		s.SUPReport.Set(nil)
		s.SUPDisplaySets = nil
		s.SUPAutoFixed.Set(false)
	}
}

// RunScenaristCheck executes the full streaming PGS encoder + Virtual Scenarist Verifier.
func (s *Store) RunScenaristCheck(autoFix bool) {
	s.FlushActiveEdit()
	s.SUPReport.Set(nil)
	s.SUPDisplaySets = nil
	opt := s.CurrentPGOptions(autoFix)
	sets, rep, err := pgs.EncodeDocument(s.Doc, s.Renderer, pgs.FastGoQuantizer{}, opt)
	if err != nil {
		s.Notify("无法检查母版 · " + err.Error())
		return
	}
	s.setMasteringReport(sets, rep, opt)
	s.RefreshDerived()
	if rep.Passed {
		s.Notify(fmt.Sprintf("检查通过 · %d 次画面更新，峰值 %d kbps", rep.DisplaySetCount, rep.PeakBitrateKbps))
	} else {
		s.Notify(fmt.Sprintf("有 %d 项待处理 · 峰值 %d kbps", len(rep.Issues), rep.PeakBitrateKbps))
	}
}

// ExportScenaristBundle writes .sup + .pes + .mui to outDir.
func (s *Store) ExportScenaristBundle(outDir string) error {
	base := strings.TrimSuffix(filepath.Base(s.ProjectTitle.Peek()), filepath.Ext(s.ProjectTitle.Peek()))
	if base == "" {
		base = "subforge_out"
	}
	_, err := s.ExportSingleSUPFile(filepath.Join(outDir, base+".sup"), true)
	return err
}

func (s *Store) realAudio() *media.AudioTrack {
	if s.Audio == nil || s.Audio == s.demoAudio || len(s.Audio.Samples) == 0 {
		return nil
	}
	return s.Audio
}

func (s *Store) CancelASR() {
	if !s.ASRRunning.Peek() {
		return
	}
	if s.asrCancel != nil {
		s.asrCancel()
		s.asrCancel = nil
	}
	s.ASRRunning.Set(false)
	s.ASRStage.Set("已停止")
}

func (s *Store) RunLocalASR() {
	if s.ASRRunning.Peek() {
		return
	}
	track := s.realAudio()
	if track == nil {
		s.ASRStage.Set("请先打开含音轨的视频")
		s.Notify(s.ASRStage.Peek())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.asrCancel = cancel
	s.ASRRunning.Set(true)
	s.ASRProgress.Set(0)
	s.ASRStage.Set("正在分析音轨…")
	doc := s.Doc
	opt := asr.TranscribeOptions{ModelID: s.ASRModelID.Peek(), Device: asr.DeviceCPU, EnableVAD: s.ASRVAD.Peek(), EnableDiarize: s.ASRDiarize.Peek(), WordTimestamps: s.ASRKaraoke.Peek(), Prompt: s.ASRContextPrompt.Peek(), LocalEndpoint: strings.TrimSpace(s.ASRLocalEndpoint.Peek()), TargetStyle: "ASR_Track"}
	active := func() bool { return ctx.Err() == nil && s.Doc == doc && s.Audio == track }
	go func() {
		segs, err := s.ASR.Transcribe(ctx, track.Samples, track.SampleRate, opt, func(stage string, pct float64) {
			s.DispatchUI(func() {
				if active() {
					s.ASRStage.Set(stage)
					s.ASRProgress.Set(pct)
				}
			})
		})
		s.DispatchUI(func() {
			if !active() {
				return
			}
			cancel()
			s.asrCancel = nil
			s.ASRRunning.Set(false)
			if err != nil {
				s.ASRStage.Set("识别失败")
				s.Notify(err.Error())
				return
			}
			s.ASRProgress.Set(1)
			if len(segs) == 0 {
				s.ASRStage.Set("没有听到清晰的对白")
				return
			}
			s.ASRSegments.Set(segs)
			s.ASRStage.Set(fmt.Sprintf("转写完成，共 %d 段", len(segs)))
		})
	}()
}

// CommitASRToDocument appends reviewed ASR segments as a new editable track in the ASS Document.
func (s *Store) CommitASRToDocument() int {
	s.FlushActiveEdit()
	segs := s.ASRSegments.Peek()
	for _, seg := range segs {
		if strings.TrimSpace(seg.Text) == "" {
			s.Notify("请补全空白转写片段")
			return 0
		}
	}
	if len(segs) == 0 {
		return 0
	}
	opt := asr.TranscribeOptions{
		WordTimestamps: s.ASRKaraoke.Peek(),

		TargetStyle: "ASR_Track",
	}
	if s.ASRKeyframe.Peek() {
		opt.SnapKeyframesMS = s.Video.Meta().KeyframesMS
	}
	newEvents := asr.BuildASSEvents(segs, opt)
	_ = s.History.Commit(s.Doc, "导入本地 ASR 字幕轨", func(d *ass.Document) error {
		hasStyle := false
		for _, st := range d.Styles {
			if st.Name == "ASR_Track" {
				hasStyle = true
				break
			}
		}
		if !hasStyle {
			asrStyle := ass.DefaultStyle()
			asrStyle.Name = "ASR_Track"
			asrStyle.PrimaryColour = "&H00FCE8D6"
			d.Styles = append(d.Styles, asrStyle)
		}
		d.Events = append(d.Events, newEvents...)
		return nil
	})
	s.ASRSegments.Set(nil)
	s.ASRProgress.Set(0)
	s.ASRStage.Set("可以开始转写")
	s.SelectedSet.Replace(newEvents[0].ID)
	s.SelectEvent(newEvents[0].ID)
	s.RefreshDerived()
	s.ActiveTab.Set(0)
	s.Notify(fmt.Sprintf("已添加 %d 条字幕", len(newEvents)))
	return len(newEvents)
}

// RunLuaMacro executes the currently selected Lua Automation 4 macro inside an undoable transaction.
func (s *Store) RunLuaMacro() {
	s.FlushActiveEdit()
	var ids []uint64
	selected := s.ActiveTargetIDs()
	for _, ev := range s.Doc.Events {
		if selected[ev.ID] {
			ids = append(ids, ev.ID)
		}
	}
	var msg string
	err := s.History.Commit(s.Doc, "执行字幕宏", func(d *ass.Document) error {
		var runErr error
		msg, runErr = s.Lua.RunSelected(d, ids, s.LuaSelectedIdx.Peek(), s.LuaModeParam.Peek(), s.LuaBlurParam.Peek())
		return runErr
	})
	if err != nil {
		s.Notify(err.Error())
		return
	}
	s.LuaModalOpen.Set(false)
	s.RefreshDerived()
	if s.LuaBDCheck.Peek() {
		s.StartMastering("", false, false)
	}
	s.RefreshVideoFrame()
	s.Notify(msg)
}

func (s *Store) CommandItems() []command.Item {
	return []command.Item{
		{ID: "file:new", Title: "新建字幕", Detail: "从空白字幕开始", Keywords: "new 新建 工程"},
		{ID: "file:save", Title: "保存", Detail: "Ctrl+S", Keywords: "save 保存"},
		{ID: "file:save_as", Title: "另存为…", Detail: "Ctrl+Shift+A", Keywords: "另存 保存 ass"},
		{ID: "file:recover", Title: "恢复上次自动保存", Detail: "打开最近的备份", Keywords: "恢复 快照 backup"},
		{ID: "pgs:check", Title: "检查母版", Detail: "查看码率和兼容性", Keywords: "pgs 检查 校验 sup"},
		{ID: "tab:timing", Title: "打轴", Detail: "按波形调整字幕时间", Keywords: "timing 轴 波形"},
		{ID: "tab:typeset", Title: "排版", Detail: "调整位置、样式和动效", Keywords: "typeset fx 特效 排版 吸管"},
		{ID: "tab:mastering", Title: "母版", Detail: "检查并导出蓝光字幕", Keywords: "sup pgs 大金 scenarist 过水"},
		{ID: "tab:asr", Title: "语音转写", Detail: "从视频生成字幕", Keywords: "asr ai qwen whisper 语音 mcp"},
		{ID: "file:open_video", Title: "打开视频…", Detail: "Ctrl+Shift+O", Keywords: "open video 打开 视频 片源"},
		{ID: "file:open_sub", Title: "打开字幕…", Detail: "Ctrl+O", Keywords: "open subtitle 打开 字幕 导入"},
		{ID: "modal:batch_export", Title: "批量导出…", Detail: "同时保存多种格式和分辨率", Keywords: "batch export 批量 导出 720p 1080p 4k srt sup"},
		{ID: "modal:video_pad", Title: "视频黑边…", Detail: "在画面上下留出字幕空间", Keywords: "letterbox pad black bar 黑边 16:9 16:10 比例 窄视频"},
		{ID: "pgs:export_sup", Title: "导出蓝光字幕…", Detail: "保存为 SUP 文件", Keywords: "sup pgs 导出 蓝光 图形字幕"},
		{ID: "zh:s2t", Title: "简体转繁体", Detail: "保留字幕样式", Keywords: "s2t 简体 繁体 转换 繁化"},
		{ID: "zh:t2s", Title: "繁体转简体", Detail: "保留字幕样式", Keywords: "t2s 繁体 简体 转换 简化"},
		{ID: "fx:collect_fonts", Title: "打包字体", Detail: "将字体和清单保存到 exports/fonts_pack", Keywords: "font collector 字体 打包 收集"},
		{ID: "modal:bilingual", Title: "合并双语字幕…", Detail: "按时间对齐两种语言", Keywords: "bilingual merge align 双语 合并 对齐 中英 中日"},
		{ID: "modal:polish", Title: "整理字幕…", Detail: "断句、标点、空格和简繁转换", Keywords: "polish punct break 断句 标点 空格 sdh 盘古"},
		{ID: "polish:punct_space", Title: "将标点换成空格", Detail: "处理中文逗号和句号", Keywords: "punct space 标点 空格 逗号 句号"},
		{ID: "polish:autobreak", Title: "自动换行", Detail: "按每行字数限制折行", Keywords: "break wrap 断句 断行 折行"},
		{ID: "tpl:capture", Title: "保存为模板", Detail: "使用所选字幕的样式和文字", Keywords: "custom template 自定义 模板 语种"},
		{ID: "tpl:add_lang_preview", Title: "用所选字幕预览", Detail: "替换模板中的示例文字", Keywords: "custom text preview 预览 文本 语种"},
		{ID: "range:hdr10", Title: "切换到 HDR10", Detail: "使用母版页设置的亮度", Keywords: "hdr hdr10 pq bt2020 压暗"},
		{ID: "range:sdr", Title: "切换到 SDR", Detail: "恢复标准亮度", Keywords: "sdr bt709 提亮 还原"},
		{ID: "range:dual", Title: "导出 HDR 和 SDR 两版字幕", Detail: "保存到 exports 文件夹", Keywords: "dual 双版 hdr sdr export 导出"},
		{ID: "preset:zh_en", Title: "中文在上，英语在下", Detail: "双语样式", Keywords: "上中下英 双语 preset 样式"},
		{ID: "preset:zh_ja", Title: "中文在上，日语在下", Detail: "双语样式", Keywords: "上中下日 双语 preset 样式"},
		{ID: "preset:en_zh", Title: "英语在上，中文在下", Detail: "双语样式", Keywords: "上英下中 双语 preset"},
		{ID: "preset:ja_zh", Title: "日语在上，中文在下", Detail: "双语样式", Keywords: "上日下中 双语 preset"},
		{ID: "fansub:autofix", Title: "修复常见问题", Detail: "检查标签、换行和淡入淡出时间", Keywords: "lint fix 规范 修复 体检"},
		{ID: "mod:transpile", Title: "转换为 libass 标签", Detail: "转换支持的 VSFilterMod 特效", Keywords: "vsfiltermod mod libass 转译 兼容"},
		{ID: "modal:io", Title: "导入和导出…", Detail: "从文件或剪贴板导入，或转换字幕格式", Keywords: "import export convert ass srt vtt lrc 导入 导出 互转 转换"},
		{ID: "edit:sort", Title: "按时间排序", Detail: "按开始时间从早到晚排列", Keywords: "sort order 排序 时间"},
		{ID: "modal:layout", Title: "工作区布局…", Detail: "调整面板位置和显示", Keywords: "layout 布局 拖拽 面板 习惯"},
		{ID: "modal:shift", Title: "调整字幕时间…", Detail: "按毫秒或帧数移动字幕", Keywords: "shift 偏移 时间 帧"},
		{ID: "modal:tpp", Title: "微调时间轴…", Detail: "延长字幕、消除间隔或对齐关键帧", Keywords: "tpp post processor 后处理 前导 关键帧"},
		{ID: "modal:select", Title: "按条件选行…", Detail: "按内容、时长或语速筛选", Keywords: "select 选行 筛选 正则 cps"},
		{ID: "modal:trans", Title: "逐行翻译…", Detail: "对照原文输入译文", Keywords: "translate 翻译 助手 双语"},
		{ID: "edit:join", Title: "合并所选字幕", Detail: "保留每句的换行", Keywords: "join merge 合并"},
		{ID: "modal:style", Title: "管理样式…", Detail: "修改字体、颜色和对齐方式", Keywords: "style 样式 字体 颜色"},
		{ID: "modal:find", Title: "查找和替换…", Detail: "Ctrl+H", Keywords: "find replace 查找 替换 正则"},
		{ID: "modal:script", Title: "脚本属性…", Detail: "调整分辨率、色彩或校准时间轴", Keywords: "script playres layoutres matrix retime 同步 属性 对轴"},
		{ID: "modal:help", Title: "快捷键和手势", Detail: "F1", Keywords: "help shortcut 快捷键 帮助"},
		{ID: "edit:split", Title: "在当前位置切分", Detail: "Ctrl+B", Keywords: "split 切分 拆分"},
		{ID: "edit:dup", Title: "复制当前行", Detail: "Ctrl+D", Keywords: "duplicate 复制 克隆"},
		{ID: "edit:comment", Title: "切换注释", Detail: "Ctrl+/", Keywords: "comment 注释"},
		{ID: "edit:fold", Title: "折叠所选字幕", Detail: "将多行收起为一组", Keywords: "fold 折叠 分组"},
		{ID: "edit:unfold", Title: "全部展开", Detail: "显示折叠的字幕", Keywords: "unfold 展开"},
		{ID: "edit:clean_ai", Title: "清理过短的字幕", Detail: "删除零时长行，合并或延长短句", Keywords: "clean ghost ai 清理 碎轴 幽灵"},
		{ID: "video:sync", Title: "匹配视频参数", Detail: "同步字幕分辨率和色彩", Keywords: "sync 同步 分辨率 色彩"},
		{ID: "video:snap_png", Title: "导出透明 PNG", Detail: "保存当前画面的字幕", Keywords: "png snapshot 截图 透明"},
		{ID: "pgs:autofix", Title: "优化码率", Detail: "检查蓝光字幕，必要时降低动画帧率", Keywords: "autofix 过水 降级"},
		{ID: "pgs:export", Title: "导出母版…", Detail: "同时生成 SUP、PES 和 MUI 文件", Keywords: "export 导出 pes mui sup"},
		{ID: "fx:sushi", Title: "按音轨对轴…", Detail: "选择原片音轨，与当前视频对齐", Keywords: "sushi 声纹 对轴"},
		{ID: "fx:fonts", Title: "检查缺字", Detail: "查看缺失的字体和字符数量", Keywords: "font 字体 缺字"},
		{ID: "fx:cleanup", Title: "清理字幕标签", Detail: "移除冗余标签和空行", Keywords: "cleanup 清理"},
		{ID: "lua:open", Title: "运行脚本…", Detail: "Lua 脚本和歌词模板", Keywords: "lua 脚本 宏"},
		{ID: "edit:undo", Title: "撤销", Detail: "Ctrl+Z", Keywords: "undo 撤销"},
		{ID: "edit:redo", Title: "重做", Detail: "Ctrl+Y", Keywords: "redo 重做"},
	}
}

func (s *Store) ExecuteCommand(id string) {
	switch id {
	case "file:new":
		s.NewBlankProject()
	case "file:save":
		s.SaveFromUI(false)
	case "file:save_as":
		s.SaveFromUI(true)
	case "file:recover":
		s.RecoverSnapshot()
	case "pgs:check":
		s.ActiveTab.Set(2)
		s.StartMastering("", false, false)
	case "tab:timing":
		s.ActiveTab.Set(0)
	case "tab:typeset":
		s.ActiveTab.Set(1)
	case "tab:mastering":
		s.ActiveTab.Set(2)
	case "tab:asr":
		s.ActiveTab.Set(3)
	case "file:open_video":
		s.BrowseOpenVideo()
	case "file:open_sub":
		s.BrowseOpenSubtitle()
	case "modal:batch_export":
		s.OpenBatchExportModal()
	case "modal:video_pad":
		s.PadModalOpen.Set(true)
	case "pgs:export_sup":
		s.BrowseExportSUP(false)
	case "zh:s2t":
		s.ConvertZHScript(true)
	case "zh:t2s":
		s.ConvertZHScript(false)
	case "fx:collect_fonts":
		_, _ = s.ExportCollectedFonts("exports/fonts_pack", false)
	case "modal:bilingual":
		s.BilingualModalOpen.Set(true)
	case "modal:polish":
		s.PolishModalOpen.Set(true)
	case "polish:punct_space":
		s.QuickDialoguePunctToSpace()
	case "polish:autobreak":
		s.QuickAutoBreakLines()
	case "tpl:capture":
		_, _ = s.CaptureSelectionAsCustomTemplate()
	case "tpl:add_lang_preview":
		s.AddSelectedLanguagesToCustomPreviewText()
	case "range:hdr10":
		s.ApplySubtitleRange(ass.RangeHDR10, s.SUPHDRScale.Peek())
	case "range:sdr":
		s.ApplySubtitleRange(ass.RangeSDR, 100)
	case "range:dual":
		if _, _, err := s.ExportDualHDRSDR("exports"); err != nil {
			s.Notify("双版导出失败: " + err.Error())
		}
	case "preset:zh_en":
		s.ApplyBilingualStylePreset(ass.PresetZHTopENBot)
	case "preset:zh_ja":
		s.ApplyBilingualStylePreset(ass.PresetZHTopJABot)
	case "preset:en_zh":
		s.ApplyBilingualStylePreset(ass.PresetENTopZHBot)
	case "preset:ja_zh":
		s.ApplyBilingualStylePreset(ass.PresetJATopZHBot)
	case "fansub:autofix":
		s.RunFansubAutoFix()
	case "mod:transpile":
		s.TranspileModForLibass()
	case "modal:io":
		s.OpenImportConvertModal()
	case "edit:sort":
		s.SortAllEventsChronologically()
	case "modal:layout":
		s.Layout.ModalOpen.Set(true)
	case "modal:shift":
		s.ShiftModalOpen.Set(true)
	case "modal:tpp":
		s.TPPModalOpen.Set(true)
	case "modal:select":
		s.SelectModalOpen.Set(true)
	case "modal:trans":
		s.OpenTranslationAssistant()
	case "edit:join":
		s.JoinSelectedLines(false)
	case "modal:style":
		s.LoadStyleToEditor(s.StyleSelectedName.Peek())
		s.StyleModalOpen.Set(true)
	case "modal:find":
		s.FindModalOpen.Set(true)
	case "modal:script":
		s.LoadScriptPropertiesToEditor()
		s.ScriptModalOpen.Set(true)
	case "modal:help":
		s.HelpModalOpen.Set(true)
	case "edit:split":
		s.SplitActiveAtPlayhead()
	case "edit:dup":
		s.DuplicateActiveEvent()
	case "edit:comment":
		s.ToggleCommentSelected()
	case "edit:fold":
		s.FoldSelectedLines("")
	case "edit:unfold":
		s.UnfoldAll()
	case "edit:clean_ai":
		s.CleanAITimings()
	case "video:sync":
		s.SyncScriptHeadersWithVideo()
	case "video:snap_png":
		_, _ = s.ExportTransparentSubPNG("exports")
	case "pgs:autofix":
		s.ActiveTab.Set(2)
		s.StartMastering("", false, true)
	case "pgs:export":
		s.BrowseExportSUP(true)
	case "fx:sushi":
		s.ApplyNativeFX("sushi")
	case "fx:fonts":
		s.ApplyNativeFX("fonts")
	case "fx:cleanup":
		s.ApplyNativeFX("cleanup")
	case "lua:open":
		s.LuaModalOpen.Set(true)
	case "edit:undo":
		s.Undo()
	case "edit:redo":
		s.Redo()
	}
}

func qcStatusLabel(code string) string {
	switch code {
	case "QC_LINE_TOO_LONG":
		return "单行过长"
	case "QC_HIGH_CPS":
		return "语速偏快"
	case "QC_TOO_SHORT_BD":
		return "时长过短"
	case "QC_STYLE_OVERLAP":
		return "时间重叠"
	case "QC_UNBALANCED_BRACE":
		return "括号异常"
	case "QC_ZERO_DURATION":
		return "零时长"
	default:
		if code == "" {
			return "警告"
		}
		return code
	}
}
