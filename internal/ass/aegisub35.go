// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
)

// SyncMismatch reports whether an ASS script's PlayRes, LayoutRes, or YCbCr Matrix
// needs synchronization with an opened video file (matching TypesettingTools/Aegisub 3.5.0 logic).
type SyncMismatch struct {
	NeedsSync          bool   `json:"needs_sync"`
	ResolutionMismatch bool   `json:"resolution_mismatch"`
	MatrixMismatch     bool   `json:"matrix_mismatch"`
	ScriptPlayRes      string `json:"script_play_res"`
	ScriptLayoutRes    string `json:"script_layout_res"`
	ScriptMatrix       string `json:"script_matrix"`
	VideoRes           string `json:"video_res"`
	VideoMatrix        string `json:"video_matrix"`
	Summary            string `json:"summary"`
}

// LayoutRes returns the ASS LayoutResX / LayoutResY headers (falling back to PlayRes if unset).
func (d *Document) LayoutRes() (int, int) {
	lx, _ := strconv.Atoi(d.GetScriptInfo("LayoutResX"))
	ly, _ := strconv.Atoi(d.GetScriptInfo("LayoutResY"))
	if lx <= 0 || ly <= 0 {
		return d.PlayRes()
	}
	return lx, ly
}

// SetLayoutRes sets LayoutResX and LayoutResY in [Script Info].
func (d *Document) SetLayoutRes(w, h int) {
	if w > 0 {
		d.SetScriptInfo("LayoutResX", strconv.Itoa(w))
	}
	if h > 0 {
		d.SetScriptInfo("LayoutResY", strconv.Itoa(h))
	}
}

// SetPlayRes sets PlayResX and PlayResY in [Script Info].
func (d *Document) SetPlayRes(w, h int) {
	if w > 0 {
		d.SetScriptInfo("PlayResX", strconv.Itoa(w))
	}
	if h > 0 {
		d.SetScriptInfo("PlayResY", strconv.Itoa(h))
	}
}

// YCbCrMatrix returns the script's YCbCr Matrix header (e.g. "TV.709", "TV.2020", "None").
func (d *Document) YCbCrMatrix() string {
	return strings.TrimSpace(d.GetScriptInfo("YCbCr Matrix"))
}

// SetYCbCrMatrix updates the YCbCr Matrix header.
func (d *Document) SetYCbCrMatrix(matrix string) {
	d.SetScriptInfo("YCbCr Matrix", strings.TrimSpace(matrix))
}

// CheckResolutionAndMatrixSync follows TypesettingTools/Aegisub 3.5.0 smart sync rules:
// if PlayRes & LayoutRes aspect ratios already match the video, do not nag unnecessarily;
// flag only when unset, aspect ratio diverges, or YCbCr Matrix conflicts.
func CheckResolutionAndMatrixSync(doc *Document, videoW, videoH int, videoColorSpace string) SyncMismatch {
	pw, ph := doc.PlayRes()
	lw, lh := doc.LayoutRes()
	sm := doc.YCbCrMatrix()
	vm := NormalizeVideoYCbCrMatrix(videoColorSpace, videoH)

	res := SyncMismatch{
		ScriptPlayRes:   fmt.Sprintf("%dx%d", pw, ph),
		ScriptLayoutRes: fmt.Sprintf("%dx%d", lw, lh),
		ScriptMatrix:    sm,
		VideoRes:        fmt.Sprintf("%dx%d", videoW, videoH),
		VideoMatrix:     vm,
	}
	if videoW <= 0 || videoH <= 0 {
		return res
	}

	rawPX := strings.TrimSpace(doc.GetScriptInfo("PlayResX"))
	rawPY := strings.TrimSpace(doc.GetScriptInfo("PlayResY"))
	videoAR := float64(videoW) / float64(videoH)
	playAR := float64(pw) / float64(max(1, ph))
	layoutAR := float64(lw) / float64(max(1, lh))

	if rawPX == "" || rawPY == "" || math.Abs(playAR-videoAR) > 0.015 || math.Abs(layoutAR-videoAR) > 0.015 {
		res.ResolutionMismatch = true
	}
	if sm == "" || (!strings.EqualFold(sm, "None") && !strings.EqualFold(sm, vm)) {
		res.MatrixMismatch = true
	}
	res.NeedsSync = res.ResolutionMismatch || res.MatrixMismatch
	if res.NeedsSync {
		var parts []string
		if res.ResolutionMismatch {
			parts = append(parts, fmt.Sprintf("分辨率/宽高比差异(脚本 %s / 片源 %s)", res.ScriptPlayRes, res.VideoRes))
		}
		if res.MatrixMismatch {
			cur := sm
			if cur == "" {
				cur = "未设置"
			}
			parts = append(parts, fmt.Sprintf("色彩矩阵差异(脚本 %s / 片源 %s)", cur, vm))
		}
		res.Summary = strings.Join(parts, " · ")
	}
	return res
}

// NormalizeVideoYCbCrMatrix maps FFmpeg color_space / height metadata to ASS YCbCr Matrix values.
func NormalizeVideoYCbCrMatrix(colorSpace string, videoH int) string {
	cs := strings.ToLower(strings.TrimSpace(colorSpace))
	switch {
	case strings.Contains(cs, "2020"):
		return "TV.2020"
	case strings.Contains(cs, "709"):
		return "TV.709"
	case strings.Contains(cs, "601"), strings.Contains(cs, "smpte170"), strings.Contains(cs, "470bg"):
		return "TV.601"
	case strings.Contains(cs, "240"):
		return "TV.240M"
	default:
		if videoH >= 720 {
			return "TV.709"
		}
		return "TV.601"
	}
}

// SyncWithVideo updates PlayRes, LayoutRes, and YCbCr Matrix to match the opened video.
func SyncWithVideo(doc *Document, videoW, videoH int, videoColorSpace string) {
	if videoW > 0 && videoH > 0 {
		doc.SetPlayRes(videoW, videoH)
		doc.SetLayoutRes(videoW, videoH)
	}
	doc.SetYCbCrMatrix(NormalizeVideoYCbCrMatrix(videoColorSpace, videoH))
}

// ReferencedAutomationScripts extracts any Automation Scripts listed in [Aegisub Project Garbage]
// after applying CVE-2026-92705 (GHSA-67hq-5vgg-6f23) NUL-byte and extension sanitization.
// Scripts are NEVER auto-executed; callers must display them for explicit user consent.
func (d *Document) ReferencedAutomationScripts() []string {
	var out []string
	garbage := d.RawSections["Aegisub Project Garbage"]
	for _, line := range garbage {
		clean := strings.ReplaceAll(line, "\x00", "")
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(clean)), "automation scripts:") {
			continue
		}
		idx := strings.IndexByte(clean, ':')
		if idx < 0 {
			continue
		}
		rawList := strings.TrimSpace(clean[idx+1:])
		for _, item := range strings.Split(rawList, "|") {
			p := strings.TrimSpace(strings.ReplaceAll(item, "\x00", ""))
			if p == "" {
				continue
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext != ".lua" && ext != ".moon" {
				continue
			}
			out = append(out, p)
		}
	}
	return out
}

// LinearStretchTiming proportionally retimes all events using 2 sync anchor points
// (TypesettingTools/Aegisub Issue #405: PAL speedup 25<->23.976fps or drifted release sync).
func LinearStretchTiming(doc *Document, srcStartMS, srcEndMS, dstStartMS, dstEndMS int64, targetIDs map[uint64]bool) int {
	if srcEndMS <= srcStartMS || dstEndMS <= dstStartMS {
		return 0
	}
	scale := float64(dstEndMS-dstStartMS) / float64(srcEndMS-srcStartMS)
	mapTS := func(t int64) int64 {
		v := float64(dstStartMS) + float64(t-srcStartMS)*scale
		if v < 0 {
			return 0
		}
		return int64(math.Round(v))
	}
	changed := 0
	for _, ev := range doc.Events {
		if len(targetIDs) > 0 && !targetIDs[ev.ID] {
			continue
		}
		ns := mapTS(ev.StartMS)
		ne := mapTS(ev.EndMS)
		if ne <= ns {
			ne = ns + 80
		}
		ev.StartMS = ns
		ev.EndMS = ne
		changed++
	}
	return changed
}

// TimingCleanupReport summarizes fixes made to fragmented AI/SRT subtitle timings (Issue #565).
type TimingCleanupReport struct {
	RemovedZeroLines int `json:"removed_zero_lines"`
	ExtendedShort    int `json:"extended_short"`
	MergedAdjacent   int `json:"merged_adjacent"`
}

// CleanFragmentedTimings removes 0ms ghost lines, enforces minimum readable duration,
// and optionally merges ultra-short adjacent fragments with the same style & actor.
func CleanFragmentedTimings(doc *Document, minDurationMS, mergeGapMS int64) TimingCleanupReport {
	if minDurationMS <= 0 {
		minDurationMS = 600
	}
	var rep TimingCleanupReport
	kept := make([]*Event, 0, len(doc.Events))

	for _, ev := range doc.Events {
		if ev.IsComment {
			kept = append(kept, ev)
			continue
		}
		// 1. Remove 0ms / negative ghost lines with empty or trivial duration
		if ev.EndMS <= ev.StartMS {
			rep.RemovedZeroLines++
			continue
		}
		// 2. Merge tiny adjacent fragments if within mergeGapMS & same style/actor
		if mergeGapMS > 0 && len(kept) > 0 {
			prev := kept[len(kept)-1]
			if !prev.IsComment && prev.Style == ev.Style && prev.Actor == ev.Actor &&
				ev.StartMS >= prev.EndMS && (ev.StartMS-prev.EndMS) <= mergeGapMS &&
				(prev.DurationMS() < minDurationMS || ev.DurationMS() < minDurationMS) {
				prev.EndMS = max(prev.EndMS, ev.EndMS)
				if strings.TrimSpace(ev.RawText) != "" {
					prev.RawText = strings.TrimSpace(prev.RawText) + " " + strings.TrimSpace(ev.RawText)
				}
				rep.MergedAdjacent++
				continue
			}
		}
		kept = append(kept, ev)
	}

	// 3. Enforce minimum duration without overlapping the next same-style dialogue line
	for i, ev := range kept {
		if ev.IsComment || ev.DurationMS() >= minDurationMS {
			continue
		}
		targetEnd := ev.StartMS + minDurationMS
		if i+1 < len(kept) && !kept[i+1].IsComment && kept[i+1].Style == ev.Style && kept[i+1].StartMS > ev.StartMS {
			if targetEnd > kept[i+1].StartMS {
				targetEnd = kept[i+1].StartMS
			}
		}
		if targetEnd > ev.EndMS {
			ev.EndMS = targetEnd
			rep.ExtendedShort++
		}
	}

	doc.Events = kept
	return rep
}

// FoldGroup represents a collapsible subtitle range (arch1t3cht's signature Line Folding feature).
type FoldGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	EventIDs  []uint64 `json:"event_ids"`
	Collapsed bool   `json:"collapsed"`
}

// FoldRangeComment returns a lossless Aegisub-compatible comment marker for a fold group.
func FoldRangeComment(name string, count int) string {
	return fmt.Sprintf("; SubForge Fold: %s (%d lines)", name, count)
}
