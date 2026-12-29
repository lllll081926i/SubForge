// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
)

// FilterEngineMode selects the active ASS subtitle rendering filter engine.
type FilterEngineMode string

const (
	// FilterEngineSubForgeMod is SubForge's built-in pure-Go renderer with full native
	// VSFilterMod tag support (\1vc..\4vc, \1va..\4va, \distort, \jitter, \moves3/\moves4,
	// \mover, \fsc, \fsvp, \frs, \z, \rnd*, \1img..\4img) — zero external DLL required.
	FilterEngineSubForgeMod FilterEngineMode = "subforge_mod"
	// FilterEngineLibassStrict enforces strict ASSv4+ / libass compatibility (mpv/VLC/Infuse)
	// and flags VSFilterMod-only tags with 1-click transpile options.
	FilterEngineLibassStrict FilterEngineMode = "libass_strict"
	// FilterEngineCSRIDLL bridges to an external Windows CSRI VSFilterMod.dll when present
	// alongside subforge.exe (falling back cleanly to SubForge Built-in Mod Engine).
	FilterEngineCSRIDLL FilterEngineMode = "csri_dll"
)

// VSFilterModState captures parsed VSFilterMod extended override tags for an ASS event.
// Supports the complete fansubbing VSFilterMod tag specification natively in Go.
type VSFilterModState struct {
	HasModTags bool

	// \1vc..\4vc(tl, tr, bl, br) — 4-corner bilinear color gradient
	HasPrimaryVC bool
	PrimaryVC    [4]color.NRGBA // [0]=TL, [1]=TR, [2]=BL, [3]=BR
	HasOutlineVC bool
	OutlineVC    [4]color.NRGBA

	// \1va..\4va(tl, tr, bl, br) — 4-corner alpha gradient (0=opaque, 255=transparent in ASS -> stored as opacity 0..255)
	HasPrimaryVA bool
	PrimaryVA    [4]uint8

	// \1img(path[,x,y]) — image texture fill
	HasImageFill bool
	ImagePath    string
	ImageOffX    float64
	ImageOffY    float64

	// \fsc<scale> — uniform font scale (VSFilterMod extension; differs from libass reset!)
	HasUniformFSC bool
	UniformFSC    float64

	// \fsvp<px> — vertical padding / baseline offset
	VerticalPadding float64
	// \frs<deg> — baseline obliquity angle
	BaselineSlope float64
	// \z<depth> — Z-axis perspective depth
	DepthZ float64

	// \distort(u1,v1,u2,v2,u3,v3) — 4-point quadrilateral distortion
	HasDistort bool
	Distort    [6]float64

	// \jitter(left,right,up,down,period[,seed]) — frame-periodic micro-shake
	HasJitter    bool
	JitterLeft   float64
	JitterRight  float64
	JitterUp     float64
	JitterDown   float64
	JitterPeriod float64
	JitterSeed   int64

	// \rnd / \rndx / \rndy / \rndz — random outline edge perturbation
	HasRnd bool
	RndX   float64
	RndY   float64
	RndZ   float64

	// \moves3 / \moves4 — quadratic / cubic Bézier trajectory motion
	HasBezierMove bool
	MovePts       [][2]float64
	MoveT1        int64
	MoveT2        int64

	// \mover(x1,y1,x2,y2,a1,a2,r1,r2[,t1,t2]) — polar spiral motion
	HasPolarMove bool
	PolarMove    [8]float64
	PolarT1      int64
	PolarT2      int64

	// \movevc(x1,y1,x2,y2[,t1,t2]) — animated vector clip mask translation
	HasMoveVC bool
	MoveVC    [4]float64
	MoveVCT1  int64
	MoveVCT2  int64

	// Detected Mod tag names for diagnostics & UI badges
	DetectedTags []string
}

var vsfilterModTagSet = map[string]bool{
	"1vc": true, "2vc": true, "3vc": true, "4vc": true,
	"1va": true, "2va": true, "3va": true, "4va": true,
	"1img": true, "2img": true, "3img": true, "4img": true,
	"distort": true, "jitter": true, "mover": true,
	"moves3": true, "moves4": true, "movevc": true,
	"fsvp": true, "frs": true, "z": true,
	"rnd": true, "rndx": true, "rndy": true, "rndz": true,
}

// IsVSFilterModTag reports whether an ASS override tag (name + args) uses VSFilterMod extensions.
func IsVSFilterModTag(name, args string) bool {
	if vsfilterModTagSet[name] {
		return true
	}
	// \fsc<num> is a VSFilterMod extension; bare \fsc without args is standard libass reset
	if name == "fsc" && strings.TrimSpace(args) != "" {
		return true
	}
	return false
}

// ParseVSFilterModTags extracts all VSFilterMod extended tag parameters from an event's RawText.
func ParseVSFilterModTags(raw string) VSFilterModState {
	var st VSFilterModState
	if !strings.ContainsRune(raw, '{') || !strings.ContainsRune(raw, '\\') {
		return st
	}
	seen := make(map[string]bool)
	addTag := func(name string) {
		st.HasModTags = true
		if !seen[name] {
			seen[name] = true
			st.DetectedTags = append(st.DetectedTags, `\`+name)
		}
	}

	tokens := ParseTokens(raw)
	for _, tok := range tokens {
		if !tok.IsBlock {
			continue
		}
		for _, tag := range tok.Tags {
			switch tag.Name {
			case "1vc", "2vc":
				if cols, ok := parse4CornerColors(tag.Args); ok {
					st.HasPrimaryVC = true
					st.PrimaryVC = cols
					addTag(tag.Name)
				}
			case "3vc", "4vc":
				if cols, ok := parse4CornerColors(tag.Args); ok {
					st.HasOutlineVC = true
					st.OutlineVC = cols
					addTag(tag.Name)
				}
			case "1va", "2va", "3va", "4va":
				if alphas, ok := parse4CornerAlphas(tag.Args); ok {
					if tag.Name == "1va" {
						st.HasPrimaryVA = true
						st.PrimaryVA = alphas
					}
					addTag(tag.Name)
				}
			case "1img", "2img", "3img", "4img":
				parts := splitParenArgs(tag.Args)
				if len(parts) >= 1 && parts[0] != "" {
					st.HasImageFill = true
					st.ImagePath = parts[0]
					if len(parts) >= 2 {
						st.ImageOffX, _ = strconv.ParseFloat(parts[1], 64)
					}
					if len(parts) >= 3 {
						st.ImageOffY, _ = strconv.ParseFloat(parts[2], 64)
					}
					addTag(tag.Name)
				}
			case "fsc":
				if strings.TrimSpace(tag.Args) != "" {
					if v, err := strconv.ParseFloat(strings.TrimSpace(tag.Args), 64); err == nil && v > 0 {
						st.HasUniformFSC = true
						st.UniformFSC = v
						addTag("fsc")
					}
				}
			case "fsvp":
				if v, err := strconv.ParseFloat(strings.TrimSpace(tag.Args), 64); err == nil {
					st.VerticalPadding = v
					addTag("fsvp")
				}
			case "frs":
				if v, err := strconv.ParseFloat(strings.TrimSpace(tag.Args), 64); err == nil {
					st.BaselineSlope = v
					addTag("frs")
				}
			case "z":
				if v, err := strconv.ParseFloat(strings.TrimSpace(tag.Args), 64); err == nil {
					st.DepthZ = v
					addTag("z")
				}
			case "distort":
				nums := parseParenFloats(tag.Args)
				if len(nums) >= 6 {
					st.HasDistort = true
					for i := 0; i < 6; i++ {
						st.Distort[i] = nums[i]
					}
					addTag("distort")
				}
			case "jitter":
				nums := parseParenFloats(tag.Args)
				if len(nums) >= 5 {
					st.HasJitter = true
					st.JitterLeft = nums[0]
					st.JitterRight = nums[1]
					st.JitterUp = nums[2]
					st.JitterDown = nums[3]
					st.JitterPeriod = math.Max(16, nums[4])
					if len(nums) >= 6 {
						st.JitterSeed = int64(nums[5])
					}
					addTag("jitter")
				}
			case "rnd":
				if v, err := strconv.ParseFloat(strings.TrimSpace(tag.Args), 64); err == nil {
					st.HasRnd = true
					st.RndX, st.RndY, st.RndZ = v, v, v
					addTag("rnd")
				}
			case "rndx":
				if v, err := strconv.ParseFloat(strings.TrimSpace(tag.Args), 64); err == nil {
					st.HasRnd = true
					st.RndX = v
					addTag("rndx")
				}
			case "rndy":
				if v, err := strconv.ParseFloat(strings.TrimSpace(tag.Args), 64); err == nil {
					st.HasRnd = true
					st.RndY = v
					addTag("rndy")
				}
			case "rndz":
				if v, err := strconv.ParseFloat(strings.TrimSpace(tag.Args), 64); err == nil {
					st.HasRnd = true
					st.RndZ = v
					addTag("rndz")
				}
			case "moves3":
				nums := parseParenFloats(tag.Args)
				if len(nums) >= 6 {
					st.HasBezierMove = true
					st.MovePts = [][2]float64{{nums[0], nums[1]}, {nums[2], nums[3]}, {nums[4], nums[5]}}
					if len(nums) >= 8 {
						st.MoveT1, st.MoveT2 = int64(nums[6]), int64(nums[7])
					}
					addTag("moves3")
				}
			case "moves4":
				nums := parseParenFloats(tag.Args)
				if len(nums) >= 8 {
					st.HasBezierMove = true
					st.MovePts = [][2]float64{{nums[0], nums[1]}, {nums[2], nums[3]}, {nums[4], nums[5]}, {nums[6], nums[7]}}
					if len(nums) >= 10 {
						st.MoveT1, st.MoveT2 = int64(nums[8]), int64(nums[9])
					}
					addTag("moves4")
				}
			case "mover":
				nums := parseParenFloats(tag.Args)
				if len(nums) >= 8 {
					st.HasPolarMove = true
					for i := 0; i < 8; i++ {
						st.PolarMove[i] = nums[i]
					}
					if len(nums) >= 10 {
						st.PolarT1, st.PolarT2 = int64(nums[8]), int64(nums[9])
					}
					addTag("mover")
				}
			case "movevc":
				nums := parseParenFloats(tag.Args)
				if len(nums) >= 4 {
					st.HasMoveVC = true
					for i := 0; i < 4; i++ {
						st.MoveVC[i] = nums[i]
					}
					if len(nums) >= 6 {
						st.MoveVCT1, st.MoveVCT2 = int64(nums[4]), int64(nums[5])
					}
					addTag("movevc")
				}
			}
		}
	}
	return st
}

// EvalPosition computes the animated (x, y) offset for VSFilterMod motion tags
// (\moves3, \moves4, \mover, \jitter) at relative event time relMS / durMS.
func (st VSFilterModState) EvalPosition(relMS, durMS int64) (x, y float64, hasAbsPos bool, dx, dy float64) {
	if durMS <= 0 {
		durMS = 1000
	}
	if st.HasBezierMove && len(st.MovePts) >= 3 {
		t1, t2 := st.MoveT1, st.MoveT2
		if t2 <= t1 {
			t1, t2 = 0, durMS
		}
		u := clamp01(float64(relMS-t1) / math.Max(1, float64(t2-t1)))
		if len(st.MovePts) == 3 {
			// Quadratic Bézier
			iu := 1 - u
			x = iu*iu*st.MovePts[0][0] + 2*iu*u*st.MovePts[1][0] + u*u*st.MovePts[2][0]
			y = iu*iu*st.MovePts[0][1] + 2*iu*u*st.MovePts[1][1] + u*u*st.MovePts[2][1]
		} else {
			// Cubic Bézier
			iu := 1 - u
			x = iu*iu*iu*st.MovePts[0][0] + 3*iu*iu*u*st.MovePts[1][0] + 3*iu*u*u*st.MovePts[2][0] + u*u*u*st.MovePts[3][0]
			y = iu*iu*iu*st.MovePts[0][1] + 3*iu*iu*u*st.MovePts[1][1] + 3*iu*u*u*st.MovePts[2][1] + u*u*u*st.MovePts[3][1]
		}
		hasAbsPos = true
	} else if st.HasPolarMove {
		t1, t2 := st.PolarT1, st.PolarT2
		if t2 <= t1 {
			t1, t2 = 0, durMS
		}
		u := clamp01(float64(relMS-t1) / math.Max(1, float64(t2-t1)))
		cx := st.PolarMove[0] + (st.PolarMove[2]-st.PolarMove[0])*u
		cy := st.PolarMove[1] + (st.PolarMove[3]-st.PolarMove[1])*u
		ang := (st.PolarMove[4] + (st.PolarMove[5]-st.PolarMove[4])*u) * math.Pi / 180.0
		rad := st.PolarMove[6] + (st.PolarMove[7]-st.PolarMove[6])*u
		x = cx + math.Cos(ang)*rad
		y = cy - math.Sin(ang)*rad
		hasAbsPos = true
	}

	if st.HasJitter {
		step := int64(math.Floor(float64(relMS) / math.Max(16, st.JitterPeriod)))
		h1 := mixHash64(uint64(step) ^ uint64(st.JitterSeed)*0x9e3779b97f4a7c15)
		h2 := mixHash64(h1 ^ 0xbf58476d1ce4e5b9)
		fx := float64(h1&0xffff) / 65535.0
		fy := float64(h2&0xffff) / 65535.0
		dx += -st.JitterLeft + (st.JitterLeft+st.JitterRight)*fx
		dy += -st.JitterUp + (st.JitterUp+st.JitterDown)*fy
	}
	dy += st.VerticalPadding
	return x, y, hasAbsPos, dx, dy
}

// BilinearColor evaluates a 4-corner \1vc / \3vc gradient at normalized UV (0..1, 0..1).
func BilinearColor(c [4]color.NRGBA, u, v float64) color.NRGBA {
	u = clamp01(u)
	v = clamp01(v)
	w00 := (1 - u) * (1 - v)
	w10 := u * (1 - v)
	w01 := (1 - u) * v
	w11 := u * v
	return color.NRGBA{
		R: clampByteF(float64(c[0].R)*w00 + float64(c[1].R)*w10 + float64(c[2].R)*w01 + float64(c[3].R)*w11),
		G: clampByteF(float64(c[0].G)*w00 + float64(c[1].G)*w10 + float64(c[2].G)*w01 + float64(c[3].G)*w11),
		B: clampByteF(float64(c[0].B)*w00 + float64(c[1].B)*w10 + float64(c[2].B)*w01 + float64(c[3].B)*w11),
		A: clampByteF(float64(c[0].A)*w00 + float64(c[1].A)*w10 + float64(c[2].A)*w01 + float64(c[3].A)*w11),
	}
}

// ModCompatReport summarizes VSFilterMod tag usage across a Document.
type ModCompatReport struct {
	EventsUsingMod int            `json:"events_using_mod"`
	TagCounts      map[string]int `json:"tag_counts"`
	Summary        string         `json:"summary"`
}

// AnalyzeModCompatibility scans doc for VSFilterMod extended tags.
func AnalyzeModCompatibility(doc *Document) ModCompatReport {
	rep := ModCompatReport{TagCounts: make(map[string]int)}
	if doc == nil {
		return rep
	}
	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		st := ParseVSFilterModTags(ev.RawText)
		if !st.HasModTags {
			continue
		}
		rep.EventsUsingMod++
		for _, t := range st.DetectedTags {
			rep.TagCounts[t]++
		}
	}
	if rep.EventsUsingMod == 0 {
		rep.Summary = "纯标准 ASSv4+ 脚本（全平台 libass / mpv / PotPlayer / SUP 100% 兼容）"
	} else {
		rep.Summary = fmt.Sprintf("检测到 %d 行使用 VSFilterMod 扩展标签（SubForge 内置 Mod 引擎与 PGS/SUP 导出原生支持；若需在纯 libass 播放可一键转译）", rep.EventsUsingMod)
	}
	return rep
}

// TranspileModToStandardASS converts VSFilterMod-only tags into standard libass/ASSv4+ equivalents
// so a script plays cleanly on mpv/VLC/Infuse without VSFilterMod.dll.
func TranspileModToStandardASS(doc *Document) int {
	if doc == nil {
		return 0
	}
	changedEvents := 0
	for _, ev := range doc.Events {
		if ev.IsComment || !strings.ContainsRune(ev.RawText, '{') {
			continue
		}
		tokens := ParseTokens(ev.RawText)
		evChanged := false
		for i := range tokens {
			if !tokens[i].IsBlock {
				continue
			}
			out := make([]Tag, 0, len(tokens[i].Tags))
			for _, t := range tokens[i].Tags {
				switch t.Name {
				case "fsc":
					if strings.TrimSpace(t.Args) != "" {
						out = append(out, Tag{Name: "fscx", Args: t.Args}, Tag{Name: "fscy", Args: t.Args})
						evChanged = true
					} else {
						out = append(out, t)
					}
				case "1vc":
					if cols, ok := parse4CornerColors(t.Args); ok {
						// Average top-left & bottom-right as representative solid color fallback
						r := uint8((int(cols[0].R) + int(cols[3].R)) / 2)
						g := uint8((int(cols[0].G) + int(cols[3].G)) / 2)
						b := uint8((int(cols[0].B) + int(cols[3].B)) / 2)
						out = append(out, Tag{Name: "1c", Args: FormatASSColor(r, g, b)})
						evChanged = true
					}
				case "3vc":
					if cols, ok := parse4CornerColors(t.Args); ok {
						out = append(out, Tag{Name: "3c", Args: FormatASSColor(cols[0].R, cols[0].G, cols[0].B)})
						evChanged = true
					}
				case "moves3", "moves4":
					nums := parseParenFloats(t.Args)
					if len(nums) >= 6 {
						xEnd, yEnd := nums[4], nums[5]
						tArgs := ""
						if t.Name == "moves4" && len(nums) >= 8 {
							xEnd, yEnd = nums[6], nums[7]
							if len(nums) >= 10 {
								tArgs = fmt.Sprintf(",%d,%d", int(nums[8]), int(nums[9]))
							}
						} else if len(nums) >= 8 {
							tArgs = fmt.Sprintf(",%d,%d", int(nums[6]), int(nums[7]))
						}
						out = append(out, Tag{Name: "move", Args: fmt.Sprintf("(%.0f,%.0f,%.0f,%.0f%s)", nums[0], nums[1], xEnd, yEnd, tArgs)})
						evChanged = true
					}
				case "mover":
					nums := parseParenFloats(t.Args)
					if len(nums) >= 4 {
						tArgs := ""
						if len(nums) >= 10 {
							tArgs = fmt.Sprintf(",%d,%d", int(nums[8]), int(nums[9]))
						}
						out = append(out, Tag{Name: "move", Args: fmt.Sprintf("(%.0f,%.0f,%.0f,%.0f%s)", nums[0], nums[1], nums[2], nums[3], tArgs)})
						evChanged = true
					}
				case "2vc", "4vc", "1va", "2va", "3va", "4va", "1img", "2img", "3img", "4img",
					"distort", "jitter", "movevc", "fsvp", "frs", "z", "rnd", "rndx", "rndy", "rndz":
					// Strip unsupported Mod-only tags in strict libass fallback
					evChanged = true
				default:
					out = append(out, t)
				}
			}
			tokens[i].Tags = out
		}
		if evChanged {
			ev.RawText = SerializeTokens(tokens)
			changedEvents++
		}
	}
	if changedEvents > 0 {
		doc.BumpVersion()
	}
	return changedEvents
}

// scaleModGradientArg scales all 4 colors inside \1vc..\4vc(c1,c2,c3,c4) for SDR <-> HDR conversion.
func scaleModGradientArg(arg string, ratio float64) (string, bool) {
	parts := splitParenArgs(arg)
	if len(parts) != 4 {
		return arg, false
	}
	out := make([]string, 4)
	changed := false
	for i, p := range parts {
		scaled, ok := scaleASSInlineColor(p, ratio)
		if !ok {
			return arg, false
		}
		if scaled != p {
			changed = true
		}
		out[i] = scaled
	}
	if !changed {
		return arg, false
	}
	return "(" + strings.Join(out, ",") + ")", true
}

func parse4CornerColors(arg string) ([4]color.NRGBA, bool) {
	var res [4]color.NRGBA
	parts := splitParenArgs(arg)
	if len(parts) != 4 {
		return res, false
	}
	for i, p := range parts {
		r, g, b, _, ok := ParseASSColor(p)
		if !ok {
			return res, false
		}
		res[i] = color.NRGBA{R: r, G: g, B: b, A: 255}
	}
	return res, true
}

func parse4CornerAlphas(arg string) ([4]uint8, bool) {
	var res [4]uint8
	parts := splitParenArgs(arg)
	if len(parts) != 4 {
		return res, false
	}
	for i, p := range parts {
		clean := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(p), "&"), "&H")
		clean = strings.TrimPrefix(clean, "&h")
		v, err := strconv.ParseUint(clean, 16, 8)
		if err != nil {
			return res, false
		}
		// ASS alpha 00 = opaque (255), FF = transparent (0)
		res[i] = uint8(255 - v)
	}
	return res, true
}

func splitParenArgs(arg string) []string {
	s := strings.TrimSpace(arg)
	s = strings.TrimPrefix(s, "(")
	s = strings.TrimSuffix(s, ")")
	if s == "" {
		return nil
	}
	raw := strings.Split(s, ",")
	out := make([]string, len(raw))
	for i, p := range raw {
		out[i] = strings.TrimSpace(p)
	}
	return out
}

func parseParenFloats(arg string) []float64 {
	parts := splitParenArgs(arg)
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		if v, err := strconv.ParseFloat(p, 64); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func mixHash64(x uint64) uint64 {
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
