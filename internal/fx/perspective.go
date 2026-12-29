// SPDX-License-Identifier: GPL-3.0-or-later
package fx

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/subforge/subforge/internal/ass"
)

// PerspectiveTags holds ASS perspective tags derived from an interactive 4-corner quad.
type PerspectiveTags struct {
	PosX   float64
	PosY   float64
	FRX    float64
	FRY    float64
	FRZ    float64
	FAX    float64
	ScaleX float64
	ScaleY float64
}

// QuadToPerspective solves approximate ASS 3D rotation & shear tags from 4 screen corners
// ordered [TopLeft, TopRight, BottomRight, BottomLeft] (like arch1t3cht's Perspective tool).
func QuadToPerspective(quad [4][2]float64, refW, refH float64) PerspectiveTags {
	if refW <= 0 {
		refW = 400
	}
	if refH <= 0 {
		refH = 120
	}
	cx := (quad[0][0] + quad[1][0] + quad[2][0] + quad[3][0]) / 4.0
	cy := (quad[0][1] + quad[1][1] + quad[2][1] + quad[3][1]) / 4.0

	topW := math.Hypot(quad[1][0]-quad[0][0], quad[1][1]-quad[0][1])
	botW := math.Hypot(quad[2][0]-quad[3][0], quad[2][1]-quad[3][1])
	leftH := math.Hypot(quad[3][0]-quad[0][0], quad[3][1]-quad[0][1])
	rightH := math.Hypot(quad[2][0]-quad[1][0], quad[2][1]-quad[1][1])

	avgW := (topW + botW) / 2.0
	avgH := (leftH + rightH) / 2.0

	// Z-rotation from top edge angle
	frz := -math.Atan2(quad[1][1]-quad[0][1], quad[1][0]-quad[0][0]) * 180.0 / math.Pi
	// Perspective foreshortening -> \frx / \fry
	frx := clampDeg(((botW - topW) / math.Max(1, avgW)) * 65.0)
	fry := clampDeg(((leftH - rightH) / math.Max(1, avgH)) * 65.0)
	// Horizontal shear -> \fax
	midTopX := (quad[0][0] + quad[1][0]) / 2.0
	midBotX := (quad[3][0] + quad[2][0]) / 2.0
	fax := (midTopX - midBotX) / math.Max(1, avgH)

	return PerspectiveTags{
		PosX:   math.Round(cx*10) / 10,
		PosY:   math.Round(cy*10) / 10,
		FRX:    math.Round(frx*10) / 10,
		FRY:    math.Round(fry*10) / 10,
		FRZ:    math.Round(frz*10) / 10,
		FAX:    math.Round(fax*1000) / 1000,
		ScaleX: math.Round((avgW/refW)*1000) / 10,
		ScaleY: math.Round((avgH/refH)*1000) / 10,
	}
}

func (p PerspectiveTags) ApplyTo(raw string) string {
	s := ass.SetOrReplaceTag(raw, "an", "5")
	s = ass.SetOrReplaceTag(s, "pos", fmt.Sprintf("(%s,%s)", fmtNum(p.PosX), fmtNum(p.PosY)))
	s = ass.SetOrReplaceTag(s, "frz", fmtNum(p.FRZ))
	if math.Abs(p.FRX) > 0.1 {
		s = ass.SetOrReplaceTag(s, "frx", fmtNum(p.FRX))
	}
	if math.Abs(p.FRY) > 0.1 {
		s = ass.SetOrReplaceTag(s, "fry", fmtNum(p.FRY))
	}
	if math.Abs(p.FAX) > 0.005 {
		s = ass.SetOrReplaceTag(s, "fax", fmtNum(p.FAX))
	}
	return s
}

func clampDeg(d float64) float64 {
	if d < -75 {
		return -75
	}
	if d > 75 {
		return 75
	}
	return d
}

// MotionFrame represents a single tracked frame exported from Mocha / After Effects / Blender.
type MotionFrame struct {
	Frame  int
	X, Y   float64
	ScaleX float64
	ScaleY float64
	RotZ   float64
}

// ParseAETransformData parses Adobe After Effects / Mocha Transform clipboard text.
func ParseAETransformData(data string) ([]MotionFrame, error) {
	lines := strings.Split(data, "\n")
	byFrame := map[int]*MotionFrame{}
	section := ""
	for _, raw := range lines {
		l := strings.TrimSpace(raw)
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "Transform") {
			section = strings.TrimSpace(strings.TrimPrefix(l, "Transform"))
			continue
		}
		fields := strings.Fields(l)
		if len(fields) < 2 {
			continue
		}
		fr, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		mf, ok := byFrame[fr]
		if !ok {
			mf = &MotionFrame{Frame: fr, ScaleX: 100, ScaleY: 100}
			byFrame[fr] = mf
		}
		switch {
		case strings.Contains(section, "Position") && len(fields) >= 3:
			mf.X, _ = strconv.ParseFloat(fields[1], 64)
			mf.Y, _ = strconv.ParseFloat(fields[2], 64)
		case strings.Contains(section, "Scale") && len(fields) >= 3:
			mf.ScaleX, _ = strconv.ParseFloat(fields[1], 64)
			mf.ScaleY, _ = strconv.ParseFloat(fields[2], 64)
		case strings.Contains(section, "Rotation") && len(fields) >= 2:
			mf.RotZ, _ = strconv.ParseFloat(fields[1], 64)
		}
	}
	if len(byFrame) == 0 {
		return nil, fmt.Errorf("no valid After Effects / Mocha transform keyframes found")
	}
	keys := make([]int, 0, len(byFrame))
	for k := range byFrame {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	out := make([]MotionFrame, 0, len(keys))
	for _, k := range keys {
		out = append(out, *byFrame[k])
	}
	return out, nil
}

// ApplyMotionTrack bakes Mocha/AE tracking data onto a target subtitle line frame-by-frame.
func ApplyMotionTrack(doc *ass.Document, eventID uint64, track []MotionFrame, fps float64) int {
	if len(track) == 0 {
		return 0
	}
	if fps <= 0 {
		fps = 24000.0 / 1001.0
	}
	idx, ev := doc.FindEventByID(eventID)
	if idx < 0 || ev == nil {
		return 0
	}
	frameMS := 1000.0 / fps
	generated := make([]*ass.Event, 0, len(track))
	for i, mf := range track {
		cp := ev.Clone()
		cp.ID = ass.NewEventID()
		cp.StartMS = ev.StartMS + int64(math.Round(float64(i)*frameMS))
		cp.EndMS = ev.StartMS + int64(math.Round(float64(i+1)*frameMS))
		s := ass.SetOrReplaceTag(cp.RawText, "pos", fmt.Sprintf("(%s,%s)", fmtNum(mf.X), fmtNum(mf.Y)))
		if math.Abs(mf.ScaleX-100) > 0.1 {
			s = ass.SetOrReplaceTag(s, "fscx", fmtNum(mf.ScaleX))
		}
		if math.Abs(mf.ScaleY-100) > 0.1 {
			s = ass.SetOrReplaceTag(s, "fscy", fmtNum(mf.ScaleY))
		}
		if math.Abs(mf.RotZ) > 0.05 {
			s = ass.SetOrReplaceTag(s, "frz", fmtNum(-mf.RotZ))
		}
		cp.RawText = s
		generated = append(generated, cp)
	}
	// Replace original event with tracked frames
	newEvents := make([]*ass.Event, 0, len(doc.Events)-1+len(generated))
	newEvents = append(newEvents, doc.Events[:idx]...)
	newEvents = append(newEvents, generated...)
	newEvents = append(newEvents, doc.Events[idx+1:]...)
	doc.Events = newEvents
	return len(generated)
}
