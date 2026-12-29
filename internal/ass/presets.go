// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// DynamicRangeMode identifies whether a video source / ASS script targets SDR or HDR displays.
type DynamicRangeMode string

const (
	RangeSDR   DynamicRangeMode = "sdr"   // Standard BT.709 (100-nit reference white, 100% luma)
	RangeHDR10 DynamicRangeMode = "hdr10" // HDR10 PQ / BT.2020 (calibrated ~203-nit white, ~72% luma)
	RangeHLG   DynamicRangeMode = "hlg"   // HLG / BT.2020 (calibrated ~78% luma)
)

// Canonical SDR subtitle colors:
//   - Chinese primary dialogue: pure white (#FFFFFF -> &H00FFFFFF) with subtle clean outline
//   - Non-Chinese / foreign languages: bright warm ochre (#F2C96B -> &H006BC9F2) with subtle clean outline
const (
	ColorZHWhiteASS      = "&H00FFFFFF" // Pure white (RGB 255,255,255)
	ColorForeignOchreASS = "&H006BC9F2" // Bright ochre / warm sand gold (RGB 242,201,107, #F2C96B)
	ColorSubtleOutline   = "&H2210141A" // Soft deep charcoal outline (slight transparency prevents harsh edges)
	ColorSubtleShadow    = "&H68000000" // Subtle drop shadow
	ColorTLNoteWhite     = "&H00F2F6FA" // Soft ivory-white for TL notes
	ColorFancyNeonCyan   = "&H00F8BD38" // Electric sky blue accent (#38BDF8)
)

// BilingualPresetID identifies a complete bilingual layout + multi-role style pack.
type BilingualPresetID string

const (
	PresetZHTopENBot    BilingualPresetID = "zh_top_en_bot"    // 上中下英（主中文纯白在上，英文亮土黄在下）
	PresetZHTopJABot    BilingualPresetID = "zh_top_ja_bot"    // 上中下日（主中文纯白在上，日文亮土黄在下）
	PresetENTopZHBot    BilingualPresetID = "en_top_zh_bot"    // 上英下中（英文亮土黄在上，中文纯白在下）
	PresetJATopZHBot    BilingualPresetID = "ja_top_zh_bot"    // 上日下中（日文亮土黄在上，中文纯白在下）
	PresetZHTopOtherBot BilingualPresetID = "zh_top_other_bot" // 上中下外（主中文纯白在上，其他外语亮土黄在下）
)

type BilingualPresetInfo struct {
	ID             BilingualPresetID `json:"id"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	PrimaryStyle   string            `json:"primary_style"`
	SecondaryStyle string            `json:"secondary_style"`
	ZHOnTop        bool              `json:"zh_on_top"`
}

func BilingualPresetCatalog() []BilingualPresetInfo {
	return []BilingualPresetInfo{
		{
			ID: PresetZHTopENBot, Name: "上中下英",
			Description: "主中文纯白微描边居上，副英文亮土黄(#F2C96B)微描边居下，含花字/特效/翻译/歌词/卡拉OK全套样式",
			PrimaryStyle: "Default", SecondaryStyle: "Secondary_EN", ZHOnTop: true,
		},
		{
			ID: PresetZHTopJABot, Name: "上中下日",
			Description: "主中文纯白微描边居上，副日文亮土黄(#F2C96B)微描边居下，适配番剧日影双语母版",
			PrimaryStyle: "Default", SecondaryStyle: "Secondary_JA", ZHOnTop: true,
		},
		{
			ID: PresetENTopZHBot, Name: "上英下中",
			Description: "英文亮土黄(#F2C96B)居上，主中文纯白微描边居下，适合美剧与纪录片双语",
			PrimaryStyle: "Default", SecondaryStyle: "Secondary_EN", ZHOnTop: false,
		},
		{
			ID: PresetJATopZHBot, Name: "上日下中",
			Description: "日文亮土黄(#F2C96B)居上，主中文纯白微描边居下，适合原声日语精听字幕",
			PrimaryStyle: "Default", SecondaryStyle: "Secondary_JA", ZHOnTop: false,
		},
		{
			ID: PresetZHTopOtherBot, Name: "上中下外 (通用)",
			Description: "主中文纯白居上，其他任意外语(韩/法/德/西等)默认亮土黄(#F2C96B)微描边居下",
			PrimaryStyle: "Default", SecondaryStyle: "Secondary_Other", ZHOnTop: true,
		},
	}
}

// DynamicRangeReport summarizes a one-click SDR <-> HDR subtitle calibration pass.
type DynamicRangeReport struct {
	PrevMode     DynamicRangeMode `json:"prev_mode"`
	NewMode      DynamicRangeMode `json:"new_mode"`
	PrevScale    float64          `json:"prev_scale"`
	NewScale     float64          `json:"new_scale"`
	YCbCrMatrix  string           `json:"ycbcr_matrix"`
	StylesScaled int              `json:"styles_scaled"`
	TagsScaled   int              `json:"tags_scaled"`
}

// DetectDocumentRange inspects [Script Info] metadata and Default style luminance
// to determine whether doc is currently calibrated for SDR or HDR (and its effective luma scale).
func DetectDocumentRange(doc *Document) (DynamicRangeMode, float64) {
	if doc == nil {
		return RangeSDR, 1.0
	}
	rangeTag := strings.ToLower(strings.TrimSpace(doc.GetScriptInfo("SubForge-Range")))
	scaleStr := strings.TrimSpace(doc.GetScriptInfo("SubForge-LumaScale"))
	parsedScale, scaleErr := strconv.ParseFloat(scaleStr, 64)

	if rangeTag != "" {
		switch rangeTag {
		case "hdr", "hdr10", "pq":
			if scaleErr != nil || parsedScale <= 0.3 || parsedScale > 1.0 {
				parsedScale = 0.72
			}
			return RangeHDR10, parsedScale
		case "hlg":
			if scaleErr != nil || parsedScale <= 0.3 || parsedScale > 1.0 {
				parsedScale = 0.78
			}
			return RangeHLG, parsedScale
		default:
			return RangeSDR, 1.0
		}
	}

	// Infer from YCbCr Matrix + Default style primary color brightness for imported external ASS scripts
	mat := strings.ToLower(doc.YCbCrMatrix())
	def := doc.FindStyle("Default")
	r, g, b, _, ok := ParseASSColor(def.PrimaryColour)
	maxCh := max(int(r), max(int(g), int(b)))
	if strings.Contains(mat, "2020") {
		if ok && maxCh >= 100 && maxCh <= 225 {
			return RangeHDR10, math.Round(float64(maxCh)/255.0*100) / 100
		}
		return RangeHDR10, 0.72
	}
	if ok && maxCh >= 120 && maxCh <= 205 {
		// External dimmed HDR ASS that omitted TV.2020 header
		return RangeHDR10, math.Round(float64(maxCh)/255.0*100) / 100
	}
	return RangeSDR, 1.0
}

// ApplyDynamicRangeMode converts all Style colors, inline ASS color tags (\c, \1c..\4c),
// and [Script Info] YCbCr Matrix cleanly between SDR (100% white, TV.709) and HDR10/HLG
// (calibrated reference white, TV.2020). Operation is reversible and non-compounding.
func ApplyDynamicRangeMode(doc *Document, targetMode DynamicRangeMode, hdrLumaScale float64) DynamicRangeReport {
	if doc == nil {
		return DynamicRangeReport{}
	}
	prevMode, prevScale := DetectDocumentRange(doc)
	if prevScale <= 0.3 {
		prevScale = 1.0
	}

	var targetScale float64
	var matrix string
	switch targetMode {
	case RangeHDR10:
		if hdrLumaScale < 0.40 || hdrLumaScale > 1.0 {
			hdrLumaScale = 0.72 // 203 nits BD/UHD reference white
		}
		targetScale = hdrLumaScale
		matrix = "TV.2020"
	case RangeHLG:
		if hdrLumaScale < 0.40 || hdrLumaScale > 1.0 {
			hdrLumaScale = 0.78
		}
		targetScale = hdrLumaScale
		matrix = "TV.2020"
	default:
		targetMode = RangeSDR
		targetScale = 1.0
		matrix = "TV.709"
	}

	ratio := targetScale / prevScale
	rep := DynamicRangeReport{
		PrevMode:    prevMode,
		NewMode:     targetMode,
		PrevScale:   prevScale,
		NewScale:    targetScale,
		YCbCrMatrix: matrix,
	}

	scaleNeeded := math.Abs(ratio-1.0) > 0.005
	if scaleNeeded {
		for i := range doc.Styles {
			st := &doc.Styles[i]
			st.PrimaryColour = scaleASSStyleColor(st.PrimaryColour, ratio)
			st.SecondaryColour = scaleASSStyleColor(st.SecondaryColour, ratio)
			st.OutlineColour = scaleASSStyleColor(st.OutlineColour, clampFloat(ratio, 0.85, 1.15))
			st.BackColour = scaleASSStyleColor(st.BackColour, clampFloat(ratio, 0.85, 1.15))
			rep.StylesScaled++
		}
		for _, ev := range doc.Events {
			if !strings.ContainsRune(ev.RawText, '{') {
				continue
			}
			next, nChanged := scaleInlineColorTags(ev.RawText, ratio)
			if nChanged > 0 {
				ev.RawText = next
				rep.TagsScaled += nChanged
			}
		}
	}

	doc.SetScriptInfo("YCbCr Matrix", matrix)
	doc.SetScriptInfo("SubForge-Range", strings.ToUpper(string(targetMode)))
	doc.SetScriptInfo("SubForge-LumaScale", fmt.Sprintf("%.2f", targetScale))
	doc.BumpVersion()
	return rep
}

// BuildDualHDRSDRDocuments clones doc into a matched pair: an SDR BT.709 version (100% bright)
// and an HDR10 BT.2020 version (calibrated hdrLumaScale) for one-click dual mastering.
func BuildDualHDRSDRDocuments(doc *Document, hdrLumaScale float64) (sdrDoc, hdrDoc *Document) {
	if doc == nil {
		return nil, nil
	}
	if hdrLumaScale < 0.40 || hdrLumaScale > 1.0 {
		hdrLumaScale = 0.72
	}
	sdrDoc = doc.Clone()
	ApplyDynamicRangeMode(sdrDoc, RangeSDR, 1.0)

	hdrDoc = doc.Clone()
	ApplyDynamicRangeMode(hdrDoc, RangeHDR10, hdrLumaScale)
	return sdrDoc, hdrDoc
}

func scaleASSStyleColor(assCol string, ratio float64) string {
	r, g, b, a, ok := ParseASSColor(assCol)
	if !ok {
		return assCol
	}
	nr := clampByteF(float64(r) * ratio)
	ng := clampByteF(float64(g) * ratio)
	nb := clampByteF(float64(b) * ratio)
	assAlpha := 255 - a
	return fmt.Sprintf("&H%02X%02X%02X%02X", assAlpha, nb, ng, nr)
}

func scaleASSInlineColor(rawArg string, ratio float64) (string, bool) {
	r, g, b, _, ok := ParseASSColor(rawArg)
	if !ok {
		return rawArg, false
	}
	nr := clampByteF(float64(r) * ratio)
	ng := clampByteF(float64(g) * ratio)
	nb := clampByteF(float64(b) * ratio)
	return FormatASSColor(nr, ng, nb), true
}

func scaleInlineColorTags(raw string, ratio float64) (string, int) {
	tokens := ParseTokens(raw)
	changed := 0
	for i := range tokens {
		if !tokens[i].IsBlock {
			continue
		}
		for j := range tokens[i].Tags {
			t := &tokens[i].Tags[j]
			switch t.Name {
			case "c", "1c", "2c":
				if scaled, ok := scaleASSInlineColor(t.Args, ratio); ok && scaled != t.Args {
					t.Args = scaled
					changed++
				}
			case "3c", "4c":
				if scaled, ok := scaleASSInlineColor(t.Args, clampFloat(ratio, 0.85, 1.15)); ok && scaled != t.Args {
					t.Args = scaled
					changed++
				}
			case "1vc", "2vc":
				if scaled, ok := scaleModGradientArg(t.Args, ratio); ok && scaled != t.Args {
					t.Args = scaled
					changed++
				}
			case "3vc", "4vc":
				if scaled, ok := scaleModGradientArg(t.Args, clampFloat(ratio, 0.85, 1.15)); ok && scaled != t.Args {
					t.Args = scaled
					changed++
				}
			}
		}
	}
	if changed == 0 {
		return raw, 0
	}
	return SerializeTokens(tokens), changed
}

// PresetReport summarizes applying a bilingual + role style preset pack to a Document.
type PresetReport struct {
	PresetID       BilingualPresetID `json:"preset_id"`
	Mode           DynamicRangeMode  `json:"mode"`
	LumaScale      float64           `json:"luma_scale"`
	StylesUpserted int               `json:"styles_upserted"`
	PrimaryStyle   string            `json:"primary_style"`
	SecondaryStyle string            `json:"secondary_style"`
}

// BuildRoleStyles generates a full set of production-ready ASS styles for the given bilingual preset
// and dynamic range: pure white Chinese + bright ochre (#F2C96B) foreign languages with subtle outlines,
// plus Sign_Fancy, FX_Special, Note_TL, Lyrics_CN, Lyrics_Foreign, and Karaoke_Main.
func BuildRoleStyles(preset BilingualPresetID, mode DynamicRangeMode, hdrLumaScale float64) []Style {
	scale := 1.0
	if mode == RangeHDR10 {
		if hdrLumaScale >= 0.40 && hdrLumaScale <= 1.0 {
			scale = hdrLumaScale
		} else {
			scale = 0.72
		}
	} else if mode == RangeHLG {
		if hdrLumaScale >= 0.40 && hdrLumaScale <= 1.0 {
			scale = hdrLumaScale
		} else {
			scale = 0.78
		}
	}

	cWhite := scaleASSStyleColor(ColorZHWhiteASS, scale)
	cOchre := scaleASSStyleColor(ColorForeignOchreASS, scale)
	cOutline := ColorSubtleOutline
	cShadow := ColorSubtleShadow
	cNote := scaleASSStyleColor(ColorTLNoteWhite, scale)
	cCyan := scaleASSStyleColor(ColorFancyNeonCyan, scale)

	zhMarginV := 62
	secMarginV := 22
	secStyleName := "Secondary_EN"
	secFont := "Segoe UI"
	secSize := 36.0

	switch preset {
	case PresetZHTopJABot:
		secStyleName = "Secondary_JA"
		secFont = "Yu Gothic UI"
		secSize = 38.0
	case PresetENTopZHBot:
		zhMarginV = 22
		secMarginV = 74
		secStyleName = "Secondary_EN"
		secFont = "Segoe UI"
		secSize = 36.0
	case PresetJATopZHBot:
		zhMarginV = 22
		secMarginV = 74
		secStyleName = "Secondary_JA"
		secFont = "Yu Gothic UI"
		secSize = 38.0
	case PresetZHTopOtherBot:
		secStyleName = "Secondary_Other"
		secFont = "Microsoft YaHei UI"
		secSize = 36.0
	}

	return []Style{
		{
			// 主中文字幕：纯白 + 轻微精致描边
			Name: "Default", Fontname: "Microsoft YaHei UI", Fontsize: 52,
			PrimaryColour: cWhite, SecondaryColour: cOchre,
			OutlineColour: cOutline, BackColour: cShadow,
			Bold: 0, ScaleX: 100, ScaleY: 100, Spacing: 0.5,
			BorderStyle: 1, Outline: 1.6, Shadow: 0.7,
			Alignment: 2, MarginL: 48, MarginR: 48, MarginV: zhMarginV, Encoding: 1,
		},
		{
			// 副外语字幕：默认亮土黄色 (#F2C96B) + 轻微精致描边
			Name: secStyleName, Fontname: secFont, Fontsize: secSize,
			PrimaryColour: cOchre, SecondaryColour: cWhite,
			OutlineColour: cOutline, BackColour: cShadow,
			Bold: 0, ScaleX: 100, ScaleY: 100, Spacing: 0.4,
			BorderStyle: 1, Outline: 1.4, Shadow: 0.6,
			Alignment: 2, MarginL: 48, MarginR: 48, MarginV: secMarginV, Encoding: 1,
		},
		{
			// 花字 / 屏幕字样式
			Name: "Sign_Fancy", Fontname: "Microsoft YaHei UI", Fontsize: 48,
			PrimaryColour: cWhite, SecondaryColour: cOchre,
			OutlineColour: cCyan, BackColour: cShadow,
			Bold: -1, ScaleX: 100, ScaleY: 100, Spacing: 1.5,
			BorderStyle: 1, Outline: 2.2, Shadow: 1.0,
			Alignment: 5, MarginL: 40, MarginR: 40, MarginV: 36, Encoding: 1,
		},
		{
			// 特效字样式
			Name: "FX_Special", Fontname: "Microsoft YaHei UI", Fontsize: 54,
			PrimaryColour: cOchre, SecondaryColour: cWhite,
			OutlineColour: cOutline, BackColour: cShadow,
			Bold: -1, ScaleX: 100, ScaleY: 100, Spacing: 1.0,
			BorderStyle: 1, Outline: 2.0, Shadow: 0.9,
			Alignment: 5, MarginL: 40, MarginR: 40, MarginV: 40, Encoding: 1,
		},
		{
			// 翻译注释 / TL Note（顶部清晰小字 + 微描边）
			Name: "Note_TL", Fontname: "Microsoft YaHei UI", Fontsize: 34,
			PrimaryColour: cNote, SecondaryColour: cOchre,
			OutlineColour: cOutline, BackColour: cShadow,
			Bold: 0, ScaleX: 100, ScaleY: 100, Spacing: 0.3,
			BorderStyle: 1, Outline: 1.4, Shadow: 0.5,
			Alignment: 8, MarginL: 52, MarginR: 52, MarginV: 24, Encoding: 1,
		},
		{
			// 中文歌词（顶部纯白微描边）
			Name: "Lyrics_CN", Fontname: "Microsoft YaHei UI", Fontsize: 40,
			PrimaryColour: cWhite, SecondaryColour: cOchre,
			OutlineColour: cOutline, BackColour: cShadow,
			Bold: 0, ScaleX: 100, ScaleY: 100, Spacing: 0.8,
			BorderStyle: 1, Outline: 1.5, Shadow: 0.6,
			Alignment: 8, MarginL: 48, MarginR: 48, MarginV: 64, Encoding: 1,
		},
		{
			// 外语/日语歌词（顶部亮土黄微描边）
			Name: "Lyrics_Foreign", Fontname: secFont, Fontsize: 34,
			PrimaryColour: cOchre, SecondaryColour: cWhite,
			OutlineColour: cOutline, BackColour: cShadow,
			Bold: 0, ScaleX: 100, ScaleY: 100, Spacing: 0.6,
			BorderStyle: 1, Outline: 1.3, Shadow: 0.5,
			Alignment: 8, MarginL: 48, MarginR: 48, MarginV: 24, Encoding: 1,
		},
		{
			// 卡拉OK 主唱轨（扫色高亮亮土黄 + 未唱纯白 + 微描边）
			Name: "Karaoke_Main", Fontname: "Microsoft YaHei UI", Fontsize: 46,
			PrimaryColour: cOchre, SecondaryColour: cWhite,
			OutlineColour: cOutline, BackColour: cShadow,
			Bold: -1, ScaleX: 100, ScaleY: 100, Spacing: 1.0,
			BorderStyle: 1, Outline: 1.8, Shadow: 0.8,
			Alignment: 8, MarginL: 44, MarginR: 44, MarginV: 32, Encoding: 1,
		},
	}
}

// UpsertStyle updates an existing style by Name or appends it if missing.
func (d *Document) UpsertStyle(st Style) {
	for i := range d.Styles {
		if d.Styles[i].Name == st.Name {
			d.Styles[i] = st
			return
		}
	}
	d.Styles = append(d.Styles, st)
}

// ApplyBilingualPreset installs the selected bilingual layout + full role style pack
// calibrated to the target SDR/HDR dynamic range.
func ApplyBilingualPreset(doc *Document, preset BilingualPresetID, mode DynamicRangeMode, hdrLumaScale float64) PresetReport {
	if doc == nil {
		return PresetReport{}
	}
	if mode == "" {
		mode, hdrLumaScale = DetectDocumentRange(doc)
	}
	styles := BuildRoleStyles(preset, mode, hdrLumaScale)
	for _, st := range styles {
		doc.UpsertStyle(st)
	}
	scale := 1.0
	if mode == RangeHDR10 {
		if hdrLumaScale >= 0.40 && hdrLumaScale <= 1.0 {
			scale = hdrLumaScale
		} else {
			scale = 0.72
		}
		doc.SetScriptInfo("YCbCr Matrix", "TV.2020")
	} else if mode == RangeHLG {
		if hdrLumaScale >= 0.40 && hdrLumaScale <= 1.0 {
			scale = hdrLumaScale
		} else {
			scale = 0.78
		}
		doc.SetScriptInfo("YCbCr Matrix", "TV.2020")
	} else {
		mode = RangeSDR
		doc.SetScriptInfo("YCbCr Matrix", "TV.709")
	}
	doc.SetScriptInfo("SubForge-Range", strings.ToUpper(string(mode)))
	doc.SetScriptInfo("SubForge-LumaScale", fmt.Sprintf("%.2f", scale))
	doc.SetScriptInfo("SubForge-LayoutPreset", string(preset))
	doc.BumpVersion()

	secName := styles[1].Name
	return PresetReport{
		PresetID:       preset,
		Mode:           mode,
		LumaScale:      scale,
		StylesUpserted: len(styles),
		PrimaryStyle:   "Default",
		SecondaryStyle: secName,
	}
}

// --- Complete ASS Tag Preset Library (花字 / 特效 / 翻译 / 歌词 / 卡拉OK) ---

type TagPresetCategory string

const (
	TagCatFancy       TagPresetCategory = "fancy"       // 花字
	TagCatVSFilterMod TagPresetCategory = "vsfiltermod" // VSFilterMod 扩展特效
	TagCatFX          TagPresetCategory = "fx"          // 特效与屏幕字
	TagCatTLNote      TagPresetCategory = "tl_note"     // 翻译 / 注释 / 双语
	TagCatLyrics      TagPresetCategory = "lyrics"      // 歌词
	TagCatKaraoke     TagPresetCategory = "karaoke"     // 卡拉OK
)

type ASSTagPreset struct {
	ID          string            `json:"id"`
	Category    TagPresetCategory `json:"category"`
	Name        string            `json:"name"`
	StyleName   string            `json:"style_name"`
	Description string            `json:"description"`
	TagSnippet  string            `json:"tag_snippet"`
	SampleText  string            `json:"sample_text"`
	RequiresMod bool              `json:"requires_mod"`
}

// ASSTagPresetCatalog lists all built-in ASS & VSFilterMod templates across
// 花字, VSFilterMod扩展特效, 屏幕字与特效, 翻译与双语, 歌词, and 卡拉OK.
func ASSTagPresetCatalog() []ASSTagPreset {
	return []ASSTagPreset{
		// 花字 (Fancy)
		{ID: "fancy_neon", Category: TagCatFancy, Name: "霓虹柔光花字", StyleName: "Sign_Fancy", Description: "纯白字芯 + 天蓝外发光柔焦 + 柔和淡入淡出", SampleText: "霓虹柔光 · SUBFORGE", TagSnippet: `{\an5\pos(960,260)\b1\bord2.6\shad0\blur2.4\1c&HFFFFFF&\3c&HF8BD38&\fad(180,180)}`},
		{ID: "fancy_gold", Category: TagCatFancy, Name: "鎏金标题花字", StyleName: "Sign_Fancy", Description: "亮土金主色 + 宽字距 + 深炭立体阴影", SampleText: "第一章 · 星辰大海", TagSnippet: `{\an5\pos(960,300)\b1\fsp3\bord2.2\shad1.6\blur0.8\1c&H6BC9F2&\3c&H1A1410&\4c&H58000000&\fad(220,220)}`},
		{ID: "fancy_pop", Category: TagCatFancy, Name: "弹性弹出花字", StyleName: "Sign_Fancy", Description: "60%→108%→100% 弹性缩放进场招牌字（用 \\fscx/\\fscy 防抖）", SampleText: "高能预警！", TagSnippet: `{\an5\pos(960,240)\b1\bord2.2\shad0.8\blur0.8\fscx60\fscy60\t(0,180,\fscx108\fscy108)\t(180,280,\fscx100\fscy100)}`},
		{ID: "fancy_variety", Category: TagCatFancy, Name: "综艺倾角贴纸", StyleName: "Sign_Fancy", Description: "微倾 -4° 亮土黄粗体 + 白边立体阴影", SampleText: "全场爆笑名场面", TagSnippet: `{\an5\pos(960,220)\b1\frz-4\bord3.2\shad2.0\blur0.6\1c&H6BC9F2&\3c&HFFFFFF&\4c&H4810141A&}`},
		{ID: "fancy_sakura", Category: TagCatFancy, Name: "樱花柔粉双层花字", StyleName: "Sign_Fancy", Description: "动画番剧常用纯白字芯 + 樱花粉柔焦外描边", SampleText: "四月的风轻轻吹过", TagSnippet: `{\an5\pos(960,260)\b1\bord2.8\shad0.8\blur2.2\1c&HFFFFFF&\3c&HB48CFF&\4c&H50402040&\fad(200,200)}`},

		// VSFilterMod 扩展特效 (内置 Mod 引擎原生支持免 DLL 实时预览 & 蓝光 SUP 导出)
		{ID: "mod_vc_neon", Category: TagCatVSFilterMod, Name: "Mod 四角霓虹渐变 (\\1vc)", StyleName: "Sign_Fancy", Description: "VSFilterMod 四角线性插值渐变（天蓝→白→暖金）+ 柔焦外发光", SampleText: "CYBER GRADIENT · 四角流光", RequiresMod: true, TagSnippet: `{\an5\pos(960,280)\b1\bord2.2\blur1.8\1vc(&HFFF2B8&,&HF8BD38&,&HFFFFFF&,&H6BC9F2&)\3c&H2A1A10&\fad(180,180)}`},
		{ID: "mod_vc_sunset", Category: TagCatVSFilterMod, Name: "Mod 落日鎏金渐变 (\\1vc+\\3vc)", StyleName: "Sign_Fancy", Description: "字芯与描边双四角色带渐变，适配 OP/ED 标题与剧场版大字", SampleText: "黄昏之海 · SUNSET GOLD", RequiresMod: true, TagSnippet: `{\an5\pos(960,300)\b1\fsp2\bord2.4\blur1.0\1vc(&HFFFFFF&,&HFFFFFF&,&H6BC9F2&,&H4E8EF7&)\3vc(&H302018&,&H302018&,&H10141A&,&H10141A&)\fad(220,220)}`},
		{ID: "mod_va_mist", Category: TagCatVSFilterMod, Name: "Mod 四角透明雾化 (\\1va)", StyleName: "FX_Special", Description: "顶部实色到底部半透羽化，用于回忆/梦境/片尾意境字", SampleText: "遥远记忆中的声音…", RequiresMod: true, TagSnippet: `{\an5\pos(960,320)\bord1.6\blur1.6\1c&HFFFFFF&\1va(&H00&,&H00&,&H88&,&H88&)\fad(260,300)}`},
		{ID: "mod_distort_sign", Category: TagCatVSFilterMod, Name: "Mod 四点透视扭曲 (\\distort)", StyleName: "Sign_Fancy", Description: "VSFilterMod \\distort 四点自定义透视，精准贴合斜向招牌与大屏", SampleText: "秋叶原中央大街 · 出口", RequiresMod: true, TagSnippet: `{\an5\pos(960,360)\b1\bord1.8\blur0.6\1c&HFFFFFF&\distort(1.04,-0.06,1.0,1.08,-0.04,0.96)\fad(140,140)}`},
		{ID: "mod_jitter_shake", Category: TagCatVSFilterMod, Name: "Mod 高频震动抖字 (\\jitter)", StyleName: "FX_Special", Description: "按周期与种子确定性微幅抖动，适合惊悚、吼叫、爆炸屏幕字", SampleText: "「快躲开——！！」", RequiresMod: true, TagSnippet: `{\an5\pos(960,460)\b1\bord2.6\blur0.8\1c&HFFFFFF&\3c&H3838E8&\jitter(4,4,3,3,45,7)}`},
		{ID: "mod_moves4_bezier", Category: TagCatVSFilterMod, Name: "Mod 贝塞尔曲线飞入 (\\moves4)", StyleName: "FX_Special", Description: "四点三次贝塞尔曲线轨迹入场，比 \\move 匀速运动更丝滑", SampleText: "流畅弧线入场标题", RequiresMod: true, TagSnippet: `{\an5\moves4(740,620,820,420,920,480,960,440,0,480)\b1\bord2.0\blur0.9\1c&H6BC9F2&\fad(180,180)}`},
		{ID: "mod_mover_spiral", Category: TagCatVSFilterMod, Name: "Mod 极坐标旋转飞入 (\\mover)", StyleName: "FX_Special", Description: "按极坐标半径与角度螺旋收敛定位，适配番剧 OP 歌词/章节字", SampleText: "星轨旋转登场", RequiresMod: true, TagSnippet: `{\an5\mover(960,420,960,420,-40,0,90,0,0,460)\b1\bord2.0\blur1.0\1c&HFFFFFF&\fad(180,180)}`},
		{ID: "mod_rnd_sketch", Category: TagCatVSFilterMod, Name: "Mod 手绘随机毛边 (\\rnd)", StyleName: "Sign_Fancy", Description: "边界轻度随机扰动模拟手写粉笔/水彩牌匾质感", SampleText: "今日特供 · 手作咖啡", RequiresMod: true, TagSnippet: `{\an5\pos(960,340)\b1\bord1.8\blur0.7\1c&H6BC9F2&\rndx1.5\rndy1.5\fad(160,160)}`},

		// 特效与屏幕字 (FX)
		{ID: "fx_screen_soft", Category: TagCatFX, Name: "屏幕字微柔化 (\\blur0.5)", StyleName: "Sign_Fancy", Description: "字幕组标准屏幕字还原：0.5px 高斯柔边融入画面不生硬", SampleText: "东京都立图书馆 · 三楼", TagSnippet: `{\an5\pos(960,380)\bord1.4\shad0.6\blur0.5\1c&HFFFFFF&\fad(120,120)}`},
		{ID: "fx_slide_in", Category: TagCatFX, Name: "平滑滑入特效", StyleName: "FX_Special", Description: "底部轻滑入位 + 柔和淡入淡出", SampleText: "平滑滑入屏幕特效", TagSnippet: `{\an5\move(960,590,960,540,0,280)\bord1.8\blur0.8\fad(200,200)}`},
		{ID: "fx_3d_sign", Category: TagCatFX, Name: "3D 透视看板", StyleName: "FX_Special", Description: "\\frx/\\fry/\\frz/\\fax 三维透视贴合画面招牌（全平台 libass 兼容）", SampleText: "3D 透视路牌招牌", TagSnippet: `{\an5\pos(960,420)\frx12\fry-16\frz-3\fax0.08\bord1.8\blur0.8\fad(160,160)}`},
		{ID: "fx_breathe", Category: TagCatFX, Name: "光晕呼吸特效", StyleName: "FX_Special", Description: "缓慢呼吸缩放 + 柔焦脉冲循环", SampleText: "呼吸感柔焦光晕", TagSnippet: `{\an5\pos(960,540)\bord2.0\blur0.8\t(0,600,\fscx105\fscy105\blur2.4)\t(600,1200,\fscx100\fscy100\blur0.8)}`},
		{ID: "fx_clip_reveal", Category: TagCatFX, Name: "矢量遮罩渐现 (\\clip)", StyleName: "FX_Special", Description: "水平 \\clip 卷帘展开动画", SampleText: "卷帘遮罩逐字显现", TagSnippet: `{\an2\clip(300,820,300,1040)\t(0,450,\clip(300,820,1620,1040))\bord1.8\blur0.8}`},

		// 翻译 & 双语 (TL Note & Bilingual)
		{ID: "tl_top_note", Category: TagCatTLNote, Name: "顶部翻译注释", StyleName: "Note_TL", Description: "顶部居中【注】小字微描边，不遮挡主字幕", SampleText: "【注】此处为日语双关语，原意指盛夏蝉鸣", TagSnippet: `{\an8\pos(960,44)\fs34\bord1.4\shad0.5\blur0.6\1c&HF2F6FA&\fad(150,150)}`},
		{ID: "tl_corner_note", Category: TagCatTLNote, Name: "左上角译注", StyleName: "Note_TL", Description: "左上角淡雅贴注，适配名词科普与梗解释", SampleText: "※ 203 nits 为 HDR10 字幕参考白亮度标准", TagSnippet: `{\an7\pos(60,48)\fs30\bord1.2\shad0.5\alpha&H18&\1c&HF2F6FA&\fad(150,150)}`},
		{ID: "tl_bilingual_inline", Category: TagCatTLNote, Name: "单行双语精排 (中白+外亮土黄)", StyleName: "Default", Description: "自动按中文纯白微描边 + 外语亮土黄(#F2C96B)微描边格式化", SampleText: "今晚的月色真美\nThe moon is beautiful tonight.", TagSnippet: `{\1c&HFFFFFF&\bord1.6}\N{\fs36\1c&H6BC9F2&\bord1.4}`},
		{ID: "tl_speaker_bar", Category: TagCatTLNote, Name: "人物/头衔条注释", StyleName: "Note_TL", Description: "左侧对齐简洁人物名 + 亮土黄身份副标", SampleText: "神崎 凛 · 首席调色师", TagSnippet: `{\an1\pos(84,960)\b1\fs36\bord1.6\shad0.7\blur0.5\1c&HFFFFFF&\fad(160,160)}`},

		// 歌词 (Lyrics)
		{ID: "lyrics_top_fade", Category: TagCatLyrics, Name: "顶部淡入歌词 (中文纯白)", StyleName: "Lyrics_CN", Description: "顶部居中纯白微描边歌词 + 260ms 淡入淡出", SampleText: "穿越漫长黑夜 终将迎来黎明", TagSnippet: `{\an8\bord1.5\shad0.6\blur0.9\1c&HFFFFFF&\fad(260,260)}`},
		{ID: "lyrics_foreign", Category: TagCatLyrics, Name: "外语/日语歌词 (亮土黄)", StyleName: "Lyrics_Foreign", Description: "顶部外语原词亮土黄(#F2C96B)微描边 + 淡入淡出", SampleText: "長い夜を越えて 夜明けが来る", TagSnippet: `{\an8\bord1.3\shad0.5\blur0.8\1c&H6BC9F2&\fad(260,260)}`},
		{ID: "lyrics_dissolve", Category: TagCatLyrics, Name: "雾化飘散歌词", StyleName: "Lyrics_CN", Description: "结尾柔焦羽化消散效果", SampleText: "星屑のように消えてゆく", TagSnippet: `{\an8\bord1.5\shad0.6\blur0.8\fad(220,420)\t(1800,2600,\blur4.5\alpha&HFF&)}`},

		// 卡拉OK (Karaoke)
		{ID: "karaoke_kf_smooth", Category: TagCatKaraoke, Name: "平滑扫色卡拉OK (\\kf)", StyleName: "Karaoke_Main", Description: "自动按时长逐字注入 \\kf 平滑渐变扫色（亮土黄高亮）", SampleText: "夜空に咲く光の粒", TagSnippet: `{\an8\bord1.8\shad0.8\blur0.8\1c&H6BC9F2&\2c&HFFFFFF&\fad(160,160)}`},
		{ID: "karaoke_k_step", Category: TagCatKaraoke, Name: "逐字跳变卡拉OK (\\k)", StyleName: "Karaoke_Main", Description: "自动按时长逐字注入 \\k 精准节拍跳变", SampleText: "一闪一闪亮晶晶", TagSnippet: `{\an8\bord1.8\shad0.8\blur0.6\1c&H6BC9F2&\2c&HFFFFFF&\fad(160,160)}`},
		{ID: "karaoke_ko_outline", Category: TagCatKaraoke, Name: "描边点亮卡拉OK (\\ko)", StyleName: "Karaoke_Main", Description: "自动注入 \\ko 描边渐亮扫色特效", SampleText: "君の名を呼ぶ声", TagSnippet: `{\an8\bord2.4\shad0.8\blur1.2\1c&HFFFFFF&\2c&H6BC9F2&\3c&H6BC9F2&\fad(160,160)}`},
	}
}

// FindASSTagPreset returns a copy of the preset matching id, if found.
func FindASSTagPreset(id string) (ASSTagPreset, bool) {
	for _, p := range ASSTagPresetCatalog() {
		if p.ID == id {
			return p, true
		}
	}
	return ASSTagPreset{}, false
}

// BuildNonDestructivePreviewDoc builds a lightweight ephemeral Document showing how either
// a BilingualPresetID (prefixed "layout:") or an ASSTagPreset ID looks on screen under the
// given SDR/HDR mode — without mutating the user's real Document.
func BuildNonDestructivePreviewDoc(previewKey string, activeLayout BilingualPresetID, mode DynamicRangeMode, hdrScale float64, baseText string) *Document {
	if activeLayout == "" {
		activeLayout = PresetZHTopENBot
	}
	d := NewDocument(1920, 1080)
	d.Events = nil

	if strings.HasPrefix(previewKey, "layout:") {
		lid := BilingualPresetID(strings.TrimPrefix(previewKey, "layout:"))
		ApplyBilingualPreset(d, lid, mode, hdrScale)
		secStyle := "Secondary_EN"
		secText := "The night sky clears over the quiet harbor."
		switch lid {
		case PresetZHTopJABot, PresetJATopZHBot:
			secStyle = "Secondary_JA"
			secText = "静かな港の夜空が澄み渡っていく。"
		case PresetZHTopOtherBot:
			secStyle = "Secondary_Other"
			secText = "Le ciel nocturne s'éclaircit au-dessus du port."
		}
		d.Events = []*Event{
			{ID: 1, Layer: 1, StartMS: 0, EndMS: 4000, Style: "Default", RawText: "静谧海港上空的夜色逐渐澄澈。"},
			{ID: 2, Layer: 0, StartMS: 0, EndMS: 4000, Style: secStyle, RawText: secText},
		}
		return d
	}

	ApplyBilingualPreset(d, activeLayout, mode, hdrScale)
	p, ok := FindASSTagPreset(previewKey)
	if !ok {
		return d
	}
	txt := strings.TrimSpace(baseText)
	if txt == "" {
		txt = p.SampleText
	}
	d.Events = []*Event{{ID: 1, Layer: 2, StartMS: 0, EndMS: 3000, Style: p.StyleName, RawText: txt}}
	ApplyTagPresetToEvents(d, map[uint64]bool{1: true}, p.ID)
	return d
}

// ApplyTagPresetToEvents applies a built-in 花字/特效/翻译/歌词/卡拉OK tag preset to target events,
// ensuring the semantic role style exists and automatically scaling colors to the document's SDR/HDR mode.
func ApplyTagPresetToEvents(doc *Document, targetIDs map[uint64]bool, presetID string) (int, string) {
	if doc == nil {
		return 0, ""
	}
	var chosen *ASSTagPreset
	for _, p := range ASSTagPresetCatalog() {
		if p.ID == presetID {
			cp := p
			chosen = &cp
			break
		}
	}
	if chosen == nil {
		return 0, ""
	}

	mode, scale := DetectDocumentRange(doc)
	if scale <= 0.3 {
		scale = 1.0
	}

	// Ensure required role style exists in document
	layoutPreset := BilingualPresetID(doc.GetScriptInfo("SubForge-LayoutPreset"))
	if layoutPreset == "" {
		layoutPreset = PresetZHTopENBot
	}
	roleStyles := BuildRoleStyles(layoutPreset, mode, scale)
	hasStyle := false
	for _, st := range doc.Styles {
		if st.Name == chosen.StyleName {
			hasStyle = true
			break
		}
	}
	if !hasStyle {
		for _, rs := range roleStyles {
			if rs.Name == chosen.StyleName {
				doc.UpsertStyle(rs)
				break
			}
		}
	}

	cWhiteInline := FormatASSColor(clampByteF(255*scale), clampByteF(255*scale), clampByteF(255*scale))
	cOchreInline := FormatASSColor(clampByteF(242*scale), clampByteF(201*scale), clampByteF(107*scale))

	applied := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			continue
		}
		plain := StripTags(ev.RawText)
		if strings.TrimSpace(plain) == "" {
			continue
		}
		ev.Style = chosen.StyleName

		switch chosen.ID {
		case "tl_top_note":
			text := strings.TrimSpace(plain)
			if !strings.HasPrefix(text, "【注】") {
				text = "【注】" + text
			}
			tag := chosen.TagSnippet
			if scale < 0.995 {
				tag, _ = scaleInlineColorTags(tag, scale)
			}
			ev.RawText = tag + text

		case "tl_corner_note":
			text := strings.TrimSpace(plain)
			if !strings.HasPrefix(text, "※") {
				text = "※ " + text
			}
			tag := chosen.TagSnippet
			if scale < 0.995 {
				tag, _ = scaleInlineColorTags(tag, scale)
			}
			ev.RawText = tag + text

		case "tl_bilingual_inline":
			ev.RawText = formatInlineBilingual(plain, layoutPreset, cWhiteInline, cOchreInline)

		case "karaoke_kf_smooth":
			ev.RawText = buildAutoKaraokeLine(plain, ev.DurationMS(), "kf", chosen.TagSnippet, scale)

		case "karaoke_k_step":
			ev.RawText = buildAutoKaraokeLine(plain, ev.DurationMS(), "k", chosen.TagSnippet, scale)

		case "karaoke_ko_outline":
			ev.RawText = buildAutoKaraokeLine(plain, ev.DurationMS(), "ko", chosen.TagSnippet, scale)

		default:
			tag := chosen.TagSnippet
			if scale < 0.995 {
				tag, _ = scaleInlineColorTags(tag, scale)
			}
			// Restore \N line breaks cleanly
			body := strings.ReplaceAll(plain, "\n", `\N`)
			ev.RawText = tag + body
		}
		applied++
	}
	if applied > 0 {
		doc.BumpVersion()
	}
	return applied, chosen.Name
}

// formatInlineBilingual formats a 2-line (or single-line) subtitle into pure white Chinese +
// bright ochre foreign subtitle with subtle outlines, honoring ZH-on-top or Foreign-on-top order.
func formatInlineBilingual(plain string, preset BilingualPresetID, cWhite, cOchre string) string {
	lines := strings.Split(strings.TrimSpace(plain), "\n")
	if len(lines) < 2 {
		// Detect whether single line is primarily Chinese or foreign
		if isMostlyChinese(lines[0]) {
			return fmt.Sprintf(`{\1c%s\bord1.6\shad0.7}%s\N{\fs36\1c%s\bord1.4\shad0.6}English / Foreign Line`, cWhite, strings.TrimSpace(lines[0]), cOchre)
		}
		return fmt.Sprintf(`{\1c%s\bord1.6\shad0.7}中文字幕正文\N{\fs36\1c%s\bord1.4\shad0.6}%s`, cWhite, cOchre, strings.TrimSpace(lines[0]))
	}
	zhLine := strings.TrimSpace(lines[0])
	secLine := strings.TrimSpace(strings.Join(lines[1:], " "))
	// Auto-detect if user pasted foreign on line 1 and Chinese on line 2
	if !isMostlyChinese(zhLine) && isMostlyChinese(secLine) {
		zhLine, secLine = secLine, zhLine
	}
	zhOnTop := preset != PresetENTopZHBot && preset != PresetJATopZHBot
	if zhOnTop {
		return fmt.Sprintf(`{\1c%s\bord1.6\shad0.7}%s\N{\fs36\1c%s\bord1.4\shad0.6}%s`, cWhite, zhLine, cOchre, secLine)
	}
	return fmt.Sprintf(`{\fs36\1c%s\bord1.4\shad0.6}%s\N{\fs52\1c%s\bord1.6\shad0.7}%s`, cOchre, secLine, cWhite, zhLine)
}

// buildAutoKaraokeLine splits plain text into natural karaoke units (CJK characters or Latin words)
// and injects exact centisecond \kf / \k / \ko tags totaling the line duration.
func buildAutoKaraokeLine(plain string, durMS int64, kTag string, headerTag string, scale float64) string {
	if scale < 0.995 {
		headerTag, _ = scaleInlineColorTags(headerTag, scale)
	}
	text := strings.ReplaceAll(strings.TrimSpace(plain), "\n", " ")
	units := splitKaraokeUnits(text)
	if len(units) == 0 {
		return headerTag + text
	}
	totalCS := int(math.Max(float64(len(units)*5), math.Round(float64(durMS)/10.0)))
	baseCS := totalCS / len(units)
	rem := totalCS - baseCS*len(units)

	var b strings.Builder
	b.WriteString(headerTag)
	for i, u := range units {
		cs := baseCS
		if i < rem {
			cs++
		}
		if cs < 1 {
			cs = 1
		}
		fmt.Fprintf(&b, `{\%s%d}%s`, kTag, cs, u)
	}
	return b.String()
}

func splitKaraokeUnits(text string) []string {
	var units []string
	var word strings.Builder
	flushWord := func() {
		if word.Len() > 0 {
			units = append(units, word.String())
			word.Reset()
		}
	}
	for _, r := range text {
		if r == ' ' || r == '\t' {
			if word.Len() > 0 {
				word.WriteRune(' ')
				flushWord()
			} else if len(units) > 0 {
				units[len(units)-1] += " "
			}
			continue
		}
		if r > 0x2E80 { // CJK / Hiragana / Katakana / Hangul: per-character syllable
			flushWord()
			units = append(units, string(r))
		} else {
			word.WriteRune(r)
		}
	}
	flushWord()
	return units
}

func isMostlyChinese(s string) bool {
	han, nonSpace := 0, 0
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		nonSpace++
		if unicode.Is(unicode.Han, r) {
			han++
		}
	}
	return nonSpace > 0 && han*2 >= nonSpace
}

func clampByteF(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
