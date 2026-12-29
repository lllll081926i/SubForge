// SPDX-License-Identifier: GPL-3.0-or-later
package fx

import (
	"fmt"
	"math"
	"strings"

	"github.com/subforge/subforge/internal/ass"
)

// ApplyTypewriter converts selected lines into a crisp per-character typewriter reveal
// (using progressive \alpha&HFF& -> \t(t0,t1,\alpha&H00&) timing inside a single line for low PGS overhead).
func ApplyTypewriter(doc *ass.Document, targetIDs map[uint64]bool, charMS int) int {
	if charMS <= 0 {
		charMS = 55
	}
	count := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			continue
		}
		clean := ass.StripTags(ev.RawText)
		runes := []rune(clean)
		if len(runes) == 0 {
			continue
		}
		dur := int(ev.DurationMS())
		step := charMS
		if len(runes)*step > dur*8/10 && dur > 100 {
			step = max(15, (dur*8/10)/len(runes))
		}
		var b strings.Builder
		// Preserve initial override block if present
		tokens := ass.ParseTokens(ev.RawText)
		if len(tokens) > 0 && tokens[0].IsBlock {
			b.WriteString(ass.SerializeTokens(tokens[:1]))
		}
		for i, ch := range runes {
			t0 := i * step
			t1 := t0 + max(15, step/2)
			fmt.Fprintf(&b, `{\alpha&HFF&\t(%d,%d,\alpha&H00&)}%c`, t0, t1, ch)
		}
		ev.RawText = b.String()
		count++
	}
	return count
}

// ApplyRGBGlitch creates a 3-layer chromatic aberration RGB split (Cyan + Magenta + Crisp Foreground).
func ApplyRGBGlitch(doc *ass.Document, targetIDs map[uint64]bool, offsetPX float64) int {
	if offsetPX <= 0 {
		offsetPX = 4.0
	}
	var out []*ass.Event
	added := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			out = append(out, ev)
			continue
		}
		px, py, ok := ass.ExtractPos(ev.RawText)
		if !ok {
			prx, pry := doc.PlayRes()
			px, py = float64(prx)/2.0, float64(pry)-90.0
		}
		cyan := ev.Clone()
		cyan.ID = ass.NewEventID()
		cyan.RawText = ass.SetOrReplaceTag(cyan.RawText, "pos", fmt.Sprintf("(%.1f,%.1f)", px-offsetPX, py))
		cyan.RawText = ass.SetOrReplaceTag(cyan.RawText, "1c", "&HFFFF00&") // ASS BGR Cyan
		cyan.RawText = ass.SetOrReplaceTag(cyan.RawText, "1a", "&H60&")
		cyan.RawText = ass.SetOrReplaceTag(cyan.RawText, "bord", "0")

		red := ev.Clone()
		red.ID = ass.NewEventID()
		red.RawText = ass.SetOrReplaceTag(red.RawText, "pos", fmt.Sprintf("(%.1f,%.1f)", px+offsetPX, py))
		red.RawText = ass.SetOrReplaceTag(red.RawText, "1c", "&H4444FF&") // ASS BGR Red-Pink
		red.RawText = ass.SetOrReplaceTag(red.RawText, "1a", "&H60&")
		red.RawText = ass.SetOrReplaceTag(red.RawText, "bord", "0")

		main := ev.Clone()
		main.Layer = ev.Layer + 1
		main.RawText = ass.SetOrReplaceTag(main.RawText, "pos", fmt.Sprintf("(%.1f,%.1f)", px, py))
		out = append(out, cyan, red, main)
		added++
	}
	doc.Events = out
	return added
}

// ApplyNeonPulse creates a breathing neon glow effect with synchronized \t(\blur...\3a...) animation.
func ApplyNeonPulse(doc *ass.Document, targetIDs map[uint64]bool, neonHex string) int {
	if neonHex == "" {
		neonHex = "#38BDF8"
	}
	r, g, b := parseHexRGB(neonHex)
	neonCol := ass.FormatASSColor(r, g, b)
	var out []*ass.Event
	added := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			out = append(out, ev)
			continue
		}
		dur := max(int64(400), ev.DurationMS())
		mid := dur / 2
		glow := ev.Clone()
		glow.ID = ass.NewEventID()
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "1a", "&HFF&")
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "3c", neonCol)
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "bord", "6")
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "blur", "8")
		glow.RawText = ass.SetOrReplaceTag(glow.RawText, "3a", "&H60&")
		glow.RawText = fmt.Sprintf(`{\t(0,%d,\blur14\3a&H28&)\t(%d,%d,\blur8\3a&H60&)}%s`, mid, mid, dur, glow.RawText)

		core := ev.Clone()
		core.Layer = ev.Layer + 1
		core.RawText = ass.SetOrReplaceTag(core.RawText, "1c", "&HFFFFFF&")
		core.RawText = ass.SetOrReplaceTag(core.RawText, "3c", neonCol)
		core.RawText = ass.SetOrReplaceTag(core.RawText, "bord", "2")
		core.RawText = ass.SetOrReplaceTag(core.RawText, "blur", "1.2")

		out = append(out, glow, core)
		added++
	}
	doc.Events = out
	return added
}

// ApplyClipWipe adds an animated horizontal \clip curtain wipe across the subtitle line.
func ApplyClipWipe(doc *ass.Document, targetIDs map[uint64]bool, wipeMS int) int {
	if wipeMS <= 0 {
		wipeMS = 450
	}
	prx, pry := doc.PlayRes()
	count := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			continue
		}
		w := min(wipeMS, int(ev.DurationMS()/2))
		if w < 80 {
			w = 80
		}
		tag := fmt.Sprintf(`{\clip(0,0,0,%d)\t(0,%d,\clip(0,0,%d,%d))}`, pry, w, prx, pry)
		ev.RawText = tag + ev.RawText
		count++
	}
	return count
}

// ApplyKaraokeSparkleFX expands selected lines (with \k/\kf tags or plain text) into animated
// karaoke highlight + vector \p1 diamond/star sparkles bursting along the syllable timeline.
func ApplyKaraokeSparkleFX(doc *ass.Document, targetIDs map[uint64]bool, accentHex string) int {
	if accentHex == "" {
		accentHex = "#38BDF8"
	}
	r, g, b := parseHexRGB(accentHex)
	col := ass.FormatASSColor(r, g, b)
	prx, pry := doc.PlayRes()
	var out []*ass.Event
	generated := 0

	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			out = append(out, ev)
			continue
		}
		clean := ass.StripTags(ev.RawText)
		runes := []rune(clean)
		if len(runes) == 0 {
			out = append(out, ev)
			continue
		}

		// Main karaoke sweep line
		main := ev.Clone()
		if !ass.HasKaraokeTags(main.RawText) {
			stepCS := max(5, int(ev.DurationMS()/10)/len(runes))
			var kb strings.Builder
			fmt.Fprintf(&kb, `{\2c&HFFFFFF&\1c%s}`, col)
			for _, ch := range runes {
				fmt.Fprintf(&kb, `{\kf%d}%c`, stepCS, ch)
			}
			main.RawText = kb.String()
		}
		out = append(out, main)

		// Generate deterministic \p1 vector diamond sparkles along the line
		sparkleCount := min(8, max(3, len(runes)/2))
		baseX := float64(prx) * 0.25
		spanX := float64(prx) * 0.50
		baseY := float64(pry) - 100.0
		if px, py, ok := ass.ExtractPos(ev.RawText); ok {
			baseX = px - 220
			spanX = 440
			baseY = py
		}
		dur := max(int64(200), ev.DurationMS())
		for i := 0; i < sparkleCount; i++ {
			frac := float64(i) / float64(max(1, sparkleCount-1))
			sx := baseX + frac*spanX
			sy := baseY + math.Sin(float64(i)*1.7)*22.0
			ex := sx + math.Cos(float64(i)*2.3)*36.0
			ey := sy - 42.0 - math.Mod(float64(i)*17.0, 28.0)

			t0 := ev.StartMS + int64(frac*float64(dur)*0.75)
			t1 := min(ev.EndMS+200, t0+420)
			if t1 <= t0 {
				t1 = t0 + 200
			}
			sp := ev.Clone()
			sp.ID = ass.NewEventID()
			sp.Layer = ev.Layer + 2
			sp.StartMS = t0
			sp.EndMS = t1
			sp.RawText = fmt.Sprintf(
				`{\an5\bord0\shad0\blur2\1c%s\fad(60,220)\move(%.0f,%.0f,%.0f,%.0f)\t(\frz180\fscx30\fscy30)\p1}m 0 -10 l 3 -3 10 0 3 3 0 10 -3 3 -10 0 -3 -3{\p0}`,
				col, sx, sy, ex, ey,
			)
			out = append(out, sp)
			generated++
		}
	}
	doc.Events = out
	return generated
}

// SplitBilingual splits lines containing `\N` into two independent styled tracks (e.g., Top=CN, Bottom=JP/EN).
func SplitBilingual(doc *ass.Document, targetIDs map[uint64]bool, primaryStyle, secondaryStyle string) int {
	if primaryStyle == "" {
		primaryStyle = "Default"
	}
	if secondaryStyle == "" {
		secondaryStyle = "Secondary_Sub"
	}
	var out []*ass.Event
	splitCount := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment || !strings.Contains(ev.RawText, `\N`) {
			out = append(out, ev)
			continue
		}
		parts := strings.SplitN(ev.RawText, `\N`, 2)
		p1 := ev.Clone()
		p1.Style = primaryStyle
		p1.RawText = strings.TrimSpace(parts[0])

		p2 := ev.Clone()
		p2.ID = ass.NewEventID()
		p2.Style = secondaryStyle
		p2.RawText = strings.TrimSpace(parts[1])

		out = append(out, p1, p2)
		splitCount++
	}
	doc.Events = out
	return splitCount
}
