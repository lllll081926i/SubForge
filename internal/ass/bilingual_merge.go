// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
)

// LangCode represents an automatically detected subtitle script language.
type LangCode string

const (
	LangZH    LangCode = "zh"
	LangEN    LangCode = "en"
	LangJA    LangCode = "ja"
	LangKO    LangCode = "ko"
	LangOther LangCode = "other"
)

// LangDisplayName returns a concise Chinese display name for a detected language.
func LangDisplayName(lang LangCode) string {
	switch lang {
	case LangZH:
		return "中文"
	case LangEN:
		return "英文"
	case LangJA:
		return "日文"
	case LangKO:
		return "韩文"
	default:
		return "外语"
	}
}

// DetectLineLanguage classifies a subtitle line's primary language via Unicode script ratios
// after stripping ASS override tags.
func DetectLineLanguage(raw string) LangCode {
	plain := StripTags(raw)
	var han, kana, hangul, latin int
	for _, r := range plain {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsDigit(r) || unicode.IsSymbol(r) {
			continue
		}
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			kana++
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Han, r):
			han++
		case unicode.Is(unicode.Latin, r):
			latin++
		}
	}
	total := han + kana + hangul + latin
	if total == 0 {
		return LangOther
	}
	if kana >= 2 || (kana > 0 && kana*5 >= han+kana) {
		return LangJA
	}
	if hangul >= 2 || (hangul > 0 && hangul >= han) {
		return LangKO
	}
	if han > 0 && han*3 >= total {
		return LangZH
	}
	if latin*2 >= total {
		return LangEN
	}
	if han > 0 {
		return LangZH
	}
	return LangOther
}

// DetectDocumentLanguage infers the dominant language of an ASS Document.
func DetectDocumentLanguage(doc *Document) LangCode {
	if doc == nil {
		return LangOther
	}
	counts := map[LangCode]int{}
	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		lang := DetectLineLanguage(ev.RawText)
		if lang != LangOther {
			counts[lang]++
		}
	}
	best := LangOther
	bestN := 0
	for _, code := range []LangCode{LangZH, LangEN, LangJA, LangKO} {
		if counts[code] > bestN {
			bestN = counts[code]
			best = code
		}
	}
	return best
}

// BilingualMergeOptions configures automatic language detection, time-offset alignment,
// and bilingual track merging.
type BilingualMergeOptions struct {
	LayoutPreset    BilingualPresetID // e.g. zh_top_en_bot (auto-selected from detected language if empty)
	InlineMode      bool              // false = separate Default + Secondary_* styles (recommended); true = single-line \N merge
	AutoShiftOffset bool              // Estimate and compensate constant time offset between Chinese & foreign tracks
	MaxGapMS        int64             // Max midpoint/edge proximity tolerance for aligning cues (default 650ms)
	KeepUnmatched   bool              // Preserve unmatched foreign-only lines (e.g. signs/lyrics)
	SnapToPrimary   bool              // Align matched secondary timestamps cleanly to primary Chinese boundaries when close
	RangeMode       DynamicRangeMode  // Target SDR / HDR10 / HLG range (defaults to detected primary range)
	HDRLumaScale    float64           // HDR luma scale if HDR mode
}

// BilingualMergeReport summarizes an automated bilingual alignment & merge pass.
type BilingualMergeReport struct {
	PrimaryLang      LangCode          `json:"primary_lang"`
	SecondaryLang    LangCode          `json:"secondary_lang"`
	LayoutPreset     BilingualPresetID `json:"layout_preset"`
	EstimatedShiftMS int64             `json:"estimated_shift_ms"`
	MatchedPairs     int               `json:"matched_pairs"`
	UnmatchedPrimary int               `json:"unmatched_primary"`
	UnmatchedSecond  int               `json:"unmatched_secondary"`
	TotalEvents      int               `json:"total_events"`
	InlineMode       bool              `json:"inline_mode"`
}

// EstimateGlobalOffsetMS finds the dominant constant time offset (primary - secondary)
// in milliseconds via a 100ms-bucket histogram of start-edge and end-edge deltas over [-15s, +15s].
// Using edge deltas (StartMS and EndMS) remains rock-solid even when lines are split 1:N across languages.
func EstimateGlobalOffsetMS(primary, secondary []*Event) int64 {
	if len(primary) < 2 || len(secondary) < 2 {
		return 0
	}
	const maxOffset = int64(15000)
	const bucketMS = int64(100)
	hist := make(map[int64]int)

	// Cap O(N*M) comparison window by sampling up to 250 primary events evenly
	stepP := max(1, len(primary)/250)
	for i := 0; i < len(primary); i += stepP {
		pStart, pEnd := primary[i].StartMS, primary[i].EndMS
		for _, s := range secondary {
			dStart := pStart - s.StartMS
			if dStart >= -maxOffset && dStart <= maxOffset {
				b := int64(math.Round(float64(dStart)/float64(bucketMS))) * bucketMS
				hist[b]++
			}
			dEnd := pEnd - s.EndMS
			if dEnd >= -maxOffset && dEnd <= maxOffset {
				b := int64(math.Round(float64(dEnd)/float64(bucketMS))) * bucketMS
				hist[b]++
			}
		}
	}
	if len(hist) == 0 {
		return 0
	}
	bestBucket := int64(0)
	bestScore := 0
	for b, cnt := range hist {
		// Smooth with immediate neighbor buckets (±100ms) for robustness
		score := cnt + hist[b-bucketMS] + hist[b+bucketMS]
		if score > bestScore || (score == bestScore && abs64(b) < abs64(bestBucket)) {
			bestScore = score
			bestBucket = b
		}
	}
	// Require strong agreement across sampled lines before shifting
	sampled := (len(primary) + stepP - 1) / stepP
	if bestScore < max(3, sampled/2) || abs64(bestBucket) <= 100 {
		return 0
	}
	return bestBucket
}

// MergeTwoDocumentsBilingual automatically detects which document is Chinese and which is
// English/Japanese/foreign, estimates and compensates time drift, aligns cues by overlap/proximity
// (handling 1:1 and 1:N cue splits), and builds a clean bilingual ASS Document.
func MergeTwoDocumentsBilingual(docA, docB *Document, opts BilingualMergeOptions) (*Document, BilingualMergeReport) {
	if opts.MaxGapMS <= 0 {
		opts.MaxGapMS = 650
	}
	langA := DetectDocumentLanguage(docA)
	langB := DetectDocumentLanguage(docB)

	primaryDoc, secondaryDoc := docA, docB
	pLang, sLang := langA, langB
	if langA != LangZH && langB == LangZH {
		primaryDoc, secondaryDoc = docB, docA
		pLang, sLang = langB, langA
	}

	var pEvents, sEvents []*Event
	if primaryDoc != nil {
		for _, ev := range primaryDoc.Events {
			if !ev.IsComment && strings.TrimSpace(StripTags(ev.RawText)) != "" {
				pEvents = append(pEvents, ev.Clone())
			}
		}
	}
	if secondaryDoc != nil {
		for _, ev := range secondaryDoc.Events {
			if !ev.IsComment && strings.TrimSpace(StripTags(ev.RawText)) != "" {
				sEvents = append(sEvents, ev.Clone())
			}
		}
	}
	return mergeAlignedEventLists(primaryDoc, pEvents, sEvents, pLang, sLang, opts)
}

// MergeInDocumentBilingual scans a single ASS Document that contains mixed Chinese and foreign
// lines (e.g. pasted or imported into separate tracks), auto-detects each line's language,
// aligns them by timestamp overlap, and merges them cleanly in place.
func MergeInDocumentBilingual(doc *Document, opts BilingualMergeOptions) BilingualMergeReport {
	if doc == nil {
		return BilingualMergeReport{}
	}
	if opts.MaxGapMS <= 0 {
		opts.MaxGapMS = 650
	}
	var zhEvents, foreignEvents, otherEvents []*Event
	foreignCounts := map[LangCode]int{}
	for _, ev := range doc.Events {
		if ev.IsComment {
			otherEvents = append(otherEvents, ev.Clone())
			continue
		}
		// Skip lines that are already inline bilingual (\N with both Chinese and foreign)
		if strings.Contains(ev.RawText, `\N`) {
			parts := strings.SplitN(ev.RawText, `\N`, 2)
			l0 := DetectLineLanguage(parts[0])
			l1 := DetectLineLanguage(parts[1])
			if (l0 == LangZH && l1 != LangZH && l1 != LangOther) || (l1 == LangZH && l0 != LangZH && l0 != LangOther) {
				zhEvents = append(zhEvents, &Event{
					ID: ev.ID, Layer: ev.Layer, StartMS: ev.StartMS, EndMS: ev.EndMS,
					Style: "Default", Actor: ev.Actor, RawText: strings.TrimSpace(StripTags(pickZH(parts[0], parts[1], l0 == LangZH))),
				})
				secLang := l1
				secTxt := parts[1]
				if l1 == LangZH {
					secLang = l0
					secTxt = parts[0]
				}
				foreignCounts[secLang]++
				foreignEvents = append(foreignEvents, &Event{
					ID: ev.ID + 100000, Layer: ev.Layer, StartMS: ev.StartMS, EndMS: ev.EndMS,
					Style: "Secondary", Actor: ev.Actor, RawText: strings.TrimSpace(StripTags(secTxt)),
				})
				continue
			}
		}
		lang := DetectLineLanguage(ev.RawText)
		if lang == LangZH {
			zhEvents = append(zhEvents, ev.Clone())
		} else {
			foreignCounts[lang]++
			foreignEvents = append(foreignEvents, ev.Clone())
		}
	}
	sLang := LangEN
	bestN := 0
	for _, code := range []LangCode{LangEN, LangJA, LangKO, LangOther} {
		if foreignCounts[code] > bestN {
			bestN = foreignCounts[code]
			sLang = code
		}
	}
	merged, rep := mergeAlignedEventLists(doc, zhEvents, foreignEvents, LangZH, sLang, opts)
	doc.Styles = merged.Styles
	doc.ScriptInfo = merged.ScriptInfo
	doc.Events = append(otherEvents, merged.Events...)
	doc.BumpVersion()
	return rep
}

func pickZH(a, b string, aIsZH bool) string {
	if aIsZH {
		return a
	}
	return b
}

func mergeAlignedEventLists(baseDoc *Document, primary, secondary []*Event, pLang, sLang LangCode, opts BilingualMergeOptions) (*Document, BilingualMergeReport) {
	sort.SliceStable(primary, func(i, j int) bool { return primary[i].StartMS < primary[j].StartMS })
	sort.SliceStable(secondary, func(i, j int) bool { return secondary[i].StartMS < secondary[j].StartMS })

	var shiftMS int64
	if opts.AutoShiftOffset {
		shiftMS = EstimateGlobalOffsetMS(primary, secondary)
		if shiftMS != 0 {
			for _, ev := range secondary {
				ev.StartMS = max(0, ev.StartMS+shiftMS)
				ev.EndMS = max(ev.StartMS+100, ev.EndMS+shiftMS)
			}
		}
	}

	preset := opts.LayoutPreset
	if preset == "" {
		switch sLang {
		case LangJA:
			preset = PresetZHTopJABot
		case LangEN:
			preset = PresetZHTopENBot
		default:
			preset = PresetZHTopOtherBot
		}
	}

	var outDoc *Document
	if baseDoc != nil {
		outDoc = baseDoc.Clone()
		outDoc.Events = nil
	} else {
		outDoc = NewDocument(1920, 1080)
		outDoc.Events = nil
	}

	rangeMode := opts.RangeMode
	hdrScale := opts.HDRLumaScale
	if rangeMode == "" {
		rangeMode, hdrScale = DetectDocumentRange(outDoc)
	}
	presetRep := ApplyBilingualPreset(outDoc, preset, rangeMode, hdrScale)
	secStyleName := presetRep.SecondaryStyle

	// Match each secondary event to its best-overlapping primary event (handles 1:1 & 1:N splits cleanly)
	matchedSecForPrimary := make([][]*Event, len(primary))
	usedSec := make([]bool, len(secondary))

	for si, sev := range secondary {
		bestPI := -1
		bestScore := -1e18
		sMid := (sev.StartMS + sev.EndMS) / 2
		for pi, pev := range primary {
			if pev.EndMS+opts.MaxGapMS < sev.StartMS {
				continue
			}
			if pev.StartMS-opts.MaxGapMS > sev.EndMS {
				break
			}
			ovStart := max(pev.StartMS, sev.StartMS)
			ovEnd := min(pev.EndMS, sev.EndMS)
			overlap := ovEnd - ovStart
			pMid := (pev.StartMS + pev.EndMS) / 2
			midDist := abs64(pMid - sMid)
			if overlap > 0 {
				// Favor large overlap, break ties by closer midpoint
				score := float64(overlap)*4.0 - float64(midDist)*0.5
				if score > bestScore {
					bestScore = score
					bestPI = pi
				}
			} else if midDist <= opts.MaxGapMS && bestScore < 0 {
				score := -float64(midDist)
				if score > bestScore {
					bestScore = score
					bestPI = pi
				}
			}
		}
		if bestPI >= 0 {
			matchedSecForPrimary[bestPI] = append(matchedSecForPrimary[bestPI], sev)
			usedSec[si] = true
		}
	}

	// Build aligned output events
	_, effScale := DetectDocumentRange(outDoc)
	cWhite := FormatASSColor(clampByteF(255*effScale), clampByteF(255*effScale), clampByteF(255*effScale))
	cOchre := FormatASSColor(clampByteF(242*effScale), clampByteF(201*effScale), clampByteF(107*effScale))
	zhOnTop := preset != PresetENTopZHBot && preset != PresetJATopZHBot

	used := map[uint64]bool{}
	if baseDoc != nil {
		for _, ev := range baseDoc.Events {
			used[ev.ID] = true
		}
	}
	allocate := func() uint64 {
		for {
			id := NewEventID()
			if !used[id] {
				used[id] = true
				return id
			}
		}
	}
	rep := BilingualMergeReport{
		PrimaryLang:      pLang,
		SecondaryLang:    sLang,
		LayoutPreset:     preset,
		EstimatedShiftMS: shiftMS,
		InlineMode:       opts.InlineMode,
	}

	for pi, pev := range primary {
		secList := matchedSecForPrimary[pi]
		if len(secList) > 0 {
			rep.MatchedPairs++
			parts := make([]string, 0, len(secList))
			for _, s := range secList {
				txt := strings.TrimSpace(strings.ReplaceAll(StripTags(s.RawText), "\n", " "))
				if txt != "" {
					parts = append(parts, txt)
				}
			}
			secJoined := strings.Join(parts, " ")
			if opts.InlineMode {
				zhPlain := strings.TrimSpace(strings.ReplaceAll(StripTags(pev.RawText), "\n", " "))
				var combined string
				if zhOnTop {
					combined = fmt.Sprintf(`{\1c%s\bord1.6\shad0.7}%s\N{\fs36\1c%s\bord1.4\shad0.6}%s`, cWhite, zhPlain, cOchre, secJoined)
				} else {
					combined = fmt.Sprintf(`{\fs36\1c%s\bord1.4\shad0.6}%s\N{\fs52\1c%s\bord1.6\shad0.7}%s`, cOchre, secJoined, cWhite, zhPlain)
				}
				ev := pev.Clone()
				ev.ID = allocate()

				ev.Style = "Default"
				ev.RawText = combined
				outDoc.Events = append(outDoc.Events, ev)
			} else {
				zhEv := pev.Clone()
				zhEv.ID = allocate()

				zhEv.Layer = max(1, zhEv.Layer)
				zhEv.Style = "Default"

				secStart, secEnd := secList[0].StartMS, secList[len(secList)-1].EndMS
				if opts.SnapToPrimary {
					secStart, secEnd = zhEv.StartMS, zhEv.EndMS
				}
				secEv := &Event{
					ID:      allocate(),
					Layer:   0,
					StartMS: secStart,
					EndMS:   secEnd,
					Style:   secStyleName,
					Actor:   zhEv.Actor,
					RawText: secJoined,
				}

				outDoc.Events = append(outDoc.Events, zhEv, secEv)
			}
		} else {
			rep.UnmatchedPrimary++
			ev := pev.Clone()
			ev.ID = allocate()

			ev.Style = "Default"
			outDoc.Events = append(outDoc.Events, ev)
		}
	}

	if opts.KeepUnmatched {
		for si, sev := range secondary {
			if usedSec[si] {
				continue
			}
			rep.UnmatchedSecond++
			ev := sev.Clone()
			ev.ID = allocate()

			ev.Style = secStyleName
			outDoc.Events = append(outDoc.Events, ev)
		}
	}

	sort.SliceStable(outDoc.Events, func(i, j int) bool {
		if outDoc.Events[i].StartMS != outDoc.Events[j].StartMS {
			return outDoc.Events[i].StartMS < outDoc.Events[j].StartMS
		}
		return outDoc.Events[i].Layer > outDoc.Events[j].Layer
	})
	rep.TotalEvents = len(outDoc.Events)
	outDoc.BumpVersion()
	return outDoc, rep
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
