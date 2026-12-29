// SPDX-License-Identifier: GPL-3.0-or-later
// Package fx implements built-in native replacements for popular Aegisub Lua scripts
// (unanimated HYDRA/BlurAndGlow/Colorize/FadeWorks/ScriptCleanup/ShiftCut/QC,
// arch1t3cht Perspective/FBF-ifier/CenterTimes, Aegisub-Motion, tp7/Sushi, and assfonts).
package fx

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/subforge/subforge/internal/ass"
)

// ApplyBlurAndGlow duplicates selected lines into a blurred outer-glow underlayer + crisp foreground.
func ApplyBlurAndGlow(doc *ass.Document, targetIDs map[uint64]bool, blur float64, glowBord float64, glowHex string) int {
	gr, gg, gb := parseHexRGB(glowHex)
	glowColor := ass.FormatASSColor(gr, gg, gb)
	out := make([]*ass.Event, 0, len(doc.Events))
	added := 0
	for _, ev := range doc.Events {
		if targetIDs != nil && !targetIDs[ev.ID] {
			out = append(out, ev)
			continue
		}
		if ev.IsComment {
			out = append(out, ev)
			continue
		}
		glow := ev.Clone()
		glow.ID = ass.NewEventID()
		if glow.Layer > 0 {
			glow.Layer--
		}
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "bord", fmtNum(glowBord))
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "blur", fmtNum(blur))
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "3c", glowColor)
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "3a", "&H48&")
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "1a", "&HFF&")

		top := ev.Clone()
		top.RawText = ass.SetOrReplaceTag(top.RawText, "blur", fmtNum(math.Max(0.6, blur*0.35)))
		out = append(out, glow, top)
		added++
	}
	doc.Events = out
	return added
}

// ApplyColorizeGradient applies a smooth per-character horizontal color gradient (unanimated Colorize),
// preserving ASS escape sequences (\N, \n, \h) intact.
func ApplyColorizeGradient(doc *ass.Document, targetIDs map[uint64]bool, startHex, endHex string) int {
	r1, g1, b1 := parseHexRGB(startHex)
	r2, g2, b2 := parseHexRGB(endHex)
	count := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			continue
		}
		tokens := ass.ParseTokens(ev.RawText)
		// Count total visible units (excluding \N, \n, \h escape sequences)
		totalChars := 0
		for _, tok := range tokens {
			if tok.IsBlock {
				continue
			}
			rs := []rune(tok.Text)
			for i := 0; i < len(rs); i++ {
				if rs[i] == '\\' && i+1 < len(rs) && (rs[i+1] == 'N' || rs[i+1] == 'n' || rs[i+1] == 'h') {
					i++
					continue
				}
				totalChars++
			}
		}
		if totalChars <= 1 {
			continue
		}
		var b strings.Builder
		b.Grow(len(ev.RawText) + totalChars*14)
		idx := 0
		for _, tok := range tokens {
			if tok.IsBlock {
				b.WriteString(ass.SerializeTokens([]ass.Token{tok}))
				continue
			}
			rs := []rune(tok.Text)
			for i := 0; i < len(rs); i++ {
				if rs[i] == '\\' && i+1 < len(rs) && (rs[i+1] == 'N' || rs[i+1] == 'n' || rs[i+1] == 'h') {
					b.WriteRune(rs[i])
					b.WriteRune(rs[i+1])
					i++
					continue
				}
				t := float64(idx) / float64(totalChars-1)
				cr, cg, cb := ass.InterpolateColor(r1, g1, b1, r2, g2, b2, t)
				b.WriteString(`{\1c`)
				b.WriteString(ass.FormatASSColor(cr, cg, cb))
				b.WriteByte('}')
				b.WriteRune(rs[i])
				idx++
			}
		}
		ev.RawText = ass.CleanRedundantTags(b.String())
		count++
	}
	return count
}

// ApplyFadeWorks applies \fad(inMS, outMS) to selected events.
func ApplyFadeWorks(doc *ass.Document, targetIDs map[uint64]bool, inMS, outMS int) int {
	n := 0
	args := fmt.Sprintf("(%d,%d)", inMS, outMS)
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			continue
		}
		ev.RawText = ass.SetOrReplaceTag(ev.RawText, "fad", args)
		n++
	}
	return n
}

// ApplyHYDRA batch-sets arbitrary override tags on selected lines (unanimated HYDRA).
func ApplyHYDRA(doc *ass.Document, targetIDs map[uint64]bool, tags map[string]string) int {
	n := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			continue
		}
		for k, v := range tags {
			ev.RawText = ass.SetOrReplaceTag(ev.RawText, k, v)
		}
		n++
	}
	return n
}

// BakeFBF converts selected animated lines into frame-by-frame static lines (arch.FBF-ifier).
func BakeFBF(doc *ass.Document, targetIDs map[uint64]bool, fps float64) int {
	if fps <= 0 {
		fps = 24000.0 / 1001.0
	}
	frameMS := 1000.0 / fps
	out := make([]*ass.Event, 0, len(doc.Events))
	baked := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment || ev.EndMS <= ev.StartMS {
			out = append(out, ev)
			continue
		}
		nFrames := int(math.Max(1, math.Round(float64(ev.EndMS-ev.StartMS)/frameMS)))
		// Hoist fade detection and tag stripping out of the per-frame loop
		hasFade := ass.HasFadeOnlyAnimation(ev.RawText)
		baseText := ev.RawText
		fadeInMS, fadeOutMS := 250.0, 250.0
		if hasFade {
			baseText = stripFadeTag(ev.RawText)
			if fi, fo, ok := parseSimpleFadArgs(ev.RawText); ok {
				fadeInMS, fadeOutMS = fi, fo
			}
		}
		for f := 0; f < nFrames; f++ {
			t0 := ev.StartMS + int64(math.Round(float64(f)*frameMS))
			t1 := ev.StartMS + int64(math.Round(float64(f+1)*frameMS))
			if t1 > ev.EndMS {
				t1 = ev.EndMS
			}
			if t1 <= t0 {
				continue
			}
			cp := ev.Clone()
			cp.ID = ass.NewEventID()
			cp.StartMS = t0
			cp.EndMS = t1
			if hasFade {
				mid := float64(t0+t1)/2.0 - float64(ev.StartMS)
				rem := float64(ev.EndMS) - float64(t0+t1)/2.0
				alpha := 1.0
				if fadeInMS > 0 && mid < fadeInMS {
					alpha = math.Min(alpha, math.Max(0, mid/fadeInMS))
				}
				if fadeOutMS > 0 && rem < fadeOutMS {
					alpha = math.Min(alpha, math.Max(0, rem/fadeOutMS))
				}
				aByte := uint8(math.Round((1.0 - alpha) * 255.0))
				cp.RawText = ass.SetOrReplaceTag(baseText, "alpha", fmt.Sprintf("&H%02X&", aByte))
			}
			out = append(out, cp)
		}
		baked++
	}
	doc.Events = out
	return baked
}

func parseSimpleFadArgs(raw string) (float64, float64, bool) {
	for _, tok := range ass.ParseTokens(raw) {
		if !tok.IsBlock {
			continue
		}
		for _, t := range tok.Tags {
			if t.Name == "fad" {
				s := strings.Trim(strings.TrimSpace(t.Args), "()")
				parts := strings.Split(s, ",")
				if len(parts) == 2 {
					a, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
					b, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
					if err1 == nil && err2 == nil {
						return a, b, true
					}
				}
			}
		}
	}
	return 250, 250, false
}

func stripFadeTag(raw string) string {
	tokens := ass.ParseTokens(raw)
	for i := range tokens {
		if !tokens[i].IsBlock {
			continue
		}
		var kept []ass.Tag
		for _, t := range tokens[i].Tags {
			if t.Name != "fad" && t.Name != "fade" {
				kept = append(kept, t)
			}
		}
		tokens[i].Tags = kept
	}
	return ass.SerializeTokens(tokens)
}

// CenterTimes aligns every event's centisecond start/end to the center of its video frame (arch.CenterTimes).
func CenterTimes(doc *ass.Document, fps float64) int {
	if fps <= 0 {
		fps = 24000.0 / 1001.0
	}
	frameMS := 1000.0 / fps
	count := 0
	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		sFrame := math.Round(float64(ev.StartMS) / frameMS)
		eFrame := math.Round(float64(ev.EndMS) / frameMS)
		ev.StartMS = int64(math.Round((sFrame+0.5)*frameMS/10.0)) * 10
		ev.EndMS = int64(math.Round((eFrame+0.5)*frameMS/10.0)) * 10
		if ev.EndMS <= ev.StartMS {
			ev.EndMS = ev.StartMS + int64(math.Ceil(frameMS))
		}
		count++
	}
	return count
}

// SnapToKeyframes snaps subtitle boundaries within thresholdMS to video scene cuts (ShiftCut / TPP)
// using O(E log K) binary search.
func SnapToKeyframes(doc *ass.Document, keyframesMS []int64, thresholdMS int64) int {
	if len(keyframesMS) == 0 || thresholdMS <= 0 {
		return 0
	}
	sortedKF := keyframesMS
	isSorted := true
	for i := 1; i < len(sortedKF); i++ {
		if sortedKF[i] < sortedKF[i-1] {
			isSorted = false
			break
		}
	}
	if !isSorted {
		sortedKF = append([]int64(nil), keyframesMS...)
		sort.Slice(sortedKF, func(i, j int) bool { return sortedKF[i] < sortedKF[j] })
	}

	nearest := func(ms int64) (int64, bool) {
		idx := sort.Search(len(sortedKF), func(i int) bool { return sortedKF[i] >= ms })
		best := ms
		bestDiff := thresholdMS + 1
		if idx < len(sortedKF) {
			d := sortedKF[idx] - ms
			if d <= thresholdMS && d < bestDiff {
				bestDiff = d
				best = sortedKF[idx]
			}
		}
		if idx > 0 {
			d := ms - sortedKF[idx-1]
			if d <= thresholdMS && d < bestDiff {
				bestDiff = d
				best = sortedKF[idx-1]
			}
		}
		return best, bestDiff <= thresholdMS
	}

	snapped := 0
	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		if s, ok := nearest(ev.StartMS); ok && s < ev.EndMS {
			ev.StartMS = s
			snapped++
		}
		if e, ok := nearest(ev.EndMS); ok && e > ev.StartMS {
			ev.EndMS = e
			snapped++
		}
	}
	return snapped
}

// ScriptCleanup cleans redundant tags and removes empty comments across the whole document.
func ScriptCleanup(doc *ass.Document) int {
	cleaned := 0
	out := make([]*ass.Event, 0, len(doc.Events))
	for _, ev := range doc.Events {
		if ev.IsComment && strings.TrimSpace(ev.RawText) == "" {
			cleaned++
			continue
		}
		next := ass.CleanRedundantTags(ev.RawText)
		if next != ev.RawText {
			ev.RawText = next
			cleaned++
		}
		out = append(out, ev)
	}
	doc.Events = out
	return cleaned
}

// BalanceLineBreak inserts a balanced \N break for long CJK/Latin subtitles (unanimated LineBreaker),
// skipping ASS `{...}` override tag blocks so tags are never split in half.
func BalanceLineBreak(text string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 22
	}
	if strings.Contains(text, `\N`) {
		return text
	}
	runes := []rune(text)
	// Map visible rune positions (outside {...}) to their index in runes
	visPos := make([]int, 0, len(runes))
	inTag := false
	for i, r := range runes {
		if r == '{' {
			inTag = true
			continue
		}
		if r == '}' {
			inTag = false
			continue
		}
		if !inTag {
			visPos = append(visPos, i)
		}
	}
	if len(visPos) <= maxRunes {
		return text
	}
	midVis := len(visPos) / 2
	bestVis := midVis
	bestDist := len(visPos)
	for vi, ri := range visPos {
		r := runes[ri]
		if r == ' ' || r == '，' || r == '。' || r == '、' || r == ',' || r == '？' || r == '！' {
			d := vi - midVis
			if d < 0 {
				d = -d
			}
			if d < bestDist {
				bestDist = d
				bestVis = vi + 1
			}
		}
	}
	if bestVis <= 0 || bestVis >= len(visPos) {
		bestVis = midVis
	}
	splitIdx := visPos[bestVis]
	left := strings.TrimRight(string(runes[:splitIdx]), " \t")
	right := strings.TrimLeft(string(runes[splitIdx:]), " \t")
	return left + `\N` + right
}

func parseHexRGB(hex string) (uint8, uint8, uint8) {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		return 255, 255, 255
	}
	r, _ := strconv.ParseUint(hex[0:2], 16, 8)
	g, _ := strconv.ParseUint(hex[2:4], 16, 8)
	b, _ := strconv.ParseUint(hex[4:6], 16, 8)
	return uint8(r), uint8(g), uint8(b)
}

func fmtNum(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}
