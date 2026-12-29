// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// KaraokeSyllable represents a single timed syllable (\k / \kf / \ko / \K) in an ASS event.
type KaraokeSyllable struct {
	Kind    string // "k", "kf", "ko", "K"
	DurCS   int    // centiseconds (1 cs = 10 ms)
	Text    string
	StartMS int64
	EndMS   int64
}

var reKaraTag = regexp.MustCompile(`\{\\([kK][fo]?)(\d+)\}`)

// ParseKaraokeSyllables extracts timed karaoke syllables from raw ASS event text.
// Any leading non-karaoke override blocks (e.g. {\fad(200,200)}) are returned in prefix.
func ParseKaraokeSyllables(raw string, lineStartMS, lineEndMS int64) (string, []KaraokeSyllable) {
	locs := reKaraTag.FindAllStringSubmatchIndex(raw, -1)
	if len(locs) == 0 {
		return raw, nil
	}
	prefix := raw[:locs[0][0]]
	syls := make([]KaraokeSyllable, 0, len(locs))
	curMS := lineStartMS
	for i, loc := range locs {
		kind := raw[loc[2]:loc[3]]
		durCS, _ := strconv.Atoi(raw[loc[4]:loc[5]])
		if durCS < 1 {
			durCS = 1
		}
		textEnd := len(raw)
		if i+1 < len(locs) {
			textEnd = locs[i+1][0]
		}
		txt := raw[loc[1]:textEnd]
		durMS := int64(durCS) * 10
		syls = append(syls, KaraokeSyllable{
			Kind:    kind,
			DurCS:   durCS,
			Text:    txt,
			StartMS: curMS,
			EndMS:   curMS + durMS,
		})
		curMS += durMS
	}
	return prefix, syls
}

// FormatKaraokeSyllables serializes prefix + syllables back into valid ASS karaoke markup.
func FormatKaraokeSyllables(prefix string, syls []KaraokeSyllable) string {
	var b strings.Builder
	b.WriteString(prefix)
	for _, s := range syls {
		kind := s.Kind
		if kind == "" {
			kind = "kf"
		}
		dur := s.DurCS
		if dur < 1 {
			dur = 1
		}
		fmt.Fprintf(&b, `{\%s%d}%s`, kind, dur, s.Text)
	}
	return b.String()
}

// EnsureKaraokeSyllables guarantees a line has \kf syllables (splitting plain text evenly across its duration if needed).
func EnsureKaraokeSyllables(raw string, lineStartMS, lineEndMS int64) string {
	if HasKaraokeTags(raw) {
		return raw
	}
	durMS := lineEndMS - lineStartMS
	if durMS < 100 {
		durMS = 1000
	}
	return buildAutoKaraokeLine(StripTags(raw), durMS, "kf", "", 1.0)
}

// AdjustKaraokeBoundary snaps the nearest internal syllable divider to targetMS while keeping
// the combined duration of the two adjacent syllables constant (classic Aegisub K-Timing drag/click).
func AdjustKaraokeBoundary(raw string, lineStartMS, lineEndMS, targetMS int64) (string, int, bool) {
	ensured := EnsureKaraokeSyllables(raw, lineStartMS, lineEndMS)
	prefix, syls := ParseKaraokeSyllables(ensured, lineStartMS, lineEndMS)
	if len(syls) < 2 {
		return ensured, -1, false
	}
	bestIdx := -1
	bestDist := int64(1 << 60)
	for i := 0; i < len(syls)-1; i++ {
		d := syls[i].EndMS - targetMS
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return ensured, -1, false
	}
	pairStart := syls[bestIdx].StartMS
	pairEnd := syls[bestIdx+1].EndMS
	if pairEnd-pairStart < 40 {
		return ensured, bestIdx, false
	}
	clamped := targetMS
	if clamped < pairStart+20 {
		clamped = pairStart + 20
	}
	if clamped > pairEnd-20 {
		clamped = pairEnd - 20
	}
	totalCS := syls[bestIdx].DurCS + syls[bestIdx+1].DurCS
	leftCS := int((clamped - pairStart + 5) / 10)
	if leftCS < 1 {
		leftCS = 1
	}
	if leftCS > totalCS-1 {
		leftCS = totalCS - 1
	}
	syls[bestIdx].DurCS = leftCS
	syls[bestIdx+1].DurCS = totalCS - leftCS
	return FormatKaraokeSyllables(prefix, syls), bestIdx, true
}
