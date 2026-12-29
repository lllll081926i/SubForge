// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// TPPOptions configures Aegisub's iconic Timing Post-Processor (dialog_timing_processor.cpp).
type TPPOptions struct {
	EnableLeadInOut   bool    `json:"enable_lead_in_out"`
	LeadInMS          int64   `json:"lead_in_ms"`  // e.g. 50ms
	LeadOutMS         int64   `json:"lead_out_ms"` // e.g. 120ms
	EnableAdjacent    bool    `json:"enable_adjacent"`
	AdjacentGapMS     int64   `json:"adjacent_gap_ms"` // bridge gaps <= this (e.g. 300ms)
	AdjacentBias      float64 `json:"adjacent_bias"`   // 0.0=extend prev end, 1.0=pull next start, 0.8=Aegisub default
	EnableKeyframes   bool    `json:"enable_keyframes"`
	KeyframesMS       []int64 `json:"keyframes_ms"`
	VideoDurationMS   int64   `json:"video_duration_ms"` // treated as final synthetic keyframe (Aegisub #758)
	KFStartBeforeMS   int64   `json:"kf_start_before_ms"`
	KFStartAfterMS    int64   `json:"kf_start_after_ms"`
	KFEndBeforeMS     int64   `json:"kf_end_before_ms"`
	KFEndAfterMS      int64   `json:"kf_end_after_ms"`
	TargetStyles      []string `json:"target_styles"` // empty = all dialogue lines
}

// DefaultTPPOptions returns industry-standard fansubbing TPP presets.
func DefaultTPPOptions(keyframesMS []int64, videoDurMS int64) TPPOptions {
	return TPPOptions{
		EnableLeadInOut: true,
		LeadInMS:        50,
		LeadOutMS:       120,
		EnableAdjacent:  true,
		AdjacentGapMS:   280,
		AdjacentBias:    0.8,
		EnableKeyframes: true,
		KeyframesMS:     keyframesMS,
		VideoDurationMS: videoDurMS,
		KFStartBeforeMS: 120,
		KFStartAfterMS:  160,
		KFEndBeforeMS:   160,
		KFEndAfterMS:    120,
	}
}

// TPPReport summarizes Timing Post-Processor adjustments.
type TPPReport struct {
	LeadInAdjusted  int `json:"lead_in_adjusted"`
	LeadOutAdjusted int `json:"lead_out_adjusted"`
	AdjacentBridged int `json:"adjacent_bridged"`
	KeyframesSnapped int `json:"keyframes_snapped"`
}

// TimingPostProcess applies Aegisub's 3-stage Timing Post-Processor:
// 1) Lead-in/Lead-out, 2) Adjacent gap bridging with bias, 3) Asymmetric keyframe snapping.
func TimingPostProcess(doc *Document, opts TPPOptions) TPPReport {
	var rep TPPReport
	styleOK := map[string]bool{}
	for _, st := range opts.TargetStyles {
		styleOK[st] = true
	}
	matches := func(ev *Event) bool {
		if ev == nil || ev.IsComment {
			return false
		}
		if len(styleOK) > 0 && !styleOK[ev.Style] {
			return false
		}
		return true
	}

	var active []*Event
	for _, ev := range doc.Events {
		if matches(ev) {
			active = append(active, ev)
		}
	}
	if len(active) == 0 {
		return rep
	}

	// Sort a working view by StartMS so adjacent bridging & overlap guards are accurate
	sorted := append([]*Event(nil), active...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].StartMS != sorted[j].StartMS {
			return sorted[i].StartMS < sorted[j].StartMS
		}
		return sorted[i].EndMS < sorted[j].EndMS
	})

	// Stage 1: Lead-in & Lead-out (preventing accidental overlap with adjacent dialogue)
	if opts.EnableLeadInOut {
		for i, ev := range sorted {
			if opts.LeadInMS > 0 {
				ns := max(int64(0), ev.StartMS-opts.LeadInMS)
				if i > 0 && sorted[i-1].Style == ev.Style && sorted[i-1].EndMS <= ev.StartMS && ns < sorted[i-1].EndMS {
					ns = sorted[i-1].EndMS
				}
				if ns != ev.StartMS {
					ev.StartMS = ns
					rep.LeadInAdjusted++
				}
			}
			if opts.LeadOutMS > 0 {
				ne := ev.EndMS + opts.LeadOutMS
				if opts.VideoDurationMS > 0 && ne > opts.VideoDurationMS {
					ne = opts.VideoDurationMS
				}
				if i+1 < len(sorted) && sorted[i+1].Style == ev.Style && sorted[i+1].StartMS >= ev.EndMS && ne > sorted[i+1].StartMS {
					ne = sorted[i+1].StartMS
				}
				if ne != ev.EndMS {
					ev.EndMS = ne
					rep.LeadOutAdjusted++
				}
			}
		}
	}

	// Stage 2: Make adjacent times continuous (bridge gaps <= AdjacentGapMS with bias)
	if opts.EnableAdjacent && opts.AdjacentGapMS > 0 {
		bias := opts.AdjacentBias
		if bias < 0 {
			bias = 0
		}
		if bias > 1 {
			bias = 1
		}
		for i := 0; i+1 < len(sorted); i++ {
			a, b := sorted[i], sorted[i+1]
			if a.Style != b.Style {
				continue
			}
			gap := b.StartMS - a.EndMS
			if gap > 0 && gap <= opts.AdjacentGapMS {
				meet := a.EndMS + int64(math.Round(float64(gap)*(1.0-bias)))
				a.EndMS = meet
				b.StartMS = meet
				rep.AdjacentBridged++
			}
		}
	}

	// Stage 3: Keyframe Snapping (asymmetric before/after thresholds + final frame as keyframe)
	if opts.EnableKeyframes {
		kfs := append([]int64(nil), opts.KeyframesMS...)
		if opts.VideoDurationMS > 0 {
			kfs = append(kfs, opts.VideoDurationMS)
		}
		sort.Slice(kfs, func(i, j int) bool { return kfs[i] < kfs[j] })
		if len(kfs) > 0 {
			snap := func(ts, maxBefore, maxAfter int64) (int64, bool) {
				idx := sort.Search(len(kfs), func(i int) bool { return kfs[i] >= ts })
				best := ts
				bestDist := int64(1 << 60)
				found := false
				if idx < len(kfs) {
					diff := kfs[idx] - ts
					if diff <= maxAfter && diff < bestDist {
						best = kfs[idx]
						bestDist = diff
						found = true
					}
				}
				if idx > 0 {
					diff := ts - kfs[idx-1]
					if diff <= maxBefore && diff < bestDist {
						best = kfs[idx-1]
						bestDist = diff
						found = true
					}
				}
				return best, found
			}
			for _, ev := range sorted {
				if ns, ok := snap(ev.StartMS, opts.KFStartBeforeMS, opts.KFStartAfterMS); ok && ns < ev.EndMS-40 {
					if ns != ev.StartMS {
						ev.StartMS = ns
						rep.KeyframesSnapped++
					}
				}
				if ne, ok := snap(ev.EndMS, opts.KFEndBeforeMS, opts.KFEndAfterMS); ok && ne > ev.StartMS+40 {
					if ne != ev.EndMS {
						ev.EndMS = ne
						rep.KeyframesSnapped++
					}
				}
			}
		}
	}

	return rep
}

// ShiftTimesOptions configures Aegisub's iconic Shift Times dialog (Ctrl+I).
type ShiftTimesOptions struct {
	DeltaMS       int64           `json:"delta_ms"`
	DeltaFrames   int64           `json:"delta_frames"` // if non-zero, converted via FPS
	FPS           float64         `json:"fps"`
	Backward      bool            `json:"backward"`
	SelectionMode string          `json:"selection_mode"` // "all" | "selected" | "selection_onward"
	BoundaryMode  string          `json:"boundary_mode"`  // "both" | "start_only" | "end_only"
	SelectedIDs   map[uint64]bool `json:"-"`
}

// ShiftTimes shifts timestamps across all, selected, or selection-onward rows by ms or frames.
func ShiftTimes(doc *Document, opts ShiftTimesOptions) int {
	delta := opts.DeltaMS
	if opts.DeltaFrames != 0 {
		fps := opts.FPS
		if fps <= 0 {
			fps = 23.976
		}
		delta = int64(math.Round(float64(opts.DeltaFrames) * 1000.0 / fps))
	}
	if opts.Backward && delta > 0 {
		delta = -delta
	}
	if delta == 0 {
		return 0
	}

	firstSelIdx := -1
	if opts.SelectionMode == "selection_onward" {
		for i, ev := range doc.Events {
			if opts.SelectedIDs[ev.ID] {
				firstSelIdx = i
				break
			}
		}
	}

	moved := 0
	for i, ev := range doc.Events {
		switch opts.SelectionMode {
		case "selected":
			if !opts.SelectedIDs[ev.ID] {
				continue
			}
		case "selection_onward":
			if firstSelIdx < 0 || i < firstSelIdx {
				continue
			}
		}
		switch opts.BoundaryMode {
		case "start_only":
			ev.StartMS = max(int64(0), ev.StartMS+delta)
			if ev.EndMS <= ev.StartMS {
				ev.EndMS = ev.StartMS + 80
			}
		case "end_only":
			ev.EndMS = max(ev.StartMS+80, ev.EndMS+delta)
		default:
			ev.StartMS = max(int64(0), ev.StartMS+delta)
			ev.EndMS = max(ev.StartMS+80, ev.EndMS+delta)
		}
		moved++
	}
	return moved
}

// ResampleReport describes coordinates and styles scaled by ResampleResolution.
type ResampleReport struct {
	SrcRes        string  `json:"src_res"`
	DstRes        string  `json:"dst_res"`
	ScaleX        float64 `json:"scale_x"`
	ScaleY        float64 `json:"scale_y"`
	StylesScaled  int     `json:"styles_scaled"`
	EventsTouched int     `json:"events_touched"`
}

var (
	rePosOrg    = regexp.MustCompile(`\\(pos|org)\(\s*(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s*\)`)
	reMoveTag   = regexp.MustCompile(`\\move\(\s*(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)(?:\s*,\s*(-?\d+)\s*,\s*(-?\d+))?\s*\)`)
	reRectClip  = regexp.MustCompile(`\\(i?clip)\(\s*(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s*\)`)
	reVecClip   = regexp.MustCompile(`\\(i?clip)\(([^()]+)\)`)
	reScalarTag = regexp.MustCompile(`\\(fs|bord|xbord|ybord|shad|xshad|yshad|fsp)(-?\d+(?:\.\d+)?)`)
	reCoordPair = regexp.MustCompile(`(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)`)
)

// ResampleResolution scales an entire ASS script (Styles, Margins, \pos, \move, \org,
// rectangular & vector \clip/\iclip, \fs, \bord, \shad, \fsp) from PlayRes to (dstX, dstY).
func ResampleResolution(doc *Document, dstX, dstY int) ResampleReport {
	srcX, srcY := doc.PlayRes()
	if dstX <= 0 || dstY <= 0 || (srcX == dstX && srcY == dstY) {
		return ResampleReport{
			SrcRes: fmt.Sprintf("%dx%d", srcX, srcY),
			DstRes: fmt.Sprintf("%dx%d", dstX, dstY),
			ScaleX: 1, ScaleY: 1,
		}
	}
	sx := float64(dstX) / float64(srcX)
	sy := float64(dstY) / float64(srcY)
	rep := ResampleReport{
		SrcRes: fmt.Sprintf("%dx%d", srcX, srcY),
		DstRes: fmt.Sprintf("%dx%d", dstX, dstY),
		ScaleX: sx, ScaleY: sy,
	}

	// 1. Scale Styles
	for i := range doc.Styles {
		st := &doc.Styles[i]
		st.Fontsize = round2(st.Fontsize * sy)
		st.Outline = round2(st.Outline * sy)
		st.Shadow = round2(st.Shadow * sy)
		st.Spacing = round2(st.Spacing * sx)
		st.MarginL = int(math.Round(float64(st.MarginL) * sx))
		st.MarginR = int(math.Round(float64(st.MarginR) * sx))
		st.MarginV = int(math.Round(float64(st.MarginV) * sy))
		rep.StylesScaled++
	}

	// 2. Scale inline override tags in all Events
	for _, ev := range doc.Events {
		ev.MarginL = int(math.Round(float64(ev.MarginL) * sx))
		ev.MarginR = int(math.Round(float64(ev.MarginR) * sx))
		ev.MarginV = int(math.Round(float64(ev.MarginV) * sy))
		if !strings.Contains(ev.RawText, "{") {
			continue
		}
		orig := ev.RawText
		var out strings.Builder
		i := 0
		for i < len(orig) {
			open := strings.IndexByte(orig[i:], '{')
			if open < 0 {
				out.WriteString(orig[i:])
				break
			}
			out.WriteString(orig[i : i+open])
			end := strings.IndexByte(orig[i+open:], '}')
			if end < 0 {
				out.WriteString(orig[i+open:])
				break
			}
			block := orig[i+open : i+open+end+1]
			block = scaleOverrideBlock(block, sx, sy)
			out.WriteString(block)
			i = i + open + end + 1
		}
		res := out.String()
		if res != orig {
			ev.RawText = res
			rep.EventsTouched++
		}
	}

	doc.SetPlayRes(dstX, dstY)
	doc.SetLayoutRes(dstX, dstY)
	return rep
}

func scaleOverrideBlock(block string, sx, sy float64) string {
	block = rePosOrg.ReplaceAllStringFunc(block, func(m string) string {
		sm := rePosOrg.FindStringSubmatch(m)
		x, _ := strconv.ParseFloat(sm[2], 64)
		y, _ := strconv.ParseFloat(sm[3], 64)
		return fmt.Sprintf(`\%s(%s,%s)`, sm[1], fmtFloat(round2(x*sx)), fmtFloat(round2(y*sy)))
	})
	block = reMoveTag.ReplaceAllStringFunc(block, func(m string) string {
		sm := reMoveTag.FindStringSubmatch(m)
		x1, _ := strconv.ParseFloat(sm[1], 64)
		y1, _ := strconv.ParseFloat(sm[2], 64)
		x2, _ := strconv.ParseFloat(sm[3], 64)
		y2, _ := strconv.ParseFloat(sm[4], 64)
		if sm[5] != "" && sm[6] != "" {
			return fmt.Sprintf(`\move(%s,%s,%s,%s,%s,%s)`,
				fmtFloat(round2(x1*sx)), fmtFloat(round2(y1*sy)),
				fmtFloat(round2(x2*sx)), fmtFloat(round2(y2*sy)), sm[5], sm[6])
		}
		return fmt.Sprintf(`\move(%s,%s,%s,%s)`,
			fmtFloat(round2(x1*sx)), fmtFloat(round2(y1*sy)),
			fmtFloat(round2(x2*sx)), fmtFloat(round2(y2*sy)))
	})
	block = reRectClip.ReplaceAllStringFunc(block, func(m string) string {
		sm := reRectClip.FindStringSubmatch(m)
		x1, _ := strconv.ParseFloat(sm[2], 64)
		y1, _ := strconv.ParseFloat(sm[3], 64)
		x2, _ := strconv.ParseFloat(sm[4], 64)
		y2, _ := strconv.ParseFloat(sm[5], 64)
		return fmt.Sprintf(`\%s(%s,%s,%s,%s)`, sm[1],
			fmtFloat(round2(x1*sx)), fmtFloat(round2(y1*sy)),
			fmtFloat(round2(x2*sx)), fmtFloat(round2(y2*sy)))
	})
	block = reVecClip.ReplaceAllStringFunc(block, func(m string) string {
		if reRectClip.MatchString(m) {
			return m
		}
		sm := reVecClip.FindStringSubmatch(m)
		scaledBody := reCoordPair.ReplaceAllStringFunc(sm[2], func(pair string) string {
			pm := reCoordPair.FindStringSubmatch(pair)
			x, _ := strconv.ParseFloat(pm[1], 64)
			y, _ := strconv.ParseFloat(pm[2], 64)
			return fmt.Sprintf("%s %s", fmtFloat(round2(x*sx)), fmtFloat(round2(y*sy)))
		})
		return fmt.Sprintf(`\%s(%s)`, sm[1], scaledBody)
	})
	block = reScalarTag.ReplaceAllStringFunc(block, func(m string) string {
		sm := reScalarTag.FindStringSubmatch(m)
		v, _ := strconv.ParseFloat(sm[2], 64)
		scale := sy
		if sm[1] == "xbord" || sm[1] == "xshad" || sm[1] == "fsp" {
			scale = sx
		}
		return fmt.Sprintf(`\%s%s`, sm[1], fmtFloat(round2(v*scale)))
	})
	return block
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// SelectLinesOptions configures Aegisub's Select Lines dialog (including duration/CPS filters from Issue #565).
type SelectLinesOptions struct {
	Pattern       string  `json:"pattern"`
	UseRegex      bool    `json:"use_regex"`
	Field         string  `json:"field"`          // "text" | "style" | "actor" | "effect"
	Action        string  `json:"action"`         // "set" | "add" | "subtract" | "intersect" | "invert"
	MinDurationMS int64   `json:"min_duration_ms"`
	MaxDurationMS int64   `json:"max_duration_ms"`
	MinCPS        float64 `json:"min_cps"`
	OnlyComments  bool    `json:"only_comments"`
	OnlyDialogue  bool    `json:"only_dialogue"`
}

// SelectLines evaluates conditions across doc.Events and returns the updated selected ID set.
func SelectLines(doc *Document, opts SelectLinesOptions, current map[uint64]bool) (map[uint64]bool, error) {
	var rx *regexp.Regexp
	if opts.Pattern != "" && opts.UseRegex {
		var err error
		rx, err = regexp.Compile(opts.Pattern)
		if err != nil {
			return nil, err
		}
	}

	matched := make(map[uint64]bool)
	for _, ev := range doc.Events {
		if opts.OnlyComments && !ev.IsComment {
			continue
		}
		if opts.OnlyDialogue && ev.IsComment {
			continue
		}
		dur := ev.DurationMS()
		if opts.MinDurationMS > 0 && dur < opts.MinDurationMS {
			continue
		}
		if opts.MaxDurationMS > 0 && dur > opts.MaxDurationMS {
			continue
		}
		if opts.MinCPS > 0 {
			plain := StripTags(ev.RawText)
			chars := len([]rune(strings.ReplaceAll(plain, " ", "")))
			cps := 0.0
			if dur > 0 {
				cps = float64(chars) / (float64(dur) / 1000.0)
			}
			if cps < opts.MinCPS {
				continue
			}
		}
		if opts.Pattern != "" {
			var hay string
			switch opts.Field {
			case "style":
				hay = ev.Style
			case "actor":
				hay = ev.Actor
			case "effect":
				hay = ev.Effect
			default:
				hay = ev.RawText
			}
			if rx != nil {
				if !rx.MatchString(hay) {
					continue
				}
			} else if !strings.Contains(strings.ToLower(hay), strings.ToLower(opts.Pattern)) {
				continue
			}
		}
		matched[ev.ID] = true
	}

	out := make(map[uint64]bool)
	switch opts.Action {
	case "add":
		for id := range current {
			out[id] = true
		}
		for id := range matched {
			out[id] = true
		}
	case "subtract":
		for id := range current {
			if !matched[id] {
				out[id] = true
			}
		}
	case "intersect":
		for id := range current {
			if matched[id] {
				out[id] = true
			}
		}
	case "invert":
		for _, ev := range doc.Events {
			if !matched[ev.ID] {
				out[ev.ID] = true
			}
		}
	default: // "set"
		out = matched
	}
	return out, nil
}

// JoinEvents merges all targetIDs into a single event at the position of the first selected row.
// mode="concatenate" joins texts with \N; mode="keep_first" preserves only the first line's text.
func JoinEvents(doc *Document, targetIDs map[uint64]bool, mode string) int {
	if len(targetIDs) < 2 {
		return 0
	}
	var merged []*Event
	var first *Event
	var texts []string
	removed := 0

	for _, ev := range doc.Events {
		if !targetIDs[ev.ID] {
			merged = append(merged, ev)
			continue
		}
		if first == nil {
			first = ev
			texts = append(texts, ev.RawText)
			merged = append(merged, ev)
		} else {
			if ev.StartMS < first.StartMS {
				first.StartMS = ev.StartMS
			}
			if ev.EndMS > first.EndMS {
				first.EndMS = ev.EndMS
			}
			texts = append(texts, ev.RawText)
			removed++
		}
	}
	if first != nil && mode != "keep_first" {
		first.RawText = strings.Join(texts, `\N`)
	}
	doc.Events = merged
	return removed
}

// ExportFilterOptions configures Aegisub's Export Subtitles filter pipeline.
type ExportFilterOptions struct {
	StripComments bool    `json:"strip_comments"`
	StripEmpty    bool    `json:"strip_empty"`
	SrcFPS        float64 `json:"src_fps"` // e.g. 23.976
	DstFPS        float64 `json:"dst_fps"` // e.g. 25.000
}

// ApplyExportFilters returns a filtered clone of doc ready for distribution without mutating doc.
func ApplyExportFilters(doc *Document, opts ExportFilterOptions) *Document {
	cp := doc.Clone()
	scale := 1.0
	if opts.SrcFPS > 0 && opts.DstFPS > 0 && math.Abs(opts.SrcFPS-opts.DstFPS) > 1e-4 {
		scale = opts.SrcFPS / opts.DstFPS
	}
	out := make([]*Event, 0, len(cp.Events))
	for _, ev := range cp.Events {
		if opts.StripComments && ev.IsComment {
			continue
		}
		if opts.StripEmpty && strings.TrimSpace(StripTags(ev.RawText)) == "" {
			continue
		}
		if scale != 1.0 {
			ev.StartMS = int64(math.Round(float64(ev.StartMS) * scale))
			ev.EndMS = max(ev.StartMS+40, int64(math.Round(float64(ev.EndMS)*scale)))
		}
		out = append(out, ev)
	}
	cp.Events = out
	return cp
}
